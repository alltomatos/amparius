# ADR 0052 — shadcn/ui + Tailwind + preact/compat + TanStack no client web

- **Status:** proposta (aprovação é do Analista de Sistemas; nada de rebuild antes disso)
- **Data:** 2026-11-30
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

Componentes publicados pelo shadcn CLI são React (hooks, `forwardRef`, Context, `createPortal` em `Dialog`/`Popover`). `preact/compat` mapeia essa API para o runtime do Preact, preservando o ADR 0050 (runtime de ~3–4 KB vs ~40 KB do React). O risco não é teórico — `forwardRef`, portais e foco programático são justamente onde `preact/compat` tem gaps —, por isso a decisão fica condicionada ao spike.

### Material de design revisado (e o que ele é de fato)

- **Fonte visual única do client web:** `frontend-spec.md` §7.1 (tokens: `--color-brand-900` `#00274C`, `--color-brand-500` `#0073CF`, `--space-1..8`, `--radius-control` 8 px, `--focus-ring`, fonte do sistema) e §7.2 (componentes base e seus estados obrigatórios), mais `docs/design/ux-navegacao-modulos-client-web.md` (CW-01..CW-06, composição da navegação, regra de visibilidade por licença+papel, mobile, preferência top/sidebar).
- **`mockups/01..04` NÃO são referência visual do client web.** São telas de **loja** do cliente Rust/offline (`docs/design/MOCKUPS.md` §1): painel do dia, contrato offline, mapa do cemitério, contas a receber — densidade de balcão, barra lateral escura. `docs/design/mockups/index.html` é a galeria do **control plane**. Servem como referência de conteúdo e de paleta da marca, não de layout do client web.
- **O que se preserva sem reabrir:** `ModuleIconBar` (barra superior e sidebar) e `ModuleGrid` (home) com o **mesmo mapa módulo→ícone** em `web/staging/app/src/icons.js` (Financeiro, Funerário, Cadastros, Estoque, Configurações; Vendas não existe nesta fatia); `ModuleShell`+`TabBar` para abas internas; `TenantSwitcher`/`NavPreferenceToggle` com contrato e estados fechados; lazy-load por módulo.

## Decisão

1. **Ícones: `lucide-preact` padronizado em todo o client web.** Mesmo conjunto e mesmos nomes do `lucide-react` (que os exemplos do shadcn usam), sem puxar `react`/`react-dom` reais. `src/icons.js` deixa de desenhar SVG e passa a ser só o **mapa módulo→nome de ícone** (`financeiro→wallet`, `funerario→flower-2`, `cadastros→users`, `estoque→package`, `configuracoes→settings`); `ModuleIconBar` e `ModuleGrid` consomem esse mapa por um wrapper fino `<Icon name={...} />`. Não existe segundo conjunto de ícones.
2. **Tailwind CSS v4, CSS-first, sobre os tokens do Amparius.** Sem `tailwind.config`: `@import "tailwindcss"`, `tw-animate-css`, `@import "shadcn/tailwind.css"`, `@theme` com os tokens de §7.1 e as variáveis semânticas do shadcn (`--background`, `--primary`, `--muted-foreground`, `--radius`) apontando para eles. A paleta default do shadcn não substitui a da marca.
3. **shadcn/ui com componentes copiados localmente** em `src/components/ui/`; nunca pacote de runtime, nem Radix/MUI/AntD completo. A escolha entre base `base` e `radix` fica para o spike (depende de qual primitivo sobrevive sob `preact/compat` sem reescrever foco/portal) e é registrada aqui depois.
   - **`shadcn init` não tem template Preact/esbuild** (só `next`, `vite`, `start`, `react-router`, `laravel`, `astro`). O `components.json` é escrito à mão: `style`, `tailwind` v4, `aliases`, `iconLibrary: "lucide"`, e a resolução de `@/*` feita no esbuild.
   - **`tsx: false` (componentes em `.jsx`)**, decidido agora: o repositório não tem TypeScript (nenhum `tsconfig.json`, nenhum `tsc` no build/CI), então `tsx: true` exigiria loader do esbuild por extensão **e** um passo de type-check que não existe, sem ganho nesta fase. O CLI emite `.jsx`, que compila direto com o esbuild já usado. Reavaliar só se TypeScript entrar no projeto por outro ADR.
   - **`@/*` no esbuild:** o `alias` embutido do esbuild mapeia nome de pacote, não prefixo arbitrário (`@/components/ui/button`). Decidido: plugin `onResolve` de filtro `^@\//` em `build.mjs` resolvendo para `path.resolve("src", ...)`, espelhando os `aliases` do `components.json`. O spike roda exatamente esse plugin.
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
   `preact` sobe de `^10.24.3` para **`^10.27.2` ou superior** (peer do `lucide-preact`, e versão com `preact/compat/client` e `preact/test-utils`). Critério: `npm ls react react-dom` vazio no pacote.
