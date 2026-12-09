# Parecer QA — pendências pós-corte do Caddy (yCfgao18, commit da276b2)

- **Repo:** `D:\dev\amparius`. Branch `ops/caddy-pendencias-yCfgao18`, commit
  **`da276b2`**, base `5de6241`. Cartão `yCfgao18`. Branch publicada
  (`origin/ops/caddy-pendencias-yCfgao18` = `da276b2`). Sem merge, sem deploy,
  VPS não acessada.
- **Escopo (`git diff --stat`):** 9 arquivos, +108/−13 — `Dockerfile`,
  `deploy/staging/scripts/caddy-cutover.sh`, `internal/platform/buildinfo/buildinfo.go`,
  `internal/platform/http/server.go`, `internal/platform/http/server_test.go`,
  `web/control-plane/tests/caddy-cutover-guards.test.mjs`,
  `web/control-plane/tests/staging-demo.test.mjs`, o plano do corte e o ADR
  0061. `git diff --check` limpo; sem migração e sem dependência nova.

## Veredito: APROVADO COM RESSALVAS

O pacote faz o que promete e tem testes reais. Duas ressalvas precisam ser
fechadas **antes de usar a guarda nova num corte de verdade** (não antes do
merge): (a) nada passa `BUILD_COMMIT` ao `docker build`, então `/version`
responderia `unknown` e `EXPECTED_BUILD_COMMIT` abortaria o corte;
(b) a reconciliação do ADR 0061 está correta nos números, mas chama de "blob"
o que é o SHA-256 do conteúdo — corrigir a redação antes de aceitar o ADR.

## 1. `/version` — superfície, 405 e vazamento

- Rota registrada como `GET /version` no mux padrão do Go 1.22+
  (`server.go:141`), fora de `/v1` e fora de qualquer gate de auth. O handler
  devolve **só** `{"commit":"<buildinfo.Commit>"}` (`server.go:269-275`).
- **Método:** `GET` (e `HEAD`) respondem 200; `POST` responde **405** —
  provado por `TestVersionExpoeApenasCommit`, que também afirma
  `len(body) == 1` e `commit != ""` (nenhum campo extra).
- **Vazamento:** só o SHA do build. Não há tenant, PII, versão de dependência,
  ambiente nem segredo. É informação de baixa sensibilidade, equivalente a um
  health check; o valor real é provar a build na porta.
- **Exposição externa:** conferi o `deploy/staging/Caddyfile`. O bloco
  `hml.amparius.com` só encaminha caminhos com matcher explícito
  (`@health` = `/healthz`/`/readyz`, `/v1/help/*`, auth, financeiro, RBAC etc.)
  e termina com `handle { respond 404 }` (linha 299-301). **`/version` não tem
  matcher**: pela borda responde 404; na porta interna, o API escuta em
  `127.0.0.1` (padrão do deploy). O comentário no código
  ("não é exposto pela borda") está correto. Se alguém um dia adicionar
  `/version` a um matcher, ele passa a ser público — vale uma nota no runbook.
- **Cache:** não há `Cache-Control` na resposta. Sem exposição externa é
  irrelevante; se a rota for exposta algum dia, convém `no-store` para não
  fixar um commit em cache intermediário.
- **Falha segura:** API antiga (sem a rota) → `curl` falha → a guarda aborta
  (`version nao respondeu 200`); commit divergente → aborta com a mensagem
  esperada (teste cobre os dois).

## 2. `BUILD_COMMIT` — o elo que falta (ressalva bloqueante para o uso do P2)

- O `Dockerfile` ganhou `ARG BUILD_COMMIT=unknown` e injeta por
  `-ldflags "-X .../buildinfo.Commit=${BUILD_COMMIT}"`. Provei que a injeção
  funciona: build local de `./cmd/api` com
  `-ldflags "...buildinfo.Commit=probe123"` produziu binário com `probe123`
  embutido (17.695.744 bytes). O caminho do pacote bate com o `go.mod`
  (`github.com/alltomatos/amparius`), então o `-X` não falha em silêncio.
