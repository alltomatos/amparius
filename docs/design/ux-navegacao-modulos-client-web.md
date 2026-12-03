# UX — Navegação por módulos do client web (Preact)

- **Status:** implementado e publicado em hml em 30/11/2026; a raiz do subdomínio passou a servir o client web (ADR 0051) e, em 01/12/2026, login/home/shell/Financeiro foram reconstruídos com shadcn/ui + Tailwind v4 (ADR 0052, commit `01ce119`). As regras de navegação e visibilidade deste desenho continuam valendo; o rebuild trocou o visual para shadcn/Tailwind, e `AppShell` envolve a navegação. `ModuleShell` (carga lazy) e `TabBar` (abas do Financeiro) continuam em uso nesta fatia.
- **Escopo:** `web/staging` / `app.amparius.com`, navegação por ícones de módulo substituindo sidebar, ADR 0050.
- **Fora de escopo:** offline/contingência (fica no client Rust, ADR 0036/0046), control plane (ADR 0045/0046 cobrem `manager.amparius.com`), contrato HTTP novo (usa `/v1/context`, `/v1/companies` já existentes; preferência de menu precisa de endpoint/migration novos, listados em "Dependências").
- **Requisitos fechados com Ronaldo (não reabertos aqui):** os 10 itens do brief — grade de ícones na home, módulo com abas internas, barra fixa no topo, opção de sidebar em Configurações, preferência salva no servidor por usuário/tenant com RLS, módulos ocultos por licença+acesso, troca de empresa à direita sem logout, barra rolável no mobile com rótulo, ícones SVG com paleta da logo em linguagem Apple-like, login redesenhado no mesmo padrão.

> **Nota de terminologia (ADR 0056):** neste documento, "papel" significa a
> **permissão efetiva** do usuário — a soma dos grupos de acesso, restrita à
> empresa do contexto. A regra de visibilidade não mudou: módulo só aparece com
> licença ativa e permissão de leitura; o que mudou é a fonte da permissão.

IDs de tela novos: prefixo **`CW-`** (client web), para não colidir com `CP-*` (control plane) nem `CL-*` (cliente Rust/offline, que são outra superfície segundo ADR 0050 §escopo).

## 1. Paleta e linguagem visual

Reaproveita os tokens já definidos em `frontend-spec.md` §7.1 (não cria tokens novos):

| Token | Valor | Uso na navegação |
| --- | --- | --- |
| `--color-brand-900` | `#00274C` | texto de ícone ativo, barra inferior do ícone selecionado |
| `--color-brand-500` | `#0073CF` | destaque de seleção, foco, badge "em breve" neutro |
| `--color-surface` | branco / cinza-azulado escuro | fundo da barra superior e dos cards de módulo |
| `--color-border` | token existente | divisor entre barra superior e conteúdo |
| `--radius-control` | 8 px | cantos de ícones e cards (iOS/macOS usa raio maior nos cards: 14 px, documentado como exceção abaixo) |
| `--focus-ring` | 2 px + offset 2 px | todo ícone/aba focável |

**Exceção de raio documentada:** cards de módulo na grade inicial e os botões da barra superior usam `border-radius: 14px` (não os 8px padrão de controle), para o acabamento "squircle" Apple-like; isso é tratado como variante de superfície (`--radius-surface-apple: 14px`), não substitui `--radius-control` nos demais controles (inputs, botões de formulário).

**Linguagem Apple-like, concretamente:**
- Sem bordas duras entre seções; separação por espaçamento (`--space-4`/`--space-6`) e sombra suave (`0 1px 2px rgba(0,0,0,.06)`), nunca linha preta de 1px sólida.
- Ícones de módulo: *outline* monocromático em repouso (cor `--color-text` secundária), preenchido em `--color-brand-500` quando ativo/selecionado — mesmo padrão de tab bar iOS.
- Transições de 150–200ms em troca de aba/módulo (`opacity`+`translateY(4px)`), nunca instantâneas nem acima de 250ms.
- Tipografia: peso 600 para título de módulo/aba ativa, 400 para inativa; sem versalete.

## 2. Mapa de telas

