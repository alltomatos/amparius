# Parecer — PR #194 (fix/finance-receivable-settlement)

**Veredito: APROVADO**

- PR: https://github.com/alltomatos/amparius/pull/194 (head `e70c1d6`, base `main` `093fc5d`)
- Revisão feita em worktree isolada (`../amparius-qa-pr194`), sem tocar o checkout principal, sem merge, sem deploy, sem VPS.
- Diff real: 3 arquivos, +37/-4 (`internal/modules/finance/production_http.go`, `production_http_integration_test.go`, `production_http_payable_approval_test.go`), sem migration — confere com o relatado.

## Contexto

Achado 2 da auditoria de hml (`docs/qa/hml-auditoria-2026-12-06.md`): `POST /v1/finance/payments` com parcela `receivable` devolvia 201 sem gravar `finance.settlement` e sem atualizar `status`. Causa: o handler roteava por `direction` — `payable` já usava `SettlePayableInstallment`/`SettleInstallment` (grava settlement e atualiza status/saldo), mas `receivable` caía em `CreatePaymentIdempotent`, que só insere em `finance.payment`.

Fix: o fallback (`receivable`) passa a chamar `SettleInstallment` (o mesmo repositório usado internamente pelo caminho `payable`), preservando intacto o bloco `if direction == "payable"` com `SettlePayableInstallment`, teto e `ErrApprovalRequired`.

## Verificação ponto a ponto

**(1) AR grava settlement e muda status/saldo (parcial e total, centavos).**
Confirmado lendo `settlement_repository.go:257-495` (`SettleInstallment`): insere em `finance.settlement` com os campos de principal/juros/multa/desconto em centavos (`numericToCents`/`centsToNumeric`), atualiza `finance.installment.status` para `paid` quando `PrincipalAfter == 0` ou `partially_paid` quando `0 < PrincipalAfter < installmentAmount`, e recalcula `finance.title.status` por agregação dos installments. Teste novo `TestFinancePaymentsHTTP_PayableApprovalGate` (seção receivable, linhas 384-409) prova baixa total: 1 settlement gravado, installment e title em `paid`. Não há teste novo de baixa **parcial** de AR nesta PR — o caminho é o mesmo código já testado para `payable`, mas a cobertura explícita para receivable ficou só no caso total. Não bloqueante (lacuna registrada).

**(2) Idempotência/replay devolve o mesmo payment_id e não duplica settlement.**
Confirmado em `SettleInstallment` (linhas 282-298): lock por `idempotencyKey`, replay busca `payment` existente por chave e devolve o `settlement` já gravado sem reinserir; conflito de conteúdo (installment/valor diferente) vira `ErrIdempotencyConflict` (já mapeado para 409 antes desta PR).

**(3) Tenant/RLS e permissões preservados.**
`SettleInstallment` roda inteiramente dentro de `r.database.WithTenantTx`, igual ao caminho payable — nenhuma alteração de contexto de tenant ou de `PermissionFunc`/`RequireResolved` nesta PR (o diff não toca middleware de auth).

**(4) Não regride baixa de AP nem teto de aprovação.**
Lido `production_http.go:289-320`: o bloco `direction == "payable"` continua usando `SettlePayableInstallment` com `principal.CompanyID`/`principal.UserID`, teto e `ErrApprovalRequired` → 409 `APPROVAL_REQUIRED`, byte a byte igual ao existente. A única remoção de interface foi `CreatePaymentIdempotent` do contrato `FinanceOperationalService`, que não é mais chamado por nenhum caminho.

**(5) 409 para saldo principal inexistente, sem 503.**
Confirmado em `production_http.go:398-399`: `errors.Is(err, ErrNoPrincipalBalance)` → `writeFinanceProductionError(..., http.StatusConflict, "FINANCE_CONFLICT", ...)`. Antes da PR esse erro não tinha mapeamento explícito no `receivable` (caía no fallback genérico, possivelmente 503) — a correção é parte do fix.

**(6) Auditoria/audit.log.**
Confirmado em `settlement_repository.go:474-484`: `audit.AppendTx` com `Action: "finance.installment.settled"` dentro da mesma transação, para ambos os caminhos (payable e agora receivable também).

**(7) Sem migration.**
Confirmado — diff não inclui arquivo em `migrations/`.

## Execução real (worktree isolada, Postgres 16 descartável)

- `go build ./...` e `go vet ./...`: limpos.
- `go test ./internal/modules/finance/... -p 1`: **PASS** (11s), incluindo `TestFinancePaymentsHTTP_PayableApprovalGate` (cenário do achado 2) e `TestFinanceProductionHTTPPostgres`.
  - Com paralelismo padrão (`-p` default), `TestCashFlowProjectionHTTP` falhou uma vez com 503 `AUTHENTICATION_UNAVAILABLE`; isolado (`-run` sozinho) e com `-p 1` passa sempre — é concorrência entre testes do pacote (flakiness pré-existente, não ligada ao diff desta PR), não um defeito do fix.
- `go test ./internal/modules/identity/...`: **PASS** integral (23s), com Postgres 16 migrado até a 66 e role `amparius_app` `NOSUPERUSER`/`NOBYPASSRLS` — sem a falha de RLS/RBAC que o ambiente do Engenheiro Go apresentou.
- `go test ./internal/modules/fiscal/... ./internal/modules/outbox/... ./internal/modules/party/...`: falham com `permission denied for table tenant (SQLSTATE 42501)` — **reproduzido também na base `main` 093fc5d, sem nenhuma mudança desta PR**, mesmos testes e mesmas mensagens. Confirmado pré-existente, não regressão do PR #194.
- Não reproduzido em hml (declarado pelo Engenheiro Go) — também não verificado por este parecer.

## Lacunas registradas (não bloqueantes)

- Sem teste novo cobrindo baixa **parcial** de AR (só total); o código reaproveitado já tem cobertura de parcial para payable, mas não há asserção explícita para receivable parcial.
- Verificação em hml não realizada (fora do escopo deste parecer: sem deploy, sem VPS).
- `permission denied for table tenant` em fiscal/outbox/party é falha de ambiente local (grants/role), confirmada idêntica na main — não é gate para este PR, mas seria pendência à parte.

## Conclusão

Nenhum item bloqueia o merge. Correção pontual e consistente com o padrão já usado em `payable`, sem regressão detectada em AP, idempotência, tenant/RLS, auditoria ou nas rotas isentas. Falhas fora do `finance` são de ambiente, confirmadas pré-existentes na main. CI do GitHub não foi usada como gate (decisão de 06/12/2026); evidência é teste local.
