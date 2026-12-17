package finance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/audit"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrApprovalRequired é devolvido quando a baixa a pagar excede o teto
	// vigente (ou não há teto vigente, falha fechada) e precisa de aprovação
	// antes de ser executada (ADR 0058 §3, AC-07/AC-10). Nenhum payment é
	// gravado e a chave de idempotência da baixa não é consumida.
	ErrApprovalRequired = errors.New("baixa acima do teto exige aprovação")
	// ErrApprovalNotGranted cobre aprovação inexistente, não decidida, não
	// aprovada, ou cujo valor/parcela não corresponde à baixa solicitada
	// (AC-09).
	ErrApprovalNotGranted = errors.New("aprovação não concedida para esta baixa")
	// ErrApprovalAlreadyUsed é a reutilização de um approval_id já consumido
	// por outro pagamento (AC-09, UNIQUE(tenant_id, approval_id)).
	ErrApprovalAlreadyUsed = errors.New("aprovação já utilizada em outra baixa")
	// ErrApprovalAlreadyDecided é a segunda decisão sobre o mesmo pedido
	// (AC-08, UNIQUE(tenant_id, approval_id) em approval_decision).
	ErrApprovalAlreadyDecided = errors.New("aprovação já decidida")
	// ErrSelfApprovalNotAllowed é a segregação de funções (ADR 0058 §3, L4):
	// quem pediu a aprovação não pode decidi-la. A aplicação checa antes de
	// inserir; o gatilho approval_decision_reject_self é o backstop do banco.
	ErrSelfApprovalNotAllowed = errors.New("quem solicitou a aprovação não pode decidi-la")
	// ErrInvalidApprovalDecision cobre um valor de decisão fora do domínio
	// ('approved'/'rejected').
	ErrInvalidApprovalDecision = errors.New("decisão de aprovação inválida")
	// ErrCashSessionApprovalNotPending: o pedido de aprovação de fechamento só
	// vale para a sessão que o relay sincronizou closed + requires_approval e
	// ainda sem approval_id (ADR 0058 §6.1). Sessão aberta, já aprovada ou
	// fechada sem pendência não entra por este caminho.
	ErrCashSessionApprovalNotPending = errors.New("sessão de caixa não está pendente de aprovação")
	// ErrCompanyNotAllowed é a decisão de um pedido cuja company_id difere da
	// empresa ativa do decisor (ADR 0056 §1, decisão do Ronaldo 06/12/2026,
	// Q1 de docs/design/fin-approval-queue-screen.md): o aprovador só decide
	// pedidos da empresa em que tem a permissão de decisão. Checado em código
	// (não há gatilho de banco para isto, diferente de ErrSelfApprovalNotAllowed).
	ErrCompanyNotAllowed = errors.New("aprovador não tem permissão para decidir pedido de outra empresa")
	// ErrApprovalRequesterMismatch é a retomada de uma aprovação de baixa a
	// pagar (AP-1, decisão do Líder/Ronaldo 14/12/2026, F2 fatia QHQ6ucNT/#265)
	// por alguém diferente de quem a solicitou: o approval_id fixa parcela e
	// valor, mas só o solicitante original pode concluir a baixa com ele,
	// mesmo que outro operador com finance:write conheça o id. Checado em
	// código antes de consumir a aprovação (não há gatilho de banco para isto).
	ErrApprovalRequesterMismatch = errors.New("somente quem solicitou a aprovação pode retomar a baixa com ela")
)

// PaymentThreshold é o teto vigente de baixa a pagar sem aprovação (ADR 0058
// §3). Ausência de linha vigente é falha fechada: toda baixa exige aprovação.
type PaymentThreshold struct {
	ID, TenantID, CompanyID uuid.UUID
	AmountCents             int64
	ValidFrom               time.Time
	ValidTo                 *time.Time
	Version                 int
}

// Approval é o pedido imutável de aprovação (ADR 0058 §1.2/§3). Nesta fatia
// (FIN-03C) só kind="payment_release"/subject_type="installment" é emitido
// pela aplicação; o restante do domínio (cash_close/cash_batch) é modelado
// no banco (migration 0060) para não exigir afrouxar CHECK nas fatias
// seguintes.
type Approval struct {
	ID, TenantID, CompanyID, SubjectID, RequestedBy uuid.UUID
	// BankAccountID é a conta escolhida no pedido de liberação de pagamento
	// AP (#274 §3.4); uuid.Nil quando ausente/legado/pedido de caixa.
	BankAccountID                                 uuid.UUID
	Kind, SubjectType, ReasonCode, IdempotencyKey string
	AmountCents                                   int64
	// Expected/Counted/Difference são o snapshot com sinal do fechamento de
	// caixa ou de lote (ADR 0058 §3); nulos em payment_release.
	ExpectedAmountCents, CountedAmountCents, DifferenceAmountCents *int64
	RequestedAt                                                    time.Time
	// RequestedByName é o nome do solicitante resolvido pelo serviço público
	// do módulo Identity (AppUserNames), nunca por SELECT direto em
	// identity.app_user (AGENTS.md §4). Fica vazio quando o resolvedor não está
	// configurado, quando o usuário não resolve no tenant ou quando a
	// resolução falha — o campo é só de exibição (fail-open).
	RequestedByName string
	// Actionable/BlockedReason são só de exibição/estado para a fila de
	// aprovação (fatia DDJDZPdO): preenchidos apenas para pedidos de caixa
	// (cash_close/cash_batch) ainda sem decisão, dizendo se a decisão ainda
	// pode ser aplicada e, quando não, o motivo. Nil nos demais casos: os
	// campos não saem do JSON e a tela segue como hoje. A autorização e o
	// resultado continuam por id: a decisão revalida o estado de verdade e
	// responde 409 quando ele já não permite aplicá-la.
	Actionable    *bool
	BlockedReason *string
	// Consumed é aditivo (AP-2, decisão do Líder/Arquiteto 14/12/2026, F2
	// QHQ6ucNT/#265): derivado de EXISTS(payment.approval_id = a.id), nunca
	// altera o status da decisão. Serve para a tela de Contas a pagar saber,
	// sem tentar a baixa, se uma aprovação já concedida já foi usada em outro
	// pagamento — inclusive em retomada concorrente — sem provocar 409.
	Consumed bool
}

// ApprovalDecision é a decisão (única, append-only) sobre um Approval.
type ApprovalDecision struct {
	ID, TenantID, ApprovalID, DecidedBy uuid.UUID
	Decision, Note                      string
	DecidedAt                           time.Time
	// DecidedByName é o nome do decisor resolvido pelo serviço público do
	// módulo Identity (AppUserNames); vazio quando não resolvido. Só exibição:
	// autorização e segregação de funções continuam por DecidedBy.
	DecidedByName string
}

