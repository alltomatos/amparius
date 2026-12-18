package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

func TestCashToleranceMaintenancePostgres(t *testing.T) {
	f := setupCashA2(t)
	tenant, company, actor := f.tenant.TenantID, f.tenant.CompanyID, f.tenant.OwnerUserID
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), `DELETE FROM finance.cash_tolerance WHERE tenant_id=$1`, tenant); err != nil {
			t.Error(err)
		}
	})
	identities, err := identity.NewRepository(f.database)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/finance/cash-tolerances"
	handler := func(enabled bool, scope platformauth.FinanceCompanyScope) http.Handler {
		t.Helper()
		repo, err := finance.NewRepository(f.database, finance.WithCostCenterCompanyAccess(identities), finance.WithCashToleranceGranularEnabled(enabled))
		if err != nil {
			t.Fatal(err)
		}
		principal := scopeHTTPPrincipal(tenant, company)
		principal.UserID = actor
		gate := scopeHTTPGate{principal: principal, token: "token"}
		var routes []httpserver.AuthenticatedRoute
		for _, route := range finance.AuthenticatedRoutes(repo) {
			if strings.Contains(route.Pattern, path) {
				route.Handler = platformauth.ResolveFinanceScopeForTarget(scopeHTTPResolver{scope: scope})(route.Handler)
				routes = append(routes, route)
			}
		}
		server := httpserver.New(nil, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes})
		t.Cleanup(server.Close)
		return server.Handler()
	}
	global := platformauth.FinanceCompanyScope{Global: true}
	h := handler(true, global)
	invoke := func(h http.Handler, method, target, body string, want int, part string) string {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want || !strings.Contains(rec.Body.String(), part) {
			t.Fatalf("%s %s: got %d %s, want %d %s", method, target, rec.Code, rec.Body, want, part)
		}
		return rec.Body.String()
	}
	post := func(method, target, body string, want int, part string) string {
		t.Helper()
		return invoke(h, method, target, body, want, part)
	}
	id := func(raw string) string {
		t.Helper()
		var item struct{ ID string }
		if err := json.Unmarshal([]byte(raw), &item); err != nil || item.ID == "" {
			t.Fatalf("item: %s (%v)", raw, err)
		}
		return item.ID
	}
	body := func(target string, amount int) string {
		return fmt.Sprintf(`{"scope":"session","amount_cents":%d,"valid_from":"2090-01-01"%s}`, amount, target)
	}
	companyB := fmt.Sprintf(`,"company_id":%q`, f.companyB)
	pointB := fmt.Sprintf(`,"point_id":%q`, f.pointB)
	companyA := fmt.Sprintf(`,"company_id":%q`, company)
	// Remove apenas as concessões da fixture e preserva finance:read/write.
	if _, err := f.pool.Exec(f.ctx, `DELETE FROM identity.group_permission WHERE tenant_id=$1 AND module_code='finance' AND action='configure_cash_tolerance'`, tenant); err != nil {
		t.Fatal(err)
	}
	post("POST", path, body(fmt.Sprintf(`,"company_id":%q`, uuid.New()), 1), 403, "PERMISSION_DENIED")
	post("GET", path+"?scope=session&company_id="+f.companyB.String()+"&on_date=2090-01-02", "", 200, `"level":"none"`)
	grant := func(company *uuid.UUID) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO identity.group_permission(tenant_id,group_id,module_code,action,company_id,record_scope)
   SELECT tenant_id,id,'finance','configure_cash_tolerance',$2,'all' FROM identity.access_group WHERE tenant_id=$1 AND code='owner'`, tenant, company); err != nil {
			t.Fatal(err)
		}
	}
	grant(&f.companyB)
	post("POST", path, body("", 1), 403, "PERMISSION_DENIED")
	post("POST", path, body(companyA, 1), 403, "PERMISSION_DENIED")
	post("POST", path, body(fmt.Sprintf(`,"company_id":%q`, f.companyC), 1), 404, "FINANCE_REFERENCE_NOT_FOUND")
	post("POST", path, body(pointB+fmt.Sprintf(`,"company_id":%q`, uuid.New()), 1), 404, "FINANCE_REFERENCE_NOT_FOUND")
	post("GET", path+"?scope=session&point_id="+f.pointB.String()+"&company_id="+uuid.NewString(), "", 404, "FINANCE_REFERENCE_NOT_FOUND")
	post("POST", path, body(pointB+companyA, 1), 409, "FINANCE_COMPANY_MISMATCH")
	hidden := handler(true, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{company}})
	invoke(hidden, "POST", path, body(companyB, 1), 404, "FINANCE_REFERENCE_NOT_FOUND")
	disabled := handler(false, global)
	invoke(disabled, "POST", path, body(companyB, 1), 404, "FINANCE_REFERENCE_NOT_FOUND")

	var companyARule string
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO finance.cash_tolerance(tenant_id,company_id,scope,amount,valid_from)
		VALUES ($1,$2,'session',0,'2020-01-01') RETURNING id::text`, tenant, company).Scan(&companyARule); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE identity.group_permission SET company_id=$2
		WHERE tenant_id=$1 AND module_code='finance' AND action='read' AND company_id IS NULL`, tenant, f.companyB); err != nil {
		t.Fatal(err)
	}
	companyRule := id(post("POST", path, strings.ReplaceAll(body(companyB, 22), "2090-01-01", "2020-01-01"), 201, `"amount_cents":22`))
	post("PATCH", path+"/"+companyRule, `{"expected_version":1,"valid_to":null}`, 200, companyRule)
	if raw := post("GET", path, "", 200, companyRule); strings.Contains(raw, companyARule) {
		t.Fatalf("collection disclosed the rule for A: %s", raw)
	}
	post("GET", path+"?scope=session&company_id="+f.companyB.String(), "", 200, companyRule)
	post("GET", path+"?scope=session&company_id="+company.String(), "", 404, "FINANCE_REFERENCE_NOT_FOUND")
	if _, err := f.pool.Exec(f.ctx, `UPDATE identity.group_permission SET company_id=NULL
		WHERE tenant_id=$1 AND module_code='finance' AND action='read' AND company_id=$2`, tenant, f.companyB); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `DELETE FROM finance.cash_tolerance WHERE tenant_id=$1 AND id IN ($2,$3)`, tenant, companyRule, companyARule); err != nil {
		t.Fatal(err)
	}

	grant(nil)
	post("POST", path, body("", 30), 201, `"amount_cents":30`)
	post("POST", path, body(companyB, 20), 201, `"amount_cents":20`)
	pointID := id(post("POST", path, body(pointB, 0), 201, `"amount_cents":0`))
	post("POST", path, body(pointB, 10), 409, "CASH_TOLERANCE_OVERLAP")
	preview := path + "?scope=session&point_id=" + f.pointB.String() + "&on_date="
	post("GET", preview+"2090-01-02", "", 200, `"effective":{"amount_cents":0,"level":"point"}`)
	post("GET", path+"?scope=session&company_id="+f.companyB.String()+"&on_date=2090-01-02", "", 200, `"effective":{"amount_cents":20,"level":"company"}`)
	invoke(disabled, "GET", path+"?scope=session&on_date=2090-01-02", "", 200, `"effective":{"amount_cents":30,"level":"tenant"}`)
	post("PATCH", path+"/"+pointID, `{"expected_version":99,"valid_to":null}`, 200, `"version":1`)
	post("PATCH", path+"/"+pointID, `{"expected_version":99,"valid_to":"inválida"}`, 409, "VERSION_CONFLICT")
	post("PATCH", path+"/"+pointID, `{"expected_version":1,"valid_to":"2090-01-03"}`, 200, `"version":2`)
	post("PATCH", path+"/"+pointID, `{"expected_version":1,"valid_to":"2090-01-03"}`, 200, `"version":2`)
	post("PATCH", path+"/"+pointID, `{"expected_version":2,"valid_to":"2090-01-04"}`, 400, "VALIDATION_ERROR")
	post("PATCH", path+"/"+pointID, `{"expected_version":2,"valid_to":null}`, 400, "VALIDATION_ERROR")
	post("GET", preview+"2090-01-03", "", 200, pointID)
	post("GET", preview+"2090-01-04", "", 200, `"effective":{"amount_cents":20,"level":"company"}`)
	batch := func(target string, amount int) string {
		return strings.Replace(body(target, amount), `"session"`, `"batch"`, 1)
	}
	post("POST", path, batch("", 40), 201, `"amount_cents":40`)
	post("POST", path, batch(companyB, 50), 201, `"amount_cents":50`)
	post("POST", path, batch(pointB, 60), 400, "VALIDATION_ERROR")
	post("GET", path+"?scope=batch&company_id="+f.companyB.String()+"&on_date=2090-01-02", "", 200, `"effective":{"amount_cents":50,"level":"company"}`)
	post("GET", path+"?scope=batch&company_id="+company.String()+"&on_date=2090-01-02", "", 200, `"effective":{"amount_cents":40,"level":"tenant"}`)

	var logs int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND resource_type='finance.cash_tolerance' AND resource_id=$2`, tenant, pointID).Scan(&logs); err != nil || logs != 2 {
		t.Fatalf("auditoria de edição: %d (%v)", logs, err)
	}
	if _, err := f.pool.Exec(f.ctx, `DELETE FROM finance.cash_tolerance WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
}
