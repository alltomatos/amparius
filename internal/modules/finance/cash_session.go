package finance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrCashSessionAlreadyOpen   = errors.New("já existe caixa aberto para o usuário")
	ErrCashSessionAlreadyClosed = errors.New("sessão de caixa já fechada")
	ErrCashSessionNotOpener     = errors.New("apenas quem abriu a sessão de caixa pode operá-la")
)

type CashSessionPosition struct {
	OpenedAt time.Time
	ID       uuid.UUID
}

type CashSessionFilter struct {
	Status string
	After  *CashSessionPosition
	Limit  int
}

type CashClosure struct {
	CountedCents int64
	UserID       uuid.UUID
	Note         string
	// Counts é a contagem por forma de pagamento (v2 do contrato). 'cash' é
	// obrigatório e igual a CountedCents; os demais métodos alimentam o lote
	// de conferência (ADR 0058 §6.1). Vazio equivale a somente dinheiro.
	Counts map[string]int64
	// ApprovalID fecha a sessão com aprovação concedida quando a diferença
	// excede a tolerância vigente (ADR 0058 §6.1).
	ApprovalID uuid.UUID
	// ExpectedCents é a pré-condição opcional do fechamento (78nd6DmA): o
	// esperado que a tela mostrou ao operador. Quando informado, o servidor
	// compara com o esperado calculado na transação e recusa o fechamento com
	// ErrCashExpectedChanged se divergir, sem nenhum efeito colateral. Nil
	// preserva o comportamento anterior (relay/legado), porque o esperado
	// offline pode ser de outra réplica (ADR 0058 §6.1).
	ExpectedCents *int64
}

type CashReconciliation struct {
	Session          CashSession
	ExpectedCents    int64
	MovementInCents  int64
	MovementOutCents int64
	PaymentByMethod  map[string]int64
	// CrossCompanyHistoricalCount é a contagem de baixas da sessão vinculadas
	// a um título de outro CNPJ (decisão do Líder, #261-A2, parecer 8a570be
	// P2): o Caixa não esconde o valor histórico dos totais, mas também não
	// expõe qual título/parcela/conta é — só a contagem, sem nenhum ID da
	// outra empresa.
	CrossCompanyHistoricalCount int64
}

