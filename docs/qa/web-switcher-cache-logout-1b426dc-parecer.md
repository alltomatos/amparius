# Parecer QA — cache do seletor de empresa no logout (QugfqMz2)

- **Repo:** worktree `D:\dev\amparius-web-switcher-logout`. Branch
  `feat/web-switcher-cache-logout`, commit **`1b426dc`**, base `origin/main`
  `97dc2fb`. Cartão `QugfqMz2`. Branch publicada
  (`origin/feat/web-switcher-cache-logout` = `1b426dc`). Só leitura, sem
  commit meu, sem merge, sem deploy.
- **Escopo (`git diff --stat`):** 4 arquivos, +125/−2 —
  `web/staging/company-switch.js` (+14/−2), `AuthenticatedApp.jsx` (+4),
  `tests/switcher-session.test.jsx` (+74, novo) e
  `web/staging/company-switch.test.mjs` (+33). `git diff --check` limpo; sem
  migração, dependência ou mudança de contrato de API.

## Veredito: APROVADO COM RESSALVAS

O defeito real (a lista de empresas da sessão anterior sobrevivia ao logout na
mesma aba) está corrigido do jeito certo: `reset()` limpa a lista **e** avança
uma geração, e o logout do app chama `reset()`. A corrida está coberta e as
mutações provam os testes. As ressalvas são de robustez em caminho de erro,
de cobertura (o teste prova o estado do controlador, não um vazamento visível)
e de um caminho futuro de fim de sessão que precisa do mesmo reset (§3).
Nada bloqueia a publicação.

## 1. O que o diff faz

- `company-switch.js`: `loadCompanies` captura `generation` antes do `await`;
  se a geração mudou durante a chamada, **descarta a resposta** e devolve a
  lista atual (`:58-64`). `reset()` incrementa a geração e zera `companies`
  (`:70-75`) e passa a ser exportado junto com `loadCompanies`,
  `listCompanies` e `switchTo` (`:115`).
- `AuthenticatedApp.handleLogout` (`:115-123`) chama `switcher?.reset?.()`
  antes de `resetTenantSession()` e `ctx.session.logout()`.
- Testes: `switcher-session.test.jsx` usa o **controlador real** de
  `web/staging/company-switch.js` (o mesmo que a página carrega como script
  clássico), faz logout A → login B sem reload e confere a lista e o select;
  `company-switch.test.mjs` cobre `reset` isolado e a resposta em voo que não
  pode repovoar.

**O reset chega à produção?** Sim. `src/tenant/switch-controller.js:5-8` apenas
devolve `windowRef.AmpariusCompanySwitch.createCompanySwitch(...)`, ou seja, o
`switcher` recebido por `AuthenticatedApp` é a própria instância que ganhou
`reset`. `app.js:113-125` cria essa instância **uma vez** em
`window.__cwSwitcher` e a reutiliza entre logout e login na mesma aba — é
exatamente por isso que o cache sobrevivia. O deploy copia o
`web/staging/company-switch.js` novo para `app/`
(`deploy/staging/prepare-preview.sh:50-52`); não há cópia divergente no repo.

## 2. Isolamento e coerência com o ADR 0052

A lista é só em memória (critério (e) do desenho do seletor), o que está de
acordo com o ADR 0052 (proibido cache de empresa em `localStorage`/
`IndexedDB` sem escopo; memória não persiste). O ADR exige `cancelQueries()` +
`clear()` na troca e no logout para o cache do TanStack — isso continua sendo
feito por `resetTenantSession()` (`src/tenant/switch-company.js:69-72`), que o
logout chama logo depois. O diff acrescenta a peça que faltava: o cache do
seletor não é do TanStack e não era limpo.

Observação de documentação: o ADR 0052, linha 75, diz "`company-switch.js` não
muda" ao tratar do par de limpeza do cache de queries. O arquivo agora muda
(API aditiva `reset` + geração), sem contrariar a decisão; vale um ajuste de
redação quando o ADR for tocado, não é bloqueio.

