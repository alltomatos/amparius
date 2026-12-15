# Parecer de backend da #270 — exportação CSV de pagamentos

**Reprovado para integração e publicação.** Revisão em 15/12/2026 no working tree sobre `d92824a` (`main` e `origin/main` locais). O caminho nominal passou em PostgreSQL real. Falhas de consulta e auditoria podem entregar ao cliente um download com HTTP 200 e leitura concluída, embora a exportação tenha falhado. [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md) · [Contrato](../contracts/finance-titles-payments-v1.md#get-v1financepaymentsexportcsv)

## Bloqueantes

1. **P2 · CSV-02 · Primeira falha de consulta vira CSV vazio com sucesso.** O repositório escreve BOM e cabeçalho antes de consultar o primeiro lote. Com o pool PostgreSQL fechado, um cliente HTTP real recebeu 200, conteúdo CSV e fim normal da leitura. Uma falha antes de obter o primeiro lote pode ser interpretada como ausência de pagamentos. **Aceite:** consultar e enriquecer o primeiro lote antes de iniciar o CSV. Falhas iniciais de banco ou Party retornam 503 em JSON, sem BOM, cabeçalho de download ou auditoria de sucesso. Uma consulta vazia concluída continua entregando cabeçalho e auditando zero linhas. [Repositório](../../internal/modules/finance/payment_export.go#L239)
2. **P2 · CSV-02 · Falha após a primeira escrita vira download aparentemente íntegro.** O handler retorna normalmente quando o serviço falha após iniciar o CSV. A sonda com serviço simulado escreveu uma linha válida antes de retornar erro. O cliente recebeu 200 e leu até o fim sem erro. No código real, o mesmo caminho recebe falha de lote posterior ou do `audit.AppendTx`, que roda depois da serialização. Isso permite importar totais incompletos ou receber dados sem a trilha obrigatória. **Aceite:** interromper a resposta de modo detectável pelo cliente após início do download (inclusive pelo Caddy), conservar a memória limitada e emitir diagnóstico sem PII. Cobrir em HTTP real falha após lote e falha ao persistir a auditoria. Sucesso utilizável deve corresponder a uma entrada de auditoria com a contagem correta. [Handler](../../internal/modules/finance/payment_export_http.go#L58) · [Auditoria ao final](../../internal/modules/finance/payment_export.go#L316)

## Ressalvas

- **P3 · CSV-01.** `?limit=` e `?limit=%20` passam como filtro omitido e exportam todas as linhas. O contrato exige 400 para a presença da chave. **Aceite:** rejeitar `limit` e `cursor` por presença, inclusive vazios, antes de chamar o serviço. [Parser](../../internal/modules/finance/payment_export.go#L72)
- **P3 · CSV-02.** Com `UseCRLF`, um CR isolado no meio de um texto é descartado pelo serializador. O contrato prevê citação de campos com CR. **Aceite:** cobrir ida e volta de referências com CR isolado e CRLF e alinhar o resultado ao contrato. [Serialização](../../internal/modules/finance/payment_export.go#L256)

## Evidência aprovada

- **CSV-01.** A rota usa `finance:read` e a mesma consulta da lista para datas civis inclusivas em São Paulo, direção, método e CNPJ. O teste PostgreSQL confirmou filtros combinados, quantidade e soma, exclusão de outro tenant, recorte restrito, legado sem CNPJ visível apenas no escopo global, 401, 403, 400 nos casos cobertos e 503 sem escopo. O nome da contraparte vem do serviço Party fora da transação Finance. [Rotas](../../internal/modules/finance/production_http.go#L85) · [Consulta](../../internal/modules/finance/payment_read.go#L258) · [Integração](../../internal/modules/finance/payment_export_integration_test.go#L110)
- **CSV-02 e CSV-1/CSV-2.** Os testes passaram com 39 colunas, BOM, separador, ordem, centavos, horários UTC, nome datado em São Paulo, legado, estorno, nomes e referências. O código aplica os seis prefixos previstos no contrato aos dois campos livres e omite a nota de estorno. A integração confirmou quoting e neutralização nas amostras, ator, filtros e contagem na auditoria, valores livres ausentes dos logs locais e outbox inalterado. A leitura no repositório passou com 205 linhas em lotes de 200 e a falha injetada no writer não criou auditoria. [Serializador](../../internal/modules/finance/payment_export.go#L85) · [Teste de lotes](../../internal/modules/finance/payment_export_integration_test.go#L719)

**NEEDS EVIDENCE · Líder Amparius.** Após a correção, validar falha durante transferência atravessando o Caddy, logs publicados sem PII e exportação grande sob o `WriteTimeout` de 15 s da API. A sonda HTTP foi local e o teste de 205 linhas mede o processamento por lotes no repositório. A consistência sob alterações concorrentes também permanece sem prova. Os lotes usam transações distintas. [Timeout da API](../../cmd/api/main.go#L86)

## Comandos e saídas literais

PostgreSQL 16.16 descartável em loopback, sem dados reais. Na primeira tentativa o Goose parou na 0006 com `role "amparius_app" does not exist (SQLSTATE 42704)`. Criei o papel local e retomei as migrações com `goose -dir migrations postgres <DSN administradora descartável> up`. A primeira linha de diagnóstico do papel mostra usuário, superusuário, bypass de RLS e login. A segunda mostra usuário e RLS ativa em pagamento e título.

```text
CREATE ROLE
2026/12/15 00:49:31 OK   0077_finance_payment_reversal.sql (79.56ms)
2026/12/15 00:49:31 goose: successfully migrated database to version: 77
amparius_app|f|f|t
amparius_app|t|t
```

`go test -count=1 -p 1 -v ./internal/modules/finance -run 'TestFinancePayment.*Export'` (trechos).

```text
--- PASS: TestFinancePaymentExportHTTP (0.09s)
--- PASS: TestFinancePaymentsExportCSVPostgres (0.82s)
--- PASS: TestFinancePaymentsExportCSVStreamingPostgres (0.30s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	1.341s
targeted exit=0
```

`go test -count=1 -v ./internal/modules/finance -run '^TestCSV270ReviewProbe$'` (sonda temporária removida). O teste registra o comportamento observado. O `PASS` indica que a sonda executou.

```text
=== RUN   TestCSV270ReviewProbe/first_query_failure
    zz_csv270_review_probe_test.go:55: status=200 type="text/csv; charset=utf-8" client_read_err=<nil> body_prefix="\ufeffid;installment_id;title_i"
=== RUN   TestCSV270ReviewProbe/late_service_failure
    zz_csv270_review_probe_test.go:55: status=200 type="text/csv; charset=utf-8" client_read_err=<nil> body_prefix="\ufeffid;amount_cents\r\n1;100\r\n"
=== RUN   TestCSV270ReviewProbe/empty_limit
    zz_csv270_review_probe_test.go:55: status=200 type="text/csv; charset=utf-8" client_read_err=<nil> body_prefix="\ufeffid;amount_cents\r\n1;100\r\n"
=== RUN   TestCSV270ReviewProbe/whitespace_limit
    zz_csv270_review_probe_test.go:55: status=200 type="text/csv; charset=utf-8" client_read_err=<nil> body_prefix="\ufeffid;amount_cents\r\n1;100\r\n"
=== NAME  TestCSV270ReviewProbe
    zz_csv270_review_probe_test.go:66: reference_input="ref\rparte"/"ref\r\nparte" CSV="\"refparte\";\"ref\r\nparte\"\r\n"
--- PASS: TestCSV270ReviewProbe (0.03s)
```

`go test -count=1 -p 1 ./internal/modules/finance/... ./internal/modules/identity ./cmd/api`. Foram configuradas as DSNs da célula descartável. Cenários opcionais dependentes do Control Plane ou de navegador estão fora desta evidência.

```text
ok  	github.com/alltomatos/amparius/internal/modules/finance	43.878s
ok  	github.com/alltomatos/amparius/internal/modules/identity	45.156s
ok  	github.com/alltomatos/amparius/cmd/api	3.501s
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
# duration_ms 290.2485
allowlist exit=0
HELP_OK: 37 páginas, índice 4792 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff exit=0
```
