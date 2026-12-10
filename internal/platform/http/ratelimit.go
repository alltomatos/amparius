package httpserver

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/clientip"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/alltomatos/amparius/internal/platform/ratelimit"
)

// RateLimitConfig configura o rate-limit geral das rotas autenticadas da API
// (ADR 0060). Todo campo numérico <= 0 desativa o limite correspondente
// (nunca bloqueia essa classe).
//
// Há duas camadas independentes, aplicadas às mesmas rotas:
//
//  1. Pré-autenticação, por IP confiável (ver clientip.TrustedProxies):
//     limita o custo de validar token mesmo quando ele é inválido/ausente.
//  2. Pós-autenticação, por tenant+usuário (token já validado): a cota de um
//     tenant ou usuário nunca é compartilhada com outro.
//
// Leitura (GET/HEAD/OPTIONS) e escrita (demais métodos) têm limites
// separados, com leitura sempre maior ou igual à escrita.
type RateLimitConfig struct {
	Enabled bool
	Window  time.Duration

	Trusted *clientip.TrustedProxies

	ReadPerIP  int
	WritePerIP int

	ReadPerTenantUser  int
	WritePerTenantUser int

	// ReadPerPlatformUser/WritePerPlatformUser aplicam a terceira camada,
	// exclusiva de /admin/v1/* (ADR 0040): chaveada pelo usuário de
	// plataforma (auth.PlatformPrincipal.UserID), nunca pela cota de
	// tenant+usuário acima — um operador de plataforma não compete por cota
	// com os tenants que ele administra. A camada pré-autenticação por IP
	// (ReadPerIP/WritePerIP) continua valendo para /admin/v1/*, reaproveitada
	// da mesma forma que para as rotas de tenant.
	ReadPerPlatformUser  int
	WritePerPlatformUser int

	// MaxKeys limita quantas chaves distintas (IP, tenant+usuário ou usuário
	// de plataforma) cada um dos limitadores mantém em memória
	// simultaneamente. Zero/negativo desativa o teto.
	MaxKeys int
	// SweepInterval é o intervalo da varredura de fundo que libera chaves
	// ociosas (nunca revisitadas por Allow) antes do teto ser atingido.
	// Zero/negativo desativa a varredura de fundo.
	SweepInterval time.Duration
}

// apiRateLimiter aplica RateLimitConfig como dois middlewares (pré e
// pós-autenticação) reaproveitados por toda rota AuthenticatedRoute/
// SelfServiceRoute registrada sob /v1/*.
type apiRateLimiter struct {
	enabled bool

	trusted *clientip.TrustedProxies

	ipRead  *ratelimit.Limiter
	ipWrite *ratelimit.Limiter

	tenantUserRead  *ratelimit.Limiter
	tenantUserWrite *ratelimit.Limiter

	// platformRead/platformWrite aplicam a cota própria de /admin/v1/*
	// (ADR 0040/0060 adendo), chaveada por usuário de plataforma.
	platformRead  *ratelimit.Limiter
	platformWrite *ratelimit.Limiter

	// stopSweep encerra a varredura de fundo de todos os limitadores acima.
	// Nunca nil: desativado (cfg.Enabled=false) usa uma função vazia, para
	// que Close seja sempre seguro de chamar.
	stopSweep context.CancelFunc
}

