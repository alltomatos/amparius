# DDJDZPdO — reteste do replay de aprovação

**P2 fechado. Merge liberado para `a646d3b` + `d9425c0`. Publicação em hml aguarda o corte com a tela.** Reteste local em 12/12/2026 no topo `d9425c0`, com PostgreSQL 16.16 descartável e schema 75. A conexão da aplicação usou `amparius_app`, com `rolsuper=f` e `rolbypassrls=f`. As fixtures são sintéticas.

## Replay do POST de aprovações

Todas as repetições usaram a chave e o corpo originais. As sondas verificaram a presença das chaves no JSON e mantiveram o mesmo `approval_id` com HTTP 201.

| Pedido | Estado retornado | Campos observados |
| --- | --- | --- |
| Sessão de caixa pendente e aplicável | `pending` | `actionable=true`, motivo ausente |
| Sessão de caixa pendente com valores divergentes | `pending` | `actionable=false`, `blocked_reason=amount_snapshot_changed` |
| Sessão de caixa aprovada | `approved` | `decided_by` e `decided_at` corretos, ambos os campos de aplicabilidade ausentes |
| Sessão de caixa rejeitada | `rejected` | `decided_by` e `decided_at` corretos, ambos os campos de aplicabilidade ausentes |
| Liberação de pagamento pendente | `pending` | Ambos os campos de aplicabilidade ausentes, na criação e no replay |
| Liberação de pagamento aprovada | `approved` | `decided_by` e `decided_at` corretos, ambos os campos de aplicabilidade ausentes |

O reteste conferiu a igualdade exata do horário de cada decisão com o PostgreSQL e uma única decisão persistida por pedido. O lookup por chave agora junta a decisão pelo tenant e ID do pedido. A resposta do POST recebe a decisão carregada. [Repositório](../../internal/modules/finance/approval_repository.go#L360) · [Resposta HTTP](../../internal/modules/finance/approval_http.go#L140)

## Regressão dos fluxos vizinhos

- `TestCashBatch_CAIXA02` e `TestCashSessionHTTPPostgres` passaram. Os caminhos internos de lote e sessão continuam consumindo o objeto `Approval`.
- `TestFinancePaymentsHTTP_PayableApprovalGate` passou com a sonda adicional. O POST de pagamentos acima do limite mantém HTTP 409 `APPROVAL_REQUIRED`, com o mesmo ID no envelope e em `details`, `kind=payment_release` e `status=pending`, inclusive ao repetir a baixa sem informar `approval_id` depois de decidir o pedido. Os campos de aplicabilidade e decisão ficaram ausentes e a baixa não gravou pagamento.
- A mutação independente adicionou um segundo a `d.decided_at` apenas na projeção SQL do replay. A sonda falhou na comparação com o horário persistido, com diferença de um segundo e uma única decisão no banco. As sondas usaram arquivos temporários via `go test -overlay`.

## Gate local

```text
goose -dir migrations validate                                        exit 0
goose -dir migrations postgres <DSN admin local> up                   goose: successfully migrated database to version: 75
goose -dir migrations postgres <DSN admin local> version              goose: version 75

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./cmd/api ./internal/platform/auth ./internal/platform/http
ok  github.com/alltomatos/amparius/internal/modules/finance     25.562s
ok  github.com/alltomatos/amparius/internal/modules/identity    43.432s
ok  github.com/alltomatos/amparius/cmd/api                        3.545s
ok  github.com/alltomatos/amparius/internal/platform/auth        1.919s
ok  github.com/alltomatos/amparius/internal/platform/http        2.006s

go test -p 1 -overlay <probe.json> ./internal/modules/finance -count=1 -v -run '^(TestApprovalReplayCarriesDecisionPostgres|TestFinancePaymentsHTTP_PayableApprovalGate|TestCashBatch_CAIXA02|TestCashSessionHTTPPostgres)$'
PASS
ok  github.com/alltomatos/amparius/internal/modules/finance      5.528s

go build ./...                                                       exit 0
go vet ./...                                                         exit 0
gofmt -l <5 arquivos Go do delta em LF, como nos blobs Git>             sem saída
git diff --check a646d3b d9425c0                                      exit 0
node scripts/help/build.mjs --check                                    HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.
```

## Condições para publicação conjunta

- Ajustar o [contrato](../contracts/finance-approvals-v1.md) antes de publicar. O parágrafo de `cash_session_id` ainda diz que uma sessão com vínculo impede o replay. A verificação de sessão fechada, sem vínculo e com valores persistidos rege o pedido novo. O replay recupera o pedido existente após revalidar a visibilidade e a empresa.
- Validar a tela com os motivos de Caixa, campos ausentes, pedidos já decididos e respostas da decisão após mudança concorrente. A indicação é de estado. Em particular, a decisão pode devolver 404 se o subject sumir e a rejeição de uma sessão obsoleta ainda pode ser válida. A ressalva do primeiro parecer sobre referências inconsistentes entre CNPJs segue para a revisão da tela e do contrato. [Parecer inicial](ddjdzpdo-a646d3b-parecer.md)
- Publicar API e web do mesmo corte, sem migração introduzida por esta fatia. Em hml, confirmar as versões servidas, o replay e o envelope HTTP no ambiente implantado, a fila em navegador real com perfis e CNPJs distintos e a atualização da tela após decisão concorrente. Este reteste foi local.
