# F2 fatia 2 (xxTlZHo6/#269) — Parecer do Analista: frontend Pagamentos somente leitura (2026-12-14)

**Veredito: aprovado com ressalvas (P3) para o frontend; PAY-04 atendido e PAY-05 atendido no frontend/ajuda/documentação. A fatia ainda não está pronta para homologação em hml por uma pendência P2 de borda (Caddy não libera `GET /v1/finance/payments` nem `GET /v1/finance/payments/{uuid}`), fora do diff do frontend.** Nenhum P1 no frontend e nenhum P2 no código entregue pelo Engenheiro Frontend Web. Nenhum commit/push feito por mim; base `67496be`, alterações alheias preservadas.

Arquivos revisados (SHA-256 de 16 hex no momento da revisão):
`PaymentsPanel.jsx 959336666CEFC5A5`, `PaymentDetail.jsx 065844D9A8F173F1`, `panel-loaders.js 57203ACDAC386519`, `tabs.js B56E7A2C4481F90D`, `entries/financeiro.js A4E3D994B5C788B0`, `client-api.js D700EE6E1EE74FE3`, `finance.pt-BR.json 4F27A69DAF21A4B5`, `screens.js A87E939D994E2D8F`, `help-panel.js 96C551F9BA27BE69`, `payments-panel.test.jsx B9A798D1FEEF7829`, `i18n-catalog.test.mjs F22E0C00AB1E1814`, `modules.test.mjs 13A596095783CEC7`, `erp-financeiro-pagamentos.md A2937DA137DBDA35`, `erp-financeiro.md 7229AB221F77E329`, `userguide/README.md 8810745C4DA415C1`, `help-coverage.json 801C56F272CBE3A5`, `index-version.txt 9E4C59BB9E5CA6CA`.

## Critérios do mapa F2 (PAY-04/PAY-05)

