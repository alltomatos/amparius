package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/party"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFinanceProductionHTTPPostgres(t *testing.T) {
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
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		}
		enable := []string{
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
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
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cost_center WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			// user_group/group_permission/access_group referenciam app_user e passaram
			// a existir em todo onboarding (migration 0051, RBAC-01B): saem antes.
			"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM party.party WHERE tenant_id = ANY($1::uuid[])",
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

	parties, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	repo, err := finance.NewRepository(database, finance.WithPartyNameResolver(parties), finance.WithPartyExistenceResolver(parties), finance.WithCostCenterCompanyAccess(identities), finance.WithAppUserNameResolver(identities))
	if err != nil {
		t.Fatal(err)
	}

	onboard := func(role string) auth.OIDCIdentity {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin76-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		tenants = append(tenants, result.TenantID)
		subject := "finance-" + uuid.NewString()
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		// identity.create_onboarding (migration 0042) já vincula o owner à
		// empresa sede em identity.user_company; nenhum INSERT manual é necessário.
		if role == "auditor" {
			if _, err := admin.Exec(ctx, `UPDATE identity.role SET code='auditor' WHERE tenant_id=$1 AND code='owner'`, result.TenantID); err != nil {
				t.Fatal(err)
			}
		}
		return auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	}

	ownerA := onboard("owner")
	ownerB := onboard("owner")
	auditor := onboard("auditor")
	tokens := map[string]auth.OIDCIdentity{"owner-a": ownerA, "owner-b": ownerB, "auditor": auditor}
	invalidScope := ownerA
	invalidScope.CompanyID = ownerB.CompanyID
	tokens["invalid-scope"] = invalidScope

	// Fixtures da #263: um centro de custo da empresa A (para divergir
	// cost_center_id no replay) e uma segunda empresa no MESMO tenant de
	// owner-a com vínculo do usuário (para divergir company_id, que vem do
	// principal e não do corpo). Sem o vínculo, o token cai em SCOPE_FORBIDDEN.
	var costCenterA, companyA2, ownerAUser uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		ownerA.TenantID, ownerA.CompanyID, "cc-263", "Centro 263", "active").Scan(&costCenterA); err != nil {
		t.Fatalf("criar centro de custo da empresa A: %v", err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		ownerA.TenantID, "cnpj-263-"+uuid.NewString(), "Empresa 263 (mesmo tenant)", "funeral", "active").Scan(&companyA2); err != nil {
		t.Fatalf("criar segunda empresa do tenant A: %v", err)
	}
	if err := admin.QueryRow(ctx, `SELECT id FROM identity.app_user WHERE tenant_id=$1 AND auth_subject=$2`,
		ownerA.TenantID, ownerA.Subject).Scan(&ownerAUser); err != nil {
		t.Fatalf("resolver usuário de owner-a: %v", err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.user_company (tenant_id,user_id,company_id) VALUES ($1,$2,$3)`,
		ownerA.TenantID, ownerAUser, companyA2); err != nil {
		t.Fatalf("vincular owner-a à segunda empresa: %v", err)
	}
	sameTenantOtherCompany := ownerA
	sameTenantOtherCompany.CompanyID = companyA2
	tokens["owner-a-company-2"] = sameTenantOtherCompany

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

	const titles, payments = "/v1/finance/titles", "/v1/finance/payments"
	request := func(t *testing.T, h http.Handler, method, path, token, body string, status int, code string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		// Criação de título exige Idempotency-Key (contrato v1, #263); cada
		// chamada comum usa uma chave nova. Replay/conflito têm teste próprio.
		if method == http.MethodPost && path == titles {
			req.Header.Set("Idempotency-Key", "title-"+uuid.NewString())
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || (code != "" && !strings.Contains(rec.Body.String(), `"code":"`+code+`"`)) {
			t.Fatalf("%s %s: status=%d body=%s, esperado %d %s", method, path, rec.Code, rec.Body, status, code)
		}
		return rec.Body.Bytes()
	}

	t.Run("contas bancárias: escopo, idempotência, limites e auditoria", func(t *testing.T) {
		const accounts = "/v1/finance/bank-accounts"
		routes := finance.AuthenticatedRoutes(repo)
		for i := range routes {
			if routes[i].Pattern == "POST "+accounts || routes[i].Pattern == "GET "+accounts {
				routes[i].Handler = auth.ResolveFinanceScopeForTarget(identities)(routes[i].Handler)
			}
		}
		bankHTTP := httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()
		payload := func(company uuid.UUID, name, kind, bank, branch, acct, balance string) string {
			return fmt.Sprintf(`{"company_id":%q,"name":%q,"kind":%q,"bank_code":%q,"branch":%q,"account_number":%q,"opening_balance_cents":%s,"opening_balance_at":"2090-01-02"}`,
				company, name, kind, bank, branch, acct, balance)
		}
		invoke := func(token, key, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("POST", accounts, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			bankHTTP.ServeHTTP(rec, req)
			return rec
		}
		post := func(token, key, body string, want int, code string) *httptest.ResponseRecorder {
			t.Helper()
			rec := invoke(token, key, body)
			if rec.Code != want || !strings.Contains(rec.Body.String(), code) {
				t.Fatalf("POST conta: %d %s, esperado %d %s", rec.Code, rec.Body.String(), want, code)
			}
			return rec
		}
		id := func(rec *httptest.ResponseRecorder) uuid.UUID {
			t.Helper()
			var item finance.BankAccount
			if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil || item.ID == uuid.Nil {
				t.Fatalf("conta inválida: %s (%v)", rec.Body, err)
			}
			return item.ID
		}
		counts := func(tenant uuid.UUID) [2]int {
			t.Helper()
			var counts [2]int
			if err := admin.QueryRow(ctx, `SELECT
    (SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1),
    (SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.bank_account.created')`, tenant).Scan(&counts[0], &counts[1]); err != nil {
				t.Fatal(err)
			}
			return counts
		}
		base := payload(ownerA.CompanyID, "Banco A", "checking", " 001 ", " 012 ", " 0099-0 ", "0")
		before := counts(ownerA.TenantID)
		post("owner-a", "", base, 400, "VALIDATION_ERROR")
		post("owner-a", "too-large", payload(ownerA.CompanyID, "Grande", "checking", "", "", "", "1000000000000000"), 400, "VALIDATION_ERROR")
		post("owner-a", "legacy-kind", payload(ownerA.CompanyID, "Caixa", "cash", "", "", "", "0"), 400, "VALIDATION_ERROR")
		mismatch := post("owner-a", "wrong-company", payload(companyA2, "B", "savings", "", "", "", "0"), 409, "FINANCE_COMPANY_MISMATCH")
		if !strings.Contains(mismatch.Body.String(), "empresa ativa") || !strings.Contains(mismatch.Body.String(), `"company_id":"`+companyA2.String()+`"`) {
			t.Fatalf("FINANCE_COMPANY_MISMATCH deveria orientar empresa ativa e trazer details.company_id: %s", mismatch.Body)
		}
		post("owner-a", "another-tenant", payload(ownerB.CompanyID, "Externo", "checking", "", "", "", "0"), 404, "FINANCE_REFERENCE_NOT_FOUND")
		if after := counts(ownerA.TenantID); after != before {
			t.Fatalf("negativas alteraram registros: %v → %v", before, after)
		}
		created := post("owner-a", "bank-a", base, 201, `"bank_code":"001"`)
		bankID := id(created)
		if got := id(post("owner-a", "bank-a", payload(ownerA.CompanyID, "Banco A", "checking", "001", "012", "0099-0", "0"), 200, `"opening_balance_at":"2090-01-02"`)); got != bankID {
			t.Fatalf("replay trocou ID: %s", got)
		}
		post("owner-a", "bank-a", payload(ownerA.CompanyID, "Outro", "checking", "001", "012", "0099-0", "0"), 409, "IDEMPOTENCY_CONFLICT")
		post("owner-a-company-2", "bank-a", payload(companyA2, "Banco B", "checking", "001", "012", "0099-0", "0"), 409, "IDEMPOTENCY_CONFLICT")
		post("owner-a", "another-key", base, 409, "BANK_ACCOUNT_DUPLICATE")
		post("owner-a", "left-zeros", payload(ownerA.CompanyID, "Zeros", "checking", "001", "012", "099-0", "999999999999999"), 201, `"opening_balance_cents":999999999999999`)
		post("owner-b", "bank-a", payload(ownerB.CompanyID, "Tenant B", "checking", "001", "012", "0099-0", "0"), 201, "")

		var detail []byte
		var actor, auditCompany uuid.UUID
		if err := admin.QueryRow(ctx, `SELECT detail,actor_user_id,company_id FROM audit.log WHERE tenant_id=$1 AND resource_id=$2 AND action='finance.bank_account.created'`,
			ownerA.TenantID, bankID).Scan(&detail, &actor, &auditCompany); err != nil {
			t.Fatal(err)
		}
		var event map[string]any
		if err := json.Unmarshal(detail, &event); err != nil {
			t.Fatal(err)
		}
		if len(event) != 8 || event["tenant_id"] != ownerA.TenantID.String() || event["bank_account_id"] != bankID.String() ||
			event["company_id"] != ownerA.CompanyID.String() || event["status"] != "active" || event["kind"] != "checking" ||
			event["opening_balance_cents"] != float64(0) || event["opening_balance_at"] != "2090-01-02" || event["bank_identifier_complete"] != true ||
			actor != ownerAUser || auditCompany != ownerA.CompanyID {
			t.Fatalf("auditoria inesperada: %s, %s, %s", detail, actor, auditCompany)
		}

		concurrent := func(tokens, keys, bodies [2]string) [2]*httptest.ResponseRecorder {
			start := make(chan struct{})
			done := make(chan int, 2)
			var responses [2]*httptest.ResponseRecorder
			for j := range keys {
				go func() { <-start; responses[j] = invoke(tokens[j], keys[j], bodies[j]); done <- j }()
			}
			close(start)
			<-done
			<-done
			return responses
		}
		assertPair := func(responses [2]*httptest.ResponseRecorder, want [2]int, code string) {
			t.Helper()
			x, y := responses[0].Code, responses[1].Code
			if !((x == want[0] && y == want[1]) || (x == want[1] && y == want[0])) {
				t.Fatalf("concorrência: %d %s / %d %s", x, responses[0].Body, y, responses[1].Body)
			}
			if code != "" {
				for _, rec := range responses {
					if rec.Code == 409 && !strings.Contains(rec.Body.String(), code) {
						t.Fatalf("conflito inesperado: %s", rec.Body)
					}
				}
			}
		}
		before = counts(ownerA.TenantID)
		same := payload(ownerA.CompanyID, "Replay", "checking", "", "", "", "0")
		responses := concurrent([2]string{"owner-a", "owner-a"}, [2]string{"same", "same"}, [2]string{same, same})
		assertPair(responses, [2]int{201, 200}, "")
		if id(responses[0]) != id(responses[1]) {
			t.Fatal("replay concorrente gerou IDs diferentes")
		}
		cross := concurrent([2]string{"owner-a", "owner-a-company-2"}, [2]string{"cross", "cross"},
			[2]string{same, payload(companyA2, "Filial", "savings", "", "", "", "0")})
		assertPair(cross, [2]int{201, 409}, "IDEMPOTENCY_CONFLICT")
		duplicate := payload(ownerA.CompanyID, "Tupla", "checking", "010", "012", "999", "0")
		assertPair(concurrent([2]string{"owner-a", "owner-a"}, [2]string{"dup1", "dup2"}, [2]string{duplicate, duplicate}), [2]int{201, 409}, "BANK_ACCOUNT_DUPLICATE")
		if after := counts(ownerA.TenantID); after != ([2]int{before[0] + 3, before[1] + 3}) {
			t.Fatalf("concorrência: contagens %v → %v", before, after)
		}
		beforeA, beforeB := counts(ownerA.TenantID), counts(ownerB.TenantID)
		assertPair(concurrent([2]string{"owner-a", "owner-b"}, [2]string{"tenant-concurrent", "tenant-concurrent"}, [2]string{
			payload(ownerA.CompanyID, "No tenant A", "checking", "", "", "", "0"),
			payload(ownerB.CompanyID, "No tenant B", "checking", "", "", "", "0")}), [2]int{201, 201}, "")
		if a, b := counts(ownerA.TenantID), counts(ownerB.TenantID); a != ([2]int{beforeA[0] + 1, beforeA[1] + 1}) || b != ([2]int{beforeB[0] + 1, beforeB[1] + 1}) {
			t.Fatalf("chave independente por tenant: A=%v, B=%v", a, b)
		}

		if _, err := admin.Exec(ctx, `INSERT INTO finance.bank_account(tenant_id,company_id,name,kind,status,bank_code,branch,account_number)
   VALUES($1,$2,'Legado','cash','inactive',' 002 ',' 010 ',' 009 ') `, ownerA.TenantID, ownerA.CompanyID); err != nil {
			t.Fatal(err)
		}
		post("owner-a", "legacy-normalized", payload(ownerA.CompanyID, "Legado duplicado", "checking", "002", "010", "009", "0"), 409, "BANK_ACCOUNT_DUPLICATE")
		listPath := accounts + "?company_id=" + ownerA.CompanyID.String()
		filtered := request(t, bankHTTP, "GET", listPath+"&status=inactive", "owner-a", "", 200, "")
		if !strings.Contains(string(filtered), `"kind":"cash"`) || !strings.Contains(string(filtered), `"opening_balance_at":null`) || strings.Contains(string(filtered), "idempotency_key") {
			t.Fatalf("lista de legado: %s", filtered)
		}
		page := request(t, bankHTTP, "GET", listPath+"&limit=1", "owner-a", "", 200, "")
		if !strings.Contains(string(page), `"next_offset":1`) || !strings.Contains(string(page), `"name":"Banco A"`) {
			t.Fatalf("paginação: %s", page)
		}
		request(t, bankHTTP, "GET", accounts+"?company_id="+ownerB.CompanyID.String(), "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, bankHTTP, "GET", accounts+"?company_id="+uuid.NewString(), "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		if _, err := admin.Exec(ctx, `INSERT INTO finance.bank_account(tenant_id,company_id,name,kind,status,opening_balance)
   VALUES($1,$2,'Acima do limite','cash','inactive',10000000000000.00)`, ownerA.TenantID, ownerA.CompanyID); err != nil {
			t.Fatal(err)
		}
		overflow := request(t, bankHTTP, "GET", listPath+"&limit=1&status=active", "owner-a", "", 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
		if strings.Contains(string(overflow), "items") || strings.Contains(string(overflow), "next_offset") {
			t.Fatalf("resposta parcial: %s", overflow)
		}

		// Uma falha no INSERT da trilha deve reverter a conta e liberar a chave para retry.
		if _, err := admin.Exec(ctx, `CREATE FUNCTION audit.force_bank_account_failure_test() RETURNS trigger LANGUAGE plpgsql AS
   $$ BEGIN RAISE EXCEPTION 'failed audit fixture' USING ERRCODE='23514'; END $$;
   CREATE TRIGGER force_bank_account_failure_test BEFORE INSERT ON audit.log FOR EACH ROW
   WHEN (NEW.action='finance.bank_account.created' AND NEW.tenant_id='`+ownerA.TenantID.String()+`'::uuid)
   EXECUTE FUNCTION audit.force_bank_account_failure_test()`); err != nil {
			t.Fatal(err)
		}
		removeFailure := func() {
			t.Helper()
			if _, err := admin.Exec(context.Background(), `DROP TRIGGER IF EXISTS force_bank_account_failure_test ON audit.log; DROP FUNCTION IF EXISTS audit.force_bank_account_failure_test()`); err != nil {
				t.Error(err)
			}
		}
		defer removeFailure()
		before = counts(ownerA.TenantID)
		rollbackBody := payload(ownerA.CompanyID, "Rollback", "checking", "", "", "", "0")
		rejected := invoke("owner-a", "bank-rollback", rollbackBody)
		if rejected.Code < 400 {
			t.Fatalf("falha de auditoria retornou sucesso: %s", rejected.Body)
		}
		if after := counts(ownerA.TenantID); after != before {
			t.Fatalf("rollback incompleto: %v → %v", before, after)
		}
		removeFailure()
		post("owner-a", "bank-rollback", rollbackBody, 201, "")

		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET finance_scope='restricted' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := admin.Exec(context.Background(), `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
				t.Error(err)
			}
		}()
		request(t, bankHTTP, "GET", listPath, "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		post("owner-a", "outside-scope", base, 404, "FINANCE_REFERENCE_NOT_FOUND")
	})

	t.Run("centros: escopo efetivo, paginação e fronteira de escrita", func(t *testing.T) {
		const centers = "/v1/finance/cost-centers"
		var centerB uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.cost_center(tenant_id,company_id,code,name,status)
     VALUES($1,$2,'cc-273-i','Centro B inativo','inactive') RETURNING id`, ownerA.TenantID, companyA2).Scan(&centerB); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cost_center(tenant_id,company_id,code,name,status) VALUES($1,$2,'cc-273-a','Centro B ativo','active')`, ownerA.TenantID, companyA2); err != nil {
			t.Fatal(err)
		}
		routes := finance.AuthenticatedRoutes(repo)
		for i := range routes {
			middleware := auth.RequireFinanceScope(identities)
			switch routes[i].Pattern {
			case "GET /v1/finance/cost-centers", "PATCH /v1/finance/titles/{id}/cost-center":
				middleware = auth.ResolveFinanceScopeForTarget(identities)
			}
			routes[i].Handler = middleware(routes[i].Handler)
		}
		scoped := httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()
		request(t, scoped, "GET", centers, "owner-a", "", 400, "VALIDATION_ERROR")
		request(t, scoped, "GET", centers+"?company_id=x", "owner-a", "", 400, "VALIDATION_ERROR")
		request(t, scoped, "GET", centers+"?company_id="+uuid.NewString(), "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, scoped, "GET", centers+"?company_id="+ownerB.CompanyID.String(), "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		empty := request(t, scoped, "GET", centers+"?company_id="+ownerB.CompanyID.String(), "owner-b", "", 200, "")
		if !strings.Contains(string(empty), `"items":[]`) {
			t.Fatalf("lista vazia: %s", empty)
		}
		first := request(t, scoped, "GET", centers+"?company_id="+companyA2.String()+"&limit=1", "owner-a", "", 200, "")
		if !strings.Contains(string(first), `"next_offset":1`) || !strings.Contains(string(first), "Centro B ativo") {
			t.Fatalf("primeira página: %s", first)
		}
		last := request(t, scoped, "GET", centers+"?company_id="+companyA2.String()+"&status=inactive", "owner-a", "", 200, "")
		if !strings.Contains(string(last), `"next_offset":null`) || !strings.Contains(string(last), "Centro B inativo") || strings.Contains(string(last), "Centro B ativo") {
			t.Fatalf("filtro: %s", last)
		}
		makeTitle := func(status string) string {
			t.Helper()
			raw := request(t, scoped, "POST", titles, "owner-a-company-2", `{"direction":"receivable","amount_cents":1000,"due_date":"2027-01-01","origin":"manual","status":"`+status+`","cost_center_id":"`+centerB.String()+`"}`, 201, "")
			var item struct {
				ID   string
				Name string `json:"cost_center_name"`
			}
			if err := json.Unmarshal(raw, &item); err != nil || item.Name != "Centro B inativo" {
				t.Fatalf("criação: %s (%v)", raw, err)
			}
			return item.ID
		}
		title := makeTitle("open")
		detail := request(t, scoped, "GET", titles+"/"+title, "owner-a", "", 200, "")
		if !strings.Contains(string(detail), `"cost_center_name":"Centro B inativo"`) || !strings.Contains(string(detail), `"cost_center_status":"inactive"`) {
			t.Fatalf("detalhe cross-company: %s", detail)
		}
		list := request(t, scoped, "GET", titles, "owner-a", "", 200, "")
		if !strings.Contains(string(list), `"cost_center_name":"Centro B inativo"`) {
			t.Fatalf("lista cross-company: %s", list)
		}
		patch := func(token, id, key, target string, want int, code string) string {
			t.Helper()
			body := `{"cost_center_id":` + target + `,"reason_code":"correcao_centro_custo","expected_version":1}`
			req := httptest.NewRequest("PATCH", titles+"/"+id+"/cost-center", strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			scoped.ServeHTTP(rec, req)
			if rec.Code != want || !strings.Contains(rec.Body.String(), code) {
				t.Fatalf("PATCH: %d %s, esperado %d %s", rec.Code, rec.Body.String(), want, code)
			}
			return rec.Body.String()
		}
		if body := patch("owner-a", title, "cc-mismatch", "null", 409, "FINANCE_COMPANY_MISMATCH"); !strings.Contains(body, `"company_id":"`+companyA2.String()+`"`) {
			t.Fatalf("empresa do título ausente: %s", body)
		}
		patch("owner-a-company-2", title, "cc-hidden", `"`+costCenterA.String()+`"`, 404, "FINANCE_REFERENCE_NOT_FOUND")
		patch("owner-a-company-2", title, "cc-unknown", `"`+uuid.NewString()+`"`, 404, "FINANCE_REFERENCE_NOT_FOUND")
		patch("owner-b", title, "cc-other-tenant", "null", 404, "FINANCE_REFERENCE_NOT_FOUND")
		var legacy uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.title(tenant_id,direction,amount,due_date,status,origin)
          VALUES($1,'receivable',10,date '2027-01-01','open','manual') RETURNING id`, ownerA.TenantID).Scan(&legacy); err != nil {
			t.Fatal(err)
		}
		if body := patch("owner-a", legacy.String(), "cc-legacy", "null", 409, "FINANCE_COMPANY_MISMATCH"); !strings.Contains(body, `"company_id":null`) {
			t.Fatalf("resposta do legado: %s", body)
		}
		if data := request(t, scoped, "GET", titles+"/"+legacy.String(), "owner-a", "", 200, ""); !strings.Contains(string(data), `"cost_center_name":null`) || !strings.Contains(string(data), `"cost_center_status":null`) {
			t.Fatalf("projeção do legado: %s", data)
		}

		readOnly, err := auth.NewRolePolicy(map[string][]auth.Permission{"owner": {auth.PermissionFinanceRead}})
		if err != nil {
			t.Fatal(err)
		}
		reader, err := auth.NewService(oidc, mfa, identities, identities, readOnly, logger)
		if err != nil {
			t.Fatal(err)
		}
		readerHTTP := httpserver.New(logger, httpserver.Options{Authenticator: reader, AuthenticatedRoutes: routes}).Handler()
		request(t, readerHTTP, "GET", centers+"?company_id="+companyA2.String(), "owner-a", "", 200, "")
		request(t, readerHTTP, "PATCH", titles+"/"+title+"/cost-center", "owner-a", "", 403, "PERMISSION_DENIED")

		historyTitle := makeTitle("open")
		historyPath := titles + "/" + historyTitle + "/cost-center-history"
		// Uma remoção real valida o formato já persistido pelas reclassificações.
		patch("owner-a-company-2", historyTitle, "cc-history-remove", "null", 200, `"cost_center_id":null`)
		actorName := "Proprietário de Desenvolvimento"
		hiddenCenter := costCenterA
		tiedTime := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
		historicalID := uuid.MustParse("00000000-0000-4000-8000-000000000011")
		newestID := uuid.MustParse("00000000-0000-4000-8000-000000000012")
		for _, entry := range []struct {
			id                      uuid.UUID
			action, outcome, detail string
		}{
			{historicalID, "finance.title.cost_center_reclassified", "success", fmt.Sprintf(`{"before_cost_center_id":%q,"after_cost_center_id":%q,"reason_code":"primeiro_empate"}`, hiddenCenter, centerB)},
			{newestID, "finance.title.cost_center_reclassified", "success", fmt.Sprintf(`{"after_cost_center_id":%q,"reason_code":"segundo_empate"}`, centerB)},
			{uuid.New(), "finance.title.cost_center_reclassified", "denied", `{"reason_code":"excluir_negado"}`},
			{uuid.New(), "finance.title.category_reclassified", "success", `{"reason_code":"excluir_outra_acao"}`},
		} {
			if _, err := admin.Exec(ctx, `INSERT INTO audit.log
           (id,tenant_id,company_id,actor_user_id,actor_kind,action,resource_type,resource_id,outcome,detail,occurred_at,retention_until)
           VALUES($1,$2,$3,$4,'user',$5,'finance.title',$6,$7,$8,$9,$10)`,
				entry.id, ownerA.TenantID, companyA2, ownerAUser, entry.action, historyTitle, entry.outcome, entry.detail, tiedTime, tiedTime.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		type historyPage struct {
			Items      []finance.CostCenterHistoryItem
			NextOffset *int `json:"next_offset"`
		}
		readHistory := func(handler http.Handler, path string) historyPage {
			t.Helper()
			raw := request(t, handler, "GET", path, "owner-a", "", 200, "")
			var page historyPage
			if err := json.Unmarshal(raw, &page); err != nil {
				t.Fatalf("histórico inválido: %s (%v)", raw, err)
			}
			return page
		}
		firstHistory := readHistory(readerHTTP, historyPath+"?limit=1")
		if len(firstHistory.Items) != 1 || firstHistory.NextOffset == nil || *firstHistory.NextOffset != 1 {
			t.Fatalf("primeira página de histórico: %+v", firstHistory)
		}
		top := firstHistory.Items[0]
		if top.ReasonCode != "segundo_empate" || !top.OccurredAt.Equal(tiedTime) || top.ActorUserID == nil || *top.ActorUserID != ownerAUser || top.ActorName != actorName ||
			top.BeforeCostCenterID != nil || top.BeforeCostCenterName != nil || top.AfterCostCenterID == nil || *top.AfterCostCenterID != centerB ||
			top.AfterCostCenterName == nil || *top.AfterCostCenterName != "Centro B inativo" || top.AfterCostCenterStatus == nil || *top.AfterCostCenterStatus != "inactive" {
			t.Fatalf("histórico mais recente: %+v", top)
		}
		rest := readHistory(readerHTTP, historyPath+"?offset=1&limit=2")
		if len(rest.Items) != 2 || rest.NextOffset != nil {
			t.Fatalf("página final do histórico: %+v", rest)
		}
		firstTie, removal := rest.Items[0], rest.Items[1]
		if firstTie.ReasonCode != "primeiro_empate" || !firstTie.OccurredAt.Equal(tiedTime) || firstTie.BeforeCostCenterID == nil ||
			*firstTie.BeforeCostCenterID != hiddenCenter || firstTie.BeforeCostCenterName != nil {
			t.Fatalf("desempate ou projeção de centro externo: %+v", firstTie)
		}
		if removal.ReasonCode != "correcao_centro_custo" || removal.OccurredAt.IsZero() || removal.BeforeCostCenterID == nil ||
			*removal.BeforeCostCenterID != centerB || removal.BeforeCostCenterName == nil || *removal.BeforeCostCenterName != "Centro B inativo" ||
			removal.AfterCostCenterID != nil || removal.AfterCostCenterName != nil || removal.AfterCostCenterStatus != nil {
			t.Fatalf("remoção: %+v", removal)
		}
		request(t, readerHTTP, "GET", historyPath+"?limit=101", "owner-a", "", 400, "VALIDATION_ERROR")
		request(t, readerHTTP, "GET", historyPath, "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, readerHTTP, "GET", titles+"/"+uuid.NewString()+"/cost-center-history", "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, readerHTTP, "GET", titles+"/"+legacy.String()+"/cost-center-history", "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		withoutNames, err := finance.NewRepository(database, finance.WithCostCenterCompanyAccess(identities), finance.WithAppUserNameResolver(failingAppUserNames{}))
		if err != nil {
			t.Fatal(err)
		}
		fallback := httpserver.New(logger, httpserver.Options{Authenticator: reader, AuthenticatedRoutes: scopedAuthenticatedRoutes(withoutNames)}).Handler()
		fallbackPage := readHistory(fallback, historyPath+"?limit=1")
		if len(fallbackPage.Items) != 1 || fallbackPage.Items[0].ActorName != "" {
			t.Fatalf("fallback do ator: %+v", fallbackPage)
		}

		// Restringe finance:read à empresa ativa nas concessões persistidas.
		rows, err := admin.Query(ctx, `UPDATE identity.group_permission SET company_id=$2
          WHERE tenant_id=$1 AND module_code='finance' AND action='read' AND company_id IS NULL RETURNING id`, ownerA.TenantID, ownerA.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		var adjusted []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			adjusted = append(adjusted, id)
		}
		rows.Close()
		if err = rows.Err(); err != nil || len(adjusted) == 0 {
			t.Fatalf("permissões da fixture: %v (%v)", adjusted, err)
		}
		t.Cleanup(func() {
			if _, err := admin.Exec(context.Background(), `UPDATE identity.group_permission SET company_id=NULL WHERE tenant_id=$1 AND id=ANY($2)`, ownerA.TenantID, adjusted); err != nil {
				t.Error(err)
			}
		})
		request(t, readerHTTP, "GET", centers+"?company_id="+companyA2.String(), "owner-a", "", 403, "FINANCE_SCOPE_DENIED")
		unavailableHistory := request(t, readerHTTP, "GET", historyPath, "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		if strings.Contains(string(unavailableHistory), ownerAUser.String()) || strings.Contains(string(unavailableHistory), "reason_code") || strings.Contains(string(unavailableHistory), centerB.String()) {
			t.Fatalf("histórico sem permissão expôs dados: %s", unavailableHistory)
		}

		hiddenLabel := request(t, readerHTTP, "GET", titles+"/"+title, "owner-a", "", 200, "")
		if !strings.Contains(string(hiddenLabel), `"cost_center_name":null`) || !strings.Contains(string(hiddenLabel), `"cost_center_status":null`) {
			t.Fatalf("finance:read sem concessão em B revelou rótulo: %s", hiddenLabel)
		}

		patch("owner-a-company-2", makeTitle("cancelled"), "cc-cancelled", "null", 409, "TITLE_CANCELLED")
		for range 2 {
			patch("owner-a-company-2", title, "cc-success", "null", 200, `"cost_center_id":null`)
		}
		var count int
		var auditCompany, actor uuid.UUID
		if err := admin.QueryRow(ctx, `SELECT count(*),(array_agg(company_id))[1],(array_agg(actor_user_id))[1] FROM audit.log
     WHERE tenant_id=$1 AND resource_id=$2 AND action='finance.title.cost_center_reclassified'`, ownerA.TenantID, title).Scan(&count, &auditCompany, &actor); err != nil || count != 1 || auditCompany != companyA2 || actor != ownerAUser {
			t.Fatalf("auditoria: count=%d empresa=%s ator=%s erro=%v", count, auditCompany, actor, err)
		}
		// A configuração direta desta fixture permite provar escopo vazio sem mudar o RBAC.
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET finance_scope='restricted' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := admin.Exec(context.Background(), `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
				t.Error(err)
			}
		}()
		request(t, scoped, "GET", centers+"?company_id="+companyA2.String(), "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, scoped, "GET", titles, "owner-a", "", 403, "FINANCE_SCOPE_DENIED")
		patch("owner-a", title, "cc-scope-hidden", "null", 404, "FINANCE_REFERENCE_NOT_FOUND")
		if _, err := admin.Exec(ctx, `INSERT INTO identity.user_finance_company(tenant_id,user_id,company_id) VALUES($1,$2,$3)`, ownerA.TenantID, ownerAUser, ownerA.CompanyID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := admin.Exec(context.Background(), `DELETE FROM identity.user_finance_company WHERE tenant_id=$1 AND user_id=$2`, ownerA.TenantID, ownerAUser); err != nil {
				t.Error(err)
			}
		})
		request(t, readerHTTP, "GET", historyPath, "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")

		request(t, httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: finance.AuthenticatedRoutes(repo)}).Handler(),
			"GET", centers+"?company_id="+companyA2.String(), "owner-a", "", 503, "FINANCE_SCOPE_UNAVAILABLE")
	})

	t.Run("rotas exigem autenticação, escopo e finance:read/write", func(t *testing.T) {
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
		request(t, handler, http.MethodGet, titles, "", "", 401, "AUTHENTICATION_REQUIRED")
		request(t, handler, http.MethodGet, titles, "invalid-scope", "", 403, "SCOPE_FORBIDDEN")
		request(t, denied, http.MethodGet, titles, "owner-a", "", 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPost, payments, "owner-a", `{}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodGet, "/v1/finance/categories", "owner-a", "", 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPost, "/v1/finance/categories", "owner-a", `{}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPatch, "/v1/finance/categories/"+uuid.NewString(), "owner-a", `{}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPatch, titles+"/"+uuid.NewString()+"/category", "owner-a", `{}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodGet, titles+"/"+uuid.NewString()+"/cost-center-history", "owner-a", "", 403, "PERMISSION_DENIED")

	})

	t.Run("lista de categorias com middleware, escopo A+B e paginação", func(t *testing.T) {
		var companyA3 uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company(tenant_id,document,name,kind,status)
    VALUES($1,$2,'Empresa C','funeral','active') RETURNING id`, ownerA.TenantID, "cnpj-cat-"+uuid.NewString()).Scan(&companyA3); err != nil {
			t.Fatal(err)
		}
		for index, company := range []uuid.UUID{ownerA.CompanyID, companyA2, companyA3} {
			label := []string{"Escopo A", "Escopo B", "Escopo C"}[index]
			if _, err := admin.Exec(ctx, `INSERT INTO finance.category(tenant_id,company_id,name,code,direction_hint)
      VALUES($1,$2,$3,$3,'both')`, ownerA.TenantID, company, label); err != nil {
				t.Fatal(err)
			}
		}
		routes := finance.AuthenticatedRoutes(repo)
		t.Cleanup(func() {
			if _, err := admin.Exec(context.Background(), `DELETE FROM identity.user_finance_company WHERE tenant_id=$1 AND user_id=$2`, ownerA.TenantID, ownerAUser); err != nil {
				t.Error(err)
			}
			if _, err := admin.Exec(context.Background(), `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
				t.Error(err)
			}
		})
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET finance_scope='restricted' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO identity.user_finance_company(tenant_id,user_id,company_id) VALUES($1,$2,$3),($1,$2,$4)`,
			ownerA.TenantID, ownerAUser, ownerA.CompanyID, companyA2); err != nil {
			t.Fatal(err)
		}
		for index := range routes {
			routes[index].Handler = auth.RequireFinanceScope(identities)(routes[index].Handler)
		}

		scoped := httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()
		const categories = "/v1/finance/categories"
		first := request(t, scoped, http.MethodGet, categories+"?limit=1", "owner-a", "", 200, "")
		if !strings.Contains(string(first), `"name":"Escopo A"`) || !strings.Contains(string(first), `"next_offset":1`) {
			t.Fatalf("primeira página: %s", first)
		}
		next := request(t, scoped, http.MethodGet, categories+"?limit=100&offset=1", "owner-a", "", 200, "")
		if !strings.Contains(string(next), `"name":"Escopo B"`) || !strings.Contains(string(next), `"name":"Aluguel"`) || strings.Contains(string(next), `"name":"Escopo C"`) || !strings.Contains(string(next), `"next_offset":null`) {
			t.Fatalf("segunda página: %s", next)
		}
	})

	t.Run("cria título, lista e consulta persistido", func(t *testing.T) {
		body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 201, "")
		var created struct{ ID string }
		if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
			t.Fatalf("título criado inválido: %s", body)
		}
		got := request(t, handler, http.MethodGet, titles+"/"+created.ID, "owner-a", "", 200, "")
		if !strings.Contains(string(got), created.ID) || !strings.Contains(string(got), "10000") {
			t.Fatalf("consulta não retornou o título persistido: %s", got)
		}
		list := request(t, handler, http.MethodGet, titles, "owner-a", "", 200, "")
		if !strings.Contains(string(list), created.ID) {
			t.Fatalf("listagem não contém o título: %s", list)
		}
	})

	t.Run("pagamento é idempotente e isola por tenant", func(t *testing.T) {
		titleBody := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 201, "")
		var title struct{ ID string }
		_ = json.Unmarshal(titleBody, &title)

		// A criação manual já gera a parcela à vista (ADR 0058): a parcela
		// não é mais criada aqui, só resolvida.
		balances, err := repo.ListInstallmentBalances(testFinanceScope(db.WithTenant(ctx, ownerA.TenantID)), uuid.MustParse(title.ID), 10)
		if err != nil || len(balances) != 1 {
			t.Fatalf("parcela à vista do título: balances=%+v err=%v", balances, err)
		}
		installment := balances[0].Installment

		pay := func(h http.Handler, token, key, body string) []byte {
			req := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("pagamento: status=%d body=%s", rec.Code, rec.Body)
			}
			return rec.Body.Bytes()
		}
		body := `{"installment_id":"` + installment.ID.String() + `","amount_cents":10000,"method":"pix","reference":"replay"}`
		first := pay(handler, "owner-a", "k1", body)
		var p1 struct{ ID string }
		_ = json.Unmarshal(first, &p1)
		second := pay(handler, "owner-a", "k1", body)
		var p2 struct{ ID string }
		_ = json.Unmarshal(second, &p2)
		if p1.ID == "" || p1.ID != p2.ID {
			t.Fatalf("replay devolveu IDs diferentes: %s vs %s", p1.ID, p2.ID)
		}
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='k1'`, ownerA.TenantID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("esperado exatamente um lançamento, obtido %d", count)
		}

		// Sobrepagamento com chave diferente continua rejeitado: a parcela de
		// 100,00 já foi quitada, então um segundo pagamento de 50,00 excede.
		overpay := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(`{"installment_id":"`+installment.ID.String()+`","amount_cents":5000,"method":"pix"}`)).WithContext(ctx)
		overpay.Header.Set("Authorization", "Bearer owner-a")
		overpay.Header.Set("Idempotency-Key", "k-over")
		recOver := httptest.NewRecorder()
		handler.ServeHTTP(recOver, overpay)
		if recOver.Code != http.StatusConflict || !strings.Contains(recOver.Body.String(), "FINANCE_CONFLICT") {
			t.Fatalf("sobrepagamento deveria ser 409, status=%d body=%s", recOver.Code, recOver.Body)
		}

		request(t, handler, http.MethodGet, titles+"/"+title.ID, "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, handler, http.MethodGet, titles, "auditor", "", 200, "")
	})

	t.Run("parcelas expõem pago e saldo do título", func(t *testing.T) {
		titleBody := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[`+
			`{"number":1,"amount_cents":6000,"due_date":"2026-12-01"},`+
			`{"number":2,"amount_cents":4000,"due_date":"2027-01-01"}]}`, 201, "")
		var title struct{ ID string }
		_ = json.Unmarshal(titleBody, &title)
		titleID := uuid.MustParse(title.ID)
		tenantCtx := testFinanceScope(db.WithTenant(ctx, ownerA.TenantID))
		balances, err := repo.ListInstallmentBalances(tenantCtx, titleID, 10)
		if err != nil || len(balances) != 2 {
			t.Fatalf("parcelas do título: balances=%+v err=%v", balances, err)
		}
		first := balances[0].Installment

		pay := func(key string, amount int64) {
			body := `{"installment_id":"` + first.ID.String() + `","amount_cents":` + strconv.FormatInt(amount, 10) + `,"method":"pix"}`
			req := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer owner-a")
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("pagamento parcial: status=%d body=%s", rec.Code, rec.Body)
			}
		}
		pay("bal-1", 2500)

		detail := request(t, handler, http.MethodGet, titles+"/"+title.ID, "owner-a", "", 200, "")
		var titleDetail struct {
			PaidCents    int64 `json:"paid_cents"`
			BalanceCents int64 `json:"balance_cents"`
		}
		if err := json.Unmarshal(detail, &titleDetail); err != nil {
			t.Fatal(err)
		}
		if titleDetail.PaidCents != 2500 || titleDetail.BalanceCents != 7500 {
			t.Fatalf("saldo do título: %+v", titleDetail)
		}

		list := request(t, handler, http.MethodGet, titles+"/"+title.ID+"/installments", "owner-a", "", 200, "")
		var installments struct {
			Items []struct {
				Number       int   `json:"number"`
				PaidCents    int64 `json:"paid_cents"`
				BalanceCents int64 `json:"balance_cents"`
			} `json:"items"`
		}
		if err := json.Unmarshal(list, &installments); err != nil {
			t.Fatal(err)
		}
		if len(installments.Items) != 2 {
			t.Fatalf("parcelas: %s", list)
		}
		if got := installments.Items[0]; got.Number != 1 || got.PaidCents != 2500 || got.BalanceCents != 3500 {
			t.Fatalf("primeira parcela: %+v", got)
		}
		if got := installments.Items[1]; got.Number != 2 || got.PaidCents != 0 || got.BalanceCents != 4000 {
			t.Fatalf("segunda parcela: %+v", got)
		}

		request(t, handler, http.MethodGet, titles+"/"+title.ID+"/installments", "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, handler, http.MethodGet, titles+"/"+uuid.NewString()+"/installments", "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
	})

	t.Run("criação manual de título gera parcela (ADR 0058)", func(t *testing.T) {
		installmentsOf := func(t *testing.T, titleID string) []struct {
			Number      int    `json:"number"`
			AmountCents int64  `json:"amount_cents"`
			DueDate     string `json:"due_date"`
		} {
			t.Helper()
			body := request(t, handler, http.MethodGet, titles+"/"+titleID+"/installments", "owner-a", "", 200, "")
			var result struct {
				Items []struct {
					Number      int    `json:"number"`
					AmountCents int64  `json:"amount_cents"`
					DueDate     string `json:"due_date"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &result); err != nil {
				t.Fatal(err)
			}
			return result.Items
		}

		t.Run("sem installments cria uma parcela à vista com valor e vencimento do título", func(t *testing.T) {
			body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":12345,"due_date":"2026-12-10","status":"open","origin":"sale"}`, 201, "")
			var created struct{ ID string }
			if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", body)
			}
			items := installmentsOf(t, created.ID)
			if len(items) != 1 {
				t.Fatalf("esperada 1 parcela à vista, obtidas %d: %+v", len(items), items)
			}
			if items[0].Number != 1 || items[0].AmountCents != 12345 || items[0].DueDate != "2026-12-10" {
				t.Fatalf("parcela à vista não replica o título: %+v", items[0])
			}
		})

		t.Run("com installments cria as parcelas informadas na mesma transação", func(t *testing.T) {
			payload := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[` +
				`{"number":1,"amount_cents":4000,"due_date":"2026-12-01"},` +
				`{"number":2,"amount_cents":6000,"due_date":"2027-01-01"}]}`
			body := request(t, handler, http.MethodPost, titles, "owner-a", payload, 201, "")
			var created struct{ ID string }
			if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", body)
			}
			items := installmentsOf(t, created.ID)
			if len(items) != 2 {
				t.Fatalf("esperadas 2 parcelas, obtidas %d: %+v", len(items), items)
			}
			if items[0].Number != 1 || items[0].AmountCents != 4000 || items[0].DueDate != "2026-12-01" {
				t.Fatalf("primeira parcela: %+v", items[0])
			}
			if items[1].Number != 2 || items[1].AmountCents != 6000 || items[1].DueDate != "2027-01-01" {
				t.Fatalf("segunda parcela: %+v", items[1])
			}
		})

		t.Run("soma divergente das installments é rejeitada sem criar título nem parcela", func(t *testing.T) {
			var titlesBefore int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, ownerA.TenantID).Scan(&titlesBefore); err != nil {
				t.Fatal(err)
			}
			var installmentsBefore int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, ownerA.TenantID).Scan(&installmentsBefore); err != nil {
				t.Fatal(err)
			}

			payload := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[` +
				`{"number":1,"amount_cents":4000,"due_date":"2026-12-01"},` +
				`{"number":2,"amount_cents":5999,"due_date":"2027-01-01"}]}`
			request(t, handler, http.MethodPost, titles, "owner-a", payload, 400, "VALIDATION_ERROR")

			var titlesAfter, installmentsAfter int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, ownerA.TenantID).Scan(&titlesAfter); err != nil {
				t.Fatal(err)
			}
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, ownerA.TenantID).Scan(&installmentsAfter); err != nil {
				t.Fatal(err)
			}
			if titlesAfter != titlesBefore || installmentsAfter != installmentsBefore {
				t.Fatalf("soma divergente não deveria criar nada: títulos %d->%d, parcelas %d->%d", titlesBefore, titlesAfter, installmentsBefore, installmentsAfter)
			}
		})

		t.Run("isolamento por tenant: parcela de owner-a não aparece para owner-b", func(t *testing.T) {
			body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":500,"due_date":"2026-12-05","status":"open","origin":"sale"}`, 201, "")
			var created struct{ ID string }
			_ = json.Unmarshal(body, &created)
			request(t, handler, http.MethodGet, titles+"/"+created.ID+"/installments", "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		})
	})

	t.Run("criação de título idempotente por Idempotency-Key (#263)", func(t *testing.T) {
		type installmentView struct {
			ID          string `json:"id"`
			Number      int    `json:"number"`
			AmountCents int64  `json:"amount_cents"`
			DueDate     string `json:"due_date"`
		}
		installmentsOf := func(t *testing.T, titleID string) []installmentView {
			t.Helper()
			body := request(t, handler, http.MethodGet, titles+"/"+titleID+"/installments", "owner-a", "", 200, "")
			var result struct {
				Items []installmentView `json:"items"`
			}
			if err := json.Unmarshal(body, &result); err != nil {
				t.Fatal(err)
			}
			return result.Items
		}
		postTitle := func(h http.Handler, token, key, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, titles, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			if key != "" {
				req.Header.Set("Idempotency-Key", key)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		countTitles := func(t *testing.T, key string) int {
			t.Helper()
			var count int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, key).Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		countInstallments := func(t *testing.T, titleID string) int {
			t.Helper()
			var count int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1 AND title_id=$2`, ownerA.TenantID, titleID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		decodeTitle := func(t *testing.T, rec *httptest.ResponseRecorder) struct {
			ID             string `json:"id"`
			IdempotencyKey string `json:"idempotency_key"`
		} {
			t.Helper()
			if rec.Code != http.StatusCreated {
				t.Fatalf("criação: status=%d body=%s", rec.Code, rec.Body)
			}
			var created struct {
				ID             string `json:"id"`
				IdempotencyKey string `json:"idempotency_key"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", rec.Body)
			}
			return created
		}

		payload := `{"direction":"payable","amount_cents":10000,"due_date":"2026-12-20","status":"open","origin":"purchase","description":"energia","installments":[` +
			`{"number":1,"amount_cents":7000,"due_date":"2026-12-20"},` +
			`{"number":2,"amount_cents":3000,"due_date":"2027-01-20"}]}`

		t.Run("rota publicada com finance:write", func(t *testing.T) {
			found := false
			for _, route := range finance.AuthenticatedRoutes(repo) {
				if route.Pattern == "POST /v1/finance/titles" {
					found = true
					if route.Permission != auth.PermissionFinanceWrite {
						t.Fatalf("POST /v1/finance/titles exige %q, veio %q", auth.PermissionFinanceWrite, route.Permission)
					}
				}
			}
			if !found {
				t.Fatal("POST /v1/finance/titles não está registrada nas rotas autenticadas")
			}
		})

		t.Run("perda simulada da resposta e reenvio devolvem o mesmo título e as mesmas parcelas", func(t *testing.T) {
			key := "title-idem-" + uuid.NewString()
			first := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if first.IdempotencyKey != key {
				t.Fatalf("resposta deveria ecoar a chave %q, veio %q", key, first.IdempotencyKey)
			}
			firstInstallments := installmentsOf(t, first.ID)
			if len(firstInstallments) != 2 {
				t.Fatalf("esperadas 2 parcelas na primeira criação, vieram %+v", firstInstallments)
			}

			// Simula a resposta perdida: o cliente reenvia o mesmo corpo com a
			// mesma chave. Nada é regravado e o estado persistido é devolvido.
			second := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if second.ID != first.ID || second.IdempotencyKey != key {
				t.Fatalf("replay devolveu título diferente: %+v vs %+v", first, second)
			}
			secondInstallments := installmentsOf(t, second.ID)
			if len(secondInstallments) != len(firstInstallments) {
				t.Fatalf("replay mudou o conjunto de parcelas: %+v vs %+v", firstInstallments, secondInstallments)
			}
			for i := range firstInstallments {
				if firstInstallments[i] != secondInstallments[i] {
					t.Fatalf("parcela %d mudou no replay: %+v vs %+v", i, firstInstallments[i], secondInstallments[i])
				}
			}
			if got := countTitles(t, key); got != 1 {
				t.Fatalf("esperado um único título para a chave, obtidos %d", got)
			}
			if got := countInstallments(t, first.ID); got != 2 {
				t.Fatalf("esperadas 2 parcelas persistidas, obtidas %d", got)
			}

			var storedCompany string
			if err := admin.QueryRow(ctx, `SELECT company_id::text FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, key).Scan(&storedCompany); err != nil {
				t.Fatal(err)
			}
			if storedCompany != ownerA.CompanyID.String() {
				t.Fatalf("company_id gravado = %s, esperado %s", storedCompany, ownerA.CompanyID)
			}
		})

		t.Run("mesma chave com conteúdo divergente é 409 sem nova escrita", func(t *testing.T) {
			key := "title-conflict-" + uuid.NewString()
			created := decodeTitle(t, postTitle(handler, "owner-a", key, payload))

			otherBody := strings.Replace(payload, `"description":"energia"`, `"description":"agua"`, 1)
			rec := postTitle(handler, "owner-a", key, otherBody)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "IDEMPOTENCY_CONFLICT") {
				t.Fatalf("conteúdo divergente deveria ser 409 IDEMPOTENCY_CONFLICT: %d %s", rec.Code, rec.Body)
			}

			otherSplit := strings.Replace(payload, `"amount_cents":7000`, `"amount_cents":6000`, 1)
			otherSplit = strings.Replace(otherSplit, `"amount_cents":3000`, `"amount_cents":4000`, 1)
			rec = postTitle(handler, "owner-a", key, otherSplit)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "IDEMPOTENCY_CONFLICT") {
				t.Fatalf("parcelas divergentes deveriam ser 409 IDEMPOTENCY_CONFLICT: %d %s", rec.Code, rec.Body)
			}

			if got := countTitles(t, key); got != 1 {
				t.Fatalf("conflito não pode criar outro título, total %d", got)
			}
			if got := countInstallments(t, created.ID); got != 2 {
				t.Fatalf("conflito não pode criar outra parcela, total %d", got)
			}
			// A chave segue com o conteúdo original.
			replay := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if replay.ID != created.ID {
				t.Fatalf("replay após conflito devolveu outro título: %s vs %s", replay.ID, created.ID)
			}
		})

		t.Run("cada campo divergente do título e da parcela responde 409 sem nova escrita", func(t *testing.T) {
			key := "title-field-conflict-" + uuid.NewString()
			created := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			// party_id não tem FK em finance.title; cost_center_id tem, e o
			// trigger assert_cost_center_company exige centro da empresa do
			// título — por isso o caso usa o centro real da empresa A.
			// amount_cents não entra aqui: o handler exige soma das parcelas
			// igual ao título, então divergir só o valor é impossível pela
			// rota; esse campo é provado no teste de repositório abaixo.
			// #264: party_id agora é validado no tenant; a divergência usa uma
			// contraparte real do tenant A para chegar à comparação de
			// idempotência em vez de 404.
			otherParty := uuid.New()
			if _, err := admin.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'company','Fornecedor conflito','active')`, otherParty, ownerA.TenantID); err != nil {
				t.Fatal(err)
			}
			cases := []struct{ name, token, body string }{
				{"direction", "owner-a", strings.Replace(payload, `"direction":"payable"`, `"direction":"receivable"`, 1)},
				{"party_id", "owner-a", strings.Replace(payload, `"direction":"payable",`, `"direction":"payable","party_id":"`+otherParty.String()+`",`, 1)},
				{"cost_center_id", "owner-a", strings.Replace(payload, `"direction":"payable",`, `"direction":"payable","cost_center_id":"`+costCenterA.String()+`",`, 1)},
				{"due_date", "owner-a", strings.Replace(payload, `"due_date":"2026-12-20"`, `"due_date":"2026-12-21"`, 1)},
				{"status", "owner-a", strings.Replace(payload, `"status":"open"`, `"status":"cancelled"`, 1)},
				{"origin", "owner-a", strings.Replace(payload, `"origin":"purchase"`, `"origin":"manual"`, 1)},
				{"description", "owner-a", strings.Replace(payload, `"description":"energia"`, `"description":"agua"`, 1)},
				{"company_id (outro CNPJ do mesmo tenant)", "owner-a-company-2", payload},
				{"parcela número", "owner-a", strings.Replace(payload, `"number":2`, `"number":3`, 1)},
				{"parcela valor", "owner-a", strings.Replace(strings.Replace(payload, `"amount_cents":7000`, `"amount_cents":6000`, 1), `"amount_cents":3000`, `"amount_cents":4000`, 1)},
				{"parcela vencimento", "owner-a", strings.Replace(payload, `"due_date":"2027-01-20"`, `"due_date":"2027-01-21"`, 1)},
			}
			for _, tc := range cases {
				if tc.body == payload && tc.name != "company_id (outro CNPJ do mesmo tenant)" {
					t.Fatalf("caso %q não alterou o corpo", tc.name)
				}
				rec := postTitle(handler, tc.token, key, tc.body)
				if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "IDEMPOTENCY_CONFLICT") {
					t.Fatalf("%s divergente deveria ser 409 IDEMPOTENCY_CONFLICT: %d %s", tc.name, rec.Code, rec.Body)
				}
				if got := countTitles(t, key); got != 1 {
					t.Fatalf("%s: conflito não pode criar outro título, total %d", tc.name, got)
				}
				if got := countInstallments(t, created.ID); got != 2 {
					t.Fatalf("%s: conflito não pode criar outra parcela, total %d", tc.name, got)
				}
			}
			// A chave continua com o conteúdo original mesmo após 12 recusas.
			replay := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if replay.ID != created.ID {
				t.Fatalf("replay após as divergências devolveu outro título: %s vs %s", replay.ID, created.ID)
			}
		})

		t.Run("amount divergente é 409 com parcelas idênticas (comparação do repositório)", func(t *testing.T) {
			// Pela rota isto não é alcançável: o handler exige que a soma das
			// parcelas bata com amount_cents. No repositório a comparação é
			// campo a campo, então mudar só o valor do título precisa dar
			// conflito mesmo com o conjunto de parcelas igual.
			due := func(year int, month time.Month, day int) time.Time {
				return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
			}
			base := finance.Title{
				Direction: "payable", AmountCents: 10000, DueDate: due(2026, 12, 20),
				Status: "open", Origin: "purchase", Description: "energia",
				CompanyID: ownerA.CompanyID,
				Installments: []finance.Installment{
					{Number: 1, AmountCents: 7000, DueDate: due(2026, 12, 20), Status: "open"},
					{Number: 2, AmountCents: 3000, DueDate: due(2027, 1, 20), Status: "open"},
				},
			}
			repoCtx := testFinanceScope(db.WithTenant(ctx, ownerA.TenantID))
			key := "title-amount-" + uuid.NewString()
			created, err := repo.CreateTitleIdempotent(repoCtx, key, base)
			if err != nil {
				t.Fatalf("criar título: %v", err)
			}
			divergent := base
			divergent.AmountCents = 10001
			if _, err := repo.CreateTitleIdempotent(repoCtx, key, divergent); !errors.Is(err, finance.ErrIdempotencyConflict) {
				t.Fatalf("amount divergente deveria ser ErrIdempotencyConflict, veio %v", err)
			}
			replay, err := repo.CreateTitleIdempotent(repoCtx, key, base)
			if err != nil || replay.ID != created.ID || replay.AmountCents != 10000 {
				t.Fatalf("replay após conflito de valor: id=%s amount=%d err=%v", replay.ID, replay.AmountCents, err)
			}
		})

		t.Run("Idempotency-Key ausente ou acima de 200 caracteres é 400", func(t *testing.T) {
			if rec := postTitle(handler, "owner-a", "", payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") {
				t.Fatalf("sem chave: %d %s", rec.Code, rec.Body)
			}
			// A mensagem exata distingue a recusa do handler da recusa do
			// repositório ("dados financeiros inválidos"): sem ela, afrouxar
			// o limite do handler para 300 passaria despercebido.
			over := postTitle(handler, "owner-a", strings.Repeat("k", 201), payload)
			if over.Code != http.StatusBadRequest || !strings.Contains(over.Body.String(), "VALIDATION_ERROR") ||
				!strings.Contains(over.Body.String(), `"message":"Idempotency-Key inválida"`) {
				t.Fatalf("chave acima de 200 deveria ser recusada pelo handler com a mensagem própria: %d %s", over.Code, over.Body)
			}
			if got := countTitles(t, strings.Repeat("k", 201)); got != 0 {
				t.Fatalf("chave acima de 200 não pode gravar título, total %d", got)
			}
			// 200 caracteres é o limite aceito pelo contrato.
			key := strings.Repeat("k", 200)
			decodeTitle(t, postTitle(handler, "owner-a", key, payload))
		})

		t.Run("escopo por CNPJ: empresa fora do escopo não cria e empresa permitida cria", func(t *testing.T) {
			handlerWithScope := func(scope auth.FinanceCompanyScope) http.Handler {
				routes := finance.AuthenticatedRoutes(repo)
				for i := range routes {
					next := routes[i].Handler
					routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						next.ServeHTTP(w, r.WithContext(auth.WithFinanceScope(r.Context(), scope)))
					})
				}
				return httpserver.New(logger, httpserver.Options{
					Authenticator:       gate,
					AuthenticatedRoutes: routes,
				}).Handler()
			}

			deniedKey := "title-scope-denied-" + uuid.NewString()
			denied := handlerWithScope(auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})
			rec := postTitle(denied, "owner-a", deniedKey, payload)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "FINANCE_SCOPE_DENIED") {
				t.Fatalf("empresa fora do escopo deveria ser 403 FINANCE_SCOPE_DENIED: %d %s", rec.Code, rec.Body)
			}
			if got := countTitles(t, deniedKey); got != 0 {
				t.Fatalf("escopo negado não pode gravar título, total %d", got)
			}

			allowedKey := "title-scope-allowed-" + uuid.NewString()
			allowed := handlerWithScope(auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{ownerA.CompanyID}})
			created := decodeTitle(t, postTitle(allowed, "owner-a", allowedKey, payload))
			if got := countTitles(t, allowedKey); got != 1 {
				t.Fatalf("escopo permitido deveria gravar um título, total %d", got)
			}
			var storedCompany string
			if err := admin.QueryRow(ctx, `SELECT company_id::text FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, allowedKey).Scan(&storedCompany); err != nil {
				t.Fatal(err)
			}
			if storedCompany != ownerA.CompanyID.String() {
				t.Fatalf("company_id gravado = %s, esperado %s", storedCompany, ownerA.CompanyID)
			}
			if created.ID == "" {
				t.Fatal("título criado no escopo permitido sem id")
			}
		})

		t.Run("repetições concorrentes persistem um único título e um conjunto de parcelas", func(t *testing.T) {
			key := "title-race-" + uuid.NewString()
			const workers = 8
			var wg sync.WaitGroup
			results := make([]*httptest.ResponseRecorder, workers)
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					results[index] = postTitle(handler, "owner-a", key, payload)
				}(i)
			}
			wg.Wait()

			ids := map[string]struct{}{}
			for i, rec := range results {
				if rec.Code != http.StatusCreated {
					t.Fatalf("requisição concorrente %d: status=%d body=%s", i, rec.Code, rec.Body)
				}
				var created struct{ ID string }
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
					t.Fatalf("requisição concorrente %d devolveu título inválido: %s", i, rec.Body)
				}
				ids[created.ID] = struct{}{}
			}
			if len(ids) != 1 {
				t.Fatalf("concorrência devolveu %d títulos distintos: %v", len(ids), ids)
			}
			if got := countTitles(t, key); got != 1 {
				t.Fatalf("concorrência deveria persistir um título, total %d", got)
			}
			for id := range ids {
				if got := countInstallments(t, id); got != 2 {
					t.Fatalf("concorrência deveria persistir 2 parcelas, total %d", got)
				}
			}
		})
	})

	t.Run("lista e detalhe devolvem o company_id do título (P2 da #263)", func(t *testing.T) {
		body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":4200,"due_date":"2026-12-15","status":"open","origin":"sale"}`, 201, "")
		var created struct {
			ID        string  `json:"id"`
			CompanyID *string `json:"company_id"`
		}
		if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
			t.Fatalf("título criado inválido: %s", body)
		}
		if created.CompanyID == nil || *created.CompanyID != ownerA.CompanyID.String() {
			t.Fatalf("201 deveria devolver company_id %s, veio %v", ownerA.CompanyID, created.CompanyID)
		}

		detail := request(t, handler, http.MethodGet, titles+"/"+created.ID, "owner-a", "", 200, "")
		var detailBody struct {
			ID        string  `json:"id"`
			CompanyID *string `json:"company_id"`
		}
		if err := json.Unmarshal(detail, &detailBody); err != nil {
			t.Fatalf("detalhe inválido: %s", detail)
		}
		if detailBody.CompanyID == nil || *detailBody.CompanyID != ownerA.CompanyID.String() {
			t.Fatalf("detalhe deveria devolver o mesmo company_id do 201 (%s): %s", ownerA.CompanyID, detail)
		}

		listOf := func(t *testing.T) struct {
			Items []struct {
				ID        string  `json:"id"`
				CompanyID *string `json:"company_id"`
			} `json:"items"`
		} {
			t.Helper()
			raw := request(t, handler, http.MethodGet, titles, "owner-a", "", 200, "")
			var list struct {
				Items []struct {
					ID        string  `json:"id"`
					CompanyID *string `json:"company_id"`
				} `json:"items"`
			}
			if err := json.Unmarshal(raw, &list); err != nil {
				t.Fatalf("listagem inválida: %s", raw)
			}
			return list
		}
		found := false
		for _, item := range listOf(t).Items {
			if item.ID != created.ID {
				continue
			}
			found = true
			if item.CompanyID == nil || *item.CompanyID != ownerA.CompanyID.String() {
				t.Fatalf("item da listagem deveria devolver company_id %s, veio %v", ownerA.CompanyID, item.CompanyID)
			}
		}
		if !found {
			t.Fatalf("listagem não contém o título %s", created.ID)
		}

		// Título legado (company_id NULL, migration 0057) continua `null` nas
		// duas leituras — o preenchimento novo não inventa empresa.
		var legacyID uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.title (tenant_id,direction,amount,due_date,status,origin,description)
			VALUES ($1,'receivable',100,'2020-01-01','open','manual','legado sem cnpj') RETURNING id`,
			ownerA.TenantID).Scan(&legacyID); err != nil {
			t.Fatalf("criar título legado: %v", err)
		}
		legacyDetail := request(t, handler, http.MethodGet, titles+"/"+legacyID.String(), "owner-a", "", 200, "")
		var legacy struct {
			CompanyID *string `json:"company_id"`
		}
		if err := json.Unmarshal(legacyDetail, &legacy); err != nil {
			t.Fatalf("detalhe legado inválido: %s", legacyDetail)
		}
		if legacy.CompanyID != nil {
			t.Fatalf("título legado deveria manter company_id null no detalhe: %s", legacyDetail)
		}
		legacyFound := false
		for _, item := range listOf(t).Items {
			if item.ID == legacyID.String() {
				legacyFound = true
				if item.CompanyID != nil {
					t.Fatalf("título legado deveria manter company_id null na listagem: %v", item.CompanyID)
				}
			}
		}
		if !legacyFound {
			t.Fatalf("listagem não contém o título legado %s", legacyID)
		}
	})

	t.Run("referência ausente e entrada inválida têm resultado explícito", func(t *testing.T) {
		missing := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(`{"installment_id":"`+uuid.NewString()+`","amount_cents":10000,"method":"pix"}`)).WithContext(ctx)
		missing.Header.Set("Authorization", "Bearer owner-a")
		missing.Header.Set("Idempotency-Key", "k-missing")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, missing)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
			t.Fatalf("referência ausente: status=%d body=%s", rec.Code, rec.Body)
		}
		request(t, handler, http.MethodPost, titles, "owner-a", `{"amount_cents":10000}`, 400, "VALIDATION_ERROR")
	})
}
