package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashFlowProjectionHTTP cobre GET /v1/finance/cash-flow (FIN-03D #161,
// ADR 0058 §7) pela rota real: título é criado via POST /v1/finance/titles
// (lição da FIN-03C, o controle deve estar alcançável pela API), company_id
// vem do principal autenticado e nunca do corpo. Os demais fixtures (parcela,
// conta bancária, plano/ciclo, configuração de horizonte) não têm endpoint
// público ainda nesta fatia e são inseridos direto, como nos demais testes do
// módulo (cost_center_company_integration_test.go).
func TestCashFlowProjectionHTTP(t *testing.T) {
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

	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin161-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantID, companyA := result.TenantID, result.CompanyID
	subject := "finance-161-" + uuid.NewString()
	if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
		t.Fatal(err)
	}

	var companyB uuid.UUID
	if err := admin.QueryRow(ctx,
		`INSERT INTO identity.company (tenant_id, document, name, kind, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		tenantID, "cnpj-b-"+tenantID.String(), "Empresa B", "funeral", "active", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)).Scan(&companyB); err != nil {
		t.Fatalf("criar empresa B: %v", err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.user_company (tenant_id, user_id, company_id) VALUES ($1,$2,$3)`,
		tenantID, result.OwnerUserID, companyB); err != nil {
		t.Fatalf("vincular owner à empresa B: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only",
		}
		enable := []string{
			"ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only",
			"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		for _, statement := range []string{
			"DELETE FROM finance.cash_movement WHERE tenant_id = $1",
			"DELETE FROM finance.cash_session WHERE tenant_id = $1",
			"DELETE FROM finance.cash_point WHERE tenant_id = $1",
			"DELETE FROM finance.plan_cycle WHERE tenant_id = $1",
			"DELETE FROM finance.plan_contract WHERE tenant_id = $1",
			"DELETE FROM finance.installment WHERE tenant_id = $1",
			"DELETE FROM finance.title WHERE tenant_id = $1",
			"DELETE FROM finance.cash_flow_setting WHERE tenant_id = $1",
			"DELETE FROM finance.bank_account WHERE tenant_id = $1",
			"DELETE FROM audit.log WHERE tenant_id = $1",
			"DELETE FROM identity.user_company WHERE tenant_id = $1",
			"DELETE FROM identity.user_role WHERE tenant_id = $1",
			"DELETE FROM identity.role WHERE tenant_id = $1",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = $1",
			"DELETE FROM identity.user_group WHERE tenant_id = $1",
			"DELETE FROM identity.group_permission WHERE tenant_id = $1",
			"DELETE FROM identity.access_group WHERE tenant_id = $1",
			"DELETE FROM identity.app_user WHERE tenant_id = $1",
			"DELETE FROM identity.establishment WHERE tenant_id = $1",
			"DELETE FROM identity.company WHERE tenant_id = $1",
			"DELETE FROM identity.tenant WHERE id = $1",
		} {
			if _, err := admin.Exec(cleanupCtx, statement, tenantID); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
			}
		}
		for _, statement := range enable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	repo, err := finance.NewRepository(database, finance.WithCostCenterCompanyAccess(identities))
	if err != nil {
		t.Fatal(err)
	}

	tokenA := auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: tenantID, CompanyID: companyA}
	tokenB := auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: tenantID, CompanyID: companyB}
	tokens := map[string]auth.OIDCIdentity{"owner-a": tokenA, "owner-b": tokenB}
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

	// O horizonte do fluxo começa no dia civil de America/Sao_Paulo
	// (ADR 0058 §2.2). O fixture usa a mesma régua; com time.Now().UTC() o
	// teste divergiria da projeção entre 21:00 e 24:00 BRT.
	saoPaulo, locErr := time.LoadLocation("America/Sao_Paulo")
	if locErr != nil {
		t.Fatal(locErr)
	}
	localToday := time.Now().In(saoPaulo)
	today := time.Date(localToday.Year(), localToday.Month(), localToday.Day(), 0, 0, 0, 0, time.UTC)
	dateStr := func(d time.Time) string { return d.Format("2006-01-02") }

	createTitle := func(token, direction string, amountCents int64, dueDate time.Time) string {
		t.Helper()
		body := `{"direction":"` + direction + `","amount_cents":` + strconv.FormatInt(amountCents, 10) +
			`,"due_date":"` + dateStr(dueDate) + `","status":"open","origin":"sale"}`
		req := httptest.NewRequest(http.MethodPost, "/v1/finance/titles", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", "cashflow-title-"+uuid.NewString())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar título: status=%d body=%s", rec.Code, rec.Body)
		}
		var created struct {
			ID        string `json:"id"`
			CompanyID string `json:"company_id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
			t.Fatalf("título criado inválido: %s", rec.Body)
		}
		return created.ID
	}

	// Criação manual agora gera a parcela à vista automaticamente (ADR 0058):
	// não é mais preciso criar a parcela à parte depois do título.

	// Empresa A: um recebível atrasado (vence no dia 1 do horizonte), um
	// recebível e um pagável dentro do horizonte de 30 dias.
	createTitle("owner-a", "receivable", 10000, today.AddDate(0, 0, -5))
	createTitle("owner-a", "receivable", 5000, today.AddDate(0, 0, 10))
	createTitle("owner-a", "payable", 3000, today.AddDate(0, 0, 20))

	// Empresa B: título com valor bem maior, para provar que nunca soma na
	// projeção da empresa A (AC-19).
	createTitle("owner-b", "receivable", 999900, today.AddDate(0, 0, 5))

	// Saldo inicial de caixa da empresa A: bank_account.opening_balance (L8).
	if _, err := admin.Exec(ctx,
		`INSERT INTO finance.bank_account (tenant_id, company_id, name, kind, status, opening_balance, opening_balance_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		tenantID, companyA, "Conta A", "checking", "active", "200.00", dateStr(today.AddDate(0, 0, -1))); err != nil {
		t.Fatalf("criar conta bancária A: %v", err)
	}
	// Conta da empresa B com saldo não deve contar na projeção de A.
	if _, err := admin.Exec(ctx,
		`INSERT INTO finance.bank_account (tenant_id, company_id, name, kind, status, opening_balance, opening_balance_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		tenantID, companyB, "Conta B", "checking", "active", "500000.00", dateStr(today.AddDate(0, 0, -1))); err != nil {
		t.Fatalf("criar conta bancária B: %v", err)
	}

	// Ciclo de assinatura pendente dentro do horizonte soma; ciclo billed já
	// tem título gerado e não pode somar de novo (sem dupla contagem).
	var planContractID uuid.UUID
	if err := admin.QueryRow(ctx,
		`INSERT INTO finance.plan_contract (tenant_id, company_id, party_id, package_id, package_name, mode, amount, billing_day, start_date, status, idempotency_key)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		tenantID, companyA, uuid.New(), uuid.New(), "Plano Memorial", "subscription", "150.00", 10, dateStr(today.AddDate(0, -1, 0)), "active", "plan-"+uuid.NewString()).Scan(&planContractID); err != nil {
		t.Fatalf("criar plan_contract: %v", err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO finance.plan_cycle (tenant_id, plan_contract_id, competence, due_date, amount, status)
		 VALUES ($1,$2,$3,$4,$5,'pending')`,
		tenantID, planContractID, dateStr(today.AddDate(0, 0, 8)), dateStr(today.AddDate(0, 0, 8)), "75.00"); err != nil {
		t.Fatalf("criar ciclo pending: %v", err)
	}
	billedTitle := createTitle("owner-a", "receivable", 15000, today.AddDate(0, 0, 8))
	billedTitleID, _ := uuid.Parse(billedTitle)
	if _, err := admin.Exec(ctx,
		`INSERT INTO finance.plan_cycle (tenant_id, plan_contract_id, competence, due_date, amount, status, title_id)
		 VALUES ($1,$2,$3,$4,$5,'billed',$6)`,
		tenantID, planContractID, dateStr(today.AddDate(0, -1, 0)), dateStr(today.AddDate(0, -1, 0)), "150.00", billedTitleID); err != nil {
		t.Fatalf("criar ciclo billed: %v", err)
	}

	var categorized bool
	if err := admin.QueryRow(ctx, `SELECT t.category_id IS NOT NULL
 FROM finance.plan_cycle pc JOIN finance.title t ON t.tenant_id=pc.tenant_id AND t.id=pc.title_id
 WHERE pc.tenant_id=$1 AND pc.plan_contract_id=$2 AND pc.status='billed'`, tenantID, planContractID).Scan(&categorized); err != nil {
		t.Fatal(err)
	}
	if categorized {
		t.Fatal("título da fixture de ciclo faturado recebeu categoria sem solicitação")
	}

	// Horizonte configurado de 30 dias só para a empresa A (AC-19: nunca
	// herdado por outra empresa).
	if _, err := admin.Exec(ctx,
		`INSERT INTO finance.cash_flow_setting (tenant_id, company_id, horizon_days) VALUES ($1,$2,30)`,
		tenantID, companyA); err != nil {
		t.Fatalf("criar cash_flow_setting: %v", err)
	}

	get := func(token, query string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/cash-flow?"+query, nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}

	type entry struct {
		Date        string `json:"date"`
		Direction   string `json:"direction"`
		AmountCents int64  `json:"amount_cents"`
		Source      string `json:"source"`
		ReferenceID string `json:"reference_id"`
	}
	type projection struct {
		CompanyID            string  `json:"company_id"`
		HorizonDays          int     `json:"horizon_days"`
		StartDate            string  `json:"start_date"`
		OpeningBalanceCents  int64   `json:"opening_balance_cents"`
		BankBalanceAvailable bool    `json:"bank_balance_available"`
		Entries              []entry `json:"entries"`
		ClosingBalanceCents  int64   `json:"closing_balance_cents"`
	}

	t.Run("projeção da empresa A usa horizonte de 30 dias e inclui título atrasado no dia 1", func(t *testing.T) {
		status, body := get("owner-a", "company_id="+companyA.String())
		if status != http.StatusOK {
			t.Fatalf("status=%d body=%s", status, body)
		}
		var p projection
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		if p.HorizonDays != 30 {
			t.Fatalf("horizon_days esperado 30, veio %d", p.HorizonDays)
		}
		if p.OpeningBalanceCents != 20000 {
			t.Fatalf("opening_balance_cents esperado 20000 (só da empresa A), veio %d", p.OpeningBalanceCents)
		}
		if !p.BankBalanceAvailable {
			t.Fatalf("bank_balance_available deveria ser true nesta fatia")
		}
		var foundOverdue, foundPlanCycle, foundOtherCompany bool
		var sawBilledDouble bool
		for _, e := range p.Entries {
			if e.Source == "title_receivable" && e.AmountCents == 10000 {
				foundOverdue = true
				if e.Date != dateStr(today) {
					t.Fatalf("título atrasado deveria cair no dia 1 do horizonte (%s), veio %s", dateStr(today), e.Date)
				}
			}
			if e.Source == "plan_cycle" {
				foundPlanCycle = true
				if e.AmountCents != 7500 {
					t.Fatalf("ciclo pending deveria ter 7500 centavos, veio %d", e.AmountCents)
				}
			}
			if e.AmountCents == 999900 {
				foundOtherCompany = true
			}
			if e.Source == "title_receivable" && e.AmountCents == 15000 {
				sawBilledDouble = true
			}
		}
		if !foundOverdue {
			t.Fatalf("título atrasado ausente da projeção: %+v", p.Entries)
		}
		if !foundPlanCycle {
			t.Fatalf("ciclo pending ausente da projeção: %+v", p.Entries)
		}
		if foundOtherCompany {
			t.Fatalf("título da empresa B não deveria aparecer na projeção de A: %+v", p.Entries)
		}
		// O billed_title (15000) soma como title_receivable; o plan_cycle
		// billed correspondente não gera entrada própria (já representado
		// pelo título) — não pode haver DUAS entradas de 15000.
		titleFifteen, cycleFifteen := 0, 0
		for _, e := range p.Entries {
			if e.AmountCents == 15000 && e.Source == "title_receivable" {
				titleFifteen++
			}
			if e.AmountCents == 15000 && e.Source == "plan_cycle" {
				cycleFifteen++
			}
		}
		if titleFifteen != 1 || cycleFifteen != 0 {
			t.Fatalf("dupla contagem do ciclo faturado: title=%d cycle=%d (%+v)", titleFifteen, cycleFifteen, p.Entries)
		}
		_ = sawBilledDouble
	})

	// CAIXA-02 (dívida da FIN-03D): o saldo das sessões de caixa ABERTAS do
	// CNPJ entra no saldo inicial do horizonte, e título sem CNPJ não pode ser
	// somado à projeção de nenhuma empresa (balde "sem CNPJ", AC-19/§7).
	t.Run("CAIXA-02: saldo de sessão aberta entra no saldo inicial; sem CNPJ fica fora", func(t *testing.T) {
		ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantID), companyA))
		point, err := repo.CreateCashPoint(ctxA, finance.CashPoint{
			CompanyID: companyA, Code: "fluxo", Name: "Fluxo", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		userID := uuid.New()
		session, err := repo.OpenCashSession(ctxA, "cash-flow-open", finance.CashSession{
			UserID: userID, OpeningAmountCents: 12000, PointID: point.ID})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.RecordCashMovement(ctxA, "cash-flow-mov", finance.CashMovement{
			SessionID: session.ID, Kind: "in", AmountCents: 2000, Reason: "suprimento", ActorUserID: userID}); err != nil {
			t.Fatal(err)
		}
		// Título sem empresa (balde "sem CNPJ"): nunca entra na projeção de A.
		noCompanyCtx := testFinanceScope(db.WithTenant(ctx, tenantID))
		title, err := repo.CreateTitle(noCompanyCtx, finance.Title{
			Direction: "receivable", AmountCents: 777, DueDate: today, Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatal(err)
		}
		installment, err := repo.CreateInstallment(noCompanyCtx, finance.Installment{
			TitleID: title.ID, Number: 1, AmountCents: 777, DueDate: today, Status: "open"})
		if err != nil {
			t.Fatal(err)
		}

		status, body := get("owner-a", "company_id="+companyA.String())
		if status != http.StatusOK {
			t.Fatalf("status=%d body=%s", status, body)
		}
		var p projection
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		// 20000 das contas bancárias de A + 12000 de fundo + 2000 de suprimento.
		if p.OpeningBalanceCents != 34000 {
			t.Fatalf("opening_balance_cents esperado 34000 (banco + sessão aberta), veio %d", p.OpeningBalanceCents)
		}
		for _, e := range p.Entries {
			if e.ReferenceID == installment.ID.String() {
				t.Fatalf("título sem CNPJ não pode aparecer na projeção de uma empresa: %+v", e)
			}
			if e.Source == "title_receivable" && e.AmountCents == 777 {
				t.Fatalf("valor do título sem CNPJ vazou para a projeção: %+v", e)
			}
		}
	})

	t.Run("projeção da empresa B usa horizonte default de 90 dias", func(t *testing.T) {
		status, body := get("owner-a", "company_id="+companyB.String())
		if status != http.StatusOK {
			t.Fatalf("status=%d body=%s", status, body)
		}
		var p projection
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		if p.HorizonDays != 90 {
			t.Fatalf("horizon_days esperado 90 (default, sem config), veio %d", p.HorizonDays)
		}
		if p.OpeningBalanceCents != 50000000 {
			t.Fatalf("opening_balance_cents esperado 50000000, veio %d", p.OpeningBalanceCents)
		}
	})

	t.Run("horizon_days explícito fora do intervalo 1..365 devolve 400", func(t *testing.T) {
		status, body := get("owner-a", "company_id="+companyA.String()+"&horizon_days=400")
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("status=%d body=%s", status, body)
		}
	})

	t.Run("company_id ausente devolve 400", func(t *testing.T) {
		status, body := get("owner-a", "")
		if status != http.StatusBadRequest || !strings.Contains(string(body), "VALIDATION_ERROR") {
			t.Fatalf("status=%d body=%s", status, body)
		}
	})

	t.Run("somente leitura: repetir a consulta não grava nada e devolve o mesmo resultado (AC-20)", func(t *testing.T) {
		var before int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.cash_flow_setting WHERE tenant_id=$1`, tenantID).Scan(&before); err != nil {
			t.Fatal(err)
		}
		status1, body1 := get("owner-a", "company_id="+companyA.String())
		status2, body2 := get("owner-a", "company_id="+companyA.String())
		if status1 != http.StatusOK || status2 != http.StatusOK {
			t.Fatalf("status1=%d status2=%d", status1, status2)
		}
		if string(body1) != string(body2) {
			t.Fatalf("repetir a consulta devolveu resultados diferentes:\n%s\n%s", body1, body2)
		}
		var after int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.cash_flow_setting WHERE tenant_id=$1`, tenantID).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Fatalf("consulta de projeção não deveria gravar linhas: antes=%d depois=%d", before, after)
		}
	})
}
