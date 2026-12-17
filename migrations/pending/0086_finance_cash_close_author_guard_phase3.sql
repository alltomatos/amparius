-- Amparius: ADR 0068 D5.1 (issue #276) - FASE 3 do rollout. NAO APLICAR
-- antes de convergir todas as replicas para o binario da fase 2 (sem
-- replica antiga). Fica em migrations/pending/ (goose -dir migrations nao
-- le subpastas) e deve ser movida para migrations/ com o numero seguinte
-- no momento da ativacao. Forward-only: depois de ativada nao ha reversao
-- (ADR 0068, "Caminho de reversao"); correcao e nova CREATE OR REPLACE.
--
-- Por que fase 3 e nao fase 1:
--  - reject_self_approval() emite HINTs (cash_close_self_approval /
--    cash_close_author_indeterminate) que so o binario da fase 2 converte
--    em 403; um binario antigo cairia em 500 (ADR, "Fase 3 (a)").
--  - REVOKE UPDATE (closed_by) derrubaria o fechamento online do binario
--    atual, que grava closed_by no proprio UPDATE do fechamento
--    (cash_session.go:190/704). O binario da fase 2 deve gravar via
--    finance.set_cash_session_closed_by (criada aqui) apos o UPDATE.
--
-- Dependencia da 0084: NENHUMA. O trigger de congelamento e a funcao
-- definer abaixo foram desenhados originalmente na 0084 e movidos para cá
-- inteiros (decisao do Lider, parecer de QA de 2026-12-17, P1): a 0084
-- so precisa existir antes desta (ordem de numeracao do goose), mas nao
-- cria nenhum objeto do qual este arquivo dependa. cash_session.closed_by
-- e a propria tabela finance.cash_session vem de migrations anteriores a
-- #276.
--
-- Pendencia conhecida (parecer de QA, P1), a fechar ANTES de ativar esta
-- migration: closed_at >= transaction_timestamp() so prova ordem de
-- horarios, nao que a transacao atual foi quem fechou (duas transacoes
-- concorrentes podem satisfazer a comparacao) nem a autoria/CNPJ do
-- usuario. A funcao finance.set_cash_session_closed_by precisa validar o
-- vinculo autor<->sessao/CNPJ antes de entrar em producao; a prova exigida
-- (concorrencia entre duas transacoes, autor incorreto, CNPJ irmao fora do
-- escopo, ausencia de efeitos na falha, replay, os dois caminhos de
-- fechamento apos a revogacao) fica para quando esta migration for testada
-- em clone descartavel na fase 3.

-- +goose Up

-- 0. cash_session.closed_by: escrita unica. Mecanismo movido da 0084
--    (ADR 0068 D5.1, "Protecao obrigatoria de closed_by"): trigger que
--    impede reescrever closed_by (permitido so (i) enquanto NULL e a
--    sessao esta aberta, ou (ii) enquanto NULL na MESMA transacao que a
--    fechou) + funcao finance.set_cash_session_closed_by (definer) para o
--    Go da fase 2 adotar, escrevendo so sob as mesmas condicoes e so no
--    tenant do contexto. Ver "Pendencia conhecida" acima antes de ativar.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.freeze_cash_session_closed_by() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.closed_by IS NOT DISTINCT FROM OLD.closed_by THEN
        RETURN NEW;
    END IF;
    IF OLD.closed_by IS NOT NULL
       OR (OLD.status = 'closed' AND OLD.closed_at < transaction_timestamp()) THEN
        RAISE EXCEPTION 'cash_session.closed_by e imutavel apos gravado/fechamento'
            USING ERRCODE = '23514', CONSTRAINT = 'cash_session_closed_by_frozen';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_session_closed_by_frozen BEFORE UPDATE OF closed_by ON finance.cash_session
    FOR EACH ROW EXECUTE FUNCTION finance.freeze_cash_session_closed_by();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.set_cash_session_closed_by(p_tenant_id uuid, p_session_id uuid, p_user_id uuid)
RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = finance, pg_temp AS $$
BEGIN
    IF p_user_id IS NULL OR p_tenant_id IS DISTINCT FROM NULLIF(current_setting('app.tenant_id', true), '')::uuid THEN
        RAISE EXCEPTION 'closed_by exige tenant do contexto e usuario' USING ERRCODE = '42501';
    END IF;
    UPDATE finance.cash_session
       SET closed_by = p_user_id
     WHERE tenant_id = p_tenant_id AND id = p_session_id
       AND status = 'closed' AND closed_by IS NULL
       AND closed_at >= transaction_timestamp();
    IF NOT FOUND THEN
        RAISE EXCEPTION 'closed_by so pode ser gravado uma vez, na transacao do fechamento'
            USING ERRCODE = '23514', CONSTRAINT = 'cash_session_closed_by_frozen';
    END IF;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION finance.set_cash_session_closed_by(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION finance.set_cash_session_closed_by(uuid, uuid, uuid) TO amparius_app;

-- 1. closed_by deixa de ser gravavel pela aplicacao. Escrita unica pela
--    funcao definer acima (so na transacao do fechamento, so uma vez) +
--    trigger de congelamento acima.
REVOKE UPDATE (closed_by) ON finance.cash_session FROM amparius_app;

-- 2. reject_self_approval() estendida. Roda em finance.approval_decision,
--    cuja linha so tem id/tenant_id/approval_id/decision/decided_by/
--    decided_at/note: o pedido e carregado de finance.approval por
--    (tenant_id, approval_id); a sessao, por subject_type/subject_id do
--    pedido, travada FOR UPDATE; a empresa, pelo ponto da sessao no mesmo
--    tenant (SECURITY INVOKER: a RLS vigente de cash_point/cash_session e
--    so por tenant, e toda consulta filtra explicitamente por tenant_id).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.reject_self_approval() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE
    req_kind text; req_subject_type text; req_subject_id uuid; req_company_id uuid;
    req_requested_by uuid; req_performed_by uuid;
    live_found boolean := false; live_status text; live_requires_approval boolean;
    live_approval_id uuid; live_point_id uuid; live_point_company_id uuid;
BEGIN
    SELECT kind, subject_type, subject_id, company_id, requested_by, performed_by
      INTO req_kind, req_subject_type, req_subject_id, req_company_id,
           req_requested_by, req_performed_by
      FROM finance.approval
     WHERE tenant_id = NEW.tenant_id AND id = NEW.approval_id;

    -- Demais kinds: regra original (0060) por requested_by.
    IF req_kind IS DISTINCT FROM 'cash_close' THEN
        IF req_requested_by IS NOT NULL AND req_requested_by = NEW.decided_by THEN
            RAISE EXCEPTION 'quem solicitou a aprovação não pode decidi-la (segregação de funções)';
        END IF;
        RETURN NEW;
    END IF;

    IF req_subject_type IS DISTINCT FROM 'cash_session' OR req_subject_id IS NULL THEN
        RAISE EXCEPTION 'autoria indeterminada (sujeito do pedido divergente); decisão bloqueada'
            USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
    END IF;

    SELECT true, s.status, s.requires_approval, s.approval_id, s.point_id
      INTO live_found, live_status, live_requires_approval, live_approval_id, live_point_id
      FROM finance.cash_session s
     WHERE s.tenant_id = NEW.tenant_id AND s.id = req_subject_id
       FOR UPDATE OF s;

    IF NOT COALESCE(live_found, false) THEN
        RAISE EXCEPTION 'autoria indeterminada (sessão ausente); decisão bloqueada'
            USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
    END IF;

    SELECT p.company_id INTO live_point_company_id
      FROM finance.cash_point p
     WHERE p.tenant_id = NEW.tenant_id AND p.id = live_point_id;

    -- Vale para aprovacao e rejeicao (NEW.decision nao abre atalho).
    IF live_status = 'open' AND live_requires_approval
       AND live_approval_id IS NOT NULL AND live_approval_id = NEW.approval_id
       AND live_point_company_id IS NOT NULL
       AND live_point_company_id = req_company_id THEN
        IF NEW.decided_by = req_requested_by
           OR (req_performed_by IS NOT NULL AND NEW.decided_by = req_performed_by) THEN
            RAISE EXCEPTION 'quem solicitou/realizou o fechamento não pode decidir a própria aprovação'
                USING ERRCODE = 'P0001', HINT = 'cash_close_self_approval';
        END IF;
        RETURN NEW;
    END IF;

    -- Qualquer outro estado (sessao fechada por qualquer via, desvinculada,
    -- empresa divergente, closed_by ausente/igual/diferente): bloqueia todos.
    RAISE EXCEPTION 'autoria indeterminada (sessão não aberta/vinculada a este pedido, empresa divergente ou closed_by sem procedência); decisão bloqueada'
        USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- Forward-only (ADR 0068): sem rollback da protecao. Correcao = nova migration.
SELECT 1;
