---
help_id: cliente-revisao-conflito
title: Revisão de conflito na estação
locale: pt-BR
version: 1
app: desktop
module: platform
screen_id: CL-05.review
kind: state
status: published
updated_at: 2026-12-04
keywords: [revisão, conflito, operação bloqueada, last-write-wins, fiscal]
related: [cliente-sincronizacao, cliente-painel-dia]
---

## Propósito

Apresenta uma tarefa de revisão em modo somente leitura: o tipo, a operação
opaca, o código técnico sanitizado e a orientação de revisão. Explica por que a
operação não segue sozinha e por que o valor local foi preservado.

## Quando usar

Quando o painel ou a tela de sincronização mostram "Revisão necessária" ou
"Conflito". Selecione **Abrir revisão** na operação ou na tarefa. Não existe
resolução automática nem `last-write-wins`.

Pré-requisitos: uma tarefa de revisão aberta na fila da estação.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Operação | não (exibição) | referência opaca | op_opaque_0001 |
| Código técnico | não (exibição) | código sanitizado | version_conflict |
| Orientação | não (exibição) | texto de revisão | preserve o estado local e acione o suporte |

Nenhum payload, valor, XML, tenant ou PII é exibido.

## Ações

- **Voltar à sincronização** — retorna ao CL-05.
- **Voltar ao painel** — quando aberta a partir do painel do dia.

Não há botão para escolher vencedor, fechar tarefa, alterar valor ou aplicar a
versão mais recente.

## Estados

- `aberta`: o detalhe mostra operação, código e orientação.
- `nenhuma tarefa selecionada`: "Nenhuma tarefa de revisão selecionada.".
- `lista vazia`: "Nenhuma tarefa de revisão aberta.".

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `version_conflict` | outra estação alterou a entidade | conflito sem resolução automática |
| `operation_conflict` | operação repetida com conteúdo diferente | revisão necessária |
| rejeição fiscal | emissão recusada pelo servidor | não reenviar pela tela; encaminhar à revisão autorizada |

## Permissões

Não se aplica permissão de módulo. Em dinheiro e fiscal, o conflito permanece
bloqueado até uma decisão autorizada e auditada; a tela não contorna esse
bloqueio.

## Telas relacionadas

- [cliente-sincronizacao](cliente-sincronizacao.md)
- [cliente-painel-dia](cliente-painel-dia.md)
