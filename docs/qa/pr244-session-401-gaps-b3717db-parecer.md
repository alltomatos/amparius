# Parecer QA — PR #244 (testes permanentes do 401 de sessão, lacunas P3)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-b3717db`, `npm ci`
  — 378 pacotes). Branch `test/session-401-gaps`, commit
  **`b3717db17bce3da958c19d20531687e33e8beece`**, base main `3379c08`. Cartão
  **QdTWQA2E**. Data: 09/12/2026. **Não mesclei, não commitei, não alterei o
  repo principal.**
- **Escopo (`git diff --stat 3379c08..b3717db`):** **4 arquivos, +198/−8**, só
  testes: `web/staging/app/tests/app-session-401.test.jsx` (novo),
  `clientapi-expiry.test.jsx`, `session-ending.test.jsx` e
  `web/staging/auth-session.test.mjs`. **Nenhum código de produção**:
  `git diff 1d7872a..b3717db -- web/staging/app/src` está **vazio**.

## Veredito: **APROVADO COM RESSALVAS — merge liberado**

As quatro mutações caem; as lacunas P3 do #241/#227 estão fechadas (com notas de
profundidade); a suíte e o gate batem. O hash novo do entry
(`app-V7AMC2JW.js`) é explicado **só pelos docs**: o app source não mudou e o
`HELP_CATALOG_HASH` veio do userguide do #243.

---

## 1. Suítes (saídas)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **133/133**, 0 fail |
| `npm test` (app) | **62** node (0 fail) + **239** Vitest em **23** arquivos (0 fail) |
| `npm run build` | **Gate OK**: app **29,6/30,0**; home-app **40,4/41,0**; ativação 31,9/33,0; ajuda 3,9/6,0; financeiro 87,2/90,0; CSS 9,0/11,0; **entry `app-V7AMC2JW.js` / `app-b276f4471d1d.css`** |
| `npm run help:check` | **HELP_OK: 31 páginas, índice 3927 bytes gzip**, desktop validado |
| CSP | `Select: sha256-441zG27r…kSkUJk=` — igual |

Bate com o relato (133; 62+239; gate OK; HELP_OK 31). `git diff --check` limpo.

## 2. As quatro mutações (baseline → mutação → restauração)

| # | Mutação | Alvo | Resultado |
|---|---|---|---|
| **(a)** sem a comparação de token em `expireIfCurrent` | `app-session-401.test.jsx` | baseline **2/2** → **2 falhas/2**: "dois 401 … encerram uma vez…" e "401 tardio … não derruba B" |
| **(b)** auth 401 ligado ao expire (hook no `authRequest`) | `client-api.test.mjs` | baseline **59/59** → **1 falha**: "auth 401 (login, ativacao, refresh, logout) nao aciona onUnauthorized" |
| **(c)** ativação notificando expiração | `auth-session.test.mjs` | baseline **30/30** → **1 falha**: "401 de ativacao e de logout nao aciona onSessionExpired" |
| **(d)** sem `if (ending) return null` | `session-ending.test.jsx` | baseline **2/2** → **2 falhas**: o teste de GET e o "POST de decisao com 401 nao mostra o painel" |

Depois de cada uma, `git checkout` e `git status --porcelain` vazio. As quatro
são pegas.

## 3. Lacunas P3 do #241/#227 — o que fechou

- **Login real (client-api + session) 401 não expira** → novo teste em
  `clientapi-expiry` com `bootstrapSession` real: `session.login` rejeita 401,
  `onSessionExpired` não é chamado, `isAuthenticated` false, refreshToken nulo.
  **Fechado.**
- **Ativação/logout 401 no nível de sessão** → novo teste em
  `auth-session.test.mjs`: `completeActivation` 401 e `logout` 401 não chamam
  `onSessionExpired`. O **logout** (com sessão) é a metade forte; a **ativação**
  é chamada **sem sessão**, então um `expire` ali seria no-op — o teste pega
  uma notificação **direta**, não uma via `expire` (ver P3).