5. **TanStack Table + TanStack Query**, mantendo os mesmos endpoints `/v1` (sem mudança de contrato): `DataTable` de domínio com paginação do servidor, `useQuery`/`useMutation` substituindo o fetch manual de `client-api.js`.
   - **Isolamento por tenant é requisito de correção, não de performance.** `QueryClient` é global por processo e o usuário troca de empresa **sem logout** (`TenantSwitcher` / `company-switch.js`). Regras obrigatórias:
     - `queryKey` sempre inclui `tenant_id` **e** `user_id`: `["finance","titles", tenantId, userId, filtros]`.
     - `await queryClient.cancelQueries()` **antes** de `queryClient.clear()`: `clear()` sozinho não cancela query em voo, e a resposta do tenant A que chega depois repopula o cache. Ordem obrigatória: cancelar, limpar, só então montar a tela nova.
     - Em `app.js`: instância **única** de `QueryClient`; `cancelQueries()` + `clear()` em `handleCompanyChanged` (app.js:86-91) **antes** de `setDataVersion`; o mesmo par em `handleLogout` (app.js:92-98). `company-switch.js` não muda.
     - Proibido persistir cache em `localStorage`/`IndexedDB` sem escopo de tenant; se persistir, a chave de storage inclui o tenant e o logout limpa.
     - Critério de aceite: teste de troca de tenant com **dois** casos — (a) sequencial, nenhuma query do tenant anterior na tela; (b) corrida, promise do tenant A resolvida **depois** da troca (Promise controlada), reafirmando que nada do A entra no cache nem na tela. Sem o caso (b) o teste passa verde sem `cancelQueries()`.
6. **Pipeline de build:** `build.mjs` passa a compilar Tailwind antes de hashear — o hash é do CSS **compilado**, não do fonte.
   - `@tailwindcss/cli` (devDependency; o projeto não tem pipeline PostCSS, então não se adiciona PostCSS só para isso): compila `src/styles.css` para arquivo intermediário **fora de `dist/`** (`node_modules/.cache/amparius-app/app.css`), `build.mjs` lê o buffer, calcula o hash de conteúdo, grava `dist/app-<hash>.css` e remove o intermediário explicitamente — `dist/` nunca tem CSS sem hash.
   - Contratos existentes preservados: glob `app-*.css`/`app-*.js` e a checagem do `index.html` em `deploy/staging/prepare-preview.sh` continuam válidos (nada muda lá neste ADR).
   - **Dependências de build (devDependencies):** `tailwindcss`, `@tailwindcss/cli`, `tw-animate-css` e o CLI `shadcn`. Só isso — o resto roda no navegador e vai para `dependencies`.
   - **Dependências de runtime (`dependencies`):** `lucide-preact`, `clsx`, `tailwind-merge`, `class-variance-authority`, `@tanstack/preact-table@9.3.1` e `@tanstack/preact-query@5.108.4` — `clsx`, `tailwind-merge` e `cva` são código de navegador (entram no bundle), então não podem ficar em `devDependencies`.
   - **`cn`:** helper escrito localmente em `src/lib/utils.js` sobre `clsx` + `tailwind-merge` (convenção do shadcn); **não** usar pacote npm chamado `cn` (nome curto, risco de name squat). Custo medido só do `tailwind-merge`: **8,6 KB gzip** (74,8 → 66,1 KB sem ele). Se um fluxo estourar o orçamento do item 7, a primeira alavanca é cortar `tailwind-merge` e usar só `clsx`, aceitando perda de merge de classe conflitante.
   - **Adapters TanStack (preferência fechada):** os adapters oficiais Preact existem e foram conferidos no npm — `@tanstack/preact-table@9.3.1` (peer `preact >=10`) e `@tanstack/preact-query@5.108.4` (peer `preact ^10`). São a **primeira escolha**; `@tanstack/react-table`/`react-query` via alias só como **fallback** se faltar recurso, validado no spike.
