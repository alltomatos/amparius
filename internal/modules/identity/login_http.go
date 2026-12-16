package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/clientip"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

const maxAuthBodyBytes = 4 << 10

type loginHandler struct {
	service *LoginService
	trusted *clientip.TrustedProxies
}

// PublicLoginRoutes monta as rotas de /v1/auth que não exigem autenticação
// (o corpo é quem carrega a credencial). O handler valida tudo: nenhuma rota
// aqui aceita tenant/escopo vindo de header. trusted restringe quando o IP
// usado no rate-limit de login (clientIPFrom) pode vir de X-Forwarded-For em
// vez de RemoteAddr; nil/vazio ignora sempre o cabeçalho.
func PublicLoginRoutes(service *LoginService, trusted *clientip.TrustedProxies) []httpserver.PublicRoute {
	h := loginHandler{service: service, trusted: trusted}
	return []httpserver.PublicRoute{
		{Pattern: "POST /v1/auth/login", Handler: h.available(h.login)},
		{Pattern: "POST /v1/auth/refresh", Handler: h.available(h.refresh)},
		{Pattern: "POST /v1/auth/bootstrap/complete", Handler: h.available(h.bootstrapComplete)},
		{Pattern: "POST /v1/auth/recovery/request", Handler: http.HandlerFunc(h.recoveryRequest)},
		{Pattern: "POST /v1/auth/recovery/complete", Handler: h.available(h.recoveryComplete)},
	}
}

// SelfServiceLoginRoutes monta logout/revoke, protegidas só por autenticação
// (sem Permission de negócio — ver auth.RequireAuthenticated).
func SelfServiceLoginRoutes(service *LoginService) []httpserver.AuthenticatedRoute {
	h := loginHandler{service: service}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "POST /v1/auth/logout", Handler: h.available(h.logout), AllowWithoutCompany: true},
		{Pattern: "POST /v1/auth/revoke", Handler: h.available(h.revoke), AllowWithoutCompany: true},
	}
}

func (h loginHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.service == nil {
			writeAuthProductionError(w, r, http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível")
			return
		}
		next(w, r)
	})
}

type loginPayload struct {
	Email      string  `json:"email"`
	Password   string  `json:"password"`
	CompanyID  *string `json:"companyId"`
	TenantHint *string `json:"tenantHint"`
}

func (h loginHandler) login(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeAuthBody[loginPayload](w, r)
	if err != nil || strings.TrimSpace(payload.Email) == "" || payload.Password == "" {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	// companyId omitido/vazio é uuid.Nil: significa "não informado"
	// (AUTH-01D.0) — o serviço resolve sozinho ou devolve a lista de
	// seleção. Um companyId presente mas inválido continua VALIDATION_ERROR.
	var companyID uuid.UUID
	if payload.CompanyID != nil && strings.TrimSpace(*payload.CompanyID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*payload.CompanyID))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
			return
		}
		companyID = parsed
	}
	result, err := h.service.Login(r.Context(), payload.Email, payload.Password, companyID, clientIPFrom(r, h.trusted))
	if err != nil {
		var selection *CompanySelectionRequiredError
		if errors.As(err, &selection) {
			writeAuthJSON(w, http.StatusOK, companySelectionResponse(selection.Companies))
			return
		}
		writeAuthServiceError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, sessionResponse(result))
}

type refreshPayload struct {
	RefreshToken string  `json:"refreshToken"`
	CompanyID    *string `json:"companyId"`
}

func (h loginHandler) refresh(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len([]rune(key)) > 200 {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeAuthBody[refreshPayload](w, r)
	if err != nil || strings.TrimSpace(payload.RefreshToken) == "" {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	var companyID *uuid.UUID
	if payload.CompanyID != nil && strings.TrimSpace(*payload.CompanyID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*payload.CompanyID))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "companyId inválido")
			return
		}
		companyID = &parsed
	}
	result, err := h.service.Refresh(r.Context(), payload.RefreshToken, companyID, key)
	if err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, sessionResponse(result))
}

type logoutPayload struct {
	RefreshToken string `json:"refreshToken"`
}

