package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

const (
	refreshTokenTTL       = 30 * 24 * time.Hour
	bootstrapTokenTTL     = 72 * time.Hour
	recoveryTokenTTL      = 2 * time.Hour
	refreshIdempotencyTTL = 10 * time.Second
	loginRateLimitWindow  = 15 * time.Minute
	// loginRateLimitMax é defesa adicional em memória (ver ratelimit.go); o
	// contador autoritativo contra força bruta é failed_attempts/locked_until
	// em identity.app_user, que nunca falha aberto.
	loginRateLimitMax = 20
)

var (
	// ErrInvalidCredentials cobre e-mail inexistente, senha incorreta e
	// resolução de tenant ambígua sem candidato único — nunca distinguidos
	// na resposta (ADR 0048 §5, contrato auth-login-http-v1).
	ErrInvalidCredentials = errors.New("credenciais inválidas")
	ErrAccountLocked      = errors.New("conta bloqueada temporariamente")
	ErrAccountPendingAuth = errors.New("conta pendente de ativação")
	// ErrAccountDisabled é devolvido quando a senha confere mas o usuário foi
	// desativado administrativamente (RBAC-01C, migration 0056): a sessão já
	// foi revogada no momento da desativação, mas sem este bloqueio aqui um
	// usuário desativado que ainda soubesse a senha continuaria logando.
	ErrAccountDisabled      = errors.New("conta desativada")
	ErrCompanyNotAllowed    = errors.New("empresa não vinculada ao usuário")
	ErrRefreshInvalid       = errors.New("refresh token inválido")
	ErrRefreshReuseDetected = errors.New("reuso de refresh token detectado")
	// ErrRefreshRace é a rotação perdida dentro da janela de corrida
	// (refreshRaceWindow, emenda do ADR 0048 de 13/12/2026): outro pedido
	// rotacionou o mesmo refresh token há poucos segundos e a família está
	// sadia. Não é reuso: nada é revogado e nenhum token é emitido para o
	// perdedor; o cliente repete com o token vencedor (409 REFRESH_RACE no
	// contrato auth-login-v1). Fora da janela, geração anterior ou família
	// revogada continuam caindo em ErrRefreshReuseDetected.
	ErrRefreshRace = errors.New("rotação de refresh concorrente em andamento")
	// ErrNoPermission cobre indistintamente "usuário sem grupo" e "grupo sem
	// permissão efetiva" (ADR 0056 §4, RBAC-01B): a mensagem e a auditoria são
	// idênticas nos dois casos para não revelar qual se aplica.
	ErrNoPermission = errors.New("usuário sem permissão de acesso")
)

// maxCompanySelectionItems limita quantas empresas a resposta de seleção
// (AUTH-01D.0) devolve quando companyId não foi informado. Suficiente para o
// piloto (ADR 0048/desenho de telas não preveem usuário com dezenas de
// empresas); acima disso as demais só aparecem informando companyId
// explicitamente, como hoje.
const maxCompanySelectionItems = 100

// CompanySelectionRequiredError carrega a lista real de empresas vinculadas
// ao usuário quando a senha já foi validada mas o cliente não informou
// companyId e há mais de uma opção (AUTH-01D.0, Lacuna 1 de
// docs/design/auth-01d-telas-login.md §8.1). Não é erro de credencial: a
// camada HTTP devolve 200 com a lista, nunca 4xx — revelar esses nomes não
// amplia a superfície de enumeração porque só chega aqui quem já provou a
// senha correta para exatamente um tenant.
type CompanySelectionRequiredError struct {
	Companies []Company
}

func (e *CompanySelectionRequiredError) Error() string {
	return "seleção de empresa necessária"
}

// AccessTokenIssuer é satisfeito por *platformauth.TenantIssuer. Roles entra
// no token só como claim informativo (contrato); a autorização de cada
// requisição sempre revalida papéis no banco via ResolveSubject.
type AccessTokenIssuer interface {
	Issue(ctx context.Context, claims platformauth.TenantAccessClaims) (string, time.Duration, error)
}

