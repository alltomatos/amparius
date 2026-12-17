package finance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/alltomatos/amparius/internal/modules/party"
	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceBankAccountsPostgres cobre a fatia Go A da #274 contra Postgres
// real como amparius_app sem BYPASSRLS: validação, idempotência, duplicidade,
// auditoria atômica, escopo/permissões, paginação, limite monetário e
// observabilidade.
func TestFinanceBankAccountsPostgres(t *testing.T) {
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

	var role string
	var super, bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &super, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || super || bypass {
		t.Fatalf("teste precisa usar amparius_app sem SUPERUSER/BYPASSRLS; role=%s super=%v bypass=%v", role, super, bypass)
	}

	var tenants []uuid.UUID
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		enable := []string{
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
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
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cost_center WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_finance_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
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
	metrics := observability.NewMetrics()
	var bankLogs bytes.Buffer
	bankLogger := slog.New(slog.NewJSONHandler(&bankLogs, nil))
	repo, err := finance.NewRepository(database,
		finance.WithPartyNameResolver(parties),
		finance.WithPartyExistenceResolver(parties),
		finance.WithCostCenterCompanyAccess(identities),
		finance.WithAppUserNameResolver(identities),
		finance.WithCashSessionObservability(bankLogger, metrics),
	)
	if err != nil {
		t.Fatal(err)
	}

	onboard := func() auth.OIDCIdentity {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin274-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		tenants = append(tenants, result.TenantID)
		subject := "finance-274-" + uuid.NewString()
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		return auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	}
	ownerA := onboard()
	ownerB := onboard()
	auditor := onboard()
	if _, err := admin.Exec(ctx, `UPDATE identity.role SET code='auditor' WHERE tenant_id=$1 AND code='owner'`, auditor.TenantID); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]auth.OIDCIdentity{"owner-a": ownerA, "owner-b": ownerB, "auditor": auditor}
	var companyA2, ownerAUser uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT id FROM identity.app_user WHERE tenant_id=$1 AND auth_subject=$2`,
		ownerA.TenantID, ownerA.Subject).Scan(&ownerAUser); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`,
		ownerA.TenantID, "cnpj-274-"+uuid.NewString(), "Empresa 274 (mesmo tenant)").Scan(&companyA2); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.user_company (tenant_id,user_id,company_id) VALUES ($1,$2,$3)`,
		ownerA.TenantID, ownerAUser, companyA2); err != nil {
		t.Fatal(err)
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
	gate, err := auth.NewService(oidc, mfa, identities, identities, policy, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	const accounts = "/v1/finance/bank-accounts"
	routes := finance.AuthenticatedRoutes(repo)
	for i := range routes {
		if routes[i].Pattern == "GET "+accounts || routes[i].Pattern == "POST "+accounts {
			routes[i].Handler = auth.ResolveFinanceScopeForTarget(identities)(routes[i].Handler)
		}
	}
	bankHTTP := httpserver.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()

	invoke := func(method, path, token, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		bankHTTP.ServeHTTP(rec, req)
		return rec
	}
	expect := func(t *testing.T, rec *httptest.ResponseRecorder, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		if rec.Code != want || (code != "" && !strings.Contains(rec.Body.String(), `"code":"`+code+`"`)) {
			t.Fatalf("status=%d body=%s, esperado %d %s", rec.Code, rec.Body.String(), want, code)
		}
		return rec
	}
	post := func(token, key, body string, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		return expect(t, invoke(http.MethodPost, accounts, token, key, body), want, code)
	}
	get := func(token, path string, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		return expect(t, invoke(http.MethodGet, path, token, "", ""), want, code)
	}
	baseMap := func(company uuid.UUID) map[string]any {
		return map[string]any{
			"company_id": company.String(), "name": "Conta Base", "kind": "checking",
			"bank_code": "", "branch": "", "account_number": "",
			"opening_balance_cents": int64(0), "opening_balance_at": "2090-01-02",
		}
	}
	mustJSON := func(value any) string {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	variant := func(company uuid.UUID, edit func(map[string]any)) string {
		t.Helper()
		payload := baseMap(company)
		edit(payload)
		return mustJSON(payload)
	}
	decodeAccount := func(rec *httptest.ResponseRecorder) finance.BankAccount {
		t.Helper()
		var item finance.BankAccount
		if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil || item.ID == uuid.Nil {
			t.Fatalf("conta inválida: %s (%v)", rec.Body, err)
		}
		return item
	}
	counts := func(tenant uuid.UUID) [2]int {
		t.Helper()
		var result [2]int
		if err := admin.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1),
			(SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.bank_account.created')`, tenant).Scan(&result[0], &result[1]); err != nil {
			t.Fatal(err)
		}
		return result
	}
	companyCount := func(tenant, company uuid.UUID) int {
		t.Helper()
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1 AND company_id=$2`, tenant, company).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}

	// Empresa visível sem contas: 200 com items [] e next_offset null.
	empty := get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String(), 200, "")
	if !strings.Contains(empty.Body.String(), `"items":[]`) || !strings.Contains(empty.Body.String(), `"next_offset":null`) {
		t.Fatalf("lista vazia inesperada: %s", empty.Body)
	}
	emptyB := get("owner-b", accounts+"?company_id="+ownerB.CompanyID.String(), 200, "")
	if !strings.Contains(emptyB.Body.String(), `"items":[]`) || !strings.Contains(emptyB.Body.String(), `"next_offset":null`) {
		t.Fatalf("lista vazia do tenant B inesperada: %s", emptyB.Body)
	}

	// AC-02/06: cabeçalho obrigatório antes do corpo, limites de chave e
	// validação estrita do corpo, sem nenhuma gravação/auditoria.
	baselineA, baselineB := counts(ownerA.TenantID), counts(ownerB.TenantID)
	expect(t, invoke(http.MethodPost, accounts, "owner-a", "", mustJSON(baseMap(ownerA.CompanyID))), 400, "VALIDATION_ERROR")
	expect(t, invoke(http.MethodPost, accounts, "owner-a", "   ", mustJSON(baseMap(ownerA.CompanyID))), 400, "VALIDATION_ERROR")
	expect(t, invoke(http.MethodPost, accounts, "owner-a", strings.Repeat("k", 201), mustJSON(baseMap(ownerA.CompanyID))), 400, "VALIDATION_ERROR")
	expect(t, invoke(http.MethodPost, accounts, "owner-a", "", "{nao-json"), 400, "VALIDATION_ERROR")
	invalidBodies := map[string]func(map[string]any){
		"campo desconhecido":   func(m map[string]any) { m["extra"] = 1 },
		"company ausente":      func(m map[string]any) { delete(m, "company_id") },
		"company nula":         func(m map[string]any) { m["company_id"] = nil },
		"company inválida":     func(m map[string]any) { m["company_id"] = "x" },
		"company zero":         func(m map[string]any) { m["company_id"] = uuid.Nil.String() },
		"name ausente":         func(m map[string]any) { delete(m, "name") },
		"name nulo":            func(m map[string]any) { m["name"] = nil },
		"name vazio":           func(m map[string]any) { m["name"] = "" },
		"name espaços":         func(m map[string]any) { m["name"] = "   " },
		"name longo":           func(m map[string]any) { m["name"] = strings.Repeat("á", 121) },
		"name NUL":             func(m map[string]any) { m["name"] = "a\x00b" },
		"kind cash":            func(m map[string]any) { m["kind"] = "cash" },
		"kind outro":           func(m map[string]any) { m["kind"] = "other" },
		"kind ausente":         func(m map[string]any) { delete(m, "kind") },
		"bank_code longo":      func(m map[string]any) { m["bank_code"] = strings.Repeat("1", 11) },
		"bank_code NUL":        func(m map[string]any) { m["bank_code"] = "1\x002" },
		"branch longo":         func(m map[string]any) { m["branch"] = strings.Repeat("1", 21) },
		"branch NUL":           func(m map[string]any) { m["branch"] = "1\x002" },
		"account_number longo": func(m map[string]any) { m["account_number"] = strings.Repeat("1", 31) },
		"account_number NUL":   func(m map[string]any) { m["account_number"] = "1\x002" },
		"saldo ausente":        func(m map[string]any) { delete(m, "opening_balance_cents") },
		"saldo nulo":           func(m map[string]any) { m["opening_balance_cents"] = nil },
		"saldo negativo":       func(m map[string]any) { m["opening_balance_cents"] = int64(-1) },
		"saldo fracionário":    func(m map[string]any) { m["opening_balance_cents"] = 1.5 },
		"saldo texto":          func(m map[string]any) { m["opening_balance_cents"] = "100" },
		"saldo MAX+1":          func(m map[string]any) { m["opening_balance_cents"] = int64(finance.MaxFinanceAmountCents + 1) },
		"data ausente":         func(m map[string]any) { delete(m, "opening_balance_at") },
		"data nula":            func(m map[string]any) { m["opening_balance_at"] = nil },
		"data vazia":           func(m map[string]any) { m["opening_balance_at"] = "" },
		"data formato":         func(m map[string]any) { m["opening_balance_at"] = "16/12/2026" },
		"data inexistente":     func(m map[string]any) { m["opening_balance_at"] = "2026-02-30" },
		"data ano zero":        func(m map[string]any) { m["opening_balance_at"] = "0000-01-01" },
	}
	for name, mutate := range invalidBodies {
		if rec := invoke(http.MethodPost, accounts, "owner-a", "invalid-"+uuid.NewString(), variant(ownerA.CompanyID, mutate)); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_ERROR"`) {
			t.Fatalf("caso %s: status=%d body=%s", name, rec.Code, rec.Body)
		}
	}
	// AC-03/05: escopo/tenant/empresa divergente não grava nem audita.
	wrong := post("owner-a", "wrong-company", variant(companyA2, func(m map[string]any) { m["name"] = "Empresa errada" }), 409, "FINANCE_COMPANY_MISMATCH")
	var mismatchEnvelope struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal(wrong.Body.Bytes(), &mismatchEnvelope); err != nil || mismatchEnvelope.Details["company_id"] != companyA2.String() {
		t.Fatalf("detalhe do FINANCE_COMPANY_MISMATCH inválido: %s (%v)", wrong.Body, err)
	}
	post("owner-a", "another-tenant", variant(ownerB.CompanyID, func(m map[string]any) { m["name"] = "Outro tenant" }), 404, "FINANCE_REFERENCE_NOT_FOUND")
	post("owner-a", "unknown-company", variant(uuid.New(), func(m map[string]any) { m["name"] = "Inexistente" }), 404, "FINANCE_REFERENCE_NOT_FOUND")
	if afterA, afterB := counts(ownerA.TenantID), counts(ownerB.TenantID); afterA != baselineA || afterB != baselineB || companyCount(ownerA.TenantID, companyA2) != 0 {
		t.Fatalf("negativas gravaram/auditaram: A=%v→%v B=%v→%v A2=%d", baselineA, afterA, baselineB, afterB, companyCount(ownerA.TenantID, companyA2))
	}

	// AC-01/08: criação completa com normalização, auditoria explícita aceita
	// por ValidateDetail, sem PII, e replay idempotente.
	createBody := variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "  Banco A  "
		m["bank_code"] = " 001 "
		m["branch"] = " 012 "
		m["account_number"] = " 0099-0 "
		m["opening_balance_cents"] = int64(250000)
		m["opening_balance_at"] = "2090-01-02"
	})
	createdRec := post("owner-a", "bank-a", createBody, 201, "")
	if !strings.Contains(createdRec.Body.String(), `"idempotency_key":"bank-a"`) {
		t.Fatalf("resposta sem idempotency_key: %s", createdRec.Body)
	}
	bankA := decodeAccount(createdRec)
	if bankA.CompanyID != ownerA.CompanyID || bankA.Name != "Banco A" || bankA.Kind != "checking" || bankA.BankCode == nil || *bankA.BankCode != "001" ||
		bankA.Branch == nil || *bankA.Branch != "012" || bankA.AccountNumber == nil || *bankA.AccountNumber != "0099-0" ||
		bankA.Status != "active" || bankA.OpeningBalanceCents != 250000 || bankA.OpeningBalanceAt == nil || *bankA.OpeningBalanceAt != "2090-01-02" ||
		bankA.Version != 1 || bankA.IdempotencyKey == nil || *bankA.IdempotencyKey != "bank-a" {
		t.Fatalf("conta criada divergente: %+v", bankA)
	}
	var storedBalance, storedDate, storedKey, storedStatus string
	var storedVersion int
	if err := admin.QueryRow(ctx, `SELECT opening_balance::text, to_char(opening_balance_at,'YYYY-MM-DD'), idempotency_key, status, version
		FROM finance.bank_account WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, bankA.ID).
		Scan(&storedBalance, &storedDate, &storedKey, &storedStatus, &storedVersion); err != nil {
		t.Fatal(err)
	}
	if storedBalance != "2500.00" || storedDate != "2090-01-02" || storedKey != "bank-a" || storedStatus != "active" || storedVersion != 1 {
		t.Fatalf("linha persistida divergente: %s %s %s %s %d", storedBalance, storedDate, storedKey, storedStatus, storedVersion)
	}
	auditRows := func(tenant uuid.UUID) int {
		t.Helper()
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.bank_account.created'`, tenant).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if got := auditRows(ownerA.TenantID); got != 1 {
		t.Fatalf("auditoria após criação = %d, esperado 1", got)
	}
	var detail []byte
	var actor, auditCompany, resourceID uuid.UUID
	var resourceType, outcome string
	var occurred, retention time.Time
	if err := admin.QueryRow(ctx, `SELECT resource_type, resource_id, outcome, actor_user_id, company_id, detail, occurred_at, retention_until
		FROM audit.log WHERE tenant_id=$1 AND action='finance.bank_account.created' AND resource_id=$2`,
		ownerA.TenantID, bankA.ID).Scan(&resourceType, &resourceID, &outcome, &actor, &auditCompany, &detail, &occurred, &retention); err != nil {
		t.Fatal(err)
	}
	if resourceType != "finance.bank_account" || resourceID != bankA.ID || outcome != "success" || actor != ownerAUser || auditCompany != ownerA.CompanyID {
		t.Fatalf("auditoria divergente: type=%s id=%s outcome=%s actor=%s company=%s", resourceType, resourceID, outcome, actor, auditCompany)
	}
	if err := audit.ValidateDetail(detail); err != nil {
		t.Fatalf("detalhe de auditoria rejeitado por ValidateDetail: %v (%s)", err, detail)
	}
	var event map[string]any
	if err := json.Unmarshal(detail, &event); err != nil {
		t.Fatal(err)
	}
	if len(event) != 8 || event["tenant_id"] != ownerA.TenantID.String() || event["bank_account_id"] != bankA.ID.String() ||
		event["company_id"] != ownerA.CompanyID.String() || event["kind"] != "checking" || event["status"] != "active" ||
		event["opening_balance_cents"] != float64(250000) || event["opening_balance_at"] != "2090-01-02" || event["bank_identifier_complete"] != true {
		t.Fatalf("payload de auditoria inesperado: %s", detail)
	}
	if retention.Sub(occurred) < 4*365*24*time.Hour {
		t.Fatalf("retenção de auditoria curta: %v", retention.Sub(occurred))
	}
	if strings.Contains(string(detail), "Banco A") || strings.Contains(string(detail), "0099-0") {
		t.Fatalf("auditoria expôs nome/dados bancários: %s", detail)
	}

	afterCreate := counts(ownerA.TenantID)
	if replay := post("owner-a", "bank-a", createBody, 200, ""); decodeAccount(replay).ID != bankA.ID {
		t.Fatal("replay trocou o ID")
	}
	normalizedReplay := variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Banco A"
		m["bank_code"] = "001"
		m["branch"] = "012"
		m["account_number"] = "0099-0"
		m["opening_balance_cents"] = int64(250000)
		m["opening_balance_at"] = "2090-01-02"
	})
	if replay := post("owner-a", "bank-a", normalizedReplay, 200, ""); decodeAccount(replay).ID != bankA.ID {
		t.Fatal("replay normalizado trocou o ID")
	}
	post("owner-a", "bank-a", variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Outro nome" }), 409, "IDEMPOTENCY_CONFLICT")
	post("owner-a-company-2", "bank-a", variant(companyA2, func(m map[string]any) { m["name"] = "Banco A" }), 409, "IDEMPOTENCY_CONFLICT")
	if got := counts(ownerA.TenantID); got != afterCreate {
		t.Fatalf("replay/conflito alterou contagens: %v → %v", afterCreate, got)
	}
	crossTenant := post("owner-b", "bank-a", variant(ownerB.CompanyID, func(m map[string]any) { m["name"] = "Tenant B" }), 201, "")
	if decodeAccount(crossTenant).CompanyID != ownerB.CompanyID {
		t.Fatal("conta do tenant B com empresa errada")
	}
	if a, b := counts(ownerA.TenantID), counts(ownerB.TenantID); a != [2]int{1, 1} || b != [2]int{1, 1} {
		t.Fatalf("idempotência por tenant inesperada: A=%v B=%v", a, b)
	}

	// AC-06: fronteiras de saldo (0, 1, MAX), data passada/futura, campos
	// vazios→null, nome de 120 runas e chave de 200 runas.
	one := decodeAccount(post("owner-a", "boundary-one", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Um Centavo"
		m["opening_balance_cents"] = int64(1)
	}), 201, ""))
	if one.OpeningBalanceCents != 1 {
		t.Fatalf("saldo 1 divergente: %d", one.OpeningBalanceCents)
	}
	if err := admin.QueryRow(ctx, `SELECT opening_balance::text FROM finance.bank_account WHERE id=$1`, one.ID).Scan(&storedBalance); err != nil || storedBalance != "0.01" {
		t.Fatalf("saldo 1 persistido = %q (%v)", storedBalance, err)
	}
	maxRec := post("owner-a", "boundary-max", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Zeta Maximo"
		m["opening_balance_cents"] = int64(finance.MaxFinanceAmountCents)
	}), 201, "")
	if !strings.Contains(maxRec.Body.String(), `"opening_balance_cents":999999999999999`) {
		t.Fatalf("MAX não fez round-trip exato: %s", maxRec.Body)
	}
	maxAccount := decodeAccount(maxRec)
	if err := admin.QueryRow(ctx, `SELECT opening_balance::text FROM finance.bank_account WHERE id=$1`, maxAccount.ID).Scan(&storedBalance); err != nil || storedBalance != "9999999999999.99" {
		t.Fatalf("MAX persistido = %q (%v)", storedBalance, err)
	}
	past := decodeAccount(post("owner-a", "boundary-past", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Historico Passado"
		m["opening_balance_at"] = "2020-01-01"
	}), 201, ""))
	if past.OpeningBalanceAt == nil || *past.OpeningBalanceAt != "2020-01-01" {
		t.Fatalf("data passada não preservada: %v", past.OpeningBalanceAt)
	}
	incomplete := decodeAccount(post("owner-a", "boundary-incomplete", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Incompleta Espacos"
		m["bank_code"] = "   "
		m["branch"] = " "
		m["account_number"] = "  "
	}), 201, ""))
	if incomplete.BankCode != nil || incomplete.Branch != nil || incomplete.AccountNumber != nil {
		t.Fatalf("campos vazios deveriam virar null: %+v", incomplete)
	}
	if err := admin.QueryRow(ctx, `SELECT detail FROM audit.log WHERE tenant_id=$1 AND action='finance.bank_account.created' AND resource_id=$2`,
		ownerA.TenantID, incomplete.ID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(detail, &event); err != nil || event["bank_identifier_complete"] != false {
		t.Fatalf("auditoria de identificador incompleto divergente: %s (%v)", detail, err)
	}
	key200 := strings.Repeat("k", 200)
	longName := strings.Repeat("á", 120)
	key200Rec := post("owner-a", key200, variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = longName
	}), 201, "")
	if decodeAccount(key200Rec).Name != longName {
		t.Fatal("nome de 120 runas não preservado")
	}

	// AC-07/32: duplicidade por tupla completa normalizada, inclusive legado;
	// zeros à esquerda preservados; identificador incompleto não bloqueia.
	duplicateBase := variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Dup Banco A"
		m["bank_code"] = "001"
		m["branch"] = "012"
		m["account_number"] = "0099-0"
	})
	countsBeforeDup := counts(ownerA.TenantID)
	post("owner-a", "dup-same", duplicateBase, 409, "BANK_ACCOUNT_DUPLICATE")
	post("owner-a", "dup-spaces", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Dup Espacos"
		m["bank_code"] = " 001 "
		m["branch"] = " 012 "
		m["account_number"] = " 0099-0 "
	}), 409, "BANK_ACCOUNT_DUPLICATE")
	if got := counts(ownerA.TenantID); got != countsBeforeDup {
		t.Fatalf("duplicidade gravou/auditou: %v → %v", countsBeforeDup, got)
	}
	post("owner-a", "other-bank", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Outro Banco"
		m["bank_code"] = "002"
		m["branch"] = "012"
		m["account_number"] = "0099-0"
	}), 201, "")
	zeroDistinct := decodeAccount(post("owner-a", "zero-distinct", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Zero Distinto"
		m["bank_code"] = "001"
		m["branch"] = "012"
		m["account_number"] = "099-0"
		m["opening_balance_cents"] = int64(500)
	}), 201, ""))
	if zeroDistinct.AccountNumber == nil || *zeroDistinct.AccountNumber != "099-0" {
		t.Fatalf("zeros à esquerda não preservados: %+v", zeroDistinct.AccountNumber)
	}
	post("owner-a", "incomplete-no-bank", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Sem Banco"
		m["branch"] = "012"
		m["account_number"] = "0099-0"
	}), 201, "")
	var legacyDupID uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
		(tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at)
		VALUES ($1,$2,'Legado Duplicado','checking',' 002 ',' 777 ',' 0007 ','active',0,'2026-01-01') RETURNING id`,
		ownerA.TenantID, ownerA.CompanyID).Scan(&legacyDupID); err != nil {
		t.Fatal(err)
	}
	post("owner-a", "dup-legacy", variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Novo Igual ao Legado"
		m["bank_code"] = "002"
		m["branch"] = "777"
		m["account_number"] = "0007"
	}), 409, "BANK_ACCOUNT_DUPLICATE")

	// Fixtures legadas para listagem: cash ativo sem data, inativo e conta sem
	// CNPJ (esta última nunca aparece em listagem por empresa).
	var legacyCashID, legacyInactiveID, legacyNullCompanyID uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
		(tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at)
		VALUES ($1,$2,'Caixa Legado','cash','   ','',NULL,'active',50.00,NULL) RETURNING id`,
		ownerA.TenantID, ownerA.CompanyID).Scan(&legacyCashID); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
		(tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
		VALUES ($1,$2,'Inativa Legado','checking','inactive',0,NULL) RETURNING id`,
		ownerA.TenantID, ownerA.CompanyID).Scan(&legacyInactiveID); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
		(tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at)
		VALUES ($1,NULL,'Sem CNPJ','savings','555','555','555','active',100.00,'2026-01-01') RETURNING id`,
		ownerA.TenantID).Scan(&legacyNullCompanyID); err != nil {
		t.Fatal(err)
	}

	// AC-02/07/32: concorrência — mesma chave/corpo, mesma chave/corpos
	// divergentes, cross-company, cross-tenant e identificador duplicado.
	type concurrentRequest struct {
		token, key, body string
	}
	concurrent := func(requests [2]concurrentRequest) [2]*httptest.ResponseRecorder {
		t.Helper()
		start := make(chan struct{})
		done := make(chan int, 2)
		var responses [2]*httptest.ResponseRecorder
		for i := range requests {
			go func() {
				<-start
				responses[i] = invoke(http.MethodPost, accounts, requests[i].token, requests[i].key, requests[i].body)
				done <- i
			}()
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
				if rec.Code == 409 && !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
					t.Fatalf("conflito inesperado: %s", rec.Body)
				}
			}
		}
	}
	before := counts(ownerA.TenantID)
	same := variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Replay Concorrente" })
	pair := concurrent([2]concurrentRequest{
		{"owner-a", "concurrent-same", same},
		{"owner-a", "concurrent-same", same},
	})
	assertPair(pair, [2]int{201, 200}, "")
	if decodeAccount(pair[0]).ID != decodeAccount(pair[1]).ID {
		t.Fatal("replay concorrente gerou IDs diferentes")
	}
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("replay concorrente contou %v → %v", before, got)
	}
	before = counts(ownerA.TenantID)
	pair = concurrent([2]concurrentRequest{
		{"owner-a", "concurrent-conflict", variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Conflito Um" })},
		{"owner-a", "concurrent-conflict", variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Conflito Dois" })},
	})
	assertPair(pair, [2]int{201, 409}, "IDEMPOTENCY_CONFLICT")
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("conflito concorrente contou %v → %v", before, got)
	}
	before = counts(ownerA.TenantID)
	pair = concurrent([2]concurrentRequest{
		{"owner-a", "concurrent-cross-company", variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Cross A" })},
		{"owner-a-company-2", "concurrent-cross-company", variant(companyA2, func(m map[string]any) { m["name"] = "Cross B" })},
	})
	assertPair(pair, [2]int{201, 409}, "IDEMPOTENCY_CONFLICT")
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("cross-company concorrente contou %v → %v", before, got)
	}
	beforeA, beforeB := counts(ownerA.TenantID), counts(ownerB.TenantID)
	pair = concurrent([2]concurrentRequest{
		{"owner-a", "concurrent-cross-tenant", variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Cross Tenant A" })},
		{"owner-b", "concurrent-cross-tenant", variant(ownerB.CompanyID, func(m map[string]any) { m["name"] = "Cross Tenant B" })},
	})
	assertPair(pair, [2]int{201, 201}, "")
	if gotA, gotB := counts(ownerA.TenantID), counts(ownerB.TenantID); gotA != [2]int{beforeA[0] + 1, beforeA[1] + 1} || gotB != [2]int{beforeB[0] + 1, beforeB[1] + 1} {
		t.Fatalf("chave independente por tenant: A=%v B=%v", gotA, gotB)
	}
	before = counts(ownerA.TenantID)
	dupConcurrent := variant(ownerA.CompanyID, func(m map[string]any) {
		m["name"] = "Dup Concorrente"
		m["bank_code"] = "008"
		m["branch"] = "888"
		m["account_number"] = "1234"
	})
	pair = concurrent([2]concurrentRequest{
		{"owner-a", "concurrent-dup-1", dupConcurrent},
		{"owner-a", "concurrent-dup-2", dupConcurrent},
	})
	assertPair(pair, [2]int{201, 409}, "BANK_ACCOUNT_DUPLICATE")
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("duplicidade concorrente contou %v → %v", before, got)
	}
	var dupRows int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1 AND company_id=$2
		AND bank_code='008' AND branch='888' AND account_number='1234'`, ownerA.TenantID, ownerA.CompanyID).Scan(&dupRows); err != nil || dupRows != 1 {
		t.Fatalf("duplicidade concorrente deveria deixar 1 conta: %d (%v)", dupRows, err)
	}

	// AC-09/10/11: listagem, ordenação, filtros, paginação e isolamento.
	for name, query := range map[string]string{
		"sem company_id":   "",
		"company inválida": "?company_id=x",
		"status inválido":  "?company_id=" + ownerA.CompanyID.String() + "&status=other",
		"limit zero":       "?company_id=" + ownerA.CompanyID.String() + "&limit=0",
		"limit acima":      "?company_id=" + ownerA.CompanyID.String() + "&limit=101",
		"limit texto":      "?company_id=" + ownerA.CompanyID.String() + "&limit=x",
		"offset negativo":  "?company_id=" + ownerA.CompanyID.String() + "&offset=-1",
	} {
		if rec := invoke(http.MethodGet, accounts+query, "owner-a", "", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_ERROR"`) {
			t.Fatalf("query %s: status=%d body=%s", name, rec.Code, rec.Body)
		}
	}
	type listPage struct {
		Items      []finance.BankAccount `json:"items"`
		NextOffset *int                  `json:"next_offset"`
	}
	full := get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String()+"&limit=100", 200, "")
	if strings.Contains(full.Body.String(), `"idempotency_key"`) || strings.Contains(full.Body.String(), `"company_name"`) {
		t.Fatalf("lista expôs campo indevido: %s", full.Body)
	}
	var all listPage
	if err := json.Unmarshal(full.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if all.NextOffset != nil || len(all.Items) == 0 {
		t.Fatalf("lista completa inesperada: next=%v itens=%d", all.NextOffset, len(all.Items))
	}
	byID := map[uuid.UUID]finance.BankAccount{}
	for _, item := range all.Items {
		if item.CompanyID != ownerA.CompanyID {
			t.Fatalf("lista trouxe conta de outra empresa: %+v", item)
		}
		byID[item.ID] = item
	}
	var expectedOrder []uuid.UUID
	orderRows, err := admin.Query(ctx, `SELECT id FROM finance.bank_account WHERE tenant_id=$1 AND company_id=$2 ORDER BY name, id`,
		ownerA.TenantID, ownerA.CompanyID)
	if err != nil {
		t.Fatal(err)
	}
	for orderRows.Next() {
		var id uuid.UUID
		if err := orderRows.Scan(&id); err != nil {
			orderRows.Close()
			t.Fatal(err)
		}
		expectedOrder = append(expectedOrder, id)
	}
	orderRows.Close()
	if len(expectedOrder) != len(all.Items) {
		t.Fatalf("ordem esperada tem %d linhas, resposta %d", len(expectedOrder), len(all.Items))
	}
	for i, id := range expectedOrder {
		if all.Items[i].ID != id {
			t.Fatalf("ordenação name,id divergiu na posição %d: esperado %s, veio %s (%q)", i, id, all.Items[i].ID, all.Items[i].Name)
		}
	}
	if _, exists := byID[legacyNullCompanyID]; exists || strings.Contains(full.Body.String(), legacyNullCompanyID.String()) {
		t.Fatal("conta sem CNPJ deveria ficar fora da listagem por empresa")
	}
	if item, ok := byID[bankA.ID]; !ok || item.BankCode == nil || *item.BankCode != "001" || item.OpeningBalanceCents != 250000 || item.OpeningBalanceAt == nil || *item.OpeningBalanceAt != "2090-01-02" {
		t.Fatalf("item Banco A divergente: %+v", item)
	}
	if item, ok := byID[maxAccount.ID]; !ok || item.OpeningBalanceCents != finance.MaxFinanceAmountCents {
		t.Fatalf("item MAX divergente: %+v", item)
	}
	legacyCash, ok := byID[legacyCashID]
	if !ok || legacyCash.Kind != "cash" || legacyCash.OpeningBalanceCents != 5000 || legacyCash.OpeningBalanceAt != nil {
		t.Fatalf("item cash legado divergente: %+v", legacyCash)
	}
	if item, ok := byID[incomplete.ID]; !ok || item.BankCode != nil || item.Branch != nil || item.AccountNumber != nil {
		t.Fatalf("item incompleto divergente: %+v", item)
	}
	if _, exists := byID[legacyInactiveID]; !exists {
		t.Fatal("lista sem filtro deveria conter inativa legada")
	}
	activeList := get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String()+"&status=active", 200, "")
	var activePage listPage
	if err := json.Unmarshal(activeList.Body.Bytes(), &activePage); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(activeList.Body.String(), legacyInactiveID.String()) || !strings.Contains(activeList.Body.String(), legacyCashID.String()) {
		t.Fatalf("filtro active inesperado: %s", activeList.Body)
	}
	inactiveList := get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String()+"&status=inactive", 200, "")
	var inactivePage listPage
	if err := json.Unmarshal(inactiveList.Body.Bytes(), &inactivePage); err != nil {
		t.Fatal(err)
	}
	if len(inactivePage.Items) != 1 || inactivePage.Items[0].ID != legacyInactiveID {
		t.Fatalf("filtro inactive inesperado: %s", inactiveList.Body)
	}
	// Paginação estável percorrendo a lista completa em páginas de 2.
	var pagedIDs []uuid.UUID
	offset := 0
	for page := 0; page < 100; page++ {
		rec := get("owner-a", fmt.Sprintf("%s?company_id=%s&limit=2&offset=%d", accounts, ownerA.CompanyID.String(), offset), 200, "")
		var current listPage
		if err := json.Unmarshal(rec.Body.Bytes(), &current); err != nil {
			t.Fatal(err)
		}
		for _, item := range current.Items {
			pagedIDs = append(pagedIDs, item.ID)
		}
		if current.NextOffset == nil {
			break
		}
		if *current.NextOffset != offset+2 {
			t.Fatalf("next_offset inesperado: %d (offset=%d)", *current.NextOffset, offset)
		}
		offset = *current.NextOffset
	}
	if len(pagedIDs) != len(all.Items) {
		t.Fatalf("paginação trouxe %d itens, esperado %d", len(pagedIDs), len(all.Items))
	}
	for i, item := range all.Items {
		if pagedIDs[i] != item.ID {
			t.Fatalf("paginação divergiu na posição %d: %s != %s", i, pagedIDs[i], item.ID)
		}
	}

	post("owner-a-company-2", "filial-b", variant(companyA2, func(m map[string]any) { m["name"] = "Filial B" }), 201, "")
	crossRec := get("owner-a", accounts+"?company_id="+companyA2.String(), 200, "")
	if !strings.Contains(crossRec.Body.String(), `"name":"Filial B"`) {
		t.Fatalf("leitura cross-company não listou Filial B: %s", crossRec.Body)
	}
	get("owner-a", accounts+"?company_id="+ownerB.CompanyID.String(), 404, "FINANCE_REFERENCE_NOT_FOUND")
	get("owner-a", accounts+"?company_id="+uuid.NewString(), 404, "FINANCE_REFERENCE_NOT_FOUND")
	get("owner-b", accounts+"?company_id="+ownerA.CompanyID.String(), 404, "FINANCE_REFERENCE_NOT_FOUND")

	// AC-03/04: escopo financeiro restrito e permissão efetiva na empresa-alvo.
	if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET finance_scope='restricted' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
		t.Fatal(err)
	}
	restoreScope := func() {
		if _, err := admin.Exec(context.Background(), `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, ownerA.TenantID, ownerAUser); err != nil {
			t.Error(err)
		}
		if _, err := admin.Exec(context.Background(), `DELETE FROM identity.user_finance_company WHERE tenant_id=$1 AND user_id=$2`, ownerA.TenantID, ownerAUser); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(restoreScope)
	if _, err := admin.Exec(ctx, `INSERT INTO identity.user_finance_company (tenant_id,user_id,company_id) VALUES ($1,$2,$3)`, ownerA.TenantID, ownerAUser, ownerA.CompanyID); err != nil {
		t.Fatal(err)
	}
	get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String(), 200, "")
	get("owner-a", accounts+"?company_id="+companyA2.String(), 404, "FINANCE_REFERENCE_NOT_FOUND")
	post("owner-a", "restricted-outside", variant(companyA2, func(m map[string]any) { m["name"] = "Fora do escopo" }), 404, "FINANCE_REFERENCE_NOT_FOUND")
	get("owner-a", accounts+"?company_id="+ownerB.CompanyID.String(), 404, "FINANCE_REFERENCE_NOT_FOUND")
	restoreScope()

	restrictGrants := func(action string) []uuid.UUID {
		t.Helper()
		rows, err := admin.Query(ctx, `UPDATE identity.group_permission SET company_id=$2
			WHERE tenant_id=$1 AND module_code='finance' AND action=$3 AND company_id IS NULL RETURNING id`,
			ownerA.TenantID, ownerA.CompanyID, action)
		if err != nil {
			t.Fatal(err)
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if len(ids) == 0 {
			t.Fatalf("fixture sem concessões finance:%s para restringir", action)
		}
		return ids
	}
	restrictedRead := restrictGrants("read")
	restrictedWrite := restrictGrants("write")
	restoreGrants := func() {
		for _, ids := range [][]uuid.UUID{restrictedRead, restrictedWrite} {
			if len(ids) == 0 {
				continue
			}
			if _, err := admin.Exec(context.Background(), `UPDATE identity.group_permission SET company_id=NULL WHERE tenant_id=$1 AND id=ANY($2)`, ownerA.TenantID, ids); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(restoreGrants)
	get("owner-a", accounts+"?company_id="+companyA2.String(), 403, "FINANCE_SCOPE_DENIED")
	get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String(), 200, "")
	beforeDenied := counts(ownerA.TenantID)
	post("owner-a", "effective-denied", variant(companyA2, func(m map[string]any) { m["name"] = "Sem permissão efetiva" }), 403, "FINANCE_SCOPE_DENIED")
	if got := counts(ownerA.TenantID); got != beforeDenied {
		t.Fatalf("negativa por permissão gravou: %v → %v", beforeDenied, got)
	}
	restoreGrants()

	// AC-29: saldo legado acima do limite seguro (inclusive inativo/cash/data
	// ausente e data futura) → 409 fail-closed sem corpo parcial nem alteração.
	insertOverflow := func(status, kind, dateExpr string) uuid.UUID {
		t.Helper()
		query := fmt.Sprintf(`INSERT INTO finance.bank_account
			(tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
			VALUES ($1,$2,'Acima do Limite','%s',$3,$4,%s) RETURNING id`, kind, dateExpr)
		var id uuid.UUID
		if err := admin.QueryRow(ctx, query, ownerA.TenantID, ownerA.CompanyID, status, "90071992547410.00").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	overflowMissing := insertOverflow("inactive", "cash", "NULL")
	overflowRec := get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String()+"&status=active&limit=1", 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
	body := overflowRec.Body.String()
	if strings.Contains(body, `"items"`) || strings.Contains(body, `"next_offset"`) || strings.Contains(body, overflowMissing.String()) ||
		strings.Contains(body, "90071992547410") || strings.Contains(body, "9007199254741000") {
		t.Fatalf("409 de limite devolveu corpo parcial/dado da conta: %s", body)
	}
	if err := admin.QueryRow(ctx, `SELECT opening_balance::text FROM finance.bank_account WHERE id=$1`, overflowMissing).Scan(&storedBalance); err != nil || storedBalance != "90071992547410.00" {
		t.Fatalf("saldo legado foi alterado: %q (%v)", storedBalance, err)
	}
	if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=$1`, overflowMissing); err != nil {
		t.Fatal(err)
	}
	overflowFuture := insertOverflow("active", "savings", "'2092-01-01'")
	overflowRec = get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String(), 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
	if strings.Contains(overflowRec.Body.String(), `"items"`) || strings.Contains(overflowRec.Body.String(), overflowFuture.String()) ||
		strings.Contains(overflowRec.Body.String(), "90071992547410") {
		t.Fatalf("409 de limite com data futura devolveu corpo parcial: %s", overflowRec.Body)
	}
	if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=$1`, overflowFuture); err != nil {
		t.Fatal(err)
	}
	get("owner-a", accounts+"?company_id="+ownerA.CompanyID.String()+"&limit=1", 200, "")

	// AC-08: falha forçada na auditoria faz rollback total e libera a chave.
	dropFailureTrigger := func() {
		if _, err := admin.Exec(context.Background(), `DROP TRIGGER IF EXISTS force_bank_account_failure_274 ON audit.log;
			DROP FUNCTION IF EXISTS audit.force_bank_account_failure_274()`); err != nil {
			t.Error(err)
		}
	}
	dropFailureTrigger()
	if _, err := admin.Exec(ctx, `CREATE FUNCTION audit.force_bank_account_failure_274() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'failed audit fixture' USING ERRCODE='23514'; END $$;
		CREATE TRIGGER force_bank_account_failure_274 BEFORE INSERT ON audit.log FOR EACH ROW
		WHEN (NEW.action='finance.bank_account.created' AND NEW.tenant_id='`+ownerA.TenantID.String()+`'::uuid)
		EXECUTE FUNCTION audit.force_bank_account_failure_274()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dropFailureTrigger)
	rollbackBody := variant(ownerA.CompanyID, func(m map[string]any) { m["name"] = "Rollback Auditoria" })
	before = counts(ownerA.TenantID)
	rejected := invoke(http.MethodPost, accounts, "owner-a", "rollback-audit", rollbackBody)
	if rejected.Code < 400 {
		t.Fatalf("falha de auditoria não falhou: %d %s", rejected.Code, rejected.Body)
	}
	if got := counts(ownerA.TenantID); got != before {
		t.Fatalf("rollback de auditoria incompleto: %v → %v", before, got)
	}
	dropFailureTrigger()
	rollbackAccount := decodeAccount(post("owner-a", "rollback-audit", rollbackBody, 201, ""))
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("retry após rollback contou %v → %v", before, got)
	}
	if replay := post("owner-a", "rollback-audit", rollbackBody, 200, ""); decodeAccount(replay).ID != rollbackAccount.ID {
		t.Fatal("replay após rollback trocou o ID")
	}
	if got := counts(ownerA.TenantID); got != [2]int{before[0] + 1, before[1] + 1} {
		t.Fatalf("replay após rollback contou a mais: %v → %v", before, got)
	}

	// Rotas exigem autenticação e finance:write (auditor só lê).
	expect(t, invoke(http.MethodGet, accounts+"?company_id="+ownerA.CompanyID.String(), "", "", ""), 401, "AUTHENTICATION_REQUIRED")
	post("auditor", "auditor-write-denied", variant(auditor.CompanyID, func(m map[string]any) { m["name"] = "Sem escrita" }), 403, "PERMISSION_DENIED")

	// AC-14: métrica só em criação efetiva; log estruturado somente com IDs.
	var expectedCreates int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account
		WHERE tenant_id = ANY($1::uuid[]) AND idempotency_key IS NOT NULL`, []uuid.UUID{ownerA.TenantID, ownerB.TenantID}).Scan(&expectedCreates); err != nil {
		t.Fatal(err)
	}
	var rendered bytes.Buffer
	if err := metrics.WritePrometheus(&rendered); err != nil {
		t.Fatal(err)
	}
	wantMetric := fmt.Sprintf(`amparius_finance_bank_account_mutations_total{action="created"} %d`, expectedCreates)
	if !strings.Contains(rendered.String(), wantMetric) {
		t.Fatalf("métrica esperada %q não encontrada:\n%s", wantMetric, rendered.String())
	}
	allowedLogKeys := map[string]bool{"time": true, "level": true, "msg": true, "tenant_id": true, "company_id": true, "bank_account_id": true, "outcome": true}
	logCount := 0
	for _, line := range strings.Split(strings.TrimSpace(bankLogs.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log não JSON: %s (%v)", line, err)
		}
		if entry["msg"] != "finance_bank_account_created" {
			continue
		}
		logCount++
		for key := range entry {
			if !allowedLogKeys[key] {
				t.Fatalf("log expôs chave indevida %q: %s", key, line)
			}
		}
		if entry["outcome"] != "success" {
			t.Fatalf("log de criação sem outcome success: %s", line)
		}
		for _, field := range []string{"tenant_id", "company_id", "bank_account_id"} {
			if _, err := uuid.Parse(fmt.Sprint(entry[field])); err != nil {
				t.Fatalf("log sem %s UUID: %s", field, line)
			}
		}
	}
	if logCount != expectedCreates {
		t.Fatalf("logs de criação = %d, esperado %d", logCount, expectedCreates)
	}
}