const approvalColumns = `id,tenant_id,company_id,kind,subject_type,subject_id,(amount*100)::bigint,
	(expected_amount*100)::bigint,(counted_amount*100)::bigint,(difference_amount*100)::bigint,
	reason_code,requested_by,requested_at,idempotency_key,
	COALESCE(bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid)`

// approvalQualifiedColumns é o mesmo conjunto qualificado para consultas com
// LEFT JOIN em finance.approval_decision (id/tenant_id colidiriam sem alias).
const approvalQualifiedColumns = `a.id,a.tenant_id,a.company_id,a.kind,a.subject_type,a.subject_id,(a.amount*100)::bigint,
	(a.expected_amount*100)::bigint,(a.counted_amount*100)::bigint,(a.difference_amount*100)::bigint,
	a.reason_code,a.requested_by,a.requested_at,a.idempotency_key,
	COALESCE(a.bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid)`

func scanApproval(row pgx.Row) (Approval, error) {
	var item Approval
	err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.Kind, &item.SubjectType, &item.SubjectID,
		&item.AmountCents, &item.ExpectedAmountCents, &item.CountedAmountCents, &item.DifferenceAmountCents,
		&item.ReasonCode, &item.RequestedBy, &item.RequestedAt, &item.IdempotencyKey, &item.BankAccountID)
	return item, err
}

// scanApprovalWithDecision lê o pedido junto da decisão (colunas nulas quando
// ainda pendente), no formato `approvalQualifiedColumns` + decisão.
func scanApprovalWithDecision(row pgx.Row, tenantID uuid.UUID) (ApprovalWithDecision, error) {
	var item ApprovalWithDecision
	var decisionID *uuid.UUID
	var decision, note *string
	var decidedBy *uuid.UUID
	var decidedAt *time.Time
	err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.Kind, &item.SubjectType, &item.SubjectID,
		&item.AmountCents, &item.ExpectedAmountCents, &item.CountedAmountCents, &item.DifferenceAmountCents,
		&item.ReasonCode, &item.RequestedBy, &item.RequestedAt, &item.IdempotencyKey, &item.BankAccountID,
		&decisionID, &decision, &decidedBy, &decidedAt, &note)
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	if decisionID != nil {
		item.Decision = &ApprovalDecision{ID: *decisionID, TenantID: tenantID, ApprovalID: item.ID,
			Decision: *decision, DecidedBy: *decidedBy, DecidedAt: *decidedAt, Note: *note}
	}
	return item, nil
}

// scanApprovalWithDecisionAndActionability lê o pedido, a decisão e o motivo
// de bloqueio calculado por approvalCashActionabilityColumns, na ordem usada
// pela fila e pelo detalhe. Pedido decidido não recebe actionable: a decisão
// já aconteceu e a tela não precisa de opinião de aplicabilidade.
func scanApprovalWithDecisionAndActionability(row pgx.Row, tenantID uuid.UUID) (ApprovalWithDecision, error) {
	var item ApprovalWithDecision
	var decisionID *uuid.UUID
	var decision, note *string
	var decidedBy *uuid.UUID
	var decidedAt *time.Time
	var blockedReason *string
	if err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.Kind, &item.SubjectType, &item.SubjectID,
		&item.AmountCents, &item.ExpectedAmountCents, &item.CountedAmountCents, &item.DifferenceAmountCents,
		&item.ReasonCode, &item.RequestedBy, &item.RequestedAt, &item.IdempotencyKey, &item.BankAccountID,
		&decisionID, &decision, &decidedBy, &decidedAt, &note,
		&blockedReason, &item.Consumed); err != nil {
		return ApprovalWithDecision{}, err
	}
	if decisionID != nil {
		item.Decision = &ApprovalDecision{ID: *decisionID, TenantID: tenantID, ApprovalID: item.ID,
			Decision: *decision, DecidedBy: *decidedBy, DecidedAt: *decidedAt, Note: *note}
	}
	if item.Decision == nil {
		item.Actionable, item.BlockedReason = approvalCashActionability(item.Kind, blockedReason)
	}
	return item, nil
}

// approvalBlocked* são os motivos exibidos na fila de aprovação quando um
// pedido de caixa já não pode ser decidido (fatia DDJDZPdO). São rótulos de
// estado calculados para exibição; a decisão continua revalidando o estado de
// verdade e respondendo 409 quando obsoleto.
const (
	approvalBlockedCashSessionNotPending    = "cash_session_not_pending"
	approvalBlockedCashSessionAlreadyLinked = "cash_session_already_linked"
	approvalBlockedAmountSnapshotChanged    = "amount_snapshot_changed"
	approvalBlockedCashSessionMissing       = "cash_session_missing"
	approvalBlockedCashBatchNotPending      = "cash_batch_not_pending"
	approvalBlockedCashBatchMissing         = "cash_batch_missing"
)

// approvalCashJoins e approvalCashActionabilityColumns calculam, na MESMA
// consulta da listagem/criação e sempre dentro do schema finance (AGENTS.md
// §4, sem JOIN entre schemas), se o pedido de caixa ainda pode ser decidido.
//
// blocked_reason repete a regra de applyCashCloseDecision/applyCashBatchDecision
// sem substituí-la; NULL para cash_close/cash_batch significa aplicável. O
// chamador só emite actionable/blocked_reason para kind de caixa e pedido sem
// decisão.
const approvalCashJoins = `
		LEFT JOIN finance.cash_session cs
			ON a.kind = 'cash_close' AND cs.tenant_id = a.tenant_id AND cs.id = a.subject_id
		LEFT JOIN finance.cash_batch cb
			ON a.kind = 'cash_batch' AND cb.tenant_id = a.tenant_id AND cb.id = a.subject_id`

const approvalCashActionabilityColumns = `
			CASE
				WHEN a.kind = 'cash_close' THEN
					CASE
						WHEN cs.id IS NULL THEN 'cash_session_missing'
						WHEN cs.status = 'closed' THEN
							CASE
								WHEN NOT cs.requires_approval THEN 'cash_session_not_pending'
								WHEN cs.approval_id IS NOT NULL THEN 'cash_session_already_linked'
								WHEN (cs.expected_amount*100)::bigint IS DISTINCT FROM (a.expected_amount*100)::bigint
								  OR (cs.counted_amount*100)::bigint IS DISTINCT FROM (a.counted_amount*100)::bigint
								  OR (cs.difference_amount*100)::bigint IS DISTINCT FROM (a.difference_amount*100)::bigint
									THEN 'amount_snapshot_changed'
								ELSE NULL
							END
						WHEN cs.status = 'open' AND cs.approval_id = a.id THEN NULL
						ELSE 'cash_session_not_pending'
					END
				WHEN a.kind = 'cash_batch' THEN
					CASE
						WHEN cb.id IS NOT NULL AND cb.status = 'pending_approval' THEN NULL
						WHEN cb.id IS NOT NULL THEN 'cash_batch_not_pending'
						ELSE 'cash_batch_missing'
					END
			END`

