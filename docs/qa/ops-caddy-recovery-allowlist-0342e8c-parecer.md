# Parecer QA — fase 1, libera /v1/auth/recovery/(request|complete) no Caddy de hml

- **Repo:** `D:\dev\amparius`, branch local `ops/caddy-recovery-allowlist`,
  commit `0342e8c5075a07516b719697473b05cb39b9d916`, sobre `main` em
  `054062c`. Push falhou por queda de rede (confirmado: commit só existe no
  repositório local, não em `origin`); li o diff direto do repositório local.
  Sem alteração de código nesta revisão, sem merge.
- **Contexto:** cartão Trello `MgDYQgnI` — recuperação de senha responde 404
  na borda de hml.amparius.com.

## Veredito: APROVADO COM RESSALVAS

A liberação em si é segura e mínima. A ressalva é a achada 1 do CI/CD, que
**confirmei ser real e tem causa raiz identificada** (branch aprovado e nunca
mesclado) — ela não bloqueia este diff, mas bloqueia tratar o Caddyfile
versionado como retrato fiel do que está ativo na VPS.

## 1. Diff e regex

`deploy/staging/Caddyfile` ganha um bloco novo dentro de `(tenant_auth_api)`,
entre `@auth_post` e `@companies`:

```
@auth_recovery {
	method POST
	path_regexp ^/v1/auth/recovery/(request|complete)$
}
handle @auth_recovery {
	request_body { max_size 4KB }
	reverse_proxy 127.0.0.1:18080 { header_down Cache-Control "no-store" }
}
```

- Regex ancorada (`^...$`), sem curinga, só os dois sufixos literais
  `request`/`complete` sob `/v1/auth/recovery/`. Não corresponde a
  `/v1/auth/recovery/request/` (barra final), a `/V1/...` (Caddy casa
  `path_regexp` por padrão sem `(?i)` — case-sensitive, igual às demais
  regras do arquivo) nem a sufixos adicionais.
- `//` no caminho original (`//v1/auth/recovery/request`,
  `/v1//auth/recovery/...`) é interceptado **antes** por `@dslash`
  (`tenant_auth_api`, topo do arquivo), que responde 404 incondicional —
  cobre esta rota nova do mesmo jeito que cobre login/refresh/logout.
- Corpo máximo 4 KB e `Cache-Control: no-store` forçado na resposta,
  idênticos ao bloco `@auth_post` já existente — consistente com o padrão da
  superfície pública de autenticação (ADR 0048 §§5-6, 10).
- Método restrito a `POST`: `GET /v1/auth/recovery/request` continua 404 (o
  `handle { respond 404 }` final de `hml.amparius.com` cobre qualquer coisa
  que não bateu em nenhum matcher anterior).

## 2. O que mais fica exposto / risco de abuso

- **`recovery/request` não toca o banco nem distingue e-mail
  existente/inexistente**: o handler (`login_http.go:230-233`) responde
  sempre e incondicionalmente `503 RECOVERY_UNAVAILABLE`, antes de qualquer
  consulta — não há como enumerar contas por este endpoint hoje, porque ele
  não executa nenhuma lógica condicionada ao e-mail. Contrato
  (`docs/contracts/auth-login-v1.md:244-250`) documenta exatamente esse
  comportamento e já prevê o `202` incondicional como substituto quando
  houver canal de e-mail — sem alteração necessária agora.
- **`recovery/complete` reusa `completeCredential`** (mesmo código de
  `bootstrap/complete`, `login_service.go:482-484`): token opaco de 256 bits
  (`token.go`), hash SHA-256 persistido, consumo atômico de uso único em
  `identity.complete_credential`, erros de token (não encontrado/consumido/
  expirado) idênticos aos já usados em `bootstrap/complete` — não introduz
  mensagem nova nem vetor de enumeração novo.
- **Sem rate limit dedicado** em `recovery/complete` (só login tem limiter em
  memória, `login_http.go:28,96`) — igual ao já registrado como observação
  (não bloqueio) no parecer anterior sobre `bootstrap/complete`
  (`docs/qa/pr-caddy-bootstrap-complete-parecer.md`): a defesa é a entropia
  do token (2^256), não um contador de tentativas. Mesmo raciocínio se
  aplica aqui — não é regressão introduzida por este diff.
- **4 KB é suficiente**: o corpo de `recovery/complete` é
  `{token, password, companyId?}`, mesma forma de `bootstrap/complete`, que
  já usa o mesmo limite sem problema relatado.

## 3. Contrato `auth-login-v1`

Bate exatamente com `docs/contracts/auth-login-v1.md:244-256`: `request`
sempre 503 nesta fatia, `complete` com a mesma semântica de
`bootstrap/complete` (incluindo `companyId` opcional/`company_selection_required`)
e sem mudar `status` do usuário. Nenhuma divergência encontrada entre o que o
Caddy libera e o que o contrato e o código do handler esperam.

## 4. Achado 1 do CI/CD — procede, com causa raiz identificada

