# ADR 0067 — Categorias gerenciais nos títulos

Status: **proposta (revisão 2)** — corrige os achados P1/P2/P3 do
[parecer da ADR](../qa/financeiro-272-adr0067-parecer-2026-12-16.md) (`5f2398c`,
veredito **aprovado com correções**); aguardando nova revisão do Analista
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

Checks adicionais (P3-1 — removido o `CHECK` no-op que constava aqui antes;
não há check cruzado entre `company_id` e `direction_hint` nesta fatia, a
relação do §1 do desenho é só orientação de UI):

- `direction_hint` e `origin` usam domínio (`identity.domain_value` +
  `finance.assert_domain_value`, padrão `0003`), não `enum` do Postgres
  (AGENTS.md §3 Go, convenção já usada por `finance.title.direction`).

Nenhuma coluna desta tabela é removível por este desenho; não há `DELETE`
físico (§4).

**P2-2 — domínios declarados (padrão `0003`).** `direction_hint`, `status` e
`origin` de `finance.category` são validados pelo mesmo mecanismo já usado
para `finance.title.direction`/`status`/`origin` — linhas em
`identity.domain_value` mais um ramo `ELSIF` novo em
`finance.validate_domains()` para a tabela `finance.category`:

```sql
INSERT INTO identity.domain_value (domain_code, code, label) VALUES
    ('finance_category_direction', 'payable', 'A pagar'),
    ('finance_category_direction', 'receivable', 'A receber'),
    ('finance_category_direction', 'both', 'Ambos'),
    ('finance_category_status', 'active', 'Ativa'),
    ('finance_category_status', 'inactive', 'Inativa'),
    ('finance_category_origin', 'seed', 'Semeada pelo sistema'),
    ('finance_category_origin', 'tenant', 'Criada pelo tenant')
ON CONFLICT (domain_code, code) DO NOTHING;
```

```sql
-- dentro de finance.validate_domains(), mesmo padrão dos ELSIF existentes:
ELSIF TG_TABLE_NAME = 'category' THEN
    PERFORM finance.assert_domain_value('finance_category_direction', NEW.direction_hint, 'direction_hint');
    PERFORM finance.assert_domain_value('finance_category_status', NEW.status, 'status');
    PERFORM finance.assert_domain_value('finance_category_origin', NEW.origin, 'origin');
```

O domínio `finance_category_reclass_reason` (§6.1) segue o mesmo mecanismo,
com ramo equivalente para `TG_TABLE_NAME = 'title'` cobrindo o campo
`reason_code` recebido pela reclassificação (ou validação de aplicação
equivalente, se o trigger unificado de `title` já tiver outros `ELSIF` que
tornem mais simples validar ali — decisão de implementação, não de modelo).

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

**P3-2 — limitação documentada:** `category_reclass_idempotency_key` é **uma
única coluna por título**, não uma tabela de chaves. Isso significa que só a
**chave mais recente** usada numa reclassificação daquele título fica
disponível para replay; uma repetição com essa mesma chave retorna o mesmo
resultado (idempotente), mas uma reclassificação **seguinte** do mesmo título
com chave **nova** sobrescreve a coluna, e uma tentativa de repetir a chave
**antiga** depois disso deixa de encontrar correspondência (não há mais
registro dela) e é tratada como pedido novo, sujeita às mesmas regras de
estado/trava do momento (pode falhar com `409 TITLE_CANCELLED` se o título
tiver sido cancelado nesse meio tempo, por exemplo). É a mesma limitação já
aceita para `cost_center_reclass_idempotency_key` (`0054`); esta ADR não a
remove, só a documenta explicitamente. Teste exigido (ver §12/checklist):
reclassificar um título duas vezes com chaves diferentes e confirmar que (a)
repetir a chave mais recente é idempotente, (b) repetir a chave antiga, após
a nova reclassificação, é tratada como requisição nova e não devolve o
resultado da primeira chamada.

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

### 2.1 Idempotência de `POST /categories` (P2-3)

**Decisão desta ADR: não há tabela/coluna de chave de idempotência dedicada
para criação de categoria.** A unicidade de `(tenant_id, company_id, name)`
(case-insensitive, índices do bloco acima) **é** o mecanismo de idempotência:

- O `Idempotency-Key` do cabeçalho (exigido pelo padrão REST do módulo) é
  usado só para o **replay de rede** (retry de timeout/conexão), guardado em
  memória/cache de curto prazo pela camada HTTP comum do módulo (mesmo
  mecanismo já usado por outros `POST` financeiros) — esta ADR não introduz
  nenhuma tabela nova de idempotência para categoria.
- A garantia de não-duplicação de **negócio** vem do banco: se o cliente
  tentar criar de novo uma categoria com o mesmo `name` (mesmo escopo
  global/empresa), o `INSERT` colide no índice único de `lower(name)` (§2) e
  o repositório responde **`200`** com o recurso já existente (mesmo
  comportamento de "replay bem-sucedido"), em vez de `409`. Só quando o
  `name` reaproveitado pertence a uma categoria **desativada** (`status =
  'inactive'`) o repositório não reativa silenciosamente — reativação é ação
  explícita via `PATCH .../categories/{id}` (§10.1), então o `POST` repetido
  contra um nome desativado responde `409 FINANCE_CONFLICT` (P2-4), não
  `200`.
- Isso significa: criar a mesma categoria duas vezes com nomes diferentes
  (ex.: erro de digitação) **não** é idempotente (cria duas categorias) — é
  limitação aceita, pois não há campo de "chave de criação" no desenho (§2.6
  só fala de geração de `code`, nunca de uma chave de idempotência
  submetida pelo cliente).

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
| Categoria de empresa diferente da do título — caminho primário | validação em **código**, antes do `INSERT`/`UPDATE`, usando o mesmo `SELECT ... FOR SHARE` do §5 | `403 ErrFinanceScopeDenied`/`FINANCE_SCOPE_DENIED` (ver P1-2 abaixo — decisão do Líder) |
| Categoria de empresa diferente da do título — rede de segurança (`assert_category_company`, só dispara se a validação de código acima falhar em cobrir o caso, ex. corrida não coberta pelo `FOR SHARE`) | `P0001` + marcador `CATEGORY_COMPANY_MISMATCH` | `409 FINANCE_CONFLICT` (mapeamento genérico já existente de `P0001`, sem novo ramo no mapeador) |
| `code`/`company_id`/`origin`/`direction_hint` alvo de `UPDATE` indevido | `42501` (grant negado pelo PostgreSQL, sem trigger) | `500` interno (bug de código; nunca deveria chegar ao banco, pois o handler Go não deve montar esse `UPDATE`) |
| `name` duplicado no escopo (índice único) | `23505`, `ConstraintName` = `category_tenant_global_name_uq`/`category_tenant_company_name_uq` | `409 FINANCE_CONFLICT` (P2-4 — nunca `VALIDATION_ERROR`, reservado a `400`; replay do mesmo `name` pelo mesmo ator ativo é `200`, ver §2.1) |
| `code` duplicado no escopo (índice único, corrida de geração) | `23505`, `ConstraintName` = `category_tenant_global_code_uq`/`category_tenant_company_code_uq` | repositório gera novo sufixo e tenta de novo (retry interno, nunca propaga 409 ao cliente por causa só do `code`, que é interno) |
| Categoria `inactive` referenciada em criação/reclassificação | checagem em **código**, sob o `FOR SHARE` (§5), não em trigger | `409 CATEGORY_INACTIVE` |
| Título cancelado em reclassificação | checagem em **código** (§6.2) | `409 TITLE_CANCELLED` |
| `reason_code` ausente/fora do domínio | validação de aplicação **e** trigger `finance.validate_domains()` (P2-2, ramo `ELSIF` novo) | `400 VALIDATION_ERROR` |

**P1-2 — decisão do Líder (fecha o achado anterior sobre `422`):** `422` **não
existe** no mapeador do módulo (`internal/modules/finance/http.go`,
`writeFinanceServiceError`) e não é introduzido por esta fatia. A regra única,
substituindo a §6.3/§8 da revisão anterior desta ADR, é:

1. **Caminho normal:** o repositório valida em **código**, antes de qualquer
   `INSERT`/`UPDATE`, se a categoria referenciada está fora do escopo do
   usuário ou diverge da empresa do título — responde **`403
   ErrFinanceScopeDenied`** (`FINANCE_SCOPE_DENIED`), mesmo código já usado
   pela matriz do §8 para incoerência de escopo. Não há ambiguidade: é
   sempre 403 para esse caminho, nunca 404 nem 422.
