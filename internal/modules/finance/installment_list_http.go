package finance

import "net/http"

// listInstallmentPage atende GET /v1/finance/installments (#271, FIN-UI-12):
// lista transversal de parcelas com filtros por vencimento/status da parcela,
// direção do título e empresa autorizada, paginada por cursor (due_date, id).
func (h productionHandler) listInstallmentPage(w http.ResponseWriter, r *http.Request) {
	filter, err := parseInstallmentListFilter(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	items, next, err := h.service.ListInstallmentPage(r.Context(), filter)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, installmentListItemResponse(item))
	}
	payload := map[string]any{"items": response}
	if next != nil {
		payload["next_cursor"] = next.encode()
	}
	writeFinanceProductionJSON(w, http.StatusOK, payload)
}

func installmentListItemResponse(item InstallmentListItem) map[string]any {
	response := installmentBalanceResponse(item.InstallmentBalance)
	response["direction"] = item.Direction
	response["company_id"] = optionalID(item.CompanyID)
	response["party_id"] = optionalID(item.PartyID)
	response["party_name"] = optionalFinanceStringValue(item.PartyName)
	response["category_id"] = item.CategoryID
	response["category_name"] = item.CategoryName
	response["title_status"] = item.TitleStatus
	response["title_due_date"] = item.TitleDueDate.Format(titleDateLayout)
	response["title_description"] = item.TitleDescription
	return response
}
