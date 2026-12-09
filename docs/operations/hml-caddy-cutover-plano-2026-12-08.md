# Plano de corte do Caddy em hml, junto com o detalhe de usuário (PREPARADO, NÃO EXECUTADO)

Estado: pacote para revisão do Analista. **Nada foi aplicado na VPS.** Só o Líder ordena o corte.

Branch `ops/caddy-align-hml`. Caddyfile versionado: SHA-256 do blob no git `dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0` (upstream `127.0.0.1:18082`).

Nota de CRLF: no Windows o checkout local vira CRLF e `sha256sum deploy/staging/Caddyfile` dá `02c7b3e1…625c`; esse NÃO é o hash que vai para a VPS. O hash válido é o do blob (LF): `git show HEAD:deploy/staging/Caddyfile | sha256sum`. Todos os hashes deste plano são sobre o blob.

## O que mudou no Caddyfile

- Upstream único `127.0.0.1:18082` (porta vigente da `api-live-b73b3ac`), no lugar de 18080 (16 ocorrências).
- `@rbac_admin`, ramo GET: `users(/uuid(/groups)?)?`. Abre só `GET /v1/identity/users/{id}`; PUT/PATCH/DELETE e demais métodos ficam como antes.
- Mantidos: `bootstrap/complete`, `payment-thresholds`, `reset-password`. `recovery/*` não entra (adiado; será configurado no portal SaaS).

## Evidência local

- `caddy validate` (`caddy:2-alpine`): `Valid configuration`.
- `node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs`: 24 testes, 0 falhas. Cobre rotas abertas, rotas que seguem fechadas (PUT/DELETE em `users/{id}`, `GET users/{id}/reset-password`, `auth/invite`, `recovery/*`, `/_dev/`, UUID inválido) e upstream único 18082.

## Porta da API nova

Cada publicação sobe uma API com porta própria. A nova (detalhe de usuário) usa a próxima livre; hoje 18080, 18081 e 18082 estão ocupadas, logo **18083** (conferir com `ss -ltn` no momento). O Caddyfile versionado fica em 18082; o corte renderiza a porta com `sed` e compara dois hashes:

- repo (blob): `dae2a93f…63c0`
- renderizado com 18083: `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`, calculado sobre o blob. Prova (saída real em 08/12/2026):
  ```
  $ git show HEAD:deploy/staging/Caddyfile | sha256sum
  dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0
  $ git show HEAD:deploy/staging/Caddyfile | sed 's/127\.0\.0\.1:18082/127.0.0.1:18083/g' | sha256sum
  15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59
  ```

Se a porta mudar, recalcular o segundo hash antes do corte. ADR de porta estável: `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`.

## Ordem: API → Caddy → web

Diretório `/opt/amparius-staging-releases/detalhe-usuario-3525462/` com `Caddyfile.previous` (cópia do arquivo ativo `f2236784…7ee4`), `Caddyfile.next`, `web.tar`, `api.tar`, `cutover.sh`.

