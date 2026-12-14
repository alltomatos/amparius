# F2 fatia 1 (#265) — Parecer do frontend de Contas a pagar

**Reprovado para o corte em hml.** A retomada permite confirmar após mudar a data sem mostrar a composição oficial correspondente. O parecer favorável do backend permanece válido. Revisão em 14/12/2026 das alterações locais da web sobre `f938392`. [Reteste do backend](f2-ap-265-retomada-quinto-reteste-2026-12-14.md) · [Reteste que registra a exigência da prévia](f2-ap-265-retomada-reteste-2026-12-14.md#tela-e-homologação-pendentes)

## Achados

- **P1.** Nenhum demonstrado.
- **P2 · A retomada ignora a prévia ao editar a data.** A tela deixa `previewTitleId` indefinido quando carrega uma aprovação para retomar. Na sonda local, editei a data e observei zero consultas de prévia, o botão ativo e envio do POST com a nova data. O backend recalcula e continua responsável por barrar saldo, valor e escopo incompatíveis. A confirmação em tela precisa mostrar a composição oficial antes do POST, porque a data pode alterar encargos, desconto e a parte que abate o principal mesmo quando o valor aprovado permanece fixo. **Aceite** — consultar a prévia com a parcela, o valor fixado e a data escolhida, invalidar o resultado anterior ao editar, desabilitar confirmação até receber a composição válida e respeitar erro de saldo/escopo. Manter a data omitida no POST por padrão e repetir corpo e chave originais após resposta inconclusiva. O controle local confirmou prévia na baixa inicial de AP e em AR. [Detalhe do título](../../web/staging/app/src/modules/financeiro/TitleDetail.jsx#L300) · [Diálogo de baixa](../../web/staging/app/src/modules/financeiro/SettlementDialog.jsx#L28) · [Contrato](../contracts/finance-titles-payments-v1.md#-get-v1financetitlesidinstallmentsinstallmentidsettlement-preview)
- **P3 · Erro de uma parcela esconde a aprovação carregada de outra.** A tela dispara uma consulta por parcela em `Promise.all`. Com duas parcelas, uma consulta com aprovação válida e a outra com `503`, a sonda mostrou erro genérico e a opção de retomar da primeira desapareceu. O botão de retry refaz o grupo inteiro. Tratar falhas por parcela ou oferecer uma leitura agrupada controlada pelo servidor. Preservar o tratamento global de expiração e nunca exibir dados da parcela cuja autorização foi recusada. Medir requisições e latência com título de muitas parcelas em hml. [Consulta agrupada no cliente](../../web/staging/app/src/modules/financeiro/TitleDetail.jsx#L101)
- **P3 · Mensagem de escopo e guias.** O tratamento geral de `403` mostra falta de permissão para baixar, inclusive se a API rejeitar a coerência de CNPJ do Caixa. Exibir `FINANCE_SCOPE_DENIED` com a ação de conferir o vínculo ao Caixa e a empresa. O guia de Aprovações descreve a repetição por quem tem escrita; atualizar para indicar o solicitante, o valor fixado, a data opcional e a indicação de consumida. [Tratamento de erro](../../web/staging/app/src/modules/financeiro/SettlementDialog.jsx#L122) · [Guia de Aprovações](../userguide/erp-financeiro-aprovacoes.md)

## Verificações positivas

- A aprovação vem do servidor com os filtros `kind=payment_release` e `subject_id`. A interface associa o pedido ao ID da parcela e separa decisão de consumo. `Retomar baixa` exige escrita, conexão, título ativo, saldo, decisão aprovada, pedido ainda disponível e usuário solicitante. Os testes cobriram outro usuário, leitura sem escrita, aprovação pendente e consumida.
- O diálogo mantém parcela e valor aprovados, omite a data por padrão e aceita forma e referência. Após `503` no POST, o teste confirmou corpo e chave iguais no retry dentro do mesmo diálogo. A suíte cobriu as mensagens `APPROVAL_REQUESTER_MISMATCH`, `APPROVAL_ALREADY_USED`, `IDEMPOTENCY_CONFLICT` e `FINANCE_CONFLICT` e a atualização de histórico e aprovação após sucesso. A validação efetiva de escopo, saldo e vínculo de Caixa continua no backend.
- A prévia da baixa inicial em AP passou em sonda própria. Em AR, a prévia também passou e a consulta de aprovações de AP ficou inativa. Esses ensaios usam respostas simuladas e não comprovam navegação real.

## Saídas literais

`npm test` foi executado com `VITEST_MAX_WORKERS=2`. Em seguida rodei `npm run build` e `npm run help:check` no app.

```text
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  35 passed (35)
      Tests  380 passed (380)
   Duration  157.21s (environment 34%, tests 31%, import 18%, transform 9%, setup 8%)
npm test exit=0
financeiro       84.9     90.0      5.1
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-6G6KOQAW.js / app-0d50386027cf.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
npm run build exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

Sondas independentes com `npm run test:ui -- tests/f2-ap265-review.probe.test.jsx --maxWorkers=1`, usando uma fixture temporária removida ao término.

```text
Retomada após editar data: consultas de prévia 0 confirmar habilitado true tentativas POST 1 data 2026-12-20T17:15:00.000Z
AP duas parcelas: consultas 2 retomada da consulta 200 disponível false
Number of calls: 0
AssertionError: expected false to be true // Object.is equality
 Test Files  1 failed (1)
      Tests  2 failed | 2 passed (4)
probes exit=1
```

## Homologação em navegador

Após o reteste do P2, publicar versões compatíveis da API e web, incluindo o `client-api.js` servido na raiz. Em hml, provar uma aprovação originada por um operador, decidida por outro e retomada pelo primeiro em nova aba ou após recarga. Cobrir perfil sem escrita, troca de CNPJ, saldo alterado, quitação com atraso/desconto, data omitida ou editada e vínculo a Caixa de empresa compatível ou incompatível. Testar dois envios concorrentes, perda da resposta com retry no mesmo formulário e atualização de saldo, histórico e consumo. Conferir o link de ida e volta para Aprovações, clique e F1, teclado/foco e a jornada de AR.

O parecer é a única alteração desta revisão. Sem commit, publicação ou teste de navegador.
