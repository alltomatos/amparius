-- Amparius: ADR 0058 (PR #157), FIN-03A (#158) - title.company_id (L7) e
-- bank_account.opening_balance/opening_balance_at (L8).
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram
-- novas migrations.

-- +goose Up

-- L7 (ADR 0058 secao 1.1): finance.title passa a carregar a empresa de
-- origem, vinda do principal/contexto autenticado (nunca do corpo da
-- requisicao - AGENTS.md regra 2 e invariante 9 do ADR). company_id e
-- NULLABLE: o principal historico sem empresa vira o balde "sem CNPJ" do
-- fluxo de caixa projetado (secao 7), diferente da INV-01A (0047), onde
-- cost_center ficou NOT NULL.
ALTER TABLE finance.title ADD COLUMN company_id uuid;

-- Backfill deterministico, mesmo criterio da 0047: empresa ativa mais
-- antiga do tenant (ORDER BY created_at, id). Tenant sem empresa ativa
-- nenhuma NAO falha aqui (diferenca intencional da 0047): o titulo fica
-- com company_id NULL e entra no balde "sem CNPJ" (secao 7, AC-19).
UPDATE finance.title t
SET company_id = c.id
FROM identity.company c
WHERE c.tenant_id = t.tenant_id
  AND c.status = 'active'
  AND c.deleted_at IS NULL
  AND c.id = (
      SELECT c2.id
      FROM identity.company c2
      WHERE c2.tenant_id = t.tenant_id
        AND c2.status = 'active'
        AND c2.deleted_at IS NULL
      ORDER BY c2.created_at, c2.id
      LIMIT 1
  );

ALTER TABLE finance.title
    ADD CONSTRAINT title_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id);

-- Suporta a projecao por CNPJ (AC-19): titulos de uma empresa nunca somam
-- com outra, e o balde "sem CNPJ" (company_id IS NULL) fica fora do indice
-- parcial porque a consulta por CNPJ especifico sempre filtra IS NOT NULL.
CREATE INDEX title_tenant_company_idx
    ON finance.title (tenant_id, company_id, id)
    WHERE company_id IS NOT NULL;

-- Secao 1.1: o dominio de origem do titulo ganha os valores usados pela
-- consolidacao de evento de funeral (FIN-03C) e pelo plano funerario
-- (FIN-03D/plan_cycle, ver 0058_finance_plan_contract_cycle.sql). Nenhum
-- codigo desta fatia ainda grava esses valores; a migration apenas
-- habilita o dominio para as fatias seguintes nao ficarem bloqueadas.
INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_title_origin', 'funeral_event', 'Evento funerario'),
    ('finance_title_origin', 'plan', 'Plano funerario')
ON CONFLICT (domain_code, code) DO NOTHING;

-- L8 (ADR 0058 secao 1.1 e 7): saldo inicial informado manualmente no
-- cadastro da conta bancaria/caixa; sem OFX/ledger nesta fatia. Conta sem
-- opening_balance_at entra no fluxo projetado com saldo 0 (secao 7).
ALTER TABLE finance.bank_account
    ADD COLUMN opening_balance numeric(18,2) NOT NULL DEFAULT 0
        CHECK (opening_balance >= 0),
    ADD COLUMN opening_balance_at date;

-- +goose Down
ALTER TABLE finance.bank_account
    DROP COLUMN opening_balance_at,
    DROP COLUMN opening_balance;

DELETE FROM identity.domain_value
WHERE domain_code = 'finance_title_origin' AND code IN ('funeral_event', 'plan');

DROP INDEX finance.title_tenant_company_idx;

ALTER TABLE finance.title
    DROP CONSTRAINT title_tenant_company_fk,
    DROP COLUMN company_id;
