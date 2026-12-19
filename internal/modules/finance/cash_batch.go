package finance

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrCashBatchInvalidState cobre transição de estado inválida, lote
	// importado alterado, destino inválido e totais divergentes
	// (CASH_BATCH_INVALID_STATE, ADR 0058 §6.2).
	ErrCashBatchInvalidState = errors.New("estado do lote de caixa inválido")
	// ErrCashBatchSessionIneligible: sessão aberta, de outra empresa/tenant ou
	// já em outro lote ativo (CASH_BATCH_SESSION_INELIGIBLE).
	ErrCashBatchSessionIneligible = errors.New("sessão inelegível para o lote de caixa")
	// ErrCashBatchNotCounted: fechamento sem contagem de todas as formas.
	ErrCashBatchNotCounted = errors.New("contagem do lote incompleta")
	// ErrCashBatchJustificationRequired: diferença sem justificativa por item
	// ou por método.
	ErrCashBatchJustificationRequired = errors.New("diferença de conferência exige justificativa")
	// ErrCashBatchNoItems: lote sem sessão ativa.
	ErrCashBatchNoItems = errors.New("lote de caixa sem sessões ativas")
)

// cashBatchSessionRejected identifica, só na criação do lote (onde várias
// sessões são avaliadas na mesma chamada e a rejeitada seria ambígua sem
// isso), qual sessão foi recusada por requireCashSessionInCompany. Usa o
// mesmo padrão de financeCompanyMismatch (#273): details já é um campo livre
// do envelope de erro, então expor details.session_id aqui não é campo novo
// estrutural (#277 P2c). Não é usada nos demais pontos de
// ErrCashBatchSessionIneligible (adicionar/liberar sessão, reexame de
// decisão), onde a sessão já é inequívoca a partir do pedido.
type cashBatchSessionRejected struct {
	sessionID uuid.UUID
}

func (e cashBatchSessionRejected) Error() string        { return ErrCashBatchSessionIneligible.Error() }
func (e cashBatchSessionRejected) Unwrap() error        { return ErrCashBatchSessionIneligible }
func (e cashBatchSessionRejected) SessionID() uuid.UUID { return e.sessionID }

// CashBatch é o documento de conferência da tesouraria (ADR 0058 §6.2). Não é
// receita: não cria título, pagamento nem documento fiscal.
type CashBatch struct {
	ToleranceAppliedCents   *int64
	ToleranceAppliedLevel   *string
	ID, TenantID, CompanyID uuid.UUID
	DestinationSessionID    uuid.UUID
	Status                  string
	ExpectedCents           *int64
	CountedCents            *int64
	DifferenceCents         *int64
	CloseNote               string
	ClosedBy                uuid.UUID
	ClosedAt, ImportedAt    *time.Time
	RequiresApproval        bool
	ApprovalID              uuid.UUID
	Version                 int
	Items                   []CashBatchItem
	Methods                 []CashBatchMethod
	// CrossCompanyHistoricalCount é a contagem de baixas dos itens ativos do
	// lote vinculadas a um título de outro CNPJ (decisão do Líder, #261-A2,
	// parecer 8a570be P2): os totais do lote continuam somando esse valor;
	// só a contagem é exposta, nunca o título/parcela/conta da outra empresa.
	CrossCompanyHistoricalCount int64
}

type CashBatchItem struct {
	ID, SessionID   uuid.UUID
	ExpectedCents   int64
	CountedCents    int64
	DifferenceCents int64
	Justification   string
	ReleasedAt      *time.Time
}

type CashBatchMethod struct {
	Method          string
	ExpectedCents   int64
	CountedCents    *int64
	DifferenceCents *int64
	Justification   string
}

type CashBatchRequest struct {
	CompanyID            uuid.UUID
	SessionIDs           []uuid.UUID
	DestinationSessionID uuid.UUID
}

type CashBatchCountInput struct {
	Method        string
	CountedCents  int64
	Justification string
}

type CashBatchItemJustification struct {
	SessionID     uuid.UUID
	Justification string
}

const cashBatchColumns = `id, tenant_id, company_id,
	COALESCE(destination_session_id, '00000000-0000-0000-0000-000000000000'::uuid), status,
	(expected_amount * 100)::bigint, (counted_amount * 100)::bigint, (difference_amount * 100)::bigint,
	COALESCE(close_note, ''), COALESCE(closed_by, '00000000-0000-0000-0000-000000000000'::uuid),
	closed_at, imported_at, requires_approval,
	COALESCE(approval_id, '00000000-0000-0000-0000-000000000000'::uuid), version, tolerance_applied_cents, tolerance_applied_level`

func scanCashBatch(row pgx.Row) (CashBatch, error) {
	var item CashBatch
	err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.DestinationSessionID, &item.Status,
		&item.ExpectedCents, &item.CountedCents, &item.DifferenceCents, &item.CloseNote, &item.ClosedBy,
		&item.ClosedAt, &item.ImportedAt, &item.RequiresApproval, &item.ApprovalID, &item.Version, &item.ToleranceAppliedCents, &item.ToleranceAppliedLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return item, err
}

type sessionCashAmounts struct {
	ExpectedCents    int64
	CountedCents     int64
	ExpectedByMethod map[string]int64
	CountedByMethod  map[string]int64
}

