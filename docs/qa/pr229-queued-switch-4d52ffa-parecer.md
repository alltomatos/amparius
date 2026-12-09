# Parecer QA — PR #229 (troca enfileirada não age na sessão seguinte)

- **Repo:** `D:\dev\amparius` (worktree temporário, removido). Branch
  `fix/queued-switch-session`, commit **`4d52ffa`**, base `1700381` (web do
  #227). Cartão `9qdVmH9Q`. **Não mesclei, não publiquei.**
- **Escopo (`git diff --stat`):** 2 arquivos, +81/−0 —
  `web/staging/auth-session.js` (+8) e `web/staging/auth-session.test.mjs`
  (+73). Só o script clássico de sessão e teste; sem módulo, Go, dependência,
  API, Caddy ou migração.

## Veredito: **APROVADO** — merge e publicação em hml liberados

A correção fecha exatamente a corrida que eu reproduzi no parecer do `75ffc2b`
(troca enfileirada de A trocando a empresa de B) e **não regride a fila normal
da mesma sessão**. A suíte cobre o caso e a mutação derruba o teste. A única
lacuna é um teste permanente para a variante "enfileirada atrás de refresh
preventivo" (o meu ensaio cobre; a suíte usa troca-atrás-de-troca) e o P3
antigo de `login`/`completeActivation` sem guarda de epoch, que este PR não
toca e segue teórico.

## 1. O que o commit faz

Em `doRefresh` (`auth-session.js:165`), depois do bloco que espera a renovação
em voo e antes de ler o token, há o novo guard:

```js
if (epoch !== startEpoch) {
  const closed = new Error("Sessao encerrada antes da troca enfileirada.");
  closed.code = "SESSION_CLOSED";
  throw closed;
}
```

`startEpoch` é capturado na entrada de `doRefresh`. Se a espera atravessou um
`logout()` (ou `expire()`), o epoch mudou e a troca enfileirada pertence à
geração anterior: falha com `SESSION_CLOSED` **sem** usar o `refreshToken` de B
e **sem** chamar `api.refresh` com o alvo de A.

## 2. A corrida que eu havia reproduzido está fechada (evidência)

Teste descartável (removido), exatamente o meu cenário do parecer anterior:
A logado → `refreshNow()` (preventivo) preso num gate → `switchCompany("c2")`
enfileirada → `logout()` → `login(B)` → libera o gate.

| Commit | Resultado |
|---|---|
| Base `1700381` (antes) | `outcome ok`, **user b, company c2**, 2 chamadas de refresh — a troca de A mudava a empresa de B |
| `4d52ffa` (PR) | `outcome SESSION_CLOSED`, **user b, company c-b**, 1 chamada — B intacto |

O teste permanente da suíte ("troca enfileirada após logout/login…") usa
troca-atrás-de-troca e assere o mesmo: ambas rejeitam `SESSION_CLOSED`,
`currentUser().companyId` de B preservado, `tb`/`rb` e **1** refresh. O
controle positivo ("troca enfileirada na mesma sessão…") assere 2 refreshes, o
segundo com o token **rotacionado** (`ra2`) e empresa `c2` — a fila normal não
regride.

**Mutação (rodada por mim):** removendo o bloco `if (epoch !== startEpoch)`, o
teste **24** falha (24 pass / 1 fail), como o engenheiro relatou. Restaurado.

## 3. `SESSION_CLOSED` não aparece cru na UI

O caminho já aprovado no `98185c0` continua valendo: `switchTo` converte o
erro em `{ok:false, code:"SESSION_CLOSED"}` (`company-switch.js:115-116`) e
`switchCompanyTenant` **não** chama `onRejected` para esse código
(`tenant/switch-company.js:53-54`). O `TenantSwitcher` não pinta o código; a
tela de login é a única transição. Nenhum ajuste de UI foi necessário.

## 4. Interação com `login`/`completeActivation` (P3)

`finishAuthentication` continua aplicando `applySession(payload)` **sem**
guarda de epoch (`auth-session.js:260-264`). Este PR não toca nisso; é o P3
antigo do parecer `98185c0`, teórico (não há caminho de UI para Sair enquanto
um login/ativação está em voo). Não piorou com o novo guard.

## 5. Tenant/RLS

Mudança só no cliente de sessão: nenhuma `queryKey`, cache, `tenant_id`, API ou
migração. Ao contrário, o guard **melhora** o isolamento entre sessões — a
troca enfileirada de A não consegue mais trocar a empresa da sessão B.

## 6. Suíte, gate e CSP (reexecutados)

- `node --test web/staging/*.test.mjs` → **127/127**, 0 falhas.
- `npm test` em `web/staging/app` → **56 node + 227 vitest (21 arquivos)**,
  exit 0.
- `npm run build` → **Gate de bundle: OK** — `home-app **40.036/41.000
  (folga 964 B)**`, `app 29.532/30.000`, `ativacao 31.773/33.000`,
  `ajuda 3.921/6.000`, `financeiro 86.982/90.000`, CSS 9.0/11.0; entry
  `app-FEJBQVG3.js`; CSP `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`
  **igual**.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3935 bytes gzip**.
- `git diff --check` limpo. O `auth-session.js` é script clássico (não entra no
  bundle); por isso o gate ficou idêntico ao do #227.

## 7. Lacunas (não bloqueiam)

1. **Teste permanente da variante real:** a suíte cobre troca-enfileirada-
   atrás-de-troca; o cenário que eu reproduzi (troca atrás de **refresh
   preventivo**) só está no meu ensaio descartável. O mesmo guard cobre os
   dois, mas vale transformar em teste permanente (P3).
2. **`refreshNow` enfileirado** atrás de outro refresh atravessando
   logout/login: o mesmo guard o alcança (o `doRefresh` enfileirado também
   checa o epoch), mas não há teste dedicado (P3).
3. **P3 antigo** de `login`/`completeActivation` sem epoch (acima).
4. Nada provado em navegador/hml para esta corrida — o Testador precisa
   induzir latência no refresh (o cenário não é fácil de reproduzir só
   clicando).

## 8. O que o Testador deve cobrir em hml

- Com latência/throttle no `POST /v1/auth/refresh`: trocar de empresa, Sair e
  entrar como B antes de a renovação responder → **a empresa de B não muda**,
  não aparece código cru e a sessão de B segue válida.
- Troca normal (sem logout no meio) continua trocando a empresa e usando o
  token rotacionado.
- Regressão do fluxo de sessão expirada/401 do #224/#227 (mensagem, tokens
  limpos) e CSP/console sem erros.

## 9. Publicação

**Liberada.** É client web (script clássico de sessão), sem API, Caddy,
migração ou dependência; gate local verde, CSP igual e o bundle inalterado em
relação ao #227. A CI do GitHub não é gate deste repositório (decisão do
Ronaldo, 06/12/2026).
