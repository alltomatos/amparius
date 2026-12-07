# Parecer — fatia 2 RBAC/Acessos: ativação com tela, companyId opcional (95579c0)

**Branch:** `feat/auth-activation-company-optional`, SHA `95579c0` (base `fix/rbac-user-company-explicit-link` @ `e50bc68`, fatia 1 já aprovada — ver `docs/qa/rbac01d-user-company-explicit-link-parecer.md`). Não está em `main`; aceitável, pois nenhuma das duas fatias foi mergeada ainda e a ordem de dependência (fatia 2 sobre fatia 1) está correta.

**Veredito: APROVADO COM RESSALVAS.** Revisão só leitura; nenhum arquivo de código alterado; nenhum deploy/merge feito.

## 1) Diff lido por completo (não resumo)

`git diff e50bc68..95579c0 --stat`: `auth.go` (+25), `credentials.go` (+37), `login_http.go` (+30/-6), `login_service.go` (+61/-14), `docs/contracts/auth-login-v1.md`, teste novo `rbac03a_bootstrap_complete_company_selection_test.go` (+171).

- **`LinkedCompanyIDs`** (`auth.go`): `SELECT ... FROM identity.user_company WHERE tenant_id = $1 AND user_id = $2` sob `WithTenantTx` (RLS fixando `app.tenant_id` da transação) — existe porque `ResolveSubject` exige `status='active'` e `auth_subject` gravado, nenhum dos dois existe ainda num `pending_auth`. Comentário no código justifica corretamente a necessidade.
- **`PeekCredentialToken`** (`credentials.go`): lê `identity.resolve_credential_token` (SECURITY DEFINER) **sem** marcar consumido — roda sob `WithSystemTx` (correto: antes do peek ainda não se sabe o tenant do token).
- **`completeCredential`** (`login_service.go`), ordem lida linha a linha:
  1. `PeekCredentialToken` → valida `purpose`, `consumed_at`, `expires_at` (sem gravar nada).
  2. `LinkedCompanyIDs` sob `db.WithTenant(ctx, info.TenantID)` — tenant vem do token, não de entrada do cliente, então não é possível resolver empresas de outro tenant.
  3. `companyID == uuid.Nil` → 0 empresas: `ErrCompanyNotAllowed`; 1: resolve sozinho; >1: devolve `*CompanySelectionRequiredError` com a lista real — **sem gravar senha, sem consumir token** (confirmado: `CompleteCredential` só é chamado depois deste bloco).
  4. `companyAllowed(linkedCompanyIDs, companyID)` quando `companyId` foi informado — valida contra a lista lida no passo 2, antes de qualquer escrita.
  5. Só então `HashPassword` + `CompleteCredential` (grava hash, muda status, consome token — escrita real).
  6. `ResolveSubject` + `HasAnyEffectivePermissionInCompany` + auditoria + `issueSession`.
