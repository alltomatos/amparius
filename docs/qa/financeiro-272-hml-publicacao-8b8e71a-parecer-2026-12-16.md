# Parecer — publicação HML #272 + filtro Empresa + allowlist Caddy (8b8e71a)

Data: 16/12/2026 · Revisor: Analista de Sistemas · Base: `main` local até `8b8e71a` (sobre `5d25e06`, `636e1db`, `39f4359`, ... `67dd495`). Pedido do Líder: revisar o commit extra `8b8e71a` (allowlist Caddy), reconciliar o hash do entry JS (`app-XC75CG2N.js`) e confirmar a coerência do estado publicado em HML. Método: leitura do diff e dos contratos, gates locais reexecutados; HML consultado apenas na home pública e no `help:check` local. Sem credenciais de HML.

## Veredito

**`8b8e71a` ACEITO para HML; estado publicado coerente com o que foi liberado.** Não há bloqueante de código, segurança ou allowlist no commit. O hash `app-XC75CG2N.js` corresponde ao build limpo do HEAD e a divergência em relação a `app-L5DR3KPO.js` é esperada pela mudança de docs/help em `5d25e06`. Permanecem como condições de homologação: (1) rotação das credenciais de HML expostas na saída do `docker inspect` do CI/CD e higienização de logs; (2) smoke E2E pelo Testador através da borda (categorias + ajuda + filtro Empresa).

## 1. Commit 8b8e71a — allowlist do Caddy

Diff mínimo (2 arquivos, +22/-3), sem tocar backend nem web:

- `deploy/staging/Caddyfile:148` (`@finance_list`, GET): inclui `/v1/finance/categories`.
- `deploy/staging/Caddyfile:168` (`@finance_create`, POST): inclui `/v1/finance/categories`.
- `deploy/staging/Caddyfile:181` (`@finance_patch`, PATCH): amplia o regex ancorado para `^/v1/finance/(titles/<uuid>/(cost-center|category)|(cash-points|payment-thresholds|categories)/<uuid>)$`.
- `web/control-plane/tests/caddy-finance-allowlist.test.mjs:153-170`: 4 casos liberados e 6 fechados.

Aderência ao contrato e ao client:

| Rota | Backend (`internal/modules/finance/production_http.go`) | Permissão | Client (`web/staging/client-api.js:496-508`) | Borda |
| --- | --- | --- | --- | --- |
| `GET /v1/finance/categories` | `:84` | `finance:read` | `:496` | GET exato, query livre |
| `POST /v1/finance/categories` | `:85` | `finance:write` | `:500` | POST exato, corpo ≤4 KB |
| `PATCH /v1/finance/categories/{id}` | `:86` | `finance:write` | `:504` | PATCH com UUID ancorado, corpo ≤4 KB |
| `PATCH /v1/finance/titles/{id}/category` | `:95` | `finance:write` | `:508` | PATCH com UUID ancorado, corpo ≤4 KB |

Segurança:

- Nenhuma rota administrativa, pública ou de plataforma foi aberta; o bloco continua dentro de `(tenant_auth_api)`, importado só em `hml.amparius.com`.
- O edge só libera método/caminho; autenticação, tenant do principal, RLS, escopo financeiro por CNPJ e RBAC continuam no backend (`production_http.go:78-125`; `finance-titles-payments-v1.md:67-70`). RBAC não muda: leitura `finance:read`, escrita `finance:write`.
- Regex ancorado (`^...$`), sem barra final, sem campos livres; UUID validado por hex canônico. `DELETE/PUT` de categoria, `GET/POST` de item, `PATCH` de coleção e sufixos extras continuam fechados. `PATCH` de título segue aceitando só `cost-center` e `category`.
- Limite de 4 KB é suficiente: nome de categoria tem teto de 256 runas, corpo de reclassificação tem `category_id`, `reason_code` e `expected_version`; o corpo é decodificado com `DisallowUnknownFields` (`http.go:805-828`).

Testes (executados por mim):

```text
node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs  -> tests 69 / pass 69 / fail 0
node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs     -> tests 29 / pass 29 / fail 0
node --test web/control-plane/tests/contract.test.mjs web/control-plane/tests/staging-demo.test.mjs -> tests 20 / pass 20 / fail 0
```

Observação de ambiente: `caddy-cutover-guards.test.mjs` (18 testes) falha **neste Windows** com `NEXT_SRC: parameter null or not set` em `deploy/staging/scripts/caddy-cutover.sh:11`; o commit não toca esses scripts e as demais suítes passam. O total 136/136 relatado pelo CI/CD corresponde às 4 suítes somadas (69+29+20+18) em ambiente compatível. Não é regressão de `8b8e71a`.

