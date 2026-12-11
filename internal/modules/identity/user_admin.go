package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Ciclo de vida administrativo de usuário (RBAC-01C, follow-up #148 do
// RBAC-01B/#146): criação direta via convite, edição de nome/status e
// reenvio de convite. Toda escrita passa por WithTenantTx (RLS) ou pela
// função SECURITY DEFINER com guarda de tenant da migration 0056; nenhuma
// delas aceita tenant vindo de header ou corpo.

const (
	maxAccessUserNameLen  = 160
	maxAccessUserGroups   = 50
	bootstrapInviteTTL    = 7 * 24 * time.Hour
	credentialPurposeBoot = "bootstrap"
)

var (
	// ErrAccessUserInvalid: e-mail/nome/grupo fora do contrato.
	ErrAccessUserInvalid = errors.New("usuário inválido")
	// ErrAccessUserVersionConflict: a versão enviada no PATCH não é a vigente.
	ErrAccessUserVersionConflict = errors.New("usuário alterado por outra sessão")
	// ErrAccessUserEmailTaken: e-mail já cadastrado no tenant (colisão real,
	// não replay da mesma Idempotency-Key).
	ErrAccessUserEmailTaken = errors.New("e-mail já cadastrado no tenant")
	// ErrAccessUserStatusInvalid: status fora do conjunto administrável por
	// esta API (apenas active/disabled; pending_auth só existe antes do
	// bootstrap, nunca é alvo de PATCH).
	ErrAccessUserStatusInvalid = errors.New("status inválido para administração direta")
	// ErrInviteNotPending: reenvio de convite só vale para usuário ainda
	// pending_auth — usuário já ativo não tem convite a reenviar.
	ErrInviteNotPending = errors.New("usuário não está com convite pendente")
	// ErrAccessUserPendingActivation: redefinição de senha por administrador
	// (fatia 3, decisão do Ronaldo, 07/12/2026) só vale para usuário que já
	// completou o bootstrap — pending_auth não tem senha a redefinir, o
	// caminho correto é reenviar o convite.
	ErrAccessUserPendingActivation = errors.New("usuário pendente de ativação não pode ter senha redefinida pelo administrador")
)

// AccessUserGroupInput é um vínculo pedido na criação administrativa de
// usuário: mesma forma de PUT /v1/identity/users/{id}/groups/{groupId}.
type AccessUserGroupInput struct {
	GroupID   uuid.UUID
	CompanyID *uuid.UUID
}

// CreateAccessUserResult é a resposta de POST /v1/identity/users: o token de
// bootstrap aparece só nesta chamada (e no replay idempotente dela), nunca
// em GET — mesma garantia de POST /v1/auth/invite.
type CreateAccessUserResult struct {
	User           AccessUser
	BootstrapToken string
}

func validateAccessUserEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") || strings.ContainsAny(email, " \t\n") {
		return "", fmt.Errorf("%w: email inválido", ErrAccessUserInvalid)
	}
	return email, nil
}

func validateAccessUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxAccessUserNameLen {
		return "", fmt.Errorf("%w: name obrigatório com até %d caracteres", ErrAccessUserInvalid, maxAccessUserNameLen)
	}
	return name, nil
}

