# Publicação do Caixa no client web em homologação

Em 01/12/2026, somente em `hml.amparius.com`. O commit `bfb2e00` da branch
`ops/hml-caixa-cde5202` reúne a base `01ce119`, o client `cde5202` e 39
linhas novas no Caddyfile para o FIN-02A.

## Build e publicação

Execute `npm ci`, `npm test` e `npm run build` em `web/staging/app`.
O empacotamento usa `deploy/staging/prepare-preview.sh`. A prévia é
`preview-bfb2e00` e o Caddyfile publicado fica em
`/etc/amparius-staging/Caddyfile.bfb2e00`.

| Artefato | Medido / teto (KB decimais, gzip) |
| --- | --- |
| app (JS) | 27,2 / 30 |
| home-app (JS) | 35,0 / 40 |
| financeiro (JS) | 71,4 / 90 |
| CSS | 8,1 / 11 |

A validação do deploy registrou 40 testes Node, 98 Vitest e 107 de
`web/staging`. A raiz responde 200 e publica `app-EGFRR7JX.js` e
`app-81628d1b38df.css`. O bundle anterior era `app-ZJTIGQP7.js`.
`/app` redireciona com 308 para `/`. A CSP do client usa
`style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='`
para autorizar o estilo do Radix Select, sem `unsafe-inline`.

## Rotas e verificação

| Método | Caminho sob `/v1/finance` | Sem token |
| --- | --- | --- |
| POST | `/cash-sessions` | 401 |
| POST | `/cash-movements` | 401 |
| POST | `/cash-sessions/{uuid}/close` | 401 |
| GET | `/cash-sessions/{uuid}` | 401 |
| GET | `/cash-sessions/{uuid}/movements` | 401 |
| GET | `/cash-sessions/{uuid}/reconciliation` | 401 |

O Caddy aceita métodos e caminhos exatos, valida o formato UUID por
expressão regular, limita o corpo dos POSTs a 4 KB e aplica
`Cache-Control: no-store` às respostas encaminhadas. A listagem de
sessões por GET continua disponível.

Na verificação pública do Analista, corpo de 5 KB retornou 413.
Pagamentos, POST em títulos, `/_dev`, UUID inválido, PUT/DELETE nas
rotas de caixa e o caminho com `//v1` retornaram 404.

```sh
curl -sSI https://hml.amparius.com/app
curl -sSI https://hml.amparius.com/
curl -sS https://hml.amparius.com/ | grep -E 'app-EGFRR7JX.js|app-81628d1b38df.css'
curl -sS -D - -o /dev/null https://hml.amparius.com/v1/finance/cash-sessions
```

Foram abertas seis rotas novas. O client usa cinco, pois o detalhe já
entrega a conciliação. Fica pendente remover `/reconciliation` de
`@cash_read` ou documentar por que a rota deve permanecer publicada.

## Rollback

Na VPS de homologação, restaure a borda anterior:

```sh
docker stop amparius-staging-https
docker rm amparius-staging-https
docker rename amparius-staging-https-pre-bfb2e00 amparius-staging-https
docker start amparius-staging-https
```

Repita as verificações públicas contra a versão restaurada. A carga
fictícia é independente da borda. O demo-seed `b6644df` já foi aplicado
em homologação com 30 títulos e uma sessão fechada com diferença de
−R$ 19,50. O rollback da carga está em `/root/amparius-seed-rollback.sh`.

## §7.2 API `4dbfccc` e migração 0074 (11/12/2026)

Publicação da #261-A2 em hml. Escopo financeiro por CNPJ nas rotas de Caixa,
RLS de ponto/lote apenas por tenant (migração 0074). O web não mudou.

### Inventário antes da publicação (somente leitura)

`scripts/finance/inventory_cash_payment_incoherence.sql`, rodado como `amparius`
(superusuário com BYPASSRLS, como o próprio script exige):

| Categoria | Pagamentos | Sessões | Lotes |
| --- | --- | --- | --- |
| `empresa_divergente` | 0 | 0 | 0 |
| `titulo_legado_sem_empresa` | 0 | 0 | 0 |

Conferência de sanidade: 79 pagamentos (79 com parcela/título, 5 com sessão,
0 com conta bancária, 4 sessões distintas), 77 títulos (0 sem empresa),
19 sessões e 1 lote `draft`. Nenhum vínculo cruzado entre empresa do título e
sessão/conta.