// crossCompanyHistoricalPaymentCount conta, sem devolver nenhum identificador
// da outra empresa, quantas baixas da(s) sessão(ões) informadas estão
// vinculadas a um título cuja empresa diverge da empresa informada (nil
// quando a sessão é do balde legado sem CNPJ — nesse caso a contagem é 0,
// pois não há empresa própria para comparar).
func crossCompanyHistoricalPaymentCount(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, sessionIDs []uuid.UUID, ownCompany *uuid.UUID) (int64, error) {
	if ownCompany == nil || len(sessionIDs) == 0 {
		return 0, nil
	}
	var count int64
	err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT pay.id)
		FROM finance.payment pay
		JOIN finance.installment i ON i.tenant_id=pay.tenant_id AND i.id=pay.installment_id
		JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
		WHERE pay.tenant_id=$1 AND pay.session_id = ANY($2) AND t.company_id IS NOT NULL AND t.company_id <> $3`,
		tenantID, sessionIDs, *ownCompany).Scan(&count)
	return count, err
}

const cashSessionColumns = `id, tenant_id, COALESCE(user_id, '00000000-0000-0000-0000-000000000000'::uuid),
	opened_at, closed_at, (opening_amount * 100)::bigint, status,
	(expected_amount * 100)::bigint, (counted_amount * 100)::bigint,
	(difference_amount * 100)::bigint, COALESCE(closed_by, '00000000-0000-0000-0000-000000000000'::uuid),
	COALESCE(close_note, ''), point_id, requires_approval,
	COALESCE(approval_id, '00000000-0000-0000-0000-000000000000'::uuid), tolerance_applied_cents, tolerance_applied_level`

func scanCashSession(row pgx.Row) (CashSession, error) {
	var item CashSession
	err := row.Scan(&item.ID, &item.TenantID, &item.UserID, &item.OpenedAt, &item.ClosedAt,
		&item.OpeningAmountCents, &item.Status, &item.ExpectedAmountCents, &item.CountedAmountCents,
		&item.DifferenceAmountCents, &item.ClosedBy, &item.CloseNote,
		&item.PointID, &item.RequiresApproval, &item.ApprovalID, &item.ToleranceAppliedCents, &item.ToleranceAppliedLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return item, err
}

// financePaymentReleaseLock é o lock canônico único por tenant+Idempotency-Key
// do fluxo de baixa/aprovação de parcela (#274 §§5.4/5.5): serializa
// POST /payments e POST /approvals entre si e retries concorrentes.
const financePaymentReleaseLock = "payment-release"

// Serialize submissions of the same key before any validation that depends on
// mutable state. Unique indexes also enforce the identity at rest.
func lockFinanceKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, operation, key string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, operation+":"+tenantID.String()+":"+key)
	return err
}

func (r *Repository) OpenCashSession(ctx context.Context, key string, item CashSession) (CashSession, error) {
	tenantID, err := tenantFor(ctx, item.TenantID)
	if err != nil {
		return CashSession{}, err
	}
	if item.UserID == uuid.Nil {
		return CashSession{}, ErrInvalidHTTPFinanceRequest
	}
	if item.PointID == uuid.Nil {
		return CashSession{}, ErrInvalidHTTPFinanceRequest
	}
	if err := validateAmount(item.OpeningAmountCents, false); err != nil {
		return CashSession{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return CashSession{}, err
	}
	amount, err := centsToNumeric(item.OpeningAmountCents)
	if err != nil {
		return CashSession{}, err
	}
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return CashSession{}, err
	}
	var result CashSession
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "cash-open", key); err != nil {
			return err
		}
		result, err = scanCashSession(tx.QueryRow(ctx, `SELECT `+cashSessionColumns+
			` FROM finance.cash_session WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key))
		if err == nil {
			// O replay respeita o escopo atual sem reavaliar guardas de abertura nova.
			if _, err := requireCashPointScope(ctx, tx, tenantID, item.PointID); err != nil {
				return err
			}
			if result.UserID != item.UserID || result.OpeningAmountCents != item.OpeningAmountCents ||
				result.PointID != item.PointID {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := lockActiveCashPointForOpening(ctx, tx, tenantID, item.PointID); err != nil {
			return err
		}

		// Uma sessão aberta por usuário (ADR 0047, preservado): trocar de
		// ponto encerra a anterior no ponto antigo antes de abrir a nova
		// (ADR 0058 §6.2). O encerramento automático usa o esperado como
		// contado (diferença zero) e fica identificado na nota.
		var openID, openPoint uuid.UUID
		openErr := tx.QueryRow(ctx, `SELECT id, point_id FROM finance.cash_session
			WHERE tenant_id=$1 AND user_id=$2 AND status='open' FOR UPDATE`, tenantID, item.UserID).
			Scan(&openID, &openPoint)
		if openErr != nil && !errors.Is(openErr, pgx.ErrNoRows) {
			return openErr
		}
		if openErr == nil {
			if openPoint == item.PointID {
				return ErrCashSessionAlreadyOpen
			}
			oldCompany, err := requireCashSessionScope(ctx, tx, tenantID, openID)
			if err != nil {
				return err
			}
			toleranceCents, toleranceLevel, err := resolveCashToleranceCents(ctx, tx, tenantID, "session", time.Now(),
				toleranceID(oldCompany), openPoint, r.cashToleranceGranularEnabled)
			if err != nil {
				return err
			}
			closed, closeErr := scanCashSession(tx.QueryRow(ctx, cashTotalsSQL+`
				UPDATE finance.cash_session SET
					status='closed', closed_at=statement_timestamp(), closed_by=$3,
					expected_amount=opening_amount + movements.total_in - movements.total_out + payments.cash,
					counted_amount=opening_amount + movements.total_in - movements.total_out + payments.cash,
					difference_amount=0,
					close_idempotency_key=$4, tolerance_applied_cents=$5, tolerance_applied_level=$6,
					close_note='Sessão encerrada automaticamente na troca de ponto',
					updated_at=statement_timestamp(), version=version+1
				FROM movements, payments WHERE tenant_id=$1 AND id=$2 RETURNING `+cashSessionColumns,
				tenantID, openID, item.UserID, "point-switch:"+openID.String(), toleranceCents, toleranceLevel))
			if closeErr != nil {
				return closeErr
			}
			if closed.CountedAmountCents != nil {
				if err := recordCashSessionCounts(ctx, tx, tenantID, closed.ID, item.UserID,
					map[string]int64{"cash": *closed.CountedAmountCents}); err != nil {
					return err
				}
			}
			if err := r.appendCashSessionClosedEvent(ctx, tx, tenantID, closed); err != nil {
				return err
			}
		}

		result, err = scanCashSession(tx.QueryRow(ctx, `
			INSERT INTO finance.cash_session (tenant_id,user_id,opening_amount,status,idempotency_key,point_id)
			VALUES ($1,$2,$3::numeric,'open',$4,$5) RETURNING `+cashSessionColumns,
			tenantID, item.UserID, amount, key, item.PointID))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "cash_session_tenant_open_user_uq" {
			return ErrCashSessionAlreadyOpen
		}
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return CashSession{}, err
	}
	// O nome do operador é resolvido pelo serviço do Identity depois do
	// commit: dentro da transação, a chamada abriria uma segunda conexão com a
	// primeira retida e poderia esgotar o pool sob concorrência (E4). É
	// enriquecimento de exibição: falha do Identity não invalida a sessão.
	result.OpenedByName = r.appUserNameOrEmpty(ctx, tenantID, result.UserID, "cash_session_open")
	return result, nil
}

