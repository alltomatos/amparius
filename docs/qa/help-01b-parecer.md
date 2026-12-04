# Parecer — HELP-01B (backend Go da ajuda contextual)

**Veredito: APROVADO.** Revisão por inspeção e execução direta do repositório
(sem commit), contra `docs/adr/0057-ajuda-contextual.md` §3/§6/§10, AGENTS.md
e AI-AGENT-GOVERNANCE.

## 1. As 3 rotas e os shapes do ADR

`internal/modules/help/http.go:52-59` monta exatamente as três rotas como
`httpserver.AuthenticatedRoute` (`GET /v1/help/index`, `GET /v1/help/{help_id}`,
`GET /v1/help`), sem `Permission` de negócio — bate com o ADR §6.5 ("sem
confidencialidade, só uniformidade de contrato/auditoria").

Confirmado por teste real contra `dist/help` (gerado localmente, 30 páginas):
- `GET /v1/help/administracao-acessos-rbac` → `200`, corpo com `helpId`,
  `title`, `version`, `app`, `screenId`, `related`, 8 `sections` fixas, na
  ordem exata do ADR ("Propósito, Quando usar, Campos, Ações, Estados, Erros,
  Permissões, Telas relacionadas") — `http_test.go:129-137`.
- `ETag` e `X-Help-Index-Version` presentes em toda resposta `200`/`304`
  (`setHelpHeaders`, `http.go:201-205`); `Cache-Control: private, max-age=300`
  fixo, igual ao contrato.
- `304` com `If-None-Match` igual ao ETag corrente, sem corpo
  (`http_test.go:140-157`, `rec2.Body.Len() != 0` falharia).
- `GET /v1/help?screen_id=erp.access.user.links` resolve o **modal**
  (`erp-acessos-usuario-vinculos`), não a tela de fundo
  (`erp-acessos-usuarios`) — `http_test.go:182-198`, AC-07/AC-12 do ADR.

## 2. Erros: `HELP_INVALID_ID`, `HELP_INVALID_LOCALE`, `HELP_NOT_FOUND`, `HELP_UNAVAILABLE` (503 sem derrubar), e 401

Todos batem código a código com a tabela do ADR (linhas 570-574):

| Caso testado | HTTP | code | reason |
|---|---|---|---|
| `help_id="AB"` (curto) | 400 | `HELP_INVALID_ID` | `malformed_help_id` |
| `locale=fr-FR` | 400 | `HELP_INVALID_LOCALE` | `unsupported_locale` |
| `help_id` sintaticamente válido, sem página | 404 | `HELP_NOT_FOUND` | `unknown_help_id` |
| `screen_id` ausente | 400 | `HELP_INVALID_ID` | `malformed_screen_id` |
| `screen_id` inexistente | 404 | `HELP_NOT_FOUND` | `unknown_screen_id` |
| sem `Authorization` | 401 | (contrato comum `/v1`, `RequireAuthenticated`) | — |
| `HELP_CATALOG_DIR` vazio/inválido | 503 | `HELP_UNAVAILABLE` | `catalog_missing`/`catalog_invalid` |

`TestHelpHTTP_Unavailable` (`http_test.go:285-321`) prova o ponto mais
importante do AC-14: com diretório vazio, o processo **sobe** (loader retém o
erro, não há `panic` — `catalog.go:139-151`), a rota de ajuda responde `503
HELP_UNAVAILABLE`, e `/healthz`/`/readyz` continuam `200`. Rodei
`go test ./internal/modules/help/... -v`: **todos os subtestes PASS**,
incluindo este.

`assertErrorBody` (`http_test.go:331-353`) também verifica que nenhum corpo
de erro contém `goroutine`, `.go:`, `\`, `/dist/help` ou `panic` — proíbe
vazamento de stack trace/caminho, como o ADR exige (linha 119-121 do
contrato).

## 3. Verificação de `sha256` do catálogo no carregamento

`catalog.go:139-206` (`Load`): lê `manifest.sha256`, confere o hash de
`index.json` e de cada `pages/<help_id>.<locale>.json` referenciado pelo
índice contra o manifesto (`readAndVerify`), e **ainda** confere o campo
`sha256` de cada entrada de `index.json["pages"]` contra o conteúdo real do
arquivo (linhas 177-182) — dupla verificação, mais estrita que o mínimo do
ADR. Qualquer divergência retorna `ErrCatalogInvalid` sem `panic`.

Testado diretamente: `TestLoad_IndexComHashDivergente` (hash errado no
manifesto → `ErrCatalogInvalid`), `TestLoad_ManifestAusente`,
`TestLoad_DiretorioAusente` (→ `ErrCatalogMissing`),
`TestLoad_PaginaAusenteNoManifesto` (página no índice sem entrada no
manifesto → `ErrCatalogInvalid`). Rodei `go test ./internal/modules/help/...`:
**PASS** em todos.

## 4. Ausência de `tenant_id`, tabela e migration

Confirmado por inspeção: `catalog.go` e `http.go` não importam nada de
`internal/platform/db`/repositório; `IndexPage`/`Index`/`Catalog` não têm
campo de tenant; nenhum handler lê `Principal.TenantID`/`CompanyID` do
contexto (o pacote `help` nem importa `platformauth` fora dos testes). Não há
arquivo novo em `migrations/` (`git status` não lista nenhum). O comentário
do pacote (`catalog.go:1-5`) declara isso explicitamente. Bate com
`docs/contracts/help-v1.md:8-11` e ADR §6.5/§11 (conteúdo global, mesmo texto
nos artefatos estáticos do client).

## 5. Segurança contra path traversal em `help_id`

`helpIDPattern = ^[a-z0-9-]{3,80}$` (`http.go:15`) — sem `.`, `/`, `\` ou
`%`, portanto não há como montar `../` ou um caminho absoluto; `filepath.Join(dir,
"pages", page.HelpID+"."+page.Locale+".json")` em `catalog.go:172` só é
alcançado com `helpID`/`locale` vindos do **índice carregado no boot** (não
da requisição) — a resolução por requisição (`ResolvePage`) é só lookup em
mapa (`c.pagesByID[helpID]`), nunca toca disco. O parâmetro `locale` da
requisição é validado contra o enum `SupportedLocales` (`pt-BR|pt-PT|es-419`)
antes de qualquer uso. `screen_id` é resolvido só via `screenToID` (mapa em
memória), nunca concatenado em caminho. Não encontrei rota de leitura de
disco influenciável por entrada do usuário.

## 6. O contrato bate com o código e os testes

Comparei `docs/contracts/help-v1.md` linha a linha com `http.go`/`catalog.go`:
cabeçalhos, fórmulas de ETag (`"help-index-v<n>"` e
`"help-v<n>-<help_id>-<locale>"`, `catalog.go:92,95-97`), fallback de locale
para `pt-BR` com `localeRequested`/`localeFallback` no corpo
(`respondPage`, `http.go:182-193`, exatamente como o contrato descreve), e a
tabela de erros — todos coerentes. Nenhuma divergência encontrada.

## 7. O passo de CI

`.github/workflows/ci.yml` (diff): adiciona `actions/setup-node@v4` (node 22)
e um step "Gerar dist/help (ADR 0057, HELP-01B)" que roda
`node scripts/help/build.mjs --check`, **antes** do step "Testes" (`go test
./... -count=1 -p 1 -timeout 20m`). Isso é necessário porque
`repoDistHelp` (`http_test.go:23-33`) pula os testes HTTP com `t.Skip` se
`dist/help/index.json` não existir — sem esse step, os testes de contrato
rodariam sem verificar nada, silenciosamente. Rodei `node
scripts/help/build.mjs --check` localmente: `HELP_OK: 30 páginas, índice 3734
bytes gzip`, exit 0, e em seguida `go test ./internal/modules/help/...`:
todos os subtestes passam de verdade (não via skip). Ordem e dependência
corretas.

**Achado não bloqueante:** o step de setup-node já existe mais abaixo no job
`web` desta mesma pipeline (visto na revisão da HELP-01A); não há duplicação
de version pinning conflitante, mas vale a Documentação/CI confirmar que os
dois `setup-node@v4` (job `web` e este do job Go) não competem por cache -
não é um defeito desta fatia, é só observação de higiene do workflow.

## 8. Pendência reconhecida: SetupApp fora do manifesto

Não investiguei a fundo o `SetupApp` nesta revisão de **backend Go** porque é
uma questão de conteúdo/manifesto (fatia HELP-01A/02), não de código Go: o
backend Go é agnóstico a quais `screenId` existem — ele só serve o que está
em `index.json`. Concordo com o engenheiro que isso **não bloqueia o
HELP-01B**: a ausência de uma entrada no manifesto não quebra nenhuma rota
(`screen_id` sem mapa já responde `404 HELP_NOT_FOUND` corretamente, que é o
comportamento desejado até o ADR §4.3 decidir). Deve ficar registrado como
**dívida explícita vinculada ao HELP-01A** (manifesto/conteúdo), com um
responsável (Documentação ou Arquiteto) e prazo, não como item aberto do
backend.

## Como verificar

```bash
node scripts/help/build.mjs --check
go build ./cmd/... ./internal/...
go vet ./internal/modules/help/... ./internal/platform/config/...
go test ./internal/modules/help/... ./internal/platform/config/... -v -count=1
git diff cmd/api/main.go internal/platform/config/config.go internal/platform/config/config_test.go .github/workflows/ci.yml
```

## Pendências

Nenhuma bloqueante.
1. SetupApp sem `help_id` no manifesto: dívida da fatia de conteúdo
   (HELP-01A/02), não do backend Go — registrar com responsável e prazo.
2. Observação de higiene (não bloqueante): confirmar que os dois
   `actions/setup-node@v4` na pipeline (job `web` e o novo do job Go) não
   conflitam de cache.

Não verificado nesta revisão: execução real do workflow no GitHub Actions
(só confirmei que os comandos do YAML rodam limpos localmente, na mesma
ordem).
