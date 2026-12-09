# Parecer QA — PR #224 head 75ffc2b (P1/P2 do 401 e refresh tardios)

- **Repo:** `D:\dev\amparius` (worktree temporário, já removido). Branch
  `fix/session-exit-unificado`, head **`75ffc2b`** sobre `dfca55f` (3 commits
  desde `55baccf`). Cartões `V63XI50g`/`EoXkf3VN`; este parecer cobre só o que
  o head novo fechou: P1, P2, cleanup do handler e o teto de bundle.
- **Escopo (`git diff dfca55f..75ffc2b`):** 6 arquivos, +187/−8 —
  `app/src/session.js`, `web/staging/auth-session.js`, `app/budgets.json`,
  `app/tests/session.test.mjs` (+68), `app/tests/session-exit.test.jsx` (+17),
  `web/staging/auth-session.test.mjs` (+88). Sem Go, sem dependência nova,
  sem i18n/estilo/doc de design.

## Veredito: APROVADO COM RESSALVAS — **publicação em hml liberada**

Os dois achados que eu havia bloqueado para publicação estão fechados e
provados por mutação, e o teto de bundle foi ajustado de forma explícita. As
ressalvas que restam são follow-up (uma linha no ADR, um resíduo pré-existente
de troca enfileirada e dois testes que só existem no meu ensaio, não na suíte).
Não mesclei; não publiquei.

## 1. P1 — 401 tardio não derruba a sessão nova

- `authorizedFetch` guarda o token do envio (`session.js:49`) e só chama
  `expire()` no 401 se **houve token** e ele ainda é o vigente
  (`session.js:56`): `status === 401 && token && getAccessToken() === token`.
  Sem token no envio não expira; com token de outra geração (B) não expira;
  com token de uma sessão já encerrada (null) não expira.
- **Caminho legítimo coberto:** o teste antigo de 401 com o token vigente
  continua verde — duas leituras 401 na mesma sessão encerram **uma vez**
  (`onSessionExpired` 1×, logout 1×, segunda leitura sem Authorization).
- **Testes novos:** "401 tardio da sessão A não encerra a sessão B" (a resposta
  volta ao chamador, B mantém `tok-b`/`ref-b`, `isAuthenticated`, zero
  notificações) e "401 sem token no envio não chama expire".
- **Mutação A:** removendo `token && getAccessToken() === token`, os **dois**
  testes novos falham (8 pass / 2 fail) — o guard é o que segura o caso.
- Não achei caminho em que um 401 **legítimo da sessão atual** deixe de
  encerrar: se o token não mudou, expira; se mudou (refresh/troca), o token do
  401 é o antigo e o novo segue válido (se o novo também estiver inválido, a
  próxima requisição 401 com ele encerra).

## 2. P2 — falha do refresh preventivo de A após login B

- `preventiveRefresh` captura `startEpoch` (`auth-session.js:143`) e, em
  `REFRESH_INVALID`/`REUSE`, só encerra se `epoch === startEpoch` (`:151`),
  via `expire()` (mesmo encerramento do Sair, notificação única). Na falha
  genérica (rede/5xx), se o epoch mudou, retorna sem reagendar (`:156`); se não
  mudou, mantém o reagendamento antigo.
- **Testes novos:** refresh de A falhando após login B mantém `tb`/`rb` e não
  notifica; controle positivo no mesmo epoch encerra e notifica **uma vez**.
- **Mutação B:** removendo o guard de epoch, o teste do P2 falha (22 pass/1
  fail); o controle positivo continua passando.
- **Bônus verificado (não está na suíte):** com scheduler falso, montei um teste
  descartável em que a falha de rede de A chega depois do login B. No head,
  o timer agendado no login de B é **preservado** (`timers 1→1`,
  `timer_de_B_preservado true`, token `t-b`); removendo `if (epoch !==
  startEpoch) return;`, o timer de B é **substituído** e o teste falha. Ou
  seja: o guard de rede funciona, mas **não tem teste permanente** (P3).

## 3. Cleanup de `setOnSessionExpired`

- Teste unitário novo: `setOnSessionExpired` devolve cancelamento e o handler
  removido não é chamado no `expire`.
- Teste de componente novo `(f)`: `cleanup()` desmonta o shell; `expire` depois
  do desmonte encerra a sessão local mas **não** notifica a tela.
