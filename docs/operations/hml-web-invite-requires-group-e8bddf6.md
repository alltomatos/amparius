# Publicacao em hml: criar usuario exige grupo (web e8bddf6)

Data: 08/12/2026. Cartao 2GGWORDc. So client web; API e Caddy nao mudaram (Caddyfile ativo `15488042...`, intacto).

- Commit `e8bddf6` (fast-forward sobre origin/main e67152a; push feito, sem perda de #210/#211/#212).
- Build com gate OK; entry `app-WT7MK7JE.js`; `AccessAdmin-XTSIYRGE.js` contem "Selecione ao menos um grupo".
- `web.tar` SHA-256 `e585f572c25a00ea038cf50cf4013f8b3e30abe6eb8e05b313c149d7d7fa5a55` (conferido local = VPS).
- `web-cutover.sh` rc=0, 216 arquivos conferidos byte a byte; manifesto `public-manifest.txt` com 216 linhas.
- Servido: HTML referencia `app-WT7MK7JE.js`; `AccessAdmin-XTSIYRGE.js` servido = disco (`588f8dfb...aa01a`), 1 ocorrencia do texto.
- Sondas: `/healthz` 200, `/readyz` 200, home 200, manager 200, `/_dev/` 404, `POST /v1/auth/login` vazio 400.

## Rollback
- Web anterior imediato: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback` restaura `app.previous`.
- ATENCAO: `app.previous` contem o web 31889ff (entry `app-NKI35Y3E.js`), nao o 4bead2e. Para voltar ao 4bead2e: na pasta da release, `cp web.tar.4bead2e web.tar && bash web-cutover.sh` (tar SHA `502e78e8...1e41f8`).

## Nao provado
Comportamento na tela (bloqueio ao criar usuario sem grupo, foco, mensagem) e login autenticado: para o Testador. Ressalva do Analista: grupo so com "Todo o tenant" ou sem permissao nao garante ativacao; API segue aceitando groups vazio.
