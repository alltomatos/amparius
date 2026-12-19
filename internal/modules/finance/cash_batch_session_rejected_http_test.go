package finance

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// TestCashBatchSessionRejectedEnvelope prova que o mapeamento HTTP de
// CASH_BATCH_SESSION_INELIGIBLE inclui details.session_id sempre que o erro
// de serviço é cashBatchSessionRejected — tanto na criação quanto no replay
// de criação (#277), mantendo o 404 opaco intocado para os demais casos
// (visibilidade/outro tenant, que continuam ErrNotFound, nunca este tipo).
func TestCashBatchSessionRejectedEnvelope(t *testing.T) {
	sessionID := uuid.New()
	req := httptest.NewRequest(http.MethodPost, "/v1/finance/cash-batches", nil)
	res := httptest.NewRecorder()

	writeFinanceProductionServiceError(res, req, cashBatchSessionRejected{sessionID: sessionID})

	if res.Code != http.StatusConflict {
		t.Fatalf("status esperado 409, veio %d: %s", res.Code, res.Body)
	}
	var envelope struct {
		Code    string         `json:"code"`
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("envelope inválido: %v / body=%s", err, res.Body)
	}
	if envelope.Code != "CASH_BATCH_SESSION_INELIGIBLE" {
		t.Fatalf("code esperado CASH_BATCH_SESSION_INELIGIBLE, veio %q", envelope.Code)
	}
	if envelope.Details == nil || envelope.Details["session_id"] != sessionID.String() {
		t.Fatalf("details.session_id esperado %s, veio %v", sessionID, envelope.Details)
	}

	// Bare ErrCashBatchSessionIneligible (demais pontos de mutação) continua
	// sem session_id em details.
	res2 := httptest.NewRecorder()
	writeFinanceProductionServiceError(res2, req, ErrCashBatchSessionIneligible)
	var envelope2 struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal(res2.Body.Bytes(), &envelope2); err != nil {
		t.Fatalf("envelope bare inválido: %v / body=%s", err, res2.Body)
	}
	if _, ok := envelope2.Details["session_id"]; ok {
		t.Fatalf("erro não identificado não deveria expor session_id, veio %v", envelope2.Details)
	}
}
