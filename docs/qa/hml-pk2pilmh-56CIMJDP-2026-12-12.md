# Fechamento de caixa com aprovação em hml (`803b805`, web `app-56CIMJDP`)

> **Reteste em 12/12/2026, 17:03–17:25:** o bloqueador do `client-api.js` foi
> corrigido e os itens 3, 5 e 6 foram refeitos. Ver
> `docs/qa/hml-pk2pilmh-reteste-56CIMJDP-2026-12-12.md` (APROVADO COM
> RESSALVAS por item).

**Veredito: REPROVADO.** O servidor faz o que a fatia promete — cria o pedido,
reusa o mesmo pedido na repetição, responde `409 APPROVAL_NOT_GRANTED` quando o
caixa muda e fecha em `200` com `approval_id`. **A tela publicada em hml não
consegue fazer nada disso**: o `/client-api.js` servido pela borda é o de
10/12/2026, anterior à fatia, e não mapeia `requires_approval`/`approval_id`
nem conhece `getApproval` ou o `approvalId` do close. Com isso o Caixa não lê o
pedido, não mostra pendente/aprovado/rejeitado, não bloqueia movimento nem
fechamento e nunca oferece "Concluir fechamento". O operador fica sem caminho
de UI para fechar a sessão depois de uma aprovação.

Os itens 1, 2, 4 e 7 estão provados. Os itens 3 e 5 **falham na tela** (o
comportamento do servidor foi provado à parte). O item 6 não pôde ser
observado porque a tela nem chega a renderizar o pedido antigo.

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `803b805` (18097), goose 75, sem migração |
| Web | entry `app-56CIMJDP.js`; `financeiro-C35MGSPB.js`; CSS `app-83a41ace6a7f.css` |
| Clássicos | `/client-api.js` **de 10/12/2026, 31.810 B, sem o código da fatia** |
| Catálogo | `indexVersion` 32, 34 páginas, `erp-financeiro-caixa-fechar` v3 |
| Sessões usadas | `ronaldo@amparius.com` (operador/owner) e `aprovador.homolog0612@example.com` (aprova baixa de caixa) |

## Resultado por item

| # | Item | Resultado | Evidência |
| --- | --- | --- | --- |
| 1 | Ajuda v3 + índice | **Passa** | "?" do modal abre `#/ajuda/erp-financeiro-caixa-fechar`, "Versão 3 · 2026-12-12", com o texto de caixa que muda após a aprovação. `GET /v1/help/index` autenticado: `indexVersion=32`, 34 páginas. Print 01 |
| 2 | Fila de Aprovações | **Passa** | 9 "Não decidível" com "Ver de todas as empresas" (2 `already_linked` + 7 `not_pending`); decidíveis antes dos obsoletos. Print 05 |
| 3 | Fluxo com dois usuários | **Falha na tela** | Pedido criado e aprovado; a tela nunca mostrou "pendente" no detalhe, não bloqueou movimento/fechamento e não ofereceu "Concluir fechamento". O `200`/sessão fechada só foi obtido por chamada direta à API. Prints 03, 07, 08, 09 |
| 4 | Reuso do pedido | **Passa** | Repetir o close com a mesma contagem devolveu `409` com o **mesmo** `approval_id`; pendentes totais continuaram 14, sem linha duplicada |
| 5 | C1 (caixa mudou) | **Falha na tela; servidor ok** | A tela não tem como enviar `approval_id`, então não há "Concluir" nem faixa "desatualizada". Chamada direta com o `approval_id` antigo devolveu `409 APPROVAL_NOT_GRANTED`; contagem nova criou pedido novo e a Fila mostrou. Prints 09, 10 |
| 6 | P2-3 (pedido antigo na tela) | **Não observado** | O detalhe não mostra pedido nenhum (nem antigo, nem novo); o bloqueador do item 1 ofusca o cenário |
| 7 | Console/CSP | **Passa** | 0 erro JS, 0 `unhandledrejection`, 0 CSP, 0 5xx; único 409 é o esperado do fluxo. Entry/chunk 200 `text/javascript` |

