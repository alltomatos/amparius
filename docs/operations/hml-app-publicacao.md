# Publicação do client web por módulos em hml.amparius.com (`/app/`)

Estado: **publicado em 30/11/2026 e verificado por HTTPS**. Este runbook cobre a
rota `/app/`, o build/empacotamento da prévia, a migração 44→45, a CSP, a
verificação pós-deploy, o rollback e a lição do deploy concorrente.

> **Atualização de 30/11/2026 (ADR [0051](../adr/0051-raiz-do-subdominio-serve-client-web.md)):**
> a raiz `https://hml.amparius.com/` passou a servir o client web (login novo,
> logo à esquerda) a partir de `/srv/amparius-preview/app`; `/app` e `/app/*`
> respondem `308` para `/`. A home antiga foi aposentada. As seções abaixo que
> citam `/app/` descrevem a publicação anterior; onde houver conflito, vale
> esta nota. Edge publicado com `Caddyfile.01ec4ab`/`preview-01ec4ab`
> (branch `ops/hml-raiz-client-web`); rollback: religar
> `amparius-staging-https-pre-01ec4ab`. `manager.amparius.com` intocado.
> Verificação: `/` → 200 com CSP `style-src 'self'`; `/app/` → 308 para `/`;
> `/_dev/`, `/v1/context`, `/painel/` → 404.

> **Atualização de 01/12/2026 (rebuild shadcn, commit `01ce119`):** o login,
> a home, o shell e a aba Parcelas do Financeiro foram reescritos com
> shadcn/ui + Tailwind v4 (ADR 0052); a tabela de títulos passou a mostrar
> `party_name`, e a CSP do client web ganhou o hash do Radix Select. Nada
> abaixo descreve essa rodada: o runbook dela é
> [hml-shadcn-publicacao.md](hml-shadcn-publicacao.md). As rotas de `/app` e a
> migração 44→45 continuam como aqui descritas; a API não teve migração nova.

