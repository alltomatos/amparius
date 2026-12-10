package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

// Gate é a parte mínima consumida pelo middleware HTTP e facilita testes com
// adaptadores reais ou doubles controlados.
type Gate interface {
	Authenticate(context.Context, string) (Principal, error)
	Allows(Principal, Permission) bool
}

// EffectiveGate é implementado opcionalmente pelo Gate real (*Service) para
// habilitar a permissão efetiva por grupos e o record_scope (ADR 0056 §1,
// RBAC-01B). Um double de teste sem este método cai no Gate.Allows estático
// (ADR 0024), preservando os testes de middleware existentes.
type EffectiveGate interface {
	AllowsEffective(ctx context.Context, principal Principal, permission Permission) (EffectivePermission, error)
}

// PermissionVersionGate é implementado opcionalmente pelo Gate real
// (*Service) para habilitar a checagem de `pver` por requisição (ADR 0056
// §3, RBAC-01B). Um double de teste sem este método simplesmente não tem a
// verificação aplicada, preservando os testes de middleware existentes.
type PermissionVersionGate interface {
	CheckPermissionVersion(ctx context.Context, principal Principal) error
	RevokeSessions(ctx context.Context, principal Principal, reason string) error
}

// enforcePermissionVersion aplica a comparação de `pver` quando o gate a
// suporta. Retorna false quando a requisição já foi respondida (mismatch ou
// falha de verificação) e o chamador deve parar.
func enforcePermissionVersion(w http.ResponseWriter, r *http.Request, ctx context.Context, gate Gate, principal Principal, permission Permission, logger *slog.Logger) bool {
	checker, ok := gate.(PermissionVersionGate)
	if !ok {
		return true
	}
	err := checker.CheckPermissionVersion(ctx, principal)
	if err == nil {
		return true
	}
	if errors.Is(err, ErrPermissionVersionMismatch) {
		_ = checker.RevokeSessions(ctx, principal, "permission_version_mismatch")
		logDecision(logger, r, permission, "PERMISSION_VERSION_MISMATCH")
		writeAuthError(w, r, http.StatusForbidden, "PERMISSION_VERSION_MISMATCH", "sessão revogada: permissões alteradas")
		return false
	}
	logDecision(logger, r, permission, "PERMISSION_VERSION_CHECK_FAILED")
	writeAuthError(w, r, http.StatusServiceUnavailable, "PERMISSION_VERSION_CHECK_FAILED", "falha ao verificar versão de permissão")
	return false
}

// PermissionResolver resolve a permissão exigida por uma rota depois da
// autenticação, quando a permissão depende do recurso pedido (ADR 0058 §8:
// a decisão de aprovação exige `finance:approve_payment`,
// `finance:approve_cash` ou `finance:approve_cash_batch` conforme o `kind` do
// pedido). Recebe a requisição e o contexto já com tenant/empresa confiáveis,
// nunca dados do corpo.
type PermissionResolver func(*http.Request, context.Context, Principal) (Permission, error)

// Require protege uma rota com autenticação, MFA, escopo tenant/empresa e uma
// permissão RBAC. O middleware nunca aceita escopo vindo de header ou corpo.
func Require(gate Gate, permission Permission, logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return requireRoute(gate, permission, nil, false, logger)
}

// RequireConfiguration protege uma rota de configuração que também é
// permitida na sessão restrita do estado "sem empresa" (#260-A2): aceita
// principal sem empresa e resolve a permissão apenas com concessões globais
// do tenant. Toda rota operacional continua usando Require/RequireResolved,
// que bloqueiam a sessão sem empresa.
func RequireConfiguration(gate Gate, permission Permission, logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return requireRoute(gate, permission, nil, true, logger)
}

// RequireResolved é Require com permissão resolvida por recurso. A permissão
// só é conhecida após autenticar, por isso o resolver roda com o principal e o
// contexto de tenant/empresa já fixados; erro do resolver falha fechado.
func RequireResolved(gate Gate, resolve PermissionResolver, logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	if resolve == nil {
		return requireRoute(gate, "", nil, false, logger)
	}
	return requireRoute(gate, "", resolve, false, logger)
}

