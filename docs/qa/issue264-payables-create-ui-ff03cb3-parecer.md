# Parecer QA — #264 (FIN-UI-05), reteste dos dois P2 de `b7953e4`

**11/12/2026 — `ff03cb3` sobre `b7953e4`, branch `feat/264-payables-create-fixes`,
commit local (sem push, sem merge, sem deploy).** Branch sem upstream. Parecer novo
em `docs/qa`, sem commit. Delta examinado: 4 arquivos, 42 inserções e 4 remoções
(`git diff --stat b7953e4..ff03cb3`): o marcador `data-scroll` em
`PayableCreate.jsx` e três arquivos de teste. Contra a `main` `4564940`, o conjunto
da branch continua com 9 arquivos, todos em `web/staging/app` — nenhum Go, SQL,
Caddy ou migração. CI do GitHub não foi usada como gate (decisão de 06/12); todos
os gates são locais.

Parecer-base: `docs/qa/issue264-payables-create-ui-b7953e4-parecer.md`.

## Veredito

**Merge liberado.** Os dois P2 que retiveram o merge estão fechados e
comprovados por mutação executada nesta revisão:

1. O teste do layout **falha** quando o aviso volta para dentro do
   `div[data-scroll]` (falha na asserção de contêiner, não na de ordem) e também
   quando o marcador é removido. A correção de produto (`data-scroll`) é o único
   byte de `src` no delta.
2. O teste de Esc/foco está versionado e usa o app real: a ajuda fecha, o diálogo
   de criação permanece com o rascunho (`12,34` e `2026-12-22`), o foco volta ao
   botão de ajuda e o segundo Esc fecha o modal. Mutações que invertem a ordem de
   fechamento, removem o botão ou suprimem a devolução de foco derrubam o teste.

A contrapartida: a remoção de `stopImmediatePropagation` **sobrevive** ao teste,
porque a garantia hoje está em `preventDefault()` + listener de `window` em fase
de captura, e o Radix também respeita `defaultPrevented`. É defesa em
profundidade redundante, registrada como P3 — não é regressão nem bloqueio.

## Gates locais (todos em `ff03cb3`, working tree limpo)

Windows, Node 22.22.3. `git diff --check 4564940..ff03cb3` = 0.

```text
npm test -- --maxWorkers=2 --testTimeout=60000
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  31 passed (31)
      Tests  321 passed (321)
exit 0

npm run build
entry: app-QMUJK732.js / app-4160fc3b90b4.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
fluxo              JS     teto    folga
app              29.9     30.0      0.1
home-app         40.9     41.0      0.1
ativacao         32.2     33.0      0.8
ajuda             4.0      6.0      2.0
financeiro       89.8     90.0      0.2
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
Gate de bundle: OK
exit 0

npm run help:check
HELP_OK: 33 páginas, índice 4194 bytes gzip, desktop validado pelo manifesto.
exit 0
```

- **CSP:** o hash `sha256-441zG27r…SkUJk=` é **idêntico** ao medido em
  `b7953e4`. O delta não toca Radix nem `Select`.
- **Orçamentos:** `app` 29,9/30,0 e `financeiro` 89,8/90,0 — iguais ao parecer
  anterior; nenhuma folga foi consumida.
- **Chunks medidos no `dist`:** `PayableCreate-WZCYWS27.js` 8.415 B crus /
  **3.571 B gzip** (antes 8.398 / 3.581); `app-QMUJK732.js` 13.973 B / 5.313 B;
  `financeiro-QL62RENE.js` 121.127 B / 31.598 B. Os nomes mudaram porque o mapa
  de chunks embutido no entry inclui o nome do chunk dinâmico; o tamanho do entry
  ficou igual (13.973 B).
- **Catálogo de ajuda:** 33 páginas, índice 4.194 B gzip e
  `docs/userguide/index-version.txt` = **24**, iguais a antes — a Documentação
  ainda não publicou nada.

## Mutações executadas (uma por vez, restauração por `git checkout --`)

Após cada mutação, `git diff --exit-code -- web/staging/app/src web/control-plane`
= 0. Nenhum arquivo de teste foi alterado.

