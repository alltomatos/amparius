---
help_id: erp-financeiro-caixa-abrir
title: Abrir sessão de caixa
locale: pt-BR
version: 3
app: erp-web
module: finance
screen_id: erp.finance.cash.open
kind: modal
status: published
updated_at: 2026-12-17
keywords: [abrir caixa, fundo de troco, valor de abertura, sessão, ponto de caixa, ponto inativo]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-pontos-caixa, erp-financeiro-caixa-movimento, erp-financeiro-caixa-fechar]
---

## Propósito

Abre a sessão de caixa do operador informando o dinheiro que está na gaveta
naquele momento. Só pode existir uma sessão aberta por usuário.

## Quando usar

No começo do turno, antes de receber pagamentos ou registrar movimentos. Não use
para "corrigir" uma sessão existente: se já houver caixa aberto, feche-o antes.

Pré-requisitos: `finance:write`, ponto ativo da empresa selecionada e valor de
abertura conferido na gaveta. O formulário bloqueia pontos em que você já
tem uma sessão aberta. Escolher outro ponto encerra a sessão anterior
automaticamente, conforme o contrato de caixa v2.

O seletor **Ponto de caixa** lista somente pontos **ativos** da **empresa ativa**:
pontos de outra empresa, inativos ou sem CNPJ (legado) não aparecem. Pontos em
que você já tem sessão aberta aparecem desabilitados com o sufixo "— caixa já
aberto". Se não houver ponto ativo, aparece "Nenhum ponto de caixa ativo nesta
empresa. Ative ou cadastre um ponto para abrir a sessão." e o seletor fica
desabilitado. Os pontos são mantidos em [Pontos de caixa](erp-financeiro-pontos-caixa.md).

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Ponto de caixa | sim | selecione um ponto ativo da empresa ativa | Loja 01 |
| Valor de abertura (R$) | sim | valor em reais; aceita `780,50`, `780.50`, `1.234,56` ou `R$ 780,50` | 150,00 |

O valor de abertura pode ser zero. Valores negativos são rejeitados. O formulário
converte o valor para centavos sem arredondamento silencioso.

## Ações

- **Abrir sessão** — envia o ponto e o valor de abertura com `Idempotency-Key`. Enquanto
  envia, o botão fica desabilitado e mostra "Abrindo…".
- **Cancelar** — fecha o modal sem abrir nada.
- **Ver sessões abertas** — aparece somente quando a API responde que já existe
  caixa aberto; fecha o modal, filtra a lista por abertas e avisa.

Repetir o envio depois de um timeout reusa a mesma chave e não abre duas
sessões. Em um replay de abertura já autorizada com a mesma chave, o servidor
revalida a visibilidade do ponto no escopo financeiro atual: se o ponto
continua visível, devolve a sessão original mesmo depois de o ponto ser
inativado ou de a empresa ativa mudar; se o ponto saiu do escopo, responde
`404 FINANCE_REFERENCE_NOT_FOUND`, sem revelar a sessão. Nesse replay o
servidor não reaplica as guardas de empresa ativa, status ou teto de uma
abertura nova.

Ao receber `409 CASH_POINT_INACTIVE`, `409 CASH_POINT_COMPANY_REQUIRED`,
`409 FINANCE_COMPANY_MISMATCH` ou `404 FINANCE_REFERENCE_NOT_FOUND`, o modal
limpa a seleção do ponto, recarrega pontos e sessões e renova a chave de
idempotência, preservando o valor de abertura digitado.

Inativar um ponto bloqueia somente a abertura nova (`409 CASH_POINT_INACTIVE`).
Sessões já abertas continuam aceitando movimento, fechamento e consulta até o
fechamento normal; reativar o ponto libera novas aberturas.

## Estados

- `idle`: campo vazio, foco no valor.
- `saving`: botões desabilitados, "Abrindo…".
- `success`: o modal fecha, a sessão nova é selecionada e a tela avisa "Sessão
  de caixa aberta.".
- `erro de validação`: mensagem abaixo do campo, campo marcado como inválido.
- `conflito de caixa aberto`: mensagem e o atalho "Ver sessões abertas".
- `ponto inativo na abertura`: o modal mostra "O ponto selecionado está inativo.
  Se houver outro ponto ativo, selecione-o para abrir a sessão.", recarrega a
  lista, limpa a seleção e mantém o valor de abertura. "Abrir sessão" só é
  reabilitado depois de escolher um ponto ativo; sem nenhum ponto ativo, o
  seletor fica desabilitado e o modal orienta ativar ou cadastrar um ponto.
- `sem ponto ativo`: "Nenhum ponto de caixa ativo nesta empresa. Ative ou
  cadastre um ponto para abrir a sessão.".

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `CASH_SESSION_ALREADY_OPEN` | você já tem caixa aberto neste ponto | use "Ver sessões abertas" para encontrar a sessão |
| `CASH_POINT_INACTIVE` | o ponto escolhido ficou inativo antes de uma abertura nova | o ponto selecionado está inativo; a lista recarrega, a seleção é limpa e o valor digitado é preservado; escolha um ponto ativo (sessões já abertas continuam operando) |
| `CASH_POINT_COMPANY_REQUIRED` | ponto sem empresa vinculada (legado) | escolha um ponto ativo da empresa ativa; a lista recarrega e a seleção é limpa |
| `FINANCE_COMPANY_MISMATCH` | o ponto visível é de outra empresa, não da ativa | o ponto pertence a outra empresa; selecione um ponto da empresa ativa ou troque de empresa; a lista recarrega |
| `FINANCE_REFERENCE_NOT_FOUND` | ponto inexistente, de outro tenant, fora do escopo ou replay cujo ponto saiu do escopo | recarrega a lista e limpa a seleção; a resposta não distingue os casos |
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
- [Pontos de caixa](erp-financeiro-pontos-caixa.md)
- [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md)
- [erp-financeiro-caixa-fechar](erp-financeiro-caixa-fechar.md)
