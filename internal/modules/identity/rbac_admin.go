package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Administração de acesso (ADR 0056 §2, RBAC-01B / #146): grupos, matriz de
// permissões e vínculos usuário→grupo. Toda leitura e escrita passa por
// WithTenantTx, portanto por RLS de tenant; nenhuma consulta aceita tenant
// vindo do corpo ou de header.

var (
	// ErrAccessGroupNotFound: o grupo não existe no tenant do contexto.
	ErrAccessGroupNotFound = errors.New("grupo de acesso não encontrado")
	// ErrAccessGroupConflict: a versão enviada não é a vigente (outra sessão
	// alterou o grupo). Nunca sobrescreve em silêncio.
	ErrAccessGroupConflict = errors.New("grupo de acesso alterado por outra sessão")
	// ErrInvalidAccessGroup: código/nome/permissão fora do contrato.
	ErrInvalidAccessGroup = errors.New("grupo de acesso inválido")
	// ErrAccessUserNotFound: usuário não existe no tenant do contexto.
	ErrAccessUserNotFound = errors.New("usuário não encontrado")
	// ErrPermissionEscalation: o administrador tentou conceder permissão que
	// ele próprio não possui (ADR 0056 §2, rework #146). Regra de subconjunto.
	ErrPermissionEscalation = errors.New("administrador não pode conceder permissão que não possui")
	// ErrGroupProtected: grupos-semente (owner, admin, access_manager, ...)
	// não são editáveis pela API; só a semente da migration os define.
	ErrGroupProtected = errors.New("grupo de sistema não pode ser alterado pela API")
	// ErrReservedGroupCode: código reservado a grupos-semente.
	ErrReservedGroupCode = errors.New("código de grupo reservado a grupo de sistema")
	// ErrAccessGroupArchived: grupo arquivado não aceita nova matriz nem novo
	// vínculo (RBAC-01C, #148). Desarquivar fica fora desta fatia.
	ErrAccessGroupArchived = errors.New("grupo de acesso arquivado")
	// ErrAccessGroupInUse: exclusão definitiva só vale para grupo customizado
	// sem permissão e sem vínculo; caso contrário a operação correta é
	// arquivar, preservando o histórico de atribuição.
	ErrAccessGroupInUse = errors.New("grupo de acesso possui permissões ou vínculos")
	// ErrGroupIdempotencyConflict: a mesma Idempotency-Key foi reutilizada com
	// um corpo diferente (rework #146, smoke staging-41f8301).
	ErrGroupIdempotencyConflict = errors.New("chave de idempotência reutilizada com outro pedido")
	// ErrAccessGroupCodeTaken: o código já pertence a outro grupo criado sob
	// outra Idempotency-Key — não é replay, é colisão real de código.
	ErrAccessGroupCodeTaken = errors.New("código de grupo já está em uso")
)

// reservedAccessGroupCodes são os códigos criados por identity.seed_rbac_groups
// (migrations 0048/0051). Criar um grupo com esses códigos pela API seria uma
// forma de disputar o grupo-semente (o UNIQUE devolveria o grupo existente).
var reservedAccessGroupCodes = map[string]struct{}{
	"owner":          {},
	"admin":          {},
	"manager":        {},
	"operator":       {},
	"auditor":        {},
	"access_manager": {},
}

// Limites do contrato identity-rbac-admin-v1. Mantêm o payload pequeno e
// evitam matriz acidentalmente gigante.
const (
	maxAccessGroupCodeLen  = 64
	maxAccessGroupNameLen  = 120
	maxGroupPermissions    = 200
	maxAccessUsersPageSize = 500
)

var (
	accessGroupCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	moduleCodePattern      = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	actionPattern          = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// AccessGroup é um grupo de permissões do tenant.
type AccessGroup struct {
	ID          uuid.UUID
	Code        string
	Name        string
	SystemGroup bool
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// ArchivedAt marca grupo customizado arquivado (RBAC-01C, #148): o grupo
	// deixa de poder ser atribuído ou ter a matriz alterada, mas permanece
	// legível para auditoria. Grupo-semente nunca é arquivável.
	ArchivedAt *time.Time
}

// Archived informa se o grupo está arquivado.
func (g AccessGroup) Archived() bool {
	return g.ArchivedAt != nil
}

// GroupPermission é uma linha da matriz de um grupo. CompanyID nulo vale para
// todas as empresas do tenant; RecordScope é "all" ou "own".
type GroupPermission struct {
	ID          uuid.UUID
	ModuleCode  string
	Action      string
	CompanyID   *uuid.UUID
	RecordScope string
}

// GroupPermissionInput é a entrada de PUT .../permissions.
type GroupPermissionInput struct {
	ModuleCode  string
	Action      string
	CompanyID   *uuid.UUID
	RecordScope string
}

// UserGroupLink é o vínculo de um usuário com um grupo (opcionalmente restrito
// a uma empresa).
type UserGroupLink struct {
	GroupID   uuid.UUID
	GroupCode string
	GroupName string
	CompanyID *uuid.UUID
}

// AccessUser é a visão administrativa mínima de um usuário: sem hash de senha,
// sem token e sem PII além de e-mail/nome que o próprio tenant já cadastrou.
type AccessUser struct {
	ID     uuid.UUID
	Email  string
	Name   string
	Status string
	Groups []UserGroupLink
	// PermissionVersion permite ao cliente saber que a sessão do usuário
	// mudou; não é segredo (ADR 0056 §3).
	PermissionVersion int
	// Version é a concorrência otimista do PATCH administrativo
	// (name/status), distinta de PermissionVersion (migration 0056).
	Version int
}

func validateAccessGroupCode(code string) (string, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) == 0 || len(code) > maxAccessGroupCodeLen || !accessGroupCodePattern.MatchString(code) {
		return "", fmt.Errorf("%w: code deve casar ^[a-z][a-z0-9_]{0,63}$", ErrInvalidAccessGroup)
	}
	return code, nil
}

func validateAccessGroupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) == 0 || len([]rune(name)) > maxAccessGroupNameLen {
		return "", fmt.Errorf("%w: name obrigatório com até %d caracteres", ErrInvalidAccessGroup, maxAccessGroupNameLen)
	}
	return name, nil
}

