---
help_id: erp-financeiro-caixa-abrir
title: Abrir sessão de caixa
locale: pt-BR
version: 1
app: erp-web
module: finance
screen_id: erp.finance.cash.open
kind: modal
status: published
updated_at: 2026-12-04
keywords: [abrir caixa, fundo de troco, valor de abertura, sessão]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-movimento, erp-financeiro-caixa-fechar]
---

## Propósito

Abre a sessão de caixa do operador informando o dinheiro que está na gaveta
naquele momento. Só pode existir uma sessão aberta por usuário.

## Quando usar

No começo do turno, antes de receber pagamentos ou registrar movimentos. Não use
para "corrigir" uma sessão existente: se já houver caixa aberto, feche-o antes.

Pré-requisitos: `finance:write`, nenhuma sessão aberta do mesmo usuário e o
valor de abertura conferido na gaveta.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Valor de abertura (R$) | sim | valor em reais; aceita `780,50`, `780.50`, `1.234,56` ou `R$ 780,50` | 150,00 |

Zero é aceito. O valor é convertido para centavos antes do envio; não há
arredondamento silencioso.

## Ações

- **Abrir sessão** — envia o valor de abertura com `Idempotency-Key`. Enquanto
  envia, o botão fica desabilitado e mostra "Abrindo…".
- **Cancelar** — fecha o modal sem abrir nada.
- **Ver sessões abertas** — aparece somente quando a API responde que já existe
  caixa aberto; fecha o modal, filtra a lista por abertas e avisa.

Repetir o envio depois de um timeout reusa a mesma chave e não abre duas
sessões.

## Estados

- `idle`: campo vazio, foco no valor.
- `saving`: botões desabilitados, "Abrindo…".
- `success`: o modal fecha, a sessão nova é selecionada e a tela avisa "Sessão
  de caixa aberta.".
- `erro de validação`: mensagem abaixo do campo, campo marcado como inválido.
- `conflito de caixa aberto`: mensagem e o atalho "Ver sessões abertas".

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `CASH_SESSION_ALREADY_OPEN` | usuário já tem caixa aberto | feche o caixa atual antes de abrir outro; oferece "Ver sessões abertas" |
| `VALIDATION_ERROR` | valor inválido no servidor | revise o valor e tente novamente |
| `PERMISSION_DENIED` | falta `finance:write` | perfil sem permissão para alterar o caixa |
| `AUTHENTICATION_REQUIRED` | sessão expirada | entre novamente |
| `OFFLINE` | sem conexão | tente quando a rede voltar |
| `IDEMPOTENCY_CONFLICT` | mesma chave com outro conteúdo | recarregue e tente novamente |

## Permissões

Exige `finance:write`. Sem ela, o botão que abre este modal já fica desabilitado
na aba Caixa com a explicação do motivo.

## Telas relacionadas

- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
- [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md)
- [erp-financeiro-caixa-fechar](erp-financeiro-caixa-fechar.md)
