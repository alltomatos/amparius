package finance

import (
	"errors"
	"math/big"
	"time"

	"github.com/google/uuid"
)

// ErrOverpayment é devolvido quando o valor pago excede o total devido
// calculado para a baixa (ADR 0058 §2.3: "nunca maior; sobrepagamento é
// 409"). ErrNoPrincipalBalance cobre a tentativa de baixar uma parcela já
// quitada.
var (
	ErrOverpayment        = errors.New("valor pago excede o total devido na baixa")
	ErrNoPrincipalBalance = errors.New("parcela sem saldo de principal")
)

// rateScale é o fator de escala das taxas de finance.charge_rule
// (numeric(18,6) no banco: 0,02 = 2% é armazenado como 20000 em
// ChargeRule.*Micros, ou seja, taxa_real * 1_000_000).
const rateScale = 1_000_000

// ChargeRule é a regra de encargo vigente resolvida para a baixa (ADR 0058
// §1.2/§2.2). Taxas em partes por milhão (inteiro), nunca float.
type ChargeRule struct {
	ID                                         uuid.UUID
	TenantID, CompanyID                        uuid.UUID
	Direction                                  string
	DailyInterestRateMicros, PenaltyRateMicros int64
	DiscountRateMicros                         int64
	GraceDays                                  int
	ValidFrom                                  time.Time
	ValidTo                                    *time.Time
	Version                                    int
}

// SettlementInput é o que a baixa de uma parcela precisa saber antes de
// calcular multa, juros, desconto e a distribuição do pagamento (ADR 0058
// §2). PrincipalBefore é o saldo de principal já existente (amount - soma de
// principal_amount de baixas anteriores). PriorPenaltyTotalCents e
// PriorPenaltyPaidCents vêm do último finance.settlement da parcela (zero
// quando não há baixa anterior); PriorInterestFrom vem do paid_at dessa
// última baixa (nil na primeira baixa em atraso).
type SettlementInput struct {
	PrincipalBefore        int64
	DueDate                time.Time // Data civil de uma coluna DATE.
	PaymentDate            time.Time
	PaymentAmountCents     int64
	Rule                   *ChargeRule
	PriorPenaltyTotalCents int64
	PriorPenaltyPaidCents  int64
	PriorInterestFrom      *time.Time
}

// SettlementResult é a composição auditável gravada em finance.settlement
// (ADR 0058 §1.2/§2.4).
type SettlementResult struct {
	RuleID              *uuid.UUID
	RuleVersion         *int
	DaysLate            int
	GraceDays           int
	InterestFrom        *time.Time
	PenaltyTotal        int64
	InterestTotal       int64
	DiscountTotal       int64
	PenaltyPaid         int64
	InterestPaid        int64
	PrincipalPaid       int64
	PrincipalWrittenOff int64
	ChargesPaid         int64
	TotalDue            int64
	PrincipalAfter      int64
}

