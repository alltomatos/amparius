# Parecer QA — tela de detalhe de usuário (web)

- **Repo:** worktree `D:\dev\amparius-web-user-detail`. Branch
  `feat/web-user-detail`, commit `3525462`, sobre `feat/identity-user-detail`
  (`c92bf2d`, API já aprovada, inclui o teste de `groups: []` que eu havia
  apontado como lacuna no parecer anterior — resolvido). Cartões Trello
  `H9LmIIHA`/`KicFpqpU`. Só leitura, sem commit meu, sem merge, sem deploy.
- **Escopo (confirmado por `git diff --stat`):** `web/staging/app/src/app.js`
  (+3), `AccessAdmin.jsx` (+71/-2), `access-lifecycle.pt-BR.json`/`es-419.json`
  (+16 cada), `tests/access-admin.test.jsx` (+68), `tests/i18n-catalog.test.mjs`
  (+13). 6 arquivos, nada fora disso.

## Veredito: APROVADO COM RESSALVAS

## 1. "Ver detalhes" por linha, campos, grupos com empresa

`UserDetailModal`/`UserDetail` (`AccessAdmin.jsx:326-369`) adiciona o botão
por linha (`UserList`, visível só com `user:read`), abre modal com
`useRead(model, "/users/"+id)` — query própria por usuário (ver §5). Exibe
nome, e-mail, status (reaproveitando `statusLabel`), `version` e a lista de
grupos. Para cada grupo, `linkCompanyLabel` resolve o nome real da empresa
pela lista já carregada no seletor (`model.ctx.switcher.listCompanies()`,
sem chamada de rede nova) e cai em ordem para os três estados pedidos:
`companyId` nulo → "Todas as empresas" (catálogo); `companyId` resolvido →
nome real (ex. "Original Ltda"); não resolvido e igual à empresa ativa →
"Empresa ativa"; não resolvido e diferente → "Outra empresa". Confirmado
pelo teste novo "abre o detalhe com nome, grupos, empresa do vínculo e
vínculo global", que testa as três variações numa única renderização.

## 2. Estados carregando/vazio/404/403/erro

- **Carregando:** `query.isPending` → `<p role="status">Carregando
  detalhes…</p>` — testado.
