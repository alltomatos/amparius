---
help_id: erp-financeiro-aprovacoes
title: Aprovações: fila, detalhe e decisão
locale: pt-BR
version: 9
app: erp-web
module: finance
screen_id: erp.finance.approvals
kind: screen
status: published
updated_at: 2026-12-14
keywords: [aprovações, fila, aprovar, rejeitar, quatro olhos, segregação de funções, empresa ativa, baixa a pagar, fechamento de caixa, lote de caixa, retomada, consumida]
related: [erp-financeiro, erp-financeiro-parcelas, erp-financeiro-contas-a-pagar, caixa-sessoes-e-conciliacao]
---

## Propósito

Mostra a fila de pedidos de aprovação financeira visíveis ao escopo do usuário
e permite decidir cada pedido pendente. Um pedido nasce quando uma operação
exige uma segunda pessoa: baixa de conta a pagar acima do teto, fechamento de
caixa com diferença fora da tolerância ou fechamento de lote de caixa. A tela
exibe quem solicitou (nome), quando, o tipo, o valor, a empresa e a situação, e
oferece o detalhe do pedido com as ações Aprovar e Rejeitar.

A decisão não executa a operação: aprovar uma baixa apenas libera a retomada
da baixa pelo solicitante no detalhe do título em Contas a pagar, com o valor
fixado e forma de pagamento, referência e data informadas na retomada. Aprovar
um fechamento de caixa mantém a sessão aberta até quem a abriu concluir o
fechamento no Caixa com o valor aprovado; aprovar um lote de caixa aplica a
transição do lote no servidor. A tela também é o histórico: com o filtro de
situação é possível ver pedidos aprovados e rejeitados.

## Quando usar

Sempre que houver pedidos aguardando decisão. Quem tem a permissão de decisão
do tipo do pedido encontra os botões habilitados; quem não tem, ou quem
solicitou o pedido, vê os botões desabilitados com o motivo em texto. A aba só
aparece para quem tem `finance:read`.

Use o detalhe para conferir valor, empresa, referência e, nos pedidos de caixa,
os valores esperado, contado e a diferença antes de decidir. Aprovar e rejeitar
são definitivos para aquele pedido: um pedido rejeitado não é reaberto, e uma
nova tentativa da operação gera outro pedido.

Pré-requisitos: licença `finance` ativa, permissão `finance:read`, sessão
autenticada e empresa ativa resolvida. A fila não funciona offline.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Status (filtro) | não | Pendentes (padrão), Aprovados, Rejeitados ou Todos | Pendentes |
| Tipo (filtro) | não | Todos os tipos, Baixa a pagar, Fechamento de caixa ou Lote de caixa | Baixa a pagar |
| Ver de todas as empresas | não | marcação desmarcada por padrão; marcada, amplia a exibição | desmarcada |
| Tipo (coluna) | não (exibição) | rótulo do tipo do pedido | Baixa a pagar |
| Valor (coluna) | não (exibição) | reais; no caixa, a diferença aparece na linha seguinte | R$ 800,00 |
| Empresa (coluna) | não (exibição) | nome da empresa; sem nome resolvido, o identificador abreviado | Funerária Exemplo |
| Solicitação (coluna) | não (exibição) | nome de quem solicitou e, abaixo, a data e a hora | Maria Exemplo |
| Status (coluna) | não (exibição) | Pendente, Aprovado ou Rejeitado | Pendente |
| Ações (coluna) | não | link Ver detalhe e os botões Aprovar e Rejeitar | Ver detalhe |
| Motivo (diálogo) | não | texto livre, opcional | Confere com o comprovante |
| Página | não | 20 pedidos por página, quando há mais de uma | 2 de 3 |

No detalhe, além dos campos acima, aparecem Tipo, Valor, Empresa, Referência,
Solicitado por, Solicitado em e, depois da decisão, Decidido por e Decidido em.
Nos pedidos de caixa aparecem também Esperado, Contado e Diferença. A
Referência é o identificador do objeto do pedido: a parcela, a sessão de caixa
ou o lote.

