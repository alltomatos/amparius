-- Amparius: carga de dados FICTICIOS de demonstracao (hml/local).
--
-- Objetivo: alimentar as telas reais (Financeiro, Party, Caixa) sem mockup.
-- Nenhum dado pessoal real: nomes, documentos e e-mails sao obviamente
-- ficticios ("FICTICIO-...", ".invalid"). Nenhuma senha ou token e criado.
--
-- IDEMPOTENTE: pode rodar N vezes sem duplicar.
--   * tenant/empresa/estabelecimento/usuario: identity.create_onboarding com
--     onboarding_key fixa (replay devolve as mesmas linhas).
--   * demais linhas: id deterministico (md5 do namespace -> uuid) e
--     ON CONFLICT DO NOTHING; pagamentos/movimentos/caixa carregam
--     idempotency_key deterministica (o replay nao dispara o trigger de saldo).
--
-- PAPEL: rodar como amparius_app (NOSUPERUSER NOBYPASSRLS), o mesmo papel de
-- producao. Cada tenant e carregado com app.tenant_id definido, entao TODA
-- escrita passa pela politica RLS (WITH CHECK) e nenhum tenant_id vem do
-- cliente. identity.create_onboarding e SECURITY DEFINER e ja concede a
-- superficie minima de bootstrap.
--
-- Uso local (PowerShell, a partir da raiz do repo):
--   Get-Content -Raw scripts\seed\demo-seed.sql |
--     docker compose exec -T postgres psql -U amparius_app -d amparius -v ON_ERROR_STOP=1
--
-- Uso em hml (CI/CD; DSN apenas por variavel de ambiente, nunca em arquivo):
--   psql "$AMPA_SEED_POSTGRES_DSN" -v ON_ERROR_STOP=1 -f scripts/seed/demo-seed.sql

\set ON_ERROR_STOP on
BEGIN;

-- ---------------------------------------------------------------------------
-- Tenant A: demonstracao principal
-- ---------------------------------------------------------------------------
SELECT tenant_id AS demo_tenant_id, company_id AS demo_company_id,
       establishment_id AS demo_establishment_id, owner_user_id AS demo_owner_id
  FROM identity.create_onboarding(
      'demo-seed/v1:tenant-a',
      'Demo Amparius - Dados Ficticios',
      'DEMO-FICTICIO-TENANT-A',
      'DEMO-FICTICIO-CNPJ-A',
      'Funeraria Demo Ficticia Ltda',
      'funeral',
      'DEMO-FICTICIO-CNPJ-A-EST',
      'Funeraria Demo Ficticia - Matriz',
      'Rua Ficticia de Demonstracao',
      '100',
      'Fortaleza',
      'CE',
      '60000000',
      'demo.owner@amparius.invalid',
      'Proprietario Demo Ficticio'
  )
\gset

SELECT set_config('app.tenant_id', :'demo_tenant_id', false) AS tenant_a_context;

-- Parties (8): pessoas e empresas, documentos invalidos de proposito.
INSERT INTO party.party (id, tenant_id, kind, name, document, status)
SELECT md5('demo-seed/v1:party:' || v.n)::uuid,
       :'demo_tenant_id'::uuid,
       v.kind,
       v.name,
       v.document,
       'active'
  FROM (VALUES
      (1, 'person',  'Cliente Ficticio Aurora Demo',            'FICTICIO-CPF-0001'),
      (2, 'person',  'Cliente Ficticio Benicio Demo',           'FICTICIO-CPF-0002'),
      (3, 'person',  'Cliente Ficticio Cora Demo',              'FICTICIO-CPF-0003'),
      (4, 'company', 'Floricultura Ficticia Girassol Demo',     'FICTICIO-CNPJ-0004'),
      (5, 'company', 'Cemiterio Ficticio Paz Eterna Demo',      'FICTICIO-CNPJ-0005'),
      (6, 'company', 'Fornecedor Ficticio Urna e Cia Demo',     'FICTICIO-CNPJ-0006'),
      (7, 'person',  'Familia Ficticia Sobrenome Demo',         'FICTICIO-CPF-0007'),
      (8, 'person',  'Fornecedor Ficticio Servicos Demo',       'FICTICIO-CPF-0008')
  ) AS v(n, kind, name, document)
ON CONFLICT (id) DO NOTHING;

-- Companheiro de party.person para as partes pessoa fisica.
INSERT INTO party.person (party_id, tenant_id)
SELECT md5('demo-seed/v1:party:' || v.n)::uuid, :'demo_tenant_id'::uuid
  FROM (VALUES (1), (2), (3), (7), (8)) AS v(n)
