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

// ReversalOperationalService é o contrato autenticado do estorno auditado de
// baixa (ADR 0066, issue #284).
type ReversalOperationalService interface {
	ReversePayment(ctx context.Context, idempotencyKey string, paymentID, reversedBy uuid.UUID, reasonCode, note string) (PaymentReversal, error)
}

type reversalHandler struct {
	service ReversalOperationalService
}

// ReversalAuthenticatedRoutes monta a rota do estorno auditado: permissão
// própria finance:reverse_payment (ADR 0066 P3), nunca implícita em
// finance:write.
func ReversalAuthenticatedRoutes(service ReversalOperationalService, _ ...auth.FinanceScopeResolver) []httpserver.AuthenticatedRoute {
	h := reversalHandler{service: service}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "POST /v1/finance/payments/{payment_id}/reversal", Permission: auth.PermissionFinanceReversePayment, Handler: h.available(h.reversePayment)},
	}
}

func (h reversalHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.service == nil {
			writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
			return
		}
		next(w, r)
	})
}

type reversalRequestPayload struct {
	ReasonCode *string `json:"reason_code"`
	Note       *string `json:"note"`
}

func (h reversalHandler) reversePayment(w http.ResponseWriter, r *http.Request) {
	paymentID, err := uuid.Parse(strings.TrimSpace(r.PathValue("payment_id")))
	if err != nil || paymentID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "payment_id inválido")
		return
	}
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
	payload, err := decodeFinanceBody[reversalRequestPayload](w, r)
	if err != nil || payload.ReasonCode == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "reason_code é obrigatório")
		return
	}
	note := ""
	if payload.Note != nil {
		note = *payload.Note
	}
	reversal, err := h.service.ReversePayment(r.Context(), key, paymentID, principal.UserID, strings.TrimSpace(*payload.ReasonCode), note)
	if err != nil {
		writeReversalServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, reversalResponse(reversal))
}

// reversalResponse nunca inclui note (ADR 0066 §1.2): dado livre, pode conter
// PII, não entra em resposta auditável nem em nenhum lugar além da própria
// tabela de estorno.
func reversalResponse(item PaymentReversal) map[string]any {
	var settlementID any
	if item.SettlementID != uuid.Nil {
		settlementID = item.SettlementID
	}
	return map[string]any{
		"reversal_id":                   item.ID,
		"payment_id":                    item.PaymentID,
		"settlement_id":                 settlementID,
		"installment_id":                item.InstallmentID,
		"reason_code":                   item.ReasonCode,
		"payment_amount_reversed_cents": item.PaymentAmountReversedCents,
		"penalty_reversed_cents":        item.PenaltyReversedCents,
		"interest_reversed_cents":       item.InterestReversedCents,
		"principal_reversed_cents":      item.PrincipalReversedCents,
		"written_off_reversed_cents":    item.WrittenOffReversedCents,
		"principal_restored_cents":      item.PrincipalRestoredCents,
		"principal_before_cents":        item.PrincipalBeforeCents,
		"principal_after_cents":         item.PrincipalAfterCents,
		"reversed_by":                   item.ReversedBy,
		"reversed_at":                   item.ReversedAt.UTC().Format(time.RFC3339Nano),
	}
}

func writeReversalServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeFinanceProductionError(w, r, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND", "pagamento não encontrado")
	case errors.Is(err, ErrFinanceScopeDenied):
		writeFinanceProductionError(w, r, http.StatusForbidden, "FINANCE_SCOPE_DENIED", "empresa fora do escopo financeiro do usuário")
	case errors.Is(err, ErrFinanceScopeUnavailable):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE", "escopo financeiro indisponível")
	case errors.Is(err, ErrInvalidReasonCode):
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "reason_code inválido ou note excede 500 caracteres")
	case errors.Is(err, ErrIdempotencyConflict):
		writeFinanceProductionError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key já usada com corpo diferente")
	case errors.Is(err, ErrReversalAlreadyExists):
		writeFinanceProductionError(w, r, http.StatusConflict, "REVERSAL_ALREADY_EXISTS", "pagamento já estornado")
	case errors.Is(err, ErrReversalNotLatest):
		writeFinanceProductionError(w, r, http.StatusConflict, "REVERSAL_NOT_LATEST", "somente a última baixa não estornada da parcela pode ser estornada")
	case errors.Is(err, ErrReversalCashSessionInBatch):
		writeFinanceProductionError(w, r, http.StatusConflict, "REVERSAL_CASH_SESSION_IN_BATCH", "sessão de caixa em lote de conferência ativo")
	case errors.Is(err, ErrOutboxRequired):
		writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "financeiro indisponível")
	default:
		writeFinanceProductionServiceError(w, r, err)
	}
}
