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

// ErrPaymentThresholdOverlap é a violação do EXCLUDE de não sobreposição de
// vigência por (tenant_id, company_id) (migration 0060, FIN-03F).
var ErrPaymentThresholdOverlap = errors.New("teto de aprovação já vigente nesse período para a empresa")

// CreatePaymentThreshold grava um novo teto de baixa a pagar sem aprovação
// (ADR 0058 §3/AC-10, FIN-03F). company_id nulo vale para todo o tenant,
// mas uma linha de empresa específica tem precedência (resolvePaymentThresholdCents).
func (r *Repository) CreatePaymentThreshold(ctx context.Context, companyID uuid.UUID, amountCents int64, validFrom time.Time, validTo *time.Time) (PaymentThreshold, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return PaymentThreshold{}, err
	}
	if err := validateAmount(amountCents, true); err != nil {
		return PaymentThreshold{}, err
	}
	if validFrom.IsZero() || (validTo != nil && validTo.Before(validFrom)) {
		return PaymentThreshold{}, ErrInvalidHTTPFinanceRequest
	}
	amount, err := centsToNumeric(amountCents)
	if err != nil {
		return PaymentThreshold{}, err
	}
	var item PaymentThreshold
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {

		scanErr := tx.QueryRow(ctx, `
			INSERT INTO finance.payment_threshold (tenant_id, company_id, amount, valid_from, valid_to)
			VALUES ($1,$2,$3::numeric,$4,$5)
			RETURNING id, tenant_id, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid),
				(amount*100)::bigint, valid_from, valid_to, version`,
			tenantID, optionalUUID(companyID), amount, validFrom, validTo).
			Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.AmountCents, &item.ValidFrom, &item.ValidTo, &item.Version)
		if scanErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(scanErr, &pgErr) && pgErr.Code == "23P01" {
				return ErrPaymentThresholdOverlap
			}
			return scanErr
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrPaymentThresholdOverlap) {
			return PaymentThreshold{}, err
		}
		return PaymentThreshold{}, fmt.Errorf("criar teto de aprovação de baixa: %w", err)
	}
	return item, nil
}

// EndPaymentThreshold encerra a vigência de um teto existente (PATCH,
// FIN-03F): grava valid_to com controle otimista por version. Não reabre
// vigência nem altera amount/valid_from/company_id.
func (r *Repository) EndPaymentThreshold(ctx context.Context, id uuid.UUID, validTo time.Time, expectedVersion int) (PaymentThreshold, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return PaymentThreshold{}, err
	}
	if id == uuid.Nil || validTo.IsZero() || expectedVersion <= 0 {
		return PaymentThreshold{}, ErrInvalidHTTPFinanceRequest
	}
	var item PaymentThreshold
	scope, scoped := ctx.Value(thresholdScopeKey{}).(thresholdScope)
	allCompanies := !scoped || scope.allCompanies
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scanErr := tx.QueryRow(ctx, `
			UPDATE finance.payment_threshold
			   SET valid_to=$3, version=version+1, updated_at=statement_timestamp()
			 WHERE tenant_id=$1 AND id=$2 AND version=$4
    AND ($5 OR company_id=$6)
    AND $3 >= valid_from AND (valid_to IS NULL OR $3 <= valid_to)
			RETURNING id, tenant_id, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid),
				(amount*100)::bigint, valid_from, valid_to, version`,
			tenantID, id, validTo, expectedVersion, allCompanies, scope.companyID).
			Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.AmountCents, &item.ValidFrom, &item.ValidTo, &item.Version)
		if errors.Is(scanErr, pgx.ErrNoRows) {
			var current int
			lookupErr := tx.QueryRow(ctx, `SELECT version FROM finance.payment_threshold WHERE tenant_id=$1 AND id=$2 AND ($3 OR company_id=$4)`, tenantID, id, allCompanies, scope.companyID).Scan(&current)
			if errors.Is(lookupErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if lookupErr != nil {
				return lookupErr
			}
			if current != expectedVersion {
				return ErrVersionConflict
			}
			return ErrInvalidHTTPFinanceRequest
		}
		if scanErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(scanErr, &pgErr) && pgErr.Code == "23514" {
				return ErrInvalidHTTPFinanceRequest
			}
			return scanErr
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrVersionConflict) || errors.Is(err, ErrInvalidHTTPFinanceRequest) {
			return PaymentThreshold{}, err
		}
		return PaymentThreshold{}, fmt.Errorf("encerrar teto de aprovação de baixa: %w", err)
	}
	return item, nil
}