// approvalCashActionability converte o motivo calculado em SQL nos campos
// opcionais do Approval. Só pedidos de caixa pendentes têm opinião; para os
// demais kinds ambos ficam nil e o JSON não traz os campos.
func approvalCashActionability(kind string, blockedReason *string) (*bool, *string) {
	if kind != "cash_close" && kind != "cash_batch" {
		return nil, nil
	}
	actionable := blockedReason == nil
	return &actionable, blockedReason
}

// fillApprovalCashActionability preenche os campos de estado de um pedido
// criado/repetido na mesma transação, com uma única consulta (LEFT JOIN nas
// tabelas de Caixa). Não altera nem bloqueia nada: só descreve o estado atual
// para a resposta de criação/replay.
func fillApprovalCashActionability(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, approval *Approval) error {
	if approval.ID == uuid.Nil {
		return nil
	}
	var blockedReason *string
	err := tx.QueryRow(ctx, `
		SELECT `+approvalCashActionabilityColumns+`
		FROM finance.approval a`+approvalCashJoins+`
		WHERE a.tenant_id = $1 AND a.id = $2`,
		tenantID, approval.ID).Scan(&blockedReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	approval.Actionable, approval.BlockedReason = approvalCashActionability(approval.Kind, blockedReason)
	return nil
}

// resolvePaymentThresholdCents devolve o teto vigente em centavos na data
// informada, com a mesma precedência CNPJ>tenant do finance.charge_rule
// (0059); nil quando não há teto vigente (falha fechada: o chamador deve
// tratar como "sempre exige aprovação").
func resolvePaymentThresholdCents(ctx context.Context, tx pgx.Tx, tenantID, companyID uuid.UUID, onDate time.Time) (*int64, error) {
	// FIN-03G: valid_from/valid_to são datas civis e os limites são
	// inclusivos (contrato finance-titles-payments-v1). A data considerada é a
	// data civil do pagamento em America/Sao_Paulo — a mesma convenção do
	// ADR 0058 §2.2 para finance.charge_rule —, não o dia UTC: comparar com o
	// timestamp cru fazia o teto deixar de valer às 00:00 do próprio valid_to
	// (e o dia UTC cortaria às 21:00 de Brasília). Fail-closed preservado:
	// sem teto vigente, a baixa exige aprovação.
	rows, err := tx.Query(ctx, `
		SELECT (amount*100)::bigint FROM finance.payment_threshold
		WHERE tenant_id=$1
		  AND valid_from<=(($2::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date
		  AND (valid_to IS NULL OR valid_to>=(($2::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date)
		  AND (company_id=$3 OR company_id IS NULL)
		ORDER BY (company_id IS NOT NULL) DESC, valid_from DESC
		LIMIT 1`, tenantID, onDate, optionalUUID(companyID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var cents int64
	if err := rows.Scan(&cents); err != nil {
		return nil, err
	}
	return &cents, rows.Err()
}

// RequestPaymentApproval cria (ou repete, por idempotência) o pedido de
// aprovação de uma baixa a pagar acima do teto (ADR 0058 §3, AC-07/AC-32).
// A chave de idempotência enviada na baixa original é gravada em
// approval.idempotency_key — domínio separado de payment.idempotency_key —
// e repetir a mesma chave com o mesmo installment_id/valor/empresa/conta
// devolve o mesmo pedido sem duplicar; corpo diferente é ErrIdempotencyConflict.
// #274: usa o lock canônico payment-release e a mesma fronteira transacional
// da baixa AP; a chave já pertencente a um payment é conflito cross-route.
func (r *Repository) RequestPaymentApproval(ctx context.Context, idempotencyKeyValue string, installmentID, companyID, requestedBy uuid.UUID, amountCents int64, bankAccountID uuid.UUID) (ApprovalWithDecision, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	if installmentID == uuid.Nil || companyID == uuid.Nil || requestedBy == uuid.Nil {
		return ApprovalWithDecision{}, ErrNotFound
	}
	if err := validateAmount(amountCents, true); err != nil {
		return ApprovalWithDecision{}, err
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return ApprovalWithDecision{}, err
	}

	var result ApprovalWithDecision
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, financePaymentReleaseLock, key); err != nil {
			return err
		}
		var txErr error
		result, txErr = requestPaymentApprovalTx(ctx, tx, tenantID, key, installmentID, companyID, requestedBy, amountCents, bankAccountID)
		return txErr
	})
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	items := []ApprovalWithDecision{result}
	r.enrichApprovalNames(ctx, tenantID, items)
	return items[0], nil
}

// requestPaymentApprovalTx é o corpo transacional do pedido de aprovação de
// parcela, sem abrir transação nem adquirir lock (o chamador detém o lock
// canônico payment-release no mesmo tx).
func requestPaymentApprovalTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, installmentID, companyID, requestedBy uuid.UUID, amountCents int64, bankAccountID uuid.UUID) (ApprovalWithDecision, error) {
	if installmentID == uuid.Nil || companyID == uuid.Nil || requestedBy == uuid.Nil {
		return ApprovalWithDecision{}, ErrNotFound
	}
	if err := validateAmount(amountCents, true); err != nil {
		return ApprovalWithDecision{}, err
	}
	// Resolve parcela → título → empresa e autoriza a visibilidade antes
	// da coerência (#261-A2): parcela inexistente ou fora do escopo → 404;
	// título visível de outra empresa que a declarada → 403.
	titleCompanyID, err := installmentCompanyID(ctx, tx, tenantID, installmentID)
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	if titleCompanyID == nil {
		if err := requireFinanceVisibility(ctx, uuid.Nil); err != nil {
			return ApprovalWithDecision{}, err
		}
	} else {
		if err := requireFinanceVisibility(ctx, *titleCompanyID); err != nil {
			return ApprovalWithDecision{}, err
		}
		if *titleCompanyID != companyID {
			return ApprovalWithDecision{}, ErrFinanceScopeDenied
		}
	}
	// Cross-route replay (AC-35 estendida): se a chave já é de um pagamento,
	// POST /approvals conflita em vez de criar/repetir pedido.
	if _, paymentErr := paymentByKey(ctx, tx, tenantID, key); paymentErr == nil {
		return ApprovalWithDecision{}, ErrIdempotencyConflict
	} else if !errors.Is(paymentErr, pgx.ErrNoRows) {
		return ApprovalWithDecision{}, paymentErr
	}
	existing, err := approvalByKey(ctx, tx, tenantID, key)
	if err == nil {
		if existing.Kind != "payment_release" || existing.SubjectType != "installment" || existing.SubjectID != installmentID ||
			existing.AmountCents != amountCents || existing.CompanyID != companyID || existing.BankAccountID != bankAccountID {
			return ApprovalWithDecision{}, ErrIdempotencyConflict
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ApprovalWithDecision{}, err
	}
	if bankAccountID != uuid.Nil {
		if err := requirePaymentReferencesScope(ctx, tx, tenantID, uuid.Nil, bankAccountID, titleCompanyID); err != nil {
			return ApprovalWithDecision{}, err
		}
		if err := requireActiveBankAccountForNewWrite(ctx, tx, tenantID, bankAccountID, titleCompanyID); err != nil {
			return ApprovalWithDecision{}, err
		}
	}
	approval, err := scanApproval(tx.QueryRow(ctx, `
		INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key,bank_account_id)
		VALUES ($1,$2,'payment_release','installment',$3,$4::numeric,'above_threshold',$5,$6,$7)
		RETURNING `+approvalColumns, tenantID, companyID, installmentID, centsToNumericMust(amountCents), requestedBy, key, optionalUUID(bankAccountID)))
	if err != nil {
		return ApprovalWithDecision{}, fmt.Errorf("gravar pedido de aprovação: %w", err)
	}
	if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
		Action:         "finance.payment.approval_requested",
		ResourceType:   "finance.approval",
		ResourceID:     approval.ID,
		Outcome:        audit.OutcomeSuccess,
		Detail:         []byte(fmt.Sprintf(`{"installment_id":%q,"amount_cents":%d}`, installmentID, amountCents)),
		RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
	}); auditErr != nil {
		return ApprovalWithDecision{}, auditErr
	}
	return ApprovalWithDecision{Approval: approval}, nil
}

