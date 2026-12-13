# Parecer — follow-up da sessão entre abas: aba digitada e aviso de saída (S3hQIh2c, `7e4094d`)

- **Data:** 2026-12-13
- **Commit revisado:** `7e4094d` (`fix(auth): restaura a sessão em novas abas e avisa sobre saída`), local em `main` sobre `a981785` (docs do runbook), sem push (`main` 1 à frente de `origin/main`).
- **Escopo do commit:** 7 arquivos — `web/staging/auth-session.js` (18.896 → 22.589 B, +3.693), `app/src/app.js`, `app/src/Login.jsx`, `app/src/session-restore.js` (removido, lógica movida para o clássico), `app/tests/app-boot-restore.test.jsx`, `app/tests/auth-session-peer.test.jsx`, `app/tests/session-restore.test.jsx`. **Sem Go, sem migração, sem Caddy, sem CSP, sem OIDC/MFA, sem PII.**
- **Árvore:** rastreados limpos antes e depois da revisão (14 `??` antigos de `docs/qa` + os prints de `s3hqih2c-6DLAOP4R`). Este parecer não foi commitado.
- **Ambiente de prova:** árvore local `D:\dev\amparius`, Node 22.22.3, npm 10.9.8, Vitest 5.1.2/jsdom. Gate por testes locais (decisão de 06/12/2026), sem CI do GitHub.

## Veredito

**MERGE LIBERADO.** **Publicação SÓ WEB LIBERADA** — `7e4094d` não toca a API, então não há build de imagem nem migração a publicar.

Duas condições **operacionais**, não de código:

1. **Clássicos antes do corte.** O entry novo (`app/src/app.js`) passou a chamar `window.AmpariusAuthSession.restoreSession(...)` sem fallback. O `auth-session.js` que o SPA consome é o **clássico servido pela origem** (`/auth-session.js`, raiz do preview), não o bundle. Publicar o entry novo contra o clássico velho deixa a tela **em branco** (TypeError no efeito de boot, sem error boundary). O runbook já manda `web-classicos.sh publish` antes do `web-cutover.sh`, e o cutover confere `CLASSICOS OK <commit>` (§7.16) — mantenha a ordem e confira as 11 conferências de disco/7 de hash servido, incluindo a **cópia da raiz**.
2. **Rollback dos dois lados.** Reverter só o `app/` (cutover) com clássico novo, ou só o clássico com entry novo, produz o mesmo estado quebrado. Rollback completo = `web-cutover.sh rollback` **+** `web-classicos.sh rollback <commit>`, como já registrado em §7.15/§7.16.

## 1) Handshake — verificado por conta própria

Harness descartável (fora do repositório, em `%TEMP%`), com o módulo **real** `web/staging/auth-session.js`, relógio virtual e até 4 "abas" no mesmo canal simulado. **12/12 PASS:**

```text
PASS T1 um pedido por carga (2 chamadas de restoreSession -> 1 session-request, 0 repetição após 3 s)
PASS T2 timeout 300 ms (299 ms -> pendente; 300 ms -> "anonymous")
PASS T3 adota a empresa do par (empresa-b após switchCompany no par; refresh da aba nova = 0)
PASS T4 resposta atrasada ignorada (resposta em t>300 ms não aplica token nem storage)
PASS T5 resposta vencida recusada (expiresAt <= now não aplica)
PASS T6 pedido sem empresa (payload = {type, requestId}; nada de companyId)
PASS T7 aviso de logout no par (pt-BR e es-419; some no login seguinte)
PASS T8 marcador sem credencial (localStorage só logout:<hex>; sem access-/refresh-)
PASS T9 fallback sem canal (sem BroadcastChannel -> "anonymous" imediato)
PASS T10 par com access vencido e refresh offline não responde -> aba nova vai ao login
PASS T11 texto do aviso sem detalhe técnico (sem REFRESH/token/expire/409)
PASS T12 logout encerra pedido pendente (resolve "anonymous", não repete o pedido)
```

Leitura que sustenta os testes:

- `restoreFromPeer()` posta **um** `session-request` e memoiza a promise (`peerRequest ??=`) — não há como pedir de novo na mesma carga (§T1/T12).
- A janela é `scheduleTimeout(..., 300)` e `finish()` limpa o timer e zera `acceptPeer`, então uma resposta que chegue depois é descartada (§T4/T5).
- A adoção exige `requestId` do pedido pendente, ausência de refresh token local e `expiresAt > now()`; a **empresa vem do `user` do par**, e o pedido não carrega empresa (§T3/T5/T6).
- `endLocalSession()` encerra um pedido pendente — logout no meio da janela não deixa a aba esperando (§T12).
- Sem canal (navegador que bloqueia `BroadcastChannel`), nem tenta: cai no login (§T9).

## 2) Segurança do canal

