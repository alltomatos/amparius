# Parecer da #335 — prazo de escrita da exportação CSV

**Reprovado para integração.** Exportações progressivas acima dos 15 s globais concluíram pela API e pelo Caddy local. Em uma escrita bloqueada, o prazo total do contexto não foi aplicado ao socket e a inatividade foi registrada como falha de auditoria. Revisão local de 15/12/2026 sobre `a6114e1`. [Contrato da fatia](../contracts/finance-titles-payments-v1.md#prazo-de-escrita-e-teto-total-335-follow-up-da-270)

## Achados priorizados

1. **P2 · O teto total não limita uma escrita já bloqueada.** O contexto derivado tem prazo de cinco minutos e é cancelado ao sair do handler. Cada escrita, contudo, arma o socket para `agora + 15 s`, sem considerar o prazo do contexto. Em TCP real, ao reduzir o orçamento do contexto pai para 700 ms, a escrita parada só retornou após cerca de 15 s. O teste reproduz a interação entre o contexto e o socket sem aguardar cinco minutos. Uma escrita iniciada perto do vencimento do teto de produção pode, portanto, ultrapassá-lo. **Aceite:** limitar o prazo de cada escrita também pelo prazo total, verificar o contexto entre lotes e comprovar que a escrita bloqueada termina dentro do orçamento total com uma janela curta de teste. [Handler](../../internal/modules/finance/payment_export_http.go#L45)
2. **P2 · Falha de flush perde a classificação prevista no contrato.** Em TCP direto e via Caddy, o leitor parado foi interrompido após 15 s. O writer informou todos os bytes escritos sem devolver erro porque chama `http.Flusher.Flush()`, que não devolve falha. Na sonda, a operação seguinte, que simula a etapa de auditoria sensível ao contexto, observou o cancelamento. Cada cliente recebeu `unexpected EOF`. O log correlacionado e o contador registraram uma interrupção por tentativa com `stage="audit"`, em desacordo com o `stage=flush` previsto para inatividade. Os valores sintéticos e o erro bruto ficaram fora da telemetria inspecionada. **Aceite:** propagar a falha do flush no caminho real de escrita sob o recorder, para emitir uma única ocorrência correlacionada de `flush`, sem conteúdo ou auditoria de sucesso. Retestar a conexão direta e a transferência pelo Caddy. [Writer CSV](../../internal/modules/finance/payment_export_http.go#L68) · [Recorder](../../internal/platform/http/response.go#L55)
3. **P2 · O teste de renovação passou com a renovação desativada.** O teste entregue arma o servidor com 60 s e considera sucesso quando o serviço simulado termina. A execução levou cerca de 12 s, abaixo da janela de 15 s, e uma repetição registrou EOF na leitura 41 de 60 mesmo com teste verde. No controle por overlay, a renovação foi retirada e o teste também passou. O comentário cita 3 s, divergente do valor executado. **Aceite:** manter a duração do caso acima do prazo inicial real, comprovar o recebimento completo do CSV e exigir que o controle sem renovação falhe. [Teste entregue](../../internal/modules/finance/payment_export_write_deadline_test.go#L131)

## Evidências favoráveis e pendências

- Uma exportação de 33.300.017 bytes em quatro lotes concluiu com 200 e o total de bytes esperado. A API direta levou 18,381 s e o proxy Caddy local, 18,158 s. O tempo passou da janela global com o leitor progredindo.
- A alteração no recorder só acrescenta `Unwrap()`, que permite ao `ResponseController` encontrar a conexão. `WriteHeader`, `Write` e `Flush` conservam a lógica de status. O `WriteTimeout` de 15 s em `cmd/api` permanece intacto. Na sonda, uma rota ordinária que tentou continuar a escrever depois dos 15 s recebeu erro de leitura no cliente. [Recorder](../../internal/platform/http/response.go#L42) · [Servidor](../../cmd/api/main.go#L86)
- O cancelamento por `defer` libera o temporizador do contexto no término. A implementação da fatia não cria goroutine própria. A sonda verificou o estado cancelado após a conclusão e aguardou o retorno dos handlers. Não houve medição prolongada de goroutines em HML.
- Duas repetições dos novos testes passaram em 54,232 s, cerca de 27 s por rodada. O custo local é mensurável, mas a observação do leitor no teste progressivo não é uma asserção. Uma janela configurável só no teste permitiria reduzir duração ao corrigir o controle negativo.
- **NEEDS EVIDENCE · Líder Amparius.** Após os ajustes, retestar volume e inatividade no HML, com Caddy publicado e trilha de auditoria real. As sondas TCP usam o handler de produção e o middleware real com fonte de lotes sintética. O proxy Caddy local encaminha para essa API. Os testes de PostgreSQL exercitam o repositório real por outra via.

## Comandos e saídas literais

`go test -count=1 -v ./internal/modules/finance -run '^TestQA335TCPAndCaddy$' -timeout 3m`. Sonda temporária removida. O `PASS` confirma a reprodução, inclusive dos desvios.

```text
=== RUN   TestQA335TCPAndCaddy
    zz_335_review_probe_test.go:122: via=api slow_status=200 bytes=33300017 expected=33300017 elapsed=18.381s write_err=<nil> deadline_from_start=5m0s ctx_after_return=context canceled
    zz_335_review_probe_test.go:130: via=caddy slow_status=200 bytes=33300017 expected=33300017 elapsed=18.158s write_err=<nil> deadline_from_start=5m0s ctx_after_return=context canceled
    zz_335_review_probe_test.go:158: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 1
    zz_335_review_probe_test.go:158: via=api stopped_status=200 elapsed=15.015s ctx_err=context deadline exceeded context_budget=700ms stage="audit" read_err=unexpected EOF pii_leak=false writer=(bytes=56623104/56623104 err=<nil>)
    zz_335_review_probe_test.go:159: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 2
    zz_335_review_probe_test.go:159: via=caddy stopped_status=200 elapsed=15.019s ctx_err=context canceled context_budget=5m0s stage="audit" read_err=unexpected EOF pii_leak=false writer=(bytes=56623104/56623104 err=<nil>)
    zz_335_review_probe_test.go:165: ordinary_route_status=200 read_err=unexpected EOF elapsed=15.701s
--- PASS: TestQA335TCPAndCaddy (86.42s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	86.713s
```

`go test -count=1 -v ./internal/modules/finance -run '^TestQA335AbortLog$' -timeout 3m`. A segunda sonda leu o log estruturado e a série da métrica. Arquivo temporário removido.

```text
=== RUN   TestQA335AbortLog
    zz_335_review_probe_test.go:169: via=api http_export_aborted_events=1 correlated=true
    zz_335_review_probe_test.go:169: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 1
    zz_335_review_probe_test.go:169: via=api stopped_status=200 elapsed=15.018s ctx_err=context deadline exceeded context_budget=699ms stage="audit" read_err=unexpected EOF pii_leak=false writer=(bytes=56623104/56623104 err=<nil>)
    zz_335_review_probe_test.go:170: via=caddy http_export_aborted_events=1 correlated=true
    zz_335_review_probe_test.go:170: amparius_http_export_aborted_total{route="GET /v1/finance/payments/export.csv",stage="audit"} 2
    zz_335_review_probe_test.go:170: via=caddy stopped_status=200 elapsed=15.019s ctx_err=context canceled context_budget=5m0s stage="audit" read_err=unexpected EOF pii_leak=false writer=(bytes=56623104/56623104 err=<nil>)
--- PASS: TestQA335AbortLog (33.87s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	34.143s
```

`go test -count=2 -p 1 -v ./internal/modules/finance -run '^TestFinancePaymentExportWriteDeadline' -timeout 3m`. Controle negativo com `go test -overlay=<arquivo descartável> -count=1 -v ./internal/modules/finance -run '^TestFinancePaymentExportWriteDeadlineRenovaPorLote$' -timeout 1m`. O overlay substituiu apenas a chamada de renovação por um comentário, sem alterar o working tree.

```text
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
    payment_export_write_deadline_test.go:159: pacedReader: leitura 41/60 encerrada: unexpected EOF
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (12.02s)
=== RUN   TestFinancePaymentExportWriteDeadlineCortaLeitorParado
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (12.01s)
=== RUN   TestFinancePaymentExportWriteDeadlineCortaLeitorParado
--- PASS: TestFinancePaymentExportWriteDeadlineCortaLeitorParado (15.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	54.232s
repeat exit=0
=== RUN   TestFinancePaymentExportWriteDeadlineRenovaPorLote
--- PASS: TestFinancePaymentExportWriteDeadlineRenovaPorLote (12.02s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	12.261s
renewal_disabled_control exit=0
```

PostgreSQL 16.16 descartável. `goose -dir migrations postgres <DSN administrativa descartável> up`, seguido de `go test -count=1 -p 1 ./internal/modules/finance/... ./internal/platform/http/... -timeout 4m`. As linhas do papel mostram que a aplicação usa login próprio, sem superusuário nem bypass, com RLS ativa em pagamento e título.

```text
/var/run/postgresql:5432 - accepting connections
CREATE ROLE
2026/12/15 06:59:32 OK   0077_finance_payment_reversal.sql (73.25ms)
2026/12/15 06:59:32 goose: successfully migrated database to version: 77
amparius_app|f|f|t
amparius_app|t|t
ok  	github.com/alltomatos/amparius/internal/modules/finance	70.921s
ok  	github.com/alltomatos/amparius/internal/platform/http	1.622s
regression exit=0
```

`go test -count=1 -p 1 -v ./internal/platform/http -run 'TestRecoverer|TestAccessLog|TestStatusRecorderFlush'` (trechos).

```text
--- PASS: TestAccessLogRotaTenantEDuracao (0.07s)
--- PASS: TestAccessLogSemTenantEmRotaPublica (0.00s)
--- PASS: TestAccessLogRotaEmRecusasAntecipadas (0.00s)
--- PASS: TestRecovererDevolve500 (0.00s)
--- PASS: TestRecovererRegistraInterrupcaoDeExportComEtapa (0.00s)
--- PASS: TestAccessLogRegistraRequisicaoNormalSemAbort (0.00s)
--- PASS: TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/http	1.553s
http targeted exit=0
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
# duration_ms 267.9698
allowlist exit=0
HELP_OK: 37 páginas, índice 4794 bytes gzip, desktop validado pelo manifesto.
help exit=0
diff exit=0
```
