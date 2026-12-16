package auth

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

// FinanceCompanyScope é o escopo financeiro efetivo resolvido por requisição
// (#261, FIN-UI-02). Global = todas as empresas do tenant; caso contrário, a
// lista explícita de CNPJs. Lista vazia com Global=false é fail-closed.
type FinanceCompanyScope struct {
	Global     bool
	CompanyIDs []uuid.UUID
}

// Allows informa se a empresa está no escopo efetivo.
func (s FinanceCompanyScope) Allows(companyID uuid.UUID) bool {
	if s.Global {
		return true
	}
	if companyID == uuid.Nil {
		return false
	}
	for _, allowed := range s.CompanyIDs {
		if allowed == companyID {
			return true
		}
	}
	return false
}

// FinanceScopeResolver lê o escopo financeiro persistido do ator uma vez por
// requisição. Implementado por identity.Repository; o Financeiro só consome o
// contrato, sem ler tabelas de identity.
type FinanceScopeResolver interface {
	ResolveFinanceCompanyScope(ctx context.Context, tenantID, userID uuid.UUID) (FinanceCompanyScope, error)
}

type financeScopeContextKey struct{}

// WithFinanceScope fixa o escopo resolvido no contexto da requisição.
func WithFinanceScope(ctx context.Context, scope FinanceCompanyScope) context.Context {
	return context.WithValue(ctx, financeScopeContextKey{}, scope)
}

// FinanceScopeFromContext devolve o escopo resolvido nesta requisição. A
// ausência é tratada pelo chamador (o wiring de produção sempre resolve).
func FinanceScopeFromContext(ctx context.Context) (FinanceCompanyScope, bool) {
	scope, ok := ctx.Value(financeScopeContextKey{}).(FinanceCompanyScope)
	return scope, ok
}

// RequireFinanceScope resolve o escopo financeiro do principal uma vez por
// requisição, nega a sessão cuja empresa ativa está fora do escopo restrito
// (403 FINANCE_SCOPE_DENIED) e disponibiliza o escopo ao Financeiro no
// contexto. Deve rodar depois da autenticação/tenant e antes do handler.
func RequireFinanceScope(resolver FinanceScopeResolver) func(http.Handler) http.Handler {
	return financeScopeMiddleware(resolver, true)
}

// ResolveFinanceScopeForTarget resolve o escopo sem exigir que a empresa
// ativa pertença a ele. A rota deve autorizar explicitamente o alvo.
func ResolveFinanceScopeForTarget(resolver FinanceScopeResolver) func(http.Handler) http.Handler {
	return financeScopeMiddleware(resolver, false)
}

func financeScopeMiddleware(resolver FinanceScopeResolver, requireActive bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, err := PrincipalFromContext(r.Context())
			if err != nil {
				writeAuthError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado")
				return
			}
			if resolver == nil {
				writeAuthError(w, r, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE", "escopo financeiro indisponível")
				return
			}
			scope, err := resolver.ResolveFinanceCompanyScope(r.Context(), principal.TenantID, principal.UserID)
			if err != nil {
				writeAuthError(w, r, http.StatusServiceUnavailable, "FINANCE_SCOPE_UNAVAILABLE", "escopo financeiro indisponível")
				return
			}
			if requireActive && !scope.Allows(principal.CompanyID) {
				writeAuthError(w, r, http.StatusForbidden, "FINANCE_SCOPE_DENIED",
					"a empresa ativa da sessão está fora do escopo financeiro do usuário")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithFinanceScope(r.Context(), scope)))
		})
	}
}