func (r *Repository) ListCashSessionPage(ctx context.Context, filter CashSessionFilter) ([]CashSession, *CashSessionPosition, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	limit := listLimit(filter.Limit)
	var afterTime *time.Time
	var afterID *uuid.UUID
	if filter.After != nil {
		afterTime, afterID = &filter.After.OpenedAt, &filter.After.ID
	}
	result := []CashSession{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+cashSessionColumns+`
			FROM finance.cash_session WHERE tenant_id=$1 AND ($2='' OR status=$2)
			AND ($3::timestamptz IS NULL OR (opened_at,id) > ($3,$4::uuid))
			AND ($6::uuid[] IS NULL OR point_id IN (
				SELECT id FROM finance.cash_point WHERE tenant_id=$1 AND company_id = ANY($6)
			))
			ORDER BY opened_at,id LIMIT $5`, tenantID, filter.Status, afterTime, afterID, limit+1, scopeCompanyIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanCashSession(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	// Uma única chamada ao Identity para a página inteira, depois do commit:
	// antes, cada linha abria sua própria transação enquanto a transação da
	// lista ainda segurava conexão (N+1 e contenção de pool — cartão H3NKEMrq).
	names := r.appUserNamesOrEmpty(ctx, tenantID, cashSessionUserIDs(result), "cash_session_list")
	for i := range result {
		result[i].OpenedByName = names[result[i].UserID]
	}
	if len(result) <= limit {
		return result, nil, nil
	}
	last := result[limit-1]
	return result[:limit], &CashSessionPosition{OpenedAt: *last.OpenedAt, ID: last.ID}, nil
}

// A shared row lock permits concurrent appends while excluding the close
// update. The close takes its row lock before reading any totals.
func requireOpenCashSession(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR SHARE`,
		tenantID, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "open" {
		return ErrCashSessionAlreadyClosed
	}
	return nil
}

// requireOpenCashSessionOwnedBy additionally enforces that only the user who
// opened the session may append movements to it: closing/movement intent by
// anyone else is rejected before any mutation is attempted.
func requireOpenCashSessionOwnedBy(ctx context.Context, tx pgx.Tx, tenantID, id, userID uuid.UUID) error {
	var status string
	var openedBy uuid.UUID
	err := tx.QueryRow(ctx, `SELECT status, COALESCE(user_id, '00000000-0000-0000-0000-000000000000'::uuid)
		FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR SHARE`,
		tenantID, id).Scan(&status, &openedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "open" {
		return ErrCashSessionAlreadyClosed
	}
	if openedBy != userID {
		return ErrCashSessionNotOpener
	}
	return nil
}

// appUserName resolve o nome de um único usuário pelo serviço público do
// módulo Identity (r.userNames), nunca por SELECT direto em
// identity.app_user (AGENTS.md §4). Sem resolver configurado, ou sem userID,
// o nome fica vazio. Deve ser chamado fora de uma transação do Financeiro:
// o serviço do Identity abre transação própria e, dentro da nossa, prenderia
// duas conexões do pool por requisição.
func (r *Repository) appUserName(ctx context.Context, tenantID, userID uuid.UUID) (string, error) {
	names, err := r.appUserNames(ctx, tenantID, []uuid.UUID{userID})
	if err != nil {
		return "", err
	}
	return names[userID], nil
}

// appUserNames resolve os nomes de uma lista de usuários em uma única chamada
// (OpenedByName das listagens). Ignora uuid nulo e duplicados.
func (r *Repository) appUserNames(ctx context.Context, tenantID uuid.UUID, userIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	result := map[uuid.UUID]string{}
	if r.userNames == nil || len(userIDs) == 0 {
		return result, nil
	}
	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	unique := make([]uuid.UUID, 0, len(userIDs))
	for _, id := range userIDs {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	return r.userNames.AppUserNames(ctx, tenantID, unique)
}

// cashSessionUserIDs devolve os usuários de abertura das sessões, para a
// resolução em lote do nome.
func cashSessionUserIDs(items []CashSession) []uuid.UUID {
	userIDs := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		userIDs = append(userIDs, item.UserID)
	}
	return userIDs
}

const identityNameLookupFailureCounter = "amparius_identity_name_lookup_failed_total"

// appUserNameOrEmpty resolve opened_by_name como enriquecimento de exibição:
// se o Identity falhar depois do commit, a operação financeira já gravada não
// vira erro. Devolve nome vazio e registra a falha (métrica + log estruturado
// sem PII) para não ficar invisível. Nunca resolve uuid nulo (sessão legada).
func (r *Repository) appUserNameOrEmpty(ctx context.Context, tenantID, userID uuid.UUID, operation string) string {
	if userID == uuid.Nil {
		return ""
	}
	name, err := r.appUserName(ctx, tenantID, userID)
	if err != nil {
		r.recordNameLookupFailure(ctx, tenantID, operation)
		return ""
	}
	return name
}

// appUserNamesOrEmpty é a versão em lote do enriquecimento: falha do Identity
// devolve a página sem nomes, nunca erro da listagem.
func (r *Repository) appUserNamesOrEmpty(ctx context.Context, tenantID uuid.UUID, userIDs []uuid.UUID, operation string) map[uuid.UUID]string {
	names, err := r.appUserNames(ctx, tenantID, userIDs)
	if err != nil {
		r.recordNameLookupFailure(ctx, tenantID, operation)
		return map[uuid.UUID]string{}
	}
	return names
}

// recordNameLookupFailure conta e registra a falha do enriquecimento de nome.
// Só tenant opaco, request_id e operação: nada de nome, e-mail, URL ou query.
func (r *Repository) recordNameLookupFailure(ctx context.Context, tenantID uuid.UUID, operation string) {
	if r.metrics != nil {
		r.metrics.AddCounter(identityNameLookupFailureCounter, nil, 1)
	}
	if r.logger != nil {
		r.logger.LogAttrs(ctx, slog.LevelWarn, "finance_identity_name_lookup_failed",
			slog.String("tenant_id", tenantID.String()),
			slog.String("request_id", observability.CorrelationIDFromContext(ctx)),
			slog.String("module", "finance"),
			slog.String("operation", operation),
		)
	}
}

const cashDifferenceCounter = "amparius_finance_cash_session_close_difference_total"

// ErrCashExpectedChanged indica que o esperado enviado pelo cliente no
// fechamento não confere com o calculado pelo servidor na transação: a tela
// mostrou um número e o caixa mudou antes do POST (78nd6DmA). O fechamento é
// recusado sem efeito colateral — a sessão continua aberta, sem contagem e sem
// pedido de aprovação — para que o operador confirme a diferença correta.
var ErrCashExpectedChanged = errors.New("esperado do caixa mudou desde a conferência")

// CashExpectedChangedError carrega o estado real da sessão no momento da
// recusa. CountedCents/DifferenceCents são a projeção do corpo recusado contra
// o esperado real, nunca estado persistido: nada foi gravado.
type CashExpectedChangedError struct {
	Status          string
	ExpectedCents   int64
	CountedCents    int64
	DifferenceCents int64
}

func (e *CashExpectedChangedError) Error() string {
	return "esperado do caixa divergente do informado no fechamento"
}

func (e *CashExpectedChangedError) Is(target error) bool { return target == ErrCashExpectedChanged }

var ErrCashToleranceExceeded = errors.New("diferen�a de caixa acima da toler�ncia vigente")

func (r *Repository) CloseCashSession(ctx context.Context, id uuid.UUID, key string, closure CashClosure) (CashSession, Approval, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashSession{}, Approval{}, err
	}
	if closure.UserID == uuid.Nil {
		return CashSession{}, Approval{}, ErrInvalidHTTPFinanceRequest
	}
	if err := validateAmount(closure.CountedCents, false); err != nil {
		return CashSession{}, Approval{}, err
	}
	if closure.ExpectedCents != nil {
		if err := validateAmount(*closure.ExpectedCents, false); err != nil {
			return CashSession{}, Approval{}, err
		}
	}
	counts, err := normalizeCashCounts(closure.Counts, closure.CountedCents)
	if err != nil {
		return CashSession{}, Approval{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return CashSession{}, Approval{}, err
	}
	var result CashSession
	var approval Approval
	var closedNow, needsApproval bool
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sessionCompany, err := requireCashSessionScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if closure.ApprovalID != uuid.Nil {
			if err := requireApprovalScope(ctx, tx, tenantID, closure.ApprovalID); err != nil {
				return err
			}
		}
		if err := lockFinanceKey(ctx, tx, tenantID, "cash-close", key); err != nil {
			return err
		}
		existing, lookupErr := scanCashSession(tx.QueryRow(ctx, `SELECT `+cashSessionColumns+
			` FROM finance.cash_session WHERE tenant_id=$1 AND close_idempotency_key=$2`, tenantID, key))
		if lookupErr == nil {
			if existing.ID != id || existing.ClosedBy != closure.UserID ||
				existing.CountedAmountCents == nil || *existing.CountedAmountCents != closure.CountedCents ||
				existing.CloseNote != closure.Note ||
				(closure.ApprovalID != uuid.Nil && existing.ApprovalID != closure.ApprovalID) ||
				(closure.ExpectedCents != nil && (existing.ExpectedAmountCents == nil ||
					*existing.ExpectedAmountCents != *closure.ExpectedCents)) {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(lookupErr, ErrNotFound) {
			return lookupErr
		}

		var status string
		var openedBy, pointID, linkedApproval uuid.UUID
		lockErr := tx.QueryRow(ctx, `SELECT status, COALESCE(user_id, '00000000-0000-0000-0000-000000000000'::uuid), point_id,
				COALESCE(approval_id, '00000000-0000-0000-0000-000000000000'::uuid)
			FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE`, tenantID, id).
			Scan(&status, &openedBy, &pointID, &linkedApproval)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if lockErr != nil {
			return lockErr
		}
		if status != "open" {
			return ErrCashSessionAlreadyClosed
		}
		if openedBy != closure.UserID {
			return ErrCashSessionNotOpener
		}

		expectedCents, err := cashSessionExpectedCents(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		differenceCents := closure.CountedCents - expectedCents

		byKey, err := cashCloseApprovalByKey(ctx, tx, tenantID, toleranceID(sessionCompany), id, key,
			expectedCents, closure.CountedCents, differenceCents)
		if err != nil {
			return err
		}
		if closure.ApprovalID != uuid.Nil && byKey.ID != uuid.Nil {
			return ErrIdempotencyConflict
		}

		// Pré-condição opcional (78nd6DmA): o esperado que a tela mostrou precisa
		// ser o mesmo calculado aqui. A recusa acontece antes de qualquer
		// escrita — sem contagem, sem pedido de aprovação, sessão aberta — e só
		// vale para o fechamento sem approval_id; com aprovação quem manda é o
		// snapshot do pedido (APPROVAL_NOT_GRANTED), e sem o campo o
		// comportamento segue o legado/relay.
		if closure.ApprovalID == uuid.Nil && closure.ExpectedCents != nil && *closure.ExpectedCents != expectedCents {
			return &CashExpectedChangedError{
				Status:          status,
				ExpectedCents:   expectedCents,
				CountedCents:    closure.CountedCents,
				DifferenceCents: differenceCents,
			}
		}

		if closure.ApprovalID == uuid.Nil {
			approval = byKey
			if approval.ID == uuid.Nil {
				approval, _, err = findCashCloseApprovalForSnapshot(ctx, tx, tenantID, id, linkedApproval,
					toleranceID(sessionCompany), expectedCents, closure.CountedCents, differenceCents)
				if err != nil {
					return err
				}
			}
			var toleranceCents int64
			var toleranceLevel string
			if approval.ID == uuid.Nil {
				toleranceCents, toleranceLevel, err = resolveCashToleranceCents(ctx, tx, tenantID, "session", time.Now(),
					toleranceID(sessionCompany), pointID, r.cashToleranceGranularEnabled)
				if err != nil {
					return err
				}
				if absInt64(differenceCents) > toleranceCents {
					if sessionCompany == nil {
						return ErrCashPointCompanyRequired
					}
					approval, err = requestCashCloseApproval(ctx, tx, tenantID, *sessionCompany, id, closure.UserID, key,
						expectedCents, closure.CountedCents, differenceCents, toleranceCents, toleranceLevel)
					if err != nil {
						return err
					}
				}
			}
			if approval.ID != uuid.Nil {
				// A decomposição por forma de pagamento também vale no reuso:
				// repetir com o mesmo total e outra decomposição não pode
				// manter em silêncio a contagem antiga.
				if err := recordCashSessionCounts(ctx, tx, tenantID, id, closure.UserID, counts); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE finance.cash_session
					SET requires_approval=true, approval_id=$3, version=version+1, updated_at=statement_timestamp()
					WHERE tenant_id=$1 AND id=$2 AND (approval_id IS NULL OR approval_id<>$3)`,
					tenantID, id, approval.ID); err != nil {
					return err
				}
				// O detalhe do 409 precisa refletir a sessão real (aberta,
				// requires_approval e o pedido vinculado), não um zero value.
				result, err = scanCashSession(tx.QueryRow(ctx,
					`SELECT `+cashSessionColumns+` FROM finance.cash_session WHERE tenant_id=$1 AND id=$2`,
					tenantID, id))
				if err != nil {
					return err
				}
				// O pedido e o estado requires_approval precisam ser
				// commitados; o 409 é devolvido depois do commit, senão o
				// rollback desfaria a aprovação.
				needsApproval = true
				return nil
			}
			result, err = closeCashSessionRow(ctx, tx, tenantID, id, closure, key, uuid.Nil, false, &toleranceCents, &toleranceLevel)
			if err != nil {
				return err
			}
		} else {
			approval, err = scanApproval(tx.QueryRow(ctx, `SELECT `+approvalColumns+` FROM finance.approval
				WHERE tenant_id=$1 AND id=$2`, tenantID, closure.ApprovalID))
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrApprovalNotGranted
			}
			if err != nil {
				return err
			}
			if approval.Kind != "cash_close" || approval.SubjectType != "cash_session" || approval.SubjectID != id {
				return ErrApprovalNotGranted
			}
			if sessionCompany == nil || approval.CompanyID != *sessionCompany {
				return ErrApprovalNotGranted
			}
			decision, err := approvalDecisionByApprovalID(ctx, tx, tenantID, approval.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrApprovalNotGranted
			}
			if err != nil {
				return err
			}
			if decision.Decision != "approved" {
				return ErrApprovalNotGranted
			}
			if approval.ExpectedAmountCents == nil || approval.CountedAmountCents == nil || approval.DifferenceAmountCents == nil ||
				*approval.ExpectedAmountCents != expectedCents || *approval.CountedAmountCents != closure.CountedCents ||
				*approval.DifferenceAmountCents != differenceCents {
				return ErrApprovalNotGranted
			}
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.cash_session
				WHERE tenant_id=$1 AND approval_id=$2 AND id<>$3)`, tenantID, approval.ID, id).Scan(&used); err != nil {
				return err
			}
			if used {
				return ErrApprovalAlreadyUsed
			}
			result, err = closeCashSessionRow(ctx, tx, tenantID, id, closure, key, approval.ID, true, approval.ToleranceAppliedCents, approval.ToleranceAppliedLevel)
			if err != nil {
				return err
			}
		}
		if err := recordCashSessionCounts(ctx, tx, tenantID, id, closure.UserID, counts); err != nil {
			return err
		}
		if err := r.appendCashSessionClosedEvent(ctx, tx, tenantID, result); err != nil {
			return err
		}
		closedNow = true
		return nil
	})
	if err != nil {
		return CashSession{}, Approval{}, err
	}
	// Nome do operador fora da transação (E4) e como enriquecimento opcional:
	// o fechamento já está commitado, então falha do Identity não muda o
	// resultado nem mascara o 409 de tolerância.
	result.OpenedByName = r.appUserNameOrEmpty(ctx, tenantID, result.UserID, "cash_session_close")
	if needsApproval {
		return result, approval, ErrCashToleranceExceeded
	}
	if closedNow && result.DifferenceAmountCents != nil && *result.DifferenceAmountCents != 0 {
		r.metrics.AddCounter(cashDifferenceCounter, nil, 1)
		if r.logger != nil {
			r.logger.LogAttrs(ctx, slog.LevelWarn, "finance_cash_session_close_difference",
				slog.String("tenant_id", tenantID.String()),
				slog.String("session_id", id.String()),
				slog.String("user_id", closure.UserID.String()),
				slog.Int64("difference_amount_cents", *result.DifferenceAmountCents),
				slog.String("request_id", observability.CorrelationIDFromContext(ctx)),
				slog.String("trace_id", observability.TraceIDFromContext(ctx)),
			)
		}
	}
	return result, Approval{}, nil
}

func closeCashSessionRow(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID, closure CashClosure, key string, approvalID uuid.UUID, requiresApproval bool, toleranceCents *int64, toleranceLevel *string) (CashSession, error) {
	counted, err := centsToNumeric(closure.CountedCents)
	if err != nil {
		return CashSession{}, err
	}
	return scanCashSession(tx.QueryRow(ctx, cashTotalsSQL+`
		UPDATE finance.cash_session SET
			status='closed', closed_at=statement_timestamp(), closed_by=$4,
			expected_amount=opening_amount + movements.total_in - movements.total_out + payments.cash,
			counted_amount=$3::numeric,
			difference_amount=$3::numeric - (opening_amount + movements.total_in - movements.total_out + payments.cash),
			close_idempotency_key=$5, close_note=$6, requires_approval=$7, approval_id=$8,
			tolerance_applied_cents=$9, tolerance_applied_level=$10,
			updated_at=statement_timestamp(), version=version+1
		FROM movements, payments WHERE tenant_id=$1 AND id=$2 RETURNING `+cashSessionColumns,
		tenantID, id, counted, closure.UserID, key, optionalString(closure.Note), requiresApproval, optionalUUID(approvalID), toleranceCents, toleranceLevel))
}

// appendCashSessionClosedEvent publica finance.cash_session.closed v1 na
// outbox, na mesma transação do fechamento (ADR 0058 §9): UUIDs, enums e
// centavos, sem PII (nota livre nunca entra no evento).
func (r *Repository) appendCashSessionClosedEvent(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, session CashSession) error {
	if r.outboxEvents == nil {
		return ErrOutboxRequired
	}
	expected, counted, difference := int64(0), int64(0), int64(0)
	if session.ExpectedAmountCents != nil {
		expected = *session.ExpectedAmountCents
	}
	if session.CountedAmountCents != nil {
		counted = *session.CountedAmountCents
	}
	if session.DifferenceAmountCents != nil {
		difference = *session.DifferenceAmountCents
	}
	payload := fmt.Sprintf(`{"session_id":%q,"point_id":%q,"expected_cents":%d,"counted_cents":%d,"difference_cents":%d,"requires_approval":%t}`,
		session.ID, session.PointID, expected, counted, difference, session.RequiresApproval)
	if _, err := r.outboxEvents.AppendTx(ctx, tx, outbox.Event{
		TenantID:       tenantID,
		AggregateType:  "finance.cash_session",
		AggregateID:    session.ID,
		EventType:      "finance.cash_session.closed",
		Version:        1,
		IdempotencyKey: "finance.cash_session.closed:" + session.ID.String(),
		Payload:        []byte(payload),
	}); err != nil {
		return fmt.Errorf("publicar finance.cash_session.closed: %w", err)
	}
	return nil
}

func cashSessionExpectedCents(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (int64, error) {
	var cents int64
	err := tx.QueryRow(ctx, cashTotalsSQL+`
		SELECT (opening_amount + movements.total_in - movements.total_out + payments.cash) * 100
		FROM finance.cash_session CROSS JOIN movements CROSS JOIN payments
		WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&cents)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return cents, err
}

