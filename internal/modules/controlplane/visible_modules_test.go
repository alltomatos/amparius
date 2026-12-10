package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/entitlement"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

// contractEntitlementsPayload reproduz o payload real do contrato
// docs/contracts/control-plane-context-v1.md
// (GET /v1/companies/{companyId}/entitlements), copiado do contrato, não um
// objeto inventado. A empresa tem licenças ativas de funeral e inventory
// (estoque), fiscal e ai; cemetery está inativa.
const contractEntitlementsPayload = `{
  "items": [
    {
      "id": null,
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "identity",
      "moduleName": "Identity",
      "kind": "core",
      "status": "active",
      "quota": 0,
      "quotaConfigured": false,
      "used": 1,
      "validFrom": null,
      "validTo": null,
      "updatedAt": null
    },
    {
      "id": null,
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "party",
      "moduleName": "Party",
      "kind": "core",
      "status": "active",
      "quota": 0,
      "quotaConfigured": false,
      "used": 1,
      "validFrom": null,
      "validTo": null,
      "updatedAt": null
    },
    {
      "id": null,
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "catalog",
      "moduleName": "Catalog",
      "kind": "core",
      "status": "active",
      "quota": 0,
      "quotaConfigured": false,
      "used": 1,
      "validFrom": null,
      "validTo": null,
      "updatedAt": null
    },
    {
      "id": null,
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "finance",
      "moduleName": "Financeiro",
      "kind": "core",
      "status": "active",
      "quota": 0,
      "quotaConfigured": false,
      "used": 1,
      "validFrom": null,
      "validTo": null,
      "updatedAt": null
    },
    {
      "id": null,
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "fiscal",
      "moduleName": "Fiscal",
      "kind": "core",
      "status": "active",
      "quota": 0,
      "quotaConfigured": false,
      "used": 1,
      "validFrom": null,
      "validTo": null,
      "updatedAt": null
    },
    {
      "id": "0192f0aa-3333-7a2b-8c3d-4e5f60718293",
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "funeral",
      "moduleName": "Funerária",
      "kind": "optional",
      "status": "active",
      "quota": 1,
      "quotaConfigured": true,
      "used": 1,
      "validFrom": "2026-11-01",
      "validTo": null,
      "updatedAt": "2026-11-25T12:00:00Z"
    },
    {
      "id": "0192f0aa-4444-7a2b-8c3d-4e5f60718293",
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "inventory",
      "moduleName": "Estoque",
      "kind": "optional",
      "status": "active",
      "quota": 1,
      "quotaConfigured": true,
      "used": 1,
      "validFrom": "2026-11-01",
      "validTo": null,
      "updatedAt": "2026-11-25T12:00:00Z"
    },
    {
      "id": "0192f0aa-5555-7a2b-8c3d-4e5f60718293",
      "tenantId": "0192f0aa-1111-7a2b-8c3d-4e5f60718293",
      "companyId": "0192f0aa-2222-7a2b-8c3d-4e5f60718293",
      "module": "cemetery",
      "moduleName": "Cemitério",
      "kind": "optional",
      "status": "inactive",
      "quota": 0,
      "quotaConfigured": false,
      "used": 0,
      "validFrom": null,
      "validTo": null,
      "updatedAt": "2026-11-25T12:00:00Z"
    }
  ],
  "nextCursor": null
}`

type contractEntitlement struct {
	Module string `json:"module"`
	Status string `json:"status"`
}

// contractItems transforma o payload real de contrato em Entitlement, como
// entitlement.Service.ListForCompany devolveria.
func contractItems(t *testing.T) []entitlement.Entitlement {
	t.Helper()
	var payload struct {
		Items []contractEntitlement `json:"items"`
	}
	if err := json.Unmarshal([]byte(contractEntitlementsPayload), &payload); err != nil {
		t.Fatalf("payload do contrato inválido: %v", err)
	}
	items := make([]entitlement.Entitlement, 0, len(payload.Items))
	for _, item := range payload.Items {
		items = append(items, entitlement.Entitlement{ModuleCode: item.Module, Status: item.Status})
	}
	return items
}

// rolePolicyGate aplica a política viva (DefaultRolePolicy), a mesma instância
// usada pelo middleware.
type rolePolicyGate struct {
	policy platformauth.RolePolicy
}