2. **Rede de segurança:** o trigger `assert_category_company()` (§3.1)
   permanece como última barreira de integridade, para o caso (hoje não
   identificado, mas não descartado) de alguma via de escrita não passar
   pela validação de código acima. Sua violação sinaliza `P0001` com o
   marcador `CATEGORY_COMPANY_MISMATCH`, que o mapeador genérico já
   traduz para **`409 FINANCE_CONFLICT`** — sem novo código de erro, sem
   novo ramo no mapeador, exatamente como o `P0001` de `cash_batch.go` hoje.

Isso fecha, com decisão do Líder, o achado que antes estava registrado como
aberto no §13 (ver §13 abaixo, marcado como resolvido).

## 7. Seed — tenants existentes e novos (P1-3/P2-N3)

### 7.1 Fonte única das 31 categorias

Única fonte de verdade: uma função SQL, chamada tanto pelo backfill da
migration quanto pelo hook de tenant novo — nunca duas listas divergentes.

```sql
CREATE OR REPLACE FUNCTION finance.seed_categories(p_tenant_id uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = finance, pg_temp
AS $$
BEGIN
    INSERT INTO finance.category
        (tenant_id, company_id, code, name, direction_hint, status, origin, display_order)
    VALUES
        (p_tenant_id, NULL, 'salarios_encargos', 'Salários e encargos', 'payable', 'active', 'seed', 10),
        (p_tenant_id, NULL, 'aluguel', 'Aluguel', 'payable', 'active', 'seed', 20),
        -- ... as 31 linhas da §1 do desenho (financeiro-272-categorias-gerenciais.md),
        -- copiadas LITERALMENTE em texto (code, name com acentuação UTF-8 pt-BR
        -- exatamente como no desenho, uso -> direction_hint, order) — P2-5:
        -- a seed usa acentuação (ex. "Salários", "Serviços", não "Salarios"/"Servicos"),
        -- a migration real transcreve o texto do desenho sem normalizar acento.
        -- Esta ADR não reescreve as 31 linhas para não divergir de duas fontes.
        (p_tenant_id, NULL, 'refrigeracao_conservacao', 'Refrigeração e conservação', 'payable', 'active', 'seed', 430)
    ON CONFLICT (tenant_id, code) WHERE company_id IS NULL DO NOTHING;
END;
$$;

REVOKE ALL ON FUNCTION finance.seed_categories(uuid) FROM PUBLIC, amparius_app;
GRANT EXECUTE ON FUNCTION finance.seed_categories(uuid) TO amparius_migrator;
```

O `ON CONFLICT (tenant_id, code) WHERE company_id IS NULL` usa o predicado do
índice parcial `category_tenant_global_code_uq` (§2) como alvo — a sintaxe
exigida pelo PostgreSQL para resolver conflito contra um índice parcial
(`DO NOTHING` sem lista de colunas de atualização, porque uma categoria já
renomeada/desativada pelo tenant nunca é restaurada). A migration grava as 31
linhas completas (code/name/direction_hint/display_order) dentro da função,
copiadas do desenho §1 com a acentuação pt-BR do próprio desenho; esta ADR
não reproduz a tabela inteira para não divergir de dois lugares — a migration
é a fonte executável, o desenho é a fonte de produto.

**P2-1 — endurecimento da função (mesmo padrão de
`identity.seed_rbac_groups`, migrations `0049`/`0070`):** `SECURITY DEFINER`
com `SET search_path` fixo (evita sequestro de schema); `REVOKE ALL` de
`PUBLIC` e de `amparius_app` logo após a criação; `GRANT EXECUTE` só ao papel
de onboarding/migração (`amparius_migrator`, mesmo papel que já roda as
migrations e os hooks de onboarding — não um papel novo). Sem isso, o papel
da aplicação (`amparius_app`) poderia chamar a função e semear categorias em
qualquer tenant arbitrário, violando o isolamento por tenant do AGENTS.md
§2.2. O nome exato do papel de migração/onboarding deve ser confirmado contra
o que `identity.seed_rbac_groups` já usa hoje (mesmo papel, reaproveitado,
não um papel novo).

