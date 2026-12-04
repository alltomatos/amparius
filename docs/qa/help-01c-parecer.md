# Parecer — HELP-01C (UI da ajuda contextual, control-plane + client web)

**Veredito: APROVADO.** Revisão por inspeção e execução direta (sem commit),
contra `docs/adr/0057-ajuda-contextual.md` §5 e
`docs/design/ajuda-contextual-ux.md`. Não corrigi código.

## Comandos que rodei e resultado

```
node scripts/help/build.mjs --check
→ HELP_OK: 30 páginas, índice 3734 bytes gzip, desktop validado pelo manifesto. (exit 0)

cd web/staging/app && npm test
→ node:test: 49/49 PASS · vitest: 136/136 PASS (14 arquivos) → total 185/185, 0 fail/skip
  (bate exatamente com o "185 testes" declarado)

cd web/staging/app && node build.mjs
→ Gate de bundle: OK
  app        29.8/30.0 KB   home-app 40.0/40.0 KB   ajuda 4.6/6.0 KB   financeiro 76.4/90.0 KB
  CSS compartilhado 8.8/11.0 KB
```

Não reproduzi os tempos "67 ms ERP / 52 ms painel" nem o smoke 401/200/304
contra serviço simulado — não há teste automatizado de latência no repo e
reproduzir exigiria subir o backend Go + Caddy; **declaro isso como não
verificado**.

## 1. Arquivos fora do escopo declarado (ponto de atenção 1)

- **`deploy/staging/Caddyfile`** (diff): adiciona `@help` (proxy
  `/v1/help/*` → `127.0.0.1:18080`, dentro do snippet `staging_api`
  compartilhado por `hml.amparius.com` e `manager.amparius.com`, linhas
  25-31); adiciona `@client_help_link` em `hml.amparius.com` (linhas
  203-207) que redireciona `/ajuda/:id` → `/#/help/:id` com `308`, só
  GET/HEAD, regex fechada `^/ajuda/([a-z0-9]+(?:-[a-z0-9]+)*)/?$` (sem
  wildcard, sem passar por arquivo em disco); e muda `connect-src 'none'` →
  `'self'` no CSP de `manager.amparius.com` (linha 250). **Justificada e
  segura**: o painel (`web/control-plane/app.js`) já fazia `fetch(apiBase +
  path)` para `/v1/companies`, `/v1/entitlements` etc. *antes* desta fatia
  (linha 75, não é código novo) — ou seja, o CSP `'none'` já estava
  desalinhado com o código existente; esta fatia corrige isso ao mesmo tempo
  que habilita o `fetch` novo de `/v1/help/*`. O valor é `'self'`, não um
  domínio externo nem `*` — permissão mínima necessária, consistente com o
  resto do arquivo (nenhum outro bloco usa `'unsafe-inline'` em `script-src`
  ou afrouxa `frame-ancestors`/`form-action`). Rota `/v1/help/*` continua
  exigindo `Authorization: Bearer` no backend Go (401 sem token, confirmado
  na revisão HELP-01B) — o Caddy só encaminha, não bypassa autenticação.
  Lista de arquivos estáticos de `@panel` ganha `screens.js`, `help.mjs`,
  `help.css` (linha 244) — nomes previsíveis, sem abrir diretório nem
  `/_dev`.
- **`deploy/staging/prepare-preview.sh`** (diff): copia
  `web/control-plane/screens.js`, `help.mjs`, `help.css` para o destino do
  manager (coerente com os novos imports do `app.js`), e adiciona `cp -R
  web/staging/app/dist/help-*` para dentro de `app/dist` do client web.
  Seguro: o padrão `dist/help-*` é o diretório com hash de conteúdo gerado
  pelo próprio `build.mjs` (`catalogDirectory`, ver abaixo); já cai sob a
  regra `@client_dist` existente (`path /dist/*`, Cache-Control imutável de
  1 ano, CSP já restrita) — não abre rota nova, não lista diretório, e as
  páginas de ajuda servidas ali já são conteúdo público do produto (ADR
  §6.5, sem PII/tenant).
