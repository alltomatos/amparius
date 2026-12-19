package finance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// FinanceOperationalService é o contrato autenticado do financeiro usado pela
// jornada online da #76: título e baixa idempotente.
type FinanceOperationalService interface {
	ListCashTolerances(context.Context, cashToleranceInput, *string) (cashToleranceList, error)
	CreateCashTolerance(context.Context, cashToleranceInput) (CashTolerance, error)
	EndCashTolerance(context.Context, uuid.UUID, cashTolerancePatch) (CashTolerance, error)
	CreateBankAccount(context.Context, string, BankAccount) (BankAccount, bool, error)
	ListBankAccounts(context.Context, uuid.UUID, string, int, int) ([]BankAccount, error)
	ListTitleCostCenterHistory(context.Context, uuid.UUID, int, int) ([]CostCenterHistoryItem, *int, error)
	ListCostCenters(context.Context, uuid.UUID, string, int, int) ([]CostCenterListItem, error)
	ReclassifyTitleCategory(context.Context, string, uuid.UUID, uuid.UUID, int, string) (Title, error)
	ListCategories(context.Context, *uuid.UUID, string, int, int) ([]Category, error)
	CreateCategory(context.Context, categoryCreate) (Category, bool, error)
	UpdateCategory(context.Context, uuid.UUID, categoryPatch) (Category, error)
	CreateTitle(context.Context, Title) (Title, error)
	GetTitleByID(context.Context, uuid.UUID) (Title, error)
	GetTitleBalance(context.Context, uuid.UUID) (TitleBalance, error)
	ListTitlePage(context.Context, TitleListFilter) ([]Title, *TitleListPosition, error)
	FindDuplicateTitles(context.Context, TitleDuplicateFilter) (TitleDuplicateResult, error)
	ReclassifyTitleCostCenter(ctx context.Context, idempotencyKey string, titleID, newCostCenterID uuid.UUID, expectedVersion int, reasonCode string) (Title, error)
	ListInstallmentBalances(context.Context, uuid.UUID, int) ([]InstallmentBalance, error)
	ListInstallmentPage(context.Context, InstallmentListFilter) ([]InstallmentListItem, *InstallmentListPosition, error)
	GetInstallmentDirection(ctx context.Context, installmentID uuid.UUID) (string, error)
	SettlePayableInstallment(ctx context.Context, idempotencyKey string, installmentID, companyID, requestedBy uuid.UUID, paymentAmountCents int64, paidAt time.Time, method, reference string, bankAccountID, cashSessionID, approvalID uuid.UUID) (Payment, Settlement, Approval, error)
	SettleInstallment(ctx context.Context, idempotencyKey string, installmentID uuid.UUID, paymentAmountCents int64, paidAt time.Time, method, reference string, bankAccountID, cashSessionID uuid.UUID, approvalID ...uuid.UUID) (Payment, Settlement, error)
	OpenCashSession(context.Context, string, CashSession) (CashSession, error)
	ListCashSessionPage(context.Context, CashSessionFilter) ([]CashSession, *CashSessionPosition, error)
	GetCashSessionByID(context.Context, uuid.UUID) (CashSession, error)
	CloseCashSession(context.Context, uuid.UUID, string, CashClosure) (CashSession, Approval, error)
	GetCashReconciliation(context.Context, uuid.UUID) (CashReconciliation, error)
	RecordCashMovement(context.Context, string, CashMovement) (CashMovement, error)
	ListCashMovements(context.Context, uuid.UUID, int) ([]CashMovement, error)
	ProjectCashFlow(ctx context.Context, companyID uuid.UUID, horizonOverride *int) (CashFlowProjection, error)
	CreateCashPoint(context.Context, CashPoint) (CashPoint, error)
	ListCashPoints(context.Context) ([]CashPoint, error)
	UpdateCashPointStatus(ctx context.Context, id uuid.UUID, status string, expectedVersion int) (CashPoint, error)
	CreateCashBatch(context.Context, string, CashBatchRequest) (CashBatch, error)
	GetCashBatch(context.Context, uuid.UUID) (CashBatch, error)
	ListCashBatches(ctx context.Context, status string, limit int) ([]CashBatch, error)
	AddCashBatchSession(ctx context.Context, id uuid.UUID, expectedVersion int, sessionID, userID uuid.UUID) (CashBatch, error)
	ReleaseCashBatchSession(ctx context.Context, id uuid.UUID, expectedVersion int, sessionID uuid.UUID) (CashBatch, error)
	CountCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int, counts []CashBatchCountInput, items []CashBatchItemJustification) (CashBatch, error)
	CloseCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int, userID uuid.UUID) (CashBatch, Approval, error)
	CancelCashBatch(ctx context.Context, id uuid.UUID, expectedVersion int) (CashBatch, error)
	ImportCashBatch(ctx context.Context, id, destinationID, userID uuid.UUID) (CashBatch, error)
	CreatePaymentThreshold(ctx context.Context, companyID uuid.UUID, amountCents int64, validFrom time.Time, validTo *time.Time) (PaymentThreshold, error)
	EndPaymentThreshold(ctx context.Context, id uuid.UUID, validTo time.Time, expectedVersion int) (PaymentThreshold, error)
	ListPaymentThresholds(ctx context.Context, companyID uuid.UUID, onDate time.Time) ([]PaymentThreshold, error)
	ListTitleSettlements(ctx context.Context, titleID uuid.UUID, limit, offset int) ([]Settlement, error)
	PreviewInstallmentSettlement(ctx context.Context, titleID, installmentID uuid.UUID, paymentAmountCents *int64, paidAt time.Time) (SettlementResult, int64, error)
	ListPaymentPage(context.Context, PaymentListFilter) ([]PaymentListItem, *PaymentListPosition, error)
	GetPaymentByID(context.Context, uuid.UUID) (PaymentListItem, error)
	ExportPaymentsCSV(context.Context, PaymentListFilter, io.Writer, time.Time) (int64, error)
}

