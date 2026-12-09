# Publicacao em hml: criar usuario exige grupo com empresa (web fba9171)

Data: 09/12/2026. Cartao rHzseC4U. So client web; API (c92bf2d), Caddy (`15488042...`) e banco (Goose 68) nao mudaram. Parecer do Analista: APROVADO (`docs/qa/web-invite-company-f4ec04f-parecer.md`).

- Commit `fba9171` (fast-forward sobre origin/main 391652d; push feito; inclui f4ec04f).
- Testes locais: node 52/52; vitest 19 arquivos, 217/217; `help:check` HELP_OK 31; build com gate OK; entry `app-BXKSNKQG.js`.
- `web.tar` SHA-256 `ae7318a6e4838b014a92ca10bf7a1e923daaed31ac79a1dfcf8581fb70af07b3` (local = VPS).
- Condicao w9TVHbBA: `web-cutover.sh` SHA-256 `b028b32f4f9f0eb49a78f24c0deccff14809d51bb6e06c318c202b0a065e0078` (inalterado), copia `web-cutover.sh.pre-fba9171`.
- `web-cutover.sh` rc=0, 301 arquivos conferidos byte a byte; manifesto com 301 linhas. HTML servido referencia `app-BXKSNKQG.js`.
- Sondas: healthz, readyz, manager 200; `/_dev/` 404; `POST /v1/auth/login` vazio 400.

## Rollback
`app.previous` = web 1a86fa2 (entry `app-Z7C6A56W.js`, verificado no index.html). `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`. Tar de reserva: `web.tar.1a86fa2` (SHA `95396dd4...5b74`). Rollback nao reexecutado.

## Nao provado
Comportamento na tela (grupo com empresa, NO_PERMISSION) e login autenticado: com o Testador. Arquivos servidos conferidos contra o disco da VPS, nao contra o `dist` local.
