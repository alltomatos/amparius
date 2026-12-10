# Reexame QA — PR #237, head `e76d255` (web-classicos.sh: D1–D6)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-e76d255`). Branch
  `ops/web-classicos-d1-d6`, head
  **`e76d2558f1dd2c7df6e5f51f4061465a6ee7802d`** (sobre `474c2c8`), base
  `c11982a`. Cartão **0aG5IhXI**. Data: 09/12/2026.
  **Não mesclei, não instalei nada na VPS, não commitei.**
- **Escopo (`git diff --stat c11982a..e76d255`):** **2 arquivos, +108/−21** —
  só `deploy/staging/web-classicos.sh` e `deploy/staging/web-classicos.test.sh`.
  Sobre o `474c2c8`: **script = 1 linha (cabeçalho)**, teste = 36 linhas
  (`cleanup`, `need`, assertivas).
- **Blobs (SHA-256):** script `3e0de504a660b068…df87`, teste
  `1562f694e0d703ee…6d05` — batem com o relato. Checkout LF (`CR=0` nos dois).

## Veredito: **APROVADO COM RESSALVAS — merge e instalação na VPS liberados**

O P1 e os P2 do parecer anterior estão fechados e reproduzidos: o teste agora
**sai 0**, **não vaza o `mktemp`**, e as seis mutações (D1, D2, D3, **D4**,
D5, **D6**) caem com `ASSERT FALHOU`. R1–R5 sem regressão; o script só mudou no
cabeçalho (4 → 7 arquivos). As ressalvas que restam são P3 (não bloqueiam):
`setup` apaga os arquivos do servidor já iniciado, HTTP 5xx é tratado como
divergência, `publish` cria `$pv/app` antes de checar o backup e um caso raro
de `sha256sum` no `served_sha`.

---

## 1. Teste executado no `e76d255` (saída colada)

```
$ bash deploy/staging/web-classicos.test.sh
rc=0
tmp antes=19 depois=19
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
ERRO: /tmp/tmp.phJxZ7BrzV/bk/classicos.pre-c0ffee1 ja existe; recusando sobrescrever o backup original
# D4 preview/app e arquivo: falha limpa, sem criar backup, nada alterado, retentativa possivel
mkdir: cannot create directory '/tmp/tmp.phJxZ7BrzV/pv/app': File exists
ERRO: nao foi possivel criar /tmp/tmp.phJxZ7BrzV/pv/app (nada foi alterado)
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
ERRO: falha na publicacao; restaurando /tmp/tmp.phJxZ7BrzV/bk/classicos.pre-d3d3d31
rm: cannot remove '/tmp/tmp.phJxZ7BrzV/pv/app/auth-session.js': Is a directory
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
...
login.js servido DIFF
...
ERRO: falha na publicacao; restaurando /tmp/tmp.phJxZ7BrzV/bk/classicos.pre-bbbb002
# base_url divergente em app/ (client-api.js)
# base_url com 404 e divergencia (nao e rede fora)
# D5 servidor fora: disco correto, publicacao MANTIDA, exit 4 e aviso
...
client-api.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:24720)
...
company-switch-ui.js servido NAO CONFERIDO (sem resposta de http://127.0.0.1:24720)
PUBLICADO_SEM_CONFERIR_SERVIDO bbbb005
AVISO: disco conferido, mas o hash SERVIDO nao pode ser conferido; publicacao mantida. Repita: verify /tmp/tmp.phJxZ7BrzV/new /tmp/tmp.phJxZ7BrzV/pv http://127.0.0.1:24720
# D5 rollback do publish mantido continua funcionando
ROLLBACK bbbb005 OK
TESTE_OK
```

`rc=0` e **tmp 19 → 19**: o `cleanup` (`[ -z "$srv" ] || kill "$srv" 2>/dev/null
|| true; rm -rf "$t"`) resolve o P1. Antes, `rc=1` e tmp 14→15.

## 2. Mutações (script `e76d255`, teste `e76d255`)

