# ADR 0053 — Catálogo em pacote fechado (plano funerário)

Decisão de Ronaldo/Líder Amparius em 01/12/2026, fatia pós-FIN-02A. O desenho
de UX em `docs/design/ux-financeiro-ap-ar-caixa-fluxo-catalogo.md` §4 assume
este contrato de backend sem o definir — esta ADR o define. Mudança
estrutural (regra 7 do AGENTS.md): não copia modelo de outro ERP, deriva do
DER e das tabelas existentes (`catalog.catalog_item`, `catalog.price`,
`funeral.contract`, `funeral.contract_installment`, ADR 0017/0043).

## Contexto

O catálogo hoje resolve preço de **um item** (`ResolveServiceOffer`), restrito
a `catalog_item.kind = 'service'`. O plano funerário precisa vender um
**pacote fechado**: o atendente escolhe um plano, o preço já vem fechado (não
é soma de itens cobrados separadamente), e a lista de itens inclusos é só
leitura na venda. Complemento de Ronaldo: o pacote **não é um tipo de item
novo e isolado** — ele compõe itens que já existem em `catalog.catalog_item`,
podendo misturar natureza **serviço** (ex. cerimonial) e **produto** (ex.
urna, coroa de flores). A composição não pode depender de `kind`.

`funeral.contract_installment` (ADR 0017) referencia só `contract_id`,
`number`, `amount`, `due_date` — nenhuma coluna aponta para item ou pacote.
Portanto o parcelamento não muda de forma nesta ADR; o que muda é só como
`funeral.contract.total_amount` é determinado e documentado na venda.

## Decisão

### 1. Modelo de dados (schema `catalog`)

```sql
CREATE TABLE catalog.package (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT package_tenant_id_uq UNIQUE (tenant_id, id)
);

-- Composição: um pacote tem N itens, cada item é serviço OU produto
-- (catalog.catalog_item.kind decide isso; o pacote não filtra por kind).
CREATE TABLE catalog.package_item (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant (id),
    package_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    quantity integer NOT NULL DEFAULT 1 CHECK (quantity > 0),
    display_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT package_item_tenant_package_fk FOREIGN KEY (tenant_id, package_id)
        REFERENCES catalog.package (tenant_id, id),
    CONSTRAINT package_item_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    CONSTRAINT package_item_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT package_item_package_catalog_uq UNIQUE (tenant_id, package_id, catalog_item_id)
);

-- Preço fechado do pacote por tabela vigente — mesmo desenho de catalog.price,
-- mas o valor é do pacote como um todo, nunca soma dos itens.
CREATE TABLE catalog.package_price (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    package_id uuid NOT NULL,
    list_id uuid NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount >= 0),
    valid_from date NOT NULL,
    valid_to date,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT package_price_validity_ck CHECK (valid_to IS NULL OR valid_to >= valid_from),
    CONSTRAINT package_price_tenant_package_fk FOREIGN KEY (tenant_id, package_id)
        REFERENCES catalog.package (tenant_id, id),
    CONSTRAINT package_price_tenant_list_fk FOREIGN KEY (tenant_id, list_id)
        REFERENCES catalog.price_list (tenant_id, id),
    CONSTRAINT package_price_tenant_id_uq UNIQUE (tenant_id, id)
);

CREATE INDEX package_item_tenant_package_idx ON catalog.package_item (tenant_id, package_id, display_order);
CREATE INDEX package_price_tenant_package_idx ON catalog.package_price (tenant_id, package_id, valid_from);
```

Reaproveita `catalog.price_list` (mesma tabela vigente usada por item único) —
não cria um segundo conceito de tabela de preço. Isolamento por `tenant_id`
igual ao resto do schema; RLS e grants seguem o padrão de `catalog.catalog_item`
(owner/admin/manager escrevem, operador/auditor leem).

### 2. Resolução de preço do pacote

Nova função, espelhando `ResolveServiceOffer` mas sem filtrar por `kind` (o
pacote não é item, então a cláusula `i.kind = 'service'` de `offer.go:54` não
se aplica aqui — não há `i` nenhum na query do pacote):

```go
func (r *Repository) ResolvePackageOffer(ctx context.Context, packageID, listID uuid.UUID, on string) (PackageOffer, error)
```

