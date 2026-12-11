package identity

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// Contrato identity-rbac-admin-v1 (ADR 0056 §2, RBAC-01B / #146):
// administração de grupos, matriz de permissões e vínculos usuário→grupo.
//
//   GET    /v1/identity/groups                                  identity.group:read
//   POST   /v1/identity/groups                                  identity.group:write
//   GET    /v1/identity/groups/{groupId}                        identity.group:read
//   PATCH  /v1/identity/groups/{groupId}                        identity.group:write
//   GET    /v1/identity/groups/{groupId}/permissions            identity.group_permission:read
//   PUT    /v1/identity/groups/{groupId}/permissions            identity.group_permission:write
//   GET    /v1/identity/users                                   identity.user:read
//   GET    /v1/identity/users/{userId}                           identity.user:read
//   GET    /v1/identity/users/{userId}/groups                   identity.user_group:read
//   PUT    /v1/identity/users/{userId}/groups/{groupId}         identity.user_group:write
//   DELETE /v1/identity/users/{userId}/groups/{groupId}         identity.user_group:write
//   GET    /v1/identity/users/{userId}/finance-scope            identity.user:read
//   PUT    /v1/identity/users/{userId}/finance-scope            identity.user:write
//
// finance-scope é o escopo financeiro de CNPJ do usuário (#259, FIN-UI-01):
// "global" (todo o tenant) ou "restricted" com a lista explícita de
// companyIds — independente de permissão RBAC e de vínculo de login
// (migration 0073). A aplicação do escopo em cada consulta do Financeiro é a
// #261, dependente desta fatia.
//
// Toda rota é tenant-scoped pelo middleware (RLS), nunca por header/corpo.
// Mutações exigem Idempotency-Key e são idempotentes por construção (código
// único do grupo, upsert do vínculo, substituição da matriz com versão).

type rbacAdminHandler struct {
	repository *Repository
}

// RBACAdminRoutes monta as rotas de administração de acesso.
func RBACAdminRoutes(repository *Repository) []httpserver.AuthenticatedRoute {
	h := rbacAdminHandler{repository: repository}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/identity/groups", Permission: platformauth.PermissionIdentityGroupRead, Handler: h.available(h.listGroups)},
		{Pattern: "POST /v1/identity/groups", Permission: platformauth.PermissionIdentityGroupWrite, Handler: h.available(h.createGroup)},
		{Pattern: "GET /v1/identity/groups/{groupId}", Permission: platformauth.PermissionIdentityGroupRead, Handler: h.available(h.getGroup)},
		{Pattern: "PATCH /v1/identity/groups/{groupId}", Permission: platformauth.PermissionIdentityGroupWrite, Handler: h.available(h.patchGroup)},
		{Pattern: "POST /v1/identity/groups/{groupId}/archive", Permission: platformauth.PermissionIdentityGroupWrite, Handler: h.available(h.archiveGroup)},
		{Pattern: "DELETE /v1/identity/groups/{groupId}", Permission: platformauth.PermissionIdentityGroupWrite, Handler: h.available(h.deleteGroup)},
		{Pattern: "GET /v1/identity/groups/{groupId}/permissions", Permission: platformauth.PermissionIdentityGroupPermissionRead, Handler: h.available(h.listPermissions)},
		{Pattern: "PUT /v1/identity/groups/{groupId}/permissions", Permission: platformauth.PermissionIdentityGroupPermissionWrite, Handler: h.available(h.putPermissions)},
		{Pattern: "GET /v1/identity/users", Permission: platformauth.PermissionIdentityUserRead, Handler: h.available(h.listUsers)},
		{Pattern: "GET /v1/identity/users/{userId}", Permission: platformauth.PermissionIdentityUserRead, Handler: h.available(h.getUser)},
		{Pattern: "GET /v1/identity/users/{userId}/groups", Permission: platformauth.PermissionIdentityUserGroupRead, Handler: h.available(h.listUserGroups)},
		{Pattern: "PUT /v1/identity/users/{userId}/groups/{groupId}", Permission: platformauth.PermissionIdentityUserGroupWrite, Handler: h.available(h.assignUserGroup)},
		{Pattern: "DELETE /v1/identity/users/{userId}/groups/{groupId}", Permission: platformauth.PermissionIdentityUserGroupWrite, Handler: h.available(h.removeUserGroup)},
		{Pattern: "GET /v1/identity/users/{userId}/finance-scope", Permission: platformauth.PermissionIdentityUserRead, Handler: h.available(h.getUserFinanceScope)},
		{Pattern: "PUT /v1/identity/users/{userId}/finance-scope", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.putUserFinanceScope)},
		{Pattern: "GET /v1/identity/finance-scope/selectable-companies", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.listSelectableFinanceCompanies)},
	}
}

