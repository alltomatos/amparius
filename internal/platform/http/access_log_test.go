package httpserver

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

// TestAccessLogRotaTenantEDuracao prova a instrumentação pedida no cartão
// H3NKEMrq: uma linha por requisição com o template da rota (nunca a URL crua
// nem a query string), status, duração e tenant opaco; e o histograma de
// duração por rota/método/status no registry exposto em /metrics.
func TestAccessLogRotaTenantEDuracao(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	tenantID := uuid.New()

	srv := New(logger, Options{
		Metrics: metrics,
		Authenticator: serverGate{principal: auth.Principal{
			Issuer: "https://issuer.test", Subject: "subject-1", TenantID: tenantID,
			CompanyID: uuid.New(), MFAAuthenticated: true,
		}},
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern:    "GET /api/v1/cash-sessions/{id}",
			Permission: auth.PermissionIdentityRead,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
		}},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/cash-sessions/0199-abc?segredo=nao-vazar", nil)
	req.Header.Set("Authorization", "Bearer server-test-token")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	logged := logs.String()
	for _, want := range []string{
		`"route":"GET /api/v1/cash-sessions/{id}"`,
		`"tenant_id":"` + tenantID.String() + `"`,
		`"duration_ms":`,
		`"status":200`,
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log sem %s: %s", want, logged)
		}
	}
	for _, forbidden := range []string{"0199-abc", "segredo", "nao-vazar"} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("log vazou %q: %s", forbidden, logged)
		}
	}

	var exposed bytes.Buffer
	if err := metrics.WritePrometheus(&exposed); err != nil {
		t.Fatal(err)
	}
	prom := exposed.String()
	for _, want := range []string{
		"# TYPE amparius_http_request_duration_seconds histogram",
		`amparius_http_request_duration_seconds_count{method="GET",route="GET /api/v1/cash-sessions/{id}",status="200"} 1`,
	} {
		if !strings.Contains(prom, want) {
			t.Fatalf("métrica ausente %s: %s", want, prom)
		}
	}
}

// TestAccessLogSemTenantEmRotaPublica garante que rota pública continua sendo
// registrada com template e sem tenant, sem inventar tenant vazio com PII.
func TestAccessLogSemTenantEmRotaPublica(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	srv := New(logger, Options{
		Metrics: observability.NewMetrics(),
		PublicRoutes: []PublicRoute{{
			Pattern: "POST /v1/auth/login",
			Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}),
		}},
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	srv.Handler().ServeHTTP(httptest.NewRecorder(), req)

	logged := logs.String()
	if !strings.Contains(logged, `"route":"POST /v1/auth/login"`) {
		t.Fatalf("rota pública sem template no log: %s", logged)
	}
	if !strings.Contains(logged, `"tenant_id":""`) {
		t.Fatalf("rota pública deveria registrar tenant vazio: %s", logged)
	}
}
