-- Amparius: ciclo de vida administrativo de usuario (RBAC-01C, follow-up
-- #148 do RBAC-01B/#146) e arquivamento de grupo customizado.
-- Forward-only: correcoes futuras devem ser novas migrations.
--
-- identity.app_user ganha `version` para concorrencia otimista do PATCH
-- administrativo (name/status), separado de `permission_version` (ADR 0056
-- Sec3), que continua sendo a versao de AUTORIZACAO usada no claim `pver`.
-- A mudanca de status e feita por uma funcao SECURITY DEFINER com guarda de
-- tenant (mesmo padrao de identity.create_invite / identity.
-- link_user_groups_from_roles, migration 0053): amparius_app nao ganha
-- UPDATE direto em identity.app_user para este fluxo, e desativar incrementa
-- permission_version na mesma transacao, derrubando a sessao no proximo
-- clique (ADR 0056 Sec3) sem esperar o RevokeAllRefreshTokens explicito que a
-- camada de aplicacao chama a seguir.
--
-- identity.access_group ganha `archived_at`: grupo customizado arquivado
-- para de aceitar vinculo ou matriz nova, mas o historico permanece legivel.
--
-- identity.login_audit ganha o resultado 'disabled': usuario desativado que
-- tenta logar com senha correta (migration 0050 fixou o CHECK anterior, sem
-- este valor).

-- +goose Up

ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke',
        'company_selection_required', 'no_permission', 'disabled'
    ));

ALTER TABLE identity.app_user
    ADD COLUMN version integer NOT NULL DEFAULT 1 CHECK (version > 0);

ALTER TABLE identity.access_group
    ADD COLUMN archived_at timestamptz;

-- +goose StatementBegin
CREATE FUNCTION identity.update_user_admin(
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
    -- Mesmo guarda de contexto de identity.create_invite /
    -- identity.link_user_groups_from_roles (migration 0053).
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

REVOKE ALL ON FUNCTION identity.update_user_admin(uuid, uuid, text, text, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.update_user_admin(uuid, uuid, text, text, integer) TO amparius_app;

-- Reenvio de convite: invalida tokens de bootstrap ainda nao consumidos antes
-- de a aplicacao emitir um novo (identity.credential_token so concede
-- SELECT/INSERT a amparius_app desde a migration 0041 — nenhum UPDATE direto
-- de consumed_at fora de identity.complete_credential).
-- +goose StatementBegin
CREATE FUNCTION identity.invalidate_credential_tokens(
    p_tenant_id uuid,
    p_user_id uuid,
    p_purpose text
) RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    UPDATE identity.credential_token
       SET consumed_at = now()
     WHERE tenant_id = p_tenant_id
       AND user_id = p_user_id
       AND purpose = p_purpose
       AND consumed_at IS NULL;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.invalidate_credential_tokens(uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.invalidate_credential_tokens(uuid, uuid, text) TO amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.invalidate_credential_tokens(uuid, uuid, text) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.invalidate_credential_tokens(uuid, uuid, text);
REVOKE ALL ON FUNCTION identity.update_user_admin(uuid, uuid, text, text, integer) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.update_user_admin(uuid, uuid, text, text, integer);
ALTER TABLE identity.access_group DROP COLUMN archived_at;
ALTER TABLE identity.app_user DROP COLUMN version;

ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke',
        'company_selection_required', 'no_permission'
    ));
