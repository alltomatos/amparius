package finance_test

import (
	"context"
	"net/http"

	"github.com/alltomatos/amparius/internal/modules/finance"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// testFinanceScope injeta um escopo global explícito nos testes que chamam o
// repositório ou montam as rotas diretamente, sem passar pelo middleware de
// produção (#261). É um marcador de wiring de teste: não existe em build de
// produção e não pode vir da requisição. Os testes de escopo usam o mesmo
// WithFinanceScope com escopo restrito/vazio para provar a política.
func testFinanceScope(ctx context.Context) context.Context {
	return platformauth.WithFinanceScope(ctx, platformauth.FinanceCompanyScope{Global: true})
}

func testFinanceScopeHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(testFinanceScope(r.Context())))
	})
}

func scopedRoutes(routes []httpserver.AuthenticatedRoute) []httpserver.AuthenticatedRoute {
	for i := range routes {
		routes[i].Handler = testFinanceScopeHandler(routes[i].Handler)
	}
	return routes
}

// scopedAuthenticatedRoutes monta as rotas operacionais do Financeiro com o
// escopo global explícito do teste (o middleware de produção é coberto em
// scope_integration_test.go e em cmd/api).
func scopedAuthenticatedRoutes(service finance.FinanceOperationalService, grants ...platformauth.EffectivePermissionLister) []httpserver.AuthenticatedRoute {
	return scopedRoutes(finance.AuthenticatedRoutes(service, grants...))
}

func scopedApprovalRoutes(service finance.ApprovalOperationalService) []httpserver.AuthenticatedRoute {
	return scopedRoutes(finance.ApprovalAuthenticatedRoutes(service, testFinanceScopeResolver{}))
}

// testFinanceScopeResolver devolve o mesmo escopo global que o fixture injeta
// nas rotas; cobre a resolução da permissão dinâmica nos testes que montam as
// rotas de aprovação diretamente.
type testFinanceScopeResolver struct{}

func (testFinanceScopeResolver) ResolveFinanceCompanyScope(context.Context, uuid.UUID, uuid.UUID) (platformauth.FinanceCompanyScope, error) {
	return platformauth.FinanceCompanyScope{Global: true}, nil
}