func newAPIRateLimiter(cfg RateLimitConfig) *apiRateLimiter {
	if !cfg.Enabled {
		return &apiRateLimiter{enabled: false, stopSweep: func() {}}
	}
	l := &apiRateLimiter{
		enabled:         true,
		trusted:         cfg.Trusted,
		ipRead:          ratelimit.NewLimiterWithCap(cfg.Window, cfg.ReadPerIP, cfg.MaxKeys),
		ipWrite:         ratelimit.NewLimiterWithCap(cfg.Window, cfg.WritePerIP, cfg.MaxKeys),
		tenantUserRead:  ratelimit.NewLimiterWithCap(cfg.Window, cfg.ReadPerTenantUser, cfg.MaxKeys),
		tenantUserWrite: ratelimit.NewLimiterWithCap(cfg.Window, cfg.WritePerTenantUser, cfg.MaxKeys),
		platformRead:    ratelimit.NewLimiterWithCap(cfg.Window, cfg.ReadPerPlatformUser, cfg.MaxKeys),
		platformWrite:   ratelimit.NewLimiterWithCap(cfg.Window, cfg.WritePerPlatformUser, cfg.MaxKeys),
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.stopSweep = cancel
	for _, lim := range []*ratelimit.Limiter{
		l.ipRead, l.ipWrite,
		l.tenantUserRead, l.tenantUserWrite,
		l.platformRead, l.platformWrite,
	} {
		lim.StartSweep(ctx, cfg.SweepInterval)
	}
	return l
}

// Close para a varredura de fundo de todos os limitadores desta instância,
// sem deixar goroutine vazando. Nil-safe; seguro de chamar mais de uma vez.
func (l *apiRateLimiter) Close() {
	if l == nil || l.stopSweep == nil {
		return
	}
	l.stopSweep()
}

// isWriteMethod separa a classe de limite: GET/HEAD/OPTIONS são leitura,
// qualquer outro método (POST/PUT/PATCH/DELETE) é escrita. Um replay
// idempotente de POST (mesma Idempotency-Key) continua sendo contado como
// escrita normalmente — o rate-limit geral não conhece idempotência, essa é
// uma preocupação do caso de uso, não do transporte.
func isWriteMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// wrapPreAuth limita por IP confiável, antes de qualquer validação de token.
// Protege o custo de autenticar (OIDC/JWT) de um cliente que nem chega a ter
// um token válido. Nil-safe: um *apiRateLimiter desativado devolve next.
func (l *apiRateLimiter) wrapPreAuth(next http.Handler) http.Handler {
	if l == nil || !l.enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lim := l.ipRead
		if isWriteMethod(r.Method) {
			lim = l.ipWrite
		}
		ip := clientip.From(r, l.trusted)
		res := lim.Allow(ip)
		writeRateLimitHeaders(w, res)
		if !res.Allowed {
			writeRateLimited(w, r, res)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// wrapPostAuth limita por tenant+usuário. Só é seguro chamar depois que o
// middleware de autenticação já colocou tenant e principal no contexto
// (auth.Require/RequireAuthenticated) — exige isso explicitamente em vez de
// cair silenciosamente em um fallback global, para nunca misturar a cota de
// requisições sem tenant resolvido com a de outro tenant.
//
// Usa PrincipalFromContextAllowRestricted (não PrincipalFromContext) porque
// as rotas de configuração marcadas AllowWithoutCompany (#260-A2) autenticam
// uma sessão restrita sem empresa: a chave usada aqui é só tenant+usuário,
// nunca a empresa, então aceitar o principal restrito não amplia o que a
// sessão pode acessar — isso já foi decidido por RequireConfiguration/
// RequireAuthenticatedWithoutCompany antes deste middleware rodar.
func (l *apiRateLimiter) wrapPostAuth(next http.Handler) http.Handler {
	if l == nil || !l.enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tenantID, err := db.TenantFromContext(ctx)
		if err != nil {
			// Não deveria ocorrer: wrapPostAuth só é usado depois de
			// auth.Require/RequireAuthenticated. Fail-closed em vez de
			// aplicar um limite sem chave confiável.
			writeAuthErrorRateLimit(w, r)
			return
		}
		principal, err := auth.PrincipalFromContextAllowRestricted(ctx)
		if err != nil {
			writeAuthErrorRateLimit(w, r)
			return
		}
		lim := l.tenantUserRead
		if isWriteMethod(r.Method) {
			lim = l.tenantUserWrite
		}
		key := tenantID.String() + ":" + principal.UserID.String()
		res := lim.Allow(key)
		writeRateLimitHeaders(w, res)
		if !res.Allowed {
			writeRateLimited(w, r, res)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// wrapPlatform limita /admin/v1/* por usuário de plataforma, com cota
// própria (platformRead/platformWrite), nunca a de tenant+usuário. Só é
// seguro chamar depois de auth.RequirePlatform já ter colocado o
// PlatformPrincipal no contexto — exige isso explicitamente em vez de cair
// num fallback global, pela mesma razão de wrapPostAuth.
func (l *apiRateLimiter) wrapPlatform(next http.Handler) http.Handler {
	if l == nil || !l.enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := auth.PlatformPrincipalFromContext(r.Context())
		if err != nil {
			writeAuthErrorRateLimit(w, r)
			return
		}
		lim := l.platformRead
		if isWriteMethod(r.Method) {
			lim = l.platformWrite
		}
		res := lim.Allow(principal.UserID.String())
		writeRateLimitHeaders(w, res)
		if !res.Allowed {
			writeRateLimited(w, r, res)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeRateLimitHeaders(w http.ResponseWriter, res ratelimit.Result) {
	if res.Limit <= 0 {
		return
	}
	// Só expõe a contagem da própria chave do chamador (seu próprio
	// tenant+usuário ou seu próprio IP) — nunca dado de outro tenant.
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
	if res.Remaining >= 0 {
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
	}
}

func writeRateLimited(w http.ResponseWriter, r *http.Request, res ratelimit.Result) {
	retryAfterSeconds := int(res.RetryAfter.Round(time.Second) / time.Second)
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"code":    "RATE_LIMITED",
		"message": "limite de requisições excedido",
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

func writeAuthErrorRateLimit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"code":    "AUTHENTICATION_UNAVAILABLE",
		"message": "autenticação indisponível",
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}
