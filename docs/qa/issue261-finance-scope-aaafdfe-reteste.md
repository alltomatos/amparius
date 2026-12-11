# Reteste da #261 — escopo de CNPJ no Financeiro — aaafdfe

**Revisão vigente para merge:** a branch passou a apontar para `869aead`, que equivale a `aaafdfe` com os P3 de teste e o ajuste do ADR 0065. [Parecer do `869aead`](issue261-finance-scope-869aead-parecer.md).

**Aprovado com ressalvas para merge. A publicação em hml continua bloqueada até a #261-A2.** Os dois P2 do parecer anterior estão fechados e provados sob RBAC persistido: a decisão de aprovação responde exatamente como pedido inexistente quando o pedido está fora do escopo financeiro (404, mesmo código, mensagem, corpo e cabeçalhos), o `403 COMPANY_NOT_ALLOWED` só aparece para pedido visível de empresa diferente da ativa, e a composição dev voltou a funcionar sem abrir caminho em produção. As ressalvas são de teste e cobertura (P3), não de comportamento. O P1 de publicação — rotas de Caixa sem escopo por requisição — permanece e foi reproduzido neste commit.

Revisei `aaafdfe` sobre `1eecea9`, em checkout limpo, PostgreSQL 16.16 descartável e migrations até 0073 com `amparius_app` `rolsuper=f`/`rolbypassrls=f`. Rodei build, vet, gofmt, goose, gate de ajuda, as suítes citadas e uma sondagem própria com o handler montado por `buildHandler`, login real, permissões persistidas em `identity.group_permission` e escopo persistido em `identity.user_finance_scope`. Parecer local, sem commit, merge ou publicação.

## P2 do parecer anterior — fechados

- **P2-1 fechado — a decisão não revela existência de pedido fora do escopo.** Com sessão restrita a B e empresa ativa B, pedidos de A dos três tipos (`payment_release`, `cash_close`, `cash_batch`) e um ID inexistente devolveram o mesmo `404 FINANCE_REFERENCE_NOT_FOUND`, com o mesmo corpo (`{"code":"FINANCE_REFERENCE_NOT_FOUND","details":{},"message":"referência financeira não encontrada neste tenant"}`) e os mesmos cabeçalhos (`Cache-Control: no-store`, `Content-Type: application/json; charset=utf-8`, `X-Content-Type-Options: nosniff`); `X-Request-Id` e `X-Trace-Id` são identificadores por requisição nos dois casos, e o `traceId` do corpo é único por chamada. Tempo médio de 15 amostras: 44,46 ms fora do escopo x 44,03 ms inexistente, sem sinal utilizável. Pedido do próprio solicitante fora do escopo também respondeu igual a inexistente, o que prova que a autoaprovação não é checada antes da visibilidade. O repositório, com escopo restrito vazio, devolve `ErrNotFound`. Nenhuma negativa gravou decisão, auditoria de sucesso (`action='finance.payment.approval_decided'`) ou outbox; as três contagens ficaram em 0.
- **P2-1, o 403 preservado.** Com escopo global e empresa ativa B, os três pedidos de A devolveram `403 COMPANY_NOT_ALLOWED`. Com `approve_cash` retirado do RBAC persistido do ator, o `cash_close` visível de A passou a `403 PERMISSION_DENIED` antes do handler, enquanto o `payment_release` visível seguiu em `403 COMPANY_NOT_ALLOWED` — prova de que o `kind` real é resolvido, não o fallback. Aprovação de outro tenant continuou `404`: a RLS do tenant filtra a linha mesmo quando o predicado explícito de tenant é removido (mutação M12), então não há vazamento cross-tenant.
- **P2-1, restrito vazio no HTTP.** Sem nenhum CNPJ visível, pedido existente de A e ID inexistente devolveram `403 FINANCE_SCOPE_DENIED` idênticos (corpo e cabeçalhos), negados pelo middleware de escopo antes do handler.
- **P2-2 fechado — dev voltou a funcionar e produção continua fechada.** Na montagem dev (`Env=development` + `EnableDevOnboarding=true`), GET e POST de título, criação de parcela e GET do detalhe responderam 200/201/201/200 no handler efetivamente montado. Produção devolveu 404 em `/_dev/finance/titles`. Só a flag (`EnableDevOnboarding=true` com `Env=production`) devolveu 404, e só o ambiente (`Env=development` sem a flag) devolveu 404: o marcador de escopo dev é fixo na composição dev e não vem de configuração, variável ou header. As rotas autenticadas `/v1/finance` na montagem dev continuam restritas — o título de A não apareceu na lista da sessão restrita a B e o detalhe negou com `403 FINANCE_SCOPE_DENIED` —, então a injeção não vaza para o caminho com token. As três chamadas de `finance.ApprovalAuthenticatedRoutes` no repositório passam um resolvedor; sem ele a rota falha fechado (503).

