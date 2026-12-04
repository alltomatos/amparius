---
help_id: erp-financeiro-caixa-movimento
title: Registrar movimento de caixa
locale: pt-BR
version: 1
app: erp-web
module: finance
screen_id: erp.finance.cash.movement
kind: modal
status: published
updated_at: 2026-12-04
keywords: [sangria, suprimento, entrada, saída, movimento de caixa]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-abrir, erp-financeiro-caixa-fechar]
---

## Propósito

Registra uma entrada (suprimento) ou uma saída (sangria) de dinheiro na sessão
de caixa aberta. O motivo fica no histórico da sessão e compõe o valor esperado
no fechamento.

## Quando usar

Sempre que dinheiro entrar ou sair da gaveta sem ser pagamento de título: troco
adicional, retirada para o cofre, pequenas despesas do turno. A sessão precisa
estar aberta e pertencer ao usuário.

Pré-requisitos: `finance:write`, sessão aberta selecionada no detalhe e operador
igual a quem abriu a sessão.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Tipo | sim | Entrada ou Saída; padrão Entrada | Saída |
| Valor (R$) | sim | maior que zero; mesma regra de formato do caixa | 50,00 |
| Motivo | sim | texto curto, sem dado pessoal | sangria para o cofre |

## Ações

- **Entrada / Saída** — alterna o tipo; o botão pressionado fica destacado e o
  valor de acessibilidade é atualizado.
- **Registrar movimento** — valida valor positivo e motivo, e envia com
  `Idempotency-Key`. Enquanto envia, mostra "Registrando…".
- **Cancelar** — fecha sem registrar.

Repetir o envio após timeout reusa a chave e não duplica o movimento.

## Estados

- `idle`: tipo Entrada, valor e motivo vazios.
- `saving`: campos e botões desabilitados.
- `success`: o modal fecha, o detalhe é atualizado e o movimento aparece na
  tabela de movimentos.
- `erro`: mensagem abaixo dos campos; em erro de permissão ou de sessão, os
  campos não são marcados como inválidos.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `VALIDATION_ERROR` | valor zero/negativo ou motivo vazio | informe o motivo; valor deve ser maior que zero |
| `CASH_SESSION_NOT_OPENER` | outra pessoa abriu a sessão | só quem abriu pode movimentar |
| `CASH_SESSION_ALREADY_CLOSED` | sessão fechada por outra aba | atualize a lista |
| `FINANCE_REFERENCE_NOT_FOUND` | sessão não existe mais | atualize a lista |
| `PERMISSION_DENIED` | falta `finance:write` | perfil sem permissão |
| `IDEMPOTENCY_CONFLICT` | mesma chave com outro conteúdo | recarregue e tente novamente |

## Permissões

Exige `finance:write` e que o usuário seja o operador que abriu a sessão. A
checagem é feita também no servidor, em cada escrita.

## Telas relacionadas

- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
- [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md)
- [erp-financeiro-caixa-fechar](erp-financeiro-caixa-fechar.md)
