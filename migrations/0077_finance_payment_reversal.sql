-- Amparius: ADR 0066 - estorno auditado de baixa financeira (issue #284).
-- Fatia F2: estorno integral de uma baixa (payment), ultimo settlement nao
-- estornado de cada parcela, com motivo controlado, permissao propria
-- (finance:reverse_payment) e efeitos de caixa conforme sessao (ADR 0066
-- P1-P6). Forward-only: nenhuma migration anterior e alterada.

-- +goose Up

-- 1. Motivo controlado do estorno (ADR 0066 S1.2).
INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_reversal_reason', 'duplicidade', 'Duplicidade'),
    ('finance_reversal_reason', 'valor_incorreto', 'Valor incorreto'),
    ('finance_reversal_reason', 'forma_incorreta', 'Forma de pagamento incorreta'),
    ('finance_reversal_reason', 'conta_incorreta', 'Conta/caixa incorreta'),
    ('finance_reversal_reason', 'erro_operacional', 'Erro operacional'),
    ('finance_reversal_reason', 'solicitacao_cliente', 'Solicitacao do cliente'),
    ('finance_reversal_reason', 'outro', 'Outro')
ON CONFLICT (domain_code, code) DO NOTHING;

-- 2. finance.payment_reversal: append-only, um estorno por payment (integral,
-- ADR 0066 P1). note (<=500 chars) nunca entra em log/auditoria/outbox.
CREATE TABLE finance.payment_reversal (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid,
    payment_id uuid NOT NULL,
    installment_id uuid NOT NULL,
    settlement_id uuid,
    reason_code text NOT NULL,
    note text CHECK (note IS NULL OR char_length(note) <= 500),
    idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 200),
    payment_amount_reversed numeric(18,2) NOT NULL CHECK (payment_amount_reversed > 0),
    penalty_reversed numeric(18,2) NOT NULL DEFAULT 0 CHECK (penalty_reversed >= 0),
    interest_reversed numeric(18,2) NOT NULL DEFAULT 0 CHECK (interest_reversed >= 0),
    principal_reversed numeric(18,2) NOT NULL DEFAULT 0 CHECK (principal_reversed >= 0),
    written_off_reversed numeric(18,2) NOT NULL DEFAULT 0 CHECK (written_off_reversed >= 0),
    principal_restored numeric(18,2) NOT NULL CHECK (principal_restored >= 0),
    principal_before numeric(18,2) NOT NULL CHECK (principal_before >= 0),
    principal_after numeric(18,2) NOT NULL CHECK (principal_after >= 0),
    reversed_by uuid NOT NULL,
    reversed_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payment_reversal_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT payment_reversal_tenant_payment_uq UNIQUE (tenant_id, payment_id),
    CONSTRAINT payment_reversal_tenant_key_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT payment_reversal_tenant_payment_fk FOREIGN KEY (tenant_id, payment_id) REFERENCES finance.payment (tenant_id, id),
    CONSTRAINT payment_reversal_tenant_installment_fk FOREIGN KEY (tenant_id, installment_id) REFERENCES finance.installment (tenant_id, id),
    CONSTRAINT payment_reversal_tenant_settlement_fk FOREIGN KEY (tenant_id, settlement_id) REFERENCES finance.settlement (tenant_id, id),
    CONSTRAINT payment_reversal_tenant_company_fk FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    CONSTRAINT payment_reversal_amount_ck CHECK (payment_amount_reversed = penalty_reversed + interest_reversed + principal_reversed),
    CONSTRAINT payment_reversal_restored_ck CHECK (principal_restored = principal_reversed + written_off_reversed),
    CONSTRAINT payment_reversal_principal_after_ck CHECK (principal_after = principal_before + principal_restored)
);

CREATE INDEX payment_reversal_tenant_installment_idx
    ON finance.payment_reversal (tenant_id, installment_id, reversed_at, id);

ALTER TABLE finance.payment_reversal ENABLE ROW LEVEL SECURITY;
CREATE POLICY payment_reversal_tenant_isolation ON finance.payment_reversal
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

