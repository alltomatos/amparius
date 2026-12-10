# Parecer QA — PR #241 (testes permanentes do 401)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-5542842`, `npm ci`
  — 378 pacotes). Branch `test/clientapi-401-coverage`, commit
  **`55428421d4340d02a151ec18598472bfa83e056b`**, base main `1d7872a`. Cartão
  **ZtQVdjzi**. Data: 09/12/2026. **Não mesclei, não commitei, não alterei o
  repo principal.**
- **Escopo (`git diff --stat 1d7872a..5542842`):** **3 arquivos, +70/−4**, todos
  de teste: `web/staging/app/tests/clientapi-expiry.test.jsx`,
  `web/staging/auth-session.test.mjs`, `web/staging/client-api.test.mjs`.
  Nenhum código de produção mudou.

## Veredito: **APROVADO COM RESSALVAS — merge liberado**

As três frentes estão cobertas por teste permanente e as três mutações caem.
O POST de decisão em Aprovações com 401 é exercitado de ponta a ponta (app real,
token do envio, faixa, sessão limpa); login tem teste de sessão e de hook;
ativação/refresh/logout têm teste de hook. As ressalvas são P3 de cobertura
(ativação/logout no nível de sessão e o login real client-api+session não são
end-to-end) e não bloqueiam.

---

## 1. Suítes locais (números)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **132/132** (0 fail) |
| `npm test` (app) | **62** node (0 fail) + **235** Vitest em 22 arquivos (0 fail) |
| `npm run build` | **Gate OK**: app **29,6/30,0**; home-app 40,4/41,0; ativação 31,9/33,0; ajuda 3,9/6,0; financeiro 87,2/90,0; CSS 9,0/11,0; entry `app-KI3EIT5N.js` |
| `npm run help:check` | **HELP_OK: 31 páginas** |
| CSP | `Select: sha256-441zG27r…kSkUJk=` — igual |

Bate com o relato do Engenheiro (132, 62+235, app 29,6, HELP_OK 31). O entry
`app-KI3EIT5N.js` saiu com `npm ci` (a lição do cartão KmSWbJZL: build com
`node_modules` por junction não reproduz o hash).

## 2. As três mutações (aplicadas e restauradas)

| Mutação | Arquivo | Resultado |
|---|---|---|
| **(a)** sem hook no `request()` (removi `onUnauthorized(used)`) | `web/staging/client-api.js` | **2 falhas/3**: "401 de Aprovacoes volta ao login…" e "POST de decisao em Aprovacoes com 401 expira…" |
| **(b)** hook no `authRequest` (401 de login/ativação/refresh/logout chama `onUnauthorized`) | `web/staging/client-api.js` | **1 falha/59**: "auth 401 (login, ativacao, refresh, logout) nao aciona onUnauthorized" |
| **(c)** sem a comparação de token vigente em `expireIfCurrent` | `web/staging/app/src/session.js` | **1 falha/3**: "401 com token vigente encerra a sessao; resposta tardia de A nao derruba B" |

Baseline antes das mutações: `clientapi-expiry` 3/3 e `client-api` 59/59; worktree
limpo depois de cada `git checkout` (`git status --porcelain` vazio).

## 3. Cobertura do que o cartão pede

- **POST de decisão em Aprovações com 401** — teste novo em
  `clientapi-expiry.test.jsx` renderiza o **App real** (`AppHarness`), loga como
  aprovador (`finance:approve_payment`), clica **Aprovar → Confirmar aprovação**,
  recebe 401 no `POST /decision` e verifica: faixa "Sessão expirada. Entre
  novamente.", `session.isAuthenticated() === false`, `refreshToken` removido do
  sessionStorage e **o POST foi feito com `Authorization: Bearer <token do
  envio>`**. É o caminho de ponta a ponta que faltava (o 401 de GET já existia).
- **login 401 sem expirar** — `auth-session.test.mjs`: `session.login` rejeita
  401, `onSessionExpired` **não** é chamado e `isAuthenticated()` fica false.
- **ativação/refresh/logout 401 sem acionar o hook** — `client-api.test.mjs`:
  `api.login`, `api.completeActivation`, `api.refresh` e `api.logout` recebem 401
  cada e `onUnauthorized` **não** é chamado (`seen` vazio).
- **403 e falha de rede** continuam fora do hook (teste existente "403 e falha de
  rede nao acionam onUnauthorized").
- **token tardio** — o teste existente de `expireIfCurrent` (token de A não
  derruba B; requisição sem token não encerra) segue verde e é o que a mutação
  (c) derruba.

## 4. Lacunas (P3)

- **Ativação/logout no nível de sessão:** o 401 deles está coberto no **hook**
  (`client-api`), mas não há teste de `session.completeActivation` / `session.logout`
  com 401. O código atual não chama `expire` nesses caminhos (inspeção), então o
  risco é baixo; um teste de sessão fecharia. O **refresh** 401 no nível de sessão
  **deve** expirar (é o caminho de `REFRESH_INVALID`), então o hook-only está
  correto para ele.
- **Integração login real:** `auth-session` testa login com `fakeClientAPI` e
  `client-api` testa o hook com o client real; o caminho real
  `bootstrapSession → client-api.login → auth-session.login` com 401 não é
  end-to-end. As peças cobrem; um teste de integração seria mais forte.
- **POST 401 sem painel de erro:** o teste novo verifica a faixa e a sessão, mas
  não afirma a ausência do painel de erro da decisão durante o encerramento; o
  `session-ending.test.jsx` (GET) cobre a ausência do painel no caminho de GET.
- O teste novo depende dos rótulos **"Aprovar"** e **"Confirmar aprovação"**;
  mudança de cópia quebra o teste (não é problema de comportamento).
- O helper `json()` do teste ganhou `text()` e o `installWindowFetch` ganhou
  `approvals`/`decisionStatus`/`user`; sem impacto nos outros testes do arquivo.

## 5. Escopo e integridade

- Diff só nos 3 arquivos de teste; **nenhum** código de produção, componente,
  catálogo, script, backend ou config.
- Nada foi alterado no repo principal; as mutações foram no worktree descartável
  e restauradas. `npm ci` usado para o build/testes (entry `app-KI3EIT5N.js`,
  igual ao publicado).

## 6. O que não foi provado

- Comportamento em navegador/hml (tudo local; o teste usa jsdom e fetch mockado).
- O login 401 real de ponta a ponta (client-api + session) — coberto por peças.

## 7. Liberação

- **Merge:** **liberado** (só teste; nenhuma mudança de produção).
- **hml:** não se aplica a este PR; se o #233/#237 entrarem juntos, vale o
  roteiro daqueles pareceres.
- Não mesclei, não commitei; worktree e temporários removidos.