// approvalByKey devolve o pedido da chave de idempotência já com a decisão,
// quando houver (LEFT JOIN), para que o replay de criação responda o status
// real em vez de "pending".
func approvalByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (ApprovalWithDecision, error) {
	return scanApprovalWithDecision(tx.QueryRow(ctx, `
		SELECT `+approvalQualifiedColumns+`,
			d.id, d.decision, d.decided_by, d.decided_at, COALESCE(d.note,'')
		FROM finance.approval a
		LEFT JOIN finance.approval_decision d ON d.tenant_id = a.tenant_id AND d.approval_id = a.id
		WHERE a.tenant_id=$1 AND a.idempotency_key=$2`, tenantID, key), tenantID)
}

// RequestCashCloseApproval cria (ou repete, por idempotência) o pedido
// kind='cash_close' de uma sessão que o relay sincronizou já 'closed' com
// requires_approval=true e approval_id nulo (ADR 0058 §6.1, B3 da CAIXA-02).
// O pedido deriva expected/counted/difference e a empresa do estado persistido
// da sessão/ponto — nunca do corpo — e não altera a sessão: o vínculo em
// approval_id acontece na decisão aprovada (DecideApproval). Repetir a mesma
// chave com a mesma sessão devolve o mesmo pedido; conteúdo diferente é
// ErrIdempotencyConflict.
func (r *Repository) RequestCashCloseApproval(ctx context.Context, idempotencyKeyValue string, sessionID, requestedBy uuid.UUID) (ApprovalWithDecision, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	if sessionID == uuid.Nil || requestedBy == uuid.Nil {
		return ApprovalWithDecision{}, ErrNotFound
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return ApprovalWithDecision{}, err
	}

	var result ApprovalWithDecision
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		sessionCompany, err := requireCashSessionScope(ctx, tx, tenantID, sessionID)
		if err != nil {
			return err
		}
		if err := lockFinanceKey(ctx, tx, tenantID, "cash-close-approval", key); err != nil {
			return err
		}
		existing, err := approvalByKey(ctx, tx, tenantID, key)
		if err == nil {
			if existing.Kind != "cash_close" || existing.SubjectID != sessionID {
				return ErrIdempotencyConflict
			}
			if sessionCompany == nil || existing.CompanyID != *sessionCompany {
				return ErrFinanceScopeDenied
			}
			result = existing
			// Replay de pedido já decidido: a decisão carregada pelo
			// approvalByKey basta; não se calcula aplicabilidade para um pedido
			// que já foi decidido. Pedido pendente continua informando o estado.
			if result.Decision != nil {
				return nil
			}
			return fillApprovalCashActionability(ctx, tx, tenantID, &result.Approval)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		var status string
		var requiresApproval bool
		var linkedApproval uuid.UUID
		var pointCompany uuid.UUID
		var expectedCents, countedCents, differenceCents *int64
		err = tx.QueryRow(ctx, `
			SELECT s.status, s.requires_approval,
				COALESCE(s.approval_id, '00000000-0000-0000-0000-000000000000'::uuid),
				COALESCE(p.company_id, '00000000-0000-0000-0000-000000000000'::uuid),
				(s.expected_amount*100)::bigint, (s.counted_amount*100)::bigint, (s.difference_amount*100)::bigint
			FROM finance.cash_session s
			JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
			WHERE s.tenant_id=$1 AND s.id=$2`, tenantID, sessionID).
			Scan(&status, &requiresApproval, &linkedApproval, &pointCompany, &expectedCents, &countedCents, &differenceCents)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "closed" || !requiresApproval || linkedApproval != uuid.Nil ||
			expectedCents == nil || countedCents == nil || differenceCents == nil {
			return ErrCashSessionApprovalNotPending
		}
		if pointCompany == uuid.Nil {
			return ErrCashPointCompanyRequired
		}
		if sessionCompany == nil || pointCompany != *sessionCompany {
			return ErrFinanceScopeDenied
		}

		approval, err := requestCashCloseApproval(ctx, tx, tenantID, pointCompany, sessionID, requestedBy, key,
			*expectedCents, *countedCents, *differenceCents)
		if err != nil {
			return err
		}
		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.cash_close.approval_requested",
			ResourceType:   "finance.approval",
			ResourceID:     approval.ID,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(fmt.Sprintf(`{"session_id":%q,"expected_cents":%d,"counted_cents":%d,"difference_cents":%d}`, sessionID, *expectedCents, *countedCents, *differenceCents)),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}
		if err := fillApprovalCashActionability(ctx, tx, tenantID, &approval); err != nil {
			return err
		}
		result = ApprovalWithDecision{Approval: approval}
		return nil
	})
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	items := []ApprovalWithDecision{result}
	r.enrichApprovalNames(ctx, tenantID, items)
	return items[0], nil
}

// ApprovalKind devolve o `kind` do pedido para a rota de decisão resolver a
// permissão exigida (`finance:approve_payment`/`approve_cash`/
// `approve_cash_batch`) antes de chamar o handler (ADR 0058 §8).
//
// O PermissionFunc roda antes do middleware de escopo, então o handler resolve
// o escopo efetivo e o passa por valor. O lookup filtra pela visibilidade
// financeira: global vê todo o tenant; restrito vê somente a lista (lista
// vazia = nenhum pedido). Pedido invisível responde igual a inexistente
// (ErrNotFound → fallback approve_payment), sem revelar existência nem `kind`.
// A empresa ativa e a segregação de funções continuam sendo checadas na
// decisão (DecideApproval); um pedido visível de outra empresa mantém o 403.
func (r *Repository) ApprovalKind(ctx context.Context, id uuid.UUID, scope platformauth.FinanceCompanyScope) (string, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", err
	}
	var kind string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if scope.Global {
			return tx.QueryRow(ctx,
				`SELECT kind FROM finance.approval WHERE tenant_id=$1 AND id=$2`,
				tenantID, id).Scan(&kind)
		}
		companyIDs := make([]uuid.UUID, 0, len(scope.CompanyIDs))
		for _, companyID := range scope.CompanyIDs {
			if companyID != uuid.Nil {
				companyIDs = append(companyIDs, companyID)
			}
		}
		return tx.QueryRow(ctx,
			`SELECT kind FROM finance.approval WHERE tenant_id=$1 AND id=$2 AND company_id = ANY($3)`,
			tenantID, id, companyIDs).Scan(&kind)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return kind, nil
}

