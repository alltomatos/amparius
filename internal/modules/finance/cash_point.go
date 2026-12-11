package finance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
		return nil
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
		if _, err := requireCashPointScope(ctx, tx, tenantID, id); err != nil {
			return err
		}
		scanErr := tx.QueryRow(ctx, `
			UPDATE finance.cash_point SET status=$3, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2 AND version=$4
			RETURNING id, tenant_id, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid), code, name, status, version`,
			tenantID, id, status, expectedVersion).
			Scan(&point.ID, &point.TenantID, &point.CompanyID, &point.Code, &point.Name, &point.Status, &point.Version)
		if errors.Is(scanErr, pgx.ErrNoRows) {
			var current int
			lookupErr := tx.QueryRow(ctx, `SELECT version FROM finance.cash_point WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&current)
			if errors.Is(lookupErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if lookupErr != nil {
				return lookupErr
			}
			return ErrVersionConflict
		}
		return scanErr
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrVersionConflict) {
			return CashPoint{}, err
		}
		return CashPoint{}, fmt.Errorf("alterar status do ponto de caixa: %w", err)
	}
	return point, nil
}

// requireActiveCashPoint valida, sob o tenant/empresa do contexto, que o ponto
// existe, está ativo e tem CNPJ. Devolve a empresa do ponto (fonte confiável
// para a aprovação de fechamento).
func requireActiveCashPoint(ctx context.Context, tx pgx.Tx, tenantID, pointID uuid.UUID) (uuid.UUID, error) {
	if _, err := requireCashPointScope(ctx, tx, tenantID, pointID); err != nil {
		return uuid.Nil, err
	}
	var companyID *uuid.UUID
	var status string
	err := tx.QueryRow(ctx, `SELECT company_id, status FROM finance.cash_point WHERE tenant_id=$1 AND id=$2`,
		tenantID, pointID).Scan(&companyID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if status != "active" {
		return uuid.Nil, ErrCashPointInactive
	}
	if companyID == nil || *companyID == uuid.Nil {
		return uuid.Nil, ErrCashPointCompanyRequired
	}
	return *companyID, nil
}

// resolveCashToleranceCents devolve a tolerância vigente em centavos para o
// escopo ('session'/'batch') no dia civil de America/Sao_Paulo do instante
// informado. A conversão acontece aqui, não no chamador: o instante cru
// (inclusive time.Now().UTC()) é absoluto, e usar o dia UTC faria a
// tolerância virar às 21:00 BRT (ADR 0058 §2.2). Sem linha vigente o limite
// é 0 (falha fechada, ADR 0058 §6.1/L11).
func resolveCashToleranceCents(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, scope string, onDate time.Time) (int64, error) {
	var cents int64
	err := tx.QueryRow(ctx, `
		SELECT (amount * 100)::bigint FROM finance.cash_tolerance
		WHERE tenant_id=$1 AND scope=$2
		  AND valid_from <= (($3::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date
		  AND (valid_to IS NULL OR valid_to >= (($3::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date)
		ORDER BY valid_from DESC, id DESC LIMIT 1`, tenantID, scope, onDate).
		Scan(&cents)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return cents, nil
}
