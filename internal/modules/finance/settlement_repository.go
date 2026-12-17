package finance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// asUniqueViolation reconhece a violação de uma constraint UNIQUE específica
// (código 23505 do Postgres) sem ambiguidade com outras falhas de inserção.
func asUniqueViolation(err error, constraint string) (*pgconn.PgError, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint {
		return pgErr, true
	}
	return nil, false
}

var (
	// ErrChargeRuleOverlap é devolvido quando a vigência da regra colide com
	// outra do mesmo escopo (EXCLUDE do banco, ADR 0058 §1.2).
	ErrChargeRuleOverlap = errors.New("vigência de regra de encargo colide com outra regra do mesmo escopo")
	// ErrInvalidRate cobre taxa fora do intervalo aceito pelo domínio.
	ErrInvalidRate = errors.New("taxa inválida")
)

// microsToNumeric converte partes-por-milhão (escala de ChargeRule.*Micros)
// para o literal numeric(18,6) do banco, sem passar por float.
func microsToNumeric(micros int64) (string, error) {
	if micros < 0 {
		return "", ErrInvalidRate
	}
	whole := micros / rateScale
	frac := micros % rateScale
	return fmt.Sprintf("%d.%06d", whole, frac), nil
}

func numericToMicros(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, ErrInvalidRate
	}
	parts := strings.SplitN(value, ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, ErrInvalidRate
	}
	frac := "000000"
	if len(parts) == 2 {
		frac = parts[1]
		if len(frac) > 6 {
			return 0, ErrInvalidRate
		}
		frac += strings.Repeat("0", 6-len(frac))
	}
	fraction, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidRate
	}
	if whole > math.MaxInt64/rateScale {
		return 0, ErrInvalidRate
	}
	return whole*rateScale + fraction, nil
}

