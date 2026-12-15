# Parecer frontend r2 da #284 — estorno auditado de baixa

**Aprovado com ressalvas para avanço da entrega web+documental a HML.** Revisão em 14/12/2026 da árvore local sobre `64de790`, sem commit nem push. Os dois bloqueantes do parecer anterior estão resolvidos no caminho comum: a confirmação exibe saldo e situação estimados do título e da parcela, e o sucesso do estorno invalida Parcelas, AP/AR, título e o caixa aberto da baixa, preservando o snapshot do caixa fechado. O conjunto documental do EST-UI-02 está completo e coerente com o ADR 0066, a migration 0077 e o código. Restam uma ressalva funcional P2 — estimativa incorreta com mais de 100 parcelas — e duas ressalvas documentais P3. [Parecer anterior](f2-estorno-284-frontend-parecer-2026-12-14.md) · [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md) · [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md)

## Bloqueantes

Nenhum.

Os bloqueantes anteriores foram confirmados por código, testes e sondas:

- **EST-UI-01, impacto na confirmação:** `PaymentReversalDialog.jsx` calcula a projeção com `title.balance_cents`, saldos das parcelas e componentes da baixa, exibe os quatro rótulos de saldo/situação e oculta a estimativa quando falta dado ou a leitura falha, mantendo a confirmação explícita sujeita ao servidor.
- **EST-UI-01, cache após 201:** `PaymentDetail.jsx` atualiza detalhe/lista e invalida Parcelas pela empresa ativa, AP/AR pela direção, detalhe do título e `financeCashSessionKey` do caixa vinculado; o caixa fechado não é invalidado. A sonda confirmou empresa ativa diferente do tenant (`tenantId="tenant"`, `companyId="a"`), isolamento de outra empresa e de outro caixa.
- **EST-UI-02, documentação:** guias de Estorno v2, Parcelas v7, AR v3, AP v8, Pagamentos v5 e RBAC v10, contrato de Caixa, DER v0.10, catálogo de ajuda e índice entregues e verificados contra a migration 0077. A limitação de baixa legada sem settlement está explícita nos guias.

## Ressalvas

