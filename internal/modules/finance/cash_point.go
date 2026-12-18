package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	cashPointCreatedAction       = "finance.cash_point.created"
	cashPointStatusChangedAction = "finance.cash_point.status_changed"
)

var (
	// ErrCashPointInactive: ponto fora de 'active' não abre sessão nova.
	ErrCashPointInactive = errors.New("ponto de caixa inativo")
	// ErrCashPointCompanyRequired: ponto sem CNPJ (legacy) não opera sessão
	// nova; ele existe só para preservar sessões históricas (ADR 0058 §6.2).
	ErrCashPointCompanyRequired = errors.New("ponto de caixa sem empresa não abre sessão")
	// ErrCashPointCodeConflict: código de ponto já usado na empresa.
	ErrCashPointCodeConflict = errors.New("código de ponto de caixa já existe na empresa")
)

// CashPoint é um ponto de caixa de um CNPJ (ADR 0058 §6.2). CompanyID é nulo
// somente no ponto 'legacy' do tenant, criado pela migration para sessões
// históricas sem empresa determinável.
type CashPoint struct {
	ID, TenantID, CompanyID uuid.UUID
	Code, Name, Status      string
	Version                 int
}

func (r *Repository) CreateCashPoint(ctx context.Context, point CashPoint) (CashPoint, error) {
	tenantID, err := tenantFor(ctx, point.TenantID)
	if err != nil {
		return CashPoint{}, err
	}
	if err := requireFinanceCompany(ctx, point.CompanyID); err != nil {
		return CashPoint{}, err
	}
	active, _ := db.CompanyFromContext(ctx)
	if point.CompanyID == uuid.Nil {
		return CashPoint{}, ErrCashPointCompanyRequired
	}
	if active != point.CompanyID {
		return CashPoint{}, financeCompanyMismatch{companyID: point.CompanyID}
	}
	point.TenantID = tenantID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
			VALUES ($1,$2,$3,$4,$5)
			RETURNING id, tenant_id, company_id, code, name, status, version`,
			tenantID, point.CompanyID, point.Code, point.Name, point.Status).
			Scan(&point.ID, &point.TenantID, &point.CompanyID, &point.Code, &point.Name, &point.Status, &point.Version)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrCashPointCodeConflict
			}
			return err
		}
		return appendCashPointAudit(ctx, tx, point, cashPointCreatedAction, map[string]any{"status": point.Status})
	})
	if err != nil {
		if errors.Is(err, ErrCashPointCodeConflict) {
			return CashPoint{}, err
		}
		return CashPoint{}, fmt.Errorf("criar ponto de caixa: %w", err)
	}
	return point, nil
}

func (r *Repository) ListCashPoints(ctx context.Context) ([]CashPoint, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []CashPoint{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid), code, name, status, version
			FROM finance.cash_point WHERE tenant_id=$1
			  AND ($2::uuid[] IS NULL OR company_id = ANY($2))
			ORDER BY company_id NULLS FIRST, code, id`, tenantID, scopeCompanyIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item CashPoint
			if err := rows.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.Code, &item.Name, &item.Status, &item.Version); err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar pontos de caixa: %w", err)
	}
	return result, nil
}

// UpdateCashPointStatus altera apenas o status (active/inactive) com
// expected_version; nome e código são imutáveis após o cadastro.
func (r *Repository) UpdateCashPointStatus(ctx context.Context, id uuid.UUID, status string, expectedVersion int) (CashPoint, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashPoint{}, err
	}
	if id == uuid.Nil || status == "" || expectedVersion <= 0 {
		return CashPoint{}, ErrInvalidHTTPFinanceRequest
	}
	var point CashPoint
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireCashPointWriteScope(ctx, tx, tenantID, id); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT id,tenant_id,company_id,code,name,status,version
          FROM finance.cash_point WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&point.ID, &point.TenantID, &point.CompanyID, &point.Code, &point.Name, &point.Status, &point.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if point.Version != expectedVersion {
			return ErrVersionConflict
		}
		previousStatus := point.Status
		if previousStatus == status {
			return nil
		}
		scanErr := tx.QueryRow(ctx, `
			UPDATE finance.cash_point SET status=$3, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2 AND version=$4
			RETURNING id, tenant_id, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid), code, name, status, version`,
			tenantID, id, status, expectedVersion).
			Scan(&point.ID, &point.TenantID, &point.CompanyID, &point.Code, &point.Name, &point.Status, &point.Version)
		if errors.Is(scanErr, pgx.ErrNoRows) {
			return ErrVersionConflict
		}
		if scanErr != nil {
			return scanErr
		}
		return appendCashPointAudit(ctx, tx, point, cashPointStatusChangedAction, map[string]any{"from_status": previousStatus, "to_status": point.Status})
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrVersionConflict) {
			return CashPoint{}, err
		}
		return CashPoint{}, fmt.Errorf("alterar status do ponto de caixa: %w", err)
	}
	return point, nil
}

