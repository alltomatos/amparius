# Publicação em hml: detalhe do usuário revalida ao reabrir (web 4bead2e)

Data: 08/12/2026. Cartão pAUy6SPQ. Só client web; API e Caddy não mudaram (Caddyfile ativo `15488042…df59`, intacto).

- Commit: `4bead2e` (main, push feito; origin/main não perdeu nada, #210 e #211 preservados).
- Testes locais: node 52/52, vitest 204/204, `help:check` HELP_OK (31), build com gate OK. Entry `app-CP6AGGZZ.js`.
- `web.tar` SHA-256 `502e78e8bc4add316fe09c53a310bd7aaa7fb937a086df461c8413180f1e41f8`; publicado com `web-cutover.sh` (assets antes do HTML), 181 arquivos conferidos byte a byte, manifesto em `/opt/amparius-staging-releases/detalhe-usuario-3525462/public-manifest.txt`.
- `AccessAdmin-KG4UX4E6.js` servido = disco (`f8c3e357…24be`), contém `staleTime` e `refetchOnMount`.
- Sondas: `/healthz`, `/readyz`, home, manager 200; `/_dev/` 404; `POST login` vazio 400.

## Rollback
`bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback` restaura `app.previous` (web 31889ff). `app.previous.old` guarda o anterior a esse.

## Não provado
Comportamento na tela (reabrir e ver nova requisição): para o Testador. Login autenticado não exercitado.