- **Mutação C:** fazendo `setOnSessionExpired` devolver um no-op (sem restaurar),
  o teste unitário **falha** e o `(f)` **falha** — o cancelamento é o que
  protege.

## 4. Teto de bundle — aceito

- O diff toca **só** o `home-app` em `budgets.json`: 40.000 → **41.000**
  (`maxJsGzipBytes`, linha 15), mais o `$comment` marcado como **revisão 5**
  explicando a margem de 19–26 bytes que impedia correção e o code-split como
  recuperação futura. Os outros tetos (30/33/6/90/11 KB) estão intactos.
- A decisão está registrada no **commit** (`git show -s 75ffc2b`: "Conforme
  decisão do Líder, o teto do home-app sobe para 41.000…") e no `$comment`.
- **Build medido aqui:** `home-app` **39.973 / 41.000** (folga **1.027 B**);
  `app 29.472/30.000`, `ativacao 31.713/33.000`, `ajuda 3.861/6.000`,
  `financeiro 86.982/90.000`, CSS 9.0/11.0 KB. **Gate OK.** (O `$comment` cita
  39.981/19 B; a diferença de 8 B é ruído de ambiente — em ambos os casos a
  margem com 40.000 era impraticável.)
- **Aceito o teto de 41.000**, com uma ressalva documental: o **ADR 0052
  (linha 87)** ainda diz "home = 40 KB". Atualizar a linha/nota de revisão 5
  para 41 KB, senão o contrato escrito diverge do `budgets.json` (P3).

## 5. Suíte e gate (reexecutados)

- `node --test web/staging/*.test.mjs` → **123/123**, 0 falhas.
- `npm test` em `web/staging/app` → **56 node + 225 vitest (20 arquivos)**,
  exit 0 (eram 54+224; +2 node do P1, +1 vitest do cleanup).
- `npm run build` → **Gate de bundle: OK**; entry `app-SDQDC6SD.js`; CSP
  `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` **inalterado**.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3935 bytes gzip**.
- `git diff --check` limpo. Nenhum teste antigo regrediu (as contagens subiram
  só pelos novos).

## 6. Ressalvas / lacunas (não bloqueiam publicação)

1. **Troca enfileirada antes do logout pode agir na sessão de B (pré-existente).**
   Se uma `switchCompany` fica enfileirada atrás de um refresh em voo e o
   usuário faz Sair + login B antes de ela acordar, o `doRefresh` enfileirado
   usa o refreshToken de **B** e o alvo de **A**; se B tiver acesso à empresa,
   a sessão de B **troca de empresa** silenciosamente. Reproduzi em teste
   descartável (`switch_outcome ok, user b, company c2`) **também em
   `dfca55f`** — ou seja, não foi introduzido por este head e já está no web
   publicado (419743f). Correção de uma linha: no `doRefresh`, depois de
   esperar a renovação em voo, `if (epoch !== startEpoch) throw
   SESSION_CLOSED` antes de usar o token; teste da troca enfileirada. P2/P3,
   cartão separado.
2. **Testes que só fiz fora da suíte:** falha de rede de A após login B (timer
   de B preservado) e a troca enfileirada acima. Vale transformar em testes
   permanentes.
3. **ADR 0052 linha 87** ainda com home 40 KB (ver §4).
4. `clientAPI` de módulo com 401 segue sem encerrar sessão — débito fora deste
   PR, como combinado.

## 7. O que não reabri

`expire` do Sair, login com senha errada, EoXkf3VN, P3 e i18n não foram tocados
por este head (o diff não inclui os arquivos/trechos correspondentes além do
`preventiveRefresh`). O débito do `clientAPI` continua fora.

## 8. Publicação

**Liberada.** É client web (sem API, Caddy, migração ou dependência); o gate
local está verde, o CSP segue igual e o teto foi ajustado com decisão
registrada. Recomendo ao Testador cobrir em hml: (a) 401 tardio de A com B
logado (B continua; nada de "sessão expirada"); (b) refresh de A falhando
depois do login B; (c) aviso/e-mail da sessão expirada na tela de login; e (d)
o comportamento normal de Sair/expirar. A CI do GitHub não é gate deste
repositório (decisão do Ronaldo, 06/12/2026).
