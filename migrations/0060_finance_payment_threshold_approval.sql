-- Amparius: ADR 0058 (PR #157) secao 3 - aprovacao de contas a pagar por
-- teto e segregacao de funcoes (issue #160, FIN-03C).
--
-- Forward-only: migrations anteriores permanecem intactas; esta soma
-- tabelas e coluna novas.

-- +goose Up

-- 1. finance.payment_threshold: teto vigente por CNPJ (ou tenant quando
-- company_id IS NULL), mesma precedencia e vigencia sem sobreposicao do
-- finance.charge_rule (0059). Ausencia de linha vigente = falha fechada:
-- toda baixa a pagar exige aprovacao (ADR 0058 §3).
CREATE TABLE finance.payment_threshold (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid,
    amount numeric(18,2) NOT NULL CHECK (amount > 0),
    valid_from date NOT NULL,
    valid_to date,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payment_threshold_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT payment_threshold_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT payment_threshold_validity_ck CHECK (valid_to IS NULL OR valid_to >= valid_from),
    CONSTRAINT payment_threshold_no_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
        daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&
    )
);

CREATE INDEX payment_threshold_tenant_lookup_idx
    ON finance.payment_threshold (tenant_id, company_id, valid_from);

ALTER TABLE finance.payment_threshold ENABLE ROW LEVEL SECURITY;
CREATE POLICY payment_threshold_tenant_isolation ON finance.payment_threshold
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT, UPDATE ON finance.payment_threshold TO amparius_app;

-- 2. finance.approval: pedido imutavel de aprovacao (ADR 0058 §1.2/§3).
-- amount/expected/counted/difference cobrem os tres "kind" do modelo
-- completo da ADR; esta fatia so grava kind='payment_release' (subject_type
-- 'installment'), mas o CHECK ja cobre 'cash_close'/'cash_batch' para nao
-- exigir afrouxar constraint quando essas fatias chegarem.
CREATE TABLE finance.approval (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid NOT NULL,
    kind text NOT NULL,
    subject_type text NOT NULL,
    subject_id uuid NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount > 0),
    expected_amount numeric(18,2),
    counted_amount numeric(18,2),
    difference_amount numeric(18,2),
    reason_code text NOT NULL,
    requested_by uuid NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    idempotency_key text NOT NULL,
    CONSTRAINT approval_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT approval_tenant_idempotency_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT approval_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT approval_kind_subject_ck CHECK (
        (kind = 'payment_release' AND subject_type = 'installment' AND expected_amount IS NULL AND counted_amount IS NULL AND difference_amount IS NULL)
        OR (kind IN ('cash_close', 'cash_batch') AND subject_type IN ('cash_session', 'cash_batch')
            AND expected_amount IS NOT NULL AND counted_amount IS NOT NULL AND difference_amount IS NOT NULL
            AND amount = abs(difference_amount))
    )
);

INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_approval_kind', 'payment_release', 'Liberação de pagamento'),
    ('finance_approval_kind', 'cash_close', 'Fechamento de caixa'),
    ('finance_approval_kind', 'cash_batch', 'Lote de caixa'),
    ('finance_approval_subject_type', 'installment', 'Parcela'),
    ('finance_approval_subject_type', 'cash_session', 'Sessão de caixa'),
    ('finance_approval_subject_type', 'cash_batch', 'Lote de caixa'),
    ('finance_approval_reason_code', 'above_threshold', 'Acima do teto'),
    ('finance_approval_reason_code', 'cash_difference', 'Diferença de caixa'),
    ('finance_approval_reason_code', 'batch_difference', 'Diferença de lote'),
    ('finance_approval_decision', 'approved', 'Aprovado'),
    ('finance_approval_decision', 'rejected', 'Rejeitado')
ON CONFLICT (domain_code, code) DO NOTHING;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_approval_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_approval_kind', NEW.kind, 'kind');
    PERFORM finance.assert_domain_value('finance_approval_subject_type', NEW.subject_type, 'subject_type');
    PERFORM finance.assert_domain_value('finance_approval_reason_code', NEW.reason_code, 'reason_code');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER approval_validate_domain BEFORE INSERT ON finance.approval
    FOR EACH ROW EXECUTE FUNCTION finance.validate_approval_domain();

