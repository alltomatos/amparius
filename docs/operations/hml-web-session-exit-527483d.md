# Publicacao em hml: sessao expirada unificada (web 527483d)

Data: 09/12/2026. Cartao V63XI50g / EoXkf3VN (PR #224). So client web; API
(`c92bf2d`, imagem
`sha256:aadd4908264b977d2bf3d402e7a82f4bac1eab1e18e614eb583fbe331fb29c53`),
Caddy (`15488042...df59`) e banco (Goose 68) nao mudaram. Parecer do Analista:
APROVADO COM RESSALVAS, publicacao LIBERADA
(`docs/qa/pr224-p1-p2-75ffc2b-parecer.md`).

- Commit `527483d` (squash de 80693e6 + dfca55f + 75ffc2b na main).
- Testes locais (worktree `D:\dev\amparius-web-527483d`, em 527483d):
  - `npm test`: node `# pass 56`, `# fail 0`; vitest 20 arquivos, 225/225.
  - `help:check`: `HELP_OK: 31 paginas, indice 3935 bytes gzip`.
  - Build: entry `app-IAPGDFCZ.js` / `app-b276f4471d1d.css`.
  - Gate de bundle: OK; `app` 29.5/30.0, `home-app` 40.0/41.0 (revisao 5),
    `ativacao` 31.7/33.0, `ajuda` 3.9/6.0, `financeiro` 87.0/90.0,
    CSS 9.0/11.0.
- `web.tar` SHA-256 `2c46d3121572437ddbb9ea326fb213af8cfaf705390ede54f811007e5e7aef67`
  (local = VPS), 346 arquivos conferidos byte a byte; manifesto com 346 linhas.
- Condicao w9TVHbBA: `web-cutover.sh` SHA-256
  `b028b32f4f9f0eb49a78f24c0deccff14809d51bb6e06c318c202b0a065e0078` (inalterado),
  copia em `web-cutover.sh.pre-527483d` e hash em `web-cutover.sh.sha256`.
- HTML servido referencia `app-IAPGDFCZ.js`; o arquivo servido tem SHA-256
  `9912ace7f8dfe9d11fae693300e2312bafcab754505be7d0e5ed5c71f8908da5`
  (igual ao disco da VPS).
- Sondas: `/healthz` 200, `/readyz` 200, home 200, manager 200;
  `/_dev/` 404, `/v1/context` 404, `/painel/` 404, `/version` 404;
  `POST /v1/auth/login` com `{}` responde 400.
- Fumaca de login: a tela de entrar carregou em `/`; com e-mail ficticio
  `smoke.ficticio@invalid.example`, o POST `/v1/auth/login` respondeu 401 e a UI
  mostrou "E-mail ou senha incorretos.", sem 5xx.
- Caddy/CSP/API intocados: Caddyfile ativo
  (`15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`,
  montado de `prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`),
  `content-security-policy` com SHA-256 `bb9c198c...c503d`, imagem da API
  `aadd4908...29c53` e `StartedAt` `2026-12-05T17:40:40Z`, container de borda
  `amparius-staging-https` (`003a97808e78`), tudo igual antes e depois.
- Scripts classicos: o `web-cutover.sh` troca apenas `dist/` e `index.html`;
  os classicos servidos estavam defasados. Nesta publicacao instalei os 7
  arquivos do 527483d na raiz do preview (`client-api.js`, `login.js`,
  `auth-catalog.js`, `auth-session.js`, `route-guard.js`, `company-switch.js`,
  `company-switch-ui.js`) e os 4 de `app/` (`client-api.js`, `auth-catalog.js`,
  `auth-session.js`, `company-switch.js`). Os hashes servidos conferidos:
  `auth-session.js` `f79db91f...cc71`, `company-switch.js` `315531ea...f33df`,
  `client-api.js` `2a0f4f5e...78768`, `login.js` `15a74532...99d9`,
  `auth-catalog.js` `aae45f29...b4808`, `route-guard.js` `7d15f6c5...e56ab`,
  `company-switch-ui.js` `06bd0b7b...8a1b`.
  Backup dos classicos anteriores em `classicos.pre-527483d/` (raiz e `app/`).

## Rollback
`app.previous` = web 419743f (entry `app-G7OSKWUC.js`, verificado no index.html).
Comando: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`.
Tar de reserva: `web.tar.419743f`, SHA-256
`f86d026f87aeaf8ceef49bdbb20591660295eae61d641fdccce81fef15b5e266`.
Como o `web-cutover.sh` nao reverte os classicos, o rollback completo inclui
restaurar `classicos.419743f/` (gerado do commit) na raiz do preview e em `app/`:
`cp -a /opt/.../classicos.419743f/. /opt/.../prep-6e0cad3.ONAIoB/preview/` e
`cp -a /opt/.../classicos.419743f/app/. /opt/.../prep-6e0cad3.ONAIoB/preview/app/`.
Rollback nao reexecutado.

## Nao provado
Aviso "Sessao expirada. Entre novamente." e os cenarios P1/P2 com sessoes reais:
exigem login autenticado e duas empresas, que nao tenho. A fumaca cobriu a tela
de entrar e o 401 para credencial ficticia. Arquivos servidos foram conferidos
contra o disco da VPS, nao contra o `dist` local. A origem dos classicos
defasados que estavam na VPS nao foi identificada por commit (nao batiam com
fba9171, 419743f nem 527483d).
