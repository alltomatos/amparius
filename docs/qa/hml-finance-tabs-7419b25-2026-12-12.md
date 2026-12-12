# Abas do Financeiro sob demanda em hml (`7419b25`, web `app-UDZTXSTB`)

**Veredito: APROVADO COM RESSALVAS.** Caixa continua no carregamento inicial e as
três abas passam a baixar seu chunk só na primeira visita, uma vez, sem repetir
na volta. Navegação, estado de filtro, URLs diretas com `?id=`, ajuda por aba,
criação de conta, decisão de aprovação e Caixa funcionam, com 0 erro de JS, 0
CSP e 0 5xx. A ressalva é de cobertura: não consegui forçar uma falha real de
carregamento de chunk para exercitar o "Tentar novamente".

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `8e4a65f` (18096), goose 75 |
| Web | entry `app-UDZTXSTB.js`; estático `financeiro-R4XKBFIF.js`; dinâmicos `ApprovalQueue-KANQOA7W.js`, `ParcelasPanel-UCKIBGPG.js`, `PayablePanel-BDP7U565.js` |
| Catálogo | 30/34 |
| Sessões | owner global e aprovador (`aprovador.homolog0612@example.com`) |

## Resultado por item

| Item | Resultado | Evidência |
| --- | --- | --- |
| 1. Rede por aba | Passa | Ao abrir o Financeiro só entrou `financeiro-R4XKBFIF.js`; nenhum dos três chunks de aba antes da visita. Cada visita baixou o seu uma vez; voltar e revisitar não baixou de novo |
| 2. Navegação, estado e URL direta | Passa | Aprovações com 9 "Não decidível" e ordem; Parcelas e Contas a pagar abrem; filtro de situação preservado ao alternar; `parcelas?id=`, `aprovacoes?id=` e `contas-a-pagar?id=` abrem a aba e o item em carga fria |
| 3. Retry | Não provado | Sem bloqueio de rede no navegador de teste; não inventei a falha |
| 4. Console/CSP | Passa | 0 erro, 0 CSP, 0 5xx; chunks com `text/javascript` e 200 |
| 5. Regressão | Passa | Caixa abriu/movimentou/fechou; "?" correto nas 4 abas; Nova conta criou título; aprovador decidiu pedido |
| 6. Latência | Registrado | Financeiro até a tabela do Caixa: 62 ms (cache quente); primeira visita: Aprovações 615 ms, Parcelas 401 ms, Contas a pagar 268 ms |

### Item 1 — rede real

Documento novo em `?tabs=cold`, clique em Financeiro: recursos `/dist` do
Financeiro = apenas `financeiro-R4XKBFIF.js`. Os três chunks de aba
(`ApprovalQueue`, `ParcelasPanel`, `PayablePanel`) **não** estavam na lista antes
da visita. Na primeira visita a cada aba, o chunk apareceu uma vez; depois de
alternar Caixa ↔ Aprovações e Parcelas ↔ Contas a pagar, a contagem de cada
chunk continuou **1** — sem nova requisição.

### Item 2 — navegação e estado

- Aprovações: fila com os 9 pedidos de caixa "Não decidível" (7 not_pending, 2
  already_linked) e os decidíveis antes, como na fatia anterior.
- Contas a pagar: mudei a situação para "Em aberto", fui a Parcelas e voltei — o
  filtro continuou "Em aberto".
- Carga fria com URL direta: `#/m/financeiro/parcelas?id=b511f1d9…` abriu a aba
  Parcelas com "Título #b511f1d9"; `#/m/financeiro/aprovacoes?id=01a26a65-ded6…`
  abriu Aprovações com o pedido e o selo; `#/m/financeiro/contas-a-pagar?id=01a26631-129a…`
  abriu Contas a pagar com "Título #01a26631". Prints 02, 03 e 05.

### Item 3 — retry (limitação)

Não há no navegador usado uma forma de bloquear uma requisição específica
(bloqueio por URL/offline) sem ferramenta de depuração; interceptar `fetch` não
afeta o carregador de módulos. Portanto **não** consegui provocar a falha do
chunk e não vi a mensagem "Não foi possível carregar esta aba." nem o
"Tentar novamente". Fica como não provado; o caminho de código existe segundo a
entrega, mas não foi exercitado.

### Item 4 — console e chunks

Instrumentação de `error`, `unhandledrejection`, `securitypolicyviolation` e
`fetch` durante as visitas: **0** erro, **0** violação, **0** 5xx (status 200 e
201 das criações). Os quatro chunks e o entry respondem 200 com
`Content-Type: text/javascript; charset=utf-8`; tamanhos: entry 16.132 B,
financeiro 40.179 B, ApprovalQueue 15.159 B, PayablePanel 2.445 B,
ParcelasPanel 987 B.

