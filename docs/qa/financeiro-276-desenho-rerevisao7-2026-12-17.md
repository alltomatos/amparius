# Sétima re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Desenho aprovado. Dados/Go liberado para implementação no escopo online/lote.** Os dois P2 da sexta revisão estão fechados. Conferi ADR 0068, desenho, contratos de Caixa e Aprovações e o schema da base `b6a4a60`. A suspensão da aprovação offline permanece no escopo aprovado. [Parecer anterior](financeiro-276-desenho-rerevisao6-2026-12-17.md)

## Fechamento dos dois P2

1. **Decisão × conclusão.** A tabela de Aprovações, a ordem de verificação, o D5.1 e o AC-276-09 agora convergem. Para pedido visível de `cash_close`, estado, vínculo ou empresa do ponto inválidos impedem aprovação e rejeição com `403 CASH_CLOSE_AUTHOR_INDETERMINATE` antes do INSERT. `403 SELF_APPROVAL_NOT_ALLOWED` é a recusa individual de um pedido online apto. Preservam-se o 404 de visibilidade, o 403 de empresa ativa divergente e o 409 de decisão já registrada. O `409 APPROVAL_NOT_GRANTED` fica reservado à conclusão com `approval_id` quando o snapshot diverge ou o pedido não pode ser usado. A chamada recusada não conclui a sessão nem cria pedido novo. Conferi a ramificação e o mapeamento atuais em `cash_session.go`/HTTP. A proteção pré-INSERT da decisão é mudança da #276 a implementar. [Contrato de Aprovações](../contracts/finance-approvals-v1.md#L325) · [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L382) · [Conclusão no Go](../../internal/modules/finance/cash_session.go#L622) · [Mapeamento HTTP](../../internal/modules/finance/production_http.go#L508)
2. **Replay por referência × chave do close.** Os quatro documentos separam o replay do fechamento persistido, a chave do pedido do close online e a repetição de `POST /approvals`. No Go atual, `requestCashCloseApproval` compara kind, sessão, empresa e os três totais. `RequestCashCloseApproval` valida o escopo da sessão antes do lookup, trata kind/referência incompatíveis como conflito e revalida a empresa do pedido. Ao encontrar o pedido, devolve o registro histórico sem recalcular os totais da sessão. A proposta preserva esse comportamento e exige `200` com o pedido pendente e `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE` para o legado bloqueado. O handler de base ainda devolve `201` nesse POST. O `200` e o motivo novo são critérios da implementação, junto com a validação antecipada da chave do pedido no close online. [Replay de Aprovações](../contracts/finance-approvals-v1.md#L101) · [Três caminhos no contrato de Caixa](../contracts/finance-cash-sessions-v2.md#L157) · [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L750) · [AC-276-09](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L417) · [Replay no repositório](../../internal/modules/finance/approval_repository.go#L463) · [Helper do close](../../internal/modules/finance/cash_session.go#L759) · [Handler atual](../../internal/modules/finance/approval_http.go#L149)

Não encontrei referência ativa a `CASH_CLOSE_PERFORMER_UNKNOWN`; as ocorrências marcam a retirada. O vínculo de decisão por tenant e ID, a separação das colunas de pedido e decisão e o uso de empresa por ponto seguem coerentes com a guarda proposta. O despacho de Dados/Go inclui a migração aditiva, guarda pré-INSERT e trigger, e os testes de ordem dos erros e de replay legado com totais atuais diferentes. O ensaio da flag por empresa e a ativação após convergência das réplicas são critérios para a entrega. Relay real e HML seguem pendentes. [Schema de Aprovações](../../migrations/0060_finance_payment_threshold_approval.sql#L48) · [Rollout](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L473)

## Evidências locais

PostgreSQL 16.16 descartável, migrations até 0083, papel `amparius_app` sem superusuário ou bypass de RLS. A suíte cobre o comportamento atual da base, inclusive a fixture de estado offline pós-sync. Os novos contratos e o rollout ainda dependem da implementação.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname='amparius_app';
amparius_app|f|f
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.17s)
--- PASS: TestApproval_FIN03C (0.84s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.64s)
--- PASS: TestCashBatch_CAIXA02 (2.17s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.82s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  4.952s
> go build ./...
go build ./... OK
> node --test --test-reporter=dot web/control-plane/tests/caddy-finance-allowlist.test.mjs
....................
....................
....................
....................
..
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> git -c core.safecrlf=false diff --check
```

Somente este parecer foi acrescentado. Sem código, migration, commit, push ou deploy.
