-- Remediacao dos casos legados de incoerencia de status em
-- finance.title/finance.installment (issue #326, achados do inventario
-- scripts/finance/inventory_installment_status_incoherence.sql).
--
-- Decisao do Ronaldo (15/12/2026): dados de homologacao sao dados de TESTE;
-- correcao aprovada (apagar ou corrigir o que for necessario). Este script
-- CORRIGE (nunca apaga finance.title/finance.installment: ambas tem trigger
-- append-only para DELETE desde a 0003) e so cancela o que for lixo sem
-- pagamento nem vinculo.
--
-- Regra fiscal/contabil: nada e inventado. Todo valor de parcela criada ou
-- status recalculado vem do que ja existe em finance.title,
-- finance.installment, finance.settlement e finance.payment.
--
-- FORMULA AUTORITATIVA (identica a
-- scripts/finance/inventory_installment_status_incoherence.sql):
--   principal_nao_cancelado = SUM(installment.amount) das parcelas NAO
--                              canceladas;
--   principal_pago_liquido  = SUM(principal derivado de settlement/payment,
--                              liquido de estornos) das parcelas NAO
--                              canceladas;
--   saldo_principal         = principal_nao_cancelado - principal_pago_liquido
--                              (soma de balance_principal das parcelas nao
--                              canceladas);
--   saldo <= 0 E principal_pago_liquido <= 0 -> 'cancelled' (obrigacao extinta
--                              so por cancelamento, sem principal pago: NUNCA
--                              'paid');
--   saldo <= 0                              -> 'paid';
--   saldo < principal_nao_cancelado         -> 'partially_paid';
--   caso contrario                          -> 'open'.
-- title.amount e o valor contratado original e NAO e denominador: parcela
-- cancelada reduz a obrigacao.
--
-- Categorias:
--   A. parcela_status_incoerente / titulo_status_incoerente /
--      titulo_aberto_saldo_zero -> recalcula o status persistido a partir da
--      formula acima. Titulo cujo saldo zerou so por cancelamento (sem
--      principal pago) vai para 'cancelled', nunca 'paid'.
--   B. titulo_sem_parcela -> finance.payment so referencia installment_id,
--      entao um titulo sem nenhuma parcela nunca pode ter nenhum pagamento
--      real por tras. So 'open' sobrevive a essa prova (nada foi cobrado
--      ainda, nada precisa ter sido pago): cria-se 1 parcela a vista
--      (number=1, amount e due_date do titulo, status 'open', sem inventar
--      nenhum valor, com ON CONFLICT DO NOTHING na unique
--      (tenant_id, title_id, number)). 'paid' e 'partially_paid' sem nenhuma
--      parcela SAO a propria inconsistencia (afirmam pagamento que nao tem
--      onde existir) e viram lixo sem lastro: cancelados, nunca
--      "aproximados" para paid/open. 'cancelled' sem parcela nao recebe acao.
--
-- Execucao: OBRIGATORIAMENTE com o papel amparius_app (nunca superuser nem
-- BYPASSRLS), um tenant por vez, dentro de uma transacao, com dry-run por
-- padrao (so SELECTs: nenhum INSERT/UPDATE/DELETE e executado). Guarda
-- fail-closed: consulta pg_roles para current_user e aborta com excecao se
-- rolsuper ou rolbypassrls forem true. Todos os SELECT/UPDATE/INSERT tem
-- predicado explicito de tenant_id (defesa em profundidade alem da RLS).
-- Concorrencia: pg_advisory_xact_lock por tenant (chave derivada do
-- tenant_id) no inicio da transacao.
--
--   psql "$AMPA_APP_DSN" -v tenant_id="'<uuid-do-tenant>'" \
--        -v dry_run=true -f scripts/finance/remediate_installment_legacy.sql
--
-- Para aplicar de verdade (ainda reversivel so pelo snapshot impresso, pois
-- title/installment sao append-only para DELETE): repetir com dry_run=false.
-- Rodar de novo com dry_run=false e dry_run=true depois de aplicado deve
-- sempre mostrar 0 linhas/0 alteracoes (idempotencia): a condicao de cada
-- UPDATE/INSERT exige que o estado ainda esteja incoerente. No fim do modo
-- nao-dry-run o script imprime o estado pos-commit e a conferencia do
-- inventario do tenant (esperado: 0 linhas).

\set ON_ERROR_STOP on

