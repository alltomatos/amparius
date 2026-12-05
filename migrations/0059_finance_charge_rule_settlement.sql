-- Amparius: ADR 0058 (PR #157) secoes 1 e 2 - charge_rule, settlement e
-- payment.principal_amount para a liquidacao deterministica da baixa
-- (issue #159, FIN-03B: multa -> juros -> principal, carencia, desconto so
-- em quitacao at? o vencimento, sem cobrar duas vezes o mesmo periodo).
--
-- Forward-only: migrations anteriores (0003, 0015, 0057, 0058) permanecem
-- intactas; esta soma colunas e tabelas novas.

-- +goose Up

-- 1. finance.payment ganha a parte do pagamento que abate principal
-- (ADR 1.1): o restante e multa/juros, registrado em finance.settlement.
-- Backfill = amount, porque todo pagamento historico (antes desta fatia)
-- so existia sem encargo algum.
ALTER TABLE finance.payment
    ADD COLUMN principal_amount numeric(18,2);

-- O backfill precisa de UPDATE em finance.payment, tabela append-only desde
-- a 0003 (trigger payment_append_only, BEFORE UPDATE OR DELETE). A suspensao
-- do trigger vale SOMENTE para esta transacao de migration e para esta unica
-- instrucao de backfill: nada aqui reabre a tabela para a aplicacao, e o
-- trigger volta habilitado logo abaixo. Se o UPDATE falhar, a transacao da
-- migration desfaz o DISABLE junto, entao a tabela nunca fica sem protecao.
--
-- DISABLE TRIGGER exige ownership da tabela. Como todas as migrations criam
-- as tabelas com o proprio papel que executa o goose (nao ha OWNER TO nem
-- SET ROLE no repositorio), o papel de migracao e o dono. O guard abaixo
-- troca o erro generico de permissao por um erro explicito caso o deploy
-- use outro papel.
-- +goose StatementBegin
DO $$
DECLARE
    payment_owner name;
BEGIN
    SELECT pg_get_userbyid(relowner) INTO payment_owner
      FROM pg_class WHERE oid = 'finance.payment'::regclass;
    IF NOT pg_has_role(current_user, payment_owner, 'USAGE') THEN
        RAISE EXCEPTION 'migration 0059 precisa rodar como dono de finance.payment (dono=%, atual=%) para o backfill de principal_amount',
            payment_owner, current_user
            USING ERRCODE = 'insufficient_privilege';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only;

UPDATE finance.payment SET principal_amount = amount WHERE principal_amount IS NULL;

ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only;

ALTER TABLE finance.payment
    ALTER COLUMN principal_amount SET NOT NULL,
    ADD CONSTRAINT payment_principal_amount_ck
        CHECK (principal_amount >= 0 AND principal_amount <= amount);

-- O gatilho de saldo da 0003 somava `amount`; a partir desta fatia soma
-- `principal_amount` (ADR invariante 3): multa/juros pagos nao abatem o
-- saldo de principal da parcela.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_payment_balance() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE installment_amount numeric(18,2); paid_principal numeric(18,2);
BEGIN
    SELECT amount INTO installment_amount FROM finance.installment WHERE id = NEW.installment_id FOR UPDATE;
    SELECT COALESCE(sum(principal_amount), 0) INTO paid_principal FROM finance.payment WHERE installment_id = NEW.installment_id AND id <> COALESCE(NEW.id, '00000000-0000-0000-0000-000000000000'::uuid);
    IF paid_principal + NEW.principal_amount > installment_amount THEN RAISE EXCEPTION 'pagamentos excedem o principal da parcela'; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- 2. finance.charge_rule: multa/juros/desconto datados por tenant,
-- opcionalmente por CNPJ e por direcao (ADR 1.2).
CREATE TABLE finance.charge_rule (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid,
    direction text NOT NULL,
    daily_interest_rate numeric(18,6) NOT NULL DEFAULT 0 CHECK (daily_interest_rate >= 0),
    grace_days integer NOT NULL DEFAULT 0 CHECK (grace_days >= 0),
    penalty_rate numeric(18,6) NOT NULL DEFAULT 0 CHECK (penalty_rate >= 0),
    discount_rate numeric(18,6) NOT NULL DEFAULT 0 CHECK (discount_rate >= 0 AND discount_rate <= 1),
    valid_from date NOT NULL,
    valid_to date,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT charge_rule_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT charge_rule_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT charge_rule_validity_ck CHECK (valid_to IS NULL OR valid_to >= valid_from),
    CONSTRAINT charge_rule_no_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
        direction WITH =,
        daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&
    )
);

INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_charge_rule_direction', 'receivable', 'A receber'),
    ('finance_charge_rule_direction', 'payable', 'A pagar')
ON CONFLICT (domain_code, code) DO NOTHING;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_charge_rule_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_charge_rule_direction', NEW.direction, 'direction');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER charge_rule_validate_domain BEFORE INSERT OR UPDATE OF direction ON finance.charge_rule
    FOR EACH ROW EXECUTE FUNCTION finance.validate_charge_rule_domain();

CREATE INDEX charge_rule_tenant_lookup_idx
    ON finance.charge_rule (tenant_id, direction, company_id, valid_from);

