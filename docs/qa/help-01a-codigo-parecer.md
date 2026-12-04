# Parecer — HELP-01A, código (gerador, gates, registros, CI)

**Veredito: APROVADO.** Revisão por inspeção e execução direta do repositório
(sem commit), contra `docs/adr/0057-ajuda-contextual.md` §3/§4/§10 e AGENTS.md.

## 1. Os 14 gates do ADR §10 existem, com código nomeado e teste negativo

Os 14 gates da tabela do ADR (linhas 788-803) existem em `scripts/help/build.mjs`
com o código exato e têm teste negativo próprio em `scripts/help/build.test.mjs`:

| Gate (ADR) | Código | Teste negativo |
|---|---|---|
| Frontmatter | `HELP_FRONTMATTER_INVALID` | `FRONTMATTER_INVALID` |
| Seções | `HELP_SECTIONS_INVALID` | `SECTIONS_INVALID` |
| Manifesto | `HELP_MANIFEST_INVALID` | `MANIFEST_INVALID` |
| Página ausente | `HELP_MISSING_PAGE` | `MISSING_PAGE` |
| Página órfã | `HELP_ORPHAN_PAGE` | `ORPHAN_PAGE` |
| Prazo vencido | `HELP_PLANNED_EXPIRED` | `PLANNED_EXPIRED` |
| Colisão de tela | `HELP_SCREEN_COLLISION` | `SCREEN_COLLISION` |
| Relacionados | `HELP_RELATED_INVALID` | `RELATED_INVALID` |
| Registro de código | `HELP_REGISTRY_DRIFT` | `REGISTRY_DRIFT` |
| Tela fora do manifesto | `HELP_MANIFEST_INCOMPLETE` | `MANIFEST_INCOMPLETE` |
| Fiscal | `HELP_FISCAL_VALUE` | `FISCAL_VALUE` |
| PII | `HELP_PII` | `PII` |
| Índice (stale) | `HELP_INDEX_STALE` | `INDEX_STALE` (+ teste dedicado de incremento) |
| Locale | `HELP_LOCALE_INCOMPLETE` | `LOCALE_INCOMPLETE` |

Rodei `node --test scripts/help/build.test.mjs`: **17/17 PASS** (14 gates + 1
teste de artefato determinístico + 1 teste dedicado de `checkIncrement` + a
suíte raiz), confirmando a evidência do engenheiro.

