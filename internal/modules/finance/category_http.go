package finance

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

func (h productionHandler) listCategories(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var company *uuid.UUID
	if raw := query.Get("company_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
			return
		}
		company = &id
	}
	limit, offset, err := categoryPage(r)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	items, err := h.service.ListCategories(r.Context(), company, query.Get("status"), limit+1, offset)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	var nextOffset *int
	if len(items) > limit {
		next := offset + limit
		nextOffset = &next
		items = items[:limit]
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": items, "next_offset": nextOffset})
}

func (h productionHandler) createCategory(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	input, err := decodeFinanceBody[categoryCreate](w, r)
	if err != nil || key == "" || utf8.RuneCountInString(key) > 200 {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, created, err := h.service.CreateCategory(r.Context(), input)
	if errors.Is(err, errCategoryConflict) {
		writeFinanceProductionError(w, r, http.StatusConflict, "FINANCE_CONFLICT", "categoria em conflito")
		return
	}
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeFinanceProductionJSON(w, status, item)
}

func (h productionHandler) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	input, bodyErr := decodeFinanceBody[categoryPatch](w, r)
	if err != nil || id == uuid.Nil || bodyErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, err := h.service.UpdateCategory(r.Context(), id, input)
	if errors.Is(err, ErrVersionConflict) {
		writeFinanceProductionError(w, r, http.StatusConflict, "VERSION_CONFLICT", "versao da categoria divergente")
		return
	}
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, item)
}

func categoryPage(r *http.Request) (int, int, error) {
	limit, offset := 50, 0
	for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if raw := r.URL.Query().Get(key); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || value < 0 || (key == "limit" && (value == 0 || value > 100)) {
				return 0, 0, ErrInvalidHTTPFinanceRequest
			}
			*target = int(value)
		}
	}
	return limit, offset, nil
}
