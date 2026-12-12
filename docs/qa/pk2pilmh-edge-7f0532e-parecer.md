# Parecer de borda — `7f0532e` (allowlist do Caddy) + `c5a9d8e` (runbook §7.13)

Data: 12/12/2026 · Analista de Sistemas · pK2PIlMh
Escopo: revisão de borda do que ainda não constava no parecer de 486253c/803b805.
Sem commit. Tudo local + sondas HTTP na borda pública de hml.

## Veredito

**Push de `7f0532e` + `c5a9d8e` LIBERADO.** **Testador liberado** para a homologação.

O diff abre exatamente uma rota — `GET /v1/finance/approvals/{uuid}` —, não abre
nenhum método, prefixo ou sufixo vizinho, e o comportamento observado na borda
confere com o arquivo do repositório. As ressalvas abaixo são de documentação e
de cobertura de teste; nenhuma exige mudar a regra antes do push.

## 1) Superfície aberta por `7f0532e`

Diff: um único hunk em `deploy/staging/Caddyfile` (acrescenta
`|approvals/<uuid>` dentro do grupo já existente de `@finance_detail`) e 15
linhas de caso novo em `web/control-plane/tests/caddy-finance-allowlist.test.mjs`.
Nada mais.

- A regex continua ancorada em `^…$`; a única alternativa nova é
  `approvals/` + UUID de 36 caracteres. Nenhum subcaminho casa.
- `@finance_list` (GET exato) e `@finance_action` (POST `…/decision`) não foram
  tocados; o `static_response 404` de fallback permanece.

Sondas reais na borda (`https://hml.amparius.com`, sem token):

| Requisição | Status |
| --- | --- |
| GET `/v1/finance/approvals` | 401 (proxy; já era aberto) |
| GET `/v1/finance/approvals/<uuid>` | **401** (proxy — rota nova) |
| GET `…/<uuid>/note` | 404 |
| GET `…/approvals/x` | 404 |
| GET `…/<uuid>/` (barra final) | 404 |
| GET `…/<uuid>/decision` | 404 |
| GET `…/<uuid>/<uuid>` (segmento extra) | 404 |
| GET `…/approvals/<UUID maiúsculo>` | 401 (mesma rota) |
| GET `…/<uuid>?status=pending` | 401 (query não afeta a regra) |
| POST / PUT / DELETE / HEAD `…/<uuid>` | 404 |
| GET `//v1/finance/approvals/<uuid>` | 404 (guarda de barra dupla) |
| GET `/v1/finance/titles/<uuid>` (regressão) | 401 |
| GET `/version` | 404 |

Sem bypass por método, prefixo, sufixo, query ou barra final.

**Autorização atrás da borda:** a rota é `finance:read` (`approval_http.go:45`);
`Repository.GetApproval` filtra `tenant_id`, aplica o escopo financeiro por
empresa (`company_id = ANY(scope)`) e devolve `ErrNotFound` para pedido
invisível. Pedido de outro tenant/empresa responde 404. A exposição nova é IDOR
contida no servidor, não só na borda.

**Fato operacional:** `staging_api` é importado por `hml.amparius.com` **e**
`manager.amparius.com`; a rota passa a existir nos dois. Aceitável (mesma
sessão, mesma permissão, mesmo escopo).

**Teste:** `node --test tests/caddy-finance-allowlist.test.mjs` → **16/16**.
Cobre liberar o UUID e fechar `/note`, UUID inválido e PUT. Lacunas (LOW):
- não afirma POST/DELETE nem barra final no detalhe — verifiquei à mão (404);
- `allows()` varre todos os matchers do arquivo sem prender ao bloco do site/
  snippet importado; um matcher futuro no lugar errado passaria no teste.

## 2) Repositório × deploy (18082 → 18097)

- `caddy-cutover.sh` renderiza com um `sed` global
  `127.0.0.1:18082` → porta nova e **falha fechado** se o SHA do render diferir
  do esperado (guarda 3). Aplicar o arquivo do repo sem o script quebraria a
  borda (nada escuta em 18082) — já é o padrão do ambiente.
