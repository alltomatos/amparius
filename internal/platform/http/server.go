// Package httpserver monta o servidor HTTP do SaaS usando apenas net/http.
package httpserver

import (
	"log/slog"
	"net/http"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/buildinfo"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/alltomatos/amparius/internal/platform/readiness"
)

// Server agrega rotas e middlewares do serviço HTTP.
type Server struct {
	logger      *slog.Logger
	mux         *http.ServeMux
	handler     http.Handler
	readiness   *readiness.Checker
	rateLimiter *apiRateLimiter
}

// Options controla dependências opcionais do servidor HTTP.
type Options struct {
	// Authenticator protege rotas de produção com OIDC, MFA e RBAC. Se uma
	// rota autenticada for registrada sem esta dependência, ela falha fechado.
	Authenticator auth.Gate
	// AuthenticatedRoutes são handlers de produção já prontos para receber o
	// contexto confiável tenant/company composto pelo middleware.
	AuthenticatedRoutes []AuthenticatedRoute
	// SelfServiceRoutes exigem autenticação + MFA + escopo, mas nenhuma
	// Permission de negócio (ex.: logout/revoke da própria sessão).
	SelfServiceRoutes []AuthenticatedRoute
	// PublicRoutes não exigem autenticação (ex.: login, refresh, conclusão de
	// bootstrap/recuperação). O handler é responsável por toda validação.
	PublicRoutes []PublicRoute
	// PlatformAuthenticator protege `/admin/v1/*` (ADR 0040) com OIDC + MFA +
	// `platform_admin`. Sem ele, as rotas de plataforma respondem 503.
	PlatformAuthenticator auth.PlatformGate
	// PlatformRoutes são as rotas `/admin/v1/*`, separadas das rotas de tenant.
	PlatformRoutes []PlatformRoute
	// RateLimit configura o rate-limit geral de /v1/* (ADR 0060), aplicado a
	// AuthenticatedRoutes e SelfServiceRoutes. Zero value (Enabled: false)
	// nunca bloqueia nada. /v1/auth/* (PublicRoutes) já tem seu próprio
	// rate-limit de login (ADR 0048) e não é afetado por este campo.
	RateLimit RateLimitConfig
	// DevelopmentMode habilita rotas explicitamente marcadas como dev-only.
	DevelopmentMode bool
	// DevelopmentOnboarding é o handler de POST /_dev/onboarding.
	DevelopmentOnboarding http.Handler
	// DevelopmentParties é o handler de POST /_dev/parties e GET /_dev/parties/{id}.
	DevelopmentParties http.Handler
	// DevelopmentDeceased é o handler de POST /_dev/deceased e GET /_dev/deceased/{id}.
	DevelopmentDeceased http.Handler
	// DevelopmentFamilyLinks é o handler de POST /_dev/family-links e
	// GET /_dev/family-links/{id}.
	DevelopmentFamilyLinks http.Handler
	// DevelopmentLegalEntities é o handler dev-only de pessoa jurídica,
	// representante, contatos e endereços (prévia de homologação da issue #78):
	// /_dev/legal-entities, /_dev/legal-entities/{id},
	// /_dev/legal-entities/{id}/representatives, /_dev/parties/{id}/contacts e
	// /_dev/parties/{id}/addresses.
	DevelopmentLegalEntities http.Handler
	// DevelopmentCatalog é o handler das rotas dev-only de catálogo:
	// itens, listas de preços e preços.
	DevelopmentCatalog http.Handler
	// DevelopmentFinance é o handler da jornada financeira mínima dev-only.
	DevelopmentFinance http.Handler
	// DevelopmentFuneral é o handler da superfície mínima do módulo opcional.
	DevelopmentFuneral http.Handler
	// Readiness agrega as sondas de dependências obrigatórias.
	Readiness *readiness.Checker
	// Metrics, quando presente, recebe o histograma de duração por rota
	// (amparius_http_request_duration_seconds) e as métricas dos módulos.
	Metrics *observability.Metrics
}

// AuthenticatedRoute associa uma rota a uma permissão RBAC. PermissionFunc,
// quando presente, resolve a permissão depois da autenticação (ex.: decisão de
// aprovação por `kind`, ADR 0058 §8) e tem precedência sobre Permission.
type AuthenticatedRoute struct {
	Pattern        string
	Permission     auth.Permission
	PermissionFunc auth.PermissionResolver
	// AuthorizeInHandler keeps session checks and delegates target authorization.
	AuthorizeInHandler bool
	Handler            http.Handler
	// AllowWithoutCompany marca a rota de configuração permitida na sessão
	// restrita do estado "sem empresa" (#260-A2). Toda rota sem esta marca é
	// operacional: a sessão sem empresa recebe 409 TENANT_COMPANY_NOT_REGISTERED.
	AllowWithoutCompany bool
}

