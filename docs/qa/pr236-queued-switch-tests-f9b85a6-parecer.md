# Parecer QA — PR #236 (testes permanentes da troca enfileirada atrás de `refreshNow` e do refresh preventivo)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-f9b85a6`,
  `node_modules` por junction). Branch `test/queued-switch-refresh`, commit
  **`f9b85a6f8fe96f8fd3e0a943ac6e0440e2ac6a4d`**, base `6186a1a`. Cartão
  **MdSXMd9j**. Data: 09/12/2026. **Não mesclei, não commitei, não publiquei.**
- **Escopo (`git diff --stat 6186a1a..f9b85a6`):** **1 arquivo, +119/−0** —
  só `web/staging/auth-session.test.mjs`. Nenhum código de produção, nenhum
  componente, nenhum catálogo, nenhum backend.

## Veredito: **APROVADO — merge liberado**

O PR é só teste permanente da fila da troca de empresa atrás de `refreshNow` e
do refresh preventivo, mais o controle positivo da fila normal. Rodei as
suítes, repeti a mutação da guarda de epoch e li os testes: os três exercitam o
caminho de verdade, não têm asserção vazia, a sessão B fica intacta e a mutação
derruba exatamente 24, 26 e 27 (a 28, controle positivo, passa). Nenhum código
de produção mudou. Não há P1 nem P2; só observações P3 de estilo de teste.

---

## 1. Escopo — só teste

`git diff --name-status 6186a1a f9b85a6` → `M web/staging/auth-session.test.mjs`
(único). As 119 linhas novas são três `test(...)` anexados ao fim do arquivo;
nenhum teste existente foi alterado ou removido. `git diff --check` limpo.

## 2. Suítes locais reexecutadas (números)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **130/130**, 0 fail (eram 127; +3) |
| `npm test` (app: check-ui-imports + node + vitest) | **62** node (0 fail) + **234** Vitest em **22** arquivos (0 fail) |
| `npm run build` | **Gate OK** — app 29,7/30,0; home-app **40,4/41,0** (folga ~600 B); ativação 31,9/33,0; ajuda 3,9/6,0; financeiro 87,2/90,0; CSS 9,0/11,0; entry `app-RLTVNO55.js` |
| `npm run help:check` | **HELP_OK: 31 páginas**, índice 3935 bytes gzip |
| CSP | `Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` — igual |

Bate com o relato do Engenheiro. Como só o teste mudou, bundle e gate são
idênticos ao commit anterior (sem código de produção novo).

## 3. Mutação da guarda de epoch (reproduzida)

Removi o bloco de `doRefresh` que rejeita a troca enfileirada quando o epoch
mudou (`auth-session.js:184-191`, comentário `9qdVmH9Q`), rodei
`node --test web/staging/auth-session.test.mjs` e restaurei com
`git checkout`.

Saída:

```
########## baseline auth-session.test.mjs ##########
# tests 28
# pass 28
# fail 0

########## mutacao: remove o bloco de epoch (linhas 184-191) ##########
bloco removido; ocorrencias restantes de "9qdVmH9Q": 0
node --test exit=1 (esperado !=0)
# tests 28
# pass 25
# fail 3
--- testes que falharam ---
not ok 24 - troca enfileirada apos logout/login nao troca a empresa da sessao B (9qdVmH9Q)
not ok 26 - MdSXMd9j: troca enfileirada atras de refreshNow nao age na sessao B
not ok 27 - MdSXMd9j: troca enfileirada atras do refresh preventivo nao age na sessao B
--- erro de cada falha (primeiras linhas) ---
not ok 24 - ... error: 'Missing expected rejection.'  code: 'ERR_ASSERTION'
not ok 26 - ... error: 'Missing expected rejection.'  code: 'ERR_ASSERTION'
not ok 27 - ... error: 'Missing expected rejection.'  code: 'ERR_ASSERTION'

########## restaurado? ##########
# tests 28
# pass 28
# fail 0
```

Confirmado: **26 e 27 falham sem a guarda e passam com ela**; a 28 (controle
positivo) passa nos dois cenários; a 24 (teste pré-existente da mesma guarda)
também cai. A falha é "Missing expected rejection" — sem o guarda a troca
enfileirada **resolve** em vez de rejeitar com `SESSION_CLOSED`; por leitura do
código, ela usaria o `refreshToken` de B (`getRefreshToken()` = `rb`) e o
`applySession` poria a empresa `c2` na sessão B.

## 4. Os três testes novos

