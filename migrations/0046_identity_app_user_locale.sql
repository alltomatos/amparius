-- Amparius: locale da interface por usuário autenticado (I18N-01B.1,
-- ADR 0049 §2). Preferência de exibição; não altera moeda nem fiscal.
-- Forward-only: correções futuras devem ser novas migrações.

-- +goose Up
ALTER TABLE identity.app_user
    ADD COLUMN locale text NOT NULL DEFAULT 'pt-BR'
    CHECK (locale IN ('pt-BR', 'pt-PT', 'es-419'));

-- Desde a 0041 o UPDATE em identity.app_user é concedido por coluna. Sem este
-- grant o autosserviço (PUT /v1/users/me/ui-preference) falha em runtime ao
-- gravar o locale; nenhuma outra coluna ganha escrita.
GRANT UPDATE (locale) ON identity.app_user TO amparius_app;

-- +goose Down
REVOKE UPDATE (locale) ON identity.app_user FROM amparius_app;
ALTER TABLE identity.app_user DROP COLUMN locale;
