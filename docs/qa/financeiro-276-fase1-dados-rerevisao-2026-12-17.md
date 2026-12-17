# Re-revisão de Dados — #276 · Fase 1

**APROVADA para seguir ao Go (fase 2), no escopo online e lote.** Os P1/P2 do parecer anterior foram fechados no escopo da fase 1. A 0086 segue pendente, com bloqueio próprio de ativação. Base `5191286`, revisada com as migrations e os roteiros da #276 no working tree. [Parecer anterior](financeiro-276-fase1-dados-parecer-2026-12-17.md) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md) · [Desenho](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md)

## Fechamento dos achados

1. **P1 encerrado na fase 1.** A 0084 deixou de criar a função privilegiada e o trigger de congelamento, e preserva o UPDATE de `closed_by` usado pelo binário atual. Confirmei os três fatos no catálogo após a 0085. O Go atual passou no fechamento online, replay e troca de ponto, e a fixture de Aprovações confirma o comportamento da base durante a convivência. Na fase 2 com schema até 0085, a chamada ao helper novo ainda indisponível não pode ser necessária para fechar. Preservar a escrita compatível e manter a granularidade desligada enquanto houver binário antigo, como prevê o rollout. [0084](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L20) · [Troca de ponto](../../internal/modules/finance/cash_session.go#L188) · [Fechamento definitivo](../../internal/modules/finance/cash_session.go#L704) · [Rollout](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L477)
2. **P2 encerrado.** Os CHECKs preservam o par de nulos e recusam par incompleto, centavos negativos e nível desconhecido. `none` exige zero nas três relações. `point` é proibido em `cash_batch` e no pedido `kind='cash_batch'`. As sondas usam linhas reais e distinguem zero por ausência de zero configurado. A regra de tenant inserida antes da 0084 manteve valor, vigência e dimensões nulas depois do ciclo. O EXCLUDE manteve nome, sobreposição por tenant e limites inclusivos. [Constraints](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L113) · [Roteiro SQL](../../scripts/finance/276_phase1_tests.sql#L62)
3. **P3 anterior documentado.** O down de 0084/0085 tem escopo de teste descartável. O EXCLUDE antigo pode rejeitar regras granulares sobrepostas e a remoção do seed alcança só as concessões registradas no upgrade. A reversão operacional preserva schema e dados e segue forward-only. [Down 0084](../../migrations/0084_finance_cash_tolerance_granularity_phase1.sql#L154) · [Down 0085](../../migrations/0085_finance_cash_tolerance_permission_seed.sql#L223) · [Rollback do repositório](../../scripts/rollback-staging.ps1)

## Limite da aprovação

A 0086 contém os objetos de congelamento e escrita única, a revogação do UPDATE direto e a guarda de decisão. A instalação por `psql -1` e os casos nominais passaram em clone descartável. A função ainda emprega comparação de timestamps e carece de validação de autoria/CNPJ, como registra seu cabeçalho. A instalação de teste comprova a presença dos mecanismos e a guarda de decisão exercitada, e a prova de autoria, concorrência e compatibilidade após a revogação fica para a fase 3. Manter 0086 fora do diretório ativo do Goose até fechar esses pontos e comprovar os dois caminhos de fechamento com o binário da fase 2. **P3 editorial para a fase 3:** a seção de proteção de `closed_by` é autocontida no arquivo, mas a guarda completa lê `finance.approval.performed_by`, criada pela 0084. Corrigir o comentário “Dependencia da 0084: NENHUMA” antes de promover a migration. [0086 pendente](../../migrations/pending/0086_finance_cash_close_author_guard_phase3.sql#L19) · [Dependência no SQL](../../migrations/pending/0086_finance_cash_close_author_guard_phase3.sql#L108)

## Evidências locais

Repeti em PostgreSQL **16.16** descartável. A comparação com o relato em 16.9 é funcional e os resultados abaixo são desta execução. O Goose da base parou na 0085. A 0086 foi executada apenas pelo Up isolado em clone. Não repeti a suíte Finance inteira nem HML.

```text
> goose -dir migrations postgres <DSN local admin> up-to 83
goose: successfully migrated database to version: 83
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 85
> goose -dir migrations postgres <DSN local admin> down-to 83
goose: no migrations to run. current version: 83
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 85
> catálogo na base: versão Goose | ocorrências de 86
85|0
> ausência da função | ausência do trigger | UPDATE de closed_by
t|t|t
> tolerância criada na 0083: scope | valor | início | fim | empresa nula | ponto nulo
session|12.34|2020-01-01|2020-12-31|t|t
> papel de aplicação
amparius_app|f|f
> psql -U amparius_app -v ON_ERROR_STOP=1 -f scripts/finance/276_phase1_tests.sql
PASS tenant sobreposto [23P01 cash_tolerance_no_overlap]
PASS none com valor positivo (P2: ausencia de regra = zero) [23514 cash_session_tolerance_applied_ck]
PASS approval legado (performed_by/snapshot NULL)
PASS ponto proibido em pedido kind=cash_batch (P2) [23514 approval_tolerance_applied_ck]
PASS cash_batch: nivel point proibido na tabela (P2) [23514 cash_batch_tolerance_applied_ck]
PASS=37; FAIL=0
> psql -1 <seção Up da 0086 no clone>
CREATE FUNCTION
CREATE TRIGGER
CREATE FUNCTION
REVOKE
GRANT
REVOKE
CREATE FUNCTION
> psql -U amparius_app -v ON_ERROR_STOP=1 -f scripts/finance/276_phase3_tests.sql
PASS #2 online legado sem performed_by, rejeitado por terceiro [ACEITA]
PASS #5 fechada, closed_by = decisor, REJEICAO [cash_close_author_indeterminate]
closed_by_update_amparius_app=f | status_update_amparius_app=t
PASS=25; FAIL=0
> go test ./internal/modules/finance -count=1 -v -timeout 45s -run '^(TestCashSessionHTTPPostgres|TestCashPointMaintenance.*|TestApprovalReplayCarriesDecisionPostgres|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.21s)
--- PASS: TestApprovalReplayCarriesDecisionPostgres (0.96s)
--- PASS: TestCashBatch_CAIXA02 (3.08s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.16s)
--- PASS: TestCashPointMaintenancePostgres (1.27s)
--- PASS: TestCashSessionHTTPPostgres (1.25s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  8.234s
> go build ./...
go build ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> git -c core.safecrlf=false diff --check
```

**Veredito final: APROVADA para Go (fase 2).** Apenas o parecer foi acrescentado, sem alteração de código, migration, commit ou push.
