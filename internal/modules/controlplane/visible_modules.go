package controlplane

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/alltomatos/amparius/internal/modules/entitlement"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

// moduleReadPermissions é o único mapa servidor código de módulo (control
// plane) → permissão de leitura do papel (DefaultRolePolicy). Um módulo sem
// entrada aqui nunca é visível: não existe permissão de leitura para ele na
// política viva, e inventar uma seria afrouxar o RBAC. Por isso `inventory`
// (estoque), `fiscal`, `sync`, `reporting` etc. não aparecem hoje.
var moduleReadPermissions = map[string]platformauth.Permission{
	entitlement.ModuleIdentity: platformauth.PermissionIdentityRead,
	entitlement.ModuleParty:    platformauth.PermissionPartyRead,
	entitlement.ModuleCatalog:  platformauth.PermissionCatalogRead,
	entitlement.ModuleFinance:  platformauth.PermissionFinanceRead,
	entitlement.ModuleFuneral:  platformauth.PermissionFuneralRead,
}

// ModuleReadPermission devolve a permissão de leitura que torna o módulo
// visível para um papel e false quando o módulo não tem permissão de leitura
// na política (nunca visível).
func ModuleReadPermission(moduleCode string) (platformauth.Permission, bool) {
	permission, ok := moduleReadPermissions[moduleCode]
	return permission, ok
}

// VisibleModulesReader é a fatia de entitlement.Service usada pela rota de
// autosserviço. A licença continua vindo do PostgreSQL do control plane.
type VisibleModulesReader interface {
	ListForCompany(ctx context.Context, companyID uuid.UUID, at time.Time, cursor string, limit int) (entitlement.EntitlementPage, error)
}

// ModuleAccessGate é satisfeito por *platformauth.Service e usa a mesma
// permissão efetiva do middleware (ADR 0056: união de grupos quando há
// resolver configurado, RolePolicy estática quando não há) — a visibilidade
// nunca é decidida por uma cópia da política nem só por principal.Roles.
type ModuleAccessGate interface {
	AllowsEffective(ctx context.Context, principal platformauth.Principal, permission platformauth.Permission) (platformauth.EffectivePermission, error)
}

// VisibleModules cruza a fotografia de licenças da empresa com a permissão de
// leitura efetiva do principal (grupo+empresa, ou papel estático sem
// resolver). Só entra módulo com licença `active` e com permissão de leitura
// efetiva; a ausência é o próprio ocultamento (nunca um módulo
// "desabilitado"). Gate nil não libera nada (fail-closed). Erro de resolução
// de grupo (ErrGroupResolutionFailed) ou escopo "own" sem suporte
// (ErrRecordScopeUnsupported) interrompe e sobe para o chamador bloquear
// fail-closed, nunca é tratado como "módulo oculto".
func VisibleModules(ctx context.Context, items []entitlement.Entitlement, principal platformauth.Principal, gate ModuleAccessGate) ([]string, error) {
	modules := make([]string, 0, len(items))
	if gate == nil {
		return modules, nil
	}
	for _, item := range items {
		if item.Status != entitlement.StatusActive {
			continue
		}
		permission, ok := ModuleReadPermission(item.ModuleCode)
		if !ok {
			continue
		}
		eff, err := gate.AllowsEffective(ctx, principal, permission)
		if err != nil {
			return nil, err
		}
		if !eff.Allowed {
			continue
		}
		modules = append(modules, item.ModuleCode)
	}
	return modules, nil
}

type visibleModulesHandler struct {
	reader VisibleModulesReader
	gate   ModuleAccessGate
}

// SelfServiceVisibleModulesRoutes monta GET /v1/users/me/visible-modules,
// protegida só por autenticação (RequireAuthenticated), sem Permission de
// negócio — é o mínimo que qualquer papel autenticado pode consultar sobre a
// própria navegação. Tenant e empresa vêm exclusivamente do Principal; nunca
// de header ou corpo. A resposta já vem filtrada por licença E papel.
func SelfServiceVisibleModulesRoutes(reader VisibleModulesReader, gate ModuleAccessGate) []httpserver.AuthenticatedRoute {
	h := visibleModulesHandler{reader: reader, gate: gate}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/users/me/visible-modules", Handler: http.HandlerFunc(h.get)},
	}
}

func (h visibleModulesHandler) get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeVisibleModulesError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido")
		return
	}
	if h.reader == nil {
		writeVisibleModulesError(w, r, http.StatusServiceUnavailable, "ENTITLEMENT_UNAVAILABLE", "entitlement indisponível")
		return
	}
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil {
		writeVisibleModulesError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	page, err := h.reader.ListForCompany(r.Context(), principal.CompanyID, time.Now(), "", 100)
	if err != nil {
		writeVisibleModulesError(w, r, http.StatusServiceUnavailable, "ENTITLEMENT_UNAVAILABLE", "entitlement indisponível")
		return
	}
	modules, err := VisibleModules(r.Context(), page.Items, principal, h.gate)
	if err != nil {
		if errors.Is(err, platformauth.ErrRecordScopeUnsupported) {
			writeVisibleModulesError(w, r, http.StatusForbidden, "RECORD_SCOPE_UNSUPPORTED", "escopo de registro não suportado nesta versão")
			return
		}
		writeVisibleModulesError(w, r, http.StatusServiceUnavailable, "PERMISSION_RESOLUTION_FAILED", "falha ao resolver permissão")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"modules": modules,
	})
}

func writeVisibleModulesError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"code":    code,
		"message": message,
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}
