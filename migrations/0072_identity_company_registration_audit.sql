-- Amparius: trilha auditável das escritas administrativas de matriz/filial
-- (issue #286, reteste de 8e972e2). Registra apenas IDs opacos e metadados de
-- operação: sem CNPJ, nome, endereço ou corpo bruto (sem PII).
--
-- Forward-only: 0069/0070/0071 não são tocadas. A aplicação não escreve
-- direto na tabela; a inserção passa pela função SECURITY DEFINER abaixo,
-- chamada dentro da mesma transação da escrita de empresa/filial.
--
-- Reteste #286:
--   - correlação é gerada pelo servidor (correlation_id uuidv7), nunca aceita
--     valor de entrada do cliente;
--   - origin é enum do sistema, não texto livre;
--   - a função valida que o estabelecimento pertence à empresa e que o tipo
--     (matriz/filial) casa com a operação;
--   - o down é bloqueado se houver eventos (evidência não se descarta por
--     rollback em ambiente com histórico).

-- +goose Up

CREATE TYPE identity.company_registration_audit_origin AS ENUM (
    'api', 'panel', 'backoffice', 'migration'
);

CREATE TABLE identity.company_registration_audit (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    correlation_id uuid NOT NULL DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    actor_user_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('register_company', 'register_branch')),
    result text NOT NULL CHECK (result = 'created'),
    origin identity.company_registration_audit_origin NOT NULL,
    company_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX company_registration_audit_tenant_idx
    ON identity.company_registration_audit (tenant_id, created_at);

ALTER TABLE identity.company_registration_audit ENABLE ROW LEVEL SECURITY;
CREATE POLICY company_registration_audit_tenant_isolation
    ON identity.company_registration_audit
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- Sem grants para amparius_app: só a função SECURITY DEFINER escreve.
REVOKE ALL ON TABLE identity.company_registration_audit FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.record_company_registration_audit(
    p_tenant_id uuid,
    p_actor_user_id uuid,
    p_operation text,
    p_result text,
    p_origin identity.company_registration_audit_origin,
    p_company_id uuid,
    p_establishment_id uuid
)
RETURNS uuid
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_id uuid;
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF p_tenant_id IS NULL OR p_actor_user_id IS NULL OR p_company_id IS NULL
       OR p_establishment_id IS NULL THEN
        RAISE EXCEPTION 'tenant, ator, empresa e estabelecimento sao obrigatorios';
    END IF;
    IF p_operation NOT IN ('register_company', 'register_branch') THEN
        RAISE EXCEPTION 'operacao de trilha invalida: %', p_operation;
    END IF;
    IF p_result <> 'created' THEN
        RAISE EXCEPTION 'resultado de trilha invalido: %', p_result;
    END IF;

    -- Ator e empresa precisam pertencer ao tenant do contexto; a função
    -- DEFINER não confia na RLS do chamador.
    IF NOT EXISTS (
        SELECT 1 FROM identity.app_user
         WHERE tenant_id = p_tenant_id AND id = p_actor_user_id
    ) THEN
        RAISE EXCEPTION 'ator nao encontrado no tenant' USING ERRCODE = '42501';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM identity.company
         WHERE tenant_id = p_tenant_id AND id = p_company_id
    ) THEN
        RAISE EXCEPTION 'empresa nao encontrada no tenant' USING ERRCODE = '42501';
    END IF;

    -- O estabelecimento precisa pertencer à empresa indicada e casar com a
    -- operação: matriz para register_company, filial para register_branch.
    IF NOT EXISTS (
        SELECT 1 FROM identity.establishment
         WHERE tenant_id = p_tenant_id
           AND id = p_establishment_id
           AND company_id = p_company_id
           AND ((p_operation = 'register_company' AND is_headquarters)
                OR (p_operation = 'register_branch' AND NOT is_headquarters))
    ) THEN
        RAISE EXCEPTION 'estabelecimento nao pertence a empresa/operacao' USING ERRCODE = '42501';
    END IF;

    INSERT INTO identity.company_registration_audit (
        tenant_id, actor_user_id, operation, result, origin,
        company_id, establishment_id
    )
    VALUES (
        p_tenant_id, p_actor_user_id, p_operation, p_result, p_origin,
        p_company_id, p_establishment_id
    )
    RETURNING id INTO v_id;

    RETURN v_id;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, identity.company_registration_audit_origin, uuid, uuid
) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, identity.company_registration_audit_origin, uuid, uuid
) TO amparius_app;

-- +goose Down

-- Evidência de auditoria não é descartada por rollback em ambiente com
-- histórico: o down aborta antes de tocar em qualquer coisa se houver evento.
-- A preservação (exportação/arquivo) é operacional e deve ocorrer antes.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM identity.company_registration_audit) THEN
        RAISE EXCEPTION 'reversao da 0072 bloqueada: existem eventos de auditoria; preserve/exporte a trilha antes do rollback';
    END IF;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, identity.company_registration_audit_origin, uuid, uuid
) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, identity.company_registration_audit_origin, uuid, uuid
);
DROP TABLE identity.company_registration_audit;
DROP TYPE identity.company_registration_audit_origin;
