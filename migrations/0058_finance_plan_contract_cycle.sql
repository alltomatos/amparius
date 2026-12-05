-- Amparius: ADR 0058 (PR #157), FIN-03A (#158) - finance.plan_contract e
-- finance.plan_cycle (secao 1.2, L5 decidida em 05/12/2026).
-- Escopo desta migration e SOMENTE schema/RLS/grants/indices; geracao de
-- ciclo e titulo, suspensao/cancelamento e o job de recorrencia (L6) ficam
-- para o codigo Go (dono: Engenheiro de Dados fecha aqui, Engenheiro Go
-- continua).
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram
-- novas migrations.

-- +goose Up

INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_plan_contract_mode', 'single', 'Venda unica'),
    ('finance_plan_contract_mode', 'subscription', 'Assinatura'),
    ('finance_plan_contract_status', 'active', 'Ativo'),
    ('finance_plan_contract_status', 'suspended', 'Suspenso'),
    ('finance_plan_contract_status', 'cancelled', 'Cancelado'),
    ('finance_plan_contract_status', 'ended', 'Encerrado'),
    ('finance_plan_cycle_status', 'pending', 'Pendente'),
    ('finance_plan_cycle_status', 'billed', 'Faturado'),
    ('finance_plan_cycle_status', 'cancelled', 'Cancelado')
ON CONFLICT (domain_code, code) DO NOTHING;

-- finance.plan_contract: contrato de cobranca do plano funerario (venda
-- unica ou assinatura). package_id/party_id sao referencias opacas a
-- catalog.* e party.* - nenhum JOIN entre schemas (AGENTS.md secao 4,
-- AC-16, AC-28). Preco e composicao vem em snapshot (package_name, amount)
-- resolvidos pelo servico publico do catalogo no momento do cadastro;
-- mudar o preco no catalogo depois nao altera o contrato (AC-13).
CREATE TABLE finance.plan_contract (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    party_id uuid NOT NULL,
    package_id uuid NOT NULL,
    package_name text NOT NULL CHECK (length(btrim(package_name)) > 0),
    price_list_id uuid,
    mode text NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount > 0),
    installments_count integer CHECK (installments_count IS NULL OR installments_count > 0),
    billing_day integer,
    start_date date NOT NULL,
    end_date date,
    status text NOT NULL,
    idempotency_key text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT plan_contract_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT plan_contract_tenant_idempotency_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT plan_contract_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT plan_contract_dates_ck CHECK (end_date IS NULL OR end_date >= start_date),
    -- billing_day fixo por contrato, imutavel apos o cadastro (L5): so faz
    -- sentido em modo subscription, dentro do ciclo mensal de faturamento.
    CONSTRAINT plan_contract_installments_ck
        CHECK (mode <> 'single' OR (installments_count IS NOT NULL AND installments_count > 0)),
    CONSTRAINT plan_contract_billing_day_ck
        CHECK (mode <> 'subscription' OR (billing_day IS NOT NULL AND billing_day BETWEEN 1 AND 28))
);

-- finance.plan_cycle: ciclo mensal de cobranca de um plan_contract. Um
-- ciclo billed sempre tem titulo (AC-14); nao pode existir dois ciclos
-- para a mesma competencia do mesmo contrato (invariante 7 do ADR).
CREATE TABLE finance.plan_cycle (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    plan_contract_id uuid NOT NULL,
    competence date NOT NULL,
    due_date date NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount > 0),
    title_id uuid,
    status text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT plan_cycle_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT plan_cycle_tenant_contract_competence_uq
        UNIQUE (tenant_id, plan_contract_id, competence),
    CONSTRAINT plan_cycle_tenant_contract_fk
        FOREIGN KEY (tenant_id, plan_contract_id)
        REFERENCES finance.plan_contract (tenant_id, id),
    CONSTRAINT plan_cycle_tenant_title_fk
        FOREIGN KEY (tenant_id, title_id)
        REFERENCES finance.title (tenant_id, id),
    CONSTRAINT plan_cycle_billed_has_title_ck
        CHECK (status <> 'billed' OR title_id IS NOT NULL)
);

