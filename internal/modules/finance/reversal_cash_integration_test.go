package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestReversePayment_CashSession_ADR0066 exercita os efeitos de P4 (ADR 0066
// §3/§9): sessão de caixa aberta tem o total líquido ajustado (compensação,
// sem cash_movement automático); sessão fechada fora de lote ativo permite o
// estorno e preserva o snapshot congelado; sessão vinculada a um lote de
// conferência ainda ativo bloqueia o estorno com 409
// REVERSAL_CASH_SESSION_IN_BATCH.
func TestReversePayment_CashSession_ADR0066(t *testing.T) {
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

	tenantA := uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantA, "REV0066CASH "+tenantA.String(), "doc-"+tenantA.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	var companyA uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantA, "cnpj-rev0066cash-"+tenantA.String(), "REV0066CASH A", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'session',100000.00,'2020-01-01')`, tenantA); err != nil {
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
			"finance.payment_reversal", "finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement",
			"finance.settlement", "finance.payment", "finance.installment", "finance.title",
			"finance.cash_session", "outbox.event", "audit.log",
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Logf("disable trigger %s: %v", table, err)
			}
		}
		ids := []uuid.UUID{tenantA}
		for _, statement := range []string{
			"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment_reversal WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_tolerance WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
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

	ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantA), companyA))

	point, err := repository.CreateCashPoint(ctxA, finance.CashPoint{CompanyID: companyA, Code: "loja-rev", Name: "Loja Rev", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
	}

	newTitleWithInstallment := func(key string) finance.Installment {
		t.Helper()
		title, err := repository.CreateTitle(ctxA, finance.Title{CompanyID: companyA, Direction: "receivable",
			AmountCents: 50000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título %s: %v", key, err)
		}
		installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: 50000, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela %s: %v", key, err)
		}
		return installment
	}

	reverser := uuid.New()

	// --- Caso 1: sessão aberta — estorno ajusta o total líquido esperado
	// (compensação, sem cash_movement automático).
	t.Run("sessao aberta ajusta total liquido", func(t *testing.T) {
		user := uuid.New()
		session, err := repository.OpenCashSession(ctxA, "open-cash-1", finance.CashSession{
			UserID: user, OpeningAmountCents: 0, PointID: point.ID})
		if err != nil {
			t.Fatalf("abrir sessão: %v", err)
		}
		installment := newTitleWithInstallment("open-1")
		payment, _, err := repository.SettleInstallment(ctxA, "open-1-settle", installment.ID, 50000,
			time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, session.ID)
		if err != nil {
			t.Fatalf("baixa: %v", err)
		}
		before, err := repository.GetCashReconciliation(ctxA, session.ID)
		if err != nil {
			t.Fatalf("reconciliação antes do estorno: %v", err)
		}
		if before.ExpectedCents != 50000 {
			t.Fatalf("esperado antes do estorno = %d, want 50000", before.ExpectedCents)
		}
		if _, err := repository.ReversePayment(ctxA, "open-1-reversal", payment.ID, reverser, "erro_operacional", ""); err != nil {
			t.Fatalf("estorno: %v", err)
		}
		after, err := repository.GetCashReconciliation(ctxA, session.ID)
		if err != nil {
			t.Fatalf("reconciliação depois do estorno: %v", err)
		}
		if after.ExpectedCents != 0 {
			t.Fatalf("esperado depois do estorno = %d, want 0 (compensação, sem cash_movement)", after.ExpectedCents)
		}
		var movementCount int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.cash_movement WHERE tenant_id=$1 AND session_id=$2`,
			tenantA, session.ID).Scan(&movementCount); err != nil {
			t.Fatal(err)
		}
		if movementCount != 0 {
			t.Fatalf("estorno não deveria gravar cash_movement automático, veio %d", movementCount)
		}
	})

	// --- Caso 2: sessão fechada fora de lote ativo — estorno permitido, mas
	// o snapshot congelado (expected_amount) não muda.
	t.Run("sessao fechada fora de lote preserva snapshot", func(t *testing.T) {
		user := uuid.New()
		session, err := repository.OpenCashSession(ctxA, "closed-cash-1", finance.CashSession{
			UserID: user, OpeningAmountCents: 0, PointID: point.ID})
		if err != nil {
			t.Fatalf("abrir sessão: %v", err)
		}
		installment := newTitleWithInstallment("closed-1")
		payment, _, err := repository.SettleInstallment(ctxA, "closed-1-settle", installment.ID, 50000,
			time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, session.ID)
		if err != nil {
			t.Fatalf("baixa: %v", err)
		}
		closed, _, err := repository.CloseCashSession(ctxA, session.ID, "closed-1-close", finance.CashClosure{
			CountedCents: 50000, UserID: user})
		if err != nil {
			t.Fatalf("fechar sessão: %v", err)
		}
		if closed.ExpectedAmountCents == nil || *closed.ExpectedAmountCents != 50000 {
			t.Fatalf("snapshot ao fechar = %+v, want 50000", closed.ExpectedAmountCents)
		}
		if _, err := repository.ReversePayment(ctxA, "closed-1-reversal", payment.ID, reverser, "erro_operacional", ""); err != nil {
			t.Fatalf("estorno de sessão fechada fora de lote deveria ser permitido: %v", err)
		}
		reloaded, err := repository.GetCashSessionByID(ctxA, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.ExpectedAmountCents == nil || *reloaded.ExpectedAmountCents != 50000 {
			t.Fatalf("snapshot congelado mudou após estorno: %+v, want 50000 (P4)", reloaded.ExpectedAmountCents)
		}
	})

	// --- Caso 3: sessão em lote de conferência ainda ativo — estorno
	// bloqueado com 409 REVERSAL_CASH_SESSION_IN_BATCH.
	t.Run("sessao em lote ativo bloqueia estorno", func(t *testing.T) {
		user := uuid.New()
		session, err := repository.OpenCashSession(ctxA, "batch-cash-1", finance.CashSession{
			UserID: user, OpeningAmountCents: 0, PointID: point.ID})
		if err != nil {
			t.Fatalf("abrir sessão: %v", err)
		}
		installment := newTitleWithInstallment("batch-1")
		payment, _, err := repository.SettleInstallment(ctxA, "batch-1-settle", installment.ID, 50000,
			time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, session.ID)
		if err != nil {
			t.Fatalf("baixa: %v", err)
		}
		if _, _, err := repository.CloseCashSession(ctxA, session.ID, "batch-1-close", finance.CashClosure{
			CountedCents: 50000, UserID: user}); err != nil {
			t.Fatalf("fechar sessão: %v", err)
		}
		if _, err := repository.CreateCashBatch(ctxA, "batch-1-create", finance.CashBatchRequest{
			SessionIDs: []uuid.UUID{session.ID}}); err != nil {
			t.Fatalf("criar lote: %v", err)
		}
		if _, err := repository.ReversePayment(ctxA, "batch-1-reversal", payment.ID, reverser, "erro_operacional", ""); !errors.Is(err, finance.ErrReversalCashSessionInBatch) {
			t.Fatalf("estorno com sessão em lote ativo deveria ser ErrReversalCashSessionInBatch, foi %v", err)
		}
	})
}
