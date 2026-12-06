# Parecer QA — publicação em hml do rate limit geral (main 61ab1b7, ADR 0060)

- **Main publicado:** `61ab1b7` (confirmado por `git fetch`/`git rev-parse origin/main` — é
  exatamente o commit do merge do PR #188, já aprovado no código por
  `docs/qa/api-ratelimit-parecer.md`)
- **Imagem relatada:** `amparius-api:staging-61ab1b7`,
  `sha256:0be1f054ff869edb72506cdb23528aa4200236a672c66038855457b1a2031086`
- **Worktree usada:** `D:\dev\amparius-qa-hml-ratelimit`, branch nova
  `docs/hml-ratelimit-61ab1b7-parecer` a partir de `origin/main` (sem misturar
  com o PR #188)
- **Revisor:** Analista de Sistemas Amparius
- **Data:** 2026-12-06
- **Natureza desta revisão:** avaliação da EVIDÊNCIA relatada pelo CI/CD.
  Nenhum comando foi executado por mim contra a VPS/hml; não houve deploy,
  rollback nem acesso a segredo. O que segue é leitura crítica do relato
  contra o ADR 0060 e o código já revisado, não uma reprodução independente.
- **Veredito: APROVADO**, com ressalvas registradas (não bloqueantes) e
  lacunas explícitas de prova.

## (a) A evidência cobre os critérios do ADR 0060?

Cobre a maior parte do §2/§5, com uma lacuna relevante:

- **Cobre:** exaustão de cota com 429 + `Retry-After` (item 3), envelope sem
  dado parcial (consistente com `writeRateLimited`, já revisado em
  `ratelimit.go`), `/healthz` respondendo 200 mesmo com a cota esgotada
  (item 4 — confirma que `/healthz` está fora do middleware, como já
  verificado no código em `server.go`), separação leitura/escrita percebida
  nos números relatados (120/30 por IP, 600/120 por tenant+usuário — batem
  com os padrões documentados no ADR §2), idempotência de pagamento não
  interferindo com o rate limit (item 7 — duas chamadas com a mesma
  `Idempotency-Key` devolvendo o mesmo `payment_id`, o que é a fatia
  FIN-approval-idempotency já aprovada, não esta fatia, mas mostra que as
  duas convivem sem conflito).
- **Não cobre:** o ADR 0060 §2 define duas camadas (pré-auth por IP e
  pós-auth por tenant+usuário) com contadores **independentes**. A evidência
  pública (itens 1–4, 6–7) mistura as duas sem isolar qual camada disparou
  o 429 relatado no item 3 ("rajada na borda") — não há confirmação de que o
  item 3 testou especificamente a camada pré-auth (por IP) com usuário
  diferente continuando liberado, nem que a camada pós-auth (por
  tenant+usuário) foi testada isoladamente na API pública (isso só foi feito
  em contêiner isolado, item 5 — ver (b)). Também não há evidência de
  `X-RateLimit-Limit`/`X-RateLimit-Remaining` nas respostas (ADR §5), nem do
  caminho de cabeçalho ausente/zerado.

## (b) O item 5 em contêiner isolado substitui a prova no ambiente público?

**Parcialmente, e com uma diferença que precisa ser registrada, não apenas
aceita.**

O item 5 prova a *mecânica* do isolamento por tenant+usuário (duas contas
distintas, uma esgota a cota em 3 leituras e recebe 429 enquanto a outra
segue 200) — isso é válido como prova de que a chave
`tenantID:userID` (`internal/platform/http/ratelimit.go:135`, já citado no
parecer de código) realmente segrega por usuário e não por tenant inteiro ou
por IP compartilhado. Essa parte da prova é transferível: a lógica de
isolamento não depende do valor numérico do limite, só da chave.

O que **não** é transferível e fica sem prova na API pública:
1. O **valor real do limite** (600 leituras/120 escritas por tenant+usuário,
   120/30 por IP) nunca foi exercido até o esgotamento na API pública — só na
   configuração reduzida do contêiner isolado. Não há evidência de quanto
   tráfego real a API pública aceita antes de 429 pós-auth; só se infere do
   `.env` relatado, não de um teste que a esgotou.
2. O **comportamento sob concorrência real** (múltiplas requisições
   verdadeiramente simultâneas, não sequenciais) não foi testado em nenhum
   dos dois ambientes — o `sync.Mutex` do limitador (já revisado no código)
   deveria sustentar isso, mas não há prova empírica de contenção.
3. O contêiner isolado não prova que a configuração **de produção/hml**
   (CIDRs confiáveis, janela de 1 min, Redis vs. memória) é a mesma usada no
   teste reduzido — é a mesma *imagem*, mas com env diferente, o que é válido
   para provar lógica, não para provar os parâmetros publicados.

**Registro:** aceitável como prova de mecanismo (isolamento por chave), não
como prova de que os limites publicados (120/30/600/120) se comportam como
esperado sob carga real em hml. Fica como lacuna explícita, não bloqueante
para este deploy já que a lógica foi provada e os limites são configuração,
não código.

## (c) O proxy confiável `172.20.0.1/32` é correto, ou faz os clientes parecerem o mesmo IP?

**Correto, não é o risco descrito.** Confirmei em
`deploy/staging/.env.example:26`: o comentário já documentado para esta
variável é exatamente "origem confiável do edge vista pela API
(172.20.0.1/32 em hml)" — ou seja, `172.20.0.1` é o IP do **Caddy** (o
reverse proxy/edge), visto pela API dentro da rede Docker, não o IP de
clientes finais.