7. **Orçamento de bundle por fluxo, no carregamento inicial** (inclui CSS Tailwind compilado + runtime + TanStack): **login ≤ 20 KB gzip**, **home ≤ 25 KB gzip**, **Financeiro ≤ 120 KB gzip**. Baseline medido na pasta do Analista: base `preact/compat` + 5 ícones = 9,9 KB; componentes completos + TanStack + `cva`/`clsx`/`tailwind-merge` = 74,8 KB; CSS Tailwind compilado = 5,1 KB. Se o spike escolher base Base UI em vez de radix, **refazer a medição antes de comparar** com esses números. Estouro exige registro do que entrou e por quê, ou corte por code-split (o lazy-load por módulo já existe). O ADR 0050 decidiu Preact por tamanho; o rebuild não pode anular isso em silêncio.
8. **CSP estrita do `/app`** (`default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`). O que vale para o rebuild:
   - **Pode:** CSS compilado externo; `style={{...}}` (seta via CSSOM, não é atributo inline); portal (`createPortal`); `class`/`className` utilitário do Tailwind.
   - **Quebra:** `style="..."` como string em HTML; `<style>` injetado em runtime (CSS-in-JS); `eval`/`new Function`.
   - **`default-src 'none'` sem `font-src`** ⇒ só fonte do sistema (§7.1). **Não** adotar Geist/Inter/webfont sem antes adicionar `font-src 'self'`.
   - **`img-src 'self'` sem `data:`** ⇒ avatar/imagem em data URI não carrega; `Avatar` usa URL do servidor ou iniciais (`AvatarFallback`).
   - **`form-action 'none'`** ⇒ o formulário de login nunca pode submeter nativamente: `event.preventDefault()` e navegação por JS (o que já é o desenho de `login-controller.js`).
   - Critério de aceite: console **sem nenhuma** violação CSP em login, home e Financeiro.
9. **Testes de componente.** Os 20 testes atuais são lógica pura (`node --test`, sem DOM) e continuam onde estão. Componente de UI ganha harness próprio: **Vitest + `@testing-library/preact`** (jsdom), com, por primitivo migrado, 1 teste de render + 1 de teclado (Tab/Setas/Esc) + 1 de retorno de foco ao fechar. `node --test` segue para o que não é DOM.
10. **Sequência obrigatória, sem pular etapa:** este ADR → spike validado → revisão do Analista de Sistemas → só então o rebuild. Nada entra em `app.amparius.com`; tudo em hml.
11. **Três telas de referência em shadcn/Tailwind, produzidas no spike, não no app**, seguindo `frontend-spec.md` §7.1/§7.2: **login** (CW-01), **home de módulos** (`ModuleGrid`, CW-02) e **tabela do Financeiro** (TanStack Table + `ModuleIconBar` com `lucide-preact`). Elas viram o padrão que as demais telas seguem; sem elas o rebuild inventa padrão tela a tela.

## Alternativas rejeitadas

- **Manter os componentes custom atuais:** rejeitado pelo próprio Ronaldo — quer padronização via biblioteca reconhecida, não manutenção ad-hoc de cada `ModuleShell`/`TabBar`.
- **Reescrever em React real para usar shadcn sem camada de compatibilidade:** contradiz o ADR 0050 (runtime ~10x menor), que não é reaberto aqui.
- **`tsx: true` + loader do esbuild:** rejeitado nesta fase — carga de type-check inexistente, sem ganho (ver decisão 3).
- **Tailwind via PostCSS:** rejeitado — o projeto não tem pipeline PostCSS; o CLI resolve o mesmo passo com uma devDependency.
- **Manter SVG inline por módulo:** rejeitado — cada ícone novo exigiria desenho manual; `lucide-preact` cobre o conjunto e é o padrão dos exemplos shadcn.
- **Mantine/DaisyUI** (decisão anterior do time, substituída por este ADR em 30/11/2026): descartadas porque o pedido explícito é shadcn/ui + Tailwind.
- **Copiar frontend de outro ERP ou do allcode-go:** proibido por AGENTS.md e `frontend-spec.md` §2. Adaptar a *forma* dos componentes shadcn à API do Preact é permitido; copiar de concorrente não é.

## Consequências

