---
help_id: cliente-painel-dia
title: Painel do dia do cliente
locale: pt-BR
version: 1
app: desktop
module: platform
screen_id: CL-01
kind: screen
status: published
updated_at: 2026-12-04
keywords: [painel do dia, fila offline, sincronização, conexão, estação]
related: [cliente-sincronizacao, cliente-atendimento-funeral, cliente-revisao-conflito]
---

## Propósito

É a tela inicial da estação Amparius. Mostra o estado da fila offline e da
conexão, permite sincronizar com o relay local e abre o atendimento funeral e a
tela de sincronização e revisão.

## Quando usar

Ao abrir a estação e ao longo do turno, para conferir pendências, conflitos e a
última sincronização. A fila funciona online, offline e em contingência; o
estado escolhido é gravado na fila.

Pré-requisitos: a estação precisa de **tenant** e **dispositivo** definidos. Para
sincronizar, também de endereço do relay, identificador do operador e
credencial da sessão. A credencial fica apenas em memória.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Conexão | sim, para declarar o estado | Online, Offline ou Contingência | Offline |
| Fila desta estação | não (exibição) | contadores | Pendentes: 2 |
| Operações | não (exibição) | sequência, tipo, situação, referência opaca, horário local, idade, tentativas, código técnico | #7 · jornada · pendente |
| Sincronização | não (exibição) | rótulo, detalhe e resultado | Pronto para sincronizar |
| Última sincronização | não (exibição) | data e hora local | 04/12/2026 15:10 |

A tela não mostra tenant, dispositivo, token, payload, XML nem PII. Nome,
documento e contato nunca entram na fila local.

## Ações

- **Escolher conexão** — registra Online, Offline ou Contingência. Contingência
  **não** autoriza emissão fiscal.
- **Sincronizar agora** — envia as operações pendentes em ordem de sequência. Se
  uma falhar por queda de rede, a execução para e a operação continua pendente.
- **Tentar novamente** — aparece quando a sincronização falhou ou foi
  interrompida; reapresenta somente operações ainda pendentes, com a mesma
  identidade e chave. Não reabre conflito nem falha de negócio.
- **Atualizar / Recarregar estado** — relê a fila do disco; bloqueado enquanto uma
  sincronização está em andamento.
- **Atendimento funeral** — abre CL-02/CL-03.
- **Sincronização e revisão** — abre CL-05.
- **Abrir revisão** — abre o detalhe somente leitura da revisão escolhida.

## Estados

- `loading`: "Carregando o estado da estação.".
- `ready`: contadores, operações e sincronização.
- `empty`: "Nenhuma operação na fila desta estação."
- `online`: "Conectado. A fila sincroniza com o relay quando não há pendências
  travadas."
- `offline`: "Sem conexão. A fila continua local, com sequência preservada;
  nada é perdido."
- `contingência`: "Contingência declarada: a operação local continua, mas
  contingência não autoriza emissão fiscal."
- `sincronizando`: "Sincronizando…" e ação desabilitada.
- `sincronização concluída`: contagens de sincronizadas, duplicadas, conflitos,
  rejeitadas e pendentes, com o motivo da interrupção, se houver.
- `erro fatal`: "Não foi possível abrir a fila local" com código, causa e
  próxima ação; a sincronização fica bloqueada.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `empty_tenant` / `empty_node` | configuração da estação incompleta | informe o tenant ou o dispositivo |
| `corrupt_store` | a fila falhou na verificação | preserve o arquivo e acione o suporte; nada foi reconstruído |
| `unsupported_store_version` | fila de versão mais nova | atualize o cliente; a fila não é reinterpretada |
| `tenant_mismatch` / `node_mismatch` | fila de outra loja ou estação | abra com a identidade correta |
| `io_error` | arquivo inacessível | verifique permissão e espaço em disco |
| falha de sincronização | relay ou credencial indisponível | a fila não foi alterada; tente depois de corrigir a causa |

## Permissões

Não se aplica permissão de módulo. O acesso é da estação configurada; a
sincronização exige credencial válida do operador. O cliente não exibe nem
altera o contexto de tenant — o relay valida tenant e aplica RLS.

## Telas relacionadas

- [cliente-atendimento-funeral](cliente-atendimento-funeral.md)
- [cliente-sincronizacao](cliente-sincronizacao.md)
- [cliente-revisao-conflito](cliente-revisao-conflito.md)
