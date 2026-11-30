# ADR 0051 — A raiz do subdomínio do client web serve o client web

Status: aceita (30/11/2026, decisão de Ronaldo; aplicada em hml).

## Contexto

O ADR 0045 reservou três domínios separados: `hml.amparius.com` (homologação),
`app.amparius.com` (produção, futuro) e `manager.amparius.com` (control plane).
O client web novo (Preact, CW-01..CW-06) foi publicado em `/app/`, ao lado da
home antiga na raiz. Ronaldo decidiu que o subdomínio já é próprio do client
web e não deve depender de subpasta na URL.

## Decisão

Opção (a): o bloco `hml.amparius.com` do Caddy passa a servir a raiz a partir
de `/srv/amparius-preview/app` (`/`, `/index.html`, `/config.js`, `/dist/*`),
com a CSP estrita já usada no `/app` (`style-src 'self'`, sem `unsafe-inline`).
`/app` e `/app/*` respondem `308` para `/`. A home antiga (`index.html`,
`client-demo.js`, `client-live.js`) foi aposentada: não é mais copiada por
`prepare-preview.sh` nem roteada. `login.html` legado e seus assets continuam
publicados como caminho de rollback. As URLs do client web são relativas
(`./dist/app.js`), então o mesmo build funciona na raiz e em subpasta.
Em produção, `app.amparius.com` seguirá o mesmo desenho.

Opção (b) (mover fisicamente os arquivos para a raiz do pacote) foi descartada:
mexeria no layout do pacote e em CI sem ganho, pois o Caddy já aponta o `root`.

## Consequências

- `manager.amparius.com` não muda (mesma CSP, `/app/` continua 404).
- Links antigos para `/app/` seguem funcionando via redirecionamento.
- A rota `/v1/*` exposta na borda é a mesma; nenhuma rota nova.
- Rollback: religar `amparius-staging-https-pre-<sha>` (ver runbook).