## O que ainda bloqueia publicação (P1, inalterado)

O commit não toca o código de Caixa. Reproduzi o P1 neste SHA: sessão de caixa da empresa A, criada sob o tenant da sessão restrita a B, respondeu `200` em `GET /v1/finance/cash-sessions/{id}` e apareceu na listagem de `/v1/finance/cash-sessions`. As 19 rotas de Caixa seguem o recorte da #261-A2, sem escopo por requisição. Publicação e fechamento da #261 continuam dependentes da A2 e do smoke em hml.

## Matriz de rotas

Contei as rotas autenticadas montadas por `finance.AuthenticatedRoutes` + `finance.ApprovalAuthenticatedRoutes`: **33 padrões**, idênticos aos de `1eecea9` (o diff não altera nenhum `Pattern`). O recorte de Caixa continua **19 rotas**: 6 de `cash-sessions`, 1 de `cash-movements`, 3 de `cash-points` e 9 de `cash-batches` (a rota `cash-flow` não entra no recorte). Matriz de 33 e recorte de 19 seguem valendo.

## Mutações

Cada mutação foi aplicada isoladamente no checkout descartável e executada contra a sondagem com RBAC persistido. A base limpa passou.

| Mutação | Resultado |
| --- | --- |
| M1 — `ApprovalKind` restrito ignora a empresa | Falhou: com `approve_cash` ausente, pedido de A virou 403 `PERMISSION_DENIED` x 404. |
| M2 — decisão checa empresa ativa antes da visibilidade | Falhou: pedido de A = 403 `COMPANY_NOT_ALLOWED` x 404. |
| M3 — negação de escopo vira `ErrFinanceScopeDenied` | Falhou: 403 `FINANCE_SCOPE_DENIED` x 404. |
| M4 — remove a checagem de escopo da decisão | Falhou: 403 `COMPANY_NOT_ALLOWED` x 404. |
| M5 — `decisionPermission` usa escopo global fixo | Falhou: mesmo vazamento do M1, 403 x 404. |
| M6 — dev injeta escopo restrito vazio | Falhou: POST dev = 500. |
| M7 — remove o wrapper de escopo dev | Falhou: GET dev = 500. |
| M8 — escopo dev só com header | Falhou: POST dev = 500 sem o header. |
| M9 — autoaprovação antes da visibilidade | Falhou: 403 `SELF_APPROVAL_NOT_ALLOWED` x 404. |
| M10 — sem resolução do `kind` | Falhou: `cash_close` sem `approve_cash` virou `COMPANY_NOT_ALLOWED` em vez de `PERMISSION_DENIED`. |
| M11 (minha) — corpo do 404 fora do escopo com mensagem própria | Falhou: mensagem "pedido fora do escopo financeiro" x "referência financeira não encontrada". |
| M12 (minha) — `ApprovalKind` global sem filtro de tenant | Não detectada: a RLS do tenant continua ocultando a linha. Defesa em profundidade, não lacuna. |

As definições M1–M10 do Engenheiro não vieram discriminadas no brief; as doze acima são as que executei, cobrindo cada invariante novo do commit. **NEEDS EVIDENCE:** se o Líder quiser o confronto com a lista exata dele, preciso do enunciado de cada M1–M10.

## Ressalvas (P3, não bloqueiam merge)