O nome de quem solicitou e de quem decidiu é apenas rótulo de exibição. Quando
o nome de um usuário não pode ser resolvido no tenant, a tela mostra os oito
primeiros caracteres do identificador, e isso é o fallback previsto — não é
falha da tela. Nome de usuário de outro tenant não aparece. No caso da coluna
Empresa, quando o nome não resolve, também aparece o identificador abreviado.

## Ações

- **Filtrar por status** — a fila começa em Pendentes. Aprovados, Rejeitados e
  Todos trocam o recorte e voltam a fila para a primeira página. O filtro é
  enviado ao servidor.
- **Filtrar por tipo** — Baixa a pagar, Fechamento de caixa, Lote de caixa ou
  Todos os tipos. Este recorte é aplicado na tela, sobre os pedidos já
  carregados.
- **Ver de todas as empresas** — desmarcado, a fila mostra só os pedidos da
  empresa ativa. Marcado, mostra também os pedidos de outras empresas que o
  seu escopo financeiro alcança; nesses pedidos os botões de decisão ficam
  desabilitados com o motivo de empresa. A marcação é só de exibição: quem
  decide de verdade é o servidor.
- **Abrir detalhe** — o link Ver detalhe abre o pedido com o identificador no
  endereço. Com o detalhe aberto, a fila consulta a lista sem o filtro de
  situação, o que pode carregar ou revalidar os pedidos exibidos.
- **Voltar para a fila** — o link do topo do detalhe devolve à fila.
- **Aprovar** — abre o diálogo Aprovar pedido, com a orientação para o tipo de pedido.
  Para fechamento de caixa, a sessão permanece aberta e quem abriu conclui o
  fechamento no Caixa após a aprovação. Para baixa, o solicitante retoma a
  baixa no detalhe do título em Contas a pagar, com o valor fixado na
  aprovação. Informe um motivo se quiser e confirme em
  Confirmar aprovação.
- **Rejeitar** — abre o diálogo Rejeitar pedido, com o aviso de que a rejeição
  encerra o pedido. O motivo é opcional; confirme em Confirmar rejeição.
- **Cancelar** — Cancelar, Esc ou fechar o diálogo desistem da decisão e
  devolvem o foco ao botão que abriu o diálogo.
- **Ajuda** — o "?" no topo do conteúdo do Financeiro, logo abaixo das abas,
  abre este guia na aba Aprovações, e F1 abre o mesmo guia. Ao abrir, o endereço
  passa a `#/ajuda/erp-financeiro-aprovacoes`, que pode ser guardado ou
  compartilhado; seguir uma Tela relacionada troca esse endereço. Fechar a ajuda
  restaura a tela e o endereço de onde ela foi aberta, com o foco de volta no
  "?". O link profundo direto também abre o guia, inclusive sem sessão: ele
  aparece sobre a tela de login e, depois de entrar, continua aberto sobre a
  Home, com o endereço ainda no guia; fechar leva à Home.

**Por que um botão aparece desabilitado**

Os botões Aprovar e Rejeitar aparecem em todo pedido pendente e ficam
desabilitados de verdade quando existe impedimento, com o motivo em texto ao
lado. A primeira causa que bater vence:

1. falta da permissão de decisão do tipo do pedido: "Você não pode decidir este
   pedido.";
2. o pedido foi solicitado pelo próprio usuário: "Você solicitou este pedido e
   não pode decidi-lo.";
3. o pedido é de empresa diferente da empresa ativa: "Você só pode decidir
   pedidos da empresa ativa.".

Botão desabilitado não recebe foco e não abre o diálogo: a navegação por Tab
pula os dois botões. Em pedidos já decididos os botões não aparecem.

**O que a decisão faz**