func cashCloseApprovalByKey(ctx context.Context, tx pgx.Tx, tenantID, companyID, sessionID uuid.UUID, key string,
	expectedCents, countedCents, differenceCents int64) (Approval, error) {
	existing, err := approvalByKey(ctx, tx, tenantID, key)
	if err == nil {
		if existing.Kind != "cash_close" || existing.SubjectType != "cash_session" || existing.SubjectID != sessionID || existing.CompanyID != companyID ||
			existing.ExpectedAmountCents == nil || existing.CountedAmountCents == nil || existing.DifferenceAmountCents == nil ||
			*existing.ExpectedAmountCents != expectedCents || *existing.CountedAmountCents != countedCents ||
			*existing.DifferenceAmountCents != differenceCents {
			return Approval{}, ErrIdempotencyConflict
		}
		return existing.Approval, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, err
	}
	return Approval{}, nil
}

func requestCashCloseApproval(ctx context.Context, tx pgx.Tx, tenantID, companyID, sessionID, requestedBy uuid.UUID, key string,
	expectedCents, countedCents, differenceCents, toleranceCents int64, toleranceLevel string) (Approval, error) {
	return scanApproval(tx.QueryRow(ctx, `
		INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,
			expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by,tolerance_applied_cents,tolerance_applied_level)
		VALUES ($1,$2,'cash_close','cash_session',$3,$4::numeric,$5::numeric,$6::numeric,$7::numeric,
			'cash_difference',$8,$9,$8,$10,$11)
		RETURNING `+approvalColumns,
		tenantID, companyID, sessionID, centsToNumericMust(absInt64(differenceCents)),
		centsToNumericMust(expectedCents), centsToNumericMust(countedCents), centsToNumericMust(differenceCents),
		requestedBy, key, toleranceCents, toleranceLevel))
}

