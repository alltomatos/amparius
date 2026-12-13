# Parecer — coordenação da sessão entre abas no web (S3hQIh2c, `dd2f87e`)

- **Data:** 2026-12-13
- **Commit revisado:** `dd2f87e` (`fix(auth): coordena a renovação da sessão entre abas`), local em `main` sobre `cdc3313` (docs) e `3e9f284` (API), sem push (`main` 3 à frente de `origin/main`).
- **Conjunto da fatia:** `3e9f284` (API 409 REFRESH_RACE) + `cdc3313` (ADR 0048/contrato) + `dd2f87e` (web: BroadcastChannel).
- **Escopo do commit:** 7 arquivos — `web/staging/auth-session.js` (15.377 → 18.896 B, +3.519), `app/src/app.js`, `app/src/AuthenticatedApp.jsx`, `app/src/session-restore.js`, `app/tests/setup.js`, `app/tests/auth-session-peer.test.jsx` (novo), `docs/contracts/auth-login-v1.md`. Sem migration, sem OIDC/MFA, sem PII.
- **Ambiente de prova:** árvore local de `D:\dev\amparius`, Node/npm do projeto, Vitest 5.1.2/jsdom. Gate por testes locais (decisão de 06/12/2026), sem CI do GitHub.

## Veredito

**MERGE LIBERADO.** **Publicação API+web LIBERADA**, com uma condição operacional (não de código): **web primeiro, API logo depois, na mesma janela** — nunca a API antes do web (§8).

Decisão do Líder (13/12/2026): **uma origem = uma sessão** fica como está — login propaga, logout encerra todas as abas, troca de empresa vale para todas; duas pessoas no mesmo navegador usam perfis do navegador. Contrato e guia documentados por mim nesta revisão (§12), sem commit.

O código faz o que o briefing diz, e mais: a aba que adota **não** corre a cada ciclo; ela mantém um timer próprio **3 s depois** do vencedor e o **reancora a cada aviso do canal**, de modo que, com o canal funcionando, só o vencedor chama `POST /v1/auth/refresh` (§1).

## 1) Nota de convergência (pergunta central)

O que o código faz, em `receive()` e `applySession(..., fromPeer)`:

1. a aba que adota recebe `expiresAt` absoluto do vencedor e agenda a própria renovação em `restante − 120 s + 3 s` (`scheduleRefresh(undefined, true)`);
2. **a cada** renovação do vencedor, o aviso chega antes desses 3 s e `scheduleRefresh` é chamado de novo: o timer da adotante é limpo e reancorado sempre 3 s atrás do vencedor;
3. logo, a adotante **não dispara** enquanto o vencedor estiver vivo: não há 409 por ciclo. A liderança é **implícita** (quem renovou por último fica na frente) e passa de aba para aba sem troca explícita.

Medido por mim, com o módulo real, relógio virtual e duas abas no mesmo canal (teste descartável, removido depois):

```text
t0    refreshNow em A -> B adota (access-a1, storage refresh-a1)
t120  A1 B0
t480  A2 B0  tokenB=access-a2
t960  A3 B0  tokenB=access-a3
```

Duas voltas completas de TTL: **0 POSTs da adotante**, e o token dela acompanha o do vencedor.

Resiliência que a suíte não cobre e eu cobri:

- **líder fecha:** com A fora do canal, B assume sozinha no próprio timer (≈483 s) e renova 1× (`refresh-b1`); não fica presa;
- **aviso perdido numa colisão:** B recebe 409, espera 3 s, não chega par → `endLocalSession()` + `onSessionExpired("REFRESH_RACE_TIMEOUT")` **uma vez**, storage limpo, 1 POST. É o comportamento que o contrato descreve ("colisão sem canal termina no timeout local"), agora medido.

**Precisa ajustar antes de publicar?** Não. Três ressalvas baixas: (a) documentar a liderança implícita e o +3 s (§6); (b) incorporar à suíte os dois cenários acima (§9, cartão 2); (c) registrar que canal bloqueado degrada a colisão para logout de uma aba — já está no contrato, falta cartão de decisão.

## 2) 409 — contagem de chamadas (`renew`, `waitForRotation`)