// CreateAccessUserIdempotent cria um usuário pending_auth e emite o token de
// bootstrap (mesmo fluxo de identity.create_invite), opcionalmente já
// vinculado a grupos de acesso informados pelo chamador. actorGrants é a
// regra de subconjunto do ADR 0056 §2 (rework #146): o administrador só
// atribui o que ele próprio cobre, na empresa do vínculo. A Idempotency-Key
// é persistida em identity.group_mutation_idempotency (tabela compartilhada,
// migration 0055): replay com o mesmo corpo devolve o mesmo usuário e o
// MESMO bootstrapToken já emitido; replay da mesma chave com corpo diferente
// falha com ErrGroupIdempotencyConflict, sem criar nada.
//
// financeScope/financeCompanyIDs (#259, item 4 do reteste d9e2d9f, "no mesmo
// cadastro"): quando financeScope != "", o escopo financeiro é gravado na
// MESMA transação da criação, fechando a janela em que o usuário nasce
// "global" (default da migration 0073) e fica assim até um PUT
// .../finance-scope separado. financeScope == "" preserva o comportamento
// anterior (compatibilidade com chamadores que não enviam o campo): o
// usuário nasce com o default da função identity.create_invite ("global").
// actorUserID é exigido só quando financeScope != "", para aplicar a mesma
// regra de subconjunto de SetUserFinanceScope/ensureFinanceScopeNoEscalation
// — o administrador não cria um usuário com escopo financeiro maior que o
// próprio.
func (r *Repository) CreateAccessUserIdempotent(ctx context.Context, idempotencyKey, email, name string, groups []AccessUserGroupInput, actorGrants ActorGrantSet, actorUserID uuid.UUID, financeScope string, financeCompanyIDs []uuid.UUID) (CreateAccessUserResult, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CreateAccessUserResult{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return CreateAccessUserResult{}, ErrAccessUserInvalid
	}
	email, err = validateAccessUserEmail(email)
	if err != nil {
		return CreateAccessUserResult{}, err
	}
	name, err = validateAccessUserName(name)
	if err != nil {
		return CreateAccessUserResult{}, err
	}
	if len(groups) > maxAccessUserGroups {
		return CreateAccessUserResult{}, fmt.Errorf("%w: no máximo %d grupos por usuário", ErrAccessUserInvalid, maxAccessUserGroups)
	}

	// financeScope opcional (#259, item 4): validado e normalizado ANTES de
	// qualquer escrita, mesmas regras de SetUserFinanceScope — só que aqui o
	// "alvo" ainda não existe, então a regra de subconjunto compara direto
	// contra o alcance do ator (não há escopo atual do alvo a proteger).
	wantsFinanceScope := strings.TrimSpace(financeScope) != ""

	// Política fail-closed decidida pelo Líder (#259, reteste r4, P1): quando
	// financeScope vem omitido, o gestor restrito não pode mais produzir um
	// usuário global pelo default da migration 0073. Gestor global omitindo
	// continua criando global (comportamento antigo preservado). Gestor
	// restrito omitindo grava explicitamente restricted com lista vazia.
	if !wantsFinanceScope && actorUserID != uuid.Nil {
		actorScope, err := r.GetUserFinanceScope(ctx, actorUserID)
		if err != nil {
			return CreateAccessUserResult{}, err
		}
		if actorScope.Scope != FinanceScopeGlobal {
			wantsFinanceScope = true
			financeScope = FinanceScopeRestricted
			financeCompanyIDs = nil
		}
	}

	var normalizedFinanceCompanyIDs []uuid.UUID
	if wantsFinanceScope {
		if financeScope != FinanceScopeGlobal && financeScope != FinanceScopeRestricted {
			return CreateAccessUserResult{}, fmt.Errorf("%w: financeScope deve ser global ou restricted", ErrFinanceScopeInvalid)
		}
		if len(financeCompanyIDs) > maxFinanceScopeCompanies {
			return CreateAccessUserResult{}, fmt.Errorf("%w: no máximo %d empresas", ErrFinanceScopeInvalid, maxFinanceScopeCompanies)
		}
		normalized, err := normalizeFinanceScopeCompanies(financeCompanyIDs)
		if err != nil {
			return CreateAccessUserResult{}, err
		}
		normalizedFinanceCompanyIDs = normalized
		for _, companyID := range normalizedFinanceCompanyIDs {
			if err := r.ensureCompanyInTenant(ctx, tenantID, companyID); err != nil {
				return CreateAccessUserResult{}, err
			}
		}
		if actorUserID == uuid.Nil {
			return CreateAccessUserResult{}, fmt.Errorf("administrador sem usuário no contexto para financeScope")
		}
		actorScope, err := r.GetUserFinanceScope(ctx, actorUserID)
		if err != nil {
			return CreateAccessUserResult{}, err
		}
		// Alvo ainda não existe: equivale a um alvo recém-nascido "global" sem
		// empresa (o default da criação sem financeScope), então a checagem de
		// "alvo já mais amplo" de ensureFinanceScopeNoEscalation não se aplica
		// — comparamos só o pedido contra o alcance do ator.
		if err := ensureFinanceScopeNoEscalation(actorScope, FinanceScope{Scope: FinanceScopeRestricted}, financeScope, normalizedFinanceCompanyIDs); err != nil {
			return CreateAccessUserResult{}, err
		}
	}

	// Regra de subconjunto validada ANTES de qualquer escrita: o
	// administrador não cria usuário com acesso acima do próprio (mesma
	// regra de PUT .../groups/{groupId}). Precisa da matriz de cada grupo,
	// lida sob RLS fora da transação de criação.
	type plannedGroup struct {
		input       AccessUserGroupInput
		permissions []GroupPermission
	}
	planned := make([]plannedGroup, 0, len(groups))
	seenGroups := make(map[uuid.UUID]struct{}, len(groups))
	for _, g := range groups {
		if g.GroupID == uuid.Nil {
			return CreateAccessUserResult{}, fmt.Errorf("%w: groupId obrigatório", ErrAccessUserInvalid)
		}
		if _, dup := seenGroups[g.GroupID]; dup {
			return CreateAccessUserResult{}, fmt.Errorf("%w: grupo duplicado", ErrAccessUserInvalid)
		}
		seenGroups[g.GroupID] = struct{}{}
		group, err := r.GetAccessGroup(ctx, g.GroupID)
		if err != nil {
			return CreateAccessUserResult{}, err
		}
		if group.Archived() {
			return CreateAccessUserResult{}, ErrAccessGroupArchived
		}
		permissions, err := r.ListGroupPermissions(ctx, g.GroupID)
		if err != nil {
			return CreateAccessUserResult{}, err
		}
		if err := actorGrants.CoversPermissions(permissions, g.CompanyID); err != nil {
			return CreateAccessUserResult{}, err
		}
		// Fatia 1 da fila RBAC/Financeiro (decisão do Ronaldo, 07/12/2026):
		// empresa de outro tenant falha com o mesmo ErrCompanyNotAllowed do
		// login (403), validado antes de qualquer escrita — não o 400
		// genérico que a FK de identity.create_invite devolveria.
		if g.CompanyID != nil && *g.CompanyID != uuid.Nil {
			if err := r.ensureCompanyInTenant(ctx, tenantID, *g.CompanyID); err != nil {
				return CreateAccessUserResult{}, err
			}
		}
		planned = append(planned, plannedGroup{input: g, permissions: permissions})
	}

	const operation = "create_access_user"
	type fingerprintGroup struct {
		GroupID   string  `json:"groupId"`
		CompanyID *string `json:"companyId,omitempty"`
	}
	fingerprintGroups := make([]fingerprintGroup, 0, len(groups))
	for _, g := range groups {
		fg := fingerprintGroup{GroupID: g.GroupID.String()}
		if g.CompanyID != nil {
			company := g.CompanyID.String()
			fg.CompanyID = &company
		}
		fingerprintGroups = append(fingerprintGroups, fg)
	}
	fingerprintFinanceCompanyIDs := make([]string, len(normalizedFinanceCompanyIDs))
	for i, id := range normalizedFinanceCompanyIDs {
		fingerprintFinanceCompanyIDs[i] = id.String()
	}
	hash := mutationRequestHash(operation, struct {
		Email             string             `json:"email"`
		Name              string             `json:"name"`
		Groups            []fingerprintGroup `json:"groups"`
		FinanceScope      string             `json:"financeScope"`
		FinanceCompanyIDs []string           `json:"financeCompanyIds"`
	}{email, name, fingerprintGroups, financeScope, fingerprintFinanceCompanyIDs})

	var result CreateAccessUserResult
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.group_mutation_idempotency (tenant_id, idempotency_key, operation, request_hash)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, key, operation, hash); err != nil {
			return fmt.Errorf("reservar idempotência de usuário: %w", err)
		}
		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotência de usuário: %w", err)
		}
		if storedOperation != operation || storedHash != hash {
			return ErrGroupIdempotencyConflict
		}
		if cachedResult != nil {
			return json.Unmarshal(cachedResult, &result)
		}

		// Empresas dos vínculos pedidos: identity.create_invite já grava
		// identity.user_company junto com o usuário e os papéis legados, na
		// mesma transação SECURITY DEFINER (migration 0041). Sem isto, o
		// usuário era criado com grupo/company_id em identity.user_group mas
		// ZERO linhas em identity.user_company, e o bootstrap/login seguinte
		// falhava com 403 COMPANY_NOT_ALLOWED mesmo com o vínculo de grupo
		// correto (evidência CI/CD, API 455811c/Goose 64).
		companySet := make(map[uuid.UUID]struct{}, len(groups))
		companyIDs := make([]uuid.UUID, 0, len(groups))
		for _, g := range groups {
			if g.CompanyID == nil || *g.CompanyID == uuid.Nil {
				continue
			}
			if _, dup := companySet[*g.CompanyID]; dup {
				continue
			}
			companySet[*g.CompanyID] = struct{}{}
			companyIDs = append(companyIDs, *g.CompanyID)
		}

		var userID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT user_id FROM identity.create_invite($1, $2, $3, $4, $5)`,
			tenantID, email, name, []string{}, companyIDs).Scan(&userID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrAccessUserEmailTaken
			}
			return fmt.Errorf("criar usuário: %w", err)
		}

		for _, g := range planned {
			if _, err := tx.Exec(ctx, `
				INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING`,
				tenantID, userID, g.input.GroupID, g.input.CompanyID); err != nil {
				return fmt.Errorf("vincular grupo do novo usuário: %w", err)
			}
		}

		if wantsFinanceScope {
			if _, err := tx.Exec(ctx, `
				SELECT out_user_id, out_finance_scope, out_permission_version
				  FROM identity.set_user_finance_scope($1, $2, $3, $4)`,
				tenantID, userID, financeScope, normalizedFinanceCompanyIDs); err != nil {
				return fmt.Errorf("gravar escopo financeiro do novo usuário: %w", err)
			}
		}

		raw, hashedToken, err := generateOpaqueToken()
		if err != nil {
			return fmt.Errorf("gerar token de bootstrap: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.credential_token (tenant_id, user_id, token_hash, purpose, expires_at)
			VALUES ($1, $2, $3, $4, $5)`,
			tenantID, userID, hashedToken, credentialPurposeBoot, time.Now().UTC().Add(bootstrapInviteTTL)); err != nil {
			return fmt.Errorf("emitir token de bootstrap: %w", err)
		}

		user, err := r.loadAccessUserTx(ctx, tx, tenantID, userID)
		if err != nil {
			return err
		}
		result = CreateAccessUserResult{User: user, BootstrapToken: raw}

		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("serializar replay de usuário: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE identity.group_mutation_idempotency
			   SET result = $3
			 WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key, encoded); err != nil {
			return fmt.Errorf("gravar replay de usuário: %w", err)
		}
		return nil
	})
	if err != nil {
		return CreateAccessUserResult{}, err
	}
	return result, nil
}

