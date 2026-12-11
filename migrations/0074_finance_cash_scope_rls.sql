-- +goose Up

-- #261-A2: o Financeiro aplica o escopo de CNPJ por requisição no código.
-- Estas tabelas de Caixa deixam de amarrar a RLS à empresa ativa (que impedia
-- global e restrito A+B de enxergar o conjunto permitido) e mantêm o
-- isolamento por tenant; a visibilidade por empresa passa a ser filtrada nas
-- consultas com o escopo financeiro já resolvido. A RLS de
-- cash_session/cash_movement já é apenas por tenant (0003).
DROP POLICY cash_point_tenant_company_isolation ON finance.cash_point;
CREATE POLICY cash_point_tenant_isolation ON finance.cash_point
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

DROP POLICY cash_batch_tenant_company_isolation ON finance.cash_batch;
CREATE POLICY cash_batch_tenant_isolation ON finance.cash_batch
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

DROP POLICY cash_batch_item_tenant_company_isolation ON finance.cash_batch_item;
CREATE POLICY cash_batch_item_tenant_isolation ON finance.cash_batch_item
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

DROP POLICY cash_batch_method_tenant_company_isolation ON finance.cash_batch_method;
CREATE POLICY cash_batch_method_tenant_isolation ON finance.cash_batch_method
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- +goose Down

DROP POLICY cash_batch_method_tenant_isolation ON finance.cash_batch_method;
CREATE POLICY cash_batch_method_tenant_company_isolation ON finance.cash_batch_method
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_method.tenant_id AND b.id = cash_batch_method.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_method.tenant_id AND b.id = cash_batch_method.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    );

DROP POLICY cash_batch_item_tenant_isolation ON finance.cash_batch_item;
CREATE POLICY cash_batch_item_tenant_company_isolation ON finance.cash_batch_item
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_item.tenant_id AND b.id = cash_batch_item.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND EXISTS (
            SELECT 1 FROM finance.cash_batch b
            WHERE b.tenant_id = cash_batch_item.tenant_id AND b.id = cash_batch_item.batch_id
              AND b.company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
        )
    );

DROP POLICY cash_batch_tenant_isolation ON finance.cash_batch;
CREATE POLICY cash_batch_tenant_company_isolation ON finance.cash_batch
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );

DROP POLICY cash_point_tenant_isolation ON finance.cash_point;
CREATE POLICY cash_point_tenant_company_isolation ON finance.cash_point
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND (
            company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
            OR company_id IS NULL
        )
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND (
            company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
            OR company_id IS NULL
        )
    );
