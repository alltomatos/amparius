# F2 fatia 1 (#265) — Reteste independente da retomada

**Reprovado para publicação.** O retrabalho fecha o consumo concorrente e corrige a quitação com desconto. Restam dois P2: replay aceita mudança explícita de data e a nova leitura de saldo regrediu em Contas a receber e Parcelas. Revisão da árvore local sobre `f938392`, em 14/12/2026, incluindo o teste HTTP ainda não rastreado. [Parecer anterior](f2-ap-265-retomada-revisao-independente-2026-12-14.md)

## Reteste dos três P2

| Item | Veredito | Evidência |
| --- | --- | --- |
| P2.1 — autoria e corpo no replay | Parcial | Mesmo solicitante, chave e corpo receberam `201` com o mesmo ID. Outro operador recebeu `403 APPROVAL_REQUESTER_MISMATCH`. Mudança de método ou referência recebeu `409 IDEMPOTENCY_CONFLICT`. Mudar `paid_at`, inclusive quando a baixa original também informava a data, retornou `201` e a data antiga. |
| P2.2 — consumo concorrente | Fechado | Retive o lock da parcela até duas transações aguardarem, com duas chaves e a mesma aprovação. Ao liberar, uma retornou `201`, a outra `409 APPROVAL_ALREADY_USED`, e o banco tinha um único pagamento. |
| P2.3 — quitação e saldo | Parcial, com regressão | Com a regra efetivamente aplicada ao CNPJ, a quitação ficou em R$ 2.060,00 com juros/multa ou R$ 1.900,00 com desconto. Em ambos os casos título e parcela ficaram `paid` com saldo zero. A regressão aparece com pagamento sem settlement e com segunda baixa lançada com data anterior. |

## P2 que bloqueiam o corte

1. **Data explícita faz parte da equivalência do replay.** O contrato promete replay para o mesmo corpo. `paid_at` seleciona a data civil e pode mudar juros, multa, desconto e alçada. Se o cliente o omite, é correto reutilizar o instante já gravado; se o envia explicitamente com outro instante, é necessário recusar. **Aceite** — distinguir ausência de valor explícito antes de preencher a data do servidor, comparar o instante na precisão do banco e reaplicar a equivalência em todo caminho que reutiliza um pagamento aprovado. Retestar mesma data com offset equivalente, ausência de data num replay legítimo e data explícita diferente com `409 IDEMPOTENCY_CONFLICT`. O helper de replay de pagamentos vinculados já compara instantes com essa precisão. [Retomada](../../internal/modules/finance/approval_repository.go#L985) · [Replay interno da baixa](../../internal/modules/finance/settlement_repository.go#L404) · [Comparador de caixa](../../internal/modules/finance/repository.go#L1140) · [Contrato](../contracts/finance-titles-payments-v1.md)
2. **Saldo deve refletir todo o principal quitado da parcela.** A leitura usa o `principal_after` do primeiro settlement por `paid_at DESC,id DESC` e o valor integral da parcela se nenhum existir. Em título de R$ 1.000,00, uma baixa legada de R$ 300,00 exibiu saldo de R$ 1.000,00 em vez de R$ 700,00. Uma baixa de R$ 400,00 seguida de outra de R$ 100,00 registrada com data anterior exibiu R$ 600,00 em vez de R$ 500,00. Ambos os casos passaram ao recolocar somente `repository.go` da base no overlay. **Aceite** — calcular o saldo a partir do principal pago mais principal baixado por desconto, incluindo baixas legadas e sem depender do último `paid_at`. Preservar `paid_cents` como dinheiro pago e corrigir a descrição de `balance_cents` no contrato. Provar título e parcela para sem baixa, parcial sem encargos, quitação com juros/desconto, legado puro, mistura de legado com settlement e baixas fora da ordem de data. [Saldo de parcelas](../../internal/modules/finance/repository.go#L916) · [Saldo do título](../../internal/modules/finance/repository.go#L986)

**P3 separados do corte.** Mantive no cartão à parte o campo `consumed` em aprovações de Caixa, o UUID zero que desliga `subject_id` e os ajustes de precedência/mensagens do contrato. Esses pontos não ampliam o escopo por CNPJ. A formatação do teste novo passou em `gofmt -l`.

## Gates locais

PostgreSQL 16.16 descartável, migrations até 0075 e papel `amparius_app` sem superusuário e sem bypass. O papel estava sujeito a RLS em `finance.payment` e `finance.settlement`. O container foi encerrado depois do reteste.

```text
goose: successfully migrated database to version: 75
amparius_app|f|f|t|t
go build ./... exit=0
go vet ./... exit=0
go test -count=1 -p 1 -v ./internal/modules/finance/...
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.17s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (1.42s)
--- PASS: TestSettleInstallment_FIN03B (0.54s)
PASS
ok   github.com/alltomatos/amparius/internal/modules/finance  34.972s
go test exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

O medidor de latência ficou desativado na suíte normal. As sondas envolveram somente dados sintéticos; usei `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance` sobre as fixtures HTTP e de Caixa, sem alterar código no checkout.

```text
replay=201 sameID=true other=403/APPROVAL_REQUESTER_MISMATCH
method=409/IDEMPOTENCY_CONFLICT reference=409/IDEMPOTENCY_CONFLICT
date=201 returned_original_date=true
replay explicitamente datado: status=201 codigo=<nil> data_original=true
waiters=2 results={status:201 code:<nil>} {status:409 code:APPROVAL_ALREADY_USED} payments=1
composicao oficial total=206000 multa=4000 juros=2000 desconto=0
composicao oficial total=190000 multa=0 juros=0 desconto=10000
reteste caixa pix=18000/18000 cash_delta=2000
```

Em centavos, os pares abaixo registram `paid_cents/balance_cents` com o mesmo resultado em título e parcela.

| Cenário de AR | Retrabalho | Controle com leitura da base | Esperado |
| --- | ---: | ---: | ---: |
| Sem baixa | 0/100000 | 0/100000 | 0/100000 |
| Parcial sem desconto | 40000/60000 | 40000/60000 | 40000/60000 |
| Segunda baixa com data anterior | 50000/60000 | 50000/50000 | 50000/50000 |
| Somente baixa legada, sem settlement | 30000/100000 | 30000/70000 | 30000/70000 |
| Legada mais settlement | 50000/50000 | 50000/50000 | 50000/50000 |

A primeira sonda da corrida usava R$ 1.000,00 com desconto vigente e ambas as requisições foram recusadas, sem gravação. A prova válida usou a quitação de R$ 950,00 na data escolhida e sincronizou as duas transações no lock da parcela. A suíte com asserções de data e saldo falhou pelos P2 acima; a corrida corrigida e o controle com a leitura da base passaram.

## Encaminhamento

Corrigir os dois P2 e retestar antes de publicar o backend. O frontend deve integrar a consulta por parcela, representar decisão e consumo separadamente, preservar a chave no retry e repetir a prévia quando o operador editar a data antes da confirmação. Navegador e hml seguem pendentes. O parecer é a única alteração desta revisão, sem commit.
