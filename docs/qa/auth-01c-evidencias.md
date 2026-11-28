# Evidências de AUTH-01C — permissões (matriz papel×permissão + prova de RLS, #103)

Validação em worktree `D:\dev\amparius-auth-01c`, branch `feat/auth-01c-permissoes`,
baseada em `origin/main` (`450b547`, já com AUTH-01B/#106 e i18n/#107
mesclados). Autoridade: `AGENTS.md`,
`docs/adr/0048-auth-emissor-proprio-login.md` (seção "AUTH-01C — permissões"),
`docs/adr/0024-autenticacao-oidc-mfa-rbac-escopo.md`,
`docs/contracts/auth-login-v1.md`. Entrega em worktree separado do checkout
principal (`D:\dev\amparius`) para não tocar `skills/nfse-documentacao-tecnica`
nem outras mudanças pendentes ali — confirmado com `git status --short` antes
do commit.

## Escopo entregue

- `internal/platform/auth/role_matrix_test.go` (novo): matriz completa
  papel×permissão exigida pelo ADR. `TestDefaultRolePolicyFullMatrix` cobre
  os 5 papéis de tenant (`owner`, `admin`, `manager`, `operator`, `auditor`)
  contra as 14 `auth.Permission` existentes — 70 combinações, cada uma
  explicitamente verdadeira ou falsa — mais os casos negativos citados pelo
  parecer (`operator` nunca alcança `entitlement:write`, nenhum papel de
  tenant alcança permissão de plataforma, papel inexistente e permissão
  vazia sempre negados). `TestDefaultPlatformRolePolicyFullMatrix` completa a
  matriz com `platform_admin`: único papel que alcança `platform:read`/
  `platform:write`, nunca alcança nenhuma das 14 permissões de tenant.
- `internal/modules/identity/auth01c_rls_test.go` (novo):
  `TestAUTH01CTwoTenantsSimultaneousNoCrossRows` — prova de RLS com dois
  tenants com dados reais presentes ao mesmo tempo na mesma instância de
  Postgres descartável, confirmando 0 linhas cruzadas (e a própria linha
  sempre visível) nas quatro tabelas citadas pelo ADR:
  `identity.app_user`, `identity.refresh_token`, `identity.login_audit` e
  `identity.credential_token`, com `amparius_app` sem `SUPERUSER`/
  `BYPASSRLS` (reusa `assertNoBypassRLS`, já usada por AUTH-01B). As três
  últimas tabelas já tinham prova equivalente em
  `TestAUTH01BNewTablesEnforceTenantIsolation`
  (`internal/modules/identity/login_integration_test.go`); este teste soma
  `identity.app_user`, que faltava, num único cenário com os dois tenants
  convivendo durante toda a verificação (bootstrap + uma tentativa de login
  com senha errada para cada um, antes de qualquer consulta cruzada).

## O que já estava pronto e só foi reverificado (sem reabrir AUTH-01B)

Levantamento feito antes de escrever código, para não duplicar nem ampliar
escopo (brief exigia "sem ampliar escopo" implícito em toda fatia AUTH-01*):

- **Rotas de tenant já protegidas.** `cmd/api/main.go` só registra
  `httpserver.PublicRoute` para `identity.PublicLoginRoutes` (login, refresh,
  bootstrap/complete, invite, recovery/request — intencionalmente públicas
  pelo contrato) e `httpserver.AuthenticatedRoute`/`SelfServiceRoutes` (logout,
  revoke) para tudo o mais; todas as rotas de negócio (`party`, `catalog`,
  `finance`, `funeral`, `context`/`companies`/`entitlements`) já chegam como
  `AuthenticatedRoute` com uma `auth.Permission` explícita, migradas do
  `/_dev/*` na própria AUTH-01B (`docs/adr/0048...md` §14). `grep -rn "_dev"
  cmd/api/main.go` não encontra nenhuma rota dev-only remanescente. Não havia,
  portanto, "o que ainda estiver aberto" para substituir nesta fatia — a
  verificação é negativa e está documentada aqui para não ficar implícita.
- **Critério de aceite 6** (TOTP de `/admin/v1/auth/login`, disjunção de
  chaves/papéis tenant×plataforma) já testado em
  `internal/platform/auth/platform_test.go`
  (`TestPlatformPolicyIsDisjointFromTenantRoles`,
  `TestRequirePlatformStatuses`) e `cmd/api/main_test.go`
  (`TestCP06SemBootstrapOIDCMFAFalhaFechado`). Ampliado nesta fatia por
  `TestDefaultPlatformRolePolicyFullMatrix` (acima), que generaliza a
  disjunção para todo o universo de permissões, não só `finance:read`.
