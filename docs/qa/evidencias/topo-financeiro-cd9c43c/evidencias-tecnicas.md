# Evidências técnicas — topo do Financeiro (web cd9c43c / app-C2ECCMOK.js / CSS app-7592d58e95d5.css)

Data: 15/12/2026 · Ambiente: https://hml.amparius.com · tenant FICTICIO (`01a2782f-17cf-7bb5-99db-783849f8d76c`) · conta owner `testador.ficticio335@example.com` · navegador real do bot. Nenhuma senha/token reproduzido.

## 1. Assets, ajuda e CSP

- Janela limpa após reload: scripts `./config.js`, `./client-api.js`, `./auth-catalog.js`, `./auth-session.js`, `./company-switch.js`, `./bfcache-reload.js`, **`./dist/app-C2ECCMOK.js`**; stylesheet **`./dist/app-7592d58e95d5.css`**.
- `GET /dist/app-C2ECCMOK.js`: **200**, `text/javascript; charset=utf-8`, **16.033 B**, sha256 **`2f20cb80980b8b5d0c417b6ae4d6f45879c0d31e29d310ea21ba9601531f3e60`**.
- `GET /dist/app-7592d58e95d5.css`: **200**, `text/css; charset=utf-8`, **45.366 B**, sha256 **`7592d58e95d5d7e758128d96fa282d17c76fbeb92e3960a0fc4d9a6a3e62991f`**.
- Cabeçalho CSP de `GET /`:
  `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- Ajuda contextual (botão "?" no topo) em todas as abas, requisições observadas com header **`x-help-index-version: 47`**:
  - Caixa/sessões → `GET /v1/help/caixa-sessoes-e-conciliacao?locale=pt-BR` 200, 140 ms, "Caixa, sessões e conferência", Versão 1 · 2026-12-04.
  - Pagamentos → `/v1/help/erp-financeiro-pagamentos?locale=pt-BR` 200, 132 ms, "Consultar pagamentos", Versão 5 · 2026-12-15.
  - Aprovações → `/v1/help/erp-financeiro-aprovacoes?locale=pt-BR` 200, 136 ms, "Aprovações: fila, detalhe e decisão", Versão 8 · 2026-12-14.
  - Parcelas → `/v1/help/erp-financeiro-parcelas?locale=pt-BR` 200, 136 ms, "Parcelas e títulos", Versão 7 · 2026-12-14.
  - Contas a pagar → `/v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR` 200, 130 ms, "Contas a pagar: lista, detalhe, nova conta e retomada", Versão 8 · 2026-12-14.
  - Contas a receber → `/v1/help/erp-financeiro-contas-a-receber?locale=pt-BR` 200, 134 ms, "Contas a receber", Versão 3 · 2026-12-14.
  - Reabertura em Contas a receber via Enter: 304 (cache), ainda índice 47; Esc fechou e devolveu foco/href.

## 2. Layout desktop (innerWidth 1280, viewport 720)

Sem redimensionar viewport; medido por `getBoundingClientRect()` no DOM.

- Estrutura da navegação: `.cw-finance-navigation` em `x=57,y=94,w=1152,h=44`; `[role=tablist]` em `x=57,y=94,w=1096,h=42`; botão "?" em `x=1165,y=94,w=44,h=44`.
  - `helpParentIsTablistParent=true` (ambos filhos de `.cw-finance-navigation`); `helpInsideContent=false`.
  - Mesma linha: `help.top == tablist.top == 94`, `help.top < tablist.bottom` → `sameRow=true`.
  - Conteúdo `.cw-module-content` inicia em `y=154`, ou seja **16 px** abaixo do fim da navegação (`gapNavToContent=16`). A antiga linha exclusiva do "?" (que somaria a altura do botão + gaps dentro do conteúdo) não existe mais; `firstChild.top=154` em todas as abas/detalhes testados.
- Rodada desktop por aba (todas com `sameRow=true`, `helpInsideContent=false`, `gapNavToContent=16`, `docScrollW <= docClientW`):
  - Caixa/sessões: ações visíveis "Abrir caixa", "Todas/Abertas/Fechadas", "Anterior/Próxima"; "Abrir caixa" está **desabilitado** nesta conta e a própria tela informa "Seu perfil tem acesso de leitura ao financeiro. Abrir caixa exige a permissão finance:write (owner, admin ou manager)." (comportamento pré-existente de permissão; não é o topo).
  - Pagamentos: "Aplicar filtros", **"Exportar CSV"** e "Carregar mais" visíveis; `Exportar CSV` habilitado e clicado: `aria-busy=true`, depois **"CSV recebido. Confira o download no navegador."** / escopo / "Data-base (São Paulo): 15/12/2026" em **23.523 ms** (3ª exportação real do tenant nesta janela; a 1ª nesta sessão foi 18,2 s na #335). Carga da lista: `GET /v1/finance/payments` 200; `PerformanceResourceTiming.duration=638 ms`, `transferSize=98.816 B`, `decodedBodySize=98.516 B`, 100 linhas + "Carregar mais". Sem 429.
  - Aprovações: filtros Status/Tipo e "Ver de todas as empresas" visíveis; estado vazio "Nenhum pedido pendente."; sem ação de escrita nesta tela.
  - Parcelas: tabela com 3 linhas; links de título abrem detalhe; paginação presente.
  - Contas a pagar: **"Nova conta"** visível/habilitado; clique abriu o modal "Nova conta" e Esc fechou. Lista vazia "Nenhum título para os filtros escolhidos.".
  - Contas a receber: **"Nova conta a receber"** visível/habilitado; clique abriu o modal "Nova conta a receber" e Esc fechou; tabela com 3 títulos; link abriu detalhe.
- Detalhes:
  - Detalhe do pagamento (`#/m/financeiro/pagamentos?id=01a27832-4708-7bc6-8413-26ecd9693e5f`): nav/tablist/help idênticos (sameRow, gap 16); conteúdo inicia em `y=154`; "Voltar para pagamentos" e "Estornar baixa" visíveis; "Estornar baixa" habilitado abriu o diálogo de estorno e Esc fechou sem gravar.
  - Detalhe de título via Parcelas (`#/m/financeiro/parcelas?id=01a2782f-30df-7850-a64c-d6edbedb2966`): mesmo topo compacto; conteúdo em `y=154`; "Voltar para a lista de títulos" e tabelas com rolagem horizontal interna; sem overflow horizontal da página (`docScrollW=1265`, `docClientW=1280`).