1. **Pré-checagens (BLOQUEANTE):** reconfirmar na VPS, na hora do corte, com `ss -ltn`, a porta vigente (18082 escutando, igual à do Caddyfile ativo) e a nova (18083 livre ou já ocupada pela API nova). Se divergir, PARAR sem tocar no Caddy e recalcular o hash renderizado. O `caddy-cutover.sh` (`deploy/staging/scripts/caddy-cutover.sh`, modos `check|apply|rollback`) aborta com saída 2 e sem reiniciar a borda se: a 18083 estiver ocupada por algo que **não** responde como a API nova (`/healthz` = `{"status":"ok"}` e `/readyz` ready com `postgres`, `redis`, `rabbitmq`, `object_storage`), 18082 não escuta, hash do ativo ≠ `f2236784…7ee4` ou hash renderizado ≠ esperado (teste local: `web/control-plane/tests/caddy-cutover-guards.test.mjs`). Demais itens: `sha256sum` do Caddyfile ativo = `f2236784…7ee4`; `readyz` 200; Goose = 68 (sem migração nesta fatia); backup dos dois bancos com `sha256sum -c`; `caddy validate` de `previous` e `next` com a imagem pinada.
2. **Sondas antes:** `/healthz`, `/readyz` 200; `GET /v1/identity/users` 401; `GET /v1/identity/users/{uuid}` **404** (ainda fechado); `/_dev/` 404; `POST /v1/auth/login` sem corpo 400.
3. **API nova (porta 18083):** carregar `api.tar`, subir `amparius-staging-api-live-3525462` em `127.0.0.1:18083`, `readyz` interno 200. **Build da imagem com identidade:** `docker build --build-arg BUILD_COMMIT=<sha-curto> -t amparius-api:staging-<sha> .` (sem o `--build-arg` o commit sai `unknown`). Antes do corte do Caddy, conferir `curl -fsS http://127.0.0.1:18083/version` = `{"commit":"<sha-curto>"}`. **Limite:** a API ativa (`c92bf2d`) NÃO tem a rota `/version`; o P2 só vale para builds deste commit em diante (para `c92bf2d` valem `docker inspect` e `docker port`). A 18082 (API vigente) continua em pé e é quem atende o tráfego público. **Ponto de rollback A:** parar a API nova; nada mais mudou.
4. **Caddy etapa 4a — abrir a rota, upstream AINDA 18082:** `cutover.sh apply` com `CUR_PORT=18082 NEW_PORT=18082`, `EXPECTED_ACTIVE_SHA=f2236784…7ee4`, `EXPECTED_RENDERED_SHA=dae2a93f…63c0` (Caddyfile do blob sem sed); um `docker restart amparius-staging-https` (admin off; o contêiner serve hml e manager, queda de ~2 s). Sondas após 4a (API antiga ainda atende): `/healthz`, `/readyz`, manager 200; `GET /users` 401; `GET /users/{uuid}` **405** (antes 404: a borda abriu, a API antiga não tem o GET); `PUT`/`DELETE` em `users/{id}`, `recovery/*`, `/_dev/` 404. **Ponto de rollback B:** `cutover.sh rollback` (previous = `f2236784…7ee4`).
5. **Caddy etapa 4b — upstream passa a 18083 (único passo em que o tráfego vai para a API nova):** reconferir `ss -ltn` (18083 escutando a API nova) — o `apply` confirma, pelo `healthz`/`readyz` na porta, que quem escuta é **uma API Amparius pronta** (contrato HTTP), não que seja a build certa; a identidade da build se prova fora da guarda (`docker inspect -f '{{.Config.Image}} {{.Image}}'` contra o digest do `api.tar`, `docker port` = `8080/tcp -> 127.0.0.1:18083`) ou, com build deste commit em diante, definindo `EXPECTED_BUILD_COMMIT=<sha-curto>` (a guarda aborta com mensagem clara se `/version` não existir ou vier `unknown`, isto é, build sem `--build-arg BUILD_COMMIT`) —, `cutover.sh apply` com `CUR_PORT=18082 NEW_PORT=18083`, `EXPECTED_ACTIVE_SHA=dae2a93f…63c0` (estado após 4a), `EXPECTED_RENDERED_SHA=15488042…df59`; novo restart. O `apply` guarda o ativo anterior em `Caddyfile.previous`, então copie antes o original `f2236784…` para `Caddyfile.original` e, no rollback final, restaure este. Sondas após 4b (API nova atende): `/healthz`, `/readyz`, manager 200; `GET /users` 401; `GET /users/{uuid}` **401** (antes 405); `GET /users/{uuid}/groups` 401; `PUT`/`DELETE` em `users/{id}`, `recovery/*`, `/_dev/` 404; `POST /v1/auth/login` sem corpo 400. **Ponto de rollback C:** voltar a 4a (`previous` de 4b) ou ao original `f2236784…`, e parar a API nova.
6. **Web:** trocar `preview/app` como no deploy anterior (`app.previous` para rollback), publicando o web vigente **`1b426dc`** (entry `app-EWP5JXIB.js`; `3525462` era o alvo original do plano). Antes de qualquer deploy web: registrar o `sha256sum` do `web-cutover.sh` e guardar uma cópia dele no diretório do release (o script vive só na VPS e já teve correção local; versionamento no repositório adiado, cartão w9TVHbBA). Sondas: hashes públicos dos arquivos do web = manifesto; bundle `AccessAdmin` contém "Ver detalhes"; manager 200.

