-- Amparius: ADR 0058 (PR #157) secao 6.1 - estado offline da sessao de caixa
-- e sessao fora do lote ate a aprovacao (issue #162, CAIXA-02). Corrige o B3
-- do parecer independente sem editar a 0062 (forward-only).
--
-- O CHECK cash_session_requires_approval_ck da 0062 exigia approval_id desde o
-- primeiro momento. O relay, porem, fecha localmente e sincroniza a sessao
-- 'closed' com requires_approval = true e approval_id NULL; o pedido
-- cash_close e criado pelo financeiro depois do sync (ADR 0058 §6.1). O ADR
-- exige esse CHECK apenas para cash_batch (§1.2), que permanece intacto.

-- +goose Up

ALTER TABLE finance.cash_session
    DROP CONSTRAINT cash_session_requires_approval_ck;

-- Sessao com aprovacao pendente de origem relay fica FORA do lote ate a
-- aprovacao (ADR 0058 §6.1/AC-17). O item do lote so aceita sessao fechada:
-- sem requires_approval, ou com o pedido cash_close da propria sessao ja
-- decidido como 'approved'. O CHECK de cash_batch nao muda.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_cash_batch_item() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    session_status text;
    session_company uuid;
    session_requires_approval boolean;
    session_approval_id uuid;
    session_approved boolean;
    batch_status text;
    batch_company uuid;
BEGIN
    SELECT s.status, p.company_id, s.requires_approval, s.approval_id
      INTO session_status, session_company, session_requires_approval, session_approval_id
    FROM finance.cash_session s
    JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
    WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.session_id;

    IF session_status IS NULL THEN
        RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: sessao de caixa inexistente no tenant';
    END IF;
    IF session_status <> 'closed' THEN
        RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: lote so aceita sessao fechada';
    END IF;

    IF session_requires_approval THEN
        SELECT EXISTS (
            SELECT 1
            FROM finance.approval a
            JOIN finance.approval_decision d
              ON d.tenant_id = a.tenant_id AND d.approval_id = a.id
            WHERE a.tenant_id = NEW.tenant_id
              AND a.id = session_approval_id
              AND a.kind = 'cash_close'
              AND a.subject_id = NEW.session_id
              AND d.decision = 'approved'
        ) INTO session_approved;
        IF NOT session_approved THEN
            RAISE EXCEPTION 'CASH_BATCH_SESSION_INELIGIBLE: sessao fechada com aprovacao de caixa pendente';
        END IF;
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

-- +goose Down

-- Restaura a funcao da 0062 e o CHECK original. O down falha de proposito se
-- existir sessao no estado offline (closed + requires_approval sem
-- approval_id): nesse caso o estado precisa ser reconciliado antes de voltar a
-- 0062, nunca apagado em silencio.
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

ALTER TABLE finance.cash_session
    ADD CONSTRAINT cash_session_requires_approval_ck
        CHECK (NOT requires_approval OR approval_id IS NOT NULL);