func (r *Repository) loadAccessUserTx(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID) (AccessUser, error) {
	var user AccessUser
	if err := tx.QueryRow(ctx, `
		SELECT id, email, name, status, permission_version, version
		  FROM identity.app_user
		 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).
		Scan(&user.ID, &user.Email, &user.Name, &user.Status, &user.PermissionVersion, &user.Version); err != nil {
		return AccessUser{}, fmt.Errorf("carregar usuário criado: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT g.id, g.code, g.name, ug.company_id
		  FROM identity.user_group AS ug
		  JOIN identity.access_group AS g
		    ON g.tenant_id = ug.tenant_id AND g.id = ug.group_id
		 WHERE ug.tenant_id = $1 AND ug.user_id = $2
		 ORDER BY g.code`, tenantID, userID)
	if err != nil {
		return AccessUser{}, fmt.Errorf("carregar grupos do usuário criado: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var link UserGroupLink
		if err := rows.Scan(&link.GroupID, &link.GroupCode, &link.GroupName, &link.CompanyID); err != nil {
			return AccessUser{}, err
		}
		user.Groups = append(user.Groups, link)
	}
	return user, rows.Err()
}

// PatchAccessUser altera name e/ou status (active/disabled) de um usuário do
// tenant, exigindo a versão vigente (concorrência otimista, migration 0056).
// Pelo menos um dos dois precisa ser informado — renomear sem mudar status é
// válido (contrato identity-rbac-admin-v1: "name e/ou status"; migration
// 0068 corrige identity.update_user_admin para não exigir status quando
// ausente). status != "" precisa ser "active" ou "disabled": pending_auth só
// é alcançado pelo convite, nunca por este endpoint. Desativar incrementa
// permission_version na mesma transação (o próximo clique com o token antigo
// vira 403 PERMISSION_VERSION_MISMATCH e a família de refresh é revogada,
// ADR 0056 §3); o chamador HTTP ainda chama RevokeAllRefreshTokens para
// encerrar a sessão de imediato, sem esperar o próximo clique.
func (r *Repository) PatchAccessUser(ctx context.Context, userID uuid.UUID, name *string, status string, expectedVersion int) (AccessUser, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessUser{}, err
	}
	if expectedVersion < 1 {
		return AccessUser{}, fmt.Errorf("%w: version obrigatória", ErrAccessUserInvalid)
	}
	var namePtr *string
	if name != nil {
		trimmed, err := validateAccessUserName(*name)
		if err != nil {
			return AccessUser{}, err
		}
		namePtr = &trimmed
	}
	if status != "" && status != "active" && status != "disabled" {
		return AccessUser{}, ErrAccessUserStatusInvalid
	}
	if namePtr == nil && status == "" {
		return AccessUser{}, fmt.Errorf("%w: informe name e/ou status", ErrAccessUserInvalid)
	}
	var statusPtr *string
	if status != "" {
		statusPtr = &status
	}

	var user AccessUser
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var id uuid.UUID
		var email, returnedName, returnedStatus string
		var version, permissionVersion int
		scanErr := tx.QueryRow(ctx, `
			SELECT id, email, name, status, version, permission_version
			  FROM identity.update_user_admin($1, $2, $3, $4, $5)`,
			tenantID, userID, namePtr, statusPtr, expectedVersion).
			Scan(&id, &email, &returnedName, &returnedStatus, &version, &permissionVersion)
		if scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return errUserUpdateNoRows
			}
			return fmt.Errorf("atualizar usuário: %w", scanErr)
		}
		user = AccessUser{ID: id, Email: email, Name: returnedName, Status: returnedStatus,
			Version: version, PermissionVersion: permissionVersion}
		links, err := r.listUserGroupsTx(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		user.Groups = links
		return nil
	})
	if errors.Is(err, errUserUpdateNoRows) {
		if _, getErr := r.ensureUserExistsErr(ctx, tenantID, userID); getErr != nil {
			return AccessUser{}, getErr
		}
		return AccessUser{}, ErrAccessUserVersionConflict
	}
	if err != nil {
		return AccessUser{}, err
	}
	return user, nil
}

