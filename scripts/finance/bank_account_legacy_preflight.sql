-- Relatório somente-leitura antes da migration 0082. Executar com o papel
-- administrativo da célula. Nenhum valor é alterado; a comparação de saldo é
-- feita em numeric, sem conversão para int64/float.
BEGIN READ ONLY;
SELECT tenant_id, company_id, id,
       company_id IS NULL AS missing_company,
       kind = 'cash' AND status = 'active' AS active_legacy_cash,
       status = 'inactive' AND opening_balance > 0 AS inactive_with_balance,
       opening_balance_at IS NULL AS missing_opening_date,
       opening_balance_at > CURRENT_DATE AS future_opening_date,
       opening_balance * 100 > 999999999999999 AS amount_limit_exceeded
FROM finance.bank_account
WHERE company_id IS NULL OR (kind = 'cash' AND status = 'active')
   OR (status = 'inactive' AND opening_balance > 0)
   OR opening_balance_at IS NULL OR opening_balance_at > CURRENT_DATE
   OR opening_balance * 100 > 999999999999999
ORDER BY tenant_id, company_id, id;

WITH normalized AS (
    SELECT tenant_id, company_id, id,
           NULLIF(btrim(bank_code), '') AS bank_code,
           NULLIF(btrim(branch), '') AS branch,
           NULLIF(btrim(account_number), '') AS account_number
    FROM finance.bank_account
)
SELECT tenant_id, company_id, array_agg(id ORDER BY id) AS duplicate_account_ids
FROM normalized
WHERE company_id IS NOT NULL AND bank_code IS NOT NULL AND branch IS NOT NULL AND account_number IS NOT NULL
GROUP BY tenant_id, company_id, bank_code, branch, account_number
HAVING count(*) > 1
ORDER BY tenant_id, company_id, min(id::text);
COMMIT;
