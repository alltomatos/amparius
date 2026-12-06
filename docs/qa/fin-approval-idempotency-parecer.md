# Parecer — replay idempotente de baixa aprovada (correção do item 3 do RBAC-01C)

Branch `fix/fin-approval-idempotency`, commit `f1bfcc6a37f4478fdc418369b0f24f8d1f93fd21`
sobre `origin/main` `0df434b`. Worktree `D:\dev\amparius-fin-idem`. Diff:
`approval_repository.go` +44, `approval_integration_test.go` +52,
`production_http_payable_approval_test.go` +23/-2; sem migration, sem grant.
Só leitura; sem deploy, sem tocar a VPS.

## Veredito: APROVADO COM RESSALVA (não bloqueia hml)

A correção resolve o defeito apontado no parecer
`docs/qa/hml-rbac01c-provas-2-4-parecer.md`: com a mesma `Idempotency-Key`, o
replay da baixa aprovada volta a devolver o pagamento original, em vez de
`409 APPROVAL_ALREADY_USED`. Reexecutei os testes em PostgreSQL 16 descartável
e reproduzi o controle negativo — a suíte nova falha no código antigo e passa
no novo, com o sintoma exato do defeito. As ressalvas abaixo são de cobertura e
de aresta de concorrência, sem impacto monetário demonstrado.

## O que eu conferi pessoalmente (não é só relato)

Postgres 16-alpine descartável (porta isolada), role `amparius_app` criada com
`NOSUPERUSER` e `NOBYPASSRLS` (atributos confirmados no catálogo), migrations
`goose up` até a versão 66. O worktree foi restaurado ao estado do commit ao
final do controle negativo; container removido.

| Verificação | Resultado |
| --- | --- |
| `go build ./cmd/... ./internal/...` | OK (exit 0) |
| `go vet ./internal/modules/finance/` | OK (exit 0) |
| `go test ./internal/modules/finance/ -run 'TestApproval_FIN03C\|TestFinancePaymentsHTTP_PayableApprovalGate'` | PASS / PASS |
| `go test ./internal/modules/finance/` (pacote inteiro) | ok, 14.875s |
| Controle negativo: `approval_repository.go` revertido para `origin/main` | **FAIL** nos dois testes, com `aprovação já utilizada em outra baixa` / `409 APPROVAL_ALREADY_USED` |

Os tempos diferem dos 12.375s relatados pelo engenheiro apenas por variação de
máquina; não é divergência. Não rodei teste de concorrência nem E2E em hml.

## Respostas objetivas

### 1) O replay lê o pagamento pela chave antes da checagem de aprovação — abre caminho indevido?

**Não.** O `paymentByKey` (`internal/modules/finance/repository.go:945-948`)
filtra `WHERE tenant_id=$1 AND idempotency_key=$2`, dentro de `WithTenantTx`
(RLS por tenant ativa), e o `lockFinanceKey` usa
`operation+":"+tenantID+":"+key` (`cash_session.go:77-80`). A comparação exige
parcela, valor **e** `ApprovalID` iguais (`approval_repository.go:655-657`), e o
ramo só é alcançado quando o corpo traz `approval_id` — sem ele, o fluxo é o do
teto (linhas 614-632). Não há leitura entre tenants nem retorno de pagamento de
outro fluxo: um pagamento sem `approval_id` (a receber) cai em
`ErrIdempotencyConflict`.

Ressalva de modelo, **pré-existente e não introduzida aqui**: a chave de
idempotência é escopo do tenant, não do usuário. Quem conhece a chave de outra
pessoa do mesmo tenant e tem `finance:write` consegue ler o pagamento. É o
mesmo comportamento de `CreatePaymentIdempotent` e de `SettleInstallment` hoje;
o fix apenas estende ao caminho aprovado. Clientes devem usar chave opaca
aleatória; nada a corrigir nesta fatia.

### 2) Duas transações em sequência: há janela de corrida? A UNIQUE cobre?

