package finance

import (
	"context"
	"errors"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// cashPointCompanyID resolve a empresa do ponto; nil é o ponto legado do
// tenant, visível/operável apenas no escopo global.
func cashPointCompanyID(ctx context.Context, tx pgx.Tx, tenantID, pointID uuid.UUID) (*uuid.UUID, error) {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.cash_point WHERE tenant_id=$1 AND id=$2`,
		tenantID, pointID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return companyID, nil
}

// requireFinanceVisibility aplica o escopo a uma empresa-alvo tratando a
// negativa como visibilidade: fora do escopo responde como inexistente
// (ErrNotFound), igual à referência ausente, sem revelar existência (mesma
// equivalência 404 do #261 na decisão de aprovação). Usar só para resolver se
// o recurso é visível ao chamador; checagens de coerência entre referências
// (lote/sessão/conta de empresas divergentes) continuam ErrFinanceScopeDenied
// (403), documentadas como exceção no contrato de Caixa.
func requireFinanceVisibility(ctx context.Context, companyID uuid.UUID) error {
	if err := requireFinanceCompany(ctx, companyID); err != nil {
		if errors.Is(err, ErrFinanceScopeDenied) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// requireCashPointScope resolve a empresa do ponto e aplica o escopo
// financeiro. Ponto sem CNPJ (legado) só é acessível no escopo global.
func requireCashPointScope(ctx context.Context, tx pgx.Tx, tenantID, pointID uuid.UUID) (*uuid.UUID, error) {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return nil, err
	}
	companyID, err := cashPointCompanyID(ctx, tx, tenantID, pointID)
	if err != nil {
		return nil, err
	}
	if companyID == nil {
		return nil, requireFinanceVisibility(ctx, uuid.Nil)
	}
	return companyID, requireFinanceVisibility(ctx, *companyID)
}

// requireCashPointWriteScope aplica a ordem exigida pelo desenho #275 v3 para
// qualquer escrita nova envolvendo um ponto de caixa (abertura de sessão nova
// e PATCH de status): (1) visibilidade — ponto inexistente, de outro tenant
// (RLS já barra o SELECT) ou fora do escopo do usuário (inclusive o legado
// sob escopo restrito) respondem o MESMO 404 FINANCE_REFERENCE_NOT_FOUND,
// sem distinguir os três casos; (2) legado visível ao escopo global nunca
// aceita escrita nova (409 CASH_POINT_COMPANY_REQUIRED); (3) ponto visível
// com empresa diferente da empresa ativa da sessão (409
// FINANCE_COMPANY_MISMATCH, details.company_id = empresa do ponto,
// reaproveitando financeCompanyMismatch do #273); (4) empresa do ponto ==
// empresa ativa prossegue. Replay idempotente reconhecido não passa por
// aqui (chamador decide a ordem).
func requireCashPointWriteScope(ctx context.Context, tx pgx.Tx, tenantID, pointID uuid.UUID) error {
	companyID, err := requireCashPointScope(ctx, tx, tenantID, pointID)
	if err != nil {
		return err
	}
	if companyID == nil {
		return ErrCashPointCompanyRequired
	}

	active, err := db.CompanyFromContext(ctx)
	if err != nil || active != *companyID {
		return financeCompanyMismatch{companyID: *companyID, message: "troque para a empresa do ponto de caixa"}
	}
	return nil
}

// cashSessionCompanyID resolve sessão → ponto → empresa. O ponteiro nil é o
// ponto legado (só global).
func cashSessionCompanyID(ctx context.Context, tx pgx.Tx, tenantID, sessionID uuid.UUID) (*uuid.UUID, error) {
	var companyID *uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT p.company_id
		FROM finance.cash_session s
		JOIN finance.cash_point p ON p.tenant_id=s.tenant_id AND p.id=s.point_id
		WHERE s.tenant_id=$1 AND s.id=$2`,
		tenantID, sessionID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return companyID, nil
}

// requireCashSessionScope valida a visibilidade da sessão pelo escopo
// financeiro antes de qualquer leitura ou efeito.
func requireCashSessionScope(ctx context.Context, tx pgx.Tx, tenantID, sessionID uuid.UUID) (*uuid.UUID, error) {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return nil, err
	}
	companyID, err := cashSessionCompanyID(ctx, tx, tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if companyID == nil {
		return nil, requireFinanceVisibility(ctx, uuid.Nil)
	}
	return companyID, requireFinanceVisibility(ctx, *companyID)
}

// requireCashSessionInCompany exige que a sessão esteja no escopo e pertença à
// empresa informada (referência cruzada de lote/pagamento).
func requireCashSessionInCompany(ctx context.Context, tx pgx.Tx, tenantID, sessionID, companyID uuid.UUID) error {
	actual, err := requireCashSessionScope(ctx, tx, tenantID, sessionID)
	if err != nil {
		return err
	}
	if actual == nil || *actual != companyID {
		return ErrCashBatchSessionIneligible
	}
	return nil
}

func cashBatchCompanyID(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) (uuid.UUID, error) {
	var companyID uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`,
		tenantID, batchID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return companyID, nil
}

// requireCashBatchScope valida a visibilidade do lote pelo escopo financeiro.
func requireCashBatchScope(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) (uuid.UUID, error) {
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return uuid.Nil, err
	}
	companyID, err := cashBatchCompanyID(ctx, tx, tenantID, batchID)
	if err != nil {
		return uuid.Nil, err
	}
	return companyID, requireFinanceVisibility(ctx, companyID)
}

// requireCashBatchWriteScope aplica, sobre a visibilidade já resolvida por
// requireCashBatchScope, a exigência de que a mutação de um lote existente
// (liberar/adicionar sessão, contagem, fechamento, cancelamento e
// importação, inclusive o replay idempotente) só prossiga com a empresa
// ativa da sessão igual à empresa do lote — a mesma regra de escrita por
// empresa ativa do #273/#274, nunca só visibilidade (#277 P1). Lote
// visível de outra empresa responde 409 FINANCE_COMPANY_MISMATCH com
// details.company_id = empresa do lote, antes de tocar qualquer estado.
func requireCashBatchWriteScope(ctx context.Context, batchCompanyID uuid.UUID) error {
	active, err := db.CompanyFromContext(ctx)
	if err != nil || active != batchCompanyID {
		return financeCompanyMismatch{companyID: batchCompanyID, message: "troque para a empresa do lote de tesouraria"}
	}
	return nil
}

// requireCashBatchSessionsScope valida todas as sessões referenciadas por um
// lote (itens ativos e destino persistido) contra o escopo e a empresa do
// lote. É chamada antes de qualquer efeito, inclusive no replay de criação
// (#261-A2 item 2): o destino gravado pode ter deixado de ser compatível
// desde a criação original (mudança de empresa do ponto, por exemplo), e o
// replay precisa recusar em vez de devolver o lote antigo sem reexaminar.
func requireCashBatchSessionsScope(ctx context.Context, tx pgx.Tx, tenantID, batchID, companyID uuid.UUID) error {
	return requireCashBatchSessionsScopeChecked(ctx, tx, tenantID, batchID, companyID, false)
}

// requireCashBatchSessionsScopeChecked é requireCashBatchSessionsScope com a
// opção de identificar a sessão recusada (identify=true): usada só no replay
// de criação (#277 P2/P2-follow-up), onde a mesma ambiguidade de múltiplas
// sessões da criação original persiste — o destino/itens gravados podem ter
// deixado de ser elegíveis desde então, e o replay precisa apontar qual.
// Demais chamadores (contagem, fechamento, cancelamento, importação) seguem
// com identify=false: a sessão já é inequívoca a partir do pedido e details
// fica vazio, como documentado no contrato.
func requireCashBatchSessionsScopeChecked(ctx context.Context, tx pgx.Tx, tenantID, batchID, companyID uuid.UUID, identify bool) error {
	rows, err := tx.Query(ctx, `
		SELECT session_id FROM finance.cash_batch_item
		WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, batchID)
	if err != nil {
		return err
	}
	sessions := []uuid.UUID{}
	for rows.Next() {
		var sessionID uuid.UUID
		if err := rows.Scan(&sessionID); err != nil {
			rows.Close()
			return err
		}
		sessions = append(sessions, sessionID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, sessionID := range sessions {
		if err := requireCashSessionInCompany(ctx, tx, tenantID, sessionID, companyID); err != nil {
			if identify && errors.Is(err, ErrCashBatchSessionIneligible) {
				return cashBatchSessionRejected{sessionID: sessionID}
			}
			return err
		}
	}
	var destinationID *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT destination_session_id FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`,
		tenantID, batchID).Scan(&destinationID); err != nil {
		return err
	}
	if destinationID != nil {
		if err := requireCashSessionInCompany(ctx, tx, tenantID, *destinationID, companyID); err != nil {
			if identify && errors.Is(err, ErrCashBatchSessionIneligible) {
				return cashBatchSessionRejected{sessionID: *destinationID}
			}
			return err
		}
	}
	return nil
}

// requireBankAccountInCompany aplica o escopo à conta bancária referenciada e
// exige coerência com a empresa do título quando o título tem CNPJ. Conta sem
// company_id é legado: só global.
func requireBankAccountInCompany(ctx context.Context, tx pgx.Tx, tenantID, accountID uuid.UUID, titleCompany *uuid.UUID) error {
	var accountCompany *uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT company_id FROM finance.bank_account WHERE tenant_id=$1 AND id=$2`,
		tenantID, accountID).Scan(&accountCompany)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if accountCompany == nil {
		if err := requireFinanceVisibility(ctx, uuid.Nil); err != nil {
			return err
		}
	} else if err := requireFinanceVisibility(ctx, *accountCompany); err != nil {
		return err
	}
	if titleCompany != nil && (accountCompany == nil || *accountCompany != *titleCompany) {
		return ErrFinanceScopeDenied
	}
	return nil
}

// requirePaymentReferencesScope valida sessão de caixa e conta bancária
// referenciadas por uma baixa, inclusive no replay. A empresa do recurso vem
// do banco; a empresa do título é a referência de coerência.
func requirePaymentReferencesScope(ctx context.Context, tx pgx.Tx, tenantID, cashSessionID, bankAccountID uuid.UUID, titleCompany *uuid.UUID) error {
	if cashSessionID != uuid.Nil {
		sessionCompany, err := requireCashSessionScope(ctx, tx, tenantID, cashSessionID)
		if err != nil {
			return err
		}
		if titleCompany != nil && (sessionCompany == nil || *sessionCompany != *titleCompany) {
			return ErrFinanceScopeDenied
		}
	}
	if bankAccountID != uuid.Nil {
		if err := requireBankAccountInCompany(ctx, tx, tenantID, bankAccountID, titleCompany); err != nil {
			return err
		}
	}
	return nil
}
