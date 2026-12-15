-- Inventário de coerência de estados das parcelas e dos títulos (#271,
-- FIN-UI-12). Lista, sem alterar dados:
--   1. parcelas cujo status persistido diverge do status derivado do saldo de
--      principal (settlement: principal_paid + principal_written_off; legado
--      sem settlement: payment.principal_amount; líquido de estornos);
--   2. títulos cujo status persistido diverge do status derivado do saldo de
--      principal das parcelas NÃO canceladas;
--   3. títulos sem nenhuma parcela e com status persistido diferente de
--      'cancelled' (título 'cancelled' sem parcela é estado terminal válido,
--      não entra no inventário — issue #326);
--   4. títulos com status persistido 'open' cujo saldo de principal somado
--      das parcelas não canceladas já chegou a zero. Mantido como categoria
--      própria por clareza operacional, mas o item 2 nunca duplica uma linha
--      já coberta aqui (mesmo resource_id não aparece nas duas categorias).
--
-- Fórmula autoritativa do título (issue #326, alinhada a
-- scripts/finance/remediate_installment_legacy.sql):
--   principal_nao_cancelado = SUM(installment.amount) das parcelas não
--                              canceladas;
--   principal_pago_liquido  = SUM(principal derivado de settlement/payment,
--                              líquido de estornos) das parcelas não
--                              canceladas;
--   saldo_principal         = principal_nao_cancelado - principal_pago_liquido
--                              (equivalente à soma de balance_principal das
--                              parcelas não canceladas);
--   saldo <= 0 E principal_pago_liquido <= 0 -> 'cancelled' (obrigação extinta
--                              só por cancelamento, sem principal pago: NUNCA
--                              é pagamento/paid);
--   saldo <= 0                              -> 'paid';
--   saldo < principal_nao_cancelado         -> 'partially_paid';
--   caso contrário                          -> 'open'.
-- title.amount é o valor contratado original e NÃO é denominador: parcela
-- cancelada reduz a obrigação (não entra em principal_nao_cancelado).
--
-- Uso: psql $AMPA_ADMIN_DSN -f scripts/finance/inventory_installment_status_incoherence.sql
-- Somente leitura. Rodar com a role de administração (bypassa RLS por tenant
-- deliberadamente, pois o inventário é entre tenants/empresas).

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
    GROUP BY pay.tenant_id, pay.installment_id
),
installment_state AS (
    SELECT i.tenant_id,
           i.id AS installment_id,
           i.title_id,
           t.company_id,
           i.number,
           i.due_date,
           i.status AS persisted_status,
           i.amount,
           i.version,
           i.updated_at,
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
),
title_agg AS (
    SELECT t.tenant_id,
           t.id AS title_id,
           t.company_id,
           t.status AS persisted_status,
           t.amount,
           t.due_date,
           t.version,
           t.updated_at,
           COUNT(i.id) AS installment_count,
           COALESCE(SUM(i.amount) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_nao_cancelado,
           COALESCE(SUM(ins.reduced_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS principal_pago_liquido,
           COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal
    FROM finance.title t
    LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
    LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
    GROUP BY t.tenant_id, t.id, t.company_id, t.status, t.amount, t.due_date, t.version, t.updated_at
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
)
SELECT tenant_id,
       'parcela_status_incoerente' AS categoria,
       'installment' AS resource_type,
       installment_id AS resource_id,
       title_id,
       company_id,
       persisted_status,
       derived_status,
       amount,
       balance_principal,
       due_date
FROM installment_state
WHERE persisted_status <> 'cancelled'
  AND persisted_status <> derived_status

UNION ALL

SELECT tenant_id,
       'titulo_sem_parcela' AS categoria,
       'title' AS resource_type,
       title_id AS resource_id,
       title_id,
       company_id,
       persisted_status,
       derived_status,
       amount,
       NULL::numeric AS balance_principal,
       due_date
FROM title_state
WHERE installment_count = 0
  AND persisted_status <> 'cancelled'

UNION ALL

SELECT tenant_id,
       'titulo_status_incoerente' AS categoria,
       'title' AS resource_type,
       title_id AS resource_id,
       title_id,
       company_id,
       persisted_status,
       derived_status,
       amount,
       balance_principal,
       due_date
FROM title_state
WHERE installment_count > 0
  AND persisted_status <> 'cancelled'
  AND persisted_status <> derived_status
  -- nao duplica titulo_aberto_saldo_zero (mesma condicao abaixo)
  AND NOT (persisted_status = 'open' AND balance_principal <= 0)

UNION ALL

SELECT tenant_id,
       'titulo_aberto_saldo_zero' AS categoria,
       'title' AS resource_type,
       title_id AS resource_id,
       title_id,
       company_id,
       persisted_status,
       derived_status,
       amount,
       balance_principal,
       due_date
FROM title_state
WHERE persisted_status = 'open'
  AND installment_count > 0
  AND balance_principal <= 0

ORDER BY tenant_id, categoria, resource_type, resource_id;
