# ADR 0052 — shadcn/ui + Tailwind + preact/compat + TanStack no client web

- **Status:** proposta — **aprovada para o spike e liberada para o rebuild após as correções P0 do parecer de 30/11/2026** (ver “Registro do parecer”). Continua **proposta**, sem commit, até o rebuild fechar.
- **Data:** 2026-11-30 (revisão 2, após parecer do Analista de Sistemas)
- **Escopo:** `web/staging/app` (client web do SaaS, `hml.amparius.com` hoje, `app.amparius.com` quando Ronaldo promover), reescrita completa dos componentes de UI, login incluso. Sucede o ADR 0050 (escolha de Preact) sem reabri-lo: Preact continua o runtime; este ADR decide a camada de componentes sobre ele.
- **Fora de escopo:** control plane (`manager.amparius.com`, ADR 0045), cliente Rust/offline (ADR 0036/0046), produção (`app.amparius.com`) — tudo fica em hml até Ronaldo decidir promover. Nenhuma mudança de contrato `/v1/*`.
- **Substitui:** a decisão anterior de adoção seletiva de shadcn (só telas novas), descartada em 30/11/2026 por instrução direta do Ronaldo.

## Contexto

O brief do Ronaldo (30/11/2026, via Líder Amparius) pede reescrita total do client web com **shadcn/ui + Tailwind CSS + preact/compat + TanStack Table/Query**, descartando os componentes atuais (`ModuleGrid.js`, `ModuleIconBar.js`, `ModuleShell.js`, `AppShell.js`, `TenantSwitcher.js`, `NavPreferenceToggle.js`, `TabBar.js`, login incluído). Três pontos entraram na sequência:

1. Estudar as skills/docs oficiais de shadcn/ui antes de implementar.
2. Revisar o material de design já fechado para não recriar padrões em paralelo — em particular o par `ModuleIconBar`/`ModuleGrid` (§9 de `ux-navegacao-modulos-client-web.md`), que compartilha o mesmo mapa módulo→ícone e o lazy-load por módulo do ADR 0050.
3. Este retrabalho: o parecer do Analista de Sistemas pediu registrar isolamento por tenant, orçamento de bundle, pipeline de build, aliases completos, ausência de template Preact no CLI, teste de componente, correção das referências factuais e a CSP concreta.

### O que as docs/skills oficiais de shadcn/ui estabelecem (ui.shadcn.com/docs e /docs/skills)

- **Não é biblioteca de componentes instalada via npm.** O CLI (`shadcn init`, `add`, `diff`, `info`) copia o **código-fonte** de cada componente para o projeto (ex.: `src/components/ui/dialog.jsx`), que passa a ser nosso. Isso é compatível com a regra de não depender de código opaco de terceiro.
- **`components.json`** é a config: framework, aliases de import, **base** (`base`, `radix` ou `aria`) e **icon library** (campo livre; `lucide-react` é o que os exemplos do site usam, não um default fixo).
- **Theming** por variáveis CSS (`:root`/`.dark`), documentado em `/docs/theming` e `/docs/components-json` — mapeia nos tokens de `frontend-spec.md` §7.1: alimentamos as variáveis do shadcn com os tokens Amparius, não o contrário.
- **Convenções de composição** que o rebuild segue: `asChild` (radix) ou `render` (base) para gatilho customizado; `Dialog`/`Sheet`/`Drawer` sempre com título (mesmo `sr-only`); `TabsTrigger` sempre dentro de `TabsList`; `SelectItem`/`DropdownMenuItem`/`CommandItem` sempre dentro do grupo; `ForwardRef` por componente; ícone dentro de `Button` com `data-icon`, sem classe de tamanho; espaçamento por `gap-*`, nunca `space-x/y-*`; `size-*` para dimensões iguais; `cn()` para classe condicional; cor semântica (`bg-primary`, `text-muted-foreground`), nunca `bg-blue-500`.
- **Variantes** por `cva` no próprio arquivo do componente, não por override de `className` na tela — é o que dá padronização entre telas.

### Por que preact/compat em vez de reescrever em React

Componentes publicados pelo shadcn CLI são React (hooks, `forwardRef`, Context, `createPortal` em `Dialog`/`Popover`). `preact/compat` mapeia essa API para o runtime do Preact, preservando o ADR 0050 (runtime de ~3–4 KB vs ~40 KB do React). O risco não é teórico — `forwardRef`, portais e foco programático são justamente onde `preact/compat` tem gaps —, por isso a decisão ficou condicionada ao spike; ele passou (11/11, console limpo) e o gap real (`forwardRef` no `Presence` do Radix) tem regra de correção na decisão 3.

### Material de design revisado (e o que ele é de fato)

- **Fonte visual única do client web:** `frontend-spec.md` §7.1 (tokens: `--color-brand-900` `#00274C`, `--color-brand-500` `#0073CF`, `--space-1..8`, `--radius-control` 8 px, `--focus-ring`, fonte do sistema) e §7.2 (componentes base e seus estados obrigatórios), mais `docs/design/ux-navegacao-modulos-client-web.md` (CW-01..CW-06, composição da navegação, regra de visibilidade por licença+papel, mobile, preferência top/sidebar).
- **`mockups/01..04` NÃO são referência visual do client web.** São telas de **loja** do cliente Rust/offline (`docs/design/MOCKUPS.md` §1): painel do dia, contrato offline, mapa do cemitério, contas a receber — densidade de balcão, barra lateral escura. `docs/design/mockups/index.html` é a galeria do **control plane**. Servem como referência de conteúdo e de paleta da marca, não de layout do client web.
- **O que se preserva sem reabrir:** `ModuleIconBar` (barra superior e sidebar) e `ModuleGrid` (home) com o **mesmo mapa módulo→ícone** em `web/staging/app/src/icons.js` (Financeiro, Funerário, Cadastros, Estoque, Configurações; Vendas não existe nesta fatia); `TenantSwitcher`/`NavPreferenceToggle` com contrato e estados fechados; lazy-load por módulo. **`ModuleShell`+`TabBar` são substituídos** por `AppShell`+`Tabs` do shadcn — registro da revisão 2 (decisão 1), não remoção silenciosa.

## Decisão

