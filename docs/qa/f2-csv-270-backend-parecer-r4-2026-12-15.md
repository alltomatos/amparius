# Parecer r4 da #270 — backend da exportação CSV

**Aprovado para avançar ao frontend do botão de exportar, com ressalva P3 de diagnóstico no prazo de escrita.** Revisão local em 15/12/2026 no working tree sobre `d92824a`. [Parecer r3](f2-csv-270-backend-parecer-r3-2026-12-15.md)

## Fechamento do bloqueante do r3

O teste agora drena o corpo e aguarda o fim da cadeia HTTP por um canal antes de ler o buffer de log. Isso sincroniza o teste também quando o handler aborta com `http.ErrAbortHandler`. As asserções continuam exigindo HTTP 200 no cliente e no log após o flush implícito, sem 202 no log. Os quatro testes passaram 100 vezes cada, tanto na execução normal quanto com `-race`. No r3, o teste do recorder havia falhado em 7 de 100 execuções. [Correção em server_test.go](../../internal/platform/http/server_test.go#L195)

## Escopo conferido

- Os identificadores de conteúdo de `middleware.go`, `response.go` e `server.go` coincidem com os capturados no r3. `production_http.go` e o Caddyfile também coincidem com os identificadores observados no r1.
- Para os dois fontes novos do CSV, o r3 não deixou identificadores de conteúdo. Comparei os trechos de implementação inspecionados no r3 e conferi os horários de gravação locais, ambos anteriores ao r3. Não encontrei mudança de produção nessa comparação. A identidade byte a byte dos dois arquivos novos permanece sem referência histórica. Os hashes atuais ficam registrados abaixo, na ordem `payment_export.go` e `payment_export_http.go`.

## Ressalva e homologação

- **P3 · Diagnóstico de prazo de escrita.** Na sonda do r3, o vencimento do prazo no último flush foi registrado como `audit`. O cliente detectou truncamento e não houve auditoria de sucesso. A correção do teste no r4 fecha o bloqueante e a classificação do evento continua pendente. [Evidência do r3](f2-csv-270-backend-parecer-r3-2026-12-15.md#ressalva-e-evidência-pendente)
- **NEEDS EVIDENCE · Líder Amparius.** Confirmar em HML o botão quando integrado, o download pelo Caddy publicado, os logs e as métricas da interrupção e o volume operacional sob o prazo de 15 s. O r4 validou o backend local.

## Comandos e saídas literais

`git diff`, `git hash-object` e `git rev-parse --short` para o escopo.

```text
d92824a
d92824a
index 6b1bee2..3382ab1 100644
index 5539066..8206169 100644
index 8d84b47..7258395 100644
index 73ab9ae..fc4ba02 100644
index 789130f..3ad5b8d 100644
21b2579e3ce7fe4fb3b404acb537ae879bf4bb0d
00e34cd7b4d526d4d5870dd9f3a39d9b969ac8e6
```

PostgreSQL 16.16 descartável, `goose -dir migrations postgres <DSN administrativa descartável> up`. Papel de aplicação com login, sem superusuário nem bypass, e RLS ativa em pagamento e título.

```text
/var/run/postgresql:5432 - accepting connections
CREATE ROLE
2026/12/15 01:46:14 OK   0077_finance_payment_reversal.sql (74.12ms)
2026/12/15 01:46:14 goose: successfully migrated database to version: 77
amparius_app|f|f|t
amparius_app|t|t
```

`go test -json -count=100 ./internal/platform/http -run '^(TestRecovererDevolve500|TestRecovererRegistraInterrupcaoDeExportComEtapa|TestAccessLogRegistraRequisicaoNormalSemAbort|TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire)$'`, repetido com `-race`. As contagens foram agregadas dos eventos `pass` emitidos pelo Go.

```text
TestAccessLogRegistraRequisicaoNormalSemAbort: 100
TestRecovererDevolve500: 100
TestRecovererRegistraInterrupcaoDeExportComEtapa: 100
TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire: 100
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	2.129s
standard repetitions pass=400 exit=0
TestAccessLogRegistraRequisicaoNormalSemAbort: 100
TestRecovererDevolve500: 100
TestRecovererRegistraInterrupcaoDeExportComEtapa: 100
TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire: 100
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	3.431s
race repetitions pass=400 exit=0
```

`go test -count=1 -p 1 -v ./internal/modules/finance -run 'TestFinancePayment.*Export'` (trechos).

```text
--- PASS: TestFinancePaymentExportHTTP (0.09s)
--- PASS: TestFinancePaymentExportHTTPLateFailureAbortsConnection (0.00s)
--- PASS: TestFinancePaymentsExportCSVPostgres (0.82s)
--- PASS: TestFinancePaymentsExportCSVLoneCRPostgres (0.26s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.30s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.658s
targeted finance exit=0
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/modules/identity ./cmd/api ./internal/platform/http/...` com as DSNs da célula descartável. Cenários opcionais que exigem Control Plane ou navegador estão fora desta evidência.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	43.309s
ok  	github.com/alltomatos/amparius/internal/modules/identity	44.765s
ok  	github.com/alltomatos/amparius/cmd/api	3.496s
ok  	github.com/alltomatos/amparius/internal/platform/http	1.713s
regression exit=0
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
# duration_ms 255.3346
allowlist exit=0
HELP_OK: 37 páginas, índice 4792 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff exit=0
```