## 3. Outros caminhos de fim de sessão (ponto (1) do briefing)

Levantei todos no código do app:

| Caminho | Encerra a sessão no app? | Precisa de `reset()`? |
|---|---|---|
| Botão **Sair** (`AppShell` → `handleLogout`) | Sim | **Sim — coberto** |
| Expiração / refresh inválido (`REFRESH_INVALID`, `REFRESH_REUSE_DETECTED`) | **Não** — `auth-session.js:122-138` faz `clearSession()` e chama `onSessionExpired`, mas o app **não passa** esse callback (`session.js:35` cria a sessão só com `clientAPI`); `onSessionExpired` só é ligado na página legada (`login.js:29`) | Hoje não há transição para login, então não há novo ponto. **Se essa tela for ligada no app, o caminho precisa chamar `reset()` + `resetTenantSession()`** — senão o mesmo defeito volta |
| 401/403 de rota autenticada | Não — `authorizedFetch` não reage e nenhum componente chama `logout()` (só `AuthenticatedApp:121` chama) | Nada a fazer hoje; mesmo alerta do item acima se virar logout global |
| Troca de empresa (`switchTo`) | Não (mesma sessão/usuário, só muda empresa) | **Não** — `GET /v1/companies` é a lista de vínculos do usuário e não muda na troca; o cache de queries é limpo por `switchCompanyTenant` (ADR 0052) |
| Reload / bfcache | Sim (página nova) | Não — memória recriada; `bfcache-reload.js` recarrega após deploy |
| Outra aba | Não (token em memória por aba) | Não |
| Páginas legadas (`index.html`/`login.html` com `company-switch-ui.js`) | Navegação de página (login.js:166-169) | Não — documento novo; legado em substituição |

Conclusão do item (1): **hoje o único caminho in-app de fim de sessão é o
botão Sair, e ele está coberto.** O risco real é de evolução: o app trata a
expiração como "tokens limpos, tela continua", o que deixa o usuário em estado
zumbi (401 em tudo) até clicar Sair ou recarregar — problema pré-existente, não
deste commit. Recomendo, quando a tela de sessão expirada entrar no app,
extrair um `encerrarSessaoLocal()` único (reset do switcher + limpeza do cache
de queries + estado não autenticado) e usá-lo no Sair e na expiração.

## 4. A corrida geração / `loadCompanies` (ponto (2))

- `reset()` durante um `loadCompanies` em voo: a resposta antiga vê
  `current !== generation` e é descartada (`:59-61`) — não repovoa.
- Resposta chegando **antes** do reset: `reset()` zera a lista em seguida.
- Dois `loadCompanies` na **mesma** geração (sem reset no meio): o último a
  resolver escreve por cima (não há número de sequência por chamada). É
  comportamento pré-existente e de risco baixo, porque as duas respostas são
  do mesmo usuário/tenant (a lista de empresas do vínculo não muda entre
  chamadas); não há vazamento entre sessões.
- O `loadCompanies` descartado devolve `companies.slice()` (vazio após o
  reset); quem chamou é a tela da sessão anterior, que desmontou — não há
  render com dado errado.
- `reset()` não cancela a requisição HTTP (só a invalida); um GET em voo
  termina e é descartado. Aceitável.

## 5. Mutações (ponto (3)) — todas pegas

| Mutação | Resultado |
|---|---|
| Remover `switcher?.reset?.()` de `handleLogout` | `switcher-session.test.jsx` **falha**: `expected [ {id:'company-a'…} ] to deeply equal []` |
| Remover a guarda `if (current !== generation) return …` | `company-switch.test.mjs` **falha** no caso "resposta de load iniciada antes do reset não repovoa o cache" |
| Remover `generation += 1` do `reset()` (mantendo a limpeza) | o mesmo caso **falha** — a resposta antiga repovoa |

Arquivos restaurados depois; `git status` limpo.

## 6. Testes reexecutados (local, sem CI)

