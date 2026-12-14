# F2 fatia 1 (#265) — Terceiro reteste independente

**Reprovado para publicação.** As duas correções pedidas passaram nos cenários do parecer anterior. As sondas adicionais confirmaram dois bloqueios: o servidor aceita nova baixa após quitação com desconto, e o replay pode aceitar corpos divergentes quando duas requisições com a mesma chave concorrem. Revisão em 14/12/2026 das alterações locais sobre `f938392`, incluindo o teste HTTP ainda não rastreado. [Parecer anterior](f2-ap-265-retomada-reteste-2026-12-14.md)

## O que passou

- **Replay sequencial.** Mesmo solicitante e corpo com data omitida devolvem `201` e o mesmo ID. Outro operador recebe `403 APPROVAL_REQUESTER_MISMATCH`; mudança de método, referência ou data explícita recebe `409 IDEMPOTENCY_CONFLICT`. O replay da aprovação vinculada a caixa com a mesma data também passou.
- **Consumo com chaves distintas.** Duas transações aguardaram o lock da mesma parcela. Uma respondeu `201`, a outra `409 APPROVAL_ALREADY_USED`, com um pagamento persistido.
- **Saldo de títulos e parcelas.** A baixa legada de R$ 300,00 deixou saldo de R$ 700,00. Duas baixas de R$ 400,00 e R$ 100,00 gravadas fora da ordem de `paid_at` deixaram R$ 500,00. A mistura de duas baixas legadas e dois settlements fora de ordem somou R$ 650,00 pagos e deixou R$ 350,00. Após quitação com desconto, o detalhe de título e a parcela responderam `paid` com saldo zero.
- **Caixa, lote e escopo.** Sob escopo restrito, dois pagamentos sem settlement (R$ 40,00 no CNPJ da sessão e R$ 20,00 de histórico cruzado) e uma baixa com settlement de R$ 10,00 somaram R$ 70,00 de Pix na conciliação e no esperado do lote. O contador sinalizou um histórico cruzado. A suíte confirmou isolamento por tenant e escopo por CNPJ.
- **Base para estorno futuro.** As duas leituras somam por pagamento com vínculo por `tenant_id,payment_id`. O settlement é único por pagamento. Seu principal pago e o principal baixado por desconto entram uma vez. Pagamentos sem settlement usam `payment.principal_amount`. A composição permite deduzir futuramente a compensação por pagamento sem depender de `paid_at`. Para F2-3, agregar os estornos antes de combinar e aplicar o mesmo saldo líquido nas leituras e nos comandos. Esta fatia ainda não contém estorno. [Consulta da parcela](../../internal/modules/finance/repository.go#L935) · [Consulta do título](../../internal/modules/finance/repository.go#L1006) · [Restrição de unicidade](../../migrations/0059_finance_charge_rule_settlement.sql#L153)

## P2 que bloqueiam o corte

1. **A prévia e a gravação ainda permitem pagar principal já quitado por desconto.** Em um título de R$ 2.000,00, a quitação de R$ 1.900,00 com desconto de R$ 100,00 devolveu saldo zero no detalhe. A prévia seguinte respondeu `200` com R$ 100,00 de principal. Com novo pedido aprovado por outro operador, o mesmo solicitante registrou uma baixa adicional de R$ 1,00. O banco passou a ter dois pagamentos para a parcela. A prévia e `SettleInstallment` somam `payment.principal_amount`, omitindo `principal_written_off`, enquanto a leitura já considera o desconto. **Aceite** — reutilizar o saldo de principal já quitado na prévia, no comando sob lock e nas validações aplicáveis. Após quitação com desconto, a prévia e qualquer nova baixa devem recusar ausência de saldo, mesmo com aprovação. Testar AP e AR com RLS ativa e provar que a baixa anterior continua única. [Prévia](../../internal/modules/finance/settlement_repository.go#L252) · [Gravação](../../internal/modules/finance/settlement_repository.go#L471)
2. **Corpos divergentes com a mesma chave passam no replay interno sob concorrência.** Em uma sonda sincronizada logo após as duas pré-validações, o mesmo solicitante enviou `pix` e `card` para a mesma chave e aprovação. Ambas as respostas foram `201` e devolveram o pagamento gravado como `card`, com o mesmo ID. O banco gravou uma única baixa. A comparação completa do caminho sequencial ocorre na transação anterior. O segundo caminho de replay, na transação que grava, compara apenas parcela e valor. **Aceite** — aplicar a mesma equivalência no replay que roda sob o lock da gravação, incluindo aprovação, método, referência, vínculos e data explícita. Provar `201 + 409 IDEMPOTENCY_CONFLICT` para corpos diferentes e `201 + 201` com o mesmo ID para corpos iguais, ambos com uma única baixa. Preservar o caso de duas chaves com `APPROVAL_ALREADY_USED`. [Replay sequencial](../../internal/modules/finance/approval_repository.go#L1075) · [Replay dentro da gravação](../../internal/modules/finance/settlement_repository.go#L406)

Os P3 anteriores seguem para o cartão à parte. A correção dos dois P2 deve ser retestada antes de liberar o backend. A jornada de tela e a validação em hml seguem pendentes.

## Evidência local

PostgreSQL 16.16 descartável, schema 75 e RLS ativa para pagamentos e settlements. O papel de aplicação era `amparius_app NOSUPERUSER NOBYPASSRLS`. A suíte foi executada com dados de teste. O container criado para o reteste foi encerrado ao final.

```text
goose: successfully migrated database to version: 75
amparius_app|f|f|t|t
go build ./... exit=0
go vet ./... exit=0
go test -count=1 -p 1 -v ./internal/modules/finance/...
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.09s)
--- PASS: TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (1.01s)
--- PASS: TestRepositoryFinanceTenantIsolationAndPaymentBalance (0.74s)
--- PASS: TestFinanceScopeRepositoryPostgres (0.77s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (1.74s)
--- PASS: TestSettleInstallment_FIN03B (0.75s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
PASS
ok   github.com/alltomatos/amparius/internal/modules/finance  36.649s
go test exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

As sondas foram executadas com `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance` sobre fixtures HTTP e de PostgreSQL. Na sonda de mesma chave, o overlay inseriu somente uma barreira de sincronização após a pré-validação para controlar a ordem das transações. Nenhum arquivo de código foi alterado no checkout.

```text
replay=201 sameID=true other=403/APPROVAL_REQUESTER_MISMATCH
method=409/IDEMPOTENCY_CONFLICT reference=409/IDEMPOTENCY_CONFLICT date=409
somente baixa legada title=30000/70000 installment=30000/70000
segunda baixa com paid_at anterior title=50000/50000 installment=50000/50000
duas legadas e dois settlements fora de ordem title=65000/35000 installment=65000/35000
reteste lote misto: pix conciliacao=7000 pix esperado lote=7000 legado cruzado=1
waiters=2 results={status:201 code:<nil>} {status:409 code:APPROVAL_ALREADY_USED} payments=1
independent probes exit=0

saldo_leitura=0 previa_status=200 principal_previa=10000 nova_baixa_status=201 pagamentos=2
prevalidacoes=2 status=201/201 metodos_devolvidos=card/card mesmo_id=true pagamentos=1
supplemental probes exit=1
```