- `ModuleIconBar`/`ModuleGrid` passam a renderizar `<Icon name={...} />` sobre `lucide-preact`; o mapa de `icons.js` é preservado como fonte única.
- `build.mjs` ganha: passo Tailwind, hash sobre o CSS compilado, plugin `@/*`, bloco completo de alias, `jsx: "automatic"` com `jsxImportSource: "preact"`.
- O CSS deixa de ser cópia byte-a-byte de `src/styles.css`: o fonte passa a ser entrada do Tailwind e o artefato é o CSS compilado.
- **Login:** o visual entregue anteriormente (**`7c098d8`**, mergeado no **PR #131** — merge commit `0dcf21a`) é **descartado** pela reescrita, por decisão explícita do Ronaldo. Registrado aqui para que a remoção do visual não seja lida como regressão não intencional. A lógica é reaproveitada, mas não está toda em `app/src`: `auth-session.js` e `auth-catalog.js` são **scripts clássicos globais de `web/staging/`**, carregados antes do bundle, com `src/session.js` como ponte; `src/login-controller.js` (este sim em `app/src`) também é reaproveitado.
- Toda tela com dado de servidor precisa de `queryKey` com tenant+user e, na troca de empresa e no logout, `cancelQueries()` seguido de `clear()` — vira item de revisão de PR, não só de teste.
- CSP: cada componente copiado é auditado por `style=` string, `<style>` injetado e data URI antes de entrar.
- Bundle: cada fluxo tem medição de gzip registrada contra seu teto (login 20 KB, home 25 KB, Financeiro 120 KB); estouro exige justificativa no ADR.
- Nenhuma mudança de contrato `/v1/*` (segue com Engenheiro Go / Segurança Go).
- **Pendência de git antes do rebuild:** `.gitattributes` cobre hoje `web/staging/app/src/*.css` e `*.js`, padrão **não recursivo** — não pega `src/components/ui/` nem arquivos `.jsx`. Antes de copiar o primeiro componente, o padrão precisa virar `web/staging/app/src/**/*.{js,jsx,css} text eol=lf`, senão o hash do CSS/JS volta a divergir entre Windows e VPS.

## Spike (próxima etapa, antes do rebuild)

Pasta descartável **fora do repositório** (como no ADR 0050); nenhum arquivo entra em `web/staging/app`. Roda o bloco de alias e o plugin `@/*` exatamente como irão para o `build.mjs`.

1. **Compatibilidade `preact/compat`:** `Dialog`, `Select`, `DropdownMenu`, `Popover`, `Tabs`, `Tooltip` — foco inicial, ciclo de Tab, Esc, setas, `createPortal`, `forwardRef`, retorno de foco ao fechar.
2. **Menu/sidebar de ícones:** `ModuleIconBar` nos dois modos já decididos (§6 e §8 de `ux-navegacao-modulos-client-web.md`: barra superior e sidebar) com o mapa de módulos atual e `lucide-preact`, provando que o padrão de navegação por ícones sobrevive — não um padrão paralelo.
3. **TanStack Table** com paginação equivalente a `/v1/finance/titles` (mesma fatia já consumida hoje), usando os adapters oficiais `@tanstack/preact-table`/`@tanstack/preact-query`, e **TanStack Query** com `queryKey` tenant+user.
4. **Isolamento por tenant:** teste de troca de tenant com **dois** casos — (a) sequencial e (b) corrida, com promise do tenant A resolvida **depois** da troca por Promise controlada — asserindo que nada do tenant A aparece na tela nem repopula o cache; `cancelQueries()` + `clear()` no caminho da troca, na ordem.
5. **Orçamento de bundle:** gzip do carregamento inicial medido **por fluxo** contra o teto próprio — login ≤ 20 KB, home ≤ 25 KB, Financeiro ≤ 120 KB.
6. **Harness de teste de componente:** Vitest + `@testing-library/preact` com, por primitivo, render + teclado + foco devolvido.
7. **CSP:** servir com o header real do `/app` e terminar com **console limpo** nos 3 fluxos (login, home, Financeiro) — nenhuma violação `style-src`/`script-src`/`img-src`.
8. **Três telas de referência** (decisão 11): login, home de módulos e tabela do Financeiro, em shadcn/Tailwind, com os tokens de §7.1.
9. **Relatório:** base escolhida (`base` vs `radix`), adapter TanStack escolhido, gzip medido por fluxo, gaps de `preact/compat` com workaround ou decisão de não migrar o componente, e as 3 telas.

Resultado do spike fecha a decisão 3 (base) e a decisão 6 (adapter TanStack) e é pré-requisito do rebuild.