\if :{?tenant_id}
\else
  \echo 'Uso: psql $AMPA_APP_DSN -v tenant_id="''<uuid>''" [-v dry_run=false] -f scripts/finance/remediate_installment_legacy.sql'
  \quit 1
\endif

\if :{?dry_run}
\else
  \set dry_run true
\endif

BEGIN;
SET LOCAL client_min_messages = warning;

-- RLS (finance.*_tenant_isolation) depende de app.tenant_id setado nesta
-- sessao; sem isto toda query abaixo veria 0 linhas de qualquer tenant (ou
-- falha, pois a policy chama current_setting sem o 'missing_ok').
SET LOCAL app.tenant_id = :tenant_id;

-- Guarda fail-closed de papel + lock consultivo por tenant.
DO $$
DECLARE
    v_role record;
BEGIN
    SELECT rolsuper, rolbypassrls INTO v_role
      FROM pg_roles WHERE rolname = current_user;
    IF v_role.rolsuper OR v_role.rolbypassrls THEN
        RAISE EXCEPTION 'remediate_installment_legacy.sql exige papel sem SUPERUSER/BYPASSRLS (atual=%, rolsuper=%, rolbypassrls=%)',
            current_user, v_role.rolsuper, v_role.rolbypassrls;
    END IF;
    -- valida o tenant_id como uuid antes de qualquer lock/consulta
    PERFORM current_setting('app.tenant_id')::uuid;
    -- serializa execucoes do script no mesmo tenant (chave derivada do tenant_id)
    PERFORM pg_advisory_xact_lock(hashtextextended(current_setting('app.tenant_id'), 326));
END $$;

\echo '--- snapshot/plano ANTES: parcelas com status incoerente (old -> new) ---'
WITH reduction AS (
    SELECT pay.tenant_id,
           pay.installment_id,
           SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
               - COALESCE(rev.restored, 0)) AS reduced_principal
    FROM finance.payment pay
    LEFT JOIN finance.settlement s
           ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
    LEFT JOIN LATERAL (
        SELECT SUM(r.principal_restored) AS restored
        FROM finance.payment_reversal r
        WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
    ) rev ON true
    WHERE pay.tenant_id = :tenant_id
    GROUP BY pay.tenant_id, pay.installment_id
),
installment_state AS (
    SELECT i.tenant_id, i.id AS installment_id, i.title_id,
           i.status AS persisted_status, i.version, i.updated_at,
           i.amount, COALESCE(r.reduced_principal, 0) AS reduced_principal,
           CASE
               WHEN COALESCE(r.reduced_principal, 0) >= i.amount THEN 'paid'
               WHEN COALESCE(r.reduced_principal, 0) > 0 THEN 'partially_paid'
               ELSE 'open'
           END AS derived_status
    FROM finance.installment i
    LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
    WHERE i.tenant_id = :tenant_id
)
SELECT installment_id AS resource_id, title_id,
       persisted_status AS status_antes, derived_status AS status_depois,
       version AS version_antes, version + 1 AS version_depois,
       updated_at AS updated_at_antes, now() AS updated_at_depois,
       amount
FROM installment_state
WHERE persisted_status <> 'cancelled'
  AND persisted_status <> derived_status
ORDER BY installment_id;