- `npx vitest run tests/switcher-session.test.jsx` → **1/1**.
- `npm test` (app) → **207 vitest (19 arquivos) + 52 node**, exit 0.
- `node --test *.test.mjs` em `web/staging` → **113/113** (inclui os 9 de
  `company-switch.test.mjs`).
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app 39.7/40.0`, `ativacao 31.5/33.0`, `ajuda 3.8/6.0`,
  `financeiro 87.0/90.0`, CSS 8.9/11.0 KB; CSP
  `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3919 bytes gzip**.
- `node --test` **sem argumentos** em `web/staging` descobre também
  `app/tests/*` e dá 162/156 com 6 falhas; são **artefato de diretório**: os
  testes do app resolvem alias/`components.json` a partir de `app/` e passam
  **52/52** no `npm test`. Não são regressão deste commit (mesmo padrão já
  registrado em pareceres anteriores).

Bate com o relato do Frontend (207+52 / 113 / gate / HELP_OK).

## 7. Lacunas e ressalvas (ponto (4))

1. **O teste prova o controlador, não um vazamento visível.** O `TenantSwitcher`
   recarrega a lista ao montar (`TenantSwitcher.jsx:40-53`), então sem o reset
   a tela de B acabaria mostrando B de qualquer forma; o que o teste pega é
   `listCompanies()` não vazio depois do logout. Isso é exatamente o que o
   cartão quer (nenhum consumidor lê empresas de A depois do logout), mas vale
   registrar o alcance: o consumidor sensível é o detalhe de usuário, que
   resolve nome de empresa por `ctx.switcher.listCompanies()` — sem o reset,
   um vínculo de A poderia ser rotulado com nome de A no primeiro instante
   (IDs são UUID, então na prática cai no fallback "Empresa ativa"/"Outra
   empresa"). O risco é de higiene/exposição, não de ação.
2. **Robustez da ordem no logout:** `reset()` acontece **antes** de
   `resetTenantSession()` (que faz `import()` dinâmico). Se esse import falhar
   (deploy com chunk novo), `handleLogout` rejeita e o usuário continua
   autenticado **com a lista de empresas vazia** — antes da correção ele
   continuaria com a lista. Sugiro `try/finally` ou resetar após a limpeza
   bem-sucedida, garantindo `ctx.session.logout()` e `onLoggedOut()`.
3. **Sem teste do logout com `loadCompanies` em voo no nível de UI** (o caso
   existe no teste de unidade do módulo, não no teste de sessão). Cobre o
   risco principal, mas não a integração.
4. **`switchTo` em voo + Sair:** o refresh da troca pode resolver depois do
   `logout()` e `applySession` reaplicar tokens numa sessão já encerrada
   (`auth-session.js:169-172`). É **pré-existente** (não introduzido aqui) e
   fora do escopo do cartão; registro como risco separado para o dono de
   autenticação avaliar.
5. **Fidelidade do teste:** ele reaproveita a instância criada com a sessão
   fake de A ao "logar" B — em produção a instância também é a mesma, mas a
   `session` real é a mesma objeto que passa a devolver B; no teste a
   `session` do switcher continua devolvendo A. O select de B vem de
   `activeCompanyId`/`currentCompanyId` do `ctx` novo, então o teste passa
   pelo motivo certo; não é defeito, é limite do dublê.

## 8. Não provado (Testador em hml)

- Logout A → login B na **mesma aba real**, com captura de rede: nenhuma
  empresa de A no select nem em `/v1/companies` reaproveitada.
- Detalhe de usuário aberto logo após o login B (antes do seletor recarregar):
  rótulos de empresa corretos, sem nome de A.
- Voltar/avançar do navegador e abas múltiplas.
- Caminho de expiração de sessão (hoje sem transição no app).

## 9. Publicação

Pode ir para hml via CI/CD: gate local verde, branch publicada, sem migração,
sem contrato novo, sem dependência. A CI do GitHub não é gate deste repositório
(decisão do Ronaldo, 06/12/2026) — apenas registro que o commit está no remoto.
