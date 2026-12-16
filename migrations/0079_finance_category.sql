-- Amparius: categorias gerenciais em titulos (#272, ADR 0067).
--
-- finance.category: company_id nulo = categoria global do tenant (visivel em
-- toda empresa); company_id preenchido = categoria exclusiva daquela empresa.
-- RLS somente por tenant (padrao pos-#261/0074): o escopo de empresa
-- (globais + CNPJs visiveis ao usuario) e resolvido em codigo, nunca via
-- app.company_id — ao contrario do padrao antigo de finance.cost_center
-- (0047), que nao se aplica aqui por decisao explicita da ADR 0067 §3.
--
-- Forward-only: nao editar migrations aplicadas; correcoes futuras viram
-- novas migrations.
--
-- Erratos do parecer de re-revisao da ADR 0067 (docs/qa/financeiro-272-adr0067-re-revisao-2026-12-16.md),
-- aplicados diretamente nesta migracao (ver tambem os erratos adicionados em
-- docs/adr/0067-categorias-gerenciais-titulos.md no mesmo commit):
--   N-1: o papel amparius_migrator nao existe neste projeto. As migrations
--        rodam como amparius_admin (dono dos objetos); seed_categories(uuid)
--        segue exatamente o padrao de identity.seed_rbac_groups (0049/0052):
--        so REVOKE de PUBLIC e amparius_app, sem GRANT EXECUTE a ninguem.
--   N-4: finance.validate_domains() e redefinida a partir do corpo vigente
--        (extraido com pg_get_functiondef de um banco migrado ate a 0078,
--        a unica definicao existente e a da 0003), acrescentando o ramo de
--        'category'; category_validate_domains dispara antes de gravar
--        direction_hint/status/origin.
-- N-2, N-3 e N-5 sao erratos de contrato/codigo (idempotencia de
-- POST /categories, mapeamento 404 em codigo, retry de colisao de code) e sao
-- tratados no backend Go desta mesma fatia, nao na SQL.

-- +goose Up

-- +goose StatementBegin
CREATE TABLE finance.category (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid,
    code text NOT NULL CHECK (length(btrim(code)) > 0),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    direction_hint text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    origin text NOT NULL DEFAULT 'custom',
    display_order integer NOT NULL DEFAULT 0,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT category_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT category_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);
-- +goose StatementEnd

-- Unicidade partida por escopo (ADR 0067 §2): NULL nunca colide com NULL sob
-- UNIQUE simples, por isso um par de indices parciais por coluna e por escopo.
CREATE UNIQUE INDEX category_tenant_global_code_uq
    ON finance.category (tenant_id, code) WHERE company_id IS NULL;
CREATE UNIQUE INDEX category_tenant_company_code_uq
    ON finance.category (tenant_id, company_id, code) WHERE company_id IS NOT NULL;
CREATE UNIQUE INDEX category_tenant_global_name_uq
    ON finance.category (tenant_id, lower(name)) WHERE company_id IS NULL;
CREATE UNIQUE INDEX category_tenant_company_name_uq
    ON finance.category (tenant_id, company_id, lower(name)) WHERE company_id IS NOT NULL;

GRANT USAGE ON SCHEMA finance TO amparius_app;
-- Sem DELETE; code/company_id/direction_hint sao imutaveis (nao recebem
-- UPDATE para amparius_app, so INSERT na criacao).
GRANT SELECT, INSERT ON finance.category TO amparius_app;
GRANT UPDATE (name, status, display_order, updated_at, version)
    ON finance.category TO amparius_app;

ALTER TABLE finance.category ENABLE ROW LEVEL SECURITY;
CREATE POLICY category_tenant_isolation ON finance.category
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

-- finance.title ganha a referencia de categoria e a chave de idempotencia da
-- reclassificacao, no mesmo padrao da 0054 (centro de custo).
ALTER TABLE finance.title
    ADD COLUMN category_id uuid,
    ADD COLUMN category_reclass_idempotency_key text;

ALTER TABLE finance.title
    ADD CONSTRAINT title_tenant_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES finance.category (tenant_id, id);

CREATE INDEX title_tenant_category_idx
    ON finance.title (tenant_id, category_id) WHERE category_id IS NOT NULL;

CREATE UNIQUE INDEX title_tenant_category_reclass_key_uq
    ON finance.title (tenant_id, category_reclass_idempotency_key)
    WHERE category_reclass_idempotency_key IS NOT NULL;

GRANT UPDATE (category_id, category_reclass_idempotency_key, updated_at, version)
    ON finance.title TO amparius_app;

-- O trigger compara a categoria contra a EMPRESA DO TITULO (NEW.company_id),
-- nunca contra current_setting('app.company_id') — diferenca deliberada do
-- padrao de finance.cost_center (0047), decidida na ADR 0067 §3.1, porque o
-- escopo de empresa financeiro e resolvido em codigo e pode abranger varios
-- CNPJs numa mesma sessao. Categoria global (company_id NULL) serve a
-- qualquer empresa do titulo. E rede de seguranca: a validacao primaria roda
-- em codigo (403 FINANCE_SCOPE_DENIED) antes de qualquer escrita.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.assert_category_company() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_cat_company uuid;
    v_found boolean;
BEGIN
    IF NEW.category_id IS NULL THEN
        RETURN NEW;
    END IF;

    SELECT true, company_id INTO v_found, v_cat_company
    FROM finance.category
    WHERE tenant_id = NEW.tenant_id AND id = NEW.category_id;

    IF NOT v_found THEN
        RAISE EXCEPTION 'CATEGORY_COMPANY_MISMATCH: categoria inexistente neste tenant'
            USING ERRCODE = 'P0002';
    END IF;

    IF v_cat_company IS NOT NULL
       AND (NEW.company_id IS NULL OR v_cat_company <> NEW.company_id) THEN
        RAISE EXCEPTION 'CATEGORY_COMPANY_MISMATCH: categoria pertence a outra empresa'
            USING ERRCODE = 'P0001';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER title_assert_category_company
    BEFORE INSERT OR UPDATE OF category_id ON finance.title
    FOR EACH ROW EXECUTE FUNCTION finance.assert_category_company();

-- Dominios (identity.domain_value / finance.assert_domain_value, padrao 0003).
INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_category_direction', 'payable', 'A pagar'),
    ('finance_category_direction', 'receivable', 'A receber'),
    ('finance_category_direction', 'both', 'Ambos'),
    ('finance_category_status', 'active', 'Ativa'),
    ('finance_category_status', 'inactive', 'Inativa'),
    ('finance_category_origin', 'seed', 'Padrao do sistema'),
    ('finance_category_origin', 'custom', 'Personalizada'),
    ('finance_category_reclass_reason', 'correcao_cadastro', 'Correcao de cadastro'),
    ('finance_category_reclass_reason', 'mudanca_classificacao', 'Mudanca de classificacao'),
    ('finance_category_reclass_reason', 'categoria_desativada', 'Categoria desativada'),
    ('finance_category_reclass_reason', 'outro', 'Outro');

-- N-4: finance.validate_domains() redefinida a partir do corpo vigente
-- (so a 0003 a define; nenhuma migration posterior a alterou), acrescentando
-- apenas o ramo de 'category'. Os ramos anteriores sao copia literal.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_domains() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'account' THEN PERFORM finance.assert_domain_value('finance_account_type', NEW.type, 'type'); PERFORM finance.assert_domain_value('finance_account_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'cost_center' THEN PERFORM finance.assert_domain_value('finance_cost_center_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'bank_account' THEN PERFORM finance.assert_domain_value('finance_bank_account_kind', NEW.kind, 'kind'); PERFORM finance.assert_domain_value('finance_bank_account_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'title' THEN PERFORM finance.assert_domain_value('finance_title_direction', NEW.direction, 'direction'); PERFORM finance.assert_domain_value('finance_title_status', NEW.status, 'status'); PERFORM finance.assert_domain_value('finance_title_origin', NEW.origin, 'origin');
    ELSIF TG_TABLE_NAME = 'installment' THEN PERFORM finance.assert_domain_value('finance_installment_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'payment' THEN PERFORM finance.assert_domain_value('finance_payment_method', NEW.method, 'method');
    ELSIF TG_TABLE_NAME = 'cash_session' THEN PERFORM finance.assert_domain_value('finance_cash_session_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'cash_movement' THEN PERFORM finance.assert_domain_value('finance_cash_movement_kind', NEW.kind, 'kind');
    ELSIF TG_TABLE_NAME = 'category' THEN PERFORM finance.assert_domain_value('finance_category_direction', NEW.direction_hint, 'direction_hint'); PERFORM finance.assert_domain_value('finance_category_status', NEW.status, 'status'); PERFORM finance.assert_domain_value('finance_category_origin', NEW.origin, 'origin');
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER category_validate_domains
    BEFORE INSERT OR UPDATE OF direction_hint, status, origin ON finance.category
    FOR EACH ROW EXECUTE FUNCTION finance.validate_domains();

-- Semente: 31 categorias globais (desenho #272 §1), fonte unica para criacao
-- de tenant e para o backfill de tenants existentes. SECURITY DEFINER +
-- search_path fixo para rodar sob RLS sem depender de app.tenant_id; N-1:
-- nenhum GRANT EXECUTE a role alguma (so o dono/migrations roda isto,
-- identico ao padrao de identity.seed_rbac_groups).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.seed_categories(p_tenant_id uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = finance, public, pg_temp AS $$
BEGIN
    INSERT INTO finance.category (tenant_id, company_id, code, name, direction_hint, status, origin, display_order)
    VALUES
        -- Compartilhadas (15) — desenho #272 §1 (e3fbf48), tabela canonica
        (p_tenant_id, NULL, 'salarios_encargos', 'Salários e encargos', 'payable', 'active', 'seed', 10),
        (p_tenant_id, NULL, 'aluguel', 'Aluguel', 'payable', 'active', 'seed', 20),
        (p_tenant_id, NULL, 'agua_luz_telefone', 'Água, luz, telefone e internet', 'payable', 'active', 'seed', 30),
        (p_tenant_id, NULL, 'materiais_escritorio', 'Materiais de escritório', 'payable', 'active', 'seed', 40),
        (p_tenant_id, NULL, 'manutencao_predial', 'Manutenção predial', 'payable', 'active', 'seed', 50),
        (p_tenant_id, NULL, 'marketing_publicidade', 'Marketing e publicidade', 'payable', 'active', 'seed', 60),
        (p_tenant_id, NULL, 'impostos_taxas', 'Impostos e taxas', 'payable', 'active', 'seed', 70),
        (p_tenant_id, NULL, 'tarifas_bancarias', 'Tarifas bancárias', 'payable', 'active', 'seed', 80),
        (p_tenant_id, NULL, 'combustivel_veiculos', 'Combustível e veículos', 'payable', 'active', 'seed', 90),
        (p_tenant_id, NULL, 'seguros', 'Seguros', 'payable', 'active', 'seed', 100),
        (p_tenant_id, NULL, 'servicos_terceiros', 'Serviços de terceiros', 'payable', 'active', 'seed', 110),
        (p_tenant_id, NULL, 'vendas_avulsas', 'Vendas avulsas', 'receivable', 'active', 'seed', 120),
        (p_tenant_id, NULL, 'juros_multas_recebidos', 'Juros e multas recebidos', 'receivable', 'active', 'seed', 125),
        (p_tenant_id, NULL, 'outras_receitas', 'Outras receitas', 'receivable', 'active', 'seed', 130),
        (p_tenant_id, NULL, 'outras_despesas', 'Outras despesas', 'payable', 'active', 'seed', 140),
        -- Funerária (7)
        (p_tenant_id, NULL, 'servicos_funerarios', 'Serviços funerários', 'receivable', 'active', 'seed', 200),
        (p_tenant_id, NULL, 'planos_funerarios', 'Planos funerários (assinatura)', 'receivable', 'active', 'seed', 210),
        (p_tenant_id, NULL, 'urnas_caixoes', 'Urnas e caixões', 'payable', 'active', 'seed', 220),
        (p_tenant_id, NULL, 'transporte_funebre', 'Transporte fúnebre', 'payable', 'active', 'seed', 230),
        (p_tenant_id, NULL, 'preparacao_tanatopraxia', 'Preparação e tanatopraxia', 'payable', 'active', 'seed', 240),
        (p_tenant_id, NULL, 'flores_coroas_funeral', 'Flores e coroas (funeral)', 'payable', 'active', 'seed', 250),
        (p_tenant_id, NULL, 'taxas_cartorio_documentos', 'Taxas de cartório e documentos', 'payable', 'active', 'seed', 260),
        -- Cemitério (5)
        (p_tenant_id, NULL, 'venda_jazigos', 'Venda de jazigos e gavetas', 'receivable', 'active', 'seed', 300),
        (p_tenant_id, NULL, 'taxa_manutencao_perpetua', 'Taxa de manutenção perpétua', 'receivable', 'active', 'seed', 310),
        (p_tenant_id, NULL, 'servicos_exumacao_translado', 'Exumação e translado', 'receivable', 'active', 'seed', 320),
        (p_tenant_id, NULL, 'construcao_reforma_jazigo', 'Construção e reforma de jazigo', 'payable', 'active', 'seed', 330),
        (p_tenant_id, NULL, 'jardinagem_limpeza', 'Jardinagem e limpeza de área', 'payable', 'active', 'seed', 340),
        -- Floricultura (4)
        (p_tenant_id, NULL, 'venda_flores_arranjos', 'Venda de flores e arranjos', 'receivable', 'active', 'seed', 400),
        (p_tenant_id, NULL, 'compra_flores_insumos', 'Compra de flores e insumos', 'payable', 'active', 'seed', 410),
        (p_tenant_id, NULL, 'entrega_frete', 'Entrega e frete', 'both', 'active', 'seed', 420),
        (p_tenant_id, NULL, 'refrigeracao_conservacao', 'Refrigeração e conservação', 'payable', 'active', 'seed', 430)
    ON CONFLICT (tenant_id, code) WHERE company_id IS NULL DO NOTHING;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION finance.seed_categories(uuid) FROM PUBLIC, amparius_app;

-- Backfill idempotente nos tenants existentes.
-- +goose StatementBegin
DO $$
DECLARE v_tenant_id uuid;
BEGIN
    FOR v_tenant_id IN SELECT id FROM identity.tenant LOOP
        PERFORM finance.seed_categories(v_tenant_id);
    END LOOP;
END $$;
-- +goose StatementEnd

-- Hook de onboarding (ADR 0067 §7.3 / P1-1): corpo extraido com
-- pg_get_functiondef de um banco migrado ate a 0078 (identico ao commitado
-- nas migrations 0052/0053), com uma linha adicionada apos cada chamada
-- existente a identity.seed_rbac_groups — nenhuma outra linha muda.
-- create_onboarding_without_company NAO ganha a chamada no ramo de replay,
-- pelo mesmo motivo documentado no corpo vigente da funcao para
-- seed_rbac_groups (replay nao reconstroi estado a partir de outra tabela).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding(p_onboarding_key text, p_tenant_name text, p_tenant_document text, p_company_document text, p_company_name text, p_company_kind text, p_establishment_document text, p_establishment_name text, p_street text, p_number text, p_city text, p_state text, p_zip text, p_owner_email text, p_owner_name text)
 RETURNS TABLE(tenant_id uuid, company_id uuid, establishment_id uuid, owner_user_id uuid)
 LANGUAGE plpgsql
 SECURITY DEFINER
 SET search_path TO 'identity', 'public'
AS $function$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_company_id uuid;
    v_establishment_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document, p_company_document,
            p_company_name, p_company_kind, p_establishment_document,
            p_establishment_name, p_street, p_number, p_city, p_state,
            p_zip, p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    -- Serializa somente a mesma chave; não abre uma janela entre o replay e
    -- a criação dos registros vinculados.
    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        -- Replay de uma chave já processada: garante o vínculo mesmo que a
        -- chamada original tenha ocorrido antes desta correção.
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (v_existing.tenant_id, v_existing.owner_user_id, v_existing.company_id)
        ON CONFLICT DO NOTHING;
        -- Replay: garante a semente mesmo se a chamada original precedeu
        -- a migration 0052.
        PERFORM identity.seed_rbac_groups(v_existing.tenant_id);
        PERFORM finance.seed_categories(v_existing.tenant_id);
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.company_id,
            v_existing.establishment_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.company (tenant_id, document, name, kind, status)
    VALUES (v_tenant_id, p_company_document, p_company_name, p_company_kind, 'active')
    RETURNING id INTO v_company_id;

    INSERT INTO identity.establishment (
        tenant_id, company_id, document, name, street, number, city, state, zip,
        is_headquarters, status
    )
    VALUES (
        v_tenant_id, v_company_id, p_establishment_document, p_establishment_name,
        p_street, p_number, p_city, p_state, p_zip, true, 'active'
    )
    RETURNING id INTO v_establishment_id;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.user_company (tenant_id, user_id, company_id)
    VALUES (v_tenant_id, v_owner_user_id, v_company_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, v_company_id, v_establishment_id, v_owner_user_id,
        v_hash
    );

    -- ADR 0056 / #146: a autorização lê user_group, não user_role. O tenant
    -- novo nasce com os grupos-semente e o owner vinculado ao grupo owner.
    PERFORM identity.seed_rbac_groups(v_tenant_id);
    -- #272 / ADR 0067: o tenant novo nasce com as 31 categorias gerenciais
    -- globais do seed.
    PERFORM finance.seed_categories(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_company_id, v_establishment_id,
        v_owner_user_id;
END;
$function$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding_without_company(p_onboarding_key text, p_tenant_name text, p_tenant_document text, p_owner_email text, p_owner_name text)
 RETURNS TABLE(tenant_id uuid, owner_user_id uuid)
 LANGUAGE plpgsql
 SECURITY DEFINER
 SET search_path TO 'identity', 'public'
AS $function$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document,
            p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        -- Replay devolve o resultado registrado e NÃO roda a semente: a
        -- semente reconstruiria user_group a partir de user_role e
        -- ressuscitaria vínculo revogado (mesma classe do P1 da #260-A).
        -- Pela mesma razão, também não reexecuta finance.seed_categories.
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, NULL, NULL, v_owner_user_id, v_hash
    );

    PERFORM identity.seed_rbac_groups(v_tenant_id);
    -- #272 / ADR 0067: tenant sem empresa tambem nasce com as 31 categorias
    -- globais (categoria nao depende de empresa estar cadastrada).
    PERFORM finance.seed_categories(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_owner_user_id;
END;
$function$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding_without_company(p_onboarding_key text, p_tenant_name text, p_tenant_document text, p_owner_email text, p_owner_name text)
 RETURNS TABLE(tenant_id uuid, owner_user_id uuid)
 LANGUAGE plpgsql
 SECURITY DEFINER
 SET search_path TO 'identity', 'public'
AS $function$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document,
            p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, NULL, NULL, v_owner_user_id, v_hash
    );

    PERFORM identity.seed_rbac_groups(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_owner_user_id;
END;
$function$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.create_onboarding(p_onboarding_key text, p_tenant_name text, p_tenant_document text, p_company_document text, p_company_name text, p_company_kind text, p_establishment_document text, p_establishment_name text, p_street text, p_number text, p_city text, p_state text, p_zip text, p_owner_email text, p_owner_name text)
 RETURNS TABLE(tenant_id uuid, company_id uuid, establishment_id uuid, owner_user_id uuid)
 LANGUAGE plpgsql
 SECURITY DEFINER
 SET search_path TO 'identity', 'public'
AS $function$
DECLARE
    v_key text := btrim(p_onboarding_key);
    v_hash char(64);
    v_existing identity.onboarding_request%ROWTYPE;
    v_tenant_id uuid;
    v_company_id uuid;
    v_establishment_id uuid;
    v_owner_user_id uuid;
    v_role_id uuid;
BEGIN
    IF v_key IS NULL OR v_key = '' THEN
        RAISE EXCEPTION 'onboarding_key obrigatoria';
    END IF;

    IF p_owner_email IS NULL OR p_owner_email <> lower(btrim(p_owner_email)) THEN
        RAISE EXCEPTION 'owner_email deve estar normalizado em minusculas';
    END IF;

    v_hash := encode(digest(
        concat_ws(chr(31),
            v_key, p_tenant_name, p_tenant_document, p_company_document,
            p_company_name, p_company_kind, p_establishment_document,
            p_establishment_name, p_street, p_number, p_city, p_state,
            p_zip, p_owner_email, p_owner_name
        ), 'sha256'), 'hex');

    PERFORM pg_advisory_xact_lock(hashtextextended(v_key, 0));

    SELECT * INTO v_existing
      FROM identity.onboarding_request
     WHERE onboarding_key = v_key
     FOR UPDATE;
    IF FOUND THEN
        IF v_existing.request_hash <> v_hash THEN
            RAISE EXCEPTION 'onboarding_key ja usada com payload diferente';
        END IF;
        INSERT INTO identity.user_company (tenant_id, user_id, company_id)
        VALUES (v_existing.tenant_id, v_existing.owner_user_id, v_existing.company_id)
        ON CONFLICT DO NOTHING;
        PERFORM identity.seed_rbac_groups(v_existing.tenant_id);
        RETURN QUERY SELECT v_existing.tenant_id, v_existing.company_id,
            v_existing.establishment_id, v_existing.owner_user_id;
        RETURN;
    END IF;

    v_tenant_id := public.uuidv7();
    PERFORM set_config('app.tenant_id', v_tenant_id::text, true);

    INSERT INTO identity.tenant (id, name, document, regime, status)
    VALUES (v_tenant_id, p_tenant_name, p_tenant_document, 'economic_group', 'active');

    INSERT INTO identity.company (tenant_id, document, name, kind, status)
    VALUES (v_tenant_id, p_company_document, p_company_name, p_company_kind, 'active')
    RETURNING id INTO v_company_id;

    INSERT INTO identity.establishment (
        tenant_id, company_id, document, name, street, number, city, state, zip,
        is_headquarters, status
    )
    VALUES (
        v_tenant_id, v_company_id, p_establishment_document, p_establishment_name,
        p_street, p_number, p_city, p_state, p_zip, true, 'active'
    )
    RETURNING id INTO v_establishment_id;

    INSERT INTO identity.app_user (tenant_id, email, name, status)
    VALUES (v_tenant_id, p_owner_email, p_owner_name, 'pending_auth')
    RETURNING id INTO v_owner_user_id;

    INSERT INTO identity.role (tenant_id, code, name)
    VALUES (v_tenant_id, 'owner', 'Proprietario')
    RETURNING id INTO v_role_id;

    INSERT INTO identity.user_role (tenant_id, user_id, role_id)
    VALUES (v_tenant_id, v_owner_user_id, v_role_id);

    INSERT INTO identity.user_company (tenant_id, user_id, company_id)
    VALUES (v_tenant_id, v_owner_user_id, v_company_id);

    INSERT INTO identity.onboarding_request (
        onboarding_key, tenant_id, company_id, establishment_id, owner_user_id,
        request_hash
    )
    VALUES (
        v_key, v_tenant_id, v_company_id, v_establishment_id, v_owner_user_id,
        v_hash
    );

    PERFORM identity.seed_rbac_groups(v_tenant_id);

    RETURN QUERY SELECT v_tenant_id, v_company_id, v_establishment_id,
        v_owner_user_id;
END;
$function$;
-- +goose StatementEnd

DROP FUNCTION finance.seed_categories(uuid);

DELETE FROM identity.domain_value WHERE domain_code IN (
    'finance_category_direction', 'finance_category_status',
    'finance_category_origin', 'finance_category_reclass_reason');

DROP TRIGGER category_validate_domains ON finance.category;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION finance.validate_domains() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'account' THEN PERFORM finance.assert_domain_value('finance_account_type', NEW.type, 'type'); PERFORM finance.assert_domain_value('finance_account_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'cost_center' THEN PERFORM finance.assert_domain_value('finance_cost_center_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'bank_account' THEN PERFORM finance.assert_domain_value('finance_bank_account_kind', NEW.kind, 'kind'); PERFORM finance.assert_domain_value('finance_bank_account_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'title' THEN PERFORM finance.assert_domain_value('finance_title_direction', NEW.direction, 'direction'); PERFORM finance.assert_domain_value('finance_title_status', NEW.status, 'status'); PERFORM finance.assert_domain_value('finance_title_origin', NEW.origin, 'origin');
    ELSIF TG_TABLE_NAME = 'installment' THEN PERFORM finance.assert_domain_value('finance_installment_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'payment' THEN PERFORM finance.assert_domain_value('finance_payment_method', NEW.method, 'method');
    ELSIF TG_TABLE_NAME = 'cash_session' THEN PERFORM finance.assert_domain_value('finance_cash_session_status', NEW.status, 'status');
    ELSIF TG_TABLE_NAME = 'cash_movement' THEN PERFORM finance.assert_domain_value('finance_cash_movement_kind', NEW.kind, 'kind'); END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER title_assert_category_company ON finance.title;
DROP FUNCTION finance.assert_category_company();

REVOKE UPDATE (category_id, category_reclass_idempotency_key, updated_at, version)
    ON finance.title FROM amparius_app;

DROP INDEX finance.title_tenant_category_reclass_key_uq;
DROP INDEX finance.title_tenant_category_idx;

ALTER TABLE finance.title
    DROP CONSTRAINT title_tenant_category_fk,
    DROP COLUMN category_reclass_idempotency_key,
    DROP COLUMN category_id;

DROP POLICY category_tenant_isolation ON finance.category;

REVOKE UPDATE (name, status, display_order, updated_at, version)
    ON finance.category FROM amparius_app;
REVOKE SELECT, INSERT ON finance.category FROM amparius_app;

DROP INDEX finance.category_tenant_company_name_uq;
DROP INDEX finance.category_tenant_global_name_uq;
DROP INDEX finance.category_tenant_company_code_uq;
DROP INDEX finance.category_tenant_global_code_uq;

DROP TABLE finance.category;