// loadSessionCashAmounts recalcula no servidor o esperado e o contado de uma
// sessão fechada, em centavos inteiros e por forma de pagamento: o esperado
// de dinheiro é o da sessão (fundo + movimentos + baixas em dinheiro) e o dos
// demais métodos é a soma das baixas; o contado vem das contagens ativas
// (fallback para o counted_amount histórico quando não há linha 'cash').
func loadSessionCashAmounts(ctx context.Context, tx pgx.Tx, tenantID, sessionID uuid.UUID) (sessionCashAmounts, error) {
	result := sessionCashAmounts{
		ExpectedByMethod: map[string]int64{"cash": 0},
		CountedByMethod:  map[string]int64{"cash": 0},
	}
	var status string
	var expectedCents, countedCents *int64
	err := tx.QueryRow(ctx, `SELECT status, (expected_amount*100)::bigint, (counted_amount*100)::bigint
		FROM finance.cash_session WHERE tenant_id=$1 AND id=$2`, tenantID, sessionID).
		Scan(&status, &expectedCents, &countedCents)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrCashBatchSessionIneligible
	}
	if err != nil {
		return result, err
	}
	if status != "closed" {
		return result, ErrCashBatchSessionIneligible
	}
	if expectedCents != nil {
		result.ExpectedByMethod["cash"] = *expectedCents
	}
	if countedCents != nil {
		result.CountedByMethod["cash"] = *countedCents
	}

	paymentRows, err := tx.Query(ctx, `
		SELECT pay.method, (sum(pay.amount - COALESCE(rev.reversed, 0)) * 100)::bigint
		FROM finance.payment pay
		LEFT JOIN LATERAL (
			SELECT SUM(r.payment_amount_reversed) AS reversed
			FROM finance.payment_reversal r
			WHERE r.tenant_id=pay.tenant_id AND r.payment_id=pay.id
		) rev ON true
		WHERE pay.tenant_id=$1 AND pay.session_id=$2
		GROUP BY pay.method`, tenantID, sessionID)
	if err != nil {
		return result, err
	}
	for paymentRows.Next() {
		var method string
		var cents int64
		if err := paymentRows.Scan(&method, &cents); err != nil {
			paymentRows.Close()
			return result, err
		}
		if method != "cash" {
			result.ExpectedByMethod[method] = cents
		}
	}
	if err := paymentRows.Err(); err != nil {
		paymentRows.Close()
		return result, err
	}
	paymentRows.Close()

	countRows, err := tx.Query(ctx, `SELECT method, (counted_amount*100)::bigint
		FROM finance.cash_session_count
		WHERE tenant_id=$1 AND session_id=$2 AND superseded_at IS NULL`, tenantID, sessionID)
	if err != nil {
		return result, err
	}
	hasCashCount := false
	for countRows.Next() {
		var method string
		var cents int64
		if err := countRows.Scan(&method, &cents); err != nil {
			countRows.Close()
			return result, err
		}
		if method == "cash" {
			hasCashCount = true
		}
		result.CountedByMethod[method] = cents
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return result, err
	}
	countRows.Close()
	if !hasCashCount && countedCents != nil {
		result.CountedByMethod["cash"] = *countedCents
	}

	for _, cents := range result.ExpectedByMethod {
		result.ExpectedCents += cents
	}
	for _, cents := range result.CountedByMethod {
		result.CountedCents += cents
	}
	return result, nil
}

