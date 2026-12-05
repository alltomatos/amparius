-- Amparius: ADR 0058 (PR #157) secao 6 - caixa em pontos, lote de conferencia
-- da tesouraria e tolerancia (issue #162, CAIXA-02). Inclui a parte de
-- tolerancia (finance.cash_tolerance, CAIXA-01 no ADR) necessaria para o
-- fechamento de sessao e do lote nesta mesma fatia; a correcao de contagem
-- versionada (finance.cash_session_count) tambem entra aqui porque o item do
-- lote soma todas as formas de pagamento (ADR 0058 §6.2).
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram
-- novas migrations.

-- +goose Up

INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_cash_tolerance_scope', 'session', 'Fechamento de sessao'),
    ('finance_cash_tolerance_scope', 'batch', 'Fechamento de lote'),
    ('finance_cash_point_status', 'active', 'Ativo'),
    ('finance_cash_point_status', 'inactive', 'Inativo'),
    ('finance_cash_batch_status', 'draft', 'Rascunho'),
    ('finance_cash_batch_status', 'pending_approval', 'Aguardando aprovacao'),
    ('finance_cash_batch_status', 'closed', 'Fechado'),
    ('finance_cash_batch_status', 'imported', 'Importado'),
    ('finance_cash_batch_status', 'cancelled', 'Cancelado')
ON CONFLICT (domain_code, code) DO NOTHING;

-- 1. finance.cash_tolerance: limite de diferenca por tenant e escopo
-- (session/batch), datado e sem sobreposicao (ADR 0058 §1.2/§6.1, L11).
-- Ausencia de linha vigente = 0 (falha fechada), resolvido no codigo Go.
CREATE TABLE finance.cash_tolerance (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    scope text NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount >= 0),
    valid_from date NOT NULL,
    valid_to date,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_tolerance_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_tolerance_validity_ck CHECK (valid_to IS NULL OR valid_to >= valid_from),
    CONSTRAINT cash_tolerance_no_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        scope WITH =,
        daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&
    )
);

CREATE INDEX cash_tolerance_tenant_scope_idx
    ON finance.cash_tolerance (tenant_id, scope, valid_from);

ALTER TABLE finance.cash_tolerance ENABLE ROW LEVEL SECURITY;
CREATE POLICY cash_tolerance_tenant_isolation ON finance.cash_tolerance
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT, UPDATE ON finance.cash_tolerance TO amparius_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_tolerance_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_cash_tolerance_scope', NEW.scope, 'scope');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_tolerance_validate_domain BEFORE INSERT OR UPDATE OF scope ON finance.cash_tolerance
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_tolerance_domain();

