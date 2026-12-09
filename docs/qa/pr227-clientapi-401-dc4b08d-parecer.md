# Parecer QA — PR #227 (401 no clientAPI de módulo expira a sessão)

- **Repo:** `D:\dev\amparius` (worktree temporário, removido). Branch
  `fix/clientapi-401-expire`, commit **`dc4b08d`**, base `cddf09e`. Cartão
  `20FbV5N8` (MÉDIO). **Não mesclei, não publiquei.**
- **Escopo (`git diff --stat`):** 4 arquivos, +138/−2 —
  `web/staging/client-api.js` (+9), `web/staging/app/src/session.js` (+17),
  `web/staging/app/tests/clientapi-expiry.test.jsx` (novo, 90),
  `web/staging/client-api.test.mjs` (+24). Sem módulo tocado, sem Go, sem
  dependência.

## Veredito: APROVADO COM RESSALVAS — merge e publicação liberados

O ponto único está no lugar certo e a guarda do P1 foi reaproveitada. O 401 de
`ctx.clientAPI` (Aprovações, Títulos, Caixa, Vínculos) agora encerra a sessão
pelo mesmo `expire()`, e o **login/ativação/refresh não expiram** — confirmei
por teste próprio. As ressalvas são de **cobertura** (POST e caminhos de auth
só no meu ensaio; harness não renderiza o `app.js` real) e de duplicação da
guarda; nada bloqueia.

## 1. Implementação (conferida no código do commit)

- `client-api.js`: o hook é criado uma vez em `createClientAPI`
  (`onUnauthorized`, opcional) e usado **só** no `request` genérico, depois do
  parse do corpo e antes de `normalizeError` (`request` em `:159-165`):
  `if (response.status === 401 && onUnauthorized) { const used =
  String(headers.Authorization || "").replace(/^Bearer\s+/i, "");
  onUnauthorized(used); }`. O token vem do **mesmo objeto `headers`** que foi
  enviado (`buildHeaders` põe `Bearer <currentAccessToken()>`), não de uma
  leitura tardia.
- `session.js`: `bootstrapSession` injeta
  `onUnauthorized: (tokenUsed) => expireIfCurrent(session, tokenUsed)`; a
  função `expireIfCurrent` (`:49-54`) exige `tokenUsed` **e**
  `session.getAccessToken() === tokenUsed` para chamar
  `session.expire("UNAUTHORIZED")`. Sem token no envio, não expira; resposta
  tardia de A com B logado, não expira (P1).
- `authRequest` (`:647`), usado por `login`, `bootstrap/complete`, `refresh` e
  `logout` (`:691,697,708,716`), **não** recebe o hook — 401 de credencial
  inválida não encerra sessão. Não há método de recuperação neste
  `client-api.js`; os dois `fetchImpl` do arquivo são `request` (`:145`, com
  hook) e `authRequest` (`:665`, sem hook).

## 2. Cobertura dos caminhos de módulo (e dos que não devem expirar)

- Todos os caminhos que o briefing lista passam por `privateRead`/`privateWrite`
  → `request`: `financeiro/index.js:40` (`api: ctx.clientAPI`),
  `ApprovalQueue.jsx:63`, `CaixaPanel.jsx:36`, `TitleDetail.jsx:76`. O mesmo
  vale para `listCompanies` (seletor) e `searchParties`. Não há `fetchImpl`
  direto em módulo.
- **POST de decisão:** provei em teste descartável que
  `decideApproval(id, {decision})` → `privateWrite` → `request` com
  `method: "POST"` e `Authorization: Bearer tok-vigente`; no 401 o
  `onUnauthorized` recebeu `["tok-vigente"]`. **Não há teste permanente desse
  caminho** (P3).
- **Login/ativação/refresh com 401:** provei em teste descartável que
  `login` (senha errada), `completeActivation` e `refresh` **não** chamam
  `onUnauthorized` (`auth_seen []`), coerente com o `authRequest`. **Não há
  teste permanente** disso (P3).
- 403 e falha de rede não acionam o hook — teste novo em
  `client-api.test.mjs` cobre os dois.

## 3. Guarda P1 e notificação única

- `expireIfCurrent` tem teste unitário direto: token vigente → `expire`
  chamado; token de A com B vigente → não; token vazio → não
  (`clientapi-expiry.test.jsx`).
- A notificação única é a mesma do `expire` já aprovado: o primeiro 401 limpa
  os tokens; o segundo encontra `getAccessToken() === null` e não notifica. O
  teste de Aprovações observa a transição para o login uma vez; não conta
  notificações explicitamente (P3 menor).
