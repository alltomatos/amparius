# Preflight — migration 0047 (centro de custo por CNPJ)

Registro operacional do parecer do Analista de Sistemas de 01/12/2026 sobre a
issue #141. **Não é migration e não altera schema**: é a checagem obrigatória
antes de publicar a 0047 em homologação.

A migration financeira, ainda inédita em bancos compartilhados, mudou de
`0046_finance_cost_center_company.sql` para `0047_finance_cost_center_company.sql`.
A `0046_identity_app_user_locale.sql` da main ocupa a versão anterior.

## Motivo

No banco de desenvolvimento local existia uma linha `goose_db_version` com
`version_id = 47` **sem arquivo de migration correspondente e sem nenhum
objeto criado**. O reparo correto foi remover a linha e aplicar a 0047 real
(não havia centros de custo, sem impacto em dados). O risco que importa é em
hml: se a mesma linha fantasma existir, o goose **pula a 0047** e o schema fica
sem `company_id`, sem política e sem trigger, silenciosamente. Hoje nada quebra
porque nenhum código de produção usa centro de custo, mas a fatia de margem e a
issue #142 quebrariam depois, com diagnóstico confuso.

## Checagens (rodar no banco alvo, antes do deploy)

```sql
-- 1) versão esperada antes da 0047
SELECT max(version_id) FROM goose_db_version;                     -- esperado 46

-- 2) a coluna ainda não pode existir
SELECT count(*) FROM information_schema.columns
 WHERE table_schema = 'finance' AND table_name = 'cost_center'
   AND column_name = 'company_id';                                 -- esperado 0

-- 3) tenants que fariam a 0047 falhar (centro sem empresa ativa)
SELECT cc.tenant_id, count(*) FROM finance.cost_center cc
 WHERE NOT EXISTS (
     SELECT 1 FROM identity.company c
     WHERE c.tenant_id = cc.tenant_id
       AND c.status = 'active'
       AND c.deleted_at IS NULL
 )
 GROUP BY 1;                                                       -- esperado: nenhuma linha
```

Se o item 3 retornar linhas, **não publicar**: a migration falha de propósito
em vez de inventar CNPJ. Regularize o cadastro de empresa daquele tenant primeiro.

## Reparo da linha fantasma (somente se confirmado)

Se `max(version_id) = 47` e o item 2 retornar `0`, confirme também a ausência
da política `cost_center_tenant_company_isolation`, do trigger
`title_assert_cost_center_company` e das FKs `cost_center_tenant_company_fk` e
`title_tenant_cost_center_fk`. Estando tudo ausente, remova **apenas a linha**
e reaplique:

```sql
DELETE FROM goose_db_version WHERE version_id = 47;
```

Depois rode `goose -dir migrations postgres '<dsn>' up` e repita as três
checagens — o resultado esperado é versão 47, coluna presente e zero linhas no
item 3 (a consulta 3 agora deve ser reinterpretada: centros já migrados todos
com empresa). Nunca editar a migration 0047 (AGENTS.md §8) e nunca conceder
`BYPASSRLS` ao papel da aplicação para contornar o preflight.

## Responsável

Especialista CI/CD e Deploy, antes de qualquer publicação em `hml.amparius.com`.
Produção (`app.amparius.com`) só entra quando a pessoa decidir colocar em
produção. Sem push/deploy durante a validação do Líder e do Analista.
