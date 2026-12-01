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

## Pendências

- Ronaldo valida no navegador, com sessão autenticada, a abertura, a
  movimentação e o fechamento. A publicação ainda carece dessa evidência.
- Rotacionar a senha inicial do proprietário de homologação.
- Definir no backend a regra de que quem abre opera o caixa e
  disponibilizar o nome do operador.

[Publicação inicial](hml-app-publicacao.md) ·
[ADR 0052](../adr/0052-shadcn-tailwind-preact-compat.md) ·
[Guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md)