type productionHandler struct {
	service         FinanceOperationalService
	thresholdGrants auth.EffectivePermissionLister
}

// AuthenticatedRoutes monta as rotas financeiras com o escopo de tenant do
// middleware e as permissões finance:read/write. Repetir uma chave de
// idempotência com o mesmo corpo devolve o mesmo registro; com corpo diferente
// devolve 409 IDEMPOTENCY_CONFLICT.
func AuthenticatedRoutes(service FinanceOperationalService, grants ...auth.EffectivePermissionLister) []httpserver.AuthenticatedRoute {
	h := productionHandler{service: service}
	if len(grants) > 0 {
		h.thresholdGrants = grants[0]
	}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/finance/cash-tolerances", AuthorizeInHandler: true, Handler: h.available(h.listCashTolerances)},
		{Pattern: "POST /v1/finance/cash-tolerances", AuthorizeInHandler: true, Handler: h.available(h.createCashTolerance)},
		{Pattern: "PATCH /v1/finance/cash-tolerances/{id}", AuthorizeInHandler: true, Handler: h.available(h.endCashTolerance)},
		{Pattern: "GET /v1/finance/titles/{id}/cost-center-history", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listTitleCostCenterHistory)},
		{Pattern: "GET /v1/finance/bank-accounts", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listBankAccounts)},
		{Pattern: "POST /v1/finance/bank-accounts", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createBankAccount)},
		{Pattern: "GET /v1/finance/cost-centers", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCostCenters)},
		{Pattern: "GET /v1/finance/categories", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCategories)},
		{Pattern: "POST /v1/finance/categories", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createCategory)},
		{Pattern: "PATCH /v1/finance/categories/{id}", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.updateCategory)},
		{Pattern: "POST /v1/finance/titles", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createTitle)},
		{Pattern: "GET /v1/finance/titles", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listTitles)},
		{Pattern: "GET /v1/finance/titles/duplicates", Permission: auth.PermissionFinanceRead, Handler: h.available(h.findDuplicateTitles)},
		{Pattern: "GET /v1/finance/titles/{id}", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getTitle)},
		{Pattern: "GET /v1/finance/titles/{id}/installments", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listInstallments)},
		{Pattern: "GET /v1/finance/installments", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listInstallmentPage)},
		{Pattern: "GET /v1/finance/titles/{id}/settlements", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listTitleSettlements)},
		{Pattern: "GET /v1/finance/titles/{id}/installments/{installmentId}/settlement-preview", Permission: auth.PermissionFinanceRead, Handler: h.available(h.previewInstallmentSettlement)},
		{Pattern: "PATCH /v1/finance/titles/{id}/category", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.reclassifyTitleCategory)},
		{Pattern: "PATCH /v1/finance/titles/{id}/cost-center", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.reclassifyTitleCostCenter)},
		{Pattern: "GET /v1/finance/payments", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listPayments)},
		{Pattern: "GET /v1/finance/payments/export.csv", Permission: auth.PermissionFinanceRead, Handler: h.available(h.exportPaymentsCSV)},
		{Pattern: "GET /v1/finance/payments/{id}", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getPayment)},
		{Pattern: "POST /v1/finance/payments", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createPayment)},
		{Pattern: "POST /v1/finance/cash-sessions", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.openCashSession)},
		{Pattern: "GET /v1/finance/cash-sessions", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCashSessions)},
		{Pattern: "GET /v1/finance/cash-sessions/{id}", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getCashReconciliation)},
		{Pattern: "POST /v1/finance/cash-sessions/{id}/close", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.closeCashSession)},
		{Pattern: "POST /v1/finance/cash-movements", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.recordCashMovement)},
		{Pattern: "GET /v1/finance/cash-sessions/{id}/movements", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCashMovements)},
		{Pattern: "GET /v1/finance/cash-sessions/{id}/reconciliation", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getCashReconciliation)},
		{Pattern: "GET /v1/finance/cash-flow", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getCashFlow)},
		{Pattern: "POST /v1/finance/cash-points", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createCashPoint)},
		{Pattern: "GET /v1/finance/cash-points", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCashPoints)},
		{Pattern: "PATCH /v1/finance/cash-points/{id}", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.updateCashPointStatus)},
		{Pattern: "POST /v1/finance/cash-batches", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.createCashBatch)},
		{Pattern: "GET /v1/finance/cash-batches", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listCashBatches)},
		{Pattern: "GET /v1/finance/cash-batches/{id}", Permission: auth.PermissionFinanceRead, Handler: h.available(h.getCashBatch)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/sessions", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.addCashBatchSession)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/sessions/{sessionId}/release", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.releaseCashBatchSession)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/count", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.countCashBatch)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/close", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.closeCashBatch)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/cancel", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.cancelCashBatch)},
		{Pattern: "POST /v1/finance/cash-batches/{id}/import", Permission: auth.PermissionFinanceWrite, Handler: h.available(h.importCashBatch)},
		{Pattern: "POST /v1/finance/payment-thresholds", Permission: auth.PermissionFinanceConfigureApprovalThreshold, Handler: h.available(h.createPaymentThreshold)},
		{Pattern: "GET /v1/finance/payment-thresholds", Permission: auth.PermissionFinanceRead, Handler: h.available(h.listPaymentThresholds)},
		{Pattern: "PATCH /v1/finance/payment-thresholds/{id}", Permission: auth.PermissionFinanceConfigureApprovalThreshold, Handler: h.available(h.endPaymentThreshold)},
	}
}

