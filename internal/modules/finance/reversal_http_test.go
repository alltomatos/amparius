package finance_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

type reversalHTTPFake struct {
	calledKey    string
	calledPayID  uuid.UUID
	calledUser   uuid.UUID
	calledReason string
	calledNote   string
	result       finance.PaymentReversal
	err          error
}

func (f *reversalHTTPFake) ReversePayment(_ context.Context, idempotencyKey string, paymentID, reversedBy uuid.UUID, reasonCode, note string) (finance.PaymentReversal, error) {
	f.calledKey, f.calledPayID, f.calledUser, f.calledReason, f.calledNote = idempotencyKey, paymentID, reversedBy, reasonCode, note
	return f.result, f.err
}

func reversalTestHandler(service finance.ReversalOperationalService, gate cashTestGate) http.Handler {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return httpserver.New(logger, httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: scopedRoutes(finance.ReversalAuthenticatedRoutes(service)),
	}).Handler()
}

// TestFinanceReversalHTTP cobre os critérios de aceite de P3/P2/escopo
// (ADR 0066) na camada HTTP: 403 sem finance:reverse_payment, note>500 ->
// 400, header Idempotency-Key ausente/inválido -> 400 e 404 fora do escopo
// de CNPJ.
func TestFinanceReversalHTTP(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	owner := cashTestPrincipal(tenantID, userID, "owner")
	paymentID := uuid.New()

	t.Run("sem finance:reverse_payment", func(t *testing.T) {
		fake := &reversalHTTPFake{}
		noPermGate := permissionGate{
			principals: map[string]auth.Principal{"Bearer owner": owner},
			allowed:    map[string]map[auth.Permission]bool{"owner": {auth.PermissionFinanceRead: true}},
		}
		logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
		handler := httpserver.New(logger, httpserver.Options{
			Authenticator: noPermGate, AuthenticatedRoutes: scopedRoutes(finance.ReversalAuthenticatedRoutes(fake)),
		}).Handler()
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-1", `{"reason_code":"erro_operacional"}`)
		assertCashHTTP(t, res, http.StatusForbidden, "PERMISSION_DENIED")
	})

	t.Run("note maior que 500 caracteres", func(t *testing.T) {
		fake := &reversalHTTPFake{err: finance.ErrInvalidReasonCode}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		note := strings.Repeat("a", 501)
		body := fmt.Sprintf(`{"reason_code":"erro_operacional","note":%q}`, note)
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-2", body)
		assertCashHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("Idempotency-Key ausente", func(t *testing.T) {
		fake := &reversalHTTPFake{}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		req := httptest.NewRequest(http.MethodPost, "/v1/finance/payments/"+paymentID.String()+"/reversal",
			strings.NewReader(`{"reason_code":"erro_operacional"}`)).WithContext(context.Background())
		req.Header.Set("Authorization", "Bearer owner")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		assertCashHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
		if fake.calledKey != "" {
			t.Fatal("requisição sem Idempotency-Key não deveria chamar o serviço")
		}
	})

	t.Run("Idempotency-Key inválida (maior que 200 caracteres)", func(t *testing.T) {
		fake := &reversalHTTPFake{}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := reversalHTTPRequest(handler, "owner", paymentID, strings.Repeat("k", 201), `{"reason_code":"erro_operacional"}`)
		assertCashHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("404 fora do escopo de CNPJ", func(t *testing.T) {
		fake := &reversalHTTPFake{err: finance.ErrNotFound}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-3", `{"reason_code":"erro_operacional"}`)
		assertCashHTTP(t, res, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND")
	})

	t.Run("sucesso chama o serviço com reason_code e note", func(t *testing.T) {
		fake := &reversalHTTPFake{result: finance.PaymentReversal{ID: uuid.New(), PaymentID: paymentID, ReasonCode: "erro_operacional"}}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-4", `{"reason_code":"erro_operacional","note":"obs interna"}`)
		assertCashHTTP(t, res, http.StatusCreated, "")
		if fake.calledKey != "key-4" || fake.calledPayID != paymentID || fake.calledReason != "erro_operacional" || fake.calledNote != "obs interna" {
			t.Fatalf("serviço chamado com argumentos inesperados: %+v", fake)
		}
		if strings.Contains(res.Body.String(), "obs interna") {
			t.Fatal("note não pode aparecer na resposta (ADR 0066 §1.2)")
		}
		body := res.Body.String()
		if !strings.Contains(body, `"settlement_id"`) {
			t.Fatalf("resposta do estorno deveria incluir settlement_id (ADR 0066 §7.1): %s", body)
		}
		if !strings.Contains(body, `"reversal_id"`) {
			t.Fatalf("resposta do estorno deveria incluir reversal_id: %s", body)
		}
	})

	t.Run("settlement_id nulo em pagamento legado", func(t *testing.T) {
		fake := &reversalHTTPFake{result: finance.PaymentReversal{ID: uuid.New(), PaymentID: paymentID, ReasonCode: "erro_operacional"}}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-5", `{"reason_code":"erro_operacional"}`)
		assertCashHTTP(t, res, http.StatusCreated, "")
		if !strings.Contains(res.Body.String(), `"settlement_id":null`) {
			t.Fatalf("settlement_id deveria ser null no legado: %s", res.Body.String())
		}
	})

	t.Run("erro de scope indisponível mapeia 503", func(t *testing.T) {
		fake := &reversalHTTPFake{err: errors.New("boom")}
		handler := reversalTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := reversalHTTPRequest(handler, "owner", paymentID, "key-5", `{"reason_code":"erro_operacional"}`)
		if res.Code != http.StatusInternalServerError && res.Code != http.StatusServiceUnavailable {
			t.Fatalf("erro desconhecido deveria mapear para 5xx, veio %d: %s", res.Code, res.Body)
		}
	})
}

func reversalHTTPRequest(handler http.Handler, token string, paymentID uuid.UUID, idempotencyKey, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/finance/payments/"+paymentID.String()+"/reversal", strings.NewReader(body)).WithContext(context.Background())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}