Confirmei por grep que `deploy/staging/Caddyfile` **não contém** `bootstrap`
nem `identity` em nenhuma linha — `/v1/auth/bootstrap/complete` realmente não
está na allowlist versionada (só `login|refresh|logout` em `@auth_post`). E
`web/staging/client-api.js:688` chama `/v1/auth/bootstrap/complete` na
ativação, usada pela tela aprovada pelo Testador em hml em 07/12
(`docs/qa/hml-reteste-ativacao-2026-12-07.md`).

Fui além do achado do CI/CD e localizei a causa: existe a branch local **e
remota** `fix/hml-bootstrap-complete` (commit `4206237`, 05/12/2026),
já revisada e **APROVADA** por mim (`docs/qa/pr-caddy-bootstrap-complete-parecer.md`),
que faz exatamente esse ajuste (`^/v1/auth/(login|refresh|logout|bootstrap/complete)$`).
Essa branch **nunca foi mesclada em `main`** — `git branch --all --contains 4206237`
só lista a própria branch. Logo: o Caddy ativo na VPS de hml quase certamente
foi publicado a partir dessa branch (ou patchado manualmente com o mesmo
efeito), e não do `main` que este repositório versiona. **Isto é deriva de
implantação (deploy drift) real, não hipótese** — o arquivo em `main` não é
fonte confiável do que está de fato na borda de hml agora.

**Consequência para este parecer:** meus próprios achados das seções 1-3
(regex, `@dslash`, 4 KB) valem para o que está *versionado* e seria publicado
a partir de `main`. Não tenho prova própria do que está *hoje* na VPS — nem
que `bootstrap/complete` já tem o mesmo guard de `@dslash`/4 KB lá (plausível,
dado o padrão mecânico do diff `4206237`, mas não verificado por mim na VPS).

## 5. Plano de publicação e rollback

Alegado pelo CI/CD (não verificado por mim — nível de borda, não VPS):
restart do contêiner Caddy recarrega a config; efeito append-only no bloco
`tenant_auth_api` (nenhuma rota existente é removida ou reordenada antes de
rotas já casadas), então o risco de regressão em login/refresh/logout/
companies é baixo por inspeção do diff. Rollback é reverter o commit e
reiniciar o contêiner. Não tenho acesso à VPS para confirmar o procedimento
real nem o efeito no `manager.amparius.com` (que não importa
`tenant_auth_api`, logo não é afetado).

## 6. Recomendação sobre abrir a borda agora

**Abrir agora.** Razões:

- O diff é mínimo, mecânico e replica um padrão já aprovado (`@auth_post`,
  `bootstrap/complete`) para rotas com a mesma forma de token opaco.
- Não há tela de recuperação na web (confirmado: nenhuma ocorrência de
  "recovery" em `web/staging/client-api.js`) e `recovery/request` sempre
  503 — ou seja, abrir a borda hoje **não muda nenhum comportamento visível
  ao usuário final** (continua 503, só troca o 404 do edge pelo 503 real da
  API). O ganho concreto é permitir ao Testador validar em hml que o
  contrato (503/400/409 etc.) responde como documentado, antes de a tela e
  o canal de e-mail existirem.
- O risco de superfície adicional é baixo pelas razões da seção 2 (sem
  enumeração, token de alta entropia, mesmo código já testado via
  `bootstrap/complete`).

**Mas isto não substitui resolver o achado 1.** Antes de tratar qualquer
Caddyfile revisado neste repositório como garantia do que está em produção,
é preciso: (a) mesclar `fix/hml-bootstrap-complete` em `main` (já aprovado,
só falta o merge) para o versionado voltar a refletir a realidade, ou (b)
confirmar com quem tem acesso à VPS qual Caddyfile está de fato carregado e
reconciliar manualmente. Sem isso, qualquer novo parecer meu sobre a borda
continuará revisando um arquivo que pode não ser o que roda em hml.

## 7. Evidência reexecutada por mim

```
$ docker run --rm -v <Caddyfile>:/etc/caddy/Caddyfile:ro caddy:2-alpine \
    caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
...
Valid configuration
```

Reproduzido com sucesso (imagem `caddy:2-alpine`, mesma citada pelo CI/CD).

```
$ docker run --rm -v <Caddyfile>:/etc/caddy/Caddyfile:ro caddy:2-alpine \
    caddy fmt /etc/caddy/Caddyfile --diff
```

Devolveu diff linha a linha, mas **todo o conteúdo de cada linha removida é
idêntico ao da linha adicionada correspondente** — é diferença de fim de
linha (CRLF no arquivo do checkout Windows vs. LF que `caddy fmt` escreve),
não diferença de conteúdo. Não é o "sem diff" literal relatado pelo CI/CD
(que provavelmente rodou em ambiente Linux/CI com LF), mas **não há nenhuma
divergência de conteúdo** — registro a diferença de terminador de linha como
não-bloqueante, e não confirmo literalmente "caddy fmt sem diff" como
reportado.

## Evidência não verificada por mim

- Qual Caddyfile está de fato ativo na VPS de hml agora (achado 1 — ver
  seção 4); não tenho acesso à VPS.
- Efeito real do restart do contêiner e do procedimento de rollback
  relatados pelo CI/CD.
- Rate limit por IP e bloqueio de força bruta específicos de
  `recovery/complete` em produção (nível de infraestrutura, não código).