O mecanismo (`clientip.From`, já revisado em
`internal/platform/clientip/clientip.go`) só lê `X-Forwarded-For` quando o
peer TCP imediato (`r.RemoteAddr`) está nessa allowlist. Como só o Caddy bate
nessa allowlist, e é o Caddy quem escreve o `X-Forwarded-For` real do
cliente, o efeito é o **correto**: a API usa o IP do cliente (do cabeçalho,
porque veio de uma fonte confiável) em vez do IP do Caddy (que seria o mesmo
para todo mundo se a API usasse só `RemoteAddr`). Ou seja, sem essa
configuração é que todos os clientes pareceriam o mesmo IP (o do Caddy); com
ela, o rate-limit por IP volta a distinguir clientes reais.

**Risco real que fica registrado, não coberto pela pergunta original:** se o
Caddy algum dia não normalizar/sobrescrever `X-Forwarded-For` de ponta a
ponta (por exemplo, se o cliente também mandar esse cabeçalho e o Caddy
apenas acrescentar em vez de substituir), a API confiaria no primeiro valor
da lista — depende de o Caddy fazer `header_up X-Forwarded-For` de forma
correta. Não vi o trecho de configuração do Caddy que define esse cabeçalho
no diff revisado; isso fica como verificação pendente, não como defeito
confirmado.

## (d) O login (20 válidos, 21º 401) é coerente com o ADR 0048, sem regressão?

**Coerente pelo que está descrito, mas o relato é ambíguo e merece
reformulação antes de ser aceito como prova definitiva.** "20 logins válidos
200 e o 21º 401 INVALID_CREDENTIALS" só faz sentido em uma de duas leituras:

1. As 20 primeiras chamadas usaram a senha correta e a 21ª usou,
   deliberadamente, uma senha errada — nesse caso o teste mostra que repetir
   login válido sob o rate-limit geral **não interfere** com a resposta de
   credencial inválida (ou seja, o rate-limit de IP/tenant+usuário desta
   fatia não mascara nem substitui o 401 do ADR 0048), o que é o resultado
   esperado e não indica regressão.
2. Ou as 21 chamadas usaram a mesma senha correta e a 21ª falhou por outro
   motivo (lockout do ADR 0048 disparando, ou um erro de ambiente) — nesse
   caso "401 INVALID_CREDENTIALS" seria o código errado (o ADR 0048 usa um
   código de lockout distinto, não confundido com credencial inválida) e
   isso seria uma regressão a investigar.

O relato do CI/CD não distingue as duas leituras. Como o código desta fatia
(ADR 0060) não altera `login_http.go` além do alias de `clientIPFrom` (já
revisado linha a linha no parecer de código), a leitura (1) é a mais
provável e não há indício de regressão — mas **não está provado**, é
inferência. Peço ao CI/CD, antes de encerrar esta prova como definitiva: (i)
confirmar qual das duas leituras ocorreu e (ii) relatar o código de erro
usado exatamente (lockout vs. credencial inválida) na tentativa que falhou.

## O que fica sem prova (resumo)

1. Comportamento dos limites publicados (120/30 IP, 600/120 tenant+usuário)
   sob esgotamento real na API pública — só testado em contêiner isolado com
   limites reduzidos (ver (b)).
2. Concorrência real (requisições simultâneas), em qualquer ambiente.
3. Múltiplas réplicas do `cmd/api` — fora de escopo deste deploy (ADR §4
   prevê isso só quando uma célula precisar de mais de uma réplica).
4. Ordem de aplicação IP-vs-usuário sob condição de borda (ex.: IP já
   esgotado quando o usuário ainda tem cota, e vice-versa) — não relatado.
5. Restauração integral via rollback (`docker stop ...-61ab1b7 && docker
   start ...-e617f3f`) — comando documentado, não executado.
6. Se o Caddy sobrescreve (não apenas acrescenta) `X-Forwarded-For` antes de
   repassar à API — não verificado nesta revisão (ver (c)).
7. Ambiguidade do item 6 (login) — ver (d).

## Veredito

**APROVADO para manter em hml.** A evidência relatada cobre os pontos
essenciais do ADR 0060 que podem ser testados sem derrubar o ambiente
(isenção de `/healthz`, 429 com envelope padrão e `Retry-After`, isolamento
por tenant+usuário provado por mecanismo, proxy confiável configurado
corretamente para o topology do Caddy). Nenhuma das lacunas listadas é
motivo para rollback — são candidatas a prova complementar antes de declarar
o item encerrado, não defeitos encontrados. Peço ao CI/CD, antes do
fechamento formal desta fatia: esclarecer a leitura do item (d) e, se
possível, uma rajada que esgote os limites reais (não reduzidos) na API
pública para a camada tenant+usuário.

Sem deploy, sem rollback executado, sem acesso à VPS por mim nesta revisão.
