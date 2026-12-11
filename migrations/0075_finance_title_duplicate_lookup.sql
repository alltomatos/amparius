-- +goose Up

-- FIN-UI-05 (#264): aviso consultivo de duplicata na criacao manual de contas
-- a pagar. A consulta compara contraparte, valor e vencimento dentro do
-- escopo autorizado; este indice parcial cobre o filtro por contraparte e
-- vencimento sem incluir titulos legados sem CNPJ (party_id nulo).
CREATE INDEX title_tenant_party_due_direction_idx
    ON finance.title (tenant_id, party_id, due_date, direction)
    WHERE party_id IS NOT NULL;

-- +goose Down

DROP INDEX finance.title_tenant_party_due_direction_idx;
