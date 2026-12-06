# ADR 0060 — Rate-limit geral das rotas autenticadas da API

Status: aceito · 06/12/2026 · API-RATELIMIT · referencia ADR 0048 (rate-limit
de login), ADR 0003 (isolamento por tenant/RLS), ADR 0005 (células/VPS)

## Contexto

O ADR 0048 entregou rate-limit só em `/v1/auth/login` e nas rotas de ajuda
contextual (ADR 0057), como defesa de força bruta/custo, documentando que o
contador autoritativo contra força bruta continua sendo
`failed_attempts`/`locked_until` em `identity.app_user`. As demais rotas de
negócio em `/v1/*` — incluindo o financeiro (títulos, parcelas, baixas,
caixa, ledger) — não tinham nenhum limite de taxa: um tenant ou usuário mal
comportado (ou credencial comprometida) podia consumir capacidade do processo
sem limite algum, afetando outros tenants na mesma instância.

Pedido de Ronaldo via Líder Amparius em 06/12/2026: rate limit geral na API,
chaveado por tenant+usuário já autenticado e, antes da autenticação, por IP
confiável; nunca 200 com dado cortado; `/healthz`/`/readyz` isentos; sem tocar
OIDC/MFA/NFS-e.

## Decisão

### 1. Duas camadas, nas mesmas rotas

O middleware (`internal/platform/http/ratelimit.go`) é aplicado a toda
`AuthenticatedRoute`/`SelfServiceRoute` registrada em `server.go`, em duas
camadas independentes, na mesma ordem em que a rota já era montada:

```
wrapPreAuth( auth.Require/RequireAuthenticated( wrapPostAuth( handler ) ) )
```

1. **Pré-autenticação, por IP confiável.** Protege o custo de validar o
   token (verificação OIDC/JWT, consulta de `pver`) mesmo quando a
   credencial é inválida ou ausente — sem isso, um cliente sem token válido
   nenhum teria limite nenhum até a camada de tenant+usuário, que só existe
   depois da autenticação ter sucesso.
2. **Pós-autenticação, por tenant+usuário.** Só roda depois que
   `auth.Require`/`auth.RequireAuthenticated` já colocaram tenant e
   `Principal` (com `UserID`) no contexto. A chave é
   `tenantID:userID` — nunca o e-mail ou outro dado pessoal, e nunca uma
   chave só de IP nesta camada (um usuário atrás de NAT/proxy compartilhado
   não pode afetar outro usuário do mesmo IP).

`/v1/auth/*` (login, refresh, bootstrap, recovery — `PublicRoutes`) **não**
passa por este middleware: já tem o rate-limit dedicado do ADR 0048, que
seria duplicado e com semântica diferente (IP+e-mail, não tenant+usuário,
porque antes do login não há tenant resolvido). `/healthz` e `/readyz` nunca
passam por `AuthenticatedRoutes`/`SelfServiceRoutes` (são registradas à
parte em `server.go`), então ficam isentas por construção, sem precisar de
uma lista de exclusão que alguém possa esquecer de atualizar.

### 2. Leitura vs. escrita

`isWriteMethod` classifica `GET`/`HEAD`/`OPTIONS` como leitura e qualquer
outro verbo como escrita. Cada camada (IP e tenant+usuário) tem um
`ratelimit.Limiter` próprio para leitura e outro para escrita, com o padrão
de fábrica (`internal/platform/config/config.go`) deixando leitura
estruturalmente maior que escrita:

| Variável de ambiente | Padrão | Camada |
|---|---|---|
| `RATE_LIMIT_ENABLED` | `true` | liga/desliga tudo |
| `RATE_LIMIT_WINDOW` | `1m` | janela deslizante, compartilhada pelas 4 contagens |
| `RATE_LIMIT_READ_PER_IP` | `120` | pré-auth, leitura |
| `RATE_LIMIT_WRITE_PER_IP` | `30` | pré-auth, escrita |
| `RATE_LIMIT_READ_PER_TENANT_USER` | `600` | pós-auth, leitura |
| `RATE_LIMIT_WRITE_PER_TENANT_USER` | `120` | pós-auth, escrita |

