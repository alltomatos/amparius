# #261-A2 — Parecer do `8a570be`

**Merge bloqueado nos critérios atuais. Publicação em hml bloqueada.** A baixa aprovada e o replay de criação de lote passaram no reteste. Permanecem a sinalização de vínculo histórico pedida no despacho e a diferença entre o contrato de 404 e as guardas de algumas referências. Base `cc0c0e2`. Revisão local sem commit, push, merge ou deploy.

## Gate de merge

| Prioridade | Resultado | Critério de aceite |
| --- | --- | --- |
| **P2 — sinalização de histórico cruzado** | O despacho inclui uma sinalização de vínculo histórico de outro CNPJ. O ADR 0065 trata essa sinalização como melhoria posterior, e as respostas atuais não a trazem. Com uma sessão de A e histórico cruzado sintético, confirmei sob escopo restrito a A o total de **6.000 centavos** na conciliação e no lote após a contagem, preservada a contagem cega. Nenhuma resposta trouxe ID de pagamento cruzado, título, parcela ou conta. | Expor a sinalização no nível de sessão/lote, sem IDs ou detalhes da outra empresa, ou o Líder confirmar que ela foi adiada. Cobrir presença e ausência do indicador nos dois fluxos se ficar nesta fatia. |
| **P2 — abrangência do 404** | Os contratos atualizados estendem o 404 a títulos, parcelas e aprovações referenciadas. `requireTitleScope`, `requireInstallmentScope` e `requireApprovalScope` ainda devolvem `ErrFinanceScopeDenied` quando a referência existe e está fora do escopo. Em `POST /payments`, a guarda da parcela roda em `GetInstallmentDirection` antes da baixa. A guarda de sessão/ponto/lote/conta usa `requireFinanceVisibility`, que traduz a negativa em 404. O contrato de Caixa também cita 403 para coerência de destino, enquanto a decisão de lote para destino visível divergente retorna 409, confirmado no teste. | Alinhar o contrato e a implementação para todos os alvos opacos do recorte, incluindo a parcela em `POST /payments` e a aprovação informada no fechamento. Provar igualdade do 404 para alvo ausente e invisível, e documentar o 409 para destino visível inelegível. A equivalência absoluta de tempo declarada no contrato segue sem comprovação. |
| **P3 — asserção do corpo na decisão** | O teste versionado de RBAC verifica 409 e o campo `code`. Concessões são persistidas e o principal é simulado. A sondagem independente confirmou mensagem, `details={}` e presença de `traceId` no envelope. A negativa preserva versão do lote, decisão, auditoria de sucesso e outbox. | Incluir no teste versionado a comparação do envelope normalizado. Confirmar login e RBAC persistido no smoke. |

O SQL de inventário identifica título legado sem empresa com sessão ou conta vinculada a um CNPJ. Em transação somente leitura, a consulta completa retornou um registro sintético nessa categoria. O controle com a consulta sem essa categoria retornou zero. A base real de hml permanece sem inspeção.

## Correções comprovadas

- O handler de produção de `POST /payments`, montado no teste com principal simulado e PostgreSQL real, retornou `409 IDEMPOTENCY_CONFLICT` ao repetir uma baixa aprovada com **outra sessão** e, em uma segunda requisição, com **outra conta**. Ambas eram do mesmo CNPJ e visíveis ao principal. Snapshots de dez tabelas ficaram iguais após as duas negativas, incluindo pagamento, baixa, título, parcela, movimento, ledger, aprovação, decisão, auditoria e outbox.
- `CreateCashBatch` revalida o destino persistido antes de retornar o replay. O teste de criação confirmou a negativa do destino incompatível. O teste de decisão confirmou 409 `CASH_BATCH_SESSION_INELIGIBLE` para destino explícito de empresa divergente, preservando os efeitos transacionais verificados pela suíte.
- O teste de agregados e a sondagem HTTP confirmaram que a conciliação e a leitura do lote incluem o valor histórico sintético em escopo restrito. A escrita com título de CNPJ conhecido continua validando coerência. O tratamento de títulos legados sem CNPJ é inventariado separadamente.

## M1–M5 do commit

| Item | Verificação |
| --- | --- |
| M1 | A tabela cita `TestSettlePayableInstallment`, nome que não consta no commit. O cenário está em `TestCashScopeApprovedSettlementReplayPostgres`, que passou limpo e foi estendido na sondagem HTTP de sessão e conta. O FAIL após a alteração de produção consta como relato do autor. |
| M2 | `TestCashBatchCreateReplayDestinationPostgres` e `TestCashBatchDecisionRBACPostgres` existem e passaram limpos. Os dois FAILs mutados constam como relato do autor. |
| M3 | Controle independente de consulta somente leitura em dado sintético confirmou **1 → 0** para a categoria de título legado. |
| M4 | Os dois testes de agregados passaram. A própria tabela registra que o código permaneceu íntegro nessa rodada. |
| M5 | O teste alvo e o mapeamento do 409 foram verificados. A tabela remete a uma rodada anterior, sem a saída da variante mutada no commit. |

## Evidência local

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
Goose up-to 74, down, up: exit 0
go build ./...: exit 0
go vet ./...: exit 0
goose -dir migrations validate: exit 0
git diff --check cc0c0e2 8a570be: exit 0
node scripts/help/build.mjs --check: HELP_OK (32 páginas, 4052 bytes gzip)

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 22.081s | identity 49.533s | auth 1.841s | http 2.117s | cmd/api 3.834s

PASS TestCashScopeApprovedSettlementReplayPostgres (1.08s)
PASS TestCashBatchCreateReplayDestinationPostgres (0.75s)
PASS TestCashBatchImportReplayDestinationPostgres (0.73s)
PASS TestCashBatchDecisionRBACPostgres (0.59s)
PASS TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres (0.76s)
PASS TestCashScopeHTTPPostgres (0.75s)
PASS TestFinanceScopeWiringBothHandlerMounts (1.12s)
PASS sondagens independentes HTTP, snapshots, inventário e envelope RBAC
```

## Gate de publicação

O ADR 0065 registra a ordem e a condição verificável da troca. O ciclo local comprovou a reversão do esquema. O ensaio operacional ainda deve provar que a API anterior deixa de receber tráfego antes da subida da 0074, que a nova versão opera após a migração e que a anterior só volta a receber tráfego quando a política por empresa estiver restaurada. Falta também o inventário real de hml e o smoke pela borda/navegador com sessão real, empresas A/B, outro tenant, decisão, importação e replay. Hml permanece sem verificação nesta rodada.