func (h rbacAdminHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.repository == nil {
			writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
			return
		}
		next(w, r)
	})
}

// writeRBACAdminError traduz erro de domínio em status/código estáveis.
func writeRBACAdminError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidAccessGroup):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrReservedGroupCode):
		writeAuthProductionError(w, r, http.StatusForbidden, "RESERVED_GROUP", "código de grupo reservado a grupo de sistema")
	case errors.Is(err, ErrGroupProtected):
		writeAuthProductionError(w, r, http.StatusForbidden, "GROUP_PROTECTED", "grupo de sistema não pode ser alterado pela API")
	case errors.Is(err, ErrPermissionEscalation):
		writeAuthProductionError(w, r, http.StatusForbidden, "PERMISSION_ESCALATION", "administrador não pode conceder permissão que não possui")
	case errors.Is(err, ErrAccessGroupNotFound):
		writeAuthProductionError(w, r, http.StatusNotFound, "GROUP_NOT_FOUND", "grupo não encontrado")
	case errors.Is(err, ErrAccessGroupConflict):
		writeAuthProductionError(w, r, http.StatusConflict, "VERSION_CONFLICT", "grupo alterado por outra sessão")
	case errors.Is(err, ErrGroupIdempotencyConflict):
		writeAuthProductionError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key reutilizada com corpo diferente")
	case errors.Is(err, ErrAccessGroupCodeTaken):
		writeAuthProductionError(w, r, http.StatusConflict, "GROUP_CODE_TAKEN", "código de grupo já está em uso")
	case errors.Is(err, ErrAccessUserNotFound):
		writeAuthProductionError(w, r, http.StatusNotFound, "USER_NOT_FOUND", "usuário não encontrado")
	case errors.Is(err, ErrAccessGroupInUse):
		writeAuthProductionError(w, r, http.StatusConflict, "GROUP_IN_USE", "grupo possui permissões ou vínculos; arquive em vez de excluir")
	case errors.Is(err, ErrAccessGroupArchived):
		writeAuthProductionError(w, r, http.StatusConflict, "GROUP_ARCHIVED", "grupo arquivado não aceita nova matriz ou vínculo")
	case errors.Is(err, ErrAccessUserInvalid):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrAccessUserEmailTaken):
		writeAuthProductionError(w, r, http.StatusConflict, "EMAIL_TAKEN", "e-mail já cadastrado no tenant")
	case errors.Is(err, ErrAccessUserStatusInvalid):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status inválido para administração direta")
	case errors.Is(err, ErrAccessUserVersionConflict):
		writeAuthProductionError(w, r, http.StatusConflict, "VERSION_CONFLICT", "usuário alterado por outra sessão")
	case errors.Is(err, ErrInviteNotPending):
		writeAuthProductionError(w, r, http.StatusConflict, "INVITE_NOT_PENDING", "usuário não está com convite pendente")
	case errors.Is(err, ErrCompanyNotAllowed):
		writeAuthProductionError(w, r, http.StatusForbidden, "COMPANY_NOT_ALLOWED", "empresa não pertence ao tenant")
	case errors.Is(err, ErrPasswordPolicy):
		writeAuthProductionError(w, r, http.StatusBadRequest, "PASSWORD_POLICY", "Informe uma senha com pelo menos 6 caracteres, contendo letras e números.")
	case errors.Is(err, ErrAccessUserPendingActivation):
		writeAuthProductionError(w, r, http.StatusConflict, "USER_PENDING_ACTIVATION", "usuário pendente de ativação não pode ter senha redefinida pelo administrador")
	case errors.Is(err, ErrFinanceScopeInvalid):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrFinanceScopeEscalation):
		writeAuthProductionError(w, r, http.StatusForbidden, "FINANCE_SCOPE_ESCALATION", "administrador não pode conceder escopo financeiro maior que o próprio")
	default:
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
	}
}