### Item 1 — ajuda

O painel abre em `#/ajuda/erp-financeiro-caixa-fechar` sobre o modal, com
"Versão 3 · 2026-12-12" e o trecho novo: "Se o caixa mudar depois da aprovação,
informe a contagem novamente. Se a diferença exigir aprovação, o sistema cria um
novo pedido." O catálogo autenticado confirma `indexVersion 32`, 34 páginas e a
página v3 (`updated_at 2026-12-12`). Print 01.

### Item 2 — fila

Com o filtro padrão (matriz) a tela mostra **8** "Não decidível", porque o 9º
(R$ 50,00) é da **Filial**. Marcando "Ver de todas as empresas" aparecem os
**9**: 2 com "O fechamento desta sessão já está vinculado a outro pedido" e 7
com "A sessão de caixa não está mais aguardando aprovação". A ordem continua:
decidíveis (nosso pedido e as 4 baixas) antes dos obsoletos, estes por
solicitação mais recente. Print 05 (e 04, só matriz).

### Item 3 — fluxo real, dois usuários

Executado em 12/12/2026:

1. Operador abriu sessão `01a26bba-c54e-7c6a-bb26-ba2b79a20bc0` às 16:28,
   ponto "Caixa legado", R$ 100,00.
2. Lançou entrada de R$ 20,00 ("Venda de flores - QA pK2PIlMh") às 16:31.
   Esperado passou a R$ 120,00.
3. Contagem R$ 80,00 (diferença −R$ 40,00) → `409 CASH_TOLERANCE_EXCEEDED`,
   modal "Pedido de aprovação criado", sessão continua aberta. Pedido
   `01a26bbe-f266-7ea2-a639-026c6fbfa80e`.
4. Aprovador entrou, abriu Aprovações e aprovou com nota; "Pedido aprovado."
   (`GET /approvals/{id}`: `status=approved`, `decided_at 19:39:35Z`).

**O que a tela mostrou depois da aprovação:** detalhe ainda "Aberta", sem
faixa de pedido, sem "Concluir fechamento", com **"Registrar movimento" e
"Fechar caixa" habilitados** e dizendo "Fechar caixa" (não "Concluir"). Print 07
e 09. O modal abria o formulário comum, com o valor em branco. Print 08.

**O que a entrega prometia:** painel "pendente" no detalhe, movimento e novo
fechamento bloqueados, e "Concluir fechamento" com o valor aprovado depois da
decisão. Nada disso apareceu.

**Servidor:** com `approval_id` e a contagem aprovada, o close respondeu `200` e
fechou a sessão (contado R$ 70,00, diferença −R$ 60,00, `closed_at` 16:43).
Como a tela não envia `approval_id`, esse `200` **não é alcançável pela UI**.
Prints 09 e 10.

### Item 4 — reuso

Com o pedido `01a26bbe` pendente e a sessão aberta, repeti "Fechar caixa" com a
**mesma** contagem R$ 80,00. O servidor respondeu `409` com o **mesmo**
`approval_id`; o total de pendentes continuou 14 e a lista não ganhou linha.
Depois da aprovação, repetir a mesma contagem também não criou terceiro pedido
(a sessão terminou com exatamente 2 pedidos: R$ 120/80 e R$ 130/70). A tela,
porém, voltou a dizer "Pedido de aprovação criado ... ficou pendente de
aprovação", mesmo com o pedido já aprovado — texto enganoso, consequência do
mesmo bloqueador.

### Item 5 — C1

Como a tela não oferece "Concluir fechamento", o caminho previsto não existe na
UI. Fiz o cenário no servidor, com a sessão já aprovada e o esperado alterado
por um movimento de +R$ 10,00 lançado **pela própria tela** (16:41; esperado
R$ 130,00):

- `POST /close` com `counted_amount_cents=8000` e o `approval_id` antigo →
  `409 {"code":"APPROVAL_NOT_GRANTED","message":"aprovação não concedida para
  esta operação"}`.
