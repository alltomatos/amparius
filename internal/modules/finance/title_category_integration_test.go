package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/alltomatos/amparius/internal/platform/observability"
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
	metrics := observability.NewMetrics()
	repo, err := finance.NewRepository(database, finance.WithCashSessionObservability(nil, metrics))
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
	tenantCtx := auth.WithPrincipal(db.WithCompany(db.WithTenant(ctx, tenant.TenantID), tenant.CompanyID), auth.Principal{TenantID: tenant.TenantID, UserID: tenant.OwnerUserID, Subject: tenant.OwnerUserID.String(), MFAAuthenticated: true, CompanyID: tenant.CompanyID})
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
	var center uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.cost_center(tenant_id,company_id,code,name,status)
      VALUES($1,$2,'cat-test','Centro teste','active') RETURNING id`, tenant.TenantID, tenant.CompanyID).Scan(&center); err != nil {
		t.Fatal(err)
	}
	legacy := id(request(tenantCtx, restricted, "POST", path,
		`{"direction":"receivable","amount_cents":1000,"due_date":"2026-12-30","origin":"manual","status":"open"}`, "title-legacy", 201, `"category_status":null`))
	paid := id(create("title-paid", "paid", shared, 201, `"category_status":"active"`))
	costPatch := func(target, key string, version, want int, fragment string) string {
		t.Helper()
		body := fmt.Sprintf(`{"cost_center_id":%q,"reason_code":"correcao_centro_custo","expected_version":%d}`, center, version)
		return request(tenantCtx, restricted, "PATCH", path+"/"+target+"/cost-center", body, key, want, fragment)
	}
	assertCategory := func(data string, wantID, wantName, wantStatus any) {
		t.Helper()
		var item map[string]any
		if err := json.Unmarshal([]byte(data), &item); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"category_id": wantID, "category_name": wantName, "category_status": wantStatus}
		for field, value := range want {
			got, ok := item[field]
			if !ok || got != value {
				t.Fatalf("%s: obtido %v, esperado %v em %s", field, got, value, data)
			}
		}
	}
	for _, key := range []string{"legacy-center", "legacy-center"} {
		assertCategory(costPatch(legacy, key, 1, 200, ""), nil, nil, nil)
	}
	assertCategory(request(tenantCtx, restricted, "GET", path+"/"+legacy, "", "", 200, ""), nil, nil, nil)
	financialState := func() string {
		t.Helper()
		var state string
		if err := admin.QueryRow(ctx, `SELECT jsonb_build_array(
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.account x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.ledger_entry x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.settlement x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.payment x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.cash_session x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.cash_movement x WHERE tenant_id=$1),
        (SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM finance.installment x WHERE tenant_id=$1),
        (SELECT jsonb_agg(jsonb_build_array(id,amount,status) ORDER BY id) FROM finance.title WHERE tenant_id=$1)
      )::text`, tenant.TenantID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	var legacyNoCompany uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.title(tenant_id,direction,amount,due_date,status,origin)
      VALUES($1,'receivable',10,date '2026-12-30','open','manual') RETURNING id`, tenant.TenantID).Scan(&legacyNoCompany); err != nil {
		t.Fatal(err)
	}
	assertCategory(request(tenantCtx, global, "GET", path+"/"+legacyNoCompany.String(), "", "", 200, ""), nil, nil, nil)

	beforeFinance := financialState()
	request(tenantCtx, global, "POST", "/v1/finance/categories", `{"name":"Sem efeito financeiro","direction_hint":"both"}`, "no-finance", 201, "")
	patch(tenantCtx, restricted, paid, "paid-reclass", to(local), reason, 1, 200, local.String())
	patch(tenantCtx, global, legacyNoCompany.String(), "legacy-global", to(shared), reason, 1, 200, shared.String())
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
	for _, key := range []string{"classified-center", "classified-center"} {
		assertCategory(costPatch(title, key, 3, 200, ""), shared.String(), "global_272", "active")
	}
	assertCategory(request(tenantCtx, restricted, "GET", path+"/"+title, "", "", 200, ""), shared.String(), "global_272", "active")
	costPatch(title, "stale-center", 2, 409, "VERSION_CONFLICT")
	patch(tenantCtx, restricted, title, "stale-after-center", to(local), reason, 3, 409, "VERSION_CONFLICT")
	request(tenantCtx, global, "PATCH", "/v1/finance/categories/"+shared.String(),
		`{"name":"Categoria atualizada","status":"inactive","expected_version":1}`, "", 200, "inactive")
	assertCategory(request(tenantCtx, restricted, "GET", path+"/"+title, "", "", 200, ""), shared.String(), "Categoria atualizada", "inactive")
	request(tenantCtx, restricted, "GET", path, "", "", 200, `"category_status":"inactive"`)
	installments := request(tenantCtx, restricted, "GET", "/v1/finance/installments", "", "", 200, "")
	var page struct{ Items []map[string]any }
	if err := json.Unmarshal([]byte(installments), &page); err != nil {
		t.Fatal(err)
	}
	observed := map[string]bool{}
	for _, item := range page.Items {
		titleID, _ := item["title_id"].(string)
		switch titleID {
		case title:
			if item["category_id"] != shared.String() || item["category_name"] != "Categoria atualizada" {
				t.Fatalf("parcela classificada: %v", item)
			}
		case legacy:
			id, hasID := item["category_id"]
			name, hasName := item["category_name"]
			if !hasID || !hasName || id != nil || name != nil {
				t.Fatalf("parcela legada: %v", item)
			}
		default:
			continue
		}
		observed[titleID] = true
	}
	if len(observed) != 2 {
		t.Fatalf("parcelas esperadas ausentes: %s", installments)
	}
	patch(tenantCtx, restricted, legacy, "disabled-new", to(shared), reason, 2, 409, "CATEGORY_INACTIVE")
	patch(tenantCtx, restricted, legacy, "legacy-reclass", to(local), reason, 2, 200, local.String())
	patch(tenantCtx, restricted, title, "remove", "null", reason, 4, 200, `"category_id":null,"category_name":null,"category_status":null`)
	if after := financialState(); after != beforeFinance {
		t.Fatal("mutações de categoria alteraram estado financeiro")
	}
	var metricText strings.Builder
	if err := metrics.WritePrometheus(&metricText); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`amparius_finance_category_mutations_total{action="renamed"} 1`, `amparius_finance_category_mutations_total{action="deactivated"} 1`, "amparius_finance_title_category_reclassifications_total 6"} {
		if !strings.Contains(metricText.String(), expected) {
			t.Fatalf("métrica %q ausente: %s", expected, metricText.String())
		}
	}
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
	t.Run("ordens concorrentes de desativação", func(t *testing.T) {
		raceCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		type answer struct {
			status int
			body   string
		}
		startRequest := func(method, target, body, key string) <-chan answer {
			result := make(chan answer, 1)
			go func() {
				requestCtx := auth.WithFinanceScope(auth.WithPrincipal(db.WithTenant(raceCtx, tenant.TenantID), auth.Principal{
					TenantID: tenant.TenantID, CompanyID: tenant.CompanyID, UserID: tenant.OwnerUserID, Subject: tenant.OwnerUserID.String(), MFAAuthenticated: true,
				}), global)
				r := httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(requestCtx)
				r.Header.Set("Idempotency-Key", key)
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, r)
				result <- answer{rec.Code, rec.Body.String()}
			}()
			return result
		}
		await := func(result <-chan answer, want int, code string) {
			t.Helper()
			select {
			case got := <-result:
				if got.status != want || !strings.Contains(got.body, code) {
					t.Fatalf("resposta concorrente: %+v, esperada %d %s", got, want, code)
				}
			case <-raceCtx.Done():
				t.Fatal(raceCtx.Err())
			}
		}
		lockWait := func(queryFragment string) {
			t.Helper()
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				var waiting bool
				err := admin.QueryRow(raceCtx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
            WHERE usename='amparius_app' AND wait_event_type='Lock' AND query LIKE '%'||$1||'%')`, queryFragment).Scan(&waiting)
				if err != nil {
					t.Fatal(err)
				}
				if waiting {
					return
				}
				select {
				case <-raceCtx.Done():
					t.Fatalf("sem espera em lock para %q", queryFragment)
				case <-ticker.C:
				}
			}
		}
		for _, operation := range []struct {
			method, target, sql string
			status              int
		}{
			{"POST", path, "INSERT INTO finance.title", 201},
			{"PATCH", path + "/" + legacy + "/category", "UPDATE finance.title SET category_id", 200},
		} {
			for _, disableFirst := range []bool{false, true} {
				key := uuid.NewString()
				category := seed(tenant.TenantID, nil, "race_"+key, "active")
				categoryPath := "/v1/finance/categories/" + category.String()
				var body string
				if operation.method == "POST" {
					body = fmt.Sprintf(`{"direction":"receivable","amount_cents":1000,"due_date":"2026-12-30","origin":"manual","status":"open","category_id":%q}`, category)
				} else {
					version := 3
					if disableFirst {
						version = 4
					}
					body = fmt.Sprintf(`{"category_id":%q,"reason_code":"correcao_cadastro","expected_version":%d}`, category, version)
				}
				tx, err := admin.Begin(raceCtx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				if disableFirst {
					if _, err = tx.Exec(raceCtx, `UPDATE finance.category SET status='inactive' WHERE id=$1`, category); err != nil {
						t.Fatal(err)
					}
					pending := startRequest(operation.method, operation.target, body, key)
					lockWait("FOR SHARE")
					if err = tx.Commit(raceCtx); err != nil {
						t.Fatal(err)
					}
					await(pending, 409, "CATEGORY_INACTIVE")
					continue
				}
				// SHARE permite as leituras, mas segura a escrita depois do FOR SHARE da categoria.
				if _, err = tx.Exec(raceCtx, `LOCK TABLE finance.title IN SHARE MODE`); err != nil {
					t.Fatal(err)
				}
				pending := startRequest(operation.method, operation.target, body, key)
				lockWait(operation.sql)
				disabled := startRequest("PATCH", categoryPath, `{"status":"inactive","expected_version":1}`, "")
				lockWait("FOR UPDATE")
				if err = tx.Commit(raceCtx); err != nil {
					t.Fatal(err)
				}
				await(pending, operation.status, category.String())
				await(disabled, 200, "inactive")
			}
		}
	})

	if _, err := admin.Exec(ctx, `INSERT INTO finance.title(tenant_id,company_id,direction,amount,due_date,status,origin,category_id)
 SELECT $1,$2,'receivable',10,date '2027-01-01'+(n%365),'open','manual',CASE WHEN n%2=0 THEN $3::uuid END
 FROM generate_series(1,10000) n`, tenant.TenantID, tenant.CompanyID, local); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `ANALYZE finance.title`); err != nil {
		t.Fatal(err)
	}
	request(tenantCtx, restricted, "GET", path+"?limit=100", "", "", 200, `"category_name":"local_272"`)
	start := time.Now()
	for range 10 {
		request(tenantCtx, restricted, "GET", path+"?limit=100", "", "", 200, `"category_name":"local_272"`)
	}
	t.Logf("GET titles com 10.000 títulos adicionais, 50%% classificados, página de 100: média de 10 chamadas = %s", time.Since(start)/10)

}
