package finance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestCategoryCRUDPostgres(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN required")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := identities.Onboard(ctx, identity.DevelopmentRequest("category-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	other, err := identities.Onboard(ctx, identity.DevelopmentRequest("category-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	global := auth.FinanceCompanyScope{Global: true}
	restricted := auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{tenant.CompanyID}}
	empty := auth.FinanceCompanyScope{}
	tenantCtx := db.WithTenant(ctx, tenant.TenantID)
	mux := http.NewServeMux()
	const path = "/v1/finance/categories"
	for _, route := range finance.AuthenticatedRoutes(repo) {
		if !strings.Contains(route.Pattern, path) {
			continue
		}
		want := auth.PermissionFinanceWrite
		if strings.HasPrefix(route.Pattern, "GET ") {
			want = auth.PermissionFinanceRead
		}
		if route.Permission != want {
			t.Fatalf("route %s permission %s", route.Pattern, route.Permission)
		}
		mux.Handle(route.Pattern, route.Handler)
	}
	request := func(base context.Context, scope auth.FinanceCompanyScope, method, target, body, key string, status int, code string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(auth.WithFinanceScope(base, scope))
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status || !strings.Contains(rec.Body.String(), code) {
			t.Fatalf("%s %s: got %d %s, want %d %s", method, target, rec.Code, rec.Body.String(), status, code)
		}
		return rec.Body.Bytes()
	}
	decode := func(data []byte) finance.Category {
		t.Helper()
		var item finance.Category
		if err := json.Unmarshal(data, &item); err != nil || item.ID == uuid.Nil {
			t.Fatalf("category: %v %s", err, data)
		}
		return item
	}
	post := func(scope auth.FinanceCompanyScope, body string, status int, code string) []byte {
		t.Helper()
		return request(tenantCtx, scope, "POST", path, body, "key", status, code)
	}
	const body = `{"name":"Ops 272","direction_hint":"both"}`
	request(tenantCtx, global, "POST", path, body, "", 400, "VALIDATION_ERROR")
	post(global, `{"name":"Ops invalid","direction_hint":"invalid"}`, 400, "VALIDATION_ERROR")
	shared := decode(post(global, body, 201, ""))
	if shared.CompanyID != nil || shared.Version != 1 {
		t.Fatalf("global: %+v", shared)
	}
	if replay := decode(post(global, body, 200, "")); replay != shared {
		t.Fatalf("replay: %+v", replay)
	}
	post(global, `{"name":"ops 272","direction_hint":"both"}`, 409, "FINANCE_CONFLICT")
	post(global, `{"name":"Ops 272","direction_hint":"payable"}`, 409, "FINANCE_CONFLICT")
	collision := decode(post(global, `{"name":"Ops-272","direction_hint":"both"}`, 201, ""))
	if collision.Code != shared.Code+"_2" {
		t.Fatalf("collision: %+v", collision)
	}
	post(restricted, body, 403, "FINANCE_SCOPE_DENIED")
	companyBody := `{"name":"Ops 272","direction_hint":"both","company_id":"` + tenant.CompanyID.String() + `"}`
	company := decode(post(restricted, companyBody, 201, ""))
	if company.CompanyID == nil || *company.CompanyID != tenant.CompanyID {
		t.Fatalf("company: %+v", company)
	}
	if replayCo := decode(post(restricted, companyBody, 200, "")); replayCo.ID != company.ID || replayCo.Code != company.Code || replayCo.Name != company.Name || replayCo.Version != company.Version || replayCo.CompanyID == nil || *replayCo.CompanyID != *company.CompanyID {
		t.Fatalf("restricted replay: %+v", replayCo)
	}
	post(restricted, `{"name":"Ops 272","direction_hint":"payable","company_id":"`+tenant.CompanyID.String()+`"}`, 409, "FINANCE_CONFLICT")
	post(empty, companyBody, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch := func(base context.Context, scope auth.FinanceCompanyScope, id uuid.UUID, body string, status int, code string) []byte {
		t.Helper()
		return request(base, scope, "PATCH", path+"/"+id.String(), body, "", status, code)
	}
	const disable = `{"status":"inactive","expected_version":1}`
	patch(tenantCtx, restricted, shared.ID, disable, 403, "FINANCE_SCOPE_DENIED")
	patch(tenantCtx, empty, company.ID, disable, 404, "FINANCE_REFERENCE_NOT_FOUND")
	otherCtx := db.WithTenant(ctx, other.TenantID)
	patch(otherCtx, global, company.ID, disable, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(tenantCtx, global, collision.ID, `{"name":"ops 272","expected_version":1}`, 409, "FINANCE_CONFLICT")
	patch(tenantCtx, global, shared.ID, `{"code":"invalid","expected_version":1}`, 400, "VALIDATION_ERROR")
	patch(tenantCtx, global, shared.ID, disable, 200, "inactive")
	post(global, body, 409, "FINANCE_CONFLICT")
	patch(tenantCtx, global, shared.ID, disable, 409, "VERSION_CONFLICT")
	updated := decode(patch(tenantCtx, global, shared.ID, `{"name":"Operacao","status":"active","expected_version":2}`, 200, ""))
	if updated.Name != "Operacao" || updated.Status != "active" || updated.Code != shared.Code || updated.Version != 3 {
		t.Fatalf("patch: %+v", updated)
	}
	list := request(tenantCtx, restricted, "GET", path+"?company_id="+tenant.CompanyID.String()+"&status=active", "", "", 200, "")
	if !strings.Contains(string(list), shared.ID.String()) || !strings.Contains(string(list), company.ID.String()) {
		t.Fatalf("restricted list: %s", list)
	}
	list = request(tenantCtx, empty, "GET", path, "", "", 200, "")
	if strings.Contains(string(list), company.ID.String()) {
		t.Fatalf("restricted list exposed company: %s", list)
	}
	request(tenantCtx, global, "GET", path+"?limit=1", "", "", 200, `"next_offset":1`)
	err = database.WithTenantTx(otherCtx, func(ctx context.Context, tx pgx.Tx) error {
		var count int
		var super, bypass, canDelete, canRename, canCode, canCompany, canDirection, canOrigin bool
		var role string
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance.category WHERE id=$1`, company.ID).Scan(&count); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT current_user,rolsuper,rolbypassrls,
   has_table_privilege('finance.category','DELETE'),
   has_column_privilege('finance.category','name','UPDATE'),
   has_column_privilege('finance.category','code','UPDATE'),
   has_column_privilege('finance.category','company_id','UPDATE'),
   has_column_privilege('finance.category','direction_hint','UPDATE'),
   has_column_privilege('finance.category','origin','UPDATE')
   FROM pg_roles WHERE rolname=current_user`).Scan(&role, &super, &bypass, &canDelete, &canRename, &canCode, &canCompany, &canDirection, &canOrigin); err != nil {
			return err
		}
		if count != 0 || role != "amparius_app" || super || bypass || canDelete || !canRename || canCode || canCompany || canDirection || canOrigin {
			t.Errorf("RLS/grants: count=%d role=%s super=%t bypass=%t delete=%t rename=%t code=%t company=%t direction=%t origin=%t", count, role, super, bypass, canDelete, canRename, canCode, canCompany, canDirection, canOrigin)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
