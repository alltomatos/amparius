# Validação por HTTPS do rollout do login em hml (30/11/2026, UTC)

Commit implantado: **0ce5173** (PR #118). Imagem `amparius-api:staging-0ce5173`. Edge `Caddyfile.0ce5173` + `preview-0ce5173`. Nenhum usuário nem tenant criado; Cloudflare não tocada; sem 0036 e sem `goose down`. Saída bruta: `rollout-saida-etapa1-smoke.txt`, `rollout-saida-etapa4-deploy.txt`, `rollout-saida-etapa5-https.txt`.

## Resultado

| Verificação | Esperado | Obtido |
| --- | --- | --- |
| `GET /` e os 14 arquivos estáticos (login.html, login.js, auth.css, auth-catalog.js, auth-session.js, route-guard.js, company-switch.js, company-switch-ui.js, client-api.js, client-live.js, client-demo.js, staging.css, styles.css, logo) | 200 | 15/15 = 200 |
| `/healthz`, `/readyz` por HTTPS | 200 | 200, 200 |
| `GET /_dev/`, `/_dev/onboarding`, `/_dev/parties`, `POST /_dev/onboarding` | 404 | 404 (4/4) |
| `GET /v1/context`, `/v1/parties`, `/admin/v1/auth/login`, `/v1/companies/x/entitlements` | 404 | 404 (4/4) |
| `POST //v1/auth/login` e `/v1/auth/login/../../_dev/onboarding` | 404 | 404, 404 |
| Dois logins inválidos (e-mails inexistentes distintos) | mesma resposta genérica | 401 `INVALID_CREDENTIALS` "credenciais inválidas", corpo idêntico (exceto traceId) |
| `GET /v1/companies` sem token | 401 | 401 |
| `POST /v1/auth/login` com corpo de 5000 B | 413 | 413 |
| `Cache-Control` do login | `no-store` | `no-store` |
| CSP hml / manager | `connect-src 'self'` só em hml | hml `'self'`, manager `'none'` |
| manager: `/`, `/healthz`, `/readyz` e, em 404, `/login.html`, `POST /v1/auth/login`, `/v1/companies`, `/v1/context` | 200 ×3 e 404 ×4 | 200 ×3 e 404 ×4 |
| goose célula / control | 43 / 4 | 43 / 4 |
| Papéis | `amparius_app` e `amparius_control_app` sem superuser/BYPASSRLS | `f/f` e `f/f` (`amparius` administrativo segue `t/t`, como antes) |
| Porta 18080 | só loopback | `127.0.0.1:18080` (docker port e `ss`) |
| Demais contêineres da VPS (nginx_demos, postumos_*, superkuma, prometheus, cadvisor, buildkit; postgres/redis/rabbit do próprio Amparius) | uptime inalterado | semanas/dias de uptime preservados; só `staging-api-1` e o edge reiniciaram |
| 5xx nos logs da API desde a troca | 0 | 0 |

## XFF forjado: prova sem expor segredos

O IP só é usado pelo limitador em memória da API (chave IP+e-mail, 20 tentativas/15 min), que responde o mesmo 401 (sem 429); logo o status não distingue. O log da API registra `duration_ms` por requisição: tentativa limitada pula a consulta e o hash decoy e cai para 0 ms.

- Duas rodadas (25 e 26 tentativas), mesmo e-mail, **XFF forjado diferente a cada tentativa** (`10.9.8.N`, `10.7.6.N`).
- No servidor: as 20 primeiras levaram 41–64 ms; da 21ª em diante 0 ms (5 e 6 tentativas), enquanto e-mails novos (chave nova) seguiram em ~45 ms.
- Conclusão: o limitador enxergou **um único IP** apesar do XFF forjado; o edge sobrescreve o cabeçalho e `AUTH_TRUSTED_PROXY_CIDRS=172.20.0.1/32` só confia no gateway. O XFF forjado não permite escapar do limite. Os logs da API e do edge não contêm `6.6.6.6`.
- Efeito colateral: as chaves `xff-prova*` ficaram limitadas por 15 min em memória do processo; sem efeito em usuários (não há).

## O que não foi verificado

- Senha errada de **usuário existente**: sem usuário em hml (a ordem proibiu criar); coberto por teste Go (`login_integration_test`). Sucesso de login e troca de empresa também não foram exercitados pelo mesmo motivo.
- Na 1ª rodada da bateria (5a) o item "dois logins" devolveu 400 porque o PowerShell 5.1 removeu as aspas do corpo (defeito do meu teste); refeito em 5b com corpo em arquivo, 401.
- Na 1ª rodada do smoke em cópia, `readyz` deu 503 porque o rabbit ainda não abrira o listener (corrida do ensaio); na 2ª rodada, 200 com os quatro componentes ok.

## Efeitos de `APP_ENV=development`

Só dois efeitos no código: o valor aparece no log `api ouvindo` (`"env":"development"`) e ele habilita as rotas `/_dev/*` quando `ENABLE_DEV_ONBOARDING=true` (agora `false`). Não há cookie, CORS nem outro comportamento condicionado a ele (busca em `internal/` e `cmd/` não encontrou `SameSite`, `http.Cookie` nem `Access-Control`). Nenhum efeito concreto a corrigir; mudar para `production` fica para fatia própria.

## `/_dev` na VPS

Busca em `/opt/amparius-staging/deploy`, `/etc/amparius-staging`, `/root`, `/usr/local/bin` e cron: só o Caddyfile (a regra que devolve 404), o comentário do compose e `client-api.js` da prévia (modo dev do cliente, inativo sem `AMPARIUS_CONFIG`). Nenhum script operacional usa `/_dev`. Nada alterado.

## Resíduos (listados, não removidos)

- VPS: backups `/opt/amparius-staging-backups/before-{6947bf1,588287f-login,e5fb5e6-ensaio,0ce5173-deploy}.*`; ponteiro `/root/.amparius-last-backup-dir`; `/etc/amparius-staging/auth.env` (0600; agora com o DSN do control); `/etc/amparius-staging/Caddyfile.0ce5173` e `preview-0ce5173`; contêiner parado `amparius-staging-https-pre-0ce5173` (rollback); imagens `amparius-api:staging-{0ce5173,e5fb5e6,6947bf1,previous-a06c964}`; scripts `/tmp/s5*.sh`.
- Máquina local: worktree `D:\dev\amparius-wt-588287f` e `/tmp/hml`.
