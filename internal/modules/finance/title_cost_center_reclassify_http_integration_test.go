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
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestTitleCostCenterReclassifyHTTP cobre a rota real
// PATCH /v1/finance/titles/{id}/cost-center (FIN-01D #147) pelo handler
// productionHandler, não pelo Repository direto: rework exigido pelo Analista
// porque a cobertura anterior (title_cost_center_reclassify_integration_test.go)
// só chamava Repository.ReclassifyTitleCostCenter.
func TestTitleCostCenterReclassifyHTTP(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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

	var tenants []uuid.UUID
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		}
		enable := []string{
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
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
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cost_center WHERE tenant_id = ANY($1::uuid[])",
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
		for _, statement := range enable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	onboard := func() auth.OIDCIdentity {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin147-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		tenants = append(tenants, result.TenantID)
		subject := "finance-147-" + uuid.NewString()
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		return auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	}

	ownerA := onboard()
	ownerB := onboard()
	tokens := map[string]auth.OIDCIdentity{"owner-a": ownerA, "owner-b": ownerB}
	invalidScope := ownerA
	invalidScope.CompanyID = ownerB.CompanyID
	tokens["invalid-scope"] = invalidScope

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

	// Centros de custo da empresa A e um de outra empresa (B), inseridos
	// diretamente: não há caso de uso público para criá-los nesta fatia.
	var centerA1, centerA2, centerOther uuid.UUID
	tenantCtxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, ownerA.TenantID), ownerA.CompanyID))
	if err := database.WithTenantTx(tenantCtxA, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			ownerA.TenantID, ownerA.CompanyID, "centro-1", "Centro 1", "active").Scan(&centerA1); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			ownerA.TenantID, ownerA.CompanyID, "centro-2", "Centro 2", "active").Scan(&centerA2)
	}); err != nil {
		t.Fatalf("criar centros da empresa A: %v", err)
	}
	tenantCtxB := testFinanceScope(db.WithCompany(db.WithTenant(ctx, ownerB.TenantID), ownerB.CompanyID))
	if err := database.WithTenantTx(tenantCtxB, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			ownerB.TenantID, ownerB.CompanyID, "centro-outro", "Centro Outro", "active").Scan(&centerOther)
	}); err != nil {
		t.Fatalf("criar centro da empresa B: %v", err)
	}

	newTitle := func(costCenterID uuid.UUID) string {
		t.Helper()
		body := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"`
		if costCenterID != uuid.Nil {
			body += `,"cost_center_id":"` + costCenterID.String() + `"`
		}
		body += `}`
		req := httptest.NewRequest(http.MethodPost, "/v1/finance/titles", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer owner-a")
		req.Header.Set("Idempotency-Key", "reclass-title-"+uuid.NewString())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar título: status=%d body=%s", rec.Code, rec.Body)
		}
		var created struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
			t.Fatalf("título criado inválido: %s", rec.Body)
		}
		return created.ID
	}

	patch := func(token, titleID, idempotencyKey, body string) (int, []byte) {
		t.Helper()
		path := "/v1/finance/titles/" + titleID + "/cost-center"
		req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}

	t.Run("sucesso com remoção do centro de custo", func(t *testing.T) {
		titleID := newTitle(centerA1)
		status, body := patch("owner-a", titleID, "http-remove-1",
			`{"cost_center_id":null,"expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusOK {
			t.Fatalf("remoção: status=%d body=%s", status, body)
		}
		var updated struct {
			CostCenterID any `json:"cost_center_id"`
			Version      int `json:"version"`
		}
		if err := json.Unmarshal(body, &updated); err != nil {
			t.Fatal(err)
		}
		if updated.CostCenterID != nil || updated.Version != 2 {
			t.Fatalf("resposta da remoção inesperada: %+v", updated)
		}
		var persisted *uuid.UUID
		if err := admin.QueryRow(ctx, `SELECT cost_center_id FROM finance.title WHERE id=$1`, titleID).Scan(&persisted); err != nil {
			t.Fatal(err)
		}
		if persisted != nil {
			t.Fatalf("remoção não persistiu: cost_center_id=%v", persisted)
		}
	})

	t.Run("sucesso trocando de centro de custo", func(t *testing.T) {
		titleID := newTitle(centerA1)
		status, body := patch("owner-a", titleID, "http-switch-1",
			`{"cost_center_id":"`+centerA2.String()+`","expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusOK {
			t.Fatalf("troca: status=%d body=%s", status, body)
		}
		if !strings.Contains(string(body), centerA2.String()) {
			t.Fatalf("resposta não reflete o novo centro: %s", body)
		}
		var persisted uuid.UUID
		if err := admin.QueryRow(ctx, `SELECT cost_center_id FROM finance.title WHERE id=$1`, titleID).Scan(&persisted); err != nil {
			t.Fatal(err)
		}
		if persisted != centerA2 {
			t.Fatalf("troca não persistiu: %v", persisted)
		}
	})

	t.Run("400 para validação obrigatória ausente ou inválida", func(t *testing.T) {
		titleID := newTitle(centerA1)
		status, body := patch("owner-a", titleID, "", `{"expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("sem Idempotency-Key: status=%d body=%s", status, body)
		}
		status, body = patch("owner-a", titleID, "http-bad-1", `{"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("sem expected_version: status=%d body=%s", status, body)
		}
		status, body = patch("owner-a", titleID, "http-bad-2", `{"expected_version":1}`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("sem reason_code: status=%d body=%s", status, body)
		}
		status, body = patch("owner-a", titleID, "http-bad-3", `{"expected_version":1,"reason_code":"Motivo com espaço"}`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("reason_code fora do vocabulário: status=%d body=%s", status, body)
		}
		status, body = patch("owner-a", titleID, "http-bad-4", `{not-json`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("corpo inválido: status=%d body=%s", status, body)
		}
		status, body = patch("owner-a", titleID, "http-bad-5", `{"cost_center_id":"nao-e-uuid","expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("cost_center_id inválido: status=%d body=%s", status, body)
		}
	})

	t.Run("409 VERSION_CONFLICT pelo handler real", func(t *testing.T) {
		titleID := newTitle(centerA1)
		status, body := patch("owner-a", titleID, "http-vconflict-1",
			`{"cost_center_id":"`+centerA2.String()+`","expected_version":99,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusConflict || !strings.Contains(string(body), "VERSION_CONFLICT") {
			t.Fatalf("versão divergente: status=%d body=%s", status, body)
		}
	})

	t.Run("409 IDEMPOTENCY_CONFLICT pelo handler real", func(t *testing.T) {
		titleID := newTitle(centerA1)
		key := "http-idem-1"
		status, body := patch("owner-a", titleID, key,
			`{"cost_center_id":"`+centerA2.String()+`","expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusOK {
			t.Fatalf("primeira chamada: status=%d body=%s", status, body)
		}
		// Mesma chave, mesmo destino: replay idempotente com sucesso.
		status, body = patch("owner-a", titleID, key,
			`{"cost_center_id":"`+centerA2.String()+`","expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusOK {
			t.Fatalf("replay idempotente: status=%d body=%s", status, body)
		}
		// Mesma chave, destino diferente: conflito.
		status, body = patch("owner-a", titleID, key,
			`{"cost_center_id":"`+centerA1.String()+`","expected_version":2,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusConflict || !strings.Contains(string(body), "IDEMPOTENCY_CONFLICT") {
			t.Fatalf("chave reutilizada com destino diferente: status=%d body=%s", status, body)
		}
	})

	t.Run("autenticação e permissão conforme contrato", func(t *testing.T) {
		titleID := newTitle(centerA1)
		path := `{"expected_version":1,"reason_code":"correcao_centro_custo"}`
		status, body := patch("", titleID, "http-auth-1", path)
		if status != http.StatusUnauthorized || !strings.Contains(string(body), "AUTHENTICATION_REQUIRED") {
			t.Fatalf("sem token: status=%d body=%s", status, body)
		}
		status, body = patch("invalid-scope", titleID, "http-auth-2", path)
		if status != http.StatusForbidden || !strings.Contains(string(body), "SCOPE_FORBIDDEN") {
			t.Fatalf("escopo inválido: status=%d body=%s", status, body)
		}
		// owner-b não tem acesso ao título da empresa A: referência não
		// encontrada neste tenant, nunca um 200/403 que revele existência.
		status, body = patch("owner-b", titleID, "http-auth-3",
			`{"cost_center_id":"`+centerOther.String()+`","expected_version":1,"reason_code":"correcao_centro_custo"}`)
		if status != http.StatusNotFound || !strings.Contains(string(body), "FINANCE_REFERENCE_NOT_FOUND") {
			t.Fatalf("cross-tenant: status=%d body=%s", status, body)
		}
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
		req := httptest.NewRequest(http.MethodPatch, "/v1/finance/titles/"+titleID+"/cost-center", strings.NewReader(path)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer owner-a")
		req.Header.Set("Idempotency-Key", "http-auth-4")
		rec := httptest.NewRecorder()
		denied.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "PERMISSION_DENIED") {
			t.Fatalf("sem permissão finance:write: status=%d body=%s", rec.Code, rec.Body)
		}
	})
}
