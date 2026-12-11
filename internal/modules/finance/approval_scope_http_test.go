package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestApprovalDecisionScopeHTTP cobre o P2 da #261 no roteador real: pedido
// fora do escopo financeiro responde exatamente como inexistente (404, mesmo
// código/corpo), pedido visível de outra empresa mantém 403
// COMPANY_NOT_ALLOWED, a permissão dinâmica por kind continua valendo e a
// negativa não grava decisão, auditoria de sucesso nem outbox.
func TestApprovalDecisionScopeHTTP(t *testing.T) {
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
	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenant, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin261-decision-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupFinance261(t, admin, []uuid.UUID{tenant.TenantID})
	companyB := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'Empresa B da decisão','funeral','active')`,
		companyB, tenant.TenantID, "11.222.333/0301-88"); err != nil {
		t.Fatal(err)
	}

	approvals := map[string]uuid.UUID{}
	for _, item := range []struct {
		kind, subjectType, reason string
		expected, counted, diff   any
	}{
		{"payment_release", "installment", "above_threshold", nil, nil, nil},
		{"cash_close", "cash_session", "cash_difference", "100.00", "90.00", "-10.00"},
		{"cash_batch", "cash_batch", "batch_difference", "100.00", "90.00", "-10.00"},
	} {
		var id uuid.UUID
		var expected, counted, diff any
		if item.expected != nil {
			expected, counted, diff = item.expected, item.counted, item.diff
		}
		amount := "100.00"
		if item.diff != nil {
			amount = "10.00"
		}
		if err := admin.QueryRow(ctx, `
			INSERT INTO finance.approval
				(tenant_id, company_id, kind, subject_type, subject_id, amount,
				 expected_amount, counted_amount, difference_amount, reason_code, requested_by, idempotency_key)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10,$11,$12)
			RETURNING id`,
			tenant.TenantID, tenant.CompanyID, item.kind, item.subjectType, uuid.New(), amount,
			expected, counted, diff, item.reason, tenant.OwnerUserID, "fin261-decision-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatalf("criar aprovação %s: %v", item.kind, err)
		}
		approvals[item.kind] = id
	}

	baseCtx := db.WithTenant(ctx, tenant.TenantID)
	globalCtx := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{Global: true})
	restrictedB := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}})
	restrictedEmpty := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})

	for kind, id := range approvals {
		if got, err := repo.ApprovalKind(globalCtx, id, platformauth.FinanceCompanyScope{Global: true}); err != nil || got != kind {
			t.Fatalf("kind global de %s: %q (%v)", kind, got, err)
		}
		if _, err := repo.ApprovalKind(restrictedB, id, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}}); !errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("kind de %s fora do escopo B deveria ser ErrNotFound, obteve %v", kind, err)
		}
		if _, err := repo.ApprovalKind(restrictedEmpty, id, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}}); !errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("kind de %s no escopo vazio deveria ser ErrNotFound, obteve %v", kind, err)
		}
	}

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}
	decisionsBefore := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant.TenantID)
	auditBefore := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_decided' AND outcome='success'`, tenant.TenantID)
	outboxBefore := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.approval.decided'`, tenant.TenantID)

	// No repositório, pedido invisível decide como inexistente, inclusive no
	// restrito vazio; nada é gravado.
	if _, _, err := repo.DecideApproval(restrictedEmpty, approvals["payment_release"], uuid.New(), companyB, "approved", ""); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("decisão no escopo vazio deveria ser ErrNotFound, obteve %v", err)
	}
	if _, _, err := repo.DecideApproval(restrictedB, approvals["cash_close"], uuid.New(), companyB, "approved", ""); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("decisão fora do escopo B deveria ser ErrNotFound, obteve %v", err)
	}

	type decisionHTTPResult struct {
		status  int
		code    string
		message string
		body    string
	}
	requestDecision := func(resolver platformauth.FinanceScopeResolver, allowed map[platformauth.Permission]bool, companyID uuid.UUID, approvalID uuid.UUID) decisionHTTPResult {
		t.Helper()
		gate := scopePermissionGate{
			principal: scopeHTTPPrincipal(tenant.TenantID, companyID), token: "token",
			allowed: allowed,
		}
		routes := finance.ApprovalAuthenticatedRoutes(repo, resolver)
		mux := http.NewServeMux()
		logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
		for _, route := range routes {
			handler := platformauth.RequireFinanceScope(resolver)(route.Handler)
			if route.PermissionFunc != nil {
				handler = platformauth.RequireResolved(gate, route.PermissionFunc, logger)(handler)
			} else {
				handler = platformauth.Require(gate, route.Permission, logger)(handler)
			}
			mux.Handle(route.Pattern, handler)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/finance/approvals/"+approvalID.String()+"/decision",
			strings.NewReader(`{"decision":"approved"}`))
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var body struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		// traceId é único por requisição; o restante do corpo precisa ser
		// idêntico entre pedido fora do escopo e inexistente.
		var full map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &full)
		delete(full, "traceId")
		normalized, _ := json.Marshal(full)
		return decisionHTTPResult{status: rec.Code, code: body.Code, message: body.Message, body: string(normalized)}
	}

	allPermissions := map[platformauth.Permission]bool{
		platformauth.PermissionFinanceApprovePayment:   true,
		platformauth.PermissionFinanceApproveCash:      true,
		platformauth.PermissionFinanceApproveCashBatch: true,
	}
	restrictedResolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}}}

	// Fora do escopo e inexistente: status, código e mensagem idênticos para
	// todos os kinds existentes hoje (baixa e Caixa).
	for kind, id := range approvals {
		outside := requestDecision(restrictedResolver, allPermissions, companyB, id)
		missing := requestDecision(restrictedResolver, allPermissions, companyB, uuid.New())
		if outside.status != http.StatusNotFound || outside.code != "FINANCE_REFERENCE_NOT_FOUND" {
			t.Fatalf("%s fora do escopo: %d %s %s", kind, outside.status, outside.code, outside.message)
		}
		if missing.status != http.StatusNotFound || missing.code != "FINANCE_REFERENCE_NOT_FOUND" {
			t.Fatalf("%s inexistente: %d %s %s", kind, missing.status, missing.code, missing.message)
		}
		if outside != missing {
			t.Fatalf("%s: resposta fora do escopo difere de inexistente: %+v x %+v", kind, outside, missing)
		}
	}

	// Visível pelo escopo global, empresa diferente da ativa: 403 preservado
	// em todos os kinds, com a permissão dinâmica resolvida.
	globalResolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{Global: true}}
	for kind, id := range approvals {
		result := requestDecision(globalResolver, allPermissions, companyB, id)
		if result.status != http.StatusForbidden || result.code != "COMPANY_NOT_ALLOWED" {
			t.Fatalf("%s visível de outra empresa: %d %s %s", kind, result.status, result.code, result.message)
		}
	}
	// Sem a permissão dinâmica do kind, o pedido visível de Caixa nega antes
	// do handler (prova que o kind real foi resolvido, não o fallback).
	onlyPayment := map[platformauth.Permission]bool{platformauth.PermissionFinanceApprovePayment: true}
	if result := requestDecision(globalResolver, onlyPayment, companyB, approvals["cash_close"]); result.status != http.StatusForbidden || result.code != "PERMISSION_DENIED" {
		t.Fatalf("cash_close visível sem approve_cash: %d %s %s", result.status, result.code, result.message)
	}
	// Restrito vazio invalida a empresa ativa antes do handler; ainda assim a
	// resposta é idêntica para pedido existente e inexistente, sem revelar
	// existência (o 403 de sessão não distingue IDs).
	emptyResolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}}}
	emptyOutside := requestDecision(emptyResolver, allPermissions, companyB, approvals["payment_release"])
	emptyMissing := requestDecision(emptyResolver, allPermissions, companyB, uuid.New())
	if emptyOutside.status != http.StatusForbidden || emptyOutside.code != "FINANCE_SCOPE_DENIED" {
		t.Fatalf("escopo vazio: %d %s %s", emptyOutside.status, emptyOutside.code, emptyOutside.message)
	}
	if emptyOutside != emptyMissing {
		t.Fatalf("escopo vazio difere entre pedido existente e inexistente: %+v x %+v", emptyOutside, emptyMissing)
	}

	// Nenhuma negativa acima pode gravar decisão, auditoria de sucesso ou
	// evento de outbox; a aprovação original continua pendente.
	if got := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant.TenantID); got != decisionsBefore {
		t.Fatalf("negativa gravou decisão: antes=%d depois=%d", decisionsBefore, got)
	}
	if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_decided' AND outcome='success'`, tenant.TenantID); got != auditBefore {
		t.Fatalf("negativa gravou auditoria de sucesso: antes=%d depois=%d", auditBefore, got)
	}
	if got := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.approval.decided'`, tenant.TenantID); got != outboxBefore {
		t.Fatalf("negativa publicou evento: antes=%d depois=%d", outboxBefore, got)
	}
	var pending int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant.TenantID).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("aprovações deveriam continuar pendentes, decisões=%d", pending)
	}
}

// scopePermissionGate autentica um principal fixo e autoriza apenas o conjunto
// de permissões informado, preservando a permissão dinâmica resolvida pela
// rota de decisão.
type scopePermissionGate struct {
	principal platformauth.Principal
	token     string
	allowed   map[platformauth.Permission]bool
}

func (g scopePermissionGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if authorization != "Bearer "+g.token {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g scopePermissionGate) Allows(_ platformauth.Principal, permission platformauth.Permission) bool {
	return g.allowed[permission]
}
