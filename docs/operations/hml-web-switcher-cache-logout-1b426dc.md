# Publicacao em hml: cache do seletor de empresa descartado no logout (web 1b426dc)

Data: 08/12/2026. Cartao QugfqMz2. So client web; API e Caddy nao mudaram (Caddyfile ativo `15488042...`, intacto). Sem migracao.

- Commit `1b426dc` (fast-forward sobre origin/main 97dc2fb; push feito).
- Testes locais: `npm test` = check-ui-imports + node 52/52 + vitest 207/207 (19 arquivos); `help:check` HELP_OK 31 paginas; build com gate OK; entry `app-EWP5JXIB.js`.
- `web.tar` SHA-256 `fbb4b7609df6b64a1358071ba75e4975684bbb1ee5a89c3cf0c22d6ed8542f8c` (local = VPS).
- `web-cutover.sh` rc=0, 250 arquivos conferidos byte a byte; manifesto com 250 linhas.
- Servido: HTML referencia `app-EWP5JXIB.js`; `AuthenticatedApp-JIURNWDS.js` servido = disco (`661db29b...b56d`).
- Sondas: `/healthz`, `/readyz`, home, manager 200; `/_dev/` 404; `POST /v1/auth/login` vazio 400.

## Causa do app.previous errado na publicacao anterior
No `web-cutover.sh`, `mv "$p/app" app.previous` com `app.previous` ja existente move o web vivo PARA DENTRO dele (`app.previous/app`) e deixa o conteudo antigo no lugar. Por isso o 4bead2e ficou aninhado em `app.previous/app` (entry `app-CP6AGGZZ.js`) e `app.previous` seguiu sendo o 31889ff. Correcao aplicada na VPS: antes do `mv`, o `app.previous` existente e rotacionado para `app.previous.<epoch>` (original em `web-cutover.sh.orig-pre-1b426dc`). O script na VPS nao e versionado no repositorio.

Estado apos esta publicacao: `app.previous` = web e8bddf6 (entry `app-WT7MK7JE.js`, verificado). Rotacionados: `app.previous.1796767606` (aninha o 4bead2e em `app/`), `app.previous.3525462`, `app.previous.old`.

## Rollback
`bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback` restaura `app.previous` (web e8bddf6). Tars guardados na pasta da release: `web.tar.e8bddf6` (SHA `e585f572...fa55`), `web.tar.4bead2e` (SHA `502e78e8...1e41f8`).

## Nao provado
Comportamento no navegador: apos Sair e login com outro usuario, o seletor de empresa nao deve mostrar empresas do usuario anterior. Ressalvas do Analista: reset antes do clear; sem teste de load em voo na UI; expiracao/401 nao leva ao login (sem reset).