func (h productionHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.service == nil {
			writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
			return
		}
		next(w, r)
	})
}

func (h productionHandler) createTitle(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeFinanceBody[titlePayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "título inválido")
		return
	}
	item, err := titleFromPayload(payload)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "título inválido")
		return
	}
	// A chave da requisição é a única fonte de idempotência da criação: o
	// corpo não pode sobrescrevê-la (o payload não tem esse campo) e o
	// repositório a persiste no mesmo commit do título e das parcelas.
	item.IdempotencyKey = key
	// company_id vem sempre do principal autenticado, nunca do corpo (L7,
	// ADR 0058 §1.1/AGENTS.md regra 2); ausente no contexto, o título fica
	// no balde "sem CNPJ".
	if principal, err := auth.PrincipalFromContext(r.Context()); err == nil {
		item.CompanyID = principal.CompanyID
	}
	created, err := h.service.CreateTitle(r.Context(), item)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := titleResponse(created)
	response["idempotency_key"] = created.IdempotencyKey
	writeFinanceProductionJSON(w, http.StatusCreated, response)
}

func (h productionHandler) listTitles(w http.ResponseWriter, r *http.Request) {
	filter, err := parseTitleListFilter(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	items, next, err := h.service.ListTitlePage(r.Context(), filter)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, titleResponse(item))
	}
	payload := map[string]any{"items": response}
	if next != nil {
		payload["next_cursor"] = next.encode()
	}
	writeFinanceProductionJSON(w, http.StatusOK, payload)
}

