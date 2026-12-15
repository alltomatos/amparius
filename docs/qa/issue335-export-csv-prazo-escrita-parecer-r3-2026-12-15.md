# Parecer r3 da #335 — prazo de escrita da exportação CSV

**Aprovado para integração e avanço à homologação, com ressalvas P3.** Reteste local de 15/12/2026 sobre `a6114e1` e alterações da fatia no working tree. Os três achados do r2 foram encerrados. [Parecer r2](issue335-export-csv-prazo-escrita-parecer-r2-2026-12-15.md)

## Critérios verificados

1. **Propagação da falha e telemetria da #270.** O `statusRecorder.FlushError()` permite que o `ResponseController` devolva o erro real de descarga. As sondas independentes repetiram a falha no último lote e acrescentaram o bloqueio na descarga do BOM. Com PostgreSQL real, cada tentativa registrou exatamente um `http_export_aborted` correlacionado por requisição e trace e uma ocorrência do contador em `stage=flush`. O cliente recebeu `unexpected EOF`, a consulta confirmou zero auditorias de sucesso e os marcadores sintéticos não apareceram na telemetria inspecionada. O controle sem `FlushError` reproduziu o erro engolido no teste da plataforma. [Recorder](../../internal/platform/http/response.go#L73) · [BOM](../../internal/modules/finance/payment_export.go#L368)
2. **Prazo e proteção contra regressão.** A sonda bloqueou a conexão após o primeiro trecho e mediu 701 ms com teto de 700 ms. O erro observado pelo writer foi o mesmo timeout do socket. O teste progressivo compara os 6.000 bytes recebidos e estende a transferência além de 15 s. O controle que removeu só a renovação antes de cada escrita, preservando o primeiro armamento, falhou com timeout aos 15,00 s. [Prazo da rota](../../internal/modules/finance/payment_export_http.go#L74)
3. **Corrida e regressões.** A suíte completa de Finance e plataforma HTTP passou com e sem detector de corridas. O buffer do teste de integração serializa as leituras e escritas. As verificações de HTTP cobriram status, observabilidade de abortos e `Flusher` da #270. O `WriteTimeout` global permanece em 15 s. [Servidor](../../cmd/api/main.go#L86)
4. **Contrato.** Documenta o menor entre `agora + 15 s` e o prazo efetivo do contexto, além da classificação por etapa após início da transferência. A verificação de contexto entre lotes e o tratamento do BOM correspondem ao código. [Contrato #335](../contracts/finance-titles-payments-v1.md#prazo-de-escrita-e-teto-total-335-follow-up-da-270)

## Ressalvas e pendência de homologação

- **P3 · Precisão do contrato.** O contexto de cinco minutos começa no handler após a validação dos filtros e antes da primeira consulta. A redação «desde o início da requisição» inclui implicitamente etapas anteriores de autenticação e filtros. A menção a `stage=query` no parágrafo final pode ser lida como aplicável à primeira consulta. Antes do streaming a resposta usa o envelope de erro, conforme o contrato base. Ajuste editorial sugerido para delimitar os dois casos.
- **P3 · Diagnóstico do teste.** O teste PostgreSQL espera até 20 s pelo log, mas a mensagem de falha ainda diz «em até 5s». O teste automatizado confere o log. A sonda independente também confirmou a métrica, o erro do cliente e a ausência de auditoria de sucesso.
- **NEEDS EVIDENCE · Líder Amparius.** Em HML, retestar transferência acima de 15 s e interrupção no lote final pelo Caddy publicado. Conferir a trilha de auditoria e o contador por etapa. O r3 foi provado localmente com API, conexão HTTP controlada e banco descartável, sem medição contínua de cinco minutos em HML.

## Comandos e saídas literais

O PostgreSQL 16 usou um banco descartável com as 77 migrações. O papel da aplicação tem login próprio e RLS ativa, sem superusuário nem bypass. As sondas e os controles usaram overlays temporários.

`goose -dir migrations postgres <DSN descartável> up` e verificação do papel/RLS em `psql`.

```text
2026/12/15 08:28:43 OK   0077_finance_payment_reversal.sql (103.51ms)
2026/12/15 08:28:43 goose: successfully migrated database to version: 77
amparius_app|f|f|t
payment|t
title|t
role exit=0
```

`go test -overlay=<sondas> -count=1 -v ./internal/modules/finance -run "^TestQA335" -timeout 45s`. No caso do lote final, consumiu-se o cabeçalho CSV completo antes de interromper a leitura. Na sonda do BOM, nenhum byte da resposta foi consumido antes do prazo.

```text
=== RUN   TestQA335FinalDataFlushPostgres
    zz_qa335_r2_pg_test.go:186: one_abort_with_request_and_trace=true
    zz_qa335_r2_pg_test.go:201: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="flush"} 1
    zz_qa335_r2_pg_test.go:204: http_status=200 column_count=39 blocked_for=763ms read_error=unexpected EOF success_audits=0 pii=false stage_flush=true stage_audit=false
--- PASS: TestQA335FinalDataFlushPostgres (1.21s)
=== RUN   TestQA335BlockedFinalFlush
    zz_qa335_r2_test.go:95: {"client_error":"unexpected EOF","context_error":"context canceled","elapsed":"701ms","first":"first","status":200,"wire_error":"write pipe: i/o timeout","writer_bytes":6,"writer_error":"write pipe: i/o timeout"}
--- PASS: TestQA335BlockedFinalFlush (0.70s)
=== RUN   TestQA335BOMFlushPostgres
    zz_qa335_r3_bom_test.go:172: one_abort_with_request_and_trace=true
    zz_qa335_r3_bom_test.go:187: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="flush"} 1
    zz_qa335_r3_bom_test.go:190: blocked_before_first_byte=701ms read_error=unexpected EOF success_audits=0 pii=false stage_flush=true stage_audit=false
--- PASS: TestQA335BOMFlushPostgres (1.09s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	3.256s
probes exit=0
```

`go test -overlay=<sem renovação por escrita> -count=1 -v ./internal/modules/finance -run "^TestFinancePaymentExportWriteDeadlineRenovaPorLote$" -timeout 45s`. Controle negativo com falha esperada.

```text
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
    payment_export_write_deadline_test.go:187: export com leitor lento-progressivo deveria concluir, obteve erro: write pipe: i/o timeout (*net.OpError) timeout=true deadlineExceeded=false canceled=false
--- FAIL: TestFinancePaymentExportWriteDeadlineRenovaPorLote (15.00s)
FAIL
FAIL	github.com/alltomatos/amparius/internal/modules/finance	15.265s
FAIL
negative exit=1
```

`go test -overlay=<sem FlushError> -count=1 -v ./internal/platform/http -run "^TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado$" -timeout 30s`. Controle negativo com falha esperada.

```text
=== RUN   TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado
    response_flusherror_test.go:115: escrita/flush bloqueada deveria retornar erro de timeout, obteve nil (falha engolida)
--- FAIL: TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado (1.00s)
FAIL
FAIL	github.com/alltomatos/amparius/internal/platform/http	2.716s
FAIL
negativeflush exit=1
```

`go test -count=1 -v ./internal/platform/http -run "TestRecoverer|TestAccessLog|TestStatusRecorderFlush"` (trechos).

```text
--- PASS: TestAccessLogRotaTenantEDuracao (0.09s)
--- PASS: TestAccessLogSemTenantEmRotaPublica (0.00s)
--- PASS: TestAccessLogRotaEmRecusasAntecipadas (0.00s)
--- PASS: TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado (1.00s)
--- PASS: TestRecovererDevolve500 (0.00s)
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.00s)
--- PASS: TestAccessLogRegistraRequisicaoNormalSemAbort (0.00s)
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	2.742s
http exit=0
```

`go test -overlay=<sonda de rota comum> -count=1 -v ./internal/platform/http -run "^TestQA335NonExportFlushStatus$"`. O flush inicial fixa 200 na conexão e no log, inclusive quando a rota tenta emitir 202 depois.

```text
=== RUN   TestQA335NonExportFlushStatus
=== RUN   TestQA335NonExportFlushStatus/legacy_flusher
    zz_qa335_r3_test.go:55: mode=legacy_flusher wire_status=200 status_logged_as_200=true body="ordinary-body"
=== RUN   TestQA335NonExportFlushStatus/response_controller
    zz_qa335_r3_test.go:55: mode=response_controller wire_status=200 status_logged_as_200=true body="ordinary-body"
--- PASS: TestQA335NonExportFlushStatus (0.12s)
    --- PASS: TestQA335NonExportFlushStatus/legacy_flusher (0.12s)
    --- PASS: TestQA335NonExportFlushStatus/response_controller (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	2.669s
ordinary exit=0
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/platform/http/... -timeout 5m`.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	112.247s
ok  	github.com/alltomatos/amparius/internal/platform/http	2.931s
regression exit=0
```

`go test -race -count=2 -p 1 -v ./internal/modules/finance/... ./internal/platform/http/... -timeout 8m` (trechos literais das duas rodadas e resultado de cada pacote).

```text
--- PASS: TestFinancePaymentExportAbortStageFlushPostgres (15.50s)
--- PASS: TestFinancePaymentExportHTTP (0.04s)
--- PASS: TestFinancePaymentExportHTTPLateFailureAbortsConnection (0.01s)
--- PASS: TestFinancePaymentsExportCSVPostgres (1.20s)
--- PASS: TestFinancePaymentsExportCSVLoneCRPostgres (0.48s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.59s)
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (20.65s)
--- PASS: TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal (0.70s)
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
--- PASS: TestFinancePaymentExportAbortStageFlushPostgres (15.42s)
--- PASS: TestFinancePaymentExportHTTP (0.03s)
--- PASS: TestFinancePaymentExportHTTPLateFailureAbortsConnection (0.00s)
--- PASS: TestFinancePaymentsExportCSVPostgres (1.05s)
--- PASS: TestFinancePaymentsExportCSVLoneCRPostgres (0.43s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.52s)
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (20.70s)
--- PASS: TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal (0.70s)
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	247.900s
--- PASS: TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado (1.00s)
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.01s)
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
--- PASS: TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado (1.00s)
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.00s)
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	5.229s
race exit=0
```

`go build ./...`, `go vet ./...`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs`, `node scripts/help/build.mjs --check` e `git diff --check` (trechos).

```text
build exit=0
vet exit=0
1..50
# tests 50
# suites 0
# pass 50
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 241.3662
allowlist exit=0
HELP_OK: 37 páginas, índice 4794 bytes gzip, desktop validado pelo manifesto.
help exit=0
warning: in the working copy of 'internal/modules/finance/payment_export_http.go', LF will be replaced by CRLF the next time Git touches it
warning: in the working copy of 'internal/platform/http/response.go', LF will be replaced by CRLF the next time Git touches it
diff exit=0
```

Sem commit ou push.
