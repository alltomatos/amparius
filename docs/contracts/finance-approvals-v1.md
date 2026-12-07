# Contrato HTTP financeiro v1 — fila de aprovação

Status: implementado, 06/12/2026 (fatia SEC-APPROVAL-COMPANY, ADR 0058 §3/§8,
ADR 0056 §1). Primeira versão deste contrato: os endpoints já existiam em
código desde a fatia FIN-03C/CAIXA-02, mas sem versionamento em
`docs/contracts/` (ver `docs/design/fin-approval-queue-screen.md` §7). Este
documento formaliza o comportamento atual, incluindo a checagem de empresa
introduzida nesta fatia.

Base `/v1`. Todas as rotas exigem `Authorization: Bearer <token>`; tenant e
empresa (empresa ativa do principal, nunca do corpo) vêm da sessão
autenticada. `finance.approval` e `finance.approval_decision` são
append-only.

## `POST /v1/finance/approvals`

Exige `finance:write`. Cria (ou repete, por idempotência via
`Idempotency-Key`) um pedido de aprovação para `installment_id` (AP acima do
teto) ou `cash_session_id` (fechamento de caixa fora da tolerância) —
exatamente um dos dois. Ver `finance-titles-payments-v1.md` e
`finance-cash-sessions-v2.md` para os fluxos que criam estes pedidos.

## `GET /v1/finance/approvals`

Exige `finance:read`. Lista os pedidos do tenant, mais recentes primeiro,
com `status` opcional (`pending`/`approved`/`rejected`; omitido lista todos).
**Não filtra por `company_id` nem por `kind`** — devolve pedidos de qualquer
empresa do tenant; o filtro por empresa ativa é responsabilidade do cliente
(mitigação de exibição, não de segurança — ver `docs/design/fin-approval-queue-screen.md`
§3.2). Cada item traz `company_id`, permitindo ao cliente aplicar esse
filtro.

## `POST /v1/finance/approvals/{id}/decision`

Permissão resolvida dinamicamente pelo `kind` do pedido (ADR 0058 §8, L4):
`finance:approve_payment` (`payment_release`), `finance:approve_cash`
(`cash_close`) ou `finance:approve_cash_batch` (`cash_batch`).

```json
{"decision":"approved","note":"opcional"}
```

`decision` é `approved` ou `rejected`; `note` é opcional e nunca entra no
payload do outbox nem no `audit.log`.

**Checagem de empresa (SEC-APPROVAL-COMPANY, decisão do Ronaldo 06/12/2026):**
o decisor só decide pedidos cuja `company_id` é igual à sua empresa ativa
(`principal.company_id`, ADR 0056 §1) — o mesmo princípio que já resolve
`finance:approve_*` por empresa. Divergência devolve `403 COMPANY_NOT_ALLOWED`,
sem gravar `approval_decision`, antes de qualquer outra checagem de negócio.
Isto é independente de tenant: dois tenants diferentes já davolviam
`404 NOT_FOUND` por RLS (inalterado); a novidade é a mesma empresa vs. outra
empresa **do mesmo tenant**.

Erros:

| Status | Código | Causa |
| --- | --- | --- |
| `400` | `VALIDATION_ERROR` | `decision` ausente ou fora do domínio. |
| `403` | `COMPANY_NOT_ALLOWED` | `company_id` do pedido diverge da empresa ativa do decisor. |
| `403` | `SELF_APPROVAL_NOT_ALLOWED` | `requested_by` do pedido é o próprio decisor. |
| `404` | não encontrado | Pedido inexistente ou de outro tenant (RLS). |
| `409` | `APPROVAL_ALREADY_DECIDED` | Já existe uma decisão para este pedido. |

A ordem de checagem no servidor é: existência (404) → empresa
(`COMPANY_NOT_ALLOWED`) → autoaprovação (`SELF_APPROVAL_NOT_ALLOWED`) →
decisão já registrada (`APPROVAL_ALREADY_DECIDED`).

Resposta `200 OK` com o pedido e a decisão (mesmo formato de
`GET /v1/finance/approvals`, acrescido de `decided_by`, `decided_at` e
`status`).
