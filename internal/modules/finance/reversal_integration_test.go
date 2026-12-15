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

// TestReversePayment_ADR0066 exercita o estorno auditado de baixa contra
// Postgres real (issue #284, ADR 0066): REV-05 (estorno integral recalcula
// saldo/status e volta a open), REV-06 (idempotência: replay devolve o mesmo
// estorno, corpo diferente é conflito), REV-07 (não é a última baixa não
// estornada → 409 REVERSAL_NOT_LATEST), REV-09 (estorno duplicado → 409
// REVERSAL_ALREADY_EXISTS), REV-11 (auditoria sem note) e isolamento por
// tenant (RLS: pagamento de outro tenant não é visível).
func TestReversePayment_ADR0066(t *testing.T) {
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

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			id, "REV0066 "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			ids := []uuid.UUID{tenantA, tenantB}
			for _, statement := range []string{
				"ALTER TABLE finance.payment_reversal DISABLE TRIGGER payment_reversal_append_only",
				"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
				"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
				"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			for _, statement := range []string{
				"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment_reversal WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, ids)
			}
			for _, statement := range []string{
				"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
				"ALTER TABLE finance.payment_reversal ENABLE TRIGGER payment_reversal_append_only",
				"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
				"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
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
			t.Errorf("cleanup REV-0066: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))

	title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}

	// Duas baixas parciais: a primeira (500,00) e a segunda (500,00) fecham a
	// parcela. A última (segunda) é a única estornável por LIFO (P5).
	payment1, _, err := repository.SettleInstallment(ctxA, "rev-settle-001", installment.ID, 50000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa 1: %v", err)
	}
	payment2, settlement2, err := repository.SettleInstallment(ctxA, "rev-settle-002", installment.ID, 50000,
		time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa 2: %v", err)
	}
	if settlement2.PrincipalAfterCents != 0 {
		t.Fatalf("baixa 2 deveria zerar o principal, principal_after=%d", settlement2.PrincipalAfterCents)
	}

	// REV-07: a baixa 1 não é a última não estornada da parcela.
	if _, err := repository.ReversePayment(ctxA, "rev-not-latest-001", payment1.ID, uuid.New(), "erro_operacional", ""); !errors.Is(err, finance.ErrReversalNotLatest) {
		t.Fatalf("estornar baixa não-última deveria ser ErrReversalNotLatest, foi %v", err)
	}

	// Isolamento por tenant: payment2 não existe no contexto do tenant B.
	if _, err := repository.ReversePayment(ctxB, "rev-cross-tenant-001", payment2.ID, uuid.New(), "erro_operacional", ""); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("estornar pagamento de outro tenant deveria ser ErrNotFound, foi %v", err)
	}

	reverser := uuid.New()
	reversal, err := repository.ReversePayment(ctxA, "rev-ok-001", payment2.ID, reverser, "erro_operacional", "nota com pii@example.com")
	if err != nil {
		t.Fatalf("estorno: %v", err)
	}
	if reversal.PaymentAmountReversedCents != 50000 || reversal.PrincipalRestoredCents != 50000 {
		t.Fatalf("estorno valores: %+v", reversal)
	}
	if reversal.PrincipalAfterCents != 50000 {
		t.Fatalf("estorno principal_after = %d, want 50000", reversal.PrincipalAfterCents)
	}
	if reversal.ReversedBy != reverser {
		t.Fatalf("reversed_by = %s, want %s", reversal.ReversedBy, reverser)
	}

	// ADR 0066 §7.2: GET payment/detalhe e GET settlements expõem o estorno de
	// forma aditiva, e o saldo líquido (parcela) concorda com o estorno.
	paymentDetail, err := repository.GetPaymentByID(ctxA, payment2.ID)
	if err != nil {
		t.Fatalf("GetPaymentByID após estorno: %v", err)
	}
	if paymentDetail.Reversal == nil || paymentDetail.Reversal.ID != reversal.ID ||
		paymentDetail.Reversal.PrincipalRestoredCents != 50000 {
		t.Fatalf("GetPaymentByID deveria expor o estorno, veio %+v", paymentDetail.Reversal)
	}
	settlements, err := repository.ListTitleSettlements(ctxA, title.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListTitleSettlements após estorno: %v", err)
	}
	var sawReversedSettlement, sawUnreversedSettlement bool
	for _, s := range settlements {
		switch s.PaymentID {
		case payment2.ID:
			sawReversedSettlement = true
			if s.Reversal == nil || s.Reversal.ID != reversal.ID {
				t.Fatalf("settlement do pagamento estornado deveria expor reversal, veio %+v", s.Reversal)
			}
		case payment1.ID:
			sawUnreversedSettlement = true
			if s.Reversal != nil {
				t.Fatalf("settlement do pagamento não estornado não deveria expor reversal, veio %+v", s.Reversal)
			}
		}
	}
	if !sawReversedSettlement || !sawUnreversedSettlement {
		t.Fatalf("esperava ver os dois settlements na listagem, got %d itens", len(settlements))
	}
	balances, err := repository.ListInstallmentBalances(ctxA, title.ID, 10)
	if err != nil {
		t.Fatalf("ListInstallmentBalances após estorno: %v", err)
	}
	if len(balances) != 1 || balances[0].PaidCents != 50000 || balances[0].BalanceCents != 50000 {
		t.Fatalf("saldo da parcela após estorno deveria ser líquido (paid=50000,balance=50000), veio %+v", balances)
	}
	titleBalance, err := repository.GetTitleBalance(ctxA, title.ID)
	if err != nil {
		t.Fatalf("GetTitleBalance após estorno: %v", err)
	}
	if titleBalance.PaidCents != 50000 || titleBalance.BalanceCents != 50000 {
		t.Fatalf("saldo do título após estorno deveria ser líquido (paid=50000,balance=50000), veio %+v", titleBalance)
	}

	var installmentStatus string
	if err := adminPool.QueryRow(ctx, `SELECT status FROM finance.installment WHERE tenant_id=$1 AND id=$2`,
		tenantA, installment.ID).Scan(&installmentStatus); err != nil {
		t.Fatal(err)
	}
	if installmentStatus != "partially_paid" {
		t.Fatalf("status da parcela após estorno = %q, want partially_paid", installmentStatus)
	}

	// REV-06: replay com o mesmo corpo devolve o mesmo estorno; corpo
	// diferente (reason_code) é conflito.
	replay, err := repository.ReversePayment(ctxA, "rev-ok-001", payment2.ID, reverser, "erro_operacional", "nota com pii@example.com")
	if err != nil {
		t.Fatalf("replay do estorno: %v", err)
	}
	if replay.ID != reversal.ID {
		t.Fatalf("replay deveria devolver o mesmo id, got %s want %s", replay.ID, reversal.ID)
	}
	if _, err := repository.ReversePayment(ctxA, "rev-ok-001", payment2.ID, reverser, "duplicidade", ""); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com reason_code diferente deveria ser ErrIdempotencyConflict, foi %v", err)
	}

	// REV-09: nova chave de idempotência para o mesmo pagamento já estornado.
	if _, err := repository.ReversePayment(ctxA, "rev-dup-001", payment2.ID, reverser, "duplicidade", ""); !errors.Is(err, finance.ErrReversalAlreadyExists) {
		t.Fatalf("segundo estorno do mesmo pagamento deveria ser ErrReversalAlreadyExists, foi %v", err)
	}

	// REV-11: auditoria e evento de domínio nunca contêm a nota livre.
	var auditDetail []byte
	if err := adminPool.QueryRow(ctx, `SELECT detail FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.reversed' ORDER BY occurred_at DESC LIMIT 1`,
		tenantA).Scan(&auditDetail); err != nil {
		t.Fatalf("ler auditoria: %v", err)
	}
	if containsPII := (string(auditDetail)); len(containsPII) > 0 {
		for _, forbidden := range []string{"pii@example.com", "nota"} {
			if containsSubstring(containsPII, forbidden) {
				t.Fatalf("detalhe de auditoria vazou a nota livre: %s", containsPII)
			}
		}
	}
	var eventPayload []byte
	if err := adminPool.QueryRow(ctx, `SELECT payload FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.payment.reversed' ORDER BY created_at DESC LIMIT 1`,
		tenantA).Scan(&eventPayload); err != nil {
		t.Fatalf("ler evento de outbox: %v", err)
	}
	if containsSubstring(string(eventPayload), "pii@example.com") {
		t.Fatalf("payload do evento vazou a nota livre: %s", string(eventPayload))
	}

	// Invalid reason_code falha fechado antes de abrir transação.
	if _, err := repository.ReversePayment(ctxA, "rev-invalid-reason-001", payment1.ID, reverser, "motivo_inexistente", ""); !errors.Is(err, finance.ErrInvalidReasonCode) {
		t.Fatalf("reason_code inválido deveria ser ErrInvalidReasonCode, foi %v", err)
	}
}

func containsSubstring(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