**P2-6 — fonte única e reserva de codes:** a mesma função
`finance.seed_categories` é chamada (a) pelo backfill de tenants existentes
(§7.2), (b) pelo hook de tenant novo (§7.3) e (c) pelos testes de integração
(§7.4) — nunca há uma segunda lista de 31 categorias em nenhum desses três
lugares. Os 31 `code`s de seed ficam **reservados**: se um usuário tentar
**criar manualmente**, via `POST /categories` (§10.1), uma categoria com um
`code` igual a um dos códigos de seed, a colisão é detectada pelo mesmo
índice único de `code` (§2) e responde `409 FINANCE_CONFLICT` (P2-4) — nunca
`200`, porque `code` não é gerado pelo cliente (§1.1), então a única forma de
colidir nesse código seria o slug gerado a partir do `name` do usuário
coincidir literalmente com um `code` de seed (ex.: usuário cria categoria
chamada "Aluguel" manualmente antes do seed rodar, ou em paralelo) — o
`INSERT` que perder a corrida recebe `23505` e é tratado como qualquer outra
colisão de `code` (§6.3: retry com sufixo numérico se for o `INSERT` do
usuário; `DO NOTHING` silencioso se for o `INSERT` do seed, que nunca
sobrescreve uma categoria criada à mão). O backfill idempotente (§7.2),
portanto, não duplica nem colide com categorias manuais: ou a linha de seed
já existe (idempotência normal) ou o `code` já foi tomado por uma categoria
manual criada antes — em ambos os casos o `ON CONFLICT ... DO NOTHING` absorve
a tentativa sem erro.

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
das duas funções, a chamada:

```sql
PERFORM finance.seed_categories(v_tenant_id);
```

**P1-1 — exigência obrigatória de procedimento (achado do parecer):**
`identity.create_onboarding` foi redefinida por `CREATE OR REPLACE FUNCTION`
várias vezes depois de sua criação em `0009` (em `0042`, `0052` — até a linha
~407 — e possivelmente `0053`/`0069`/`0070`), e cada redefinição acrescentou
comportamento (vínculo owner-empresa, seed RBAC, outros efeitos). Reescrever
a função nesta migration `0079` a partir de um corpo **copiado de uma
migration antiga** (por exemplo, colar aqui o corpo de `0052`) apagaria
silenciosamente qualquer efeito adicionado depois — é uma classe de bug de
regressão real, não hipotética, porque `CREATE OR REPLACE FUNCTION`
substitui o corpo inteiro. Por isso a implementação da migration `0079`
**deve**, obrigatoriamente:

1. Extrair o corpo **vigente** das duas funções diretamente do banco já
   migrado, com `SELECT pg_get_functiondef('identity.create_onboarding'::regproc)`
   (e o equivalente para `create_onboarding_without_company`) — nunca copiar
   o corpo de uma migration antiga do histórico do repositório como ponto de
   partida.
2. Aplicar sobre esse corpo vigente um **diff mínimo de uma linha**: inserir
   `PERFORM finance.seed_categories(v_tenant_id);` logo após a linha
   `PERFORM identity.seed_rbac_groups(v_tenant_id);` já existente, sem
   reordenar, remover ou reescrever nenhuma outra linha da função.
3. Cobrir com **teste de regressão de onboarding** que roda contra o banco
   migrado até `0079` e verifica, para um tenant recém-criado por cada uma
   das duas funções: (a) os grupos RBAC do tenant existem (mesma asserção já
   coberta antes de `0079`); (b) o vínculo owner↔empresa existe (idem); (c)
   as 31 categorias de seed existem. Se (a) ou (b) regredirem com `0079`
   aplicada e passavam sem ela, a migration está errada e deve ser corrigida
   antes do merge — não é aceitável que a adição da linha de seed de
   categoria quebre qualquer efeito anterior da função.

Isso garante: uma única fonte (`finance.seed_categories`) chamada tanto pelo
backfill (§7.2) quanto pelo hook (uma vez por tenant novo, na mesma transação
de criação — tenant não fica, nem por um instante, sem as 31 categorias);
nenhuma escrita em rota de leitura; nenhuma duplicação de lista entre
migration e código Go; e nenhuma regressão de comportamento de onboarding já
existente.

### 7.4 Prova exigida

