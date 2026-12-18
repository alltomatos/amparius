package finance

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// ApprovalOperationalService é o contrato autenticado de aprovação de baixa a
// pagar (ADR 0058 §3/§8, FIN-03C).
type ApprovalOperationalService interface {
	RequestPaymentApproval(ctx context.Context, idempotencyKey string, installmentID, companyID, requestedBy uuid.UUID, amountCents int64, bankAccountID uuid.UUID) (ApprovalWithDecision, error)
	RequestCashCloseApproval(ctx context.Context, idempotencyKey string, sessionID, requestedBy uuid.UUID) (ApprovalWithDecision, error)
	DecideApproval(ctx context.Context, approvalID, decidedBy, decidedByCompanyID uuid.UUID, decision, note string) (Approval, ApprovalDecision, error)
	ListApprovals(ctx context.Context, status, kind string, subjectID uuid.UUID) ([]ApprovalWithDecision, error)
	GetApproval(ctx context.Context, id uuid.UUID) (ApprovalWithDecision, error)
	ApprovalKind(ctx context.Context, id uuid.UUID, scope auth.FinanceCompanyScope) (string, error)
}

type approvalHandler struct {
	service       ApprovalOperationalService
	scopeResolver auth.FinanceScopeResolver
}

// ApprovalAuthenticatedRoutes monta as rotas de aprovação (ADR 0058 §8):
// criar/repetir pedido (finance:write), decidir (permissão resolvida pelo
// `kind` do pedido — L4) e listar a fila (finance:read). O resolvedor de
// escopo é usado apenas na resolução da permissão dinâmica, que roda antes do
// middleware de escopo; a decisão continua revalidando o escopo no handler.
func ApprovalAuthenticatedRoutes(service ApprovalOperationalService, resolvers ...auth.FinanceScopeResolver) []httpserver.AuthenticatedRoute {
	h := approvalHandler{service: service}
	if len(resolvers) > 0 {
		h.scopeResolver = resolvers[0]
	}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "POST /v1/finance/approvals", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.requestApproval)},
		{Pattern: "POST /v1/finance/approvals/{id}/decision", PermissionFunc: h.decisionPermission, Handler: h.available(h.decideApproval)},
		{Pattern: "GET /v1/finance/approvals", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listApprovals)},
		{Pattern: "GET /v1/finance/approvals/{id}", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getApproval)},
	}
}

// decisionPermission resolve a permissão exigida pela decisão conforme o
// `kind` do pedido (ADR 0058 §8/L4). O lookup usa o escopo financeiro efetivo:
// pedido fora do escopo (ou inexistente) volta como approve_payment para o
// handler responder 404 sem vazar existência; pedido visível de outra empresa
// resolve o `kind` real e o handler devolve 403 COMPANY_NOT_ALLOWED.
func (h approvalHandler) decisionPermission(r *http.Request, ctx context.Context, principal auth.Principal) (auth.Permission, error) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		return auth.PermissionFinanceApprovePayment, nil
	}
	if h.scopeResolver == nil {
		return "", auth.ErrAuthenticationUnavailable
	}
	scope, err := h.scopeResolver.ResolveFinanceCompanyScope(ctx, principal.TenantID, principal.UserID)
	if err != nil {
		return "", err
	}
	kind, err := h.service.ApprovalKind(ctx, id, scope)
	if err != nil {
		// Somente "pedido inexistente ou fora do escopo" cai no fallback de
		// approve_payment para o handler responder 404 sem vazar existência.
		// Qualquer outro erro (banco indisponível, timeout) falha fechado 503.
		if errors.Is(err, ErrNotFound) {
			return auth.PermissionFinanceApprovePayment, nil
		}
		return "", err
	}
	switch kind {
	case "cash_close":
		return auth.PermissionFinanceApproveCash, nil
	case "cash_batch":
		return auth.PermissionFinanceApproveCashBatch, nil
	default:
		return auth.PermissionFinanceApprovePayment, nil
	}
}

func (h approvalHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.service == nil {
			writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
			return
		}
		next(w, r)
	})
}

type approvalRequestPayload struct {
	InstallmentID *string `json:"installment_id"`
	CashSessionID *string `json:"cash_session_id"`
	CompanyID     *string `json:"company_id"`
	AmountCents   *int64  `json:"amount_cents"`
	BankAccountID *string `json:"bank_account_id"`
}

