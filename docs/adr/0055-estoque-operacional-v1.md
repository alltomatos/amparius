# ADR 0055 — Estoque operacional v1: depósito, lote, custo médio e baixa

Status: aceito · 01/12/2026 · decisões de Ronaldo na rodada das 13 perguntas ·
depende do ADR 0054 (centro de custo por CNPJ) · referencia ADRs 0003, 0004,
0009, 0024, 0027, 0028, 0043, 0053. Revisado pelo Analista de Sistemas em
01/12/2026: três defeitos bloqueantes corrigidos nesta revisão (CHECK com
subconsulta em `stock_lot`, PK que impunha `lot_id NOT NULL` em `stock_balance`
e FK de centro de custo que não aplicava RLS) antes de liberar a implementação.

## Contexto

O Amparius já tem catálogo operacional (`catalog.catalog_item`, ADR 0043),
pacotes fechados (ADR 0053), títulos/pagamentos/caixa em `finance` (ADR 0047)
e relay offline com fila monotônica e reconciliação (ADR 0027/0028). Não tem
estoque: nem saldo por depósito, nem lote/validade, nem custo de saída, nem
baixa por consumo de serviço. O roadmap (Fase 2) prevê floricultura com lote;
a espinha dorsal financeira depende do custo para margem por serviço e por
centro de custo.

Ronaldo respondeu, em 01/12/2026, sete decisões de estoque:

1. saldo na unidade base; fator de embalagem na entrada; decimal só para
   peso/volume;
2. lote por item (flag), validade obrigatória quando ligada, saída FEFO;
3. custo de saída por média ponderada móvel;
4. entrada manual com fornecedor (`party`), documento/número, data e preço —
   pronta para XML de NF-e de entrada depois;
5. saída manual + ajuste (perda/vencimento), com gancho de evento para
   consumo por serviço; composição automática de arranjo/kit fica para a
   fatia de floricultura;
6. vários depósitos por loja; cada movimento pode levar centro de custo;
7. saldo insuficiente: online bloqueia; offline permite com marcação e
   reconciliação depois.

Nenhuma regra fiscal é inferida aqui: entrada manual não cria NCM, CST,
cClassTrib ou alíquota. Fiscal não se estima (AGENTS.md §1).

## Decisão

### 1. Módulo e depósitos

Novo módulo `inventory`, schema próprio `inventory` (AGENTS.md §4), previsto
em `docs/ENGINEERING.md`. O módulo não lê tabela de outro diretamente: usa
`catalog` por serviço público/evento e `finance` pelo centro de custo validado
no contexto (ADR 0054). Nenhum `JOIN` entre schemas em código de módulo.

```sql
CREATE TABLE inventory.warehouse (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    company_id uuid NOT NULL,
    code text NOT NULL,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT warehouse_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT warehouse_tenant_company_code_uq UNIQUE (tenant_id, company_id, code),
    CONSTRAINT warehouse_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);
```

Uma empresa (CNPJ) pode ter vários depósitos; um depósito pertence a exatamente
uma empresa. Não existe depósito global do tenant.

### 2. Item e unidade base

`catalog.catalog_item` é reaproveitado — não se cria segundo cadastro de
produto. A configuração de estoque por item fica em `inventory.item_setting`:

```sql
CREATE TABLE inventory.item_setting (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_tracked boolean NOT NULL DEFAULT false,
    expiry_required boolean NOT NULL DEFAULT false,
    pack_factor integer NOT NULL DEFAULT 1 CHECK (pack_factor > 0),
    unit_base text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    CONSTRAINT item_setting_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT item_setting_tenant_item_uq UNIQUE (tenant_id, company_id, catalog_item_id),
    CONSTRAINT item_setting_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT item_setting_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    CONSTRAINT item_setting_expiry_ck CHECK (expiry_required = false OR lot_tracked = true)
);
```

Saldo sempre em `unit_base`, inteiro, na menor unidade comercialmente
relevante: `un` para urna/luvas, `g` para peso, `ml` para volume, e assim por
diante. A conversão de `catalog_item.unit` para `unit_base` usa `pack_factor`
na **entrada**: uma caixa de 50 luvas gera 50 unidades base. O "decimal só
para peso/volume" é resolvido na borda de digitação (`1,5 kg` → `1500 g`,
`2,25 l` → `2250 ml`); o banco guarda inteiro, sem `float` e sem coluna
decimal de quantidade. Nenhum arredondamento é inventado no motor: se a
conversão não fecha em inteiro, a entrada falha e o operador corrige a
embalagem.

