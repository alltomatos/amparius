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

// ErrFinanceScopeUnavailable indica que nenhum escopo financeiro foi resolvido
// para a requisição. O wiring de produção sempre resolve (middleware
// RequireFinanceScope); a defesa aqui garante que chamador direto, montagem
// incompleta ou configuração errada falhe fechado em vez de ler/gravar sem
// escopo. Nunca é uma decisão vinda da requisição.
var ErrFinanceScopeUnavailable = errors.New("finance: escopo financeiro não resolvido")

// resolvedFinanceScope devolve o escopo somente quando ele foi resolvido para
// esta requisição. A presença no contexto é a marcação explícita: global só
// vale com Global=true; restrito vale pela lista, e lista nula/vazia vale por
// nenhum CNPJ.
func resolvedFinanceScope(ctx context.Context) (platformauth.FinanceCompanyScope, error) {
	scope, ok := platformauth.FinanceScopeFromContext(ctx)
	if !ok {
		return platformauth.FinanceCompanyScope{}, ErrFinanceScopeUnavailable
	}
	return scope, nil
}

// financeScopeFilter devolve o predicado de empresa das listagens:
//   - global: nil (sem filtro de empresa);
//   - restrito: slice não nulo, possivelmente vazio (nenhum CNPJ);
//   - sem escopo: ErrFinanceScopeUnavailable.
//
// O slice restrito nunca é nil, para que o SQL receba `{}` (nenhuma linha) e
// não `NULL` (filtro desligado).
func financeScopeFilter(ctx context.Context) ([]uuid.UUID, error) {
	scope, err := resolvedFinanceScope(ctx)
	if err != nil {
		return nil, err
	}
	if scope.Global {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(scope.CompanyIDs))
	for _, companyID := range scope.CompanyIDs {
		if companyID != uuid.Nil {
			ids = append(ids, companyID)
		}
	}
	return ids, nil
}

// requireFinanceCompany aplica o escopo a uma empresa-alvo explícita. Sem
// escopo resolvido a operação é negada; global autoriza qualquer empresa
// (inclusive o balde legado sem CNPJ, identificado por uuid.Nil); restrito
// autoriza exatamente a lista.
func requireFinanceCompany(ctx context.Context, companyID uuid.UUID) error {
	scope, err := resolvedFinanceScope(ctx)
	if err != nil {
		return err
	}
	if scope.Global {
		return nil
	}
	if !scope.Allows(companyID) {
		return ErrFinanceScopeDenied
	}
	return nil
}

// requireTitleScope resolve a empresa do título e aplica o escopo como
// visibilidade: título existente fora do escopo responde 404, igual ao
// título ausente (#261-A2, parecer 8a570be P2 — alvo opaco do recorte).
// Título sem CNPJ (company_id NULL) é visível apenas ao escopo global.
func requireTitleScope(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) error {
	_, err := titleCompanyInScope(ctx, tx, tenantID, titleID)
	return err
}

func titleCompanyInScope(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) (uuid.UUID, error) {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return uuid.Nil, err
	}
	var company *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT company_id FROM finance.title WHERE tenant_id=$1 AND id=$2`, tenantID, titleID).Scan(&company)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	companyID := uuid.Nil
	if company != nil {
		companyID = *company
	}
	return companyID, requireFinanceVisibility(ctx, companyID)
}

// requireTitleScopeOrEmpty é a variante para listagens: título inexistente no
// tenant preserva o comportamento anterior (lista vazia), enquanto título
// existente fora do escopo é negado. Sem escopo resolvido a negação vem antes
// da consulta, para não serializar nem tocar dado.
func requireTitleScopeOrEmpty(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) error {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return err
	}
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

// installmentCompanyID resolve parcela → título → empresa. Devolve ErrNotFound
// para parcela inexistente no tenant (mesmo erro do caminho de leitura) e nil
// quando o título é legado sem CNPJ.
func installmentCompanyID(ctx context.Context, tx pgx.Tx, tenantID, installmentID uuid.UUID) (*uuid.UUID, error) {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT t.company_id
		FROM finance.installment i
		JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
		WHERE i.tenant_id=$1 AND i.id=$2`,
		tenantID, installmentID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return companyID, nil
}

// requireInstallmentScope resolve a empresa pelo título da parcela e aplica o
// escopo como visibilidade (404 para parcela existente fora do escopo,
// #261-A2 parecer 8a570be P2).
func requireInstallmentScope(ctx context.Context, tx pgx.Tx, tenantID, installmentID uuid.UUID) error {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return err
	}
	companyID, err := installmentCompanyID(ctx, tx, tenantID, installmentID)
	if err != nil {
		return err
	}
	if companyID == nil {
		return requireFinanceVisibility(ctx, uuid.Nil)
	}
	return requireFinanceVisibility(ctx, *companyID)
}

// requireApprovalScope resolve a empresa da aprovação e aplica o escopo como
// visibilidade (404 para aprovação existente fora do escopo, #261-A2 parecer
// 8a570be P2).
func requireApprovalScope(ctx context.Context, tx pgx.Tx, tenantID, approvalID uuid.UUID) error {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return err
	}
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
	return requireFinanceVisibility(ctx, companyID)
}

// requireThresholdScope resolve a empresa do teto; teto global (company_id
// NULL) só pode ser encerrado por escopo global.
func requireThresholdScope(ctx context.Context, tx pgx.Tx, tenantID, thresholdID uuid.UUID) error {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return err
	}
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