func (h approvalHandler) requestApproval(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "principal ausente")
		return
	}
	payload, err := decodeFinanceBody[approvalRequestPayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pedido de aprovação inválido")
		return
	}
	installmentID, err := optionalFinanceUUID("installment_id", payload.InstallmentID)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "installment_id inválido")
		return
	}
	sessionID, err := optionalFinanceUUID("cash_session_id", payload.CashSessionID)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "cash_session_id inválido")
		return
	}
	bankAccountID, err := optionalFinanceUUID("bank_account_id", payload.BankAccountID)
	if err != nil || (payload.BankAccountID != nil && bankAccountID == uuid.Nil) {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "bank_account_id inválido")
		return
	}
	if (installmentID == uuid.Nil) == (sessionID == uuid.Nil) {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "informe installment_id ou cash_session_id (exatamente um)")
		return
	}
	if sessionID != uuid.Nil {
		// Sessão sincronizada pelo relay: expected/counted/difference e a
		// empresa vêm do estado persistido da sessão/ponto, nunca do corpo
		// (ADR 0058 §6.1, B3 da CAIXA-02). #274: bank_account_id também não
		// se aplica a pedido de fechamento de caixa.
		if payload.CompanyID != nil || payload.AmountCents != nil || payload.BankAccountID != nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "company_id, amount_cents e bank_account_id não se aplicam a cash_session_id")
			return
		}
		approval, err := h.service.RequestCashCloseApproval(r.Context(), key, sessionID, principal.UserID)
		if err != nil {
			writeApprovalServiceError(w, r, err)
			return
		}
		writeFinanceProductionJSON(w, http.StatusOK, approvalResponse(approval.Approval, approval.Decision))
		return
	}
	companyID := principal.CompanyID
	if payload.CompanyID != nil {
		companyID, err = optionalFinanceUUID("company_id", payload.CompanyID)
		if err != nil || companyID == uuid.Nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "company_id inválido")
			return
		}
	}
	if payload.AmountCents == nil || *payload.AmountCents <= 0 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "amount_cents é obrigatório")
		return
	}
	approval, err := h.service.RequestPaymentApproval(r.Context(), key, installmentID, companyID, principal.UserID, *payload.AmountCents, bankAccountID)
	if err != nil {
		writeApprovalServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, approvalResponse(approval.Approval, approval.Decision))
}

type approvalDecisionPayload struct {
	Decision *string `json:"decision"`
	Note     *string `json:"note"`
}

func (h approvalHandler) decideApproval(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de aprovação inválido")
		return
	}
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "principal ausente")
		return
	}
	payload, err := decodeFinanceBody[approvalDecisionPayload](w, r)
	if err != nil || payload.Decision == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "decisão inválida")
		return
	}
	note := ""
	if payload.Note != nil {
		note = *payload.Note
	}
	approval, decision, err := h.service.DecideApproval(r.Context(), id, principal.UserID, principal.CompanyID, strings.TrimSpace(*payload.Decision), note)
	if err != nil {
		writeApprovalServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, approvalResponse(approval, &decision))
}

// getApproval devolve um pedido pelo id para a tela que precisa do desfecho
// (Caixa: sessão com fechamento pendente/aprovado). A visibilidade é a mesma
// da fila: o repositório aplica o escopo financeiro efetivo e pedido fora do
// escopo responde como inexistente.
func (h approvalHandler) getApproval(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de aprovação inválido")
		return
	}
	item, err := h.service.GetApproval(r.Context(), id)
	if err != nil {
		writeApprovalServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, approvalResponse(item.Approval, item.Decision))
}

// listApprovals aceita status, e os filtros aditivos kind/subject_id (AP-1/
// AP-2, F2 QHQ6ucNT/#265): kind/subject_id ausentes mantêm a resposta atual
// sem filtro; subject_id inválido é 400, nunca silenciosamente ignorado.
func (h approvalHandler) listApprovals(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	status := strings.TrimSpace(query.Get("status"))
	kind := strings.TrimSpace(query.Get("kind"))
	var subjectID uuid.UUID
	if raw := strings.TrimSpace(query.Get("subject_id")); raw != "" {
		var err error
		subjectID, err = uuid.Parse(raw)
		if err != nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "subject_id inválido")
			return
		}
	}
	items, err := h.service.ListApprovals(r.Context(), status, kind, subjectID)
	if err != nil {
		writeApprovalServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, approvalResponse(item.Approval, item.Decision))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

