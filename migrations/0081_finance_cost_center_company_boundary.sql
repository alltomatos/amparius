-- #273: a fronteira do trigger é a empresa do título. A consulta mantém a RLS.
-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.assert_cost_center_company() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.cost_center_id IS NULL THEN
        RETURN NEW;
    END IF;
    IF NOT EXISTS (
        SELECT 1
        FROM finance.cost_center cc
        WHERE cc.tenant_id = NEW.tenant_id
          AND cc.id = NEW.cost_center_id
          AND cc.company_id = NEW.company_id
    ) THEN
        RAISE EXCEPTION 'centro de custo de outra empresa ou tenant';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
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
