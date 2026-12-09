# Parecer QA â€” PR #224 (encerramento de sessÃ£o unificado: V63XI50g, EoXkf3VN, P3)

- **Repo:** `D:\dev\amparius` (worktree temporÃ¡rio em
  `â€¦/Temp/opencode/amparius-pr224`). Branch `fix/session-exit-unificado`,
  commits **`80693e6`** e **`dfca55f`** sobre `55baccf` (que jÃ¡ contÃ©m
  9e1bc2d/98185c0). CartÃµes `V63XI50g` (#165), `EoXkf3VN` (#164) e o P3 do
  parecer 98185c0. **NÃ£o mesclei, nÃ£o publiquei.**
- **Escopo (`git diff --stat 55baccf..dfca55f`):** 13 arquivos, +524/âˆ’39 â€”
  `auth-session.js` (+38), `auth-session.test.mjs` (+98), `session.js` (+8/âˆ’2),
  `AuthenticatedApp.jsx` (+48/âˆ’?), `Login.jsx`/`app.js`/catÃ¡logos de login,
  `styles.css`, `session-exit.test.jsx` (novo, 198), `session.test.mjs` (+82),
  `login.test.jsx` (+18) e o doc de design. Sem Go, sem dependÃªncia nova.

## Veredito: APROVADO COM RESSALVAS

O que os cartÃµes pedem estÃ¡ implementado e testado: 401/expiraÃ§Ã£o usa o **mesmo
encerramento** do Sair (`expire â†’ logout`: epoch++, storage limpo antes da rede,
logout nÃ£o aguardado), notifica **uma vez**, 401 repetido nÃ£o faz nada, o cache
e a lista do seletor sÃ£o limpos mesmo se a limpeza falhar (EoXkf3VN), e o P3
distingue `SESSION_CLOSED` de `REFRESH_INVALID`. O login com senha errada **nÃ£o**
encerra sessÃ£o. PorÃ©m achei **uma regressÃ£o nova (P1)**: um 401 de uma
requisiÃ§Ã£o antiga da sessÃ£o A, que chega **depois** do login B, **derruba B** â€”
e um caso vizinho (P2) em que o refresh preventivo de A falhando apÃ³s o login B
tambÃ©m derruba B. AlÃ©m disso, o `home-app` ficou com **20 bytes** de folga.

**Merge: liberado.** **PublicaÃ§Ã£o em hml: nÃ£o liberada** atÃ© corrigir o P1
(e, recomendado, o P2) e decidir a folga do bundle. Tudo no client web.

## 1. V63XI50g â€” expiraÃ§Ã£o/401 com o mesmo encerramento do Sair

- `auth-session.expire(reason)` (`auth-session.js:283-288`) faz
  `void logout()` + `onSessionExpired(reason)` e devolve `false` se nÃ£o hÃ¡
  token/refresh token. `logout()` roda o trecho sÃ­ncrono (epoch++, zera
  `refreshInFlight`, `clearSession()`) **antes** do primeiro `await`
  (`auth-session.js:257-280`), entÃ£o os tokens somem antes da rede e antes de
  notificar. A rede do `/v1/auth/logout` Ã© best-effort e **nÃ£o Ã© aguardada**
  (`void logout()`).
- **Notifica uma vez:** a segunda chamada de `expire` encontra tokens nulos e
  retorna `false`; o teste de sessÃ£o e o `(a)` montam 401 paralelos e checam
  `onSessionExpired` 1Ã—.
- `preventiveRefresh` em `REFRESH_INVALID`/`REUSE` trocou `clearSession()` por
  `void logout(); onSessionExpired(err.code)` (`:148-151`) â€” mesmo caminho
  local; ver P2 abaixo sobre a notificaÃ§Ã£o tardia.
- `setOnSessionExpired(handler)` (`:73-81`) permite o shell registrar/desfazer
  o handler; `AuthenticatedApp` registra `endSession(onSessionExpired)` no
  efeito (`AuthenticatedApp.jsx:138-145`).
- **Topo do app:** `app.js` guarda `sessionExpired`, passa `sessionExpired` e
  `initialEmail` (do estado, nÃ£o do storage) ao login e resolve o destino com
  `destinationAfterLogin(location.hash)` na hora de entrar; `onSessionExpired`
  sÃ³ faz `setSessionExpired(true)` + `setAuthenticated(false)`.
  `Login.jsx` mostra `auth.login.session_expired` em `role="status"` e
  prÃ©-preenche o e-mail. A chave existe **em pt-BR e es-419** e a paridade Ã©
  coberta pelo teste de catÃ¡logo. `login.test.jsx` novo confere aviso + e-mail
  + `localStorage` **intocado**.
- `styles.css` ganhou `.cw-notice` (mesma caixa do aviso offline) via `@apply`;
  build passou.

## 2. RegressÃ£o do login por senha errada â€” **nÃ£o** encerra sessÃ£o (confirmado)

O login usa `createLoginFlow(ctx.session)` (`Login.jsx:77`) â†’
`session.login` (`login-controller.js:17`) â†’ `clientAPI.login`. **NÃ£o** passa
por `authorizedFetch` (`session.js:48-54`), entÃ£o um 401 de credencial invÃ¡lida
nÃ£o chama `expire`. Nenhuma mudanÃ§a aqui.

## 3. EoXkf3VN â€” ordem e caminho de falha

`AuthenticatedApp.endSession(finish)` (`:115-129`): guarda de reentrÃ¢ncia
(`endingSession`), `await resetTenantSession().catch(() => {})` (a falha da
limpeza Ã© engolida), `switcher.reset()` **sempre** roda, e sÃ³ entÃ£o `finish()`
(logout + `onLoggedOut`). O teste `(c)` faz `client.cancelQueries` lanÃ§ar,
confirma `reset` chamado, `listCompanies()` vazio, `onLoggedOut` 1Ã— e a ordem
`["reset","logged-out"]`. O `(e)` cobre clique duplo no mesmo tick (1 logout).
MutaÃ§Ã£o removendo o `.catch` â†’ `(c)` falha; removendo a guarda â†’ `(e)` falha.

## 4. P3 â€” `doRefresh` sem token

`doRefresh` captura `startEpoch` na entrada (`:164`) e, sem token, lanÃ§a
`SESSION_CLOSED` se o epoch mudou; senÃ£o `REFRESH_INVALID` (`:181-188`). O teste
novo cobre os dois caminhos e a troca enfileirada (P3). MutaÃ§Ã£o revertendo para
`REFRESH_INVALID` fixo â†’ teste **falha** (19 pass/1 fail). O refresh normal
(nÃ£o coberto por essa condiÃ§Ã£o) segue verde na suÃ­te.

## 5. Achados por gravidade

### P1 (novo, regressÃ£o) â€” 401 tardio de A derruba a sessÃ£o B

`authorizedFetch` captura o token na hora da chamada, mas no 401 chama
`ctx.session.expire()` **sem verificar se a sessÃ£o ainda Ã© a mesma**
(`session.js:53`). SequÃªncia: A logado â†’ requisiÃ§Ã£o autenticada em voo â†’
Sair â†’ login B no mesmo shell (sem reload) â†’ a resposta 401 da requisiÃ§Ã£o de A
chega â†’ `expire()` vÃª os tokens de **B** e encerra B ("SessÃ£o expirada").
Reproduzi em teste descartÃ¡vel (removido): `token_apos_401_antigo = null`
(esperado `t-b`). Risco: perda da sessÃ£o nova (sem vazamento de dado). Ã‰ a
mesma classe que o time jÃ¡ protegeu no SHjZNXBg, agora pelo lado do 401.
**CorreÃ§Ã£o sugerida:** guardar o token usado no envio e sÃ³ expirar se
`ctx.session.getAccessToken() === tokenDoEnvio` (ou expor
`expireIfCurrent(token)`); teste com a corrida.
**Isto bloqueia a publicaÃ§Ã£o, nÃ£o o merge** (a correÃ§Ã£o Ã© pequena).

### P2 (prÃ©-existente, no caminho tocado) â€” refresh preventivo de A falhando apÃ³s login B

No `preventiveRefresh` (`:148-151`), a falha `REFRESH_INVALID/REUSE` chama
`void logout(); onSessionExpired(...)` **sem checar o epoch**. Se o refresh de A
estava em voo, o usuÃ¡rio fez Sair e logou B, e a requisiÃ§Ã£o **falha** (nÃ£o
sucede) depois, o `logout()` limpa os tokens de **B** e notifica. Reproduzi em
teste descartÃ¡vel: `token_apos_falha_de_A = null` (esperado `t-b`). O guard de
epoch atual sÃ³ cobre o caminho de **sucesso** do refresh. **CorreÃ§Ã£o:** aplicar
o guard de epoch tambÃ©m na rejeiÃ§Ã£o (no `doRefresh`, rejeitar com
`SESSION_CLOSED` quando o epoch mudou; ou capturar o epoch no
`preventiveRefresh` e nÃ£o encerrar/notificar se mudou). Vale teste.

### P1 (gate de release) â€” `home-app` com 20 bytes de folga

`dist/bundle-report.json` do build deste commit: **home-app gzip = 39.980
bytes**, teto **40.000**, folga **20 bytes** (o relatÃ³rio arredonda para
"40.0/40.0"). `app` 29.473/30.000 (527 B), `ativacao` 31.714/33.000,
`financeiro` 86.980/90.000, CSS 9.0/11.0 KB. O gate passou, mas **20 bytes nÃ£o
sÃ£o margem utilizÃ¡vel**: qualquer string nova quebra o build. Antes de
publicar, decidir explicitamente: subir o teto do `home-app` (ex. 41.000) com
registro em `budgets.json`/nota de revisÃ£o do ADR 0052, ou enxugar â‰¥0,2 KB.
NÃ£o deixar como estÃ¡ sem decisÃ£o.

### P2 (fora deste PR) â€” 401 no `clientAPI` de mÃ³dulo nÃ£o encerra sessÃ£o

Confirmado o achado do engenheiro: os mÃ³dulos usam `ctx.clientAPI` direto â€”
`financeiro/index.js:40` (`api: ctx.clientAPI`), `ApprovalQueue.jsx:63`,
`CaixaPanel.jsx:36`, `TitleDetail.jsx:76` â€” e o `client-api.js` transforma 401
em `AUTHENTICATION_REQUIRED` (`client-api.js:37`) **sem** chamar
`session.expire`. Logo, um 401 do Financeiro mostra erro no mÃ³dulo e **nÃ£o**
leva ao login; a sessÃ£o sÃ³ cai no prÃ³ximo `authorizedFetch` (mÃ³dulos/preferÃªncia).
Ã‰ **dÃ©bito separado** (nÃ£o cabe neste PR): o certo Ã© o transporte do
`clientAPI` compartilhar o mesmo hook de expiraÃ§Ã£o (ou as chamadas passarem por
`authorizedFetch`). Manter cartÃ£o prÃ³prio.

### P3 (menores)

- `preventiveRefresh` chama `void logout()` + `onSessionExpired` em vez de
  `expire()`; em tese pode notificar de novo se a sessÃ£o jÃ¡ tiver sido
  encerrada, mas o ciclo de vida do handler/guard cobre o caso real. Usar
  `expire()` (ou o guard de epoch) deixa idempotente.
- Sem teste do cleanup de `setOnSessionExpired` (restauraÃ§Ã£o do handler no
  unmount) e sem teste de integraÃ§Ã£o do **App** (o `session-exit` monta o
  `AuthenticatedApp` com spies; o `login.test` monta o `Login` isolado). A
  ligaÃ§Ã£o `app.js â†’ Login(sessionExpired/initialEmail)` Ã© conferida por leitura,
  nÃ£o por teste.
- O aviso de rate limit no topo do `app.js` continua hardcoded em pt-BR
  (prÃ©-existente) e aparece tambÃ©m na tela de login es-419.
- Doc de design (`auth-01d-telas-login.md Â§1.7`) atualizado de forma coerente
  (sem modal; login com aviso/e-mail; nada novo em storage).

## 6. SuÃ­te, gate e mutaÃ§Ãµes (saÃ­da colada)

- `node --test web/staging/*.test.mjs` â†’ **120/120**, 0 falhas.
- `npm test` em `web/staging/app` â†’ **54 node + 224 vitest (20 arquivos)**,
  exit 0.
- `npm run build` â†’ **Gate de bundle: OK**; entry `app-ZSWNMPEN.js`; CSP
  `sha256-441zG27râ€¦` inalterado; **home-app 39.980/40.000 (folga 20 B)**.
- `npm run help:check` â†’ **HELP_OK: 31 pÃ¡ginas, Ã­ndice 3935 bytes gzip**.
- `git diff --check 55baccf..dfca55f` â†’ limpo.
- **MutaÃ§Ãµes (worktree restaurado; `git status` limpo):**

| MutaÃ§Ã£o | Resultado |
|---|---|
| `expire` desligado | `(a)` 401 **falha** |
| remover `expire` do 401 em `authorizedFetch` | `(a)` **falha** |
| `endSession` sem `.catch` na limpeza | `(c)` EoXkf3VN **falha** |
| P3 volta a `REFRESH_INVALID` fixo | teste P3 **falha** (19/1) |
| remover a guarda de idempotÃªncia de `expire` | 2 testes de `expire` **falham** |
| remover `initialEmail` do Login | teste de login **falha** |
| remover a guarda `endingSession` | `(e)` clique duplo **falha** |
| **corridas novas** (descartÃ¡veis, removidas) | 401 tardio de A derruba B (**falha**); preventivo de A falhando derruba B (**falha**) |

## 7. Tenant/seguranÃ§a e escopo

Nenhuma `queryKey`, cache ou `tenant_id` alterado; nenhum token novo em storage
(o e-mail vem do estado; o refresh continua sÃ³ em `sessionStorage`; o teste de
login confere `localStorage` nulo); nenhuma dependÃªncia nova; nenhum arquivo
Go. O `expire` sÃ³ limpa mais cedo o que o Sair jÃ¡ limpa.

## 8. RecomendaÃ§Ã£o e publicaÃ§Ã£o

- **Merge: liberado** (o que os trÃªs cartÃµes pedem estÃ¡ correto e testado).
- **Antes de publicar em hml:** corrigir o **P1** (401 tardio nÃ£o pode encerrar
  uma sessÃ£o diferente da que originou a requisiÃ§Ã£o) com teste; recomendo
  corrigir junto o **P2** (refresh preventivo com falha apÃ³s login B) â€” o mesmo
  guard de epoch resolve os dois; e **decidir a folga de 20 bytes** (subir o
  teto com registro ou enxugar).
- O dÃ©bito do `clientAPI` (401 de mÃ³dulo) fica em cartÃ£o separado.
- A CI do GitHub nÃ£o Ã© gate deste repositÃ³rio (decisÃ£o do Ronaldo, 06/12/2026).
