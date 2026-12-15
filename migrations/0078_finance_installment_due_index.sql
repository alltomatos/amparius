-- +goose Up

-- #271 (FIN-UI-12): listagem transversal de parcelas ordenada por due_date, id
-- dentro do tenant, com filtro de vencimento da parcela. Sem este índice a
-- paginação por cursor degrada em varredura/ordenação de finance.installment.
CREATE INDEX installment_tenant_due_idx
    ON finance.installment (tenant_id, due_date, id);

-- +goose Down

DROP INDEX finance.installment_tenant_due_idx;