// SessionResult é a resposta comum a login, refresh e bootstrap/recovery
// complete (contrato auth-login-http-v1).
type SessionResult struct {
	AccessToken           string
	AccessTokenExpiresIn  int
	RefreshToken          string
	RefreshTokenExpiresIn int
	TokenType             string
	UserID                uuid.UUID
	Roles                 []string
	CompanyID             uuid.UUID
	// Permissions são as permissões efetivas do usuário na empresa que acabou
	// de ser gravada no token (CompanyID), no formato "module:action" dos
	// identificadores de platformauth.Permission. Resolvidas sempre contra a
	// empresa final da sessão — nunca a anterior — para que troca de empresa
	// (login com companyId, refresh ou bootstrap/recovery) nunca vaze
	// permissões da empresa de origem (critério de aceite da extensão RBAC do
	// contrato auth-login-http-v1).
	Permissions []string
	// FinanceCompanyIDs são as empresas financeiramente acessíveis ao usuário
	// nesta sessão, segundo identity.app_user.finance_scope (#259, FIN-UI-01;
	// decisão 4 de docs/design/financeiro-decisoes-2026-12-10.md): 'global'
	// expõe TODAS as empresas do tenant (identity.company, não apenas as que
	// o usuário alcança no login via identity.user_company — correção do
	// parecer sobre fcb2a0b); 'restricted' expõe só as listadas em
	// identity.user_finance_company. Não altera a seleção/troca de empresa da
	// sessão (CompanyID) nem o enforcement das consultas do Financeiro — isso
	// é a #261.
	FinanceCompanyIDs []uuid.UUID
	FinanceScope      string
}

// LoginService orquestra a autenticação de tenant: resolução de candidato,
// bloqueio, emissão/rotação de tokens e auditoria sem PII (ADR 0048).
type LoginService struct {
	repo        *Repository
	issuer      AccessTokenIssuer
	rate        *rateLimiter
	idempotency *idempotencyCache
}

// NewLoginService constrói o serviço com os limites padrão da fatia.
func NewLoginService(repo *Repository, issuer AccessTokenIssuer) *LoginService {
	return &LoginService{
		repo:        repo,
		issuer:      issuer,
		rate:        newRateLimiter(loginRateLimitWindow, loginRateLimitMax),
		idempotency: newIdempotencyCache(refreshIdempotencyTTL),
	}
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func companyAllowed(allowed []uuid.UUID, companyID uuid.UUID) bool {
	for _, id := range allowed {
		if id == companyID {
			return true
		}
	}
	return false
}

// Login resolve o(s) tenant(s) do e-mail, verifica a senha contra cada
// candidato (decoy quando não há nenhum, para igualar custo de CPU) e só
// prossegue com exatamente um tenant resolvido pela senha correta.
// companyID == uuid.Nil significa "não informado" (AUTH-01D.0): resolvido
// sozinho quando há uma única empresa vinculada, ou devolve
// *CompanySelectionRequiredError com a lista real quando há mais de uma —
// nunca antes de confirmar a senha.
func (s *LoginService) Login(ctx context.Context, email, password string, companyID uuid.UUID, clientIP string) (SessionResult, error) {
	if !s.rate.Allow(clientIP + "|" + normalizeEmail(email)) {
		return SessionResult{}, ErrInvalidCredentials
	}

	candidates, err := s.repo.ResolveLoginCandidates(ctx, email)
	if err != nil {
		return SessionResult{}, err
	}
	if len(candidates) == 0 {
		_, _, _ = platformauth.VerifyPassword(platformauth.DecoyHash(), platformauth.PasswordAlgoArgon2idV1, password)
		return SessionResult{}, ErrInvalidCredentials
	}

	// Único candidato com bootstrap pendente: identity.complete_credential
	// grava password_hash e status 'active' na mesma transação (migration
	// 0041), então um candidato pending_auth tem sempre hash vazio e o laço de
	// senha abaixo nunca teria um match real contra ele — sem este desvio
	// antes do laço, a conta cai sempre no caminho de credenciais inválidas e
	// ACCOUNT_PENDING_AUTH (critério de aceite 1 do ADR 0048) nunca é
	// alcançável. Só se aplica com exatamente um candidato: com N>1 a condição
	// de ambiguidade entre tenants do ADR 0048 §5 continua intacta, já que um
	// candidato pending_auth nunca pode ser o resolvido por senha correta.
	if len(candidates) == 1 && candidates[0].Status == "pending_auth" {
		ctxTenant := db.WithTenant(ctx, candidates[0].TenantID)
		_ = s.repo.WriteLoginAudit(ctxTenant, candidates[0].UserID, LoginAuditPendingAuth)
		return SessionResult{}, ErrAccountPendingAuth
	}

	matchIdx := -1
	var rehash *PasswordRehash
	for i, candidate := range candidates {
		hash, algo := candidate.PasswordHash, candidate.PasswordAlgo
		if hash == "" {
			hash, algo = platformauth.DecoyHash(), platformauth.PasswordAlgoArgon2idV1
		}
		ok, needsRehash, verr := platformauth.VerifyPassword(hash, algo, password)
		if verr != nil || !ok {
			continue
		}
		matchIdx = i
		if needsRehash {
			if newHash, newAlgo, hashErr := platformauth.HashPassword(password); hashErr == nil {
				rehash = &PasswordRehash{Hash: newHash, Algo: newAlgo}
			}
		}
		break
	}

	if len(candidates) == 1 {
		matched := candidates[0]
		ctxTenant := db.WithTenant(ctx, matched.TenantID)
		if matchIdx == -1 {
			_ = s.repo.RecordLoginFailure(ctxTenant, matched.UserID)
			_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditInvalidCredentials)
			return SessionResult{}, ErrInvalidCredentials
		}
		return s.afterPasswordMatch(ctxTenant, matched, companyID, rehash)
	}

	// N > 1 candidatos: sem um match, a tentativa não tem um único tenant a
	// escopar — nenhuma linha de auditoria é gravada (ADR 0048 §5).
	if matchIdx == -1 {
		return SessionResult{}, ErrInvalidCredentials
	}
	matched := candidates[matchIdx]
	ctxTenant := db.WithTenant(ctx, matched.TenantID)
	return s.afterPasswordMatch(ctxTenant, matched, companyID, rehash)
}