func (g rolePolicyGate) Allows(principal platformauth.Principal, permission platformauth.Permission) bool {
	return g.policy.Allows(principal.Roles, permission)
}

func (g rolePolicyGate) AllowsEffective(_ context.Context, principal platformauth.Principal, permission platformauth.Permission) (platformauth.EffectivePermission, error) {
	if !g.policy.Allows(principal.Roles, permission) {
		return platformauth.EffectivePermission{}, nil
	}
	return platformauth.EffectivePermission{Allowed: true, RecordScope: platformauth.RecordScopeAll}, nil
}

func defaultPolicyGate(t *testing.T) rolePolicyGate {
	t.Helper()
	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatalf("DefaultRolePolicy: %v", err)
	}
	return rolePolicyGate{policy: policy}
}

func principalWithRoles(roles ...string) platformauth.Principal {
	return platformauth.Principal{
		Subject: "subject", UserID: uuid.New(), TenantID: uuid.New(), CompanyID: uuid.New(),
		Roles: roles, MFAAuthenticated: true,
	}
}

func TestVisibleModulesPerRoleWithContractPayload(t *testing.T) {
	items := contractItems(t)
	gate := defaultPolicyGate(t)

	cases := map[string]struct {
		roles []string
		want  []string
	}{
		"owner":    {roles: []string{"owner"}, want: []string{"identity", "party", "catalog", "finance", "funeral"}},
		"admin":    {roles: []string{"admin"}, want: []string{"identity", "party", "catalog", "finance", "funeral"}},
		"manager":  {roles: []string{"manager"}, want: []string{"party", "catalog", "finance", "funeral"}},
		"operator": {roles: []string{"operator"}, want: []string{"party", "catalog", "finance", "funeral"}},
		"auditor":  {roles: []string{"auditor"}, want: []string{"identity", "party", "catalog", "finance", "funeral"}},
		"unknown":  {roles: []string{"convidado"}, want: []string{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := VisibleModules(context.Background(), items, principalWithRoles(tc.roles...), gate)
			if err != nil {
				t.Fatalf("papel %s: erro inesperado: %v", name, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("papel %s: módulos %v, esperado %v", name, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("papel %s: módulos %v, esperado %v", name, got, tc.want)
				}
			}
		})
	}
}

func TestVisibleModulesNeverExposesModulesWithoutReadPermission(t *testing.T) {
	items := contractItems(t)
	gate := defaultPolicyGate(t)
	got, err := VisibleModules(context.Background(), items, principalWithRoles("owner"), gate)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	for _, forbidden := range []string{entitlement.ModuleInventory, entitlement.ModuleFiscal, entitlement.ModuleCemetery} {
		for _, module := range got {
			if module == forbidden {
				t.Fatalf("módulo %q sem permissão de leitura na política não pode ser visível: %v", forbidden, got)
			}
		}
	}
}

func TestVisibleModulesFailsClosedWithoutGate(t *testing.T) {
	items := contractItems(t)
	got, err := VisibleModules(context.Background(), items, principalWithRoles("owner"), nil)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("gate nil deve ocultar tudo (fail-closed), obtido %v", got)
	}
}

// groupOnlyGate simula um usuário sem papel estático (roles vazio), cuja
// permissão vem só de um grupo (ADR 0056) — o cenário real do aprovador em
// hml (finance:read efetivo por grupo, sem roles).
type groupOnlyGate struct {
	allowed map[platformauth.Permission]bool
}

func (g groupOnlyGate) AllowsEffective(_ context.Context, _ platformauth.Principal, permission platformauth.Permission) (platformauth.EffectivePermission, error) {
	if g.allowed[permission] {
		return platformauth.EffectivePermission{Allowed: true, RecordScope: platformauth.RecordScopeAll}, nil
	}
	return platformauth.EffectivePermission{}, nil
}

