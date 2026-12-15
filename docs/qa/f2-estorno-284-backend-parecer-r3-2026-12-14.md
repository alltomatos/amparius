# Terceiro parecer de backend da #284 — estorno auditado de baixa

**Reprovado para integração e publicação.** Reteste de 14/12/2026 sobre `81a76f7`. Os defeitos reproduzidos no r2 foram corrigidos. Duas novas sondas em PostgreSQL confirmaram bloqueantes de concorrência. Uma baixa em caixa aberto perdeu a transação por deadlock. Dois estornos bem-sucedidos no mesmo título deixaram seu status como `partially_paid` apesar de todas as parcelas estarem abertas e o total pago ser zero. [Parecer r2](f2-estorno-284-backend-parecer-r2-2026-12-14.md) · [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md) · [Contrato financeiro](../contracts/finance-titles-payments-v1.md) · [Contrato da outbox](../contracts/outbox-event-v1.md)

## Bloqueantes

1. **P2 — Ordem de locks entre baixa e estorno no mesmo caixa.** `SettleInstallment` adquire `FOR SHARE` na sessão antes de travar a parcela. `ReversePayment` trava a parcela e depois pede `FOR UPDATE` na mesma sessão. Na sonda, uma transação externa segurou a parcela. Coloquei o estorno na fila primeiro e iniciei a baixa pela mesma sessão aberta, confirmando os dois bloqueios antes de liberar a parcela. O PostgreSQL abortou a baixa com `40P01` e o estorno gravou. A suíte entregue testa LIFO sem sessão de caixa e a corrida de estorno com criação de lote, portanto ambas podem passar. **Aceite:** adotar ordem compatível de aquisição nos fluxos que compartilham sessão e parcela. Provar ambos os vencedores no caminho real de baixa com mesma parcela e sessão aberta, sem `40P01`, com LIFO, erro de negócio e saldos coerentes. [Baixa](../../internal/modules/finance/settlement_repository.go#L497) · [Lock da sessão na baixa](../../internal/modules/finance/cash_session.go#L287) · [Locks no estorno](../../internal/modules/finance/reversal.go#L185) · [Segundo lock no estorno](../../internal/modules/finance/reversal.go#L274)
2. **P2 — Status do título após estornos concorrentes em parcelas distintas.** Cada transação alterou sua parcela e calculou o agregado antes de obter o lock do título. Segurei a linha do título com uma transação externa até observar ambos os UPDATEs aguardando. Ao liberar, ambos os estornos gravaram. Resultado persistido: duas parcelas `open`, saldo de R$ 1.000,00, total pago zero e título `partially_paid`. Pelo ADR §4.2 o título deveria ficar `open`. **Aceite:** serializar a atualização e a leitura do agregado por título em ordem compatível com a baixa. Repetir a corrida e exigir dois estornos, duas parcelas `open`, saldo integral, total pago zero e título `open`. [Cálculo e atualização do status](../../internal/modules/finance/reversal.go#L341)

## Resultado por item do r2

| Item | Resultado |
| --- | --- |
| **P1 Integridade e autoria** | **Fechado.** Com a role da aplicação e RLS ativa, o reteste rejeitou excedente, parcial, composição reduzida, settlement omitido e empresa indevida. O teste entregue isola autor nulo com os demais campos válidos e exige o erro de `reversed_by`. Também verifica saldo anterior e posterior inventados, e exige zero linhas persistidas. A sonda independente combinada de autor e composição foi barrada antes pela composição, por isso a prova de autoria usa o cenário isolado. [Migration](../../migrations/0077_finance_payment_reversal.sql#L83) · [Teste](../../internal/modules/finance/reversal_r2_test.go#L147) |
| **P2 LIFO com baixa em trânsito** | **Fechado sem sessão de caixa.** O controle independente observou a espera real na parcela antes da decisão. O teste novo coordena transações com a parcela bloqueada, prova os dois vencedores e verifica pagamentos, settlements e estornos persistidos. O teste de dois estornos agora exige sucesso da baixa mais recente. A interseção com caixa aberto está coberta pelo bloqueante deste parecer. [Teste](../../internal/modules/finance/reversal_r2_test.go#L372) |
| **P2 Chaves concorrentes** | **Fechado.** Na mesma barreira independente do r2, persistiu um estorno e a chave perdedora recebeu `ErrReversalAlreadyExists`. O teste entregue põe duas chamadas reais na fila do lock e exige uma linha em estorno, auditoria e outbox. A sonda também repetiu o replay idêntico com nota de 500 runas e confirmou conflito se a nota muda. [Repositório](../../internal/modules/finance/reversal.go#L198) · [Teste](../../internal/modules/finance/reversal_r2_test.go#L288) |
| **P2 Criação de lote e ordem entre sessões** | **Fechado para lote versus estorno.** Na sonda independente repetida, `CreateCashBatch` esperou antes do INSERT e gravou item, total e Pix em zero após o estorno vencedor. O teste entregue força as duas ordens e verifica valores persistidos e o conflito do perdedor. Duas solicitações com sessões em ordem oposta tiveram um sucesso e uma inelegível, sem deadlock nesse cenário. O código ordena UUIDs antes do cálculo. [Ordem de sessões](../../internal/modules/finance/cash_batch.go#L336) · [Testes](../../internal/modules/finance/reversal_r2_test.go#L612) |
| **P2 Trilha e borda** | **Fechado localmente.** A sonda da outbox e da auditoria encontrou os campos antes ausentes e nenhuma nota. O teste HTTP passou para `settlement_id` preenchido e nulo no legado. A allowlist passou 42/42. A ausência de nota nos logs publicados e o smoke em HML permanecem sem prova. [Trilha](../../internal/modules/finance/reversal.go#L354) · [Resposta](../../internal/modules/finance/reversal_http.go#L86) · [Caddy](../../deploy/staging/Caddyfile#L192) |
| **Gatilho de desconto, encargos, P3 e documentação** | **Fechados nos cenários do r2.** A sonda preservou R$ 1.000,00 de saldo após estorno de baixa com desconto, rejeitou R$ 1.001,00 e aceitou R$ 1.000,00. A suíte confirmou prévia e baixa com encargos após estorno. P3 voltou a passar e a conferência da 0077 preservou o backfill aprovado no ciclo real do r2. ADR, mapa e contratos registram a decisão. [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md#3-decisões-pendentes-fora-do-adr-0066) |

Os testes novos observam sessões em espera de lock no PostgreSQL e conferem estados persistidos. A contagem dos bloqueios é filtrada por banco e SQL, suficiente para esta suíte sequencial isolada. Como melhoria P3, atrelar a barreira ao PID do bloqueador e garantir timeout e liberação em falha de fixture. O primeiro sentinela `<-inserted` do cenário LIFO pode aguardar indefinidamente quando a goroutine retorna erro antes de sinalizar. As regressões existentes de #265, #269 e Caixa passaram. A régua de latência de Caixa segue opt-in e HML fica pendente. [Barreira](../../internal/modules/finance/reversal_r2_test.go#L53) · [Sentinela](../../internal/modules/finance/reversal_r2_test.go#L435)

## Saídas dos gates locais

PostgreSQL 16.16 descartável. Comandos `go build ./...`, `go vet ./...`, `go test -count=1 -p 1 -v ./internal/modules/finance/...`, `go test -count=1 -p 1 -v ./internal/modules/identity -run '^TestMigration0077BackfillFinanceReversePaymentP3$'`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` e `node scripts/help/build.mjs --check`. A primeira linha da role mostra superusuário, bypass e login. A segunda mostra RLS ativa em estorno, pagamento e settlement.

```text
2026/12/14 22:09:23 OK   0077_finance_payment_reversal.sql (79.04ms)
2026/12/14 22:09:23 goose: successfully migrated database to version: 77
goose up exit=0
amparius_app|f|f|t
SET
amparius_app|t|t|t
go build ./... exit=0
go vet ./... exit=0
go test finance exit=0
--- PASS: TestCashBatch_CAIXA02 (2.30s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (0.97s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestFinancePaymentReadPostgres (1.26s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.19s)
--- PASS: TestReversePayment_CashSession_ADR0066 (0.66s)
--- PASS: TestFinanceReversalHTTP (0.00s)
--- PASS: TestReversePayment_ADR0066 (0.38s)
--- PASS: TestReversePayment_R2_IntegridadeBancoRoleApp (0.40s)
--- PASS: TestReversePayment_R2_IdempotenciaChavesConcorrentes (0.32s)
--- PASS: TestReversePayment_R2_LIFOComBaixaEmTransito (0.66s)
    --- PASS: TestReversePayment_R2_LIFOComBaixaEmTransito/nova_baixa_em_transito_vence_e_bloqueia_estorno (0.31s)
    --- PASS: TestReversePayment_R2_LIFOComBaixaEmTransito/estorno_em_disputa_vence_baixa_em_transito (0.35s)
--- PASS: TestCashBatch_R2_CreateVsReversalBarreira (0.92s)
    --- PASS: TestCashBatch_R2_CreateVsReversalBarreira/criacao_do_lote_vence_e_bloqueia_estorno (0.44s)
    --- PASS: TestCashBatch_R2_CreateVsReversalBarreira/estorno_vence_e_lote_calcula_depois_do_estorno (0.48s)
--- PASS: TestCashBatch_R2_MultiplasSessoesOrdenadas (0.54s)
--- PASS: TestReversePayment_R2_TrilhaCompletaSemNota (0.29s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	42.247s
=== RUN   TestMigration0077BackfillFinanceReversePaymentP3
--- PASS: TestMigration0077BackfillFinanceReversePaymentP3 (0.35s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	0.522s
go test P3 exit=0
node allowlist exit=0
1..42
# tests 42
# pass 42
# fail 0
HELP_OK: 36 páginas, índice 4640 bytes gzip, desktop validado pelo manifesto.
help exit=0
```

## Saídas das sondas independentes

Sondas por overlay temporário com `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance` e filtros `^TestQA284R[23]` e `^TestQA284R3`. Os números de linha identificam o arquivo de teste no overlay. O PASS indica a coleta da evidência, inclusive quando ela confirma um defeito.

```text
    reversal_qa284_test.go:539: INSERT app excedente e sem autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (9999.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app excedente com autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (9999.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app parcial com autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (1.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app valor integral sem autor: aceito=false erro=ERROR: componentes do estorno nao correspondem a composicao original da baixa (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app composicao e saldo falsos: aceito=false erro=ERROR: componentes do estorno nao correspondem a composicao original da baixa (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app vinculo settlement omitido: aceito=false erro=ERROR: settlement_id do estorno deve corresponder ao settlement da baixa (SQLSTATE P0001)
    reversal_qa284_test.go:539: INSERT app empresa indevida para titulo legado: aceito=false erro=ERROR: company_id do estorno nao corresponde a empresa do titulo (SQLSTATE P0001)
    reversal_qa284_test.go:563: replay concorrente nota=500 runas: mesmo_id=true outbox=1 audit=1; nota alterada conflito=true; nota 501 rejeitada=true
    reversal_qa284_test.go:573: audit: nota_presente=false campos_ADR_ausentes=[]
    reversal_qa284_test.go:573: outbox: nota_presente=false campos_ADR_ausentes=[]
    reversal_qa284_test.go:579: desconto: restaurado=100000 saldo_titulo=100000 saldo_parcela=100000
    reversal_qa284_test.go:583: gatilho nova baixa apos estorno do desconto: valor=1001 aceito=false erro=ERROR: pagamentos excedem o principal da parcela (SQLSTATE P0001)
    reversal_qa284_test.go:583: gatilho nova baixa apos estorno do desconto: valor=1000 aceito=true erro=<nil>
--- PASS: TestQA284R2Independent (0.48s)
    reversal_qa284_test.go:661: CreateCashBatch esperou no INSERT=false; item esperado=0 total esperado=0 Pix esperado=0
--- PASS: TestQA284R2CreateBatchRace (0.42s)
    reversal_qa284_test.go:712: LIFO aguardou o lock da parcela antes de decidir; baixa anterior rejeitada=true
--- PASS: TestQA284R2LIFOLock (0.31s)
    reversal_qa284_test.go:766: chaves distintas sob lock: linhas=1 esperado_ja_estornado=true recebido_nao_ultima=false erro=pagamento já estornado
--- PASS: TestQA284R2DuplicateLock (0.32s)
sondas exit=0
=== RUN   TestQA284R3CashSettlementLockOrder
    reversal_qa284_test.go:834: corrida mesma parcela e caixa aberto: operacao=baixa sqlstate=40P01 erro=ERROR: deadlock detected (SQLSTATE 40P01)
    reversal_qa284_test.go:834: corrida mesma parcela e caixa aberto: operacao=estorno sqlstate= erro=<nil>
    reversal_qa284_test.go:840: estado persistido: pagamentos=1 estornos=1
--- PASS: TestQA284R3CashSettlementLockOrder (1.42s)
=== RUN   TestQA284R3TitleAggregateRace
    reversal_qa284_test.go:881: estornos concorrentes mesmo titulo: estornos=2 parcelas_abertas=2 saldo=100000 pago=0 status_titulo=partially_paid esperado=open
--- PASS: TestQA284R3TitleAggregateRace (0.40s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.018s
```
