-- #276 fase 1: testes como amparius_app (NOSUPERUSER NOBYPASSRLS), apos 0084/0085.
\set ON_ERROR_STOP on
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
CREATE FUNCTION pg_temp.expect_ok(label text, stmt text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN EXECUTE stmt; RAISE NOTICE 'PASS %', label;
EXCEPTION WHEN OTHERS THEN RAISE NOTICE 'FAIL % (%: %)', label, SQLSTATE, SQLERRM; END $$;

\echo == RLS vigente de cash_point e so por tenant (3 pontos do T1 visiveis, nenhum do T2)
SELECT count(*) AS pontos_visiveis_sem_company_ctx FROM finance.cash_point;

\echo == tolerancia: niveis tenant/empresa/ponto coexistem (D2)
SELECT pg_temp.expect_ok('tenant session', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from) VALUES ('00000000-0000-7000-8000-0000000000a1','session',10,'2026-01-01')$$);
SELECT pg_temp.expect_ok('empresa A session', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',20,'2026-01-01','00000000-0000-7000-8000-00000000c0a1')$$);
SELECT pg_temp.expect_ok('empresa B session (outra empresa, mesma vigencia)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',25,'2026-01-01','00000000-0000-7000-8000-00000000c0b1')$$);
SELECT pg_temp.expect_ok('ponto A session (empresa A)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',30,'2026-01-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a9')$$);
SELECT pg_temp.expect_ok('empresa A batch', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','batch',40,'2026-01-01','00000000-0000-7000-8000-00000000c0a1')$$);

\echo == EXCLUDE: sobreposicao no MESMO nivel e recusada (23P01), inclusive bordas inclusivas
SELECT pg_temp.expect_fail('tenant sobreposto', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from) VALUES ('00000000-0000-7000-8000-0000000000a1','session',11,'2026-06-01')$$, '23P01', 'cash_tolerance_no_overlap');
SELECT pg_temp.expect_fail('empresa A sobreposta', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',21,'2026-06-01','00000000-0000-7000-8000-00000000c0a1')$$, '23P01', 'cash_tolerance_no_overlap');
SELECT pg_temp.expect_fail('ponto A sobreposto', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',31,'2026-06-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a9')$$, '23P01', 'cash_tolerance_no_overlap');
-- borda: encerra a linha do ponto A em 2026-12-31 (UPDATE por coluna permitido) e a seguinte comeca em 2027-01-01
SELECT pg_temp.expect_ok('encerra ponto A em 2026-12-31', $$UPDATE finance.cash_tolerance SET valid_to='2026-12-31', version=version+1, updated_at=now() WHERE point_id='00000000-0000-7000-8000-0000000000a9'$$);
SELECT pg_temp.expect_fail('borda: nova linha comeca NO ultimo dia (31/12) -> sobrepoe', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',32,'2026-12-31','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a9')$$, '23P01');
SELECT pg_temp.expect_ok('borda: nova linha comeca no dia seguinte (01/01/2027)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',33,'2027-01-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a9')$$);

\echo == coerencia ponto x empresa / CHECKs / FKs por tenant
SELECT pg_temp.expect_fail('ponto A com empresa B', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-7000-8000-00000000c0b1','00000000-0000-7000-8000-0000000000a9')$$, '23514', 'cash_tolerance_point_company_ck');
SELECT pg_temp.expect_fail('ponto legacy (sem empresa) recusado', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000e9')$$, '23514', 'cash_tolerance_point_company_ck');
SELECT pg_temp.expect_fail('ponto inexistente / de outro tenant (T2)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000c9')$$, '23503');
SELECT pg_temp.expect_fail('empresa de outro tenant (FK composta)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-7000-8000-00000000c0c2')$$, '23503', 'cash_tolerance_tenant_company_fk');
SELECT pg_temp.expect_fail('lote com ponto (CHECK de nivel)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','batch',1,'2030-01-01','00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a9')$$, '23514', 'cash_tolerance_level_ck');
SELECT pg_temp.expect_fail('ponto sem empresa (trigger de coerencia antes do CHECK)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,point_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-7000-8000-0000000000a9')$$, '23514', 'cash_tolerance_point_company_ck');
SELECT pg_temp.expect_fail('UUID zero (sentinela) como empresa', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from,company_id) VALUES ('00000000-0000-7000-8000-0000000000a1','session',1,'2030-01-01','00000000-0000-0000-0000-000000000000')$$, '23514', 'cash_tolerance_sentinel_ck');
SELECT pg_temp.expect_fail('tenant != contexto (RLS WITH CHECK)', $$INSERT INTO finance.cash_tolerance (tenant_id,scope,amount,valid_from) VALUES ('00000000-0000-7000-8000-0000000000a2','session',1,'2030-01-01')$$, '42501');

\echo == grants: UPDATE em cash_tolerance so por coluna (D4.3)
SELECT pg_temp.expect_fail('UPDATE amount recusado', $$UPDATE finance.cash_tolerance SET amount=999$$, '42501');
SELECT pg_temp.expect_fail('UPDATE company_id recusado', $$UPDATE finance.cash_tolerance SET company_id=NULL$$, '42501');
SELECT has_column_privilege('amparius_app','finance.cash_tolerance','amount','UPDATE') AS amount_upd,
       has_column_privilege('amparius_app','finance.cash_tolerance','valid_to','UPDATE') AS valid_to_upd,
       has_column_privilege('amparius_app','finance.cash_session','closed_by','UPDATE') AS closed_by_upd_fase1;