-- 2. finance.cash_point: ponto de caixa por CNPJ (ADR 0058 §6.2). company_id
-- nullable SOMENTE para o ponto 'legacy' do tenant (sessoes historicas sem
-- empresa determinavel); ponto operacional sempre tem CNPJ.
CREATE TABLE finance.cash_point (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid,
    code text NOT NULL CHECK (code ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    status text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_point_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_point_tenant_company_code_uq UNIQUE (tenant_id, company_id, code),
    CONSTRAINT cash_point_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT cash_point_company_or_legacy_ck CHECK (company_id IS NOT NULL OR code = 'legacy')
);

-- Postgres trata NULLs como distintos no UNIQUE composto; um indice parcial
-- garante um unico ponto 'legacy' por tenant.
CREATE UNIQUE INDEX cash_point_tenant_legacy_uq
    ON finance.cash_point (tenant_id, code) WHERE company_id IS NULL;

CREATE INDEX cash_point_tenant_company_idx
    ON finance.cash_point (tenant_id, company_id, status, id);

ALTER TABLE finance.cash_point ENABLE ROW LEVEL SECURITY;
-- Ponto operacional exige tenant + empresa do contexto; o ponto 'legacy' do
-- tenant (company_id NULL) precisa continuar legivel para as sessoes antigas,
-- por isso a excecao explicita.
CREATE POLICY cash_point_tenant_company_isolation ON finance.cash_point
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND (
            company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
            OR company_id IS NULL
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND (
            company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
            OR company_id IS NULL
        )
    );

GRANT SELECT, INSERT ON finance.cash_point TO amparius_app;
GRANT UPDATE (name, status, version, updated_at) ON finance.cash_point TO amparius_app;

CREATE TRIGGER cash_point_history_preserve BEFORE DELETE ON finance.cash_point
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_point_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_cash_point_status', NEW.status, 'status');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_point_validate_domain BEFORE INSERT OR UPDATE OF status ON finance.cash_point
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_point_domain();

-- 3. finance.cash_session.point_id: ponto obrigatorio (ADR 0058 §6.2).
-- Backfill: ponto 'legacy' por CNPJ quando o usuario tem exatamente uma
-- empresa ativa no tenant; demais sessoes ficam no ponto 'legacy' do tenant.
ALTER TABLE finance.cash_session
    ADD COLUMN point_id uuid,
    ADD COLUMN requires_approval boolean NOT NULL DEFAULT false,
    ADD COLUMN approval_id uuid;

INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
SELECT t.id, NULL, 'legacy', 'Caixa legado', 'active'
FROM identity.tenant t
ON CONFLICT DO NOTHING;

WITH single_company AS (
    SELECT s.tenant_id, s.user_id, (array_agg(DISTINCT uc.company_id))[1] AS company_id
    FROM finance.cash_session s
    JOIN identity.user_company uc
      ON uc.tenant_id = s.tenant_id AND uc.user_id = s.user_id
    JOIN identity.company c
      ON c.tenant_id = uc.tenant_id AND c.id = uc.company_id
     AND c.status = 'active' AND c.deleted_at IS NULL
    GROUP BY s.tenant_id, s.user_id
    HAVING count(DISTINCT uc.company_id) = 1
)
INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
SELECT DISTINCT tenant_id, company_id, 'legacy', 'Caixa legado', 'active'
FROM single_company
ON CONFLICT DO NOTHING;

WITH single_company AS (
    SELECT s.tenant_id, s.user_id, (array_agg(DISTINCT uc.company_id))[1] AS company_id
    FROM finance.cash_session s
    JOIN identity.user_company uc
      ON uc.tenant_id = s.tenant_id AND uc.user_id = s.user_id
    JOIN identity.company c
      ON c.tenant_id = uc.tenant_id AND c.id = uc.company_id
     AND c.status = 'active' AND c.deleted_at IS NULL
    GROUP BY s.tenant_id, s.user_id
    HAVING count(DISTINCT uc.company_id) = 1
)
UPDATE finance.cash_session s
SET point_id = p.id
FROM single_company sc
JOIN finance.cash_point p
  ON p.tenant_id = sc.tenant_id AND p.company_id = sc.company_id AND p.code = 'legacy'
WHERE s.tenant_id = sc.tenant_id AND s.user_id = sc.user_id AND s.point_id IS NULL;

UPDATE finance.cash_session s
SET point_id = p.id
FROM finance.cash_point p
WHERE s.point_id IS NULL
  AND p.tenant_id = s.tenant_id AND p.company_id IS NULL AND p.code = 'legacy';

ALTER TABLE finance.cash_session
    ALTER COLUMN point_id SET NOT NULL,
    ADD CONSTRAINT cash_session_tenant_point_fk FOREIGN KEY (tenant_id, point_id)
        REFERENCES finance.cash_point (tenant_id, id),
    ADD CONSTRAINT cash_session_tenant_approval_fk FOREIGN KEY (tenant_id, approval_id)
        REFERENCES finance.approval (tenant_id, id),
    ADD CONSTRAINT cash_session_requires_approval_ck
        CHECK (NOT requires_approval OR approval_id IS NOT NULL);

CREATE UNIQUE INDEX cash_session_tenant_approval_uq
    ON finance.cash_session (tenant_id, approval_id) WHERE approval_id IS NOT NULL;
CREATE INDEX cash_session_tenant_point_idx
    ON finance.cash_session (tenant_id, point_id, status, opened_at);

GRANT UPDATE (requires_approval, approval_id) ON finance.cash_session TO amparius_app;

-- 4. finance.cash_session_count: contagem versionada por forma de pagamento
-- (ADR 0058 §1.2/§6.1). Corrigir insere nova linha e marca a anterior; a
-- contagem nunca muda nem e apagada, e so uma linha ativa por metodo.
CREATE TABLE finance.cash_session_count (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    session_id uuid NOT NULL,
    method text NOT NULL,
    counted_amount numeric(18,2) NOT NULL CHECK (counted_amount >= 0),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    superseded_at timestamptz,
    superseded_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_session_count_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_session_count_tenant_session_fk FOREIGN KEY (tenant_id, session_id)
        REFERENCES finance.cash_session (tenant_id, id),
    CONSTRAINT cash_session_count_supersede_ck
        CHECK ((superseded_at IS NULL) = (superseded_by IS NULL))
);

CREATE UNIQUE INDEX cash_session_count_active_uq
    ON finance.cash_session_count (tenant_id, session_id, method) WHERE superseded_at IS NULL;

ALTER TABLE finance.cash_session_count ENABLE ROW LEVEL SECURITY;
CREATE POLICY cash_session_count_tenant_isolation ON finance.cash_session_count
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.cash_session_count TO amparius_app;
GRANT UPDATE (superseded_at, superseded_by) ON finance.cash_session_count TO amparius_app;

CREATE TRIGGER cash_session_count_history_preserve BEFORE DELETE ON finance.cash_session_count
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_session_count_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_payment_method', NEW.method, 'method');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_session_count_validate_domain BEFORE INSERT OR UPDATE OF method ON finance.cash_session_count
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_session_count_domain();

-- Contagens legadas: o fechamento antigo so registrava dinheiro; a linha
-- 'cash' preserva o numero historico sem inventar outros metodos.
INSERT INTO finance.cash_session_count (tenant_id, session_id, method, counted_amount)
SELECT tenant_id, id, 'cash', counted_amount
FROM finance.cash_session
WHERE status = 'closed' AND counted_amount IS NOT NULL
ON CONFLICT DO NOTHING;

-- 5. finance.cash_batch: documento de conferencia/custodia da tesouraria
-- (ADR 0058 §1.2/§6.2). Nao e receita: nao cria titulo, pagamento nem
-- documento fiscal.
CREATE TABLE finance.cash_batch (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    company_id uuid NOT NULL,
    destination_session_id uuid,
    status text NOT NULL DEFAULT 'draft',
    counted_amount numeric(18,2),
    expected_amount numeric(18,2),
    difference_amount numeric(18,2),
    close_note text,
    closed_by uuid,
    closed_at timestamptz,
    imported_at timestamptz,
    requires_approval boolean NOT NULL DEFAULT false,
    approval_id uuid,
    idempotency_key text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_batch_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_batch_tenant_idempotency_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT cash_batch_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT cash_batch_tenant_destination_fk FOREIGN KEY (tenant_id, destination_session_id)
        REFERENCES finance.cash_session (tenant_id, id),
    CONSTRAINT cash_batch_tenant_approval_fk FOREIGN KEY (tenant_id, approval_id)
        REFERENCES finance.approval (tenant_id, id),
    CONSTRAINT cash_batch_requires_approval_ck
        CHECK (NOT requires_approval OR approval_id IS NOT NULL),
    CONSTRAINT cash_batch_pending_ck
        CHECK (status <> 'pending_approval' OR requires_approval),
    CONSTRAINT cash_batch_closed_totals_ck
        CHECK (status NOT IN ('closed', 'imported') OR (
            expected_amount IS NOT NULL AND counted_amount IS NOT NULL AND difference_amount IS NOT NULL
            AND difference_amount = counted_amount - expected_amount
        )),
    CONSTRAINT cash_batch_imported_ck
        CHECK (status <> 'imported' OR (imported_at IS NOT NULL AND destination_session_id IS NOT NULL))
);

CREATE INDEX cash_batch_tenant_status_idx
    ON finance.cash_batch (tenant_id, company_id, status, created_at, id);

ALTER TABLE finance.cash_batch ENABLE ROW LEVEL SECURITY;
CREATE POLICY cash_batch_tenant_company_isolation ON finance.cash_batch
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

GRANT SELECT, INSERT ON finance.cash_batch TO amparius_app;
GRANT UPDATE (destination_session_id, status, counted_amount, expected_amount,
              difference_amount, close_note, closed_by, closed_at, imported_at,
              requires_approval, approval_id, version, updated_at)
    ON finance.cash_batch TO amparius_app;

CREATE TRIGGER cash_batch_history_preserve BEFORE DELETE ON finance.cash_batch
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_batch_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_cash_batch_status', NEW.status, 'status');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_batch_validate_domain BEFORE INSERT OR UPDATE OF status ON finance.cash_batch
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_batch_domain();

-- 6. finance.cash_batch_item: sessao conferida no lote. Empresa e status da
-- sessao validados por gatilho (FK nao chega na empresa do ponto), e a mesma
-- sessao so pode estar em um lote ativo (indice unico parcial).
CREATE TABLE finance.cash_batch_item (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    batch_id uuid NOT NULL,
    session_id uuid NOT NULL,
    expected_amount numeric(18,2) NOT NULL CHECK (expected_amount >= 0),
    counted_amount numeric(18,2) NOT NULL CHECK (counted_amount >= 0),
    difference_amount numeric(18,2) NOT NULL,
    justification text,
    released_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_batch_item_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_batch_item_tenant_batch_fk FOREIGN KEY (tenant_id, batch_id)
        REFERENCES finance.cash_batch (tenant_id, id),
    CONSTRAINT cash_batch_item_tenant_session_fk FOREIGN KEY (tenant_id, session_id)
        REFERENCES finance.cash_session (tenant_id, id),
    CONSTRAINT cash_batch_item_difference_ck CHECK (difference_amount = counted_amount - expected_amount)
);

CREATE UNIQUE INDEX cash_batch_item_active_session_uq
    ON finance.cash_batch_item (tenant_id, session_id) WHERE released_at IS NULL;
CREATE INDEX cash_batch_item_tenant_batch_idx
    ON finance.cash_batch_item (tenant_id, batch_id, released_at, id);

ALTER TABLE finance.cash_batch_item ENABLE ROW LEVEL SECURITY;
-- Sem company_id proprio: o isolamento por empresa vem do lote-pai, checado
-- no mesmo predicado (RLS do lote nao e herdada automaticamente).
CREATE POLICY cash_batch_item_tenant_company_isolation ON finance.cash_batch_item
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_item.tenant_id AND b.id = cash_batch_item.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_item.tenant_id AND b.id = cash_batch_item.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    );

