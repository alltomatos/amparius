# Parecer QA — PR #231 (passo versionado para publicar/conferir/reverter os clássicos do web)

> **Substituído pelo reexame em `2f66b7f`:**
> `docs/qa/pr231-web-classicos-2f66b7f-reexame.md` (R1–R5 e R7 fechados;
> veredito final APROVADO).

- **Repo:** `D:\dev\amparius` (worktree temporário em `%TEMP%\wc-wt`, removido).
  Branch `ops/web-classicos-step`, commit **`852a95a`**, base `3b7c345` (web do
  #229). Cartão `YwMCNynd`. Data: 09/12/2026. **Não mesclei, não publiquei.**
- **Escopo (`git diff --stat 3b7c345..852a95a`):** 2 arquivos, +100/−0 —
  `deploy/staging/web-classicos.sh` (82 linhas) e
  `deploy/staging/web-classicos.test.sh` (18 linhas). Nenhum módulo, Go, Rust,
  API, Caddy, migração ou dependência.
- **Blobs revisados (SHA-256 do conteúdo no commit):**
  - `web-classicos.sh` `4018957cd1c29c1ab1a1ced92e84cb7538ed482b8540f2e5aa7ac18b6b43b02d`
  - `web-classicos.test.sh` `ccc182f062ab6d43f44dde4b16cfe5bac65e81633ab8808acd33e7f7733e8078`

## Veredito: **APROVADO COM RESSALVAS**

Merge liberado. O uso em hml fica liberado **com duas correções antes da
primeira execução real** (R1 e R2) ou, alternativamente, sob a restrição
operacional explícita: *um `publish` por commit, nunca repetir o mesmo commit, e
o preview já contendo os 11 arquivos*. A lista dos 11 está correta e completa
para os consumidores atuais; o teste passa; a restauração em falha parcial
funciona. O que pesa são dois defeitos de robustez no backup (R1) e no retorno
de status (R2), ambos baratos de corrigir.

---

## 1. O que o passo faz

`web-classicos.sh` tem três subcomandos, com `set -Eeuo pipefail`:

- `publish <commit> <fonte> <preview> <backup_root> [base_url]` — valida a fonte,
  copia o estado atual para `classicos.pre-<commit>/`, grava o conjunto do commit
  em `classicos.<commit>/`, instala em `<preview>/` (raiz) e `<preview>/app/`, e
  confere.
- `verify <fonte> <preview> [base_url]` — compara SHA-256 da fonte com o disco
  (7 na raiz, 4 em `app/`) e, se `base_url` for dado, com o **hash servido** dos 4
  clássicos do app.
- `rollback <commit_publicado> <preview> <backup_root>` — restaura
  `classicos.pre-<commit>/` na raiz e em `app/`, e confere.

O script não toca API, Caddy nem CSP e não contém segredo. O `backup_root` guarda
dois artefatos com papéis distintos: `classicos.pre-<commit>/` (estado **anterior**
ao publish — desfaz o publish) e `classicos.<commit>/` (conteúdo **do** commit —
usado pelo rollback do `web-cutover.sh`).

## 2. A lista dos 11 confere com o app, o repo e o Caddy

| Grupo | Arquivos | Fonte que confirma |
|---|---|---|
| raiz (7) | `client-api`, `login`, `auth-catalog`, `auth-session`, `route-guard`, `company-switch`, `company-switch-ui` | `prepare-preview.sh` copia exatamente esses 7 `.js` para a raiz do preview |
| `app/` (4) | `client-api`, `auth-catalog`, `auth-session`, `company-switch` | `web/staging/app/index.html.template` carrega exatamente esses 4 `<script src="./...">` |

Conferências feitas:

- `prepare-preview.sh` → `cp web/staging/client-api.js web/staging/login.js
  web/staging/auth.css web/staging/auth-catalog.js web/staging/auth-session.js
  web/staging/route-guard.js web/staging/company-switch.js
  web/staging/company-switch-ui.js` (7 `.js`) e, para `app/`,
  `client-api.js auth-catalog.js auth-session.js company-switch.js` (4 `.js`).
- `index.html.template` → `./client-api.js`, `./auth-catalog.js`,
  `./auth-session.js`, `./company-switch.js` (+ `./config.js`,
  `./bfcache-reload.js`, que são do app, não clássicos).
- `Caddyfile` (`@preview`) serve da raiz do preview exatamente
  `/login.html /login.js /auth.css /auth-catalog.js /auth-session.js
  /route-guard.js /company-switch.js /company-switch-ui.js /client-api.js ...`;
  `@client_root` serve o app em `/` e `/app/*` responde `308` para `/`.
- Excluídos corretamente: `client-demo.js` e `client-live.js` (home antiga
  aposentada, conforme comentário do próprio `prepare-preview.sh`),
  `panel-demo.js` (manager), `bfcache-reload.js`/`config.js` (do app).

**Ponto importante e correto:** como o app é servido em `/`, o `./client-api.js`
do index resolve para `/client-api.js`, que o Caddy entrega pela **raiz do
preview**, não por `app/`. O script instala as duas cópias e checa o hash
servido em `$base/$f.js` — exatamente o caminho que o browser usa. Ou seja, a
checagem servida pega o caso real de "raiz defasada" que motivou o cartão.

## 3. Teste reexecutado (saída colada)

Ambiente: Git Bash `5.2.37(1)-release (x86_64-pc-msys)`, worktree limpo em
`852a95a`.

```
$ bash deploy/staging/web-classicos.test.sh
# verify antes (deve falhar)
# publish
raiz/client-api.js disco OK e2deb3d25161
raiz/login.js disco OK ace3504ad00f
raiz/auth-catalog.js disco OK 82692f8e4825
raiz/auth-session.js disco OK 40f8f0e843fc
raiz/route-guard.js disco OK b9c5a8eab220
raiz/company-switch.js disco OK 3ee5b2004236
raiz/company-switch-ui.js disco OK c554feee5811
app/client-api.js disco OK e2deb3d25161
app/auth-catalog.js disco OK 82692f8e4825
app/auth-session.js disco OK 40f8f0e843fc
app/company-switch.js disco OK 3ee5b2004236
# rollback
raiz/client-api.js disco OK 10be50663257
raiz/login.js disco OK 1eded3000ea8
raiz/auth-catalog.js disco OK 9d0e386a3cce
raiz/auth-session.js disco OK bba755d39e07
raiz/route-guard.js disco OK 134bfe2bbd7b
raiz/company-switch.js disco OK 6dcd27550006
raiz/company-switch-ui.js disco OK 59a34c8bd486
app/client-api.js disco OK 10be50663257
app/auth-catalog.js disco OK 9d0e386a3cce
app/auth-session.js disco OK bba755d39e07
app/company-switch.js disco OK 6dcd27550006
# fonte incompleta aborta sem tocar
TESTE_OK
EXIT=0
```

(os hashes acima são dos arquivos sintéticos `old`/`new` do próprio teste, não
dos clássicos do repo.)

O teste cobre: `verify` divergente antes do publish (falha), `publish` instala,
backup do estado anterior (`classicos.pre-c0ffee1/login.js`), `rollback` restaura
raiz e `app/`, e fonte incompleta aborta **sem tocar** o preview.

Observação de ambiente (não é defeito do repo): com `core.autocrlf=true` o
checkout no Windows sai CRLF e o bash falha em `set -o pipefail` (`invalid option
name`). Os blobs são LF (0 `\r`), então a VPS Linux está ok. O `.gitattributes`
já fixa `eol=lf` para `deploy/staging/prepare-preview.sh` e
`deploy/staging/scripts/*.sh`, mas **não** para `deploy/staging/*.sh` — ver R7.

## 4. Segurança do script

- `set -Eeuo pipefail`; todas as expansões entre aspas; `install -m644`;
  `cp -a`; sem `eval`; sem segredo; não escreve em API/Caddy/CSP.
- Backup é feito **antes** de instalar; o `trap ERR` restaura o backup se a
  instalação falhar no meio. Verifiquei o caminho do trap forçando falha de
  `install` no 4º arquivo: a mensagem `falhou na publicacao; restaurando
  classicos.pre-c6` apareceu e os arquivos já instalados voltaram ao estado
  anterior (`client-api`, `login`, `auth-catalog` = `old`), com saída `1`.
- `verify` compara fonte × disco × servido; `rollback` só age se o backup existe
  (`backup ausente` → `exit 2`).

## 5. Achados por gravidade

### R1 — MÉDIO: repetir `publish` do mesmo commit destrói o ponto de rollback

`backup()` faz `rm -rf "$dst"` e recopia o **estado atual** para
`classicos.pre-<commit>/`. Na segunda execução do mesmo commit, o "pre" passa a
ser o estado **já publicado**. Reproduzido:

```
== publish c1 (1a) ==      pre-c1/login.js: old login
== publish c1 (2a) ==      pre-c1/login.js apos republish: new login
== rollback c1 ==          pv/login.js apos rollback: new login   (esperado: old)
```

É um cenário realista: se o `publish` falhar no `verify` (R3, cache/Caddy) e o
operador repetir o comando, o rollback vira no-op silencioso. **Correção:** não
sobrescrever `classicos.pre-<commit>` existente (recusar ou manter o primeiro),
ou usar diretório com timestamp.

### R2 — MÉDIO: `backup()`/loops retornam o status do último `[ -f ]` e abortam com `set -e`

O corpo de `backup()` termina em
`[ -f "$pv/app/company-switch.js" ] && cp -a ...`. Se o **último** arquivo de
`APP_FILES` não existir, a função retorna `1`, e o `set -e` derruba o `publish`
**antes** de instalar e **antes** do trap, sem mensagem. Reproduzido com
`$pv/app` sem `company-switch.js`: `publish exit=1`, nada instalado, nenhum
aviso. O mesmo padrão
existe nos laços de `rollback` (se o último arquivo do laço faltar, o rollback
aborta antes do `verify`). **Correção:** fechar as funções/laços com `return 0`
/ `true` (ou usar `if [ -f ]; then ...; fi`).

### R3 — BAIXO: falha do `verify` após o publish não restaura

O `trap - ERR` é desarmado antes de `verify "$src" "$pv" "$base"`. Se o hash
divergir (ex.: servido defasado), o `publish` sai `1` **deixando o novo conjunto
instalado**, exigindo `rollback` manual. Reproduzido (destino do
`auth-session.js` virado diretório): `raiz/auth-session.js disco DIFF` →
`publish exit=1`, com os demais arquivos já em `new`. Não é incorreto por si
(evita reverter por falso negativo de cache), mas precisa estar explícito no
cabeçalho/runbook.

### R4 — BAIXO: `rollback` não remove arquivos que não existiam antes

`backup()` só copia o que existe; `rollback` só instala o que está no backup.
Se o `publish` criou um arquivo que não existia, o `rollback` o deixa para trás e
termina com `rollback nao confere` (`exit 1`) — falha alto, mas em estado
meio-revertido. Reproduzido removendo `login.js` do preview antes do publish.
Na prática os 11 já existem; vira problema só em preview incompleto.

### R5 — BAIXO: sem validação de argumentos/commit

Sem args, o `set -u` cospe `unbound variable` em vez de uso. `commit` não é
validado como hex e entra em `rm -rf "$bk/classicos.pre-$commit"`; um
`commit=../../x` apagaria fora do `backup_root` (erro de operador, mas barato de
barrar com `[[ $commit =~ ^[0-9a-f]{7,40}$ ]]`).

### R6 — BAIXO: hash servido não cobre 3 dos 7 da raiz

O `verify` com `base_url` checa o servido só dos 4 `APP_FILES`. `login.js`,
`route-guard.js` e `company-switch-ui.js` são servidos pela raiz (`@preview`) e
só têm checagem de disco. Um Caddy/root trocado nesses 3 passaria.

### R7 — BAIXO: documentação e `.gitattributes`

O runbook `docs/operations/hml-web-session-exit-527483d.md` ainda descreve o
rollback manual (`cp -a classicos.419743f/...`). O PR não o referencia nem cria
ADR/nota do novo passo. Além disso, `deploy/staging/*.sh` não está em
`.gitattributes` com `eol=lf` (só `prepare-preview.sh` e `scripts/*.sh`), o que
quebra a execução local no Windows com `autocrlf=true`.

### R8 — INFO: cobertura do teste

O `web-classicos.test.sh` não exercita: caminho servido (`base_url`), `trap ERR`,
republicação do mesmo commit, arquivo ausente antes do publish e validação de
args. Coincidentemente, são exatamente os caminhos de R1–R5. Um caso a mais para
R1 e um `trap` simulado fechariam a maior parte.

## 6. Coerência com o `web-cutover.sh rollback`

Coerente. O `web-cutover.sh` troca só `dist/` e `index.html` e não mexe nos
clássicos (dívida `w9TVHbBA`; o PR corretamente não o altera). Para desfazer um
publish de `C`, `rollback C` restaura `classicos.pre-C/` (estado anterior). Para
voltar o cutover a um commit `X`, o runbook restaura `classicos.X/` (conteúdo de
`X`) — que o `publish` grava. Os dois artefatos têm papéis complementares e o
cabeçalho documenta ambos. A ordem publish/cutover funciona porque o script
instala raiz **e** `app/`, e o `verify` servido assume o app em `/`, que é o
estado do Caddy.

## 7. Idempotência

- `verify`: idempotente e somente leitura.
- `publish`: idempotente no conteúdo instalado, **não** no ponto de rollback
  (R1).
- `rollback`: idempotente com backup completo; com backup incompleto falha alto
  e deixa resto (R4).

## 8. Liberação

- **Merge do PR:** liberado (só adiciona ferramenta e teste; nada é executado
  por CI/deploy).
- **Uso em hml:** liberado **após corrigir R1 e R2** (ou sob a restrição: um
  publish por commit, sem repetir, com os 11 arquivos já presentes no preview).
- **R3–R7:** follow-up; não bloqueiam, mas R3 deve entrar no runbook.
- Não executei `publish`/`rollback` na VPS; nada foi publicado por mim.

## 9. O que não foi provado

- `verify` com `base_url` (sem rede/VPS nesta revisão): o caminho servido foi
  revisado por leitura do `Caddyfile`, não por hash real.
- `trap ERR` em instalação real na VPS: simulado localmente com falha de
  `install`, não no preview de hml.
- Hashes dos clássicos hoje servidos na VPS contra este commit: não acessei a
  VPS.
- Comportamento sob `curl` com cache/CDN real: o script manda
  `Cache-Control: no-cache`, mas não foi exercitado contra o Caddy.
