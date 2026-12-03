-- Amparius: novo resultado de auditoria para login sem permissão efetiva
-- (ADR 0056 §4, RBAC-01A / #144).
-- Forward-only: correções futuras devem ser novas migrações; a migração
-- 0043 que criou o CHECK anterior não é editada.

-- +goose Up
ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke',
        'company_selection_required', 'no_permission'
    ));

-- +goose Down
ALTER TABLE identity.login_audit
    DROP CONSTRAINT login_audit_result_check,
    ADD CONSTRAINT login_audit_result_check CHECK (result IN (
        'success', 'invalid_credentials', 'locked', 'pending_auth',
        'refresh_reuse_detected', 'logout', 'revoke',
        'company_selection_required'
    ));