GRANT SELECT, INSERT ON finance.cash_batch_item TO amparius_app;
GRANT UPDATE (justification, released_at, updated_at) ON finance.cash_batch_item TO amparius_app;

CREATE TRIGGER cash_batch_item_history_preserve BEFORE DELETE ON finance.cash_batch_item
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_batch_item() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    session_status text;
    session_company uuid;
    batch_status text;
    batch_company uuid;
BEGIN
    SELECT s.status, p.company_id INTO session_status, session_company
    FROM finance.cash_session s
    JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
    WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.session_id;

    IF session_status IS NULL THEN
        RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: sessao de caixa inexistente no tenant';
    END IF;
    IF session_status <> 'closed' THEN
        RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: lote so aceita sessao fechada';
    END IF;

    SELECT b.status, b.company_id INTO batch_status, batch_company
    FROM finance.cash_batch b
    WHERE b.tenant_id = NEW.tenant_id AND b.id = NEW.batch_id;

    IF batch_status IS NULL THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: lote inexistente no tenant';
    END IF;
    IF batch_status <> 'draft' THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: lote nao aceita item fora de rascunho';
    END IF;
    IF session_company IS NULL OR session_company IS DISTINCT FROM batch_company THEN
        RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: empresa da sessao diverge da empresa do lote';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_batch_item_validate BEFORE INSERT ON finance.cash_batch_item
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_batch_item();

