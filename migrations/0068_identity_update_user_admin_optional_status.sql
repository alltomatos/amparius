-- +goose Up
-- +goose StatementBegin

-- Fatia 3 do RBAC/identidade — correção pós-reteste (decisão do Ronaldo,
-- 07/12/2026): o contrato identity-rbac-admin-v1 sempre previu "name e/ou
-- status" no PATCH administrativo, mas identity.update_user_admin
-- (migration 0056) gravava status = p_status sem COALESCE, exigindo o
-- status vigente em toda chamada (inclusive para renomear). Substitui a
-- função por CREATE OR REPLACE — nenhuma migração aplicada é editada.
CREATE OR REPLACE FUNCTION identity.update_user_admin(
    p_tenant_id uuid,
    p_user_id uuid,
    p_name text,
    p_status text,
    p_expected_version integer
) RETURNS TABLE (
    id uuid, email text, name text, status text,
    version integer, permission_version integer
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    RETURN QUERY
    UPDATE identity.app_user AS au
       SET name = COALESCE(p_name, au.name),
           status = COALESCE(p_status, au.status),
           version = au.version + 1,
           permission_version = au.permission_version
               + (CASE WHEN p_status IS NOT NULL AND au.status IS DISTINCT FROM p_status THEN 1 ELSE 0 END),
           updated_at = now()
     WHERE au.tenant_id = p_tenant_id
       AND au.id = p_user_id
       AND au.version = p_expected_version
     RETURNING au.id, au.email, au.name, au.status, au.version, au.permission_version;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.update_user_admin(
    p_tenant_id uuid,
    p_user_id uuid,
    p_name text,
    p_status text,
    p_expected_version integer
) RETURNS TABLE (
    id uuid, email text, name text, status text,
    version integer, permission_version integer
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    RETURN QUERY
    UPDATE identity.app_user AS au
       SET name = COALESCE(p_name, au.name),
           status = p_status,
           version = au.version + 1,
           permission_version = au.permission_version
               + (CASE WHEN au.status IS DISTINCT FROM p_status THEN 1 ELSE 0 END),
           updated_at = now()
     WHERE au.tenant_id = p_tenant_id
       AND au.id = p_user_id
       AND au.version = p_expected_version
     RETURNING au.id, au.email, au.name, au.status, au.version, au.permission_version;
END;
$$;
-- +goose StatementEnd
