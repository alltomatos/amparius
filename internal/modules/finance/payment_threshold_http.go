package finance

import (
	"net/http"
	"strings"
	"time"

	"context"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

type paymentThresholdPayload struct {
	CompanyID   *string `json:"company_id"`
	AmountCents *int64  `json:"amount_cents"`
	ValidFrom   *string `json:"valid_from"`
	ValidTo     *string `json:"valid_to"`
}

func (h productionHandler) createPaymentThreshold(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeFinanceBody[paymentThresholdPayload](w, r)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "teto de aprovação inválido")
		return
	}
	companyID, err := optionalFinanceUUID("company_id", payload.CompanyID)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	if payload.AmountCents == nil || *payload.AmountCents <= 0 {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "amount_cents deve ser maior que zero")
		return
	}
	validFrom, err := financeDate("valid_from", payload.ValidFrom, true)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	var validTo *time.Time
	if raw := optionalFinanceString(payload.ValidTo); raw != "" {
		parsed, err := financeDate("valid_to", payload.ValidTo, false)
		if err != nil {
			writeFinanceProductionServiceError(w, r, err)
			return
		}
		validTo = &parsed
	}
	ctx, scope, ok := h.paymentThresholdScope(w, r)
	if !ok {
		return
	}
	if !scope.allCompanies && scope.companyID != companyID {
		writeFinanceProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "empresa fora do escopo da permissão")
		return
	}
	item, err := h.service.CreatePaymentThreshold(ctx, companyID, *payload.AmountCents, validFrom, validTo)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, paymentThresholdResponse(item))
}

type paymentThresholdEndPayload struct {
	ValidTo         *string `json:"valid_to"`
	ExpectedVersion *int    `json:"expected_version"`
}

func (h productionHandler) endPaymentThreshold(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de teto inválido")
		return
	}
	payload, err := decodeFinanceBody[paymentThresholdEndPayload](w, r)
	if err != nil || payload.ExpectedVersion == nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "valid_to e expected_version são obrigatórios")
		return
	}
	validTo, err := financeDate("valid_to", payload.ValidTo, true)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	ctx, _, ok := h.paymentThresholdScope(w, r)
	if !ok {
		return
	}
	item, err := h.service.EndPaymentThreshold(ctx, id, validTo, *payload.ExpectedVersion)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, paymentThresholdResponse(item))
}

func (h productionHandler) listPaymentThresholds(w http.ResponseWriter, r *http.Request) {
	principal, err := auth.PrincipalFromContext(r.Context())
	if err != nil || principal.CompanyID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "empresa ausente no contexto")
		return
	}
	// Data de competência: hoje no fuso do módulo (America/Sao_Paulo) como
	// data civil, para comparar com valid_from/valid_to sem deslocar por UTC.
	items, err := h.service.ListPaymentThresholds(r.Context(), principal.CompanyID, civilDate(time.Now()))
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, paymentThresholdResponse(item))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

func paymentThresholdResponse(item PaymentThreshold) map[string]any {
	response := map[string]any{
		"id":           item.ID,
		"company_id":   optionalID(item.CompanyID),
		"amount_cents": item.AmountCents,
		"valid_from":   item.ValidFrom.Format("2006-01-02"),
		"version":      item.Version,
	}
	if item.ValidTo != nil {
		response["valid_to"] = item.ValidTo.Format("2006-01-02")
	} else {
		response["valid_to"] = nil
	}
	return response
}

type thresholdScopeKey struct{}

type thresholdScope struct {
	companyID    uuid.UUID
	allCompanies bool
}

func (h productionHandler) paymentThresholdScope(w http.ResponseWriter, r *http.Request) (context.Context, thresholdScope, bool) {
	ctx := r.Context()
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil || principal.CompanyID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "empresa ausente no contexto")
		return ctx, thresholdScope{}, false
	}
	scope := thresholdScope{companyID: principal.CompanyID}
	if h.thresholdGrants != nil {
		grants, err := h.thresholdGrants.ListEffectivePermissions(ctx, principal.TenantID, principal.UserID, principal.CompanyID)
		if err != nil {
			writeFinanceProductionError(w, r, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", "permissões financeiras indisponíveis")
			return ctx, thresholdScope{}, false
		}
		for _, grant := range grants {
			if grant.ModuleCode == "finance" && grant.Action == "configure_approval_threshold" &&
				grant.RecordScope == auth.RecordScopeAll && grant.CompanyID == nil {
				scope.allCompanies = true
				break
			}
		}
	}
	return context.WithValue(ctx, thresholdScopeKey{}, scope), scope, true
}
