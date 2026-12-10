-- Amparius: sub-fatia #260-A2 (parecer de 5810527, itens 1-6): tenant e gestor
-- provisionados SEM empresa, sessão restrita de configuração, vínculo do
-- gestor à primeira matriz e refresh sem empresa.
--
-- Forward-only. 0069/0070 não são tocadas.
--
-- Escopo:
--   1) identity.refresh_token.company_id passa a aceitar NULL: a sessão
--      restrita não tem empresa até a matriz ser cadastrada.
--   2) identity.onboarding_request.company_id/establishment_id passam a
--      aceitar NULL para o provisionamento sem empresa.
--   3) identity.create_onboarding_without_company: cria tenant + owner
--      pending_auth + papel owner + semente RBAC, sem empresa.
--   4) identity.link_user_company: vincula o gestor que cadastrou a primeira
--      matriz (SECURITY DEFINER, tenant do contexto, idempotente).
--
-- Nenhuma permissão nova: o cadastro usa identity.company:read/write e as
-- permissões de configuração já existentes.

-- +goose Up

ALTER TABLE identity.refresh_token
    ALTER COLUMN company_id DROP NOT NULL;
ALTER TABLE identity.onboarding_request
    ALTER COLUMN company_id DROP NOT NULL,
    ALTER COLUMN establishment_id DROP NOT NULL;

-- Provisiona tenant e gestor sem empresa. Mesma idempotência de
-- identity.create_onboarding (chave + hash do payload), mas sem company nem
-- establishment. O owner nasce pending_auth e recebe a semente RBAC completa
-- (owner com identity.company:read/write), sem vínculo de empresa.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding_without_company(
    p_onboarding_key text,
    p_tenant_name text,
    p_tenant_document text,
    p_owner_email text,
    p_owner_name text
)
RETURNS TABLE (
    tenant_id uuid,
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
            v_key, p_tenant_name, p_tenant_document,
            p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        -- Replay devolve o resultado registrado e NÃO roda a semente: a
        -- semente reconstruiria user_group a partir de user_role e
        -- ressuscitaria vínculo revogado (mesma classe do P1 da #260-A).
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, NULL, NULL, v_owner_user_id, v_hash
    );

    PERFORM identity.seed_rbac_groups(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_owner_user_id;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.create_onboarding_without_company(
    text, text, text, text, text
) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.create_onboarding_without_company(
    text, text, text, text, text
) TO amparius_app;

-- Vincula o gestor à empresa que ele acabou de cadastrar. SECURITY DEFINER
-- porque amparius_app só tem SELECT em identity.user_company (migration 0032);
-- o guarda exige o tenant do contexto e valida usuário/empresa do mesmo
-- tenant. Idempotente: replay do cadastro não duplica o vínculo.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.link_user_company(
    p_tenant_id uuid,
    p_user_id uuid,
    p_company_id uuid
)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_user_id IS NULL OR p_company_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id, user_id e company_id obrigatorios';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM identity.app_user
         WHERE tenant_id = p_tenant_id AND id = p_user_id
    ) THEN
        RAISE EXCEPTION 'usuario nao encontrado no tenant' USING ERRCODE = '42501';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM identity.company
         WHERE tenant_id = p_tenant_id AND id = p_company_id
           AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'empresa nao encontrada no tenant' USING ERRCODE = '42501';
    END IF;

    INSERT INTO identity.user_company (tenant_id, user_id, company_id)
    VALUES (p_tenant_id, p_user_id, p_company_id)
    ON CONFLICT DO NOTHING;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.link_user_company(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.link_user_company(uuid, uuid, uuid) TO amparius_app;

-- +goose Down

-- O down NÃO destrói provisionamento. Antes de alterar qualquer coisa, ele
-- verifica se há estado que impede a reversão segura: registro de idempotência
-- sem empresa, refresh de sessão restrita ou tenant sem empresa. Se houver,
-- aborta com mensagem explícita e não toca em dado nenhum.
-- +goose StatementBegin
DO $$
DECLARE
    v_reasons text;
BEGIN
    SELECT string_agg(reason, '; ') INTO v_reasons
      FROM (
          SELECT DISTINCT 'onboarding_request com company_id/establishment_id nulos' AS reason
            FROM identity.onboarding_request
           WHERE company_id IS NULL OR establishment_id IS NULL
          UNION ALL
          SELECT DISTINCT 'refresh_token com company_id nulo'
            FROM identity.refresh_token
           WHERE company_id IS NULL
          UNION ALL
          SELECT DISTINCT 'tenant sem empresa'
            FROM identity.tenant AS t
           WHERE NOT EXISTS (
               SELECT 1 FROM identity.company AS c
                WHERE c.tenant_id = t.id AND c.deleted_at IS NULL
           )
      ) AS blockers;

    IF v_reasons IS NOT NULL THEN
        RAISE EXCEPTION 'reversao da 0071 insegura com provisionamentos pendentes: %', v_reasons;
    END IF;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.link_user_company(uuid, uuid, uuid) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.link_user_company(uuid, uuid, uuid);

REVOKE ALL ON FUNCTION identity.create_onboarding_without_company(
    text, text, text, text, text
) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.create_onboarding_without_company(
    text, text, text, text, text
);

-- Chegando aqui não existe linha nula nem tenant sem empresa: restaurar
-- NOT NULL não perde dado.
ALTER TABLE identity.onboarding_request
    ALTER COLUMN company_id SET NOT NULL,
    ALTER COLUMN establishment_id SET NOT NULL;
ALTER TABLE identity.refresh_token
    ALTER COLUMN company_id SET NOT NULL;
