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

## §7.6 API `fd8ebb6` e web `DPAZSATB` - nomes nas aprovacoes e tela (12/12/2026)

Publicacao do conjunto liberado pelo Analista (parecer
`docs/qa/approvals-ui-88f895f-parecer.md`): nomes de solicitante/decisor nas
aprovacoes, tela com acoes desabilitadas e retorno de foco, e documento de
design. Sem migracao (schema segue 75) e sem mudanca de Caddy na borda alem da
porta da API.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Backend (nomes) | `feat/approvals-requested-by-name` @ `cf363ee` (com `5378574`) | #310 | `0c1b057` |
| Tela e teste de foco | `feat/approvals-ui` @ `c2f0e98` (com `16a471d`) | #311 | `72a0d83` |
| Doc de design | `feat/approvals-docs` @ `88f895f` (com `f9fc061`) | #312 | `fd8ebb6` |

`main` antes: `15ee239`. Depois: `fd8ebb6`. A CI do GitHub nao foi usada como
gate (decisao de 06/12).

### Artefatos

- Imagem `amparius-api:staging-fd8ebb6`, id
  `sha256:cc7b55ecb469dd3a4d7ae689c29df28ca2dc9fed008e449f2eefb8a9823ca090`,
  linux/amd64, 9.784.477 B, usuario `amparius`; tar 9.801.216 B, sha256
  `456f8b4e3cacfd500bfdb6756d91143ecfc2df4deca5accc97385601cbf8fac6`;
  `docker build --check` sem avisos. Catalogo conferido **dentro da imagem**:
  indice **25**, **33 paginas**.
- API `amparius-staging-api-live-fd8ebb6` na `127.0.0.1:18092`; `ad3b4c6`
  (18091) preservado e no ar. `api.env` copiado do diretorio da publicacao
  anterior (`pub-264b-ad3b4c6`), mesmas chaves.
- Borda: ativo
  `./prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile` com sha256
  `bde64bfb55e45027accd87ebc4d57e5b54789b11e398fd9102bf3f2d64fa6271`
  (16 ocorrencias 18092), **identico a `main@fd8ebb6` normalizada em LF e
  porta**; anterior com sha256 `4de0e6b4.` guardado em `Caddyfile.previous`.
  `caddy validate` OK no ativo e no proximo; corte com `caddy-cutover.sh apply`
  (`EXPECTED_BUILD_COMMIT=fd8ebb6`).
- Web: build com gate **OK** (app 29,9/30,0 KB; financeiro 89,8/90,0 KB; CSS
  9,0/11,0 KB; CSP Select `sha256-441zG27rExd4...`). tar 765.952 B, sha256
  `d974104b2d434dfd82cad31abc1230fc4acaf8e305fe1b1f8dd392a5c56b7bb6`; entry
  `app-DPAZSATB.js`, CSS `app-83a41ace6a7f.css`; 14 chunks `financeiro-*`
  novos; 616 arquivos publicos conferidos pelo `web-cutover.sh`;
  `app.previous` (em `detalhe-usuario-3525462`) guarda `app-4O74I3OG.js`.

### Verificacao (pela borda, com login)

```text
healthz=200 readyz=200 (object_storage, postgres, rabbitmq, redis)
version(18092)={"commit":"fd8ebb6"}
login=200 (owner e aprovador de teste)
GET /v1/finance/approvals (token) = 200; item:
  requested_by=01a22c81-128b-... requested_by_name="Ronaldo Davi"
  decided_by_name="Aprovador Homolog 0612" status=approved
POST /v1/finance/approvals/{id}/decision = 200 com decided_by_name="Aprovador Homolog 0612"
cache de nomes: 14 aprovados na lista, todos com name resolvido
GET  /v1/finance/titles/duplicates sem token = 401
POST /v1/finance/titles/duplicates sem token = 404 (borda so libera GET nesse caminho)
GET  /v1/finance/cash-sessions sem token = 401
GET  /v1/finance/approvals sem token = 401
/v1/help/index (token) = 200, indexVersion 25, 33 paginas
/v1/help/erp-financeiro-contas-a-pagar = 200, 20.037 B, "Nova conta" x7
goose = 75 ; amparius_app | super=f | bypassrls=f
web / = 200 app-DPAZSATB.js ; /dist/app-DPAZSATB.js = 200 ; /login.html = 200
manager = 200 ; /_dev/ = 404 ; /v1/context = 404 ; /painel/ = 404
```

Janela: 12/12/2026, 01:57 a 02:05 em UTC (11/12/2026, 22:57 a 23:05 em
America/Fortaleza). Reinicio do Caddy de cerca de 3 s; web trocado de forma
atomica.

### Dados de teste criados (permitido, nao apagar)

Fluxo de aprovacao de caixa pelo fluxo online, ponto
`01a24734-5d97-7594-805b-d13a7a595af1`, sessao `open` com diferenca de caixa,
decidida pelo aprovador de teste e reaberta-fechada com `approval_id`:

- sessao `01a267fc-5b6e-7e05-8065-eb0731d00a06`, pedido
  `01a267fc-7b57-7b6f-885f-a5c1c05927d7` (cash_close, 10000/0/-10000),
  decidido `approved`; sessao fechada.
- sessao `01a267fd-f67d-75d4-aeaf-4e44eacf3c71`, pedido
  `01a267fd-f88c-7785-9166-9cee0a6e5bc3` (cash_close, 5000/0/-5000),
  decidido `approved`; sessao fechada.

Registrado em `D:/dados_hml_amparius.txt`. Nenhum titulo, sessao ou usuario
existente foi alterado.

### Rollback (nada executado)

```sh
# 1) web: volta ao 4O74I3OG
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# 2) Caddy de volta a 18091 (ad3b4c6 preservada)
PREVIOUS=/opt/amparius-staging-releases/pub-approvals-fd8ebb6/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
# 3) API: o Caddy volta a 18091; o container fd8ebb6 (18092) pode ficar parado
#    no lugar, sem remover imagem nem container de outra publicacao.
# banco: nao ha migracao nesta publicacao
```

Nao apagar conteineres nem imagens. O rollback nao toca em banco.

## §7.7 API `4b23fcd` e web `GPMKVVOD` — guia e ajuda de Aprovações (12/12/2026)

Publicação da fatia de documentação de Aprovações: guia
`erp-financeiro-aprovacoes` v2, ajuda contextual da aba, contrato
`finance-approvals-v1`, `help-coverage.json` e catálogo de ajuda no índice 27
(34 páginas). **Sem migração** (schema segue 75) e **sem mudança de rota no
Caddy** — só a porta da API.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Guia e ajuda | `feat/approvals-userguide` @ `4581194` (com `243a5a8`) | #313 | `4b23fcd` |

`main` antes: `fd8ebb6`. Depois: `4b23fcd`. A CI do GitHub não foi usada como
gate (decisão de 06/12). O commit local `96d5fe7` (§7.6, runbook sem push)
ficou **fora** deste PR: o PR partiu de `fd8ebb6`; o commit foi preservado na
branch local `ops/preserva-runbook-96d5fe7` e reaplicado sobre a nova `main`
como `d8922fb` antes deste §7.7.

### Artefatos

- Imagem `amparius-api:staging-4b23fcd`, id
  `sha256:88383fcfb894c01bfe7ff902077aacf89a5080fc582b7c0e3c41258607dddb33`,
  linux/amd64, 9.788.092 B, usuário `amparius`; tar 9.804.800 B, sha256
  `e4892fd73d66d34401aec28db9fe0d1fa164756b77e40b78689227aab7f21ce1`;
  `docker build --check` sem avisos.
- Catálogo conferido **dentro da imagem**: `indexVersion=27`, 34 páginas (34
  `helpId` únicos), `screens["erp.finance.approvals"] = ["erp-financeiro-aprovacoes"]`,
  página `Aprovações: fila, detalhe e decisão` **v2** com 8 seções.
- API `amparius-staging-api-live-4b23fcd` na `127.0.0.1:18093` (rede
  `staging_default`, `api.env` copiado de `pub-approvals-fd8ebb6`);
  `amparius-staging-api-live-fd8ebb6` (18092) **preservada e no ar**.
- Borda: ativo `…/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`
  (sha256 `bde64bfb…`) idêntico a `main@4b23fcd` normalizado em LF e porta
  (o blob do repo mantém 18082); próximo `b723a56b…` (só a porta, 16
  `reverse_proxy` para 18093); `caddy validate` OK; corte
  `03:03:23Z → 03:03:24Z`; `Caddyfile.previous` guarda `bde64bfb…`.
- Web: `help:check` `HELP_OK: 34 páginas, índice 4369 bytes gzip`; gate de
  bundle OK (app 29,9/30,0; financeiro 89,8/90,0; ajuda 4,0/6,0; CSS
  9,0/11,0 KB; CSP Select `sha256-441zG27rExd4…`); entry `app-GPMKVVOD.js`,
  CSS `app-83a41ace6a7f.css`, catálogo `dist/help-75b85ef9c4c4/` (34 arquivos);
  tar 783.360 B, sha256
  `ebe6281f189f28a1b31a5d54a86d57a4918aff58ef7868d6f2ab66064c44a5f9`; 652
  arquivos públicos conferidos pelo `web-cutover.sh`; `app.previous.1797044626`
  guarda `app-DPAZSATB.js`; índice `bb53bcb6…` → `bb43b5e3…`.

### Verificação (pela borda, com login)