| Cenário | POSTs | Espera | Desfecho | Teste |
|---|---|---|---|---|
| Renovação preventiva perde a corrida | 1 (sem repetir) | até 3 s pelo par | adota e devolve `currentSession()` | `409 na renovacao comum...` (1 POST) |
| Troca explícita de empresa perde | 2 no total | 3 s + 1 retry único | retry com o token novo; se perder de novo → `TENANT_MISMATCH` | `...tenta a troca...` e `duas corridas seguidas...` (2 POSTs, sem laço) |
| Sem par em 3 s | 1 | 3 s | encerra a aba 1×, `onSessionExpired` 1×, sem `api.logout` | `409 sem mensagem encerra uma vez...` |
| Retry da troca também 409 | 2 | 3 s | `TENANT_MISMATCH`, sem novo POST | `duas corridas seguidas...` |

3 s < janela de 15 s do servidor: a perdedora desiste **antes** de a janela fechar, então nunca cai em reuso por insistência. Contagem confirmada por leitura e pelos testes acima, cada um com os POSTs contados.

## 3) Segurança do canal

- **Token:** `accessToken` continua só em memória; `refreshToken` só em `sessionStorage` por aba. O canal carrega o par **em memória** e só existe na mesma origem. **Nada em `localStorage`** além do marcador `amparius.auth.session.v1.signal` com `logout:<aleatório>` — sem credencial (teste `replica login e saída sem gravar ou registrar tokens` espiona `Storage.prototype.setItem` e os `console.*`: 1 escrita, a do marcador; 0 logs).
- **Escopo por sessão:** mensagem de `refresh` só é aceita se `previousToken === getRefreshToken()`. Duas sessões diferentes na mesma origem (tokens diferentes) **não se misturam** — provei à parte: refresh de A com `refresh-a` não altera a aba B com `refresh-b`.
- **Troca de empresa:** o refresh com `companyId` novo propaga tokens **e** `user.companyId`; a aba adotante remonta o shell (`key={peerVersion}`), zera o seletor e limpa o cache via `ctx.resetTenantSession` (`clearTenantCache` → `cancelQueries` + `clear`). As queryKeys já incluem tenant+user, então não há cache cruzado mesmo antes do clear.
- **Mensagem `login` não é escopada por tenant:** um login em qualquer aba da origem **substitui** a sessão das outras (provei: aba B em `empresa-b` vira `empresa-a` após login em A). É coerente com "uma sessão por origem", mas **derruba a ideia de sessão por aba** que o `sessionStorage` sugeria, e é comportamento novo, não documentado. Ressalva média (§9, cartão 1), sem bloqueio — não há vazamento de dados (a aba adotante passa a usar os tokens do novo dono e remonta a tela).
- **Mesma origem:** qualquer script da origem (inclusive XSS) pode assinar o canal e ver o par de outra aba. Não amplia o que XSS já faz com o `sessionStorage`, mas dá token de 30 dias de outra aba; o contrato já declara "acessível a scripts da mesma origem". Registro baixo, sem ação nesta fatia.
- **Robustez:** `receive(event.data)` desestrutura sem guarda — `postMessage(null)` de um script da origem lança `TypeError` no handler (não derruba o canal). Baixo (§9, cartão 4).

## 4) Login, logout e restauração

- **A entra → B adota:** `finishAuthentication` → `endLocalSession()` → `applySession` → `publish("login")`; B limpa, adota tokens/usuário e dispara `onPeerSession` (remonta). Teste `replica login e saída...`.
- **A sai → B encerra:** `logout()` encerra local, publica, e B faz `endLocalSession` + `onPeerSession` → `loggedOut()`. Sem `api.logout` em B. Teste idem; fallback sem BroadcastChannel coberto por `fallback usa um marcador sem credenciais...`.
- **Restauração não duplica canal nem listeners:** `createAuthSession` abre **1** canal por instância; `bootstrapSession` roda uma vez (guarda `window.__cwCtx`) e nenhum outro ponto do app chama `createAuthSession` (só `session.js:39`). `setOnPeerSession` é assinatura única no shell; o efeito de `app.js` tem cleanup com guarda de geração. Não há `close()` no canal — é o esperado para SPA de vida curta, não é vazamento por navegação.
- **`expire()` não propaga a saída** (usa `logout(false)`): as outras abas só descobrem no próximo uso. Aceitável (não é Sair), mas é assimetria a registrar (§9, cartão 3).
- **Boot:** `session-restore.js` trata `REFRESH_RACE_TIMEOUT` como `"expired"` e `app.js` passou a decidir por `ctx.session.isAuthenticated()` (não pelo `outcome`), o que cobre adotar um login alheio durante a restauração. Correto.

