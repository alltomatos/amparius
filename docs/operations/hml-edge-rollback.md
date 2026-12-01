# Rollback do edge (Caddy) na homologação

Status: **verificado em 01/12/2026**, no estado deixado pelo deploy `9c2b0a5`
(merge `423d6f7` sobre a borda `bfb2e00`). Nenhum deploy, restart ou alteração
foi executado nesta verificação: todas as checagens foram de leitura.

Revisão de 01/12/2026 (commit seguinte a `9942a8c`): corrige o passo de
**reverter o rollback**, que falhava em silêncio e deixava o operador na versão
anterior achando ter voltado; parametriza as pré-checagens por `<sha>`; exige
prova do `index.html`, não só do arquivo do bundle; troca o rollback da API por
caminho que existe na VPS Linux; e documenta a guarda de instalação do
`Caddyfile.<sha>` e o fallback correto do `tar`. Continua sem execução de
rollback: só leitura e correção de documento.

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

## Nomes dos containers e o que cada um guarda

`docker rename` falha se o nome de destino já existir, e nome de container é
global e persiste mesmo com o container parado. Por isso o procedimento sempre
confere os nomes **antes** de parar qualquer coisa: um `stop` seguido de
`rename` que falha deixa a homologação fora do ar.

Estado em 01/12/2026, logo após a publicação de `9c2b0a5`:

| Nome | Estado | Conteúdo que ele monta |
| --- | --- | --- |
| `amparius-staging-https` | no ar | `preview-9c2b0a5` — bundle `app-N6GTUDVI.js` |
| `amparius-staging-https-pre-9c2b0a5` | parado | `preview-bfb2e00` — bundle `app-EGFRR7JX.js` |
| `amparius-staging-https-pre-bfb2e00` | parado (14:20:21) | estado de `01ce119`; confira com `docker inspect` antes de usar |
| `amparius-staging-https-pos-9c2b0a5` | **não existe** até o primeiro rollback | — |

**Não existe `Caddyfile.9c2b0a5`.** Os commits `bfb2e00` e `9c2b0a5` têm o
mesmo Caddyfile, e o container de `9c2b0a5` monta
`/etc/amparius-staging/Caddyfile.bfb2e00`. Quem procurar `Caddyfile.9c2b0a5` não
vai achar, e não deve criar um: o caminho do bind é o do container, não o do
commit que ele serve. Descubra sempre pelo `docker inspect` do próprio
container, como faz a pré-checagem abaixo — nunca monte o caminho por
convenção.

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

## Procedimento de rollback do edge

As variáveis abaixo servem às três partes (ida, validação e reverter). Ajuste
`target`, `parked` e `expect_bundle` ao par que você está movendo; o resto do
procedimento não muda.

```sh
live=amparius-staging-https

# Ida: 9c2b0a5 -> bfb2e00
target=amparius-staging-https-pre-9c2b0a5   # guarda o estado anterior
parked=amparius-staging-https-pos-9c2b0a5   # estaciona o container no ar
expect_bundle=app-EGFRR7JX.js

# Reverter: a seção "Reverter o rollback" redefine estas quatro variáveis para
# apontar de volta a 9c2b0a5; não reaproveite os valores da ida.
```

### Pré-checagens (somente leitura)

```sh
# 0. Nomes. Nome de container é global e persiste parado: um rename que falha
#    DEPOIS do stop derruba a homologação. Ancore o filtro com ^...$, porque
#    `-f name=` casa por substring e amparius-staging-https casa com
#    amparius-staging-https-pre-9c2b0a5.
test -n "$(docker ps -a -q -f name=^${target}$)" || { echo "alvo ausente"; exit 1; }
test -z "$(docker ps -a -q -f name=^${parked}$)" || { echo "estacionamento ocupado"; exit 1; }

# 1. Descubra os binds no próprio container. Não monte o caminho por convenção:
#    Caddyfile.<sha-do-conteudo> pode não existir (é o caso de 9c2b0a5).
caddy=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/etc/caddy/Caddyfile"}}{{.Source}}{{end}}{{end}}' "$target")
preview=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/srv/amparius-preview"}}{{.Source}}{{end}}{{end}}' "$target")
echo "caddy=$caddy"
echo "preview=$preview"
# esperado hoje: caddy=/etc/amparius-staging/Caddyfile.bfb2e00
#                preview=/etc/amparius-staging/preview-bfb2e00

# 2. O Caddyfile é o esperado?
sha256sum "$caddy"
# esperado: ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336

# 3. A prévia antiga está íntegra E o index.html aponta para o bundle certo.
#    Só existir o arquivo do bundle não prova nada: um index.html com hash
#    diferente serve 404 no navegador, e o container sobe normalmente.
test -f "$preview/app/dist/$expect_bundle" || { echo "bundle ausente"; exit 1; }
grep -q "$expect_bundle" "$preview/app/index.html" || { echo "index.html nao aponta para $expect_bundle"; exit 1; }
echo "previa-ok"

# 4. O container parado é o que foi preservado (o alvo do rollback)?
docker inspect -f '{{.State.Status}} {{.Config.Image}}' "$target"
# esperado: exited caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
```

