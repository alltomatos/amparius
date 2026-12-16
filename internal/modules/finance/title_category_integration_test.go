package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTitleCategoryPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("PostgreSQL DSNs required")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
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
	tenant, err := identities.Onboard(ctx, identity.DevelopmentRequest("title-category-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	external, err := identities.Onboard(ctx, identity.DevelopmentRequest("title-category-outside-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupOnboardedTenants(t, admin, []uuid.UUID{tenant.TenantID, external.TenantID})
	second := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.company (id,tenant_id,document,name,kind,status)
 VALUES($1,$2,'11.222.333/0201-07','Second company','funeral','active')`, second, tenant.TenantID); err != nil {
		t.Fatal(err)
	}
	seed := func(owner uuid.UUID, company any, code, status string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.category (tenant_id,company_id,code,name,direction_hint,status)
   VALUES($1,$2,$3,$3,'both',$4) RETURNING id`, owner, company, code, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	shared := seed(tenant.TenantID, nil, "global_272", "active")
	local := seed(tenant.TenantID, tenant.CompanyID, "local_272", "active")
	inactive := seed(tenant.TenantID, nil, "inactive_272", "inactive")
	foreign := seed(tenant.TenantID, second, "second_272", "active")
	outside := seed(external.TenantID, nil, "outside_272", "active")
	global := auth.FinanceCompanyScope{Global: true}
	restricted := auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{tenant.CompanyID}}
	noCompanies := auth.FinanceCompanyScope{}
	tenantCtx := auth.WithPrincipal(db.WithTenant(ctx, tenant.TenantID), auth.Principal{TenantID: tenant.TenantID, UserID: tenant.OwnerUserID, Subject: tenant.OwnerUserID.String(), MFAAuthenticated: true, CompanyID: tenant.CompanyID})
	outsideCtx := db.WithTenant(ctx, external.TenantID)
	const path = "/v1/finance/titles"
	mux := http.NewServeMux()
	patchMounted := false
	for _, route := range finance.AuthenticatedRoutes(repo) {
		if route.Pattern == "PATCH "+path+"/{id}/category" {
			patchMounted = true
			if route.Permission != auth.PermissionFinanceWrite {
				t.Fatal("PATCH must require finance:write")
			}
		}
		mux.Handle(route.Pattern, route.Handler)
	}
	if !patchMounted {
		t.Fatal("category PATCH route missing")
	}
	request := func(base context.Context, scope auth.FinanceCompanyScope, method, p, body, key string, want int, fragment string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, p, strings.NewReader(body)).WithContext(auth.WithFinanceScope(base, scope))
		req.Header.Set("Idempotency-Key", key)
		mux.ServeHTTP(rec, req)
		data := rec.Body.String()
		if rec.Code != want || !strings.Contains(data, fragment) {
			t.Fatalf("%s %s got %d %s, want %d %s", method, p, rec.Code, data, want, fragment)
		}
		return data
	}
	create := func(key, status string, category uuid.UUID, want int, fragment string) string {
		t.Helper()
		body := fmt.Sprintf(`{"direction":"receivable","amount_cents":1000,"due_date":"2026-12-30","origin":"manual","status":%q,"category_id":%q}`, status, category)
		return request(tenantCtx, restricted, "POST", path, body, key, want, fragment)
	}
	id := func(data string) string {
		t.Helper()
		var result struct{ ID string }
		if err := json.Unmarshal([]byte(data), &result); err != nil || result.ID == "" {
			t.Fatalf("title ID missing: %s", data)
		}
		return result.ID
	}
	title := id(create("title-create", "open", shared, 201, `"category_name":"global_272"`))
	create("title-create", "open", local, 409, "IDEMPOTENCY_CONFLICT")
	create("title-inactive", "open", inactive, 409, "CATEGORY_INACTIVE")
	create("title-create", "open", inactive, 409, "IDEMPOTENCY_CONFLICT")
	create("title-hidden", "open", foreign, 404, "FINANCE_REFERENCE_NOT_FOUND")
	cancelled := id(create("title-cancelled", "cancelled", shared, 201, shared.String()))
	patch := func(base context.Context, scope auth.FinanceCompanyScope, target, key, dest, reason string, version, want int, fragment string) string {
		t.Helper()
		body := fmt.Sprintf(`{"category_id":%s,"reason_code":%q,"expected_version":%d}`, dest, reason, version)
		return request(base, scope, "PATCH", path+"/"+target+"/category", body, key, want, fragment)
	}
	to := func(id uuid.UUID) string { return fmt.Sprintf("%q", id) }
	const reason = "correcao_cadastro"
	patch(tenantCtx, restricted, title, "", to(local), reason, 1, 400, "VALIDATION_ERROR")
	patch(tenantCtx, restricted, title, "bad-reason", to(local), "invalid_reason", 1, 400, "VALIDATION_ERROR")
	patch(tenantCtx, restricted, cancelled, "cancelled", to(local), reason, 1, 409, "TITLE_CANCELLED")
	patch(tenantCtx, global, title, "wrong-company", to(foreign), reason, 1, 403, "FINANCE_SCOPE_DENIED")
	patch(tenantCtx, restricted, title, "invisible-category", to(foreign), reason, 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(tenantCtx, restricted, title, "foreign-tenant-category", to(outside), reason, 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(tenantCtx, restricted, title, "missing-category", to(uuid.New()), reason, 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(tenantCtx, restricted, title, "inactive", to(inactive), reason, 1, 409, "CATEGORY_INACTIVE")
	patch(tenantCtx, noCompanies, title, "invisible-title", to(local), reason, 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(outsideCtx, global, title, "foreign-tenant-title", "null", reason, 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
	patch(tenantCtx, restricted, title, "local", to(local), reason, 1, 200, `"category_name":"local_272"`)
	patch(tenantCtx, restricted, title, "local", to(local), reason, 1, 200, `"version":2`)
	patch(tenantCtx, restricted, title, "local", to(shared), reason, 1, 409, "IDEMPOTENCY_CONFLICT")
	patch(tenantCtx, restricted, title, "stale", to(shared), reason, 1, 409, "VERSION_CONFLICT")
	patch(tenantCtx, restricted, title, "global", to(shared), reason, 2, 200, shared.String())
	request(tenantCtx, restricted, "GET", path+"/"+title, "", "", 200, `"category_name":"global_272"`)
	request(tenantCtx, restricted, "GET", path, "", "", 200, `"category_name":"global_272"`)
	patch(tenantCtx, restricted, title, "remove", "null", reason, 3, 200, `"category_id":null,"category_name":null`)
	var count, matching int
	if err := admin.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE detail->'before'->>'category_id'=$3
 AND detail->'after'->>'category_id'=$4 AND detail->>'reason_code'=$5
 AND detail->>'expected_version'='1' AND detail->>'version'='2' AND actor_user_id=$6)
 FROM audit.log WHERE tenant_id=$1 AND resource_id=$2 AND action='finance.title.category_reclassified'`,
		tenant.TenantID, title, shared.String(), local.String(), reason, tenant.OwnerUserID).Scan(&count, &matching); err != nil {
		t.Fatal(err)
	}
	if count != 3 || matching != 1 {
		t.Fatalf("audit: count=%d matching=%d", count, matching)
	}
}
