-- Amparius: idempotencia persistida para a criacao de grupo de acesso
-- (RBAC-01B, #146 — correcao de smoke: replay com corpo diferente devolvia
-- 201 em vez de 409 IDEMPOTENCY_CONFLICT, porque POST /v1/identity/groups so
-- validava a presenca do cabecalho Idempotency-Key, sem comparar o
-- fingerprint do corpo. Mesmo padrao de entitlement.mutation_idempotency
-- (migrations/control/0003_entitlement_cp06.sql), isolado por tenant via RLS
-- porque esta tabela vive no pool de tenant, nao no control plane.
-- Forward-only: correcoes futuras devem ser novas migrations.

-- +goose Up

CREATE TABLE identity.group_mutation_idempotency (
    tenant_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    operation text NOT NULL,
    request_hash text NOT NULL,
    result jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT group_mutation_idempotency_pk PRIMARY KEY (tenant_id, idempotency_key),
    CONSTRAINT group_mutation_idempotency_key_ck CHECK (length(idempotency_key) BETWEEN 1 AND 200),
    CONSTRAINT group_mutation_idempotency_hash_ck CHECK (length(request_hash) = 64)
);

ALTER TABLE identity.group_mutation_idempotency ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_mutation_idempotency_tenant_isolation ON identity.group_mutation_idempotency
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- GRANT por coluna (ADR 0048 §2): a aplicação só atualiza o resultado
-- cacheado do replay, nunca a chave, operação ou hash já gravados.
GRANT SELECT, INSERT ON identity.group_mutation_idempotency TO amparius_app;
GRANT UPDATE (result) ON identity.group_mutation_idempotency TO amparius_app;

-- +goose Down
DROP TABLE identity.group_mutation_idempotency;