**Achado não bloqueante:** o código tem um 15º gate, `HELP_INDEX_BUDGET`
(`build.mjs:216`, limite de 8192 bytes gzip em `index.json`), com teste
próprio (`INDEX_BUDGET`) — mas esse gate **não aparece na tabela do §10** do
ADR, só é citado como orçamento em §7/AC-19 ("índice injetado no prompt de
triagem ≤ 8 KB gzip", ADR:597,1031). A tabela do §10 ("todos objetivos") devia
ter uma 15ª linha para ele. Recomendo que a Documentação ou o Arquiteto
acrescente a linha na próxima revisão do ADR; não bloqueia esta fatia porque o
comportamento do código está correto e testado, só a tabela do ADR ficou
incompleta.

**Achado não bloqueante (requer esclarecimento do Arquiteto):** o ADR tem dois
orçamentos de índice distintos — §9 (ADR:736) diz "índice ≤ 24 KB gzip" para o
artefato offline embutido no relay/cliente, enquanto §7/AC-19 diz "≤ 8 KB
gzip" para o índice **injetado no prompt da IA**. O gate `HELP_INDEX_BUDGET`
aplica 8192 bytes ao único `index.json` gerado (o mesmo arquivo serve as duas
finalidades hoje). Com o corpus atual (30 páginas, índice em 3734 B gzip) isso
não falha, mas se o corpus crescer o gerador vai bloquear em 8 KB onde o ADR
permitiria até 24 KB para uso offline. Não é um bug do código em si (ele
aplica o limite mais conservador dos dois documentados), mas é uma
ambiguidade do ADR que vale fechar com o Arquiteto antes que o corpus chegue
perto do limite.

## 2. O build é reproducível

```
node scripts/help/build.mjs && sha256sum dist/help/manifest.sha256 dist/help/index.json > b1
rm -rf dist
node scripts/help/build.mjs && sha256sum dist/help/manifest.sha256 dist/help/index.json > b2
diff b1 b2   # vazio
```
Duas gerações independentes produzem hashes SHA-256 idênticos para
`manifest.sha256` e `index.json` — confirma "duas builds idênticas byte a
byte" do engenheiro. `node scripts/help/build.mjs --check` também roda a
geração duas vezes internamente (`main()`, linha ~280) e compara via `json()`
antes mesmo de checar a versão — segunda camada do mesmo teste.

`node scripts/help/build.mjs --check` na raiz: **`HELP_OK: 30 páginas, índice
3734 bytes gzip, desktop validado pelo manifesto.`**, exit 0 — confirma a
evidência do engenheiro e do Líder.

## 3. `dist/` está fora do git

`.gitignore:3` tem `/dist/`; `git check-ignore -v dist/help/index.json`
confirma que a regra casa. `git status` não lista nada em `dist/`.

## 4. O passo de CI está correto

`.github/workflows/ci.yml:136-146`, step "Validar catálogo de ajuda", job
`web`, `working-directory: ${{ github.workspace }}` (raiz, onde não há
`package.json` — compatível com a nota do ADR de que o comando real roda da
raiz). Roda antes do `npm run build` (linha 148-149), como o ADR exige.
`HELP_BASE_SHA` vem de `github.event.pull_request.base.sha || github.event.before`;
só exporta `HELP_BASE_REF` (nome que `build.mjs` lê via
`process.env.HELP_BASE_REF`) quando o valor existe e não é a SHA de zeros do
primeiro push (`=~ [1-9a-f]`), e só então faz `git fetch --depth=1` do commit
base — evita o `git rev-parse --verify` falhar com "unknown revision" num
push inicial ou branch nova. Em seguida roda `node scripts/help/build.mjs
--check` e `node --test scripts/help/build.test.mjs`, igual à evidência do
engenheiro. Não verifiquei a execução real no GitHub Actions (declarado como
não verificável nesta revisão — exige rodar o workflow).

`git diff --check`: exit 0, sem erro de whitespace (só avisos de
LF→CRLF do Git no Windows, que não são erro de conflito).

## 5. As 7 páginas legadas estão como dívida com prazo 2027-01-31

`docs/design/help-coverage.json.legacyDebt` tem exatamente 7 entradas
(`auditoria-lgpd.md`, `authentication.md`, `fiscal-nfse.md`,
`funeral-atendimento.md`, `ia-control-plane.md`, `operacao-staging.md`,
`relay-offline.md`), todas com `deadline: "2027-01-31"`. O gerador as isenta
do parse estrito (`build.mjs:135`, `debt.has(path)`) e as rejeita se tiverem
frontmatter (`normalize(files.get(file)).startsWith('---\n')` — página legada
não pode fingir que já está no novo formato). `MANIFEST_INVALID`/`PLANNED_EXPIRED`
validam a data com o mesmo helper `deadline()` usado para `status: planned`.
30 (`entries.length - legacyDebt` não é a conta certa; são `entries: 38`
no manifesto — 24 `published`, 6 `partial`, 8 `planned` — e as 7 páginas
legadas ficam fora do manifesto de entries, listadas só em `legacyDebt`,
coerente com o desenho do ADR §4).

## 6. Não foi criado `screens.rs`

```
find . -iname "screens.rs"   # nenhum resultado
```
`client/src/ui/screens.rs` (citado no ADR §10 como terceiro registro, para o
desktop Rust) não existe e não foi criado nesta fatia. O gerador já contempla
isso: `registryPaths` só tem `control-plane` e `erp-web`; o app `desktop` é
validado só pelo manifesto (`apps.includes(app)` aceita `desktop` sem exigir
registro de código), e a mensagem final do `HELP_OK` diz explicitamente
"desktop validado pelo manifesto" — coerente com o roadmap HELP-01E (Rust)
ainda não iniciado. Nenhuma regressão: o `screens.rs` fica para a fatia Rust,
como o ADR já previa.

## Como verificar

```bash
node scripts/help/build.mjs --check
node --test scripts/help/build.test.mjs
node scripts/help/build.mjs && sha256sum dist/help/manifest.sha256 dist/help/index.json > /tmp/b1
rm -rf dist && node scripts/help/build.mjs && sha256sum dist/help/manifest.sha256 dist/help/index.json > /tmp/b2
diff /tmp/b1 /tmp/b2
git diff --check
grep -n "/dist/" .gitignore
find . -iname "screens.rs"
node -e "console.log(require('./docs/design/help-coverage.json').legacyDebt)"
```

## Pendências

Nenhuma bloqueante. Duas recomendações não bloqueantes para a próxima
revisão do ADR 0057 (não impedem fechar esta fatia de código):
1. Acrescentar `HELP_INDEX_BUDGET` à tabela do §10 (já implementado e
   testado, só falta documentar).
2. Esclarecer com o Arquiteto qual dos dois orçamentos de índice (8 KB do
   AC-19/IA vs 24 KB do §9/offline) vale para o único `index.json` gerado hoje,
   antes que o corpus cresça o suficiente para o limite de 8 KB virar
   bloqueio real.

Não verificado nesta revisão: execução real do workflow no GitHub Actions
(só confirmei que o YAML está correto e que os mesmos comandos rodam limpos
localmente).
