package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/config"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceScopeWiringBothHandlerMounts prova que as duas montagens do
// binário (onboarding dev e padrão) passam pelo middleware de escopo
// financeiro (#261): com o wiring correto, a rota responde 200; sem ele, o
// repositório fail-closed responderia 503 FINANCE_SCOPE_UNAVAILABLE.
func TestFinanceScopeWiringBothHandlerMounts(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	repo, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	provisioned, err := repo.Onboard(ctx, identity.DevelopmentRequest("fin261-wiring-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, provisioned.TenantID) })
	// Roda antes do cleanup de identidade (LIFO): as FKs de finance.title
	// impedem apagar o tenant com títulos ainda presentes.
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		disable := []string{
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		enable := []string{
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		tx, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, provisioned.TenantID); err != nil {
				t.Errorf("cleanup finance %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
		for _, statement := range enable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	base := config.Config{
		Env:                 "production",
		EnableDevOnboarding: false,
		PostgresDSN:         dsn,
		RedisAddr:           "127.0.0.1:1",
		RabbitMQURL:         "amqp://amparius:amparius@127.0.0.1:1/",
		ReadinessTimeout:    500 * time.Millisecond,
		AuthSigningKeySeed:  base64.StdEncoding.EncodeToString(priv.Seed()),
		AuthSigningKeyID:    "kid-fin261-wiring",
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	build := func(cfg config.Config) http.Handler {
		t.Helper()
		handler, closeHandler, err := buildHandler(ctx, cfg, logger, nil)
		if err != nil {
			t.Fatalf("buildHandler (env=%s dev=%v): %v", cfg.Env, cfg.EnableDevOnboarding, err)
		}
		t.Cleanup(closeHandler)
		return handler
	}
	standard := build(base)
	devCfg := base
	devCfg.Env = "development"
	devCfg.EnableDevOnboarding = true
	dev := build(devCfg)

	password := "Fin261-Wiring-" + uuid.NewString()
	ctxTenant := db.WithTenant(ctx, provisioned.TenantID)
	bootstrapToken, _, err := repo.IssueCredentialToken(ctxTenant, provisioned.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(standard)
	t.Cleanup(server.Close)
	status, body, raw := doAuthRequest(t, server.Client(), http.MethodPost, server.URL+"/v1/auth/bootstrap/complete",
		map[string]any{"token": bootstrapToken, "password": password, "companyId": provisioned.CompanyID.String()}, "", "")
	if status != http.StatusOK {
		t.Fatalf("bootstrap/complete = %d: %s", status, raw)
	}
	token := asString(t, body, "accessToken")

	for name, handler := range map[string]http.Handler{"padrão": standard, "dev": dev} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items"`) {
			t.Fatalf("montagem %s: GET /v1/finance/titles = %d %s; esperava 200 com escopo resolvido", name, rec.Code, rec.Body.String())
		}
		// As rotas de Caixa também passam pelo middleware de escopo nas duas
		// montagens; sem ele o repositório fail-closed responderia 503.
		for _, path := range []string{"/v1/finance/cash-sessions", "/v1/finance/cash-points", "/v1/finance/cash-batches"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items"`) {
				t.Fatalf("montagem %s: GET %s = %d %s; esperava 200 com escopo resolvido", name, path, rec.Code, rec.Body.String())
			}
		}
		// #274: contas bancárias e projeção montam nas duas composições e resolvem o escopo.
		for _, tc := range []struct {
			path, wantBody string
		}{
			{"/v1/finance/bank-accounts?company_id=" + provisioned.CompanyID.String(), `"items":[]`},
			{"/v1/finance/cash-flow?company_id=" + provisioned.CompanyID.String(), `"bank_opening_balance_excluded":[]`},
		} {
			rec = httptest.NewRecorder()
			req = httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("montagem %s: GET %s = %d %s; esperava 200 com escopo resolvido", name, tc.path, rec.Code, rec.Body.String())
			}
		}
	}

	// Sem o Bearer o middleware de autenticação responde antes; a rota existe
	// nas duas montagens e não vira 404.
	for name, handler := range map[string]http.Handler{"padrão": standard, "dev": dev} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil))
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"code":"AUTHENTICATION_REQUIRED"`) {
			t.Fatalf("montagem %s sem auth = %d %s", name, rec.Code, rec.Body.String())
		}
	}

	// P2 dev (#261): as rotas /_dev/finance só existem na montagem dev, e
	// precisam do escopo global da própria composição dev. Produção continua
	// 404; o marcador não vem da requisição.
	devRequestFor := func(handler http.Handler, tenantID uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Amparius-Development-Tenant-ID", tenantID.String())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	devRequest := func(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
		return devRequestFor(handler, provisioned.TenantID, method, path, body)
	}
	readObjectID := func(rec *httptest.ResponseRecorder, key string) string {
		t.Helper()
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("resposta não JSON: %s", rec.Body.String())
		}
		var object struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(envelope[key], &object); err != nil || object.ID == "" {
			t.Fatalf("objeto %s inválido: %s", key, rec.Body.String())
		}
		return object.ID
	}
	titleBody := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-11-24","status":"open","origin":"manual"}`

	if rec := devRequest(standard, http.MethodGet, "/_dev/finance/titles", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("produção GET /_dev/finance/titles = %d, esperava 404", rec.Code)
	}
	if rec := devRequest(standard, http.MethodPost, "/_dev/finance/titles", titleBody); rec.Code != http.StatusNotFound {
		t.Fatalf("produção POST /_dev/finance/titles = %d, esperava 404", rec.Code)
	}
	if rec := devRequest(dev, http.MethodGet, "/_dev/finance/titles", ""); rec.Code != http.StatusOK {
		t.Fatalf("dev GET /_dev/finance/titles = %d %s", rec.Code, rec.Body.String())
	}
	created := devRequest(dev, http.MethodPost, "/_dev/finance/titles", titleBody)
	if created.Code != http.StatusCreated {
		t.Fatalf("dev POST /_dev/finance/titles = %d %s", created.Code, created.Body.String())
	}
	titleID := readObjectID(created, "title")
	installment := devRequest(dev, http.MethodPost, "/_dev/finance/titles/"+titleID+"/installments",
		`{"number":2,"amount_cents":10000,"due_date":"2026-11-24","status":"open"}`)
	if installment.Code != http.StatusCreated {
		t.Fatalf("dev POST parcela = %d %s", installment.Code, installment.Body.String())
	}
	if detail := devRequest(dev, http.MethodGet, "/_dev/finance/titles/"+titleID, ""); detail.Code != http.StatusOK {
		t.Fatalf("dev GET título = %d %s", detail.Code, detail.Body.String())
	}

	// P3-2 (#261): isolamento entre tenants no handler dev efetivamente
	// montado. Um segundo tenant não vê o título nem a lista do primeiro.
	tenantB := uuid.New()
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.tenant (id,name,document,regime,status)
		VALUES ($1,$2,$3,'economic_group','active')`,
		tenantB, "Tenant dev B "+tenantB.String(), "devb-"+tenantB.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), `DELETE FROM identity.tenant WHERE id=$1`, tenantB); err != nil {
			t.Errorf("cleanup tenant dev B: %v", err)
		}
	})
	if rec := devRequestFor(dev, tenantB, http.MethodGet, "/_dev/finance/titles/"+titleID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("dev: tenant B viu título do tenant A: %d %s", rec.Code, rec.Body.String())
	}
	if rec := devRequestFor(dev, tenantB, http.MethodGet, "/_dev/finance/titles", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"titles":[]`) {
		t.Fatalf("dev: lista do tenant B deveria ser vazia: %d %s", rec.Code, rec.Body.String())
	}

	// O escopo global do marcador dev não pode vazar para a rota autenticada.
	// Com o dono restrito a nenhum CNPJ, /v1/finance nega a sessão; o handler
	// dev continua funcionando com o escopo da própria composição.
	if _, err := repo.SetUserFinanceScope(ctxTenant, "fin261-dev-noleak-"+uuid.NewString(),
		provisioned.OwnerUserID, provisioned.OwnerUserID, identity.FinanceScopeRestricted, nil); err != nil {
		t.Fatalf("restringir escopo do dono: %v", err)
	}
	// A mudança de escopo incrementa a versão de permissão; renove a sessão
	// para o middleware avaliar o escopo novo, como o cliente faria.
	status, body, raw = doAuthRequest(t, server.Client(), http.MethodPost, server.URL+"/v1/auth/login",
		map[string]any{"email": "owner.dev@amparius.invalid", "password": password}, "", "")
	if status != http.StatusOK {
		t.Fatalf("login após restringir escopo = %d: %s", status, raw)
	}
	token = asString(t, body, "accessToken")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	dev.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"FINANCE_SCOPE_DENIED"`) {
		t.Fatalf("escopo dev vazou para /v1/finance: %d %s", rec.Code, rec.Body.String())
	}
	if rec := devRequest(dev, http.MethodGet, "/_dev/finance/titles", ""); rec.Code != http.StatusOK {
		t.Fatalf("dev deixou de funcionar após restringir /v1/finance: %d %s", rec.Code, rec.Body.String())
	}
	// #274: as duas rotas de contas bancárias usam ResolveFinanceScopeForTarget;
	// com o dono restrito a nenhum CNPJ e ativo fora do escopo, o middleware
	// deixa o repositório responder 404 opaco (não o 403 do RequireFinanceScope).
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := httptest.NewRecorder()
		path := "/v1/finance/bank-accounts?company_id=" + provisioned.CompanyID.String()
		var body string
		if method == http.MethodPost {
			path = "/v1/finance/bank-accounts"
			body = `{"company_id":"` + provisioned.CompanyID.String() + `","name":"Sem escopo","kind":"checking","bank_code":null,"branch":null,"account_number":null,"opening_balance_cents":0,"opening_balance_at":"2026-12-16"}`
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		if method == http.MethodPost {
			req.Header.Set("Idempotency-Key", "fin274-wiring-restricted")
		}
		dev.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"FINANCE_REFERENCE_NOT_FOUND"`) {
			t.Fatalf("montagem dev restrita: %s %s = %d %s; esperava 404 FINANCE_REFERENCE_NOT_FOUND", method, path, rec.Code, rec.Body.String())
		}
	}
	// #274 §6.1: projeção também usa ResolveFinanceScopeForTarget.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/finance/cash-flow?company_id="+provisioned.CompanyID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	dev.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"FINANCE_REFERENCE_NOT_FOUND"`) {
		t.Fatalf("montagem dev restrita: GET cash-flow = %d %s; esperava 404 FINANCE_REFERENCE_NOT_FOUND", rec.Code, rec.Body.String())
	}
}