func centsToNumericMust(cents int64) string {
	v, err := centsToNumeric(cents)
	if err != nil {
		return "0"
	}
	return v
}

// DecideApproval registra a decisão (aprovar/rejeitar) de um pedido (ADR
// 0058 §3, AC-08). Segregação de funções: decidedBy == approval.requested_by
// é recusado em código (ErrSelfApprovalNotAllowed) e, como backstop, pelo
// gatilho approval_decision_reject_self. decidedByCompanyID é a empresa ativa
// do decisor (ADR 0056 §1). A ordem é: visibilidade pelo escopo financeiro
// efetivo (#261) e depois empresa ativa. Pedido fora do escopo responde como
// inexistente (ErrNotFound), sem revelar existência; pedido visível de outra
// empresa é ErrCompanyNotAllowed (decisão do Ronaldo 06/12/2026, Q1 do desenho
// da fila de aprovação): o aprovador só decide pedidos da empresa onde tem a
// permissão. Uma segunda decisão sobre o mesmo pedido é
// ErrApprovalAlreadyDecided. Publica finance.approval.decided v1 via outbox na
// mesma transação (ADR §9); nota de decisão nunca entra no payload nem no
// audit.log.
func (r *Repository) DecideApproval(ctx context.Context, approvalID, decidedBy, decidedByCompanyID uuid.UUID, decision, note string) (Approval, ApprovalDecision, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Approval{}, ApprovalDecision{}, err
	}
	if approvalID == uuid.Nil || decidedBy == uuid.Nil || decidedByCompanyID == uuid.Nil {
		return Approval{}, ApprovalDecision{}, ErrNotFound
	}
	if decision != "approved" && decision != "rejected" {
		return Approval{}, ApprovalDecision{}, ErrInvalidApprovalDecision
	}

	var resultApproval Approval
	var resultDecision ApprovalDecision
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "approval-decision", approvalID.String()); err != nil {
			return err
		}
		approval, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalColumns+` FROM finance.approval WHERE tenant_id=$1 AND id=$2`, tenantID, approvalID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		// Ordem da política (#261, P2): primeiro a visibilidade pelo escopo
		// financeiro efetivo, depois a empresa ativa. Pedido invisível ao
		// escopo responde exatamente como inexistente (inclui restrito vazio),
		// sem distinguir existência; pedido visível mas de outra empresa
		// mantém o 403 COMPANY_NOT_ALLOWED já previsto no contrato.
		if err := requireFinanceCompany(ctx, approval.CompanyID); err != nil {
			if errors.Is(err, ErrFinanceScopeDenied) {
				return ErrNotFound
			}
			return err
		}
		if approval.CompanyID != decidedByCompanyID {
			return ErrCompanyNotAllowed
		}
		if approval.RequestedBy == decidedBy {
			return ErrSelfApprovalNotAllowed
		}
		var existingCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1 AND approval_id=$2`, tenantID, approvalID).Scan(&existingCount); err != nil {
			return err
		}
		if existingCount > 0 {
			return ErrApprovalAlreadyDecided
		}

		noteValue := optionalString(note)
		decisionRow := tx.QueryRow(ctx, `
			INSERT INTO finance.approval_decision (tenant_id,approval_id,decision,decided_by,note)
			VALUES ($1,$2,$3,$4,$5)
			RETURNING id,tenant_id,approval_id,decision,decided_by,decided_at`,
			tenantID, approvalID, decision, decidedBy, noteValue)
		var item ApprovalDecision
		if scanErr := decisionRow.Scan(&item.ID, &item.TenantID, &item.ApprovalID, &item.Decision, &item.DecidedBy, &item.DecidedAt); scanErr != nil {
			if _, ok := asUniqueViolation(scanErr, "approval_decision_tenant_approval_uq"); ok {
				return ErrApprovalAlreadyDecided
			}
			return scanErr
		}
		item.Note = note

		// Lote de caixa: a decisão aplica a transição no mesmo commit
		// (ADR 0058 §6.2) — aprovação fecha o lote; rejeição volta a draft e
		// libera as sessões (AC-34). O lote é lido sob o tenant/empresa do
		// decisor pela RLS.
		if approval.Kind == "cash_batch" {
			if err := applyCashBatchDecision(ctx, tx, tenantID, approval.SubjectID, decidedBy, decision); err != nil {
				return err
			}
		}
		// Fechamento de caixa sincronizado pelo relay: a aprovação vincula a
		// sessão 'closed' + requires_approval ao pedido no mesmo commit; só
		// então o gatilho do lote aceita a sessão (ADR 0058 §6.1, B3).
		if approval.Kind == "cash_close" {
			if err := applyCashCloseDecision(ctx, tx, tenantID, approval, decision); err != nil {
				return err
			}
		}

		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         "finance.payment.approval_decided",
			ResourceType:   "finance.approval",
			ResourceID:     approvalID,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(fmt.Sprintf(`{"approval_id":%q,"kind":%q,"decision":%q}`, approvalID, approval.Kind, decision)),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}

		if r.outboxEvents == nil {
			return ErrOutboxRequired
		}
		payload := fmt.Sprintf(`{"approval_id":%q,"kind":%q,"subject_id":%q,"decision":%q,"amount_cents":%d,"decided_at":%q}`,
			approvalID, approval.Kind, approval.SubjectID, decision, approval.AmountCents, item.DecidedAt.UTC().Format(time.RFC3339Nano))
		if _, err := r.outboxEvents.AppendTx(ctx, tx, outbox.Event{
			TenantID:       tenantID,
			AggregateType:  "finance.approval",
			AggregateID:    approvalID,
			EventType:      "finance.approval.decided",
			Version:        1,
			IdempotencyKey: fmt.Sprintf("finance.approval.decided:%s", approvalID),
			Payload:        []byte(payload),
		}); err != nil {
			return fmt.Errorf("publicar finance.approval.decided: %w", err)
		}

		resultApproval = approval
		resultDecision = item
		return nil
	})
	if err != nil {
		return Approval{}, ApprovalDecision{}, err
	}
	items := []ApprovalWithDecision{{Approval: resultApproval, Decision: &resultDecision}}
	r.enrichApprovalNames(ctx, tenantID, items)
	return items[0].Approval, *items[0].Decision, nil
}

// applyCashCloseDecision aplica a decisão de um pedido cash_close no mesmo
// commit (ADR 0058 §6.1/§8). Aprovado, a sessão sincronizada 'closed' +
// requires_approval sem approval_id recebe o vínculo (validando tenant,
// empresa do ponto e o snapshot aprovado); a sessão 'open' do fluxo online já
// vinculada ao mesmo pedido permanece intacta. Rejeitado, nada muda: a sessão
// continua fora do lote porque o gatilho exige decisão aprovada e vínculo.
func applyCashCloseDecision(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, approval Approval, decision string) error {
	if decision != "approved" {
		return nil
	}
	if _, err := requireCashSessionScope(ctx, tx, tenantID, approval.SubjectID); err != nil {
		return err
	}
	var status string
	var requiresApproval bool
	var linkedApproval uuid.UUID
	var pointCompany uuid.UUID
	var expectedCents, countedCents, differenceCents *int64
	err := tx.QueryRow(ctx, `
		SELECT s.status, s.requires_approval,
			COALESCE(s.approval_id, '00000000-0000-0000-0000-000000000000'::uuid),
			COALESCE(p.company_id, '00000000-0000-0000-0000-000000000000'::uuid),
			(s.expected_amount*100)::bigint, (s.counted_amount*100)::bigint, (s.difference_amount*100)::bigint
		FROM finance.cash_session s
		JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
		WHERE s.tenant_id=$1 AND s.id=$2
		FOR UPDATE OF s`, tenantID, approval.SubjectID).
		Scan(&status, &requiresApproval, &linkedApproval, &pointCompany, &expectedCents, &countedCents, &differenceCents)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrApprovalNotGranted
	}
	if err != nil {
		return err
	}
	if pointCompany != approval.CompanyID {
		return ErrApprovalNotGranted
	}
	switch status {
	case "closed":
		if !requiresApproval || linkedApproval != uuid.Nil {
			return ErrApprovalNotGranted
		}
		if expectedCents == nil || countedCents == nil || differenceCents == nil ||
			approval.ExpectedAmountCents == nil || approval.CountedAmountCents == nil || approval.DifferenceAmountCents == nil ||
			*expectedCents != *approval.ExpectedAmountCents ||
			*countedCents != *approval.CountedAmountCents ||
			*differenceCents != *approval.DifferenceAmountCents {
			return ErrApprovalNotGranted
		}
		_, err := tx.Exec(ctx, `UPDATE finance.cash_session
			SET approval_id=$3, version=version+1, updated_at=statement_timestamp()
			WHERE tenant_id=$1 AND id=$2 AND status='closed'
			  AND requires_approval AND approval_id IS NULL`,
			tenantID, approval.SubjectID, approval.ID)
		return err
	case "open":
		// Fluxo online: CloseCashSession já vinculou o pedido no mesmo commit
		// que respondeu 409 CASH_TOLERANCE_EXCEEDED e ainda não gravou os
		// totais na sessão (isso só acontece no close efetivo).
		if linkedApproval != approval.ID {
			return ErrApprovalNotGranted
		}
		return nil
	default:
		return ErrApprovalNotGranted
	}
}

// approvedDecision devolve a decisão de um pedido, se houver; (ApprovalDecision{}, pgx.ErrNoRows) quando ainda não decidido.
func approvalDecisionByApprovalID(ctx context.Context, tx pgx.Tx, tenantID, approvalID uuid.UUID) (ApprovalDecision, error) {
	var item ApprovalDecision
	err := tx.QueryRow(ctx, `SELECT id,tenant_id,approval_id,decision,decided_by,decided_at,COALESCE(note,'') FROM finance.approval_decision WHERE tenant_id=$1 AND approval_id=$2`, tenantID, approvalID).
		Scan(&item.ID, &item.TenantID, &item.ApprovalID, &item.Decision, &item.DecidedBy, &item.DecidedAt, &item.Note)
	return item, err
}

// ApprovalWithDecision é um Approval com sua decisão, quando já houver uma
// (GET /v1/finance/approvals, ADR 0058 §8).
type ApprovalWithDecision struct {
	Approval
	Decision *ApprovalDecision
}

// approvalNameIDs coleta, sem repetição, os ids de solicitante e decisor de um
// lote de pedidos para uma única consulta de nomes por resposta.
func approvalNameIDs(items []ApprovalWithDecision) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items)*2)
	seen := make(map[uuid.UUID]struct{}, len(items)*2)
	add := func(id uuid.UUID) {
		if id == uuid.Nil {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for i := range items {
		add(items[i].RequestedBy)
		if items[i].Decision != nil {
			add(items[i].Decision.DecidedBy)
		}
	}
	return ids
}

// enrichApprovalNames preenche RequestedByName/DecidedByName pelo serviço
// público do módulo Identity (AppUserNames), em uma única consulta por
// resposta — solicitante e decisor juntos —, sem N+1. É fail-open só para
// exibição: sem resolvedor configurado, ou quando a resolução falha, os nomes
// ficam ausentes, o erro é registrado no log estruturado e a lista/detalhe
// continua respondendo. Autorização e segregação de funções seguem por id
// (requested_by/decided_by), nunca por nome.
func (r *Repository) enrichApprovalNames(ctx context.Context, tenantID uuid.UUID, items []ApprovalWithDecision) {
	if r.userNames == nil {
		return
	}
	ids := approvalNameIDs(items)
	if len(ids) == 0 {
		return
	}
	names, err := r.userNames.AppUserNames(ctx, tenantID, ids)
	if err != nil {
		logger := r.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("finance: resolver nomes de aprovação falhou; respondendo sem nomes",
			"error", err, "requested_ids", len(ids))
		return
	}
	for i := range items {
		if name := names[items[i].RequestedBy]; name != "" {
			items[i].RequestedByName = name
		}
		if items[i].Decision != nil {
			if name := names[items[i].Decision.DecidedBy]; name != "" {
				items[i].Decision.DecidedByName = name
			}
		}
	}
}

// ListApprovals lista os pedidos de aprovação do tenant, mais recentes
// primeiro, filtrando por status quando informado ("pending"/"approved"/
// "rejected"; vazio lista todos). kind e subjectID são filtros aditivos
// (AP-2/F2 QHQ6ucNT/#265, parecer `financeiro-f2-parecer-desenho-2026-12-14`):
// kind vazio não filtra; subjectID == uuid.Nil não filtra. Combinados, servem
// a tela de Contas a pagar para achar a aprovação de uma parcela específica
// sem depender do sessionStorage do navegador que a criou.
func (r *Repository) ListApprovals(ctx context.Context, status, kind string, subjectID uuid.UUID) ([]ApprovalWithDecision, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []ApprovalWithDecision{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT a.id,a.tenant_id,a.company_id,a.kind,a.subject_type,a.subject_id,(a.amount*100)::bigint,
				(a.expected_amount*100)::bigint,(a.counted_amount*100)::bigint,(a.difference_amount*100)::bigint,
				a.reason_code,a.requested_by,a.requested_at,a.idempotency_key,
				COALESCE(a.bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid),
				d.id, d.decision, d.decided_by, d.decided_at, COALESCE(d.note,''),
				`+approvalCashActionabilityColumns+`,
				EXISTS(SELECT 1 FROM finance.payment p WHERE p.tenant_id = a.tenant_id AND p.approval_id = a.id)
			FROM finance.approval a
			LEFT JOIN finance.approval_decision d ON d.tenant_id = a.tenant_id AND d.approval_id = a.id`+approvalCashJoins+`
			WHERE a.tenant_id = $1
			  AND ($2::uuid[] IS NULL OR a.company_id = ANY($2))
			  AND ($3 = '' OR a.kind = $3)
			  AND ($4::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR a.subject_id = $4)
			ORDER BY a.requested_at DESC, a.id DESC`, tenantID, scopeCompanyIDs, kind, subjectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanApprovalWithDecisionAndActionability(rows, tenantID)
			if err != nil {
				return err
			}
			currentStatus := "pending"
			if item.Decision != nil {
				currentStatus = item.Decision.Decision
			}
			if status != "" && status != currentStatus {
				continue
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar aprovações: %w", err)
	}
	r.enrichApprovalNames(ctx, tenantID, result)
	return result, nil
}