Teste de integração com pelo menos 2 tenants: criar os dois via
`identity.create_onboarding`/`..._without_company`, cada um recebe as 31
categorias; rodar `finance.seed_categories` de novo no mesmo tenant não
duplica (prova pelo índice parcial, com `COUNT(*) = 31` antes e depois);
renomear/desativar uma categoria e rodar o seed de novo não a restaura.

Critérios adicionais exigidos por esta revisão (complementam os 21 do
desenho, §12):

- **P1-1 (regressão de onboarding):** para cada uma das duas funções de
  criação de tenant, um tenant criado após `0079` tem grupos RBAC + vínculo
  owner-empresa (comportamento pré-existente, não pode regredir) **e** as 31
  categorias de seed (comportamento novo).
- **P2-1 (privilégios de `seed_categories`):** uma conexão autenticada como
  `amparius_app` (papel da aplicação, não o de migração) tentando `SELECT *
  FROM finance.seed_categories(...)` ou `EXECUTE` direto recebe erro de
  permissão (`42501`), nunca semeia.
- **P2-3 (idempotência de criação):** `POST /categories` duas vezes com o
  mesmo `name` (categoria ainda ativa) responde `200` nas duas chamadas com
  o mesmo `id`; repetir o `name` de uma categoria **desativada** responde
  `409 FINANCE_CONFLICT` na segunda chamada.
- **P3-2 (idempotência de reclassificação):** reclassificar o mesmo título
  duas vezes com chaves diferentes; repetir a chave mais recente é
  idempotente; repetir a chave anterior após a segunda reclassificação não
  reproduz o resultado da primeira chamada (é tratada como requisição nova).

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
| **(P3-4)** Título legado (`company_id IS NULL`) reclassificado com categoria **específica de empresa** (não global) | validação em código, mesmo caminho do P1-2 — §6.3 | `403 ErrFinanceScopeDenied`/`FINANCE_SCOPE_DENIED` (mesma regra do caminho primário; título legado só aceita categoria global, §3.1) |

Esta tabela só confirma, em termos de erro de contrato, a matriz já fechada
no desenho §2.5/§3; nenhuma regra nova. 403 nunca é usado para "fora de
escopo" (reservado às situações acima, incluindo P3-4); 404 é sempre a
resposta para alvo fora de visibilidade, tratando-o como opaco — mesmo
padrão de `requireTitleScope`.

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

- `GET /v1/finance/categories?company_id=&status=&limit=&offset=` exige
  `finance:read`. Retorna `{items, next_offset}`, com `next_offset: null`
  na última página. O limite padrão é 50 (máximo 100) e o offset inicial é
  0. A ordenação é por `display_order`, `name` e `id`. O filtro de empresa
  mantém as globais e restringe as empresariais ao CNPJ informado dentro
  do escopo do usuário.
- `POST /v1/finance/categories` exige `finance:write` e cabeçalho
  `Idempotency-Key`. Corpo `{name, direction_hint, company_id}`.
  `company_id` omitido ou nulo exige escopo global. Retorna `201` na
  criação e `200` quando o nome exato (após remover espaços nas bordas)
  já pertence a uma categoria ativa do mesmo escopo e com o mesmo
  `direction_hint`. Variação de caixa, nome inativo ou divergência de
  direção retornam `409 FINANCE_CONFLICT`. A unicidade persistida
  identifica o replay conforme §15/N-2.
- `PATCH /v1/finance/categories/{id}` exige `finance:write`.
  Corpo `{name?, status?, expected_version}`. Retorna `200` com a categoria
  atualizada e `409 VERSION_CONFLICT` em versão divergente. Uma categoria
  global exige escopo global para escrita. Alvo invisível retorna `404`.
  Use `status: "inactive"` para desativar e `status: "active"` para reativar.
- Cada categoria serializa `id`, `company_id` (nulo para global), `code`,
  `name`, `direction_hint`, `status`, `display_order` e `version`.
  O servidor gera o `code`. O PATCH só permite nome e status.
  A remoção é lógica via PATCH.

### 10.2 Título

- `POST /v1/finance/titles` aceita `category_id` opcional. A comparação
  de idempotência inclui a categoria, com `409 IDEMPOTENCY_CONFLICT`
  para um destino diferente. Como já ocorre com o centro de custo, a
  comparação usa o estado persistido do título; depois de uma
  reclassificação, repetir a chave original com a categoria antiga
  resulta em `409 IDEMPOTENCY_CONFLICT`.