```text
healthz=200 readyz=200 ; /version interno (18093)={"commit":"4b23fcd"}
login=200 com accessToken
/v1/help/index = 200, indexVersion 27, 34 páginas, screens erp.finance.approvals
GET /v1/help/erp-financeiro-aprovacoes?locale=pt-BR = 200, version 2, 8 seções, 15.874 B
GET /v1/help?screen_id=erp.finance.approvals na porta interna (18093) = 200, helpId correto
GET /v1/help?screen_id=... pela borda = 404 (matcher `path /v1/help/*` não cobre
  `/v1/help` sem subcaminho; comportamento anterior, não introduzido nesta publicação)
web / = 200, app-GPMKVVOD.js e app-83a41ace6a7f.css
GET /dist/help-75b85ef9c4c4/erp-financeiro-aprovacoes.pt-BR.json = 200 (15.874 B)
/login.html = 200 ; manager = 200 ; /_dev/ = 404 ; /v1/context = 404 ; /app = 308
/v1/finance/cash-sessions = 401 ; /v1/finance/approvals = 401
goose = 75 ; amparius_app | rolsuper=false | rolbypassrls=false
```

Janela: 12/12/2026, 00:03 a 00:04 em America/Fortaleza (03:03 a 03:04 UTC).
Reinício do Caddy de cerca de 1 s; web trocado de forma atômica.

### Rollback (nada executado)

```sh
# web: volta ao DPAZSATB
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta a 18092 (fd8ebb6 preservada e no ar)
PREVIOUS=/opt/amparius-staging-releases/pub-approvals-docs-4b23fcd/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
# banco: sem migração nesta publicação
```

Rolar web e API juntos evita web novo (`GPMKVVOD`, catálogo 75b85ef9c4c4)
contra o catálogo 25 da API anterior. Não apagar contêineres nem imagens.

## §7.8 API `9843811` e web `JOPHWISG` — ajuda contextual do Financeiro e guias v3/v5 (12/12/2026)

Corte "ajuda contextual do Financeiro + guias v3/v5". Sem migração (schema 75)
e sem mudança de regras do Caddy; só a porta do upstream muda.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Ajuda contextual | `fix/finance-contextual-help` @ `1951815` | #314 | `d0bd7f8` |
| Guias v3/v5 | `feat/finance-help-userguide` @ `062d680` | #315 | `9843811` |

`main` antes: `f6f45a5`. Depois: `9843811`. O PR #314 levou só 5 arquivos de
web; o #315, só os 3 de `docs/userguide` (Aprovações, Contas a pagar e
`index-version.txt`).

### Imagem e catálogo

- Imagem `amparius-api:staging-9843811`, id `sha256:56bc8dee…`, linux/amd64,
  9.788.361 B, usuário `amparius`; tar sha256 `279ac012…`; `docker build
  --check` sem avisos.
- Conferido **dentro da imagem**, antes do corte: `indexVersion=29`,
  34 páginas; `erp-financeiro-aprovacoes` v3 (8 seções) e
  `erp-financeiro-contas-a-pagar` v5 (8 seções).
- API `amparius-staging-api-live-9843811` na `127.0.0.1:18094`;
  `amparius-staging-api-live-4b23fcd` (18093) preservado e no ar.
- Caddy: corte `18093` → `18094` pelo `caddy-cutover.sh apply`; ativo
  `91ce5bb4…` (16 upstreams para 18094, 0 para 18093), anterior `b723a56b…`.
  Sem janela de 502: o antigo atendeu até a troca.

### Web

- Tar `cd1449f0…`, entry `app-JOPHWISG.js` (esperado), CSS
  `app-83a41ace6a7f.css`; 690 arquivos públicos conferidos.
- `app.previous` guarda `GPMKVVOD`. Índice antes `bb43b5e3…`, depois
  `1dc440b1…`.
- Gate de bundle OK, mas o fluxo `app` ficou em **30,0/30,0 KB** (folga 0,0):
  a próxima inclusão no shell do app estoura o teto.

### Verificação (pela borda, com login)

```text
login = 200 com accessToken
/v1/finance/cash-sessions = 401 ; /v1/finance/approvals = 401 sem token
/v1/help/index = 200, indexVersion=29, 34 páginas
/v1/help/erp-financeiro-aprovacoes?locale=pt-BR = 200, version=3, 8 seções
/v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR = 200, version=5, 8 seções
/v1/help?screen_id=erp.finance.approvals (interno 18094) = 200
/version interno (18094) = {"commit":"9843811"}
/healthz, /readyz = 200 ; / = 200 com app-JOPHWISG.js
manager = 200 ; /_dev/ = 404
goose = 75 ; amparius_app | f | f
```

Nota de execução: a primeira rodada completa do `npm test` estourou por
timeout em dois arquivos (2 falhas, 19 skips) sob carga; os mesmos arquivos
passaram isolados e a segunda rodada completa passou 70/70 Node e 328/328
Vitest (31 arquivos).

### Rollback (nada executado)

Script e caminhos em
`/opt/amparius-staging-releases/pub-finhelp-9843811/ROLLBACK.txt`.

```sh
# web: volta ao GPMKVVOD
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta para a 18093 (4b23fcd preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-finhelp-9843811/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
```

Sem banco (schema 75) e sem migração. Não apagar contêineres nem imagens.

## §7.9 Web `CCMYQTW6` — bundle inicial do login (cartão Jsyfqvxu, 12/12/2026)

Corte só de web. Sem migração (schema 75), sem mudança de API e sem
mudança de regras do Caddy.

### Merge

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Bundle inicial do login | `perf/jsyfqvxu-entry` @ `41a25c2` | #316 | `aa53d0c` |

`main` antes: `aa21eb2`. Depois: `aa53d0c`. O PR levou 4 arquivos de web
(`Login.jsx`, `login.test.jsx`, `build.mjs`, `index.html.template`), 48
inserções e 39 remoções. Nenhum arquivo Go, de migração ou de Caddy.

### Build

- Node 22.22.3, `npm run build` em `web/staging/app` no topo `aa53d0c`:
  entry **`app-CCMYQTW6.js`** / CSS `app-83a41ace6a7f.css`, gate OK.
- Bytes gzip (medidos): app **19.438 B** (soma dos 9 preloads; relatório do
  build 19,4 KB), home 40.856, ativação 32.199, ajuda 4.156, financeiro
  89.798, CSS 9.007. Tetos: 30.000 / 41.000 / 33.000 / 6.000 / 90.000 /
  11.000.
- CSP do Select igual: `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`
  (`@radix-ui/react-select@2.4.1`).
- Tar `web-entry-aa53d0c.tar`, 786.944 B, sha256
  `53561810ba7a0a236e9a718f873dd364484af7f05832d820bcf56d340f2df99a`
  (76 arquivos de `dist/` + `index.html`).
- O `index.html` passa a ter 9 `modulepreload` do grafo estático do login.

### Web

- Corte pelo `web-cutover.sh` em `detalhe-usuario-3525462`, com o tar anterior
  guardado em `web.tar.prev-*`: **706 arquivos públicos** conferidos pelo
  script.
- `app.previous` guarda **`JOPHWISG`**; o anterior de antes ficou em
  `app.previous.<epoch>`. Índice antes `1dc440b1…`, depois `1d60c126…`
  (1.531 B).
- API e Caddy não foram tocados: API `9843811` na `127.0.0.1:18094`,
  Caddy ativo `91ce5bb4…` (16 upstreams para 18094, 0 para 18093).

### Verificação (pela borda, com login)

```text
login = 200 (aprovador de homologação)
/ = 200, entry app-CCMYQTW6.js, 9 modulepreload no HTML
./dist/app-CCMYQTW6.js = 200 js=sim
./dist/chunk-6BOXYH4Z.js = 200 js=sim
./dist/chunk-RDC2D3OZ.js = 200 js=sim
./dist/chunk-4MAK7OBD.js = 200 js=sim
./dist/chunk-5VOVUZHG.js = 200 js=sim
./dist/chunk-WOT6VMZA.js = 200 js=sim
./dist/chunk-R3MJ2VPR.js = 200 js=sim
./dist/chunk-DVO6VY7N.js = 200 js=sim
./dist/chunk-M2IKQLEZ.js = 200 js=sim
/v1/help/index = 200, indexVersion=29, 34 páginas
/healthz, /readyz = 200 ; manager = 200 ; /_dev/ = 404
/version interno (18094) = {"commit":"9843811"}
goose = 75 ; amparius_app | f | f
```

Janela de corte: 11:03Z–11:04Z (12/12/2026), sem 502 durante a troca.

### Rollback (nada executado)

```sh
# web: volta ao JOPHWISG (API 9843811 e Caddy ficam como estão)
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
```

Sem banco, sem Caddy, sem API. Tar deste corte e rollback descritos em
`/opt/amparius-staging-releases/pub-entry-aa53d0c/`.

### Não provado neste corte

- Navegador real: formulário de login interativo, layout desktop/mobile,
  foco visível, e ausência de requisições antecipadas de ativação, ajuda e
  shell autenticado.
- Tempo até o formulário interativo em carga fria.
- CI do GitHub não é gate.

## §7.10 API `2484b45` e web `VCWWF32C` — Aprovações v4 e Login v2, catálogo 30 (12/12/2026)

Corte de documentação dos guias com publicação conjunta de API e web. Sem
migração (schema 75); o Caddy muda só a porta do upstream.

### Merge

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Aprovações v4 e Login v2 | `docs/help-v4-login-v2` @ `35b141a` | #317 | `2484b45` |

`main` antes: `613793c`. Depois: `2484b45`. O PR levou 3 arquivos:
`docs/userguide/erp-financeiro-aprovacoes.md`, `docs/userguide/erp-login.md`
e `docs/userguide/index-version.txt` (30). Sem código, migração ou Caddy.

### Imagem e catálogo

- Imagem `amparius-api:staging-2484b45`, id `sha256:648685d1…`,
  linux/amd64, 9.788.461 B, usuário `amparius`; tar sha256
  `2977ee3b…` (9.805.312 B); `docker build --check` sem avisos.
- Conferido **dentro da imagem**, antes do corte: `indexVersion=30`,
  34 páginas e 34 mapeamentos; `erp-financeiro-aprovacoes` **v4**
  (16.192 B) e `erp-login` **v2** (6.493 B).
- API `amparius-staging-api-live-2484b45` na `127.0.0.1:18095`;
  `amparius-staging-api-live-9843811` (18094) preservado e no ar.
- Caddy: corte `18094` → `18095` pelo `caddy-cutover.sh apply`; ativo
  `78ef25ba…` (16 upstreams para 18095, 0 para 18094), anterior
  `91ce5bb4…`. Corte às `11:32:14Z`, sem 502.

### Web

- Entry **`app-VCWWF32C.js`**, CSS `app-83a41ace6a7f.css`; 742 arquivos
  públicos conferidos pelo `web-cutover.sh`; 739 arquivos em `dist`.
- Diretório novo do catálogo: `help-7d66dd871838` (34 arquivos).
- `app.previous` guarda `CCMYQTW6`. Índice antes `1d60c126…`, depois
  `5705fc55…` (1.531 B). Corte do web às `11:32:28Z`.
- Gate de bundle OK: app 19,4/30,0; home 40,9/41,0 (folga 0,1); ativação
  32,2/33,0; ajuda 4,2/6,0; financeiro 89,8/90,0; CSS 9,0/11,0. CSP do
  Select igual: `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`.

### Verificação (pela borda, com login)

```text
login = 200 (aprovador de homologacao)
/v1/finance/cash-sessions sem token = 401 ; /v1/finance/approvals sem token = 401
/v1/help/index = 200, indexVersion=30, 34 paginas
/v1/help/erp-financeiro-aprovacoes = 200, version=4, 8 secoes
/v1/help/erp-login = 200, version=2, 8 secoes
/ = 200 ; entry app-VCWWF32C.js ; 9 modulepreload
./dist/app-VCWWF32C.js = 200
./dist/chunk-6BOXYH4Z.js = 200
./dist/chunk-RDC2D3OZ.js = 200
./dist/chunk-4MAK7OBD.js = 200
./dist/chunk-5VOVUZHG.js = 200
./dist/chunk-WOT6VMZA.js = 200
./dist/chunk-R3MJ2VPR.js = 200
./dist/chunk-DVO6VY7N.js = 200
./dist/chunk-M2IKQLEZ.js = 200
healthz = 200 ; readyz = 200 ; manager = 200 ; /_dev/ = 404
/version interno (18095) = {"commit":"2484b45"}
goose = 75 ; amparius_app | f | f
```

### Rollback (nada executado)

Script e caminhos em `/opt/amparius-staging-releases/pub-help-v4-2484b45/ROLLBACK.txt`.

```sh
# web: volta ao CCMYQTW6
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta para a 18094 (9843811 preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-help-v4-2484b45/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
```

Sem banco, sem migração. Não apagar contêineres nem imagens.

### Não provado neste corte

- Navegador real: botão `?` no cartão de login (F1, foco e retorno de foco),
  e o texto v4 das Aprovações em carga fria.
- CI do GitHub não é gate.

## §7.11 API `8e4a65f` e web `NW6QKZ72` — fila de Aprovações explica pedidos de caixa (DDJDZPdO, 12/12/2026)

Corte conjunto de backend e tela. Sem migração (schema 75); o Caddy muda só
a porta do upstream.

### Merges

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Backend actionable/blocked_reason | `feat/approvals-cash-actionability` @ `bba853a` | #318 | `0ddbdfb` |
| Tela e testes | `feat/ddjdzpdo-approval-queue` @ `447e611` | #319 | `8e4a65f` |

`main` antes: `c03aea3`. Depois: `8e4a65f`. O #318 levou o contrato
`finance-approvals-v1.md` e 7 arquivos Go; o #319, as duas locales,
`ApprovalQueue.jsx` e o teste novo. Nenhum parecer nos PRs.

Gate local: `go build ./...` exit 0; `go test ./internal/modules/finance/...`
ok (integração depende de DSN e fica fora do pacote).

### Imagem e catálogo

- Imagem `amparius-api:staging-8e4a65f`, id `sha256:86f6b0d5…`,
  linux/amd64, 9.791.929 B, usuário `amparius`; tar sha256 `e6c870a2…`
  (9.808.896 B); `docker build --check` sem avisos.
- Conferido **dentro da imagem**: `indexVersion=30`, 34 páginas,
  `erp-financeiro-aprovacoes` v4 e `erp-login` v2.
- API `amparius-staging-api-live-8e4a65f` na `127.0.0.1:18096`;
  `...-2484b45` (18095) preservado e no ar.
- Caddy: corte `18095` → `18096`; ativo `cab6c6b9…` (16 upstreams para
  18096, 0 para 18095), anterior `78ef25ba…`. Corte às `13:12:40Z`.

### Web

- Entry **`app-NW6QKZ72.js`**, CSS `app-83a41ace6a7f.css`; 746 arquivos
  públicos conferidos pelo `web-cutover.sh`; 743 arquivos em `dist`.
- `app.previous` guarda `VCWWF32C`. Índice antes `5705fc55…`, depois
  `9ab023f3…`. Corte do web às `13:12:53Z`.
- Gate OK: app 19.448/30.000; home 40.856/41.000; ativação 32.198/33.000;
  ajuda 4.157/6.000; **financeiro 89.999/90.000 (folga 1 B)**; CSS
  9.035/11.000. CSP do Select igual.

### Verificação (pela borda, com login)

```text
login = 200 ; cash-sessions/approvals sem token = 401 ; 401
GET /v1/finance/approvals: total=34 pending=15 pend_cash=9
  os 9 pendentes de caixa devolvem actionable; 9 com blocked_reason:
  cash_session_not_pending x7 ; cash_session_already_linked x2
  payment_release=6, nenhum com actionable; decididos=19, nenhum com os campos
POST create+replay (cash_session):
  close criou A1 pendente; GET pending A1 actionable=True, sem blocked
  replay da mesma Idempotency-Key: 201, mesmo approval_id, status=pending, actionable=True
  decisão: 200, status=approved, decided_by presente, sem actionable/blocked_reason
  replay após decisão: 201, mesmo id, status=approved, sem actionable/blocked, decided_by presente
  decidir de novo: 409 APPROVAL_ALREADY_DECIDED
/v1/help/index = 200, indexVersion=30, 34 paginas ; Aprovacoes v4
/ = 200 ; entry app-NW6QKZ72.js ; 9 modulepreload, 0 falhas
healthz/readyz = 200 ; manager = 200 ; /_dev/ = 404
/version interno (18096) = {"commit":"8e4a65f"}
goose = 75 ; amparius_app | f | f
```

Dados de teste criados em hml (permanecem): sessão de caixa
`01a26a65-0821-7cbb-aaee-ed808241e90b` (ponto DEMO-38a837ca), aprovações
`01a26a65-094f-72d2-a6cf-5d8fd10a4911` (A1, aprovada),
`01a26a65-ded6-7746-881a-dba8a30bda30` (A4, pendente/obsoleta) e
`01a26a66-226f-7054-9de4-038f65df3d2b` (A5, aprovada). Nada existente foi
apagado.

Observação para o Analista (não é falha de publicação): após a aprovação, a
sessão de teste continuou `open`; nova abertura pelo mesmo usuário responde
`409 CASH_SESSION_ALREADY_OPEN`. Nenhum 5xx no log da API.

### Rollback (nada executado)

Script e caminhos em `/opt/amparius-staging-releases/pub-ddjd-8e4a65f/ROLLBACK.txt`.

```sh
# web: volta ao VCWWF32C
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# API: Caddy de volta para a 18095 (2484b45 preservado)
PREVIOUS=/opt/amparius-staging-releases/pub-ddjd-8e4a65f/Caddyfile.previous
EXPECTED_ACTIVE_SHA=$(sha256sum "$PREVIOUS" | cut -d' ' -f1)
PREVIOUS="$PREVIOUS" EXPECTED_ACTIVE_SHA="$EXPECTED_ACTIVE_SHA" \
  bash /opt/amparius-staging-releases/pub-259-30485f4/caddy-cutover.sh rollback
```

Sem banco, sem migração. Não apagar contêineres nem imagens.

### Não provado neste corte

- Navegador: motivos na lista e no detalhe, badges, botões desabilitados,
  ordenação dos bloqueados no fim e paginação.
- CI do GitHub não é gate.

## §7.12 Web `UDZTXSTB` — abas do Financeiro sob demanda e recuperação de falha (dmDILzM8, 12/12/2026)

Só web. Sem migração (schema 75), sem API nova e sem mudança de Caddy: a API
`8e4a65f` continua na 18096.

### Merge

| Etapa | Branch | PR | Merge na main |
| --- | --- | --- | --- |
| Abas do Financeiro sob demanda | `perf/dmdilzm8-finance-tabs` @ `384132d` | #320 | `7419b25` |

`main` antes: `8fd62b2`. Depois: `7419b25`. O PR levou 16 arquivos de web
(12 de `src/modules/financeiro`, 4 de teste, mais locales). Nenhum parecer
no PR.

### Build

- Node 22.22.3, `npm run build` no topo `7419b25`: entry
  **`app-UDZTXSTB.js`** / CSS `app-83a41ace6a7f.css`, gate OK.
- Gzip medido: app 19.450/30.000; home 40.855/41.000; ativação
  32.200/33.000; ajuda 4.157/6.000; **financeiro 82.076/90.000 (7.924 de
  folga)**; CSS 9.035/11.000. CSP do Select igual
  (`sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`).
- Chunks sob demanda criados pelo `import()`:
  - Aprovações: `ApprovalQueue-KANQOA7W.js` (15.159 B)
  - Parcelas: `ParcelasPanel-UCKIBGPG.js` (987 B)
  - Contas a pagar: `PayablePanel-BDP7U565.js` (2.445 B)
  - Rota do Financeiro segue estática: `financeiro-R4XKBFIF.js` (40.179 B);
    Caixa continua no chunk estático.
- Tar `web-entry-7419b25.tar`, 790.528 B, sha256
  `02c02ded9dd350f0064076c3cd6e78cdacfbd059cf3e12b74bbbc431f7855288`
  (82 arquivos de `dist/` + `index.html`).

### Web

- `web-cutover.sh`: **761 arquivos públicos** conferidos; `dist` com 758.
- `app.previous` guarda **`NW6KQZ72`**. Índice antes `9ab023f3…`, depois
  `ec5635c6…` (1.531 B). Corte às `16:50:19Z`.
- API `8e4a65f` (18096) e Caddy `cab6c6b9…` (16 upstreams para 18096)
  intactos.

### Verificação (pela borda, com login)

```text
login = 200 ; cash-sessions/approvals sem token = 401 ; 401
/ = 200 ; entry app-UDZTXSTB.js ; 9 modulepreload
./dist/app-UDZTXSTB.js = 200 ; os 8 chunks do grafo = 200
/dist/ApprovalQueue-KANQOA7W.js = 200 js=True
/dist/ParcelasPanel-UCKIBGPG.js = 200 js=True
/dist/PayablePanel-BDP7U565.js = 200 js=True
/dist/financeiro-R4XKBFIF.js = 200 js=True
/dist/help-7d66dd871838/erp-login.pt-BR.json = 200 (6.493 B)
/v1/help/index = 200, indexVersion=30, 34 paginas
healthz = 200 ; readyz = 200 ; manager = 200 ; /_dev/ = 404
/version interno (18096) = {"commit":"8e4a65f"} ; goose = 75
```

### Rollback (nada executado)

```sh
# web: volta ao NW6KQZ72 (API 8e4a65f e Caddy ficam como estão)
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
```

Sem banco, sem Caddy, sem API.

### Não provado neste corte

- Navegador: navegação real entre as abas, retry após 503 do chunk, link
  com `?id=` em Parcelas e Contas a pagar, e ausência de erro de console.
- CI do GitHub não é gate.

## §7.13 API `803b805` e web `56CIMJDP` — fechamento de caixa aprovado (pK2PIlMh, 12/12/2026)

Backend, tela e Caddy. Sem migração (schema 75). O Caddy muda de porta e
ganha a consulta do pedido, que faltava no allowlist.

### Merges

| Etapa | Commit | Conteúdo |
| --- | --- | --- |
| Fechamento aprovado e pedido único | `486253c` | 20 arquivos: API de aprovações/caixa, contratos, guias, locale, client web e testes |
| C1: 409 devolve o formulário editável | `803b805` | 7 arquivos de web, contrato e guia |

`main` antes: `7419b25`; entre as duas publicações entraram `356619b`,
`f94c058` e `ec39be5` (docs e teste de ajuda). Publicado: `803b805`.
`7f0532e` (allowlist do Caddy) e `c5a9d8e` (este runbook) entraram depois e
já estão no `origin` (`main` = `c5a9d8e`). Pareceres do Analista em
`docs/qa/pk2pilmh-486253c-parecer.md`,
`docs/qa/pk2pilmh-c1-803b805-reteste-2026-12-12.md` e
`docs/qa/pk2pilmh-edge-7f0532e-parecer.md` (não versionados neste corte).

### Gate local (12/12/2026)

```text
go test ./internal/modules/finance/... -> ok 0.326s
go build ./...                        -> exit 0
npm test                              -> node 70/70 + vitest 340/340 (33 arquivos)
npm run help:check                    -> HELP_OK: 34 páginas, índice 4374 B gzip
npm run build                         -> gate OK, entry app-56CIMJDP.js
```

Bytes gzip exatos (`dist/bundle-report.json`): app 19.451/30.000; home-app
40.857/41.000; ativação 32.201/33.000; ajuda 4.156/6.000; **financeiro
84.275/90.000**; CSS 9.035/11.000. CSP do Select igual
(`sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`).

### Caddy: lacuna encontrada e corrigida

O commit `486253c` criou `GET /v1/finance/approvals/{id}`, mas não o liberou
em `@finance_detail`. Pela borda o detalhe respondia **404** (não 401) e o
Caixa não conseguiria ler o pedido vinculado. Corrigido em `7f0532e`
(`ops(caddy): libera consulta de pedido de aprovacao na borda`), com casos
novos em `web/control-plane/tests/caddy-finance-allowlist.test.mjs`
(libera UUID; mantém fechados `/note`, UUID inválido e PUT).

### Imagem e catálogo

- Imagem `amparius-api:staging-803b805`, id
  `sha256:b23dbe3c…`, linux/amd64, 9.795.980 B, usuário `amparius`;
  tar `api.tar` sha256
  `f426ab1576f13ee7b28eadb3939bc2fae7f81b5a096abb6dbd3817ea65478f32`
  (9.812.992 B). `docker build --check`: sem avisos.
- Conferido **dentro da imagem**: `indexVersion=32`, 34 páginas,
  `erp-financeiro-caixa-fechar` versão 3.
- API `amparius-staging-api-live-803b805` na `127.0.0.1:18097` desde
  `19:04:13Z`; `...-8e4a65f` (18096) preservada e no ar. Nenhuma migração
  rodou.
- Caddy: passo 1 só de porta (`18096` → `18097`, `ede36807…`, 19:07Z),
  substituído pelo passo final `44c4bf1a…` com o allowlist novo (16
  upstreams para 18097, 0 para 18096) às `19:11:44Z`. Anterior para
  rollback: `cab6c6b9…` (16 upstreams para 18096).

### Web

- Entry **`app-56CIMJDP.js`**, CSS `app-83a41ace6a7f.css` (inalterado).
- Chunks das três abas: `ApprovalQueue-QOPVEXLG.js` (15.159 B),
  `ParcelasPanel-VPXYGWNO.js` (987 B), `PayablePanel-QCEPEPR5.js`
  (2.445 B); rota estática `financeiro-C35MGSPB.js`; ajuda
  `help-panel-O4WIPLZ3.js` + `help-9cccd4b8d582/`.
- `web-cutover.sh`: **808 arquivos públicos** conferidos; `dist` com 805.
- `app.previous` guarda **`UDZTXSTB`**. Índice antes `ec5635c6…` (1.531 B),
  depois `c71177e4…` (1.531 B). Corte do web às `19:05:36Z`.
- Tar `web.tar` 808.960 B, sha256
  `fbbead6f11c64b5f7092844a56c2c3945b475d1be3e906411292b48f6f01ee17`;
  anterior `web.tar.prev-UDZTXSTB` sha256
  `02c02ded9dd350f0064076c3cd6e78cdacfbd059cf3e12b74bbbc431f7855288`.

### Verificação (pela borda, sem token)

```text
/ = 200 ; entry app-56CIMJDP.js ; app-83a41ace6a7f.css = 200
/dist/ApprovalQueue-QOPVEXLG.js = 200 js=True
/dist/ParcelasPanel-VPXYGWNO.js = 200 js=True
/dist/PayablePanel-QCEPEPR5.js = 200 js=True
/dist/financeiro-C35MGSPB.js = 200 js=True ; /dist/help-panel-O4WIPLZ3.js = 200 js=True
/login.html = 200 ; healthz = 200 ; readyz = 200 ; manager = 200
/_dev/ = 404 ; /v1/context = 404
/v1/finance/approvals = 401 ; /v1/finance/approvals/<uuid> = 401
/v1/finance/approvals/<uuid>/note = 404 ; /v1/finance/approvals/x = 404
/v1/help/index = 401 (exige sessão; antes do corte também era 401)
/version interno (18097) = {"commit":"803b805"} ; (18096) = {"commit":"8e4a65f"}
goose = 75 ; amparius_app | f | f
catálogo na imagem: indexVersion 32, 34 páginas, guia fechar caixa v3
banco (somente leitura): sessão aberta 01a24a92-7069-7ee1-9551-cfc362c7ff45 com
  requires_approval=f e approval_id nulo
```

### Rollback (nada executado)

```sh
# web: volta ao UDZTXSTB (API e Caddy ficam como estão)
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback

# Caddy: volta ao cab6c6b9 (16 upstreams para 18096)
PREVIOUS=/opt/amparius-staging-releases/pub-pk2pilmh-803b805/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # cab6c6b9… antes de aplicar
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
```

O `caddy-cutover.sh rollback` exige as sete variáveis do topo do script
(`NEXT_SRC`, `CUR_PORT`, `NEW_PORT`, `EXPECTED_RENDERED_SHA`…); por isso o
caminho acima é o manual, mais curto. Não apagar contêiner ou imagem.

O rollback do Caddy **rebaixa também a API**: `cab6c6b9` manda para a 18096
(`8e4a65f`), que não tem `GET /approvals/{id}`. Com o web novo no ar, o Caixa
passaria a receber 404 do pedido. Por isso o rollback do Caddy só vale junto
com o rollback do web para `UDZTXSTB`; a ordem é web primeiro, Caddy depois
(ou os dois no mesmo minuto).

### Não provado neste corte

- `/v1/help/index` e as páginas de ajuda **pela borda com sessão** (sem token
  dão 401): 34 páginas e índice 32 foram provados dentro da imagem que está
  servindo.
- `requires_approval` em sessão aberta: provado no banco (coluna `f`,
  `approval_id` nulo); a mesma leitura **pela API com sessão** não foi feita.
- Navegador: 409 `APPROVAL_NOT_GRANTED` atravessando Caddy, faixa
  "Aprovação desatualizada", "Concluir fechamento" e sessão fechada sem CTA.
- CI do GitHub não é gate.

## §7.14 Raiz clássica republicada de `c5a9d8e` e guarda de commit (pK2PIlMh, 12/12/2026)

Correção do achado crítico do parecer
`docs/qa/hml-pk2pilmh-56CIMJDP-2026-12-12.md`: o bundle novo estava no ar,
mas `/client-api.js` servido era de 10/12. Só o web clássico; API `803b805`
(18097), Caddy `44c4bf1a`, banco e schema **não mudaram**.

### Causa provada

`web-cutover.sh` troca apenas `app/dist/` e `app/index.html` (o `web.tar`
deste corte tinha 84 arquivos em `dist/` + `index.html`). Os sete `.js`
clássicos da raiz e de `app/` só são instalados por
`web-classicos.sh publish`, e **nenhum publish rodou neste corte**: não
existiam `classicos-src-803b805`, `classicos-src-c5a9d8e`,
`classicos.pre-803b805` nem `classicos.c5a9d8e`. A raiz servida era a última
publicada, em 10/12 11:05 (local) a partir de `classicos-src-3d8535f`
(`client-api.js` de `3d8535f`, 31.810 B, anterior a `486253c`).

`prep-9ecde70` **não** é a origem da raiz: é o worktree do `Caddyfile`
(307 commits atrás de `486253c`) e não foi usado para os clássicos.

Consequência: bundle de `803b805` com `client-api.js` de `3d8535f`; o Caixa
não lia `requires_approval`/`approval_id` nem chamava `getApproval`.

### Arquivos clássicos: servido (antes) × repo

Bytes e SHA-256 do preview `prep-6e0cad3.ONAIoB/preview` antes da correção;
o repo é `web/staging/` em `c5a9d8e`.

| Arquivo | Servido antes | Repo `c5a9d8e` | Situação |
| --- | --- | --- | --- |
| `client-api.js` (raiz e `app/`) | 31.810 B · `75a7963e…c4491` · 10/12 10:05Z | 32.506 B · `b160154a…b406` | **velho** (= `3d8535f`) |
| `login.js` | 12.216 B · `15a74532…b299d9` | 12.216 B · `15a74532…b299d9` | igual |
| `auth-catalog.js` | 4.686 B · `aae45f29…4808` | 4.686 B · `aae45f29…4808` | igual |
| `auth-session.js` | 15.377 B · `19e85e38…efdc` | 15.377 B · `19e85e38…efdc` | igual |
| `route-guard.js` | 2.131 B · `7d15f6c5…56ab` | 2.131 B · `7d15f6c5…56ab` | igual |
| `company-switch.js` | 5.492 B · `315531ea…33df` | 5.492 B · `315531ea…33df` | igual |
| `company-switch-ui.js` | 6.496 B · `06bd0b7b…8a1b` | 6.496 B · `06bd0b7b…8a1b` | igual |
| `staging.css` | 3.248 B · `9d75dffb…bf40` | 3.181 B · `a9a2caee…4c56` | mesmo texto; servido em CRLF (67 linhas) |
| `login.html` | 3.447 B · (CRLF) | 3.374 B · `ab8deb58…2cfb` | mesmo texto; servido em CRLF (73 linhas) |
| `styles.css` | 6.825 B · `0bb331fd…c558` | não existe na raiz; só `app/src/styles.css` (5.826 B, usado pelo build) | não gerado por nenhum passo atual; só `login.html` o cita |

`login.html`/`styles.css`/`staging.css` são restos da tela de login anterior
ao rebuild shadcn: nenhum JS clássico nem `dist/` referencia `login.html`
(respondem 200 só por URL direta). Não foram tocados: `web-classicos.sh` cobre
os sete `.js`, e reescrever CSS/HTML legado mudaria bytes sem mudar
comportamento.

### O que foi republicado

```sh
# no repo, a partir de c5a9d8e (main; só docs depois de 803b805)
bash deploy/staging/web-classicos.sh pack c5a9d8e . /tmp/classicos-src-c5a9d8e
# COMMIT=c5a9d8ebee3a015f41f7dddbcc296ec0256f9179; 7 arquivos + SHA256SUMS

# na VPS
cd /opt/amparius-staging-releases/detalhe-usuario-3525462
tar -xzf classicos-src-c5a9d8e.tar -C classicos-src-c5a9d8e
bash web-classicos.sh publish c5a9d8e classicos-src-c5a9d8e \
  /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462 \
  https://hml.amparius.com
# fonte commit c5a9d8e… — 11 disco OK, 7 servido OK, PUBLICADO c5a9d8e
```

- Backup da raiz anterior: `classicos.pre-c5a9d8e/` (raiz de `3d8535f`, com
  `PRESENTES`). Cópia publicada: `classicos.c5a9d8e/` (7 `.js`, `PRESENTES`,
  `COMMIT` e `SHA256SUMS`).
- `app/client-api.js`, `app/auth-catalog.js`, `app/auth-session.js` e
  `app/company-switch.js` também foram atualizados (mesmos hashes da raiz).
  `/app/*` responde 308 e não é usado pelo cliente; servem de cópia.

### Guarda contra raiz de outro commit

Dois pontos, ambos testados:

1. `web-classicos.sh` ganhou `pack`; `publish`/`verify` exigem `COMMIT` +
   `SHA256SUMS` e recusam fonte de outro commit, arquivo adulterado ou
   ausente (exit 3, nada é instalado). `publish` grava o manifesto em
   `classicos.<commit>/`. Testes em `deploy/staging/web-classicos.test.sh`
   (E1, E1b, E2, E3), rodados localmente: `TESTE_OK`.
2. `web-cutover.sh` ganhou `check <classicos-src>` e o publish passou a
   **exigir** a fonte: compara a raiz e `app/` do preview com o manifesto e
   falha antes de trocar qualquer coisa; o `public-manifest.txt` agora inclui
   os sete clássicos servidos.
   Prova antes da correção: `check classicos-src-3d8535f` → `rc=3` (sem
   manifesto); `check classicos-src-c5a9d8e` com o preview velho → `rc=1`
   (`raiz /client-api.js difere da fonte c5a9d8e…`). Depois:
   `CLASSICOS OK c5a9d8e…`.

Scripts instalados na VPS (backup ao lado):

| Script | Antes | Depois | Backup |
| --- | --- | --- | --- |
| `web-classicos.sh` | `3e0de504…df87` | `c0039946…1417` | `web-classicos.sh.pre-classicos-guard-20261212` (`3e0de504…df87`) |
| `web-cutover.sh` | `b028b32f…0078` | `6acc88ef…15ca` | `web-cutover.sh.pre-classicos-guard-20261212` (`b028b32f…0078`) |

### Verificação (pela borda)

```text
/client-api.js       200  32506  b160154a878a3b38bd822624b049aa3215d49345cf995d63260f2c49a046b406
/login.js            200  12216  15a745324de99becc5de844c5fa88188c5ef2978374087003879c1d415b299d9
/auth-catalog.js     200   4686  aae45f29535fde44f15a8c7f75596636d59b24ea631753560a5b1830c21b4808
/auth-session.js     200  15377  19e85e388dd2d60c82fe4981039074fc636f7ac5fc26ee1ea1674499ddedefdc
/route-guard.js      200   2131  7d15f6c535e9da8e6f7a21896fb1e9097b9eb2cd9579709adfbd2a53204e56ab
/company-switch.js   200   5492  315531ea56ee6ef0f95cea3107b7b735c4e41af8c2150e6cb1c3cb09bb7f33df
/company-switch-ui.js 200  6496  06bd0b7bec028015e9302d11accda32c88f405d2043128f813916063a4ae8a1b
tokens no /client-api.js servido: requires_approval=1 getApproval=2 approvalId=5
/ = 200 ; entry app-56CIMJDP.js ; /dist/app-56CIMJDP.js = 200
/dist/financeiro-C35MGSPB.js ; ApprovalQueue-QOPVEXLG ; ParcelasPanel-VPXYGWNO ; PayablePanel-QCEPEPR5 = 200
/login.html = 200 ; /healthz = 200 ; /readyz = 200 ; manager = 200
/_dev/ = 404 ; /v1/context = 404 ; /v1/finance/approvals = 401
/version (127.0.0.1:18097) = {"commit":"803b805"} ; (18096) = {"commit":"8e4a65f"}
goose = 75 ; amparius_app super=false bypassrls=false
API 803b805: 0 resposta 5xx em 20 min de log (docker logs --since 20m)
Caddyfile ativo 44c4bf1a…cad8d3 (mesmo do §7.13); Caddy started 19:11:44Z e
API started 19:04:13Z (inalterados); nenhuma migração.
```

### Rollback (nada executado)

```sh
cd /opt/amparius-staging-releases/detalhe-usuario-3525462
bash web-classicos.sh rollback c5a9d8e \
  /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462
```

Devolve a raiz de `3d8535f` (10/12), que **não** casa com o bundle
`56CIMJDP`; só usar junto com o rollback do web para `UDZTXSTB` (§7.13,
web primeiro). Para republicar depois do rollback, renomear/remover
`classicos.pre-c5a9d8e` (o `publish` recusa sobrescrever o backup original).

### Não provado neste corte

- Navegador autenticado: painel pendente/aprovado/rejeitado, bloqueio de
  movimento e fechamento, "Concluir fechamento", faixa "Aprovação
  desatualizada" e `409` atravessando a borda — **NEEDS EVIDENCE** (parecer
  anterior era tela reprovada; esta correção é pré-requisito, não a prova).
- CI do GitHub não é gate.

## §7.15 API `0f5d624` e web `M75NDVUI` — fechar caixa com o número confirmado (12/12/2026)

Corte conjunto de API e web na mesma janela. **Sem migração** (schema 75) e
**sem mudança de código Go**: a fatia é só de web; a imagem nova da API entra
porque o catálogo de ajuda vem de `/app/dist/help` no Dockerfile e os guias
subiram para *Fechar caixa* v5 e *Aprovações* v6 (índice 34).

### Commits

| Commit | Conteúdo |
| --- | --- |
| `9e1ff0e` | revalida o fechamento de caixa e atualiza o texto da aprovação (VbO694o8, n9Hd1h2s, 1z8lMPab) |
| `0f5d624` | documenta o recibo e testa o bloqueio do caixa |

`main` antes: `803b805`. Publicado: `0f5d624` (`main` = `origin`).
Parecer que liberou: `docs/qa/caixa-confirmado-9e1ff0e-parecer.md` (adendo).
`git diff 803b805..0f5d624 -- migrations/` vazio.

### Gate local (12/12/2026, sem CI do GitHub)

```text
go test ./internal/modules/finance/... -> ok 0.381s
go build ./...                        -> exit 0
npm test                              -> node 70/70 + vitest 344/344 (33 arquivos)
npm run help:check                    -> HELP_OK: 34 páginas, índice 4371 B gzip
npm run build                         -> gate OK, entry app-M75NDVUI.js
```

Bytes gzip medidos (`dist/bundle-report.json`, Node 22.22.3): app
19.449/30.000; home-app 40.856/41.000; ativação 32.199/33.000; ajuda
4.156/6.000; **financeiro 84.768/90.000**; CSS 9.035/11.000. CSP do Select
igual (`sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`). Os quatro
primeiros fluxos ficaram 1–2 B abaixo do esperado no briefing (19.451/40.858/
32.201/4.157); financeiro e CSS batem byte a byte; nenhum teto foi alterado.

### Imagem e catálogo

- Imagem `amparius-api:staging-0f5d624`, id
  `sha256:9ca3c520c4fa0dbc2641af6d94695cb9600e1dd9b60d4731b24a012bc9c20951`,
  linux/amd64, 9.796.167 B, usuário `amparius`; tar `api.tar` sha256
  `f4aacaf63e729c400099da61827ecc65eccc3e1cb3fb65f3520a82eaa39e273c`
  (9.812.992 B). `docker build --check`: sem avisos.
- Conferido **dentro da imagem**: `indexVersion=34`, 34 páginas,
  `erp-financeiro-caixa-fechar` versão 5 e `erp-financeiro-aprovacoes`
  versão 6.
- API `amparius-staging-api-live-0f5d624` na `127.0.0.1:18098` desde
  `21:25:46Z`; `...-803b805` (18097) preservada e no ar. Nenhuma migração.

### Web

- Entry **`app-M75NDVUI.js`**, CSS `app-83a41ace6a7f.css` (inalterado).
- Chunks das três abas: `ApprovalQueue-4CKDVHLQ.js` (15.404 B),
  `ParcelasPanel-756QYO5P.js` (987 B), `PayablePanel-5QZTHFNW.js`
  (2.445 B); rota estática `financeiro-LDRAER6C.js` (49.362 B).
- Clássicos: `pack` de `0f5d624`, `publish` e `verify` OK (disco e servido,
  7 arquivos). Bytes idênticos aos de `c5a9d8e` (`/client-api.js` 32.506 B
  `b160154a…b406`); backups `classicos.pre-0f5d624/` e
  `classicos.0f5d624/`.
- `web-cutover.sh publish`: **859 arquivos públicos** conferidos; `dist` novo
  do tar com 82 arquivos. `app.previous` guarda **`56CIMJDP`**.
- `web.tar` 812.544 B, sha256
  `b3d398cbbd9287cdc79645764799b8d6ef67db485f8accf62f943705801a880e`;
  anterior `web.tar.prev-56CIMJDP` sha256
  `fbbead6f11c64b5f7092844a56c2c3945b475d1be3e906411292b48f6f01ee17`. Corte
  do web às `21:27Z`.

### Caddy

- Ativo `b3f292e8…1fbb78` (16 upstreams para 18098, 0 para 18097), às
  `21:28:52Z`; `check` passou antes do `apply`. Anterior preservado para
  rollback: `44c4bf1a…cad8d3` (16 upstreams para 18097).

### Verificação (pela borda, sem token)

```text
/ = 200 ; entry app-M75NDVUI.js ; /dist/app-M75NDVUI.js = 200
/dist/ApprovalQueue-4CKDVHLQ.js = 200 js=True
/dist/ParcelasPanel-756QYO5P.js = 200 js=True
/dist/PayablePanel-5QZTHFNW.js = 200 js=True
/dist/financeiro-LDRAER6C.js = 200 js=True
/client-api.js = 200 32506 b160154a ; /login.js = 200
/login.html = 200 ; healthz = 200 ; readyz = 200 (4 checks ok) ; manager = 200
/_dev/ = 404 ; /v1/context = 404 ; /v1/finance/approvals = 401
/v1/help/index (sem token) = 401 ; página de ajuda (sem token) = 404
/version 18098 = {"commit":"0f5d624"} ; 18097 = {"commit":"803b805"}
goose = 75 ; amparius_app | f | f
catálogo na imagem: indexVersion 34, 34 páginas, fechar caixa v5, aprovações v6
0 resposta 5xx: API 0f5d624 em 15 min; Caddy em 10 min
```

### Rollback (nada executado)

```sh
# web: volta ao 56CIMJDP (clássicos de 0f5d624 são idênticos aos anteriores)
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# se preciso, clássicos: bash web-classicos.sh rollback 0f5d624 <preview> .

# Caddy: volta ao 44c4bf1a (16 upstreams para 18097)
PREVIOUS=/opt/amparius-staging-releases/pub-caixa-0f5d624/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # 44c4bf1a…cad8d3 antes de aplicar
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
```

O rollback do Caddy rebaixa também a API para `803b805` (18097), que serve o
catálogo com índice 34 e guias v3/v4 — o web antigo (`56CIMJDP`) espera v3/v4,
então web e Caddy voltam juntos (web primeiro). Não apagar contêiner nem
imagem.

### Não provado neste corte

- `/v1/help/index` **com sessão** (34 páginas, índice 34) e as páginas de
  ajuda servidas pela borda: sem token dão 401/404; provado dentro da imagem
  que está servindo. — **NEEDS EVIDENCE**
- Navegador autenticado: confirmar com o número visto, aviso de divergência
  alterada, recibo e "Concluir fechamento" — **NEEDS EVIDENCE**.
- CI do GitHub não é gate.

## Pendências

- Ronaldo valida no navegador, com sessão autenticada, a abertura, a

  movimentação e o fechamento. A publicação ainda carece dessa evidência.
- Rotacionar a senha inicial do proprietário de homologação.
- Definir no backend a regra de que quem abre opera o caixa e
  disponibilizar o nome do operador.

[Publicação inicial](hml-app-publicacao.md) ·
[ADR 0052](../adr/0052-shadcn-tailwind-preact-compat.md) ·
[Guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md)

## §7.16 API `b30c585` e web `E4AP6IAN` — esperado confirmado no fechamento de caixa (78nd6DmA, 13/12/2026)

Commit único `b30c585` (`fix(financeiro): confirma o valor esperado no fechamento do caixa`),
sobre `b6c3d20`. `main` = `origin/main` = `b30c585`. **Sem migração** (schema 75).
A ordem foi obrigatória: **API primeiro**, porque a API publicada (`0f5d624`) recusa
`expected_amount_cents` com 400 (`DisallowUnknownFields`); web e clássicos depois; Caddy por último.

### Gate local (12/12/2026, sem CI do GitHub)

```text
go test ./internal/modules/finance -count=1   -> ok 34.066s (Postgres local 55433, amparius_app)
go build ./...                                -> exit 0
go vet ./internal/modules/finance/...         -> exit 0
npm test                                      -> node 70/70 + vitest 345/345 (33 arquivos)
npm run help:check                            -> HELP_OK: 34 páginas, índice 4369 B gzip (indexVersion 35)
npm run build                                 -> gate OK, entry app-E4AP6IAN.js
financeiro 84,9/90,0 KB; app 19,5/30,0; home 40,9/41,0; ativação 32,2/33,0; ajuda 4,2/6,0; CSS 9,0/11,0
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (igual ao publicado)
```

### Imagem e catálogo

- O build **local** falhou por `unexpected EOF` ao baixar módulos Go dentro do Docker Desktop
  (proxy.golang.org e espelhos; três tentativas). Registrado como limitação de rede da estação,
  não do repositório.
- Imagem construída **na VPS**, pelo Dockerfile real do commit, em worktree
  `/opt/amparius-staging-releases/build-b30c585`:
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=b30c585`.
  Imagem `amparius-api:staging-b30c585`, id
  `sha256:4dcae3e5c2b9b23e4c98bf1b51a896e353518c395ebd5fdce9346d628e6c17e9`, 36,2 MB,
  linux/amd64, usuário `amparius`.
- Conferido **dentro da imagem**: `indexVersion=35`, 34 páginas,
  `erp-financeiro-caixa-fechar` **versão 6** (com a linha `CASH_EXPECTED_CHANGED`), binário com `b30c585`.

### API (primeiro)

- `amparius-staging-api-live-b30c585` em `127.0.0.1:18099`, `--network staging_default`,
  `--restart unless-stopped`, ambiente extraído da `0f5d624` para `/root/.amparius-api-b30c585.env`
  (0600, removível). Início `03:34:29Z`.
- `amparius-staging-api-live-0f5d624` (18098) **preservada e no ar**.
- `/version`: `18099={"commit":"b30c585"}`; `18098={"commit":"0f5d624"}`.
- `/readyz` na 18099: `ready` com postgres, redis, rabbitmq e object_storage.

### Web e clássicos (depois)

- `web.tar` 813.568 B, sha256 `742e2cfb8898fa774c8351047d2f7553fbcb6ccbd9da4c81d492e45d79251be4`;
  anterior guardado em `web.tar.prev-M75NDVUI` (sha256 `b3d398cb…`).
- Clássicos publicados a partir de `classicos-src-b30c585` (pack com `COMMIT` + `SHA256SUMS`):
  **11 conferências de disco OK** e **7 de hash servido OK**. Backup `classicos.pre-b30c585`
  (11 `PRESENTES`) e cópia `classicos.b30c585`.
- `web-cutover.sh publish` passou no `check` (`CLASSICOS OK b30c585…`) e trocou o `app`;
  a conferência pública interna do script caiu no meio por **reset da conexão SSH** (rede da estação),
  não por divergência. O corte ficou aplicado às `03:41:55Z` e a conferência foi refeita em
  separado, arquivo por arquivo (`TOTAL=892 FAIL=0`).
- Entry **`app-E4AP6IAN.js`**, CSS `app-83a41ace6a7f.css` (inalterado). `index.html` 1.531 B,
  sha256 `bb023123959cfcdac7e2d8870398904925604be28ce92562df85b84f72799150`.
- Chunks novos das abas e da rota: `ApprovalQueue-4CKDVHLQ.js`, `ParcelasPanel-ZJBQ5OOQ.js`,
  `PayablePanel-HNYSLRFD.js`, `financeiro-5CSGLJKZ.js` (49.767 B) — todos 200 `text/javascript`.
- `app.previous` guarda **`M75NDVUI`**.
- `dist` com 892 arquivos públicos (os chunks antigos continuam no diretório; o `index.html`
  referencia só os novos — comportamento já existente do `web-cutover.sh`).

### Caddy (por último)

- O Caddyfile do repo em `b30c585` ainda aponta para `18082` (LF); o ativo na borda é CRLF e aponta
  para `18098`. Normalizados CRLF e porta, ativo e repo são **iguais**.
- Render feito **a partir do ativo**, só a porta (`18098` → `18099`): sha256
  `96df4ccd3f0a0c8a7156e33945abe157aed77cd859bc0796de165db34ccc7231`, 16 `reverse_proxy` para
  `18099` e 0 para `18098`. `caddy validate` OK; `caddy-cutover.sh check` → `guardas OK`;
  `apply` com `EXPECTED_BUILD_COMMIT=b30c585`. Borda reiniciada às `03:49:08Z`.
- Anterior preservado em `pub-b30c585/Caddyfile.previous` com sha256
  `b3f292e864791d7026c619e08479722eff524af8478dba93be202aa0631fbb78`.

### Verificação (pela borda, sem token)

```text
/ = 200, entry app-E4AP6IAN.js, CSS app-83a41ace6a7f.css
refs do index (app, css e 8 chunks) todas 200 text/javascript
/client-api.js      200  32675  219334ec2baf…
/login.js           200  12216  15a745324de9…
/auth-catalog.js    200   4686  aae45f29535f…
/auth-session.js    200  15377  19e85e388dd2…
/route-guard.js     200   2131  7d15f6c535e9…
/company-switch.js  200   5492  315531ea56ee…
/company-switch-ui.js 200 6496  06bd0b7bec02…
client-api.js servido: expected_amount_cents=6, getApproval=2, requires_approval=1
/healthz 200 ; /readyz 200 ; /login.html 200 ; manager.amparius.com 200
/_dev/ 404 ; /v1/context 404 ; /painel/ 404
/v1/finance/approvals 401 ; /v1/finance/cash-sessions 401 ; /v1/help/index 401
/version 18099 = b30c585 ; 18098 = 0f5d624
goose 75 ; amparius_app rolsuper=f rolbypassrls=f ; amparius_control_app f/f
5xx: 0 em 30 min nos logs de b30c585 e de 0f5d624
manifest público do dist: TOTAL=892 FAIL=0 (03:53:25Z)
help na imagem: 34 páginas, indexVersion 35, guia v6 com CASH_EXPECTED_CHANGED
```

### Rollback (nada executado)

```sh
# 1) web volta ao M75NDVUI (app.previous atual)
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback

# 2) clássicos voltam ao conjunto anterior (raiz de 56CIMJDP, PUBLICADO antes deste corte)
bash web-classicos.sh rollback b30c585 \
  /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462

# 3) Caddy volta ao b3f292e8 (16 upstreams para 18098)
PREVIOUS=/opt/amparius-staging-releases/pub-b30c585/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # b3f292e8… antes de aplicar
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz

# 4) API: a 0f5d624/18098 nunca saiu do ar; parar a nova
docker stop amparius-staging-api-live-b30c585
```

Sem banco, sem migração. Não apagar `0f5d624`, `b30c585`, imagens ou volumes.

### Não provado neste corte

- `GET /v1/help/index` e as páginas de ajuda **pela borda com sessão** (sem token dão 401):
  34 páginas, `indexVersion 35` e guia v6 foram provados dentro da imagem que está servindo.
- Navegador: o 409 `CASH_EXPECTED_CHANGED` reapresentando o novo esperado e a nova diferença,
  e o segundo envio com a chave rotacionada.
- O `web-cutover.sh` não terminou a própria conferência pública (conexão SSH caiu); a equivalência
  foi provada pelo manifest externo (`892/0`), que é a mesma checagem (hash + bytes por arquivo).

## §7.17 API `61d3e96` e web `6DLAOP4R` — sessão entre abas (S3hQIh2c, 13/12/2026)

Corte conjunto com ordem obrigatória **web → API → Caddy**, na mesma janela. Sem migração
(schema 75) e sem código Go novo: `3e9f284` já está na imagem anterior? Não — a API publicada
era `b30c585` (anterior a `3e9f284`); a imagem nova entra por causa do 409 `REFRESH_RACE` e do
catálogo de ajuda (índice 36). Ordem ditada por `docs/qa/s3hqih2c-web-dd2f87e-parecer.md` §8:
API nova + web antigo faz a aba perdedora martelar `/v1/auth/refresh` até a família cair.

### Commits

| Commit | Conteúdo |
| --- | --- |
| `3e9f284` | trata a corrida de refresh como 409 em vez de reuso (API) |
| `cdc3313` | alinha ADR 0048 e contrato ao comportamento real do refresh |
| `dd2f87e` | coordena a renovação da sessão entre abas (web, BroadcastChannel) |
| `61d3e96` | documenta sessão única por origem entre abas |

`main` = `origin/main` = `61d3e96` antes do corte. `git diff b30c585..61d3e96 -- migrations/`
vazio. Parecer que liberou: `docs/qa/s3hqih2c-web-dd2f87e-parecer.md` (MERGE LIBERADO,
publicação liberada com a ordem web→API).

### Gate local (13/12/2026, sem CI do GitHub)

```text
go test ./internal/modules/identity -count=1 -> ok 58.548s (Postgres local 55433, amparius_app)
go build ./...                               -> exit 0
go vet ./internal/modules/identity/... ./cmd/api/... -> exit 0
npm test                                     -> node 70/70 + vitest 352/352 (34 arquivos)
npm run help:check                           -> HELP_OK: 34 páginas, índice 4376 B gzip
npm run build                                -> gate OK, entry app-6DLAOP4R.js
```

Bytes gzip (`dist/bundle-report.json`): app 19.566/30.000; **home-app 40.985/41.000 (15 B)**;
ativação 32.316/33.000; ajuda 4.157/6.000; financeiro 84.901/90.000; CSS 9.035/11.000. CSP do
Select igual (`sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`). `dist` com 82 arquivos,
746.984 B.

### Imagem e catálogo

- Construída **na VPS**, no worktree `/opt/amparius-staging-releases/build-61d3e96` (novo,
  `git worktree add --detach ... 61d3e96`), pelo Dockerfile do commit:
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=61d3e96`.
  Imagem `amparius-api:staging-61d3e96`, id
  `sha256:c3b1aec7089f0232ad90c2045138d48777e3cc61b24b892e81b24b45693c6a3a`, 9.800.618 B,
  linux/amd64, usuário `amparius`. `strings` do binário contém `61d3e96`.
- Catálogo **dentro da imagem**: `indexVersion=36`, 34 páginas, `erp-login` **versão 3**,
  `client-web-navegacao-modulos` **versão 6** com "todas as abas" na saída.

### Web (primeiro)

- Clássicos: `pack` de `61d3e96` em `classicos-src-61d3e96` (`COMMIT` + `SHA256SUMS`), `publish`
  com base `https://hml.amparius.com` → **11 conferências de disco OK e 7 de hash servido OK**.
  Backup `classicos.pre-61d3e96` (11 `PRESENTES`) e cópia `classicos.61d3e96`.
  `/auth-session.js` **18.896 B, sha256 `de40774fd6e2…e43af5`** (antes 15.377 B `19e85e38…`);
  `client-api.js`, `login.js`, `auth-catalog.js`, `route-guard.js`, `company-switch.js` e
  `company-switch-ui.js` idênticos aos de `b30c585`.
- `web.tar` 814.592 B, sha256 `fae0c3cc19f6ceb3dddb140566ee729589615a0c0c9fc308ee25ddabaaccc505`;
  anterior guardado em `web.tar.prev-E4AP6IAN` (sha256 `742e2cfb8898fa77…251be4`).
- `web-cutover.sh publish classicos-src-61d3e96`: `CLASSICOS OK 61d3e96…`, corte aplicado,
  **939 arquivos conferidos** pela conferência pública do próprio script (hash + bytes) e
  `/healthz` e `/readyz` 200. Terminou dentro do script, sem refazer manifest externo.
- Entry **`app-6DLAOP4R.js`**, CSS `app-83a41ace6a7f.css` (inalterado); `index.html` 1.531 B,
  sha256 `de6ffaaf52dae5389cb1fd2d53df407516a042c77434bdb564efe1a625dfb343`.
  `app.previous` guarda **`E4AP6IAN`**. Chunks mantidos: `ApprovalQueue-4CKDVHLQ.js` (15.404 B),
  `ParcelasPanel-ZJBQ5OOQ.js` (987 B), `PayablePanel-HNYSLRFD.js` (2.445 B),
  `financeiro-5CSGLJKZ.js` (49.767 B).

### API (depois, porta nova)

- `amparius-staging-api-live-61d3e96` em `127.0.0.1:18100`, `--network staging_default`,
  `--restart unless-stopped`, ambiente extraído de `b30c585` para
  `/root/.amparius-api-61d3e96.env` (0600, 20 linhas). Início `17:18:56Z`.
- `amparius-staging-api-live-b30c585` (18099) **preservada e no ar**.
- `/version`: `18100={"commit":"61d3e96"}`; `18099={"commit":"b30c585"}`.
- `/readyz` na 18100: `ready` com postgres, redis, rabbitmq e object_storage.

### Caddy (por último)

- Ativo antes: `96df4ccd…ccc7231` (16 `reverse_proxy` para 18099, 0 para 18098).
- Render a partir do ativo, só a porta: `fcb3bbde096d2a8fd83df2b5875051bbb466a20503e98da4424edb204f299966`
  (16 para 18100). `caddy validate` com a imagem pinada da borda: *Valid configuration*.
  `caddy-cutover.sh check` → `guardas OK`; `apply` com `EXPECTED_BUILD_COMMIT=61d3e96`; borda
  reiniciada. Anterior preservado em `pub-61d3e96/Caddyfile.previous`.

### Verificação (pela borda, sem token)

```text
/ = 200 ; entry app-6DLAOP4R.js ; 10 refs do index (/dist) todas 200 text/javascript
/dist/app-6DLAOP4R.js 200 16440 ; financeiro-5CSGLJKZ 200 49767 ; ApprovalQueue-4CKDVHLQ 200 15404
ParcelasPanel-ZJBQ5OOQ 200 987 ; PayablePanel-HNYSLRFD 200 2445
/client-api.js      200  32675  219334ec2baf
/login.js           200  12216  15a745324de9
/auth-catalog.js    200   4686  aae45f29535f
/auth-session.js    200  18896  de40774fd6e2   <- novo
/route-guard.js     200   2131  7d15f6c535e9
/company-switch.js  200   5492  315531ea56ee
/company-switch-ui.js 200 6496  06bd0b7bec02
/app/auth-session.js = 308 -> / (@legacy_app do Caddyfile; /app/* nao e servido por desenho)
/healthz 200 ; /readyz 200 ; /login.html 200 ; manager.amparius.com 200
/_dev/ 404 ; /painel/ 404 ; /v1/context 404
/v1/finance/approvals 401 ; /v1/finance/cash-sessions 401 ; /v1/help/index 401
/version 18100 = 61d3e96 ; 18099 = b30c585
goose celula 75 ; amparius_app rolsuper=f rolbypassrls=f ; amparius_control_app f/f ; goose control 4
5xx: 0 em 20 min nos logs de 61d3e96, b30c585 e da borda
help na imagem: 34 páginas, indexVersion 36, erp-login v3, navegacao v6
```

### Rollback (nada executado)

```sh
# 1) web volta ao E4AP6IAN
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback

# 2) clássicos voltam ao conjunto de 61d3e96 (os anteriores eram iguais, menos auth-session)
bash /opt/amparius-staging-releases/build-61d3e96/deploy/staging/web-classicos.sh rollback \
  61d3e96 /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462

# 3) Caddy volta ao 96df4ccd (16 upstreams para 18099)
PREVIOUS=/opt/amparius-staging-releases/pub-61d3e96/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # 96df4ccd… antes de aplicar
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz

# 4) API: a b30c585/18099 nunca saiu do ar; parar a nova
docker stop amparius-staging-api-live-61d3e96
```

Ordem de rollback: web e clássicos primeiro, Caddy depois (a API `b30c585` não emite 409, então
voltar a API antes do web deixa o web novo sem o par — sem regressão, mas o estado coerente é
web antigo + API antiga). Sem banco, sem migração. Não apagar `b30c585`, `61d3e96`, imagens ou
volumes.

### Não provado neste corte

- `GET /v1/help/index` e páginas de ajuda **pela borda com sessão** (sem token dão 401):
  34 páginas, `indexVersion 36`, `erp-login` v3 e navegação v6 provados dentro da imagem. — **NEEDS EVIDENCE**
- Duas abas reais no navegador (BroadcastChannel entre abas, throttle de aba em background,
  retomada após suspensão) e o 409 real contra a API publicada, com web e API no ar juntos. — **NEEDS EVIDENCE**
- Fallback de marcador em navegador sem BroadcastChannel (Safari < 15.4): não roda em jsdom
  nem foi testado em dispositivo. — **NEEDS EVIDENCE**
- UX "sair encerra todas as abas" com duas abas reais. — **NEEDS EVIDENCE**
- CI do GitHub não é gate.

## §7.18 Web `5CXHQG2B` — follow-up da sessão entre abas (S3hQIh2c, 13/12/2026)

Corte **só web**, sem API, sem migração e sem Caddy. A API `61d3e96` continua em
`127.0.0.1:18100` e o Caddy ativo é `fcb3bbde`. O `git diff 61d3e96..da40d77` não toca `cmd/`,
`internal/`, `migrations/` nem `deploy/staging/`: só `web/staging/` e `docs/`.

### Commits

| Commit | Conteúdo |
| --- | --- |
| `7e4094d` | restaura a sessão em novas abas e avisa sobre saída (web + `auth-session.js`) |
| `a981785` | registra a publicação da sessão entre abas em hml (§7.17) |
| `da40d77` | guia v7 da navegação (aviso "Sessão encerrada em outra aba") e índice 37 |

`main` = `origin/main` = `da40d77` antes e depois do corte. Parecer que liberou:
`docs/qa/s3hqih2c-followup-7e4094d-parecer.md` (MERGE LIBERADO, publicação SÓ WEB).

### Gate local (13/12/2026, sem CI do GitHub)

```text
npm test (padrão)                  -> node 70/70 + vitest 336/336, 19 skipped
                                     (title-detail: HookTimeoutError de 10 s — falha conhecida
                                     e pré-existente, igual em a981785)
npx vitest run --hookTimeout=120000 -> 34 arquivos, 355/355
npm run build                      -> Gate de bundle: OK, entry app-5CXHQG2B.js
npm run help:check                 -> HELP_OK: 34 páginas, índice 4365 B gzip (repo em 37)
```

Bytes gzip (`dist/bundle-report.json`): app 19.426/30.000; **home-app 40.845/41.000 (155 B)**;
ativação 32.176/33.000; ajuda 4.156/6.000; financeiro 84.901/90.000; CSS 9.035/11.000. CSP do
Select igual (`sha256-441z…`). `dist` com 82 arquivos, 746.631 B. Build reproduzido duas vezes com
o mesmo entry.

### Web (clássicos antes do corte)

O entry novo chama `window.AmpariusAuthSession.restoreSession` sem fallback: entry novo + clássico
velho deixa a tela em branco. Por isso os clássicos foram publicados **antes** do `dist`.

- Clássicos: `pack` de `da40d77` em `pub-da40d77/classicos-src-da40d77` (`COMMIT` +
  `SHA256SUMS`), `publish` com base `https://hml.amparius.com` → **11 conferências de disco OK e
  7 de hash servido OK**. Backup `classicos.pre-da40d77` e cópia `classicos.da40d77`.
  `/auth-session.js` **22.589 B, sha256 `d103ed1101e8…969d51`** (antes 18.896 B `de40774fd6e2…`);
  `client-api.js` (32.675 B `219334ec`), `login.js` (12.216 B `15a74532`), `auth-catalog.js`
  (4.686 B `aae45f29`), `route-guard.js` (2.131 B `7d15f6c5`), `company-switch.js` (5.492 B
  `315531ea`) e `company-switch-ui.js` (6.496 B `06bd0b7b`) idênticos aos de `61d3e96`.
- Primeira execução do `publish` gravou os 11 arquivos em disco mas não conseguiu conferir o hash
  servido (saída 4, `PUBLICADO_SEM_CONFERIR_SERVIDO`); o `verify` repetido deu **servido OK** nos
  7 arquivos. Nada foi republicado nessa repetição.
- `web.tar` 814.592 B, sha256 `d87f7b41fffc90d2…b1f297`; anterior guardado em
  `web.tar.prev-6DLAOP4R` (sha256 `fae0c3cc19f6ceb3…ccc505`).
- `web-cutover.sh publish classicos-src-da40d77`: `CLASSICOS OK da40d778a006b…`, corte aplicado,
  **975 arquivos conferidos** (hash + bytes) por dentro do próprio script, `/healthz` e `/readyz`
  200.
- Entry **`app-5CXHQG2B.js`** 16.033 B, sha256 `53a307d14607…f0250c48`; CSS
  `app-83a41ace6a7f.css` (45.045 B, inalterado); `index.html` 1.531 B, sha256
  `aa16a6b1a79a…1ef3bc61`. `app.previous` guarda **`6DLAOP4R`**. Chunks mantidos:
  `financeiro-5CSGLJKZ.js` (49.767 B), `ApprovalQueue-4CKDVHLQ.js` (15.404 B),
  `ParcelasPanel-ZJBQ5OOQ.js` (987 B), `PayablePanel-HNYSLRFD.js` (2.445 B).

### Verificação (pela borda, sem token)

```text
/ = 200 ; entry app-5CXHQG2B.js ; 10 refs do index (/dist, config.js, bfcache-reload.js) todas 200
/dist/app-5CXHQG2B.js 200 16033 ; app-83a41ace6a7f.css 200 45045
financeiro-5CSGLJKZ 200 49767 ; ApprovalQueue-4CKDVHLQ 200 15404
ParcelasPanel-ZJBQ5OOQ 200 987 ; PayablePanel-HNYSLRFD 200 2445
/client-api.js      200  32675  219334ec2baf
/login.js           200  12216  15a745324de9
/auth-catalog.js    200   4686  aae45f29535f
/auth-session.js    200  22589  d103ed1101e8   <- novo
/route-guard.js     200   2131  7d15f6c535e9
/company-switch.js  200   5492  315531ea56ee
/company-switch-ui.js 200 6496  06bd0b7bec02
/healthz 200 ; /readyz 200 (postgres, redis, rabbitmq, object_storage ok) ; /login.html 200
manager.amparius.com 200 ; /_dev/ 404 ; /painel/ 404 ; /v1/context 404 ; /manager/ 404 em hml
/v1/finance/approvals 401 (GET e POST) ; /v1/finance/cash-sessions POST 401 ; /v1/help/index 401
/version público 404 (rota não exposta pelo Caddy); direto na 18100 = {"commit":"61d3e96"}
goose célula 75 ; goose control 4 ; amparius_app super=f bypassrls=f ; amparius_control_app f/f
5xx: 0 desde o corte nos logs da borda e da API
help na imagem: 34 páginas, indexVersion 36 (o repo já está em 37 — sai no próximo build da API)
```

Dois POSTs de sonda (approvals e cash-sessions) responderam 000/timeout na primeira tentativa e
401 na repetição, ~1,3 s; os GETs e as demais rotas nunca falharam. Sem 5xx nos logs.

### Rollback (nada executado)

```sh
# 1) entry volta ao 6DLAOP4R
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback

# 2) clássicos voltam ao conjunto de 61d3e96 (só auth-session muda: 22.589 -> 18.896)
bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-classicos.sh rollback \
  da40d77 /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462
```

Os dois lados vão juntos: o `app.previous` guarda `6DLAOP4R` e o `classicos.pre-da40d77` guarda
`auth-session.js` de 18.896 B `de40774fd6e2…` na raiz e em `app/` (ambos conferidos por hash).
Reverter só um dos lados reproduz o mesmo estado quebrado que o parecer descreve. Sem Caddy, sem
API, sem banco: a API `61d3e96`/18100 e o Caddy `fcb3bbde` não foram tocados. Não apagar
`classicos.pre-da40d77`, `classicos.da40d77` nem imagens.

### Não provado neste corte

- Aba nova digitada em navegador real (sessionStorage vazio), com 1, 2 e 3 abas, e duas abas novas
  ao mesmo tempo. — **NEEDS EVIDENCE**
- Aviso "Sessão encerrada em outra aba" visível nos dois idiomas e o Sair vindo de aba em outra
  empresa. — **NEEDS EVIDENCE**
- F5 indo pelo refresh (não pelo handshake) com o clássico novo e `/login.html` legado aberto na
  mesma origem. — **NEEDS EVIDENCE**
- Guia v7 e índice 37 **pela borda**: o repositório está em 37, mas a imagem da API ainda serve
  `indexVersion 36` com 34 páginas. Sai no próximo build da API, como o Líder definiu. — pendência
  registrada, não é falha deste corte.
- `web-cutover.sh` continua fora do repositório (cartão F5); só o runbook e o script na VPS.
- CI do GitHub não é gate.

## §7.19 API `7977c42` — latência do caixa e instrumentação (H3NKEMrq, 14/12/2026)

Só API; sem web, sem migração. Parecer do Analista: aprovado em `7977c42`.

### Merge e imagem

- `main` antes `fa7694b`; branch `fix/cash-endpoints-latency` @ `7977c42` (a008b0c + 7977c42):
  PR #321, merge **`40a8412`** (árvore idêntica à de `7977c42`; 14 arquivos).
- Construída **na VPS** em worktree novo `/opt/amparius-staging-releases/build-7977c42`:
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=7977c42`.
  Imagem `amparius-api:staging-7977c42`, id
  `sha256:7e40faf3211c9b16e7996e8471dcf07ff736a844ef0c1309995fe8116bfd3594`, 9.802.814 B,
  amd64, usuário `amparius`; `docker build --check` sem avisos.
- Ajuda dentro da imagem: `indexVersion` **37** (a `61d3e96` tinha 36; o 37 vem de `da40d77`,
  guia v7 do aviso de sessão encerrada, que só tinha ido no web). Não é regressão.

### API e Caddy

- `amparius-staging-api-live-7977c42` em `127.0.0.1:18101`, `--network staging_default`,
  `--restart unless-stopped`; env em `/root/.amparius-api-7977c42.env` (0600), copiada de
  `61d3e96` + `API_METRICS_PORT=9100`. Início `13:21:07Z`.
- `61d3e96`/18100 **preservada e no ar**.
- Caddy ativo `/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`:
  antes `fcb3bbde096d2a8fd83df2b5875051bbb466a20503e98da4424edb204f299966` (16 para 18100),
  depois `d4a57954bb2d4d453e5ec481f09f30e6f9e9d7ba215533f53e2278d6137dcd65` (16 para 18101, 0 para
  18100). `caddy validate` OK; `caddy-cutover.sh check` → `guardas OK`; `apply` com
  `EXPECTED_BUILD_COMMIT=7977c42`. Corte `13:21:31Z`. Anterior em `pub-7977c42/Caddyfile.previous`.

### Verificação (pela borda)

```text
healthz/readyz 200 ; / 200 ; login.html 200 ; manager 200
/_dev/ 404 ; /painel/ 404 ; /v1/context 404 ; /metrics 404 ; /version 404 (nao expostos)
cash-sessions / approvals / help/index sem token = 401 ; POST login vazio = 400
/version 18101 = 7977c42 ; 18100 = 61d3e96
goose 75 ; amparius_app rolsuper=f rolbypassrls=f
5xx: 0 (api nova) ; 0 (borda, 5 min)
web publico igual a 5CXHQG2B: auth-session.js 22589 B d103ed11, client-api.js 32675 B 219334ec
```

### Observabilidade (coleta)

- **Log `http_request`** (JSON, 1 linha por requisição: method, route, status, bytes, duration_ms,
  tenant_id, request_id, trace_id): `docker logs amparius-staging-api-live-7977c42`.
- **Histograma `amparius_http_request_duration_seconds`** (labels method, route, status; mais
  `amparius_finance_cash_session_close_difference_total`): o listener `API_METRICS_PORT=9100`
  escuta **127.0.0.1 dentro do container** e **não é publicado no host** (a 9100 do host é do
  `node_exporter`, de outro projeto). Coleta:
  `docker exec amparius-staging-api-live-7977c42 wget -qO- http://127.0.0.1:9100/metrics`.
  Não exposto pelo Caddy.

### Rollback

```sh
R=/opt/amparius-staging-releases
PREVIOUS=$R/pub-7977c42/Caddyfile.previous
ACTIVE=$R/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # fcb3bbde... antes de aplicar
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
docker stop amparius-staging-api-live-7977c42   # opcional; 61d3e96/18100 nunca saiu do ar
```

Sem banco e sem web. Não apagar `61d3e96`, `7977c42`, imagens ou o dado de teste.

### Não provado

- Latência do caixa **logado** (login + `GET /v1/finance/cash-sessions` autenticado com
  `duration_ms`/histograma): sem sessão nesta execução. — **NEEDS EVIDENCE** (Testador).
- CI do GitHub não é gate.

### Medição servidor x Testador (H3NKEMrq, só leitura, 14/12/2026)

Fonte: logs `http_request` de `amparius-staging-api-live-7977c42` (18101), janelas UTC das séries
do parecer `docs/qa/hml-h3nkemrq-7977c42-2026-12-14.md`. `duration_ms` é inteiro (ms).

| Série | Rota | n | Servidor p50 / p95 / máx (ms) | Testador p50 / p95 (ms) | Status |
|---|---|---|---|---|---|
| 1 ativa (13:24:39) | lista | 11 | 58,0 / 89,0 / 90 | 176,9 / 271,5 | 200×11 |
| 1 | detalhe | 11 | 44,0 / 76,0 / 96 | 157,2 / 175,7 | 200×11 |
| 2 (~7 min, 13:31:48) | lista | 10 | 35,5 / 54,6 / 56 | 156,0 / 182,7 | 200×10 |
| 2 | detalhe | 10 | 40,0 / 83,2 / 103 | 159,6 / 248,4 | 200×10 |
| 3 (~2 min, 13:34:56) | lista | 10 | 28,0 / 40,2 / 47 | 145,9 / 248,1 | 200×10 |
| 3 | detalhe | 10 | 49,5 / 93,5 / 98 | 178,8 / 253,2 | 200×10 |

- Leitura: o servidor responde em ~28–58 ms (p50) e ≤103 ms (máx); a diferença de ~100–130 ms até
  o que o navegador mediu é rede/borda/TLS, fora do handler. A série 1 tem 11 linhas (uma
  requisição a mais na janela, provavelmente a carga da tela).
- Janela 13:24:30–13:45:00, rotas do caixa: 162 requisições = 200×159, 201×2, 409×1, **5xx 0**;
  todas as rotas da API na janela: 213 linhas, **5xx 0**.
- Histograma `amparius_http_request_duration_seconds` (porta 9100 interna, acumulado desde o
  início do contêiner), status 200:
  - lista: count 106, sum 5,552 s (média ~52 ms); ≤0,1 s: 97; ≤0,25 s: 106; 0 acima de 0,25 s.
  - detalhe `{id}`: count 42, sum 2,226 s (média ~53 ms); ≤0,1 s: 40; ≤0,25 s: 42.
  - `{id}/movements`: count 9, sum 0,623 s; ≤0,1 s: 7; ≤0,25 s: 9.
  - lista com 401 (smoke sem token): count 1.
- `amparius_identity_name_lookup_failed_total` = **0**.
- PII: as linhas do log têm só as chaves `bytes, duration_ms, level, method, msg, request_id,
  route, status, tenant_id, time, trace_id`; **0 ocorrências de `@`** (sem e-mail), `route` é o
  padrão (`{id}`), **0 `?`** (sem query string) e não há campo de nome. `tenant_id` é opaco.

## §7.20 API `29fdbc9` e web `V2QGQE3N` - F2 fatia 1 (#265, QHQ6ucNT): retomada de baixa a pagar e prévia oficial (14/12/2026)

Publicação em hml de `main` = `origin/main` = **`29fdbc95f4d08537289cbd795974f225f9f8a093`** (sem merge
novo: a Documentação já tinha feito o push). Sem migração e sem mudança de Caddyfile; a borda já
liberava as rotas usadas (aprovações com filtros `kind`/`subject_id`, leitura por id, decisão,
`settlement-preview`, `installments`, `payments`, `titles`); só o upstream mudou de porta.

### Gates locais (14/12/2026, sem CI do GitHub)

- Go: `go build ./...` e `go vet ./...` exit 0.
- PostgreSQL 16 descartável (`amparius-cicd-265-pg`, porta local 55436, `postgres:16-alpine`):
  `amparius_app` criado `NOSUPERUSER NOBYPASSRLS` (`rolsuper=f rolbypassrls=f`); `goose up` até
  **75**; RLS ativa em `finance.payment` e `finance.settlement` (`t`/`t`).
- `go test -count=1 -p 1 ./internal/modules/finance/... ./cmd/api/...`: PASS (finance 46,676s;
  cmd/api 4,446s).
- `go test ./... -count=1 -p 1` no mesmo banco: os pacotes da entrega passam; `fiscal`, `fiscal/nfse`,
  `outbox` e `party` falham com `permission denied for table tenant` (falta de grant de INSERT em
  `identity.tenant` no banco descartável; testes fora do diff, falha de ambiente pré-existente).
  Suíte completa não ficou verde; o escopo `finance`/`cmd/api` ficou.
- Web: `npm test` → check-ui-imports OK, **70/70** Node, **382/382** Vitest (35 arquivos);
  `npm run build` exit 0 → entry **`app-V2QGQE3N.js`** / CSS `app-0d50386027cf.css`, financeiro
  84,9/90,0 KB, ajuda 4,2/6,0 KB, CSS 9,0/11,0 KB, `Gate de bundle: OK`; `npm run help:check` →
  `HELP_OK: 35 páginas, índice 4511 bytes gzip, desktop validado pelo manifesto` (`index-version`
  40; ajuda com `erp-financeiro-aprovacoes` v7, contas-a-pagar v6, parcelas v6, contas-a-receber v2).
- `node --test web/control-plane/tests/*.test.mjs`: 73 passam; 18 falham só nos testes do
  `caddy-cutover.sh` (execução de shell no Windows); os testes de allowlist do Caddy (inclusive
  `settlement-preview` e `approvals`) passaram.

### Imagem e API (porta nova)

- Construída na VPS em worktree novo `/opt/amparius-staging-releases/build-29fdbc9` (commit
  `29fdbc95f4d08537289cbd795974f225f9f8a093`), pelo Dockerfile do commit:
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=29fdbc9`.
- `docker build --check`: `Check complete, no warnings found.`
- Imagem `amparius-api:staging-29fdbc9`, id
  `sha256:3e206654c7aa39da29d5071ec98971ac73746d29d1e6f51a7ca3879a8dfd3d6f`, **9.811.099 B**,
  `amd64/linux`, usuário `amparius`; binário contém `29fdbc9`; catálogo de ajuda dentro da imagem
  com `indexVersion` **40**.
- Contêiner `amparius-staging-api-live-29fdbc9` em `127.0.0.1:18103`, `--network staging_default`,
  `--restart unless-stopped`, env em `/root/.amparius-api-29fdbc9.env` (0600, cópia de `110ef8d`,
  com `API_METRICS_PORT=9100` apenas interno). `/version` = `{"commit":"29fdbc9"}`; `/readyz`
  `ready` com postgres, redis, rabbitmq e object_storage `ok`.
- `110ef8d`/18102 **preservada e no ar** para rollback; `7977c42`/18101 e `61d3e96`/18100 também
  não foram tocados.

### Caddy (só porta; rotas já liberadas desde a F1)

- Ativo antes: `511e5275c18dac19d2a536fccfb080e142b6f8cd1a4e5a3320bd9961a7962e94` (16 upstreams
  para 18102). Cópia em `/opt/amparius-staging-releases/pub-29fdbc9/Caddyfile.previous`.
- Ativo depois: `b108aa8d7ff2356fbef28f53520b6d36a9ddbe0089e7cfaa18ea5f216538f558` (16 upstreams
  para 18103, 0 para 18102); `caddy validate` → `Valid configuration`; `caddy-cutover.sh check` →
  `guardas OK`; `apply` com `EXPECTED_BUILD_COMMIT=29fdbc9`. Nenhuma rota `/_dev` exposta.

### Web (assets antes do HTML, com conferência pública)

- Clássicos: `web-classicos.sh pack` de `29fdbc9` em
  `pub-29fdbc9/classicos-src-29fdbc9`; `publish` com base `https://hml.amparius.com` → 11
  conferências de disco OK e 7 de hash servido OK. Único clássico alterado: `client-api.js`
  **33.424 B sha256 `456e09f35d2e…`** (antes 33.378 B `3710815d4201…`); demais inalterados.
  Backup `classicos.pre-29fdbc9` e cópia `classicos.29fdbc9` em `detalhe-usuario-3525462`.
- `web.tar` novo **205.801 B**, sha256 `87522ae7cd7d643a16614d4f6b8e4620c59a7e73a50dcdec5ca442ea519306af`
  em `pub-29fdbc9/web.tar` e `detalhe-usuario-3525462/web.tar`; anterior guardado em
  `detalhe-usuario-3525462/web.tar.prev-FCHZX6XG` (827.904 B `3a2b4b16afe8…`).
- Incidente corrigido no próprio corte: a primeira execução do `web-cutover.sh` leu o `web.tar`
  antigo que ainda estava em `detalhe-usuario-3525462` e republicou o entry F1 `FCHZX6XG`; o tar
  novo foi copiado para o caminho lido pelo script e o `publish` repetido. Corte final:
  `CLASSICOS OK 29fdbc95f4d08537289cbd795974f225f9f8a093`, `/healthz 200`, `/readyz 200`,
  **1068 arquivos conferidos** (hash + bytes).
- Entry **`app-V2QGQE3N.js`** (16.033 B, sha256 `4aa88f0eb36d482ebe61e4c83351c9284c63d02e0b97085f53bbd1cf5139aabe`),
  CSS `app-0d50386027cf.css` (45.090 B, sha256 `0d50386027cf86a9444bdec6ffdee794826ccafe88a1b06120452b5c75bb639d`),
  chunk do Financeiro `financeiro-YOKDIIJJ.js` (49.824 B, sha256 `23c613c1494f50dc9d559936fa8b6fce12bb103100c1bfaf6a0dd277eff4cb67`),
  `index.html` 1.531 B sha256 `35138e5e1f10e1e97f819756e5731f7b31057a355ac0ee0e7284f17188abc289`.
  `app.previous` guarda **`FCHZX6XG`**.

### Verificação (pela borda)

```text
/healthz 200 ; /readyz 200 ; / 200 ; /login.html 200 ; manager.amparius.com 200
/_dev/ 404 ; /painel/ 404 ; /v1/context 404 ; /metrics 404 ; /version 404
entry app-V2QGQE3N.js ; 9 preloads + CSS + entry = 200 text/javascript|text/css
/dist/financeiro-YOKDIIJJ.js 200 (sha confere com o build local)
client-api.js 200 33424 456e09f35d2e ; login.js 200 12216 15a745324de9
auth-catalog.js 200 4686 aae45f29535f ; auth-session.js 200 22589 d103ed1101e8
route-guard.js 200 2131 7d15f6c535e9 ; company-switch.js 200 5492 315531ea56ee
company-switch-ui.js 200 6496 06bd0b7bec02
approvals?kind=payment_release&subject_id=... 401 ; approvals/{id} 401
POST approvals/{id}/decision 401 ; settlement-preview 401 ; installments 401
POST payments 401 ; POST titles 401 ; /v1/help/index 401
18103 /version = 29fdbc9 ; 18102 /version = 110ef8d
goose 75 ; amparius_app rolsuper=f rolbypassrls=f ; RLS payment=t settlement=t
5xx na API nova: 0 (43 linhas http_request no momento da checagem)
```

### Rollback (nada executado)

```sh
# 1) web volta ao FCHZX6XG
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# 2) clássicos voltam ao conjunto de 110ef8d (client-api.js 33378 B 3710815d4201)
bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-classicos.sh rollback \
  29fdbc9 /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462
# 3) Caddy volta ao anterior (18102)
PREVIOUS=/opt/amparius-staging-releases/pub-29fdbc9/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # 511e5275c18dac19d2a536fccfb080e142b6f8cd1a4e5a3320bd9961a7962e94
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
# 4) API: a 110ef8d/18102 nunca saiu do ar; parar a nova é opcional
docker stop amparius-staging-api-live-29fdbc9
```

Sem banco a reverter (sem migração). Cópia do rollback também em
`/opt/amparius-staging-releases/pub-29fdbc9/ROLLBACK.txt`. Não apagar contêineres, imagens, backups,
dados de teste ou volumes.

### Observabilidade (coleta)

- Log `http_request` (JSON): `docker logs amparius-staging-api-live-29fdbc9 | grep '"msg":"http_request"'`.
- Métricas: `API_METRICS_PORT=9100` escuta só `127.0.0.1` dentro do contêiner, não publicado no
  host nem exposto pelo Caddy:
  `docker exec amparius-staging-api-live-29fdbc9 wget -qO- http://127.0.0.1:9100/metrics | grep amparius_http_request_duration_seconds`.

### Homologação em hml (14/12/2026)

**APROVADO COM RESSALVAS** pelo Testador de Homologação no parecer
`docs/qa/hml-ap-265-retomada-29fdbc9-2026-12-14.md`, com 10 prints e
`evidencias-tecnicas.md` em `docs/qa/evidencias/f2-265-29fdbc9/`: 8 itens
provados, item 10 provado com ressalva e item 6 parcial. A retomada pelo
solicitante, em nova aba e após recarga, a recusa 403 para outro operador
(`APPROVAL_REQUESTER_MISMATCH`), o 409 de aprovação já usada
(`APPROVAL_ALREADY_USED`), o selo de consumida no bloco de Contas a pagar, a
prévia ao alterar a data, a prévia 409 bloqueando o POST, o retry após 503
simulado no cliente com mesmo corpo e chave, a atualização de saldo e
histórico, o vínculo ao Caixa, a ausência de regressão em Contas a receber e a
ajuda índice 40 (guia contas-a-pagar v6) pela borda com token foram
observados no navegador autenticado.

Ressalvas registradas no parecer: (a) a fila/detalhe de Aprovações não indica
que o pedido já foi consumido, mantém a frase de repetir a baixa e, aberta
pela fila, só oferece “Ir para Parcelas” (o bloco de Contas a pagar é que
mostra “Aprovação consumida” e “Retomar baixa”); (b) a cobertura de
desconto/multa/juros reais na retomada ficou limitada em hml porque não há
regra de encargo de contas a pagar acessível no ambiente — a prévia retornou
zeros e `rule_id=null`; zero saldo e saldo insuficiente foram provados em hml,
e a composição com encargos/desconto foi validada em testes locais.

### Não provado em hml

- Prévia/retomada com desconto, multa ou juros reais: sem regra de encargo de
  contas a pagar em hml (prévia só com zeros e `rule_id=null`); validada em
  testes locais, não em hml.
- POST de retomada com 409 `FINANCE_CONFLICT` disparado pela UI: a tela
  bloqueou antes na prévia 409 com 0 POST; o 409 de POST foi provado por API.
- Mensagens de UI de `APPROVAL_REQUESTER_MISMATCH`/`APPROVAL_ALREADY_USED`/
  `APPROVAL_NOT_GRANTED` em corrida real de duas abas ou duas sessões; o
  bloqueio foi provado pela ocultação do botão e pela API.
- 503 real de infraestrutura/offline e replay idempotente no servidor após 201:
  a falha 503 foi simulada no cliente; o retry do diálogo preservou corpo e
  chave e gravou 1 pagamento.
- Escopo restrito por CNPJ na retomada, troca de empresa/CNPJ durante a
  retomada, duas abas disputando a mesma aprovação, sessão expirada no meio do
  diálogo, teclado completo/leitor de tela/largura estreita, lote de
  conferência na UI, isolamento entre tenants distintos, auditoria no browser
  e `duration_ms`/`/metrics`/logs no servidor (sem VPS).
- `go test ./...` completo não ficou verde por falha de grant de `identity.tenant` no banco
  descartável em módulos fora do diff (`fiscal`, `fiscal/nfse`, `outbox`, `party`); CI do GitHub
  não é gate.
- Runbook registrado no commit `20a9d55`, publicado na `main` junto com o parecer de hml.

## §7.21 API `a53d62a`, web `KJ7N25CQ` e 0076 - F2 fatia 2 (#269, xxTlZHo6): Pagamentos somente leitura (14/12/2026)

Publicação em hml de `main` = `origin/main` = **`a53d62ad6e8cf025a0b14f4ceb580cf3e34da345`**
no início do deploy; o Caddy foi versionado no commit ops **`c2f62c225fbe5e59d27bd5cca80d95d7b2e2b117`**
(`ops(caddy): libera pagamentos somente leitura na borda (#269)`), empurrado na `main` antes do corte.

### Gates locais (14/12/2026, sem CI do GitHub)

- Go: `go build ./...` e `go vet ./...` exit 0.
- PostgreSQL 16 descartável (`amparius-cicd-269-pg`, porta local 55437, `postgres:16-alpine`):
  `amparius_app` `NOSUPERUSER NOBYPASSRLS` (`f/f`); `goose up` até **76**; 0076 em 11,83 ms;
  índice `finance.payment_tenant_paid_idx` presente (`(tenant_id, paid_at, id)`).
- `go test -count=1 -p 1 ./internal/modules/finance/... ./cmd/api/...`: PASS (finance 47,750s;
  cmd/api 4,544s). A suíte completa `go test ./...` não foi repetida nesta fatia; na véspera
  falhou apenas fora do diff (`fiscal`, `fiscal/nfse`, `outbox`, `party`) por grant de
  `identity.tenant` no banco descartável.
- Web: `npm test` → check-ui-imports OK, **70/70** Node, **390/390** Vitest (36 arquivos);
  `npm run build` exit 0 → entry **`app-KJ7N25CQ.js`** / CSS `app-0d50386027cf.css`, financeiro
  90,0/90,0 KB (folga 0,0, gate OK), ajuda 4,2/6,0, CSS 9,0/11,0, `Gate de bundle: OK`;
  `npm run help:check` → `HELP_OK: 36 páginas, índice 4638 bytes gzip, desktop validado pelo
  manifesto` (`index-version` 43; guia `erp-financeiro-pagamentos` novo).
- Caddy: `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` **35/35**, incluindo
  `GET /v1/finance/payments`, `GET /v1/finance/payments/{uuid}`, manutenção do `POST` existente e
  fechamento de `payments/x`, `/extra`, `/` , PUT/PATCH/DELETE/POST no detalhe.

### Caddy (P2 de borda resolvido; commit `c2f62c2`)

- `deploy/staging/Caddyfile`: `/v1/finance/payments` incluído em `@finance_list` (GET) e
  `payments/<uuid>` incluído no regex de `@finance_detail` (GET). Nenhuma rota `/_dev`, nenhuma
  escrita nova; `POST /v1/finance/payments` continua no `@finance_create` como antes.
- Ativo antes: `b108aa8d7ff2356fbef28f53520b6d36a9ddbe0089e7cfaa18ea5f216538f558` (16 upstreams
  18103, sem GET payments). Cópia em `/opt/amparius-staging-releases/pub-a53d62a/Caddyfile.previous`.
- Ativo depois: `d4ff6551bd3cb5abc263b536231ba793a1576c6c9aac25c234a6e5953ff3dc13` (16 upstreams
  18104, `caddy validate` → `Valid configuration`, `guardas OK`, `apply` com
  `EXPECTED_BUILD_COMMIT=a53d62a`). `sed` do port e diff normalizado contra o repo `c2f62c2`:
  **coerente** (`caddy_repo_coerente=sim`, só a porta 18104 difere do repo 18082).

### Migração 0076 (forward-only) e backup

- Backup: `/opt/amparius-staging-backups/pre-a53d62a-f2-2-20261214T221901Z`:
  - `amparius.dump` 892.486 B sha256 `ed4b14b7528f32d83a608992df10318b17c584947442c8facd58bd6712ed332f`
  - `amparius_control.dump` 38.839 B sha256 `a1372cc5098b12ba2bfac2776bda203dcd2ccc2ba90895e57db1f1ee04b79610`
  - `SHA256SUMS`; `pg_restore --list` OK nos dois.
- `goose up-to 76` como `amparius` (runbook §7.4): `0076_finance_payment_paid_index.sql` em
  43,57 ms; **goose 76**; control 4; índice `payment_tenant_paid_idx` presente; `amparius_app`
  `rolsuper=f rolbypassrls=f`; RLS `t` em `installment`, `payment`, `settlement`, `title`.
  Migração só de índice aditivo; binário anterior segue compatível.

### Imagem e API (porta nova)

- Construída na VPS em worktree novo `/opt/amparius-staging-releases/build-a53d62a` (commit
  `a53d62ad6e8cf025a0b14f4ceb580cf3e34da345`):
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=a53d62a`.
- `docker build --check`: `Check complete, no warnings found.`
- Imagem `amparius-api:staging-a53d62a`, id
  `sha256:145b28fdd071bbed9ecd956b855b92edd0a1f1e1419e91d2e9d2763c77a81c6e`, **9.831.780 B**,
  `amd64/linux`, usuário `amparius`; binário contém `a53d62a`; ajuda dentro da imagem
  `indexVersion` **43**, **36** páginas.
- Contêiner `amparius-staging-api-live-a53d62a` em `127.0.0.1:18104`, `--network staging_default`,
  `--restart unless-stopped`, env `/root/.amparius-api-a53d62a.env` (0600, cópia de `29fdbc9`,
  `API_METRICS_PORT=9100` interno). `/version` = `{"commit":"a53d62a"}`; `/readyz` `ready`.
- `29fdbc9`/18103 **preservada e no ar** para rollback; demais contêineres e outros projetos
  intactos.

### Web (assets antes do HTML, com conferência pública)

- Clássicos: `web-classicos.sh pack` de `a53d62a` em `pub-a53d62a/classicos-src-a53d62a`;
  `publish` com base `https://hml.amparius.com` → 11 conferências de disco OK e 7 de hash servido
  OK. Único clássico alterado: `client-api.js` **34.431 B sha256 `e1f9d726bd2e…`** (antes
  33.424 B `456e09f35d2e…`); demais inalterados. Backup `classicos.pre-a53d62a` e cópia
  `classicos.a53d62a` em `detalhe-usuario-3525462`.
- `web.tar` novo **212.359 B**, sha256 `4d91415c87254625aa74b3137eca50865190e549043e9ec3aa63962b0b64eed2`
  em `pub-a53d62a/web.tar` e `detalhe-usuario-3525462/web.tar`; anterior guardado em
  `detalhe-usuario-3525462/web.tar.prev-V2QGQE3N`.
- Corte: `CLASSICOS OK a53d62ad…`, `/healthz 200`, `/readyz 200`, **1123 arquivos conferidos**
  (hash + bytes).
- Entry **`app-KJ7N25CQ.js`** (16.033 B, sha256 `795958ffc3867d356a4a756883f2261919f19ec0434b251d8b57ea0732522b40`),
  CSS `app-0d50386027cf.css`, chunk do Financeiro `financeiro-NILZWEHE.js` (52.921 B, sha256
  `2df421726d24e12809828e18fecb3eebe5ddb3876bc3b1c1a5cf9c9b3f286bf4`), `index.html` 1.531 B sha256
  `c483f34ef6b5bb3e971e74babb50ab9e3f4747162dfa62d527d7e046ccb15a88`. `app.previous` guarda
  **`V2QGQE3N`**.

### Verificação (pela borda)

```text
/healthz 200 ; /readyz 200 ; / 200 ; /login.html 200 ; manager.amparius.com 200
/_dev/ 404 ; /_dev/finance/payments 404 ; /painel/ 404 ; /v1/context 404 ; /metrics 404 ; /version 404
entry app-KJ7N25CQ.js ; 9 preloads + CSS + entry = 200 text/javascript|text/css
/dist/financeiro-NILZWEHE.js 200 (sha confere com o build local)
client-api.js 200 34431 e1f9d726bd2e ; login.js 200 12216 15a745324de9
auth-catalog.js 200 4686 aae45f29535f ; auth-session.js 200 22589 d103ed1101e8
route-guard.js 200 2131 7d15f6c535e9 ; company-switch.js 200 5492 315531ea56ee
company-switch-ui.js 200 6496 06bd0b7bec02
GET /v1/finance/payments?paid_from=...&paid_to=...&limit=10 sem token = 401
GET /v1/finance/payments/{uuid} sem token = 401
POST /v1/finance/payments sem token = 401
GET /v1/finance/payments/x = 404 ; GET /v1/finance/payments/{uuid}/extra = 404
GET /v1/finance/approvals / titles / cash-sessions sem token = 401 ; help/index = 401
18104 /version = a53d62a ; 18103 /version = 29fdbc9
goose 76 ; control 4 ; amparius_app rolsuper=f rolbypassrls=f
RLS installment/payment/settlement/title = t ; índice payment_tenant_paid_idx presente
Caddy ativo d4ff6551… (16 upstreams 18104, 0 para 18103) ; anterior b108aa8d…
5xx na API nova: 0 (25 linhas http_request no momento da checagem)
```

### Rollback (nada executado)

Cópia em `/opt/amparius-staging-releases/pub-a53d62a/ROLLBACK.txt`.

```sh
# 1) web volta a V2QGQE3N
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# 2) clássicos voltam ao conjunto de 29fdbc9 (client-api.js 33424 B 456e09f35d2e)
bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-classicos.sh rollback \
  a53d62a /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462
# 3) Caddy volta ao anterior (18103, sem GET payments)
PREVIOUS=/opt/amparius-staging-releases/pub-a53d62a/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # b108aa8d7ff2356fbef28f53520b6d36a9ddbe0089e7cfaa18ea5f216538f558
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
# 4) API: a 29fdbc9/18103 nunca saiu do ar; parar a nova é opcional
docker stop amparius-staging-api-live-a53d62a
```

Banco: a 0076 é só índice aditivo e o binário anterior funciona nela; não é preciso down.
Backup em `/opt/amparius-staging-backups/pre-a53d62a-f2-2-20261214T221901Z`.

### Observabilidade (coleta)

- Log `http_request` (JSON): `docker logs amparius-staging-api-live-a53d62a | grep '"msg":"http_request"'`.
- Métricas: `API_METRICS_PORT=9100` só em `127.0.0.1` dentro do contêiner:
  `docker exec amparius-staging-api-live-a53d62a wget -qO- http://127.0.0.1:9100/metrics | grep amparius_http_request_duration_seconds`.

### Homologação em hml (14/12/2026)

**APROVADO COM RESSALVAS** pelo Testador de Homologação no parecer
`docs/qa/hml-pagamentos-269-a53d62a-2026-12-14.md`, com 11 prints e
`evidencias-tecnicas.md` em `docs/qa/evidencias/f2-269-a53d62a/`: 8 itens
provados, item 7 provado parcial (limpeza de filtros/cursor/remontagem ok;
ocultação de dados da empresa anterior não distinguível com os perfis
disponíveis) e item 6 provado com limitação de fixture (restrito vê só a
Filial e recebe 404 na Matriz; não há em hml pagamento legado com
`company_id:null`). No navegador autenticado foram observados: aba sem “em
breve”, filtros civis inclusivos/método/direção/empresa coerentes com a API,
cursor de 102 itens sem duplicar/pular, detalhe com composição do settlement
e legado sem settlement, somente leitura, escopo restrito, troca de empresa
remontando a lista, teclado/foco lista↔detalhe, ajuda índice 43/guia
pagamentos v2 e 0 erro JS/CSP/5xx/429 na janela final.

Ressalvas/limitações aceitas pelo Líder: (a) `GET /v1/finance/payments/nao-e-uuid`
responde 404 vazio na borda em vez de 400 `VALIDATION_ERROR` do contrato
(cartão de follow-up); (b) lista de 100 itens com ~98 KB e 284–816 ms em carga
fria (cartão de performance/observação); (c) filtro Empresa com UUID cru e
detalhe omitindo referência/sessão/conta (P3-2/P3-3 já em cartões); (d) ausência
de usuário restrito multiempresa em hml (backend já provou o escopo; anotado
como limitação); (e) ausência de fixture em hml para legado sem CNPJ e para
composição com encargos/desconto não-zero (backend cobre localmente; anotado
como limitação de ambiente).

### Não provado em hml

- Pagamento legado com `company_id:null`: não existe fixture em hml; coberto
  apenas no teste local do backend.
- Composição com multa/juros/desconto/principal abatido não-zero: todos os
  pagamentos de hml têm encargos zero e `rule_id:null`; a tela exibiu os campos
  com zeros.
- Ocultação de dados da empresa anterior na troca de empresa: provado que
  filtros/cursor são descartados e há novo GET; falta perfil restrito
  multiempresa em hml.
- Estados 401/403/503/offline na UI foram simulados interceptando a leitura no
  cliente; 404 foi real na API/UI restrita; 400 só foi validado por API.
- Clique duplo concorrente em “Carregar mais”, responsividade em largura
  estreita, leitor de tela, navegação completa por Tab nos filtros, regressão
  completa das demais abas, es-419 e logs/`duration_ms`/`/metrics` no servidor
  (sem VPS).
- `go test ./...` completo não foi repetido (ver §7.20 para as falhas de ambiente fora do diff);
  CI do GitHub não é gate.
- Runbook registrado no commit `558ac1d`, publicado na `main` junto com o parecer de hml.

## §7.22 API `629dcc7`, web `HKBHQM5O` e 0077 - F2 fatia 3 (#284, 996WOQIJ): estorno auditado de baixa (15/12/2026)

Publicação em hml de `main` = `origin/main` = **`629dcc7844c43250a7bad89e4645609bfacfc731`**
(backend `64de790` + frontend/docs `629dcc7`). Sem alteração de Caddy além do próprio commit
(rota `POST /v1/finance/payments/{uuid}/reversal` já entrou em `@finance_action` no `64de790`;
allowlist 42/42).

### Gates locais (15/12/2026, sem CI do GitHub)

- Go: `go build ./...` e `go vet ./...` exit 0.
- PostgreSQL 16 descartável (`amparius-cicd-284-pg`, porta local 55438, `postgres:16-alpine`):
  `amparius_app` `NOSUPERUSER NOBYPASSRLS` (`f/f`); `goose up` até **77**; 0077 em 109,4 ms
  (descartável); `finance.payment_reversal` com RLS `t`.
- `go test -count=1 -p 1 ./internal/modules/finance/... ./internal/modules/identity/... ./cmd/api/...`:
  PASS (finance 60,968s; identity 61,165s, incluindo `TestMigration0077BackfillFinanceReversePaymentP3`;
  cmd/api 4,349s).
- Caddy: `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` **42/42**.
- Ajuda: `npm run help:check` → `HELP_OK: 37 páginas, índice 4795 bytes gzip, desktop validado pelo
  manifesto` (`index-version` 45).
- Web: `npm test` → check-ui-imports OK, **70/70** Node, **413/413** Vitest (36 arquivos);
  `npm run build` exit 0 → entry **`app-HKBHQM5O.js`** / CSS `app-bc81a9f0bb36.css`, financeiro
  75,5/90,0 KB, CSS 9,1/11,0 KB, `Gate de bundle: OK`.

### Migração 0077 (forward-only) e backup

- Backup: `/opt/amparius-staging-backups/pre-629dcc7-f2-3-20261215T030922Z`:
  - `amparius.dump` 908.073 B sha256 `89203d9e178efa411272b0ea939474a725dc37c5e8f0c430deb70cc871446b7e`
  - `amparius_control.dump` 38.839 B sha256 `322900da6eaec019570ff3de609d27824deb18eab235cc36aff0acc633a77c0d`
  - `SHA256SUMS`; `pg_restore --list` OK nos dois.
- `goose up-to 77` como `amparius` (runbook §7.4): `0077_finance_payment_reversal.sql` em
  **255,19 ms**; **goose 77**; control 4; `finance.payment_reversal` com RLS `t` (20 colunas);
  `finance:reverse_payment` concedida a owner/admin (`6` linhas em `identity.group_permission` nos
  tenants existentes); `amparius_app` `rolsuper=f rolbypassrls=f`.
- A 0077 cria tabela/gatilhos/backfill; o binário anterior (`a53d62a`) ignora a tabela nova.

### Imagem e API (porta nova)

- Construída na VPS em worktree novo `/opt/amparius-staging-releases/build-629dcc7` (commit
  `629dcc7844c43250a7bad89e4645609bfacfc731`):
  `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=629dcc7`.
- `docker build --check`: `Check complete, no warnings found.`
- Imagem `amparius-api:staging-629dcc7`, id
  `sha256:cb1605d233d9a30235b33d52ee369428f67fbedb6178eb92d5c357a3a7438f`, **9.852.475 B**,
  `amd64/linux`, usuário `amparius`; binário contém `629dcc7`; ajuda dentro da imagem
  `indexVersion` **45**, **37** páginas.
- Contêiner `amparius-staging-api-live-629dcc7` em `127.0.0.1:18105`, `--network staging_default`,
  `--restart unless-stopped`, env `/root/.amparius-api-629dcc7.env` (0600, cópia de `a53d62a`,
  `API_METRICS_PORT=9100` interno). `/version` = `{"commit":"629dcc7"}`; `/readyz` `ready`.
- `a53d62a`/18104 **preservada e no ar** para rollback; demais contêineres e outros projetos intactos.

### Caddy (rota do estorno veio no commit da API)

- Ativo antes: `d4ff6551bd3cb5abc263b536231ba793a1576c6c9aac25c234a6e5953ff3dc13` (16 upstreams
  18104). Cópia em `/opt/amparius-staging-releases/pub-629dcc7/Caddyfile.previous`.
- Ativo depois: `689f043a2bb7f121a7fd113f2dc7d0fa12849188f53ac8aae3e63acf071545d6` (16 upstreams
  18105; `@finance_action` com `payments/<uuid>/reversal`; GET payments/detalhe mantidos);
  `caddy validate` → `Valid configuration`; guardas OK; `apply` com `EXPECTED_BUILD_COMMIT=629dcc7`;
  coerente com o Caddyfile do commit (`caddy_repo_coerente=sim`).

### Web (assets antes do HTML, com conferência pública)

- Clássicos: `web-classicos.sh pack` de `629dcc7` em `pub-629dcc7/classicos-src-629dcc7`;
  `publish` com base `https://hml.amparius.com` → 11 de disco OK e 7 de hash servido OK.
  Único clássico alterado: `client-api.js` **34.872 B sha256 `6697ce8d57c9…`** (antes 34.431 B
  `e1f9d726bd2e…`); demais inalterados. Backup `classicos.pre-629dcc7` + cópia `classicos.629dcc7`.
- `web.tar` novo **220.969 B**, sha256 `6ed0203788e431d034d4ce54006780245e969e029643971049f41953166ec9c3`
  em `pub-629dcc7/web.tar` e `detalhe-usuario-3525462/web.tar`; anterior guardado em
  `detalhe-usuario-3525462/web.tar.prev-KJ7N25CQ`.
- Corte: `CLASSICOS OK 629dcc78…`, `/healthz 200`, `/readyz 200`, **1181 arquivos conferidos**.
- Entry **`app-HKBHQM5O.js`** (16.033 B, sha256 `f31f972756b017c6faf315f825816fbdfd04926abf3ad96b4a2d0ac916f70921`),
  CSS `app-bc81a9f0bb36.css`, chunk do Financeiro `financeiro-DZ7ZRBC7.js` (19.311 B, sha256
  `4d86b5bbb99aff26b6fd82a0c9bf6a71a1798d7891fff26684fee71ddea8de1a`), `index.html` 1.531 B sha256
  `373ecdc26afbe600694608fe348b1fe73647f7ba0bb8722bf15254399b1bc8d1`. `app.previous` guarda
  **`KJ7N25CQ`**.

### Verificação (pela borda)

```text
/healthz 200 ; /readyz 200 ; / 200 ; /login.html 200 ; manager.amparius.com 200
/_dev/ 404 ; /_dev/finance/payments 404 ; /painel/ 404 ; /v1/context 404 ; /metrics 404 ; /version 404
entry app-HKBHQM5O.js ; 9 preloads + CSS + entry = 200 text/javascript|text/css
/dist/financeiro-DZ7ZRBC7.js 200 (sha confere com o build local)
client-api.js 200 34872 6697ce8d57c9 ; demais classicos com hashes inalterados
POST /v1/finance/payments/{uuid}/reversal sem token = 401
GET /v1/finance/payments/{uuid}/reversal = 404 ; POST .../reversal/extra = 404 ; POST .../reversal/ = 404
GET /v1/finance/payments / payments/{uuid} / approvals / titles / help/index sem token = 401
POST /v1/finance/payments sem token = 401
18105 /version = 629dcc7 ; 18104 /version = a53d62a
goose 77 ; control 4 ; payment_reversal RLS=t ; amparius_app f/f ; reverse_payment 6 linhas
Caddy ativo 689f043a… (16 upstreams 18105) ; anterior d4ff6551… ; 5xx na API nova = 0
```

### Smoke autenticado do estorno e ausência de note nos logs

Feito pela borda em hml com o usuário de teste owner do tenant T
(`demo.semempresa1210t@example.com`, empresa `QA Matriz 1210 T`), criando dados fictícios novos
(permitido, não apagar): título `01a277b1-8f1b-785e-9562-a9a881174bc3` (R$ 123,45, a receber,
"SMOKE 284 FICTICIO estorno auditado"), parcela `01a277b1-8f24-7117-80b2-32d34bd95d33`,
pagamento `01a277b1-9110-71a0-95d9-d9c6f5a8b112`, estorno
`01a277b1-91fb-7ddd-a68b-a1912c9796ab`.

```text
login 200 ; permsHasReverse=true
title 201 ; installments 200 n=1 ; payment 201
reversal 201 (reason_code=outro, note única de teste) sem campo note na resposta
repetição do estorno com outra chave/note única = 409 REVERSAL_ALREADY_EXISTS, sem campo note
GET payment = 200, reversed=true, reversal presente, sem campo note
logs http_request da API nova: notas únicas OK e ERR = 0 ocorrências cada (sucesso/falha)
5xx = 0
```

### Rollback (nada executado)

Cópia em `/opt/amparius-staging-releases/pub-629dcc7/ROLLBACK.txt`.

```sh
# 1) web volta a KJ7N25CQ
cd /opt/amparius-staging-releases/detalhe-usuario-3525462 && bash web-cutover.sh rollback
# 2) clássicos voltam ao conjunto de a53d62a (client-api.js 34431 B e1f9d726bd2e)
bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-classicos.sh rollback \
  629dcc7 /opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview \
  /opt/amparius-staging-releases/detalhe-usuario-3525462
# 3) Caddy volta ao anterior (18104, sem POST reversal)
PREVIOUS=/opt/amparius-staging-releases/pub-629dcc7/Caddyfile.previous
ACTIVE=/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile
sha256sum "$PREVIOUS"   # d4ff6551bd3cb5abc263b536231ba793a1576c6c9aac25c234a6e5953ff3dc13
cat "$PREVIOUS" > "$ACTIVE" && docker restart amparius-staging-https
curl -fsS https://hml.amparius.com/healthz
# 4) API: a a53d62a/18104 nunca saiu do ar; parar a nova é opcional
docker stop amparius-staging-api-live-629dcc7
```

Banco: a 0077 cria `finance.payment_reversal`, gatilhos e backfill de `finance:reverse_payment`; o
binário anterior ignora a tabela nova. Restore pelo backup acima ou `goose down-to 76` somente com
ordem explícita.

### Observabilidade (coleta)

- Log `http_request` (JSON): `docker logs amparius-staging-api-live-629dcc7 | grep '"msg":"http_request"'`.
- Métricas: `API_METRICS_PORT=9100` só em `127.0.0.1` dentro do contêiner:
  `docker exec amparius-staging-api-live-629dcc7 wget -qO- http://127.0.0.1:9100/metrics | grep amparius_http_request_duration_seconds`.

### Homologação em hml (15/12/2026)

**APROVADO COM RESSALVAS** pelo Testador de Homologação no parecer
`docs/qa/hml-estorno-284-629dcc7-2026-12-15.md`, com 9 prints e
`evidencias-tecnicas.md` em `docs/qa/evidencias/estorno-284-629dcc7/`: os 6
blocos do roteiro foram executados em navegador autenticado e por API. Foram
provados permissão própria (`finance:reverse_payment`), diálogo (motivo, nota,
estimativa de saldo/situação, offline, confirmação), estorno feliz com selo e
motivo/data em São Paulo sem reload, saldos/status líquidos em AR e AP,
histórico do título preservado, LIFO (`409 REVERSAL_NOT_LATEST`), `409
REVERSAL_ALREADY_EXISTS`, `409 REVERSAL_CASH_SESSION_IN_BATCH`, `409
IDEMPOTENCY_CONFLICT`, retry após 503 preservando chave/corpo, Caixa aberto
líquido, snapshot de Caixa fechado intacto, ajuda índice 45/guia de estorno v2
e console/CSP limpos com 0 5xx/429 na janela.

Ressalvas baixas: divergência de nomenclatura do valor estornado entre
endpoints (`reversed_cents` em `GET /payments` versus
`payment_amount_reversed_cents` no POST e em `GET /titles/{id}/settlements`) —
esclarecida por nota no contrato `finance-titles-payments-v1.md`; guia de
estorno dizia “Parcialmente pago” onde a tela mostra “Parcial” — corrigido no
guia v3 (índice 46); baixa legada sem settlement continua fora do histórico do
título (documentado, não bloqueante).

### Não provado em hml

- Estorno real de baixa legada sem settlement: não executado para não alterar
  dados de demonstração pré-existentes; o caminho é coberto por contrato e
  testes locais do backend.
- Estorno com composição não-zero (multa/juros/desconto/principal abatido sem
  pagamento): hml não tem regra de encargo ativa; todas as composições foram
  zero.
- Escopo restrito por CNPJ no estorno: não há em hml usuário restrito com
  `finance:reverse_payment`; 404 de pagamento existente fora do escopo não foi
  provado. O 404 de UUID inexistente e o 403 sem permissão foram provados.
- Estados 401/403/404/409-FINANCE_CONFLICT/503 na UI dentro do diálogo foram
  simulados no cliente; o 409 de lote ativo foi real apenas na API. Isolamento
  entre tenants distintos, leitor de tela, largura estreita, regressão completa
  das demais telas e `audit.log`/outbox/`/metrics` no servidor não foram
  exercitados nesta rodada.
- A ausência de `note` nos logs foi confirmada no caminho de sucesso e falha;
  não em todos os códigos de erro possíveis.
- `go test ./...` completo não foi repetido (ver §7.20 para falhas de ambiente fora do diff); CI
  do GitHub não é gate.
- Runbook registrado no commit `ad6094d`, publicado na `main` junto com o parecer de hml.

## §7.23 API `7dfc46d` e web `IWSRT2II` - F2 fatia 4 (#270): exportação CSV de Pagamentos (15/12/2026)

Publicado em hml. Sem migration nova (goose 77). Commit ordenado: `7dfc46d` (main = origin/main).

**Gates locais (sem CI do GitHub):** go build/vet OK; go test finance/platform-http/cmd-api PASS em Postgres 16 descartável (schema 77, amparius_app rolsuper=f rolbypassrls=f); allowlist Caddy 50/50; web Node 70/70, Vitest 421/421 (1ª execução teve 2 arquivos falhos intermitentes, não reproduzidos); build OK, entry `app-IWSRT2II.js`, CSS `app-bc81a9f0bb36.css`, HELP_OK 37 páginas.

**Backup:** `/opt/amparius-staging-backups/pre-7dfc46d-f2-270-20261215T052155Z` — amparius.dump 942.577 B sha256 `ad51372fdf5023527846da41059d1c06da164092a4871d790498e7c7ab0e1811`; amparius_control.dump 38.839 B sha256 `7d964a67b5a21e31f0643c7f448b504f8ff1252a2604e5572f4801072d0e51bb`.

**Imagem:** `amparius-api:staging-7dfc46d` (`sha256:584bb363…2569914`, 9.867.529 B, linux/amd64, user amparius), `docker build --check` sem avisos. Contêiner `amparius-staging-api-live-7dfc46d` em 127.0.0.1:18106; 629dcc7/18105 mantido para rollback.

**Caddy:** ativo `689f043a…545d6` -> `d2fcc922f0783902134f18ab2db31b7f6d81bc2fca360ffb601573215ca25170`; única mudança: `/v1/finance/payments/export.csv` no matcher `@finance_list` (GET). **Web:** web.tar sha256 `7f9d154643695ce790bae25e79271b1ddc37fff23bd58748ae0d9a845782bfcf`; clássicos 7dfc46d 7/7 servidos; anterior HKBHQM5O.

**Smoke pela borda (hml):** sem token 401; token inválido 401; POST 404; `limit`/`cursor`/parâmetro desconhecido/`paid_from>paid_to` 400; completo 200 com BOM, `;`, CRLF, 39 colunas, `X-Export-Generated-At`, `Content-Disposition: attachment; filename="pagamentos-2026-12-15.csv"`, `no-store`; fórmulas neutralizadas (apóstrofo); `?method=pix` 1 linha; usuário sem `finance:read` (grupo FICTICIO) 403 `PERMISSION_DENIED`. healthz/readyz/`/`/login.html/manager 200; `/_dev/`, `/painel/`, `/v1/context`, `/metrics`, `/version` 404; entry/CSS/chunk 200; `/app/help/index.json` 200.

**Logs/auditoria:** 0 ocorrências de MARCADOR/REF270/FICT270/FORMULA nos logs e em `audit.log`; `finance.payments.exported` com `row_count`, filtros e escopo, sem nome/referência.

**WriteTimeout 15 s (item P3):** com 100.003 pagamentos FICTICIO no tenant (carga por SQL com `session_replication_role=replica`, pois o gatilho de saldo bloqueia duplicatas), o export é cortado em ~15 s mesmo para leitor rápido (33.295.794 B, 93.801 linhas, curl 92 INTERNAL_ERROR pela borda); leitor lento direto: curl 18 após 20.448.593 B. O corte é visível ao cliente (erro de transferência, sem fechamento limpo), gera `http_export_aborted stage=flush` (3 logs) e a métrica `amparius_http_export_aborted_total{route,stage="flush"} 3`, sem auditoria de sucesso. **Conclusão: exportações grandes (~>30 MB / dezenas de milhares de linhas) não completam em hml; manter P3 aberto (aumentar prazo por rota via ResponseController ou paginar o export).**

**Dados FICTICIO criados (mantidos):** tenant `01a2782f-17cf-7bb5-99db-783849f8d76c`, empresa `01a2782f-17d1-7a2e-b32d-beba371ad176` (CNPJ 11.444.777/0001-61), 2 partes, 3 títulos, 3 baixas + 100.000 baixas `FICT270 BULK n`; tenant órfão `01a2782d-c311-7f02-8c85-f4c75d411264`; grupo `fict270_semfin_*` e usuário `smoke270c.*.ficticio@example.com`.

**Rollback:** `/opt/amparius-staging-releases/pub-7dfc46d/ROLLBACK.txt` (web-cutover rollback; web-classicos rollback 7dfc46d; restaurar `Caddyfile.previous` sha `689f043a…545d6` e `docker restart amparius-staging-https`; parar 7dfc46d opcional). Sem down de banco.

**Não provado:** UI no navegador (botão Exportar CSV, download real, ajuda/guia, console/CSP) e nome de arquivo no navegador.

## §7.24 API `a8f4133` - #335: prazo de escrita por lote e teto de 5 min no export CSV de pagamentos (15/12/2026)

Só API (imagem `amparius-api:staging-a8f4133`, `sha256:cc53fe0a0b3b57d019139a9ba80d48ce3d6249502f2c9595051cb947a8ed3911`, 9.869.613 B, linux/amd64, user amparius, `docker build --check` sem avisos). Web `IWSRT2II`, índice de ajuda 47 e goose 77 inalterados. Contêiner `amparius-staging-api-live-a8f4133` em 127.0.0.1:18107; 18106 (7dfc46d) mantido para rollback.

**Gates locais:** build/vet OK; `go test` finance (111,9 s), platform/http e cmd/api PASS em Postgres 16 descartável (schema 77).
**Backup:** `/opt/amparius-staging-backups/pre-a8f4133-335-20261215T114241Z` (amparius.dump 3.202.150 B sha256 `a9bcee12…e948`; amparius_control.dump 38.839 B sha256 `4cbe8787…c598`; restore --list 1360 e 114 linhas).
**Caddy:** ativo `d2fcc922…5170` -> `1c2e172b7722ff2d0c04f0a479f09c23ec67ef819fdad0180a74f5bdacfb8ffc` (16 upstreams 18107; Caddyfile do repo usa 18082 como porta de referência, então o render é 18082->18107). Sem timeout de resposta/escrita no Caddyfile (grep vazio); caddy 2.10.2 sem limite padrão de escrita.
**Incidente:** a 1ª tentativa de corte renderizou 18106->18107 sobre o arquivo do repo (que não tem 18106): upstreams ficaram 18082, rotas de API 404 por ~1-2 min; rollback imediato ao hash d2fcc922 (export sem token voltou a 401), refeito com render correto. Lição: o script caddy-cutover.sh só serve quando CUR_PORT é a porta de referência do repo.
**Smoke pela borda:** sem token 401; healthz/readyz/`/`/login.html/manager 200; `/_dev/`, `/painel/`, `/v1/context`, `/metrics`, `/version` 404; export completo 200, 35.490.753 B, 100.004 linhas, BOM, CRLF final, 39 colunas, 18,5 s (leitor normal) e 33,6 s (1 MB/s, acima dos 15 s antigos), mesmo sha256 `9fe90aa1…04ed`. Logs: 21 INFO, 0 WARN/ERROR, 0 `http_export_aborted`, métrica sem série; auditoria 6 `finance.payments.exported`, max row_count 100003, 0 vazamento. Índice de ajuda: indexVersion 47, manifest idêntico ao do 7dfc46d.
**Acesso do Testador:** owner FICTICIO `testador.ficticio335@example.com` (tenant `01a2782f-17cf-7bb5-99db-783849f8d76c`); senha só em `/root/.amparius-testador335.cred` (0600) na VPS.
**Rollback:** `/opt/amparius-staging-releases/pub-a8f4133/ROLLBACK.txt` (restaurar Caddyfile.previous sha `d2fcc922…5170` + restart da borda).
**Homologação em hml (Testador de Homologação, 15/12/2026) — APROVADO COM RESSALVAS P3:** parecer `docs/qa/hml-csv-335-a8f4133-2026-12-15.md` e 5 evidências em `docs/qa/evidencias/csv-335-a8f4133/`. Export real no tenant FICTICIO (100.003 pagamentos): 18,2 s, 35.490.753 B, íntegro (sha256 `9fe90aa1…04ed` idêntico ao smoke), 100.004 linhas, 39 colunas, BOM e CRLF; ajuda servida índice 47 (guia Pagamentos v5); 0 erros JS/CSP/console e 0 5xx/429 reais na janela; usuário sem `finance:read` não vê nem aciona o export. Ressalvas P3: sem indicador de progresso/tamanho em export longo; texto de interrupção ambíguo ("Se houver um arquivo, ele pode estar incompleto."); chave crua `errors.AUTH.NO_PERMISSION` no login de usuário sem permissão (fora da #335). Gaps de documentação tratados nesta entrega: guia Pagamentos v6 (índice 48) cita a exportação no propósito e os limites/interrupção; contrato ajustado.
**Limites registrados:** teto total de 5 min contados após a validação dos filtros (o contexto da exportação começa no handler, antes da primeira consulta, não no início da requisição); cada escrita tem até 15 s dentro desse prazo (menor valor entre agora+15 s e o teto restante).
**Pendente (P3):** aborto real no servidor via Caddy de hml por prazo de escrita (15 s por lote) ou pelo teto de 5 min não foi provocado — no navegador as falhas foram simuladas; a evidência de aborto permanece local (r3). Follow-up no Trello.

## §7.25 Web `C2ECCMOK` - `cd9c43c`: compacta topo das abas do financeiro (15/12/2026)

Só web (commit `cd9c43c49b17fe41839aa3bcfab509d4fe032a92`, `main` = `origin/main`). Sem API, Caddy, migração ou ajuda: API `a8f4133`/18107 (goose 77), índice de ajuda 47 e demais serviços intactos.

- **Gates locais (sem CI do GitHub):** `npm ci` OK; `check-ui-imports` OK; Node 70/70; Vitest 1ª execução com timeouts conhecidos de ambiente (4 arquivos/3 testes), repetição com `--hookTimeout=120000 --testTimeout=120000` passou **421/421** (36 arquivos); `npm run build` OK, entry **`app-C2ECCMOK.js`** (16.033 B, sha256 `2f20cb80980b8b5d0c417b6ae4d6f45879c0d31e29d310ea21ba9601531f3e60`), CSS **`app-7592d58e95d5.css`** (45.366 B, sha256 `7592d58e95d5d7e758128d96fa282d17c76fbeb92e3960a0fc4d9a6a3e62991f`), financeiro 76,8/90,0 KB, `Gate de bundle: OK`; `npm run help:check` → `HELP_OK: 37 páginas`.
- **Pacote e clássicos:** `web.tar` 218.228 B, sha256 `c8bd18f9872832d859d71f8fccdb7153d94f83b6bc83819880a80a0f23bb7c04` (98 entradas; `index.html` sha256 `cd84fc54aa11c55ed1452040652d4faa9ae0bf0923486e8fc15c1eacabdb924d`). Clássicos de `cd9c43c` inalterados em relação a `7dfc46d` (7/7 hashes servidos conferidos); `web-classicos.sh publish` → 11 de disco OK e 7 de hash servido OK. Backup `web.tar.prev-IWSRT2II` (sha256 `7f9d154643695ce790bae25e79271b1ddc37fff23bd58748ae0d9a845782bfcf`); `web-classicos.sh` criou `classicos.pre-cd9c43c`.
- **Corte:** `web-cutover.sh publish` com o caminho absoluto da fonte (a 1ª chamada com caminho relativo abortou antes de alterar qualquer arquivo): `CLASSICOS OK cd9c43c49b17…`, `/healthz 200`, `/readyz 200`, **1244 arquivos públicos conferidos**; `app.previous` guarda `app-IWSRT2II.js`.
- **Verificação pela borda:** `/` referencia `app-C2ECCMOK.js` e `app-7592d58e95d5.css`; assets 200; `/healthz`, `/readyz`, `/login.html` e `manager.amparius.com` 200; `/_dev/`, `/painel/`, `/v1/context`, `/metrics`, `/version` 404. `/v1/help/index` (login owner) → `indexVersion 47`, 37 páginas. `/version` direto em 18107 = `a8f4133`. Caddy: 0 linhas de erro/404 na janela; API nova: 0 WARN/ERROR/5xx em 46 linhas recentes.
- **Rollback (não executado):** `/opt/amparius-staging-releases/pub-cd9c43c/ROLLBACK.txt` — `web-cutover.sh rollback` e `web-classicos.sh rollback cd9c43c ...`; sem Caddy, API ou banco.
- **Homologação em hml (Testador de Homologação, 15/12/2026) — APROVADO COM RESSALVAS P3:** parecer `docs/qa/hml-topo-financeiro-cd9c43c-2026-12-15.md` e 13 evidências em `docs/qa/evidencias/topo-financeiro-cd9c43c/`. Assets servidos `app-C2ECCMOK.js` e `app-7592d58e95d5.css` (200, hashes idênticos aos do registro acima). 0 erros JS/CSP/console; 24 chamadas `/v1/`: **23×200 + 1×304**, 0 4xx/5xx/429. Ajuda respondeu índice **47** nas 6 abas e nos detalhes; a linha vazia do "?" foi removida em todas as abas e detalhes (conteúdo inicia 16 px abaixo da navegação; "?" na mesma linha das abas). Teclado: Tab percorre abas → "?" → ações com foco visível (outline 2 px); Enter abre a ajuda e Esc fecha devolvendo o foco ao "?". "Exportar CSV", "Nova conta", "Nova conta a receber" e "Estornar baixa" operantes; "Abrir caixa" visível e desabilitado na conta owner FICTICIO por perfil somente leitura (`finance:write`), comportamento pré-existente.
- **Checagem mobile pendente (P3):** viewport real de 320–375 px não foi redimensionado (a ferramenta manteve `innerWidth=1280`); validado por largura controlada do módulo (320 e 375 px) e zoom de layout — nav/tablist sem overflow em todas as abas e detalhes. Em **320 px**, o filtro **Empresa** de Pagamentos tem **19 px de overflow horizontal** (pré-existente do filtro, fora do topo novo; em 375 px passa) — follow-up P3 registrado no Trello. Media queries do cabeçalho global não exercitadas.
- **Não provado:** viewport real 320–375 px em dispositivo/navegador redimensionável; "Abrir caixa" com `finance:write`; Shift+Tab, modais completos e leitor de tela; estados 401/403/503/rede não repetidos; Firefox/Safari/Edge real, zoom de usuário e impressão; auditoria/logs/métricas do servidor não acessados. #335/#284 e demais entregas seguem pendentes de homologação.

## §7.26 Catálogo de ajuda 48 / guia Pagamentos v6 - `723a501` (15/12/2026)

Publicado em hml o catálogo de ajuda do commit `723a501de71c52c098d1922f546e02632c1d3b42` (`main` = `origin/main`): `docs/userguide/index-version.txt` 47 → 48 e `erp-financeiro-pagamentos` versão 6. Sem alteração de código de aplicação, migração ou web; `a8f4133` continua no contêiner anterior (18107) para rollback.

- **Build local:** `node scripts/help/build.mjs --check` → `HELP_OK: 37 páginas, índice 4802 bytes gzip, desktop validado pelo manifesto.`; `node scripts/help/build.mjs` gerou `dist/help/index.json` com `indexVersion=48`, 37 páginas (sha256 `10a8157e9fcb9fbc73fe3e67c3a6cca8672bfb6ff053f2b399c014bfb76c9aed`).
- **Imagem:** construída na VPS em `/opt/amparius-staging-releases/build-723a501` (commit completo acima): `docker build --platform linux/amd64 --build-arg SERVICE=api --build-arg BUILD_COMMIT=723a501 -t amparius-api:staging-723a501 .`; etapa `help` também reportou `HELP_OK: 37 páginas, índice 4802 bytes gzip`; imagem `sha256:b0ac31918623e4205d91cb4a230848a27e28d05842ea493a6261285ab32a0a0c`, 9.869.912 B, `amd64/linux`, usuário `amparius`.
- **Contêiner:** `amparius-staging-api-live-723a501` em `127.0.0.1:18108`, `--network staging_default`, `--restart unless-stopped`, env `/root/.amparius-api-723a501.env` (0600, cópia de `a8f4133`).
- **Caddy:** ativo `1c2e172b7722ff2d0c04f0a479f09c23ec67ef819fdad0180a74f5bdacfb8ffc` (16 upstreams 18107) → `e817e557e23acab5d436b72cc8c6df1e5722fea13aae0929d5fc22f5e5151189` (16 upstreams 18108). Render do Caddyfile do repo 18082→18108, `diff` normalizado contra o ativo OK, `caddy validate` → `Valid configuration`, upstream novo já respondia `{"commit":"723a501"}` antes do restart. Cópia em `/opt/amparius-staging-releases/pub-723a501/Caddyfile.previous`.
- **Verificação pela borda:** `/v1/help/index` (login owner) → **`indexVersion 48`**, 37 páginas, header `X-Help-Index-Version: 48`; `/v1/help/erp-financeiro-pagamentos?locale=pt-BR` → **`version 6`**, título `Consultar pagamentos`, com os termos de exportação CSV, 5 min, 15 s, barra de progresso, download e CSV. `/healthz` e `/readyz` 200; `/` e assets preservados: `index.html` sha256 `cd84fc54…b924d`, `app-C2ECCMOK.js` sha256 `2f20cb80…3f3e60`, `app-7592d58e95d5.css` sha256 `7592d58e…2991f`; `/login.html` e `manager.amparius.com` 200; `/_dev/`, `/painel/`, `/v1/context`, `/metrics`, `/version` 404 (esperados). 18107 = `a8f4133`; 18108 = `723a501`. Logs da janela: Caddy 0 erro/404; API `723a501` 0 WARN/ERROR/5xx (16 linhas).
- **Rollback (não executado):** `/opt/amparius-staging-releases/pub-723a501/ROLLBACK.txt` — restaurar `Caddyfile.previous` (sha `1c2e172b…ffc`) e `docker restart amparius-staging-https`; parar `723a501` é opcional. Sem migration/down; web `app-C2ECCMOK` intocado.
- **Homologação em hml (Testador de Homologação, 15/12/2026) — APROVADO:** parecer `docs/qa/hml-ajuda-48-guia-pagamentos-v6-723a501-2026-12-15.md` e evidências em `docs/qa/evidencias/ajuda-48-723a501/` (2 prints + `evidencias-tecnicas.md`). Validação em navegador completa: o guia v6 abriu pelo "?" de Financeiro > Pagamentos, com `X-Help-Index-Version: 48` no guia e no catálogo `/v1/help/index` (`indexVersion 48`, 37 páginas); painel "Consultar pagamentos", "Versão 6 · 2026-12-15", com o texto de exportação CSV (até 5 min, até 15 s por escrita, sem barra de progresso, interrupção sem download e repetir com "Exportar CSV novamente"); teclado Enter abriu e Esc fechou devolvendo o foco ao "?"; 0 erros JS/CSP/console; 8 chamadas `/v1/` todas 200, 0 4xx/5xx/429. Assets web preservados (`app-C2ECCMOK.js` e `app-7592d58e95d5.css`, mesmos tamanhos e sha256 do §7.25). Sem achados.
- **Não provado:** commit/imagem `723a501` lido diretamente no servidor (não exposto ao navegador; confirmado o que a borda serve — ajuda v6/índice 48/assets); export >30 MB repetido após a troca para `723a501` (não repetido nesta rodada — a mudança é só de catálogo de ajuda e a homologação da #335 em `a8f4133` permanece válida); outras guias do catálogo 48; leitor de tela, outros navegadores e responsividade do painel; logs/auditoria/métricas do servidor. Sem alteração de código de aplicação, não houve nova suíte Go, apenas build da imagem e gate de ajuda.

## §7.27 Parcelas com filtros operacionais (#271) - `c5dd300` (15/12/2026)

- **Escopo:** API `GET /v1/finance/installments` (99891ed), migração forward-only **0078** (`finance.installment_tenant_due_idx (tenant_id, due_date, id)`), rota no `@finance_list` do Caddyfile, web `app-VZYXQ22T.js` (9635e5f), guia Parcelas v8 / ajuda índice 49 (c5dd300).
- **Backup (antes da migração):** `/opt/amparius-staging-backups/pre-c5dd300-271-20261215T145723Z` — `amparius.dump` 3.209.458 B sha `7b22fb8c…e80a`; `amparius_control.dump` 38.839 B sha `640c9279…0490`; `restore --list` OK. goose 77, 143 parcelas, 100.125 pagamentos.
- **Imagem:** `amparius-api:staging-c5dd300` (`sha256:8dfeb9d8…329b4`, 9.875.912 B, linux/amd64, usuário `amparius`), `docker build --check` sem avisos; contêiner `amparius-staging-api-live-c5dd300` em 127.0.0.1:18109.
- **Migração:** goose 77→78 em **36,13 ms**; `amparius_app` rolsuper=f, rolbypassrls=f.
- **Caddy:** ativo `e817e557…1189` → `528f89dd…e42d0` (16 upstreams 18109); diff = só `/v1/finance/installments` no @finance_list; `caddy validate` OK. Não usar `caddy-cutover.sh` (incidente #335); render por `sed 18082→18109` + `cat > ACTIVE` + `docker restart amparius-staging-https`.
- **Web:** classicos 7/7; `/` serve `app-VZYXQ22T.js` (sha `97a98dcf…`) e `app-7592d58e95d5.css`; `ParcelasPanel-W2BPJILF.js` sha `9b708da6…`.
- **Smoke pela borda (owner FICTICIO):** todos os filtros (status, direction, due_from/to, company_id, combinado) 200; cursor sem duplicata; 10 entradas inválidas → 400 VALIDATION_ERROR; sem token 401; POST 404.
- **Latência:** volume real (parcelas com ~33k pagamentos) ~0,65–0,8 s; com 100k parcelas sintéticas (removidas): 1,37 s a frio, depois 50–150 ms; índice usado; `status=cancelled` sem faixa faz varredura (~150 ms, P3).
- **Ajuda:** `X-Help-Index-Version: 49`, `indexVersion 49` (37 páginas), `erp-financeiro-parcelas` versão 8.
- **Logs:** Caddy 0 5xx/404; API c5dd300 0 WARN/ERROR; installments 200×36, 400×10, 401×3, máx 1331 ms.
- **Inventário read-only:** 28 linhas (parcela_status_incoerente 4, titulo_sem_parcela 20, titulo_status_incoerente 1, titulo_aberto_saldo_zero 2); sem correção aplicada.
- **Rollback (não executado):** `/opt/amparius-staging-releases/pub-c5dd300/ROLLBACK.txt` — Caddyfile.previous (sha `e817e557…1189`) + restart; web `web-cutover.sh rollback` e `web-classicos.sh rollback`; 18108 (723a501) e 18107 (a8f4133) seguem no ar; 0078 aditiva (só `DROP INDEX finance.installment_tenant_due_idx` se preciso).
- **Não provado:** UI da aba Parcelas no navegador, console/CSP, escopo restrito por CNPJ, papel sem finance:read; homologação do Testador pendente.
- **Atualização (15/12/2026, Testador):** UI, escopo restrito e papel sem finance:read provados; veredito APROVADO COM RESSALVAS em `docs/qa/hml-parcelas-271-c5dd300-2026-12-15.md`. O item "Não provado" acima refere-se ao momento da publicação.

## §7.28 Remediação dos casos legados de parcelas (#326) - `6983951` (15/12/2026)

Scripts de produção commitados e publicados em `main` (`6983951`: `scripts/finance/remediate_installment_legacy.sql` novo e `scripts/finance/inventory_installment_status_incoherence.sql` alinhado à fórmula autoritativa da #326). Fixture local `fixtures_remediation_test.sql` não entrou no commit. Sem migração, sem alteração de API/web/Caddy.

- **Snapshot antes de aplicar:** `/opt/amparius-staging-backups/pre-326-6983951-20261215T164120Z/finance_title_installment.dump`, 34.082 B, sha256 `5ef5209771f2b58a8eddc4a4c3045b1636e8db908f230d3b9905127e9d21edb8`; `pg_restore --list` com TABLE DATA de `finance.title` (16819) e `finance.installment` (16839). Logs da execução em `/opt/amparius-staging-releases/remediation-326-6983951/run/`.
- **Tenants com títulos em `finance.title` (enumeração admin):** `01a22c81-1252-7e43-bb12-d82b415917f4` (93 títulos), `01a24a90-c882-7f4c-aeaf-29d39a526603` (11), `01a2619b-1bf7-7d10-80ed-2012ce8413a9` (19), `01a2782f-17cf-7bb5-99db-783849f8d76c` (7). Execução sequencial como `amparius_app` (`rolsuper=f`, `rolbypassrls=f`), com `app.tenant_id` em UUID canônico minúsculo, dry-run antes e depois.
- **Inventário antes (alinhado): 25 linhas em 2 tenants.** `01a22c81`: 2 `parcela_status_incoerente`, 17 `titulo_sem_parcela` (todas `open`), 2 `titulo_status_incoerente` (`open→partially_paid` e `paid→open`). `01a24a90`: 2 `parcela_status_incoerente` e 2 `titulo_aberto_saldo_zero` (ambos `open→paid`). Os outros 2 tenants: 0 linhas.
- **Aplicação (dry_run=false):** `01a22c81`: `UPDATE 2` parcelas (→ `partially_paid`), `UPDATE 2` títulos (`partially_paid` e `open`), `INSERT 0 17` parcelas a vista `open` com valor/vencimento do próprio título; `linhas_incoerentes_restantes=0`. `01a24a90`: `UPDATE 2` parcelas (→ `paid`), `UPDATE 2` títulos (→ `paid`), `INSERT 0 0`; resíduo 0. `01a2619b` e `01a2782f`: `UPDATE 0`, `INSERT 0 0`, resíduo 0. **Nenhum título virou cancelamento por falta de lastro** (todos os 17 sem parcela eram `open`; os 4 títulos `cancelled` sem parcela já existentes ficam fora do inventário por serem estado terminal válido).
- **Depois:** inventário por tenant = 0 linhas em todos; inventário global = 0 linhas. Segunda passagem dry-run em cada tenant: 3 seções de plano `(0 rows)`, exit 0 e fingerprint de título/parcela inalterado. Parcelas por tenant depois: 125, 11, 21, 125.
- **Observação de contagem:** o número anterior de 28 linhas vinha do inventário antigo; com a fórmula alinhada da #326 o inventário real antes da execução tinha 25 linhas (4 parcelas divergentes, 4 títulos com status divergente e 17 títulos sem parcela). Nada foi inventado nem ocultado.
- **Validação pela borda:** login owner FICTICIO 200; `GET /v1/finance/installments?limit=5` 200 com 5 itens e `next_cursor`; `/healthz` e `/readyz` 200.
- **Rollback (não executado):** restaurar o snapshot das tabelas `finance.title`/`finance.installment` a partir de `finance_title_installment.dump` (ou `pg_restore` em base de teste e cópia dos dados), pois o script não apaga linhas e `title`/`installment` têm trigger append-only para DELETE. Não há migration/down.
- **Ressalvas P3 do Analista (não bloqueantes):** o pós-commit não falha sozinho se o resíduo for >0 — a evidência de sucesso exige `linhas_incoerentes_restantes=0` no log; o advisory lock usa o texto bruto de `app.tenant_id` (sempre UUID minúsculo); não foram provados estorno, desconto, título já cancelado com pagamentos, `plan_cycle` e parcela zero.
- **Homologação:** parecer final do Testador em `docs/qa/hml-remediacao-326-6983951-2026-12-15.md` (**APROVADO COM RESSALVAS** baixas, nos dois tenants com dados; 8 IDs recalculados conferem com `docs/qa/remediacao-326-6983951-ids.md`, commit `8935c24`). Prints em `docs/qa/evidencias/326-remediacao-6983951/`.

## §7.29 Publicação web do hotfix do Caixa e do seletor de empresa - `77e49ec` (16/12/2026)

- **Escopo:** web `77e49ec` (`77e49eca14d4b7f3da2a18e2ce823c9c58a5b5e8`): escrita do Caixa por `finance:write` (sem depender de papel legado) e erro de carga único no seletor de empresa quando a lista devolve 403. Somente web; sem migração e sem mudança de API.
- **Artefatos publicados:** entry `app-MPAPOXCX.js` (16.033 B, sha256 `e4be50816b6afcc494f29e22829c3b82f2deaa012e8ba77981ae00ab43b3e587`); CSS `app-7592d58e95d5.css` (45.366 B, sha256 `7592d58e95d5d7e758128d96fa282d17c76fbeb92e3960a0fc4d9a6a3e62991f`).
- **API:** mantida em `c5dd300` (sem alteração).
- **Rollback (não executado):** via `app.previous` (`app-VZYXQ22T.js`).
- **Gates locais (parecer final):** `npm run build` OK; `help:check` OK; `npx --no-install vitest run --hookTimeout=60000 --testTimeout=90000 --maxWorkers=2` = 432/432. O `npm test` padrão ficou instável por timeout (pendência registrada no quadro).
- **Homologação:** [smoke de homologação](../qa/hml-web-77e49ec-caixa-tenant-2026-12-16.md) e [parecer final](../qa/financeiro-caixa-permissoes-hml-77e49ec-parecer-final-2026-12-16.md). Evidências em `docs/qa/evidencias/77e49ec/` (e-mails e nomes de pessoas mascarados).
- **Fixture de HML:** a sessão de Caixa de R$ 15,00 aberta em 16/12/2026 no tenant `01a24a90` ficou aberta e permanece como fixture de homologação.

- **Evidências:** o print `t04` foi recapturado pelo Testador em 16/12/2026 (48.260 B, sha256 `31a6481d7d08a8500f508f9c78aed7dff95cb196ba07344587ef3214c5c0a42c`); a lista completa t01–t10 está versionada. Os demais prints (t01–t03 e t05–t10) seguem como no commit `49ecfca`.

## §7.30 Categorias gerenciais (#272) e filtro Empresa (#269, #271) - `636e1db` (16/12/2026)

- **Escopo:** categorias gerenciais do Financeiro (#272: aba Categorias, coluna Categoria em Parcelas, reclassificação no detalhe do título) e filtro Empresa de Parcelas e Pagamentos exibindo "Nome · CNPJ mascarado" em vez do UUID (#269, #271). O valor enviado continua sendo o `company_id` em UUID; sem `context:read` o rótulo cai para o UUID.
- **Commits (main):** backend da etapa 3 `d825dbc`; web `39f4359` (re-revisão); filtro Empresa `636e1db`; correção da primeira carga `5ea5ad8` ("Carregando empresas…" enquanto a lista carrega); Caddy `8b8e71a` (rotas de categorias na allowlist); guias `5d25e06` (Pagamentos v7, Parcelas v9) e `2c18689` (Parcelas v10 com Categoria; índice de ajuda 52).
- **Publicação em hml, informada pelo CI/CD (16/12/2026; não executada nem reverificada por Documentação):** 15 commits em main até `2c18689` (`67dd495`, `fb5c9cd`, `294c34e`, `e91a445`, `f184e49`, `c612b8d`, `d825dbc`, `0840119`, `1b781e9`, `39f4359`, `636e1db`, `5d25e06`, `8b8e71a`, `5ea5ad8`, `2c18689`). Publicação em duas etapas: primeiro API `amparius-api:staging-8b8e71a` com allowlist do Caddy `8b8e71a` e web `app-XC75CG2N.js`; depois a final abaixo.
- **API final:** imagem `amparius-api:staging-2c18689` (id `sha256:3d66bfe2…c48b`, 9.904.386 B, linux/amd64, usuário `amparius`); contêiner `amparius-staging-api-live-2c18689` em `127.0.0.1:18110`; `/version` = `2c18689`; `/readyz` ok.
- **Web final (`2c18689`):** entry `app-4AOTLROC.js` (sha256 servido `ab4e7107…1ca1`); CSS `app-7592d58e95d5.css` (sha256 servido `7592d58e…991f`); `index.html` sha256 `8f816671…1b24`; pacote `web-2c18689.tar` sha256 `ec68d68d…b6e` (igual na origem e na VPS); 1.438 arquivos conferidos; assets publicados antes do HTML. Web anterior preservada em `/opt/amparius-staging-releases/detalhe-usuario-3525462/web.tar.prev-XC75CG2N`.
- **Banco:** backup `pre-0079-8b8e71a-20261216T221936Z` (`pg_restore --list` OK); migrations 0079 e 0080 aplicadas (goose 78→80), sem migração depois da 0080; 248 categorias (31 por tenant em 8 tenants); `amparius_app` com `rolsuper=f` e `rolbypassrls=f`.
- **Ajuda:** índice 52; `GET /v1/help/erp-financeiro-parcelas` com `indexVersion` 52 e `version` 10 (confirmado por API pelo CI/CD e na tela pelo Testador após novo login).
- **Borda:** `/healthz` e `/readyz` 200; `/_dev/`, `/version`, `/metrics`, `/v1/context` e `/painel/` 404; `manager.amparius.com` 200.
- **Rollback (não executado):** API: `docker stop amparius-staging-api-live-2c18689` e depois `docker start amparius-staging-api-live-8b8e71a` (imagem `staging-8b8e71a` guardada, `restart=no`; o novo contêiner precisa estar parado antes); Caddy inalterado; sem `goose down`. Web: `web-cutover.sh rollback` + `web-classicos.sh rollback 2c18689 <preview> <detalhe-usuario-3525462>`.
- **Ajuda:** `docs/userguide/erp-financeiro-parcelas.md` v10 e `docs/userguide/erp-financeiro-pagamentos.md` v7; `npm run help:check` = `HELP_OK: 38 páginas` na geração do índice 52.
- **Gates e homologação (informados):** testes locais e homologação final em hml pelo Testador, **APROVADO COM RESSALVAS** baixas (parecer, seção "Reteste final"; prints p01–p12). Gate de testes é local, não CI do GitHub.
- **Ressalvas:** P2 cobertura parcial do rótulo Empresa para operator/auditor sem `context:read` e empresas do escopo financeiro sem vínculo de login (CNPJ mascarado conforme contrato; CNPJ integral exige decisão de contrato); P3 botão "Salvar" inline na confirmação de Desativar/Reativar; P3 aba Parcelas destacada ao abrir detalhe vindo de Contas a receber; P3 cache da ajuda após reload e painel de ajuda estreito (coluna "Filtro" quebra letra por letra); regra de direção categoria x título (AR aceitou categoria de despesa) pendente de decisão.
- **Segurança (pendente):** credenciais de hml apareceram na saída do `docker inspect` do CI/CD; rotação a cargo de Ronaldo/CI-CD, sem evidência de rotação até agora.
- **Pareceres:** [hml #272 e filtro](../qa/hml-272-categorias-636e1db-2026-12-16.md); [backend etapa 3](../qa/financeiro-272-backend-etapa3-liberacao-d825dbc-2026-12-16.md); [frontend re-revisão](../qa/financeiro-272-frontend-39f4359-re-revisao-2026-12-16.md); [publicação hml](../qa/financeiro-272-hml-publicacao-8b8e71a-parecer-2026-12-16.md); [primeira carga](../qa/financeiro-272-primeira-carga-5ea5ad8-2c18689-parecer-2026-12-16.md); [filtro Empresa](../qa/financeiro-filtro-empresa-636e1db-parecer-2026-12-16.md). Prints p01–p12 em `docs/qa/evidencias/272-636e1db/` (todos os 12 conferidos: e-mails truncados ou @example.com, nomes fictícios, CNPJ mascarado, sem senha, token ou DSN).

## §7.31 Centro de custo (#273, #147) - `fdc0d9c` (16/12/2026)

- **Escopo:** centro de custo do título no Financeiro (#273, relacionada #147): campo opcional "Centro de custo" em Nova conta (AP/AR), exibição no detalhe (inclui "Sem centro", "(inativo)" e "Centro indisponível"), reclassificação/remoção com motivo e trilha antes/depois/ator/data no detalhe, endpoint de histórico, listagem de centros escopada à empresa, bloqueio de título cancelado e guarda de empresa ativa = empresa do título (409 FINANCE_COMPANY_MISMATCH). Backend, web, Caddy e migration 0081.
- **Commits (main):** `9f440fc` (backend fatia A) → `59751fe` (backend fatia B) → `1f08545` (frontend) → `fdc0d9c` (guia/ajuda). Antes do push, `main` estava 4 commits à frente de `origin/main` (`46a18d5`).
- **Publicação em hml, informada pelo CI/CD (16/12/2026; não executada nem reverificada por Documentação):**
  - **API:** imagem `amparius-api:staging-fdc0d9c` (id `sha256:131e9502…b757`, 9.928.092 B, linux/amd64, usuário `amparius`); contêiner `amparius-staging-api-live-fdc0d9c` em `127.0.0.1:18111`; `/version` = `fdc0d9c`; `/readyz` ok.
  - **Caddy:** Caddyfile anterior em `pub-fdc0d9c/Caddyfile.previous`; diferença só nas 2 rotas GET novas (`cost-centers` e `titles/{uuid}/cost-center-history`); `caddy validate` OK; 16 `reverse_proxy` para `18111`.
  - **Web (`fdc0d9c`):** entry `app-JM3I773B.js` (sha256 servido `3c5277e2…2827`, igual ao build local); CSS `app-7592d58e95d5.css` (sha256 servido `7592d58e…991f`); assets clássicos publicados antes do HTML; 1.497 arquivos; Gate de bundle OK.
  - **Borda:** `/healthz` e `/readyz` 200; `/_dev/`, `/version`, `/metrics`, `/v1/context` e `/painel/` 404; `manager.amparius.com` 200; rotas novas responderam 401 sem token.
  - **Banco:** backup `pre-0081-fdc0d9c-20261217T000845Z` (`amparius.dump` 3.251.689 B, `amparius_control.dump` 38.839 B, `pg_restore --list` OK); preflight legado 0 linhas; migration 0081 aplicada (38 ms, forward-only; goose 80→81); `amparius_app` com `rolsuper=f` e `rolbypassrls=f`.
- **Ajuda publicada:** índice 53; guias `erp-financeiro-contas-a-pagar` v9, `erp-financeiro-contas-a-receber` v4, `reclassificacao-centro-custo-titulo` v3, `erp-financeiro-parcelas` v10 e `erp-financeiro-pagamentos` v7. O guia de reclassificação foi corrigido depois da homologação (v4, índice 54 local; ver "Correção documental pós-homologação").
- **Dados sintéticos em hml (informados pelo CI/CD/Testador; não apagar):** tenant Amparius Homologação (`01a22c81-1252-7e43-bb12-d82b415917f4`): empresa A matriz (`01a22c81-126f-79fd-b311-35eedbce124c`) com "Atendimento 273" (`CC-273-ATEND`, active, centro `01a2815b-9bfe-749f-bfbe-47a4e7711d42`) e "Centro Inativo 273" (`CC-273-INATIVO`, inactive, `01a2815b-9c03-7ed5-b75b-e28c7b872723`); empresa B filial (`01a251b9-ea82-73f7-b753-07952b798226`) com "Compras 273" (`CC-273-COMPRA`, active, `01a2815b-9c03-787b-9975-674f33271e04`). Tenant DEMO Smoke 186 manteve 2 registros antigos.
- **Rollback (não executado):** restaurar `pub-fdc0d9c/Caddyfile.previous`; `docker start amparius-staging-api-live-2c18689` (porta 18110, parado, `restart=no`) e `docker restart amparius-staging-https`; web `web-cutover.sh rollback` + `web-classicos.sh rollback fdc0d9c <preview> <detalhe-usuario-3525462>` (web anterior `app-4AOTLROC` em `web.tar.prev-4AOTLROC`). Banco: sem `goose down` — a 0081 só corrige o trigger; dump `pre-0081-fdc0d9c-20261217T000845Z` para emergência.
- **Homologação em hml (16/12/2026, Testador; parecer e prints sanitizados):** **APROVADO COM RESSALVAS** médias/baixas, nenhuma bloqueante. Parecer [hml #273](../qa/hml-273-centro-custo-fdc0d9c-2026-12-16.md); prints p01–p16 em `docs/qa/evidencias/273-fdc0d9c/` (16 PNGs conferidos por Documentação após a sanitização final: e-mail do cabeçalho e nome do ator mascarados, e-mails sintéticos `@example.com` em p12–p15, sem senha, token, DSN ou CNPJ). Provou pela UI: Nova conta AP/AR com/sem centro (POST com `cost_center_id`, só centros ativos), detalhe/reclassificação/remoção motivada, prévia "De → Para", histórico com data/hora de São Paulo, ator, motivo e sem UUID, 409 `FINANCE_COMPANY_MISMATCH` com `details.company_id` e orientação (troca para B e reclassifica na Filial, histórico na B), 404 "Centro indisponível" sem orientar troca de empresa, `TITLE_CANCELLED`, ajuda v3/v9/v4, permissões/escopo restrito read-only (`qa.escopo261.b@example.com`), teclado/Esc/foco, 0 erros JS/CSP/5xx/429.
- **Ressalvas da homologação (decisões do Líder em 16/12/2026; nenhuma reabre a #273):**
  - (1) A tela não exibe a empresa do título no detalhe/lista (achado 1, médio) → follow-up P2 de frontend na Fila.
  - (2) `VERSION_CONFLICT` diverge da ajuda v3 (achado 2, baixo): o comportamento atual em tela é o oficial por enquanto — o detalhe atualiza e o diálogo mantém os dados antigos até fechar/reabrir; guia v4 ajustado e follow-up P3 de frontend para o diálogo se atualizar no conflito.
  - (3) Diálogo no 409 `FINANCE_COMPANY_MISMATCH` (achado 3, baixo): permanece aberto com a mensagem e a orientação de trocar de empresa, não fecha sozinho; desenho §1.2 e guia alinhados.
  - (4) Centro inativo como destino do PATCH (achado 4, baixo): decisão do Líder — o backend deve rejeitar centro inativo como destino (hoje aceita 200); follow-up P2/P3 para Executor Go + contrato/testes. A UI e o guia já dizem que não pode ser escolhido como destino.
  - (5) Data do histórico com vírgula (achado 5, baixo): exemplo do guia ajustado para `16/12/2026, 10:30` (formato `dd/mm/aaaa, hh:mm`).
  - (6) Usuário legado `teste.filial0712` (achado 6, médio): pendência legada já conhecida do escopo financeiro (F1 AR), não da #273; relacionada no follow-up existente, sem reabrir a #273.
  - (7) P3 do Analista (opções stale do seletor após 404 de centro): follow-up P3 de frontend na Fila.
  - Rotação de credenciais hml segue no cartão existente `CRcpzlX0` (não duplicada).
- **Correção documental pós-homologação (16/12/2026, Documentação):** guia `reclassificacao-centro-custo-titulo` v4 (índice de ajuda 54 local; `npm run help:check` = `HELP_OK: 38 páginas, índice 4935 bytes gzip`) com o `VERSION_CONFLICT` real (detalhe atualiza; diálogo mantém os dados antigos, **Salvar** desabilitado, fechar/reabrir), data/hora com vírgula e 409 `FINANCE_COMPANY_MISMATCH` mantendo o diálogo aberto; desenho `docs/design/financeiro-273-centro-de-custo.md` §1.2 alinhado (diálogo não fecha sozinho; empresa do título no detalhe/lista registrada como follow-up P2). A imagem publicada em hml permanece em `fdc0d9c` com o guia v3/índice 53 até nova publicação.
- **Pareceres e evidências:** [hml #273](../qa/hml-273-centro-custo-fdc0d9c-2026-12-16.md); prints p01–p16 em `docs/qa/evidencias/273-fdc0d9c/` (sanitizados).

## §7.32 Contas bancárias (#274, FIN-UI-15) - API `f9f4a4f`/`d758bfa`, web `RAUTJTP6`/`FRE7OL7Z`, migrations 0082/0083 (17/12/2026)

Registro de fechamento. Tudo abaixo foi **informado pelo CI/CD e pelo Testador**; a Documentação não reverificou o servidor, apenas conferiu os pareceres e prints (sem PII) e rodou `help:check` local.

### Publicação 1 (`f9f4a4f`)

- **Preflight read-only** `scripts/finance/bank_account_legacy_preflight.sql` na base real: 0 linhas / 0 duplicidades; `finance.bank_account` tinha 0 registros antes.
- **Backup** `/opt/amparius-staging-backups/pre-0082-f9f4a4f-20261217T042140Z`: `amparius.dump` 3.257.575 B (sha256 `e5c93f7c…`), `amparius_control.dump` 38.839 B (`ea7d063e…`), `pg_restore --list` OK.
- **Migrations** 0082 (59,9 ms) e 0083 (30,2 ms), forward-only, goose 81→83; `amparius_app` super=false, bypassrls=false.
- **API** `amparius-api:staging-f9f4a4f` (sha256 `148434ad…931a`), contêiner `amparius-staging-api-live-f9f4a4f`, porta 18112; `/version` f9f4a4f, `/readyz` ok; anterior `fdc0d9c`/18111 preservado.
- **Caddy:** `/v1/finance/bank-accounts` em `@finance_list` (GET) e `@finance_create` (POST 4 KB); `/v1/finance/cash-flow` em `@finance_list`; Caddyfile anterior em `pub-f9f4a4f/Caddyfile.previous`; 16 proxies 18111→18112. Borda: healthz/readyz 200, rotas privadas 404, bank-accounts/cash-flow sem token 401, métodos errados/paths malformados 404, POST >4 KB 413.
- **Web** `app-RAUTJTP6.js` (sha256 `b3d09ddb2a4a…`), CSS `app-7592d58e95d5.css` (`7592d58e…991f`), 1.565 arquivos conferidos, gate de bundle OK; ajuda índice 55 (40 páginas), guias v1.
- **Dados sintéticos** (tenant Amparius Homologação): "Conta 274 Matriz" (A, Banco 001, Ag. 0274, Conta 27401-1, R$ 5.000,00) e "Conta 274 Filial" (B, Conta 27402-2, R$ 2.500,00). O Testador criou depois contas/títulos de teste, mantidos em hml (permitido, sem apagar).
- **Rollback:** restaurar `pub-f9f4a4f/Caddyfile.previous`, `docker start amparius-staging-api-live-fdc0d9c` (18111) e reiniciar o Caddy; web anterior `app-JM3I773B` (`web.tar.prev-JM3I773B`, `web-cutover.sh rollback`, `web-classicos.sh rollback f9f4a4f …`). Banco sem `goose down` (colunas/índices aditivos); dump pre-0082 só para emergência.

### Publicação 2 / final (`d758bfa`)

- **Commits entre as publicações:** `d05c4ec` (correção do frontend: escolha explícita da conta na baixa, conta no pedido de aprovação, a11y do botão) e `d758bfa` (desenho/contrato/guias v2, índice de ajuda 55→56).
- **Sem migration nem SQL de dados;** goose segue 83; dados sintéticos intactos.
- **API** `amparius-api:staging-d758bfa` (sha256 `5cf3605a…8fa4f`), contêiner `amparius-staging-api-live-d758bfa`, porta 18113; `/version` d758bfa, `/readyz` ok; anterior `f9f4a4f`/18112 preservado (restart=no).
- **Caddy:** diff apenas porta 18112→18113 (16 linhas, 0 diferenças fora da porta), validate OK; anterior em `pub-d758bfa/Caddyfile.previous`.
- **Web** `app-FRE7OL7Z.js` (sha256 `ef5ba759548e…`), CSS `app-7592d58e95d5.css`; `web.tar` sha256 `5a7d68c1dff1ebfd…`; 1.618 arquivos conferidos, gate OK; ajuda `indexVersion` 56, guias `erp-financeiro-contas-bancarias` e `-nova` v2. Borda sem regressão (healthz/readyz 200, privadas 404, sem token 401, métodos/paths 404, POST >4 KB 413).
- **Rollback:** restaurar `pub-d758bfa/Caddyfile.previous`, `docker stop amparius-staging-api-live-d758bfa`, `docker start amparius-staging-api-live-f9f4a4f` (18112), reiniciar o Caddy; web anterior `app-RAUTJTP6` (`web.tar.prev-RAUTJTP6`, `web-cutover.sh rollback`, `web-classicos.sh rollback d758bfa …`); banco sem mudança.

### Homologação

- **1ª rodada (`f9f4a4f`): aprovado com ressalvas** (alto: baixa abre em "Sem conta"; médios: conta ausente no pedido de aprovação e duplicidade com pontuação; baixos). Parecer [hml-274 f9f4a4f](../qa/hml-274-contas-bancarias-f9f4a4f-2026-12-17.md); prints p01–p14 em `docs/qa/evidencias/274-f9f4a4f/`.
- **Rodada final (`d758bfa`): aprovado com ressalvas baixas.** Parecer [hml-274 d758bfa](../qa/hml-274-contas-bancarias-d758bfa-2026-12-17.md); prints p01–p06 em `docs/qa/evidencias/274-d758bfa/` (PII mascarada; conferido pela Documentação). Provado: baixa com escolha explícita (conta ativa ou "Baixar sem conta"; confirmar bloqueado até a escolha; dinheiro idem); conta no detalhe do pedido sem UUID; a11y do botão; fluxo título R$ 480 Pix → `409 APPROVAL_REQUIRED` → aprovação por segundo usuário → retomada com conta pré-selecionada → 201 → histórico com o nome da conta; ajuda v2; permissões; regressões sem erro JS/CSP/5xx; tempos (Parcelas 3,06 s; Aprovações ~3 s na 1ª abertura; demais 0,8–1,0 s).
- **Achados novos (baixos, não bloqueiam):** (a) pedido de dinheiro sem conta omite o campo "Conta bancária" em vez de mostrar "Sem conta"; (b) "Referência" mostra o UUID cru da parcela; (c) tabelas do painel de ajuda cortadas na borda com rolagem horizontal sem indício. Regra vigente por ora: pagamento em dinheiro sempre exige aprovação, mesmo em valor baixo.
- **Não provados na rodada final:** conta inativa/"Conta indisponível"/falha de lista, "Baixar sem conta" na retomada, AR com conta, reflexo em Caixa/Pagamentos, 320–375 px, leitor de tela, duas abas, offline.

### Decisões e follow-ups

- **Duplicidade:** decisão do Líder: `trim` + vazio→nulo, sem remover pontuação; "27401-1" e "274011" são contas distintas (desenho §13, contrato, guia `-nova` v2).
- **Follow-ups na Fila do Trello:** dedupe sem pontuação (WhR5SZsl, P3); `400` sem campo (lf7FGNul, P3); UUID no filtro Empresa (0vjyQwd8, existente); rotação de credenciais hml (CRcpzlX0, existente); e os três achados baixos acima mais o guia sobre dinheiro (cartões criados no fechamento).
- **Commits da #274 (main local):** `721c456` (Go A), `13f27c9` (Go B), `b45829b` (P1 `paid_at`), `f6a8b4e` → `57d978d` (frontend), `f9f4a4f` (guias v1), `d05c4ec` (correção), `d758bfa` (docs v2).
- **Pendência de ajuda:** o "?" do modal "Nova conta bancária" abre o guia do modal (screenId `erp.finance.bank-accounts.create`): provado na rodada final (p02, painel "Nova conta bancária" com a nota de duplicidade v2). es-419 segue adiado.

## §7.33 Pontos de caixa por CNPJ (#275, FIN-UI-16) - API `1607877`, web `UA5ELILD`, ajuda índice 57 (17/12/2026)

Registro de fechamento. Tudo abaixo foi informado pelo Líder/CI-CD e pelo Testador; a Documentação não reverificou o servidor — conferiu o parecer e os 12 prints (sem PII real) e registrou a entrega documental.

### Escopo

- Manutenção de pontos de caixa por CNPJ em **Financeiro → Caixa → Pontos de caixa** (#275, desdobramento de #163/#162/ADR 0058 §6.2): lista por empresa ativa, cadastro inline de ponto ativo (código imutável `^[a-z0-9][a-z0-9-]{0,63}$`, nome), ativar/inativar com `expected_version`, legado sem CNPJ visível só no escopo global e somente leitura, controles só com `finance:write`.
- **Escrita só na empresa ativa:** `POST /v1/finance/cash-points` cria na empresa ativa; `PATCH /v1/finance/cash-points/{id}` e `POST /v1/finance/cash-sessions` validam visibilidade → legado global (`409 CASH_POINT_COMPANY_REQUIRED`) → empresa divergente (`409 FINANCE_COMPANY_MISMATCH`, `details.company_id`) → empresa ativa; invisível/inexistente/outro tenant = `404 FINANCE_REFERENCE_NOT_FOUND` opaco. Conflito de versão: `409 VERSION_CONFLICT`. Código duplicado na empresa: `409 CASH_POINT_CODE_CONFLICT`.
- **Auditoria:** `finance.cash_point.created` e `finance.cash_point.status_changed` na mesma transação do `POST`/`PATCH`, com rollback da operação se a auditoria falhar; sem evento em `VERSION_CONFLICT` nem em status igual (no-op).
- **Replay revalidando escopo:** replay de abertura idempotente revalida a visibilidade do ponto no escopo financeiro atual — ponto fora do escopo → `404 FINANCE_REFERENCE_NOT_FOUND`; ponto visível → sessão original mesmo após inativação ou troca de empresa ativa, sem nova gravação.
- **Inativação:** `409 CASH_POINT_INACTIVE` bloqueia somente abertura nova; sessões já abertas continuam aceitando movimento, fechamento e consulta; reativar libera nova abertura.
- **Sem migration nova e sem ADR novo:** reaproveita `finance.cash_point`/RLS da 0062 e a ADR 0058 §6.2.

### Commits da #275 (main local)

- `f202b2e` — Go: escrita de ponto restrita à empresa ativa, ordem de validação, auditoria com rollback, contrato/desenho v3 e DER (`CASH_POINT`).
- `a96e3a3` — Go: P1 do replay revalidando o escopo financeiro atual; adendo v3 e desenho alinhados.
- `4aa34a1` — frontend: tela Financeiro → Caixa → Pontos de caixa (`CaixaPanel.jsx`, `CashPointsPanel.jsx`, `client-api.js`).
- `86865aa` — frontend: P2 do `409 CASH_POINT_INACTIVE` na abertura (motivo, recarga de lista/sessões, limpeza de seleção, saldo preservado, envio bloqueado até escolher ponto ativo).
- `1607877` — documentação/guia/ajuda: `erp-financeiro-pontos-caixa` v1, `erp-financeiro-caixa-abrir` v3, `caixa-sessoes-e-conciliacao` v2, índice 57.
- Pareceres do Analista e decisões: P1 de escopo (visibilidade antes dos erros específicos), auditoria com rollback, P2 do `VERSION_CONFLICT` (`details.company_id`, literal `VERSION_CONFLICT`), inativação aprovada, **idempotência de criação adiada (P3 aceita)** — a unicidade `(tenant_id, company_id, code)` impede duplicação e a tela recarrega/orienta conferir após incerteza ou conflito de código; **legado sem CNPJ só visível ao escopo global** e nunca aceita escrita; `PATCH` conflitante devolve `409 VERSION_CONFLICT`; Go `a96e3a3` e frontend `86865aa` aprovados (único P3 editorial no topo de `CashDialogs.jsx`).

### Publicação em hml (informada pelo Líder/CI-CD; não reverificada pela Documentação)

- **API:** `amparius-api:staging-1607877`, porta 18114, `/version` = `1607877`.
- **Web:** entry `app-UA5ELILD.js`, CSS `app-7592d58e95d5.css`.
- **Ajuda:** índice 57 com 41 páginas (`erp-financeiro-pontos-caixa` v1, `erp-financeiro-caixa-abrir` v3, `caixa-sessoes-e-conciliacao` v2); `npm run help:check` local = `HELP_OK: 41 páginas, índice 5334 bytes gzip`.
- **Banco:** goose 83, sem migration nova.
- **Caddy:** cobre `cash-points` GET/POST/PATCH e `cash-sessions`.
- **Dados sintéticos na tenant Amparius Homologação (mantidos; não apagar):** "275 Matriz A" ativo na empresa A, "275 Filial B" ativo na empresa B, "275 Inativo A" inativo na empresa A e o legado global "Caixa legado" (sem CNPJ). O Testador criou ainda pontos/sessões QA (`qa-275-caixa`, `qa-275-shared` A/B e duas sessões fechadas; ver parecer §9), mantidos em hml.
- **Rollback (documentado pelo CI/CD; não executado):** sem migration nova (goose 83), o banco não muda; o retorno é de API/web/ajuda/Caddy para a release anterior, conforme registro de publicação do CI/CD. A Documentação não recebeu os comandos literais do CI/CD e não os reproduz aqui.

### Homologação (informada pelo Testador; parecer e prints)

- **Veredito:** APROVADO COM RESSALVAS — nenhum achado crítico, alto ou médio; 3 achados baixos, nenhum bloqueante. Parecer: [hml #275 1607877](../qa/hml-275-pontos-caixa-1607877-2026-12-17.md); prints p01–p12 em `docs/qa/evidencias/275-1607877/` (conferidos pela Documentação: e-mails do cabeçalho sintéticos `@example.com`, nomes de operador fictícios "Operador QA"/"Nome não informado", sem senha, token, DSN ou CNPJ).
- **Provado na UI/API:** lista acompanha a empresa ativa e isola tenant/escopo (global vê legado sem CNPJ; restrito vê só a Filial; tenant B vazio); cadastro inline com validação de código/nome, trim, duplicidade `409 CASH_POINT_CODE_CONFLICT` e recarga; ativar/inativar com confirmação e `VERSION_CONFLICT` na UI recarregando a lista; somente leitura sem botões/coluna Ações; legado global só consulta; API `403` para restrito sem write, `409 FINANCE_COMPANY_MISMATCH`, `409 CASH_POINT_COMPANY_REQUIRED`, `404` opaco para outro tenant, `200` no no-op de status; abertura só lista pontos ativos da empresa ativa; `409 CASH_POINT_INACTIVE` na abertura exibe motivo, recarrega lista/sessões, limpa seleção, preserva o saldo, bloqueia envio até ponto ativo; sessão de ponto inativado aceitou movimento e fechamento; replay após inativação/troca de empresa devolveu a mesma sessão; ajuda v1/v3/v2 abre pelo `?` e volta o foco; abas do Financeiro sem erro JS/CSP/5xx/429.
- **3 achados baixos (novos):**
  1. Lista da seção Pontos de caixa atrás do modal fica desatualizada após `409 CASH_POINT_INACTIVE` até outra ação recarregar (o modal atualiza corretamente; ao fechar, a lista ainda mostra o ponto como Ativo/Versão antiga); também há comentário de idempotência desatualizado no topo de `CashDialogs.jsx`.
  2. Mensagem crua do backend no `PATCH` de ponto com `VERSION_CONFLICT` cita "versão do título divergente" (a UI já exibe a mensagem correta do ponto; defeito para consumidores de API/logs).
  3. `400 VALIDATION_ERROR` sem detalhe de campo no cadastro de ponto — já coberto pelo cartão existente `lf7FGNul` (P3); referenciar, sem duplicar.
  - Observação de operação (não defeito): dois pontos "Caixa legado" na empresa A (legado global sem CNPJ e um da própria empresa editável) por fixture; rótulos iguais podem confundir.
- **Não provado em hml (coberto por testes locais Go/PostgreSQL do Analista, não em hml):** HEAD/versão da API 1607877, porta 18114, goose 83 e índice 57/41 páginas (não visíveis pela UI; `GET /version` na origem retorna 404 — NEEDS EVIDENCE do Líder/CI/CD na época do parecer, confirmado depois no despacho de publicação); escrita com usuário restrito a CNPJ + `finance:write` (404 opaco fora do escopo); auditoria/rollback por falha forçada; corrida abertura × inativação e descarte de resposta atrasada; estados de falha/offline (Tentar novamente, Salvando, incerteza/timeout/503, sem conexão, sessão expirada, erros de lista 400/401/403/404); largura 320–375 px, leitor de tela, zoom 200%, duas abas reais; correlação com lotes/tesouraria/relatórios/aprovações.
- **Follow-ups na Fila do Trello:** achados 1 e 2 como P3 novos; achado 3 referenciando `lf7FGNul` (existente); follow-ups já existentes de desempenho (`bDGDAYES`, Parcelas/`/v1/companies`) e demais não duplicados.

### Follow-ups

- Criados no fechamento (Fila, P3): (a) lista da seção Pontos de caixa desatualizada atrás do modal após `409 CASH_POINT_INACTIVE` (e comentário de idempotência desatualizado em `CashDialogs.jsx`); (b) texto cru de `VERSION_CONFLICT` no `PATCH` de ponto citando "título" (corrigir no backend; UI já correta).
- Existente referenciado, sem duplicar: `lf7FGNul` — `400 VALIDATION_ERROR` sem detalhe de campo.
- Existente já na Fila: `bDGDAYES` (latência da 1ª carga/`/installments`); demais achados de desempenho não duplicados.
- Lacuna documental opcional (baixa, não bloqueante; sem cartão criado): os pontos sintéticos da #275 não constam do inventário `docs/operations/hml-dados-simulados.md`.
