-- Amparius: backfill do vinculo identity.user_company para usuarios ja
-- afetados pelo achado CI/CD em hml (API 455811c, Goose 64), antes da
-- correcao da migration 0057: POST /v1/identity/users e PUT
-- /v1/identity/users/{id}/groups/{groupId} gravavam identity.user_group com
-- company_id mas nunca identity.user_company, deixando o bootstrap/login
-- desses usuarios em 403 COMPANY_NOT_ALLOWED. A partir da 0057, novos
-- cadastros/atribuicoes ja gravam os dois vinculos; esta migration fecha o
-- buraco retroativo para quem ja ficou nesse estado quebrado.
-- Numeracao: proxima livre nesta branch e 0058 (main em 0056). Ha outra
-- fatia (FIN-03F) referenciada na memoria do time chegando a 0064 em outra
-- linha ainda nao mesclada aqui — avisar o CI/CD sobre possivel colisao de
-- numero de migration ao integrar as duas fatias; quem mesclar por ultimo
-- renumera a propria.
-- Forward-only: 0032/0057 nao sao editadas.

-- +goose Up
-- +goose StatementBegin
INSERT INTO identity.user_company (tenant_id, user_id, company_id)
SELECT DISTINCT ug.tenant_id, ug.user_id, ug.company_id
FROM identity.user_group ug
WHERE ug.company_id IS NOT NULL
ON CONFLICT (tenant_id, user_id, company_id) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- Backfill nao e reversivel de forma segura: nao ha como distinguir, no
-- down, os vinculos que o backfill criou dos que ja existiam ou dos criados
-- depois pelo fluxo normal (0057). Down vazio, intencional (forward-only).