## 5) Mutações (provas minhas, em cópia restaurada)

| Mutação | Resultado | Mortos |
|---|---|---|
| Não tratar 409 (remove o `catch` do `REFRESH_RACE`) | FAIL real | 4 de 7 |
| Não publicar no sucesso (remove `publish("refresh", token)`) | FAIL real | 5 de 7 |
| Não encerrar sem par (remove `endLocalSession` do timeout) | FAIL real | 1 de 7 (`409 sem mensagem encerra uma vez...`) |
| Gravar o refresh token em `localStorage` | FAIL real | 2 de 7 |

`auth-session.js` restaurado byte a byte (SHA256 `de40774f…43af5`); árvore sem alteração.

## 6) Contrato (aderência)

`docs/contracts/auth-login-v1.md` §"Coordenação do cliente web": descreve o canal, "acessível a scripts da mesma origem", os 3 s, o retry único da troca, o encerramento só da aba e o fallback por marcador. **Não promete** liderança permanente nem correção do servidor. Confere com o código.

Duas lacunas de texto: (1) **baixa, permanece** — não diz que a aba adotante continua com timer próprio 3 s atrás e que a liderança é implícita; (2) **resolvida nesta revisão** — a decisão "uma origem, uma sessão" entrou no contrato e nos guias (§12).

Sem a frase (1), quem ler pode supor que a adotante para de renovar; a recomendação é uma linha na seção do canal.

## 7) Orçamento

`dist/bundle-report.json` do build local (dd2f87e):

| Fluxo | gzip | teto | folga |
|---|---|---|---|
| app | 19.566 | 30.000 | 10.434 |
| home-app | **40.985** | 41.000 | **15** |
| ativação | 32.316 | 33.000 | 684 |
| ajuda | 4.157 | 6.000 | 1.843 |
| financeiro | 84.901 | 90.000 | 5.099 |
| CSS | 9.035 | 11.000 | 1.965 |

**HOME com 15 B** de folga: registrado como **risco de fatia futura** (cartão 5), não bloqueio — o gate passou e a decisão é liberar. `HELP_OK: 34 páginas, índice 4.376 B gzip` (depois da atualização do guia; era 4.369).

## 8) Publicação — ordem e empacotamento

O web não é um artefato só: `auth-session.js` é **clássico** (`ROOT_FILES`/`APP_FILES` de `deploy/staging/web-classicos.sh`, servido em `/auth-session.js` e `/app/auth-session.js`), e o `dist/index.html` sai pelo `web-cutover.sh`. Publicar só o `dist` deixa o `auth-session.js` velho no ar — foi o incidente de 12/12. Checklist obrigatório:

1. push dos 3 commits (`main` → `origin`);
2. `web-classicos.sh pack dd2f87e …` (gera `COMMIT` + `SHA256SUMS`) e `publish` (7 arquivos, `auth-session.js` 18.896 B, SHA256 `de40774f…43af5`) com `verify` do hash **servido**;
3. `web-cutover.sh` com entry **`app-6DLAOP4R.js`** (build local de dd2f87e **+ a atualização do guia desta revisão**; o entry de antes da doc era `app-ISHYBEKS.js`) e `app.previous` preservado;
4. API `3e9f284` (imagem nova) **depois** do web, na mesma janela.

**Por que web primeiro:** web novo + API antiga = só não usa o 409 (sem regressão; a colisão cai em 401/reuso como hoje). API nova + web antigo = a aba perdedora martela `/v1/auth/refresh` com retry de 0 ms até a janela fechar e a família cai — o defeito de hml volta com rajada (parecer do `3e9f284`, §5). Não deixar a API à frente do web por dias.

## 9) Ressalvas e cartões propostos (sem bloquear)

