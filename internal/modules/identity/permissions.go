package identity

import (
	"context"
	"fmt"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ResolveEffectivePermission implementa platformauth.EffectivePermissionResolver
// (ADR 0056 §1/§3): a permissão efetiva de um usuário para módulo+ação é a
// união das permissões de todos os grupos a que ele pertence, restrita à
// empresa do contexto quando o vínculo (user_group) ou a permissão
// (group_permission) estiverem amarrados a uma empresa específica.
//
// Regras de composição:
//   - um grupo concede a permissão quando group_permission.company_id é NULL
//     (vale em qualquer empresa do tenant) OU igual à empresa do contexto;
//   - o vínculo do usuário ao grupo (user_group.company_id) segue a mesma
//     regra: NULL vale em qualquer empresa, um valor restringe o grupo àquela
//     empresa;
//   - não existe negação explícita: basta uma linha casar para conceder;
//   - "all" sempre vence "own" quando múltiplos grupos concedem a mesma
//     permissão com escopos diferentes — grupos só somam acesso.
//
// Qualquer erro de leitura (conexão, contexto sem tenant) é devolvido como
// erro, nunca como "sem permissão": o chamador (auth.Service.AllowsEffective)
// o traduz em platformauth.ErrGroupResolutionFailed, que bloqueia fail-closed
// com um código distinto de PERMISSION_DENIED.
func (r *Repository) ResolveEffectivePermission(ctx context.Context, tenantID, userID, companyID uuid.UUID, moduleCode, action string) (platformauth.EffectivePermission, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil || moduleCode == "" || action == "" {
		return platformauth.EffectivePermission{}, fmt.Errorf("parâmetros de permissão efetiva inválidos")
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return platformauth.EffectivePermission{}, err
	}
	if ctxTenant != tenantID {
		return platformauth.EffectivePermission{}, fmt.Errorf("tenant do contexto diverge do tenant solicitado")
	}

	var scopes []string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT gp.record_scope
			  FROM identity.user_group AS ug
			  JOIN identity.group_permission AS gp
			    ON gp.tenant_id = ug.tenant_id AND gp.group_id = ug.group_id
			 WHERE ug.tenant_id = $1
			   AND ug.user_id = $2
			   AND (ug.company_id IS NULL OR ug.company_id = $3)
			   AND gp.module_code = $4
			   AND gp.action = $5
			   AND (gp.company_id IS NULL OR gp.company_id = $3)`,
			tenantID, userID, companyID, moduleCode, action)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var scope string
			if err := rows.Scan(&scope); err != nil {
				return err
			}
			scopes = append(scopes, scope)
		}
		return rows.Err()
	})
	if err != nil {
		return platformauth.EffectivePermission{}, fmt.Errorf("resolver permissão efetiva: %w", err)
	}

	if len(scopes) == 0 {
		return platformauth.EffectivePermission{Allowed: false}, nil
	}
	result := platformauth.EffectivePermission{Allowed: true, RecordScope: platformauth.RecordScopeOwn}
	for _, scope := range scopes {
		if scope == platformauth.RecordScopeAll {
			result.RecordScope = platformauth.RecordScopeAll
			break
		}
	}
	return result, nil
}

// PermissionVersion lê identity.app_user.permission_version sob RLS do
// tenant (ADR 0056 §3). Usado pelo middleware para comparar com a claim
// `pver` do token a cada requisição autenticada.
func (r *Repository) PermissionVersion(ctx context.Context, tenantID, userID uuid.UUID) (int, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return 0, fmt.Errorf("parâmetros de versão de permissão inválidos")
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return 0, err
	}
	if ctxTenant != tenantID {
		return 0, fmt.Errorf("tenant do contexto diverge do tenant solicitado")
	}
	var version int
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT permission_version
			  FROM identity.app_user
			 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).Scan(&version)
	})
	if err != nil {
		return 0, fmt.Errorf("consultar versão de permissão: %w", err)
	}
	return version, nil
}

// RevokeSessions implementa platformauth.PermissionVersionChecker: encerra
// todas as famílias de refresh token do usuário após uma divergência de
// `pver` detectada em uma requisição autenticada (ADR 0056 §3). reason fica
// registrado no refresh token revogado para auditoria/depuração.
func (r *Repository) RevokeSessions(ctx context.Context, tenantID, userID uuid.UUID, reason string) error {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return fmt.Errorf("parâmetros de revogação de sessão inválidos")
	}
	ctxTenant := db.WithTenant(ctx, tenantID)
	return r.RevokeAllRefreshTokens(ctxTenant, userID, reason)
}

// HasAnyEffectivePermission informa se o usuário tem ao menos uma permissão
// efetiva em qualquer módulo/ação/empresa do tenant (ADR 0056 §4): usado pelo
// login para decidir "Usuário sem permissão de acesso." sem revelar se o
// caso é "sem grupo" ou "grupo sem permissão".
func (r *Repository) HasAnyEffectivePermission(ctx context.Context, tenantID, userID uuid.UUID) (bool, error) {
	return r.hasAnyEffectivePermission(ctx, tenantID, userID, nil)
}

// HasAnyEffectivePermissionInCompany é a checagem do login: permissão efetiva
// da empresa que será gravada no token (ADR 0056 §4, rework #146). Um usuário
// com permissão só na empresa B não pode entrar na empresa A.
func (r *Repository) HasAnyEffectivePermissionInCompany(ctx context.Context, tenantID, userID, companyID uuid.UUID) (bool, error) {
	if companyID == uuid.Nil {
		return false, fmt.Errorf("empresa obrigatória para verificar permissão efetiva")
	}
	return r.hasAnyEffectivePermission(ctx, tenantID, userID, &companyID)
}

func (r *Repository) hasAnyEffectivePermission(ctx context.Context, tenantID, userID uuid.UUID, companyID *uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return false, fmt.Errorf("parâmetros de verificação de permissão inválidos")
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return false, err
	}
	if ctxTenant != tenantID {
		return false, fmt.Errorf("tenant do contexto diverge do tenant solicitado")
	}
	var exists bool
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM identity.user_group AS ug
				  JOIN identity.group_permission AS gp
				    ON gp.tenant_id = ug.tenant_id AND gp.group_id = ug.group_id
				 WHERE ug.tenant_id = $1 AND ug.user_id = $2
				   AND ($3::uuid IS NULL OR ug.company_id IS NULL OR ug.company_id = $3)
				   AND ($3::uuid IS NULL OR gp.company_id IS NULL OR gp.company_id = $3)
			)`, tenantID, userID, companyID).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("verificar permissão efetiva: %w", err)
	}
	return exists, nil
}

