-- Amparius: trilha auditável das escritas administrativas de matriz/filial
-- (issue #286, parecer de 7bed51d). Registra apenas IDs opacos e metadados de
-- operação: sem CNPJ, nome, endereço ou corpo bruto (sem PII).
--
-- Forward-only: 0069/0070/0071 não são tocadas. A aplicação não escreve
-- direto na tabela; a inserção passa pela função SECURITY DEFINER abaixo,
-- chamada dentro da mesma transação da escrita de empresa/filial.

-- +goose Up

CREATE TABLE identity.company_registration_audit (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    actor_user_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN ('register_company', 'register_branch')),
    result text NOT NULL CHECK (result = 'created'),
    origin text NOT NULL CHECK (length(btrim(origin)) BETWEEN 1 AND 32),
    request_id text CHECK (request_id IS NULL OR length(request_id) BETWEEN 1 AND 128),
    company_id uuid NOT NULL,
    establishment_id uuid,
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
    p_origin text,
    p_request_id text,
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

    IF p_tenant_id IS NULL OR p_actor_user_id IS NULL OR p_company_id IS NULL THEN
        RAISE EXCEPTION 'tenant, ator e empresa sao obrigatorios';
    END IF;
    IF p_operation NOT IN ('register_company', 'register_branch') THEN
        RAISE EXCEPTION 'operacao de trilha invalida: %', p_operation;
    END IF;
    IF p_result <> 'created' THEN
        RAISE EXCEPTION 'resultado de trilha invalido: %', p_result;
    END IF;
    IF p_origin IS NULL OR length(btrim(p_origin)) = 0 THEN
        RAISE EXCEPTION 'origem da trilha obrigatoria';
    END IF;

    -- Ator e alvo precisam pertencer ao tenant do contexto; nunca aceitar ID
    -- de outro tenant (RLS já cobre, guarda explícita para a função DEFINER).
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
    IF p_establishment_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM identity.establishment
         WHERE tenant_id = p_tenant_id AND id = p_establishment_id
    ) THEN
        RAISE EXCEPTION 'estabelecimento nao encontrado no tenant' USING ERRCODE = '42501';
    END IF;

    INSERT INTO identity.company_registration_audit (
        tenant_id, actor_user_id, operation, result, origin, request_id,
        company_id, establishment_id
    )
    VALUES (
        p_tenant_id, p_actor_user_id, p_operation, p_result, btrim(p_origin),
        NULLIF(btrim(p_request_id), ''), p_company_id, p_establishment_id
    )
    RETURNING id INTO v_id;

    RETURN v_id;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, text, text, uuid, uuid
) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, text, text, uuid, uuid
) TO amparius_app;

-- +goose Down

REVOKE ALL ON FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, text, text, uuid, uuid
) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.record_company_registration_audit(
    uuid, uuid, text, text, text, text, uuid, uuid
);
DROP TABLE identity.company_registration_audit;
