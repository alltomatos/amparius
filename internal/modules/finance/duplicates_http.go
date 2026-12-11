package finance

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// findDuplicateTitles atende o aviso consultivo da criação manual de contas a
// pagar (#264). A rota é somente leitura e nunca bloqueia POST /titles: a
// decisão de criar continua do usuário. A resposta é mínima e limitada ao
// escopo financeiro autorizado — contagem, ids opacos e indicação de corte.
func (h productionHandler) findDuplicateTitles(w http.ResponseWriter, r *http.Request) {
	filter, err := parseTitleDuplicateFilter(r.URL.Query())
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	result, err := h.service.FindDuplicateTitles(r.Context(), filter)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	ids := make([]string, 0, len(result.TitleIDs))
	for _, id := range result.TitleIDs {
		ids = append(ids, id.String())
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{
		"count":     result.Count,
		"title_ids": ids,
		"truncated": result.Truncated,
	})
}

// parseTitleDuplicateFilter exige contraparte, valor e vencimento e aceita
// direction opcional (payable por padrão, a direção da tela de contas a
// pagar). Consulta sem parâmetros é recusada com 400 em vez de varrer o
// tenant; parâmetro repetido ou desconhecido também é recusado.
func parseTitleDuplicateFilter(query url.Values) (TitleDuplicateFilter, error) {
	var filter TitleDuplicateFilter
	filter.Direction = "payable"
	var hasAmount, hasDueDate bool
	for key, values := range query {
		if len(values) != 1 {
			return filter, errors.New("cada parâmetro pode ser informado uma única vez")
		}
		raw := strings.TrimSpace(values[0])
		switch key {
		case "party_id":
			id, err := uuid.Parse(raw)
			if err != nil || id == uuid.Nil {
				return filter, errors.New("party_id deve ser UUID válido")
			}
			filter.PartyID = id
		case "amount_cents":
			if raw == "" || strings.ContainsAny(raw, ".eE") {
				return filter, errors.New("amount_cents deve ser inteiro não negativo em centavos")
			}
			amount, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || amount < 0 {
				return filter, errors.New("amount_cents deve ser inteiro não negativo em centavos")
			}
			filter.AmountCents, hasAmount = amount, true
		case "due_date":
			date, err := time.Parse(titleDateLayout, raw)
			if err != nil {
				return filter, errors.New("due_date deve estar no formato AAAA-MM-DD")
			}
			filter.DueDate, hasDueDate = date, true
		case "direction":
			switch raw {
			case "payable", "receivable":
				filter.Direction = raw
			default:
				return filter, errors.New("direction inválido")
			}
		default:
			return filter, errors.New("parâmetro de consulta não reconhecido")
		}
	}
	switch {
	case filter.PartyID == uuid.Nil:
		return filter, errors.New("party_id é obrigatório")
	case !hasAmount:
		return filter, errors.New("amount_cents é obrigatório")
	case !hasDueDate:
		return filter, errors.New("due_date é obrigatório")
	}
	return filter, nil
}
