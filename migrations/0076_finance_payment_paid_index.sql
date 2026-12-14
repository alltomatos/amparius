-- +goose Up

-- F2-2 (#269): listagem de pagamentos ordenada por paid_at, id dentro do
-- tenant. Sem este índice a paginação por cursor degrada em varredura/ordenação
-- de finance.payment.
CREATE INDEX payment_tenant_paid_idx
    ON finance.payment (tenant_id, paid_at, id);

-- +goose Down

DROP INDEX finance.payment_tenant_paid_idx;
