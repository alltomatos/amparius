# Publicação do client web por módulos em hml.amparius.com (`/app/`)

Estado: **publicado em 30/11/2026 e verificado por HTTPS**. Este runbook cobre a
rota `/app/`, o build/empacotamento da prévia, a migração 44→45, a CSP, a
verificação pós-deploy, o rollback e a lição do deploy concorrente.

Referências: PR [#126](https://github.com/alltomatos/amparius/pull/126) e
[#127](https://github.com/alltomatos/amparius/pull/127), `main` em `1087039`,
[ADR 0050](../adr/0050-frontend-client-web-stack.md),
[contrato de módulos visíveis](../contracts/control-plane-visible-modules-v1.md),
[desenho CW](../design/ux-navegacao-modulos-client-web.md) e
[publicação do login](hml-login-publicacao.md).

## 1. O que está no ar

| Item | Valor |
| --- | --- |
| Interface nova | `https://hml.amparius.com/app/` (Preact, CW-01..CW-06) |
| Redirecionamento | `/app` → `308` para `/app/` |
| Home antiga | continua na raiz `https://hml.amparius.com/`, com o link "Nova interface (beta)" |
| Login antigo | `https://hml.amparius.com/login.html` segue publicado (caminho de rollback) |
| Código publicado | `e4d13cf` (branch `ops/hml-app-route-publicacao`, mesclada no PR #127); `main` depois do merge: `1087039`, que só acrescenta o ajuste de CI |
| Imagem da API | `amparius-api:staging-e4d13cf` (`linux/amd64`, usuário `amparius`) |
| Migrações | célula `45` (0044 + 0045); control plane `4` (inalterado) |
| Edge | `amparius-staging-https`, `Caddyfile.e4d13cf`, prévia `preview-e4d13cf` |
| Estado do produto | `/app` é **beta**; a home antiga não foi substituída |

A API é a mesma do login (AUTH-01D.1). O que muda nesta publicação é a camada
estática `/app` e dois endpoints de autosserviço já liberados na borda.

## 2. Rotas no edge

O arquivo é [`deploy/staging/Caddyfile`](../../deploy/staging/Caddyfile), site
`hml.amparius.com`. O bloco `(tenant_auth_api)` é importado **somente** em hml.

| Caminho | Método | Comportamento |
| --- | --- | --- |
| `/`, `/index.html` | GET/HEAD | home antiga (prévia sintética), 200 |
| `/app` | qualquer | `308` para `/app/` |
| `/app/*` | GET/HEAD | `strip_prefix /app` + `root /srv/amparius-preview/app`; 200 |
| `/app/*` | outros | 404 (o `handle` de assets aceita só GET/HEAD) |
| `POST /v1/auth/{login,refresh,logout}` | POST | proxy para `127.0.0.1:18080`, corpo ≤ 4 KB, `Cache-Control: no-store` |
| `GET /v1/companies` | GET | proxy para a API |
| `GET /v1/users/me/visible-modules` | GET | proxy para a API (grade/barra) |
| `GET/PUT /v1/users/me/ui-preference` | GET/PUT | proxy para a API (preferência de navegação) |
| `/_dev/*`, `/v1/context`, `/painel/`, demais `/v1/*` | qualquer | 404 na borda |

`/app/` é estático: nenhuma chamada de mutação do cliente vai para `/app/*`;
tudo passa pelas rotas `/v1` acima. Barra dupla no caminho (`//v1/...`) é
rejeitada no edge pelo matcher `@dslash`.

## 3. Pré-requisitos

### 3.1 API

| Requisito | Efeito quando falta |
| --- | --- |
| `AMPA_CONTROL_POSTGRES_DSN` apontando para o papel `amparius_control_app` | a rota `GET /v1/users/me/visible-modules` **não é montada**: o mux responde `404` e a grade do `/app` cai no estado de erro ("Não foi possível carregar os módulos." + "Tentar novamente") |
| `AUTH_SIGNING_KEY_SEED` e `AUTH_SIGNING_KEY_ID` | `/v1/auth/*` responde `503 AUTHENTICATION_UNAVAILABLE` (fail-closed) |
| `AUTH_TRUSTED_PROXY_CIDRS` com a origem vista pela API (`172.20.0.1/32` em hml) | o limitador de login enxerga um IP único (limite global) ou confia demais no `X-Forwarded-For` |
| `ENABLE_DEV_ONBOARDING=false` | com `true` a API usa o ramo de desenvolvimento, que não registra `/v1/companies`, `/v1/context` nem as rotas de entitlement, e dispensa o control plane |

O código lê a variável **`AMPA_CONTROL_POSTGRES_DSN`**
(`internal/platform/config/config.go`). Comentários em `cmd/api/main.go` a
chamam de `CONTROL_PLANE_DSN` por abreviação; o nome que vale no ambiente é o
prefixado.

Papel do control plane (idempotente, na VPS, em
`/opt/amparius-staging/deploy/staging`):

```sh
sh scripts/control-app-role.sh status
sh scripts/control-app-role.sh apply
```

O script cria/ajusta `amparius_control_app` sem superusuário e sem
`BYPASSRLS`, grava o DSN em `/etc/amparius-staging/auth.env` (0600) e nunca
imprime a senha. `amparius_app` continua `NOSUPERUSER NOBYPASSRLS`.

### 3.2 Banco da célula

`goose` na versão **45**. A rota de preferência (`GET/PUT
/v1/users/me/ui-preference`) depende da tabela `identity.ui_preference` (0044)
e do grant por coluna (0045).

### 3.3 Pacote estático

`/srv/amparius-preview/app/` precisa conter `index.html`, `dist/`,
`config.js` e os quatro scripts clássicos reaproveitados
(`client-api.js`, `auth-catalog.js`, `auth-session.js`, `company-switch.js`).
Quem gera esse diretório é `deploy/staging/prepare-preview.sh` (§4).

## 4. Build e empacotamento

O `dist/` é **gitignored** (`web/staging/app/.gitignore`): ele é construído no
checkout da VPS a partir do lockfile, nunca versionado.

```sh
cd web/staging/app
npm ci
npm test          # inclui modules.test.mjs, nav-preference.test.mjs e login-controller.test.mjs
npm run build     # esbuild: bundle + 1 chunk por import() de módulo
cd ../../..
sh deploy/staging/prepare-preview.sh /caminho/absoluto/vazio
```

O que o script faz para `/app`:

1. exige `dist/app.js` e `dist/app.css`; se faltarem, sai com erro pedindo
   `npm ci && npm run build`;
2. copia `web/staging/app/index.html` para `<destino>/app/index.html`;
3. copia **apenas** `dist/*.js` e `dist/*.css` — sourcemap (`.map`) fica de
   fora;
4. copia os quatro scripts clássicos para `<destino>/app/`;
5. gera `<destino>/app/config.js` com o conteúdo estático
   `window.AMPARIUS_CONFIG = { apiBase: "", environment: "hml" };`.

O build apaga `dist/` antes de compilar (`build.mjs`), então um módulo removido
(ex.: Vendas) não continua publicado por engano. O job `web` da CI
([`.github/workflows/ci.yml`](../../.github/workflows/ci.yml)) repete
`npm ci`, `npm test`, `npm run build` e o empacotamento, e **falha** se a
prévia contiver qualquer `.map` ou a palavra `vendas`.

Nada de script inline: a configuração é o `config.js` externo e o CSP é
`script-src 'self'`. Nenhum `.env` é copiado para a prévia.

Evidência local desta auditoria (30/11/2026, Node 22.22.3):

```text
npm test  -> 20 testes, 20 pass, 0 fail
npm run build -> dist/app.js 13.044 B, app.css 5.182 B e 8 chunks (10 .js no total)
prepare-preview.sh -> exit 0; app/ com index.html, config.js, 4 scripts, dist/ com 10 .js + 1 .css
sourcemaps na prévia: 0
ocorrências de "vendas" no dist: 0
```

## 5. Migração 44 → 45

Duas migrações compõem esta publicação. A 0044 cria a tabela; a 0045 corrige
o privilégio. Um banco que já estava em 44 executa só a 45.

| Arquivo | O que faz |
| --- | --- |
| [`0044_identity_ui_preference.sql`](../../migrations/0044_identity_ui_preference.sql) | cria `identity.ui_preference (tenant_id, user_id, nav_mode, updated_at)`, PK composta, FK para `identity.app_user`, `CHECK nav_mode IN ('top','sidebar')`, RLS com policy `ui_preference_tenant_isolation`, `GRANT SELECT, INSERT, UPDATE` para `amparius_app` |
| [`0045_identity_ui_preference_column_grants.sql`](../../migrations/0045_identity_ui_preference_column_grants.sql) | `REVOKE UPDATE` na tabela e `GRANT UPDATE (nav_mode, updated_at)` — privilégio mínimo por coluna |

A 0045 é **forward-only** e só troca privilégio; não move dado, não recria
tabela e não apaga linha. O `Down` dela restaura o `UPDATE` amplo da 0044 —
por isso ele **não** é usado no rollback de aplicação (§8).

Procedimento:

1. **Backup prévio obrigatório** das duas bases (célula e control plane), com
   hash e restore de teste em instância isolada:

   ```sh
   mkdir -p /opt/amparius-staging-backups/<stamp>
   pg_dump -Fc -d amparius         -f /opt/amparius-staging-backups/<stamp>/amparius.dump
   pg_dump -Fc -d amparius_control -f /opt/amparius-staging-backups/<stamp>/amparius_control.dump
   pg_dumpall --globals-only        > /opt/amparius-staging-backups/<stamp>/globals.sql
   sha256sum /opt/amparius-staging-backups/<stamp>/* > /opt/amparius-staging-backups/<stamp>/SHA256SUMS
   ```

   O restore de teste usa `scripts/homolog-backup-restore.ps1` (PowerShell) ou
   um banco descartável; nunca se aplica migração nova direto em hml sem
   backup verificado.

2. **Conferir o estado antes** (não presumir):

   ```sh
   goose -dir migrations postgres "$PG_ADMIN_DSN" status
   goose -dir migrations/control postgres "$CONTROL_ADMIN_DSN" status
   ```

   `PG_ADMIN_DSN` e `CONTROL_ADMIN_DSN` são os DSNs administrativos do
   ambiente, lidos do `.env` da VPS na sessão do operador — nunca gravados em
   repositório, chat ou log. Esperado antes desta publicação: célula 43 ou 44
   (a 0044 pode ainda não ter sido aplicada), control 4.

3. **Aplicar só até a 45**, para não levar migração futura de carona:

   ```sh
   goose -dir migrations postgres "$PG_ADMIN_DSN" up-to 45
   goose -dir migrations postgres "$PG_ADMIN_DSN" status
   ```

4. **Verificar o resultado** (leitura):

   ```sql
   -- UPDATE de tabela deve estar ausente; por coluna, só nav_mode/updated_at
   SELECT grantee, privilege_type, column_name
     FROM information_schema.column_privileges
    WHERE table_schema = 'identity' AND table_name = 'ui_preference'
    ORDER BY grantee, privilege_type, column_name;

   -- RLS ligada e policy presente
   SELECT relrowsecurity FROM pg_class WHERE oid = 'identity.ui_preference'::regclass;
   SELECT polname FROM pg_policy WHERE polrelid = 'identity.ui_preference'::regclass;

   -- papel de aplicação sem superuser/BYPASSRLS
   SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = 'amparius_app';
   ```

   Esperado: `amparius_app` com `UPDATE` apenas em `nav_mode` e `updated_at`,
   `relrowsecurity = t`, policy `ui_preference_tenant_isolation`, e
   `rolsuper = f`, `rolbypassrls = f`.

5. A migração da célula roda no mesmo deploy da imagem; o control plane não
   muda nesta publicação.

## 6. CSP e superfície

Cabeçalho aplicado em `/app/*` (e na prévia da raiz):

```text
default-src 'none'; script-src 'self'; img-src 'self';
style-src 'self' 'unsafe-inline'; connect-src 'self';
base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

- `script-src 'self'`: nenhum script inline, nenhum `eval`; o `config.js` é
  arquivo externo servido da mesma origem.
- `connect-src 'self'`: a API é a mesma origem de `hml.amparius.com`, então
  `apiBase: ""` funciona sem liberar domínio externo.
- `style-src` mantém `'unsafe-inline'` no cabeçalho (igual à prévia da raiz),
  mas o app atual usa só a folha externa `dist/app.css`: não há `<style>` nem
  atributo `style` no HTML servido.
- `form-action 'none'`: formulários não navegam para fora; o login é `fetch`.
- `manager.amparius.com` continua com `connect-src 'none'` e não serve `/app`.

Validar o cabeçalho depois do deploy:

```sh
curl -sSI https://hml.amparius.com/app/ | grep -i content-security-policy
```

## 7. Verificação pós-deploy

Execute de fora da VPS. A coluna "observado" é a checagem feita em 30/11/2026,
16:43 (America/Fortaleza, 19:43 UTC).

| Verificação | Comando | Esperado | Observado |
| --- | --- | --- | --- |
| Interface nova | `curl -o /dev/null -w '%{http_code}' https://hml.amparius.com/app/` | 200 | 200 |
| Redirecionamento | `curl -o /dev/null -w '%{http_code} %{redirect_url}' https://hml.amparius.com/app` | 308 + `/app/` | 308 + `https://hml.amparius.com/app/` |
| Home antiga | `curl -o /dev/null -w '%{http_code}' https://hml.amparius.com/` | 200 | 200 |
| Config externa | `.../app/config.js` | 200, `apiBase: ""` | 200 |
| Bundle | `.../app/dist/app.js` | 200 | 200 |
| Chunk de módulo | comando em §7.1 | 200 | 200 (`financeiro-TZZ72RSB.js`) |
| Sourcemap fora da prévia | `.../app/dist/app.js.map` | 404 | 404 |
| Módulos visíveis sem token | `.../v1/users/me/visible-modules` | 401 | 401 |
| Preferência sem token | `.../v1/users/me/ui-preference` | 401 | 401 |
| Dev fechado | `.../_dev/` | 404 | 404 |
| Contexto fechado | `.../v1/context` | 404 | 404 |
| Entitlements fechados | `.../v1/companies/<id>/entitlements` | 404 | 404 |
| Manager sem `/app` | `https://manager.amparius.com/app/` | 404 | 404 |
| Login legado | `.../login.html` | 200 | 200 |
| CSP | cabeçalho de `/app/` | `script-src 'self'`, `connect-src 'self'` | igual |

### 7.1 Chunk de módulo

O hash do chunk muda a cada build; não fixe o nome no runbook. Extraia do
`app.js` publicado e peça o arquivo:

```sh
chunk=$(curl -s https://hml.amparius.com/app/dist/app.js \
  | grep -o 'financeiro-[A-Z0-9]*\.js' | head -1)
curl -o /dev/null -w '%{http_code}\n' "https://hml.amparius.com/app/dist/$chunk"
```

Esperado: `200`. Se o chunk responder `404` e `app.js` responder `200`, a
prévia está incompleta — repita o empacotamento (§4) antes de investigar a
aplicação.

Com login real (usuário dono), a home deve ir para `/app/#/home` e a grade deve
mostrar **apenas** os módulos da licença ativa com permissão de leitura. A
verificação funcional com login de 30/11/2026 está descrita em
`docs/qa/hml-cw-publicacao/evidencias-2026-11-30.md`, ainda **não versionado
na `main`** (o arquivo existe só na branch de evidência do deploy).

## 8. Rollback

O rollback é **de aplicação**, não de schema. A 0045 não precisa ser revertida:
uma API anterior lê `identity.ui_preference` normalmente (a tabela existe desde
a 0044) e o grant por coluna não impede leitura.

### 8.1 Edge (interface)

1. Parar o edge atual e religar a revisão anterior, mantendo volumes ACME:

   ```sh
   docker stop amparius-staging-https
   docker rename amparius-staging-https amparius-staging-https-e4d13cf   # preserva para reinspeção
   docker start amparius-staging-https-pre-<sha-anterior>
   ```

   O nome do contêiner parado é o que foi registrado na publicação
   (`amparius-staging-https-pre-<sha>`; não presuma o `<sha>`, confira com
   `docker ps -a`). Se ele não existir, recrie com o `Caddyfile.<sha>` e a
   prévia `preview-<sha>` da revisão desejada.

2. Revisões disponíveis: `preview-0ce5173` (login de 30/11 pela manhã) e
   `preview-4192442` (base do PR #126). A prévia é um diretório; se ele já
   tiver sido sobrescrito, gere de novo a partir do commit pinado com
   `prepare-preview.sh` (§4).

3. Novo conteúdo publicado não sai por "desfazer arquivo": o caminho é
   religar o contêiner com a prévia da revisão correta.

### 8.2 API

```sh
# no /opt/amparius-staging, com o .env da VPS
API_IMAGE=amparius-api:staging-0ce5173 docker compose --env-file .env up -d --no-deps api
```

Imagens preservadas para rollback: `staging-e4d13cf` (atual), `staging-4192442`
e `staging-0ce5173`. Confirme `readyz` 200 depois da troca.

### 8.3 Quando restaurar backup

Só se a imagem anterior for **incompatível** com o schema novo. Nesse caso,
corte o tráfego, restaure o dump do backup do §5 e só então suba a imagem
antiga. Nunca rode `goose down` em hml.

## 9. Incidente: deploy concorrente e chunk de vendas

O que aconteceu em 30/11/2026 (registro do líder e evidência de
`docs/qa/hml-cw-publicacao/evidencias-2026-11-30.md` §6):

- entre 19:18 e 19:19 UTC, enquanto uma sessão preparava a publicação da
  revisão `4192442`, **outra sessão publicou `e4d13cf` no mesmo host**:
  recriou `staging-api-1`, trocou o edge para `Caddyfile.e4d13cf` /
  `preview-e4d13cf` e deixou a UI em `/app/`;
- uma variante publicada na **raiz** carregava chunk do módulo **vendas**, que
  esta fatia não publica (não existe código de entitlement nem módulo backend
  de vendas);
- a branch dessa publicação concorrente foi apagada do remoto depois do
  merge; `origin` hoje não tem `ops/hml-app-route-publicacao` (conferido com
  `git ls-remote --heads origin`);
- a publicação válida é a de `/app/` (§1). A home antiga na raiz continua a
  prévia sintética, com o link "Nova interface (beta)".

Consequências para quem opera:

1. `staging-api-1`, `API_IMAGE` e o edge precisam apontar para o **mesmo**
   commit; o checkout em `/opt/amparius-staging` estava em `5bfeff0` (base de
   `e4d13cf`), o que não corresponde ao commit em execução. Alinhar antes da
   próxima publicação.
2. O build apaga `dist/` e a CI falha se `vendas` aparecer no pacote — são as
   duas travas que impedem repetir o problema.

Lição operacional: **uma publicação por vez**. Antes de trocar a imagem ou o
edge, registrar e conferir:

```sh
git rev-parse --short HEAD
docker inspect --format '{{.Config.Image}}' staging-api-1
grep '^API_IMAGE=' .env
docker ps --format '{{.Names}}\t{{.Image}}' | grep amparius-staging
ls -1 /opt/amparius-staging-backups | tail -3
```

Se qualquer item divergir do que foi combinado, **pare** e avise. Depois de
publicar, registre commit, imagem, `Caddyfile.<sha>`, `preview-<sha>` e os
resultados da §7 no mesmo lugar — é isso que permite rollback sem adivinhação.

## 10. Pendências e o que não foi verificado

- Alinhar o checkout da VPS (`/opt/amparius-staging`) ao commit publicado
  (`e4d13cf`); a evidência de 30/11 registra `5bfeff0`.
- A troca de empresa com **mais de uma** empresa não foi exercitada (o tenant
  de hml tem uma).
- **Dados financeiros no beta:** `/app` abre Financeiro, mas a borda só libera
  `visible-modules` e `ui-preference`. As abas Caixa/sessões e Parcelas fazem
  `GET /v1/finance/cash-sessions` e `GET /v1/finance/titles`, que hoje
  respondem **404** no edge → a tela mostra "Não foi possível carregar. Tentar
  novamente?". Publicar essas rotas é fatia própria, com contrato e revisão.
- A home antiga continua na raiz; aposentá-la é decisão de produto, não deste
  runbook.
- `favicon.ico` não é publicado de propósito (404).
- Não houve acesso à VPS nesta auditoria: as verificações de §7 são por HTTPS
  público; as de banco/edge vêm da evidência do deploy.

## 11. Evidências desta auditoria

Executado em 30/11/2026, a partir de `D:\dev\amparius` (branch de documentação
sobre `1087039`):

```text
git log -1 --oneline           -> 1087039 Merge pull request #127 ...
git ls-remote --heads origin   -> sem ops/hml-app-route-publicacao
cd web/staging/app; npm test   -> tests 20, pass 20, fail 0
npm run build                  -> dist gerado (app.js, app.css, 10 .js no total)
sh deploy/staging/prepare-preview.sh <tmp> -> exit 0
  maps na prévia: 0 | "vendas" no dist: 0 | dist: 10 .js + 1 .css
curl (HTTPS público): /app/ 200; /app 308; raiz 200; config.js 200;
  dist/app.js 200; financeiro-TZZ72RSB.js 200; app.js.map 404;
  visible-modules 401; ui-preference 401; _dev/ 404; /v1/context 404;
  entitlements 404; cash-sessions 404; finance/titles 404; manager /app/ 404
```

O `Caddyfile` e a migração 0045 foram lidos do commit publicado; a validação
de `caddy validate` e a execução da migração em hml pertencem ao registro do
deploy (`docs/qa/hml-login-publicacao/` para o login e
`docs/qa/hml-cw-publicacao/evidencias-2026-11-30.md` para esta publicação).
