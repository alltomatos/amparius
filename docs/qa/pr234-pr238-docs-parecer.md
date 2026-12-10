# Parecer QA — PRs #234 e #238 (documentação de publicação em hml)

- **#234** — branch `docs/hml-web-login-session-ux-e5faa83`, commit
  **`7b81c3228574cd95a04c4a15e54ec8c3c2fd860a`**, base `6186a1a`. **+62/−0**,
  um arquivo: `docs/operations/hml-web-login-session-ux-e5faa83.md`.
- **#238** — branch `docs/hml-web-classicos-script-85c2203`, commit
  **`59be02156f7f69c0af39d1b75506499470a7482b`**, base `85c2203` (main).
  **+30/−0**, um arquivo: `docs/operations/hml-web-classicos-script-85c2203.md`.
- Data: 09/12/2026. **Não mesclei, não commitei, não executei nada na VPS.**

## Veredito

- **#234: APROVADO COM RESSALVAS — merge liberado.** O registro está correto nos
  pontos que dá para conferir no repo; a única ressalva relevante é o
  **entry/app 29,6 não reproduzido** com o lockfile (provável diferença de
  `node_modules` do VPS; P2, não é erro de texto).
- **#238: APROVADO COM RESSALVAS — merge liberado.** Hashes do script batem com
  o repo, o verify de 7 servidos é coerente e o rollback do script está certo;
  faltam tornar explícito "exit 4 não exercido na VPS" e versionar o parecer do
  #237 referenciado (P3).

---

## 1. Escopo — só documentação

`git diff --stat <base>..<commit>` dos dois = **1 arquivo cada, só em
`docs/operations/`**; nenhum código, script, catálogo ou config. `git diff
--check` limpo nos dois. O `web-cutover.sh` não aparece nos diffs (não é
versionado no repo).

## 2. #234 — o que confere

| Item | Resultado |
|---|---|
| Commit `e5faa83` é o squash do #233 e ancestral de `85c2203` | **confere** |
| Clássicos não mudaram entre `3b7c345` e `e5faa83` | **confere**: os 7 arquivos da raiz têm SHA-256 idêntico nos dois commits (`client-api` `41b635d0…d194`, `login` `15a74532…99d9`, `auth-catalog` `aae45f29…4808`, `auth-session` `c0fcd102…ee45`, `route-guard` `7d15f6c5…56ab`, `company-switch` `315531ea…33df`, `company-switch-ui` `06bd0b7b…8a1b`) |
| Script instalado `afdb3711…5042` = commit `2f66b7f` | **confere** |
| 4 hashes de `app/` servido no doc | **conferem** com os clássicos do commit |
| Backup `classicos.pre-e5faa83` e rollback | **confere**: o script do `2f66b7f` grava `PRESENTES`; reproduzi um backup nesse formato e o `web-classicos.sh rollback e5faa83` do script **novo** termina `ROLLBACK e5faa83 OK` (exit 0) |
| Limites registrados | **publish** só com prova indireta: **sim**; divergência do container da API `live-c92bf2d` x registro anterior: **sim** ("não foi investigada") |
| Segredos/IP | **nenhum** (grep por senha/token/secret/api-key/private/IP: zero) |

Testes locais do doc (worktree `D:\dev\amparius-web-e5faa83`, em e5faa83),
reproduzidos por mim: **62 node**, **HELP_OK 31**, gate com **home-app 40,4/41,0**,
ativação 31,9/33,0, ajuda 3,9/6,0, financeiro 87,2/90,0, CSS 9,0/11,0 — batem.

**Ressalva P2 — entry/app 29,6 não reproduzidos.** Com o app source idêntico
(`git diff 023e811 e5faa83 -- web/staging/app` vazio) e o `package-lock.json`
do commit (esbuild 0.28.2, preact 10.29.8, vitest 5.1.2 — iguais ao
`node_modules` instalado), o build deu **`app-RLTVNO55.js`** (SHA-256 do entry
`52889e7b…`), **app 29,7/30,0**; o doc diz **`app-KI3EIT5N.js`** (servido
`d905f6d3…`) e **app 29,6**. O resto bate. Ou o build do doc usou outro
`node_modules` (VPS/`npm install`), e o "local = VPS" é verdadeiro só para esse
ambiente, ou o entry não é do `e5faa83` com o lockfile. **Pedir ao CI/CD** o
comando de build e o `node_modules`; se o VPS não usar `npm ci` do lockfile, o
`web.tar` não é reproduzível do commit.