- **Problema:** não há nenhum `--build-arg BUILD_COMMIT` no repositório —
  nem no `ci.yml` (que só roda `go build ./...`, não constrói imagem), nem nos
  scripts/docs de deploy. O build da imagem é manual na VPS
  (`docker build -t amparius-api:staging-<sha> .`, conforme docs de
  publicações anteriores), então **a menos que o operador lembre**, o binário
  sai com `Commit = "unknown"`.
- Consequência prática: com `EXPECTED_BUILD_COMMIT` definido, o corte
  **aborta** (correto do ponto de vista de segurança, mas bloqueia a janela);
  sem ele, a guarda volta a provar só o contrato HTTP — que é exatamente o que
  o P2 queria eliminar. A API ativa hoje (`c92bf2d`) nem tem a rota, então
  `EXPECTED_BUILD_COMMIT` só passa a valer a partir de um build deste commit
  em diante.

**Demanda (P1, antes do próximo corte):**

1. Nos passos 3 e 5 do plano (e no doc de publicação da API), fixar o comando:
   `docker build --build-arg BUILD_COMMIT=<sha-curto> -t amparius-api:staging-<sha> .`
   e, logo após subir o contêiner na porta nova, `curl -fsS
   http://127.0.0.1:<porta>/version` conferindo o mesmo `<sha>` **antes** de
   tocar no Caddy.
2. Evidência de aceite: `GET /version` no contêiner real devolve o SHA do
   release; `cutover.sh check` com `EXPECTED_BUILD_COMMIT=<sha>` retorna 0; com
   outro SHA, retorna 2 sem reiniciar a borda (já coberto por teste local, falta
   o ensaio no contêiner).
3. Opcional e recomendado: recusar build de release com
   `BUILD_COMMIT=unknown` (um `RUN test` no estágio de build) para o erro
   aparecer no build, não no corte.

## 3. Sonda tolerante (`json_has`) e testes da guarda

- `json_has` remove `[:space:]` do corpo e usa `grep -F` (literal) — correto
  para JSON indentado e quebrado em linhas, sem virar regex. Shebang é
  `#!/usr/bin/env bash` e `<<<`/`set -o pipefail` são válidos; `tr` já é
  dependência trivial de qualquer base Linux.
- Observação de borda (não bloqueia): remover todo o espaço também afeta
  espaços dentro de valores de string ("not ready" → "notready"), mas as
  checagens são de tokens estruturais (`"status":"ok"`, `"postgres"` etc.),
  então não há falso positivo/negativo nesses corpos.
- O diff acrescenta **6** testes, não 2 (o briefing subestimou): C2 com 18083
  ocupada por API saudável, `apply` com hash divergente, JSON indentado,
  commit igual, commit diferente e API sem `/version`. Todos passam (§5).
- O teste do C2 sem `EXPECTED_BUILD_COMMIT` prova só o contrato HTTP — é o
  cenário real de hoje; a prova de build fica condicionada ao item 2.

## 4. `staging-demo.test.mjs`

A correção tira a lista exata e passa a conferir cada arquivo da linha `path`
do bloco `manager.amparius.com`. Verifiquei a linha real (Caddyfile:309):
`/ /staging.css /panel-demo.js /styles.css /helpers.js /screens.js /help.mjs
/help.css /app.js /assets/brand/amparius-logo.svg`. O teste confere 7 arquivos
e **não** confere `help.mjs`, `help.css` e o logo — remover qualquer um deles
não quebra o teste. Ajuste pequeno: incluir os quatro que faltam na lista
verificada (ou comparar o conjunto completo num `Set`).

## 5. Testes e gates reexecutados (local)

- `node --test web/control-plane/tests/*.test.mjs` → **61/61**, 0 falhas.
  **Ressalva de ambiente:** na primeira execução, com o `bash` do PATH sendo o
  **WSL** (`C:\Windows\System32\bash.exe`), os 17 testes da guarda falharam
  com `No such file or directory` porque o teste converte caminhos para
  `/d/...` (Git Bash) e o WSL espera `/mnt/d/...`. Com o **Git Bash** à frente
  no PATH, 61/61. A guarda `have` do teste não detecta esse caso — o gate local
  depende de qual `bash` vem primeiro. Recomendo tornar o caminho portátil
  (detectar WSL e usar `wslpath`, ou resolver o script por caminho que ambos
  entendam) para o resultado não variar por máquina.
