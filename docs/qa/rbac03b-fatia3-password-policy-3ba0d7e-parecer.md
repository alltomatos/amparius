# Parecer QA — RBAC/Acessos fatia 3 (D-PWD1, reset de senha por admin, remoção do convite legado)

- **Branch:** `feat/rbac-fatia3-password-policy`, commit `3ba0d7e08ad790659218397bc98e74e8138c3cbc`.
- **Base:** `origin/main` @ `db747e7` (fatias 1/2 já mergeadas).
- **Escopo:** `password_policy.go` (novo), `login_http.go`, `login_service.go`,
  `user_admin.go`, `user_admin_http.go`, `rbac_admin_http.go`, `cmd/api/main.go`,
  `migrations/0067_identity_admin_reset_password.sql`, `rbac03b_password_policy_test.go` (novo),
  `rbac01c_backfill_user_company_test.go`, `login_integration_test.go`, contratos
  `auth-login-v1.md` e `identity-rbac-admin-v1.md`. Sem alteração de código, sem merge.

## Veredito: APROVADO COM RESSALVAS

## 1. Leitura do diff

- **D-PWD1 (`password_policy.go`):** mín. 6 caracteres (contagem em runas,
  não bytes — não penaliza acentuação), exige letra e número, senha vazia
  cai na mesma regra. Chamado antes de qualquer I/O com o token em
  `completeCredential` (`login_service.go:493-496`) — não depende do estado
  do token nem o consome, preservando a ordem de validação que já evita
  vazar existência de token. No reset por admin (`user_admin_http.go`),
  `validatePassword` roda antes do hash e de qualquer escrita.
- **Correção da sobreposição de erro (ressalva D-FE1 do parecer anterior,
  `docs/qa/rbac03-ativacao-web-eb5b3b8-parecer.md`):** `login_http.go:195-201`
  removeu `payload.Password == ""` da checagem de corpo malformado; senha
  vazia agora cai em `ErrPasswordPolicy` → `400 PASSWORD_POLICY` com mensagem
  própria, não mais `"corpo inválido"` misturado com `"dados inválidos"` de
  token inexistente. Isso resolve a fragilidade de comparação de string
  (`Activation.jsx:65`) apontada naquele parecer — o frontend poderá migrar
  para checar `code === "PASSWORD_POLICY"` em vez de comparar `message`.
  **Pendência:** o frontend (`web/staging/app/src/Activation.jsx`) ainda não
  foi atualizado nesta fatia; a comparação de string antiga continua lá e,
  pelo novo contrato, nunca mais vai cair no ramo "corpo inválido" por senha
  vazia — o ramo morre sem ser removido. Não é regressão funcional (o 400
  PASSWORD_POLICY ainda aparece como erro inline, só que com código/mensagem
  diferentes do que o teste `activation.test.jsx:43` espera), mas o teste
  `it.each` daquele arquivo fixa `[400, "VALIDATION_ERROR", "corpo inválido",
  "corpo inválido"]`, que não reflete mais o contrato real — deveria ser
  `[400, "PASSWORD_POLICY", "...", "..."]`. Recomendo demanda ao Frontend.
- **`AdminResetPassword` / migration 0067:** função `SECURITY DEFINER` com
  `search_path` fixo (`identity, public`), `require_context_tenant` antes de
  qualquer leitura, `SELECT ... FOR UPDATE` escopado por `tenant_id` e `id`
  (nunca alcança linha de outro tenant mesmo com o `userId` certo
  "adivinhado"), bloqueio explícito de `pending_auth` com `ERRCODE P0002`
  (distinto de "não encontrado"/"versão divergente", permitindo a camada Go
  mapear para `409 USER_PENDING_ACTIVATION` em vez de um 404/409 genérico
  incorreto), concorrência otimista por `version`, bump de
  `permission_version` (mesmo efeito de `deactivate`) e `REVOKE ALL ...
  FROM PUBLIC` com `GRANT` só para `amparius_app`. `AdminResetPassword`
  (Go) chama `RevokeAllRefreshTokens` explicitamente depois, mesmo padrão de
  `DeactivateUser` — sessão antiga cai de imediato, não só no próximo
  refresh.
