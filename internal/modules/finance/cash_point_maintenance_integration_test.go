package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

func TestCashPointMaintenancePostgres(t *testing.T) {
	f := setupCashA2(t)
	tenant, company, actor := f.tenant.TenantID, f.tenant.CompanyID, f.tenant.OwnerUserID
	principal := scopeHTTPPrincipal(tenant, company)
	principal.UserID = actor
	routes := finance.AuthenticatedRoutes(f.repo)
	handler := func(active uuid.UUID, scope platformauth.FinanceCompanyScope) http.Handler {
		principal := principal
		principal.CompanyID = active
		mux := http.NewServeMux()
		for _, route := range routes {
			scoped := platformauth.RequireFinanceScope(scopeHTTPResolver{scope: scope})(route.Handler)
			mux.Handle(route.Pattern, platformauth.Require(scopeHTTPGate{principal: principal, token: "token"}, route.Permission, nil)(scoped))
		}
		return mux
	}
	global := handler(company, platformauth.FinanceCompanyScope{Global: true})
	restricted := handler(company, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{company}})
	const points = "/v1/finance/cash-points"
	const sessions = "/v1/finance/cash-sessions"
	call := func(ctx context.Context, h http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	check := func(rec *httptest.ResponseRecorder, want int, fragment string) *httptest.ResponseRecorder {
		t.Helper()
		if rec.Code != want || !strings.Contains(rec.Body.String(), fragment) {
			t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body.String(), want, fragment)
		}
		return rec
	}
	pointPath := func(id uuid.UUID) string { return points + "/" + id.String() }
	openBody := func(id uuid.UUID) string { return fmt.Sprintf(`{"point_id":%q,"opening_amount_cents":10000}`, id) }
	patchBody := func(status string, version int) string {
		return fmt.Sprintf(`{"status":%q,"expected_version":%d}`, status, version)
	}
	patch := func(h http.Handler, id uuid.UUID, status string, version, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		return check(call(f.ctx, h, "PATCH", pointPath(id), "", patchBody(status, version)), want, code)
	}
	open := func(h http.Handler, id uuid.UUID, key string, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		return check(call(f.ctx, h, "POST", sessions, key, openBody(id)), want, code)
	}
	for _, id := range []uuid.UUID{uuid.New(), f.pointB, f.pointC, f.legacy} {
		patchResponse := patch(restricted, id, "inactive", 1, 404, "FINANCE_REFERENCE_NOT_FOUND")
		openResponse := open(restricted, id, uuid.NewString(), 404, "FINANCE_REFERENCE_NOT_FOUND")
		if patchResponse.Body.String() != openResponse.Body.String() {
			t.Fatal("404 divergente entre abertura e PATCH")
		}
	}
	patch(global, f.legacy, "inactive", 1, 409, "CASH_POINT_COMPANY_REQUIRED")
	open(global, f.legacy, "legacy", 409, "CASH_POINT_COMPANY_REQUIRED")
	detail := `"company_id":"` + f.companyB.String() + `"`
	for _, rec := range []*httptest.ResponseRecorder{
		patch(global, f.pointB, "inactive", 1, 409, "FINANCE_COMPANY_MISMATCH"),
		open(global, f.pointB, "cross-company", 409, "FINANCE_COMPANY_MISMATCH"),
	} {
		if !strings.Contains(rec.Body.String(), detail) {
			t.Fatalf("mismatch sem empresa do ponto: %s", rec.Body)
		}
	}
	idOf := func(rec *httptest.ResponseRecorder) uuid.UUID {
		t.Helper()
		var response struct{ ID uuid.UUID }
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || response.ID == uuid.Nil {
			t.Fatalf("ID ausente: %s (%v)", rec.Body, err)
		}
		return response.ID
	}
	create := func(code string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return check(call(f.ctx, global, "POST", points, "", fmt.Sprintf(`{"code":%q,"name":"Teste Caixa 275"}`, code)), want, "")
	}
	point := idOf(create("caixa275", 201))
	check(create("caixa275", 409), 409, "CASH_POINT_CODE_CONFLICT")
	patch(global, point, "active", 1, 200, `"version":1`)
	patch(global, point, "inactive", 9, 409, "VERSION_CONFLICT")
	assertAudit := func(want int) {
		t.Helper()
		var total, valid int
		if err := f.pool.QueryRow(f.ctx, `SELECT count(*),count(*) FILTER(WHERE actor_user_id=$2 AND company_id=$3
   AND detail->>'actor_user_id'=$2::text AND detail->>'company_id'=$3::text
   AND NOT (detail ? 'name' OR detail ? 'code')
   AND ((action='finance.cash_point.created' AND detail->>'status'='active')
    OR (action='finance.cash_point.status_changed' AND detail->>'from_status'<>detail->>'to_status')))
   FROM audit.log WHERE tenant_id=$1 AND resource_id=$4 AND resource_type='finance.cash_point'`, tenant, actor, company, point).Scan(&total, &valid); err != nil {
			t.Fatal(err)
		}
		if total != want || valid != want {
			t.Fatalf("auditoria: total=%d válido=%d esperado=%d", total, valid, want)
		}
	}
	assertAudit(1)
	if _, err := f.pool.Exec(f.ctx, `CREATE FUNCTION audit.fail_cash_point_275() RETURNS trigger LANGUAGE plpgsql AS
 $$BEGIN RAISE EXCEPTION 'falha audit fixture'; END$$;
 CREATE TRIGGER fail_cash_point_275 BEFORE INSERT ON audit.log FOR EACH ROW
 WHEN(NEW.tenant_id='`+tenant.String()+`'::uuid AND NEW.resource_type='finance.cash_point')
 EXECUTE FUNCTION audit.fail_cash_point_275()`); err != nil {
		t.Fatal(err)
	}
	clearFailure := func() {
		t.Helper()
		if _, err := f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS fail_cash_point_275 ON audit.log; DROP FUNCTION IF EXISTS audit.fail_cash_point_275()`); err != nil {
			t.Error(err)
		}
	}
	defer clearFailure()
	for _, rec := range []*httptest.ResponseRecorder{
		call(f.ctx, global, "POST", points, "", `{"code":"rollback275","name":"Rollback"}`),
		call(f.ctx, global, "PATCH", pointPath(point), "", patchBody("inactive", 1)),
	} {
		if rec.Code < 400 {
			t.Fatalf("falha de auditoria retornou sucesso: %s", rec.Body)
		}
	}
	var status string
	var version, rollbackRows int
	if err := f.pool.QueryRow(f.ctx, `SELECT status,version,(SELECT count(*) FROM finance.cash_point WHERE tenant_id=$1 AND code='rollback275')
   FROM finance.cash_point WHERE tenant_id=$1 AND id=$2`, tenant, point).Scan(&status, &version, &rollbackRows); err != nil {
		t.Fatal(err)
	}
	if status != "active" || version != 1 || rollbackRows != 0 {
		t.Fatalf("rollback: %s v%d linhas=%d", status, version, rollbackRows)
	}
	assertAudit(1)
	clearFailure()

	sessionID := idOf(open(global, point, "replay275", 201, ""))
	patch(global, point, "inactive", 1, 200, `"version":2`)
	if replay := idOf(open(global, point, "replay275", 201, "")); replay != sessionID {
		t.Fatalf("replay mudou ID: %s", replay)
	}
	visibleFromB := handler(f.companyB, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{company, f.companyB}})
	if replay := idOf(open(visibleFromB, point, "replay275", 201, "")); replay != sessionID {
		t.Fatalf("replay visível trocou ID: %s", replay)
	}
	onlyB := handler(f.companyB, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{f.companyB}})
	hiddenReplay := open(onlyB, point, "replay275", 404, "FINANCE_REFERENCE_NOT_FOUND")
	missing := open(onlyB, uuid.New(), "missing275", 404, "FINANCE_REFERENCE_NOT_FOUND")
	if hiddenReplay.Body.String() != missing.Body.String() {
		t.Fatalf("replay invisível não foi opaco: %s", hiddenReplay.Body)
	}
	var openingCount int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM finance.cash_session WHERE tenant_id=$1 AND point_id=$2`, tenant, point).Scan(&openingCount); err != nil || openingCount != 1 {
		t.Fatalf("replays alteraram sessões: %d (%v)", openingCount, err)
	}

	open(global, point, "inactive275", 409, "CASH_POINT_INACTIVE")
	target := sessions + "/" + sessionID.String()
	check(call(f.ctx, global, "GET", target, "", ""), 200, "")
	check(call(f.ctx, global, "POST", "/v1/finance/cash-movements", "move275", fmt.Sprintf(`{"session_id":%q,"kind":"in","amount_cents":100,"reason":"teste"}`, sessionID)), 201, "")
	check(call(f.ctx, global, "POST", target+"/close", "close275", `{"counted_amount_cents":10100}`), 200, "")
	patch(global, point, "active", 2, 200, `"version":3`)
	assertAudit(3)

	t.Run("abertura e inativação respeitam ordem de commit", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(f.ctx, 15*time.Second)
		defer cancel()
		start := func(method, path, key, body string) <-chan *httptest.ResponseRecorder {
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { result <- call(ctx, global, method, path, key, body) }()
			return result
		}
		waitLock := func(fragment string) {
			t.Helper()
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				var waiting bool
				if err := f.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
       WHERE usename='amparius_app' AND wait_event_type='Lock' AND query LIKE '%'||$1||'%')`, fragment).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				if waiting {
					return
				}
				select {
				case <-ctx.Done():
					t.Fatalf("espera em lock ausente: %s", fragment)
				case <-ticker.C:
				}
			}
		}
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(f.ctx)
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_point SET status='inactive',version=version+1 WHERE id=$1`, point); err != nil {
			t.Fatal(err)
		}
		blockedOpening := start("POST", sessions, "race-off-first", openBody(point))
		waitLock("FOR SHARE")
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		check(<-blockedOpening, 409, "CASH_POINT_INACTIVE")
		patch(global, point, "active", 4, 200, `"version":5`)

		hold, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer hold.Rollback(f.ctx)
		if _, err := hold.Exec(ctx, `LOCK TABLE finance.cash_session IN SHARE MODE`); err != nil {
			t.Fatal(err)
		}
		opening := start("POST", sessions, "race-open-first", openBody(point))
		waitLock("INSERT INTO finance.cash_session")
		inactivation := start("PATCH", pointPath(point), "", patchBody("inactive", 5))
		waitLock("FROM finance.cash_point WHERE tenant_id=$1 AND id=$2 FOR UPDATE")
		if err := hold.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		created := check(<-opening, 201, "")
		check(<-inactivation, 200, `"version":6`)
		if replay := idOf(open(global, point, "race-open-first", 201, "")); replay != idOf(created) {
			t.Fatal("replay concorrente mudou a sessão")
		}
	})
}
