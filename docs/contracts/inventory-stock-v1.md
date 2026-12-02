# Contrato de estoque operacional — v1

Status: vigente desde 2026-12-02 (fatia INV-01C, issue #143).
Escopo: `internal/modules/inventory` (HTTP produtivo) e o evento
`inventory.consumption.requested` v1 na outbox.
Referências: ADR 0055 (estoque operacional v1), `migrations/0047_inventory_schema.sql`,
`docs/contracts/outbox-event-v1.md`.

## 1. Escopo e exclusões

Esta fatia entrega casos de uso Go sobre o schema da INV-01B (#142): entrada
manual, saída manual, ajuste de perda/vencimento, custo médio ponderado móvel
por empresa+item, saída FEFO, idempotência por `Idempotency-Key` e o gancho de
evento `inventory.consumption.requested`.

Fora de escopo: composição automática de kit, baixa automática de estoque,
fiscal/NF-e, conciliação OFX/CNAB, ledger de partidas dobradas e RBAC fino
(permissões `inventory:read`/`inventory:write` são um gate mínimo; o modelo de
papéis completo é a issue #144-#146). CRUD de `warehouse`/`item_setting` não
é exposto nesta fatia: ambos são fixtures administrativas, criadas fora da
jornada online.

## 2. Tenant e empresa

`company_id` e `tenant_id` vêm **sempre** do contexto autenticado
(`db.TenantFromContext`/`db.CompanyFromContext`), nunca do corpo da
requisição. Toda query roda dentro de `database.WithTenantTx`, com RLS ativa
e papel `amparius_app` (`NOSUPERUSER`/`NOBYPASSRLS`).

## 3. Endpoints HTTP

Todas as rotas abaixo exigem autenticação; `POST` exige permissão
`inventory:write`, `GET` exige `inventory:read`. Corpo em JSON estrito (campos
desconhecidos rejeitam a requisição com 400).

| Rota | Descrição |
| --- | --- |
| `POST /v1/inventory/entries` | Entrada manual. Exige `Idempotency-Key`. |
| `POST /v1/inventory/exits` | Saída manual (online: exige `reason`). Exige `Idempotency-Key`. |
| `POST /v1/inventory/adjustments` | Ajuste de perda/vencimento ou achado de estoque. Exige `reason` e `Idempotency-Key`. |
| `POST /v1/inventory/consumption-requests` | Publica o evento `inventory.consumption.requested` v1 (não movimenta saldo). |
| `GET /v1/inventory/movements/{id}` | Lê um movimento pelo id, no tenant do contexto. |
| `GET /v1/inventory/balance?warehouse_id=&catalog_item_id=&lot_id=` | Saldo de um depósito+item(+lote). |
| `GET /v1/inventory/items/{id}/cost` | Custo médio ponderado vigente (centavos) de empresa+item. |

### 3.1 Entrada manual (`POST /v1/inventory/entries`)

```json
{
  "warehouse_id": "uuid",
  "catalog_item_id": "uuid",
  "lot_code": "string, obrigatório se o item for lot_tracked",
  "expires_on": "YYYY-MM-DD, obrigatório se o item exigir validade",
  "pack_quantity": 2,
  "unit_cost_cents": 200,
  "supplier_party_id": "uuid, obrigatório",
  "document_number": "string, obrigatório",
  "occurred_on": "YYYY-MM-DD",
  "cost_center_id": "uuid, opcional"
}
```

Regras:
- `supplier_party_id`, `document_number`, `occurred_on` e `unit_cost_cents > 0`
  são obrigatórios; entrada sem preço falha com `VALIDATION_ERROR` (nunca
  corrompe a média).
- `pack_quantity` é convertido para unidade base multiplicando por
  `item_setting.pack_factor` antes de gravar.
- Item `lot_tracked=true` exige `lot_code`; se o lote ainda não existir, é
  criado com a validade informada. Item `expiry_required=true` exige
  `expires_on` nesse momento.
- A média ponderada móvel é recalculada sobre o saldo da empresa inteira
  (todos os depósitos e lotes), com arredondamento comercial em centavos
  (ADR 0055 §4).

### 3.2 Saída manual (`POST /v1/inventory/exits`)

```json
{
  "warehouse_id": "uuid",
  "catalog_item_id": "uuid",
  "quantity": 5,
  "reason": "string, obrigatório",
  "occurred_on": "YYYY-MM-DD",
  "cost_center_id": "uuid, opcional"
}
```

Regras:
- `reason` é obrigatório na jornada online.
- Saldo insuficiente bloqueia a operação **antes** de qualquer gravação
  (`INSUFFICIENT_BALANCE`, HTTP 409).
- Item `lot_tracked=true` consome por FEFO: validade ascendente, depois
  `created_at`, depois `id`; lotes sem validade entram por último. Um lote
  vencido na data civil de `occurred_on` nunca é selecionado. V1 seleciona um
  único lote com saldo suficiente para a quantidade inteira — não fraciona a
  saída entre lotes.
- Usa a média vigente só para registrar o custo no movimento; nunca altera
  `item_cost`.

### 3.3 Ajuste de perda/vencimento (`POST /v1/inventory/adjustments`)

Mesmos campos da saída, mais `direction` (`in` ou `out`) e `lot_code` (exigido
quando o item é `lot_tracked`, deve referenciar um lote existente). `reason`
é sempre obrigatório. Nunca recalcula a média, em nenhuma direção.

### 3.4 Pedido de consumo (`POST /v1/inventory/consumption-requests`)

```json
{
  "warehouse_id": "uuid",
  "catalog_item_id": "uuid",
  "quantity": 3,
  "reference_type": "funeral.service_order",
  "reference_id": "uuid"
}
```

Não exige `Idempotency-Key` no corpo (uma chave derivada e estável é usada
quando ausente); não movimenta saldo nem altera custo. Publica
`inventory.consumption.requested` v1 na outbox, na mesma transação. A
composição de kit e a baixa efetiva ficam para a fatia de floricultura.

## 4. Idempotência

Toda escrita que move estoque (`entries`, `exits`, `adjustments`) exige o
cabeçalho `Idempotency-Key` (até 200 caracteres). Replay com corpo idêntico
devolve o mesmo movimento (200/201, mesmo payload); a mesma chave com corpo
diferente devolve `409 IDEMPOTENCY_CONFLICT`. A chave é travada por
`pg_advisory_xact_lock` antes de qualquer leitura de saldo/custo, serializando
submissões concorrentes da mesma chave.

## 5. Evento `inventory.consumption.requested` v1

| Campo | Tipo | Observação |
| --- | --- | --- |
| `event_type` | `inventory.consumption.requested` | fixo |
| `event_version` | `1` | |
| `aggregate_type` | `inventory.consumption_request` | |
| `aggregate_id` | uuid | igual a `reference_id` do pedido |
| `payload.warehouse_id` | uuid | |
| `payload.catalog_item_id` | uuid | |
| `payload.quantity` | inteiro | unidade base |
| `payload.reference_type` | string | ex.: `funeral.service_order` |
| `payload.reference_id` | uuid | |
| `payload.company_id` | uuid | |

Payload só contém identificadores opacos e quantidade — sem nome, documento
ou qualquer dado pessoal, conforme `outbox.ValidatePayloadPrivacy`.

## 6. Erros

| Código | HTTP | Causa |
| --- | --- | --- |
| `VALIDATION_ERROR` | 400 | corpo inválido, campo obrigatório ausente, lote/validade incoerente |
| `IDEMPOTENCY_CONFLICT` | 409 | mesma chave, corpo diferente |
| `INSUFFICIENT_BALANCE` | 409 | saldo insuficiente na saída/ajuste |
| `ZERO_COST_BASIS` | 409 | saldo+quantidade da entrada soma zero (não dá pra calcular média) |
| `INVENTORY_REFERENCE_NOT_FOUND` | 404 | movimento/`item_setting` não encontrado no tenant, ou violação de FK (23503) |
| `INVENTORY_CONFLICT` | 409 | violação de unicidade (23505) ou regra de banco (P0001) |
| `INVENTORY_UNAVAILABLE` | 503 | serviço não disponível / erro não classificado |

Nenhuma mensagem de erro expõe SQL crú ou dado pessoal.

## 7. Verificação

```powershell
go test ./internal/modules/inventory -count=1
go vet ./...
go build ./...
```

Teste de integração real (`AMPA_TEST_POSTGRES_DSN` com `amparius_app`
`NOSUPERUSER`/`NOBYPASSRLS`, `AMPA_TEST_POSTGRES_ADMIN_DSN` para fixtures e
cleanup) cobre: fator de embalagem na entrada, FEFO com dois lotes (um
vencido), média ponderada entre duas entradas e uma saída sem alterar a
média, saída bloqueada por saldo insuficiente antes de gravar, idempotência
(replay idêntico e conflito), isolamento por tenant e emissão do evento de
consumo.