- Contagem nova de R$ 70,00 pela tela → pedido novo
  `01a26bc7-551b-774d-bbe6-b420b7dce2d3` (esperado 130, contado 70) e a Fila
  passou a mostrá-lo. Print 09 (detalhe sem faixa) e 10 (fechada).
- A mensagem "O caixa mudou desde a aprovação. Informe a contagem novamente." e
  a faixa "Aprovação desatualizada" **não foram exibidas**, porque o componente
  que as renderiza depende dos campos que o `client-api.js` antigo não devolve.

### Item 6 — limitação P2-3

Não observei o detalhe mantendo o pedido antigo como desatualizado: ele não
mostra pedido algum, antes ou depois da segunda contagem. O cenário fica **não
provado**; não é tratado como bloqueio desta homologação.

### Item 7 — console e entrega

Instrumentação de `error`, `unhandledrejection`, `securitypolicyviolation` e
`fetch` durante Caixa e Aprovações: 0 erro, 0 rejeição, 0 CSP, 0 5xx. O único
4xx é o 409 esperado do fechamento. `app-56CIMJDP.js` (16.132 B) e
`financeiro-C35MGSPB.js` (47.870 B) respondem 200 com
`text/javascript; charset=utf-8`, `Last-Modified` 12/12 18:59Z.

## Achados

### 1. Crítico — `/client-api.js` publicado é anterior à fatia; a UI de aprovação não funciona

**Passos:** abrir `https://hml.amparius.com`, entrar, Financeiro > Caixa >
detalhe de sessão aberta > Fechar caixa > contagem fora da tolerância >
confirmar. Aprovar como segundo usuário e voltar ao detalhe.

**Esperado:** detalhe mostra "pendente", depois "aprovado" e "Concluir
fechamento"; movimento e novo fechamento bloqueados enquanto pendente.

**Obtido:** nenhuma faixa de pedido; "Registrar movimento" e "Fechar caixa"
habilitados; nenhum "Concluir fechamento"; formulário volta em branco e, ao
repetir, o modal diz que o pedido "ficou pendente" mesmo já aprovado.

**Causa provada:** o HTML carrega `<script src="./client-api.js">`. O arquivo
servido tem 31.810 B, `Last-Modified 10/12/2026 10:05:34Z`, hash
`75a7963e…c4491`, **não** contém `requires_approval`, `getApproval` nem
`approvalId` no close. O arquivo do repositório em `main c5a9d8e`
(`web/staging/client-api.js`, alterado em `486253c`) tem 32.506 B, hash
`b160154a…b406` e contém os três. O bundle novo está no ar; o script clássico
não foi atualizado no pacote/cutover.

**Impacto:** bloqueia o objetivo da fatia. Depois de uma aprovação, o operador
não tem como concluir o fechamento pela tela; a sessão fica aberta
indefinidamente (só a API consegue fechar). Evidência em
`11-evidencia-http-client-api.txt`, prints 07, 08 e 09.

### 2. Alto — decisão do aprovador não chega ao Caixa

**Passos:** aprovar o pedido na Fila e voltar ao detalhe do caixa (reload
incluído).

**Esperado:** detalhe reflete "aprovado" e libera a conclusão.

**Obtido:** detalhe idêntico ao estado pendente; nenhuma indicação da decisão.
É o efeito visível do achado 1 e o que quebra a correlação Aprovações → Caixa.

### 3. Médio — detalhe não se atualiza depois de registrar movimento

**Passos:** com o detalhe aberto, registrar entrada de R$ 20,00.

**Esperado:** "Entradas", "Esperado" e a lista de movimentos atualizam.

**Obtido:** movimento gravado (API: `in 2000`, 16:31), mas o painel continuou
"Entradas R$ 0,00", "Esperado R$ 100,00" e "Nenhum movimento" até eu
reabrir/recarregar; então mostrou R$ 20,00/R$ 120,00. O mesmo ocorreu com o
movimento de R$ 10,00 às 16:41. Observado por texto em 16:31–16:41; sem print
próprio deste estado.

