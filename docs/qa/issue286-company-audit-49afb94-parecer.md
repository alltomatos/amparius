# Reteste da #286 — Trilha de cadastro de empresa — 49afb94

**REPROVADO para merge.** O P1 de privacidade foi fechado. A revalidação ainda não garante o critério de rejeitar uma escrita quando a revogação é confirmada entre a última leitura de permissões e o primeiro INSERT. A suíte cobre revogação enquanto o cadastro aguarda a trava. A janela restante é um achado por leitura do código.

Revisei `49afb94f232b6fbfbae3e6529acbaa09a19e75ce` sobre `8e972e2` em worktree isolado e PostgreSQL 16 novo, com `amparius_app` sem SUPERUSER ou BYPASSRLS. A publicação em hml segue condicionada ao saneamento e ao smoke.

## Correlação, origem e integridade

- **P1 fechado.** Reexecutei o HTTP autenticado com os dois formatos de correlação fornecidos pelo cliente, incluindo replay com outro valor e tentativa rejeitada com 400. Nenhum valor enviado apareceu na trilha. O catálogo contém `correlation_id uuid NOT NULL DEFAULT uuidv7()` e não tem `request_id`. Matriz e filial receberam correspondência própria do servidor. O replay e o erro preservaram a identidade e a contagem do evento da matriz. A garantia vale para a trilha. A correlação externa continua disponível nos logs existentes.
- **Origem.** JSON com `origin` foi rejeitado com 400. Query e cabeçalho com outros valores não mudaram a origem `api`. A suite do repositório rejeitou origem textual fora do enum e manteve a contagem de eventos.
- **Função.** `SECURITY DEFINER`, `search_path=identity, public`, ACL da função com dono e aplicação, sem `PUBLIC`, e sem INSERT direto para a aplicação. Testei, com o papel de aplicação, estabelecimento de outra empresa do mesmo tenant usando o tipo correto e estabelecimento matriz usado como filial. Ambos deram `42501` sem novo evento. Dois cadastros concorrentes válidos de filial no mesmo tenant criaram dois estabelecimentos. Somados à matriz, houve três eventos pareados e três UUIDs de correlação distintos. [Migration 0072](../../migrations/0072_identity_company_registration_audit.sql).

## P2 — A revogação ainda pode passar após a leitura da permissão

Na matriz, a transação adquire a trava de cadastro, lê a permissão com `SELECT EXISTS` e só então insere. O teste sincronizado da entrega, que reexecutei, confirma a negativa quando a revogação já está confirmada **antes** dessa leitura. Também confirmei, com outra fixture, que uma reconcessão confirmada enquanto o cadastro espera a trava resulta em uma matriz e um evento.

