-- Amparius: ADR 0058 (PR #157), FIN-03D (#161) - fluxo de caixa projetado por
-- CNPJ (secao 7). finance.bank_account.company_id (mesmo padrao L7 da 0057,
-- title.company_id) e finance.cash_flow_setting (secao 1.2, horizonte por
-- CNPJ, L7/L8 ja decididos).
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram
-- novas migrations.

-- +goose Up

-- company_id nullable, mesmo motivo do title.company_id (0057): conta sem
-- empresa ativa no tenant fica no balde "sem CNPJ" e nunca entra na
-- projecao de um CNPJ especifico (AC-19).
ALTER TABLE finance.bank_account ADD COLUMN company_id uuid;

UPDATE finance.bank_account a
SET company_id = c.id
FROM identity.company c
WHERE c.tenant_id = a.tenant_id
  AND c.status = 'active'
  AND c.deleted_at IS NULL
  AND c.id = (
      SELECT c2.id
      FROM identity.company c2
      WHERE c2.tenant_id = a.tenant_id
        AND c2.status = 'active'
        AND c2.deleted_at IS NULL
      ORDER BY c2.created_at, c2.id
      LIMIT 1
  );

ALTER TABLE finance.bank_account
    ADD CONSTRAINT bank_account_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id);

-- Suporta a soma de saldo inicial por CNPJ (secao 7, AC-18); igual ao
-- title_tenant_company_idx da 0057, so entra no indice quem tem empresa.
CREATE INDEX bank_account_tenant_company_idx
    ON finance.bank_account (tenant_id, company_id, id)
    WHERE company_id IS NOT NULL;

-- finance.cash_flow_setting: horizonte de projecao configuravel por CNPJ
-- (secao 1.2). Sem linha para o par tenant+company, o horizonte default e
-- 90 dias (resolvido no codigo Go, nao aqui); o horizonte de um CNPJ nunca
-- e herdado por outro (AC-19).
CREATE TABLE finance.cash_flow_setting (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    horizon_days integer NOT NULL DEFAULT 90 CHECK (horizon_days BETWEEN 1 AND 365),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_flow_setting_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_flow_setting_tenant_company_uq UNIQUE (tenant_id, company_id),
    CONSTRAINT cash_flow_setting_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);

ALTER TABLE finance.cash_flow_setting ENABLE ROW LEVEL SECURITY;

-- company_id NOT NULL aqui (configuracao sempre amarrada a uma empresa):
-- politica combina tenant e empresa na mesma clausula permissiva, mesmo
-- padrao da plan_contract_tenant_company_isolation (0058) - duas politicas
-- separadas deixariam passar leitura cross-company (Postgres OR entre
-- politicas permissivas).
CREATE POLICY cash_flow_setting_tenant_company_isolation ON finance.cash_flow_setting
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

GRANT SELECT, INSERT ON finance.cash_flow_setting TO amparius_app;
GRANT UPDATE (horizon_days, version, updated_at) ON finance.cash_flow_setting TO amparius_app;

-- +goose Down
REVOKE UPDATE (horizon_days, version, updated_at) ON finance.cash_flow_setting FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_flow_setting FROM amparius_app;

DROP POLICY cash_flow_setting_tenant_company_isolation ON finance.cash_flow_setting;

DROP TABLE finance.cash_flow_setting;

DROP INDEX finance.bank_account_tenant_company_idx;

ALTER TABLE finance.bank_account
    DROP CONSTRAINT bank_account_tenant_company_fk,
    DROP COLUMN company_id;
