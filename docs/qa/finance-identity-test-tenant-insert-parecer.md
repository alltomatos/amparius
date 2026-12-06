# Parecer — commit 0df434b (branch fix/finance-identity-test-tenant-insert, worktree D:\dev\amparius-finance-fix)

**Correção:** `TestRepositoryFinanceTitlePartyNameTenantIsolation` e
`TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation` passam a criar o
tenant de teste via `adminPool.Exec` em vez de `database.WithTenantTx` como
`amparius_app` (que não tem, por desenho, `INSERT` em `identity.tenant`).

**Veredito: APROVADO.**

## O que verifiquei por conta própria (reexecutei, não só li)

- **Diff real:** `git diff 7ab82d3 0df434b -- internal/modules/finance/integration_test.go`
  mostra só a troca da criação do tenant (+12/-8), nos dois testes, igual ao
  relatado. Nenhuma outra linha mudou.
- **Asserções seguem como `amparius_app`:** confirmei lendo o corpo dos dois
  testes — depois de `createTenant` (agora via `adminPool`), todo o resto
  (inserts em `party.party`, `repository.CreateTitle`, `ListTitlePage`,
  `GetTitleByID`) continua passando por `database.WithTenantTx(ctxA/ctxB, ...)`,
  isto é, pela role `amparius_app`. Não há atalho que rode a verificação do
  isolamento com a conexão administrativa — só a preparação do fixture mudou.
  Mesmo padrão dos testes de identidade (`rbac01c_*_test.go`), que já usam
  `adminPool` para o que `amparius_app` não pode fazer.
- **Padrão com `t.Cleanup`:** o cleanup administrativo (drop de tenants/partes)
  já usava `adminPool` antes da mudança; a criação do tenant ficar no mesmo
  pool só torna a preparação simétrica à limpeza — não introduz uma conexão
  nova nem um padrão novo no arquivo.
- **Reexecutei os dois testes isolados em Postgres 16 descartável** (container
  novo, `amparius_app` criado com `NOSUPERUSER NOBYPASSRLS`, todas as 66
  migrations aplicadas limpo, incluindo 0065/0066 — a colisão de numeração
  0057/0058 identity × FIN-03F mencionada em pareceres anteriores já está
  resolvida nesta branch, migrations renumeradas para 0065/0066): **PASS** em
  ambos, sem a falha `42501` relatada.
- **Reproduzi eu mesmo a prova de RLS citada no relato** (não aceitei a
  afirmação sem checar): removi temporariamente o predicado `tenant_id = $1`
  de `internal/modules/party/repository.go` (`Names`, usada pelo finance para
  resolver `party_name`) — os dois testes continuaram **PASS** (RLS de
  `party.party` segurou o isolamento sem o predicado de app). Em seguida
  desativei a RLS da tabela (`ALTER TABLE party.party DISABLE ROW LEVEL
  SECURITY`) no mesmo banco descartável, sem o predicado: os dois testes
  **FAIL**, cada um resolvendo `"Cliente Tenant B"` para um título do tenant A
  — confirma que a RLS é defesa real, não decorativa. Reverti a edição de
  `repository.go` (`git status` ficou limpo) e reabilitei a RLS antes de
  descartar o container.
- **Suíte completa:** `go test ./internal/modules/finance/... -count=1` (PASS,
  12.9s) e `./internal/modules/identity/... -count=1` (PASS, 28.6s) no mesmo
  Postgres descartável, sem cache. `go build ./internal/... ./cmd/...` sem
  saída (OK).
- **Sem grants/migrations alteradas:** confirmado pelo diff do commit (só o
  arquivo de teste mudou) e pelo `go vet` limpo.

## Pendências / o que não foi provado aqui

- Não toquei hml nem a VPS (fora do escopo pedido). O container descartável
  usado nesta revisão já foi removido.
- A falha original `42501` era pré-existente desde a base `455811c`, como já
  registrado; este commit só corrige a preparação do teste, não mudou
  comportamento de produção — não há código de aplicação alterado, logo não há
  novo risco de regressão fora do próprio arquivo de teste.

## Resumo para o Líder

Diff mínimo e correto: só a preparação do fixture passou a usar a conexão
administrativa, nunca a asserção de isolamento. Reexecutei os dois testes e a
suíte completa de finance/identity em Postgres 16 descartável — tudo PASS — e
reproduzi eu mesmo a prova de RLS (passa sem o predicado de app, falha com RLS
desativada), confirmando que a defesa é real e que o teste não foi enfraquecido.
Nenhuma lacuna verificável aberta.