1. **Ícones: `lucide-preact` padronizado em todo o client web.** Mesmo conjunto e mesmos nomes do `lucide-react` (que os exemplos do shadcn usam), sem puxar `react`/`react-dom` reais. `src/icons.js` deixa de desenhar SVG e passa a ser só o **mapa módulo→nome de ícone** (`financeiro→wallet`, `funerario→flower-2`, `cadastros→users`, `estoque→package`, `configuracoes→settings`); `ModuleIconBar` e `ModuleGrid` consomem esse mapa por um wrapper fino `<Icon name={...} />`. Não existe segundo conjunto de ícones.
   - **Evidência do spike:** `src/icons.js` (mapa), `src/components/icon.jsx` (wrapper, imports nomeados de `lucide-preact@1.84.0`), `module-icon-bar.jsx` nos modos `top`/`sidebar` e `modules.js` (visibilidade); Estoque ausente porque não vem do servidor — não fica cinza. 4 botões na barra + 4 cards na home.
   - **Lacunas registradas (P2.1):** (a) a **preferência de navegação não foi testada** — `home.jsx:21/73` usa estado local, não exercita `GET`/`PUT /v1/users/me/ui-preference` nem erro; (b) `TabBar`/`ModuleShell` foram substituídos por `Tabs`/`AppShell` **sem registro explícito** neste ADR (registro feito aqui, revisão 2); (c) `ModuleIcon` cai em `"package"` para id desconhecido (`icon.jsx:42`), o que esconde módulo novo sem ícone.
   - **Exigências:** teste de **completude do mapa** (todo módulo devolvido por `visible-modules` existe em `icons.js` e em `ICONS`) falhando no `npm test`; manter **`aria-label`** nos controles só-ícone do `ModuleIconBar` (rótulo visível não substitui o nome acessível).
2. **Tailwind CSS v4, CSS-first, sobre os tokens do Amparius.** Sem `tailwind.config`: `@import "tailwindcss"`, `tw-animate-css`, `@import "shadcn/tailwind.css"`, `@theme` com os tokens de §7.1 e as variáveis semânticas do shadcn (`--background`, `--primary`, `--muted-foreground`, `--radius`) apontando para eles. A paleta default do shadcn não substitui a da marca.
   - **Correção factual (revisão 2): `shadcn/tailwind.css` EXISTE.** O pacote `shadcn@4.23.1` exporta `./tailwind.css` → `dist/tailwind.css` (16.340 B; conferido no `package.json` instalado do spike). A afirmação anterior (“não existe”) estava errada no `SPIKE.md` (§13, item 7) e no comentário de `build.mjs`; os dois foram corrigidos.
   - **Decisão: manter o import.** Compilado com Tailwind 4.3.5, `@import "tailwindcss"` + `@import "shadcn/tailwind.css"` dá **8.475 B gzip**. Ele cobre as variantes `data-open`/accordion e keyframes que os componentes copiados usam; remover economizaria ~1,4 KB e criaria divergência do `init` oficial. O teto do CSS compartilhado sobe para **≤ 11 KB** (decisão 7).
   - O CSS do spike hoje mede 9,2 KiB (~9,42 KB) sem o import; somado, o total fica ~10,8 KB — **dentro de 11 KB por ~0,2 KB**. Medição final no rebuild; se estourar, a alavanca é `tailwind-merge`, não o CSS.
3. **shadcn/ui com componentes copiados localmente** em `src/components/ui/`; nunca pacote de runtime, nem Radix/MUI/AntD completo. **Base decidida no spike: `radix`** (era “fica para o spike”).
   - **Evidência:** `@radix-ui/react-*` granular = **48.492 B gzip** × `@base-ui/react` 1.9.0 = **94.176 B gzip** nos mesmos 6 primitivos (`report/primitives.json`); matriz de compatibilidade toda radix com 11/11 testes e console limpo; `components.json` do shadcn 4.23.1 resolve por padrão para `bases/radix`. Base UI fica registrada como **fallback** se o Radix parar de ser mantido — não como opção paralela.
   - **`forwardRef` é regra do rebuild, não detalhe:** o registry v4 (React 19) passa `ref` como prop; sob Preact isso vira a instância interna e o `Presence` do Radix recebe o objeto errado (`getComputedStyle` → “not of type 'Element'”). Todo componente que possa receber `ref` por `asChild`/`Presence` é envolvido em `forwardRef` (no spike: Button, Input, DialogOverlay), com teste que prova o `ref` no DOM.
   - **`shadcn init` não tem template Preact/esbuild** (só `next`, `vite`, `start`, `react-router`, `laravel`, `astro`). O `components.json` é escrito à mão: `style`, `tailwind` v4, `aliases`, `iconLibrary: "lucide"`, e a resolução de `@/*` feita no esbuild.
   - **`tsx: false` (componentes em `.jsx`)**, decidido agora: o repositório não tem TypeScript (nenhum `tsconfig.json`, nenhum `tsc` no build/CI), então `tsx: true` exigiria loader do esbuild por extensão **e** um passo de type-check que não existe, sem ganho nesta fase. O CLI emite `.jsx`, que compila direto com o esbuild já usado. O `jsconfig.json` (com `paths` de `@/*` e `include: src/**/*`) existe **só** para o `shadcn add` não falhar com “Couldn't find tsconfig.json”; não liga type-check. Reavaliar TypeScript só se entrar por outro ADR.
   - **`@/*` NÃO é alias do esbuild.** O `alias` embutido mapeia **nome de pacote**, não prefixo arbitrário (`@/components/ui/button`); e `onResolve` que devolve caminho absoluto **não ganha extensão** — `path.resolve("src", …)` falha com “Cannot read file: …/tenant/query”. Decidido: plugin `onResolve` com filtro `^@\//` que resolve para `src/…` **testando extensões explicitamente** (`.js`, `.jsx`, `.mjs`, `.css`, `index.js`, `index.jsx`), espelhando os `aliases` do `components.json`. `components.json`, `jsconfig.json` e o plugin têm de resolver `@/*` para o mesmo arquivo (teste de guarda).
   - **Pós-`shadcn add` é obrigatório e automatizado** (o registry 4.23.1 entrega três desvios): `import { cn } from "cn"` → `@/lib/utils` (o pacote npm `cn` é proibido); barrel `radix-ui` (não tree-shakable; levava o login a 74,7 KB) → `@radix-ui/react-*` granular; import nomeado de `@radix-ui/react-tooltip` quebra `TooltipPrimitive.Provider` → namespace ou nomes específicos.
     - **Guard de imports (`check-ui-imports`):** varre `src/components/ui/**` e falha em `from "cn"`, `from "radix-ui"` e nas dependências proibidas; roda no `npm test`/CI. **Hoje não existe** — é P1.3.
     - **Normalizador genérico:** `normalize-shadcn.mjs` cobre só 10 nomes de arquivo (`GRANULAR`); componente novo (`sheet`, `command`, `sonner`, `sidebar`) mantém `radix-ui`. Exigido: derivar o pacote granular do próprio arquivo ou **falhar alto** (nunca sair 0 sem normalizar), `--check`, e teste de **idempotência** de `named-radix-imports.mjs` (rodar 2× sem diff).
     - **`npm run ui:add`** encadeia `shadcn add` → `normalize` → `named` → `check-ui-imports` → `build`; o passo não pode depender de memória humana. Lockfile em sincronia (`npm ci --dry-run` OK).
   - `jsx: "automatic"` + `jsxImportSource: "preact"` no esbuild, para componente copiado compilar sem `import React`; o `jsxFactory: "h"` atual só sobrevive onde o arquivo importa `h` explicitamente.