var errUserUpdateNoRows = errors.New("identity: update_user_admin sem linha afetada")

func (r *Repository) ensureUserExistsErr(ctx context.Context, tenantID, userID uuid.UUID) (bool, error) {
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return false, err
	}
	return true, nil
}

func (r *Repository) listUserGroupsTx(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID) ([]UserGroupLink, error) {
	rows, err := tx.Query(ctx, `
		SELECT g.id, g.code, g.name, ug.company_id
		  FROM identity.user_group AS ug
		  JOIN identity.access_group AS g
		    ON g.tenant_id = ug.tenant_id AND g.id = ug.group_id
		 WHERE ug.tenant_id = $1 AND ug.user_id = $2
		 ORDER BY g.code`, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("carregar grupos do usuário: %w", err)
	}
	defer rows.Close()
	var links []UserGroupLink
	for rows.Next() {
		var link UserGroupLink
		if err := rows.Scan(&link.GroupID, &link.GroupCode, &link.GroupName, &link.CompanyID); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

// ResendInvite emite um novo token de bootstrap para um usuário ainda
// pending_auth, invalidando qualquer token anterior não consumido (migration
// 0056, identity.invalidate_credential_tokens): nunca mais de um link válido
// de uma vez, e o link antigo compartilhado por engano deixa de funcionar.
func (r *Repository) ResendInvite(ctx context.Context, userID uuid.UUID) (string, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", err
	}
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return "", err
	}
	status, err := r.OwnerStatus(ctx, userID)
	if err != nil {
		return "", err
	}
	if status != "pending_auth" {
		return "", ErrInviteNotPending
	}
	var raw string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			SELECT identity.invalidate_credential_tokens($1, $2, $3)`,
			tenantID, userID, credentialPurposeBoot); err != nil {
			return fmt.Errorf("invalidar convites anteriores: %w", err)
		}
		rawToken, hashedToken, err := generateOpaqueToken()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.credential_token (tenant_id, user_id, token_hash, purpose, expires_at)
			VALUES ($1, $2, $3, $4, $5)`,
			tenantID, userID, hashedToken, credentialPurposeBoot, time.Now().UTC().Add(bootstrapInviteTTL)); err != nil {
			return fmt.Errorf("emitir novo token de bootstrap: %w", err)
		}
		raw = rawToken
		return nil
	})
	if err != nil {
		return "", err
	}
	return raw, nil
}

