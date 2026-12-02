-- Amparius: remove APENAS os dados ficticios criados por demo-seed.sql.
--
-- Identifica os tenants pelo documento fixo ('DEMO-FICTICIO-TENANT-A' e
-- 'DEMO-FICTICIO-TENANT-B') e apaga tudo que o seed criou, incluindo o
-- tenant/empresa/estabelecimento/usuario de demonstracao.
--
-- PAPEL: precisa rodar como DONO das tabelas (papel de migracao, ex.: amparius),
-- nao como amparius_app: o dominio financeiro e append-only (triggers
-- BEFORE DELETE rejeitam remocao) e o cleanup desabilita esses triggers
-- DENTRO de uma transacao, reabilitando antes do COMMIT. Se o bloco falhar,
-- a transacao reverte e os triggers permanecem ativos.
--
-- SEGURANCA:
--   * roda apenas em tenants marcados como ficticios;
--   * aborta (sem apagar nada) se houver dados fiscais/funerarios nesses
--     tenants, que exigiriam decisao propria;
--   * em hml, executar em janela com backup verificavel (AGENTS.md #2/#9).
--
-- Uso local:
--   Get-Content -Raw scripts\seed\demo-cleanup.sql |
--     docker compose exec -T postgres psql -U amparius -d amparius -v ON_ERROR_STOP=1
--
-- Uso em hml (dono/janela):
--   psql "$AMPA_SEED_POSTGRES_ADMIN_DSN" -v ON_ERROR_STOP=1 -f scripts/seed/demo-cleanup.sql

\set ON_ERROR_STOP on
BEGIN;

DO $$
DECLARE
    v_tenants uuid[];
    v_before  bigint;
BEGIN
    SELECT array_agg(id) INTO v_tenants
      FROM identity.tenant
     WHERE document IN ('DEMO-FICTICIO-TENANT-A', 'DEMO-FICTICIO-TENANT-B');

    IF v_tenants IS NULL THEN
        RAISE NOTICE 'cleanup: nenhum tenant demo encontrado; nada a remover';
        RETURN;
    END IF;

    IF EXISTS (SELECT 1 FROM fiscal.fiscal_document WHERE tenant_id = ANY(v_tenants))
       OR EXISTS (SELECT 1 FROM funeral.contract WHERE tenant_id = ANY(v_tenants)) THEN
        RAISE EXCEPTION 'cleanup abortado: tenant demo possui dados fiscais/funerarios; exige revisao manual';
    END IF;

    SELECT count(*) INTO v_before FROM finance.title WHERE tenant_id = ANY(v_tenants);
    RAISE NOTICE 'cleanup: % tenant(s) demo, % titulo(s) antes', array_length(v_tenants, 1), v_before;

    -- Triggers append-only desabilitados somente nesta transacao.
    EXECUTE 'ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve';
    EXECUTE 'ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve';
    EXECUTE 'ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve';
    EXECUTE 'ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only';
    EXECUTE 'ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only';
    EXECUTE 'ALTER TABLE finance.ledger_entry DISABLE TRIGGER ledger_entry_append_only';
    EXECUTE 'ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only';
    EXECUTE 'ALTER TABLE privacy.consent_record DISABLE TRIGGER consent_record_append_only';

    -- Historico e eventos gerados pela aplicacao dentro do tenant demo.
    DELETE FROM audit.log WHERE tenant_id = ANY(v_tenants);
    DELETE FROM privacy.consent_record WHERE tenant_id = ANY(v_tenants);
    DELETE FROM outbox.delivery WHERE tenant_id = ANY(v_tenants);
    DELETE FROM outbox.event_attempt WHERE tenant_id = ANY(v_tenants);
    DELETE FROM outbox.event WHERE tenant_id = ANY(v_tenants);

    -- Financeiro (ordem respeita as FKs).
    DELETE FROM finance.payment WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.cash_movement WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.installment WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.title WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.ledger_entry WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.cash_session WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.bank_account WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.account WHERE tenant_id = ANY(v_tenants);
    DELETE FROM finance.cost_center WHERE tenant_id = ANY(v_tenants);

    -- Cadastro.
    DELETE FROM party.family_link WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.deceased WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.company_representative WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.contact WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.address WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.person WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.party_company WHERE tenant_id = ANY(v_tenants);
    DELETE FROM party.party WHERE tenant_id = ANY(v_tenants);

    DELETE FROM catalog.price WHERE tenant_id = ANY(v_tenants);
    DELETE FROM catalog.price_list WHERE tenant_id = ANY(v_tenants);
    DELETE FROM catalog.catalog_item WHERE tenant_id = ANY(v_tenants);

    -- Identidade.
    DELETE FROM identity.ui_preference WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.login_audit WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.refresh_token WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.credential_token WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.user_company WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.user_role WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.role WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.onboarding_request WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.app_user WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.establishment WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.company WHERE tenant_id = ANY(v_tenants);
    DELETE FROM identity.tenant WHERE id = ANY(v_tenants);

    EXECUTE 'ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve';
    EXECUTE 'ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve';
    EXECUTE 'ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve';
    EXECUTE 'ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only';
    EXECUTE 'ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only';
    EXECUTE 'ALTER TABLE finance.ledger_entry ENABLE TRIGGER ledger_entry_append_only';
    EXECUTE 'ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only';
    EXECUTE 'ALTER TABLE privacy.consent_record ENABLE TRIGGER consent_record_append_only';

    RAISE NOTICE 'cleanup: concluido; % tenant(s) demo removido(s)', array_length(v_tenants, 1);
END
$$;

-- Prova de que nao restou tenant demo.
SELECT count(*) AS tenants_demo_restantes
  FROM identity.tenant
 WHERE document IN ('DEMO-FICTICIO-TENANT-A', 'DEMO-FICTICIO-TENANT-B');

COMMIT;