ALTER TABLE finance.charge_rule ENABLE ROW LEVEL SECURITY;
CREATE POLICY charge_rule_tenant_isolation ON finance.charge_rule
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT, UPDATE ON finance.charge_rule TO amparius_app;
-- Editavel so enquanto nao usada em baixa (ADR 1.2); a aplicacao decide isso
-- em codigo (nao ha baixa ainda usando a regra -> sem settlement.rule_id).

-- 3. finance.settlement: composicao append-only da baixa (ADR 1.2/2.4).
CREATE TABLE finance.settlement (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid,
    payment_id uuid NOT NULL,
    installment_id uuid NOT NULL,
    payment_amount numeric(18,2) NOT NULL CHECK (payment_amount > 0),
    principal_before numeric(18,2) NOT NULL CHECK (principal_before >= 0),
    principal_after numeric(18,2) NOT NULL CHECK (principal_after >= 0),
    penalty_total numeric(18,2) NOT NULL DEFAULT 0 CHECK (penalty_total >= 0),
    interest_total numeric(18,2) NOT NULL DEFAULT 0 CHECK (interest_total >= 0),
    discount_total numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_total >= 0),
    penalty_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (penalty_paid >= 0),
    interest_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (interest_paid >= 0),
    principal_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (principal_paid >= 0),
    principal_written_off numeric(18,2) NOT NULL DEFAULT 0 CHECK (principal_written_off >= 0),
    charges_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (charges_paid >= 0),
    total_due numeric(18,2) NOT NULL CHECK (total_due >= 0),
    rule_id uuid,
    rule_version integer,
    days_late integer NOT NULL DEFAULT 0 CHECK (days_late >= 0),
    grace_days integer NOT NULL DEFAULT 0 CHECK (grace_days >= 0),
    interest_from date,
    paid_at timestamptz NOT NULL,
    computed_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT settlement_tenant_payment_uq UNIQUE (tenant_id, payment_id),
    CONSTRAINT settlement_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT settlement_tenant_installment_fk FOREIGN KEY (tenant_id, installment_id) REFERENCES finance.installment (tenant_id, id),
    CONSTRAINT settlement_tenant_payment_fk FOREIGN KEY (tenant_id, payment_id) REFERENCES finance.payment (tenant_id, id),
    CONSTRAINT settlement_tenant_rule_fk FOREIGN KEY (tenant_id, rule_id) REFERENCES finance.charge_rule (tenant_id, id),
    CONSTRAINT settlement_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT settlement_charges_paid_ck CHECK (charges_paid = penalty_paid + interest_paid),
    CONSTRAINT settlement_payment_amount_ck CHECK (payment_amount = penalty_paid + interest_paid + principal_paid),
    CONSTRAINT settlement_principal_before_ck CHECK (principal_before = principal_paid + principal_written_off + principal_after)
);

CREATE INDEX settlement_tenant_installment_idx
    ON finance.settlement (tenant_id, installment_id, paid_at, id);

ALTER TABLE finance.settlement ENABLE ROW LEVEL SECURITY;
CREATE POLICY settlement_tenant_isolation ON finance.settlement
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.settlement TO amparius_app;
CREATE TRIGGER settlement_append_only BEFORE UPDATE OR DELETE ON finance.settlement
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- 4. Status da parcela/titulo passam a ser gravados na mesma transacao da
-- baixa (ADR 2.1): open -> partially_paid -> paid, derivado do saldo de
-- principal. finance.installment ja tem UPDATE de tabela inteira (0017,
-- para o lock FOR UPDATE do trigger de saldo); finance.title so tinha
-- UPDATE por coluna para reclassificacao (0054) e ganha aqui as colunas de
-- status.
GRANT UPDATE (status, version, updated_at) ON finance.title TO amparius_app;

-- +goose Down
REVOKE UPDATE (status, version, updated_at) ON finance.title FROM amparius_app;

DROP TRIGGER settlement_append_only ON finance.settlement;
REVOKE SELECT, INSERT ON finance.settlement FROM amparius_app;
DROP TABLE finance.settlement;

REVOKE SELECT, INSERT, UPDATE ON finance.charge_rule FROM amparius_app;
DROP TRIGGER charge_rule_validate_domain ON finance.charge_rule;
DROP FUNCTION finance.validate_charge_rule_domain();
DROP TABLE finance.charge_rule;
DELETE FROM identity.domain_value WHERE domain_code = 'finance_charge_rule_direction';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_payment_balance() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE installment_amount numeric(18,2); paid_amount numeric(18,2);
BEGIN
    SELECT amount INTO installment_amount FROM finance.installment WHERE id = NEW.installment_id FOR UPDATE;
    SELECT COALESCE(sum(amount), 0) INTO paid_amount FROM finance.payment WHERE installment_id = NEW.installment_id AND id <> COALESCE(NEW.id, '00000000-0000-0000-0000-000000000000'::uuid);
    IF paid_amount + NEW.amount > installment_amount THEN RAISE EXCEPTION 'pagamentos excedem o valor da parcela'; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

ALTER TABLE finance.payment
    DROP CONSTRAINT payment_principal_amount_ck,
    DROP COLUMN principal_amount;
