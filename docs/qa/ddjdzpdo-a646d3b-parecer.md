# DDJDZPdO — parecer de revisão do backend

**Merge bloqueado para `a646d3b` (pai `c03aea3`). Publicação em hml pendente da correção e da tela que consome o contrato.** Revisão local em 12/12/2026, com PostgreSQL 16.16 descartável, schema 75 e conexões do repositório como `amparius_app` com `rolsuper=f` e `rolbypassrls=f`. Os dados eram sintéticos. O diff contém seis arquivos e nenhuma migração.

## P2 — o replay emite estado de aplicabilidade para pedido decidido

1. Criar um pedido offline de sessão fechada com `POST /v1/finance/approvals`, usando uma chave de idempotência fixa. HTTP 201 e `actionable=true`.
2. Repetir a requisição antes da decisão. Mesmo ID e `actionable=true`.
3. Aprovar com outro usuário. A sonda persistiu a aprovação pelo repositório com PostgreSQL real.
4. Repetir o POST com a mesma chave e o mesmo corpo. HTTP 201 e mesmo ID, com `status="pending"`, `actionable=false` e `blocked_reason="cash_session_already_linked"`. As duas chaves deveriam estar ausentes segundo o contrato.

O replay em [approval_repository.go](../../internal/modules/finance/approval_repository.go#L369) consulta somente o estado do caixa. O POST passa a aprovação sem decisão para [approvalResponse](../../internal/modules/finance/approval_http.go#L145). Um consumidor que confia nos campos pode exibir o pedido decidido como bloqueado e pendente.

**Aceite do reteste** — com a mesma chave e ID original, o POST omite as duas chaves após aprovar ou rejeitar. Antes da decisão, criação e replay continuam informando a aplicabilidade. Conferir ausência por presença de chave no JSON, inclusive para `payment_release`. Manter a semântica idempotente existente e alinhar no contrato o status devolvido pelo replay.

## Paridade da listagem com a decisão

| Caso sintético | Listagem | Decisão observada |
| --- | --- | --- |
| Sessão fechada, requer aprovação, livre e valores iguais | `true` | Aprovar 200 |
| Sessão fechada com vínculo | `false / cash_session_already_linked` | Aprovar 409 `APPROVAL_NOT_GRANTED` |
| Sessão fechada com valores divergentes | `false / amount_snapshot_changed` | Aprovar 409 `APPROVAL_NOT_GRANTED`, rejeitar 200 |
| Sessão aberta sem vínculo | `false / cash_session_not_pending` | Aprovar 409 `APPROVAL_NOT_GRANTED` |
| Sessão aberta vinculada ao próprio pedido | `true` | Aprovar 200 |
| Sessão inexistente ou de outro tenant | `false / cash_session_missing` | Sessão inexistente retorna 404 `NOT_FOUND` |
| Lote pendente | `true` | Compatível com a condição de estado da decisão |
| Lote fechado | `false / cash_batch_not_pending` | Aprovar 409 `CASH_BATCH_INVALID_STATE` |
| Lote inexistente | `false / cash_batch_missing` | Aprovar 404 `NOT_FOUND` |

A lista e a resposta da decisão omitiram os campos para pedidos decididos. Para `payment_release`, a lista omitiu os campos e a sonda conferiu presença de chaves na criação e no replay. O SQL usa `tenant_id` nos dois joins, e a sonda comprovou que o papel da aplicação não lia a sessão estrangeira. O pedido sintético com referência a ela apareceu como `cash_session_missing`.

**Ressalva de semântica para fechar com o frontend** — a fila mostrou `true` para um pedido sintético cujo ponto pertence a outro CNPJ do mesmo tenant, embora a aprovação sob escopo global retorne `ErrApprovalNotGranted` pela divergência entre ponto e pedido. A presunção de que o estado do subject basta não vale para esse dado. No lote a decisão também checa os vínculos das sessões e do destino. O [contrato](../contracts/finance-approvals-v1.md#campos-de-estado-da-decisão-actionable-e-blocked_reason) precisa enunciar a diferença entre estado informado, pré-condições de autorização e resultados reais. Os motivos `*_missing` correspondem a 404 no caminho medido, e uma sessão obsoleta ainda pode ser rejeitada. Se a UI desabilitar ambas as ações, validar explicitamente a regra de produto para o descarte desses pedidos e a exibição de estado para referências entre CNPJs.

**Observação de implementação** — o fechamento do lote passou a consultar a aplicabilidade dentro da transação. O [HTTP](../../internal/modules/finance/cash_batch_http.go#L250) usa somente o ID da aprovação e os dados do lote, portanto essa consulta adicional não alimenta o JSON da rota.

## Consultas e plano

A listagem de 3.024 pedidos mistos (sessão, lote e pagamento) emitiu **um SELECT de dados**, com os dois `LEFT JOIN`, medido pelo tracer do pgx em repositório sem enriquecedor de nomes. A contagem exclui os comandos transacionais de contexto. A resolução de nomes, quando configurada, segue o caminho em lote existente.

`EXPLAIN (ANALYZE, BUFFERS)` sobre o SQL capturado, com cerca de mil sessões e mil lotes, usou `Hash Left Join` em ambos os casos e ordenação em memória de 805–806 kB. Execução de **12,813 ms** no escopo global e **19,369 ms** com filtro de CNPJ, 160 buffers compartilhados em cache para cada execução e sem spill. As tabelas de caixa já têm chave primária por ID e unicidade em `(tenant_id, id)`. O ensaio não indica índice novo para este volume. O plano e o tempo dependem da seletividade e do volume por tenant.

## Evidência reproduzida

A sonda independente rodou por `go test -overlay <probe.json> ./internal/modules/finance -count=1 -v -run '^TestApprovalCashActionabilityPostgres$'`. Ela estendeu a fixture da fatia em arquivo temporário, preservando o checkout. O teste do plano passou e a sonda funcional falhou no replay decidido. A mutação independente trocou `cs.approval_id = a.id` por `<>` no ramo online. Com o restante igual, o teste focado falhou na asserção de que uma sessão aberta vinculada é aplicável, antes de chegar ao replay.

### Gate local no checkout intacto

```text
goose -dir migrations validate                                      exit 0
goose -dir migrations postgres <DSN admin local> up                 goose: successfully migrated database to version: 75
goose -dir migrations postgres <DSN admin local> version            goose: version 75

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./cmd/api ./internal/platform/auth ./internal/platform/http
ok  github.com/alltomatos/amparius/internal/modules/finance     24.572s
ok  github.com/alltomatos/amparius/internal/modules/identity    41.662s
ok  github.com/alltomatos/amparius/cmd/api                        3.507s
ok  github.com/alltomatos/amparius/internal/platform/auth        2.040s
ok  github.com/alltomatos/amparius/internal/platform/http        2.107s

go build ./...                                                      exit 0
go vet ./...                                                        exit 0
node scripts/help/build.mjs --check                                  HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.
git diff --check c03aea3 a646d3b                                     exit 0
```

## Publicação e homologação

Publicar API e web do mesmo corte após revalidar o replay e revisar a tela com os seis motivos, ausência dos campos e estados decidido e não-caixa. A decisão precisa continuar tratando respostas do servidor se o estado mudar entre a listagem e o clique. Em hml, confirmar o JSON e a tela com usuários de perfis e CNPJs diferentes, sessão online e offline, lote obsoleto, atualização por outro usuário, foco, teclado e mensagens de erro. A matriz local não comprova o comportamento do deploy nem a latência observada no navegador.
