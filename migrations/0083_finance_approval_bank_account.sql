-- +goose Up
ALTER TABLE finance.approval ADD COLUMN bank_account_id uuid;
ALTER TABLE finance.approval
    ADD CONSTRAINT approval_tenant_bank_account_fk
        FOREIGN KEY (tenant_id, bank_account_id)
        REFERENCES finance.bank_account (tenant_id, id);

-- +goose Down
ALTER TABLE finance.approval DROP CONSTRAINT approval_tenant_bank_account_fk;
ALTER TABLE finance.approval DROP COLUMN bank_account_id;
