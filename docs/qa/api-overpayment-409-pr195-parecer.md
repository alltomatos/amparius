# Parecer — PR #195 (fix/finance-overpayment-409)

**Veredito: APROVADO**

- PR: https://github.com/alltomatos/amparius/pull/195 (head `426c429`, base `main` `72bb207`)
- Revisão em worktree isolada (`../amparius-qa-pr195`), sem tocar o checkout principal, sem merge, sem deploy, sem VPS.
- Diff real: 2 arquivos, +79/-0 (`production_http.go` com 2 linhas; testes com 77), sem migration — confere com o relatado.

## Contexto

Reteste do Testador em hml (`docs/qa/hml-reteste-baixa-ar-2026-12-06.md`): baixa maior que o saldo, em AR e AP, devolvia 503 `FINANCE_UNAVAILABLE` em vez de 409 `FINANCE_CONFLICT` (contrato `docs/contracts/finance-titles-payments-v1.md:179`). Causa: `writeFinanceProductionServiceError` só tinha `case` para `ErrNoPrincipalBalance`; `ErrOverpayment` (também devolvido por `ComputeSettlement`) caía no fallback genérico 503.

Fix: um `case errors.Is(err, ErrOverpayment)` → 409 `FINANCE_CONFLICT`, "valor pago excede o saldo devido da parcela".

## Verificação ponto a ponto

**(1) 409 com código/mensagem corretos para AR e AP, sem vazar dados.**
Confirmado em `production_http.go:399-400`. Mensagem genérica ("valor pago excede o saldo devido da parcela"), sem expor saldo real, installment_id ou valores internos. Testes novos (`production_http_payable_approval_test.go`, seção sobrepagamento) provam para os dois lados: AP com teto configurado (`amount_cents=40000` sobre teto de 30000) → 409 `FINANCE_CONFLICT`; AR com parcela de 50000 e pagamento de 60000 → 409 `FINANCE_CONFLICT`. Ambos os testes confirmam `paymentCount(...) == 0` — nenhum `finance.payment` gravado no erro, consistente com a transação (`WithTenantTx`) abortando no `ComputeSettlement` antes de qualquer INSERT.

**(2) Nenhum outro erro de `ComputeSettlement`/`SettleInstallment` cai no 503 indevidamente; `ErrOutboxRequired` segue 503.**
Lido `settlement.go`: `ComputeSettlement` só retorna `ErrNoPrincipalBalance`, `ErrInvalidAmount` ou `ErrOverpayment` — os três já mapeados no switch (`ErrInvalidAmount` já tinha `case` para 400 `VALIDATION_ERROR` antes desta PR). Lido o switch completo de `writeFinanceProductionServiceError` (produção, `production_http.go:392-437`): `ErrOutboxRequired` não aparece em nenhum `case`, cai no `default`/fallback 503 — comportamento intencional preservado (não há dependência de outbox no caminho de settlement isolado, então esse erro só ocorreria se o repositório não estivesse configurado, e deve mesmo ser 503 de infraestrutura, não 409 de domínio).

**(3) Baixa parcial de AR correta em centavos.**
Teste novo cria parcela de 30000, paga 12000 → 201, 1 settlement gravado, installment e title em `partially_paid`, e `GetTitleBalance` confirma `PaidCents=12000`/`BalanceCents=18000`. Fecha exatamente a lacuna que eu havia apontado no parecer do PR #194 (sem teste explícito de parcial em AR).

**(4) Sem regressão em idempotência, teto de aprovação, 401/403, tenant/RLS.**
O diff não toca nenhum desses caminhos; os testes novos foram adicionados ao final do mesmo `TestFinancePaymentsHTTP_PayableApprovalGate`, que já exercita teto de aprovação (payable), `APPROVAL_REQUIRED`, reaproveitamento de `approval_id` e 401 sem principal, antes dos novos cenários. Rodar a função completa (não só os blocos novos) prova que nada anterior regrediu.

**(5) Sem migration.**
Confirmado — diff restrito a `.go`.

## Execução real (worktree isolada, Postgres 16 descartável migrado até 66)

- `go build ./...` / `go vet ./...`: limpos.
- `go test ./internal/modules/finance/... -p 1 -run TestFinancePaymentsHTTP_PayableApprovalGate -v`: PASS (1,06s) — cobre os três cenários novos (overpay AP, overpay AR, parcial AR) e tudo que já existia na função (teto, approval_required, reuse de approval_id, 401).
- `go test ./internal/modules/finance/... -p 1`: PASS integral (11,5s), sem a flakiness de concorrência já registrada no parecer do PR #194 (aqui já rodado com `-p 1` desde o início).

## O que não foi provado

- Reteste em hml (fora do escopo: sem deploy, sem VPS).
- Mensagem 409 para sobrepagamento em outros endpoints que não `POST /v1/finance/payments` (não há outro caminho que chame `ComputeSettlement` diretamente além de `SettleInstallment`/`SettlePayableInstallment`, ambos cobertos).

## Conclusão

Correção pontual, mínima e correta: fecha exatamente o gap reportado pelo reteste de hml sem alterar nenhum outro comportamento. `ErrOutboxRequired` permanece 503 por decisão de infraestrutura, não de domínio. CI do GitHub não foi usada como gate (decisão de 06/12/2026); evidência é teste local.