// GetApproval devolve um pedido pelo id com a mesma visibilidade da fila:
// global vê todo o tenant; restrito vê somente as empresas da lista. Pedido
// invisível responde como inexistente (ErrNotFound), sem revelar existência.
func (r *Repository) GetApproval(ctx context.Context, id uuid.UUID) (ApprovalWithDecision, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return ApprovalWithDecision{}, err
	}
	var item ApprovalWithDecision
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		item, err = scanApprovalWithDecisionAndActionability(tx.QueryRow(ctx, `
			SELECT `+approvalQualifiedColumns+`,
				d.id, d.decision, d.decided_by, d.decided_at, COALESCE(d.note,''),
				`+approvalCashActionabilityColumns+`,
				EXISTS(SELECT 1 FROM finance.payment p WHERE p.tenant_id = a.tenant_id AND p.approval_id = a.id)
			FROM finance.approval a
			LEFT JOIN finance.approval_decision d ON d.tenant_id = a.tenant_id AND d.approval_id = a.id`+approvalCashJoins+`
			WHERE a.tenant_id = $1 AND a.id = $2
			  AND ($3::uuid[] IS NULL OR a.company_id = ANY($3))`,
			tenantID, id, scopeCompanyIDs), tenantID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ApprovalWithDecision{}, ErrNotFound
	}
	if err != nil {
		return ApprovalWithDecision{}, fmt.Errorf("obter aprovação: %w", err)
	}
	items := []ApprovalWithDecision{item}
	r.enrichApprovalNames(ctx, tenantID, items)
	return items[0], nil
}

