# ADR 0050 — Stack de frontend do client web (SaaS)

- **Status:** proposta
- **Data:** 2026-11-30
- **Escopo:** client web do SaaS (`app.amparius.com`), navegação por ícones de módulo + abas internas, troca de empresa sem logout, preferência de menu por usuário.
- **Fora de escopo:** control plane (`manager.amparius.com`, ver [ADR 0045](0045-frontend-architecture.md)) e cliente de loja/offline em Rust (ver [ADR 0036](0036-cliente-ui-nativa-egui-painel-dia.md) e [ADR 0046](0046-relay-cliente-http-rustls.md)). Offline não é requisito do client web: fica no client Rust.

## Contexto

O client web atual (`web/staging`) é HTML/CSS/JS puro, sem framework, consumindo o contrato `/v1` descrito em [frontend-spec.md](../design/frontend-spec.md). Login (`login.html`), sessão (`auth-session.js`, 239 linhas) e catálogo de autenticação (`auth-catalog.js`, 93 linhas) já existem e seguem AUTH-01D/AUTH-01D.2 (ver [ADR 0048](0048-auth-emissor-proprio-login.md)); `client-api.js` (512 linhas) concentra as chamadas HTTP. Ronaldo pediu a Opção A de navegação: página inicial com grade de ícones SVG por módulo, barra de ícones fixa no topo, página de módulo com abas internas, tela de Configurações para alternar entre menu de ícones no topo (padrão) e sidebar, preferência salva por usuário no servidor (tabela por tenant com RLS), módulos visíveis conforme licença e papel (ver [ADR 0007](0007-entitlement-licenca.md)), troca de empresa no canto direito sem logout, barra com rolagem horizontal no celular, visual no padrão Apple (iOS/macOS) com a paleta da logo Amparius.

A navegação por módulos e as abas foram desenhadas em paralelo com o Designer de Produto e não dependem da escolha de framework. No recorte combinado, o módulo Financeiro abre com as abas que já têm dado real no contrato (caixa/sessões, pagamentos, parcelas existentes) e mostra "Contas a pagar"/"Contas a receber" como "em breve" até existir contrato HTTP para elas; esse recorte de abas é usado na PoC abaixo exatamente como está.

A pergunta a responder é se um framework no client web melhora performance, padronização, reutilização de componentes, lazy load e cache de assets, ou se HTML/CSS/JS estruturado basta. O [ADR 0045](0045-frontend-architecture.md) já separa as superfícies, mas não escolhe framework para o SaaS; este ADR fecha essa lacuna sem reabrir as decisões de contrato, autenticação ou offline já tomadas (ADR 0001, 0007, 0024, 0036, 0045).

## Critérios de avaliação

Tamanho de bundle, code splitting/lazy load por módulo, cache de assets com hash, reutilização de componentes/design system, tabelas grandes com virtualização, acessibilidade (WCAG 2.2 AA, exigida pela spec), testabilidade, CSP estrito (sem `unsafe-inline`/`unsafe-eval`), hospedagem estática (Caddy ou Cloudflare Pages, sem servidor Node em produção), custo de migrar o login e as telas atuais do `web/staging`, e manutenção por equipe pequena (hoje sem frontend dedicado full-time).

## Alternativas avaliadas

| Opção | Bundle inicial (gzip, app completo estimado) | Code splitting | Reutilização/design system | Tabelas grandes | CSP estrito | Hospedagem estática | Custo de migração do atual | Curva para equipe pequena |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| HTML/CSS/JS puro estruturado (módulos ES, Web Components nativos para os poucos componentes repetidos) | menor possível (sem runtime) | manual, via `import()` por módulo | manual; sem binding declarativo, mais código por tela | precisa escrever virtualização à mão | mais fácil de manter 100% estrito (sem template engine) | trivial | **nenhum**: é o que já existe | alta no início de cada tela (mais HTML/DOM manual), baixa depois de pronto |
| Lit / Web Components | +5 a +8 KB de runtime | nativo via `import()`, bom isolamento por Shadow DOM | boa (componentes reutilizáveis entre telas e até com o control plane) | precisa de componente de virtualização próprio ou de terceiro | compatível com CSP estrito | trivial | médio: componentes novos, reaproveita CSS de token | média; API de classes é mais verbosa que JSX/templates |
| **Preact (+ preact/hooks, sem React)** | **~3 a ~4 KB de runtime** (medido nesta PoC: 6,05 KB gzip já incluindo a tela completa da PoC) | nativo via `import()` dinâmico por rota/módulo | boa; componentes funcionais, hooks, fácil padronizar `AppShell`, `TenantSwitcher`, `DataTable` | precisa de lib de virtualização (ex. implementação própria simples, pois lista de módulos é pequena; tabelas de domínio usam paginação do contrato, não virtualização pesada) | compatível, sem `eval`/inline por padrão | trivial (build estático com esbuild/vite) | médio: reescreve telas atuais como componentes, reaproveita CSS/tokens | baixa-média; API é quase idêntica a React, bem documentada |
| Svelte / SvelteKit | ~1 a 2 KB de runtime por página (compila para JS direto, sem VDOM) | nativo, inclusive SSR/SSG se usado SvelteKit | boa, mas SvelteKit traz roteador/servidor próprios que não são necessários aqui | mesma observação do Preact | compatível | SvelteKit exige ajuste para static-only; Svelte puro é trivial | médio-alto: sintaxe de template própria, menos gente na equipe já conhece | equipe pequena sem experiência prévia tem curva maior que Preact |
| React (+ React Router) | ~40 a ~45 KB de runtime (react + react-dom) | nativo via `React.lazy`/`import()` | ecossistema maior, mas peso de runtime não se justifica para esta escala | ecossistema maduro de virtualização | compatível, mas ecossistema tem mais libs com `eval`-like patterns a auditar | trivial | médio: mesma reescrita de telas, porém template mais familiar ao mercado | baixa para contratar, mas peso/complexidade desnecessários aqui |

