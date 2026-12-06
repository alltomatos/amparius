# Parecer QA — API-RATELIMIT-2 (varredura/teto, cota do /admin/v1, correção do XFF)

- **PR:** #190 (feat/api-ratelimit-2-sweep, head `2bee380`, base `main` @ `73cbd65`)
- **Diff:** 10 arquivos, +734/−42, sem migration (confirmado por
  `git diff --stat 73cbd65 2bee380`, bate exatamente com o relatado)
- **Worktrees:** `D:\dev\amparius-ratelimit2` (revisão/testes, detached em
  `2bee380`) e `D:\dev\amparius-qa-ratelimit2` (só este parecer, branch
  `docs/api-ratelimit-2-parecer` a partir de `origin/main`)
- **Revisor:** Analista de Sistemas Amparius
- **Data:** 2026-12-06
- **Veredito: APROVADO.** Sem merge, sem deploy, sem VPS.

## O que foi revisado

Fecha as 3 lacunas não bloqueantes do parecer anterior
(`docs/qa/api-ratelimit-parecer.md`): varredura de fundo + teto de chaves em
`internal/platform/ratelimit/ratelimit.go`; cota própria para `/admin/v1/*`
em `internal/platform/http/{ratelimit,server}.go`; correção de
`clientip.From` para usar o último elemento não confiável de
`X-Forwarded-For` em vez do primeiro.

## (a) Impacto no login/ajuda (item 3 — mudança de comportamento do XFF)

**Confirmado: é correção de uma falha de segurança preexistente, não
regressão.** O comportamento antigo (primeiro elemento do XFF) era
forjável pelo próprio cliente: como um proxy que *acrescenta* o IP
observado ao cabeçalho (padrão de Caddy/nginx) nunca sobrescreve o que o
cliente mandou, o cliente podia enviar `X-Forwarded-For: qualquer-coisa` e,
mesmo atrás do proxy confiável, o primeiro elemento continuava sendo o que
ele mesmo escreveu — um atacante podia rotacionar esse valor para burlar o
rate-limit/lockout de login por IP (ADR 0048) sem nunca mudar seu IP real.

A correção lê da direita para a esquerda e pula qualquer elemento que seja,
ele próprio, um proxy confiável conhecido, devolvendo o primeiro que não é
— ou seja, o IP que o **proxy confiável** observou, não o que o cliente
escreveu. Com `AUTH_TRUSTED_PROXY_CIDRS=172.20.0.1/32` (Caddy de hml, já
confirmado no parecer anterior), o cenário concreto é:

- **Antes:** cliente manda `X-Forwarded-For: 9.9.9.9`; Caddy acrescenta o IP
  real `198.51.100.42`: `"9.9.9.9, 198.51.100.42"`. A API usava `9.9.9.9`
  (forjado) — o atacante trocava esse valor a cada tentativa e nunca era
  pego pelo lockout por IP, mesmo vindo sempre do mesmo IP real.
- **Depois:** a API usa `198.51.100.42` (o que o Caddy observou,
  inforjável pelo cliente) — o lockout/rate-limit por IP volta a valer para
  o IP real do atacante.

Isso **não** afeta o caso comum (sem XFF forjado, peer direto não
confiável): coberto por `TestFromIgnoresForwardedHeaderWithoutTrustedProxy`
e `TestFromIgnoresForwardedHeaderFromUntrustedPeer`, ambos PASS, idênticos
ao comportamento anterior. `login_http.go` não foi tocado nesta fatia (sem
diff contra a base) — toda a mudança está isolada em `clientip.From`,
reaproveitada pelo login via `clientIPFrom` (alias já existente). Executei
o pacote `identity` inteiro com `-race` em Postgres 16 migrado até 66
(`amparius_app` NOSUPERUSER/NOBYPASSRLS): **PASS em 35,6s**, incluindo os
testes de login/anti-enumeração/lockout — não houve regressão observável.

Não colapsa clientes em um IP: isso seria o efeito do **cenário sem** essa
correção de proxy confiável (ou sem allowlist nenhuma, caso em que o
cabeçalho é ignorado e cada cliente usa seu próprio `RemoteAddr`). Com a
allowlist e a correção, cada cliente aparece com seu próprio IP real
(o observado pelo Caddy), não com o IP do Caddy.

## (b) Varredura sem goroutine vazando e sem corrida

`go test -race -count=1` nos quatro pacotes de plataforma (`clientip`,
`ratelimit`, `http`, `config`): **todos PASS**, sem relato de corrida.
`TestStartSweepStopsCleanlyOnContextCancel` e
`TestServerCloseParaVarreduraDeFundoSemVazarGoroutine`
(`ratelimit.go:184-200`, `server.go:126-132`) comprovam que a goroutine de
`StartSweep` encerra no cancelamento do contexto e que `Server.Close()`
(chamado por `cmd/api/main.go` via `closers = append(closers, srv.Close)`,
confirmado no diff de `main.go`) cancela as 6 instâncias de `Limiter`
corretamente; chamar `Close()` duas vezes não trava nem gera pânico.

## (c) Política de teto (`NewLimiterWithCap`/`evictOldestUnblockedLocked`): risco de DoS por rotação de IP

