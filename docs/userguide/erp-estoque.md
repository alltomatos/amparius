---
help_id: erp-estoque
title: Módulo Estoque (em breve)
locale: pt-BR
version: 1
app: erp-web
module: inventory
screen_id: erp.inventory
kind: screen
status: published
updated_at: 2026-12-04
keywords: [estoque, inventário, em breve, módulo]
related: [erp-catalogo, entitlement-modulo-bloqueado]
---

## Propósito

Representa o módulo Estoque no client web. Nesta versão a tela é um placeholder
"em breve" e o módulo não aparece na navegação: a política atual não tem
permissão de leitura de estoque, então o servidor não devolve o código
`inventory`. A tela existe para quando o servidor passar a liberá-lo.

## Quando usar

Não se aplica como operação nesta versão. Se o módulo aparecer, abrir mostra
apenas o aviso de indisponibilidade.

Pré-requisitos: licença `inventory` e uma permissão de leitura de estoque
liberada pelo servidor — hoje inexistente.

## Campos

Não se aplica. A tela não tem formulário nem tabela.

## Ações

Não se aplica. Só existe a navegação normal do shell.

## Estados

- `em breve`: "Esta função ainda não está disponível. Avisaremos quando
  estiver."
- `oculto`: hoje é o estado real — o módulo não é devolvido por
  `visible-modules` e não aparece na home.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `PERMISSION_DENIED` | link direto sem liberação | "Este módulo não está disponível para seu acesso nesta empresa." |

## Permissões

Licença `inventory` **e** uma permissão de leitura de estoque. Não invente uma
permissão na tela: a decisão é do servidor (`moduleReadPermissions`).

## Telas relacionadas

- [erp-catalogo](erp-catalogo.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
