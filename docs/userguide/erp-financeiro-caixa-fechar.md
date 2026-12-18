---
help_id: erp-financeiro-caixa-fechar
title: Fechar caixa com valor contado
locale: pt-BR
version: 8
app: erp-web
module: finance
screen_id: erp.finance.cash.close
kind: modal
status: published
updated_at: 2026-12-17
keywords: [fechar caixa, valor contado, diferença, conferência, observação, aprovação]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-movimento, erp-financeiro-caixa-abrir]
---

## Propósito

Fecha a sessão de caixa registrando o valor efetivamente contado na gaveta. O
sistema compara com o esperado e **persiste** a diferença; ela não é corrigida
automaticamente. Acima da tolerância configurada, o fechamento não conclui:
cria um pedido de aprovação e mantém a sessão aberta.

## Quando usar

No fim do turno, depois de conferir a gaveta e de lançar todos os movimentos e
baixas em dinheiro. A sessão precisa estar aberta e pertencer ao usuário. Depois
de uma aprovação, use Concluir fechamento no painel do pedido aprovado — não
feche de novo por conta própria. Se o caixa mudar depois da aprovação,
informe a contagem novamente. Se a diferença exigir aprovação, o sistema cria
um novo pedido.

Pré-requisitos: `finance:write`, sessão aberta, valor contado conferido e, se
houver diferença, uma observação que ajude a revisão. Para concluir um
fechamento aprovado, a sessão precisa ainda estar Aberta e o valor aprovado não
pode ter mudado.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Valor contado (R$) | sim | valor em reais, inclusive zero; no fechamento aprovado, fica fixo no valor do pedido | 1.480,00 |
| Observação | não | texto curto, sem dado pessoal | conferência com o gerente |
| Esperado | não (exibição) | calculado pelo servidor | R$ 1.500,00 |
| Diferença prevista | não (exibição) | contado − esperado, com sinal e palavra | −R$ 20,00 · faltou |
| Nota da decisão | não (exibição) | motivo gravado pelo aprovador, quando houver; aparece no passo de aprovação do modal (409) e no detalhe do Caixa, não no passo de concluir | valor confere com o comprovante |

## Ações

- **Fechar caixa** — com diferença prevista de zero, envia direto. Se houver
  diferença, abre o passo de confirmação.
- **Confirmar fechamento** — segundo passo explícito quando há diferença;
  registra o valor contado, a observação e a diferença.
- **Concluir fechamento** — aparece quando o pedido de aprovação já foi
  aprovado; envia o valor contado do pedido com o `approval_id`, sem pedir uma
  nova contagem.
- **Ir para Aprovações** — abre a fila no pedido vinculado, para acompanhar a
  decisão.
- **Voltar** — retorna ao formulário a partir do passo de confirmação ou de um
  pedido rejeitado.
- **Cancelar** — fecha o modal sem fechar a sessão.
- **Fechar** — dispensa o recibo de uma sessão já fechada.

O foco vai para o botão de confirmação ao entrar no segundo passo e volta ao
campo do valor ao retornar. Repetir o envio reusa a mesma chave e não fecha duas
vezes. No fechamento aprovado, o valor contado fica desabilitado; a chave do
close definitivo é nova, como o pedido de aprovação exige.

**Tolerância aplicada e autoria**

O fechamento e o pedido exibem a tolerância aplicada e a origem registradas. **Sem registro** indica que o histórico não tem esse dado. O valor zero com **Sem regra vigente** indica que a política foi avaliada e nenhuma regra se aplicou.

Outra pessoa autorizada deve decidir o pedido. Quando a autoria do fechamento não puder ser confirmada, a decisão fica bloqueada. Consulte o [guia Tolerância de caixa](erp-financeiro-caixa-tolerancia.md).

## Estados

- `form`: campos de contagem e observação, com a diferença prevista calculada no
  navegador.
- `confirm`: bloco com a diferença prevista, o contado e o esperado. Se o esperado
  mudar durante a conferência, a tela reapresenta o novo esperado e a nova
  diferença. Confira os valores e confirme novamente.
- `saving`: "Fechando…", campos desabilitados.
- `approval`: o servidor respondeu 409 `CASH_TOLERANCE_EXCEEDED`; o modal mostra
  o pedido, o desfecho (pendente, aprovado ou rejeitado) e a diferença. A sessão
  continua Aberta.
- modo concluir (não é um passo do formulário): pedido aprovado; o valor contado
  vem preenchido e desabilitado, e o botão Concluir fechamento envia o close
  com `approval_id`.
- `success`: a lista e o detalhe são atualizados e a sessão aparece como
  Fechada, com o valor contado e a diferença registrada. Se a diferença
  registrada corresponder à confirmada, o modal fecha automaticamente.
- `receipt`: se o caixa mudar durante o fechamento e a diferença registrada
  divergir da confirmada, a sessão já está Fechada. O modal permanece aberto
  com o recibo que mostra a diferença confirmada e a diferença registrada.
  Use **Fechar** para dispensar o recibo.
- `erro`: volta ao formulário com a mensagem do código devolvido; no pedido
  rejeitado, Voltar libera a correção da contagem.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `VALIDATION_ERROR` | valor inválido | revise o valor e tente novamente |
| `CASH_SESSION_ALREADY_CLOSED` | outra aba fechou a sessão | atualize a lista |
| `CASH_SESSION_NOT_OPENER` | outra pessoa abriu a sessão | só quem abriu pode fechar |
| `FINANCE_REFERENCE_NOT_FOUND` | sessão não existe mais | atualize a lista |
| `PERMISSION_DENIED` | falta `finance:write` | perfil sem permissão |
| `IDEMPOTENCY_CONFLICT` | mesma chave com outro conteúdo | recarregue e tente novamente |
| `CASH_EXPECTED_CHANGED` | o valor esperado mudou durante a conferência | confira o novo valor esperado e a nova diferença que a tela apresenta e confirme novamente |
| `CASH_TOLERANCE_EXCEEDED` | diferença acima da tolerância | não é falha: mostra o pedido de aprovação criado e mantém a sessão aberta |
| `APPROVAL_NOT_GRANTED` | o valor contado ou o esperado mudou desde o pedido aprovado | informe a contagem novamente para solicitar uma nova aprovação, quando necessária |
| `APPROVAL_ALREADY_USED` | o pedido aprovado já foi usado em outro fechamento | faça um novo pedido |

## Permissões

Exige `finance:write` e vínculo com a sessão (quem abriu). O servidor valida as
duas condições; a tela apenas evita oferecer a ação quando já sabe que vai ser
negada.

## Telas relacionadas

- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
- [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md)
- [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md)
