-- Amparius: ADR 0068 (issue #276, FIN-UI-17) - FASE 1 do rollout: schema
-- aditivo completo consumido pelo binario da fase 2. Forward-only.
--
-- Esta migration NAO troca finance.reject_self_approval() nem revoga o
-- UPDATE de cash_session.closed_by: ambos sao FASE 3 (ADR 0068, "Inventario
-- do schema" e "Fase 3") e ficam em migrations/pending/ ate nao existir
-- replica antiga. Um binario antigo convive sem erro com tudo abaixo: nao
-- le nem escreve as colunas novas e as constraints novas so recusam dados
-- que ele nunca produz (a granularidade fica inativa ate a fase 3).
--
-- Conteudo:
--   1. finance.cash_tolerance: company_id/point_id, FKs compostas por
--      tenant, CHECKs de nivel, trigger de coerencia ponto x empresa,
--      EXCLUDE por nivel, REVOKE UPDATE amplo -> GRANT UPDATE por coluna (D4.3).
--   2. finance.approval.performed_by (D5.1).
--   3. Snapshots tolerance_applied_cents/_level em approval, cash_session,
--      cash_batch (NULL so em dado legado), com CHECKs completos de dominio
--      (par de nulos, 'none' so com zero, 'point' vetado para lote).
--
-- A protecao de escrita unica de cash_session.closed_by (trigger de
-- congelamento + funcao definer) NAO entra aqui: parecer de QA de
-- 2026-12-17 (docs/qa/financeiro-276-fase1-dados-parecer-2026-12-17.md,
-- P1) apontou que closed_at >= transaction_timestamp() so prova ordem de
-- horarios, nao autoria da transacao, e a funcao definer ja ficaria
-- exposta a amparius_app nesta fase sem validar o autor da sessao. Decisao
-- do Lider (2026-12-17): adiar TODA a protecao de closed_by para a fase 3
-- (migrations/pending/0086), junto do REVOKE UPDATE (closed_by) e da
-- reject_self_approval() estendida, atras do marco de convergencia. Ate
-- la closed_by continua gravavel por amparius_app, exatamente como hoje:
-- o binario antigo e o da fase 2 fecham caixa sem nenhuma mudanca de
-- comportamento nesta coluna. A 0086 e autocontida (nao depende de nenhum
-- objeto desta migration para a protecao de closed_by).

-- +goose Up

-- 1. finance.cash_tolerance ------------------------------------------------
ALTER TABLE finance.cash_tolerance
    ADD COLUMN company_id uuid,
    ADD COLUMN point_id uuid;

ALTER TABLE finance.cash_tolerance
    ADD CONSTRAINT cash_tolerance_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id),
    ADD CONSTRAINT cash_tolerance_tenant_point_fk
        FOREIGN KEY (tenant_id, point_id) REFERENCES finance.cash_point (tenant_id, id),
    -- D1: ponto exige empresa e so existe em scope='session'; lote nunca tem ponto.
    ADD CONSTRAINT cash_tolerance_level_ck CHECK (
        point_id IS NULL OR (company_id IS NOT NULL AND scope = 'session')),
    -- D4.3: UUID zero e a sentinela do COALESCE do EXCLUDE, nunca um id real.
    ADD CONSTRAINT cash_tolerance_sentinel_ck CHECK (
        company_id IS DISTINCT FROM '00000000-0000-0000-0000-000000000000'::uuid
        AND point_id IS DISTINCT FROM '00000000-0000-0000-0000-000000000000'::uuid);

-- D2: EXCLUDE ampliado por nivel. Mesmo nome da constraint original (a
-- aplicacao mapeia 23P01 -> 409 CASH_TOLERANCE_OVERLAP por nome). Linhas
-- existentes tem company_id/point_id NULL -> sentinela igual em ambas: a
-- semantica antiga (por tenant+scope) e preservada para elas.
ALTER TABLE finance.cash_tolerance DROP CONSTRAINT cash_tolerance_no_overlap;
ALTER TABLE finance.cash_tolerance ADD CONSTRAINT cash_tolerance_no_overlap EXCLUDE USING gist (
    tenant_id WITH =,
    scope WITH =,
    COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
    COALESCE(point_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
    daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&
);

-- D3: coerencia ponto x empresa. SECURITY INVOKER (ADR 0068, pendencia 1):
-- a RLS vigente de finance.cash_point e so por tenant, e a consulta tambem
-- filtra explicitamente por NEW.tenant_id (nunca cross-tenant).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.assert_cash_tolerance_point_company() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE point_company uuid; point_found boolean;
BEGIN
    IF NEW.point_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT true, p.company_id INTO point_found, point_company
      FROM finance.cash_point p
     WHERE p.tenant_id = NEW.tenant_id AND p.id = NEW.point_id;
    IF point_found IS NOT TRUE THEN
        RAISE EXCEPTION 'ponto de caixa inexistente neste tenant'
            USING ERRCODE = '23503', CONSTRAINT = 'cash_tolerance_point_company_ck';
    END IF;
    IF point_company IS NULL THEN
        RAISE EXCEPTION 'ponto legacy (sem empresa) nao pode receber tolerancia'
            USING ERRCODE = '23514', CONSTRAINT = 'cash_tolerance_point_company_ck';
    END IF;
    IF NEW.company_id IS DISTINCT FROM point_company THEN
        RAISE EXCEPTION 'empresa da tolerancia diverge da empresa do ponto'
            USING ERRCODE = '23514', CONSTRAINT = 'cash_tolerance_point_company_ck';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER cash_tolerance_point_company BEFORE INSERT OR UPDATE ON finance.cash_tolerance
    FOR EACH ROW EXECUTE FUNCTION finance.assert_cash_tolerance_point_company();

-- D4.3: grants sao aditivos; o GRANT UPDATE amplo da 0062 precisa ser
-- revogado ANTES do GRANT por coluna. Mudar valor/nivel e sempre linha nova.
REVOKE UPDATE ON finance.cash_tolerance FROM amparius_app;
GRANT UPDATE (valid_to, version, updated_at) ON finance.cash_tolerance TO amparius_app;

-- 2. finance.approval.performed_by -----------------------------------------
-- Quem executou o ato aprovado (online: closure.UserID; lote: quem solicitou).
-- Anulavel: pedidos legados nao tem. finance.approval e append-only, entao a
-- coluna so e preenchida no INSERT (GRANT INSERT da 0060 e de tabela).
ALTER TABLE finance.approval ADD COLUMN performed_by uuid;

-- 3. Snapshots da politica aplicada ----------------------------------------
-- Dominio comum (P2 do parecer de 2026-12-17): par de nulos preservado
-- (legado); 'none' = ausencia de regra e so vale com cents=0; valor
-- positivo exige nivel configurado (point/company/tenant, nunca 'none');
-- 'point' e proibido para cash_batch (tabela) e para pedido kind='cash_batch'
-- (lote nao tem ponto, D1).
ALTER TABLE finance.approval
    ADD COLUMN tolerance_applied_cents bigint,
    ADD COLUMN tolerance_applied_level text,
    ADD CONSTRAINT approval_tolerance_applied_ck CHECK (
        (tolerance_applied_cents IS NULL) = (tolerance_applied_level IS NULL)
        AND (tolerance_applied_cents IS NULL OR tolerance_applied_cents >= 0)
        AND (tolerance_applied_level IS NULL
             OR tolerance_applied_level IN ('point', 'company', 'tenant', 'none'))
        AND (tolerance_applied_level IS DISTINCT FROM 'none' OR tolerance_applied_cents = 0)
        AND (tolerance_applied_level IS DISTINCT FROM 'point' OR kind IS DISTINCT FROM 'cash_batch'));

ALTER TABLE finance.cash_session
    ADD COLUMN tolerance_applied_cents bigint,
    ADD COLUMN tolerance_applied_level text,
    ADD CONSTRAINT cash_session_tolerance_applied_ck CHECK (
        (tolerance_applied_cents IS NULL) = (tolerance_applied_level IS NULL)
        AND (tolerance_applied_cents IS NULL OR tolerance_applied_cents >= 0)
        AND (tolerance_applied_level IS NULL
             OR tolerance_applied_level IN ('point', 'company', 'tenant', 'none'))
        AND (tolerance_applied_level IS DISTINCT FROM 'none' OR tolerance_applied_cents = 0));

ALTER TABLE finance.cash_batch
    ADD COLUMN tolerance_applied_cents bigint,
    ADD COLUMN tolerance_applied_level text,
    ADD CONSTRAINT cash_batch_tolerance_applied_ck CHECK (
        (tolerance_applied_cents IS NULL) = (tolerance_applied_level IS NULL)
        AND (tolerance_applied_cents IS NULL OR tolerance_applied_cents >= 0)
        AND (tolerance_applied_level IS NULL
             OR tolerance_applied_level IN ('company', 'tenant', 'none'))
        AND (tolerance_applied_level IS DISTINCT FROM 'none' OR tolerance_applied_cents = 0));

-- cash_session/cash_batch tem UPDATE por coluna: libera so as colunas novas.
GRANT UPDATE (tolerance_applied_cents, tolerance_applied_level)
    ON finance.cash_session TO amparius_app;
GRANT UPDATE (tolerance_applied_cents, tolerance_applied_level)
    ON finance.cash_batch TO amparius_app;

-- +goose Down
-- P3 do parecer de 2026-12-17: producao e forward-only, goose down nunca
-- roda la; este Down existe so para o ciclo 83->85->83->85 em base
-- descartavel de teste. Limite confirmado: o EXCLUDE restaurado abaixo
-- volta a ser por tenant+scope (sem company_id/point_id); se houver regras
-- granulares sobrepostas no mesmo tenant/scope/vigencia (criadas apos a
-- 0084), este ADD CONSTRAINT falha com 23P01 e o down para ali -- esperado
-- em base de teste com dados granulares, nao e bug deste Down.
REVOKE UPDATE (tolerance_applied_cents, tolerance_applied_level) ON finance.cash_batch FROM amparius_app;
REVOKE UPDATE (tolerance_applied_cents, tolerance_applied_level) ON finance.cash_session FROM amparius_app;
ALTER TABLE finance.cash_batch DROP CONSTRAINT cash_batch_tolerance_applied_ck,
    DROP COLUMN tolerance_applied_level, DROP COLUMN tolerance_applied_cents;
ALTER TABLE finance.cash_session DROP CONSTRAINT cash_session_tolerance_applied_ck,
    DROP COLUMN tolerance_applied_level, DROP COLUMN tolerance_applied_cents;
ALTER TABLE finance.approval DROP CONSTRAINT approval_tolerance_applied_ck,
    DROP COLUMN tolerance_applied_level, DROP COLUMN tolerance_applied_cents,
    DROP COLUMN performed_by;
REVOKE UPDATE (valid_to, version, updated_at) ON finance.cash_tolerance FROM amparius_app;
GRANT UPDATE ON finance.cash_tolerance TO amparius_app;
DROP TRIGGER cash_tolerance_point_company ON finance.cash_tolerance;
DROP FUNCTION finance.assert_cash_tolerance_point_company();
ALTER TABLE finance.cash_tolerance DROP CONSTRAINT cash_tolerance_no_overlap;
ALTER TABLE finance.cash_tolerance ADD CONSTRAINT cash_tolerance_no_overlap EXCLUDE USING gist (
    tenant_id WITH =, scope WITH =,
    daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&);
ALTER TABLE finance.cash_tolerance
    DROP CONSTRAINT cash_tolerance_sentinel_ck,
    DROP CONSTRAINT cash_tolerance_level_ck,
    DROP CONSTRAINT cash_tolerance_tenant_point_fk,
    DROP CONSTRAINT cash_tolerance_tenant_company_fk,
    DROP COLUMN point_id, DROP COLUMN company_id;
