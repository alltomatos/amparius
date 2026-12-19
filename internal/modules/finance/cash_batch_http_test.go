package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// permissionGate autoriza por subject + permissão, sem EffectiveGate, para
// provar a resolução dinâmica da permissão de decisão (ADR 0058 §8/L4).
type permissionGate struct {
	principals map[string]auth.Principal
	allowed    map[string]map[auth.Permission]bool
}

func (g permissionGate) Authenticate(_ context.Context, bearer string) (auth.Principal, error) {
	if principal, ok := g.principals[bearer]; ok {
		return principal, nil
	}
	return auth.Principal{}, auth.ErrInvalidBearer
}

func (g permissionGate) Allows(principal auth.Principal, permission auth.Permission) bool {
	return g.allowed[principal.Subject][permission]
}

type cashBatchStub struct {
	finance.FinanceOperationalService
	finance.ApprovalOperationalService
	batch          finance.CashBatch
	approval       finance.Approval
	kind           string
	closeTolerance bool
	closed         int
}

func (s *cashBatchStub) GetCashBatch(context.Context, uuid.UUID) (finance.CashBatch, error) {
	return s.batch, nil
}

func (s *cashBatchStub) CloseCashBatch(context.Context, uuid.UUID, int, uuid.UUID) (finance.CashBatch, finance.Approval, error) {
	if s.closeTolerance {
		return s.batch, s.approval, finance.ErrCashToleranceExceeded
	}
	return s.batch, finance.Approval{}, nil
}

func (s *cashBatchStub) ApprovalKind(context.Context, uuid.UUID, auth.FinanceCompanyScope) (string, error) {
	return s.kind, nil
}

func (s *cashBatchStub) DecideApproval(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string) (finance.Approval, finance.ApprovalDecision, error) {
	s.closed++
	return s.approval, finance.ApprovalDecision{ID: uuid.New(), ApprovalID: s.approval.ID,
		Decision: "approved", DecidedBy: uuid.New(), DecidedAt: time.Now()}, nil
}

func cashBatchHTTPHandler(t *testing.T, service *cashBatchStub, gate permissionGate) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	routes := append(scopedAuthenticatedRoutes(service), scopedApprovalRoutes(service)...)
	return httpserver.New(logger, httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: routes,
	}).Handler()
}

