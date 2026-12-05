-- Amparius: ADR 0058 (secao 3) - concede as permissoes de aprovacao de
-- baixa e de configuracao do teto ao grupo administrador/proprietario
-- padrao de cada tenant (issue FIN-03F). Forward-only: migrations
-- anteriores permanecem intactas; esta redefine identity.seed_rbac_groups
-- (0052) somando os quatro codigos novos aos papeis owner/admin e reaplica
-- a semente (idempotente) em todos os tenants existentes.
--
-- Motivo: finance:approve_payment/approve_cash/approve_cash_batch
-- (platform/auth/auth.go) e a nova finance:configure_approval_threshold
-- nunca foram concedidas a nenhum grupo RBAC (achado do smoke em hml,
-- docs/qa/hml-15e4dd8-smoke-parecer.md secao 2/3): sem a concessao, nenhum
-- usuario decide uma aprovacao nem configura o teto pela API publica. Nao
-- ha grupo aprovador fixo (decisao do Ronaldo): cada tenant continua livre
-- para atribuir essas quatro permissoes a qualquer grupo personalizado via
-- RBAC-02B; esta migracao apenas garante que owner/admin, que ja partem
-- com "finance:write" e afins, tambem tenham estas quatro - inclusive para
-- poderem delega-las a outros grupos (regra de subconjunto do
-- administrador, ActorGrantSet.CoversPermissions).

