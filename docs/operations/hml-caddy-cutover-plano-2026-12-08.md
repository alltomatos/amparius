# Plano de corte do Caddy em hml, junto com o detalhe de usuário (PREPARADO, NÃO EXECUTADO)

Estado: pacote para revisão do Analista. **Nada foi aplicado na VPS.** Só o Líder ordena o corte.

Branch `ops/caddy-align-hml`. Caddyfile versionado: SHA-256 `02c7b3e1b6e1b82afbabe921c9dd6ab0628dfed5f634510cf700e2dbfe67625c` (upstream `127.0.0.1:18082`).

## O que mudou no Caddyfile

- Upstream único `127.0.0.1:18082` (porta vigente da `api-live-b73b3ac`), no lugar de 18080 (16 ocorrências).
- `@rbac_admin`, ramo GET: `users(/uuid(/groups)?)?`. Abre só `GET /v1/identity/users/{id}`; PUT/PATCH/DELETE e demais métodos ficam como antes.
- Mantidos: `bootstrap/complete`, `payment-thresholds`, `reset-password`. `recovery/*` não entra (adiado; será configurado no portal SaaS).

## Evidência local

- `caddy validate` (`caddy:2-alpine`): `Valid configuration`.
- `node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs`: 24 testes, 0 falhas. Cobre rotas abertas, rotas que seguem fechadas (PUT/DELETE em `users/{id}`, `GET users/{id}/reset-password`, `auth/invite`, `recovery/*`, `/_dev/`, UUID inválido) e upstream único 18082.

## Porta da API nova

Cada publicação sobe uma API com porta própria. A nova (detalhe de usuário) usa a próxima livre; hoje 18080, 18081 e 18082 estão ocupadas, logo **18083** (conferir com `ss -ltn` no momento). O Caddyfile versionado fica em 18082; o corte renderiza a porta com `sed` e compara dois hashes:

- repo: `02c7b3e1…625c`
- renderizado com 18083: `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`

Se a porta mudar, recalcular o segundo hash antes do corte. ADR de porta estável: `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`.

## Ordem: API → Caddy → web

Diretório `/opt/amparius-staging-releases/detalhe-usuario-3525462/` com `Caddyfile.previous` (cópia do arquivo ativo `f2236784…7ee4`), `Caddyfile.next`, `web.tar`, `api.tar`, `cutover.sh`.

1. **Pré-checagens (BLOQUEANTE):** reconfirmar na VPS, na hora do corte, com `ss -ltn`, a porta vigente (18082 escutando, igual à do Caddyfile ativo) e a nova (18083 livre). Se divergir, PARAR sem tocar no Caddy e recalcular o hash renderizado. O `caddy-cutover.sh` (`deploy/staging/scripts/caddy-cutover.sh`, modos `check|apply|rollback`) aborta com saída 2 e sem reiniciar a borda se: 18083 ocupada, 18082 não escuta, hash do ativo ≠ `f2236784…7ee4` ou hash renderizado ≠ esperado (teste local: `web/control-plane/tests/caddy-cutover-guards.test.mjs`). Demais itens: `sha256sum` do Caddyfile ativo = `f2236784…7ee4`; `readyz` 200; Goose = 68 (sem migração nesta fatia); backup dos dois bancos com `sha256sum -c`; `caddy validate` de `previous` e `next` com a imagem pinada.
2. **Sondas antes:** `/healthz`, `/readyz` 200; `GET /v1/identity/users` 401; `GET /v1/identity/users/{uuid}` **404** (ainda fechado); `/_dev/` 404; `POST /v1/auth/login` sem corpo 400.
3. **API:** carregar `api.tar`, subir `amparius-staging-api-live-3525462` em `127.0.0.1:18083`, `readyz` interno 200. A API antiga continua em pé.
4. **Caddy:** renderizar a porta, gravar em `prep-9ecde70…/Caddyfile`, conferir o hash renderizado, `docker restart amparius-staging-https` (admin off: não há reload). O mesmo contêiner serve o manager, que fica fora do ar por alguns segundos. Sondar com retry depois do HTTPS (lição do corte da fatia 3).
5. **Web:** trocar `preview/app` como no `web-b49c176` (`app.previous` para rollback).
6. **Sondas depois:** `/healthz`, `/readyz` 200; `GET /users` 401; `GET /users/{uuid}` **401** (antes 404); `GET /users/{uuid}/groups` 401; `/_dev/` 404; `POST /v1/auth/invite` 404; `POST` em `recovery/request` 404; login 400; manager 200; hashes públicos dos arquivos do web = manifesto; bundle `AccessAdmin` contém "Ver detalhes".

## As 4 condições do parecer ops-caddy-align-hml-549e5c6

1. **Porta vigente:** lida no passo 1 (`docker ps`, `ss -ltn`); upstream ajustado à API que estiver servindo.
2. **Hash pós-corte:** o arquivo montado após o corte é comparado ao hash esperado (repo ou renderizado), registrado no manifesto.
3. **Rollback:** abaixo.
4. **ADR de porta estável:** rascunho em `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`.

## Rollback

Falha em qualquer sonda dispara automático: restaurar `Caddyfile.previous` no arquivo ativo, `docker restart amparius-staging-https`, parar a API nova, manter a antiga, restaurar `app.previous`, conferir `readyz` com retry. Manual: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/cutover.sh rollback`. Sem migração: nada a desfazer no banco. 

### Ensaio do rollback (BLOQUEANTE antes do `apply`)

Descrição: com o Caddyfile ativo ainda intacto, rodar `caddy validate` do `Caddyfile.previous` com a imagem pinada e `cutover.sh rollback` em modo de ensaio: restaurar `previous` sobre o ativo (conteúdo idêntico), `docker restart amparius-staging-https` e sondar hml e manager. Isso causa uma queda curta do edge que serve hml e manager; avisar antes.

Critério de aceite: após o restart, `hml /healthz` e `/readyz` 200, `manager` 200, `sha256sum` do ativo = `f2236784…7ee4` e tempo de queda registrado. Sem esse resultado registrado, o `apply` NÃO pode rodar. Ainda NÃO ensaiado (nada executado na VPS).

## Riscos

- Restart do Caddy derruba hml e manager por alguns segundos.
- Se a porta da API nova não for informada ao `sed`, o tráfego fica na API antiga (sem detalhe), não quebra o resto.
- O arquivo ativo foi editado à mão no passado; o corte o alinha ao repositório.