Qualquer um dos quatro limites numéricos em `0` (ou negativo) desativa só
aquela classe — não existe uma validação que force leitura > escrita, porque
um operador pode legitimamente querer igualar os dois em homologação; o
padrão de fábrica é que fica conservador e assimétrico.

Um replay de `POST` com a mesma `Idempotency-Key` **não** recebe tratamento
especial: ele consome a cota de escrita como qualquer outra requisição. O
rate-limit geral é uma preocupação de transporte, não de caso de uso —
idempotência (não duplicar o efeito) continua sendo responsabilidade de cada
módulo (ex.: `identity.idempotencyCache`, outbox), não deste middleware.

### 3. IP confiável reaproveita o ADR 0048, extraído para a plataforma

`internal/modules/identity/trusted_proxies.go` (`TrustedProxies`,
`clientIPFrom`) foi **movido** para `internal/platform/clientip` (mesma
lógica, mesmos testes, só exportado para ser usado fora do pacote
`identity`) em vez de duplicado: a mesma allowlist de CIDRs de proxy
reverso (`AUTH_TRUSTED_PROXY_CIDRS`) decide, para qualquer rota da API,
quando confiar em `X-Forwarded-For` em vez do peer TCP direto. Sem isso,
um cliente poderia forjar o cabeçalho para escapar do limite por IP — a
mesma falha que o ADR 0048 já havia corrigido para o login teria sido
reintroduzida aqui se a lógica fosse reescrita do zero. `identity` importa
`clientip` e mantém sua API pública inalterada
(`identity.PublicLoginRoutes(service, trusted *clientip.TrustedProxies)`).

### 4. Estado do contador: em memória por instância (não Redis/Postgres)

Mesma decisão documentada no ADR 0048 §6 para o rate-limit de login, pelo
mesmo motivo: o stack já lista Redis em `AGENTS.md`/`internal/platform`,
mas não há cliente Redis integrado nesta fatia, e a topologia atual
(ADR 0005, célula por VPS) roda **uma instância do processo `cmd/api` por
célula**. Nessas condições, um contador em memória por processo:

- não precisa de migration nem de nova dependência de infraestrutura;
- é suficiente para o objetivo (um tenant/usuário/IP não pode afastar os
  demais do mesmo processo);
- tem uma lacuna conhecida e aceita nesta fase: reiniciar o processo zera os
  contadores, e **se uma célula passar a rodar mais de uma réplica do
  `cmd/api`**, cada réplica aplica o limite de forma independente (ex.: 2
  réplicas efetivamente dobram o limite real por tenant/usuário/IP).

**Gatilho para revisar esta decisão:** o dia em que uma célula precisar de
mais de uma réplica de `cmd/api` por disponibilidade/carga. Nesse momento, a
troca é para um contador compartilhado (Redis, via `INCR`+`EXPIRE` ou
`GCRA`/token bucket distribuído), isolado por client Redis — não Postgres,
que não deve receber tráfego de hot path de toda requisição autenticada.
Não é feito nesta fatia porque não há necessidade real hoje e abriria uma
dependência operacional (cliente Redis, failover do limite quando Redis
cai) sem orçamento aprovado para isso.

### 5. Resposta de estouro

`429 Too Many Requests`, nunca `200` com dado cortado, no formato padrão de
erro da API (`code`, `message`, `details`, `traceId`) já usado por
`auth.writeAuthError`:

```json
{"code": "RATE_LIMITED", "message": "limite de requisições excedido", "details": {}, "traceId": "..."}
```

Cabeçalhos: `Retry-After` (segundos, sempre ≥ 1) é obrigatório no estouro;
`X-RateLimit-Limit`/`X-RateLimit-Remaining` são informativos e só expõem a
contagem da própria chave do chamador (seu tenant+usuário ou seu IP) — nunca
a cota ou o uso de outro tenant.