func (h productionHandler) getTitle(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de título inválido")
		return
	}
	item, err := h.service.GetTitleByID(r.Context(), id)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	balance, err := h.service.GetTitleBalance(r.Context(), id)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := titleResponse(item)
	response["paid_cents"] = balance.PaidCents
	response["balance_cents"] = balance.BalanceCents
	writeFinanceProductionJSON(w, http.StatusOK, response)
}

func (h productionHandler) listInstallments(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de título inválido")
		return
	}
	if _, err := h.service.GetTitleBalance(r.Context(), id); err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items, err := h.service.ListInstallmentBalances(r.Context(), id, 0)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, installmentBalanceResponse(item))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

type titleCostCenterReclassifyPayload struct {
	CostCenterID    *string `json:"cost_center_id"`
	ExpectedVersion *int    `json:"expected_version"`
	ReasonCode      *string `json:"reason_code"`
}

func (h productionHandler) reclassifyTitleCostCenter(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de título inválido")
		return
	}
	payload, err := decodeFinanceBody[titleCostCenterReclassifyPayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "reclassificação inválida")
		return
	}
	newCostCenterID, err := optionalFinanceUUID("cost_center_id", payload.CostCenterID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	if payload.ExpectedVersion == nil || *payload.ExpectedVersion <= 0 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "expected_version é obrigatório")
		return
	}
	if payload.ReasonCode == nil || strings.TrimSpace(*payload.ReasonCode) == "" {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "reason_code é obrigatório")
		return
	}
	updated, err := h.service.ReclassifyTitleCostCenter(r.Context(), key, id, newCostCenterID, *payload.ExpectedVersion, *payload.ReasonCode)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, titleResponse(updated))
}

func installmentBalanceResponse(item InstallmentBalance) map[string]any {
	response := installmentResponse(item.Installment)
	response["paid_cents"] = item.PaidCents
	response["balance_cents"] = item.BalanceCents
	return response
}

