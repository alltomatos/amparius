# #261 — Parecer de merge do `869aead`

**Merge liberado para `869aead`. Publicação em hml e fechamento da #261 dependem da #261-A2 e do smoke em homologação.**

## Correspondência com o parecer anterior

`869aead = aaafdfe + P3 de teste`, com a ressalva de cobertura documentada no ADR 0065. Os dois commits têm `1eecea9` como pai. O diff altera apenas `cmd/api/finance_scope_wiring_test.go`, `internal/modules/finance/approval_scope_http_test.go` e `docs/adr/0065-escopo-financeiro-cnpj-por-usuario.md`. O diff excluindo esses três arquivos terminou com código 0. Continuam aplicáveis a prova dos P2 com RBAC persistido e a matriz de 33 rotas com 19 de Caixa do [parecer de `aaafdfe`](issue261-finance-scope-aaafdfe-reteste.md). A sondagem com RBAC persistido pertence à revisão anterior.

## P3 verificados

- A auditoria usa a ação real `finance.payment.approval_decided` com `outcome='success'`. O outbox conta `event_type='finance.approval.decided'`. Uma linha sintética de auditoria inserida pelo teste no banco descartável fez a asserção falhar com `antes=0 depois=1`.
- No handler dev montado, B recebe 404 no detalhe de A e uma lista vazia. Os controles trocaram, apenas no teste, a identificação de B pela identificação legítima de A, separadamente para detalhe e lista. A asserção do detalhe rejeitou o HTTP 200. A da lista rejeitou o HTTP 200 com um título. O teste limpo também passou com `403 FINANCE_SCOPE_DENIED` em `/v1/finance/titles` e 200 em `/_dev/finance/titles` após renovar a sessão com escopo restrito vazio.
- O ADR 0065 registra que a equivalência do 404 no teste versionado usa um gate de permissões simulado e atribui a prova com RBAC persistido ao reteste anterior.

Os controles foram executados em arquivos `_test.go` no checkout descartável. Eles validam as asserções com dados e requisições sintéticas. A mutação do código de produção pedida no despacho foi substituída por esses controles. Após a restauração dos testes, os dois passaram de novo.

## Evidência local

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
goose up-to 73: successfully migrated database to version: 73
go build ./... → exit 0
go vet ./... → exit 0
goose -dir migrations validate → exit 0
git diff --check aaafdfe 869aead → exit 0
gofmt → dois arquivos conformes após normalizar CRLF
node scripts/help/build.mjs --check → HELP_OK: 32 páginas, índice 4052 bytes gzip, desktop validado pelo manifesto.

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 12.989s
ok identity 42.553s
ok auth 1.707s
ok http 1.824s
ok cmd/api 3.122s

go test -p 1 -count=1 -v ./internal/modules/finance ./cmd/api -run '^(TestApprovalDecisionScopeHTTP|TestFinanceScopeWiringBothHandlerMounts)$'
PASS TestApprovalDecisionScopeHTTP (0.52s)
PASS TestFinanceScopeWiringBothHandlerMounts (0.83s)
```

Revisão local. Hml segue sem reteste nesta rodada. Sem commit, push, merge ou deploy.