-- +goose Up

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.seed_rbac_groups(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_role identity.role%ROWTYPE;
    v_group_id uuid;
    v_access_manager_id uuid;
    v_perm record;
    v_role_permissions jsonb := jsonb_build_object(
        'owner', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold'
        ),
        'manager', jsonb_build_array(
            'context:read', 'party:read', 'party:write', 'catalog:read',
            'catalog:write', 'finance:read', 'finance:write', 'finance:post',
            'funeral:read', 'funeral:write', 'inventory:read', 'inventory:write'
        ),
        'operator', jsonb_build_array(
            'party:read', 'party:write', 'catalog:read', 'finance:read',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write'
        ),
        'auditor', jsonb_build_array(
            'identity:read', 'entitlement:read', 'party:read', 'catalog:read',
            'finance:read', 'funeral:read', 'inventory:read'
        )
    );
    v_permission text;
    v_module text;
    v_action text;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    -- A chave atual trata company_id NULL como distinto. Serializa a
    -- semente por tenant e consulta explicitamente as concessões globais.
    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

    -- 1) Um access_group por identity.role existente, idempotente por
    --    (tenant_id, code). Nenhuma linha de role/user_role é alterada.
    FOR v_role IN
        SELECT * FROM identity.role WHERE tenant_id = p_tenant_id
    LOOP
        INSERT INTO identity.access_group (tenant_id, code, name, system_group)
        VALUES (p_tenant_id, v_role.code, v_role.name, true)
        ON CONFLICT (tenant_id, code) DO NOTHING;

        SELECT id INTO v_group_id
          FROM identity.access_group
         WHERE tenant_id = p_tenant_id AND code = v_role.code;

        -- 2) Copia a matriz de auth.DefaultRolePolicy (permission "modulo:acao")
        --    para group_permission, sem empresa, record_scope = 'all'.
        IF v_role_permissions ? v_role.code THEN
            FOR v_permission IN
                SELECT jsonb_array_elements_text(v_role_permissions -> v_role.code)
            LOOP
                v_module := split_part(v_permission, ':', 1);
                v_action := split_part(v_permission, ':', 2);
                INSERT INTO identity.group_permission
                    (tenant_id, group_id, module_code, action, company_id, record_scope)
                SELECT p_tenant_id, v_group_id, v_module, v_action, NULL, 'all'
                WHERE NOT EXISTS (
                    SELECT 1 FROM identity.group_permission AS gp
                    WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_group_id
                      AND gp.module_code = v_module AND gp.action = v_action
                      AND gp.company_id IS NULL AND gp.record_scope = 'all'
                )
                ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
                    DO NOTHING;
            END LOOP;
        END IF;

        -- 3) Um user_group por user_role existente para o mesmo grupo.
        INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
        SELECT p_tenant_id, ur.user_id, v_group_id, NULL
          FROM identity.user_role ur
         WHERE ur.tenant_id = p_tenant_id AND ur.role_id = v_role.id
        ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
    END LOOP;

    -- 4) Grupo access_manager (gestor de acessos): administra usuários,
    --    grupos e vínculos; nenhuma permissão finance.*.
    INSERT INTO identity.access_group (tenant_id, code, name, system_group)
    VALUES (p_tenant_id, 'access_manager', 'Gestor de acessos', true)
    ON CONFLICT (tenant_id, code) DO NOTHING;

    SELECT id INTO v_access_manager_id
      FROM identity.access_group
     WHERE tenant_id = p_tenant_id AND code = 'access_manager';

    FOR v_perm IN
        SELECT * FROM (VALUES
            ('identity.group', 'read'), ('identity.group', 'write'),
            ('identity.user', 'read'), ('identity.user', 'write'),
            ('identity.user_group', 'read'), ('identity.user_group', 'write'),
            ('identity.group_permission', 'read'), ('identity.group_permission', 'write')
        ) AS t(module_code, action)
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_access_manager_id, v_perm.module_code, v_perm.action, NULL, 'all'
                WHERE NOT EXISTS (
                    SELECT 1 FROM identity.group_permission AS gp
                    WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_access_manager_id
                      AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
                      AND gp.company_id IS NULL AND gp.record_scope = 'all'
                )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;
    -- 5) Permissões finas de administração de acesso (migration 0051, ADR 0056
    --    §2): owner/admin administram grupos, usuários e vínculos; auditor lê.
    --    Idempotente: roda de novo em qualquer tenant sem duplicar.
    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.group', 'read'), ('owner', 'identity.group', 'write'),
              ('owner', 'identity.user', 'read'), ('owner', 'identity.user', 'write'),
              ('owner', 'identity.user_group', 'read'), ('owner', 'identity.user_group', 'write'),
              ('owner', 'identity.group_permission', 'read'), ('owner', 'identity.group_permission', 'write'),
              ('admin', 'identity.group', 'read'), ('admin', 'identity.group', 'write'),
              ('admin', 'identity.user', 'read'), ('admin', 'identity.user', 'write'),
              ('admin', 'identity.user_group', 'read'), ('admin', 'identity.user_group', 'write'),
              ('admin', 'identity.group_permission', 'read'), ('admin', 'identity.group_permission', 'write'),
              ('auditor', 'identity.group', 'read'),
              ('auditor', 'identity.user', 'read'),
              ('auditor', 'identity.user_group', 'read'),
              ('auditor', 'identity.group_permission', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all'
                WHERE NOT EXISTS (
                    SELECT 1 FROM identity.group_permission AS gp
                    WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_perm.group_id
                      AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
                      AND gp.company_id IS NULL AND gp.record_scope = 'all'
                )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

END;
$$;
-- +goose StatementEnd

-- Backfill: reaplica a semente (idempotente) em todos os tenants existentes,
-- para que owner/admin de tenants já criados recebam as quatro permissões
-- novas sem esperar um onboarding novo.
-- +goose StatementBegin
DO $$
DECLARE
    v_tenant_id uuid;
BEGIN
    FOR v_tenant_id IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.seed_rbac_groups(v_tenant_id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- Remove apenas as quatro permissões novas dos grupos owner/admin de todos
-- os tenants (nunca toca em grupos personalizados do tenant, que podem ter
-- recebido as mesmas permissões por decisão própria via RBAC-02B).
DELETE FROM identity.group_permission gp
USING identity.access_group ag
WHERE gp.tenant_id = ag.tenant_id
  AND gp.group_id = ag.id
  AND ag.code IN ('owner', 'admin')
  AND ag.system_group
  AND gp.module_code = 'finance'
  AND gp.action IN ('approve_payment', 'approve_cash', 'approve_cash_batch', 'configure_approval_threshold');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.seed_rbac_groups(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_role identity.role%ROWTYPE;
    v_group_id uuid;
    v_access_manager_id uuid;
    v_perm record;
    v_role_permissions jsonb := jsonb_build_object(
        'owner', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write'
        ),
        'manager', jsonb_build_array(
            'context:read', 'party:read', 'party:write', 'catalog:read',
            'catalog:write', 'finance:read', 'finance:write', 'finance:post',
            'funeral:read', 'funeral:write', 'inventory:read', 'inventory:write'
        ),
        'operator', jsonb_build_array(
            'party:read', 'party:write', 'catalog:read', 'finance:read',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write'
        ),
        'auditor', jsonb_build_array(
            'identity:read', 'entitlement:read', 'party:read', 'catalog:read',
            'finance:read', 'funeral:read', 'inventory:read'
        )
    );
    v_permission text;
    v_module text;
    v_action text;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    FOR v_role IN
        SELECT * FROM identity.role WHERE tenant_id = p_tenant_id
    LOOP
        INSERT INTO identity.access_group (tenant_id, code, name, system_group)
        VALUES (p_tenant_id, v_role.code, v_role.name, true)
        ON CONFLICT (tenant_id, code) DO NOTHING;

        SELECT id INTO v_group_id
          FROM identity.access_group
         WHERE tenant_id = p_tenant_id AND code = v_role.code;

        IF v_role_permissions ? v_role.code THEN
            FOR v_permission IN
                SELECT jsonb_array_elements_text(v_role_permissions -> v_role.code)
            LOOP
                v_module := split_part(v_permission, ':', 1);
                v_action := split_part(v_permission, ':', 2);
                INSERT INTO identity.group_permission
                    (tenant_id, group_id, module_code, action, company_id, record_scope)
                VALUES (p_tenant_id, v_group_id, v_module, v_action, NULL, 'all')
                ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
                    DO NOTHING;
            END LOOP;
        END IF;

        INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
        SELECT p_tenant_id, ur.user_id, v_group_id, NULL
          FROM identity.user_role ur
         WHERE ur.tenant_id = p_tenant_id AND ur.role_id = v_role.id
        ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
    END LOOP;

    INSERT INTO identity.access_group (tenant_id, code, name, system_group)
    VALUES (p_tenant_id, 'access_manager', 'Gestor de acessos', true)
    ON CONFLICT (tenant_id, code) DO NOTHING;

    SELECT id INTO v_access_manager_id
      FROM identity.access_group
     WHERE tenant_id = p_tenant_id AND code = 'access_manager';

    FOR v_perm IN
        SELECT * FROM (VALUES
            ('identity.group', 'read'), ('identity.group', 'write'),
            ('identity.user', 'read'), ('identity.user', 'write'),
            ('identity.user_group', 'read'), ('identity.user_group', 'write'),
            ('identity.group_permission', 'read'), ('identity.group_permission', 'write')
        ) AS t(module_code, action)
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        VALUES (p_tenant_id, v_access_manager_id, v_perm.module_code, v_perm.action, NULL, 'all')
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.group', 'read'), ('owner', 'identity.group', 'write'),
              ('owner', 'identity.user', 'read'), ('owner', 'identity.user', 'write'),
              ('owner', 'identity.user_group', 'read'), ('owner', 'identity.user_group', 'write'),
              ('owner', 'identity.group_permission', 'read'), ('owner', 'identity.group_permission', 'write'),
              ('admin', 'identity.group', 'read'), ('admin', 'identity.group', 'write'),
              ('admin', 'identity.user', 'read'), ('admin', 'identity.user', 'write'),
              ('admin', 'identity.user_group', 'read'), ('admin', 'identity.user_group', 'write'),
              ('admin', 'identity.group_permission', 'read'), ('admin', 'identity.group_permission', 'write'),
              ('auditor', 'identity.group', 'read'),
              ('auditor', 'identity.user', 'read'),
              ('auditor', 'identity.user_group', 'read'),
              ('auditor', 'identity.group_permission', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        VALUES (p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all')
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

END;
$$;
-- +goose StatementEnd