- `PATCH /v1/finance/titles/{id}/category` exige `finance:write`,
  `Idempotency-Key` e corpo `{category_id, reason_code, expected_version}`.
  Envie `category_id: null` para remover a classificação. Retorna `200`
  com o título atualizado. O replay da reclassificação mais recente com
  o mesmo destino retorna o título atual. Depois de outra reclassificação,
  a chave anterior com a versão original resulta em `409 VERSION_CONFLICT`.
- Na criação e na reclassificação, a categoria é validada sob `FOR SHARE`.
  Título ou categoria invisível retorna `404 FINANCE_REFERENCE_NOT_FOUND`.
  Uma categoria visível de CNPJ divergente retorna `403 FINANCE_SCOPE_DENIED`.
  Categoria inativa retorna `409 CATEGORY_INACTIVE`. Reclassificar título
  cancelado retorna `409 TITLE_CANCELLED`.
- O título retornado na criação, no PATCH, na lista e no detalhe inclui
  `category_id` e `category_name`. Ambos são nulos quando o título não
  tem classificação. Na lista e no detalhe, o nome vem da categoria atual.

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

**P3-3 — follow-up registrado:** esta ADR não cria o cartão, mas fixa o
critério que o Líder deve usar ao abrir o cartão futuro de "histórico de
categoria": endpoint de leitura (gênerico de `audit.log` por `resource_id`
ou dedicado a `finance.category`/`finance.title`) que liste as
reclassificações de categoria de um título (ação
`finance.title.category_reclassified`, §9) em ordem cronológica, com
`before`/`after`, `reason_code`, autor e data — já que essa auditoria é
gravada por esta fatia (§9), só falta o endpoint de leitura.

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

## 13. Achados/questões registrados

1. **RESOLVIDO (P1-2, decisão do Líder nesta revisão):** código HTTP de
   "categoria de outra empresa do título" deixou de ser hipótese — é
   `403 ErrFinanceScopeDenied` no caminho primário (validação em código) e
   `409 FINANCE_CONFLICT` só se a rede de segurança do trigger disparar
   (§6.3). Nunca `422`. Não é mais um achado em aberto.
2. **Mecanismo de validação de `reason_code` (trigger de domínio unificado vs.
   checagem em código):** ambos atendem à regra (P2-2 já fixa o domínio em
   `identity.domain_value`); a implementação escolhe o que for mais simples
   de testar no caminho real de `ReclassifyTitleCategory`, análogo ao que já
   existe para centro de custo.
3. **NEEDS INPUT 2/3 do desenho (§6):** segregação de permissão de
   cadastrar×reclassificar categoria, e migração de alcance (global↔CNPJ) de
   categoria já criada — ambos têm default proposto no desenho (manter
   `finance:write` único; "criar nova e desativar a antiga" como único
   caminho) e **não bloqueiam** esta ADR nem o início do código; ficam para
   decisão de Ronaldo durante ou depois da implementação, sem redesenho de
   modelo.
4. **Não provado nesta revisão (fica para a implementação):** a definição
   vigente completa de `identity.create_onboarding` no banco migrado não foi
   extraída por esta ADR (é documentação, não execução) — a migration `0079`
   é quem deve rodar `pg_get_functiondef` contra o banco real antes de
   escrever o diff de uma linha (P1-1). O nome exato do papel de
   migração/onboarding (`amparius_migrator`, usado em P2-1) deve ser
   confirmado contra o papel real já usado por
   `identity.seed_rbac_groups`.

## 14. Verificação desta entrega

Lidos nesta revisão 2 (além do histórico já lido na revisão 1): o
[parecer da ADR](../qa/financeiro-272-adr0067-parecer-2026-12-16.md)
(`5f2398c`), que apontou P1-1/P1-2/P2-1..6/P3-1..4 contra a revisão 1
(`3ba702e`) desta mesma ADR, lendo-a contra `internal/modules/finance`
(`http.go`/`cash_batch.go`) e migrations `0003`/`0047`/`0049`/`0052`/`0070`/
`0071`/`0073`/`0074`.

