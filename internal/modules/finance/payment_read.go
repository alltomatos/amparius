package finance

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const paymentDateLayout = "2006-01-02"

// PaymentListFilter reúne os filtros da listagem read-only de pagamentos
// (#269, F2-2). PaidFrom/PaidTo são datas civis (meia-noite UTC representando
// AAAA-MM-DD) interpretadas em America/Sao_Paulo pelo repositório, com período
// inclusivo nas duas pontas. CompanyID uuid.Nil significa "não informado".
type PaymentListFilter struct {
	PaidFrom, PaidTo  *time.Time
	Method, Direction string
	CompanyID         uuid.UUID
	After             *PaymentListPosition
	Limit             int
}

// PaymentListPosition é o par estável (paid_at, id) usado no cursor da
// listagem de pagamentos. A ordem é ascending, como no histórico de baixas.
type PaymentListPosition struct {
	PaidAt time.Time
	ID     uuid.UUID
}

// PaymentListItem é um pagamento com o contexto do título/parcela/empresa e a
// composição do settlement (nil quando a baixa é legada sem settlement).
type PaymentListItem struct {
	Payment
	TitleID    uuid.UUID
	CompanyID  uuid.UUID
	Direction  string
	PartyID    uuid.UUID
	PartyName  string
	Settlement *Settlement
	// Reversal é o estorno auditado da baixa (ADR 0066 §7.2), nil quando o
	// pagamento nunca foi estornado.
	Reversal *PaymentReversal
}

func (p PaymentListPosition) encode() string {
	return base64.RawURLEncoding.EncodeToString([]byte(p.PaidAt.UTC().Format(time.RFC3339Nano) + "/" + p.ID.String()))
}

func decodePaymentListPosition(raw string) (*PaymentListPosition, error) {
	invalid := errors.New("cursor inválido")
	if raw == "" || len(raw) > 200 {
		return nil, invalid
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	stamp, idText, ok := strings.Cut(string(data), "/")
	paidAt, timeErr := time.Parse(time.RFC3339Nano, stamp)
	id, idErr := uuid.Parse(idText)
	if !ok || timeErr != nil || idErr != nil || id == uuid.Nil || paidAt.IsZero() {
		return nil, invalid
	}
	return &PaymentListPosition{PaidAt: paidAt.UTC(), ID: id}, nil
}

func parsePaymentListFilter(rawQuery string) (PaymentListFilter, error) {
	var filter PaymentListFilter
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return filter, errors.New("parâmetros de listagem inválidos")
	}
	for key, values := range query {
		if len(values) != 1 {
			return filter, errors.New("cada parâmetro pode ser informado uma única vez")
		}
		raw := values[0]
		switch key {
		case "limit":
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				filter.Limit, err = strconv.Atoi(trimmed)
				if err != nil || filter.Limit <= 0 {
					return filter, errors.New("limit deve ser inteiro positivo")
				}
			}
		case "paid_from", "paid_to":
			date, parseErr := time.Parse(paymentDateLayout, raw)
			if parseErr != nil || date.Year() < 1 {
				return filter, fmt.Errorf("%s deve estar no formato AAAA-MM-DD", key)
			}
			if key == "paid_from" {
				filter.PaidFrom = &date
			} else {
				filter.PaidTo = &date
			}
		case "method":
			switch raw {
			case "cash", "pix", "bank_transfer", "card", "boleto":
				filter.Method = raw
			default:
				return filter, errors.New("method inválido")
			}
		case "direction":
			switch raw {
			case "receivable", "payable":
				filter.Direction = raw
			default:
				return filter, errors.New("direction inválido")
			}
		case "company_id":
			id, parseErr := uuid.Parse(strings.TrimSpace(raw))
			if parseErr != nil || id == uuid.Nil {
				return filter, errors.New("company_id deve ser UUID válido")
			}
			filter.CompanyID = id
		case "cursor":
			filter.After, err = decodePaymentListPosition(raw)
			if err != nil {
				return filter, err
			}
		default:
			return filter, errors.New("parâmetro de listagem não reconhecido")
		}
	}
	if filter.PaidFrom != nil && filter.PaidTo != nil && filter.PaidFrom.After(*filter.PaidTo) {
		return filter, errors.New("paid_from deve ser anterior ou igual a paid_to")
	}
	return filter, nil
}

// paymentCivilDayStart converte uma data civil (representada como meia-noite
// UTC) no início do dia em America/Sao_Paulo, em UTC, para filtrar o instante
// paid_at com índice (sargável). paymentCivilDayEndExclusive devolve o início
// do dia civil seguinte, tornando paid_to inclusivo.
func paymentCivilDayStart(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, saoPauloLocation).UTC()
}

func paymentCivilDayEndExclusive(date time.Time) time.Time {
	next := date.AddDate(0, 0, 1)
	return time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, saoPauloLocation).UTC()
}