Bundle "app completo estimado" para HTML/CSS/JS puro e Lit não foi medido nesta rodada (ver seção de PoC); os números de Preact e a ordem de grandeza de React são medidos/conhecidos e usados como referência proporcional.

## PoC mínima e descartável

Implementada fora do repositório (pasta temporária, descartada após a medição, nenhum arquivo entra no projeto) com exatamente a fatia pedida: barra de ícones fixa (Financeiro, Estoque, Vendas) + aba "Contas a pagar" do Financeiro com uma tabela simples.

- **Vanilla JS, bundle único minificado (esbuild):** 1.751 bytes brutos / **696 bytes gzip**.
- **Preact + hooks, mesma tela, bundle único minificado (esbuild, JSX):** 14.099 bytes brutos / **6.054 bytes gzip**.

Leitura: para uma única tela isolada, o runtime do Preact domina o custo (a diferença de ~5,3 KB gzip é o preço fixo do runtime, pago uma vez e cacheado por hash entre deploys). Esse custo fixo amortiza à medida que o número de telas/módulos cresce, porque cada tela adicional em Preact tende a pesar menos que o equivalente em DOM manual (binding declarativo, menos código repetido de `createElement`/listeners). Não foi medido tempo de carregamento em navegador real (sem ambiente de rede controlado disponível nesta rodada); a leitura de performance fica limitada a bundle size e é a lacuna registrada na seção de consequências.

## Decisão

Adotar **Preact (com `preact/hooks`, sem React e sem React Router)** como framework do client web (`app.amparius.com`), com build estático via `esbuild` ou `vite` gerando assets com hash de conteúdo para cache, servidos por Caddy ou Cloudflare Pages sem servidor Node em produção.

Razões:

- Runtime pequeno (3 a 4 KB gzip) frente a React (~40 KB), o que importa porque o client web precisa carregar rápido em conexões de loja/escritório variáveis e não tem orçamento de performance para um runtime grande.
- API quase idêntica a React (hooks, JSX, componentes funcionais), o que reduz a curva de aprendizado e facilita contratação futura sem pagar o peso do React.
- `import()` dinâmico nativo permite lazy load por módulo (Financeiro, Estoque, Vendas, Configurações), alinhado ao requisito de só carregar o que a licença/papel libera.
- Compatível com CSP estrito: sem `new Function`/`eval` no runtime, sem necessidade de `unsafe-inline`.
- Compatível com hospedagem 100% estática (Caddy ou Cloudflare Pages), sem introduzir servidor Node em produção.
- Migração incremental: as telas atuais do `web/staging` podem ser portadas tela por tela (ex.: primeiro a barra de ícones + Financeiro, depois as demais), sem big-bang.
- Padroniza os componentes do design system (`AppShell`, `TenantSwitcher`, `DataTable`, etc., já descritos em [frontend-spec.md](../design/frontend-spec.md) §7.2) como componentes Preact reutilizáveis entre as abas e módulos, em vez de recriação manual de DOM por tela.

## Alternativas rejeitadas

- **HTML/CSS/JS puro estruturado:** continua viável e tem o menor bundle possível, mas exige reimplementar manualmente, em DOM imperativo, cada binding de estado (módulo ativo, aba ativa, preferência de menu, troca de empresa) que um framework dá de forma declarativa; o custo de manutenção cresce com o número de telas, e a padronização de componentes do design system fica mais difícil de impor sem revisão manual constante. Rejeitado como stack principal, mas pode seguir sendo usado em páginas isoladas e estáticas (ex.: tela de erro, página pública) onde um componente dinâmico não é necessário.
- **Svelte/SvelteKit:** bundle por página competitivo ou menor que Preact, mas sintaxe de template própria (não é JavaScript/JSX padrão) aumenta a curva para uma equipe pequena sem experiência prévia na stack, e SvelteKit embute convenções de servidor/roteamento que precisariam ser desligadas para manter hospedagem puramente estática. Reavaliar se a equipe crescer com experiência prévia em Svelte.
- **React (+ React Router):** runtime cerca de 10x maior que Preact para o mesmo propósito, sem ganho funcional proporcional nesta escala (sem necessidade de Server Components, sem ecossistema de libs específicas de React que não tenham equivalente leve). Rejeitado para não pagar peso de bundle sem benefício correspondente.
- **Lit/Web Components:** interessante por produzir componentes que poderiam, em tese, ser reaproveitados entre o client web e o control plane via Shadow DOM, mas a API de classes é mais verbosa que hooks/JSX e o ganho de reuso entre control plane e client web não foi pedido nem está no escopo deste ADR; reavaliar somente se um ADR futuro decidir compartilhar componentes entre as duas superfícies.
- **Copiar frontend de outro ERP ou do allcode-go:** proibido por [AGENTS.md] e pela [frontend-spec.md] §2 (clean-room Amparius); nenhuma alternativa usou código externo como ponto de partida.

