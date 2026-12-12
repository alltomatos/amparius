# Parecer — guarda dos clássicos (`c95afca`) e fecho da pK2PIlMh

- **Data:** 12/12/2026, 17:31–18:0x (America/Fortaleza)
- **Escopo revisado:** `b9270f4` (correção do §7.13) + `c95afca`
  (`deploy/staging/web-classicos.sh`, `web-classicos.test.sh`, §7.14), sobre
  `c5a9d8e` (= `origin/main`). Branch `fix/hml-classicos-commit-guard`.
- **Método:** leitura do diff e do script completo, suíte versionada rodada
  localmente (WSL, bash 5.1), testes adversariais próprios em diretórios
  temporários e verificação pela borda em `https://hml.amparius.com`.
- **Sem commit.** Árvore rastreada intacta; nenhum arquivo do repo alterado
  (só este parecer, novo e não rastreado).

## Veredito

| Pergunta | Resposta |
| --- | --- |
| Push de `b9270f4` + `c95afca` | **LIBERADO** |
| Fatia pK2PIlMh declarada concluída | **SIM**, com os dois cartões do Testador (A médio, B baixo) e as correções baixas F1–F4 aplicadas num commit de docs/teste (nenhuma exige nova publicação ou reteste em hml) |
| Bloqueio funcional | Nenhum. A borda serve exatamente os 7 clássicos do `c5a9d8e` e a guarda foi provada por conta própria |

## O que rodei (reproduzível)

1. Suíte versionada, no repo:
   `bash deploy/staging/web-classicos.test.sh` → **`TESTE_OK`**
   (node 22.22.3; incluiu o bloco `base_url` com servidor HTTP local e os 7
   "servido OK").
2. Guarda, por conta própria (diretórios temporários, `sha256sum` da árvore
   inteira do preview e do backup antes/depois):
   - fonte de outro commit → **rc=3**, preview e backup com hash idêntico,
     nenhum `classicos.pre-*`/`classicos.*` criado;
   - `SHA256SUMS` ausente → **rc=3**, preview intacto;
   - fonte adulterada → **rc=3**, preview intacto;
   - manifesto com entrada apontando arquivo ausente → **rc=3**;
   - `pack` em destino não vazio → **rc=3**; commit inexistente → **rc=3**
     sem criar o destino;
   - `rollback` de commit sem backup → **rc=2**; `rollback` do commit certo →
     **rc=0**, raiz e `app/` voltam ao estado anterior;
   - commit com `../`, `a/b`, `abc`, `abc/..` → **rc=2**.
3. `pack c5a9d8e .` num diretório novo: `COMMIT =
   c5a9d8ebee3a015f41f7dddbcc296ec0256f9179`, `SHA256SUMS` com **7 linhas**
   (todas `OK`), e `publish` instala **7 na raiz + 4 em `app/`** com os mesmos
   hashes da fonte.
4. Borda (`hml.amparius.com`, sem sessão):

   | Arquivo | HTTP | Bytes | SHA-256 (12) |
   | --- | --- | --- | --- |
   | `client-api.js` | 200 | 32506 | `b160154a878a` |
   | `login.js` | 200 | 12216 | `15a745324de9` |
   | `auth-catalog.js` | 200 | 4686 | `aae45f29535f` |
   | `auth-session.js` | 200 | 15377 | `19e85e388dd2` |
   | `route-guard.js` | 200 | 2131 | `7d15f6c535e9` |
   | `company-switch.js` | 200 | 5492 | `315531ea56ee` |
   | `company-switch-ui.js` | 200 | 6496 | `06bd0b7bec02` |

   Tokens no `client-api.js` servido: `requires_approval=1`, `getApproval=2`,
   `approvalId=5`. `/` = 200 com entry `dist/app-56CIMJDP.js`; os 4 chunks
   citados no §7.14 (`financeiro-C35MGSPB`, `ApprovalQueue-QOPVEXLG`,
   `ParcelasPanel-VPXYGWNO`, `PayablePanel-QCEPEPR5`) = 200; `/login.html`,
   `/healthz`, `/readyz` = 200; `/_dev/` = 404; `/v1/context` = 404;
   `/v1/finance/approvals` = 401; `/app/*` = 308.
5. Git: `origin/main = c5a9d8e`; `c95afca` **não** está no `origin`; o SHA do
   script versionado é `c0039946…1417`, igual ao "Depois" da tabela do §7.14;
   `git show --check` limpo nos dois commits.
6. Blobs do `c5a9d8e`: os 7 `.js` batem byte a byte com a coluna "Repo" do
   §7.14; `client-api.js` do `3d8535f` = 31.810 B / `75a7963e…c4491`, como
   registrado; `staging.css` (3.181 B / `a9a2caee`) e `login.html` (3.374 B /
   `ab8deb58`) também batem.