CREATE INDEX plan_contract_tenant_company_idx
    ON finance.plan_contract (tenant_id, company_id, id);
CREATE INDEX plan_contract_tenant_party_idx
    ON finance.plan_contract (tenant_id, party_id, id);
CREATE INDEX plan_cycle_tenant_pending_idx
    ON finance.plan_cycle (tenant_id, status, due_date)
    WHERE status = 'pending';

-- Dominios validados por trigger dedicado (nao reaproveita
-- finance.validate_domains da 0003 para manter esta migration
-- independente e totalmente reversivel no Down).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_plan_domains() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'plan_contract' THEN
        PERFORM finance.assert_domain_value('finance_plan_contract_mode', NEW.mode, 'mode');
        PERFORM finance.assert_domain_value('finance_plan_contract_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'plan_cycle' THEN
        PERFORM finance.assert_domain_value('finance_plan_cycle_status', NEW.status, 'status');
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER plan_contract_validate_domains
    BEFORE INSERT OR UPDATE OF mode, status ON finance.plan_contract
    FOR EACH ROW EXECUTE FUNCTION finance.validate_plan_domains();

CREATE TRIGGER plan_cycle_validate_domains
    BEFORE INSERT OR UPDATE OF status ON finance.plan_cycle
    FOR EACH ROW EXECUTE FUNCTION finance.validate_plan_domains();

ALTER TABLE finance.plan_contract ENABLE ROW LEVEL SECURITY;
ALTER TABLE finance.plan_cycle ENABLE ROW LEVEL SECURITY;

-- plan_contract carrega company_id: a politica combina tenant e empresa do
-- contexto na mesma politica permissiva (padrao da 0047/cost_center),
-- porque o Postgres combina politicas permissivas com OR - duas politicas
-- separadas deixariam passar leitura cross-company.
CREATE POLICY plan_contract_tenant_company_isolation ON finance.plan_contract
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

-- plan_cycle nao carrega company_id proprio: a empresa vem do contrato-pai
-- (FK composta por tenant), isolamento aqui e so por tenant.
CREATE POLICY plan_cycle_tenant_isolation ON finance.plan_cycle
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.plan_contract, finance.plan_cycle TO amparius_app;

-- UPDATE minimo: plan_contract so muda de estado (ativo/suspenso/
-- cancelado/encerrado - L5, sempre manual, sem reajuste automatico nesta
-- fatia); plan_cycle so muda de pending para billed/cancelled, amarrando o
-- titulo gerado. Nenhuma outra coluna recebe UPDATE (preco, datas e
-- billing_day sao imutaveis apos o cadastro).
GRANT UPDATE (status, version, updated_at) ON finance.plan_contract TO amparius_app;
GRANT UPDATE (status, title_id, version, updated_at) ON finance.plan_cycle TO amparius_app;

-- +goose Down
REVOKE UPDATE (status, title_id, version, updated_at) ON finance.plan_cycle FROM amparius_app;
REVOKE UPDATE (status, version, updated_at) ON finance.plan_contract FROM amparius_app;
REVOKE SELECT, INSERT ON finance.plan_contract, finance.plan_cycle FROM amparius_app;

DROP POLICY plan_cycle_tenant_isolation ON finance.plan_cycle;
DROP POLICY plan_contract_tenant_company_isolation ON finance.plan_contract;

DROP TRIGGER plan_cycle_validate_domains ON finance.plan_cycle;
DROP TRIGGER plan_contract_validate_domains ON finance.plan_contract;
DROP FUNCTION finance.validate_plan_domains();

DROP TABLE finance.plan_cycle;
DROP TABLE finance.plan_contract;

DELETE FROM identity.domain_value
WHERE domain_code IN ('finance_plan_contract_mode', 'finance_plan_contract_status', 'finance_plan_cycle_status');