Lidos na revisão 1: `AGENTS.md`; desenho
`docs/design/financeiro-272-categorias-gerenciais.md` (`e3fbf48`); pareceres
`docs/qa/financeiro-272-categorias-parecer-desenho-2026-12-16.md` e
`docs/qa/financeiro-272-categorias-re-revisao-2026-12-16.md`; ADRs `0054`,
`0058`, `0065`, `0066`; migrations `0003`, `0047`, `0052`, `0054`, `0071`,
`0073`, `0074`; código `internal/modules/finance/http.go`, `cash_batch.go`,
`cash_session.go`, `cash_point.go`, `payment_threshold.go`,
`settlement_repository.go` (padrões de mapeamento `pgconn.PgError`→HTTP e de
grant por coluna); confirmação de versão do PostgreSQL (`postgres:16-alpine`
em `docker-compose.yml`/`deploy/staging/docker-compose.yml`/CI) e de uso
existente de `NULLS NOT DISTINCT` em `migrations/0048_inventory_schema.sql`
(não adotado aqui, por decisão explícita do §2).

Não verificado (fora do escopo de redação documental, fica para a
implementação, listado também no §13): definição vigente completa de
`identity.create_onboarding`/`create_onboarding_without_company` extraída do
banco real via `pg_get_functiondef` (P1-1); nome exato do papel de
onboarding/migração a usar no `GRANT EXECUTE` de `seed_categories` (P2-1);
existência de endpoint genérico de leitura de `audit.log` por `resource_id`
(P3-3); nenhum teste ou migração foi executado nesta revisão — esta ADR
continua sendo só redação técnica, sem código.

## 15. Erratos do parecer de re-revisão (2026-12-16, aplicados na migration `0079`)

- **N-1:** o papel `amparius_migrator` citado no §7.1/§4 não existe neste
  projeto. `finance.seed_categories(uuid)` não recebe nenhum `GRANT EXECUTE`:
  segue exatamente `identity.seed_rbac_groups` (`0049`/`0052`), só com
  `REVOKE ALL ... FROM PUBLIC, amparius_app;` — as migrations rodam como
  `amparius_admin` (dono dos objetos), que não precisa de grant.
- **N-2:** o texto do §10 sobre cache em memória e `409 IDEMPOTENCY_CONFLICT`
  em `POST /categories` não se aplica: a idempotência é só a unicidade
  persistida (§2.1, já estava correto ali). Um replay por nome igual devolve
  `200` com o recurso existente apenas se também estiver no escopo do usuário
  e com o mesmo `direction_hint`; divergência de `direction_hint` no replay é
  `409 FINANCE_CONFLICT`, nunca aceita silenciosamente como a mesma categoria.
- **N-3:** `P0002`/`42501` não têm mapeamento automático para `404`/`500`: o
  mapeador genérico de `pgconn.PgError` do financeiro cai em `503` por
  padrão. O backend trata "categoria inexistente" explicitamente em código
  como `404 FINANCE_REFERENCE_NOT_FOUND` (checagem de existência antes da
  escrita); o trigger de `finance.assert_category_company` é só rede de
  segurança, nunca a fonte prometida do `404`.
- **N-4:** `finance.validate_domains()` foi redefinida a partir do corpo
  vigente (confirmado: só a migration `0003` a definia) acrescentando o ramo
  de `'category'`, com `CREATE TRIGGER category_validate_domains BEFORE
  INSERT OR UPDATE OF direction_hint, status, origin ON finance.category`,
  usando `identity.domain_value`/`finance.assert_domain_value` como os demais
  ramos, em vez do `CHECK` nativo sugerido em revisões anteriores.
- **N-5:** colisão de `code` na criação de categoria segue o §6.3 (retry com
  sufixo numérico em código, nunca `409` ao cliente só por essa colisão
  interna); `409 FINANCE_CONFLICT` é reservado para colisão de `name`. Testado
  na fatia de backend do `#272` (reexecução do seed + colisão por nome).
- **N-6 (gate da 3c):** `finance.category` é semeada em todo onboarding
  (`0079`), então a FK sem cascade bloqueava a exclusão administrativa/de teste
  de `identity.tenant` e `identity.company` em testes de vários módulos que não
  conhecem a tabela. A migration `0080` recria `category_tenant_id_fkey` e
  `category_tenant_company_fk` com `ON DELETE CASCADE`; `title_tenant_category_fk`
  permanece sem cascade, de modo que um título que ainda referencie a
  categoria continua bloqueando a exclusão.
