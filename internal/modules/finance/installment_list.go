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

const installmentDateLayout = "2006-01-02"

// InstallmentListFilter reúne os filtros da listagem transversal de parcelas
// (#271, FIN-UI-12). DueFrom/DueTo são datas civis (meia-noite UTC
// representando AAAA-MM-DD) comparadas com o vencimento da PARCELA, inclusivas
// nas duas pontas. CompanyID uuid.Nil significa "não informado".
type InstallmentListFilter struct {
	Status, Direction string
	DueFrom, DueTo    *time.Time
	CompanyID         uuid.UUID
	After             *InstallmentListPosition
	Limit             int
}

// InstallmentListPosition é o par estável (due_date, id) usado no cursor da
// listagem de parcelas, em ordem crescente.
type InstallmentListPosition struct {
	DueDate time.Time
	ID      uuid.UUID
}

// InstallmentListItem é uma parcela com o saldo derivado das baixas e o
// contexto do título/empresa/contraparte. Status e TitleStatus são os estados
// persistidos; PaidCents e BalanceCents são derivados na leitura.
type InstallmentListItem struct {
	InstallmentBalance
	Direction        string
	CompanyID        uuid.UUID
	PartyID          uuid.UUID
	PartyName        string
	TitleStatus      string
	TitleDueDate     time.Time
	TitleDescription string
	CategoryID       *uuid.UUID
	CategoryName     *string
}

func (p InstallmentListPosition) encode() string {
	return base64.RawURLEncoding.EncodeToString([]byte(p.DueDate.Format(installmentDateLayout) + "/" + p.ID.String()))
}

func decodeInstallmentListPosition(raw string) (*InstallmentListPosition, error) {
	const payloadLength = len(installmentDateLayout) + 1 + 36
	invalid := errors.New("cursor inválido")
	if len(raw) != base64.RawURLEncoding.EncodedLen(payloadLength) {
		return nil, invalid
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	dateText, idText, ok := strings.Cut(string(data), "/")
	date, dateErr := time.Parse(installmentDateLayout, dateText)
	id, idErr := uuid.Parse(idText)
	if !ok || dateErr != nil || idErr != nil || id == uuid.Nil {
		return nil, invalid
	}
	return &InstallmentListPosition{DueDate: date, ID: id}, nil
}

func parseInstallmentListFilter(rawQuery string) (InstallmentListFilter, error) {
	var filter InstallmentListFilter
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
		case "status":
			switch raw {
			case "open", "partially_paid", "paid", "cancelled":
				filter.Status = raw
			default:
				return filter, errors.New("status inválido")
			}
		case "direction":
			switch raw {
			case "receivable", "payable":
				filter.Direction = raw
			default:
				return filter, errors.New("direction inválido")
			}
		case "due_from", "due_to":
			date, parseErr := time.Parse(installmentDateLayout, raw)
			if parseErr != nil || date.Year() < 1 {
				return filter, fmt.Errorf("%s deve estar no formato AAAA-MM-DD", key)
			}
			if key == "due_from" {
				filter.DueFrom = &date
			} else {
				filter.DueTo = &date
			}
		case "company_id":
			id, parseErr := uuid.Parse(strings.TrimSpace(raw))
			if parseErr != nil || id == uuid.Nil {
				return filter, errors.New("company_id deve ser UUID válido")
			}
			filter.CompanyID = id
		case "cursor":
			filter.After, err = decodeInstallmentListPosition(raw)
			if err != nil {
				return filter, err
			}
		default:
			return filter, errors.New("parâmetro de listagem não reconhecido")
		}
	}
	if filter.DueFrom != nil && filter.DueTo != nil && filter.DueFrom.After(*filter.DueTo) {
		return filter, errors.New("due_from deve ser anterior ou igual a due_to")
	}
	return filter, nil
}