- **Remoção do convite legado:** `InviteRoutes`/`LoginService.Invite`/
  `POST /v1/auth/invite` removidos do lado Go de forma limpa — `go build`
  nos pacotes `internal/...` e `cmd/...` está limpo, sem referência
  pendente. O próprio contrato (`auth-login-v1.md`, seção "`POST
  /v1/auth/invite` (removido na fatia 3)") já documenta honestamente: **"O
  client web ainda não foi migrado para o novo endpoint nesta fatia... o
  modal 'Convidar usuário' existente deixa de funcionar até essa
  migração."**
  **Confirmado por mim, não só no contrato:** `web/staging/app/src/modules/configuracoes/access-api.js:3`
  ainda exporta `invitePath = "/v1/auth/invite"`, e
  `AccessAdmin.jsx:335` renderiza um formulário ativo ("Gerar convite") que
  faz `POST` nesse path. Com este backend em produção, esse botão passa a
  devolver 404 (rota removida de `cmd/api/main.go`) — é uma quebra real de
  tela em produção, não só uma lacuna de contrato. **Isto bloqueia o deploy
  conjunto** (backend + web nesse estado) até o Frontend migrar o modal para
  `POST /v1/identity/users`; não bloqueia a aprovação do código Go em si,
  que está correto e documentado.

## 2. Testes reexecutados localmente (evidência própria)

Sem `AMPA_TEST_POSTGRES_DSN`/`AMPA_TEST_POSTGRES_ADMIN_DSN`, a suíte pula
todos os testes de integração (confirmado por uma primeira rodada só com
`go test ./internal/modules/identity/...`, que terminou em 0.3s com vários
`SKIP`). Para reexecutar de verdade, subi um Postgres 16 descartável:

```
docker run --rm -d --name rbac3qapg -p 127.0.0.1::5432 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine
docker exec rbac3qapg psql -U postgres -c "CREATE ROLE amparius_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS"
docker exec rbac3qapg psql -U postgres -c "CREATE DATABASE amparius OWNER postgres"
GOOSE_DRIVER=postgres GOOSE_DBSTRING=postgres://postgres@127.0.0.1:<porta>/amparius?sslmode=disable goose -dir migrations up
 -> goose: successfully migrated database to version: 67   (todas as 67, incluindo a 0067, sem erro)

AMPA_TEST_POSTGRES_DSN=postgres://amparius_app@.../amparius?sslmode=disable \
AMPA_TEST_POSTGRES_ADMIN_DSN=postgres://postgres@.../amparius?sslmode=disable \
go test ./internal/modules/identity/... -v
 -> PASS em todos os testes do pacote, 0 FAIL, 0 SKIP
 -> ok github.com/alltomatos/amparius/internal/modules/identity 37.382s
```

Inclui, especificamente da fatia 3, todos PASS:
`TestFatia3PasswordPolicyMatrix` (matriz de 15 subcasos: bootstrap/complete,
recovery/complete e reset por admin × 5 senhas cada),
`TestFatia3AdminResetPasswordPendingActivation` (409
USER_PENDING_ACTIVATION), `TestFatia3AdminResetPasswordCrossTenant` (404
USER_NOT_FOUND cross-tenant via RLS, senha original do tenant B intacta).
Tempo total (37s) e resultado batem exatamente com o relatado pelo
Engenheiro Go — nenhuma divergência. Container descartável removido ao final
(`docker rm -f rbac3qapg`).

`go vet ./internal/... ./cmd/...` e `go build ./internal/... ./cmd/...`: sem
saída, ambos limpos. (`go vet ./...`/`go build ./...` sem escopo falham por
um diretório `tmp/rbac-final-debb84b30a/...` fora do módulo, alheio a esta
mudança — não investiguei, não é meu escopo.)

## 3. Achados — ressalvas

- **D-FE3 (novo, bloqueia deploy conjunto):** `web/staging/app/src/modules/configuracoes/access-api.js`
  e `AccessAdmin.jsx` ainda chamam `POST /v1/auth/invite`, removido nesta
  fatia. O próprio contrato já avisa disso, mas friso que é uma quebra
  funcional real (não hipotética) de uma tela em produção hoje. Demanda:
  Frontend migrar o modal "Gerar convite"/"Convidar usuário" para
  `POST /v1/identity/users` (contrato `identity-rbac-admin-v1.md`) **antes**
  ou **no mesmo deploy** que este backend sobe; até lá, não subir este
  backend para hml/produção sem o web correspondente.
- **D-FE4 (novo, não bloqueia esta fatia Go):** `web/staging/app/tests/activation.test.jsx:43`
  e a lógica de `Activation.jsx:65` (comparação de string
  `"dados inválidos"`/`"corpo inválido"`) ficaram desalinhadas com o novo
  contrato: senha vazia não cai mais em `VALIDATION_ERROR`/"corpo inválido",
  e sim em `PASSWORD_POLICY`. Demanda: Frontend atualizar `Activation.jsx`
  para tratar `code === "PASSWORD_POLICY"` (em vez de comparar `message`) e
  ajustar o teste — isto também resolve de vez a ressalva D-FE1 do parecer
  da fatia 2 web.
- **D-PWD1 confirmada corretamente implementada** nos três pontos de
  entrada (bootstrap, recovery, reset admin), com teste de matriz cobrindo
  os limites (5 vs. 6 caracteres, só letra, só número, vazia).
- **D-RLS1 (pendência da fatia 2) resolvida para o reset de senha:**
  `TestFatia3AdminResetPasswordCrossTenant` prova isolamento cross-tenant via
  RLS/SECURITY DEFINER. Não cobre, porque está fora de escopo desta fatia,
  os demais endpoints de ciclo de vida de usuário (PATCH, deactivate etc.) —
  presumo, sem verificar aqui, que já tinham cobertura equivalente de
  fatias anteriores.
- **Nenhuma regressão de segurança:** `pending_auth` recusa reset (409,
  caminho correto é `resend-invite`); sessões antigas são revogadas no
  reset; `permission_version` incrementa; nenhuma escrita parcial (função é
  transacional, `FOR UPDATE` dentro do mesmo statement).

## Evidência não verificada por mim

- `go vet`/`go build` sem escopo (`./...`) falham por um diretório temporário
  de toolchain fora do módulo, não relacionado a este diff — não investiguei
  a causa raiz nem se afeta outra coisa no repositório.
- Não testei manualmente via HTTP real (curl/Postman) os três novos códigos
  de erro na API rodando; a evidência vem dos testes de integração Go
  (`httptest`), que já simulam a camada HTTP completa.
- Não verifiquei se outra tela ou integração (além de `AccessAdmin.jsx`)
  chama `/v1/auth/invite` ou `LoginService.Invite` fora do escopo de
  `web/staging` (ex.: scripts de onboarding, seeds, documentação de API
  externa) — o grep cobriu só o diretório `web`.
