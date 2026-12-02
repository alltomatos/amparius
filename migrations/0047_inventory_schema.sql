-- Amparius: estoque operacional v1 (ADR 0055 / INV-01B #142).
-- Deposito por CNPJ, lote/validade, saldo na unidade base, custo medio
-- ponderado movel e movimento com idempotencia.
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram novas
-- migrations. Nenhuma regra fiscal e estimada aqui (AGENTS.md #1).

-- +goose Up
CREATE SCHEMA inventory;

-- A FK composta do movimento exige unicidade (tenant, company, id) no centro
-- de custo; a constraint entra nesta migration para nao editar a 0046
-- (forward-only). Sem ela, a FK simples por (tenant_id, id) aceitaria centro
-- de outra empresa do mesmo tenant (correcao de revisao da ADR 0055).
ALTER TABLE finance.cost_center
    ADD CONSTRAINT cost_center_tenant_company_id_uq
        UNIQUE (tenant_id, company_id, id);

CREATE TABLE inventory.warehouse (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    code text NOT NULL CHECK (length(btrim(code)) > 0),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- A ADR 0055 pede varios depositos por CNPJ e nenhum deposito global do
    -- tenant: a unicidade e por empresa.
    CONSTRAINT warehouse_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT warehouse_tenant_company_id_uq UNIQUE (tenant_id, company_id, id),
    CONSTRAINT warehouse_tenant_company_code_uq UNIQUE (tenant_id, company_id, code),
    CONSTRAINT warehouse_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);

CREATE TABLE inventory.item_setting (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_tracked boolean NOT NULL DEFAULT false,
    expiry_required boolean NOT NULL DEFAULT false,
    -- Fator de embalagem aplicado na entrada: uma caixa de 50 luvas gera 50
    -- unidades base. O banco guarda inteiro; nao ha coluna decimal de
    -- quantidade (decimal existe so na borda de digitacao de peso/volume).
    pack_factor integer NOT NULL DEFAULT 1 CHECK (pack_factor > 0),
    unit_base text NOT NULL CHECK (length(btrim(unit_base)) > 0),
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT item_setting_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT item_setting_tenant_item_uq UNIQUE (tenant_id, company_id, catalog_item_id),
    CONSTRAINT item_setting_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT item_setting_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    CONSTRAINT item_setting_expiry_ck CHECK (expiry_required = false OR lot_tracked = true)
);

CREATE INDEX item_setting_tenant_item_idx
    ON inventory.item_setting (tenant_id, catalog_item_id, company_id);

CREATE TABLE inventory.stock_lot (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_code text NOT NULL CHECK (length(btrim(lot_code)) > 0),
    expires_on date,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_lot_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT stock_lot_tenant_company_id_uq UNIQUE (tenant_id, company_id, id),
    -- Alvo da FK composta de saldo e movimento: um lote so pode ser usado
    -- pelo item/empresa a que pertence, mesmo com RLS (FK nao aplica policy).
    CONSTRAINT stock_lot_tenant_item_id_uq UNIQUE (tenant_id, company_id, catalog_item_id, id),
    CONSTRAINT stock_lot_tenant_item_code_uq UNIQUE (tenant_id, company_id, catalog_item_id, lot_code),
    CONSTRAINT stock_lot_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT stock_lot_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id)
);

-- Ordem FEFO: validade ascendente, depois created_at e id; lote sem validade
-- entra depois dos demais (NULLS LAST na consulta da aplicacao).
CREATE INDEX stock_lot_fefo_idx
    ON inventory.stock_lot (tenant_id, company_id, catalog_item_id, expires_on, created_at, id);

-- CHECK com subconsulta e ilegal no PostgreSQL ("cannot use subquery in check
-- constraint"). A regra de validade so existe como trigger, validando o
-- item_setting do mesmo tenant+empresa+item (correcao de revisao da ADR 0055).
-- Parecer do Analista: expiry_required=true exige expires_on preenchido, e
-- mudar catalog_item_id tambem precisa revalidar contra o novo item.
-- +goose StatementBegin
CREATE FUNCTION inventory.assert_lot_expiry() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE v_expiry_required boolean;
BEGIN
    SELECT s.expiry_required INTO v_expiry_required
    FROM inventory.item_setting s
    WHERE s.tenant_id = NEW.tenant_id
      AND s.company_id = NEW.company_id
      AND s.catalog_item_id = NEW.catalog_item_id;

    IF v_expiry_required IS TRUE THEN
        IF NEW.expires_on IS NULL THEN
            RAISE EXCEPTION 'item com expiry_required exige validade no lote';
        END IF;
    ELSIF NEW.expires_on IS NOT NULL THEN
        RAISE EXCEPTION 'lote com validade exige item_setting.expiry_required';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER stock_lot_expiry_guard
    BEFORE INSERT OR UPDATE OF expires_on, catalog_item_id ON inventory.stock_lot
    FOR EACH ROW EXECUTE FUNCTION inventory.assert_lot_expiry();

CREATE TABLE inventory.stock_balance (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    warehouse_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    -- Item sem lot_tracked usa uma linha de saldo com lot_id NULL. Por isso a
    -- PK e id e a unicidade do escopo usa NULLS NOT DISTINCT: uma PK com
    -- lot_id tornaria a coluna NOT NULL e contradiria "saldo sem lote"
    -- (correcao de revisao da ADR 0055).
    lot_id uuid,
    -- Negativo e permitido: a operacao offline nao para; a reconciliacao
    -- marca a pendencia. O bloqueio de saldo insuficiente e da camada online.
    quantity integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_balance_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT stock_balance_scope_uq UNIQUE NULLS NOT DISTINCT
        (tenant_id, warehouse_id, catalog_item_id, lot_id),
    CONSTRAINT stock_balance_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT stock_balance_tenant_warehouse_fk FOREIGN KEY (tenant_id, company_id, warehouse_id)
        REFERENCES inventory.warehouse (tenant_id, company_id, id),
    CONSTRAINT stock_balance_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    -- Com lot_id NULL a FK nao e verificada (MATCH SIMPLE), exatamente o que
    -- "saldo sem lote" precisa; com lote preenchido ele tem de ser do mesmo
    -- tenant+empresa+item.
    CONSTRAINT stock_balance_tenant_lot_fk FOREIGN KEY (tenant_id, company_id, catalog_item_id, lot_id)
        REFERENCES inventory.stock_lot (tenant_id, company_id, catalog_item_id, id)
);

CREATE INDEX stock_balance_tenant_item_idx
    ON inventory.stock_balance (tenant_id, company_id, catalog_item_id, warehouse_id);

CREATE TABLE inventory.item_cost (
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    -- Custo por empresa+item, nao por deposito nem por lote: um numero
    -- auditavel por item. Recalculado so na entrada; saida le e nao reescreve.
    average_cost numeric(18,2) NOT NULL CHECK (average_cost >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, company_id, catalog_item_id),
    CONSTRAINT item_cost_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT item_cost_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id)
);

CREATE TABLE inventory.stock_movement (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    -- company_id vem do contexto autenticado, nunca do payload.
    company_id uuid NOT NULL,
    warehouse_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_id uuid,
    kind text NOT NULL,            -- in | out | adjustment
    direction text NOT NULL,       -- in | out
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_cost numeric(18,2) CHECK (unit_cost IS NULL OR unit_cost >= 0),
    cost_center_id uuid,
    supplier_party_id uuid,        -- somente em kind = in
    document_number text,          -- somente em kind = in
    occurred_on date NOT NULL,
    reason text,                   -- obrigatorio em adjustment
    -- Idempotency-Key persistida (AGENTS.md #3): replay identico devolve o
    -- movimento original; chave repetida nao duplica.
    idempotency_key text NOT NULL CHECK (length(btrim(idempotency_key)) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_movement_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT stock_movement_tenant_idem_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT stock_movement_kind_ck CHECK (kind IN ('in', 'out', 'adjustment')),
    CONSTRAINT stock_movement_direction_ck CHECK (direction IN ('in', 'out')),
    -- Entrada anda para dentro, saida para fora; ajuste de ganho/perda pode
    -- ir para qualquer lado.
    CONSTRAINT stock_movement_kind_direction_ck CHECK (kind = 'adjustment' OR kind = direction),
    CONSTRAINT stock_movement_adjustment_reason_ck CHECK (
        kind <> 'adjustment' OR (reason IS NOT NULL AND length(btrim(reason)) > 0)
    ),
    -- Saida manual do relay nao carrega fornecedor nem documento (contrato
    -- offline), por isso esses campos so existem em kind = in.
    CONSTRAINT stock_movement_in_only_fields_ck CHECK (
        kind = 'in' OR (supplier_party_id IS NULL AND document_number IS NULL)
    ),
    CONSTRAINT stock_movement_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT stock_movement_tenant_warehouse_fk FOREIGN KEY (tenant_id, company_id, warehouse_id)
        REFERENCES inventory.warehouse (tenant_id, company_id, id),
    CONSTRAINT stock_movement_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    CONSTRAINT stock_movement_tenant_lot_fk FOREIGN KEY (tenant_id, company_id, catalog_item_id, lot_id)
        REFERENCES inventory.stock_lot (tenant_id, company_id, catalog_item_id, id),
    CONSTRAINT stock_movement_tenant_supplier_fk FOREIGN KEY (tenant_id, supplier_party_id)
        REFERENCES party.party (tenant_id, id),
    -- FK composta: alem de existir, o centro tem de ser da mesma empresa do
    -- movimento. Uma FK simples por (tenant_id, id) nao aplica RLS e aceitaria
    -- centro de outra empresa (correcao de revisao da ADR 0055).
    CONSTRAINT stock_movement_tenant_cost_center_fk FOREIGN KEY (tenant_id, company_id, cost_center_id)
        REFERENCES finance.cost_center (tenant_id, company_id, id)
);

CREATE INDEX stock_movement_tenant_company_date_idx
    ON inventory.stock_movement (tenant_id, company_id, occurred_on, id);
CREATE INDEX stock_movement_tenant_item_idx
    ON inventory.stock_movement (tenant_id, company_id, catalog_item_id, occurred_on, id);
CREATE INDEX stock_movement_tenant_warehouse_idx
    ON inventory.stock_movement (tenant_id, company_id, warehouse_id, occurred_on, id);
CREATE INDEX stock_movement_tenant_cost_center_idx
    ON inventory.stock_movement (tenant_id, company_id, cost_center_id)
    WHERE cost_center_id IS NOT NULL;
CREATE INDEX stock_movement_tenant_supplier_idx
    ON inventory.stock_movement (tenant_id, supplier_party_id)
    WHERE supplier_party_id IS NOT NULL;

-- O lote obrigatorio e por item (decisao 2 da ADR 0055): item com
-- lot_tracked exige lote em toda entrada e saida; item sem lot_tracked usa
-- saldo sem lote e nao aceita lote. A verificacao roda na mesma transacao e
-- enxerga item_setting pela policy da empresa do contexto.
-- +goose StatementBegin
CREATE FUNCTION inventory.assert_movement_lot() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE v_lot_tracked boolean;
BEGIN
    SELECT s.lot_tracked INTO v_lot_tracked
    FROM inventory.item_setting s
    WHERE s.tenant_id = NEW.tenant_id
      AND s.company_id = NEW.company_id
      AND s.catalog_item_id = NEW.catalog_item_id;

    IF v_lot_tracked IS TRUE THEN
        IF NEW.lot_id IS NULL THEN
            RAISE EXCEPTION 'item com lot_tracked exige lote no movimento';
        END IF;
    ELSIF NEW.lot_id IS NOT NULL THEN
        IF v_lot_tracked IS NULL THEN
            RAISE EXCEPTION 'movimento com lote exige item_setting do item na empresa';
        END IF;
        RAISE EXCEPTION 'item sem lot_tracked nao aceita lote no movimento';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER stock_movement_lot_guard
    BEFORE INSERT ON inventory.stock_movement
    FOR EACH ROW EXECUTE FUNCTION inventory.assert_movement_lot();

-- RLS: uma unica politica tenant+empresa por tabela. Politicas permissivas se
-- combinam com OR no PostgreSQL; manter uma politica somente de tenant ao lado
-- deixaria a leitura cross-company passar (correcao ja aplicada na 0046 e na
-- ADR 0054). Sem app.company_id na transacao nenhuma linha e visivel e toda
-- escrita falha fechado.
ALTER TABLE inventory.warehouse ENABLE ROW LEVEL SECURITY;
CREATE POLICY warehouse_tenant_company_isolation ON inventory.warehouse
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

ALTER TABLE inventory.item_setting ENABLE ROW LEVEL SECURITY;
CREATE POLICY item_setting_tenant_company_isolation ON inventory.item_setting
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

ALTER TABLE inventory.stock_lot ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_lot_tenant_company_isolation ON inventory.stock_lot
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

ALTER TABLE inventory.stock_balance ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_balance_tenant_company_isolation ON inventory.stock_balance
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

ALTER TABLE inventory.item_cost ENABLE ROW LEVEL SECURITY;
CREATE POLICY item_cost_tenant_company_isolation ON inventory.item_cost
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

ALTER TABLE inventory.stock_movement ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_movement_tenant_company_isolation ON inventory.stock_movement
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

-- Grants minimos ao papel da aplicacao. Nenhum DELETE: saida e novo
-- movimento, nunca apagao de historico. Movimento e append-only (sem UPDATE).
GRANT USAGE ON SCHEMA inventory TO amparius_app;
GRANT SELECT, INSERT, UPDATE ON inventory.warehouse,
    inventory.item_setting,
    inventory.stock_lot,
    inventory.stock_balance,
    inventory.item_cost TO amparius_app;
GRANT SELECT, INSERT ON inventory.stock_movement TO amparius_app;

-- +goose Down
DROP TABLE inventory.stock_movement;
DROP TABLE inventory.stock_balance;
DROP TABLE inventory.item_cost;
DROP TABLE inventory.stock_lot;
DROP TABLE inventory.item_setting;
DROP TABLE inventory.warehouse;
DROP FUNCTION inventory.assert_movement_lot();
DROP FUNCTION inventory.assert_lot_expiry();
DROP SCHEMA inventory;

-- A unicidade (tenant, company, id) do centro de custo existe somente para a
-- FK composta do movimento; no Down ela sai junto com o schema.
ALTER TABLE finance.cost_center
    DROP CONSTRAINT cost_center_tenant_company_id_uq;
