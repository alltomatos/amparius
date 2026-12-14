package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPreviewInstallmentSettlementPostgres prova a invariante central da F1b
// (parecer do Analista sobre o P2 da quitação de AR, ADR 0058): a prévia
// calculada por PreviewInstallmentSettlement bate exatamente com a baixa real
// feita em seguida com os mesmos installmentID/valor/data — mesma composição
// de principal, multa, juros, desconto e total devido — e nunca grava nada
// (a parcela continua com saldo integral até a baixa real). Também prova
// escopo por CNPJ (parcela existente fora do escopo restrito -> ErrNotFound,
// equivalente ao 404 FINANCE_REFERENCE_NOT_FOUND) e isolamento por tenant.
func TestPreviewInstallmentSettlementPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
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

	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	onboard := func(label string) identity.OnboardingResult {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("prevw-"+label+"-"+uuid.NewString()))
		if err != nil {
			t.Fatalf("onboarding %s: %v", label, err)
		}
		cleanupPreviewTenant(t, admin, result.TenantID)
		return result
	}
	tenantA := onboard("a")
	tenantB := onboard("b")

	globalCtxA := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantA.TenantID), platformauth.FinanceCompanyScope{Global: true})

	// Segunda empresa no mesmo tenant A, para provar o escopo restrito.
	var companyB uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status) VALUES ($1,'22222222000122','Empresa B','funeral','active') RETURNING id`, tenantA.TenantID).Scan(&companyB); err != nil {
		t.Fatalf("criar empresa B: %v", err)
	}

	december := func(day int) time.Time { return time.Date(2026, 12, day, 15, 0, 0, 0, time.UTC) }
	paidAt := december(20)
	expiredUntil := december(10)
	_, err = repo.CreateChargeRule(globalCtxA, finance.ChargeRule{
		Direction: "receivable", CompanyID: tenantA.CompanyID,
		PenaltyRateMicros: 100000, DailyInterestRateMicros: 5000, DiscountRateMicros: 100000,
		ValidFrom: december(1), ValidTo: &expiredUntil,
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err := repo.CreateChargeRule(globalCtxA, finance.ChargeRule{
		Direction:         "receivable",
		PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000, DiscountRateMicros: 50000,
		ValidFrom: december(15),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name                                  string
		dueDate, paidAt                       time.Time
		ruleID                                uuid.UUID
		penalty, interest, discount, totalDue int64
		daysLate                              int
	}{
		{name: "regra vencida", dueDate: december(1), paidAt: december(12), totalDue: 100000, daysLate: 11},
		{name: "multa e juros", dueDate: december(10), paidAt: paidAt, ruleID: active.ID,
			penalty: 2000, interest: 1000, totalDue: 103000, daysLate: 10},
		{name: "um dia apos o vencimento", dueDate: december(19), paidAt: paidAt, ruleID: active.ID,
			penalty: 2000, interest: 100, totalDue: 102100, daysLate: 1},
		{name: "desconto no vencimento", dueDate: paidAt, paidAt: paidAt, ruleID: active.ID,
			discount: 5000, totalDue: 95000},
		{name: "desconto antes do vencimento", dueDate: paidAt, paidAt: december(19), ruleID: active.ID,
			discount: 5000, totalDue: 95000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paidAt := tc.paidAt
			title, err := repo.CreateTitle(globalCtxA, finance.Title{Direction: "receivable", AmountCents: 100000,
				DueDate: tc.dueDate, Status: "open", Origin: "manual", CompanyID: tenantA.CompanyID})
			if err != nil {
				t.Fatalf("criar título: %v", err)
			}
			installment, err := repo.CreateInstallment(globalCtxA, finance.Installment{TitleID: title.ID, Number: 1,
				AmountCents: 100000, DueDate: tc.dueDate, Status: "open"})
			if err != nil {
				t.Fatalf("criar parcela: %v", err)
			}

			// Invariante: preview == baixa real com os mesmos installmentID/valor/data.
			preview, principalBefore, err := repo.PreviewInstallmentSettlement(globalCtxA, title.ID, installment.ID, nil, paidAt)
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if principalBefore != 100000 {
				t.Fatalf("principal antes da prévia deveria ser 100000, foi %d", principalBefore)
			}

			if preview.PenaltyTotal != tc.penalty || preview.InterestTotal != tc.interest ||
				preview.DiscountTotal != tc.discount || preview.TotalDue != tc.totalDue || preview.DaysLate != tc.daysLate {
				t.Fatalf("composicao inesperada: %+v", preview)
			}
			if tc.ruleID == uuid.Nil {
				if preview.RuleID != nil || preview.RuleVersion != nil {
					t.Fatalf("regra fora da vigencia aplicada: %+v", preview)
				}
			} else if preview.RuleID == nil || *preview.RuleID != tc.ruleID ||
				preview.RuleVersion == nil || *preview.RuleVersion != active.Version {
				t.Fatalf("regra vigente nao aplicada: %+v", preview)
			}

			// A prévia não grava nada: a parcela continua com saldo integral.
			balances, err := repo.ListInstallmentBalances(globalCtxA, title.ID, 0)
			if err != nil {
				t.Fatalf("listar saldo após preview: %v", err)
			}
			if len(balances) != 1 || balances[0].BalanceCents != 100000 {
				t.Fatalf("preview gravou algo: saldo deveria continuar 100000: %v", balances)
			}

			var payments, settlements int
			if err := admin.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2),
		       (SELECT count(*) FROM finance.settlement WHERE tenant_id=$1 AND installment_id=$2)
	`, tenantA.TenantID, installment.ID).Scan(&payments, &settlements); err != nil {
				t.Fatal(err)
			}
			if payments != 0 || settlements != 0 {
				t.Fatalf("preview persisted %d payments and %d settlements", payments, settlements)
			}

			_, settlement, err := repo.SettleInstallment(globalCtxA, "preview-invariant-"+uuid.NewString(), installment.ID, tc.totalDue, paidAt, "pix", "", uuid.Nil, uuid.Nil)
			if err != nil {
				t.Fatalf("baixar parcela: %v", err)
			}
			if settlement.RuleID != tc.ruleID || settlement.PenaltyTotalCents != preview.PenaltyTotal ||
				settlement.InterestTotalCents != preview.InterestTotal ||
				settlement.DiscountTotalCents != preview.DiscountTotal ||
				settlement.PrincipalPaidCents != preview.PrincipalPaid ||
				settlement.TotalDueCents != preview.TotalDue ||
				settlement.DaysLate != preview.DaysLate ||
				settlement.PrincipalAfterCents != preview.PrincipalAfter {
				t.Fatalf("preview diverge da baixa real: preview=%+v settlement=%+v", preview, settlement)
			}

		})
	}

	// Escopo por CNPJ: parcela existe (empresa A), mas o escopo do usuário é
	// restrito à empresa B -> ErrNotFound, mesma equivalência do 404 da baixa real.
	title2, err := repo.CreateTitle(globalCtxA, finance.Title{Direction: "receivable", AmountCents: 50000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual", CompanyID: tenantA.CompanyID})
	if err != nil {
		t.Fatalf("criar segundo título: %v", err)
	}
	installment2, err := repo.CreateInstallment(globalCtxA, finance.Installment{TitleID: title2.ID, Number: 1,
		AmountCents: 50000, DueDate: title2.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar segunda parcela: %v", err)
	}
	restrictedCtx := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantA.TenantID), platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}})
	if _, _, err := repo.PreviewInstallmentSettlement(restrictedCtx, title2.ID, installment2.ID, nil, paidAt); err != finance.ErrNotFound {
		t.Fatalf("parcela fora do escopo restrito deveria ser ErrNotFound, foi: %v", err)
	}

	// Isolamento por tenant: mesma installmentID não existe no tenant B.
	globalCtxB := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantB.TenantID), platformauth.FinanceCompanyScope{Global: true})
	if _, _, err := repo.PreviewInstallmentSettlement(globalCtxB, title2.ID, installment2.ID, nil, paidAt); err != finance.ErrNotFound {
		t.Fatalf("parcela de outro tenant deveria ser ErrNotFound, foi: %v", err)
	}
}