func (r *Repository) CreateCashBatch(ctx context.Context, key string, request CashBatchRequest) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	companyID, err := db.CompanyFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	if request.CompanyID != uuid.Nil && request.CompanyID != companyID {
		return CashBatch{}, ErrTenantMismatch
	}
	if err := requireFinanceCompany(ctx, companyID); err != nil {
		return CashBatch{}, err
	}
	if len(request.SessionIDs) == 0 {
		return CashBatch{}, ErrCashBatchNoItems
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "cash-batch-create", key); err != nil {
			return err
		}
		existingBatch, lookupErr := scanCashBatch(tx.QueryRow(ctx, `SELECT `+cashBatchColumns+
			` FROM finance.cash_batch WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key))
		if lookupErr == nil {
			if _, err := requireCashBatchScope(ctx, tx, tenantID, existingBatch.ID); err != nil {
				return err
			}
			// #277 P2: a chave/corpo/empresa ativa do replay precisam bater com
			// o lote gravado ANTES de identificar qualquer sessão recusada —
			// checar a sessão primeiro vazaria details.session_id de um lote
			// cuja correspondência com este pedido ainda não foi confirmada.
			// Empresa ativa diferente da empresa do lote é o mesmo caso de
			// escrita do #273/#274 (requireCashBatchWriteScope), não um
			// conflito de idempotência genérico.
			if err := requireCashBatchWriteScope(ctx, existingBatch.CompanyID); err != nil {
				return err
			}
			same, err := cashBatchMatchesRequest(ctx, tx, tenantID, existingBatch.ID, request)
			if err != nil {
				return err
			}
			if !same || existingBatch.DestinationSessionID != request.DestinationSessionID {
				return ErrIdempotencyConflict
			}
			// Corpo e empresa confirmados: só agora é seguro reexaminar e,
			// se recusada, identificar a sessão (#261-A2 item 2 / #277 P2).
			if err := requireCashBatchSessionsScopeChecked(ctx, tx, tenantID, existingBatch.ID, existingBatch.CompanyID, true); err != nil {
				return err
			}
			result, err = r.getCashBatchTx(ctx, tx, tenantID, existingBatch.ID)
			return err
		}
		if !errors.Is(lookupErr, ErrNotFound) {
			return lookupErr
		}

		// Locks das sessões ANTES de qualquer cálculo do lote, em ordem estável
		// de UUID (rework parecer r2 P2): serializa contra ReversePayment e
		// evita deadlock quando o mesmo conjunto é incluído fora de ordem.
		sessionIDs := append([]uuid.UUID(nil), request.SessionIDs...)
		sort.Slice(sessionIDs, func(i, j int) bool { return sessionIDs[i].String() < sessionIDs[j].String() })
		if err := lockCashSessionsSorted(ctx, tx, tenantID, sessionIDs); err != nil {
			return err
		}

		batch, err := scanCashBatch(tx.QueryRow(ctx, `
			INSERT INTO finance.cash_batch (tenant_id, company_id, destination_session_id, status, idempotency_key)
			VALUES ($1,$2,$3,'draft',$4) RETURNING `+cashBatchColumns,
			tenantID, companyID, optionalUUID(request.DestinationSessionID), key))
		if err != nil {
			return fmt.Errorf("inserir lote de caixa: %w", err)
		}
		for _, sessionID := range sessionIDs {
			if err := requireCashSessionInCompany(ctx, tx, tenantID, sessionID, companyID); err != nil {
				if errors.Is(err, ErrCashBatchSessionIneligible) {
					return cashBatchSessionRejected{sessionID: sessionID}
				}
				return err
			}
			if err := insertCashBatchItem(ctx, tx, tenantID, batch.ID, sessionID); err != nil {
				if errors.Is(err, ErrCashBatchSessionIneligible) {
					return cashBatchSessionRejected{sessionID: sessionID}
				}
				return fmt.Errorf("incluir sessão %s no lote: %w", sessionID, err)
			}
		}
		if request.DestinationSessionID != uuid.Nil {
			if err := requireCashSessionInCompany(ctx, tx, tenantID, request.DestinationSessionID, companyID); err != nil {
				if errors.Is(err, ErrCashBatchSessionIneligible) {
					return cashBatchSessionRejected{sessionID: request.DestinationSessionID}
				}
				return err
			}
		}
		result, err = r.recalcCashBatchTx(ctx, tx, tenantID, batch.ID)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

func cashBatchMatchesRequest(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID, request CashBatchRequest) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT session_id FROM finance.cash_batch_item
		WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, batchID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	found := map[uuid.UUID]bool{}
	for rows.Next() {
		var sessionID uuid.UUID
		if err := rows.Scan(&sessionID); err != nil {
			return false, err
		}
		found[sessionID] = true
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	// #277 P2 (parecer sobre c24d1ea): comparar por conjunto, não por
	// contagem bruta de request.SessionIDs — repetição no corpo não pode
	// equivaler a omissão. Um corpo com IDs repetidos no lugar de uma sessão
	// gravada tinha o mesmo tamanho de found e passava no "found[sessionID]"
	// sem nunca provar que toda sessão gravada também está no corpo.
	requested := map[uuid.UUID]bool{}
	for _, sessionID := range request.SessionIDs {
		requested[sessionID] = true
	}
	if len(found) != len(requested) {
		return false, nil
	}
	for sessionID := range requested {
		if !found[sessionID] {
			return false, nil
		}
	}
	return true, nil
}

// lockCashSessionsSorted trava as sessões de caixa em ordem estável de UUID
// (FOR UPDATE compartilhado com ReversePayment, ADR 0066 P4) antes de qualquer
// leitura de totais que vá ser persistida (rework parecer r2 P2).
func lockCashSessionsSorted(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, sessionIDs []uuid.UUID) error {
	seen := make(map[uuid.UUID]struct{}, len(sessionIDs))
	unique := make([]uuid.UUID, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].String() < unique[j].String() })
	for _, id := range unique {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, id); err != nil {
			return err
		}
	}
	return nil
}

// lockCashBatchActiveSessions trava as sessões dos itens ativos do lote em
// ordem estável antes de qualquer carga de totais em caminhos de mutação.
func lockCashBatchActiveSessions(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT session_id FROM finance.cash_batch_item
		WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, batchID)
	if err != nil {
		return err
	}
	sessions := make([]uuid.UUID, 0)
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
	return lockCashSessionsSorted(ctx, tx, tenantID, sessions)
}

func insertCashBatchItem(ctx context.Context, tx pgx.Tx, tenantID, batchID, sessionID uuid.UUID) error {
	if err := lockCashSessionsSorted(ctx, tx, tenantID, []uuid.UUID{sessionID}); err != nil {
		return err
	}
	amounts, err := loadSessionCashAmounts(ctx, tx, tenantID, sessionID)
	if err != nil {
		return err
	}
	difference := amounts.CountedCents - amounts.ExpectedCents
	_, err = tx.Exec(ctx, `INSERT INTO finance.cash_batch_item
		(tenant_id, batch_id, session_id, expected_amount, counted_amount, difference_amount)
		VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric)`,
		tenantID, batchID, sessionID,
		centsToNumericMust(amounts.ExpectedCents), centsToNumericMust(amounts.CountedCents), centsToNumericMust(difference))
	if err != nil {
		if isUniqueViolation(err, "cash_batch_item_active_session_uq") {
			return ErrCashBatchSessionIneligible
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "P0001" && strings.Contains(pgErr.Message, "CASH_BATCH_SESSION_INELIGIBLE") {
			return ErrCashBatchSessionIneligible
		}
		return err
	}
	return nil
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// recalcCashBatchTx recalcula, no servidor e em centavos inteiros, os totais
// do lote a partir dos itens ativos e das formas de pagamento. Em rascunho o
// cabeçalho só fecha quando todas as formas já foram contadas.
func (r *Repository) recalcCashBatchTx(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) (CashBatch, error) {
	itemRows, err := tx.Query(ctx, `SELECT id, session_id, (expected_amount*100)::bigint, (counted_amount*100)::bigint,
		(difference_amount*100)::bigint, COALESCE(justification,''), released_at
		FROM finance.cash_batch_item WHERE tenant_id=$1 AND batch_id=$2 ORDER BY created_at, id`, tenantID, batchID)
	if err != nil {
		return CashBatch{}, err
	}
	items := []CashBatchItem{}
	for itemRows.Next() {
		var item CashBatchItem
		if err := itemRows.Scan(&item.ID, &item.SessionID, &item.ExpectedCents, &item.CountedCents,
			&item.DifferenceCents, &item.Justification, &item.ReleasedAt); err != nil {
			itemRows.Close()
			return CashBatch{}, err
		}
		items = append(items, item)
	}
	if err := itemRows.Err(); err != nil {
		itemRows.Close()
		return CashBatch{}, err
	}
	itemRows.Close()

	// Recalcula sob o lock das sessões ativas, em ordem estável, em todos os
	// caminhos que persistem totais (criar, incluir, liberar, contar, fechar).
	activeSessionIDs := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.ReleasedAt == nil {
			activeSessionIDs = append(activeSessionIDs, item.SessionID)
		}
	}
	if err := lockCashSessionsSorted(ctx, tx, tenantID, activeSessionIDs); err != nil {
		return CashBatch{}, err
	}

	expectedTotal := int64(0)
	expectedByMethod := map[string]int64{"cash": 0}
	activeMethods := map[string]bool{"cash": true}
	// Fora do cursor: pgx não permite nova consulta com rows aberto. O
	// conjunto de formas é a união do esperado e do contado nas sessões
	// ativas: um método contado sem baixa/esperado também entra no lote com
	// expected_amount = 0, senão o dinheiro conferido desaparece dos totais
	// (AC-24/AC-33, invariante 10 do ADR 0058).
	for _, item := range items {
		if item.ReleasedAt != nil {
			continue
		}
		expectedTotal += item.ExpectedCents
		amounts, err := loadSessionCashAmounts(ctx, tx, tenantID, item.SessionID)
		if err != nil {
			return CashBatch{}, err
		}
		for method, cents := range amounts.ExpectedByMethod {
			expectedByMethod[method] += cents
			activeMethods[method] = true
		}
		for method := range amounts.CountedByMethod {
			activeMethods[method] = true
		}
	}

	// Sincroniza o conjunto de formas de pagamento do lote. Formas que
	// deixaram de existir (item liberado/rejeitado) não podem manter contagem
	// antiga: o ADR 0058 §6.2 manda recalcular ou anular a partir dos itens
	// ativos, e a contagem velha não pode ressuscitar num item novo.
	methodList := make([]string, 0, len(activeMethods))
	for method := range activeMethods {
		methodList = append(methodList, method)
	}
	if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch_method SET
		expected_amount=0, counted_amount=NULL, difference_amount=NULL, justification=NULL,
		version=version+1, updated_at=statement_timestamp()
		WHERE tenant_id=$1 AND batch_id=$2 AND method <> ALL($3::text[])`,
		tenantID, batchID, methodList); err != nil {
		return CashBatch{}, err
	}
	for method := range activeMethods {
		expected := expectedByMethod[method]
		if _, err := tx.Exec(ctx, `INSERT INTO finance.cash_batch_method
			(tenant_id, batch_id, method, expected_amount) VALUES ($1,$2,$3,$4::numeric)
			ON CONFLICT (tenant_id, batch_id, method) DO UPDATE SET expected_amount=EXCLUDED.expected_amount`,
			tenantID, batchID, method, centsToNumericMust(expected)); err != nil {
			return CashBatch{}, err
		}
	}

	methodRows, err := tx.Query(ctx, `SELECT method, (expected_amount*100)::bigint, (counted_amount*100)::bigint,
		(difference_amount*100)::bigint, COALESCE(justification,'')
		FROM finance.cash_batch_method WHERE tenant_id=$1 AND batch_id=$2 ORDER BY method`, tenantID, batchID)
	if err != nil {
		return CashBatch{}, err
	}
	methods := []CashBatchMethod{}
	countedTotal := int64(0)
	allCounted := true
	for methodRows.Next() {
		var method CashBatchMethod
		if err := methodRows.Scan(&method.Method, &method.ExpectedCents, &method.CountedCents,
			&method.DifferenceCents, &method.Justification); err != nil {
			methodRows.Close()
			return CashBatch{}, err
		}
		// Linhas de formas fora do conjunto ativo são histórico e não entram
		// nos totais nem na resposta do lote.
		if !activeMethods[method.Method] {
			continue
		}
		if method.CountedCents == nil {
			allCounted = false
		} else {
			countedTotal += *method.CountedCents
		}
		methods = append(methods, method)
	}
	if err := methodRows.Err(); err != nil {
		methodRows.Close()
		return CashBatch{}, err
	}
	methodRows.Close()

	var expected, counted, difference any
	expected = centsToNumericMust(expectedTotal)
	if allCounted && len(methods) > 0 {
		counted = centsToNumericMust(countedTotal)
		difference = centsToNumericMust(countedTotal - expectedTotal)
	}
	if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch
		SET expected_amount=$3::numeric, counted_amount=$4::numeric, difference_amount=$5::numeric,
			updated_at=statement_timestamp()
		WHERE tenant_id=$1 AND id=$2`, tenantID, batchID, expected, counted, difference); err != nil {
		return CashBatch{}, err
	}

	batch, err := scanCashBatch(tx.QueryRow(ctx, `SELECT `+cashBatchColumns+`
		FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenantID, batchID))
	if err != nil {
		return CashBatch{}, err
	}
	batch.Items = items
	batch.Methods = methods
	batch.CrossCompanyHistoricalCount, err = crossCompanyHistoricalPaymentCount(ctx, tx, tenantID, activeCashBatchSessionIDs(items), &batch.CompanyID)
	if err != nil {
		return CashBatch{}, err
	}
	return batch, nil
}

