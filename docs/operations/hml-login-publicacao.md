# Publicação do login do cliente web em hml.amparius.com (AUTH-01D.1)

> **Correção (08/12/2026):** `POST /v1/auth/bootstrap/complete` **não está mais
> fechada na borda**. Está liberada no `@auth_post` do
> `deploy/staging/Caddyfile` (corpo máx. 4 KB, `no-store`) desde a ativação de
> usuários (fatia 2 RBAC). As menções abaixo a "fechada no edge" e ao 404 dessa
> rota descrevem o estado de 29-30/11/2026. `recovery/*`, `revoke` e `invite`
> seguem fechadas. Ver `docs/operations/hml-caddy-alinhamento-2026-12-08.md`.

Estado: **rollout executado em hml em 30/11/2026** (§8). As seções 1 a 7
mantêm o registro do plano e da execução; a interface por módulos publicada no
mesmo dia em `/app/` tem runbook próprio em
[hml-app-publicacao.md](hml-app-publicacao.md). Referências: ADR 0048 (§5, §6,
§10, §12, §14), issue #103, commit base 588287f.

## 1. O que o patch muda

| Arquivo | Mudança |
|---|---|
| `deploy/staging/prepare-preview.sh` | Copia para a prévia `login.html`, `login.js`, `auth.css`, `auth-catalog.js`, `auth-session.js`, `route-guard.js`, `company-switch.js` e `company-switch-ui.js` (`client-api.js` e `client-live.js` já eram copiados). Pacote total: 22 arquivos. |
| `deploy/staging/Caddyfile` | `@preview` de `hml.amparius.com` passa a servir os arquivos acima. Novo snippet `(tenant_auth_api)`, importado **somente** em `hml.amparius.com`, encaminha à API em `127.0.0.1:18080` apenas `POST /v1/auth/(login\|refresh\|logout)` (corpo máx. 4 KB) e `GET /v1/companies`, ambos com `Cache-Control: no-store`. CSP de hml: `connect-src 'self'` (única mudança na CSP). `manager.amparius.com` fica idêntico (`connect-src 'none'`, sem rota de auth). |

Tudo o mais continua 404 no edge: `/_dev/*`, `/v1/context`, `/painel/`, `/v1/auth/{bootstrap/complete,recovery/*,revoke,invite}`, qualquer outra `/v1/*` e rotas de plataforma. Os matchers de `/v1/auth/*` e `/v1/companies` usam `path_regexp` ancorado (diferencia maiúsculas, sem barra final).

## 2. Evidências locais (nada na VPS)

Ambiente: imagem Caddy pinada `caddy@sha256:003a9780…6836f0` (v2.11.9) com `Caddyfile` derivado (portas 18081/18082, sem TLS) e um upstream falso em 18080.

- `caddy validate`: `Valid configuration`; `caddy fmt --diff` sem diferenças.
- Dry-run de `prepare-preview.sh`: saída 0, 22 arquivos.
- Teste funcional do edge (resumo; saída completa anexada):
  - 15 estáticos de hml: 200. `login.html` com `connect-src 'self'`; manager com `connect-src 'none'`.
  - `POST login/refresh/logout` e `GET /v1/companies`, `/healthz`, `/readyz`: 200 (chegam ao upstream).
  - 404: `GET /v1/auth/login`, `POST /v1/companies`, `/v1/companies/`, `/v1/companies/x/entitlements`, `bootstrap/complete`, `recovery/request`, `recovery/complete`, `revoke`, `invite`, todas as `/_dev/*`, `/v1/context`, `/v1/parties`, `/v1/finance/titles`, `/painel/`.
  - Contornos: `/v1/auth/login/../../_dev/onboarding`, `/v1/auth/login/`, `/V1/AUTH/LOGIN`, `%2f..%2f_dev`, `%0a`: 404.
  - **Hardening (parecer do Analista):** `//v1/auth/login`, `/v1//auth/login`, `/v1/auth//login`, `//v1/auth/refresh`, `//v1/auth/logout`, `//v1/companies` e `//login.html` respondem 404 no edge (matcher `@dslash` sobre `orig_uri.path`); o upstream só recebeu caminhos normalizados. Antes, `//v1/auth/login` chegava à API (que respondia 301 pelo ServeMux). Evidências: `edge-functional-test-hardening.txt`, `caddy-validate-hardening.txt`.
  - Corpo de 5000 B em `/v1/auth/login`: 413.
  - `X-Forwarded-For` forjado pelo cliente (`6.6.6.6`) é sobrescrito pelo Caddy (upstream vê o IP da conexão).
  - manager: `/`, `/healthz`, `/readyz` 200; `/v1/auth/login`, `/v1/companies`, `/login.html`, `/v1/context` 404.