GRANT SELECT, INSERT ON finance.payment_reversal TO amparius_app;
CREATE TRIGGER payment_reversal_append_only BEFORE UPDATE OR DELETE ON finance.payment_reversal
    FOR EACH ROW EXECUTE FUNCTION finance.reject_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_payment_reversal_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM finance.assert_domain_value('finance_reversal_reason', NEW.reason_code, 'reason_code');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER payment_reversal_validate_domain BEFORE INSERT ON finance.payment_reversal
    FOR EACH ROW EXECUTE FUNCTION finance.validate_payment_reversal_domain();

-- 2b. Integridade sob o lock da parcela (ADR 0066 P1, rework parecer
-- 2026-12-14): estorno sempre integral (payment_amount_reversed deve ser
-- igual ao valor original do payment, nunca excedente nem parcial) e
-- coerencia payment/installment/company/settlement.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_payment_reversal_integrity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_payment_installment_id uuid;
    v_payment_amount numeric(18,2);
    v_payment_principal numeric(18,2);
    v_installment_amount numeric(18,2);
    v_title_id uuid;
    v_company_id uuid;
    v_settlement_id uuid;
    v_settlement_amount numeric(18,2);
    v_penalty_paid numeric(18,2);
    v_interest_paid numeric(18,2);
    v_principal_paid numeric(18,2);
    v_written_off numeric(18,2);
    v_reduction numeric(18,2);
    v_principal_before numeric(18,2);
BEGIN
    SELECT amount INTO v_installment_amount
      FROM finance.installment WHERE tenant_id = NEW.tenant_id AND id = NEW.installment_id FOR UPDATE;
    IF v_installment_amount IS NULL THEN
        RAISE EXCEPTION 'installment % nao encontrado para o tenant', NEW.installment_id;
    END IF;

    SELECT installment_id, amount, principal_amount INTO v_payment_installment_id, v_payment_amount, v_payment_principal
      FROM finance.payment WHERE tenant_id = NEW.tenant_id AND id = NEW.payment_id;
    IF v_payment_installment_id IS NULL THEN
        RAISE EXCEPTION 'payment % nao encontrado para o tenant', NEW.payment_id;
    END IF;
    IF v_payment_installment_id <> NEW.installment_id THEN
        RAISE EXCEPTION 'installment_id do estorno nao corresponde ao payment';
    END IF;
    IF NEW.payment_amount_reversed <> v_payment_amount THEN
        RAISE EXCEPTION 'estorno deve ser integral: payment_amount_reversed (%) difere do valor original da baixa (%)',
            NEW.payment_amount_reversed, v_payment_amount;
    END IF;

    SELECT i.title_id, t.company_id INTO v_title_id, v_company_id
      FROM finance.installment i
      JOIN finance.title t ON t.tenant_id = i.tenant_id AND t.id = i.title_id
     WHERE i.tenant_id = NEW.tenant_id AND i.id = NEW.installment_id;
    -- Correspondencia null-safe (rework r2 P1): titulo legado sem CNPJ exige
    -- company_id nulo; titulo com CNPJ exige o mesmo CNPJ.
    IF NEW.company_id IS DISTINCT FROM v_company_id THEN
        RAISE EXCEPTION 'company_id do estorno nao corresponde a empresa do titulo';
    END IF;

    SELECT id, payment_amount, penalty_paid, interest_paid, principal_paid, principal_written_off
      INTO v_settlement_id, v_settlement_amount, v_penalty_paid, v_interest_paid, v_principal_paid, v_written_off
      FROM finance.settlement WHERE tenant_id = NEW.tenant_id AND payment_id = NEW.payment_id;
    IF FOUND THEN
        -- Baixa com settlement: settlement_id e obrigatorio e os componentes
        -- sao exatamente a composicao original (estorno integral, rework r2 P1).
        IF NEW.settlement_id IS DISTINCT FROM v_settlement_id THEN
            RAISE EXCEPTION 'settlement_id do estorno deve corresponder ao settlement da baixa';
        END IF;
        IF NEW.penalty_reversed <> v_penalty_paid
           OR NEW.interest_reversed <> v_interest_paid
           OR NEW.principal_reversed <> v_principal_paid
           OR NEW.written_off_reversed <> v_written_off THEN
            RAISE EXCEPTION 'componentes do estorno nao correspondem a composicao original da baixa';
        END IF;
        IF NEW.payment_amount_reversed <> v_settlement_amount THEN
            RAISE EXCEPTION 'payment_amount_reversed (%) difere do valor da baixa no settlement (%)',
                NEW.payment_amount_reversed, v_settlement_amount;
        END IF;
        IF NEW.principal_restored <> v_principal_paid + v_written_off THEN
            RAISE EXCEPTION 'principal_restored (%) difere do principal devolvido pela baixa (%)',
                NEW.principal_restored, v_principal_paid + v_written_off;
        END IF;
    ELSE
        -- Pagamento legado sem settlement: settlement_id nulo e composicao
        -- toda em principal, copiada de payment.amount/principal_amount.
        IF NEW.settlement_id IS NOT NULL THEN
            RAISE EXCEPTION 'settlement_id do estorno deve ser nulo em pagamento legado sem settlement';
        END IF;
        IF NEW.penalty_reversed <> 0 OR NEW.interest_reversed <> 0 OR NEW.written_off_reversed <> 0 THEN
            RAISE EXCEPTION 'pagamento legado sem settlement so estorna principal';
        END IF;
        IF NEW.principal_reversed <> v_payment_principal THEN
            RAISE EXCEPTION 'principal_reversed (%) difere do principal original da baixa legada (%)',
                NEW.principal_reversed, v_payment_principal;
        END IF;
        IF NEW.principal_restored <> v_payment_principal THEN
            RAISE EXCEPTION 'principal_restored (%) difere do principal da baixa legada (%)',
                NEW.principal_restored, v_payment_principal;
        END IF;
    END IF;

    -- Saldos antes/depois precisam fechar com o saldo liquido calculado sob o
    -- lock da parcela (ADR 0066 §4.2), na mesma formula do app.
    SELECT COALESCE(SUM(COALESCE(s.principal_paid + s.principal_written_off, p.principal_amount)
                        - COALESCE(rev.restored, 0)), 0)
      INTO v_reduction
      FROM finance.payment p
      LEFT JOIN finance.settlement s ON s.tenant_id = p.tenant_id AND s.payment_id = p.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = p.tenant_id AND r.payment_id = p.id
      ) rev ON true
      WHERE p.tenant_id = NEW.tenant_id AND p.installment_id = NEW.installment_id;
    v_principal_before := v_installment_amount - v_reduction;
    IF v_principal_before < 0 THEN
        v_principal_before := 0;
    END IF;
    IF NEW.principal_before <> v_principal_before THEN
        RAISE EXCEPTION 'principal_before (%) difere do saldo liquido da parcela sob lock (%)',
            NEW.principal_before, v_principal_before;
    END IF;
    IF NEW.principal_after <> v_principal_before + NEW.principal_restored THEN
        RAISE EXCEPTION 'principal_after (%) difere do saldo apos o estorno (%)',
            NEW.principal_after, v_principal_before + NEW.principal_restored;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER payment_reversal_validate_integrity BEFORE INSERT ON finance.payment_reversal
    FOR EACH ROW EXECUTE FUNCTION finance.validate_payment_reversal_integrity();

