# Parecer QA — PR #237 (web-classicos.sh: D1–D6 do reexame do #231)

> **Reexame no head `e76d255` (P1/P2 fechados):**
> `docs/qa/pr237-web-classicos-d1-d6-e76d255-parecer.md` — merge e instalação
> liberados.

- **Repo:** `D:\dev\amparius` (sem worktree; scripts standalone). Branch
  `ops/web-classicos-d1-d6`, commit **`474c2c854e746a1335cd9a69e3db3c778197ac89`**,
  base `c11982a`. Cartão **0aG5IhXI**. Data: 09/12/2026.
  **Não mesclei, não commitei, não instalei nada na VPS.**
- **Escopo (`git diff --stat c11982a..474c2c8`):** **2 arquivos, +94/−19** —
  `deploy/staging/web-classicos.sh` e `deploy/staging/web-classicos.test.sh`.
  `web-cutover.sh` não aparece no diff e **não é versionado** no repo; o hash
  baseline `b028b32f…0078` é o do runbook, não verificado por mim na VPS.

## Veredito: **REPROVADO neste commit — merge e instalação na VPS não liberados**

O **script** corrige D1–D6 (conferi por leitura e por execução; as mutações D1,
D2, D3 e D5 caem). Mas o **teste**, que é a evidência do PR, tem um defeito
bloqueante e dois furos de assertiva:

- **P1 (bloqueante):** o teste imprime `TESTE_OK` e **sai com código 1**,
  além de **vazar o `mktemp -d`**. O `trap` de EXIT (`kill $srv 2>/dev/null; rm
  -rf "$t"`) chama `kill` de um servidor que o próprio teste já matou no caso
  D5; com `set -e`, o `kill` falha e o shell sai **antes** do `rm -rf`. Qualquer
  gate que use o exit code trata o teste como falha.
- **P2:** a assertiva de **D4** não é aplicada (linha 41 é um `[ … ] && …`; a
  falha do primeiro `[` é isenta do `set -e`). Removi o `mkdir` do D4 e o teste
  **continua até `TESTE_OK`**.
- **P2:** a assertiva de **D6** não é aplicada (linha 49, `! grep …` é isento do
  `set -e`). Removi o `2>/dev/null` do `sha` e o teste **continua até
  `TESTE_OK`**.
- **P2:** o cabeçalho ainda se contradiz: a linha 14–15 diz que `base_url`
  confere "os 4 arquivos de app/", e o parágrafo novo (24–29) diz 7.

O conteúdo do script está correto; a correção é no teste/cabeçalho. Fechados
P1/P2, libera.

---

## 1. Teste executado (saída colada)

Script e teste extraídos de `474c2c8`, executados em Git Bash, 09/12/2026:

```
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
# D2 mensagem de die nao carrega o codigo de saida
ERRO: /tmp/tmp.yCSERnfl4e/bk/classicos.pre-c0ffee1 ja existe; recusando sobrescrever o backup original
# D4 preview/app e arquivo: falha limpa, sem criar backup, nada alterado, retentativa possivel
mkdir: cannot create directory '/tmp/tmp.yCSERnfl4e/pv/app': File exists
ERRO: nao foi possivel criar /tmp/tmp.yCSERnfl4e/pv/app (nada foi alterado)
# D3 restore agrega falhas: falha no meio nao e engolida pelo ultimo item
client-api.js disco OK e2deb3d25161
login.js disco OK ace3504ad00f
auth-catalog.js disco OK 82692f8e4825
auth-session.js disco OK 40f8f0e843fc
route-guard.js disco OK b9c5a8eab220
company-switch.js disco OK 3ee5b2004236
company-switch-ui.js disco OK c554feee5811
app/client-api.js disco OK e2deb3d25161
app/auth-catalog.js disco OK 82692f8e4825
app/auth-session.js disco DIFF
app/company-switch.js disco OK 3ee5b2004236
ERRO: falha na publicacao; restaurando /tmp/tmp.yCSERnfl4e/bk/classicos.pre-d3d3d31
rm: cannot remove '/tmp/tmp.yCSERnfl4e/pv/app/auth-session.js': Is a directory
ERRO: nao removeu app/auth-session.js
ERRO: restauracao falhou; use rollback d3d3d31
# D6 fonte ausente no verify: sem ruido de sha256sum no stderr
# hash servido (base_url) com servidor HTTP local
# base_url OK: 7 arquivos servidos conferidos (4 de app/ + 3 da raiz, D1/R6)
app/company-switch.js disco OK 3ee5b2004236
client-api.js servido OK e2deb3d25161
auth-catalog.js servido OK 82692f8e4825
auth-session.js servido OK 40f8f0e843fc
company-switch.js servido OK 3ee5b2004236
login.js servido OK ace3504ad00f
route-guard.js servido OK b9c5a8eab220
company-switch-ui.js servido OK c554feee5811
PUBLICADO bbbb001
# base_url divergente SO na raiz (login.js): publish falha com 1 e restaura o conjunto antigo
client-api.js disco OK e2deb3d25161
login.js disco OK ace3504ad00f
auth-catalog.js disco OK 82692f8e4825
auth-session.js disco OK 40f8f0e843fc
route-guard.js disco OK b9c5a8eab220
company-switch.js disco OK 3ee5b2004236
company-switch-ui.js disco OK c554feee5811
app/client-api.js disco OK e2deb3d25161
app/auth-catalog.js disco OK 82692f8e4825
app/auth-session.js disco OK 40f8f0e843fc
app/company-switch.js disco OK 3ee5b2004236
client-api.js servido OK e2deb3d25161
auth-catalog.js servido OK 82692f8e4825
auth-session.js servido OK 40f8f0e843fc
company-switch.js servido OK 3ee5b2004236
login.js servido DIFF
route-guard.js servido OK b9c5a8eab220
company-switch-ui.js servido OK c554feee5811
ERRO: falha na publicacao; restaurando /tmp/tmp.yCSERnfl4e/bk/classicos.pre-bbbb002
# base_url divergente em app/ (client-api.js)
# base_url com 404 e divergencia (nao e rede fora)
# D5 servidor fora: disco correto, publicacao MANTIDA, exit 4 e aviso
client-api.js disco OK e2deb3d25161
login.js disco OK ace3504ad00f
...
app/company-switch.js disco OK 3ee5b2004236
client-api.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
auth-catalog.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
auth-session.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
company-switch.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
login.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
route-guard.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
company-switch-ui.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:49936)
PUBLICADO_SEM_CONFERIR_SERVIDO bbbb005
AVISO: disco conferido, mas o hash SERVIDO nao pode ser conferido; publicacao mantida. Repita: verify /tmp/tmp.yCSERnfl4e/new /tmp/tmp.yCSERnfl4e/pv http://127.0.0.1:49936
# D5 rollback do publish mantido continua funcionando
ROLLBACK bbbb005 OK
TESTE_OK
```

**Mas o processo saiu 1.** Medição separada:

```
$ bash web-classicos.test.sh > out 2>&1
rc=1
TESTE_OK
tmp antes=14 depois=15     # o mktemp -d do teste ficou para trás
```

Causa isolada: `set -e; trap "false; true" EXIT; echo ok` imprime `ok` e sai
**1**; com `false || true` no trap, sai 0. No teste, o `kill $srv` do trap
falha porque o caso D5 já matou o servidor, e o `rm -rf "$t"` não roda.

## 2. D1–D6: o que está corrigido