A consulta de permissões não bloqueia os vínculos ou concessões lidos. A trava é usada no cadastro de matriz. Na filial, o repositório começa pela consulta de autorização e segue para outras leituras e a escrita, sem a mesma trava. Essas sequências não impedem que uma revogação confirme depois da consulta e antes da escrita. O teste sincronizado atual não observa esse intervalo. O código transacional também não filtra `record_scope`, embora o autorizador HTTP rejeite a concessão isolada `own`. O segundo ponto é uma divergência por inspeção, sem reprodução HTTP. [Registro de empresa e filial](../../internal/modules/identity/company_registration.go#L218) · [Revalidação](../../internal/modules/identity/company_registration.go#L475) · [Autorizador por empresa](../../internal/platform/auth/effective_permission.go#L138).

**Aceite:** definir e implementar uma ordem verificável entre revogação e escrita na matriz e na filial. Para o critério solicitado, se a revogação puder confirmar antes do primeiro INSERT, a escrita deve terminar com 403 e zero mutações. A política deve conservar a mesma interpretação de escopo do autorizador HTTP. Cobrir reconcessão durante espera e distinguir revogação antes da leitura da ocorrida após a leitura.

## Atomicidade e rollback

- Forcei falha ao inserir o evento e, em outra rodada, falha ao fechar a idempotência após o evento. Ambas reverteram empresa, estabelecimento, vínculo, evento e chave. Os dois cadastros concorrentes válidos também confirmaram a correspondência entre escrita e evento.
- Em base vazia, `72 → 70 → 72` passou. Com um evento sintético, o down para 71 abortou com `P0001`; a versão ficou em 72 e o evento intacto. O CSV antes e depois do aborto foi idêntico. Restaurei a cópia em tabela de arquivo descartável e comparei os dez campos. Exportar preserva evidência, mas o down continua bloqueado enquanto houver evento na tabela original. A execução não prova o procedimento de arquivamento em hml.
- Testei a versão reescrita da 0072 em banco novo. A informação de que a versão anterior nunca foi publicada veio do encaminhamento. A execução não verificou o histórico de hml.

## Comandos e saídas

Trechos da execução local. As sondagens temporárias foram removidas e o candidato foi restaurado após os testes.

```text
goose -dir migrations validate
[exit 0]
goose -dir migrations up
OK   0072_identity_company_registration_audit.sql
goose: successfully migrated database to version: 72
amparius_app | rolsuper=f | rolbypassrls=f

go test -p 1 ./internal/modules/identity ./cmd/api -run '^TestCompany286' -count=1 -v
--- PASS: TestCompany286AuditTrail (0.37s)
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.54s)

# Mesmo comando com sondagens adicionais
company286_retest_qa_test.go:67: reconcessão confirmada enquanto aguardava a trava; estabelecida antes da revalidação
company286_retest_qa_test.go:90: empresa divergente com tipo correto e tipo incompatível rejeitados com 42501
company286_retest_qa_test.go:118: dois cadastros de filial concorrentes: 2 filiais; matriz + filiais = 3 eventos pareados e 3 correlações distintas
--- PASS: TestCompany286QARetest (0.31s)
company286_http_audit_test.go:170: origem JSON 400; query/header ignorados no sucesso; correlação nova é UUIDv7 e replay/erro preservam o evento

go test -p 1 ./internal/modules/identity -run '^TestCompany286QAAtomicRetest$' -count=1 -v
qa49_atomic_test.go:42: falha INSERT em company_registration_audit: empresa/estabelecimento/vínculo/evento/chave = 0/0/0/0/0
qa49_atomic_test.go:42: falha UPDATE em group_mutation_idempotency: empresa/estabelecimento/vínculo/evento/chave = 0/0/0/0/0
--- PASS: TestCompany286QAAtomicRetest (0.40s)

goose -dir migrations down-to 70
goose: no migrations to run. current version: 70
goose -dir migrations up-to 72
goose: successfully migrated database to version: 72
correlation_id | uuid | uuidv7() | NO
goose -dir migrations down-to 71
ERROR: reversao da 0072 bloqueada: existem eventos de auditoria; preserve/exporte a trilha antes do rollback (SQLSTATE P0001)
goose: version 72
CSV antes/depois idêntico: cabeçalho e 1 evento, 10 campos
preserved_events = 1
COPY (SELECT * FROM identity.company_registration_audit ORDER BY id) TO STDOUT WITH CSV HEADER
COPY public.qa49_archive FROM STDIN WITH CSV HEADER
COPY 1
CSV restaurado em tabela de arquivo descartável: 1 evento, 10 campos idênticos

go test -p 1 ./internal/modules/identity/... ./internal/platform/auth/... ./internal/platform/http/... ./internal/modules/help/... ./cmd/api -count=1
ok  	github.com/alltomatos/amparius/internal/modules/identity	35.652s
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.737s
ok  	github.com/alltomatos/amparius/internal/platform/http	2.202s
ok  	github.com/alltomatos/amparius/internal/modules/help	1.585s
ok  	github.com/alltomatos/amparius/cmd/api	2.314s

go build -o <temporário> ./cmd/api
go vet ./internal/modules/identity/... ./cmd/api
git diff --check 8e972e2..49afb94
[exit 0, sem saída]
gofmt <arquivo> comparado ao original com finais de linha normalizados
[5 arquivos idênticos]

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```