- `BroadcastChannel` é **same-origin** por definição: o par de tokens trafega só entre abas da mesma origem, nunca em `localStorage`/`sessionStorage` (o refresh token continua só em `sessionStorage` por aba), log ou URL. Confirmado pelo teste `replica login e saída sem gravar ou registrar tokens` (espiona `Storage.prototype.setItem` e `console.*`) e pelo meu T8.
- O marcador de fallback é `logout:<aleatório>` — sem credencial e sem dado de usuário (T8; teste `fallback usa um marcador sem credenciais e encerra a outra aba`).
- A resposta carrega a sessão do par **inteira**, mas a adoção só acontece quando a aba pedinte **não tem** refresh token: é o caso da aba digitada. Uma aba com sessão própria nunca adota (`hasRefreshToken()` antes do handshake).
- **Premissa aceita (não nova):** qualquer script da origem fala no canal; é a mesma fronteira de confiança do `sessionStorage` já documentada no contrato. Sem ação nesta fatia.
- **Não há checagem de usuário/permissão na adoção** — por desenho, porque a empresa vem do par. Como "uma origem = uma sessão" (decisão de 13/12), as abas não divergem de usuário/empresa; não encontrei caminho para herdar empresa indevida.

## 3) Logout — aviso ao usuário

- A aba que recebe `logout` volta ao login e mostra **"Sessão encerrada em outra aba"** (`peerLogoutNotice`), com `es-419` = "Sesión cerrada en otra pestaña"; sem código técnico (T11) e **sem** cair na faixa de "Sessão expirada" (teste de boot + `Login.jsx`: `sessionNotice = peerNotice || sessionExpiredText`).
- O aviso só aparece se a aba **tinha** sessão (`hadSession && reason === "logout"`); sem sessão, o marcador não vira aviso (meu T12; comportamento correto, mas **sem teste na suíte** — §6).
- O fallback por `storage` (sem canal) continua encerrando e levando ao login: `receive({ type: "logout", reason: "logout" })` (`fallback ... encerra a outra aba`).
- O aviso desaparece no primeiro envio e no login seguinte (`endLocalSession` zera `peerLogout`); `Login.jsx` mantém a semântica de faixa única já homologada.

## 4) Regressão — suíte e gate locais

```text
npm test (web/staging/app)      -> node --test tests/*.test.mjs 70/70
                                   vitest 336/336 + 19 skipped (ver ressalva do title-detail)
npx vitest run --hookTimeout=120000 -> 34 arquivos, 355/355
node --test web/staging/*.test.mjs  -> 142/142 (clássicos: auth-session, login, route-guard, company-switch, client-api...)
npm run build                   -> Gate de bundle: OK, entry app-FJVLK3QI.js
npm run help:check              -> HELP_OK: 34 páginas, índice 4376 B gzip (indexVersion 36)
```

Bytes gzip de `dist/bundle-report.json`: app **19.425/30.000**, home-app **40.844/41.000 (folga 156 B)**, ativação 32.175/33.000, ajuda 4.157/6.000, **financeiro 84.901/90.000**, CSS 9.035/11.000; CSP do Select igual (`sha256-441z…`).

Sobre a margem de 156 B da home: **é real, não sorte**. A home **caiu** em relação à publicação anterior (§7.16: 40.9) porque a lógica de restauração saiu do bundle do SPA (`session-restore.js`, 39 linhas) e foi para o clássico `auth-session.js`, que não é contado no orçamento; o entry só ganhou a chamada `window.AmpariusAuthSession.restoreSession`. Se a próxima fatia web somar mais que ~150 B no fluxo home, o gate vai estourar — é decisão de orçamento, não deste commit.

Fluxos de regressão conferidos: refresh normal (T1 de `session-restore`), 409 REFRESH_RACE (`409 aguarda a rotação...`, `409 na renovacao comum...`), login/logout/troca de empresa (`replica login e saída...`, `adota o par vencedor...`), boot do Caixa e telas cobertas pela suíte de 355. Nenhum teste do fluxo do Caixa regrediu.

## 5) Mutações — sensibilidade da suíte

Num worktree limpo de `7e4094d` (node_modules por junction), mutando o `auth-session.js` real:

| Mutação | Resultado | Teste que mata |
|---|---|---|
| M1 timeout 300 → 3000 | **morta** | `sem par, o boot volta ao login em 300 ms...` |
| M2 tira a memoização (`??=`) | **morta** | idem (repetia o pedido) |
| M5 marcador leva o refresh token | **morta** | `fallback usa um marcador sem credenciais...` |
| M8 fallback sem canal devolve "authenticated" | **morta** | `T2: sem refreshToken não chama a rede...` |
| M3 logout não encerra pedido pendente | **sobrevive** | — (coberto só pelo meu T12) |
| M6 aceita resposta com `expiresAt` vencido | **sobrevive** | — (coberto só pelo meu T5; há dupla guarda no código) |
| M4 par responde sem `hasRefreshToken()` | **sobrevive** | — (o pedinte também exige `session.refreshToken`) |
| M7 aviso mesmo sem sessão anterior | **sobrevive** | — (coberto só pelo meu T12) |
| M9 pedido com `companyId` | **sobrevive** | — (coberto só pelo meu T6) |