-- 3. finance.validate_payment_balance passa a descontar o principal
-- devolvido por estornos ao calcular o teto de principal da parcela (ADR
-- 0066 S4.2/S4.3): sem isso, um pagamento novo apos estorno seria barrado
-- pelo teto antigo mesmo com saldo liberado.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_payment_balance() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE installment_amount numeric(18,2); paid_principal numeric(18,2);
BEGIN
    SELECT amount INTO installment_amount FROM finance.installment WHERE id = NEW.installment_id FOR UPDATE;
    -- Composicao liquida identica ao saldo/previa de app (repository.go,
    -- settlement_repository.go): principal pago mais o principal perdoado em
    -- baixa com desconto (principal_written_off), menos o que foi devolvido
    -- por estorno (rework parecer 2026-12-14, P2 gatilho da nova baixa).
    SELECT COALESCE(sum(
               p.principal_amount + COALESCE(s.principal_written_off, 0) - COALESCE(rev.reversed, 0)
           ), 0) INTO paid_principal
      FROM finance.payment p
      LEFT JOIN finance.settlement s ON s.tenant_id = p.tenant_id AND s.payment_id = p.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS reversed
          FROM finance.payment_reversal r
          WHERE r.tenant_id = p.tenant_id AND r.payment_id = p.id
      ) rev ON true
      WHERE p.installment_id = NEW.installment_id
        AND p.id <> COALESCE(NEW.id, '00000000-0000-0000-0000-000000000000'::uuid);
    IF paid_principal + NEW.principal_amount > installment_amount THEN RAISE EXCEPTION 'pagamentos excedem o principal da parcela'; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- 4. Permissao dedicada finance:reverse_payment (ADR 0066 P3): nao implicada
