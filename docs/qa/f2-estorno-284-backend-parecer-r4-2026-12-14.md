# Quarto parecer de backend da #284 — estorno auditado de baixa

**Aprovado para integração do backend e avanço à homologação em HML, com ressalvas P3.** Reteste de 14/12/2026 no working tree sobre `81a76f7`. Os dois bloqueantes do r3 fecharam nas sondas independentes. A suíte Finance também passou, incluindo as regressões de #265, #269 e Caixa. [Parecer r3](f2-estorno-284-backend-parecer-r3-2026-12-14.md) · [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md#15-rework-pós-reteste-r3-14122026) · [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md)

## Verificação dos bloqueantes do r3

| Achado | Resultado |
| --- | --- |
| **P2 Baixa e estorno na mesma parcela e sessão de caixa aberta** | **Fechado.** Estorno primeiro: as duas operações concluíram, com dois pagamentos, um estorno, saldo de R$ 500,00, total pago de R$ 500,00 e título e parcela `partially_paid`. Baixa primeiro: a baixa concluiu e o estorno recebeu `ErrReversalNotLatest`, com dois pagamentos, zero estornos, saldo zero, R$ 1.000,00 pagos e título e parcela `paid`. Nenhuma ordem retornou `40P01`. [Locks do estorno](../../internal/modules/finance/reversal.go#L180) · [Baixa](../../internal/modules/finance/settlement_repository.go#L497) |
| **P2 Status do título após estornos concorrentes em parcelas distintas** | **Fechado.** Com os dois estornos aguardando a linha do mesmo título, ambos concluíram. Ficaram dois estornos, duas parcelas `open`, título `open`, saldo de R$ 1.000,00 e total pago zero. Na sonda mista adicional, baixa e estorno em parcelas distintas do mesmo título concluíram, com parcelas `paid` e `open`, título `partially_paid` e saldo e total pago de R$ 500,00. [Lock do título e agregado](../../internal/modules/finance/reversal.go#L335) |

### Ordem dos locks e qualidade da evidência

- Baixa e estorno obtêm o lock da sessão antes da parcela quando há sessão vinculada. A baixa usa `FOR SHARE` na sessão e trava parcela e título na consulta conjunta. O estorno usa `FOR UPDATE` na sessão e trava explicitamente o título antes de atualizar a parcela e calcular seu agregado. O gatilho de integridade volta a travar a mesma parcela na própria transação.
- Nos caminhos revisados, fechamento e movimento de Caixa operam sobre a sessão, e a reclassificação de centro de custo obtém lock do título sem depois pedir lock de parcela ou sessão. Lotes travam as sessões ordenadas por UUID nos caminhos de cálculo e leem os pagamentos sem locks de parcela e título. O estorno testa lote ativo sob lock da sessão por leitura de existência. A revisão desses caminhos e as sondas não revelaram novo ciclo. [Caixa](../../internal/modules/finance/cash_session.go#L287) · [Lotes](../../internal/modules/finance/cash_batch.go#L336) · [Reclassificação](../../internal/modules/finance/repository.go#L676)
- Os testes R3 chamam o repositório real, verificam espera no fecho transitivo do PID bloqueador, exigem o resultado do perdedor e conferem contagens, status e valores após commit. O rollback externo é registrado para liberar a fila antes de aguardar goroutines e limpar a fixture. A sentinela de baixa em trânsito usa canal de erro e timeout. As corridas R2/R3 passaram em três repetições sequenciais. [Barreira e cleanup](../../internal/modules/finance/reversal_r2_test.go#L53) · [Sentinela](../../internal/modules/finance/reversal_r2_test.go#L538) · [Testes R3](../../internal/modules/finance/reversal_r2_test.go#L1076)

### Pendências

- **HML.** Smoke da rota publicada e prova de que a nota livre segue ausente nos logs publicados de sucesso e falha. Os testes locais de trilha, resposta e allowlist passaram.
- **P3 documental.** A seção 15 do ADR já registra a ordem corrigida. Atualizar o resumo de locks da seção 5 para também mencionar sessão antes da parcela e título antes do agregado. [ADR §5](../adr/0066-estorno-auditado-baixa-financeiro.md#5-idempotência-concorrência-e-isolamento)
- **P3 evidência de desempenho.** O medidor de latência de Caixa foi pulado pelo opt-in da suíte. Esta rodada prova correção funcional nos cenários executados.

## Gates locais e saídas

PostgreSQL 16.16 descartável, Goose até 77. A primeira linha com `amparius_app` indica superusuário, bypass de RLS e login, nessa ordem. A segunda indica RLS ativa em estorno, pagamento e settlement.

Comandos `go build ./...`, `go vet ./...`, `go test -count=1 -p 1 -v ./internal/modules/finance/...`, `go test -count=1 -p 1 -v ./internal/modules/identity -run '^TestMigration0077BackfillFinanceReversePaymentP3$'`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs`, `node scripts/help/build.mjs --check` e `git diff --check`.

```text
2026/12/14 22:31:22 OK   0077_finance_payment_reversal.sql (82.97ms)
2026/12/14 22:31:22 goose: successfully migrated database to version: 77
goose up exit=0
amparius_app|f|f|t
SET
amparius_app|t|t|t
go build ./... exit=0
go vet ./... exit=0
go test finance exit=0
--- PASS: TestCashBatch_CAIXA02 (2.37s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.01s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestFinancePaymentReadPostgres (1.33s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.22s)
--- PASS: TestReversePayment_CashSession_ADR0066 (0.68s)
--- PASS: TestFinanceReversalHTTP (0.00s)
--- PASS: TestReversePayment_ADR0066 (0.37s)
--- PASS: TestReversePayment_R2_IntegridadeBancoRoleApp (0.37s)
--- PASS: TestReversePayment_R2_IdempotenciaChavesConcorrentes (0.34s)
--- PASS: TestReversePayment_R2_LIFOComBaixaEmTransito (0.70s)
--- PASS: TestCashBatch_R2_CreateVsReversalBarreira (0.94s)
--- PASS: TestCashBatch_R2_MultiplasSessoesOrdenadas (0.54s)
--- PASS: TestReversePayment_R2_TrilhaCompletaSemNota (0.28s)
--- PASS: TestReversePayment_R3_OrdemLocksBaixaEEstornoMesmoCaixa (0.90s)
--- PASS: TestReversePayment_R3_StatusTituloEstornosConcorrentes (0.41s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	43.294s
=== RUN   TestMigration0077BackfillFinanceReversePaymentP3
--- PASS: TestMigration0077BackfillFinanceReversePaymentP3 (0.39s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	0.584s
go test P3 exit=0
node allowlist exit=0
1..42
# tests 42
# suites 0
# pass 42
# fail 0
HELP_OK: 36 páginas, índice 4640 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff check exit=0
```

A repetição usou `go test -count=3 -p 1 ./internal/modules/finance -run '^(TestReversePayment_R[23]_(IdempotenciaChavesConcorrentes|LIFOComBaixaEmTransito|OrdemLocksBaixaEEstornoMesmoCaixa|StatusTituloEstornosConcorrentes)|TestCashBatch_R2_(CreateVsReversalBarreira|MultiplasSessoesOrdenadas))$'`.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	12.184s
corridas 3x exit=0
```

## Saídas das sondas independentes

As sondas usaram o overlay temporário da revisão anterior, adaptado à nova posição dos locks. O comando foi `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance`, com filtros `^TestQA284R4` e `^TestQA284R4MixedTitle$` em execuções separadas. Nas duas ordens de caixa, uma transação administrativa prendeu a parcela e a fila foi confirmada pelo fecho de `pg_blocking_pids` antes da liberação. Nos testes de título, a liberação ocorreu após observar as duas esperas na linha do título.

```text
=== RUN   TestQA284R4TitleAggregateRace
    reversal_qa284_test.go:891: estornos concorrentes mesmo titulo: estornos=2 parcelas_abertas=2 saldo=100000 pago=0 status_titulo=open esperado=open
--- PASS: TestQA284R4TitleAggregateRace (0.44s)
=== RUN   TestQA284R4CashSettlementLockOrder
=== RUN   TestQA284R4CashSettlementLockOrder/estorno_primeiro
    reversal_qa284_test.go:838: baixa_primeiro=false operacao=estorno sqlstate="" erro=<nil>
    reversal_qa284_test.go:838: baixa_primeiro=false operacao=baixa sqlstate="" erro=<nil>
    reversal_qa284_test.go:849: pagamentos=2 estornos=1 saldo=50000 pago=50000 titulo=partially_paid parcela=partially_paid
=== RUN   TestQA284R4CashSettlementLockOrder/baixa_primeiro
    reversal_qa284_test.go:838: baixa_primeiro=true operacao=baixa sqlstate="" erro=<nil>
    reversal_qa284_test.go:838: baixa_primeiro=true operacao=estorno sqlstate="" erro=somente a última baixa não estornada da parcela pode ser estornada
    reversal_qa284_test.go:849: pagamentos=2 estornos=0 saldo=0 pago=100000 titulo=paid parcela=paid
--- PASS: TestQA284R4CashSettlementLockOrder (0.91s)
    --- PASS: TestQA284R4CashSettlementLockOrder/estorno_primeiro (0.46s)
    --- PASS: TestQA284R4CashSettlementLockOrder/baixa_primeiro (0.44s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.547s
sondas r4 exit=0
=== RUN   TestQA284R4MixedTitle
    reversal_qa284_test.go:935: baixa e estorno em parcelas distintas: titulo=partially_paid parcela_estornada=open parcela_baixada=paid saldo=50000 pago=50000
--- PASS: TestQA284R4MixedTitle (0.40s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	0.641s
sonda mista exit=0
```