**Achado registrado:** ponto de caixa legado sem CNPJ
`01a246fa-7593-7f58-aec8-672353ef21d9` (tenant `01a22c81…`, código `legacy`,
`Caixa legado`, `active`), criado pela migração 0062 para sessões históricas
sem empresa determinável (ADR 0058 §6.2). Tem 1 sessão, fechada em 29/11,
0 pagamentos e 0 itens de lote. O código novo só o libera no escopo global e
recusa abrir sessão nova nele (`ErrCashPointCompanyRequired`); a policy antiga
o mostrava a qualquer empresa ativa. Nenhuma ação sobre os dados.

### Sequência usada

O binário antigo não pode atender sobre a 0074: no ensaio, a API `30485f4`
sobre a 74 enxergou ponto de empresa fora do escopo (prova com fixture em cópia
descartável, removida ao final). Por isso o tráfego saiu antes da migração.

1. `docker stop amparius-staging-api-live-30485f4` (contêiner preservado, sem
   remoção). Início da janela: `12:47:28Z`.
2. Backup: `pg_dump -Fc` de `amparius` em
   `/opt/amparius-staging-backups/pre-0074-4dbfccc-20261211T124728Z.dump`
   (820.150 B, sha256 `a76e2b0c…`).
3. `goose -dir pub-261a2-4dbfccc/migrations up-to 74` como `amparius`
   (0074 em 30,39 ms; goose 74).
4. API nova `amparius-staging-api-live-4dbfccc` na `127.0.0.1:18088`,
   imagem `amparius-api:staging-4dbfccc`
   (`sha256:2680fb2c…`, linux/amd64, usuário `amparius`).
5. Corte do Caddy com `caddy-cutover.sh apply`. O script exige a porta vigente
   escutando; como o antigo já estava parado, usei o modo de mesma porta com
   o Caddyfile pré-renderizado para 18088 (`Caddyfile.src.18088`) e
   `CUR_PORT=NEW_PORT=18088`. Hash ativo `ebfca2a8…`, renderizado
   `dc40dea2…`; 16 `reverse_proxy` para 18088, 0 para 18087.
   Corte: `12:47:52Z`. **Janela total: 24 s.**

### Verificação pós-corte

- `/version` interno (18088) = `4dbfccc`; não é rota pública na borda.
- `/healthz` e `/readyz` = 200, com postgres, redis, rabbitmq e object storage ok.
- goose = 74; `amparius_app` continua `rolsuper=f` e `rolbypassrls=f`.
- `/v1/finance/cash-sessions`, `/cash-points` e `/cash-batches` = 401 sem token.
- `/v1/help/index` = 200, `indexVersion` 22 (32 páginas) — o 21 esperado era
  valor antigo; `docs/userguide/index-version.txt` na `main` já é 22.
- Web servindo `app-Z2HJCIUJ.js` (200) e CSS `app-7e6cdd90b18b.css`.
- `manager.amparius.com` = 200; `/_dev/` = 404.
- Login com usuário restrito de teste = 200, com `accessToken` e
  `/v1/help/index` autenticado 200.

### Rollback (preparado antes do corte)

Ordem: Caddy de volta, depois religar o antigo, só então reverter o schema.
Script e caminhos em
`/opt/amparius-staging-releases/pub-261a2-4dbfccc/ROLLBACK.txt`.

```sh
PREVIOUS=/opt/amparius-staging-releases/pub-261a2-4dbfccc/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
docker start amparius-staging-api-live-30485f4
# excepcional e forward-only na prática:
set -a; . /opt/amparius-staging/deploy/staging/.env; set +a
GOOSE_DRIVER=postgres GOOSE_DBSTRING="host=127.0.0.1 port=15432 user=$POSTGRES_ADMIN_USER password=$POSTGRES_ADMIN_PASSWORD dbname=amparius sslmode=disable" \
  /opt/amparius-staging-releases/tools/goose -dir /opt/amparius-staging-releases/pub-261a2-4dbfccc/migrations down-to 73
```

O ensaio da 0074 em cópia descartável provou `up`/`down` neutros nos dados
(checksums de 8 tabelas iguais) e a barreira de empresa de volta na 73.
Não apagar o contêiner `30485f4` nem a imagem.