-- 7. finance.cash_batch_method: totais por forma de pagamento (contagem cega
-- da tesouraria). counted/difference nulos ate a contagem ser lancada.
CREATE TABLE finance.cash_batch_method (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    batch_id uuid NOT NULL,
    method text NOT NULL,
    expected_amount numeric(18,2) NOT NULL CHECK (expected_amount >= 0),
    counted_amount numeric(18,2),
    difference_amount numeric(18,2),
    justification text,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cash_batch_method_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT cash_batch_method_tenant_batch_method_uq UNIQUE (tenant_id, batch_id, method),
    CONSTRAINT cash_batch_method_tenant_batch_fk FOREIGN KEY (tenant_id, batch_id)
        REFERENCES finance.cash_batch (tenant_id, id),
    CONSTRAINT cash_batch_method_difference_ck
        CHECK ((counted_amount IS NULL) = (difference_amount IS NULL))
);

CREATE INDEX cash_batch_method_tenant_batch_idx
    ON finance.cash_batch_method (tenant_id, batch_id, id);

ALTER TABLE finance.cash_batch_method ENABLE ROW LEVEL SECURITY;
CREATE POLICY cash_batch_method_tenant_company_isolation ON finance.cash_batch_method
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_method.tenant_id AND b.id = cash_batch_method.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_method.tenant_id AND b.id = cash_batch_method.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    );