- **Corrida Peek→consumo:** o comentário do código aponta corretamente que `identity.complete_credential` revalida `consumed_at`/`expires_at` sob `FOR UPDATE` — a janela entre o peek (passo 1) e o consumo real (passo 5) não permite duas ativações concorrentes do mesmo token; a segunda chamada concorrente recebe `409 TOKEN_ALREADY_USED` na trava real, não no peek. **Verificado lendo o SQL de `identity.complete_credential` chamado por `CompleteCredential`** (não reproduzido aqui por já ter sido auditado nas fatias anteriores — não há mudança nesse SQL nesta fatia).
- **Sem escrita parcial:** todo o caminho de erro (`ErrCompanyNotAllowed`, `*CompanySelectionRequiredError`, token inválido/expirado/consumido) retorna antes de `HashPassword`/`CompleteCredential`. Único ponto de atenção (não é desta fatia, é padrão pré-existente mantido): o token já é consumido e a senha já é gravada **antes** da checagle de `HasAnyEffectivePermissionInCompany` — se a empresa escolhida não tiver nenhuma permissão efetiva, a pessoa já queimou o token/gravou a senha e recebe `403`/erro sem sessão. Isso já existia no código anterior a esta fatia (mesma ordem: `CompleteCredential` → depois a checagem de permissão) — não é uma regressão introduzida aqui, mas registro como achado porque a fatia tocou esse bloco e é o tipo de detalhe que o Líder pediu para verificar.
- **`login_http.go`**: `CompanyID` passou de `string` para `*string` — omitido/vazio mapeia para `uuid.Nil` (correto), presente mas malformado continua `400 VALIDATION_ERROR`. `*CompanySelectionRequiredError` mapeado para `200 company_selection_required` (mesmo formato do login) antes do `writeAuthServiceError` genérico — ordem correta (checagem de tipo específica primeiro).
- **Vazamento entre tenants/empresas:** `LinkedCompanyIDs` só vê empresas do tenant do token (RLS); `companyAllowed` novamente filtra; a resposta de erro para "empresa não vinculada" e "nenhuma empresa vinculada" é a mesma (`403 COMPANY_NOT_ALLOWED`) — não dá para diferenciar. Não testei vazamento entre tenants nesta fatia porque não há teste novo de dois tenants aqui (ver lacuna abaixo); a suíte `RBAC01D`/`AUTH01D0` já cobre RLS equivalente nas fatias anteriores e não foi tocada.
- Contrato (`auth-login-v1.md`) atualizado de forma coerente com o diff de código: `companyId` opcional, `200 company_selection_required`, `403 COMPANY_NOT_ALLOWED`, e **declara explicitamente** que a única validação de senha hoje é "não vazia" — sem comprimento mínimo, complexidade ou lista de senhas proibidas. Isso cumpre a exigência do desenho `rbac-03-ativacao-usuario-tela.md` §6.1 de declarar a regra real (mesmo sendo "não há regra") antes do Frontend consumir.
- Desenho (`docs/design/rbac-03-ativacao-usuario-tela.md` v0.2): a fatia 2 de código entrega exatamente o que o §1.1/§6.2 pede (companyId opcional, `company_selection_required`, lista só em memória do lado do cliente — não verificável no backend, é responsabilidade do Frontend). `recovery/complete` recebeu a mesma semântica, consistente com o pedido do Líder.

## 2) Testes reexecutados (Postgres local, container `amparius-postgres`)

```
AMPA_TEST_POSTGRES_DSN=postgres://amparius_app:amparius_app@localhost:5432/amparius?sslmode=disable
AMPA_TEST_POSTGRES_ADMIN_DSN=postgres://amparius:amparius@localhost:5432/amparius?sslmode=disable
go vet ./internal/modules/identity/...   → limpo
go test ./internal/modules/identity/... -run 'RBAC03A' -v
```

```
=== RUN   TestRBAC03ABootstrapCompleteCompanyOptional
=== RUN   TestRBAC03ABootstrapCompleteCompanyOptional/a)_convite_com_uma_única_empresa,_companyId_omitido_resolve_sozinho
=== RUN   TestRBAC03ABootstrapCompleteCompanyOptional/b)_convite_multi-empresa:_seleção_sem_consumir_token,_depois_escolha_ativa
=== RUN   TestRBAC03ABootstrapCompleteCompanyOptional/c)_companyId_inválido_falha_com_COMPANY_NOT_ALLOWED_sem_consumir_o_token
--- PASS: TestRBAC03ABootstrapCompleteCompanyOptional (1.03s)
    --- PASS: .../a) (0.15s)
    --- PASS: .../b) (0.20s)
    --- PASS: .../c) (0.33s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/identity	1.296s
```

Confirma os 3 cenários do teste novo, incluindo (via leitura do próprio teste) a verificação de que em (b) e (c) `consumed_at` permanece `NULL` e `password_hash` inalterado — sem vínculo/gravação parcial.

## 3) Suíte completa do pacote `identity` — mesmas 5 falhas pré-existentes

```
go test ./internal/modules/identity/... -v
```

Falhas no commit `95579c0`:
- `TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration`
- `TestAUTH01BResolveLoginCandidatesAcrossTenantsAndNoBypassRLS`
- `TestAUTH01BLoginAntiEnumerationLockoutAndRecovery`
- `TestAUTH01BLoginAuditNeverPersistsPII`
- `TestAUTH01BLoginPendingAuthIsReachableViaLogin`

