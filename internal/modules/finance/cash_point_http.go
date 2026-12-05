package finance

import (
	"net/http"
	"strings"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

type cashPointPayload struct {
	Code   *string `json:"code"`
	Name   *string `json:"name"`
	Status *string `json:"status"`
}

type cashPointStatusPayload struct {
	Status          *string `json:"status"`
	ExpectedVersion *int    `json:"expected_version"`
}

func (h productionHandler) createCashPoint(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeFinanceBody[cashPointPayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "ponto de caixa inválido")
		return
	}
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.CompanyID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "empresa do principal ausente")
		return
	}
	code := strings.TrimSpace(optionalFinanceString(payload.Code))
	name := strings.TrimSpace(optionalFinanceString(payload.Name))
	status := strings.TrimSpace(optionalFinanceString(payload.Status))
	if status == "" {
		status = "active"
	}
	if code == "" || name == "" || (status != "active" && status != "inactive") {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "código, nome e status são obrigatórios")
		return
	}
	point, err := h.service.CreateCashPoint(r.Context(), CashPoint{
		CompanyID: principal.CompanyID, Code: code, Name: name, Status: status,
	})
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, cashPointResponse(point))
}

func (h productionHandler) listCashPoints(w http.ResponseWriter, r *http.Request) {
	points, err := h.service.ListCashPoints(r.Context())
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(points))
	for _, point := range points {
		response = append(response, cashPointResponse(point))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

func (h productionHandler) updateCashPointStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := cashSessionPathID(w, r)
	if !ok {
		return
	}
	payload, err := decodeFinanceBody[cashPointStatusPayload](w, r)
	if err != nil || payload.Status == nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status e expected_version são obrigatórios")
		return
	}
	status := strings.TrimSpace(*payload.Status)
	if status != "active" && status != "inactive" {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status inválido")
		return
	}
	point, err := h.service.UpdateCashPointStatus(r.Context(), id, status, *payload.ExpectedVersion)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, cashPointResponse(point))
}

func cashPointResponse(point CashPoint) map[string]any {
	return map[string]any{
		"id":         point.ID,
		"company_id": optionalID(point.CompanyID),
		"code":       point.Code,
		"name":       point.Name,
		"status":     point.Status,
		"version":    point.Version,
	}
}