func (p GroupPermissionInput) normalize() (GroupPermissionInput, error) {
	module := strings.TrimSpace(p.ModuleCode)
	action := strings.TrimSpace(p.Action)
	scope := strings.TrimSpace(p.RecordScope)
	if scope == "" {
		scope = platformauth.RecordScopeAll
	}
	// Fail-closed (rework #146, bloqueador 3): não existe ainda nenhum caso de
	// uso de negócio que filtre por dono do registro. Conceder `own` daria a
	// impressão de restrição sem efeito — pior que negar. Enquanto o filtro
	// (RLS/queries por app.user_id) não existir, `own` é recusado na concessão.
	if scope == platformauth.RecordScopeOwn {
		return GroupPermissionInput{}, fmt.Errorf("%w: record_scope \"own\" não é concedível até existir filtro por dono no módulo de negócio", ErrInvalidAccessGroup)
	}
	if scope != platformauth.RecordScopeAll {
		return GroupPermissionInput{}, fmt.Errorf("%w: record_scope deve ser all", ErrInvalidAccessGroup)
	}
	if !moduleCodePattern.MatchString(module) || !actionPattern.MatchString(action) {
		return GroupPermissionInput{}, fmt.Errorf("%w: module_code/action inválidos", ErrInvalidAccessGroup)
	}
	var company *uuid.UUID
	if p.CompanyID != nil && *p.CompanyID != uuid.Nil {
		value := *p.CompanyID
		company = &value
	}
	return GroupPermissionInput{ModuleCode: module, Action: action, CompanyID: company, RecordScope: scope}, nil
}

// ListAccessGroups devolve os grupos do tenant em ordem estável por código.
func (r *Repository) ListAccessGroups(ctx context.Context) ([]AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	var groups []AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, code, name, system_group, version, created_at, updated_at, archived_at
			  FROM identity.access_group
			 WHERE tenant_id = $1
			 ORDER BY code`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var group AccessGroup
			if err := rows.Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt); err != nil {
				return err
			}
			groups = append(groups, group)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar grupos de acesso: %w", err)
	}
	return groups, nil
}

// GetAccessGroup devolve um grupo do tenant.
func (r *Repository) GetAccessGroup(ctx context.Context, groupID uuid.UUID) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, code, name, system_group, version, created_at, updated_at, archived_at
			  FROM identity.access_group
			 WHERE tenant_id = $1 AND id = $2`, tenantID, groupID).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessGroup{}, ErrAccessGroupNotFound
	}
	if err != nil {
		return AccessGroup{}, fmt.Errorf("consultar grupo de acesso: %w", err)
	}
	return group, nil
}