4. **preact/compat como camada de compatibilidade, com o bloco de alias completo** — um bloco parcial faz o `shadcn add` trazer `lucide-react`/`react` por tabela e quebrar o build:
   ```js
   alias: {
     react: "preact/compat",
     "react-dom": "preact/compat",
     "react/jsx-runtime": "preact/jsx-runtime",
     "react/jsx-dev-runtime": "preact/jsx-dev-runtime",
     "react-dom/client": "preact/compat/client",
     "react-dom/test-utils": "preact/test-utils",
     "lucide-react": "lucide-preact",
   }
   ```
   Além do bloco acima entra **um alias de CSP**: `react-style-singleton` → shim local no-op (`src/shims/react-style-singleton.js`), porque `react-remove-scroll-bar` injeta `<style>` em runtime em Dialog/Select (decisão 8). Só no build, não no Vitest.
   `preact` sobe de `^10.24.3` para **`^10.27.2` ou superior** (peer do `lucide-preact`, e versão com `preact/compat/client` e `preact/test-utils`); o spike rodou em 10.29.8. Critério: `npm ls react react-dom` vazio no pacote.
5. **TanStack Table + TanStack Query**, mantendo os mesmos endpoints `/v1` (sem mudança de contrato): `DataTable` de domínio com paginação do servidor, `useQuery`/`useMutation` substituindo o fetch manual de `client-api.js`.
   - **Isolamento por tenant é requisito de correção, não de performance.** `QueryClient` é global por processo e o usuário troca de empresa **sem logout** (`TenantSwitcher` / `company-switch.js`). Regras obrigatórias:
     - `queryKey` sempre inclui `tenant_id` **e** `user_id`: `["finance","titles", tenantId, userId, filtros]`.
     - **Correção factual (revisão 2):** no `@tanstack/query-core` **5.108.4**, `queryCache.clear()` → `remove()` → `query.destroy()` → `cancel({silent:true})` — **`clear()` já cancela a query em voo**. A frase anterior (“`clear()` sozinho não cancela”) estava errada e foi corrigida também em `SPIKE.md §8` e em `src/tenant/query.js:5-6`.
     - **O par continua obrigatório no código** (`await cancelQueries()` → `clear()`), como contrato explícito e defesa entre versões do TanStack — mas **não é o par que o teste detecta**. O **controle negativo que precisa falhar é remover o `clear()`** (sem limpar, `tenant-a` sobrevive no cache); remover só o `cancelQueries()` passa verde nesta versão.
     - Em `app.js`: instância **única** de `QueryClient`; `cancelQueries()` + `clear()` em `handleCompanyChanged` (`AuthenticatedApp.jsx:106-114`; a limpeza em si fica em `tenant/switch-company.js` e `tenant/query.js` `clearTenantCache`) **antes** de `setDataVersion`; o mesmo par em `handleLogout` (`AuthenticatedApp.jsx:115-123`, via `resetTenantSession`). `company-switch.js` não muda **na decisão de limpeza do cache de queries**: o `QueryClient` segue sendo limpo só pelo par acima. Atualização (commit 1b426dc, cartão QugfqMz2): o arquivo ganhou, de forma aditiva, `reset()` com contador de geração, que esvazia a lista de empresas do seletor (cache em memória, fora do TanStack) e descarta uma resposta de `loadCompanies` iniciada antes do reset; `AuthenticatedApp.jsx` chama `switcher.reset()` em `handleLogout`, para que logout de A e login de B na mesma aba, sem reload, não herdem empresas de A. A decisão deste ADR não muda.
     - Proibido persistir cache em `localStorage`/`IndexedDB` sem escopo de tenant; se persistir, a chave de storage inclui o tenant e o logout limpa.
     - **Critérios de aceite (4):** (a) **sequencial** — tela e cache sem `tenant-a`; (b) **corrida** — promise do tenant A resolvida **depois** da troca (Promise controlada), nada do A no cache nem na tela; (c) **controle negativo sem `clear`** — `tenant-a` permanece no cache, provando que o teste detecta o vazamento; (d) **spy da ordem** `cancelar` → `limpar` (comportamento não detecta a remoção do cancel). No spike, (a), (b) e (c) estão verdes em `tests/tenant-switch.test.jsx`; **(d) ainda não existe** e é exigido no rebuild.
     - **Fluxo real de troca (integração, não o token hardcoded do spike):** `session.switchCompany(companyId)` faz `POST /v1/auth/refresh` e troca o par de tokens (`company-switch.js`). Testar: **sucesso** → token novo usado nas queries seguintes, cache vazio, nenhum dado de A; **`COMPANY_NOT_ALLOWED`** → empresa **não** muda, cache **não** limpa, erro visível. Hoje o app **recarrega a página** no sucesso (`company-switch-ui.js`); o rebuild **remove o reload** — é comportamento novo, exige **teste E2E** (P1.4), não só unitário.
