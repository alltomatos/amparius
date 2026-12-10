-- Amparius: concede identity.company:read/write a owner/admin (issue #260,
-- FIN-UI-00, correcao do parecer #260-A, achado P2 "Permissoes").
-- Forward-only: 0049, 0052 e 0064 nao sao editadas; esta redefine
-- identity.seed_rbac_groups de novo e reaplica a semente (idempotente) em
-- todos os tenants existentes, igual ao padrao da 0064.
--
-- Motivo: o cadastro de empresa (company_http.go) caia no identity:write
-- generico, que nao distingue "administra RBAC" de "cadastra/edita a
-- matriz e as filiais" e nao permite restringir um gestor a uma empresa
-- especifica sem af etar o resto do identity:write dele. identity.company e
-- um module_code novo, com o mesmo grant por empresa (company_id) que o
-- resto de identity.group_permission ja suporta.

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

    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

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

    -- Permissões finas existentes (administração de acesso + aprovação).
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
              ('auditor', 'identity.group_permission', 'read'),
              -- Novo nesta migration (0070): cadastro de empresa (issue #260).
              ('owner', 'identity.company', 'read'), ('owner', 'identity.company', 'write'),
              ('admin', 'identity.company', 'read'), ('admin', 'identity.company', 'write'),
              ('auditor', 'identity.company', 'read')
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

-- Backfill: reaplica a semente (idempotente) em todos os tenants existentes.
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
DELETE FROM identity.group_permission gp
USING identity.access_group ag
WHERE gp.tenant_id = ag.tenant_id
  AND gp.group_id = ag.id
  AND ag.code IN ('owner', 'admin', 'auditor')
  AND ag.system_group
  AND gp.module_code = 'identity.company';
