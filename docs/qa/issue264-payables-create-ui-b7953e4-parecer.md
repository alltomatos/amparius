# Parecer QA — #264 (FIN-UI-05), correções de criação e detalhe de contas a pagar

**11/12/2026 — `b7953e4` sobre a `main` `4564940`, branch
`feat/264-payables-create-fixes`, commit local (sem push, sem merge, sem deploy).**
Parecer novo em `docs/qa`, sem commit. Revisão de client web; backend, Caddy e
migrações não mudam neste commit (`git diff --stat 4564940..b7953e4`: 7 arquivos,
todos em `web/staging/app`). CI do GitHub não foi usada como gate (decisão de
06/12); todos os gates são locais.

Pareceres-base lidos: `docs/qa/issue264-payables-create-ui-a567c58-reteste.md` e
`docs/qa/hml-264-payables-create-5183a6c-2026-12-11.md`. Print recebido do
Frontend: `264-duplicata-1280x720.png` (1280×720), anexo ao relato dele.

## Veredito

**Código aprovado; merge retido apenas por dois testes de regressão prometidos e
não entregues (P2).** Os 7 itens funcionam no código e nos gates locais. O item 1
tem a correção certa, mas o teste apresentado como proteção da regressão **não
falha** quando o aviso volta para dentro da área rolável (mutação executada). O
item 7 não tem teste versionado; a lógica foi provada com teste descartável, e o
empilhamento visual fica para o navegador.

Nenhum defeito de produto foi encontrado. Não há bloqueio de Esc pela ajuda.

## Gates locais (todos no commit `b7953e4`)

Windows, Node 22.22.3, dependências já instaladas (`node_modules` presente);
`git diff --check 4564940..b7953e4` = 0.

