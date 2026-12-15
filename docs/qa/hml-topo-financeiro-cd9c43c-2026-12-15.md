# Parecer de homologação em hml — topo do Financeiro compactado (web `cd9c43c` / `app-C2ECCMOK.js`)

Data: 15/12/2026 · Ambiente: https://hml.amparius.com · API `a8f4133` (conforme docs/operations §7.25) · web entry **`app-C2ECCMOK.js`** (16.033 B) e CSS **`app-7592d58e95d5.css`** (45.366 B) · ajuda índice **47** (37 páginas) · tenant FICTICIO (`01a2782f-17cf-7bb5-99db-783849f8d76c`), owner `testador.ficticio335@example.com` · Testador de Homologação (navegador real). Sem commit.
Prints: `docs/qa/evidencias/topo-financeiro-cd9c43c/` (13 PNGs). Evidências técnicas: `docs/qa/evidencias/topo-financeiro-cd9c43c/evidencias-tecnicas.md`.

## Veredito: APROVADO COM RESSALVAS

O ajuste do topo do Financeiro funciona: nas seis abas e nos detalhes o botão "?" agora fica na mesma linha das abas, a antiga linha vazia exclusiva do "?" acima dos filtros/ações desapareceu (conteúdo começa 16 px abaixo da navegação) e as ações continuam visíveis e operantes (Exportar CSV concluiu, Nova conta e Nova conta a receber abriram, Estornar baixa abriu o diálogo, filtros/abas funcionam). Ajuda contextual responde índice 47 em todas as abas; teclado alcança abas, "?" e ações com foco visível; console/CSP sem erros e nenhum 5xx/429 na janela. As ressalvas são baixas: **não consegui redimensionar o viewport real para 320–375 px** (a ferramenta manteve `innerWidth=1280`; validei por largura controlada do módulo e zoom de layout), e em **320 px** o filtro **Empresa** de Pagamentos tem 19 px de overflow horizontal (pré-existente do filtro, fora do topo novo; em 375 px passa). "Abrir caixa" está visível, porém desabilitado nesta conta por perfil somente leitura do financeiro (comportamento pré-existente).

## Achados de teste

1. **(baixo) Overflow horizontal de 19 px no filtro Empresa de Pagamentos em largura de 320 px.** Passos: autenticar como owner FICTICIO, abrir Financeiro > Pagamentos, aplicar largura controlada de 320 px ao módulo (a ferramenta não redimensiona o viewport real; ver item 2). Resultado esperado: nenhum overflow horizontal em 320–375 px. Obtido: `module.scrollWidth=339` vs `clientWidth=320`; o `<label>`/`<select>` "Empresa" mede **339 px** (UUID `01a2782f-17d1-7a2e-b32d-beba371ad176`), estourando 19 px; em **375 px** não ocorre (`moduleScrollW=375`). O cabeçalho/tabbar e o botão "?" **não** estouram (tablist 264 px em 320; 3 linhas). Tela/rota: `#/m/financeiro/pagamentos`. Impacto: em celular/tela muito estreita o filtro pode gerar rolagem horizontal; não bloqueia o ajuste do topo (o CSS alterado não mexe no filtro).
2. **(baixo) P3 em viewport real de 320–375 px não ficou provado pela ferramenta.** Passos: tentei `window.resizeTo(375,800)` e popup `width=375`; `innerWidth` permaneceu **1280** (apenas `outerWidth` mudou) e um novo carregamento via ferramenta ignorou viewport no parâmetro. Resultado esperado: viewport real 320–375 px. Obtido: checagem alternativa por largura controlada de `.cw-module` (320 e 375 px) e `body zoom=3,4133` (layout CSS ~371 px / módulo ~323 px), com prints do módulo/navegação; media queries do cabeçalho global (site) não foram exercitadas. O componente alterado (`.cw-finance-navigation`, sem media query) passou: abas quebram em 2/3 linhas sem estourar e "?" fica na 1ª linha à direita. Rota: `#/m/financeiro/*`. Impacto: validação em dispositivo real continua recomendada antes de declarar "pronto mobile"; não bloqueia a entrega.
3. **(informativo) "Abrir caixa" desabilitado nesta conta.** Passos: Financeiro > Caixa/sessões como `testador.ficticio335@example.com`. O botão está visível no mesmo lugar, com a mensagem pré-existente "Seu perfil tem acesso de leitura ao financeiro. Abrir caixa exige a permissão finance:write (owner, admin ou manager).". Não foi possível provar o clique de abertura com esta conta; não é regressão do layout (o botão continua renderizado; a conta não tem `finance:write` efetivo). As demais ações foram exercitadas: Exportar CSV, Nova conta, Nova conta a receber, Estornar baixa, filtros e links.
4. **(informativo) Performance de detalhe de título.** Passos: abrir título `SMOKE 270 FICTICIO 1` em Parcelas/Contas a receber. Obtido: `GET /titles/{id}` 891–929 ms, `settlements` 896–934 ms em paralelo e `GET /titles/{id}/installments` **2.617–3.960 ms** na 1ª carga; `GET /finance/titles?limit=10` 2.212 ms uma vez. A lista Pagamentos (100k) levou **638 ms** (98.816 B) sem 429; export CSV real concluiu em **23,5 s** nesta janela. Sem relação com o topo; registrar para o follow-up de performance/#334 se aplicável.