// findCashCloseApprovalForSnapshot devolve o pedido cash_close da sessão com
// o mesmo snapshot (expected/counted/difference) e a mesma empresa do ponto.
// É a rede de segurança contra ciclo: repetir o fechamento com a mesma
// diferença e uma Idempotency-Key nova reusa o pedido em vez de criar outro.
// A ordem é por desfecho — aprovado, pendente, rejeitado — e, dentro do
// desfecho, o pedido já vinculado à sessão antes do mais recente. Assim um
// rejeitado mais novo não esconde um aprovado do mesmo snapshot (dados que o
// bug antigo deixou em hml) nem o vínculo atual é trocado sem necessidade.
// Pedido rejeitado só é devolvido quando não há aprovado/pendente: a tela
// mostra o desfecho e o operador corrige a contagem.
func findCashCloseApprovalForSnapshot(ctx context.Context, tx pgx.Tx, tenantID, sessionID, linkedApproval, companyID uuid.UUID, expectedCents, countedCents, differenceCents int64) (Approval, *ApprovalDecision, error) {
	item, err := scanApprovalWithDecision(tx.QueryRow(ctx, `
		SELECT `+approvalQualifiedColumns+`,
			d.id, d.decision, d.decided_by, d.decided_at, COALESCE(d.note,'')
		FROM finance.approval a
		LEFT JOIN finance.approval_decision d ON d.tenant_id = a.tenant_id AND d.approval_id = a.id
		WHERE a.tenant_id=$1 AND a.kind='cash_close' AND a.subject_type='cash_session'
		  AND a.subject_id=$2 AND a.company_id=$7
		  AND (a.expected_amount*100)::bigint=$3
		  AND (a.counted_amount*100)::bigint=$4
		  AND (a.difference_amount*100)::bigint=$5
		ORDER BY
			CASE
				WHEN d.decision = 'approved' THEN 0
				WHEN d.id IS NULL THEN 1
				ELSE 2
			END,
			CASE WHEN a.id = $6 THEN 0 ELSE 1 END,
			a.requested_at DESC, a.id DESC
		LIMIT 1`, tenantID, sessionID, expectedCents, countedCents, differenceCents, linkedApproval, companyID), tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, nil, nil
	}
	if err != nil {
		return Approval{}, nil, err
	}
	return item.Approval, item.Decision, nil
}

