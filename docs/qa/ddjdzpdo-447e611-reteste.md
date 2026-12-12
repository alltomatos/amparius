# DDJDZPdO — reteste da fila de Aprovações

**Merge liberado para `622ec8c` + `447e611`. Publicação em hml liberada para o artefato do corte que passar no gate de bundle.** Os dois achados do [parecer anterior](ddjdzpdo-622ec8c-parecer.md) foram fechados no cenário de produto. Revisão independente em 12/12/2026 com app e componentes montados em jsdom, fixtures sintéticas e uma sonda complementar em PostgreSQL 16.16.

## Mensagens e motivos

- A varredura encontrou **32 chaves literais distintas e 85 chaves efetivas** do componente, incluindo as famílias de status, botão, confirmação, resultado, filtros e rótulos de tabela e detalhe. Todas estavam presentes nas duas locales. O diff semântico completo de cada catálogo contra `622ec8c` mostrou apenas as seis renomeações, o texto de vínculo e a mensagem genérica nova. Os demais textos e parâmetros de interpolação permaneceram iguais.
- Os seis códigos renderizaram os motivos esperados na lista e no detalhe. `status_pending` e `cash_future` exibiram a mensagem genérica em pt-BR, com badge e botões desabilitados. A sonda em es-419 também cobriu os seis códigos, `status_pending`, `__proto__` e valor ausente. O mapa tem protótipo nulo e não usa o código recebido como chave ampla do catálogo. [Componente](../../web/staging/app/src/modules/financeiro/ApprovalQueue.jsx#L27)
- A sonda PostgreSQL usou schema 75, com `amparius_app` sem superusuário ou BYPASSRLS. Criou dois pedidos para a mesma sessão com chaves distintas, aprovou o primeiro e confirmou que a sessão ficou vinculada a ele. Repetir a criação do segundo manteve seu ID e status pendente, com `actionable=false` e `cash_session_already_linked`. O texto “outro pedido” corresponde ao vínculo observado.

## Ordenação, filtros e mutações

A lista de pendentes moveu os pedidos com `actionable=false` para o fim antes de paginar, preservando a ordem original dentro de cada grupo. Pedidos com `true` e com campo ausente mantiveram sua ordem relativa. A sonda cobriu 0 e 1 registro sem navegação e 21 registros com páginas de 20 e 1. Verificou filtros por tipo, empresa ativa ou todas as empresas, aprovado, rejeitado e todas as situações. A visualização de todas as situações preservou a ordem da API.

As mutações foram aplicadas individualmente em checkout isolado e revertidas após o teste. Todas falharam pelo comportamento esperado.

| Mutação | Falha observada |
| --- | --- |
| Retirar a ordenação | O primeiro botão esperado como elegível ficou desabilitado |
| Permitir usar o código desconhecido como chave do catálogo | `status_pending` deixou de mostrar a mensagem genérica |
| Voltar a “este pedido” | A sonda deixou de encontrar a frase de vínculo a outro pedido |
| Renomear apenas a chave da locale para “Próxima” | A paginação deixou de encontrar o botão pelo nome acessível esperado |

## Gate local

```text
npm run check-ui-imports                 7 arquivos, nenhum import proibido
npm run test:node                        70 passed, 0 failed
npm run test:ui -- --maxWorkers=2         329 passed, 32 arquivos
npm run help:check                       HELP_OK: 34 páginas, índice 4368 B gzip
npm run build                            Gate de bundle: OK
git diff --check 622ec8c 447e611          exit 0

Vitest focado, com sondas                34 passed, 3 arquivos
Go focado por overlay                    TestApprovalReplayCarriesDecisionPostgres PASS
```

| Ambiente de build | Financeiro gzip | Teto | Folga |
| --- | ---: | ---: | ---: |
| Windows, checkout principal | 89.999 B | 90.000 B | 1 B |
| Windows, checkout isolado com dependências reutilizadas | 89.995 B | 90.000 B | 5 B |
| Linux Alpine, Node 22.23.5, `npm ci` limpo | 89.999 B | 90.000 B | 1 B |

Windows principal e Linux geraram `app-NW6QKZ72.js`, com 19.448 B gzip para o fluxo app e CSS compartilhado de 9.035 B gzip. O hash CSP do Select passou nos três builds. Para publicação, conferir o `bundle-report.json` do artefato do corte e publicar o mesmo conjunto de HTML e assets medido. A divisão do chunk fica imediatamente após este corte, pois os três builds passaram, incluindo o Linux limpo. A diferença observada entre checkouts supera a folga de 1 B. Se o artefato do corte ultrapassar 90.000 B, recuperar folga antes de publicar.

## Corte e homologação

Publicar API e web do mesmo topo com `a646d3b`, `d9425c0`, `bba853a`, `622ec8c` e `447e611`. A fatia não introduz migração. A decisão registrada pelo Líder mantém os obsoletos ao fim da lista Pendentes e deixa o cancelamento ou a substituição no servidor para cartão separado.

Em hml, confirmar o artefato servido, a lista e o detalhe com perfis e CNPJs distintos, a ordem efetiva com pedidos reais de teste e o comportamento quando outro usuário decide ou altera o Caixa entre a leitura e o envio. Confirmar bloqueio, tratamento do retorno do servidor, atualização da fila, foco, teclado e CSP no navegador implantado.