Se o Líder preferir um único restart, pular 4a e ir direto a 4b com `EXPECTED_ACTIVE_SHA=f2236784…7ee4`; perde-se o ponto de rollback B e a sonda 405.

## As 4 condições do parecer ops-caddy-align-hml-549e5c6

1. **Porta vigente:** lida no passo 1 (`docker ps`, `ss -ltn`); upstream ajustado à API que estiver servindo.
2. **Hash pós-corte:** o arquivo montado após o corte é comparado ao hash esperado (repo ou renderizado), registrado no manifesto.
3. **Rollback:** abaixo.
4. **ADR de porta estável:** rascunho em `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`.

## Rollback

Falha em qualquer sonda dispara automático: restaurar `Caddyfile.previous` no arquivo ativo, `docker restart amparius-staging-https`, parar a API nova, manter a antiga, restaurar `app.previous`, conferir `readyz` com retry. Manual: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/cutover.sh rollback`. Sem migração: nada a desfazer no banco. 

### Ensaio do rollback (BLOQUEANTE antes do `apply`)

Descrição: com o Caddyfile ativo ainda intacto, rodar `caddy validate` do `Caddyfile.previous` com a imagem pinada e `cutover.sh rollback` em modo de ensaio: restaurar `previous` sobre o ativo (conteúdo idêntico), `docker restart amparius-staging-https` e sondar hml e manager. Isso causa uma queda curta do edge que serve hml e manager; avisar antes.

Critério de aceite: após o restart, `hml /healthz` e `/readyz` 200, `manager` 200, `sha256sum` do ativo = `f2236784…7ee4` e tempo de queda registrado. Sem esse resultado registrado, o `apply` NÃO pode rodar. **Feito em 08/12/2026** (ver evidência abaixo).

## Evidência do ensaio real apply→rollback (VPS hml, 08/12/2026, API vigente, sem API nova)

Executado com `cutover.sh` (SHA-256 `71749574…62057`, do commit `0d6cdd7`), `CUR_PORT=NEW_PORT=18082`. `check` = "guardas OK"; `caddy validate` do `next` = "Valid configuration".

- Hashes do Caddyfile ativo: antes `f2236784…7ee4`; após apply `dae2a93f…63c0`; após rollback `f2236784…7ee4` (iguais ao de antes). Estado final da borda = original.
- Tempos até `/healthz` voltar a 200: apply **1,73 s**; rollback **1,75 s**.
- Sondas (healthz / readyz / manager / GET users / GET users/{id} / PUT / DELETE / recovery / _dev):
  - antes: 200 / 200 / 200 / 401 / **404** / 404 / 404 / 404 / 404
  - após apply: 200 / 200 / 200 / 401 / **405** / 404 / 404 / 404 / 404
  - após rollback: 200 / 200 / 200 / 401 / **404** / 404 / 404 / 404 / 404
- Não provado: o 401 de `GET users/{id}` (exige a API nova), o modo com troca para 18083 na VPS e queda sob carga real.

## Execução de 08/12/2026 — parada no 4b (guarda do script × plano)

Janela autorizada pelo Líder após parecer final do Analista. Executado até o 4a com
sucesso; **parada no 4b** e borda restaurada ao original `f2236784…7ee4`.

- Doc corrigido antes do corte (commit `f6b86f3`, push em `ops/caddy-align-hml`):
  alinhamento passa a dizer upstream 18082 (repositório continua 18082; o 4b
  renderiza 18083 só no ativo) e o passo 6 aponta o web `3525462`.
- Artefatos no release `detalhe-usuario-3525462`: `api.tar` (imagem
  `amparius-api:staging-c92bf2d`, `sha256:9a1fb64f…`, linux/amd64, 9.709.109 bytes,
  tar `95dec7e8…`), `web.tar` (`9b40e074…`, 645.120 bytes, entry `app-VZKYIBZQ.js`,
  `AccessAdmin-PKBTZAGF.js` com "Ver detalhes").
- C1: `18082` escutando, `18083` livre; ativo `f2236784…7ee4`; Goose 68.
- 3: API nova no ar em `127.0.0.1:18083` (`readyz` interno 200); antiga
  `api-live-b73b3ac` intocada em `18082`.
- 4a: `check` = guardas OK; `apply` com `CUR=NEW=18082`; ativo `dae2a93f…63c0`;
  `/healthz` voltou em **0,77 s**. Sondas: `GET users/{id}` **405**, `GET
  users/{id}/groups` 401, `PUT`/`DELETE`, `recovery`, `/_dev/` 404, manager 200.
- C3: `Caddyfile.original` = `f2236784…7ee4`.
- C2: **`cutover.sh check` saiu 2 — "porta nova 18083 ocupada"**. Não é divergência
  de estado: a guarda 1 herdada do passo 1 exigia que `NEW_PORT` estivesse livre,
  mas o plano (passo 5) manda subir a API nova em 18083 **antes** do `apply` do 4b.
  O teste `caddy-cutover-guards.test.mjs` fixava esse comportamento. Diagnóstico
  pedido pelo Líder, com a API nova no ar: `ss -ltnp` mostra `docker-proxy`
  publicando `8080` em `127.0.0.1:18083`, `docker port` = `8080/tcp -> 127.0.0.1:18083`,
  `/healthz` 200 `{"status":"ok"}` e `/readyz` ready com os quatro componentes — ou
  seja, a porta era da API nova, não de processo estranho.
- Parada no ponto: `cutover.sh rollback` restaurou `f2236784…7ee4` (`/healthz` em
  **0,75 s**); `amparius-staging-api-live-c92bf2d` parado (fica criado para a
  retomada); 18083 livre; sondas de volta a `GET users/{id}` **404**.
- Nada mais na VPS foi tocado: demais contêineres, redes, volumes e o web atual
  (b49c176) intactos; backups em `/opt/amparius-staging-backups/detalhe-usuario-3525462`
  com `sha256sum -c` OK.
- **Correção aplicada (autorizada pelo Líder após o diagnóstico):** a guarda 1 passou
  a aceitar `NEW_PORT` ocupada **somente** quando a porta prova ser a API nova pelo
  contrato HTTP (`/healthz` = `{"status":"ok"}` e `/readyz` ready com `postgres`,
  `redis`, `rabbitmq`, `object_storage`) — prova na própria porta, sem PID nem nome
  de contêiner; qualquer outro ocupante, hash divergente ou `readyz` não-pronto
  segue abortando sem reiniciar a borda. Sondagem por `HEALTH_CMD` (padrão
  `curl -fsS --max-time 5`) para permitir teste offline. Casos novos no
  `caddy-cutover-guards.test.mjs`: API nova na porta → segue; processo estranho →
  aborta; API que responde mas não está ready → aborta.

## Riscos

- Restart do Caddy derruba hml e manager por alguns segundos.
- Se a porta da API nova não for informada ao `sed`, o tráfego fica na API antiga (sem detalhe), não quebra o resto.
- O arquivo ativo foi editado à mão no passado; o corte o alinha ao repositório.
