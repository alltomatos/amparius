# Parecer de backend da #284 — estorno auditado de baixa

**Reprovado para integração e publicação.** Em 14/12/2026, revisei a árvore de trabalho sobre `81a76f7` com o ADR 0066, o mapa F2 e o contrato HTTP. A suíte local passou, mas as sondas em PostgreSQL provaram que a baixa seguinte pode perder encargos, o LIFO ignora pagamentos legados e o banco aceita uma compensação acima do valor original. [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md) · [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md) · [Contrato HTTP](../contracts/finance-titles-payments-v1.md)

## Lacunas e critérios de aceite

| Prioridade sugerida | Evidência e impacto | Critério de aceite |
| --- | --- | --- |
| **P1 — Encargos após estorno** | Prévia e baixa continuam usando o último settlement mesmo após seu estorno. Em AR, baixei R$ 1.030,00 sobre R$ 1.000,00 de principal, estornei integralmente e simulei nova tentativa na mesma data. A prévia apresentou R$ 1.000,00 e o servidor rejeitou os R$ 1.030,00 devidos. Isso permite liquidar com encargos a menor. [Prévia](../../internal/modules/finance/settlement_repository.go#L298) · [Baixa](../../internal/modules/finance/settlement_repository.go#L560) | Excluir settlements estornados da cadeia de multa e juros na prévia e na baixa. Repetir a sonda e provar que ambas voltam a apurar R$ 1.030,00. Cobrir também retorno ao settlement efetivo anterior. |
| **P1 — Integralidade e autoria no banco** | A migration cria apenas o gatilho de domínio. As FKs validam o tenant de cada referência, mas permitem vincular parcela ou empresa divergentes dentro do mesmo tenant. Com o papel da aplicação e RLS ativa, um INSERT de sonda aceitou R$ 9.999,00 de estorno sobre baixa de R$ 100,00 e autor nulo. A transação da sonda foi revertida. A tabela também carece de vínculo com settlement e de `created_at`. [Migration](../../migrations/0077_finance_payment_reversal.sql#L23) | Garantir no banco, sob lock da parcela, coerência entre pagamento, parcela, empresa e settlement, composição integral e saldos antes/depois. Exigir autoria e alinhar as colunas ao ADR. Provar rejeição de valores excedentes, parciais, referências incompatíveis e autor ausente. |
| **P2 — Pagamento legado e LIFO** | O LIFO lê apenas `finance.settlement`. Na sonda, uma baixa legada mais recente recebeu o erro que mapeia para `409 REVERSAL_NOT_LATEST`, enquanto o settlement anterior pôde ser estornado. A checagem LIFO também ocorre antes do lock da parcela, abrindo janela para uma nova baixa entre checagem e gravação. [Repositório](../../internal/modules/finance/reversal.go#L170) | Ordenar todos os pagamentos efetivos por `paid_at DESC, id DESC` sob o lock compartilhado com a baixa. Aceitar o legado mais recente com composição legada, rejeitar a baixa anterior e sincronizar uma disputa entre baixa e estorno para provar o LIFO. Manter a baixa original e a aprovação consumida. |
| **P2 — Idempotência e limite da nota** | Mesma chave, pagamento e motivo com nota alterada devolveu o mesmo ID sem erro, embora o contrato exija conflito para corpo diferente. A validação por bytes também recusou 500 caracteres acentuados. [Repositório](../../internal/modules/finance/reversal.go#L116) · [Replay](../../internal/modules/finance/reversal.go#L142) | Comparar a nota normalizada no replay e devolver `409 IDEMPOTENCY_CONFLICT` para alteração. Testar replay concorrente idêntico e divergente, nota com 500 e 501 caracteres multibyte e um único evento/audit para a chave idêntica. |
| **P2 — Caixa e lote** | O teste sequencial provou caixa aberto líquido, snapshot fechado preservado e bloqueio com lote já ativo. A apuração de métodos eletrônicos do lote ainda soma o bruto em `cash_batch.go`. Além disso, a checagem de lote no estorno e a inclusão da sessão no lote não compartilham lock visível. Risco concorrente identificado por inspeção. [Caixa](../../internal/modules/finance/cash_session.go#L850) · [Lote](../../internal/modules/finance/cash_batch.go#L123) · [Checagem no estorno](../../internal/modules/finance/reversal.go#L200) | Apurar métodos eletrônicos líquidos no novo lote, preservar snapshots existentes e serializar inclusão/estorno da mesma sessão. Retestar com Pix estornado antes de criar lote e com corrida sincronizada entre inclusão e estorno. |
| **P2 — Gatilho da nova baixa** | A 0077 subtrai `principal_restored` de uma soma bruta que ignora `principal_written_off`. Em quitação com desconto seguida de estorno, o desconto entra apenas no lado subtraído e aumenta indevidamente o teto do gatilho. A leitura da aplicação usa a fórmula líquida completa. [Migration](../../migrations/0077_finance_payment_reversal.sql#L81) · [Saldo na aplicação](../../internal/modules/finance/repository.go#L923) | Usar a mesma composição bruta e líquida no gatilho, no saldo e na prévia. Provar que nova baixa após estorno de quitação com desconto recupera exatamente o principal e que INSERT acima desse valor falha. |
| **P2 — Rota na borda e evento incompleto** | A API monta o POST, mas o Caddy de hml carece do par método/caminho, previsto no mapa. Auditoria e evento v1 são atômicos e omitiram a nota nas sondas entregues, mas faltam campos mínimos do ADR, incluindo empresa, título, data e componentes. [API](../../cmd/api/main.go#L611) · [Caddy](../../deploy/staging/Caddyfile#L192) · [Auditoria e evento](../../internal/modules/finance/reversal.go#L301) | Incluir a rota autenticada no Caddy com os limites aplicáveis e validar a montagem antes de hml. Alinhar payloads de audit/outbox ao ADR ou registrar decisão de contrato. Confirmar ausência da nota na resposta, trilha e logs de sucesso e falha. |
| **P3 — Backfill de permissão duplicada** | Em banco descartável com uma concessão global preexistente, a subida da 0077 deixou duas linhas `finance:reverse_payment` para o mesmo owner. A unicidade atual trata `company_id NULL` como distinto. [Backfill](../../migrations/0077_finance_payment_reversal.sql#L110) · [Unicidade](../../migrations/0049_identity_rbac_groups.sql#L44) | Aplicar o padrão de existência explícita para o escopo global. Testar tenant existente com e sem concessão, tenant novo, reaplicação e preservação da concessão original na reversão estrutural. |

## Evidência favorável e escopo

- A rota usa `finance:reverse_payment`, obtém autoria do principal autenticado e usa relógio do banco para `reversed_at`. O teste HTTP com serviço simulado passou para 403, 404 e 503. O repositório com PostgreSQL confirmou a mesma invisibilidade por tenant e por CNPJ, inclusive no replay, e a leitura SQL pela role da aplicação retornou zero estornos de outro tenant.
- A baixa original ficou visível em detalhe (#269) e no histórico com resumo do estorno. Título e parcela refletiram R$ 500,00 pagos e R$ 500,00 de saldo após estorno de uma das duas baixas com settlement. Passaram a retomada da #265, leitura da #269, Caixa e lote nos cenários existentes, replay com motivo alterado e verificação de nota ausente em audit/outbox. O contrato HTTP lista recibo com componentes, autoria e instante do servidor.
- O ciclo de migration foi executado apenas no PostgreSQL descartável. O `down` removeu a tabela e restaurou o corpo anterior do gatilho quanto à dependência de estorno. A operação elimina a trilha gravada e o projeto exige correção forward-only após aplicação. Desenhar proteção operativa e ensaiar rollback de aplicação com dados antes de publicação. O ADR ainda aparece como proposto e o mapa registra P1–P6 como pendentes. Atualizar ambos com as decisões já comunicadas e o número 0077.
- `git status` e `git diff` confirmaram os arquivos descritos no despacho e quatro alterações adicionais de leitura/serialização em `payment_http.go`, `payment_read.go`, `settlement_http.go` e `settlement_repository.go`. Hml, frontend, captura de logs de ponta a ponta e corridas de LIFO/lote seguem sem prova nesta revisão.

## Saídas dos gates e das sondas

PostgreSQL 16.16 descartável. O primeiro `up` parou na 0006 por falta da role esperada pela migração. Criei a role restrita e prossegui na mesma base descartável. A primeira compilação da sonda de encargos usou o nome errado do campo `TotalDue`. O trecho abaixo registra a execução corrigida. O PASS das sondas significa que coletaram a evidência, inclusive nos cenários que reproduziram falhas funcionais.

```text
2026/12/14 20:43:50 OK   0077_finance_payment_reversal.sql (71.42ms)
2026/12/14 20:43:50 goose: successfully migrated database to version: 77
up exit=0
amparius_app|f|f|t
SET
amparius_app|t|t|t
go build ./... exit=0
go vet ./... exit=0
finance test exit=0
--- PASS: TestCashBatch_CAIXA02 (2.18s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.01s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestFinancePaymentReadPostgres (1.25s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.30s)
--- PASS: TestSettleInstallment_FIN03B (0.65s)
--- PASS: TestReversePayment_CashSession_ADR0066 (0.67s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_aberta_ajusta_total_liquido (0.18s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_fechada_fora_de_lote_preserva_snapshot (0.13s)
    --- PASS: TestReversePayment_CashSession_ADR0066/sessao_em_lote_ativo_bloqueia_estorno (0.15s)
--- PASS: TestFinanceReversalHTTP (0.00s)
--- PASS: TestReversePayment_ADR0066 (0.36s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	38.002s
HELP_OK: 36 páginas, índice 4640 bytes gzip, desktop validado pelo manifesto.
```

Comandos `go build ./...`, `go vet ./...`, `go test -count=1 -p 1 -v ./internal/modules/finance/...` e `node scripts/help/build.mjs --check`. A primeira linha com `amparius_app` mostra superusuário, bypass de RLS e login. A segunda mostra RLS ativa em payment_reversal, payment e settlement, respectivamente, sob a role da aplicação.

```text
=== RUN   TestReversePayment_QA284
=== RUN   TestReversePayment_QA284/sondas_independentes
    reversal_integration_test.go:285: escopo CNPJ sobre replay: ErrNotFound=true
    reversal_integration_test.go:287: mesma chave com nota alterada: mesmo_id=true erro=<nil>
    reversal_integration_test.go:289: nota com 500 caracteres multibyte: erro=motivo de reclassificacao invalido
    reversal_integration_test.go:296: pagamento legado mais recente: erro=somente a última baixa não estornada da parcela pode ser estornada
    reversal_integration_test.go:298: settlement anterior ao legado efetivo: erro=<nil>
    reversal_integration_test.go:302: RLS SELECT reversao de outro tenant: linhas=0
    reversal_integration_test.go:307: gravacao de estorno acima do original sem autor: erro=<nil>
=== RUN   TestReversePayment_QA284/encargos_apos_estorno
    reversal_integration_test.go:326: encargos apos estorno integral na mesma data: esperado_total=103000 previa_total=100000; sonda controle existente=93240
    reversal_integration_test.go:328: nova baixa pelo total correto: erro=valor pago excede o total devido na baixa
--- PASS: TestReversePayment_QA284 (0.60s)
    --- PASS: TestReversePayment_QA284/sondas_independentes (0.09s)
    --- PASS: TestReversePayment_QA284/encargos_apos_estorno (0.12s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	0.803s
sondas exit=0
```

Sondas em overlay temporário via `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance -run '^TestReversePayment_QA284$'`. A sonda controle existente tinha outro histórico de baixas e seu total não é usado no veredito.

```text
2026/12/14 20:45:51 OK   0077_finance_payment_reversal.sql (31.3ms)
down exit=0
t
t
INSERT 0 1
INSERT 0 1
INSERT 0 1
2026/12/14 20:45:52 OK   0077_finance_payment_reversal.sql (85.89ms)
2026/12/14 20:45:52 goose: successfully migrated database to version: 77
up exit=0
2
1
```

No ciclo `goose -dir migrations down` / `up`, os dois `t` indicam ausência da tabela nova e ausência da referência a estornos no gatilho anterior. Os números finais são as concessões globais do owner sintético e as inserções do backfill registradas pela migration.
