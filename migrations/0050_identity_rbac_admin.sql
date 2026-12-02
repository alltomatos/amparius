-- Amparius: administração de grupos/usuários no RBAC e vínculo de grupo no
-- convite (ADR 0056, RBAC-01B / #146).
-- Forward-only: as migrations 0048/0049 não são editadas.

-- +goose Up

-- 1) Convite continua funcionando depois do RBAC-01B: identity.create_invite
--    (migration 0042) grava identity.user_role, mas a autorização passou a ler
--    identity.user_group. Esta função deriva os vínculos de grupo a partir dos
--    papéis já gravados, de forma idempotente — o mesmo código de papel vira o
--    grupo-semente de mesmo code (migration 0048).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION identity.link_user_groups_from_roles(p_tenant_id uuid, p_user_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = identity, public
AS $$
BEGIN
    IF p_tenant_id IS NULL OR p_user_id IS NULL THEN
        RAISE EXCEPTION 'tenant_id e user_id obrigatorios';
    END IF;

    INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
    SELECT p_tenant_id, p_user_id, g.id, NULL
      FROM identity.user_role AS ur
      JOIN identity.role AS r
        ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
      JOIN identity.access_group AS g
        ON g.tenant_id = ur.tenant_id AND g.code = r.code
     WHERE ur.tenant_id = p_tenant_id
       AND ur.user_id = p_user_id
    ON CONFLICT (tenant_id, user_id, group_id) DO NOTHING;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION identity.link_user_groups_from_roles(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.link_user_groups_from_roles(uuid, uuid) TO amparius_app;

-- 2) Permissões finas de administração de acesso (as mesmas do grupo
--    access_manager, criado na 0048) para owner/admin, e somente leitura para
--    auditor — ADR 0056 §2: "Owner/admin continuam com acesso amplos e podem
--    administrar grupos, usuários e vínculos" e "Auditor lê, sem escrita".
--    O gatilho de group_permission da 0048 já incrementa permission_version de
--    quem pertence a esses grupos na mesma transação.
INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
SELECT g.tenant_id, g.id, p.module_code, p.action, NULL, 'all'
  FROM identity.access_group AS g
  JOIN (VALUES
      ('identity.group', 'read'), ('identity.group', 'write'),
      ('identity.user', 'read'), ('identity.user', 'write'),
      ('identity.user_group', 'read'), ('identity.user_group', 'write'),
      ('identity.group_permission', 'read'), ('identity.group_permission', 'write')
  ) AS p(module_code, action) ON true
 WHERE g.system_group
   AND g.code IN ('owner', 'admin')
ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
    DO NOTHING;

INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
SELECT g.tenant_id, g.id, p.module_code, p.action, NULL, 'all'
  FROM identity.access_group AS g
  JOIN (VALUES
      ('identity.group', 'read'),
      ('identity.user', 'read'),
      ('identity.user_group', 'read'),
      ('identity.group_permission', 'read')
  ) AS p(module_code, action) ON true
 WHERE g.system_group
   AND g.code = 'auditor'
ON CONFLICT (tenant_id, group_id, module_code, action, company_id, record_scope)
    DO NOTHING;

-- +goose Down
DELETE FROM identity.group_permission AS gp
 USING identity.access_group AS g
 WHERE gp.tenant_id = g.tenant_id
   AND gp.group_id = g.id
   AND g.system_group
   AND g.code IN ('owner', 'admin', 'auditor')
   AND gp.company_id IS NULL
   AND gp.record_scope = 'all'
   AND gp.module_code IN (
       'identity.group', 'identity.user', 'identity.user_group', 'identity.group_permission'
   );

DROP FUNCTION IF EXISTS identity.link_user_groups_from_roles(uuid, uuid);
