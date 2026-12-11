# #261-A2 — Parecer do `4dbfccc`

**Merge liberado. Publicação em hml bloqueada.** Os dois P2 do [parecer do `88af8d8`](issue261-a2-caixa-88af8d8-parecer.md) foram corrigidos. O reteste cobriu os dois achados e executou as suítes de regressão locais.

## Aceite dos dois P2

- **Contagem histórica do lote.** Sob o mesmo escopo restrito, o lote com histórico cruzado retorna `1` na listagem HTTP, no detalhe e na conciliação da sessão. A fixture sem histórico retorna `0` nos três pontos. A listagem publica a contagem numérica e preserva a ausência de identificadores de pagamento, título, parcela e conta. `ListCashBatches` agrega os itens ativos dos lotes já filtrados e paginados em uma única consulta adicional, com joins limitados ao tenant.
- **Pedido de aprovação de pagamento.** A rota de produção `POST /v1/finance/approvals` foi montada localmente com autenticação e resolvedor simulados e repositório PostgreSQL real. Parcela invisível e parcela ausente retornaram `404 FINANCE_REFERENCE_NOT_FOUND` com o mesmo corpo e os mesmos cabeçalhos. A parcela visível com empresa solicitada divergente retornou `403 FINANCE_SCOPE_DENIED`. A ordem de validação separa visibilidade e coerência antes do replay e do INSERT. As negativas preservaram os registros de aprovação, decisão, parcela, título, auditoria e outbox na comparação independente do estado persistido.

## Mutações independentes

| Caso | Resultado |
| --- | --- |
| M6, produzir zero na contagem da lista | Falha por asserção no caso com histórico, lista `0`, detalhe `1`. |
| Controle adicional de listagem, somar um à contagem | Falha por asserção no caso sem histórico, lista `1`, detalhe `0`. |
| Controle equivalente à M2 na resposta de teste, substituir o status do alvo invisível por 403 | A asserção HTTP detectou a diferença entre 404 e 403. A variante da guarda de produção ficou sem reexecução independente. |
| Controle adicional de aprovação, diferenciar um cabeçalho da resposta de teste | A asserção HTTP detectou a diferença entre as duas respostas 404. |

As alterações foram temporárias no checkout descartável. Os testes focados passaram novamente após a restauração.

## Saídas locais

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
Goose up-to 74: exit 0
go build ./...: exit 0
go vet ./...: exit 0
goose -dir migrations validate: exit 0
git diff --check 88af8d8 4dbfccc: exit 0
node scripts/help/build.mjs --check: HELP_OK (32 páginas, 4052 bytes gzip)

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 24.289s | identity 48.386s | auth 2.004s | http 2.220s | cmd/api 4.246s

Sondagens HTTP independentes:
PASS TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.85s): lista=detalhe=conciliação=1
PASS TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres (0.82s): lista=detalhe=conciliação=0
PASS TestPaymentApprovalRequestScopeHTTPPostgres (0.70s): 404 equivalentes, 403 de coerência, seis tabelas idênticas
```

As cinco suítes passaram. O reteste dos dois P2 e as suítes não registraram regressão nas aprovações já validadas.

## Gate de publicação

Continuam pendentes o inventário real de hml em modo somente leitura, o ensaio de implantação e rollback da 0074 sem tráfego na combinação de API anterior com schema novo, e o smoke pela borda e no navegador com login real. O smoke deve incluir o mesmo lote na lista e no detalhe e o pedido de aprovação com escopo restrito. Homologação não foi acessada nesta rodada.

Sem commit, push, merge ou deploy.
