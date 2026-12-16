# ADR 0054 — Centro de custo pertence ao CNPJ

Status: aceito · 01/12/2026 · decisão de Ronaldo na rodada das 13 perguntas
(estoque/RBAC) · precede o ADR 0055 (estoque) · referencia ADRs 0003, 0007,
0024, 0030, 0047, 0048. Revisado pelo Analista de Sistemas em 01/12/2026:
o SQL da migration 0047 foi aprovado e reproduzido de forma independente;
esta ADR foi ajustada ao parecer (política RLS única, índice, grant e
verificação). Nenhuma correção de SQL foi necessária.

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
(hoje `0047`), altera `finance.cost_center`:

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

-- Títulos por centro de custo (margem por área) e checagem da FK referenciante.
CREATE INDEX title_tenant_cost_center_idx
    ON finance.title (tenant_id, cost_center_id)
    WHERE cost_center_id IS NOT NULL;
```

O índice parcial em `finance.title` foi incluído na implementação e confirmado
pelo Analista: os índices anteriores da tabela só começavam por
`(tenant_id, due_date, id)`, então consultas por centro não tinham suporte.
`UNIQUE (tenant_id, code)` é substituída — não mantida como restrição
suplementar: dois CNPJs do mesmo tenant podem usar o mesmo código (ex.
`atendimento`, `transporte`). O `Down` da migration remove apenas o que ela
acrescentou (coluna, constraint, índice e políticas), sem restaurar dados:
forward-only vale para produção; o `Down` existe só para o ciclo Goose local.

### 2. RLS e escopo

**Correção de revisão (01/12/2026).** A política `finance.cost_center_tenant_isolation`
de `0003` é permissiva e `FOR ALL`. Como o PostgreSQL combina políticas
permissivas com **OR**, acrescentar uma política de empresa ao lado da de
tenant deixaria a leitura/escrita cross-company passar — o Analista reproduziu
isso em banco descartável. A migration **substitui** a política de tenant por
uma única política tenant **E** empresa, o mesmo padrão de `0020`/`0021`
(`fiscal_config`/`certificate`):

```sql
DROP POLICY cost_center_tenant_isolation ON finance.cost_center;

CREATE POLICY cost_center_tenant_company_isolation ON finance.cost_center
    USING (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id = current_setting('app.tenant_id')::uuid
        AND company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    );
