-- Amparius: fecha a brecha cross-tenant das funções SECURITY DEFINER com
-- tenant por parâmetro (rework RBAC-01B / #146).
-- Forward-only: 0041 e 0050 não são editadas.
--
-- Problema: `identity.create_invite` e `identity.link_user_groups_from_roles`
-- rodam como dono da migração e aceitam `p_tenant_id` arbitrário. Um processo
-- com o papel da aplicação poderia criar usuário ou vínculo em outro tenant.
-- Correção: as duas funções passam a exigir que `p_tenant_id` seja exatamente
-- `current_setting('app.tenant_id')`, senão falham com `42501` sem tocar nada.

-- +goose Up

-- Valida que o tenant pedido é o do contexto da sessão (app.tenant_id).
-- SECURITY INVOKER de propósito: não precisa de privilégio, só lê a sessão.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.require_context_tenant(p_tenant_id uuid)
RETURNS uuid
LANGUAGE plpgsql
STABLE
SET search_path = identity, public
AS $$
DECLARE
    v_context text;
    v_tenant uuid;
BEGIN
    v_context := current_setting('app.tenant_id', true);
    IF v_context IS NULL OR btrim(v_context) = '' THEN
        RAISE EXCEPTION 'tenant ausente no contexto' USING ERRCODE = '42501';
    END IF;
    BEGIN
        v_tenant := v_context::uuid;
    EXCEPTION WHEN others THEN
        RAISE EXCEPTION 'tenant invalido no contexto' USING ERRCODE = '42501';
    END;
    IF p_tenant_id IS DISTINCT FROM v_tenant THEN
        RAISE EXCEPTION 'tenant do contexto diverge do tenant solicitado'
            USING ERRCODE = '42501';
    END IF;
    RETURN v_tenant;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.require_context_tenant(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.require_context_tenant(uuid) TO amparius_app;

-- +goose StatementBegin
-- Cria o usuário convidado (pending_auth) com papéis e empresas vinculados,
-- mesmo padrão privilegiado de identity.create_onboarding (migration 0009):
-- dono ignora RLS, amparius_app só ganha EXECUTE, nunca INSERT direto em
-- app_user/user_role/user_company pelo caminho de convite.
CREATE OR REPLACE FUNCTION identity.create_invite(
    p_tenant_id uuid, p_email text, p_name text,
    p_role_codes text[], p_company_ids uuid[]
)
RETURNS TABLE (user_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_user_id uuid;
    v_role_id uuid;
    v_code text;
    v_company_id uuid;
BEGIN

    -- Isolamento cross-tenant (rework #146): SECURITY DEFINER que recebe o
    -- tenant por parâmetro só pode operar o tenant do contexto da sessão
    -- (app.tenant_id). Sem isto, amparius_app no tenant A criaria usuário ou
    -- vínculo no tenant B.
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_email IS NULL OR p_email <> lower(btrim(p_email)) THEN
        RAISE EXCEPTION 'dados de convite invalidos';
    END IF;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (p_tenant_id, p_email, p_name, 'pending_auth')
    RETURNING id INTO v_user_id;

    FOREACH v_code IN ARRAY p_role_codes LOOP
        SELECT id INTO v_role_id FROM identity.role
         WHERE tenant_id = p_tenant_id AND code = v_code;
        IF v_role_id IS NULL THEN
            RAISE EXCEPTION 'papel desconhecido no convite: %', v_code;
        END IF;
        INSERT INTO identity.user_role (tenant_id, user_id, role_id)
        VALUES (p_tenant_id, v_user_id, v_role_id);
    END LOOP;

    FOREACH v_company_id IN ARRAY p_company_ids LOOP
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (p_tenant_id, v_user_id, v_company_id);
    END LOOP;

    RETURN QUERY SELECT v_user_id;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.link_user_groups_from_roles(p_tenant_id uuid, p_user_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN

    -- Isolamento cross-tenant (rework #146): SECURITY DEFINER que recebe o
    -- tenant por parâmetro só pode operar o tenant do contexto da sessão
    -- (app.tenant_id). Sem isto, amparius_app no tenant A criaria usuário ou
    -- vínculo no tenant B.
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_user_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id e user_id obrigatorios';
    END IF;

    INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
    SELECT p_tenant_id, p_user_id, g.id, NULL
      FROM identity.user_role AS ur
      JOIN identity.role AS r
        ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
      JOIN identity.access_group AS g
        ON g.tenant_id = ur.tenant_id AND g.code = r.code
     WHERE ur.tenant_id = p_tenant_id
       AND ur.user_id = p_user_id
    ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- Restaura as definições anteriores (0041 / 0050), sem a validação de contexto.
-- +goose StatementBegin
-- Cria o usuário convidado (pending_auth) com papéis e empresas vinculados,
-- mesmo padrão privilegiado de identity.create_onboarding (migration 0009):
-- dono ignora RLS, amparius_app só ganha EXECUTE, nunca INSERT direto em
-- app_user/user_role/user_company pelo caminho de convite.
CREATE OR REPLACE FUNCTION identity.create_invite(
    p_tenant_id uuid, p_email text, p_name text,
    p_role_codes text[], p_company_ids uuid[]
)
RETURNS TABLE (user_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_user_id uuid;
    v_role_id uuid;
    v_code text;
    v_company_id uuid;
BEGIN
    IF p_tenant_id IS NULL OR p_email IS NULL OR p_email <> lower(btrim(p_email)) THEN
        RAISE EXCEPTION 'dados de convite invalidos';
    END IF;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (p_tenant_id, p_email, p_name, 'pending_auth')
    RETURNING id INTO v_user_id;

    FOREACH v_code IN ARRAY p_role_codes LOOP
        SELECT id INTO v_role_id FROM identity.role
         WHERE tenant_id = p_tenant_id AND code = v_code;
        IF v_role_id IS NULL THEN
            RAISE EXCEPTION 'papel desconhecido no convite: %', v_code;
        END IF;
        INSERT INTO identity.user_role (tenant_id, user_id, role_id)
        VALUES (p_tenant_id, v_user_id, v_role_id);
    END LOOP;

    FOREACH v_company_id IN ARRAY p_company_ids LOOP
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (p_tenant_id, v_user_id, v_company_id);
    END LOOP;

    RETURN QUERY SELECT v_user_id;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.link_user_groups_from_roles(p_tenant_id uuid, p_user_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    IF p_tenant_id IS NULL OR p_user_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id e user_id obrigatorios';
    END IF;

    INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
    SELECT p_tenant_id, p_user_id, g.id, NULL
      FROM identity.user_role AS ur
      JOIN identity.role AS r
        ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
      JOIN identity.access_group AS g
        ON g.tenant_id = ur.tenant_id AND g.code = r.code
     WHERE ur.tenant_id = p_tenant_id
       AND ur.user_id = p_user_id
    ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
END;
$$;
-- +goose StatementEnd

DROP FUNCTION IF EXISTS identity.require_context_tenant(uuid);
