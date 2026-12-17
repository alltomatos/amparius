-- #276 fase 3: guarda reject_self_approval + closed_by sem UPDATE; executar como amparius_app.
\set QUIET on
SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user;
SELECT set_config('app.tenant_id','00000000-0000-7000-8000-0000000000a1',false) \gset
CREATE FUNCTION pg_temp.expect_fail(label text, stmt text, want_state text, want_constraint text DEFAULT NULL) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE st text; cn text;
BEGIN
  BEGIN EXECUTE stmt; RAISE NOTICE 'FAIL % (nao falhou)', label; RETURN;
  EXCEPTION WHEN OTHERS THEN GET STACKED DIAGNOSTICS st = RETURNED_SQLSTATE, cn = CONSTRAINT_NAME;
    IF st = want_state AND (want_constraint IS NULL OR cn = want_constraint) THEN RAISE NOTICE 'PASS % [% %]', label, st, cn;
    ELSE RAISE NOTICE 'FAIL % (obtido % %, esperado % %)', label, st, cn, want_state, want_constraint; END IF;
  END;
END $$;
CREATE FUNCTION pg_temp.decide(label text, n int, decision text, who text, want_hint text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE aid uuid := ('00000000-0000-7000-8000-000000a910'||lpad(n::text,2,'0'))::uuid; got text; msg text;
BEGIN
  BEGIN
    INSERT INTO finance.approval_decision (tenant_id,approval_id,decision,decided_by) VALUES ('00000000-0000-7000-8000-0000000000a1',aid,decision,('00000000-0000-7000-8000-0000000000'||who)::uuid);
    got := 'ACEITA';
  EXCEPTION WHEN OTHERS THEN GET STACKED DIAGNOSTICS got = PG_EXCEPTION_HINT, msg = MESSAGE_TEXT; got := COALESCE(NULLIF(got,''), 'erro '||SQLSTATE||' '||msg);
  END;
  RAISE NOTICE '% % [%]', CASE WHEN got = want_hint THEN 'PASS' ELSE 'FAIL(obtido '||got||')' END, label, got;
END $$;
\echo == online legitimo: terceiro independente aprova e rejeita (regressao: nao pode travar)
SELECT pg_temp.decide('#1 online aprovado por terceiro',1,'approved','f9','ACEITA');
SELECT pg_temp.decide('#2 online legado sem performed_by, rejeitado por terceiro',2,'rejected','f9','ACEITA');
SELECT pg_temp.decide('#3 online performed_by<>requested_by, aprovado por terceiro',3,'approved','f9','ACEITA');
\echo == autoaprovacao individual (so no online aberto e vinculado)
SELECT pg_temp.decide('#1 decisor = requested_by',1,'approved','f1','cash_close_self_approval');
SELECT pg_temp.decide('#3 decisor = performed_by (!= requested_by)',3,'approved','f2','cash_close_self_approval');
SELECT pg_temp.decide('#3 rejeicao pelo performed_by tambem bloqueia',3,'rejected','f2','cash_close_self_approval');
\echo == estado/vinculo invalido bloqueia TODOS (aprovacao e rejeicao), inclusive closed_by igual/diferente/ausente
SELECT pg_temp.decide('#4 fechada c/ performed_by, decisor independente',4,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#5 fechada, closed_by = decisor',5,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#5 fechada, closed_by = decisor, REJEICAO',5,'rejected','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#6 fechada, closed_by diferente do decisor',6,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#7 fechada, closed_by ausente',7,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#7 fechada, closed_by ausente, REJEICAO',7,'rejected','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#8 aberta mas desvinculada do pedido',8,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#9 aberta sem requires_approval',9,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#10 empresa do pedido diverge da do ponto',10,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#11 sessao ausente',11,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#12 ponto legacy (sem empresa)',12,'approved','f9','cash_close_author_indeterminate');
SELECT pg_temp.decide('#13 sujeito do pedido divergente (cash_batch)',13,'approved','f9','cash_close_author_indeterminate');
\echo == demais kinds: regra original por requested_by
SELECT pg_temp.decide('#14 payment_release, solicitante decide',14,'approved','f1','erro P0001 quem solicitou a aprovação não pode decidi-la (segregação de funções)');
SELECT pg_temp.decide('#14 payment_release, terceiro decide',14,'approved','f9','ACEITA');
\echo == sem INSERT quando bloqueado: decisoes gravadas
SELECT right(approval_id::text,2) AS pedido, decision FROM finance.approval_decision ORDER BY approval_id, decided_at;
-- Nota: apos o REVOKE UPDATE (closed_by) abaixo, amparius_app nao tem mais
-- privilegio de UPDATE direto nessa coluna (42501 sempre, antes de qualquer
-- trigger rodar). A UPDATE direta so testa a protecao de escrita unica
-- (trigger de congelamento) para quem ainda tem a coluna gravavel (ex.: o
-- dono, fora deste roteiro); para amparius_app, o caminho valido e sempre
-- a funcao SECURITY DEFINER abaixo, que roda a UPDATE internamente e
-- exercita o MESMO trigger.
\echo == funcao definer set_cash_session_closed_by (para o Go da fase 2) - exercita o trigger de congelamento (movido da 0084)
BEGIN;
UPDATE finance.cash_session SET status='closed', closed_at=statement_timestamp(), expected_amount=0, counted_amount=0, difference_amount=0 WHERE id='00000000-0000-7000-8000-0000005e0003';
SELECT finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000005e0003','00000000-0000-7000-8000-0000000000f2');
SELECT closed_by FROM finance.cash_session WHERE id='00000000-0000-7000-8000-0000005e0003';
COMMIT;
SELECT pg_temp.expect_fail('funcao: 2a escrita recusada (trigger de congelamento)', $$SELECT finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000005e0003','00000000-0000-7000-8000-0000000000f1')$$, '23514', 'cash_session_closed_by_frozen');
SELECT pg_temp.expect_fail('funcao: legado fechado em outra transacao', $$SELECT finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000005e0001','00000000-0000-7000-8000-0000000000f1')$$, '23514', 'cash_session_closed_by_frozen');
SELECT pg_temp.expect_fail('funcao: tenant diferente do contexto', $$SELECT finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a2','00000000-0000-7000-8000-0000005e0003','00000000-0000-7000-8000-0000000000f1')$$, '42501');
\echo == closed_by: REVOKE UPDATE (closed_by)
SELECT has_column_privilege('amparius_app','finance.cash_session','closed_by','UPDATE') AS closed_by_update_amparius_app,
       has_column_privilege('amparius_app','finance.cash_session','status','UPDATE') AS status_update_amparius_app;
DO $$ BEGIN
  BEGIN UPDATE finance.cash_session SET status='closed', closed_at=statement_timestamp(), closed_by='00000000-0000-7000-8000-0000000000f7', expected_amount=0, counted_amount=0, difference_amount=0 WHERE id='00000000-0000-7000-8000-0000005e1015';
        RAISE NOTICE 'FAIL UPDATE closed_by direto aceito';
  EXCEPTION WHEN insufficient_privilege THEN RAISE NOTICE 'PASS UPDATE direto de closed_by recusado (42501): %', SQLERRM; END;
END $$;
BEGIN;
UPDATE finance.cash_session SET status='closed', closed_at=statement_timestamp(), expected_amount=0, counted_amount=0, difference_amount=0 WHERE id='00000000-0000-7000-8000-0000005e1015';
SELECT finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000005e1015','00000000-0000-7000-8000-0000000000f7');
COMMIT;
SELECT closed_by AS closed_by_gravado_pela_funcao_no_fechamento_online FROM finance.cash_session WHERE id='00000000-0000-7000-8000-0000005e1015';
DO $$ BEGIN
  BEGIN PERFORM finance.set_cash_session_closed_by('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000005e1015','00000000-0000-7000-8000-0000000000f9');
        RAISE NOTICE 'FAIL reescrita aceita';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS reescrita apos fechamento recusada (23514)'; END;
END $$;
