-- +goose Up
ALTER TABLE finance.bank_account ADD COLUMN idempotency_key text;

CREATE UNIQUE INDEX bank_account_tenant_idempotency_uq
    ON finance.bank_account (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- Defesa de concorrência para o identificador bancário completo em linhas
-- criadas pela API (idempotency_key preenchida). Linhas legadas (sem chave)
-- ficam fora do índice para não falhar em duplicidades históricas; o
-- repositório as considera na checagem sob lock com o mesmo trim/nulo.
-- Expressões explícitas: texto, sem cast numérico (zeros à esquerda preservados).
CREATE UNIQUE INDEX bank_account_creation_identifier_uq
    ON finance.bank_account (
        tenant_id,
        company_id,
        (NULLIF(btrim(bank_code), '')),
        (NULLIF(btrim(branch), '')),
        (NULLIF(btrim(account_number), ''))
    )
    WHERE idempotency_key IS NOT NULL
      AND company_id IS NOT NULL
      AND NULLIF(btrim(bank_code), '') IS NOT NULL
      AND NULLIF(btrim(branch), '') IS NOT NULL
      AND NULLIF(btrim(account_number), '') IS NOT NULL;

-- Rede de segurança: toda conta criada pela API (que sempre grava
-- idempotency_key) tem empresa; legado/fixtures sem chave e sem company_id
-- continuam válidos.
ALTER TABLE finance.bank_account
    ADD CONSTRAINT bank_account_company_required_on_key_ck
    CHECK (idempotency_key IS NULL OR company_id IS NOT NULL);

-- +goose Down
ALTER TABLE finance.bank_account DROP CONSTRAINT bank_account_company_required_on_key_ck;
DROP INDEX finance.bank_account_creation_identifier_uq;
DROP INDEX finance.bank_account_tenant_idempotency_uq;
ALTER TABLE finance.bank_account DROP COLUMN idempotency_key;