1. **Média — uma origem, uma sessão (decidido: manter).** Login em qualquer aba substitui a das outras; logout encerra todas; troca de empresa vale para todas. Decisão do Líder de 13/12/2026, já no contrato e nos guias (§12). *Falta:* **nota de UX** "sair encerra todas as abas" como cartão médio de acompanhamento da homologação (aceite: confirmar na tela com duas abas que o Sair de uma leva as duas ao login).
2. **Baixa — testes de resiliência ausentes.** Incorporar à suíte: (a) líder fecha → adotante assume; (b) refresh de outra sessão é ignorado. *Aceite:* 2 testes verdes em `auth-session-peer.test.jsx` e as mutações correspondentes mortas.
3. **Baixa — `expire()` não avisa as abas.** Documentar a assimetria ou propagar um sinal `expired`. *Aceite:* decisão registrada no contrato.
4. **Baixa — `receive` sem guarda de payload.** `postMessage(null)`/lixo da origem lança no handler. *Aceite:* guarda + teste com payload inválido.
5. **Baixa — HOME a 15 B do teto.** Próxima fatia do shell precisa liberar bytes ou rever o teto com ADR. *Aceite:* `budgets.json` atualizado com justificativa, ou home-app abaixo de 40.985.
6. **Baixa — sem BroadcastChannel, colisão encerra a aba.** O contrato já declara; falta decidir se vale fallback de refresh por storage (hoje só logout propaga). *Aceite:* decisão registrada.

## 10) O que só o hml prova

- Duas abas reais no Chrome (BroadcastChannel entre abas, throttle de aba em background, retomada após suspensão) — o teste local usa canal simulado;
- o 409 real contra a API publicada, com web e API no ar **juntos** (web `app-6DLAOP4R` + classicos de `dd2f87e`, API `3e9f284`);
- o fallback de marcador num navegador sem BroadcastChannel (Safari < 15.4), que não roda em jsdom;
- a UX de "login numa aba substitui a outra" com duas contas/empresas, e se algum fluxo perde formulário aberto;
- hashes servidos de `/auth-session.js` e `/app/auth-session.js` (Caddy/cache), que o teste local não vê.

## 11) Gate local (executado por mim)

```text
npm run check-ui-imports   -> 7 componentes, nenhum import proibido
node --test tests/*.test.mjs -> # tests 70 / # pass 70 / # fail 0
npx vitest run             -> Test Files 34 passed / Tests 352 passed
npm run build              -> Gate de bundle: OK; entry app-6DLAOP4R.js
npm run help:check         -> HELP_OK: 34 páginas, índice 4376 bytes gzip
git diff --check dd2f87e~1 dd2f87e -> sem aviso
```

Depois das edições de documentação (§12), repeti `help:check` e `build`: ambos OK com o entry `app-6DLAOP4R.js` e home-app 40.985 B.

Árvore: 12 untracked antigos + este parecer; **4 arquivos rastreados alterados só por documentação** (`auth-login-v1.md`, `erp-login.md`, `client-web-navegacao-modulos.md`, `index-version.txt`). Nenhum código alterado; mutações e testes descartáveis restaurados (hash conferido).

## 12) Decisão registrada e documentação (Líder, 13/12/2026)

O Líder confirmou: **uma origem = uma sessão** — logout numa aba encerra todas; login propaga; troca de empresa vale para todas; duas pessoas no mesmo navegador usam perfis do navegador, e sessão independente por aba seria decisão de produto separada. Editei, sem commit:

- `docs/contracts/auth-login-v1.md` — novo parágrafo **"Uma origem, uma sessão"**, com a consequência do `sessionStorage` por aba (transporte, não sessão) e a orientação de perfis do navegador;
- `docs/userguide/erp-login.md` — nota de sessão única por navegador no "Quando usar" (v2 → v3);
- `docs/userguide/client-web-navegacao-modulos.md` — **Sair** passa a dizer que encerra a sessão em todas as abas, e que entrar/trocar de empresa também vale para as demais (v5 → v6);
- `docs/userguide/index-version.txt` — 35 → 36 (gate de índice).

Cartão médio pedido pelo Líder — **nota de UX "sair encerra todas as abas"**: acompanhar na homologação que o Sair de uma aba leva as duas ao login, com o e-mail preenchido; aceite = duas abas, sair em uma, a outra volta ao login sem erro técnico.