**P3 — o parêntese do diff está incompleto.** O doc diz "diff só em
`web/staging/app/src`, testes e `deploy/staging/web-classicos.test.sh`"; o diff
`3b7c345..e5faa83` também inclui `deploy/staging/web-classicos.sh` e
`.gitattributes`. A conclusão (clássicos intactos) está certa; a lista não.

## 3. #238 — o que confere

| Item | Resultado |
|---|---|
| Diff só no doc | **confere**: +30, um arquivo |
| `web-classicos.sh` antes `afdb3711…5042` | **confere** (commit `2f66b7f`) |
| depois `3e0de504a660b068…df87` = `git show 85c2203` | **confere** (idêntico ao `e76d255`) |
| `web-cutover.sh` `b028b32f…0078` inalterado | **string confere** com o runbook; **não verifiquei na VPS** |
| 7 "servido OK" e hashes | **conferem**: `client-api 41b635d0…`, `auth-catalog aae45f29…`, `auth-session c0fcd102…`, `company-switch 315531ea…`, `login 15a74532…`, `route-guard 7d15f6c5…`, `company-switch-ui 06bd0b7b…`; o script do `85c2203` confere os 7 (`ROOT_ONLY`) |
| `install -m755` e cópia `web-classicos.sh.pre-85c2203` | **coerente**: o blob no repo é modo `100644`; o `-m755` no destino é comando de instalação. O rollback `cp -a web-classicos.sh.pre-85c2203 web-classicos.sh` restaura o `afdb3711…5042` |
| Limite do publish | **registrado**: "provado só de forma indireta; o novo publish não foi exercido na VPS, apenas verify" |
| Limite do exit 4 | **parcial**: o doc explica que `verify` com `base_url` sai 4 quando o servido não responde e não reverte ("quem automatizar deve tratar"), mas **não diz explicitamente** que esse caminho não foi exercido na VPS (P3) |
| Segredos/IP | **nenhum** |

**P3 — referência ao parecer.** O doc cita
`docs/qa/pr237-web-classicos-d1-d6-e76d255-parecer.md`; esse arquivo **não está
em `85c2203`** (é o parecer que eu emiti depois, ainda não versionado). A
referência só resolve quando o parecer for commitado (como foi feito no #235
para os pareceres do #233/#236). Não é erro do texto; é dependência de commit.

**P3 — `install -m755`:** o script no repo é `100644`; quem for reinstalar deve
manter o `-m755` (ou chamar por `bash`), senão perde o bit de execução. O doc
registra o comando, então está coberto.

## 4. P1 / P2 / P3

- **P1:** nenhum. As informações centrais dos dois docs conferem com o repo.
- **P2 (só #234):** entry `app-KI3EIT5N.js` / app 29,6 não reproduzidos com o
  lockfile (build local deu `app-RLTVNO55.js` / 29,7; home-app 40,4 e o resto
  batem). Confirmar com o CI/CD o comando/`node_modules` do build; se o VPS não
  usa `npm ci`, é um risco de reprodutibilidade do `web.tar`.
- **P3 (#234):** o parêntese "diff só em …" omite `web-classicos.sh` e
  `.gitattributes`.
- **P3 (#238):** tornar explícito que o **exit 4 não foi exercido na VPS** (só
  o verify exit 0); e versionar o `pr237-…-e76d255-parecer.md` referenciado.
- **INFO (#234):** a branch está baseada em `6186a1a`, atrás da main
  `85c2203`; o arquivo é novo, então não há conflito. O parecer do #233 citado
  está em `c11982a` (na main), então resolve depois do merge.
- **Positivo (rollback do #234):** o `web-classicos.sh rollback e5faa83 …` com
  o script novo **funciona** porque o backup do `e5faa83` foi feito pelo
  `2f66b7f`, que já grava `PRESENTES`; reproduzi `ROLLBACK e5faa83 OK`.

## 5. O que não foi provado

- Hashes do lado da VPS: `web.tar` `8a5358…`, `dist/app-KI3EIT5N.js` servido
  `d905f6d3…`, Caddy `15488042…`, containers/imagens da API, `public-manifest`
  368 linhas, `app.previous` — sem acesso à VPS.
- O **entry** e o app 29,6 do #234 (não reproduzidos com o lockfile).
- O `web-cutover.sh` `b028b32f…0078` na VPS (só a string do runbook).

## 6. Liberação

- **#234:** **merge liberado** (doc). Antes de usar o registro como base de
  rollback/verificação, o CI/CD deve confirmar o build/entry (P2).
- **#238:** **merge liberado** (doc). Recomendo acrescentar a linha do exit 4
  não exercido e commitar o parecer do #237 (P3).
- Nada foi mesclado, commitado ou executado na VPS; worktree e temporários
  removidos.
