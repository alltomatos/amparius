# Parecer de reteste #260-A — `3edbeaf`

**APROVADO COM RESSALVAS. Merge liberado.** A 0070 preservou os quatro IDs de concessões manuais e retirou somente as nove concessões criadas no upgrade. A ressalva é operacional: se um administrador apagar o registro antes do down, a migração volta à versão 69 e deixa as concessões novas no banco. O caminho normal passou com o registro íntegro, e o papel da aplicação não tem acesso à tabela.

Revisão de 10/12/2026 em checkout isolado do head local `3edbeaf` sobre `0a71d7b`. O delta altera somente a 0070. A branch continua ausente do remoto, com `main` em `f9435e7`. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [Parecer anterior](issue260a-company-registration-0a71d7b-reteste-parecer.md) · [Migration 0070](../../migrations/0070_identity_company_permission_seed.sql)

## Reteste do rollback normal

Usei PostgreSQL 16 descartável com uma base limpa e uma base populada em 69. Havia três tenants sintéticos. O primeiro tinha owner global, admin restrito, admin revogado e operador. O segundo tinha três concessões manuais de Empresa nos grupos admin, auditor e manager. O terceiro tinha um admin não-semente homônimo com concessão manual. Comparei as quatro linhas manuais por ID e ação após cada etapa.

- O up criou nove concessões, cinco no primeiro tenant e quatro no segundo. As nove linhas do registro correspondiam aos IDs, tenants e grupos efetivamente gravados.
- O down removeu as nove concessões novas e a tabela de registro. Preservou os quatro IDs manuais e todos os vínculos, incluindo a restrição e a revogação. Restaurou o MD5 da definição anterior da semente.
- O segundo up recriou o registro e as nove concessões. O `permission_version` evoluiu de 10 → 12 → 14 → 16 no ciclo, preservando a monotonicidade prevista.

## Tentativas de falha

| Ensaio | Resultado observado |
| --- | --- |
| **Registro truncado manualmente antes do down** | Em clone da versão 70, o proprietário truncou a tabela. O down encerrou com sucesso, restaurou a semente e removeu a tabela, mas deixou **9 concessões da 0070 sem registro de origem** no banco em versão 69. As quatro linhas manuais também foram preservadas. A perda do registro não é detectada pelo down. |
| **Up reaplicado sem down** | No caminho oficial, `goose up` informou que não havia migrations pendentes e a base ficou idêntica. Em seguida, executei deliberadamente o bloco Up por `psql --single-transaction`. O PostgreSQL recusou a criação de uma segunda tabela com **42P07** e desfez a transação. Permaneceram os nove registros e as quatro concessões manuais, sem duplicação. |
| **Up interrompido após uma concessão registrada** | Em clone limpo em 69, injetei uma falha SQL antes do segundo INSERT, depois de confirmar uma linha no registro dentro da transação. Goose encerrou com **P0001**. A base continuou em 69, sem a tabela, com zero concessões novas, contador inicial e mesma definição da semente. Após remover a injeção, o up passou e criou as nove concessões. O ensaio comprova rollback transacional a partir de erro SQL durante a execução. |

## Registro e condições de publicação

O nome qualificado `identity.company_permission_upgrade_log` estava livre no catálogo da versão 69 do ensaio. Não localizei outro uso do nome fora da 0070 no repositório. Nenhuma inspeção de catálogo foi feita em HML.

O registro contém IDs técnicos de concessão, tenant e grupo, mais a data. RLS está ativo, sem políticas permissivas. O catálogo indicou acesso apenas do proprietário. O papel normal da aplicação recebeu **42501** em SELECT e INSERT e não possui permissão de TRUNCATE. Um papel de teste descartável com privilégio de leitura e sem BYPASSRLS viu zero linhas nos dois contextos de tenant. O ensaio foi revertido. A visibilidade administrativa do proprietário faz parte da operação da migração.

