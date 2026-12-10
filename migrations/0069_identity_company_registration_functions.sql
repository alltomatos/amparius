-- Amparius: cadastro de matriz/filial via funcao SECURITY DEFINER (issue
-- #260, FIN-UI-00, correcao do parecer #260-A).
--
-- amparius_app so tem SELECT em identity.company/identity.establishment
-- (migration 0009): nenhuma rota de aplicacao escreve direto nessas tabelas.
-- Estas duas funcoes sao a unica fronteira de escrita para o cadastro de
-- empresa/filial feito pela API publica (Configuracoes > Empresa),
-- reaproveitando o padrao ja usado por identity.create_onboarding (0009) e
-- identity.admin_reset_password (0067): SECURITY DEFINER, search_path fixo,
-- e identity.require_context_tenant (0053) validando que o tenant do
-- chamador e o tenant alvo sao o mesmo antes de qualquer escrita.
--
-- A trava de concorrencia (pg_advisory_xact_lock) e a reserva/leitura de
-- idempotencia (identity.group_mutation_idempotency) continuam no Go: sao
-- SELECT/INSERT/UPDATE em tabela que amparius_app ja pode escrever, e
-- manter essa parte fora da funcao evita duplicar a logica de replay aqui.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION identity.register_company_headquarters(
    p_tenant_id uuid,
    p_company_document text,
    p_company_name text,
    p_company_kind text,
    p_establishment_document text,
    p_establishment_name text,
    p_street text,
    p_number text,
    p_city text,
    p_state text,
    p_zip text
) RETURNS TABLE (company_id uuid, establishment_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_company_id uuid;
    v_establishment_id uuid;
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF EXISTS (
        SELECT 1 FROM identity.company
         WHERE tenant_id = p_tenant_id AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'tenant ja tem empresa cadastrada'
            USING ERRCODE = 'P0001';
    END IF;

    INSERT INTO identity.company (tenant_id, document, name, kind, status)
    VALUES (p_tenant_id, p_company_document, p_company_name, p_company_kind, 'active')
    RETURNING id INTO v_company_id;

    INSERT INTO identity.establishment
        (tenant_id, company_id, document, name, street, number, city, state, zip, is_headquarters, status)
    VALUES
        (p_tenant_id, v_company_id, p_establishment_document, p_establishment_name,
         p_street, p_number, p_city, p_state, p_zip, true, 'active')
    RETURNING id INTO v_establishment_id;

    RETURN QUERY SELECT v_company_id, v_establishment_id;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION identity.register_establishment_branch(
    p_tenant_id uuid,
    p_company_id uuid,
    p_document text,
    p_name text,
    p_street text,
    p_number text,
    p_city text,
    p_state text,
    p_zip text
) RETURNS TABLE (establishment_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_establishment_id uuid;
BEGIN
    PERFORM identity.require_context_tenant(p_tenant_id);

    IF NOT EXISTS (
        SELECT 1 FROM identity.company
         WHERE tenant_id = p_tenant_id AND id = p_company_id AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'empresa nao encontrada no tenant'
            USING ERRCODE = 'P0002';
    END IF;

    INSERT INTO identity.establishment
        (tenant_id, company_id, document, name, street, number, city, state, zip, is_headquarters, status)
    VALUES
        (p_tenant_id, p_company_id, p_document, p_name, p_street, p_number, p_city, p_state, p_zip, false, 'active')
    RETURNING id INTO v_establishment_id;

    RETURN QUERY SELECT v_establishment_id;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.register_company_headquarters(
    uuid, text, text, text, text, text, text, text, text, text, text
) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.register_company_headquarters(
    uuid, text, text, text, text, text, text, text, text, text, text
) TO amparius_app;

REVOKE ALL ON FUNCTION identity.register_establishment_branch(
    uuid, uuid, text, text, text, text, text, text, text
) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.register_establishment_branch(
    uuid, uuid, text, text, text, text, text, text, text
) TO amparius_app;

-- +goose Down
REVOKE ALL ON FUNCTION identity.register_establishment_branch(
    uuid, uuid, text, text, text, text, text, text, text
) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.register_establishment_branch(
    uuid, uuid, text, text, text, text, text, text, text
);
REVOKE ALL ON FUNCTION identity.register_company_headquarters(
    uuid, text, text, text, text, text, text, text, text, text, text
) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.register_company_headquarters(
    uuid, text, text, text, text, text, text, text, text, text, text
);
