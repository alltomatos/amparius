package finance_test

import (
	"context"
	"encoding/base64"
	"errors"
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

type paymentExportHTTPFake struct {
	finance.FinanceOperationalService
	called      bool
	filter      finance.PaymentListFilter
	generatedAt time.Time
	exportErr   error
	body        []byte
	// lateBody/lateErr simulam o bloqueante 2 do parecer r1 da #270: o CSV já
	// começou (lateBody foi escrito) quando a exportação falha.
	lateBody []byte
	lateErr  error
}

func (s *paymentExportHTTPFake) ExportPaymentsCSV(_ context.Context, filter finance.PaymentListFilter, w io.Writer, generatedAt time.Time) (int64, error) {
	s.called = true
	s.filter = filter
	s.generatedAt = generatedAt
	if s.lateErr != nil {
		if _, err := w.Write(s.lateBody); err != nil {
			return 0, err
		}
		return 1, s.lateErr
	}
	if s.exportErr != nil {
		return 0, s.exportErr
	}
	if len(s.body) > 0 {
		if _, err := w.Write(s.body); err != nil {
			return 0, err
		}
	}
	return 1, nil
}

func validExportCursor() string {
	return base64.RawURLEncoding.EncodeToString([]byte("2026-12-05T03:00:00Z/" + uuid.NewString()))
}

func TestFinancePaymentExportHTTP(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	owner := cashTestPrincipal(tenantID, userID, "owner")
	companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000004")

	t.Run("filtros inválidos e limit/cursor retornam 400 sem chamar o serviço", func(t *testing.T) {
		for name, query := range map[string]string{
			"limit":                  "limit=10",
			"limit vazio":            "limit=",
			"cursor":                 "cursor=" + validExportCursor(),
			"cursor vazio":           "cursor=",
			"paid_from inválido":     "paid_from=05/12/2026",
			"paid_to inválido":       "paid_to=2026-02-30",
			"período invertido":      "paid_from=2026-12-06&paid_to=2026-12-05",
			"method inválido":        "method=cheque",
			"direction inválida":     "direction=sale",
			"company_id inválido":    "company_id=nao-uuid",
			"parâmetro desconhecido": "status=open",
			"parâmetro repetido":     "method=pix&method=cash",
		} {
			t.Run(name, func(t *testing.T) {
				fake := &paymentExportHTTPFake{}
				handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})
				res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/export.csv?"+query, "owner", "", "")
				assertCashHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
				if fake.called {
					t.Fatal("filtro inválido não deveria chamar a exportação")
				}
			})
		}
	})

	t.Run("autenticação e permissão", func(t *testing.T) {
		fake := &paymentExportHTTPFake{}
		handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/export.csv", "", "", "")
		assertCashHTTP(t, res, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED")

		noReadGate := permissionGate{
			principals: map[string]auth.Principal{"Bearer no-read": owner},
			allowed:    map[string]map[auth.Permission]bool{"owner": {auth.PermissionPartyRead: true}},
		}
		noReadHandler := httpserver.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), httpserver.Options{
			Authenticator: noReadGate, AuthenticatedRoutes: scopedAuthenticatedRoutes(fake),
		}).Handler()
		res = cashHTTPRequest(context.Background(), noReadHandler, http.MethodGet, "/v1/finance/payments/export.csv", "no-read", "", "")
		assertCashHTTP(t, res, http.StatusForbidden, "PERMISSION_DENIED")
		if fake.called {
			t.Fatal("sem finance:read não deveria chamar a exportação")
		}
	})

	t.Run("escopo indisponível retorna 503 JSON sem iniciar CSV", func(t *testing.T) {
		fake := &paymentExportHTTPFake{exportErr: finance.ErrFinanceScopeUnavailable}
		handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, "/v1/finance/payments/export.csv", "owner", "", "")
		assertCashHTTP(t, res, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE")
		if got := res.Header().Get("Content-Disposition"); got != "" {
			t.Fatalf("503 não deveria trazer Content-Disposition de CSV: %q", got)
		}
		if !strings.HasPrefix(res.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("503 deveria ser JSON, Content-Type=%q", res.Header().Get("Content-Type"))
		}
	})

	t.Run("sucesso: headers, data-base em São Paulo, filtros repassados", func(t *testing.T) {
		fake := &paymentExportHTTPFake{body: []byte("\uFEFFid;payment_id\r\n1;2\r\n")}
		handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})
		path := "/v1/finance/payments/export.csv?paid_from=2026-12-05&paid_to=2026-12-06&method=pix&direction=payable&company_id=" + companyID.String()
		before := time.Now().UTC().Add(-time.Second)
		res := cashHTTPRequest(context.Background(), handler, http.MethodGet, path, "owner", "", "")
		after := time.Now().UTC().Add(time.Second)
		assertCashHTTP(t, res, http.StatusOK, "")
		if !fake.called {
			t.Fatal("exportação não foi chamada")
		}
		if fake.filter.Method != "pix" || fake.filter.Direction != "payable" || fake.filter.CompanyID != companyID ||
			fake.filter.PaidFrom == nil || fake.filter.PaidTo == nil || fake.filter.PaidFrom.Format("2006-01-02") != "2026-12-05" ||
			fake.filter.PaidTo.Format("2006-01-02") != "2026-12-06" {
			t.Fatalf("filtro repassado inesperado: %+v", fake.filter)
		}
		if res.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
			t.Fatalf("Content-Type = %q", res.Header().Get("Content-Type"))
		}
		generatedRaw := res.Header().Get("X-Export-Generated-At")
		generatedAt, err := time.Parse(time.RFC3339Nano, generatedRaw)
		if err != nil || !generatedRawHasUTC(generatedRaw) || generatedAt.Before(before) || generatedAt.After(after) {
			t.Fatalf("X-Export-Generated-At inválido: %q err=%v", generatedRaw, err)
		}
		if !fake.generatedAt.Equal(generatedAt) {
			t.Fatalf("generatedAt do serviço = %s, header = %s", fake.generatedAt, generatedAt)
		}
		sp := time.FixedZone("America/Sao_Paulo", -3*3600)
		wantDisposition := `attachment; filename="pagamentos-` + generatedAt.In(sp).Format("2006-01-02") + `.csv"`
		if got := res.Header().Get("Content-Disposition"); got != wantDisposition {
			t.Fatalf("Content-Disposition = %q, esperado %q", got, wantDisposition)
		}
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control = %q", res.Header().Get("Cache-Control"))
		}
		if !strings.HasPrefix(res.Body.String(), "\uFEFFid;") {
			t.Fatalf("corpo deveria preservar BOM/CSV: %q", res.Body.String())
		}
	})
}

