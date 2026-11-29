-- Amparius: novo resultado de auditoria para a seleção de empresa pós-senha.
-- Forward-only: correções futuras devem ser novas migrações.
--
-- AUTH-01D.0 fecha a Lacuna 1 do desenho de telas
-- (docs/design/auth-01d-telas-login.md §8.1): POST /v1/auth/login aceita
-- companyId ausente e, com senha correta e mais de uma empresa vinculada,
-- devolve a lista real de empresas (nunca antes da senha). Essa resposta não
-- é sucesso (nenhum token emitido) nem falha de credencial; precisa de um
-- valor de auditoria próprio para não ser confundida com 'success' nem
-- ficar sem rastro nenhum.

-- +goose Up
ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke',
        'company_selection_required'
    ));

-- +goose Down
ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke'
    ));