func (s *LoginService) afterPasswordMatch(ctxTenant context.Context, matched LoginCandidate, companyID uuid.UUID, rehash *PasswordRehash) (SessionResult, error) {
	if matched.Status == "pending_auth" {
		_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditPendingAuth)
		return SessionResult{}, ErrAccountPendingAuth
	}
	if matched.Locked() {
		_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditLocked)
		return SessionResult{}, ErrAccountLocked
	}
	if matched.Status == "disabled" {
		_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditDisabled)
		return SessionResult{}, ErrAccountDisabled
	}

	subject, err := s.repo.ResolveSubject(ctxTenant, matched.TenantID, matched.UserID.String())
	if err != nil {
		return SessionResult{}, err
	}

	// companyID == uuid.Nil: cliente não informou a empresa (AUTH-01D.0).
	// Senha já comprovada: resolve sozinho com uma única empresa vinculada;
	// com mais de uma, devolve a lista real só agora, nunca antes da senha,
	// para não abrir uma superfície de enumeração nova.
	if companyID == uuid.Nil {
		switch len(subject.CompanyIDs) {
		case 0:
			// #260-A2: tenant sem matriz apta e usuário sem vínculo entra em
			// sessão restrita (só configuração). Tenant com empresa continua
			// negando quem não tem vínculo a nenhum CNPJ.
			return s.restrictedSession(ctxTenant, matched, subject.Roles, rehash)
		case 1:
			companyID = subject.CompanyIDs[0]
		default:
			page, err := s.repo.ListUserCompanies(ctxTenant, matched.UserID, "", maxCompanySelectionItems)
			if err != nil {
				return SessionResult{}, err
			}
			if err := s.repo.RecordLoginSuccess(ctxTenant, matched.UserID, rehash); err != nil {
				return SessionResult{}, err
			}
			_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditCompanySelectionRequired)
			return SessionResult{}, &CompanySelectionRequiredError{Companies: page.Items}
		}
	}

	if !companyAllowed(subject.CompanyIDs, companyID) {
		return SessionResult{}, ErrCompanyNotAllowed
	}

	hasPermission, err := s.repo.HasAnyEffectivePermissionInCompany(ctxTenant, matched.TenantID, matched.UserID, companyID)
	if err != nil {
		return SessionResult{}, err
	}
	if !hasPermission {
		_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditNoPermission)
		return SessionResult{}, ErrNoPermission
	}

	if err := s.repo.RecordLoginSuccess(ctxTenant, matched.UserID, rehash); err != nil {
		return SessionResult{}, err
	}
	if err := s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditSuccess); err != nil {
		return SessionResult{}, err
	}

	return s.issueSession(ctxTenant, matched.TenantID, matched.UserID, companyID, subject.Roles)
}

