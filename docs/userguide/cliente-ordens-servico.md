---
help_id: cliente-ordens-servico
title: Ordens de serviço da jornada
locale: pt-BR
version: 1
app: desktop
module: funeral
screen_id: CL-03
kind: screen
status: published
updated_at: 2026-12-04
keywords: [ordem de serviço, OS, avançar, pausar, concluir, versão]
related: [cliente-atendimento-funeral, cliente-painel-dia, cliente-sincronizacao]
---

## Propósito

Mostra e opera as ordens de serviço da jornada local: selecionar uma ordem,
avançar, pausar ou concluir, sempre com a versão esperada. Cada ação vira uma
operação da fila offline.

## Quando usar

Depois de criar a jornada, quando o serviço começa, é pausado ou termina. As
ordens aparecem na mesma janela do atendimento, na seção **Ordens da jornada
local**.

Pré-requisitos: módulo `funeral` liberado, operador configurado e uma ordem já
existente na jornada. A versão esperada deve ser a versão lida do cartão.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Referência da ordem de serviço | sim | referência opaca | order-0001 |
| Versão esperada | sim | inteiro não negativo | 2 |
| Cartão da ordem | não (exibição) | OS, estado, versão, sequência, estado de sincronização | OS order-0001 · in_progress |

Estados de negócio exibidos: `open`, `in_progress`, `paused`, `completed`.
Estado de sincronização: `queued`, `done`, `error`, `conflict`.

## Ações

- **Selecionar ordem** — copia a referência e a versão do cartão para o
  formulário, evitando digitar versão errada.
- **Avançar ordem** — enfileira a transição para `in_progress` com a versão
  esperada.
- **Pausar ordem** — enfileira a transição para `paused`.
- **Concluir ordem** — enfileira a transição para `completed`.
- **Voltar ao painel** — retorna ao CL-01.

Cada transição usa a chave `cl03-<ação>-<ordem>-<versão>`: repetir não duplica.

## Estados

- `queued`: operação na fila, ainda não enviada.
- `done`: sincronizada.
- `error`: falha; o cartão mostra o código técnico.
- `conflict`: "Revisão necessária; a ordem não foi sobrescrita."
- `vazio`: nenhuma ordem na jornada local.
- `sem versão`: a ação fica desabilitada até a versão ser informada.

## Erros

| Código/situação | Quando aparece | O que a tela diz |
|---|---|---|
| `InvalidPayload(order_ref)` | referência vazia ou fora do formato | corrija a referência |
| `expected_version invalido` | versão vazia, não numérica ou acima do limite | informe a versão lida |
| conflito de versão | outra estação alterou a ordem | revisão necessária; nada é sobrescrito |
| falha de transporte | operação não enviada | continua pendente no painel |

## Permissões

Exige o módulo `funeral` liberado e operador configurado. A API do servidor é a
autoridade sobre as transições válidas; o cliente apenas enfileira a intenção.

## Telas relacionadas

- [cliente-atendimento-funeral](cliente-atendimento-funeral.md)
- [cliente-painel-dia](cliente-painel-dia.md)
- [cliente-sincronizacao](cliente-sincronizacao.md)