- **Critério de aceite 10** (`identity.resolve_login_candidates` sem PII,
  `amparius_app` sem `BYPASSRLS`, resolução cross-tenant pela senha) já
  testado em
  `TestAUTH01BResolveLoginCandidatesAcrossTenantsAndNoBypassRLS`
  (`internal/modules/identity/login_integration_test.go`). Reverificado verde
  nesta fatia (ver saída completa abaixo), sem alteração de código.

## Cache offline de permissões (§15, ADR 0048)

Fora de escopo desta fatia por desenho do próprio ADR: "o consumo no desktop
é da D" (AUTH-01D). AUTH-01C não implementa o endpoint/contrato do snapshot
assinado — isso cabe à próxima fatia que precisar dele no desktop Rust, para
não introduzir uma superfície sem consumidor.

## Comandos e saída real

Build e vet (sem Postgres):

```
go build ./...
go vet ./...
```

Ambos saíram limpos (sem output, exit 0).

Suíte completa contra Postgres descartável (`scripts/homolog-integration.ps1
-Keep`, container `amparius-homolog-pg`, porta 55432, papel `amparius_app`
sem `BYPASSRLS`):

```
ok  	github.com/alltomatos/amparius/cmd/api	10.651s
ok  	github.com/alltomatos/amparius/cmd/worker	1.296s
ok  	github.com/alltomatos/amparius/internal/modules/catalog	2.430s
ok  	github.com/alltomatos/amparius/internal/modules/controlplane	0.631s
ok  	github.com/alltomatos/amparius/internal/modules/entitlement	3.174s
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.648s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal	4.321s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal/nfse	2.453s
ok  	github.com/alltomatos/amparius/internal/modules/funeral	4.426s
ok  	github.com/alltomatos/amparius/internal/modules/identity	11.812s
ok  	github.com/alltomatos/amparius/internal/modules/outbox	4.964s
ok  	github.com/alltomatos/amparius/internal/modules/party	11.876s
ok  	github.com/alltomatos/amparius/internal/platform/audit	0.479s
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.889s
ok  	github.com/alltomatos/amparius/internal/platform/config	0.874s
?   	github.com/alltomatos/amparius/internal/platform/db	[no test files]
ok  	github.com/alltomatos/amparius/internal/platform/erros	0.880s
ok  	github.com/alltomatos/amparius/internal/platform/http	2.853s
ok  	github.com/alltomatos/amparius/internal/platform/log	1.048s
ok  	github.com/alltomatos/amparius/internal/platform/observability	1.228s
ok  	github.com/alltomatos/amparius/internal/platform/readiness	0.218s
```

Reexecução verbosa, só dos testes novos desta fatia, reproduzível com:

```
$env:AMPA_TEST_POSTGRES_DSN = "postgres://amparius_app:amparius_app@127.0.0.1:55432/amparius?sslmode=disable"
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = "postgres://amparius:amparius@127.0.0.1:55432/amparius?sslmode=disable"
go test ./internal/platform/auth/... -run FullMatrix -v -count=1
go test ./internal/modules/identity/... -run TestAUTH01CTwoTenantsSimultaneousNoCrossRows -v -count=1
```

Saída real:

```
=== RUN   TestDefaultRolePolicyFullMatrix
--- PASS: TestDefaultRolePolicyFullMatrix (0.00s)
=== RUN   TestDefaultPlatformRolePolicyFullMatrix
--- PASS: TestDefaultPlatformRolePolicyFullMatrix (0.00s)
PASS
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.586s
=== RUN   TestAUTH01CTwoTenantsSimultaneousNoCrossRows
--- PASS: TestAUTH01CTwoTenantsSimultaneousNoCrossRows (0.73s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	1.015s
```

`git diff --check` sem achados além dos avisos usuais de CRLF (ver nota em
`docs/qa/auth-01b-evidencias.md`; mesmo comportamento de
`core.autocrlf=true` no Windows, não é um achado novo desta fatia).

## Desvios do ADR/contrato nesta fatia

Nenhum. A matriz de papéis implementada (`DefaultRolePolicy`/
`DefaultPlatformRolePolicy`) já existia antes desta fatia; AUTH-01C adicionou
o teste exaustivo exigido pelo parecer, sem mudar nenhuma permissão efetiva
de nenhum papel.
