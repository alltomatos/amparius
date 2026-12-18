package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type cashA2Fixture struct {
	tenant, other                  identity.OnboardingResult
	companyB, companyC             uuid.UUID
	pointA, pointB, pointC, legacy uuid.UUID
	sessionAOpen                   uuid.UUID
	sessionAClosed                 uuid.UUID
	sessionAClosed2                uuid.UUID
	sessionBOpen                   uuid.UUID
	sessionBClosed                 uuid.UUID
	sessionCClosed                 uuid.UUID
	sessionLegacy                  uuid.UUID
	sessionAApproval               uuid.UUID
	batchA, batchB, batchC         uuid.UUID
	batchAClosed                   uuid.UUID
	titleB, installmentB           uuid.UUID
	installmentB2                  uuid.UUID
	accountA, accountB             uuid.UUID
	crossPaymentKey                string
	pool                           *pgxpool.Pool
	database                       *db.DB
	ctx                            context.Context
	repo                           *finance.Repository
}

func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

func setupCashA2(t *testing.T) *cashA2Fixture {
	t.Helper()
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin261-a2-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	other, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin261-a2-other-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupCashA2(t, admin, []uuid.UUID{tenant.TenantID, other.TenantID})
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}
	f := &cashA2Fixture{
		tenant: tenant, other: other, companyB: uuid.New(), companyC: uuid.New(),
		pool: admin, database: database, ctx: ctx, repo: repo,
	}
	for _, c := range []struct {
		id, tenantID uuid.UUID
		doc, name    string
	}{
		{f.companyB, tenant.TenantID, "11.222.333/0401-60", "Empresa B caixa"},
		{f.companyC, other.TenantID, "11.444.777/0401-90", "Empresa C caixa externa"},
	} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.company (id,tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,$4,'funeral','active')`, c.id, c.tenantID, c.doc, c.name); err != nil {
			t.Fatal(err)
		}
	}

	insertPoint := func(tenantID uuid.UUID, company *uuid.UUID, code, name string) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_point (id,tenant_id,company_id,code,name,status)
			VALUES ($1,$2,$3,$4,$5,'active')`, id, tenantID, company, code, name); err != nil {
			t.Fatalf("ponto %s: %v", code, err)
		}
		return id
	}
	f.pointA = insertPoint(tenant.TenantID, &tenant.CompanyID, "pa", "Ponto A")
	f.pointB = insertPoint(tenant.TenantID, &f.companyB, "pb", "Ponto B")
	f.pointC = insertPoint(other.TenantID, &f.companyC, "pc", "Ponto C")
	f.legacy = insertPoint(tenant.TenantID, nil, "legacy", "Caixa legado")

	insertSession := func(tenantID, userID, pointID uuid.UUID, status string, requiresApproval bool, counted int64) uuid.UUID {
		id := uuid.New()
		var user any = userID
		if userID == uuid.Nil {
			user = nil
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_session
			(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,expected_amount,counted_amount,difference_amount,requires_approval)
			VALUES ($1,$2,$3,100.00,$4,$5,now(),
				CASE WHEN $4='closed' THEN now() END,
				CASE WHEN $4='closed' THEN 100.00 END,
				CASE WHEN $4='closed' THEN $6::numeric END,
				CASE WHEN $4='closed' THEN $6::numeric - 100.00 END,
				$7)`,
			id, tenantID, user, status, pointID, money(counted), requiresApproval); err != nil {
			t.Fatalf("sessão %s: %v", status, err)
		}
		if status == "closed" {
			if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_session_count (tenant_id,session_id,method,counted_amount)
				VALUES ($1,$2,'cash',$3::numeric)`, tenantID, id, money(counted)); err != nil {
				t.Fatalf("contagem da sessão: %v", err)
			}
		}
		return id
	}
	f.sessionAOpen = insertSession(tenant.TenantID, tenant.OwnerUserID, f.pointA, "open", false, 0)
	f.sessionAClosed = insertSession(tenant.TenantID, tenant.OwnerUserID, f.pointA, "closed", false, 100)
	f.sessionAClosed2 = insertSession(tenant.TenantID, tenant.OwnerUserID, f.pointA, "closed", false, 100)
	f.sessionBOpen = insertSession(tenant.TenantID, uuid.Nil, f.pointB, "open", false, 0)
	f.sessionBClosed = insertSession(tenant.TenantID, tenant.OwnerUserID, f.pointB, "closed", false, 100)
	f.sessionCClosed = insertSession(other.TenantID, other.OwnerUserID, f.pointC, "closed", false, 100)
	f.sessionLegacy = insertSession(tenant.TenantID, tenant.OwnerUserID, f.legacy, "closed", false, 100)
	f.sessionAApproval = insertSession(tenant.TenantID, tenant.OwnerUserID, f.pointA, "closed", true, 90)

	insertBatch := func(tenantID, companyID, sessionID uuid.UUID, suffix string, closed bool) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_batch
			(id,tenant_id,company_id,status,expected_amount,counted_amount,difference_amount,idempotency_key)
			VALUES ($1,$2,$3,'draft',100.00,100.00,0.00,$4)`, id, tenantID, companyID, "a2-batch-"+suffix); err != nil {
			t.Fatalf("lote %s: %v", suffix, err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_batch_item
			(tenant_id,batch_id,session_id,expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,100.00,100.00,0.00)`, tenantID, id, sessionID); err != nil {
			t.Fatalf("item do lote %s: %v", suffix, err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_batch_method
			(tenant_id,batch_id,method,expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,'cash',100.00,100.00,0.00)`, tenantID, id); err != nil {
			t.Fatalf("método do lote %s: %v", suffix, err)
		}
		if closed {
			if _, err := admin.Exec(ctx, `UPDATE finance.cash_batch SET status='closed', closed_at=now(),
				closed_by=$3 WHERE tenant_id=$1 AND id=$2`, tenantID, id, uuid.New()); err != nil {
				t.Fatalf("fechar lote %s: %v", suffix, err)
			}
		}
		return id
	}
	f.batchA = insertBatch(tenant.TenantID, tenant.CompanyID, f.sessionAClosed, "a", false)
	f.batchAClosed = insertBatch(tenant.TenantID, tenant.CompanyID, f.sessionAClosed2, "a-closed", true)
	f.batchB = insertBatch(tenant.TenantID, f.companyB, f.sessionBClosed, "b", true)
	f.batchC = insertBatch(other.TenantID, f.companyC, f.sessionCClosed, "c", false)

	f.titleB = uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, f.titleB, tenant.TenantID, f.companyB); err != nil {
		t.Fatal(err)
	}
	f.installmentB = uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, f.installmentB, tenant.TenantID, f.titleB); err != nil {
		t.Fatal(err)
	}
	f.installmentB2 = uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,2,100.00,current_date,'open')`, f.installmentB2, tenant.TenantID, f.titleB); err != nil {
		t.Fatal(err)
	}
	insertAccount := func(tenantID, companyID uuid.UUID, name string) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.bank_account (id,tenant_id,company_id,name,kind,status)
			VALUES ($1,$2,$3,$4,'checking','active')`, id, tenantID, companyID, name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.accountA = insertAccount(tenant.TenantID, tenant.CompanyID, "Conta A")
	f.accountB = insertAccount(tenant.TenantID, f.companyB, "Conta B")
	// Pagamento inconsistente criado fora da aplicação (título B com sessão e
	// conta de A) para provar que o replay revalida as referências.
	f.crossPaymentKey = "a2-cross-replay-" + uuid.NewString()
	if _, err := admin.Exec(ctx, `INSERT INTO finance.payment
		(id,tenant_id,installment_id,bank_account_id,amount,principal_amount,paid_at,method,idempotency_key,session_id)
		VALUES ($1,$2,$3,$4,100.00,100.00,now(),'pix',$5,$6)`,
		uuid.New(), tenant.TenantID, f.installmentB, f.accountA, f.crossPaymentKey, f.sessionAOpen); err != nil {
		t.Fatal(err)
	}
	return f
}

func cashCtx(tenantID, companyID uuid.UUID, scope platformauth.FinanceCompanyScope) context.Context {
	return platformauth.WithFinanceScope(db.WithCompany(db.WithTenant(context.Background(), tenantID), companyID), scope)
}

func cashScopeHTTP(t *testing.T, repo *finance.Repository, tenantID, companyID uuid.UUID, scope platformauth.FinanceCompanyScope) http.Handler {
	t.Helper()
	resolver := scopeHTTPResolver{scope: scope}
	gate := scopeHTTPGate{principal: scopeHTTPPrincipal(tenantID, companyID), token: "token"}
	mux := http.NewServeMux()
	for _, route := range finance.AuthenticatedRoutes(repo) {
		handler := platformauth.RequireFinanceScope(resolver)(route.Handler)
		handler = platformauth.Require(gate, route.Permission, nil)(handler)
		mux.Handle(route.Pattern, handler)
	}
	return mux
}

func cashDo(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func cashListIDs(t *testing.T, rec *httptest.ResponseRecorder) map[string]bool {
	t.Helper()
	var envelope struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("lista não JSON: %s", rec.Body.String())
	}
	ids := map[string]bool{}
	for _, item := range envelope.Items {
		ids[fmt.Sprint(item["id"])] = true
	}
	return ids
}

func TestCashScopeHTTPPostgres(t *testing.T) {
	f := setupCashA2(t)
	global := platformauth.FinanceCompanyScope{Global: true}
	restrictedB := platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.companyB}}
	restrictedAB := platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID, f.companyB}}
	empty := platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}}

	handlerB := cashScopeHTTP(t, f.repo, f.tenant.TenantID, f.companyB, restrictedB)
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions", ""); rec.Code != http.StatusOK {
		t.Fatalf("sessões restrito B: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.sessionBClosed.String()] || ids[f.sessionAClosed.String()] || ids[f.sessionLegacy.String()] || ids[f.sessionCClosed.String()] {
		t.Fatalf("sessões restrito B: %v", ids)
	}
	// #261-A2 P2-2: fora do escopo é opaco — mesmo 404 FINANCE_REFERENCE_NOT_FOUND
	// da referência ausente, igual à equivalência já exigida na decisão de
	// aprovação do #261 (approval_scope_http_test.go).
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionAClosed.String(), ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
		t.Fatalf("detalhe A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionLegacy.String(), ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
		t.Fatalf("legado no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionCClosed.String(), ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
		t.Fatalf("tenant externo: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionAClosed.String()+"/movements", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("movimentos A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionAClosed.String()+"/reconciliation", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("conciliação A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-points", ""); rec.Code != http.StatusOK {
		t.Fatalf("pontos restrito B: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.pointB.String()] || ids[f.pointA.String()] || ids[f.legacy.String()] {
		t.Fatalf("pontos restrito B: %v", ids)
	}
	if rec := cashDo(t, handlerB, http.MethodPatch, "/v1/finance/cash-points/"+f.pointA.String(), `{"status":"inactive","expected_version":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PATCH ponto A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-batches", ""); rec.Code != http.StatusOK {
		t.Fatalf("lotes restrito B: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.batchB.String()] || ids[f.batchA.String()] || ids[f.batchC.String()] {
		t.Fatalf("lotes restrito B: %v", ids)
	}
	if rec := cashDo(t, handlerB, http.MethodGet, "/v1/finance/cash-batches/"+f.batchA.String(), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("lote A no restrito B: %d %s", rec.Code, rec.Body.String())
	}

	// Escritas negadas antes de qualquer efeito — opaco (404) quando o alvo
	// é só invisível ao escopo; abrir sessão em ponto de A é esse caso.
	if rec := cashDo(t, handlerB, http.MethodPost, "/v1/finance/cash-sessions", `{"opening_amount_cents":100,"point_id":"`+f.pointA.String()+`"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("abrir sessão em A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodPost, "/v1/finance/cash-movements", `{"session_id":"`+f.sessionAOpen.String()+`","kind":"in","amount_cents":10,"reason":"teste"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("movimento em A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerB, http.MethodPost, "/v1/finance/cash-sessions/"+f.sessionAOpen.String()+"/close", `{"counted_amount_cents":100}`); rec.Code != http.StatusNotFound {
		t.Fatalf("fechar A no restrito B: %d %s", rec.Code, rec.Body.String())
	}
	// Sessão de A é invisível ao restrito B: opaco (404), igual a inexistente.
	if rec := cashDo(t, handlerB, http.MethodPost, "/v1/finance/cash-batches", `{"session_ids":["`+f.sessionAClosed.String()+`"]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("lote com sessão A no restrito B: %d %s", rec.Code, rec.Body.String())
	}

	// Restrito A+B enxerga A e B, não o legado nem o tenant externo.
	handlerAB := cashScopeHTTP(t, f.repo, f.tenant.TenantID, f.tenant.CompanyID, restrictedAB)
	if rec := cashDo(t, handlerAB, http.MethodGet, "/v1/finance/cash-sessions", ""); rec.Code != http.StatusOK {
		t.Fatalf("sessões A+B: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.sessionAClosed.String()] || !ids[f.sessionBClosed.String()] || ids[f.sessionLegacy.String()] || ids[f.sessionCClosed.String()] {
		t.Fatalf("sessões A+B: %v", ids)
	}
	if rec := cashDo(t, handlerAB, http.MethodGet, "/v1/finance/cash-points", ""); rec.Code != http.StatusOK {
		t.Fatalf("pontos A+B: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.pointA.String()] || !ids[f.pointB.String()] || ids[f.legacy.String()] {
		t.Fatalf("pontos A+B: %v", ids)
	}

	// Global enxerga todo o tenant, inclusive o legado, nunca outro tenant.
	handlerGlobal := cashScopeHTTP(t, f.repo, f.tenant.TenantID, f.companyB, global)
	if rec := cashDo(t, handlerGlobal, http.MethodGet, "/v1/finance/cash-sessions", ""); rec.Code != http.StatusOK {
		t.Fatalf("sessões global: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.sessionAClosed.String()] || !ids[f.sessionLegacy.String()] || ids[f.sessionCClosed.String()] {
		t.Fatalf("sessões global: %v", ids)
	}
	if rec := cashDo(t, handlerGlobal, http.MethodGet, "/v1/finance/cash-sessions/"+f.sessionLegacy.String(), ""); rec.Code != http.StatusOK {
		t.Fatalf("detalhe legado global: %d %s", rec.Code, rec.Body.String())
	}
	if rec := cashDo(t, handlerGlobal, http.MethodGet, "/v1/finance/cash-points", ""); rec.Code != http.StatusOK {
		t.Fatalf("pontos global: %d %s", rec.Code, rec.Body.String())
	} else if ids := cashListIDs(t, rec); !ids[f.pointA.String()] || !ids[f.pointB.String()] || !ids[f.legacy.String()] {
		t.Fatalf("pontos global: %v", ids)
	}

	// Restrito vazio: o middleware nega a sessão (empresa ativa fora do
	// escopo) e o repositório devolve listas vazias.
	handlerEmpty := cashScopeHTTP(t, f.repo, f.tenant.TenantID, f.companyB, empty)
	for _, path := range []string{"/v1/finance/cash-sessions", "/v1/finance/cash-points", "/v1/finance/cash-batches"} {
		if rec := cashDo(t, handlerEmpty, http.MethodGet, path, ""); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "FINANCE_SCOPE_DENIED") {
			t.Fatalf("restrito vazio %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	// Restrito vazio é a negativa da empresa ativa pelo middleware (sessão
	// sem CNPJ permitido), não a visibilidade de um recurso específico —
	// continua 403 FINANCE_SCOPE_DENIED, diferente do alvo opaco acima.
	if items, _, err := f.repo.ListCashSessionPage(cashCtx(f.tenant.TenantID, f.companyB, empty), finance.CashSessionFilter{}); err != nil || len(items) != 0 {
		t.Fatalf("repositório restrito vazio: %v (%v)", items, err)
	}
	if points, err := f.repo.ListCashPoints(cashCtx(f.tenant.TenantID, f.companyB, empty)); err != nil || len(points) != 0 {
		t.Fatalf("pontos restrito vazio: %v (%v)", points, err)
	}
	if batches, err := f.repo.ListCashBatches(cashCtx(f.tenant.TenantID, f.companyB, empty), "", 0); err != nil || len(batches) != 0 {
		t.Fatalf("lotes restrito vazio: %v (%v)", batches, err)
	}
}

func TestCashScopeMutationsPostgres(t *testing.T) {
	f := setupCashA2(t)
	globalB := cashCtx(f.tenant.TenantID, f.companyB, platformauth.FinanceCompanyScope{Global: true})
	restrictedB := cashCtx(f.tenant.TenantID, f.companyB, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.companyB}})
	restrictedA := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID}})

	count := func(query string) int {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(f.ctx, query, f.tenant.TenantID).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}
	before := map[string]int{
		"batches":   count(`SELECT count(*) FROM finance.cash_batch WHERE tenant_id=$1`),
		"movements": count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`),
		"approvals": count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`),
		"payments":  count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`),
		"audit":     count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND outcome='success'`),
		"outbox":    count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1`),
	}

	// Lote com sessão de outra empresa: rejeitado, sem lote novo.
	if _, err := f.repo.CreateCashBatch(globalB, "a2-cross-batch-"+uuid.NewString(), finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{f.sessionAClosed},
	}); err == nil {
		t.Fatal("lote com sessão de A deveria ser recusado")
	}
	// Importação com destino fora da empresa do lote: rejeitada.
	if _, err := f.repo.ImportCashBatch(globalB, f.batchB, f.sessionAOpen, f.tenant.OwnerUserID); err == nil {
		t.Fatal("importação com destino de A deveria ser recusada")
	}
	// Pagamento com sessão de A e conta de B: rejeitado antes de gravar.
	if _, _, _, err := f.repo.SettlePayableInstallment(globalB, "a2-cross-pay-"+uuid.NewString(), f.installmentB,
		f.companyB, f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionAOpen, uuid.Nil); err == nil {
		t.Fatal("pagamento com sessão de A deveria ser recusado")
	}
	// Pagamento com sessão de B e conta de A: rejeitado.
	if _, _, _, err := f.repo.SettlePayableInstallment(globalB, "a2-cross-pay2-"+uuid.NewString(), f.installmentB,
		f.companyB, f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountA, f.sessionBOpen, uuid.Nil); err == nil {
		t.Fatal("pagamento com conta de A deveria ser recusado")
	}
	// Pedido de aprovação cash_close de A no restrito B: negado.
	if _, err := f.repo.RequestCashCloseApproval(restrictedB, "a2-close-approval-"+uuid.NewString(), f.sessionAApproval, f.tenant.OwnerUserID); err == nil {
		t.Fatal("aprovação de fechamento de A no restrito B deveria ser negada")
	}
	// Demais alvos de Caixa de A no restrito B: negados antes de qualquer
	// leitura/escrita.
	if _, err := f.repo.GetCashSessionByID(restrictedB, f.sessionAClosed); err == nil {
		t.Fatal("detalhe de sessão A no restrito B deveria ser negado")
	}
	if _, err := f.repo.GetCashReconciliation(restrictedB, f.sessionAClosed); err == nil {
		t.Fatal("conciliação de A no restrito B deveria ser negada")
	}
	if _, err := f.repo.ListCashMovements(restrictedB, f.sessionAClosed, 0); err == nil {
		t.Fatal("movimentos de A no restrito B deveriam ser negados")
	}
	if _, err := f.repo.GetCashBatch(restrictedB, f.batchA); err == nil {
		t.Fatal("lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.AddCashBatchSession(restrictedB, f.batchA, 1, f.sessionAClosed, uuid.Nil); err == nil {
		t.Fatal("adicionar sessão ao lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.ReleaseCashBatchSession(restrictedB, f.batchA, 1, f.sessionAClosed); err == nil {
		t.Fatal("liberar sessão do lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.CountCashBatch(restrictedB, f.batchA, 1, nil, nil); err == nil {
		t.Fatal("contar lote A no restrito B deveria ser negado")
	}
	if _, _, err := f.repo.CloseCashBatch(restrictedB, f.batchA, 1, f.tenant.OwnerUserID); err == nil {
		t.Fatal("fechar lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.CancelCashBatch(restrictedB, f.batchA, 1); err == nil {
		t.Fatal("cancelar lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.ImportCashBatch(restrictedB, f.batchA, uuid.Nil, f.tenant.OwnerUserID); err == nil {
		t.Fatal("importar lote A no restrito B deveria ser negado")
	}
	if _, err := f.repo.ImportCashBatch(restrictedB, f.batchAClosed, f.sessionAOpen, f.tenant.OwnerUserID); err == nil {
		t.Fatal("importar lote A fechado no restrito B deveria ser negado")
	}
	if _, _, err := f.repo.CloseCashSession(restrictedB, f.sessionAOpen, "a2-close-"+uuid.NewString(), finance.CashClosure{CountedCents: 100, UserID: f.tenant.OwnerUserID}); err == nil {
		t.Fatal("fechar sessão A no restrito B deveria ser negado")
	}
	if _, err := f.repo.RecordCashMovement(restrictedB, "a2-move-"+uuid.NewString(), finance.CashMovement{
		SessionID: f.sessionAOpen, Kind: "in", AmountCents: 10, Reason: "teste", ActorUserID: f.tenant.OwnerUserID,
	}); err == nil {
		t.Fatal("movimento em A no restrito B deveria ser negado")
	}
	if _, err := f.repo.OpenCashSession(restrictedB, "a2-open-"+uuid.NewString(), finance.CashSession{
		UserID: f.tenant.OwnerUserID, PointID: f.pointA,
	}); err == nil {
		t.Fatal("abrir sessão em A no restrito B deveria ser negado")
	}
	if _, err := f.repo.CreateCashPoint(restrictedB, finance.CashPoint{
		CompanyID: f.tenant.CompanyID, Code: "a2-neg", Name: "Negado", Status: "active",
	}); err == nil {
		t.Fatal("criar ponto de A no restrito B deveria ser negado")
	}
	// Replay de pagamento cujo registro referencia sessão/conta de A: o
	// escopo restrito B revalida o recurso e nega o replay.
	if _, err := f.repo.CreatePaymentIdempotent(restrictedB, f.crossPaymentKey, finance.Payment{
		InstallmentID: f.installmentB, CashSessionID: f.sessionAOpen, BankAccountID: f.accountA,
		AmountCents: 10000, Method: "pix", PaidAt: time.Time{},
	}); err == nil {
		t.Fatal("replay de pagamento com sessão/conta de A no restrito B deveria ser negado")
	}

	after := map[string]int{
		"batches":   count(`SELECT count(*) FROM finance.cash_batch WHERE tenant_id=$1`),
		"movements": count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`),
		"approvals": count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`),
		"payments":  count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`),
		"audit":     count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND outcome='success'`),
		"outbox":    count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1`),
	}
	for key, value := range before {
		if after[key] != value {
			t.Fatalf("negativa alterou %s: antes=%d depois=%d", key, value, after[key])
		}
	}

	// Aprovação global do fechamento de A é permitida e o replay no escopo
	// restrito a B é negado sem novo pedido.
	// Existing offline requests can be replayed globally, but not after scope narrows.
	key := "a2-close-global-" + uuid.NewString()
	approvalID := seedLegacyCashCloseApproval(t, f.pool, f.tenant.TenantID, f.tenant.CompanyID, f.sessionAApproval, f.tenant.OwnerUserID, key)
	approval, err := f.repo.RequestCashCloseApproval(globalB, key, f.sessionAApproval, f.tenant.OwnerUserID)
	if err != nil || approval.ID != approvalID {
		t.Fatalf("replay global de A: %v / %v", approval.ID, err)
	}
	approvalsAfter := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`)
	if _, err := f.repo.RequestCashCloseApproval(restrictedB, key, f.sessionAApproval, f.tenant.OwnerUserID); err == nil {
		t.Fatal("replay no restrito B deveria ser negado")
	}
	if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`); got != approvalsAfter {
		t.Fatalf("replay negado criou aprovação: %d -> %d", approvalsAfter, got)
	}
	_ = approval

	// Criação de pagamento no global e replay após revogação para A: negado
	// e sem novo pagamento.
	payKey := "a2-pay-revoke-" + uuid.NewString()
	if _, err := f.repo.CreatePaymentIdempotent(globalB, payKey, finance.Payment{
		InstallmentID: f.installmentB2, CashSessionID: f.sessionBOpen, BankAccountID: f.accountB,
		AmountCents: 10000, Method: "pix", PaidAt: time.Now(),
	}); err != nil {
		t.Fatalf("pagamento global: %v", err)
	}
	paymentsAfter := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	if _, err := f.repo.CreatePaymentIdempotent(restrictedA, payKey, finance.Payment{
		InstallmentID: f.installmentB2, CashSessionID: f.sessionBOpen, BankAccountID: f.accountB,
		AmountCents: 10000, Method: "pix", PaidAt: time.Now(),
	}); err == nil {
		t.Fatal("replay após revogação deveria ser negado")
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != paymentsAfter {
		t.Fatalf("replay negado criou pagamento: %d -> %d", paymentsAfter, got)
	}
}

// TestCashScopeApprovedSettlementReplayPostgres cobre o P1-1 do reteste da
// A2 (issue261-a2-caixa-07783d5-parecer.md): o ramo de replay de
// SettlePayableInstallment, que antes devolvia o pagamento armazenado sem
// revalidar sessão/conta persistidas. Cobre vínculo válido, vínculo
// histórico fora do alcance, vínculos divergentes (visível, empresa
// diferente) e revogação — todos pelo POST /payments montado.
func TestCashScopeApprovedSettlementReplayPostgres(t *testing.T) {
	f := setupCashA2(t)
	count := func(query string) int {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(f.ctx, query, f.tenant.TenantID).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}
	insertApproval := func(subjectID, companyID uuid.UUID) uuid.UUID {
		id := uuid.New()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.approval
			(id,tenant_id,company_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
			VALUES ($1,$2,$3,'payment_release','installment',$4,100.00,'above_threshold',$5,$6)`,
			id, f.tenant.TenantID, companyID, subjectID, f.tenant.OwnerUserID, "a2-appr-"+uuid.NewString()); err != nil {
			t.Fatalf("aprovação fixture: %v", err)
		}
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.approval_decision
			(tenant_id,approval_id,decision,decided_by) VALUES ($1,$2,'approved',$3)`,
			f.tenant.TenantID, id, uuid.New()); err != nil {
			t.Fatalf("decisão fixture: %v", err)
		}
		return id
	}
	insertInstallment := func() uuid.UUID {
		id := uuid.New()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
			VALUES ($1,$2,$3,(SELECT COALESCE(max(number),0)+1 FROM finance.installment WHERE tenant_id=$2 AND title_id=$3),100.00,current_date,'open')`,
			id, f.tenant.TenantID, f.titleB); err != nil {
			t.Fatalf("parcela fixture: %v", err)
		}
		return id
	}
	// Parcelas próprias, sem o pagamento cruzado já consumido pelo fixture
	// compartilhado (installmentB/installmentB2 são usados por outros
	// testes de mutação com o mesmo título).
	installmentValid := insertInstallment()
	installmentHistoric := insertInstallment()
	installmentSameSession := insertInstallment()

	// Segunda sessão aberta de B, para provar que o replay rejeita a troca de
	// vínculo mesmo dentro do mesmo CNPJ (item 1 do reteste cc0c0e2).
	sessionBOpen2 := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at)
		VALUES ($1,$2,NULL,100.00,'open',$3,now())`,
		sessionBOpen2, f.tenant.TenantID, f.pointB); err != nil {
		t.Fatalf("segunda sessão aberta de B: %v", err)
	}

	global := cashCtx(f.tenant.TenantID, f.companyB, platformauth.FinanceCompanyScope{Global: true})
	restrictedB := cashCtx(f.tenant.TenantID, f.companyB, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.companyB}})
	restrictedAB := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID, f.companyB}})
	restrictedEmpty := cashCtx(f.tenant.TenantID, f.companyB, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})

	// Vínculo válido: cria no global e repete no restrito B que ainda
	// enxerga a empresa — replay devolve o mesmo pagamento.
	approvalValid := insertApproval(installmentValid, f.companyB)
	keyValid := "a2-settle-valid-" + uuid.NewString()
	// paidAtValid é reenviado igual no replay: com paid_at explícito, o
	// contrato de replay (rework #4) compara o instante informado, então o
	// mesmo valor precisa ir nas duas chamadas para o replay ser aceito.
	paidAtValid := time.Now()
	payment, _, _, err := f.repo.SettlePayableInstallment(global, keyValid, installmentValid, f.companyB,
		f.tenant.OwnerUserID, 10000, paidAtValid, "pix", "", f.accountB, f.sessionBOpen, approvalValid)
	if err != nil {
		t.Fatalf("baixa aprovada: %v", err)
	}
	before := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	replay, _, _, err := f.repo.SettlePayableInstallment(restrictedB, keyValid, installmentValid, f.companyB,
		f.tenant.OwnerUserID, 10000, paidAtValid, "pix", "", f.accountB, f.sessionBOpen, approvalValid)
	if err != nil {
		t.Fatalf("replay de vínculo válido deveria ser aceito: %v", err)
	}
	if replay.ID != payment.ID {
		t.Fatalf("replay de vínculo válido devolveu outro pagamento: %s != %s", replay.ID, payment.ID)
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("replay de vínculo válido gravou pagamento novo: %d -> %d", before, got)
	}

	// Item 1 (reteste cc0c0e2): mesma chave, mesma empresa (B), mas sessão
	// diferente da gravada — contrato de baixa vinculada
	// (finance-titles-payments-v1.md) exige conflito, nunca o pagamento
	// original com outro vínculo implícito.
	approvalSameSession := insertApproval(installmentSameSession, f.companyB)
	keySameSession := "a2-settle-session-conflict-" + uuid.NewString()
	paymentSameSession, _, _, err := f.repo.SettlePayableInstallment(global, keySameSession, installmentSameSession, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionBOpen, approvalSameSession)
	if err != nil {
		t.Fatalf("baixa aprovada 3: %v", err)
	}
	before = count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	if _, _, _, err := f.repo.SettlePayableInstallment(global, keySameSession, installmentSameSession, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, sessionBOpen2, approvalSameSession); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com sessão divergente deveria ser IDEMPOTENCY_CONFLICT: %v", err)
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("replay com sessão divergente gravou/alterou pagamento: %d -> %d", before, got)
	}
	var persistedSession uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT session_id FROM finance.payment WHERE tenant_id=$1 AND id=$2`,
		f.tenant.TenantID, paymentSameSession.ID).Scan(&persistedSession); err != nil {
		t.Fatalf("verificar sessão persistida: %v", err)
	}
	if persistedSession != f.sessionBOpen {
		t.Fatalf("replay negado alterou a sessão persistida: %s", persistedSession)
	}

	// Mesmo cenário pela montagem real de POST /v1/finance/payments, com
	// Idempotency-Key fixa repetida e corpo com sessão divergente. O
	// principal precisa de um user_id real (FK de finance.payment/approval),
	// diferente do uuid.New() opaco de scopeHTTPPrincipal.
	handlerCompanyBPrincipal := platformauth.Principal{
		Subject: "scope-http", UserID: f.tenant.OwnerUserID, TenantID: f.tenant.TenantID,
		CompanyID: f.companyB, MFAAuthenticated: true,
	}
	handlerCompanyBResolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{Global: true}}
	handlerCompanyBGate := scopeHTTPGate{principal: handlerCompanyBPrincipal, token: "token"}
	handlerCompanyBMux := http.NewServeMux()
	for _, route := range finance.AuthenticatedRoutes(f.repo) {
		h := platformauth.RequireFinanceScope(handlerCompanyBResolver)(route.Handler)
		h = platformauth.Require(handlerCompanyBGate, route.Permission, nil)(h)
		handlerCompanyBMux.Handle(route.Pattern, h)
	}
	handlerCompanyB := handlerCompanyBMux
	installmentHTTP := insertInstallment()
	approvalHTTP := insertApproval(installmentHTTP, f.companyB)
	keyHTTP := "a2-settle-http-session-conflict-" + uuid.NewString()
	bodyHTTP := fmt.Sprintf(`{"installment_id":%q,"bank_account_id":%q,"amount_cents":10000,"method":"pix","cash_session_id":%q,"approval_id":%q}`,
		installmentHTTP, f.accountB, f.sessionBOpen, approvalHTTP)
	reqFirst := httptest.NewRequest(http.MethodPost, "/v1/finance/payments", strings.NewReader(bodyHTTP))
	reqFirst.Header.Set("Authorization", "Bearer token")
	reqFirst.Header.Set("Idempotency-Key", keyHTTP)
	recFirst := httptest.NewRecorder()
	handlerCompanyB.ServeHTTP(recFirst, reqFirst)
	if recFirst.Code != http.StatusOK && recFirst.Code != http.StatusCreated {
		t.Fatalf("POST /payments inicial: %d %s (body=%s)", recFirst.Code, recFirst.Body.String(), bodyHTTP)
	}
	before = count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	bodyHTTPDivergent := fmt.Sprintf(`{"installment_id":%q,"bank_account_id":%q,"amount_cents":10000,"method":"pix","cash_session_id":%q,"approval_id":%q}`,
		installmentHTTP, f.accountB, sessionBOpen2, approvalHTTP)
	reqReplay := httptest.NewRequest(http.MethodPost, "/v1/finance/payments", strings.NewReader(bodyHTTPDivergent))
	reqReplay.Header.Set("Authorization", "Bearer token")
	reqReplay.Header.Set("Idempotency-Key", keyHTTP)
	recReplay := httptest.NewRecorder()
	handlerCompanyB.ServeHTTP(recReplay, reqReplay)
	if recReplay.Code != http.StatusConflict || !strings.Contains(recReplay.Body.String(), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("POST /payments replay com sessão divergente deveria ser 409 IDEMPOTENCY_CONFLICT: %d %s", recReplay.Code, recReplay.Body.String())
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("POST /payments replay divergente gravou pagamento novo: %d -> %d", before, got)
	}

	// Vínculo histórico fora do alcance: após a baixa, o pagamento gravado
	// passa a referenciar a sessão de A (fora do restrito B) — simula dado
	// anterior à A2. O replay no restrito B deve negar sem devolver dados.
	approvalHistoric := insertApproval(installmentHistoric, f.companyB)
	keyHistoric := "a2-settle-historic-" + uuid.NewString()
	paymentHistoric, _, _, err := f.repo.SettlePayableInstallment(global, keyHistoric, installmentHistoric, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionBOpen, approvalHistoric)
	if err != nil {
		t.Fatalf("baixa aprovada 2: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, `ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only`); err != nil {
		t.Fatalf("desabilitar trigger append-only: %v", err)
	}
	_, updateErr := f.pool.Exec(f.ctx, `UPDATE finance.payment SET session_id=$3 WHERE tenant_id=$1 AND id=$2`,
		f.tenant.TenantID, paymentHistoric.ID, f.sessionAOpen)
	if _, err := f.pool.Exec(f.ctx, `ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only`); err != nil {
		t.Fatalf("reabilitar trigger append-only: %v", err)
	}
	if updateErr != nil {
		t.Fatalf("corromper vínculo histórico: %v", updateErr)
	}
	before = count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	if _, _, _, err := f.repo.SettlePayableInstallment(restrictedB, keyHistoric, installmentHistoric, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionBOpen, approvalHistoric); err == nil {
		t.Fatal("replay com vínculo histórico fora do alcance deveria ser negado")
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("replay negado alterou pagamento: %d -> %d", before, got)
	}

	// Vínculos divergentes: sessão de A visível (restrito A+B) mas de
	// empresa diferente da do título (B) — negado por coerência, não por
	// visibilidade.
	before = count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	if _, _, _, err := f.repo.SettlePayableInstallment(restrictedAB, keyHistoric, installmentHistoric, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionBOpen, approvalHistoric); err == nil {
		t.Fatal("replay com vínculo divergente deveria ser negado")
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("replay com vínculo divergente alterou pagamento: %d -> %d", before, got)
	}

	// Revogação: vínculo válido (empresa B), mas o escopo do decisor foi
	// revogado para nenhuma empresa — replay negado sem novo efeito.
	before = count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`)
	if _, _, _, err := f.repo.SettlePayableInstallment(restrictedEmpty, keyValid, installmentValid, f.companyB,
		f.tenant.OwnerUserID, 10000, time.Now(), "pix", "", f.accountB, f.sessionBOpen, approvalValid); err == nil {
		t.Fatal("replay após revogação de escopo deveria ser negado")
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`); got != before {
		t.Fatalf("replay revogado alterou pagamento: %d -> %d", before, got)
	}
}

