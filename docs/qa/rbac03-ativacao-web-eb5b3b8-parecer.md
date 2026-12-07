# Parecer QA — RBAC/Acessos fatia 2 (web), tela de ativação

- **Branch:** `feat/web-user-activation`, commit `eb5b3b8`.
- **Base:** `feat/auth-activation-company-optional` @ `95579c0` (backend já
  revisado e APROVADO COM RESSALVAS em `docs/qa/rbac03a-ativacao-company-opcional-parecer.md`).
- **Escopo analisado:** `web/staging/app/src/Activation.jsx`,
  `web/staging/app/src/app.js`, `web/staging/app/src/locales/activation.pt-BR.json`,
  `web/staging/app/tests/activation.test.jsx`, `web/staging/auth-session.js`,
  `web/staging/client-api.js`, `web/staging/app/budgets.json`, `web/staging/app/build.mjs`.
- Sem alteração de código, sem merge, sem deploy/hml/VPS.

## Veredito: APROVADO COM RESSALVAS

## 1. Diff lido na íntegra — conformidade com o desenho v0.2 e o contrato

- **Fluxo:** `completeActivation(token, password, companyId)` →
  `POST /v1/auth/bootstrap/complete`; `200` autentica automaticamente
  (`onAuthenticated`), `200 company_selection_required` mostra card por
  empresa, reenvio inclui `companyId` escolhido sem pedir a senha de novo —
  confirmado pelo teste e por leitura do código (`Activation.jsx:41-56`,
  `client-api.js:685-689`). Bate com §1/§1.1/§3.1 do desenho.
- **Token nunca exibido/digitado:** vem só da URL (`app.js:23-26`); o
  `history.replaceState` remove o token da barra de endereço antes do
  primeiro render, no inicializador de estado — a URL com token nunca fica
  no histórico do navegador. Fragmento (`#...`) também nunca é enviado em
  `Referer` por definição do protocolo HTTP, então não há vazamento por
  essa via. Token não aparece em nenhum `console.*` nem é persistido em
  `localStorage`/`sessionStorage` — ele vive só no closure do componente e
  viaja uma vez no corpo do `POST`. Atende §1 e ao critério de aceite 2 do
  desenho.
- **CSP:** nenhuma inclusão de script/estilo inline nova; build gera hash
  CSP só para o Select do radix (já existente). Sem achado.
- **Reenvio multiempresa inclui `companyId`:** confirmado por teste
  (`activation.test.jsx:35`, dois `completeActivation.mock.calls`:
  `["fixture","a",undefined]` depois `["fixture","a","filial"]`) e pela
  leitura do design (§3.1: senha/token ficam em memória, pessoa não digita
  de novo). Lista de empresas só em estado React (memória), nunca em
  storage — atende ao critério de aceite 8.
- **Nenhuma promessa de regra de senha:** `activation.pt-BR.json` tem
  `auth.activate.password_hint: ""` — espaço reservado vazio, exatamente o
  que o desenho determina (§6.1/§8) até o contrato declarar a regra real.
  Nenhum texto de "mínimo de caracteres" ou afim foi inventado.
- **Segredo não persiste no cliente:** senha e confirmação ficam em
  `useState` do componente, limpas após sucesso e na maior parte dos erros
  (`setPassword("")`/`setConfirmation("")`), nunca gravadas em storage.
- **Acessibilidade:** `<label for>` em cada campo, `aria-describedby`
  ligando erro ao campo, `aria-invalid`, botão mostrar/ocultar com
  `aria-label` próprio que não rouba foco do campo (`PasswordField`,
  linhas 6-24); heading e mensagens de erro recebem foco via
  `useLayoutEffect` (`errorRef.current || heading.current)?.focus()`),
  atendendo ao critério de aceite 6 e §7. Estado de envio usa
  `role="status"` (`copy.sending`) e erro usa `role="alert"` — ambos
  implicitamente `aria-live` (assertive/polite) nos leitores de tela
  testados pela convenção já usada em `auth-01d-telas-login.md`; não há
  atributo `aria-live` explícito, mas o padrão por `role` é o mesmo já
  aceito nas telas de login. Botão e campos usam `disabled` + `aria-disabled`
  simultaneamente, conforme §7.

## 2. Testes e build reexecutados localmente (evidência própria, não só relatada)

