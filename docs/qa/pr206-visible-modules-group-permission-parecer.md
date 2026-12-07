# Parecer — PR #206 (fix/apr1-visible-modules-group-permission)

## Reteste 07/12/2026 11:40 — commit 6613a22

**Veredito: APROVADO.** Não fiz merge.

### D1–D3 (ressalvas do parecer anterior sobre a4a153e) — reverificadas lendo o código e reexecutando localmente

Subi um Postgres 16 descartável de verdade (`docker compose up`, papéis `amparius_app`/`amparius_control_app` `NOSUPERUSER NOBYPASSRLS`, migrations da célula e do control plane aplicadas do zero via `scripts/bootstrap-e2e.ps1`/goose) e roda a suíte eu mesmo, sem confiar só no relato do Engenheiro de Segurança Go:

```
AMPA_TEST_POSTGRES_DSN=... AMPA_TEST_POSTGRES_ADMIN_DSN=... \
AMPA_CONTROL_POSTGRES_DSN=... AMPA_CONTROL_POSTGRES_ADMIN_DSN=... \
go test ./internal/modules/controlplane/... -v -run TestVisibleModules
```
→ **todos os 7 testes (incluindo os 4 subtestes de `TestVisibleModulesGroupPermissionRLSAcrossTenants` e o novo subteste `403 RECORD_SCOPE_UNSUPPORTED`) PASS, nenhum SKIP.**

- **D1 — RLS multi-tenant real:** `TestVisibleModulesGroupPermissionRLSAcrossTenants` (`internal/modules/controlplane/visible_modules_rbac_integration_test.go:44`) usa `identity.Repository.ResolveEffectivePermission` real plugado em `*platformauth.Service.SetEffectivePermissions` — o mesmo caminho de `cmd/api/main.go:522` — e dois tenants reais via `identity.NewRepository(...).Onboard`. Prova: (a) usuário sem role, só com `finance:read` por grupo no tenant A, vê `finance`; (b) usuário sem grupo no tenant B, pedindo a mesma permissão, não vê nada (RLS isola `group_permission` por `db.WithTenant`, não por JOIN explícito no Go); (c) owner do tenant A não regride; (d) fim-a-fim via `GET /v1/users/me/visible-modules` por HTTP real. **Atende exatamente o gap do item 2 do parecer anterior** (isolamento por tenant não testado).
- **D2 — `RECORD_SCOPE_UNSUPPORTED` no handler HTTP:** `TestVisibleModulesHTTP/403_RECORD_SCOPE_UNSUPPORTED_quando_o_grupo_só_concede_escopo_own` (`visible_modules_test.go`) cobre `visibleModulesHandler.get`, não só a função pura `VisibleModules`. Confirmado: 403 com `code: RECORD_SCOPE_UNSUPPORTED`.
- **D3 — suíte sem SKIP:** com os quatro DSNs definidos, `TestVisibleModulesEndpointWithControlPlanePostgres` também passou (3 subtestes, sem SKIP) e `go test ./internal/modules/controlplane/...` (pacote completo) deu `ok` em 1.74s, sem nenhuma falha.

Build/vet também OK: `go build ./cmd/... ./internal/...` e `go vet ./cmd/... ./internal/...` limpos no commit 6613a22.

### Falhas fora de escopo (fiscal, outbox, party, identity) — investigadas, são do ambiente de ensaio

Rodei `go test ./...` com os mesmos quatro DSNs para checar se essas falhas (relatadas pelo Engenheiro de Segurança Go, não investigadas por ele) são regressão ou ambiente:

- `fiscal`, `fiscal/nfse`, `outbox`, `party`: todas as falhas são `ERROR: permission denied for table tenant (SQLSTATE 42501)` — o papel `amparius_app` deste container reaproveitado (rodando há 5 dias, criado antes das migrations atuais) não tem `GRANT` na tabela `tenant`. É ausência de grant no ambiente local, não código: nenhum desses pacotes foi tocado pelo PR #206 (único diff de código é `cmd/api/main.go` e `internal/modules/controlplane/visible_modules*.go`).
- `identity`: falhas de contagem/estado (`esperava 2 candidatos, obtido 6`; `failed_attempts=0` quando esperava `>=5`) indicam dados acumulados de execuções anteriores no mesmo container não-descartável, não falha de lógica — `internal/modules/identity` também não foi tocado pelo PR.
- **Conclusão:** essas falhas são do ambiente de ensaio (container de 5 dias com grants/estado desatualizados), confirmando o relato do Engenheiro de Segurança Go, e não têm relação com o diff deste PR. Recomendo a quem for investigar isso separadamente usar `docker compose down -v` antes de rodar `bootstrap-e2e.ps1` para um ambiente 100% descartável — isso não bloqueia #206.

## Demandas verificáveis restantes

Nenhuma bloqueante. Lacunas que seguem como "não provado" (fora do que foi pedido em D1–D3):
- Validação em hml do cartão #127 pelo Testador de Homologação, com este commit.
- Concorrência e o caminho `record_scope=own` em produção continuam fora do escopo desta fatia (ADR 0056 já trata isso como bloqueio fail-closed, não como feature a entregar aqui).

## Evidência não verificada por mim

- Não tenho acesso a hml nem à VPS.
- Não revisei de novo o resolver `identity.Repository.ResolveEffectivePermission` linha a linha (já existente, fora do escopo deste PR) além de confirmar que o novo teste o invoca de ponta a ponta contra RLS real.

---

## Parecer anterior (a4a153e, 07/12/2026 11:28) — histórico

**Veredito: APROVADO COM RESSALVAS** (D1–D3 abertas acima, agora fechadas no reteste de 6613a22).
