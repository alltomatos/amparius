# Publicação em hml do main `78cf07d` — sobrepagamento devolve 409 (PR #195)

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-78cf07d`
(`sha256:4ceb4092c0580bdd7e2a8f900a95716411602ccb771e0b72529f1e5eaf50b8a5`).
Produção (`app.amparius.com`) não foi tocada. A imagem `staging-72bb207`
continua preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `78cf07d` (merge do PR #195). Bancos: Goose 66 na célula
e 4 no control plane, sem migration. Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`,
inalterado.

Referências: [parecer do PR #195](../qa/api-overpayment-409-pr195-parecer.md)
(APROVADO) e [reteste em hml](../qa/hml-reteste-baixa-ar-2026-12-06.md) §7.

## 1. O que mudou

`ErrOverpayment` passa a ser mapeado em `writeFinanceProductionServiceError`
para `409 FINANCE_CONFLICT` ("valor pago excede o saldo devido da parcela"),
em vez de cair no fallback `503 FINANCE_UNAVAILABLE`.

## 2. Evidência em hml (§7 do reteste)

| Cenário | Resultado observado |
| --- | --- |
| AR, sobrepagamento em parcela aberta | `409 FINANCE_CONFLICT`; sem settlement e sem mudança de saldo/status |
| AR, sobrepagamento em parcela parcialmente paga | `409 FINANCE_CONFLICT`; settlements não aumentaram |
| AP abaixo do teto, acima do saldo | `409 FINANCE_CONFLICT` |
| AP acima do teto | `409 APPROVAL_REQUIRED` com `approval_id`; sem baixa |
| AP acima do teto e sobrepagamento | `409 APPROVAL_REQUIRED` (teto tem precedência) |
| Baixa parcial válida de AR | `201`; parcela e título `partially_paid`; valores em centavos |
| Replay com a mesma `Idempotency-Key` | `201` com o mesmo `payment_id`; settlements sem duplicar |
| Parcela já quitada + nova baixa | `409 FINANCE_CONFLICT` ("parcela sem saldo de principal para baixar") |
| `POST /payments` sem token / sem `finance:write` | `401 AUTHENTICATION_REQUIRED` / `403 PERMISSION_DENIED` |

## 3. Não provado nesta publicação

- Isolamento com um segundo tenant.
- Concorrência com a mesma `Idempotency-Key`.
- Replay após fechar o caixa.
- Jornada de AR pela UI — não existe tela de AR no web.

## 4. Rollback preservado (não executado)

A imagem `staging-72bb207` está parada e preservada. O rollback não foi
executado.