Se o SHA do Caddyfile não bater, **não promova o container**: restaure primeiro
o arquivo de configuração correspondente ao commit daquele container (o
Caddyfile é montado por caminho, não versionado dentro do container) e valide
com:

```sh
docker run --rm --network none \
  -v "$caddy:/etc/caddy/Caddyfile:ro" \
  caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0 \
  caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
```

### Execução

O nome do container no ar precisa ser liberado antes, porque os dois usam a
porta 443 em `--network host` e não podem rodar ao mesmo tempo.

```sh
docker stop "$live"
docker rename "$live" "$parked"
docker rename "$target" "$live"
docker start "$live"
```

Ordem exata: `stop` → estacionar o que estava no ar → renomear o alvo para
`$live` → `start`. Não inverta: sem o `stop`, o `rename` falha porque o
container está rodando e o nome `$live` está ocupado.

Se algum `rename` falhar depois do `stop`, o container que estava no ar ainda
existe, parado e talvez já renomeado. Volte o estado anterior antes de tentar de
novo:

```sh
docker rename "$parked" "$live" 2>/dev/null || true   # no-op se o 1o rename falhou
docker start "$live"
```

O container que estava no ar é preservado com o nome em `$parked` para análise;
não remova enquanto o incidente não estiver encerrado.

### Validação pós-rollback

`docker start` retorna `0` mesmo quando o Caddy morre em seguida (porta 443
tomada por outro processo, Caddyfile inválido, bind ausente). **A prova é o
status**, não o código de saída.

```sh
# 1. O container está de fato rodando?
docker inspect -f '{{.State.Status}}' "$live"        # running
docker logs --tail 20 "$live" 2>&1

# 2. As superfícies respondem
curl -fsS https://hml.amparius.com/healthz
curl -fsS https://hml.amparius.com/readyz
curl -fsS https://hml.amparius.com/ -o /dev/null
curl -fsS https://manager.amparius.com/ -o /dev/null
curl -sS -o /dev/null -w '%{http_code}\n' https://hml.amparius.com/_dev/      # 404
curl -sS -o /dev/null -w '%{http_code}\n' https://hml.amparius.com/v1/context # 404

# 3. O HTML servido aponta para o bundle esperado (o que o navegador carrega):
curl -fsS https://hml.amparius.com/ | grep -o 'app-[A-Z0-9]*\.js'   # $expect_bundle

# 4. O certificado não deve ter sido reemitido:
docker logs --since 5m "$live" 2>&1 | grep -iE 'obtaining|obtained certificate' || echo 'sem reemissao'
```

Se o status não for `running`, não anuncie o rollback como feito: corrija a
causa nos logs ou religue o container estacionado (`docker start "$parked"`)
para voltar ao estado anterior.

### Reverter o rollback (retornar a `9c2b0a5`)

Depois da promoção de `bfb2e00`, o nome `amparius-staging-https-pre-9c2b0a5`
fica **livre** (o container que o usava virou o `$live`). É esse nome que recebe
o estado de `bfb2e00`, e o `$parked` — que guarda `9c2b0a5` — volta a ser o
`$live`.

```sh
# Autocontido: redefine as variáveis para o sentido inverso.
live=amparius-staging-https
target=amparius-staging-https-pre-9c2b0a5    # fica livre depois da promoção
parked=amparius-staging-https-pos-9c2b0a5    # guarda o 9c2b0a5
expect_bundle=app-N6GTUDVI.js

# Nomes livres/ocupados ANTES do stop: um segundo revert com os nomes errados
# falha depois do stop e deixa a homologação fora do ar.
test -z "$(docker ps -a -q -f name=^${target}$)" || { echo "target ocupado"; exit 1; }
test -n "$(docker ps -a -q -f name=^${parked}$)" || { echo "parked ausente"; exit 1; }

docker stop "$live"
docker rename "$live" "$target"     # devolve o bfb2e00 ao nome de rollback
docker rename "$parked" "$live"     # o 9c2b0a5 volta a ser o container no ar
docker start "$live"

# Prova de que voltou de fato:
docker inspect -f '{{.State.Status}}' "$live"                        # running
curl -fsS https://hml.amparius.com/ | grep -o 'app-[A-Z0-9]*\.js'    # app-N6GTUDVI.js
```

