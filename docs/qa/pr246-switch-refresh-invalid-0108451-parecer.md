# Parecer QA — PR #246 (troca de empresa com REFRESH_INVALID encerra a sessão)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-0108451`, `npm ci`
  — 378 pacotes). Branch `fix/switch-refresh-invalid`, commit
  **`010845191aeb136a7be7df43c9b9ad210a1e0b30`**, base main `0e781de`. Cartão
  **hPHaplP7**. Data: 09/12/2026. **Não mesclei, não commitei, não alterei o
  repo principal.**
- **Escopo (`git diff --name-status 0e781de..0108451`):** 3 arquivos —
  `web/staging/auth-session.js` (**produção**) e os testes
  `web/staging/auth-session.test.mjs` e
  `web/staging/app/tests/clientapi-expiry.test.jsx`. **Sem** mudança de
  contrato, catálogo, CSP, dependência ou `budgets.json`.

## Veredito: **APROVADO COM RESSALVAS — merge e publicação em hml liberados**

A mudança é pequena e correta: a troca de empresa que recebe
`REFRESH_INVALID`/`REFRESH_REUSE_DETECTED` encerra a sessão pelo mesmo `expire()`
da renovação preventiva, com guarda de epoch para não derrubar B, e rejeita com
`SESSION_CLOSED` — que a UI do app já silencia. As três mutações caem; os demais
erros continuam sem deslogar. As ressalvas são P3 (clássico legado, testes do
switch com OFFLINE/5xx/TENANT, es-419 no caminho da troca e o no-panel).

---

## 1. O que o commit faz (`auth-session.js`)

```js
function switchCompany(companyId) {
  ...
  const startEpoch = epoch;
  return doRefresh(target).catch((err) => {
    if (!err || (err.code !== "REFRESH_INVALID" && err.code !== "REFRESH_REUSE_DETECTED")) throw err;
    if (epoch !== startEpoch) {            // recusa tardia de A depois de B
      const stale = new Error("Sessao encerrada antes da troca de empresa.");
      stale.code = "SESSION_CLOSED";
      throw stale;
    }
    expire(err.code);                       // mesmo expire da preventiva
    const closed = new Error("Sessao encerrada na troca de empresa.");
    closed.code = "SESSION_CLOSED";
    throw closed;
  });
}
```

- `REFRESH_INVALID`/`REFRESH_REUSE_DETECTED` = refresh revogado/rotacionado:
  `expire()` (epoch++, limpa tokens/usuário, notifica uma vez) e
  `SESSION_CLOSED`.
- A guarda de epoch é necessária porque o `.then` de sucesso do `doRefresh` já
  conferia o epoch, mas a **rejeição** do `api.refresh` (REFRESH_INVALID) não
  passava por essa conferência; sem ela, a recusa tardia de A chamaria `expire`
  na sessão de B.
- Demais erros (`COMPANY_NOT_ALLOWED`, `TENANT_MISMATCH`, `OFFLINE`, 5xx)
  são repassados sem `expire`.
- `company-switch.js` devolve `{ok:false}` para `SESSION_CLOSED` sem
  `onBlocked`; `switchCompanyTenant` não chama `onRejected`; a UI do app não
  pinta código.

## 2. Suítes (saídas)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **136/136**, 0 fail |
| `npm test` (app) | **62** node (0 fail) + **240** Vitest em 23 arquivos (0 fail) |
| `npm run build` | **Gate OK**: app **29,6/30,0**; home-app **40,4/41,0**; ativação 31,9; ajuda 3,9; financeiro 87,2; CSS 9,0; **entry `app-V7AMC2JW.js`** (o `auth-session.js` é clássico, fora do bundle) |
| `npm run help:check` | **HELP_OK: 31 páginas, índice 3927 bytes gzip** |
| CSP | `Select: sha256-441zG27r…kSkUJk=` — igual |

Bate com o relato (136; 62+240; gate OK; HELP_OK 31). `git diff --check` limpo.

## 3. As três mutações (baseline → mutação → restauração)

| # | Mutação | Resultado |
|---|---|---|
| **(a)** sem `expire` na troca | node `auth-session` **33/33 → 31/33**: falham REFRESH_INVALID e REFRESH_REUSE_DETECTED; UI `clientapi-expiry` **5/5 → 1 falha**: "troca de empresa com REFRESH_INVALID encerra a sessao e volta ao login" |
| **(b)** sem a guarda de epoch | node **32/33**: falha "recusa REFRESH_INVALID de A depois do login de B nao derruba B" |
| **(c)** expirar em qualquer erro (sem o filtro de código) | node **32/33**: falha "switchCompany com COMPANY_NOT_ALLOWED mantém a sessão intacta" |

Restaurado a cada passo (`git status --porcelain` vazio).

## 4. As verificações pedidas

- **REFRESH_INVALID tardio de A não derruba B:** coberto pelo teste (b) — o
  refresh de A preso no gate, `logout`/`login B`, libera; a troca rejeita
  `SESSION_CLOSED`, `refreshCalls` só `["ra"]`, B com `tb`/`rb`/`cb`, `reasons []`.
