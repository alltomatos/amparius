-- Amparius: reclassificacao auditada de centro de custo em titulo existente
-- (FIN-01D / issue #147, ADR 0054 §4, decisao de Ronaldo: opcao B).
--
-- A 0046 criou finance.title.cost_center_id mas amparius_app so tinha
-- SELECT/INSERT na tabela (0015): o campo ficava gravado na criacao e dormente
-- depois. Esta migracao concede o UPDATE minimo (3 colunas) e amarra a
-- reclassificacao a uma trilha de auditoria append-only (audit.log, 0033),
-- com chave de idempotencia e controle de concorrencia otimista por version.
--
-- Forward-only: 0046 permanece intacta.

-- +goose Up
ALTER TABLE finance.title
    ADD COLUMN cost_center_reclass_idempotency_key text;

CREATE UNIQUE INDEX title_tenant_cost_center_reclass_key_uq
    ON finance.title (tenant_id, cost_center_reclass_idempotency_key)
    WHERE cost_center_reclass_idempotency_key IS NOT NULL;

-- Grant minimo: somente as 3 colunas que o fluxo de reclassificacao escreve.
-- Nenhuma outra coluna de finance.title recebe UPDATE nesta fatia.
GRANT UPDATE (cost_center_id, cost_center_reclass_idempotency_key, updated_at, version)
    ON finance.title TO amparius_app;

-- +goose Down
REVOKE UPDATE (cost_center_id, cost_center_reclass_idempotency_key, updated_at, version)
    ON finance.title FROM amparius_app;

DROP INDEX finance.title_tenant_cost_center_reclass_key_uq;

ALTER TABLE finance.title
    DROP COLUMN cost_center_reclass_idempotency_key;