| Critério | Veredito | Evidência |
| --- | --- | --- |
| **PAY-04 — aba e tela** | **Atende** | `FINANCEIRO_TABS` tem `pagamentos: ready`; `panel-loaders.js` carrega `PaymentsPanel.jsx`; não há mais `coming_soon` no Financeiro e o texto "Esta função ainda não está disponível" não aparece nas telas de Pagamentos. `PaymentsPanel` tem filtros `paid_from`/`paid_to` (type=date), `method` (`cash/pix/bank_transfer/card/boleto`), `direction` (`payable/receivable`) e `company_id`; bloqueia `paid_from > paid_to` com `role=alert` e não aplica o filtro inválido. Lista com `useInfiniteQuery`, cursor opaco via `next_cursor`, botão "Carregar mais" com `aria-busy`/guarda contra duplo fetch; detalhe em `PaymentDetail.jsx` com composição do settlement e mensagem própria para baixa legada sem settlement. Teste entregue passa com filtros civis, cursor e "Carregar mais" (saída abaixo). |
| **PAY-04 — estados** | **Atende** | `PaymentFeedback` distingue observado/pausado offline (`isPaused`/`navigator.onLine === false`), 401, 403, 404, 503 e erro genérico por status, com retry apenas em 503/genérico; esqueleto `role=status aria-busy=true`; vazio `role=status`; alerta `role=alert`. Testes cobrem 401/403/404/503 no detalhe e offline na lista. Troca de empresa remonta `PaymentList` por `scopeKey = [finance, payments, tenantId, userId, companyId]` e a queryKey carrega tenant/user/company; o teste prova que filtro/cursor são descartados na troca e que o dado da empresa anterior não aparece. |
| **PAY-04 — read-only e foco/teclado** | **Atende** | Só há chamadas `GET` (`listPayments`/`getPayment` em `client-api.js` via `privateRead`); nenhum botão/handler de escrita, nenhum POST. Link "Ver pagamento" é âncora nativa; o detalhe recebe foco no heading (`tabIndex=-1`) e "Voltar para pagamentos"/retorno restaura o foco no link de origem (teste passa). |
| **PAY-04 — i18n** | **Atende com observação** | 60 chaves `finance.payments.*` em pt-BR, 0 em es-419; `translator(pt, es)` cai no pt-BR e o teste renderiza o painel em es-419 com fallback. O teste de paridade de catálogo exclui explicitamente `finance.payments.*` do fallback comparado, por causa do débito congelado; o teste dedicado fixa 60 chaves/0 em es-419 e o fallback. Ver P3-6. |
| **PAY-04 — bundle e imports** | **Atende com margem mínima** | `build` verde: financeiro **89.983 / 90.000 bytes gzip (folga 17 bytes)**, CSS **9.044 / 11.000 bytes gzip (folga 1.956 bytes)**, home-app 40.844/41.000; um único CSS; CSP do Select confere. `check-ui-imports`: 7 arquivos sem import proibido. O teto é atendido, mas a folga de 17 bytes é risco para F2-3/F2-4 (P3-5). |
| **PAY-05 — ajuda e documentação** | **Atende com ressalva** | `screens.js` tem `erp.finance.payments` (`erp-financeiro-pagamentos`); `help-panel.js` mapeia `pagamentos(?|$)` (inclusive `?id=`); `help-coverage.json` está `published` e sem `deadline`; guia novo tem frontmatter `status: published`, `screen_id: erp.finance.payments` e 8 seções (Propósito, Quando usar, Campos, Ações, Estados, Erros, Permissões, Telas relacionadas); `erp-financeiro.md` v5 não fala mais em "em breve" para Pagamentos/Contas a receber; `README.md` lista o guia e remove `erp-financeiro-pagamentos` de planejadas; `index-version.txt` = 42; `help:check` OK com 36 páginas e índice de 4609 bytes gzip. Ressalva: nota de `erp.finance` em `help-coverage.json` segue dizendo que Pagamentos, Contas a pagar e Contas a receber são placeholders "em breve" (P3-1). |
| **PAY-05 — Caddy de staging/hml** | **Não atende (fora do diff do frontend)** | `deploy/staging/Caddyfile` tem `/v1/finance/payments` somente em `@finance_create` (POST, linha 168). `@finance_list` (linhas 146-154) não inclui `/v1/finance/payments`; `@finance_detail` (linhas 156-165) não inclui `payments/{uuid}`. Em hml, `GET /v1/finance/payments` e o detalhe caem no `respond 404` da borda antes de chegar à API. Ver P2-1. |
| **PAY-04 — regressão de telas existentes** | **Atende** | Suíte Vitest completa verde na segunda execução: **36 arquivos, 390 testes, exit 0**. Os timeouts vistos em execuções concorrentes são intermitentes e pré-existentes na base `67496be` (detalhes e saídas abaixo), não regressão da #269. Testes Node do app 70/70; testes HTTP do cliente 68/68; `modules.test.mjs` e `i18n-catalog.test.mjs` atualizados e verdes. |

## Saídas literais (reexecutadas por mim)

```text
> npm run check-ui-imports
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
exit=0
```

```text
> node --test tests/*.test.mjs   (web/staging/app)
# tests 70
# pass 70
# fail 0
```

```text
> node --test client-api.test.mjs client-api-tenant-scope.test.mjs   (web/staging)
# tests 68
# pass 68
# fail 0

> node --test auth-session.test.mjs auth-catalog.test.mjs client-api-tenant-scope.test.mjs client-api.test.mjs company-switch-ui.test.mjs company-switch.test.mjs login.test.mjs no-fixed-text.test.mjs route-guard.test.mjs
# tests 143
# pass 143
# fail 0
```

```text
> npx vitest run tests/payments-panel.test.jsx
 Test Files  1 passed (1)
      Tests  8 passed (8)
   Duration  4.72s
```

Suíte Vitest completa no working tree (duas execuções, mesma máquina):

