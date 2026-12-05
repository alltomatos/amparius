# ADR 0057 — Ajuda contextual e base de conhecimento do produto

Status: proposto · 04/12/2026 · somente desenho, nenhum código nesta fatia ·
decisões de **default do líder** (revisáveis por Ronaldo), não fechadas ponto a
ponto com ele · referencia os ADRs 0002 (relay/offline), 0007 (entitlement),
0008 (IA, provedores e cota), 0022 (snapshot/cache do relay), 0027 (protocolo
versionado), 0030 (observabilidade/LGPD), 0036 e 0046 (cliente Rust), 0040
(cross-tenant manager), 0049 (i18n), 0050 e 0052 (client web), 0056 (RBAC).

## Contexto

Ronaldo definiu que **toda tela e todo modal do produto precisa de um botão de
ajuda** que abre a página que explica o que aquela tela ou modal faz, e que o
**assistente de IA precisa entender esse conteúdo por completo**. Hoje nenhuma
das duas coisas existe de forma verificável.

O estado atual, medido no repositório:

- `docs/userguide/` tem 15 páginas. Apenas 4 declaram `ID da ajuda:
  \`slug\`` no topo (`administracao-acessos-rbac`,
  `caixa-sessoes-e-conciliacao`, `client-web-navegacao-modulos`,
  `reclassificacao-centro-custo-titulo`).
- Dentro de `administracao-acessos-rbac.md` há 5 seções com `ID da ajuda:`;
  `docs/design/frontend-spec.md` CP-08 cita **8** `help_id`s. Ou seja, 5 dos
  8 (`admin-acessos-lista-grupos`, `admin-acessos-modal-novo-grupo`,
  `admin-acessos-modal-renomear-grupo`, `admin-acessos-lista-usuarios`,
  `admin-acessos-modal-remover-vinculo`) não têm identificador declarado. O
  vínculo entre tela e página é texto editorial, não contrato: nada quebra se
  ele sumir, e o spec não serve como fonte de cobertura (o inventário real de
  cada app está em §4).
- Nenhuma das três superfícies tem botão, painel nem rota de ajuda: o
  `web/control-plane` (vanilla JS) não tem registro de telas; o
  `web/staging/app` (ERP) não tem `screenId`/`helpId`; o `client/src/ui`
  (Rust) tem `SCREEN_ID` de telemetria, mas nenhuma ajuda. O usuário sai da
  tela para procurar um guia.
- O assistente (`docs/design/AI-ASSISTANT.md`) tem envelope de contexto com
  `screen` estável, mas **nenhuma fonte de ajuda**: ele não conhece o texto do
  Userguide e responde sobre a UI por conhecimento genérico do modelo.
- O relay/cliente Rust não carrega nenhum conteúdo de ajuda: sem internet, não
  há o que abrir.
- `docs/userguide` não tem índice gerado, não tem frontmatter, não tem
  versionamento próprio e não tem gate de cobertura no CI.

Três tensões de fundo:

1. **Conteúdo sem contrato não serve à IA.** Um parágrafo solto em markdown
   pode ser lido por humano, mas não dá para garantir que a IA citou a página
   certa, nem impedir que ela invente o que o texto não diz. Sem `help_id`
   estável e sem versão, toda resposta é não auditável.
2. **Ajuda não pode depender da API nem da internet.** O botão de ajuda é a
   única saída quando algo dá errado; se ele desaparecer porque a API caiu,
   ele falha exatamente no momento em que é necessário (AGENTS.md §2.4). O
   conteúdo é leve e cabe no artefato do cliente.
3. **Ajuda é conteúdo do produto, não dado de tenant.** Ela é igual para todos
   os tenants, não tem PII, não tem valor fiscal e não pode ser confundida com
   `KNOWLEDGE_DOC` (documento do tenant indexado para o agente, com RLS). Essa
   distinção é o que permite empacotar, versionar e servir a ajuda sem tocar
   no isolamento multi-tenant.

## Decisão

As decisões abaixo são **defaults assumidos pelo líder em 04/12/2026**, depois
de Ronaldo não responder às 6 perguntas abertas e autorizar prosseguir
("vamos prosseguir"). Nenhuma foi fechada ponto a ponto com ele; todas são
**revisáveis por Ronaldo**, e a revisão de uma delas não invalida as demais.

### 1. Modelo de conteúdo: markdown com frontmatter e seções fixas

A **fonte de verdade** é o repositório, em `docs/userguide/`, mantido pelo bot
de Documentação. Nada de CMS ou texto solto nesta fase.

- Caminho canônico do `pt-BR` (locale padrão): `docs/userguide/<help_id>.md`.
  Tradução: `docs/userguide/<locale>/<help_id>.md` (ex.:
  `docs/userguide/es-419/erp-acessos-usuario-vinculos.md`).
- O nome do arquivo **é** o `help_id`; o `help_id` também aparece no
  frontmatter e os dois têm de coincidir (gate de build).
- Formato do `help_id`: `<area>-<tela>[-<modal>]`, minúsculas, `[a-z0-9-]`,
  sem acento, sem ponto, sem barra, 3–80 caracteres. Exemplos já em uso:
  `administracao-acessos-rbac`, `erp-acessos-usuario-vinculos`,
  `caixa-sessoes-e-conciliacao`. **Nunca derivado da rota** (ver §8) e nunca
  reciclado: um `help_id` publicado é imutável; página removida vira
  `status: retired` e continua resolvendo, com aviso, em vez de sumir.

Frontmatter obrigatório (YAML):

```yaml
---
help_id: erp-financeiro-caixa-abrir
title: Abrir sessão de caixa
locale: pt-BR
version: 1
app: erp-web            # control-plane | erp-web | desktop
module: finance
screen_id: erp.finance.cash.open
kind: modal             # screen | modal | state | flow
status: published       # draft | published | retired
updated_at: 2026-12-04
keywords: [caixa, abrir sessão, fundo de troco]
related: [caixa-sessoes-e-conciliacao, erp-financeiro]
---
```

Regras do frontmatter:

| Campo | Regra |
|---|---|
| `help_id` | igual ao nome do arquivo e ao diretório de locale |
| `title` | 3–80 caracteres, sem PII, é o título exibido no painel |
| `locale` | `pt-BR`, `pt-PT` ou `es-419`; tem de casar com o caminho |
| `version` | inteiro ≥ 1; **toda alteração publicada incrementa** (ver §2) |
| `app` | `control-plane`, `erp-web` ou `desktop`; igual ao `app` do manifesto |
| `module` | código de módulo (`finance`, `funeral`, `catalog`, `inventory`, `identity`, `control-plane`); `platform` para login, home e configurações — nunca um módulo inventado |
| `screen_id` | id estável da tela no registro do app (§4), nunca a rota; `null` somente quando `kind: flow` |
| `kind` | `screen` (tela), `modal`, `state` (estado/tela de erro), `flow` (jornada) |
| `status` | `draft` não entra no índice; `retired` sai da UI mas continua resolvível na API |
| `updated_at` | `AAAA-MM-DD`, data da última alteração material |
| `keywords` | 0–12 termos para busca e para o copiloto; sem PII |
| `related` | 0–8 `help_id`s; todos precisam existir e não podem ser o próprio |

