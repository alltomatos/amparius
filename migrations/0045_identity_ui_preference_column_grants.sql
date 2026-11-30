-- Amparius: grants por coluna em identity.ui_preference (correção de
-- 30/11/2026 sobre a migration 0044).
--
-- A 0044 concedeu UPDATE na tabela inteira a amparius_app, contrariando a
-- convenção de privilégio mínimo por coluna (ver 0041_identity_auth_credentials.sql).
-- O fluxo de autosserviço (identity.Repository.PutUIPreference) só escreve
-- nav_mode e updated_at; nenhuma outra coluna precisa de UPDATE.
--
-- Forward-only: a 0044 permanece intacta; esta migração corrige o grant.

-- +goose Up
REVOKE UPDATE ON identity.ui_preference FROM amparius_app;

GRANT UPDATE (nav_mode, updated_at) ON identity.ui_preference TO amparius_app;

-- +goose Down
REVOKE UPDATE (nav_mode, updated_at) ON identity.ui_preference FROM amparius_app;

GRANT UPDATE ON identity.ui_preference TO amparius_app;
