# Publicação em hml do main `72bb207` — baixa de AR com settlement (PR #194)

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-72bb207` (`sha256:fa223569…c1776`). Produção
(`app.amparius.com`) não foi tocada. A imagem `staging-72bb207` foi parada e
preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `72bb207` (merge do PR #194). Bancos: Goose 66 na célula
e 4 no control plane, sem migration. Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`,
inalterado.

Referências: [parecer do PR #194](../qa/api-receivable-settlement-pr194-parecer.md)
(APROVADO) e [reteste em hml](../qa/hml-reteste-baixa-ar-2026-12-06.md).

## 1. O que mudou

`POST /v1/finance/payments` com parcela `receivable` passa a usar
`SettleInstallment`, o mesmo caminho da baixa a pagar: grava
`finance.settlement`, atualiza `finance.installment.status` e recalcula o
status do título. Sem migration.

## 2. Evidência em hml

| Item | Resultado observado |
| --- | --- |
| Baixa parcial de AR (R$ 300,00 de R$ 600,00) | `201`; 1 settlement gravado; parcela e título `partially_paid`; valores em centavos |
| `paid_at` | UTC (`2026-12-06T16:55:43Z`, 13:55 em America/Fortaleza) |
| Replay com a mesma `Idempotency-Key` | mesmo `payment_id`; settlements continuaram 1 |
| Baixa em dinheiro com `cash_session_id` | aceita, vínculo preservado |
| Caminho AP abaixo e acima do teto | inalterado |
| Sobrepagamento neste commit | `503 FINANCE_UNAVAILABLE` — critério reprovado, corrigido no PR #195/`78cf07d` |

## 3. Pendências

- Sobrepagamento em AR e AP precisava de `409 FINANCE_CONFLICT`; corrigido na
  publicação seguinte (`hml-deploy-78cf07d.md`).
- Sem tela de AR no web: a jornada foi exercitada pela sessão autenticada.

## 4. Rollback preservado (não executado)

A imagem `staging-72bb207` está parada e preservada. O rollback para a imagem
anterior não foi executado.