// CreateAccessGroup cria um grupo próprio do tenant. Repetir o mesmo code é
// idempotente (devolve o grupo existente), coerente com o uso de
// Idempotency-Key no endpoint.
func (r *Repository) CreateAccessGroup(ctx context.Context, code, name string) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	code, err = validateAccessGroupCode(code)
	if err != nil {
		return AccessGroup{}, err
	}
	// Defesa em profundidade: o handler já recusa, mas nenhum chamador do
	// repositório pode criar um código reservado a grupo-semente.
	if err := EnsureCodeNotReserved(code); err != nil {
		return AccessGroup{}, err
	}
	name, err = validateAccessGroupName(name)
	if err != nil {
		return AccessGroup{}, err
	}
	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO identity.access_group (tenant_id, code, name, system_group)
			VALUES ($1, $2, $3, false)
			ON CONFLICT (tenant_id, code) DO NOTHING
			RETURNING id, code, name, system_group, version, created_at, updated_at, archived_at`,
			tenantID, code, name).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Já existia (replay idempotente): devolve o vigente sob RLS.
		return r.getAccessGroupByCode(ctx, tenantID, code)
	}
	if err != nil {
		return AccessGroup{}, fmt.Errorf("criar grupo de acesso: %w", err)
	}
	return group, nil
}

// CreateAccessGroupIdempotent é a porta usada pela rota HTTP (contrato exige
// Idempotency-Key). Diferente de CreateAccessGroup, persiste o fingerprint do
// corpo associado à chave em identity.group_mutation_idempotency: replay com
// o MESMO corpo devolve o mesmo grupo (200/201 idempotente); replay da MESMA
// chave com corpo DIFERENTE falha com ErrGroupIdempotencyConflict (409), em
// vez de criar/retornar outra coisa em silêncio (rework #146, smoke
// staging-41f8301).
func (r *Repository) CreateAccessGroupIdempotent(ctx context.Context, idempotencyKey, code, name string) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return AccessGroup{}, ErrInvalidAccessGroup
	}
	code, err = validateAccessGroupCode(code)
	if err != nil {
		return AccessGroup{}, err
	}
	if err := EnsureCodeNotReserved(code); err != nil {
		return AccessGroup{}, err
	}
	name, err = validateAccessGroupName(name)
	if err != nil {
		return AccessGroup{}, err
	}
	const operation = "create_access_group"
	hash := groupMutationRequestHash(operation, code, name)

	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.group_mutation_idempotency (tenant_id, idempotency_key, operation, request_hash)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, key, operation, hash); err != nil {
			return fmt.Errorf("reservar idempotência de grupo: %w", err)
		}

		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotência de grupo: %w", err)
		}
		if storedOperation != operation || storedHash != hash {
			return ErrGroupIdempotencyConflict
		}
		if cachedResult != nil {
			return json.Unmarshal(cachedResult, &group)
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO identity.access_group (tenant_id, code, name, system_group)
			VALUES ($1, $2, $3, false)
			ON CONFLICT (tenant_id, code) DO NOTHING
			RETURNING id, code, name, system_group, version, created_at, updated_at, archived_at`,
			tenantID, code, name).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				// Código já pertence a outro grupo criado sob outra chave:
				// colisão real, não replay desta Idempotency-Key.
				return ErrAccessGroupCodeTaken
			}
			return fmt.Errorf("criar grupo de acesso: %w", err)
		}

		encoded, err := json.Marshal(group)
		if err != nil {
			return fmt.Errorf("serializar replay de grupo: %w", err)
		}
		command, err := tx.Exec(ctx, `
			UPDATE identity.group_mutation_idempotency
			   SET result = $3
			 WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key, encoded)
		if err != nil || command.RowsAffected() != 1 {
			if err == nil {
				err = errors.New("registro de idempotência de grupo ausente")
			}
			return fmt.Errorf("gravar replay de grupo: %w", err)
		}
		return nil
	})
	if err != nil {
		return AccessGroup{}, err
	}
	return group, nil
}

func groupMutationRequestHash(operation, code, name string) string {
	encoded, _ := json.Marshal(struct {
		Operation string `json:"operation"`
		Code      string `json:"code"`
		Name      string `json:"name"`
	}{operation, code, name})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// mutationRequestHash é a versão genérica de groupMutationRequestHash:
// qualquer payload serializável em JSON vira o fingerprint comparado contra
// identity.group_mutation_idempotency (tabela compartilhada por toda
// mutação administrativa de RBAC, não só grupo — ver migration 0055/0056).
func mutationRequestHash(operation string, payload any) string {
	encoded, _ := json.Marshal(struct {
		Operation string `json:"operation"`
		Payload   any    `json:"payload"`
	}{operation, payload})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (r *Repository) getAccessGroupByCode(ctx context.Context, tenantID uuid.UUID, code string) (AccessGroup, error) {
	var group AccessGroup
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, code, name, system_group, version, created_at, updated_at, archived_at
			  FROM identity.access_group
			 WHERE tenant_id = $1 AND code = $2`, tenantID, code).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if err != nil {
		return AccessGroup{}, fmt.Errorf("consultar grupo de acesso por código: %w", err)
	}
	return group, nil
}