// restrictedSession emite a sessão sem empresa do estado inicial (#260-A2).
// Só vale quando o tenant realmente não tem matriz apta e o usuário tem ao
// menos uma permissão global (configuração); um tenant com empresa continua
// negando usuário sem vínculo (ErrCompanyNotAllowed).
func (s *LoginService) restrictedSession(ctxTenant context.Context, matched LoginCandidate, roles []string, rehash *PasswordRehash) (SessionResult, error) {
	hasCompany, err := s.repo.TenantHasCompany(ctxTenant)
	if err != nil {
		return SessionResult{}, err
	}
	if hasCompany {
		return SessionResult{}, ErrCompanyNotAllowed
	}
	hasPermission, err := s.repo.HasAnyEffectivePermission(ctxTenant, matched.TenantID, matched.UserID)
	if err != nil {
		return SessionResult{}, err
	}
	if !hasPermission {
		_ = s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditNoPermission)
		return SessionResult{}, ErrNoPermission
	}
	if err := s.repo.RecordLoginSuccess(ctxTenant, matched.UserID, rehash); err != nil {
		return SessionResult{}, err
	}
	if err := s.repo.WriteLoginAudit(ctxTenant, matched.UserID, LoginAuditSuccess); err != nil {
		return SessionResult{}, err
	}
	return s.issueSession(ctxTenant, matched.TenantID, matched.UserID, uuid.Nil, roles)
}

// sessionFinanceScope resolve a lista de empresas financeiramente
// acessíveis (#259) para a sessão: 'global' expõe TODAS as empresas do
// tenant (decisão 4 de docs/design/financeiro-decisoes-2026-12-10.md —
// correção do parecer do Analista sobre fcb2a0b: global não é "as mesmas
// empresas do login", é o tenant inteiro), via
// identity.ListTenantCompanyIDs; 'restricted' expõe só o que está em
// identity.user_finance_company, mesmo que o conjunto não coincida com as
// empresas de login (as duas dimensões são independentes por desenho).
func (s *LoginService) sessionFinanceScope(ctxTenant context.Context, userID uuid.UUID) (FinanceScope, error) {
	scope, err := s.repo.GetUserFinanceScope(ctxTenant, userID)
	if err != nil {
		return FinanceScope{}, err
	}
	if scope.Scope == FinanceScopeGlobal {
		scope.CompanyIDs, err = s.repo.ListTenantCompanyIDs(ctxTenant)
	}
	return scope, err
}

func (s *LoginService) issueSession(ctxTenant context.Context, tenantID, userID, companyID uuid.UUID, roles []string) (SessionResult, error) {
	pver, err := s.repo.PermissionVersion(ctxTenant, tenantID, userID)
	if err != nil {
		return SessionResult{}, err
	}
	financeScope, err := s.sessionFinanceScope(ctxTenant, userID)
	if err != nil {
		return SessionResult{}, err
	}
	permissions, err := s.effectivePermissionKeys(ctxTenant, tenantID, userID, companyID)
	if err != nil {
		return SessionResult{}, err
	}
	if companyID == uuid.Nil {
		permissions = restrictedSessionPermissions(permissions)
	}
	accessToken, accessTTL, err := s.issuer.Issue(ctxTenant, platformauth.TenantAccessClaims{
		UserID: userID, TenantID: tenantID, CompanyID: companyID, Roles: roles, PVer: pver,
	})
	if err != nil {
		return SessionResult{}, fmt.Errorf("%w: %v", platformauth.ErrAuthenticationUnavailable, err)
	}
	refreshToken, err := s.repo.IssueRefreshToken(ctxTenant, userID, companyID, uuid.New(), refreshTokenTTL)
	if err != nil {
		return SessionResult{}, err
	}
	return SessionResult{
		AccessToken:           accessToken,
		AccessTokenExpiresIn:  int(accessTTL.Seconds()),
		RefreshToken:          refreshToken,
		RefreshTokenExpiresIn: int(refreshTokenTTL.Seconds()),
		TokenType:             "Bearer",
		UserID:                userID,
		Roles:                 roles,
		CompanyID:             companyID,
		Permissions:           permissions,
		FinanceCompanyIDs:     financeScope.CompanyIDs,
		FinanceScope:          financeScope.Scope,
	}, nil
}

