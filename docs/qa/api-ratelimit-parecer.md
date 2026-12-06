# Parecer QA — API-RATELIMIT (rate limit geral da API)

- **PR:** https://github.com/alltomatos/amparius/pull/188
- **Branch/commit revisado:** `feat/api-ratelimit-v2` @ `e67f060`
- **Base real (merge-base):** `main` @ `2e159ab` (confirmado por
  `git merge-base`; o stat relatado pelo engenheiro, +1039/−116 em 13
  arquivos, bate exatamente contra essa base — uma base antiga usada à toa
  trazia ruído de migrations não relacionadas, descartado)
- **Worktrees usadas:** `D:\dev\amparius-ratelimit-v2` (revisão/testes, HEAD
  detached em `e67f060`) e `D:\dev\amparius-qa-ratelimit` (só para este
  parecer, branch `docs/api-ratelimit-parecer` a partir de `origin/main`)
- **Revisor:** Analista de Sistemas Amparius
- **Data:** 2026-12-06
- **Veredito: APROVADO.** Sem merge, sem deploy, sem VPS.

## 1. O que foi revisado

13 arquivos, +1039/−116: `cmd/api/main.go`, `docs/adr/0060-...md`,
`internal/modules/identity/login_http.go`,
`internal/modules/identity/trusted_proxies.go` (removido),
`internal/platform/clientip/{clientip,clientip_test}.go` (novo, extraído),
`internal/platform/config/{config,config_test}.go`,
`internal/platform/http/{ratelimit,ratelimit_test,server}.go`,
`internal/platform/ratelimit/{ratelimit,ratelimit_test}.go`.

## 2. Os oito pontos pedidos

**(1) Isolamento entre tenants e entre usuários.** A chave pós-auth é
`tenantID.String() + ":" + principal.UserID.String()`
(`ratelimit.go:135`), nunca e-mail. `Limiter.allowAt` mantém um
`map[string][]time.Time]` por chave, totalmente independente entre chaves
(`ratelimit.go` em `internal/platform/ratelimit`). Testado por
`TestRateLimitDoisTenantsTemCotasIndependentes` e
`TestRateLimitUsuarioANaoAfetaUsuarioB`, ambos PASS nesta revisão.

**(2) X-Forwarded-For forjado sem proxy confiável não burla o limite.**
`clientip.From` só lê o cabeçalho quando o peer TCP imediato
(`r.RemoteAddr`) está na allowlist `AUTH_TRUSTED_PROXY_CIDRS`; sem proxy
confiável configurado, `TrustedProxies.Trusts` com `nets` vazio devolve
sempre `false` e o IP vem do peer real. Testado por
`TestRateLimitPreAutenticacaoPorIPNaoConfiaEmCabecalhoForjadoSemProxyConfiavel`
(PASS) e pelos 4 testes de `clientip_test.go` (PASS).

**(3) Extração para `clientip` não mudou o comportamento do login/ajuda.**
Confirmado por leitura: `login_http.go` ficou só com um alias fino
(`clientIPFrom` chama `clientip.From`), a lógica movida é byte-a-byte a
mesma (mesmos comentários, mesma ordem de checagem). `PublicLoginRoutes`
troca o tipo do parâmetro para `*clientip.TrustedProxies`, API pública
inalterada em assinatura efetiva. Pacote `identity` inteiro roda PASS
(24,5s, Postgres 16 migrado até 66, com os testes de login,
anti-enumeração, lockout e latência que antes ficavam `SKIP` por falta de
DSN — desta vez com `AMPA_TEST_POSTGRES_DSN` definido, todos passaram).