func (h productionHandler) createPayment(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeFinanceBody[struct {
		paymentPayload
		CashSessionID *string `json:"cash_session_id"`
		ApprovalID    *string `json:"approval_id"`
	}](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pagamento inválido")
		return
	}
	item, err := paymentFromPayload(payload.paymentPayload)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pagamento inválido")
		return
	}
	item.CashSessionID, err = optionalFinanceUUID("cash_session_id", payload.CashSessionID)
	if err != nil || (payload.CashSessionID != nil && item.CashSessionID == uuid.Nil) {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	approvalID, err := optionalFinanceUUID("approval_id", payload.ApprovalID)
	if err != nil || (payload.ApprovalID != nil && approvalID == uuid.Nil) {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}

	direction, err := h.service.GetInstallmentDirection(r.Context(), item.InstallmentID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}

	if direction == "payable" {
		principal, err := auth.PrincipalFromContext(r.Context())
		if err != nil || principal.UserID == uuid.Nil {
			writeFinanceProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "principal ausente")
			return
		}
		payment, _, approval, err := h.service.SettlePayableInstallment(r.Context(), key, item.InstallmentID, principal.CompanyID, principal.UserID,
			item.AmountCents, item.PaidAt, item.Method, item.Reference, item.BankAccountID, item.CashSessionID, approvalID)
		if err != nil {
			if errors.Is(err, ErrApprovalRequired) {
				response := approvalResponse(approval, nil)
				if loader, ok := h.service.(interface {
					GetApproval(context.Context, uuid.UUID) (ApprovalWithDecision, error)
				}); ok && approval.ID != uuid.Nil {
					if current, loadErr := loader.GetApproval(r.Context(), approval.ID); loadErr == nil {
						response = approvalResponse(current.Approval, current.Decision)
					}
				}
				writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
					"code":        "APPROVAL_REQUIRED",
					"message":     "baixa acima do teto exige aprovação",
					"approval_id": approval.ID,
					"details":     response,
					"traceId":     observability.TraceIDFromContext(r.Context()),
				})
				return
			}
			writeApprovalServiceError(w, r, err)
			return
		}
		response := paymentResponse(payment)
		response["cash_session_id"] = optionalID(payment.CashSessionID)
		response["approval_id"] = optionalID(payment.ApprovalID)
		writeFinanceProductionJSON(w, http.StatusCreated, response)
		return
	}

	created, _, err := h.service.SettleInstallment(r.Context(), key, item.InstallmentID, item.AmountCents, item.PaidAt, item.Method, item.Reference, item.BankAccountID, item.CashSessionID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := paymentResponse(created)
	response["cash_session_id"] = optionalID(created.CashSessionID)
	writeFinanceProductionJSON(w, http.StatusCreated, response)
}

func (h productionHandler) getCashFlow(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	companyID, err := uuid.Parse(strings.TrimSpace(query.Get("company_id")))
	if err != nil || companyID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "company_id é obrigatório e deve ser UUID válido")
		return
	}
	var horizonOverride *int
	if raw := strings.TrimSpace(query.Get("horizon_days")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "horizon_days deve ser inteiro entre 1 e 365")
			return
		}
		horizonOverride = &value
	}
	// company_id confiável para a RLS vem da query (leitura por CNPJ dentro
	// do mesmo tenant, ADR 0058 §8); nunca usado para escrita.
	ctx := db.WithCompany(r.Context(), companyID)
	projection, err := h.service.ProjectCashFlow(ctx, companyID, horizonOverride)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashFlowResponse(projection))
}

func cashFlowResponse(p CashFlowProjection) map[string]any {
	entries := make([]map[string]any, 0, len(p.Entries))
	for _, e := range p.Entries {
		entries = append(entries, map[string]any{
			"date":         e.Date.Format("2006-01-02"),
			"direction":    e.Direction,
			"amount_cents": e.AmountCents,
			"source":       e.Source,
			"reference_id": e.ReferenceID.String(),
		})
	}
	daily := make([]map[string]any, 0, len(p.DailyBalance))
	for _, d := range p.DailyBalance {
		daily = append(daily, map[string]any{
			"date":          d.Date.Format("2006-01-02"),
			"balance_cents": d.BalanceCents,
		})
	}
	excluded := make([]map[string]any, 0, len(p.BankOpeningBalanceExcluded))
	for _, item := range p.BankOpeningBalanceExcluded {
		var openingAt any
		if item.OpeningBalanceAt != nil {
			openingAt = *item.OpeningBalanceAt
		}
		excluded = append(excluded, map[string]any{
			"bank_account_id":       item.BankAccountID.String(),
			"reason":                item.Reason,
			"opening_balance_cents": item.OpeningBalanceCents,
			"opening_balance_at":    openingAt,
		})
	}
	return map[string]any{
		"company_id":                    p.CompanyID.String(),
		"horizon_days":                  p.HorizonDays,
		"start_date":                    p.StartDate.Format("2006-01-02"),
		"opening_balance_cents":         p.OpeningBalanceCents,
		"bank_balance_available":        p.BankBalanceAvailable,
		"entries":                       entries,
		"daily_balance":                 daily,
		"closing_balance_cents":         p.ClosingBalanceCents,
		"bank_opening_balance_excluded": excluded,
	}
}

func writeFinanceProductionServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var mismatch financeCompanyMismatch
	if errors.As(err, &mismatch) {
		message := mismatch.message
		if message == "" {
			message = "troque para a empresa do título"
		}
		writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
			"code": "FINANCE_COMPANY_MISMATCH", "message": message,
			"details": map[string]any{"company_id": optionalID(mismatch.companyID)}, "traceId": observability.TraceIDFromContext(r.Context()),
		})
		return
	}
	switch {
	case errors.Is(err, errCategoryInactive):
		writeFinanceProductionError(w, r, http.StatusConflict, "CATEGORY_INACTIVE", "categoria inativa")
	case errors.Is(err, errTitleCancelled):
		writeFinanceProductionError(w, r, http.StatusConflict, "TITLE_CANCELLED", "titulo cancelado")
	case errors.Is(err, errBankAccountDuplicate):
		writeFinanceProductionError(w, r, http.StatusConflict, "BANK_ACCOUNT_DUPLICATE", "já existe conta bancária com o mesmo banco, agência e número nesta empresa")
	case errors.Is(err, ErrBankAccountInactive):
		writeFinanceProductionError(w, r, http.StatusConflict, "BANK_ACCOUNT_INACTIVE", "conta bancária inativa; escolha uma conta ativa ou baixe sem conta")
	case errors.Is(err, ErrBankAccountCompanyRequired):
		writeFinanceProductionError(w, r, http.StatusConflict, "BANK_ACCOUNT_COMPANY_REQUIRED", "título sem empresa vinculada não aceita conta bancária")
	case errors.Is(err, ErrFinanceAmountLimitExceeded):
		writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_AMOUNT_LIMIT_EXCEEDED", "valor excede o limite monetário suportado")
	case errors.Is(err, errCashTolerancePermission):
		writeFinanceProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
	case errors.Is(err, errCashToleranceOverlap):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_TOLERANCE_OVERLAP", "vigência de tolerância sobreposta")
	case errors.Is(err, ErrFinanceScopeDenied):
		writeFinanceProductionError(w, r, http.StatusForbidden, "FINANCE_SCOPE_DENIED", "empresa fora do escopo financeiro do usuário")
	case errors.Is(err, ErrFinanceScopeUnavailable):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE", "escopo financeiro indisponível")
	case errors.Is(err, ErrNotFound):
		writeFinanceProductionError(w, r, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND", "referência financeira não encontrada neste tenant")
	case errors.Is(err, ErrIdempotencyConflict):
		writeFinanceProductionError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "chave de idempotência reutilizada com conteúdo diferente")
	case errors.Is(err, ErrNoPrincipalBalance):
		writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_CONFLICT", "parcela sem saldo de principal para baixar")
	case errors.Is(err, ErrOverpayment):
		writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_CONFLICT", "valor pago excede o saldo devido da parcela")
	case errors.Is(err, ErrCashSessionAlreadyOpen):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_SESSION_ALREADY_OPEN", "já existe caixa aberto para o usuário")
	case errors.Is(err, ErrCashSessionAlreadyClosed):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_SESSION_ALREADY_CLOSED", "sessão de caixa já fechada")
	case errors.Is(err, ErrCashSessionNotOpener):
		writeFinanceProductionError(w, r, http.StatusForbidden, "CASH_SESSION_NOT_OPENER", "apenas quem abriu a sessão de caixa pode operá-la")
	case errors.Is(err, ErrCashPointInactive):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_POINT_INACTIVE", "ponto de caixa inativo")
	case errors.Is(err, ErrCashPointCompanyRequired):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_POINT_COMPANY_REQUIRED", "ponto de caixa sem empresa não abre sessão")
	case errors.Is(err, ErrCashPointCodeConflict):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_POINT_CODE_CONFLICT", "código de ponto de caixa já existe na empresa")
	case errors.Is(err, ErrCashBatchInvalidState), errors.Is(err, ErrCashBatchNoItems),
		errors.Is(err, ErrCashBatchNotCounted), errors.Is(err, ErrCashBatchJustificationRequired):
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_BATCH_INVALID_STATE", "estado do lote de caixa não permite a operação")
	case errors.Is(err, ErrCashBatchSessionIneligible):
		var rejected cashBatchSessionRejected
		if errors.As(err, &rejected) {
			writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
				"code": "CASH_BATCH_SESSION_INELIGIBLE", "message": "sessão inelegível para o lote de caixa",
				"details": map[string]any{"session_id": rejected.sessionID.String()}, "traceId": observability.TraceIDFromContext(r.Context()),
			})
			return
		}
		writeFinanceProductionError(w, r, http.StatusConflict, "CASH_BATCH_SESSION_INELIGIBLE", "sessão inelegível para o lote de caixa")
	case errors.Is(err, ErrApprovalNotGranted):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_NOT_GRANTED", "aprovação não concedida para esta operação")
	case errors.Is(err, ErrApprovalAlreadyUsed):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_ALREADY_USED", "aprovação já utilizada em outra operação")
	case errors.Is(err, ErrApprovalAlreadyDecided):
		writeFinanceProductionError(w, r, http.StatusConflict, "APPROVAL_ALREADY_DECIDED", "aprovação já decidida")
	case errors.Is(err, ErrSelfApprovalNotAllowed):
		writeFinanceProductionError(w, r, http.StatusForbidden, "SELF_APPROVAL_NOT_ALLOWED", "quem solicitou a aprovação não pode decidi-la")
	case errors.Is(err, ErrCashCloseAuthorIndeterminate):
		writeFinanceProductionError(w, r, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE", "autoria do fechamento de caixa não determinável para decisão")
	case errors.Is(err, ErrApprovalRequesterMismatch):
		writeFinanceProductionError(w, r, http.StatusForbidden, "APPROVAL_REQUESTER_MISMATCH", "somente quem solicitou a aprovação pode retomar a baixa com ela")
	case errors.Is(err, ErrInvalidAmount), errors.Is(err, ErrInvalidIdempotencyKey), errors.Is(err, ErrTenantMismatch), errors.Is(err, ErrInvalidHTTPFinanceRequest), errors.Is(err, ErrInvalidReasonCode), errors.Is(err, ErrInvalidDuplicateQuery):
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "dados financeiros inválidos")
	case errors.Is(err, ErrPartyValidationUnavailable):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
	case errors.Is(err, ErrVersionConflict):
		writeFinanceProductionError(w, r, http.StatusConflict, "VERSION_CONFLICT", "versão do título divergente: recarregue e tente novamente")
	case errors.Is(err, ErrPaymentThresholdOverlap):
		writeFinanceProductionError(w, r, http.StatusConflict, "PAYMENT_THRESHOLD_OVERLAP", "já existe teto vigente nesse período para esta empresa")
	default:
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23503":
				writeFinanceProductionError(w, r, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND", "referência financeira não encontrada neste tenant")
				return
			case "23505":
				writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_CONFLICT", "registro financeiro já existe")
				return
			case "23514", "22003":
				writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "dados financeiros inválidos")
				return
			case "P0001":
				writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_CONFLICT", "operação financeira rejeitada")
				return
			}
		}
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
	}
}

func writeFinanceProductionError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeFinanceProductionJSON(w, status, map[string]any{
		"code":    code,
		"message": message,
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

func writeFinanceProductionJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
