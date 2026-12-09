# Publicacao em hml: corrida switch/logout (web 419743f)

Data: 09/12/2026. Cartao SHjZNXBg (PR #221). So client web; API (`c92bf2d`, imagem
`sha256:aadd4908264b977d2bf3d402e7a82f4bac1eab1e18e614eb583fbe331fb29c53`), Caddy
(`42f0b835...4bed`) e banco (Goose 68) nao mudaram. Parecer do Analista:
APROVADO COM RESSALVAS em `docs/qa/web-switch-logout-race-98185c0-parecer.md`.

- Commit `419743f` (squash de 98185c0 + 9e1bc2d na main; origin/main ja estava nele).
- Testes locais (worktree `D:\dev\amparius-web-switch-logout`):
  - `npm test`: node `# pass 52`, `# fail 0`; vitest 19 arquivos, 219/219.
  - `help:check`: `HELP_OK: 31 paginas, indice 3936 bytes gzip`.
  - Build: entry `app-G7OSKWUC.js` / `app-ecd026a68a74.css`.
  - Gate de bundle: OK; `app` 29.4/30.0, `home-app` 39.8/40.0 (folga 0.2),
    `ativacao` 31.6/33.0, `ajuda` 3.8/6.0, `financeiro` 86.9/90.0,
    CSS 8.9/11.0.
- `web.tar` SHA-256 `f86d026f87aeaf8ceef49bdbb20591660295eae61d641fdccce81fef15b5e266`
  (local = VPS), 303 arquivos conferidos byte a byte; manifesto com 303 linhas.
- Condicao w9TVHbBA: `web-cutover.sh` SHA-256
  `b028b32f4f9f0eb49a78f24c0deccff14809d51bb6e06c318c202b0a065e0078` (inalterado),
  copia em `web-cutover.sh.pre-419743f` e hash em `web-cutover.sh.sha256`.
- HTML servido referencia `app-G7OSKWUC.js`; o chunk `AuthenticatedApp-BQYV6LLC.js`
  tem SHA-256 `b9f2e58d948cbed810516cd7144c175914d159c57155eb5fcc562a8c36b97c23`
  (servido = disco da VPS) e contem `SESSION_CLOSED`.
- Sondas: `/healthz` 200, `/readyz` 200, home 200, manager 200;
  `/_dev/` 404, `/v1/context` 404, `/painel/` 404, `/version` 404;
  `POST /v1/auth/login` com `{}` responde 400.
- Fumaca de login: a tela de entrar carregou em `/` (e-mail, senha, lembrar-me);
  com e-mail ficticio `smoke.ficticio@invalid.example`, o POST `/v1/auth/login`
  respondeu 401 e a UI mostrou "E-mail ou senha incorretos.", sem 5xx.

## Rollback
`app.previous` = web fba9171 (entry `app-BXKSNKQG.js`, verificado no index.html).
Comando: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`.
Tar de reserva: `web.tar.fba9171`, SHA-256
`ae7318a6e4838b014a92ca10bf7a1e923daaed31ac79a1dfcf8581fb70af07b3`.
Rollback nao reexecutado.

## Nao provado
Login autenticado com credencial real e comportamento na tela da troca de
empresa/logout: a fumaca cobriu a tela de entrar e a resposta 401 para
credencial ficticia. Arquivos servidos foram conferidos contra o disco da VPS,
nao contra o `dist` local.
