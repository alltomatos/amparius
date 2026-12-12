# DDJDZPdO — parecer da fila de Aprovações

**Merge e publicação pendentes de dois ajustes nas mensagens da tela.** Revisado em 12/12/2026 no `622ec8c`, pai `bba853a`, com app montado em jsdom e API simulada por fixtures sintéticas. O diff tem quatro arquivos web. A base contém `a646d3b`, `d9425c0` e o ajuste do contrato em `bba853a`.

## Achados

1. **P2 — motivo de vínculo aponta para o pedido errado.** Em pt-BR, `cash_session_already_linked` diz “já está vinculado a este pedido”. Em es-419, diz “ya está vinculado a esta solicitud”. O backend usa o motivo para qualquer `approval_id` não nulo na sessão fechada que requer aprovação. Duas chaves distintas podem criar pedidos para a mesma sessão antes da primeira aprovação, pois a unicidade do pedido é pela chave e a criação exige que a sessão ainda esteja livre. Após aprovar o primeiro, o segundo pode exibir esse motivo e apontar para si mesmo. **Aceite:** exibir texto neutro nos dois idiomas, como “O fechamento desta sessão já está vinculado a um pedido de aprovação”, e validar lista, detalhe e `title` para o segundo pedido. [SQL do motivo](../../internal/modules/finance/approval_repository.go#L180) · [Catálogo pt-BR](../../web/staging/app/src/locales/finance.pt-BR.json#L166) · [Catálogo es-419](../../web/staging/app/src/locales/finance.es-419.json#L166)
2. **P3 — um código desconhecido pode encontrar um rótulo de outra função.** A sonda com `cash_future` mostrou corretamente a mensagem genérica. Com `blocked_reason="status_pending"`, código fora dos seis motivos, o app montado exibiu o badge e botões desabilitados, mas usou “Pendente” como texto e `title`. A busca usa todo o prefixo `finance.approvals`. **Aceite:** restringir a tradução aos seis motivos conhecidos e usar a mensagem genérica para qualquer outro código ou valor ausente, sem exibir o código bruto. Cobrir um valor inédito e um que coincida com a chave de outro rótulo. [Resolução do motivo](../../web/staging/app/src/modules/financeiro/ApprovalQueue.jsx#L53)

## Evidência funcional

- No app montado, as seis linhas exibiram o badge, a frase do catálogo e o `title` nos dois botões, na lista e no detalhe. Os botões nativos estavam desabilitados e foram ignorados pelo Tab na sequência simulada. Cliques nos dois controles não abriram confirmação nem enviaram decisão.
- Com `actionable=true` ou campo ausente, o pedido elegível manteve as duas ações. Falta de permissão, autoaprovação e CNPJ diferente mantiveram os motivos anteriores e os botões desabilitados, sem badge. Pedido aprovado omitiu as ações inclusive com campos antigos presentes.
- Dois solicitantes com nome de exibição idêntico tiveram resultados diferentes conforme o ID do usuário. Confirmar o pedido elegível enviou uma requisição ao caminho com o ID do pedido selecionado. O nome não participa da decisão.
- App montado e fluxo de decisão usam HTTP simulado. A sonda independente passou depois de usar disparo de evento nos botões desabilitados e reler a tabela após trocar o filtro. A primeira versão da sonda atingiu o timeout. A sonda foi executada em checkout descartável.
- Em es-419, os seis motivos também apareceram no detalhe montado com o catálogo real. Os seis cenários adicionais passaram e confirmaram badge, mensagem, botões desabilitados e `title` nos dois controles.
- As mutações no teste versionado falharam nas asserções esperadas em checkout isolado. Remover `disabled` falhou em `toBeDisabled`. Remover `cash_session_not_pending` falhou na frase prevista e mostrou a genérica. Trocar o código `cash_session_already_linked` por `cash_session_missing` falhou na frase de vínculo.

## Gate local e orçamento

```text
npm run check-ui-imports                     7 arquivos, nenhum import proibido
npm run test:node                            70 passed, 0 failed
npm run test:ui -- --maxWorkers=2            329 passed, 32 arquivos
npm run help:check                           HELP_OK: 34 páginas, 4368 B gzip
npm run build                                Gate de bundle: OK
git diff --check bba853a 622ec8c              exit 0

bba853a  financeiro  89.793 / 90.000 B gzip     207 B de folga
622ec8c  financeiro  89.954 / 90.000 B gzip      46 B de folga
622ec8c  app         19.448 / 30.000 B gzip  10.552 B de folga
```

A medição local de referência difere em 5 B dos 89.798 B relatados no brief. O candidato coincidiu com 89.954 B. CSS compartilhado 9.035 B gzip, entry `app-KNG2KWYY.js` e hash CSP do Select igual nos dois builds. O build mede o fluxo financeiro em 17 arquivos. Os 46 B justificam cartão de acompanhamento para recuperar margem. O desmembramento do chunk não é bloqueio por si só enquanto o artefato do topo final passar no teto vigente. Repetir o build no commit corrigido e no artefato de publicação.

## Corte e homologação

- Após corrigir e retestar as mensagens, publicar API e web do mesmo topo que inclua `a646d3b`, `d9425c0`, `bba853a`, `622ec8c` e os ajustes. A fatia não introduz migração.
- Em hml, confirmar o commit servido e o JSON da API, perfis autorizados e sem permissão, CNPJs distintos, navegação por teclado e foco em navegador real. Simular decisão ou alteração por outro usuário entre listagem, confirmação e envio. Conferir atualização da fila, tratamento do retorno do servidor, ausência de nova gravação indevida e CSP do ambiente.
- **NEEDS INPUT ao Líder, para a operação em hml:** definir como retirar da fila um `cash_close` obsoleto. A tela desabilita ambas as ações conforme o escopo pedido. O reteste anterior provou que a API ainda aceita rejeitar uma sessão obsoleta em determinados casos. A decisão de produto é necessária para verificar o saneamento desses pedidos em homologação. [Parecer do backend](ddjdzpdo-a646d3b-parecer.md)
