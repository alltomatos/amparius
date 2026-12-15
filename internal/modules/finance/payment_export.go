package finance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// paymentExportChunkSize limita o número de linhas carregadas por vez no
// streaming do CSV (#270, F2-4): a memória fica limitada a um chunk mais o
// buffer do writer, nunca ao total de pagamentos exportados.
const paymentExportChunkSize = 200

// ErrExportAborted sinaliza que o download do CSV já havia começado (BOM e
// cabeçalho já escritos) quando a exportação falhou. O handler HTTP usa esse
// sentinela para interromper a conexão de forma detectável pelo cliente
// (parecer r1 da #270, bloqueante 2), em vez de terminar a resposta como se o
// download tivesse concluído com sucesso.
var ErrExportAborted = errors.New("exportação de pagamentos interrompida após o início do download")

// ExportAbortStage identifica, com cardinalidade finita, em que etapa da
// exportação uma interrupção pós-início aconteceu. Serve só para log e
// métrica operacional (parecer r2 da #270, P2); nunca decide o comportamento
// HTTP (isso é feito por ErrExportAborted / writer.started).
type ExportAbortStage string

const (
	ExportAbortStageFlush ExportAbortStage = "flush"
	ExportAbortStageQuery ExportAbortStage = "query"
	ExportAbortStageParty ExportAbortStage = "party"
	ExportAbortStageAudit ExportAbortStage = "audit"
)

// exportAbortedError carrega a etapa junto do sentinela ErrExportAborted e do
// erro original, sem expor conteúdo do CSV, filtros ou o erro bruto do banco
// fora do log estruturado da camada HTTP (que só lê a etapa, nunca Error()).
type exportAbortedError struct {
	stage ExportAbortStage
	err   error
}

func newExportAbortedError(stage ExportAbortStage, err error) error {
	return &exportAbortedError{stage: stage, err: err}
}

func (e *exportAbortedError) Error() string { return e.err.Error() }

func (e *exportAbortedError) Unwrap() []error { return []error{ErrExportAborted, e.err} }

// ExportAbortStageOf devolve a etapa de uma interrupção pós-início da
// exportação, quando houver (ok=false para falhas antes do primeiro byte, que
// não usam este sentinela).
func ExportAbortStageOf(err error) (ExportAbortStage, bool) {
	var aborted *exportAbortedError
	if errors.As(err, &aborted) {
		return aborted.stage, true
	}
	return "", false
}

// paymentExportColumns é o cabeçalho congelado do CSV de pagamentos
// (CSV-1/CSV-2, #270). A ordem e os nomes fazem parte do contrato
// docs/contracts/finance-titles-payments-v1.md.
var paymentExportColumns = []string{
	"id",
	"installment_id",
	"title_id",
	"company_id",
	"direction",
	"party_id",
	"party_name",
	"amount_cents",
	"principal_amount_cents",
	"paid_at",
	"method",
	"reference",
	"bank_account_id",
	"cash_session_id",
	"settlement_id",
	"payment_amount_cents",
	"principal_before_cents",
	"principal_after_cents",
	"penalty_total_cents",
	"interest_total_cents",
	"discount_total_cents",
	"penalty_paid_cents",
	"interest_paid_cents",
	"principal_paid_cents",
	"principal_written_off_cents",
	"charges_paid_cents",
	"total_due_cents",
	"days_late",
	"grace_days",
	"rule_id",
	"rule_version",
	"interest_from",
	"computed_at",
	"reversed",
	"reversal_id",
	"reversal_reason_code",
	"reversed_cents",
	"principal_restored_cents",
	"reversed_at",
}

