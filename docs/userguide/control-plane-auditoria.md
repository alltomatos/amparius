---
help_id: control-plane-auditoria
title: Auditoria da licença
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.audit
kind: screen
status: published
updated_at: 2026-12-04
keywords: [auditoria, eventos, histórico, licença, ator]
related: [control-plane-detalhe-licenca, control-plane-licencas]
---

## Propósito

Mostra a linha do tempo de eventos da licença selecionada: o que aconteceu, por
qual origem, quando e por qual ator. É a trilha que explica o estado atual da
licença.

## Quando usar

Depois de selecionar um módulo, para conferir quem concedeu, revogou ou ajustou
a licença e em que momento. Também serve para verificar se uma alteração
realmente foi registrada.

Pré-requisitos: empresa e módulo selecionados; sessão com `entitlement:read`.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Ação | não (exibição) | texto do evento | entitlement.grant |
| Origem | não (exibição) | texto | admin |
| Data | não (exibição) | data e hora | 04/12/2026 14:32 |
| Ator | não (exibição) | identificador opaco | 01996a1e-… |

A tela não mostra payload, valor fiscal, dado de cliente nem conteúdo livre.

## Ações

- **Anterior / Próxima** — paginação por cursor, até 20 eventos por página,
  do mais recente para o mais antigo.

Não há edição nem exclusão de evento: a auditoria é append-only.

## Estados

- `loading`: a lista fica vazia enquanto o detalhe carrega.
- `success`: `N evento(s).`
- `empty`: "Sem eventos de auditoria.".
- `error`: `CÓDIGO: mensagem` e o rastreio no rodapé.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `ENTITLEMENT_UNAVAILABLE` | auditoria indisponível | `ENTITLEMENT_UNAVAILABLE: …` |
| `PERMISSION_DENIED` | falta `entitlement:read` | `PERMISSION_DENIED: …` |
| `AUTHENTICATION_REQUIRED` | sessão expirada | `AUTHENTICATION_REQUIRED: …` |

## Permissões

Exige `entitlement:read`. A auditoria não tem permissão própria: quem pode ler a
licença pode ler o histórico dela. Nenhum evento é apagado por mudança de
licença.

## Telas relacionadas

- [control-plane-detalhe-licenca](control-plane-detalhe-licenca.md)
- [control-plane-licencas](control-plane-licencas.md)
