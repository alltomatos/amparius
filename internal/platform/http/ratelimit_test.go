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

// AllowsEffectiveWithoutCompany implementa auth.TenantWideEffectiveGate para
// que rotas AllowWithoutCompany (#260-A2) autorizem a sessão restrita (sem
// empresa) nos testes de rate-limit, igual ao *auth.Service real faria.
func (multiUserGate) AllowsEffectiveWithoutCompany(context.Context, auth.Principal, auth.Permission) (auth.EffectivePermission, error) {
	return auth.EffectivePermission{Allowed: true, RecordScope: auth.RecordScopeAll}, nil
}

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

// restrictedPrincipalFor devolve um Principal de sessão restrita (#260-A2):
// CompanyID vazio, igual ao emitido para quem ainda não tem empresa
// cadastrada no tenant.
func restrictedPrincipalFor(tenantID, userID uuid.UUID) auth.Principal {
	return auth.Principal{
		Issuer: "https://issuer.test", Subject: userID.String(),
		TenantID: tenantID, CompanyID: uuid.Nil, UserID: userID, MFAAuthenticated: true,
	}
}

// newAllowWithoutCompanyTestServer registra uma rota de configuração
// (AllowWithoutCompany, #260-A2) com o rate-limit geral ligado — reproduz o
// caminho real de GET /v1/identity/company e POST /v1/identity/companies.
func newAllowWithoutCompanyTestServer(t *testing.T, gate multiUserGate) *Server {
	t.Helper()
	noopHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Authenticator: gate,
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute,
			ReadPerTenantUser: 100, WritePerTenantUser: 100, ReadPerIP: 100, WritePerIP: 100,
		},
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern:             "GET /v1/identity/company",
			Permission:          auth.PermissionIdentityCompanyRead,
			Handler:             noopHandler,
			AllowWithoutCompany: true,
		}},
	})
}

// TestRateLimitSessaoRestritaAcessaRotaDeConfiguracaoComLimitadorLigado
// reproduz o bug relatado no smoke de hml: com o rate-limit geral ligado,
// uma sessão restrita (sem empresa, #260-A2) recebia 503
// AUTHENTICATION_UNAVAILABLE em vez de 200 ao acessar uma rota de
// configuração como GET /v1/identity/company, porque wrapPostAuth chamava
// auth.PrincipalFromContext (exige empresa) em vez da variante que aceita
// sessão restrita.
func TestRateLimitSessaoRestritaAcessaRotaDeConfiguracaoComLimitadorLigado(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newAllowWithoutCompanyTestServer(t, multiUserGate{byToken: map[string]auth.Principal{
		"Bearer t1": restrictedPrincipalFor(tenant, user),
	}})

	req := httptest.NewRequest(http.MethodGet, "/v1/identity/company", nil)
	req.Header.Set("Authorization", "Bearer t1")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("sessão restrita em rota de configuração com limitador ligado = %d, quer 200 (corpo: %s)", rec.Code, rec.Body.String())
	}
}

// TestRateLimitSessaoNormalContinuaAcessandoRotaDeConfiguracao prova que a
// correção não regride o caminho já funcional: sessão com empresa (normal)
// continua acessando a mesma rota de configuração com o limitador ligado.
func TestRateLimitSessaoNormalContinuaAcessandoRotaDeConfiguracao(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	srv := newAllowWithoutCompanyTestServer(t, multiUserGate{byToken: map[string]auth.Principal{
		"Bearer t1": principalFor(tenant, user),
	}})

	req := httptest.NewRequest(http.MethodGet, "/v1/identity/company", nil)
	req.Header.Set("Authorization", "Bearer t1")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("sessão normal em rota de configuração com limitador ligado = %d, quer 200 (corpo: %s)", rec.Code, rec.Body.String())
	}
}

