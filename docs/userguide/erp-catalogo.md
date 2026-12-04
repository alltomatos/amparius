---
help_id: erp-catalogo
title: Módulo Catálogo (em breve)
locale: pt-BR
version: 1
app: erp-web
module: catalog
screen_id: erp.catalog
kind: screen
status: published
updated_at: 2026-12-04
keywords: [catálogo, produtos, serviços, em breve, módulo]
related: [erp-estoque, entitlement-modulo-bloqueado]
---

## Propósito

Representa o módulo Catálogo (itens e serviços comerciais) no client web.
Nesta versão a tela é um placeholder "em breve": não lista itens e não consulta
a API.

## Quando usar

Não se aplica como operação nesta versão. Abrir o módulo só confirma que ele
está liberado para a empresa.

Pré-requisitos: licença `catalog` ativa e `catalog:read`. Sem o código de
licença, o módulo não aparece na home.

## Campos

Não se aplica. A tela não tem formulário nem tabela.

## Ações

Não se aplica. Só existe a navegação normal do shell.

## Estados

- `em breve`: "Esta função ainda não está disponível. Avisaremos quando
  estiver."
- `loading`: "Carregando módulo…" enquanto o código do módulo é buscado.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `PERMISSION_DENIED` | link direto sem licença ou permissão | "Este módulo não está disponível para seu acesso nesta empresa." |

## Permissões

Exige licença `catalog` e `catalog:read`. A visibilidade é decidida pelo
servidor.

## Telas relacionadas

- [erp-estoque](erp-estoque.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
