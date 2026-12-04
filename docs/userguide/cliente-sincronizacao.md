---
help_id: cliente-sincronizacao
title: Sincronização e backlog da estação
locale: pt-BR
version: 1
app: desktop
module: platform
screen_id: CL-05
kind: screen
status: published
updated_at: 2026-12-04
keywords: [sincronização, backlog, fila, duplicadas, conflitos, retentativas]
related: [cliente-painel-dia, cliente-revisao-conflito]
---

## Propósito

Acompanha o envio da fila local ao relay e mostra o backlog por sequência e
tipo, o resultado da última execução e as tarefas de revisão abertas. Não é tela
de edição: não resolve conflito e não substitui a autoridade do relay ou do
SaaS.

## Quando usar

Quando houver pendências, interrupção de transporte ou conflito para revisar.
Abra **Sincronização e revisão** no painel do dia. A tela lê a fila persistida e
o resultado da última execução.

Pré-requisitos: fila local aberta e, para sincronizar, relay e credencial
configurados.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Resultado da sincronização | não (exibição) | sincronizadas, duplicadas, falhas, conflitos, retentativas | 4 sincronizadas |
| Backlog da estação | não (exibição) | sequência, tipo, referência opaca, status, tentativas, código | #7 · jornada · pending |
| Operações do backlog | não (exibição) | detalhe por operação | — |
| Tarefas de revisão | não (exibição) | tipo, operação e código sanitizado | conflito de versão |

A tela mostra apenas sequência, tipo, referência opaca, status, tentativas,
código técnico e contagens. Nunca tenant, dispositivo, payload, XML, token, nome
ou resposta crua do relay.

## Ações

- **Sincronizar agora** — envia o backlog em ordem de sequência, se houver
  pendências e o relay estiver configurado.
- **Tentar novamente** — reapresenta somente operações ainda `pending`, com o
  mesmo `operation_id`, `seq`, chave de idempotência e hash. Não cria nova
  sequência nem duplica contrato, caixa ou emissão.
- **Abrir revisão** — abre o detalhe somente leitura da tarefa escolhida.
- **Voltar ao painel** — retorna ao CL-01.

Falha terminal, conflito e rejeição fiscal não são reabertos por **Tentar
novamente**.

## Estados

- `sem execução`: "Ainda não houve uma execução do transporte."
- `pendências`: backlog com operações aguardando envio.
- `sincronizando`: envio em andamento; ação desabilitada.
- `concluído`: "Sincronização concluída" com as contagens.
- `interrompido`: o resultado informa o motivo da interrupção e as pendências
  continuam na fila.
- `revisão aberta`: detalhe da tarefa em modo somente leitura.
- `vazio`: "Nenhuma tarefa de revisão aberta."

Contagens de **duplicadas** são replay idempotente aceito pelo relay, não nova
operação criada pelo cliente.

## Erros

| Código/situação | Quando aparece | O que a tela diz |
|---|---|---|
| relay/credencial ausentes | tentativa de sincronizar | "Sincronização indisponível" com o motivo |
| falha de transporte | queda no meio do envio | "Sincronização falhou" com o código; a fila não muda |
| `sync_worker_stopped` | o processo de envio parou | falha exibida; tentar novamente |
| conflito/rejeição | resposta de negócio do relay | permanece no backlog; abrir revisão |

## Permissões

Não se aplica permissão de módulo. A sincronização exige credencial válida do
operador, configurada na estação. O cliente não exibe nem altera o tenant.

## Telas relacionadas

- [cliente-painel-dia](cliente-painel-dia.md)
- [cliente-revisao-conflito](cliente-revisao-conflito.md)
