-- Amparius: preferência de navegação do usuário no client web (AUTH-01D §10.1,
-- docs/design/ux-navegacao-modulos-client-web.md). Autosserviço: cada usuário
-- só lê/grava a própria linha, nunca a de outro usuário do mesmo tenant.
-- Forward-only: correções futuras devem ser novas migrações.

-- +goose Up
CREATE TABLE identity.ui_preference (
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    user_id uuid NOT NULL,
    nav_mode text NOT NULL DEFAULT 'top' CHECK (nav_mode IN ('top', 'sidebar')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id),
    CONSTRAINT ui_preference_tenant_user_fk
        FOREIGN KEY (tenant_id, user_id)
        REFERENCES identity.app_user (tenant_id, id)
);

ALTER TABLE identity.ui_preference ENABLE ROW LEVEL SECURITY;

CREATE POLICY ui_preference_tenant_isolation ON identity.ui_preference
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT, UPDATE ON identity.ui_preference TO amparius_app;

-- +goose Down
DROP TABLE identity.ui_preference;
