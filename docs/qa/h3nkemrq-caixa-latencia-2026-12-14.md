# Caixa: latência e intermitência dos endpoints em hml — investigação de backend

- **Cartão:** H3NKEMrq (alto)
- **Data:** 2026-12-14
- **Base:** `main` = `origin` = `fa7694b`
- **Branch:** `feat/...` local (sem push), commit indicado no relatório da fatia
- **Origem da evidência:** `docs/qa/hml-s3hqih2c-6DLAOP4R-2026-12-13.md`, item 3 (detalhe do caixa 15,78 s e 10,88 s em 13/12 ~14:30; lista em estado de erro no mesmo intervalo). A API de hml não tem trace nem endpoint público de métricas, então não há traceId daquele minuto.

## Veredito

A causa é de **backend e foi medida**: os endpoints de caixa resolviam o nome do operador **dentro** da transação do Financeiro, e o serviço do Identity abre a própria transação. Cada requisição prendia uma conexão do pool e pedia uma segunda; a listagem fazia isso **uma vez por linha** (N+1). Com concorrência igual ao tamanho do pool, todas as requisições esperavam para sempre até o cliente desistir — que é exatamente o formato "11–16 s e depois volta ao normal". Corrigido sem migração.

## Volume medido (Postgres 16 descartável, `amparius_app` NOSUPERUSER/NOBYPASSRLS)

- 3.000 movimentos de caixa, 3.000 pagamentos (1.500 vinculados a título de **outra empresa** do mesmo tenant), 227 sessões, 20 usuários.
- Pool medido: `max_conns` 4 (formato de host único, como hml) e 16 (controle).
- Página da lista: 100 itens (limite padrão cheio).

## Antes × depois

| Cenário | Antes | Depois |
|---|---|---|
| Consultas por listagem | **510** (101 em `identity.app_user`) | **10** (1 em `identity.app_user`) |
| Lista, pool 4 | p50 321 ms · p95 340 ms | p50 7,1 ms · p95 9,7 ms |
| Lista, pool 16 | p50 321 ms · p95 357 ms | p50 7,0 ms · p95 7,9 ms |
| Detalhe, pool 16 | p50 14,8 ms · p95 17,4 ms | p50 14,3 ms · p95 16,3 ms |
| Concorrência = pool 4 | **100% falha** em 12 s (`context deadline exceeded`) | p50 17 ms · p95 54 ms · 0 erros |
| Concorrência = pool 16 | **100% falha** em 12 s | p50 38 ms · p95 150 ms · 0 erros |

- Com pool de **uma** conexão, lista, detalhe e busca por id respondem em ~40 ms. Antes, a lista travava e estourava o prazo.
- O detalhe tem um tail de ~5 s nas primeiras requisições **após carga em massa**, que **não** é do código: some com `ANALYZE` (estatística fresca muda o plano). Registrado como observação, não como correção.

## Planos e índices

`EXPLAIN (ANALYZE, BUFFERS)` sobre o SQL realmente executado (capturado pelo tracer do pgx, não copiado):

| Consulta | Execução | Caminho |
|---|---|---|
| Detalhe (totais de movimento + pagamento por forma) | 3,2 ms | CTE com `Seq Scan` em `cash_movement` (3.000) e `payment` (3.001); o filtro `tenant_id/session_id` está na CTE |
| Contagem cross-company (`payment → installment → title`) | 4,4 ms | `Hash Join` com `Seq Scan` nas três tabelas |
| Lista de sessões | 0,55 ms | `Seq Scan` em `cash_session` (227) por causa do volume |

- Os índices existem e são os certos: `payment_tenant_session_paid_idx (tenant_id, session_id, paid_at) WHERE session_id IS NOT NULL`, `cash_movement_tenant_session_idx (tenant_id, session_id, occurred_at)`, `cash_session_tenant_opened_idx (tenant_id, opened_at, id)`. `installment` e `title` são acessados por PK.
- Nesse volume o planejador **prefere** varredura sequencial (tabelas de ~8 páginas). Não há índice faltando e **não há migração** nesta fatia.
- RLS custa o predicado de `tenant_id` dentro do plano; não apareceu como gargalo.

## Correção aplicada