## Consequências

- O `web/staging` atual precisa ser portado incrementalmente para Preact; a primeira fatia recomendada é exatamente a navegação por ícones + Financeiro (a mesma da PoC), seguida das demais telas `CP-*`/`CL-*` do client web conforme a sequência de entrega da [frontend-spec.md](../design/frontend-spec.md) §14.
- **Custo de migrar o login (AUTH-01D):** `login.html` + `auth-session.js` (239 linhas) + `auth-catalog.js` (93 linhas) tratam somente sessão/token/catálogo de erro, sem DOM complexo nem roteamento; a migração é baixa — envolve só trocar o shell de renderização por um componente Preact fino em volta da mesma lógica de sessão, que é reaproveitada sem reescrita (`fetch`, armazenamento de token e catálogo de erros continuam JS puro, independente de framework). `client-api.js` (512 linhas) também é reaproveitável como está, por não depender de DOM.
- A preferência de navegação (ícones no topo vs. sidebar) exige nova tabela por tenant com RLS (ex. `ui_preference(tenant_id, user_id, nav_mode)`), a ser detalhada em um ADR ou migration específica antes da implementação — este ADR só fixa a stack, não a migration.
- A troca de empresa sem logout depende do contrato `GET /v1/context` e da revalidação de tenant/papel já definida na [frontend-spec.md](../design/frontend-spec.md) §6.1 e §9.2; não há mudança de contrato aqui.
- Build passa a depender de `esbuild` ou `vite` como dependência de build (não de runtime em produção); CI precisa gerar e publicar assets com hash de conteúdo.
- Medição de tempo de carregamento em navegador real (não só bundle size) fica pendente; antes de fechar a fatia 1 da navegação, medir LCP/TTI em um ambiente de rede representativo (ex. 3G rápido simulado) com o bundle real da fatia 1, não apenas a PoC descartável.
- A camada de componentes sobre este runtime (shadcn/ui + Tailwind + TanStack Table/Query, com `preact/compat`) é decidida no [ADR 0052](0052-shadcn-tailwind-preact-compat.md), que não reabre a escolha de Preact feita aqui.
- Esta decisão não altera ADR 0001 (stack geral), ADR 0024 (autenticação), ADR 0036/0046 (cliente Rust/offline) nem ADR 0045 (arquitetura das superfícies); é um refinamento específico de framework dentro do escopo "control plane web" já aberto por eles para a parte que é o client web do SaaS.

## Prova de conceito (evidência)

Código-fonte da PoC não foi commitado (descartável por definição, fora do repositório, em pasta temporária). Reprodução: implementar a mesma tela (barra de ícones Financeiro/Estoque/Vendas + abas do Financeiro) em vanilla JS e em Preact + `preact/hooks`, buildar cada um com `esbuild --bundle --minify`, medir o arquivo resultante e seu gzip.

- **Medição de bundle (2026-11-30):** vanilla 696 bytes gzip (tela com 1 aba); Preact 6.054 bytes gzip (runtime completo incluído, tela com 1 aba).
- **PoC rodando de fato (2026-11-30):** a versão Preact com as 5 abas do Financeiro (Caixa/sessões, Pagamentos, Parcelas habilitadas; Contas a pagar e Contas a receber marcadas "em breve" e desabilitadas) foi servida localmente em `http://127.0.0.1:8750` (`python -m http.server`) e aberta de fato em navegador controlado: a barra de ícones renderizou (`Financeiro`, `Estoque`, `Vendas`), o clique em "Financeiro" abriu as abas e a aba padrão ("Caixa/sessões") mostrou as duas linhas de dados simuladas (`Sessão #102 — Aberta — 08:02`, `Sessão #101 — Fechada — ontem 18:11`). Bundle final dessa versão com 5 abas: 14.620 bytes brutos (não medido o gzip desta variação específica; a ordem de grandeza do runtime Preact já está coberta pela medição de bundle acima).
- CSP: a PoC não usa `eval`, `new Function`, nem `<script>` inline — todo o JS está em `preact.min.js`, carregado por `<script src="...">`; compatível com uma CSP `script-src 'self'` sem `unsafe-inline`/`unsafe-eval`.
