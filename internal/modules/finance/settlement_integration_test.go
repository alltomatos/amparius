package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestSettleInstallment_FIN03B exercita a baixa determinística contra
// Postgres real (issue #159, ADR 0058 §2): AC-01 (baixa parcial em AR),
// AC-02 (segunda baixa zera o saldo; sobrepagamento é rejeitado), AC-06
// (idempotência), AC-29 (desconto só em quitação total até o vencimento),
// AC-30 (baixa de R$1.030,00 em parcela de R$1.000,00) e AC-35 (carência).
func TestSettleInstallment_FIN03B(t *testing.T) {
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
		t.Fatal(err)
	}

	// AC-29 e AC-35 usam tenants próprios: a EXCLUDE de vigência do
	// finance.charge_rule é por (tenant, empresa, direção, intervalo de
	// datas), então regras com taxas diferentes para o mesmo período só
	// convivem em tenants (ou empresas) diferentes.
	tenantA, tenantB, tenantC, tenantD := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenantA, tenantB, tenantC, tenantD} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			id, "FIN03B "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			ids := []uuid.UUID{tenantA, tenantB, tenantC, tenantD}
			for _, statement := range []string{
				"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
				"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			for _, statement := range []string{
				"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.charge_rule WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, ids)
			}
			for _, statement := range []string{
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
			t.Errorf("cleanup FIN-03B: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))
	ctxC := testFinanceScope(db.WithTenant(ctx, tenantC))
	ctxD := testFinanceScope(db.WithTenant(ctx, tenantD))

	// AC-30: regra 2% multa, 0,1%/dia juros, sem carência; parcela de
	// R$1.000,00 paga de uma vez com R$1.030,00 fecha exatamente a conta.
	ruleAC30, err := repository.CreateChargeRule(ctxA, finance.ChargeRule{
		Direction: "receivable", PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("criar regra AC-30: %v", err)
	}

	titleAC30, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 100000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installmentAC30, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: titleAC30.ID, Number: 1, AmountCents: 100000, DueDate: titleAC30.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment, settlement, err := repository.SettleInstallment(ctxA, "settle-ac30-001", installmentAC30.ID, 103000,
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-30 baixa de 1.030 na parcela de 1.000: %v", err)
	}
	if settlement.PenaltyTotalCents != 2000 || settlement.InterestTotalCents != 1000 {
		t.Fatalf("AC-30 encargos: penalty=%d interest=%d, want 2000/1000", settlement.PenaltyTotalCents, settlement.InterestTotalCents)
	}
	if settlement.TotalDueCents != 103000 || settlement.PrincipalAfterCents != 0 {
		t.Fatalf("AC-30 total_due/principal_after: %+v", settlement)
	}
	if settlement.RuleID != ruleAC30.ID {
		t.Fatalf("AC-30 rule_id = %s, want %s", settlement.RuleID, ruleAC30.ID)
	}
	if payment.PrincipalAmountCents != 100000 {
		t.Fatalf("AC-30 principal_amount do pagamento = %d, want 100000", payment.PrincipalAmountCents)
	}

	// AC-06: repetir a mesma Idempotency-Key com o mesmo corpo não duplica
	// nem recalcula a baixa; corpo diferente é conflito.
	replay, replaySettlement, err := repository.SettleInstallment(ctxA, "settle-ac30-001", installmentAC30.ID, 103000,
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil || replay.ID != payment.ID || replaySettlement.ID != settlement.ID {
		t.Fatalf("AC-06 replay idempotente: payment=%+v settlement=%+v err=%v", replay, replaySettlement, err)
	}
	if _, _, err := repository.SettleInstallment(ctxA, "settle-ac30-001", installmentAC30.ID, 50000,
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("AC-06 corpo diferente deveria ser ErrIdempotencyConflict, recebido %v", err)
	}

	// AC-01/AC-02: baixa parcial em AR, segunda baixa zera o saldo;
	// sobrepagamento é rejeitado.
	titleAC01, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 100000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installmentAC01, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: titleAC01.ID, Number: 1, AmountCents: 100000, DueDate: titleAC01.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	first, firstSettlement, err := repository.SettleInstallment(ctxA, "settle-ac01-001", installmentAC01.ID, 50000,
		time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-01 primeira baixa parcial: %v", err)
	}
	if firstSettlement.PrincipalAfterCents != 53000 || first.AmountCents != 50000 {
		t.Fatalf("AC-01 saldo após primeira baixa: %+v / pagamento=%+v", firstSettlement, first)
	}
	if _, _, err := repository.SettleInstallment(ctxA, "settle-ac01-overpay", installmentAC01.ID, 999999,
		time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrOverpayment) {
		t.Fatalf("AC-02 sobrepagamento deveria ser ErrOverpayment, recebido %v", err)
	}
	_, secondSettlement, err := repository.SettleInstallment(ctxA, "settle-ac01-002", installmentAC01.ID, 53212,
		time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-02 segunda baixa: %v", err)
	}
	if secondSettlement.PenaltyPaidCents != 0 || secondSettlement.PrincipalAfterCents != 0 {
		t.Fatalf("AC-02 baixa final: %+v", secondSettlement)
	}
	history, err := repository.ListSettlementsByInstallment(ctxA, installmentAC01.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("AC-01/02 histórico de baixas: len=%d err=%v", len(history), err)
	}

	// AC-29: desconto só em quitação total até o vencimento.
	ruleAC29, err := repository.CreateChargeRule(ctxC, finance.ChargeRule{
		Direction: "receivable", DiscountRateMicros: 50000,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("criar regra AC-29: %v", err)
	}
	_ = ruleAC29
	titleAC29, err := repository.CreateTitle(ctxC, finance.Title{Direction: "receivable", AmountCents: 100000, DueDate: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installmentAC29, err := repository.CreateInstallment(ctxC, finance.Installment{TitleID: titleAC29.ID, Number: 1, AmountCents: 100000, DueDate: titleAC29.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	_, settlementAC29, err := repository.SettleInstallment(ctxC, "settle-ac29-001", installmentAC29.ID, 95000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-29 quitação com desconto: %v", err)
	}
	if settlementAC29.DiscountTotalCents != 5000 || settlementAC29.PrincipalAfterCents != 0 {
		t.Fatalf("AC-29 desconto na quitação: %+v", settlementAC29)
	}
	// P2.3 (parecer f2-ap-265-retomada-revisao-independente-2026-12-14.md):
	// quitação via desconto zera o saldo do título e da parcela em AR, não
	// só o dinheiro pago (R$95.000 pagos de um título de R$100.000).
	titleBalanceAC29, err := repository.GetTitleBalance(ctxC, titleAC29.ID)
	if err != nil {
		t.Fatalf("AC-29 saldo do título: %v", err)
	}
	if titleBalanceAC29.BalanceCents != 0 {
		t.Fatalf("AC-29 saldo do título deveria ser 0 após quitação com desconto: %+v", titleBalanceAC29)
	}
	installmentBalancesAC29, err := repository.ListInstallmentBalances(ctxC, titleAC29.ID, 0)
	if err != nil || len(installmentBalancesAC29) != 1 {
		t.Fatalf("AC-29 saldo da parcela: items=%v err=%v", installmentBalancesAC29, err)
	}
	if installmentBalancesAC29[0].BalanceCents != 0 || installmentBalancesAC29[0].Status != "paid" {
		t.Fatalf("AC-29 parcela quitada com desconto deveria ser status=paid balance_cents=0: %+v", installmentBalancesAC29[0])
	}

	// P2.1 (rework #5, f2-ap-265-retomada-terceiro-reteste-2026-12-14.md):
	// installmentAC29 já está quitada via desconto (balance_cents=0 acima).
	// Antes do rework #5, PreviewInstallmentSettlement e SettleInstallment
	// ainda usavam SUM(principal_amount) puro (sem settlement), então
	// ofereciam R$1.000,00 de saldo (o valor cheio da parcela, sem descontar
	// o pagamento de R$950,00) e permitiam gravar uma NOVA baixa por cima da
	// já quitada. Agora ambos usam installmentPrincipalBefore (a mesma
	// fórmula de ListInstallmentBalances/GetTitleBalance) e devem recusar
	// sem gravar nada, em preview e em settle.
	paymentsBeforeAC29, err := repository.ListSettlementsByInstallment(ctxC, installmentAC29.ID)
	if err != nil || len(paymentsBeforeAC29) != 1 {
		t.Fatalf("P2.1 histórico antes da tentativa: len=%d err=%v", len(paymentsBeforeAC29), err)
	}
	if _, _, err := repository.PreviewInstallmentSettlement(ctxC, titleAC29.ID, installmentAC29.ID, nil, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)); !errors.Is(err, finance.ErrNoPrincipalBalance) {
		t.Fatalf("P2.1 preview em parcela quitada por desconto deveria ser ErrNoPrincipalBalance, recebido %v", err)
	}
	if _, _, err := repository.SettleInstallment(ctxC, "settle-ac29-overpay-"+uuid.NewString(), installmentAC29.ID, 1000,
		time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrNoPrincipalBalance) {
		t.Fatalf("P2.1 settle em parcela quitada por desconto deveria ser ErrNoPrincipalBalance, recebido %v", err)
	}
	paymentsAfterAC29, err := repository.ListSettlementsByInstallment(ctxC, installmentAC29.ID)
	if err != nil || len(paymentsAfterAC29) != 1 {
		t.Fatalf("P2.1 preview/settle rejeitados não podem gravar nada: len=%d err=%v", len(paymentsAfterAC29), err)
	}

	// P2 (rework #4, f2-ap-265-retomada-reteste-2026-12-14.md): saldo
	// combinando baixa legada (payment sem settlement) e baixa retroativa
	// (paid_at anterior à já gravada, inserida depois) não pode depender da
	// ordem de paid_at/gravação; baixa legada cai para payment.principal_amount,
	// baixa com settlement usa o principal líquido de desconto.
	titleLegacy, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("P2 título legado: %v", err)
	}
	installmentLegacy, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: titleLegacy.ID, Number: 1,
		AmountCents: 100000, DueDate: titleLegacy.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("P2 parcela legada: %v", err)
	}
	// Baixa legada: payment direto sem linha em finance.settlement (dado
	// anterior ao charge_rule/settlement, como no reteste do Analista).
	legacyPaymentID := uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.payment
		(id,tenant_id,installment_id,amount,principal_amount,paid_at,method,idempotency_key)
		VALUES ($1,$2,$3,300.00,300.00,$4,'pix',$5)`,
		legacyPaymentID, tenantA, installmentLegacy.ID, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), "p2-legacy-"+legacyPaymentID.String()); err != nil {
		t.Fatalf("P2 inserir baixa legada: %v", err)
	}
	titleBalanceLegacy, err := repository.GetTitleBalance(ctxA, titleLegacy.ID)
	if err != nil {
		t.Fatalf("P2 saldo do título após baixa legada: %v", err)
	}
	if titleBalanceLegacy.BalanceCents != 70000 {
		t.Fatalf("P2 saldo do título com baixa legada deveria ser 700,00: %+v", titleBalanceLegacy)
	}
	installmentBalancesLegacy, err := repository.ListInstallmentBalances(ctxA, titleLegacy.ID, 0)
	if err != nil || len(installmentBalancesLegacy) != 1 {
		t.Fatalf("P2 saldo da parcela após baixa legada: items=%v err=%v", installmentBalancesLegacy, err)
	}
	if installmentBalancesLegacy[0].BalanceCents != 70000 {
		t.Fatalf("P2 saldo da parcela com baixa legada deveria ser 700,00: %+v", installmentBalancesLegacy[0])
	}

	// Segunda baixa com paid_at ANTERIOR à legada, gravada depois (retroativa):
	// via SettleInstallment, sem regra de encargo vigente para tenantA/receivable
	// nessa faixa, então principal_paid = amount do pagamento.
	_, settlementRetro, err := repository.SettleInstallment(ctxA, "p2-retro-001", installmentLegacy.ID, 20000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("P2 baixa retroativa: %v", err)
	}
	if settlementRetro.PrincipalPaidCents != 20000 {
		t.Fatalf("P2 baixa retroativa deveria abater 200,00 de principal: %+v", settlementRetro)
	}
	titleBalanceRetro, err := repository.GetTitleBalance(ctxA, titleLegacy.ID)
	if err != nil {
		t.Fatalf("P2 saldo do título após baixa retroativa: %v", err)
	}
	if titleBalanceRetro.BalanceCents != 50000 {
		t.Fatalf("P2 saldo do título após legada+retroativa deveria ser 500,00: %+v", titleBalanceRetro)
	}
	installmentBalancesRetro, err := repository.ListInstallmentBalances(ctxA, titleLegacy.ID, 0)
	if err != nil || len(installmentBalancesRetro) != 1 {
		t.Fatalf("P2 saldo da parcela após baixa retroativa: items=%v err=%v", installmentBalancesRetro, err)
	}
	if installmentBalancesRetro[0].BalanceCents != 50000 {
		t.Fatalf("P2 saldo da parcela após legada+retroativa deveria ser 500,00: %+v", installmentBalancesRetro[0])
	}

	// Controle: título sem desconto e sem baixa legada liquidado de uma vez
	// continua com saldo zero (não regrediu com a mudança de fonte do saldo).
	titleNoDiscount, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 50000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("P2 título sem desconto: %v", err)
	}
	installmentNoDiscount, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: titleNoDiscount.ID, Number: 1,
		AmountCents: 50000, DueDate: titleNoDiscount.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("P2 parcela sem desconto: %v", err)
	}
	if _, _, err := repository.SettleInstallment(ctxA, "p2-no-discount-001", installmentNoDiscount.ID, 50000,
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); err != nil {
		t.Fatalf("P2 quitação sem desconto: %v", err)
	}
	titleBalanceNoDiscount, err := repository.GetTitleBalance(ctxA, titleNoDiscount.ID)
	if err != nil {
		t.Fatalf("P2 saldo do título sem desconto: %v", err)
	}
	if titleBalanceNoDiscount.BalanceCents != 0 {
		t.Fatalf("P2 saldo do título sem desconto deveria ser 0 após quitação: %+v", titleBalanceNoDiscount)
	}

	// AC-35: 5 dias de carência; 3 dias de atraso não gera encargo.
	ruleAC35, err := repository.CreateChargeRule(ctxD, finance.ChargeRule{
		Direction: "receivable", PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000, GraceDays: 5,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("criar regra AC-35: %v", err)
	}
	_ = ruleAC35
	titleAC35, err := repository.CreateTitle(ctxD, finance.Title{Direction: "receivable", AmountCents: 100000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installmentAC35, err := repository.CreateInstallment(ctxD, finance.Installment{TitleID: titleAC35.ID, Number: 1, AmountCents: 100000, DueDate: titleAC35.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	_, settlementAC35, err := repository.SettleInstallment(ctxD, "settle-ac35-001", installmentAC35.ID, 100000,
		time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-35 dentro da carência: %v", err)
	}
	if settlementAC35.PenaltyTotalCents != 0 || settlementAC35.InterestTotalCents != 0 {
		t.Fatalf("AC-35 carência deveria zerar encargos: %+v", settlementAC35)
	}

	// RLS cross-tenant negativa: tenant B não pode ver nem baixar nada
	// criado pelo tenant A (finance.charge_rule e finance.settlement).
	for _, table := range []string{"charge_rule", "settlement"} {
		var count int
		if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM finance."+table).Scan(&count)
		}); err != nil {
			t.Fatalf("RLS em finance.%s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("RLS vazou %d linha(s) de finance.%s para tenant B", count, table)
		}
	}
	if _, _, err := repository.SettleInstallment(ctxB, "settle-cross-tenant", installmentAC30.ID, 1000,
		time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("baixa cross-tenant deveria ser ErrNotFound, recebido %v", err)
	}

	// Append-only: settlement não pode ser alterado nem apagado mesmo pela
	// conexão administrativa (trigger finance.reject_mutation).
	if _, err := adminPool.Exec(ctx, "UPDATE finance.settlement SET discount_total = 999 WHERE id = $1", settlement.ID); err == nil {
		t.Fatal("UPDATE em finance.settlement deveria ser recusado (append-only)")
	}
	if _, err := adminPool.Exec(ctx, "DELETE FROM finance.settlement WHERE id = $1", settlement.ID); err == nil {
		t.Fatal("DELETE em finance.settlement deveria ser recusado (append-only)")
	}

	// Papel da aplicação não tem UPDATE/DELETE de tabela inteira em
	// finance.charge_rule nem finance.settlement, só o SELECT/INSERT
	// concedidos pela migration 0059 (e UPDATE de linha inteira em
	// charge_rule, nunca DELETE).
	var canDeleteRule, canDeleteSettlement bool
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT has_table_privilege(current_user,'finance.charge_rule','DELETE'),
			has_table_privilege(current_user,'finance.settlement','DELETE')`).Scan(&canDeleteRule, &canDeleteSettlement)
	}); err != nil {
		t.Fatal(err)
	}
	if canDeleteRule || canDeleteSettlement {
		t.Fatalf("amparius_app não deveria ter DELETE em charge_rule/settlement: rule=%v settlement=%v", canDeleteRule, canDeleteSettlement)
	}
	_ = pgx.ErrNoRows
}