```

Sem `app.company_id` na transação nenhum centro é visível. Relatórios que
cruzam CNPJs não leem esta tabela diretamente — usam view somente leitura em
`reporting` (AGENTS.md §4), sem `BYPASSRLS`.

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

Em `inventory.stock_movement.cost_center_id` a garantia é por **FK composta**
`(tenant_id, company_id, cost_center_id)` contra
`finance.cost_center (tenant_id, company_id, id)` (ADR 0055, revisada pelo
Analista) — uma FK simples por `(tenant_id, id)` não aplica RLS e permitiria
centro de outra empresa. O trigger acima continua específico de título, onde a
empresa não é coluna da tabela. Não se cria `company_id` novo em
`finance.title`: a empresa já vem do contexto confiável da autenticação
(ADR 0048), e nenhum payload pode informá-la.

Caixa, ledger e conta contábil não ganham centro de custo nesta fatia: o
usuário decidiu o centro para título e movimento de estoque; o resto fica para
fatia posterior, com decisão própria.

### 4. Grants

`amparius_app` já tem `SELECT/INSERT` em `finance.cost_center` desde `0015`; a
migration 0047 não amplia privilégio. `0015` concede apenas `SELECT/INSERT` em
`finance.title`, então o ramo `UPDATE OF cost_center_id` do trigger é hoje
inalcançável pelo papel da aplicação — decisão revisada e mantida: **não
ampliar grant nesta fatia**. O campo é gravado na criação do título e fica
dormente até a fatia de aplicação (issue #147).

Para reclassificar um título existente será preciso escolher explicitamente
entre (a) imutabilidade — correção por estorno/reemissão — ou (b) `GRANT UPDATE
(cost_center_id, updated_at, version)` em migration nova **com trilha
auditada**. `finance.title` não tem tabela de histórico (só bloqueio de
`DELETE` em `0003`), então reclassificação sem trilha violaria AGENTS.md §9.4/§9.5.

## Consequências

- centros de mesma empresa não podem repetir código; centros de empresas
  diferentes podem. Nenhum centro é global ao tenant.
- o backfill é determinístico e auditável; se não houver empresa ativa, a
  implantação falha em vez de inventar vínculo.
- leitura de centro de custo sem `company_id` no contexto retorna **zero
  linhas**, não erro: quem lista centros precisa ter empresa selecionada.
  Escrita sem empresa também é negada por `WITH CHECK`.
- títulos e movimentos de estoque passam a poder carregar centro de custo
  opcional, sempre da empresa autenticada; a margem por área vira possível
  sem criar segundo conceito de centro.
- nenhuma tabela antiga é apagada e nenhuma migração aplicada é editada.

## Verificação (a anexar na entrega da fatia de dados)

```text
goose -dir migrations validate                      # v3.24.3, a mesma do CI
goose -dir migrations postgres '<dsn admin>' up     # prova substantiva: up do zero
goose -dir migrations postgres '<dsn admin>' status
go test ./internal/modules/finance -run 'TestCostCenterCompanyIsolation|TestRepositoryFinanceTenantIsolationAndPaymentBalance' -count=1 -v
```

`validate` checa apenas ordem/duplicidade de arquivos, **não sintaxe SQL**; a
prova real é o `up` do zero em banco descartável. A prova de integração deve
usar `amparius_app` sem `SUPERUSER/BYPASSRLS` e
verificar: (1) mesmo código em duas empresas do mesmo tenant é aceito; (2)
centro da empresa A é invisível e rejeitado no contexto da empresa B; (3)
título com centro de outra empresa falha; (4) título sem centro continua
funcionando; (5) backfill com tenant sem empresa ativa faz a migration falhar
em banco descartável.

## §5. Execução da opção B (FIN-01D / issue #147) — 2026-12-02

Ronaldo decidiu, explicitamente, a opção B descrita acima: reclassificação de
centro de custo em título existente é permitida, mas somente com grant
mínimo e trilha de auditoria completa — nunca alteração silenciosa.

Migration `0054_finance_title_cost_center_reclassify.sql` (forward-only,
`0047` intacta):

- `GRANT UPDATE (cost_center_id, cost_center_reclass_idempotency_key,
  updated_at, version) ON finance.title TO amparius_app` — grant restrito a
  essas 4 colunas; nenhuma outra coluna de `finance.title` recebe `UPDATE`
  nesta fatia. Confirmado empiricamente que grant por coluna não altera
  `has_table_privilege(current_user, 'finance.title', 'UPDATE')` (permanece
  `false`), preservando o contrato de privilégios já coberto por
  `TestRepositoryFinanceTenantIsolationAndPaymentBalance`.
- Coluna nova `cost_center_reclass_idempotency_key` com índice único parcial
  por `(tenant_id, cost_center_reclass_idempotency_key) WHERE ... IS NOT
  NULL` — mesmo padrão de idempotência de `0040` (fechamento de caixa).
- O trigger `finance.assert_cost_center_company()` (de `0047`, disparado em
  `BEFORE INSERT OR UPDATE OF cost_center_id`) já cobre a validação de
  empresa/tenant na reclassificação; nenhuma mudança nele foi necessária.

Trilha de auditoria: reaproveitada a tabela genérica `audit.log` (schema
`audit`, `0033`), sem criar tabela nova. `Repository.ReclassifyTitleCostCenter`
(`internal/modules/finance/repository.go`) grava, na mesma transação da
`UPDATE`, uma entrada `audit.AppendTx` com `action =
"finance.title.cost_center_reclassified"`, `resource_type = "finance.title"`,
`resource_id = <title.id>` e `Detail` contendo `before`/`after`
(`cost_center_id` antigo e novo) e `reason_code` — vocabulário controlado
(`^[a-z][a-z0-9_]{1,63}$`) para nunca carregar texto livre/PII (AGENTS.md
§9.4/§9.5).

Concorrência: otimista por `version` (`UPDATE ... WHERE version = $esperado`),
com `SELECT ... FOR UPDATE` prévio para distinguir "não encontrado" de
"versão divergente" (`ErrVersionConflict`, HTTP 409). Idempotência: chave
obrigatória via header `Idempotency-Key`, com replay do mesmo destino
devolvendo o mesmo resultado sem nova auditoria, e replay com destino
diferente rejeitado (`ErrIdempotencyConflict`, HTTP 409) — mesmo padrão do
fechamento de caixa.

Rota: `PATCH /v1/finance/titles/{id}/cost-center`, permissão
`PermissionFinanceWrite` (reaproveitada; nenhuma permissão nova criada nesta
fatia).

Prova de integração real (`amparius_app` sem `SUPERUSER/BYPASSRLS`) em
`internal/modules/finance/title_cost_center_reclassify_integration_test.go`:
grant restrito a exatamente 4 colunas; criação com/sem centro; rejeição
cross-company na criação e na reclassificação; reclassificação auditada com
`before`/`after`/motivo no `audit.log`; replay idempotente (mesmo destino não
duplica auditoria; destino diferente é conflito); versão divergente é
conflito; concorrência real com duas goroutines disputando a mesma versão
(exatamente 1 sucesso, 1 conflito).

## Ajuste da fronteira do título (#273)

A migração 0081 compara o centro com `NEW.company_id` sob a RLS existente.
A escrita exige empresa ativa igual à do título. Títulos legados sem empresa
ficam com os rótulos nulos e o PATCH retorna `409 FINANCE_COMPANY_MISMATCH`
para um título visível. O preflight em
[scripts/finance](../../scripts/finance/cost_center_company_mismatch_preflight.sql)
somente lista associações divergentes.
