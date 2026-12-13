package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/google/uuid"
)

// captureCloseService guarda o CashClosure montado pelo handler para provar o
// parsing do campo opcional expected_amount_cents (78nd6DmA).
type captureCloseService struct {
	finance.FinanceOperationalService
	closure finance.CashClosure
	err     error
	calls   int
}

func (s *captureCloseService) CloseCashSession(_ context.Context, _ uuid.UUID, _ string, closure finance.CashClosure) (finance.CashSession, finance.Approval, error) {
	s.calls++
	s.closure = closure
	return finance.CashSession{}, finance.Approval{}, s.err
}

func TestCashCloseExpectedAmountHTTPParsing(t *testing.T) {
	owner := cashTestPrincipal(uuid.New(), uuid.New(), "owner")
	id := uuid.NewString()
	path := cashSessions + "/" + id + "/close"
	gate := cashTestGate{"Bearer owner": owner}

	for _, tc := range []struct {
		name   string
		body   string
		status int
		code   string
		want   *int64
	}{
		{"ausente-preserva-legado", `{"counted_amount_cents":14470}`, http.StatusOK, "", nil},
		{"presente-confere", `{"counted_amount_cents":14470,"expected_amount_cents":14500}`, http.StatusOK, "", cashExpectedInt64Ptr(14500)},
		{"zero-e-valido-como-pre-condicao", `{"counted_amount_cents":0,"expected_amount_cents":0}`, http.StatusOK, "", cashExpectedInt64Ptr(0)},
		{"null-equivale-a-ausente", `{"counted_amount_cents":14470,"expected_amount_cents":null}`, http.StatusOK, "", nil},
		{"texto-invalido", `{"counted_amount_cents":14470,"expected_amount_cents":"14500"}`, http.StatusBadRequest, "VALIDATION_ERROR", nil},
		{"fracao-invalida", `{"counted_amount_cents":14470,"expected_amount_cents":145.5}`, http.StatusBadRequest, "VALIDATION_ERROR", nil},
		{"negativo-invalido", `{"counted_amount_cents":14470,"expected_amount_cents":-1}`, http.StatusBadRequest, "VALIDATION_ERROR", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &captureCloseService{}
			handler := cashTestHandler(service, gate)
			res := cashHTTPRequest(context.Background(), handler, http.MethodPost, path, "owner", "k-"+tc.name, tc.body)
			assertCashHTTP(t, res, tc.status, tc.code)
			if tc.status != http.StatusOK {
				if service.calls != 0 {
					t.Fatal("corpo invÃ¡lido nÃ£o pode chegar ao serviÃ§o")
				}
				return
			}
			if service.calls != 1 {
				t.Fatalf("serviÃ§o chamado %d vezes, esperado 1", service.calls)
			}
			got := service.closure.ExpectedCents
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("expected_amount_cents=%d, esperado ausente", *got)
			case tc.want != nil && got == nil:
				t.Fatalf("expected_amount_cents ausente, esperado %d", *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Fatalf("expected_amount_cents=%d, esperado %d", *got, *tc.want)
			}
		})
	}
}

func TestCashCloseExpectedChangedHTTPEnvelope(t *testing.T) {
	owner := cashTestPrincipal(uuid.New(), uuid.New(), "owner")
	service := &captureCloseService{err: &finance.CashExpectedChangedError{
		Status:          "open",
		ExpectedCents:   14500,
		CountedCents:    14470,
		DifferenceCents: -30,
	}}
	handler := cashTestHandler(service, cashTestGate{"Bearer owner": owner})
	res := cashHTTPRequest(context.Background(), handler, http.MethodPost,
		cashSessions+"/"+uuid.NewString()+"/close", "owner", "k", `{"counted_amount_cents":14470,"expected_amount_cents":14500}`)

	var envelope struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details struct {
			Status     string `json:"status"`
			Expected   *int64 `json:"expected_amount_cents"`
			Counted    *int64 `json:"counted_amount_cents"`
			Difference *int64 `json:"difference_amount_cents"`
		} `json:"details"`
		TraceID string `json:"traceId"`
	}
	if res.Code != http.StatusConflict {
		t.Fatalf("status=%d, esperado 409, corpo=%s", res.Code, res.Body)
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("corpo nÃ£o Ã© o envelope esperado: %v, corpo=%s", err, res.Body)
	}
	if envelope.Code != "CASH_EXPECTED_CHANGED" || envelope.Message == "" || envelope.TraceID == "" {
		t.Fatalf("envelope incompleto: %s", res.Body)
	}
	if envelope.Details.Status != "open" || envelope.Details.Expected == nil || *envelope.Details.Expected != 14500 ||
		envelope.Details.Counted == nil || *envelope.Details.Counted != 14470 ||
		envelope.Details.Difference == nil || *envelope.Details.Difference != -30 {
		t.Fatalf("details da sessÃ£o real incorretos: %s", res.Body)
	}
	// errors.Is precisa continuar funcionando para camadas que sÃ³ olham o
	// sentinela (o handler usa errors.As para os detalhes).
	if !errors.Is(service.err, finance.ErrCashExpectedChanged) {
		t.Fatal("CashExpectedChangedError nÃ£o satisfaz errors.Is(ErrCashExpectedChanged)")
	}
}

func cashExpectedInt64Ptr(value int64) *int64 { return &value }
