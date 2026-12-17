-- #276 fase 1: fixtures de teste (executar como dono, em Postgres DESCARTAVEL).
-- Dois tenants; T1 com empresas A e B; ponto por empresa e ponto legacy.
INSERT INTO identity.tenant (id,name,document,regime,status) VALUES
 ('00000000-0000-7000-8000-0000000000a1','T1','11111111000101','simples','active'),
 ('00000000-0000-7000-8000-0000000000a2','T2','22222222000102','simples','active');
INSERT INTO identity.company (id,tenant_id,document,name,kind,status) VALUES
 ('00000000-0000-7000-8000-00000000c0a1','00000000-0000-7000-8000-0000000000a1','11111111000101','Empresa A','matriz','active'),
 ('00000000-0000-7000-8000-00000000c0b1','00000000-0000-7000-8000-0000000000a1','11111111000202','Empresa B','filial','active'),
 ('00000000-0000-7000-8000-00000000c0c2','00000000-0000-7000-8000-0000000000a2','22222222000102','Empresa C','matriz','active');
INSERT INTO finance.cash_point (id,tenant_id,company_id,code,name,status) VALUES
 ('00000000-0000-7000-8000-0000000000a9','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0a1','pa','Ponto A','active'),
 ('00000000-0000-7000-8000-0000000000b9','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-00000000c0b1','pb','Ponto B','active'),
 ('00000000-0000-7000-8000-0000000000c9','00000000-0000-7000-8000-0000000000a2','00000000-0000-7000-8000-00000000c0c2','pc','Ponto C','active'),
 ('00000000-0000-7000-8000-0000000000e9','00000000-0000-7000-8000-0000000000a1',NULL,'legacy','Legacy','active');
-- Sessao legada fechada em transacao anterior, sem closed_by (sem procedencia).
INSERT INTO finance.cash_session (id,tenant_id,point_id,opening_amount,status,opened_at,closed_at,expected_amount,counted_amount,difference_amount)
VALUES ('00000000-0000-7000-8000-0000005e0001','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000000000a9',0,'closed',now()-interval '2 day',now()-interval '1 day',0,0,0);
-- Sessoes abertas para os testes do closed_by (uma por usuario: indice parcial).
INSERT INTO finance.cash_session (id,tenant_id,point_id,opening_amount,status,user_id) VALUES
 ('00000000-0000-7000-8000-0000005e0002','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000000000a9',0,'open','00000000-0000-7000-8000-0000000000f1'),
 ('00000000-0000-7000-8000-0000005e0003','00000000-0000-7000-8000-0000000000a1','00000000-0000-7000-8000-0000000000b9',0,'open','00000000-0000-7000-8000-0000000000f2');
