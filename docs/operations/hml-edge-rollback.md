# Rollback do edge (Caddy) na homologação

Status: **verificado em 01/12/2026**, no estado deixado pelo deploy `9c2b0a5`
(merge `423d6f7` sobre a borda `bfb2e00`). Nenhum deploy, restart ou alteração
foi executado nesta verificação: todas as checagens foram de leitura.

Aplica-se a `hml.amparius.com` e `manager.amparius.com`, servidos pelo container
`amparius-staging-https` em `--network host` (TCP 443).

## Veredito

**O rollback de conteúdo para `bfb2e00` é real.** O container parado
`amparius-staging-https-pre-9c2b0a5` não aponta para o diretório publicado em
`9c2b0a5`: ele monta `/etc/amparius-staging/preview-bfb2e00`, um bind somente
leitura para um diretório próprio, com os arquivos de `17:10` preservados. O
diretório servido pelo container no ar é outro, `/etc/amparius-staging/preview-9c2b0a5`
(`19:39`). São diretórios distintos (inodes diferentes), sem symlink.

O Caddyfile também está preservado: os dois containers montam
`/etc/amparius-staging/Caddyfile.bfb2e00` (SHA-256
`ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336`,
mtime `17:10:54`), arquivo anterior à criação do container `pre` (`17:11:08`) e
não reescrito pela publicação de `19:39`.

A ressalva é operacional, não de conteúdo: **o comando "renomear o `pre` para o
nome do live e iniciar", como foi descrito, está incompleto**. O nome
`amparius-staging-https` está em uso e os dois containers disputam a porta 443
em `--network host`; é preciso parar o atual e renomeá-lo antes de promover o
`pre`. O procedimento correto está abaixo.

## Evidência (saídas reais, VPS de homologação, 01/12/2026)

Container em produção no momento da checagem e containers de borda preservados:

```text
$ docker ps -a --filter name=amparius-staging-https --format 'table {{.Names}}\t{{.Status}}\t{{.Image}}\t{{.CreatedAt}}'
NAMES                                   STATUS                      IMAGE          CREATED AT
amparius-staging-https                  Up 23 minutes               003a97808e78   2026-12-01 19:41:15 +0100 CET
amparius-staging-https-pre-9c2b0a5      Exited (0) 23 minutes ago   003a97808e78   2026-12-01 17:11:08 +0100 CET
amparius-staging-https-pre-bfb2e00      Exited (0) 3 hours ago      003a97808e78   2026-12-01 14:20:21 +0100 CET
amparius-staging-https-pre-01ce119      Exited (0) 6 hours ago      003a97808e78   2026-11-30 23:39:08 +0100 CET
... (demais bordas históricas preservadas)
```

Mounts dos dois containers do deploy em análise:

```text
$ docker inspect -f '{{json .Mounts}}' amparius-staging-https-pre-9c2b0a5
[{"Type":"bind","Source":"/etc/amparius-staging/Caddyfile.bfb2e00","Destination":"/etc/caddy/Caddyfile","Mode":"ro","RW":false,"Propagation":"rprivate"},{"Type":"bind","Source":"/etc/amparius-staging/preview-bfb2e00","Destination":"/srv/amparius-preview","Mode":"ro","RW":false,"Propagation":"rprivate"},{"Type":"volume","Name":"amparius-staging-caddy-data","Source":"/var/lib/docker/volumes/amparius-staging-caddy-data/_data","Destination":"/data","Driver":"local","Mode":"z","RW":true,"Propagation":""},{"Type":"volume","Name":"amparius-staging-caddy-config","Source":"/var/lib/docker/volumes/amparius-staging-caddy-config/_data","Destination":"/config","Driver":"local","Mode":"z","RW":true,"Propagation":""}]

$ docker inspect -f '{{json .Mounts}}' amparius-staging-https
[{"Type":"bind","Source":"/etc/amparius-staging/Caddyfile.bfb2e00","Destination":"/etc/caddy/Caddyfile","Mode":"ro","RW":false,"Propagation":"rprivate"},{"Type":"bind","Source":"/etc/amparius-staging/preview-9c2b0a5","Destination":"/srv/amparius-preview","Mode":"ro","RW":false,"Propagation":"rprivate"},{"Type":"volume","Name":"amparius-staging-caddy-data","Source":"/var/lib/docker/volumes/amparius-staging-caddy-data/_data","Destination":"/data","Driver":"local","Mode":"z","RW":true,"Propagation":""},{"Type":"volume","Name":"amparius-staging-caddy-config","Source":"/var/lib/docker/volumes/amparius-staging-caddy-config/_data","Destination":"/config","Driver":"local","Mode":"z","RW":true,"Propagation":""}]
```