func generatedRawHasUTC(raw string) bool {
	return strings.HasSuffix(raw, "Z")
}

// TestFinancePaymentExportHTTPLateFailureAbortsConnection prova o bloqueante
// 2 do parecer r1 da #270: uma falha após o CSV ter começado deve ser
// detectável pelo cliente, não terminar como um 200 aparentemente íntegro.
// Precisa de um servidor HTTP real (não httptest.ResponseRecorder) porque só
// net/http.Server reconhece e recupera o panic(http.ErrAbortHandler) usado
// pelo handler para interromper a conexão.
func TestFinancePaymentExportHTTPLateFailureAbortsConnection(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	owner := cashTestPrincipal(tenantID, userID, "owner")

	fake := &paymentExportHTTPFake{
		lateBody: []byte("\uFEFFid;amount_cents\r\n1;100\r\n"),
		lateErr:  errors.New("falha simulada após iniciar o CSV"),
	}
	handler := cashTestHandler(fake, cashTestGate{"Bearer owner": owner})
	server := httptest.NewServer(handler)
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/finance/payments/export.csv", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer owner")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("requisição inicial não deveria falhar: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, esperado 200 (o download já começou)", resp.StatusCode)
	}

	body, readErr := io.ReadAll(resp.Body)
	if readErr == nil {
		t.Fatalf("cliente deveria receber erro de leitura; corpo lido sem erro: %q", body)
	}
	if !fake.called {
		t.Fatal("exportação não foi chamada")
	}
}
