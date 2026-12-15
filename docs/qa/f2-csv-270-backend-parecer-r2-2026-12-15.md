# Parecer r2 da #270 — backend da exportação CSV

**Reprovado para integração e publicação.** O reteste em `d92824a` confirmou as respostas esperadas nas falhas inicial, intermediária e de auditoria, tanto pela API local quanto por um Caddy local. O critério do r1 de diagnosticar a interrupção na API continua aberto. [Parecer r1](f2-csv-270-backend-parecer-2026-12-15.md) · [Contrato](../contracts/finance-titles-payments-v1.md#get-v1financepaymentsexportcsv)

## Reteste dos achados do r1

- **Primeira consulta · encerrado.** Com o pool fechado e com falha injetada no primeiro enriquecimento Party, o cliente recebeu 503 em JSON com `FINANCE_UNAVAILABLE` e sem `Content-Disposition`. A API consulta e enriquece o primeiro lote antes de escrever o BOM. [Repositório](../../internal/modules/finance/payment_export.go#L281)
- **Interrupção após iniciar o CSV · transporte corrigido.** Com 205 pagamentos semeados, fechei o pool dedicado depois da leitura do primeiro lote para falhar na segunda consulta. O cliente recebeu 200 e 200 registros antes de `unexpected EOF`. Em outra requisição, um gatilho temporário rejeitou a gravação de sucesso em `audit.log`. O cliente recebeu 205 registros e `unexpected EOF`, com zero auditorias de sucesso. O Caddy local reproduziu os dois casos. O diagnóstico e o erro de flush permanecem pendentes. [Handler](../../internal/modules/finance/payment_export_http.go#L52)
- **Parâmetros vazios · encerrado.** `limit=`, `limit=%20` e `cursor=` retornaram 400. [Parser](../../internal/modules/finance/payment_export.go#L80)
- **CR isolado · ressalva P3.** O texto deixou de ser concatenado, mas o CSV normaliza o CR isolado para CRLF. A sonda confirmou a mudança de bytes. O teste entregue verifica apenas a presença dos fragmentos de texto. O contrato prevê citação de caracteres de controle e não descreve essa normalização. **Aceite:** preservar o CR no campo ou registrar explicitamente a normalização no contrato e exigir o resultado exato no teste. [Serialização](../../internal/modules/finance/payment_export.go#L103) · [Teste](../../internal/modules/finance/payment_export_integration_test.go#L694)

## Infraestrutura compartilhada

- **P2 · Interrupção sem diagnóstico.** O `recoverer` repassa `http.ErrAbortHandler` antes de registrar erro, e o `accessLog` só registra e mede quando o handler retorna normalmente. A sonda contou cinco acessos para sete requisições diretas. As duas interrompidas ficaram fora do log e da métrica. Perde-se a distinção operacional entre uma interrupção na consulta e uma falha de trilha. **Aceite:** registrar cada interrupção uma vez com código de etapa de cardinalidade finita e correlação por request/trace, sem conteúdo do CSV ou erro bruto. Cobrir o caso com a cadeia HTTP real e preservar o 500 e o log para panics comuns. [Log de acesso](../../internal/platform/http/middleware.go#L56) · [Recuperação](../../internal/platform/http/middleware.go#L164)
- **P3 · Status inconsistente no flush implícito.** Em uma rota sintética com a cadeia da plataforma, chamar `Flush()` antes de `WriteHeader(202)` resultou em 200 no cliente, 202 no log e aviso de cabeçalho duplicado. O CSV confirma o 200 explicitamente antes do primeiro flush. O efeito é do recorder compartilhado por todas as rotas. **Aceite:** sincronizar o status do recorder com o commit implícito do flush e cobrir a ordem com regressão da plataforma. [Recorder](../../internal/platform/http/response.go#L19)
- **Prazo de escrita.** A API mantém `WriteTimeout: 15s`. Em uma sonda que antecipou o vencimento do socket imediatamente antes do último flush, o cliente recebeu `unexpected EOF`, o último registro ficou fora da resposta e não houve auditoria de sucesso. O flush da implementação usa `http.Flusher`, que não retorna erro ao chamador. A sonda verificou o desfecho nessa falha induzida. [Writer da exportação](../../internal/modules/finance/payment_export_http.go#L36) · [Prazo da API](../../cmd/api/main.go#L86)

**NEEDS EVIDENCE · Líder Amparius.** O Caddy da sonda é um proxy local descartável com upstream de teste. A allowlist do Caddyfile do projeto foi testada à parte. Logs publicados, comportamento com volume operacional sob o timeout de 15 s e consistência de dados sob alterações concorrentes permanecem sem validação em HML.

## Comandos e saídas literais

Sonda em PostgreSQL 16.16 descartável, `goose -dir migrations postgres <DSN administrativa descartável> up`. As duas últimas linhas mostram o papel de aplicação sem superusuário nem bypass, com login, e RLS ativa em pagamento e título. A sonda temporária foi removida.

```text
2026/12/15 01:12:28 OK   0077_finance_payment_reversal.sql (77.33ms)
2026/12/15 01:12:28 goose: successfully migrated database to version: 77
amparius_app|f|f|t
amparius_app|t|t
```

`go test -count=1 -v ./internal/modules/finance -run '^TestCSV270R2Independent$'`

```text
=== RUN   TestCSV270R2Independent
    zz_csv270_r2_probe_test.go:93: via=api mode=first-db query="" status=503 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:94: via=api mode=first-party query="" status=503 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:95: via=api mode=mid-direct query="" status=200 records=200 read_err=unexpected EOF request_err=<nil>
    zz_csv270_r2_probe_test.go:96: via=api mode=audit query="?limit=" status=400 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:96: via=api mode=audit query="?limit=%20" status=400 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:96: via=api mode=audit query="?cursor=" status=400 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:97: via=api mode=audit query="" status=200 records=205 read_err=unexpected EOF request_err=<nil>
    zz_csv270_r2_probe_test.go:97: isolated_cr=false normalized_crlf=true
    zz_csv270_r2_probe_test.go:102: export_success_audits=0 access_logs=5 abort_logged=false export_200_duration_metric=false
    zz_csv270_r2_probe_test.go:118: via=caddy mode=first-db query="" status=503 records=0 read_err=<nil> request_err=<nil>
    zz_csv270_r2_probe_test.go:119: via=caddy mode=mid-proxy query="" status=200 records=200 read_err=unexpected EOF request_err=<nil>
    zz_csv270_r2_probe_test.go:120: via=caddy mode=audit query="" status=200 records=205 read_err=unexpected EOF request_err=<nil>
    zz_csv270_r2_probe_test.go:120: isolated_cr=false normalized_crlf=true
--- PASS: TestCSV270R2Independent (1.68s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.938s
```

`go test -count=1 -p 1 -v ./internal/modules/finance -run 'TestFinancePayment.*Export'` (trechos).

```text
--- PASS: TestFinancePaymentExportHTTP (0.08s)
--- PASS: TestFinancePaymentExportHTTPLateFailureAbortsConnection (0.01s)
--- PASS: TestFinancePaymentsExportCSVPostgres (0.89s)
--- PASS: TestFinancePaymentsExportCSVLoneCRPostgres (0.26s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.31s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.764s
targeted exit=0
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/modules/identity ./cmd/api ./internal/platform/http/...` com a célula descartável. Cenários opcionais que exigem Control Plane ou navegador estão fora desta evidência.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	44.363s
ok  	github.com/alltomatos/amparius/internal/modules/identity	45.810s
ok  	github.com/alltomatos/amparius/cmd/api	3.529s
ok  	github.com/alltomatos/amparius/internal/platform/http	1.663s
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
# duration_ms 252.8529
allowlist exit=0
HELP_OK: 37 páginas, índice 4792 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff exit=0
```

`go test -count=1 -v ./internal/modules/finance -run '^TestCSV270R2Deadline$'` e `go test -count=1 -v ./internal/platform/http -run '^TestCSV270R2RecorderFlush$'`. As sondas temporárias registram o comportamento observado.

```text
=== RUN   TestCSV270R2Deadline
    zz_csv270_r2_deadline_test.go:65: deadline_injected=true status=200 last_record_on_wire=false client_read_err=unexpected EOF success_audits=0
--- PASS: TestCSV270R2Deadline (0.30s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	0.550s
=== RUN   TestCSV270R2RecorderFlush
    zz_csv270_r2_flush_test.go:34: wire_status=200 access_logs_status_202=true duplicate_header_warning=true read_error=<nil>
--- PASS: TestCSV270R2RecorderFlush (0.09s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	1.747s
```