// parsePaymentExportFilter reaproveita exatamente o parser de filtros da
// lista (#269) e rejeita limit/cursor, que não fazem sentido na exportação
// completa (CSV-01): a rota exporta todas as linhas elegíveis.
func parsePaymentExportFilter(rawQuery string) (PaymentListFilter, error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return PaymentListFilter{}, errors.New("parâmetros de listagem inválidos")
	}
	if _, ok := query["limit"]; ok {
		return PaymentListFilter{}, errors.New("limit e cursor não são aceitos na exportação CSV")
	}
	if _, ok := query["cursor"]; ok {
		return PaymentListFilter{}, errors.New("limit e cursor não são aceitos na exportação CSV")
	}
	filter, err := parsePaymentListFilter(rawQuery)
	if err != nil {
		return filter, err
	}
	if filter.Limit != 0 || filter.After != nil {
		return filter, errors.New("limit e cursor não são aceitos na exportação CSV")
	}
	return filter, nil
}

// csvTextCell neutraliza fórmulas em campos textuais livres (CSV injection)
// antes da serialização; campos numéricos/data/UUID não passam por aqui.
func csvTextCell(value string) string {
	if value == "" {
		return ""
	}
	first, _ := utf8.DecodeRuneInString(value)
	switch first {
	case '=', '+', '-', '@', '\t', '\r':
		value = "'" + value
	}
	return value
}

// csvFieldNeedsQuoting segue RFC 4180: cita campos com o separador, aspas ou
// qualquer quebra de linha (CR e/ou LF, isolados ou em par).
func csvFieldNeedsQuoting(field string) bool {
	return strings.ContainsAny(field, ";\"\r\n")
}

// csvWriteRecord escreve um registro com separador ';' e terminador \r\n,
// citando campos conforme RFC 4180 (aspas dobradas) sem passar por
// encoding/csv: com UseCRLF, essa biblioteca normaliza um CR isolado dentro
// de um campo citado para CRLF (ou o descarta, antes do parecer r1), o que o
// parecer r2 (#270, P3) rejeitou como alteração de bytes não documentada no
// contrato. Esta função preserva cada byte do campo exatamente como recebido.
func csvWriteRecord(w io.Writer, fields []string) error {
	for i, field := range fields {
		if i > 0 {
			if _, err := io.WriteString(w, ";"); err != nil {
				return err
			}
		}
		if !csvFieldNeedsQuoting(field) {
			if _, err := io.WriteString(w, field); err != nil {
				return err
			}
			continue
		}
		if _, err := io.WriteString(w, `"`); err != nil {
			return err
		}
		if _, err := io.WriteString(w, strings.ReplaceAll(field, `"`, `""`)); err != nil {
			return err
		}
		if _, err := io.WriteString(w, `"`); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "\r\n")
	return err
}