// effectivePermissionKeys resolve ListEffectivePermissions para companyID e
// devolve as chaves "module:action" já deduplicadas, preferindo o alcance
// "all" quando o mesmo módulo+ação aparece com "own" em outro grupo. companyID
// precisa ser a empresa final da sessão: nunca chamar com a empresa anterior
// a uma troca. uuid.Nil (sessão restrita) resolve só as concessões globais.
func (s *LoginService) effectivePermissionKeys(ctxTenant context.Context, tenantID, userID, companyID uuid.UUID) ([]string, error) {
	grants, err := s.repo.ListEffectivePermissions(ctxTenant, tenantID, userID, companyID)
	if err != nil {
		return nil, err
	}
	scopeByKey := make(map[string]string, len(grants))
	order := make([]string, 0, len(grants))
	for _, grant := range grants {
		key := grant.ModuleCode + ":" + grant.Action
		if existing, ok := scopeByKey[key]; !ok {
			scopeByKey[key] = grant.RecordScope
			order = append(order, key)
		} else if existing != platformauth.RecordScopeAll && grant.RecordScope == platformauth.RecordScopeAll {
			scopeByKey[key] = platformauth.RecordScopeAll
		}
	}
	permissions := make([]string, len(order))
	copy(permissions, order)
	return permissions, nil
}

// restrictedSessionPermissions limita o que a sessão sem empresa declara ao
// cliente: apenas identity.company:read/write. A autorização real é feita pelo
// middleware; isto evita que a UI liste módulos operacionais no estado inicial.
func restrictedSessionPermissions(permissions []string) []string {
	allowed := map[string]struct{}{
		string(platformauth.PermissionIdentityCompanyRead):  {},
		string(platformauth.PermissionIdentityCompanyWrite): {},
	}
	out := make([]string, 0, len(allowed))
	seen := make(map[string]struct{}, len(permissions))
	for _, permission := range permissions {
		if _, ok := allowed[permission]; !ok {
			continue
		}
		if _, dup := seen[permission]; dup {
			continue
		}
		seen[permission] = struct{}{}
		out = append(out, permission)
	}
	return out
}