**4 mutações mortas confirmadas** — o número do briefing está correto. As 5 sobreviventes são, em 3 casos, guardas redundantes (`M4`, `M6`) ou detalhe de protocolo (`M9`), e em 2 casos comportamento coberto apenas pelo meu harness (`M3`, `M7`). Não mudam o veredito; viram cartão baixo (§7).

## 6) Ressalvas e achados

**P1 (operacional, já coberto pelo runbook):** dependência nova entre entry e clássico. Se o clássico não for o do mesmo commit, o boot quebra em tela branca. Mitigação existente: `CLASSICOS OK <commit>` no `web-cutover.sh` e ordem clássicos → cutover (§7.16). O `web-cutover.sh` **não está no repositório** (vive só na VPS, cartão F5) — não consegui verificar o script em si, só o runbook e os logs da publicação anterior.

**P2 (baixa, resiliência):** `app.js` chama `window.AmpariusAuthSession.restoreSession(...)` sem proteção. Um clássico velho/404 derruba a tela inteira em vez de cair no login. Sugestão para fatia futura: `window.AmpariusAuthSession?.restoreSession?.(ctx.session) ?? Promise.resolve("anonymous")`, ou um error boundary no boot. Não é pré-requisito do merge.

**P2 (baixa, UX):** toda abertura anônima agora espera até 300 ms antes de mostrar o login (o esqueleto cobre). Um marcador "sessão viva" em `localStorage` (sem credencial) permitiria pular o pedido quando não há par. Medir em hml antes de otimizar.

**P2 (baixa, limite conhecido):** um par cujo access token venceu e cuja renovação está offline **não responde** (`isAuthenticated()`), então a aba nova vai ao login mesmo com sessão válida na origem (T10). Cenário de máquina que dormiu / aba sem rede. Aceitável; registrar no guia, se incomodar em hml.

**P3 (teste):** o `title-detail.test.jsx` estoura o `beforeAll` de 10 s **nesta máquina** (import dinâmico do `SettlementDetail`). Reproduzido **igual em `a981785`** (commit anterior), então **não é regressão deste commit**; com `--hookTimeout=120000` o arquivo passa 19/19 e a suíte fecha 355/355. Sugestão: elevar o `hookTimeout` desse arquivo (cartão baixo).

**P3 (teste):** dois cenários do follow-up só existem no meu harness (logout no meio do handshake e resposta vencida). Vale incorporar 2 testes (cartão baixo).

## 7) Doc

**Sim, cabe uma linha no guia.** O `docs/userguide/client-web-navegacao-modulos.md` (v6) já diz que o Sair vale para todas as abas, mas não diz **o que a outra aba mostra**. Sugestão para o item **Sair**:

> As outras abas voltam ao login com o aviso "Sessão encerrada em outra aba" — não é erro, a sessão foi encerrada por você em outra aba.

O mesmo texto, em uma linha, cabe em `erp-login.md` junto de "uma sessão por origem".

Como o catálogo de ajuda é **embutido na imagem da API** (estágio `help` do `Dockerfile`, `HELP_CATALOG_DIR`), a linha só aparece em hml com a **próxima publicação da API** — mudança de `index-version` para 37. **Não trava o web**: pode entrar no próximo build da API, como o Líder pediu.

## 8) O que só o hml prova

- `BroadcastChannel` real entre abas reais em Chrome/Firefox/Safari, incluindo **aba em background** e máquina carregada: os 300 ms são suficientes para o par responder? (no harness a entrega é síncrona; o teste real mede o orçamento de tempo).
- Aba **digitada** (sessionStorage vazio) em navegador real, com 1, 2 e 3 abas abertas, e o caso de **duas abas novas ao mesmo tempo**.
- F5 continua indo pelo refresh (não pelo handshake) com o clássico novo servido; e abrir a nova aba **com o `/login.html` legado aberto** na mesma origem.
- Aviso visual do banner nos dois idiomas, e o Sair vindo de aba em outra empresa.
- Que o `/auth-session.js` **servido** é o do commit (hash) — o teste que pega a falha de publicação parcial.

## 9) NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT:** aplicar agora a linha do guia (§7) e subir `index-version` para 37, para pegar o próximo build da API? Default sugerido: **sim, agora**, sem travar o web.
- **NEEDS INPUT:** abrir cartões baixos para (a) 2 testes do handshake (logout no meio/expiração), (b) `hookTimeout` do `title-detail`, (c) fallback defensivo do `app.js` na chamada ao clássico? Default sugerido: **sim, três cartões baixos, nenhum bloqueante**.
- **NEEDS EVIDENCE:** o `web-cutover.sh` que roda na VPS (cartão F5) continua exigindo `CLASSICOS OK <commit>`? Não consigo provar pelo repositório; o runbook §7.16 registra o comportamento, mas o script não está versionado.
