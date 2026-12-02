# ADR 0054 — Centro de custo pertence ao CNPJ

Status: aceito · 01/12/2026 · decisão de Ronaldo na rodada das 13 perguntas
(estoque/RBAC) · precede o ADR 0055 (estoque) · referencia ADRs 0003, 0007,
0024, 0030, 0047, 0048. Revisão do Analista de Sistemas pendente antes da
implementação.

## Contexto

`finance.cost_center` nasceu na migration `0003_finance.sql` com
`UNIQUE (tenant_id, code)` e sem empresa: o código é único no tenant inteiro,
então matriz e filial não podem ter centros com o mesmo nome. Isso contradiz a
forma real do negócio: um mesmo CNPJ tem vários centros de custo, e o centro
sempre pertence a um CNPJ. Ronaldo decidiu em 01/12/2026:

> "Um mesmo CNPJ pode ter vários centros de custo, centro de custo sempre amarrado a cnpj."

O centro de custo também atravessa título (`finance.title`) e movimento de
estoque (ADR 0055), porque serve de base para margem por área (atendimento,
transporte, jazigo, floricultura). Nenhum centro pode ser usado por empresa
diferente da que está no contexto autenticado (`db.WithCompany`, ADR 0048).

Esta ADR é somente desenho: nenhuma migration existente é editada (AGENTS.md
§8) e nenhum código é alterado aqui.

## Decisão

### 1. Chave composta por tenant + CNPJ

Nova migration forward-only, com o próximo número livre em `migrations/`
(hoje `0046`), altera `finance.cost_center`:

```sql
ALTER TABLE finance.cost_center ADD COLUMN company_id uuid;

-- Backfill determinístico (sem inventar empresa):
-- cada centro existente vai para a empresa ativa mais antiga do mesmo tenant.
UPDATE finance.cost_center cc
SET company_id = c.id
FROM identity.company c
WHERE c.tenant_id = cc.tenant_id
  AND c.status = 'active'
  AND c.deleted_at IS NULL
  AND c.id = (
      SELECT c2.id FROM identity.company c2
      WHERE c2.tenant_id = cc.tenant_id
        AND c2.status = 'active'
        AND c2.deleted_at IS NULL
      ORDER BY c2.created_at, c2.id
      LIMIT 1
  );

-- Se algum centro ficou sem empresa, a migration FALHA com erro explícito.
-- Não se cria empresa fictícia para satisfazer a FK (AGENTS.md §1/§8).
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM finance.cost_center WHERE company_id IS NULL) THEN
    RAISE EXCEPTION 'centro de custo sem empresa ativa no tenant; backfill nao pode inventar CNPJ';
  END IF;
END $$;

ALTER TABLE finance.cost_center ALTER COLUMN company_id SET NOT NULL;

ALTER TABLE finance.cost_center
    DROP CONSTRAINT cost_center_tenant_code_uq,
    ADD CONSTRAINT cost_center_tenant_company_code_uq
        UNIQUE (tenant_id, company_id, code),
    ADD CONSTRAINT cost_center_tenant_company_fk
        FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id);

CREATE INDEX cost_center_tenant_company_idx
    ON finance.cost_center (tenant_id, company_id, id);
```

`UNIQUE (tenant_id, code)` é substituída — não mantida como restrição
suplementar: dois CNPJs do mesmo tenant podem usar o mesmo código (ex.
`atendimento`, `transporte`). O `Down` da migration remove apenas o que ela
acrescentou (coluna, constraint, índice e políticas), sem restaurar dados:
forward-only vale para produção; o `Down` existe só para o ciclo Goose local.

### 2. RLS e escopo

A política `finance.cost_center_tenant_isolation` de `0003` já isola por
`app.tenant_id`. A migration acrescenta uma política de empresa:

```sql
CREATE POLICY cost_center_company_isolation ON finance.cost_center
    USING (company_id = current_setting('app.company_id', true)::uuid)
    WITH CHECK (company_id = current_setting('app.company_id', true)::uuid);
```

Consequência prática: toda leitura ou escrita de centro de custo exige
`db.WithCompany` no contexto. Relatórios que cruzam CNPJs não leem esta tabela
diretamente — usam view somente leitura em `reporting` (AGENTS.md §4), sem
`BYPASSRLS`. A política é aditiva à de tenant: as duas valem juntas.

### 3. Uso em título e movimento

`finance.title` ganha `cost_center_id uuid` opcional (FK composta
`(tenant_id, cost_center_id)` para `finance.cost_center`). Título sem centro
continua válido — nenhuma migração retroativa de títulos existentes. Quando o
campo é preenchido, um trigger na mesma transação valida:

```sql
CREATE FUNCTION finance.assert_cost_center_company() RETURNS trigger AS $$
DECLARE v_company uuid;
BEGIN
  IF NEW.cost_center_id IS NULL THEN RETURN NEW; END IF;
  v_company := current_setting('app.company_id', true)::uuid;
  IF v_company IS NULL THEN
    RAISE EXCEPTION 'centro de custo exige empresa no contexto';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM finance.cost_center cc
    WHERE cc.tenant_id = NEW.tenant_id
      AND cc.id = NEW.cost_center_id
      AND cc.company_id = v_company
  ) THEN
    RAISE EXCEPTION 'centro de custo de outra empresa ou tenant';
  END IF;
  RETURN NEW;
END $$ LANGUAGE plpgsql;
```

O mesmo contrato vale para `inventory.stock_movement.cost_center_id` (ADR
0055). Não se cria `company_id` novo em `finance.title`: a empresa já vem do
contexto confiável da autenticação (ADR 0048), e nenhum payload pode informá-la.

Caixa, ledger e conta contábil não ganham centro de custo nesta fatia: o
usuário decidiu o centro para título e movimento de estoque; o resto fica para
fatia posterior, com decisão própria.

### 4. Grants

`amparius_app` já tem `SELECT/INSERT` em `finance.cost_center` desde `0015`; a
nova migration não amplia privilégio. `UPDATE` em `finance.title` para
preencher `cost_center_id` depende do grant existente em `0015` — se a fatia
de implementação constatar que falta, a correção vem em nova migration, nunca
por edição de `0015`.

## Consequências

- centros de mesma empresa não podem repetir código; centros de empresas
  diferentes podem. Nenhum centro é global ao tenant.
- o backfill é determinístico e auditável; se não houver empresa ativa, a
  implantação falha em vez de inventar vínculo.
- leitura de centro de custo sem `company_id` no contexto falha fechado: é a
  mesma regra de `Checker.Check` do entitlement (ADR 0007), aplicada ao dado.
- títulos e movimentos de estoque passam a poder carregar centro de custo
  opcional, sempre da empresa autenticada; a margem por área vira possível
  sem criar segundo conceito de centro.
- nenhuma tabela antiga é apagada e nenhuma migração aplicada é editada.

## Verificação (a anexar na entrega da fatia de dados)

```text
goose -dir migrations postgres '<dsn admin>' validate
goose -dir migrations postgres '<dsn admin>' up
go test ./internal/modules/finance -run 'TestFinanceIntegration' -count=1 -v
```

A prova de integração deve usar `amparius_app` sem `SUPERUSER/BYPASSRLS` e
verificar: (1) mesmo código em duas empresas do mesmo tenant é aceito; (2)
centro da empresa A é invisível e rejeitado no contexto da empresa B; (3)
título com centro de outra empresa falha; (4) título sem centro continua
funcionando; (5) backfill com tenant sem empresa ativa faz a migration falhar
em banco descartável.
