# Parecer QA — itens 1–3 do parecer 9e1bc2d (SHjZNXBg, 98185c0)

- **Repo:** `D:\dev\amparius`. Branch `fix/switch-logout-race`, commit
  **`98185c0`** (sobre `9e1bc2d`). Cartão `SHjZNXBg` (Fila #166). Branch
  publicada (`origin` = `98185c0`). Só leitura, sem merge, sem deploy.
- **Escopo (`git show --stat`):** 5 arquivos, +130/−1 —
  `web/staging/auth-session.js` (+6), `auth-session.test.mjs` (+50),
  `app/src/tenant/switch-company.js` (+8/−1), `app/tests/tenant-switch.test.jsx`
  (+40), `web/staging/company-switch.test.mjs` (+26). `git diff --check` limpo.
- Responde aos itens 1, 2 e 3 do parecer
  `docs/qa/web-switch-logout-race-9e1bc2d-parecer.md`.

## Veredito: APROVADO COM RESSALVAS — merge liberado

Os três itens estão fechados, cada um com teste que **falha sem a correção**
(provado por mutação). A ressalva é o resíduo que eu já havia citado no item 2:
`REFRESH_INVALID` (a variante "throw", não "outcome") ainda pode aparecer cru na
tela numa janela mais rara; não bloqueia o merge nem a publicação em hml.

## 1. Item 1 — `refreshInFlight` no logout

- `logout()` agora faz `refreshInFlight = null` logo após `epoch += 1`
  (`auth-session.js:238-244`). O cleanup de cada entrada continua comparando
  `refreshInFlight === entry` antes de zerar (`doRefresh`), então a entrada
  antiga não apaga a nova de B.
- **Teste novo** (`auth-session.test.mjs:452-501`): A logado → `refreshNow()`
  de A preso no gate → `logout()` → `login(B)` → `refreshNow()` de B. Assere
  **2 chamadas** de refresh, a segunda com o token de B (`rb1`), e que o
  resultado de B é aplicado (`tb2`, `currentUser().id === "b@b.test"`); depois
  libera A e confere que a resposta tardia **não** altera B.
- **Mutação:** removendo só `refreshInFlight = null;`, o teste novo **falha**
  (`not ok 16`, 15 pass / 1 fail) — o teste distingue o comportamento.
- **Efeito colateral do logout:** a chamada de rede a `/v1/auth/logout` segue
  acontecendo — o teste de `9e1bc2d` que assere `logoutCalls.length === 1`
  continua verde na suíte. O preventivo não vaza timer: provei em teste
  descartável (removido) com `_preventiveRefresh()` em voo + logout →
  `pending_total 1, active_after_logout 0, token null`; a falha
  `SESSION_CLOSED` retorna antes de `scheduleRefresh`, e `clearSession()` já
  cancelou o timer de A.
- Observação: esse cenário do **preventivo** em voo não está na suíte (o teste
  novo usa `refreshNow` para A). O código é simples e o meu teste descartável
  passou; vale transformá-lo em teste permanente (P3).

## 2. Item 2 — UI crua (`SESSION_CLOSED`)

- `switchCompanyTenant` agora só chama `onRejected` quando
  `outcome.code !== "SESSION_CLOSED"` (`switch-company.js:47-56`); `outcome`
  nulo continua indo para `onRejected` como antes.
- **Testes novos em `tenant-switch.test.jsx`:**
  - `(k)` `SESSION_CLOSED` na troca em voo → `onRejected` vazio, `onSwitched`
    vazio, `client.clear` **não** chamado, resultado `{ok:false,
    code:"SESSION_CLOSED"}`.
  - `(l)` controle negativo: `COMPANY_NOT_ALLOWED` **continua** indo para
    `onRejected` (não silenciou demais).
- **Mutação:** voltando o `onRejected` incondicional, `(k)` **falha** e `(l)`
  **passa** (1 pass / 11 skipped) — exatamente o que se quer.
- **`REFRESH_INVALID` ainda pode piscar?** Sim. O silêncio cobre o **outcome**
  `SESSION_CLOSED`; `REFRESH_INVALID` continua sendo **lançado** por
  `doRefresh` quando um refresh enfileirado acorda sem token depois do logout
  (`getRefreshToken()` nulo). `switchTo` só converte `COMPANY_NOT_ALLOWED` e
  `SESSION_CLOSED` em outcome; os demais erros sobem, e `TenantSwitcher` pinta
  `err.code` cru no `role="alert"` (`TenantSwitcher.jsx:83-91, 113-116`). Com o
  `refreshInFlight` zerado no logout, o caminho do **B** sumiu; sobra o de A
  (troca enfileirada atrás de um refresh que morreu no logout). Correção
  barata: em `doRefresh`, quando não há token e o epoch mudou, lançar
  `SESSION_CLOSED` em vez de `REFRESH_INVALID` — aí o silêncio já cobre; ou
  silenciar `REFRESH_INVALID` no mesmo ponto. P3, não bloqueia.

## 3. Item 3 — branch `switchTo`/`SESSION_CLOSED` com teste

- Teste novo em `company-switch.test.mjs:190-215`: `session.switchCompany`
  rejeita `SESSION_CLOSED` → `switchTo` devolve `{ok:false,
  code:"SESSION_CLOSED"}`, `onBlocked`/`onSwitched` **nunca** chamados.
- **Mutação:** removendo o branch do `switchTo`, o teste novo **falha**
  (`not ok 1`, 0 pass / 1 fail) — o branch agora está coberto.
- **Encoding (o ponto de atenção do engenheiro):** confirmado que é **só
  adição** e que nenhum byte foi reescrito:
  - `git diff --numstat 9e1bc2d..98185c0` → `26 0` no arquivo (26 inserções,
    **0 remoções**);
  - os bytes do arquivo novo **começam exatamente com** os do antigo
    (`new_startswith_old True`; 7.404 → 8.506 bytes; 1.102 bytes anexados);
  - o bloco anexado é **100% ASCII** (`appended_ascii True`);
  - o arquivo continua **não-UTF8** (mistura de UTF-8 e ANSI) antes e depois —
    o append em ASCII não mudou o encoding.
  - Único detalhe cosmético: o arquivo novo **não termina com newline** (o
    antigo terminava). Não quebra nada; vale repor no próximo toque (P3).

## 4. Suíte completa e gate (saída colada)

- `node --test web/staging/*.test.mjs` → **116/116**, 0 falhas.
- `npm test` em `web/staging/app` → **52 node + 219 vitest (19 arquivos)**,
  exit 0 (217 + os 2 testes novos de `tenant-switch`).
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app **39.8/40.0 (folga 0,2)**`, `ativacao 31.6/33.0`,
  `financeiro 86.9/90.0`, CSS 8.9/11.0; entry `app-G7OSKWUC.js`; CSP
  `sha256-441zG27r…` inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3936 bytes gzip**.
- `git diff --check 9e1bc2d..98185c0` → limpo.

## 5. Resposta ao NEEDS INPUT (V63XI50g / EoXkf3VN)

Recebido: **V63XI50g (#165)** é o "encerrarSessaoLocal() único para Sair e
expiração/401" e **EoXkf3VN (#164)** é o "reset() antes de
resetTenantSession()". Confirmo que **nenhum dos dois é deste commit** e que
não bloqueiam o merge:

- O `epoch++` que eu sugeri para a expiração pertence ao **V63XI50g**, junto com
  a tela de sessão expirada e a limpeza de cache. Hoje a expiração
  (`REFRESH_INVALID`/`REUSE`) limpa sem avançar o epoch; é seguro por construção
  (não há refresh bem-sucedido em voo para reaplicar), mas deve entrar no
  `encerrarSessaoLocal()` para não ficar frágil.
- O `EoXkf3VN` é a ordem `reset()` × `resetTenantSession()` que apontei no
  parecer do `1b426dc`; também fora daqui.
- Os dois cartões não têm issue/PR/comentário; sugiro que a fila os trate com o
  mesmo cuidado de teste de caminho de falha.

## 6. Lacunas e ressalvas (não bloqueantes)

| # | Item | Critério de aceite | Prioridade |
|---|---|---|---|
| 1 | `REFRESH_INVALID` ainda pode ser renderizado cru no `TenantSwitcher` na janela de logout (throw, não outcome) | `doRefresh` lança `SESSION_CLOSED` quando o epoch mudou e o token sumiu (ou silenciar `REFRESH_INVALID` no mesmo ponto); teste de UI/rejeição | P3 |
| 2 | Preventivo em voo + logout sem teste permanente | teste com `_preventiveRefresh` + `scheduler` provando `active_after_logout === 0` | P3 |
| 3 | `company-switch.test.mjs` sem newline final | arquivo termina com `\n` | P3 (cosmético) |
| 4 | Nada provado em hml | Testador: Sair com troca em voo, sem código cru; B logo após A | P2 (reteste) |

## 7. Publicação

**Merge liberado.** É mudança só de client web (sem API, Caddy ou migração); o
gate local está verde e as ressalvas são follow-up. Pode publicar em hml via
CI/CD; o Testador deve cobrir a corrida real e a ausência de código cru na tela.
A CI do GitHub não é gate deste repositório (decisão do Ronaldo, 06/12/2026).