- **`web/staging/app/budgets.json`**: acrescenta o fluxo `"ajuda"` (entry
  `src/help-panel.js`, teto 6000 B gzip). **O teto de `home-app` (40000 B)
  não foi alterado** — confirmado no diff (só uma entrada nova foi
  adicionada; a linha do `home-app` não aparece no `diff`) e na build real:
  `home-app 40.0/40.0 KB`, folga `0.0` — exatamente o valor já existente,
  sem inflar. A ajuda é code-split (import dinâmico) e não entra no bundle
  de `home-app` por desenho: `build.mjs` exclui explicitamente o chunk de
  `src/help-panel.js` do fechamento dinâmico do `home-app`
  (`build.mjs:183-186`, comentário "Ajuda só baixa após interação ou deep
  link, fora da abertura da home").
- **`scripts/help/build.mjs`**: único diff é tornar `readInputs` exportado
  (`export function readInputs()`). Sem mudança de comportamento/gates;
  reuso puro para o build do client web gerar o catálogo estático. Validado:
  `node scripts/help/build.mjs --check` continua `HELP_OK` com os mesmos 30
  páginas/3734 B.
- **`web/staging/app/build.mjs`**: chama `generate(readInputs())` para
  escrever páginas não-`retired` em `dist/help-<hash>/` (hash do conteúdo de
  `manifest.sha256`, via `contentHash`) e injeta `HELP_CATALOG_HASH` via
  esbuild `define`. Isso é o mecanismo que torna `staticPage()`
  (`src/help-panel.js:37-47`) capaz de buscar `/dist/help-<hash>/<id>.<locale>.json`
  sem depender de rede — correto e consistente com o cache imutável do
  Caddy (hash no nome = pode ter `max-age` de 1 ano sem ficar obsoleto).
- **`web/staging/app/src/Login.jsx`**: acrescenta o botão "?" no cabeçalho
  do cartão de login (`data-help="erp.login"`, `aria-label` via `t("help.open_button")`).
  Está dentro do escopo (botão de ajuda em tela, ADR §5) — só chamou atenção
  por não estar na lista de arquivos citada no brief original da fatia;
  revisei e é coerente com o padrão usado em todo o resto (mesmo atributo
  `data-help`, mesmo `aria-label`).

Nenhum dos arquivos fora do escopo declarado introduz risco novo; todos são
dependências diretas e necessárias da própria fatia HELP-01C.

## 2. Renderização do markdown: sem HTML cru, sem XSS

`web/control-plane/help.mjs:44-87` (`node`, `spans`, `renderBlocks`) constrói
a árvore DOM inteiramente via `document.createElement` +
`element.textContent` — **nunca** usa `innerHTML`, `insertAdjacentHTML` nem
interpola string em atributo. `spans()` (linha 51-57) só produz três formas
de nó para cada item: texto puro (`document.createTextNode`), `<strong>`/`<code>`
com `textContent`, ou um `<button>` (não um `<a href>`) para links internos,
cujo `href`/destino é validado contra `validId` (regex `^[a-z0-9]+(?:-[a-z0-9]+)*$`,
linha 1) antes de ser aceito — então não há como injetar `javascript:` nem
URL externa: o "link" nunca é um atributo de navegação, é um `onclick` que
chama `show(relatedId)` dentro do próprio catálogo.

Confirmado por teste adversarial real
(`tests/help-ui.test.jsx:34-38`): uma página com o texto literal `"<img>"`
é verificada como aparecendo **como texto visível** (`screen.findByText("<img>")`),
não como tag interpretada — prova direta de que não há execução de HTML cru.
Rodei a suíte: PASS.

## 3. Falha da ajuda não bloqueia a tela mãe; tenant/cache

`activateHelp`/`showHelp` (`src/help-panel.js:24-71`) e o `onclick` do botão
em `web/control-plane/app.js` (linhas 20-44) só abrem o diálogo de ajuda
*depois* de a tela principal já estar montada — nenhum dos dois pontos de
entrada bloqueia a renderização da tela mãe à espera do catálogo. Dentro do
diálogo, qualquer erro de rede é absorvido: `createHelpLoader` (`help.mjs:4-42`)
tem `try/catch` em volta do `fetch` e cai para `staticPage`/cache local;
`show()` em `openHelp` (`help.mjs:131`) encapsula `load(...)` com
`.catch(() => ({ status: "unavailable" }))`, renderizando a mensagem "A ajuda
está indisponível no momento." em vez de propagar excessão para a página.
Testado (`help.test.mjs:20-25`): `HELP_NOT_FOUND` e indisponibilidade sem
cópia local produzem `status` distintos (`missing` vs `unavailable`), ambos
tratados sem lançar.

**Tenant/cache (ADR 0052):** não há `queryKey` com `tenant_id`/`user_id` no
código de ajuda porque **não se aplica** — o conteúdo de ajuda é
explicitamente global do produto, sem `tenant_id`, igual para toda empresa
(ADR 0057 §6.5/§11, já confirmado na revisão do backend HELP-01B). O cache de
ajuda é um `Map` simples por `id+locale` (`help.mjs:5,8`) e, no lado do app,
um `WeakMap` por `ctx` (`src/help-panel.js:21,59-66`) — isolado por sessão,
não por rota React-Query, então não há risco de um conteúdo de ajuda de um
tenant aparecer para outro (o conteúdo é idêntico para todos; não há dado
sensível a vazar). Não encontrei nenhum ponto em que a ajuda leia ou grave em
uma `queryKey` de dados de negócio existente — não há como ela corromper o
cache tenant-scoped de outras features.

## 4. T1 sem botão; T2 com link preservando rota; aria-label; foco; F1

- **T1** (acesso normal): `HelpButton` (`src/help.js:5-14`) renderiza `"?"`
  com `class="context-help-trigger"` e `aria-label` de `t("help.open_button")`
  ou `t("help.open_modal")` (telas vs. modais, pela profundidade do
  `screenId`). Classe CSS garante alvo de toque ≥44×44px
  (`help.css:1-8`), atendendo ao mínimo de acessibilidade.
- **T2** (módulo bloqueado): `ModuleShell.js:49-54` — quando `!allowed`,
  renderiza o aviso **e** `h(HelpButton, { screen: "erp.entitlement.blocked" })`
  em vez de redirecionar. `HelpButton` detecta esse `screen` (comparação
  exata na linha 7 de `help.js`) e troca para
  `class="context-help-link"` com o texto `t("help.access")` ("Como obter
  acesso") em vez do `"?"`. **Rota preservada**, testado diretamente
  (`help-ui.test.jsx:7-14`): renderiza `ModuleShell` com `allowed={false}`,
  clica no botão "Como obter acesso", e verifica `location.href` **igual**
  antes/depois do clique — o botão não navega, só abre o diálogo de ajuda
  por cima, resolvendo para `entitlement-modulo-bloqueado` (linha 11,
  confirmado contra `src/screens.js`). PASS.
- **`aria-label` no botão só-ícone**: presente em todos os pontos de
  disparo — `help.js:11` (app), `app.js` linha do painel (`button.setAttribute("aria-label", ...)`),
  `Login.jsx` (`aria-label={t("help.open_button")}`). No estado T2 o botão
  tem texto visível próprio ("Como obter acesso"), então `aria-label` é
  deliberadamente `undefined` (`help.js:11`, ternário) — correto (rótulo
  visível já é acessível, duplicar `aria-label` idêntico seria redundante).
- **Foco gerenciado**: `openHelp` (`help.mjs:97,114-120`) foca o botão
  "Fechar" ao abrir (`close.autofocus = true`) e devolve foco ao elemento
  que disparou a ajuda ao fechar (`trigger.focus()` no evento `close`).
  Testado (`help-ui.test.jsx:39-41`): foco está no botão "Fechar" após
  carregar conteúdo, e volta ao `trigger` após `Escape`. PASS.
- **`F1`**: `activateHelp` (`src/help-panel.js:24-30`) escuta `keydown`,
  identifica o diálogo Radix aberto (ou `document`) e escolhe o primeiro
  `[data-help]` visível (`getClientRects().length`) dentro dele — não abre a
  ajuda errada quando um modal de negócio está em foco. Equivalente no
  painel (`app.js`, listener de `keydown` que escolhe o botão dentro da
  `<section>` focada ou o primeiro). Mesma lógica do `AC` do ADR.
- **Modal não perde formulário em edição**: a única mudança nos modais de
  negócio (`AccessAdmin.jsx`, `CashDialogs.jsx`) foi inserir o
  `<HelpButton>` ao lado do título, dentro de um `<div class="flex ...">` —
  nenhum campo de formulário existente foi tocado, e o `onOpenAutoFocus`
  novo em `AccessAdmin.jsx` (linhas 138-144) só troca o foco inicial para o
  primeiro campo não desabilitado, sem alterar estado/valores do form. O
  diálogo de ajuda é anexado como um `<dialog>` irmão dentro do próprio
  diálogo Radix aberto (`help.mjs:104`: `trigger.closest('[role="dialog"],
  dialog') || document.body`), então abrir/fechar a ajuda nunca desmonta o
  formulário de fundo.

## 5. Locales: chaves coerentes

Chaves novas (`help.open_button`, `help.open_modal`, `help.access`) estão
presentes e idênticas nos 3 arquivos de namespace `shell` que carregam texto
de app (`shell.pt-BR.json`, `pt-PT.json`, `es-419.json`) e, no namespace
`login` (que não tem modal nem T2), só `help.open_button` aparece nos 3
arquivos (`login.pt-BR.json`, `login.pt-PT.json`, `login.es-419.json`) —
coerente, já que a tela de login não tem modal nem fluxo de entitlement.

**Achado não bloqueante:** o brief fala em "4 idiomas", mas `src/i18n.js`
só declara 3 locales suportados (`pt-BR`, `pt-PT`, `es-419` —
`DEFAULT_LOCALE` + `locales` map). Não encontrei um 4º idioma em nenhum
arquivo novo ou existente. Não é uma falha de código (as 3 traduções reais
estão completas e coerentes); é só uma imprecisão no enunciado do brief —
sinalizando para o Líder confirmar se havia um 4º idioma planejado que não
foi entregue, ou se é só erro de contagem.

## 6. Rotas Caddy: sem exposição indevida; ajuda exige token

- Nenhuma rota nova expõe `/_dev` ou lista diretório: `@help` só casa
  `/v1/help/*` e encaminha ao backend (que já responde 401 sem token —
  confirmado na revisão HELP-01B, `TestHelpHTTP_Index/401_sem_token` e
  `TestHelpHTTP_GetByID/401_sem_token`, ambos PASS). `@client_help_link` só
  casa `^/ajuda/([a-z0-9]+(?:-[a-z0-9]+)*)/?$` — regex fechada com `$`, sem
  wildcard de diretório, e é um `redir` (não serve arquivo), então não
  revela nada do disco.
- `@client_dist` (hml) já cobria `/dist/*` antes desta fatia; o novo
  `dist/help-*` cai sob a mesma regra existente, sem novo bloco de rota.
- `@panel` (manager) lista arquivos exatos por nome (`screens.js`,
  `help.mjs`, `help.css`) — sem glob, sem diretório.
- Não encontrei nenhum handler que sirva `dist/` inteiro sem filtro, nem
  caminho que bata com `/_dev` em qualquer dos dois sites.

## Pendências

Nenhuma bloqueante.

1. **Não verificado**: os tempos "67 ms ERP / 52 ms painel" e o smoke
   401/200/304 contra serviço simulado — não há teste automatizado de
   latência no repo; reproduzir exigiria subir backend Go + Caddy, fora do
   alcance desta revisão de código estático. Recomendo que a Documentação ou
   o CI/CD registre esse número com o comando exato usado para medi-lo, para
   reprodutibilidade futura.
2. **Achado não bloqueante**: o brief menciona "4 idiomas", mas o app só
   suporta 3 (`pt-BR`, `pt-PT`, `es-419`) — confirmar com o Líder se é só
   imprecisão do enunciado.
3. **Achado não bloqueante**: `connect-src` de `manager.amparius.com` mudou
   de `'none'` para `'self'` — justificado (o painel já fazia `fetch`
   same-origin antes desta fatia; o CSP anterior já estava desalinhado com
   o código existente), mas vale uma segunda confirmação do Especialista
   CI/CD de que nenhum outro consumidor dependia do bloqueio total de
   `connect-src` nesse domínio.

Não verificado nesta revisão: execução real do Caddy/backend em ambiente de
staging (só inspecionei a configuração estaticamente e testei o contrato Go
localmente, já coberto pela revisão do HELP-01B).