// RenameAccessGroup renomeia um grupo do tenant exigindo a versão vigente
// (controle otimista). Grupo de sistema pode ser renomeado: o code, que é o
// contrato, não muda.
func (r *Repository) RenameAccessGroup(ctx context.Context, groupID uuid.UUID, name string, expectedVersion int) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	name, err = validateAccessGroupName(name)
	if err != nil {
		return AccessGroup{}, err
	}
	if expectedVersion < 1 {
		return AccessGroup{}, fmt.Errorf("%w: version obrigatória", ErrInvalidAccessGroup)
	}
	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE identity.access_group
			   SET name = $3, version = version + 1, updated_at = now()
			 WHERE tenant_id = $1 AND id = $2 AND version = $4 AND system_group = false
			 RETURNING id, code, name, system_group, version, created_at, updated_at, archived_at`,
			tenantID, groupID, name, expectedVersion).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Distingue "não existe", "grupo-semente" e "versão vencida" sem vazar
		// dado de outro tenant: todas as consultas são sob RLS.
		existing, getErr := r.GetAccessGroup(ctx, groupID)
		if errors.Is(getErr, ErrAccessGroupNotFound) {
			return AccessGroup{}, ErrAccessGroupNotFound
		}
		if getErr == nil && existing.SystemGroup {
			return AccessGroup{}, fmt.Errorf("%w: %s", ErrGroupProtected, existing.Code)
		}
		return AccessGroup{}, ErrAccessGroupConflict
	}
	if err != nil {
		return AccessGroup{}, fmt.Errorf("renomear grupo de acesso: %w", err)
	}
	return group, nil
}

// ArchiveAccessGroup arquiva um grupo customizado (RBAC-01C, #148): o grupo
// para de aceitar novo vínculo ou nova matriz, mas o histórico de atribuição
// já gravado permanece legível para auditoria. Idempotente: arquivar um grupo
// já arquivado com a mesma versão devolve o estado atual sem erro. Grupo de
// sistema nunca é arquivável (ErrGroupProtected) — só a migration de semente
// o define.
func (r *Repository) ArchiveAccessGroup(ctx context.Context, groupID uuid.UUID, expectedVersion int) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	if expectedVersion < 1 {
		return AccessGroup{}, fmt.Errorf("%w: version obrigatória", ErrInvalidAccessGroup)
	}
	existing, err := r.GetAccessGroup(ctx, groupID)
	if err != nil {
		return AccessGroup{}, err
	}
	if existing.SystemGroup {
		return AccessGroup{}, fmt.Errorf("%w: %s", ErrGroupProtected, existing.Code)
	}
	if existing.Archived() {
		if existing.Version != expectedVersion {
			return AccessGroup{}, ErrAccessGroupConflict
		}
		return existing, nil
	}
	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE identity.access_group
			   SET archived_at = now(), version = version + 1, updated_at = now()
			 WHERE tenant_id = $1 AND id = $2 AND version = $3 AND system_group = false
			 RETURNING id, code, name, system_group, version, created_at, updated_at, archived_at`,
			tenantID, groupID, expectedVersion).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessGroup{}, ErrAccessGroupConflict
	}
	if err != nil {
		return AccessGroup{}, fmt.Errorf("arquivar grupo de acesso: %w", err)
	}
	return group, nil
}