// actorGrantSet resolve as permissões do administrador autenticado. Sem
// principal no contexto não há como aplicar a regra de subconjunto: a
// requisição é recusada antes de qualquer escrita.
func (h rbacAdminHandler) actorGrantSet(w http.ResponseWriter, r *http.Request) (ActorGrantSet, bool) {
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return ActorGrantSet{}, false
	}
	grants, err := h.repository.ActorGrantSet(r.Context(), principal.UserID)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
		return ActorGrantSet{}, false
	}
	return grants, true
}

// requireIdempotencyKey valida o cabeçalho das mutações que convergem para o
// mesmo estado por natureza (ex.: PATCH com version otimista). A criação de
// grupo não tem esse resguardo próprio e usa requireIdempotencyKeyValue, que
// devolve a chave para persistir o fingerprint do corpo (rework #146, smoke
// staging-41f8301: replay com corpo diferente devolvia 201 em vez de 409
// IDEMPOTENCY_CONFLICT).
func requireIdempotencyKey(w http.ResponseWriter, r *http.Request) bool {
	_, ok := requireIdempotencyKeyValue(w, r)
	return ok
}

func requireIdempotencyKeyValue(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key é obrigatória")
		return "", false
	}
	return key, true
}

func rbacGroupID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("groupId")))
	if err != nil || id == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "groupId inválido")
		return uuid.Nil, false
	}
	return id, true
}

func rbacUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("userId")))
	if err != nil || id == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "userId inválido")
		return uuid.Nil, false
	}
	return id, true
}