func TestCashBatchHTTPBlindCountAndPermissions(t *testing.T) {
	tenantID := uuid.New()
	principal := func(subject string) auth.Principal {
		return auth.Principal{Subject: subject, TenantID: tenantID, UserID: uuid.New(),
			CompanyID: uuid.New(), MFAAuthenticated: true}
	}
	gate := permissionGate{
		principals: map[string]auth.Principal{
			"Bearer writer":           principal("writer"),
			"Bearer batch-approver":   principal("batch-approver"),
			"Bearer payment-approver": principal("payment-approver"),
		},
		allowed: map[string]map[auth.Permission]bool{
			"writer": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceWrite: true,
			},
			"batch-approver": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceApproveCashBatch: true,
			},
			"payment-approver": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceApprovePayment: true,
			},
		},
	}
	batchID := uuid.New()
	// AC-23: nenhuma contagem lançada → resposta não traz esperado/contado.
	stub := &cashBatchStub{
		batch: finance.CashBatch{
			ID: batchID, TenantID: tenantID, CompanyID: gate.principals["writer"].CompanyID,
			Status: "draft", Version: 1,
			ExpectedCents: int64Ptr(12000),
			Items:         []finance.CashBatchItem{{SessionID: uuid.New(), ExpectedCents: 12000, CountedCents: 12000}},
			Methods:       []finance.CashBatchMethod{{Method: "cash", ExpectedCents: 12000}},
		},
		kind: "cash_batch",
		approval: finance.Approval{ID: uuid.New(), TenantID: tenantID, CompanyID: uuid.New(),
			Kind: "cash_batch", SubjectType: "cash_batch", SubjectID: batchID,
			AmountCents: 100, ExpectedAmountCents: int64Ptr(5000), CountedAmountCents: int64Ptr(5100),
			DifferenceAmountCents: int64Ptr(100), RequestedBy: uuid.New()},
	}
	handler := cashBatchHTTPHandler(t, stub, gate)

	request := func(token, method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(context.Background())
		req.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}

	get := request("writer", http.MethodGet, "/v1/finance/cash-batches/"+batchID.String(), "", "")
	if get.Code != http.StatusOK {
		t.Fatalf("GET lote: status=%d body=%s", get.Code, get.Body)
	}
	var blind map[string]any
	if err := json.Unmarshal(get.Body.Bytes(), &blind); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"expected_amount_cents", "counted_amount_cents", "difference_amount_cents"} {
		if _, present := blind[key]; present {
			t.Fatalf("contagem cega: %s não deveria aparecer antes da contagem: %s", key, get.Body)
		}
	}
	if blind["counting"] != true {
		t.Fatalf("lote deveria indicar counting=true: %s", get.Body)
	}
	methods := blind["methods"].([]any)
	if method := methods[0].(map[string]any); method["status"] != "counting" {
		t.Fatalf("método sem contagem deveria estar 'counting': %v", method)
	}

	// Depois da contagem o esperado/contado aparece (e só então).
	stub.batch.Methods[0].CountedCents = int64Ptr(12000)
	stub.batch.Methods[0].DifferenceCents = int64Ptr(0)
	stub.batch.CountedCents = int64Ptr(12000)
	stub.batch.DifferenceCents = int64Ptr(0)
	revealed := request("writer", http.MethodGet, "/v1/finance/cash-batches/"+batchID.String(), "", "")
	if !strings.Contains(revealed.Body.String(), `"expected_amount_cents":12000`) ||
		!strings.Contains(revealed.Body.String(), `"status":"counted"`) {
		t.Fatalf("após a contagem o esperado deveria aparecer: %s", revealed.Body)
	}

	// Decisão por kind: approve_cash_batch autoriza cash_batch; aprovar
	// pagamento sem a permissão do lote é negado.
	decisionPath := "/v1/finance/approvals/" + stub.approval.ID.String() + "/decision"
	body := `{"decision":"approved"}`
	if res := request("batch-approver", http.MethodPost, decisionPath, "", body); res.Code != http.StatusOK {
		t.Fatalf("approve_cash_batch deveria decidir lote: status=%d body=%s", res.Code, res.Body)
	}
	if stub.closed != 1 {
		t.Fatalf("decisão deveria chegar ao serviço uma vez, veio %d", stub.closed)
	}
	if res := request("payment-approver", http.MethodPost, decisionPath, "", body); res.Code != http.StatusForbidden ||
		!strings.Contains(res.Body.String(), "PERMISSION_DENIED") {
		t.Fatalf("approve_payment não pode decidir lote: status=%d body=%s", res.Code, res.Body)
	}

	// cash_close exige approve_cash, que nenhum principal tem.
	stub.kind = "cash_close"
	if res := request("batch-approver", http.MethodPost, decisionPath, "", body); res.Code != http.StatusForbidden {
		t.Fatalf("approve_cash_batch não pode decidir fechamento de sessão: status=%d body=%s", res.Code, res.Body)
	}

	// AC-24/#277 P2a: fechamento acima da tolerância devolve 409 com
	// approval_id e o snapshot de tolerância (tolerance_applied_cents/level)
	// no nível raiz do envelope, fora de "details" (que carrega só o lote).
	stub.kind = "cash_batch"
	stub.closeTolerance = true
	toleranceCents := int64(4200)
	toleranceLevel := "company"
	stub.approval.ToleranceAppliedCents = &toleranceCents
	stub.approval.ToleranceAppliedLevel = &toleranceLevel
	res := request("writer", http.MethodPost, "/v1/finance/cash-batches/"+batchID.String()+"/close", "close-key",
		`{"expected_version":1}`)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "CASH_TOLERANCE_EXCEEDED") ||
		!strings.Contains(res.Body.String(), stub.approval.ID.String()) {
		t.Fatalf("fechamento acima da tolerância: status=%d body=%s", res.Code, res.Body)
	}
	var envelope struct {
		Code                  string         `json:"code"`
		ApprovalID            string         `json:"approval_id"`
		ToleranceAppliedCents *int64         `json:"tolerance_applied_cents"`
		ToleranceAppliedLevel *string        `json:"tolerance_applied_level"`
		Details               map[string]any `json:"details"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("envelope inválido: %v / body=%s", err, res.Body)
	}
	if envelope.ApprovalID != stub.approval.ID.String() {
		t.Fatalf("approval_id deveria estar no nível raiz do envelope, veio %q", envelope.ApprovalID)
	}
	if envelope.ToleranceAppliedCents == nil || *envelope.ToleranceAppliedCents != toleranceCents {
		t.Fatalf("tolerance_applied_cents deveria estar no nível raiz, veio %v", envelope.ToleranceAppliedCents)
	}
	if envelope.ToleranceAppliedLevel == nil || *envelope.ToleranceAppliedLevel != toleranceLevel {
		t.Fatalf("tolerance_applied_level deveria estar no nível raiz, veio %v", envelope.ToleranceAppliedLevel)
	}
	if envelope.Details == nil || envelope.Details["id"] == nil {
		t.Fatalf("details deveria trazer o lote (ex.: id), veio %v", envelope.Details)
	}

	// Sessão nova exige ponto (v2 do contrato).
	if res := request("writer", http.MethodPost, "/v1/finance/cash-sessions", "open-key",
		`{"opening_amount_cents":10000}`); res.Code != http.StatusBadRequest ||
		!strings.Contains(res.Body.String(), "VALIDATION_ERROR") {
		t.Fatalf("abertura sem point_id deveria ser 400: status=%d body=%s", res.Code, res.Body)
	}
}

func int64Ptr(value int64) *int64 { return &value }
