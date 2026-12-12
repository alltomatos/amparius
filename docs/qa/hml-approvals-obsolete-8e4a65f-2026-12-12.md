# Fila de Aprovações com pedidos obsoletos em hml (`8e4a65f`, web `app-NW6QKZ72`)

**Veredito: APROVADO COM RESSALVAS.** A fila explica os pedidos de caixa que não
podem mais ser decididos: selo "Não decidível", motivo por tipo, botões
desabilitados e fora do Tab, e ordenação dos não decidíveis depois dos
decidíveis. A decisão de um pedido elegível continua funcionando. A ressalva é
de fluxo, não desta tela: aprovar um **fechamento de caixa** não fecha a sessão
(confirmado em dois cenários limpos), contrariando o guia; repetir o fechamento
cria outro pedido, e o Caixa não diz o que fazer depois da aprovação.

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `8e4a65f` (18096), goose 75 |
| Web | entry `app-NW6QKZ72.js`, catálogo 30/34 |
| Sessões | owner global (`ronaldo@amparius.com`) e aprovador (`aprovador.homolog0612@example.com`, `finance:approve_payment`/`approve_cash`) |

## Resultado por item

| Item | Resultado | Evidência |
| --- | --- | --- |
| 1. 9 de caixa com selo e motivo | Passa | Com "Ver de todas as empresas": 15 pendentes, 9 selos — 7×"A sessão de caixa não está mais aguardando aprovação." e 2×"O fechamento desta sessão já está vinculado a outro pedido."; botões desabilitados com o motivo em `title` |
| 2. Ordenação e paginação | Passa | 6 decidíveis primeiro (Baixa a pagar) e 9 não decidíveis depois, mantendo a ordem relativa; 34 pedidos em 20 + 14, sem duplicar ou perder |
| 3. Detalhe de obsoleto | Passa | Mesmo selo/motivo, Aprovar/Rejeitar desabilitados; voltar manteve Pendentes (mas perdeu o filtro de empresa — achado 2) |
| 4. Teclado e foco | Passa | Tab percorre Status → Tipo → checkbox → links "Ver detalhe"; não para nos botões desabilitados; motivo em texto ao lado do selo |
| 5. Decidir elegível | Passa | Como owner não havia elegível (9 caixa bloqueados + 6 baixas solicitadas pelo próprio owner); como aprovador, "Aprovar" numa baixa de R$ 900,00 → "Pedido aprovado.", linha saiu de Pendentes e apareceu em Aprovados sem selo |
| 6. Regressão | Passa | Baixas (payment_release) sem selo nem campos de caixa; decididos sem selo; Contas a pagar e Caixa abrem; "?" abre o guia da aba |
| 7. Console/CSP | Passa | 0 erro JS, 0 CSP, 0 5xx; entry `app-NW6QKZ72.js` |

### Item 1 — selos e motivos

Com "Ver de todas as empresas" marcado, a aba Pendentes mostra 15 linhas: 6
baixas a pagar (sem selo, com "Você solicitou este pedido e não pode decidi-lo."
nos botões) e 9 fechamentos de caixa com selo. Os motivos batem com a API:
`cash_session_not_pending` → "A sessão de caixa não está mais aguardando
aprovação." (7) e `cash_session_already_linked` → "O fechamento desta sessão já
está vinculado a outro pedido." (2). O selo não aparece nas baixas bloqueadas por
autoaprovação nem nos pedidos decididos. Print 01.

### Item 2 — ordem e paginação

A API devolve os obsoletos primeiro (mais recentes), e a tela os move para o fim
do grupo: as 6 baixas vêm antes e os 9 fechamentos depois, cada grupo na ordem
relativa original. Em "Todos" (34 pedidos), a paginação de 20 por página deu 20
+ 14, sem ids repetidos entre as páginas. Print 01.

### Item 3 — detalhe

O detalhe do pedido `01a26a65-ded6…` mostra Pendente, tipo, empresa, solicitante,
esperado/contado/diferença e o selo "Não decidível A sessão de caixa não está
mais aguardando aprovação."; os dois botões estão desabilitados. "Voltar para a
fila" devolve à lista Pendentes. Print 02.

### Item 4 — teclado

Tab: Status → Tipo → "Ver de todas as empresas" → links "Ver detalhe" de cada
linha. Os botões Aprovar/Rejeitar desabilitados não recebem foco; o motivo do
bloqueio é texto visível e também `title` nos botões.

### Item 5 — decisão de um elegível

Para o owner, os 6 pedidos de baixa foram solicitados por ele mesmo
(autoaprovação) e os 9 de caixa são não decidíveis. Entrei como aprovador
(`finance:approve_payment`) e aprovei a baixa de R$ 900,00 (id
`01a24c5c-4a5b-7c69-a677-52c51d789b69`): diálogo "Aprovar pedido", confirmação,
"Pedido aprovado.", a linha saiu de Pendentes (14 → 13) e apareceu em Aprovados
sem selo. Print 03.

### Item 6 — regressão

Baixas a pagar não mostram selo nem esperado/contado/diferença; pedidos decididos
não mostram selo; Contas a pagar e Caixa abrem; o "?" do Financeiro abriu o guia
"Caixa, sessões e conciliação". Print 05 (Caixa).

### Item 7 — console

Owner: 0 erro, 0 CSP, 0 5xx (200×32, 201×1 e os 4 `409` de
`CASH_TOLERANCE_EXCEEDED`, que são o contrato de "precisa de aprovação", não
falha). Aprovador: 0/0/0. Entry `app-NW6QKZ72.js`.

## Achados

