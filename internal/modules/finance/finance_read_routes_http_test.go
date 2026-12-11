package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceReadRoutesHTTP exercita as rotas novas pela borda HTTP real com
// autenticação de dois tenants: GET payment-thresholds devolve 200 e o teto
// vigente da empresa (sem o vencido) e lista vazia no outro tenant;
// GET titles/{id}/settlements devolve 200 com a baixa, 200 vazio para título
// sem baixas e 404 FINANCE_REFERENCE_NOT_FOUND para título de outro tenant.
func TestFinanceReadRoutesHTTP(t *testing.T) {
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

	var tenants []uuid.UUID
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		for _, statement := range []string{
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		} {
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
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment_threshold WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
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
		} {
			if _, err := tx.Exec(cleanupCtx, statement, tenants); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
		for _, statement := range []string{
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		} {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	onboard := func(label string) auth.OIDCIdentity {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("finread-"+label+"-"+uuid.NewString()))
		if err != nil {
			t.Fatalf("onboarding %s: %v", label, err)
		}
		tenants = append(tenants, result.TenantID)
		subject := "finance-read-" + uuid.NewString()
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
			t.Fatalf("ativar usuário %s: %v", label, err)
		}
		return auth.OIDCIdentity{Issuer: "finance-read-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	}
	ownerA := onboard("a")
	ownerB := onboard("b")

	tokens := map[string]auth.OIDCIdentity{"owner-a": ownerA, "owner-b": ownerB}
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

	ctxA := testFinanceScope(db.WithTenant(ctx, ownerA.TenantID))
	expiredTo := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := repo.CreatePaymentThreshold(ctxA, ownerA.CompanyID, 100000,
		time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), &expiredTo); err != nil {
		t.Fatalf("criar teto vencido: %v", err)
	}
	currentThreshold, err := repo.CreatePaymentThreshold(ctxA, ownerA.CompanyID, 500000,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("criar teto vigente: %v", err)
	}

	title, err := repo.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título: %v", err)
	}
	installment, err := repo.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela: %v", err)
	}
	_, settlement, err := repo.SettleInstallment(ctxA, "read-http-settle", installment.ID, 100000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixar parcela: %v", err)
	}
	emptyTitle, err := repo.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 50000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título sem baixas: %v", err)
	}

	get := func(token, path string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("GET %s: status=%d body=%s, esperado %d", path, rec.Code, rec.Body, status)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("GET %s resposta inválida: %s", path, rec.Body)
		}
		return body
	}

	// Tetos: tenant A vê o vigente (não o vencido); tenant B vê lista vazia.
	thresholds := get("owner-a", "/v1/finance/payment-thresholds", 200)
	list, _ := thresholds["items"].([]any)
	if len(list) != 1 {
		t.Fatalf("tenant A deveria ver 1 teto vigente, viu %d: %v", len(list), thresholds)
	}
	first, _ := list[0].(map[string]any)
	if first["id"] != currentThreshold.ID.String() || first["amount_cents"] != float64(500000) {
		t.Fatalf("teto vigente inesperado na resposta: %v", first)
	}
	otherThresholds := get("owner-b", "/v1/finance/payment-thresholds", 200)
	if items, _ := otherThresholds["items"].([]any); len(items) != 0 {
		t.Fatalf("tenant B não deveria ver tetos: %v", otherThresholds)
	}

	// Baixas: tenant A vê a baixa; título sem baixas devolve lista vazia;
	// título de outro tenant responde 404 sem revelar existência.
	settlements := get("owner-a", "/v1/finance/titles/"+title.ID.String()+"/settlements", 200)
	settlementItems, _ := settlements["items"].([]any)
	if len(settlementItems) != 1 {
		t.Fatalf("tenant A deveria ver 1 baixa, viu %d: %v", len(settlementItems), settlements)
	}
	settlementItem, _ := settlementItems[0].(map[string]any)
	if settlementItem["id"] != settlement.ID.String() || settlementItem["principal_paid_cents"] != float64(100000) {
		t.Fatalf("baixa inesperada na resposta: %v", settlementItem)
	}
	emptySettlements := get("owner-a", "/v1/finance/titles/"+emptyTitle.ID.String()+"/settlements", 200)
	if items, _ := emptySettlements["items"].([]any); len(items) != 0 {
		t.Fatalf("título sem baixas deveria devolver lista vazia: %v", emptySettlements)
	}
	crossTenant := get("owner-a", "/v1/finance/titles/"+uuid.NewString()+"/settlements", 404)
	if crossTenant["code"] != "FINANCE_REFERENCE_NOT_FOUND" {
		t.Fatalf("404 deveria ser FINANCE_REFERENCE_NOT_FOUND: %v", crossTenant)
	}
	isolation := get("owner-b", "/v1/finance/titles/"+title.ID.String()+"/settlements", 404)
	if isolation["code"] != "FINANCE_REFERENCE_NOT_FOUND" {
		t.Fatalf("título de outro tenant deveria ser FINANCE_REFERENCE_NOT_FOUND: %v", isolation)
	}
}
