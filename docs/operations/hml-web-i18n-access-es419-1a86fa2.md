# Publicacao em hml: i18n es-419 de Cadastros e Acessos (web 1a86fa2)

Data: 09/12/2026. Cartao g6EWmiHx. So client web; API (c92bf2d), Caddy (`15488042...`) e banco (Goose 68) nao mudaram.

- Commit `1a86fa2` (fast-forward sobre origin/main 52f671d; push feito).
- Testes locais: node 52/52; vitest 19 arquivos, 213/213; `help:check` HELP_OK 31; build com gate OK; entry `app-Z7C6A56W.js`.
- `web.tar` SHA-256 `95396dd42bdf1ab0b4596fbb673dad76272c8c38e1e4266ea85e044c9bfa5b74` (local = VPS).
- Condicao w9TVHbBA: `web-cutover.sh` SHA-256 `b028b32f4f9f0eb49a78f24c0deccff14809d51bb6e06c318c202b0a065e0078`, copia `web-cutover.sh.pre-1a86fa2` e hash em `web-cutover.sh.sha256` no diretorio do release.
- `web-cutover.sh` rc=0, 297 arquivos conferidos byte a byte; manifesto com 297 linhas. HTML servido referencia `app-Z7C6A56W.js`.
- Sondas: healthz, readyz, home, manager 200; `/_dev/` 404; `POST /v1/auth/login` vazio 400.

## Rollback
`app.previous` = web 1b426dc (entry `app-EWP5JXIB.js`, verificado). `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`. Tar de reserva: `web.tar.1b426dc` (SHA `fbb4b760...2f8c`).

## Nao provado
Textos es-419 na tela (Testador). Hash de cada arquivo servido foi conferido pelo proprio script contra o disco, sem comparar com o `dist` local.
