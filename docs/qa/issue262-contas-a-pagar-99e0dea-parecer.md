# Parecer da #262 — guia e ajuda em Contas a pagar

**11/12/2026 · `99e0dea` sobre `1278a99`**

**Merge bloqueado.** O guia tem divergências com o contrato e a tela ainda precisa renderizar o acionador de ajuda. **Publicação em hml pendente** das correções e do smoke. O registro `erp.finance.payables` e o catálogo v23 passaram.

## Achados

| Prioridade | Evidência | Aceite da correção |
| --- | --- | --- |
| P2 · Documentação | O guia novo, linhas 52–55, afirma que a API devolve a referência da contraparte e exclui o nome. `titleResponse` inclui `party_name` opcional, `ListTitlePage` chama `resolvePartyNames` e a API configura o resolvedor. A tabela usa o nome quando vem e mostra “Contraparte não resolvida” na ausência. | Descrever o campo opcional e a mensagem de ausência. |
| P2 · Documentação | A tabela de erros do guia, linhas 102–103, associa título fora do escopo a `FINANCE_SCOPE_DENIED` e “Você não tem permissão para ver este título”. `GetTitleByID` chama `requireTitleScope`, que usa a regra de visibilidade. O 404 `FINANCE_REFERENCE_NOT_FOUND` entra no ramo “Título não encontrado” do detalhe tanto para título invisível quanto para ausente. | Documentar o 404 para os dois casos e reservar a mensagem de permissão para o 403 efetivo. |
| P2 · Documentação | O guia diz que cada bloco do detalhe carrega por conta própria. Em Contas a pagar, parcelas e histórico aguardam o título e a direção `payable`. No guia geral atualizado, o enunciado de que toda aba visitada permanece montada não vale para Aprovações, que desmonta ao sair e descarta o motivo digitado. | Especificar a dependência de carregamento e a exceção de Aprovações. |
| P2 · Frontend | O único diff do client é a linha no registro `screens.js`. `PayablePanel` e o shell da rota autorizada não renderizam `HelpButton`. O manipulador de clique precisa de `data-help` e F1 procura um acionador visível. A sonda do app real em jsdom confirmou a ausência do acionador na lista e no detalhe antes de inserir um botão sintético para testar o restante do caminho. | Exibir acionador acessível na lista e no detalhe. Validar botão e F1 abrindo o guia certo. |

A conferência de código confirmou os demais comportamentos pedidos. A lista solicita `payable`. “Todas as situações” omite o filtro. Datas civis seguem sem deslocamento e intervalo invertido impede a consulta. Mudança de filtro e de CNPJ reinicia a lista. O retorno do detalhe preserva filtros, página e cursor. Os estados de lista, erro/repetição, vazio e título de outra direção correspondem ao código. Baixa depende de saldo, `finance:write` e conexão. O guia remete ao fluxo de Parcelas para a operação.

## Registro, índice e build

A lista `#/m/financeiro/contas-a-pagar` e o detalhe com `?id=` resolvem pelo `helpScreen` para `erp.finance.payables`. `screens.js` resolve esse ID para `erp-financeiro-contas-a-pagar`, cuja página pt-BR v1 está no catálogo e no pacote estático. O registro de Parcelas continua resolvendo para `erp-financeiro-parcelas`. Com acionador sintético, transporte simulado e adaptação de `showModal` e `close` para jsdom, a sonda abriu o guia gerado por F1 na lista e por clique no detalhe (2/2). A requisição usou o helpId novo. Isso comprova o resolvedor e o conteúdo quando acionados.

A comparação executável com `1278a99` confirmou 30 mapeamentos antigos preservados e todas as 32 páginas antigas ainda referenciáveis. Desconsiderando só a versão global do índice, 31 páginas antigas conservaram o conteúdo e o guia geral do Financeiro avançou para v2. Os hashes das 33 páginas distribuídas conferem com o índice 23, e os IDs relacionados continuam resolvendo.

```text
node scripts/help/build.mjs                       HELP_OK · 33 páginas · 4194 bytes gzip
npm run help:check                               HELP_OK · 33 páginas · 4194 bytes gzip
HELP_BASE_REF=1278a99 + node scripts/help/build.mjs --check
                                                 HELP_OK · exit 0
npm run build                                    Gate de bundle: OK
Financeiro                                       89.302 / 90.000 B gzip · 698 B livres
npm test -- --maxWorkers=2                       Node 70/70 · Vitest 305/306 · exit 1
                                                 timeout de 30 s no T5 de restauração de sessão
Vitest focado em payable-panel e app-boot-restore  6/6 passaram no reteste
Sonda de roteamento e página publicada em jsdom   2/2 · exit 0
```

O diff de `1278a99..99e0dea` não altera a lógica de lista, detalhe, filtros, autorização ou navegação. Alterações do commit são de guias, manifesto, versão do índice e registro da tela.

## NEEDS EVIDENCE · Testador de Homologação

Após as correções, registrar a versão web/API e comprovar índice v23 e guia pt-BR v1 abrindo por botão e F1 na lista e no detalhe, com foco no retorno ao fechar. Confirmar que o guia de Parcelas abre pelo ID próprio e que o guia geral Financeiro continua disponível. Checar a resposta da API de ajuda e a versão da página, pois o pacote estático disponível não cobre uma resposta `404 HELP_NOT_FOUND` da API.