// Refresh resolve o token cru, detecta reuso (revogando a família inteira) e
// rotaciona para um novo par. Sem companyID, mantém a empresa gravada no
// token anterior; com companyID diferente, valida contra identity.user_company
// antes de emitir.
//
// Rotação perdida dentro de refreshRaceWindow e com a família sadia não é
// reuso: responde ErrRefreshRace (409 REFRESH_RACE) sem revogar nada e sem
// emitir token — o cliente coordena as abas e repete com o token vencedor.
func (s *LoginService) Refresh(ctx context.Context, rawToken string, companyID *uuid.UUID, idempotencyKey string) (SessionResult, error) {
	tokenHash := hashOpaqueToken(rawToken)
	if cached, ok := s.idempotency.Get(idempotencyKey, tokenHash); ok {
		return cached, nil
	}

	record, err := s.repo.ResolveRefreshToken(ctx, rawToken)
	if err != nil {
		return SessionResult{}, ErrRefreshInvalid
	}
	if record.Expired() || record.Revoked() {
		return SessionResult{}, ErrRefreshInvalid
	}

	ctxTenant := db.WithTenant(ctx, record.TenantID)

	if record.Reused() {
		// A segunda aba chega depois de a vencedora já ter rotacionado: o
		// token resolvido já traz rotated_at e a janela decide entre corrida
		// (não revoga) e reuso (revoga + audita).
		if s.refreshRaceAllowed(ctxTenant, record) {
			return SessionResult{}, ErrRefreshRace
		}
		_ = s.repo.RevokeRefreshFamily(ctxTenant, record.FamilyID, "refresh_reuse_detected")
		_ = s.repo.WriteLoginAudit(ctxTenant, record.UserID, LoginAuditRefreshReuseDetect)
		return SessionResult{}, ErrRefreshReuseDetected
	}

	subject, err := s.repo.ResolveSubject(ctxTenant, record.TenantID, record.UserID.String())
	if err != nil {
		return SessionResult{}, err
	}

	finalCompanyID := record.CompanyID
	switch {
	case companyID != nil && *companyID != record.CompanyID:
		if !companyAllowed(subject.CompanyIDs, *companyID) {
			return SessionResult{}, ErrCompanyNotAllowed
		}
		finalCompanyID = *companyID
	case companyID == nil && finalCompanyID == uuid.Nil && len(subject.CompanyIDs) == 1:
		// #260-A2: a sessão restrita cujo gestor passou a ter exatamente um
		// vínculo (cadastro da primeira matriz) é promovida no refresh, sem
		// novo login. Com mais de um vínculo, o cliente precisa escolher.
		finalCompanyID = subject.CompanyIDs[0]
	}

	// Permissão efetiva revalidada na empresa que irá para o token, antes de
	// rotacionar: remover o último grupo/permissão invalida a sessão mesmo que
	// o cliente chegue ao refresh antes de o middleware ver o `pver`
	// divergente (ADR 0056 §3/§4, rework #146). Sem empresa (sessão restrita),
	// exige ao menos uma permissão global do tenant.
	var hasPermission bool
	if finalCompanyID == uuid.Nil {
		hasPermission, err = s.repo.HasAnyEffectivePermission(ctxTenant, record.TenantID, record.UserID)
	} else {
		hasPermission, err = s.repo.HasAnyEffectivePermissionInCompany(ctxTenant, record.TenantID, record.UserID, finalCompanyID)
	}
	if err != nil {
		return SessionResult{}, err
	}
	if !hasPermission {
		_ = s.repo.RevokeRefreshFamily(ctxTenant, record.FamilyID, "no_permission")
		_ = s.repo.WriteLoginAudit(ctxTenant, record.UserID, LoginAuditNoPermission)
		return SessionResult{}, ErrNoPermission
	}

	rawNext, err := s.repo.RotateRefreshToken(ctxTenant, record, finalCompanyID, refreshTokenTTL)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenAlreadyRotated) {
			// Corrida contra outra rotação concorrente do mesmo token: o
			// UPDATE condicional perdeu porque a vencedora marcou rotated_at
			// (ou revogou a linha) entre a resolução acima e o UPDATE. Reler
			// a linha diz qual dos dois casos é e se a rotação é recente.
			raced, rerr := s.repo.ResolveRefreshToken(ctx, rawToken)
			if rerr == nil && raced.Revoked() {
				// Revogada por logout/revoke/reuso no intervalo: não é
				// corrida nem reuso novo; a sessão simplesmente não vale mais.
				return SessionResult{}, ErrRefreshInvalid
			}
			if rerr == nil && s.refreshRaceAllowed(ctxTenant, raced) {
				return SessionResult{}, ErrRefreshRace
			}
			_ = s.repo.RevokeRefreshFamily(ctxTenant, record.FamilyID, "refresh_reuse_detected")
			_ = s.repo.WriteLoginAudit(ctxTenant, record.UserID, LoginAuditRefreshReuseDetect)
			return SessionResult{}, ErrRefreshReuseDetected
		}
		return SessionResult{}, err
	}

	pver, err := s.repo.PermissionVersion(ctxTenant, record.TenantID, record.UserID)
	if err != nil {
		return SessionResult{}, err
	}
	// finalCompanyID, nunca record.CompanyID: a empresa pode ter trocado neste
	// mesmo refresh, e as permissões expostas não podem ficar presas na
	// empresa anterior.
	permissions, err := s.effectivePermissionKeys(ctxTenant, record.TenantID, record.UserID, finalCompanyID)
	if err != nil {
		return SessionResult{}, err
	}
	financeScope, err := s.sessionFinanceScope(ctxTenant, record.UserID)
	if err != nil {
		return SessionResult{}, err
	}
	if finalCompanyID == uuid.Nil {
		// Mesmo filtro do login/ativação: refresh que segue restrito anuncia
		// somente identity.company:read/write (#260-A2 / parecer 7bed51d).
		permissions = restrictedSessionPermissions(permissions)
	}
	accessToken, accessTTL, err := s.issuer.Issue(ctxTenant, platformauth.TenantAccessClaims{
		UserID: record.UserID, TenantID: record.TenantID, CompanyID: finalCompanyID, Roles: subject.Roles, PVer: pver,
	})
	if err != nil {
		return SessionResult{}, fmt.Errorf("%w: %v", platformauth.ErrAuthenticationUnavailable, err)
	}

	result := SessionResult{
		AccessToken:           accessToken,
		AccessTokenExpiresIn:  int(accessTTL.Seconds()),
		RefreshToken:          rawNext,
		RefreshTokenExpiresIn: int(refreshTokenTTL.Seconds()),
		TokenType:             "Bearer",
		UserID:                record.UserID,
		Roles:                 subject.Roles,
		CompanyID:             finalCompanyID,
		Permissions:           permissions,
		FinanceCompanyIDs:     financeScope.CompanyIDs,
		FinanceScope:          financeScope.Scope,
	}
	if idempotencyKey != "" {
		s.idempotency.Put(idempotencyKey, tokenHash, result)
	}
	return result, nil
}

