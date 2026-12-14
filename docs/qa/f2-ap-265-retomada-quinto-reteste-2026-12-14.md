# F2 fatia 1 (#265) — Parecer final do backend

**Aprovado para integração do backend e avanço à homologação. P2 de replay concorrente fechado.** Reteste em 14/12/2026 da árvore local sobre `f938392`, incluindo o teste HTTP ainda não rastreado. O parecer anterior documenta a falha reproduzível quando a data omitida era preenchida entre as duas transações. [Quarto reteste](f2-ap-265-retomada-quarto-reteste-2026-12-14.md)

## Resultado por cenário

- **Retomada concorrente com mesma chave e data omitida.** Retive a primeira chamada após a pré-validação, iniciei a segunda com intervalo de 40 ms e só liberei ambas depois que chegaram ao mesmo ponto. Chegaram a `SettleInstallment` com `paidAt` zero, devolveram `201 + 201` com o mesmo ID e persistiram um único pagamento. As oito rodadas do teste entregue também passaram. A origem da data agora é preservada, e `effectivePaidAt` serve à resolução do teto. [Retomada](../../internal/modules/finance/approval_repository.go#L993) · [Contrato](../contracts/finance-titles-payments-v1.md)
- **Conflitos e consumo único.** Data explícita divergente, método e referência divergentes devolveram `409 IDEMPOTENCY_CONFLICT`. A corrida com dois métodos na mesma chave produziu `201 + 409 IDEMPOTENCY_CONFLICT` e um pagamento. Duas chaves disputando a mesma aprovação produziram `201 + 409 APPROVAL_ALREADY_USED` e um pagamento. Outro operador continuou recebendo `403 APPROVAL_REQUESTER_MISMATCH`.
- **Saldo residual e escopo.** Após quitação com desconto, o saldo exibido permaneceu zero e prévia e nova baixa aprovada responderam `409`, com um pagamento e um settlement antes da prova isolada da rota legada. Título e parcela devolveram R$ 700,00 no legado puro, R$ 500,00 após baixa fora de ordem e R$ 350,00 com duas baixas legadas e dois settlements. A projeção de AR devolveu R$ 350,00 no último caso. Caixa e lote apuraram R$ 70,00 em Pix sob escopo restrito, com um registro histórico cruzado sinalizado. A suíte confirmou isolamento entre tenants com RLS ativa.

Os P3 do parecer anterior continuam em cartão próprio. O gatilho da 0059 e o escritor de desenvolvimento também seguem como dívida separada. A escrita legada em banco descartável ainda gravou sem settlement, e a API produtiva recusou a nova baixa na parcela quitada. A montagem padrão e a montagem dev foram verificadas localmente. O navegador e hml seguem pendentes.

## Saídas literais dos gates e das sondas

PostgreSQL 16.16 descartável, schema 75. A linha do papel de aplicação registra usuário, superusuário, bypass de RLS, login, RLS em payment e RLS em settlement, nessa ordem. A suíte foi executada com `go test -count=1 -p 1 -v ./internal/modules/finance/...`. O medidor de latência segue opt-in.

```text
2026/12/14 16:35:38 goose: successfully migrated database to version: 75
amparius_app|f|f|t|t|t
go build ./... exit=0
go vet ./... exit=0
--- PASS: TestCashFlowProjectionHTTP (0.76s)
--- PASS: TestCashScopeApprovedSettlementReplayPostgres (1.25s)
--- PASS: TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.82s)
--- PASS: TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres (0.82s)
--- SKIP: TestCashSessionLatencyMeasure (0.00s)
--- PASS: TestRepositoryFinanceTenantIsolationAndPaymentBalance (0.75s)
--- PASS: TestFinancePaymentsHTTP_PayableResumeApproval (3.80s)
    --- PASS: TestFinancePaymentsHTTP_PayableResumeApproval/retomada_concorrente_sem_paid_at_com_mesmo_corpo (1.39s)
--- PASS: TestSettleInstallment_FIN03B (0.75s)
PASS
ok 	github.com/alltomatos/amparius/internal/modules/finance	38.833s
go test exit=0
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.
```

Sondas com fixtures sintéticas e `go test -overlay=<arquivo> -count=1 -p 1 -v ./internal/modules/finance`. O overlay da corrida adiciona uma barreira após a pré-validação, sem mudar o cálculo nem as condições de replay. O checkout preservou o código e os testes da entrega.

```text
reteste lote misto: pix conciliacao=7000 pix esperado lote=7000 legado cruzado=1
saldo_leitura=0 previa_status=409 principal_previa=<nil> nova_baixa_status=409 nova_baixa_codigo=FINANCE_CONFLICT pagamentos=1
settlements=1
gravacao_repositorio_legado=true settlements_legados=0
replay=201 sameID=true other=403/APPROVAL_REQUESTER_MISMATCH method=409/IDEMPOTENCY_CONFLICT reference=409/IDEMPOTENCY_CONFLICT date=409 returned_original_date=false
segunda baixa com paid_at anterior title=50000/50000 installment=50000/50000 expected=50000/50000
somente baixa legada title=30000/70000 installment=30000/70000 expected=30000/70000
duas legadas e dois settlements fora de ordem title=65000/35000 installment=65000/35000 expected=65000/35000
projecao_AR_mista=35000
waiters=2 results={status:201 code:<nil>} {status:409 code:APPROVAL_ALREADY_USED} payments=1
prevalidacoes=2 status=201/409 codigos=<nil>/IDEMPOTENCY_CONFLICT metodos_devolvidos=pix/<nil> mesmo_id=false pagamentos=1
paid_at_zero_na_delegacao=true instante=0001-01-01T00:00:00Z
paid_at_zero_na_delegacao=true instante=0001-01-01T00:00:00Z
prevalidacoes=2 status=201/201 codigos=<nil>/<nil> metodos_devolvidos=pix/pix mesmo_id=true pagamentos=1
PASS
ok 	github.com/alltomatos/amparius/internal/modules/finance	6.901s
independent probes exit=0
```

O controle negativo reintroduziu apenas no overlay o preenchimento antecipado de `paid_at` para a corrida com corpo idêntico. A sonda reproduziu o P2. A verificação de montagem foi executada com `go test -count=1 -p 1 -v ./cmd/api -run '^TestFinanceScopeWiringBothHandlerMounts$'`.

```text
paid_at_zero_na_delegacao=false instante=2026-12-14T19:37:28.0854398Z
paid_at_zero_na_delegacao=false instante=2026-12-14T19:37:28.1568274Z
prevalidacoes=2 status=201/409 codigos=<nil>/IDEMPOTENCY_CONFLICT metodos_devolvidos=pix/<nil> mesmo_id=false pagamentos=1
replays concorrentes com corpo igual e data omitida devem devolver o mesmo pagamento
FAIL	github.com/alltomatos/amparius/internal/modules/finance	1.498s
mutation probe exit=1
--- PASS: TestFinanceScopeWiringBothHandlerMounts (1.20s)
PASS
ok 	github.com/alltomatos/amparius/cmd/api	1.462s
wiring exit=0
```

O container descartável foi encerrado. O parecer é a única alteração desta revisão, sem commit.
