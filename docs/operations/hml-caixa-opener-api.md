# API do Caixa em homologação — quem abriu opera

Registro de 01/12/2026 para `hml.amparius.com`. O deploy atualizou somente
a API com `docker compose up -d --no-deps api`, sem migração nova.
A fatia restringe movimentos e fechamento a quem abriu a sessão e inclui
`opened_by_name` na listagem e no detalhe.

## Imagem e rastreabilidade

O commit de referência é `28c2f24` na branch `ops/hml-caixa-opener-int`,
merge de `b75663f` e `01ce119`, sem PR. A imagem em execução é
`amparius-api:staging-290d15d` (ID abreviado `sha256:a16e4980…4c03`).
O registro do deploy informa que a mesma imagem recebeu a tag
`amparius-api:staging-28c2f24`, sem reimplantação. O código Go dos dois
commits é idêntico.

O primeiro commit, `290d15d`, ficou com um único pai após uma troca de
branch com merge pendente. O Analista reprovou a rastreabilidade dessa
revisão. O commit `28c2f24` a substituiu com os dois pais esperados.
Antes de publicar uma revisão de integração, confira os pais com
`git show -s --format='%h %P' <commit>`.

## Verificações registradas pelo Analista

| Verificação | Resultado |
| --- | --- |
| `GET /healthz` e `GET /readyz` | 200 |
| `GET` e `POST /v1/finance/cash-sessions` sem token | 401 |
| `GET /v1/finance/titles` e `GET /v1/companies` sem token | 401 |
| `/_dev/`, `/painel/` e `/v1/context` | 404 |

A publicação recebeu PASS do Analista para essas verificações. Seguem
sem evidência em homologação o fluxo autenticado que deve devolver
`403 CASH_SESSION_NOT_OPENER`, a presença de `opened_by_name` nas
respostas autenticadas e o comportamento da tela de Caixa.

`TestControlPlaneHTTPComIdentidadeDeTeste` falhou no PostgreSQL
descartável do Analista porque o ambiente não tinha o schema
`entitlement`. A falha foi atribuída à preparação do ambiente de teste.

## Rollback da API

Na VPS de homologação, em `/opt/amparius-staging/deploy/staging`, ajuste
`API_IMAGE=amparius-api:staging-previous-01ce119` no `.env`. A cópia
anterior do arquivo está em
`/opt/amparius-staging-backups/env-pre-290d15d.bak`.

```sh
cd /opt/amparius-staging/deploy/staging
docker compose up -d --no-deps api
```

Confirme que `/healthz` e `/readyz` voltaram a responder 200.

## Backlog

No caminho não estrito de desenvolvimento, o replay de um movimento
ainda pula a verificação de quem abriu a sessão. Se a rota dev passar
a autenticar o ator, aplicar a verificação do caminho estrito.

[Runbook do client web](hml-app-publicacao.md) ·
[Contrato de sessões de caixa](../contracts/finance-cash-sessions-v2.md)