// TestVisibleModulesConsidersGroupPermissionsNotJustRoles reproduz o achado
// do Testador em hml (docs/qa/hml-reteste-fila-aprovacoes-2026-12-07.md,
// item 1): usuário sem role estático, com finance:read só por grupo, tinha
// visible-modules devolvendo [] porque o gate antigo (Service.Allows) só
// consultava principal.Roles. Com AllowsEffective, o grupo é suficiente.
func TestVisibleModulesConsidersGroupPermissionsNotJustRoles(t *testing.T) {
	items := contractItems(t)
	principal := principalWithRoles() // nenhum papel estático
	gate := groupOnlyGate{allowed: map[platformauth.Permission]bool{platformauth.PermissionFinanceRead: true}}
	got, err := VisibleModules(context.Background(), items, principal, gate)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(got) != 1 || got[0] != entitlement.ModuleFinance {
		t.Fatalf("usuário sem papel mas com finance:read por grupo deveria ver só finance, obtido %v", got)
	}
}

// errGate simula falha de leitura de grupo (banco indisponível): deve subir
// como erro, nunca como módulo oculto (fail-closed, ADR 0056).
type errGate struct {
	err error
}

func (g errGate) AllowsEffective(context.Context, platformauth.Principal, platformauth.Permission) (platformauth.EffectivePermission, error) {
	return platformauth.EffectivePermission{}, g.err
}

func TestVisibleModulesPropagatesGroupResolutionFailure(t *testing.T) {
	items := contractItems(t)
	gate := errGate{err: platformauth.ErrGroupResolutionFailed}
	if _, err := VisibleModules(context.Background(), items, principalWithRoles("owner"), gate); !errors.Is(err, platformauth.ErrGroupResolutionFailed) {
		t.Fatalf("esperado ErrGroupResolutionFailed, obtido %v", err)
	}
}

// TestEntitlementEndpointPolicyByRole documenta que o endpoint de licença
// (GET /v1/companies/{id}/entitlements) segue exigindo entitlement:read:
// owner/admin continuam com acesso; manager/operator recebem 403 — por isso a
// UI usa o endpoint de autosserviço, não um afrouxamento do contrato.
func TestEntitlementEndpointPolicyByRole(t *testing.T) {
	gate := defaultPolicyGate(t)
	for role, allowed := range map[string]bool{
		"owner": true, "admin": true, "auditor": true,
		"manager": false, "operator": false,
	} {
		if got := gate.Allows(principalWithRoles(role), platformauth.PermissionEntitlementRead); got != allowed {
			t.Fatalf("papel %s: entitlement:read=%v, esperado %v", role, got, allowed)
		}
	}
}

// fakeVisibleModulesReader devolve a fotografia de contrato (ou erro) para o
// teste HTTP, sem banco.
type fakeVisibleModulesReader struct {
	items []entitlement.Entitlement
	err   error
}

func (f fakeVisibleModulesReader) ListForCompany(context.Context, uuid.UUID, time.Time, string, int) (entitlement.EntitlementPage, error) {
	if f.err != nil {
		return entitlement.EntitlementPage{}, f.err
	}
	return entitlement.EntitlementPage{Items: f.items}, nil
}

type fixedGate struct {
	principal platformauth.Principal
	err       error
	policy    *platformauth.RolePolicy
}