// PlatformRoute associa uma rota `/admin/v1/*` a uma permissão de plataforma.
type PlatformRoute struct {
	Pattern    string
	Permission auth.Permission
	Handler    http.Handler
}

// PublicRoute é uma rota sem middleware de autenticação.
type PublicRoute struct {
	Pattern string
	Handler http.Handler
}

// New constrói o servidor com as dependências injetadas.
func New(logger *slog.Logger, options ...Options) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		logger: logger,
		mux:    http.NewServeMux(),
	}
	var opts Options
	if len(options) > 0 {
		opts = options[0]
	}
	s.readiness = opts.Readiness
	s.routes(opts)
	s.handler = chain(
		s.mux,
		requestID,
		accessLog(logger, opts.Metrics),
		recoverer(logger, opts.Metrics),
	)
	return s
}

// Handler devolve o http.Handler completo (rotas + middlewares).
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Close para a varredura de fundo do rate-limit geral (ADR 0060 adendo),
// sem deixar goroutine vazando. O chamador (cmd/api) deve incluí-la no
// desligamento gracioso, junto das demais dependências fechadas em
// closeAll. Nil-safe; seguro de chamar mais de uma vez.
func (s *Server) Close() {
	if s == nil {
		return
	}
	s.rateLimiter.Close()
}

