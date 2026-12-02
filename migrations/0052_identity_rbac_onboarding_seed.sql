-- Amparius: tenant novo já nasce com grupos-semente e permissões de
-- administração de acesso (ADR 0056, RBAC-01B / #146).
-- Forward-only: 0049 e 0042 não são editadas; esta migração redefine as duas
-- funções e reaplica a semente (idempotente) em todos os tenants.
--
-- Motivo: a autorização passou a ler identity.user_group (RBAC-01B), mas
-- create_onboarding grava apenas identity.user_role — sem esta correção um
-- tenant novo (ou um convite) ficaria sem grupo e o login falharia com
-- "Usuário sem permissão de acesso.".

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
        VALUES (p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all')
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding(
    p_onboarding_key text,
    p_tenant_name text,
    p_tenant_document text,
    p_company_document text,
    p_company_name text,
    p_company_kind text,
    p_establishment_document text,
    p_establishment_name text,
    p_street text,
    p_number text,
    p_city text,
    p_state text,
    p_zip text,
    p_owner_email text,
    p_owner_name text
)
RETURNS TABLE (
    tenant_id uuid,
    company_id uuid,
    establishment_id uuid,
    owner_user_id uuid
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_company_id uuid;
    v_establishment_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document, p_company_document,
            p_company_name, p_company_kind, p_establishment_document,
            p_establishment_name, p_street, p_number, p_city, p_state,
            p_zip, p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    -- Serializa somente a mesma chave; não abre uma janela entre o replay e
    -- a criação dos registros vinculados.
    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        -- Replay de uma chave já processada: garante o vínculo mesmo que a
        -- chamada original tenha ocorrido antes desta correção.
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (v_existing.tenant_id, v_existing.owner_user_id, v_existing.company_id)
        ON CONFLICT DO NOTHING;
        -- Replay: garante a semente mesmo se a chamada original precedeu
        -- a migration 0052.
        PERFORM identity.seed_rbac_groups(v_existing.tenant_id);
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.company_id,
            v_existing.establishment_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.company (tenant_id, document, name, kind, status)
    VALUES (v_tenant_id, p_company_document, p_company_name, p_company_kind, 'active')
    RETURNING id INTO v_company_id;

    INSERT INTO identity.establishment (
        tenant_id, company_id, document, name, street, number, city, state, zip,
        is_headquarters, status
    )
    VALUES (
        v_tenant_id, v_company_id, p_establishment_document, p_establishment_name,
        p_street, p_number, p_city, p_state, p_zip, true, 'active'
    )
    RETURNING id INTO v_establishment_id;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.user_company (tenant_id, user_id, company_id)
    VALUES (v_tenant_id, v_owner_user_id, v_company_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, v_company_id, v_establishment_id, v_owner_user_id,
        v_hash
    );

    -- ADR 0056 / #146: a autorização lê user_group, não user_role. O tenant
    -- novo nasce com os grupos-semente e o owner vinculado ao grupo owner.
    PERFORM identity.seed_rbac_groups(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_company_id, v_establishment_id,
        v_owner_user_id;
END;
$$;
-- +goose StatementEnd

-- Reaplica a semente (com as permissões finas) a todos os tenants existentes.
SELECT identity.seed_rbac_groups_all_tenants();

-- +goose Down

-- Restaura as definições anteriores (0049 / 0042).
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
CREATE OR REPLACE FUNCTION identity.create_onboarding(
    p_onboarding_key text,
    p_tenant_name text,
    p_tenant_document text,
    p_company_document text,
    p_company_name text,
    p_company_kind text,
    p_establishment_document text,
    p_establishment_name text,
    p_street text,
    p_number text,
    p_city text,
    p_state text,
    p_zip text,
    p_owner_email text,
    p_owner_name text
)
RETURNS TABLE (
    tenant_id uuid,
    company_id uuid,
    establishment_id uuid,
    owner_user_id uuid
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_company_id uuid;
    v_establishment_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document, p_company_document,
            p_company_name, p_company_kind, p_establishment_document,
            p_establishment_name, p_street, p_number, p_city, p_state,
            p_zip, p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    -- Serializa somente a mesma chave; não abre uma janela entre o replay e
    -- a criação dos registros vinculados.
    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        -- Replay de uma chave já processada: garante o vínculo mesmo que a
        -- chamada original tenha ocorrido antes desta correção.
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (v_existing.tenant_id, v_existing.owner_user_id, v_existing.company_id)
        ON CONFLICT DO NOTHING;
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.company_id,
            v_existing.establishment_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.company (tenant_id, document, name, kind, status)
    VALUES (v_tenant_id, p_company_document, p_company_name, p_company_kind, 'active')
    RETURNING id INTO v_company_id;

    INSERT INTO identity.establishment (
        tenant_id, company_id, document, name, street, number, city, state, zip,
        is_headquarters, status
    )
    VALUES (
        v_tenant_id, v_company_id, p_establishment_document, p_establishment_name,
        p_street, p_number, p_city, p_state, p_zip, true, 'active'
    )
    RETURNING id INTO v_establishment_id;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.user_company (tenant_id, user_id, company_id)
    VALUES (v_tenant_id, v_owner_user_id, v_company_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, v_company_id, v_establishment_id, v_owner_user_id,
        v_hash
    );

    RETURN QUERY SELECT v_tenant_id, v_company_id, v_establishment_id,
        v_owner_user_id;
END;
$$;
-- +goose StatementEnd
