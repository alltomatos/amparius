package finance

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

type cashBatchCreatePayload struct {
	SessionIDs           []string `json:"session_ids"`
	DestinationSessionID *string  `json:"destination_session_id"`
}

type cashBatchVersionPayload struct {
	ExpectedVersion *int `json:"expected_version"`
}

type cashBatchSessionPayload struct {
	SessionID       *string `json:"session_id"`
	ExpectedVersion *int    `json:"expected_version"`
}

type cashBatchCountPayload struct {
	ExpectedVersion *int `json:"expected_version"`
	Methods         []struct {
		Method        string          `json:"method"`
		AmountCents   json.RawMessage `json:"counted_amount_cents"`
		Justification *string         `json:"justification"`
	} `json:"methods"`
	Items []struct {
		SessionID     *string `json:"session_id"`
		Justification *string `json:"justification"`
	} `json:"items"`
}

type cashBatchImportPayload struct {
	DestinationSessionID *string `json:"destination_session_id"`
}

func cashBatchWriteScope(w http.ResponseWriter, r *http.Request) (string, uuid.UUID, bool) {
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "usuário autenticado obrigatório")
		return "", uuid.Nil, false
	}
	key, err := idempotencyKey(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return "", uuid.Nil, false
	}
	return key, principal.UserID, true
}

// cashBatchActor identifica o usuário das escritas do lote que usam
// expected_version ou o próprio id/status como idempotência (fechar, cancelar,
// importar), sem exigir uma chave de cliente que o handler não utilizaria.
func cashBatchActor(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "usuário autenticado obrigatório")
		return uuid.Nil, false
	}
	return principal.UserID, true
}

func (h productionHandler) createCashBatch(w http.ResponseWriter, r *http.Request) {
	key, _, ok := cashBatchWriteScope(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchCreatePayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "lote de caixa inválido")
		return
	}
	sessionIDs := make([]uuid.UUID, 0, len(payload.SessionIDs))
	for _, raw := range payload.SessionIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || id == uuid.Nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "session_ids deve conter UUIDs válidos")
			return
		}
		sessionIDs = append(sessionIDs, id)
	}
	destinationID, err := optionalFinanceUUID("destination_session_id", payload.DestinationSessionID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	batch, err := h.service.CreateCashBatch(r.Context(), key, CashBatchRequest{
		SessionIDs: sessionIDs, DestinationSessionID: destinationID,
	})
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, cashBatchResponse(batch))
}

func (h productionHandler) listCashBatches(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", "draft", "pending_approval", "closed", "imported", "cancelled":
	default:
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status inválido")
		return
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "limit inválido")
			return
		}
	}
	batches, err := h.service.ListCashBatches(r.Context(), status, limit)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(batches))
	for _, batch := range batches {
		items = append(items, cashBatchResponse(batch))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h productionHandler) getCashBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	batch, err := h.service.GetCashBatch(r.Context(), id)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) addCashBatchSession(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchSessionPayload](w, r)
	if err != nil || payload.SessionID == nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "session_id e expected_version são obrigatórios")
		return
	}
	sessionID, err := optionalFinanceUUID("session_id", payload.SessionID)
	if err != nil || sessionID == uuid.Nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	batch, err := h.service.AddCashBatchSession(r.Context(), id, *payload.ExpectedVersion, sessionID, uuid.Nil)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) releaseCashBatchSession(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(r.PathValue("sessionId")))
	if err != nil || sessionID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "sessionId inválido")
		return
	}
	payload, err := decodeFinanceBody[cashBatchVersionPayload](w, r)
	if err != nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "expected_version é obrigatório")
		return
	}
	batch, err := h.service.ReleaseCashBatchSession(r.Context(), id, *payload.ExpectedVersion, sessionID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) countCashBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchCountPayload](w, r)
	if err != nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "contagem inválida")
		return
	}
	counts := make([]CashBatchCountInput, 0, len(payload.Methods))
	for _, method := range payload.Methods {
		cents, err := financeAmount(method.AmountCents, false)
		if err != nil || strings.TrimSpace(method.Method) == "" {
			writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
			return
		}
		counts = append(counts, CashBatchCountInput{
			Method: strings.TrimSpace(method.Method), CountedCents: cents,
			Justification: optionalFinanceString(method.Justification),
		})
	}
	items := make([]CashBatchItemJustification, 0, len(payload.Items))
	for _, item := range payload.Items {
		sessionID, err := optionalFinanceUUID("session_id", item.SessionID)
		if err != nil || sessionID == uuid.Nil {
			writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
			return
		}
		items = append(items, CashBatchItemJustification{
			SessionID: sessionID, Justification: optionalFinanceString(item.Justification),
		})
	}
	batch, err := h.service.CountCashBatch(r.Context(), id, *payload.ExpectedVersion, counts, items)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) closeCashBatch(w http.ResponseWriter, r *http.Request) {
	userID, ok := cashBatchActor(w, r)
	if !ok {
		return
	}
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchVersionPayload](w, r)
	if err != nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "expected_version é obrigatório")
		return
	}
	batch, approval, err := h.service.CloseCashBatch(r.Context(), id, *payload.ExpectedVersion, userID)
	if errors.Is(err, ErrCashToleranceExceeded) {
		writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
			"code":                    "CASH_TOLERANCE_EXCEEDED",
			"message":                 "diferença do lote acima da tolerância exige aprovação",
			"approval_id":             approval.ID,
			"tolerance_applied_cents": approval.ToleranceAppliedCents,
			"tolerance_applied_level": approval.ToleranceAppliedLevel,
			"details":                 cashBatchResponse(batch),
			"traceId":                 observability.TraceIDFromContext(r.Context()),
		})
		return
	}
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) cancelCashBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchVersionPayload](w, r)
	if err != nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "expected_version é obrigatório")
		return
	}
	batch, err := h.service.CancelCashBatch(r.Context(), id, *payload.ExpectedVersion)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

