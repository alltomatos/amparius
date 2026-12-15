# Reteste do backend da #284 — estorno auditado de baixa

**Reprovado para integração e publicação.** Reteste de 14/12/2026 sobre `81a76f7`. A 0077 passou a rejeitar estorno acima do valor original e autoria nula, mas ainda aceita composição, saldos e vínculos inconsistentes. A corrida na criação de lote produziu total de R$ 1.000,00 com Pix líquido de R$ 0,00. O estorno em disputa por duas chaves também devolveu o código de conflito errado. [Parecer anterior](f2-estorno-284-backend-parecer-2026-12-14.md) · [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md) · [Contrato](../contracts/finance-titles-payments-v1.md) · [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md)

## Achados do parecer anterior e resultado do reteste

| Achado | Resultado e aceite pendente |
| --- | --- |
| **P1 — Encargos após estorno** | **Fechado.** A prévia e a nova baixa voltaram a apurar R$ 1.030,00 sobre R$ 1.000,00 de principal, com R$ 20,00 de multa e R$ 10,00 de juros. As duas consultas excluem settlements estornados. O teste passou pelo repositório real. [Prévia](../../internal/modules/finance/settlement_repository.go#L300) · [Baixa](../../internal/modules/finance/settlement_repository.go#L564) · [Teste](../../internal/modules/finance/reversal_qa284_test.go#L123) |
| **P1 — Integridade e autoria no banco** | **Aberto em parte.** Com `amparius_app` e RLS ativa, a sonda rejeitou o estorno excedente, o parcial e o autor nulo. Na mesma configuração, o banco aceitou valor em dinheiro correto com principal perdoado omitido e saldo inventado, settlement obrigatório omitido e empresa indevida em título legado. Os INSERTs foram revertidos. O teste entregue de autoria chama o repositório e aceita qualquer erro. A sonda SQL confirmou o que a tabela realmente impõe. **Aceite:** validar componentes e saldos pela composição original sob lock, exigir correspondência null-safe de empresa e do settlement esperado e testar cada violação com a role da aplicação. [Gatilho](../../migrations/0077_finance_payment_reversal.sql#L83) · [Teste entregue](../../internal/modules/finance/reversal_qa284_test.go#L292) |
| **P2 — LIFO com baixa legada** | **Fechado no comportamento verificado.** O legado mais recente estornou integralmente como principal e bloqueou o settlement anterior. A sonda com lock externo observou o estorno aguardar a parcela antes de decidir. O teste entregue lança dois estornos sobre baixas diferentes já persistidas e admite a ordem sucessiva legítima, mas aceita também ambos falharem com `REVERSAL_NOT_LATEST`. Ele não cobre a disputa original com uma nova baixa em trânsito. Endurecer o teste com os resultados obrigatórios e barreira na transação da baixa. [Repositório](../../internal/modules/finance/reversal.go#L198) · [Teste entregue](../../internal/modules/finance/reversal_qa284_test.go#L321) |
| **P2 — Idempotência e limite da nota** | **Fechado para nota e replay idêntico. Aberto para chaves distintas concorrentes.** Duas chamadas idênticas com nota de 500 runas retornaram o mesmo ID e produziram um audit e um evento. Nota alterada causou conflito e 501 runas foram rejeitadas. Sob lock controlado, uma segunda chave para o pagamento já estornado retornou `REVERSAL_NOT_LATEST` onde o contrato exige `REVERSAL_ALREADY_EXISTS`. A existência é consultada antes do lock da parcela. **Aceite:** reavaliar sob lock, manter exatamente um estorno e provar o código do perdedor. [Replay](../../internal/modules/finance/reversal.go#L162) · [Checagem pré-lock](../../internal/modules/finance/reversal.go#L182) |
| **P2 — Caixa e lote** | **Aberto em parte.** Caixa aberto líquido, snapshot fechado preservado e lote já ativo bloqueando estorno passaram. O cálculo eletrônico usa o valor líquido. `AddCashBatchSession` toma o lock da sessão, mas `CreateCashBatch` lê os totais antes do lock implícito do INSERT. Na sonda com estorno integral confirmado enquanto o INSERT aguardava, item e total ficaram em 100000 centavos e a linha Pix em zero. O teste entregue cobre somente `AddCashBatchSession`; seus timestamps têm default `now()`, que indica início de transação e não comprova a ordem de commit. **Aceite:** adquirir o lock antes do cálculo em todos os caminhos, ordenar aquisições para várias sessões e testar os dois vencedores com barreira e valores persistidos. [Criação](../../internal/modules/finance/cash_batch.go#L275) · [Inserção](../../internal/modules/finance/cash_batch.go#L326) · [Inclusão](../../internal/modules/finance/cash_batch.go#L750) · [Teste entregue](../../internal/modules/finance/reversal_qa284_test.go#L385) |
| **P2 — Gatilho de saldo com desconto** | **Fechado para a regressão reproduzida.** Após pagar R$ 950,00 com desconto de R$ 50,00 e estornar, saldo de título e parcela voltou a R$ 1.000,00. INSERT de R$ 1.001,00 foi recusado e R$ 1.000,00 foi permitido pela role de aplicação. A fórmula inclui o principal perdoado no bruto antes de descontar o restaurado. [Migration](../../migrations/0077_finance_payment_reversal.sql#L132) |
| **P2 — Borda e trilha** | **Borda fechada localmente. Evento e auditoria ainda incompletos.** A allowlist validou o POST e rejeitou outras combinações. A sonda confirmou a nota ausente de audit/outbox. A auditoria carece de `reversal_id` e `settlement_id`. O evento carece de `settlement_id`, `direction` e `reversed_by`. O exemplo HTTP do ADR também inclui `settlement_id`, mas o serializer e o contrato HTTP desse POST o omitem. **Aceite:** alinhar trilha, resposta e documentos ou registrar mudança explícita de contrato, com testes de chaves e ausência da nota. A ausência em logs de ponta a ponta segue pendente. [Caddy](../../deploy/staging/Caddyfile#L192) · [ADR §6](../adr/0066-estorno-auditado-baixa-financeiro.md#6-auditoria-eventos-e-observabilidade) · [Payloads](../../internal/modules/finance/reversal.go#L348) · [Resposta HTTP](../../internal/modules/finance/reversal_http.go#L85) |
| **P3 — Backfill da permissão** | **Fechado.** O teste entregue validou a função e o seed. O cenário denominado Down executa apenas um DELETE em um tenant sem inclusão prévia no log, o que pode passar sem remover nenhuma linha. Executei o ciclo Goose real com owner preexistente e admin sem concessão. Na subida ambos ficaram com uma linha, na descida só a linha original permaneceu com o mesmo ID e a reaplicação restaurou apenas a linha de admin. [Teste entregue](../../internal/modules/identity/migration0077_backfill_test.go) · [Backfill](../../migrations/0077_finance_payment_reversal.sql#L171) |

A suíte de regressão passou para #265, #269, Caixa, lote e isolamento por tenant. A API mantém a permissão dedicada e autoria pelo principal. O plano F2 ainda remete P1–P6 como decisões a tomar enquanto o ADR já as registra como aprovadas. Consolidar a redação e a evidência de HML depois dos bloqueantes. O ciclo `down` foi estrutural em base descartável. Em ambiente aplicado, o projeto exige correções forward-only.

## Gates locais

Comandos `go build ./...`, `go vet ./...`, `go test -count=1 -p 1 -v ./internal/modules/finance/...`, `go test -count=1 -p 1 -v ./internal/modules/identity -run '^TestMigration0077BackfillFinanceReversePaymentP3$'`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` e `node scripts/help/build.mjs --check`. PostgreSQL 16.16 descartável. Os valores da primeira linha da role indicam superusuário, bypass e login. A segunda linha indica RLS ativa em estorno, pagamento e settlement.

```text
2026/12/14 21:41:37 OK   0077_finance_payment_reversal.sql (75.22ms)
2026/12/14 21:41:37 goose: successfully migrated database to version: 77
goose up exit=0
amparius_app|f|f|t
SET
amparius_app|t|t|t
go build ./... exit=0
go vet ./... exit=0
go test finance exit=0
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestCashBatch_CAIXA02 (2.28s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.16s)
--- PASS: TestFinancePaymentReadPostgres (1.32s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.27s)
--- PASS: TestReversePayment_CashSession_ADR0066 (0.66s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_aberta_ajusta_total_liquido (0.17s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_fechada_fora_de_lote_preserva_snapshot (0.14s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_em_lote_ativo_bloqueia_estorno (0.16s)
--- PASS: TestReversePayment_ADR0066 (0.42s)
--- PASS: TestReversePayment_QA284_EncargosAposEstorno (0.35s)
--- PASS: TestReversePayment_QA284_LIFOLegado (0.30s)
--- PASS: TestReversePayment_QA284_IdempotenciaNota (0.30s)
--- PASS: TestReversePayment_QA284_IntegridadeAutorObrigatorio (0.25s)
--- PASS: TestReversePayment_QA284_RaceLIFO (0.35s)
--- PASS: TestReversePayment_QA284_RaceCashBatch (0.56s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	39.446s
=== RUN   TestMigration0077BackfillFinanceReversePaymentP3
--- PASS: TestMigration0077BackfillFinanceReversePaymentP3 (0.34s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	0.537s
go test P3 exit=0
node allowlist exit=0
1..42
# tests 42
# suites 0
# pass 42
# fail 0
HELP_OK: 36 páginas, índice 4640 bytes gzip, desktop validado pelo manifesto.
help exit=0
```

## Sondas independentes

Usei `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance -run '^TestQA284R2'` em execuções direcionadas. Nos controles de corrida, a transação da sonda segura o lock e grava o estorno antes de liberar a operação observada, com a espera confirmada no PostgreSQL. Na sonda de lote a gravação representa apenas a compensação que a consulta de caixa lê. O primeiro overlay teve erros de importação e de nome de variável, corrigidos antes das execuções abaixo. Seu PASS indica que a sonda produziu evidência, inclusive ao reproduzir um defeito.

```text
    reversal_qa284_test.go:538: INSERT app excedente e sem autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (9999.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:538: INSERT app excedente com autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (9999.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:538: INSERT app parcial com autor: aceito=false erro=ERROR: estorno deve ser integral: payment_amount_reversed (1.00) difere do valor original da baixa (950.00) (SQLSTATE P0001)
    reversal_qa284_test.go:538: INSERT app valor integral sem autor: aceito=false erro=ERROR: null value in column "reversed_by" of relation "payment_reversal" violates not-null constraint (SQLSTATE 23502)
    reversal_qa284_test.go:538: INSERT app composicao e saldo falsos: aceito=true erro=<nil>
    reversal_qa284_test.go:538: INSERT app vinculo settlement omitido: aceito=true erro=<nil>
    reversal_qa284_test.go:538: INSERT app empresa indevida para titulo legado: aceito=true erro=<nil>
    reversal_qa284_test.go:562: replay concorrente nota=500 runas: mesmo_id=true outbox=1 audit=1; nota alterada conflito=true; nota 501 rejeitada=true
    reversal_qa284_test.go:572: audit: nota_presente=false campos_ADR_ausentes=[reversal_id settlement_id]
    reversal_qa284_test.go:572: outbox: nota_presente=false campos_ADR_ausentes=[settlement_id direction reversed_by]
    reversal_qa284_test.go:578: desconto: restaurado=100000 saldo_titulo=100000 saldo_parcela=100000
    reversal_qa284_test.go:582: gatilho nova baixa apos estorno do desconto: valor=1001 aceito=false erro=ERROR: pagamentos excedem o principal da parcela (SQLSTATE P0001)
    reversal_qa284_test.go:582: gatilho nova baixa apos estorno do desconto: valor=1000 aceito=true erro=<nil>
    reversal_qa284_test.go:660: CreateCashBatch esperou no INSERT=true; item esperado=100000 total esperado=100000 Pix esperado=0
sondas exit=0
    reversal_qa284_test.go:711: LIFO aguardou o lock da parcela antes de decidir; baixa anterior rejeitada=true
sonda LIFO exit=0
    reversal_qa284_test.go:765: chaves distintas sob lock: linhas=1 esperado_ja_estornado=false recebido_nao_ultima=true erro=somente a última baixa não estornada da parcela pode ser estornada
sonda duplicidade exit=0
```

Os dois testes de corrida entregues também passaram oito vezes com `go test -count=8 -p 1 ./internal/modules/finance -run '^TestReversePayment_QA284_Race(LIFO|CashBatch)$'`. O caso bloqueante usa a criação inicial do lote, fora do caminho coberto pelo teste entregue.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	7.957s
corridas entregues 8x exit=0
```

O ciclo P3 usa `goose -dir migrations down` para preparar a versão 76, insere dois grupos sintéticos e a concessão original do owner, e executa `up`, `down` e `up`. A saída tabula grupo, total e presença do ID original.

```text
2026/12/14 21:44:35 OK   0077_finance_payment_reversal.sql (37.12ms)
INSERT 0 1
INSERT 0 2
INSERT 0 1
2026/12/14 21:44:35 OK   0077_finance_payment_reversal.sql (96.67ms)
2026/12/14 21:44:35 goose: successfully migrated database to version: 77
admin|1|0
owner|1|1
2026/12/14 21:44:36 OK   0077_finance_payment_reversal.sql (43.07ms)
admin|0|0
owner|1|1
2026/12/14 21:44:36 OK   0077_finance_payment_reversal.sql (94.29ms)
2026/12/14 21:44:36 goose: successfully migrated database to version: 77
admin|1|0
owner|1|1
ciclo P3 exit=0
```