### 3. Lote, validade e FEFO

```sql
CREATE TABLE inventory.stock_lot (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_code text NOT NULL,
    expires_on date,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_lot_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT stock_lot_tenant_item_code_uq UNIQUE (tenant_id, company_id, catalog_item_id, lot_code)
);

-- Correção de revisão (Analista, 01/12/2026): CHECK com subconsulta é
-- ilegal no PostgreSQL ("cannot use subquery in check constraint").
CREATE FUNCTION inventory.assert_lot_expiry() RETURNS trigger AS $$
BEGIN
    IF NEW.expires_on IS NULL THEN RETURN NEW; END IF;
    IF NOT EXISTS (
        SELECT 1 FROM inventory.item_setting s
        WHERE s.tenant_id = NEW.tenant_id
          AND s.company_id = NEW.company_id
          AND s.catalog_item_id = NEW.catalog_item_id
          AND s.expiry_required = true
    ) THEN
        RAISE EXCEPTION 'lote com validade exige item_setting.expiry_required';
    END IF;
    RETURN NEW;
END $$ LANGUAGE plpgsql;

CREATE TRIGGER stock_lot_expiry_guard
    BEFORE INSERT OR UPDATE OF expires_on ON inventory.stock_lot
    FOR EACH ROW EXECUTE FUNCTION inventory.assert_lot_expiry();
```

O trigger valida `item_setting` do mesmo tenant+empresa+item; `expiry_required
= false` com `expires_on` preenchido falha. `lot_tracked = true` exige lote em
toda entrada e saída; `expiry_required = true` exige `expires_on` e impede
consumo de lote vencido. Saída FEFO: ordenar
por `expires_on` ascendente, depois `created_at`, depois `id`; lote sem
validade entra depois dos demais. Item sem `lot_tracked` usa uma linha de
saldo sem lote (`lot_id NULL`) e não tem validade. A checagem de validade é
feita na data civil de competência da operação, não em `now()` — a mesma
disciplina de tabela datada do motor fiscal.

### 4. Saldo e custo médio ponderado móvel

```sql
CREATE TABLE inventory.stock_balance (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    company_id uuid NOT NULL,
    warehouse_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_id uuid,
    quantity integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_balance_tenant_id_uq UNIQUE (tenant_id, id),
    -- Correção de revisão: PK com lot_id o tornava NOT NULL, contradizendo
    -- "saldo sem lote". PostgreSQL 16 aceita NULLS NOT DISTINCT.
    CONSTRAINT stock_balance_scope_uq UNIQUE NULLS NOT DISTINCT
        (tenant_id, warehouse_id, catalog_item_id, lot_id),
    CONSTRAINT stock_balance_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT stock_balance_warehouse_fk FOREIGN KEY (tenant_id, warehouse_id)
        REFERENCES inventory.warehouse (tenant_id, id)
);

CREATE TABLE inventory.item_cost (
    tenant_id uuid NOT NULL,
    company_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    average_cost numeric(18,2) NOT NULL CHECK (average_cost >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, company_id, catalog_item_id),
    CONSTRAINT item_cost_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);
```

Custo por empresa + item, não por depósito nem por lote: um número auditável
por item. Entrada de `q` unidades a `c` recompensa
`média = (média_anterior * saldo_anterior + q * c) / (saldo_anterior + q)`,
com `numeric(18,2)` e arredondamento comercial em centavos na saída. Saída
usa a média vigente e **não** altera a média. Ajuste de perda/vencimento é
saída por essa mesma média, com motivo obrigatório. A média nunca é
recalculada para trás: nem entrada, nem ajuste reescrevem movimento já
gravado.

### 5. Movimento e idempotência

```sql
CREATE TABLE inventory.stock_movement (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    company_id uuid NOT NULL,
    warehouse_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    lot_id uuid,
    kind text NOT NULL,            -- in | out | adjustment
    direction text NOT NULL,       -- in | out
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_cost numeric(18,2),
    cost_center_id uuid,
    supplier_party_id uuid,        -- somente em kind = in
    document_number text,          -- somente em kind = in
    occurred_on date NOT NULL,
    reason text,                   -- obrigatório em adjustment
    idempotency_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_movement_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT stock_movement_tenant_idem_uq UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT stock_movement_warehouse_fk FOREIGN KEY (tenant_id, warehouse_id)
        REFERENCES inventory.warehouse (tenant_id, id),
    CONSTRAINT stock_movement_cost_center_fk FOREIGN KEY (tenant_id, company_id, cost_center_id)
        REFERENCES finance.cost_center (tenant_id, company_id, id)
);

-- Correção de revisão: uma FK simples (tenant_id, cost_center_id) não aplica
-- RLS e aceitaria centro de outra empresa. A FK composta exige esta unicidade;
-- a constraint entra na migration 0048 (esta migration de estoque), sem editar a 0047.
ALTER TABLE finance.cost_center
    ADD CONSTRAINT cost_center_tenant_company_id_uq UNIQUE (tenant_id, company_id, id);
```