Seções fixas, sempre nesta ordem, como `##` (as 8 são obrigatórias mesmo
quando não se aplicam; nesse caso o corpo diz explicitamente **"Não se
aplica."** — vazio silencioso é erro de build):

1. **Propósito** — o que a tela/modal faz em 1–3 frases.
2. **Quando usar** — gatilho operacional e pré-requisitos.
3. **Campos** — cada campo, obrigatoriedade, formato e exemplo fictício.
4. **Ações** — cada botão/ação, efeito, confirmação e idempotência.
5. **Estados** — `loading`, `empty`, `error`, `success` e estados de negócio.
6. **Erros** — código estável da API, quando aparece e o que a tela diz.
7. **Permissões** — módulo:ação exigido e o que fazer sem ele.
8. **Telas relacionadas** — links por `help_id`, não por URL.

Subconjunto de markdown permitido (o build rejeita o resto): títulos `##`,
parágrafos, listas com e sem ordem, tabelas, `**negrito**`, `` `código` ``,
links relativos para outros `help_id` e blocos `> **Atenção:**` (callout). Sem
HTML cru, sem imagem embutida, sem script — o renderer do cliente é tipado e
não usa `innerHTML`.

Conteúdo proibido (gate de lint, §10):

- valor fiscal (alíquota, CST, cClassTrib, NCM, CFOP, código de serviço) como
  afirmação; a página pode **nomear** o campo e dizer que o valor vem do motor
  e da tabela datada, nunca reproduzir número (AGENTS.md §2.1);
- PII real. Exemplos usam **"Funerária Exemplo"** e **CNPJ
  00.000.000/0001-00**; qualquer outro CPF/CNPJ, e-mail, telefone ou nome de
  pessoa física é falha de build;
- segredo, token, URL interna, nome de cliente real ou dado de tenant;
- promessa de prazo legal ou de comportamento que o código não garante.

### 2. Versionamento: página e índice, ambos monotônicos

- **`version` da página** é um inteiro que só cresce, por `help_id` e locale.
  Toda alteração publicada (texto, campo, erro, permissão) incrementa em 1.
  Correção de digitação também incrementa — a regra é mecânica, não depende
  de julgamento de "mudou o sentido", para que o gate seja objetivo.
- **`indexVersion` do corpus** é um inteiro único, em
  `docs/userguide/index-version.txt`, incrementado quando qualquer página é
  adicionada, alterada (`version` ou bytes), retirada ou traduzida. É o número
  que o relay e o cliente usam para decidir se precisam baixar algo; não é
  semver de binário.
- **Reprodutibilidade:** o build não grava timestamp. Duas execuções sobre o
  mesmo commit produzem `index.json` e páginas **byte a byte idênticos**
  (ordenação determinística por `help_id` + `locale`, JSON com chaves
  ordenadas e quebra de linha final). O gate `--check` gera duas vezes em
  diretórios temporários e compara os resultados.
- **Gate de incremento:** se o diff contra a base altera qualquer arquivo de
  `docs/userguide/` publicado, `index-version.txt` precisa ser maior que o da
  base; e cada página alterada precisa de `version` maior. Sem isso, CI falha.

### 3. Índice gerado e onde ele é produzido

Um único gerador, `scripts/help/build.mjs` (Node 22, o mesmo toolchain do
build do client web), lê `docs/userguide/`, valida frontmatter e seções e
escreve o artefato em `dist/help/` (já ignorado pelo `.gitignore` raiz):

```
dist/help/index.json
dist/help/pages/<help_id>.<locale>.json
dist/help/manifest.sha256
```

`dist/help` é artefato de build, **não** é commitado. Quem compila roda o
gerador antes:

- **client web do ERP** (`web/staging/app`): o empacotamento de staging copia
  `dist/help` para `app/help`; em desenvolvimento, `AMPARIUS_CONFIG.helpBase`
  serve o mesmo diretório;
- **control plane** (`web/control-plane`, sem build): o mesmo empacotamento
  copia `dist/help` para `manager/help`; em desenvolvimento,
  `AMPARIUS_CONFIG.helpBase` aponta para `../../dist/help/`;
- **backend Go**: lê do diretório de deploy (`HELP_CATALOG_DIR`, padrão
  `dist/help`);
- **cliente/relay Rust**: o `build.rs` embute os bytes de `../dist/help`.

A ordem de build é contrato de CI: o job `web` roda
`node scripts/help/build.mjs --check` com `working-directory` na raiz antes de
`npm run build` (§10).

Shape do índice (metadados apenas; corpo fica nas páginas):

```json
{
  "schemaVersion": 1,
  "indexVersion": 12,
  "defaultLocale": "pt-BR",
  "locales": ["pt-BR"],
  "screens": {
    "erp.finance.cash.open": ["erp-financeiro-caixa-abrir"],
    "cp.entitlement-detail": ["control-plane-detalhe-licenca"],
    "CL-02": ["cliente-atendimento-funeral"]
  },
  "pages": [
    {
      "helpId": "erp-financeiro-caixa-abrir",
      "locale": "pt-BR",
      "title": "Abrir sessão de caixa",
      "version": 1,
      "app": "erp-web",
      "module": "finance",
      "screenId": "erp.finance.cash.open",
      "kind": "modal",
      "keywords": ["caixa", "abrir sessão", "fundo de troco"],
      "updatedAt": "2026-12-04",
      "sha256": "9f2c…"
    }
  ]
}
```

- `screens` é 1:1 (`screen_id` → um único `help_id`) e `screenId` é único
  entre os três apps; colisão é erro de build. O `screen_id` do modal é
  próprio (`erp.finance.cash.open`), distinto do da tela que o abre
  (`erp.finance.cash`) — é isso que garante que o botão dentro do modal abra
  a página certa, e não a da tela de fundo.
- `locales` lista apenas idiomas **completos** (todas as páginas publicadas
  naquele locale). Tradução parcial não entra em `locales`; a API ainda
  responde com fallback e marca `localeFallback: true` (§6).
- `pages` não repete corpo: o cliente busca a página sob demanda. O índice
  inteiro fica pequeno o bastante para ser injetado no prompt de triagem da IA
  (§7) e para ser revalidado no relay em uma requisição.

Shape da página (§6.2 mostra o mesmo objeto na resposta HTTP):

```json
{
  "helpId": "erp-financeiro-caixa-abrir",
  "title": "Abrir sessão de caixa",
  "version": 1,
  "locale": "pt-BR",
  "localeRequested": "es-419",
  "localeFallback": true,
  "app": "erp-web",
  "module": "finance",
  "screenId": "erp.finance.cash.open",
  "kind": "modal",
  "indexVersion": 12,
  "updatedAt": "2026-12-04",
  "retired": false,
  "sections": [
    {
      "id": "proposito",
      "heading": "Propósito",
      "blocks": [
        {
          "type": "paragraph",
          "spans": [{ "t": "text", "v": "Abrir a sessão de caixa do operador." }]
        }
      ]
    }
  ],
  "related": [
    { "helpId": "caixa-sessoes-e-conciliacao", "title": "Caixa e sessões" }
  ]
}
```

Blocos permitidos: `paragraph` (`spans`), `list` (`ordered`, `items` de
`spans`), `table` (`columns`, `rows` de `spans`) e `callout` (`tone`:
`info`/`warning`, `blocks`). `spans` usam `t` em `text`, `strong`, `code` e
`link` (com `href` relativo). O cliente renderiza por componente tipado; não
existe caminho de HTML cru, o que preserva a CSP estrita do ADR 0052.

Em `kind: flow`, `screenId` é `null` e a página não aparece no mapa `screens`;
ela é alcançável por `related`, pelo índice e por `GET /v1/help/{help_id}`.

### 4. Cobertura obrigatória e registro de telas nas três superfícies

O produto tem **três aplicações independentes**, com stacks e mecanismos de
registro diferentes. O `frontend-spec.md` é referência editorial de produto,
**não** é fonte de cobertura: a fonte de cobertura é o **registro de cada
aplicação**, e o manifesto consolida os três.

| Superfície | O que é | Telas que implementa hoje | Registro |
|---|---|---|---|
| `web/control-plane` | painel SaaS, JavaScript clássico (`helpers.js` + `app.js`, `defer`, sem build, sem módulos) | `CP-02` (leitura), `CP-04`, `CP-05`, `CP-06`, `CP-09` como **seções de uma única página**; `CP-01`, `CP-03`, `CP-07`, `CP-08` não existem | `web/control-plane/screens.js` (novo, script clássico) |
| `web/staging/app` | client web do ERP (Preact + shadcn, ADR 0050/0052) | `erp.login`, `erp.home`, Financeiro (caixa, parcelas e modais), Configurações, Administração de acessos (grupos/usuários e modais); Funerário, Catálogo e Estoque são placeholders "em breve" | `web/staging/app/src/screens.js` (novo, ESM, fonte única) |
| `client/src/ui` | cliente desktop Rust (egui) | `CL-01`, `CL-02`, `CL-03`, `CL-05` (fila) e revisão de conflito | `client/src/ui/screens.rs` (novo, tabela constante) |

Consequências diretas desse mapa:

- `web/staging/app` **não** implementa `CP-*`; nenhuma tela `CP-*` é registrada
  nele. As telas `CP-*` são seções ancoradas de `web/control-plane/index.html`,
  não rotas.
- `client/src/ui` já tem identidade estável de tela em três constantes:
  `day_panel::SCREEN_ID = "CL-01"`, `attendance::SCREEN_ID = "CL-02"` e
  `attendance::SERVICE_ORDER_SCREEN_ID = "CL-03"`. Esses valores **não são
  renomeados** (já aparecem em telemetria/log); `screens.rs` os referencia e
  acrescenta `CL-05` e `CL-05.review`.
- `web/control-plane` é single-page sem router: o registro é uma lista de
  seções, e o botão de ajuda fica no cabeçalho de cada seção, não em uma rota.
- `web/staging/app` usa hash router (`#/`, `#/settings/navigation`,
  `#/cadastros/{grupos,usuarios}`, `#/m/<módulo>[/<aba>]`); o registro é ESM e
  é consumido pela navegação, pelo botão e pelo `assistant`.

`docs/design/help-coverage.json` é o **manifesto consolidado**. Cada entrada:

```json
{
  "app": "control-plane",
  "screenId": "cp.companies",
  "helpId": "control-plane-empresas",
  "kind": "screen",
  "status": "published",
  "specRef": "CP-04",
  "note": "lista e filtro; criação de empresa ainda não existe nesta tela"
}
```

- `app`: `control-plane`, `erp-web` ou `desktop`.
- `status`: `published` (UI completa), `partial` (UI existe e é usável, com
  lacuna declarada em `note`) ou `planned` (UI ainda não existe).
- `status` do manifesto é **maturidade da tela** (`published`/`partial`/
  `planned`) e não se confunde com o `status` do frontmatter da página
  (`draft`/`published`/`retired`), que é ciclo de vida do documento.
- `kind` `flow` (artigo/jornada sem tela própria, ex.:
  `reclassificacao-centro-custo-titulo`) usa `screenId: null`; não entra no
  mapa `screens`, mas continua no manifesto e é alcançável por `related` e pelo
  índice de ajuda. Nenhuma página fica fora do manifesto.
- `planned` **exige** `deadline` (`AAAA-MM-DD`); nesta revisão todas usam
  **2027-01-31**, revisada no próximo ciclo de arquitetura. Enquanto a tela não
  existe, a entrada não exige página publicada; se a página existir, é
  `draft`. Vencido o prazo sem a tela virar `published`/`partial` (com página)
  ou sem a entrada ser removida, o gate falha.
- Toda tela **implementada** precisa estar no manifesto. Tela no registro de
  qualquer app sem entrada no manifesto é falha de gate, não aviso.

#### 4.1 Inventário inicial — `web/control-plane`

| `screenId` | `helpId` | `specRef` | `status` | Observação |
|---|---|---|---|---|
| `cp.context` | `control-plane-contexto-ativo` | CP-02 | partial | tenant/empresa do token; troca de contexto não implementada |
| `cp.companies` | `control-plane-empresas` | CP-04 | partial | lista, filtro e paginação; criação de empresa não existe |
| `cp.entitlements` | `control-plane-licencas` | CP-05 | published | módulos, status, validade e quota |
| `cp.entitlement-detail` | `control-plane-detalhe-licenca` | CP-06 | published | conceder/revogar/ajustar quota e validade, com auditoria |
| `cp.audit` | `control-plane-auditoria` | CP-09 | published | timeline por entitlement |
| `cp.login` | `control-plane-login` | CP-01 | planned | hoje a sessão chega por `window.AMPARIUS_CONFIG`; não há tela de login |
| `cp.dashboard` | `control-plane-visao-geral` | CP-03 | planned | — |
| `cp.ai` | `control-plane-ia-quota` | CP-07 | planned | — |
| `cp.users` | `control-plane-usuarios-grupos` | CP-08 | planned | RBAC do tenant é administrado no ERP web (`erp.access.*`), não aqui |

Diálogos nativos do navegador (`window.prompt` de quota/validade/motivo em
`cp.entitlement-detail`) **não** são modais do produto e não entram no
registro; a página `control-plane-detalhe-licenca` cobre essas ações. Quando a
tela trocar `window.prompt` por diálogo próprio, o diálogo ganha `screenId` e
`helpId`.

#### 4.2 Inventário inicial — `web/staging/app` (ERP)

| `screenId` | `helpId` | `kind` | `status` | Observação |
|---|---|---|---|---|
| `erp.login` | `erp-login` | screen | published | login no mesmo bundle, antes de autenticar |
| `erp.home` | `client-web-navegacao-modulos` | screen | published | grade de módulos; reaproveita a página existente |
| `erp.finance` | `erp-financeiro` | screen | published | página do módulo e abas |
| `erp.finance.cash` | `caixa-sessoes-e-conciliacao` | screen | partial | aba Caixa/sessões; reaproveita a página existente (inclui conciliação futura) |
| `erp.finance.cash.open` | `erp-financeiro-caixa-abrir` | modal | published | abrir sessão |
| `erp.finance.cash.movement` | `erp-financeiro-caixa-movimento` | modal | published | sangria/suprimento |
| `erp.finance.cash.close` | `erp-financeiro-caixa-fechar` | modal | published | fechar com diferença |
| `erp.finance.titles` | `erp-financeiro-parcelas` | screen | published | aba Parcelas |
| `erp.finance.payments` | `erp-financeiro-pagamentos` | screen | planned | aba "em breve" |
| `erp.finance.payables` | `erp-financeiro-contas-a-pagar` | screen | planned | aba "em breve" |
| `erp.finance.receivables` | `erp-financeiro-contas-a-receber` | screen | planned | aba "em breve" |
| `erp.funeral` | `erp-funerario` | screen | partial | placeholder "em breve" |
| `erp.catalog` | `erp-catalogo` | screen | partial | placeholder "em breve" |
| `erp.inventory` | `erp-estoque` | screen | partial | placeholder "em breve" |
| `erp.settings` | `erp-configuracoes` | screen | published | navegação e idioma |
| `erp.access.groups` | `administracao-acessos-rbac` | screen | published | lista de grupos; reaproveita a página guarda-chuva existente, que a HELP-01A divide por tela |
| `erp.access.group.create` | `erp-acessos-grupo-criar` | modal | published | criar grupo |
| `erp.access.group.edit` | `erp-acessos-grupo-editar` | modal | published | editar grupo + matriz de permissões |
| `erp.access.users` | `erp-acessos-usuarios` | screen | published | diretório de usuários |
| `erp.access.user.invite` | `erp-acessos-usuario-convidar` | modal | published | convidar usuário |
| `erp.access.user.links` | `erp-acessos-usuario-vinculos` | modal | published | gerenciar vínculos |
| `null` | `reclassificacao-centro-custo-titulo` | flow | published | artigo de jornada sem tela própria; alcançável por `related` |
| `erp.entitlement.blocked` | `entitlement-modulo-bloqueado` | state | published | painel de estado do `ModuleShell` (deep link sem licença) e, na HELP-01C, link no diálogo/toast T2 |

O modal de edição de grupo contém a matriz de permissões; ela é conteúdo do
modal, não uma tela separada. O botão de ajuda do modal abre
`erp-acessos-grupo-editar`, não a página da lista.

Páginas existentes reaproveitadas: `client-web-navegacao-modulos` vira a
página de `erp.home`, `caixa-sessoes-e-conciliacao` vira a de
`erp.finance.cash` e `administracao-acessos-rbac` vira a de
`erp.access.groups` (com as seções de usuário/modal movidas para as páginas
novas). Páginas que nunca foram ligadas a um botão de ajuda — os `help_id`
`admin-acessos-*` citados só no spec — não são "publicadas" para efeito de
imutabilidade: a HELP-01A as alinha ao registro real (`erp-acessos-*`) e
atualiza o `frontend-spec.md`. Depois que o botão existir, o `help_id` passa a
ser imutável (§1).

#### 4.3 Inventário inicial — `client/src/ui` (desktop)

| `screenId` | `helpId` | `specRef` | `kind` | `status` | Observação |
|---|---|---|---|---|---|
| `CL-01` | `cliente-painel-dia` | CL-01 | screen | published | `day_panel.rs` |
| `CL-02` | `cliente-atendimento-funeral` | CL-02 | screen | published | `attendance.rs` |
| `CL-03` | `cliente-ordens-servico` | CL-03 | screen | published | `attendance.rs` (mesma janela, tela própria) |
| `CL-05` | `cliente-sincronizacao` | CL-05 | screen | published | `Screen::Sync` |
| `CL-05.review` | `cliente-revisao-conflito` | CL-05 | state | published | `Screen::Review`; revisão de conflito |
| `CL-04` | `cliente-offline-contingencia` | CL-04 | screen | planned | hoje offline é banner/estado do painel, sem tela própria |
| `CL-06` | `cliente-configuracao-inicial` | CL-06 | screen | planned, deadline 2027-01-31 | `SetupApp` (`app.rs`), módulo `platform` — tela pré-identidade ("Configuração necessária"), mesmo padrão de `cp.login`/`erp.login` (§4, linha 356/371): sem identidade de tenant/node ainda, mas é tela real e fica no escopo, não excluída |

A página existente `cliente-sincronizacao-revisao` cobre hoje CL-05 e a
revisão; em HELP-01A ela é dividida nas duas entradas acima, sem perder
conteúdo. A página `cliente-painel-dia` é reaproveitada para `CL-01`.

#### 4.4 Registro em código

- **`web/control-plane/screens.js`** — script clássico, carregado no
  `index.html` **antes** de `app.js`, publica
  `window.AMPARIUS_CP_SCREENS = [{ screenId, helpId, target }]`, onde
  `target` é o `id` da seção já existente (`companies-title`,
  `entitlements-title`, …). Não cria dependência de módulo ES nem muda o build
  (a app não tem build). O gate lê o arquivo em sandbox Node com `window`
  vazio e **sem `document`**; nenhum DOM é executado.
- **`web/staging/app/src/screens.js`** — módulo ESM, fonte única consumida por
  `AuthenticatedApp`/`ModuleShell`, pelo botão de ajuda e pelo bloco
  `assistant`. Cada entrada declara `{ screenId, helpId, kind, route }`; rota é
  dado de navegação, não identidade.
- **`client/src/ui/screens.rs`** — `pub const SCREENS: &[ScreenMeta]` com
  `screen_id`, `help_id`, `kind`, reutilizando as constantes `SCREEN_ID` já
  existentes. A UI de ajuda e a telemetria leem a mesma tabela.

O `assistant.helpId` **será adicionado** ao §4 do `AI-ASSISTANT.md` (mudança
decorrente): o bloco `assistant` referencia o `screenId` do registro e não
redefine id. Hoje o documento só tem `screen`/`screenTitle`, sem `helpId`.

Regras de identidade:

- O botão de ajuda é dirigido por `helpId`, **não** pela rota. Renomear rota,
  mudar de aba ou abrir o mesmo modal em outra tela não muda a página.
- Tela e modal têm `screenId`/`helpId` próprios; modal nunca herda o `helpId`
  da tela que o abre.
- `screen_id` é único no conjunto dos três apps; repetir o mesmo `screenId` em
  dois apps é colisão de gate.

Gate (detalhado em §10): falha se qualquer registro divergir do manifesto, se
tela implementada não tiver entrada, se entrada `published`/`partial` não
tiver página, se `planned` estiver vencida, se houver página órfã ou se
`screenId` colidir.

#### 4.5 Dívida das 7 páginas legadas (`docs/userguide/`)

Sete páginas de `docs/userguide/` antecedem o formato de ajuda contextual e
não têm `screenId`/`helpId` nem as 8 seções: `authentication.md`,
`auditoria-lgpd.md`, `fiscal-nfse.md`, `funeral-atendimento.md`,
`ia-control-plane.md`, `operacao-staging.md`, `relay-offline.md`. Ficam fora
do manifesto de `entries` e são declaradas em
`docs/design/help-coverage.json.legacyDebt`, cada uma com
`deadline: "2027-01-31"` (mesmo prazo das entradas `planned` do §4.1-4.3). O
gate `HELP_PLANNED_EXPIRED` (§10) trata `legacyDebt` como as entradas
`planned`: prazo vencido sem a página migrar vira falha de CI, não aviso. O
destino de cada uma (virar `flow` com `related`, mover para
`docs/operations/` ou aposentar) é decisão da fatia que fechar a dívida, não
desta ADR.

### 5. O botão e o painel de ajuda (UI)

- **Onde fica, por app:**
  - `web/control-plane`: botão `?` no cabeçalho de cada seção registrada
    (`cp.companies`, `cp.entitlements`, …); a app é uma página só e não tem
    router, então não há rota de ajuda.
  - `web/staging/app`: botão no cabeçalho do `AppShell` e no cabeçalho de
    **todo modal** (não no rodapé, zona de ação primária).
  - `client/src/ui`: ação "Ajuda" no topo de cada janela/tela e nos diálogos
    de confirmação; `F1` abre a página da tela atual.
  Em todos: `aria-label` "Abrir ajuda desta tela" / "Abrir ajuda deste modal"
  vindo do catálogo i18n (`help.open_button`), nunca hardcoded.
- **Como abre:** painel lateral (400 px) em ≥ 960 px, tela cheia em < 960 px,
  sem perder o formulário preenchido e sem navegar para fora. No ERP web, o
  painel tem rota profunda (`/app/#/help/<help_id>`, compatível com o hash
  router existente) para link compartilhável e histórico. No control plane e
  no desktop, não há rota: o painel é local e fechar devolve o foco ao
  elemento que abriu.
- **O que mostra:** título, versão, data de atualização, as 8 seções, links
  relacionados e um rodapé discreto "Conteúdo de ajuda · versão N". Quando a
  página não existe, mostra estado `not_found` com as telas relacionadas e o
  caminho para falar com o suporte — nunca uma tela em branco.
- **Módulo bloqueado por licença (padrão real, `entitlement-ux` QA-E-01/05):**
  - **T1 — item fora do menu:** não há tela para abrir, logo não há botão de
    ajuda ali. A página `entitlement-modulo-bloqueado` continua publicada e
    acessível por link direto/central de ajuda.
  - **T2 — operação ou deep link sem licença:** o `ModuleShell` já mostra o
    painel de estado `shell.module.forbidden`; o diálogo/toast "Módulo
    bloqueado por licença" ainda não existe no ERP. Nos dois casos, o
    conteúdo ganha o link **"Como obter acesso"**, que abre a página
    `entitlement-modulo-bloqueado` (`kind: state`) **sobre** o conteúdo
    (diálogo, toast ou painel), sem navegar para outra tela e sem descartar o
    trabalho em andamento.
  Não existe tela persistente de "módulo bloqueado" com cabeçalho próprio; o
  ADR não cria uma.
- **Telas pré-login:** `erp.login` está no mesmo bundle do ERP e resolve a
  página pelo artefato estático empacotado, sem chamada autenticada. O
  `help_id` de login é `erp-login`. O control plane não tem tela de login
  (recebe a sessão por `AMPARIUS_CONFIG`), então `cp.login` é `planned`.
- **Acessibilidade:** alvo ≥ 44 px, foco preso no painel enquanto aberto,
  `Esc` fecha, contraste e leitura por leitor de tela conforme
  `frontend-spec.md` §10; o painel não é `aria-hidden` quando aberto e não
  rouba foco do formulário ao carregar.
- **Orçamento:** renderer do painel ≤ 6 KB gzip adicionais no ERP web; no
  control plane, ≤ 4 KB (script clássico, sem framework). Sem biblioteca de
  markdown no runtime (o build entrega blocos prontos).
- **Orçamento de tempo (formalizado, não gated):** `docs/design/ajuda-contextual-ux.md`
  define abertura do painel em até 300 ms (linha 34) e esqueleto de
  carregamento em até 150 ms (linha 67, tabela de estados). Ambos ficam como
  **critério de aceite visual do mockup `13-ajuda-estados.svg`**, verificados
  manualmente/por QA exploratório na revisão da tela — não há teste
  automatizado nem gate de CI medindo tempo de abertura ou de esqueleto nesta
  fatia (não existe harness de performance de UI no repositório hoje). Se um
  gate de performance for desejado depois, precisa de instrumentação própria
  (ex.: `performance.mark` no cliente + teste Playwright/E2E), fora do escopo
  de HELP-01A/HELP-01D.

### 6. Contrato HTTP

Novo contrato `docs/contracts/help-v1.md`, autenticado como todo `/v1`
(bearer do ADR 0024/0048), **sem permissão de negócio** e **sem `tenant_id`**
em query, corpo ou resposta. Nenhuma tabela nova.

#### 6.1 `GET /v1/help/index`

Metadados do corpus inteiro, para cache do relay e para a triagem da IA.
As duas rotas pedidas são §6.2 e §6.3; esta é **aditiva** e existe para que a
sincronização do relay não vire N+1 sem `ETag` nem obrigue a IA a carregar o
corpus no prompt.

```http
GET /v1/help/index HTTP/1.1
Authorization: Bearer <token>
If-None-Match: "help-index-v11"
```

`200 OK` com `ETag: "help-index-v12"`, `Cache-Control: private, max-age=300`,
`X-Help-Index-Version: 12` e o corpo do §3. `304 Not Modified` sem corpo
quando o `ETag` bate. `503 HELP_UNAVAILABLE` se o artefato não está carregado
ou está corrompido. `index` é caminho reservado e não pode ser `help_id`
(gate `HELP_FRONTMATTER_INVALID`).

#### 6.2 `GET /v1/help/{help_id}`

```http
GET /v1/help/erp-financeiro-caixa-abrir?locale=es-419 HTTP/1.1
Authorization: Bearer <token>
```

`200 OK` com o objeto do §3, `ETag: "help-v12-erp-financeiro-caixa-abrir-es-419"`,
`Cache-Control: private, max-age=300` e `X-Help-Index-Version`.

Regras:

- `locale` é opcional; ausente, usa o locale resolvido da requisição
  (`ctx.Locale`, ADR 0049, ordem usuário → empresa → `pt-BR`). Locale fora de
  `pt-BR|pt-PT|es-419` → `400 HELP_INVALID_LOCALE`.
- Locale publicado sem aquela página (defensivo, corpus incompleto) →
  responde `pt-BR`, com `locale` = `pt-BR`, `localeRequested` = pedido e
  `localeFallback: true`. Nunca 404 por causa de tradução.
- `help_id` com `status: retired` → `200` com `retired: true` e aviso no
  corpo; a UI mostra "conteúdo descontinuado" e mantém o link vivo.
- `help_id` inexistente ou malformado: ver erros abaixo.

#### 6.3 `GET /v1/help?screen_id={screen_id}`

Resolve tela/modal → página, usando o mapa `screens` do índice, que agrega os
três apps (os `screenId` são globalmente únicos, §4). Mesmos headers e mesmo
corpo do §6.2, acrescido de `screenId`. `screen_id` ausente →
`400 HELP_INVALID_ID` com `details.reason = "malformed_screen_id"`;
`screen_id` sem página → `404 HELP_NOT_FOUND` com
`details.reason = "unknown_screen_id"`.

#### 6.4 Erros

Corpo padrão de erro do `/v1` (`code`, `message`, `details`, `traceId`),
`message` localizada, lógica sempre pelo `code`:

| HTTP | `code` | Quando | `details.reason` |
|---|---|---|---|
| 400 | `HELP_INVALID_ID` | `help_id` fora de `[a-z0-9-]{3,80}` ou `screen_id` ausente | `malformed_help_id` \| `malformed_screen_id` |
| 400 | `HELP_INVALID_LOCALE` | locale fora da lista | `unsupported_locale` |
| 401 | `UNAUTHENTICATED` | sem token válido (contrato comum) | — |
| 404 | `HELP_NOT_FOUND` | id válido sem página, ou `screen_id` sem mapa | `unknown_help_id` \| `unknown_screen_id` |
| 503 | `HELP_UNAVAILABLE` | artefato ausente/corrompido no processo | `catalog_missing` \| `catalog_invalid` |

`HELP_NOT_FOUND` nunca revela se o id existe em outro tenant — não há tenant
nesse domínio. Nenhum erro inclui stack, caminho de arquivo ou conteúdo de
página.

#### 6.5 Autenticação, cache e limites

- Autenticação é exigida por uniformidade do `/v1`, auditoria de acesso e
  rate limit; **não é controle de confidencialidade**: o mesmo texto é
  publicado nos artefatos estáticos das duas superfícies web (§11). Nada de
  dado de tenant na resposta, então autenticar não cria risco de vazamento
  entre tenants.
- `ETag` é derivado de `indexVersion` + `help_id` + `locale` + `sha256` da
  página; `If-None-Match` → 304. `Cache-Control: private, max-age=300` evita
  cache compartilhado com credencial.
- Rate limit padrão do `/v1` por usuário; leitura de ajuda não consome cota de
  IA (RF-114/ADR 0008).

### 7. IA: grounding obrigatório e ferramenta `get_help`

#### 7.1 Duas formas de acesso, com papéis distintos

- **Índice compacto no contexto de triagem** (`index.json` sem corpo, ≤ 8 KB
  gzip): permite à IA saber *quais* telas e páginas existem, com título,
  `screenId`, `module` e `keywords`, sem carregar o corpus.
- **Ferramenta `get_help`** devolve a página exata. A IA não responde sobre UI
  "de cabeça": ela busca.

```json
{
  "name": "get_help",
  "input": {
    "helpId": "string?",
    "screenId": "string?",
    "locale": "string?"
  },
  "output": {
    "found": true,
    "helpId": "erp-acessos-usuario-vinculos",
    "version": 1,
    "indexVersion": 12,
    "locale": "pt-BR",
    "localeFallback": false,
    "title": "Gerenciar vínculos do usuário",
    "sections": [],
    "related": []
  }
}
```

Exatamente um entre `helpId` e `screenId` é obrigatório; ambos ou nenhum →
erro de validação da ferramenta (não 500). A ferramenta é de leitura, não
exige permissão de negócio (a página é produto), mas aplica o RBAC do
assistente para decidir **se** a tela atual está no escopo do papel — a
página em si não tem dado sensível.

#### 7.2 Regras de resposta (vão para o system prompt, versionadas)

1. Pergunta sobre "como faço", "o que é este campo", "por que este erro" →
   chamar `get_help` com o `screenId` do envelope **antes** de responder.
2. Responder **somente** com o texto retornado. Cada resposta de ajuda termina
   citando `help_id` e versão: *"Fonte: `erp-acessos-usuario-vinculos` v1."*
3. `found: false` → dizer que não há página para aquela tela/versão, oferecer
   até uma página relacionada e **não inventar passos**. Ausência de página
   não prova ausência de funcionalidade.
4. Nunca produzir alíquota, CST, cClassTrib, NCM, CFOP, código de serviço,
   prazo legal ou valor fiscal, mesmo que a página traga o nome do campo. O
   valor vem do motor e de tabela datada; se não houver cálculo, dizer isso
   (AGENTS.md §2.1, ADR 0008, AI-ASSISTANT §3.3).
5. Não citar dado de tenant, de outra unidade ou de pessoa; a página não tem
   PII e a resposta não pode acrescentar.
6. No máximo uma chamada a `get_help` por pergunta, salvo o caso `found:
   false`, em que é permitida uma segunda chamada apenas para uma página
   `related` — limite de custo explícito (AGENTS.md §7).
7. `locale` da resposta = locale resolvido; citar a página no idioma em que
   ela foi retornada.

#### 7.3 Auditoria

A tabela existente `AI_TOOL_CALL` é `{ id, run_id, tool, input jsonb, output
jsonb, status }` (DER). **Nenhuma migration**: os campos da chamada vão como
chaves dentro dos JSONB já existentes. `AI_RUN` (DER) só tem
`{ id, agent_id, user_id, status, tokens_in, tokens_out, cost }` — não tem
`tenant_id`, `trace_id` nem `screen_id`. Por isso `screen_id` (e `trace_id`,
quando a camada de aplicação o tiver) são gravados dentro do próprio `input`
JSONB, não prometidos via join.

`input`:

```json
{
  "help_id": "erp-financeiro-caixa-abrir",
  "screen_id": "erp.finance.cash.open",
  "locale": "pt-BR",
  "trace_id": "01996a1e-..."
}
```

`output`:

```json
{
  "found": true,
  "help_id": "erp-financeiro-caixa-abrir",
  "page_version": 1,
  "index_version": 12,
  "locale": "pt-BR",
  "locale_fallback": false,
  "cost_brl": "0.00",
  "latency_ms": 7
}
```

- `tool` = `get_help`; `status` usa o valor existente (`succeeded`/`failed`,
  conforme o contrato do run).
- `input.help_id` **ou** `input.screen_id` (exatamente um); `locale`
  opcional; `input.trace_id` opcional, só gravado quando a camada de
  aplicação já o produz (não há coluna nem join que o forneça).
- `output.found: false` mantém `help_id`/`page_version` nulos e
  `index_version` preenchido, para distinguir "não existe" de "catálogo
  indisponível" (este último é `status: failed` com erro no output).
- **Ator**: `user_id` vem de `AI_RUN.user_id` via `run_id` (join
  `AI_TOOL_CALL → AI_RUN`). `tenant_id` **não** está em `AI_RUN` — exige um
  segundo salto, `AI_RUN.agent_id → AI_AGENT.id → AI_AGENT.tenant_id`
  (join `AI_TOOL_CALL → AI_RUN → AI_AGENT`). `trace_id` e `screen_id` **não
  existem em `AI_RUN` nem em qualquer tabela do domínio de IA** no DER
  (`trace_id` só existe em `AUDIT_LOG`, sem FK para `AI_RUN`); por isso vão
  dentro do `input`/`output` JSONB acima, nunca via join.
- `cost_brl` é string decimal (`"0.00"`, ferramenta determinística) para não
  introduzir `float`; `latency_ms` é inteiro, ambos no `output` acima (não
  há coluna de custo/latência em `AI_TOOL_CALL`).

**Não** se grava o corpo da página (é conteúdo público e versionado; repeti-lo
por chamada só engorda o log). Prompt/resposta do modelo seguem a retenção
configurável por tenant e o mascaramento de PII do ADR 0030/AGENTS.md §7; como
a página não tem PII, nada novo precisa ser mascarado.

O que a ferramenta **não** envia ao provedor: nenhum dado de tenant, PII,
token, segredo ou valor fiscal. O corpo devolvido é documentação pública do
produto; o envelope do assistente (registro aberto, seleção de campo) continua
sujeito ao mascaramento do ADR 0030 antes de sair para o provedor.

### 8. Por que o id não é a rota

Rota muda por reorganização de menu, teste A/B, troca de hash router ou
deep-link antigo. `screenId` e `helpId` são identidades de produto, declaradas
no registro de telas, e sobrevivem a isso. O envelope do AI-ASSISTANT já exige
`screen` estável; a ajuda usa o mesmo princípio, com namespace próprio
(`helpId`) para não amarrar documentação ao identificador interno de tela.

`screenId` identifica o componente na IA; `helpId` identifica o documento.
Nos apps novos, `screenId` usa ponto (`cp.companies`,
`erp.finance.cash.open`); no desktop, mantém os valores já existentes
(`CL-01`…`CL-03`) porque já são telemetria e renomeá-los quebraria correlação
de log. `helpId` usa hífen (`erp-financeiro-caixa-abrir`). Os dois são ligados
por tabela explícita no registro, no frontmatter e no manifesto — nunca por
transformação automática de string, que quebraria ao renomear um dos dois.

### 9. Offline, relay e invalidação

- O artefato `dist/help` é **leve** (índice + páginas de texto) e vai junto do
  cliente/relay. O botão de ajuda **não depende de rede**. Há um único
  `index.json`, reaproveitado tanto pela triagem da IA (§7.1) quanto pela
  sincronização offline (abaixo); o gate `HELP_INDEX_BUDGET` (§10) aplica
  **8 KB gzip** a esse arquivo, sempre — não existem dois índices nem dois
  limites. O total do diretório `dist/help` (índice + todas as páginas) fica
  informalmente em torno de 24 KB gzip com o corpus atual, mas isso **não é
  gate**: nenhum código verifica o tamanho agregado do diretório, só o
  `index.json` isolado. Se o corpus crescer, só o `index.json` falha
  cedo (`HELP_INDEX_BUDGET`); o total do diretório pode crescer sem aviso de
  CI.
- **Cliente/relay:** o `build.rs` embute o catálogo no binário como fallback
  de fábrica. Se existir catálogo atualizado em `<data>/help/current`, ele
  vence o embutido; se o diretório estiver ilegível, volta ao embutido e
  registra aviso — nunca remove o último bom.
- **Sincronização (usa §6.1/§6.2, sem endpoint novo):**
  1. no start e em cada reconexão, `GET /v1/help/index` com `If-None-Match`;
  2. se `indexVersion` do servidor > local, baixa apenas as páginas com
     `sha256` diferente;
  3. grava em `<data>/help/staging-<indexVersion>/`, valida schema,
     `help_id`, `locale` e `sha256` de cada arquivo, dá `fsync` e faz
     `rename` atômico para `current`; mantém `previous` para rollback;
  4. qualquer falha descarta o staging, mantém o `current` e aparece na
     observabilidade como `help_sync_failed` (ADR 0030). Ajuda continua
     disponível.
- **Monotonicidade:** catálogo com `indexVersion` menor ou igual ao atual é
  ignorado; se o conteúdo for diferente com a mesma versão, é tratado como
  artefato corrompido (alerta), nunca aplicado.
- **Estado `stale`:** `local.indexVersion < server.indexVersion` **ou** última
  verificação bem-sucedida há mais de 7 dias. A UI mostra "Conteúdo local de
  <data>" sem bloquear nada. Ajuda é fail-open por natureza: é orientação, não
  controle de operação; diferente de fiscal, que falha fechado.
- **Superfícies web (ERP e control plane):** cada uma copia o catálogo para um
  diretório `help/` do seu pacote estático (`app/help` e `manager/help`, via
  `prepare-preview.sh`); o painel busca `help/index.json` e
  `help/pages/...` na mesma origem, com `ETag` e `max-age=300`. Não usam a API
  autenticada (não dependem da sessão para abrir ajuda) e não têm service
  worker nesta fase — offline do client web continua fora de escopo (ADR
  0050). As páginas são pré-renderizadas por locale; cada cliente resolve o
  locale pela preferência do usuário (ADR 0049, §2) e, quando não há página
  naquele idioma, usa `pt-BR`, marcando `localeFallback` e o aviso de idioma —
  mesma regra da API.
- **IA offline:** continua desligada (RF-114, ADR 0008). Offline mostra a
  página local; o rail do assistente permanece no estado desabilitado atual,
  sem LLM e sem consumo de cota.

### 10. Gates de CI (todos objetivos)

O comando real é **`node scripts/help/build.mjs --check`**, executado da raiz
do repositório (não existe `package.json` na raiz). No CI
(`.github/workflows/ci.yml`), ele roda como um step do job `web`
("Client web (testes e build)"), com `working-directory: ${{ github.workspace }}`,
antes do `npm run build` do app. O mesmo job roda os testes do control plane
(`node --test web/control-plane/tests/*.test.mjs`, sem dependências) para
validar o parse do registro. Um alias
`"help:check": "node ../../scripts/help/build.mjs --check"` pode existir em
`web/staging/app/package.json` **só como conveniência local**; o CI invoca o
`node` direto.

O comando executa:

| Gate | Falha quando | Código do check |
|---|---|---|
| Frontmatter | campo ausente/inválido, `help_id` ≠ arquivo, locale ≠ pasta, `app` ≠ manifesto | `HELP_FRONTMATTER_INVALID` |
| Seções | falta uma das 8 seções, fora de ordem ou vazia sem "Não se aplica." | `HELP_SECTIONS_INVALID` |
| Manifesto | entrada sem `app`/`kind`/`status` válidos, ou `planned` sem `deadline` | `HELP_MANIFEST_INVALID` |
| Página ausente | entrada `published`/`partial` sem página publicada | `HELP_MISSING_PAGE` |
| Página órfã | página publicada fora do manifesto | `HELP_ORPHAN_PAGE` |
| Prazo vencido | entrada `planned` com `deadline` no passado e sem virar `published`/`partial` | `HELP_PLANNED_EXPIRED` |
| Colisão de tela | mesmo `screenId` em dois apps, ou dois `help_id` para o mesmo `screenId` | `HELP_SCREEN_COLLISION` |
| Relacionados | `related` aponta para id inexistente ou para si | `HELP_RELATED_INVALID` |
| Registro de código | qualquer um dos três registros diverge do manifesto (`web/control-plane/screens.js`, `web/staging/app/src/screens.js`, `client/src/ui/screens.rs`) | `HELP_REGISTRY_DRIFT` |
| Tela implementada fora do manifesto | entrada existe no registro de um app e não no manifesto | `HELP_MANIFEST_INCOMPLETE` |
| Fiscal | padrão de valor fiscal afirmado (ex.: `alíquota` + número, `CST` + 3 dígitos, `CFOP` + 4 dígitos) | `HELP_FISCAL_VALUE` |
| PII | CPF/CNPJ/e-mail/telefone fora do exemplo permitido | `HELP_PII` |
| Índice | duas gerações divergem, `index.json.indexVersion` ≠ `index-version.txt`, ou versão não subiu para o diff contra a base | `HELP_INDEX_STALE` |
| Locale | página em locale publicado sem par `pt-BR`, ou locale incompleto listado em `locales` | `HELP_LOCALE_INCOMPLETE` |
| Orçamento do índice | `index.json` gzipado excede 8 KB (8192 bytes) | `HELP_INDEX_BUDGET` |

O parse dos registros é estático, sem executar a UI: `screens.js` do control
plane é lido em sandbox Node com `window` vazio e **sem `document`**;
`screens.js` do ERP é importado como ESM (exporta só dados, sem efeito
colateral); `screens.rs` é lido por regex de bloco `ScreenMeta` (teste de
contrato Rust compara o mesmo arquivo com o manifesto).

O backend Go valida o catálogo no boot e falha fechado na API
(`HELP_UNAVAILABLE`) sem derrubar o processo, porque ajuda não é caminho
crítico.

### 11. Segurança, RLS e LGPD

- **Conteúdo global do produto, não dado de tenant.** Nenhuma página tem
  `tenant_id`, CNPJ de cliente, nome de pessoa, contrato, título ou valor. O
  artefato é idêntico para todos os tenants.
- **Nenhuma query por tenant, nenhuma tabela nova, nenhuma migration.** O
  endpoint lê um catálogo em memória e não toca no banco; RLS não é
  enfraquecida porque não há tabela de negócio envolvida. A regra "toda query
  passa por RLS" (AGENTS.md §2.2) vale para dado de negócio; aqui não há dado
  de negócio para consultar.
- **Não confundir com `KNOWLEDGE_DOC`.** `KNOWLEDGE_DOC` (DER) é documento do
  tenant, indexado para o agente, com RLS e permissão por módulo. Ajuda é
  documentação do produto, versionada no repositório e servida a todos. As
  duas coisas nunca compartilham tabela nem índice.
- **Superfície pública consciente:** as duas superfícies web (ERP e control
  plane) publicam as mesmas páginas como ativos estáticos. Isso é equivalente a
  publicar o manual — não há segredo ali. A API `/v1/help/*` exige token por
  uniformidade de contrato, auditoria e rate limit, não por
  confidencialidade.
- **LGPD:** nenhum dado pessoal real nas páginas (lint). Exemplos usam
  "Funerária Exemplo" e CNPJ 00.000.000/0001-00. Nenhum log de ajuda grava
  corpo de página; auditoria da IA grava apenas ids, versão e custo.
- **Prompt injection:** o texto de ajuda é conteúdo do produto, revisado no
  repositório; a ferramenta devolve dados, e o modelo é instruído a tratar
  como referência, nunca como ordem para executar ação. Escrita continua
  exigindo proposta + confirmação (AI-ASSISTANT §6).

### 12. i18n

- `pt-BR` agora; estrutura pronta para `pt-PT` e `es-419` (ADR 0049).
- Localização da **interface** da ajuda (rótulos "Abrir ajuda", "Conteúdo
  local de…", "Não há página para esta tela") usa o catálogo ICU existente,
  com chaves `help.*`.
- Localização do **conteúdo** é por arquivo de locale, com `version` própria
  por página. Um locale só entra em `locales` quando 100% das páginas
  publicadas existem nele; até lá a UI não oferece o idioma e a API cai em
  `pt-BR` com `localeFallback: true` e aviso discreto.
- Ajuda é conteúdo de UI, **nunca** conteúdo fiscal: nenhuma página é fonte de
  regra tributária e nenhum documento fiscal é traduzido por causa dela
  (ADR 0049 §5).

### 13. Fronteira com o fiscal

- O botão de ajuda em tela fiscal explica o **campo**, o **fluxo** e o
  **erro**; o **valor** (alíquota, CST, cClassTrib, NCM, CFOP, código de
  serviço, prazo) sempre vem do motor e da tabela datada, e a página diz isso
  explicitamente.
- Página que precise citar um código oficial pode exibir o rótulo do campo e o
  exemplo de formato fornecido pelo leiaute; não pode afirmar qual código se
  aplica a um caso concreto.
- Nenhuma página cria regra, tabela ou exceção fiscal. O lint `HELP_FISCAL_VALUE`
  é a barreira mecânica; a revisão editorial do bot de Documentação é a
  barreira humana.

## Consequências

- **Nova etapa de build obrigatória** (`scripts/help/build.mjs`) antes do
  build do backend, do ERP web e do cliente/relay, e antes do empacotamento do
  control plane. CI executa `--check` para garantir artefato reproduzível e
  versão incrementada.
- **Toda tela/modal novo** passa a exigir três coisas no mesmo PR: entrada no
  `help-coverage.json`, página em `docs/userguide` e `helpId` no registro do
  app. Sem isso o build quebra — é o custo consciente de ter ajuda real.
- **Backend Go** ganha um pacote de leitura de catálogo e as três rotas; não
  ganha tabela, migration nem permissão nova. Falha fechada da API
  (`HELP_UNAVAILABLE`) sem afetar o resto do SaaS.
- **Superfícies web** ganham painel e renderer tipado: o ERP com rota profunda
  e bundle ≤ 6 KB gzip; o control plane com script clássico ≤ 4 KB, sem build.
  O catálogo estático entra em `app/help` e `manager/help`.
- **Cliente/relay Rust** ganham catálogo embutido, diretório de cache com
  troca atômica, `previous` para rollback e estado `stale` visível.
- **IA** ganha uma ferramenta determinística e uma regra de grounding
  auditável; o custo por resposta de ajuda cai (uma leitura exata em vez de
  corpus no prompt) e a resposta passa a citar fonte e versão.
- **Documentação** deixa de ser texto solto: frontmatter, seções e versão
  viram contrato verificado. Página desatualizada em relação à UI passa a ser
  detectável pela divergência de `version`/`indexVersion`, não por leitura
  manual.
- **Risco de rotina:** conteúdo pode envelhecer. Mitigação: gate de cobertura,
  incremento obrigatório de versão, revisão do bot de Documentação no mesmo PR
  da mudança de tela e aviso de `stale` no cliente.
- **Risco de excesso de texto:** página longa demais é ruim no balcão. O
  orçamento de 8 KB gzip por página e o formato de seções fixas mantêm o
  conteúdo curto e escaneável.

## Alternativas descartadas

- **Wiki externa (Confluence/Notion/GitBook):** não funciona offline, não é
  versionada no mesmo commit da tela, não tem gate de cobertura e exige
  dependência externa para o botão mais básico de suporte. Descartada.
- **CMS headless:** resolve edição, mas introduz busca em runtime (quebra
  offline), um serviço a mais e a possibilidade de o texto divergir do código
  sem PR. Se um dia for necessário editor não técnico, o CMS pode gerar os
  mesmos arquivos versionados; não pode ser a fonte em runtime.
- **Ajuda embutida só no bundle (texto no JSX):** não tem `help_id` estável,
  não permite a IA buscar a página exata, não separa conteúdo de código e
  torna tradução e revisão editorial impossíveis. Descartada.
- **Rota como identidade (`helpId = /app/#/financeiro`):** quebra ao renomear
  rota, ao testar variantes de navegação e ao abrir o mesmo modal em telas
  diferentes; contraria o `screen` estável já exigido pelo AI-ASSISTANT.
- **RAG sobre o corpus inteiro sem `get_help`:** embeddings, índice vetorial e
  custo recorrente para um corpus de dezenas de páginas; pior, não garante que
  a resposta veio da página certa nem permite citar versão. Busca exata por
  id/tela é suficiente e auditável nesta escala.
- **Tabela `help_page` por tenant (ou reutilizar `KNOWLEDGE_DOC`):**
  duplicaria conteúdo global N vezes, criaria RLS desnecessária, permitiria
  divergência entre tenants e exigiria migration. Descartada; a distinção
  está em §11.
- **Manual em PDF:** não é contextual, não abre no ponto da tela, não é
  versionado por `help_id` e não serve à IA. Descartada.
- **Servir a página só pela API, sem artefato local:** o botão de ajuda
  desapareceria quando a API cai — exatamente o cenário em que ele é
  necessário (AGENTS.md §2.4). Descartada.

## Critérios de aceite

Cada critério é verificável por comando, teste automatizado ou inspeção
objetiva; nenhum depende de julgamento subjetivo.

**Conteúdo e índice**

- **AC-01** — Toda página publicada tem frontmatter válido, nome de arquivo
  igual ao `help_id` e as 8 seções na ordem definida. *Verificação:*
  `node scripts/help/build.mjs --check` retorna 0 e o teste negativo com uma
  página sem "Permissões" retorna `HELP_SECTIONS_INVALID`.
- **AC-02** — Gerar o catálogo duas vezes a partir do mesmo commit produz
  `index.json` e páginas byte a byte idênticos. *Verificação:* `sha256sum` dos
  dois diretórios é igual; `git diff --check` limpo.
- **AC-03** — Alterar uma página publicada sem incrementar `version` e
  `index-version.txt` faz o gate falhar com `HELP_INDEX_STALE`. *Verificação:*
  teste de mutação no CI (fixture alterada, saída esperada).
- **AC-04** — O índice contém uma entrada `pages` por página publicada, com
  `helpId`, `version`, `locale`, `screenId`, `sha256` e `related`, e nenhum
  corpo de página. *Verificação:* teste de schema JSON do artefato.

**Cobertura e UI**

- **AC-05** — O manifesto cobre os três registros: toda tela/modal `published`
  ou `partial` de `web/control-plane/screens.js`,
  `web/staging/app/src/screens.js` e `client/src/ui/screens.rs` tem entrada e
  página publicada; toda entrada `planned` tem `deadline` futuro; nenhuma tela
  implementada fica fora do manifesto. *Verificação:*
  `node scripts/help/build.mjs --check` com `HELP_MISSING_PAGE`,
  `HELP_MANIFEST_INCOMPLETE` e `HELP_PLANNED_EXPIRED` em zero.
- **AC-06** — Cada tela e cada modal implementado das três superfícies exibe o
  botão de ajuda com nome acessível próprio ("Abrir ajuda desta tela" /
  "Abrir ajuda deste modal"): seção no control plane, tela/modal no ERP,
  janela/diálogo no desktop. *Verificação:* um teste por app; contagem de
  botões = contagem de entradas `published`/`partial` do respectivo registro.
- **AC-07** — Abrir o modal `erp.access.user.links` e acionar a ajuda abre a
  página com `helpId = erp-acessos-usuario-vinculos`, **não** a página da tela
  `erp.access.users`. *Verificação:* teste E2E no ERP (abrir modal → clicar
  `?` → assertar título e `help_id`).
- **AC-08** — No ERP, a rota profunda `/app/#/help/<help_id>` abre o mesmo
  painel com o mesmo conteúdo e, ao fechar, devolve o foco ao gatilho; no
  control plane e no desktop, o painel abre e fecha sem mudar de rota.
  *Verificação:* teste E2E de rota e de foco no ERP + teste de componente nos
  outros dois.
- **AC-09** — Módulo bloqueado: (T1) o item não aparece no menu e não há botão
  de ajuda na ausência; (T2) no painel `shell.module.forbidden` (deep link sem
  licença) e no futuro diálogo/toast, o link "Como obter acesso" abre
  `entitlement-modulo-bloqueado` sobre o conteúdo, sem navegar e sem perder o
  trabalho. *Verificação:* teste com entitlement desativado para os dois
  casos; asserta ausência no menu (T1) e página correta no link (T2).

**Contrato HTTP**

- **AC-10** — `GET /v1/help/{help_id}` autenticado retorna 200 com o shape do
  §3 (8 seções, `version`, `indexVersion`, `app`, `related`), `ETag` e
  `X-Help-Index-Version`. *Verificação:* teste de contrato no backend com
  PostgreSQL real, golden JSON da página `erp-acessos-grupos`.
- **AC-11** — `If-None-Match` com o `ETag` corrente retorna 304 sem corpo.
  *Verificação:* teste de contrato.
- **AC-12** — `GET /v1/help?screen_id=erp.access.user.links` retorna a página
  do modal; `screen_id` de outro app retorna a página do app certo;
  `screen_id` inexistente retorna 404 `HELP_NOT_FOUND` com
  `details.reason = unknown_screen_id`. *Verificação:* teste de contrato para
  os três casos (ERP, `CL-02`, fictício).
- **AC-13** — `help_id` malformado retorna 400 `HELP_INVALID_ID`; locale fora
  da lista retorna 400 `HELP_INVALID_LOCALE`; sem token retorna 401. Nenhum
  desses corpos contém stack, caminho de arquivo ou conteúdo de página.
  *Verificação:* teste de contrato com asserts negativos.
- **AC-14** — Com o artefato removido do diretório de deploy, o processo sobe
  e `GET /v1/help/*` responde 503 `HELP_UNAVAILABLE`, enquanto `/healthz` e
  `/readyz` continuam 200. *Verificação:* teste de integração com
  `HELP_CATALOG_DIR` apontando para diretório vazio.

**IA e grounding**

- **AC-15** — Pergunta "como vinculo um usuário a um grupo?" com envelope
  `screen = erp.access.user.links` chama `get_help` e a resposta cita
  `erp-acessos-usuario-vinculos` e a versão da página. *Verificação:* teste
  com provedor fake, assertando a chamada de ferramenta e a citação no texto
  final.
- **AC-16** — Para tela sem página, `get_help` retorna `found: false`, a IA
  responde que não há página e não inventa passos. *Verificação:* teste com
  `screen_id` fictício; asserta ausência de passos numerados e presença da
  frase de indisponibilidade.
- **AC-17** — Pergunta sobre alíquota/CST/CFOP recebe recusa explícita e
  indicação de que o valor vem do motor/tabela datada, mesmo com página de
  tela fiscal carregada. *Verificação:* teste de prompt com fixture fiscal;
  asserta que nenhum percentual ou código tributário é produzido.
- **AC-18** — A chamada `get_help` grava uma linha em `ai_tool_call` com
  `tool = get_help`, `input` JSONB `{help_id|screen_id, locale, trace_id?}`
  e `output` JSONB `{found, help_id, page_version, index_version, locale,
  locale_fallback, cost_brl:"0.00", latency_ms}` — `screen_id`, `trace_id`,
  `cost_brl` e `latency_ms` só existem dentro desses JSONB, nunca como
  coluna. `user_id` do ator sai do join `AI_TOOL_CALL → AI_RUN` (por
  `run_id`); `tenant_id` sai do join `AI_TOOL_CALL → AI_RUN → AI_AGENT` (por
  `run_id` e depois `agent_id`); o corpo da página não é gravado e
  **nenhuma coluna nova/migration** existe.
  *Verificação:* teste de integração lendo `AI_TOOL_CALL`, fazendo join com
  `AI_RUN` (para `user_id`) e com `AI_AGENT` (para `tenant_id`); asserta as
  chaves `screen_id`/`trace_id`/`cost_brl`/`latency_ms` dentro do
  `input`/`output` JSONB (não como coluna), ausência do corpo e schema
  inalterado (`information_schema.columns`).
- **AC-19** — O índice injetado no prompt de triagem é ≤ 8 KB gzip e não
  contém corpo de página. *Verificação:* teste de orçamento sobre o artefato.

**Offline, relay e i18n**

- **AC-20** — Com a rede bloqueada (ou API e SaaS inacessíveis), o cliente
  Rust abre a ajuda da tela atual a partir do catálogo embutido; o botão
  continua presente e o painel mostra conteúdo, não erro. *Verificação:* teste
  de integração do cliente com transporte indisponível.
- **AC-21** — Relay com `indexVersion` 11 e servidor em 12 baixa só as páginas
  com `sha256` diferente, troca atomicamente, mantém `previous` e passa a usar
  12 no catálogo local (o cliente desktop lê 12); queda no meio do download
  preserva 11 e registra `help_sync_failed`. *Verificação:* teste de caos do
  relay (download interrompido + retomada) e asserta a versão ativa.
- **AC-22** — Com catálogo local mais antigo que o servidor, o estado do relay
  é `stale: true` com `asOf`, a página local continua sendo servida e nenhuma
  operação é bloqueada; a UI mostra "Conteúdo local de <data>".
  *Verificação:* teste unitário do estado do relay + teste de componente.
- **AC-23** — Página existente só em `pt-BR`, pedida em `es-419`, retorna
  `locale = pt-BR`, `localeRequested = es-419` e `localeFallback = true`; a
  UI exibe o aviso discreto de idioma. *Verificação:* teste de contrato e de
  componente.
- **AC-24** — Nenhum `tenant_id` no artefato gerado, nenhuma migration nova
  (incluindo `AI_TOOL_CALL`) e nenhuma query a tabela de negócio no caminho de
  ajuda. *Verificação:* `grep -R "tenant_id" dist/help` = 0;
  `git diff --name-only` sem `migrations/`; `information_schema.columns` de
  `ai_tool_call` igual à base; teste de contrato do handler com banco sem
  tabela de ajuda.

**Lint editorial e segurança**

- **AC-25** — Fixture com "alíquota de 5%" reprova com `HELP_FISCAL_VALUE`;
  texto legítimo "informe o NCM do produto" passa. *Verificação:* teste do
  validador com os dois casos.
- **AC-26** — Fixture com CPF/CNPJ/e-mail real reprova com `HELP_PII`;
  "Funerária Exemplo" e CNPJ 00.000.000/0001-00 passam. *Verificação:* teste
  do validador com os dois casos.
- **AC-27** — Os três renderers usam blocos tipados e nenhum usa `innerHTML`/
  `dangerouslySetInnerHTML`/`insertAdjacentHTML` para conteúdo de ajuda;
  tentativa de inserir `<script>` no markdown é rejeitada no build (fora do
  subconjunto). *Verificação:* lint de código nos três apps e teste de build
  com fixture maliciosa; no control plane, teste de que o texto é inserido via
  `textContent`.
- **AC-28** — `docs/contracts/help-v1.md` existe e descreve exatamente as três
  rotas, os cinco códigos de erro, o shape de índice e de página e os headers
  de cache/versionamento deste ADR. *Verificação:* revisão de contrato +
  teste de contrato referenciando o documento.

## Mudanças decorrentes

| Artefato | Mudança |
|---|---|
| `docs/prd/PRD.md` | novos RF-120..RF-125 (§ abaixo) |
| `docs/contracts/help-v1.md` | novo contrato das rotas, shapes, erros e headers |
| `docs/design/AI-ASSISTANT.md` | §4 **será adicionado** com `helpId` obrigatório no registro; §3 ganha as 7 regras de grounding; §6 ganha a auditoria de `get_help` |
| `docs/design/frontend-spec.md` | §8 ganha o botão/painel por tela e modal; CP-08 passa a referenciar o manifesto, não uma lista solta de slugs; §10 ganha os requisitos de foco do painel. O spec continua referência editorial, não fonte de cobertura |
| `docs/design/help-coverage.json` | novo manifesto consolidado dos três apps (`app`, `screenId`, `helpId`, `kind`, `status`, `deadline`) |
| `docs/userguide/` | frontmatter + 8 seções em todas as páginas; `index-version.txt`; `README.md` com índice navegável; traduções sob `<locale>/`; divisão de `cliente-sincronizacao-revisao` |
| `docs/uml/UML.md` | componente `HelpCatalog` (build → artefato → API/duas webs/Rust) e sequência "abrir ajuda" e "IA chama get_help" |
| `docs/architecture/ARCHITECTURE.md` | §8 ganha a linha de conhecimento de produto separada de `KNOWLEDGE_DOC`; §6.3 inclui ajuda na coluna "funciona offline" |
| `migrations/` | **nenhuma** — conteúdo não é dado de negócio; `AI_TOOL_CALL` inalterada (chaves JSONB) |
| `docs/data/DER.md` | **nenhuma entidade nova**; registrar que ajuda não usa `KNOWLEDGE_DOC` e que a auditoria usa `input`/`output` JSONB |
| `web/control-plane` | `screens.js` (script clássico, `window.AMPARIUS_CP_SCREENS`), `help.js`, carga no `index.html`, CSS do painel; sem build |
| `web/staging/app` | `src/screens.js`, painel/rota de ajuda, renderer tipado e budget novo |
| `client/` e `relay/` | `build.rs` embute o catálogo; `screens.rs`; painel de ajuda no egui; cache em `<data>/help` com troca atômica, `previous` e `stale` |
| `deploy/staging/prepare-preview.sh` | copia `dist/help` para `app/help` e `manager/help` |
| `.github/workflows/ci.yml` | step no job `web` com `working-directory` na raiz: `node scripts/help/build.mjs --check`; step `node --test web/control-plane/tests/*.test.mjs` |
| CI (checks) | os 14 checks do §10, incluindo `HELP_MANIFEST_INCOMPLETE` e `HELP_PLANNED_EXPIRED` |

Requisitos funcionais propostos (PRD §6, módulo IA/Documentação):

- **RF-120** — Botão de ajuda contextual em toda tela e todo modal, abrindo a
  página do `help_id` daquele componente.
- **RF-121** — Base de conhecimento versionada em `docs/userguide` com
  frontmatter, seções fixas, índice gerado e cobertura obrigatória no CI.
- **RF-122** — Assistente responde sobre a UI com grounding na página de ajuda,
  citando `help_id` e versão, e recusa quando não há página.
- **RF-123** — Ajuda disponível offline no cliente/relay, com versão
  monotônica, troca atômica e estado `stale` explícito.
- **RF-124** — Ajuda em `pt-BR` com fallback declarado e estrutura pronta para
  `pt-PT`/`es-419`.
- **RF-125** — Auditoria de uso da ajuda pela IA (ator, `help_id`, versão,
  custo), sem PII e sem corpo de página no log.

Fatias verticais sugeridas, nesta ordem:

1. **HELP-01A — conteúdo, registros e gate:** frontmatter nas 4 páginas
   existentes; criar/ajustar as páginas do inventário real dos três apps;
   manifesto consolidado com `planned` + `deadline`; os três registros
   (`web/control-plane/screens.js`, `web/staging/app/src/screens.js`,
   `client/src/ui/screens.rs`, este último só como tabela de contrato); gerador,
   lint e gates. Sem UI de ajuda ainda.
2. **HELP-01B — backend Go:** carregamento do catálogo, três rotas, contrato
   `help-v1.md`, testes de contrato/erro/503.
3. **HELP-01C — UI nas três superfícies:** control plane (`help.js` + CSS),
   ERP web (painel, rota profunda, renderer tipado e budgets) e desktop
   (painel egui). Inclui o link "Como obter acesso" no T2 de entitlement.
4. **HELP-01D — IA:** índice compacto no contexto, ferramenta `get_help`,
   regras no system prompt e auditoria em `AI_TOOL_CALL.input/output`.
5. **HELP-01E — Rust/offline:** catálogo embutido, cache versionado no relay,
   `stale`, testes de caos e de ausência de rede.

## Lacunas e decisões abertas

Bloco único, com recomendação do arquiteto; nada aqui bloqueia as fatias
acima.

1. **Posição exata do botão em modal com cabeçalho denso.** Recomendo ícone
   `?` imediatamente à esquerda do fechar, com `F1` como atalho; se o modal já
   tiver três ou mais ações no cabeçalho, mover a ajuda para um menu `⋯`.
2. **Ajuda quando o módulo está bloqueado.** Recomendo manter a página
   `entitlement-modulo-bloqueado` acessível pelo link do T2 e pelo centro de
   ajuda; no T1 não há tela nem botão. Tela fora do RBAC do usuário não
   aparece no menu e não precisa de página própria.
3. **Métrica de uso da ajuda.** Recomendo contador local agregado (aberturas
   por `help_id`), sem PII, enviado junto do relatório de observabilidade;
   medir antes de decidir se vale um painel. Fora desta fatia.
4. **Busca textual dentro da ajuda.** Recomendo não implementar agora: o
   índice tem dezenas de páginas e o painel abre no contexto certo; busca por
   `keywords` no cliente já cobre o caso "não sei o nome da tela". Reavaliar
   acima de ~150 páginas.
5. **Prazo de `stale` para o relay.** Fixei 7 dias como sinal de aviso;
   confirmar com a operação se um catálogo de duas semanas ainda é aceitável
   em loja sem internet prolongada. O bloqueio nunca acontece.
6. **Publicação de `pt-PT`/`es-419`.** Recomendo publicar um locale só quando
   o corpus inteiro estiver traduzido e revisado por falante nativo (ADR 0049
   §8), mantendo o fallback `pt-BR` como comportamento defensivo da API.