- **Senha errada/login não expira:** o login continua em `authRequest` (fora do
  hook de 401); os testes de login 401 do #241/#244 seguem verdes nos 136/240.
- **Sem dupla notificação:** o teste da troca assere `reasons === [code]` (uma
  notificação); o `switchCompanyTenant` não chama `onRejected`; a UI mostra uma
  faixa.
- **Mensagem em pt-BR e es-419:** o novo teste de UI assere a faixa em **pt-BR**;
  o **es-419** usa o mesmo `onSessionExpired`/`sessionExpiredText` do #233 e é
  coberto pelo teste de idioma do `login.test.jsx` (verde na suíte). Um teste
  dedicado de **troca + es-419** não existe (P3).
- **Caminho preventivo:** intocado — os testes de REFRESH_INVALID/REUSE e de
  falha de rede da preventiva seguem verdes.
- **Logout:** intocado; a guarda de epoch usa o epoch avançado pelo `logout`; o
  teste de A/B cobre.
- **COMPANY_NOT_ALLOWED:** o teste real de `switchCompany` (tokens/usuário
  intactos) segue verde; a mutação (c) o derruba. `TENANT_MISMATCH`, `OFFLINE` e
  5xx não têm teste **no switch real** (só nos fakes da UI/`company-switch`); o
  código os repassa sem `expire` (P3 de cobertura).

## 5. P3 (não bloqueiam)

- **`company-switch-ui.js` clássico (cartão 2h8TaqrC):** o `switchTo` devolve
  `SESSION_CLOSED` sem `onBlocked`, mas o `handleSwitch` clássico faz
  `showAlert(catalog.errorMessage("SESSION_CLOSED"))` → **chave técnico**
  (`errors.AUTH.SESSION_CLOSED`). O app (`TenantSwitcher`/`switchCompanyTenant`)
  é silencioso. O `company-switch-ui.js` pertence à home **antiga**, aposentada
  (o `prepare-preview.sh` não copia o `index.html` clássico); se ainda for
  servido no rollback, o usuário veria a chave. Tratar no 2h8TaqrC.
- **Switch real com `OFFLINE`/5xx/`TENANT_MISMATCH`** não tem teste direto no
  `auth-session`; o código não expira (filtro só REFRESH/REUSE). Vale um teste
  de cada no nível da sessão (a UI já cobre o COMPANY_NOT_ALLOWED e o
  TENANT_MISMATCH via fakes).
- **es-419 no caminho da troca** não é end-to-end; a faixa es depende do mesmo
  `sessionExpiredText` (coberto pelo `login.test.jsx`).
- **No-panel do switch:** a troca é chamada no nível da sessão (não é um fetch
  de módulo); o `ending` do `AuthenticatedApp` cobre a transição, mas o teste
  novo não assere a ausência do painel (só a faixa/tokens). Baixo.
- O `expire(err.code)` propaga o motivo; a UI não mostra o motivo (a faixa é
  única), o que está correto (anti-enumeração).

## 6. O que não foi provado

- Navegador/hml (tudo local, jsdom + fetch mockado).
- O clássico `company-switch-ui.js` com `SESSION_CLOSED` (chave crua).
- O switch com `OFFLINE`/5xx/`TENANT_MISMATCH` no nível real (só fakes/UI).
- A troca + es-419 end-to-end.

## 7. Cenários para o Testador em hml

1. **Troca com REFRESH_INVALID/REUSE:** usuário com 2 empresas; revogar/rotacionar
   o refresh (backend controlado) e trocar → faixa "Sessão expirada. Entre
   novamente.", tokens limpos, volta ao login; **sem código cru**; repetir com
   a UI em **es-419** → "Su sesión expiró. Inicie sesión de nuevo.".
2. **Recusa tardia de A depois de B:** throttle no `/v1/auth/refresh`; trocar em
   A com refresh atrasado; Sair e login B antes da resposta → B mantém empresa e
   sessão, sem faixa/código.
3. **COMPANY_NOT_ALLOWED:** trocar para empresa sem acesso → mensagem amigável,
   empresa anterior ativa, **sem logout**.
4. **OFFLINE/5xx:** derrubar a rede ou forçar 5xx na troca → erro, **sem
   logout**; empresa anterior.
5. **Senha errada/login:** só "E-mail ou senha incorretos.", sem expiração.
6. **Preventiva e Sair:** REFRESH_INVALID na renovação preventiva ainda expira
   uma vez; Sair normal limpa e volta ao login.
7. **Clássico (2h8TaqrC):** se a página legada for usada, confirmar se mostra
   `errors.AUTH.SESSION_CLOSED` e decidir se corrige/remove.

## 8. Liberação

- **Merge:** **liberado** (mudança pequena, testada; sem contrato/CSP/bundle).
- **Publicação em hml:** **liberada** com os cenários acima; o `auth-session.js`
  é clássico e precisa ser publicado pelo passo de clássicos (verify de 7
  servidos), como nas publicações anteriores.
- Não mesclei, não commitei; worktree e temporários removidos.
