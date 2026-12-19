package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashBatchWriteScopeCompanyMismatchPostgres prova o P1 do parecer da
// #277 (docs/qa/financeiro-277-desenho-parecer-2026-12-19.md): as mutações de
// um lote existente (adicionar/liberar sessão, contagem, fechamento,
// cancelamento e importação, inclusive replay) exigem a empresa ativa igual
// à empresa do lote, não só visibilidade — perfil com escopo global (visível
// em duas empresas) e empresa ativa diferente da empresa do lote deve ser
// recusado em toda mutação, sem alterar lote/sessão/movimento, e o controle
// positivo na empresa autorizada deve prosseguir.
func TestCashBatchWriteScopeCompanyMismatchPostgres(t *testing.T) {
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
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	tenant, otherTenant := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status)
			VALUES ($1,$2,$3,$4,$5)`, id, "CWS277 "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	var companyA, companyA2, companyOther uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenant, "cnpj-cws277-a-"+tenant.String(), "CWS277 A", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenant, "cnpj-cws277-a2-"+tenant.String(), "CWS277 A2", "funeral", "active").Scan(&companyA2); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		otherTenant, "cnpj-cws277-other-"+otherTenant.String(), "CWS277 Other", "funeral", "active").Scan(&companyOther); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Error(cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		triggers := []string{
			"finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement", "finance.payment",
			"finance.cash_session", "finance.approval_decision", "finance.approval",
			"outbox.event", "audit.log",
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Logf("disable trigger %s: %v", table, err)
			}
		}
		ids := []uuid.UUID{tenant, otherTenant}
		for _, statement := range []string{
			"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_tolerance WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" ENABLE TRIGGER USER"); err != nil {
				t.Logf("enable trigger %s: %v", table, err)
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
	})

	// Escopo global (visível nas duas empresas do mesmo tenant e na do outro
	// tenant via RLS) — a lacuna do P1 só aparece quando a visibilidade não é
	// o fator limitante; quem só vê uma empresa já cai no 404 existente.
	ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenant), companyA))
	ctxA2 := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenant), companyA2))
	ctxOther := testFinanceScope(db.WithCompany(db.WithTenant(ctx, otherTenant), companyOther))

	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'session',100000.00,'2020-01-01')`, tenant); err != nil {
		t.Fatal(err)
	}

	pointA, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja", Name: "Loja CWS277", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
	}
	if _, err := repository.CreateCashPoint(ctxA2, finance.CashPoint{
		CompanyID: companyA2, Code: "cws277-loja", Name: "Loja CWS277 A2", Status: "active"}); err != nil {
		t.Fatalf("criar ponto A2: %v", err)
	}

	openClosed := func(sessionCtx context.Context, key string, pointID uuid.UUID, counted int64) finance.CashSession {
		t.Helper()
		session, err := repository.OpenCashSession(sessionCtx, key, finance.CashSession{
			UserID: uuid.New(), OpeningAmountCents: 10000, PointID: pointID})
		if err != nil {
			t.Fatalf("abrir sessão %s: %v", key, err)
		}
		closed, _, err := repository.CloseCashSession(sessionCtx, session.ID, key+"-close", finance.CashClosure{
			CountedCents: counted, UserID: session.UserID})
		if err != nil {
			t.Fatalf("fechar sessão %s: %v", key, err)
		}
		return closed
	}

	sessionA1 := openClosed(ctxA, "cws277-s1", pointA.ID, 10000)
	sessionA2 := openClosed(ctxA, "cws277-s2", pointA.ID, 10000)
	extraSessionA := openClosed(ctxA, "cws277-s3", pointA.ID, 10000)
	destinationA, err := repository.OpenCashSession(ctxA, "cws277-dest", finance.CashSession{
		UserID: uuid.New(), OpeningAmountCents: 0, PointID: pointA.ID})
	if err != nil {
		t.Fatalf("abrir sessão destino: %v", err)
	}

	batch, err := repository.CreateCashBatch(ctxA, "cws277-batch", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{sessionA1.ID, sessionA2.ID}})
	if err != nil {
		t.Fatalf("criar lote: %v", err)
	}
	if batch.CompanyID != companyA {
		t.Fatalf("lote deveria pertencer à empresa A, veio %s", batch.CompanyID)
	}

	assertMismatch := func(t *testing.T, label string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: deveria recusar com empresa ativa divergente, veio nil", label)
		}
		if errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("%s: não deveria degradar para 404 (visibilidade global); veio ErrNotFound", label)
		}
	}

	// Empresa ativa A2, mesma tenant, lote visível (escopo global) mas de
	// outra empresa (A): toda mutação deve recusar por FINANCE_COMPANY_MISMATCH.
	assertMismatch(t, "AddCashBatchSession(A2)", func() error {
		_, err := repository.AddCashBatchSession(ctxA2, batch.ID, batch.Version, extraSessionA.ID, uuid.New())
		return err
	}())
	assertMismatch(t, "ReleaseCashBatchSession(A2)", func() error {
		_, err := repository.ReleaseCashBatchSession(ctxA2, batch.ID, batch.Version, sessionA1.ID)
		return err
	}())
	assertMismatch(t, "CountCashBatch(A2)", func() error {
		_, err := repository.CountCashBatch(ctxA2, batch.ID, batch.Version,
			[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 20000}}, nil)
		return err
	}())
	assertMismatch(t, "CloseCashBatch(A2)", func() error {
		_, _, err := repository.CloseCashBatch(ctxA2, batch.ID, batch.Version, uuid.New())
		return err
	}())
	assertMismatch(t, "CancelCashBatch(A2)", func() error {
		_, err := repository.CancelCashBatch(ctxA2, batch.ID, batch.Version)
		return err
	}())
	assertMismatch(t, "ImportCashBatch(A2)", func() error {
		_, err := repository.ImportCashBatch(ctxA2, batch.ID, destinationA.ID, uuid.New())
		return err
	}())

	// Outro tenant: RLS já barra a visibilidade, mantendo o 404 opaco
	// existente (não é o caso que o P1 corrige, é o controle de que a
	// correção não regrediu a barreira de tenant).
	if _, err := repository.AddCashBatchSession(ctxOther, batch.ID, batch.Version, extraSessionA.ID, uuid.New()); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("outro tenant deveria ver 404 opaco, veio %v", err)
	}

	// Nada mudou no lote após as tentativas negadas.
	reread, err := repository.GetCashBatch(ctxA, batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reread.Version != batch.Version || reread.Status != "draft" {
		t.Fatalf("lote não deveria ter sido alterado pelas tentativas negadas: %+v", reread)
	}
	if len(reread.Items) != 2 {
		t.Fatalf("lote deveria continuar com as 2 sessões originais, veio %d", len(reread.Items))
	}

	// Controle positivo: mesma mutação com a empresa ativa correta (A)
	// prossegue normalmente.
	added, err := repository.AddCashBatchSession(ctxA, batch.ID, batch.Version, extraSessionA.ID, uuid.New())
	if err != nil {
		t.Fatalf("empresa ativa correta deveria conseguir adicionar sessão: %v", err)
	}
	if len(added.Items) != 3 {
		t.Fatalf("lote deveria ter 3 sessões após adicionar na empresa correta, veio %d", len(added.Items))
	}
}