// SettlePayableInstallment executa a baixa a pagar com porta de aprovação
// por teto (ADR 0058 §3, AC-07/AC-08/AC-09/AC-10/AC-32). Sem approval_id:
// resolve o teto vigente (falha fechada quando não há teto) e, se o valor da
// baixa exceder o teto (ou não houver teto), cria/repete o pedido de
// aprovação e devolve ErrApprovalRequired com o Approval criado — nenhum
// payment é gravado e a Idempotency-Key da baixa não é consumida (fica
// guardada em approval.idempotency_key). Com approval_id: valida que a
// aprovação existe, foi decidida como "approved", corresponde exatamente à
// parcela/valor pedidos, e ainda não foi consumida por outro pagamento, e
// então delega ao motor de baixa da FIN-03B (SettleInstallment) passando o
// approval_id a gravar — a baixa em si usa uma Idempotency-Key nova,
// independente da usada no pedido de aprovação.
// GetInstallmentDirection devolve finance.title.direction ('payable' ou
// 'receivable') da parcela, para a camada HTTP escolher entre o fluxo de
// baixa a pagar com teto (SettlePayableInstallment) e o caminho a receber
// preservado (CreatePaymentIdempotent).
func (r *Repository) GetInstallmentDirection(ctx context.Context, installmentID uuid.UUID) (string, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", err
	}
	var direction string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireInstallmentScope(ctx, tx, tenantID, installmentID); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `SELECT t.direction FROM finance.installment i JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id WHERE i.tenant_id=$1 AND i.id=$2`, tenantID, installmentID)
		return row.Scan(&direction)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return direction, nil
}