func requireRoute(gate Gate, static Permission, resolve PermissionResolver, allowWithoutCompany bool, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if resolve == nil && static == "" {
				logDecision(logger, r, static, "PERMISSION_DENIED")
				writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
				return
			}
			if gate == nil {
				logDecision(logger, r, static, "unavailable")
				writeAuthError(w, r, http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível")
				return
			}
			permission := static
			principal, err := gate.Authenticate(r.Context(), r.Header.Get("Authorization"))
			if err != nil {
				status, code, message := authenticationError(err)
				logDecision(logger, r, permission, code)
				if status == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", `Bearer realm="amparius"`)
				}
				writeAuthError(w, r, status, code, message)
				return
			}
			// Escopo validado antes de qualquer consulta: sem tenant confiável
			// não há como resolver permissão nem versão. A empresa é opcional
			// só nas rotas de configuração da sessão restrita.
			if principal.Subject == "" || principal.TenantID == uuid.Nil || !principal.MFAAuthenticated {
				logDecision(logger, r, permission, "SCOPE_FORBIDDEN")
				writeAuthError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado")
				return
			}
			if principal.CompanyID == uuid.Nil && !allowWithoutCompany {
				logDecision(logger, r, permission, "TENANT_COMPANY_NOT_REGISTERED")
				writeAuthError(w, r, http.StatusConflict, "TENANT_COMPANY_NOT_REGISTERED",
					tenantCompanyMissingMessage(r.Context(), gate, principal))
				return
			}
			// O resolver de permissão efetiva e o verificador de `pver` leem
			// o banco sob RLS: precisam do tenant já no contexto; a empresa
			// entra quando existe (nunca de header ou corpo do cliente).
			requestCtx := db.WithTenant(r.Context(), principal.TenantID)
			if principal.CompanyID != uuid.Nil {
				requestCtx = db.WithCompany(requestCtx, principal.CompanyID)
			}

			if resolve != nil {
				resolved, resolveErr := resolve(r, requestCtx, principal)
				if resolveErr != nil {
					logDecision(logger, r, "", "PERMISSION_RESOLUTION_FAILED")
					writeAuthError(w, r, http.StatusServiceUnavailable, "PERMISSION_RESOLUTION_FAILED", "falha ao resolver permissão")
					return
				}
				if resolved == "" {
					logDecision(logger, r, "", "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				permission = resolved
			}

			// A versão de permissão (pver) é verificada antes de resolver a
			// permissão efetiva: um token stale deve sempre ser rejeitado
			// como PERMISSION_VERSION_MISMATCH, mesmo quando a perda do
			// último grupo/permissão também tornaria a requisição negada
			// por PERMISSION_DENIED. Checar pver primeiro não abre brecha -
			// a sessão revogada é encerrada de forma incondicional, nunca
			// concede acesso que a checagem de permissão negaria.
			if !enforcePermissionVersion(w, r, requestCtx, gate, principal, permission, logger) {
				return
			}

			recordScope := RecordScopeAll
			if principal.CompanyID == uuid.Nil {
				tenantWide, ok := gate.(TenantWideEffectiveGate)
				if !ok {
					logDecision(logger, r, permission, "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				eff, err := tenantWide.AllowsEffectiveWithoutCompany(requestCtx, principal, permission)
				if err != nil {
					if errors.Is(err, ErrGroupResolutionFailed) {
						logDecision(logger, r, permission, "PERMISSION_RESOLUTION_FAILED")
						writeAuthError(w, r, http.StatusServiceUnavailable, "PERMISSION_RESOLUTION_FAILED", "falha ao resolver permissão")
						return
					}
					if errors.Is(err, ErrRecordScopeUnsupported) {
						logDecision(logger, r, permission, "RECORD_SCOPE_UNSUPPORTED")
						writeAuthError(w, r, http.StatusForbidden, "RECORD_SCOPE_UNSUPPORTED", "escopo de registro não suportado nesta versão")
						return
					}
					logDecision(logger, r, permission, "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				if !eff.Allowed {
					logDecision(logger, r, permission, "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				recordScope = eff.RecordScope
			} else if effective, ok := gate.(EffectiveGate); ok {
				eff, err := effective.AllowsEffective(requestCtx, principal, permission)
				if err != nil {
					if errors.Is(err, ErrGroupResolutionFailed) {
						logDecision(logger, r, permission, "PERMISSION_RESOLUTION_FAILED")
						writeAuthError(w, r, http.StatusServiceUnavailable, "PERMISSION_RESOLUTION_FAILED", "falha ao resolver permissão")
						return
					}
					if errors.Is(err, ErrRecordScopeUnsupported) {
						logDecision(logger, r, permission, "RECORD_SCOPE_UNSUPPORTED")
						writeAuthError(w, r, http.StatusForbidden, "RECORD_SCOPE_UNSUPPORTED", "escopo de registro não suportado nesta versão")
						return
					}
					logDecision(logger, r, permission, "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				if !eff.Allowed {
					logDecision(logger, r, permission, "PERMISSION_DENIED")
					writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
					return
				}
				recordScope = eff.RecordScope
			} else if !gate.Allows(principal, permission) {
				logDecision(logger, r, permission, "PERMISSION_DENIED")
				writeAuthError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente")
				return
			}

			ctx := WithPrincipal(requestCtx, principal)
			ctx = WithRecordScope(ctx, recordScope)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireAuthenticated protege uma rota de autosserviço de sessão
// (logout/revoke) exigindo apenas autenticação + MFA + escopo tenant/empresa,
// sem checar uma Permission de negócio: nenhum papel padrão concede uma
// permissão comum a owner/admin/manager/operator/auditor simultaneamente, e
// gatear o próprio logout por RBAC de negócio seria semanticamente errado.
func RequireAuthenticated(gate Gate, logger *slog.Logger) func(http.Handler) http.Handler {
	return requireAuthenticated(gate, false, logger)
}

// RequireAuthenticatedWithoutCompany é a variante para rotas de autosserviço
// permitidas na sessão restrita (#260-A2): logout, revogação, preferência de
// UI e ajuda. Não exige empresa; segue exigindo tenant, MFA e pver.
func RequireAuthenticatedWithoutCompany(gate Gate, logger *slog.Logger) func(http.Handler) http.Handler {
	return requireAuthenticated(gate, true, logger)
}

func requireAuthenticated(gate Gate, allowWithoutCompany bool, logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if gate == nil {
				logDecision(logger, r, "", "unavailable")
				writeAuthError(w, r, http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível")
				return
			}
			principal, err := gate.Authenticate(r.Context(), r.Header.Get("Authorization"))
			if err != nil {
				status, code, message := authenticationError(err)
				logDecision(logger, r, "", code)
				if status == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", `Bearer realm="amparius"`)
				}
				writeAuthError(w, r, status, code, message)
				return
			}
			if principal.Subject == "" || principal.TenantID == uuid.Nil || !principal.MFAAuthenticated {
				logDecision(logger, r, "", "SCOPE_FORBIDDEN")
				writeAuthError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado")
				return
			}
			if principal.CompanyID == uuid.Nil && !allowWithoutCompany {
				logDecision(logger, r, "", "TENANT_COMPANY_NOT_REGISTERED")
				writeAuthError(w, r, http.StatusConflict, "TENANT_COMPANY_NOT_REGISTERED",
					tenantCompanyMissingMessage(r.Context(), gate, principal))
				return
			}
			requestCtx := db.WithTenant(r.Context(), principal.TenantID)
			if principal.CompanyID != uuid.Nil {
				requestCtx = db.WithCompany(requestCtx, principal.CompanyID)
			}
			if !enforcePermissionVersion(w, r, requestCtx, gate, principal, "", logger) {
				return
			}

			ctx := WithPrincipal(requestCtx, principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// tenantCompanyMissingMessage distingue quem pode configurar (identity.company:write
// global) de quem apenas recebe a orientação de pedir a um administrador —
// mesma mensagem da UI, sem vazar dado de outra empresa.
func tenantCompanyMissingMessage(ctx context.Context, gate Gate, principal Principal) string {
	tenantWide, ok := gate.(TenantWideEffectiveGate)
	if !ok {
		return "A empresa ainda não foi cadastrada. Peça a um administrador para concluir o cadastro."
	}
	ctxTenant := db.WithTenant(ctx, principal.TenantID)
	eff, err := tenantWide.AllowsEffectiveWithoutCompany(ctxTenant, principal, PermissionIdentityCompanyWrite)
	if err == nil && eff.Allowed {
		return "A empresa ainda não foi cadastrada; cadastre em Configurações > Empresa antes de usar este módulo."
	}
	return "A empresa ainda não foi cadastrada. Peça a um administrador para concluir o cadastro."
}

func authenticationError(err error) (int, string, string) {
	switch {
	case errors.Is(err, ErrAuthenticationUnavailable):
		return http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível"
	case errors.Is(err, ErrMFARequired):
		return http.StatusForbidden, "MFA_REQUIRED", "MFA obrigatório"
	case errors.Is(err, ErrScopeForbidden), errors.Is(err, ErrContextConflict):
		return http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado"
	case errors.Is(err, ErrInvalidBearer), errors.Is(err, ErrInvalidOIDCToken), errors.Is(err, ErrInvalidIdentity):
		return http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "credencial inválida"
	default:
		return http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível"
	}
}

func logDecision(logger *slog.Logger, r *http.Request, permission Permission, result string) {
	attrs := []slog.Attr{
		slog.String("event", "auth_decision"),
		slog.String("method", r.Method),
		slog.String("permission", string(permission)),
		slog.String("result", result),
	}
	if requestID := r.Header.Get("X-Request-Id"); requestID != "" {
		attrs = append(attrs, slog.String("request_id", requestID))
	}
	if traceID := observability.TraceIDFromContext(r.Context()); traceID != "" {
		attrs = append(attrs, slog.String("trace_id", traceID))
	}
	logger.LogAttrs(r.Context(), slog.LevelInfo, "auth_decision", attrs...)
}

func writeAuthError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    code,
		"message": message,
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}