// TestRateLimitSessaoRestritaAindaRespeitaCotaDeTenantUsuario prova que a
// correção não abre uma classe isenta: a sessão restrita continua sujeita à
// mesma cota tenant+usuário (chave sem empresa), e o estouro de uma sessão
// restrita não afeta outro usuário do mesmo tenant.
func TestRateLimitSessaoRestritaAindaRespeitaCotaDeTenantUsuario(t *testing.T) {
	tenant, userA, userB := uuid.New(), uuid.New(), uuid.New()
	noopHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Authenticator: multiUserGate{byToken: map[string]auth.Principal{
			"Bearer a": restrictedPrincipalFor(tenant, userA),
			"Bearer b": restrictedPrincipalFor(tenant, userB),
		}},
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute,
			ReadPerTenantUser: 1, WritePerTenantUser: 1, ReadPerIP: 100, WritePerIP: 100,
		},
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern:             "GET /v1/identity/company",
			Permission:          auth.PermissionIdentityCompanyRead,
			Handler:             noopHandler,
			AllowWithoutCompany: true,
		}},
	})

	reqFor := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/identity/company", nil)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := reqFor("Bearer a"); rec.Code != http.StatusOK {
		t.Fatalf("sessão restrita A, 1ª = %d, quer 200", rec.Code)
	}
	if rec := reqFor("Bearer a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("sessão restrita A, 2ª = %d, quer 429 (cota ainda se aplica)", rec.Code)
	}
	if rec := reqFor("Bearer b"); rec.Code != http.StatusOK {
		t.Fatalf("sessão restrita B não deveria ser afetada pelo estouro de A, status = %d", rec.Code)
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

// platformGateByToken autentica /admin/v1/* por token fixo, devolvendo um
// PlatformPrincipal por usuário — usado para provar que a cota de
// /admin/v1/* é própria (por usuário de plataforma), nunca a de
// tenant+usuário.
type platformGateByToken struct {
	byToken map[string]auth.PlatformPrincipal
}

func (g platformGateByToken) Authenticate(_ context.Context, authorization string) (auth.PlatformPrincipal, error) {
	principal, ok := g.byToken[authorization]
	if !ok {
		return auth.PlatformPrincipal{}, auth.ErrInvalidBearer
	}
	return principal, nil
}

func (platformGateByToken) Allows(auth.PlatformPrincipal, auth.Permission) bool { return true }

func platformPrincipalFor(userID uuid.UUID) auth.PlatformPrincipal {
	return auth.PlatformPrincipal{Issuer: "https://platform.test", Subject: userID.String(), UserID: userID, Roles: []string{auth.RolePlatformAdmin}}
}

func TestRateLimitAdminV1TemCotaPropriaPorUsuarioDePlataforma(t *testing.T) {
	userA, userB := uuid.New(), uuid.New()
	noopHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		PlatformAuthenticator: platformGateByToken{byToken: map[string]auth.PlatformPrincipal{
			"Bearer a": platformPrincipalFor(userA),
			"Bearer b": platformPrincipalFor(userB),
		}},
		PlatformRoutes: []PlatformRoute{{
			Pattern: "GET /admin/v1/ratelimit-test", Permission: auth.PermissionPlatformRead, Handler: noopHandler,
		}},
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute,
			ReadPerPlatformUser: 1, WritePerPlatformUser: 1,
			ReadPerIP: 100, WritePerIP: 100,
			// Zerados de propósito: provam que /admin/v1/* não usa a cota de
			// tenant+usuário, só a de usuário de plataforma.
			ReadPerTenantUser: 0, WritePerTenantUser: 0,
		},
	})

	reqFor := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/admin/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := reqFor("Bearer a"); rec.Code != http.StatusOK {
		t.Fatalf("usuário de plataforma A, 1ª = %d, quer 200", rec.Code)
	}
	if rec := reqFor("Bearer a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("usuário de plataforma A, 2ª = %d, quer 429 (estourou a cota própria)", rec.Code)
	}
	// Usuário de plataforma B tem cota independente.
	if rec := reqFor("Bearer b"); rec.Code != http.StatusOK {
		t.Fatalf("usuário de plataforma B não deveria ser afetado pelo estouro de A, status = %d", rec.Code)
	}
}

func TestRateLimitAdminV1PreAutenticacaoPorIP(t *testing.T) {
	noopHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		PlatformAuthenticator: platformGateByToken{},
		PlatformRoutes: []PlatformRoute{{
			Pattern: "GET /admin/v1/ratelimit-test", Permission: auth.PermissionPlatformRead, Handler: noopHandler,
		}},
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute,
			// Sem credencial válida nenhuma (gate vazio): a camada
			// pré-autenticação por IP ainda precisa aplicar antes de a
			// autenticação de plataforma rejeitar, protegendo o custo de
			// validar o bearer mesmo sem token válido.
			ReadPerIP: 1, WritePerIP: 1,
		},
	})

	do := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/admin/v1/ratelimit-test", nil)
		req.Header.Set("Authorization", "Bearer invalido")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := do(); rec.Code != http.StatusUnauthorized {
		t.Fatalf("1ª requisição sem credencial válida = %d, quer 401", rec.Code)
	}
	if rec := do(); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("2ª requisição deveria ser bloqueada pela cota por IP antes da autenticação, status = %d", rec.Code)
	}
}

func TestServerCloseParaVarreduraDeFundoSemVazarGoroutine(t *testing.T) {
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		RateLimit: RateLimitConfig{
			Enabled: true, Window: time.Minute, SweepInterval: time.Millisecond,
			ReadPerIP: 10, WritePerIP: 10, ReadPerTenantUser: 10, WritePerTenantUser: 10,
		},
	})
	time.Sleep(10 * time.Millisecond)
	srv.Close()
	// Chamar Close de novo não deve travar nem panicar.
	srv.Close()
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