// paymentReadSelect projeta o pagamento, o contexto do título/parcela/empresa
// e a composição opcional do settlement em uma única query dentro do schema
// finance (sem JOIN entre schemas; party_name é resolvido pelo serviço Party).
// Colunas de settlement ausentes (legado) entram como zero/NULL e são
// distinguidas por s.id nulo no scan.
const paymentReadSelect = `p.id,p.tenant_id,p.installment_id,
	COALESCE(p.bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid),
	(p.amount*100)::bigint,(p.principal_amount*100)::bigint,
	p.paid_at,p.method,COALESCE(p.reference,''),COALESCE(p.idempotency_key,''),
	COALESCE(p.session_id,'00000000-0000-0000-0000-000000000000'::uuid),
	COALESCE(p.approval_id,'00000000-0000-0000-0000-000000000000'::uuid),
	i.title_id,COALESCE(t.company_id,'00000000-0000-0000-0000-000000000000'::uuid),
	t.direction,COALESCE(t.party_id,'00000000-0000-0000-0000-000000000000'::uuid),
	s.id,COALESCE(s.rule_id,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(s.rule_version,0),
	COALESCE((s.payment_amount*100)::bigint,0),COALESCE((s.principal_before*100)::bigint,0),
	COALESCE((s.principal_after*100)::bigint,0),COALESCE((s.penalty_total*100)::bigint,0),
	COALESCE((s.interest_total*100)::bigint,0),COALESCE((s.discount_total*100)::bigint,0),
	COALESCE((s.penalty_paid*100)::bigint,0),COALESCE((s.interest_paid*100)::bigint,0),
	COALESCE((s.principal_paid*100)::bigint,0),COALESCE((s.principal_written_off*100)::bigint,0),
	COALESCE((s.charges_paid*100)::bigint,0),COALESCE((s.total_due*100)::bigint,0),
	COALESCE(s.days_late,0),COALESCE(s.grace_days,0),s.interest_from,s.computed_at,
	r.id,r.reason_code,(r.payment_amount_reversed*100)::bigint,(r.principal_restored*100)::bigint,r.reversed_at`

func scanPaymentListItem(row pgx.Row) (PaymentListItem, error) {
	var item PaymentListItem
	var settlementID *uuid.UUID
	var settlement Settlement
	var computedAt *time.Time
	var reversalID *uuid.UUID
	var reversalReasonCode *string
	var reversalAmountCents, reversalPrincipalRestoredCents *int64
	var reversalReversedAt *time.Time
	err := row.Scan(
		&item.ID, &item.TenantID, &item.InstallmentID, &item.BankAccountID,
		&item.AmountCents, &item.PrincipalAmountCents,
		&item.PaidAt, &item.Method, &item.Reference, &item.IdempotencyKey,
		&item.CashSessionID, &item.ApprovalID,
		&item.TitleID, &item.CompanyID, &item.Direction, &item.PartyID,
		&settlementID, &settlement.RuleID, &settlement.RuleVersion,
		&settlement.PaymentAmountCents, &settlement.PrincipalBeforeCents,
		&settlement.PrincipalAfterCents, &settlement.PenaltyTotalCents,
		&settlement.InterestTotalCents, &settlement.DiscountTotalCents,
		&settlement.PenaltyPaidCents, &settlement.InterestPaidCents,
		&settlement.PrincipalPaidCents, &settlement.PrincipalWrittenOffCents,
		&settlement.ChargesPaidCents, &settlement.TotalDueCents,
		&settlement.DaysLate, &settlement.GraceDays, &settlement.InterestFrom, &computedAt,
		&reversalID, &reversalReasonCode, &reversalAmountCents, &reversalPrincipalRestoredCents, &reversalReversedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentListItem{}, ErrNotFound
	}
	if err != nil {
		return PaymentListItem{}, err
	}
	if settlementID != nil {
		settlement.ID = *settlementID
		settlement.TenantID = item.TenantID
		settlement.PaymentID = item.ID
		settlement.InstallmentID = item.InstallmentID
		settlement.PaidAt = item.PaidAt
		if computedAt != nil {
			settlement.ComputedAt = *computedAt
		}
		item.Settlement = &settlement
	}
	if reversalID != nil {
		item.Reversal = &PaymentReversal{
			ID:                         *reversalID,
			TenantID:                   item.TenantID,
			PaymentID:                  item.ID,
			InstallmentID:              item.InstallmentID,
			ReasonCode:                 *reversalReasonCode,
			PaymentAmountReversedCents: *reversalAmountCents,
			PrincipalRestoredCents:     *reversalPrincipalRestoredCents,
			ReversedAt:                 *reversalReversedAt,
		}
	}
	return item, nil
}

