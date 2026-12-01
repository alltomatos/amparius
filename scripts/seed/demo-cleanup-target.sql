-- Amparius: remove SOMENTE as linhas ficticias que demo-seed.sql criou em um
-- tenant existente (modo alvo). Nao apaga tenant, empresa, estabelecimento,
-- usuario nem qualquer dado pre-existente.
--
-- Identificacao segura:
--   * ids determinísticos por tenant: md5('demo-seed/v1:' || tenant_id || ':...');
--   * marcador 'demo-seed/v1:' nas colunas idempotency_key de titulo,
--     pagamento, movimento e sessao de caixa.
-- Ambas derivam do tenant resolvido pelo e-mail, entao so as linhas do seed
-- daquele tenant entram no alvo.
--
-- Sem linha demo a apagar, o script nao desabilita trigger nenhum (nao toma
-- lock exclusivo a toa). Havendo linhas, a lista de triggers desabilitados e a
-- mesma do cleanup A/B (financeiro, ledger, audit e privacy), sempre dentro da
-- transacao e reabilitados antes do COMMIT.
--
-- PAPEL: dono das tabelas (ex.: amparius). O financeiro e append-only; os
-- triggers BEFORE DELETE sao desabilitados dentro da transacao. Em hml, rodar
-- em janela com backup verificavel (lock exclusivo nas 5 tabelas do financeiro).
--
-- Uso local:
--   Get-Content -Raw scripts\seed\demo-cleanup-target.sql |
--     docker compose exec -T postgres psql -U amparius -d amparius -v ON_ERROR_STOP=1 `
--       -v target_owner_email='<email>'
--
-- Uso em hml (rollback):
--   psql "$AMPA_SEED_POSTGRES_ADMIN_DSN" -v ON_ERROR_STOP=1 \
--     -v target_owner_email="$AMPA_SEED_TARGET_EMAIL" \
--     -f scripts/seed/demo-cleanup-target.sql

\set ON_ERROR_STOP on

\if :{?target_owner_email}
\else
DO $$ BEGIN RAISE EXCEPTION 'target_owner_email obrigatorio'; END $$;
\endif

BEGIN;

CREATE TEMP TABLE _demo_target ON COMMIT DROP AS
SELECT tenant_id, user_id
  FROM identity.resolve_login_candidates(:'target_owner_email');

DO $$
DECLARE
    v_count      int;
    v_tenants    text;
    v_tenant     uuid;
    v_party_ids  uuid[];
    v_title_ids  uuid[];
    v_demo_rows  bigint;
    v_parties    bigint;
    v_titles     bigint;
    v_payments   bigint;
    v_sessions   bigint;
    v_movements  bigint;
    v_audit      bigint;
    v_consent    bigint;
BEGIN
    SELECT count(*) INTO v_count FROM _demo_target;
    IF v_count = 0 THEN
        RAISE EXCEPTION 'target_owner_email nao corresponde a nenhum usuario';
    END IF;
    IF v_count > 1 THEN
        SELECT string_agg(DISTINCT tenant_id::text, ', ') INTO v_tenants FROM _demo_target;
        RAISE EXCEPTION 'target_owner_email ambiguo em % tenants: %', v_count, v_tenants;
    END IF;

    SELECT tenant_id INTO v_tenant FROM _demo_target;
    PERFORM set_config('app.tenant_id', v_tenant::text, true);

    SELECT array_agg(md5('demo-seed/v1:' || v_tenant::text || ':party:' || n)::uuid)
      INTO v_party_ids FROM generate_series(1, 8) AS gs(n);
    SELECT array_agg(md5('demo-seed/v1:' || v_tenant::text || ':title:' || n)::uuid)
      INTO v_title_ids FROM generate_series(1, 30) AS gs(n);

    SELECT
        (SELECT count(*) FROM party.party
          WHERE tenant_id = v_tenant AND id = ANY(v_party_ids))
      + (SELECT count(*) FROM finance.title
          WHERE tenant_id = v_tenant AND id = ANY(v_title_ids))
      + (SELECT count(*) FROM finance.payment
          WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%')
      + (SELECT count(*) FROM finance.cash_session
          WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%')
      + (SELECT count(*) FROM finance.cash_movement
          WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%')
      INTO v_demo_rows;

    IF v_demo_rows = 0 THEN
        RAISE NOTICE 'cleanup alvo: nenhuma linha demo no tenant %; triggers nao foram tocados', v_tenant;
        RETURN;
    END IF;

    -- Verificacao de referencias: se algum documento fiscal ou contrato
    -- funerario ja aponta para as partes ficticias, nao apaga nada.
    IF EXISTS (
        SELECT 1 FROM funeral.contract
         WHERE tenant_id = v_tenant AND customer_party_id = ANY(v_party_ids)
    ) OR EXISTS (
        SELECT 1 FROM fiscal.fiscal_document
         WHERE tenant_id = v_tenant AND party_id = ANY(v_party_ids)
    ) THEN
        RAISE EXCEPTION 'cleanup alvo abortado: documento fiscal ou contrato funerario referencia as partes demo; exige revisao manual';
    END IF;

    SELECT count(*) INTO v_parties   FROM party.party
      WHERE tenant_id = v_tenant AND id = ANY(v_party_ids);
    SELECT count(*) INTO v_titles    FROM finance.title
      WHERE tenant_id = v_tenant AND id = ANY(v_title_ids);
    SELECT count(*) INTO v_payments  FROM finance.payment
      WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%';
    SELECT count(*) INTO v_sessions  FROM finance.cash_session
      WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%';
    SELECT count(*) INTO v_movements FROM finance.cash_movement
      WHERE tenant_id = v_tenant AND idempotency_key LIKE 'demo-seed/v1:%';
    SELECT count(*) INTO v_audit     FROM audit.log
      WHERE tenant_id = v_tenant
        AND resource_id = ANY(v_party_ids || v_title_ids);
    SELECT count(*) INTO v_consent   FROM privacy.consent_record
      WHERE tenant_id = v_tenant AND subject_id = ANY(v_party_ids);

    RAISE NOTICE 'cleanup alvo: tenant % | parties=% titles=% payments=% sessions=% movements=% audit=% consent=%',
        v_tenant, v_parties, v_titles, v_payments, v_sessions, v_movements,
        v_audit, v_consent;

    EXECUTE 'ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve';
    EXECUTE 'ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve';
    EXECUTE 'ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve';
    EXECUTE 'ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only';
    EXECUTE 'ALTER TABLE finance.cash_movement DISABLE TRIGGER cash_movement_append_only';
    EXECUTE 'ALTER TABLE finance.ledger_entry DISABLE TRIGGER ledger_entry_append_only';
    EXECUTE 'ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only';
    EXECUTE 'ALTER TABLE privacy.consent_record DISABLE TRIGGER consent_record_append_only';

    DELETE FROM finance.payment
     WHERE tenant_id = v_tenant
       AND installment_id IN (
           SELECT id FROM finance.installment
            WHERE tenant_id = v_tenant AND title_id = ANY(v_title_ids)
       );
    DELETE FROM finance.cash_movement
     WHERE tenant_id = v_tenant
       AND idempotency_key LIKE 'demo-seed/v1:%';
    DELETE FROM finance.installment
     WHERE tenant_id = v_tenant AND title_id = ANY(v_title_ids);
    DELETE FROM finance.title
     WHERE tenant_id = v_tenant AND id = ANY(v_title_ids);
    DELETE FROM finance.ledger_entry
     WHERE tenant_id = v_tenant AND source_id = ANY(v_title_ids);
    DELETE FROM finance.cash_session
     WHERE tenant_id = v_tenant
       AND idempotency_key LIKE 'demo-seed/v1:%';
    DELETE FROM party.person
     WHERE tenant_id = v_tenant AND party_id = ANY(v_party_ids);
    DELETE FROM party.party
     WHERE tenant_id = v_tenant AND id = ANY(v_party_ids);
    DELETE FROM audit.log
     WHERE tenant_id = v_tenant
       AND resource_id = ANY(v_party_ids || v_title_ids);
    DELETE FROM privacy.consent_record
     WHERE tenant_id = v_tenant AND subject_id = ANY(v_party_ids);

    EXECUTE 'ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve';
    EXECUTE 'ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve';
    EXECUTE 'ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve';
    EXECUTE 'ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only';
    EXECUTE 'ALTER TABLE finance.cash_movement ENABLE TRIGGER cash_movement_append_only';
    EXECUTE 'ALTER TABLE finance.ledger_entry ENABLE TRIGGER ledger_entry_append_only';
    EXECUTE 'ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only';
    EXECUTE 'ALTER TABLE privacy.consent_record ENABLE TRIGGER consent_record_append_only';

    RAISE NOTICE 'cleanup alvo: concluido no tenant % (tenant/usuario preservados)', v_tenant;
END
$$;

COMMIT;