Lido em `ratelimit.go:106-145`: ao estourar `maxKeys` com uma chave nova,
`evictOldestUnblockedLocked` só considera para despejo chaves **não
bloqueadas** (`len(at) >= l.max` é pulado); se todas as chaves rastreadas
estiverem bloqueadas, a chave nova é negada (fail-closed) em vez de crescer
o mapa ou desbloquear alguém. Isso responde diretamente à pergunta: uma
chave já estourada (de um cliente legítimo ou de outro atacante) **nunca**
é despejada por um atacante rotacionando IPs — `TestMaxKeysCapNeverEvictsAnAlreadyBlockedKey`
confirma isso, e `TestMaxKeysCapEvictsOldestUnblockedKeyUnderBurstOfDistinctIPs`
confirma o despejo da chave ociosa mais antiga sob rajada de IPs distintos.

**Risco residual, não bloqueante:** com o teto esgotado só por chaves não
bloqueadas (ex.: muitos IPs legítimos de baixo tráfego, nenhum estourado),
um atacante rotacionando IPs ainda pode **despejar** clientes legítimos
ociosos (não bloqueados) para abrir espaço para si — isso é o próprio
mecanismo pretendido (LRU) e não "degrada" quem está ativo, só expulsa quem
está mais tempo sem requisição recente; o pior caso prático é o cliente
expulso simplesmente reaparecer no mapa na próxima requisição, pagando o
custo de alocação de novo, não de ficar bloqueado incorretamente. Não é um
vetor de negação de serviço contra uma chave específica — é o trade-off
documentado (ADR, teto fixo em 50.000 chaves por limitador × 6 instâncias).
Registrado para acompanhamento, não é motivo de rework.

## (d) `/admin/v1/*`: cotas, isenções, sem regressão em `/v1/auth/*`

Confirmado em `server.go` (diff): `/admin/v1/*` agora é
`wrapPreAuth( auth.RequirePlatform( wrapPlatform( handler ) ) )` — mesma
camada de IP das rotas de tenant, mais uma cota **própria**
(`platformRead`/`platformWrite`), nunca a de tenant+usuário
(`tenantUserRead`/`tenantUserWrite` seguem zeradas/intocadas nessa rota).
`TestRateLimitAdminV1TemCotaPropriaPorUsuarioDePlataforma` prova isolamento
entre dois usuários de plataforma e que a cota é independente da de
tenant+usuário (zerada no teste e ainda assim 200 passa);
`TestRateLimitAdminV1PreAutenticacaoPorIP` prova que o IP bloqueia antes da
autenticação de plataforma rodar. `/v1/auth/*` continua fora de qualquer
camada do rate-limit geral (nenhum diff em `PublicRoutes`/login); `/healthz`
e `/readyz` continuam registrados fora dos três loops, por construção, sem
mudança nesta fatia.

## (e) ADR 0060 atualizado coerentemente

O adendo (`docs/adr/0060-rate-limit-geral-api.md`, seção "Adendo —
06/12/2026") nomeia exatamente as 3 lacunas do parecer anterior, documenta
a nova política de teto/despejo, a cota de `/admin/v1/*` e a correção do
XFF com o cenário de ataque concreto — e já registra, como pendência
própria, o que esta fatia **não prova**: que o Caddy de hml/produção
realmente acrescenta (não sobrescreve) o `X-Forwarded-For`. Essa
transparência é o correto: a fatia de código não pode provar configuração
de infraestrutura fora do repositório.

## (f) Padrões conservadores e documentados

`RATE_LIMIT_MAX_KEYS=50000` e `RATE_LIMIT_SWEEP_INTERVAL=5m` documentados na
tabela do ADR; `RATE_LIMIT_READ_PER_PLATFORM_USER=120` /
`RATE_LIMIT_WRITE_PER_PLATFORM_USER=30` — leitura ainda maior que escrita,
teto abaixo do de tenant+usuário (600/120), coerente com a justificativa de
"painel operado por poucos operadores".

## Comandos executados

Worktree isolada `D:\dev\amparius-ratelimit2` (detached em `2bee380`), sem
tocar o checkout principal:

- `go build ./...`: limpo.
- `go vet ./...`: limpo.
- `go test -race -count=1 ./internal/platform/clientip/... ./internal/platform/ratelimit/... ./internal/platform/http/... ./internal/platform/config/...`:
  todos PASS, sem relato de corrida.
- Postgres 16 descartável (container, porta 55441), `amparius_app`
  NOSUPERUSER/NOBYPASSRLS, `goose up` até a migration real **66**;
  `go test -race -count=1 ./internal/modules/identity/...`: **PASS (35,6s)**,
  incluindo login/anti-enumeração/lockout — sem regressão do fix de XFF.
  Container removido ao final.

## O que fica sem prova

1. Que o Caddy de hml/produção de fato *acrescenta* ao `X-Forwarded-For`
   (vs. sobrescreve ou confia ciegamente no cliente) — já registrado como
   pendência no próprio ADR, não verificável sem tocar infraestrutura.
2. Comportamento sob carga real/concorrência de produção (só testado com
   `-race` em `httptest`, que detecta corrida de dados, não throughput real).
3. Esgotamento real do teto de 50.000 chaves em ambiente de produção.

## Veredito

**APROVADO.** As 3 lacunas do parecer anterior foram fechadas com código e
testes coerentes; a mudança de comportamento do XFF é uma correção de
segurança (fecha um bypass de lockout/rate-limit por IP), não uma
regressão, e não há evidência de interferência com login, ajuda ou
`/v1/auth/*`. Build, vet e todos os testes (incluindo `-race` e o pacote
`identity` inteiro) verdes. Pode seguir para hml. Sem merge realizado.
