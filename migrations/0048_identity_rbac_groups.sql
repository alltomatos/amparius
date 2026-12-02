-- Amparius: RBAC por grupos e permissão efetiva (ADR 0056, RBAC-01A / #144).
-- Forward-only: correções futuras devem ser novas migrações.
--
-- Escopo desta fatia: schema novo (access_group, group_permission,
-- user_group, permission_version), semente idempotente a partir de
-- identity.role/user_role e da matriz de auth.DefaultRolePolicy, grupo
-- access_manager sem finance.*, RLS de tenant e grants mínimos.
-- identity.role, identity.user_role e auth.RolePolicy continuam intactos:
-- esta migração não apaga nem altera nenhuma tabela existente.

-- +goose Up

CREATE TABLE identity.access_group (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    code text NOT NULL CHECK (length(btrim(code)) > 0),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    system_group boolean NOT NULL DEFAULT false,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT access_group_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT access_group_tenant_code_uq UNIQUE (tenant_id, code)
);

-- Uma permissão pode valer para todo o tenant (company_id NULL) ou só uma
-- empresa. record_scope: all (padrão dos grupos-semente) | own (só quando
-- concedida explicitamente nesse escopo — nunca aplicado por padrão).
CREATE TABLE identity.group_permission (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    module_code text NOT NULL CHECK (length(btrim(module_code)) > 0),
    action text NOT NULL CHECK (length(btrim(action)) > 0),
    company_id uuid,
    record_scope text NOT NULL DEFAULT 'all',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT group_permission_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT group_permission_tenant_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES identity.access_group (tenant_id, id),
    CONSTRAINT group_permission_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT group_permission_scope_ck CHECK (record_scope IN ('all', 'own')),
    CONSTRAINT group_permission_uq
        UNIQUE (tenant_id, group_id, module_code, action, company_id, record_scope)
);

CREATE TABLE identity.user_group (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    group_id uuid NOT NULL,
    company_id uuid,
    assigned_by uuid,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id, group_id),
    CONSTRAINT user_group_tenant_user_fk FOREIGN KEY (tenant_id, user_id)
        REFERENCES identity.app_user (tenant_id, id),
    CONSTRAINT user_group_tenant_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES identity.access_group (tenant_id, id),
    CONSTRAINT user_group_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT user_group_tenant_assigned_by_fk FOREIGN KEY (tenant_id, assigned_by)
        REFERENCES identity.app_user (tenant_id, id)
);

CREATE INDEX access_group_tenant_idx ON identity.access_group (tenant_id, id);
CREATE INDEX group_permission_tenant_group_idx
    ON identity.group_permission (tenant_id, group_id, module_code, action);
CREATE INDEX user_group_tenant_user_idx ON identity.user_group (tenant_id, user_id, group_id);
CREATE INDEX user_group_tenant_group_idx ON identity.user_group (tenant_id, group_id, user_id);

-- Versão de permissão: incrementada na mesma transação de qualquer alteração
-- em user_group/group_permission (ADR 0056 §3). Esta fatia só cria a coluna
-- e o gatilho que a incrementa; o emissor de token (claim pver) é outra
-- fatia.
ALTER TABLE identity.app_user
    ADD COLUMN permission_version integer NOT NULL DEFAULT 1 CHECK (permission_version > 0);