1. `ListCashSessionPage`: nomes resolvidos em **uma** chamada ao Identity, **depois** do commit (era uma transação por linha, dentro da transação da lista).
2. `GetCashReconciliation`, `GetCashSessionByID`, `OpenCashSession` e `CloseCashSession`: nome resolvido após a transação, nunca dentro dela.
3. Nada de contrato mudou; payload, decisão e 409 continuam iguais.

## Instrumentação (sem mudar contrato)

- Log por requisição (`http_request`) ganhou **rota em template** (`Request.Pattern`, nunca a URL crua nem a query) e **`tenant_id`** opaco, além de status e `duration_ms` que já existiam.
- Histograma `amparius_http_request_duration_seconds` com labels `route`, `method`, `status`, exposto no `/metrics` da porta interna.
- Sem tenant em label de métrica (cardinalidade); o tenant fica no log.

## Arquivos

```
cmd/api/main.go
internal/modules/finance/cash_session.go
internal/modules/finance/repository.go
internal/platform/http/middleware.go
internal/platform/http/server.go
internal/platform/http/server_test.go
internal/platform/http/access_log_test.go                     (novo)
internal/modules/finance/cash_session_pool_integration_test.go (novo)
internal/modules/finance/cash_session_latency_measure_test.go  (novo, medidor com AMPA_MEASURE_CASH)
docs/qa/h3nkemrq-caixa-latencia-2026-12-14.md                  (este documento)
```

## Testes novos

- `TestCashSessionNaoPrendeSegundaConexaoPostgres`: lista, detalhe, busca por id com **pool de 1 conexão** e concorrência 4× com pool 2 — todos respondem.
- `TestCashSessionNomeEmLotePostgres`: listagem com **1** consulta a `identity.app_user` (não 36) e nomes certos por linha.
- `TestAccessLogRotaTenantEDuracao` / `TestAccessLogSemTenantEmRotaPublica`: rota template + tenant no log, sem URL/query no log, histograma no registry.
- `TestCashSessionLatencyMeasure` (manual): semeia o volume e imprime p50/p95/consultas; `AMPA_ANALYZE=1` e `AMPA_EXPLAIN=1` ligam o ANALYZE e o EXPLAIN do SQL executado.

## Mutações (com FAIL colado no relatório da fatia)

| Mutação | Teste que morre |
|---|---|
| Nome por linha em vez de lote | `listagem consultou identity.app_user 36 vezes, quer 1` |
| Resolver o nome dentro da transação da lista | `lista bloqueou ... context deadline exceeded` + concorrência |
| Resolver o nome dentro da transação do detalhe | `detalhe bloqueou ... context deadline exceeded` |
| Log sem `tenant_id` | `log sem "tenant_id":...` |
| Histograma com outro nome | `métrica ausente # TYPE amparius_http_request_duration_seconds` |

## hml

- **Medido no que é público** (2026-12-14 ~09:40): `GET /v1/finance/cash-sessions` sem token → 401 em **154 ms** (p50 de 5 chamadas; edge + autenticação, sem trabalho de banco). `GET /version` → 404 na borda, como documentado (uma amostra isolada de 1,7 s, não atribuível).
- **Não medido:** os endpoints autenticados de caixa. A tela de hml pede login e não há credencial/serviço de teste disponível nesta thread; sem token não há como exercitar o caminho de banco. A API de hml também não expõe `/metrics` publicamente.
- Depois de publicar, a evidência em hml passa a existir sozinha: cada requisição grava `route` + `duration_ms` + `tenant_id` no log da API, e o histograma por rota fica no `/metrics` interno.

## Fora do escopo / a decidir

- **Dimensionamento do pool em hml** (não é código): com a correção, cada requisição usa uma conexão por vez, mas `max_conns` continua valendo `max(4, vCPU)`. Se a VPS tiver 2 vCPUs, 4 conexões para API + worker é apertado; sugiro avaliar `max_conns` explícito no DSN — decisão de deploy/CI.
- **Timeout do cliente web** na lista: a tela entrou em erro sem mensagem técnica; se o fetch tem timeout curto, vale um cartão para o frontend (não alterei).
- **Estatística após carga em massa**: se houver importação grande em produção, `ANALYZE` nas tabelas de caixa evita o plano ruim medido aqui (5 s). Não virou código.
- O cartão registra "lista 21–54 s": não reproduzi esse número (o medidor local não tem a latência de rede da VPS); reproduzi o mecanismo — 100% de falha por contenção e 510 consultas por página.
