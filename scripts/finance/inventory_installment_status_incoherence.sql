-- Inventário de coerência de estados das parcelas e dos títulos (#271,
-- FIN-UI-12). Lista, sem alterar dados:
--   1. parcelas cujo status persistido diverge do status derivado do saldo de
--      principal (settlement: principal_paid + principal_written_off; legado
--      sem settlement: payment.principal_amount; líquido de estornos);
--   2. títulos cujo status persistido diverge do agregado dos status
--      persistidos das parcelas (mesma regra gravada pela baixa);
--   3. títulos sem nenhuma parcela (o saldo do título soma zero parcelas);
--   4. títulos que permanecem com status persistido 'open' cujo saldo de
--      principal somado das parcelas já chegou a zero (todas as parcelas
--      quitadas), caso achado pelo Analista em separado do item 2 porque o
--      agregado de status das parcelas pode ficar mascarado por parcela
--      'cancelled' sem saldo.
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
title_state AS (
    SELECT t.tenant_id,
           t.id AS title_id,
           t.company_id,
           t.status AS persisted_status,
           t.amount,
           t.due_date,
           COUNT(i.id) AS installment_count,
           COALESCE(SUM(ins.balance_principal) FILTER (WHERE i.status <> 'cancelled'), 0) AS balance_principal,
           CASE
               WHEN COUNT(i.id) = 0 THEN 'sem_parcela'
               WHEN COUNT(*) FILTER (WHERE i.status = 'paid') = COUNT(i.id) THEN 'paid'
               WHEN COUNT(*) FILTER (WHERE i.status IN ('paid', 'partially_paid')) > 0 THEN 'partially_paid'
               ELSE 'open'
           END AS derived_status
    FROM finance.title t
    LEFT JOIN finance.installment i ON i.tenant_id = t.tenant_id AND i.title_id = t.id
    LEFT JOIN installment_state ins ON ins.tenant_id = i.tenant_id AND ins.installment_id = i.id
    GROUP BY t.tenant_id, t.id, t.company_id, t.status, t.amount, t.due_date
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
       CASE WHEN installment_count = 0 THEN 'titulo_sem_parcela' ELSE 'titulo_status_incoerente' END AS categoria,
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
   OR (persisted_status <> 'cancelled' AND persisted_status <> derived_status)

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