## Provado (com evidência)

| # | Item | Resultado |
|---|---|---|
| 1 | Assets servidos | `index.html` carrega `./dist/app-C2ECCMOK.js` e `./dist/app-7592d58e95d5.css`; ambos **200**; tamanhos **16.033 B** e **45.366 B**; SHA-256 **`2f20cb80…f3e60`** e **`7592d58e…2991f`** idênticos aos do registro de publicação §7.25. CSP de `/` restritivo presente. |
| 1 | Ajuda índice 47 | Em todas as 6 abas, clique em "?" fez `/v1/help/<guia>?locale=pt-BR` **200/304** com **`x-help-index-version: 47`**; painéis abriram com os guias corretos (versões 1/5/8/7/8/3). Enter no "?" abriu e Esc fechou restaurando foco e URL. |
| 2 | Topo em todas as abas (desktop 1280) | Em Caixa/sessões, Pagamentos, Aprovações, Parcelas, Contas a pagar e Contas a receber: `.cw-finance-navigation` y=94..138 h=44; tablist e "?" ambos em `top=94` (`sameRow=true`); "?" é irmão da tablist (`helpParentIsTablistParent=true`) e não está mais dentro de `.cw-module-content`; conteúdo inicia em **y=154** = nav.bottom+**16 px** (antiga linha vazia removida). `docScrollW <= docClientW` sem overflow horizontal. Prints 01, 02, 04, 05, 07, 08. |
| 2 | Detalhes (telas) | Detalhe do pagamento: mesmo topo (`sameRow=true`, gap 16), "Voltar para pagamentos" e "Estornar baixa" visíveis; diálogo de estorno abriu e Esc fechou (print 03). Detalhe de título (via Parcelas e via Contas a receber): mesmo topo, conteúdo em y=154, tabelas com rolagem horizontal interna, sem overflow da página (print 06). |
| 2 | Ações visíveis/utilizáveis | Caixa: "Abrir caixa" visível (desabilitado por permissão pré-existente); filtros "Todas/Abertas/Fechadas" e paginação visíveis. Pagamentos: "Aplicar filtros", "Carregar mais" e **"Exportar CSV"** habilitado; clique disparou `aria-busy=true` e terminou em **"CSV recebido…"** (23.523 ms), data-base 15/12/2026, sem reload. Aprovações: filtros visíveis; vazio "Nenhum pedido pendente.". Parcelas: links abriram detalhe; paginação. Contas a pagar: **"Nova conta"** abriu modal, Esc fechou. Contas a receber: **"Nova conta a receber"** abriu modal, Esc fechou; linhas abriram detalhe. |
| 3 | Teclado/foco | Com foco na 1ª aba, Tab percorreu todas as abas → **"?"** → "Nova conta a receber" → filtros/linhas. Foco visível: outline `solid 2px rgb(0, 115, 207)` em abas/"?"/selects/inputs e anel de foco nos botões (print 13). Enter no "?" abriu ajuda; Esc fechou e devolveu o foco ao "?". |
| 3 | P3 largura estreita (método controlado) | Em **375 px** de módulo: 0 overflow de nav/tablist/módulo em todas as abas; abas em 2 linhas; "?" na 1ª linha à direita dentro da nav; todas as ações dentro do módulo (prints 09, 10). Em **320 px**: idem para nav/tablist (3 linhas; tablist 264 px; 0 overflow), ações dentro; exceção é o filtro Empresa de Pagamentos (achado 1). Detalhes em 320/375 sem overflow do módulo (prints 11, 12). `zoom` de layout (body ~371 px) também manteve nav/tablist sem overflow. |
| 4 | Console/CSP/5xx | Janela instrumentada da 2ª aba: `errors=[]`, `csp=[]`, `console=[]`; 24 chamadas `/v1/`: **23×200 + 1×304** (cache de ajuda); **0 4xx/5xx/429**. Prints e evidências sem erros JS/CSP. |

## O que falta para o módulo ficar pronto

- **Observado — filtro Empresa em 320 px (baixo; não bloqueante para o topo):** o `<select>`/label Empresa (339 px) estoura 19 px o módulo Pagamentos em 320 px; ajustar largura/min-width ou `max-width:100%` no filtro (fora do commit atual). Em 375 px está ok.
- **Observado — viewport real 320–375 px (baixo; ressalva P3):** a checagem foi por largura controlada/zoom, não em viewport real; validar em celular/DevTools responsivo (o componente novo não usa media query e passou no teste controlado). Bloqueante apenas para considerar P3 "fechado em dispositivo real"; não para o ajuste visual entregue.
- **Observado — "Abrir caixa" nesta conta (informativo):** botão desabilitado por perfil somente leitura; para provar a ação de abertura com `finance:write` seria preciso uma conta com essa permissão (não é regressão do layout). Não bloqueante para o ajuste.
- **Observado — tempo do detalhe de título (baixo, pré-existente):** `installments` 2,6–4,0 s na primeira carga e `titles?limit=10` 2,2 s uma vez; lista Pagamentos 0,64 s e export 23,5 s. Hipótese: consulta/índice ou cache sob base de 100k pagamentos; seguir no #334 se confirmado. Não bloqueante para o topo.
- **Hipótese — media queries do cabeçalho global em viewport real:** não exercitadas; podem exigir revisão separada em 320–375 px se o requisito incluir o cabeçalho do site inteiro (o ajuste `cd9c43c` alterou só o topo do Financeiro).