```
cd web/staging/app && npm run test:ui    # vitest
 Test Files  18 passed (18)
      Tests  191 passed (191)

cd web/staging/app && npm run test:node  # node --test tests/*.test.mjs
 tests 51 / pass 51 / fail 0

cd web/staging && node --test *.test.mjs # client-api, auth-session, login, route-guard etc.
 tests 111 / pass 111 / fail 0

cd web/staging/app && npm run build
 ativacao   31.5 / 33.0 KB gzip (folga 0.6→1.5 KB conforme fluxo)
 home-app   39.7 / 40.0 KB gzip
 CSS compartilhado 8.9 / 11.0 KB
 Gate de bundle: OK

cd web/staging/app && npm run help:check
 HELP_OK: 30 páginas, índice 3771 bytes gzip, desktop validado pelo manifesto.
```

Todos os números batem exatamente com os relatados pelo Engenheiro Frontend
Web Amparius (191/51/111, orçamentos, HELP_OK 30) — nenhuma divergência.

## 3. Achados — ressalvas (não bloqueiam esta fatia, recomendo registrar)

- **D-FE1 (novo, risco baixo-médio):** a tela distingue "corpo inválido"
  (malformado/senha vazia, `login_http.go:207-208`) de "dados inválidos"
  (token inexistente, `login_http.go:346`) **comparando o texto literal da
  mensagem** (`Activation.jsx:65`, comentário próprio admite isso: "O
  contrato atual usa o mesmo código para corpo inválido e token
  inexistente"). Isso acopla o frontend a uma string de servidor em
  português, sem subcódigo estável no contrato — se o texto mudar (ex.: i18n
  do servidor, revisão de copy), o roteamento de estado quebra
  silenciosamente (um erro de senha passaria a cair na tela de "link
  inválido" ou vice-versa). Além disso, quando a senha é rejeitada por ser
  vazia, o campo mostra literalmente "corpo inválido" ao usuário final — um
  texto de diagnóstico interno, não uma mensagem de usuário. Isso é
  consequência direta da mesma lacuna de política de senha já levantada no
  parecer do backend (D-PWD1): sem uma validação de senha com mensagem
  própria, o frontend não tem como diferenciar os dois casos de outra forma
  hoje. Demanda proposta: quando o Engenheiro Go e o Designer de Produto
  decidirem a política mínima de senha (D-PWD1), o contrato deve expor um
  `code` (ou subcampo) distinto para "senha não atende a política" vs.
  "corpo malformado"/"token inexistente", e o frontend deve trocar a
  comparação de string por esse campo. Critério de aceite: nenhuma lógica de
  roteamento de tela depende de comparar `message` literal.
- **D-FE2 (novo, risco baixo):** o desenho v0.2 §3 e §7 inclui um seletor de
  idioma (`[pt-BR ▾]`) no wireframe e na ordem de tabulação desta tela, mas
  a implementação não tem nenhum seletor de idioma. Verifiquei que **nenhuma
  outra tela do app** (`login`, `home`, etc.) implementa esse seletor hoje —
  não é regressão nem omissão isolada desta fatia, é lacuna già existente no
  app inteiro, e o próprio desenho não lista isso em "Fora de escopo" (§10)
  nem o decide explicitamente em §6, então ficou como item pendente sem
  dono. Recomendo ao Líder decidir se isso entra como débito técnico
  registrado (aceitar o default de uma única locale `pt-BR` por ora) ou como
  demanda nova de UI compartilhada — não bloqueia esta tela especificamente,
  pois é consistente com o padrão hoje em produção.
- **Herdado do backend (fatia 2, não repetido aqui):** D-PWD1 (política de
  senha), D-ENV1 (reteste em Postgres limpo) e D-RLS1 (teste cross-tenant
  dedicado) permanecem como listados no parecer
  `docs/qa/rbac03a-ativacao-company-opcional-parecer.md` — a parte web não
  altera nem resolve nenhum desses três.
- **Recovery/complete:** esta fatia web **não** implementa a tela de
  recuperação de senha (`client-api.js` só expõe `completeActivation` para
  `bootstrap/complete`) — consistente com o desenho §10 ("Recuperação de
  senha — tela análoga, não desenhada aqui"). Não há impacto porque não há
  código novo tocando `recovery/complete`.

## Evidência não verificada por mim

- hml/VPS não foram tocados; nenhuma captura de tráfego real (DevTools
  Network) foi feita para confirmar ausência de vazamento do token em voo —
  a conclusão de "não vaza" vem de leitura de código e teste automatizado,
  não de inspeção de rede real.
- Não testei manualmente no navegador local (fora dos testes automatizados)
  comportamento de teclado ponta a ponta; confio nos testes de foco do
  Vitest (`@testing-library/preact`) como proxy.
