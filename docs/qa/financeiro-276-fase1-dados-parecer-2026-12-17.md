# Parecer de Dados — #276 · Fase 1

**DEVOLVIDA. Go (fase 2) ainda bloqueado.** A 0084/0085 mantém os fluxos Go atuais exercitados e preserva as tolerâncias de tenant. A função privilegiada nova usa horário para inferir a transação do fechamento e não valida a autoria que recebe. O defeito está na fase 1, que já concede acesso à função. Base `5191286`, com migrations e roteiros da #276 no working tree. [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md) · [Desenho #276](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md) · [Parecer do desenho](financeiro-276-desenho-rerevisao7-2026-12-17.md)

## Achados priorizados

1. **P1 — A escrita de `closed_by` não prova autor nem transação.** O trigger e `set_cash_session_closed_by` tratam `closed_at >= transaction_timestamp()` como prova de que a transação atual fechou a sessão. A comparação só prova ordem de horários. Duas transações concorrentes podem satisfazer essa relação, e `closed_at` é um campo gravável do fechamento. O trigger também admite a primeira atribuição enquanto a sessão permanece aberta. A função `SECURITY DEFINER` já está acessível a `amparius_app` na 0084 e só exige o mesmo tenant de contexto e um UUID de usuário não nulo. Ela não verifica o autor da sessão nem o CNPJ autorizado. A proteção de escrita única pode congelar uma atribuição sem procedência. O roteiro entregue cobre fechamento normal, reescrita, sessão antiga e tenant divergente, com concorrência entre duas transações e autoria/CNPJ ainda pendentes. A 0086 mantém o bloqueio de decisões offline. [0084, trigger e função](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L133) · [Grants do fechamento atual](../../migrations/0040_finance_cash_session_close.sql#L41) · [Roteiro](../../scripts/finance/276_phase1_tests.sql#L57)

   **Aceite:** vincular o registro de autoria à transição atômica e ao operador autenticado e autorizado para a sessão/CNPJ, sem inferir identidade de transação por timestamp. Preservar o fechamento explícito e a troca de ponto do binário antigo enquanto a fase 3 não estiver ativa. Provar concorrência entre duas transações, autor incorreto, CNPJ irmão fora do escopo, ausência de efeitos quando a transição falha, replay e os dois caminhos de fechamento após a revogação da fase 3. Se essa proteção for adiada para a fase própria, remover da fase 1 a função privilegiada e revisar a dependência de escrita da 0086 antes de despachar Go.
2. **P2 — Os CHECKs dos snapshots aceitam combinações inválidas no domínio.** A paridade de nulos preserva os registros legados e impede par incompleto. Os CHECKs atuais também aceitam `none` com valor positivo e `point` para lote ou pedido `cash_batch`. O contrato define `none` como ausência de regra com valor zero e lote sem nível de ponto. O teste de lote faz UPDATE com `WHERE false`; prova permissão, mas não exercita uma linha nem seu CHECK. **Aceite:** garantir as invariantes no armazenamento e testar com linhas reais no banco descartável, incluindo os dois nulos, zero explícito com nível configurado e zero por ausência. [CHECKs](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L98) · [Definição da precedência](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L28) · [Semântica de zero](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L650)
3. **P3 — O down valida o ciclo limpo, com limites confirmados.** O ciclo 83 → 85 → 83 → 85 passou em base descartável sem regras granulares. Em ensaio separado, a 0085 concedeu nivel global a exatamente owner/admin no tenant existente e no novo. Após o down a 83, duas concessões do tenant criado já na 0085 permaneceram, porque só as escritas do upgrade entram no log de remoção. A 0084 também restaura o EXCLUDE por tenant, que pode falhar se houver regras granulares sobrepostas, e remove colunas de snapshot. Registrar a fronteira dos testes e preservar a reversão de binário com schema/dados intactos no rollout. Produção segue forward-only, sem `goose down`. [Down 0084](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L189) · [Down 0085](../../migrations/0085_finance_cash_tolerance_permission_seed.sql#L223) · [Rollback do repositório](../../scripts/rollback-staging.ps1)

## Compatibilidade e fases

- FKs compostas e trigger invocadora conferem ponto×empresa dentro do tenant. O EXCLUDE com o mesmo nome mantém a faixa inclusiva e a exclusão anterior para linhas tenant-wide com dimensões nulas. A leitura Go atual usa SELECT e a escrita de tolerância administrativa só entra na fase 2. Em teste, UPDATE de valor/empresa recusado e UPDATE de vigência permitido, com `closed_by` ainda gravável diretamente na fase 1.
- O Go atual grava `closed_by` junto ao fechamento explícito e na troca de ponto. O fechamento HTTP, seu replay e a troca de ponto passaram com 0084/0085. O replay encontrado retorna a linha persistida antes da escrita de fechamento. A fase 1 mantém o caminho offline atual durante a compatibilidade.
- O Goose normal parou em 85 e deixou 0086 pendente. A seção Up de 0086 foi aplicada por `psql -1` somente em uma cópia descartável do banco. O roteiro confirmou a guarda para aprovação e rejeição, quatro decisões válidas persistidas e `UPDATE closed_by` falso. A integração Go da fase 2 com a função, a flag de granularidade, o ensaio de convergência e a execução da 0086 por Goose continuam pendentes. Nenhuma alteração em HML ou produção.

## Evidências locais

PostgreSQL 16.16 descartável; as suites SQL e Go usaram `amparius_app` sem superusuário ou bypass de RLS. A variante de seed usou uma base descartável adicional e roles padrão reais de teste.

```text
> goose -dir migrations postgres <DSN local admin> up-to 83
goose: successfully migrated database to version: 83
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 85
> goose -dir migrations postgres <DSN local admin> down-to 83
goose: no migrations to run. current version: 83
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 85

> psql -U amparius_app -v ON_ERROR_STOP=1 -f scripts/finance/276_phase1_tests.sql
amparius_app | f | f
PASS tenant sobreposto [23P01 cash_tolerance_no_overlap]
PASS borda: nova linha comeca no dia seguinte (01/01/2027)
PASS ponto A com empresa B [23514 cash_tolerance_point_company_ck]
PASS tenant != contexto (RLS WITH CHECK) [42501 ]
amount_upd=f | valid_to_upd=t | closed_by_upd_fase1=t
PASS online: fecha + grava closed_by no mesmo UPDATE
PASS legado fechado sem closed_by nao e preenchido depois [23514 cash_session_closed_by_frozen]
PASS approval legado (performed_by/snapshot NULL)
36 verificações expect_ok/expect_fail, 0 FAIL

> tenant existente e novo: agrupamento de finance:configure_cash_tolerance após 0085
QA existente|admin,owner|2|t
QA novo|admin,owner|2|t
> mesmo agrupamento após down-to 83 na base de seed
QA novo|2
> regra tenant-wide inserida na 0083, consultada após up para 85
session|12.34|2020-01-01|t|t

> psql -1 <seção Up de 0086, em clone descartável>
REVOKE
CREATE FUNCTION
> psql -U amparius_app -v ON_ERROR_STOP=1 -f scripts/finance/276_phase3_tests.sql
PASS #1 online aprovado por terceiro [ACEITA]
PASS #2 online legado sem performed_by, rejeitado por terceiro [ACEITA]
PASS #5 fechada, closed_by = decisor, REJEICAO [cash_close_author_indeterminate]
closed_by_update_amparius_app=f | status_update_amparius_app=t
PASS UPDATE direto de closed_by recusado (42501): permission denied for table cash_session
20 verificações decide, 4 decisões persistidas, 0 FAIL

> go test ./internal/modules/finance -count=1 -v -timeout 40s -run '^(TestCashSessionHTTPPostgres|TestCashPointMaintenance.*|TestApprovalReplayCarriesDecisionPostgres|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.28s)
--- PASS: TestApprovalReplayCarriesDecisionPostgres (1.42s)
--- PASS: TestCashBatch_CAIXA02 (5.57s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.59s)
--- PASS: TestCashPointMaintenancePostgres (1.60s)
--- PASS: TestCashSessionHTTPPostgres (1.53s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  12.302s
> go build ./...
go build ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> git -c core.safecrlf=false diff --check
```

A primeira execução ampla foi interrompida após espera por lock observada no PostgreSQL. A segunda, com limite de 55 s, terminou com `FAIL github.com/alltomatos/amparius/internal/modules/finance 55.448s`, com a pilha em `payment_export_abort_stage_integration_test.go:180`. A última, com limite de 115 s, terminou com `panic: test timed out after 1m55s` e `fail .../finance 115.504s`, no início de `TestReversePayment_R3_OrdemLocksBaixaEEstornoMesmoCaixa`. Os pacotes de plataforma passaram. Isolados, a exportação passou na 0083 (`15.708s`) e na 0085 (`15.657s`), e a corrida baixa/estorno passou na 0085 (`1.361s`). A suíte Finance completa continua sem confirmação. Os limites das execuções amplas não comprovam regressão da migration.

**Veredito final: DEVOLVIDA.** Fechar o P1 e o P2 antes de seguir ao Go. Somente este parecer foi acrescentado, sem alterações nas migrations ou no código, commit ou push.