| ID | Rota | Tela | Objetivo |
| --- | --- | --- | --- |
| CW-01 | `/` | Login | Autenticar (substitui visual de `login.html` atual) |
| CW-02 | `/home` | Grade de módulos | Escolher módulo liberado |
| CW-03 | `/m/:modulo` | Módulo com abas | Operar as telas existentes do módulo dentro de abas |
| CW-04 | `/settings/navigation` | Preferência de navegação | Alternar ícones-no-topo (padrão) × sidebar |
| CW-05 | — (não é rota própria) | `AppShell` — barra superior | Trocar módulo, empresa/tenant, usuário, sair |
| CW-06 | `/m/*` em viewport ≤ 599px | Barra superior mobile | Mesma barra, rolável, com rótulo |

CW-05 não é uma tela isolada: é o componente `AppShell` que envolve CW-02/CW-03/CW-04. Documentado em seção própria porque o brief trata a barra como peça separada.

---

## 3. CW-01 — Login (redesenho)

**Reaproveita:** `auth-session.js`, `auth-catalog.js`, `client-api.js` sem reescrita de lógica (ADR 0050 consequências) — só troca o shell de renderização por componente Preact.

**Layout:** card central (max-width 360px) sobre fundo levemente gradient usando `--color-brand-900` → `--color-surface`, logo Amparius acima do formulário, raio 14px no card, sombra suave.

**Elementos:** e-mail, senha, botão "Entrar" (preenchido, `--color-brand-500`), campo de código MFA quando `mfaEnabled`, link "não recebi o código".

**Estados obrigatórios:**
| Estado | Comportamento |
| --- | --- |
| `idle` | formulário vazio, foco no campo e-mail |
| `loading` | botão com spinner inline, campos desabilitados, sem layout shift (reserva altura do botão) |
| `error` | mensagem genérica abaixo do botão para credenciais inválidas (nunca revela se o e-mail existe); `MFA_REQUIRED` abre o campo de código; `MFA_INVALID` mantém o campo e mostra erro específico |
| `empty` | não aplicável (formulário sempre tem campos) |
| offline | banner fixo no topo do card: "Sem conexão. O login precisa de internet; o atendimento no balcão continua no aplicativo da loja." — não tenta enviar o formulário enquanto offline |

**Critérios de aceite:**
1. Com `mfaEnabled=false`, submeter e-mail/senha válidos navega para CW-02 sem exibir campo de MFA.
2. Com `MFA_REQUIRED`, o campo de código aparece sem reset do e-mail/senha já digitados.
3. Três tentativas com senha errada mostram a mesma mensagem genérica (não enumera usuário).
4. Em `navigator.onLine === false`, o botão "Entrar" fica desabilitado e o banner offline aparece; reconectar remove o banner e reabilita o botão sem recarregar a página.
5. Contraste do texto sobre o gradient é ≥ 4.5:1 (checar no modo claro e escuro).
6. Sessão expirada em outra tela redireciona para CW-01 preservando a rota de destino (comportamento já descrito em CP-01, mantido aqui).

---

## 4. CW-02 — Grade de módulos (home)

**Layout:** grade responsiva de cards quadrados (ícone SVG 32px + rótulo abaixo), 4 colunas em desktop (`>=960px`), 3 em tablet, 2 em mobile (`<600px`). Cada card é um botão com raio 14px, fundo `--color-surface`, ícone outline em repouso.

**Elementos:** um card por módulo liberado (Financeiro, Funerário, Cadastros, Estoque, Vendas, Configurações sempre visível).

**Regra de visibilidade (requisito 6):** um módulo só aparece se **licença do tenant** (`entitlement` ativo para aquele módulo, código `active`) **e** papel do usuário permitirem. Módulo sem licença ou sem permissão **não aparece** — não aparece desabilitado nem em cinza. Configurações sempre aparece (não depende de entitlement).

**Status em 30/11/2026:** a regra é aplicada no servidor por
`GET /v1/users/me/visible-modules`; a UI só traduz o código. Na publicação de
hml, a grade lista Financeiro, Funerário, Cadastros e Configurações. **Estoque**
está definido no registro, mas não sai do servidor porque não existe permissão
de leitura de estoque na política; **Vendas** não existe nesta fatia.

