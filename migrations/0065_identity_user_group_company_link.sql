-- Amparius: corrige o vinculo de empresa ausente no cadastro/atribuicao de
-- usuario (achado CI/CD em hml, API 455811c, Goose 64): POST
-- /v1/identity/users e PUT /v1/identity/users/{id}/groups/{groupId} gravavam
-- identity.user_group com company_id, mas nunca identity.user_company, e o
-- bootstrap/login seguinte falhava com 403 COMPANY_NOT_ALLOWED mesmo com o
-- vinculo de grupo correto. POST ja foi corrigido passando p_company_ids para
-- identity.create_invite (migration 0041/0053, sem mudanca de schema). Esta
-- migration fecha o mesmo buraco no PUT administrativo: amparius_app só tem
-- GRANT SELECT em identity.user_company (migration 0032), então o vinculo
-- INSERT precisa de uma função SECURITY DEFINER com o mesmo guarda de tenant
-- de identity.create_invite (migration 0053).
-- Forward-only: 0032/0041/0053 não são editadas.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION identity.assign_user_group(
    p_tenant_id uuid,
    p_user_id uuid,
    p_group_id uuid,
    p_company_id uuid,
    p_assigned_by uuid
) RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    -- Isolamento cross-tenant (mesmo guarda de identity.create_invite,
    -- migration 0053): amparius_app não pode vincular grupo/empresa fora do
    -- tenant do contexto da sessão.
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_user_id IS NULL OR p_group_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id, user_id e group_id obrigatorios';
    END IF;

    INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id, assigned_by)
    VALUES (p_tenant_id, p_user_id, p_group_id, p_company_id, p_assigned_by)
    ON CONFLICT (tenant_id, user_id, group_id)
    DO UPDATE SET company_id = EXCLUDED.company_id,
                  assigned_by = EXCLUDED.assigned_by,
                  assigned_at = now();

    -- Vínculo explícito à empresa: o usuário só consegue logar/bootstrap em
    -- uma empresa presente em identity.user_company (ADR 0048 §5). Um grupo
    -- sem company_id (escopo global do tenant) não dá, por si só, acesso a
    -- nenhuma empresa específica — nada a inserir aqui nesse caso.
    IF p_company_id IS NOT NULL THEN
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (p_tenant_id, p_user_id, p_company_id)
        ON CONFLICT (tenant_id, user_id, company_id) DO NOTHING;
    END IF;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.assign_user_group(uuid, uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.assign_user_group(uuid, uuid, uuid, uuid, uuid) TO amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.assign_user_group(uuid, uuid, uuid, uuid, uuid) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.assign_user_group(uuid, uuid, uuid, uuid, uuid);
