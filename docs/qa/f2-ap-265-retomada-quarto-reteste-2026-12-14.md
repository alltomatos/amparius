# F2 fatia 1 (#265) — Quarto reteste independente

**Reprovado para publicação por um P2.** O rework fecha o P2 de saldo e impede o falso replay com métodos diferentes. O replay idêntico ainda pode falhar quando duas retomadas com a mesma chave omitem `paid_at`. Revisão em 14/12/2026 da árvore local sobre `f938392`, incluindo o teste HTTP não rastreado. [Parecer anterior](f2-ap-265-retomada-terceiro-reteste-2026-12-14.md)

## Veredito dos dois P2

1. **Saldo residual — fechado.** A redução por pagamento é única sob `tenant_id,payment_id` e alimenta `GetTitleBalance`, `ListInstallmentBalances`, `ProjectCashFlow` e `installmentPrincipalBefore`. A prévia usa a mesma redução da gravação, que calcula o saldo sob lock da parcela. Na quitação com desconto, título e parcela ficaram com saldo zero. A prévia seguinte e uma nova baixa com aprovação válida responderam `409 FINANCE_CONFLICT`, com um único pagamento e um único settlement persistidos. A suíte também passou no caso AR. Legado isolado deixou R$ 700,00. Baixas fora de ordem deixaram R$ 500,00. Duas baixas legadas e dois settlements fora de ordem deixaram R$ 350,00 no título, na parcela e no fluxo projetado. [Fórmula compartilhada](../../internal/modules/finance/repository.go#L916) · [Prévia e baixa](../../internal/modules/finance/settlement_repository.go#L196) · [Fluxo projetado](../../internal/modules/finance/cash_flow.go#L136)
2. **Replay concorrente — parcialmente fechado.** Com a mesma chave e `pix`/ `card`, a barreira após a pré-validação reproduziu `201 + 409 IDEMPOTENCY_CONFLICT` com um pagamento. Com chaves distintas e a mesma aprovação, houve `201 + 409 APPROVAL_ALREADY_USED` com um pagamento. Para o mesmo corpo sem data, o primeiro teste retornou dois `201`. Ao manter as duas requisições concorrentes, espaçando a pré-validação de modo que os instantes gerados fossem diferentes, a segunda devolveu `409 IDEMPOTENCY_CONFLICT`. A retomada preenche `paid_at` com o relógio antes de chamar `SettleInstallment`, que interpreta o instante recebido como campo explícito. **Aceite** — preservar conjuntamente o instante efetivo e a informação de que ele foi fornecido pelo cliente. Duas chamadas idênticas sem data, com instantes gerados diferentes e cursando a transação concorrente, devem devolver `201 + 201`, mesmo ID e um pagamento. Manter conflito para data explícita divergente e método divergente, além do consumo único com chaves diferentes. [Data na retomada](../../internal/modules/finance/approval_repository.go#L993) · [Chamada para baixa](../../internal/modules/finance/approval_repository.go#L1156) · [Comparação na transação de gravação](../../internal/modules/finance/settlement_repository.go#L420)

## Divergências encaminhadas para cartão próprio

- **Gatilho 0059.** O gatilho também roda na produção como proteção no banco, mas soma apenas `payment.principal_amount` e ignora `principal_written_off`. Na rota de produção, a checagem compartilhada em Go, sob lock e antes do INSERT, bloqueou a nova baixa acima do saldo residual. O gatilho é uma defesa incompleta para outros escritores. **P3 nesta fatia**, com migration forward-only antes de adotar outro escritor ou estorno. O teste futuro deve provar no banco a equivalência da regra sem editar a 0059 já aplicada. [Migration 0059](../../migrations/0059_finance_charge_rule_settlement.sql#L55)
- **POST de desenvolvimento.** A sonda chamou o mesmo repositório legado usado pela rota opt-in e conseguiu gravar um pagamento extra de R$ 1,00 na parcela quitada, sem settlement. O caminho produtivo havia recusado a mesma baixa. A montagem da rota dev exige ambiente `development` e habilitação explícita; a configuração da borda de staging não encaminha `/_dev/*`. O teste de montagem padrão/dev do binário passou. **P3 nesta fatia**. Alinhar a rota à regra de saldo ou restringi-la a fixtures descartáveis, com teste específico de quitação com desconto. [Handler dev](../../internal/modules/finance/http.go#L406) · [Montagem](../../cmd/api/main.go#L146) · [Borda](../../deploy/staging/Caddyfile#L35)

Os três P3 anteriores continuam em cartão à parte. Hml e a jornada de navegador seguem pendentes.

## Saídas literais dos gates e das sondas

PostgreSQL 16.16 descartável, schema 75, papel `amparius_app NOSUPERUSER NOBYPASSRLS` e RLS ativa em `finance.payment` e `finance.settlement`. O container foi encerrado ao final. Trechos dos comandos executados com o esquema isolado:

```text
2026/12/14 16:26:05 goose: successfully migrated database to version: 75
amparius_app|f|f|t|t
go build ./... exit=0
go vet ./... exit=0
--- PASS: TestCashFlowProjectionHTTP (0.74s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.11s)
--- PASS: TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.75s)
--- PASS: TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres (0.74s)
--- PASS: TestFinanceScopeTitleInstallmentNotFoundEquivalencePostgres (0.66s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestRepositoryFinanceTenantIsolationAndPaymentBalance (0.79s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (2.30s)
--- PASS: TestSettleInstallment_FIN03B (0.75s)
PASS
ok 	github.com/alltomatos/amparius/internal/modules/finance	37.003s
go test exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
--- PASS: TestFinanceScopeWiringBothHandlerMounts (1.21s)
PASS
ok 	github.com/alltomatos/amparius/cmd/api	1.445s
wiring exit=0
```

`go test -count=1 -p 1 -v ./internal/modules/finance/...` executou o gate. Para reproduzir a concorrência, usei `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance` sobre a mesma árvore, com uma barreira de teste entre a pré-validação e a gravação. A última sonda liberou as transações depois que ambas chegaram à barreira com datas geradas distintas. Leituras e pagamentos nas sondas usaram apenas dados sintéticos.

```text
reteste lote misto: pix conciliacao=7000 pix esperado lote=7000 legado cruzado=1
saldo_leitura=0 previa_status=409 principal_previa=<nil> nova_baixa_status=409 nova_baixa_codigo=FINANCE_CONFLICT pagamentos=1
settlements=1
gravacao_repositorio_legado=true settlements_legados=0
replay=201 sameID=true other=403/APPROVAL_REQUESTER_MISMATCH method=409/IDEMPOTENCY_CONFLICT reference=409/IDEMPOTENCY_CONFLICT date=409 returned_original_date=false
segunda baixa com paid_at anterior title=50000/50000 installment=50000/50000 expected=50000/50000
somente baixa legada title=30000/70000 installment=30000/70000 expected=30000/70000
duas legadas e dois settlements fora de ordem title=65000/35000 installment=65000/35000 expected=65000/35000
projecao_AR_mista=35000
waiters=2 results={status:201 code:<nil>} {status:409 code:APPROVAL_ALREADY_USED} payments=1
prevalidacoes=2 status=201/409 codigos=<nil>/IDEMPOTENCY_CONFLICT metodos_devolvidos=pix/<nil> mesmo_id=false pagamentos=1
prevalidacoes=2 status=201/201 codigos=<nil>/<nil> metodos_devolvidos=pix/pix mesmo_id=true pagamentos=1
independent probes exit=0

data_gerada_internamente=2026-12-14T19:29:11.2252113Z
data_gerada_internamente=2026-12-14T19:29:11.2960709Z
prevalidacoes=2 status=201/409 codigos=<nil>/IDEMPOTENCY_CONFLICT metodos_devolvidos=pix/<nil> mesmo_id=false pagamentos=1
replays concorrentes com corpo igual e data omitida devem devolver o mesmo pagamento
staggered same payload probe exit=1
```

O parecer é a única alteração desta revisão. Sem commit.
