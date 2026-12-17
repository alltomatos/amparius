-- Amparius: ADR 0068 D5 (issue #276, FIN-UI-17) - seed da permissao
-- finance:configure_cash_tolerance, em migration SEPARADA (decisao do
-- Analista, pendencia 4 do ADR). Forward-only.
--
-- Mesmo padrao da 0077 (finance:reverse_payment): funcao dedicada de
-- upgrade + log para tenants existentes (concede SOMENTE em owner/admin ja
-- existentes, sem tocar user_group; nunca herda de finance:write nem de
-- approve_cash) e identity.seed_rbac_groups atualizada para tenants novos.
-- A permissao e sempre concedida com record_scope='all' sem empresa; grants
-- por empresa continuam concedidos via RBAC-02B por tenant. O catalogo de
-- constantes em Go (internal/platform/auth) e da fatia Go, nao desta.

-- +goose Up

CREATE TABLE identity.finance_configure_cash_tolerance_upgrade_log (
    permission_id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    logged_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE identity.finance_configure_cash_tolerance_upgrade_log ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON identity.finance_configure_cash_tolerance_upgrade_log FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.grant_finance_configure_cash_tolerance(p_tenant_id uuid) RETURNS void
LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE g RECORD; perm_id uuid;
BEGIN
    FOR g IN SELECT id, code FROM identity.access_group WHERE tenant_id = p_tenant_id AND code IN ('owner', 'admin') LOOP
        perm_id := NULL;
        INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, g.id, 'finance', 'configure_cash_tolerance', NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = g.id
              AND gp.module_code = 'finance' AND gp.action = 'configure_cash_tolerance'
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT ON CONSTRAINT group_permission_uq DO NOTHING
        RETURNING id INTO perm_id;
        IF perm_id IS NOT NULL THEN
            INSERT INTO identity.finance_configure_cash_tolerance_upgrade_log (permission_id, tenant_id, group_id)
            VALUES (perm_id, p_tenant_id, g.id);
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t RECORD;
BEGIN
    FOR t IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.grant_finance_configure_cash_tolerance(t.id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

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
            'finance:configure_approval_threshold', 'finance:reverse_payment',
            'finance:configure_cash_tolerance'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold', 'finance:reverse_payment',
            'finance:configure_cash_tolerance'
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

-- +goose Down
-- P3 do parecer de 2026-12-17: producao e forward-only, goose down nunca
-- roda la; este Down existe so para o ciclo 83->85->83->85 em base
-- descartavel de teste. Limite confirmado: so remove as concessoes
-- registradas em finance_configure_cash_tolerance_upgrade_log pelo
-- proprio Up desta migration. Uma concessao da mesma permissao criada
-- depois (ex.: tenant novo cadastrado apos a 0085, via
-- identity.seed_rbac_groups) nao tem linha de log e sobrevive ao down --
-- esperado em base de teste, nao e bug deste Down.
-- +goose StatementBegin
DELETE FROM identity.group_permission gp
USING identity.finance_configure_cash_tolerance_upgrade_log l
WHERE gp.id = l.permission_id;
-- +goose StatementEnd
DROP FUNCTION identity.grant_finance_configure_cash_tolerance(uuid);
DROP TABLE identity.finance_configure_cash_tolerance_upgrade_log;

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
            'finance:configure_approval_threshold', 'finance:reverse_payment'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold', 'finance:reverse_payment'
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