// TestPreviewInstallmentSettlementHTTP cobre a borda HTTP da prévia (F1b):
// 400 para payment_amount_cents inválido, 403 PERMISSION_DENIED sem
// finance:read, e 200 com a composição oficial (sem id/payment_id, leitura
// pura) para quem tem a permissão.
func TestPreviewInstallmentSettlementHTTP(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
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

	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	result, err := identities.Onboard(ctx, identity.DevelopmentRequest("prevw-http-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboarding: %v", err)
	}
	cleanupPreviewTenant(t, admin, result.TenantID)
	subject := "finance-preview-" + uuid.NewString()
	if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
		t.Fatalf("ativar usuário: %v", err)
	}
	owner := auth.OIDCIdentity{Issuer: "finance-preview-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	tokens := map[string]auth.OIDCIdentity{"owner": owner}
	oidc := auth.OIDCVerifierFunc(func(_ context.Context, token string) (auth.OIDCIdentity, error) {
		if claims, found := tokens[token]; found {
			return claims, nil
		}
		return auth.OIDCIdentity{}, auth.ErrInvalidOIDCToken
	})
	mfa := auth.MFAVerifierFunc(func(context.Context, auth.OIDCIdentity) (bool, error) { return true, nil })
	policy, err := auth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	gate, err := auth.NewService(oidc, mfa, identities, identities, policy, logger)
	if err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: scopedAuthenticatedRoutes(repo),
	}).Handler()

	ctxOwner := platformauth.WithFinanceScope(db.WithTenant(ctx, owner.TenantID), platformauth.FinanceCompanyScope{Global: true})
	title, err := repo.CreateTitle(ctxOwner, finance.Title{Direction: "receivable", AmountCents: 20000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título: %v", err)
	}
	installment, err := repo.CreateInstallment(ctxOwner, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 20000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela: %v", err)
	}

	path := "/v1/finance/titles/" + title.ID.String() + "/installments/" + installment.ID.String() + "/settlement-preview"

	get := func(h http.Handler, path, token, rawQuery string, status int) (map[string]any, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path+rawQuery, nil).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("GET %s%s: status=%d body=%s, esperado %d", path, rawQuery, rec.Code, rec.Body, status)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("resposta inválida: %s", rec.Body)
		}
		return body, rec.Body.String()
	}

	for _, amount := range []string{"", "abc", "0", "-1", "%GG"} {
		if body, _ := get(handler, path, "owner", "?payment_amount_cents="+amount, 400); body["code"] != "VALIDATION_ERROR" {
			t.Fatalf("payment_amount_cents %q: %v", amount, body)
		}
	}
	if body, _ := get(handler, path, "owner", "?payment_amount_cents=20000&paid_at=not-a-date", 400); body["code"] != "VALIDATION_ERROR" {
		t.Fatalf("paid_at inválido deveria ser VALIDATION_ERROR: %v", body)
	}

	for _, tc := range []struct {
		titleID string
		status  int
		code    string
	}{
		{"invalid", 400, "VALIDATION_ERROR"},
		{uuid.NewString(), 404, "FINANCE_REFERENCE_NOT_FOUND"},
	} {
		wrongPath := strings.Replace(path, title.ID.String(), tc.titleID, 1)
		if body, _ := get(handler, wrongPath, "owner", "?payment_amount_cents=20000", tc.status); body["code"] != tc.code {
			t.Fatalf("id de titulo %q: %v", tc.titleID, body)
		}
	}

	// 403: sem finance:read.
	restricted, err := auth.NewRolePolicy(map[string][]auth.Permission{"owner": {auth.PermissionPartyWrite}})
	if err != nil {
		t.Fatal(err)
	}
	withoutFinance, err := auth.NewService(oidc, mfa, identities, identities, restricted, logger)
	if err != nil {
		t.Fatal(err)
	}
	denied := httpserver.New(logger, httpserver.Options{
		Authenticator: withoutFinance, AuthenticatedRoutes: scopedAuthenticatedRoutes(repo),
	}).Handler()
	if _, raw := get(denied, path, "owner", "?payment_amount_cents=20000", 403); !strings.Contains(raw, "PERMISSION_DENIED") {
		t.Fatalf("sem finance:read deveria ser PERMISSION_DENIED: %s", raw)
	}

	routes := finance.AuthenticatedRoutes(repo)
	for i := range routes {
		next := routes[i].Handler
		routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scope := platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{owner.CompanyID}}
			next.ServeHTTP(w, r.WithContext(platformauth.WithFinanceScope(r.Context(), scope)))
		})
	}
	scoped := httpserver.New(logger, httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: routes,
	}).Handler()
	if body, _ := get(scoped, path, "owner", "?payment_amount_cents=20000", 404); body["code"] != "FINANCE_REFERENCE_NOT_FOUND" {
		t.Fatalf("parcela fora do escopo: %v", body)
	}

	// 200: composição oficial, sem id/payment_id (leitura pura).
	body, _ := get(handler, path, "owner", "?paid_at=2026-12-20T12:00:00Z", 200)
	if _, has := body["id"]; has {
		t.Fatalf("prévia não deveria ter id: %v", body)
	}
	if _, has := body["payment_id"]; has {
		t.Fatalf("prévia não deveria ter payment_id: %v", body)
	}
	if body["principal_before_cents"] != float64(20000) || body["total_due_cents"] != float64(20000) || body["payment_amount_cents"] != float64(20000) || body["days_late"] == float64(0) ||
		body["penalty_total_cents"] != float64(0) || body["interest_total_cents"] != float64(0) || body["discount_total_cents"] != float64(0) {
		t.Fatalf("composição sem regra inesperada: %v", body)
	}
	if body["rule_id"] != nil || body["rule_version"] != nil {
		t.Fatalf("sem regra de encargo configurada, rule_id/rule_version deveriam ser null: %v", body)
	}

	// A prévia não gravou nada: a parcela continua com saldo integral.
	balances, err := repo.ListInstallmentBalances(ctxOwner, title.ID, 0)
	if err != nil {
		t.Fatalf("listar saldo: %v", err)
	}
	if len(balances) != 1 || balances[0].BalanceCents != 20000 {
		t.Fatalf("prévia via HTTP gravou algo: %v", balances)
	}
	_, err = repo.CreateChargeRule(ctxOwner, finance.ChargeRule{
		Direction: "receivable", DiscountRateMicros: 50000,
		PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000,
		ValidFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	late, _ := get(handler, path, "owner", "?paid_at=2026-12-02T12:00:00Z", 200)
	if late["payment_amount_cents"] != float64(20420) || late["total_due_cents"] != float64(20420) ||
		late["penalty_total_cents"] != float64(400) || late["interest_total_cents"] != float64(20) {
		t.Fatalf("quitacao em atraso: %v", late)
	}
	paidAt := "2026-12-01T12:00:00Z"
	if conflict, _ := get(handler, path, "owner", "?paid_at="+paidAt+"&payment_amount_cents=20000", 409); conflict["code"] != "FINANCE_CONFLICT" {
		t.Fatalf("sobrepagamento deveria retornar FINANCE_CONFLICT: %v", conflict)
	}
	full, _ := get(handler, path, "owner", "?paid_at="+paidAt, 200)
	if full["payment_amount_cents"] != float64(19000) || full["total_due_cents"] != float64(19000) ||
		full["discount_total_cents"] != float64(1000) {
		t.Fatalf("quitacao com desconto: %v", full)
	}
	payload, err := json.Marshal(map[string]any{
		"installment_id": installment.ID, "amount_cents": full["total_due_cents"], "paid_at": paidAt, "method": "pix",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/finance/payments", strings.NewReader(string(payload))).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer owner")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST pagamento: %d %s", rec.Code, rec.Body)
	}
	history, err := repo.ListSettlementsByInstallment(ctxOwner, installment.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("settlement persistido: %v, erro: %v", history, err)
	}
	settlement := history[0]
	for field, got := range map[string]int64{
		"payment_amount_cents":        settlement.PaymentAmountCents,
		"total_due_cents":             settlement.TotalDueCents,
		"discount_total_cents":        settlement.DiscountTotalCents,
		"penalty_total_cents":         settlement.PenaltyTotalCents,
		"interest_total_cents":        settlement.InterestTotalCents,
		"principal_before_cents":      settlement.PrincipalBeforeCents,
		"principal_after_cents":       settlement.PrincipalAfterCents,
		"principal_paid_cents":        settlement.PrincipalPaidCents,
		"principal_written_off_cents": settlement.PrincipalWrittenOffCents,
	} {
		if full[field] != float64(got) {
			t.Errorf("%s: previa=%v settlement=%d", field, full[field], got)
		}
	}

}

func cleanupPreviewTenant(t *testing.T, admin *pgxpool.Pool, tenant uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		tx, err := admin.Begin(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, statement := range []string{
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"DELETE FROM finance.settlement WHERE tenant_id=$1",
			"DELETE FROM finance.charge_rule WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
			"DELETE FROM identity.onboarding_request WHERE tenant_id=$1",
			"DELETE FROM identity.user_company WHERE tenant_id=$1",
			"DELETE FROM identity.user_role WHERE tenant_id=$1",
			"DELETE FROM identity.role WHERE tenant_id=$1",
			"DELETE FROM identity.user_group WHERE tenant_id=$1",
			"DELETE FROM identity.group_permission WHERE tenant_id=$1",
			"DELETE FROM identity.access_group WHERE tenant_id=$1",
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM identity.app_user WHERE tenant_id=$1",
			"DELETE FROM identity.establishment WHERE tenant_id=$1",
			"DELETE FROM identity.company WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		} {
			var args []any
			if strings.Contains(statement, "$1") {
				args = append(args, tenant)
			}
			if _, err := tx.Exec(ctx, statement, args...); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Error(err)
		}
	})
}