-- Rework (#144): UPDATE pode mudar o próprio user_id de uma linha de
-- user_group (ex.: corrigir um vínculo atribuído ao usuário errado). Nesse
-- caso os DOIS usuários (o antigo e o novo) perdem/ganham permissão e
-- precisam ser invalidados, não só NEW.user_id.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.bump_permission_version_for_user()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE identity.app_user
           SET permission_version = permission_version + 1
         WHERE tenant_id = OLD.tenant_id AND id = OLD.user_id;
        RETURN OLD;
    END IF;

    UPDATE identity.app_user
       SET permission_version = permission_version + 1
     WHERE tenant_id = NEW.tenant_id AND id = NEW.user_id;

    IF TG_OP = 'UPDATE'
       AND (NEW.user_id IS DISTINCT FROM OLD.user_id
            OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id) THEN
        UPDATE identity.app_user
           SET permission_version = permission_version + 1
         WHERE tenant_id = OLD.tenant_id AND id = OLD.user_id;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Rework (#144): UPDATE pode mudar group_permission.group_id (mover uma
-- permissão de um grupo para outro) ou qualquer outra coluna da permissão
-- (module_code/action/record_scope/company_id). Em qualquer um dos casos os
-- usuários do grupo NOVO (quem passa a ter/perder a permissão alterada)
-- precisam ser invalidados; se o group_id mudou, os usuários do grupo ANTIGO
-- também, pois perderam a permissão que o vínculo antigo concedia.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.bump_permission_version_for_group()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_old_tenant_id uuid;
    v_old_group_id uuid;
    v_new_tenant_id uuid;
    v_new_group_id uuid;
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        v_old_tenant_id := OLD.tenant_id;
        v_old_group_id := OLD.group_id;
    END IF;
    IF TG_OP IN ('UPDATE', 'INSERT') THEN
        v_new_tenant_id := NEW.tenant_id;
        v_new_group_id := NEW.group_id;
    END IF;

    IF v_new_group_id IS NOT NULL THEN
        UPDATE identity.app_user u
           SET permission_version = u.permission_version + 1
          FROM identity.user_group ug
         WHERE ug.tenant_id = v_new_tenant_id
           AND ug.group_id = v_new_group_id
           AND u.tenant_id = ug.tenant_id
           AND u.id = ug.user_id;
    END IF;

    IF v_old_group_id IS NOT NULL
       AND (v_new_group_id IS NULL
            OR v_old_group_id IS DISTINCT FROM v_new_group_id
            OR v_old_tenant_id IS DISTINCT FROM v_new_tenant_id) THEN
        UPDATE identity.app_user u
           SET permission_version = u.permission_version + 1
          FROM identity.user_group ug
         WHERE ug.tenant_id = v_old_tenant_id
           AND ug.group_id = v_old_group_id
           AND u.tenant_id = ug.tenant_id
           AND u.id = ug.user_id;
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER user_group_bump_permission_version
    AFTER INSERT OR UPDATE OR DELETE ON identity.user_group
    FOR EACH ROW EXECUTE FUNCTION identity.bump_permission_version_for_user();

CREATE TRIGGER group_permission_bump_permission_version
    AFTER INSERT OR UPDATE OR DELETE ON identity.group_permission
    FOR EACH ROW EXECUTE FUNCTION identity.bump_permission_version_for_group();

-- RLS: isolamento absoluto por tenant, anterior a qualquer permissão. As
-- novas tabelas não são escopadas por empresa (company_id é opcional dentro
-- do tenant), então a política é só de tenant, como em identity.role/
-- user_role (migration 0009).
ALTER TABLE identity.access_group ENABLE ROW LEVEL SECURITY;
CREATE POLICY access_group_tenant_isolation ON identity.access_group
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE identity.group_permission ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_permission_tenant_isolation ON identity.group_permission
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE identity.user_group ENABLE ROW LEVEL SECURITY;
CREATE POLICY user_group_tenant_isolation ON identity.user_group
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- Grants mínimos. Os gatilhos de versão são SECURITY DEFINER (dono da
-- migração), com o UPDATE de identity.app_user restrito por tenant_id na
-- própria função — amparius_app não precisa de UPDATE direto em
-- identity.app_user para este fluxo.
GRANT SELECT, INSERT, UPDATE, DELETE
    ON identity.access_group, identity.group_permission, identity.user_group
    TO amparius_app;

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
                VALUES (p_tenant_id, v_group_id, v_module, v_action, NULL, 'all')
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
        VALUES (p_tenant_id, v_access_manager_id, v_perm.module_code, v_perm.action, NULL, 'all')
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.seed_rbac_groups_all_tenants()
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_tenant_id uuid;
BEGIN
    FOR v_tenant_id IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.seed_rbac_groups(v_tenant_id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- Aplica a semente a todo tenant já existente. Idempotente: pode rodar de
-- novo (ex.: após criar um tenant novo) sem duplicar nada.
SELECT identity.seed_rbac_groups_all_tenants();

-- Rework (#144, isolamento crítico): seed_rbac_groups(uuid) recebe um
-- tenant_id arbitrário e é SECURITY DEFINER; se amparius_app pudesse
-- executá-la, um usuário autenticado no tenant A poderia chamá-la com o
-- tenant_id de B e mutar os dados de B (bypass de RLS via função). As duas
-- funções são só bootstrap de migração/operação administrativa (nenhum
-- código Go as chama — confirmado por busca no repositório) e continuam
-- executáveis pelo dono da migração (role amparius). amparius_app NUNCA
-- recebe EXECUTE nelas.
REVOKE ALL ON FUNCTION identity.seed_rbac_groups(uuid) FROM PUBLIC, amparius_app;
REVOKE ALL ON FUNCTION identity.seed_rbac_groups_all_tenants() FROM PUBLIC, amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.seed_rbac_groups(uuid) FROM PUBLIC, amparius_app;
REVOKE ALL ON FUNCTION identity.seed_rbac_groups_all_tenants() FROM PUBLIC, amparius_app;
DROP FUNCTION identity.seed_rbac_groups_all_tenants();
DROP FUNCTION identity.seed_rbac_groups(uuid);
DROP TRIGGER group_permission_bump_permission_version ON identity.group_permission;
DROP TRIGGER user_group_bump_permission_version ON identity.user_group;
DROP FUNCTION identity.bump_permission_version_for_group();
DROP FUNCTION identity.bump_permission_version_for_user();
ALTER TABLE identity.app_user DROP COLUMN permission_version;
DROP TABLE identity.user_group;
DROP TABLE identity.group_permission;
DROP TABLE identity.access_group;