- Não há teste **de integração** com requisição clientAPI atrasada atravessando
  logout/login B (só a unidade de `expireIfCurrent`). O risco é baixo porque a
  comparação é exatamente a mesma do `authorizedFetch`, já testada no P1.

## 4. Mutações (rodadas por mim, worktree restaurado)

| Mutação | Resultado |
|---|---|
| (a) remover a chamada `onUnauthorized` do `request` | `client-api.test.mjs` 401 **falha** (57/1) e o teste de Aprovações **falha** |
| (b) remover `getAccessToken() === tokenUsed` de `expireIfCurrent` | teste "resposta tardia de A não derruba B" **falha** |
| (c) remover a injeção `onUnauthorized` no `bootstrapSession` | teste de Aprovações **falha** (sessão não encerra) |

## 5. Suíte, gate e CSP (reexecutados)

- `node --test web/staging/*.test.mjs` → **125/125**, 0 falhas.
- `npm test` em `web/staging/app` → **56 node + 227 vitest (21 arquivos)**,
  exit 0.
- `npm run build` → **Gate de bundle: OK** — `home-app **40.036/41.000
  (folga 964 B)**`, `app 29.532/30.000`, `ativacao 31.773/33.000`,
  `ajuda 3.921/6.000`, `financeiro 86.982/90.000`, CSS 9.0/11.0; entry
  `app-FEJBQVG3.js`; CSP `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`
  **igual**.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3935 bytes gzip**.
- `git diff --check` limpo. Nenhum teste antigo regrediu.

## 6. Lacunas e ressalvas (não bloqueantes)

1. **Cobertura permanente:** incluir no PR (ou logo depois) o teste de **POST
   de decisão com 401** e o de **login/ativação/refresh com 401 não expira** —
   hoje só existem no meu ensaio. É o que o cartão pede no briefing e o que
   protege contra regressão no futuro (ex. alguém mover o hook para o
   `authRequest`).
2. **Fidelidade do teste de Aprovações:** `clientapi-expiry.test.jsx` usa um
   `AppHarness` que imita o `app.js` (estado `sessionExpired`, e-mail, troca
   para `Login`), mas **não renderiza o `App` real** (`app.js` renderiza no
   import). O que ele prova é a cadeia
   `clientAPI → expire → AuthenticatedApp → Login`; não prova a ligação real
   `app.js → Login` (destino do hash, `setAuthenticated`, e-mail). Isso fica
   para o Testador em hml (P3).
3. **Duplicação da guarda:** `authorizedFetch` continua com a comparação de
   token inline; `clientAPI` usa `expireIfCurrent`. São equivalentes hoje, mas
   podem divergir. Sugiro `authorizedFetch` chamar `expireIfCurrent` também
   (P3).
4. **Hook opcional:** qualquer consumidor de `client-api.js` criado fora do
   `bootstrapSession` (páginas legadas, demo) continua sem expirar — correto
   para eles (sem sessão), mas vale um comentário/contrato de que o hook é o
   ponto único do app.
5. **Folga do home-app:** 964 B com o teto 41.000 — saudável; o teto segue o
   combinado (ADR 0052 rev. 5 já registrada no repositório pelo PR #226).
6. O débito antigo de "401 no `clientAPI` de módulo não expira" **é fechado
   por este PR** para os caminhos de `request`; `authRequest` fica de fora de
   propósito.

## 7. O que o Testador deve cobrir em hml

- 401 na **lista de Aprovações** e no **POST de decisão** (aprovar/rejeitar):
  volta ao login com "Sessão expirada. Entre novamente.", e-mail preenchido,
  sem código cru.
- 401 em **Títulos** e **Caixa** (outros consumidores de `clientAPI`): mesmo
  comportamento, uma única transição.
- **Senha errada** no login: mostra o erro de credencial, **não** a mensagem
  de sessão expirada, e não derruba nada.
- **Ativação/recuperação**: 401 de token inválido não deve mostrar "sessão
  expirada" (usa `authRequest`).
- CSP sem violação, sem 5xx e sem erro de console na transição; páginas legadas
  (login/demo) sem regressão.

## 8. Publicação

**Liberada.** É client web (sem API, Caddy, migração ou dependência); gate
local verde, CSP igual, teto 41.000 com folga de 964 B. A CI do GitHub não é
gate deste repositório (decisão do Ronaldo, 06/12/2026).