func csvOptionalUUID(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func csvCents(value int64) string {
	return strconv.FormatInt(value, 10)
}

func csvOptionalInt(value int) string {
	if value <= 0 {
		return ""
	}
	return strconv.Itoa(value)
}

func paymentExportRow(item PaymentListItem) []string {
	var settlementID, ruleID string
	var ruleVersion string
	var interestFrom, computedAt string
	var paymentAmount, principalBefore, principalAfter int64
	var penaltyTotal, interestTotal, discountTotal int64
	var penaltyPaid, interestPaid, principalPaid, principalWrittenOff int64
	var chargesPaid, totalDue int64
	var daysLate, graceDays int
	if item.Settlement != nil {
		s := item.Settlement
		settlementID = s.ID.String()
		ruleID = csvOptionalUUID(s.RuleID)
		ruleVersion = csvOptionalInt(s.RuleVersion)
		paymentAmount = s.PaymentAmountCents
		principalBefore = s.PrincipalBeforeCents
		principalAfter = s.PrincipalAfterCents
		penaltyTotal = s.PenaltyTotalCents
		interestTotal = s.InterestTotalCents
		discountTotal = s.DiscountTotalCents
		penaltyPaid = s.PenaltyPaidCents
		interestPaid = s.InterestPaidCents
		principalPaid = s.PrincipalPaidCents
		principalWrittenOff = s.PrincipalWrittenOffCents
		chargesPaid = s.ChargesPaidCents
		totalDue = s.TotalDueCents
		daysLate = s.DaysLate
		graceDays = s.GraceDays
		if s.InterestFrom != nil {
			interestFrom = s.InterestFrom.UTC().Format(paymentDateLayout)
		}
		if !s.ComputedAt.IsZero() {
			computedAt = s.ComputedAt.UTC().Format(time.RFC3339Nano)
		}
	} else {
		// Baixa legada sem settlement: mesma semântica da lista/detalhe (#269).
		paymentAmount = item.AmountCents
		principalPaid = item.PrincipalAmountCents
		totalDue = item.AmountCents
	}

	reversed := "false"
	var reversalID, reversalReasonCode, reversedAt string
	var reversedCents, principalRestoredCents int64
	if item.Reversal != nil {
		rev := item.Reversal
		reversed = "true"
		reversalID = rev.ID.String()
		reversalReasonCode = rev.ReasonCode
		reversedCents = rev.PaymentAmountReversedCents
		principalRestoredCents = rev.PrincipalRestoredCents
		reversedAt = rev.ReversedAt.UTC().Format(time.RFC3339Nano)
	}

	return []string{
		item.ID.String(),
		item.InstallmentID.String(),
		item.TitleID.String(),
		csvOptionalUUID(item.CompanyID),
		item.Direction,
		csvOptionalUUID(item.PartyID),
		csvTextCell(item.PartyName),
		csvCents(item.AmountCents),
		csvCents(item.PrincipalAmountCents),
		item.PaidAt.UTC().Format(time.RFC3339Nano),
		item.Method,
		csvTextCell(item.Reference),
		csvOptionalUUID(item.BankAccountID),
		csvOptionalUUID(item.CashSessionID),
		settlementID,
		csvCents(paymentAmount),
		csvCents(principalBefore),
		csvCents(principalAfter),
		csvCents(penaltyTotal),
		csvCents(interestTotal),
		csvCents(discountTotal),
		csvCents(penaltyPaid),
		csvCents(interestPaid),
		csvCents(principalPaid),
		csvCents(principalWrittenOff),
		csvCents(chargesPaid),
		csvCents(totalDue),
		strconv.Itoa(daysLate),
		strconv.Itoa(graceDays),
		ruleID,
		ruleVersion,
		interestFrom,
		computedAt,
		reversed,
		reversalID,
		reversalReasonCode,
		csvCents(reversedCents),
		csvCents(principalRestoredCents),
		reversedAt,
	}
}

func paymentExportOptionalString(value string) string {
	if value == "" {
		return "null"
	}
	return strconv.Quote(value)
}

func paymentExportOptionalDate(date *time.Time) string {
	if date == nil {
		return "null"
	}
	return strconv.Quote(date.Format(paymentDateLayout))
}

func paymentExportOptionalUUID(id uuid.UUID) string {
	if id == uuid.Nil {
		return "null"
	}
	return strconv.Quote(id.String())
}

// ExportPaymentsCSV gera o CSV de pagamentos em streaming (#270, F2-4) com
// exatamente os mesmos filtros/escopo da lista (#269). Cada chunk é lido em
// uma transação própria e os nomes de contraparte são resolvidos pelo serviço
// Party fora da transação do Financeiro; ao final grava uma única entrada de
// auditoria finance.payments.exported com filtros, escopo e contagem — nunca
// party_name/reference/note.
func (r *Repository) ExportPaymentsCSV(ctx context.Context, filter PaymentListFilter, w io.Writer, generatedAt time.Time) (int64, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return 0, err
	}
	scopeCompanyIDs, err := financeScopeFilter(ctx)
	if err != nil {
		return 0, err
	}
	if generatedAt.IsZero() {
		generatedAt = time.Now().UTC()
	} else {
		generatedAt = generatedAt.UTC()
	}

	// Busca o primeiro lote ANTES de escrever qualquer byte (BOM/cabeçalho):
	// uma falha de consulta ou de Party aqui ainda deve responder 503 em JSON,
	// sem download iniciado nem auditoria de sucesso (parecer r1, bloqueante 1).
	chunkFilter := filter
	chunkFilter.After = nil
	items, err := r.listPayments(ctx, tenantID, chunkFilter, scopeCompanyIDs, paymentExportChunkSize)
	if err != nil {
		return 0, fmt.Errorf("exportar pagamentos: %w", err)
	}
	if len(items) > 0 {
		if err := r.resolvePaymentPartyNames(ctx, items); err != nil {
			return 0, err
		}
	}

	// UTF-8 com BOM (CSV-1); separador ';', linhas CRLF (RFC 4180).
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return 0, newExportAbortedError(ExportAbortStageFlush, fmt.Errorf("escrever BOM do CSV: %w", err))
	}
	var headerBuf bytes.Buffer
	_ = csvWriteRecord(&headerBuf, paymentExportColumns)
	if _, err := w.Write(headerBuf.Bytes()); err != nil {
		return 0, newExportAbortedError(ExportAbortStageFlush, fmt.Errorf("escrever cabeçalho do CSV: %w", err))
	}

	// Depois deste ponto o download já começou: qualquer erro deve
	// ser sinalizado como ErrExportAborted (com a etapa correspondente, para
	// log/métrica) para o handler interromper a conexão de forma detectável
	// pelo cliente, em vez de terminar com 200 aparentemente íntegro (parecer
	// r1, bloqueante 2).
	var count int64
	for {
		if len(items) == 0 {
			break
		}
		// Cada chunk é serializado em memória e descarregado em uma única
		// escrita (streaming real por chunk, memória limitada ao chunk).
		var chunkBuf bytes.Buffer
		for _, item := range items {
			_ = csvWriteRecord(&chunkBuf, paymentExportRow(item))
		}
		if _, err := w.Write(chunkBuf.Bytes()); err != nil {
			return count, newExportAbortedError(ExportAbortStageFlush, fmt.Errorf("descarregar CSV: %w", err))
		}
		count += int64(len(items))
		if len(items) < paymentExportChunkSize {
			break
		}
		last := items[len(items)-1]
		chunkFilter.After = &PaymentListPosition{PaidAt: last.PaidAt.UTC(), ID: last.ID}

		items, err = r.listPayments(ctx, tenantID, chunkFilter, scopeCompanyIDs, paymentExportChunkSize)
		if err != nil {
			return count, newExportAbortedError(ExportAbortStageQuery, fmt.Errorf("exportar pagamentos: %w", err))
		}
		if len(items) > 0 {
			if err := r.resolvePaymentPartyNames(ctx, items); err != nil {
				return count, newExportAbortedError(ExportAbortStageParty, err)
			}
		}
	}

	scopeLabel := "global"
	if scopeCompanyIDs != nil {
		scopeLabel = "restricted"
	}
	detail := fmt.Sprintf(`{"paid_from":%s,"paid_to":%s,"method":%s,"direction":%s,"company_id":%s,"scope":%q,"row_count":%d,"generated_at":%q}`,
		paymentExportOptionalDate(filter.PaidFrom),
		paymentExportOptionalDate(filter.PaidTo),
		paymentExportOptionalString(filter.Method),
		paymentExportOptionalString(filter.Direction),
		paymentExportOptionalUUID(filter.CompanyID),
		scopeLabel,
		count,
		generatedAt.UTC().Format(time.RFC3339Nano))
	if err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.payments.exported",
			ResourceType:   "finance.payment",
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(detail),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		})
		return auditErr
	}); err != nil {
		return count, newExportAbortedError(ExportAbortStageAudit, fmt.Errorf("auditar exportação de pagamentos: %w", err))
	}
	return count, nil
}
