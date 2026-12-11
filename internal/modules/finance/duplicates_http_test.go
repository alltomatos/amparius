package finance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/google/uuid"
)

type duplicateHTTPService struct {
	finance.FinanceOperationalService
	filter    finance.TitleDuplicateFilter
	result    finance.TitleDuplicateResult
	err       error
	createErr error
}

func (s *duplicateHTTPService) FindDuplicateTitles(_ context.Context, filter finance.TitleDuplicateFilter) (finance.TitleDuplicateResult, error) {
	s.filter = filter
	return s.result, s.err
}

func (s *duplicateHTTPService) CreateTitle(_ context.Context, item finance.Title) (finance.Title, error) {
	if s.createErr != nil {
		return finance.Title{}, s.createErr
	}
	item.ID = uuid.New()
	return item, nil
}

// TestFinanceTitleDuplicatesHTTP cobre a rota consultiva da #264: parâmetros
// obrigatórios, direção padrão payable, permissão de leitura e resposta
// mínima sem PII. A rota nunca bloqueia a criação; o aviso é só informativo.
func TestFinanceTitleDuplicatesHTTP(t *testing.T) {
	owner := cashTestPrincipal(uuid.New(), uuid.New(), "owner")
	service := &duplicateHTTPService{result: finance.TitleDuplicateResult{Count: 2, TitleIDs: []uuid.UUID{uuid.New(), uuid.New()}, Truncated: false}}
	handler := cashTestHandler(service, cashTestGate{
		"Bearer owner":  owner,
		"Bearer reader": cashTestPrincipal(owner.TenantID, uuid.New(), "reader"),
	})
	partyID := uuid.NewString()
	base := "/v1/finance/titles/duplicates?party_id=" + partyID + "&amount_cents=10000&due_date=2026-12-20"

	for _, tc := range []struct {
		name, token, path, code string
		status                  int
	}{
		{"sem parâmetros", "owner", "/v1/finance/titles/duplicates", "VALIDATION_ERROR", 400},
		{"sem valor", "owner", "/v1/finance/titles/duplicates?party_id=" + partyID + "&due_date=2026-12-20", "VALIDATION_ERROR", 400},
		{"sem vencimento", "owner", "/v1/finance/titles/duplicates?party_id=" + partyID + "&amount_cents=100", "VALIDATION_ERROR", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertCashHTTP(t, cashHTTPRequest(context.Background(), handler, http.MethodGet, tc.path, tc.token, "", ""), tc.status, tc.code)
		})
	}
	for name, path := range map[string]string{
		"valor negativo":         "/v1/finance/titles/duplicates?party_id=" + partyID + "&amount_cents=-1&due_date=2026-12-20",
		"valor decimal":          "/v1/finance/titles/duplicates?party_id=" + partyID + "&amount_cents=10.5&due_date=2026-12-20",
		"party inválida":         "/v1/finance/titles/duplicates?party_id=x&amount_cents=100&due_date=2026-12-20",
		"vencimento inválido":    "/v1/finance/titles/duplicates?party_id=" + partyID + "&amount_cents=100&due_date=20/12/2026",
		"direção inválida":       base + "&direction=sale",
		"parâmetro desconhecido": base + "&status=open",
	} {
		t.Run(name, func(t *testing.T) {
			assertCashHTTP(t, cashHTTPRequest(context.Background(), handler, http.MethodGet, path, "owner", "", ""), http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}

	t.Run("direção padrão payable", func(t *testing.T) {
		service.filter = finance.TitleDuplicateFilter{}
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, base, "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if service.filter.PartyID != uuid.MustParse(partyID) || service.filter.AmountCents != 10000 || service.filter.Direction != "payable" {
			t.Fatalf("filtro recebido incorreto: %+v", service.filter)
		}
		var body map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 3 {
			t.Fatalf("resposta deveria ser mínima (count/title_ids/truncated), obteve %v", body)
		}
		if body["count"] != float64(2) || body["truncated"] != false {
			t.Fatalf("resposta inesperada: %v", body)
		}
		ids, ok := body["title_ids"].([]any)
		if !ok || len(ids) != 2 {
			t.Fatalf("title_ids inesperado: %v", body["title_ids"])
		}
	})

	t.Run("direção receivable e permissão de leitura", func(t *testing.T) {
		service.filter = finance.TitleDuplicateFilter{}
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, base+"&direction=receivable", "reader", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if service.filter.Direction != "receivable" {
			t.Fatalf("direção recebida = %q", service.filter.Direction)
		}
	})

	t.Run("sem autenticação", func(t *testing.T) {
		assertCashHTTP(t, cashHTTPRequest(context.Background(), handler, http.MethodGet, base, "", "", ""), http.StatusUnauthorized, "")
	})

	t.Run("escopo indisponível falha fechado", func(t *testing.T) {
		failing := &duplicateHTTPService{err: finance.ErrFinanceScopeUnavailable}
		failHandler := cashTestHandler(failing, cashTestGate{"Bearer owner": owner})
		assertCashHTTP(t, cashHTTPRequest(context.Background(), failHandler, http.MethodGet, base, "owner", "", ""), http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE")
	})
}

// TestFinanceTitleCreatePartyNotFoundHTTP prova o mapeamento da contraparte
// inexistente/fora do tenant para 404 FINANCE_REFERENCE_NOT_FOUND, igual ao
// alvo opaco da #261: a rota não revela se a referência existe em outro tenant.
func TestFinanceTitleCreatePartyNotFoundHTTP(t *testing.T) {
	owner := cashTestPrincipal(uuid.New(), uuid.New(), "owner")
	handler := cashTestHandler(&duplicateHTTPService{createErr: finance.ErrNotFound}, cashTestGate{"Bearer owner": owner})
	body := `{"direction":"payable","party_id":"` + uuid.NewString() + `","amount_cents":10000,"due_date":"2026-12-20","status":"open","origin":"purchase"}`
	res := cashHTTPRequest(context.Background(), handler, http.MethodPost, "/v1/finance/titles", "owner", "fin264-http-"+uuid.NewString(), body)
	assertCashHTTP(t, res, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND")
}
