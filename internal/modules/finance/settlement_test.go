package finance

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func dateBR(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
	if err != nil {
		panic(err)
	}
	return t
}

func rule(penaltyPct, dailyPct, discountPct float64, graceDays int) *ChargeRule {
	return &ChargeRule{
		ID:                      uuid.New(),
		Version:                 1,
		PenaltyRateMicros:       int64(penaltyPct * 10000),
		DailyInterestRateMicros: int64(dailyPct * 10000),
		DiscountRateMicros:      int64(discountPct * 10000),
		GraceDays:               graceDays,
	}
}

// AC-04 (ADR 0058 §2.4): parcela de R$ 1.000,00 vencida em 01/12, paga em
// 11/12 com multa 2%, juros 0,1%/dia e carência 0 -> multa R$20, juros R$10,
// total R$1.030,00; baixa parcial de R$500 e baixa final em 15/12.
func TestComputeSettlement_AC04_AtrasoComBaixaParcial(t *testing.T) {
	r := rule(2, 0.1, 0, 0)
	due := dateBR("2026-12-01")

	first, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            due,
		PaymentDate:        dateBR("2026-12-11").Add(12 * time.Hour),
		PaymentAmountCents: 50000,
		Rule:               r,
	})
	if err != nil {
		t.Fatalf("primeira baixa: %v", err)
	}
	if first.PenaltyTotal != 2000 {
		t.Errorf("penalty_total = %d, want 2000", first.PenaltyTotal)
	}
	if first.InterestTotal != 1000 {
		t.Errorf("interest_total = %d, want 1000", first.InterestTotal)
	}
	if first.TotalDue != 103000 {
		t.Errorf("total_due = %d, want 103000", first.TotalDue)
	}
	if first.PenaltyPaid != 2000 || first.InterestPaid != 1000 || first.PrincipalPaid != 47000 {
		t.Errorf("distribuição inesperada: %+v", first)
	}
	if first.PrincipalAfter != 53000 {
		t.Errorf("principal_after = %d, want 53000", first.PrincipalAfter)
	}

	interestFrom := dateBR("2026-12-11").Add(12 * time.Hour)
	second, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:        first.PrincipalAfter,
		DueDate:                due,
		PaymentDate:            dateBR("2026-12-15").Add(12 * time.Hour),
		PaymentAmountCents:     53212,
		Rule:                   r,
		PriorPenaltyTotalCents: first.PenaltyTotal,
		PriorPenaltyPaidCents:  first.PenaltyPaid,
		PriorInterestFrom:      &interestFrom,
	})
	if err != nil {
		t.Fatalf("segunda baixa: %v", err)
	}
	if second.PenaltyPaid != 0 {
		t.Errorf("multa não deve ser cobrada de novo: %d", second.PenaltyPaid)
	}
	if second.InterestTotal != 212 {
		t.Errorf("interest_total = %d, want 212", second.InterestTotal)
	}
	if second.PrincipalAfter != 0 {
		t.Errorf("principal_after = %d, want 0 (quitada)", second.PrincipalAfter)
	}
}

// AC-29 (ADR 0058 §2.4): parcela de R$1.000,00 vencendo em 10/12, paga em
// 05/12 com desconto de 5%: quitação com desconto só quando o pagamento
// cobre o total com desconto; senão a baixa é parcial sem desconto.
func TestComputeSettlement_AC29_DescontoNaQuitacao(t *testing.T) {
	r := rule(0, 0, 5, 0)
	due := dateBR("2026-12-10")
	pay := dateBR("2026-12-05").Add(12 * time.Hour)

	full, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            due,
		PaymentDate:        pay,
		PaymentAmountCents: 95000,
		Rule:               r,
	})
	if err != nil {
		t.Fatalf("quitação com desconto: %v", err)
	}
	if full.PrincipalPaid != 95000 {
		t.Errorf("distribuição inesperada: %+v", full)
	}
	if full.PrincipalWrittenOff != 5000 {
		t.Errorf("principal_written_off = %d, want 5000", full.PrincipalWrittenOff)
	}
	if full.PrincipalAfter != 0 {
		t.Errorf("principal_after = %d, want 0", full.PrincipalAfter)
	}

	partial, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            due,
		PaymentDate:        pay,
		PaymentAmountCents: 90000,
		Rule:               r,
	})
	if err != nil {
		t.Fatalf("baixa parcial sem desconto: %v", err)
	}
	if partial.DiscountTotal != 0 || partial.PrincipalWrittenOff != 0 {
		t.Errorf("baixa parcial não deve conceder desconto: %+v", partial)
	}
	if partial.PrincipalPaid != 90000 {
		t.Errorf("principal_paid = %d, want 90000", partial.PrincipalPaid)
	}
	if partial.PrincipalAfter != 10000 {
		t.Errorf("principal_after = %d, want 10000", partial.PrincipalAfter)
	}
}

