package identity

import (
	"net/http"
	"strings"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// Contrato identity-rbac-admin-v1 (ADR 0056 §4, RBAC-01C / #148): ciclo de
// vida administrativo de usuário, sobre o fluxo novo de criação com grupos.
// Distinto do endpoint legado POST /v1/auth/invite, que continua sem a regra
// de subconjunto até decisão pendente de Ronaldo (não implementada aqui).
//
//   POST /v1/identity/users                              identity.user:write
//   PATCH /v1/identity/users/{userId}                     identity.user:write
//   POST /v1/identity/users/{userId}/deactivate           identity.user:write
//   POST /v1/identity/users/{userId}/reactivate           identity.user:write
//   POST /v1/identity/users/{userId}/resend-invite        identity.user:write
//   POST /v1/identity/users/{userId}/revoke-sessions      identity.user:write
//   POST /v1/identity/users/{userId}/reset-password       identity.user:write
//
// Toda mutação exige Idempotency-Key; PATCH/deactivate/reactivate/
// reset-password exigem version (concorrência otimista, migration 0056).
// reset-password aplica D-PWD1 (decisão do Ronaldo, 07/12/2026) antes de
// gerar o hash — fatia 3 da fila RBAC/Acessos.

// UserAdminRoutes monta as rotas de ciclo de vida administrativo de usuário.
func UserAdminRoutes(repository *Repository) []httpserver.AuthenticatedRoute {
	h := rbacAdminHandler{repository: repository}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "POST /v1/identity/users", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.createUser)},
		{Pattern: "PATCH /v1/identity/users/{userId}", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.patchUser)},
		{Pattern: "POST /v1/identity/users/{userId}/deactivate", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.deactivateUser)},
		{Pattern: "POST /v1/identity/users/{userId}/reactivate", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.reactivateUser)},
		{Pattern: "POST /v1/identity/users/{userId}/resend-invite", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.resendInvite)},
		{Pattern: "POST /v1/identity/users/{userId}/revoke-sessions", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.revokeSessions)},
		{Pattern: "POST /v1/identity/users/{userId}/reset-password", Permission: platformauth.PermissionIdentityUserWrite, Handler: h.available(h.resetPassword)},
	}
}

type createAccessUserRequest struct {
	Email  string `json:"email"`
	Name   string `json:"name"`
	Groups []struct {
		GroupID   string  `json:"groupId"`
		CompanyID *string `json:"companyId"`
	} `json:"groups"`
	// FinanceScope/FinanceCompanyIDs (#259, item 4): opcionais — ausentes ou
	// FinanceScope == "" preservam o comportamento anterior (usuário nasce
	// "global", o default de identity.create_invite). Gravados na mesma
	// transação da criação quando informados, para fechar a janela "no mesmo
	// cadastro" (reteste d9e2d9f).
	FinanceScope      string   `json:"financeScope"`
	FinanceCompanyIDs []string `json:"financeCompanyIds"`
}

func parseOptionalUUID(w http.ResponseWriter, r *http.Request, raw *string, field string) (*uuid.UUID, bool) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, true
	}
	parsed, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil || parsed == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", field+" inválido")
		return nil, false
	}
	return &parsed, true
}

// createUser cria usuário pending_auth com convite, opcionalmente já
// vinculado a grupos (regra de subconjunto do ADR 0056 §2 aplicada em
// CreateAccessUserIdempotent). Distinto do legado POST /v1/auth/invite.
func (h rbacAdminHandler) createUser(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKeyValue(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[createAccessUserRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	groups := make([]AccessUserGroupInput, 0, len(request.Groups))
	for _, g := range request.Groups {
		groupID, err := uuid.Parse(strings.TrimSpace(g.GroupID))
		if err != nil || groupID == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "groupId inválido")
			return
		}
		companyID, ok := parseOptionalUUID(w, r, g.CompanyID, "companyId")
		if !ok {
			return
		}
		groups = append(groups, AccessUserGroupInput{GroupID: groupID, CompanyID: companyID})
	}
	grants, ok := h.actorGrantSet(w, r)
	if !ok {
		return
	}
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil || principal.UserID == uuid.Nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	financeCompanyIDs := make([]uuid.UUID, 0, len(request.FinanceCompanyIDs))
	for _, raw := range request.FinanceCompanyIDs {
		parsed, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "financeCompanyIds inválido")
			return
		}
		financeCompanyIDs = append(financeCompanyIDs, parsed)
	}
	result, err := h.repository.CreateAccessUserIdempotent(r.Context(), key, request.Email, request.Name, groups, grants, principal.UserID, request.FinanceScope, financeCompanyIDs)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	response := accessUserResponse(result.User)
	response["bootstrapToken"] = result.BootstrapToken
	writeAuthJSON(w, http.StatusCreated, response)
}

type patchAccessUserRequest struct {
	Name    *string `json:"name"`
	Status  string  `json:"status"`
	Version int     `json:"version"`
}

func (h rbacAdminHandler) patchUser(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[patchAccessUserRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	user, err := h.repository.PatchAccessUser(r.Context(), userID, request.Name, request.Status, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}

type userVersionRequest struct {
	Version int `json:"version"`
}

func (h rbacAdminHandler) deactivateUser(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[userVersionRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	user, err := h.repository.DeactivateUser(r.Context(), userID, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}

func (h rbacAdminHandler) reactivateUser(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[userVersionRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	user, err := h.repository.ReactivateUser(r.Context(), userID, request.Version)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}

func (h rbacAdminHandler) resendInvite(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	token, err := h.repository.ResendInvite(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	user, err := h.repository.GetAccessUser(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	response := accessUserResponse(user)
	response["bootstrapToken"] = token
	writeAuthJSON(w, http.StatusOK, response)
}

func (h rbacAdminHandler) revokeSessions(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	user, err := h.repository.RevokeUserSessions(r.Context(), userID)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}

type resetPasswordRequest struct {
	Password string `json:"password"`
	Version  int    `json:"version"`
}

// resetPassword (fatia 3 da fila RBAC/Acessos, decisão do Ronaldo,
// 07/12/2026) redefine a senha de um usuário sem o token de bootstrap/
// recuperação. validatePassword (D-PWD1) roda antes de qualquer hash ou
// escrita; o erro usa o mesmo writeAuthServiceError do bootstrap/recovery,
// que já trata ErrPasswordPolicy → 400 PASSWORD_POLICY.
func (h rbacAdminHandler) resetPassword(w http.ResponseWriter, r *http.Request) {
	if !requireIdempotencyKey(w, r) {
		return
	}
	userID, ok := rbacUserID(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[resetPasswordRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if err := validatePassword(request.Password); err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	hash, algo, err := platformauth.HashPassword(request.Password)
	if err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	user, err := h.repository.AdminResetPassword(r.Context(), userID, request.Version, hash, algo)
	if err != nil {
		writeRBACAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, accessUserResponse(user))
}
