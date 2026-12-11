# #261-A2 — Parecer do `88af8d8`

**Merge e publicação em hml bloqueados.** O mesmo lote retorna contagem histórica `1` no detalhe e `0` na listagem. O pedido explícito de aprovação de pagamento ainda tem um caminho que distingue parcela invisível de ausente. Revisei `88af8d8` sobre `8a570be` e mantive o parecer anterior como registro da rodada anterior.

## Gate de merge

| Prioridade | Evidência | Critério de aceite |
| --- | --- | --- |
| **P2 — contagem falsa na lista de lotes** | Confirmei via HTTP, sob o mesmo escopo restrito, `cross_company_historical_count=1` na conciliação e no detalhe e `0` na lista para o mesmo lote sintético. `ListCashBatches` lê o cabeçalho sem calcular a contagem (`cash_batch.go:625`), mas a lista usa o serializador que sempre publica esse campo (`cash_batch_http.go:131,339`). O zero contradiz o detalhe e sinaliza ausência de histórico quando há um pagamento cruzado. | Listar a contagem correta ou documentar e omitir o campo na listagem. Cobrir lote com e sem histórico no detalhe e na listagem, preservando a contagem cega e a ausência de identificadores de pagamentos. |
| **P2 — parcela opaca no pedido de aprovação** | As guardas alteradas funcionam nas rotas retestadas. Por inspeção, `POST /approvals` para `payment_release` ainda chama `RequestPaymentApproval`, que resolve a parcela diretamente e compara a empresa antes da visibilidade. A parcela ausente produz `ErrNotFound`. A parcela existente de uma empresa invisível continua podendo produzir `ErrFinanceScopeDenied`, mapeado em 403 (`approval_repository.go:158–174`, `approval_http.go:160,248`). Esse caminho está fora da asserção nova de `GetInstallmentDirection`. | No pedido explícito de aprovação, autorizar primeiro a visibilidade da parcela e verificar depois a coerência da empresa solicitada. Cobrir 404 equivalente para parcela invisível/ausente e preservar a rejeição de coerência para a referência visível, sem criar aprovação ou efeitos nas negativas. |

## Correções verificadas

- A conciliação e os fluxos de criação/detalhe de lote retornam contagem 1 no histórico sintético cruzado e 0 no controle sem cruzamento. Os totais em centavos permanecem os esperados. O SQL da sinalização retorna quantidade, e os serializadores acrescentam somente o campo numérico ao resultado.
- A sondagem independente confirmou mesmo status 404, corpo e cabeçalhos para alvos opacos e ausentes em cinco rotas montadas com repositório real: detalhe de título, parcelas, baixas do título, `POST /payments` e fechamento referenciando aprovação. Os testes de escopo preservam 403 para a empresa ativa fora do alcance. O contrato também distingue as rejeições de coerência entre referências visíveis, incluindo `409 CASH_BATCH_SESSION_INELIGIBLE` no reexame do destino. A documentação deixou de prometer equivalência temporal.
- `TestCashBatchDecisionRBACPostgres` usa concessões persistidas com autenticação simulada. O caso de destino divergente verificou 409, código e mensagem exatos, `details` vazio e `traceId` presente, além da ausência de versão, decisão, auditoria de sucesso e outbox novos.

## Mutações e saídas locais

Conferi os alvos de M1–M3 citados no commit. Seus testes passaram na revisão limpa. As falhas ao alterar aquelas guardas são evidência do autor. Reexecutei de forma independente M4 e M5 no checkout descartável. Ambas falharam por asserção, com saída 1. Restaurei os arquivos e repeti os testes focados com sucesso.

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
Goose up-to 74: exit 0
go build ./...: exit 0
go vet ./...: exit 0
goose -dir migrations validate: exit 0
git diff --check 8a570be 88af8d8: exit 0
node scripts/help/build.mjs --check: HELP_OK (32 páginas, 4052 bytes gzip)

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 23.208s | identity 44.970s | auth 1.748s | http 1.982s | cmd/api 3.921s

PASS TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.72s)
PASS TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres (0.85s)
PASS TestFinanceScopeTitleInstallmentNotFoundEquivalencePostgres (0.65s)
PASS TestCashBatchDecisionRBACPostgres (0.57s)
PASS TestFinanceScopeWiringBothHandlerMounts (1.13s)
M4 FAIL: CrossCompanyHistoricalCount = 0, esperado 1
M5 FAIL: message="sessao inelegivel para o lote de caixa", esperado="sessão inelegível para o lote de caixa"
Sondagem 404 HTTP: PASS em cinco rotas
Sondagem de listagem: FAIL, mesmo lote e mesmo escopo, detalhe=1 lista=0
```

## Gate de publicação

Depois de corrigir os P2, faltam o inventário real de hml em modo somente leitura, o ensaio de implantação e rollback da 0074 e o smoke pela borda e navegador. O ensaio deve provar que nenhuma API anterior atende tráfego com o schema na 0074. O smoke deve incluir a lista e o detalhe do mesmo lote, sessão real com escopos A/B, pedido de aprovação, decisão, importação e replays. A 0074 permanece sem alteração nesta rodada. Hml e a orquestração da troca seguem sem evidência independente.

Parecer local. Sem commit, push, merge ou deploy.