### 4.1 Teste 26 — fila atrás de `refreshNow`
Login A (`ta`/`ra`/`ca`); `session.refreshNow()` dispara o refresh e fica preso
num gate (`releaseA`); `session.switchCompany("c2")` entra na fila; `logout()`;
`login("b")` (`tb`/`rb`/`cb`); `releaseA()`.

Asserções: `refreshing` rejeita `SESSION_CLOSED`; `queued` rejeita
`SESSION_CLOSED`; `currentUser().companyId === "cb"`; `getAccessToken() ===
"tb"`; storage `=== "rb"`; `refreshCalls` profundo igual a
`[{ token: "ra", companyId: null }]` (nenhum refresh com o token de B).

Não é asserção vazia: se o `refreshNow` não estivesse em voo, a troca não
entraria na fila, chamaria `refresh("ra","c2")` e o fake resolveria com
`companyId c2` — `assert.rejects` falharia.

### 4.2 Teste 27 — fila atrás do refresh preventivo
Clock e scheduler falsos; login A; `clock.advance(8 min)`; `scheduler.fireNext()`
dispara `preventiveRefresh()` de A e prende no gate; `switchCompany("c2")`
enfileira; `logout`/`login B`; `releaseA`; `await preventive`.

Asserções: `queued` rejeita `SESSION_CLOSED`; B intacto (`cb`, `tb`, `rb`);
`refreshCalls` só com o preventivo de A (`ra`, `null`). O caminho preventivo é
real (o callback do scheduler é o `preventiveRefresh`); se ele não fosse
agendado, a troca não enfileiraria e `assert.rejects` falharia.

### 4.3 Teste 28 — controle positivo da fila normal
Login A; `refreshNow()` preso; `switchCompany("c2")` enfileirada; `releaseA`;
aguarda os dois. Asserções: `refreshCalls.length === 2`; a segunda usa o token
**rotacionado** `ra2` (não o `ra` antigo) e `companyId "c2"`; a empresa final é
`c2`. É o controle positivo legítimo: prova que a guarda de epoch **não**
bloqueia a fila da mesma sessão.

## 5. Sessão B intacta nas asserções

Nos dois testes de expiração: empresa `cb`, access token `tb`, refresh token
`rb` em storage e `refreshCalls` sem nenhuma chamada com o token de B. O
`logout` limpa `refreshInFlight` e o `login` de B não dispara refresh, então a
única chamada é a de A (`ra`, sem empresa). Cobertura adequada.

## 6. Achados

- **P1:** nenhum. Não há caminho crítico sem teste novo nem teste que passe
  por motivo errado.
- **P2:** nenhum bloqueante.
- **P3 (cosmético, não bloqueia):**
  1. No teste 27, `clock.advance(8 * 60 * 1000)` **não é o que dispara** o
     `fireNext()`: o scheduler falso chama `handle.fn()` independentemente do
     relógio. O atraso de 8 min já é verificado por um teste existente
     (`scheduler.pending[0].ms`), então não há perda de cobertura; a linha é
     apenas decorativa.
  2. No teste 28, o fake de `refresh` devolve `user: { id: "b", ... }` também
     para a troca de A. O teste só afirma `companyId`; um bug que aplicasse o
     usuário errado não seria pego. Sugestão: devolver `id: "a"` e afirmar
     `currentUser().id === "a"`.
  3. Em 26/27, o `assert.deepEqual(refreshCalls, [...])` já garante "uma única
     chamada, a de A"; um `assert.equal(refreshCalls.length, 1)` antes daria
     mensagem de falha mais direta (opcional).
  4. O comentário novo ("sem a guarda, a troca de A acorda com o token de B e
     muda a empresa de B") está correto e é o que a mutação demonstra.

## 7. O que não foi provado

- Comportamento em hml: o PR não muda produção; o comportamento em hml é o
  mesmo de `023e811` (já coberto pelo parecer do PR #233). Não há o que
  publicar por este PR.
- No mutante, a mudança de empresa de B não foi logada porque a primeira
  asserção (`assert.rejects`) falha antes; a conclusão "empresa de B mudaria"
  vem da leitura do caminho (`getRefreshToken()` → `rb` → `applySession`).
- A mutação foi local e restaurada (`git status` limpo; 28/28 de novo).

## 8. Liberação

- **Merge:** liberado. É só teste; não altera comportamento nem bundle.
- **Publicação em hml:** não se aplica a este PR (nenhum código de produção
  mudou). Se entrar junto com o #233, vale o roteiro daquele parecer.
- Nada foi mesclado, commitado ou publicado; worktree removido.