func daysBetween(from, to time.Time) int {
	d := to.Sub(from)
	days := int(d.Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

// roundHalfUpMicro calcula round_half_up(amountCents * rateMicros * days /
// rateScale) com big.Int, sem float, conforme ADR 0058 §2.3.
func roundHalfUpMicro(amountCents, rateMicros int64, days int) int64 {
	if amountCents <= 0 || rateMicros <= 0 || days < 0 {
		return 0
	}
	num := new(big.Int).SetInt64(amountCents)
	num.Mul(num, big.NewInt(rateMicros))
	if days > 1 {
		num.Mul(num, big.NewInt(int64(days)))
	}
	if days == 0 {
		return 0
	}
	denom := big.NewInt(rateScale)
	half := new(big.Int).Rsh(denom, 1) // rateScale é par (1_000_000)
	num.Add(num, half)
	num.Div(num, denom)
	return num.Int64()
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// ComputeSettlement implementa a fórmula determinística do ADR 0058 §2.3:
// multa (uma vez por parcela, após a carência) -> juros (por período,
// reiniciado a cada baixa) -> principal; desconto só em quitação total até
// o vencimento. Nunca usa float; todos os valores são centavos inteiros.
func ComputeSettlement(in SettlementInput) (SettlementResult, error) {
	return computeSettlement(in, false)
}

func computeSettlement(in SettlementInput, full bool) (SettlementResult, error) {
	if in.PrincipalBefore <= 0 {
		return SettlementResult{}, ErrNoPrincipalBalance
	}
	if !full && in.PaymentAmountCents <= 0 {
		return SettlementResult{}, ErrInvalidAmount
	}
	p := in.PrincipalBefore
	year, month, day := in.DueDate.Date()
	dueDate := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	paymentDate := civilDate(in.PaymentDate)
	lateDays := daysBetween(dueDate, paymentDate)
	onTime := lateDays == 0

	graceDays := 0
	var dailyRate, penaltyRate, discountRate int64
	var ruleID *uuid.UUID
	var ruleVersion *int
	if in.Rule != nil {
		graceDays = in.Rule.GraceDays
		dailyRate = in.Rule.DailyInterestRateMicros
		penaltyRate = in.Rule.PenaltyRateMicros
		discountRate = in.Rule.DiscountRateMicros
		id := in.Rule.ID
		ver := in.Rule.Version
		ruleID, ruleVersion = &id, &ver
	}

	isLate := lateDays > graceDays

	var penaltyTotal int64
	var interestFrom *time.Time
	var daysWithInterest int
	if isLate {
		if in.PriorPenaltyTotalCents > 0 {
			penaltyTotal = in.PriorPenaltyTotalCents
		} else {
			penaltyTotal = roundHalfUpMicro(p, penaltyRate, 1)
		}
		if in.PriorInterestFrom != nil {
			from := civilDate(*in.PriorInterestFrom)
			interestFrom = &from
			daysWithInterest = daysBetween(from, paymentDate)
		} else {
			from := dueDate
			interestFrom = &from
			daysWithInterest = lateDays - graceDays
			if daysWithInterest < 0 {
				daysWithInterest = 0
			}
		}
	}

	interestTotal := roundHalfUpMicro(p, dailyRate, daysWithInterest)
	penaltyOutstanding := penaltyTotal - in.PriorPenaltyPaidCents
	if penaltyOutstanding < 0 {
		penaltyOutstanding = 0
	}
	bruto := p + penaltyOutstanding + interestTotal

	discountEligible := onTime
	var discount int64
	totalDue := bruto
	if discountEligible && discountRate > 0 {
		discount = roundHalfUpMicro(p, discountRate, 1)
		if discount > p {
			discount = p
		}
		withDiscount := bruto - discount
		if withDiscount < 0 {
			withDiscount = 0
		}
		if full || in.PaymentAmountCents >= withDiscount {
			totalDue = withDiscount
		} else {
			discount = 0
			totalDue = bruto
		}
	}

	if full {
		in.PaymentAmountCents = totalDue
	}
	if in.PaymentAmountCents > totalDue {
		return SettlementResult{}, ErrOverpayment
	}

	remaining := in.PaymentAmountCents
	penaltyPaid := minInt64(remaining, penaltyOutstanding)
	remaining -= penaltyPaid
	interestPaid := minInt64(remaining, interestTotal)
	remaining -= interestPaid
	principalPaid := remaining
	if principalPaid+discount > p {
		principalPaid = p - discount
	}
	principalAfter := p - principalPaid - discount

	return SettlementResult{
		RuleID:              ruleID,
		RuleVersion:         ruleVersion,
		DaysLate:            lateDays,
		GraceDays:           graceDays,
		InterestFrom:        interestFrom,
		PenaltyTotal:        penaltyTotal,
		InterestTotal:       interestTotal,
		DiscountTotal:       discount,
		PenaltyPaid:         penaltyPaid,
		InterestPaid:        interestPaid,
		PrincipalPaid:       principalPaid,
		PrincipalWrittenOff: discount,
		ChargesPaid:         penaltyPaid + interestPaid,
		TotalDue:            totalDue,
		PrincipalAfter:      principalAfter,
	}, nil
}
