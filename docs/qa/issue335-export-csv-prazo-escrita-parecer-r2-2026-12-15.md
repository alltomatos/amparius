# Parecer r2 da #335 — prazo de escrita da exportação CSV

**Reprovado para integração.** Reteste local de 15/12/2026, base `a6114e1` e alterações da fatia no working tree. O teto de escrita de 700 ms foi aplicado à conexão. A classificação da falha na descarga do último lote ainda viola o contrato. [Parecer r1](issue335-export-csv-prazo-escrita-parecer-2026-12-15.md)

## Achados e critérios de aceite

1. **P2 · O recorder ainda descarta o erro do flush.** O Go resolve `ResponseController.Flush()` na ordem `FlushError`, `http.Flusher`, `Unwrap`. O recorder já implementa `http.Flusher`. Sua chamada retorna sem erro, sem chegar ao `FlushError` da resposta real. Em uma sonda com o handler e middleware de produção, o socket retornou timeout em 701 ms e o writer devolveu os seis bytes como escritos, com erro nulo. No PostgreSQL real, após consumir o cabeçalho CSV de 39 colunas e parar antes do lote final, o cliente recebeu `unexpected EOF`, o contador registrou uma ocorrência em `stage=audit`, o log registrou `audit` e a consulta encontrou zero auditorias de sucesso. A amostra verificada ficou livre dos valores sintéticos inspecionados. O teste entregue para no começo da resposta e pode passar por uma escrita posterior que observa o contexto cancelado. **Aceite:** propagar o erro original da descarga pelo recorder, preservar o status implícito 200 e comprovar que a perda no último lote gera exatamente um aborto correlacionado em `flush` no log e na métrica, com EOF no cliente, sem auditoria de sucesso nem conteúdo da exportação. Exercitar também a perda na descarga inicial do BOM, cujo erro hoje é rotulado como `unknown` pelo handler se chegar sem etapa. [Recorder](../../internal/platform/http/response.go#L55) · [Writer](../../internal/modules/finance/payment_export_http.go#L99) · [Etapa do BOM](../../internal/modules/finance/payment_export.go#L368)
2. **P2 · A seção #335 ainda descreve uma janela fixa por lote sem a regra de limite total na conexão.** A implementação arma o menor entre `agora + 15 s` e o prazo efetivo do contexto, que pode vencer antes. A seção documenta 5 minutos via contexto e exemplifica `stage=query`, mas omite a regra do menor prazo e a etapa esperada quando o vencimento acontece durante escrita/flush. **Aceite:** explicitar os dois limites, definir a etapa pelo ponto da falha e alinhar a promessa de observabilidade ao resultado do teste. [Contrato](../contracts/finance-titles-payments-v1.md#prazo-de-escrita-e-teto-total-335-follow-up-da-270)

3. **P2 · O teste de integração tem corrida no buffer de log.** O detector confirmou a leitura do buffer de log em paralelo à escrita do handler. Sincronizar pelo encerramento do handler ou usar um buffer com exclusão mútua. O teste deve passar sob `-race` e verificar também o contador com a etapa esperada.

## Evidências favoráveis e pendências

- O teto de 700 ms passou nas duas rodadas do teste entregue e na sonda independente. O leitor parado com orçamento total de produção também foi cortado em 15,00 s nas duas rodadas.
- A renovação entregou os 6.000 bytes esperados em cerca de 20,6 s em cada rodagem. O caso usa `WriteTimeout` de 2 s e percorre mais de 15 s, a janela que seria armada só no início. O controle negativo preserva esse primeiro armamento e remove apenas a renovação por escrita.
- O `Unwrap()` libera o acesso ao prazo de escrita. O caminho comum de status, a interface `http.Flusher` da #270 e o `WriteTimeout` global de 15 s foram preservados no código e cobertos pelos testes locais de regressão. O contexto derivado tem cancelamento por `defer` e o código da rota não cria goroutine própria.
- **NEEDS EVIDENCE · Líder Amparius.** Após a correção, verificar pelo Caddy publicado em HML a transferência progressiva acima de 15 s, o aborto no último lote e a correlação da telemetria. O reteste r2 usou uma conexão HTTP controlada e PostgreSQL descartável. O Caddy real do r1 e a allowlist local não comprovam a versão r2 em HML.

## Comandos e saídas literais

Os overlays foram escritos em diretório temporário e preservaram os arquivos da entrega. A sonda sintética leu o primeiro lote e parou no segundo. A sonda com PostgreSQL carregou um pagamento, leu o cabeçalho, bloqueou a descarga do lote final e aguardou o término do handler antes de ler o log, a métrica e a auditoria.

PostgreSQL 16 em contêiner descartável. Papel da aplicação com login próprio, sem superusuário nem bypass de RLS. RLS ativa em pagamentos e títulos.


`goose -dir migrations postgres <DSN descartável> up` e checagem de papel/RLS em `psql`.

```text
2026/12/15 07:53:13 OK   0077_finance_payment_reversal.sql (101.35ms)
2026/12/15 07:53:13 goose: successfully migrated database to version: 77
amparius_app|f|f|t
payment|t
title|t
```

`go test -count=2 -v -p 1 ./internal/modules/finance -run "^TestFinancePaymentExport(WriteDeadline|AbortStageFlushPostgres)" -timeout 3m`.

```text
=== RUN   TestFinancePaymentExportAbortStageFlushPostgres
--- PASS: TestFinancePaymentExportAbortStageFlushPostgres (1.21s)
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (20.63s)
=== RUN   TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal
--- PASS: TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal (0.70s)
=== RUN   TestFinancePaymentExportWriteDeadlineCortaLeitorParado
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
=== RUN   TestFinancePaymentExportAbortStageFlushPostgres
--- PASS: TestFinancePaymentExportAbortStageFlushPostgres (1.10s)
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (20.64s)
=== RUN   TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal
--- PASS: TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal (0.70s)
=== RUN   TestFinancePaymentExportWriteDeadlineCortaLeitorParado
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	75.170s
repeat exit=0
```

`go test -overlay=<sondas> -count=1 -v ./internal/modules/finance -run "^TestQA335" -timeout 25s`.

```text
=== RUN   TestQA335FinalDataFlushPostgres
    zz_qa335_r2_pg_test.go:195: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 1
    zz_qa335_r2_pg_test.go:198: http_status=200 column_count=39 blocked_for=769ms read_error=unexpected EOF success_audits=0 pii=false stage_flush=false stage_audit=true
    zz_qa335_r2_pg_test.go:202: final flush telemetry or audit does not match the acceptance criteria
--- FAIL: TestQA335FinalDataFlushPostgres (1.18s)
=== RUN   TestQA335BlockedFinalFlush
    zz_qa335_r2_test.go:95: {"client_error":"unexpected EOF","context_error":"context canceled","elapsed":"701ms","first":"first","status":200,"wire_error":"write pipe: i/o timeout","writer_bytes":6,"writer_error":"\u003cnil\u003e"}
    zz_qa335_r2_test.go:101: socket flush timed out and CSV writer reported success
--- FAIL: TestQA335BlockedFinalFlush (0.70s)
FAIL
FAIL	github.com/alltomatos/amparius/internal/modules/finance	2.126s
FAIL
probes exit=1
```

Mesmo comando com um `FlushError() error` no recorder via overlay de controle. O controle encaminhou a descarga ao writer original.

```text
=== RUN   TestQA335FinalDataFlushPostgres
    zz_qa335_r2_pg_test.go:195: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="flush"} 1
    zz_qa335_r2_pg_test.go:198: http_status=200 column_count=39 blocked_for=761ms read_error=unexpected EOF success_audits=0 pii=false stage_flush=true stage_audit=false
--- PASS: TestQA335FinalDataFlushPostgres (1.16s)
=== RUN   TestQA335BlockedFinalFlush
    zz_qa335_r2_test.go:95: {"client_error":"unexpected EOF","context_error":"context canceled","elapsed":"701ms","first":"first","status":200,"wire_error":"write pipe: i/o timeout","writer_bytes":6,"writer_error":"write pipe: i/o timeout"}
--- PASS: TestQA335BlockedFinalFlush (0.70s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.143s
flushcontrol exit=0
```

`go test -overlay=<sem renovação por escrita> -count=1 -v ./internal/modules/finance -run "^TestFinancePaymentExportWriteDeadlineRenovaPorLote$" -timeout 45s`. A falha era o resultado esperado.

```text
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
    payment_export_write_deadline_test.go:198: ler a resposta HTTP falhou: unexpected EOF
--- FAIL: TestFinancePaymentExportWriteDeadlineRenovaPorLote (15.28s)
FAIL
FAIL	github.com/alltomatos/amparius/internal/modules/finance	15.582s
FAIL
negative exit=1
```

`go test -race -count=1 -v ./internal/modules/finance -run "^TestFinancePaymentExportAbortStageFlushPostgres$" -timeout 30s` (trechos).

```text
WARNING: DATA RACE
Write at 0x00c000422b10 by goroutine 72:
      C:/Program Files/Go/src/bytes/buffer.go:151 +0x2d1
      C:/Program Files/Go/src/bytes/buffer.go:179 +0xc4
Previous read at 0x00c000422b10 by goroutine 8:
      C:/Program Files/Go/src/bytes/buffer.go:71 +0x1fc9
      D:/dev/amparius/internal/modules/finance/payment_export_abort_stage_integration_test.go:161 +0x1fa6
WARNING: DATA RACE
Write at 0x00c000422b28 by goroutine 72:
      C:/Program Files/Go/src/bytes/buffer.go:154 +0x3ba
      C:/Program Files/Go/src/bytes/buffer.go:179 +0xc4
Previous read at 0x00c000422b28 by goroutine 8:
      C:/Program Files/Go/src/bytes/buffer.go:71 +0x1fb0
      D:/dev/amparius/internal/modules/finance/payment_export_abort_stage_integration_test.go:161 +0x1fa6
WARNING: DATA RACE
      C:/Program Files/Go/src/bytes/buffer.go:71 +0x1fc9
      D:/dev/amparius/internal/modules/finance/payment_export_abort_stage_integration_test.go:161 +0x1fa6
Previous write at 0x00c000422b10 by goroutine 72:
      C:/Program Files/Go/src/bytes/buffer.go:155 +0x3fe
      C:/Program Files/Go/src/bytes/buffer.go:179 +0xc4
WARNING: DATA RACE
      C:/Program Files/Go/src/bytes/buffer.go:71 +0x2013
      D:/dev/amparius/internal/modules/finance/payment_export_abort_stage_integration_test.go:161 +0x1fa6
Previous write at 0x00c000554140 by goroutine 72:
      C:/Program Files/Go/src/bytes/buffer.go:181 +0x118
    testing.go:1490: race detected during execution of test
--- FAIL: TestFinancePaymentExportAbortStageFlushPostgres (1.22s)
FAIL
FAIL	github.com/alltomatos/amparius/internal/modules/finance	1.372s
FAIL
race exit=1
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/platform/http/... -timeout 4m`.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	97.689s
ok  	github.com/alltomatos/amparius/internal/platform/http	1.819s
regression exit=0
```

`go test -count=1 -v ./internal/platform/http -run "TestRecoverer|TestAccessLog|TestStatusRecorderFlush"`.

```text
=== RUN   TestAccessLogRotaTenantEDuracao
--- PASS: TestAccessLogRotaTenantEDuracao (0.07s)
=== RUN   TestAccessLogSemTenantEmRotaPublica
--- PASS: TestAccessLogSemTenantEmRotaPublica (0.00s)
=== RUN   TestAccessLogRotaEmRecusasAntecipadas
=== RUN   TestAccessLogRotaEmRecusasAntecipadas/401_sem_portador_válido
=== RUN   TestAccessLogRotaEmRecusasAntecipadas/403_de_permissão
=== RUN   TestAccessLogRotaEmRecusasAntecipadas/429_do_limite_por_usuário
=== RUN   TestAccessLogRotaEmRecusasAntecipadas/204_de_rota_dev-only
--- PASS: TestAccessLogRotaEmRecusasAntecipadas (0.00s)
    --- PASS: TestAccessLogRotaEmRecusasAntecipadas/401_sem_portador_válido (0.00s)
    --- PASS: TestAccessLogRotaEmRecusasAntecipadas/403_de_permissão (0.00s)
    --- PASS: TestAccessLogRotaEmRecusasAntecipadas/429_do_limite_por_usuário (0.00s)
    --- PASS: TestAccessLogRotaEmRecusasAntecipadas/204_de_rota_dev-only (0.00s)
=== RUN   TestRecovererDevolve500
--- PASS: TestRecovererDevolve500 (0.00s)
=== RUN   TestRecovererRegistraInterrupcaoDeExportComEtapa
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.00s)
=== RUN   TestAccessLogRegistraRequisicaoNormalSemAbort
--- PASS: TestAccessLogRegistraRequisicaoNormalSemAbort (0.00s)
=== RUN   TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	1.859s
http exit=0
```

`go build ./...`, `go vet ./...`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs`, `node scripts/help/build.mjs --check` e `git diff --check` (trechos).

```text
build exit=0
vet exit=0
# tests 50
# suites 0
# pass 50
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 277.8469
allowlist exit=0
HELP_OK: 37 páginas, índice 4794 bytes gzip, desktop validado pelo manifesto.
help exit=0
warning: in the working copy of 'internal/modules/finance/payment_export_http.go', LF will be replaced by CRLF the next time Git touches it
warning: in the working copy of 'internal/platform/http/response.go', LF will be replaced by CRLF the next time Git touches it
diff exit=0
```

Sem commit ou push.