### 4. Baixo — texto de aprovação de caixa fala em "baixa"

**Passos:** aprovador clica "Aprovar" no pedido de **fechamento de caixa**.

**Esperado:** texto sobre concluir o fechamento.

**Obtido:** "A baixa deverá ser repetida manualmente." (`confirm_desc_approved`
usado para qualquer tipo). Print 06.

### 5. Baixo (observação) — 9º "Não decidível" só aparece com "todas as empresas"

O filtro padrão esconde o pedido da Filial; com a caixa marcada aparecem os 9.
Não é defeito, mas muda a contagem de quem olha só a matriz.

## Correlação entre módulos

- **Funciona (provado):** Financeiro > Caixa cria sessão/movimento; o pedido
  `cash_close` nasce com esperado/contado/diferença corretos; a Fila lista,
  ordena e o aprovador decide; a lista de sessões reflete o fechamento com
  contado e diferença.
- **Quebrada (provado):** Aprovações → Caixa. A decisão não aparece no detalhe
  e não habilita a conclusão (achados 1 e 2).
- **Parcial:** Caixa → movimentos/esperado funciona no servidor, mas o detalhe
  não se atualiza sozinho (achado 3).
- **Não testado:** baixa em dinheiro por Parcelas alterando o esperado (usei
  movimento), auditoria/relatórios do fechamento e do pedido, e a recusa
  (rejeitado) do pedido de caixa.
- **Multi-tenant:** nenhum vazamento observado; o pedido da Filial só apareceu
  com "Ver de todas as empresas" e com a coluna Empresa correta.

## Performance

Números do `PerformanceResourceTiming` nesta sessão:

- Lista de caixa (Todas): 630 ms; Abertas: 526 ms; Aprovações pendentes: 308 ms.
- **Fechadas:** 1.780 ms na 1ª página e 2.123 ms na 2ª; a 3ª com cursor: 275 ms.
  É a maior espera percebida (spinner curto, mas ~2 s por página).
- Detalhe da sessão: 174–743 ms; movimentos: 273–743 ms.
- `POST /close`: 3.205 ms na primeira vez (criação do pedido) e 274–282 ms nas
  seguintes; `POST /approvals/{id}/decision`: 310–353 ms.
- Sem 429 e sem payload grande (listas de 5,6–7,6 KB).

Hipóteses (não implementar): a consulta de sessões fechadas parece varrer
`status+opened_at` sem índice composto ou faz trabalho extra por página; vale
conferir o plano e o `count`. O close inicial a 3,2 s merece um trace para
separar transação/lock de tempo de rede.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Publicar o `client-api.js` da fatia (`486253c`) junto com o bundle | Crítico | Sem ele não há painel de aprovação, bloqueio, conclusão nem C1 na tela | **Sim** |
| Provar a UI de ponta a ponta depois do deploy (pendente/aprovado/rejeitado/C1) | Crítico | A fatia não tem evidência de tela válida | **Sim** |
| Detalhe atualizar após movimento/fechamento sem reload | Médio | Operador vê número velho e pode decidir errado | Não |
| Texto do modal de aprovação por tipo de pedido | Baixo | Confunde o aprovador de caixa | Não |
| Fluxo de rejeição na tela (explica e libera corrigir) | Médio (produto) | Caminho alternativo não validado em hml | Não |
| Lista de fechadas ~2 s por página | Médio (perf) | Percepção de lentidão ao conferir histórico | Não |
| Auditoria/relatório do fechamento e da decisão | Médio (produto) | Falta a correlação com auditoria e relatórios | Não |

## Gaps e atualizações de documentação

- **GAP (guia promete, hml não entrega):**
  `docs/userguide/erp-financeiro-caixa-fechar.md` v3, linhas 53 e 78: "Concluir
  fechamento — aparece quando o pedido de aprovação já foi aprovado; envia o
  valor contado do pedido com o `approval_id`". Em hml o botão não aparece
  (achado 1). Ação: corrigir o deploy; o texto do guia está correto para o
  código do repositório.