- **A asserção de auditoria do teste novo é vazia.** `TestApprovalDecisionScopeHTTP` conta `audit.log` com `action='finance.approval.decided'`, que é o `event_type` do outbox; a ação real do `audit.AppendTx` é `finance.payment.approval_decided` (`approval_repository.go:455`). A contagem dá 0 antes e depois por não existir a ação filtrada. **Aceite:** usar a ação real e provar com mutação que a asserção falha se a auditoria for gravada.
- **A remoção de `internal/modules/finance/http_integration_test.go` perdeu cobertura específica.** O teste removido exercitava o handler dev contra Postgres em contas, baixa com replay, movimento de caixa e lançamento, o isolamento entre tenants no handler dev (tenant B recebe 404/lista vazia) e o guarda de papel `amparius_app` sem `BYPASSRLS`. `http_test.go` cobre as mesmas rotas dev com dublês; o guarda de papel segue em outros testes de integração, mas o isolamento do handler dev contra banco real ficou sem teste. **Aceite:** reintroduzir o isolamento entre tenants no teste de wiring (segundo tenant por header, lista vazia/404) ou um teste dev equivalente.
- **A suíte versionada ainda prova a equivalência só com gate de permissões simulado.** A prova com RBAC persistido e login real está nesta sondagem, não no repositório. **Aceite:** levar um caso de decisão com token real e grupo persistido para `cmd/api` ou `finance`.
- **Observação, sem ação:** cada decisão resolve o escopo duas vezes (no `PermissionFunc` e no middleware). Não há cache e não há divergência; apenas custo.

## Comandos e saídas locais

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
goose: successfully migrated database to version: 73
go build ./...                          exit=0
go vet ./...                            exit=0
go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity \
  ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 17.616s | ok identity 57.224s | ok auth 1.766s | ok http 2.107s | ok cmd/api 3.784s
test_exit=0

go test -count=1 -v ./internal/modules/finance -run '^TestApprovalDecisionScopeHTTP$'
--- PASS: TestApprovalDecisionScopeHTTP (0.72s)
go test -count=1 -v ./cmd/api -run '^TestFinanceScopeWiringBothHandlerMounts$'
--- PASS: TestFinanceScopeWiringBothHandlerMounts (0.84s)

gofmt: 7 arquivos alterados, 0 divergências após normalizar CRLF
goose -dir migrations validate         exit=0
node scripts/help/build.mjs --check    exit=0
HELP_OK: 32 páginas, índice 4052 bytes gzip, desktop validado pelo manifesto.
git diff --check 1eecea9 aaafdfe       exit=0
```

```text
# Sondagem com handler de buildHandler, login real e RBAC persistido
prefixo /v1/finance: 33 rotas; recorte de Caixa: 19
sessão ativa empresa B; financeCompanyIds=[<B>]
restrito B/payment_release: IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
restrito B/cash_close:      IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
restrito B/cash_batch:      IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
restrito B/autoaprovação fora do escopo: IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
tempo médio: fora do escopo=44.46ms inexistente=44.03ms (n=15)
repositório restrito vazio: ErrNotFound confirmado
dev: /v1/finance restrito a B (lista sem título de A, detalhe 403 FINANCE_SCOPE_DENIED)
global/payment_release visível de outra empresa: 403 COMPANY_NOT_ALLOWED
global/cash_close visível de outra empresa:      403 COMPANY_NOT_ALLOWED
global/cash_batch visível de outra empresa:      403 COMPANY_NOT_ALLOWED
global: aprovação de outro tenant = 404 FINANCE_REFERENCE_NOT_FOUND
global/cash_close visível sem approve_cash: 403 PERMISSION_DENIED (kind real resolvido)
global/outro tenant sem approve_cash: IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
restrito vazio: IGUAL 403 FINANCE_SCOPE_DENIED
restrito B/cash_close sem approve_cash: IGUAL 404 FINANCE_REFERENCE_NOT_FOUND
contagens inalteradas: decisões=0 auditoria=0 outbox=0
A2: GET sessão de A sob escopo restrito B = 200; listagem contém a sessão: true
dev: GET/POST título, parcela e detalhe OK; produção, flag-sozinha e env-sozinha = 404
```

## Respostas ao Líder

- **(a) Merge:** este commit está liberado para merge, com as ressalvas P3 acima.
- **(b) Publicação:** continua bloqueada até a #261-A2 e o smoke em hml; o P1 de Caixa foi reproduzido neste SHA.
- **(c) Matriz:** os 33 padrões e o recorte de 19 rotas de Caixa seguem valendo, sem alteração de rota neste commit.