Referências: PR [#126](https://github.com/alltomatos/amparius/pull/126),
[#127](https://github.com/alltomatos/amparius/pull/127) e
[#129](https://github.com/alltomatos/amparius/pull/129) (rodada 2, branch
`ops/hml-app-b6-finance-csp`, commit `a27937c`), `main` em `cdd7b3c` (merge do
#128; código base do `/app` em `e4d13cf`),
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
| Código publicado | `e4d13cf` (PR #127) + rodada 2 `a27937c` (PR #129) |
| Imagem da API | `amparius-api:staging-e4d13cf` (`linux/amd64`, usuário `amparius`); a rodada 2 não troca a API |
| Migrações | célula `45` (0044 + 0045); control plane `4` (inalterado) |
| Edge | `amparius-staging-https` recriado na rodada 2 com o `Caddyfile` do PR #129; `Caddyfile`/prévia com o sha do registro do deploy |
| Estado do produto | `/app` é **beta**; a home antiga não foi substituída |

A API é a mesma do login (AUTH-01D.1). A base publicada em 30/11/2026
acrescentou a camada estática `/app` e dois endpoints de autosserviço; a
rodada 2 acrescentou dois `GET` de leitura do Financeiro. As rotas são
exatamente as da §2 — nada além delas passa pela borda.

A **rodada 2** (B6, PR #129) publicada em 30/11/2026 acrescentou os dois `GET`
de leitura do Financeiro na borda, endureceu a CSP do `/app` (`style-src
'self'`, sem `unsafe-inline`) e removeu o sourcemap do build. Não houve
migração, troca de API nem mudança em `manager.amparius.com`.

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
| `GET /v1/finance/cash-sessions` | GET | proxy para a API, `Cache-Control: no-store` (aba Caixa/sessões) |
| `GET /v1/finance/titles` | GET | proxy para a API, `Cache-Control: no-store` (aba Parcelas) |
| `/_dev/*`, `/v1/context`, `/painel/` e demais `/v1/*` não listados acima, incluindo `POST /v1/finance/cash-sessions`, `POST /v1/finance/payments`, `GET /v1/finance/titles/{id}` e `GET /v1/finance/cash-sessions/{id}` | qualquer | 404 na borda |

Os dois `GET` de finance usam `path` **exato** (sem barra final e sem
subcaminho) e só o método GET: detalhe e escrita continuam fechados. Tenant e
empresa vêm do token validado na API; a permissão efetiva não viaja no token —
a API a resolve a cada requisição, pelos grupos e pela versão de permissão. A
borda não filtra nem decide licença.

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

> **Hash do bundle:** o nome `app-<hash>.js` só reproduz com `npm ci` + `npm run build`
> sobre a árvore do lockfile. `npm install`, ou um `node_modules` ligado por
> junction/fora do lockfile, gera outro hash (caso do web e5faa83: build do
> Analista deu `app-RLTVNO55.js`; com `npm ci` deu `app-KI3EIT5N.js`, igual ao servido em hml).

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
(ex.: Vendas) não continua publicado por engano. Desde o PR #129 o build usa
`sourcemap: false`: não sai `.map` e o bundle também não carrega o comentário
`//# sourceMappingURL` — era esse comentário que fazia o navegador pedir um
`.map` inexistente e registrar 404 no console. O job `web` da CI
([`.github/workflows/ci.yml`](../../.github/workflows/ci.yml)) repete
`npm ci`, `npm test`, `npm run build` e o empacotamento, valida o `Caddyfile`
com a imagem pinada e **falha** se a prévia contiver qualquer `.map`, se
algum `.js` citar `sourceMappingURL` ou se aparecer a palavra `vendas`.

Nada de script inline: a configuração é o `config.js` externo e o CSP é
`script-src 'self'`. Nenhum `.env` é copiado para a prévia.

Evidência local desta auditoria (30/11/2026, Node 22.22.3):

```text
origin/main (cdd7b3c, sem o #129): npm test -> 20 testes, 20 pass, 0 fail
a27937c (PR #129): npm test -> 20 testes, 20 pass, 0 fail
a27937c: npm run build -> dist com 10 .js + app.css; 0 arquivos .map; 0 sourceMappingURL
a27937c: prepare-preview.sh -> exit 0; app/ com index.html, config.js, 4 scripts, dist/ com 10 .js + 1 .css
          0 sourcemaps | 0 sourceMappingURL | 0 ocorrências de "vendas" | config.js apiBase: ""
```

O build da `main` sem o #129 ainda gera `.map`; é justamente o que o PR #129
remove. Por isso o runbook só considera a publicação válida com o `a27937c`.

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

A rodada 2 endureceu **somente** o `/app`. A home na raiz e o
`manager.amparius.com` mantêm o cabeçalho anterior.

### 6.1 `/app/*`

Cabeçalho no ar:

```text
default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self';
connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

- `script-src 'self'`: nenhum script inline, nenhum `eval`; o `config.js` é
  arquivo externo servido da mesma origem.
- `connect-src 'self'`: a API é a mesma origem de `hml.amparius.com`, então
  `apiBase: ""` funciona sem liberar domínio externo.
- `style-src 'self'` (sem `'unsafe-inline'`): o `/app` não usa `<style>`, nem
  atributo `style`, nem `element.style`; os ícones são atributos SVG. Foi por
  isso que o `unsafe-inline` saiu só deste site.
- `form-action 'none'`: formulários não navegam para fora; o login é `fetch`.

### 6.2 Home (`/`) e `manager.amparius.com`

```text
# raiz de hml.amparius.com
default-src 'none'; script-src 'self'; img-src 'self';
style-src 'self' 'unsafe-inline'; connect-src 'self';
base-uri 'none'; frame-ancestors 'none'; form-action 'none'

# manager.amparius.com
default-src 'none'; script-src 'self'; img-src 'self';
style-src 'self' 'unsafe-inline'; connect-src 'none';
base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

- A home antiga mantém `style-src 'unsafe-inline'`; ela não foi tocada nesta
  rodada.
- O painel do manager precisa de `unsafe-inline` em `style-src` porque desenha
  o medidor de uso com `style="width:N%"` (`web/control-plane/app.js`).
  `connect-src 'none'` continua: o painel é sintético e não chama API.
- `manager.amparius.com` não serve `/app` (404) e não recebe o bloco
  `(tenant_auth_api)`.

### 6.3 Validar

```sh
curl -sSI https://hml.amparius.com/app/ \
  | grep -i content-security-policy        # sem 'unsafe-inline' em style-src
curl -sSI https://hml.amparius.com/ \
  | grep -i content-security-policy        # mantém 'unsafe-inline' em style-src
curl -sSI https://manager.amparius.com/ \
  | grep -i content-security-policy        # unsafe-inline em style-src, connect-src 'none'
```

## 7. Verificação pós-deploy

Execute de fora da VPS. A coluna "observado" é a checagem feita em 30/11/2026,
17:00 (America/Fortaleza, 20:00 UTC), já com a rodada 2 no ar.

| Verificação | Comando | Esperado | Observado |
| --- | --- | --- | --- |
| Interface nova | `curl -o /dev/null -w '%{http_code}' https://hml.amparius.com/app/` | 200 | 200 |
| Redirecionamento | `curl -o /dev/null -w '%{http_code} %{redirect_url}' https://hml.amparius.com/app` | 308 + `/app/` | 308 + `https://hml.amparius.com/app/` |
| Home antiga | `curl -o /dev/null -w '%{http_code}' https://hml.amparius.com/` | 200 | 200 |
| Config externa | `.../app/config.js` | 200, `apiBase: ""` | 200 |
| Bundle | `.../app/dist/app.js` | 200 | 200 |
| Chunk de módulo | comando em §7.1 | 200 | 200 (`financeiro-SUHMWFMN.js`) |
| Sourcemap | `.../app/dist/app.js.map` e `grep sourceMappingURL` no bundle | 404 e 0 ocorrências | 404 e 0 |
| Módulos visíveis sem token | `.../v1/users/me/visible-modules` | 401 | 401 |
| Preferência sem token | `.../v1/users/me/ui-preference` | 401 | 401 |
| Financeiro — caixa (GET) | `.../v1/finance/cash-sessions` | 401 sem token (rota montada) | 401 |
| Financeiro — parcelas (GET) | `.../v1/finance/titles` | 401 sem token (rota montada) | 401 |
| Financeiro — escrita/detalhe | `POST .../cash-sessions`, `POST .../payments`, `GET .../titles/<id>`, `GET .../cash-sessions/<id>` | 404 | 404 |
| Dev fechado | `.../_dev/` | 404 | 404 |
| Contexto fechado | `.../v1/context` | 404 | 404 |
| Entitlements fechados | `.../v1/companies/<id>/entitlements` | 404 | 404 |
| Manager sem `/app` | `https://manager.amparius.com/app/` | 404 | 404 |
| Login legado | `.../login.html` | 200 | 200 |
| CSP do `/app` | cabeçalho de `/app/` | `script-src 'self'`, `connect-src 'self'`, `style-src 'self'` | igual, sem `unsafe-inline` |
| CSP da raiz | cabeçalho de `/` | `style-src 'self' 'unsafe-inline'` | igual |
| CSP do manager | cabeçalho de `manager.amparius.com/` | `unsafe-inline` em style, `connect-src 'none'` | igual |

401 nas duas rotas de finance **não** é falha: sem token a API responde
`401 AUTHENTICATION_REQUIRED`. A rota está montada e a aba consulta a lista
quando há sessão; o teste com login real nesta rodada não foi feito (§10). O
detalhe e a escrita continuam em 404 porque não estão na borda (§2).

### 7.1 Chunk e sourcemap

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

O bundle não pode apontar para um `.map` que a prévia não publica:

```sh
curl -s https://hml.amparius.com/app/dist/app.js | grep -c sourceMappingURL
```

Esperado: `0` (e `grep -c` sai 1 quando a contagem é zero; leia o número, não o
código de saída). `app.js.map` deve responder `404`.

Com login real (usuário dono), a home deve ir para `/app/#/home` e a grade deve
mostrar **apenas** os módulos da licença ativa com permissão de leitura. **O
teste com login real nesta rodada não foi feito**; a verificação funcional
anterior de 30/11/2026 está descrita em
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
   docker rename amparius-staging-https amparius-staging-https-rodada2   # preserva para reinspeção
   docker start amparius-staging-https-pre-<sha-anterior>
   ```

   O nome do contêiner parado é o que foi registrado na publicação
   (`amparius-staging-https-pre-<sha>`; não presuma o `<sha>`, confira com
   `docker ps -a`). Se ele não existir, recrie com o `Caddyfile.<sha>` e a
   prévia `preview-<sha>` da revisão desejada.

2. Revisões disponíveis: a da rodada 1 (`preview-e4d13cf`) e a anterior ao
   login (`preview-0ce5173`). A prévia é um diretório; se ele já tiver sido
   sobrescrito, gere de novo a partir do commit pinado com
   `prepare-preview.sh` (§4). Para voltar só a CSP/build da rodada 1, basta
   usar o `Caddyfile`/prévia de `e4d13cf`; para voltar antes do `/app`, use
   `0ce5173`.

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

- Alinhar o checkout da VPS (`/opt/amparius-staging`) ao código em execução
  (`e4d13cf` + `a27937c`); a evidência de 30/11 registra o checkout em
  `5bfeff0`.
- A troca de empresa com **mais de uma** empresa não foi exercitada (o tenant
  de hml tem uma).
- **Dados financeiros no beta:** desde a rodada 2 (PR #129), `GET
  /v1/finance/cash-sessions` e `GET /v1/finance/titles` estão na borda e
  respondem **401** sem token; a intenção é que as abas Caixa/sessões e
  Parcelas consultem a lista com sessão válida. **Abrir/fechar caixa** (`POST
  /v1/finance/cash-sessions`), **pagamentos** (`POST /v1/finance/payments`) e
  o **detalhe** (`GET .../{id}`) seguem **404** no edge: essas operações não
  fazem parte do `/app` nesta fatia.
- **Verificação com login real nesta rodada:** não feita. O runbook não afirma
  que as listas renderizaram para um usuário autenticado; prova só que a rota
  está montada (401 sem token) e que o bundle é o publicado.
- Se o PR #129 ainda não estiver na `main` no momento da leitura, o
  `Caddyfile` versionado não reflete a borda da rodada 2 (as rotas de finance
  e a CSP sem `unsafe-inline` entram com o merge); a referência do que está no
  ar é o commit `a27937c`.
- A home antiga continua na raiz; aposentá-la é decisão de produto, não deste
  runbook.
- `favicon.ico` não é publicado de propósito (404).
- Não houve acesso à VPS nesta auditoria: as verificações de §7 são por HTTPS
  público; as de banco/edge vêm da evidência do deploy.

## 11. Evidências desta auditoria

Executada em 30/11/2026, primeiro sobre `1087039` (publicação) e depois sobre
`origin/main` em `cdd7b3c` + PR #129 (`a27937c`) para a rodada 2:

```text
git log -1 --oneline           -> cdd7b3c Merge pull request #128 ...
git log --oneline -1 a27937c   -> a27937c ops(staging): expoe GET de finance no /app, CSP...
cd web/staging/app; npm test   -> tests 20, pass 20, fail 0
npm run build                  -> dist com 10 .js + app.css; 0 .map; 0 sourceMappingURL
sh deploy/staging/prepare-preview.sh <tmp> -> exit 0
  maps na prévia: 0 | sourceMappingURL: 0 | "vendas" no dist: 0 | 10 .js + 1 .css
curl (HTTPS público, rodada 2):
  /app/ 200; /app 308; raiz 200; financeiro-SUHMWFMN.js 200; app.js.map 404;
  bundle sem sourceMappingURL; visible-modules 401; ui-preference 401;
  GET cash-sessions 401; GET titles 401; POST cash-sessions 404;
  POST payments 404; GET titles/{id} 404; GET cash-sessions/{id} 404;
  _dev/ 404; /v1/context 404; entitlements 404; manager /app/ 404
curl -sSI (CSP): /app sem 'unsafe-inline' em style-src; raiz e manager com
  'unsafe-inline'; manager com connect-src 'none'
```

O `Caddyfile` e a migração 0045 foram lidos do commit publicado; a validação
de `caddy validate` e a execução da migração em hml pertencem ao registro do
deploy (`docs/qa/hml-login-publicacao/` para o login e
`docs/qa/hml-cw-publicacao/evidencias-2026-11-30.md` para esta publicação).
