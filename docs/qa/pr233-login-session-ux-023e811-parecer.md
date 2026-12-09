# Parecer QA — PR #233, reexame no head `023e811` (login/sessão: R1–R5)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-023e811`,
  `node_modules` por junction). Branch `fix/login-session-ux`, head
  **`023e81180c7705c54b3132b64000a3d4b9bb7a12`** (sobre `18ddab2`), base
  `c23da68`. Cartões **D745hd8w**, **cDFTWQLq**, **gntFjdb1**. Data: 09/12/2026.
  **Não mesclei, não publiquei.**
- **Escopo (`git diff --stat c23da68..023e811`):** 13 arquivos, +345/−38 — só
  `web/staging/app` (7 em `src`, 5 em `tests` + 1 arquivo de catálogo novo).
  Nenhum módulo Go/Rust, API, Caddy, migração, RLS, storage ou budget.
- Diff do head sobre o `18ddab2`: 10 arquivos, +166/−32 (os cinco itens R1–R5).

## Veredito: **APROVADO COM RESSALVAS — merge e publicação em hml liberados**

Os cinco itens do parecer anterior estão fechados e **reproduzidos por mim**:
R1 com a decisão do §3.3 (URL vai para `#/`, rota em memória, login volta a ela),
R2 (faixa some no envio pendente), R3 (SESSION_CLOSED silencioso no seletor),
R4 (faixa no idioma da tela da sessão) e R5 (comentários). As suítes passam, as
cinco mutações caem, o catálogo tem paridade e o gate de bundle/CSP está dentro.
As ressalvas que restam são baixas e de cobertura/folga, não de comportamento:
a "cola" do `app.js` (variável de módulo) não é exercitada por teste (só as
funções puras), e o fluxo `app` ficou a 300 B do teto.

---

## 1. Testes locais reexecutados (números)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **127/127**, 0 fail |
| `npm test` (check-ui-imports + node + vitest) | **62** node (0 fail) + **234** Vitest em **22** arquivos (0 fail) |
| `npm run build` | **Gate OK** — app **29,7/30,0**; home-app **40,4/41,0** (folga **~600 B**); ativação 31,9/33,0; ajuda 3,9/6,0; financeiro 87,2/90,0; CSS 9,0/11,0; entry `app-RLTVNO55.js` / `app-b276f4471d1d.css` |
| `npm run help:check` | **HELP_OK: 31 páginas**, índice 3935 bytes gzip |
| CSP | `Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` — **igual** à base |

Bate com o relato: 62 node = 56 + 5 de `login-redirect` + 1 de catálogo; 234
Vitest = 232 + 1 do envio pendente + 1 do SESSION_CLOSED.

## 2. R1 — decisão do §3.3 e o que foi implementado

O desenho `docs/design/auth-01d-telas-login.md` §3.3 diz: guardar a rota de
destino **em memória de navegação** (não em querystring) e, após o login,
redirecionar para a rota original; §1.7 reforça "returnTo guardado só em memória
de navegação". O commit implementa exatamente isso:

- `login-redirect.js` (puro): `expiryNavigation(hash) → { redirectTo: "#/",
  destination: destinationAfterLogin(hash) }` e `loginDestination(saved,
  current)` (usa `saved` quando não vazio; senão `current`), ambos passando por
  `destinationAfterLogin`, que só aceita `#/...`. `destinationAfterLogin`
  permanece intacto.
- `app.js`: `savedLoginDestination` é **variável de módulo** (não storage);
  `onSessionExpired(locale)` guarda o destino, guarda o idioma, marca a expiração
  e manda a URL para `redirectTo` (`#/`); `onAuthenticated` faz
  `location.hash = loginDestination(saved, location.hash)` e limpa o destino;
  `onLoggedOut` limpa e manda para `#/`.

Verificação com rotas reais (fora do teste, executado por mim):

| Hash na expiração | `redirectTo` | destino | login volta a |
|---|---|---|---|
| `#/m/financeiro/parcelas?id=t1&tab=2` | `#/` | a própria rota | **a própria rota (aba+param)** |
| `#/cadastros/usuarios` | `#/` | a rota | a rota |
| `#/settings/navigation` | `#/` | a rota | a rota |
| `#recuperar` (âncora) | `#/` | `#/home` | `#/home` |
| `https://exemplo.test/fora` | `#/` | `#/home` | `#/home` |
| `#/home` / `#/` | `#/` | `#/home` | `#/home` |

