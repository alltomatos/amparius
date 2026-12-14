package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

type paymentReadHTTPFake struct {
	finance.FinanceOperationalService
	filter     finance.PaymentListFilter
	calledList bool
	items      []finance.PaymentListItem
	next       *finance.PaymentListPosition
	listErr    error
	detailID   uuid.UUID
	detail     finance.PaymentListItem
	detailErr  error
}

func (s *paymentReadHTTPFake) ListPaymentPage(_ context.Context, filter finance.PaymentListFilter) ([]finance.PaymentListItem, *finance.PaymentListPosition, error) {
	s.filter = filter
	s.calledList = true
	return s.items, s.next, s.listErr
}

func (s *paymentReadHTTPFake) GetPaymentByID(_ context.Context, id uuid.UUID) (finance.PaymentListItem, error) {
	s.detailID = id
	return s.detail, s.detailErr
}

func TestFinancePaymentReadHTTPValidation(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	owner := cashTestPrincipal(tenantID, userID, "owner")
	fake := &paymentReadHTTPFake{}
	handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})

	for name, path := range map[string]string{
		"limit zero":             "/v1/finance/payments?limit=0",
		"limit negativo":         "/v1/finance/payments?limit=-1",
		"limit não inteiro":      "/v1/finance/payments?limit=abc",
		"paid_from inválido":     "/v1/finance/payments?paid_from=05/12/2026",
		"paid_to inválido":       "/v1/finance/payments?paid_to=2026-02-30",
		"período invertido":      "/v1/finance/payments?paid_from=2026-12-06&paid_to=2026-12-05",
		"method inválido":        "/v1/finance/payments?method=cheque",
		"direction inválida":     "/v1/finance/payments?direction=sale",
		"company_id inválido":    "/v1/finance/payments?company_id=nao-uuid",
		"cursor inválido":        "/v1/finance/payments?cursor=!!!",
		"parâmetro desconhecido": "/v1/finance/payments?status=open",
		"parâmetro repetido":     "/v1/finance/payments?limit=1&limit=2",
		"id de detalhe inválido": "/v1/finance/payments/nao-uuid",
	} {
		t.Run(name, func(t *testing.T) {
			fake.calledList = false
			res := cashHTTPRequest(context.Background(), handler, http.MethodGet, path, "owner", "", "")
			assertCashHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
			if fake.calledList {
				t.Fatal("consulta inválida não deveria chamar o serviço")
			}
		})
	}

	t.Run("sem autenticação", func(t *testing.T) {
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments", "", "", "")
		assertCashHTTP(t, res, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED")
	})

	t.Run("sem finance:read", func(t *testing.T) {
		gate := permissionGate{
			principals: map[string]auth.Principal{"Bearer no-read": owner},
			allowed:    map[string]map[auth.Permission]bool{"owner": {auth.PermissionPartyRead: true}},
		}
		logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
		noReadHandler := httpserver.New(logger, httpserver.Options{
			Authenticator: gate, AuthenticatedRoutes: scopedAuthenticatedRoutes(fake),
		}).Handler()
		for _, path := range []string{"/v1/finance/payments", "/v1/finance/payments/" + uuid.NewString()} {
			res := cashHTTPRequest(context.Background(), noReadHandler, http.MethodGet, path, "no-read", "", "")
			assertCashHTTP(t, res, http.StatusForbidden, "PERMISSION_DENIED")
		}
	})

	t.Run("lista vazia responde 200 items vazio", func(t *testing.T) {
		fake.items, fake.next, fake.listErr = nil, nil, nil
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments", "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if body := trimJSON(res.Body.String()); body != `{"items":[]}` {
			t.Fatalf("página vazia = %s, esperado {\"items\":[]}", body)
		}
	})

	t.Run("filtros, cursor e resposta", func(t *testing.T) {
		paidAt := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
		paymentID := uuid.MustParse("018f0000-0000-7000-8000-000000000001")
		installmentID := uuid.MustParse("018f0000-0000-7000-8000-000000000002")
		titleID := uuid.MustParse("018f0000-0000-7000-8000-000000000003")
		companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000004")
		fake.items = []finance.PaymentListItem{{
			Payment: finance.Payment{ID: paymentID, InstallmentID: installmentID,
				AmountCents: 7000, PrincipalAmountCents: 7000, PaidAt: paidAt, Method: "boleto"},
			TitleID: titleID, CompanyID: companyID, Direction: "payable",
		}}
		fake.next = &finance.PaymentListPosition{PaidAt: paidAt, ID: paymentID}
		fake.listErr = nil
		path := "/v1/finance/payments?limit=25&paid_from=2026-12-05&paid_to=2026-12-06&method=boleto&direction=payable&company_id=" + companyID.String()
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, path, "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if fake.filter.Limit != 25 || fake.filter.Method != "boleto" || fake.filter.Direction != "payable" ||
			fake.filter.CompanyID != companyID || fake.filter.PaidFrom == nil || fake.filter.PaidTo == nil {
			t.Fatalf("filtro recebido = %+v", fake.filter)
		}
		var body struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"next_cursor"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Items) != 1 || body.NextCursor == "" {
			t.Fatalf("resposta de lista inesperada: %s", res.Body)
		}
		item := body.Items[0]
		if item["id"] != paymentID.String() || item["installment_id"] != installmentID.String() ||
			item["title_id"] != titleID.String() || item["company_id"] != companyID.String() ||
			item["amount_cents"] != float64(7000) || item["principal_paid_cents"] != float64(7000) ||
			item["settlement_id"] != nil || item["reversed"] != false || item["reversal"] != nil {
			t.Fatalf("item inesperado: %s", res.Body)
		}
	})

	t.Run("detalhe e mapeamento de erros", func(t *testing.T) {
		id := uuid.New()
		fake.detail = finance.PaymentListItem{
			Payment: finance.Payment{ID: id, InstallmentID: uuid.New(), AmountCents: 100,
				PrincipalAmountCents: 100, PaidAt: time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC), Method: "pix"},
			TitleID: uuid.New(), Direction: "receivable",
		}
		fake.detailErr = nil
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/"+id.String(), "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if fake.detailID != id {
			t.Fatalf("id recebido = %s, esperado %s", fake.detailID, id)
		}

		fake.detailErr = finance.ErrNotFound
		res = cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/"+id.String(), "owner", "", "")
		assertCashHTTP(t, res, http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND")

		fake.detailErr = finance.ErrFinanceScopeUnavailable
		res = cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/"+id.String(), "owner", "", "")
		assertCashHTTP(t, res, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE")

		fake.listErr = finance.ErrFinanceScopeUnavailable
		res = cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments", "owner", "", "")
		assertCashHTTP(t, res, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE")
		fake.listErr = nil
	})
}

func trimJSON(raw string) string {
	trimmed := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\n' || raw[i] == '\r' || raw[i] == ' ' || raw[i] == '\t' {
			continue
		}
		trimmed = append(trimmed, raw[i])
	}
	return string(trimmed)
}