| Item | Status no script | Evidência |
|---|---|---|
| **D1** | **Corrigido** | `for f in "${APP_FILES[@]}" "${ROOT_ONLY[@]}"` confere 7 servidos; o teste conta 7 `servido OK` (inclui `login.js`, `route-guard.js`, `company-switch-ui.js`). Mutação D1 (tirar `ROOT_ONLY`) cai na contagem 7. **Mas** a linha 14–15 do cabeçalho ainda diz "4". |
| **D2** | **Corrigido** | `die()` imprime só `$1`; a mensagem de republicar não termina em " 3". Mutação D2 (`$1`→`$*`) cai no `case *" 3"`. Teste novo x script **antigo** (base `c11982a`) falha exatamente em `D2: mensagem termina com o codigo`. |
| **D3** | **Corrigido** | `restore` acumula `rc=1` por item e retorna; a falha do meio (`rm` de diretório) não é engolida. Mutação D3 (`return 0`) cai no `grep "restauracao falhou"` (último da cadeia, aplicado). |
| **D4** | **Corrigido** | `mkdir -p "$pv/app" || die "... (nada foi alterado)"` **antes** do backup; a saída real é `mkdir: ... File exists` + `ERRO: nao foi possivel criar … (nada foi alterado)`, sem `classicos.pre-d4d4d41`/`classicos.d4d4d41`. **O teste não pega a regressão** (P2). |
| **D5** | **Corrigido** | `served_sha`: curl falhou → 4; HTTP≠200 → 1; 200 → hash. `verify`: divergência vence (retorna 1 antes do 4). `publish`: 4 → mantém, avisa em stderr, imprime `PUBLICADO_SEM_CONFERIR_SERVIDO` e sai 4; 1 → restaura. |
| **D6** | **Corrigido** | `sha()` com `2>/dev/null`; `verify` com fonte ausente imprime `login.js fonte ausente` sem `No such file` no stderr. **O teste não pega a regressão** (P2). |

### D5 — a distinção rede × divergência

- Servidor fora, disco ok → `verify` **4**; `publish` mantém, avisa e sai 4
  (teste D5).
- Servido divergente (login.js adulterado ou 404 em route-guard) → **1**;
  `publish` restaura (testes de divergência na raiz, em `app/` e no 404).
- **Disco divergente + servidor fora** (teste manual meu): `verify` sai **1**
  (`login.js disco DIFF` + 7 `NAO CONFERIDO`) — a divergência de disco **não**
  é mascarada pela rede. Código checa `bad` antes de `net`.
- **Exit 4 não publica sem aviso:** a publicação é mantida, mas o aviso vai para
  stderr, o token é `PUBLICADO_SEM_CONFERIR_SERVIDO` (distinto de `PUBLICADO`) e
  o exit é 4; o `rollback bbbb005` continua funcionando (teste).
- Efeito colateral: `publish` exit 4 deixa `classicos.pre-<commit>` e
  `classicos.<commit>` e os arquivos instalados (disco correto); a retentativa
  de `publish` é recusada (exit 3), então o caminho é repetir `verify`, como o
  aviso diz. Coerente.

## 3. Mutações (script novo, teste novo)

| Mutação | Resultado | Pegou? |
|---|---|---|
| D1 sem `ROOT_ONLY` no servido | para em `PUBLICADO bbbb001` (contagem ≠ 7) | **sim** |
| D2 `$1`→`$*` | `D2: mensagem termina com o codigo` | **sim** |
| D3 `return $rc`→`return 0` | para em `D3` (sem "restauracao falhou") | **sim** |
| D4 remove o `mkdir`/`die` | **chega a `TESTE_OK`** (imprime `install: … Not a directory`) | **NÃO** |
| D5 curl-falha 4→1 | para no `cmp` do D5 (disco restaurado ≠ mantido) | **sim** (pelo `cmp`) |
| D6 remove `2>/dev/null` | **chega a `TESTE_OK`** | **NÃO** |
| D2 contra o script antigo (`c11982a`) | falha em `D2` | **sim** |

## 4. R1–R5: sem regressão

As seções R1 (recusa e preserva backup), R2 (arquivo ausente), R3 (falha no meio
restaura), R4 (rollback remove o novo) e R5 (commit/args) rodam e passam no
script novo. O `die` sem exit code (D2) não mudou os códigos de saída; o
`mkdir` antes do backup (D4) não alterou a recusa de republicar; o `restore`
agregado (D3) mantém a remoção do que não existia (R4).

## 5. Achados