// DeactivateUser desativa (status = disabled) e revoga todas as famílias de
// refresh, encerrando a sessão de imediato (critério de aceite da #148). A
// versão enviada é a mesma concorrência otimista do PATCH.
func (r *Repository) DeactivateUser(ctx context.Context, userID uuid.UUID, expectedVersion int) (AccessUser, error) {
	user, err := r.PatchAccessUser(ctx, userID, nil, "disabled", expectedVersion)
	if err != nil {
		return AccessUser{}, err
	}
	if err := r.RevokeAllRefreshTokens(ctx, userID, "user_disabled"); err != nil {
		return AccessUser{}, fmt.Errorf("revogar sessões do usuário desativado: %w", err)
	}
	return user, nil
}

// ReactivateUser devolve o usuário a active. Não emite novo token nem exige
// novo convite: a senha já definida continua válida.
func (r *Repository) ReactivateUser(ctx context.Context, userID uuid.UUID, expectedVersion int) (AccessUser, error) {
	return r.PatchAccessUser(ctx, userID, nil, "active", expectedVersion)
}

// AdminResetPassword (fatia 3 da fila RBAC/Acessos, decisão do Ronaldo,
// 07/12/2026) redefine a senha de um usuário sem o token de bootstrap/
// recuperação, exigindo a versão vigente (mesma concorrência otimista do
// PATCH). passwordHash/passwordAlgo já vêm calculados pelo chamador HTTP
// (validatePassword + platformauth.HashPassword) — este método só persiste.
// A função SECURITY DEFINER (migration 0067) recusa usuário pending_auth com
// ERRCODE P0002 e bumpa permission_version; o chamador ainda revoga as
// famílias de refresh explicitamente, mesmo padrão de DeactivateUser, para
// encerrar a sessão antiga de imediato.
func (r *Repository) AdminResetPassword(ctx context.Context, userID uuid.UUID, expectedVersion int, passwordHash, passwordAlgo string) (AccessUser, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessUser{}, err
	}
	if expectedVersion < 1 {
		return AccessUser{}, fmt.Errorf("%w: version obrigatória", ErrAccessUserInvalid)
	}

	var user AccessUser
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var id uuid.UUID
		var email, returnedName, returnedStatus string
		var version, permissionVersion int
		scanErr := tx.QueryRow(ctx, `
			SELECT id, email, name, status, version, permission_version
			  FROM identity.admin_reset_password($1, $2, $3, $4, $5)`,
			tenantID, userID, expectedVersion, passwordHash, passwordAlgo).
			Scan(&id, &email, &returnedName, &returnedStatus, &version, &permissionVersion)
		if scanErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(scanErr, &pgErr) && pgErr.Code == "P0002" {
				return ErrAccessUserPendingActivation
			}
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return errUserUpdateNoRows
			}
			return fmt.Errorf("redefinir senha: %w", scanErr)
		}
		user = AccessUser{ID: id, Email: email, Name: returnedName, Status: returnedStatus,
			Version: version, PermissionVersion: permissionVersion}
		links, err := r.listUserGroupsTx(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		user.Groups = links
		return nil
	})
	if errors.Is(err, errUserUpdateNoRows) {
		if _, getErr := r.ensureUserExistsErr(ctx, tenantID, userID); getErr != nil {
			return AccessUser{}, getErr
		}
		return AccessUser{}, ErrAccessUserVersionConflict
	}
	if err != nil {
		return AccessUser{}, err
	}
	if err := r.RevokeAllRefreshTokens(ctx, userID, "admin_password_reset"); err != nil {
		return AccessUser{}, fmt.Errorf("revogar sessões após redefinir senha: %w", err)
	}
	return user, nil
}

