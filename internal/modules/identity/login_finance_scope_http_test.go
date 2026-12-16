package identity_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestFinanceScopeHTTPSessionContract cobre o item 3 do reteste d9e2d9f: o
// JSON HTTP real de login/refresh/ativação (bootstrap/complete) expõe
// user.financeCompanyIds (nunca null), tanto para escopo global (todo o
// tenant) quanto restricted (só a lista explícita) — até aqui só provado via
// chamada direta ao LoginService (TestLoginExposesFinanceScopeCompaniesInSession),
// nunca pela camada HTTP (contrato auth-login-v1).
func TestFinanceScopeHTTPSessionContract(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "fin-http-"+uuid.NewString())
	const password = "Finance-Http-Pass-789!"

	mux := http.NewServeMux()
	for _, route := range identity.PublicLoginRoutes(f.service, nil) {
		mux.Handle(route.Pattern, route.Handler)
	}

	post := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.210:1234"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Bootstrap/complete (ativação): a sessão da própria ativação já traz
	// financeCompanyIds, usuário nasce "global" (migration 0073) -> deve
	// expor todas as empresas do tenant, não só a da ativação.
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	token, _, err := f.repo.IssueCredentialToken(ctxTenant, owner.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	companyB := f.addCompanyUnlinked(t, owner.TenantID, "00.000.000/0002-FINHTTP-"+uuid.NewString()[:8])

	activateRec := post("/v1/auth/bootstrap/complete", map[string]any{
		"token": token, "password": password, "companyId": owner.CompanyID.String(),
	})
	if activateRec.Code != http.StatusOK {
		t.Fatalf("bootstrap/complete: %d %s", activateRec.Code, activateRec.Body.String())
	}
	assertSessionFinanceScope(t, activateRec, identity.FinanceScopeGlobal)
	activateBody := decodeAdminBody(t, activateRec)
	activateUser, ok := activateBody["user"].(map[string]any)
	if !ok {
		t.Fatalf("user ausente ou não é objeto: %#v", activateBody["user"])
	}
	financeIDsAny, ok := activateUser["financeCompanyIds"].([]any)
	if !ok {
		t.Fatalf("financeCompanyIds ausente ou não é lista: %#v", activateUser["financeCompanyIds"])
	}
	seen := map[string]bool{}
	for _, id := range financeIDsAny {
		seen[id.(string)] = true
	}
	if len(seen) != 2 || !seen[owner.CompanyID.String()] || !seen[companyB.String()] {
		t.Fatalf("financeCompanyIds da ativação = %v, esperado as 2 empresas do tenant (global)", financeIDsAny)
	}
	refreshToken := activateBody["refreshToken"].(string)

	rotated := post("/v1/auth/refresh", map[string]any{"refreshToken": refreshToken})
	assertSessionFinanceScope(t, rotated, identity.FinanceScopeGlobal)
	refreshToken = decodeAdminBody(t, rotated)["refreshToken"].(string)

	t.Run("bootstrap de escopo restrito", func(t *testing.T) {
		pending := f.onboard(t, "fin-http-restricted-bootstrap-"+uuid.NewString())
		if _, err := f.adminPool.Exec(f.ctx, `UPDATE identity.app_user SET finance_scope='restricted',email='bootstrap.' || id::text || '@amparius.invalid' WHERE tenant_id=$1 AND id=$2`, pending.TenantID, pending.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		ctx := db.WithTenant(f.ctx, pending.TenantID)
		token, _, err := f.repo.IssueCredentialToken(ctx, pending.OwnerUserID, "bootstrap", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		rec := post("/v1/auth/bootstrap/complete", map[string]any{"token": token, "password": password, "companyId": pending.CompanyID.String()})
		assertSessionFinanceScope(t, rec, identity.FinanceScopeRestricted)
	})

	t.Run("login JSON expõe financeCompanyIds (global = todo o tenant)", func(t *testing.T) {
		rec := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String(),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
		}
		assertSessionFinanceScope(t, rec, identity.FinanceScopeGlobal)
		body := decodeAdminBody(t, rec)
		userBody, ok := body["user"].(map[string]any)
		if !ok {
			t.Fatalf("user ausente ou não é objeto: %#v", body["user"])
		}
		ids, ok := userBody["financeCompanyIds"].([]any)
		if !ok {
			t.Fatalf("financeCompanyIds ausente ou não é lista: %#v", userBody["financeCompanyIds"])
		}
		got := map[string]bool{}
		for _, id := range ids {
			got[id.(string)] = true
		}
		if len(got) != 2 || !got[owner.CompanyID.String()] || !got[companyB.String()] {
			t.Fatalf("financeCompanyIds do login = %v, esperado as 2 empresas do tenant", ids)
		}
	})

	t.Run("restringir e refresh JSON expõe só a lista explícita (nunca null)", func(t *testing.T) {
		if _, err := f.repo.SetUserFinanceScope(ctxTenant, "fin-http-restrict-"+uuid.NewString(),
			owner.OwnerUserID, owner.OwnerUserID, identity.FinanceScopeRestricted, []uuid.UUID{companyB}); err != nil {
			t.Fatalf("restringir owner: %v", err)
		}

		rec := post("/v1/auth/refresh", map[string]any{"refreshToken": refreshToken})
		if rec.Code != http.StatusOK {
			t.Fatalf("refresh: %d %s", rec.Code, rec.Body.String())
		}
		assertSessionFinanceScope(t, rec, identity.FinanceScopeRestricted)
		body := decodeAdminBody(t, rec)
		userBody, ok := body["user"].(map[string]any)
		if !ok {
			t.Fatalf("user ausente ou não é objeto: %#v", body["user"])
		}
		ids, ok := userBody["financeCompanyIds"].([]any)
		if !ok {
			t.Fatalf("financeCompanyIds ausente ou não é lista: %#v", userBody["financeCompanyIds"])
		}
		if len(ids) != 1 || ids[0].(string) != companyB.String() {
			t.Fatalf("financeCompanyIds do refresh = %v, esperado só [%s]", ids, companyB)
		}
	})

	t.Run("restringir a lista vazia expõe [] no JSON, nunca null", func(t *testing.T) {
		if _, err := f.repo.SetUserFinanceScope(ctxTenant, "fin-http-empty-"+uuid.NewString(),
			owner.OwnerUserID, owner.OwnerUserID, identity.FinanceScopeRestricted, nil); err != nil {
			t.Fatalf("restringir owner a vazio: %v", err)
		}
		rec := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String(),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
		}
		assertSessionFinanceScope(t, rec, identity.FinanceScopeRestricted)
		raw, exists := decodeRawUserField(t, rec, "financeCompanyIds")
		if !exists {
			t.Fatalf("financeCompanyIds ausente no corpo: %s", rec.Body.String())
		}
		if string(raw) == "null" {
			t.Fatalf("financeCompanyIds não pode ser null, veio %s", raw)
		}
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil {
			t.Fatalf("financeCompanyIds não é array: %v (%s)", err, raw)
		}
		if len(ids) != 0 {
			t.Fatalf("financeCompanyIds = %v, esperado []", ids)
		}
	})
	t.Run("operador global com finance:write sem identity.user:read", func(t *testing.T) {
		if _, err := f.adminPool.Exec(f.ctx, `DELETE FROM identity.group_permission WHERE tenant_id=$1 AND module_code='identity.user' AND action='read'`, owner.TenantID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(f.ctx, `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		rec := post("/v1/auth/login", map[string]any{"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String()})
		assertSessionFinanceScope(t, rec, identity.FinanceScopeGlobal)
		raw, _ := decodeRawUserField(t, rec, "effectivePermissions")
		var permissions []string
		if err := json.Unmarshal(raw, &permissions); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(permissions, "finance:write") || slices.Contains(permissions, "identity.user:read") {
			t.Fatalf("permissões do operador não atendem à fixture: %v", permissions)
		}
	})

}

// TestFinanceScopeHTTPRecoveryContract cobre o item 2 do reteste r3/r4 (#259):
// o contrato auth-login-v1 afirma que recovery/complete expõe
// user.financeCompanyIds como login/refresh/bootstrap, mas isso nunca foi
// provado por HTTP real — só bootstrap/complete (TestFinanceScopeHTTPSessionContract).
func TestFinanceScopeHTTPRecoveryContract(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "fin-http-rec-"+uuid.NewString())
	const initialPassword = "Finance-Http-Rec-Init-1!"
	const newPassword = "Finance-Http-Rec-New-789!"
	f.activate(t, owner, initialPassword)

	companyB := f.addCompanyUnlinked(t, owner.TenantID, "00.000.000/0002-FINHTTPREC-"+uuid.NewString()[:8])

	mux := http.NewServeMux()
	for _, route := range identity.PublicLoginRoutes(f.service, nil) {
		mux.Handle(route.Pattern, route.Handler)
	}
	post := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.211:1234"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	token, _, err := f.repo.IssueCredentialToken(ctxTenant, owner.OwnerUserID, "recovery", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	rec := post("/v1/auth/recovery/complete", map[string]any{
		"token": token, "password": newPassword, "companyId": owner.CompanyID.String(),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recovery/complete: %d %s", rec.Code, rec.Body.String())
	}
	assertSessionFinanceScope(t, rec, identity.FinanceScopeGlobal)
	body := decodeAdminBody(t, rec)
	userBody, ok := body["user"].(map[string]any)
	if !ok {
		t.Fatalf("user ausente ou não é objeto: %#v", body["user"])
	}
	ids, ok := userBody["financeCompanyIds"].([]any)
	if !ok {
		t.Fatalf("financeCompanyIds ausente ou não é lista: %#v", userBody["financeCompanyIds"])
	}
	got := map[string]bool{}
	for _, id := range ids {
		got[id.(string)] = true
	}
	if len(got) != 2 || !got[owner.CompanyID.String()] || !got[companyB.String()] {
		t.Fatalf("financeCompanyIds de recovery/complete = %v, esperado as 2 empresas do tenant (global)", ids)
	}
	if _, err := f.repo.SetUserFinanceScope(ctxTenant, "fin-rec-restrict-"+uuid.NewString(), owner.OwnerUserID, owner.OwnerUserID, identity.FinanceScopeRestricted, []uuid.UUID{companyB}); err != nil {
		t.Fatal(err)
	}
	token, _, err = f.repo.IssueCredentialToken(ctxTenant, owner.OwnerUserID, "recovery", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = post("/v1/auth/recovery/complete", map[string]any{"token": token, "password": "Finance-Http-Rec-Next-789!", "companyId": owner.CompanyID.String()})
	assertSessionFinanceScope(t, rec, identity.FinanceScopeRestricted)
	raw, _ := decodeRawUserField(t, rec, "financeCompanyIds")
	var restrictedIDs []uuid.UUID
	if err := json.Unmarshal(raw, &restrictedIDs); err != nil || !slices.Equal(restrictedIDs, []uuid.UUID{companyB}) {
		t.Fatalf("financeCompanyIds do recovery restrito: %s (%v)", raw, err)
	}

}

func assertSessionFinanceScope(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("sessão HTTP: %d %s", rec.Code, rec.Body.String())
	}
	raw, exists := decodeRawUserField(t, rec, "financeScope")
	if !exists || string(raw) != `"`+want+`"` {
		t.Fatalf("user.financeScope=%q, esperado %q", strings.Trim(string(raw), `"`), want)
	}
}

// decodeRawUserField devolve o JSON crudo de um campo de body.user, para
// distinguir "ausente", "null" e "[]" sem a normalização de encoding/json em
// map[string]any.
func decodeRawUserField(t *testing.T, rec *httptest.ResponseRecorder, field string) (json.RawMessage, bool) {
	t.Helper()
	var raw struct {
		User map[string]json.RawMessage `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("corpo não é JSON: %v %s", err, rec.Body.String())
	}
	value, ok := raw.User[field]
	return value, ok
}
