# ADR 0067 — Categorias gerenciais nos títulos

Status: **proposta** — pronta para aceite, aguardando sinal do Líder/Analista
para liberar o Engenheiro Go a iniciar a migration `0079` e o backend.

Referências obrigatórias: [desenho
#272](../design/financeiro-272-categorias-gerenciais.md) (`e3fbf48`, main);
[parecer de desenho](../qa/financeiro-272-categorias-parecer-desenho-2026-12-16.md)
(`f3b5528`/`fc8fb20`); [re-revisão](../qa/financeiro-272-categorias-re-revisao-2026-12-16.md)
(`d2e9ddd`, veredito **aprovado com correções menores**); [ADR
0054](0054-centro-custo-por-cnpj.md) (modelo de `title`/FKs compostas/
auditoria de reclassificação); [ADR 0058](0058-financeiro-ap-ar-caixa-fluxo-plano.md)
(modelo geral de título/parcela); [ADR 0065](0065-escopo-financeiro-cnpj-por-usuario.md)
(escopo financeiro por CNPJ); [ADR 0066](0066-estorno-auditado-baixa-financeiro.md)
(padrão de auditoria/evento/idempotência mais recente); migrations `0003`
(schema `finance`, domínios), `0047` (padrão pré-#261, **superado** para
tabela nova), `0052`/`0071` (hooks de criação de tenant), `0054` (reclassificação
auditada de centro de custo), `0073`/`0074` (escopo financeiro pós-#261, RLS só
por tenant).

Esta ADR é só redação técnica: fecha o que o desenho (§7) deixou em aberto —
SQL dos índices, RLS, trigger, seed/hook, grants, SQLSTATE e contrato. Não
decide regra de negócio nova; onde o desenho já decidiu algo, esta ADR só
confirma e detalha. Nenhum código, migração ou configuração é alterado por
este documento.

## 1. Modelo de dados

### 1.1 `finance.category`

Schema `finance` (já existe desde `0003`). Nome da tabela confirmado:
`finance.category`.

| Coluna | Tipo | Regra |
| --- | --- | --- |
| `id` | `uuid` | PK `DEFAULT public.uuidv7()`; `UNIQUE (tenant_id, id)` para FKs compostas (padrão `finance.account`/`cost_center`) |
| `tenant_id` | `uuid` | `NOT NULL`, `REFERENCES identity.tenant(id)` |
| `company_id` | `uuid` | nullable; `NULL` = categoria global do tenant; preenchida = específica de um CNPJ. **Imutável após criação** (sem `UPDATE` nesta coluna — §4). FK composta `(tenant_id, company_id) REFERENCES identity.company(tenant_id, id)` quando não nula |
| `code` | `text` | `NOT NULL`, `CHECK (code ~ '^[a-z][a-z0-9_]{1,63}$')`; gerado pelo servidor (§2.6 do desenho), nunca recebido do cliente; **imutável** (sem `UPDATE`) |
| `name` | `text` | `NOT NULL`, `CHECK (length(btrim(name)) > 0 AND length(name) <= 80)`; editável |
| `direction_hint` | `text` | `NOT NULL`, domínio `finance_category_direction` (`payable`/`receivable`/`both`); fixado só na criação, **sem `UPDATE`** (decisão do Líder, P3-N1 — corrige a contradição do §2.1 do desenho) |
| `status` | `text` | `NOT NULL DEFAULT 'active'`, domínio `finance_category_status` (`active`/`inactive`) |
| `origin` | `text` | `NOT NULL`, domínio `finance_category_origin` (`seed`/`tenant`); **imutável** (sem `UPDATE`) |
| `display_order` | `integer` | `NOT NULL DEFAULT 0` |
| `version` | `integer` | `NOT NULL DEFAULT 1 CHECK (version > 0)` — concorrência otimista, mesmo padrão de `finance.title`/`cost_center` |
| `created_at` | `timestamptz` | `NOT NULL DEFAULT now()` |
| `updated_at` | `timestamptz` | `NOT NULL DEFAULT now()` |

Checks adicionais:

- `CHECK (company_id IS NOT NULL OR true)` — não há check cruzado novo aqui;
  a relação com `direction_hint` (§1 do desenho) é orientação de UI, não
  restrição de banco.
- `direction_hint` e `origin` usam domínio (`identity.domain_value` +
  `finance.assert_domain_value`, padrão `0003`), não `enum` do Postgres
  (AGENTS.md §3 Go, convenção já usada por `finance.title.direction`).

Nenhuma coluna desta tabela é removível por este desenho; não há `DELETE`
físico (§4).

### 1.2 `finance.title.category_id`

```sql
ALTER TABLE finance.title ADD COLUMN category_id uuid;
ALTER TABLE finance.title ADD COLUMN category_reclass_idempotency_key text;

ALTER TABLE finance.title
    ADD CONSTRAINT title_tenant_category_fk
        FOREIGN KEY (tenant_id, category_id)
        REFERENCES finance.category (tenant_id, id);

CREATE INDEX title_tenant_category_idx
    ON finance.title (tenant_id, category_id)
    WHERE category_id IS NOT NULL;

CREATE UNIQUE INDEX title_tenant_category_reclass_key_uq
    ON finance.title (tenant_id, category_reclass_idempotency_key)
    WHERE category_reclass_idempotency_key IS NOT NULL;
```

Mesmo padrão exato de `cost_center_id`/`cost_center_reclass_idempotency_key`
(migrations `0047`/`0054`). `title.company_id` permanece imutável (sem
`UPDATE` nessa coluna, já confirmado pelo Analista) — não há "trocar a
empresa do título" em nenhum fluxo desta fatia.

## 2. Unicidade (P1-N1) — dois índices únicos parciais

No PostgreSQL, duas linhas com `company_id IS NULL` **não** colidem num
`UNIQUE (tenant_id, company_id, code)` porque `NULL` é sempre distinto de
`NULL`; essa constraint não impede duas categorias globais com o mesmo
`code` no mesmo tenant, nem a reinserção pelo seed. A versão do PostgreSQL em
uso é a **16** (`postgres:16-alpine`, confirmado em `docker-compose.yml` e em
toda a evidência de QA do projeto), que suportaria `NULLS NOT DISTINCT` (já
usada em `migrations/0048_inventory_schema.sql`); mesmo assim, **esta ADR fixa
dois índices únicos parciais**, não `NULLS NOT DISTINCT`, pelos motivos: (a) é
o que o desenho corrigido e a re-revisão do Analista já pedem explicitamente;
(b) dá dois nomes de índice e dois predicados auditáveis, mais fácil de citar
em teste e em `EXPLAIN`; (c) mantém o mesmo padrão dos demais índices parciais
do projeto (`title_tenant_cost_center_idx` etc.), sem introduzir uma sintaxe
nova isolada numa única tabela.

```sql
CREATE UNIQUE INDEX category_tenant_global_code_uq
    ON finance.category (tenant_id, code)
    WHERE company_id IS NULL;

CREATE UNIQUE INDEX category_tenant_company_code_uq
    ON finance.category (tenant_id, company_id, code)
    WHERE company_id IS NOT NULL;

CREATE UNIQUE INDEX category_tenant_global_name_uq
    ON finance.category (tenant_id, lower(name))
    WHERE company_id IS NULL;

CREATE UNIQUE INDEX category_tenant_company_name_uq
    ON finance.category (tenant_id, company_id, lower(name))
    WHERE company_id IS NOT NULL;
```

Geração de `code` (§2.6 do desenho): o Go normaliza o `name` em slug e, em
colisão (capturada pelo `23505` num dos dois índices acima, ou verificada
antes via `SELECT` sob o mesmo lock de criação), acrescenta sufixo numérico
(`_2`, `_3`, ...) até não colidir — inclusive contra os 31 `code`s de seed do
mesmo escopo, que nunca são sobrescritos. Unicidade de `name` é
case-insensitive, reforçada pelos dois índices de `lower(name)` acima
(mensagem de aplicação amigável antes de a constraint rejeitar, mas a
garantia real é o índice, não a validação de aplicação sozinha).

## 3. RLS — só por tenant (padrão pós-#261)

`finance.category` segue o padrão de `0073`/`0074`, **não** o de `0047`:

```sql
ALTER TABLE finance.category ENABLE ROW LEVEL SECURITY;

CREATE POLICY category_tenant_isolation ON finance.category
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
```

Nenhuma política compara `company_id` com `app.company_id`. O escopo de CNPJ
é resolvido **em código**, como `requireTitleScope`/`requireFinanceVisibility`
(módulo `finance`, `scope.go`) já fazem para título — a união
`company_id IS NULL OR company_id = ANY(<CNPJs do escopo resolvido>)` é um
predicado de consulta aplicado pelo repositório Go, nunca uma política RLS
adicional (evita repetir o erro do `0047` que a `0074` já corrigiu).

### 3.1 Trigger de empresa do título

```sql
CREATE OR REPLACE FUNCTION finance.assert_category_company() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE v_category_company uuid;
BEGIN
    IF NEW.category_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT company_id INTO v_category_company
      FROM finance.category
     WHERE tenant_id = NEW.tenant_id AND id = NEW.category_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'categoria inexistente neste tenant'
            USING ERRCODE = 'P0002';
    END IF;
    IF v_category_company IS NOT NULL
       AND v_category_company IS DISTINCT FROM NEW.company_id THEN
        RAISE EXCEPTION 'CATEGORY_COMPANY_MISMATCH: categoria pertence a outra empresa do titulo'
            USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER title_assert_category_company
    BEFORE INSERT OR UPDATE OF category_id ON finance.title
    FOR EACH ROW EXECUTE FUNCTION finance.assert_category_company();
```

Diferença deliberada em relação a `finance.assert_cost_center_company()`
(`0047`): este trigger compara com `NEW.company_id` (a empresa **do título**
sendo gravado), nunca com `current_setting('app.company_id', true)` — o
desenho (§2.3) exige isso explicitamente porque o usuário global pode operar
várias empresas na mesma requisição sem `app.company_id` definido. Título
legado com `company_id IS NULL`: `v_category_company IS NOT NULL AND
IS DISTINCT FROM NULL` é sempre verdadeiro quando a categoria é específica de
CNPJ, então rejeita corretamente (só aceita categoria global, conforme §2.3 do
desenho); categoria global (`v_category_company IS NULL`) nunca é bloqueada,
qualquer `NEW.company_id`.

Esta é a validação de **integridade** (categoria×empresa), separada da
validação de **negócio** (categoria inativa, título cancelado — §6), que roda
no repositório Go antes do `UPDATE`/`INSERT`, sob o lock (§5), para poder
responder com o código HTTP específico do contrato em vez de um erro de
trigger genérico.

## 4. Grants

```sql
GRANT SELECT, INSERT ON finance.category TO amparius_app;
GRANT UPDATE (name, status, version, updated_at) ON finance.category TO amparius_app;
-- Sem UPDATE em code, company_id, tenant_id, direction_hint, id, created_at, origin.
-- Sem DELETE físico.

GRANT UPDATE (category_id, category_reclass_idempotency_key, updated_at, version)
    ON finance.title TO amparius_app;
-- Nenhuma outra coluna de finance.title ganha UPDATE nesta fatia (mesmo
-- padrão restritivo de 0054, que já concedeu cost_center_id/..._key/updated_at/version
-- e nada além).
```

Grant por coluna, exatamente no padrão de `0054_finance_title_cost_center_reclassify.sql`:
o PostgreSQL impõe a imutabilidade de `code`/`company_id`/`origin`/`id`/
`created_at`/`tenant_id`/`direction_hint` em nível de permissão, não só de
código Go — mesmo um bug no handler não consegue gravar nessas colunas porque
o papel `amparius_app` não tem `UPDATE` sobre elas.

## 5. Concorrência — `SELECT ... FOR SHARE`

Tanto `PATCH /titles/{id}/category` (reclassificação) quanto
`POST /titles` com `category_id` no corpo fazem, na mesma transação, antes de
gravar:

```sql
SELECT id, status, company_id
  FROM finance.category
 WHERE tenant_id = $1 AND id = $2
   FOR SHARE;
```

Isso impede que uma desativação concorrente (`PATCH /categories/{id}` com
`status = 'inactive'`, que por sua vez faz `UPDATE ... FOR UPDATE` implícito
na própria linha) complete entre a checagem `status = 'active'` em código e o
`INSERT`/`UPDATE` do título — mesmo padrão de bloqueio leitor-escritor já
usado na baixa de parcela (ADR 0066 §5). Ordem de locks: categoria `FOR
SHARE` é adquirida **antes** do lock de escrita do título (`version`
otimista, sem `FOR UPDATE` explícito na linha do título nesta fatia — a
checagem de `expected_version` no `UPDATE ... WHERE version = $expected` já
serializa); não há outro recurso disputado nesta trava, então não há risco de
deadlock cruzado com o lock de centro de custo (que é sobre linha diferente,
`finance.cost_center`).

Duas reclassificações concorrentes e independentes sobre o **mesmo título**
(categoria e centro de custo) competem pela mesma coluna `version` do
título: a segunda a chegar recebe `409` de versão divergente (código de
conflito existente), não um erro de categoria — comportamento esperado e
documentado aqui (igual ao desenho §2.9), sem necessidade de trigger extra.

## 6. Reclassificação e erros

### 6.1 `PATCH /v1/finance/titles/{id}/category`

Mesmo padrão de `PATCH .../cost-center` (ADR 0054/migration `0054`):
`Idempotency-Key`, `expected_version`, `category_id` (ou `null`),
`reason_code` obrigatório. Reaproveita `category_reclass_idempotency_key`
(§1.2) para o replay idempotente (`UNIQUE (tenant_id, ...)` parcial).

`reason_code` — domínio novo `finance_category_reclass_reason` (mesmo regex
`^[a-z][a-z0-9_]{1,63}$` do centro de custo), valores:

```sql
INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_category_reclass_reason', 'correcao_cadastro', 'Correcao de cadastro'),
    ('finance_category_reclass_reason', 'mudanca_classificacao', 'Mudanca de classificacao'),
    ('finance_category_reclass_reason', 'categoria_desativada', 'Categoria foi desativada'),
    ('finance_category_reclass_reason', 'outro', 'Outro')
ON CONFLICT (domain_code, code) DO NOTHING;
```

Validado por trigger `finance.validate_domains()` (extensão do `ELSIF` de
`0003` para `title` — campo novo opcional não quebra os `ELSIF` existentes)
ou validação de aplicação equivalente; a ADR deixa a escolha de mecanismo
exato (trigger unificado vs. checagem em código) para a implementação, desde
que o domínio exista em `identity.domain_value` e a chamada já no padrão
`assert_domain_value`.

### 6.2 Restrição por estado do título

- **Cancelado**: bloqueado, `409 TITLE_CANCELLED`. Esta validação roda em
  **código** (repositório Go), não em trigger de banco — o handler precisa
  diferenciar `TITLE_CANCELLED` de `CATEGORY_INACTIVE` e de conflito de
  versão, e a checagem de status já acontece sob o mesmo `SELECT` que lê o
  título para o `UPDATE`. Não há guarda de status hoje em
  `ReclassifyTitleCostCenter` (confirmado pelo Analista) — **esta regra é
  nova** para a fatia de categoria e não retroage ao fluxo de centro de
  custo, que seguirá sem bloqueio por status até decisão própria.
- **Pago**: aceito, sem bloqueio.

### 6.3 Mapeamento de SQLSTATE por violação de trigger → HTTP

Seguindo o padrão já em produção (`internal/modules/finance/http.go`,
`cash_batch.go`): trigger `RAISE EXCEPTION` com `ERRCODE` e, quando o código
genérico `P0001` não basta para diferenciar o caso, um marcador textual no
início da mensagem que o Go reconhece por `strings.HasPrefix`/`Contains`,
exatamente como `CASH_BATCH_SESSION_INELIGIBLE` hoje:

| Violação | `ERRCODE`/marcador | Resposta HTTP |
| --- | --- | --- |
| Categoria inexistente no tenant (`assert_category_company`) | `P0002` | `404` (padrão já usado para "não encontrado") |
| Categoria de empresa diferente da do título (`assert_category_company`) | `P0001` + marcador `CATEGORY_COMPANY_MISMATCH` | **422 VALIDATION_ERROR** (§2.4 do desenho; hipótese a confirmar contra o handler real do centro de custo antes do código — ver "Achado" abaixo) |
| `code`/`company_id`/`origin`/`direction_hint` alvo de `UPDATE` indevido | `42501` (grant negado pelo PostgreSQL, sem trigger) | `500` interno (bug de código; nunca deveria chegar ao banco, pois o handler Go não deve montar esse `UPDATE`) |
| `name` duplicado no escopo (índice único) | `23505`, `ConstraintName` = `category_tenant_global_name_uq`/`category_tenant_company_name_uq` | `409 VALIDATION_ERROR`/mensagem "já existe categoria com este nome" — ver nota abaixo |
| `code` duplicado no escopo (índice único, corrida de geração) | `23505`, `ConstraintName` = `category_tenant_global_code_uq`/`category_tenant_company_code_uq` | repositório gera novo sufixo e tenta de novo (retry interno, nunca propaga 409 ao cliente por causa só do `code`, que é interno) |
| Categoria `inactive` referenciada em criação/reclassificação | checagem em **código**, sob o `FOR SHARE` (§5), não em trigger | `409 CATEGORY_INACTIVE` |
| Título cancelado em reclassificação | checagem em **código** (§6.2) | `409 TITLE_CANCELLED` |
| `reason_code` ausente/fora do domínio | validação de aplicação (ou trigger de domínio, §6.1) | `400 VALIDATION_ERROR` |

**Achado/questão (não decidida por esta ADR):** o desenho (§2.4) fixa `422
VALIDATION_ERROR` para categoria de empresa diferente da do título, mas
registra que é "hipótese a confirmar pelo Go contra o handler real do centro
de custo" — não verifiquei o handler real de
`ReclassifyTitleCostCenter`/`CreateTitle` nesta ADR (fora do escopo de
redação documental, exige leitura de código que a implementação fará). Se o
handler equivalente do centro de custo usa outro código HTTP para o caso
análogo (categoria/centro de outra empresa), **o Engenheiro Go ajusta a
tabela acima na implementação e documenta o ajuste no PR**, sem que isso
exija nova ADR — é detalhe de mapeamento, não de modelo.

## 7. Seed — tenants existentes e novos (P1-3/P2-N3)

### 7.1 Fonte única das 31 categorias

Única fonte de verdade: uma função SQL, chamada tanto pelo backfill da
migration quanto pelo hook de tenant novo — nunca duas listas divergentes.

```sql
CREATE OR REPLACE FUNCTION finance.seed_categories(p_tenant_id uuid)
RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO finance.category
        (tenant_id, company_id, code, name, direction_hint, status, origin, display_order)
    VALUES
        (p_tenant_id, NULL, 'salarios_encargos', 'Salarios e encargos', 'payable', 'active', 'seed', 10),
        (p_tenant_id, NULL, 'aluguel', 'Aluguel', 'payable', 'active', 'seed', 20),
        -- ... as 31 linhas da §1 do desenho (financeiro-272-categorias-gerenciais.md),
        -- copiadas literalmente (code, name, uso -> direction_hint, order),
        -- sem reescrever a taxonomia aqui.
        (p_tenant_id, NULL, 'refrigeracao_conservacao', 'Refrigeracao e conservacao', 'payable', 'active', 'seed', 430)
    ON CONFLICT (tenant_id, code) WHERE company_id IS NULL DO NOTHING;
END;
$$;
```

O `ON CONFLICT (tenant_id, code) WHERE company_id IS NULL` usa o predicado do
índice parcial `category_tenant_global_code_uq` (§2) como alvo — a sintaxe
exigida pelo PostgreSQL para resolver conflito contra um índice parcial
(`DO NOTHING` sem lista de colunas de atualização, porque uma categoria já
renomeada/desativada pelo tenant nunca é restaurada). A migration grava as 31
linhas completas (code/name/direction_hint/display_order) dentro da função,
copiadas do desenho §1; esta ADR não reproduz a tabela inteira para não
divergir de dois lugares — a migration é a fonte executável, o desenho é a
fonte de produto.

### 7.2 Backfill em tenants existentes

```sql
-- +goose StatementBegin
DO $$
DECLARE v_tenant record;
BEGIN
    FOR v_tenant IN SELECT id FROM identity.tenant LOOP
        PERFORM finance.seed_categories(v_tenant.id);
    END LOOP;
END $$;
-- +goose StatementEnd
```

Roda como owner da migration (bypassa RLS por ser dono do schema, não por
privilégio de aplicação — mesmo padrão de `0047`/`0052`), para inserir em
nome de todos os tenants de uma vez. Idempotente pelo índice parcial: rodar
de novo (reexecução de correção futura) não duplica nem restaura categoria
renomeada/desativada.

### 7.3 Tenant novo — hook síncrono na criação (não GET preguiçoso)

A re-revisão (P2-N3) recomenda hook de onboarding em vez de semeadura
preguiçosa na primeira leitura, porque a preguiçosa faria um `GET`
(`finance:read`) escrever e exigiria lidar com concorrência numa rota de
leitura. **Esta ADR fixa o hook síncrono**, reaproveitando o padrão já
existente em `identity.seed_rbac_groups` (migrations `0052`/`0071`): toda
função que cria `identity.tenant` chama, na mesma transação, a semeadura.
Hoje são duas funções (`identity.create_onboarding`, migration `0052`, e
`identity.create_onboarding_without_company`, migration `0071`); ambas já
fazem `PERFORM identity.seed_rbac_groups(v_tenant_id);` logo após o
`INSERT INTO identity.tenant`. A migration `0079` adiciona, no mesmo ponto
das duas funções (via `CREATE OR REPLACE FUNCTION`, forward-only — não edita
`0052`/`0071`, redefine a função com o corpo + a nova chamada):

```sql
PERFORM finance.seed_categories(v_tenant_id);
```

Isso garante: uma única fonte (`finance.seed_categories`) chamada tanto pelo
backfill (§7.2) quanto pelo hook (uma vez por tenant novo, na mesma transação
de criação — tenant não fica, nem por um instante, sem as 31 categorias);
nenhuma escrita em rota de leitura; nenhuma duplicação de lista entre
migration e código Go.

### 7.4 Prova exigida

Teste de integração com pelo menos 2 tenants: criar os dois via
`identity.create_onboarding`/`..._without_company`, cada um recebe as 31
categorias; rodar `finance.seed_categories` de novo no mesmo tenant não
duplica (prova pelo índice parcial, com `COUNT(*) = 31` antes e depois);
renomear/desativar uma categoria e rodar o seed de novo não a restaura.

## 8. Matriz de permissão e SQLSTATE (§2.5 do desenho)

Sem permissão nova: `finance:read`/`finance:write`, mais a leitura de
`finance_scope` do usuário (já existente desde a `0073`) para a regra de
mutação de categoria global.

| Caso | Código | HTTP |
| --- | --- | --- |
| `finance:read` ausente | `PERMISSION_DENIED` | 403 |
| `finance:write` presente, `finance_scope = restricted` tentando mutar categoria **global** | `FINANCE_SCOPE_DENIED`/`ErrFinanceScopeDenied` | 403 |
| Alvo (categoria ou título) fora do escopo de visibilidade do usuário restrito (categoria/título de CNPJ C quando só tem A+B) | `FINANCE_REFERENCE_NOT_FOUND`/`ErrNotFound` | 404 |
| Referência a categoria/título de outro tenant | `FINANCE_REFERENCE_NOT_FOUND` | 404 |
| Incoerência entre referências (categoria×título de escopos que não se sobrepõem, mesmo dentro do alcance do usuário) | `FINANCE_SCOPE_DENIED`/`ErrFinanceScopeDenied` | 403 |

Esta tabela só confirma, em termos de erro de contrato, a matriz já fechada
no desenho §2.5/§3; nenhuma regra nova. 403 nunca é usado para "fora de
escopo" (reservado às duas situações acima); 404 é sempre a resposta para
alvo fora de visibilidade, tratando-o como opaco — mesmo padrão de
`requireTitleScope`.

## 9. Auditoria

Toda mutação de categoria (criar/renomear/desativar/reativar) grava
`audit.AppendTx` na mesma transação (padrão ADR 0066 §6, sem `note` livre
nesta fatia pois não há campo de nota no formulário de categoria — §4.3 do
desenho não lista nota):

- `action`: `finance.category.created` / `finance.category.renamed` /
  `finance.category.deactivated` / `finance.category.reactivated`.
- `resource_type = "finance.category"`, `resource_id = category_id`.
- `detail`: `tenant_id`, `company_id` (ou `null`), `code`, `before`/`after` de
  `name`/`status` conforme a ação, autor (`uuid` do principal), `version`.
  Sem PII (categoria não referencia pessoa).

Reclassificação de título em `finance.title.category_reclassified`
(`resource_type = "finance.title"`), `before`/`after` de `category_id`,
`reason_code`, autor, data — mesmo padrão do centro de custo (ADR 0054).

Evento de outbox: **fora desta fatia**. O desenho não pede evento de
categoria (§2.10 não lista publicação na outbox); só `audit.log`. Se um
consumidor futuro precisar de `finance.category.*` como evento versionado,
é mudança de contrato nova, não implícita aqui.

## 10. Contrato HTTP

### 10.1 Categorias

- `GET /v1/finance/categories?company_id=&status=` — `finance:read`; união de
  escopo do §3; resposta paginada com `id`, `company_id` (`null` = global),
  `code`, `name`, `direction_hint`, `status`, `display_order`, `version`.
- `POST /v1/finance/categories` — `finance:write` (+ `finance_scope = global`
  se `company_id` for `null` no corpo); `Idempotency-Key` obrigatório; corpo
  `{name, direction_hint, company_id}` (`company_id` omitido/`null` = global,
  só aceito para quem tem escopo global); resposta `201` com a categoria
  criada (`code` gerado pelo servidor); replay idempotente com mesmo corpo
  devolve a mesma categoria; corpo diferente → `409 IDEMPOTENCY_CONFLICT`.
- `PATCH /v1/finance/categories/{id}` — `finance:write` (+ regra de escopo
  global do §8); corpo `{name?, status?, expected_version}`; nunca aceita
  `direction_hint`, `code`, `company_id`, `origin` (ausência de grant torna
  qualquer tentativa um erro de implementação, não um caminho possível em
  produção). Resposta `200` com a categoria atualizada; `409
  VERSION_CONFLICT` em `expected_version` divergente.
- Reativar é o mesmo `PATCH` com `status = 'active'` — não há endpoint
  separado (o desenho §4.3 trata como ação simétrica, não como rota própria).
- **Não há `DELETE`** — grants não incluem `DELETE` (§4); desativar é a única
  forma de remoção lógica.

### 10.2 Título

- `POST /v1/finance/titles`: ganha `category_id` opcional no corpo;
  fingerprint da `Idempotency-Key` passa a incluir `category_id` (replay com
  `category_id` diferente → `409 IDEMPOTENCY_CONFLICT`, mesmo padrão de
  qualquer campo que mude o resultado esperado).
- `PATCH /v1/finance/titles/{id}/category`: `Idempotency-Key`,
  `expected_version`, `category_id` (ou `null`), `reason_code` obrigatório
  (§6.1). Resposta `200` com o título atualizado (`category_id`,
  `category_name` resolvidos).
- `GET /v1/finance/titles`/detalhe: ganham `category_id` e `category_name`
  (resolvidos no servidor, `JOIN` interno ao schema `finance`, permitido por
  AGENTS.md §4 — mesmo schema, não é módulo diferente).

### 10.3 Histórico de categoria (P3-N2)

**Decisão desta ADR: fora desta fatia.** O desenho (§4.5) deixa a seção
"Histórico de categoria" sem contrato definido e pede à ADR decidir se entra
ou fica placeholder. Como não existe hoje nenhum endpoint de leitura genérico
de `audit.log` por `resource_id` (confirmado: não encontrei rota
`GET /audit` ou equivalente em `internal/modules` além de escrita via
`audit.AppendTx`), expor histórico exigiria desenhar esse endpoint genérico
primeiro — escopo maior que "categorias nos títulos". A tela de detalhe do
título **não** ganha a seção "Histórico de categoria" nesta fatia; o
Frontend não deve esperar contrato de histórico. Fica registrado como fatia
futura (mesma lista de "fora do escopo" do §2 do desenho).

## 11. Observabilidade, LGPD e rollback

- **Log estruturado**: sem PII (categoria não tem dado de pessoa); IDs,
  `code`, `reason_code`, autor (`uuid`), timestamps.
- **Métrica**: contador de mutações de categoria (criada/renomeada/
  desativada/reativada) e de reclassificações de título, sem rótulo de alta
  cardinalidade (nome de categoria fica de fora do rótulo; usar `tenant_id`
  só se já for prática corrente, caso contrário omitir), seguindo o padrão
  do ADR 0047/0058/0066.
- **Trace**: `trace_id`/`correlation_id` capturados por `audit.AppendTx`,
  mesmo mecanismo das demais mutações financeiras.
- **LGPD**: `finance.category` não armazena dado de cliente, familiar ou
  falecido; nenhuma máscara adicional necessária.
- **Forward-only**: migração nova `0079_finance_category.sql`; `0003`,
  `0047`, `0052`, `0054`, `0071`, `0073`, `0074` não são editadas. `Down`
  reverte na ordem inversa (trigger/função, índices, FK, coluna de título,
  tabela, grants, domínio) — mesma ressalva do ADR 0066 §8: em produção, não
  derrubar `finance.category` com dado real gravado; o `Down` serve para
  desenvolvimento.

## 12. Critérios de aceite

Os 21 critérios testáveis do desenho (§5 de
`financeiro-272-categorias-gerenciais.md`) são a referência oficial de
aceite desta fatia; esta ADR não os reescreve. Esta ADR fecha, adicionalmente,
a prova de §7.4 (seed em ≥2 tenants via hook de criação) e a confirmação de
SQLSTATE/HTTP do §6.3/§8, que os critérios 7, 8, 9, 9-A e 12 já cobrem no
nível de comportamento observável.

## 13. Achados/questões registrados (não decididos por esta ADR)

1. **Código HTTP de "categoria de outra empresa do título" (§2.4 do desenho,
   §6.3 aqui):** fixado como `422 VALIDATION_ERROR` por hipótese do desenho,
   não verificado contra o handler real do centro de custo. Se divergir, o
   Engenheiro Go ajusta na implementação e registra no PR — não bloqueia o
   início do código.
2. **Mecanismo de validação de `reason_code` (trigger de domínio unificado vs.
   checagem em código):** ambos atendem à regra; a implementação escolhe o
   que for mais simples de testar no caminho real de
   `ReclassifyTitleCategory`, análogo ao que já existe para centro de custo.
3. **NEEDS INPUT 2/3 do desenho (§6):** segregação de permissão de
   cadastrar×reclassificar categoria, e migração de alcance (global↔CNPJ) de
   categoria já criada — ambos têm default proposto no desenho (manter
   `finance:write` único; "criar nova e desativar a antiga" como único
   caminho) e **não bloqueiam** esta ADR nem o início do código; ficam para
   decisão de Ronaldo durante ou depois da implementação, sem redesenho de
   modelo.

## 14. Verificação desta entrega

Lidos: `AGENTS.md`; desenho `docs/design/financeiro-272-categorias-gerenciais.md`
(`e3fbf48`); pareceres `docs/qa/financeiro-272-categorias-parecer-desenho-2026-12-16.md`
e `docs/qa/financeiro-272-categorias-re-revisao-2026-12-16.md`; ADRs `0054`,
`0058`, `0065`, `0066`; migrations `0003`, `0047`, `0052`, `0054`, `0071`,
`0073`, `0074`; código `internal/modules/finance/http.go`,
`cash_batch.go`, `cash_session.go`, `cash_point.go`, `payment_threshold.go`,
`settlement_repository.go` (padrões de mapeamento `pgconn.PgError`→HTTP e de
grant por coluna); confirmação de versão do PostgreSQL (`postgres:16-alpine`
em `docker-compose.yml`/`deploy/staging/docker-compose.yml`/CI) e de uso
existente de `NULLS NOT DISTINCT` em `migrations/0048_inventory_schema.sql`
(não adotado aqui, por decisão explícita do §2).

Não verificado (fora do escopo de redação documental, fica para a
implementação): handler real de `ReclassifyTitleCostCenter`/`CreateTitle`
contra o código HTTP exato de empresa divergente (achado 1, §13); existência
de endpoint genérico de leitura de `audit.log` por `resource_id` (confirmei
apenas a ausência de rota equivalente nos módulos lidos, não uma varredura
completa do repositório); nenhum teste ou migração foi executado — esta ADR
é só redação técnica, sem código.