### Item 5 — regressão

- **Caixa:** abri sessão no ponto "Caixa legado" (R$ 30,00), registrei movimento
  de R$ 5,00 e fechei com contado R$ 35,00 (diferença 0). Sessão
  `01a26b32-2887-7478-bb5d-2b2a6b7da450`, fechada.
- **Ajuda:** "?" abriu o guia certo nas quatro abas (Caixa, Aprovações,
  Parcelas, Contas a pagar).
- **Nova conta:** criei "Taxa de sepultamento - QA abas 1212", R$ 123,45,
  vencimento 20/12/2026 (`01a26b31-4e7d-7d61-992d-15045d780331`).
- **Decisão:** como aprovador, aprovei um pedido de baixa elegível; "Pedido
  aprovado." e a linha saiu de Pendentes.

### Item 6 — latência

Método: `performance.now()` antes do clique, polling de 50 ms até o chunk
aparecer e a tabela ter linhas. Números: Financeiro → tabela do Caixa **62 ms**
(documento novo, cache HTTP quente); primeira visita Aprovações **615 ms**,
Parcelas **401 ms**, Contas a pagar **268 ms**. Os valores incluem o polling e a
consulta de dados, não só o download do chunk.

## Achados

Nenhum defeito funcional nesta fatia. Observações:

1. **Baixo (cobertura) — retry não exercitado.** Sem bloqueio de rede, a falha de
   chunk não foi reproduzida; a mensagem e o botão existem no código entregue,
   mas não foram vistos na tela. Se o time quiser fechar isso, um teste com
   DevTools offline (ou um proxy que devolva 404 para o chunk) resolve.
2. **Observação — chunk de Parcelas é bem menor (987 B)** porque só monta o
   painel; o custo real está nas consultas, já medidas.

## Correlação entre módulos

- **Provado:** Financeiro → abas → dados (Caixa, Aprovações, Parcelas, Contas a
  pagar); criação de título aparece na lista e no detalhe; decisão de aprovação
  continua funcionando; ajuda contextual por aba.
- **Não testado:** lote de caixa e Contas a receber (placeholders/fora do
  escopo).

## Performance

- Abrir o Financeiro não baixa os três chunks (economia de ~18,6 KB comprimidos
  quando o usuário só usa o Caixa).
- Primeira visita a cada aba entre 268 e 615 ms; sem 429, sem spinner longo.
- Sugestão: nada urgente; se quiser, pré-aquecer o chunk de Aprovações em
  `requestIdleCallback` para quem abre a fila com frequência.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Prova do retry de chunk | Baixo (cobertura) | Não se sabe como a tela se comporta numa falha real de rede | Não |
| Contas a receber e Pagamentos | Alto (produto) | Ainda placeholders | Já previsto |

## Gaps e atualizações de documentação

- **Confere:** `docs/userguide/erp-financeiro.md` v4 já descreve que cada aba só
  carrega dados na primeira visita e que Aprovações desmonta ao sair; o
  comportamento observado de dados bate (o chunk fica em cache, sem nova
  requisição).
- **DOC AUSENTE:** nada específico sobre o estado de erro de chunk; se o retry
  for validado depois, vale uma linha no guia do módulo.

## Dados de teste criados (permanecem em hml)

- Título `01a26b31-4e7d-7d61-992d-15045d780331` — "Taxa de sepultamento - QA
  abas 1212", R$ 123,45, 20/12/2026.
- Sessão `01a26b32-2887-7478-bb5d-2b2a6b7da450` (ponto legado), R$ 30,00 com
  movimento de R$ 5,00, fechada com contado R$ 35,00.
- Sessão legada anterior `01a26a82-eea7…` fechada sem diferença na limpeza.
- Um pedido de baixa aprovado pelo aprovador.

## Não testado ou não provado

- Falha real de chunk e o "Tentar novamente" (item 3).
- Aprovações com estado de filtro preservado (o guia diz que a aba desmonta).
- Lote de caixa, Contas a receber e Pagamentos.
- Carga fria com cache HTTP limpo (o entry veio da rede; os chunks podem ter
  vindo do cache nas revisitas).

## Prints

Em `docs/qa/evidencias/finance-tabs-7419b25/`: 01 Caixa, 02 Aprovações com a fila,
03 Parcelas, 04 Contas a pagar, 05 detalhe de Aprovações por URL direta,
06 detalhe de Contas a pagar por URL direta.

Sem commit, push ou deploy.