P3 (não bloqueia): os testes novos não cobrem barra final `GET /v1/finance/categories/`, `POST /v1/finance/categories/{id}` nem `PATCH /v1/finance/categories` (coleção); o padrão dos casos existentes já fecha esses formatos.

## 2. Hash do entry JS

- Build limpo local no HEAD (`npm --prefix web/staging/app run build`): `entry: app-XC75CG2N.js / app-7592d58e95d5.css`, `Gate de bundle: OK`, financeiro 77,8/90,0 KB, CSS 9,1/11,0 KB. Coincide com o CI/CD e com o asset servido: a home pública `https://hml.amparius.com/` referencia `app-XC75CG2N.js` e `app-7592d58e95d5.css`.
- A divergência é esperada: `build.mjs:50-52,76` gera o catálogo de ajuda a partir de `docs/` e injeta `HELP_CATALOG_HASH` em todos os bundles. `5d25e06` alterou `docs/userguide/erp-financeiro-pagamentos.md`, `erp-financeiro-parcelas.md` e `index-version.txt` (50→51), mudando o hash do manifesto/catálogo (agora `help-7c198459f3c3`) e, por consequência, o conteúdo do entry. `8b8e71a` não mexe em `web/`, então não altera o hash.
- Em `39f4359`/`636e1db` meu build deu `app-L5DR3KPO.js`; `app-YWYDZK6Y.js` era o hash do build local do Frontend naquele momento. Isso não contradiz o parecer de `39f4359`, que registrou a divergência e pediu ao CI/CD publicar e conferir o hash realmente servido — reconciliação agora comprovada: build do HEAD = asset servido = `app-XC75CG2N.js`.
- `help:check` no HEAD: `HELP_OK: 38 páginas, índice 4916 bytes gzip, desktop validado pelo manifesto.`

## 3. Estado publicado (67dd495..5d25e06 + 8b8e71a)

- Histórico local: 13 commits de `67dd495` a `8b8e71a`, todos da #272 ou do filtro Empresa/docs; nenhum commit fora do escopo além do `8b8e71a` aqui revisado. Inclui `d825dbc` (backend liberado), `0840119`+`1b781e9`+`39f4359` (frontend #272 liberado), `636e1db` (filtro Empresa liberado com ressalvas P2), `5d25e06` (fecha a ressalva P2 de documentação: guias de Pagamentos/Parcelas agora descrevem `Nome · CNPJ mascarado` e fallback).
- Migrações: somente `0079_finance_category.sql` e `0080_finance_category_fk_cascade.sql`; nada em `migrations/` mudou depois de `d825dbc` (o que eu liberei). `goose 78→80` e 31 categorias/tenant em 8 tenants são coerentes com o seed da `0079`.
- Web no HEAD: `npm --prefix web/staging/app test` → Node 70/70 e Vitest 38 arquivos / 458 testes passando; `help:check` OK. API publicada em `/version 8b8e71a` (o `/version` é 404 na borda pública, como esperado) e `/readyz ok` são o que o CI/CD reportou; não reexecutei HML autenticado.
- Divergências do que liberei: nenhuma de escopo. As ressalvas P2 já registradas em `636e1db` (rótulo só para empresas vinculadas ao login e perfis `operator`/`auditor` sem `context:read`; cobertura de CNPJ integral só com mudança de contrato) continuam como follow-up, não como condição desta publicação.

## Condições e demandas

1. **P2 — Segurança/operação (dono: CI/CD + Líder):** credenciais de HML apareceram na saída de `docker inspect` do CI/CD, segundo o relatório. Rotacionar os segredos envolvidos (senhas/DSN/tokens), limpar logs/artefatos dessa execução e confirmar que nenhum segredo ficou em arquivo ou relatório. Não é bloqueante do commit `8b8e71a`, mas é condição para considerar HML homologada. Observação adicional de higiene: existe `._hml_credential_20261202.txt` não rastreado na raiz do checkout local (não li o conteúdo; não está em commit); conferir e remover/ignorar.
2. **P2 — Homologação funcional (dono: Testador de Homologação):** com owner DEMO e pela borda HML, provar: aba Categorias carrega (31), criar/renomear/desativar/reativar, reclassificar título com motivo, 401 sem token, 403 de perfil sem `finance:write`, 404 de borda para `DELETE/PUT` e sufixos; 0 CSP/5xx. Verificar também que os guias v7/v9 (filtro Empresa) aparecem na ajuda servida.
3. **P3 — Testes de allowlist:** acrescentar casos fechados de barra final/coleção/item de categorias (opcional; padrão atual já cobre os métodos principais).

## NEEDS EVIDENCE

- Smoke E2E autenticado em HML pelo Testador (item 2) e confirmação de rotação/higienização das credenciais (item 1). Não executei login, escrita nem consulta autenticada em HML; a home pública e os gates locais foram verificados por mim.