\echo == closed_by: protecao de escrita unica ADIADA para a fase 3 (0086 pending) - grava como hoje
SELECT pg_temp.expect_ok('online: fecha + grava closed_by no mesmo UPDATE (fase 1, sem trigger)', $$UPDATE finance.cash_session SET status='closed', closed_at=statement_timestamp(), closed_by='00000000-0000-7000-8000-0000000000f1', expected_amount=0, counted_amount=0, difference_amount=0 WHERE id='00000000-0000-7000-8000-0000005e0002'$$);
SELECT pg_temp.expect_ok('fase 1: closed_by ainda reescrevivel (protecao so na fase 3)', $$UPDATE finance.cash_session SET closed_by='00000000-0000-7000-8000-0000000000f2' WHERE id='00000000-0000-7000-8000-0000005e0002'$$);
SELECT has_column_privilege('amparius_app','finance.cash_session','closed_by','UPDATE') AS closed_by_upd_fase1;

\echo == snapshots e performed_by (P2: dominio completo, linhas reais)
SELECT pg_temp.expect_ok('session snapshot valido: zero explicito com nivel configurado', $$UPDATE finance.cash_session SET tolerance_applied_cents=0, tolerance_applied_level='company' WHERE id='00000000-0000-7000-8000-0000005e0002'$$);
SELECT pg_temp.expect_ok('session snapshot valido: positivo com nivel configurado', $$UPDATE finance.cash_session SET tolerance_applied_cents=2000, tolerance_applied_level='company' WHERE id='00000000-0000-7000-8000-0000005e0002'$$);
SELECT pg_temp.expect_ok('session snapshot valido: zero por ausencia (none)', $$UPDATE finance.cash_session SET tolerance_applied_cents=0, tolerance_applied_level='none' WHERE id='00000000-0000-7000-8000-0000005e0003'$$);
SELECT pg_temp.expect_fail('snapshot nivel invalido', $$UPDATE finance.cash_session SET tolerance_applied_cents=1, tolerance_applied_level='xyz' WHERE id='00000000-0000-7000-8000-0000005e0002'$$, '23514', 'cash_session_tolerance_applied_ck');
SELECT pg_temp.expect_fail('snapshot cents sem nivel', $$UPDATE finance.cash_session SET tolerance_applied_cents=5, tolerance_applied_level=NULL WHERE id='00000000-0000-7000-8000-0000005e0001'$$, '23514', 'cash_session_tolerance_applied_ck');
SELECT pg_temp.expect_fail('snapshot cents negativo', $$UPDATE finance.cash_session SET tolerance_applied_cents=-1, tolerance_applied_level='none' WHERE id='00000000-0000-7000-8000-0000005e0001'$$, '23514', 'cash_session_tolerance_applied_ck');
SELECT pg_temp.expect_fail('none com valor positivo (P2: ausencia de regra = zero)', $$UPDATE finance.cash_session SET tolerance_applied_cents=10, tolerance_applied_level='none' WHERE id='00000000-0000-7000-8000-0000005e0001'$$, '23514', 'cash_session_tolerance_applied_ck');
SELECT pg_temp.expect_ok('approval com performed_by + snapshot', $$INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by,tolerance_applied_cents,tolerance_applied_level) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','cash_close','cash_session','00000000-0000-7000-8000-0000005e0002',5,10,5,-5,'cash_difference','00000000-0000-7000-8000-0000000000f1','k-p1','00000000-0000-7000-8000-0000000000f1',300,'point')$$);
SELECT pg_temp.expect_ok('approval legado (performed_by/snapshot NULL)', $$INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','cash_close','cash_session','00000000-0000-7000-8000-0000005e0001',5,10,5,-5,'cash_difference','00000000-0000-7000-8000-0000000000f1','k-p2')$$);
SELECT pg_temp.expect_fail('approval segue append-only (UPDATE performed_by)', $$UPDATE finance.approval SET performed_by=NULL$$, '42501');
SELECT pg_temp.expect_fail('ponto proibido em pedido kind=cash_batch (P2)', $$INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,tolerance_applied_cents,tolerance_applied_level) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','cash_batch','cash_batch','00000000-0000-7000-8000-0000005e0001',5,10,5,-5,'cash_difference','00000000-0000-7000-8000-0000000000f1','k-p3',50,'point')$$, '23514', 'approval_tolerance_applied_ck');
SELECT pg_temp.expect_ok('cash_batch snapshot valido: zero por ausencia (linha real)', $$INSERT INTO finance.cash_batch (tenant_id,company_id,status,idempotency_key,tolerance_applied_cents,tolerance_applied_level) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','draft','k-cb1',0,'none')$$);
SELECT pg_temp.expect_fail('cash_batch: nivel point proibido na tabela (P2)', $$INSERT INTO finance.cash_batch (tenant_id,company_id,status,idempotency_key,tolerance_applied_cents,tolerance_applied_level) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','draft','k-cb2',50,'point')$$, '23514', 'cash_batch_tolerance_applied_ck');
SELECT pg_temp.expect_fail('cash_batch: none com valor positivo (P2)', $$INSERT INTO finance.cash_batch (tenant_id,company_id,status,idempotency_key,tolerance_applied_cents,tolerance_applied_level) VALUES ('00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','draft','k-cb3',50,'none')$$, '23514', 'cash_batch_tolerance_applied_ck');
\echo == fim fase 1