func (g fixedGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if g.err != nil {
		return platformauth.Principal{}, g.err
	}
	if authorization == "" {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g fixedGate) Allows(principal platformauth.Principal, permission platformauth.Permission) bool {
	if g.policy == nil {
		return true
	}
	return g.policy.Allows(principal.Roles, permission)
}

func (g fixedGate) AllowsEffective(_ context.Context, principal platformauth.Principal, permission platformauth.Permission) (platformauth.EffectivePermission, error) {
	if g.policy == nil {
		return platformauth.EffectivePermission{Allowed: true, RecordScope: platformauth.RecordScopeAll}, nil
	}
	if !g.policy.Allows(principal.Roles, permission) {
		return platformauth.EffectivePermission{}, nil
	}
	return platformauth.EffectivePermission{Allowed: true, RecordScope: platformauth.RecordScopeAll}, nil
}

// fixedScopeUnsupportedGate autentica normalmente mas devolve
// ErrRecordScopeUnsupported em AllowsEffective, simulando um grupo que só
// concede o módulo em escopo "own" (sem consumidor de filtro, ADR 0056).
type fixedScopeUnsupportedGate struct {
	principal platformauth.Principal
}

func (g fixedScopeUnsupportedGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if authorization == "" {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g fixedScopeUnsupportedGate) Allows(platformauth.Principal, platformauth.Permission) bool {
	return true
}

func (g fixedScopeUnsupportedGate) AllowsEffective(context.Context, platformauth.Principal, platformauth.Permission) (platformauth.EffectivePermission, error) {
	return platformauth.EffectivePermission{}, platformauth.ErrRecordScopeUnsupported
}

func visibleModulesMux(t *testing.T, reader VisibleModulesReader, gate interface {
	platformauth.Gate
	ModuleAccessGate
}) http.Handler {
	t.Helper()
	return visibleModulesMuxWithChecker(t, reader, gate, fixedCompanyChecker{has: true})
}

func visibleModulesMuxWithChecker(t *testing.T, reader VisibleModulesReader, gate interface {
	platformauth.Gate
	ModuleAccessGate
}, checker TenantCompanyChecker) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	for _, route := range SelfServiceVisibleModulesRoutes(reader, gate, checker) {
		mux.Handle(route.Pattern, platformauth.RequireAuthenticatedWithoutCompany(gate, nil)(route.Handler))
	}
	return mux
}

// fixedCompanyChecker simula o predicado "matriz apta" do identity.Repository.
type fixedCompanyChecker struct {
	has bool
	err error
}

func (c fixedCompanyChecker) TenantHasCompany(context.Context) (bool, error) {
	return c.has, c.err
}

func TestVisibleModulesHTTP(t *testing.T) {
	principal := principalWithRoles("manager")
	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	gate := fixedGate{principal: principal, policy: &policy}
	mux := visibleModulesMux(t, fakeVisibleModulesReader{items: contractItems(t)}, gate)

	t.Run("401 sem token", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status %d, esperado 401: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("405 método inválido", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/users/me/visible-modules", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status %d, esperado 405: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("200 sessão sem empresa não vê módulo operacional", func(t *testing.T) {
		scopeless := principalWithRoles("manager")
		scopeless.CompanyID = uuid.Nil
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		visibleModulesMux(t, fakeVisibleModulesReader{items: contractItems(t)}, fixedGate{principal: scopeless}).
			ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d, esperado 200: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"modules":[]`) {
			t.Fatalf("sessão sem empresa deveria devolver lista vazia: %s", rec.Body.String())
		}
	})

	t.Run("200 token vinculado a CNPJ em tenant sem matriz apta", func(t *testing.T) {
		principal := principalWithRoles("manager") // tem CompanyID
		gate := fixedGate{principal: principal, policy: &policy}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		visibleModulesMuxWithChecker(t, fakeVisibleModulesReader{items: contractItems(t)}, gate, fixedCompanyChecker{has: false}).
			ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d, esperado 200: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"modules":[]`) {
			t.Fatalf("tenant sem matriz apta não pode expor módulo: %s", rec.Body.String())
		}
	})

	t.Run("200 manager recebe só os módulos do papel", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Modules []string `json:"modules"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Modules) != 4 || payload.Modules[0] != "party" || payload.Modules[3] != "funeral" {
			t.Fatalf("módulos do manager: %v", payload.Modules)
		}
	})

	t.Run("503 quando o entitlement está indisponível", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		visibleModulesMux(t, fakeVisibleModulesReader{err: entitlement.ErrEntitlementUnavailable}, gate).
			ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status %d, esperado 503: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("403 RECORD_SCOPE_UNSUPPORTED quando o grupo só concede escopo own", func(t *testing.T) {
		// D2 (reteste do PR #206, Líder 07/12): prova no handler HTTP, não só
		// na função pura, que ErrRecordScopeUnsupported (ADR 0056: escopo
		// "own" sem consumidor que filtre) vira 403 RECORD_SCOPE_UNSUPPORTED,
		// nunca módulo oculto nem 200 com lista vazia.
		ownScopeGate := fixedScopeUnsupportedGate{principal: principal}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		visibleModulesMux(t, fakeVisibleModulesReader{items: contractItems(t)}, ownScopeGate).
			ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status %d, esperado 403: %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Code != "RECORD_SCOPE_UNSUPPORTED" {
			t.Fatalf("code = %q, esperado RECORD_SCOPE_UNSUPPORTED: %s", payload.Code, rec.Body.String())
		}
	})

	t.Run("401 handler direto sem principal", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler := http.HandlerFunc(visibleModulesHandler{reader: fakeVisibleModulesReader{items: contractItems(t)}, gate: gate}.get)
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status %d, esperado 401: %s", rec.Code, rec.Body.String())
		}
	})
}