func (s *Server) routes(options Options) {
	s.mux.Handle("GET /healthz", observeRoute(http.HandlerFunc(s.handleHealthz)))
	s.mux.Handle("GET /readyz", observeRoute(http.HandlerFunc(s.handleReadyz)))
	s.mux.Handle("GET /version", observeRoute(http.HandlerFunc(s.handleVersion)))
	// Fallback de /v1/auth/*: sem o emissor próprio de tenant configurado (ou
	// com ele parcialmente indisponível, ver buildTenantAuthentication em
	// cmd/api), nenhuma PublicRoute/SelfServiceRoute específica é registrada
	// e esta rota menos específica responde 503 em vez do 404 padrão do mux —
	// nunca um "rota inexistente" quando o motivo real é autenticação fora do
	// ar (correção #3 do parecer do Analista sobre AUTH-01B). Uma rota exata
	// com método (ex.: "POST /v1/auth/login") sempre tem precedência sobre
	// esta quando registrada.
	s.mux.Handle("/v1/auth/", observeRoute(http.HandlerFunc(s.handleAuthUnavailable)))
	rateLimiter := newAPIRateLimiter(options.RateLimit)
	s.rateLimiter = rateLimiter
	for _, route := range options.AuthenticatedRoutes {
		if route.Pattern == "" || route.Handler == nil {
			continue
		}
		if route.AllowWithoutCompany {
			handler := auth.RequireConfiguration(options.Authenticator, route.Permission, s.logger)(rateLimiter.wrapPostAuth(observeRoute(route.Handler)))
			s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
			continue
		}
		if route.AuthorizeInHandler {
			handler := auth.RequireAuthenticated(options.Authenticator, s.logger)(rateLimiter.wrapPostAuth(observeRoute(route.Handler)))
			s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
			continue
		}
		if route.PermissionFunc != nil {
			handler := auth.RequireResolved(options.Authenticator, route.PermissionFunc, s.logger)(rateLimiter.wrapPostAuth(observeRoute(route.Handler)))
			s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
			continue
		}
		handler := auth.Require(options.Authenticator, route.Permission, s.logger)(rateLimiter.wrapPostAuth(observeRoute(route.Handler)))
		s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
	}
	for _, route := range options.SelfServiceRoutes {
		if route.Pattern == "" || route.Handler == nil {
			continue
		}
		require := auth.RequireAuthenticated
		if route.AllowWithoutCompany {
			require = auth.RequireAuthenticatedWithoutCompany
		}
		handler := require(options.Authenticator, s.logger)(rateLimiter.wrapPostAuth(observeRoute(route.Handler)))
		s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
	}
	for _, route := range options.PublicRoutes {
		if route.Pattern == "" || route.Handler == nil {
			continue
		}
		s.mux.Handle(route.Pattern, observeRoute(route.Handler))
	}
	for _, route := range options.PlatformRoutes {
		if route.Pattern == "" || route.Handler == nil {
			continue
		}
		// /admin/v1/* é autenticada (OIDC + MFA + platform_admin, ADR 0040) e
		// passa pelas duas camadas do rate-limit geral (ADR 0060 adendo):
		// pré-autenticação por IP, igual às demais rotas, e pós-autenticação
		// com cota própria por usuário de plataforma (wrapPlatform), nunca
		// misturada com a cota de tenant+usuário.
		handler := auth.RequirePlatform(options.PlatformAuthenticator, route.Permission, s.logger)(rateLimiter.wrapPlatform(observeRoute(route.Handler)))
		s.mux.Handle(route.Pattern, rateLimiter.wrapPreAuth(handler))
	}
	if options.DevelopmentMode && options.DevelopmentOnboarding != nil {
		s.mux.Handle("/_dev/onboarding", options.DevelopmentOnboarding)
	}
	if options.DevelopmentMode && options.DevelopmentParties != nil {
		s.mux.Handle("/_dev/parties", options.DevelopmentParties)
		s.mux.Handle("/_dev/parties/{id}", options.DevelopmentParties)
	}
	if options.DevelopmentMode && options.DevelopmentDeceased != nil {
		s.mux.Handle("/_dev/deceased", options.DevelopmentDeceased)
		s.mux.Handle("/_dev/deceased/{id}", options.DevelopmentDeceased)
	}
	if options.DevelopmentMode && options.DevelopmentFamilyLinks != nil {
		s.mux.Handle("/_dev/family-links", options.DevelopmentFamilyLinks)
		s.mux.Handle("/_dev/family-links/{id}", options.DevelopmentFamilyLinks)
	}
	if options.DevelopmentMode && options.DevelopmentLegalEntities != nil {
		s.mux.Handle("/_dev/legal-entities", options.DevelopmentLegalEntities)
		s.mux.Handle("/_dev/legal-entities/{id}", options.DevelopmentLegalEntities)
		s.mux.Handle("/_dev/legal-entities/{id}/representatives", options.DevelopmentLegalEntities)
		s.mux.Handle("/_dev/parties/{id}/contacts", options.DevelopmentLegalEntities)
		s.mux.Handle("/_dev/parties/{id}/addresses", options.DevelopmentLegalEntities)
	}
	if options.DevelopmentMode && options.DevelopmentCatalog != nil {
		s.mux.Handle("/_dev/catalog/items", options.DevelopmentCatalog)
		s.mux.Handle("/_dev/catalog/items/{id}", options.DevelopmentCatalog)
		s.mux.Handle("/_dev/catalog/price-lists", options.DevelopmentCatalog)
		s.mux.Handle("/_dev/catalog/price-lists/{id}", options.DevelopmentCatalog)
		s.mux.Handle("/_dev/catalog/prices", options.DevelopmentCatalog)
		s.mux.Handle("/_dev/catalog/prices/{id}", options.DevelopmentCatalog)
	}
	if options.DevelopmentMode && options.DevelopmentFinance != nil {
		for _, pattern := range []string{
			"/_dev/finance/accounts",
			"/_dev/finance/accounts/{id}",
			"/_dev/finance/titles",
			"/_dev/finance/titles/{id}",
			"/_dev/finance/titles/{id}/installments",
			"/_dev/finance/installments",
			"/_dev/finance/installments/{id}",
			"/_dev/finance/payments",
			"/_dev/finance/cash-sessions",
			"/_dev/finance/cash-sessions/{id}",
			"/_dev/finance/cash-movements",
			"/_dev/finance/ledger-entries",
		} {
			s.mux.Handle(pattern, options.DevelopmentFinance)
		}
	}
	if options.DevelopmentMode && options.DevelopmentFuneral != nil {
		s.mux.Handle("/_dev/funeral/access", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts/{id}", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts/{id}/status", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts/{id}/service-orders", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts/{id}/journey", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/service-orders/{id}", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/service-orders/{id}/complete", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/service-orders/{id}/status", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/locations", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/resources", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/schedules", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/schedules/{id}", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/schedules/{id}/cancel", options.DevelopmentFuneral)
		s.mux.Handle("/_dev/funeral/contracts/{id}/schedules", options.DevelopmentFuneral)
	}
}

// handleAuthUnavailable é o fallback de /v1/auth/* quando nenhuma rota mais
// específica foi registrada (ver routes()).
func (s *Server) handleAuthUnavailable(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"code":    "AUTHENTICATION_UNAVAILABLE",
		"message": "autenticação indisponível",
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

// handleHealthz é o liveness probe: processo vivo responde 200.
// handleVersion devolve só o commit do build (buildinfo.Commit), sem segredo
// nem dado de tenant. Não é exposto pela borda (Caddy tem allowlist): a sonda
// do corte consulta a porta local da API.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"commit": buildinfo.Commit})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz executa probes reais e retorna 503 enquanto alguma dependência
// obrigatória estiver indisponível.
func (s *Server) handleReadyz(w http.ResponseWriter, request *http.Request) {
	if s.readiness == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "not_ready",
			"checks": map[string]string{"readiness": "not_configured"},
		})
		return
	}
	report := s.readiness.Check(request.Context())
	status := http.StatusOK
	if !report.Ready {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, report)
}