Aprovar uma Baixa a pagar não repete o pagamento: o pedido fica Aprovado e
aparece no bloco de aprovações da parcela, no detalhe do título em Contas a
pagar, com o status e a indicação de consumida. Só quem solicitou o pedido,
com `finance:write`, online, título não cancelado e parcela com saldo, vê e
usa o botão **Retomar baixa**. Outro usuário com `finance:write` vê o bloco
sem o botão; tentar retomar com aquele identificador responde
`403 APPROVAL_REQUESTER_MISMATCH` e não grava pagamento. Na retomada, a
parcela e o valor são os fixados no pedido e não podem ser alterados; a forma
de pagamento é obrigatória e a referência e a data são opcionais, com prévia
oficial ao informar a data. Depois de concluída a baixa, o pedido passa a
mostrar **Aprovação consumida** e não pode ser reutilizado
(`409 APPROVAL_ALREADY_USED`); pedido pendente ou rejeitado não é retomado
(`409 APPROVAL_NOT_GRANTED`). Uma baixa nova exige novo pedido. Rejeitar
encerra o pedido e também exige pedido novo para tentar de novo. O link de
volta do detalhe do pedido leva ao título na aba Contas a pagar quando o
pedido foi aberto por lá; nos demais casos, leva à aba Parcelas.

Na fila e no detalhe de Aprovações o pedido ainda aparece apenas com o selo de
status (Pendente, Aprovado ou Rejeitado) e, nos pedidos de baixa, com a
orientação de repetir a baixa manualmente; a indicação **Aprovação consumida**
e o botão **Retomar baixa** ficam no bloco de aprovações da parcela, em Contas
a pagar. Aberto pela fila, o detalhe oferece **Ir para Parcelas**; o retorno
direto ao título em Contas a pagar aparece quando o pedido é aberto pelo link
**Ver pedido de aprovação** no detalhe do título.

Aprovar um Fechamento de caixa **não** fecha a sessão no fluxo online: a sessão
continua Aberta até quem a abriu voltar ao Caixa e clicar em Concluir
fechamento, no painel do pedido aprovado. O valor contado é o do pedido e não
pode ser alterado; repetir o fechamento com a mesma diferença reusa o pedido em
vez de criar outro. Rejeitar mostra o motivo no Caixa e libera a correção da
contagem, que gera um novo pedido. Aprovar um Lote de caixa aplica a transição
do lote no servidor. Se a sessão ou o lote não estiver mais no estado que
originou o pedido, o servidor recusa a decisão e nada é alterado.

O motivo digitado é gravado com a decisão. Ele aparece no Caixa, no painel do
fechamento vinculado, para quem vai concluir a operação; a fila e o detalhe de
Aprovações ainda não o exibem.

**Tolerância aplicada e autoria**

O fechamento e o pedido exibem a tolerância aplicada e a origem registradas. **Sem registro** indica que o histórico não tem esse dado. O valor zero com **Sem regra vigente** indica que a política foi avaliada e nenhuma regra se aplicou.

Outra pessoa autorizada deve decidir o pedido. Quando a autoria do fechamento não puder ser confirmada, a decisão fica bloqueada. Consulte o [guia Tolerância de caixa](erp-financeiro-caixa-tolerancia.md).

## Estados

- `carregando`: "Carregando pedidos…" com marcação de ocupado enquanto a
  primeira consulta acontece; nenhuma ação disponível.
- `vazio pendentes`: "Nenhum pedido pendente." quando o filtro padrão não
  encontra nada.
- `vazio com filtros`: "Nenhum pedido encontrado com os filtros atuais." com o
  botão Limpar filtros, que volta a Pendentes, Todos os tipos e empresa ativa.
- `offline`: "Você está offline. Os pedidos exibidos podem estar desatualizados."
  Os botões de decisão ficam bloqueados e nenhuma decisão é guardada para
  enviar depois.
- `erro de carga`: "Não foi possível carregar os pedidos de aprovação. Tente
  novamente." com o botão Tentar de novo; os filtros escolhidos são mantidos.
- `sem permissão`: "Você não tem permissão para ver aprovações financeiras.",
  sem exibir pedidos parciais.
- `enviando`: o botão mostra "Enviando…", o campo de motivo fica desabilitado e
  o diálogo não fecha; um clique repetido não envia duas decisões.
- `decidido`: "Pedido aprovado." ou "Pedido rejeitado.", a fila é recarregada e
  o foco vai para o título da seção de aprovações.
- `já decidido`: "Este pedido já foi decidido por outra pessoa.", o diálogo
  fecha e o pedido é recarregado com a decisão real.
- `aprovação consumida` (em Contas a pagar): o bloco da parcela mostra
  "Aprovação consumida" e não oferece **Retomar baixa**.