O nome existe, é único e fica em uso durante o `stop`: usar
`amparius-staging-https-pre-bfb2e00` como destino, como estava escrito antes,
não funciona — esse nome já pertence ao container de `01ce119` (14:20:21). O
`rename` falha, o `$live` continua servindo `bfb2e00`, o `rename` seguinte
também falha e o `start` religa `bfb2e00`: o operador acha que reverteu e segue
na versão anterior. É exatamente por isso que a validação do bundle é
obrigatória no fim.

Depois do revert, `$target` guarda `bfb2e00` (material do próximo rollback) e
`$parked` fica livre. O ciclo ida/reverter pode repetir sem renomear nada à mão.

## Rollback da API (fora do edge)

O rollback do edge não troca a imagem da API. O caminho real na VPS é o
Compose de `/opt/amparius-staging/deploy/staging`, com `API_IMAGE` no `.env`.

```sh
cd /opt/amparius-staging/deploy/staging

# 1. Guarde o .env atual antes de editar (o arquivo tem segredos: 0600, root).
cp -a .env "/opt/amparius-staging-backups/env-$(date -u +%Y%m%dT%H%M%SZ).bak"

# 2. Aponte para a imagem anterior e suba só a API.
#    Ex.: API_IMAGE=amparius-api:staging-previous-01ce119
sed -i 's|^API_IMAGE=.*|API_IMAGE=amparius-api:staging-previous-01ce119|' .env
grep -q '^API_IMAGE=amparius-api:staging-previous-01ce119$' .env ||
  { echo 'API_IMAGE nao foi ajustado: confira se a linha existe no .env' >&2; exit 1; }
docker compose up -d --no-deps api

# 3. Confirme saúde depois de voltar.
curl -fsS https://hml.amparius.com/healthz
curl -fsS https://hml.amparius.com/readyz
```

`scripts/rollback-staging.ps1` é wrapper PowerShell do Compose local e **não
roda na VPS Linux**; não é caminho de rollback de homologação. As imagens
anteriores ficam no registro local da VPS com a tag
`amparius-api:staging-previous-<sha>`; confira com `docker image ls
amparius-api` antes de editar o `.env`.

Consequência de reverter pela metade: o cliente antigo (bundle de `bfb2e00`)
**não traduz** o `403 CASH_SESSION_NOT_OPENER` — o operador vê um erro genérico
em vez da mensagem de "somente quem abriu a sessão". Reverter só o edge para
`bfb2e00` com a API nova deixa esse caso sem tradução; reverter só a API com o
cliente novo deixa a tela esperando `opened_by_name`. Registre qual dos dois
lados foi revertido e por quê.

O banco é forward-only: nenhum desses passos desfaz migração. Desfazer schema
exige migração nova, nunca `down`.

## Recuperação se o container ou o diretório antigo sumirem

O container `pre` e o diretório `preview-bfb2e00` **são** o material de
rollback. Nunca rode `docker container prune`, `docker system prune` ou limpeza
de `/etc/amparius-staging/preview-*`.

### Diretório da prévia perdido

Restaure o backup extraindo para um diretório temporário e **trocando** o
diretório inteiro. Não extraia por cima do que sobrou: extrair sobre um
diretório parcial mantém os arquivos do backup e os do parcial misturados, e o
`index.html` pode acabar apontando para um bundle que não existe.

```sh
backup=/opt/amparius-staging-backups/preview-bfb2e00-20261201T183918Z.tar.gz
sha256sum "$backup"
# 36880b79af2defe7ae032abb6b749a133041573ae2e84611d7ea5928730c0025

stage=$(mktemp -d)
tar -xzf "$backup" -C "$stage"
test -d "$stage/preview-bfb2e00" || { echo 'tar sem preview-bfb2e00 no topo' >&2; exit 1; }
test -f "$stage/preview-bfb2e00/app/dist/app-EGFRR7JX.js" || { echo 'backup incompleto' >&2; exit 1; }

# Preserve o que sobrou para análise, em vez de apagar.
if [ -e /etc/amparius-staging/preview-bfb2e00 ]; then
  mv /etc/amparius-staging/preview-bfb2e00 \
     "/etc/amparius-staging/preview-bfb2e00.corrompido-$(date -u +%Y%m%dT%H%M%SZ)"
fi
mv "$stage/preview-bfb2e00" /etc/amparius-staging/preview-bfb2e00
rmdir "$stage"
```

