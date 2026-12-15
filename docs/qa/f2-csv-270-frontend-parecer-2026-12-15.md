# Parecer da #270 — frontend da exportação CSV

**Reprovado para integração e publicação em HML.** O download aguardou o corpo completo e as sondas de falha passaram. O critério CSV-03 continua parcial: a interface omite a data-base e o escopo, e o guia não descreve as colunas do CSV. Revisão de 15/12/2026 no working tree sobre `d92824a`. [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md#f2-4--eqerordx-exportação-csv-de-pagamentos-com-escopo) · [Parecer do backend](f2-csv-270-backend-parecer-r4-2026-12-15.md)

## Bloqueantes

1. **P2 · CSV-03 · Data-base e escopo invisíveis na tela.** O cliente HTTP lê `X-Export-Generated-At` e retorna `generatedAt`, mas o componente consome apenas `blob` e `filename`. Na sonda, o único retorno de sucesso foi “CSV recebido. Confira o download no navegador.” Quem exporta um conjunto filtrado não vê na tela a data-base nem o recorte efetivo da operação. **Aceite:** exibir a data-base civil da geração em São Paulo e o recorte dos filtros aplicados à requisição, incluindo a empresa selecionada ou o escopo financeiro autorizado quando o filtro estiver vazio. Cobrir geração próxima da meia-noite UTC e alterações no formulário durante um download, sem atribuir escopo global por inferência. [Cliente HTTP](../../web/staging/client-api.js#L508) · [Componente](../../web/staging/app/src/modules/financeiro/PaymentExport.jsx#L19)
2. **P2 · CSV-03 · Guia incompleto e impreciso na auditoria.** O guia v5 explica filtros, escopo, BOM e separador, mas a tabela existente cobre a tela e o detalhe. Faltam as colunas ou grupos de colunas da exportação, a diferença entre as unidades exibidas na tela e os centavos do CSV, e a referência ao formato de datas do arquivo. A frase “A leitura de pagamentos (GET) não grava [...] auditoria” fica ambígua após a inclusão de outro GET que registra `finance.payments.exported`. O guia também orienta descartar um arquivo parcial, enquanto o fluxo atual só aciona o download após receber o corpo. **Aceite:** documentar os grupos das 39 colunas (identificação, contraparte/referência, pagamento/composição e estorno), centavos inteiros, datas/instantes e nome datado conforme contrato. Explicitar a auditoria da exportação, o recorte e como repetir após falha, com novo gate da ajuda. [Guia Pagamentos](../userguide/erp-financeiro-pagamentos.md#ações) · [Contrato CSV](../contracts/finance-titles-payments-v1.md#get-v1financepaymentsexportcsv)

## Verificações e ressalvas

- **Transporte e acesso.** A sonda integrou `PaymentsPanel`, o cliente autenticado e um servidor HTTP local com socket interrompido após envio de uma linha CSV. O 200 truncado exibiu alerta sem criar URL Blob nem acionar o link. O 503 anterior ao corpo exibiu alerta específico e também não acionou o link. O 401 chamou o encerramento da sessão vigente. Houve paridade de datas civis inclusivas, método, direção e empresa com os filtros aplicados à lista, sem `limit` ou `cursor`. O token apareceu apenas em `Authorization`. Os testes do cliente cobrem a leitura privada com `no-store` e recusa de redirecionamento. [Lista e permissão](../../web/staging/app/src/modules/financeiro/PaymentsPanel.jsx#L27) · [Transporte](../../web/staging/client-api.js#L130)
- **Operação e teclado.** O botão manteve o foco, bloqueou a segunda tentativa imediata por Enter, não enviou requisição offline e desapareceu sem `finance:read`. O 429 preservou o aviso global com `Retry-After` de 7 segundos, apesar do alerta local genérico. A ação original fica disponível para a nova tentativa. O mapa também pede um botão de tentar de novo. **Aceite da ressalva P3:** tornar a nova tentativa identificável a partir dos estados de erro e manter um tratamento específico do limite sem mensagens conflitantes com a faixa global. [Exportação](../../web/staging/app/src/modules/financeiro/PaymentExport.jsx#L19) · [Faixa de limite](../../web/staging/app/src/app.js#L44)
- **Corpo vazio e CSV sem linhas.** Corpo de zero bytes foi recusado e um CSV válido só com cabeçalho foi entregue. Esta revisão usou a regra explícita do contrato e do guia para distinguir um corpo vazio de uma exportação válida sem resultados. [Contrato CSV](../contracts/finance-titles-payments-v1.md#get-v1financepaymentsexportcsv)
- **P3 · Arquivos grandes.** O frontend espera `response.blob()` antes de criar a URL e mantém essa URL até a revogação após o clique. No cenário sintético, o Blob de 8.429.585 bytes só foi entregue no fim. O código não aplica teto próprio, prévia de volume ou aviso sobre tamanho. Em clientes com menos recursos, a memória/armazenamento temporário necessário depende do navegador e do conjunto exportado. A sonda não mediu pico de memória nem definiu limite operacional. **Aceite da ressalva:** medir um volume representativo no dispositivo-alvo e, se necessário, orientar a reduzir o período ou limitar o volume mantendo a regra de só oferecer download após recebimento íntegro. [Leitura do Blob](../../web/staging/client-api.js#L521)
- **CSP e ajuda.** A sonda encontrou zero elementos `[style]` ou `<style>` no painel durante a exportação e confirmou que o link temporário não recebe atributo `style`. A configuração de `/app` mantém `style-src` com origem própria e hash do Select. O registro da ajuda da tela permanece ligado ao guia Pagamentos v5 e o índice de ajuda foi incrementado para 47. [CSP de staging](../../deploy/staging/Caddyfile#L247) · [Registro de ajuda](../design/help-coverage.json#L186) · [Índice](../userguide/index-version.txt)

**NEEDS EVIDENCE · Líder Amparius.** Depois das correções, validar o download e o console CSP em navegador real no HML, pelo Caddy publicado, incluindo 503 antes do corpo, interrupção após o início do CSV, troca de empresa e exportação de volume realista. A sonda usou DOM em jsdom com tráfego HTTP real em loopback e um clique interceptado, sem arquivo gravado em disco.

## Comandos e saídas literais

`npx --no-install vitest run tests/zz-csv270-frontend-probe.test.jsx --maxWorkers=1 --reporter=verbose --disableConsoleIntercept` em `web/staging/app`. Sonda temporária removida. O teste registra lacunas observadas separadamente das asserções de transporte.

```text
stream=interrompido download=0 filtro=igual-lista cursor=false limit=false bearer=so-header duplo-enter=1 foco=botao
http503=mensagem-especifica download=0
http429=alerta-local-generico aviso-global=7s
corpo=0B download=0 so-cabecalho=download
blob_grande_bytes=8429585 download_antes_do_fim=0 total_downloads=2
retorno_exibido="CSV recebido. Confira o download no navegador." data_base_visivel=false escopo_visivel=false inline_style=0
offline=sem-requisicao sem-finance-read=sem-botao inline-style=0
http401=encerra-sessao-vigente
 ✓ tests/zz-csv270-frontend-probe.test.jsx > CSV270 independent HTTP download, session and DOM probe 617ms

 Test Files  1 passed (1)
      Tests  1 passed (1)
```

`npm test -- --maxWorkers=2`, `npm run build` e `npm run help:check` em `web/staging/app` (trechos).

```text
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  36 passed (36)
      Tests  421 passed (421)
   Duration  148.19s (tests 35%, environment 33%, import 16%, setup 8%, transform 8%)
app test exit=0

=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              19.4     30.0     10.6
home-app         40.8     41.0      0.2
ativacao         32.2     33.0      0.8
ajuda             4.2      6.0      1.8
financeiro       76.3     90.0     13.7
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-KQWUFOJ3.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
build exit=0
HELP_OK: 37 páginas, índice 4794 bytes gzip, desktop validado pelo manifesto.
help exit=0
```

`node --test web/staging/client-api.test.mjs`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs`, `npm ls react react-dom --prefix web/staging/app` e `git diff --check` (trechos). A busca por React e React DOM retornou árvore vazia.

```text
# tests 68
# suites 0
# pass 68
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 584.8671
client-api exit=0
# tests 50
# suites 0
# pass 50
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 267.5893
allowlist exit=0
└── (empty)
runtime tree exit=1
diff exit=0
```
