---
help_id: entitlement-modulo-bloqueado
title: Módulo bloqueado por licença
locale: pt-BR
version: 1
app: erp-web
module: platform
screen_id: erp.entitlement.blocked
kind: state
status: published
updated_at: 2026-12-04
keywords: [módulo bloqueado, licença, sem acesso, como obter acesso]
related: [client-web-navegacao-modulos, control-plane-detalhe-licenca]
---

## Propósito

Explica por que um módulo não abre no ERP: ele não está liberado para o usuário
na empresa ativa. O estado aparece quando alguém chega ao módulo por link
direto sem licença ativa ou sem a permissão de leitura correspondente.

## Quando usar

Quando a tela mostra "Este módulo não está disponível para seu acesso nesta
empresa." em vez do conteúdo do módulo. Antes de pedir acesso, confira a empresa
ativa: a licença pode existir em outra empresa do tenant.

Pré-requisitos: nenhum para ler esta página. Para abrir o módulo, é preciso
licença ativa **e** permissão de leitura do módulo na empresa ativa.

## Campos

Não se aplica. O estado não tem formulário; mostra apenas a mensagem e a
navegação do shell.

## Ações

- **Voltar à home / Início** — retorna à grade de módulos.
- **Como obter acesso** — previsto para o diálogo/toast de módulo bloqueado
  (T2); **ainda não existe nesta versão**. Hoje o caminho é pedir a um
  administrador que confira a licença no control plane e o vínculo de grupo no
  ERP.

O painel de estado não permite "tentar de novo" o módulo: repetir não muda a
licença.

## Estados

- `bloqueado`: "Este módulo não está disponível para seu acesso nesta empresa."
- `oculto no menu`: quando o módulo não está liberado, ele não aparece na home
  nem na barra; não há botão de ajuda nesse caso.
- `deep link sem licença`: o painel de estado aparece no lugar do módulo e não
  baixa o código do módulo.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `MODULE_FORBIDDEN` (estado local `shell.module.forbidden`) | módulo não liberado | "Este módulo não está disponível para seu acesso nesta empresa." |
| `PERMISSION_DENIED` | API recusa a leitura do módulo | mesma mensagem, sem revelar a licença de outro tenant |

A tela não distingue "sem licença" de "sem permissão" para o usuário final; o
administrador confere os dois no ERP (vínculos) e no control plane (licença).

## Permissões

Depende da licença do módulo e da permissão de leitura (por exemplo,
`finance:read`). Nenhuma permissão especial para ler esta página. O servidor é a
autoridade sobre a liberação; a tela não contorna a recusa.

## Telas relacionadas

- [client-web-navegacao-modulos](client-web-navegacao-modulos.md)
- [control-plane-detalhe-licenca](control-plane-detalhe-licenca.md)
