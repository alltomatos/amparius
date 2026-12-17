package finance_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceReadRoutes_FINReads exercita as duas leituras novas da fatia de
// rotas financeiras contra Postgres real como amparius_app (RLS ativa):
// tetos vigentes pela data de competência (expirado fora, vigente dentro,
// escopo empresa antes do tenant, outro tenant vazio) e histórico de baixas
// por título (ordem paid_at,id, limit/offset, título sem baixas vazio e
// isolamento entre tenants).
func TestFinanceReadRoutes_FINReads(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database)
	if err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			id, "FINREAD "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	newCompany := func(tenant uuid.UUID, label string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := adminPool.QueryRow(ctx, `
			INSERT INTO identity.company (tenant_id, document, name, kind, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			tenant, "cnpj-"+label+"-"+uuid.NewString(), "FINREAD "+label, "funeral", "active").Scan(&id); err != nil {
			t.Fatalf("criar empresa %s: %v", label, err)
		}
		return id
	}
	companyA := newCompany(tenantA, "A")
	companyA2 := newCompany(tenantA, "A2")
	companyB := newCompany(tenantB, "B")

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			ids := []uuid.UUID{tenantA, tenantB}
			for _, statement := range []string{
				"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
				"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
				"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
				"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			for _, statement := range []string{
				"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment_threshold WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, ids)
			}
			for _, statement := range []string{
				"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
				"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
				"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
				"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
			} {
				if cleanupErr != nil {
					break
				}
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			if cleanupErr == nil {
				cleanupErr = tx.Commit(cleanupCtx)
			}
		}
		if cleanupErr != nil {
			t.Errorf("cleanup FIN read routes: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))
	onDate := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

	// --- Tetos vigentes ---------------------------------------------------
	expiredTo := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := repository.CreatePaymentThreshold(ctxA, uuid.Nil, 100000,
		time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), &expiredTo); err != nil {
		t.Fatalf("criar teto expirado: %v", err)
	}
	tenantWide, err := repository.CreatePaymentThreshold(ctxA, uuid.Nil, 500000,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("criar teto do tenant: %v", err)
	}
	companyThreshold, err := repository.CreatePaymentThreshold(ctxA, companyA, 200000,
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("criar teto da empresa A: %v", err)
	}
	otherCompanyThreshold, err := repository.CreatePaymentThreshold(ctxA, companyA2, 300000,
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatalf("criar teto da empresa A2: %v", err)
	}

	thresholds, err := repository.ListPaymentThresholds(ctxA, companyA, onDate)
	if err != nil {
		t.Fatalf("listar tetos da empresa A: %v", err)
	}
	if len(thresholds) != 2 {
		t.Fatalf("empresa A deveria ver 2 tetos vigentes (empresa + tenant), viu %d: %+v", len(thresholds), thresholds)
	}
	if thresholds[0].ID != companyThreshold.ID || thresholds[0].AmountCents != 200000 {
		t.Fatalf("primeiro teto deveria ser o da empresa A: %+v", thresholds[0])
	}
	if thresholds[1].ID != tenantWide.ID || thresholds[1].AmountCents != 500000 {
		t.Fatalf("segundo teto deveria ser o do tenant: %+v", thresholds[1])
	}
	for _, item := range thresholds {
		if item.ID == otherCompanyThreshold.ID {
			t.Fatalf("teto de outra empresa do mesmo tenant não deveria aparecer: %+v", item)
		}
		if item.AmountCents == 100000 {
			t.Fatalf("teto vencido não deveria aparecer: %+v", item)
		}
	}
	otherTenant, err := repository.ListPaymentThresholds(ctxB, companyB, onDate)
	if err != nil {
		t.Fatalf("listar tetos do tenant B: %v", err)
	}
	if len(otherTenant) != 0 {
		t.Fatalf("tenant B não deveria ver tetos do tenant A: %+v", otherTenant)
	}

	// --- Histórico de baixas por título ----------------------------------
	newTitle := func(amountCents int64) finance.Title {
		t.Helper()
		title, err := repository.CreateTitle(ctxA, finance.Title{
			Direction: "receivable", AmountCents: amountCents,
			DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título: %v", err)
		}
		return title
	}
	newInstallment := func(titleID uuid.UUID, number int, amountCents int64) finance.Installment {
		t.Helper()
		installment, err := repository.CreateInstallment(ctxA, finance.Installment{
			TitleID: titleID, Number: number, AmountCents: amountCents,
			DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela: %v", err)
		}
		return installment
	}

	settledTitle := newTitle(200000)
	firstInstallment := newInstallment(settledTitle.ID, 1, 100000)
	secondInstallment := newInstallment(settledTitle.ID, 2, 100000)
	_, firstSettlement, err := repository.SettleInstallment(ctxA, "read-settle-1", firstInstallment.ID, 100000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixar primeira parcela: %v", err)
	}
	_, secondSettlement, err := repository.SettleInstallment(ctxA, "read-settle-2", secondInstallment.ID, 100000,
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixar segunda parcela: %v", err)
	}

	history, err := repository.ListTitleSettlements(ctxA, settledTitle.ID, 0, 0)
	if err != nil {
		t.Fatalf("listar baixas do título: %v", err)
	}
	if len(history) != 2 || history[0].ID != firstSettlement.ID || history[1].ID != secondSettlement.ID {
		t.Fatalf("histórico deveria vir em paid_at,id: %+v", history)
	}
	page, err := repository.ListTitleSettlements(ctxA, settledTitle.ID, 1, 0)
	if err != nil || len(page) != 1 || page[0].ID != firstSettlement.ID {
		t.Fatalf("primeira página limit=1 offset=0: %+v (%v)", page, err)
	}
	page, err = repository.ListTitleSettlements(ctxA, settledTitle.ID, 1, 1)
	if err != nil || len(page) != 1 || page[0].ID != secondSettlement.ID {
		t.Fatalf("segunda página limit=1 offset=1: %+v (%v)", page, err)
	}
	page, err = repository.ListTitleSettlements(ctxA, settledTitle.ID, 1, 2)
	if err != nil || len(page) != 0 {
		t.Fatalf("página além do fim deveria vir vazia: %+v (%v)", page, err)
	}

	emptyTitle := newTitle(50000)
	emptyHistory, err := repository.ListTitleSettlements(ctxA, emptyTitle.ID, 0, 0)
	if err != nil || len(emptyHistory) != 0 {
		t.Fatalf("título sem baixas deveria devolver lista vazia: %+v (%v)", emptyHistory, err)
	}

	crossHistory, err := repository.ListTitleSettlements(ctxB, settledTitle.ID, 0, 0)
	if err != nil || len(crossHistory) != 0 {
		t.Fatalf("tenant B não deveria ver baixas do tenant A: %+v (%v)", crossHistory, err)
	}

	// Sanidade: a baixa tem composição coerente lida pelo histórico.
	if history[0].PaymentAmountCents != 100000 || history[0].PrincipalPaidCents != 100000 ||
		history[0].PrincipalAfterCents != 0 || history[0].TotalDueCents != 100000 {
		t.Fatalf("composição inesperada da primeira baixa: %+v", history[0])
	}

	// --- FIN-SETTLE-FIELDS: campos do payment no histórico (method, --------
	// reference, bank_account_id, cash_session_id), nulos quando ausentes. ---
	var bankAccountID uuid.UUID
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO finance.bank_account (tenant_id, company_id, name, kind, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, tenantA, companyA, "Conta FINREAD", "checking", "active").Scan(&bankAccountID)
	}); err != nil {
		t.Fatalf("criar conta bancária: %v", err)
	}
	var cashPointID, cashSessionID uuid.UUID
	ctxACompany := testFinanceScope(db.WithCompany(ctxA, companyA))
	if err := database.WithTenantTx(ctxACompany, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, tenantA, companyA, "finread", "Ponto FINREAD", "active").Scan(&cashPointID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO finance.cash_session (tenant_id, point_id, opening_amount, status)
			VALUES ($1, $2, $3, $4) RETURNING id`, tenantA, cashPointID, 0, "open").Scan(&cashSessionID)
	}); err != nil {
		t.Fatalf("abrir sessão de caixa: %v", err)
	}

	// #274: título com empresa + conta bancária da mesma empresa (título
	// legado sem empresa não vincula conta em escrita nova).
	fieldsTitle, err := repository.CreateTitle(ctxA, finance.Title{
		Direction: "receivable", AmountCents: 200000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual", CompanyID: companyA})
	if err != nil {
		t.Fatalf("criar título com empresa: %v", err)
	}
	electronicInstallment := newInstallment(fieldsTitle.ID, 1, 100000)
	cashInstallment := newInstallment(fieldsTitle.ID, 2, 100000)

	_, electronicSettlement, err := repository.SettleInstallment(ctxA, "read-settle-fields-electronic", electronicInstallment.ID, 100000,
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), "pix", "NSU-123", bankAccountID, uuid.Nil)
	if err != nil {
		t.Fatalf("baixar parcela com conta bancária: %v", err)
	}
	_, cashSettlement, err := repository.SettleInstallment(ctxA, "read-settle-fields-cash", cashInstallment.ID, 100000,
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, cashSessionID)
	if err != nil {
		t.Fatalf("baixar parcela com sessão de caixa: %v", err)
	}

	fieldsHistory, err := repository.ListTitleSettlements(ctxA, fieldsTitle.ID, 0, 0)
	if err != nil {
		t.Fatalf("listar baixas do título com campos do payment: %v", err)
	}
	if len(fieldsHistory) != 2 {
		t.Fatalf("esperava 2 baixas no histórico de campos: %+v", fieldsHistory)
	}
	byID := map[uuid.UUID]finance.Settlement{fieldsHistory[0].ID: fieldsHistory[0], fieldsHistory[1].ID: fieldsHistory[1]}
	electronic, ok := byID[electronicSettlement.ID]
	if !ok {
		t.Fatalf("baixa eletrônica ausente do histórico: %+v", fieldsHistory)
	}
	if electronic.Method != "pix" || electronic.Reference != "NSU-123" || electronic.BankAccountID != bankAccountID || electronic.CashSessionID != uuid.Nil {
		t.Fatalf("baixa eletrônica deveria trazer method/reference/bank_account_id do payment: %+v", electronic)
	}
	cash, ok := byID[cashSettlement.ID]
	if !ok {
		t.Fatalf("baixa em dinheiro ausente do histórico: %+v", fieldsHistory)
	}
	if cash.Method != "cash" || cash.Reference != "" || cash.BankAccountID != uuid.Nil || cash.CashSessionID != cashSessionID {
		t.Fatalf("baixa em dinheiro deveria trazer method/cash_session_id do payment, sem conta: %+v", cash)
	}

	// Contrato antigo preservado: a composição do settlement continua igual,
	// independente dos campos novos do payment.
	if electronic.PaymentAmountCents != 100000 || electronic.PrincipalPaidCents != 100000 {
		t.Fatalf("contrato antigo da composição não deveria mudar: %+v", electronic)
	}
}
