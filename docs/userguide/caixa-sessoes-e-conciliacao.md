---
help_id: caixa-sessoes-e-conciliacao
title: Caixa, sessões e conferência
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.cash
kind: screen
status: published
updated_at: 2026-12-17
keywords: [caixa, sessão, abertura, fechamento, diferença, sangria, suprimento, ponto de caixa]
related: [erp-financeiro, erp-financeiro-caixa-abrir, erp-financeiro-caixa-movimento, erp-financeiro-caixa-fechar, erp-financeiro-pontos-caixa]
---

## Propósito

É a aba Caixa/sessões do Financeiro: lista as sessões de caixa da empresa,
permite filtrar por situação, abrir uma sessão, registrar entradas e saídas,
conferir o valor esperado e fechar o caixa com o valor contado.

## Quando usar

No início e no fim do turno do operador de caixa, e sempre que for preciso
lançar uma sangria, um suprimento ou conferir a gaveta. O caixa padrão é por
usuário: cada operador abre e fecha a própria sessão.

Pré-requisitos: licença `finance`, `finance:read` para consultar e
`finance:write` para abrir, movimentar e fechar. A sessão só pode ser operada
por quem a abriu.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Filtro de situação | não | Todas, Abertas ou Fechadas | Abertas |
| Lista de sessões | não (exibição) | aberta em, fechada em, operador, abertura, esperado, contado, diferença, situação | — |
| Detalhe | não (exibição) | abertura, entradas, saídas, baixas em dinheiro, esperado, contado, diferença, observação | — |
| Movimentos | não (exibição) | tipo, valor, motivo, quando | Entrada · R$ 100,00 · troco |

Valores são exibidos em reais, com centavos; a diferença mostra sinal e a
palavra "sobrou" ou "faltou", não apenas cor.

## Ações

- **Abrir caixa** — abre o modal de abertura. Desabilitado sem
  `finance:write`, com a explicação ao lado.
- **Filtrar** — Todas, Abertas ou Fechadas; trocar o filtro limpa a seleção.
- **Detalhe** — abre a sessão escolhida abaixo da lista, sem sair da aba.
- **Ocultar detalhe** — fecha o painel de detalhe e mantém a lista onde estava.
- **Registrar movimento** — abre o modal de entrada/saída, só para sessão
  aberta e para quem a abriu.
- **Fechar caixa** — abre o modal de fechamento, com a mesma restrição.
- **Anterior / Próxima** — paginação por cursor, dez sessões por página.
- **Pontos de caixa** — abre ou fecha a manutenção de pontos de caixa da empresa ativa (cadastro, ativação e inativação), descrita em [Pontos de caixa](erp-financeiro-pontos-caixa.md). O botão só aparece para quem tem `finance:read`.

A lista é somente leitura; não há edição nem exclusão de sessão.

## Estados

- `loading`: esqueleto de quatro linhas ou "Carregando…".
- `success`: sessão aberta aparece no detalhe com a etiqueta "Aberta"; sessão
  fechada mostra contado e diferença persistidos.
- `empty`: "Nenhuma sessão de caixa para os filtros escolhidos."
- `sem permissão de escrita`: o botão Abrir caixa fica desabilitado e a tela
  explica que abrir, movimentar e fechar exigem `finance:write`.
- `sessão de outro operador`: os botões de movimento e fechamento ficam
  desabilitados com o motivo "Somente quem abriu a sessão…".
- `erro`: a lista ou o detalhe mostram a mensagem e um botão de nova tentativa.

O valor esperado é calculado pelo servidor (abertura + entradas − saídas +
baixas em dinheiro). A tela mostra; nunca corrige o esperado por conta própria.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `CASH_SESSION_ALREADY_OPEN` | já existe caixa aberto do usuário | feche o caixa atual antes de abrir outro |
| `CASH_SESSION_ALREADY_CLOSED` | sessão já fechada | atualize a lista para ver o fechamento |
| `CASH_SESSION_NOT_OPENER` | outra pessoa abriu a sessão | só quem abriu pode movimentar ou fechar |
| `PERMISSION_DENIED` | falta `finance:write` | perfil sem permissão para alterar o caixa |
| `FINANCE_REFERENCE_NOT_FOUND` | sessão não existe mais nesta empresa | atualize a lista |
| `UNAVAILABLE` / `FINANCE_UNAVAILABLE` | financeiro indisponível | tentar novamente |
| `IDEMPOTENCY_CONFLICT` | mesma chave com conteúdo diferente | recarregar e tentar de novo |

## Permissões

`finance:read` para ver a aba; `finance:write` para abrir, movimentar e fechar.
Nesta versão, `owner`, `admin` e `manager` têm escrita; outros perfis operam
somente leitura. O servidor continua sendo a autoridade: se ele responder 403, a
tela mostra o erro real.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md)
- [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md)
- [erp-financeiro-caixa-fechar](erp-financeiro-caixa-fechar.md)
- [Pontos de caixa](erp-financeiro-pontos-caixa.md)