## Consequências

- Sem migration: nenhuma tabela nova, nenhuma coluna alterada.
- `internal/modules/identity` perde dois arquivos
  (`trusted_proxies.go`/`_test.go`) e ganha uma dependência de
  `internal/platform/clientip`; nenhum comportamento de login muda.
- `internal/platform/config.Config` ganha 6 campos (`RateLimit*`); nenhum
  outro campo muda de nome ou tipo.
- `httpserver.Options` ganha `RateLimit RateLimitConfig` (zero value
  desativado, não quebra nenhum chamador existente que não o define).
- Não cobre OIDC/MFA/NFS-e, conforme pedido.

## Adendo — 06/12/2026 (API-RATELIMIT-2)

O parecer do Analista sobre API-RATELIMIT (`docs/qa/api-ratelimit-parecer.md`)
deixou três lacunas não bloqueantes, fechadas nesta fatia:

### A1. Varredura de fundo e teto de chaves (`internal/platform/ratelimit`)

`Limiter.Allow` só podava as tentativas expiradas da própria chave quando ela
era revisitada; uma chave que nunca volta (ex.: rotação de IP num ataque
distribuído) crescia o mapa para sempre. Duas mudanças, sem quebrar a API
existente (`NewLimiter` continua igual; teto é opt-in):

1. `Limiter.Sweep(now time.Time)` percorre todas as chaves de uma vez e
   remove as ociosas (toda tentativa fora da janela) — não lê o relógio do
   sistema, então é testável sem `sleep` real.
2. `Limiter.StartSweep(ctx, interval)` roda `Sweep` periodicamente em
   segundo plano até `ctx` ser cancelado, sem vazar goroutine.
   `apiRateLimiter.Close()` (chamado por `Server.Close()`, por sua vez
   chamado em `closeAll` de `cmd/api/main.go`) cancela o contexto de todas
   as 6 instâncias de `Limiter` (leitura/escrita × IP/tenant+usuário/usuário
   de plataforma).
3. `NewLimiterWithCap(window, max, maxKeys)` acrescenta um teto de chaves
   distintas. Ao estourar o teto com uma chave nova, despeja a chave
   rastreada há mais tempo (`lastSeen`) **entre as que não estão
   bloqueadas**. Se toda chave rastreada já estiver bloqueada, nega a nova
   chave (fail-closed) em vez de crescer o mapa sem limite ou de despejar —
   e assim desbloquear — uma chave que já havia estourado. Uma chave
   bloqueada nunca é despejada pelo teto nem pela varredura (suas tentativas
   continuam dentro da janela, então nunca ficam ociosas).

Novas variáveis de ambiente, com padrão conservador:

| Variável | Padrão | Efeito |
|---|---|---|
| `RATE_LIMIT_MAX_KEYS` | `50000` | teto de chaves distintas por `Limiter`; `<=0` desativa |
| `RATE_LIMIT_SWEEP_INTERVAL` | `5m` | intervalo da varredura de fundo; `<=0` desativa (poda por revisita continua valendo) |

### A2. `/admin/v1/*` passa a ter rate-limit com cota própria

Conferido em `internal/platform/http/server.go`: `/admin/v1/*`
(`PlatformRoutes`) é autenticada (`auth.RequirePlatform` — OIDC + MFA +
`platform_admin`, ADR 0040) mas **não** passava por nenhuma camada do
rate-limit geral — decisão implícita, não documentada. Corrigido: agora
`/admin/v1/*` passa pelas duas camadas, na mesma ordem das demais rotas:

```
wrapPreAuth( auth.RequirePlatform( wrapPlatform( handler ) ) )
```

1. Pré-autenticação por IP: reaproveita `ipRead`/`ipWrite` (mesma camada
   usada por `/v1/*` — protege o custo de validar o bearer mesmo sem token
   válido; não há motivo para uma allowlist de proxy confiável diferente
   entre painel e rotas de tenant).
