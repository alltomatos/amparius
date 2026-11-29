# Evidências de AUTH-01D.0 — `companyId` opcional no login (Lacuna 1, #103)

Validação em worktree `D:\dev\amparius-auth-01d0`, branch
`feat/auth-01d0-backend`, baseada em `origin/main` (`6e2669e`, já com
AUTH-01B/#106, AUTH-01C/#108 e o desenho de telas do AUTH-01D/#109
mesclados). Autoridade: `AGENTS.md`,
`docs/adr/0048-auth-emissor-proprio-login.md` (nova seção 16, acrescentada
nesta fatia), `docs/design/auth-01d-telas-login.md` §8.1 (Lacuna 1),
`docs/contracts/auth-login-v1.md`. Entrega em worktree separado do checkout
principal (`D:\dev\amparius`) para não tocar `skills/nfse-documentacao-tecnica`
nem `web/site`, confirmado com `git status --short` antes do commit.

## Problema e decisão

O contrato de `POST /v1/auth/login` exigia `companyId` no primeiro envio,
mas a tela só conhece as empresas do usuário depois de autenticar
(Lacuna 1). Escolhida a opção mais segura entre as duas levantadas pelo
Analista: `companyId` passa a ser **opcional**, e a lista real de empresas só
é revelada **depois** de validar a senha — nunca um endpoint novo
pré-autenticado por e-mail, que criaria um oráculo de enumeração novo. A
justificativa completa (5 pontos) está em
`docs/adr/0048-auth-emissor-proprio-login.md` §16; o novo formato de
resposta e os erros atualizados estão em `docs/contracts/auth-login-v1.md`.

## Escopo entregue

- `docs/adr/0048-auth-emissor-proprio-login.md`: nova seção 16 (decisão,
  justificativa, mecanismo, anti-enumeração, critério de aceite),
  atualização do §8 (escopo tenant×empresa) e novos itens em "Alternativas
  descartadas" e "Critérios de aceite" (12).
- `docs/contracts/auth-login-v1.md`: `companyId` documentado como opcional
  em `POST /v1/auth/login`, novo formato de resposta `200
  company_selection_required`, tabela de erros e nota de auditoria
  atualizadas, nova seção de testes de contrato mínimos.
- `migrations/0043_identity_login_audit_company_selection.sql` (forward-only,
  nenhuma migration aplicada foi editada): estende o `CHECK` de
  `identity.login_audit.result` com o valor `company_selection_required`.
- `internal/modules/identity/login_audit.go`: nova constante
  `LoginAuditCompanySelectionRequired`.
- `internal/modules/identity/login_service.go`: novo tipo
  `*CompanySelectionRequiredError{Companies}`; `afterPasswordMatch` trata
  `companyID == uuid.Nil` como "não informado" — resolve sozinho com uma
  única empresa vinculada, ou grava `RecordLoginSuccess` +
  `login_audit=company_selection_required` e devolve a lista real
  (via `ListUserCompanies`, já existente desde AUTH-01A/B) quando há mais de
  uma, sem nunca emitir token nesse ramo.
- `internal/modules/identity/login_http.go`: `loginPayload.CompanyID` passa a
  `*string` (mesmo padrão já usado por `refreshPayload.CompanyID`); o
  handler mapeia `*CompanySelectionRequiredError` para `200` com o
  discriminador `{"status":"company_selection_required","companies":[...]}`,
  nunca para um código de erro 4xx.
- `internal/modules/identity/auth01d0_company_selection_test.go` (novo):
  quatro testes de integração contra Postgres descartável (ver abaixo).

## Testes novos

- `TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany`: usuário com
  uma única empresa vinculada autentica com sucesso sem informar
  `companyId` — sem mudança perceptível no caso comum.
- `TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList`: usuário com
  duas empresas, senha correta, `companyId` ausente recebe a lista real das
  duas empresas, nenhum token emitido, exatamente uma linha de auditoria
  `company_selection_required` gravada; login seguinte informando o
  `companyId` escolhido continua funcionando normalmente.
- `TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration`: e-mail
  inexistente e senha errada, com `companyId` ausente, continuam devolvendo
  o mesmo `ErrInvalidCredentials` genérico — nunca a lista de seleção; 5
  tentativas erradas bloqueiam a conta mesmo sem `companyId` informado, e a
  senha correta subsequente é recusada com `ErrAccountLocked`.
