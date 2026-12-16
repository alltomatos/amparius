# Liberação do backend da etapa 3 da #272

**Backend liberado para publicação e homologação em HML no commit `d825dbc`.** O reteste dirigido fecha o P2 de validação de rótulos do parecer anterior. A revisão foi limitada à correção desse P2 e ao gate local. [Parecer anterior](financeiro-272-backend-etapa3-re-revisao-c612b8d-2026-12-16.md)

- **Reprodução em PostgreSQL 16.16.** O POST e o PATCH rejeitaram o rótulo sintético `Á 202620272028` com `400 VALIDATION_ERROR`. As contagens de categorias e auditorias e o rótulo e versão da categoria existente permaneceram iguais. A regressão também passou para dígitos Unicode, NUL, `@` e excesso de runas. Rótulos acentuados válidos foram criados com 201 e retornados com 200 no replay. [Regressão HTTP](../../internal/modules/finance/category_integration_test.go#L194)
- **Validação e documentação aderentes.** POST e PATCH validam antes da escrita. A regra combina a contagem ASCII da guarda SQL com a classificação Unicode do validador Go. Nenhuma das guardas foi alterada, e o catálogo do banco confirmou o trigger de auditoria habilitado. ADR e contrato descrevem as duas condições de 400. [Validação Go](../../internal/modules/finance/category.go#L260) · [Guarda SQL](../../migrations/0025_outbox_payload_guard.sql#L93) · [ADR](../adr/0067-categorias-gerenciais-titulos.md#L536) · [Contrato](../contracts/finance-titles-payments-v1.md#L197)
- **NEEDS EVIDENCE para o Líder na publicação.** O CI/CD deve registrar o papel aplicador, os donos das funções de onboarding, o backup anterior às migrações e o smoke no ambiente alvo. Nesta rodada, o papel usado pela aplicação foi verificado em banco descartável. A criação automática de títulos por Funeral e Plano continua como pendência de produto já documentada. [Procedimento de HML](../adr/0067-categorias-gerenciais-titulos.md#L644) · [Pendência de automação](../adr/0067-categorias-gerenciais-titulos.md#L783)

## Gate local reexecutado

PostgreSQL 16.16 descartável em loopback, com migrações até 0080. Papéis `amparius_app` e `amparius_control_app` sem SUPERUSER/BYPASSRLS.

```text
gofmt -l <Go de c612b8d..d825dbc>           [sem saída, exit 0]
git diff --check c612b8d..d825dbc           [sem saída, exit 0]
npm --prefix web/staging/app run help:check
HELP_OK: 37 páginas, índice 4827 bytes gzip, desktop validado pelo manifesto.

goose: successfully migrated database to version: 80
audit_log_detail_guard: tgenabled O

go test -v ./internal/modules/finance -run '^(TestCategoryCRUDPostgres|TestTitleCategoryPostgres|TestOnboardingSeedCategoriesPostgres)$' -count=1
--- PASS: TestCategoryCRUDPostgres (1.01s)
--- PASS: TestOnboardingSeedCategoriesPostgres (0.88s)
--- PASS: TestTitleCategoryPostgres (6.26s)
ok      github.com/alltomatos/amparius/internal/modules/finance  8.439s

go test ./internal/modules/finance -count=1
ok      github.com/alltomatos/amparius/internal/modules/finance  131.570s
go build ./... exit 0
go vet ./... exit 0
Contêiner descartável removido
```

HML ficou fora desta rodada. O parecer segue sem commit.