// DeleteAccessGroup exclui definitivamente um grupo customizado, exigindo que
// ele não tenha permissão nem vínculo de usuário (ErrAccessGroupInUse caso
// contrário): a exclusão nunca derruba acesso de alguém em silêncio, e a via
// correta para um grupo em uso é arquivar. Idempotente: grupo já inexistente
// sob o tenant devolve sucesso (nada a fazer), coerente com DELETE REST.
func (r *Repository) DeleteAccessGroup(ctx context.Context, groupID uuid.UUID, expectedVersion int) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	existing, err := r.GetAccessGroup(ctx, groupID)
	if errors.Is(err, ErrAccessGroupNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if existing.SystemGroup {
		return fmt.Errorf("%w: %s", ErrGroupProtected, existing.Code)
	}
	if expectedVersion < 1 || existing.Version != expectedVersion {
		return ErrAccessGroupConflict
	}
	return r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var permissionCount, linkCount int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM identity.group_permission
			 WHERE tenant_id = $1 AND group_id = $2`, tenantID, groupID).Scan(&permissionCount); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM identity.user_group
			 WHERE tenant_id = $1 AND group_id = $2`, tenantID, groupID).Scan(&linkCount); err != nil {
			return err
		}
		if permissionCount > 0 || linkCount > 0 {
			return ErrAccessGroupInUse
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM identity.access_group
			 WHERE tenant_id = $1 AND id = $2 AND version = $3`, tenantID, groupID, expectedVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrAccessGroupConflict
		}
		return nil
	})
}

// ListGroupPermissions devolve a matriz de um grupo, ordenada.
func (r *Repository) ListGroupPermissions(ctx context.Context, groupID uuid.UUID) ([]GroupPermission, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := r.GetAccessGroup(ctx, groupID); err != nil {
		return nil, err
	}
	var permissions []GroupPermission
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, module_code, action, company_id, record_scope
			  FROM identity.group_permission
			 WHERE tenant_id = $1 AND group_id = $2
			 ORDER BY module_code, action, record_scope, company_id`, tenantID, groupID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var permission GroupPermission
			if err := rows.Scan(&permission.ID, &permission.ModuleCode, &permission.Action,
				&permission.CompanyID, &permission.RecordScope); err != nil {
				return err
			}
			permissions = append(permissions, permission)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar permissões do grupo: %w", err)
	}
	return permissions, nil
}

