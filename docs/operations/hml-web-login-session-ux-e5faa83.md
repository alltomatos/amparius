# Publicacao em hml: UX de login e sessao (web e5faa83)

Data: 09/12/2026. Cartoes D745hd8w, cDFTWQLq, gntFjdb1 (PR #233) e YwMCNynd (primeiro uso real
de `deploy/staging/web-classicos.sh`, PR #231). So client web; sem Go, migracao, API, Caddy ou CSP.
Parecer do Analista: APROVADO COM RESSALVAS, publicacao LIBERADA
(`docs/qa/pr233-login-session-ux-023e811-parecer.md`).

## O que foi publicado
- Commit `e5faa83` (squash do PR #233). Entry `app-KI3EIT5N.js` / `app-b276f4471d1d.css`.
- `web.tar` SHA-256 `8a5358aa92f72aa6f6d8a39def870e16845817b88728fd639d03524d912dc905`
  (local = VPS). `web-cutover.sh` rodou antes da retomada desta tarefa: manifesto
  `public-manifest.txt` com 368 linhas; `dist/app-KI3EIT5N.js` servido = disco da VPS
  (`d905f6d3...bf46`).
- `web-cutover.sh` da VPS inalterado: SHA-256 `b028b32f...0078` (w9TVHbBA).
- `web-classicos.sh` instalado na VPS: SHA-256
  `afdb37110394c029c6efd1a88129476bb44dfe9272000a9f1290bcfad02c5042` (= o do commit 2f66b7f do PR #231).
- Os classicos nao mudaram entre 3b7c345 e e5faa83 (diff so em `web/staging/app/src`, testes e
  `deploy/staging/web-classicos.test.sh`); o `publish` instalou e conferiu o mesmo conjunto.

## Testes locais (worktree `D:\dev\amparius-web-e5faa83`, em e5faa83)
- `npm test`: node `# pass 62`, `# fail 0`; vitest 22 arquivos, 234/234.
- `help:check`: `HELP_OK: 31 paginas, indice 3935 bytes gzip`.
- Gate de bundle: OK. `app` 29.6/30.0, `home-app` 40.4/41.0, `ativacao` 31.9/33.0,
  `ajuda` 3.9/6.0, `financeiro` 87.2/90.0, CSS 9.0/11.0.

## web-classicos.sh na VPS
- Existem `classicos.pre-e5faa83/` (11 arquivos, backup original) e `classicos.e5faa83/`.
  O backup tem `auth-session.js` `c0fcd102...ee45`, igual ao 3b7c345.
- Conferencia de leitura (`verify <fonte> <preview> https://hml.amparius.com`), exit 0:
  11 arquivos "disco OK"; 4 de `app/` "servido OK":
  `client-api.js` `41b635d0...d194`, `auth-catalog.js` `aae45f29...4808`,
  `auth-session.js` `c0fcd102...ee45`, `company-switch.js` `315531ea...33df`.
- Limite: a saida do `publish` em si (exit code na hora) nao foi preservada na retomada
  (execucao anterior interrompida por timeout do provedor). Prova indireta: existem os dois
  diretorios que so o script cria, e o `verify` posterior passa. `login.js`, `route-guard.js` e
  `company-switch-ui.js` so tem hash em disco conferido (R6).

## Caddy, CSP, API
- Caddyfile ativo `15488042...df59` (igual ao das publicacoes anteriores). Cabecalho CSP servido:
  `default-src 'none'; script-src 'self'; ... style-src 'self' 'sha256-441zG27r...kSkUJk='; ...`.
- Borda `amparius-staging-https`: container `716a9543953c`, `StartedAt 2026-12-08T17:51:23Z`, sem reinicio.
- API `amparius-staging-api-live-c92bf2d`: imagem `sha256:9a1fb64f...da63`,
  `StartedAt 2026-12-08T14:08:45Z`, RestartCount 0. Observacao: o registro de 1700381 cita
  outro identificador (`aadd4908...`, StartedAt 05/12); esta publicacao nao reiniciou nada, mas a
  divergencia de identificadores entre registros nao foi investigada.

## Fumaca
`/healthz` 200, `/readyz` 200, home 200, `manager.amparius.com/` 200; `/_dev/`, `/v1/context`,
`/painel/`, `/version` 404; `POST /v1/auth/login` com `{}` 400; credencial ficticia 401
(`INVALID_CREDENTIALS`), sem 5xx.

## Rollback
`app.previous` = web 3b7c345 (entry `app-MMWPD34H.js`, `auth-session.js` `c0fcd102...`).
Na VPS, em `/opt/amparius-staging-releases/detalhe-usuario-3525462`:
1. `bash web-cutover.sh rollback`
2. `bash web-classicos.sh rollback e5faa83 /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview /opt/amparius-staging-releases/detalhe-usuario-3525462`
Tar de reserva `web.tar.3b7c345` (`bb8be8d5...9871`). Rollback nao reexecutado.

## Nao provado
- Comportamento na tela (aviso de sessao expirada, mensagens do seletor, faixa do login): precisa
  de login autenticado; fica com o Testador.
- Exit code do `publish` real (ver limite acima).
