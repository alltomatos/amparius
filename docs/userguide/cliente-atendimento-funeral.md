---
help_id: cliente-atendimento-funeral
title: Atendimento funeral na estação
locale: pt-BR
version: 1
app: desktop
module: funeral
screen_id: CL-02
kind: screen
status: published
updated_at: 2026-12-04
keywords: [atendimento, funeral, jornada, velório, contrato, fila offline]
related: [cliente-painel-dia, cliente-ordens-servico, cliente-sincronizacao]
---

## Propósito

Registra a jornada de atendimento funerário como uma operação na fila local: o
contrato, o tipo de serviço, o local e a janela de horário. O formulário aceita
somente referências opacas e valores operacionais; a API do servidor continua
sendo a autoridade para licença, contrato ativo e transições válidas.

## Quando usar

Quando a estação precisa criar a jornada de um atendimento, mesmo sem internet.
Abra **Atendimento funeral** no painel do dia. A operação é enfileirada e
sincronizada depois pelo painel.

Pré-requisitos: módulo `funeral` liberado para a estação, operador configurado e
a confirmação de que o contrato está ativo no contexto autorizado. Em
contingência, nenhuma emissão fiscal é autorizada.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Tipo de operação | sim | Criar jornada, Avançar ordem, Pausar ordem ou Concluir ordem | Criar jornada |
| Referência da parte | não | referência opaca, até 128 caracteres | party-0001 |
| Contrato active | sim, em Criar jornada | referência opaca | contract-0001 |
| Confirmo que o contrato está active | sim, em Criar jornada | caixa de seleção | marcado |
| Tipo de serviço | sim, em Criar jornada | referência opaca; padrão `wake` | wake |
| Referência do local | sim, em Criar jornada | referência opaca | location-sala-1 |
| Referência do recurso | não | referência opaca | resource-urn-1 |
| Início / Fim | sim, em Criar jornada | data e hora RFC 3339 | 2026-12-04T18:00:00-03:00 |
| Fuso IANA | sim, em Criar jornada | fuso IANA; padrão America/Fortaleza | America/Fortaleza |

Referências aceitam letras, números e `-_.:/+TZ`, até 128 caracteres. Nome,
documento, contato e texto livre **não** são aceitos nem registrados em log.

## Ações

- **Criar jornada** — valida contrato ativo, serviço, local, início, fim e fuso,
  e enfileira a operação.
- **Avançar ordem / Pausar ordem / Concluir ordem** — usam a referência da ordem
  e a versão esperada; ver a tela de ordens de serviço.
- **Voltar ao painel** — retorna ao CL-01 sem descartar a fila.

Cada tipo tem sua própria chave de idempotência, derivada do contrato ou da
ordem e da versão: repetir não duplica a operação.

## Estados

- `online`: "A operação será persistida na fila e poderá ser sincronizada pelo
  painel do dia."
- `offline`: "A operação será enfileirada localmente e enviada quando houver
  conexão."
- `contingência`: "A operação será enfileirada em contingência; nenhuma emissão
  fiscal é autorizada aqui."
- `serviço indisponível`: "Relay ou identidade do operador indisponível;
  nenhuma operação será simulada." — o envio fica desabilitado.
- `módulo bloqueado`: "O módulo funeral não está habilitado para esta estação;
  nenhuma operação será criada."
- `enfileirada`: "Enfileirada", com sequência local e identificador da operação.
- `conflito`: "Conflito; revisão necessária", com o código e o aviso de que o
  estado local foi preservado.
- `erro`: código e mensagem, sem simular sucesso.

## Erros

| Código/situação | Quando aparece | O que a tela diz |
|---|---|---|
| `contract_active_required` | confirmação do contrato desmarcada | peça a confirmação antes de enfileirar |
| `InvalidPayload(campo)` | referência vazia ou fora do formato | corrija o campo indicado |
| `expected_version invalido` | versão da ordem não inteira | informe a versão lida |
| conflito de domínio | versão da ordem vencida ou regra do servidor | revisão necessária; nada é sobrescrito |
| falha de transporte | fila não enviada | a operação continua pendente no painel |

## Permissões

Exige o módulo `funeral` liberado para a estação. A estação precisa de operador
configurado; sem ele, o envio fica desabilitado. O cliente não decide
entitlement: a falta de licença aparece como "Módulo bloqueado".

## Telas relacionadas

- [cliente-painel-dia](cliente-painel-dia.md)
- [cliente-ordens-servico](cliente-ordens-servico.md)
- [cliente-sincronizacao](cliente-sincronizacao.md)