// ReplaceGroupPermissions substitui a matriz do grupo de forma atômica,
// exigindo a versão vigente. O gatilho da migration 0048 incrementa
// permission_version de todos os usuários do grupo na mesma transação: a
// mudança vale no próximo request, sem esperar cache expirar (ADR 0056 §3).
func (r *Repository) ReplaceGroupPermissions(ctx context.Context, groupID uuid.UUID, permissions []GroupPermissionInput, expectedVersion int) (AccessGroup, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return AccessGroup{}, err
	}
	if expectedVersion < 1 {
		return AccessGroup{}, fmt.Errorf("%w: version obrigatória", ErrInvalidAccessGroup)
	}
	if len(permissions) > maxGroupPermissions {
		return AccessGroup{}, fmt.Errorf("%w: no máximo %d permissões por grupo", ErrInvalidAccessGroup, maxGroupPermissions)
	}
	normalized := make([]GroupPermissionInput, 0, len(permissions))
	seen := make(map[string]struct{}, len(permissions))
	for _, permission := range permissions {
		value, err := permission.normalize()
		if err != nil {
			return AccessGroup{}, err
		}
		company := ""
		if value.CompanyID != nil {
			company = value.CompanyID.String()
		}
		key := value.ModuleCode + "|" + value.Action + "|" + company + "|" + value.RecordScope
		if _, duplicated := seen[key]; duplicated {
			return AccessGroup{}, fmt.Errorf("%w: permissão duplicada %s:%s", ErrInvalidAccessGroup, value.ModuleCode, value.Action)
		}
		seen[key] = struct{}{}
		normalized = append(normalized, value)
	}

	var group AccessGroup
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var currentVersion int
		var systemGroup bool
		var archivedAt *time.Time
		if err := tx.QueryRow(ctx, `
			SELECT version, system_group, archived_at FROM identity.access_group
			 WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, groupID).Scan(&currentVersion, &systemGroup, &archivedAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrAccessGroupNotFound
			}
			return err
		}
		if systemGroup {
			return ErrGroupProtected
		}
		if archivedAt != nil {
			return ErrAccessGroupArchived
		}
		if currentVersion != expectedVersion {
			return ErrAccessGroupConflict
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM identity.group_permission
			 WHERE tenant_id = $1 AND group_id = $2`, tenantID, groupID); err != nil {
			return err
		}
		for _, permission := range normalized {
			if _, err := tx.Exec(ctx, `
				INSERT INTO identity.group_permission
					(tenant_id, group_id, module_code, action, company_id, record_scope)
				VALUES ($1, $2, $3, $4, $5, $6)`,
				tenantID, groupID, permission.ModuleCode, permission.Action,
				permission.CompanyID, permission.RecordScope); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			UPDATE identity.access_group
			   SET version = version + 1, updated_at = now()
			 WHERE tenant_id = $1 AND id = $2
			 RETURNING id, code, name, system_group, version, created_at, updated_at, archived_at`,
			tenantID, groupID).
			Scan(&group.ID, &group.Code, &group.Name, &group.SystemGroup,
				&group.Version, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt)
	})
	if err != nil {
		if errors.Is(err, ErrAccessGroupNotFound) || errors.Is(err, ErrAccessGroupConflict) || errors.Is(err, ErrGroupProtected) || errors.Is(err, ErrAccessGroupArchived) {
			return AccessGroup{}, err
		}
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23503" {
			// FK de company_id: empresa de outro tenant ou inexistente.
			return AccessGroup{}, fmt.Errorf("%w: company_id inválido", ErrInvalidAccessGroup)
		}
		return AccessGroup{}, fmt.Errorf("substituir permissões do grupo: %w", err)
	}
	return group, nil
}

// ListAccessUsers lista usuários do tenant com seus vínculos de grupo.
func (r *Repository) ListAccessUsers(ctx context.Context, limit int) ([]AccessUser, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxAccessUsersPageSize {
		limit = maxAccessUsersPageSize
	}
	var users []AccessUser
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT u.id, u.email, u.name, u.status, u.permission_version, u.version,
			       g.id, g.code, g.name, ug.company_id
			  FROM identity.app_user AS u
			  LEFT JOIN identity.user_group AS ug
			    ON ug.tenant_id = u.tenant_id AND ug.user_id = u.id
			  LEFT JOIN identity.access_group AS g
			    ON g.tenant_id = ug.tenant_id AND g.id = ug.group_id
			 WHERE u.tenant_id = $1
			 ORDER BY u.email, g.code
			 LIMIT $2`, tenantID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		index := make(map[uuid.UUID]int, len(users))
		for rows.Next() {
			var (
				user      AccessUser
				groupID   *uuid.UUID
				groupCode *string
				groupName *string
				companyID *uuid.UUID
			)
			if err := rows.Scan(&user.ID, &user.Email, &user.Name, &user.Status,
				&user.PermissionVersion, &user.Version, &groupID, &groupCode, &groupName, &companyID); err != nil {
				return err
			}
			position, ok := index[user.ID]
			if !ok {
				position = len(users)
				index[user.ID] = position
				users = append(users, user)
			}
			if groupID != nil && groupCode != nil {
				link := UserGroupLink{GroupID: *groupID, GroupCode: *groupCode, CompanyID: companyID}
				if groupName != nil {
					link.GroupName = *groupName
				}
				users[position].Groups = append(users[position].Groups, link)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar usuários do tenant: %w", err)
	}
	return users, nil
}

// ListUserGroups devolve os vínculos de um usuário do tenant.
func (r *Repository) ListUserGroups(ctx context.Context, userID uuid.UUID) ([]UserGroupLink, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return nil, err
	}
	var links []UserGroupLink
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT g.id, g.code, g.name, ug.company_id
			  FROM identity.user_group AS ug
			  JOIN identity.access_group AS g
			    ON g.tenant_id = ug.tenant_id AND g.id = ug.group_id
			 WHERE ug.tenant_id = $1 AND ug.user_id = $2
			 ORDER BY g.code`, tenantID, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var link UserGroupLink
			if err := rows.Scan(&link.GroupID, &link.GroupCode, &link.GroupName, &link.CompanyID); err != nil {
				return err
			}
			links = append(links, link)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar grupos do usuário: %w", err)
	}
	return links, nil
}

// AssignUserGroup cria ou atualiza o vínculo usuário→grupo (idempotente por
// chave primária). O gatilho da migration 0048 incrementa permission_version,
// então a próxima requisição do usuário já enxerga a mudança (ADR 0056 §3).
func (r *Repository) AssignUserGroup(ctx context.Context, userID, groupID uuid.UUID, companyID *uuid.UUID, assignedBy uuid.UUID) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return err
	}
	group, err := r.GetAccessGroup(ctx, groupID)
	if err != nil {
		return err
	}
	if group.Archived() {
		return ErrAccessGroupArchived
	}
	var company *uuid.UUID
	if companyID != nil && *companyID != uuid.Nil {
		value := *companyID
		company = &value
	}
	// Fatia 1 da fila RBAC/Financeiro (decisão do Ronaldo, 07/12/2026): o
	// vínculo aceita qualquer empresa do mesmo tenant (não só a empresa ativa
	// do contexto), mas empresa de outro tenant precisa falhar com o mesmo
	// ErrCompanyNotAllowed do login (403), não com o 400 genérico da FK —
	// validado aqui, antes de chamar a função SECURITY DEFINER, porque RLS já
	// garante que a consulta abaixo só vê empresa do tenant do contexto.
	if company != nil {
		if err := r.ensureCompanyInTenant(ctx, tenantID, *company); err != nil {
			return err
		}
	}
	// identity.assign_user_group (migration 0057) grava identity.user_group E
	// identity.user_company na mesma transação SECURITY DEFINER: um INSERT
	// direto aqui só alcançava user_group (amparius_app tem apenas GRANT
	// SELECT em user_company, migration 0032) e deixava o usuário sem vínculo
	// de empresa, igual ao bug corrigido em CreateAccessUserIdempotent.
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			SELECT identity.assign_user_group($1, $2, $3, $4, $5)`,
			tenantID, userID, groupID, company, nullableUUID(assignedBy))
		return err
	})
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) {
			switch pgErr.SQLState() {
			case "23503":
				return fmt.Errorf("%w: company_id ou assigned_by inválido", ErrInvalidAccessGroup)
			case "23505":
				// Vínculo para outra empresa do mesmo grupo só é possível
				// removendo o anterior: a PK é (tenant, user, group).
				return ErrAccessGroupConflict
			}
		}
		return fmt.Errorf("vincular usuário ao grupo: %w", err)
	}
	return nil
}

