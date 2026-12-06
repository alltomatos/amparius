# Publicação em hml do main `1cdb7dc` — FIN-03G (#176/#181) e #182/#183

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-1cdb7dc`
(`sha256:8c9a121b040941c53ae13d63a7944eb817690508a7ab4817518d630f73dce4f0`).
Produção (`app.amparius.com`) não foi tocada. Imagem anterior `069f966` foi
parada e preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `1cdb7dc` (merge do PR #183), que traz a #182/PR #183
(vigência pelo dia civil de `America/Sao_Paulo`) e a FIN-03G/#176/PR #181
(validade inclusiva do teto). Sem migration.

Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`.
Bancos: Goose 66 na célula e 4 no control plane, antes e depois.

Referências: [parecer do deploy](../qa/hml-deploy-1cdb7dc-parecer.md),
[parecer FIN-03G](../qa/fin-03g-parecer.md) e
[parecer #182](../qa/fin-182-parecer.md).

## 1. Publicação

| Item | Valor |
| --- | --- |
| Commit em main | `1cdb7dc` (merge do PR #183) |
| Imagem na VPS | `amparius-api:staging-1cdb7dc`, ID `sha256:8c9a121b…dce4f0` |
| Imagem anterior | `069f966`, parada e preservada para rollback (não executado) |
| Migrações | nenhuma; Goose 66 (célula) e 4 (control plane) |
| `healthz` / `readyz` | 200 |
| `/_dev/` | 404 |
| Logs | sem `LoadLocation`/`unknown time zone` nos últimos 2.000 registros |

## 2. Aceite do smoke DEMO

| Item | Resultado observado |
| --- | --- |
| `GET /v1/finance/payment-thresholds` | 200, teto de R$ 500,00 vigente até 06/12 |
| Baixa de R$ 10,00 às 23:59:59 de 06/12 em São Paulo (07/12 em UTC) | 201, pagamento `01a2498e-a893-74bb-b7e4-da048e64f5ca` |
| Baixa de R$ 5.000,00 | 409 `APPROVAL_REQUIRED` |
| Autoaprovação | 403 (segregação) |
| Aprovação por segunda conta DEMO | 200 |
| Baixa com a aprovação | 201, pagamento `01a2498f-2a6e-7515-849d-2922df74397d` |
| Baixa de R$ 10,00 à meia-noite de 07/12 em São Paulo | 409 `APPROVAL_REQUIRED` (fim da vigência) |

A última linha é a prova em hml da regra do dia civil: a mesma baixa que passa
1 segundo antes da meia-noite local falha na virada do dia local, não na
virada UTC.

## 3. Não provado em hml nesta publicação

1. `GET /v1/finance/titles/{id}/settlements` da baixa nova.
2. Replay com a mesma `Idempotency-Key` na `1cdb7dc` — o replay foi provado em
   `069f966`, não nesta imagem.
3. Resultado do `docker build --check`.
4. Os quatro casos de isolamento já listados no registro de `069f966`.
5. Concorrência: duas aprovações/baixas simultâneas disputando teto,
   `Idempotency-Key` ou `approval_id` (parecer do deploy).
6. Decisão repetida sobre `approval_id` já decidido e replay após a decisão
   (parecer do deploy).
7. Saldo do título/sessão após a baixa aprovada — o smoke não fez `GET` de
   saldo (parecer do deploy).
8. Entitlement: nenhum cenário tocou `licenseDay`/`ModuleQuota`/`todaySaoPaulo`
   (parecer do deploy).
9. Rollback para `069f966` descrito, não executado.

## 4. Pendências com dono

1. **QA — `TestMigration0059BackfillsAppendOnlyPaymentTable`** espera Goose 64 e
   o banco está em 66; falha pré-existente em main. Dono: QA de Contrato e E2E.
2. **Views de relatório do control plane com `current_date`** — correção exige
   migration própria. Dono: Engenheiro Go.
3. **Campos do payment no histórico e contrato de paginação** — aditivos, após
   o merge da #182. Dono: Engenheiro Go.
4. **Concorrência da idempotência** — mesma chave em paralelo e chaves
   diferentes com o mesmo `approval_id`. Dono: QA de Contrato e E2E.
5. **Rollback completo do deploy** — a imagem anterior está preservada, mas o
   ensaio não foi feito. Dono: Especialista CI/CD e Deploy.
