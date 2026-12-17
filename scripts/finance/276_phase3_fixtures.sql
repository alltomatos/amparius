-- #276 fase 3: cenarios de decisao (executar como dono no banco clonado, apos 276_fixtures.sql).
-- Prefixos: sessao 5e1x, pedido a91x. Usuarios: U1=f1 (solicitante), U2=f2 (executor), U9=f9 (aprovador independente).
CREATE FUNCTION pg_temp.mk(n int, sess_status text, linked boolean, appr_company uuid, perf uuid, closed_by uuid, sess_requires boolean DEFAULT true, point uuid DEFAULT '00000000-0000-7000-8000-0000000000a9') RETURNS void LANGUAGE plpgsql AS $$
DECLARE t uuid := '00000000-0000-7000-8000-0000000000a1'; sid uuid := ('00000000-0000-7000-8000-0000005e10'||lpad(n::text,2,'0'))::uuid; aid uuid := ('00000000-0000-7000-8000-000000a910'||lpad(n::text,2,'0'))::uuid;
BEGIN
  INSERT INTO finance.approval (id,tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by)
  VALUES (aid,t,appr_company,'cash_close','cash_session',sid,5,10,5,-5,'cash_difference','00000000-0000-7000-8000-0000000000f1','k3-'||n,perf);
  IF sess_status='open' THEN
    INSERT INTO finance.cash_session (id,tenant_id,point_id,opening_amount,status,requires_approval,approval_id)
    VALUES (sid,t,point,0,'open',sess_requires,CASE WHEN linked THEN aid END);
  ELSIF sess_status='closed' THEN
    INSERT INTO finance.cash_session (id,tenant_id,point_id,opening_amount,status,closed_at,expected_amount,counted_amount,difference_amount,closed_by,requires_approval,approval_id)
    VALUES (sid,t,point,0,'closed',now(),10,5,-5,closed_by,true,CASE WHEN linked THEN aid END);
  END IF;  -- 'none' = sessao ausente
END $$;
-- 1..2 online legitimo (aprovar e rejeitar por terceiro); 3 online com performed_by <> requested_by
SELECT pg_temp.mk(1,'open',true,'00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000f1',NULL);
SELECT pg_temp.mk(2,'open',true,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL);          -- legado sem performed_by, mas vinculado/aberto
SELECT pg_temp.mk(3,'open',true,'00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000f2',NULL);
-- 4 sessao fechada (performed_by preenchido); 5 fechada closed_by = decisor; 6 fechada closed_by diferente; 7 fechada closed_by ausente
SELECT pg_temp.mk(4,'closed',true,'00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000f1','00000000-0000-7000-8000-0000000000f1');
SELECT pg_temp.mk(5,'closed',true,'00000000-0000-7000-8000-00000000c0a1',NULL,'00000000-0000-7000-8000-0000000000f9');
SELECT pg_temp.mk(6,'closed',true,'00000000-0000-7000-8000-00000000c0a1',NULL,'00000000-0000-7000-8000-0000000000f2');
SELECT pg_temp.mk(7,'closed',true,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL);
-- 8 aberta mas desvinculada; 9 aberta sem requires_approval; 10 empresa do pedido (B) diverge do ponto (A); 11 sessao ausente; 12 ponto legacy (empresa NULL)
SELECT pg_temp.mk(8,'open',false,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL);
SELECT pg_temp.mk(9,'open',true,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL,false);
SELECT pg_temp.mk(10,'open',true,'00000000-0000-7000-8000-00000000c0b1',NULL,NULL);
SELECT pg_temp.mk(11,'none',false,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL);
SELECT pg_temp.mk(12,'open',true,'00000000-0000-7000-8000-00000000c0a1',NULL,NULL,true,'00000000-0000-7000-8000-0000000000e9');
-- 13 sujeito divergente (cash_close apontando para cash_batch); 14 payment_release (regra original por requested_by)
INSERT INTO finance.approval (id,tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by)
VALUES ('00000000-0000-7000-8000-000000a91013','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','cash_close','cash_batch','00000000-0000-7000-8000-0000005e1001',5,10,5,-5,'cash_difference','00000000-0000-7000-8000-0000000000f1','k3-13',NULL);
INSERT INTO finance.approval (id,tenant_id,company_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
VALUES ('00000000-0000-7000-8000-000000a91014','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','payment_release','installment','00000000-0000-7000-8000-0000005e1014',50,'above_threshold','00000000-0000-7000-8000-0000000000f1','k3-14');
-- 15: sessao aberta usada por usuario real para o teste de closed_by pos-REVOKE
INSERT INTO finance.cash_session (id,tenant_id,point_id,opening_amount,status,user_id) VALUES ('00000000-0000-7000-8000-0000005e1015','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000000000a9',0,'open','00000000-0000-7000-8000-0000000000f7');