- **DOC/PROCESSO:** `docs/operations/hml-caixa-publicacao.md` §7.13 verifica
  entry, chunks, CSS e ajuda, mas **não confere o hash de `/client-api.js`**.
  O arquivo servido é de 10/12. Ação sugerida: incluir os quatro scripts
  clássicos (`client-api.js`, `auth-catalog.js`, `auth-session.js`,
  `company-switch.js`) na lista de hashes do cutover; o §8.3 de
  `hml-app-publicacao.md` já diz que eles precisam estar no pacote, mas a
  verificação não os cobre.
- **DOC:** o próprio §7.13, "Não provado neste corte" (linhas 1111–1112), já
  listava "faixa Aprovação desatualizada, Concluir fechamento e sessão fechada
  sem CTA" e "navegador". Este parecer fecha a lacuna com resultado negativo;
  vale atualizar o runbook com o achado e o rollback/rollforward do
  `client-api.js`.
- **Confere:** o guia v3 exibido na tela é idêntico ao arquivo v3 (versão,
  propósito, estados e erros); o catálogo 32/34 e o helpId batem com
  `docs/contracts/help-v1.md`.

## Dados de teste criados (permanecem em hml)

- Sessão `01a26bba-c54e-7c6a-bb26-ba2b79a20bc0` (ponto "Caixa legado"),
  abertura R$ 100,00, entradas +R$ 20,00 e +R$ 10,00, fechada com contado
  R$ 70,00, diferença −R$ 60,00, esperado R$ 130,00, em 12/12/2026 16:43.
- Pedido `01a26bbe-f266-7ea2-a639-026c6fbfa80e` (R$ 120/80), aprovado pelo
  aprovador às 16:39 com nota "Diferenca conferida com o operador - QA
  pK2PIlMh".
- Pedido `01a26bc7-551b-774d-bbe6-b420b7dce2d3` (R$ 130/70), aprovado às 16:42
  com nota "Nova contagem conferida - QA pK2PIlMh C1".
- Nenhum usuário novo foi criado; os dois já existiam.

## Não testado ou não provado

- Fluxo de **rejeição** do pedido de caixa na tela (não exigido nos 6 itens).
- Item 6 (pedido antigo "desatualizado" no detalhe): não observado, porque a
  tela não renderiza pedido.
- C1 com a faixa "Aprovação desatualizada" e o input liberado: só o `409
  APPROVAL_NOT_GRANTED` do servidor foi provado; a mensagem e a faixa não
  apareceram.
- Baixa em dinheiro por Parcelas mudando o esperado; usei movimento.
- Auditoria, relatórios e eventos publicados do fechamento.
- Teclado/foco do modal de aprovação e leitor de tela (não percorridos).
- Falha de rede/CSP durante o fluxo (só o caminho feliz foi exercitado).

## Prints

Em `docs/qa/evidencias/pk2pilmh-56CIMJDP/`:

1. `01-ajuda-fechar-caixa-v3.png` — ajuda v3 sobre o modal.
2. `02-confirmar-diferenca-40.png` — confirmação da diferença −R$ 40,00.
3. `03-pedido-criado-pendente.png` — "Pedido de aprovação criado".
4. `04-fila-aprovacoes-matriz-8-nao-decidiveis.png` — fila na matriz.
5. `05-fila-todas-empresas-9-nao-decidiveis.png` — 9 "Não decidível".
6. `06-aprovar-pedido-texto-baixa.png` — modal do aprovador com o texto de
   "baixa".
7. `07-detalhe-apos-aprovacao-sem-concluir.png` — detalhe após a aprovação.
8. `08-form-apos-aprovacao-pedido-pendente.png` — formulário em branco após
   aprovação.
9. `09-detalhe-botoes-livres-sem-faixa.png` — botões habilitados, sem faixa,
   sem "Concluir".
10. `10-sessao-fechada-pelo-servidor.png` — sessão fechada (via API) na lista.
11. `11-evidencia-http-client-api.txt` — headers/hashes do `client-api.js`.

Sem commit, push ou deploy.