**(4) `PermissionFunc`/`RequireResolved` preservados sem regressão.** Em
`server.go`, o `diff` só envolve o `route.Handler` existente com
`rateLimiter.wrapPostAuth(...)` e envolve o resultado de
`auth.RequireResolved`/`auth.Require` com `rateLimiter.wrapPreAuth(...)` —
a chamada de `auth.RequireResolved(options.Authenticator,
route.PermissionFunc, s.logger)` não muda nenhum argumento. Testado por
`TestAuthenticatedRouteRequiresGateAndComposesScope` (PASS, pré-existente,
não alterado pelo PR).

**(5) Rotas isentas realmente isentas; nenhuma `/v1` autenticada
escapando.** `/healthz` e `/readyz` são registradas em `s.mux.HandleFunc`
antes do loop que cria `rateLimiter`, fora de
`AuthenticatedRoutes`/`SelfServiceRoutes`/`PublicRoutes` — isentas por
construção, não por lista. `/v1/auth/*` continua em `PublicRoutes`, que o
`for` do rate-limit geral nem percorre (só tem seu próprio rate-limit do
ADR 0048). O `wrapPreAuth`/`wrapPostAuth` envolve **todo** item dos dois
`for`s de `AuthenticatedRoutes` e `SelfServiceRoutes`, sem exceção condicional
— nenhuma rota dessas duas listas escapa. `TestRateLimitHealthzEIsento`
PASS. Nota (não bloqueante): `/admin/v1/*` (`PlatformRoutes`) não é
coberto por este middleware — está fora do escopo declarado do ADR 0060
("rotas `AuthenticatedRoute`/`SelfServiceRoute` registradas em
`server.go`"), mas vale registrar que a superfície administrativa segue
sem rate-limit geral se isso não for intencional.

**(6) 429 nunca devolve dado parcial.** `writeRateLimited` sempre chama
`writeJSON` com o corpo de erro padrão (`code`/`message`/`details`/
`traceId`) e `return` antes de qualquer `next.ServeHTTP` — não há caminho
em `wrapPreAuth`/`wrapPostAuth` que escreva no `ResponseWriter` antes de
decidir `Allowed`. `TestRateLimitAcimaDoLimiteResponde429ComRetryAfter`
PASS, confirma `Retry-After` presente e ≥ 1.

**(7) Memória do contador limitada.** Por chave, o slice de tentativas é
podado a cada chamada (`kept := ... at.After(cutoff)`) e nunca cresce além
de `max+1` entradas; uma chave que fica sem tráfego é removida do mapa
(`delete(l.attempts, key)`) **na próxima chamada para essa mesma chave**,
não por um sweep de fundo. **Achado não bloqueante:** não há limite para o
número total de chaves distintas simultâneas — um atacante rotacionando IPs
(camada pré-auth) continuaria criando entradas novas no mapa sem nunca
revisitar a mesma chave para disparar a limpeza; em memória isso é um
crescimento ilimitado de longo prazo, só mitigado por reinício do processo.
Não é regressão (o rate-limit de login do ADR 0048 tem a mesma forma), e o
volume de IPs/tenant+usuário distintos numa única célula é pequeno na
prática — registro para o Líder decidir se quer um sweep periódico numa
fatia futura.

**(8) Padrões e gatilho de revisão para múltiplas réplicas documentados.**
Tabela de 6 variáveis `RATE_LIMIT_*` com valor padrão no ADR §2; §4 nomeia
explicitamente a lacuna ("se uma célula passar a rodar mais de uma réplica
do `cmd/api`... cada réplica aplica o limite de forma independente") e o
gatilho de revisão (trocar para Redis quando isso acontecer), coerente com
a decisão equivalente já aceita no ADR 0048 §6.

## 3. Compatibilidade com AGENTS.md / ADR 0048 / ADR 0058

- Sem migration, sem alteração de schema — consistente com uma fatia de
  plataforma pura.
- Reaproveita (não duplica) a allowlist de proxy confiável do ADR 0048,
  conforme o próprio ADR 0048 §6 já previa generalizar.
- Não toca OIDC/MFA/NFS-e, conforme adiado para o projeto (confirmado:
  nenhum arquivo de `internal/modules/identity/oidc` ou fiscal aparece no
  diff).
- `isWriteMethod`/limites distintos leitura-escrita não colidem com nenhuma
  regra do ADR 0058 (financeiro); nenhuma rota financeira foi alterada.

## 4. Execução real

Worktree isolada `D:\dev\amparius-ratelimit-v2` (HEAD detached em
`e67f060`), sem tocar o checkout principal (que tinha mudanças locais não
commitadas de outra fatia, preservadas):

- `go build ./...`: limpo.
- `go vet ./...`: limpo.
- `go test ./internal/platform/clientip/... ./internal/platform/ratelimit/...
  ./internal/platform/http/... ./internal/platform/config/...`: todos
  PASS (ver lista de nomes de teste na seção 2; nenhum `FAIL`, um `SKIP`
  em `TestReadyzP95`, que exige variável de ambiente de benchmark opcional
  e não faz parte do escopo desta fatia).
- Postgres 16 descartável (container `postgres:16`, porta 55440), role
  `amparius_app` `NOSUPERUSER`/`NOBYPASSRLS`, `goose up` até a migration
  **66** real; `go test ./internal/modules/identity/...` com
  `AMPA_TEST_POSTGRES_DSN`/`AMPA_TEST_POSTGRES_ADMIN_DSN` definidos: **PASS**
  (24,5s), incluindo os testes de login/anti-enumeração/lockout/latência
  que o engenheiro só rodou localmente sem o papel correto (ver seção 5).
  Container removido ao final.

## 5. Sobre o que o engenheiro declarou como não provado

- **Integração RLS/RBAC local falha por papel Postgres SUPERUSER/BYPASSRLS
  (preexistente):** não reproduzi essa falha — subi `amparius_app` com
  `NOSUPERUSER`/`NOBYPASSRLS` desde o início (mesmo procedimento das
  revisões anteriores desta semana) e o pacote `identity` passou inteiro,
  sem pular nenhum teste de RLS/RBAC. Isso é evidência de que a causa é
  mesmo de ambiente local do engenheiro (papel configurado errado), não do
  código desta fatia — mas não é prova de que o ambiente dele especificamente
  tem esse problema, só de que o código funciona com o papel correto.
  **Não bloqueia.**
- **Sem smoke em API rodando:** não fiz smoke em processo `cmd/api` real
  (nem pedido aqui); os testes de `internal/platform/http` já simulam o
  roteamento com `httptest`, cobrindo o comportamento do middleware.
  **Não bloqueia o merge; é pré-requisito de hml, não de code review.**
- **Sem teste com várias réplicas:** esperado — a limitação é a decisão
  documentada do ADR §4, não um teste faltante desta fatia. **Não bloqueia.**
- **Sem Authenticator OIDC real:** fora de escopo (OIDC adiado). **Não
  bloqueia.**

## 6. Achados (nenhum bloqueante)

1. `/admin/v1/*` fica fora do rate-limit geral (seção 2, item 5) — registrar
   se isso é intencional.
2. Crescimento do número de chaves no mapa do limitador não tem sweep de
   fundo, só limpeza lazy por chave (seção 2, item 7) — aceitável no volume
   atual, candidato a fatia futura se a allowlist de proxy mudar e expuser
   mais IPs variáveis à camada pré-auth.

## 7. Veredito

**APROVADO.** Os oito pontos pedidos foram verificados por leitura e por
execução real (build, vet, suíte completa dos quatro pacotes de
plataforma e do pacote `identity` inteiro, todos PASS em Postgres 16
migrado até 66 com papel não-superusuário). Nenhuma lacuna encontrada é
bloqueante; duas são registradas como achados não bloqueantes para decisão
do Líder. Pode seguir para hml. Sem merge realizado; parecer nesta branch
própria `docs/api-ratelimit-parecer`, sem tocar os arquivos do PR #188.