CREATE INDEX approval_tenant_subject_idx ON finance.approval (tenant_id, subject_type, subject_id, requested_at);

ALTER TABLE finance.approval ENABLE ROW LEVEL SECURITY;
CREATE POLICY approval_tenant_isolation ON finance.approval
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.approval TO amparius_app;
CREATE TRIGGER approval_append_only BEFORE UPDATE OR DELETE ON finance.approval
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- 3. finance.approval_decision: uma decisao por pedido (append-only).
-- Segregacao de funcoes (ADR 0058 §1.2/§3, L4): quem decide nao pode ser
-- quem pediu, garantido por gatilho (precisa ler approval.requested_by, o
-- que um CHECK simples na propria linha nao alcanca).
CREATE TABLE finance.approval_decision (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    approval_id uuid NOT NULL,
    decision text NOT NULL,
    decided_by uuid NOT NULL,
    decided_at timestamptz NOT NULL DEFAULT now(),
    note text,
    CONSTRAINT approval_decision_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT approval_decision_tenant_approval_uq UNIQUE (tenant_id, approval_id),
    CONSTRAINT approval_decision_tenant_approval_fk FOREIGN KEY (tenant_id, approval_id) REFERENCES finance.approval (tenant_id, id)
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_approval_decision_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_approval_decision', NEW.decision, 'decision');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER approval_decision_validate_domain BEFORE INSERT ON finance.approval_decision
    FOR EACH ROW EXECUTE FUNCTION finance.validate_approval_decision_domain();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.reject_self_approval() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE requester uuid;
BEGIN
    SELECT requested_by INTO requester FROM finance.approval WHERE tenant_id = NEW.tenant_id AND id = NEW.approval_id;
    IF requester IS NOT NULL AND requester = NEW.decided_by THEN
        RAISE EXCEPTION 'quem solicitou a aprovação não pode decidi-la (segregação de funções)';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER approval_decision_reject_self BEFORE INSERT ON finance.approval_decision
    FOR EACH ROW EXECUTE FUNCTION finance.reject_self_approval();

ALTER TABLE finance.approval_decision ENABLE ROW LEVEL SECURITY;
CREATE POLICY approval_decision_tenant_isolation ON finance.approval_decision
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.approval_decision TO amparius_app;
CREATE TRIGGER approval_decision_append_only BEFORE UPDATE OR DELETE ON finance.approval_decision
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- 4. finance.payment ganha o vinculo com a aprovacao que liberou a baixa
-- (ADR 0058 §1.3): uma aprovacao so pode ser consumida por um pagamento
-- (UNIQUE), nunca reaproveitada (ErrApprovalAlreadyUsed).
ALTER TABLE finance.payment
    ADD COLUMN approval_id uuid,
    ADD CONSTRAINT payment_tenant_approval_fk FOREIGN KEY (tenant_id, approval_id) REFERENCES finance.approval (tenant_id, id),
    ADD CONSTRAINT payment_tenant_approval_uq UNIQUE (tenant_id, approval_id);

-- +goose Down
ALTER TABLE finance.payment
    DROP CONSTRAINT payment_tenant_approval_uq,
    DROP CONSTRAINT payment_tenant_approval_fk,
    DROP COLUMN approval_id;

DROP TRIGGER approval_decision_append_only ON finance.approval_decision;
REVOKE SELECT, INSERT ON finance.approval_decision FROM amparius_app;
DROP TRIGGER approval_decision_reject_self ON finance.approval_decision;
DROP FUNCTION finance.reject_self_approval();
DROP TRIGGER approval_decision_validate_domain ON finance.approval_decision;
DROP FUNCTION finance.validate_approval_decision_domain();
DROP TABLE finance.approval_decision;

DROP TRIGGER approval_append_only ON finance.approval;
REVOKE SELECT, INSERT ON finance.approval FROM amparius_app;
DROP TRIGGER approval_validate_domain ON finance.approval;
DROP FUNCTION finance.validate_approval_domain();
DROP TABLE finance.approval;
DELETE FROM identity.domain_value WHERE domain_code IN (
    'finance_approval_kind', 'finance_approval_subject_type', 'finance_approval_reason_code', 'finance_approval_decision');

REVOKE SELECT, INSERT, UPDATE ON finance.payment_threshold FROM amparius_app;
DROP TABLE finance.payment_threshold;