func (h loginHandler) logout(w http.ResponseWriter, r *http.Request) {
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	payload, err := decodeAuthBody[logoutPayload](w, r)
	if err != nil || strings.TrimSpace(payload.RefreshToken) == "" {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if err := h.service.Logout(r.Context(), principal.UserID, payload.RefreshToken); err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type revokePayload struct {
	Password string `json:"password"`
}

func (h loginHandler) revoke(w http.ResponseWriter, r *http.Request) {
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	payload, err := decodeAuthBody[revokePayload](w, r)
	if err != nil || payload.Password == "" {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if err := h.service.Revoke(r.Context(), principal.UserID, payload.Password); err != nil {
		writeAuthServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type completePayload struct {
	Token     string  `json:"token"`
	Password  string  `json:"password"`
	CompanyID *string `json:"companyId"`
}

func (h loginHandler) bootstrapComplete(w http.ResponseWriter, r *http.Request) {
	h.complete(w, r, h.service.CompleteBootstrap)
}

func (h loginHandler) recoveryComplete(w http.ResponseWriter, r *http.Request) {
	h.complete(w, r, h.service.CompleteRecovery)
}

// complete aceita companyId opcional (fatia 2 da fila RBAC/Acessos, decisão do
// Ronaldo, 07/12/2026), espelhando POST /v1/auth/login (AUTH-01D.0): omitido
// ou vazio é uuid.Nil ("não informado", o serviço resolve sozinho ou devolve
// company_selection_required); presente mas malformado continua
// VALIDATION_ERROR.
func (h loginHandler) complete(w http.ResponseWriter, r *http.Request, do func(ctx context.Context, token, password string, companyID uuid.UUID) (SessionResult, error)) {
	payload, err := decodeAuthBody[completePayload](w, r)
	if err != nil || strings.TrimSpace(payload.Token) == "" {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	// Senha vazia cai em D-PWD1 (ErrPasswordPolicy → 400 PASSWORD_POLICY),
	// não mais aqui como "corpo inválido" (decisão do Ronaldo, 07/12/2026):
	// validado dentro de do(...), que valida antes de tocar o token.
	var companyID uuid.UUID
	if payload.CompanyID != nil && strings.TrimSpace(*payload.CompanyID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*payload.CompanyID))
		if err != nil || parsed == uuid.Nil {
			writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
			return
		}
		companyID = parsed
	}
	result, err := do(r.Context(), payload.Token, payload.Password, companyID)
	if err != nil {
		var selection *CompanySelectionRequiredError
		if errors.As(err, &selection) {
			writeAuthJSON(w, http.StatusOK, companySelectionResponse(selection.Companies))
			return
		}
		writeAuthServiceError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, sessionResponse(result))
}

// recoveryRequest responde sempre 503 nesta fatia: não há canal de entrega
// de e-mail configurado (contrato auth-login-http-v1, nunca 202 fingindo que
// algo foi enviado).
func (h loginHandler) recoveryRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeAuthProductionError(w, r, http.StatusServiceUnavailable, "RECOVERY_UNAVAILABLE", "recuperação de senha indisponível nesta fatia")
}

// companySelectionResponse é a resposta 200 de AUTH-01D.0 quando a senha
// confere mas companyId não foi informado e há mais de uma empresa
// vinculada: nunca accessToken (não é sessão), nunca code/message (não é
// erro) — um discriminador próprio (status) para o cliente distinguir das
// outras duas formas do mesmo endpoint.
func companySelectionResponse(companies []Company) map[string]any {
	items := make([]map[string]any, 0, len(companies))
	for _, company := range companies {
		items = append(items, map[string]any{
			"id":        company.ID.String(),
			"legalName": company.Name,
			"cnpj":      MaskDocument(company.Document),
		})
	}
	return map[string]any{"status": "company_selection_required", "companies": items}
}

func sessionResponse(result SessionResult) map[string]any {
	permissions := result.Permissions
	if permissions == nil {
		// nunca "omitido" para o cliente: lista vazia explícita em vez de
		// null, para que o frontend trate ausência de concessão como "sem
		// acesso" e não como "campo não implementado" (fail-closed na UI).
		permissions = []string{}
	}
	financeScope := FinanceScopeRestricted
	if result.FinanceScope == FinanceScopeGlobal {
		financeScope = FinanceScopeGlobal
	}
	financeCompanyIDs := make([]string, 0, len(result.FinanceCompanyIDs))
	for _, id := range result.FinanceCompanyIDs {
		financeCompanyIDs = append(financeCompanyIDs, id.String())
	}
	return map[string]any{
		"accessToken":           result.AccessToken,
		"accessTokenExpiresIn":  result.AccessTokenExpiresIn,
		"refreshToken":          result.RefreshToken,
		"refreshTokenExpiresIn": result.RefreshTokenExpiresIn,
		"tokenType":             result.TokenType,
		"user": map[string]any{
			"id":    result.UserID.String(),
			"roles": result.Roles,
			// companyId é null na sessão restrita sem empresa (#260-A2);
			// restricted=true diz ao cliente que só configuração/pessoais valem
			// até o cadastro da matriz e o refresh seguinte.
			"companyId":  companyIDResponse(result.CompanyID),
			"restricted": result.CompanyID == uuid.Nil,
			// effectivePermissions são as permissões efetivas da empresa
			// ativa (CompanyID acima) ou, na sessão restrita, apenas as
			// permissões globais de configuração (identity.company:read/write),
			// no formato "module:action" - o frontend usa isto para decidir
			// visibilidade de Configurações > Administração de acessos sem
			// precisar chamar outro endpoint.
			"effectivePermissions": permissions,
			// financeCompanyIds (#259): empresas financeiramente acessíveis
			// pelo finance_scope do usuário, não pela empresa ativa da sessão
			// (companyId acima). "global" traz TODAS as empresas do tenant,
			// mesmo na sessão restrita sem empresa ativa (#260-A2) — as duas
			// dimensões são independentes. Lista explícita, nunca null; só
			// vem vazia num escopo "restricted" sem CNPJ configurado
			// (fail-closed). Não substitui nem filtra companyId; o
			// enforcement por CNPJ nas consultas do Financeiro é a #261.
			"financeCompanyIds": financeCompanyIDs,
			"financeScope":      financeScope,
		},
	}
}

func companyIDResponse(companyID uuid.UUID) any {
	if companyID == uuid.Nil {
		return nil
	}
	return companyID.String()
}

func writeAuthServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrPasswordPolicy):
		writeAuthProductionError(w, r, http.StatusBadRequest, "PASSWORD_POLICY", "Informe uma senha com pelo menos 6 caracteres, contendo letras e números.")
	case errors.Is(err, ErrInvalidCredentials):
		writeAuthProductionError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "credenciais inválidas")
	case errors.Is(err, ErrAccountLocked):
		writeAuthProductionError(w, r, http.StatusForbidden, "ACCOUNT_LOCKED", "conta bloqueada temporariamente")
	case errors.Is(err, ErrAccountPendingAuth):
		writeAuthProductionError(w, r, http.StatusForbidden, "ACCOUNT_PENDING_AUTH", "conta pendente de ativação")
	case errors.Is(err, ErrAccountDisabled):
		writeAuthProductionError(w, r, http.StatusForbidden, "ACCOUNT_DISABLED", "conta desativada")
	case errors.Is(err, ErrCompanyNotAllowed):
		writeAuthProductionError(w, r, http.StatusForbidden, "COMPANY_NOT_ALLOWED", "empresa não vinculada ao usuário")
	case errors.Is(err, ErrNoPermission):
		// Mensagem exigida pela ADR 0056 §4 (rework #146): idêntica para "sem
		// grupo", "grupo sem permissão" e "permissão só em outra empresa",
		// sempre sem token/refresh na resposta.
		writeAuthProductionError(w, r, http.StatusForbidden, "NO_PERMISSION", "Usuário sem permissão de acesso.")
	case errors.Is(err, ErrRefreshInvalid):
		writeAuthProductionError(w, r, http.StatusUnauthorized, "REFRESH_INVALID", "refresh token inválido")
	case errors.Is(err, ErrRefreshReuseDetected):
		writeAuthProductionError(w, r, http.StatusUnauthorized, "REFRESH_REUSE_DETECTED", "reuso de refresh token detectado")
	case errors.Is(err, ErrRefreshRace):
		// Corrida benigna entre abas do mesmo usuário (ADR 0048, emenda de
		// 13/12/2026): nada foi revogado e nenhum token vai no corpo. O
		// cliente sincroniza as abas (BroadcastChannel) e repete com o token
		// que a vencedora recebeu. Mensagem neutra, sem token/usuário.
		writeAuthProductionError(w, r, http.StatusConflict, "REFRESH_RACE", "outra renovação desta sessão está em andamento; repita com o token mais recente")
	case errors.Is(err, ErrCredentialTokenExpired):
		writeAuthProductionError(w, r, http.StatusGone, "TOKEN_EXPIRED", "token expirado")
	case errors.Is(err, ErrCredentialTokenConsumed):
		writeAuthProductionError(w, r, http.StatusConflict, "TOKEN_ALREADY_USED", "token já utilizado")
	case errors.Is(err, ErrCredentialTokenNotFound), errors.Is(err, ErrInviteRoleUnknown):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "dados inválidos")
	default:
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "AUTHENTICATION_UNAVAILABLE", "autenticação indisponível")
	}
}

func writeAuthProductionError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeAuthJSON(w, status, map[string]any{
		"code":    code,
		"message": message,
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

func writeAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeAuthBody[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var result T
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		return result, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return result, errors.New("corpo deve ser objeto JSON")
	}
	strict := json.NewDecoder(bytes.NewReader(trimmed))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&result); err != nil {
		return result, err
	}
	return result, nil
}

// clientIPFrom foi extraído para internal/platform/clientip (ADR 0060),
// compartilhado com o rate-limit geral da API. Mantido como alias fino para
// não reescrever todos os chamadores deste arquivo.
func clientIPFrom(r *http.Request, trusted *clientip.TrustedProxies) string {
	return clientip.From(r, trusted)
}
