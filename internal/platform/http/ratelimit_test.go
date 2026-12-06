package httpserver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/clientip"
	"github.com/google/uuid"
)

// multiUserGate autentica por token, devolvendo um Principal por usuário —
// diferente de serverGate (fixo), para provar que o rate-limit por
// tenant+usuário não mistura chaves.
type multiUserGate struct {
	byToken map[string]auth.Principal
}

func (g multiUserGate) Authenticate(_ context.Context, value string) (auth.Principal, error) {
	principal, ok := g.byToken[value]
	if !ok {
		return auth.Principal{}, auth.ErrInvalidBearer
	}
	return principal, nil
}

func (multiUserGate) Allows(auth.Principal, auth.Permission) bool { return true }

func newRateLimitTestServer(t *testing.T, rateLimit RateLimitConfig, gate multiUserGate) *Server {
	t.Helper()
	noopHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Authenticator: gate,
		RateLimit:     rateLimit,
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern:    "GET /v1/ratelimit-test",
			Permission: auth.PermissionIdentityRead,
			Handler:    noopHandler,
		}},
	})
}

func principalFor(tenantID, userID uuid.UUID) auth.Principal {
	return auth.Principal{
		Issuer: "https://issuer.test", Subject: userID.String(),
		TenantID: tenantID, CompanyID: uuid.New(), UserID: userID, MFAAuthenticated: true,
	}
}

func TestRateLimitDentroDoLimiteResponde200(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		ReadPerTenantUser: 3, WritePerTenantUser: 3, ReadPerIP: 100, WritePerIP: 100,
	}, multiUserGate{byToken: map[string]auth.Principal{"Bearer t1": principalFor(tenant, user)}})

	req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
	req.Header.Set("Authorization", "Bearer t1")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status dentro do limite = %d, quer 200", rec.Code)
	}
}

func TestRateLimitAcimaDoLimiteResponde429ComRetryAfter(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		ReadPerTenantUser: 1, WritePerTenantUser: 1, ReadPerIP: 100, WritePerIP: 100,
	}, multiUserGate{byToken: map[string]auth.Principal{"Bearer t1": principalFor(tenant, user)}})

	do := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", "Bearer t1")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := do(); rec.Code != http.StatusOK {
		t.Fatalf("1ª requisição = %d, quer 200", rec.Code)
	}
	rec := do()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("2ª requisição = %d, quer 429", rec.Code)
	}
	if retryAfter := rec.Header().Get("Retry-After"); retryAfter == "" {
		t.Fatal("Retry-After ausente no 429")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type do 429 = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), `"code":"RATE_LIMITED"`) {
		t.Fatalf("corpo do 429 sem code RATE_LIMITED: %s", rec.Body.String())
	}
}

func TestRateLimitDoisTenantsTemCotasIndependentes(t *testing.T) {
	tenantA, userA := uuid.New(), uuid.New()
	tenantB, userB := uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		ReadPerTenantUser: 1, WritePerTenantUser: 1, ReadPerIP: 100, WritePerIP: 100,
	}, multiUserGate{byToken: map[string]auth.Principal{
		"Bearer a": principalFor(tenantA, userA),
		"Bearer b": principalFor(tenantB, userB),
	}})

	reqFor := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := reqFor("Bearer a"); rec.Code != http.StatusOK {
		t.Fatalf("tenant A, 1ª = %d, quer 200", rec.Code)
	}
	if rec := reqFor("Bearer a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("tenant A, 2ª = %d, quer 429 (estourou a cota)", rec.Code)
	}
	// Tenant B não é afetado pelo estouro do tenant A.
	if rec := reqFor("Bearer b"); rec.Code != http.StatusOK {
		t.Fatalf("tenant B não deveria ser afetado pelo estouro de A, status = %d", rec.Code)
	}
}