- **Só rota interna:** âncora e URL externa caem em `#/home`; nada navega para
  fora.
- **Não vai para storage:** a rota vive em `let savedLoginDestination` no módulo;
  o diff não usa `localStorage`/`sessionStorage`/`indexedDB` para ela.
- **Limpa no Sair:** `onLoggedOut` zera o destino; `loginDestination(null, "#/")`
  = `#/home`. **Sair + entrar cai em `#/home`** (teste "R1: Sair nao deixa
  destino guardado…").
- **Expiração em módulo com aba/param:** preservada (tabela acima).
- A URL vai para `#/` ao expirar e o login volta à rota guardada — **não** é
  `#/home` no caso de expiração em módulo.

## 3. As cinco mutações (aplicadas e restauradas)

| Mutação | Alvo | Resultado |
|---|---|---|
| **R1a** `expiryNavigation` devolvendo o próprio hash | `tests/login-redirect.test.mjs` (node) | **falha 2/8** — "manda a URL para a raiz" e "home/raiz guarda a home" |
| **R1b** `loginDestination` ignorando o destino guardado | `tests/login-redirect.test.mjs` | **falha 1/8** — "depois do login volta para a rota guardada" |
| **R2** sem `setShowExpired(false)` no envio | `tests/login.test.jsx` | **falha 1/11** — "a faixa some já no envio pendente" |
| **R3** `SESSION_CLOSED` com mensagem | `tests/tenant-switch.test.jsx` | **falha 1/15** — "SESSION_CLOSED continua silencioso no seletor" |
| **R4** faixa via `t()` do catálogo carregado | `tests/login.test.jsx` | **falha 1/11** — "usa o catálogo do idioma ativo" |

Cada teste cai exatamente com a sua mutação; nenhuma passa "de carona".

## 4. R2, R3 e R4 — como foram fechados

- **R2:** novo teste com `session.login` em promise pendente: clica em Entrar,
  **antes da resposta** a faixa já não está (o `setShowExpired(false)` do
  `submit` é exercitado); ao rejeitar, só "E-mail ou senha incorretos.".
- **R3:** o teste novo usa `switchTo` que **lança** `SESSION_CLOSED` (o caminho
  do `catch` do componente), confirma `role=alert` ausente, texto cru ausente e
  o seletor de volta na empresa A. O caminho de `switchCompanyTenant` que
  suprime `onRejected` continua coberto pelo teste (k) anterior.
- **R4:** a faixa usa `SESSION_EXPIRED_COPY` imediato (`locales/session-expired.js`)
  pelo `locale` do contexto; o teste força `navigator.language = "pt-BR"` e
  `Language.Provider` `es-419` com `messages: {}`, exige espanhol e **proíbe**
  português. O novo teste de catálogo compara o mapa com
  `login.pt-BR.json`/`login.es-419.json` (sem drift).

## 5. Catálogo e login anônimo (R4 não quebrou)

- Paridade: `login.pt-BR` 33 × `login.es-419` 33, sem chave faltando/sobrando;
  `shell.pt-BR` 51 × `es-419` 51, idem. Nenhuma chave nova sem par (o head não
  mexe nos JSONs; o mapa imediato tem pt/es e é amarrado por teste).
- Login direto (sem expiração): `sessionLocale` nulo → `AnonymousLogin` usa
  `navigator.language`, como antes. Expiração: `sessionLocale` = idioma da tela
  da sessão (preferência carregada), propagado do `AuthenticatedApp` ao
  `app.js`; a faixa aparece nesse idioma de imediato. O restante da tela ainda
  carrega o catálogo em `import()` (um frame em pt-BR é possível; a faixa não).
- `document.documentElement.lang` acompanha o locale.

## 6. Nada além de R1–R5 mudou

- Diff só em `web/staging/app` (componentes, `app.js`, `login-redirect.js`,
  `locales/session-expired.js`, testes). **Sem** backend, tenant, `queryKey`,
  storage novo ou `budgets.json` (teto intocado).
- Nenhum teste removido (`git diff --diff-filter=D` vazio), nenhum `.only`,
  `.skip` ou `.todo`; a asserção do catálogo ficou **mais estrita** (proíbe o
  texto em português no caso es).
- `git diff --check c23da68..023e811` **limpo** (exit 0).
- CSP **igual** à base (mesmo sha do `Select`); nenhum estilo/script inline novo.
- Bundle dentro do teto; **atenção:** o fluxo `app` ficou em **29,7/30,0**
  (folga 0,3 KB) e o `home-app` em **40,4/41,0** (0,6 KB). O PR não mexeu no
  teto, mas o `app` agora é o mais apertado.

## 7. Ressalvas (baixas, não bloqueiam)

- **Cobertura da cola:** as funções puras de `login-redirect.js` estão testadas
  (e as mutações R1a/R1b caem), mas a fiação do `app.js` (variável de módulo,
  `onSessionExpired`/`onAuthenticated`/`onLoggedOut`) **não é exercitada por
  teste** — `app.js` renderiza no import e nenhum teste o monta. Um erro de
  cola (trocar `redirectTo`/`destination`, esquecer o clear no Sair) não seria
  pego. A inspeção está correta; sugiro extrair um pequeno helper testável ou um
  teste de integração do `App` como follow-up.
- **`app` a 300 B do teto:** qualquer próximo acréscimo no bundle de login pode
  estourar; revisar `budgets.json` antes, não neste PR.
- **Reload na tela de login expirada:** a rota guardada é memória de módulo,
  então um reload a perde e o login cai em `#/home`. É o desenho do §3.3
  ("nunca storage"), mas o Testador deve saber.
- **Expiração antes da preferência carregar:** se o 401 chegar antes de
  `ui-preference`, `language.locale` ainda é pt-BR e a faixa sai em pt. Janela
  estreita.
- **`savedLoginDestination` não é limpo no fluxo de ativação:** um login por
  ativação deixa o destino antigo guardado; ele é sobrescrito na próxima
  expiração ou limpo no Sair — inofensivo, mas vale o `= null` no sucesso da
  ativação por simetria.
- **Rótulos do login anônimo** (fora a faixa) carregam por `import()`; um frame
  em pt-BR é possível antes do catálogo es. Pré-existente.

## 8. Roteiro de hml — **muda**

1. **Sessão expirada:** logar, abrir um módulo com aba/param (ex.:
   `#/m/financeiro/aprovacoes` ou `#/m/financeiro/parcelas?id=…`), forçar 401.
   Confirmar: nenhum painel de erro pisca; **URL vai para `#/`**; faixa no
   idioma da tela (testar com UI es-419 e browser pt-BR); e-mail preenchido.
   **Após login, volta à rota do módulo (com aba/param), não a `#/home`.**
2. **Sair + entrar:** confirmar que cai em **`#/home`** (o Sair limpa o
   destino).
3. **Reload** na tela de login expirada: confirmar que o destino se perde e o
   login cai em `#/home` (esperado, memória de módulo).
4. **Deep link deslogado:** abrir `#/m/...` sem sessão e entrar → deve voltar à
   rota (o hash é preservado).
5. **Faixa no envio:** senha errada → a faixa some já no clique, sobra só
   "E-mail ou senha incorretos.".
6. **COMPANY_NOT_ALLOWED:** empresa sem acesso → mensagem amigável, sem código
   cru, seletor/dados na empresa A; repetir em es-419.
7. **Saúde:** sem 5xx, sem erro JS, CSP inalterada.

## 9. O que não foi provado

- Navegador/hml (tudo local); o reset e a volta ao destino não são exercitados
  por teste de integração do `App` — só pelas funções puras e por inspeção.
- Expiração real com preferência es-419 carregada e navegador pt (o teste injeta
  o contexto; não sobe o app).
- REFRESH_INVALID/TENANT_MISMATCH com servidor real (só `switchTo` mockado).
- Reload/restauração de sessão com a rota em memória (por definição, não
  persiste).

## 10. Liberação

- **Merge:** liberado.
- **Publicação em hml:** liberada, com o roteiro do item 8 (o passo 1 muda em
  relação ao parecer anterior: a URL vai para `#/` e o login volta ao módulo).
- **Follow-up sugerido (não bloqueia):** teste da fiação do `App` e revisão do
  teto do fluxo `app` (29,7/30,0) antes do próximo acréscimo.
- Nada foi mesclado, publicado ou executado contra a VPS.