- `pedido aguardando decisão`: o bloco da parcela mostra status "Pendente" e
  apenas o link **Ver pedido de aprovação**; não oferece **Retomar baixa**.
- `pedido não encontrado`: "Pedido de aprovação não encontrado." quando o
  identificador do detalhe não está entre os pedidos carregados.
- `fila longa`: a paginação aparece só acima de 20 pedidos, com Anterior,
  Próxima e o indicador de página.
- `fechamento pendente` (no Caixa): "Aguardando aprovação"; a sessão continua
  Aberta e não oferece novo fechamento nem movimento.
- `fechamento aprovado` (no Caixa): "Aprovação concedida" com o botão Concluir
  fechamento; o valor contado é o do pedido.
- `fechamento rejeitado` (no Caixa): "Pedido rejeitado" com o motivo e o
  fechamento liberado para corrigir a contagem.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `PERMISSION_DENIED` | falta `finance:read` ao carregar a fila | "Você não tem permissão para ver aprovações financeiras." |
| `PERMISSION_DENIED` | falta a permissão de decisão do tipo ao enviar | "Você não tem permissão para decidir este pedido."; a tela recarrega |
| `SELF_APPROVAL_NOT_ALLOWED` | o pedido é do próprio decisor | "Você não pode decidir um pedido que você mesmo solicitou."; a tela recarrega |
| `COMPANY_NOT_ALLOWED` | pedido de empresa diferente da empresa ativa do decisor | "Você só pode decidir pedidos da empresa ativa."; nenhuma decisão é gravada |
| `APPROVAL_ALREADY_DECIDED` | outro aprovador decidiu antes do envio | "Este pedido já foi decidido por outra pessoa."; a tela recarrega |
| `APPROVAL_NOT_GRANTED` | o Fechamento de caixa não está mais no estado que originou o pedido | "Não foi possível registrar a decisão. Tente de novo."; nada é alterado |
| `APPROVAL_NOT_GRANTED` | retomada em Contas a pagar de pedido de baixa ainda pendente, rejeitado ou divergente da parcela/valor | "A aprovação ainda não foi concedida para esta baixa." |
| `APPROVAL_REQUESTER_MISMATCH` | retomada da baixa em Contas a pagar por usuário diferente do solicitante (403) | "Somente quem solicitou a aprovação pode retomar esta baixa."; nenhum pagamento é gravado |
| `APPROVAL_ALREADY_USED` | retomada em Contas a pagar de aprovação já consumida (409) | "Esta aprovação já foi usada em outra baixa." |
| `CASH_BATCH_INVALID_STATE` | o Lote de caixa não está mais aguardando aprovação | "Não foi possível registrar a decisão. Tente de novo."; nada é alterado |
| `FINANCE_REFERENCE_NOT_FOUND` | pedido inexistente, de outro tenant ou fora do escopo financeiro | "Pedido de aprovação não encontrado." |
| `—` | limite de requisições | "Muitas tentativas. Aguarde um momento e tente de novo." |
| `—` | falha de rede ou servidor indisponível | "Não foi possível carregar os pedidos de aprovação. Tente novamente." com nova tentativa |
| `—` | envio sem resposta do servidor | "Não foi possível registrar a decisão. Tente de novo."; a decisão não é confirmada na tela |

## Permissões

Ver a fila e o detalhe exige `finance:read`. Decidir exige a permissão do tipo
do pedido: `finance:approve_payment` para Baixa a pagar, `finance:approve_cash`
para Fechamento de caixa e `finance:approve_cash_batch` para Lote de caixa. A
permissão é resolvida pelo servidor a partir do tipo; a tela apenas reflete o
que o usuário tem.

Quatro olhos e empresa continuam valendo por identificador, nunca por nome: o
servidor recusa o pedido do próprio solicitante e o pedido de empresa diferente
da empresa ativa do decisor, mesmo que a tela seja burlada. O nome exibido não
libera nem bloqueia nada. A fila respeita o escopo financeiro do usuário: no
escopo restrito aparecem só as empresas atribuídas; pedido fora do escopo
responde como inexistente.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
