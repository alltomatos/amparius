# Parecer — FIN-03A (#158), PR #164

**Veredito final: APROVADO.** O rework (commit `560cb76`) corrige exatamente
os dois `CHECK`s de `plan_contract` apontados na rodada anterior, sem tocar
mais nada além da migration 0058. Reproduzi por execução própria, em
Postgres descartável novo, que os dois casos que antes passavam indevidamente
agora são rejeitados, que os casos válidos continuam aceitos, e exercitei os
quatro pontos que o relato do engenheiro alegava e que eu não tinha
verificado na rodada anterior (idempotência, FK cross-tenant de `plan_cycle`,
UNIQUE de competência, RLS de `plan_cycle`) mais a validação de domínio
inválido — todos corretos.

## 0. Rework — só a 0058

`git diff 91daaec..560cb76 --stat`: 1 arquivo,
`migrations/0058_finance_plan_contract_cycle.sql`, 4 inserções/2 remoções.
Nenhum outro arquivo do PR #164 mudou.

```diff
-    CONSTRAINT plan_contract_installments_ck CHECK (mode = 'subscription' OR installments_count > 0),
-    CONSTRAINT plan_contract_billing_day_ck CHECK (mode <> 'subscription' OR billing_day BETWEEN 1 AND 28)
+    CONSTRAINT plan_contract_installments_ck
+        CHECK (mode <> 'single' OR (installments_count IS NOT NULL AND installments_count > 0)),
+    CONSTRAINT plan_contract_billing_day_ck
+        CHECK (mode <> 'subscription' OR (billing_day IS NOT NULL AND billing_day BETWEEN 1 AND 28))
```

Essa é exatamente a correção que eu havia dado na rodada anterior.

## Revisão anterior (contexto)

Revisão feita no worktree `D:\dev\amparius-fin-03a-main` (branch
`feat/fin-03a-schema-main`), contra
`docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md` (PR #157, aprovado,
§1.1, §1.2, §1.3, §14, L5/L7/L8). Dois containers Postgres 16 **descartáveis**
usados nas duas rodadas (`fin03a-pg` na primeira, `fin03a-pg2` nesta,
removidos ao final de cada uma), papel `amparius_app LOGIN NOSUPERUSER
NOBYPASSRLS` em ambos. Não alterei código nem migrations em nenhuma rodada.

## 1. Achado da rodada 1 — CHECKs de `plan_contract` aceitavam NULL (fechado no rework)

Migration `0058_finance_plan_contract_cycle.sql`:

```sql
CONSTRAINT plan_contract_installments_ck CHECK (mode = 'subscription' OR installments_count > 0),
CONSTRAINT plan_contract_billing_day_ck CHECK (mode <> 'subscription' OR billing_day BETWEEN 1 AND 28)
```

Quando a coluna do lado direito é `NULL`, a comparação (`installments_count >
0` ou `billing_day BETWEEN 1 AND 28`) avalia para `NULL`, e `falso OR NULL` é
`NULL` — que o Postgres trata como **não violado**. Reproduzi isso com dados
reais, como `amparius_app`, depois da migração aplicada (58 OK, down/up×2
limpo):

```sql
-- mode='subscription', billing_day NULL — devia falhar (L5: billing_day é
-- obrigatório e imutável em subscription), mas foi aceito:
INSERT INTO finance.plan_contract (..., mode, ..., billing_day, ...)
VALUES (..., 'subscription', ..., NULL, ...);
-- INSERT 0 1

-- mode='single', installments_count NULL — devia falhar (AC-13: single
-- sempre tem parcelas), mas foi aceito:
INSERT INTO finance.plan_contract (..., mode, ..., installments_count, ...)
VALUES (..., 'single', ..., NULL, ...);
-- INSERT 0 1
```

Confirmado na tabela após os dois INSERTs:

```
 idempotency_key |     mode     | billing_day | installments_count
 key-1           | subscription |             |
 key-3           | single       |             |
```

Testei o caminho que a migration espera bloquear corretamente e ele bloqueia
(`billing_day = 30` em subscription → rejeitado), então o `CHECK` funciona
para valor fora do range — só não funciona para `NULL`, que é exatamente o
caso que o ADR classifica como "imutável depois do cadastro" (ou seja, tem
que existir desde a criação).

**Correção exata:**

```sql
CONSTRAINT plan_contract_installments_ck
    CHECK (mode <> 'single' OR (installments_count IS NOT NULL AND installments_count > 0)),
CONSTRAINT plan_contract_billing_day_ck
    CHECK (mode <> 'subscription' OR (billing_day IS NOT NULL AND billing_day BETWEEN 1 AND 28))
```

(troquei também `mode = 'subscription'` por `mode <> 'single'` no primeiro,
porque a tabela hoje só tem dois modos pelo domínio `finance_plan_contract_mode`
— mas a forma positiva com `IS NOT NULL` é o que corrige o bug; a troca de
`=`/`<>` é só clareza, não é bloqueante por si.)

Isso é uma correção de migration `0058` ainda não publicada em nenhum
ambiente (não há evidência de `up` em staging/produção nesta entrega) — pode
ser feita como `ALTER` na própria migration, sem precisar de nova migration,
contanto que ainda não tenha sido aplicada fora deste teste descartável.

## 1.1 Rodada 2 — rework verificado por execução própria

Container novo (`fin03a-pg2`, porta 55497), banco limpo, `goose validate` +
`up` 1→58 limpo, `down`×2/`up`×2 na 0057/0058 limpo (igual à rodada 1).
Reproduzi os dois casos exatos que antes passavam:

```sql
-- subscription, billing_day NULL — antes: INSERT 0 1; agora:
INSERT INTO finance.plan_contract (..., mode='subscription', billing_day=NULL, ...);
-- ERROR: violates check constraint "plan_contract_billing_day_ck"

-- single, installments_count NULL — antes: INSERT 0 1; agora:
INSERT INTO finance.plan_contract (..., mode='single', installments_count=NULL, ...);
-- ERROR: violates check constraint "plan_contract_installments_ck"
```

Casos válidos continuam aceitos: `subscription` com `billing_day=10` →
`INSERT 0 1`; `single` com `installments_count=3` → `INSERT 0 1`.

Exercitei também os quatro pontos que o relato do engenheiro alegava e que a
rodada 1 não tinha verificado, mais a validação de domínio inválido (que o
Líder marcou como "não verificado por ele"):

| Item | Teste | Resultado |
| --- | --- | --- |
| `plan_contract_tenant_idempotency_uq` | 2ª linha com mesmo `(tenant_id, idempotency_key)` | rejeitada: `duplicate key value violates unique constraint "plan_contract_tenant_idempotency_uq"` |
| `plan_cycle_tenant_contract_fk` cross-tenant | `plan_cycle` do tenant B apontando `plan_contract_id` do tenant A | rejeitada: `violates foreign key constraint "plan_cycle_tenant_contract_fk"` |
| `plan_cycle_tenant_contract_competence_uq` | 2 ciclos, mesmo contrato, mesma competência | 2ª rejeitada: `duplicate key value violates unique constraint "plan_cycle_tenant_contract_competence_uq"` |
| RLS `plan_cycle_tenant_isolation` | como `amparius_app`, `app.tenant_id` do tenant A vs. tenant B | 1 visível para A, 0 para B — isola por tenant |
| `finance.validate_plan_domains()`, `mode` inválido | `plan_contract.mode = 'mensalidade_invalida'` | rejeitado: `mode invalido para o dominio finance_plan_contract_mode` |
| `finance.validate_plan_domains()`, `status` inválido | `plan_cycle.status = 'status_invalido'` | rejeitado: `status invalido para o dominio finance_plan_cycle_status` |

Nenhuma regressão encontrada no restante do schema (title/bank_account/FKs
compostas da rodada 1 — não re-testados nesta rodada porque o diff do rework
não toca a 0057 nem o restante da 0058).

## 2. Confirmado por execução própria — sem bloqueio

| Item | Comando/evidência | Resultado |
| --- | --- | --- |
| `goose -dir migrations validate` | ordem e duplicidade de versão | OK (exit 0) |
| `goose up` (0001→0058, banco limpo) | todas as 58 migrations | `successfully migrated database to version: 58`, 0057/0058 sem erro |
| `goose down`×2 / `up`×2 na 0057/0058 | ciclo completo | limpo, `goose status` final = 58 |
| Backfill `title.company_id` (L7) | tenant A com 2 empresas ativas (criadas em 01/2026 e 02/2026) | recebeu a **mais antiga** (`...012`, 01/2026), não a `...011` — critério `ORDER BY created_at, id` confirmado |
| Backfill, tenant sem empresa ativa | tenant C (nenhuma empresa) e tenant D (só empresa `suspended`) | `company_id` ficou `NULL` nos dois — migration **não falhou** (diferente da INV-01A, como o ADR pede: "balde sem CNPJ", fail-open) |
| FK composta `title (tenant_id, company_id) → identity.company` | `UPDATE` tentando apontar para empresa de outro tenant | rejeitado: `violates foreign key constraint "title_tenant_company_fk"` |
| `bank_account.opening_balance` `CHECK (>= 0)` | insert com `-10` | rejeitado; insert com `500.00` + `opening_balance_at` | aceito |
| `plan_cycle_billed_has_title_ck` | `status='billed'` sem `title_id` | rejeitado |
| `UNIQUE (tenant_id, plan_contract_id, competence)` | duas linhas, mesma competência | 2ª rejeitada |
| RLS `plan_contract_tenant_company_isolation` | como `amparius_app`, `app.company_id` da empresa certa vs. errada vs. outro tenant | 3/0/0 — isola por tenant **e** empresa |
| Grant de `UPDATE` em `plan_contract` | `UPDATE amount` como `amparius_app` → `permission denied`; `UPDATE status, version` → aceito | grant por coluna exatamente como declarado (`status, version, updated_at`) |
| Escopo do PR | `git log 170fceb..91daaec` = 1 commit; `git diff --stat` = só as 2 migrations | sem Go, sem frontend, sem `docs/` (ADR/#157 não veio no PR, como pedido) |

## 3. Não verificado

- Demais `UNIQUE`s/`CHECK`s não citados em nenhuma das duas rodadas (ex.
  `plan_contract_dates_ck`) — confiança por leitura do DDL, não por teste.
- Código Go/frontend que vai consumir essas tabelas (fora do escopo desta
  fatia, declarado no cabeçalho da própria migration 0058).
- Ambiente onde a migration já tenha sido aplicada de fato (staging/produção)
  — se já aplicada antes do rework, a correção do item 1 precisaria de
  migration nova; não encontrei evidência de `up` real fora dos containers
  descartáveis das duas rodadas.
- Refiz o diff de escopo só para `91daaec..560cb76` (o rework); o diff de
  escopo completo do PR (`170fceb..91daaec`) já tinha sido confirmado na
  rodada 1.
