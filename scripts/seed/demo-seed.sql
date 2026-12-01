-- Amparius: carga de dados FICTICIOS de demonstracao.
--
-- Dois modos:
--   1) MODO ALVO (hml): -v target_owner_email='<email>' carrega os dados
--      ficticios NO TENANT QUE O LOGIN JA USA, sem criar tenant/empresa/
--      usuario e sem tocar no status do dono. E o modo que o CI/CD roda.
--      Neste modo NAO se cria sessao de caixa aberta (nem os movimentos dela):
--      a sessao aberta do usuario alvo, se existir, fica intacta e o Ronaldo
--      continua podendo abrir o caixa de verdade.
--   2) TENANTS DEMO A/B (prova de isolamento): -v include_demo_tenants=1.
--      Padrao: 0 quando target_owner_email e informado; obrigatorio explicito
--      quando o alvo nao e informado. Os tenants demo mantem as duas sessoes
--      de caixa (aberta e fechada) porque o usuario deles nunca tem sessao.
--
-- Nenhum dado pessoal real: nomes/documentos sao obviamente ficticios
-- ("FICTICIO-...", ".invalid"). Nenhuma senha ou token e criado.
--
-- IDEMPOTENTE: identity.create_onboarding com onboarding_key fixa para A/B e
-- ids determinísticos POR TENANT (md5('demo-seed/v1:' || tenant_id || ...))
-- com ON CONFLICT DO NOTHING. Pagamentos/movimentos/caixa levam
-- idempotency_key deterministica (o replay nao dispara o trigger de saldo).
--
-- PAPEL: amparius_app (NOSUPERUSER NOBYPASSRLS). O tenant do modo alvo e
-- resolvido por identity.resolve_login_candidates(email) — SECURITY DEFINER
-- com GRANT EXECUTE para amparius_app (migracao 0041) — e cada escrita roda
-- com app.tenant_id definido, entao a RLS (WITH CHECK) e exercitada e nenhum
-- tenant_id vem do cliente.
--
-- Uso local (PowerShell, na raiz do repo):
--   Get-Content -Raw scripts\seed\demo-seed.sql |
--     docker compose exec -T postgres psql -U amparius_app -d amparius -v ON_ERROR_STOP=1 `
--       -v target_owner_email='<email>'
--
-- Uso em hml (CI/CD; DSN apenas por variavel de ambiente):
--   psql "$AMPA_SEED_POSTGRES_DSN" -v ON_ERROR_STOP=1 \
--     -v target_owner_email="$AMPA_SEED_TARGET_EMAIL" \
--     -f scripts/seed/demo-seed.sql

\set ON_ERROR_STOP on

\if :{?include_demo_tenants}
\else
    \if :{?target_owner_email}
        \set include_demo_tenants 0
    \else
        DO $$ BEGIN RAISE EXCEPTION 'include_demo_tenants obrigatorio: informe 1 (tenants demo A/B) ou 0'; END $$;
    \endif
\endif

BEGIN;

CREATE TEMP TABLE _demo_tenants (
    tenant_id uuid PRIMARY KEY,
    user_id   uuid,
    label     text NOT NULL,
    profile   text NOT NULL CHECK (profile IN ('full', 'iso')),
    cash_open boolean NOT NULL
) ON COMMIT DROP;

\if :{?target_owner_email}

-- Resolucao do tenant alvo pelo e-mail do login existente.
CREATE TEMP TABLE _demo_target ON COMMIT DROP AS
SELECT tenant_id, user_id
  FROM identity.resolve_login_candidates(:'target_owner_email');

DO $$
DECLARE
    v_count   int;
    v_tenants text;
BEGIN
    SELECT count(*) INTO v_count FROM _demo_target;
    IF v_count = 0 THEN
        RAISE EXCEPTION 'target_owner_email nao corresponde a nenhum usuario';
    END IF;
    IF v_count > 1 THEN
        SELECT string_agg(DISTINCT tenant_id::text, ', ') INTO v_tenants FROM _demo_target;
        RAISE EXCEPTION 'target_owner_email ambiguo em % tenants: %', v_count, v_tenants;
    END IF;
END
$$;

INSERT INTO _demo_tenants (tenant_id, user_id, label, profile, cash_open)
SELECT tenant_id, user_id, 'alvo', 'full', false FROM _demo_target;

\endif

\if :include_demo_tenants

-- Tenant A: demonstracao completa (prova de isolamento/telas).
SELECT tenant_id AS demo_tenant_id, owner_user_id AS demo_owner_id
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

INSERT INTO _demo_tenants (tenant_id, user_id, label, profile, cash_open)
VALUES (:'demo_tenant_id'::uuid, :'demo_owner_id'::uuid, 'demo-a', 'full', true);

-- Tenant B: minimo, nomes distintos, apenas para provar isolamento.
SELECT tenant_id AS iso_tenant_id, owner_user_id AS iso_owner_id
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

INSERT INTO _demo_tenants (tenant_id, user_id, label, profile, cash_open)
VALUES (:'iso_tenant_id'::uuid, :'iso_owner_id'::uuid, 'isolamento', 'iso', false);

\endif

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM _demo_tenants) THEN
        RAISE EXCEPTION 'nada a semear: informe target_owner_email ou include_demo_tenants=1';
    END IF;
END
$$;

-- ---------------------------------------------------------------------------
-- Carga por tenant (cada escrita com app.tenant_id do proprio tenant)
-- ---------------------------------------------------------------------------
DO $$
DECLARE
    r           record;
    v_today     date := (now() AT TIME ZONE 'America/Sao_Paulo')::date;
    i_parties   bigint := 0;
    i_persons   bigint := 0;
    i_titles    bigint := 0;
    i_install   bigint := 0;
    i_payments  bigint := 0;
    i_sessions  bigint := 0;
    i_movements bigint := 0;
    i_tmp       bigint := 0;
BEGIN
    FOR r IN SELECT tenant_id, user_id, label, profile, cash_open
               FROM _demo_tenants
              ORDER BY label
    LOOP
        PERFORM set_config('app.tenant_id', r.tenant_id::text, true);
        i_parties := 0; i_persons := 0; i_titles := 0; i_install := 0;
        i_payments := 0; i_sessions := 0; i_movements := 0;

        IF r.profile = 'full' THEN
            -- Parties: 8, pessoas e empresas, documentos invalidos.
            INSERT INTO party.party (id, tenant_id, kind, name, document, status)
            SELECT md5('demo-seed/v1:' || r.tenant_id::text || ':party:' || v.n)::uuid,
                   r.tenant_id, v.kind, v.name, v.document, 'active'
              FROM (VALUES
                  (1, 'person',  'Cliente Ficticio Aurora Demo',        'FICTICIO-CPF-0001'),
                  (2, 'person',  'Cliente Ficticio Benicio Demo',       'FICTICIO-CPF-0002'),
                  (3, 'person',  'Cliente Ficticio Cora Demo',          'FICTICIO-CPF-0003'),
                  (4, 'company', 'Floricultura Ficticia Girassol Demo', 'FICTICIO-CNPJ-0004'),
                  (5, 'company', 'Cemiterio Ficticio Paz Eterna Demo',  'FICTICIO-CNPJ-0005'),
                  (6, 'company', 'Fornecedor Ficticio Urna e Cia Demo', 'FICTICIO-CNPJ-0006'),
                  (7, 'person',  'Familia Ficticia Sobrenome Demo',     'FICTICIO-CPF-0007'),
                  (8, 'person',  'Fornecedor Ficticio Servicos Demo',   'FICTICIO-CPF-0008')
              ) AS v(n, kind, name, document)
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_parties = ROW_COUNT;

            INSERT INTO party.person (party_id, tenant_id)
            SELECT md5('demo-seed/v1:' || r.tenant_id::text || ':party:' || v.n)::uuid,
                   r.tenant_id
              FROM (VALUES (1), (2), (3), (7), (8)) AS v(n)
            ON CONFLICT (party_id) DO NOTHING;
            GET DIAGNOSTICS i_persons = ROW_COUNT;

            -- 30 titulos: paginacao 10/pagina, 2 sem contraparte, status e
            -- vencimentos variados. O "hoje" e o dia de America/Sao_Paulo,
            -- nao o dia UTC do servidor. created_at/updated_at acompanham o
            -- pagamento para que paid_at >= created_at sempre.
            INSERT INTO finance.title (
                id, tenant_id, direction, party_id, amount, due_date, status,
                origin, description, idempotency_key, created_at, updated_at
            )
            SELECT md5('demo-seed/v1:' || r.tenant_id::text || ':title:' || gs.g)::uuid,
                   r.tenant_id,
                   CASE WHEN gs.g % 3 = 0 THEN 'payable' ELSE 'receivable' END,
                   CASE WHEN gs.g IN (4, 17) THEN NULL
                        ELSE md5('demo-seed/v1:' || r.tenant_id::text || ':party:' ||
                                 ((gs.g % 8) + 1))::uuid END,
                   ((50000 + (gs.g * 12347) % 450000)::numeric / 100)::numeric(18,2),
                   CASE gs.g % 3
                        WHEN 0 THEN v_today - (gs.g * 7)
                        WHEN 1 THEN v_today + (gs.g * 3)
                        ELSE v_today
                   END,
                   CASE
                        WHEN gs.g % 7 = 0 THEN 'cancelled'
                        WHEN gs.g % 5 = 0 THEN 'paid'
                        WHEN gs.g % 4 = 0 THEN 'partially_paid'
                        ELSE 'open'
                   END,
                   CASE WHEN gs.g % 3 = 0 THEN 'purchase' ELSE 'sale' END,
                   'Titulo ficticio de demonstracao #' || gs.g,
                   'demo-seed/v1:' || r.tenant_id::text || ':title:' || gs.g,
                   CASE WHEN gs.g % 7 <> 0 AND (gs.g % 5 = 0 OR gs.g % 4 = 0)
                        THEN now() - (gs.g || ' days')::interval - interval '1 hour'
                        ELSE now() - interval '1 hour' END,
                   CASE WHEN gs.g % 7 <> 0 AND (gs.g % 5 = 0 OR gs.g % 4 = 0)
                        THEN now() - (gs.g || ' days')::interval - interval '1 hour'
                        ELSE now() - interval '1 hour' END
              FROM generate_series(1, 30) AS gs(g)
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_titles = ROW_COUNT;

            -- Parcela unica dos titulos pagos/parcialmente pagos.
            INSERT INTO finance.installment (
                id, tenant_id, title_id, number, amount, due_date, status,
                created_at, updated_at
            )
            SELECT md5('demo-seed/v1:' || r.tenant_id::text || ':installment:' || gs.g)::uuid,
                   r.tenant_id,
                   md5('demo-seed/v1:' || r.tenant_id::text || ':title:' || gs.g)::uuid,
                   1,
                   ((50000 + (gs.g * 12347) % 450000)::numeric / 100)::numeric(18,2),
                   CASE gs.g % 3
                        WHEN 0 THEN v_today - (gs.g * 7)
                        WHEN 1 THEN v_today + (gs.g * 3)
                        ELSE v_today
                   END,
                   CASE WHEN gs.g % 5 = 0 THEN 'paid' ELSE 'partially_paid' END,
                   now() - (gs.g || ' days')::interval - interval '1 hour',
                   now() - (gs.g || ' days')::interval - interval '1 hour'
              FROM generate_series(1, 30) AS gs(g)
             WHERE gs.g % 7 <> 0 AND (gs.g % 5 = 0 OR gs.g % 4 = 0)
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_install = ROW_COUNT;

            -- Pagamento integral nos pagos, 40% nos parciais.
            INSERT INTO finance.payment (
                id, tenant_id, installment_id, amount, paid_at, method,
                reference, idempotency_key, created_at
            )
            SELECT md5('demo-seed/v1:' || r.tenant_id::text || ':payment:' || gs.g)::uuid,
                   r.tenant_id,
                   md5('demo-seed/v1:' || r.tenant_id::text || ':installment:' || gs.g)::uuid,
                   CASE WHEN gs.g % 5 = 0
                        THEN ((50000 + (gs.g * 12347) % 450000)::numeric / 100)::numeric(18,2)
                        ELSE round((((50000 + (gs.g * 12347) % 450000)::numeric / 100)
                                    * 0.40)::numeric, 2) END,
                   now() - (gs.g || ' days')::interval,
                   CASE WHEN gs.g % 2 = 0 THEN 'pix' ELSE 'cash' END,
                   'Pagamento ficticio #' || gs.g,
                   'demo-seed/v1:' || r.tenant_id::text || ':payment:' || gs.g,
                   now() - (gs.g || ' days')::interval
              FROM generate_series(1, 30) AS gs(g)
             WHERE gs.g % 7 <> 0 AND (gs.g % 5 = 0 OR gs.g % 4 = 0)
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_payments = ROW_COUNT;

            -- Caixa: a sessao ABERTA so existe nos tenants demo (usuario
            -- proprio). No modo alvo ela nao e criada para nao bloquear o
            -- caixa real do usuario.
            IF r.cash_open THEN
                INSERT INTO finance.cash_session (
                    id, tenant_id, user_id, opened_at, closed_at,
                    opening_amount, status, idempotency_key,
                    close_idempotency_key, expected_amount, counted_amount,
                    difference_amount, closed_by, close_note
                )
                VALUES
                    (md5('demo-seed/v1:' || r.tenant_id::text || ':cash-session:open')::uuid,
                     r.tenant_id, r.user_id, now() - interval '2 hours', NULL,
                     200.00, 'open',
                     'demo-seed/v1:' || r.tenant_id::text || ':cash-session:open',
                     NULL, NULL, NULL, NULL, NULL, NULL)
                ON CONFLICT DO NOTHING;
                GET DIAGNOSTICS i_sessions = ROW_COUNT;

                INSERT INTO finance.cash_movement (
                    id, tenant_id, session_id, kind, amount, reason,
                    occurred_at, idempotency_key
                )
                VALUES
                    (md5('demo-seed/v1:' || r.tenant_id::text || ':cash-movement:1')::uuid,
                     r.tenant_id,
                     md5('demo-seed/v1:' || r.tenant_id::text || ':cash-session:open')::uuid,
                     'in', 150.00, 'Venda ficticia em dinheiro',
                     now() - interval '90 minutes',
                     'demo-seed/v1:' || r.tenant_id::text || ':cash-movement:1'),
                    (md5('demo-seed/v1:' || r.tenant_id::text || ':cash-movement:2')::uuid,
                     r.tenant_id,
                     md5('demo-seed/v1:' || r.tenant_id::text || ':cash-session:open')::uuid,
                     'out', 40.00, 'Sangria ficticia para troco',
                     now() - interval '60 minutes',
                     'demo-seed/v1:' || r.tenant_id::text || ':cash-movement:2')
                ON CONFLICT DO NOTHING;
                GET DIAGNOSTICS i_movements = ROW_COUNT;
            END IF;

            INSERT INTO finance.cash_session (
                id, tenant_id, user_id, opened_at, closed_at, opening_amount,
                status, idempotency_key, close_idempotency_key, expected_amount,
                counted_amount, difference_amount, closed_by, close_note
            )
            VALUES
                (md5('demo-seed/v1:' || r.tenant_id::text || ':cash-session:closed')::uuid,
                 r.tenant_id, NULL, now() - interval '2 days',
                 now() - interval '1 day', 300.00, 'closed',
                 'demo-seed/v1:' || r.tenant_id::text || ':cash-session:closed',
                 'demo-seed/v1:' || r.tenant_id::text || ':cash-session:closed:close',
                 800.00, 780.50, -19.50, r.user_id,
                 'Fechamento ficticio com quebra de caixa')
            ON CONFLICT DO NOTHING;
            GET DIAGNOSTICS i_tmp = ROW_COUNT;
            i_sessions := i_sessions + i_tmp;

            INSERT INTO finance.cash_movement (
                id, tenant_id, session_id, kind, amount, reason, occurred_at,
                idempotency_key
            )
            VALUES
                (md5('demo-seed/v1:' || r.tenant_id::text || ':cash-movement:3')::uuid,
                 r.tenant_id,
                 md5('demo-seed/v1:' || r.tenant_id::text || ':cash-session:closed')::uuid,
                 'in', 500.00, 'Recebimento ficticio da sessao fechada',
                 now() - interval '30 hours',
                 'demo-seed/v1:' || r.tenant_id::text || ':cash-movement:3')
            ON CONFLICT DO NOTHING;
            GET DIAGNOSTICS i_tmp = ROW_COUNT;
            i_movements := i_movements + i_tmp;
        ELSE
            -- Perfil minimo do tenant de isolamento.
            INSERT INTO party.party (id, tenant_id, kind, name, document, status)
            VALUES (md5('demo-seed/v1:' || r.tenant_id::text || ':iso-party:1')::uuid,
                    r.tenant_id, 'company', 'Empresa Isolamento Ficticia',
                    'FICTICIO-CNPJ-ISO-0001', 'active')
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_parties = ROW_COUNT;

            INSERT INTO finance.title (
                id, tenant_id, direction, party_id, amount, due_date, status,
                origin, description, idempotency_key
            )
            VALUES
                (md5('demo-seed/v1:' || r.tenant_id::text || ':iso-title:1')::uuid,
                 r.tenant_id, 'receivable',
                 md5('demo-seed/v1:' || r.tenant_id::text || ':iso-party:1')::uuid,
                 1234.56, v_today + 5, 'open', 'sale',
                 'Titulo ficticio do tenant de isolamento #1',
                 'demo-seed/v1:' || r.tenant_id::text || ':iso-title:1'),
                (md5('demo-seed/v1:' || r.tenant_id::text || ':iso-title:2')::uuid,
                 r.tenant_id, 'payable', NULL, 987.65, v_today - 5, 'open',
                 'purchase',
                 'Titulo ficticio do tenant de isolamento #2 (sem contraparte)',
                 'demo-seed/v1:' || r.tenant_id::text || ':iso-title:2')
            ON CONFLICT (id) DO NOTHING;
            GET DIAGNOSTICS i_titles = ROW_COUNT;
        END IF;

        RAISE NOTICE 'tenant % (%, %): inseridos parties=% persons=% titles=% installments=% payments=% cash_sessions=% cash_movements=%',
            r.label, r.tenant_id, r.profile, i_parties, i_persons, i_titles,
            i_install, i_payments, i_sessions, i_movements;
    END LOOP;
END
$$;

-- ---------------------------------------------------------------------------
-- Resumo por tenant (contagens sob RLS)
-- ---------------------------------------------------------------------------
DO $$
DECLARE
    r record;
    c_parties     bigint;
    c_titles      bigint;
    c_install     bigint;
    c_payments    bigint;
    c_sessions    bigint;
    c_movements   bigint;
BEGIN
    FOR r IN SELECT tenant_id, label FROM _demo_tenants ORDER BY label
    LOOP
        PERFORM set_config('app.tenant_id', r.tenant_id::text, true);
        SELECT count(*) INTO c_parties   FROM party.party;
        SELECT count(*) INTO c_titles    FROM finance.title;
        SELECT count(*) INTO c_install   FROM finance.installment;
        SELECT count(*) INTO c_payments  FROM finance.payment;
        SELECT count(*) INTO c_sessions  FROM finance.cash_session;
        SELECT count(*) INTO c_movements FROM finance.cash_movement;
        RAISE NOTICE 'tenant % (%) parties=% titles=% installments=% payments=% cash_sessions=% cash_movements=%',
            r.label, r.tenant_id, c_parties, c_titles, c_install, c_payments,
            c_sessions, c_movements;
    END LOOP;
END
$$;

COMMIT;
