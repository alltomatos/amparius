# Publicacao em hml: 401 do clientAPI de modulo expira a sessao (web 1700381)

Data: 09/12/2026. Cartao 20FbV5N8 (PR #227). So client web; API (`c92bf2d`, imagem
`sha256:aadd4908264b977d2bf3d402e7a82f4bac1eab1e18e614eb583fbe331fb29c53`),
Caddy (`15488042...df59`) e banco (Goose 68) nao mudaram. Parecer do Analista:
APROVADO COM RESSALVAS, publicacao LIBERADA
(`docs/qa/pr227-clientapi-401-dc4b08d-parecer.md`).

- Commit `1700381` (squash do PR #227 na main).
- Testes locais (worktree `D:\dev\amparius-web-1700381`, em 1700381):
  - `npm test`: node `# pass 56`, `# fail 0`; vitest 21 arquivos, 227/227.
  - `help:check`: `HELP_OK: 31 paginas, indice 3935 bytes gzip`.
  - Build: entry `app-MMWPD34H.js` / `app-b276f4471d1d.css`.
  - Gate de bundle: OK; `app` 29.5/30.0, `home-app` 40.0/41.0, `ativacao` 31.8/33.0,
    `ajuda` 3.9/6.0, `financeiro` 87.0/90.0, CSS 9.0/11.0.
- `web.tar` SHA-256 `85ddc80eb94dddbdc4f6d5cd20efb62e8935c6a878614c2479b36b84ce435828`
  (local = VPS); `web-cutover.sh` rc=0, 355 arquivos conferidos byte a byte
  (manifesto `public-manifest.txt`).
- `web-cutover.sh` SHA-256 `b028b32f...0078` (inalterado), copia `web-cutover.sh.pre-1700381`.
- HTML servido referencia `app-MMWPD34H.js`; arquivo servido SHA-256 `e1032abf1c5905c3...`
  (igual ao disco da VPS).
- Scripts classicos: instalados os 7 da raiz do preview e os 4 de `app/` a partir do
  commit 1700381 (so `client-api.js` mudou em relacao ao 527483d). Hashes servidos
  em `https://hml.amparius.com/<arquivo>` (a pagina carrega `./client-api.js`,
  `./auth-catalog.js`, `./auth-session.js`, `./company-switch.js`) = repo:
  `client-api.js` `41b635d0...d194`, `auth-catalog.js` `aae45f29...b4808`,
  `auth-session.js` `f79db91f...cc71`, `company-switch.js` `315531ea...f33df`.
  No disco, a raiz do preview (`login.js` `15a74532...99d9`, `route-guard.js`
  `7d15f6c5...e56ab`, `company-switch-ui.js` `06bd0b7b...8a1b`) tambem = repo.
  Backup do estado anterior em `classicos.pre-1700381/` e `classicos.527483d/`.
- Sondas: `/healthz` 200, `/readyz` 200, home 200, manager 200; `/_dev/`, `/v1/context`,
  `/painel/`, `/version` 404; `POST /v1/auth/login` com `{}` 400; credencial ficticia
  `smoke.ficticio@invalid.example` 401, sem 5xx.
- Caddy/CSP/API intocados (iguais antes e depois): Caddyfile ativo `15488042...df59`,
  CSP SHA-256 `bb9c198c...c503d`, imagem da API `aadd4908...29c53` com `StartedAt`
  `2026-12-05T17:40:40Z`, container de borda `amparius-staging-https`
  (container `716a9543953c`; imagem `003a97808e78`) sem reinicio.

## Rollback
`app.previous` = web 527483d (entry `app-IAPGDFCZ.js`, verificado no index.html).
Comando: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`.
Tar de reserva: `web.tar.527483d` (SHA-256 `2c46d3121572437d...aef67`).
O `web-cutover.sh` reverte `app/` inteiro (inclui os classicos de `app/`, que ficam em
`app.previous`). A raiz do preview nao e servida em hml; para restaurar mesmo assim:
`cp -a classicos.527483d/. /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview/`
(sem o subdiretorio `app/`, ja coberto pelo rollback). Rollback nao reexecutado.

## Nao provado
Comportamento na tela: 401 de uma chamada de modulo expirando a sessao e voltando ao
login com aviso; exige login autenticado, que nao tenho (fica com o Testador).
Arquivos servidos foram conferidos contra o disco da VPS e, nos classicos, contra o repo;
o `dist` servido nao foi comparado com o `dist` local alem do tar (que bate local = VPS).