1. **Alto (fluxo, fora da tela desta fatia) — aprovar fechamento de caixa não
   fecha a sessão.** Passos: abrir sessão, fechar com diferença fora da
   tolerância (409 `CASH_TOLERANCE_EXCEEDED` com `approval_id`), aprovar como
   aprovador (`200`). Esperado pelo guia: "aprovar um fechamento de caixa … aplica
   a transição do recurso de caixa no servidor". Obtido: a sessão continua
   `open`, sem contado e sem `closed_at` — em dois cenários independentes
   (sessão `01a26a65-0821…` e sessão `01a26a82-eea7…`). Repetir "Fechar caixa"
   com a mesma diferença **cria outro pedido** (aprovado `01a26a79…`, depois
   `01a26a7d…` e `01a26a80…`), em vez de aplicar o já aprovado. É o mesmo
   comportamento que o CI/CD relatou. Prints 04 e 05.
2. **Baixo — "voltar" do detalhe perde o filtro "Ver de todas as empresas".**
   Passo: marcar o filtro, abrir um detalhe e voltar. Obtido: o filtro volta
   desmarcado e a lista cai de 15 para 14 linhas; a situação (Pendentes) é
   preservada. Passo a passo reproduzível nesta build.
3. **Baixo (documentação) — o guia v4 não descreve o selo "Não decidível".**
   `docs/userguide/erp-financeiro-aprovacoes.md` (v4) explica botões
   desabilitados por autoaprovação/empresa, mas não o novo estado de pedido
   obsoleto nem os dois motivos. Ação: atualizar o guia para v5.

### Sobre a observação do CI/CD (clareza na UI)

- **No pedido:** é claro. Ao fechar com diferença, o diálogo diz "Pedido de
  aprovação criado … A sessão continua aberta até a decisão", com "Ir para
  Aprovações". Print 04.
- **Depois da aprovação:** não é claro. O Caixa continua mostrando a sessão
  "Aberta" e "Fechar caixa", sem qualquer indicação de que o pedido foi aprovado
  (nem link para o pedido). A nova abertura é bloqueada com o ponto marcado
  "caixa já aberto" e o botão desabilitado — não há 409 na UI, mas também não há
  instrução; repetir o fechamento gera outro pedido. Resultado: o operador pode
  entrar em ciclo. Print 05.

## Correlação entre módulos

- **Provado:** Caixa → pedido de aprovação → fila (com selo/motivo) → decisão do
  aprovador → histórico (Aprovados). A baixa de título liberada por aprovação
  continua exigindo repetição manual, como o guia descreve.
- **Quebrado:** aprovação de fechamento de caixa não reflete no estado da sessão,
  contra o guia.
- **Não existe:** indicação, no Caixa, do pedido de fechamento e do seu desfecho;
  o vínculo entre sessão e aprovação só é visível na fila.

## Performance

- A fila responde em uma consulta; sem spinner longo, sem 429. 34 pedidos em 2
  páginas de 20. Nada a otimizar nesta fatia.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Aprovação de fechamento de caixa não aplica a transição | Alto | Caixa fica preso aberto; operador pode criar pedidos em série | Sim, para o fluxo de fechamento com diferença |
| Caixa não mostra o pedido/desfecho da aprovação | Médio | Operador não sabe que foi aprovado nem o que repetir | Não, mas agrava o item acima |
| Guia v4 sem o estado "Não decidível" | Baixo | Usuário não entende o selo | Não |
| Filtro de empresa perdido ao voltar | Baixo | Retrabalho de filtro | Não |

## Gaps e atualizações de documentação

- **DOC vs comportamento:** o guia v4 afirma que aprovar fechamento de caixa
  aplica a transição; a sessão permanece aberta. Ação: investigar o backend
  antes de ajustar o texto; se o comportamento for o esperado, corrigir o guia.
- **DOC DESATUALIZADA:** falta descrever o selo "Não decidível" e os dois motivos
  no guia de Aprovações (v4 → v5).
- **DOC AUSENTE:** o Caixa não documenta o vínculo com o pedido de fechamento nem
  o que fazer após a aprovação.

## Dados de teste criados (permanecem em hml)

- Pedido de baixa aprovado: `01a24c5c-4a5b-7c69-a677-52c51d789b69` (aprovador).
- Sessão `01a26a65-0821-7cbb-aaee-ed808241e90b`: fechamento com diferença gerou
  `01a26a79…` (aprovado) e, na repetição, `01a26a7d…` e `01a26a80…` (rejeitados
  na limpeza, nota "Limpeza do teste DDJDZPdO"); a sessão segue aberta.
- Sessão `01a26a82-eea7-7889-8c56-6562e9a36a35` (ponto legado): pedido
  `01a26a82-efc5-798f-9537-32fe6ced5475` aprovado; sessão segue aberta.
- A fila voltou a 14 pendentes, com os 9 não decidíveis intactos.

## Não testado ou não provado

- Não há, para o owner, pedido elegível; a decisão foi exercitada pelo aprovador.
- Não testei lote de caixa (`cash_batch`) nem decisão de lote nesta fatia.
- A causa do item 1 (backend não aplica a transição após aprovação) não foi
  investigada em código; é comportamento observado na API e na tela.
- Não testei permissão sem `finance:read` na fila nem empresa ativa fora do
  escopo.

## Prints

Em `docs/qa/evidencias/approvals-obsolete-8e4a65f/`: 01 fila com 9 selos,
02 detalhe obsoleto, 03 aprovação da baixa, 04 pedido de fechamento com
diferença, 05 sessão ainda aberta após aprovação.

Sem commit, push ou deploy.
