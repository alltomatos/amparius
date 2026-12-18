package finance

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

func (h productionHandler) openCashSession(w http.ResponseWriter, r *http.Request) {
	key, userID, ok := cashSessionWriteScope(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[struct {
		Amount  json.RawMessage `json:"opening_amount_cents"`
		PointID *string         `json:"point_id"`
	}](w, r)
	amount, amountErr := financeAmount(payload.Amount, false)
	pointID, pointErr := optionalFinanceUUID("point_id", payload.PointID)
	if err != nil || amountErr != nil || pointErr != nil || pointID == uuid.Nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, err := h.service.OpenCashSession(r.Context(), key, CashSession{
		UserID: userID, OpeningAmountCents: amount, PointID: pointID,
	})
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, cashSessionProductionResponse(item))
}

func (h productionHandler) closeCashSession(w http.ResponseWriter, r *http.Request) {
	key, userID, ok := cashSessionWriteScope(w, r)
	if !ok {
		return
	}
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[struct {
		Amount   json.RawMessage `json:"counted_amount_cents"`
		Expected json.RawMessage `json:"expected_amount_cents"`
		Note     *string         `json:"note"`
		Counts   []struct {
			Method      string          `json:"method"`
			AmountCents json.RawMessage `json:"counted_amount_cents"`
		} `json:"counts"`
		ApprovalID *string `json:"approval_id"`
	}](w, r)
	amount, amountErr := financeAmount(payload.Amount, false)
	expectedCents, expectedErr := optionalFinanceAmount(payload.Expected)
	approvalID, approvalErr := optionalFinanceUUID("approval_id", payload.ApprovalID)
	if err != nil || amountErr != nil || expectedErr != nil || approvalErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	counts := make(map[string]int64, len(payload.Counts))
	for _, count := range payload.Counts {
		cents, countErr := financeAmount(count.AmountCents, false)
		if countErr != nil || strings.TrimSpace(count.Method) == "" {
			writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
			return
		}
		counts[strings.TrimSpace(count.Method)] = cents
	}
	item, approval, err := h.service.CloseCashSession(r.Context(), id, key, CashClosure{
		CountedCents: amount, UserID: userID, Note: optionalFinanceString(payload.Note),
		Counts: counts, ApprovalID: approvalID, ExpectedCents: expectedCents,
	})
	if errors.Is(err, ErrCashToleranceExceeded) {
		writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
			"code":                    "CASH_TOLERANCE_EXCEEDED",
			"message":                 "diferença de caixa acima da tolerância exige aprovação",
			"approval_id":             approval.ID,
			"tolerance_applied_cents": approval.ToleranceAppliedCents,
			"tolerance_applied_level": approval.ToleranceAppliedLevel,
			"details":                 cashSessionProductionResponse(item),
			"traceId":                 observability.TraceIDFromContext(r.Context()),
		})
		return
	}
	var expectedChanged *CashExpectedChangedError
	if errors.As(err, &expectedChanged) {
		writeFinanceProductionJSON(w, http.StatusConflict, map[string]any{
			"code":    "CASH_EXPECTED_CHANGED",
			"message": "o esperado do caixa mudou desde a conferência: recarregue e confirme a contagem",
			"details": map[string]any{
				"status":                  expectedChanged.Status,
				"expected_amount_cents":   expectedChanged.ExpectedCents,
				"counted_amount_cents":    expectedChanged.CountedCents,
				"difference_amount_cents": expectedChanged.DifferenceCents,
			},
			"traceId": observability.TraceIDFromContext(r.Context()),
		})
		return
	}
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashSessionProductionResponse(item))
}

func (h productionHandler) listCashSessions(w http.ResponseWriter, r *http.Request) {
	filter, err := parseCashSessionFilter(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items, next, err := h.service.ListCashSessionPage(r.Context(), filter)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, cashSessionProductionResponse(item))
	}
	page := map[string]any{"items": response}
	if next != nil {
		page["next_cursor"] = base64.RawURLEncoding.EncodeToString([]byte(next.OpenedAt.UTC().Format(time.RFC3339Nano) + "/" + next.ID.String()))
	}
	writeFinanceProductionJSON(w, http.StatusOK, page)
}