**Estados obrigatórios:**
| Estado | Comportamento |
| --- | --- |
| `loading` | esqueleto de 6 cards cinza-claro pulsante, mesmo grid final |
| `empty` | nenhum módulo liberado além de Configurações → `StatePanel` com texto "Nenhum módulo liberado para seu papel nesta empresa" + ação "Ver minhas permissões" (ou contato do admin) |
| `error` | falha ao buscar `/v1/companies/{companyId}/entitlements` → `StatePanel` com retry; grade anterior em cache fica visível com aviso "lista pode estar desatualizada" se havia cache |
| offline | não é uma rota crítica offline (fora de escopo); se sem conexão, mostra o último cache de módulos liberados com banner "desatualizado, reconecte para confirmar acesso" |

**Critérios de aceite:**
1. Usuário com entitlement `active` em Financeiro e papel que inclui Financeiro vê o card; revogar o entitlement remove o card na próxima carga sem precisar de novo deploy.
2. Usuário com entitlement ativo mas papel sem permissão para o módulo não vê o card (oculto, não cinza) — testável simulando papel sem a permissão e checando ausência do nó no DOM, não `disabled`.
3. Clique no card de um módulo navega para CW-03 daquele módulo e, via `import()` dinâmico, só carrega o bundle desse módulo (medir rede: nenhum chunk de outro módulo baixado).
4. Grade com `error` mostra retry que, ao suceder, substitui o `StatePanel` pela grade sem recarregar a página inteira.
5. Em leitor de tela, cada card anuncia o nome do módulo (não só o ícone) via `aria-label`.

---

## 5. CW-03 — Módulo com abas internas

**Layout:** título do módulo + linha de abas horizontais abaixo da barra superior; conteúdo da aba ativa ocupa o restante. Abas seguem a convenção de tab iOS (sublinhado/pill em `--color-brand-500` na aba ativa, texto 600 vs 400).

**Recorte fechado para Financeiro (reaproveita telas existentes do contrato):**

| Aba | Fonte | Estado |
| --- | --- | --- |
| Caixa/sessões | tela existente de cash-sessions | habilitada |
| Pagamentos | tela existente de payments | habilitada |
| Parcelas | tela existente de installments/titles (`/v1/finance/titles`) | habilitada |
| Contas a pagar | — | **"em breve"**: aba visível, clicável, mostra `StatePanel` com ilustração neutra e texto "Em breve" — não é removida da lista nem fica com aparência de erro |
| Contas a receber | — | **"em breve"**, mesmo tratamento |

Mesmo padrão se replica para os demais módulos: toda aba sem contrato HTTP ainda existente entra como "em breve", nunca escondida (para o usuário entender o que está vindo) e nunca com aparência de quebrado.