// TestCashBatchImportReplayDestinationPostgres cobre o P2-1 do reteste da A2:
// ImportCashBatch devolvia o lote já importado sem conferir o destino
// pedido no replay. O replay legítimo (mesmo destino ou sem destino
// explícito) mantém exatamente um movimento e nenhuma escrita nova; destino
// divergente no replay é conflito.
func TestCashBatchImportReplayDestinationPostgres(t *testing.T) {
	f := setupCashA2(t)
	ctx := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{Global: true})
	count := func(query string) int {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(f.ctx, query, f.tenant.TenantID).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}

	imported, err := f.repo.ImportCashBatch(ctx, f.batchAClosed, f.sessionAOpen, f.tenant.OwnerUserID)
	if err != nil {
		t.Fatalf("importar lote: %v", err)
	}
	if imported.Status != "imported" {
		t.Fatalf("status após importar: %s", imported.Status)
	}
	movementsAfterImport := count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`)

	// Replay legítimo (mesmo destino): devolve o lote, sem movimento novo.
	replaySame, err := f.repo.ImportCashBatch(ctx, f.batchAClosed, f.sessionAOpen, f.tenant.OwnerUserID)
	if err != nil {
		t.Fatalf("replay com mesmo destino: %v", err)
	}
	if replaySame.ID != imported.ID {
		t.Fatalf("replay com mesmo destino devolveu outro lote")
	}
	if got := count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`); got != movementsAfterImport {
		t.Fatalf("replay com mesmo destino criou movimento: %d -> %d", movementsAfterImport, got)
	}

	// Replay sem destino explícito (uuid.Nil): mantém o destino persistido.
	replayImplicit, err := f.repo.ImportCashBatch(ctx, f.batchAClosed, uuid.Nil, f.tenant.OwnerUserID)
	if err != nil {
		t.Fatalf("replay sem destino explícito: %v", err)
	}
	if replayImplicit.ID != imported.ID {
		t.Fatalf("replay sem destino explícito devolveu outro lote")
	}
	if got := count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`); got != movementsAfterImport {
		t.Fatalf("replay sem destino explícito criou movimento: %d -> %d", movementsAfterImport, got)
	}

	// Replay com destino divergente pedido: conflito, sem escrita nova.
	if _, err := f.repo.ImportCashBatch(ctx, f.batchAClosed, f.sessionBOpen, f.tenant.OwnerUserID); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com destino divergente deveria ser IDEMPOTENCY_CONFLICT: %v", err)
	}
	if got := count(`SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1`); got != movementsAfterImport {
		t.Fatalf("replay com destino divergente criou movimento: %d -> %d", movementsAfterImport, got)
	}
}

// TestCashBatchCreateReplayDestinationPostgres cobre o item 2 do reteste
// #261-A2 (cc0c0e2): a criação de lote precisa revalidar o destino
// persistido antes de devolver um replay compatível, não só comparar o
// pedido contra o que foi gravado na criação original.
func TestCashBatchCreateReplayDestinationPostgres(t *testing.T) {
	f := setupCashA2(t)
	ctx := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{Global: true})
	count := func(query string) int {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(f.ctx, query, f.tenant.TenantID).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}

	destinationPoint := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_point (id,tenant_id,company_id,code,name,status)
		VALUES ($1,$2,$3,'dest-a2','Destino replay A2','active')`,
		destinationPoint, f.tenant.TenantID, f.tenant.CompanyID); err != nil {
		t.Fatalf("ponto de destino: %v", err)
	}
	destinationSession := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at)
		VALUES ($1,$2,NULL,0,'open',$3,now())`,
		destinationSession, f.tenant.TenantID, destinationPoint); err != nil {
		t.Fatalf("sessão de destino: %v", err)
	}

	sourceSession := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,expected_amount,counted_amount,difference_amount)
		VALUES ($1,$2,NULL,100.00,'closed',$3,now(),now(),100.00,100.00,0)`,
		sourceSession, f.tenant.TenantID, f.pointA); err != nil {
		t.Fatalf("sessão de origem: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session_count (tenant_id,session_id,method,counted_amount)
		VALUES ($1,$2,'cash',100.00)`, f.tenant.TenantID, sourceSession); err != nil {
		t.Fatalf("contagem da sessão de origem: %v", err)
	}

	key := "a2-batch-create-destination-" + uuid.NewString()
	request := finance.CashBatchRequest{SessionIDs: []uuid.UUID{sourceSession}, DestinationSessionID: destinationSession}
	created, err := f.repo.CreateCashBatch(ctx, key, request)
	if err != nil {
		t.Fatalf("criar lote: %v", err)
	}
	batchesAfterCreate := count(`SELECT count(*) FROM finance.cash_batch WHERE tenant_id=$1`)

	// Replay válido (mesma chave, mesmo corpo): devolve o mesmo lote, sem
	// gravar um novo.
	replay, err := f.repo.CreateCashBatch(ctx, key, request)
	if err != nil {
		t.Fatalf("replay válido deveria ser aceito: %v", err)
	}
	if replay.ID != created.ID {
		t.Fatalf("replay válido devolveu outro lote: %s != %s", replay.ID, created.ID)
	}
	if got := count(`SELECT count(*) FROM finance.cash_batch WHERE tenant_id=$1`); got != batchesAfterCreate {
		t.Fatalf("replay válido gravou lote novo: %d -> %d", batchesAfterCreate, got)
	}

	// O destino gravado deixa de ser compatível (ponto migrado para outra
	// empresa) — simula dado anterior à A2. O replay precisa recusar, sem
	// devolver o lote antigo.
	if _, err := f.pool.Exec(f.ctx, `UPDATE finance.cash_point SET company_id=$2 WHERE tenant_id=$1 AND id=$3`,
		f.tenant.TenantID, f.companyB, destinationPoint); err != nil {
		t.Fatalf("corromper empresa do ponto de destino: %v", err)
	}
	if _, err := f.repo.CreateCashBatch(ctx, key, request); err == nil {
		t.Fatalf("replay com destino historicamente incompatível deveria ser recusado")
	}
	if got := count(`SELECT count(*) FROM finance.cash_batch WHERE tenant_id=$1`); got != batchesAfterCreate {
		t.Fatalf("replay com destino incompatível gravou lote novo: %d -> %d", batchesAfterCreate, got)
	}
}

// TestCashAggregatesHistoricalCrossCompanyPostgres cobre o P1-2 do reteste da
// A2: os agregados de Caixa (GetCashReconciliation) somam finance.payment por
// session_id, que resolve uma única empresa via o ponto da sessão. Um
// pagamento histórico cujo título é de outra empresa (anterior aos fixes de
// escrita do #261/#261-A2, aqui simulado por INSERT direto) entra no total da
// sessão como dinheiro físico recebido naquele caixa — sem ser rejeitado e
// sem o agregado alterar o dado-fonte entre leituras.
func TestCashAggregatesHistoricalCrossCompanyPostgres(t *testing.T) {
	f := setupCashA2(t)
	global := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{Global: true})

	titleA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, titleA, f.tenant.TenantID, f.tenant.CompanyID); err != nil {
		t.Fatalf("título A: %v", err)
	}
	installmentA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, installmentA, f.tenant.TenantID, titleA); err != nil {
		t.Fatalf("parcela A: %v", err)
	}

	// Pagamento coerente: título e sessão da mesma empresa (A).
	coherentKey := "a2-aggregate-coherent-" + uuid.NewString()
	if _, err := f.repo.CreatePaymentIdempotent(global, coherentKey, finance.Payment{
		InstallmentID: installmentA, CashSessionID: f.sessionAOpen, BankAccountID: f.accountA,
		AmountCents: 5000, Method: "pix", PaidAt: time.Now(),
	}); err != nil {
		t.Fatalf("pagamento coerente: %v", err)
	}

	// Pagamento histórico cruzado: título de B liquidado na sessão de A,
	// inserido fora da aplicação (simula dado anterior às correções).
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.payment
		(id,tenant_id,installment_id,bank_account_id,amount,principal_amount,paid_at,method,idempotency_key,session_id)
		VALUES ($1,$2,$3,$4,30.00,30.00,now(),'pix',$5,$6)`,
		uuid.New(), f.tenant.TenantID, f.installmentB2, f.accountA, "a2-aggregate-historic-"+uuid.NewString(), f.sessionAOpen); err != nil {
		t.Fatalf("pagamento histórico cruzado: %v", err)
	}

	first, err := f.repo.GetCashReconciliation(global, f.sessionAOpen)
	if err != nil {
		t.Fatalf("conciliação: %v", err)
	}
	// A fixture já grava um pagamento pix inconsistente de 100.00 na mesma
	// sessão (f.crossPaymentKey); o total soma os três (fixture + coerente +
	// histórico cruzado deste teste), pois o agregado é por sessão.
	wantPix := int64(10000 + 5000 + 3000)
	if got := first.PaymentByMethod["pix"]; got != wantPix {
		t.Fatalf("total pix da conciliação = %d, esperado %d (fixture + coerente + histórico cruzado)", got, wantPix)
	}

	// Segunda leitura idêntica: o agregado não altera o dado-fonte.
	second, err := f.repo.GetCashReconciliation(global, f.sessionAOpen)
	if err != nil {
		t.Fatalf("conciliação (2ª leitura): %v", err)
	}
	if second.PaymentByMethod["pix"] != first.PaymentByMethod["pix"] {
		t.Fatalf("conciliação não é determinística: %v != %v", second.PaymentByMethod, first.PaymentByMethod)
	}
}

// TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres cobre o
// item 4 do reteste #261-A2 (parecer cc0c0e2, NEEDS EVIDENCE): o teste
// anterior só provava a conciliação em escopo global; este prova, sob escopo
// RESTRITO à empresa da sessão, que tanto a conciliação quanto os totais do
// lote continuam somando um pagamento histórico cruzado (empresa divergente
// do título) junto com um pagamento coerente — decisão do Líder relayada em
// 11/12/2026: o Caixa não esconde valor que passou fisicamente pela sessão;
// o usuário restrito só vê o agregado em centavos, nunca detalhe (título,
// parcela, conta) da outra empresa — o que já é garantido pela forma dos
// estruturas CashReconciliation/CashBatchMethod, que expõem apenas somas por
// método, nunca pagamentos individuais.
func TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres(t *testing.T) {
	f := setupCashA2(t)
	restrictedA := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID}})

	session := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at)
		VALUES ($1,$2,NULL,0,'open',$3,now())`,
		session, f.tenant.TenantID, f.pointA); err != nil {
		t.Fatalf("sessão restrita: %v", err)
	}

	titleA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, titleA, f.tenant.TenantID, f.tenant.CompanyID); err != nil {
		t.Fatalf("título A: %v", err)
	}
	installmentA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, installmentA, f.tenant.TenantID, titleA); err != nil {
		t.Fatalf("parcela A: %v", err)
	}

	// Pagamento coerente (empresa A) feito pela aplicação.
	coherentKey := "a2-restricted-aggregate-coherent-" + uuid.NewString()
	if _, err := f.repo.CreatePaymentIdempotent(restrictedA, coherentKey, finance.Payment{
		InstallmentID: installmentA, CashSessionID: session, BankAccountID: f.accountA,
		AmountCents: 4000, Method: "pix", PaidAt: time.Now(),
	}); err != nil {
		t.Fatalf("pagamento coerente: %v", err)
	}

	// Pagamento histórico cruzado (título de empresa B liquidado na sessão de
	// A), inserido fora da aplicação simulando dado anterior às correções do
	// #261/#261-A2 (requirePaymentReferencesScope não o teria permitido hoje).
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.payment
		(id,tenant_id,installment_id,bank_account_id,amount,principal_amount,paid_at,method,idempotency_key,session_id)
		VALUES ($1,$2,$3,$4,20.00,20.00,now(),'pix',$5,$6)`,
		uuid.New(), f.tenant.TenantID, f.installmentB2, f.accountA, "a2-restricted-aggregate-historic-"+uuid.NewString(), session); err != nil {
		t.Fatalf("pagamento histórico cruzado: %v", err)
	}

	if _, err := f.pool.Exec(f.ctx, `UPDATE finance.cash_session SET status='closed', closed_at=now(),
		expected_amount=0, counted_amount=0, difference_amount=0 WHERE tenant_id=$1 AND id=$2`,
		f.tenant.TenantID, session); err != nil {
		t.Fatalf("fechar sessão restrita: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session_count (tenant_id,session_id,method,counted_amount)
		VALUES ($1,$2,'cash',0)`, f.tenant.TenantID, session); err != nil {
		t.Fatalf("contagem da sessão restrita: %v", err)
	}

	wantPix := int64(4000 + 2000)

	reconciliation, err := f.repo.GetCashReconciliation(restrictedA, session)
	if err != nil {
		t.Fatalf("conciliação sob escopo restrito: %v", err)
	}
	if got := reconciliation.PaymentByMethod["pix"]; got != wantPix {
		t.Fatalf("total pix da conciliação restrita = %d, esperado %d (coerente + histórico cruzado)", got, wantPix)
	}
	if reconciliation.CrossCompanyHistoricalCount != 1 {
		t.Fatalf("conciliação restrita: CrossCompanyHistoricalCount = %d, esperado 1 (sinalização sem detalhe, parecer 8a570be P2)", reconciliation.CrossCompanyHistoricalCount)
	}

	batchKey := "a2-restricted-batch-" + uuid.NewString()
	batch, err := f.repo.CreateCashBatch(restrictedA, batchKey, finance.CashBatchRequest{SessionIDs: []uuid.UUID{session}})
	if err != nil {
		t.Fatalf("criar lote sob escopo restrito: %v", err)
	}
	if batch.CrossCompanyHistoricalCount != 1 {
		t.Fatalf("lote restrito (create): CrossCompanyHistoricalCount = %d, esperado 1", batch.CrossCompanyHistoricalCount)
	}
	reloaded, err := f.repo.GetCashBatch(restrictedA, batch.ID)
	if err != nil {
		t.Fatalf("reler lote sob escopo restrito: %v", err)
	}
	if reloaded.CrossCompanyHistoricalCount != 1 {
		t.Fatalf("lote restrito (get): CrossCompanyHistoricalCount = %d, esperado 1", reloaded.CrossCompanyHistoricalCount)
	}
	var pixMethod *finance.CashBatchMethod
	for i := range reloaded.Methods {
		if reloaded.Methods[i].Method == "pix" {
			pixMethod = &reloaded.Methods[i]
		}
	}
	if pixMethod == nil {
		t.Fatalf("lote sob escopo restrito não trouxe forma pix: %+v", reloaded.Methods)
	}
	if pixMethod.ExpectedCents != wantPix {
		t.Fatalf("esperado pix do lote restrito = %d, esperado %d (coerente + histórico cruzado)", pixMethod.ExpectedCents, wantPix)
	}

	assertCashBatchListHTTP(t, f, batch.ID, reloaded.CrossCompanyHistoricalCount)

}

// TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres prova a
// ausência da sinalização (parecer 8a570be P2): sob escopo restrito, uma
// sessão só com pagamentos coerentes (mesma empresa) não acende
// CrossCompanyHistoricalCount nem na conciliação nem no lote — a sinalização
// não é "sempre 1" por acidente de implementação.
func TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres(t *testing.T) {
	f := setupCashA2(t)
	restrictedA := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID}})

	session := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at)
		VALUES ($1,$2,NULL,0,'open',$3,now())`,
		session, f.tenant.TenantID, f.pointA); err != nil {
		t.Fatalf("sessão restrita: %v", err)
	}

	titleA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, titleA, f.tenant.TenantID, f.tenant.CompanyID); err != nil {
		t.Fatalf("título A: %v", err)
	}
	installmentA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, installmentA, f.tenant.TenantID, titleA); err != nil {
		t.Fatalf("parcela A: %v", err)
	}

	coherentKey := "a2-restricted-nocross-coherent-" + uuid.NewString()
	if _, err := f.repo.CreatePaymentIdempotent(restrictedA, coherentKey, finance.Payment{
		InstallmentID: installmentA, CashSessionID: session, BankAccountID: f.accountA,
		AmountCents: 3000, Method: "pix", PaidAt: time.Now(),
	}); err != nil {
		t.Fatalf("pagamento coerente: %v", err)
	}

	if _, err := f.pool.Exec(f.ctx, `UPDATE finance.cash_session SET status='closed', closed_at=now(),
		expected_amount=0, counted_amount=0, difference_amount=0 WHERE tenant_id=$1 AND id=$2`,
		f.tenant.TenantID, session); err != nil {
		t.Fatalf("fechar sessão restrita: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session_count (tenant_id,session_id,method,counted_amount)
		VALUES ($1,$2,'cash',0)`, f.tenant.TenantID, session); err != nil {
		t.Fatalf("contagem da sessão restrita: %v", err)
	}

	reconciliation, err := f.repo.GetCashReconciliation(restrictedA, session)
	if err != nil {
		t.Fatalf("conciliação sob escopo restrito: %v", err)
	}
	if reconciliation.CrossCompanyHistoricalCount != 0 {
		t.Fatalf("conciliação sem histórico cruzado: CrossCompanyHistoricalCount = %d, esperado 0", reconciliation.CrossCompanyHistoricalCount)
	}

	batchKey := "a2-restricted-nocross-batch-" + uuid.NewString()
	batch, err := f.repo.CreateCashBatch(restrictedA, batchKey, finance.CashBatchRequest{SessionIDs: []uuid.UUID{session}})
	if err != nil {
		t.Fatalf("criar lote sob escopo restrito: %v", err)
	}
	if batch.CrossCompanyHistoricalCount != 0 {
		t.Fatalf("lote sem histórico cruzado (create): CrossCompanyHistoricalCount = %d, esperado 0", batch.CrossCompanyHistoricalCount)
	}
	reloaded, err := f.repo.GetCashBatch(restrictedA, batch.ID)
	if err != nil {
		t.Fatalf("reler lote sob escopo restrito: %v", err)
	}
	if reloaded.CrossCompanyHistoricalCount != 0 {
		t.Fatalf("lote sem histórico cruzado (get): CrossCompanyHistoricalCount = %d, esperado 0", reloaded.CrossCompanyHistoricalCount)
	}

	assertCashBatchListHTTP(t, f, batch.ID, reloaded.CrossCompanyHistoricalCount)

}

func assertCashBatchListHTTP(t *testing.T, f *cashA2Fixture, id uuid.UUID, want int64) {
	t.Helper()
	company := f.tenant.CompanyID
	scope := platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{company}}
	handler := cashScopeHTTP(t, f.repo, f.tenant.TenantID, company, scope)
	rec := cashDo(t, handler, http.MethodGet, "/v1/finance/cash-batches", "")
	var result struct {
		Items []struct {
			ID    uuid.UUID `json:"id"`
			Count *int64    `json:"cross_company_historical_count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("HTTP list: status=%d body=%s error=%v", rec.Code, rec.Body, err)
	}
	for _, item := range result.Items {
		if item.ID == id {
			if item.Count == nil {
				t.Fatal("HTTP list omitted cross_company_historical_count")
			}
			if *item.Count != want {
				t.Fatalf("HTTP list count=%d, detail count=%d", *item.Count, want)
			}
			for _, field := range []string{"payment_id", "title_id", "installment_id"} {
				if strings.Contains(rec.Body.String(), fmt.Sprintf("%q", field)) {
					t.Fatalf("HTTP list exposed %s", field)
				}
			}
			return
		}
	}
	t.Fatalf("HTTP list omitted batch %s", id)
}