// refreshRaceAllowed responde se a rotação já ocorrida deve ser tratada como
// corrida benigna (409 REFRESH_RACE) em vez de reuso. Consulta a família só
// quando a janela já bate — o caminho normal (token ainda válido) não paga
// essa query. Erro ao consultar a família ou família revogada cai em reuso:
// fail-closed, nunca deixa de revogar por falta de informação.
func (s *LoginService) refreshRaceAllowed(ctxTenant context.Context, rec RefreshRecord) bool {
	now := time.Now().UTC()
	if rec.RotatedAt == nil || rec.RevokedAt != nil {
		return false
	}
	if !rec.RotatedWithin(now, refreshRaceWindow) {
		return false
	}
	familyRevoked, err := s.repo.RefreshFamilyRevoked(ctxTenant, rec.FamilyID)
	if err != nil {
		return false
	}
	return isRefreshRace(rec, familyRevoked, now)
}

// Logout revoga a família do refresh token informado. Token desconhecido,
// já revogado ou pertencente a outro usuário também responde com sucesso sem
// revogar nada (logout é idempotente por natureza e authenticatedUserID
// impede que um access token revogue a sessão de outro usuário apenas por
// conhecer o valor de um refresh token).
func (s *LoginService) Logout(ctx context.Context, authenticatedUserID uuid.UUID, rawRefreshToken string) error {
	record, err := s.repo.ResolveRefreshToken(ctx, rawRefreshToken)
	if err != nil {
		return nil
	}
	if record.UserID != authenticatedUserID {
		return nil
	}
	ctxTenant := db.WithTenant(ctx, record.TenantID)
	if record.Revoked() {
		return nil
	}
	if err := s.repo.RevokeRefreshFamily(ctxTenant, record.FamilyID, "logout"); err != nil {
		return err
	}
	return s.repo.WriteLoginAudit(ctxTenant, record.UserID, LoginAuditLogout)
}

// Revoke exige a senha atual do usuário já autenticado e revoga todas as
// famílias de refresh token (todas as sessões, todos os dispositivos). ctx
// precisa carregar o tenant já resolvido pelo middleware de autenticação.
func (s *LoginService) Revoke(ctx context.Context, userID uuid.UUID, password string) error {
	hash, algo, err := s.repo.PasswordHashForUser(ctx, userID)
	if err != nil {
		return err
	}
	if hash == "" {
		hash, algo = platformauth.DecoyHash(), platformauth.PasswordAlgoArgon2idV1
	}
	ok, _, verr := platformauth.VerifyPassword(hash, algo, password)
	if verr != nil || !ok {
		return ErrInvalidCredentials
	}
	if err := s.repo.RevokeAllRefreshTokens(ctx, userID, "revoke"); err != nil {
		return err
	}
	return s.repo.WriteLoginAudit(ctx, userID, LoginAuditRevoke)
}

// CompleteBootstrap consome o token de bootstrap/convite, ativa a senha e
// devolve uma sessão (login automático), igual ao corpo de POST /v1/auth/login.
func (s *LoginService) CompleteBootstrap(ctx context.Context, rawToken, password string, companyID uuid.UUID) (SessionResult, error) {
	return s.completeCredential(ctx, rawToken, "bootstrap", password, companyID)
}

// CompleteRecovery tem a mesma semântica de CompleteBootstrap, mas não altera
// o status do usuário (já era active).
func (s *LoginService) CompleteRecovery(ctx context.Context, rawToken, password string, companyID uuid.UUID) (SessionResult, error) {
	return s.completeCredential(ctx, rawToken, "recovery", password, companyID)
}