func TestRateLimitUsuarioANaoAfetaUsuarioB(t *testing.T) {
	tenant, userA, userB := uuid.New(), uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		ReadPerTenantUser: 1, WritePerTenantUser: 1, ReadPerIP: 100, WritePerIP: 100,
	}, multiUserGate{byToken: map[string]auth.Principal{
		"Bearer a": principalFor(tenant, userA),
		"Bearer b": principalFor(tenant, userB),
	}})

	reqFor := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := reqFor("Bearer a"); rec.Code != http.StatusOK {
		t.Fatalf("usuário A, 1ª = %d, quer 200", rec.Code)
	}
	if rec := reqFor("Bearer a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("usuário A, 2ª = %d, quer 429", rec.Code)
	}
	if rec := reqFor("Bearer b"); rec.Code != http.StatusOK {
		t.Fatalf("usuário B não deveria ser afetado pelo estouro de A, status = %d", rec.Code)
	}
}

func TestRateLimitHealthzEIsento(t *testing.T) {
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		ReadPerTenantUser: 0, WritePerTenantUser: 0, ReadPerIP: 0, WritePerIP: 0,
	}, multiUserGate{})

	for i := 0; i < 5; i++ {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("/healthz chamada %d = %d, quer 200 mesmo com limite de IP zerado", i, rec.Code)
		}
	}
}

func TestRateLimitPreAutenticacaoPorIPNaoConfiaEmCabecalhoForjadoSemProxyConfiavel(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{
		Enabled: true, Window: time.Minute,
		// ReadPerIP=1 e sem TrustedProxies configurado: dois IPs forjados
		// via X-Forwarded-For não escapam do limite, porque o IP usado é
		// sempre RemoteAddr.
		ReadPerIP: 1, WritePerIP: 1, ReadPerTenantUser: 100, WritePerTenantUser: 100,
	}, multiUserGate{byToken: map[string]auth.Principal{"Bearer t1": principalFor(tenant, user)}})

	do := func(forgedIP string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", "Bearer t1")
		req.Header.Set("X-Forwarded-For", forgedIP)
		req.RemoteAddr = "203.0.113.9:12345"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := do("198.51.100.1"); rec.Code != http.StatusOK {
		t.Fatalf("1ª requisição = %d, quer 200", rec.Code)
	}
	// Mesmo IP real (RemoteAddr), X-Forwarded-For diferente: sem proxy
	// confiável configurado, o cabeçalho é ignorado e a 2ª requisição ainda
	// conta contra o mesmo RemoteAddr.
	if rec := do("198.51.100.2"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("2ª requisição com X-Forwarded-For forjado deveria continuar bloqueada pelo RemoteAddr real, status = %d", rec.Code)
	}
}

func TestRateLimitReplayDePostNaoRecebeTratamentoEspecial(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	writeHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Authenticator: multiUserGate{byToken: map[string]auth.Principal{"Bearer t1": principalFor(tenant, user)}},
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute,
			WritePerTenantUser: 1, ReadPerTenantUser: 100, ReadPerIP: 100, WritePerIP: 100,
		},
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern: "POST /v1/ratelimit-write-test", Permission: auth.PermissionIdentityRead, Handler: writeHandler,
		}},
	})

	do := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/ratelimit-write-test", nil)
		req.Header.Set("Authorization", "Bearer t1")
		req.Header.Set("Idempotency-Key", "same-key-replayed")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := do(); rec.Code != http.StatusCreated {
		t.Fatalf("1ª escrita = %d, quer 201", rec.Code)
	}
	// Mesma Idempotency-Key no replay: o rate-limit geral não conhece
	// idempotência (é responsabilidade do caso de uso), então o replay
	// ainda consome a cota de escrita e é bloqueado igual a uma escrita nova.
	if rec := do(); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("replay com mesma Idempotency-Key = %d, quer 429 (sem tratamento especial)", rec.Code)
	}
}

func TestRateLimitDesativadoNuncaBloqueia(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newRateLimitTestServer(t, RateLimitConfig{Enabled: false}, multiUserGate{
		byToken: map[string]auth.Principal{"Bearer t1": principalFor(tenant, user)},
	})

	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", "Bearer t1")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("chamada %d com rate-limit desativado = %d, quer 200", i, rec.Code)
		}
	}
}

func TestNewAPIRateLimiterUsaTrustedProxies(t *testing.T) {
	trusted, err := clientip.NewTrustedProxies([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	limiter := newAPIRateLimiter(RateLimitConfig{Enabled: true, Window: time.Minute, Trusted: trusted, ReadPerIP: 1, WritePerIP: 1})
	if limiter.trusted != trusted {
		t.Fatal("TrustedProxies não propagado para o rate-limiter")
	}
}
