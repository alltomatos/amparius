package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/config"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestAUTH01D1SmokeLoginRefreshLogoutEndToEnd é o critério de aceite 9 de
// AUTH-01D.1: exercita a API Go real (o mesmo buildHandler usado por run(),
// aqui servido por um httptest.NewServer de verdade, com requisições HTTP
// reais sobre loopback) contra um PostgreSQL descartável, do bootstrap de um
// usuário até login, uso de uma rota de negócio protegida, renovação e
// logout — nunca um atalho de autenticação de teste (como o homologGate de
// homolog_control_plane_ui_test.go), já que o objetivo é provar o caminho
// real de /v1/auth/*.
func TestAUTH01D1SmokeLoginRefreshLogoutEndToEnd(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; cleanup exige papel administrativo")
	}

	ctx := context.Background()

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatalf("conectar pool administrativo: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping administrativo: %v", err)
	}

	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatalf("conectar PostgreSQL da célula: %v", err)
	}
	t.Cleanup(database.Close)

	repo, err := identity.NewRepository(database)
	if err != nil {
		t.Fatalf("criar repositório de identidade: %v", err)
	}

	onboardingKey := "auth01d1-smoke-" + uuid.NewString()
	result, err := repo.Onboard(ctx, identity.DevelopmentRequest(onboardingKey))
	if err != nil {
		t.Fatalf("onboard: %v", err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, adminPool, result.TenantID) })

	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("gerar chave de assinatura Ed25519: %v", err)
	}
	seed := base64.StdEncoding.EncodeToString(priv.Seed())

	cfg := config.Config{
		// EnableDevOnboarding fica false de propósito: com ele true,
		// buildHandler monta só as rotas dev-only (/_dev/parties) e nunca as
		// rotas de produção /v1/parties usadas por este smoke test (ver
		// cmd/api/main.go, ramo devOnboardingEnabled). identityRepository é
		// montado nos dois ramos, então /v1/auth/* fica de pé igual.
		Env:                 "production",
		EnableDevOnboarding: false,
		PostgresDSN:         dsn,
		RedisAddr:           "127.0.0.1:1",
		RabbitMQURL:         "amqp://amparius:amparius@127.0.0.1:1/",
		ReadinessTimeout:    200 * time.Millisecond,
		AuthSigningKeySeed:  seed,
		AuthSigningKeyID:    "kid-auth01d1-smoke",
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	buildCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	handler, closeHandler, err := buildHandler(buildCtx, cfg, logger, nil)
	if err != nil {
		t.Fatalf("buildHandler: %v", err)
	}
	t.Cleanup(closeHandler)

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := server.Client()

	password := "Senha-Smoke-" + uuid.NewString()

	ctxTenant := db.WithTenant(ctx, result.TenantID)
	bootstrapToken, _, err := repo.IssueCredentialToken(ctxTenant, result.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatalf("emitir token de bootstrap: %v", err)
	}

	// 1) POST /v1/auth/bootstrap/complete — ativa a senha real e abre a
	// primeira sessão (mesmo caminho HTTP que o cliente web usaria).
	status, body, raw := doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/bootstrap/complete",
		map[string]any{"token": bootstrapToken, "password": password, "companyId": result.CompanyID.String()}, "", "")
	if status != http.StatusOK {
		t.Fatalf("POST /v1/auth/bootstrap/complete = %d, esperado 200: %s", status, raw)
	}
	if asString(t, body, "accessToken") == "" {
		t.Fatalf("bootstrap/complete sem accessToken: %s", raw)
	}

	// 2) POST /v1/auth/login — credenciais reais, sem companyId (resolve
	// sozinho: o owner tem só uma empresa vinculada).
	status, body, raw = doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/login",
		map[string]any{"email": "owner.dev@amparius.invalid", "password": password}, "", "")
	if status != http.StatusOK {
		t.Fatalf("POST /v1/auth/login = %d, esperado 200: %s", status, raw)
	}
	accessToken := asString(t, body, "accessToken")
	refreshToken := asString(t, body, "refreshToken")
	if accessToken == "" || refreshToken == "" {
		t.Fatalf("login sem accessToken/refreshToken: %s", raw)
	}

	// 3) GET /v1/parties — rota de negócio protegida, só com o accessToken do
	// login real (prova que o Bearer emitido pelo emissor de tenant passa
	// pelo RBAC real e chega ao handler de produção de party).
	status, _, raw = doAuthRequest(t, client, http.MethodGet, server.URL+"/v1/parties?q=smoke&limit=5", nil, accessToken, "")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/parties com accessToken do login = %d, esperado 200: %s", status, raw)
	}

	// 4) POST /v1/auth/refresh — renova a sessão com o refreshToken real.
	status, body, raw = doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/refresh",
		map[string]any{"refreshToken": refreshToken}, "", "refresh-"+uuid.NewString())
	if status != http.StatusOK {
		t.Fatalf("POST /v1/auth/refresh = %d, esperado 200: %s", status, raw)
	}
	refreshedAccessToken := asString(t, body, "accessToken")
	refreshedRefreshToken := asString(t, body, "refreshToken")
	if refreshedAccessToken == "" || refreshedRefreshToken == "" {
		t.Fatalf("refresh sem accessToken/refreshToken: %s", raw)
	}
	if refreshedAccessToken == accessToken {
		t.Fatal("refresh devolveu o mesmo accessToken da sessão anterior")
	}

	// 5) GET /v1/parties de novo, agora com o accessToken renovado: prova que
	// o novo token emitido pelo refresh real é de fato usável.
	status, _, raw = doAuthRequest(t, client, http.MethodGet, server.URL+"/v1/parties?q=smoke&limit=5", nil, refreshedAccessToken, "")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/parties com accessToken renovado = %d, esperado 200: %s", status, raw)
	}

	// 6) POST /v1/auth/logout — encerra a sessão renovada no servidor real.
	status, _, raw = doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/logout",
		map[string]any{"refreshToken": refreshedRefreshToken}, refreshedAccessToken, "")
	if status != http.StatusNoContent {
		t.Fatalf("POST /v1/auth/logout = %d, esperado 204: %s", status, raw)
	}

	// 7) O refreshToken revogado pelo logout não pode mais renovar sessão —
	// prova que o logout teve efeito real no servidor, não só no cliente.
	status, body, raw = doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/refresh",
		map[string]any{"refreshToken": refreshedRefreshToken}, "", "refresh-pos-logout-"+uuid.NewString())
	if status != http.StatusUnauthorized || body["code"] != "REFRESH_INVALID" {
		t.Fatalf("POST /v1/auth/refresh após logout = %d %v, esperado 401 REFRESH_INVALID: %s", status, body["code"], raw)
	}
}

