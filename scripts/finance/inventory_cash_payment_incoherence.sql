-- Inventário de pagamentos (finance.payment) cuja sessão de caixa ou conta
-- bancária referenciada pertence a empresa diferente da empresa do
-- título/parcela liquidada. Esses vínculos são o alvo do P1-2 do reteste
-- #261-A2 (docs/qa/issue261-a2-caixa-07783d5-parecer.md): a partir do fix
-- P1-1 (replay de SettlePayableInstallment) e dos fixes já aplicados em
-- #261 (869aead/1eecea9), nenhum pagamento novo pode ser gravado com esse
-- desalinhamento; esta consulta só enumera vínculos possivelmente anteriores
-- a essas correções, para decisão manual — não altera dados.
--
-- Uso: psql $AMPA_ADMIN_DSN -f scripts/finance/inventory_cash_payment_incoherence.sql
-- Somente leitura. Rodar com a role de administração (bypassa RLS por tenant
-- deliberadamente, pois o inventário é entre tenants/empresas).

WITH title_company AS (
    SELECT i.tenant_id, i.id AS installment_id, t.company_id
    FROM finance.installment i
    JOIN finance.title t ON t.tenant_id = i.tenant_id AND t.id = i.title_id
),
session_company AS (
    SELECT s.tenant_id, s.id AS session_id, p.company_id
    FROM finance.cash_session s
    JOIN finance.cash_point p ON p.tenant_id = s.tenant_id AND p.id = s.point_id
),
account_company AS (
    SELECT tenant_id, id AS bank_account_id, company_id
    FROM finance.bank_account
)
SELECT
    pay.tenant_id,
    pay.id AS payment_id,
    pay.installment_id,
    pay.session_id,
    pay.bank_account_id,
    tc.company_id AS title_company_id,
    sc.company_id AS session_company_id,
    ac.company_id AS account_company_id,
    pay.amount,
    pay.method,
    pay.paid_at,
    pay.created_at,
    'empresa_divergente' AS categoria
FROM finance.payment pay
LEFT JOIN title_company tc ON tc.tenant_id = pay.tenant_id AND tc.installment_id = pay.installment_id
LEFT JOIN session_company sc ON sc.tenant_id = pay.tenant_id AND sc.session_id = pay.session_id
LEFT JOIN account_company ac ON ac.tenant_id = pay.tenant_id AND ac.bank_account_id = pay.bank_account_id
WHERE tc.company_id IS NOT NULL
  AND (
       (pay.session_id IS NOT NULL AND (sc.company_id IS NULL OR sc.company_id <> tc.company_id))
    OR (pay.bank_account_id IS NOT NULL AND (ac.company_id IS NULL OR ac.company_id <> tc.company_id))
  )

UNION ALL

-- Título/parcela legado sem empresa (tc.company_id IS NULL) liquidado por
-- sessão ou conta que TEM empresa: não é o mesmo risco do caso acima (não há
-- empresa do título para comparar), mas também não deve ser silenciosamente
-- omitido do inventário — é um vínculo que uma decisão de migração de dados
-- precisa examinar separadamente (item 5 do reteste #261-A2, parecer
-- cc0c0e2: "O SQL omite títulos sem empresa").
SELECT
    pay.tenant_id,
    pay.id AS payment_id,
    pay.installment_id,
    pay.session_id,
    pay.bank_account_id,
    tc.company_id AS title_company_id,
    sc.company_id AS session_company_id,
    ac.company_id AS account_company_id,
    pay.amount,
    pay.method,
    pay.paid_at,
    pay.created_at,
    'titulo_legado_sem_empresa' AS categoria
FROM finance.payment pay
LEFT JOIN title_company tc ON tc.tenant_id = pay.tenant_id AND tc.installment_id = pay.installment_id
LEFT JOIN session_company sc ON sc.tenant_id = pay.tenant_id AND sc.session_id = pay.session_id
LEFT JOIN account_company ac ON ac.tenant_id = pay.tenant_id AND ac.bank_account_id = pay.bank_account_id
WHERE tc.company_id IS NULL
  AND (
       (pay.session_id IS NOT NULL AND sc.company_id IS NOT NULL)
    OR (pay.bank_account_id IS NOT NULL AND ac.company_id IS NOT NULL)
  )

ORDER BY tenant_id, created_at;
