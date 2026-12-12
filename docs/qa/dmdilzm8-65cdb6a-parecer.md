# Parecer de revisão — dmDILzM8

12/12/2026 · `65cdb6a` sobre `8fd62b2`.

**Merge e publicação pendentes de correção P2.** O carregamento sob demanda atende ao orçamento. Uma falha no import de Contas a pagar fica sem mensagem de recuperação e compromete a navegação para Caixa.

## P2 — falha de carregamento da aba alcança o restante do Financeiro

Em jsdom, executei o entry compilado `app-5SZ4P44U.js` e simulei indisponibilidade de `PayablePanel-XCQXN42O.js` durante a abertura por URL direta. O controle com o mesmo bundle carregou “Nova conta”. Com o import rejeitado, o erro chegou ao tratador global e nenhum alerta apareceu. Trocar para Caixa alterou a URL e disparou a consulta de sessões, mas o painel permaneceu sem título no DOM. A sonda observou um `NotFoundError` do DOM nessa troca. Revisitar Contas a pagar continuou falhando com uma única tentativa de import. O teste simulou falha de resolução do módulo, sem usar rede.

Em `src/modules/financeiro/index.js:20`–`22` e `:71`–`:75`, `lazy` cacheia a rejeição e `Suspense` fornece o estado de espera. O shell existente trata a rejeição de seu próprio import em `src/ModuleShell.js:32`, mas o import da aba acontece depois. Uma falha transitória de rede ou de entrega do arquivo pode impedir o uso do Caixa na sessão de navegação.

**Aceite da correção.** Simular rejeição no primeiro import de cada aba. Mostrar erro localizado no painel e oferecer recuperação explícita. Confirmar que Caixa e as demais abas continuam operáveis, que a recuperação reabre a rota original com seu `id` e que erros de carregamento deixam de escapar ao tratador global.

## Bundle, contrato e catálogo

Instalação do lockfile com `npm ci --offline --no-audit --no-fund` no Windows, Node 22.22.3. O build instrumentado só exportou o metafile do esbuild. Valores em bytes gzip por fluxo, extraídos de `dist/bundle-report.json`.

| Fluxo | Medido | Teto | Folga |
| --- | ---: | ---: | ---: |
| App | 19.451 | 30.000 | 10.549 |
| Home | 40.857 | 41.000 | 143 |
| Ativação | 32.201 | 33.000 | 799 |
| Ajuda | 4.157 | 6.000 | 1.843 |
| Financeiro | 84.221 | 90.000 | 5.779 |
| CSS | 9.035 | 11.000 | 1.965 |

- Caixa e seus diálogos estão no grafo estático do módulo. Os nove `modulepreload` do HTML cobrem o login. Nenhum dos três chunks de painel é atingido pelo grafo estático do login, da Home ou de Caixa. O grafo do Financeiro só aponta para eles por `dynamic-import`.
- A abertura fria de Aprovações pode acrescentar três arquivos JS (4.983 B gzip). Parcelas ou Contas a pagar podem acrescentar quatro (8.044 e 8.741 B gzip), contando as dependências estáticas compartilhadas ainda ausentes após abrir Caixa. O cache e a ordem de visita reduzem esses totais.
- Gzip local por arquivo com `gzipSync` · entry 5.847 B, módulo Financeiro 12.214 B, Aprovações 3.786 B, Parcelas 517 B e Contas a pagar 1.214 B. Os nomes de artefato e a medição por fluxo coincidem com o relato. Os gzip avulsos são a medição local dos arquivos, sujeita ao compressor.
- `npm run help:check` · `HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.` O catálogo gerado `help-7d66dd871838` coincide com o do pai. O hash do Select é `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`. O diff contém somente seis arquivos de frontend, sem alteração de CSP, contrato, catálogo ou migração.
- **Mutação independente.** Voltar Aprovações a import estático fez o verificador do grafo falhar com `Unexpected eager ApprovalQueue.jsx`, embora o build ainda passasse (88.347 B no Financeiro no ambiente da mutação, contra 84.226 B no candidato com as mesmas dependências compartilhadas). O teto sozinho não detecta a perda desse carregamento sob demanda.

## Comportamento e testes

- Com o bundle compilado em três processos jsdom, cada hash frio com `?id=target` abriu o detalhe correto. Validei os guias pelo botão e pelo F1 após montar cada aba. Fechar restaurou o hash com `id` e o foco. Cada detalhe exibiu o link para sua própria lista.
- Os três ajustes de testes preservam as asserções. O teste de expiração seleciona o texto no elemento de status, evitando confundir a faixa de sessão expirada com o indicador do import. O teste de criação aguarda o botão e comprova que a lista chegou a consultar a API antes de testar a ausência de permissão. O teste de filtros aguarda o seletor antes de mudar seu valor e mantém as verificações de cursor, rota, saldo e troca de CNPJ.
- Quatro sondas independentes passaram em jsdom. Na alternância, Caixa abriu por padrão, o indicador da primeira visita apareceu dentro do painel, Parcelas preservou a página 2, Contas a pagar preservou o filtro de vencimento e Aprovações remontou ao voltar. A alternância imediata, com o cache válido, não repetiu as consultas observadas de títulos ou pedidos.
- O retorno do detalhe em Contas a pagar preserva filtros e cursor. Em Parcelas, a tabela cede lugar ao detalhe e remonta no retorno, como já ocorria no pai. Preservar a página de Parcelas ao voltar do detalhe exigiria ampliar o escopo.

~~~text
npm test -- --maxWorkers=4  (WSL, Node 24.16.0)
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
Node: 70 passaram
Test Files  32 passed (32)
     Tests  329 passed (329)
payable-create.test.jsx (12 tests)

npm run help:check
HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.

npm run build
Gate de bundle: OK
~~~

As primeiras execuções de Vitest registraram timeouts. O gate oficial acima passou em instalação limpa com quatro workers, sem alterar testes ou ampliar seus prazos. As sondas independentes ficaram fora do commit.

## Publicação e homologação

Após correção e reteste, publicar somente o web do mesmo topo aprovado, com o diretório `dist` completo, sem migração. A mudança de desempenho e a recuperação de falha cabem no runbook do corte. Os guias de operação atuais não exigem alteração por causa da divisão do JS.

**NEEDS EVIDENCE em hml.** Após a correção, verificar pelo navegador com cache limpo a ausência de pedidos prematuros dos três painéis, o momento e a latência da primeira visita, os chunks compartilhados e seu reaproveitamento nas visitas seguintes, as URLs diretas com `id`, a ajuda e a ausência de 404 ou de erros de console no cenário normal. Simular indisponibilidade de um chunk em uma sessão de teste e verificar a recuperação e o acesso ao Caixa. Rede real, latência e comportamento durante troca de release permanecem sem prova nesta revisão.