// TestFinanceScopeTitleInstallmentNotFoundEquivalencePostgres cobre o item 2
// do parecer 8a570be P2: título e parcela existentes fora do escopo
// respondem exatamente como título/parcela inexistentes (mesmo ErrNotFound,
// que o mapeamento HTTP central traduz sempre para o mesmo corpo
// 404 FINANCE_REFERENCE_NOT_FOUND) — nunca 403 FINANCE_SCOPE_DENIED, reservado
// à empresa ativa/pedida da própria sessão.
func TestFinanceScopeTitleInstallmentNotFoundEquivalencePostgres(t *testing.T) {
	f := setupCashA2(t)
	restrictedA := cashCtx(f.tenant.TenantID, f.tenant.CompanyID, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.tenant.CompanyID}})

	// f.titleB/f.installmentB pertencem à empresa B (fora do escopo restrito
	// a A); existem no banco mas devem responder como inexistentes.
	if _, err := f.repo.GetTitleByID(restrictedA, f.titleB); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("título fora do escopo deveria ser ErrNotFound, obteve %v", err)
	}
	if _, err := f.repo.GetTitleByID(restrictedA, uuid.New()); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("título inexistente deveria ser ErrNotFound, obteve %v", err)
	}
	if _, err := f.repo.GetInstallmentDirection(restrictedA, f.installmentB); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("parcela fora do escopo deveria ser ErrNotFound, obteve %v", err)
	}
	if _, err := f.repo.GetInstallmentDirection(restrictedA, uuid.New()); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("parcela inexistente deveria ser ErrNotFound, obteve %v", err)
	}

	// Aprovação referenciada no fechamento de caixa (closure.ApprovalID):
	// aprovação existente na empresa B, fora do escopo restrito a A, também
	// responde como inexistente (requireApprovalScope via
	// requireFinanceVisibility, #261-A2 parecer 8a570be P2).
	var approvalB uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO finance.approval
		(tenant_id, company_id, kind, subject_type, subject_id, amount, expected_amount, counted_amount, difference_amount, reason_code, requested_by, idempotency_key)
		VALUES ($1,$2,'cash_close','cash_session',$3,'10.00','100.00','90.00','-10.00','cash_difference',$4,$5) RETURNING id`,
		f.tenant.TenantID, f.companyB, f.sessionBOpen, f.tenant.OwnerUserID, "a2-closure-approval-scope-"+uuid.NewString()).Scan(&approvalB); err != nil {
		t.Fatalf("criar aprovação da empresa B: %v", err)
	}
	if _, _, err := f.repo.CloseCashSession(restrictedA, f.sessionAOpen, "a2-closure-approval-"+uuid.NewString(), finance.CashClosure{
		CountedCents: 0, UserID: f.tenant.OwnerUserID, ApprovalID: approvalB,
	}); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("fechamento com aprovação de outra empresa fora do escopo deveria ser ErrNotFound, obteve %v", err)
	}
	if _, _, err := f.repo.CloseCashSession(restrictedA, f.sessionAOpen, "a2-closure-approval-"+uuid.NewString(), finance.CashClosure{
		CountedCents: 0, UserID: f.tenant.OwnerUserID, ApprovalID: uuid.New(),
	}); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("fechamento com aprovação inexistente deveria ser ErrNotFound, obteve %v", err)
	}

	// O mapeamento HTTP central (writeFinanceProductionServiceError) produz o
	// mesmo código/mensagem para ErrNotFound independente da origem — nunca
	// FINANCE_SCOPE_DENIED para um alvo opaco fora do escopo.
	if _, err := f.repo.GetTitleByID(restrictedA, f.titleB); errors.Is(err, finance.ErrFinanceScopeDenied) {
		t.Fatalf("título fora do escopo não deve usar FINANCE_SCOPE_DENIED (reservado à empresa ativa/pedida)")
	}
	if _, err := f.repo.GetInstallmentDirection(restrictedA, f.installmentB); errors.Is(err, finance.ErrFinanceScopeDenied) {
		t.Fatalf("parcela fora do escopo não deve usar FINANCE_SCOPE_DENIED (reservado à empresa ativa/pedida)")
	}

}

func TestPaymentApprovalRequestScopeHTTPPostgres(t *testing.T) {
	f := setupCashA2(t)
	company := f.tenant.CompanyID
	resolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{company}}}
	gate := scopeHTTPGate{principal: scopeHTTPPrincipal(f.tenant.TenantID, company), token: "token"}
	mux := http.NewServeMux()
	for _, route := range finance.ApprovalAuthenticatedRoutes(f.repo, resolver) {
		if route.Pattern == "POST /v1/finance/approvals" {
			mux.Handle(route.Pattern, platformauth.Require(gate, route.Permission, nil)(platformauth.RequireFinanceScope(resolver)(route.Handler)))
		}
	}
	request := func(installmentID, companyID uuid.UUID) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"installment_id":%q,"company_id":%q,"amount_cents":10000}`, installmentID, companyID)
		return cashDo(t, mux, http.MethodPost, "/v1/finance/approvals", body)
	}
	effects := func() [4]int64 {
		t.Helper()
		var counts [4]int64
		err := f.pool.QueryRow(f.ctx, `SELECT
    (SELECT count(*) FROM finance.approval WHERE tenant_id=$1),
    (SELECT coalesce(sum(version),0) FROM finance.installment WHERE tenant_id=$1),
    (SELECT count(*) FROM audit.log WHERE tenant_id=$1),
    (SELECT count(*) FROM outbox.event WHERE tenant_id=$1)`, f.tenant.TenantID).
			Scan(&counts[0], &counts[1], &counts[2], &counts[3])
		if err != nil {
			t.Fatal(err)
		}
		return counts
	}

	titleOwnA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, titleOwnA, f.tenant.TenantID, f.tenant.CompanyID); err != nil {
		t.Fatalf("título A (aprovação): %v", err)
	}
	installmentOwnA := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, installmentOwnA, f.tenant.TenantID, titleOwnA); err != nil {
		t.Fatalf("parcela A (aprovação): %v", err)
	}
	before := effects()
	missing := request(uuid.New(), company)
	invisible := request(f.installmentB, company)
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") ||
		invisible.Code != missing.Code || invisible.Body.String() != missing.Body.String() ||
		!reflect.DeepEqual(invisible.Header(), missing.Header()) {
		t.Fatalf("404 equivalence: missing=%d %v %s invisible=%d %v %s",
			missing.Code, missing.Header(), missing.Body, invisible.Code, invisible.Header(), invisible.Body)
	}

	denied := request(installmentOwnA, f.companyB)
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "FINANCE_SCOPE_DENIED") {
		t.Fatalf("visible mismatch: status=%d body=%s", denied.Code, denied.Body)
	}
	if after := effects(); after != before {
		t.Fatalf("negative requests changed approval, version, audit or outbox counts: before=%v after=%v", before, after)
	}

}