GRANT SELECT, INSERT ON finance.cash_batch_method TO amparius_app;
GRANT UPDATE (expected_amount, counted_amount, difference_amount, justification,
              version, updated_at) ON finance.cash_batch_method TO amparius_app;

CREATE TRIGGER cash_batch_method_history_preserve BEFORE DELETE ON finance.cash_batch_method
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_batch_method_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_payment_method', NEW.method, 'method');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_batch_method_validate_domain BEFORE INSERT OR UPDATE OF method ON finance.cash_batch_method
    FOR EACH ROW EXECUTE FUNCTION finance.validate_cash_batch_method_domain();

-- 8. Importacao e imutabilidade do lote, validadas no banco (ADR 0058 §6.2):
-- destino aberto, mesmo tenant/empresa, fora das sessoes conferidas; lote
-- importado nao aceita novo item, nova contagem nem cancelamento.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_batch_import() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    destination_status text;
    destination_company uuid;
BEGIN
    SELECT s.status, p.company_id INTO destination_status, destination_company
    FROM finance.cash_session s
    JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
    WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.destination_session_id;

    IF destination_status IS NULL THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: sessao de destino inexistente no tenant';
    END IF;
    IF destination_status <> 'open' THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: sessao de destino precisa estar aberta';
    END IF;
    IF destination_company IS NULL OR destination_company IS DISTINCT FROM NEW.company_id THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: empresa da sessao de destino diverge da empresa do lote';
    END IF;
    IF EXISTS (
        SELECT 1 FROM finance.cash_batch_item i
        WHERE i.tenant_id = NEW.tenant_id AND i.batch_id = NEW.id
          AND i.session_id = NEW.destination_session_id AND i.released_at IS NULL
    ) THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: sessao de destino nao pode ser uma das conferidas';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_batch_validate_import BEFORE UPDATE OF status ON finance.cash_batch
    FOR EACH ROW WHEN (NEW.status = 'imported' AND OLD.status <> 'imported')
    EXECUTE FUNCTION finance.validate_cash_batch_import();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.reject_imported_cash_batch_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'imported' THEN
        RAISE EXCEPTION 'CASH_BATCH_INVALID_STATE: lote importado e imutavel';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_batch_imported_immutable BEFORE UPDATE ON finance.cash_batch
    FOR EACH ROW EXECUTE FUNCTION finance.reject_imported_cash_batch_change();

-- +goose Down