Mesmas regras de `ResolveServiceOffer`: item/pacote inativo ou fora do tenant
→ `ErrOfferNotFound` (404); mais de um preço vigente na mesma data → erro de
ambiguidade (409); data civil validada da mesma forma. `PackageOffer` carrega
`Package`, `PriceList`, `Price` e a lista de `package_item` resolvida (via
JOIN em `catalog.catalog_item` para nome/kind/unit de cada item incluso) —
é essa lista que a tela CW-14 mostra como "o que está incluso", somente
leitura.

### 3. Snapshot na venda (schema `funeral`) — sem mudar `contract_installment`

`funeral.contract.total_amount` já existe e já é preenchido pelo preço
resolvido na venda (hoje: soma de `contract_item`; com pacote: o valor fechado
de `ResolvePackageOffer`). Não se cria uma segunda fonte de verdade para o
total — `contract.total_amount` continua sendo A fonte, e `contract_installment`
(ADR 0017) continua somando a partir dele sem saber se a origem foi item único
ou pacote.

O que falta é só o **snapshot append-only da origem**, para auditoria e para
a tela mostrar a composição depois da venda (já que o pacote pode mudar de
composição no catálogo depois):

```sql
CREATE TABLE funeral.contract_package (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    contract_id uuid NOT NULL,
    package_id uuid NOT NULL,
    package_name text NOT NULL,
    price_list_id uuid NOT NULL,
    amount numeric(18,2) NOT NULL CHECK (amount >= 0),
    resolved_on date NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT contract_package_tenant_contract_fk FOREIGN KEY (tenant_id, contract_id)
        REFERENCES funeral.contract (tenant_id, id),
    CONSTRAINT contract_package_tenant_catalog_fk FOREIGN KEY (tenant_id, package_id)
        REFERENCES catalog.package (tenant_id, id),
    CONSTRAINT contract_package_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT contract_package_contract_uq UNIQUE (tenant_id, contract_id)
);

-- Composição no momento da venda, independente do item ser servico ou
-- produto; mesma natureza de catalog.package_item, sem FK direta a ela
-- (snapshot sobrevive a mudança futura na composição do pacote).
CREATE TABLE funeral.contract_package_item (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    contract_package_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    item_kind text NOT NULL,
    description text NOT NULL CHECK (length(btrim(description)) > 0),
    quantity integer NOT NULL CHECK (quantity > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT contract_package_item_tenant_cp_fk FOREIGN KEY (tenant_id, contract_package_id)
        REFERENCES funeral.contract_package (tenant_id, id),
    CONSTRAINT contract_package_item_tenant_catalog_fk FOREIGN KEY (tenant_id, catalog_item_id)
        REFERENCES catalog.catalog_item (tenant_id, id),
    CONSTRAINT contract_package_item_tenant_id_uq UNIQUE (tenant_id, id)
);

CREATE TRIGGER contract_package_append_only
    BEFORE UPDATE OR DELETE ON funeral.contract_package
    FOR EACH ROW EXECUTE FUNCTION funeral.reject_mutation();
CREATE TRIGGER contract_package_item_append_only
    BEFORE UPDATE OR DELETE ON funeral.contract_package_item
    FOR EACH ROW EXECUTE FUNCTION funeral.reject_mutation();
```

`item_kind` é copiado de `catalog_item.kind` no momento do snapshot (mesmo
padrão de `funeral.contract_item.item_kind`, que já existe para o caminho de
item único) — a tela não precisa decidir servico/produto, só exibir o que foi
gravado. `contract_package_item` não carrega preço unitário: a regra de UX é
explícita (composição é informativa, preço é do pacote), então não há coluna
de valor a reconciliar contra `contract.total_amount`.

**Mutuamente exclusivo com o caminho de item único**: um contrato tem OU
`funeral.contract_item` (um ou mais) OU exatamente um `funeral.contract_package`
— nunca os dois. O projeto já tem convenção de impor invariante estrutural no
banco (`EXCLUDE USING gist` em `0004_fiscal.sql`, `0019`, `0029`, `0030`) —
deixar essa regra só em handler seria uma regressão desse padrão: qualquer
caminho fora do handler (script de dados, nova rota, correção manual) poderia
violar a regra sem o banco acusar. `EXCLUDE USING gist` não se aplica aqui
porque a exclusão é entre **tabelas diferentes**, não entre linhas que se
sobrepõem na mesma tabela — a ferramenta certa é um trigger `BEFORE INSERT`
em cada uma das duas tabelas, verificando a outra:

```sql
CREATE FUNCTION funeral.enforce_contract_origin_exclusive()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_TABLE_NAME = 'contract_item' THEN
        IF EXISTS (
            SELECT 1 FROM funeral.contract_package cp
            WHERE cp.tenant_id = NEW.tenant_id AND cp.contract_id = NEW.contract_id
        ) THEN
            RAISE EXCEPTION 'contrato % ja tem pacote; nao pode ter item unico', NEW.contract_id
                USING ERRCODE = '23505';
        END IF;
    ELSIF TG_TABLE_NAME = 'contract_package' THEN
        IF EXISTS (
            SELECT 1 FROM funeral.contract_item ci
            WHERE ci.tenant_id = NEW.tenant_id AND ci.contract_id = NEW.contract_id
        ) THEN
            RAISE EXCEPTION 'contrato % ja tem item unico; nao pode ter pacote', NEW.contract_id
                USING ERRCODE = '23505';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER contract_item_origin_exclusive
    BEFORE INSERT ON funeral.contract_item
    FOR EACH ROW EXECUTE FUNCTION funeral.enforce_contract_origin_exclusive();
CREATE TRIGGER contract_package_origin_exclusive
    BEFORE INSERT ON funeral.contract_package
    FOR EACH ROW EXECUTE FUNCTION funeral.enforce_contract_origin_exclusive();
```

Uma `CHECK` com coluna derivada (`contract.item_origin`) foi descartada: exigiria
que `contract_item`/`contract_package` escrevessem em `funeral.contract` a cada
inserção (acoplamento extra, e `contract` já não é tocado por
`contract_item` hoje) só para alimentar um `CHECK` que, de todo jeito, só
teria efeito via trigger. O trigger direto nas duas tabelas filhas é mais
simples e não exige nenhuma coluna nova. `contract_package_contract_uq`
(`UNIQUE (tenant_id, contract_id)` em `contract_package`) já garante **no
máximo um** pacote por contrato; o trigger cobre a exclusão **entre** as duas
tabelas. `ERRCODE = '23505'` (unique_violation) para o handler Go tratar como
409/conflito, igual a qualquer outra violação de unicidade do schema, sem
precisar de um novo mapeamento de erro.

### 4. Contrato HTTP (follow-up, não é parte desta ADR)

Esta ADR fixa o modelo de dados e a função de resolução; o contrato HTTP
(`GET /v1/catalog/packages`, criação de pacote, criação de contrato a partir
de pacote) é implementação seguinte, a cargo do Engenheiro Go/Analista de
Sistemas, espelhando `docs/contracts/catalog-operational-v1.md` e
`docs/contracts/finance-titles-payments-v1.md` (envelope de erro, RBAC,
Idempotency-Key na criação do contrato).

## Consequências

- A exclusão mútua item único/pacote é garantida no banco por trigger
  (`funeral.enforce_contract_origin_exclusive`), não só por handler — qualquer
  caminho de escrita (migração de dados, script, correção manual) é bloqueado
  da mesma forma.
- `funeral.contract_installment` (ADR 0017) não muda de forma — continua
  somando a partir de `contract.total_amount`, que já existia.
- `catalog.catalog_item`, `catalog.price_list` são reaproveitados; nenhuma
  coluna nova neles. `ResolveServiceOffer` não muda — pacote tem sua própria
  função de resolução.
- Contratos já vendidos como item único continuam sem migração retroativa:
  não ganham `contract_package`, continuam só com `contract_item`.
- A ausência de FK entre `funeral.contract_package_item` e
  `catalog.package_item` é deliberada: a composição do pacote pode mudar no
  catálogo depois da venda sem afetar o snapshot do contrato já fechado
  (mesmo raciocínio de `funeral.contract_item` já não referenciar
  `catalog.price`).
- Fica para o Analista de Sistemas/Arquiteto de Platforma: RBAC exato de
  escrita em `catalog.package`/`catalog.package_item`/`catalog.package_price`
  (assumido igual a `catalog.catalog_item` — owner/admin/manager escrevem,
  operador/auditor leem) e o contrato HTTP da seção 4.
