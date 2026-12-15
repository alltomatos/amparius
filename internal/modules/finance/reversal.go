package finance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
)

// Erros específicos do estorno auditado de baixa (ADR 0066).
var (
	// ErrReversalAlreadyExists é devolvido quando o pagamento já foi
	// estornado (ADR 0066 P1: um estorno integral por payment).
	ErrReversalAlreadyExists = errors.New("pagamento já estornado")
	// ErrReversalNotLatest é devolvido quando o pagamento não é a última
	// baixa não estornada da parcela (ADR 0066 P5, ordem LIFO).
	ErrReversalNotLatest = errors.New("somente a última baixa não estornada da parcela pode ser estornada")
	// ErrReversalCashSessionInBatch é devolvido quando a sessão de caixa do
	// pagamento está vinculada a um lote de conferência ainda ativo (ADR
	// 0066 P4).
	ErrReversalCashSessionInBatch = errors.New("sessão de caixa do pagamento está em lote de conferência ativo")
)

// financeReversalReasonCodes é a lista fechada de motivos de estorno (ADR
// 0066 §1.2 / domínio finance_reversal_reason). Validada aqui além do
// gatilho de banco para devolver 400 antes de abrir transação.
var financeReversalReasonCodes = map[string]struct{}{
	"duplicidade":         {},
	"valor_incorreto":     {},
	"forma_incorreta":     {},
	"conta_incorreta":     {},
	"erro_operacional":    {},
	"solicitacao_cliente": {},
	"outro":               {},
}

const financeReversalNoteMaxLen = 500

// PaymentReversal é o estorno auditado de uma baixa (finance.payment_reversal,
// ADR 0066 §1.1). Note nunca é incluído em log, auditoria ou evento de
// domínio (dado livre, pode conter PII).
type PaymentReversal struct {
	ID, TenantID, PaymentID, InstallmentID, SettlementID uuid.UUID
	ReasonCode                                           string
	PaymentAmountReversedCents                           int64
	PenaltyReversedCents                                 int64
	InterestReversedCents                                int64
	PrincipalReversedCents                               int64
	WrittenOffReversedCents                              int64
	PrincipalRestoredCents                               int64
	PrincipalBeforeCents                                 int64
	PrincipalAfterCents                                  int64
	IdempotencyKey                                       string
	ReversedBy                                           uuid.UUID
	ReversedAt                                           time.Time
	CreatedAt                                            time.Time
}

const paymentReversalColumns = `id,tenant_id,payment_id,installment_id,
	COALESCE(settlement_id,'00000000-0000-0000-0000-000000000000'::uuid),reason_code,idempotency_key,
	(payment_amount_reversed*100)::bigint,(penalty_reversed*100)::bigint,(interest_reversed*100)::bigint,
	(principal_reversed*100)::bigint,(written_off_reversed*100)::bigint,(principal_restored*100)::bigint,
	(principal_before*100)::bigint,(principal_after*100)::bigint,
	reversed_by,reversed_at,created_at`

func scanPaymentReversal(row pgx.Row) (PaymentReversal, error) {
	var item PaymentReversal
	err := row.Scan(&item.ID, &item.TenantID, &item.PaymentID, &item.InstallmentID, &item.SettlementID, &item.ReasonCode, &item.IdempotencyKey,
		&item.PaymentAmountReversedCents, &item.PenaltyReversedCents, &item.InterestReversedCents,
		&item.PrincipalReversedCents, &item.WrittenOffReversedCents, &item.PrincipalRestoredCents,
		&item.PrincipalBeforeCents, &item.PrincipalAfterCents,
		&item.ReversedBy, &item.ReversedAt, &item.CreatedAt)
	return item, err
}

func reversalByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (PaymentReversal, error) {
	return scanPaymentReversal(tx.QueryRow(ctx,
		`SELECT `+paymentReversalColumns+` FROM finance.payment_reversal WHERE tenant_id=$1 AND idempotency_key=$2`,
		tenantID, key))
}

// reversalNoteByKey lê somente a nota do estorno já gravado para comparação
// de replay idempotente (P2.2). Nunca exposta fora deste pacote: note não
// entra em log/auditoria/evento (ADR 0066 §1.2).
func reversalNoteByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (string, error) {
	var note *string
	err := tx.QueryRow(ctx,
		`SELECT note FROM finance.payment_reversal WHERE tenant_id=$1 AND idempotency_key=$2`,
		tenantID, key).Scan(&note)
	if err != nil {
		return "", err
	}
	if note == nil {
		return "", nil
	}
	return *note, nil
}

