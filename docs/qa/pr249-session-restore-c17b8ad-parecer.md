# Parecer QA — PR #249 (restauração da sessão no reload do SPA)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-c17b8ad`, `npm ci`
  — 378 pacotes). Branch `fix/session-restore-boot`, commit
  **`c17b8ad6946dbbfa5b5ad5569d6ab3273b4355ea`**, base main `cc9ca0d`. Cartão
  **Qr8O3EIX**. Data: 10/12/2026. **Não mesclei, não commitei, não alterei o
  repo principal.**
- **Escopo (`git diff --name-status cc9ca0d..c17b8ad`):** 4 arquivos —
  `web/staging/app/src/app.js` (produção), `web/staging/app/src/session-restore.js`
  (novo, produção) e os testes `app-boot-restore.test.jsx` e
  `session-restore.test.jsx` (novos). Sem contrato, catálogo, CSP, dependência
  ou `budgets.json`.

## Veredito: **APROVADO COM RESSALVAS — merge e publicação em hml liberados**

O boot restaura a sessão de forma silenciosa e não pisca o login; a ativação
não dispara refresh; o 401 do boot gera **uma** expiração e **uma** faixa; o
offline cai no login **sem** limpar o token. As suítes e o gate passam. As
ressalvas são de risco/UX e de cobertura, não de correção: o
`REFRESH_REUSE_DETECTED` no F5 durante um refresh e com abas duplicadas, o
idioma da faixa no boot (browser, não a preferência) e a folga de **0,1 KB** do
fluxo `app`. O **M6** que reproduzi (expire duplo) não derruba os testes porque
o `expire` é idempotente.

---

## 1. O que o commit faz

- `session-restore.js` (novo): `restoreSession(session)` decide
  `authenticated`/`anonymous`/`expired`/`offline` no boot:
  - sem `refreshToken` → `anonymous` (sem rede);
  - já autenticado → `authenticated` (sem refresh extra);
  - `refreshNow()` em silêncio; `REFRESH_INVALID`/`REUSE` → `expire(code)` e
    `expired`; `OFFLINE`/5xx → `offline` **sem** limpar o token; `SESSION_CLOSED`
    → `anonymous`; guarda de geração (token de acesso mudou durante a espera)
    → `anonymous`.
- `app.js`: estado `boot` (`restoring` → skeleton `aria-busy`; nunca o login
  enquanto restaura); o efeito pula a restauração em `#/ativar-conta`;
  `expired` repete a navegação do `onSessionExpired` (guarda o destino em
  memória via `expiryNavigation`, marca a expiração e manda o hash para `#/`).

Contra o desenho `auth-01d` (§3.2 linha 343/344: access token só em memória,
refresh token em `sessionStorage`, "exige silent refresh ao abrir"; §3.3 linhas
364–377: guarda antes da API de negócio, login com a rota em memória, retorno
após o login): **confere**. O `offline` (login sem limpar o token) não está
escrito no §3.2/§3.3; é uma extensão razoável, que vale registrar no design.

## 2. Suítes (saídas)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **136/136**, 0 fail |
| `npm test` (app) | **62** node (0 fail) + **251** Vitest em **25** arquivos (0 fail) |
| `npm run build` | **Gate OK**: app **29,9/30,0 (folga 0,1 KB)**; home-app **40,7/41,0 (0,3)**; ativação **32,2/33,0 (0,8)**; ajuda 3,9/6,0; financeiro 87,2/90,0; CSS 9,0/11,0; **entry `app-K7QVIXGU.js`** |
| `npm run help:check` | **HELP_OK: 31 páginas, índice 3927 bytes gzip** |
| CSP | `Select: sha256-441zG27r…kSkUJk=` — igual |

`git diff --check` limpo. O relato do Frontend bate (136; 251; app 29,9/0,1;
HELP_OK 31).

## 3. Mutações (baseline → mutação → restauração)

Não recebi a definição literal de M1–M10; reproduzi seis mutações equivalentes
às propriedades.

| # | Mutação | Resultado |
|---|---|---|
| **M1** sem o skeleton de `restoring` | `app-boot` **4/4 → 2 falhas**: T5 (login pisca) e T5b |
| **M3** restaurar também em `#/ativar-conta` | **1 falha**: T6 (refresh na ativação) |
| **M4** sem `setSessionExpired(true)` no boot expirado | **1 falha**: T5b (sem faixa) |
| **M6** `expire` duplo no `expired` | **7/7 — NÃO pegou**: o 2º `expire` é no-op (guarda `if (!accessToken && !refreshToken) return false`); a faixa/razão continua uma. O "sem expiração dupla" é garantido pelo `expire`, não pelo teste |
| **M7** offline limpando o token | `session-restore` **6/7** (T4b) e `app-boot` **3/4** (T5c) |
| **M9** `expired` sem resetar o hash | `app-boot` **3/4** (T5b: `location.hash` não vira `#/`) |

Restaurado a cada passo (`git status --porcelain` vazio).

## 4. O que foi confirmado

- **Login não pisca:** T5 — durante o refresh em voo, `.cw-skeleton` presente e
  `E-mail` ausente; depois, o app. M1 derruba. ✅
- **Ativação não dispara refresh:** T6 — `#/ativar-conta?token=abc` com
  refreshToken no storage; `refreshCalls` 0. M3 derruba. ✅
- **401 do boot sem expiração dupla:** T4 (`reasons === [code]`) e T5b (uma
  faixa, token limpo, hash `#/`, sem código cru). O `expire` é idempotente;
  uma chamada redundante não duplica a faixa (M6). ✅ (a propriedade é do
  `expire`, não do teste — P3).