- `TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants` (cobre "dois tenants
  simultâneos" exigido pelo brief): dois tenants com o mesmo e-mail de
  owner, cada um tornado ambíguo independentemente via `addCompany`; a lista
  de seleção devolvida para a senha de cada tenant contém só as empresas
  daquele tenant, nunca as do outro. Reusa `assertNoBypassRLS`.

## Comandos e saída real

Build e vet (sem Postgres):

```
go build ./...
go vet ./...
```

Ambos saíram limpos (sem output, exit 0).

Suíte completa contra Postgres descartável
(`scripts/homolog-integration.ps1`, container `amparius-homolog-pg`, porta
55432, papel `amparius_app` sem `BYPASSRLS`) — inclui a migration 0043
aplicada com sucesso (confirma que o nome inferido do `CHECK` constraint,
`login_audit_result_check`, está correto):

```
...
2026/11/28 21:27:06 OK   0041_identity_auth_credentials.sql (159.77ms)
2026/11/28 21:27:06 OK   0042_identity_onboarding_owner_company_link.sql (13.12ms)
2026/11/28 21:27:06 OK   0043_identity_login_audit_company_selection.sql (10.3ms)
2026/11/28 21:27:06 goose: successfully migrated database to version: 43
...
ok  	github.com/alltomatos/amparius/cmd/api	10.120s
ok  	github.com/alltomatos/amparius/cmd/worker	1.367s
ok  	github.com/alltomatos/amparius/internal/modules/catalog	2.518s
ok  	github.com/alltomatos/amparius/internal/modules/controlplane	0.583s
ok  	github.com/alltomatos/amparius/internal/modules/entitlement	2.775s
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.887s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal	4.142s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal/nfse	2.881s
ok  	github.com/alltomatos/amparius/internal/modules/funeral	4.375s
ok  	github.com/alltomatos/amparius/internal/modules/identity	13.288s
ok  	github.com/alltomatos/amparius/internal/modules/outbox	4.463s
ok  	github.com/alltomatos/amparius/internal/modules/party	11.324s
ok  	github.com/alltomatos/amparius/internal/platform/audit	0.490s
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.815s
ok  	github.com/alltomatos/amparius/internal/platform/config	0.908s
?   	github.com/alltomatos/amparius/internal/platform/db	[no test files]
ok  	github.com/alltomatos/amparius/internal/platform/erros	0.894s
ok  	github.com/alltomatos/amparius/internal/platform/http	2.657s
ok  	github.com/alltomatos/amparius/internal/platform/log	0.977s
ok  	github.com/alltomatos/amparius/internal/platform/observability	1.065s
ok  	github.com/alltomatos/amparius/internal/platform/readiness	0.206s
```

Reexecução verbosa, só dos testes novos desta fatia, reproduzível com
(`-Keep` na primeira execução do script para manter o container):

```
$env:AMPA_TEST_POSTGRES_DSN = "postgres://amparius_app:amparius_app@127.0.0.1:55432/amparius?sslmode=disable"
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = "postgres://amparius:amparius@127.0.0.1:55432/amparius?sslmode=disable"
go test ./internal/modules/identity/... -run 'TestAUTH01D0' -v -count=1
```

Saída real:

```
=== RUN   TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany
--- PASS: TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany (0.39s)
=== RUN   TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList
--- PASS: TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList (0.48s)
=== RUN   TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration
--- PASS: TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration (0.89s)
=== RUN   TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants
--- PASS: TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants (0.58s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	2.601s
```

Pacote `identity` completo, verboso, para confirmar ausência de regressão
nos testes já existentes (AUTH-01B/01C e os demais) na mesma rodada:

```
--- PASS: TestAUTH01CTwoTenantsSimultaneousNoCrossRows (0.69s)
--- PASS: TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany (0.39s)
--- PASS: TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList (0.47s)
--- PASS: TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration (0.83s)
--- PASS: TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants (0.62s)
--- PASS: TestResolveSubjectUsesPersistedCompanyScopeAndRLS (0.26s)
--- PASS: TestCompanyBelongsToTenantScopesByTenantAndRLS (0.23s)
--- PASS: TestListUserCompaniesUsesPersistedScopeAndRLS (0.24s)
--- PASS: TestOnboardingDevelopmentIdempotencyAndRLS (0.24s)
--- PASS: TestAUTH01BResolveLoginCandidatesAcrossTenantsAndNoBypassRLS (0.23s)
--- PASS: TestAUTH01BLoginAntiEnumerationLockoutAndRecovery (0.84s)
--- PASS: TestAUTH01BRefreshRotationReuseDetectionAndIdempotentReplay (0.60s)
--- PASS: TestAUTH01BLogoutIsIdempotentAndRespectsOwnership (0.42s)
--- PASS: TestAUTH01BRevokeRequiresPasswordAndInvalidatesAllSessions (0.50s)
--- PASS: TestAUTH01BInviteBootstrapTokenSingleUseExpiryAndUnknownToken (0.44s)
--- PASS: TestAUTH01BNewTablesEnforceTenantIsolation (0.39s)
--- PASS: TestAUTH01BLoginAuditNeverPersistsPII (0.41s)
--- PASS: TestAUTH01BLoginPendingAuthIsReachableViaLogin (0.31s)
--- PASS: TestAUTH01BLoginLatencyP95 (4.70s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	13.189s
```

Container descartável removido ao final (`docker rm -f amparius-homolog-pg`).

`git diff --check` sem achados além dos avisos usuais de CRLF (mesmo
comportamento de `core.autocrlf=true` no Windows já registrado em
`docs/qa/auth-01b-evidencias.md`; não é um achado novo desta fatia).

## Desvios do ADR/contrato nesta fatia

Nenhum. Escopo entregue é exatamente o da Lacuna 1 (backend): decisão
ADR/contrato, implementação Go, testes (RLS por tenant, anti-enumeração,
rate-limit, dois tenants simultâneos) em Postgres descartável. Fora de
escopo por desenho do brief: OIDC/MFA, NFS-e, qualquer mudança fiscal, e as
telas em si (consumo do novo formato de resposta pelo cliente web/painel —
cabe à fatia de cliente do AUTH-01D).