| # | Arquivo | Mutação | Resultado |
|---|---|---|---|
| M1 | `PayableCreate.jsx` | mover o bloco do aviso para **dentro** do `div[data-scroll]`, mantendo-o antes do `fieldset` | **FALHA** em `payable-create.test.jsx:97` — `warning.closest("[data-scroll]")` deixa de ser nulo. A falha é da asserção de contêiner, **não** da de ordem (`:98` não chega a rodar) |
| M1b | `PayableCreate.jsx` | remover o atributo `data-scroll` | **FALHA** em `:96` — `installment.closest("[data-scroll]")` nulo. O teste não passa por tautologia: depende do marcador de produção |
| H1 | `PayableCreate.jsx` | remover `<HelpButton screen="erp.finance.payables" />` do cabeçalho do diálogo | **FALHA** — `Unable to find an accessible element with the role "button" and name /Abrir ajuda/` |
| H2 | `web/control-plane/help.mjs` | listener do Esc de `window` em fase de **bolha** (`true` → `false`), invertendo a ordem: Radix fecha antes da ajuda | **FALHA** em `app-payables-help.test.jsx:78` — `expect(create).toBeInTheDocument()`; o modal de criação sumiu junto com a ajuda |
| H3 | `help.mjs` | remover `trigger.focus()` ao fechar | **FALHA** em `:81` — foco não volta ao botão de ajuda |
| H4 | `PayableCreate.jsx` | `onOpenChange` inerte, o modal não fecha por Esc | **FALHA** em `:83` — `expect(create).not.toBeInTheDocument()` |
| H5 | `help.mjs` | remover `event.stopImmediatePropagation()` | **PASSA** — o Radix (`react-dismissable-layer`) só fecha se `!event.defaultPrevented`; o `preventDefault()` da ajuda, em captura de `window`, já basta. P3, não bloqueio |
| M4 | `TitleDetail.jsx` | `{false && <p>{title.data.description}</p>}` | **FALHA** em `title-detail.test.jsx:68` (caso com descrição) |
| M6 | `title-detail.pt-BR.json` | `"open"` de "Em aberto" para "Aberto" | **FALHA** em `title-detail.test.jsx:59` — `getAllByText("Em aberto")` cai de 2 para 1 |

Depois das mutações, os quatro arquivos afetados rodam **40/40**, exit 0.

## Os testes usam o componente/app real

- `app-payables-help.test.jsx` importa `@/AuthenticatedApp.jsx` e `@/app.js`,
  faz login real pela sessão, abre o diálogo clicando no botão **"Nova conta"**
  da tela real de Contas a pagar (`:58`), e usa o `HelpButton` renderizado pelo
  `PayableCreate`. O painel é buscado com `within(create)` (`:68`), o que também
  prova que a ajuda é anexada **dentro** do `[role=dialog]` do Radix. Não há
  diálogo sintético; o único stub é `HTMLDialogElement.showModal/close`, porque
  o jsdom não implementa `<dialog>` nativo (limite declarado em "(c)").
- `payable-create.test.jsx` renderiza o `FinanceiroModule` real e abre o
  `PayableCreate` real; `:96-98` fixa as duas propriedades do layout (campo
  dentro, aviso fora) e a ordem.
- `title-detail.test.jsx` renderiza o `TitleDetail` real com as mensagens reais;
  `:59` fixa "Em aberto" no título e na parcela, `:64-70` cobre descrição
  presente e ausente sem parágrafo vazio.

## Regressão

Os quatro arquivos de maior risco, 40/40, exit 0:

- **Contas a pagar:** criação à vista/parcelada, duplicata, chave por corpo,
  retry, 400/404/409/200, três cliques em voo, troca de CNPJ e foco com Esc
  (`payable-create.test.jsx`, 12 testes).
- **Lista:** `titles-table.test.jsx` — "Sem contraparte" e colunas.
- **Parcelas/baixa e aviso de teto:** `title-detail.test.jsx` (19 testes),
  inclusive "9: aprovação mantém o saldo e retoma manualmente com o id recebido".
- **Ajuda:** `app-payables-help.test.jsx` — lista, detalhe, diálogo, clique, F1,
  foco e contagem de 5 requisições de ajuda.

Suíte completa 321/321 (era 319; +2 do `it.each` da descrição). Nenhum defeito de
produto novo encontrado.

## (a) Merge

