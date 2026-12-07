# Segunda empresa de homologação

O cenário usa uma empresa fictícia no tenant da conta de teste, para validar o vínculo explícito pela aplicação. Use o ID da empresa atual e o ID do tenant da sessão autenticada para conferir o alvo antes de qualquer escrita.

## Pré-checagem

No PostgreSQL da célula de homologação, execute em uma sessão autorizada:

```sql
BEGIN READ ONLY;
SET LOCAL ROLE amparius_app;
SELECT current_user,
       has_table_privilege(current_user, 'identity.company', 'SELECT') AS can_select,
       has_table_privilege(current_user, 'identity.company', 'INSERT') AS can_insert,
       row_security_active('identity.company') AS rls_active;
ROLLBACK;
```

Em 07/12/2026 a saída em hml foi `amparius_app|t|f|t`. O papel da aplicação precisa de um mecanismo autorizado de provisionamento para inserir a empresa sob RLS.

## Procedimento executado em 07/12/2026

Execute o SQL com `psql -X -At -v ON_ERROR_STOP=1` na célula de hml, usando a conexão administrativa do Goose. O papel efetivo foi `amparius`. A escrita foi restrita pelo `tenant_id` identificado no vínculo existente. Para reutilizar, substitua os IDs, o nome e o documento fictício pelo cenário autorizado.

```sql
BEGIN ISOLATION LEVEL SERIALIZABLE;
SELECT tenant_id FROM identity.user_company
WHERE user_id = '01a24b92-a74a-766b-bbdd-1556209d105f'
  AND company_id = '01a22c81-126f-79fd-b311-35eedbce124c'
\gset
SELECT current_user, set_config('app.tenant_id', :'tenant_id', true);
SELECT pg_advisory_xact_lock(hashtextextended(:'tenant_id' || ':hml-filial', 0));
SELECT id FROM identity.company WHERE tenant_id = :'tenant_id' AND name = U&'Amparius Filial Homologa\00E7\00E3o';
INSERT INTO identity.company (tenant_id, document, name, kind, status)
SELECT c.tenant_id, 'fixture-hml-filial-0712', U&'Amparius Filial Homologa\00E7\00E3o', c.kind, 'active'
FROM identity.company c WHERE c.tenant_id = :'tenant_id' AND c.id = '01a22c81-126f-79fd-b311-35eedbce124c'
AND NOT EXISTS (SELECT FROM identity.company WHERE tenant_id = :'tenant_id' AND name = U&'Amparius Filial Homologa\00E7\00E3o')
ON CONFLICT (tenant_id, document) DO NOTHING;
SELECT id, tenant_id, name FROM identity.company WHERE tenant_id = :'tenant_id' ORDER BY created_at, id;
SELECT count(*) AS new_company_links FROM identity.user_company uc JOIN identity.company c ON c.tenant_id=uc.tenant_id AND c.id=uc.company_id WHERE uc.tenant_id = :'tenant_id' AND c.name = U&'Amparius Filial Homologa\00E7\00E3o';
COMMIT;
```

A primeira execução retornou `INSERT 0 1` e a repetição retornou `INSERT 0 0`. Ambas confirmaram duas empresas no tenant `01a22c81-1252-7e43-bb12-d82b415917f4` e zero vínculos com a filial `01a251b9-ea82-73f7-b753-07952b798226`. O aprovador recebeu HTTP 200 com uma empresa em `GET /v1/companies`.

O teste com duas empresas na sessão do owner depende do vínculo explícito pelo Testador. A consulta de `GET /v1/companies` usa `identity.user_company` também para o owner.

## Restauração do vínculo global do proprietário em 07/12/2026

Comando executado na VPS com o papel de migração `amparius`:

```sh
docker exec -i staging-postgres-1 psql -U amparius -d amparius -X -At -v ON_ERROR_STOP=1
```

```sql
BEGIN ISOLATION LEVEL SERIALIZABLE;
SELECT current_user, set_config('app.tenant_id', '01a22c81-1252-7e43-bb12-d82b415917f4', true);
SELECT 'before', ug.user_id, g.code, g.name, COALESCE(ug.company_id::text, 'NULL') FROM identity.user_group ug JOIN identity.access_group g ON (g.tenant_id,g.id)=(ug.tenant_id,ug.group_id) WHERE ug.tenant_id=current_setting('app.tenant_id')::uuid AND ug.user_id='01a22c81-128b-7000-aa5b-966cbcf7d264' ORDER BY g.code;
SELECT 1 / ((current_user='amparius' AND EXISTS (SELECT FROM identity.access_group WHERE tenant_id=current_setting('app.tenant_id')::uuid AND id='01a238df-9092-770d-99ae-f48eff6fa690' AND code='owner'))::int);
INSERT INTO identity.user_group AS ug (tenant_id,user_id,group_id,company_id)
VALUES (current_setting('app.tenant_id')::uuid,'01a22c81-128b-7000-aa5b-966cbcf7d264','01a238df-9092-770d-99ae-f48eff6fa690',NULL)
ON CONFLICT (tenant_id,user_id,group_id) DO UPDATE SET company_id=NULL
WHERE ug.company_id='01a251b9-ea82-73f7-b753-07952b798226';
SELECT 1 / ((EXISTS (SELECT FROM identity.user_group WHERE tenant_id=current_setting('app.tenant_id')::uuid AND user_id='01a22c81-128b-7000-aa5b-966cbcf7d264' AND group_id='01a238df-9092-770d-99ae-f48eff6fa690' AND company_id IS NULL))::int);
SELECT 'after', ug.user_id, g.code, g.name, COALESCE(ug.company_id::text, 'NULL') FROM identity.user_group ug JOIN identity.access_group g ON (g.tenant_id,g.id)=(ug.tenant_id,ug.group_id) WHERE ug.tenant_id=current_setting('app.tenant_id')::uuid AND ug.user_id='01a22c81-128b-7000-aa5b-966cbcf7d264' ORDER BY g.code;
COMMIT;
```

O comando retornou `INSERT 0 1` e `COMMIT`. A PK `(tenant_id, user_id, group_id)` exigiu substituir o escopo da filial pelo global no mesmo vínculo. Uma repetição preserva o vínculo global pelo filtro do UPSERT. RLS, grants e demais usuários ficaram intactos.

```text
before|01a22c81-128b-7000-aa5b-966cbcf7d264|owner|Proprietario|01a251b9-ea82-73f7-b753-07952b798226
after|01a22c81-128b-7000-aa5b-966cbcf7d264|owner|Proprietario|NULL
```

Em sessões autenticadas separadas, com o `companyId` da original e da filial, o login, `GET /v1/companies` e `GET /v1/users/me/visible-modules` retornaram HTTP 200. A lista continha as duas empresas e os módulos retornados foram `identity`, `party`, `catalog` e `finance` em ambas.
