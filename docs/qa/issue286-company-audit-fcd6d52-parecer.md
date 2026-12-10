# Reteste da #286 — Ordem entre revogação e cadastro — fcd6d52

**APROVADO COM RESSALVAS para merge.** O P2 anterior foi fechado nos casos de revogação por remoção da concessão que autoriza matriz e filial. A publicação em hml segue condicionada ao saneamento e ao smoke.

Revisei `fcd6d52c1a177378d5f90576615936e46d01ab6c` sobre `49afb94` em worktree isolado. Usei PostgreSQL 16 descartável migrado do zero até 72, com `amparius_app` sem SUPERUSER, BYPASSRLS ou concessões temporárias.

## Ordem observada

Pausei o primeiro INSERT de idempotência com um gatilho temporário de teste. Nesse ponto, o cadastro já tinha adquirido a trava do tenant e concluído a leitura da permissão com `FOR SHARE`. Usei `pg_blocking_pids` para observar as duas dependências: o cadastro aguardava o gatilho de teste e a revogação aguardava a transação de cadastro. A revogação continuou bloqueada até a liberação. O cadastro confirmou escrita e evento e só depois a revogação pôde concluir. O resultado se repetiu em matriz e filial. A janela em que a revogação poderia confirmar antes do INSERT, apontada no parecer anterior, não se reproduziu. [Implementação](../../internal/modules/identity/company_registration.go#L479).

O teste da entrega também passou para revogação confirmada enquanto a escrita ainda espera a trava do tenant. Nesse caso o cadastro foi negado. A sondagem de mudanças rápidas durante a espera confirmou que a leitura vê o último estado confirmado: revoga → reconcede → revoga deu zero empresa, evento e chave. Com reconcessão final, deu uma empresa, um evento e uma chave.

## Contenção, timeout e escopo

- **Mesmo tenant:** duas filiais simultâneas concluíram com dois estabelecimentos, dois eventos e correlações distintas. A suíte também executou a corrida de primeira matriz. Matriz e filial adquirem trava do tenant, depois a leitura com `FOR SHARE` e então iniciam a escrita. Nenhum deadlock ocorreu nas rodadas executadas.
- **Tenants diferentes:** a escrita em B concluiu com A ainda esperando. O contexto de A expirou em 900 ms, deixando zero empresa, evento e chave. Após liberar a trava, repetir com a mesma chave concluiu. Esse prazo foi imposto pela sondagem Go. A configuração de timeout da operação via HTTP e a contenção com carga de hml continuam sem medição.
- **Paridade:** testei com autenticação real e usuário vinculado a A e B. Uma concessão global em grupo cujo vínculo valia em A permitiu o cadastro em A e negou B. Com `all` global e `own` em A coexistindo, A seguiu autorizada. Apenas `own` foi rejeitado por HTTP com 403 `RECORD_SCOPE_UNSUPPORTED` e pelo repositório sem evento. A leitura do código confirma que a matriz usa o caso de concessão e vínculo globais, e a filial aplica o filtro pela empresa-alvo nos dois. [Contrato](../../docs/contracts/identity-company-v1.md) · [Autorizador HTTP](../../internal/platform/auth/effective_permission.go#L138).
- **Ressalva operacional:** a trava por tenant usa `hashtext` de 32 bits. Os dois tenants testados avançaram independentemente. Colisão de chave e efeitos sob carga de tenants diferentes permanecem possíveis, sem evidência nas rodadas. A execução cobre as combinações de cadastro e revogação descritas, além da regressão das suítes locais.

## Privacidade e integridade

Reexecutei CNPJ sintético em texto e em UUID no cabeçalho de correlação, inclusive com valor diferente no replay e tentativa rejeitada. Os valores do cliente ficaram fora da trilha. Cada evento recebeu UUIDv7 do servidor. JSON com origem livre retornou 400. Cabeçalho e query não alteraram a origem `api`. Replay preservou identidade e contagem. A suíte SQL voltou a rejeitar o par de empresa/estabelecimento divergente e o tipo de estabelecimento incompatível. A migration 0072 permaneceu igual neste diff.

## Comandos e saídas

Saídas abreviadas. Os testes adicionais foram temporários e os arquivos do candidato foram restaurados. A primeira tentativa da sondagem de pausa encontrou erro de sintaxe no gatilho criado pelo teste. Corrigi a delimitação SQL no teste e reexecutei com sucesso.

```text
goose -dir migrations validate
[exit 0]
goose -dir migrations up
OK   0072_identity_company_registration_audit.sql
goose: successfully migrated database to version: 72
amparius_app | rolsuper=f | rolbypassrls=f

go test -p 1 ./internal/modules/identity ./cmd/api -run '^TestCompany286' -count=1 -v
--- PASS: TestCompany286AuditTrail (0.37s)
--- PASS: TestCompany286RevocationOrder (1.48s)
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.72s)

# Mesmo comando com a sondagem adicional e rodada HTTP com os dois escopos
revogação aguardou transação após FOR SHARE; escrita e evento confirmados antes da revogação, eventos pareados=1
revogação aguardou transação após FOR SHARE; escrita e evento confirmados antes da revogação, eventos pareados=2
--- PASS: TestCompany286QABarrier (0.51s)
--- PASS: TestCompany286QABarrier/filial=false (0.24s)
--- PASS: TestCompany286QABarrier/filial=true (0.27s)
B concluiu enquanto A esperava; A expirou sem dado ou chave e aceitou retry com a mesma chave
revoga/reconcede/revoga antes de liberar: 0/0/0
revoga/reconcede/revoga/reconcede antes de liberar: 1/1/1
origem JSON 400; query/header ignorados no sucesso; correlação nova é UUIDv7 e replay/erro preservam o evento
grupo com concessão global, vínculo de grupo em A, usuário vinculado a A e B
all global e own específico coexistem, prevalece all no vínculo de A

go test -p 1 ./internal/modules/identity/... ./internal/platform/auth/... ./internal/platform/http/... ./internal/modules/help/... ./cmd/api -count=1
ok  github.com/alltomatos/amparius/internal/modules/identity  36.431s
ok  github.com/alltomatos/amparius/internal/platform/auth     1.714s
ok  github.com/alltomatos/amparius/internal/platform/http     2.164s
ok  github.com/alltomatos/amparius/internal/modules/help      1.675s
ok  github.com/alltomatos/amparius/cmd/api                    2.476s

go build -o <temporário> ./cmd/api
go vet ./internal/modules/identity/... ./cmd/api
git diff --check 49afb94..fcd6d52
[exit 0, sem saída]
gofmt <arquivo> comparado ao original com finais de linha normalizados
[4 arquivos idênticos]

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```