// completeCredential resolve companyID antes de consumir o token (fatia 2 da
// fila RBAC/Acessos, decisão do Ronaldo, 07/12/2026): companyID == uuid.Nil
// espelha AUTH-01D.0 — resolve sozinho com uma única empresa vinculada, ou
// devolve *CompanySelectionRequiredError com a lista real quando há mais de
// uma, sem gravar senha nem marcar o token como consumido (a pessoa reenvia o
// mesmo POST com companyId escolhido, usando o mesmo token ainda válido).
func (s *LoginService) completeCredential(ctx context.Context, rawToken, purpose, password string, companyID uuid.UUID) (SessionResult, error) {
	// D-PWD1 (decisão do Ronaldo, 07/12/2026): validado antes de qualquer
	// I/O com o token — não depende do estado do token nem o consome.
	if err := validatePassword(password); err != nil {
		return SessionResult{}, err
	}

	info, err := s.repo.PeekCredentialToken(ctx, rawToken)
	if err != nil {
		return SessionResult{}, err
	}
	if info.Purpose != purpose {
		return SessionResult{}, ErrCredentialTokenNotFound
	}
	if info.ConsumedAt != nil {
		return SessionResult{}, ErrCredentialTokenConsumed
	}
	if !info.ExpiresAt.After(time.Now().UTC()) {
		return SessionResult{}, ErrCredentialTokenExpired
	}

	// ResolveSubject exige status 'active' e auth_subject gravado — nenhum dos
	// dois existe ainda num pending_auth (só são gravados em
	// identity.complete_credential). LinkedCompanyIDs lê identity.user_company
	// diretamente, sem essas exigências, para poder resolver/validar companyId
	// antes de consumir o token.
	ctxTenant := db.WithTenant(ctx, info.TenantID)
	linkedCompanyIDs, err := s.repo.LinkedCompanyIDs(ctxTenant, info.UserID)
	if err != nil {
		return SessionResult{}, err
	}

	restricted := false
	if companyID == uuid.Nil {
		switch len(linkedCompanyIDs) {
		case 0:
			// #260-A2: tenant sem matriz apta e gestor ainda sem vínculo ativa
			// a senha numa sessão restrita. Tenant com empresa continua
			// negando quem não tem vínculo a nenhum CNPJ.
			hasCompany, err := s.repo.TenantHasCompany(ctxTenant)
			if err != nil {
				return SessionResult{}, err
			}
			if hasCompany {
				return SessionResult{}, ErrCompanyNotAllowed
			}
			restricted = true
		case 1:
			companyID = linkedCompanyIDs[0]
		default:
			page, err := s.repo.ListUserCompanies(ctxTenant, info.UserID, "", maxCompanySelectionItems)
			if err != nil {
				return SessionResult{}, err
			}
			return SessionResult{}, &CompanySelectionRequiredError{Companies: page.Items}
		}
	}
	if !restricted && !companyAllowed(linkedCompanyIDs, companyID) {
		return SessionResult{}, ErrCompanyNotAllowed
	}

	hash, algo, err := platformauth.HashPassword(password)
	if err != nil {
		return SessionResult{}, err
	}
	// CompleteCredential (identity.complete_credential) revalida consumed_at/
	// expires_at sob FOR UPDATE: a corrida contra outra ativação concorrente do
	// mesmo token continua coberta mesmo após o peek acima.
	tenantID, userID, err := s.repo.CompleteCredential(ctx, rawToken, purpose, hash, algo)
	if err != nil {
		return SessionResult{}, err
	}
	ctxTenant = db.WithTenant(ctx, tenantID)

	// Só agora (status já 'active', auth_subject já gravado) ResolveSubject
	// enxerga o usuário — é dele que vem Roles para o token emitido.
	subject, err := s.repo.ResolveSubject(ctxTenant, tenantID, userID.String())
	if err != nil {
		return SessionResult{}, err
	}

	// Bootstrap/recovery também passa pela permissão efetiva da empresa que
	// será gravada no token: ninguém ativa senha para sair com sessão sem
	// acesso (ADR 0056 §4, rework #146). Na sessão restrita (#260-A2) a
	// checagem é tenant-wide (concessões globais de configuração).
	var hasPermission bool
	if restricted {
		hasPermission, err = s.repo.HasAnyEffectivePermission(ctxTenant, tenantID, userID)
	} else {
		hasPermission, err = s.repo.HasAnyEffectivePermissionInCompany(ctxTenant, tenantID, userID, companyID)
	}
	if err != nil {
		return SessionResult{}, err
	}
	if !hasPermission {
		_ = s.repo.WriteLoginAudit(ctxTenant, userID, LoginAuditNoPermission)
		return SessionResult{}, ErrNoPermission
	}
	if err := s.repo.WriteLoginAudit(ctxTenant, userID, LoginAuditSuccess); err != nil {
		return SessionResult{}, err
	}
	return s.issueSession(ctxTenant, tenantID, userID, companyID, subject.Roles)
}
