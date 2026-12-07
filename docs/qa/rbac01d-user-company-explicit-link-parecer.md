# Parecer — fatia 1 RBAC/Financeiro: vínculo usuário-empresa explícito (e50bc68)

**Branch:** `fix/rbac-user-company-explicit-link`, SHA `e50bc68` (base `6613a22`).
**Veredito: APROVADO.** Revisão só leitura; nenhum arquivo de código alterado; nenhum deploy/merge feito.

## 1) Diff contra ADR 0056/0058, DER e contrato

Li `internal/modules/identity/rbac_admin.go`, `rbac_admin_http.go`, `user_admin.go` e `docs/contracts/identity-rbac-admin-v1.md` (diff completo, não resumo).

- **`ensureCompanyInTenant`** (`rbac_admin.go`): `SELECT EXISTS(... FROM identity.company WHERE tenant_id = $1 AND id = $2)` dentro de `database.WithTenantTx` — corre sob RLS (`app.tenant_id` fixado pela transação), então a consulta já não alcançaria empresa de outro tenant mesmo sem o filtro explícito; o filtro explícito é defesa em profundidade, coerente com o padrão do resto do arquivo (ex.: `ensureUserExists`).
- Chamada em **`AssignUserGroup`** (antes do INSERT/chamada à função SECURITY DEFINER) e em **`CreateAccessUserIdempotent`** (no loop de validação pré-planejamento, antes de abrir a `WithTenantTx` de escrita, junto com `CoversPermissions`) — **em ambos os pontos, validada antes de qualquer escrita**, igual ao padrão já usado para a regra de subconjunto/anti-escalada.
- **Erro reaproveitado, não criado:** `ErrCompanyNotAllowed` já existe em `login_service.go:39` (usado pelo login quando a empresa não está vinculada ao usuário). O handler HTTP (`rbac_admin_http.go`) mapeia para `403 COMPANY_NOT_ALLOWED` com mensagem própria ("empresa não pertence ao tenant") — **não a mensagem fixa do login** ("empresa não vinculada ao usuário"), então não há confusão de mensagem entre os dois contextos para quem lê a resposta.
- **Sem vazamento de existência entre tenants:** a resposta para "empresa existe mas é de outro tenant" e "empresa não existe" é idêntica (`403 COMPANY_NOT_ALLOWED` genérico) — não dá para o chamador diferenciar os dois casos, que é o comportamento esperado para não revelar a existência de uma empresa de outro tenant.
- Contrato (`identity-rbac-admin-v1.md`) atualizado corretamente: documenta que qualquer empresa do tenant é aceita (não só a ativa da sessão) em `POST /v1/identity/users` e `PUT .../groups/{groupId}`, e lista `403 COMPANY_NOT_ALLOWED` na tabela de erros.
- Não encontrei contradição com ADR 0056 (grupos só somam, nunca restringem) nem com ADR 0058 — a mudança é estritamente uma validação de pertencimento ao tenant, não altera a semântica de interseção vínculo×permissão.

## 2) Testes reexecutados (Postgres local, container `amparius-postgres` já em pé, portas padrão)

```
AMPA_TEST_POSTGRES_DSN=postgres://amparius_app:amparius_app@localhost:5432/amparius?sslmode=disable
AMPA_TEST_POSTGRES_ADMIN_DSN=postgres://amparius:amparius@localhost:5432/amparius?sslmode=disable
go test ./internal/modules/identity/... -run 'RBAC01D|RBAC01C|RBAC01B' -v
```

**Resultado: PASS, ok, 11.656s.** Confirmo o relato do Engenheiro Go, incluindo os 3 subtestes novos de `TestRBAC01DAssignUserGroupCompanyCrossTenant`:
- (a) `companyId` de outro tenant → 403 `COMPANY_NOT_ALLOWED`, e confirmei via consulta direta que nem `identity.user_company` nem `identity.user_group` foram gravados (sem vínculo parcial).
- (b) `companyId` de outra empresa do mesmo tenant → aceito, grava `identity.user_company`.
- (c) criação de usuário com `companyId` de outro tenant → 403, e `identity.app_user` confirmado com `count = 0` (nenhum usuário criado).

`go vet ./internal/modules/identity/...` limpo.

## 3) As 5 falhas pré-existentes (TestAUTH01B*/TestAUTH01D0*) — não são regressão desta fatia

```
go test ./internal/modules/identity/... -run 'AUTH01B|AUTH01D0' -v
```