// ListInstallmentPage devolve uma página de parcelas de todos os títulos do
// tenant em ordem estável (due_date, id), aplicando o escopo financeiro por
// CNPJ e os filtros combinados. Restrito nunca vê título legado sem CNPJ;
// company_id fora do escopo restrito devolve página vazia sem revelar
// existência; sem escopo resolvido falha fechado com ErrFinanceScopeUnavailable.
func (r *Repository) ListInstallmentPage(ctx context.Context, filter InstallmentListFilter) ([]InstallmentListItem, *InstallmentListPosition, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	scopeCompanyIDs, err := financeScopeFilter(ctx)
	if err != nil {
		return nil, nil, err
	}
	limit := listLimit(filter.Limit)
	items, err := r.listInstallmentsAcrossTitles(ctx, tenantID, filter, scopeCompanyIDs, limit+1)
	if err != nil {
		return nil, nil, fmt.Errorf("listar parcelas: %w", err)
	}
	var next *InstallmentListPosition
	if len(items) > limit {
		last := items[limit-1]
		next = &InstallmentListPosition{DueDate: last.DueDate, ID: last.ID}
		items = items[:limit]
	}
	if err := r.resolveInstallmentPartyNames(ctx, items); err != nil {
		return nil, nil, err
	}
	return items, next, nil
}

func (r *Repository) listInstallmentsAcrossTitles(ctx context.Context, tenantID uuid.UUID, filter InstallmentListFilter, scopeCompanyIDs []uuid.UUID, limit int) ([]InstallmentListItem, error) {
	var companyID *uuid.UUID
	if filter.CompanyID != uuid.Nil {
		value := filter.CompanyID
		companyID = &value
	}
	var afterDate *time.Time
	var afterID *uuid.UUID
	if filter.After != nil {
		date := filter.After.DueDate
		id := filter.After.ID
		afterDate, afterID = &date, &id
	}
	result := []InstallmentListItem{}
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT i.id,i.tenant_id,i.title_id,i.number,i.amount::text,i.due_date,i.status,
			       COALESCE(p.paid,'0')::text,
			       (i.amount - COALESCE(reduction.total,0))::text,
			       t.direction,
			       COALESCE(t.company_id,'00000000-0000-0000-0000-000000000000'::uuid),
			       COALESCE(t.party_id,'00000000-0000-0000-0000-000000000000'::uuid),
			       t.status,t.due_date,COALESCE(t.description,''),c.id,c.name
			FROM finance.installment i
			JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			LEFT JOIN finance.category c ON c.tenant_id=t.tenant_id AND c.id=t.category_id
			LEFT JOIN LATERAL (
				SELECT SUM(pay.amount - COALESCE(rev.reversed, 0)) AS paid
				FROM finance.payment pay
				LEFT JOIN LATERAL (
					SELECT SUM(r.payment_amount_reversed) AS reversed
					FROM finance.payment_reversal r
					WHERE r.tenant_id=pay.tenant_id AND r.payment_id=pay.id
				) rev ON true
				WHERE pay.tenant_id=i.tenant_id AND pay.installment_id=i.id
			) p ON true
			LEFT JOIN LATERAL (`+installmentPrincipalReductionSQL+`) reduction ON reduction.installment_id=i.id
			WHERE i.tenant_id=$1
			  AND ($2::date IS NULL OR i.due_date >= $2)
			  AND ($3::date IS NULL OR i.due_date <= $3)
			  AND ($4='' OR i.status=$4)
			  AND ($5='' OR t.direction=$5)
			  AND ($6::uuid IS NULL OR t.company_id = $6)
			  AND ($7::uuid[] IS NULL OR t.company_id = ANY($7))
			  AND ($8::date IS NULL OR (i.due_date,i.id) > ($8,$9::uuid))
			ORDER BY i.due_date,i.id
			LIMIT $10`, tenantID, filter.DueFrom, filter.DueTo, filter.Status, filter.Direction,
			companyID, scopeCompanyIDs, afterDate, afterID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item InstallmentListItem
			var amount, paid, balance string
			if err := rows.Scan(&item.ID, &item.TenantID, &item.TitleID, &item.Number, &amount, &item.DueDate, &item.Status,
				&paid, &balance, &item.Direction, &item.CompanyID, &item.PartyID, &item.TitleStatus, &item.TitleDueDate,
				&item.TitleDescription, &item.CategoryID, &item.CategoryName); err != nil {
				return err
			}
			item.AmountCents, err = numericToCents(amount)
			if err != nil {
				return err
			}
			item.PaidCents, err = numericToCents(paid)
			if err != nil {
				return err
			}
			item.BalanceCents, err = numericToCents(balance)
			if err != nil {
				return err
			}
			if item.BalanceCents < 0 {
				item.BalanceCents = 0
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

func (r *Repository) resolveInstallmentPartyNames(ctx context.Context, items []InstallmentListItem) error {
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
