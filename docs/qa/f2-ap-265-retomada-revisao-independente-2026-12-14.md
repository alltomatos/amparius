# F2 fatia 1 — Parecer independente da retomada em Contas a pagar

**Reprovado para publicação.** Revisão do backend e dos contratos locais de QHQ6ucNT/#265 em 14/12/2026, sobre `f938392`, incluindo o teste HTTP ainda não rastreado. Comparei com o parecer de desenho, o ADR 0058 e os contratos de títulos, pagamentos e aprovações. O gate normal passou. As sondas com dados sintéticos em PostgreSQL descartável identificaram desvios nas jornadas de AP-1 e AP-2.

## Achados priorizados

### P1

Nenhum demonstrado.

### P2 · Antes de publicar

1. **O replay ignora a autoria e aceita alteração de método.** Após a gravação inicial, o solicitante recebeu `201` com a mesma baixa no replay. Outro operador autenticado, com escrita e no mesmo CNPJ, recebeu `201` para a mesma chave e o mesmo corpo, com o mesmo ID. O solicitante enviou `card` na mesma chave usada para `pix` e recebeu `201`. O retorno antecipado em `approval_repository.go:1068–1100` passa pela validação de escopo de caixa/conta e compara parcela, valor, aprovação e vínculos. A checagem de `requested_by` vem depois. Não houve nova gravação na sonda de replay. **Aceite** — reaplicar autoria e escopo no replay, inclusive após revogação; mesmo solicitante e mesmo corpo normalizado recebem o mesmo ID; diferença de método, referência, instante explicitamente informado ou vínculo recebe `409 IDEMPOTENCY_CONFLICT`. Preservar replay legítimo com `paid_at` omitido e após fechamento do caixa. [Retomada](../../internal/modules/finance/approval_repository.go#L1066) · [Contrato](../contracts/finance-titles-payments-v1.md)
2. **Consumo único confirmado; código concorrente diverge do contrato.** Mantive o lock da parcela até duas transações da aplicação aguardarem a mesma parcela e o liberei. Com duas chaves do solicitante e a mesma aprovação, houve uma baixa gravada. O perdedor recebeu `409 FINANCE_CONFLICT`, embora o contrato prometa `APPROVAL_ALREADY_USED`. A verificação de consumo ocorre antes da transação que trava a parcela, e a segunda pode detectar saldo zerado antes de tentar o INSERT. A restrição única continua efetiva. **Aceite** — verificar consumo dentro da mesma seção crítica usada para gravar, preservando a precedência do replay legítimo. Duas chaves para a mesma aprovação devem gerar `201 + 409 APPROVAL_ALREADY_USED` com uma linha. Duas requisições com a mesma chave e o mesmo corpo devem devolver o mesmo pagamento. [Checagem de consumo](../../internal/modules/finance/approval_repository.go#L1125) · [Saldo sob lock](../../internal/modules/finance/settlement_repository.go#L442) · [Chave única](../../migrations/0060_finance_payment_threshold_approval.sql#L170)
3. **Quitação com desconto aparece como paga e com saldo aberto.** A regra do teste entregue é por CNPJ, mas a fixture cria títulos sem `CompanyID`. As duas comparações prévia × histórico passaram sem ativar regra: R$ 2.000,00 pagos, saldo zero. Em uma cópia temporária do teste, informei o CNPJ do título. A composição da prévia e do histórico passou com **R$ 2.060,00** (multa R$ 40,00 e juros R$ 20,00) e **R$ 1.900,00** (desconto R$ 100,00). Neste último caso, o settlement gravou principal residual zero e o detalhe respondeu `status=paid, balance_cents=10000`. O detalhe de títulos e a lista de parcelas calculam saldo a partir do dinheiro pago. **Aceite** — corrigir a fixture e exigir regra aplicada com componentes não nulos nos cenários esperados. Expor e usar o saldo principal coerente em título e parcela, distinguindo valor pago em dinheiro e principal quitado com desconto. Preservar a semântica legada dos campos ou documentar a migração dos consumidores. Cobrir parcial com encargos, quitação com desconto e regressão em Contas a receber/Parcelas. [Fixture](../../internal/modules/finance/production_http_payable_resume_test.go#L204) · [Saldo de parcelas](../../internal/modules/finance/repository.go#L916) · [Saldo do título](../../internal/modules/finance/repository.go#L969)

### P3 · Aderência ao contrato e cobertura

- **`consumed` também sai em aprovações de Caixa.** O contrato exclui `cash_close`/`cash_batch`; o serializador compartilhado inclui o campo incondicionalmente. O predicado de lista e detalhe inclui o tenant e a leitura de `payment_release` preserva `status=approved` após consumo. Restringir a emissão ao tipo previsto e provar lista, detalhe e decisão, inclusive os dois tipos de Caixa. [Serializador](../../internal/modules/finance/approval_http.go#L249) · [Contrato de aprovações](../contracts/finance-approvals-v1.md)
- **UUID zero desliga o filtro.** `GET /approvals?subject_id=00000000-0000-0000-0000-000000000000` devolveu três pedidos no escopo do usuário. O parâmetro explícito deve retornar erro de validação ou zero resultados, conforme o contrato congelado. Preservar a listagem ampla quando o parâmetro estiver ausente. Alinhar também a precedência documentada de pedido inexistente, pendente e de autor diferente às respostas reais. `subject_id` malformado retornou `400` no teste entregue. [Filtro HTTP](../../internal/modules/finance/approval_http.go#L224) · [Filtro SQL](../../internal/modules/finance/approval_repository.go#L878)
- **Manutenção do teste.** `gofmt -l` apontou o teste novo. Após aplicar formatação, exigir que as regressões de autoria, corpo divergente, concorrência e desconto expliquem a falha de cada condição. Os casos atuais executam `kind` combinado com `subject_id`, além da transição de `consumed` em lista.

## Saída dos gates locais

PostgreSQL 16.16 em container descartável, migrations Goose até 0075. O usuário de aplicação foi `amparius_app`, com `rolsuper=false`, `rolbypassrls=false` e `row_security_active=true` para `finance.payment` e `finance.approval`. O container criado nesta revisão foi encerrado ao final.

```text
goose: successfully migrated database to version: 75
amparius_app|f|f|t|t
go build ./...
build exit=0
go vet ./...
vet exit=0
go test -count=1 -p 1 -v ./internal/modules/finance/...
--- PASS: TestApprovalDecisionScopeHTTP (0.58s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.22s)
--- PASS: TestFinanceScopeTitleInstallmentNotFoundEquivalencePostgres (0.64s)
--- PASS: TestPaymentApprovalRequestScopeHTTPPostgres (0.61s)
--- PASS: TestFinancePaymentsHTTP_PayableApprovalGate (1.56s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (1.68s)
--- PASS: TestFinanceScopeRepositoryPostgres (1.02s)
--- PASS: TestPreviewInstallmentSettlementPostgres (0.82s)
--- PASS: TestPreviewInstallmentSettlementHTTP (0.60s)
--- SKIP: TestCashSessionLatencyMeasure (AMPA_MEASURE_CASH não definido)
PASS
ok   github.com/alltomatos/amparius/internal/modules/finance  40.523s
test exit=0
node scripts/help/build.mjs --check
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

Sondas independentes executadas com `go test -overlay=<arquivo> -count=1 -v ./internal/modules/finance -run '^TestFinancePaymentsHTTP_PayableResumeApproval$'`, reutilizando a fixture HTTP e sem alterar arquivos do backend.

```text
original=201 other=201 sameID=true changed_method=201 code=<nil>
nil_filter status=200 rows=3
waiters=2 results={status:201 code:<nil>} {status:409 code:FINANCE_CONFLICT} payments=1
probe exit=1
```

Reexecução apenas dos dois casos de composição, corrigindo o CNPJ na fixture temporária:

```text
review_composition total=206000 penalty=4000 interest=2000 discount=0 rule_present=true
review_summary status=200 title_status=paid paid=206000 balance=0 settlement_principal_after=0
review_composition total=190000 penalty=0 interest=0 discount=10000 rule_present=true
review_summary status=200 title_status=paid paid=190000 balance=10000 settlement_principal_after=0
ok   github.com/alltomatos/amparius/internal/modules/finance  1.695s
```

## Tela e homologação pendentes

- **Frontend** — passar os filtros novos pelo client e buscar pedidos por parcela após recarga, em outro navegador e sem `sessionStorage`. Mostrar “Retomar baixa” apenas ao solicitante autorizado com pedido concedido e disponível. Preservar parcela/valor, solicitar os dados da baixa, atualizar a prévia quando mudar a data e tratar autorização, conflito de saldo e consumo concorrente. Atualizar cabeçalho, parcelas e histórico após a baixa ou conflito. Mostrar decisão e consumo como estados distintos. Retestar AR/Parcelas, teclado e retorno de foco.
- **HML** — depois do reteste dos P2, provar com dados sintéticos no navegador o circuito solicitante → aprovador distinto → retomada pelo solicitante, recarga e segunda aba, sendo uma aba read-only ou fora do CNPJ autorizado em cenários próprios. Conferir o vínculo ao caixa, conflito concorrente, valores de prévia/saldo/histórico, ajuda e regressão de AR. Nenhuma prova de navegador ou publicação foi executada nesta revisão.