## §7.3 API `26d8d8a` e web `H47SB7TR` — aba Contas a pagar (11/12/2026)

Publicação da #262 (FIN-UI-03). Web ganha a aba Contas a pagar com ajuda
contextual; a API leva o catálogo regenerado (índice 23 → 24, 33 páginas).
**Sem migração, sem inventário de dados e sem mudança de Caddy por rota.**

### Artefatos

- `main` = `26d8d8a` (PR #303, merge de `0cc7365`).
- Imagem `amparius-api:staging-26d8d8a`, id `sha256:6633ebc3…`, linux/amd64,
  9.772.104 B, usuário `amparius`; tar sha256 `ca85705f…`.
  `docker build --check`: sem avisos.
- Catálogo conferido **dentro da imagem**, antes do corte: `indexVersion=24`,
  33 páginas, `pt-BR`, incluindo `erp-financeiro-contas-a-pagar`.
- Pacote web sha256 `d6248d7d…`, entry `app-H47SB7TR.js`, CSS
  `app-c4e1c117b4d2.css`, gate de bundle OK (app 29,9/30,0; financeiro
  89,3/90,0; home 40,8/41,0 KB gzip).

### Sequência usada

1. API primeiro, porque o web novo referencia helpId do catálogo 24.
   Contêiner `amparius-staging-api-live-26d8d8a` na `127.0.0.1:18089`;
   `amparius-staging-api-live-4dbfccc` (18088) **preservado e no ar**.
2. Corte do Caddy `18088` → `18089` pelo `caddy-cutover.sh apply`
   (ativo `dc40dea2…`, renderizado `474062d7…`, `EXPECTED_BUILD_COMMIT=26d8d8a`).
   16 `reverse_proxy` para 18089, 0 para 18088. Sem janela de 502: o antigo
   continuou atendendo até a troca.
3. Web pelo `web-cutover.sh` (input `web.tar`, 557 arquivos públicos
   conferidos). `app.previous` guarda o bundle `Z2HJCIUJ`; `web.tar` anterior
   preservado com timestamp.
4. Estado anterior do índice: `717a244d…` (`app-Z2HJCIUJ.js`); depois
   `a10d40e1…` (`app-H47SB7TR.js`).

### Verificação pós-publicação

- `/healthz` e `/readyz` = 200; `/version` interno (18089) = `26d8d8a`.
- `/v1/help/index` autenticado = 200, `indexVersion=24`, 33 páginas.
- `GET /v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR` = 200 (8 seções).
- `GET /v1/help/administracao-acessos-rbac` = 200 (8 seções).
- Web servindo `app-H47SB7TR.js` (200) e `financeiro-HZLVKGJT.js` com o texto
  "Contas a pagar".
- `manager.amparius.com` = 200; `/_dev/` = 404.
- `/v1/finance/cash-sessions`, `/cash-points` e `/cash-batches` = 401 sem token.
- Login com usuário restrito de teste = 200 com `accessToken`.

### Rollback (nada executado)

Script e caminhos em `/opt/amparius-staging-releases/pub-262-26d8d8a/ROLLBACK.txt`.
Ordem: web de volta primeiro (o web novo depende do catálogo 24), depois a API.

```sh
# web: volta ao Z2HJCIUJ
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: volta o Caddy para a 18088 (4dbfccc preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-262-26d8d8a/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
```

Sem banco, sem migração. Não apagar `4dbfccc`, `26d8d8a` nem imagens.

## §7.4 API `5183a6c`, web `EMPVCM52` e 0075 — criação de contas a pagar (11/12/2026)

Publicação da #264 (FIN-UI-05): formulário de nova conta a pagar, consulta de
duplicata e criação idempotente. Backend + tela + allowlist do Caddy + índice
0075. Sem alteração de dados existentes.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Backend | `feat/264-payables-create-backend` @ `a5faae9` | #305 | `eddc542` |
| Tela | `feat/264-payables-create-ui` @ `a567c58` | #306 | `e01077b` |
| Caddy | `ops/264-caddy-duplicates` @ `6369a33` | #307 | `5183a6c` |

`main` antes: `f707e21`. Depois: `5183a6c`.

### Migração 0075

- Backup: `/opt/amparius-staging-backups/pre-0075-5183a6c-20261211T220906Z.dump`
  (825.579 B, sha256 `76dbf277…`).
- `goose up-to 75`: 0075 em 44,15 ms; goose 75; índice
  `finance.title_tenant_party_due_direction_idx` presente.
- Só índice parcial aditivo; o binário anterior (`26d8d8a`) seguiu respondendo
  na 18089 durante a janela. `amparius_app` continua `rolsuper=f`,
  `rolbypassrls=f`.

### Artefatos e publicação

- Imagem `amparius-api:staging-5183a6c`, id `sha256:6dc393e6…`, linux/amd64,
  9.780.442 B, usuário `amparius`; tar `587dab36…`; `docker build --check`
  sem avisos. Catálogo conferido **dentro da imagem**: índice 24, 33 páginas.
- API `amparius-staging-api-live-5183a6c` na `127.0.0.1:18090`;
  `amparius-staging-api-live-26d8d8a` (18089) preservado e no ar.
- **Caddy:** o primeiro corte usou a cópia do Caddyfile ativo, que ainda não
  tinha a rota do PR #307. Corrigido no mesmo dia com um segundo
  `caddy-cutover.sh apply` no modo de mesma porta (18090), editando **só** a
  linha de `path` do `@finance_list` sobre o ativo (o ativo está em CRLF; o
  arquivo do repo em LF, e o `sed` de porta mudaria todas as linhas). Borda
  ativa conferida igual à `main` normalizada (só a porta 18090 difere).
- Web: tar `1442efbf…`, entry `app-EMPVCM52.js`, chunks
  `financeiro-ZNR3VD35.js` e `PayableCreate-4WRJHAIH.js`; 571 arquivos
  públicos conferidos; `app.previous` guarda `H47SB7TR`.

### Verificação (pela borda, com login)

```text
login = 200 com accessToken
/v1/finance/titles/duplicates sem token = 401 ; com token = 200
POST /v1/finance/titles sem Idempotency-Key = 400 "Idempotency-Key inválida"
POST com chave = 201 id 01a26732-183e-73c7-84e5-6ef11f110213
replay mesma chave/corpo = 201, mesmo id
mesma chave, corpo divergente = 409 IDEMPOTENCY_CONFLICT
duplicates depois = 200 {"count":1,"truncated":false}
/v1/help/index = 200, indexVersion 24, 33 páginas
/version interno (18090) = {"commit":"5183a6c"}
/healthz, /readyz = 200 ; manager = 200 ; /_dev/ = 404
/v1/finance/cash-sessions = 401
goose = 75 ; amparius_app | f | f
```

### Dados de teste criados (permitido, não apagar)

Tenant `01a2619b-1bf7…` (T), empresa ativa `01a2619e-075d…`:
contrapartes `01a26731-74ff…` e `01a26732-1753…` (QA 264 Fornecedor FICTICIO)
e título `01a26732-183e…` (R$ 123,45, venc. 22/12/2026, chave
`qa-264-1797027665`). Registrado em `D:/dados_hml_amparius.txt`. Nenhum dado
existente foi alterado.

### Rollback

Script e caminhos em `/opt/amparius-staging-releases/pub-264-5183a6c/ROLLBACK.txt`.

```sh
# web: volta ao H47SB7TR
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta para a 18089 (26d8d8a preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-264-5183a6c/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
# banco só se necessário (0075 é índice aditivo e o binário antigo funciona nela)
# goose -dir pub-264-5183a6c/migrations down-to 74
```

Não apagar contêineres nem imagens. O rollback do Caddy para a 18089 também
remove a rota `titles/duplicates` da borda, coerente com o binário anterior.

## §7.5 API `ad3b4c6` e web `4O74I3OG` — tela e guia v3 de Nova conta (11/12/2026)

Publicacao do conjunto liberado pelo Analista (`ff03cb3` + `bf1d3c6`): correcoes
da tela de contas a pagar, testes, guia v3 e `indexVersion` 25. Sem migracao e
sem alteracao de dados existentes.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Tela e testes | `feat/264-payables-create-fixes` @ `ff03cb3` (com `b7953e4`) | #308 | `b2461ae` |
| Guia v3 | `feat/264-docs-nova-conta` @ `bf1d3c6` | #309 | `ad3b4c6` |

`main` antes: `5183a6c`. Depois: `ad3b4c6`. O commit local `4564940` (§7.4) entrou
na main junto com o PR #308, por ser ancestral de `ff03cb3`. A CI do GitHub nao foi
usada como gate (decisao de 06/12).

### Artefatos

- Imagem `amparius-api:staging-ad3b4c6`, id
  `sha256:21e50ca15e696b4631e75640a8cc3409b0c7432f9e64fd8fb9845f36b06eb780`,
  linux/amd64, 9.782.735 B, usuario `amparius`; tar 9.799.680 B, sha256
  `163e9cec…`; `docker build --check` sem avisos. Catalogo conferido **dentro da
  imagem**: indice 25, 33 paginas, `erp-financeiro-contas-a-pagar` com a secao
  "Nova conta: campos do formulario" (7 ocorrencias de "Nova conta").
- API `amparius-staging-api-live-ad3b4c6` na `127.0.0.1:18091`; `5183a6c` (18090)
  preservado e no ar.
- Borda: ativo `…/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`
  (sha256 `972e92cf…`), identico a `main@ad3b4c6` normalizada em LF e porta;
  proximo `4de0e6b4…`, so a porta muda (16 ocorrencias 18090 para 18091).
  `caddy validate` OK no ativo e no proximo; corte com `caddy-cutover.sh apply`
  (`EXPECTED_BUILD_COMMIT=ad3b4c6`); `Caddyfile.previous` guardado com o hash do
  ativo.
- Web: tar 766.464 B, sha256 `1922d835…`; entry `app-4O74I3OG.js`, CSS
  `app-4160fc3b90b4.css`, `financeiro-*` e `PayableCreate-WZCYWS27.js` novos; 612
  arquivos publicos conferidos pelo `web-cutover.sh`; `app.previous` guarda
  `app-EMPVCM52.js`. CSP inalterada (mesmo hash do Radix Select).

### Verificacao (pela borda, com login)

```text
healthz=200 readyz=200 version(18091)={"commit":"ad3b4c6"}
login=200
/v1/help/index = 200, indexVersion 25, 33 paginas
GET /v1/help/erp-financeiro-contas-a-pagar = 200, 20.037 B, "Nova conta" x7, secao x1
titles/duplicates sem token = 401 ; com token = 200
POST /v1/finance/titles sem Idempotency-Key = 400 VALIDATION_ERROR
POST com chave = 201 id 01a26786-4bcc-7b62-bbe5-2e976d17ed62
replay mesma chave/corpo = 201, mesmo id
mesma chave, corpo divergente = 409 IDEMPOTENCY_CONFLICT
goose = 75 ; amparius_app | super=false | bypassrls=false
web / = 200 app-4O74I3OG.js ; /login.html = 200 ; manager = 200
/_dev/ = 404 ; /v1/context = 404 ; /painel/ = 404 ; /app = 308 ; cash-sessions = 401
```

Janela: 11/12/2026, 20:47 a 20:54 em America/Fortaleza (23:47 a 23:54 UTC).
Reinicio do Caddy de cerca de 3 s; web trocado de forma atomica.

### Dados de teste criados (permitido, nao apagar)

Titulo `01a26786-4bcc-7b62-bbe5-2e976d17ed62` (R$ 43,21, venc. 29/12/2026,
company `01a2619e-075d-77ef-bbf1-bceee47ac300`, chave `qa-264b-1797033183`),
registrado em `D:/dados_hml_amparius.txt`. Nenhum dado existente foi alterado.

### Rollback (nada executado)

```sh
# web: volta ao EMPVCM52
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta a 18090 (5183a6c preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-264b-ad3b4c6/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
# banco: nao ha migracao nesta publicacao
```

Nao apagar conteineres nem imagens.

## Pendências

- Ronaldo valida no navegador, com sessão autenticada, a abertura, a
  movimentação e o fechamento. A publicação ainda carece dessa evidência.
- Rotacionar a senha inicial do proprietário de homologação.
- Definir no backend a regra de que quem abre opera o caixa e
  disponibilizar o nome do operador.

[Publicação inicial](hml-app-publicacao.md) ·
[ADR 0052](../adr/0052-shadcn-tailwind-preact-compat.md) ·
[Guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md)