ON CONFLICT (party_id) DO NOTHING;

-- 30 titulos: paginacao 10/pagina (3+ paginas), 2 sem contraparte,
-- recebiveis e pagaveis, status e vencimentos variados.
INSERT INTO finance.title (
    id, tenant_id, direction, party_id, amount, due_date, status, origin,
    description, idempotency_key
)
SELECT md5('demo-seed/v1:title:' || g)::uuid,
       :'demo_tenant_id'::uuid,
       CASE WHEN g % 3 = 0 THEN 'payable' ELSE 'receivable' END,
       CASE WHEN g IN (4, 17) THEN NULL
            ELSE md5('demo-seed/v1:party:' || ((g % 8) + 1))::uuid END,
       ((50000 + (g * 12347) % 450000)::numeric / 100)::numeric(18,2),
       CASE g % 3
            WHEN 0 THEN CURRENT_DATE - (g * 7)
            WHEN 1 THEN CURRENT_DATE + (g * 3)
            ELSE CURRENT_DATE
       END,
       CASE
            WHEN g % 7 = 0 THEN 'cancelled'
            WHEN g % 5 = 0 THEN 'paid'
            WHEN g % 4 = 0 THEN 'partially_paid'
            ELSE 'open'
       END,
       CASE WHEN g % 3 = 0 THEN 'purchase' ELSE 'sale' END,
       'Titulo ficticio de demonstracao #' || g,
       'demo-seed/v1:title:' || g
  FROM generate_series(1, 30) AS gs(g)
ON CONFLICT (id) DO NOTHING;

-- Parcela unica para os titulos pagos/parcialmente pagos.
INSERT INTO finance.installment (
    id, tenant_id, title_id, number, amount, due_date, status
)
SELECT md5('demo-seed/v1:installment:' || g)::uuid,
       :'demo_tenant_id'::uuid,
       md5('demo-seed/v1:title:' || g)::uuid,
       1,
       t.amount,
       t.due_date,
       CASE WHEN t.status = 'paid' THEN 'paid' ELSE 'partially_paid' END
  FROM finance.title t
  JOIN generate_series(1, 30) AS gs(g)
    ON t.id = md5('demo-seed/v1:title:' || gs.g)::uuid
 WHERE t.status IN ('paid', 'partially_paid')
ON CONFLICT (id) DO NOTHING;

-- Pagamento (integral nos pagos, 40% nos parciais). idempotency_key evita que
-- o replay revalide o saldo contra a parcela ja paga (migration 0037).
INSERT INTO finance.payment (
    id, tenant_id, installment_id, amount, paid_at, method, reference,
    idempotency_key
)
SELECT md5('demo-seed/v1:payment:' || g)::uuid,
       :'demo_tenant_id'::uuid,
       md5('demo-seed/v1:installment:' || g)::uuid,
       CASE WHEN t.status = 'paid' THEN t.amount
            ELSE round(t.amount * 0.40, 2) END,
       now() - (g || ' days')::interval,
       CASE WHEN g % 2 = 0 THEN 'pix' ELSE 'cash' END,
       'Pagamento ficticio #' || g,
       'demo-seed/v1:payment:' || g
  FROM finance.title t
  JOIN generate_series(1, 30) AS gs(g)
    ON t.id = md5('demo-seed/v1:title:' || gs.g)::uuid
 WHERE t.status IN ('paid', 'partially_paid')
ON CONFLICT (id) DO NOTHING;

-- Caixa: 1 sessao aberta e 1 fechada (tela de caixa e a proxima da fila).
INSERT INTO finance.cash_session (
    id, tenant_id, user_id, opened_at, closed_at, opening_amount, status,
    idempotency_key, close_idempotency_key, expected_amount, counted_amount,
    difference_amount, closed_by, close_note
)
VALUES
    (md5('demo-seed/v1:cash-session:open')::uuid, :'demo_tenant_id'::uuid,
     :'demo_owner_id'::uuid, now() - interval '2 hours', NULL, 200.00, 'open',
     'demo-seed/v1:cash-session:open', NULL, NULL, NULL, NULL, NULL, NULL),
    (md5('demo-seed/v1:cash-session:closed')::uuid, :'demo_tenant_id'::uuid,
     NULL, now() - interval '2 days', now() - interval '1 day', 300.00, 'closed',
     'demo-seed/v1:cash-session:closed',
     'demo-seed/v1:cash-session:closed:close',
     800.00, 780.50, -19.50, :'demo_owner_id'::uuid,
     'Fechamento ficticio com quebra de caixa')
