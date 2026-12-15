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

type installmentListHTTPFake struct {
	finance.FinanceOperationalService
	filter     finance.InstallmentListFilter
	calledList bool
	items      []finance.InstallmentListItem
	next       *finance.InstallmentListPosition
	listErr    error
}

func (s *installmentListHTTPFake) ListInstallmentPage(_ context.Context, filter finance.InstallmentListFilter) ([]finance.InstallmentListItem, *finance.InstallmentListPosition, error) {
	s.filter = filter
	s.calledList = true
	return s.items, s.next, s.listErr
}

func TestFinanceInstallmentListHTTP(t *testing.T) {
	owner := cashTestPrincipal(uuid.New(), uuid.New(), "owner")
	fake := &installmentListHTTPFake{}
	handler := cashTestHandler(fake, cashTestGate{
		"Bearer owner":  owner,
		"Bearer reader": cashTestPrincipal(owner.TenantID, uuid.New(), "reader"),
	})

	for name, path := range map[string]string{
		"limit zero":             "/v1/finance/installments?limit=0",
		"limit negativo":         "/v1/finance/installments?limit=-5",
		"limit não inteiro":      "/v1/finance/installments?limit=x",
		"status inválido":        "/v1/finance/installments?status=archived",
		"direction inválida":     "/v1/finance/installments?direction=sale",
		"due_from inválido":      "/v1/finance/installments?due_from=01/12/2026",
		"due_to inválido":        "/v1/finance/installments?due_to=2026-02-30",
		"período invertido":      "/v1/finance/installments?due_from=2026-12-06&due_to=2026-12-05",
		"company_id inválido":    "/v1/finance/installments?company_id=nao-uuid",
		"cursor inválido":        "/v1/finance/installments?cursor=!!!",
		"parâmetro desconhecido": "/v1/finance/installments?method=pix",
		"parâmetro repetido":     "/v1/finance/installments?limit=1&limit=2",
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
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/installments", "", "", "")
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
		res := cashHTTPRequest(context.Background(), noReadHandler, http.MethodGet, "/v1/finance/installments", "no-read", "", "")
		assertCashHTTP(t, res, http.StatusForbidden, "PERMISSION_DENIED")
	})

	t.Run("lista vazia responde 200 items vazio", func(t *testing.T) {
		fake.items, fake.next, fake.listErr = nil, nil, nil
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/installments", "reader", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if body := trimJSON(res.Body.String()); body != `{"items":[]}` {
			t.Fatalf("página vazia = %s, esperado {\"items\":[]}", body)
		}
	})

	t.Run("filtros, cursor e resposta", func(t *testing.T) {
		installmentID := uuid.MustParse("018f0000-0000-7000-8000-000000000001")
		titleID := uuid.MustParse("018f0000-0000-7000-8000-000000000002")
		companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000003")
		partyID := uuid.MustParse("018f0000-0000-7000-8000-000000000004")
		dueDate := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		titleDueDate := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		fake.items = []finance.InstallmentListItem{{
			InstallmentBalance: finance.InstallmentBalance{
				Installment: finance.Installment{ID: installmentID, TitleID: titleID, Number: 1,
					AmountCents: 6000, DueDate: dueDate, Status: "partially_paid"},
				PaidCents: 2500, BalanceCents: 3500,
			},
			Direction: "receivable", CompanyID: companyID, PartyID: partyID, PartyName: "Cliente Fictício",
			TitleStatus: "partially_paid", TitleDueDate: titleDueDate, TitleDescription: "Título Fictício",
		}}
		fake.next = &finance.InstallmentListPosition{DueDate: dueDate, ID: installmentID}
		fake.listErr = nil
		path := "/v1/finance/installments?limit=25&status=partially_paid&direction=receivable&due_from=2026-12-01&due_to=2026-12-31&company_id=" + companyID.String()
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, path, "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		if fake.filter.Limit != 25 || fake.filter.Status != "partially_paid" || fake.filter.Direction != "receivable" ||
			fake.filter.CompanyID != companyID || fake.filter.DueFrom == nil || fake.filter.DueTo == nil {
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
		if item["id"] != installmentID.String() || item["title_id"] != titleID.String() ||
			item["number"] != float64(1) || item["amount_cents"] != float64(6000) ||
			item["due_date"] != "2026-12-01" || item["status"] != "partially_paid" ||
			item["paid_cents"] != float64(2500) || item["balance_cents"] != float64(3500) ||
			item["direction"] != "receivable" || item["company_id"] != companyID.String() ||
			item["party_id"] != partyID.String() || item["party_name"] != "Cliente Fictício" ||
			item["title_status"] != "partially_paid" || item["title_due_date"] != "2026-12-10" ||
			item["title_description"] != "Título Fictício" {
			t.Fatalf("item inesperado: %s", res.Body)
		}
	})

	t.Run("campos opcionais nulos no legado", func(t *testing.T) {
		fake.items = []finance.InstallmentListItem{{
			InstallmentBalance: finance.InstallmentBalance{
				Installment: finance.Installment{ID: uuid.New(), TitleID: uuid.New(), Number: 1,
					AmountCents: 3000, DueDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Status: "open"},
				PaidCents: 3000, BalanceCents: 0,
			},
			Direction: "receivable", TitleStatus: "open",
			TitleDueDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), TitleDescription: "",
		}}
		fake.next = nil
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/installments", "owner", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		var body struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || len(body.Items) != 1 {
			t.Fatalf("resposta inesperada: %s (%v)", res.Body, err)
		}
		item := body.Items[0]
		if item["company_id"] != nil || item["party_id"] != nil || item["party_name"] != nil ||
			item["status"] != "open" || item["balance_cents"] != float64(0) {
			t.Fatalf("legado deveria expor company/party nulos e status persistido: %s", res.Body)
		}
	})

	t.Run("erros de escopo e indisponibilidade", func(t *testing.T) {
		fake.items, fake.next = nil, nil
		fake.listErr = finance.ErrFinanceScopeUnavailable
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/installments", "owner", "", "")
		assertCashHTTP(t, res, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE")
		fake.listErr = nil
	})
}