func (r *Repository) getCashBatchTx(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) (CashBatch, error) {
	batch, err := scanCashBatch(tx.QueryRow(ctx, `SELECT `+cashBatchColumns+`
		FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenantID, batchID))
	if err != nil {
		return CashBatch{}, err
	}
	items, err := cashBatchItems(ctx, tx, tenantID, batchID)
	if err != nil {
		return CashBatch{}, err
	}
	methods, err := cashBatchMethods(ctx, tx, tenantID, batchID)
	if err != nil {
		return CashBatch{}, err
	}
	batch.Items = items
	batch.Methods = methods
	batch.CrossCompanyHistoricalCount, err = crossCompanyHistoricalPaymentCount(ctx, tx, tenantID, activeCashBatchSessionIDs(items), &batch.CompanyID)
	if err != nil {
		return CashBatch{}, err
	}
	return batch, nil
}

// activeCashBatchSessionIDs devolve as sessões dos itens ainda ativos
// (não liberados) de um lote.
func activeCashBatchSessionIDs(items []CashBatchItem) []uuid.UUID {
	sessions := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.ReleasedAt == nil {
			sessions = append(sessions, item.SessionID)
		}
	}
	return sessions
}

func cashBatchItems(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) ([]CashBatchItem, error) {
	rows, err := tx.Query(ctx, `SELECT id, session_id, (expected_amount*100)::bigint, (counted_amount*100)::bigint,
		(difference_amount*100)::bigint, COALESCE(justification,''), released_at
		FROM finance.cash_batch_item WHERE tenant_id=$1 AND batch_id=$2 ORDER BY created_at, id`, tenantID, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CashBatchItem{}
	for rows.Next() {
		var item CashBatchItem
		if err := rows.Scan(&item.ID, &item.SessionID, &item.ExpectedCents, &item.CountedCents,
			&item.DifferenceCents, &item.Justification, &item.ReleasedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// activeCashBatchMethods devolve o conjunto de formas de pagamento que
// pertencem ao lote agora: união do esperado e do contado das sessões ativas.
// Linhas de método fora desse conjunto são histórico de itens liberados e
// ficam fora dos totais e da resposta.
func activeCashBatchMethods(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) (map[string]bool, error) {
	active := map[string]bool{"cash": true}
	rows, err := tx.Query(ctx, `SELECT session_id FROM finance.cash_batch_item
		WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, batchID)
	if err != nil {
		return nil, err
	}
	sessions := []uuid.UUID{}
	for rows.Next() {
		var sessionID uuid.UUID
		if err := rows.Scan(&sessionID); err != nil {
			rows.Close()
			return nil, err
		}
		sessions = append(sessions, sessionID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, sessionID := range sessions {
		amounts, err := loadSessionCashAmounts(ctx, tx, tenantID, sessionID)
		if err != nil {
			return nil, err
		}
		for method := range amounts.ExpectedByMethod {
			active[method] = true
		}
		for method := range amounts.CountedByMethod {
			active[method] = true
		}
	}
	return active, nil
}

func cashBatchMethods(ctx context.Context, tx pgx.Tx, tenantID, batchID uuid.UUID) ([]CashBatchMethod, error) {
	active, err := activeCashBatchMethods(ctx, tx, tenantID, batchID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT method, (expected_amount*100)::bigint, (counted_amount*100)::bigint,
		(difference_amount*100)::bigint, COALESCE(justification,'')
		FROM finance.cash_batch_method WHERE tenant_id=$1 AND batch_id=$2 ORDER BY method`, tenantID, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CashBatchMethod{}
	for rows.Next() {
		var method CashBatchMethod
		if err := rows.Scan(&method.Method, &method.ExpectedCents, &method.CountedCents,
			&method.DifferenceCents, &method.Justification); err != nil {
			return nil, err
		}
		if active[method.Method] {
			result = append(result, method)
		}
	}
	return result, rows.Err()
}

func (r *Repository) GetCashBatch(ctx context.Context, id uuid.UUID) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := requireCashBatchScope(ctx, tx, tenantID, id); err != nil {
			return err
		}
		result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

func (r *Repository) ListCashBatches(ctx context.Context, status string, limit int) ([]CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []CashBatch{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+cashBatchColumns+`
			FROM finance.cash_batch WHERE tenant_id=$1 AND ($2='' OR status=$2)
			  AND ($4::uuid[] IS NULL OR company_id = ANY($4))
			ORDER BY created_at DESC, id DESC LIMIT $3`, tenantID, status, listLimit(limit), scopeCompanyIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanCashBatch(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(result) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, len(result))
		for i, batch := range result {
			ids[i] = batch.ID
		}
		counts, err := crossCompanyHistoricalCountsByBatch(ctx, tx, tenantID, ids)
		if err != nil {
			return err
		}
		for i := range result {
			result[i].CrossCompanyHistoricalCount = counts[result[i].ID]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// crossCompanyHistoricalCountsByBatch calcula, em uma única consulta
// agregada (sem N+1), a contagem de baixas históricas de outra empresa por
// lote — mesma regra de crossCompanyHistoricalPaymentCount, aplicada aos
// itens ativos (não liberados) de cada lote da lista (#261-A2, parecer
// 88af8d8 P2: a listagem deve expor a mesma contagem que o detalhe do mesmo
// lote, nunca ID de pagamento/título/parcela).
func crossCompanyHistoricalCountsByBatch(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, batchIDs []uuid.UUID) (map[uuid.UUID]int64, error) {
	result := make(map[uuid.UUID]int64, len(batchIDs))
	rows, err := tx.Query(ctx, `
		SELECT it.batch_id, count(DISTINCT pay.id)
		FROM finance.cash_batch_item it
		JOIN finance.cash_batch b ON b.tenant_id=it.tenant_id AND b.id=it.batch_id
		JOIN finance.payment pay ON pay.tenant_id=it.tenant_id AND pay.session_id=it.session_id
		JOIN finance.installment i ON i.tenant_id=pay.tenant_id AND i.id=pay.installment_id
		JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
		WHERE it.tenant_id=$1 AND it.batch_id = ANY($2) AND it.released_at IS NULL
		  AND t.company_id IS NOT NULL AND t.company_id <> b.company_id
		GROUP BY it.batch_id`, tenantID, batchIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var batchID uuid.UUID
		var count int64
		if err := rows.Scan(&batchID, &count); err != nil {
			return nil, err
		}
		result[batchID] = count
	}
	return result, rows.Err()
}

func (r *Repository) AddCashBatchSession(ctx context.Context, id uuid.UUID, expectedVersion int, sessionID, userID uuid.UUID) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashSessionInCompany(ctx, tx, tenantID, sessionID, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		err = tx.QueryRow(ctx, `SELECT status, version FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return ErrCashBatchInvalidState
		}
		if expectedVersion != version {
			return ErrVersionConflict
		}
		// Lock compartilhado com ReversePayment (ADR 0066 P4): serializa
		// inclusão da sessão em lote versus estorno de uma baixa dela
		// (rework parecer 2026-12-14).
		if _, err := tx.Exec(ctx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, sessionID); err != nil {
			return err
		}
		if err := insertCashBatchItem(ctx, tx, tenantID, id, sessionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		result, err = r.recalcCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

func (r *Repository) ReleaseCashBatchSession(ctx context.Context, id uuid.UUID, expectedVersion int, sessionID uuid.UUID) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashSessionInCompany(ctx, tx, tenantID, sessionID, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		err = tx.QueryRow(ctx, `SELECT status, version FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return ErrCashBatchInvalidState
		}
		if expectedVersion != version {
			return ErrVersionConflict
		}
		tag, err := tx.Exec(ctx, `UPDATE finance.cash_batch_item
			SET released_at=statement_timestamp(), updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND batch_id=$2 AND session_id=$3 AND released_at IS NULL`,
			tenantID, id, sessionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch
			SET status='draft', counted_amount=NULL, difference_amount=NULL,
				version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		result, err = r.recalcCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

func (r *Repository) CountCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int,
	counts []CashBatchCountInput, items []CashBatchItemJustification) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashBatchSessionsScope(ctx, tx, tenantID, id, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		err = tx.QueryRow(ctx, `SELECT status, version FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return ErrCashBatchInvalidState
		}
		if expectedVersion != version {
			return ErrVersionConflict
		}
		if err := lockCashBatchActiveSessions(ctx, tx, tenantID, id); err != nil {
			return err
		}
		activeMethods, err := activeCashBatchMethods(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		for _, count := range counts {
			if !paymentMethods[count.Method] || !activeMethods[count.Method] {
				return ErrInvalidHTTPFinanceRequest
			}
			if err := validateAmount(count.CountedCents, false); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE finance.cash_batch_method
				SET counted_amount=$4::numeric, difference_amount=$4::numeric - expected_amount,
					justification=COALESCE(NULLIF($5,''), justification),
					version=version+1, updated_at=statement_timestamp()
				WHERE tenant_id=$1 AND batch_id=$2 AND method=$3`,
				tenantID, id, count.Method, centsToNumericMust(count.CountedCents), strings.TrimSpace(count.Justification))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrInvalidHTTPFinanceRequest
			}
		}
		for _, item := range items {
			if strings.TrimSpace(item.Justification) == "" {
				continue
			}
			tag, err := tx.Exec(ctx, `UPDATE finance.cash_batch_item
				SET justification=$4, updated_at=statement_timestamp()
				WHERE tenant_id=$1 AND batch_id=$2 AND session_id=$3 AND released_at IS NULL`,
				tenantID, id, item.SessionID, strings.TrimSpace(item.Justification))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		result, err = r.recalcCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

func (r *Repository) CloseCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int, userID uuid.UUID) (CashBatch, Approval, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, Approval{}, err
	}
	var result CashBatch
	var approval Approval
	var needsApproval bool
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashBatchSessionsScope(ctx, tx, tenantID, id, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		var companyID, approvalID, destinationID uuid.UUID
		var requiresApproval bool
		err = tx.QueryRow(ctx, `SELECT status, version, company_id,
			COALESCE(approval_id, '00000000-0000-0000-0000-000000000000'::uuid), requires_approval,
			COALESCE(destination_session_id, '00000000-0000-0000-0000-000000000000'::uuid)
			FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&status, &version, &companyID, &approvalID, &requiresApproval, &destinationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "pending_approval" {
			return ErrCashBatchInvalidState
		}
		if status != "draft" {
			return ErrCashBatchInvalidState
		}
		if expectedVersion != version {
			return ErrVersionConflict
		}

		items, err := cashBatchItems(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := lockCashBatchActiveSessions(ctx, tx, tenantID, id); err != nil {
			return err
		}
		methods, err := cashBatchMethods(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		activeItems := 0
		for _, item := range items {
			if item.ReleasedAt != nil {
				continue
			}
			activeItems++
			if item.DifferenceCents != 0 && strings.TrimSpace(item.Justification) == "" {
				return ErrCashBatchJustificationRequired
			}
		}
		if activeItems == 0 {
			return ErrCashBatchNoItems
		}
		if len(methods) == 0 {
			return ErrCashBatchNotCounted
		}
		expectedTotal, countedTotal := int64(0), int64(0)
		for _, method := range methods {
			if method.CountedCents == nil {
				return ErrCashBatchNotCounted
			}
			expectedTotal += method.ExpectedCents
			countedTotal += *method.CountedCents
		}
		differenceTotal := countedTotal - expectedTotal

		// AC-33/invariante 10: cabeçalho, métodos ativos e itens ativos têm de
		// fechar iguais; um item cujo contado não aparece em nenhum método (ou
		// vice-versa) é estado inválido, nunca diferença zero silenciosa.
		itemExpected, itemCounted := int64(0), int64(0)
		for _, item := range items {
			if item.ReleasedAt != nil {
				continue
			}
			itemExpected += item.ExpectedCents
			itemCounted += item.CountedCents
		}
		if expectedTotal != itemExpected || countedTotal != itemCounted {
			return ErrCashBatchInvalidState
		}

		// Justificativa por método quando a contagem da tesouraria não é
		// explicada pelas contagens das sessões (ADR 0058 §6.2/AC-24).
		for _, method := range methods {
			explained := int64(0)
			for _, item := range items {
				if item.ReleasedAt != nil {
					continue
				}
				amounts, err := loadSessionCashAmounts(ctx, tx, tenantID, item.SessionID)
				if err != nil {
					return err
				}
				explained += amounts.CountedByMethod[method.Method]
			}
			if *method.CountedCents != explained && strings.TrimSpace(method.Justification) == "" {
				return ErrCashBatchJustificationRequired
			}
		}

		toleranceCents, toleranceLevel, err := resolveCashToleranceCents(ctx, tx, tenantID, "batch", time.Now(),
			companyID, uuid.Nil, r.cashToleranceGranularEnabled)
		if err != nil {
			return err
		}
		if absInt64(differenceTotal) > toleranceCents {
			key := fmt.Sprintf("cash-batch-close:%s:%d", id, version)
			existing, lookupErr := approvalByKey(ctx, tx, tenantID, key)
			switch {
			case lookupErr == nil:
				approval = existing.Approval
			case errors.Is(lookupErr, pgx.ErrNoRows):
				approval, err = scanApproval(tx.QueryRow(ctx, `
					INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,
						expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by,tolerance_applied_cents,tolerance_applied_level)
					VALUES ($1,$2,'cash_batch','cash_batch',$3,$4::numeric,$5::numeric,$6::numeric,$7::numeric,
						'batch_difference',$8,$9,$8,$10,$11)
					RETURNING `+approvalColumns,
					tenantID, companyID, id, centsToNumericMust(absInt64(differenceTotal)),
					centsToNumericMust(expectedTotal), centsToNumericMust(countedTotal),
					centsToNumericMust(differenceTotal), userID, key, toleranceCents, toleranceLevel))
				if err != nil {
					return err
				}
			default:
				return lookupErr
			}
			if approval.Kind != "cash_batch" || approval.SubjectID != id {
				return ErrIdempotencyConflict
			}
			if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET
				status='pending_approval', requires_approval=true, approval_id=$3,
				expected_amount=$4::numeric, counted_amount=$5::numeric, difference_amount=$6::numeric,
				version=version+1, updated_at=statement_timestamp()
				WHERE tenant_id=$1 AND id=$2`, tenantID, id, approval.ID,
				centsToNumericMust(expectedTotal), centsToNumericMust(countedTotal), centsToNumericMust(differenceTotal)); err != nil {
				return err
			}
			result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
			if err != nil {
				return err
			}
			if err := fillApprovalCashActionability(ctx, tx, tenantID, &approval); err != nil {
				return err
			}
			// Commit do estado pending_approval: o 409 sai depois do commit.
			needsApproval = true
			return nil
		}

		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET
			status='closed', closed_at=statement_timestamp(), closed_by=$3,
			expected_amount=$4::numeric, counted_amount=$5::numeric, difference_amount=$6::numeric,
			tolerance_applied_cents=$7, tolerance_applied_level=$8, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, userID,
			centsToNumericMust(expectedTotal), centsToNumericMust(countedTotal), centsToNumericMust(differenceTotal), toleranceCents, toleranceLevel); err != nil {
			return err
		}
		result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, Approval{}, err
	}
	if needsApproval {
		return result, approval, ErrCashToleranceExceeded
	}
	return result, Approval{}, nil
}

func (r *Repository) CancelCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashBatchSessionsScope(ctx, tx, tenantID, id, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		err = tx.QueryRow(ctx, `SELECT status, version FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).Scan(&status, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch status {
		case "draft", "pending_approval", "closed":
		default:
			return ErrCashBatchInvalidState
		}
		if expectedVersion != version {
			return ErrVersionConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch_item
			SET released_at=statement_timestamp(), updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, id); err != nil {
			return err
		}
		// ADR 0058 §6.2: em cancelled os totais do cabeçalho e dos métodos são
		// recalculados ou nulos a partir dos itens ativos (aqui, nenhum).
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch_method SET
			expected_amount=0, counted_amount=NULL, difference_amount=NULL, justification=NULL,
			version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND batch_id=$2`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET
			status='cancelled', expected_amount=NULL, counted_amount=NULL, difference_amount=NULL,
			version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

// ImportCashBatch fecha o ciclo do lote: exige destino aberto do mesmo
// tenant/empresa e fora das sess�es conferidas (validado tamb�m por gatilho),
// cria no m�ximo um movimento 'in' com o total de dinheiro conferido e nunca
// cria receita (ADR 0058 �6.2/AC-25). Repetir devolve o mesmo lote importado.
func (r *Repository) ImportCashBatch(ctx context.Context, id, destinationID, userID uuid.UUID) (CashBatch, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashBatch{}, err
	}
	var result CashBatch
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if err := requireCashBatchWriteScope(ctx, batchCompany); err != nil {
			return err
		}
		if err := requireCashBatchSessionsScope(ctx, tx, tenantID, id, batchCompany); err != nil {
			return err
		}
		var status string
		var version int
		var companyID, batchDestination uuid.UUID
		err = tx.QueryRow(ctx, `SELECT status, version, company_id,
			COALESCE(destination_session_id, '00000000-0000-0000-0000-000000000000'::uuid)
			FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
			Scan(&status, &version, &companyID, &batchDestination)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "imported" {
			if err := requireCashSessionInCompany(ctx, tx, tenantID, batchDestination, batchCompany); err != nil {
				return err
			}
			if destinationID != uuid.Nil && destinationID != batchDestination {
				return ErrIdempotencyConflict
			}
			result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
			return err
		}
		if status != "closed" {
			return ErrCashBatchInvalidState
		}
		destination := destinationID
		if destination == uuid.Nil {
			destination = batchDestination
		}
		if destination == uuid.Nil {
			return ErrCashBatchInvalidState
		}
		if err := requireCashSessionInCompany(ctx, tx, tenantID, destination, batchCompany); err != nil {
			return err
		}
		var destinationStatus string
		var destinationCompany uuid.UUID
		err = tx.QueryRow(ctx, `SELECT s.status, COALESCE(p.company_id, '00000000-0000-0000-0000-000000000000'::uuid)
			FROM finance.cash_session s JOIN finance.cash_point p ON p.tenant_id=s.tenant_id AND p.id=s.point_id
			WHERE s.tenant_id=$1 AND s.id=$2`, tenantID, destination).Scan(&destinationStatus, &destinationCompany)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCashBatchInvalidState
		}
		if err != nil {
			return err
		}
		if destinationStatus != "open" || destinationCompany != companyID {
			return ErrCashBatchInvalidState
		}
		var checked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.cash_batch_item
			WHERE tenant_id=$1 AND batch_id=$2 AND session_id=$3 AND released_at IS NULL)`,
			tenantID, id, destination).Scan(&checked); err != nil {
			return err
		}
		if checked {
			return ErrCashBatchInvalidState
		}

		var cashCents int64
		err = tx.QueryRow(ctx, `SELECT (counted_amount*100)::bigint FROM finance.cash_batch_method
			WHERE tenant_id=$1 AND batch_id=$2 AND method='cash'`, tenantID, id).Scan(&cashCents)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if cashCents > 0 {
			movementKey := "cash-batch-import:" + id.String()
			_, err = tx.Exec(ctx, `INSERT INTO finance.cash_movement
				(tenant_id, session_id, kind, amount, reason, idempotency_key)
				VALUES ($1,$2,'in',$3::numeric,'Importa��o de lote de confer�ncia',$4)`,
				tenantID, destination, centsToNumericMust(cashCents), movementKey)
			if err != nil {
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
					return err
				}
			}
		}

		if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET
			status='imported', imported_at=statement_timestamp(), destination_session_id=$3,
			version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, destination); err != nil {
			return err
		}

		items, err := cashBatchItems(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		sessions := make([]string, 0, len(items))
		for _, item := range items {
			if item.ReleasedAt == nil {
				sessions = append(sessions, fmt.Sprintf("%q", item.SessionID))
			}
		}
		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.cash_batch.imported",
			ResourceType:   "finance.cash_batch",
			ResourceID:     id,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(fmt.Sprintf(`{"batch_id":%q,"cash_cents":%d,"sessions":%d}`, id, cashCents, len(sessions))),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}
		if r.outboxEvents == nil {
			return ErrOutboxRequired
		}
		if _, err := r.outboxEvents.AppendTx(ctx, tx, outbox.Event{
			TenantID:       tenantID,
			AggregateType:  "finance.cash_batch",
			AggregateID:    id,
			EventType:      "finance.cash_batch.imported",
			Version:        1,
			IdempotencyKey: fmt.Sprintf("finance.cash_batch.imported:%s", id),
			Payload: []byte(fmt.Sprintf(`{"batch_id":%q,"company_id":%q,"sessions":[%s],"cash_cents":%d,"imported_at":%q}`,
				id, companyID, strings.Join(sessions, ","), cashCents, time.Now().UTC().Format(time.RFC3339Nano))),
		}); err != nil {
			return fmt.Errorf("publicar finance.cash_batch.imported: %w", err)
		}
		result, err = r.getCashBatchTx(ctx, tx, tenantID, id)
		return err
	})
	if err != nil {
		return CashBatch{}, err
	}
	return result, nil
}

// applyCashBatchDecision aplica, no mesmo commit da decis�o, a transi��o do
// lote: aprova��o fecha; rejei��o volta a rascunho, limpa a aprova��o e
// libera as sess�es para outro lote, sem apagar itens (AC-34).
func applyCashBatchDecision(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, approval Approval, decidedBy uuid.UUID, decision string) error {
	batchID := approval.SubjectID
	batchCompany, err := requireCashBatchScope(ctx, tx, tenantID, batchID)
	if err != nil {
		return err
	}
	if err := requireCashBatchSessionsScope(ctx, tx, tenantID, batchID, batchCompany); err != nil {
		return err
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM finance.cash_batch
		WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, batchID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lote %s da aprovação não visível no tenant/empresa: %w", batchID, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if status != "pending_approval" {
		return ErrCashBatchInvalidState
	}
	if decision == "approved" {
		_, err := tx.Exec(ctx, `UPDATE finance.cash_batch SET
			status='closed', closed_at=COALESCE(closed_at, statement_timestamp()),
			closed_by=COALESCE(closed_by, $3), tolerance_applied_cents=$4, tolerance_applied_level=$5,
			version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2`, tenantID, batchID, decidedBy, approval.ToleranceAppliedCents, approval.ToleranceAppliedLevel)
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch_item
		SET released_at=statement_timestamp(), updated_at=statement_timestamp()
		WHERE tenant_id=$1 AND batch_id=$2 AND released_at IS NULL`, tenantID, batchID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE finance.cash_batch_method
		SET expected_amount=0, counted_amount=NULL, difference_amount=NULL, justification=NULL,
			version=version+1, updated_at=statement_timestamp()
		WHERE tenant_id=$1 AND batch_id=$2`, tenantID, batchID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE finance.cash_batch SET
		status='draft', approval_id=NULL, requires_approval=false,
		expected_amount=NULL, counted_amount=NULL, difference_amount=NULL,
		version=version+1, updated_at=statement_timestamp()
		WHERE tenant_id=$1 AND id=$2`, tenantID, batchID)
	return err
}
