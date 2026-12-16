-- Amparius: categorias gerenciais acompanham a exclusao de tenant/empresa (#272).
--
-- finance.category e semeada automaticamente no onboarding por
-- finance.seed_categories (migration 0079). As FKs originais sem cascade
-- bloqueavam a exclusao administrativa/de teste de identity.tenant e
-- identity.company (inclusive em limpezas de testes de outros modulos que nao
-- conhecem a tabela). O cascade remove categorias de seed e customizadas do
-- pai excluido. Excluir empresa preserva categorias globais do tenant. Um
-- titulo que ainda referencie a categoria continua bloqueando a exclusao por
-- title_tenant_category_fk, que permanece sem cascade.

-- +goose Up
ALTER TABLE finance.category DROP CONSTRAINT category_tenant_id_fkey;
ALTER TABLE finance.category
    ADD CONSTRAINT category_tenant_id_fkey FOREIGN KEY (tenant_id)
        REFERENCES identity.tenant (id) ON DELETE CASCADE;

ALTER TABLE finance.category DROP CONSTRAINT category_tenant_company_fk;
ALTER TABLE finance.category
    ADD CONSTRAINT category_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE finance.category DROP CONSTRAINT category_tenant_company_fk;
ALTER TABLE finance.category
    ADD CONSTRAINT category_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id);

ALTER TABLE finance.category DROP CONSTRAINT category_tenant_id_fkey;
ALTER TABLE finance.category
    ADD CONSTRAINT category_tenant_id_fkey FOREIGN KEY (tenant_id)
        REFERENCES identity.tenant (id);