func (r *Repository) SettlePayableInstallment(ctx context.Context, idempotencyKeyValue string, installmentID, companyID, requestedBy uuid.UUID, paymentAmountCents int64, paidAt time.Time, method, reference string, bankAccountID, cashSessionID, approvalID uuid.UUID) (Payment, Settlement, Approval, error) {
	if err := requireFinanceCompany(ctx, companyID); err != nil {
		return Payment{}, Settlement{}, Approval{}, err
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Payment{}, Settlement{}, Approval{}, err
	}
	if installmentID == uuid.Nil {
		return Payment{}, Settlement{}, Approval{}, ErrNotFound
	}
	if err := validateAmount(paymentAmountCents, true); err != nil {
		return Payment{}, Settlement{}, Approval{}, err
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return Payment{}, Settlement{}, Approval{}, err
	}
	// paidAtExplicit: só compara paid_at no replay quando o cliente enviou um
	// valor; quando omitido (zero), o servidor usa "agora" a cada chamada e
	// não deve ser comparado (rework #4). effectivePaidAt serve só para o teto;
	// o paidAt original (zero quando omitido) é preservado na baixa.
	paidAtExplicit := !paidAt.IsZero()
	effectivePaidAt := paidAt
	if effectivePaidAt.IsZero() {
		effectivePaidAt = time.Now()
	}

	var payment Payment
	var settlement Settlement
	var approval Approval
	var approvalRequired bool
	// #274 §§5.4/5.5: uma única transação e um único lock canônico por
	// tenant+chave (payment-release) cobrem replay de pagamento, replay/criação
	// de pedido, guardas de pedido novo, decisão de teto, escrita e auditoria.
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, financePaymentReleaseLock, key); err != nil {
			return err
		}
		if err := requireInstallmentScope(ctx, tx, tenantID, installmentID); err != nil {
			return err
		}
		titleCompany, err := installmentCompanyID(ctx, tx, tenantID, installmentID)
		if err != nil {
			return err
		}
		if titleCompany == nil {
			if err := requireFinanceCompany(ctx, uuid.Nil); err != nil {
				return err
			}
		} else if *titleCompany != companyID {
			return ErrFinanceScopeDenied
		}
		var direction string
		row := tx.QueryRow(ctx, `SELECT t.direction FROM finance.installment i JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id WHERE i.tenant_id=$1 AND i.id=$2`, tenantID, installmentID)
		if scanErr := row.Scan(&direction); scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return scanErr
		}
		if direction != "payable" {
			return ErrInvalidApprovalDecision
		}

		// (1) Pagamento existente pela Idempotency-Key: replay/compare antes de
		// qualquer guarda nova, teto ou criação de pedido. Replay válido admite
		// conta depois desativada; corpo divergente é conflito.
		existing, lookupErr := paymentByKey(ctx, tx, tenantID, key)
		if lookupErr == nil {
			if err := requirePaymentReferencesScope(ctx, tx, tenantID, existing.CashSessionID, existing.BankAccountID, titleCompany); err != nil {
				return err
			}
			if approvalID != uuid.Nil {
				loadedApproval, approvalErr := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalColumns+` FROM finance.approval WHERE tenant_id=$1 AND id=$2`, tenantID, approvalID))
				if approvalErr != nil {
					if errors.Is(approvalErr, pgx.ErrNoRows) {
						return ErrNotFound
					}
					return approvalErr
				}
				// AP-1 também vale no replay: a chave usada por outro
				// solicitante não devolve o pagamento de quem a gerou.
				if loadedApproval.RequestedBy != requestedBy {
					return ErrApprovalRequesterMismatch
				}
				approval = loadedApproval
			}
			if existing.InstallmentID != installmentID || existing.AmountCents != paymentAmountCents || existing.ApprovalID != approvalID ||
				existing.CashSessionID != cashSessionID || existing.BankAccountID != bankAccountID ||
				existing.Method != method || existing.Reference != reference ||
				(paidAtExplicit && !paidAt.Truncate(time.Microsecond).Equal(existing.PaidAt)) {
				return ErrIdempotencyConflict
			}
			settlementRow, settlementErr := scanSettlement(tx.QueryRow(ctx,
				`SELECT `+settlementColumns+` FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`, tenantID, existing.ID))
			if settlementErr != nil {
				return settlementErr
			}
			payment = existing
			settlement = settlementRow
			return nil
		}
		if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return lookupErr
		}

		if approvalID == uuid.Nil {
			// (2) Pedido de aprovação existente pela mesma chave: idêntico
			// devolve 409 APPROVAL_REQUIRED com o approval_id original, sem
			// linha nova, sem revalidar conta ativa e sem consultar teto.
			existingApproval, approvalErr := approvalByKey(ctx, tx, tenantID, key)
			if approvalErr == nil {
				if existingApproval.Kind != "payment_release" || existingApproval.SubjectType != "installment" ||
					existingApproval.SubjectID != installmentID || existingApproval.AmountCents != paymentAmountCents ||
					existingApproval.CompanyID != companyID || existingApproval.BankAccountID != bankAccountID {
					return ErrIdempotencyConflict
				}
				approval = existingApproval.Approval
				approvalRequired = true
				return nil
			}
			if !errors.Is(approvalErr, pgx.ErrNoRows) {
				return approvalErr
			}

			// (3) Sem pagamento nem pedido: guardas de pedido novo, teto e
			// escrita na mesma transação.
			if err := requirePaymentReferencesScope(ctx, tx, tenantID, cashSessionID, bankAccountID, titleCompany); err != nil {
				return err
			}
			if err := requireActiveBankAccountForNewWrite(ctx, tx, tenantID, bankAccountID, titleCompany); err != nil {
				return err
			}
			if cashSessionID != uuid.Nil {
				if err := requireOpenCashSession(ctx, tx, tenantID, cashSessionID); err != nil {
					return err
				}
			}
			thresholdCents, thresholdErr := resolvePaymentThresholdCents(ctx, tx, tenantID, companyID, effectivePaidAt)
			if thresholdErr != nil {
				return thresholdErr
			}
			if thresholdCents == nil || paymentAmountCents > *thresholdCents {
				createdApproval, createErr := requestPaymentApprovalTx(ctx, tx, tenantID, key, installmentID, companyID, requestedBy, paymentAmountCents, bankAccountID)
				if createErr != nil {
					return createErr
				}
				approval = createdApproval.Approval
				approvalRequired = true
				return nil
			}
			paid, settled, settleErr := settleInstallmentTx(ctx, tx, tenantID, key, installmentID, paymentAmountCents, effectivePaidAt, paidAtExplicit, method, reference, bankAccountID, cashSessionID, uuid.Nil)
			if settleErr != nil {
				return settleErr
			}
			payment, settlement = paid, settled
			return nil
		}

		// (5) Retomada com approval_id: mesma transação/lock; pagamento
		// existente já foi resolvido acima; sem pagamento, valida o pedido e
		// aplica as guardas de escrita nova à conta escolhida no corpo.
		loadedApproval, approvalErr := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalColumns+` FROM finance.approval WHERE tenant_id=$1 AND id=$2`, tenantID, approvalID))
		if approvalErr != nil {
			if errors.Is(approvalErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return approvalErr
		}
		if loadedApproval.Kind != "payment_release" || loadedApproval.SubjectType != "installment" ||
			loadedApproval.SubjectID != installmentID || loadedApproval.AmountCents != paymentAmountCents {
			return ErrApprovalNotGranted
		}
		if loadedApproval.RequestedBy != requestedBy {
			return ErrApprovalRequesterMismatch
		}
		decision, decisionErr := approvalDecisionByApprovalID(ctx, tx, tenantID, approvalID)
		if decisionErr != nil {
			if errors.Is(decisionErr, pgx.ErrNoRows) {
				return ErrApprovalNotGranted
			}
			return decisionErr
		}
		if decision.Decision != "approved" {
			return ErrApprovalNotGranted
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2)`, tenantID, approvalID).Scan(&used); err != nil {
			return err
		}
		if used {
			return ErrApprovalAlreadyUsed
		}
		if err := requirePaymentReferencesScope(ctx, tx, tenantID, cashSessionID, bankAccountID, titleCompany); err != nil {
			return err
		}
		if err := requireActiveBankAccountForNewWrite(ctx, tx, tenantID, bankAccountID, titleCompany); err != nil {
			return err
		}
		if cashSessionID != uuid.Nil {
			if err := requireOpenCashSession(ctx, tx, tenantID, cashSessionID); err != nil {
				return err
			}
		}
		paid, settled, settleErr := settleInstallmentTx(ctx, tx, tenantID, key, installmentID, paymentAmountCents, effectivePaidAt, paidAtExplicit, method, reference, bankAccountID, cashSessionID, approvalID)
		if settleErr != nil {
			return settleErr
		}
		payment, settlement, approval = paid, settled, loadedApproval
		return nil
	})
	if err != nil {
		return Payment{}, Settlement{}, Approval{}, err
	}
	if approvalRequired {
		return Payment{}, Settlement{}, approval, ErrApprovalRequired
	}
	return payment, settlement, approval, nil
}