func cleanupCashA2(t *testing.T, admin *pgxpool.Pool, tenantIDs []uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		disable := []string{
			"ALTER TABLE finance.cash_batch_method DISABLE TRIGGER cash_batch_method_history_preserve",
			"ALTER TABLE finance.cash_batch_item DISABLE TRIGGER cash_batch_item_history_preserve",
			"ALTER TABLE finance.cash_batch DISABLE TRIGGER cash_batch_history_preserve",
			"ALTER TABLE finance.cash_session_count DISABLE TRIGGER cash_session_count_history_preserve",
			"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only",
			"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.approval DISABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.approval_decision DISABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
		}
		enable := []string{
			"ALTER TABLE finance.cash_batch_method ENABLE TRIGGER cash_batch_method_history_preserve",
			"ALTER TABLE finance.cash_batch_item ENABLE TRIGGER cash_batch_item_history_preserve",
			"ALTER TABLE finance.cash_batch ENABLE TRIGGER cash_batch_history_preserve",
			"ALTER TABLE finance.cash_session_count ENABLE TRIGGER cash_session_count_history_preserve",
			"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only",
			"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.approval ENABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.approval_decision ENABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(ctx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		tx, err := admin.Begin(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		statements := []string{
			"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment_threshold WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.account WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_finance_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement, tenantIDs); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Error(err)
		}
		for _, statement := range enable {
			if _, err := admin.Exec(ctx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})
}
