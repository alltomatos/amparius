# Parecer r3 da #270 — backend da exportação CSV

**Reprovado para integração e publicação em HML.** Os três pontos funcionais do r2 passaram nas sondas, mas a suíte local obrigatória de HTTP falhou em um teste introduzido pelo r3. A falha reproduziu em 7 de 100 execuções. Reteste em 15/12/2026 no working tree sobre `d92824a` (`main` e `origin/main` locais). [Parecer r2](f2-csv-270-backend-parecer-r2-2026-12-15.md)

## Bloqueante

- **P2 · Teste intermitente na infraestrutura HTTP.** `TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire` chama `logs.String()` imediatamente após `http.Get`. O flush já pode ter enviado os cabeçalhos ao cliente enquanto o middleware ainda vai escrever o log. Na suíte completa, a asserção encontrou o buffer vazio. Em uma sonda equivalente que consome o corpo até EOF antes de consultar o log, o cliente e o log registraram 200, sem 202 nem aviso de cabeçalho duplicado. A sonda passou em 100 repetições. **Aceite:** sincronizar o teste entregue com o término da resposta ou com a gravação do evento, manter as asserções de status no fio e no log, e repetir 100 vezes e na suíte local completa de HTTP. [Teste entregue](../../internal/platform/http/server_test.go#L287)

## Fechamento do r2

- **P2 · Diagnóstico da interrupção.** A sonda com 205 pagamentos em PostgreSQL real reproduziu 503 em JSON na consulta inicial e no primeiro enriquecimento Party. Depois de iniciada a resposta, falhas induzidas na segunda consulta, no segundo enriquecimento Party, na escrita e na auditoria deram erro de leitura ao cliente. Cada interrupção gerou um `http_export_aborted` com etapa, rota, tenant e IDs de requisição e trace. Os quatro códigos apareceram no contador, e o proxy Caddy local preservou o 503 e o erro de leitura nas falhas de consulta e auditoria. A execução completa entregou 205 registros e uma auditoria com `row_count=205`. As interrupções não acrescentaram auditorias de sucesso. [Handler](../../internal/modules/finance/payment_export_http.go#L52) · [Recuperação e métricas](../../internal/platform/http/middleware.go#L180)
- **Privacidade.** A sonda não encontrou nome, referência, e-mail sintético ou mensagens brutas de falha nos logs e nas métricas locais dos abortos. A integração existente com estorno confirmou ausência da nota sintética no corpo da exportação, no detalhe da auditoria e no log de acesso. [Integração PostgreSQL](../../internal/modules/finance/payment_export_integration_test.go#L580)
- **P3 · CR isolado.** A referência com CR isolado permaneceu citada com o byte CR original na resposta HTTP. Os testes de Finance passaram com BOM, separador, aspas duplicadas e CRLF entre registros. O serializador mantém um lote de cada vez em memória. [Serializador](../../internal/modules/finance/payment_export.go#L168)
- **P3 · Comportamento do recorder.** A sonda independente confirmou 200 no cliente e no log quando o primeiro flush precede um `WriteHeader(202)`. Passaram os testes focados de log normal e recusas, de interrupção intencional e de panic comum com 500. [Recorder](../../internal/platform/http/response.go#L55) · [Testes da plataforma](../../internal/platform/http/server_test.go#L172)

## Ressalva e evidência pendente

- **P3 · Classificação do prazo de escrita.** Ao expirar deliberadamente o socket antes do flush do último lote, o cliente recebeu 200, 200 de 205 registros e `unexpected EOF`. A operação não gravou auditoria de sucesso, mas o evento saiu como `audit`. O handler usa `http.Flusher`, que não devolve erro. Nesse cenário o erro ficou visível ao serviço na etapa de auditoria. **Aceite:** propagar o erro do flush até a classificação `flush` no cenário de prazo expirado, preservando a interrupção detectável e a ausência de auditoria de sucesso. [Writer HTTP](../../internal/modules/finance/payment_export_http.go#L38) · [Auditoria](../../internal/modules/finance/payment_export.go#L428)
- **NEEDS EVIDENCE · Líder Amparius.** Confirmar em HML os logs e as métricas publicados, a transferência pelo Caddy implantado e o volume operacional sob o prazo de escrita de 15 s. O proxy da sonda usou upstream e dados de teste. A consistência sob alterações concorrentes permanece sem medição. [Prazo da API](../../cmd/api/main.go#L86)

## Comandos e saídas literais

PostgreSQL 16.16 descartável, `goose -dir migrations postgres <DSN administrativa descartável> up`. O papel de aplicação está sem superusuário ou bypass, com login, e RLS ativa em pagamento e título.

```text
2026/12/15 01:35:30 OK   0077_finance_payment_reversal.sql (79.33ms)
2026/12/15 01:35:30 goose: successfully migrated database to version: 77
amparius_app|f|f|t
amparius_app|t|t
```

`go test -count=1 -v ./internal/modules/finance -run '^TestCSV270R3Independent$'` (sonda temporária removida após a execução). Nas duas primeiras execuções, a fixture não tinha usuário e empresa válidos para a auditoria. A execução abaixo usa ambos e confirma o caminho de sucesso.

```text
=== RUN   TestCSV270R3Independent
    zz_csv270_r3_probe_test.go:113: via=api mode=first-db status=503 rows=0 read_err=<nil> stage="" stage_events=0 correlated=false raw_cr=false
    zz_csv270_r3_probe_test.go:114: via=api mode=first-party status=503 rows=0 read_err=<nil> stage="" stage_events=0 correlated=false raw_cr=false
    zz_csv270_r3_probe_test.go:115: via=api mode=success status=400 rows=0 read_err=<nil> stage="" stage_events=0 correlated=false raw_cr=false
    zz_csv270_r3_probe_test.go:116: via=api mode=query status=200 rows=200 read_err=unexpected EOF stage="query" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:117: via=api mode=party status=200 rows=200 read_err=unexpected EOF stage="party" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:118: via=api mode=flush status=200 rows=0 read_err=unexpected EOF stage="flush" stage_events=1 correlated=true raw_cr=false
    zz_csv270_r3_probe_test.go:119: via=api mode=success status=200 rows=205 read_err=<nil> stage="" stage_events=0 correlated=false raw_cr=true
    zz_csv270_r3_probe_test.go:120: via=api mode=deadline status=200 rows=200 read_err=unexpected EOF stage="audit" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:126: via=api mode=audit status=200 rows=205 read_err=unexpected EOF stage="audit" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:140: via=caddy mode=first-db status=503 rows=0 read_err=<nil> stage="" stage_events=0 correlated=false raw_cr=false
    zz_csv270_r3_probe_test.go:141: via=caddy mode=proxy-query status=200 rows=200 read_err=unexpected EOF stage="query" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:142: via=caddy mode=audit status=200 rows=205 read_err=unexpected EOF stage="audit" stage_events=1 correlated=true raw_cr=true
    zz_csv270_r3_probe_test.go:147: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 3
    zz_csv270_r3_probe_test.go:147: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="flush"} 1
    zz_csv270_r3_probe_test.go:147: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="party"} 1
    zz_csv270_r3_probe_test.go:147: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="query"} 2
    zz_csv270_r3_probe_test.go:155: audited_rows=205
    zz_csv270_r3_probe_test.go:157: telemetry_content_leak=false stage_series=4 success_audits=1
--- PASS: TestCSV270R3Independent (1.91s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.164s
```

`go test -count=1 -p 1 -v ./internal/modules/finance -run 'TestFinancePayment.*Export'` (trechos).

```text
--- PASS: TestFinancePaymentExportHTTP (0.09s)
--- PASS: TestFinancePaymentExportHTTPLateFailureAbortsConnection (0.01s)
--- PASS: TestFinancePaymentsExportCSVPostgres (0.80s)
--- PASS: TestFinancePaymentsExportCSVLoneCRPostgres (0.27s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.36s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.714s
targeted finance exit=0
```

`go test -count=1 -p 1 -v ./internal/platform/http -run 'TestRecoverer|TestAccessLog|TestStatusRecorderFlush'` (trechos).

```text
--- PASS: TestAccessLogRotaTenantEDuracao (0.08s)
--- PASS: TestAccessLogSemTenantEmRotaPublica (0.00s)
--- PASS: TestAccessLogRotaEmRecusasAntecipadas (0.00s)
--- PASS: TestRecovererDevolve500 (0.00s)
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.01s)
--- PASS: TestAccessLogRegistraRequisicaoNormalSemAbort (0.00s)
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	1.488s
targeted http exit=0
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/modules/identity ./cmd/api ./internal/platform/http/...` (trechos). Foram usadas as DSNs da célula local. Cenários opcionais dependentes do Control Plane ou de navegador estão fora da evidência.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	43.385s
ok  	github.com/alltomatos/amparius/internal/modules/identity	45.105s
ok  	github.com/alltomatos/amparius/cmd/api	3.542s
--- FAIL: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
    server_test.go:311: log de acesso não refletiu o status 200 realmente enviado:
FAIL
FAIL	github.com/alltomatos/amparius/internal/platform/http	1.796s
FAIL
regression exit=1
```

`go test -count=100 ./internal/platform/http -run '^TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire$'` e a sonda com consumo da resposta até EOF (`go test -count=1 -v ./internal/platform/http -run '^TestCSV270R3RecorderAfterEOF$'`, seguida de `-count=100`). A sonda temporária foi removida.

```text
repetitions=100 failures=7 exit=1
--- FAIL: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.07s)
    server_test.go:311: log de acesso não refletiu o status 200 realmente enviado:
FAIL	github.com/alltomatos/amparius/internal/platform/http	1.991s
=== RUN   TestCSV270R3RecorderAfterEOF
    zz_csv270_r3_recorder_probe_test.go:35: wire_status=200 access_log_200=true access_log_202=false duplicate_header_warning=false
--- PASS: TestCSV270R3RecorderAfterEOF (0.09s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	1.834s
ok  	github.com/alltomatos/amparius/internal/platform/http	2.025s
recorder probe single exit=0 repeat exit=0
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
# duration_ms 269.007
allowlist exit=0
HELP_OK: 37 páginas, índice 4792 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff exit=0
```