Prova de que o conteúdo é distinto e o diretório antigo está intacto:

```text
$ diff -rq /etc/amparius-staging/preview-bfb2e00 /etc/amparius-staging/preview-9c2b0a5
Only in .../preview-9c2b0a5/app/dist: AuthenticatedApp-DHZL26I2.js
Only in .../preview-bfb2e00/app/dist: AuthenticatedApp-QIVX3Q44.js
Only in .../preview-bfb2e00/app/dist: app-EGFRR7JX.js
Only in .../preview-9c2b0a5/app/dist: app-N6GTUDVI.js
Files .../preview-bfb2e00/app/index.html and .../preview-9c2b0a5/app/index.html differ
```

`preview-bfb2e00/app/index.html` referencia `app-EGFRR7JX.js`; a publicação nova
referencia `app-N6GTUDVI.js`. O diretório `preview-bfb2e00` tem inode `67223`,
criado às `17:10`, e nada em execução o monta. O `preview-9c2b0a5` tem inode
`1577337`, criado às `19:39`.

Imagem idêntica nos dois containers (não há pull nem troca de binário no
rollback):

```text
$ docker inspect -f '{{.Name}} Config.Image={{.Config.Image}}' amparius-staging-https amparius-staging-https-pre-9c2b0a5
/amparius-staging-https Config.Image=caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
/amparius-staging-https-pre-9c2b0a5 Config.Image=caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
```

Estado de parada controlada (o `pre` foi parado explicitamente; a política é
`unless-stopped`, então ele não volta sozinho):

```text
Status=exited Restart={"Name":"unless-stopped","MaximumRetryCount":0} Net=host
started=2026-12-01T16:11:08Z finished=2026-12-01T18:41:15Z
```

## Cache ACME

Os dois containers compartilham os mesmos volumes de estado do Caddy, então o
rollback **não** dispara nova emissão de certificado:

- `amparius-staging-caddy-data` → `/data`
- `amparius-staging-caddy-config` → `/config`

O certificado de `hml.amparius.com` está no volume e foi reaproveitado na
publicação de `9c2b0a5`:

```text
subject=CN=hml.amparius.com
issuer=C=US, O=Let's Encrypt, CN=YE1
notBefore=Nov 26 15:29:15 2026 GMT
notAfter=Feb 24 15:29:14 2027 GMT
```

Nos logs do edge iniciado às `19:41` não há `obtaining certificate` nem
`obtained certificate`; apenas a habilitação do gerenciamento automático e a
limpeza periódica do storage, o que confirma reutilização do cache. O risco de
reemissão só existiria se o volume `amparius-staging-caddy-data` fosse removido.

## Procedimento correto de rollback do edge

### Pré-checagens (somente leitura)

```sh
# 1. O Caddyfile do container de rollback é o esperado?
sha256sum /etc/amparius-staging/Caddyfile.bfb2e00
# esperado: ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336

# 2. A prévia antiga está íntegra?
test -f /etc/amparius-staging/preview-bfb2e00/app/dist/app-EGFRR7JX.js && echo bfb2e00-ok

# 3. O container de rollback aponta para a prévia antiga?
docker inspect -f '{{json .Mounts}}' amparius-staging-https-pre-9c2b0a5
# esperado: bind .../preview-bfb2e00 -> /srv/amparius-preview
```

Se o SHA do Caddyfile não bater, **não promova o container**: restaure primeiro
o arquivo de configuração correspondente ao `bfb2e00` (o Caddyfile é montado por
caminho, não versionado dentro do container) e valide com:

```sh
docker run --rm --network none \
  -v /etc/amparius-staging/Caddyfile.bfb2e00:/etc/caddy/Caddyfile:ro \
  caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0 \
  caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
```

### Execução

O nome do container no ar precisa ser liberado antes, porque os dois usam a
porta 443 em `--network host` e não podem rodar ao mesmo tempo.

```sh
docker stop amparius-staging-https
docker rename amparius-staging-https amparius-staging-https-pos-9c2b0a5
docker rename amparius-staging-https-pre-9c2b0a5 amparius-staging-https
docker start amparius-staging-https
```