- No Caddyfile há 16 ocorrências de `127.0.0.1:18082` e todas as 16 linhas de
  `reverse_proxy` apontam para ela; não existe upstream em outra porta, logo o
  render é uniforme e não há regra divergente por porta.
- Prova funcional de que o arquivo ativo é o novo: o detalhe responde **401**
  (proxy) e não 404. O arquivo antigo necessariamente daria 404.
- Web do corte confere com a árvore local: `sha256` do
  `dist/app-56CIMJDP.js` publicado = `fed829e4…` do `dist` local; entrada,
  chunk `ApprovalQueue-QOPVEXLG.js` e `financeiro-C35MGSPB.js` respondem 200.

**Não provado:** o SHA do arquivo vivo (`44c4bf1a…`) não foi relido por mim —
não há acesso SSH ao host de hml neste ambiente. A identidade de regra está
provada pelo comportamento, não pelo byte.

## 3) `c5a9d8e` (runbook §7.13)

Um único arquivo, `docs/operations/hml-caixa-publicacao.md`, +123 linhas. Nada
além de documentação. Conferido contra o repositório/ambiente:

- 486253c = 20 arquivos, 803b805 = 7 arquivos; nenhuma migração em ambos ✔
- entry `app-56CIMJDP.js`, CSS `app-83a41ace6a7f.css`, 9 preloads ✔
- gzip: app 19.451, home 40.857, ativação 32.201, ajuda 4.156, financeiro
  84.275, CSS 9.035 (bate com `dist/bundle-report.json`) ✔
- `help:check` → `HELP_OK: 34 páginas, índice 4374 bytes gzip` ✔
- `index-version.txt` = 32 e guia `erp-financeiro-caixa-fechar` v3 ✔
- cadeia `app.previous`: NW6KQZ72 → UDZTXSTB → 56CIMJDP, coerente com o §7.12 ✔
- rollback do Caddy (`cab6c6b9…`, 16 upstreams para 18096) coerente ✔

Ressalvas (LOW, documentação):
1. "`main` antes: `7419b25`. Depois: `803b805`" omite os 3 commits de docs/teste
   entre eles (356619b, f94c058, ec39be5). Depois do push, "localmente,
   `7f0532e`" fica incorreto — o texto descreve o estado pré-push.
2. O rollback do Caddy também **rebaixa a API** para `8e4a65f` (18096). Se ele
   for usado, o web tem de voltar para `UDZTXSTB` no mesmo movimento; o §7.13
   lista os dois passos, mas não diz que são acoplados.
3. O caminho manual de rollback depende de `Caddyfile.previous` existir com o
   SHA citado; não verifiquei no host.

## 4) Liberações

- **Push:** liberado (7f0532e + c5a9d8e, nesta ordem). Sugestão não bloqueante:
  ajustar as duas frases do item 3.1 no mesmo push.
- **Testador:** liberado para homologar o fechamento com pedido vinculado,
  provando com sessão o que a sonda sem token não prova: Caixa lendo
  `GET /v1/finance/approvals/{id}` pela borda, 409 `APPROVAL_NOT_GRANTED`
  atravessando o Caddy e "Concluir fechamento" sem pedido obsoleto.

## Gates locais desta revisão

```text
node --test tests/caddy-finance-allowlist.test.mjs -> 16/16
node --test tests/caddy-rbac-allowlist.test.mjs     -> 29/29
npm run help:check                                  -> HELP_OK: 34 páginas, índice 4374 bytes gzip
```

`caddy-cutover-guards.test.mjs` não roda a partir do Node neste Windows: o
`bash` invocado é o da WSL e as variáveis do harness não atravessam a fronteira
(`NEXT_SRC: parameter null or not set`, 18/18). Rodando o mesmo script
diretamente na WSL, com o Caddyfile do repo: `guardas OK`. É limitação de
ambiente local, não do diff; CI do GitHub não é gate.
