# Parecer QA — RBAC/Acessos fatia 3, parte web (migração de convite, redefinição de senha)

- **Repo de revisão:** `D:\dev\amparius-web-rbac-fatia3`, branch `feat/web-rbac-fatia3`,
  commit `5069e9105a14c234cc656408fae0ebf69c77fa5f`, sobre o backend `3ba0d7e`
  (meu parecer: `docs/qa/rbac03b-fatia3-password-policy-3ba0d7e-parecer.md`).
- **Escopo:** `Activation.jsx`, `locales/activation.pt-BR.json`,
  `modules/configuracoes/AccessAdmin.jsx`, `access-api.js`,
  `access-lifecycle.{pt-BR,es-419}.json`, `tests/access-admin.test.jsx`,
  `tests/activation.test.jsx`. Sem alteração de código, sem merge.

## Veredito: APROVADO COM RESSALVAS

## 1. Fechamento de D-FE3 e D-FE4 (ressalvas do meu parecer do backend)

- **D-FE3 fechada:** `access-api.js` não exporta mais `invitePath`, removeu o
  desvio de prefixo (`path === invitePath ? path : "/v1/identity" + path`) —
  toda chamada agora vai para `/v1/identity/...`. `AccessAdmin.jsx` removeu
  por completo `InviteUser`, `canInvite` e o modal "Convidar usuário"; o botão
  "Novo usuário"/modal de criação chama `POST /v1/identity/users` (confirmado
  no teste atualizado: `fetchImpl` intercepta esse path, corpo
  `{name, email, groups:[{groupId,companyId}]}`). Confirmei por grep: nenhuma
  referência a `/v1/auth/invite` resta em `web/`.
- **D-FE4 fechada:** `Activation.jsx:64-65` trocou a comparação de string
  fragiada (`message !== "dados inválidos"`) por `failure.code === "PASSWORD_POLICY"`,
  exibindo `copy.passwordPolicy` (nova chave no locale pt-BR, mensagem igual à
  do backend). `activation.test.jsx` substituiu o caso obsoleto
  `[400, "VALIDATION_ERROR", "corpo inválido", "corpo inválido"]` pelo caso
  real `[400, "PASSWORD_POLICY", ..., "Informe uma senha com pelo menos 6
  caracteres, contendo letras e números"]`.

## 2. Nova funcionalidade: redefinição de senha por administrador

- Botão "Redefinir senha" só aparece quando `user.status !== "pending_auth"`
  — coerente com o backend (`409 USER_PENDING_ACTIVATION` nesse caso; caminho
  correto continua sendo reenviar convite). Modal avisa que as sessões serão
  encerradas (texto alinhado com `RevokeAllRefreshTokens` no backend).
- Corpo enviado: `{password, version: user.version}` — concorrência otimista
  respeitada; `Idempotency-Key` presente (herdado de `WriteForm`/`accessRequest`).
- `lifecycleError` ganhou `PASSWORD_POLICY` e `USER_PENDING_ACTIVATION` no
  mapa de códigos conhecidos, com strings em pt-BR e es-419 — evita cair no
  fallback genérico por status HTTP.
- **Edição de nome** (`PATCH /v1/identity/users/{userId}`, corpo
  `{name, version}`): contrato (`identity-rbac-admin-v1.md:239-240`) permite
  `name` e/ou `status` no mesmo PATCH, mas `status` já tem atalhos dedicados
  na UI (`deactivate`/`reactivate`, já existentes antes desta fatia) — não há
  lacuna: a tela não precisa reimplementar o que os atalhos já cobrem, e o
  PATCH de nome não envia `status`, então não há risco de reset acidental de
  status.
- Testes novos (`access-admin.test.jsx`) cobrem foco ao abrir o modal, os
  dois códigos de erro novos (400 PASSWORD_POLICY, 409
  USER_PENDING_ACTIVATION) e Escape devolvendo foco ao gatilho — mesmo padrão
  de acessibilidade já usado nos outros modais da tela.
- `WriteForm` ganhou `form.reset()` quando há campo `password` após sucesso —
  evita reter a senha redefinida em memória/DOM do formulário depois de
  salvo; adequado (a senha não deveria persistir em texto plano na tela).

## 3. Testes e build reexecutados localmente (evidência própria)

```
cd web/staging/app && npm test
 -> Vitest: 18 arquivos, 193 testes, 0 fail
 -> node --test (dentro de app/): 51 testes, 0 fail
```

```
cd web/staging && node --test
 -> 159 testes, 153 pass, 6 fail
```

As mesmas 6 falhas (`@/tenant/query` resolve alias, esbuild plugin `@/`,
`components.json`/`jsconfig.json` alias, `css-classes.test.mjs`,
`entry-frozen.test.mjs`, um teste de forward-ref em `components/ui`) **já
existem no commit-base `3ba0d7e`** (reexecutei o mesmo `node --test` em
`D:\dev\amparius` nesse commit, idêntico: 153 pass / 6 fail) — confirmado
como pré-existente/ambiental (alias `@/` e duplicação de módulo entre
Vitest e `node --test` no Windows), **não é regressão desta fatia web**. O
relato do Frontend de "111 node web/staging" não bate com a minha contagem
(159 testes, 153 pass): o número relatado provavelmente veio de um subconjunto
ou de uma contagem diferente — sinalizo a divergência, mas não achei
indício de que mascare uma falha nova: as 6 falhas reais são as mesmas de antes
da fatia.

```
cd web/staging/app && npm run build
 -> Gate de bundle: OK
    app 29.4/30.0, home-app 39.7/40.0, ativacao 31.5/33.0, ajuda 3.8/6.0,
    financeiro 87.0/90.0 (KB gzip); CSS compartilhado 8.9/11.0 KB
```

```
cd web/staging/app && npm run help:check
 -> HELP_OK: 31 páginas, índice 3904 bytes gzip, desktop validado pelo manifesto.
```

Bate com o relatado pelo Frontend (orçamento de build e HELP_OK 31).

## 4. Outros pontos verificados

- **Permissão:** `requestInScope` não precisa mais do desvio `canInvite`
  (`identity:write`) — toda escrita de usuário agora exige uniformemente
  `identity.user:write`, igual ao backend. Teste atualizado
  (`"identity.user:write"` em vez de `"identity:write"`) confirma.
- **CSP:** build reporta o hash do Radix Select inalterado
  (`sha256-441zG27r...`); não há novo componente de terceiro introduzido por
  esta fatia que exigisse hash novo.
- **Duplo clique / idempotência:** `WriteForm.submit` já tinha a guarda
  `active.current` e o `fingerprint` de retry antes desta fatia; o novo botão
  de redefinir senha reaproveita o mesmo `WriteForm`, então herda a mesma
  proteção — não vi necessidade de teste próprio de duplo clique para esta
  tela especificamente, mas também não foi adicionado um; considero aceitável
  por reaproveitar o componente já testado em outros fluxos.

## Evidência não verificada por mim

- Não testei em hml/navegador real (fica para o Testador, como o pedido já
  prevê).
- Não reproduzi a contagem exata "111 node web/staging" relatada pelo
  Frontend; minha própria contagem (159 testes, 153 pass, 6 fail idênticas ao
  commit-base) é a que registro aqui como evidência própria.
- Não verifiquei se outro ponto do client (fora de `web/staging/app` e
  `web/staging`) ainda referencia `/v1/auth/invite` ou `invitePath` — grep
  cobriu a árvore `web/`.