**Manter o registro como artefato permanente do schema a partir da versão 70 enquanto o down estiver disponível.** Ele integra o estado necessário para o rollback e os backups. Em caso de perda ou suspeita de alteração, restaurar ou reconciliar os IDs a partir de evidência confiável antes de executar o down. Uma tabela vazia pode ser legítima em uma base cujo up não criou concessões, então o total zero, isoladamente, não comprova truncamento.

A publicação é separada do merge. Continua dependente do follow-up de auditoria e HTTP com principal real, do saneamento de HML e do smoke. O Líder confirma com CI/CD qual identidade executa Goose na VPS antes de publicar. O primeiro login e o bloqueio central dos módulos seguem na #260-A2.

## Comandos e saídas locais

```text
goose -dir migrations validate                             exit 0
goose -dir migrations postgres <limpo> up                  versão 70
goose -dir migrations postgres <limpo> down-to 69          versão 69
goose -dir migrations postgres <limpo> up                  versão 70
goose -dir migrations postgres <populado> up-to 69         versão 69
SELECT to_regclass('identity.company_permission_upgrade_log') IS NULL
t
goose -dir migrations postgres <populado> up               versão 70
log_rows | exact_matches | tenants
9        | 9             | 2
goose -dir migrations postgres <populado> up
goose: no migrations to run. current version: 70
psql --single-transaction -f - -v ON_ERROR_STOP=1 < bloco-up
ERROR: 42P07: relation "company_permission_upgrade_log" already exists
RAW_UP_EXIT=3
goose -dir migrations postgres <populado> down-to 69       versão 69
goose -dir migrations postgres <populado> up               versão 70

Estado                         Registro  Novas  Manuais originais  pver
BEFORE_69                      false     0      4                  10
UP_70                          true      9      4                  12
UP_REAPPLY_NO_DOWN             true      9      4                  12
AFTER_RAW_UP_REJECTED           true      9      4                  12
DOWN_69                        false     0      4                  14
UP_70_AGAIN                    true      9      4                  16
DOWN_WITH_TRUNCATED_LOG        false     9      4                  16
md5 da semente, BEFORE_69 e DOWN_69: f50c6084f3bd91961ad6fe4d946dac1b
md5 de vínculos, todas as etapas: 86fd5dd72676aceeafdee6bc60aeba03

TRUNCATE identity.company_permission_upgrade_log, como proprietário, só no clone
TRUNCATE TABLE
goose -dir migrations postgres <clone-truncado> down-to 69
goose: no migrations to run. current version: 69

goose -dir migrations postgres <clone-falha> up
ERROR: QA injected stop after 1 already logged grant(s) (SQLSTATE P0001)
FAULT_UP_EXIT=1
goose -dir migrations postgres <clone-falha> version
goose: version 69
log=false, novas=0, manuais=4, pver=10
[após remover o gatilho de ensaio]
goose -dir migrations postgres <clone-falha> up
goose: successfully migrated database to version: 70
log=true, novas=9, manuais=4, pver=12

relrowsecurity | policies | app_select | app_insert | app_truncate | public_select
t              | 0        | f          | f          | f            | f
SELECT/INSERT como amparius_app: ERROR 42501 em ambos
SELECT com papel de teste sujeito a RLS: visible_normal=0, visible_manual=0

go test ./internal/modules/identity -run TestCompany01 -count=1
ok github.com/alltomatos/amparius/internal/modules/identity 2.813s
go test ./internal/modules/identity/... -count=1 -json
194 casos aprovados, 0 SKIP, 46.36s
go test ./internal/platform/auth/... ./cmd/api ./internal/modules/party -run 'TestNormalizeCNPJ|TestAUTH01D1|TestRequire' -count=1
ok auth 1.980s, cmd/api 1.138s, party 0.269s
go build ./...                                     BUILD_OK
go vet ./...                                       VET_OK
git diff --check bda3f84 3edbeaf                   exit 0
npm run help:check
HELP_OK: 31 páginas, índice 3927 bytes gzip, desktop validado pelo manifesto.
```

A base limpa terminou com zero tenants. Sem alterações no código candidato, commit, push, merge ou deploy.