// CreateChargeRule grava uma regra de encargo datada (ADR 0058 §1.2). A
// exclusão de vigência sobreposta é garantida pelo banco (EXCLUDE USING
// gist, migration 0059); aqui só se traduz o erro de constraint.
func (r *Repository) CreateChargeRule(ctx context.Context, rule ChargeRule) (ChargeRule, error) {
	tenantID, err := tenantFor(ctx, rule.TenantID)
	if err != nil {
		return ChargeRule{}, err
	}
	if rule.Direction != "receivable" && rule.Direction != "payable" {
		return ChargeRule{}, ErrInvalidReasonCode
	}
	daily, err := microsToNumeric(rule.DailyInterestRateMicros)
	if err != nil {
		return ChargeRule{}, err
	}
	penalty, err := microsToNumeric(rule.PenaltyRateMicros)
	if err != nil {
		return ChargeRule{}, err
	}
	discount, err := microsToNumeric(rule.DiscountRateMicros)
	if err != nil {
		return ChargeRule{}, err
	}
	if rule.GraceDays < 0 {
		return ChargeRule{}, ErrInvalidRate
	}
	rule.TenantID = tenantID
	var result ChargeRule
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO finance.charge_rule
				(tenant_id,company_id,direction,daily_interest_rate,grace_days,penalty_rate,discount_rate,valid_from,valid_to)
			VALUES ($1,$2,$3,$4::numeric,$5,$6::numeric,$7::numeric,$8,$9)
			RETURNING `+chargeRuleColumns, tenantID, optionalUUID(rule.CompanyID), rule.Direction, daily,
			rule.GraceDays, penalty, discount, rule.ValidFrom, optionalDate(rule.ValidTo)).
			Scan(chargeRuleScanTargets(&result)...)
	})
	if err != nil {
		if strings.Contains(err.Error(), "charge_rule_no_overlap") {
			return ChargeRule{}, ErrChargeRuleOverlap
		}
		return ChargeRule{}, fmt.Errorf("criar regra de encargo: %w", err)
	}
	return result, nil
}

const chargeRuleColumns = `id,tenant_id,COALESCE(company_id,'00000000-0000-0000-0000-000000000000'::uuid),direction,
	daily_interest_rate::text,penalty_rate::text,discount_rate::text,grace_days,valid_from,valid_to,version`

func chargeRuleScanTargets(item *ChargeRule) []any {
	return []any{&item.ID, &item.TenantID, &item.CompanyID, &item.Direction,
		&scanHolder{&item.DailyInterestRateMicros}, &scanHolder{&item.PenaltyRateMicros}, &scanHolder{&item.DiscountRateMicros},
		&item.GraceDays, &item.ValidFrom, &item.ValidTo, &item.Version}
}

// scanHolder converte a coluna numeric(18,6) (texto) para micros direto no
// Scan, sem round-trip manual em cada chamador.
type scanHolder struct {
	target *int64
}

func (h *scanHolder) Scan(src any) error {
	var text string
	switch v := src.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	case nil:
		*h.target = 0
		return nil
	default:
		return fmt.Errorf("tipo inesperado para taxa: %T", src)
	}
	micros, err := numericToMicros(text)
	if err != nil {
		return err
	}
	*h.target = micros
	return nil
}

func optionalDate(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// resolveChargeRule busca a regra vigente na data do pagamento, pelo tenant,
// direção e, com precedência, pelo CNPJ (ADR 0058 §2.2): regra do CNPJ vence
// a do tenant; dentro do mesmo escopo, vence a de valid_from mais recente.
// onDate é o instante do pagamento e o dia considerado é o civil de
// America/Sao_Paulo, nunca o dia UTC: às 21:00 BRT o dia UTC já virou e a
// baixa pegaria a regra do dia seguinte. Sem regra vigente, devolve (nil,
// nil): encargos zero, rule_id null.
func resolveChargeRule(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, direction string, companyID uuid.UUID, onDate time.Time) (*ChargeRule, error) {
	rows, err := tx.Query(ctx, `
		SELECT `+chargeRuleColumns+`
		FROM finance.charge_rule
		WHERE tenant_id=$1 AND direction=$2
		  AND valid_from <= (($3::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date
		  AND (valid_to IS NULL OR valid_to >= (($3::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date)
		  AND (company_id = $4 OR company_id IS NULL)
		ORDER BY (company_id IS NOT NULL) DESC, valid_from DESC
		LIMIT 1`, tenantID, direction, onDate, optionalUUID(companyID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var item ChargeRule
	if err := rows.Scan(chargeRuleScanTargets(&item)...); err != nil {
		return nil, err
	}
	return &item, rows.Err()
}

// installmentPrincipalBefore calcula o saldo de principal residual de uma
// parcela dentro da MESMA transação que vai usar o valor para decidir uma
// baixa (precisa do FOR UPDATE do chamador para travar contra baixas
// concorrentes). Usa a definição única installmentPrincipalReductionSQL
// (repository.go), a mesma de ListInstallmentBalances, GetTitleBalance e
// ProjectCashFlow: por pagamento, baixas com settlement usam o principal
// líquido de desconto (principal_paid+principal_written_off), baixas legadas
// sem settlement caem para payment.principal_amount; soma independente de
// ordem de paid_at/gravação (rework #5, achado P2.1: PreviewInstallmentSettlement
// e SettleInstallment ainda usavam SUM(principal_amount) puro, permitindo nova
// baixa sobre parcela já quitada via desconto).
func installmentPrincipalBefore(ctx context.Context, tx pgx.Tx, tenantID, installmentID uuid.UUID, installmentAmount int64) (int64, error) {
	var reductionText *string
	if err := tx.QueryRow(ctx, `
		SELECT reduction.total::text
		FROM (SELECT $1::uuid AS tenant_id, $2::uuid AS id) i
		LEFT JOIN LATERAL (`+installmentPrincipalReductionSQL+`) reduction ON reduction.installment_id=i.id`,
		tenantID, installmentID).Scan(&reductionText); err != nil {
		return 0, err
	}
	var reduction int64
	if reductionText != nil {
		var convErr error
		reduction, convErr = numericToCents(*reductionText)
		if convErr != nil {
			return 0, convErr
		}
	}
	principalBefore := installmentAmount - reduction
	if principalBefore < 0 {
		principalBefore = 0
	}
	return principalBefore, nil
}

// PreviewInstallmentSettlement calcula a composição oficial (principal, multa,
// juros, desconto, total devido) que uma baixa com paymentAmountCents em
// paidAt produziria, SEM gravar nada (F1b, parecer do Analista sobre o P2 da
// quitação de AR: ADR 0058 exige a prévia antes da confirmação). Reaproveita
// exatamente resolveChargeRule e ComputeSettlement — a mesma fórmula de
// SettleInstallment — então "preview == baixa real" é a invariante provada em
// teste; esta função nunca chama lockFinanceKey nem grava payment/settlement.
// Mesmos erros de SettleInstallment: ErrNotFound (parcela fora do tenant/
// escopo, via requireInstallmentScope), ErrNoPrincipalBalance,
// ErrOverpayment, ErrInvalidAmount.
// Um valor nil solicita a quitação total.
func (r *Repository) PreviewInstallmentSettlement(ctx context.Context, titleID, installmentID uuid.UUID, paymentAmountCents *int64, paidAt time.Time) (SettlementResult, int64, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return SettlementResult{}, 0, err
	}
	if installmentID == uuid.Nil {
		return SettlementResult{}, 0, ErrNotFound
	}
	var amountCents int64
	if paymentAmountCents != nil {
		amountCents = *paymentAmountCents
		if err := validateAmount(amountCents, true); err != nil {
			return SettlementResult{}, 0, err
		}
	}
	if paidAt.IsZero() {
		paidAt = time.Now()
	}

	var result SettlementResult
	var principalBefore int64
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireInstallmentScope(ctx, tx, tenantID, installmentID); err != nil {
			return err
		}

		var installmentAmountText, direction, companyIDText string
		var dueDate time.Time
		row := tx.QueryRow(ctx, `
			SELECT i.amount::text, i.due_date, t.direction,
			       COALESCE(t.company_id,'00000000-0000-0000-0000-000000000000'::uuid)::text
			FROM finance.installment i JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			WHERE i.tenant_id=$1 AND i.id=$2 AND i.title_id=$3`, tenantID, installmentID, titleID)
		if scanErr := row.Scan(&installmentAmountText, &dueDate, &direction, &companyIDText); scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return scanErr
		}
		installmentAmount, convErr := numericToCents(installmentAmountText)
		if convErr != nil {
			return convErr
		}
		companyID, convErr := uuid.Parse(companyIDText)
		if convErr != nil {
			return convErr
		}

		principalBefore, convErr = installmentPrincipalBefore(ctx, tx, tenantID, installmentID, installmentAmount)
		if convErr != nil {
			return convErr
		}
		if principalBefore <= 0 {
			return ErrNoPrincipalBalance
		}

		var priorPenaltyTotal, priorPenaltyPaid int64
		var priorInterestFrom *time.Time
		priorRow := tx.QueryRow(ctx, `SELECT `+settlementColumns+` FROM finance.settlement s
			WHERE s.tenant_id=$1 AND s.installment_id=$2
			  AND NOT EXISTS (SELECT 1 FROM finance.payment_reversal r WHERE r.tenant_id=s.tenant_id AND r.payment_id=s.payment_id)
			ORDER BY s.paid_at DESC, s.id DESC LIMIT 1`, tenantID, installmentID)
		priorSettlement, priorErr := scanSettlement(priorRow)
		if priorErr == nil {
			priorPenaltyTotal = priorSettlement.PenaltyTotalCents
			priorPenaltyPaid = priorSettlement.PenaltyPaidCents
			priorInterestFrom = &priorSettlement.PaidAt
		} else if !errors.Is(priorErr, pgx.ErrNoRows) {
			return priorErr
		}

		rule, ruleErr := resolveChargeRule(ctx, tx, tenantID, direction, companyID, paidAt)
		if ruleErr != nil {
			return ruleErr
		}

		computed, computeErr := computeSettlement(SettlementInput{
			PrincipalBefore:        principalBefore,
			DueDate:                dueDate,
			PaymentDate:            paidAt,
			PaymentAmountCents:     amountCents,
			Rule:                   rule,
			PriorPenaltyTotalCents: priorPenaltyTotal,
			PriorPenaltyPaidCents:  priorPenaltyPaid,
			PriorInterestFrom:      priorInterestFrom,
		}, paymentAmountCents == nil)
		if computeErr != nil {
			return computeErr
		}
		result = computed
		return nil
	})
	if err != nil {
		return SettlementResult{}, 0, err
	}
	return result, principalBefore, nil
}

// Settlement é a composição append-only de uma baixa (ADR 0058 §1.2/§2.4).
type Settlement struct {
	ID, TenantID, PaymentID, InstallmentID                        uuid.UUID
	RuleID                                                        uuid.UUID
	RuleVersion                                                   int
	PaymentAmountCents, PrincipalBeforeCents, PrincipalAfterCents int64
	PenaltyTotalCents, InterestTotalCents, DiscountTotalCents     int64
	PenaltyPaidCents, InterestPaidCents, PrincipalPaidCents       int64
	PrincipalWrittenOffCents, ChargesPaidCents, TotalDueCents     int64
	DaysLate, GraceDays                                           int
	InterestFrom                                                  *time.Time
	PaidAt, ComputedAt                                            time.Time
	// Method, Reference, BankAccountID e CashSessionID vêm de finance.payment
	// (ADR 0058 §8, fatia de contrato do histórico) e só são preenchidos por
	// ListTitleSettlements, que faz o JOIN; demais consultas deixam-os zerados.
	Method, Reference            string
	BankAccountID, CashSessionID uuid.UUID
	// Reversal é o estorno auditado da baixa (ADR 0066 §7.2); preenchido só
	// por ListTitleSettlements, nil quando a baixa nunca foi estornada.
	Reversal *PaymentReversal
}

const settlementColumns = `id,tenant_id,payment_id,installment_id,
	COALESCE(rule_id,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(rule_version,0),
	(payment_amount*100)::bigint,(principal_before*100)::bigint,(principal_after*100)::bigint,
	(penalty_total*100)::bigint,(interest_total*100)::bigint,(discount_total*100)::bigint,
	(penalty_paid*100)::bigint,(interest_paid*100)::bigint,(principal_paid*100)::bigint,
	(principal_written_off*100)::bigint,(charges_paid*100)::bigint,(total_due*100)::bigint,
	days_late,grace_days,interest_from,paid_at,computed_at`

func scanSettlement(row pgx.Row) (Settlement, error) {
	var item Settlement
	err := row.Scan(&item.ID, &item.TenantID, &item.PaymentID, &item.InstallmentID,
		&item.RuleID, &item.RuleVersion,
		&item.PaymentAmountCents, &item.PrincipalBeforeCents, &item.PrincipalAfterCents,
		&item.PenaltyTotalCents, &item.InterestTotalCents, &item.DiscountTotalCents,
		&item.PenaltyPaidCents, &item.InterestPaidCents, &item.PrincipalPaidCents,
		&item.PrincipalWrittenOffCents, &item.ChargesPaidCents, &item.TotalDueCents,
		&item.DaysLate, &item.GraceDays, &item.InterestFrom, &item.PaidAt, &item.ComputedAt)
	return item, err
}

// scanSettlementWithPayment lê as mesmas colunas de scanSettlement mais os
// campos do payment (method, reference, bank_account_id, cash_session_id)
// trazidos pelo JOIN de ListTitleSettlements.
func scanSettlementWithPayment(row pgx.Row) (Settlement, error) {
	var item Settlement
	var reversalID *uuid.UUID
	var reversalReasonCode *string
	var reversalAmountCents, reversalPrincipalRestoredCents *int64
	var reversalReversedAt *time.Time
	err := row.Scan(&item.ID, &item.TenantID, &item.PaymentID, &item.InstallmentID,
		&item.RuleID, &item.RuleVersion,
		&item.PaymentAmountCents, &item.PrincipalBeforeCents, &item.PrincipalAfterCents,
		&item.PenaltyTotalCents, &item.InterestTotalCents, &item.DiscountTotalCents,
		&item.PenaltyPaidCents, &item.InterestPaidCents, &item.PrincipalPaidCents,
		&item.PrincipalWrittenOffCents, &item.ChargesPaidCents, &item.TotalDueCents,
		&item.DaysLate, &item.GraceDays, &item.InterestFrom, &item.PaidAt, &item.ComputedAt,
		&item.Method, &item.Reference, &item.BankAccountID, &item.CashSessionID,
		&reversalID, &reversalReasonCode, &reversalAmountCents, &reversalPrincipalRestoredCents, &reversalReversedAt)
	if err != nil {
		return item, err
	}
	if reversalID != nil {
		item.Reversal = &PaymentReversal{
			ID:                         *reversalID,
			TenantID:                   item.TenantID,
			PaymentID:                  item.PaymentID,
			InstallmentID:              item.InstallmentID,
			ReasonCode:                 *reversalReasonCode,
			PaymentAmountReversedCents: *reversalAmountCents,
			PrincipalRestoredCents:     *reversalPrincipalRestoredCents,
			ReversedAt:                 *reversalReversedAt,
		}
	}
	return item, nil
}

// SettleInstallment executa a baixa determinística de uma parcela (ADR 0058
// §2): resolve a regra vigente pela data do pagamento, calcula multa, juros
// e desconto, grava payment+settlement na mesma transação e deriva o status
// da parcela e do título a partir do saldo de principal. Idempotente por
// Idempotency-Key: repetir a mesma chave com o mesmo corpo devolve o mesmo
// payment_id sem duplicar (AC-06); corpo diferente é ErrIdempotencyConflict.
func (r *Repository) SettleInstallment(ctx context.Context, idempotencyKeyValue string, installmentID uuid.UUID, paymentAmountCents int64, paidAt time.Time, method, reference string, bankAccountID, cashSessionID uuid.UUID, approvalID ...uuid.UUID) (Payment, Settlement, error) {
	var approval uuid.UUID
	if len(approvalID) > 0 {
		approval = approvalID[0]
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Payment{}, Settlement{}, err
	}
	if installmentID == uuid.Nil {
		return Payment{}, Settlement{}, ErrNotFound
	}
	if err := validateAmount(paymentAmountCents, true); err != nil {
		return Payment{}, Settlement{}, err
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return Payment{}, Settlement{}, err
	}
	paidAtExplicit := !paidAt.IsZero()
	if paidAt.IsZero() {
		paidAt = time.Now()
	}
	var resultPayment Payment
	var resultSettlement Settlement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, financePaymentReleaseLock, key); err != nil {
			return err
		}
		var txErr error
		resultPayment, resultSettlement, txErr = settleInstallmentTx(ctx, tx, tenantID, key, installmentID, paymentAmountCents, paidAt, paidAtExplicit, method, reference, bankAccountID, cashSessionID, approval)
		return txErr
	})
	if err != nil {
		return Payment{}, Settlement{}, err
	}
	return resultPayment, resultSettlement, nil
}

// settleInstallmentTx é o corpo transacional da baixa, sem abrir transação
// nem adquirir o lock canônico (o chamador já o detém no mesmo tx).
func settleInstallmentTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, installmentID uuid.UUID, paymentAmountCents int64, paidAt time.Time, paidAtExplicit bool, method, reference string, bankAccountID, cashSessionID, approval uuid.UUID) (Payment, Settlement, error) {
	var resultPayment Payment
	var resultSettlement Settlement
	err := func() error {
		if err := requireInstallmentScope(ctx, tx, tenantID, installmentID); err != nil {
			return err
		}
		titleCompany, err := installmentCompanyID(ctx, tx, tenantID, installmentID)
		if err != nil {
			return err
		}
		existing, err := paymentByKey(ctx, tx, tenantID, key)
		if err == nil {
			if err := requirePaymentReferencesScope(ctx, tx, tenantID, existing.CashSessionID, existing.BankAccountID, titleCompany); err != nil {
				return err
			}
			resultPayment = existing
			settlementRow, settlementErr := scanSettlement(tx.QueryRow(ctx,
				`SELECT `+settlementColumns+` FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`, tenantID, existing.ID))
			if settlementErr != nil {
				return settlementErr
			}
			resultSettlement = settlementRow
			// Comparação completa do corpo (rework #5, achado P2.2: duas
			// retomadas concorrentes com a mesma chave mas method diferente
			// retornavam 201 duas vezes porque só installment_id/amount eram
			// comparados). O lockFinanceKey acima serializa as transações
			// concorrentes por tenant+chave, então a segunda sempre enxerga o
			// payment já commitado da primeira antes de decidir.
			if existing.InstallmentID != installmentID || existing.AmountCents != paymentAmountCents ||
				existing.BankAccountID != bankAccountID || existing.CashSessionID != cashSessionID ||
				existing.Method != method || existing.Reference != reference || existing.ApprovalID != approval ||
				(paidAtExplicit && !paidAt.Truncate(time.Microsecond).Equal(existing.PaidAt)) {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		if err := requirePaymentReferencesScope(ctx, tx, tenantID, cashSessionID, bankAccountID, titleCompany); err != nil {
			return err
		}
		if err := requireActiveBankAccountForNewWrite(ctx, tx, tenantID, bankAccountID, titleCompany); err != nil {
			return err
		}
		if cashSessionID != uuid.Nil {
			if err := requireOpenCashSession(ctx, tx, tenantID, cashSessionID); err != nil {
				return err
			}
		}

		var installmentAmountText, titleID, companyIDText string
		var direction string
		var installmentVersion int
		row := tx.QueryRow(ctx, `
			SELECT i.amount::text, i.title_id::text, t.direction, i.version,
			       COALESCE(t.company_id,'00000000-0000-0000-0000-000000000000'::uuid)::text
			FROM finance.installment i JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			WHERE i.tenant_id=$1 AND i.id=$2 FOR UPDATE`, tenantID, installmentID)
		if scanErr := row.Scan(&installmentAmountText, &titleID, &direction, &installmentVersion, &companyIDText); scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return scanErr
		}
		installmentAmount, convErr := numericToCents(installmentAmountText)
		if convErr != nil {
			return convErr
		}
		titleUUID, convErr := uuid.Parse(titleID)
		if convErr != nil {
			return convErr
		}
		companyID, convErr := uuid.Parse(companyIDText)
		if convErr != nil {
			return convErr
		}

		// Checagem de consumo da aprovação dentro da mesma seção crítica que
		// trava a parcela (FOR UPDATE acima): duas retomadas com chaves de
		// idempotência diferentes para a mesma aprovação serializam aqui, e a
		// perdedora recebe APPROVAL_ALREADY_USED em vez de um conflito de
		// saldo que mascararia a causa real.
		if approval != uuid.Nil {
			var alreadyUsed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2)`,
				tenantID, approval).Scan(&alreadyUsed); err != nil {
				return err
			}
			if alreadyUsed {
				return ErrApprovalAlreadyUsed
			}
		}

		principalBefore, convErr := installmentPrincipalBefore(ctx, tx, tenantID, installmentID, installmentAmount)
		if convErr != nil {
			return convErr
		}
		if principalBefore <= 0 {
			return ErrNoPrincipalBalance
		}

		var dueDate time.Time
		if err := tx.QueryRow(ctx, `SELECT due_date FROM finance.installment WHERE tenant_id=$1 AND id=$2`, tenantID, installmentID).Scan(&dueDate); err != nil {
			return err
		}

		// Último settlement da parcela: penalty_total/penalty_paid já
		// acumulados e interest_from da última baixa (ADR §2.3).
		var priorPenaltyTotal, priorPenaltyPaid int64
		var priorInterestFrom *time.Time
		priorRow := tx.QueryRow(ctx, `SELECT `+settlementColumns+` FROM finance.settlement s
			WHERE s.tenant_id=$1 AND s.installment_id=$2
			  AND NOT EXISTS (SELECT 1 FROM finance.payment_reversal r WHERE r.tenant_id=s.tenant_id AND r.payment_id=s.payment_id)
			ORDER BY s.paid_at DESC, s.id DESC LIMIT 1`, tenantID, installmentID)
		priorSettlement, priorErr := scanSettlement(priorRow)
		if priorErr == nil {
			priorPenaltyTotal = priorSettlement.PenaltyTotalCents
			priorPenaltyPaid = priorSettlement.PenaltyPaidCents
			priorInterestFrom = &priorSettlement.PaidAt
		} else if !errors.Is(priorErr, pgx.ErrNoRows) {
			return priorErr
		}

		rule, ruleErr := resolveChargeRule(ctx, tx, tenantID, direction, companyID, paidAt)
		if ruleErr != nil {
			return ruleErr
		}

		computed, computeErr := ComputeSettlement(SettlementInput{
			PrincipalBefore:        principalBefore,
			DueDate:                dueDate,
			PaymentDate:            paidAt,
			PaymentAmountCents:     paymentAmountCents,
			Rule:                   rule,
			PriorPenaltyTotalCents: priorPenaltyTotal,
			PriorPenaltyPaidCents:  priorPenaltyPaid,
			PriorInterestFrom:      priorInterestFrom,
		})
		if computeErr != nil {
			return computeErr
		}

		amountNumeric, convErr := centsToNumeric(paymentAmountCents)
		if convErr != nil {
			return convErr
		}
		principalPaidNumeric, convErr := centsToNumeric(computed.PrincipalPaid)
		if convErr != nil {
			return convErr
		}
		payment, err := scanPayment(tx.QueryRow(ctx, `
			INSERT INTO finance.payment (tenant_id,installment_id,bank_account_id,amount,principal_amount,paid_at,method,reference,idempotency_key,session_id,approval_id)
			VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6,$7,$8,$9,$10,$11)
			RETURNING `+paymentColumns, tenantID, installmentID, optionalUUID(bankAccountID), amountNumeric,
			principalPaidNumeric, paidAt, method, optionalString(reference), key, optionalUUID(cashSessionID), optionalUUID(approval)))
		if pgErr, ok := asUniqueViolation(err, "payment_tenant_approval_uq"); ok {
			_ = pgErr
			return ErrApprovalAlreadyUsed
		}
		if err != nil {
			return fmt.Errorf("gravar pagamento da baixa: %w", err)
		}

		penaltyTotalNumeric, _ := centsToNumeric(computed.PenaltyTotal)
		interestTotalNumeric, _ := centsToNumeric(computed.InterestTotal)
		discountTotalNumeric, _ := centsToNumeric(computed.DiscountTotal)
		penaltyPaidNumeric, _ := centsToNumeric(computed.PenaltyPaid)
		interestPaidNumeric, _ := centsToNumeric(computed.InterestPaid)
		writtenOffNumeric, _ := centsToNumeric(computed.PrincipalWrittenOff)
		chargesPaidNumeric, _ := centsToNumeric(computed.ChargesPaid)
		totalDueNumeric, _ := centsToNumeric(computed.TotalDue)
		principalBeforeNumeric, _ := centsToNumeric(principalBefore)
		principalAfterNumeric, _ := centsToNumeric(computed.PrincipalAfter)

		settlementRow, err := scanSettlement(tx.QueryRow(ctx, `
			INSERT INTO finance.settlement
				(tenant_id,payment_id,installment_id,payment_amount,principal_before,principal_after,
				 penalty_total,interest_total,discount_total,penalty_paid,interest_paid,principal_paid,
				 principal_written_off,charges_paid,total_due,rule_id,rule_version,days_late,grace_days,interest_from,paid_at)
			VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11::numeric,
				 $12::numeric,$13::numeric,$14::numeric,$15::numeric,$16,$17,$18,$19,$20,$21)
			RETURNING `+settlementColumns, tenantID, payment.ID, installmentID, amountNumeric, principalBeforeNumeric,
			principalAfterNumeric, penaltyTotalNumeric, interestTotalNumeric, discountTotalNumeric, penaltyPaidNumeric,
			interestPaidNumeric, principalPaidNumeric, writtenOffNumeric, chargesPaidNumeric, totalDueNumeric,
			optionalUUID(derefUUID(computed.RuleID)), derefInt(computed.RuleVersion), computed.DaysLate, computed.GraceDays,
			optionalTime(computed.InterestFrom), paidAt))
		if err != nil {
			return fmt.Errorf("gravar settlement: %w", err)
		}

		newStatus := "open"
		if computed.PrincipalAfter == 0 {
			newStatus = "paid"
		} else if computed.PrincipalAfter < installmentAmount {
			newStatus = "partially_paid"
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.installment SET status=$1, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$2 AND id=$3`, newStatus, tenantID, installmentID); err != nil {
			return err
		}

		var titleStatus string
		if err := tx.QueryRow(ctx, `
			SELECT CASE
				WHEN count(*) = count(*) FILTER (WHERE i.status = 'paid') THEN 'paid'
				WHEN count(*) FILTER (WHERE i.status IN ('paid','partially_paid')) > 0 THEN 'partially_paid'
				ELSE 'open'
			END
			FROM finance.installment i WHERE i.tenant_id=$1 AND i.title_id=$2`, tenantID, titleUUID).Scan(&titleStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.title SET status=$1, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$2 AND id=$3 AND status <> $1`, titleStatus, tenantID, titleUUID); err != nil {
			return err
		}

		detail := fmt.Sprintf(`{"installment_id":%q,"payment_id":%q,"amount_cents":%d,"principal_paid_cents":%d,"charges_paid_cents":%d,"status":%q}`,
			installmentID, payment.ID, paymentAmountCents, computed.PrincipalPaid, computed.ChargesPaid, newStatus)
		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.installment.settled",
			ResourceType:   "finance.installment",
			ResourceID:     installmentID,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(detail),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}

		resultPayment = payment
		resultSettlement = settlementRow
		return nil
	}()
	if err != nil {
		return Payment{}, Settlement{}, err
	}
	return resultPayment, resultSettlement, nil
}

func derefUUID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
func derefInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
func optionalTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// ListTitleSettlements devolve, paginado, o histórico de baixas de todas as
// parcelas de um título (ADR 0058 §2.4/§8), em ordem estável de paid_at,id.
// Usa uma única query com subconsulta em finance.installment, sem N+1; a RLS
// por tenant continua valendo nas duas tabelas. A existência do título é
// validada pelo chamador (GET devolve 404 quando não pertence ao tenant).
func (r *Repository) ListTitleSettlements(ctx context.Context, titleID uuid.UUID, limit, offset int) ([]Settlement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if titleID == uuid.Nil {
		return nil, ErrNotFound
	}
	if offset < 0 {
		offset = 0
	}
	const settlementColumnsWithPayment = `s.id,s.tenant_id,s.payment_id,s.installment_id,
		COALESCE(s.rule_id,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(s.rule_version,0),
		(s.payment_amount*100)::bigint,(s.principal_before*100)::bigint,(s.principal_after*100)::bigint,
		(s.penalty_total*100)::bigint,(s.interest_total*100)::bigint,(s.discount_total*100)::bigint,
		(s.penalty_paid*100)::bigint,(s.interest_paid*100)::bigint,(s.principal_paid*100)::bigint,
		(s.principal_written_off*100)::bigint,(s.charges_paid*100)::bigint,(s.total_due*100)::bigint,
		s.days_late,s.grace_days,s.interest_from,s.paid_at,s.computed_at,
		p.method,COALESCE(p.reference,''),
		COALESCE(p.bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid),
		COALESCE(p.session_id,'00000000-0000-0000-0000-000000000000'::uuid),
		r.id,r.reason_code,(r.payment_amount_reversed*100)::bigint,(r.principal_restored*100)::bigint,r.reversed_at`
	result := []Settlement{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScopeOrEmpty(ctx, tx, tenantID, titleID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+settlementColumnsWithPayment+` FROM finance.settlement s
			JOIN finance.payment p ON p.tenant_id=s.tenant_id AND p.id=s.payment_id
			LEFT JOIN finance.payment_reversal r ON r.tenant_id=s.tenant_id AND r.payment_id=s.payment_id
			WHERE s.tenant_id=$1
			  AND s.installment_id IN (
				SELECT id FROM finance.installment WHERE tenant_id=$1 AND title_id=$2
			  )
			ORDER BY s.paid_at, s.id LIMIT $3 OFFSET $4`, tenantID, titleID, listLimit(limit), offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanSettlementWithPayment(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar baixas do título: %w", err)
	}
	return result, nil
}

// ListSettlementsByInstallment devolve o histórico de baixas de uma parcela
// em ordem de paid_at,id (ADR 0058 §2.4); usado por
// GET /titles/{id}/settlements.
func (r *Repository) ListSettlementsByInstallment(ctx context.Context, installmentID uuid.UUID) ([]Settlement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []Settlement{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+settlementColumns+` FROM finance.settlement
			WHERE tenant_id=$1 AND installment_id=$2 ORDER BY paid_at, id`, tenantID, installmentID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanSettlement(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar baixas: %w", err)
	}
	return result, nil
}
