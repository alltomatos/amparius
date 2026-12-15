package finance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// listTitleSettlements atende GET /v1/finance/titles/{id}/settlements
// (ADR 0058 §2.4/§8): devolve o histórico de baixas e a composição do
// settlement de todas as parcelas do título, paginado por limit/offset e em
// ordem estável de paid_at,id. Título de outro tenant ou inexistente responde
// 404 FINANCE_REFERENCE_NOT_FOUND sem revelar existência (a validação usa
// GetTitleBalance, que é RLS-scoped); um título sem baixas devolve lista vazia.
func (h productionHandler) listTitleSettlements(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de título inválido")
		return
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		value, parseErr := strconv.Atoi(raw)
		if parseErr != nil || value <= 0 {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "limit inválido")
			return
		}
		limit = value
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		value, parseErr := strconv.Atoi(raw)
		if parseErr != nil || value < 0 {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "offset inválido")
			return
		}
		offset = value
	}

	// Existência no tenant, sem vazar entre tenants: GetTitleBalance usa a RLS
	// e devolve ErrNotFound (404 FINANCE_REFERENCE_NOT_FOUND) para outro tenant.
	if _, err := h.service.GetTitleBalance(r.Context(), id); err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items, err := h.service.ListTitleSettlements(r.Context(), id, limit, offset)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, settlementResponse(item))
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": response})
}

// previewInstallmentSettlement atende
// GET /v1/finance/titles/{id}/installments/{installmentId}/settlement-preview
// Preview is read-only.
func (h productionHandler) previewInstallmentSettlement(w http.ResponseWriter, r *http.Request) {
	titleID, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || titleID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de titulo invalido")
		return
	}
	installmentID, err := uuid.Parse(strings.TrimSpace(r.PathValue("installmentId")))
	if err != nil || installmentID == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "installmentId inválido")
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "query invalida")
		return
	}
	var paymentAmount *int64
	if query.Has("payment_amount_cents") {
		amount, err := financeAmount(json.RawMessage(query.Get("payment_amount_cents")), true)
		if err != nil {
			writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "payment_amount_cents invalido")
			return
		}
		paymentAmount = &amount
	}
	var paidAtParam *string
	if raw := strings.TrimSpace(query.Get("paid_at")); raw != "" {
		paidAtParam = &raw
	}
	paidAt, timeErr := financeTime("paid_at", paidAtParam, false)
	if timeErr != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "paid_at inválido")
		return
	}
	if paidAt.IsZero() {
		paidAt = time.Now()
	}

	computed, principalBefore, err := h.service.PreviewInstallmentSettlement(r.Context(), titleID, installmentID, paymentAmount, paidAt)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}

	amountCents := computed.TotalDue
	if paymentAmount != nil {
		amountCents = *paymentAmount
	}
	preview := Settlement{
		InstallmentID:            installmentID,
		RuleVersion:              0,
		PaymentAmountCents:       amountCents,
		PrincipalBeforeCents:     principalBefore,
		PrincipalAfterCents:      computed.PrincipalAfter,
		PenaltyTotalCents:        computed.PenaltyTotal,
		InterestTotalCents:       computed.InterestTotal,
		DiscountTotalCents:       computed.DiscountTotal,
		PenaltyPaidCents:         computed.PenaltyPaid,
		InterestPaidCents:        computed.InterestPaid,
		PrincipalPaidCents:       computed.PrincipalPaid,
		PrincipalWrittenOffCents: computed.PrincipalWrittenOff,
		ChargesPaidCents:         computed.ChargesPaid,
		TotalDueCents:            computed.TotalDue,
		DaysLate:                 computed.DaysLate,
		GraceDays:                computed.GraceDays,
		InterestFrom:             computed.InterestFrom,
		PaidAt:                   paidAt,
		ComputedAt:               time.Now(),
	}
	if computed.RuleID != nil {
		preview.RuleID = *computed.RuleID
	}
	if computed.RuleVersion != nil {
		preview.RuleVersion = *computed.RuleVersion
	}
	response := settlementResponse(preview)
	delete(response, "id")
	delete(response, "payment_id")
	delete(response, "method")
	delete(response, "reference")
	delete(response, "bank_account_id")
	delete(response, "cash_session_id")
	writeFinanceProductionJSON(w, http.StatusOK, response)
}

// settlementResponse expõe a composição append-only do settlement (ADR 0058
// §1.2) em centavos e datas UTC. rule_id/rule_version/interest_from são nulos
// quando a baixa não usou regra de encargo. method/reference/bank_account_id/
// cash_session_id vêm do payment (ADR 0058 §8, fatia de contrato do
// histórico) e são nulos quando o payment não os tiver preenchido.
func settlementResponse(item Settlement) map[string]any {
	response := map[string]any{
		"id":                          item.ID,
		"payment_id":                  item.PaymentID,
		"installment_id":              item.InstallmentID,
		"rule_id":                     optionalID(item.RuleID),
		"payment_amount_cents":        item.PaymentAmountCents,
		"principal_before_cents":      item.PrincipalBeforeCents,
		"principal_after_cents":       item.PrincipalAfterCents,
		"penalty_total_cents":         item.PenaltyTotalCents,
		"interest_total_cents":        item.InterestTotalCents,
		"discount_total_cents":        item.DiscountTotalCents,
		"penalty_paid_cents":          item.PenaltyPaidCents,
		"interest_paid_cents":         item.InterestPaidCents,
		"principal_paid_cents":        item.PrincipalPaidCents,
		"principal_written_off_cents": item.PrincipalWrittenOffCents,
		"charges_paid_cents":          item.ChargesPaidCents,
		"total_due_cents":             item.TotalDueCents,
		"days_late":                   item.DaysLate,
		"grace_days":                  item.GraceDays,
		"paid_at":                     item.PaidAt.UTC().Format(time.RFC3339Nano),
		"computed_at":                 item.ComputedAt.UTC().Format(time.RFC3339Nano),
	}
	if item.RuleVersion > 0 {
		response["rule_version"] = item.RuleVersion
	} else {
		response["rule_version"] = nil
	}
	if item.InterestFrom != nil {
		response["interest_from"] = item.InterestFrom.UTC().Format("2006-01-02")
	} else {
		response["interest_from"] = nil
	}
	if item.Method != "" {
		response["method"] = item.Method
	} else {
		response["method"] = nil
	}
	if item.Reference != "" {
		response["reference"] = item.Reference
	} else {
		response["reference"] = nil
	}
	response["bank_account_id"] = optionalID(item.BankAccountID)
	response["cash_session_id"] = optionalID(item.CashSessionID)
	if item.Reversal != nil {
		rev := item.Reversal
		response["reversal"] = map[string]any{
			"reversal_id":                   rev.ID,
			"reversed_at":                   rev.ReversedAt.UTC().Format(time.RFC3339Nano),
			"reason_code":                   rev.ReasonCode,
			"payment_amount_reversed_cents": rev.PaymentAmountReversedCents,
			"principal_restored_cents":      rev.PrincipalRestoredCents,
		}
	} else {
		response["reversal"] = nil
	}
	return response
}