6. **Pipeline de build:** `build.mjs` passa a compilar Tailwind antes de hashear — o hash é do CSS **compilado**, não do fonte.
   - `@tailwindcss/cli` (devDependency; o projeto não tem pipeline PostCSS, então não se adiciona PostCSS só para isso): compila `src/styles.css` para arquivo intermediário **fora de `dist/`** (`node_modules/.cache/amparius-app/app.css`), `build.mjs` lê o buffer, calcula o hash de conteúdo, grava `dist/app-<hash>.css` e remove o intermediário explicitamente — `dist/` nunca tem CSS sem hash.
   - Contratos existentes **em revisão**: o glob `app-*.css`/`app-*.js` e a checagem do `index.html` em `deploy/staging/prepare-preview.sh` hoje assumem **uma** entrada (`app.js`/`app.css`). Com entradas por fluxo (`login.js`, `home.js`, `financeiro.js`), o script precisa aceitar as entradas/hashes novas — **P1.2 (CI/CD + Frontend)**, antes do deploy em hml. O ADR não altera o script por conta própria.
   - **Dependências de build (devDependencies):** `tailwindcss`, `@tailwindcss/cli`, `tw-animate-css`, `shadcn`, `esbuild`, `vite` (peer explícita do Vitest 5) e `vitest`/`@testing-library/*`/`jsdom`. Só isso — o resto roda no navegador e vai para `dependencies`.
   - **Dependências de runtime (`dependencies`):** `preact`, `lucide-preact`, `clsx`, `tailwind-merge`, `class-variance-authority`, `@tanstack/preact-table@9.3.1`, `@tanstack/preact-query@5.108.4` e os **`@radix-ui/react-*` granulares** efetivamente usados (`slot`, `label`, `dialog`, `select`, `dropdown-menu`, `popover`, `tabs`, `separator`; `tooltip` só se voltar ao escopo) — `clsx`, `tailwind-merge` e `cva` são código de navegador (entram no bundle), então não podem ficar em `devDependencies`.
   - **`cn`:** helper escrito localmente em `src/lib/utils.js` sobre `clsx` + `tailwind-merge` (convenção do shadcn); **não** usar pacote npm chamado `cn` (nome curto, risco de name squat). Custo medido só do `tailwind-merge`: **8,6 KB gzip** (74,8 → 66,1 KB sem ele). Se um fluxo estourar o orçamento do item 7, a primeira alavanca é cortar `tailwind-merge` e usar só `clsx`, aceitando perda de merge de classe conflitante.
   - **Adapters TanStack (preferência fechada):** os adapters oficiais Preact existem e foram conferidos no npm — `@tanstack/preact-table@9.3.1` (peer `preact >=10`) e `@tanstack/preact-query@5.108.4` (peer `preact ^10`). São a **primeira escolha**; `@tanstack/react-table`/`react-query` via alias só como **fallback** se faltar recurso, validado no spike.
7. **Orçamento de bundle por fluxo, no carregamento inicial** (inclui CSS Tailwind compilado + runtime + TanStack). **Unidade fixada: KB decimal = 1.000 bytes** (não KiB); todos os números deste ADR e do relatório usam essa unidade.
   - **Tetos:** **login ≤ 36 KB**, **home ≤ 40 KB** (elevado a **41 KB** na revisão 5, 09/12/2026; teto vigente em `web/staging/app/budgets.json`), **Financeiro ≤ 120 KB** e **CSS compartilhado ≤ 11 KB**.
   - **Fluxo `app` (publicado, 36 KB):** o teto que vale para o login publicado e o da entrada `src/app.js` somada ao chunk estatico de `AuthenticatedApp`, medido junto com o CSS. `login` continua como medicao de componente; `home-app` mede `app.js` + closure de `AuthenticatedApp` antes de somar o menu.
   - **Medido no spike (bytes gzip, `report/bundle.json`):** login **33.560 B (33,6 KB)**, home **37.235 B (37,2 KB)**, Financeiro **100.193 B (100,2 KB)**. Margens: **2,4 / 2,8 / 19,8 KB**. Os tetos anteriores (20/25/120) eram aritmeticamente impossíveis: piso do Tailwind (7,1 KB) + baseline Preact (~10 KB) já consomem ~17 KB, e o CSS é único/global.
   - **CSS:** 9,2 KiB (~9,42 KB) no spike sem o import do shadcn; com `shadcn/tailwind.css` (+1,4 KB) fica **~10,8 KB** contra teto **11 KB** — margem ~0,2 KB. Medir no rebuild; se estourar, cortar `tailwind-merge` (8,6 KB) antes de mexer no CSS.
   - **Forma da entrada (novo, não presumida).** O login foi medido em `src/entries/login.jsx`, sem `AppShell`. O app atual é **SPA de uma entrada** (`src/app.js`) com `AppShell`/`ModuleGrid` estáticos; se o rebuild mantiver isso, o login carrega o shell e pode estourar 36 KB. **Regra:** a medição vale na **entrada final**; se o login estourar, o shell autenticado sai por `import()` (chunk separado), e só então o teto é congelado. Isso é decisão **do rebuild, com a medição na mão** — o spike não presume SPA nem multi-página. Enquanto não medido, o teto do login é condicional e o `bundle.json` da entrada final é obrigatório (P1.5).
   - **Gate de bundle (exigido).** `build.mjs` **falha** (exit ≠ 0) quando um fluxo passa do próprio teto ou o CSS passa de 11 KB; não basta imprimir. Os tetos ficam num **único arquivo** (`budgets.json` ou equivalente em `web/staging/app`), lido pelo build e pelo CI. O gate roda no `npm run build` e no CI (P1.3).
   - Baseline do spike para comparação: `preact/compat` + 5 ícones = 9,9 KB; componentes completos + TanStack + `cva`/`clsx`/`tailwind-merge` = 74,8 KB; `tailwind-merge` sozinho = 8,6 KB; piso Tailwind = 7,1 KB. Se a base mudar (não é o caso: radix decidido), refazer a medição. Estouro exige registro do que entrou e por quê, ou code-split (o lazy-load por módulo já existe). O ADR 0050 decidiu Preact por tamanho; o rebuild não pode anular isso em silêncio.
