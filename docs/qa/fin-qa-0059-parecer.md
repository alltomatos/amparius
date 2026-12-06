# Parecer — QA-0059: versão final do goose calculada em runtime (PR #185)

**Data:** 2026-12-06
**Revisor:** Analista de Sistemas Amparius
**Escopo:** somente leitura, sem merge, sem deploy, sem tocar a VPS.
**PR:** https://github.com/alltomatos/amparius/pull/185 (`test/0059-goose-version` → `main`, commit `431c7e8`)
**Worktree de revisão:** `D:\dev\amparius-qa0059` (via `git worktree add`, branch `pr-185-qa0059`/`test/0059-goose-version`)

## Veredito

**APROVADO.**

## 1) O diff toca só o teste e não enfraquece o backfill

Confirmado por leitura linha a linha (`internal/platform/db/migration_upgrade_test.go`, diff +42/-3): a única mudança funcional é a comparação final de versão do goose, que deixa de ser `!= 64` fixo e passa a ser `!= wantVersion`, com `wantVersion` calculado por `latestMigrationVersion(t, root)`. Nenhuma asserção de backfill foi removida ou relaxada — todas continuam no arquivo, inalteradas:

- coluna `finance.payment.principal_amount` ausente antes da 0059 (linhas 217-227);
- 2 pagamentos históricos migrados com `principal_amount == amount` (linhas 238-271);
- `principal_amount` `NOT NULL` e constraint `payment_principal_amount_ck` presentes (linhas 274-291);
- trigger `payment_append_only` ativo (`tgenabled = 'O'`) e `UPDATE`/`DELETE` rejeitados com `P0001 append-only` (linhas 293-308);
- triggers append-only de `ledger_entry` e `cash_movement` continuam ativos (linhas 310-322).

Nenhuma dessas chamadas de `t.Fatalf` foi tocada pelo PR.

## 2) O cálculo da versão é robusto

`latestMigrationVersion` (linhas 93-125): lista `migrations/`, ignora diretórios (`entry.IsDir()`), casa só o prefixo numérico com `^(\d+)_` e compara por `int64`, não por string — então a ordenação não quebra em 4 ou 5 dígitos. Verifiquei contra o `migrations/` real do worktree: o maior arquivo é `0066_identity_user_company_backfill.sql`; a única entrada sem prefixo numérico é `migrations/control`, que é um **diretório** (`test -d` confirmou), logo cai no `continue` de `IsDir()` antes mesmo de chegar ao regex — não depende do regex falhar em casar para ser ignorado. O guard `latest < 59` falha alto se `migrations/0059_*.sql` desaparecer ou o diretório mudar de lugar, evitando um falso-positivo silencioso (ex.: `latest == -1` por `ReadDir` em path errado nunca chegaria a comparar com `wantVersion`, porque o teste já teria abortado antes do upgrade).

## 3) Execução real em Postgres migrado até 66

Subi um Postgres 16 descartável em Docker (`qa0059pg`, porta 5495), criei o role `amparius_app` com `NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS LOGIN` (igual aos pareceres anteriores desta fatia) e rodei:

- `TestMigration0059BackfillsAppendOnlyPaymentTable` isolado → **PASS** (4,85s), aplicando migrations de 58 até **66** de fato (não simulado).
- Pacote `internal/platform/db` inteiro → **PASS** (6,46s; é o único teste do pacote).
- `go build ./...` e `go vet ./...` na raiz do worktree → **limpos, sem saída.**

Container removido ao final; worktree restaurado sem diffs (`git status --short` vazio).

## 4) Prova discriminante

Reverti temporariamente **só** a comparação final para o código antigo (`!= 64` fixo, sem usar `wantVersion`), mantendo o resto do teste e migrations até 66 intactas:

```
migration_upgrade_test.go:234: versao final = 66, quer 64
--- FAIL: TestMigration0059BackfillsAppendOnlyPaymentTable (4.71s)
```

Falha exatamente como esperado — prova que o teste antigo quebraria hoje (base em 66) e que a correção do PR é o que resolve isso, não um efeito colateral de outra mudança no ambiente. Arquivo restaurado ao original do PR imediatamente após (diff voltou a zero).

## 5) Falhas pré-existentes citadas pelo QA (identity/outbox/party/audit)

Não reproduzi o sintoma exato relatado pelo QA (erro de senha do role `amparius_app` no container local). Ao rodar rapidamente `internal/modules/identity/...` no mesmo container, bati em uma falha diferente e mais trivial: `schema "identity" does not exist`, porque usei o banco `postgres` sem aplicar as migrations completas (esses testes fazem onboarding próprio e esperam um banco já migrado, ao contrário do teste de upgrade que migra do zero). Isso **não é o código do PR** — o PR não toca nenhum desses pacotes — e é consistente com a hipótese do QA de que a causa é configuração do ambiente local (banco/role preparados fora do padrão esperado por cada suíte), não um defeito introduzido por esta fatia. Não é bloqueio para esta revisão; não investiguei a fundo porque está fora do escopo do PR #185.

## Conclusão

O PR corrige exatamente o problema relatado (teste fixava 64, base está em 66), sem tocar nenhuma asserção do backfill append-only, com cálculo de versão robusto e verificado contra os arquivos reais de `migrations/`. Reexecução isolada e em pacote, build/vet limpos, e controle negativo confirmam o comportamento. **Pode seguir para merge** no critério desta revisão (não autorizei merge, só o parecer).