DROP TRIGGER cash_batch_imported_immutable ON finance.cash_batch;
DROP FUNCTION finance.reject_imported_cash_batch_change();
DROP TRIGGER cash_batch_validate_import ON finance.cash_batch;
DROP FUNCTION finance.validate_cash_batch_import();

REVOKE UPDATE (expected_amount, counted_amount, difference_amount, justification,
               version, updated_at) ON finance.cash_batch_method FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_batch_method FROM amparius_app;
DROP TRIGGER cash_batch_method_validate_domain ON finance.cash_batch_method;
DROP FUNCTION finance.validate_cash_batch_method_domain();
DROP TRIGGER cash_batch_method_history_preserve ON finance.cash_batch_method;
DROP POLICY cash_batch_method_tenant_company_isolation ON finance.cash_batch_method;
DROP TABLE finance.cash_batch_method;

REVOKE UPDATE (justification, released_at, updated_at) ON finance.cash_batch_item FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_batch_item FROM amparius_app;
DROP TRIGGER cash_batch_item_validate ON finance.cash_batch_item;
DROP FUNCTION finance.validate_cash_batch_item();
DROP TRIGGER cash_batch_item_history_preserve ON finance.cash_batch_item;
DROP POLICY cash_batch_item_tenant_company_isolation ON finance.cash_batch_item;
DROP TABLE finance.cash_batch_item;

REVOKE UPDATE (destination_session_id, status, counted_amount, expected_amount,
               difference_amount, close_note, closed_by, closed_at, imported_at,
               requires_approval, approval_id, version, updated_at)
    ON finance.cash_batch FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_batch FROM amparius_app;
DROP TRIGGER cash_batch_validate_domain ON finance.cash_batch;
DROP FUNCTION finance.validate_cash_batch_domain();
DROP TRIGGER cash_batch_history_preserve ON finance.cash_batch;
DROP POLICY cash_batch_tenant_company_isolation ON finance.cash_batch;
DROP TABLE finance.cash_batch;

DROP TRIGGER cash_session_count_validate_domain ON finance.cash_session_count;
DROP FUNCTION finance.validate_cash_session_count_domain();
DROP TRIGGER cash_session_count_history_preserve ON finance.cash_session_count;
DROP POLICY cash_session_count_tenant_isolation ON finance.cash_session_count;
REVOKE UPDATE (superseded_at, superseded_by) ON finance.cash_session_count FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_session_count FROM amparius_app;
DROP TABLE finance.cash_session_count;

REVOKE UPDATE (requires_approval, approval_id) ON finance.cash_session FROM amparius_app;
DROP INDEX finance.cash_session_tenant_point_idx;
DROP INDEX finance.cash_session_tenant_approval_uq;
ALTER TABLE finance.cash_session
    DROP CONSTRAINT cash_session_requires_approval_ck,
    DROP CONSTRAINT cash_session_tenant_approval_fk,
    DROP CONSTRAINT cash_session_tenant_point_fk,
    DROP COLUMN approval_id,
    DROP COLUMN requires_approval,
    DROP COLUMN point_id;

DROP TRIGGER cash_point_validate_domain ON finance.cash_point;
DROP FUNCTION finance.validate_cash_point_domain();
DROP TRIGGER cash_point_history_preserve ON finance.cash_point;
DROP POLICY cash_point_tenant_company_isolation ON finance.cash_point;
REVOKE UPDATE (name, status, version, updated_at) ON finance.cash_point FROM amparius_app;
REVOKE SELECT, INSERT ON finance.cash_point FROM amparius_app;
DROP TABLE finance.cash_point;

DROP TRIGGER cash_tolerance_validate_domain ON finance.cash_tolerance;
DROP FUNCTION finance.validate_cash_tolerance_domain();
DROP POLICY cash_tolerance_tenant_isolation ON finance.cash_tolerance;
REVOKE SELECT, INSERT, UPDATE ON finance.cash_tolerance FROM amparius_app;
DROP TABLE finance.cash_tolerance;

DELETE FROM identity.domain_value WHERE domain_code IN (
    'finance_cash_tolerance_scope', 'finance_cash_point_status', 'finance_cash_batch_status');