func TestComputeSettlement_Carencia_SemMultaNemJuros(t *testing.T) {
	r := rule(2, 0.1, 0, 5)
	res, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            dateBR("2026-12-01"),
		PaymentDate:        dateBR("2026-12-04").Add(12 * time.Hour), // 3 dias de atraso, carência 5
		PaymentAmountCents: 100000,
		Rule:               r,
	})
	if err != nil {
		t.Fatalf("baixa dentro da carência: %v", err)
	}
	if res.PenaltyTotal != 0 || res.InterestTotal != 0 {
		t.Errorf("carência deveria zerar multa e juros: %+v", res)
	}
	if res.PrincipalAfter != 0 {
		t.Errorf("principal_after = %d, want 0", res.PrincipalAfter)
	}
}

func TestComputeSettlement_SemRegraVigente_ZeraEncargos(t *testing.T) {
	res, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            dateBR("2026-12-01"),
		PaymentDate:        dateBR("2026-12-20").Add(12 * time.Hour),
		PaymentAmountCents: 100000,
		Rule:               nil,
	})
	if err != nil {
		t.Fatalf("sem regra vigente: %v", err)
	}
	if res.PenaltyTotal != 0 || res.InterestTotal != 0 || res.RuleID != nil {
		t.Errorf("sem regra vigente deveria zerar encargos e rule_id: %+v", res)
	}
}

func TestComputeSettlement_Overpayment(t *testing.T) {
	_, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    100000,
		DueDate:            dateBR("2026-12-01"),
		PaymentDate:        dateBR("2026-12-01").Add(12 * time.Hour),
		PaymentAmountCents: 100001,
	})
	if !errors.Is(err, ErrOverpayment) {
		t.Fatalf("erro = %v, want ErrOverpayment", err)
	}
}

func TestComputeSettlement_SemSaldo(t *testing.T) {
	_, err := ComputeSettlement(SettlementInput{
		PrincipalBefore:    0,
		DueDate:            dateBR("2026-12-01"),
		PaymentDate:        dateBR("2026-12-01").Add(12 * time.Hour),
		PaymentAmountCents: 100,
	})
	if !errors.Is(err, ErrNoPrincipalBalance) {
		t.Fatalf("erro = %v, want ErrNoPrincipalBalance", err)
	}
}

func TestComputeSettlement_DiaCivilDoVencimento(t *testing.T) {
	r := rule(2, 0.1, 5, 0)
	due := dateBR("2026-12-20")
	for _, tc := range []struct {
		name                               string
		paidAt                             time.Time
		days                               int
		penalty, interest, discount, total int64
	}{
		{"antes", due.Add(-time.Hour), 0, 0, 0, 5000, 95000},
		{"no vencimento, dia seguinte em UTC", due.Add(26 * time.Hour), 0, 0, 0, 5000, 95000},
		{"um dia depois", due.Add(27 * time.Hour), 1, 2000, 100, 0, 102100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ComputeSettlement(SettlementInput{
				PrincipalBefore: 100000, DueDate: due, PaymentDate: tc.paidAt,
				PaymentAmountCents: tc.total, Rule: r,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.DaysLate != tc.days || result.PenaltyTotal != tc.penalty ||
				result.InterestTotal != tc.interest || result.DiscountTotal != tc.discount ||
				result.TotalDue != tc.total || result.PrincipalAfter != 0 {
				t.Fatalf("composicao inesperada: %+v", result)
			}
		})
	}
}

func TestComputeFullSettlement(t *testing.T) {
	due := dateBR("2026-12-20")
	for _, tc := range []struct {
		name   string
		rule   *ChargeRule
		paidAt time.Time
		total  int64
	}{
		{"desconto", rule(2, 0.1, 5, 0), due.Add(12 * time.Hour), 95000},
		{"multa e juros", rule(2, 0.1, 5, 0), due.Add(36 * time.Hour), 102100},
		{"sem regra", nil, due.Add(36 * time.Hour), 100000},
		{"desconto integral", rule(0, 0, 100, 0), due.Add(12 * time.Hour), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := computeSettlement(SettlementInput{
				PrincipalBefore: 100000, DueDate: due, PaymentDate: tc.paidAt, Rule: tc.rule,
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			if result.TotalDue != tc.total || result.PrincipalAfter != 0 ||
				result.PrincipalPaid+result.ChargesPaid != tc.total {
				t.Fatalf("quitacao total inesperada: %+v", result)
			}
		})
	}
}
