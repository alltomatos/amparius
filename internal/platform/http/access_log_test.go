package httpserver

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

// denyGate autentica o portador e nega qualquer permissão de negócio (403).
type denyGate struct{ principal auth.Principal }

func (g denyGate) Authenticate(context.Context, string) (auth.Principal, error) {
	return g.principal, nil
}

func (denyGate) Allows(auth.Principal, auth.Permission) bool { return false }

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

// TestAccessLogRotaEmRecusasAntecipadas prova que a recusa anterior ao handler
// (401 de autenticação, 403 de permissão, 429 de limite e rota dev-only) também
// registra o template da rota, e não "unmatched": o template é lido de
// Request.Pattern depois do despacho do ServeMux. O status de cada resposta é o
// mesmo que a barreira já devolvia.
func TestAccessLogRotaEmRecusasAntecipadas(t *testing.T) {
	const pattern = "GET /v1/finance/cash-sessions/{id}"
	tenantID := uuid.New()

	t.Run("401 sem portador válido", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		srv := New(logger, Options{
			Metrics: observability.NewMetrics(),
			Authenticator: serverGate{principal: auth.Principal{
				Issuer: "https://issuer.test", Subject: "subject-1", TenantID: tenantID,
				CompanyID: uuid.New(), MFAAuthenticated: true,
			}},
			AuthenticatedRoutes: []AuthenticatedRoute{{
				Pattern: pattern, Permission: auth.PermissionIdentityRead,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
			}},
		})
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/cash-sessions/abc", nil)
		req.Header.Set("Authorization", "Bearer token-errado")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, quer 401", rec.Code)
		}
		assertLogRota(t, logs.String(), pattern, "")
	})

	t.Run("403 de permissão", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		srv := New(logger, Options{
			Metrics: observability.NewMetrics(),
			Authenticator: denyGate{principal: auth.Principal{
				Issuer: "https://issuer.test", Subject: "subject-1", TenantID: tenantID,
				CompanyID: uuid.New(), MFAAuthenticated: true,
			}},
			AuthenticatedRoutes: []AuthenticatedRoute{{
				Pattern: pattern, Permission: auth.PermissionIdentityRead,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
			}},
		})
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/cash-sessions/abc", nil)
		req.Header.Set("Authorization", "Bearer qualquer")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, quer 403", rec.Code)
		}
		assertLogRota(t, logs.String(), pattern, "")
	})

	t.Run("429 do limite por usuário", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		srv := New(logger, Options{
			Metrics: observability.NewMetrics(),
			Authenticator: serverGate{principal: auth.Principal{
				Issuer: "https://issuer.test", Subject: "subject-1", TenantID: tenantID,
				CompanyID: uuid.New(), MFAAuthenticated: true,
			}},
			RateLimit: RateLimitConfig{
				Enabled: true, Window: time.Minute,
				ReadPerTenantUser: 1, WritePerTenantUser: 100, ReadPerIP: 100, WritePerIP: 100,
			},
			AuthenticatedRoutes: []AuthenticatedRoute{{
				Pattern: pattern, Permission: auth.PermissionIdentityRead,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
			}},
		})
		do := func() *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, "/v1/finance/cash-sessions/abc", nil)
			req.Header.Set("Authorization", "Bearer server-test-token")
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			return rec
		}
		if first := do(); first.Code != http.StatusOK {
			t.Fatalf("primeira requisição = %d, quer 200", first.Code)
		}
		second := do()
		if second.Code != http.StatusTooManyRequests {
			t.Fatalf("segunda requisição = %d, quer 429", second.Code)
		}
		assertLogRota(t, logs.String(), pattern, `"status":429`)
	})

	t.Run("204 de rota dev-only", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		srv := New(logger, Options{
			Metrics:               observability.NewMetrics(),
			DevelopmentMode:       true,
			DevelopmentOnboarding: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		})
		req := httptest.NewRequest(http.MethodPost, "/_dev/onboarding", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, quer 204", rec.Code)
		}
		assertLogRota(t, logs.String(), "/_dev/onboarding", `"status":204`)
	})
}

func assertLogRota(t *testing.T, logged, pattern, extra string) {
	t.Helper()
	if !strings.Contains(logged, `"route":"`+pattern+`"`) {
		t.Fatalf("log sem o template %q: %s", pattern, logged)
	}
	if strings.Contains(logged, `"route":"unmatched"`) {
		t.Fatalf("rota casada registrada como unmatched: %s", logged)
	}
	if extra != "" && !strings.Contains(logged, extra) {
		t.Fatalf("log sem %s: %s", extra, logged)
	}
}

// TestMetricMethodCardinalidade prova que métodos HTTP arbitrários em rota
// inexistente compartilham a mesma série (method="OTHER"), em vez de criar uma
// série por método inventado.
func TestMetricMethodCardinalidade(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	srv := New(logger, Options{Metrics: metrics})

	for _, method := range []string{"BREW", "PROPFIND", "BREW"} {
		req := httptest.NewRequest(method, "/rota-inexistente", nil)
		srv.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}

	var exposed bytes.Buffer
	if err := metrics.WritePrometheus(&exposed); err != nil {
		t.Fatal(err)
	}
	prom := exposed.String()
	if !strings.Contains(prom, `amparius_http_request_duration_seconds_count{method="OTHER",route="unmatched",status="404"} 3`) {
		t.Fatalf("métodos desconhecidos deveriam dividir a série OTHER: %s", prom)
	}
	for _, forbidden := range []string{`method="BREW"`, `method="PROPFIND"`} {
		if strings.Contains(prom, forbidden) {
			t.Fatalf("método arbitrário criou série própria (%s): %s", forbidden, prom)
		}
	}
}