**Há uma janela, mas os invariantes seguram.** O lock é
`pg_advisory_xact_lock` (escopo de transação, `cash_session.go:77-80`): ele é
liberado ao fim da transação de validação e readquirido por
`SettleInstallment` (`settlement_repository.go:257`), que reconsulta
`paymentByKey` (`:260`). Dois replays simultâneos da mesma chave serializam na
segunda transação; o perdedor encontra o pagamento e o devolve. Duas chaves
diferentes com o mesmo `approval_id` colidem em
`payment_tenant_approval_uq` (`migrations/0060_finance_payment_threshold_approval.sql:170`)
→ `ErrApprovalAlreadyUsed`; a chave repetida colide em
`payment_tenant_idempotency_uq` (`migrations/0018_finance_idempotency.sql:8`).
Não existe caminho de duplicar pagamento.

**Achado de aresta (baixa severidade, não bloqueia):** na corrida entre duas
requisições com a **mesma chave** e **approval_id diferente**, se a segunda
passar da validação antes do primeiro commit, o `SettleInstallment` do perdedor
acha o pagamento do vencedor e o devolve comparando só parcela e valor
(`settlement_repository.go:260-272`) — sem conferir `approval_id`. O resultado é
um 201 com o pagamento do vencedor em vez de `IDEMPOTENCY_CONFLICT`; não duplica
nada nem consome a aprovação errada (o `approval_id` devolvido é o do
pagamento), mas a resposta não reflete o corpo enviado. Só ocorre em paralelismo
real com a mesma chave; sequencialmente o fix devolve conflito corretamente.
Endurecimento opcional: repetir a comparação de `ApprovalID` no ramo de replay
de `SettleInstallment` ou unificar as duas transações. **Falta teste de
concorrência** (duas goroutines, mesma chave; e chaves diferentes com o mesmo
`approval_id`) — recomendado como fatia de QA, não como bloqueio de publicação,
porque a garantia de unicidade é do banco.

### 3) O 409 de chave nova + aprovação usada permanece igual? O conflito está mapeado?

**Sim, permanece.** Sem pagamento com a chave, o fluxo segue para
`approval_repository.go:677-703` e devolve `ErrApprovalAlreadyUsed` → `409
APPROVAL_ALREADY_USED` (`approval_http.go:235-236`). Os testes
`settle-ac09-reuse` (`approval_integration_test.go:355`) e `http-reuse`
(`production_http_payable_approval_test.go:366`) continuam cobrindo isso.

`ErrIdempotencyConflict` não tem caso próprio em `writeApprovalServiceError`,
cai no `default` (`approval_http.go:245-246`) → `writeFinanceProductionServiceError`,
que mapeia para `409 IDEMPOTENCY_CONFLICT` (`production_http.go:392-393`).
Status e código corretos.

### 4) Exigir `ApprovalID` igual no replay está alinhado com AC-06 e o ADR 0058?

**Sim, e é mais seguro que o mínimo.** AC-06 fala em "repetir o mesmo corpo" e
corpo diferente → `409 IDEMPOTENCY_CONFLICT`; `approval_id` faz parte do corpo.
O ADR 0058 (branch `docs/adr-0058-financeiro`, ainda fora de `main`) define que
a baixa aprovada usa chave própria, então o replay dessa baixa deve ser
idempotente, enquanto reutilizar a aprovação em **nova** requisição é AC-09. A
comparação de três campos separa exatamente os dois casos.

**Ressalva de contrato (baixa, pré-existente):** a identidade do replay cobre
parcela, valor e aprovação, mas **não** `method`, `reference`, `bank_account_id`
nem `paid_at`. Repetir a chave trocando a forma de pagamento devolve o pagamento
original em vez de `IDEMPOTENCY_CONFLICT`. É o mesmo critério que
`SettleInstallment` já usa (`settlement_repository.go:269-271`), portanto não é
regressão desta entrega; `CreatePaymentIdempotent` é mais estrito
(`matchesLinkedPayment`). Sugiro registrar como endurecimento futuro ou
documentar no ADR que a identidade da baixa é (parcela, valor, aprovação).

### 5) A cobertura nova exercita o caso? Falta algo obrigatório?