func appendCashPointAudit(ctx context.Context, tx pgx.Tx, point CashPoint, action string, fields map[string]any) error {
	fields["tenant_id"] = point.TenantID
	fields["cash_point_id"] = point.ID
	fields["company_id"] = point.CompanyID
	// A API fornece o principal. Chamadores internos sem principal são auditados como sistema.
	if principal, err := auth.PrincipalFromContext(ctx); err == nil {
		fields["actor_user_id"] = principal.UserID
	}
	detail, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = audit.AppendTx(ctx, tx, audit.Entry{Action: action, ResourceType: "finance.cash_point", ResourceID: point.ID,
		CompanyID: point.CompanyID, Outcome: audit.OutcomeSuccess, Detail: detail, RetentionUntil: time.Now().UTC().Add(financeAuditRetention)})
	return err
}

// Bloqueia a linha até o commit da abertura. O PATCH toma lock exclusivo.
func lockActiveCashPointForOpening(ctx context.Context, tx pgx.Tx, tenantID, pointID uuid.UUID) error {
	if err := requireCashPointWriteScope(ctx, tx, tenantID, pointID); err != nil {
		return err
	}
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM finance.cash_point WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenantID, pointID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "active" {
		return ErrCashPointInactive
	}
	return nil
}

// resolveCashToleranceCents devolve a tolerância vigente em centavos e o
// nível que respondeu ('point'|'company'|'tenant'|'none') para o escopo
// ('session'/'batch') no dia civil de America/Sao_Paulo do instante
// informado (ADR 0068 D1/D4). A conversão de fuso acontece aqui, não no
// chamador: o instante cru (inclusive time.Now().UTC()) é absoluto, e usar
// o dia UTC faria a tolerância virar às 21:00 BRT (ADR 0058 §2.2).
//
// Precedência ponto → empresa → tenant: cada nível é tentado isoladamente,
// em ordem; uma linha expirada/ausente num nível NÃO é tratada como "zero
// naquele nível" — a resolução simplesmente passa para o próximo nível como
// se a linha não existisse (ADR 0068 D1, "sem fallback parcial dentro do
// nível"). companyID/pointID são uuid.Nil quando não se aplicam (ex.: lote
// nunca tem pointID). Enquanto granularEnabled=false (flag
// CASH_TOLERANCE_GRANULAR_ENABLED desligada, ADR 0068 "rollout"), os níveis
// ponto/empresa nunca são consultados — só o tenant-wide, mesmo
// comportamento de antes desta fatia. Sem nenhuma linha vigente, o limite é
// 0 e o nível é "none" (falha fechada, ADR 0058 §6.1/L11).
func resolveCashToleranceCents(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, scope string, onDate time.Time, companyID, pointID uuid.UUID, granularEnabled bool) (int64, string, error) {
	queryLevel := func(companyFilter, pointFilter *uuid.UUID) (int64, bool, error) {
		var cents int64
		err := tx.QueryRow(ctx, `
			SELECT (amount * 100)::bigint FROM finance.cash_tolerance
			WHERE tenant_id=$1 AND scope=$2
			  AND company_id IS NOT DISTINCT FROM $3
			  AND point_id IS NOT DISTINCT FROM $4
			  AND valid_from <= (($5::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date
			  AND (valid_to IS NULL OR valid_to >= (($5::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date)
			ORDER BY valid_from DESC, id DESC LIMIT 1`,
			tenantID, scope, companyFilter, pointFilter, onDate).
			Scan(&cents)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		if err != nil {
			return 0, false, err
		}
		return cents, true, nil
	}

	if granularEnabled && scope == "session" && pointID != uuid.Nil {
		cents, found, err := queryLevel(&companyID, &pointID)
		if err != nil {
			return 0, "", err
		}
		if found {
			return cents, "point", nil
		}
	}
	if granularEnabled && companyID != uuid.Nil {
		cents, found, err := queryLevel(&companyID, nil)
		if err != nil {
			return 0, "", err
		}
		if found {
			return cents, "company", nil
		}
	}
	cents, found, err := queryLevel(nil, nil)
	if err != nil {
		return 0, "", err
	}
	if found {
		return cents, "tenant", nil
	}
	return 0, "none", nil
}
