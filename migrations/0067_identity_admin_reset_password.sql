-- Amparius: redefinicao de senha por administrador (fatia 3 da fila
-- RBAC/Acessos, decisao do Ronaldo, 07/12/2026).
-- Forward-only: correcoes futuras devem ser novas migrations.
--
-- amparius_app nao ganha UPDATE direto em identity.app_user para gravar
-- password_hash fora do fluxo de bootstrap/recovery (migration 0041): esta
-- funcao SECURITY DEFINER e o unico caminho para o administrador definir uma
-- nova senha sem o token de ativacao/recuperacao. Usuario ainda pending_auth
-- (sem bootstrap concluido) nao tem senha a redefinir — o caminho correto
-- continua sendo reenviar o convite (POST .../resend-invite); a funcao
-- recusa com ERRCODE P0002, distinto de "nao encontrado"/"versao
-- divergente", para a camada Go devolver um erro de dominio proprio em vez
-- de um 404/409 incorreto. A redefinicao tambem bumpa permission_version
-- (mesmo efeito de desativar, migration 0056 Sec3): a sessao antiga cai no
-- proximo clique mesmo antes do RevokeAllRefreshTokens explicito que a
-- aplicacao chama a seguir.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION identity.admin_reset_password(
    p_tenant_id uuid,
    p_user_id uuid,
    p_expected_version integer,
    p_password_hash text,
    p_password_algo text
) RETURNS TABLE (
    id uuid, email text, name text, status text,
    version integer, permission_version integer
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_status text;
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    SELECT au.status INTO v_status
      FROM identity.app_user AS au
     WHERE au.tenant_id = p_tenant_id
       AND au.id = p_user_id
     FOR UPDATE;

    IF NOT FOUND THEN
        RETURN;
    END IF;
    IF v_status = 'pending_auth' THEN
        RAISE EXCEPTION 'usuario pendente de ativacao nao pode ter senha redefinida pelo administrador'
            USING ERRCODE = 'P0002';
    END IF;

    RETURN QUERY
    UPDATE identity.app_user AS au
       SET password_hash = p_password_hash,
           password_algo = p_password_algo,
           password_updated_at = now(),
           failed_attempts = 0,
           locked_until = NULL,
           permission_version = au.permission_version + 1,
           version = au.version + 1,
           updated_at = now()
     WHERE au.tenant_id = p_tenant_id
       AND au.id = p_user_id
       AND au.version = p_expected_version
     RETURNING au.id, au.email, au.name, au.status, au.version, au.permission_version;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.admin_reset_password(uuid, uuid, integer, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.admin_reset_password(uuid, uuid, integer, text, text) TO amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.admin_reset_password(uuid, uuid, integer, text, text) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.admin_reset_password(uuid, uuid, integer, text, text);