**Status em 30/11/2026:** na implementação publicada, **Pagamentos** também
entrou como "em breve", porque esta fatia só tem `POST /v1/finance/payments`
(sem `GET`) — a aba não pode ficar `ready` nem chamar a rede. Caixa/sessões e
Parcelas estão habilitadas e apenas listam; as rotas de leitura (`GET`) foram
liberadas na borda na rodada 2 (PR #129), mas abrir/fechar caixa e pagar
seguem fora. Ver [publicação em hml](../operations/hml-app-publicacao.md) §10.

**Estados obrigatórios (por aba, reaproveitando `DataTable`/`StatePanel` já descritos em §7.2 da spec):**
| Estado | Comportamento |
| --- | --- |
| `idle`/`success` | conteúdo real da tela existente, sem alteração de lógica |
| `loading` | esqueleto da tela existente (já definido na tela original; não redesenhar aqui) |
| `empty` | `StatePanel` "empty" da tela original |
| `error` | `StatePanel` "error" com retry da tela original |
| "em breve" | `StatePanel` dedicado, variante neutra (ícone de relógio/mapa, não de erro), texto "Esta função ainda não está disponível. Avisaremos quando estiver." — sem botão de retry |

**Critérios de aceite:**
1. Trocar de aba não perde o estado da aba anterior ao voltar (ex.: filtro aplicado em Parcelas permanece se o usuário sai para Caixa e volta), via estado mantido no componente do módulo, não remontagem total.
2. Aba "em breve" nunca dispara chamada de rede (nenhuma requisição para endpoint inexistente).
3. Trocar de módulo pela barra superior enquanto uma aba está em `loading` cancela a requisição pendente (sem "race" atualizando a tela errada depois).
4. URL reflete módulo e aba (`/m/financeiro/caixa`), permitindo deep link e recarregar a página na mesma aba.
5. Cada aba é alcançável por teclado (Tab/Setas) e anuncia seu nome e estado (ex.: "Contas a pagar, em breve") para leitor de tela.
6. Abrir um módulo sem ter aberto antes mostra apenas o esqueleto da aba padrão (primeira habilitada) enquanto o chunk `import()` carrega — nunca tela branca.

---

## 6. CW-05 — `AppShell` / barra superior fixa

**Layout (desktop ≥960px), da esquerda para a direita:**
1. Logo Amparius (reduzida), clicável → CW-02.
2. Fileira de ícones de módulo (os mesmos SVG da grade, versão compacta 22px), cada um com rótulo abaixo em telas ≥960px ou só tooltip em 600–959px — módulo ativo destacado em `--color-brand-500`. Mesma regra de visibilidade do requisito 6 (§4): módulo sem licença ou sem permissão **não aparece** na barra — ausente, nunca em estado desabilitado/cinza.
3. Espaço flexível.
4. **Canto direito (requisito 7):** `TenantSwitcher` (empresa/tenant ativos, reaproveitando `/v1/context`+`/v1/companies` já existentes) → avatar/nome do usuário → botão "Sair". Trocar de empresa não desloga: revalida contexto via `GET /v1/context` e recarrega apenas os módulos/entitlements daquela empresa, mantendo a sessão.

**Estados obrigatórios:**
| Estado | Comportamento |
| --- | --- |
| `idle` | módulos e tenant atual visíveis |
| `loading` (troca de empresa) | `TenantSwitcher` em estado `loading` (spinner no seletor), barra de módulos esmaece (opacity 0.6) até o novo contexto resolver, sem travar clique duplo |
| `error` (troca de empresa falha) | `TenantSwitcher` em estado `error`, mantém a empresa anterior ativa (não troca "no escuro"), toast com retry |
| `empty` (TenantSwitcher sem empresas) | não deveria ocorrer pós-login; se ocorrer, mostra apenas o nome do usuário e oculta o seletor, com aviso discreto |

**Critérios de aceite:**
1. Trocar de empresa atualiza a grade/módulos sem navegar para `/` nem exigir novo login (sem round-trip de autenticação).
2. `TENANT_MISMATCH` ou `PERMISSION_DENIED` ao trocar empresa reverte visualmente para a empresa anterior e mostra o código do erro, nunca mensagem genérica "erro desconhecido".
3. Botão "Sair" sempre visível e nunca confundível com o seletor de empresa (alvo de toque mínimo 44×44px, com separação visual clara).
4. Barra superior permanece fixa (sticky) ao rolar o conteúdo do módulo, sem sobrepor o conteúdo (reserva de altura).

---

## 7. CW-06 — Barra superior em mobile/tela estreita (requisito 8)

**Layout (<600px):** barra de ícones de módulo passa a ocupar uma faixa horizontal abaixo do cabeçalho com `overflow-x: auto`, scroll-snap por ícone, cada ícone com rótulo abaixo (não só tooltip, porque não há hover em touch). Logo e `TenantSwitcher`/usuário/sair migram para um cabeçalho compacto acima da faixa rolável (nunca somem). Mesma regra de visibilidade do requisito 6 (§4): módulo sem licença ou sem permissão **não aparece** na faixa rolável — ausente, nunca em estado desabilitado/cinza.

**Estados:** mesmos de CW-05; adicionalmente, indicador visual sutil (gradiente nas bordas da faixa) quando há módulos fora da área visível, para sinalizar que dá para rolar.

**Critérios de aceite:**
1. Em viewport 375px, todos os módulos liberados ficam acessíveis por scroll horizontal, sem necessidade de menu "mais" oculto.
2. O ícone do módulo ativo fica visível (a faixa rola automaticamente até ele) ao trocar de módulo por deep link.
3. Scroll da faixa de ícones não interfere no scroll vertical do conteúdo da aba (gestos independentes).
4. Rótulo abaixo do ícone nunca é cortado (max 2 linhas com `text-overflow: ellipsis` só na 2ª linha).

---

## 8. CW-04 — Configurações → preferência de navegação (requisito 4 e 5)

**Layout:** dentro do módulo Configurações, aba "Navegação" com duas opções em formato de cartão selecionável (radio visual, não dropdown): "Ícones no topo (padrão)" com miniatura ilustrativa, e "Menu lateral" com miniatura ilustrativa. Botão "Salvar" só habilita quando há mudança.

**Persistência (requisito 5):** `PUT /v1/users/me/ui-preference` (endpoint novo, ver Dependências) grava em tabela `ui_preference(tenant_id, user_id, nav_mode, updated_at)` com RLS por `tenant_id` — nunca só `localStorage`. `localStorage` pode cachear para evitar flash entre navegação, mas o valor autoritativo é sempre o do servidor; ao logar em outro dispositivo, a preferência segue o usuário.

**Status em 30/11/2026:** a implementação não tem botão "Salvar" — a opção é
aplicada e gravada ao clique, e em erro a seleção volta para o valor anterior.
A tabela é chaveada por `(tenant_id, user_id)`: a preferência é do usuário no
grupo econômico, então trocar de empresa dentro do mesmo tenant não a altera.

**Estados obrigatórios:**
| Estado | Comportamento |
| --- | --- |
| `idle` | opção atual marcada, refletindo o valor vindo do servidor |
| `loading` (salvando) | botão "Salvar" com spinner, opções desabilitadas |
| `error` | toast com retry; opção volta para o valor salvo anteriormente (não fica "mudada" visualmente se o servidor rejeitou) |
| offline | aviso "Preferência será salva quando a conexão voltar" — **não** enfileira como operação offline do relay (fora de escopo, é SaaS puro); ação é simplesmente bloqueada até reconectar, com retry manual |

**Critérios de aceite:**
1. Selecionar "Menu lateral" e salvar troca o `AppShell` para sidebar clássica (ícones + rótulo na lateral esquerda, mesmo conjunto de módulos, mesma regra de visibilidade por licença/papel) sem exigir novo login.
2. Recarregar a página após salvar mantém o modo escolhido (vem do servidor, não só do cache local).
3. Logar com o mesmo usuário em outro navegador/dispositivo (sem cookies locais) aplica a mesma preferência salva.
4. Trocar para sidebar não altera nenhuma outra preferência (tema, idioma) — mudança é isolada ao campo `nav_mode`.
5. Em `error` ao salvar, a UI nunca aplica a mudança visual de navegação antes da confirmação do servidor (sem "otimista" nesta ação).

**Sidebar clássica (variante do `AppShell`):** mesmos ícones/rótulos/regra de licença+papel da barra superior, agora em coluna fixa à esquerda, com o `TenantSwitcher`/usuário/sair movidos para o topo da própria sidebar (mesma hierarquia de informação, posição diferente). Todos os critérios de aceite de CW-05 e CW-06 valem também para esta variante, exceto o layout físico.

---

## 9. Componentização Preact (para a implementação, não implementar ainda)

| Componente novo | Props/estado principal | Reaproveita |
| --- | --- | --- |
| `ModuleIconBar` | `modules[]`, `activeModule`, `mode: 'top' \| 'sidebar'` | ícones SVG compartilhados com `ModuleGrid` |
| `ModuleGrid` (CW-02) | `modules[]`, estado `loading/empty/error` | mesmos ícones de `ModuleIconBar` |
| `ModuleShell` (CW-03) | `moduleId`, `tabs[]`, `activeTab`; carrega aba via `import('./modules/<moduleId>/<tab>.js')` | telas existentes do contrato, portadas tela por tela conforme ADR 0050 |
| `TabBar` | `tabs[]` com `status: 'ready' \| 'coming_soon'` | — |
| `NavPreferenceToggle` (CW-04) | `value`, `onSave`, estado `idle/loading/error` | `AppShell` reaplica `mode` ao salvar |
| `TenantSwitcher` | já descrito em `frontend-spec.md` §7.2 | reaproveitado sem mudança de contrato |
| `AppShell` | já descrito em `frontend-spec.md` §7.2; ganha prop `navMode` | envolve CW-02/03/04 |

**Lazy load por módulo (requisito 6 + critério de performance do ADR 0050):** cada módulo é um `import()` dinâmico separado; `ModuleGrid`/`ModuleIconBar` só listam módulos — o código de cada módulo (telas, chamadas a `client-api.js`) só baixa quando o usuário navega até ele. Módulo oculto por licença/papel nunca é baixado (nem o manifesto do chunk é referenciado no HTML inicial).

## 10. Dependências para a implementação (fora deste desenho)

1. **Endpoint novo** `GET/PUT /v1/users/me/ui-preference` + migration `ui_preference(tenant_id, user_id, nav_mode, updated_at)` com RLS por `tenant_id` — precisa de ADR/migration específica (ADR 0050 já registra essa lacuna nas consequências).
2. Ícones SVG dos módulos (Financeiro, Funerário, Cadastros, Estoque, Vendas, Configurações) na paleta `#00274C`/`#0073CF` — produzir como parte da implementação, seguindo a convenção de mockups existente.
3. Confirmar com o Engenheiro de Segurança Go que `role → módulos visíveis` já está disponível via `/v1/companies/{companyId}/entitlements` combinado com o papel do token, ou se precisa de um endpoint agregado "módulos visíveis para mim".

**Status em 30/11/2026:** item 1 entregue (migration 0044, autocorreção de
grants na 0045). Item 3 resolvido com o endpoint agregado
`GET /v1/users/me/visible-modules` (contrato em
`docs/contracts/control-plane-visible-modules-v1.md`): o client web usa
somente ele para montar a grade/barra, e não mais
`/v1/companies/{companyId}/entitlements`, que continua exigindo
`entitlement:read` e devolve 403 a `manager`/`operator`. O item 2 perdeu
"Vendas": não existe código de entitlement nem módulo backend para vendas
nesta fatia.

## 11. Critérios de aceite gerais (cobrindo os 10 requisitos do brief)

1. Home é grade de ícones por módulo (CW-02) — ✅ coberto em §4.
2. Clique abre módulo com abas internas, telas existentes reaproveitadas, abas sem contrato marcadas "em breve" (CW-03) — ✅ §5.
3. Barra de ícones fixa no topo substitui sidebar como padrão (CW-05) — ✅ §6.
4. Configurações permite escolher ícones no topo × sidebar (CW-04) — ✅ §8.
5. Preferência salva no servidor por usuário, tabela com `tenant_id`+RLS, não só navegador (CW-04) — ✅ §8, dependência registrada em §10.1.
6. Só módulos liberados por licença+papel aparecem, ocultos e não desabilitados (CW-02/05/06) — ✅ §4, §6, §7.
7. Troca de empresa/tenant no canto direito da barra superior, junto do usuário e "Sair", sem logout (CW-05) — ✅ §6.
8. Mobile: barra rola na horizontal com rótulo abaixo do ícone (CW-06) — ✅ §7.
9. Ícones SVG, paleta da logo, linguagem Apple-like (§1, todas as telas) — ✅ §1.
10. Login redesenhado no mesmo padrão visual (CW-01) — ✅ §3.

A implementação desta entrega está em `web/staging/app` e foi publicada em
`https://hml.amparius.com/app/` (beta) em 30/11/2026. O runbook está em
[hml-app-publicacao.md](../operations/hml-app-publicacao.md) e o guia do
usuário em [client-web-navegacao-modulos.md](../userguide/client-web-navegacao-modulos.md).