```text
Execução 1: exit=1
 FAIL  tests/title-detail.test.jsx [ tests/title-detail.test.jsx ]
HookTimeoutError: Hook timed out in 10000ms.
 ❯ tests/title-detail.test.jsx:37:1
     37| beforeAll(async () => { await import("@/modules/financeiro/SettlementDialog.jsx"); });
 Test Files  1 failed | 35 passed (36)
      Tests  349 passed | 41 skipped (390)
   Duration  50.44s

Execução 2: exit=0
 Test Files  36 passed (36)
      Tests  390 passed (390)
   Duration  49.76s
```

Comparação com a linha de base (`67496be`, worktree temporário descartável, sem tocar no working tree; removido ao fim):

```text
Base 67496be — suíte completa: exit=1
 FAIL  tests/title-detail.test.jsx [ hookTimeout 10000ms ]
 FAIL  tests/app-approval-actionability.test.jsx > aplica os motivos vindos da API na lista e no detalhe
 FAIL  tests/app-boot-restore.test.jsx > T5: F5 com refresh válido restaura sem piscar o login e volta ao app
 FAIL  tests/app-boot-restore.test.jsx > T5b: F5 com refresh inválido mostra a faixa de expiração e limpa o token
 FAIL  tests/app-boot-restore.test.jsx > T5c: offline no boot cai no login sem limpar o refreshToken
 FAIL  tests/app-payables-help.test.jsx > abre a ajuda de Contas a pagar na lista, no detalhe e no diálogo de criação
 FAIL  tests/app-session-401.test.jsx > dois 401 da mesma sessao encerram uma vez e mostram o login uma vez
 FAIL  tests/app-session-401.test.jsx > 401 tardio do token de A nao derruba a sessao de B no app real
 Test Files  5 failed | 30 passed (35)
      Tests  7 failed | 334 passed | 41 skipped (382)
   Duration  134.83s

Base 67496be — mesmos arquivos isolados (app-approval-actionability, app-boot-restore, app-payables-help, app-session-401, title-detail):
 Test Files  5 passed (5)
      Tests  51 passed (51)

Working tree #269 — título isolado:
 Test Files  1 passed (1)
      Tests  41 passed (41)

Working tree #269 — conjunto afetado (app-approval-actionability, app-boot-restore, app-payables-help, app-session-401, help-ui, finance-i18n-es419, approval-queue):
 Test Files  7 passed (7)
      Tests  35 passed (35)
```

Conclusão da investigação: as falhas por timeout (inclusive o hook de 10 s de `title-detail.test.jsx`, já conhecido no cartão Ti0uLsAa) reproduzem-se na base sem a #269 e os mesmos testes passam isolados na base e no working tree. São flakiness pré-existente sob carga paralela, não regressão da fatia; a suíte completa da #269 passou 390/390 na segunda execução.

Build e gate de bundle:

```text
> npm run build
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              19.4     30.0     10.6
home-app         40.8     41.0      0.2
ativacao         32.2     33.0      0.8
ajuda             4.2      6.0      1.8
financeiro       90.0     90.0      0.0
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-OQFS3WXM.js / app-0d50386027cf.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)

Gate de bundle: OK
```

Valores exatos de `dist/bundle-report.json` (gerado pelo build): `financeiro.jsGzip=89983`, `ceiling=90000`, `margin=17`; `css.gzip=9044`, `maxGzipBytes=11000`, `margin=1956`, `single=true`; `home-app=40844/41000`; `selectCsp.ok=true`.

Gate de ajuda:

```text
> npm run help:check
HELP_OK: 36 páginas, índice 4609 bytes gzip, desktop validado pelo manifesto.
```

Evidência da pendência de borda:

```text
> rg -n "payments|@finance_list|@finance_detail" deploy/staging/Caddyfile
146:	@finance_list {
156:	@finance_detail {
168:		path /v1/finance/titles /v1/finance/payments /v1/finance/payment-thresholds /v1/finance/approvals /v1/finance/cash-points /v1/finance/cash-batches /v1/parties
```