## Correlação entre módulos

- **Navegação compartilhada do Financeiro (provado):** o topo compacto é o mesmo componente em Caixa, Pagamentos, Aprovações, Parcelas, Contas a pagar e Contas a receber e permanece ao abrir detalhe de pagamento e de título; a seleção de aba e o conteúdo carregam normalmente.
- **Ajuda contextual (provado):** o "?" agora na linha das abas abriu o guia certo em todas as 6 abas (índice 47), sem trocar a aba ativa; Enter/Esc preservam URL/foco.
- **Ações e permissões (provado parcialmente):** Exportar CSV, modais de nova conta (pagar/receber) e diálogo de estorno continuam acionáveis; o botão "Abrir caixa" permanece visível e desabilitado pela regra `finance:write` já existente. Nenhum dado financeiro foi criado/alterado neste teste (apenas leitura e download de CSV; nenhum modal foi salvo).
- **Correlações sem mudança:** dados de Pagamentos/Títulos e respostas da API seguem as mesmas (não houve alteração de backend); `/v1/finance/payments` 200 e export 200; nenhuma correlação quebrada observada.

## Gaps e atualizações de documentação

- **`docs/operations/hml-caixa-publicacao.md` §7.25** registra a publicação web `cd9c43c`, hashes dos assets, `C2ECCMOK` / `7592d58e95d5`, índice 47 e "Não provado: comportamento visual em 320–375px e teclado (ressalva P3), console/CSP e homologação da UI". **Confere** com o servido (hashes idênticos); após este parecer, teclado/console/CSP estão provados e P3 ficou provado por largura controlada, com viewport real ainda pendente — a Documentação pode atualizar a nota "Não provado" quando o Líder mandar (baixo, editorial).
- **Guias do usuário:** não encontrei texto de guia que descreva a posição do botão "?" ou a linha vazia removida (`grep` em `docs/userguide`); nenhum ajuste de rótulo/passo necessário para este commit. O guia de Pagamentos continua v5 (índice 47), sem mudança de comportamento.
- **Sem gap de publicação:** web servido coincide com o registro; API segue `a8f4133` (não reexposta ao browser; consulta à nota §7.25).

## Não testado ou não provado

- **Viewport real 320–375 px:** a ferramenta não redimensiona o viewport (`innerWidth` fixo em 1280; `window.resizeTo`/popup só alteraram `outerWidth`); a validação foi por largura controlada do módulo e `zoom` de layout. Media queries do cabeçalho global e comportamento em um celular real **não provados**.
- **Abrir caixa com `finance:write`:** botão desabilitado nesta conta (perfil somente leitura); não cliquei (não faria sentido) nem testei com outro usuário; abertura de caixa não provada nesta rodada.
- **Jornada completa só teclado/leitor de tela:** testei ordem Tab das abas→"?"→ações, foco visível, Enter/Esc no "?" e foco em controles; não percorri Shift+Tab, todos os filtros/linhas, modais completos nem leitor de tela.
- **Estados de erro 401/403/503/rede da tela:** não repetidos nesta rodada (o commit não alterou lógica de dados/erros; cobertura anterior #269/#284/#335 permanece).
- **Navegadores diferentes (Firefox/Safari/Edge real), zoom de usuário e impressão:** não testados.
- **429/5xx reais:** nenhum observado na janela; não provoquei carga/concorrência.
- **Auditoria/logs/métricas do servidor:** não acessados; a homologação é de UI/navegador.

## Dados criados em hml

- Nenhum registro financeiro ou usuário novo criado/alterado. Apenas consultas/leituras, aberturas de modais fechadas com Esc e um clique real em "Exportar CSV" (download de ~35,5 MB para o diretório de downloads do navegador) com a conta owner FICTICIO. Prints em `docs/qa/evidencias/topo-financeiro-cd9c43c/`.

## NEEDS INPUT

- **Validar P3 em viewport real 320–375 px:** se for requisito fechar o P3 como "dispositivo real", é preciso uma rodada com viewport redimensionável (ou desbloquear o redimensionamento na ferramenta); default: aceitar a evidência por largura controlada/zoom (componente novo sem media query) e registrar a pendência no P3.
- **Filtro Empresa em 320 px:** decidir se corrige agora (baixo, fora do commit `cd9c43c`) ou registra no backlog mobile; default: tratar como achado baixo separado do topo.
- **"Abrir caixa" desabilitado na conta owner FICTICIO:** confirmar se é esperado que essa conta seja somente leitura no financeiro; se precisarem da ação exercitada, fornecer/indicar conta com `finance:write`.
