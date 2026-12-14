# F2 fatia 1 (#265) — Reteste do frontend de Contas a pagar

**Aprovado para seguir à homologação em hml. P2 da prévia na retomada fechado.** Reteste em 14/12/2026, na árvore local sobre `f938392`. A comparação de `approval_repository.go` com a cópia do quinto reteste, removida a instrumentação de teste, coincidiu. [Parecer web anterior](f2-ap-265-frontend-parecer-2026-12-14.md) · [Parecer do backend](f2-ap-265-retomada-quinto-reteste-2026-12-14.md)

## Evidência do aceite

- **Mudança de data.** A primeira data recebeu prévia válida. Após duas edições, a composição anterior sumiu, a requisição intermediária foi abortada e sua resposta tardia não reabilitou a confirmação. Forcei a submissão durante a espera da resposta atual. O client não enviou POST. A terceira resposta válida habilitou o envio com **45.000 centavos**, o ID da aprovação e o horário convertido para UTC.
- **Conflito de prévia e valor fixo.** O `409` exibiu a mensagem de saldo para a data e bloqueou o POST. Um `200` simulado com composição de valor divergente também bloqueou. Ao limpar a data, a ação voltou a permitir a baixa no valor autorizado: o corpo omitiu `paid_at` e o client não disparou outra prévia.
- **Replay e regressão.** Após `503` no POST datado, o diálogo repetiu corpo e chave iguais sem uma quarta prévia. A suíte validou de novo a consulta da aprovação, os guardas de solicitante e escrita, o consumo e a atualização do histórico. As sondas de baixa inicial em AP e de AR mostraram prévia; em AR não houve consulta de aprovações de AP. [Diálogo](../../web/staging/app/src/modules/financeiro/SettlementDialog.jsx#L23) · [Detalhe](../../web/staging/app/src/modules/financeiro/TitleDetail.jsx#L298)
- **P3.** O tratamento de falha isolada por parcela permanece no cartão separado. Mensagem de escopo do Caixa e atualização dos guias seguem como pendências de documentação e interface registradas no parecer anterior.

## Saídas literais dos gates web e das sondas

`npm test` com `VITEST_MAX_WORKERS=2`, seguido de `npm run build` e `npm run help:check`.

```text
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  35 passed (35)
      Tests  382 passed (382)
   Duration  158.14s (environment 33%, tests 31%, import 18%, transform 9%, setup 8%)
npm test exit=0
financeiro       84.9     90.0      5.1
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-5PHWE5QN.js / app-0d50386027cf.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
npm run build exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

Sondas de interface com respostas simuladas em `npm run test:ui -- tests/f2-ap265-retest.probe.test.jsx --maxWorkers=1 --reporter=verbose`. A fixture temporária foi removida ao fim.

```text
A→B→C: prévia antiga abortada true confirmação bloqueada true POST antes da prévia atual 0
Prévia atual: consultas 3 valor 45000 data 2026-12-22T17:15:00.000Z mesma chave true
Prévia 409: confirmação bloqueada true POST 0
Data em branco: paid_at presente false novas prévias 0
Prévia 200 divergente: confirmação bloqueada true POST 0
Prévia AP inicial e AR 1 1 aprovações em AR 0
 Test Files  1 passed (1)
      Tests  4 passed (4)
probes exit=0
```

## Revalidação do backend

Reapliquei o schema 75 em PostgreSQL 16.16 descartável. Na verificação do papel de aplicação, `f|f` corresponde a superusuário e bypass de RLS desligados; `t|t` confirma RLS em payment e settlement. Rodei a suíte com `go test -count=1 -p 1 -v ./internal/modules/finance/...`. O medidor de latência segue opt-in. O container foi encerrado ao final.

```text
2026/12/14 16:59:05 goose: successfully migrated database to version: 75
amparius_app|f|f|t|t
go build ./... exit=0
go vet ./... exit=0
--- PASS: TestCashFlowProjectionHTTP (0.65s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (0.99s)
--- PASS: TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.75s)
--- PASS: TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres (0.70s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestRepositoryFinanceTenantIsolationAndPaymentBalance (0.70s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.60s)
    --- PASS: TestFinancePaymentsHTTP_PayableResumeApproval/retomada_concorrente_sem_paid_at_com_mesmo_corpo (1.18s)
--- PASS: TestSettleInstallment_FIN03B (0.66s)
PASS
ok 	github.com/alltomatos/amparius/internal/modules/finance	36.014s
go test exit=0
```

## O que fica para hml

Homologar as versões compatíveis da API e web, incluindo o `client-api.js` servido na raiz. No navegador, conferir a retomada pelo solicitante em nova aba ou após recarga, a recusa para outro operador ou perfil sem escrita, e o escopo por CNPJ e Caixa. Exercitar data em branco, data editada com encargos/desconto reais da fixture, prévia `409`, perda de resposta com retry, atualização de saldo, histórico e consumo. Confirmar a ida e volta à fila de Aprovações e a ajuda por clique/F1, com foco visível e retorno de foco. [Configuração da borda de staging](../../deploy/staging/Caddyfile#L287)

O parecer é a única alteração da revisão. Sem commit.