func parseCashSessionFilter(rawQuery string) (CashSessionFilter, error) {
	var filter CashSessionFilter
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return filter, ErrInvalidHTTPFinanceRequest
	}
	for key, values := range query {
		if len(values) != 1 {
			return filter, ErrInvalidHTTPFinanceRequest
		}
		raw := values[0]
		switch key {
		case "limit":
			if raw = strings.TrimSpace(raw); raw != "" {
				filter.Limit, err = strconv.Atoi(raw)
				if err != nil || filter.Limit <= 0 {
					return filter, ErrInvalidHTTPFinanceRequest
				}
			}
		case "status":
			if raw != "open" && raw != "closed" {
				return filter, ErrInvalidHTTPFinanceRequest
			}
			filter.Status = raw
		case "cursor":
			if len(raw) > base64.RawURLEncoding.EncodedLen(len(time.RFC3339Nano)+1+36) {
				return filter, ErrInvalidHTTPFinanceRequest
			}
			data, err := base64.RawURLEncoding.Strict().DecodeString(raw)
			stamp, rawID, ok := strings.Cut(string(data), "/")
			openedAt, timeErr := time.Parse(time.RFC3339Nano, stamp)
			id, idErr := uuid.Parse(rawID)
			if err != nil || !ok || timeErr != nil || idErr != nil || id == uuid.Nil {
				return filter, ErrInvalidHTTPFinanceRequest
			}
			filter.After = &CashSessionPosition{OpenedAt: openedAt.UTC(), ID: id}
		default:
			return filter, ErrInvalidHTTPFinanceRequest
		}
	}
	return filter, nil
}

func (h productionHandler) getCashReconciliation(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	totals, err := h.service.GetCashReconciliation(r.Context(), id)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := cashSessionProductionResponse(totals.Session)
	response["expected_amount_cents"] = totals.ExpectedCents
	response["movement_in_cents"] = totals.MovementInCents
	response["movement_out_cents"] = totals.MovementOutCents
	response["payments_by_method_cents"] = totals.PaymentByMethod
	response["cross_company_historical_count"] = totals.CrossCompanyHistoricalCount
	writeFinanceProductionJSON(w, http.StatusOK, response)
}

func (h productionHandler) recordCashMovement(w http.ResponseWriter, r *http.Request) {
	key, userID, ok := cashSessionWriteScope(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[struct {
		SessionID   *string         `json:"session_id"`
		Kind        *string         `json:"kind"`
		AmountCents json.RawMessage `json:"amount_cents"`
		Reason      *string         `json:"reason"`
	}](w, r)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, err := cashMovementFromPayload(cashMovementPayload{
		SessionID: payload.SessionID, Kind: payload.Kind, AmountCents: payload.AmountCents, Reason: payload.Reason,
	})
	if err != nil || (item.Kind != "in" && item.Kind != "out") {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item.ActorUserID = userID
	created, err := h.service.RecordCashMovement(r.Context(), key, item)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, cashMovementResponse(created))
}

func (h productionHandler) listCashMovements(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
			return
		}
	}
	if _, err := h.service.GetCashSessionByID(r.Context(), id); err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items, err := h.service.ListCashMovements(r.Context(), id, limit)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, cashMovementResponse(item))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

func cashSessionWriteScope(w http.ResponseWriter, r *http.Request) (string, uuid.UUID, bool) {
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

func cashSessionPathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return uuid.Nil, false
	}
	return id, true
}

func cashSessionProductionResponse(item CashSession) map[string]any {
	response := cashSessionResponse(item)
	response["expected_amount_cents"] = item.ExpectedAmountCents
	response["counted_amount_cents"] = item.CountedAmountCents
	response["difference_amount_cents"] = item.DifferenceAmountCents
	response["closed_by"] = optionalID(item.ClosedBy)
	response["note"] = optionalString(item.CloseNote)
	response["point_id"] = optionalID(item.PointID)
	response["requires_approval"] = item.RequiresApproval
	response["approval_id"] = optionalID(item.ApprovalID)
	response["tolerance_applied_cents"] = item.ToleranceAppliedCents
	response["tolerance_applied_level"] = item.ToleranceAppliedLevel
	return response
}