- **POST 401 sem painel durante o encerramento** → novo teste em
  `session-ending.test.jsx` (Harness), com a decisão e o `resetTenantSession`
  adiado: nenhum painel de erro e nenhuma faixa antes do login; 300 ms depois,
  a faixa. **Fechado.**
- **Ação localizada por `region`, sem rótulos** → o POST em
  `clientapi-expiry` e em `session-ending` agora usa
  `getByRole("region", { name: "Aprovações financeiras" })`, o primeiro botão da
  seção e `button[type="submit"]` do diálogo. **Fechado.**
- **Harness não renderizava o `src/app.js` real (#227)** → o novo
  `app-session-401.test.jsx` importa `src/app.js`, usa os clássicos reais e o
  `bootstrapSession`; cobre **401 duplicado** (um expire, um aviso, tokens
  limpos) e **401 tardio** (token de A não derruba B). **Fechado para
  duplicado/tardio**; o POST no-panel continua no Harness (ver P3).

## 4. O entry `app-V7AMC2JW.js` — explicado pelos docs

- `git diff 1d7872a..b3717db -- web/staging/app/src` = **vazio**: nenhuma
  mudança de app desde o #241.
- O **userguide** mudou (#243): `docs/userguide/client-web-navegacao-modulos.md`
  (+26/−2) e `index-version.txt` 16→17. O `build.mjs` calcula
  `HELP_CATALOG_HASH` do catálogo de ajuda e o injeta no bundle (`define`).
- No #241 (base `1d7872a`) o build deu **`app-KI3EIT5N.js`**; agora, com o
  catálogo do #243, dá **`app-V7AMC2JW.js`** — mesmo app source, mesmo CSS
  (`app-b276f4471d1d.css`), só o hash de ajuda mudou. **É explicado só pelos
  docs**, não pelo PR de teste.
- `HELP_OK: 31 páginas, índice 3927 bytes` (o #243 no head dava 3925; o merge
  `3379c08` ficou com 3927 — 2 bytes de diferença no conteúdo merged; o
  `help:check` passa).

## 5. P3 (não bloqueiam)

- **Teste de 401 duplicado conta chamadas a `expire`**, não só expirações
  efetivas: na mutação (a), o segundo 401 chama `expire` (que o original
  no-opa, sem tokens), o `results` vira `[true, false]` e o teste cai — embora o
  comportamento do usuário (uma faixa, token limpo) continue correto. O teste
  **tardio** é o guarda real da comparação de token; o duplicado poderia
  assertar `results.filter(Boolean) === 1` e continuar pegando o duplicado
  real.
- **Ativação sem sessão:** o teste de ativação 401 roda antes do login; um
  `expire` ali é no-op. O teste pega notificação **direta**; a variante
  `expire`-based é segura por construção. A metade **logout** (com sessão) é a
  que exercita o caminho de verdade.
- **POST no-panel ainda no Harness:** o `app.js` real é renderizado no
  `app-session-401` (duplicado/tardio), mas o POST com no-panel está no
  `session-ending` (Harness). Um teste de POST no `app.js` real fecharia o
  #227 P3 por completo.
- **Chunk lazy pré-carregado:** o `boot` do `app-session-401` importa
  `AuthenticatedApp.jsx` antes do `app.js` para o Suspense resolver de forma
  determinística; o app.js real é renderizado, mas o caminho **frio** de
  lazy/Suspense não é exercitado (o próprio Engenheiro marcou como não provado).
- **`setTimeout(200)`/`300` fixos** nos harnesses; passaram, mas podem ficar
  instáveis em máquina lenta.

## 6. O que não foi provado

- Navegador/hml (tudo local, jsdom + fetch mockado).
- O POST no `app.js` real e o caminho frio de lazy/Suspense.
- O comportamento com a rede real e o refresh atrasado de verdade (o gate local
  usa mocks).

## 7. Liberação

- **Merge:** **liberado** (só teste; nenhuma produção mudou).
- **hml:** não se aplica a este PR; se os PRs de web entrarem juntos, vale o
  roteiro daqueles pareceres.
- Não mesclei, não commitei; worktree e temporários removidos.