| Mutação | Resultado | Assertiva |
|---|---|---|
| D1 sem `ROOT_ONLY` no servido | rc=1 | `ASSERT FALHOU: 7 servidos OK` |
| D2 `$1`→`$*` no `die` | rc=1 | `ASSERT FALHOU: D2 mensagem termina com o codigo` |
| D3 `return $rc`→`return 0` | rc=1 | `ASSERT FALHOU: D3 mensagem restauracao falhou` |
| **D4** remove o `mkdir`/`die` | rc=1 | `ASSERT FALHOU: D4 exit 2` |
| D5 curl-falha 4→1 | rc=1 | `ASSERT FALHOU: D5 exit 4` |
| **D6** remove `2>/dev/null` | rc=1 | `ASSERT FALHOU: D6 stderr sem ruido` |

Todas as seis caem; **D4 e D6**, que antes chegavam a `TESTE_OK`, agora falham
com `need`. Em cada mutação o tmp ficou estável (20→20; o `d` do driver entra
antes da contagem — nenhum vazamento líquido).

## 3. R1–R5: sem regressão

As seções R1 (recusa e preserva backup), R2 (arquivo ausente), R3 (falha no
meio restaura), R4 (rollback remove o novo) e R5 (commit/args) rodam e passam no
`e76d255`; o diff do teste não toca essas linhas, só D2/D4/D3/D6/base_url e a
contagem de servidos.

## 4. O que mudou (474c2c8 → e76d255)

- **Script (1 linha):** cabeçalho `base_url` deixou de dizer "4 arquivos de
  app/" e passou a "7 arquivos (4 de app/ e 3 da raiz do preview; ver abaixo)",
  coerente com o parágrafo de D1/R6 e com o loop de 7 servidos.
- **Teste:** `cleanup()` com `kill … 2>/dev/null || true` e `rm -rf "$t"` (trap
  único no topo, sem retrap); `need()` aplica cada assertiva com
  `ASSERT FALHOU`; D4/D3/D6/base_url/D5/7-servidos passaram a usar `need`; D6
  agora exige **stderr vazio** (`test ! -s "$t/err"`).

## 5. Ressalvas P3 (não bloqueiam)

- **`setup` apaga `srv.js`/`port`/`doc`** do servidor já iniciado
  (`rm -rf "$t"/*`). Funciona (o processo já carregou; `serve_new` recria
  `doc` e a `base` já foi lida), mas é frágil; um `setup` que preserve os
  arquivos do servidor seria mais claro.
- **HTTP 5xx = divergência (exit 1, restaura)**, por desenho. Um 5xx transitório
  de Caddy/reverse proxy durante o `verify` pode reverter uma publicação
  correta; o operador precisa saber. (O 4 é só para curl sem resposta.)
- **`publish` cria `$pv/app` antes** de checar `classicos.pre-<commit>`; uma
  recusa de republicar pode criar `app/` (inofensivo).
- **`served_sha`**: se `sha256sum` do temporário falhar, a função pode devolver
  0 com hash vazio e o `verify` trata como DIFF, não como "não conferido".
  Improvável.

## 6. web-cutover.sh e VPS

- `web-cutover.sh` **não está no diff** e **não é versionado**; o hash
  `b028b32f…0078` é o baseline do runbook, **não verificado na VPS** (sem
  acesso).
- O teste roda só em diretórios temporários e num servidor node em
  `127.0.0.1:<porta efêmera>`; **nenhum efeito na VPS, API, Caddy ou CSP**.
- A instalação real na VPS **não foi feita por mim**; este parecer libera o
  merge e a instalação, que devem ser executados e conferidos pelo CI/CD.

## 7. O que não foi provado

- O hash atual do `web-cutover.sh` na VPS.
- O comportamento do script contra o Caddy real de hml (o teste usa um servidor
  HTTP local).
- A execução do `publish` real na VPS (nada foi executado fora de diretórios
  temporários).

## 8. Liberação

- **Merge:** **liberado**.
- **Instalação na VPS:** **liberada** (o script está correto; o teste agora é
  evidência válida com `rc=0` e as seis mutações cobertas). A execução e a
  conferência na VPS ficam com o CI/CD.
- Nada foi mesclado, commitado ou instalado; worktree e temporários removidos.