| Prioridade | Evidência e impacto | Critério de aceite |
| --- | --- | --- |
| **R1 — P2 (não bloqueia o smoke em HML; corrigir antes do commit de fechamento)** | A API `GET /v1/finance/titles/{id}/installments` chama `ListInstallmentBalances(ctx, id, 0)` (`internal/modules/finance/production_http.go:205`) e `listLimit(0)` devolve `100` (`repository.go:355-359`), sem paginação nem aviso no contrato. `estimateImpact` só confere se a soma dos `balance_cents` recebidos iguala `title.balance_cents`. Com 101 parcelas, se a 101ª estiver paga (saldo 0) e fora da lista, a soma bate, mas os status recebidos não a incluem: a estimativa mostra o título como **"Em aberto"** quando a situação real após o estorno é **"Parcial"**. É dado incompleto apresentado como estimativa firme, contra o critério de não presumir números quando faltam dados. [Diálogo](../../web/staging/app/src/modules/financeiro/PaymentReversalDialog.jsx#L19) · [Rota](../../internal/modules/finance/production_http.go#L205) · [Limite](../../internal/modules/finance/repository.go#L355) | Antes de derivar a situação do título, comprovar que a lista de parcelas está completa (por exemplo, somar `amount_cents` e comparar com `title.amount_cents`, ou obter todas via paginação/contrato). Se estiver incompleta, omitir a estimativa (fail-closed, como já ocorre na falha de leitura). Cobrir em teste: título com 101 parcelas, parcela paga fora das 100 retornadas, título com saldo e situação resultantes corretos; nunca exibir "Em aberto" onde a situação real é "Parcial". Opcional/dependência de backend: documentar/limitar a rota ou expor paginação; hoje o corte de 100 também afeta a lista de parcelas do detalhe do título. |
| **R2 — P3** | `docs/design/help-coverage.json:191` contém caracteres literais corrompidos: `permiss?o`, `pr?pria` e `di?logo` na nota de `erp.finance.payments`. O JSON é válido e o gate de ajuda passa, mas o texto publicado no manifesto fica quebrado. | Corrigir para `permissão`, `própria` e `diálogo` e repetir `npm run help:check`. |
| **R3 — P3** | Os saltos de versão não seguem o incremento de um: `erp-financeiro-pagamentos.md` foi de `version: 3` para `version: 5` e `docs/userguide/index-version.txt` de `44` para `46`. Não quebra o gate, mas dificulta rastrear publicação se não forem intencionais. | Confirmar se os saltos são intencionais; caso não sejam, usar `version: 4` e `index-version 45` e repetir o gate. |

## Verificações e evidências

### EST-UI-01 — sonda independente

Teste temporário `web/staging/app/tests/zz-284-review-probe.test.jsx` (removido após a execução; `Test-Path` falso e `git status` sem o arquivo). A sonda usou o painel real de Pagamentos, cliente simulado e cache sem observadores; o PASS registra a evidência, incluindo o caso R1.

```text
probeA rotulos=[["Saldo estimado do título após o estorno","R$ 120,00"],["Situação estimada do título após o estorno","Em aberto"],["Saldo estimado da parcela após o estorno","R$ 100,00"],["Situação estimada da parcela após o estorno","Em aberto"]]
probeB parcelas_recebidas=100 titulo_saldo=R$ 1.090,00 titulo_situacao="Em aberto" parcela_situacao="Em aberto" esperado_titulo_situacao="Parcial" (101a parcela paga fora da lista)
probeC status=open invalidados={"parcelasGeral":true,"outraEmpresa":false,"titulo":true,"ap":true,"ar":false,"caixa":true,"outroCaixa":false} reabreCaixa=atualizado reabreParcelas=updated
probeC status=closed invalidados={"parcelasGeral":true,"outraEmpresa":false,"titulo":true,"ap":true,"ar":false,"caixa":false,"outroCaixa":false} reabreCaixa=snapshot reabreParcelas=updated
 Test Files  1 passed (1)
      Tests  4 passed (4)
```

Leitura dos resultados: a projeção normal mostra os quatro campos e valores coerentes; o caixa aberto é invalidado e recarregado; o snapshot do caixa fechado é preservado; outra empresa e outro caixa não são invalidados; Parcelas e o título são invalidados. No probe B, a projeção exibe saldo correto (`R$ 1.090,00`) mas situação incorreta (`Em aberto` em vez de `Parcial`) — ressalva R1.

### EST-UI-02 — documentação contra código

- **Migration 0077:** tabela `finance.payment_reversal` com colunas, FKs compostas, unicidades, RLS, trigger append-only, domínio `finance_reversal_reason` com sete códigos e permissão `finance:reverse_payment` semeada em `owner`/`admin`, ausente de `access_manager` e não implicada por `finance:write`; DER v0.10 e guia RBAC v10 conferem.
- **Contrato de Caixa:** sessão aberta líquida de estornos, `409 CASH_EXPECTED_CHANGED` em fechamento com esperado desatualizado, sessão fechada com snapshot imutável, bloqueio `409 REVERSAL_CASH_SESSION_IN_BATCH` e ausência de `cash_movement` automático conferem com o texto novo; a rota e a resposta de `GET /cash-sessions/{id}` calculam o líquido por reversões.
- **Guias e ajuda:** `erp-financeiro-estorno-baixa.md` v2 cobre motivo/nota, estimativa, estados, erros, permissão e legado; Parcelas v7, AP v8, AR v3 e Pagamentos v5 mencionam selo, saldos líquidos, ação no detalhe, permissão dedicada e limitação de baixa legada; `screens.js`, `docs/design/help-coverage.json`, `docs/userguide/README.md` e `index-version.txt` registram o modal e o guia. `HELP_OK` passou.
- **Contrato financeiro e outbox:** o contrato base da #284 em `64de790` já documenta `POST /payments/{id}/reversal`, campos `reversed`/`reversal`, semântica líquida e `finance.payment.reversed` v1 sem `note`; os guias não contradizem o contrato.

### Regressão e cobertura dos testes

A suíte atual passou com os testes novos de Pagamentos/#269, Parcelas, Caixa e i18n es-419. Os testes entregues cobrem estimativa integral, parcial e com desconto, composição incompleta, falha de leitura com confirmação explícita, mapa de erros 400/401/403/404/409/503, limite de 500 runas, offline, bloqueio de envio duplicado, preservação/rotação de `Idempotency-Key`, Escape e foco, selo histórico, invalidação com empresa ativa diferente do tenant, caixa aberto e fechado. **Lacuna:** não há teste para a truncagem em 100 parcelas (R1), que deve ser adicionado na correção.

## Gates locais e saídas

Comandos em `web/staging/app`: `npm test -- --maxWorkers=2`, `npm run build`, `npm run help:check`, `node --test ../client-api.test.mjs`, `node --test ../../control-plane/tests/caddy-finance-allowlist.test.mjs`, `npm ls react react-dom` e, na raiz, `git diff --check`. `npm ls` retornou árvore vazia para React e React DOM. `git diff --check` retornou 0, apenas com avisos de normalização CRLF/LF.

```text
npm test exit=0
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  36 passed (36)
      Tests  411 passed (411)
   Duration  143.96s (tests 34%, environment 33%, import 17%, setup 8%, transform 8%)
npm run build exit=0
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
financeiro       75.5     90.0     14.5
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-WYBYAHG7.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
npm run help:check exit=0
HELP_OK: 37 páginas, índice 4789 bytes gzip, desktop validado pelo manifesto.
node --test ../client-api.test.mjs exit=0
# tests 67
# pass 67
# fail 0
node --test ../../control-plane/tests/caddy-finance-allowlist.test.mjs exit=0
# tests 42
# pass 42
# fail 0
git diff --check exit=0
```

## Pendências não provadas nesta rodada

- Navegador real e HML: abertura do diálogo lazy, foco/tabulação, F1/ajuda dentro do diálogo, CSP e ausência de erro de console; smoke funcional da rota no Caddy e da permissão HTTP real.
- Logs publicados: comprovar que `note` não aparece em log/auditoria/evento em ambiente publicado.
- Correção de R1 e dos textos de R2; repetir `npm test`/`npm run help:check` e colar a saída.
