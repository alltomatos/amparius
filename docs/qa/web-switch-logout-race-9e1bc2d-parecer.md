# Parecer QA — corrida switch/logout: geração de sessão (SHjZNXBg, 9e1bc2d)

- **Repo:** `D:\dev\amparius` (branch `fix/switch-logout-race`, commit
  **`9e1bc2d`**, base `9d0f69d`). Cartão `SHjZNXBg` (Fila #166). Branch
  publicada (`origin` = `9e1bc2d`). Só leitura, sem merge, sem deploy.
- **Escopo (`git show --stat`):** 3 arquivos, +67/−0 —
  `web/staging/auth-session.js` (+17), `web/staging/auth-session.test.mjs`
  (+43), `web/staging/company-switch.js` (+7). `git diff --check` limpo.

## Veredito: APROVADO COM RESSALVAS

O defeito central está corrigido e provado: um `switchTo`/refresh em voo que
resolve depois do `logout()` **não reaplica** tokens/usuário na sessão
encerrada. As ressalvas não são de segurança nem de dados; são de **vazamento
do código `SESSION_CLOSED` para a UI** (a recusa não é tão silenciosa quanto o
comentário sugere), de **um `refreshInFlight` que sobrevive ao logout** (o
refresh legítimo de B pode herdar a promessa rejeitada de A) e de **um branch
sem teste**. Merge liberado; recomendo corrigir 1 e 2 antes de publicar em hml.

## 1. O que a correção faz (conferido no diff)

- `auth-session.js` ganha `epoch` (`:79-84`); `logout()` incrementa **antes**
  de capturar tokens e limpar (`:238`).
- `doRefresh` captura `requestEpoch` (`:175`) e, no `.then` do refresh, se
  `epoch !== requestEpoch`, lança `SESSION_CLOSED` **sem** chamar
  `applySession` (`:180-187`).
- `preventiveRefresh` engole `SESSION_CLOSED` e **não reagenda** (`:138`).
- `company-switch.js` `switchTo` trata `SESSION_CLOSED` como recusa
  (`{ok:false, code:"SESSION_CLOSED"}`), sem `onBlocked`/`onSwitched`
  (`:110-118`).
- O teste novo é determinístico (gate na resposta do refresh, sem timing real):
  login A → `switchCompany` preso → `logout()` → libera a troca →
  `assert.rejects` com `SESSION_CLOSED` e confere `getAccessToken() === null`,
  refresh token removido, `isAuthenticated() === false`, `currentUser() ===
  null` e **um** `/v1/auth/logout` (`auth-session.test.mjs:406-451`).

## 2. Testes e gate reexecutados (saída colada)

- `node --test web/staging/*.test.mjs` → **114/114**, 0 falhas.
- `npm test` em `web/staging/app` → **52 node + 217 vitest (19 arquivos)**,
  exit 0.
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app **39.8/40.0 (folga 0,2)**`, `ativacao 31.6/33.0`,
  `financeiro 86.9/90.0`, CSS 8.9/11.0. CSP
  `sha256-441zG27r…` inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3936 bytes gzip**.
- **Mutação do enunciado:** `git checkout 9e1bc2d^ -- web/staging/auth-session.js
  web/staging/company-switch.js` (só os 2 arquivos de produção) →
  `node --test auth-session.test.mjs` = **14 pass / 1 fail**, falhando
  exatamente "switchCompany em voo resolvido depois do logout…". Restaurado.
- **Mutação extra:** remover só o branch `SESSION_CLOSED` do `switchTo`
  (`company-switch.js`) → **114/114 continuam passando**. Ou seja, esse branch
  novo **não tem teste** (§3.3).

## 3. Avaliação dos 5 pontos

### (1) Outras rotas que aplicam tokens pós-logout

`applySession` é chamado em **dois** lugares: `doRefresh` (agora protegido pelo
epoch) e `finishAuthentication` (`auth-session.js:229-234`), que serve
`login()` e `completeActivation()` — **sem** guarda de geração. Cenário: login
em voo + logout no mesmo objeto de sessão reaplicaria tokens. Na UI atual isso
não é alcançável (o botão Sair só existe autenticado; login/ativação acontecem
deslogado) e não há retry global de 401 no app (`authorizedFetch` não renova).
Fica como lacuna teórica: se houver login concorrente (outro cliente/página
usando o mesmo `auth-session.js`), o resultado tardio aplica. Sugestão: capturar
o epoch no início do login e só aplicar se não mudou — isso **não** bloqueia
login B legítimo (B começa depois do incremento).

### (2) Login B logo após logout A com refresh de A em voo

A geração **não bloqueia** a sessão B: `login()` aplica B normalmente e o
refresh de A é descartado. Provei com teste descartável (não commitado):
A logado → refresh de A preso no gate → `logout()` → `login(B)` →
`refreshNow()` de B; resultado: **1 chamada de refresh** (a de A), B recebe
`SESSION_CLOSED` naquela chamada, mas mantém `accessToken`/`currentUser` de B
(`t-b@b`/`b@b`). A causa é que **`logout()`/`clearSession()` não limpam
`refreshInFlight`**: `doRefresh` de B, com o mesmo alvo (`null`), reusa a
promessa de A (`:147-157`), que morre com `SESSION_CLOSED`.

Impacto prático baixo: o refresh preventivo de B só dispara ~8 min depois do
login, quando a entrada de A já terminou; `switchCompany` para alvo diferente
espera a promessa e segue. Mas `refreshNow()` (rota/guarda) ou um refresh com o
mesmo alvo no instante do login herdam a falha. **Demanda:** zerar
`refreshInFlight` no logout (o cleanup de cada entrada já confere `=== entry`,
então não há risco de apagar a entrada nova) e cobrir com teste de login B +
refresh em voo.

### (3) `SESSION_CLOSED` vazando para a UI

O comentário diz "recusa silenciosa", mas o caminho não é silencioso na UI:
`switchTo` devolve `{ok:false, code:"SESSION_CLOSED"}`; `switchCompanyTenant`
chama `onRejected(outcome)` para **qualquer** `ok !== true`
(`tenant/switch-company.js:47-48`); `TenantSwitcher` grava `state.error` e
renderiza o código **cru** em `role="alert"`
(`TenantSwitcher.jsx:113-116`). No logout, o componente só desmonta quando
`onLoggedOut` roda — depois de `await ctx.session.logout()` (chamada de rede) —,
então "SESSION_CLOSED" (e também "REFRESH_INVALID", quando um refresh enfileirado
acorda sem token) pode **piscar** no cabeçalho por alguns milissegundos. Não é
dado sensível, mas é texto técnico em tela. **Demanda:** tratar
`SESSION_CLOSED` como silencioso no `switchCompanyTenant` (não chamar
`onRejected`) ou no `TenantSwitcher`, e testar. Hoje o branch do `switchTo` não
tem teste (§2).

### (4) Interação com V63XI50g e EoXkf3VN

**NEEDS INPUT.** Não encontrei os dois cartões no repositório
(`git grep` = 0) nem na memória do time; só nesta conversa. O que precisa: o que
cada um cobre. **Por quê:** se um deles é a tela de "sessão expirada → login"
(que hoje não existe no app — `session.js` não passa `onSessionExpired`), o
caminho de expiração **precisa avançar o epoch** ao encerrar a sessão, senão a
mesma corrida reaparece por outro gatilho. Hoje a expiração (`preventiveRefresh`
com `REFRESH_INVALID`) chama `clearSession()` + `onSessionExpired` **sem**
`epoch += 1`; é estruturalmente seguro porque não há um refresh bem-sucedido
em voo para reaplicar (o `refreshInFlight` é o que falhou), mas fica frágil se
a transição para login for adicionada. **Default:** se forem essas as fatias,
extrair um `encerrarSessaoLocal()` (epoch++ + clearSession + onSessionExpired) e
usar no logout e na expiração.

### (5) Tenant no contexto

A mudança é de transporte/sessão, não de query: nenhuma `queryKey`, cache ou
`tenant_id` tocado. O epoch é por instância de `auth-session` (por aba), os
tokens carregam `companyId`, e o descarte do resultado tardio impede aplicar a
empresa/token de A sobre B. O cache da lista do seletor é outro assunto e já
foi tratado no `1b426dc` (reset no logout). Um detalhe de servidor: no cenário
do card, o refresh da troca pode rotacionar o token **antes** de o
`/v1/auth/logout` chegar; o logout é tolerante a falha (`auth-session.js:241-247`)
e o token novo é descartado localmente, então não há como retomar a sessão — mas
a família de refresh pode ficar viva até o TTL (higiene de backend, não
bloqueante).

## 4. Lacunas verificáveis

| # | Lacuna | Critério de aceite | Prioridade |
|---|---|---|---|
| 1 | `SESSION_CLOSED` (e `REFRESH_INVALID`) renderizado cru no `TenantSwitcher` durante o logout | `switchCompanyTenant`/`TenantSwitcher` ignoram `SESSION_CLOSED`; teste de UI/rejeição prova que nada aparece | P2 (antes de publicar) |
| 2 | `refreshInFlight` não é limpo no logout; refresh de B com mesmo alvo herda a promessa de A | logout zera `refreshInFlight`; teste "login B + refresh em voo" prova 2 chamadas (ou B renova com sucesso) | P2 |
| 3 | Branch `switchTo`/`SESSION_CLOSED` sem teste | remover o branch faz algum teste falhar | P2 |
| 4 | `login()`/`completeActivation()` aplicam tokens sem guarda de epoch | guarda no `finishAuthentication` (captura no início), com teste de login em voo + logout | P3 (teórico hoje) |
| 5 | Expiração não avança epoch | se/como V63XI50g ligar a tela de sessão expirada, usar o mesmo encerramento com epoch++ | P2/P3 (depende do NEEDS INPUT) |
| 6 | Sem teste de `switchTo` + logout no nível do controlador (só auth-session) | teste em `company-switch.test.mjs` cobrindo `SESSION_CLOSED` sem `onBlocked` | P3 |

## 5. Não provado

- Navegador/hml: a corrida real (refresh em voo + Sair) e a ausência do código
  na tela; só testei em Node com gate determinístico.
- O cenário de login B imediato com refresh de A em voo foi provado em teste
  descartável meu (removido), não está na suíte.
- A rota de logout no servidor durante a corrida (token já rotacionado) não foi
  exercitada; o código é tolerante, mas não há teste de integração.
- Os cartões V63XI50g/EoXkf3VN (§3.4).

## 6. Publicação

Merge: **liberado** — a correção central está certa, testada e não altera
contrato, build nem CSP. Publicação em hml: recomendo fechar os itens 1 e 2
antes (são pequenos e no mesmo arquivo/fluxo); os demais podem ir em follow-up.
A CI do GitHub não é gate deste repositório (decisão do Ronaldo, 06/12/2026);
registro apenas que a branch está no remoto.
