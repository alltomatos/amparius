# Sexta re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Devolvido para alinhamento de contrato. Dados/Go ainda sem liberação formal.** Os dois P1 da quinta revisão estão fechados no desenho. Permanecem dois P2 de contrato que mudam o código de resposta ou a definição de replay. Base `b6a4a60`, com a revisão documental no working tree. [Parecer anterior](financeiro-276-desenho-rerevisao5-2026-12-17.md)

## Achados remanescentes

1. **P2 — A decisão de um pedido desvinculado ainda tem dois resultados contratuais.** No D5.1, a guarda Go prevê `403 CASH_CLOSE_AUTHOR_INDETERMINATE`, mas admite `409 APPROVAL_NOT_GRANTED` para empresa do ponto divergente. No contrato de Aprovações, a mesma sessão desvinculada consta no 403 e no 409. O parágrafo após a tabela ainda afirma que o 409 é o erro da **decisão** de um `cash_close` obsoleto. Já a ordem de checagem nesse mesmo contrato prevê 403 para estado/vínculo inválido antes do INSERT. **Aceite:** manter uma resposta única de 403 para estado/vínculo inválido de pedido visível na decisão, conforme a guarda, preservando os erros anteriores de escopo/empresa ativa e decisão já registrada. Especificar o 409 `APPROVAL_NOT_GRANTED` na **conclusão do close** para pedido aprovado cujo snapshot não confere ou cujo uso é recusado. Nessa conclusão o código atual retorna o erro sem fechar nem criar pedido novo, e a revisão registra corretamente a necessidade de nova tentativa explícita. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L382) · [Tabela e ordem de Aprovações](../contracts/finance-approvals-v1.md#L312) · [Validação da conclusão](../../internal/modules/finance/cash_session.go#L638)
2. **P2 — A equivalência do pedido do close foi estendida indevidamente ao replay de `POST /approvals`.** Os três totais descritos no D4.1 correspondem ao helper `requestCashCloseApproval` do **close online**. `RequestCashCloseApproval` por `POST /approvals` recebe a referência à sessão, valida kind/sessão/empresa e devolve o pedido existente mesmo se os valores atuais da sessão mudaram. D4.1 e o contrato de Caixa agrupam os dois helpers sob a equivalência dos três totais, enquanto o contrato de Aprovações mantém replay do pedido histórico em qualquer estado atual da sessão autorizada. Isso pode transformar indevidamente o replay pendente legado em conflito ou esconder seu estado de autoria indeterminada. **Aceite:** documentar em separado (a) replay do fechamento persistido, pelos campos listados, com `counts` fora; (b) chave de pedido usada pelo close online, pelos três totais, checada antes do snapshot/limite; (c) replay de caixa por `POST /approvals`, pela referência e escopo, preservando pedido histórico sem recomparar totais atuais. Provar sessão legada com valores atuais diferentes, replay pendente `200` com `actionable=false`/motivo da autoria e conflito por referência divergente. [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L729) · [Contrato de Caixa](../contracts/finance-cash-sessions-v2.md#L151) · [Contrato de Aprovações](../contracts/finance-approvals-v1.md#L83) · [Helper online](../../internal/modules/finance/cash_session.go#L759) · [Replay por Aprovações](../../internal/modules/finance/approval_repository.go#L463)

## Conferências dos bloqueantes anteriores

- **Guarda:** o pseudocódigo usa `NEW.tenant_id`, `NEW.approval_id` e `NEW.decided_by`. Lê dados do pedido em `finance.approval`, trava a sessão por sujeito e resolve empresa pelo ponto do mesmo tenant. `performed_by` entra na migration aditiva antes de ser lido. A guarda pré-INSERT se aplica a aprovação e rejeição, e a trigger repete a regra no banco. O ramo indeterminado se fecha inclusive quando `closed_by` coincide com o decisor. Criação offline fica bloqueada, e `CASH_CLOSE_PERFORMER_UNKNOWN` só consta como retirado. As ressalvas de suspensão e origem da autoria estão coerentes no ADR 0058, no DER e nos contratos de relay. [Guarda](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L285) · [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md#L403) · [DER](../data/DER.md#L578)
- **Rollout:** a fase 1 disponibiliza o schema completo e o seed; a fase 2 deixa publicação/resolução granulares desligadas enquanto binários antigos coexistem; a fase 3 exige convergência antes de ativar a trigger e depois a flag. A reversão antes da ativação mantém o schema e as escritas já feitas. Após a ativação, a correção é forward-only. O ensaio com duas empresas e limites distintos ficou explícito, e sua execução permanece para a entrega. [Rollout](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L473) · [AC-276-09](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L458)
- **Close e lote:** a comparação do replay do fechamento persistido corresponde aos campos usados no código, inclusive os condicionais. A prioridade por snapshot é a do seletor atual; antecipar a chave e o reuso ao cálculo de tolerância é mudança proposta. O close do lote só opera em `draft`, rejeita pendente/fechado e a decisão aprovada fecha o lote; só a rejeitada o devolve a rascunho. [Replay do close](../../internal/modules/finance/cash_session.go#L496) · [Seletor atual](../../internal/modules/finance/cash_session.go#L795) · [Estados e decisão de lote](../../internal/modules/finance/cash_batch.go#L1018)

## Evidências dos checks

PostgreSQL 16.16 descartável, migrations da base até 0083. Conferi no catálogo as quatro relações da guarda. A coluna nova `performed_by` e a trigger proposta seguem pendentes de implementação. As regressões exercitam a base com o papel de aplicação. O ensaio de rollout, a sincronização real do relay e HML seguem pendentes.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT table_name,string_agg(column_name,',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_schema='finance' AND table_name IN ('approval','approval_decision','cash_session','cash_point') GROUP BY table_name;
approval|id,tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,requested_at,idempotency_key,bank_account_id
approval_decision|id,tenant_id,approval_id,decision,decided_by,decided_at,note
cash_point|id,tenant_id,company_id,code,name,status,version,created_at,updated_at
cash_session|id,tenant_id,user_id,opened_at,closed_at,opening_amount,status,version,updated_at,idempotency_key,expected_amount,counted_amount,difference_amount,closed_by,close_idempotency_key,close_note,point_id,requires_approval,approval_id
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.20s)
--- PASS: TestApproval_FIN03C (0.86s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.63s)
--- PASS: TestCashBatch_CAIXA02 (2.45s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.85s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  5.229s
> go build ./...
go build ./... OK
> node --test --test-reporter=dot web/control-plane/tests/caddy-finance-allowlist.test.mjs
....................
....................
....................
....................
..
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> git -c core.safecrlf=false diff --check
```

Somente este parecer foi acrescentado. Sem código, migration, commit, push ou deploy.
