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

## Pendências

- Ronaldo valida no navegador, com sessão autenticada, a abertura, a
  movimentação e o fechamento. A publicação ainda carece dessa evidência.
- Rotacionar a senha inicial do proprietário de homologação.
- Definir no backend a regra de que quem abre opera o caixa e
  disponibilizar o nome do operador.

[Publicação inicial](hml-app-publicacao.md) ·
[ADR 0052](../adr/0052-shadcn-tailwind-preact-compat.md) ·
[Guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md)
