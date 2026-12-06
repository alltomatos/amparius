# Rotas de leitura financeira em hml — API `069f966`

Estado: **validado em `hml.amparius.com`** na API `amparius-api:staging-069f966`
(`sha256:c1fb3c0d05bc24f7b343d4c192f3498a0ee087c4d15cc9d6d7dadebfb493c3d2`), com
`healthz`/`readyz` 200. Produção (`app.amparius.com`) não foi tocada. Este
registro cobre o aceite das rotas `GET /v1/finance/payment-thresholds` e
`GET /v1/finance/titles/{id}/settlements`; não substitui o parecer.

Base: `origin/main` em `069f966` (merge de `feat/finance-read-routes`: rotas
`0a7a74e` + fix AC-06 `02d94b8`). Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`; backup em
`/opt/amparius-staging-releases/finance-read-069f966.uMu0Gy/Caddyfile.previous`;
`/_dev/` responde 404.

Referências: [parecer das rotas](../qa/fin-read-routes-parecer.md) (APROVADO COM
RESSALVA) e [ADR 0058 §8](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md).

## 1. Aceite em hml

| Item | Resultado observado |
| --- | --- |
| `GET` nas duas rotas sem token | `401` |
| `GET /v1/finance/payment-thresholds` autenticado | `200`, teto de 50000 centavos (id `01a24783-d0dc-7318-aede-4d141a7f7e44`) |
| Usuário sem `finance:read` | `403 PERMISSION_DENIED` |
| `GET /v1/finance/titles/{id}/settlements` com baixa | `200`, valores em centavos e datas em UTC |
| Título sem baixas | `200` com `{"items":[]}` |
| UUID inexistente | `404 FINANCE_REFERENCE_NOT_FOUND` |
| `offset` inválido | `400 VALIDATION_ERROR` |
| Cabeçalho de cache | `Cache-Control: no-store` |
| `limit=1001` | `200`, normalizado por `listLimit` (comportamento pré-existente) |

## 2. Regressão AC-06 na `069f966`

Baixa de R$ 5.000,00 e replay com a mesma `Idempotency-Key`: `201` com o
**mesmo** `payment_id` `01a24960-23e0-7ba2-a691-30a740e29f2e`; o GET de
settlements mostra **uma única baixa**.

## 3. Não provado em hml

Coberto só em integração local (reexecutada pelo Analista no parecer), sem
prova em hml:

1. Ordem empresa antes de tenant na listagem de tetos.
2. Empresa irmã do mesmo tenant oculta.
3. Tenant sem teto devolve lista vazia.
4. Título existente de outro tenant responde `404`.

## 4. Pendências com dono

1. **Fuso na seleção de teto/regra** — a comparação usa `paid_at` cru e o
   offset do timestamp pode mudar o dia civil; pré-existente, exposto pelo GET.
   Dono: Engenheiro Go.
2. **Campos do payment no histórico** — `method`, `reference`,
   `bank_account_id`, `cash_session_id` não aparecem no shape atual. Dono:
   Engenheiro Go.
3. **Contrato de paginação** — `limit`/`offset` sem `next`/`total`/`has_more`;
   `limit` acima de 1000 normaliza para o default 100. Decisão do líder:
   registrar como pendência, sem implementar. Dono: Líder + Engenheiro Go.
4. **QA de concorrência da idempotência** — mesma chave em paralelo, chaves
   diferentes com o mesmo `approval_id` e identidade de idempotência
   incompleta. Dono: QA de Contrato e E2E.
5. **Rollback completo do deploy** — só a borda foi exercitada. Dono:
   Especialista CI/CD e Deploy.

## 5. Atualizado nesta entrega

- O ADR 0058 §8 passa a registrar as duas rotas GET, a permissão
  `finance:read` que as cobre e as decisões de leitura (ordem do teto,
  settlements tenant-wide, shape sem campos do payment e contrato de paginação
  pendente).