// cleanupAuth01D1Tenant remove o tenant sintético criado por este teste. A
// ordem respeita as FKs da migration 0041 (credential_token, login_audit e
// refresh_token referenciam identity.app_user), igual ao cleanup já usado em
// internal/modules/identity/login_integration_test.go.
func cleanupAuth01D1Tenant(t *testing.T, adminPool *pgxpool.Pool, tenantID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tx, err := adminPool.Begin(ctx)
	if err != nil {
		t.Errorf("cleanup: abrir transação administrativa: %v", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	statements := []string{
		"DELETE FROM identity.credential_token WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.login_audit WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.refresh_token WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.company_registration_audit WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
		// user_group/group_permission/access_group referenciam app_user e passaram
		// a existir em todo onboarding (migration 0051, RBAC-01B): saem antes.
		"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
	}
	ids := []uuid.UUID{tenantID}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement, ids); err != nil {
			t.Errorf("cleanup: %s: %v", statement, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Errorf("cleanup: commit: %v", err)
	}
}

// doAuthRequest faz uma requisição HTTP real contra o servidor de teste e
// devolve status, corpo decodificado (quando é um objeto JSON) e corpo bruto
// para mensagens de erro. body == nil não envia corpo; bearer/idempotencyKey
// vazios omitem os cabeçalhos correspondentes.
func doAuthRequest(t *testing.T, client *http.Client, method, url string, payload any, bearer, idempotencyKey string) (status int, parsed map[string]any, raw []byte) {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("montar corpo de %s %s: %v", method, url, err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("montar requisição %s %s: %v", method, url, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ler corpo de %s %s: %v", method, url, err)
	}
	parsed = map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &parsed)
	}
	return resp.StatusCode, parsed, raw
}

func asString(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key].(string)
	if !ok {
		t.Fatalf("campo %q ausente ou não é string: %#v", key, m)
	}
	return v
}
