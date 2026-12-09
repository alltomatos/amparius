# Reexame QA — PR #231 (web-classicos.sh, commit `2f66b7f`)

- **Repo:** `D:\dev\amparius`. Branch `ops/web-classicos-step`, commit
  **`2f66b7f`** (sobre `852a95a`), base `3b7c345` (web do #229). Cartão
  `YwMCNynd`. Data: 09/12/2026. **Não mesclei, não publiquei.**
- **Escopo (`git diff --stat 3b7c345..2f66b7f`):** 3 arquivos, +135/−0 —
  `deploy/staging/web-classicos.sh`, `deploy/staging/web-classicos.test.sh` e
  `.gitattributes` (+1 linha). Nenhum módulo, API, Caddy ou migração.
- **Blobs revisados (SHA-256):**
  - `web-classicos.sh` `afdb37110394c029c6efd1a88129476bb44dfe9272000a9f1290bcfad02c5042`
  - `web-classicos.test.sh` `551f3c5c4935d904e465160c07e7dc805a9aff8a84e0bc7178c64d03aab6cb15`

## Veredito: **APROVADO** — merge e uso em hml liberados

R1–R5 e R7 do parecer anterior (`852a95a`) estão fechados e **reproduzidos por
mim**, não só pelo teste do PR. O R6 (hash servido dos 3 clássicos da raiz)
segue sem checagem HTTP, mas agora está **documentado** — com uma frase
factualmente errada que precisa ser corrigida (D1). As demais ressalvas
(D2–D6) são cosméticas ou de robustez fina e não bloqueiam.

Este parecer substitui o veredito de `docs/qa/pr231-web-classicos-852a95a-parecer.md`
(que condicionava o uso à correção de R1/R2).

---

## 1. Teste reexecutado (saída colada)

Ambiente: Git Bash `5.2.37(1)-release (x86_64-pc-msys)`, arquivos extraídos do
commit (LF).

```
$ bash deploy/staging/web-classicos.test.sh
# verify antes (deve falhar)
# publish
app/company-switch.js disco OK 3ee5b2004236
PUBLICADO c0ffee1
# R1 republicar o mesmo commit e recusado e preserva o backup original
# rollback
ROLLBACK c0ffee1 OK
# R2 arquivo ausente no preview: publish funciona com mensagem, R4 rollback remove o novo
PUBLICADO abc1234
ROLLBACK abc1234 OK
# fonte incompleta aborta sem tocar
# R3 falha no meio restaura o conjunto antigo (preview app/ nao gravavel simulado por arquivo diretorio)
# R5 argumentos invalidos
TESTE_OK
EXIT=0
```

## 2. R1–R7 conferidos um a um (reprodução independente)

| Item | Status | Evidência que eu produzi |
|---|---|---|
| **R1** republicar recusa e preserva backup | **FECHADO** | 1º `publish` exit 0; 2º exit **3**; SHA-256 do `classicos.pre-c0ffee1/login.js` idêntico antes/depois e conteúdo `old login`. |
| **R2** arquivo ausente sem abortar mudo | **FECHADO** | Removi o último da raiz (`company-switch-ui.js`) e o último de `app/` (`company-switch.js`): `publish` exit **0**, `PUBLICADO abc1234`, e os dois foram criados. |
| **R3** falha/hash divergente restaura | **FECHADO** | Divergência de hash em `app/auth-session.js`: `publish` exit 1, mensagem `falha na publicacao; restaurando ...`, `client-api`, `login`, `app/client-api` e `app/auth-session` de volta a `old`. Falha real de `install` no meio: idem, conjunto antigo restaurado. |
| **R4** rollback remove o que não existia | **FECHADO** | Após `publish` que criou os 2 ausentes, `rollback abc1234` exit 0, `ROLLBACK abc1234 OK`, os dois **não existem** mais e `client-api` voltou a `old`. |
| **R5** commit `^[0-9a-f]{7,40}$` e args | **FECHADO** | `../x`, `a/b`, `ZZZZZZZ`, `abc`, vazio, `abc1234/..` → exit **2** em `publish` e `rollback`; sem args → **64**; fonte/preview inexistente → 2; rollback sem backup → 2; comando inválido → 64. |
| **R6** hash servido dos 3 da raiz | **PARCIAL (documentado)** | Limitação real: com servidor HTTP local, mutar só o **servido** `login.js` mantém `verify` em exit 0; mutar `client-api.js` dá exit 1. Mas a frase do cabeçalho está errada — ver D1. |
| **R7** `.gitattributes` eol=lf | **FECHADO** | Checkout de `2f66b7f` com `core.autocrlf=true`: `web-classicos.sh` e `web-classicos.test.sh` com **CR=0** e `git check-attr eol` = **lf**. |

### Fonte plana (alegação do CI/CD) — confere

`prepare-preview.sh` copia `web/staging/client-api.js`, `auth-catalog.js`,
`auth-session.js`, `company-switch.js` (arquivos **planos**) para
`"$destination/app/"`. O script lê a fonte por **basename**:
`$src/${r##*/}` no `verify` (linha 41), na checagem da fonte (68), no
`classicos.<commit>` (76) e no `install` (79). Ou seja, `app/client-api.js` lê
`$src/client-api.js` — exatamente o layout do `prepare-preview.sh`. **Sem
regressão**; a versão anterior já era plana.

## 3. Ressalvas restantes (não bloqueiam)

### D1 — BAIXO: a nota de R6 está factualmente errada

O cabeçalho (linhas 24–26) diz que `login.js`, `route-guard.js` e
`company-switch-ui.js` "ficam na raiz do preview, **que nao e servida**". O
`Caddyfile` do próprio commit mostra o contrário:

```
@preview {
  path /login.html /login.js /auth.css /auth-catalog.js /auth-session.js
       /route-guard.js /company-switch.js /company-switch-ui.js /client-api.js ...
}
handle @preview { root * /srv/amparius-preview ... }
```

Os três **são servidos** em `https://hml.amparius.com/<arquivo>.js` pela raiz do
preview (`@preview`), e `@client_root` só cobre `/`, `/index.html`,
`/config.js` e `/bfcache-reload.js`. A limitação real é que o `verify` **não os
confere via HTTP** (poderia: bastam 3 `curl` no mesmo laço dos 4 de `app/`).
Corrigir o texto antes de citar o script no runbook; opcionalmente fechar o R6
de vez.

### D2 — BAIXO: `die` imprime o código de saída na mensagem

`die() { echo "ERRO: $*" >&2; exit "${2:-2}"; }` usa `$*`, que inclui o 2º
argumento. Saídas reais:

```
ERRO: .../classicos.pre-c0ffee1 ja existe; recusando sobrescrever o backup original 3
ERRO: uso: verify <fonte> <preview> [base_url] 64
```

Cosmético. Trocar para `echo "ERRO: $1"`.

### D3 — BAIXO: `restore` não agrega falhas

`restore` retorna o status do **último** item do laço. Se um `rm`/`install` do
meio falhar e o último der certo, a falha é engolida. Reproduzi com um diretório
no lugar de arquivo: `rm: ... Is a directory` apareceu, mas o `fail` **não**
imprimiu "restauracao falhou". O `rollback` não sofre disso porque tem o laço de
conferência próprio (linhas 91–97); o caminho de falha do `publish` sofre.
Prático só se o estado anterior tiver diretório ou permissão estranha.

### D4 — BAIXO: `mkdir -p "$pv/app"` (linha 77) roda antes de `fail`

Se `$pv/app` for um arquivo comum, o `mkdir` falha e o script sai por `set -e`
**sem** a mensagem de restauração — embora nada tenha sido instalado ainda. O
`classicos.pre-<commit>` já foi criado, então a retentativa é recusada (exit 3).
Caso estreito; mover o `mkdir` para antes do backup ou tratar com `die` resolve.

### D5 — BAIXO: falha de rede no `verify` com `base_url` reverte o deploy

`curl` com erro vira `s=erro` → DIFF → `fail` → restaura o conjunto antigo, mesmo
com o disco correto. Um DNS/firewall transitório na VPS desfaz uma publicação
boa. Recomendo distinguir "não consegui conferir" (avisar e sair sem reverter)
de "conferi e divergiu" (reverter).

### D6 — BAIXO: ruído de stderr na fonte ausente

`verify` com fonte incompleta reporta `login.js fonte ausente` e continua (bom),
mas o `sha256sum` também imprime `No such file or directory` no stderr. Um
`2>/dev/null` no `sha` da fonte limpa o log.

### Observações sem gravidade

- Args extras são ignorados (`publish` aceita ≥4, `verify` ≥2): `publish ... ""
  extra` publica normalmente. Sem impacto.
- `need_dir backup_root` exige que `$bk` já exista (a versão anterior criava).
  Não está no cabeçalho; o teste cria antes.
- Depois de um `publish` que falhou e restaurou, `classicos.pre-<commit>`
  permanece e a retentativa é recusada (exit 3) até remover/renomear o backup —
  comportamento **documentado** no cabeçalho ("remova ou renomeie o backup
  conscientemente").
- O runbook `docs/operations/hml-web-session-exit-527483d.md` continua
  descrevendo o rollback manual por `cp -a` e não cita o novo script (a metade
  "documentação" do R7 anterior não foi tratada; a metade `.gitattributes` foi).

## 4. Cobertura do teste atualizado

Cobre: `verify` divergente antes do publish, publish + backup, R1 (recusa e
preserva), rollback, R2 (ausente sem abortar), R4 (remove o novo), fonte
incompleta sem tocar e sem criar backup, R3 (restauração após divergência), R5
(commits inválidos e args).

Não cobre (testei à parte): caminho **servido** (`base_url`, sem rede no teste),
falha real de `install` (o R3 do teste usa diretório, que faz o `install`
"passar" e o `verify` falhar) e o agregado de falhas do `restore` (D3). São
lacunas de teste, não de comportamento.

## 5. Coerência com o `web-cutover.sh`

Mantida. `classicos.pre-<commit>/` (com `PRESENTES`) desfaz o publish;
`classicos.<commit>/` guarda o conteúdo do commit para o rollback do cutover. O
`web-cutover.sh` não é tocado (dívida `w9TVHbBA`). A remoção de arquivos que não
existiam antes (R4) é o que faltava para o rollback ficar coerente com o
runbook.

## 6. Liberação

- **Merge:** liberado.
- **Uso em hml:** liberado — R1 e R2, que condicionavam o uso, estão fechados.
- **Antes de citar no runbook:** corrigir D1 (a frase do R6) e, de preferência,
  D2/D5. D3/D4/D6 são follow-up.
- Não executei nada contra a VPS; nenhum hash servido em hml foi conferido por
  mim neste reexame.

## 7. O que não foi provado

- `verify` com `base_url` contra o Caddy de hml (usei servidor HTTP local para
  isolar disco × servido).
- `trap`/restauração em instalação real na VPS (simulei falha de `install` e
  divergência de hash localmente).
- Hashes dos clássicos hoje servidos em hml contra `2f66b7f`.