- **Vazio:** `links.length ? ... : <p role="status">Sem grupos
  vinculados.</p>` — testado ("mostra carregamento e o estado vazio de
  grupos").
- **404:** distingue por `error.status === 404 || error.code ===
  "USER_NOT_FOUND"`, mostra mensagem localizada e **só nesse caso** oferece
  "Recarregar a lista" (`client.invalidateQueries({queryKey: model.key})`)
  — testado, inclusive contando que a listagem só é rechamada depois do
  clique (1 chamada antes, 2 depois).
- **403/outros erros:** cai em `accessError(query.error)` (helper
  pré-existente, não tocado) e **não** mostra o botão de recarregar lista —
  testado explicitamente ("distingue 403 e oferece nova tentativa sem
  recarregar a lista"), com "Tentar novamente" (`query.refetch()`) sempre
  presente.

Comportamento bate exatamente com o brief (404 oferece recarregar lista,
403/erro genérico não).

## 3. Foco e Escape

Testado: ao abrir, o foco fica dentro do diálogo
(`dialogElement.contains(document.activeElement)`); ao apertar Escape, o
foco retorna ao botão "Ver detalhes de Pessoa Exemplo" que abriu o modal —
mesmo padrão já aprovado para o modal de redefinição de senha (reaproveita
o componente `Modal`/`Dialog` existente, não reimplementa).

## 4. pt-BR / es-419

Todas as 16 chaves novas (`access.detail.*`, `access.error.USER_NOT_FOUND`)
existem nos dois catálogos, sem nenhum texto estático fora deles — verifiquei
lendo o diff completo dos dois JSONs e o JSX (nenhuma string em português
hardcoded nos novos trechos). O teste novo em `i18n-catalog.test.mjs`
("os catálogos do RBAC têm as mesmas chaves e parâmetros") automatiza essa
conferência: compara as chaves dos dois arquivos e, para cada uma, que os
parâmetros `{name}` etc. coincidem — isso resolve de vez, para este módulo,
o problema de paridade que eu tinha apontado manualmente na revisão do reset
de senha (ali não havia teste automatizado, só inspeção).

## 5. Reaproveitamento de estado entre usuários abertos em sequência

`useRead` usa `queryKey: [...model.key, path]`, e `path` inclui o id do
usuário (`"/users/" + user.id`) — cada usuário tem uma chave de cache
TanStack Query **distinta**; abrir o detalhe de A e depois de B nunca lê o
cache de A, porque as chaves são diferentes (confirmado por leitura de
`readOptions`, `AccessAdmin.jsx:59-65`, código pré-existente reaproveitado,
não novo). Não há teste automatizado específico desse cenário sequencial
(abre A, fecha, abre B, confirma que não aparece o nome/grupos de A) — é uma
lacuna de teste, mas de risco baixo: a garantia vem da arquitetura de chave
de cache já usada em todo o módulo, não de uma lógica nova e frágil.

## 6. `app.js` — cache do seletor em `__cwCtx.switcher` (risco levantado no brief)

Diff real: `window.__cwCtx.switcher = window.__cwSwitcher;` dentro de
`useBootstrap()` (`app.js:116-119`), guardado por `if (!window.__cwCtx)` —
ou seja, só roda na primeira vez que `window.__cwCtx` é criado nesta aba.

- **Troca de empresa:** `company-switch-ui.js:139` já faz
  `windowRef.location.reload()` em `onSwitched` — recria `window.__cwCtx`
  (e o switcher) do zero. Sem risco de cache cruzado aqui.
- **Logout → login na mesma aba, sem recarregar a página:** confirmei por
  leitura de código que `handleLogout` (`AuthenticatedApp.jsx:116-119`) só
  chama `ctx.session.logout()` e dispara `onLoggedOut`, que em `app.js:83-87`
  apenas faz `setAuthenticated(false)` e muda o hash — **não** há
  `location.reload()` nem recriação de `window.__cwCtx`. Isso significa que
  `window.__cwSwitcher` (e seu array `companies` em memória) **sobrevive**
  a um logout seguido de novo login na mesma aba, porque o guard `if
  (!window.__cwCtx)` impede recriação. **Esse comportamento já existia antes
  deste diff** — `window.__cwSwitcher` já era criado uma única vez sob o
  mesmo guard; a mudança de hoje só também copia essa mesma referência para
  dentro de `ctx.switcher`, tornando a leitura (antes invisível na UI)
  agora visível via `companyName()`.
- **Risco real de vazamento entre tenants:** baixo, não zero. Os ids de
  empresa são UUIDs — a chance de o UUID de uma empresa do tenant antigo
  colidir com o de uma empresa do tenant novo é desprezível, então o cenário
  prático não é "mostrar o nome errado de uma empresa real de outro
  tenant", e sim a lista ficar desatualizada até alguém reabrir o seletor de
  empresa (que chama `loadCompanies()` de novo) — nesse intervalo,
  `companyName()` simplesmente não encontra o id e cai no fallback
  "Empresa ativa"/"Outra empresa", que é seguro (não é dado de outro
  tenant, só um rótulo genérico).
- **Não é regressão desta fatia** — é uma lacuna de ciclo de vida do
  `__cwCtx`/`__cwSwitcher` já presente no app antes deste commit, que esta
  fatia apenas torna parcialmente visível. Registro como ressalva, não
  bloqueio: recomendo ao Líder abrir um débito técnico separado para
  recriar `__cwCtx` (ou ao menos recarregar `companies`) no logout, em vez
  de consertar isso dentro desta fatia de detalhe de usuário.
- **Teste de entrada congelada** (`entry-frozen.test.mjs`) continua
  protegendo o que se propõe: ele só verifica import estático vs.
  `import()` dinâmico em `src/app.js`/`Login.jsx`; o diff de hoje não
  adiciona import nenhum, só uma atribuição em tempo de execução dentro de
  `useBootstrap()` — reexecutei esse arquivo de teste (dentro da suíte
  `node --test`, ver §7) e ele passa normalmente.

## 7. Testes e build reexecutados localmente (evidência própria)

No worktree `D:\dev\amparius-web-user-detail` (já com `node_modules`
instalado):

```
npx vitest run tests/access-admin.test.jsx
 -> Test Files 1 passed (1) / Tests 35 passed (35)

npm test (web/staging/app) — node --test + vitest
 -> node --test: 52 pass / 0 fail
 -> vitest: Test Files 18 passed (18) / Tests 202 passed (202)

node --test (web/staging, raiz)
 -> tests 160, pass 154, fail 6

npm run build (web/staging/app)
 -> Gate de bundle: OK
    app 29.4/30.0 | home-app 39.7/40.0 | ativacao 31.5/33.0 | ajuda 3.8/6.0 |
    financeiro 87.0/90.0 | CSS 8.9/11.0

npm run help:check
 -> HELP_OK: 31 páginas, índice 3920 bytes gzip, desktop validado pelo manifesto.
```

As 6 falhas em `node --test` na raiz de `web/staging` são as mesmas 6
ambientais/pré-existentes já documentadas nos pareceres anteriores desta
fatia (alias `@/`, duplicação de módulo entre Vitest/`node --test` no
Windows) — reconfirmei pelos nomes, idênticos aos relatados antes; não são
regressão desta branch. O total subiu de 159 para 160 nessa raiz porque
`i18n-catalog.test.mjs` ganhou um `test()` novo, contado nessa suíte.

## Lacunas

- Sem teste automatizado para "abrir o detalhe do usuário A, fechar, abrir
  o detalhe do usuário B, confirmar que não aparece nome/grupo de A" —
  risco baixo (chave de cache já distingue por id), mas não está provado
  por teste (§5).
- Ciclo de vida de `__cwCtx`/`__cwSwitcher` não recria o cache de empresas
  em logout→login sem reload de página — pré-existente, exposto (não
  criado) por esta fatia; registrar como débito técnico separado (§6).
- Nenhuma ação (editar, redefinir senha, revogar) a partir do modal de
  detalhe — por desenho, é só leitura; bate com o que já tinha sido
  acordado no parecer da API.

## Não verificado por mim (fica para o Testador em hml)

- Renderização real em navegador e em hml.
- Captura de tráfego de rede confirmando que o seletor de empresa realmente
  não dispara nova chamada ao abrir o detalhe (concluí isso por leitura de
  código — `listCompanies()` só lê o array em memória — não por inspeção
  manual de rede).
- Cenário real de logout→login trocando de tenant na mesma aba sem reload,
  para confirmar na prática o comportamento descrito em §6 (UUIDs tornam
  isso difícil de reproduzir deliberadamente, mas um teste manual com dois
  tenants de teste reais seria a prova definitiva).