// RemoveUserGroup remove o vínculo (idempotente: repetir não falha). O
// gatilho incrementa permission_version do usuário.
func (r *Repository) RemoveUserGroup(ctx context.Context, userID, groupID uuid.UUID) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	if err := r.ensureUserExists(ctx, tenantID, userID); err != nil {
		return err
	}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			DELETE FROM identity.user_group
			 WHERE tenant_id = $1 AND user_id = $2 AND group_id = $3`,
			tenantID, userID, groupID)
		return err
	})
	if err != nil {
		return fmt.Errorf("remover vínculo usuário→grupo: %w", err)
	}
	return nil
}

// ensureCompanyInTenant confirma, sob RLS, que companyID pertence ao tenant
// do contexto. Empresa de outro tenant (ou inexistente) devolve
// ErrCompanyNotAllowed, igual ao erro que o login já usa para o mesmo tipo de
// violação (fatia 1 da fila RBAC/Financeiro, 07/12/2026).
func (r *Repository) ensureCompanyInTenant(ctx context.Context, tenantID, companyID uuid.UUID) error {
	var exists bool
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM identity.company WHERE tenant_id = $1 AND id = $2
			)`, tenantID, companyID).Scan(&exists)
	})
	if err != nil {
		return fmt.Errorf("verificar empresa do tenant: %w", err)
	}
	if !exists {
		return ErrCompanyNotAllowed
	}
	return nil
}