8. **CSP estrita do `/app`.** Header final (com o hash do Select; ver abaixo): `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`. O que vale para o rebuild:
   - **Pode:** CSS compilado externo; `style={{...}}` (seta via CSSOM, não é atributo inline); portal (`createPortal`); `class`/`className` utilitário do Tailwind.
   - **Quebra:** `style="..."` como string em HTML; `<style>` injetado em runtime (CSS-in-JS); `eval`/`new Function`.
   - **`default-src 'none'` sem `font-src`** ⇒ só fonte do sistema (§7.1). **Não** adotar Geist/Inter/webfont sem antes adicionar `font-src 'self'`.
   - **`img-src 'self'` sem `data:`** ⇒ avatar/imagem em data URI não carrega; `Avatar` usa URL do servidor ou iniciais (`AvatarFallback`).
   - **`form-action 'none'`** ⇒ o formulário de login nunca pode submeter nativamente: `event.preventDefault()` e navegação por JS (o que já é o desenho de `login-controller.js`).
   - **Hash do Radix Select (conferido):** o `Select` injeta uma string `<style>` **estática** no Viewport (`[data-radix-select-viewport]{…scrollbar…}`); o SHA-256 da string exata é **`sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`** (mesmo em `harness/serve.mjs:17` e nos `csp-*.json`). Ela entra em `style-src` **sem `unsafe-inline`**. Se o Radix mudar o texto, a CSP bloqueia de novo — falha visível, não silenciosa.
   - **Shim + `scrollbar-gutter`:** `react-remove-scroll-bar` injeta `<style>` via `react-style-singleton` em Dialog/Select; o shim no-op (decisão 4) + `scrollbar-gutter: stable` no CSS global cobrem o scroll lock **sem salto de layout**. Validar **visualmente** no Chrome/Windows e no mobile (abrir/fechar Dialog e Select sem deslocar a página) — não só por teste jsdom.
   - **Nonce descartado:** `SelectContent` aceita `nonce`, mas o Caddy serve estático e não injeta nonce por request; adotá-lo seria mudança de infraestrutura sem ganho sobre o hash estático. Reavaliar só se o Caddy passar a ter handler dinâmico para o `/app`.
   - **Gap atual (P1.1, CI/CD + Frontend):** o Caddyfile de hml ainda tem **`style-src 'self'` puro** (`deploy/staging/Caddyfile`, rota `@client_dist`) e o CI **só valida a sintaxe** do Caddyfile (`.github/workflows/ci.yml:128-134`). Sem o hash no header, o Select do Financeiro **viola a CSP em hml** assim que o rebuild for publicado. Fechar com: (1) o **build calcula o hash da versão instalada** do Radix (não uma constante copiada); (2) o **CI falha** se o hash do build divergir do Caddyfile; (3) o **deploy atualiza o header de forma atômica** (nunca header pela metade); (4) **smoke pós-deploy** busca o header e abre **Select + Dialog com console limpo**. Dono: CI/CD + Frontend.
   - Critério de aceite: console **sem nenhuma** violação CSP em login, home e Financeiro, incluindo abrir Select e Dialog.
9. **Testes de componente.** Os 20 testes atuais são lógica pura (`node --test`, sem DOM) e continuam onde estão. Componente de UI ganha harness próprio: **Vitest + `@testing-library/preact`** (jsdom), com, por primitivo migrado, 1 teste de render + 1 de teclado (Tab/Setas/Esc) + 1 de retorno de foco ao fechar. `node --test` segue para o que não é DOM. Matriz do spike: Dialog, Select, DropdownMenu, Popover e Tabs **PASS** (11/11); 1 `forwardRef` prova o `ref` no DOM.
   - **Tooltip NÃO migra (decisão fechada).** Evidência de navegador: **Chrome 158.0.8127.37** (headless via CDP), `onOpenChange` dispara **`true` e `false` no mesmo tick**, por hover **e** por foco; `data-state` volta a `closed`. O PASS em jsdom é **falso positivo** (ordem de efeitos diferente) e não vale como evidência. Padrão: `title` nativo apenas como dica visual + `aria-describedby` + texto `sr-only`, sem tooltip caseiro; se alguma tela precisar, reavaliar com outro primitivo/estratégia.
   - **Acessibilidade (correção):** `title` **não é nome acessível**. Todo controle só-ícone precisa de **`aria-label`** ou rótulo visível; `aria-describedby` + `sr-only` é **ajuda**, não nome. Vale para os botões do `ModuleIconBar` (manter o `aria-label`) e para qualquer ícone clicável novo.
10. **Sequência obrigatória, sem pular etapa:** este ADR → spike validado → parecer do Analista (30/11/2026: **liberado para o rebuild após P0**) → **correções P0 deste ADR** → rebuild. Nada entra em `app.amparius.com`; tudo em hml.
11. **Três telas de referência em shadcn/Tailwind, produzidas no spike, não no app**, seguindo `frontend-spec.md` §7.1/§7.2: **login** (CW-01), **home de módulos** (`ModuleGrid`, CW-02) e **tabela do Financeiro** (TanStack Table + `ModuleIconBar` com `lucide-preact`). Elas viram o padrão que as demais telas seguem; sem elas o rebuild inventa padrão tela a tela. **Revisão do Designer de Produto contra §7.2 é P2.1** antes de virarem padrão definitivo.
12. **Governança, mockups e skills (registro da revisão 2).**
    - **Status:** o ADR continua **proposta**; nada é commitado enquanto o rebuild não fechar. A entrega desta revisão é o diff das linhas alteradas e a lista de pendências P1.
    - **Mockups revisados:** os `mockups/01..04` são telas de **loja** do cliente Rust/offline (painel do dia, contrato offline, mapa do cemitério, financeiro) e `docs/design/mockups/` é a galeria do **control plane** — **nenhum é do client web**. A exclusão feita no Contexto está correta: servem de referência de conteúdo/paleta, **não** de layout; não copiar a sidebar escura nem o rail de assistente. `docs/design/MOCKUPS.md` é a fonte.
    - **Skills do Engenheiro Frontend:** verificadas e habilitadas — `amparius-web-ui-shadcn`, `shadcn` e `preact-web-ui-changes`. A skill local foi alinhada aos números deste ADR: `@/*` como plugin `onResolve`, `@import "shadcn/tailwind.css"` existente, o par `cancelQueries` + `clear` com controle negativo sem `clear`, tetos 36/40/120 + CSS 11 e o contrato de `prepare-preview.sh` em revisão. A skill auto-aprendida `preact-web-ui-changes` é revisada antes de ser confiada.

## Alternativas rejeitadas