- **Offline:** T4b/T5c — token permanece; o login aparece sem faixa; M7
  derruba se limpar. ✅
- **Restauração em voo × B:** T7 — logout/login B durante o refresh; A vira
  `anonymous` (geração mudou), B fica com `tb`/`rb`, sem notificação. ✅
- **Design:** o silent refresh ao abrir e a guarda de rota do §3.2/§3.3 estão
  implementados; o `#/ativar-conta` é público e pula a restauração.

## 5. P1 / P2 / P3

- **P1:** nenhum. Não achei caminho que quebre sessão, exponha token ou
  duplique expiração.
- **P2 — `REFRESH_REUSE_DETECTED` no F5 durante um refresh / abas duplicadas:**
  o refresh token rotaciona; se o F5 abortar a requisição depois de o servidor
  ter rotacionado (resposta perdida), o storage fica com o token antigo e o
  próximo boot usa o antigo → `REFRESH_REUSE_DETECTED` → "Sessão expirada" e
  login (a proteção de reuso é intencional, mas o custo é deslogar um reload
  legítimo). Abas duplicadas copiam o `sessionStorage`; as duas renovando
  divergem e uma cai no reuso. O boot com restauração aumenta a frequência de
  refresh. Decidir/documentar (coordenação entre abas via `BroadcastChannel`,
  carência no servidor, ou aceitar e orientar o re-login). **Risco de produto,
  não defeito de código.**
- **P2/P3 — idioma da faixa no boot:** a restauração acontece antes de o shell
  carregar a `ui-preference`; `sessionLocale` é `null` e o `AnonymousLogin` usa
  `navigator.language`. Usuário com preferência **es-419** e browser pt-BR vê a
  faixa em **pt-BR** no boot. O mecanismo (`sessionExpiredText`) suporta os
  dois; falta propagar a preferência (ou aceitar o browser no boot).
- **P2/P3 — folga do bundle:** `app` 29,9/30,0 = **100 B**; `home-app`
  40,7/41,0 = 300 B; `ativacao` 32,2/33,0 = 800 B. O gate está verde, mas o
  próximo acréscimo no entry/app pode estourar. Planejar (podar ou revisar o
  teto) antes do próximo PR que toque `app.js`/login.
- **P3 — teste não pega `expire` redundante:** M6 passa; a proteção é a guarda
  do `expire`. Um teste que assere "uma notificação" não distingue uma chamada
  redundante no-op (que é inofensiva). Documentar que a garantia é do
  `auth-session.expire`.
- **P3 — offline cai no login:** um 5xx/rede transitório na restauração mostra
  o login (com o token guardado) em vez de uma tela de "tentar de novo"; o
  usuário reentra ou dá F5 e a sessão volta. UX aceitável; vale o aviso.
- **P3 — geração `anonymous`:** se um login/logout acontecer **durante** a
  restauração, o resultado é `anonymous` (o shell não está montado, então não
  há UI para logar; é borda).
- **P3 — retorno ao deep link no boot expirado:** o `expiryNavigation` guarda o
  destino (mesma navegação do `onSessionExpired`), mas o teste T5b não verifica
  o pós-login; a cobertura do `login-redirect` já cobre a função.

## 6. O que não foi provado

- Navegador/hml: o F5 real, o F5 durante o refresh, as abas duplicadas, o
  idioma da faixa com a preferência ≠ browser.
- O retorno ao deep link depois da faixa de boot expirado, end-to-end.
- A restauração com latência real e o comportamento do navegador ao abortar o
  fetch no unload.

## 7. Cenários para o Testador em hml

1. **F5 normal:** logar, F5 → skeleton (sem login) e volta ao app; 1 refresh; a
   rota preservada.
2. **F5 com refresh revogado:** revogar o refresh no backend; F5 → faixa
   "Sessão expirada. Entre novamente.", tokens limpos, URL `#/`, sem código
   cru; repetir com a UI em **es-419** (a faixa deve sair em espanhol; se sair
   em pt, registrar o P2 do idioma do boot).
3. **F5 offline:** bloquear a rede; F5 → login sem faixa, refreshToken
   preservado; religar e F5 → app.
4. **Ativação:** `#/ativar-conta?token=…` com refreshToken → nenhum refresh; a
   tela de ativação.
5. **Deep link + expirado:** abrir um módulo com refresh revogado; F5 → faixa;
   após o login, voltar ao módulo.
6. **F5 durante um refresh:** throttle no `/v1/auth/refresh`; F5 no meio →
   observar se cai na faixa por `REFRESH_REUSE_DETECTED` (P2).
7. **Abas duplicadas:** duplicar a aba e recarregar as duas → observar o reuso
   e o logout de uma (P2).
8. **Login piscando:** observar se o formulário de login aparece antes do
   skeleton/app (não deve).
9. **Bundle:** o `app` em 29,9/30,0 — o próximo PR de app precisa de folga.

## 8. Liberação

- **Merge:** **liberado** (correção testada; sem contrato/CSP/dependência).
- **Publicação em hml:** **liberada** com os cenários acima; o `app.js`/
  `session-restore.js` entram no bundle do app (entry `app-K7QVIXGU.js`).
- **Follow-up sugerido:** documentar no `auth-01d` o boot restore/`offline` e a
  decisão sobre F5/two-tab; decidir o idioma da faixa no boot; planejar o teto
  do `app` (0,1 KB).
- Não mesclei, não commitei; worktree e temporários removidos.
