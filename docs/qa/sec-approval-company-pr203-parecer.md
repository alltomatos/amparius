# Parecer — SEC-APPROVAL-COMPANY (PR #203)

- **Revisado**: branch `fix/sec-approval-company`, commit `de646c4` (sobre
  `main` `3e11d1e`, merge do PR #202).
- **Veredito: APROVADO.**
- **Escopo**: código lido linha a linha (não só o relato); `go build`/`go vet`
  executados por mim; testes automatizados do pacote `finance` **não pude
  executar** nesta sessão por falha de rede local do Docker Desktop
  (detalhe na seção "Não verificado").

## 1) O código faz o que o commit descreve

`approval_repository.go` (`DecideApproval`): após carregar `approval` por
`tenant_id` + `id` (RLS, inalterado), a nova checagem é a **primeira**
decisão de negócio, antes da autoaprovação:

```go
if approval.CompanyID != decidedByCompanyID {
    return ErrCompanyNotAllowed
}
if approval.RequestedBy == decidedBy {
    return ErrSelfApprovalNotAllowed
}
```

`decidedByCompanyID` chega da assinatura nova de `DecideApproval(ctx,
approvalID, decidedBy, decidedByCompanyID uuid.UUID, decision, note string)`.
Em `approval_http.go`, `decideApproval` passa `principal.CompanyID` — a
empresa ativa do token, nunca o corpo da requisição — confirmando a mesma
fonte que `ResolveEffectivePermission` já usa para resolver
`finance:approve_*` (ADR 0056 §1). Isso fecha exatamente a divergência que eu
tinha apontado no parecer do PR #202 (Q1): a permissão já era por empresa; a
decisão agora também é.

`writeApprovalServiceError` mapeia `ErrCompanyNotAllowed` para `403
COMPANY_NOT_ALLOWED`, no mesmo padrão dos outros erros de domínio do pacote.

## 2) Casos pedidos pelo Líder — verificados no diff e nos testes

| Caso | Evidência |
| --- | --- |
| Mesma empresa → decide normalmente | fluxo antigo preservado; teste já existente `TestApproval_FIN03C` decide com `companyA` e segue para `approved`. |
| Outra empresa do mesmo tenant → 403 | novo bloco em `approval_integration_test.go`: cria `companyOther` no mesmo `tenantA`, chama `DecideApproval(..., companyOther, ...)`, exige `ErrCompanyNotAllowed`, e **confirma por consulta direta** que `finance.approval_decision` ficou com `count=0` — ou seja, a checagem é mesmo antes de qualquer gravação, não só um erro cosmético pós-commit. |
| Outro tenant → sem vazamento | teste pré-existente mantido: `ctxB` com UUIDs aleatórios continua `ErrNotFound` (404), porque RLS nem deixa a linha ser lida — o novo código não muda esse caminho (a comparação de empresa só roda depois do `SELECT ... FOR UPDATE` ter encontrado a linha). |
| Autoaprovação ainda bloqueada | teste mantido, só passou a receber `companyA` (a empresa correta) para isolar o que está sendo testado — não mascara a checagem de empresa com um company_id errado. |
| Replay idempotente inalterado | `DecideApproval` não participa do caminho de idempotência de pagamento (`SettlePayableInstallment`/chave de idempotência); a checagem nova é só na decisão da aprovação, upstream disso. Nenhum teste de idempotência de pagamento foi tocado neste commit. |
| `cash_batch` e demais `kind` | `cash_batch_integration_test.go` e `cash_batch_http_test.go` foram ajustados para passar `companyA` (ou a stub de teste, que ignora o parâmetro) em toda chamada a `DecideApproval` — `cash_close`, `cash_batch` e o cenário offline (`offlineApproval`) todos continuam decidindo com sucesso porque usam a empresa certa. Nenhuma dessas chamadas testa explicitamente o 403 por empresa, mas também não precisam: a checagem está no repositório, compartilhada por todos os `kind`, e já está coberta uma vez em `TestApproval_FIN03C`. |

## 3) 403 não vaza existência de pedido de outra empresa

A ordem documentada no novo contrato (`existência → empresa →
autoaprovação → já decidido`) é a mesma do código. Como a tabela
`finance.approval` já tem `company_id` visível para quem lista via `GET
/v1/finance/approvals` (ela **não filtra por empresa**, conforme o próprio
contrato admite em "Não filtra por company_id nem por kind"), o 403 não
revela nada que o aprovador não pudesse já ver na listagem — ele já sabe que
o pedido existe e de qual empresa é, só não pode decidi-lo. Isso é
consistente e não é uma nova superfície de enumeração: a lista já expõe
`company_id` de todo o tenant; a decisão agora apenas aplica a mesma
fronteira.

## 4) Testes de `cash_batch_*` não foram enfraquecidos

Revisei as 6 linhas alteradas em `cash_batch_integration_test.go` e a 1 em
`cash_batch_http_test.go`: em todos os casos a mudança é estritamente
**adicionar o parâmetro `companyA`** (ou, no stub HTTP, aceitar o novo
parâmetro na assinatura sem usá-lo) — nenhuma asserção foi removida,
afrouxada ou teve seu valor esperado alterado. `companyA` já existia nesses
testes antes deste commit (usada para criar o título, a sessão, etc.); o
commit só a propaga para a chamada de `DecideApproval`.

## 5) Contrato versionado

`docs/contracts/finance-approvals-v1.md` (novo) descreve exatamente o
comportamento do código: ordem de checagem, tabela de erros, e a ressalva
explícita de que a checagem de empresa é "independente de tenant" (tenant
continua resolvido por RLS, inalterado). Também documenta — corretamente —
que `GET /v1/finance/approvals` não filtra por empresa (mitigação só de
exibição no cliente, §3.2 do desenho do PR #202), o que é coerente com o que
realmente está implementado. Pequeno erro de digitação não bloqueante:
"davolviam" → "devolviam".

## 6) Impacto em clientes que hoje decidem entre empresas

Nenhum cliente (web/desktop/relay) tem hoje uma tela que decida aprovações
fora da empresa ativa de propósito — pelo contrário, o desenho do PR #202
(§3.2) já tratava o filtro de empresa como requisito de UX, só sem garantia
de backend. Então o efeito prático desta fatia é: um aprovador que **hoje
decide por engano** (ou por ação deliberada) um pedido de outra empresa do
mesmo tenant passa a receber 403 em vez de 200. Isso é a correção pretendida,
não uma regressão — mas é uma mudança de comportamento observável, então
vale o cliente (quando a tela de fila do PR #202 for implementada) tratar o
403 `COMPANY_NOT_ALLOWED` de forma explícita (mensagem diferente de
`SELF_APPROVAL_NOT_ALLOWED`), o que já está no vocabulário de erro do
contrato.

## Build e vet (executados por mim)

```
go build ./...   → sem saída, sucesso
go vet ./...     → sem saída, sucesso
```

## Não verificado

- **`go test ./internal/modules/finance/... -run
  'TestApproval_FIN03C|TestCashBatch_CAIXA02'` não foi executado com
  sucesso nesta sessão.** Tentei 4 vezes contra o Postgres local
  (`amparius-postgres`, goose 66, `amparius_app` `NOSUPERUSER`/
  `NOBYPASSRLS`) e as conexões caíram de forma intermitente com "conexão
  existente cancelada pelo host remoto" — reproduzi o mesmo sintoma com um
  programa Go trivial (`select 1` em loop) sem nenhuma query do Amparius
  envolvida, inclusive após reiniciar o contêiner. É falha de rede local do
  Docker Desktop/Windows nesta máquina nesta hora, não do código revisado.
  **Isso fica como pendência**: peço que o CI/CD (ou uma nova tentativa
  minha, mais tarde) rode esses dois testes e cole a saída antes de
  considerar a fatia encerrada — a lógica está correta por leitura de código
  e os dois testes citados exercitam exatamente os casos pedidos, mas não
  tenho confirmação de execução real nesta rodada.
- Concorrência real (duas decisões simultâneas na borda da checagem de
  empresa) não foi exercitada; não é um caso novo introduzido por este
  commit (o `SELECT ... FOR UPDATE` já existente cobre a corrida entre
  decisões, a checagem de empresa é uma comparação em memória sobre a linha
  já travada).
