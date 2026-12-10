-- Amparius: corrige o P1 de atualizacao da 0070 (parecer de reteste #260-A).
-- A 0070 reaplicou identity.seed_rbac_groups em todos os tenants; essa funcao
-- tambem reconstroi identity.user_group a partir de identity.user_role e, com
-- isso, ressuscitou vinculo global revogado (o fluxo normal apaga o vinculo
-- efetivo e preserva o papel legado).
--
-- Forward-only: 0069 e 0070 nao sao editadas. Esta migration:
--   1) remove os vinculos globais que a 0070 recriou a partir de user_role;
--   2) concede identity.company:read/write aos grupos-semente existentes por
--      uma funcao propria de upgrade, sem tocar na lista de membros;
--   3) mantem identity.seed_rbac_groups como esta, porque create_onboarding
--      ainda depende dela para vincular o owner de um tenant NOVO (semente de
--      tenant novo != upgrade de tenant existente).
--
-- Os vinculos recriados pela 0070 sao identificaveis: foram inseridos na
-- mesma transacao da migration (assigned_at = transaction_timestamp()) e o
-- goose grava goose_db_version.tstamp na mesma transacao. O projeto grava
-- tempo em UTC (AGENTS.md), e o goose roda nessa mesma sessao; por isso a
-- comparacao normaliza assigned_at para UTC. Vinculos legitimos criados no
-- onboarding usam a mesma transacao de user_role e continuam intactos;
-- vinculos atribuidos pela aplicacao usam identity.assign_user_group e
-- gravam assigned_by, excluido do filtro.

-- +goose Up

-- 1) Desfaz o vínculo global ressuscitado pela 0070.
-- +goose StatementBegin
DO $$
DECLARE
    v_deleted integer;
BEGIN
    DELETE FROM identity.user_group AS ug
    USING identity.access_group AS ag,
          identity.role AS r,
          identity.user_role AS ur
    WHERE ug.company_id IS NULL
      AND ug.assigned_by IS NULL
      AND ag.tenant_id = ug.tenant_id
      AND ag.id = ug.group_id
      AND ag.system_group
      AND r.tenant_id = ug.tenant_id
      AND r.code = ag.code
      AND ur.tenant_id = ug.tenant_id
      AND ur.user_id = ug.user_id
      AND ur.role_id = r.id
      AND EXISTS (
          SELECT 1
            FROM goose_db_version AS gv
           WHERE gv.version_id = 70
             AND ug.assigned_at = (gv.tstamp AT TIME ZONE 'UTC')
      );
    GET DIAGNOSTICS v_deleted = ROW_COUNT;
    RAISE NOTICE 'identity 0071: % vinculo(s) global(is) recriado(s) pela 0070 removido(s)', v_deleted;
END;
$$;
-- +goose StatementEnd

-- 2) Concede somente as permissoes novas aos grupos-semente existentes,
--    preservando a lista de membros (nenhuma escrita em user_group).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.grant_company_permissions(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
DECLARE
    v_perm record;
BEGIN
    IF p_tenant_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id obrigatorio';
    END IF;

    PERFORM 1 FROM identity.tenant WHERE id = p_tenant_id FOR UPDATE;

    FOR v_perm IN
        SELECT g.id AS group_id, p.module_code, p.action
          FROM (VALUES
              ('owner', 'identity.company', 'read'),
              ('owner', 'identity.company', 'write'),
              ('admin', 'identity.company', 'read'),
              ('admin', 'identity.company', 'write'),
              ('auditor', 'identity.company', 'read')
          ) AS p(group_code, module_code, action)
          JOIN identity.access_group AS g
            ON g.tenant_id = p_tenant_id AND g.code = p.group_code
    LOOP
        INSERT INTO identity.group_permission
            (tenant_id, group_id, module_code, action, company_id, record_scope)
        SELECT p_tenant_id, v_perm.group_id, v_perm.module_code, v_perm.action, NULL, 'all'
        WHERE NOT EXISTS (
            SELECT 1 FROM identity.group_permission AS gp
            WHERE gp.tenant_id = p_tenant_id AND gp.group_id = v_perm.group_id
              AND gp.module_code = v_perm.module_code AND gp.action = v_perm.action
              AND gp.company_id IS NULL AND gp.record_scope = 'all'
        )
        ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
            DO NOTHING;
    END LOOP;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.grant_company_permissions(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.grant_company_permissions(uuid) TO amparius_app;

-- 3) Aplica o upgrade aos tenants existentes (só as concessões novas).
-- +goose StatementBegin
DO $$
DECLARE
    v_tenant_id uuid;
BEGIN
    FOR v_tenant_id IN SELECT id FROM identity.tenant LOOP
        PERFORM identity.grant_company_permissions(v_tenant_id);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- Remove apenas as concessões que esta migration introduziu. Vínculos
-- removidos no Up não são recriados: a revogação é o estado correto.
DELETE FROM identity.group_permission AS gp
USING identity.access_group AS ag
WHERE gp.tenant_id = ag.tenant_id
  AND gp.group_id = ag.id
  AND ag.system_group
  AND ag.code IN ('owner', 'admin', 'auditor')
  AND gp.module_code = 'identity.company';

REVOKE ALL ON FUNCTION identity.grant_company_permissions(uuid) FROM PUBLIC, amparius_app;
DROP FUNCTION identity.grant_company_permissions(uuid);
