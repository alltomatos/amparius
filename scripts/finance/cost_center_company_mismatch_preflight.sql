-- Executar com o papel administrativo de leitura da célula antes da 0081.
BEGIN READ ONLY;
SELECT t.tenant_id, t.id AS title_id, t.company_id AS title_company_id,
       c.id AS cost_center_id, c.company_id AS cost_center_company_id
FROM finance.title t
JOIN finance.cost_center c ON c.tenant_id=t.tenant_id AND c.id=t.cost_center_id
WHERE t.company_id IS DISTINCT FROM c.company_id
ORDER BY t.tenant_id,t.id;
COMMIT;
