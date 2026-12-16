# Publicacao em hml: troca de empresa com REFRESH_INVALID (web cc9ca0d)

Data: 10/12/2026. Cartao hPHaplP7 (PR #246, squash `cc9ca0d`). So client web; sem Go, migracao, API, Caddy ou CSP.
Parecer do Analista: APROVADO COM RESSALVAS, publicacao liberada (`docs/qa/pr246-switch-refresh-invalid-0108451-parecer.md`).
Mudanca de producao: `web/staging/auth-session.js` (script CLASSICO, fora do bundle): `switchCompany` chama
`expire()` em REFRESH_INVALID/REFRESH_REUSE_DETECTED e rejeita SESSION_CLOSED, com guarda de epoch.

## O que foi publicado
- Commit `cc9ca0d` (a main so tinha docs acima do PR; origin/main = cc9ca0d no momento da publicacao).
- Build reproduzivel com `npm ci` (378 pacotes, Node v22.22.3, npm 10.9.8): entry `app-V7AMC2JW.js` / `app-b276f4471d1d.css`.
- Testes locais: node `# pass 62`, `# fail 0`; vitest 23 arquivos, 240/240; gate de bundle OK
  (`app` 29.6/30.0, `home-app` 40.4/41.0, `ativacao` 31.9/33.0, `ajuda` 3.9/6.0, `financeiro` 87.2/90.0, CSS 9.0/11.0).
- `web.tar` SHA-256 `81a76a82f8ddb2835cc8ddff4427b10effd0f74ff28ed8064f31831fd5258e34` (local = VPS).
- `web-cutover.sh` (inalterado, `b028b32f...0078`): `/healthz` 200, `/readyz` 200, `arquivos conferidos: 401`, exit 0.
- `web-classicos.sh publish cc9ca0d ... https://hml.amparius.com` (script `3e0de504...ddf87`): 11 "disco OK",
  7 "servido OK", `PUBLICADO cc9ca0d`, exit 0. `verify` posterior: exit 0, mesmos 7 "servido OK".
- `auth-session.js` servido = `19e85e388dd2d60c82fe4981039074fc636f7ac5fc26ee1ea1674499ddedefdc` = `git show cc9ca0d:web/staging/auth-session.js`.
  Demais servidos: `client-api.js` `41b635d0...`, `auth-catalog.js` `aae45f29...`, `company-switch.js` `315531ea...`,
  `login.js` `15a74532...`, `route-guard.js` `7d15f6c5...`, `company-switch-ui.js` `06bd0b7b...`.

## Caddy, CSP, API (inalterados)
- Caddyfile ativo `15488042...`; CSP servido igual (`default-src 'none'; script-src 'self'; ...`).
- `amparius-staging-https` StartedAt 2026-12-08T17:51:23Z, RestartCount 0; API `amparius-staging-api-live-c92bf2d`
  StartedAt 2026-12-08T14:08:45Z, RestartCount 0. Nada reiniciado.

## Fumaca
`/healthz` 200, `/readyz` 200, home 200, `manager.amparius.com/` 200; `/_dev/`, `/v1/context`, `/painel/`, `/version` 404;
login ficticio 401; sem 5xx.

## Rollback (nao executado)
`app.previous` = web e5faa83 (entry `app-KI3EIT5N.js`); tar de reserva `web.tar.e5faa83` (`8a5358aa...c905`).
Backup dos classicos: `classicos.pre-cc9ca0d/` (`auth-session.js` `c0fcd102...ee45`). Em
`/opt/amparius-staging-releases/detalhe-usuario-3525462`:
1. `bash web-cutover.sh rollback`
2. `bash web-classicos.sh rollback cc9ca0d /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview /opt/amparius-staging-releases/detalhe-usuario-3525462`

## Nao provado
- Comportamento na tela (troca de empresa com REFRESH_INVALID encerra a sessao; B nao e derrubada por recusa tardia de A):
  precisa de login autenticado; fica com o Testador. Nao declarado validado.
