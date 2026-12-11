package finance

import (
	"context"
	"errors"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrFinanceScopeDenied indica que a empresa-alvo está fora do escopo
// financeiro efetivo do usuário (#261, FIN-UI-02).
var ErrFinanceScopeDenied = errors.New("finance: empresa fora do escopo financeiro do usuário")

// financeScopeCompanyIDs devolve nil quando o escopo é global (ou ausente em
// montagens diretas de teste): nil significa "sem filtro de empresa". Em
// restricted devolve exatamente a lista do escopo.
func financeScopeCompanyIDs(ctx context.Context) []uuid.UUID {
	scope, ok := platformauth.FinanceScopeFromContext(ctx)
	if !ok || scope.Global {
		return nil
	}
	return scope.CompanyIDs
}

// requireFinanceCompany aplica o escopo a uma empresa-alvo explícita. A
// ausência de escopo no contexto (chamada direta de teste) preserva o
// comportamento anterior; o wiring de produção sempre resolve o escopo.
func requireFinanceCompany(ctx context.Context, companyID uuid.UUID) error {
	scope, ok := platformauth.FinanceScopeFromContext(ctx)
	if !ok || scope.Global {
		return nil
	}
	if !scope.Allows(companyID) {
		return ErrFinanceScopeDenied
	}
	return nil
}

// requireTitleScope resolve a empresa do título e aplica o escopo. Título sem
// CNPJ (company_id NULL) é visível apenas ao escopo global.
func requireTitleScope(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) error {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.title WHERE tenant_id=$1 AND id=$2`,
		tenantID, titleID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if companyID == nil {
		return requireFinanceCompany(ctx, uuid.Nil)
	}
	return requireFinanceCompany(ctx, *companyID)
}

// requireTitleScopeOrEmpty é a variante para listagens: título inexistente no
// tenant preserva o comportamento anterior (lista vazia), enquanto título
// existente fora do escopo é negado.
func requireTitleScopeOrEmpty(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) error {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.title WHERE tenant_id=$1 AND id=$2`,
		tenantID, titleID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if companyID == nil {
		return requireFinanceCompany(ctx, uuid.Nil)
	}
	return requireFinanceCompany(ctx, *companyID)
}

// requireInstallmentScope resolve a empresa pelo título da parcela.
func requireInstallmentScope(ctx context.Context, tx pgx.Tx, tenantID, installmentID uuid.UUID) error {
	var titleID uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT title_id FROM finance.installment WHERE tenant_id=$1 AND id=$2`,
		tenantID, installmentID).Scan(&titleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return requireTitleScope(ctx, tx, tenantID, titleID)
}

// requireApprovalScope resolve a empresa da aprovação.
func requireApprovalScope(ctx context.Context, tx pgx.Tx, tenantID, approvalID uuid.UUID) error {
	var companyID uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.approval WHERE tenant_id=$1 AND id=$2`,
		tenantID, approvalID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return requireFinanceCompany(ctx, companyID)
}

// requireThresholdScope resolve a empresa do teto; teto global (company_id
// NULL) só pode ser encerrado por escopo global.
func requireThresholdScope(ctx context.Context, tx pgx.Tx, tenantID, thresholdID uuid.UUID) error {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.payment_threshold WHERE tenant_id=$1 AND id=$2`,
		tenantID, thresholdID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if companyID == nil {
		return requireFinanceCompany(ctx, uuid.Nil)
	}
	return requireFinanceCompany(ctx, *companyID)
}