## 3. API: o que a VPS roda hoje e o que falta

Verificado (somente leitura) na tarefa anterior: a imagem `amparius-api:staging` em execução é anterior ao 588287f e **não** tem as rotas `/v1/auth/*` nem a migração de identidade. O ambiente da API (`deploy/staging/.env.example`) não define `AUTH_*` nem o DSN do control plane. Sem `AUTH_SIGNING_KEY_SEED`, as rotas `/v1/auth/*` respondem 503; sem `AMPA_CONTROL_POSTGRES_DSN`, `/v1/companies` não é registrada.

Só publicar o patch do edge sem trocar a API deixaria o login respondendo 404/503. Ordem seguida no rollout de 30/11/2026 UTC (ordem explícita do líder, commit 0ce5173; resultado na seção 8):

1. Backup das duas bases (`amparius` e `amparius_control`) com SHA-256 e restore de teste em instância isolada (`scripts/homolog-backup-restore.ps1`).
2. Ensaiar as migrações numa cópia restaurada; confirmar `amparius_app` NOSUPERUSER NOBYPASSRLS e RLS ativo.
3. Build da imagem da API a partir de 588287f com alvo explícito; `docker build --check`; conferir `linux/amd64`, tamanho e smoke. Imagem anterior preservada: `amparius-api:staging-6947bf1`.
4. Segredos (nunca em chat, repositório, log ou imagem), fornecidos por canal seguro ao `.env` da VPS (não versionado): `AUTH_SIGNING_KEY_SEED` (Ed25519, base64) e `AUTH_SIGNING_KEY_ID`; `AMPA_CONTROL_POSTGRES_DSN` (papel não superusuário); `AUTH_TRUSTED_PROXY_CIDRS` com o endereço de origem visto pela API vindo do edge (esperado `172.20.0.1/32`, gateway de `staging_default`; confirmar nos logs antes de fixar).
5. Migrações forward-only com goose:
   - célula: estado atual 35 → **0037 a 0043** (a numeração pula a 0036: não existe arquivo `0036` em `migrations/` no 588287f, então a #82 não é aplicada por este caminho; conferir `goose status` antes);
   - control plane: estado atual 3 → **0004**.
6. Trocar somente o serviço `api`; depois publicar prévia e Caddyfile do edge (recriar apenas `amparius-staging-https`, mantendo volumes ACME; o container anterior fica parado como `amparius-staging-https-pre-<sha>`).
7. Validação pós-deploy: `/healthz`, `/readyz`, `login.html` 200, `/_dev/` 404, `/v1/context` 404, `POST /v1/auth/login` com credencial inexistente responde erro genérico (anti-enumeração), `GET /v1/companies` sem token 401.

**Revisão das migrações pendentes (0037–0043 e control 0004):** nenhuma seção `Up` tem `DROP TABLE`, `TRUNCATE` ou `DELETE`. A única remoção é a 0043, que troca o CHECK `login_audit_result_check` por uma versão que aceita `company_selection_required` (recria a constraint e revalida as linhas existentes; tabela pequena em hml). Conferir também, em cópia restaurada, os GRANTs por coluna da 0040 e que `amparius_app` segue NOSUPERUSER NOBYPASSRLS.

### Rollback

- API: `scripts/rollback-staging.ps1 plan` e `apply -AllowRollback` com `amparius-api:staging-6947bf1` e o dump do passo 1. Não faz `goose down` nem apaga volume. Se o schema novo for incompatível com a imagem anterior, cortar tráfego e restaurar o backup.
- Edge: recriar `amparius-staging-https` com o `Caddyfile.<sha>` e a prévia `preview-<sha>` anteriores (ou religar o container `-pre-<sha>`). Sem login publicado o hml volta à prévia sintética.

## 4. Existe usuário/tenant em hml? Como semear

Não há usuário nem credencial de login em hml (a API atual nem tem as tabelas de identidade). O ADR 0048 §12 prevê o primeiro acesso por **token de credencial de uso único** (`bootstrap/complete`), mas não existe hoje caminho no código que entregue esse token ao primeiro dono: o onboarding de desenvolvimento devolve só IDs, o convite exige usuário autenticado com `identity:write` e não há ferramenta de seed. `bootstrap/complete` está **fechada no edge** neste patch.

Opções (decisão do líder/Analista; nenhuma foi executada e nenhuma credencial foi criada):

- **A.** Pequeno utilitário de seed de homologação (`cmd/…`, nova fatia) que chame `IssueCredentialToken`, imprima o token uma vez no terminal da VPS e nunca o grave em log/repositório.
- **B.** Procedimento manual: túnel SSH para `127.0.0.1:18080` (sem expor `bootstrap/complete` publicamente), criar o tenant/usuário pelo onboarding de desenvolvimento e emitir o token de credencial com SQL administrativo roteirizado (hash SHA-256 do token de 32 bytes hex), concluindo `bootstrap/complete` pelo túnel.
- **C.** Abrir `bootstrap/complete` temporariamente no edge: **não recomendado** (superfície pública sem rate limit de borda).

Recomendação: A, em fatia própria com revisão do Analista.

## 5. Riscos de expor `/v1/auth/*` publicamente

1. **Sem rate limit por IP na borda.** (Hoje o limitador da API é em memória por processo, chave IP+e-mail, 20 tentativas/15 min, e responde o mesmo 401 genérico, sem 429; ver `ratelimit.go`.) A imagem Caddy pinada não traz módulo de rate limit; só há limite de corpo (4 KB). A proteção fica no limitador por IP em Redis e no bloqueio de 5 falhas/15 min em Postgres (ADR 0048 §10). Se `AUTH_TRUSTED_PROXY_CIDRS` estiver errado, o limitador enxerga o IP do edge e vira limite global (negação de serviço de login) ou, se confiar demais, aceita XFF forjado. O Caddy sobrescreve o XFF (testado).
2. **Força bruta e credential stuffing** continuam possíveis dentro dos limites; o bloqueio por conta pode ser usado para travar um usuário legítimo.
3. **Chave de assinatura em variável de ambiente** (sem cofre/KMS, lacuna já registrada no ADR 0048). Vazamento do `.env` permite forjar tokens. Rotação via `AUTH_PREVIOUS_*`.
4. **API de homologação roda com `APP_ENV=development`; `ENABLE_DEV_ONBOARDING` passa a `false` (decisão do líder, 29/11/2026).** Achado do ensaio em cópia: com `true` a API usa o ramo de desenvolvimento (`cmd/api/main.go`), que **não registra** `GET /v1/companies`, `GET /v1/context` nem as rotas de entitlement (404) e só avisa se o control plane falha; com `false` essas rotas existem (401 sem token), o DSN do control plane passa a ser obrigatório na partida e as rotas `/_dev/*` deixam de existir, inclusive no loopback 18080. `APP_ENV=development` foi mantido; não mudar para `production` sem fatia própria. Ver `docs/qa/hml-login-publicacao/ensaio-rollout-copia.md`.
5. **Barra dupla:** rejeitada no edge (404) depois do hardening; a API também não chama o handler (301 do ServeMux).
6. **Cloudflare:** hoje DNS-only. Se o proxy for ativado, o IP real do cliente e o XFF precisam ser reavaliados e `AUTH_TRUSTED_PROXY_CIDRS` revisto.
7. **Pós-login os dados continuam sintéticos** (sem `AMPARIUS_CONFIG`); o login em hml prova o fluxo, não o ERP.
8. `GET /v1/companies` depende do control plane e do DSN e só existe com `ENABLE_DEV_ONBOARDING=false`; sem isso a troca de empresa não funciona (404).
9. Enumeração de usuários: mitigada pelo handler (resposta genérica); validar na pós-checagem.

## 6. Não verificado

- ~~Comportamento real da API 588287f atrás do edge (usou-se upstream falso)~~: verificado por HTTPS na validação do rollout (ver `docs/qa/hml-login-publicacao/rollout-validacao-https.md`).
- ~~Aplicação real das migrações~~: ensaiada em cópia restaurada (duas vezes); a aplicação em hml real consta em `docs/qa/hml-login-publicacao/rollout-validacao-https.md`.
- ~~IP de origem~~: medido (`172.20.0.1`, §7).
- Senha errada de usuário existente: sem usuário em hml, só coberto por teste Go (login_integration_test).

## 7. Pré-requisitos verificados na VPS (29/11/2026, antes do rollout; superado pela seção 8)

- **Backup** das duas bases com SHA-256 e restore de teste comprovado; migrações 0037–0043 e control 0004 ensaiadas **só numa cópia descartável (já removida)**: ver `docs/qa/hml-login-publicacao/ensaio-backup-restore.md`.
- **IP de origem visto pela API:** `172.20.0.1` (gateway de `staging_default`; o edge em host network chega pelo docker-proxy de `127.0.0.1:18080`). Medido com `ss` dentro do namespace de rede de `staging-api-1` durante uma conexão local. Logo `AUTH_TRUSTED_PROXY_CIDRS=172.20.0.1/32`. Os logs da API não registram o endereço de origem.
- **Semente de assinatura:** gerada na VPS em `/etc/amparius-staging/auth.env` (0600, root:root; variáveis `AUTH_SIGNING_KEY_SEED`, `AUTH_SIGNING_KEY_ID` = `hml-20261130`, `AUTH_TRUSTED_PROXY_CIDRS`). Nenhum compose ou container lê esse arquivo hoje; o valor nunca foi impresso.
- **Control plane:** `AMPA_CONTROL_POSTGRES_DSN` **não** foi criado. Existem só os papéis `amparius` (administrativo) e `amparius_app`. As migrações do control esperam o papel `amparius_control_app` (GRANTs condicionais nas 0002–0004, que ficaram sem efeito por o papel não existir). `amparius_app` conecta ao banco mas não tem USAGE no schema `entitlement`. Com DSN configurado, a API **falha na partida** se a conexão ao control não funcionar. Falta, em ordem posterior: criar `amparius_control_app` (NOSUPERUSER NOBYPASSRLS, senha no cofre/`.env`), conceder os mesmos GRANTs das migrações 0002–0004 e acrescentar as variáveis `AUTH_*` e `AMPA_CONTROL_POSTGRES_DSN` ao `docker-compose.yml` (hoje o ambiente da API não as repassa).

## 8. Rollout executado em hml (30/11/2026, UTC)

Ordem do líder para o commit **0ce5173** (PR #118 mesclado). Evidências completas e saída bruta em `docs/qa/hml-login-publicacao/` (`rollout-validacao-https.md` e `rollout-saida-*.txt`).

| Etapa | Resultado |
| --- | --- |
| Compose `ENABLE_DEV_ONBOARDING=false` (achado do ensaio: o ramo de desenvolvimento não registra `/v1/companies`) | mesclado no PR #118 |
| Imagem `amparius-api:staging-0ce5173` (`docker build --check` sem avisos, linux/amd64, usuário `amparius`) | construída; `amparius-api:staging-6947bf1` mantida para rollback |
| Smoke em cópia nova restaurada (readyz 200, login genérico 401, `/v1/companies` 401, `/_dev/` 404) | passou (1ª rodada com readyz 503 por corrida do próprio ensaio: o rabbit abriu o listener depois; refeita) |
| Backup novo antes do goose, `sha256sum -c` | OK |
| `control-app-role.sh apply` no Postgres real | papel `amparius_control_app` sem superuser/BYPASSRLS; semente preservada |
| goose célula 35→43 e control 3→4 | OK; sem 0036; sem `goose down` |
| Troca só da `api` | `readyz` 200; porta só em `127.0.0.1:18080` |
| Prévia `preview-0ce5173` e edge recriado | `Caddyfile.0ce5173` validado; contêiner anterior parado como `amparius-staging-https-pre-0ce5173` |
| Validação por HTTPS | ver `rollout-validacao-https.md` |

Rollback (não acionado): `API_IMAGE=amparius-api:staging-6947bf1` no `.env` (cópia de antes em `/opt/amparius-staging-backups/before-0ce5173-deploy.*/env.staging.bak`) e `docker compose --env-file .env up -d --no-deps api`; edge: parar `amparius-staging-https`, renomear e iniciar `amparius-staging-https-pre-0ce5173`. Sem `goose down`; restore do backup só se o schema ficar incompatível com a imagem anterior.

## 9. Interface por módulos em `/app` (30/11/2026)

A mesma API do login passou a servir a interface nova do client web em
`https://hml.amparius.com/app/` (Preact, PR #126 e #127). Do lado da borda,
este runbook ganhou dois endpoints de autosserviço no bloco `(tenant_auth_api)`:

- `GET /v1/users/me/visible-modules` — grade e barra de módulos, já filtradas
  por licença ativa e permissão de leitura no servidor;
- `GET/PUT /v1/users/me/ui-preference` — preferência de navegação por usuário
  (migration 0044, grant por coluna na 0045).

`GET /v1/companies/{id}/entitlements` continua **fechada** no edge: a
navegação não a usa e `manager`/`operator` não têm `entitlement:read`. Sem
`AMPA_CONTROL_POSTGRES_DSN` (papel `amparius_control_app`), a rota de módulos
visíveis não é montada e o `/app` cai no estado de erro da grade.

Build, migração 44→45, CSP, verificação, rollback e o incidente do deploy
concorrente estão em [hml-app-publicacao.md](hml-app-publicacao.md). O guia do
usuário da interface é
[client-web-navegacao-modulos.md](../userguide/client-web-navegacao-modulos.md).