2. Pós-autenticação, com cota **própria**
   (`platformRead`/`platformWrite`), chaveada por
   `auth.PlatformPrincipal.UserID` — nunca pela cota de tenant+usuário: um
   operador de plataforma não compete por cota com os tenants que ele
   administra, e o painel é operado por poucos operadores, não por tenants.

Novas variáveis (mesma semântica das demais; leitura > escrita, teto mais
baixo que o de tenant+usuário por ser um painel de poucos operadores):

| Variável | Padrão |
|---|---|
| `RATE_LIMIT_READ_PER_PLATFORM_USER` | `120` |
| `RATE_LIMIT_WRITE_PER_PLATFORM_USER` | `30` |

### A3. Correção do `X-Forwarded-For`: último elemento não confiável, não o primeiro

`clientip.From` tomava o **primeiro** elemento de `X-Forwarded-For` quando o
peer imediato era um proxy confiável. Isso é inseguro quando o proxy
*acrescenta* seu IP observado ao cabeçalho em vez de sobrescrevê-lo
(comportamento padrão de `X-Forwarded-For` em nginx/Caddy com
`header_up ... X-Forwarded-For {http.request.header.X-Forwarded-For},
{http.request.remote.host}` ou equivalente): o início do cabeçalho é o que o
*cliente* mandou, livremente forjável por ele mesmo depois de atravessar o
proxy confiável (`"evil, meuIP"` chega ao proxy, que acrescenta o IP real
observado: `"evil, meuIP, IPrealObservadoPeloProxy"`).

Corrigido para ler da direita para a esquerda e devolver o primeiro elemento
que **não** é, ele próprio, um proxy confiável conhecido (pula saltos
acrescentados por outros proxies confiáveis numa cadeia com mais de um
salto). Cobertura em `internal/platform/clientip/clientip_test.go`:
cabeçalho forjado vindo de peer fora da allowlist continua ignorado (já
provado antes); cabeçalho com prefixo forjado pelo cliente, vindo de dentro
da allowlist, usa o último elemento (o que o proxy observou); cadeia com
dois proxies confiáveis em sequência pula o salto intermediário.

**Não provado por este adendo** (precisa ser confirmado operacionalmente, 
sem alterar o Caddy nesta fatia): que o Caddy de hml/produção realmente
*acrescenta* ao `X-Forwarded-For` em vez de confiar ciegamente no valor que
vier do cliente, ou de sobrescrevê-lo por completo. Verificar no `Caddyfile`
se a diretiva do proxy reverso usa `header_up` para acrescentar
`{http.request.remote.host}` ao cabeçalho recebido (nunca repassar o
cabeçalho do cliente sem acrescentar o IP observado), e que
`AUTH_TRUSTED_PROXY_CIDRS` em produção/hml contém exatamente o(s) IP(s) do
Caddy, não uma faixa mais larga.

### Consequências do adendo

- Sem migration.
- `ratelimit.Limiter` ganha `Sweep`/`StartSweep`/`NewLimiterWithCap`; `Allow`
  e `NewLimiter` mantêm a mesma assinatura e comportamento default (sem
  teto, sem varredura).
- `httpserver.RateLimitConfig` ganha `ReadPerPlatformUser`,
  `WritePerPlatformUser`, `MaxKeys`, `SweepInterval`. `httpserver.Server`
  ganha `Close()`; `cmd/api/main.go` chama `srv.Close()` em `closeAll` no
  desligamento gracioso.
- `config.Config` ganha `RateLimitReadPerPlatformUser`,
  `RateLimitWritePerPlatformUser`, `RateLimitMaxKeys`,
  `RateLimitSweepInterval`.
- `clientip.From` muda de comportamento para peers confiáveis com mais de um
  salto em `X-Forwarded-For`: antes devolvia o primeiro elemento, agora
  devolve o último elemento não confiável. Afeta também o rate-limit de
  login (ADR 0048), que reaproveita o mesmo pacote — correção, não
  regressão, pelo motivo de segurança explicado acima.