## Resposta ao brief

1. **Guarda falha antes de instalar/publicar:** sim. `need_manifest` é a
   primeira coisa depois de validar diretórios (`web-classicos.sh:130`) e roda
   antes de `mkdir`, backup e `install`. Os três casos dão **rc=3**, sem
   manifesto, backup ou arquivo parcial no preview (hash da árvore idêntico).
   Divergência de hash **servido** é o único caso detectado depois de instalar:
   restaura o backup e sai 1 (comportamento correto e testado).
2. **Caminhos e expansões:** `commit` é validado por regex hex (7–40) e vira
   nome de diretório — sem `/`, `..` ou glob; `r` em todos os laços vem das
   constantes `ROOT_FILES`/`APP_FILES` (`${r##*/}`), nunca da fonte. Não há
   `eval`, `source` ou expansão de conteúdo de arquivo. `SHA256SUMS` é usado
   só como **leitura** por `sha256sum -c`; não há caminho de escrita derivado
   dele. O `rollback` usa `classicos.pre-<commit>` do commit informado e
   recusa backup alheio/ausente (rc=2). O manifesto cobre os 7 clássicos
   (7 linhas) e o `publish` instala só eles (7 na raiz + 4 em `app/`); **arquivo
   extra na fonte é ignorado e nunca instalado nem copiado** (testado). Não é
   "recusado", é descartado — risco zero.
3. **`web-cutover.sh` só na VPS:** confirmado que não é versionado
   (`git ls-files deploy/staging` não o lista). O §7.14 documenta
   `b028b32f…0078 → 6acc88ef…15ca` e os backups
   `web-cutover.sh.pre-classicos-guard-20261212` /
   `web-classicos.sh.pre-classicos-guard-20261212` (este com
   `3e0de504…df87`, que é o hash antigo do script versionado). Item atendido.
4. **Runbook:** os comandos de `pack`/`publish`/`rollback` são coerentes com o
   que está no ar e com o script (saída "11 disco OK, 7 servido OK",
   `PUBLICADO c5a9d8e`). Ressalvas baixas em F1–F3.
5. **Testes:** a suíte roda e passa neste ambiente. Asserções reais na
   esmagadora maioria (24 `need`, 12 `fails`, 15 `cmp`, mais `test`/servidor
   local); **uma é tautológica**: F4. Não há teste para
   `web-cutover.sh check` porque o script não está no repo (F5).

## Achados