Falham, no commit `e50bc68`:
- `TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration`
- `TestAUTH01BResolveLoginCandidatesAcrossTenantsAndNoBypassRLS`
- `TestAUTH01BLoginAntiEnumerationLockoutAndRecovery`
- `TestAUTH01BLoginAuditNeverPersistsPII`
- `TestAUTH01BLoginPendingAuthIsReachableViaLogin`

**Reproduzi as mesmas 5 falhas, com as mesmas mensagens, no commit-base `6613a22`** (checkout em worktree isolado `git worktree add`, sem tocar a árvore de trabalho da branch em revisão), contra o mesmo Postgres. Ou seja: **pré-existem à fatia 1, não são introduzidas por `e50bc68`** — o diff deste PR não toca nenhum arquivo de login (`login_service.go`, `login_integration_test.go`, `auth01d0_company_selection_test.go`), só `rbac_admin.go`, `rbac_admin_http.go`, `user_admin.go` e o contrato.

**Causa provável (não é regressão de segurança):** as mensagens de erro (`obtido 6` candidatos quando esperava 2; `failed_attempts=0` quando esperava `>=5`; 1 linha de auditoria quando esperava 2) são sintoma de **dados acumulados de execuções anteriores no mesmo container Postgres não-descartável** (o mesmo container reaproveitado de dias atrás, já identificado em reteste anterior do PR #206 como causa de falhas similares em outros pacotes). Não é uma regressão de lockout/anti-enumeração/auditoria causada por este PR.

**Isso não bloqueia esta fatia**, porque:
1. O diff não toca o código que essas falhas exercitam.
2. As falhas são idênticas, byte a byte na mensagem, no commit anterior ao PR.

**Mas não posso afirmar que o próprio recurso de lockout/anti-enumeração/auditoria está saudável hoje** — isso exige rodar a suíte `AUTH01B/AUTH01D0` contra um Postgres **recém-criado** (não o container reaproveitado), o que não fiz aqui porque está fora do escopo desta fatia e exigiria derrubar/recriar o ambiente compartilhado com outras revisões em andamento.

### Demanda verificável (não bloqueante para esta fatia, mas recomendo abrir cartão separado)
**D-ENV1:** Rodar `go test ./internal/modules/identity/... -run 'AUTH01B|AUTH01D0'` contra um Postgres **descartável e recém-provisionado** (`docker compose down -v` antes do `bootstrap-e2e.ps1`) e colar o resultado. Critério de aceite: as 5 falhas desaparecem (confirmando ambiente) ou persistem (aí sim é regressão real a investigar, em outro cartão — lockout/anti-enumeração/auditoria são sensíveis e merecem investigação própria, não devem ficar só "atribuídas ao ambiente" sem essa prova final).

## 4) Lacunas do contrato para o Frontend

- O contrato ainda não lista um endpoint para o Frontend **listar todas as empresas do tenant** (para montar o seletor de `companyId` no vínculo) — hoje o Frontend precisaria conhecer os IDs por outro caminho. Confirmei em `docs/contracts/identity-rbac-admin-v1.md` que não há endpoint `GET /v1/identity/companies` ou equivalente documentado.
- O contrato lista `403 COMPANY_NOT_ALLOWED` na tabela de erros, mas não tem uma seção de exemplo de payload de erro para esse código especificamente (os outros 403 do arquivo têm exemplo). Sugiro completar antes do Frontend implementar o tratamento.

### Demandas verificáveis para o Frontend (via Líder, antes da tela de vínculo usar múltiplas empresas)
- **D-FE1:** Contrato expor (ou apontar para) um endpoint existente que liste as empresas do tenant, para popular o seletor de `companyId`.
- **D-FE2:** Contrato incluir exemplo de resposta `403 COMPANY_NOT_ALLOWED` (corpo JSON) ao lado da entrada na tabela de erros.

## Evidência não verificada por mim

- Não tenho acesso a hml nem à VPS; esta revisão é 100% local.
- Não revalidei a suíte `AUTH01B/AUTH01D0` contra Postgres descartável (ver D-ENV1) — confirmei apenas que as 5 falhas são idênticas entre `e50bc68` e `6613a22`, não que o recurso de lockout está de fato saudável hoje.
- Migrations 0057/0065/0066 e `CoversPermissions` (citadas pelo Engenheiro Go como já cobrindo escrita transacional, backfill idempotente e anti-escalada) não foram relidas linha a linha nesta revisão — aceito a afirmação porque os testes `RBAC01B`/`RBAC01C` que exercitam esse comportamento passaram.
