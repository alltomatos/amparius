# Parecer frontend da #284 — estorno auditado de baixa

**Reprovado para avanço da entrega web a HML.** Revisão em 14/12/2026 da árvore local sobre `64de790`. **EST-UI-01 parcial:** faltam saldo e situação resultantes na confirmação, e o estorno bem-sucedido deixa consultas de Parcelas e Caixa válidas no cache com dados anteriores. **EST-UI-02 parcial:** rota e ajuda contextual verificadas localmente, com entregáveis documentais ainda pendentes. A decisão sobre baixas legadas no histórico não bloqueia esta fatia. [Mapa F2](../plans/financeiro-f2-mapa-2026-12-14.md) · [ADR 0066](../adr/0066-estorno-auditado-baixa-financeiro.md) · [Contrato financeiro](../contracts/finance-titles-payments-v1.md)

## Bloqueantes

| Prioridade | Evidência e impacto | Critério de aceite |
| --- | --- | --- |
| **P2 — EST-UI-01: impacto da confirmação** | O diálogo exibe o valor da baixa e a parcela de principal a restaurar. Na sonda, esses foram os únicos rótulos da prévia e não houve leitura de título ou parcela. O texto explica que haverá recálculo, sem situar o operador sobre saldo e situação resultantes, exigidos pelo mapa. [Diálogo](../../web/staging/app/src/modules/financeiro/PaymentReversalDialog.jsx#L20) · [Critério](../plans/financeiro-f2-mapa-2026-12-14.md#L77) | Exibir antes do envio saldo e situação resultantes com base no saldo efetivo e nos componentes da baixa, preservando a autoridade do servidor. Cobrir baixa integral, parcial e quitação com desconto. Tratar a ausência ou falha dos dados necessários sem apresentar números presumidos. |
| **P2 — EST-UI-01: consultas de Parcelas e Caixa continuam com dados anteriores** | Após o 201, a sonda com `tenantId=tenant` e `companyId=a` observou invalidação do detalhe do título e da listagem AP/AR. A consulta da listagem geral de Parcelas usa empresa ativa na terceira posição da chave e permaneceu válida. A consulta de reconciliação do Caixa da baixa também permaneceu válida. Com o cache fresco por 30 s, reabrir essas telas pode apresentar status antigo do título e esperado antigo de caixa aberto. [Atualização](../../web/staging/app/src/modules/financeiro/PaymentDetail.jsx#L58) · [Parcelas](../../web/staging/app/src/modules/financeiro/ParcelasPanel.js#L24) · [Reconciliação](../../web/staging/app/src/modules/financeiro/CashSessionDetail.jsx#L62) · [Cache](../../web/staging/app/src/tenant/query.js#L24) | Atualizar ou invalidar as consultas afetadas mediante as chaves reais. Cobrir empresa ativa diferente do tenant, uma baixa vinculada a caixa aberto, troca de abas sem reload e preservação do snapshot de caixa fechado. |
| **P2 — EST-UI-02: artefatos explícitos incompletos** | O guia de Pagamentos, o guia do diálogo e o catálogo de ajuda foram entregues. Os guias de Parcelas, AP, AR e administração de acessos ainda carecem da atualização para estorno. A busca nos contratos e no DER encontrou a trilha na outbox e o POST no contrato financeiro. A compensação no contrato de Caixa e a tabela nova no DER não constam. [Critério](../plans/financeiro-f2-mapa-2026-12-14.md#L78) · [Contrato de Caixa](../contracts/finance-cash-sessions-v2.md) · [DER](../data/DER.md) | Concluir o conjunto documental do critério. Registrar o efeito líquido no caixa aberto e o snapshot de caixa fechado, a tabela de estorno e a permissão dedicada. Atualizar os guias afetados e repetir o gate de ajuda. A parte de contrato de Caixa e DER depende do Líder e de Documentação. |

## Verificações e ressalvas

- **Permissão e envio.** A ação fica oculta com `finance:write` isolada. O diálogo exige motivo do domínio e aplica o limite de 500 runas. Os testes comprovam bloqueio offline e de envio duplicado, preservação de corpo e chave após 503 e falha de transporte, e rotação da chave ao editar. O cliente envia o POST autenticado com `Idempotency-Key` e valida a identidade do recibo. Passaram as mensagens de 400, 401, 403, 404, 409 e 503, incluindo os três conflitos específicos do estorno. Códigos conhecidos usam tradução e mensagem genérica de fallback. Os testes do diálogo simulam a API. [Teste do painel](../../web/staging/app/tests/payments-panel.test.jsx#L108) · [Cliente HTTP](../../web/staging/client-api.js#L507)
- **Selo, atualização e legado.** A baixa original com settlement permanece no histórico com selo, motivo e data em `America/Sao_Paulo`. A sonda confirmou selo e foco no detalhe após o 201, sem reload. O teste do histórico comprova preservação da linha. Por decisão do Líder, baixa legada sem settlement continua visível em Pagamentos e fora do histórico do título. **Ressalva P3:** registrar essa limitação explicitamente nos guias de Estorno e Parcelas, com Pagamentos como caminho de consulta. [Histórico](../../web/staging/app/src/modules/financeiro/TitleDetail.jsx#L282) · [Selo](../../web/staging/app/src/modules/financeiro/ReversalMark.jsx) · [Teste do histórico](../../web/staging/app/tests/title-detail.test.jsx#L442)
- **Acessibilidade, idioma e ajuda.** Foco inicial no motivo e foco após sucesso comprovados em jsdom. O teste entregue cobre Escape e restauração ao botão enquanto ele existe. A ajuda registra `erp.finance.payments.reversal` no botão, no manifesto de telas e no catálogo. A integração de F1 e clique reaproveita o mecanismo de ajuda. O fallback pt-BR em es-419 passou, conforme a decisão vigente de tradução. Tabulação completa, F1, carregamento dos diálogos lazy e CSP em navegador real ainda precisam de reteste independente em HML. A prévia em navegador consta como relato do Engenheiro. [Registro](../../web/staging/app/src/screens.js#L10) · [Guia](../userguide/erp-financeiro-estorno-baixa.md)
- **Regressão e borda.** A suíte atual passou para Pagamentos/#269, detalhe de Parcelas e jornadas existentes de Caixa, inclusive fechamento com aprovação. O build manteve Financeiro abaixo do teto e conferiu o hash do Select. A allowlist validou o POST e métodos ou caminhos vedados. A autorização HTTP real em HML com e sem sessão/permissão e a ausência de nota nos logs publicados permanecem sem prova nesta rodada. [Caddy](../../deploy/staging/Caddyfile#L192)

## Gates locais e saídas

Comandos em `web/staging/app`: `npm test`, `npm run build`, `npm run help:check`, `node --test ../client-api.test.mjs`, `npm ls react react-dom` e `node --test ../../control-plane/tests/caddy-finance-allowlist.test.mjs`. `npm ls` retornou árvore vazia para React e React DOM. `git diff --check` não apontou erros de whitespace e emitiu avisos de normalização CRLF/LF.

```text
npm test exit=0
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  36 passed (36)
      Tests  404 passed (404)
   Duration  53.32s (environment 35%, tests 31%, import 13%, transform 13%, setup 7%)
npm run build exit=0
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              19.4     30.0     10.6
home-app         40.8     41.0      0.2
ativacao         32.2     33.0      0.8
ajuda             4.2      6.0      1.8
financeiro       75.1     90.0     14.9
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-ZKY7GOJC.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
HELP_OK: 37 páginas, índice 4746 bytes gzip, desktop validado pelo manifesto.
help exit=0
client-api test exit=0
1..67
# tests 67
# suites 0
# pass 67
# fail 0
allowlist exit=0
1..42
# tests 42
# suites 0
# pass 42
# fail 0
```

## Sonda independente

Executei `npx --no-install vitest run --silent=false tests/payments-284-review-probe.test.jsx` com fixture temporária, cliente HTTP simulado, pagamento com principal pago e desconto, e cache sem observadores para as chaves afetadas. O teste temporário foi removido após a execução. O PASS significa coleta da evidência. A linha do selo registra apenas o detalhe, pois a consulta de lista fica desabilitada durante a abertura direta do detalhe.

```text
foco inicial=motivo; ajuda=erp.finance.payments.reversal
previa rotulos=["Valor","Principal a restaurar"]
GET titulo=0 GET parcelas=0
consultas invalidadas apos 201={"parcelas":false,"apAr":true,"titulo":true,"caixa":false}
lista e detalhe com selo=1; foco apos 201=Detalhe do pagamento
 Test Files  1 passed (1)
      Tests  1 passed (1)
sonda UI exit=0
```
