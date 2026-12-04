---
help_id: erp-funerario
title: Módulo Funerário (em breve)
locale: pt-BR
version: 1
app: erp-web
module: funeral
screen_id: erp.funeral
kind: screen
status: published
updated_at: 2026-12-04
keywords: [funerário, atendimento, em breve, módulo]
related: [cliente-atendimento-funeral, cliente-ordens-servico, entitlement-modulo-bloqueado]
---

## Propósito

Representa o módulo Funerário no client web. Nesta versão a tela é um
placeholder "em breve": não carrega atendimento nem consulta a API. O
atendimento funerário já existe no cliente desktop (CL-02/CL-03).

## Quando usar

Não se aplica como operação nesta versão. Abrir o módulo serve apenas para
confirmar que ele está liberado para a empresa e que a função ainda não chegou
ao client web.

Pré-requisitos: licença `funeral` ativa e `funeral:read`. Sem o código de
licença, o módulo não aparece na home.

## Campos

Não se aplica. A tela não tem formulário nem tabela.

## Ações

Não se aplica. Só existe a navegação normal do shell (voltar à home, trocar de
empresa, sair).

## Estados

- `em breve`: "Esta função ainda não está disponível. Avisaremos quando
  estiver."
- `loading`: "Carregando módulo…" enquanto o código do módulo é buscado.

Nenhuma chamada de rede é feita para montar o painel "em breve".

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `PERMISSION_DENIED` | link direto sem licença ou permissão | "Este módulo não está disponível para seu acesso nesta empresa." |

## Permissões

Exige licença `funeral` e `funeral:read`. A visibilidade é decidida pelo
servidor; a tela não libera o módulo por conta própria.

## Telas relacionadas

- [cliente-atendimento-funeral](cliente-atendimento-funeral.md)
- [cliente-ordens-servico](cliente-ordens-servico.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
