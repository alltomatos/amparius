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

**Escopo (#261-A2):** o pedido por `cash_session_id` resolve a empresa pelo
ponto da sessão e exige que ela esteja no escopo financeiro efetivo antes de
criar ou repetir; sessão de outro tenant ou sessão/ponto fora do escopo
restrito (inclusive legado) é `404 FINANCE_REFERENCE_NOT_FOUND` — mesma
equivalência de inexistência da seção de decisão abaixo —, e o replay
revalida a empresa. `403 FINANCE_SCOPE_DENIED` fica só para a empresa ativa da
sessão estar fora do escopo ou para a coerência entre sessão e empresa já
resolvidas. O pedido `cash_batch` criado no fechamento do lote segue a
empresa do lote e as sessões/itens já validados pelo Caixa.

Para `installment_id`, a visibilidade da parcela precede a checagem da
empresa solicitada. Parcela invisível ou inexistente retorna
`404 FINANCE_REFERENCE_NOT_FOUND` com corpo e cabeçalhos equivalentes.
Parcela visível de título com empresa definida e divergente retorna
`403 FINANCE_SCOPE_DENIED`. Parcela de título legado sem empresa exige
escopo global.

## `GET /v1/finance/approvals`

Exige `finance:read`. Lista os pedidos **visíveis pelo escopo financeiro** do
ator (global = todo o tenant; restrito = a lista; restrito vazio = nenhum),
mais recentes primeiro, com `status` opcional (`pending`/`approved`/`rejected`;
omitido lista todos). Não usa a empresa ativa como filtro de segurança; a
coluna `company_id` continua em cada item para a UI.

## `POST /v1/finance/approvals/{id}/decision`

Permissão resolvida dinamicamente pelo `kind` do pedido (ADR 0058 §8, L4):
`finance:approve_payment` (`payment_release`), `finance:approve_cash`
(`cash_close`) ou `finance:approve_cash_batch` (`cash_batch`).

```json
{"decision":"approved","note":"opcional"}
```

`decision` é `approved` ou `rejected`; `note` é opcional e nunca entra no
payload do outbox nem no `audit.log`.

**Checagem de empresa (SEC-APPROVAL-COMPANY, decisão do Ronaldo 06/12/2026) e
escopo financeiro (#261):** o servidor verifica primeiro a **visibilidade pelo
escopo financeiro efetivo** do ator (ADR 0065). Pedido cuja `company_id` está
fora do escopo — inclusive `restricted` vazio — responde exatamente como
inexistente: `404 FINANCE_REFERENCE_NOT_FOUND`, mesmo corpo, sem revelar
existência. Somente para pedido **visível** pelo escopo a `company_id` precisa
ser igual à empresa ativa do decisor (`principal.company_id`, ADR 0056 §1) — o
mesmo princípio que já resolve `finance:approve_*` por empresa. Divergência
nesse caso devolve `403 COMPANY_NOT_ALLOWED`, sem gravar `approval_decision`,
antes das demais checagens de negócio. Isto é independente de tenant: dois
tenants diferentes já davam `404 NOT_FOUND` por RLS (inalterado).

Para `cash_close` e `cash_batch`, a decisão revalida o recurso de Caixa
(sessão → ponto, lote → empresa e sessões/itens) no escopo antes de aplicar a
transição; a negativa não grava decisão, auditoria de sucesso nem outbox.

Erros:

| Status | Código | Causa |
| --- | --- | --- |
| `400` | `VALIDATION_ERROR` | `decision` ausente ou fora do domínio. |
| `403` | `COMPANY_NOT_ALLOWED` | Pedido visível pelo escopo financeiro cuja `company_id` diverge da empresa ativa do decisor. |
| `403` | `SELF_APPROVAL_NOT_ALLOWED` | `requested_by` do pedido é o próprio decisor. |
| `404` | `FINANCE_REFERENCE_NOT_FOUND` | Pedido inexistente, de outro tenant (RLS) ou fora do escopo financeiro do ator (inclusive escopo restrito vazio). |
| `409` | `APPROVAL_ALREADY_DECIDED` | Já existe uma decisão para este pedido. |

A ordem de checagem no servidor é: existência/visibilidade pelo escopo (404) →
empresa ativa (`COMPANY_NOT_ALLOWED`, só para pedido visível) →
autoaprovação (`SELF_APPROVAL_NOT_ALLOWED`) → decisão já registrada
(`APPROVAL_ALREADY_DECIDED`).

Resposta `200 OK` com o pedido e a decisão (mesmo formato de
`GET /v1/finance/approvals`, acrescido de `decided_by`, `decided_at` e
`status`).