(linha 168 está dentro de `@finance_create`, `method POST`; não há nenhuma ocorrência de `payments` em `@finance_list`/`@finance_detail`).

## Achados

**P1:** nenhum no frontend.

**P2:**

1. **Caddy de hml não libera a leitura de Pagamentos (bloqueia a homologação; fora do diff revisado).** `GET /v1/finance/payments` e `GET /v1/finance/payments/{uuid}` respondem 404 na borda de hml, então a tela nova não funciona em hml mesmo com API e web publicadas; também impede validar 401 sem token, escopo restrito e paginação reais. Já apontado no parecer do backend (`f2-fatia2-pagamentos-backend-269-parecer-2026-12-14.md`, "o que fica para hml").
   - **Demanda acionável (dono: Especialista CI/CD e Deploy, encaminhada pelo Líder):** incluir `/v1/finance/payments` em `@finance_list` e `^/v1/finance/payments/<uuid>$` em `@finance_detail` do `deploy/staging/Caddyfile`, sem tocar em `@finance_create`/`/_dev`.
   - **Critérios de aceite:** em hml, sem token → 401; token válido global → 200 com `items`/`next_cursor`; detalhe válido → 200; id inexistente/fora do escopo → 404 da API; escopo não resolvido → 503; `GET /v1/finance/payments` não cai em 404 de borda; rotas financeiras existentes continuam com o mesmo comportamento.

**P3 (não bloqueiam o merge do frontend):**

1. **Nota obsoleta em `docs/design/help-coverage.json` para `erp.finance`.** A entrada `erp.finance.payments` foi atualizada para `published`, mas a entrada pai `erp.finance` (linha 128) ainda diz: `"Página do módulo Financeiro e abas; Pagamentos, Contas a pagar e Contas a receber são placeholders 'em breve'."` Isso contradiz a aba publicada e o próprio `erp-financeiro.md` v5. **Demanda:** substituir a nota por descrição coerente (abas funcionais; Pagamentos/Contas a pagar/Contas a receber publicados; ressalva real que restar, se houver). **Aceite:** `help:check` continua OK e não resta "placeholder 'em breve'" para essas abas em `help-coverage.json`.
2. **Filtro Empresa mostra UUID cru.** `PaymentsPanel` popula o `<select name="company_id">` com `user.financeCompanyIds` e usa `(id) => id` como rótulo; o valor enviado está correto (UUID), mas o usuário vê `01a2...` em vez de nome/CNPJ da empresa. É usabilidade, não segurança (a lista já contém só empresas autorizadas na sessão). **Demanda:** expor nome (e documento, se houver) das empresas do escopo financeiro na sessão ou em leitura autenticada já permitida ao usuário, mantendo o valor do filtro como UUID; alternativa: registrar no guia que o seletor mostra o identificador. **Aceite:** opções exibem nome reconhecível respeitando o escopo restrito, sem chamada que exija `user:read`/permissão administrativa; teste cobre label e valor.
3. **Detalhe omite campos de pagamento presentes no contrato.** O payload traz `principal_amount_cents`, `party_id`, `reference`, `bank_account_id` e `cash_session_id`, mas `PaymentDetail` só mostra id, título, parcela, empresa, data, contraparte, valor, método, direção, situação e composição. Para conferência de uma baixa em ERP, `reference` e o vínculo de caixa/conta tendem a ser necessários. **Demanda:** decidir se entram nesta fatia ou viram follow-up; se ficarem de fora, registrar a omissão deliberada no guia/contrato de tela. **Aceite:** para fixture com `reference`/`cash_session_id` preenchidos, a tela mostra os campos acordados (ou o guia declara explicitamente que não são exibidos).
4. **Cobertura de testes do wrapper HTTP e de estados da lista.** `web/staging/client-api.test.mjs` não ganhou testes para `listPayments`/`getPayment` (os 68 testes HTTP seguem os mesmos; a UI mocka `clientAPI`), então não há regressão automática para: omissão de `cursor:null`/filtros vazios na URL, preservação de `*_cents` como BigInt, validação de `next_cursor`/`id`/`amount_cents` e resposta malformada. Os testes de 401/403/404/503 em `payments-panel.test.jsx` exercitam somente `getPayment`; não há teste de erro da lista, de `paid_from > paid_to`, de baixa legada sem settlement nem de lista vazia com 403. **Demanda:** adicionar testes unitários no cliente HTTP e os casos de lista/validação/legado na suíte do painel. **Aceite:** mutações simples (ex.: parar de validar `amount_cents` ou enviar `cursor=null`) fazem os testes falharem.
5. **Folga do orçamento do fluxo financeiro em 17 bytes.** `financeiro` = 89.983/90.000 bytes gzip; a próxima fatia (estorno/CSV) não cabe sem code-split ou corte. **Demanda:** antes de F2-3/F2-4, separar chunk (ex.: detalhe/estorno sob `import()` já usado pelo loader) ou reduzir peso; **aceite:** `npm run build` continua com `Gate de bundle: OK` e folga registrada, sem elevar o teto sem decisão/adr.
6. **Paridade i18n congelada por exceção no teste de catálogo.** `i18n-catalog.test.mjs` remove `finance.payments.*` do fallback antes de comparar pt-BR × es-419; o teste dedicado em `payments-panel.test.jsx` fixa 60 chaves em pt-BR, 0 em es-419 e o fallback. É coerente com o débito congelado, mas qualquer nova chave de Pagamentos exigirá atualizar o número 60 e, quando es-419 for traduzido, o teste precisa ser substituído pela paridade normal. **Demanda:** registrar essa regra no cartão de tradução futura; **aceite:** tradução de es-419 entra junto com a remoção da exceção no teste de catálogo.