func approvalResponse(item Approval, decision *ApprovalDecision) map[string]any {
	status := "pending"
	response := map[string]any{
		"approval_id":     item.ID,
		"company_id":      item.CompanyID,
		"bank_account_id": optionalID(item.BankAccountID),
		"kind":            item.Kind,
		"subject_type":    item.SubjectType,
		"subject_id":      item.SubjectID,
		"amount_cents":    item.AmountCents,
		"reason_code":     item.ReasonCode,
		"requested_by":    item.RequestedBy,
		"requested_at":    item.RequestedAt.UTC().Format(time.RFC3339Nano),
	}
	response["tolerance_applied_cents"] = item.ToleranceAppliedCents
	response["tolerance_applied_level"] = item.ToleranceAppliedLevel
	// requested_by_name/decided_by_name são opcionais: só aparecem quando o
	// nome resolve no tenant. Ausência não é erro (fail-open de exibição); a
	// decisão e a segregação de funções continuam por id.
	if item.RequestedByName != "" {
		response["requested_by_name"] = item.RequestedByName
	}
	if decision != nil {
		status = decision.Decision
		response["decided_by"] = decision.DecidedBy
		response["decided_at"] = decision.DecidedAt.UTC().Format(time.RFC3339Nano)
		if decision.DecidedByName != "" {
			response["decided_by_name"] = decision.DecidedByName
		}
		if decision.Note != "" {
			response["note"] = decision.Note
		}
	}
	if item.ExpectedAmountCents != nil {
		response["expected_amount_cents"] = *item.ExpectedAmountCents
	}
	if item.CountedAmountCents != nil {
		response["counted_amount_cents"] = *item.CountedAmountCents
	}
	if item.DifferenceAmountCents != nil {
		response["difference_amount_cents"] = *item.DifferenceAmountCents
	}
	// actionable/blocked_reason são opcionais e só existem para pedidos de
	// caixa ainda sem decisão (fatia DDJDZPdO). Ausência = sem opinião: a tela
	// segue como hoje e a decisão continua revalidando o estado no servidor.
	if decision == nil && item.Actionable != nil {
		response["actionable"] = *item.Actionable
		if !*item.Actionable && item.BlockedReason != nil {
			response["blocked_reason"] = *item.BlockedReason
		}
	}
	// consumed é aditivo (AP-2): true quando algum payment já gravou este
	// approval_id (EXISTS, nunca o status da decisão). A tela de Contas a
	// pagar usa isto para mostrar "já utilizada" sem tentar a baixa.
	response["consumed"] = item.Consumed
	response["status"] = status
	return response
}

func writeApprovalServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrFinanceScopeDenied):
		writeFinanceProductionError(w, r, http.StatusForbidden, "FINANCE_SCOPE_DENIED", "empresa fora do escopo financeiro do usuário")
	case errors.Is(err, ErrFinanceScopeUnavailable):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE", "escopo financeiro indisponível")
	case errors.Is(err, ErrApprovalNotGranted):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_NOT_GRANTED", "aprovação não concedida para esta baixa")
	case errors.Is(err, ErrCashSessionApprovalNotPending):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_SESSION_APPROVAL_NOT_PENDING", "sessão de caixa não está pendente de aprovação")
	case errors.Is(err, ErrApprovalAlreadyUsed):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_ALREADY_USED", "aprovação já utilizada em outra baixa")
	case errors.Is(err, ErrApprovalAlreadyDecided):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_ALREADY_DECIDED", "aprovação já decidida")
	case errors.Is(err, ErrSelfApprovalNotAllowed):
		writeFinanceProductionError(w, r, http.StatusForbidden, "SELF_APPROVAL_NOT_ALLOWED", "quem solicitou a aprovação não pode decidi-la")
	case errors.Is(err, ErrCashCloseAuthorIndeterminate):
		writeFinanceProductionError(w, r, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE", "autoria do fechamento de caixa não determinável para decisão")
	case errors.Is(err, ErrCompanyNotAllowed):
		writeFinanceProductionError(w, r, http.StatusForbidden, "COMPANY_NOT_ALLOWED", "aprovador não tem permissão para decidir pedido de outra empresa")
	case errors.Is(err, ErrInvalidApprovalDecision):
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "decisão inválida")
	case errors.Is(err, ErrOutboxRequired):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
	default:
		writeFinanceProductionServiceError(w, r, err)
	}
}
