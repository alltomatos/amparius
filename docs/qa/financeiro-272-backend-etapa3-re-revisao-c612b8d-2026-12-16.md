# Re-revisão do backend da etapa 3 da #272

**Frontend liberado para implementação. HML bloqueada por um P2 residual na validação dos rótulos de categorias.** Revisei o diff `f184e49..c612b8d` contra o parecer anterior, o desenho, a ADR 0067 e o contrato HTTP. As projeções e o rollback estão prontos para a próxima etapa. A pendência do rótulo pode ser resolvida no backend mantendo os campos e códigos de erro previstos para a interface.

## Resultado dos quatro P2

1. **Auditoria e validação · P2 residual.** A trilha preserva os rótulos anterior e novo em `before.label` e `after.label`, deixa o slug fora do detalhe e mantém as duas guardas de privacidade. Os casos anteriores de rótulo numérico, `@` e tamanho acima do limite retornam 400 e preservam as contagens. O Go aceita uma letra Unicode como suficiente para liberar o rótulo. A guarda SQL procura somente letras ASCII ao avaliar os 10–14 dígitos. Com o rótulo sintético `Á 202620272028`, o PostgreSQL 16.16 rejeitou o detalhe com `P0001`. POST e PATCH devolveram `409 FINANCE_CONFLICT` em vez de erro de validação. Categorias, auditorias e versão ficaram intactas. **O aceite exige** alinhar a validação do POST e do PATCH com a política mais restritiva das duas guardas, mantendo ambas ativas. A regressão HTTP deve cobrir esse rótulo com `400 VALIDATION_ERROR`, zero novas trilhas, zero inserções e versão do cadastro existente preservada após PATCH rejeitado. Manter um controle positivo com rótulo acentuado válido e atualizar a descrição da política no contrato e na ADR. [Validação e trilha Go](../../internal/modules/finance/category.go#L260) · [Guarda SQL](../../migrations/0025_outbox_payload_guard.sql#L93) · [Contrato](../contracts/finance-titles-payments-v1.md#L198) · [Política na ADR](../adr/0067-categorias-gerenciais-titulos.md#L537)
2. **PATCH de centro de custo · resolvido.** Resposta e replay usam a mesma projeção categorizada do GET. O teste passou com categoria persistida e com os três campos nulos em título sem categoria. [Repositório](../../internal/modules/finance/repository.go#L669) · [Teste HTTP](../../internal/modules/finance/title_category_integration_test.go#L156)
3. **Contrato web · resolvido.** Títulos retornam `category_status` para exibir a categoria inativa que permanece vinculada. Parcelas retorna `category_id` e `category_name`, inclusive após rename, e preserva nulos nos itens sem categoria. Os testes cobriram as duas ordens da corrida com desativação, título pago/legado, versão concorrente, ausência de efeito financeiro e middleware com escopo A+B e paginação. [Projeção de títulos](../../internal/modules/finance/title_category.go#L23) · [Parcelas](../../internal/modules/finance/installment_list.go#L192) · [Contrato](../contracts/finance-titles-payments-v1.md#L153)
4. **Down da 0079 · resolvido.** O ciclo `78 → 80 → 79 → 78 → 80` preservou na 78 as cinco colunas atualizáveis por `amparius_app`. A ADR prevê voltar o binário com schema aditivo e usar backup restaurado em banco isolado para tratar eventual reversão de dados. A verificação do rollback em HML integra a publicação pelo CI/CD. [Migration](../../migrations/0079_finance_category.sql#L666) · [Procedimento](../adr/0067-categorias-gerenciais-titulos.md#L644)

## Documentação e cobertura

- As erratas N-2 a N-6 agora esclarecem unicidade no replay, 403/404, onde o motivo é validado, colisão de slug e cascade também para categorias customizadas. O teste de reseed passou com o conflito de nome sintético, preservando o cadastro customizado. O SQL registra um NOTICE com os códigos canônicos ausentes. [ADR](../adr/0067-categorias-gerenciais-titulos.md#L748) · [Seed](../../migrations/0079_finance_category.sql#L225)
- Os contadores da ADR §11 são inicializados no repositório usado pela API e incrementados após commit. O teste passou com a exportação Prometheus de rename, desativação e reclassificação. A lista de 100 títulos em fixture com 10.000 títulos adicionais, 50% classificados, teve média de **11,58 ms** em dez chamadas locais. O tempo mede o handler com PostgreSQL local. [Ligação na API](../../cmd/api/main.go#L204) · [Métricas e volume](../../internal/modules/finance/title_category_integration_test.go#L257)
- **P3 de produto, sem bloqueio desta fatia.** O código produz o evento do Funeral sem categoria e só lê ciclos de plano persistidos. O teste do evento e a fixture de ciclo faturado passaram. A evidência ponta a ponta fica para a implementação do consumidor e do gerador de cobrança. Nessa entrega, o aceite deve conferir `category_id = null` no título persistido pelos dois fluxos. [Produtor Funeral](../../internal/modules/funeral/repository.go#L277) · [Leitura de ciclos](../../internal/modules/finance/cash_flow.go#L182) · [Ressalva na ADR](../adr/0067-categorias-gerenciais-titulos.md#L783)
- **NEEDS EVIDENCE ao Líder, para publicação.** O CI/CD deve conferir o papel aplicador e o dono das duas funções de onboarding no ambiente alvo, além de identificar o backup anterior e registrar o smoke. A revisão verificou os papéis no banco descartável. HML ficou fora desta rodada.

## Gate local

Checkout `c612b8d`. PostgreSQL 16.16 descartável, porta dinâmica de loopback, roles de aplicação sem SUPERUSER/BYPASSRLS. Saídas relevantes da reexecução:

```text
gofmt -l <Go de f184e49..c612b8d>              [sem saída, exit 0]
git diff --check f184e49..c612b8d              [sem saída, exit 0]
go build ./... exit 0
go vet ./... exit 0
npm --prefix web/staging/app run help:check
HELP_OK: 37 páginas, índice 4827 bytes gzip, desktop validado pelo manifesto.

78 before: cost_center_id, cost_center_reclass_idempotency_key, status, updated_at, version
78 after: cost_center_id, cost_center_reclass_idempotency_key, status, updated_at, version
goose: successfully migrated database to version: 80

go test -v ./internal/modules/finance ./internal/modules/funeral -p 1 -run 'Test(CategoryCRUDPostgres|TitleCategoryPostgres|OnboardingSeedCategoriesPostgres|FinanceProductionHTTPPostgres|TitleCostCenterReclassify|FuneralContractHTTPIntegrationRLSIdempotencyAndCleanup)' -count=1
--- PASS: TestCategoryCRUDPostgres (0.79s)
--- PASS: TestOnboardingSeedCategoriesPostgres (0.81s)
--- PASS: TestFinanceProductionHTTPPostgres (2.72s)
--- PASS: TestTitleCategoryPostgres (6.60s)
--- PASS: TestTitleCostCenterReclassifyHTTP (0.95s)
--- PASS: TestTitleCostCenterReclassify (0.53s)
ok      github.com/alltomatos/amparius/internal/modules/finance  12.601s
--- PASS: TestFuneralContractHTTPIntegrationRLSIdempotencyAndCleanup (1.08s)
ok      github.com/alltomatos/amparius/internal/modules/funeral  1.296s

go test ./internal/modules/finance ./internal/modules/identity -p 1 -count=1
ok      github.com/alltomatos/amparius/internal/modules/finance   129.864s
ok      github.com/alltomatos/amparius/internal/modules/identity   69.249s

Sonda adicional em TestCategoryCRUDPostgres com Go overlay temporário
Unicode boundary: POST and PATCH each return 409 FINANCE_CONFLICT
Unicode boundary: rejected requests leave category/audit counts and prior label/version unchanged
--- PASS: TestCategoryCRUDPostgres (0.75s)
ok      github.com/alltomatos/amparius/internal/modules/finance  1.025s
```

O contêiner foi removido ao final. O parecer é a única alteração desta revisão no checkout e segue sem commit.
