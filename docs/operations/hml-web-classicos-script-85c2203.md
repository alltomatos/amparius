# Instalacao do web-classicos.sh (85c2203) na VPS de hml

Data: 09/12/2026. Cartao 0aG5IhXI (D1-D6, PR #237, main `85c2203`). Parecer do Analista:
APROVADO COM RESSALVAS (`docs/qa/pr237-web-classicos-d1-d6-e76d255-parecer.md`).
So o script foi instalado; nenhum web, API, borda ou Caddy foi tocado.

## Hashes (VPS, `/opt/amparius-staging-releases/detalhe-usuario-3525462`)
| Arquivo | Antes | Depois |
|---|---|---|
| `web-classicos.sh` | `afdb37110394c029c6efd1a88129476bb44dfe9272000a9f1290bcfad02c5042` | `3e0de504a660b0683291dbe502d5de0d80ceb566b6432aa24fe600a1dfeddf87` (= `git show 85c2203:deploy/staging/web-classicos.sh`) |
| `web-cutover.sh` | `b028b32f4f9f0eb49a78f24c0deccff14809d51bb6e06c318c202b0a065e0078` | igual (inalterado, w9TVHbBA) |

Copia do script anterior: `web-classicos.sh.pre-85c2203` (SHA do antes). Instalado com `install -m755`
a partir de arquivo conferido por SHA-256 no destino temporario.

## Verify real (somente leitura), exit 0
`web-classicos.sh verify classicos-src-e5faa83 <preview> https://hml.amparius.com` contra o web e5faa83
ja publicado: 11 arquivos "disco OK" e 7 "servido OK" (4 de `app/` e `login.js`, `route-guard.js`,
`company-switch-ui.js` da raiz): `client-api.js` `41b635d0...`, `auth-catalog.js` `aae45f29...`,
`auth-session.js` `c0fcd102...`, `company-switch.js` `315531ea...`, `login.js` `15a74532...`,
`route-guard.js` `7d15f6c5...`, `company-switch-ui.js` `06bd0b7b...`. Primeira conferencia real do
hash servido dos 3 da raiz.

## Rollback do script
`cp -a web-classicos.sh.pre-85c2203 web-classicos.sh` (SHA esperado `afdb3711...5042`).

## Ressalvas
- O `publish` segue provado so de forma indireta (a saida do `publish` do e5faa83 nao foi preservada);
  o novo `publish` nao foi exercido contra a VPS, apenas `verify`.
- `verify` com `base_url` sai 4 quando o servido nao responde e nao reverte (D5): quem automatizar deve tratar.
