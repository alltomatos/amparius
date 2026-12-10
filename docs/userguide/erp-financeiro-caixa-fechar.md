---
help_id: erp-financeiro-caixa-fechar
title: Fechar caixa com valor contado
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.cash.close
kind: modal
status: published
updated_at: 2026-12-10
keywords: [fechar caixa, valor contado, diferença, conferência, observação, aprovação, tolerância]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-movimento, erp-financeiro-caixa-abrir]
---

## Propósito

Fecha a sessão de caixa registrando o valor efetivamente contado na gaveta. O
sistema compara com o esperado e **persiste** a diferença; ela não é corrigida
automaticamente. Quando a diferença passa da tolerância do caixa, o fechamento
**não** é aplicado na hora: o servidor cria um **pedido de aprovação** e a
sessão continua aberta até a decisão.

## Quando usar

No fim do turno, depois de conferir a gaveta e de lançar todos os movimentos e
baixas em dinheiro. A sessão precisa estar aberta e pertencer ao usuário.

Pré-requisitos: `finance:write`, sessão aberta, valor contado conferido e, se
houver diferença, uma observação que ajude a revisão.

Diferença acima da tolerância depende de aprovação de outra pessoa: quem abriu a
sessão pode solicitar, mas não decidir o próprio pedido.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Valor contado (R$) | sim | valor em reais, inclusive zero | 1.480,00 |
| Observação | não | texto curto, sem dado pessoal | conferência com o gerente |
| Esperado | não (exibição) | calculado pelo servidor | R$ 1.500,00 |
| Diferença prevista | não (exibição) | contado − esperado, com sinal e palavra | −R$ 20,00 · faltou |

## Ações

- **Fechar caixa** — com diferença zero, envia direto. Com diferença diferente
  de zero, abre o passo de confirmação.
- **Confirmar fechamento** — segundo passo explícito quando há diferença;
  registra o valor contado, a observação e a diferença. Se a diferença passar
  da tolerância, o resultado é o pedido de aprovação, não o fechamento.
- **Voltar** — retorna ao formulário a partir do passo de confirmação.
- **Ir para Aprovações** — aparece só no passo do pedido criado; abre a fila de
  aprovações já no pedido deste caixa.
- **Fechar** — aparece só no passo do pedido criado; fecha o modal. A sessão
  continua aberta até a decisão.
- **Cancelar** — fecha o modal sem fechar a sessão.

O foco vai para o botão de confirmação ao entrar no segundo passo e volta ao
campo do valor ao retornar. Repetir o envio dentro do formulário reusa a mesma
chave e não fecha duas vezes. No passo do pedido criado os campos e o envio
somem: não há botão para repetir o fechamento ali.

## Estados

- `form`: campos de contagem e observação, com a diferença prevista calculada no
  navegador.
- `confirm`: bloco com a diferença que será registrada, o contado e o esperado;
  botão "Confirmar fechamento".
- `saving`: "Fechando…", campos desabilitados.
- `approval`: bloco "Pedido de aprovação criado" com a diferença e o link "Ir
  para Aprovações"; sem campos e sem envio; a sessão segue aberta.
- `success`: o modal fecha, a lista e o detalhe são atualizados e a sessão
  aparece como Fechada, com contado e diferença persistidos.
- `erro`: volta ao formulário com a mensagem do código devolvido, exceto quando
  o servidor criou o pedido de aprovação.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `VALIDATION_ERROR` | valor inválido | revise o valor e tente novamente |
| `CASH_SESSION_ALREADY_CLOSED` | outra aba fechou a sessão | atualize a lista |
| `CASH_SESSION_NOT_OPENER` | outra pessoa abriu a sessão | só quem abriu pode fechar |
| `FINANCE_REFERENCE_NOT_FOUND` | sessão não existe mais | atualize a lista |
| `PERMISSION_DENIED` | falta `finance:write` | perfil sem permissão |
| `IDEMPOTENCY_CONFLICT` | mesma chave com outro conteúdo | recarregue e tente novamente |
| `CASH_TOLERANCE_EXCEEDED` | diferença acima da tolerância do caixa | "Pedido de aprovação criado" e link para Aprovações; a sessão continua aberta |

`CASH_TOLERANCE_EXCEEDED` não é falha: o pedido já existe no servidor e a fila
de aprovações o mostra como pendente. Abrir o modal de novo e repetir o
fechamento **não** reaproveita o pedido pendente: pode aparecer um segundo
pedido na fila.

## Permissões

Exige `finance:write` e vínculo com a sessão (quem abriu). O servidor valida as
duas condições; a tela apenas evita oferecer a ação quando já sabe que vai ser
negada.

## Telas relacionadas

- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
- [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md)
- [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md)