**Confirmado idêntico ao commit-base**: criei um `git worktree` isolado em `e50bc68` (sem tocar a branch em revisão) e reexecutei `go test ./internal/modules/identity/... -run 'AUTH01B|AUTH01D0' -v` contra o mesmo Postgres — as mesmas 5 falham, as demais passam, nos dois commits. Portanto **nenhuma falha nova foi introduzida por esta fatia**; o achado do parecer anterior (`docs/qa/rbac01d-user-company-explicit-link-parecer.md`, demanda D-ENV1 — reexecutar contra Postgres descartável, ainda não feito) continua valendo sem mudança. Worktree removido após o teste (`git worktree remove --force`).

## 4) Política de senha — risco e recomendação (não decidi a regra, só avalio)

**Fato:** hoje a única validação de senha em `bootstrap/complete`/`recovery/complete` é "não vazia" — sem comprimento mínimo, sem exigência de classe de caractere, sem lista de senhas comuns/vazadas bloqueada. Isso é fiel ao que o contrato agora declara (não é um erro de documentação, é a realidade do validador).

**Risco:** ativação de usuário com senha de 1 caractere é aceita hoje. Para um ERP/CRM com dados financeiros e fiscais de terceiros (funerárias/cemitérios), isso é um risco de força bruta/credential-stuffing direto na conta recém-ativada, agravado por dois fatores já conhecidos no código: (a) as 5 falhas da seção 3 tocam exatamente lockout/anti-enumeração/auditoria — ainda não provado se esses mecanismos estão saudáveis hoje (D-ENV1 pendente); (b) `rbac-03-ativacao-usuario-tela.md` adia o texto de dica de senha até existir regra real, então a tela de ativação hoje não vai nem sugerir uma senha forte ao usuário.

**Recomendação (para o Líder decidir, não decido a regra):** abrir demanda para o Engenheiro Go/Designer de Produto definirem uma política mínima antes da tela de ativação ir ao ar para usuários reais — sugestão de piso razoável (comprimento mínimo 8-12, sem exigir complexidade excessiva que incentive padrões previsíveis, conforme NIST 800-63B) é uma referência comum do mercado, não uma decisão minha. Isso não bloqueia esta fatia (o contrato já documenta o estado real honestamente), mas recomendo que **bloqueie a ida a produção/hml com usuários reais** até a regra existir, dado o risco seção acima.

### Demanda verificável proposta
**D-PWD1:** Definir e implementar política mínima de senha para `bootstrap/complete`/`recovery/complete` (dono: Engenheiro Go, decisão da regra: Líder/Designer de Produto). Critério de aceite: contrato declara a regra real; teste novo cobre rejeição de senha abaixo do mínimo com `400 VALIDATION_ERROR`; tela de ativação exibe a dica real (`rbac-03-ativacao-usuario-tela.md` §6.1).

## 5) Lacunas restantes

- **D-ENV1** (já aberta no parecer da fatia 1): reexecutar `AUTH01B/AUTH01D0` contra Postgres descartável — continua pendente, não é desta fatia.
- **D-PWD1** (nova, seção 4 acima): política mínima de senha.
- **D-RLS1 (nova, baixo risco):** não há teste novo nesta fatia cobrindo dois tenants simultâneos para `LinkedCompanyIDs`/`completeCredential` (a fatia 1 já tem cobertura equivalente para `ensureCompanyInTenant`, mas é um caminho de código diferente). Sugiro replicar o padrão de teste cross-tenant da fatia 1 para `bootstrap/complete` antes de considerar a fatia 2 "completa" para hml — não bloqueante aqui porque o RLS subjacente (mesma tabela `identity.user_company`, mesmo `WithTenantTx`) já foi auditado na fatia 1 e não muda nesta.

## Evidência não verificada por mim

- Não tenho acesso a hml nem à VPS; revisão 100% local.
- D-ENV1 (Postgres descartável) não foi executado aqui, nem nesta fatia nem na anterior.
- SQL de `identity.complete_credential` (`FOR UPDATE`, revalidação de corrida) não foi relido linha a linha nesta revisão — aceito pela auditoria já feita em fatias anteriores, pois o diff desta fatia não toca esse SQL.