// HasEffectivePermissionAnywhere implementa
// platformauth.EffectivePermissionAnywhereChecker (ADR 0068 D5.2): responde
// se o usuário tem module_code/action concedida em algum vínculo×concessão
// do tenant, sem se restringir à empresa ativa da sessão nem só às
// concessões genuinamente globais. É usada exclusivamente para o passo 1
// ("ausência da ação em qualquer empresa/vínculo") — o resultado nunca
// autoriza por si uma operação em um alvo específico; isso continua sendo
// decidido por AllowsEffectiveForCompany/AllowsEffectiveWithoutCompany.
func (r *Repository) HasEffectivePermissionAnywhere(ctx context.Context, tenantID, userID uuid.UUID, moduleCode, action string) (bool, error) {
	return r.hasEffectivePermissionAnywhere(ctx, tenantID, userID, moduleCode, action)
}

func (r *Repository) hasEffectivePermissionAnywhere(ctx context.Context, tenantID, userID uuid.UUID, moduleCode, action string) (bool, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil || moduleCode == "" || action == "" {
		return false, fmt.Errorf("parâmetros de descoberta de permissão efetiva inválidos")
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return false, err
	}
	if ctxTenant != tenantID {
		return false, fmt.Errorf("tenant do contexto diverge do tenant solicitado")
	}
	var exists bool
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM identity.user_group AS ug
				  JOIN identity.group_permission AS gp
				    ON gp.tenant_id = ug.tenant_id AND gp.group_id = ug.group_id
				 WHERE ug.tenant_id = $1 AND ug.user_id = $2
				   AND gp.module_code = $3 AND gp.action = $4
				   AND gp.record_scope <> 'own'
				   AND (gp.company_id IS NULL OR ug.company_id IS NULL OR gp.company_id = ug.company_id)
			)`, tenantID, userID, moduleCode, action).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("verificar permissão efetiva em qualquer empresa: %w", err)
	}
	return exists, nil
}

// ListEffectivePermissions implementa
// platformauth.EffectivePermissionLister: devolve as permissões efetivas do
// usuário na empresa do contexto, com a empresa em que cada concessão
// efetivamente vale. É a base da regra de subconjunto da administração de
// acesso: um administrador só concede o que ele próprio tem.
//
// O escopo efetivo é a INTERSEÇÃO vínculo×permissão (rework #146): o grupo só
// vale na empresa em que o usuário está vinculado (user_group.company_id) e a
// permissão só vale na empresa em que foi concedida
// (group_permission.company_id). Por isso a empresa projetada é
// COALESCE(gp.company_id, ug.company_id): uma permissão global num vínculo
// restrito à empresa A vale apenas em A, e nunca aparece como concessão global
// (nil, que vale em todas as empresas do tenant). As condições da consulta já
// garantem que, quando os dois lados são específicos, ambos são a empresa do
// contexto — então a interseção nunca amplia escopo.
func (r *Repository) ListEffectivePermissions(ctx context.Context, tenantID, userID, companyID uuid.UUID) ([]platformauth.EffectiveGrant, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return nil, fmt.Errorf("parâmetros de permissão efetiva inválidos")
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if ctxTenant != tenantID {
		return nil, fmt.Errorf("tenant do contexto diverge do tenant solicitado")
	}
	var grants []platformauth.EffectiveGrant
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT gp.module_code, gp.action,
			       COALESCE(gp.company_id, ug.company_id) AS effective_company_id,
			       gp.record_scope
			  FROM identity.user_group AS ug
			  JOIN identity.group_permission AS gp
			    ON gp.tenant_id = ug.tenant_id AND gp.group_id = ug.group_id
			 WHERE ug.tenant_id = $1
			   AND ug.user_id = $2
			   AND (ug.company_id IS NULL OR ug.company_id = $3)
			   AND (gp.company_id IS NULL OR gp.company_id = $3)
			 ORDER BY gp.module_code, gp.action, effective_company_id, gp.record_scope`,
			tenantID, userID, companyID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var grant platformauth.EffectiveGrant
			if err := rows.Scan(&grant.ModuleCode, &grant.Action, &grant.CompanyID, &grant.RecordScope); err != nil {
				return err
			}
			grants = append(grants, grant)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar permissões efetivas: %w", err)
	}
	return grants, nil
}
