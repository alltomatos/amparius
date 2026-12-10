-- Amparius: concede identity.company:read/write aos grupos-semente existentes
-- (issue #260, FIN-UI-00, correcao do parecer #260-A, achado P2 "Permissoes").
--
-- Forward-only. Esta migration NAO e publicada (main para na 0068); por isso
-- o proprio 0070 foi reescrito para corrigir o P1 do parecer de reteste: o
-- upgrade de um tenant existente concede SOMENTE as permissoes novas nos
-- grupos-semente ja existentes (owner/admin/auditor), sem nenhuma escrita em
-- identity.user_group e sem ler identity.user_role para reconstruir vinculo.
-- Um vinculo administrativo revogado continua revogado.
--
-- A semente completa (identity.seed_rbac_groups) continua sendo aplicada
-- apenas no onboarding de tenant NOVO, que e quem precisa criar grupos,
-- permissoes e o vinculo inicial do owner. O upgrade usa a funcao dedicada
-- identity.grant_company_permissions.

-- +goose Up

-- 1) Semente completa de tenant novo: mesma matriz da 0064 (aprovacoes de
--    Financeiro) somada a identity.company:read/write. create_onboarding
--    continua chamando esta funcao para o tenant que esta nascendo.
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

-- 1b) Bookkeeping do upgrade: guarda o id de cada group_permission que ESTA
--     migration inseriu. O down apaga exatamente esses ids; nunca usa
--     predicado por acao/escopo, entao concessoes manuais preexistentes
--     (mesmo com a mesma acao) permanecem. Tabela interna do schema identity,
--     com RLS sem policy e sem grant para amparius_app: a aplicacao nao le
--     nem escreve aqui.
CREATE TABLE identity.company_permission_upgrade_log (
    permission_id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    logged_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE identity.company_permission_upgrade_log ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON TABLE identity.company_permission_upgrade_log FROM PUBLIC;

-- 2) Upgrade de tenant EXISTENTE: so as permissoes novas, nos grupos-semente
--    que ja existem (system_group = true). Nenhuma escrita em user_group e
--    nenhuma leitura de user_role — vínculo revogado permanece revogado
--    (parecer de reteste, P1). Idempotente.
--
--    A funcao e SECURITY INVOKER de proposito: o unico chamador e esta
--    migration, executada pelo papel de migracao. O mesmo papel e dono da
--    funcao, entao continua executando; PUBLIC e amparius_app nao recebem
--    EXECUTE (a aplicacao nunca chama esta funcao em runtime).
--
--    permission_version: os gatilhos da 0049 incrementam
--    identity.app_user.permission_version a cada INSERT/DELETE em
--    group_permission. O up e o down mudam essa versao de forma monotona,
--    por design: a proxima requisicao revalida as permissoes efetivas em vez
--    de reutilizar cache antigo. O valor nao "volta" no down — so cresce.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.grant_company_permissions(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SET search_path = identity, public
AS $$
DECLARE
    v_perm record;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.company', 'read'),
              ('owner', 'identity.company', 'write'),
              ('admin', 'identity.company', 'read'),
              ('admin', 'identity.company', 'write'),
              ('auditor', 'identity.company', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
           AND g.system_group
    LOOP
        WITH inserted AS (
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
                DO NOTHING
            RETURNING id
        )
        INSERT INTO identity.company_permission_upgrade_log (permission_id, tenant_id, group_id)
        SELECT inserted.id, p_tenant_id, v_perm.group_id FROM inserted;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- A aplicacao nao executa esta funcao em runtime: sem EXECUTE para PUBLIC e
-- sem grant para amparius_app. O dono (papel de migracao) mantem o EXECUTE
-- implicito e e o unico chamador, no backfill abaixo.
REVOKE ALL ON FUNCTION identity.grant_company_permissions(uuid) FROM PUBLIC;

-- 3) Aplica o upgrade aos tenants existentes (so as concessoes novas).
-- +goose StatementBegin
DO $$
DECLARE
    v_tenant_id uuid;
BEGIN
    FOR v_tenant_id IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.grant_company_permissions(v_tenant_id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- Remove EXATAMENTE as linhas que o Up registrou (autoria por id em
-- identity.company_permission_upgrade_log). Nao ha predicado por acao/escopo:
-- concessao manual preexistente com a mesma acao continua intacta, e o down
-- nunca inventa uma combinacao que o up nao insere (nao existe auditor:write).
DELETE FROM identity.group_permission AS gp
USING identity.company_permission_upgrade_log AS l
WHERE gp.tenant_id = l.tenant_id
  AND gp.id = l.permission_id;

DROP TABLE identity.company_permission_upgrade_log;

REVOKE ALL ON FUNCTION identity.grant_company_permissions(uuid) FROM PUBLIC;
DROP FUNCTION identity.grant_company_permissions(uuid);

-- Restaura a definicao anterior da semente (0064), que nao conhecia
-- identity.company. O Down nao recria nem altera vinculos.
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