- `go test ./internal/platform/... ./cmd/...` → **todos ok** (inclui o pacote
  `internal/platform/http` com o teste novo; `buildinfo` sem testes).
- `go build -ldflags "...buildinfo.Commit=probe123" ./cmd/api` → ok; string
  presente no binário.
- `docker build --check --platform linux/amd64 --build-arg BUILD_COMMIT=probe123 .`
  → **Check complete, no warnings found** (exit 0).
- `node scripts/help/build.mjs --check` → **HELP_OK: 31 páginas, índice 3920
  bytes gzip**.
- `bash -n deploy/staging/scripts/caddy-cutover.sh` → ok.
- Hashes (reproduzidos aqui, com Git Bash):
  `git show da276b2:deploy/staging/Caddyfile | sha256sum` =
  `dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0`;
  com `sed 18082→18083` = `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`.
  O blob do git é `9cbf0bbb056bd7325f7c6f694477fbbd4bde75f7` — **não** é
  `dae2a93f` (ver §6).
- Árvore limpa depois dos testes; nada meu commitado.

## 6. ADR 0061 — recomendação: **aceitar com correções**

A decisão proposta é tecnicamente sólida e coerente com o estado real:
o repositório mantém `18082` como valor canônico do template; o arquivo ativo é
sempre `render(template, porta vigente)`; a conformidade é provada por dois
hashes (`EXPECTED_ACTIVE_SHA`/`EXPECTED_RENDERED_SHA`); **não** se reinicia a
borda só para alinhar; a porta fixa por papel segue como destino e exige janela
própria. Reproduzi a prova do ADR: o render do versionado com 18083 dá
`15488042…df59`, e o sha256 do versionado é `dae2a93f…63c0`. O caminho citado
para leitura do ativo (`/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`)
confere com o doc de alinhamento (`hml-caddy-alinhamento-2026-12-08.md:8-9`).

Correções antes de o Líder aceitar:

1. **Terminologia:** "blob `dae2a93f…`" → é **SHA-256 do conteúdo do arquivo**
   (`git show … | sha256sum`). O blob SHA-1 do git é `9cbf0bbb…`. Do jeito que
   está, um operador que rodar `git rev-parse HEAD:deploy/staging/Caddyfile`
   vai achar outro valor e achar que o ADR está errado. O mesmo ajuste vale
   para o plano, linha 5 ("SHA-256 do blob no git") — o plano já explica a nota
   de CRLF logo abaixo, então é correção de uma palavra.
2. **Status:** ao aceitar, renomear para `0061-porta-estavel-upstream-api.md`
   e trocar `Status: rascunho — decisão pendente` por `Status: Aceito —
   <data>`, removendo "Decisão registrada (proposta…)". Enquanto for rascunho,
   não deve ser citado como decisão vigente.
3. **Consequência operacional:** registrar que toda auditoria/comparação de
   Caddy é contra `render(repo, porta vigente)`, nunca repo × ativo direto —
   isso evita o falso alarme que originou o C8.
4. Opcional para o futuro: avaliar um placeholder (`__API_PORT__`) no template
   em vez de `18082`, o que elimina a ambiguidade de um "18082 canônico" que
   não corresponde a nada após o corte; exige mudar script/testes/hashes, então
   não é para agora.

**Aceitar é seguro?** Sim. A decisão não muda topologia nem pede ação na VPS;
ela formaliza o que já foi feito e por quê. O que precisa de decisão separada é
a opção 1 (porta fixa), que continua explicitamente adiada.

## 7. Adiamento do `w9TVHbBA` (versionar `web-cutover.sh`)

**Aceitável**, com condições. O script não existe no repositório e não é
referenciado em nenhum doc (`grep -i web-cutover` = 0 ocorrências), então hoje
o passo 6 do plano ("trocar `preview/app` como no deploy anterior") depende de
procedimento não versionado. Ele não bloqueia nada do yCfgao18 (Caddy/API), mas:

1. Antes de qualquer publicação de web, registrar o **sha256** do
   `web-cutover.sh` que está na VPS e guardar uma cópia no diretório do release
   (`…/cutover-web.sh`) — para rollback e auditoria.
2. Se o script for usado de novo, copiar a versão da VPS para o release antes
   de rodar (nunca rodar uma versão que não se pode reproduzir).
3. O cartão `w9TVHbBA` precisa de prazo; sem isso, a dívida vira permanente.

Também notei que o passo 6 do plano ainda publica o web `3525462`, que ficou
para trás (o web atual é posterior). Se esse plano for reutilizado num corte,
atualize o commit/artefato do web antes — não é deste diff, mas é um risco de
execução do mesmo documento.

## 8. Há ação na VPS que exija plano e rollback?

- **Para "alinhar" Caddy: não.** O ADR e o estado real mostram que a diferença
  é só a porta renderizada; reiniciar a borda não ganha nada. Correto não agir.
- **Para publicar este commit: sim, e é um deploy de API.** `/version` só
  existe em builds deste commit em diante; a API ativa hoje não tem a rota.
  Publicar significa: build da imagem com `--build-arg BUILD_COMMIT=<sha>`,
  carregar, subir em porta nova, `readyz` + `GET /version` conferidos, e só
  então o corte do Caddy (script com hashes) — ou seja, o mesmo plano
  API→Caddy→web de sempre, com rollback por `Caddyfile.previous` e a API
  antiga preservada. Sem migração de banco.
- **Rollback do `/version`:** não precisa de passo próprio; voltar a API antiga
  remove a rota (e `EXPECTED_BUILD_COMMIT` deixa de ser usado). Não há estado
  persistido.

## 9. Lacunas e demandas verificáveis (resumo)

| # | Demanda | Critério de aceite | Prioridade |
|---|---|---|---|
| 1 | Passar `BUILD_COMMIT` no build da API e documentar no plano | `docker build --build-arg BUILD_COMMIT=<sha>`; `GET /version` no contêiner = `<sha>`; `cutover.sh check` com o SHA passa e com outro aborta | P1 antes do próximo corte |
| 2 | Corrigir "blob" → "SHA-256 do conteúdo" no ADR 0061 e no plano (linha 5) | `grep` sem "blob `dae2a93f`"; texto cita o hash de `git show` do arquivo | P2 antes de aceitar o ADR |
| 3 | Ajustar `staging-demo.test.mjs` para conferir `help.mjs`, `help.css` e o logo | remover qualquer um dos arquivos da linha `path` quebra o teste | P3 |
| 4 | Tornar o caminho dos testes da guarda independente de Git Bash × WSL | `node --test` passa com qualquer `bash` do PATH (ou o teste detecta e converte) | P2 (gate local) |
| 5 | Condições do adiamento do `w9TVHbBA` (hash + cópia + prazo) | script copiado para o release com sha256 registrado antes do próximo deploy web; cartão com data | P2 |
| 6 | Nota no runbook: `/version` nunca entra em matcher do Caddy; se entrar, `Cache-Control: no-store` | ADR/runbook com a regra | P3 |

## 10. Não provado (declarado pelo CI/CD e confirmado por mim)

- `/version` em contêiner real (só testei o handler e o binário com `-X`).
- `/version` respondendo **404** pela borda em hml (conferi o Caddyfile, não a
  VPS; o Testador pode provar após o próximo reload).
- Testes Go de integração com Postgres (rodei só `internal/platform/...` e
  `cmd/...`).
- Hash do Caddyfile ativo na VPS (`15488042…`) — reproduzi o render no repo,
  mas a leitura do arquivo ativo é evidência do CI/CD, não minha.

## 11. Publicação

Merge: **liberado com as ressalvas** (nada no diff quebra código ou teste).
Uso em corte: **só depois do item 1** (build-arg) — sem ele, o P2 não existe na
prática e a definição de `EXPECTED_BUILD_COMMIT` pode travar a janela. A CI do
GitHub não é gate deste repositório (decisão do Ronaldo, 06/12/2026); registro
apenas que a branch está no remoto.
