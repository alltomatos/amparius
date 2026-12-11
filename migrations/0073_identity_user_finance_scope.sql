-- Amparius: escopo financeiro do usuário (#259, FIN-UI-01, decisão 4 de
-- docs/design/financeiro-decisoes-2026-12-10.md). O gestor escolhe, no
-- cadastro, acesso global ao tenant ou uma lista explícita de CNPJs (B, C,
-- ...), sem conceder nenhum outro CNPJ implicitamente. Esta migration só
-- grava o dado; a aplicação do escopo em cada operação do Financeiro
-- (RLS/filtro por CNPJ) é a #261, dependente desta.
--
-- Deliberadamente uma tabela nova (identity.user_finance_company), não
-- identity.user_company (migration 0032): user_company governa quais
-- empresas o usuário pode ESCOLHER no login/bootstrap (ADR 0048 §5, ADR
-- 0056 §2) e já é escrita como efeito colateral de identity.assign_user_group
-- (migration 0057/0065) — um company_id por vínculo de grupo. Reaproveitar a
-- mesma tabela para o escopo financeiro faria uma mudança de escopo apagar
-- ou embaralhar vínculos de login de um usuário com múltiplos grupos. As duas
-- dimensões (poder logar em uma empresa vs. ver os dados financeiros dela)
-- são independentes por decisão de produto: "grupo 'Todo o tenant' não eleva
-- escopo financeiro" é exatamente a garantia de mantê-las em tabelas
-- separadas.
--
-- Forward-only: 0032/0048/0056/0057/0065 não são editadas.

-- +goose Up

-- Default 'global': antes desta fatia não existia escopo de CNPJ nenhum —
-- todo usuário via o que a sessão/empresa ativa permitisse. Defaultar para
-- 'restricted' deixaria todo usuário existente (inclusive owner/admin) sem
-- nenhuma empresa visível e sem conseguir conceder nada a ninguém (a regra
-- de subconjunto abaixo exige que o próprio administrador já tenha alcance).
-- 'global' preserva o comportamento atual; a restrição a CNPJs específicos é
-- opt-in, decidida pelo gestor por usuário (decisão 4).
ALTER TABLE identity.app_user
    ADD COLUMN finance_scope text NOT NULL DEFAULT 'global'
    CHECK (finance_scope IN ('global', 'restricted'));

-- Usuário com finance_scope = 'restricted' e nenhuma linha aqui não vê
-- nenhuma empresa no Financeiro (fail-closed): a lista é o critério do
-- #261, não a ausência dela.
CREATE TABLE identity.user_finance_company (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    company_id uuid NOT NULL,
    assigned_by uuid,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id, company_id),
    CONSTRAINT user_finance_company_tenant_user_fk
        FOREIGN KEY (tenant_id, user_id)
        REFERENCES identity.app_user (tenant_id, id),
    CONSTRAINT user_finance_company_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);

CREATE INDEX user_finance_company_tenant_user_idx
    ON identity.user_finance_company (tenant_id, user_id, company_id);

ALTER TABLE identity.user_finance_company ENABLE ROW LEVEL SECURITY;

CREATE POLICY user_finance_company_tenant_isolation ON identity.user_finance_company
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- Só leitura para amparius_app: a escrita passa pela função abaixo
-- (SECURITY DEFINER), mesmo padrão de identity.user_company.
GRANT SELECT ON identity.user_finance_company TO amparius_app;

-- +goose StatementBegin
CREATE FUNCTION identity.set_user_finance_scope(
    p_tenant_id uuid,
    p_user_id uuid,
    p_scope text,
    p_company_ids uuid[]
) RETURNS TABLE (
    out_user_id uuid,
    out_finance_scope text,
    out_permission_version integer
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_company_id uuid;
    v_outside_tenant uuid;
BEGIN
    -- Mesmo guarda de tenant de identity.create_invite/assign_user_group
    -- (migrations 0053/0065): amparius_app não decide o tenant, a sessão
    -- decide.
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_user_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id e user_id obrigatorios';
    END IF;

    IF p_scope NOT IN ('global', 'restricted') THEN
        RAISE EXCEPTION 'finance_scope deve ser global ou restricted' USING ERRCODE = '22023';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM identity.app_user
         WHERE tenant_id = p_tenant_id AND id = p_user_id
    ) THEN
        RAISE EXCEPTION 'usuario nao encontrado no tenant' USING ERRCODE = 'P0002';
    END IF;

    -- Defesa em profundidade: o chamador Go já valida cada CNPJ contra
    -- identity.company do tenant (ErrCompanyNotAllowed) antes de chegar
    -- aqui; a função nunca aceita, por si só, empresa de outro tenant.
    IF p_company_ids IS NOT NULL THEN
        SELECT c.id INTO v_outside_tenant
          FROM unnest(p_company_ids) AS c(id)
         WHERE NOT EXISTS (
             SELECT 1 FROM identity.company
              WHERE tenant_id = p_tenant_id AND id = c.id
         )
         LIMIT 1;
        IF v_outside_tenant IS NOT NULL THEN
            RAISE EXCEPTION 'company_id fora do tenant' USING ERRCODE = '23503';
        END IF;
    END IF;

    DELETE FROM identity.user_finance_company
     WHERE tenant_id = p_tenant_id AND user_id = p_user_id;

    IF p_scope = 'restricted' AND p_company_ids IS NOT NULL THEN
        FOREACH v_company_id IN ARRAY p_company_ids LOOP
            INSERT INTO identity.user_finance_company (tenant_id, user_id, company_id)
            VALUES (p_tenant_id, p_user_id, v_company_id)
            ON CONFLICT (tenant_id, user_id, company_id) DO NOTHING;
        END LOOP;
    END IF;

    -- A mudança de escopo financeiro vale no próximo clique, mesma garantia
    -- do ADR 0056 §3 para qualquer mudança de acesso: bumpa permission_version
    -- em vez de depender de cache expirar.
    RETURN QUERY
    UPDATE identity.app_user
       SET finance_scope = p_scope,
           permission_version = permission_version + 1,
           updated_at = now()
     WHERE tenant_id = p_tenant_id AND id = p_user_id
    RETURNING id, finance_scope, permission_version;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.set_user_finance_scope(uuid, uuid, text, uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.set_user_finance_scope(uuid, uuid, text, uuid[]) TO amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.set_user_finance_scope(uuid, uuid, text, uuid[]) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.set_user_finance_scope(uuid, uuid, text, uuid[]);
DROP POLICY user_finance_company_tenant_isolation ON identity.user_finance_company;
DROP TABLE identity.user_finance_company;
ALTER TABLE identity.app_user DROP COLUMN finance_scope;