**Liberado para `ff03cb3`.** Os dois critérios de aceite retidos estão cumpridos
e comprovados por mutação. Não há bloqueio de produto, de gate ou de contrato.
Recomendação: mergear como está, sem follow-up obrigatório.

## (b) Condições de publicação

O commit não muda Go, SQL, Caddy nem migração. Permanecem três condições
independentes, iguais às do parecer anterior:

1. **Documentação (bloqueia a experiência):**
   `docs/userguide/erp-financeiro-contas-a-pagar.md:28` ainda diz "a lista e o
   detalhe são somente leitura" e não existe seção "Nova conta". Com o "?" dentro
   do formulário, o guia contradiz a tela. Precisa publicar campos, aviso de
   duplicata, parcelamento, idempotência/replay e erros.
2. **API nova por causa do catálogo:** `indexVersion` segue **24** e o índice
   segue 4.194 B gzip. Publicar a seção muda o índice e exige imagem nova da API
   com o catálogo, mesmo sem diff de Go.
3. **Web depois da API:** o catálogo é assado no bundle
   (`HELP_CATALOG_HASH`). Ordem: API (catálogo) → web (`app-QMUJK732.js` ou o SHA
   final). O Caddy atual já cobre a consulta de duplicata
   (`deploy/staging/Caddyfile:148`: `/v1/finance/titles/duplicates`).

**Sem migração nova:** a 0075 já está aplicada (goose 75); este delta não toca
`migrations/`.

## (c) Sem prova até o navegador

- Empilhamento real do `<dialog>` nativo da ajuda sobre o Radix (top layer) e
  foco preso com dois modais. O jsdom só prova a ordem dos eventos e a contenção
  no DOM.
- Layout do aviso e do rodapé em 720p com **2+ duplicatas reais** e descrição
  longa; o print anterior tinha `count 2` com um único link (resposta simulada).
- Que o "?" do formulário abre a página **com a seção "Nova conta"** — depende da
  Documentação.
- Número real de requisições de duplicata sob latência (o teste usa `fetch`
  simulado).
- Textos de Parcelas, Caixa e Aprovações nas telas após as trocas de chave
  (comportamento coberto; tela não).
- Imagem/digest da API, catálogo servido no edge e smoke com dados de teste — sem
  acesso a VPS/banco nesta rodada.

## Observações (P3)

- **`stopImmediatePropagation` redundante (H5):** a proteção real é
  `preventDefault()` + captura de `window`; o Radix também respeita
  `defaultPrevented`. O teste pega a troca para bolha (H2), que é a regressão
  provável. Manter a chamada é barato; não exige teste próprio.
- **`data-scroll` é âncora de teste, sem CSS.** Não há estilo associado; serve só
  para o teste de layout. Documentar no código se virar contrato de layout.
- **Rótulos de status fora do escopo:** "Baixado"/"Parcial" (lista) e
  "Pago"/"Parcialmente pago" (detalhe) seguem divergentes; o item 6 unificou só
  "Em aberto". Decisão de produto pendente.
- **Contagem de ajuda no teste** (`Array(5)`) é sensível a novas telas que
  consultem a mesma página; aceitável, mas quebra junto com o app.

## NEEDS INPUT / NEEDS EVIDENCE (para o Líder)

- **NEEDS INPUT:** autorizar a publicação assim que a Documentação entregar a
  seção "Nova conta", ou aceitar publicar o web antes e registrar a contradição
  do guia. **Default:** esperar a Documentação; API antes do web.
- **NEEDS EVIDENCE:** após a Documentação, o `indexVersion` novo, o digest da
  imagem da API, o entry web publicado e a saída do smoke no edge.
- **NEEDS EVIDENCE:** confirmar se o print de 1280×720 veio de resposta simulada;
  se veio de hml, faltam dois links reais para a mesma duplicata.
- **NEEDS INPUT:** decidir a unificação dos demais rótulos de status
  (P3 acima).

## Estado do repositório ao fim

HEAD `ff03cb3`; branch sem upstream (nada publicado); `src`, `tests` e
`web/control-plane` sem diff; `dist`/`index.html` gerados (ignorados). Somente os
pareceres/evidências não rastreados que já existiam, mais este parecer. Nenhum
dado real foi alterado nesta revisão.
