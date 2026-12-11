package finance_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/party"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRepositoryFinanceTenantIsolationAndPaymentBalance(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; teste Finance não criará dados sem cleanup administrativo")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	financeTables := []string{
		"account", "cost_center", "bank_account", "title", "installment",
		"payment", "cash_session", "cash_movement", "ledger_entry",
	}
	var bypass bool
	var role string
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa usar amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}
	var hasFinanceUsage bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT has_schema_privilege(current_user, 'finance', 'USAGE')`).Scan(&hasFinanceUsage)
	}); err != nil {
		t.Fatal(err)
	}
	if !hasFinanceUsage {
		t.Fatal("amparius_app deve ter USAGE no schema finance")
	}
	for _, table := range financeTables {
		var canSelect, canInsert, canUpdate, canDelete bool
		if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT has_table_privilege(current_user, $1, 'SELECT'),
				       has_table_privilege(current_user, $1, 'INSERT'),
				       has_table_privilege(current_user, $1, 'UPDATE'),
				       has_table_privilege(current_user, $1, 'DELETE')`, "finance."+table).
				Scan(&canSelect, &canInsert, &canUpdate, &canDelete)
		}); err != nil {
			t.Fatalf("privilégios finance.%s: %v", table, err)
		}
		wantUpdate := table == "installment"
		if !canSelect || !canInsert || canUpdate != wantUpdate || canDelete {
			t.Fatalf("grants inesperados em finance.%s: select=%v insert=%v update=%v delete=%v", table, canSelect, canInsert, canUpdate, canDelete)
		}
	}
	repository, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	for _, column := range []struct {
		table string
		name  string
	}{
		{"title", "amount"},
		{"installment", "amount"},
		{"payment", "amount"},
		{"cash_session", "opening_amount"},
		{"cash_movement", "amount"},
		{"ledger_entry", "debit"},
		{"ledger_entry", "credit"},
	} {
		var dataType string
		var precision, scale int
		err := adminPool.QueryRow(ctx, `
			SELECT data_type, numeric_precision, numeric_scale
			FROM information_schema.columns
			WHERE table_schema = 'finance' AND table_name = $1 AND column_name = $2`, column.table, column.name).
			Scan(&dataType, &precision, &scale)
		if err != nil {
			t.Fatalf("metadado monetario finance.%s.%s: %v", column.table, column.name, err)
		}
		if dataType != "numeric" || precision != 18 || scale != 2 {
			t.Fatalf("finance.%s.%s = %s(%d,%d), esperado NUMERIC(18,2)", column.table, column.name, dataType, precision, scale)
		}
	}
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			tenantIDs := []uuid.UUID{tenantA, tenantB}
			for _, statement := range []string{
				"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
				"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_session_count DISABLE TRIGGER cash_session_count_history_preserve",
				"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
				"ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only",
				"ALTER TABLE finance.ledger_entry DISABLE TRIGGER ledger_entry_append_only",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			for _, statement := range []string{
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.ledger_entry WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cost_center WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.account WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, tenantIDs)
			}
			for _, statement := range []string{
				"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
				"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_session_count ENABLE TRIGGER cash_session_count_history_preserve",
				"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
				"ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only",
				"ALTER TABLE finance.ledger_entry ENABLE TRIGGER ledger_entry_append_only",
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
			t.Errorf("cleanup administrativo dos tenants Finance: %v", cleanupErr)
			return
		}
		var remaining int
		if err := adminPool.QueryRow(cleanupCtx, `SELECT count(*) FROM identity.tenant WHERE id = ANY($1::uuid[])`, []uuid.UUID{tenantA, tenantB}).Scan(&remaining); err != nil {
			t.Errorf("confirmar cleanup Finance: %v", err)
		} else if remaining != 0 {
			t.Errorf("cleanup Finance deixou %d tenant(s) residuais", remaining)
		}
	})
	// amparius_app s? tem GRANT SELECT em identity.tenant/identity.company
	// (migration 0009): os fixtures usam o pool admin, como em
	// cash_session_http_test.go.
	createTenant := func(tenantID uuid.UUID) {
		_, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`, tenantID, "Finance "+tenantID.String(), "doc-"+tenantID.String(), "economic_group", "active")
		if err != nil {
			t.Fatal(err)
		}
	}
	createTenant(tenantA)
	createTenant(tenantB)
	var companyA uuid.UUID
	if err := adminPool.QueryRow(ctx, `
			INSERT INTO identity.company (tenant_id, document, name, kind, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tenantA, "cnpj-fin-"+tenantA.String(), "Finance Empresa", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatalf("criar empresa do tenant A: %v", err)
	}
	ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantA), companyA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))
	var costCenterID, bankAccountID uuid.UUID
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, tenantA, companyA, "CC-001", "Operacao", "active").Scan(&costCenterID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO finance.bank_account (tenant_id, name, kind, status)
			VALUES ($1, $2, $3, $4) RETURNING id`, tenantA, "Conta principal", "checking", "active").Scan(&bankAccountID)
	}); err != nil {
		t.Fatalf("criar centro de custo e conta bancaria: %v", err)
	}
	if costCenterID == uuid.Nil || bankAccountID == uuid.Nil {
		t.Fatal("finance.cost_center e finance.bank_account devem gerar IDs")
	}
	account, err := repository.CreateAccount(ctxA, finance.Account{Code: "1.1", Name: "Caixa", Type: "asset", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.GetAccountByID(ctxA, account.ID); err != nil {
		t.Fatalf("conta Create/GetByID: %v", err)
	}
	if _, err := repository.GetAccountByID(ctxB, account.ID); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("isolamento esperado ErrNotFound, recebido %v", err)
	}
	title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 10000, DueDate: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.GetTitleByID(ctxA, title.ID); err != nil {
		t.Fatalf("título Create/GetByID: %v", err)
	}
	installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1, AmountCents: 10000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.CreatePayment(ctxA, finance.Payment{InstallmentID: installment.ID, BankAccountID: bankAccountID, AmountCents: 6000, Method: "pix"}); err != nil {
		t.Fatal(err)
	}
	replayed, err := repository.CreatePaymentIdempotent(ctxA, "payment-replay-001", finance.Payment{InstallmentID: installment.ID, BankAccountID: bankAccountID, AmountCents: 1000, Method: "pix"})
	if err != nil {
		t.Fatal(err)
	}
	replayedAgain, err := repository.CreatePaymentIdempotent(ctxA, "payment-replay-001", finance.Payment{InstallmentID: installment.ID, AmountCents: 1000, Method: "pix"})
	if err != nil || replayedAgain.ID != replayed.ID || replayedAgain.AmountCents != replayed.AmountCents {
		t.Fatalf("replay de pagamento duplicou ou alterou o registro: first=%+v again=%+v err=%v", replayed, replayedAgain, err)
	}
	if _, err := repository.CreatePayment(ctxA, finance.Payment{InstallmentID: installment.ID, AmountCents: 5000, Method: "pix"}); err == nil {
		t.Fatal("pagamento acima do saldo deveria falhar")
	}
	if rows, err := repository.ListTitles(ctxB, 10); err != nil || len(rows) != 0 {
		t.Fatalf("listagem isolada: rows=%d err=%v", len(rows), err)
	}
	cashOpener, cashOther := uuid.New(), uuid.New()
	cashSession, err := repository.CreateCashSession(ctxA, finance.CashSession{UserID: cashOpener, OpeningAmountCents: 10000, Status: "open"})
	if err != nil {
		t.Fatalf("criar sessao de caixa: %v", err)
	}
	if _, err := repository.CreateCashMovementIdempotent(ctxA, "cash-replay-001", finance.CashMovement{SessionID: cashSession.ID, Kind: "in", AmountCents: 1000, Reason: "suprimento", ActorUserID: cashOpener}); err != nil {
		t.Fatalf("criar movimento de caixa: %v", err)
	}
	cashAgain, err := repository.CreateCashMovementIdempotent(ctxA, "cash-replay-001", finance.CashMovement{SessionID: cashSession.ID, Kind: "in", AmountCents: 900, Reason: "alterado", ActorUserID: cashOpener})
	if err != nil || cashAgain.AmountCents != 1000 || cashAgain.Reason != "suprimento" {
		t.Fatalf("replay de caixa duplicou ou alterou o registro: %+v err=%v", cashAgain, err)
	}
	if _, err := repository.CreateCashMovementIdempotent(ctxA, "cash-replay-002", finance.CashMovement{SessionID: cashSession.ID, Kind: "in", AmountCents: 500, Reason: "suprimento", ActorUserID: cashOther}); !errors.Is(err, finance.ErrCashSessionNotOpener) {
		t.Fatalf("caminho não estrito deveria rejeitar movimento de quem não abriu a sessão, recebido: %v", err)
	}
	if _, err := repository.CreateLedgerEntry(ctxA, finance.LedgerEntry{AccountID: account.ID, Competence: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), DebitCents: 10000, Source: "test"}); err != nil {
		t.Fatalf("criar debito no ledger: %v", err)
	}
	if _, err := repository.CreateLedgerEntry(ctxA, finance.LedgerEntry{AccountID: account.ID, Competence: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), CreditCents: 10000, Source: "test"}); err != nil {
		t.Fatalf("criar credito no ledger: %v", err)
	}
	ledgerRows, err := repository.ListLedgerEntries(ctxA, account.ID, 10)
	if err != nil || len(ledgerRows) != 2 {
		t.Fatalf("ledger balanceado: rows=%d err=%v", len(ledgerRows), err)
	}
	var debitTotal, creditTotal int64
	for _, row := range ledgerRows {
		debitTotal += row.DebitCents
		creditTotal += row.CreditCents
	}
	if debitTotal != creditTotal {
		t.Fatalf("ledger desequilibrado: debito=%d credito=%d", debitTotal, creditTotal)
	}

	// O RLS deve esconder as linhas de todas as tabelas, nao apenas das
	// operacoes expostas pelo repositorio.
	for _, table := range financeTables {
		var count int
		if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM finance."+table).Scan(&count)
		}); err != nil {
			t.Fatalf("consultar RLS em finance.%s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("RLS vazou %d linha(s) de finance.%s para tenant B", count, table)
		}
	}

	// Duas baixas concorrentes nao podem consumir o mesmo saldo.
	titleConcurrent, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 10000, DueDate: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installmentConcurrent, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: titleConcurrent.ID, Number: 1, AmountCents: 10000, DueDate: titleConcurrent.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := repository.CreatePayment(ctxA, finance.Payment{InstallmentID: installmentConcurrent.ID, AmountCents: 6000, Method: "pix"})
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes := 0
	failures := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("sobrepagamento concorrente: sucessos=%d falhas=%d", successes, failures)
	}

	// O papel da aplicacao nao pode mutar registros protegidos. Os triggers
	// tambem sao exercitados com a conexao administrativa, que tem privilegio
	// para chegar ao trigger e nao apenas falhar por falta de grant.
	for _, mutation := range []struct {
		name  string
		query string
		args  []any
	}{
		{"payment update", "UPDATE finance.payment SET reference = 'blocked' WHERE id = $1", []any{uuid.Nil}},
		{"cash movement delete", "DELETE FROM finance.cash_movement WHERE id = $1", []any{uuid.Nil}},
		{"ledger delete", "DELETE FROM finance.ledger_entry WHERE id = $1 AND competence = $2", []any{uuid.Nil, time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}},
		{"title delete", "DELETE FROM finance.title WHERE id = $1", []any{uuid.Nil}},
		{"installment delete", "DELETE FROM finance.installment WHERE id = $1", []any{uuid.Nil}},
		{"cash session delete", "DELETE FROM finance.cash_session WHERE id = $1", []any{uuid.Nil}},
	} {
		if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, mutation.query, mutation.args...)
			return err
		}); err == nil {
			t.Fatalf("mutacao %s deveria ser recusada pelo papel da aplicacao", mutation.name)
		}
	}

	for _, mutation := range []struct {
		name  string
		query string
		args  []any
	}{
		{"payment trigger", "UPDATE finance.payment SET reference = 'blocked' WHERE tenant_id = $1 AND id = (SELECT id FROM finance.payment WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
		{"cash movement trigger", "DELETE FROM finance.cash_movement WHERE tenant_id = $1 AND id = (SELECT id FROM finance.cash_movement WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
		{"ledger trigger", "DELETE FROM finance.ledger_entry WHERE tenant_id = $1 AND id = (SELECT id FROM finance.ledger_entry WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
		{"title trigger", "DELETE FROM finance.title WHERE tenant_id = $1 AND id = (SELECT id FROM finance.title WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
		{"installment trigger", "DELETE FROM finance.installment WHERE tenant_id = $1 AND id = (SELECT id FROM finance.installment WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
		{"cash session trigger", "DELETE FROM finance.cash_session WHERE tenant_id = $1 AND id = (SELECT id FROM finance.cash_session WHERE tenant_id = $1 LIMIT 1)", []any{tenantA}},
	} {
		tx, err := adminPool.Begin(ctx)
		if err != nil {
			t.Fatalf("iniciar teste de %s: %v", mutation.name, err)
		}
		_, execErr := tx.Exec(ctx, mutation.query, mutation.args...)
		_ = tx.Rollback(ctx)
		if execErr == nil {
			t.Fatalf("trigger %s deveria recusar a mutacao", mutation.name)
		}
	}
}

func TestRepositoryFinanceTitlePartyNameTenantIsolation(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; teste Finance não criará dados sem cleanup administrativo")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	partyRepository, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database, finance.WithPartyNameResolver(partyRepository), finance.WithPartyExistenceResolver(partyRepository))
	if err != nil {
		t.Fatal(err)
	}
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			tenantIDs := []uuid.UUID{tenantA, tenantB}
			if _, cleanupErr = tx.Exec(cleanupCtx, "ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve"); cleanupErr == nil {
				for _, statement := range []string{
					"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
					"DELETE FROM party.party WHERE tenant_id = ANY($1::uuid[])",
					"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
				} {
					if cleanupErr != nil {
						break
					}
					_, cleanupErr = tx.Exec(cleanupCtx, statement, tenantIDs)
				}
			}
			if cleanupErr == nil {
				_, cleanupErr = tx.Exec(cleanupCtx, "ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve")
			}
			if cleanupErr == nil {
				cleanupErr = tx.Commit(cleanupCtx)
			}
		}
		if cleanupErr != nil {
			t.Errorf("cleanup administrativo de party_name: %v", cleanupErr)
		}
	})
	// identity.tenant só aceita INSERT da conexão administrativa/dona do
	// schema (amparius_app não tem esse grant, por desenho): a preparação do
	// teste usa adminPool aqui, como os testes de identidade já fazem; as
	// asserções continuam rodando como amparius_app para preservar a prova
	// de RLS.
	createTenant := func(tenantID uuid.UUID) {
		_, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`, tenantID, "Finance Party "+tenantID.String(), "doc-party-"+tenantID.String(), "economic_group", "active")
		if err != nil {
			t.Fatal(err)
		}
	}
	createTenant(tenantA)
	createTenant(tenantB)
	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))

	// Parte resolvida: título do tenant A com party_id de uma parte do
	// próprio tenant A deve trazer party_name preenchido.
	partyA := uuid.New()
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person','Cliente Tenant A','active')`, partyA, tenantA)
		return err
	}); err != nil {
		t.Fatalf("criar parte do tenant A: %v", err)
	}
	titleResolved, err := repository.CreateTitle(ctxA, finance.Title{PartyID: partyA, Direction: "receivable", AmountCents: 5000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título com parte resolvida: %v", err)
	}

	// Parte ausente: party_id nulo deve resultar em party_name vazio ("" →
	// null no JSON), nunca erro.
	titleNoParty, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 3000, DueDate: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título sem parte: %v", err)
	}

	// Vazamento entre tenants: título do tenant A referenciando o id de uma
	// parte que só existe no tenant B nunca deve resolver o nome dessa
	// parte — nem pelo join (predicado de tenant), nem pela RLS de
	// party.party caso o predicado falhasse.
	partyB := uuid.New()
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person','Cliente Tenant B','active')`, partyB, tenantB)
		return err
	}); err != nil {
		t.Fatalf("criar parte do tenant B: %v", err)
	}
	// #264: a criação valida a contraparte no tenant do contexto e recusa a
	// parte de outro tenant como referência inexistente. O dado legado com
	// esse vínculo é inserido pelo papel administrativo para provar que a
	// leitura continua sem resolver nome de outro tenant.
	if _, err := repository.CreateTitle(ctxA, finance.Title{PartyID: partyB, Direction: "receivable", AmountCents: 7000, DueDate: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"}); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("criar título com party_id de outro tenant deveria ser ErrNotFound, obteve %v", err)
	}
	titleCrossTenantID := uuid.New()
	if _, err := adminPool.Exec(ctx, `
		INSERT INTO finance.title (id,tenant_id,party_id,direction,amount,due_date,status,origin)
		VALUES ($1,$2,$3,'receivable',70.00,'2026-12-03','open','manual')`,
		titleCrossTenantID, tenantA, partyB); err != nil {
		t.Fatalf("inserir título legado cross-tenant: %v", err)
	}

	rows, _, err := repository.ListTitlePage(ctxA, finance.TitleListFilter{Limit: 100})
	if err != nil {
		t.Fatalf("listar títulos do tenant A: %v", err)
	}
	byID := map[uuid.UUID]finance.Title{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	resolved, ok := byID[titleResolved.ID]
	if !ok || resolved.PartyName != "Cliente Tenant A" {
		t.Fatalf("party_name deveria resolver 'Cliente Tenant A', obtido %+v ok=%v", resolved, ok)
	}
	noParty, ok := byID[titleNoParty.ID]
	if !ok || noParty.PartyName != "" {
		t.Fatalf("party_name deveria ficar vazio sem party_id, obtido %q ok=%v", noParty.PartyName, ok)
	}
	crossTenant, ok := byID[titleCrossTenantID]
	if !ok || crossTenant.PartyName != "" {
		t.Fatalf("party_name nunca deveria resolver parte de outro tenant, obtido %q ok=%v", crossTenant.PartyName, ok)
	}
}

func TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; teste Finance não criará dados sem cleanup administrativo")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	partyRepository, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database, finance.WithPartyNameResolver(partyRepository), finance.WithPartyExistenceResolver(partyRepository))
	if err != nil {
		t.Fatal(err)
	}
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			tenantIDs := []uuid.UUID{tenantA, tenantB}
			if _, cleanupErr = tx.Exec(cleanupCtx, "ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve"); cleanupErr == nil {
				for _, statement := range []string{
					"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
					"DELETE FROM party.party WHERE tenant_id = ANY($1::uuid[])",
					"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
				} {
					if cleanupErr != nil {
						break
					}
					_, cleanupErr = tx.Exec(cleanupCtx, statement, tenantIDs)
				}
			}
			if cleanupErr == nil {
				_, cleanupErr = tx.Exec(cleanupCtx, "ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve")
			}
			if cleanupErr == nil {
				cleanupErr = tx.Commit(cleanupCtx)
			}
		}
		if cleanupErr != nil {
			t.Errorf("cleanup administrativo de party_name (detalhe): %v", cleanupErr)
		}
	})
	// identity.tenant só aceita INSERT da conexão administrativa/dona do
	// schema (amparius_app não tem esse grant, por desenho): a preparação do
	// teste usa adminPool aqui, como os testes de identidade já fazem; as
	// asserções continuam rodando como amparius_app para preservar a prova
	// de RLS.
	createTenant := func(tenantID uuid.UUID) {
		_, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`, tenantID, "Finance Party Detail "+tenantID.String(), "doc-party-detail-"+tenantID.String(), "economic_group", "active")
		if err != nil {
			t.Fatal(err)
		}
	}
	createTenant(tenantA)
	createTenant(tenantB)
	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))

	// Parte resolvida: GetTitleByID deve trazer o mesmo party_name que a
	// listagem traria para o mesmo título.
	partyA := uuid.New()
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person','Cliente Tenant A','active')`, partyA, tenantA)
		return err
	}); err != nil {
		t.Fatalf("criar parte do tenant A: %v", err)
	}
	titleResolved, err := repository.CreateTitle(ctxA, finance.Title{PartyID: partyA, Direction: "receivable", AmountCents: 5000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título com parte resolvida: %v", err)
	}

	// Parte ausente: sem party_id, o detalhe deve trazer party_name vazio
	// (serializado como null pelo HTTP handler).
	titleNoParty, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 3000, DueDate: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título sem parte: %v", err)
	}

	// Vazamento entre tenants: título do tenant A referenciando o id de uma
	// parte que só existe no tenant B nunca deve resolver o nome dessa
	// parte no detalhe, assim como na listagem.
	partyB := uuid.New()
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person','Cliente Tenant B','active')`, partyB, tenantB)
		return err
	}); err != nil {
		t.Fatalf("criar parte do tenant B: %v", err)
	}
	// #264: a criação recusa a contraparte de outro tenant; o vínculo legado
	// é inserido pelo papel administrativo para provar que a leitura não
	// resolve nome fora do tenant.
	if _, err := repository.CreateTitle(ctxA, finance.Title{PartyID: partyB, Direction: "receivable", AmountCents: 7000, DueDate: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"}); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("criar título com party_id de outro tenant deveria ser ErrNotFound, obteve %v", err)
	}
	titleCrossTenantID := uuid.New()
	if _, err := adminPool.Exec(ctx, `
		INSERT INTO finance.title (id,tenant_id,party_id,direction,amount,due_date,status,origin)
		VALUES ($1,$2,$3,'receivable',70.00,'2026-12-03','open','manual')`,
		titleCrossTenantID, tenantA, partyB); err != nil {
		t.Fatalf("inserir título legado cross-tenant: %v", err)
	}

	resolved, err := repository.GetTitleByID(ctxA, titleResolved.ID)
	if err != nil {
		t.Fatalf("buscar título com parte resolvida: %v", err)
	}
	if resolved.PartyName != "Cliente Tenant A" {
		t.Fatalf("detalhe deveria resolver party_name 'Cliente Tenant A', obtido %q", resolved.PartyName)
	}

	noParty, err := repository.GetTitleByID(ctxA, titleNoParty.ID)
	if err != nil {
		t.Fatalf("buscar título sem parte: %v", err)
	}
	if noParty.PartyName != "" {
		t.Fatalf("detalhe deveria ficar com party_name vazio sem party_id, obtido %q", noParty.PartyName)
	}

	crossTenant, err := repository.GetTitleByID(ctxA, titleCrossTenantID)
	if err != nil {
		t.Fatalf("buscar título com party_id de outro tenant: %v", err)
	}
	if crossTenant.PartyName != "" {
		t.Fatalf("detalhe nunca deveria resolver parte de outro tenant, obtido %q", crossTenant.PartyName)
	}

	// Critério explícito do done_when: detalhe e listagem devem concordar
	// sobre o mesmo título.
	rows, _, err := repository.ListTitlePage(ctxA, finance.TitleListFilter{Limit: 100})
	if err != nil {
		t.Fatalf("listar títulos do tenant A: %v", err)
	}
	for _, row := range rows {
		switch row.ID {
		case titleResolved.ID:
			if row.PartyName != resolved.PartyName {
				t.Fatalf("party_name da listagem (%q) difere do detalhe (%q) para título com parte resolvida", row.PartyName, resolved.PartyName)
			}
		case titleNoParty.ID:
			if row.PartyName != noParty.PartyName {
				t.Fatalf("party_name da listagem (%q) difere do detalhe (%q) para título sem parte", row.PartyName, noParty.PartyName)
			}
		case titleCrossTenantID:
			if row.PartyName != crossTenant.PartyName {
				t.Fatalf("party_name da listagem (%q) difere do detalhe (%q) para título cross-tenant", row.PartyName, crossTenant.PartyName)
			}
		}
	}
}