ON CONFLICT DO NOTHING;

INSERT INTO finance.cash_movement (
    id, tenant_id, session_id, kind, amount, reason, occurred_at, idempotency_key
)
VALUES
    (md5('demo-seed/v1:cash-movement:1')::uuid, :'demo_tenant_id'::uuid,
     md5('demo-seed/v1:cash-session:open')::uuid, 'in', 150.00,
     'Venda ficticia em dinheiro', now() - interval '90 minutes',
     'demo-seed/v1:cash-movement:1'),
    (md5('demo-seed/v1:cash-movement:2')::uuid, :'demo_tenant_id'::uuid,
     md5('demo-seed/v1:cash-session:open')::uuid, 'out', 40.00,
     'Sangria ficticia para troco', now() - interval '60 minutes',
     'demo-seed/v1:cash-movement:2'),
    (md5('demo-seed/v1:cash-movement:3')::uuid, :'demo_tenant_id'::uuid,
     md5('demo-seed/v1:cash-session:closed')::uuid, 'in', 500.00,
     'Recebimento ficticio da sessao fechada', now() - interval '30 hours',
     'demo-seed/v1:cash-movement:3')
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- Tenant B: isolamento (nomes e documento distintos)
-- ---------------------------------------------------------------------------
SELECT tenant_id AS iso_tenant_id, company_id AS iso_company_id,
       establishment_id AS iso_establishment_id, owner_user_id AS iso_owner_id
  FROM identity.create_onboarding(
      'demo-seed/v1:tenant-b',
      'Isolamento Amparius - Dados Ficticios',
      'DEMO-FICTICIO-TENANT-B',
      'DEMO-FICTICIO-CNPJ-B',
      'Empresa Isolamento Ficticia Ltda',
      'cemetery',
      'DEMO-FICTICIO-CNPJ-B-EST',
      'Empresa Isolamento Ficticia - Matriz',
      'Avenida Ficticia do Isolamento',
      '200',
      'Fortaleza',
      'CE',
      '60000001',
      'isolamento.owner@amparius.invalid',
      'Proprietario Isolamento Ficticio'
  )
\gset

SELECT set_config('app.tenant_id', :'iso_tenant_id', false) AS tenant_b_context;

INSERT INTO party.party (id, tenant_id, kind, name, document, status)
VALUES
    (md5('demo-seed/v1:iso-party:1')::uuid, :'iso_tenant_id'::uuid, 'company',
     'Empresa Isolamento Ficticia', 'FICTICIO-CNPJ-ISO-0001', 'active')
ON CONFLICT (id) DO NOTHING;

INSERT INTO finance.title (
    id, tenant_id, direction, party_id, amount, due_date, status, origin,
    description, idempotency_key
)
VALUES
    (md5('demo-seed/v1:iso-title:1')::uuid, :'iso_tenant_id'::uuid, 'receivable',
     md5('demo-seed/v1:iso-party:1')::uuid, 1234.56, CURRENT_DATE + 5, 'open',
     'sale', 'Titulo ficticio do tenant de isolamento #1',
     'demo-seed/v1:iso-title:1'),
    (md5('demo-seed/v1:iso-title:2')::uuid, :'iso_tenant_id'::uuid, 'payable',
     NULL, 987.65, CURRENT_DATE - 5, 'open', 'purchase',
     'Titulo ficticio do tenant de isolamento #2 (sem contraparte)',
     'demo-seed/v1:iso-title:2')
ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------------------
-- Resumo (contagens sob RLS por tenant)
-- ---------------------------------------------------------------------------
SELECT set_config('app.tenant_id', :'demo_tenant_id', false);

SELECT 'demo' AS tenant,
       (SELECT count(*) FROM party.party) AS parties,
       (SELECT count(*) FROM finance.title) AS titles,
       (SELECT count(*) FROM finance.installment) AS installments,
       (SELECT count(*) FROM finance.payment) AS payments,
       (SELECT count(*) FROM finance.cash_session) AS cash_sessions,
       (SELECT count(*) FROM finance.cash_movement) AS cash_movements;

SELECT set_config('app.tenant_id', :'iso_tenant_id', false);

SELECT 'isolamento' AS tenant,
       (SELECT count(*) FROM party.party) AS parties,
       (SELECT count(*) FROM finance.title) AS titles;

SELECT set_config('app.tenant_id', :'demo_tenant_id', false);

COMMIT;
