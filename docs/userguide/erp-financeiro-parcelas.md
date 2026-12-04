---
help_id: erp-financeiro-parcelas
title: Parcelas e títulos
locale: pt-BR
version: 1
app: erp-web
module: finance
screen_id: erp.finance.titles
kind: screen
status: published
updated_at: 2026-12-04
keywords: [parcelas, títulos, vencimento, contraparte, situação, paginação]
related: [erp-financeiro, caixa-sessoes-e-conciliacao]
---

## Propósito

Lista os títulos do financeiro da empresa ativa, com vencimento, descrição,
contraparte, situação e valor. É uma tabela **somente leitura** nesta versão.

## Quando usar

Para conferir o que está em aberto, baixado, parcial ou cancelado antes de
operar o caixa ou de procurar um título específico. Não há filtro de situação
nesta aba: todos os títulos retornados pela API aparecem.

Pré-requisitos: licença `finance`, `finance:read` e empresa ativa resolvida.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Vencimento | não (exibição) | data | 10/12/2026 |
| Descrição | não (exibição) | texto truncado, completo no título do elemento | Serviço de velório |
| Contraparte | não (exibição) | nome; se não vier, "Contraparte não resolvida" | Funerária Exemplo |
| Situação | não (exibição) | Em aberto, Baixado, Parcial ou Cancelado | Em aberto |
| Valor | não (exibição) | reais, alinhado à direita | R$ 1.250,00 |

A API atual devolve apenas a referência da contraparte, não o nome; por isso a
coluna pode mostrar "Contraparte não resolvida". Isso é contrato, não erro de
tela.

## Ações

- **Anterior / Próxima** — paginação por cursor, dez títulos por página. A
  página e os cursores são escopados por empresa, usuário e filtros.

Não há ação de abrir, editar, baixar ou cancelar título nesta versão.

## Estados

- `loading`: quatro linhas em esqueleto.
- `success`: linhas com os dados do título.
- `empty`: "Nenhum título para os filtros escolhidos."
- `error`: "Não foi possível carregar os títulos." com botão de nova tentativa.
- `atualizando`: o rodapé mostra "· atualizando…" sem apagar as linhas atuais.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | volta ao login |
| `PERMISSION_DENIED` | falta `finance:read` | não carrega a lista |
| `UNAVAILABLE` / `FINANCE_UNAVAILABLE` | financeiro indisponível | tentar novamente |

## Permissões

Exige `finance:read`. Escritas de título não existem nesta aba; quando
existirem, exigirão permissão própria.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