**Exercita de verdade.** O teste HTTP repete o POST com a mesma chave
(`post("http-approved", ...)` usa o primeiro argumento como `Idempotency-Key`,
`production_http_payable_approval_test.go:248-255`) e valida `201`, mesmo
`payment.id` e `paymentCount == 1` (`:345-361`). O teste de integração valida
mesmo `payment.ID`/`settlement.ID`, mesma aprovação, contagem por `approval_id`
igual a 1, e conflito para valor e parcela divergentes
(`approval_integration_test.go:304-353`). O controle negativo que executei prova
que os testes discriminam o bug.

**Cobertura faltante (não bloqueia hml):**
- concorrência: mesma chave em paralelo; chaves diferentes com o mesmo
  `approval_id` (item 2);
- mesma chave com `approval_id` **diferente** (mesma parcela e valor): o
  `ApprovalID` na comparação de `:655` não é exercitado por nenhum teste —
  os casos novos variam parcela e valor;
- HTTP para `409 IDEMPOTENCY_CONFLICT` no caminho aprovado (hoje só no
  repositório);
- replay que omite `approval_id` com a mesma chave cai no ramo do teto e pode
  responder `APPROVAL_REQUIRED` (criando pedido novo) em vez de
  `IDEMPOTENCY_CONFLICT` — comportamento pré-existente, corpo diferente,
  severidade baixa.

## Critério de aceite para o CI/CD executar em hml

Cenário sintético (prefixo `FICTICIO`), título a pagar acima do teto, aprovação
concedida por usuário diferente do solicitante:

1. `POST /v1/finance/payments` com `Idempotency-Key: K1`, `approval_id: AP` e o
   valor aprovado → `201`, guardar `payment.id = P`; `GET
   /v1/finance/titles/{id}/installments` mostra a parcela com `paid_cents` =
   valor e `balance_cents` = 0; saldo R$ 0,00. (A rota de settlements do ADR
   0058 não está registrada no router; a contagem de baixas depende dela ou de
   consulta ao banco.)
2. Repetir **o mesmo corpo com a mesma K1** → `201`, `id = P`, `approval_id =
   AP`; `paid_cents`/`balance_cents` inalterados; nenhuma aprovação nova.
3. Repetir com **chave nova K2** e o mesmo `AP` → `409
   APPROVAL_ALREADY_USED`; nenhum pagamento novo.
4. Repetir com **K1 e valor diferente** → `409 IDEMPOTENCY_CONFLICT`; saldo e
   contagem inalterados.
5. Regressão: baixa abaixo do teto com replay da mesma chave continua `201` com
   o mesmo `payment.id`; caminho a receber inalterado.

Evidência a colher: status e corpo dos cinco passos, `payment.id` do passo 1
igual ao do 2, lista de settlements antes/depois e o saldo. O passo 2 é o que
fecha o defeito; os passos 3 e 4 garantem que o fix não afrouxou o consumo
único nem a idempotência.

## Pendências e o que segue sem prova

- **Fechamento em hml (05/12/2026):** a API `f1bfcc6` foi publicada em hml e o
  roteiro desta seção foi executado pelo CI/CD com sucesso — replay com a mesma
  chave devolveu o mesmo `payment.id`, chave nova deu `APPROVAL_ALREADY_USED`,
  valor diferente deu `IDEMPOTENCY_CONFLICT` e a regressão abaixo do teto
  passou. Detalhe e ressalvas na seção 7 de
  `docs/qa/hml-rbac01c-provas-2-4-parecer.md`. Item 3 fechado.
- **Sem prova minha:** comportamento sob concorrência real (item 2); contagens
  de linhas de pagamento/settlement/auditoria/outbox no replay (a rota de
  leitura de baixas não está registrada). Não executei os testes em hml.
- **Documentação:** o ADR 0058 que governa a fatia continua apenas no branch
  `docs/adr-0058-financeiro`, fora de `main` (achado do parecer anterior,
  repetido aqui).
- **Ressalvas não bloqueantes:** identidade de replay sem `method`/`reference`
  (item 4); aresta de corrida mesma-chave/aprovação-diferente (item 2); `201`
  no replay é cosmético e consistente com o caminho abaixo do teto.