\echo '--- snapshot/plano ANTES: titulos que serao alterados (old -> new) ---'
WITH reduction AS (
    SELECT pay.tenant_id,
           pay.installment_id,
           SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
               - COALESCE(rev.restored, 0)) AS reduced_principal
    FROM finance.payment pay
    LEFT JOIN finance.settlement s
           ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
    LEFT JOIN LATERAL (
        SELECT SUM(r.principal_restored) AS restored
        FROM finance.payment_reversal r
        WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
    ) rev ON true
    WHERE pay.tenant_id = :tenant_id
    GROUP BY pay.tenant_id, pay.installment_id
),
installment_state AS (
    SELECT i.tenant_id, i.id AS installment_id, i.title_id, i.amount,
           COALESCE(r.reduced_principal, 0) AS reduced_principal,
           i.amount - COALESCE(r.reduced_principal, 0) AS balance_principal
    FROM finance.installment i
    LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
    WHERE i.tenant_id = :tenant_id
),
title_agg AS (
    SELECT t.tenant_id, t.id AS title_id, t.status AS persisted_status,
           t.version, t.updated_at, t.amount, t.due_date,
           COUNT(i.id) AS installment_count,
           COALESCE(SUM(i.amount) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_nao_cancelado,
           COALESCE(SUM(ins.reduced_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_pago_liquido,
           COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal
    FROM finance.title t
    LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
    LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
    WHERE t.tenant_id = :tenant_id
    GROUP BY t.tenant_id, t.id, t.status, t.version, t.updated_at, t.amount, t.due_date
),
title_target AS (
    SELECT ta.*,
           CASE
               WHEN ta.installment_count = 0 THEN
                   CASE WHEN ta.persisted_status IN ('paid', 'partially_paid') THEN 'cancelled'
                        ELSE ta.persisted_status END
               WHEN ta.persisted_status = 'cancelled' THEN 'cancelled'
               WHEN ta.balance_principal <= 0 AND ta.principal_pago_liquido <= 0 THEN 'cancelled'
               WHEN ta.balance_principal <= 0 THEN 'paid'
               WHEN ta.balance_principal < ta.principal_nao_cancelado THEN 'partially_paid'
               ELSE 'open'
           END AS derived_status
    FROM title_agg ta
)
SELECT title_id AS resource_id,
       persisted_status AS status_antes, derived_status AS status_depois,
       version AS version_antes, version + 1 AS version_depois,
       updated_at AS updated_at_antes, now() AS updated_at_depois,
       installment_count, amount, principal_nao_cancelado,
       principal_pago_liquido, balance_principal,
       CASE WHEN installment_count = 0 THEN 'B.2 cancelar titulo sem parcela sem lastro'
            ELSE 'A.2 recalcular status do titulo' END AS acao
FROM title_target
WHERE persisted_status <> derived_status
ORDER BY title_id;

\echo '--- snapshot/plano ANTES: titulos sem parcela open (sera criada 1 parcela a vista) ---'
SELECT t.id AS title_id, t.status AS title_status,
       t.amount AS parcela_amount_previsto, t.due_date AS parcela_due_date_previsto,
       1 AS parcela_number_previsto, 'open' AS parcela_status_previsto,
       'B.1 criar parcela aberta a vista' AS acao
FROM finance.title t
WHERE t.tenant_id = :tenant_id
  AND t.status = 'open'
  AND NOT EXISTS (
      SELECT 1 FROM finance.installment i
      WHERE i.tenant_id = t.tenant_id AND i.title_id = t.id
  )
ORDER BY t.id;

\if :dry_run
  \echo 'DRY-RUN: nenhuma alteracao aplicada (somente SELECTs; rode com -v dry_run=false para aplicar).'
  ROLLBACK;
\else
  DROP TABLE IF EXISTS pg_temp.remediation_audit;
  CREATE TEMP TABLE pg_temp.remediation_audit (
      resource_type text NOT NULL,
      resource_id uuid NOT NULL,
      title_id uuid,
      status_antes text,
      version_antes integer,
      status_depois text,
      version_depois integer,
      updated_at_antes timestamptz,
      acao text,
      PRIMARY KEY (resource_type, resource_id)
  ) ON COMMIT PRESERVE ROWS;

  -- Captura o plano old->new antes dos UPDATEs/INSERTs.
  INSERT INTO pg_temp.remediation_audit
      (resource_type, resource_id, title_id, status_antes, version_antes,
       status_depois, version_depois, updated_at_antes, acao)
  WITH reduction AS (
      SELECT pay.tenant_id,
             pay.installment_id,
             SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
                 - COALESCE(rev.restored, 0)) AS reduced_principal
      FROM finance.payment pay
      LEFT JOIN finance.settlement s
             ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
      ) rev ON true
      WHERE pay.tenant_id = :tenant_id
      GROUP BY pay.tenant_id, pay.installment_id
  ),
  installment_state AS (
      SELECT i.tenant_id, i.id AS installment_id, i.title_id,
             i.status AS persisted_status, i.version, i.updated_at, i.amount,
             COALESCE(r.reduced_principal, 0) AS reduced_principal,
             CASE
                 WHEN COALESCE(r.reduced_principal, 0) >= i.amount THEN 'paid'
                 WHEN COALESCE(r.reduced_principal, 0) > 0 THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM finance.installment i
      LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
      WHERE i.tenant_id = :tenant_id
  )
  SELECT 'installment', installment_id, title_id, persisted_status, version,
         derived_status, version + 1, updated_at, 'A.1 recalcular status da parcela'
  FROM installment_state
  WHERE persisted_status <> 'cancelled'
    AND persisted_status <> derived_status;

  INSERT INTO pg_temp.remediation_audit
      (resource_type, resource_id, title_id, status_antes, version_antes,
       status_depois, version_depois, updated_at_antes, acao)
  WITH reduction AS (
      SELECT pay.tenant_id,
             pay.installment_id,
             SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
                 - COALESCE(rev.restored, 0)) AS reduced_principal
      FROM finance.payment pay
      LEFT JOIN finance.settlement s
             ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
      ) rev ON true
      WHERE pay.tenant_id = :tenant_id
      GROUP BY pay.tenant_id, pay.installment_id
  ),
  installment_state AS (
      SELECT i.tenant_id, i.id AS installment_id, i.title_id, i.amount,
             COALESCE(r.reduced_principal, 0) AS reduced_principal,
             i.amount - COALESCE(r.reduced_principal, 0) AS balance_principal
      FROM finance.installment i
      LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
      WHERE i.tenant_id = :tenant_id
  ),
  title_agg AS (
      SELECT t.tenant_id, t.id AS title_id, t.status AS persisted_status,
             t.version, t.updated_at,
             COUNT(i.id) AS installment_count,
             COALESCE(SUM(i.amount) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_nao_cancelado,
             COALESCE(SUM(ins.reduced_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_pago_liquido,
             COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal
      FROM finance.title t
      LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
      LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
      WHERE t.tenant_id = :tenant_id
      GROUP BY t.tenant_id, t.id, t.status, t.version, t.updated_at
  ),
  title_target AS (
      SELECT ta.*,
             CASE
                 WHEN ta.installment_count = 0 THEN
                     CASE WHEN ta.persisted_status IN ('paid', 'partially_paid') THEN 'cancelled'
                          ELSE ta.persisted_status END
                 WHEN ta.persisted_status = 'cancelled' THEN 'cancelled'
                 WHEN ta.balance_principal <= 0 AND ta.principal_pago_liquido <= 0 THEN 'cancelled'
                 WHEN ta.balance_principal <= 0 THEN 'paid'
                 WHEN ta.balance_principal < ta.principal_nao_cancelado THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM title_agg ta
  )
  SELECT 'title', title_id, title_id, persisted_status, version,
         derived_status, version + 1, updated_at,
         CASE WHEN installment_count = 0 THEN 'B.2 cancelar titulo sem parcela sem lastro'
              ELSE 'A.2 recalcular status do titulo' END
  FROM title_target
  WHERE persisted_status <> derived_status;

  -- Passo A.1: parcela_status_incoerente.
  WITH reduction AS (
      SELECT pay.tenant_id,
             pay.installment_id,
             SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
                 - COALESCE(rev.restored, 0)) AS reduced_principal
      FROM finance.payment pay
      LEFT JOIN finance.settlement s
             ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
      ) rev ON true
      WHERE pay.tenant_id = :tenant_id
      GROUP BY pay.tenant_id, pay.installment_id
  ),
  target AS (
      SELECT i.tenant_id, i.id,
             CASE
                 WHEN COALESCE(r.reduced_principal, 0) >= i.amount THEN 'paid'
                 WHEN COALESCE(r.reduced_principal, 0) > 0 THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM finance.installment i
      LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
      WHERE i.tenant_id = :tenant_id
        AND i.status <> 'cancelled'
  )
  UPDATE finance.installment i
     SET status = target.derived_status, version = i.version + 1, updated_at = now()
    FROM target
   WHERE target.id = i.id
     AND target.tenant_id = i.tenant_id
     AND i.tenant_id = :tenant_id
     AND i.status <> target.derived_status;

  -- Passo A.2 + B.2: titulos com parcela (formula autoritativa) e titulos
  -- sem parcela com status 'paid'/'partially_paid' (lixo sem lastro ->
  -- 'cancelled'). Titulo cujo saldo zerou so por cancelamento, sem principal
  -- pago, tambem vira 'cancelled'.
  WITH reduction AS (
      SELECT pay.tenant_id,
             pay.installment_id,
             SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
                 - COALESCE(rev.restored, 0)) AS reduced_principal
      FROM finance.payment pay
      LEFT JOIN finance.settlement s
             ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
      ) rev ON true
      WHERE pay.tenant_id = :tenant_id
      GROUP BY pay.tenant_id, pay.installment_id
  ),
  installment_state AS (
      SELECT i.tenant_id, i.id AS installment_id, i.title_id, i.amount,
             COALESCE(r.reduced_principal, 0) AS reduced_principal,
             i.amount - COALESCE(r.reduced_principal, 0) AS balance_principal
      FROM finance.installment i
      LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
      WHERE i.tenant_id = :tenant_id
  ),
  title_agg AS (
      SELECT t.tenant_id, t.id AS title_id, t.status AS persisted_status,
             COUNT(i.id) AS installment_count,
             COALESCE(SUM(i.amount) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_nao_cancelado,
             COALESCE(SUM(ins.reduced_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_pago_liquido,
             COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal
      FROM finance.title t
      LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
      LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
      WHERE t.tenant_id = :tenant_id
      GROUP BY t.tenant_id, t.id, t.status
  ),
  title_target AS (
      SELECT ta.*,
             CASE
                 WHEN ta.installment_count = 0 THEN
                     CASE WHEN ta.persisted_status IN ('paid', 'partially_paid') THEN 'cancelled'
                          ELSE ta.persisted_status END
                 WHEN ta.persisted_status = 'cancelled' THEN 'cancelled'
                 WHEN ta.balance_principal <= 0 AND ta.principal_pago_liquido <= 0 THEN 'cancelled'
                 WHEN ta.balance_principal <= 0 THEN 'paid'
                 WHEN ta.balance_principal < ta.principal_nao_cancelado THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM title_agg ta
  )
  UPDATE finance.title t
     SET status = tt.derived_status, version = t.version + 1, updated_at = now()
    FROM title_target tt
   WHERE tt.title_id = t.id
     AND tt.tenant_id = t.tenant_id
     AND t.tenant_id = :tenant_id
     AND tt.persisted_status <> tt.derived_status;

  -- Passo B.1: titulo sem parcela com status 'open' -> cria 1 parcela a vista
  -- com os proprios dados do titulo. ON CONFLICT DO NOTHING protege a unique
  -- (tenant_id, title_id, number) mesmo fora do lock consultivo.
  WITH ins AS (
      INSERT INTO finance.installment (tenant_id, title_id, number, amount, due_date, status)
      SELECT t.tenant_id, t.id, 1, t.amount, t.due_date, 'open'
      FROM finance.title t
      WHERE t.tenant_id = :tenant_id
        AND t.status = 'open'
        AND NOT EXISTS (
            SELECT 1 FROM finance.installment i
            WHERE i.tenant_id = t.tenant_id AND i.title_id = t.id
        )
      ON CONFLICT (tenant_id, title_id, number) DO NOTHING
      RETURNING id, tenant_id, title_id, number, amount, due_date, status, version, updated_at
  )
  INSERT INTO pg_temp.remediation_audit
      (resource_type, resource_id, title_id, status_antes, version_antes,
       status_depois, version_depois, updated_at_antes, acao)
  SELECT 'installment_created', ins.id, ins.title_id, NULL, NULL,
         ins.status, ins.version, NULL, 'B.1 parcela criada a vista'
  FROM ins;

  COMMIT;

  \echo '--- estado pos-commit (old -> new persistido) ---'
  SET client_min_messages = warning;
  SET app.tenant_id = :tenant_id;
  SELECT a.resource_type, a.resource_id, a.title_id,
         a.status_antes, a.status_depois AS status_planejado,
         COALESCE(i.status, t.status) AS status_persistido_pos_commit,
         a.version_antes, a.version_depois AS version_planejada,
         COALESCE(i.version, t.version) AS version_persistida_pos_commit,
         a.updated_at_antes, COALESCE(i.updated_at, t.updated_at) AS updated_at_pos_commit,
         a.acao
  FROM pg_temp.remediation_audit a
  LEFT JOIN finance.installment i
         ON a.resource_type IN ('installment', 'installment_created')
        AND i.tenant_id = :tenant_id AND i.id = a.resource_id
  LEFT JOIN finance.title t
         ON a.resource_type = 'title'
        AND t.tenant_id = :tenant_id AND t.id = a.resource_id
  ORDER BY a.resource_type, a.resource_id;

  \echo '--- conferencia do inventario pos-commit (esperado: 0 linhas) ---'
  DROP TABLE IF EXISTS pg_temp.remediation_inventory_check;
  CREATE TEMP TABLE pg_temp.remediation_inventory_check ON COMMIT PRESERVE ROWS AS
  WITH reduction AS (
      SELECT pay.tenant_id,
             pay.installment_id,
             SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
                 - COALESCE(rev.restored, 0)) AS reduced_principal
      FROM finance.payment pay
      LEFT JOIN finance.settlement s
             ON s.tenant_id = pay.tenant_id AND s.payment_id = pay.id
      LEFT JOIN LATERAL (
          SELECT SUM(r.principal_restored) AS restored
          FROM finance.payment_reversal r
          WHERE r.tenant_id = pay.tenant_id AND r.payment_id = pay.id
      ) rev ON true
      WHERE pay.tenant_id = :tenant_id
      GROUP BY pay.tenant_id, pay.installment_id
  ),
  installment_state AS (
      SELECT i.tenant_id, i.id AS installment_id, i.title_id, t.company_id,
             i.due_date, i.status AS persisted_status, i.amount,
             COALESCE(r.reduced_principal, 0) AS reduced_principal,
             i.amount - COALESCE(r.reduced_principal, 0) AS balance_principal,
             CASE
                 WHEN COALESCE(r.reduced_principal, 0) >= i.amount THEN 'paid'
                 WHEN COALESCE(r.reduced_principal, 0) > 0 THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM finance.installment i
      JOIN finance.title t ON t.tenant_id = i.tenant_id AND t.id = i.title_id
      LEFT JOIN reduction r ON r.tenant_id = i.tenant_id AND r.installment_id = i.id
      WHERE i.tenant_id = :tenant_id
  ),
  title_agg AS (
      SELECT t.tenant_id, t.id AS title_id, t.company_id,
             t.status AS persisted_status, t.amount, t.due_date,
             COUNT(i.id) AS installment_count,
             COALESCE(SUM(i.amount) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_nao_cancelado,
             COALESCE(SUM(ins.reduced_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_pago_liquido,
             COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal
      FROM finance.title t
      LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
      LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
      WHERE t.tenant_id = :tenant_id
      GROUP BY t.tenant_id, t.id, t.company_id, t.status, t.amount, t.due_date
  ),
  title_state AS (
      SELECT ta.*,
             CASE
                 WHEN ta.installment_count = 0 THEN 'sem_parcela'
                 WHEN ta.balance_principal <= 0 AND ta.principal_pago_liquido <= 0 THEN 'cancelled'
                 WHEN ta.balance_principal <= 0 THEN 'paid'
                 WHEN ta.balance_principal < ta.principal_nao_cancelado THEN 'partially_paid'
                 ELSE 'open'
             END AS derived_status
      FROM title_agg ta
  ),
  findings AS (
      SELECT tenant_id, 'parcela_status_incoerente' AS categoria,
             'installment' AS resource_type, installment_id AS resource_id,
             title_id, company_id, persisted_status, derived_status,
             amount, balance_principal, due_date
      FROM installment_state
      WHERE tenant_id = :tenant_id
        AND persisted_status <> 'cancelled'
        AND persisted_status <> derived_status

      UNION ALL

      SELECT tenant_id, 'titulo_sem_parcela',
             'title', title_id, title_id, company_id,
             persisted_status, derived_status, amount, NULL::numeric, due_date
      FROM title_state
      WHERE tenant_id = :tenant_id
        AND installment_count = 0
        AND persisted_status <> 'cancelled'

      UNION ALL

      SELECT tenant_id, 'titulo_status_incoerente',
             'title', title_id, title_id, company_id,
             persisted_status, derived_status, amount, balance_principal, due_date
      FROM title_state
      WHERE tenant_id = :tenant_id
        AND installment_count > 0
        AND persisted_status <> 'cancelled'
        AND persisted_status <> derived_status
        AND NOT (persisted_status = 'open' AND balance_principal <= 0)

      UNION ALL

      SELECT tenant_id, 'titulo_aberto_saldo_zero',
             'title', title_id, title_id, company_id,
             persisted_status, derived_status, amount, balance_principal, due_date
      FROM title_state
      WHERE tenant_id = :tenant_id
        AND persisted_status = 'open'
        AND installment_count > 0
        AND balance_principal <= 0
  )
  SELECT * FROM findings;

  SELECT tenant_id, categoria, resource_type, resource_id, title_id,
         persisted_status, derived_status, amount, balance_principal, due_date
  FROM pg_temp.remediation_inventory_check
  ORDER BY tenant_id, categoria, resource_type, resource_id;

  SELECT COUNT(*) AS linhas_incoerentes_restantes
  FROM pg_temp.remediation_inventory_check;

  DROP TABLE pg_temp.remediation_audit;
  DROP TABLE pg_temp.remediation_inventory_check;
\endif