func paymentByID(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (Payment, error) {
	return scanPayment(tx.QueryRow(ctx, `SELECT `+paymentColumns+
		` FROM finance.payment WHERE tenant_id=$1 AND id=$2`, tenantID, id))
}

// ReversePayment estorna integralmente uma baixa (ADR 0066, fatia F2: só
// reversão integral, P1). Exige a última baixa não estornada da parcela em
// ordem paid_at DESC, id DESC (P5); bloqueia quando a sessão de caixa do
// pagamento está em lote de conferência ativo (P4); grava reversed_at só com
// hora do servidor (P6). Idempotente por Idempotency-Key: repetir a mesma
// chave com o mesmo payment_id/reason_code devolve o mesmo estorno; chave
// repetida com corpo diferente falha com ErrIdempotencyConflict. note nunca
// entra em auditoria/outbox/log (ADR §1.2).
func (r *Repository) ReversePayment(ctx context.Context, idempotencyKeyValue string, paymentID uuid.UUID, reversedBy uuid.UUID, reasonCode, note string) (PaymentReversal, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return PaymentReversal{}, err
	}
	if paymentID == uuid.Nil {
		return PaymentReversal{}, ErrNotFound
	}
	if reversedBy == uuid.Nil {
		return PaymentReversal{}, ErrInvalidReasonCode
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return PaymentReversal{}, err
	}
	reasonCode = strings.TrimSpace(reasonCode)
	if _, ok := financeReversalReasonCodes[reasonCode]; !ok {
		return PaymentReversal{}, ErrInvalidReasonCode
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > financeReversalNoteMaxLen {
		return PaymentReversal{}, ErrInvalidReasonCode
	}

	var result PaymentReversal
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "reversal", key); err != nil {
			return err
		}

		payment, err := paymentByID(ctx, tx, tenantID, paymentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := requireInstallmentScope(ctx, tx, tenantID, payment.InstallmentID); err != nil {
			return err
		}

		// Replay idempotente: mesma chave já gravou um estorno nesta
		// transação anterior. Comparação completa do corpo, mesmo padrão de
		// SettleInstallment (rework #5, P2.2).
		existing, keyErr := reversalByKey(ctx, tx, tenantID, key)
		if keyErr == nil {
			existingNote, noteErr := reversalNoteByKey(ctx, tx, tenantID, key)
			if noteErr != nil {
				return noteErr
			}
			if existing.PaymentID != paymentID || existing.ReasonCode != reasonCode || existingNote != note {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(keyErr, pgx.ErrNoRows) {
			return keyErr
		}

		// Ordem de locks compatível com SettleInstallment (rework parecer r3
		// 2026-12-14, bloqueante 1): a baixa adquire FOR SHARE na sessão de
		// caixa antes de travar a parcela; o estorno também trava a sessão
		// FOR UPDATE primeiro e só depois a parcela. Assim a mesma sessão e
		// parcela nunca formam ciclo (sessão -> parcela nos dois fluxos).
		if payment.CashSessionID != uuid.Nil {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
				tenantID, payment.CashSessionID); err != nil {
				return err
			}
		}

		// Lock da parcela ANTES das sondas de já estornado, LIFO e lote de
		// caixa, para que todas corram sob o mesmo lock da gravação do estorno
		// (rework parecer r2 2026-12-14: fecha a corrida entre baixa
		// concorrente, chaves distintas simultâneas e inclusão em lote/estorno).
		var installmentAmountText string
		if err := tx.QueryRow(ctx, `SELECT amount::text FROM finance.installment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, payment.InstallmentID).Scan(&installmentAmountText); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		installmentAmount, convErr := numericToCents(installmentAmountText)
		if convErr != nil {
			return convErr
		}

		// Já estornado por outra chave de idempotência (ADR 0066 P1: um
		// estorno integral por pagamento). Reavaliado SOB o lock da parcela
		// (rework parecer r2 P2): com chaves distintas concorrentes, o perdedor
		// precisa receber REVERSAL_ALREADY_EXISTS, não REVERSAL_NOT_LATEST.
		var alreadyReversed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.payment_reversal WHERE tenant_id=$1 AND payment_id=$2)`,
			tenantID, paymentID).Scan(&alreadyReversed); err != nil {
			return err
		}
		if alreadyReversed {
			return ErrReversalAlreadyExists
		}

		var titleIDText, direction string
		var companyID *uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT i.title_id::text, t.direction, t.company_id
			FROM finance.installment i
			JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			WHERE i.tenant_id=$1 AND i.id=$2`, tenantID, payment.InstallmentID).
			Scan(&titleIDText, &direction, &companyID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		titleUUID, convErr := uuid.Parse(titleIDText)
		if convErr != nil {
			return convErr
		}

		// P5: só a última baixa não estornada da parcela pode ser estornada
		// (LIFO por paid_at DESC, id DESC), considerando TODOS os pagamentos
		// efetivos — inclusive legados sem linha em finance.settlement
		// (rework parecer 2026-12-14). Lock da parcela ocorre logo abaixo,
		// antes do commit da reversão, sob a mesma transação.
		var latestPaymentID uuid.UUID
		latestErr := tx.QueryRow(ctx, `
			SELECT p.id
			FROM finance.payment p
			WHERE p.tenant_id=$1 AND p.installment_id=$2
			  AND NOT EXISTS (
				SELECT 1 FROM finance.payment_reversal r
				WHERE r.tenant_id=p.tenant_id AND r.payment_id=p.id
			  )
			ORDER BY p.paid_at DESC, p.id DESC
			LIMIT 1`, tenantID, payment.InstallmentID).Scan(&latestPaymentID)
		if latestErr != nil && !errors.Is(latestErr, pgx.ErrNoRows) {
			return latestErr
		}
		if latestPaymentID != paymentID {
			return ErrReversalNotLatest
		}

		// P5: pagamento legado (anterior ao modelo de settlement) não tem
		// linha em finance.settlement — composição legada: todo o valor é
		// principal, sem multa/juros/desconto/baixa de principal (rework
		// parecer 2026-12-14).
		settlement, err := scanSettlement(tx.QueryRow(ctx,
			`SELECT `+settlementColumns+` FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`,
			tenantID, paymentID))
		if errors.Is(err, pgx.ErrNoRows) {
			settlement = Settlement{
				PaymentID:          paymentID,
				InstallmentID:      payment.InstallmentID,
				PaymentAmountCents: payment.AmountCents,
				PrincipalPaidCents: payment.PrincipalAmountCents,
			}
		} else if err != nil {
			return err
		}

		// P4: sessão de caixa do pagamento em lote de conferência ativo
		// bloqueia o estorno até o lote ser cancelado. O lock da sessão já foi
		// tomado acima, antes da parcela; aqui só a sonda sob o lock.
		if payment.CashSessionID != uuid.Nil {
			var inActiveBatch bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS(
					SELECT 1 FROM finance.cash_batch_item
					WHERE tenant_id=$1 AND session_id=$2 AND released_at IS NULL
				)`, tenantID, payment.CashSessionID).Scan(&inActiveBatch); err != nil {
				return err
			}
			if inActiveBatch {
				return ErrReversalCashSessionInBatch
			}
		}

		principalBefore, convErr := installmentPrincipalBefore(ctx, tx, tenantID, payment.InstallmentID, installmentAmount)
		if convErr != nil {
			return convErr
		}

		principalRestored := settlement.PrincipalPaidCents + settlement.PrincipalWrittenOffCents
		principalAfter := principalBefore + principalRestored

		principalBeforeNumeric, _ := centsToNumeric(principalBefore)
		principalAfterNumeric, _ := centsToNumeric(principalAfter)
		paymentAmountNumeric, _ := centsToNumeric(settlement.PaymentAmountCents)
		penaltyNumeric, _ := centsToNumeric(settlement.PenaltyPaidCents)
		interestNumeric, _ := centsToNumeric(settlement.InterestPaidCents)
		principalReversedNumeric, _ := centsToNumeric(settlement.PrincipalPaidCents)
		writtenOffNumeric, _ := centsToNumeric(settlement.PrincipalWrittenOffCents)
		principalRestoredNumeric, _ := centsToNumeric(principalRestored)

		reversal, err := scanPaymentReversal(tx.QueryRow(ctx, `
			INSERT INTO finance.payment_reversal
				(tenant_id,company_id,payment_id,installment_id,settlement_id,reason_code,note,idempotency_key,
				 payment_amount_reversed,penalty_reversed,interest_reversed,principal_reversed,
				 written_off_reversed,principal_restored,principal_before,principal_after,reversed_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13::numeric,$14::numeric,$15::numeric,$16::numeric,$17)
			RETURNING `+paymentReversalColumns,
			tenantID, optionalUUID(derefCompanyUUID(companyID)), paymentID, payment.InstallmentID, optionalUUID(settlement.ID), reasonCode, optionalString(note), key,
			paymentAmountNumeric, penaltyNumeric, interestNumeric, principalReversedNumeric,
			writtenOffNumeric, principalRestoredNumeric, principalBeforeNumeric, principalAfterNumeric, reversedBy))
		if err != nil {
			if isUniqueViolation(err, "payment_reversal_tenant_payment_uq") {
				return ErrReversalAlreadyExists
			}
			if isUniqueViolation(err, "payment_reversal_tenant_key_uq") {
				return ErrIdempotencyConflict
			}
			return fmt.Errorf("gravar estorno: %w", err)
		}

		// Bloqueante 2 do parecer r3: serializa a mudança da parcela, a leitura
		// do agregado e o UPDATE do título pelo lock da linha do título, na
		// mesma ordem dos fluxos de baixa (sessão -> parcela -> título). Sem
		// isso, dois estornos em parcelas distintas leem estados antigos um do
		// outro e gravam status de título divergente do saldo final.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM finance.title WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, titleUUID); err != nil {
			return err
		}

		newStatus := "open"
		if principalAfter == 0 {
			newStatus = "paid"
		} else if principalAfter < installmentAmount {
			newStatus = "partially_paid"
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.installment SET status=$1, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$2 AND id=$3`, newStatus, tenantID, payment.InstallmentID); err != nil {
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

		// Detalhe de auditoria/evento nunca inclui note (dado livre, pode ter
		// PII) — só identificadores, enum, centavos e data (ADR 0066
		// §1.2/§6; rework parecer r2 2026-12-14 alinha reversal_id,
		// settlement_id, direction e reversed_by da trilha).
		companyJSON := nullableUUIDJSON(derefCompanyUUID(companyID))
		settlementJSON := nullableUUIDJSON(settlement.ID)
		detail := fmt.Sprintf(`{"reversal_id":%q,"company_id":%s,"title_id":%q,"payment_id":%q,"settlement_id":%s,"installment_id":%q,"reason_code":%q,"payment_amount_reversed_cents":%d,"penalty_reversed_cents":%d,"interest_reversed_cents":%d,"principal_reversed_cents":%d,"written_off_reversed_cents":%d,"principal_restored_cents":%d,"status":%q,"reversed_at":%q}`,
			reversal.ID, companyJSON, titleUUID, paymentID, settlementJSON, payment.InstallmentID, reasonCode,
			settlement.PaymentAmountCents, settlement.PenaltyPaidCents, settlement.InterestPaidCents,
			settlement.PrincipalPaidCents, settlement.PrincipalWrittenOffCents, principalRestored, newStatus,
			reversal.ReversedAt.UTC().Format(time.RFC3339))
		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.payment.reversed",
			ResourceType:   "finance.payment",
			ResourceID:     paymentID,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(detail),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}

		if r.outboxEvents == nil {
			return ErrOutboxRequired
		}
		payload := fmt.Sprintf(`{"reversal_id":%q,"company_id":%s,"title_id":%q,"payment_id":%q,"settlement_id":%s,"installment_id":%q,"direction":%q,"reason_code":%q,"payment_amount_reversed_cents":%d,"penalty_reversed_cents":%d,"interest_reversed_cents":%d,"principal_reversed_cents":%d,"written_off_reversed_cents":%d,"principal_restored_cents":%d,"reversed_by":%q,"reversed_at":%q}`,
			reversal.ID, companyJSON, titleUUID, paymentID, settlementJSON, payment.InstallmentID, direction, reasonCode,
			settlement.PaymentAmountCents, settlement.PenaltyPaidCents, settlement.InterestPaidCents,
			settlement.PrincipalPaidCents, settlement.PrincipalWrittenOffCents, principalRestored,
			reversedBy, reversal.ReversedAt.UTC().Format(time.RFC3339))
		if _, err := r.outboxEvents.AppendTx(ctx, tx, outbox.Event{
			TenantID:       tenantID,
			AggregateType:  "finance.payment",
			AggregateID:    paymentID,
			EventType:      "finance.payment.reversed",
			Version:        1,
			IdempotencyKey: "finance.payment.reversed:" + reversal.ID.String(),
			Payload:        []byte(payload),
		}); err != nil {
			return fmt.Errorf("publicar finance.payment.reversed: %w", err)
		}

		result = reversal
		return nil
	})
	if err != nil {
		return PaymentReversal{}, err
	}
	return result, nil
}

func derefCompanyUUID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// nullableUUIDJSON serializa UUID opcional como string JSON ou null (campo
// nullable em audit/outbox/resposta sem o UUID sentinela zeros).
func nullableUUIDJSON(id uuid.UUID) string {
	if id == uuid.Nil {
		return "null"
	}
	return fmt.Sprintf("%q", id.String())
}