- **P1 (bloqueante):** teste sai **1** no sucesso e vaza o `mktemp -d`, por
  causa do `trap 'kill $srv 2>/dev/null; rm -rf "$t"' EXIT` + `set -e` com o
  servidor já morto no D5. **Correção:** `trap 'kill "$srv" 2>/dev/null || true;
  rm -rf "$t"' EXIT` (ou função de cleanup). Confirmar `rc=0` e nenhum
  `/tmp/tmp.*` novo.
- **P2:** assertiva de **D4** não aplicada (linha 41, `[ … ] && …`; o primeiro
  `[` é isento do `set -e`). Mutação D4 passa. **Correção:** `… || { echo "D4
  falhou"; exit 1; }` ou `if ! { …; }; then …`.
- **P2:** assertiva de **D6** não aplicada (linha 49, `! grep …`; isento do
  `set -e`). Mutação D6 passa. **Correção:** `if grep -q "No such file" "$t/err";
  then echo "D6: ruido"; exit 1; fi`.
- **P2:** cabeçalho contraditório: linha 14–15 ("4 arquivos de app/") × linhas
  24–29 ("alem dos 4 …, confere login.js, route-guard.js e
  company-switch-ui.js"). Atualizar a linha 14–15 para 7.
- **P3:** as checagens de `rc` de **D3** e **D5** são o primeiro `[ … ]` de uma
  cadeia `&&` (isentas do `set -e`); hoje D3 é pego pelo último `grep` e D5 pelo
  `cmp`, mas a mensagem do `rc` em si não é garantida. Tornar explícitas.
- **P3:** **HTTP 5xx** é tratado como divergência (restaura). Um 5xx transitório
  de Caddy/reverse proxy durante o `verify` poderia reverter uma publicação
  correta; é o desenho declarado ("HTTP≠200 é divergência"), mas o operador
  precisa saber.
- **P3:** o `setup` do teste faz `rm -rf "$t"/*`, o que apaga `srv.js`, `port` e
  `doc` do servidor já iniciado; funciona porque o processo já carregou e o
  `serve_new` recria `doc`/`port` é lido antes, mas é frágil.
- **P3:** `publish` cria `$pv/app` antes de checar `classicos.pre-<commit>`;
  uma recusa de republicar pode criar `app/` (inofensivo).
- **P3:** se `sha256sum` do arquivo temporário falhar em `served_sha`, a função
  pode devolver 0 com hash vazio e o `verify` trata como DIFF (não como "não
  conferido"). Improvável.

## 6. web-cutover.sh e VPS

- `web-cutover.sh` **não está no diff** e **não é versionado** no repo; o hash
  `b028b32f…0078` é o baseline do runbook
  (`docs/operations/hml-web-i18n-access-es419-1a86fa2.md`), **não verificado por
  mim na VPS** (não acessei).
- O teste roda só em diretórios temporários e um servidor node em
  `127.0.0.1:<porta efêmera>`; **nenhum efeito na VPS, API, Caddy ou CSP**.
- A instalação na VPS não foi feita; o parecer não autoriza instalar neste
  commit.

## 7. O que não foi provado

- O hash atual do `web-cutover.sh` na VPS (sem acesso).
- O comportamento do script contra o Caddy real de hml (o teste usa um servidor
  HTTP local; os hashes servidos reais não foram conferidos).
- O `publish` real na VPS (nenhuma execução fora de diretórios temporários).

## 8. Liberação

- **Merge:** **não liberado neste commit** (P1/P2 do teste e a linha do
  cabeçalho). O **script** está correto; a correção é no
  `web-classicos.test.sh` e na linha 14–15.
- **Instalação na VPS:** não liberada neste commit. Após o fix, reexecutar:
  `bash deploy/staging/web-classicos.test.sh` deve dar **`TESTE_OK` com
  `rc=0`** e sem tmp vazado; as mutações **D4 e D6** devem falhar. Então libera
  merge e instalação.
- Nada foi mesclado, commitado ou instalado; nenhum comando tocou a VPS.
