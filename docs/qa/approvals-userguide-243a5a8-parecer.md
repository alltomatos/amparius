# Parecer — documentação da fatia de Aprovações (`243a5a8`)

Data: 11/12/2026 · Analista de Sistemas
Commit revisado: `243a5a8` (branch `feat/approvals-userguide`, pai `fd8ebb6`, sem push)
Escopo: guia do usuário novo, ajuda ligada, contrato com os 409, parecer e
7 prints de hml, README/guia geral e índice 25→26.
Método: leitura do diff e do código atual, gate local do client web e teste
jsdom temporário da ajuda (removido depois; sem commit).

## Veredito

**MERGE NÃO LIBERADO como está. PUBLICAÇÃO NÃO LIBERADA.**

Um bloqueio P2 de uma linha: o guia afirma que o "?" do cabeçalho e o F1 abrem
a página na aba Aprovações, mas **não existe acionador de ajuda nessa aba** — nem
"?" nem F1 abrem nada. Todo o resto do commit passa: contrato, mapeamento de
ajuda, índice, build, suíte e Trello. Corrigida a frase (ou implementado o
acionador), o merge libera.

## O que passa, com evidência

### 1. Guia contra o código (um item falha; o resto confere)

Conferido em `web/staging/app/src/modules/financeiro/ApprovalQueue.jsx`,
`.../financeiro/index.js`, `AuthenticatedApp.jsx`, `help-panel.js`,
`screens.js` e no locale `finance.pt-BR.json`:

- três motivos de bloqueio na ordem certa e com o texto exato: permissão
  ("Você não pode decidir este pedido."), autoaprovação ("Você solicitou este
  pedido e não pode decidi-lo.") e empresa ("Você só pode decidir pedidos da
  empresa ativa."); `disabled` nativo + `title` + texto ao lado;
- botões fora da ordem de tabulação e sem abrir diálogo;
- nomes com fallback de 8 caracteres (`abbreviated`) e `requested_by_name` /
  `decided_by_name` opcionais; nomes resolvidos por tenant (`AppUserNames`),
  nunca por JOIN;
- decisão com motivo opcional; nota gravada em `approval_decision.note` e não
  serializada em nenhuma resposta — não é exibida, como o guia diz;
- 409 de pedido já decidido fecha o diálogo e recarrega; demais 409 mostram a
  mensagem genérica;
- foco: cancelar devolve ao botão; decidir leva ao `h2` quando o botão de origem
  sumiu (testes `approval-queue.test.jsx`, grupos de foco);
- permissões por `kind` no servidor (`decisionPermission`) e quatro olhos /
  empresa por id (`RequestedBy == decidedBy`, `CompanyID != decidedByCompanyID`);
- offline e 429 bloqueiam a decisão, sem fila de envio; testes 8 e 9 do
  `approval-queue.test.jsx` cobrem;
- aba escondida sem `finance:read` e deep link com mensagem própria.

Duas imprecisões menores (P3), sem impacto de comportamento:

1. a tabela de erros atribui a `APPROVAL_NOT_GRANTED` também o caso de **lote**
   de caixa. No código o lote é `CASH_BATCH_INVALID_STATE`
   (`applyCashBatchDecision` → `writeFinanceProductionServiceError`); só a
   mensagem exibida é a mesma (genérica). O contrato separa certo; o guia não.
2. "aprovar uma baixa apenas libera a repetição manual da baixa **pelo
   solicitante**": o servidor não exige que quem repete seja o solicitante —
   qualquer `finance:write` com o `approval_id` aprovado, mesmo valor e parcela,
   repete a baixa. O correto é "por quem tem `finance:write`".

Também vale apertar a frase "Enquanto o detalhe está aberto, a fila não consulta
de novo": abrir o detalhe dispara um `GET /v1/finance/approvals` sem `status`
(é assim que o detalhe carrega; o próprio parecer de hml mede 267 ms). O que não
existe é atualização automática por trás.

### 2. Bloqueio P2 — a ajuda prometida não existe na aba

Guia, seção Ações: *"o '?' no cabeçalho da página e a tecla F1 abrem esta
página, também na aba Aprovações."*

Fato: `AuthenticatedApp.jsx` passa `help` ao `AppShell` **só na Home**; rotas de
módulo não recebem botão de ajuda no cabeçalho. No Financeiro, o único
`HelpButton` é o de Contas a pagar (`index.js`, `PayableActions`). A aba
Aprovações não renderiza nenhum `[data-help]`.

Teste jsdom temporário (mesmo harness do `app-payables-help.test.jsx`, rota
`#/m/financeiro/aprovacoes`, `/v1/finance/approvals` e `/v1/companies`
mockados), resultado:

```
DATA_HELP_NA_ABA: []
F1_ABRIU_DIALOGO: false
HELP_FETCHES: []
```

Ou seja: nem "?" nem F1; nenhuma requisição de ajuda. A página só é alcançável
por link profundo (`#/help/erp-financeiro-aprovacoes`), que não é affordance de
tela. O cartão `68VRzHUG` ("Ajuda contextual nas abas do Financeiro
(Parcelas/Aprovações/Caixa)") registra exatamente essa lacuna — a documentação
não pode declarar resolvido o que o cartão ainda pede.

Como corrigir (escolher um):
- **opção A (menor):** tirar a promessa do guia e dizer que a página está
  publicada, mas ainda sem acionador na aba (F1/"?" ficam para o `68VRzHUG`);
- **opção B:** renderizar `HelpButton screen="erp.finance.approvals"` no painel
  da aba (uma linha em `index.js`), o que torna "?" e F1 verdadeiros — mas
  passa a ser mudança de código, com novo bundle e reteste em hml.

### 3. Ajuda: mapeamento e índice

- `help-panel.js`: `aprovacoes` (com ou sem `?id=`) → `erp.finance.approvals`.
- `screens.js`: `erp.finance.approvals` → `erp-financeiro-aprovacoes`.
- `help-coverage.json`: nova entrada `published`, `screenId` sem colisão.
- `npm run help:check`: `HELP_OK: 34 páginas, índice 4363 bytes gzip, desktop
  validado pelo manifesto.`
- Índice gerado: `indexVersion 26`, 34 páginas, 32 telas,
  `screens["erp.finance.approvals"] = ["erp-financeiro-aprovacoes"]`.
- Publicadas no `fd8ebb6`: 33; no `243a5a8`: 34; nenhuma página removida e o
  manifesto só ganha a entrada nova (comparação do `help-coverage.json` e dos
  frontmatters dos dois commits).

O mapeamento está certo; o que falta é o gatilho (item 2).

### 4. Contrato

Conferido no handler e no repositório:

- criação por `cash_session_id`: sessão precisa estar `closed`,
  `requires_approval`, sem `approval_id` e com os três valores persistidos; senão
  `409 CASH_SESSION_APPROVAL_NOT_PENDING` (`RequestCashCloseApproval`);
- decisão de `cash_close` obsoleto: `ErrApprovalNotGranted` → `409
  APPROVAL_NOT_GRANTED`; decisão de `cash_batch` fora de `pending_approval`:
  `ErrCashBatchInvalidState` → `409 CASH_BATCH_INVALID_STATE`;
- rollback: decisão, transição do recurso, auditoria e outbox rodam no mesmo
  `WithTenantTx`. Falha na revalidação reverte tudo — sem `approval_decision`,
  sem auditoria de sucesso e sem `finance.approval.decided`; o pedido continua
  `pending`;
- o texto não inverte as rotas: `CASH_SESSION_APPROVAL_NOT_PENDING` é criação;
  `APPROVAL_NOT_GRANTED`/`CASH_BATCH_INVALID_STATE` são decisão;
- cliente: qualquer 409 fora de `APPROVAL_ALREADY_DECIDED` cai na mensagem
  genérica — o contrato diz isso explicitamente.

### 5. Gate local

- `npm run help:check` — OK (acima).
- `npm run build` — gate de bundle OK; `entry: app-7JYIN7YK.js`; financeiro
  89,8/90,0 KB; CSS 9,0/11,0; CSP Select
  `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` (o mesmo do parecer de
  hml).
- `npm test` (client web) — 70 testes Node OK e 31 arquivos/327 testes vitest
  OK, incluindo `approval-queue`, `help-ui` e `app-payables-help`.
- Nenhuma migração e nenhuma mudança de Caddy no commit.

### 6. Trello

- `bKUJbhvh` (Em execução): registra o estado real — publicado em hml com
  ressalvas (`fd8ebb6`, API 18092, `app-DPAZSATB.js`, catálogo 25), guia e
  contrato em commit local, publicação pendente; checklist com o único item
  aberto sendo o guia. O 409 é descrito como `APPROVAL_NOT_GRANTED` no handler,
  com `CASH_SESSION_APPROVAL_NOT_PENDING` na criação e corpo do 409 não
  capturado — bate com o código.
- `DDJDZPdO`: descreve o A1 sem inventar código; diz explicitamente que o corpo
  do 409 em hml não foi capturado e que é hipótese a decidir. Correto.
- Ressalva de higiene: o cartão original do mesmo escopo (`NrYuE6v6`, "Fila")
  continua aberto como "sem responsável" embora o trabalho esteja entregue —
  duplicata que faz a fila parecer maior do que é. Fechar ou apontar para
  `bKUJbhvh`.

## (a) Merge

**Não liberado como está.** Condição única de merge: resolver o item 2 (opção A
ou B). Os dois P3 do guia (lote/`APPROVAL_NOT_GRANTED`, "pelo solicitante") e o
ajuste do "consulta de novo" entram na mesma correção, porque é o mesmo arquivo.

## (b) Publicação (depois do merge corrigido)

1. API primeiro, com o catálogo 26 (a web atual continua funcionando: a página
   nova não é referenciada pela web antiga);
2. web do mesmo topo em seguida (mudam `screens.js`/`help-panel.js`); se a opção
   B for escolhida, o bundle muda e o hash de CSP/entry precisa ser conferido de
   novo no hml;
3. sem migração e sem Caddy neste corte.

Enquanto o bloqueio existir, publicar o catálogo 26 expõe uma página que ensina
um "?" inexistente — por isso a publicação também não libera agora.

## (c) O que só o hml prova

- aprovar um `cash_close` **válido** e ver a sessão fechar de fato (nunca feito:
  não havia aprovador na Filial);
- o corpo/código do 409 do pedido obsoleto do A1 (mensagem genérica na tela);
- 403 `SELF_APPROVAL_NOT_ALLOWED`/`COMPANY_NOT_ALLOWED` e 404 forçados por API;
- 409 `APPROVAL_ALREADY_DECIDED` por corrida entre dois aprovadores;
- escopo financeiro restrito (a fila restrita não foi exercitada);
- 429, offline, duplo envio, duas abas, sessão expirada, Esc/Enter e leitor de
  tela em navegador real (jsdom cobre parte);
- a página renderizada no hml **depois** da publicação (catálogo 26) e, se a
  opção B for escolhida, o "?"/F1 na aba.

## NEEDS INPUT (para o Líder)

- **Decisão:** corrigir o texto do guia (opção A) ou implementar o `HelpButton`
  na aba (opção B).
  **Default:** opção A agora, mantendo `68VRzHUG` para o acionador — preserva o
  corte documental e não mistura código de UI sem reteste.

## NEEDS EVIDENCE

- Código real do corpo do 409 do A1 em hml (segue não provado).
- Um `cash_close` pendente decidido por aprovador da mesma empresa, com a sessão
  fechando de verdade.

## Não verificado

- Testes Go não reexecutados (o commit não altera Go); o handler e o repositório
  foram lidos no HEAD.
- Não abri o hml nesta revisão: os prints e o parecer de `fd8ebb6` foram aceitos
  como evidência do estado publicado, e o comportamento da ajuda foi provado em
  jsdom contra o código atual.

Parecer novo em `docs/qa/approvals-userguide-243a5a8-parecer.md`, sem commit.