func accessGroupResponse(group AccessGroup) map[string]any {
	archivedAt := any(nil)
	if group.ArchivedAt != nil {
		archivedAt = group.ArchivedAt.UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{
		"id":          group.ID.String(),
		"code":        group.Code,
		"name":        group.Name,
		"systemGroup": group.SystemGroup,
		"version":     group.Version,
		"createdAt":   group.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updatedAt":   group.UpdatedAt.UTC().Format(time.RFC3339Nano),
		"archivedAt":  archivedAt,
	}
}

func groupPermissionResponse(permission GroupPermission) map[string]any {
	companyID := any(nil)
	if permission.CompanyID != nil {
		companyID = permission.CompanyID.String()
	}
	return map[string]any{
		"id":          permission.ID.String(),
		"moduleCode":  permission.ModuleCode,
		"action":      permission.Action,
		"companyId":   companyID,
		"recordScope": permission.RecordScope,
	}
}

func userGroupLinkResponse(link UserGroupLink) map[string]any {
	companyID := any(nil)
	if link.CompanyID != nil {
		companyID = link.CompanyID.String()
	}
	return map[string]any{
		"groupId":   link.GroupID.String(),
		"groupCode": link.GroupCode,
		"groupName": link.GroupName,
		"companyId": companyID,
	}
}

func accessUserResponse(user AccessUser) map[string]any {
	groups := make([]map[string]any, 0, len(user.Groups))
	for _, link := range user.Groups {
		groups = append(groups, userGroupLinkResponse(link))
	}
	return map[string]any{
		"id":                user.ID.String(),
		"email":             user.Email,
		"name":              user.Name,
		"status":            user.Status,
		"version":           user.Version,
		"permissionVersion": user.PermissionVersion,
		"groups":            groups,
	}
}

func (h rbacAdminHandler) listGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := h.repository.ListAccessGroups(r.Context())
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		items = append(items, accessGroupResponse(group))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createAccessGroupRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (h rbacAdminHandler) createGroup(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKeyValue(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[createAccessGroupRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if err := EnsureCodeNotReserved(request.Code); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	group, err := h.repository.CreateAccessGroupIdempotent(r.Context(), key, request.Code, request.Name)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusCreated, accessGroupResponse(group))
}

func (h rbacAdminHandler) getGroup(w http.ResponseWriter, r *http.Request) {
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	group, err := h.repository.GetAccessGroup(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessGroupResponse(group))
}

type patchAccessGroupRequest struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

func (h rbacAdminHandler) patchGroup(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[patchAccessGroupRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	existing, err := h.repository.GetAccessGroup(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	if err := EnsureSystemGroupNotEditable(existing); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	group, err := h.repository.RenameAccessGroup(r.Context(), groupID, request.Name, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessGroupResponse(group))
}

func (h rbacAdminHandler) listPermissions(w http.ResponseWriter, r *http.Request) {
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	group, err := h.repository.GetAccessGroup(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	permissions, err := h.repository.ListGroupPermissions(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(permissions))
	for _, permission := range permissions {
		items = append(items, groupPermissionResponse(permission))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{
		"groupId": groupID.String(),
		"version": group.Version,
		"items":   items,
	})
}

type putPermissionsRequest struct {
	Version     int `json:"version"`
	Permissions []struct {
		ModuleCode  string  `json:"moduleCode"`
		Action      string  `json:"action"`
		CompanyID   *string `json:"companyId"`
		RecordScope string  `json:"recordScope"`
	} `json:"permissions"`
}

func (h rbacAdminHandler) putPermissions(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[putPermissionsRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	inputs := make([]GroupPermissionInput, 0, len(request.Permissions))
	for _, permission := range request.Permissions {
		var companyID *uuid.UUID
		if permission.CompanyID != nil && strings.TrimSpace(*permission.CompanyID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(*permission.CompanyID))
			if err != nil || parsed == uuid.Nil {
				writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "companyId inválido")
				return
			}
			companyID = &parsed
		}
		inputs = append(inputs, GroupPermissionInput{
			ModuleCode:  permission.ModuleCode,
			Action:      permission.Action,
			CompanyID:   companyID,
			RecordScope: permission.RecordScope,
		})
	}
	// Grupo-semente é imutável pela API (rework #146): alterar a matriz de
	// owner/admin/access_manager por HTTP seria escalada silenciosa.
	existing, err := h.repository.GetAccessGroup(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	if err := EnsureSystemGroupNotEditable(existing); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	// Regra de subconjunto: o administrador só concede o que ele próprio tem.
	grants, ok := h.actorGrantSet(w, r)
	if !ok {
		return
	}
	for _, input := range inputs {
		normalized, err := input.normalize()
		if err != nil {
			writeRBACAdminError(w, r, err)
			return
		}
		if !grants.Allows(normalized.ModuleCode, normalized.Action, normalized.CompanyID) {
			writeRBACAdminError(w, r, fmt.Errorf("%w: %s:%s", ErrPermissionEscalation, normalized.ModuleCode, normalized.Action))
			return
		}
	}
	group, err := h.repository.ReplaceGroupPermissions(r.Context(), groupID, inputs, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	permissions, err := h.repository.ListGroupPermissions(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(permissions))
	for _, permission := range permissions {
		items = append(items, groupPermissionResponse(permission))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{
		"group": accessGroupResponse(group),
		"items": items,
	})
}

func (h rbacAdminHandler) listUsers(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := parsePositiveInt(raw)
		if err != nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "limit inválido")
			return
		}
		limit = parsed
	}
	users, err := h.repository.ListAccessUsers(r.Context(), limit)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(users))
	for _, user := range users {
		items = append(items, accessUserResponse(user))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h rbacAdminHandler) getUser(w http.ResponseWriter, r *http.Request) {
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	user, err := h.repository.GetAccessUser(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}

func parsePositiveInt(raw string) (int, error) {
	value := 0
	for _, digit := range raw {
		if digit < '0' || digit > '9' {
			return 0, errors.New("inteiro inválido")
		}
		value = value*10 + int(digit-'0')
		if value > 100000 {
			return 0, errors.New("inteiro fora do limite")
		}
	}
	if value <= 0 {
		return 0, errors.New("inteiro inválido")
	}
	return value, nil
}

func (h rbacAdminHandler) listUserGroups(w http.ResponseWriter, r *http.Request) {
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	links, err := h.repository.ListUserGroups(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(links))
	for _, link := range links {
		items = append(items, userGroupLinkResponse(link))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"userId": userID.String(), "items": items})
}

type assignUserGroupRequest struct {
	CompanyID *string `json:"companyId"`
}

func (h rbacAdminHandler) assignUserGroup(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	// companyId é opcional: o corpo pode vir vazio (vínculo em todo o tenant).
	var request assignUserGroupRequest
	if r.ContentLength != 0 {
		decoded, err := decodeAuthBody[assignUserGroupRequest](w, r)
		if err != nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
			return
		}
		request = decoded
	}
	var companyID *uuid.UUID
	if request.CompanyID != nil && strings.TrimSpace(*request.CompanyID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*request.CompanyID))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "companyId inválido")
			return
		}
		companyID = &parsed
	}
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	if err := h.ensureCanAdministerGroup(w, r, groupID, companyID); err != nil {
		return
	}
	if err := h.repository.AssignUserGroup(r.Context(), userID, groupID, companyID, principal.UserID); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	h.writeUserGroups(w, r, userID)
}

