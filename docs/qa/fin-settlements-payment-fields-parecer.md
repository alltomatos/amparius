# Parecer QA — FIN-SETTLE-FIELDS (campos do payment em settlements)

- **PR:** https://github.com/alltomatos/amparius/pull/186
- **Branch/commit:** `feat/settlements-payment-fields` @ `66a8fcd`
- **Base:** `main` @ `3c33255`
- **Worktree usada:** `D:\dev\amparius\devamparius-settle-fields` (já existente, checkout em `66a8fcd`)
- **Revisor:** Analista de Sistemas Amparius
- **Data:** 2026-12-06
- **Veredito: APROVADO.** Sem merge, sem deploy, sem VPS.

## 1. Diff revisado

Quatro arquivos, +143/−12:
- `internal/modules/finance/settlement_repository.go`: adiciona `Method`,
  `Reference`, `BankAccountID`, `CashSessionID` à struct `Settlement`;
  `scanSettlementWithPayment` (novo scanner, não altera `scanSettlement`
  existente); `ListTitleSettlements` passa a usar
  `settlementColumnsWithPayment` + `JOIN finance.payment p ON
  p.tenant_id=s.tenant_id AND p.id=s.payment_id`.
- `internal/modules/finance/settlement_http.go`: `settlementResponse` ganha
  quatro chaves novas, com o mesmo padrão de "vazio/zero → `nil`" já usado
  para `rule_id`/`interest_from`.
- `internal/modules/finance/finance_read_routes_integration_test.go`: dois
  casos novos (baixa eletrônica com conta bancária; baixa em dinheiro com
  sessão de caixa), mais os `ALTER TABLE ... TRIGGER` e `DELETE` de
  `cash_session`/`cash_point`/`bank_account` no setup/cleanup.
- `docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md` §8: registra a fatia,
  remove a frase que dizia que os campos do payment "ficam para depois".

## 2. Verificação (1) — diff aditivo, sem remoção/renome, nulos quando ausentes

Confirmado por leitura: nenhuma coluna de `settlementColumns` (a consulta
antiga, ainda usada por outras chamadas) foi tocada; `scanSettlement`
permanece intocado. `Method`/`Reference`/`BankAccountID`/`CashSessionID` só
são preenchidos pela nova `scanSettlementWithPayment`, usada exclusivamente
por `ListTitleSettlements` (`settlement_repository.go:548-567`).

Nulos: a query já faz `COALESCE(p.reference,'')`,
`COALESCE(p.bank_account_id,'00000000-...'::uuid)` e
`COALESCE(p.session_id,'00000000-...'::uuid)` antes do `Scan` — necessário
porque esses campos são `NULL`-áveis no schema e o `Scan` é para tipos não
ponteiro (`string`/`uuid.UUID`). No HTTP, `method`/`reference` usam
`item.Field != ""`, e `bank_account_id`/`cash_session_id` usam `optionalID`
(`http.go:965-970`, já existente, trata `uuid.Nil` como `nil`) — o mesmo
padrão do `rule_id` existente. `method` é `text NOT NULL` no schema
(`migrations/0003_finance.sql:83`, sempre um valor do domínio
`finance_payment_method`), então o `!= ""` ali é defensivo, não corretivo;
correto do mesmo jeito.

## 3. Verificação (2) — JOIN, RLS, N+1, duplicação

- **RLS/tenant:** `JOIN ... ON p.tenant_id=s.tenant_id AND p.id=s.payment_id`
  dentro de `WithTenantTx`, com a mesma cláusula `WHERE s.tenant_id=$1` de
  antes. Testei remover a igualdade de `tenant_id` do `JOIN` (controle
  negativo de isolamento): os dois testes de `TestFinanceReadRoutes_*`
  continuaram passando, porque a política RLS de `finance.payment` já
  bloqueia a leitura cross-tenant independente do `JOIN` explícito — ou
  seja, o `AND p.tenant_id=s.tenant_id` é defesa em profundidade correta,
  mas **nenhum teste deste PR prova especificamente essa linha**; a prova de
  isolamento vem da RLS, não do teste. Não bloqueante, registrado como nota.
- **N+1:** não há — é uma única consulta com `JOIN`, igual ao padrão das
  outras rotas de leitura.
- **Duplicação de linha:** `payment_id` é `NOT NULL` e referencia uma única
  linha de `finance.payment` (FK 1:1 por settlement), então o `JOIN` não
  multiplica linhas. Teste cobre 2 baixas → 2 linhas no histórico
  (`len(fieldsHistory) != 2`).

## 4. Verificação (3) — paginação, fuso, permissão, outras rotas

Nenhuma delas foi tocada: `LIMIT`/`OFFSET`/`ORDER BY s.paid_at,s.id`
idênticos à versão anterior; `finance:read` continua sendo a única
permissão checada na rota (`production_http.go`, não alterado por este PR);
a rota de tetos (`payment_threshold`) e `civilDate` não aparecem no diff.

## 5. Execução real

Postgres 16 descartável (container `postgres:16`, porta 55439), role
`amparius_app` `NOSUPERUSER`/`NOBYPASSRLS`, `goose up` até a migration **66**
real:
- `go build ./...` e `go vet ./...`: limpos.
- `TestFinanceReadRoutes_FINReads` e `TestFinanceReadRoutesHTTP`: **PASS**
  isolados e dentro do pacote completo.
- Pacote `internal/modules/finance` inteiro: **PASS** (11,4s).
- **Controle negativo 1 (discriminante do campo):** troquei a ordem do
  `Scan` (`&item.Reference, &item.Method, ...`) para gravar `reference` em
  `Method` e vice-versa → o teste falhou exatamente na asserção
  `baixa eletrônica deveria trazer method/reference/bank_account_id`,
  mostrando `Method:NSU-123 Reference:pix` (trocados). Revertido, `git diff`
  limpo depois.
- **Controle negativo 2 (isolamento):** descrito no item 3 — removi a
  igualdade de `tenant_id` do `JOIN`; os testes não discriminaram porque a
  RLS já cobre. Revertido.
- Container Postgres removido ao final.

## 6. ADR 0058 §8 vs. shape real

Coerente. O texto novo nomeia os quatro campos, explica o motivo de cada
nulo possível (dinheiro sem conta, eletrônico sem sessão) e corrige a
menção à coluna `session_id` → campo JSON `cash_session_id`. Removeu
corretamente a frase antiga que listava esses campos como pendentes.

## 7. Lacunas não bloqueantes (registro, sem exigir rework)

1. Isolamento de tenant no `JOIN` dos campos do payment é garantido pela
   RLS de `finance.payment`, não por um teste discriminante específico
   deste PR — se a RLS algum dia for relaxada, nada nesta fatia detectaria
   antes de produção. Sugestão: um teste com tenant B lendo settlements de
   tenant A continuaria cobrindo (já existe de fatia anterior, mas não
   combinado com os campos novos).
2. `item.Method != ""` no HTTP é código morto defensivo (coluna
   `NOT NULL`); não é erro, só não tem efeito prático.

## 8. Veredito

**APROVADO.** Mudança aditiva confirmada por leitura e por controle
negativo; sem migration, sem grant novo, sem alteração em paginação/fuso/
permissão; build, vet e suíte completa do pacote `finance` verdes em
Postgres 16 migrado até 66. Pode seguir para o roteiro de aceite em hml sem
mudança no Caddy (mesma rota já liberada na fatia anterior). Sem merge
realizado.