O container que estava no ar é preservado com o nome
`amparius-staging-https-pos-9c2b0a5` para análise; não remova enquanto o
incidente não estiver encerrado.

### Validação pós-rollback

```sh
curl -fsS https://hml.amparius.com/healthz
curl -fsS https://hml.amparius.com/readyz
curl -fsS https://hml.amparius.com/ -o /dev/null
curl -fsS https://manager.amparius.com/ -o /dev/null
curl -sS -o /dev/null -w '%{http_code}\n' https://hml.amparius.com/_dev/      # 404
curl -sS -o /dev/null -w '%{http_code}\n' https://hml.amparius.com/v1/context # 404

# O HTML servido deve voltar a apontar para o bundle antigo:
curl -fsS https://hml.amparius.com/app/ | grep -o 'app-[A-Z0-9]*\.js'   # app-EGFRR7JX.js

# O certificado não deve ter sido reemitido:
docker logs --since 5m amparius-staging-https 2>&1 | grep -iE 'obtaining|obtained certificate' || echo 'sem reemissao'
```

### Voltar o rollback (retornar a `9c2b0a5`)

```sh
docker stop amparius-staging-https
docker rename amparius-staging-https amparius-staging-https-pre-bfb2e00
docker rename amparius-staging-https-pos-9c2b0a5 amparius-staging-https
docker start amparius-staging-https
```

## Recuperação se o container ou o diretório antigo sumirem

O container `pre` e o diretório `preview-bfb2e00` **são** o material de
rollback. Nunca rode `docker container prune`, `docker system prune` ou limpeza
de `/etc/amparius-staging/preview-*`.

Se apenas o diretório for perdido, restaure o backup feito antes da publicação:

```sh
ls -l /opt/amparius-staging-backups/preview-bfb2e00-20261201T183918Z.tar.gz
sha256sum /opt/amparius-staging-backups/preview-bfb2e00-20261201T183918Z.tar.gz
# 36880b79af2defe7ae032abb6b749a133041573ae2e84611d7ea5928730c0025

tar -xzf /opt/amparius-staging-backups/preview-bfb2e00-20261201T183918Z.tar.gz \
  -C /etc/amparius-staging
# o tar contém o diretório preview-bfb2e00/ no topo
```

Se o container `pre` também tiver sido perdido, recrie-o com a mesma definição
(após parar e renomear o container no ar, como acima):

```sh
docker run -d --name amparius-staging-https --restart unless-stopped --network host \
  -v /etc/amparius-staging/Caddyfile.bfb2e00:/etc/caddy/Caddyfile:ro \
  -v /etc/amparius-staging/preview-bfb2e00:/srv/amparius-preview:ro \
  -v amparius-staging-caddy-data:/data \
  -v amparius-staging-caddy-config:/config \
  caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
```

O backup `container-amparius-staging-https-20261201T183918Z.json` guarda o
`docker inspect` do container que estava no ar, útil para conferir a definição
antes de recriar; ele não substitui o comando acima.

## Limites e riscos

1. **Caddyfile é bind por caminho.** O container `pre` monta
   `Caddyfile.bfb2e00`; se um deploy futuro reescrever esse arquivo no lugar, o
   rollback carregará a configuração nova. A prática correta é instalar sempre
   `Caddyfile.<sha>` novo e nunca reescrever o arquivo de um commit anterior.
   Por isso a pré-checagem de SHA-256 é obrigatória.
2. **O tar.gz cobre a prévia, não o Caddyfile.** Preserve também
   `Caddyfile.<sha>` de cada publicação.
3. **Rollback do edge não reverte API nem schema.** A imagem da API continua a
   mesma; o rollback da API segue `scripts/rollback-staging.ps1` e o banco é
   forward-only.
4. **A prévia antiga não é reescrita pela publicação.** A publicação cria
   `preview-<sha>` novo; o diretório anterior permanece somente leitura. Ainda
   assim, a checagem de inode/mtime faz parte do procedimento.

## Registro

- Arquivo: `docs/operations/hml-edge-rollback.md`
- Branch: `ops/hml-edge-rollback`, criada a partir de `9c2b0a5`
- Verificação: 01/12/2026, leitura apenas, sem deploy e sem restart
- Referência: `docs/userguide/operacao-staging.md` (seção "Instalar o edge")