func (h rbacAdminHandler) removeUserGroup(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	if err := h.ensureCanAdministerGroup(w, r, groupID, nil); err != nil {
		return
	}
	if err := h.repository.RemoveUserGroup(r.Context(), userID, groupID); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	h.writeUserGroups(w, r, userID)
}

// ensureCanAdministerGroup impede que um administrador atribua (ou remova) um
// vínculo cujo grupo tenha permissões que ele próprio não possui: sem isso um
// access_manager poderia vincular alguém ao grupo owner e escalar privilégio
// do outro usuário (rework #146, bloqueador 1).
func (h rbacAdminHandler) ensureCanAdministerGroup(w http.ResponseWriter, r *http.Request, groupID uuid.UUID, linkCompany *uuid.UUID) error {
	if _, err := h.repository.GetAccessGroup(r.Context(), groupID); err != nil {
		writeRBACAdminError(w, r, err)
		return err
	}
	permissions, err := h.repository.ListGroupPermissions(r.Context(), groupID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return err
	}
	grants, ok := h.actorGrantSet(w, r)
	if !ok {
		return fmt.Errorf("administrador sem contexto")
	}
	if err := grants.CoversPermissions(permissions, linkCompany); err != nil {
		writeRBACAdminError(w, r, err)
		return err
	}
	return nil
}

type groupVersionRequest struct {
	Version int `json:"version"`
}

func (h rbacAdminHandler) archiveGroup(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[groupVersionRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	group, err := h.repository.ArchiveAccessGroup(r.Context(), groupID, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessGroupResponse(group))
}

func (h rbacAdminHandler) deleteGroup(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	groupID, ok := rbacGroupID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[groupVersionRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if err := h.repository.DeleteAccessGroup(r.Context(), groupID, request.Version); err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func financeScopeResponse(scope FinanceScope) map[string]any {
	companyIDs := make([]string, 0, len(scope.CompanyIDs))
	for _, id := range scope.CompanyIDs {
		companyIDs = append(companyIDs, id.String())
	}
	return map[string]any{
		"userId":            scope.UserID.String(),
		"scope":             scope.Scope,
		"companyIds":        companyIDs,
		"permissionVersion": scope.PermissionVersion,
	}
}

func (h rbacAdminHandler) getUserFinanceScope(w http.ResponseWriter, r *http.Request) {
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	scope, err := h.repository.GetUserFinanceScope(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, financeScopeResponse(scope))
}

type putUserFinanceScopeRequest struct {
	Scope      string   `json:"scope"`
	CompanyIDs []string `json:"companyIds"`
}

func (h rbacAdminHandler) putUserFinanceScope(w http.ResponseWriter, r *http.Request) {
	idempotencyKey, ok := requireIdempotencyKeyValue(w, r)
	if !ok {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[putUserFinanceScopeRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	companyIDs := make([]uuid.UUID, 0, len(request.CompanyIDs))
	for _, raw := range request.CompanyIDs {
		parsed, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "companyIds inválido")
			return
		}
		companyIDs = append(companyIDs, parsed)
	}
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	scope, err := h.repository.SetUserFinanceScope(r.Context(), idempotencyKey, principal.UserID, userID, request.Scope, companyIDs)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, financeScopeResponse(scope))
}

// listSelectableFinanceCompanies devolve as empresas que o gestor autenticado
// pode atribuir a outro usuário (#259, item 5): a tela monta o seletor com
// essa lista em vez de descobrir o limite tentando e recebendo 403
// FINANCE_SCOPE_ESCALATION.
func (h rbacAdminHandler) listSelectableFinanceCompanies(w http.ResponseWriter, r *http.Request) {
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	companies, err := h.repository.ListSelectableFinanceCompanies(r.Context(), principal.UserID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(companies))
	for _, company := range companies {
		items = append(items, map[string]any{
			"id":       company.ID.String(),
			"name":     company.Name,
			"document": company.Document,
			"kind":     company.Kind,
			"status":   company.Status,
		})
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h rbacAdminHandler) writeUserGroups(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	links, err := h.repository.ListUserGroups(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(links))
	for _, link := range links {
		items = append(items, userGroupLinkResponse(link))
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"userId": userID.String(), "items": items})
}