func (r *Repository) resolvePaymentPartyNames(ctx context.Context, items []PaymentListItem) error {
	if r.partyNames == nil {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	seen := map[uuid.UUID]bool{}
	for _, item := range items {
		if item.PartyID != uuid.Nil && !seen[item.PartyID] {
			seen[item.PartyID] = true
			ids = append(ids, item.PartyID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := r.partyNames.Names(ctx, ids)
	if err != nil {
		return fmt.Errorf("resolver nomes de party: %w", err)
	}
	for i := range items {
		items[i].PartyName = names[items[i].PartyID]
	}
	return nil
}

func (r *Repository) listPayments(ctx context.Context, tenantID uuid.UUID, filter PaymentListFilter, scopeCompanyIDs []uuid.UUID, limit int) ([]PaymentListItem, error) {
	var paidFrom, paidTo *time.Time
	if filter.PaidFrom != nil {
		value := paymentCivilDayStart(*filter.PaidFrom)
		paidFrom = &value
	}
	if filter.PaidTo != nil {
		value := paymentCivilDayEndExclusive(*filter.PaidTo)
		paidTo = &value
	}
	var companyID *uuid.UUID
	if filter.CompanyID != uuid.Nil {
		value := filter.CompanyID
		companyID = &value
	}
	var afterPaidAt *time.Time
	var afterID *uuid.UUID
	if filter.After != nil {
		paidAt := filter.After.PaidAt.UTC()
		id := filter.After.ID
		afterPaidAt, afterID = &paidAt, &id
	}
	result := []PaymentListItem{}
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+paymentReadSelect+`
			FROM finance.payment p
			JOIN finance.installment i ON i.tenant_id=p.tenant_id AND i.id=p.installment_id
			JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			LEFT JOIN finance.settlement s ON s.tenant_id=p.tenant_id AND s.payment_id=p.id
				LEFT JOIN finance.payment_reversal r ON r.tenant_id=p.tenant_id AND r.payment_id=p.id
			WHERE p.tenant_id=$1
			  AND ($2::timestamptz IS NULL OR p.paid_at >= $2)
			  AND ($3::timestamptz IS NULL OR p.paid_at < $3)
			  AND ($4='' OR p.method=$4)
			  AND ($5='' OR t.direction=$5)
			  AND ($6::uuid IS NULL OR t.company_id = $6)
			  AND ($7::uuid[] IS NULL OR t.company_id = ANY($7))
			  AND ($8::timestamptz IS NULL OR (p.paid_at,p.id) > ($8,$9::uuid))
			ORDER BY p.paid_at,p.id
			LIMIT $10`, tenantID, paidFrom, paidTo, filter.Method, filter.Direction, companyID, scopeCompanyIDs, afterPaidAt, afterID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, scanErr := scanPaymentListItem(rows)
			if scanErr != nil {
				return scanErr
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListPaymentPage devolve uma página de pagamentos em ordem estável
// (paid_at, id) crescente, aplicando o escopo financeiro por CNPJ e os filtros
// combinados. Restrito nunca vê título legado sem CNPJ; a ausência de escopo
// falha fechado com ErrFinanceScopeUnavailable.
func (r *Repository) ListPaymentPage(ctx context.Context, filter PaymentListFilter) ([]PaymentListItem, *PaymentListPosition, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	scopeCompanyIDs, err := financeScopeFilter(ctx)
	if err != nil {
		return nil, nil, err
	}
	limit := listLimit(filter.Limit)
	items, err := r.listPayments(ctx, tenantID, filter, scopeCompanyIDs, limit+1)
	if err != nil {
		return nil, nil, fmt.Errorf("listar pagamentos: %w", err)
	}
	var next *PaymentListPosition
	if len(items) > limit {
		last := items[limit-1]
		next = &PaymentListPosition{PaidAt: last.PaidAt.UTC(), ID: last.ID}
		items = items[:limit]
	}
	if err := r.resolvePaymentPartyNames(ctx, items); err != nil {
		return nil, nil, err
	}
	return items, next, nil
}

// GetPaymentByID devolve o detalhe de um pagamento no tenant e no escopo
// financeiro do chamador. Pagamento de outro tenant ou fora do escopo restrito
// responde ErrNotFound (404), igual ao inexistente; sem escopo resolvido a
// leitura falha fechado com ErrFinanceScopeUnavailable (503).
func (r *Repository) GetPaymentByID(ctx context.Context, id uuid.UUID) (PaymentListItem, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return PaymentListItem{}, err
	}
	if id == uuid.Nil {
		return PaymentListItem{}, ErrNotFound
	}
	scopeCompanyIDs, err := financeScopeFilter(ctx)
	if err != nil {
		return PaymentListItem{}, err
	}
	var item PaymentListItem
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var scanErr error
		item, scanErr = scanPaymentListItem(tx.QueryRow(ctx, `SELECT `+paymentReadSelect+`
			FROM finance.payment p
			JOIN finance.installment i ON i.tenant_id=p.tenant_id AND i.id=p.installment_id
			JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			LEFT JOIN finance.settlement s ON s.tenant_id=p.tenant_id AND s.payment_id=p.id
				LEFT JOIN finance.payment_reversal r ON r.tenant_id=p.tenant_id AND r.payment_id=p.id
			WHERE p.tenant_id=$1 AND p.id=$2
			  AND ($3::uuid[] IS NULL OR t.company_id = ANY($3))`, tenantID, id, scopeCompanyIDs))
		return scanErr
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PaymentListItem{}, ErrNotFound
		}
		return PaymentListItem{}, fmt.Errorf("buscar pagamento: %w", err)
	}
	items := []PaymentListItem{item}
	if err := r.resolvePaymentPartyNames(ctx, items); err != nil {
		return PaymentListItem{}, err
	}
	return items[0], nil
}