var paymentMethods = map[string]bool{"cash": true, "pix": true, "bank_transfer": true, "card": true, "boleto": true}

func normalizeCashCounts(counts map[string]int64, countedCents int64) (map[string]int64, error) {
	normalized := map[string]int64{"cash": countedCents}
	for method, cents := range counts {
		if !paymentMethods[method] {
			return nil, ErrInvalidHTTPFinanceRequest
		}
		if err := validateAmount(cents, false); err != nil {
			return nil, err
		}
		if method == "cash" && cents != countedCents {
			return nil, ErrInvalidAmount
		}
		normalized[method] = cents
	}
	return normalized, nil
}

// recordCashSessionCounts grava a contagem versionada por forma de pagamento:
// a linha ativa anterior � superseded e a nova entra com version+1, sem nunca
// alterar nem apagar a contagem antiga (ADR 0058 �6.1, AC-31).
func recordCashSessionCounts(ctx context.Context, tx pgx.Tx, tenantID, sessionID, userID uuid.UUID, counts map[string]int64) error {
	for method, cents := range counts {
		if _, err := tx.Exec(ctx, `UPDATE finance.cash_session_count
			SET superseded_at=statement_timestamp(), superseded_by=$4
			WHERE tenant_id=$1 AND session_id=$2 AND method=$3 AND superseded_at IS NULL`,
			tenantID, sessionID, method, userID); err != nil {
			return err
		}
		amount, err := centsToNumeric(cents)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO finance.cash_session_count
			(tenant_id,session_id,method,counted_amount,version)
			VALUES ($1,$2,$3,$4::numeric,
				COALESCE((SELECT max(version) FROM finance.cash_session_count
					WHERE tenant_id=$1 AND session_id=$2 AND method=$3),0)+1)`,
			tenantID, sessionID, method, amount); err != nil {
			return err
		}
	}
	return nil
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

const cashTotalsSQL = `WITH movements AS (
	SELECT COALESCE(sum(amount) FILTER (WHERE kind='in'), 0) AS total_in,
		COALESCE(sum(amount) FILTER (WHERE kind='out'), 0) AS total_out
	FROM finance.cash_movement WHERE tenant_id=$1 AND session_id=$2
), methods AS (
	SELECT pay.method, sum(pay.amount - COALESCE(rev.reversed, 0)) AS amount
	FROM finance.payment pay
	LEFT JOIN LATERAL (
		SELECT SUM(r.payment_amount_reversed) AS reversed
		FROM finance.payment_reversal r
		WHERE r.tenant_id=pay.tenant_id AND r.payment_id=pay.id
	) rev ON true
	WHERE pay.tenant_id=$1 AND pay.session_id=$2 GROUP BY pay.method
), payments AS (
	SELECT COALESCE(max(amount) FILTER (WHERE method='cash'), 0) AS cash,
		COALESCE(jsonb_object_agg(method, (amount * 100)::bigint), '{}'::jsonb) AS by_method
	FROM methods
) `

func (r *Repository) GetCashReconciliation(ctx context.Context, id uuid.UUID) (CashReconciliation, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashReconciliation{}, err
	}
	var result CashReconciliation
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sessionCompany, err := requireCashSessionScope(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		row := tx.QueryRow(ctx, cashTotalsSQL+`SELECT `+cashSessionColumns+`,
			(COALESCE(expected_amount, opening_amount + movements.total_in - movements.total_out + payments.cash) * 100)::bigint,
			(movements.total_in * 100)::bigint, (movements.total_out * 100)::bigint, payments.by_method
			FROM finance.cash_session CROSS JOIN movements CROSS JOIN payments WHERE tenant_id=$1 AND id=$2`, tenantID, id)
		item := &result.Session
		if err := row.Scan(&item.ID, &item.TenantID, &item.UserID, &item.OpenedAt, &item.ClosedAt,
			&item.OpeningAmountCents, &item.Status, &item.ExpectedAmountCents, &item.CountedAmountCents,
			&item.DifferenceAmountCents, &item.ClosedBy, &item.CloseNote,
			&item.PointID, &item.RequiresApproval, &item.ApprovalID, &item.ToleranceAppliedCents, &item.ToleranceAppliedLevel,
			&result.ExpectedCents, &result.MovementInCents, &result.MovementOutCents, &result.PaymentByMethod); err != nil {
			return err
		}
		result.CrossCompanyHistoricalCount, err = crossCompanyHistoricalPaymentCount(ctx, tx, tenantID, []uuid.UUID{id}, sessionCompany)
		if err != nil {
			return err
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return result, err
	}
	// Nome do operador fora da transação e como enriquecimento opcional:
	// falha do Identity devolve a conciliação sem nome, nunca erro.
	result.Session.OpenedByName = r.appUserNameOrEmpty(ctx, tenantID, result.Session.UserID, "cash_session_reconciliation")
	return result, nil
}
