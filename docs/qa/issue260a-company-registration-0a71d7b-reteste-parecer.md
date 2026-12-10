# Parecer de reteste #260-A — `0a71d7b`

**REPROVADO para merge.** A fronteira de execução da função de upgrade foi corrigida. O down da 0070 apaga permissões previamente concedidas e remove uma sexta combinação, `auditor:write`, que o up jamais insere. A falha foi reproduzida em PostgreSQL descartável a partir da versão 69.

Revisão de 10/12/2026 no head local `0a71d7b` sobre `cc25fc8`, na branch `feat/fin-ui-00-company-registration`. A branch segue ausente do remoto e a main consultada permanece em `f9435e7`. O único arquivo alterado desde `cc25fc8` é a 0070. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [Parecer anterior](issue260a-company-registration-cc25fc8-reteste-parecer.md)

## As três hipóteses

1. **Papel de migração que não é dono das tabelas — falha condicional confirmada.** Clonei a base populada em 69 e preparei um papel de migração separado, sem `SUPERUSER` nem `BYPASSRLS`, autorizado a criar a função e substituir a semente. Mantive `identity.tenant` e `identity.group_permission` com o dono original. O up falhou com **42704** ao varrer tenants sob RLS sem contexto de tenant. O Goose confirmou que a base ficou em 69. Com o papel proprietário usado no ensaio principal, o up passou. O pipeline versionado inicializa o PostgreSQL e roda Goose com o mesmo `POSTGRES_ADMIN_USER`, o cenário equivalente ao ensaio que passou. O papel efetivo na VPS não foi inspecionado. Antes de publicar, conferir que a migração usa a identidade proprietária ou um papel com os privilégios administrativos esperados. [Bootstrap](../../deploy/staging/bootstrap.sh#L29) · [Compose](../../deploy/staging/docker-compose.yml#L6)
2. **Grupo fora da lista ou duplicado — hipótese refutada nos casos testáveis.** Criei um grupo-semente com código diferente e um `admin` não-semente em outro tenant. Ambos permaneceram sem concessões de Empresa em todas as etapas. Um segundo `admin` no mesmo tenant foi recusado pela restrição `access_group_tenant_code_uq`, SQLSTATE 23505. O tenant de referência recebeu as cinco concessões previstas, os vínculos permaneceram idênticos e a revogação continuou válida. [Restrição de unicidade](../../migrations/0049_identity_rbac_groups.sql#L23) · [Filtro do up](../../migrations/0070_identity_company_permission_seed.sql#L214)
3. **Down com concessões manuais — falha confirmada e bloqueante.** Na versão 69, gravei `admin:read` e `auditor:write`, globais e `all`, em grupos-semente. Guardei os IDs das duas linhas. O up preservou ambas. O down removeu as duas. Para `auditor:write`, o predicado gera uma combinação a mais que o up, independentemente de proveniência. Para `admin:read`, o up reconheceu a linha existente e deixou de inserir, mas o down apagou a linha original. O risco é evitável: a migration pode registrar somente IDs inseridos pelo up e usar esse registro no rollback. O estado atual da tabela, isoladamente, não distingue a autoria de concessões idênticas. [Predicado do down](../../migrations/0070_identity_company_permission_seed.sql#L263)

**Aceite para novo reteste.** Alinhar as cinco combinações por grupo e ação. Preservar concessões manuais existentes e remover somente as inseridas pela 0070. Repetir o ciclo com registro manual de combinação coincidente e de `auditor:write`, além de grupo não-semente, código diferente e vínculo revogado. Preservar o comportamento monotônico de `permission_version`. A reescrita in-place da 0070 continua cabível enquanto as únicas execuções forem em bancos descartáveis, conforme o parecer anterior.

## P1 e P3 anteriores

- **P1 fechado.** O catálogo mostrou `prosecdef=f`, `app_exec=f`, `public_exec=f` e `migration_exec=t`. A função executa com os privilégios do chamador e o papel de aplicação não tem permissão de execução. [ACL da função](../../migrations/0070_identity_company_permission_seed.sql#L238)
- **P3 fechado.** O `permission_version` do owner passou de 10 → 12 → 14 → 16 no ciclo. Os vínculos mantiveram o mesmo hash, e a definição da semente voltou ao mesmo hash da versão 69 depois do down. A atualização do contador invalida permissões em cache conforme os gatilhos existentes.

## Comandos e saídas

PostgreSQL 16 descartável. A base limpa foi migrada até 70 e reexecutada após down para 69. A segunda base foi preenchida em 69 com usuários global, restrito, revogado e comum, grupos-semente e não-semente e as duas concessões manuais. A terceira base foi clonada da segunda ainda em 69 para o ensaio de executor não proprietário. Os testes de identidade usaram `amparius_app` sem privilégios elevados.

```text
goose -dir migrations validate                              exit 0
goose -dir migrations postgres <limpo-dono> up                versão 70
goose -dir migrations postgres <limpo-dono> down-to 69        versão 69
goose -dir migrations postgres <limpo-dono> up                versão 70
INSERT INTO identity.company DEFAULT VALUES, como amparius_app
ERROR: 42501: permission denied for table company

goose -dir migrations postgres <populado-dono> up-to 69     versão 69
teste de unicidade do código admin no mesmo tenant
ERROR: 23505: duplicate key value violates unique constraint "access_group_tenant_code_uq"

goose -dir migrations postgres <clone-nao-proprietario> up
ERROR ... unrecognized configuration parameter "app.tenant_id" (SQLSTATE 42704)
NONOWNER_UP_EXIT=1
goose -dir migrations postgres <clone-admin> version
goose: version 69

goose -dir migrations postgres <populado-dono> up              versão 70
goose -dir migrations postgres <populado-dono> down-to 69      versão 69
goose -dir migrations postgres <populado-dono> up              versão 70

Etapa        Empresa/normal  Grupos fora da lista  IDs manuais preservados  pver
BEFORE_69     0               0                    admin:read,auditor:write  10
UP_70         5               0                    admin:read,auditor:write  12
DOWN_69       0               0                    []                        14
UP_70_AGAIN   5               0                    []                        16

prosecdef | app_exec | public_exec | migration_exec | proacl
f         | f        | f           | t              | {postgres=X/postgres}
md5 da semente, BEFORE_69 e DOWN_69: f50c6084f3bd91961ad6fe4d946dac1b
md5 de vínculos, todas as etapas: 023755b5e313b6a1c8aec5fa49092420

go test ./internal/modules/identity -run TestCompany01 -count=1
ok github.com/alltomatos/amparius/internal/modules/identity 2.816s
go test ./internal/modules/identity/... -count=1 -json
IDENTITY_EXIT=0, 194 testes aprovados, 0 SKIP, 46.334s
go test ./internal/platform/auth/... ./cmd/api ./internal/modules/party -run 'TestNormalizeCNPJ|TestAUTH01D1|TestRequire' -count=1
ok auth 1.956s, cmd/api 1.157s, party 0.287s
go build ./...                                               exit 0
go vet ./...                                                 exit 0
gofmt comparado com finais de linha normalizados              7/7
git diff --check bda3f84 0a71d7b                             exit 0
npm run help:check
HELP_OK: 31 páginas, índice 3927 bytes gzip, desktop validado pelo manifesto.
```

Os testes focados mantiveram os resultados de escrita, matriz apta, idempotência, validação de CNPJ e permissões no resolvedor. A base limpa terminou com zero tenants de teste. A publicação em HML continua separada e depende do follow-up de auditoria/HTTP real, do saneamento e do smoke. Primeiro login e bloqueio central seguem na #260-A2. Sem commit, alteração no código candidato, merge ou deploy.