| # | Gravidade | Evidência | Impacto | Correção / critério de aceite |
| --- | --- | --- | --- | --- |
| F1 | Baixo (doc) | §7.14, linha 1181: `classicos.c5a9d8e/` descrito como "7 `.js`, `PRESENTES`, `COMMIT` e `SHA256SUMS`". O script (`:139-141`) grava **11** `.js` (7 raiz + 4 `app/`) + `COMMIT` + `SHA256SUMS`, e **não** grava `PRESENTES` (esse só existe no `classicos.pre-`) | Quem for recuperar o backup pode procurar `PRESENTES` e concluir que a cópia está inválida; o número de arquivos induz a erro | Corrigir a linha: "11 `.js` (7 raiz + 4 `app/`), `COMMIT` e `SHA256SUMS`". Aceite: a frase descreve o conteúdo real; o rollback continua apontando para `classicos.pre-<commit>/` |
| F2 | Baixo (doc/reprod) | §7.14, linha 1172: `tar -xzf classicos-src-c5a9d8e.tar -C classicos-src-c5a9d8e` — o tar não é criado nem transferido em nenhum ponto do runbook e `-C` exige diretório existente | Receita não reproduz o publish para o próximo corte sem adivinhação | Incluir a criação/envio do tar e `mkdir -p` antes do `-C` (ou extrair com `-C .`). Aceite: sequência copiável que produza o diretório com `COMMIT`+`SHA256SUMS` e o `publish` aceite |
| F3 | Baixo (doc) | §7.14, linha 1225: "manager = 200". Pela borda, `/manager`, `/manager/`, `/manager/index.html` e `/manager.html` dão **404** | Bloco de verificação com uma linha que não reproduz (herdada das edições anteriores, não é regressão deste commit) | Remover, qualificar (porta interna) ou corrigir o caminho. Aceite: cada linha do bloco reproduz ou está qualificada |
| F4 | Baixo (teste) | `web-classicos.test.sh`, E1: `need "E1 sem backup" test ! -e "$t/bk/classicos.pre-abcdef1"`. O `publish` usa o argumento `abc1234`, então o caminho verificado nunca seria criado | Asserção tautológica: passaria mesmo se a guarda criasse o backup antes de validar o manifesto. O comportamento real está correto (meu teste confirma que nem `pre-abc1234` nem `pre-abcdef1` existem), mas o teste versionado não prova | Trocar `abcdef1` por `abc1234` (e, se quiser, manter a checagem de `pre-<commit>` inexistente). Aceite: a asserção olha o caminho que o script realmente usaria |
| F5 | Médio (risco) | `web-cutover.sh` (com o novo `check` obrigatório da fonte dos clássicos) não existe no repo; só na VPS, com backup local. O §7.14 registra os hashes `b028b32f → 6acc88ef` | Reconstrução da VPS ou restauração do backup antigo devolve o cutover sem a guarda, sem diff no repo e sem teste; a proteção contra o incidente de hoje fica dependente de um arquivo não versionado | Versionar em `deploy/staging` com teste do `check` (ou issue com dono e prazo — sugiro Especialista CI/CD). Aceite: script no repo + teste que reproduza `rc=3`/`rc=1`/`CLASSICOS OK`; runbook aponta para o arquivo versionado. **Não bloqueia o push** (a guarda durável de `web-classicos.sh` está versionada e provada) |
| F6 | Baixo (operação) | Falha depois de instalar (hash servido divergente) restaura o preview, mas deixa `classicos.pre-<commit>` e `classicos.<commit>`; repetir o mesmo commit dá **rc=3** ("ja existe") | Operador pode ficar preso após uma falha transitória (ex.: CDN/proxy) | Documentar no §7.14 a retentativa (remover `pre-` e `classicos.<commit>`, ou republicar com outro diretório). Aceite: procedimento no runbook; mensagem já indica o motivo |
| F7 | Informativo | `pack` com um dos 7 arquivos ausente no commit deixa os arquivos já extraídos no destino, sem `COMMIT`/`SHA256SUMS` | Inofensivo: `publish` recusa a fonte. Só lixo temporário | Opcional: apagar o destino na falha do `pack` |
| F8 | Informativo | Alguns `web/staging/*.js` têm CRLF na árvore de trabalho com blob LF (`git ls-files --eol`: `w/crlf`), e `git status` fica limpo (autocrlf) | Cópia do worktree como "fonte" mudaria bytes; é exatamente o que a guarda nova impede | Nenhuma ação no commit; usar sempre `pack` (blob do git), como o runbook já manda |
| F9 | Informativo | O "Não provado neste corte" do §7.14 (navegador) já foi coberto pelo reteste de hoje (itens 3 e 5 aprovados), mas o runbook não aponta o parecer | Leitor do runbook pode achar que a tela segue sem prova | Acrescentar uma linha citando `docs/qa/hml-pk2pilmh-reteste-56CIMJDP-2026-12-12.md` |

## Fecho da fatia

O que faltava para fechar — raiz clássica coerente com o bundle e guarda contra
publicar fonte de outro commit — está feito, no ar e provado: os 7 arquivos
servidos batem com os blobs do `c5a9d8e`, o `client-api.js` tem os tokens do
fluxo de aprovação e a guarda falha fechada. O reteste do Testador cobre os
itens 3 e 5 e deixa dois cartões (A médio, B baixo), ambos aceitos como
ressalva. Portanto: **fatia concluída**, com F1–F4 corrigidas no mesmo push
(recomendado, são quatro linhas e não mudam comportamento) e F5/F6 como
demandas registradas. Se o Líder preferir fechar agora, F1–F4 viram cartões de
documentação/teste — não há risco operacional em nenhuma delas.

## Não provado por mim (NEEDS EVIDENCE)

Só o que existe exclusivamente na VPS e eu não alcanço daqui:

- Hashes reais de `web-cutover.sh` antes/depois (`b028b32f…0078` →
  `6acc88ef…15ca`) e a existência dos `.pre-classicos-guard-20261212`.
- Prova do `check` na VPS: `classicos-src-3d8535f` → rc=3;
  `classicos-src-c5a9d8e` com preview velho → rc=1;
  `CLASSICOS OK c5a9d8e…` depois.
- `/version` em `127.0.0.1:18097` = `{"commit":"803b805"}`, o `18096` =
  `8e4a65f`, o Caddy ativo `44c4bf1a`, `goose = 75`, e "0 5xx em 20 min".
- Se o `manager = 200` (F3) vinha de um caminho interno.

Já tentei o que é alcançável: borda completa, blobs do git, hashes dos
scripts versionados e `origin`. Fica registrado no §7.14 por quem rodou; não
tenho artefato colado para conferir.

## NEEDS INPUT

Nenhum bloqueio. Default se ninguém decidir: aplicar F1–F4 neste push e abrir
issue de F5 para o Especialista CI/CD, com o §7.14 apontando o arquivo
versionado quando ele existir.