// GetAccessUser carrega um usuário do tenant do contexto para resposta HTTP
// (ex.: após reenvio de convite ou revogação de sessão, que não devolvem o
// usuário completo por si só).
func (r *Repository) GetAccessUser(ctx context.Context, userID uuid.UUID) (AccessUser, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessUser{}, err
	}
	var user AccessUser
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, email, name, status, permission_version, version
			  FROM identity.app_user
			 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).
			Scan(&user.ID, &user.Email, &user.Name, &user.Status, &user.PermissionVersion, &user.Version)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessUser{}, ErrAccessUserNotFound
	}
	if err != nil {
		return AccessUser{}, fmt.Errorf("carregar usuário: %w", err)
	}
	links, err := r.ListUserGroups(ctx, userID)
	if err != nil {
		return AccessUser{}, err
	}
	user.Groups = links
	return user, nil
}

// RevokeUserSessions revoga todas as famílias de refresh de um usuário sem
// alterar status/version (critério de aceite #148: revogar sessão é ação
// independente de desativar, ex.: suspeita de token comprometido mantendo o
// usuário ativo). O access token de curta duração em uso continua válido até
// expirar; apenas o refresh é invalidado, então a sessão não é cortada no
// mesmo instante — limitação conhecida, não um bug desta rota.
func (r *Repository) RevokeUserSessions(ctx context.Context, userID uuid.UUID) (AccessUser, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessUser{}, err
	}
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return AccessUser{}, err
	}
	if err := r.RevokeAllRefreshTokens(ctx, userID, "sessions_revoked"); err != nil {
		return AccessUser{}, fmt.Errorf("revogar sessões: %w", err)
	}
	return r.GetAccessUser(ctx, userID)
}