- **Manter os componentes custom atuais:** rejeitado pelo próprio Ronaldo — quer padronização via biblioteca reconhecida, não manutenção ad-hoc de cada `ModuleShell`/`TabBar`.
- **Reescrever em React real para usar shadcn sem camada de compatibilidade:** contradiz o ADR 0050 (runtime ~10x menor), que não é reaberto aqui.
- **`tsx: true` + loader do esbuild:** rejeitado nesta fase — carga de type-check inexistente, sem ganho (ver decisão 3).
- **Tailwind via PostCSS:** rejeitado — o projeto não tem pipeline PostCSS; o CLI resolve o mesmo passo com uma devDependency.
- **Manter SVG inline por módulo:** rejeitado — cada ícone novo exigiria desenho manual; `lucide-preact` cobre o conjunto e é o padrão dos exemplos shadcn.
- **Mantine/DaisyUI** (decisão anterior do time, substituída por este ADR em 30/11/2026): descartadas porque o pedido explícito é shadcn/ui + Tailwind.
- **Copiar frontend de outro ERP ou do allcode-go:** proibido por AGENTS.md e `frontend-spec.md` §2. Adaptar a *forma* dos componentes shadcn à API do Preact é permitido; copiar de concorrente não é.

## Consequências

- `ModuleIconBar`/`ModuleGrid` passam a renderizar `<Icon name={...} />` sobre `lucide-preact`; o mapa de `icons.js` é preservado como fonte única, com **teste de completude** (todo módulo visível tem ícone) e `aria-label` nos controles só-ícone.
- `build.mjs` ganha: passo Tailwind, hash sobre o CSS compilado, plugin `@/*` **com resolução de extensão**, bloco completo de alias + shim de `react-style-singleton`, `jsx: "automatic"` com `jsxImportSource: "preact"` e **gate de bundle** (exit ≠ 0 acima do teto de cada fluxo e do CSS).
- O CSS deixa de ser cópia byte-a-byte de `src/styles.css`: o fonte passa a ser entrada do Tailwind e o artefato é o CSS compilado, com o import de `shadcn/tailwind.css` mantido.
- **Login:** o visual entregue anteriormente (**`7c098d8`**, mergeado no **PR #131** — merge commit `0dcf21a`) é **descartado** pela reescrita, por decisão explícita do Ronaldo. Registrado aqui para que a remoção do visual não seja lida como regressão não intencional. A lógica é reaproveitada, mas não está toda em `app/src`: `auth-session.js` e `auth-catalog.js` são **scripts clássicos globais de `web/staging/`**, carregados antes do bundle, com `src/session.js` como ponte; `src/login-controller.js` (este sim em `app/src`) também é reaproveitado.
- Toda tela com dado de servidor precisa de `queryKey` com tenant+user e, na troca de empresa e no logout, `cancelQueries()` seguido de `clear()` — vira item de revisão de PR. O **teste que detecta vazamento é o controle negativo sem `clear`**, mais o spy da ordem e o E2E de `switchCompany`.
- CSP: cada componente copiado é auditado por `style=` string, `<style>` injetado e data URI antes de entrar; o header de hml precisa do hash do Select **e** de drift check no CI antes de publicar.
- Bundle: cada fluxo tem medição de gzip registrada contra seu teto (**KB decimal:** login 36, home 40, Financeiro 120; **CSS 11**); estouro **falha o build**, não só justifica no ADR.
- Nenhuma mudança de contrato `/v1/*` (segue com Engenheiro Go / Segurança Go).
- **Pendência de git antes do rebuild:** `.gitattributes` cobre hoje `web/staging/app/src/*.css` e `*.js`, padrão **não recursivo** — não pega `src/components/ui/` nem arquivos `.jsx`. Antes de copiar o primeiro componente, o padrão precisa virar `web/staging/app/src/**/*.{js,jsx,css} text eol=lf`, senão o hash do CSS/JS volta a divergir entre Windows e VPS. (P1.2.)

## Spike — resultado (executado em 30/11/2026, fora do repositório)

O spike está concluído em `D:\dev\amparius-spike` (`report/SPIKE.md` + `report/bundle.json`, `primitives.json`, `vitest.txt`, `csp-*.json`, `shots/*`); nenhum arquivo entrou em `web/staging/app`. Ele fechou a base (**radix**), os adapters TanStack (`@tanstack/preact-table@9.3.1`, `@tanstack/preact-query@5.108.4`), a decisão do Tooltip (não migrar) e o hash do Select. Os tetos da decisão 7 substituem os do spike.

O que o parecer de 30/11/2026 exige antes do rebuild está na tabela abaixo.

## Registro do parecer (30/11/2026) — 11 itens

| # | Item | Onde foi tratado |
|---|---|---|
| 1 | Unidade KB decimal; tetos 36/40/120 + CSS 11 | Decisão 7 (números reais 33.560 / 37.235 / 100.193 B) |
| 2 | Forma da entrada (SPA × multi-página); medir na entrada final; `import()` do shell se estourar | Decisão 7, “Forma da entrada” |
| 3 | Gate de bundle: build falha acima do teto e do CSS | Decisão 7, “Gate de bundle” |
| 4 | Tenant: `clear()` já cancela em 5.108.4; negativo é sem `clear`; spy da ordem; `switchCompany` sucesso/`COMPANY_NOT_ALLOWED`; reload removido exige E2E | Decisão 5 |
| 5 | CSP: hash conferido, gap Caddy/CI, drift, deploy atômico, smoke Select+Dialog, shim/`scrollbar-gutter` visual, nonce descartado | Decisão 8 |
| 6 | Tooltip: Chrome 158.0.8127.37, `onOpenChange` true→false no mesmo tick, PASS jsdom falso positivo; `title` não é nome acessível | Decisão 9 |
| 7 | `check-ui-imports`, normalizador genérico/falha alta, idempotência, `npm run ui:add` | Decisão 3 |
| 8 | `shadcn/tailwind.css` existe (16.340 B; 8.475 B gzip compilado); manter o import, CSS ≤ 11 KB | Decisão 2 |
| 9 | `@/*` não é alias: plugin `onResolve` com extensão | Decisão 3 |
| 10 | Ícones: preferência de navegação não testada, `TabBar`/`ModuleShell` sem registro, fallback `package`; teste de completude; `aria-label` | Decisão 1 |
| 11 | Governança: ADR segue proposta, sem commit; diff + pendências P1 | Cabeçalho e decisão 12 |

### Pendências P1 (antes do deploy em hml)

1. **CSP (P1.1):** build emite hash da versão instalada → Caddy de hml recebe → CI falha em drift → smoke pós-deploy com Select+Dialog e console limpo. Dono: CI/CD + Frontend.
2. **Contrato de build/deploy (P1.2):** `prepare-preview.sh` para entradas por fluxo/hash; `@client_root` no Caddy não serve `login.html`/`home.html`; `.gitattributes` recursivo. Dono: CI/CD + Frontend.
3. **Gates (P1.3):** build falha no estouro; `check-ui-imports` no `npm test`/CI; normalizador genérico/idempotente; `npm run ui:add`. Dono: Frontend.
4. **Tenant E2E (P1.4):** `switchCompany` sucesso e `COMPANY_NOT_ALLOWED`, sem reload, token novo. Dono: Frontend + QA.
5. **Entrada final (P1.5):** re-medir a entrada real; ajustar teto do login ou separar o shell por `import()`.

## Revisão 3 — rebuild, fatia 3 (home + menu), 01/12/2026

Fatia executada no worktree `D:\dev\amparius-web-shadcn` (branch `feat/client-web-shadcn`), sem commit e sem deploy. Fecha os P1.1/P1.2 do parecer e a lacuna P2.1 (a) da decisão 1.

### 1. Medição da home passou a ser a entrada publicada (P1.1)

- O fluxo `home` media `src/entries/home.js`, que **não é publicado**. O fluxo agora é **`home-app`**: `src/app.js` (entrada real) **mais** a closure estática do chunk que ela baixa por `import()` (`AuthenticatedApp`), medido na **saída de produção** (metafile do build que gera `dist/`). As entradas de medição `src/entries/home.js` e `src/entries/login.js` foram removidas; `financeiro` continua em `src/entries/financeiro.js` (é o pior caso de um módulo).
- O build falha se o fluxo com `includeDynamic` medir **um** arquivo só: se o shell voltar a ser estático em `app.js`, o gate não pode fingir folga.
- **`home-app` mede só JS** (`countCss: false`): o CSS é o mesmo arquivo que o login já baixou, é contado no fluxo `app` e tem teto próprio (`cssMaxGzipBytes`). Contá-lo de novo somaria o mesmo download duas vezes. O total de `app` continua incluindo CSS (é o carregamento inicial).
- **Medição (KB decimal, gzip):** antes do rebuild da home, `home-app` = **39,9 KB de JS** (46,3 KB com CSS). Depois = **34,2 KB de JS**; `app` 33,5 KB (teto 36); `financeiro` 35,7 KB (teto 120); CSS 6,8 KB (teto 11). O ganho veio de tirar o TanStack Query do shell (item 2).

### 2. QueryClient sob demanda (consequência da medição)

O shell autenticado não usa hook de query: só precisa **limpar** o cache na troca/logout. Criar o `QueryClient` no carregamento do shell custava ~9 KB gzip do `home-app`.

- `src/tenant/query.js` passa a expor `getQueryClient()` (instância única criada no primeiro uso), `peekQueryClient()` (sem criar) e `clearTenantCache(client?)`.
- `src/tenant/switch-company.js` importa `query.js` por **`import()` dinâmico** no momento da troca/logout — vira chunk separado (`query-*.js`), fora do `home-app`.
- `TenantSwitcher` não usa mais `useQueryClient`; recebe `client` opcional (teste/módulo). O `QueryClientProvider` sai do shell e passa a ser montado por quem consultar servidor (nenhum módulo usa query ainda; o Financeiro usa lista simples).
- A garantia da decisão 5 não muda: uma instância, `queryKey` com tenant+user, `cancelQueries()` antes de `clear()` na troca.

### 3. Corrida da troca de empresa (P1.2)

- `auth-session.js` `doRefresh` guarda o **alvo** da renovação em voo. Só reaproveita a promise para o **mesmo** `companyId`; para outro alvo espera a renovação terminar (o token rotaciona) e só então renova para o alvo pedido. Antes, a troca herdava o refresh preventivo sem `companyId` e "sucedia" com a empresa antiga.
- `company-switch.js` `switchTo` confere a **pós-condição**: `session.currentUser().companyId` tem de ser a empresa pedida; senão devolve `TENANT_MISMATCH` sem chamar `onSwitched`.
- `switchCompanyTenant` ganhou a segunda barreira (`currentCompanyId`) e não limpa cache nem ativa a empresa quando a sessão não trocou.
- Prova negativa: com o `auth-session.js`/`company-switch.js` do commit anterior, os testes novos falham (`calls 1 ≠ 2`; `ok:true` em vez de `TENANT_MISMATCH`).

### 4. Guarda de MFA (contrato v1)

O contrato `/v1/auth/login` v1 não tem campo de OTP. Com `status === "mfa"` a tela **não chama** `flow.submit`, desabilita o campo e o botão e mostra "Verificação em duas etapas ainda não habilitada". Nenhum payload de OTP é inventado; habilitar MFA exige contrato novo (Engenheiro Go).

### 5. Home, grade e barra de ícones em shadcn

- `Home` + `ModuleGrid` (Card/Button), `ModuleIconBar` (Button `ghost` + `Icon`), `AppShell` e `TenantSwitcher` em utilitários Tailwind. Um único mapa de ícones (`src/icons.js`); controle só-ícone sempre com `aria-label` e `title`.
- **Regra de rótulo fechada:** visível em ≥960 px e <600 px; em **600–959 px** só tooltip (texto `sr-only`), via `MODULE_LABEL_CLASS = "min-[600px]:max-[959px]:sr-only"`.
- Preferência de navegação real: `GET/PUT /v1/users/me/ui-preference` com estados `loading`/`saving`/`error` e retry; nada de `localStorage` como verdade (o fallback antigo foi removido). O componente vive no chunk de Configurações; o shell só lê (`src/tenant/ui-preference.js`).
- **Correção de defeito de componente:** os usos de `<Button class="...">`/`<Card class="...">` passavam `class`, que o componente não encaminha — os estilos de instância eram descartados (card da grade sem altura/flex, card do login sem largura/sombra). Todos passaram a usar `className`.
- Bloco legado de CSS reduzido ao que as telas de módulo e o login ainda usam; nenhuma classe `.cw-*` morta (teste `css-classes`).

### 6. Entrada congelada e guarda do normalizador

- Teste `entry-frozen` falha se `app.js` ou `Login.jsx` importarem shell/home/grade/TanStack estaticamente.
- `normalize-shadcn.mjs` passou a considerar **todo binding exportado** (`export function`, `export const`, `export { }`, inclusive arrow) na exigência de `forwardRef`; `tests/ui-ref-guard.test.mjs` cobre componente copiado novo; `npm run ui:add` roda `vitest` ao final.

### 7. Evidência

`npm run build` (gate verde, números acima) e `npm test` (37 testes `node --test` + 50 `vitest`) no worktree. Capturas da home em 1440/390 nos modos topo e sidebar, da faixa 800 px (rótulo só no tooltip) e do login em `evidence/fatia3/` da pasta do bot. `deploy/` não foi tocado.

## Revisão 4 — orçamento JS-only, cursor por escopo e fatia 5 (caixa), 01/12/2026

Fecha o parecer da fatia 5 (`aabe73c`): 1 P1 (cursor atravessando troca de empresa) e os P2 de foco, ARIA, EOL e texto de posse. **Substitui os tetos da decisão 7**; a unidade continua **KB decimal = 1.000 bytes** e gzip.

### 1. Métrica por fluxo passou a ser JS-only (decisão 7, revisada)

- **Motivo:** somar o CSS em cada fluxo contava o mesmo arquivo duas vezes e escondia qual dos dois estourou. `app` era 35,3 KB com o CSS; a folga real de JS era maior do que o relatório mostrava.
- **Regra nova:** cada fluxo é medido **só em JS gzip** (closure estática + `import()` conforme o fluxo); o CSS compartilhado é um arquivo único, medido **uma vez** em `cssMaxGzipBytes`.
- **Tetos:** **`app` = 30 KB**, **`home-app` = 40 KB**, **`financeiro` = 90 KB**, **CSS compartilhado = 11 KB**. Os antigos 36 KB (`app`) e 120 KB (`financeiro`) deixam de valer; `home-app` 40 KB e CSS 11 KB continuam.
- **Medição desta revisão (KB decimal, gzip):** `app` **27,2 / 30** (folga **2,8**), `home-app` **35,0 / 40** (folga **5,0**), `financeiro` **71,4 / 90** (folga **18,6**), CSS **8,1 / 11** (folga **2,9**). O financeiro subiu 0,2 KB em relação à medição do parecer (71,2) por causa da paginação escopada e do foco do passo de confirmação; a folga de 18,8 do parecer passa a 18,6.
- **Relatório:** `build.mjs` imprime uma linha por fluxo (`fluxo | JS | teto | folga`) e **uma linha única** para o CSS (`CSS compartilhado ... (folga ...)`). A coluna `total`, que somava o CSS de novo, foi removida; `dist/bundle-report.json` passa a ter `flows[].jsGzip/ceiling/margin` e um objeto `css` (`gzip`, `maxGzipBytes`, `margin`, `files`, `single`).
- **Gate novo:** o build **falha** se `dist/` tiver mais de um `.css` — um CSS de módulo escaparia dos dois tetos e passaria sem medição. `budgets.json` usa `maxJsGzipBytes`; fluxo sem teto válido também falha o build (configuração não pode gerar folga silenciosa).

### 2. P1 — cursor e página não atravessam a troca de empresa

- **Defeito:** `CashSessionsTable` e `TitlesTable` guardavam `pageIndex`/`cursors` em estado, e o módulo **não remonta** na troca de empresa. Na página 2+, a primeira requisição da empresa B saía com o **cursor da A** (o servidor filtra por tenant, mas a página vinha errada/vazia).
- **Correção:** a paginação virou um estado **escopado** (`tenantId|userId|filtros`) com escopo derivado: `scope` diferente ⇒ `pageIndex 0` e `cursors [null]` **na mesma renderização**, antes do `useQuery`. Não há requisição com cursor antigo nem por um frame — a alternativa "setState no render" podia disparar a busca antes do reset.
- **Defesa extra:** as duas tabelas são montadas com `key={companyId:userId}` pelos pais, então trocar empresa zera também qualquer outro estado local.
- `keepPreviousData` foi removido da tabela de títulos (era o único ponto que ainda mostrava linhas da empresa anterior enquanto a nova carregava); agora toda troca de escopo começa com esqueleto, como no caixa.
- **Teste:** as duas tabelas têm caso "troca de empresa na página 2": depois do `cancelQueries()`+`clear()` e do rerender com outro tenant, **todas** as chamadas novas têm `cursor === null`, `limit === 10`, a tela mostra "Página 1" e não há "Página 2".
- No query-core 5.108.4, o Analista observou um possível refetch residual da visão anterior sob a chave do tenant anterior. O comportamento foi aceito com a condição de limpar o cache antes de ativar a nova empresa.

### 3. P2 — foco, ARIA, EOL e texto de posse (fatia 5)

- **Foco no fechamento com diferença:** ao entrar no passo "Confirmar fechamento" o foco vai para o botão de confirmação; ao "Voltar", volta ao campo do valor contado. Coberto no teste de fechamento com diferença.
- **ARIA nos campos:** campos de valor/contado e motivo recebem `aria-invalid` e `aria-describedby` apontando para a mensagem (`cash-open-error`, `cash-movement-error`, `cash-close-error`) quando há erro de validação ou de domínio.
- **EOL:** `.gitattributes` passa a cobrir `web/staging/*.js` e `web/staging/*.test.mjs` (`text eol=lf`), além do que já cobria `web/staging/app/**`. Conferido com `git check-attr` e `git ls-files --eol`.
- **Texto de posse honesto:** a tela bloqueia movimentar/fechar sessão aberta por outro usuário **por convenção da tela**, e o texto diz isso — o servidor aceita qualquer usuário com `finance:write` e grava `closed_by`. A regra de verdade (impedir por quem não abriu) é **demanda de backend**, registrada no código para o Engenheiro Go; nada do backend mudou nesta fatia.

### 4. Evidência

`npm test` (40 subtestes `node --test` + 98 `vitest`), `node --test *.test.mjs` em `web/staging` (107) e `npm run build` com os tetos acima no worktree `D:\dev\amparius-web-shadcn`. `deploy/` e Caddyfile não foram tocados.

