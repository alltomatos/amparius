package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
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

func TestCashFlowProjection274Postgres(t *testing.T) {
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
			"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only",
		}
		enable := []string{
			"ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only",
			"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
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
			"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.plan_cycle WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.plan_contract WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.charge_rule WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_flow_setting WHERE tenant_id = ANY($1::uuid[])",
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

	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin274-cashflow-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenants = append(tenants, result.TenantID)
	tenantID, companyA := result.TenantID, result.CompanyID
	subject := "cashflow-274-" + uuid.NewString()
	if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	newCompany := func(label string) uuid.UUID {
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,'funeral','active') RETURNING id`, tenantID, "cnpj-cf274-"+uuid.NewString(), label).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO identity.user_company (tenant_id,user_id,company_id) VALUES ($1,$2,$3)`, tenantID, result.OwnerUserID, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	companyB := newCompany("Empresa B 274")
	companyC := newCompany("Empresa C 274")
	otherTenant := uuid.New()
	tenants = append(tenants, otherTenant)
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
		otherTenant, "Outro tenant 274", "outro-274-"+otherTenant.String()); err != nil {
		t.Fatal(err)
	}
	var otherCompany uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
		VALUES ($1,$2,'Outra Empresa 274','funeral','active') RETURNING id`, otherTenant, "cnpj-outro-"+uuid.NewString()).Scan(&otherCompany); err != nil {
		t.Fatal(err)
	}

	repo, err := finance.NewRepository(database, finance.WithCostCenterCompanyAccess(identities))
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]auth.OIDCIdentity{
		"owner-a": {Issuer: "finance-test-issuer", Subject: subject, TenantID: tenantID, CompanyID: companyA},
		"owner-b": {Issuer: "finance-test-issuer", Subject: subject, TenantID: tenantID, CompanyID: companyB},
		"owner-c": {Issuer: "finance-test-issuer", Subject: subject, TenantID: tenantID, CompanyID: companyC},
	}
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
	routes := finance.AuthenticatedRoutes(repo)
	for i := range routes {
		if routes[i].Pattern == "GET /v1/finance/cash-flow" {
			routes[i].Handler = auth.ResolveFinanceScopeForTarget(identities)(routes[i].Handler)
		}
	}
	handler := httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()
	withoutScope := httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: finance.AuthenticatedRoutes(repo)}).Handler()

	saopaulo, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	nowLocal := time.Now().In(saopaulo)
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC)
	date := func(offset int) string { return today.AddDate(0, 0, offset).Format("2006-01-02") }
	get := func(h http.Handler, token, query string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/cash-flow?"+query, nil).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		if rec.Code != want || (code != "" && !strings.Contains(rec.Body.String(), `"code":"`+code+`"`)) {
			t.Fatalf("status=%d body=%s, esperado %d %s", rec.Code, rec.Body.String(), want, code)
		}
		return rec
	}
	type excludedItem struct {
		BankAccountID       string  `json:"bank_account_id"`
		Reason              string  `json:"reason"`
		OpeningBalanceCents int64   `json:"opening_balance_cents"`
		OpeningBalanceAt    *string `json:"opening_balance_at"`
	}
	type projection struct {
		CompanyID                  string         `json:"company_id"`
		OpeningBalanceCents        int64          `json:"opening_balance_cents"`
		BankBalanceAvailable       bool           `json:"bank_balance_available"`
		ClosingBalanceCents        int64          `json:"closing_balance_cents"`
		Entries                    []any          `json:"entries"`
		DailyBalance               []any          `json:"daily_balance"`
		BankOpeningBalanceExcluded []excludedItem `json:"bank_opening_balance_excluded"`
	}
	insertAccount := func(company *uuid.UUID, tenant uuid.UUID, name, kind, status, balance, openingAt string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		var at any
		if openingAt != "" {
			at = openingAt
		}
		var companyValue any
		if company != nil {
			companyValue = *company
		}
		if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
			(tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::date) RETURNING id`,
			tenant, companyValue, name, kind, status, balance, at).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	insertEntry := func(company uuid.UUID, direction, amount, dueDate string) uuid.UUID {
		t.Helper()
		titleID, installmentID := uuid.New(), uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
			VALUES ($1,$2,$3,$4::numeric,$5::date,'open','manual',$6)`,
			titleID, tenantID, direction, amount, dueDate, company); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
			VALUES ($1,$2,$3,1,$4::numeric,$5::date,'open')`,
			installmentID, tenantID, titleID, amount, dueDate); err != nil {
			t.Fatal(err)
		}
		return installmentID
	}

	// Fixtures da empresa A (AC-15/16): elegíveis, futura, sem data, inativa,
	// cash legado, outra empresa e conta sem CNPJ.
	futureID := insertAccount(&companyA, tenantID, "Futura", "checking", "active", "1500.00", date(5))
	missingID := insertAccount(&companyA, tenantID, "Sem Data", "savings", "active", "500.00", "")
	insertAccount(&companyA, tenantID, "Elegível 1", "checking", "active", "200.00", date(-1))
	insertAccount(&companyA, tenantID, "Elegível 2", "savings", "active", "100.00", date(0))
	insertAccount(&companyA, tenantID, "Zero Futura", "checking", "active", "0.00", date(5))
	insertAccount(&companyA, tenantID, "Inativa", "checking", "inactive", "700.00", date(-1))
	insertAccount(&companyA, tenantID, "Cash Legado", "cash", "active", "900.00", date(-1))
	insertAccount(&companyB, tenantID, "Conta B", "checking", "active", "5000.00", date(-1))
	insertAccount(nil, tenantID, "Sem CNPJ", "checking", "active", "800.00", date(-1))
	insertAccount(&otherCompany, otherTenant, "Outro Tenant", "checking", "active", "9000.00", date(-1))
	receivableID := insertEntry(companyA, "receivable", "500.00", date(2))
	insertEntry(companyA, "payable", "300.00", date(3))

	t.Run("AC-15/16: composição, filtros e bank_opening_balance_excluded ordenado", func(t *testing.T) {
		rec := expect(get(handler, "owner-a", "company_id="+companyA.String()+"&horizon_days=10"), 200, "")
		var p projection
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.OpeningBalanceCents != 30000 || !p.BankBalanceAvailable || p.ClosingBalanceCents != 50000 {
			t.Fatalf("projeção inesperada: %+v", p)
		}
		if len(p.Entries) != 2 {
			t.Fatalf("entries esperadas 2, veio %d: %s", len(p.Entries), rec.Body)
		}
		if len(p.BankOpeningBalanceExcluded) != 2 {
			t.Fatalf("excluídas esperadas 2, veio %+v", p.BankOpeningBalanceExcluded)
		}
		wantOrder := []uuid.UUID{futureID, missingID}
		sort.Slice(wantOrder, func(i, j int) bool { return wantOrder[i].String() < wantOrder[j].String() })
		byID := map[string]excludedItem{}
		for _, item := range p.BankOpeningBalanceExcluded {
			byID[item.BankAccountID] = item
		}
		for i, item := range p.BankOpeningBalanceExcluded {
			if item.BankAccountID != wantOrder[i].String() {
				t.Fatalf("ordem de bank_opening_balance_excluded divergente: %+v", p.BankOpeningBalanceExcluded)
			}
		}
		future := byID[futureID.String()]
		if future.Reason != "future_date" || future.OpeningBalanceCents != 150000 || future.OpeningBalanceAt == nil || *future.OpeningBalanceAt != date(5) {
			t.Fatalf("excluída futura divergente: %+v", future)
		}
		missing := byID[missingID.String()]
		if missing.Reason != "missing_date" || missing.OpeningBalanceCents != 50000 || missing.OpeningBalanceAt != nil {
			t.Fatalf("excluída sem data divergente: %+v", missing)
		}
		for _, item := range p.BankOpeningBalanceExcluded {
			if item.OpeningBalanceCents == 0 || strings.Contains(item.BankAccountID, "00000000") {
				t.Fatalf("conta zero/legada apareceu no aviso: %+v", item)
			}
		}
		body := rec.Body.String()
		if !strings.Contains(body, receivableID.String()) || strings.Contains(body, "Cash Legado") {
			t.Fatalf("projeção não refletiu entradas esperadas: %s", body)
		}
		// Repetição é somente leitura e estável.
		var before int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1`, tenantID).Scan(&before); err != nil {
			t.Fatal(err)
		}
		rec2 := expect(get(handler, "owner-a", "company_id="+companyA.String()+"&horizon_days=10"), 200, "")
		var after int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE tenant_id=$1`, tenantID).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if body != rec2.Body.String() || before != after {
			t.Fatalf("projeção não foi estável/somente leitura: antes=%d depois=%d", before, after)
		}
	})

	// AC-17/33: acesso — 400, 404 opaco, 403 sem finance:read efetivo, 200 com
	// permissão, 503 sem escopo resolvido; resposta de erro sem dados da empresa.
	t.Run("AC-17: acesso e erros opacos sem vazamento de dados", func(t *testing.T) {
		rec := expect(get(handler, "owner-a", "company_id=not-a-uuid"), 400, "VALIDATION_ERROR")
		_ = rec
		rec = expect(get(handler, "", "company_id="+companyA.String()), 401, "AUTHENTICATION_REQUIRED")
		_ = rec
		unknown := uuid.New()
		expect(get(handler, "owner-b", "company_id="+companyB.String()), 200, "")
		for _, company := range []uuid.UUID{unknown, otherCompany} {
			rec := expect(get(handler, "owner-a", "company_id="+company.String()), 404, "FINANCE_REFERENCE_NOT_FOUND")
			body := rec.Body.String()
			if strings.Contains(body, company.String()) || strings.Contains(body, "entries") || strings.Contains(body, "opening_balance") {
				t.Fatalf("404 expôs dados/estrutura da projeção: %s", body)
			}
		}
		// Escopo restrito: só A visível; B/desconhecida/outra tenant → 404.
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET finance_scope='restricted' WHERE tenant_id=$1 AND id=$2`, tenantID, result.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		restoreScope := func() {
			if _, err := admin.Exec(context.Background(), `UPDATE identity.app_user SET finance_scope='global' WHERE tenant_id=$1 AND id=$2`, tenantID, result.OwnerUserID); err != nil {
				t.Error(err)
			}
			if _, err := admin.Exec(context.Background(), `DELETE FROM identity.user_finance_company WHERE tenant_id=$1 AND user_id=$2`, tenantID, result.OwnerUserID); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(restoreScope)
		if _, err := admin.Exec(ctx, `INSERT INTO identity.user_finance_company (tenant_id,user_id,company_id) VALUES ($1,$2,$3)`, tenantID, result.OwnerUserID, companyA); err != nil {
			t.Fatal(err)
		}
		expect(get(handler, "owner-a", "company_id="+companyA.String()), 200, "")
		rec = expect(get(handler, "owner-a", "company_id="+companyB.String()), 404, "FINANCE_REFERENCE_NOT_FOUND")
		if strings.Contains(rec.Body.String(), companyB.String()) || strings.Contains(rec.Body.String(), "500000") {
			t.Fatalf("404 fora do escopo expôs dados: %s", rec.Body)
		}
		expect(get(handler, "owner-a", "company_id="+unknown.String()), 404, "FINANCE_REFERENCE_NOT_FOUND")
		restoreScope()

		// Restringe concessão financeira a A: global ativo em A com acesso
		// efetivo só em A pedindo B → 403 FINANCE_SCOPE_DENIED sem dados de B.
		rows, err := admin.Query(ctx, `UPDATE identity.group_permission SET company_id=$2
			WHERE tenant_id=$1 AND module_code='finance' AND action='read' AND company_id IS NULL RETURNING id`, tenantID, companyA)
		if err != nil {
			t.Fatal(err)
		}
		var grantIDs []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			grantIDs = append(grantIDs, id)
		}
		rows.Close()
		if len(grantIDs) == 0 {
			t.Fatal("sem concessões finance:read para restringir")
		}
		restoreGrants := func() {
			if _, err := admin.Exec(context.Background(), `UPDATE identity.group_permission SET company_id=NULL WHERE tenant_id=$1 AND id=ANY($2)`, tenantID, grantIDs); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(restoreGrants)
		rec = expect(get(handler, "owner-a", "company_id="+companyB.String()), 403, "FINANCE_SCOPE_DENIED")
		body := rec.Body.String()
		if strings.Contains(body, companyB.String()) || strings.Contains(body, "500000") || strings.Contains(body, "entries") || strings.Contains(body, "opening_balance") {
			t.Fatalf("403 expôs dados/metadados de B: %s", body)
		}
		expect(get(handler, "owner-a", "company_id="+companyA.String()), 200, "")
		restoreGrants()

		// Sem FinanceScope no contexto da rota o repositório falha fechado 503.
		expect(get(withoutScope, "owner-a", "company_id="+companyA.String()), 503, "FINANCE_SCOPE_UNAVAILABLE")
	})

	// AC-18/29/33: saldos legados acima do limite e aritmética verificada.
	t.Run("AC-18/29/33: limite seguro, overflow e legado > MAX sem corpo parcial", func(t *testing.T) {
		// Saldo legado > MAX (> Number.MAX_SAFE_INTEGER em centavos), sem data.
		legacyMissing := insertAccount(&companyA, tenantID, "Legado Acima Sem Data", "checking", "active", "90071992547410.00", "")
		for _, status := range []string{"active", "inactive"} {
			if status == "inactive" {
				if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=$1`, legacyMissing); err != nil {
					t.Fatal(err)
				}
				legacyMissing = insertAccount(&companyA, tenantID, "Legado Acima Futura", "cash", "inactive", "90071992547410.00", date(10))
			}
			rec := expect(get(handler, "owner-a", "company_id="+companyA.String()), 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
			body := rec.Body.String()
			for _, forbidden := range []string{"entries", "daily_balance", "bank_opening_balance_excluded", "opening_balance_cents", "closing_balance_cents", "bank_balance_available", legacyMissing.String(), "90071992547410", "9007199254741000"} {
				if strings.Contains(body, forbidden) {
					t.Fatalf("409 de legado acima do limite devolveu corpo parcial %q: %s", forbidden, body)
				}
			}
		}
		var stored string
		if err := admin.QueryRow(ctx, `SELECT opening_balance::text FROM finance.bank_account WHERE id=$1`, legacyMissing).Scan(&stored); err != nil || stored != "90071992547410.00" {
			t.Fatalf("saldo legado foi alterado: %q (%v)", stored, err)
		}
		if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=$1`, legacyMissing); err != nil {
			t.Fatal(err)
		}

		// Empresa C limpa para fronteiras de aritmética.
		maxReais := "9999999999999.99"
		// 0, 1 e MAX exatos; MAX no saldo inicial.
		a1 := insertAccount(&companyC, tenantID, "Um Centavo", "checking", "active", "0.01", date(0))
		rec := expect(get(handler, "owner-c", "company_id="+companyC.String()+"&horizon_days=2"), 200, "")
		var p projection
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.OpeningBalanceCents != 1 || p.ClosingBalanceCents != 1 {
			t.Fatalf("fronteira 1 centavo divergente: %+v", p)
		}
		if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=$1`, a1); err != nil {
			t.Fatal(err)
		}
		aMax := insertAccount(&companyC, tenantID, "MAX", "checking", "active", maxReais, date(0))
		rec = expect(get(handler, "owner-c", "company_id="+companyC.String()+"&horizon_days=2"), 200, "")
		var pMax projection
		if err := json.Unmarshal(rec.Body.Bytes(), &pMax); err != nil {
			t.Fatal(err)
		}
		if pMax.OpeningBalanceCents != finance.MaxFinanceAmountCents || pMax.ClosingBalanceCents != finance.MaxFinanceAmountCents {
			t.Fatalf("fronteira MAX divergente: %+v", pMax)
		}
		// MAX + MAX no saldo inicial → 409 sem corpo parcial.
		aMax2 := insertAccount(&companyC, tenantID, "MAX 2", "savings", "active", maxReais, date(0))
		rec = expect(get(handler, "owner-c", "company_id="+companyC.String()), 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
		for _, forbidden := range []string{"entries", "daily_balance", "bank_opening_balance_excluded", "opening_balance_cents", "closing_balance_cents", "bank_balance_available"} {
			if strings.Contains(rec.Body.String(), forbidden) {
				t.Fatalf("overflow de saldo inicial devolveu parcial %q: %s", forbidden, rec.Body)
			}
		}
		if _, err := admin.Exec(ctx, `DELETE FROM finance.bank_account WHERE id=ANY($1)`, []uuid.UUID{aMax, aMax2}); err != nil {
			t.Fatal(err)
		}

		// Lançamento MAX (fronteira) e saldo diário -MAX exatos; soma MAX+MAX
		// em lançamentos no mesmo dia → 409.
		insertEntry(companyC, "payable", maxReais, date(1))
		rec = expect(get(handler, "owner-c", "company_id="+companyC.String()+"&horizon_days=2"), 200, "")
		var pNeg projection
		if err := json.Unmarshal(rec.Body.Bytes(), &pNeg); err != nil {
			t.Fatal(err)
		}
		if pNeg.OpeningBalanceCents != 0 || pNeg.ClosingBalanceCents != -finance.MaxFinanceAmountCents {
			t.Fatalf("fronteira -MAX divergente: %+v", pNeg)
		}
		insertEntry(companyC, "payable", "0.01", date(1))
		expect(get(handler, "owner-c", "company_id="+companyC.String()+"&horizon_days=2"), 409, "FINANCE_AMOUNT_LIMIT_EXCEEDED")
	})
}