func (r *Repository) ensureUserExists(ctx context.Context, tenantID, userID uuid.UUID) error {
	var exists bool
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM identity.app_user WHERE tenant_id = $1 AND id = $2
			)`, tenantID, userID).Scan(&exists)
	})
	if err != nil {
		return fmt.Errorf("verificar usuário: %w", err)
	}
	if !exists {
		return ErrAccessUserNotFound
	}
	return nil
}

func nullableUUID(value uuid.UUID) *uuid.UUID {
	if value == uuid.Nil {
		return nil
	}
	copied := value
	return &copied
}

// ActorGrantSet são as permissões efetivas do administrador que está chamando
// a API, na empresa do contexto. A administração de acesso só pode conceder
// (ou atribuir) aquilo que este conjunto cobre — regra de subconjunto do
// ADR 0056 §2 (rework #146). Cada concessão carrega a empresa em que vale de
// fato (interseção vínculo×permissão, ver ListEffectivePermissions): um
// vínculo global não transforma permissão de uma empresa em concessão global.
// Só concessões de alcance "all" contam: com "own" o administrador não pode
// conceder "all" sem se exceder.
type ActorGrantSet struct {
	grants []platformauth.EffectiveGrant
}

// ActorGrantSet resolve o conjunto do próprio administrador. Sem permissão de
// leitura o conjunto volta vazio e qualquer concessão é recusada (fail-closed).
func (r *Repository) ActorGrantSet(ctx context.Context, userID uuid.UUID) (ActorGrantSet, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return ActorGrantSet{}, err
	}
	companyID, err := db.CompanyFromContext(ctx)
	if err != nil {
		return ActorGrantSet{}, err
	}
	if userID == uuid.Nil {
		return ActorGrantSet{}, fmt.Errorf("administrador sem usuário no contexto")
	}
	grants, err := r.ListEffectivePermissions(ctx, tenantID, userID, companyID)
	if err != nil {
		return ActorGrantSet{}, err
	}
	return ActorGrantSet{grants: grants}, nil
}

// Allows informa se o administrador tem (module, action) em `companyID`.
// companyID nil significa "todas as empresas do tenant" e só é coberto por
// uma concessão global — conceder para todas as empresas exige o mesmo nível.
func (g ActorGrantSet) Allows(module, action string, companyID *uuid.UUID) bool {
	for _, grant := range g.grants {
		if grant.ModuleCode != module || grant.Action != action {
			continue
		}
		if grant.RecordScope != platformauth.RecordScopeAll {
			continue
		}
		if companyID == nil {
			if grant.CompanyID == nil {
				return true
			}
			continue
		}
		if grant.CompanyID == nil || *grant.CompanyID == *companyID {
			return true
		}
	}
	return false
}

// CoversPermissions valida que o administrador pode atribuir ao usuário todas
// as permissões do grupo. linkCompany é a empresa do vínculo (nil = todas).
// A concessão efetiva é a interseção vínculo×permissão (rework #146): uma
// permissão global com vínculo da empresa A exige cobertura apenas em A,
// enquanto vínculo global com permissão global exige cobertura global.
// Permissões que o vínculo tornaria inócuas (empresa da permissão diferente da
// empresa do vínculo) não exigem cobertura, porque não concedem nada.
func (g ActorGrantSet) CoversPermissions(permissions []GroupPermission, linkCompany *uuid.UUID) error {
	for _, permission := range permissions {
		target := linkCompany
		if permission.CompanyID != nil {
			if linkCompany != nil && *linkCompany != *permission.CompanyID {
				continue
			}
			target = permission.CompanyID
		}
		if !g.Allows(permission.ModuleCode, permission.Action, target) {
			return fmt.Errorf("%w: %s:%s", ErrPermissionEscalation, permission.ModuleCode, permission.Action)
		}
	}
	return nil
}

// EnsureSystemGroupNotEditable bloqueia alteração de grupo-semente pela API.
func EnsureSystemGroupNotEditable(group AccessGroup) error {
	if group.SystemGroup {
		return fmt.Errorf("%w: %s", ErrGroupProtected, group.Code)
	}
	return nil
}

// EnsureCodeNotReserved impede que a API crie um grupo com código de
// grupo-semente.
func EnsureCodeNotReserved(code string) error {
	if _, reserved := reservedAccessGroupCodes[strings.ToLower(strings.TrimSpace(code))]; reserved {
		return ErrReservedGroupCode
	}
	return nil
}
