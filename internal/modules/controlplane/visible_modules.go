package controlplane

import (
	"context"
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

// ModuleAccessGate é satisfeito por *platformauth.Service e aplica a mesma
// RolePolicy usada pelo middleware — a visibilidade nunca é decidida por uma
// cópia da política.
type ModuleAccessGate interface {
	Allows(platformauth.Principal, platformauth.Permission) bool
}

// VisibleModules cruza a fotografia de licenças da empresa com as permissões
// de leitura do papel do principal. Só entra módulo com licença `active` e
// com permissão de leitura; a ausência é o próprio ocultamento (nunca um
// módulo "desabilitado"). Gate nil não libera nada (fail-closed).
func VisibleModules(items []entitlement.Entitlement, principal platformauth.Principal, gate ModuleAccessGate) []string {
	modules := make([]string, 0, len(items))
	if gate == nil {
		return modules
	}
	for _, item := range items {
		if item.Status != entitlement.StatusActive {
			continue
		}
		permission, ok := ModuleReadPermission(item.ModuleCode)
		if !ok {
			continue
		}
		if !gate.Allows(principal, permission) {
			continue
		}
		modules = append(modules, item.ModuleCode)
	}
	return modules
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
	page, err := h.reader.ListForCompany(r.Context(), principal.CompanyID, time.Now().UTC(), "", 100)
	if err != nil {
		writeVisibleModulesError(w, r, http.StatusServiceUnavailable, "ENTITLEMENT_UNAVAILABLE", "entitlement indisponível")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"modules": VisibleModules(page.Items, principal, h.gate),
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