Toda movimentação usa `Idempotency-Key` persistida (AGENTS.md §3/§4, padrão
de `finance.payment`): replay idêntico devolve o movimento original, chave
reutilizada com conteúdo diferente retorna `409`. Entrada manual exige
fornecedor existente em `party` (ADR 0044), documento/número, data e preço;
campos ficam preparados para XML de NF-e de entrada depois, sem inventar
código fiscal agora. Saída manual e ajuste usam `reason` obrigatório; o
gancho de evento para consumo por serviço assina `funeral.service_order` ou
evento de pacote e publica `inventory.consumption.requested` v1 — assinatura
e composição automática de kit ficam para a fatia de floricultura (decisão 5).

Toda tabela `inventory.*` tem `tenant_id` e uma **única política de RLS
tenant+empresa** (não duas aditivas — políticas permissivas se combinam com
`OR` no PostgreSQL, como corrigido na ADR 0054), índices começando por
`(tenant_id, company_id, ...)`, grants mínimos a `amparius_app` e nenhum
`DELETE`: saídas são novos movimentos, nunca apagão de histórico. O
`company_id` do movimento vem do contexto autenticado, nunca do payload.

### 6. Offline e reconciliação

O relay ganha um tipo novo no contrato `docs/contracts/relay-operations-v1.md`
sem mudar o formato do envelope: basta aceitar um novo valor de `kind`.

| `kind` | Payload obrigatório | Regra |
|---|---|---|
| `stock_movement` | `warehouse_id`, `catalog_item_id`, `direction`, `quantity`, `lot_id` opcional, `cost_center_id` opcional | `quantity` inteiro > 0; sem PII; sem preço estimado |

- **Online**: o serviço valida saldo e bloqueia `out` insuficiente com erro
  explícito, antes de gravar qualquer coisa.
- **Offline**: o relay aceita a operação na fila monotônica, grava o movimento
  local com `origin_node` e marca `insufficient_balance = true`; a venda não
  para. Na sincronização, o servidor compara com o saldo autoritativo: se
  ainda faltar, cria `ReviewTask` tenant-scoped (padrão ADR 0028), sem
  last-write-wins silencioso em dinheiro ou estoque. Se o saldo foi
  reconstituído por outra operação idempotente, a operação é reaplicada uma
  vez e marcada como reconciliada.

Nenhum movimento offline carrega XML, tributo ou alíquota. Chave de dado
pessoal no payload continua recusada com `400`.

## Consequências

- saldo é por empresa/depósito/item/lote; uma loja pode ter vários depósitos;
  centro de custo é opcional e sempre do CNPJ autenticado (ADR 0054).
- lote e validade são por item, não globais; saída FEFO e itens sem lote
  coexistem sem second class de cadastro.
- custo é um número por empresa+item, recalculado só na entrada; saída e
  ajuste leem, nunca reescrevem.
- composição de kit, consumo automático completo, contabilidade/SPED,
  conciliação OFX e abertura/fechamento de período não entram nesta fatia.
- NF-e de entrada e integração fiscal permanecem adiadas; a coluna de
  documento é só referência opaca informada pelo operador.

## Verificação (a anexar na entrega)

```text
goose -dir migrations postgres '<dsn admin>' validate
goose -dir migrations postgres '<dsn admin>' up
go test ./internal/modules/inventory -count=1 -v
cargo test --manifest-path relay/Cargo.toml stock_movement
```

Evidência mínima: FEFO com dois lotes e um vencido; média ponderada após duas
entradas e uma saída; entrada com fator de embalagem; replay de
`Idempotency-Key`; saldo negativo online bloqueado; saldo negativo offline
marcado e gerando `ReviewTask` na reconciliação; isolamento entre duas
empresas do mesmo tenant e entre tenants, com `amparius_app`
`NOSUPERUSER/NOBYPASSRLS`.