## 3. Teclado e foco

- Com foco no primeiro tab e Tab sucessivo: `Caixa/sessões → Pagamentos → Aprovações → Parcelas → Contas a pagar → Contas a receber → "?" (aria-label "Abrir ajuda desta tela") → Nova conta a receber → filtros → linhas/links`.
- Foco visível computado: abas e "?" com `outline: solid 2px rgb(0, 115, 207)`; botões de ação com anel `box-shadow` (`focus-visible:ring`); selects/inputs com outline 2px azul. Print `13-desktop-foco-teclado-ajuda.png` mostra o "?" focado com anel azul.
- "?" focado + Enter abriu a ajuda (`href=#/ajuda/erp-financeiro-contas-a-receber`); Esc fechou, restaurou `href=#/m/financeiro/contas-a-receber` e o foco voltou ao botão "?" (`aria-label="Abrir ajuda desta tela"`).

## 4. Largura estreita (P3) — como foi medido

A ferramenta de navegador manteve `innerWidth=1280` ao tentar `window.resizeTo(375,800)` e ao abrir popup com `width=375` (`innerWidth` continuou 1280; apenas `outerWidth` mudou). Portanto a checagem foi feita por **largura controlada do módulo `.cw-module`** (320 px e 375 px) e por conferência com `zoom` de layout (`body zoom=3.4133` → largura CSS do body ~371 px / módulo ~323 px); media queries do cabeçalho global não são exercitadas nesse método.

- Em **375 px** (módulo com 375 px): todas as 6 abas com `navOverflow=false`, `tablistOverflow=false`, `helpInsideNav=true`, `sameRow=true`; abas quebram em **2 linhas** (`tabRows=2`), todas dentro do módulo; ações visíveis dentro do módulo (`Abrir caixa`, `Aplicar filtros`, `Exportar CSV`, `Nova conta`, `Nova conta a receber`) — `moduleOverflow=false` em todas as abas. Prints `09-estreito-375-pagamentos.png` e `10-estreito-375-navegacao.png`.
- Em **320 px** (módulo com 320 px): nav/tablist/help sem overflow, abas quebram em **3 linhas** (`tabRows=3`), todas dentro do módulo; ações dentro do módulo; `moduleOverflow=false` em Caixa, Aprovações, Parcelas, Contas a pagar e Contas a receber. **Exceção:** em Pagamentos `module.scrollWidth=339` vs `clientWidth=320` (19 px), causado pelo `<label>`/`<select>` **Empresa** medindo 339 px (UUID longo); o restante do conteúdo e o topo não estouram. Em 375 px esse overflow não ocorre. Prints `11-estreito-320-pagamentos.png` e `12-estreito-320-navegacao.png`.
- Detalhes em largura controlada: detalhe de pagamento sem overflow em 320 e 375 (`moduleOverflow=false`, sameRow true, ações dentro); detalhe de título sem overflow do módulo em 320/375 (a tabela de parcelas rola dentro do próprio container; botão "Baixar parcela" fica na área rolável, não estoura o módulo).
- Com `body zoom=3.4133` (layout CSS ~371 px): `.cw-finance-navigation` com altura 443 px físicos (≈130 px CSS) em 3 linhas de abas; `tablistScrollW == tablistClientW == 910` físicos; sem overflow horizontal do documento (`docScrollW=1265`, `docClientW=1265`).

## 5. Console, CSP e rede

- Instrumentação na janela da segunda aba (login owner → Financeiro → todas as abas/ajudas → teclado → larguras → detalhes → export):
  - `window.__qa.errors=[]`, `__qa.csp=[]`, `__qa.console=[]`.
  - `__qa.reqs`: 24 chamadas `/v1/` — **23×200 + 1×304** (ajuda em cache); **0 4xx/5xx/429**.
  - Mais lentas: `GET /v1/finance/titles/01a2782f-30df-7850-a64c-d6edbedb2966/installments` **2.617 ms** (1ª carga 3.960 ms na outra aba), `GET /v1/finance/titles?limit=10` 2.212 ms uma vez; `payments` 161–357 ms; lista Pagamentos 638 ms pelo ResourceTiming.
- Nenhum erro JS/CSP no console durante a janela observada.

## 6. Prints (nesta pasta)

- `01-desktop-caixa.png`
- `02-desktop-pagamentos.png`
- `03-desktop-detalhe-pagamento.png`
- `04-desktop-aprovacoes.png`
- `05-desktop-parcelas.png`
- `06-desktop-detalhe-titulo.png`
- `07-desktop-contas-a-pagar.png`
- `08-desktop-contas-a-receber.png`
- `09-estreito-375-pagamentos.png`
- `10-estreito-375-navegacao.png`
- `11-estreito-320-pagamentos.png`
- `12-estreito-320-navegacao.png`
- `13-desktop-foco-teclado-ajuda.png`