## O que fica para hml (não provado nesta revisão, por desenho)

- **Publicação:** aplicar Caddy (P2-1) + API aprovada (incluindo migration 0076) + web no mesmo lote; sem Caddy a tela recebe 404 de borda.
- **Prova funcional em navegador real:** lista com dados globais (inclusive legado sem CNPJ), restrito por CNPJ (não vê legado/fora de escopo), escopo vazio, filtros combinados e data civil em `America/Sao_Paulo`, empate de `paid_at` percorrido com "Carregar mais", ida/volta do detalhe preservando foco/posição, troca de empresa limpando cache e filtro, offline e 401/403/404/503 visíveis, teclado.
- **Dados de fixture:** pagamento com settlement e composição completa, pagamento legado sem settlement, `party_name` nulo, `reference`/vínculo de caixa (para avaliar P3-3 e futuro estorno).
- **Ajuda e i18n em hml:** abrir `erp.finance.payments` pela aba e pelo detalhe `?id=`, conferir a página nova no painel de ajuda e o fallback pt-BR em es-419; `erp.finance` sem "em breve" na interface e nos guias.
- **Observabilidade/privacidade:** confirmar em log de hml o esperado do backend (sem nome de contraparte/referência livre) e ausência de erros CSP/JS/5xx na janela do teste.

## NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (não bloqueia o merge):** o Líder decide se P3-2 (nome da empresa no filtro) e P3-3 (campos `reference`/caixa/conta no detalhe) entram na #269 ou viram cartões de follow-up. **Default sugerido:** não bloquear a #269; P3-1 corrigir junto do commit de docs; P3-4/P3-5 tratar antes das próximas fatias F2-3/F2-4.
- **NEEDS EVIDENCE:** saída do Testador de Homologação em hml após publicação com Caddy (itens da seção "O que fica para hml"), para fechar PAY-05 e a fatia. Não há comprovação de hml nesta revisão.