```text
npm run test:node
# tests 70
# pass 70
# fail 0
exit 0

npm test -- --maxWorkers=2 --testTimeout=60000
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# pass 70
 Test Files  31 passed (31)
      Tests  319 passed (319)
exit 0

npm run build
entry: app-XOTMGFPX.js / app-4160fc3b90b4.css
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

Chunks medidos no `dist` deste build: `app-XOTMGFPX.js` 13.973 B crus / 5.315 B
gzip; `financeiro-LXVWWXT5.js` 121.127 B / 31.600 B; **`PayableCreate-YTCM7GPR.js`
8.398 B / 3.581 B gzip** — o chunk dinâmico de Nova conta subiu 256 B gzip em
relação ao reteste anterior (3.325 B) e continua sem teto próprio no
`budgets.json`. O fluxo `financeiro` medido é o estático, com **0,2 KB de folga
(entre 150 e 250 B)**; qualquer novo byte no fechamento estático do Financeiro
estoura o gate.

## Veredito por item

| # | Item | Veredito | Evidência |
|---|---|---|---|
| 1 | Aviso de duplicata e botões fora da rolagem | **Aprovado no produto; reprovado no teste** | Código: aviso e rodapé fora do `div.overflow-auto p-1`; print mostra aviso e Cancelar/Salvar visíveis em 1280×720. Mutação M1 **sobrevive** (ver abaixo). |
| 2 | Debounce 300 ms, blur imediato, cache por estado | **Aprovado** | Uma requisição por estado (cache por `party_id+amount_cents+due_date`); aviso só com `warning.query === query`; abort e guarda `mounted` no unmount. M2a e M2b mortas. Observações P3. |
| 3 | Rótulos do parcelado | **Aprovado** | `Valor total (R$)`/`1º vencimento` no topo, `Valor da parcela N`/`Vencimento da parcela N` nas parcelas; à vista mantém `Valor (R$)`/`Vencimento`. M3a e M3b mortas. |
| 4 | Descrição no cabeçalho do detalhe | **Aprovado por código/contrato; sem teste** | `<p>{title.data.description}</p>` condicional, texto escapado pelo Preact (sem `dangerouslySetInnerHTML`); `GetTitleByID` seleciona `description` (`repository.go:603`) e `titleResponse` a expõe (`http.go:66`). M4 **sobrevive**. |
| 5 | "Sem contraparte" na lista e no detalhe | **Aprovado** | Lista (`finance.titles.counterparty_unknown`) e detalhe (`noParty`) com o mesmo texto. M5 morta na lista; detalhe sem teste. |
| 6 | "Em aberto" unificado | **Aprovado para `open`** | Lista já usava "Em aberto"; detalhe/parcelas passaram de "Aberto" para "Em aberto". Caixa usa `finance.cash.status_*` ("Aberta") e Aprovações usa `finance.approvals.*`, intactos. M6 **sobrevive** (nenhum teste fixa "Em aberto" no detalhe). |
| 7 | HelpButton dentro do diálogo | **Aprovado na lógica; sem teste versionado** | Teste descartável (não commitado) provou: ajuda anexada dentro do `[role=dialog]`, `showModal` chamado, Esc fecha **só** a ajuda, o modal de criação continua aberto e `onClose` não é chamado, foco volta ao botão de ajuda, segundo Esc fecha o modal. |

## Mutações

Executadas uma por vez em `web/staging/app`, com restauração por
`git checkout --` e confirmação `git diff --exit-code -- src` = 0 após cada uma.

| # | Arquivo | Mutação | Resultado |
|---|---|---|---|
| M1 | `PayableCreate.jsx` | mover aviso para **dentro** do `div.overflow-auto`, antes dos campos | **PASSA** (`--testNamePattern "mantém o aviso"`: 1 passed, exit 0) — o teste só compara ordem com o campo da parcela, não pertence ao contêiner de rolagem. **Não protege a regressão do hml.** |
| M2a | `PayableCreate.jsx` | remover a guarda `if (!requests.current.has(query))` | **FALHA** em `tests/payable-create.test.jsx:109` (`expected 1, got 2`), exit 1 |
| M2b | `PayableCreate.jsx` | `warning?.result` no lugar de `warning?.query === query` | **FALHA** em `:114` (`expected 2, got 1`), exit 1 — o aviso obsoleto não sai do DOM e a espera pela nova consulta termina cedo |
| M3a | `PayableCreate.jsx` | rótulos do topo sempre `amount`/`date` | **FALHA** em `:177` (`Valor total (R$)`), exit 1 |
| M3b | `PayableCreate.jsx` | rótulos das parcelas `amount`/`date` + número | **FALHA** em `:179` (`Vencimento da parcela 1`), exit 1 |
| M4 | `TitleDetail.jsx` | esconder a descrição (`false &&`) | **PASSA** (title-detail + titles-table: 25/25, exit 0) — nenhum teste cobre descrição |
| M5 | `finance.pt-BR.json` | voltar para "Contraparte não resolvida" | **FALHA** em `titles-table.test.jsx:66`, exit 1 |
| M6 | `title-detail.pt-BR.json` | voltar `open` para "Aberto" | **PASSA** (title-detail: 17/17, exit 0) — nenhum teste fixa o rótulo |

Depois das mutações: `payable-create`, `title-detail`, `titles-table` e
`app-payables-help` → 38/38, exit 0; `src` sem diff.

## Item 2 — análise das dúvidas levantadas

- **Uma requisição por estado:** a chave do `Map` é `party_id=…&amount_cents=…&due_date=…`; blur, submit e o timer de 300 ms consultam o mesmo `Map`. Confirmado no código e no teste (`calls()` fica em 1 ao repetir o blur e vai a 2 só quando o estado muda).
- **Aviso obsoleto:** `duplicate = warning?.query === query ? warning.result : null`; ao mudar o estado, o aviso antigo desaparece imediatamente e só volta o resultado da consulta daquele estado. M2b mostra que o teste pega a quebra.
- **Abort no unmount / estado após desmontar:** `lookup` é um `AbortController` de instância, abortado no cleanup; o `.catch` do abort vira `{unavailable:true}`, mas `mounted.current` já é `false`, então não há `setWarning`. O `activeQuery.current` é atribuído no render, o que é um cheiro (efeito colateral em render), mas o Preact renderiza de forma síncrona e não há render descartado hoje. **P3.**
- **Aviso errado ao reabrir:** não. `PayableActions` monta o formulário condicionalmente (`open && Create`, `index.js:85`); fechar desmonta, e reabrir cria `Map`, `AbortController` e `activeQuery` novos. O cache de promessa rejeitada não atravessa a reabertura.
- **P3 real:** um `{unavailable:true}` (rede/503) fica **cacheado** enquanto o diálogo está aberto; repetir blur ou salvar no mesmo estado não tenta de novo. Sugestão: não guardar o resultado quando for `unavailable` (ou apagar a entrada) para permitir uma nova tentativa.
- **P3 de teste:** `expect(calls()).toHaveLength(0)` logo após `fillSupplier` depende de os 300 ms reais não terem passado; em máquina muito lenta pode oscilar. Usar timer falso ou esperar o estado estabilizar.

## Item 1 — evidência e lacuna

O print em 1280×720 mostra o aviso acima da rolagem e o rodapé Cancelar/Salvar
fixo e visível — a correção visual está comprovada nesse estado. Duas ressalvas:

1. **Teste:** o único teste novo ("mantém o aviso antes dos campos das parcelas") compara a posição do aviso com `Valor da parcela 1`; com o aviso dentro do `div.overflow-auto` ele continua antes da parcela e **passa** (M1). Falta uma âncora estável no contêiner (ex.: `data-scroll` no `div.overflow-auto`) e `expect(warning.closest("[data-scroll]")).toBeNull()`.
2. **Print:** mostra "(2)" com um único link "Abrir título 1". O código mapeia todos os `title_ids`, então isso é compatível com resposta simulada, não com o contrato real (2 ids → 2 links). Além disso, o bloco do aviso tem `max-h-24` com rolagem interna: com 3+ duplicatas, os links seguintes ficam ocultos sem rolar o próprio bloco. O aviso está visível, a lista completa não. **P3.**

## Item 7 — ajuda sobre o modal

- O `HelpButton` dentro do diálogo aponta `data-help="erp.finance.payables"` → página `erp-financeiro-contas-a-pagar`, existente no catálogo de 33 páginas.
- `openHelp` anexa o `<dialog>` **dentro** do `[role=dialog]` do Radix e chama `showModal()`; o listener de Esc é `window` em fase de captura com `stopImmediatePropagation`. O Esc do Radix não é acionado; o teste descartável confirmou a ordem (ajuda fecha → modal continua → segundo Esc fecha o modal).
- Foco: abre no botão "Fechar" da ajuda; ao fechar, volta ao botão de ajuda do modal; ao fechar o modal, volta ao botão "Nova conta" (teste existente).
- **Sem teste versionado:** o teste de ajuda existente (`app-payables-help.test.jsx`) cobre lista e detalhe, não o formulário; `payable-create.test.jsx` só confere o `data-help` do botão. **P2** commitar um teste equivalente ao descartável.
- **Não provado no navegador:** empilhamento real do `<dialog>` nativo sobre o Radix (top layer), foco preso com dois modais e o comportamento com zoom/720p.

## Regressões verificadas

Suíte completa 319/319 (exit 0). Em particular:

- **Contas a pagar:** criação à vista/parcelada, validação de soma, 400/404/409/200, uma chave por corpo e renovação após 201 (testes 67–203).
- **Parcelas (baixa):** `title-detail.test.jsx` 17/17 — baixa, saldo, 409 com saldo atualizado, repetição após resposta perdida, aprovação (`APPROVAL_REQUIRED`), sessão de caixa, offline e retorno de foco.
- **Aviso de teto:** teste "9: aprovação mantém o saldo e retoma manualmente" passa; a mensagem está em `title-detail.pt-BR.json` e não foi tocada.
- **Caixa e Aprovações:** usam `finance.pt-BR.json`; a única chave alterada nesse arquivo é `finance.titles.counterparty_unknown`. "Aberta"/"Fechada" e "Pendente/Aprovado/Rejeitado" intactos.
- **Ajuda:** `app-payables-help.test.jsx` e `help-ui.test.jsx` passam; catálogo 33 páginas.

## (a) Merge

**Não liberado ainda.** Não por defeito de produto: o código dos 7 itens está
correto e os gates passam. O bloqueio é o critério de aceite do item 1
("o teste tem que falhar se o aviso voltar para dentro da rolagem"), que **não**
é cumprido pelo teste atual (M1 passa), e a ausência de teste versionado para o
Esc/foco do item 7. Duas adições pequenas fecham o merge:

1. `data-scroll` no `div.overflow-auto` e asserção de que o aviso não é
   descendente dele (mata M1).
2. Teste do item 7: abrir a ajuda pelo botão do modal, Esc fecha só a ajuda, o
   modal continua, foco volta ao botão; segundo Esc fecha o modal.

Rode os gates de novo no SHA final e cole a saída. Se o Líder preferir mergear
antes, que registre explicitamente que os dois testes viram follow-up — a
recomendação é não.

## (b) Publicação

O commit não muda Go, SQL nem Caddy. A publicação tem três condições
independentes:

1. **Documentação (bloqueia a experiência):** `docs/userguide/erp-financeiro-contas-a-pagar.md`
   ainda diz "a lista e o detalhe são somente leitura" e **não tem** a seção
   "Nova conta". Com o HelpButton dentro do formulário, o "?" abre um guia que
   contradiz a tela. A Documentação precisa publicar a seção (campos, aviso de
   duplicata, parcelamento, idempotência/replay, erros) e corrigir a frase antes
   do corte.
2. **API nova por causa do catálogo:** o catálogo de ajuda é servido pela API
   (`/v1/help/index`, `/v1/help/{id}`) e embutido na imagem. Publicar a seção
   muda o `indexVersion` (hoje 24) e exige imagem nova da API com o catálogo
   novo, mesmo sem diff de Go.
3. **Web novo depois da API:** o catálogo também é assado no web
   (`HELP_CATALOG_HASH`) para as páginas estáticas. Publicar web e API fora de
   ordem deixa hash/índice divergentes. Ordem: API (catálogo) → web
   (`app-XOTMGFPX.js` ou o SHA final), com o Caddy atual
   (`deploy/staging/Caddyfile:148` já encaminha `/v1/finance/titles/duplicates`).

Sem migração nova: a 0075 já está aplicada (goose 75). Smoke mínimo no edge, com
dados de teste: duplicata com 401/200; uma requisição por estado no Network;
aviso visível sem rolar em 1280×720; ajuda abre sobre o modal e Esc fecha só ela;
descrição no detalhe; rótulos do parcelado; "Sem contraparte"/"Em aberto" em
lista e detalhe; Parcelas/Caixa/Aprovações sem mudança; 0 CSP/JS/5xx.

## (c) Sem prova até o navegador

- Layout do aviso e do rodapé em 720p com **2+ duplicatas reais** e descrição longa (o print recebido parece resposta simulada: count 2, um link).
- Empilhamento real da ajuda sobre o modal Radix e foco preso com dois modais.
- Que o "?" do formulário abre a página **com a seção "Nova conta"** — depende da publicação da Documentação.
- Número real de requisições de duplicata sob latência (o teste usa `fetch` simulado).
- Textos de Parcelas/Caixa/Aprovações nas telas após a troca de chaves (os testes cobrem comportamento, não todas as telas).
- Catálogo/`indexVersion`, imagem da API e smoke do edge — sem acesso a VPS/banco nesta rodada.

## NEEDS INPUT / NEEDS EVIDENCE (para o Líder)

- **NEEDS INPUT:** autorizar o commit dos dois testes P2 (item 1 e item 7) nesta
  branch, ou aceitar o merge com follow-up registrado. **Default:** commitar os
  dois antes do merge.
- **NEEDS EVIDENCE:** após a Documentação publicar, o `indexVersion` novo do
  catálogo, o digest da imagem da API, o entry web publicado e a saída do smoke.
- **NEEDS INPUT:** decidir se "Baixado"/"Parcial" (lista) e "Pago"/"Parcialmente
  pago" (detalhe) também devem ser unificados — o item 6 unificou só "Em aberto";
  a divergência restante é observação P3, não regressão.
- **NEEDS EVIDENCE:** confirmar se o print 1280×720 veio de resposta simulada;
  se veio de hml, o caso com 2 duplicatas reais precisa de novo print com os dois
  links.

## Estado do repositório ao fim

HEAD `b7953e4`; branch sem upstream (nada publicado); `src` e `tests` sem diff;
apenas os pareceres/evidências não rastreados que já existiam. Nenhum dado real
foi alterado nesta revisão.
