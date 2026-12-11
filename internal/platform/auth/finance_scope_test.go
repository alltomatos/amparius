package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

type stubFinanceScopeResolver struct {
	scope FinanceCompanyScope
	err   error
	calls int
}

func (s *stubFinanceScopeResolver) ResolveFinanceCompanyScope(context.Context, uuid.UUID, uuid.UUID) (FinanceCompanyScope, error) {
	s.calls++
	return s.scope, s.err
}

func TestRequireFinanceScopeMiddleware(t *testing.T) {
	tenantID, userID, companyA, companyB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	principal := Principal{Subject: userID.String(), UserID: userID, TenantID: tenantID, CompanyID: companyA, MFAAuthenticated: true}
	handler := func(resolver FinanceScopeResolver, p Principal) http.Handler {
		return RequireFinanceScope(resolver)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scope, ok := FinanceScopeFromContext(r.Context())
			if !ok {
				t.Fatal("escopo não foi disponibilizado no contexto")
			}
			w.Header().Set("X-Scope-Global", map[bool]string{true: "1", false: "0"}[scope.Global])
			w.WriteHeader(http.StatusOK)
		}))
	}
	request := func(h http.Handler) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil)
		req = req.WithContext(WithPrincipal(req.Context(), principal))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	t.Run("global autoriza a empresa ativa e resolve uma vez", func(t *testing.T) {
		resolver := &stubFinanceScopeResolver{scope: FinanceCompanyScope{Global: true}}
		rec := request(handler(resolver, principal))
		if rec.Code != http.StatusOK || rec.Header().Get("X-Scope-Global") != "1" {
			t.Fatalf("global: %d %v", rec.Code, rec.Header())
		}
		if resolver.calls != 1 {
			t.Fatalf("resolver chamado %d vezes, esperava 1", resolver.calls)
		}
	})

	t.Run("restrito com a empresa ativa autoriza", func(t *testing.T) {
		resolver := &stubFinanceScopeResolver{scope: FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA}}}
		rec := request(handler(resolver, principal))
		if rec.Code != http.StatusOK {
			t.Fatalf("restrito A: %d", rec.Code)
		}
	})

	t.Run("restrito sem a empresa ativa nega FINANCE_SCOPE_DENIED", func(t *testing.T) {
		resolver := &stubFinanceScopeResolver{scope: FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}}}
		rec := request(handler(resolver, principal))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("esperava 403, veio %d", rec.Code)
		}
		var payload struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.Code != "FINANCE_SCOPE_DENIED" {
			t.Fatalf("code %q (%s)", payload.Code, rec.Body.String())
		}
	})

	t.Run("restrito com lista vazia nega", func(t *testing.T) {
		resolver := &stubFinanceScopeResolver{scope: FinanceCompanyScope{}}
		if rec := request(handler(resolver, principal)); rec.Code != http.StatusForbidden {
			t.Fatalf("esperava 403, veio %d", rec.Code)
		}
	})

	t.Run("erro do resolvedor falha fechado", func(t *testing.T) {
		resolver := &stubFinanceScopeResolver{err: errors.New("db down")}
		if rec := request(handler(resolver, principal)); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("esperava 503, veio %d", rec.Code)
		}
	})

	t.Run("resolvedor nil falha fechado", func(t *testing.T) {
		if rec := request(handler(nil, principal)); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("esperava 503, veio %d", rec.Code)
		}
	})
}