**Restaure antes de qualquer `start`.** Se o caminho do bind não existir quando
o container sobe, o Docker o recria como diretório vazio; o Caddy sobe
normalmente e passa a servir `404` em tudo, com status `running`. O sintoma
parece problema de aplicação e não é.

### Container `pre` também perdido

Recrie-o com a mesma definição, depois de parar e renomear o container no ar
como no procedimento. O caminho do Caddyfile é o que o `docker inspect` do
container perdido mostrava (hoje `Caddyfile.bfb2e00`); se ele também sumiu,
reinstale-o com a guarda do [guia de operação](../userguide/operacao-staging.md#instalar-o-edge).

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

### Prévia reconstruída a partir do commit (recuperação simétrica)

Se o diretório sumiu e não há backup utilizável, reconstrua do commit em vez de
inventar conteúdo. É o mesmo caminho da publicação, no checkout da VPS:

```sh
cd /opt/amparius-staging
git fetch origin
git checkout --detach bfb2e00            # o commit do conteúdo perdido
cd web/staging/app && npm ci && npm run build && cd -

release=/etc/amparius-staging/preview-bfb2e00
test ! -e "$release" || { echo "remova ou renomeie $release antes: prepare-preview exige diretorio inexistente" >&2; exit 1; }
sh deploy/staging/prepare-preview.sh "$release"

# Confira o que o index.html publicado aponta, não só o que existe em dist/.
grep -o 'app-[A-Z0-9]*\.js' "$release/app/index.html"    # app-EGFRR7JX.js
```

O `prepare-preview.sh` faz `mkdir "$destination"` e aborta com diretório
existente (`set -eu`), e exige `web/staging/app/dist` construído. O nome do
bundle vem do hash de conteúdo, então uma reconstrução limpa do mesmo commit
deve reproduzir `app-EGFRR7JX.js`; se o hash mudar, o build não é o mesmo — não
publique.

## Limites e riscos

1. **Caddyfile é bind por caminho.** Um container parado de rollback aponta para
   `Caddyfile.<sha>`, e `install -D` sobrescreve esse arquivo em silêncio: um
   redeploy do mesmo commit com árvore suja regrava o `Caddyfile.<sha>` e o
   container de rollback daquele sha passa a carregar a configuração nova. Por
   isso o [guia de operação](../userguide/operacao-staging.md#instalar-o-edge)
   exige árvore limpa e recusa sobrescrever arquivo existente. A pré-checagem de
   SHA-256 continua obrigatória.
2. **O tar.gz cobre a prévia, não o Caddyfile.** Preserve também
   `Caddyfile.<sha>` de cada publicação. Restaure sempre em diretório temporário
   e troque o diretório inteiro, antes de qualquer `start`.
3. **Rollback do edge não reverte API nem schema.** A imagem da API continua a
   mesma; o rollback da API está na seção própria (Compose em
   `/opt/amparius-staging/deploy/staging`, `API_IMAGE` no `.env`) e o banco é
   forward-only.
4. **A prévia antiga não é reescrita pela publicação.** A publicação cria
   `preview-<sha>` novo; o diretório anterior permanece somente leitura. Ainda
   assim, a checagem de inode/mtime faz parte do procedimento.
5. **`docker start` não prova nada sozinho.** Ele retorna `0` mesmo quando o
   Caddy morre por porta tomada. Só o `State.Status` e o HTML servido provam o
   rollback.

## Registro

- Arquivo: `docs/operations/hml-edge-rollback.md`
- Branch: `ops/hml-edge-rollback`, criada a partir de `9c2b0a5`
- Verificação: 01/12/2026, leitura apenas, sem deploy e sem restart
- Correção: 01/12/2026, passo de reverter, pré-checagens, guarda do
  `Caddyfile.<sha>`, fallback do `tar` e rollback da API; nada executado na VPS
- Referência: `docs/userguide/operacao-staging.md` (seção "Instalar o edge")