func (h productionHandler) importCashBatch(w http.ResponseWriter, r *http.Request) {
	userID, ok := cashBatchActor(w, r)
	if !ok {
		return
	}
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashBatchImportPayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "importação inválida")
		return
	}
	destinationID, err := optionalFinanceUUID("destination_session_id", payload.DestinationSessionID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	batch, err := h.service.ImportCashBatch(r.Context(), id, destinationID, userID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashBatchResponse(batch))
}

// cashBatchResponse aplica a contagem cega por método (AC-23, ADR 0058 §8):
// o esperado, o contado e a diferença de uma forma só aparecem depois de
// existir contagem daquela forma. Os totais do cabeçalho e dos itens só
// aparecem quando todas as formas ativas estiverem contadas, porque o total
// também revelaria o esperado das formas pendentes.
func cashBatchResponse(batch CashBatch) map[string]any {
	allCounted := len(batch.Methods) > 0
	for _, method := range batch.Methods {
		if method.CountedCents == nil {
			allCounted = false
			break
		}
	}
	response := map[string]any{
		"id":                             batch.ID,
		"company_id":                     batch.CompanyID,
		"destination_session_id":         optionalID(batch.DestinationSessionID),
		"status":                         batch.Status,
		"version":                        batch.Version,
		"requires_approval":              batch.RequiresApproval,
		"approval_id":                    optionalID(batch.ApprovalID),
		"tolerance_applied_cents":        batch.ToleranceAppliedCents,
		"tolerance_applied_level":        batch.ToleranceAppliedLevel,
		"note":                           optionalString(batch.CloseNote),
		"closed_by":                      optionalID(batch.ClosedBy),
		"closed_at":                      cashBatchTime(batch.ClosedAt),
		"imported_at":                    cashBatchTime(batch.ImportedAt),
		"counting":                       !allCounted,
		"cross_company_historical_count": batch.CrossCompanyHistoricalCount,
	}
	if allCounted {
		response["expected_amount_cents"] = batch.ExpectedCents
		response["counted_amount_cents"] = batch.CountedCents
		response["difference_amount_cents"] = batch.DifferenceCents
	}

	items := make([]map[string]any, 0, len(batch.Items))
	for _, item := range batch.Items {
		entry := map[string]any{
			"session_id":    item.SessionID,
			"justification": optionalString(item.Justification),
			"released_at":   cashBatchTime(item.ReleasedAt),
		}
		if allCounted {
			entry["expected_amount_cents"] = item.ExpectedCents
			entry["counted_amount_cents"] = item.CountedCents
			entry["difference_amount_cents"] = item.DifferenceCents
		}
		items = append(items, entry)
	}
	response["items"] = items

	methods := make([]map[string]any, 0, len(batch.Methods))
	for _, method := range batch.Methods {
		entry := map[string]any{
			"method":        method.Method,
			"justification": optionalString(method.Justification),
			"status":        "counting",
		}
		if method.CountedCents != nil {
			entry["status"] = "counted"
			entry["expected_amount_cents"] = method.ExpectedCents
			entry["counted_amount_cents"] = method.CountedCents
			entry["difference_amount_cents"] = method.DifferenceCents
		}
		methods = append(methods, entry)
	}
	response["methods"] = methods
	return response
}

func cashBatchTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().Format(time.RFC3339Nano)
}
