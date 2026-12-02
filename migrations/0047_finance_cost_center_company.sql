-- Amparius: centro de custo pertence ao CNPJ (ADR 0054 / INV-01A #141).
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram novas
-- migrations.

-- +goose Up
ALTER TABLE finance.cost_center ADD COLUMN company_id uuid;

-- Backfill deterministico: cada centro existente vai para a empresa ativa mais
-- antiga do mesmo tenant (ORDER BY created_at, id). Nenhuma empresa e criada
-- para satisfazer a FK.
UPDATE finance.cost_center cc
SET company_id = c.id
FROM identity.company c
WHERE c.tenant_id = cc.tenant_id
  AND c.status = 'active'
  AND c.deleted_at IS NULL
  AND c.id = (
      SELECT c2.id
      FROM identity.company c2
      WHERE c2.tenant_id = cc.tenant_id
        AND c2.status = 'active'
        AND c2.deleted_at IS NULL
      ORDER BY c2.created_at, c2.id
      LIMIT 1
  );

-- Sem empresa ativa no tenant a implantacao falha explicitamente: o backfill
-- nunca inventa CNPJ nem empresa ficticia (AGENTS.md #1 e #8).
-- +goose StatementBegin
DO $$
DECLARE v_pending bigint;
BEGIN
    SELECT count(*) INTO v_pending
    FROM finance.cost_center
    WHERE company_id IS NULL;
    IF v_pending > 0 THEN
        RAISE EXCEPTION 'centro de custo sem empresa ativa no tenant (% centro(s)); backfill nao pode inventar CNPJ', v_pending;
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE finance.cost_center ALTER COLUMN company_id SET NOT NULL;

-- O codigo passa a ser unico por empresa, nao por tenant: dois CNPJs do mesmo
-- tenant podem usar o mesmo codigo (ex. atendimento, transporte).
ALTER TABLE finance.cost_center
    DROP CONSTRAINT cost_center_tenant_code_uq,
    ADD CONSTRAINT cost_center_tenant_company_code_uq
        UNIQUE (tenant_id, company_id, code),
    ADD CONSTRAINT cost_center_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id);

CREATE INDEX cost_center_tenant_company_idx
    ON finance.cost_center (tenant_id, company_id, id);

-- RLS: tenant e empresa do contexto autenticado, nunca do corpo HTTP.
-- A ADR 0054 descreve a politica de empresa como aditiva; como o PostgreSQL
-- combina politicas permissivas com OR, manter a politica somente de tenant ao
-- lado deixaria a leitura cross-company passar. Por isso as duas condicoes
-- viram uma unica politica, igual ao padrao de 0020/0021 (fiscal_config e
-- certificate). Sem app.company_id na transacao nenhum centro e visivel.
DROP POLICY cost_center_tenant_isolation ON finance.cost_center;

CREATE POLICY cost_center_tenant_company_isolation ON finance.cost_center
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

-- Titulo pode carregar centro de custo opcional; titulo sem centro continua
-- valido e nenhum titulo existente e migrado.
ALTER TABLE finance.title ADD COLUMN cost_center_id uuid;

ALTER TABLE finance.title
    ADD CONSTRAINT title_tenant_cost_center_fk
        FOREIGN KEY (tenant_id, cost_center_id)
        REFERENCES finance.cost_center (tenant_id, id);

CREATE INDEX title_tenant_cost_center_idx
    ON finance.title (tenant_id, cost_center_id)
    WHERE cost_center_id IS NOT NULL;

-- O trigger valida, na mesma transacao, que o centro pertence a empresa do
-- contexto (app.company_id) e ao tenant do titulo. A consulta dentro do
-- trigger roda com RLS ativa: centro de outra empresa nao existe para o papel
-- da aplicacao.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.assert_cost_center_company() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE v_company uuid;
BEGIN
    IF NEW.cost_center_id IS NULL THEN
        RETURN NEW;
    END IF;
    v_company := NULLIF(current_setting('app.company_id', true), '')::uuid;
    IF v_company IS NULL THEN
        RAISE EXCEPTION 'centro de custo exige empresa no contexto';
    END IF;
    IF NOT EXISTS (
        SELECT 1
        FROM finance.cost_center cc
        WHERE cc.tenant_id = NEW.tenant_id
          AND cc.id = NEW.cost_center_id
          AND cc.company_id = v_company
    ) THEN
        RAISE EXCEPTION 'centro de custo de outra empresa ou tenant';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER title_assert_cost_center_company
    BEFORE INSERT OR UPDATE OF cost_center_id ON finance.title
    FOR EACH ROW EXECUTE FUNCTION finance.assert_cost_center_company();

-- +goose Down
DROP TRIGGER title_assert_cost_center_company ON finance.title;
DROP FUNCTION finance.assert_cost_center_company();

DROP INDEX finance.title_tenant_cost_center_idx;
ALTER TABLE finance.title
    DROP CONSTRAINT title_tenant_cost_center_fk,
    DROP COLUMN cost_center_id;

DROP POLICY cost_center_tenant_company_isolation ON finance.cost_center;

CREATE POLICY cost_center_tenant_isolation ON finance.cost_center
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

DROP INDEX finance.cost_center_tenant_company_idx;
ALTER TABLE finance.cost_center
    DROP CONSTRAINT cost_center_tenant_company_fk,
    DROP CONSTRAINT cost_center_tenant_company_code_uq;

-- Restaurar UNIQUE (tenant_id, code) so funciona se nenhum codigo estiver
-- repetido entre empresas do mesmo tenant; nesse caso o Down falha explicito em
-- vez de apagar dado para caber na constraint antiga.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM finance.cost_center
        GROUP BY tenant_id, code
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'Down impossivel: codigos de centro de custo repetidos entre empresas do mesmo tenant; reconcilie os dados antes';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE finance.cost_center
    ADD CONSTRAINT cost_center_tenant_code_uq UNIQUE (tenant_id, code);

ALTER TABLE finance.cost_center DROP COLUMN company_id;