-- por finance:write. Segue o padrao da 0070 (funcao dedicada + log de
-- upgrade) para conceder a tenants ja existentes sem duplicar ao reaplicar.
CREATE TABLE identity.finance_reverse_payment_upgrade_log (
    permission_id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    logged_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE identity.finance_reverse_payment_upgrade_log ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON identity.finance_reverse_payment_upgrade_log FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.grant_finance_reverse_payment(p_tenant_id uuid) RETURNS void
LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE g RECORD; perm_id uuid;
BEGIN
    FOR g IN SELECT id, code FROM identity.access_group WHERE tenant_id = p_tenant_id AND code IN ('owner', 'admin') LOOP
        perm_id := NULL;
        -- company_id IS NULL nunca e igual a si mesmo para o UNIQUE
        -- (group_permission_uq), entao ON CONFLICT sozinho nao bloqueia
        -- duplicata aqui; existencia explicita antes do INSERT, mesmo padrao
        -- de identity.seed_rbac_groups (rework parecer 2026-12-14, P3).
        INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, g.id, 'finance', 'reverse_payment', NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = g.id
              AND gp.module_code = 'finance' AND gp.action = 'reverse_payment'
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT ON CONSTRAINT group_permission_uq DO NOTHING
        RETURNING id INTO perm_id;
        IF perm_id IS NOT NULL THEN
            INSERT INTO identity.finance_reverse_payment_upgrade_log (permission_id, tenant_id, group_id)
            VALUES (perm_id, p_tenant_id, g.id);
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t RECORD;
BEGIN
    FOR t IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.grant_finance_reverse_payment(t.id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- 5. identity.seed_rbac_groups (semente de tenants novos) ganha
-- finance:reverse_payment em owner/admin, para nao depender so do backfill
-- acima em tenants criados apos esta migration.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.seed_rbac_groups(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_role identity.role%ROWTYPE;
    v_group_id uuid;
    v_access_manager_id uuid;
    v_perm record;
    v_role_permissions jsonb := jsonb_build_object(
        'owner', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold', 'finance:reverse_payment'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold', 'finance:reverse_payment'
        ),
        'manager', jsonb_build_array(
            'context:read', 'party:read', 'party:write', 'catalog:read',
            'catalog:write', 'finance:read', 'finance:write', 'finance:post',
            'funeral:read', 'funeral:write', 'inventory:read', 'inventory:write'
        ),
        'operator', jsonb_build_array(
            'party:read', 'party:write', 'catalog:read', 'finance:read',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write'
        ),
        'auditor', jsonb_build_array(
            'identity:read', 'entitlement:read', 'party:read', 'catalog:read',
            'finance:read', 'funeral:read', 'inventory:read'
        )
    );
    v_permission text;
    v_module text;
    v_action text;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

    FOR v_role IN
        SELECT * FROM identity.role WHERE tenant_id = p_tenant_id
    LOOP
        INSERT INTO identity.access_group (tenant_id, code, name, system_group)
        VALUES (p_tenant_id, v_role.code, v_role.name, true)
        ON CONFLICT (tenant_id, code) DO NOTHING;

        SELECT id INTO v_group_id
          FROM identity.access_group
         WHERE tenant_id = p_tenant_id AND code = v_role.code;

        IF v_role_permissions ? v_role.code THEN
            FOR v_permission IN
                SELECT jsonb_array_elements_text(v_role_permissions -> v_role.code)
            LOOP
                v_module := split_part(v_permission, ':', 1);
                v_action := split_part(v_permission, ':', 2);
                INSERT INTO identity.group_permission
                    (tenant_id, group_id, module_code, action, company_id, record_scope)
                SELECT p_tenant_id, v_group_id, v_module, v_action, NULL, 'all'
                WHERE NOT EXISTS (
                    SELECT 1 FROM identity.group_permission AS gp
                    WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_group_id
                      AND gp.module_code = v_module AND gp.action = v_action
                      AND gp.company_id IS NULL AND gp.record_scope = 'all'
                )
                ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
                    DO NOTHING;
            END LOOP;
        END IF;

        INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
        SELECT p_tenant_id, ur.user_id, v_group_id, NULL
          FROM identity.user_role ur
         WHERE ur.tenant_id = p_tenant_id AND ur.role_id = v_role.id
        ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
    END LOOP;

    INSERT INTO identity.access_group (tenant_id, code, name, system_group)
    VALUES (p_tenant_id, 'access_manager', 'Gestor de acessos', true)
    ON CONFLICT (tenant_id, code) DO NOTHING;

    SELECT id INTO v_access_manager_id
      FROM identity.access_group
     WHERE tenant_id = p_tenant_id AND code = 'access_manager';

    FOR v_perm IN
        SELECT * FROM (VALUES
            ('identity.group', 'read'), ('identity.group', 'write'),
            ('identity.user', 'read'), ('identity.user', 'write'),
            ('identity.user_group', 'read'), ('identity.user_group', 'write'),
            ('identity.group_permission', 'read'), ('identity.group_permission', 'write')
        ) AS t(module_code, action)
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_access_manager_id, v_perm.module_code, v_perm.action, NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission AS gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_access_manager_id
              AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.group', 'read'), ('owner', 'identity.group', 'write'),
              ('owner', 'identity.user', 'read'), ('owner', 'identity.user', 'write'),
              ('owner', 'identity.user_group', 'read'), ('owner', 'identity.user_group', 'write'),
              ('owner', 'identity.group_permission', 'read'), ('owner', 'identity.group_permission', 'write'),
              ('admin', 'identity.group', 'read'), ('admin', 'identity.group', 'write'),
              ('admin', 'identity.user', 'read'), ('admin', 'identity.user', 'write'),
              ('admin', 'identity.user_group', 'read'), ('admin', 'identity.user_group', 'write'),
              ('admin', 'identity.group_permission', 'read'), ('admin', 'identity.group_permission', 'write'),
              ('auditor', 'identity.group', 'read'),
              ('auditor', 'identity.user', 'read'),
              ('auditor', 'identity.user_group', 'read'),
              ('auditor', 'identity.group_permission', 'read'),
              ('owner', 'identity.company', 'read'), ('owner', 'identity.company', 'write'),
              ('admin', 'identity.company', 'read'), ('admin', 'identity.company', 'write'),
              ('auditor', 'identity.company', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission AS gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_perm.group_id
              AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.seed_rbac_groups(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_role identity.role%ROWTYPE;
    v_group_id uuid;
    v_access_manager_id uuid;
    v_perm record;
    v_role_permissions jsonb := jsonb_build_object(
        'owner', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold'
        ),
        'admin', jsonb_build_array(
            'identity:read', 'identity:write', 'party:read', 'party:write',
            'catalog:read', 'catalog:write', 'finance:read', 'finance:write',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write', 'context:read', 'entitlement:read', 'entitlement:write',
            'finance:approve_payment', 'finance:approve_cash', 'finance:approve_cash_batch',
            'finance:configure_approval_threshold'
        ),
        'manager', jsonb_build_array(
            'context:read', 'party:read', 'party:write', 'catalog:read',
            'catalog:write', 'finance:read', 'finance:write', 'finance:post',
            'funeral:read', 'funeral:write', 'inventory:read', 'inventory:write'
        ),
        'operator', jsonb_build_array(
            'party:read', 'party:write', 'catalog:read', 'finance:read',
            'finance:post', 'funeral:read', 'funeral:write', 'inventory:read',
            'inventory:write'
        ),
        'auditor', jsonb_build_array(
            'identity:read', 'entitlement:read', 'party:read', 'catalog:read',
            'finance:read', 'funeral:read', 'inventory:read'
        )
    );
    v_permission text;
    v_module text;
    v_action text;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

    FOR v_role IN
        SELECT * FROM identity.role WHERE tenant_id = p_tenant_id
    LOOP
        INSERT INTO identity.access_group (tenant_id, code, name, system_group)
        VALUES (p_tenant_id, v_role.code, v_role.name, true)
        ON CONFLICT (tenant_id, code) DO NOTHING;

        SELECT id INTO v_group_id
          FROM identity.access_group
         WHERE tenant_id = p_tenant_id AND code = v_role.code;

        IF v_role_permissions ? v_role.code THEN
            FOR v_permission IN
                SELECT jsonb_array_elements_text(v_role_permissions -> v_role.code)
            LOOP
                v_module := split_part(v_permission, ':', 1);
                v_action := split_part(v_permission, ':', 2);
                INSERT INTO identity.group_permission
                    (tenant_id, group_id, module_code, action, company_id, record_scope)
                SELECT p_tenant_id, v_group_id, v_module, v_action, NULL, 'all'
                WHERE NOT EXISTS (
                    SELECT 1 FROM identity.group_permission AS gp
                    WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_group_id
                      AND gp.module_code = v_module AND gp.action = v_action
                      AND gp.company_id IS NULL AND gp.record_scope = 'all'
                )
                ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
                    DO NOTHING;
            END LOOP;
        END IF;

        INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
        SELECT p_tenant_id, ur.user_id, v_group_id, NULL
          FROM identity.user_role ur
         WHERE ur.tenant_id = p_tenant_id AND ur.role_id = v_role.id
        ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
    END LOOP;

    INSERT INTO identity.access_group (tenant_id, code, name, system_group)
    VALUES (p_tenant_id, 'access_manager', 'Gestor de acessos', true)
    ON CONFLICT (tenant_id, code) DO NOTHING;

    SELECT id INTO v_access_manager_id
      FROM identity.access_group
     WHERE tenant_id = p_tenant_id AND code = 'access_manager';

    FOR v_perm IN
        SELECT * FROM (VALUES
            ('identity.group', 'read'), ('identity.group', 'write'),
            ('identity.user', 'read'), ('identity.user', 'write'),
            ('identity.user_group', 'read'), ('identity.user_group', 'write'),
            ('identity.group_permission', 'read'), ('identity.group_permission', 'write')
        ) AS t(module_code, action)
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_access_manager_id, v_perm.module_code, v_perm.action, NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission AS gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_access_manager_id
              AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.group', 'read'), ('owner', 'identity.group', 'write'),
              ('owner', 'identity.user', 'read'), ('owner', 'identity.user', 'write'),
              ('owner', 'identity.user_group', 'read'), ('owner', 'identity.user_group', 'write'),
              ('owner', 'identity.group_permission', 'read'), ('owner', 'identity.group_permission', 'write'),
              ('admin', 'identity.group', 'read'), ('admin', 'identity.group', 'write'),
              ('admin', 'identity.user', 'read'), ('admin', 'identity.user', 'write'),
              ('admin', 'identity.user_group', 'read'), ('admin', 'identity.user_group', 'write'),
              ('admin', 'identity.group_permission', 'read'), ('admin', 'identity.group_permission', 'write'),
              ('auditor', 'identity.group', 'read'),
              ('auditor', 'identity.user', 'read'),
              ('auditor', 'identity.user_group', 'read'),
              ('auditor', 'identity.group_permission', 'read'),
              ('owner', 'identity.company', 'read'), ('owner', 'identity.company', 'write'),
              ('admin', 'identity.company', 'read'), ('admin', 'identity.company', 'write'),
              ('auditor', 'identity.company', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission AS gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_perm.group_id
              AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;

END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DELETE FROM identity.group_permission gp
USING identity.finance_reverse_payment_upgrade_log l
WHERE gp.id = l.permission_id;
-- +goose StatementEnd
DROP FUNCTION identity.grant_finance_reverse_payment(uuid);
DROP TABLE identity.finance_reverse_payment_upgrade_log;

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

DROP TRIGGER payment_reversal_validate_integrity ON finance.payment_reversal;
DROP FUNCTION finance.validate_payment_reversal_integrity();
DROP TRIGGER payment_reversal_validate_domain ON finance.payment_reversal;
DROP FUNCTION finance.validate_payment_reversal_domain();
DROP TRIGGER payment_reversal_append_only ON finance.payment_reversal;
REVOKE SELECT, INSERT ON finance.payment_reversal FROM amparius_app;
DROP TABLE finance.payment_reversal;
DELETE FROM identity.domain_value WHERE domain_code = 'finance_reversal_reason';
