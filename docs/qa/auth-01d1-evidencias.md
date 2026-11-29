# Evidências de AUTH-01D.1 — cliente web (login, ciclo de sessão e guarda de rota)

Validação em worktree `D:\dev\amparius-wt-auth01d1`, branch
`feat/auth-01d1-login-web`, baseada em `main` (`4e530fe`). Autoridade:
`AGENTS.md`, `docs/adr/0048-auth-emissor-proprio-login.md`,
`docs/contracts/auth-login-v1.md`,
`docs/design/auth-01d-telas-login.md` (§1, §3, atualizado nesta fatia com a
correção de fluxo abaixo), `docs/qa/auth-01d0-evidencias.md`. Entrega em
worktree separado do checkout principal (`D:\dev\amparius`) para não tocar
`skills/nfse-documentacao-tecnica` nem `web/site`; confirmado com
`git status --short` antes de cada commit.

## Correção de fluxo aplicada (decisão de Ronaldo, 29/11/2026)

Meio da fatia, Ronaldo corrigiu o fluxo original (que previa um seletor de
empresa antes das credenciais, com heurística de "última empresa usada
neste navegador"): a tela de login passa a pedir **só e-mail e senha**; a
escolha de empresa, quando existe, é uma tela de cards que aparece
**depois** de autenticar (`company_selection_required`), e a troca de
empresa posterior acontece na tela principal, a qualquer momento, sem
logout, via `GET /v1/companies` + `POST /v1/auth/refresh` com `companyId`.
`docs/design/auth-01d-telas-login.md` foi atualizado (§1.1, §1.3, §1.4,
§3.1, §6, §8 "Lacuna 1") para refletir a decisão como fechada; nenhuma
mudança de contrato HTTP foi necessária (`companyId` opcional em
`/v1/auth/login` já veio de AUTH-01D.0/#103, e `GET /v1/companies` já
existia).

## Escopo entregue

- `web/staging/login.html` + `web/staging/login.js`: tela de login
  (e-mail/senha, sem campo de empresa), estados de erro mapeados ao
  contrato, cards de `company_selection_required`.
- `web/staging/auth-catalog.js`: catálogo pt-BR usado por todas as telas
  desta fatia — nenhum texto fixo fora dele.
- `web/staging/auth-session.js`: ciclo de sessão — `accessToken` só em
  memória (fechamento do módulo, nunca serializado), `refreshToken` só em
  `sessionStorage` (chave `amparius.auth.refreshToken`, nunca
  `localStorage`), renovação preventiva antes do vencimento, e
  `switchCompany(companyId)` (troca de empresa, reusa `doRefresh`
  parametrizado por `companyId`).
- `web/staging/route-guard.js`: guarda de rota — nunca chama a rota de
  negócio sem confirmar sessão válida antes (renovação silenciosa quando há
  `refreshToken` mas falta `accessToken` em memória).
- `web/staging/client-api.js`: `login`/`refresh`/`logout` (independentes de
  `mode`, pré-sessão) e `listCompanies()` (`GET /v1/companies`, modo
  `bearer`).
- `web/staging/company-switch.js`: módulo de orquestração da troca de
  empresa (carrega `GET /v1/companies`, chama `session.switchCompany`,
  distingue `COMPANY_NOT_ALLOWED` — que preserva a sessão — de qualquer
  outro erro, que propaga).
- `web/staging/company-switch-ui.js` + marcação nova em
  `web/staging/index.html`: controle "Trocar de empresa" da tela principal,
  com sessão/guarda própria (independente do `client-live.js`, que usa um
  cliente Bearer fixo construído uma vez a partir de
  `window.AMPARIUS_CONFIG` e não participa do ciclo login/refresh desta
  fatia — decisão de não refatorá-lo nesta entrega, para não arriscar a
  demonstração/leituras já testadas).
- `web/staging/auth.css`: estilos de login, alerta de erro e do controle de
  troca de empresa.
- `cmd/api/auth01d1_smoke_test.go`: smoke de integração ponta a ponta contra
  a API Go real (critério de aceite 9 original) — bootstrap de usuário,
  login, rota de negócio protegida, renovação e logout, sem atalho de
  autenticação de teste.
- Testes Node (sem jsdom, DOM falso + `node:vm`):
  `auth-catalog.test.mjs`, `auth-session.test.mjs`, `route-guard.test.mjs`,
  `login.test.mjs`, `company-switch.test.mjs`, `company-switch-ui.test.mjs`,
  `no-fixed-text.test.mjs`, `client-api.test.mjs`,
  `client-api-tenant-scope.test.mjs`.
- `docs/design/auth-01d-telas-login.md`: §1.1/§1.3/§1.4/§3.1 reescritos para
  o fluxo decidido; §6 com os critérios (a)-(e) acrescentados; §8 "Lacuna 1"
  marcada como decidida.
- `web/staging/README.md`: nova seção "Login, sessão e troca de empresa".

## Critérios de aceite — status

Critérios originais (desenho, §6, itens 1-9): cobertos pelos testes
pré-existentes desta fatia (não alterados pela correção de fluxo, exceto
onde o texto do próprio critério 2 mudou de "seletor" para "card" — ver
§1.4 do desenho).

Critérios adicionais da correção de fluxo (§6, itens 10-14 do desenho):

- **(a)** o primeiro `POST /v1/auth/login` nunca contém `companyId` e o
  formulário não tem campo de empresa — `login.test.mjs`: *"(a) login.html
  não tem campo de empresa dentro de #auth-login-form"* e *"(a) o primeiro
  POST de login é chamado sem companyId..."*. **PASS**.
- **(b)** `company_selection_required` renderiza um card por empresa e a
  escolha reenvia o login com o `companyId` do card escolhido (não
  necessariamente o primeiro) — `login.test.mjs`: *"(b)
  company_selection_required renderiza um card por empresa..."*. **PASS**.
  Esta fatia corrigiu um bug real encontrado pelo próprio teste:
  `selectedCompanyId()` em `login.js` usava
  `input.getAttribute("checked")`, que reflete só o atributo estático do
  markup (nunca atualiza quando o usuário escolhe outro rádio do grupo) —
  a função sempre devolvia a primeira empresa, ignorando a escolha real.
  Corrigido para usar a propriedade viva `.checked`.
- **(c)** troca de empresa na tela principal chama `POST /v1/auth/refresh`
  com o `companyId` novo, sem logout, e nenhuma chamada subsequente usa
  tokens/estado da empresa anterior — `auth-session.test.mjs` (`switchCompany`
  chama `refresh` com o token e `companyId` corretos, atualiza
  tokens/usuário) e `company-switch-ui.test.mjs`: *"(c) escolher outra
  empresa chama refresh com o companyId novo e recarrega a página"*
  (verifica a chamada real de refresh e o recarregamento, que descarta
  qualquer estado/cache da empresa anterior). **PASS**.
- **(d)** `COMPANY_NOT_ALLOWED` na troca mantém a sessão atual e mostra erro
  — `auth-session.test.mjs` (tokens/usuário inalterados,
  `isAuthenticated()` continua `true`), `company-switch.test.mjs` (`onBlocked`
  chamado, nunca `onSwitched`) e `company-switch-ui.test.mjs`: *"(d)
  COMPANY_NOT_ALLOWED na troca mostra o erro do catálogo e NÃO recarrega a
  página"*. **PASS**. Confirmado também no backend
  (`internal/modules/identity/login_service.go`): a checagem de acesso à
  empresa roda **antes** de `RotateRefreshToken`, então o refresh token
  atual nunca é consumido/rotacionado nesse ramo — a sessão em curso
  sobrevive automaticamente no servidor, não só no cliente.
- **(e)** a lista de empresas (login e troca) existe só em memória —
  `company-switch.test.mjs` tem um teste dedicado que instrumenta
  `sessionStorage`/`localStorage` globais e confirma que carregar a lista
  nunca os toca; `login.js` mantém a lista recebida de
  `company_selection_required` numa variável de módulo, nunca persistida.
  **PASS**.

## Verificação da origem da lista de empresas para a troca (ponto 3 da
correção)

Pedido explícito de Ronaldo: confirmar em código que `GET /v1/companies`
devolve só as empresas vinculadas ao usuário em `identity.user_company`
(não todas as do tenant), e se o CNPJ vem mascarado como no card do login.
**Nenhuma lacuna encontrada — nenhuma mudança de backend foi necessária:**

- Escopo correto, já confirmado por teste de integração existente:
  `internal/modules/identity/context_integration_test.go`,
  `TestListUserCompaniesUsesPersistedScopeAndRLS` — passou nesta rodada
  (ver saída abaixo). O handler usa `Repository.ListUserCompanies`,
  escopado por `identity.user_company`.
- Máscara de CNPJ confirmada em código,
  `internal/modules/controlplane/http.go:577-583`:

  ```go
  func companyResponse(company identity.Company) map[string]any {
  	return map[string]any{
  		"id": company.ID.String(), "tenantId": company.TenantID.String(), "legalName": company.Name,
  		"cnpj": identity.MaskDocument(company.Document), "kind": company.Kind, "status": company.Status,
  		"createdAt": company.CreatedAt.UTC().Format(time.RFC3339Nano),
  	}
  }
  ```

  `identity.MaskDocument(...)` é a mesma máscara usada na lista de
  `company_selection_required` do login — consistente, sem precisar de
  endpoint novo nem alternativa de guardar a lista do login em memória para
  a troca (`GET /v1/companies` autenticado é a fonte preferida, como
  Ronaldo registrou como alternativa aceitável a evitar).

## Comandos e saída real

Build e vet (sem Postgres):

```
go build ./...
go vet ./...
```

Ambos saíram limpos (sem output, exit 0).

Frontend — suíte completa em `web/staging`, sem jsdom (`node:vm` + DOM
falso):

```
cd web/staging
node --test *.test.mjs
```

```
# tests 93
# suites 0
# pass 93
# fail 0
# cancelled 0
# skipped 0
# todo 0
```

Backend — suíte completa do repositório contra Postgres descartável
(`scripts/homolog-integration.ps1`, container `amparius-homolog-pg`, porta
55432, papel `amparius_app` sem `BYPASSRLS`), incluindo o smoke de
AUTH-01D.1 (`cmd/api`) e a migration 0043 já aplicada por AUTH-01D.0:

```
go test ./... -count=1 -p 1
```

Saída real (sem truncar as linhas de resultado por pacote):

```
ok  	github.com/alltomatos/amparius/cmd/api	10.864s
ok  	github.com/alltomatos/amparius/cmd/worker	1.252s
ok  	github.com/alltomatos/amparius/internal/modules/catalog	2.395s
ok  	github.com/alltomatos/amparius/internal/modules/controlplane	0.575s
ok  	github.com/alltomatos/amparius/internal/modules/entitlement	2.824s
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.576s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal	3.771s
ok  	github.com/alltomatos/amparius/internal/modules/fiscal/nfse	2.365s
ok  	github.com/alltomatos/amparius/internal/modules/funeral	4.087s
ok  	github.com/alltomatos/amparius/internal/modules/identity	14.565s
ok  	github.com/alltomatos/amparius/internal/modules/outbox	4.477s
ok  	github.com/alltomatos/amparius/internal/modules/party	11.374s
ok  	github.com/alltomatos/amparius/internal/platform/audit	0.495s
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.870s
ok  	github.com/alltomatos/amparius/internal/platform/config	0.906s
?   	github.com/alltomatos/amparius/internal/platform/db	[no test files]
ok  	github.com/alltomatos/amparius/internal/platform/erros	0.939s
ok  	github.com/alltomatos/amparius/internal/platform/http	3.104s
ok  	github.com/alltomatos/amparius/internal/platform/log	1.099s
ok  	github.com/alltomatos/amparius/internal/platform/observability	1.415s
ok  	github.com/alltomatos/amparius/internal/platform/readiness	0.227s
```

**Todos os pacotes passaram, zero falhas** — inclui
`TestAUTH01D1SmokeLoginRefreshLogoutEndToEnd` (dentro de `cmd/api`, que
reportou `ok`) e `TestListUserCompaniesUsesPersistedScopeAndRLS` (dentro de
`internal/modules/identity`, que também reportou `ok`). Container
descartável removido ao final pelo próprio script (sem `-Keep`).

`git diff --check` sem achados (sem avisos de CRLF nesta rodada).

## Desvios do desenho/contrato nesta fatia

Nenhum. O desenho foi corrigido e fechado (Lacuna 1 decidida) antes do
código; a implementação segue exatamente §1 e §3 atualizados de
`docs/design/auth-01d-telas-login.md`. Fora de escopo por decisão
explícita: OIDC/MFA, painel TOTP de plataforma, snapshot/offline do
desktop, i18n real além de pt-BR (mesmas exclusões do brief original).

## Limitações conhecidas (não verificadas nesta fatia)

- `company-switch-ui.js` não cobre o caso de a renovação silenciosa inicial
  falhar por motivo diferente de ausência de sessão (ex.: rede instável no
  primeiro carregamento da tela principal) além de manter o controle
  oculto — não há retry/aviso visível para esse caso específico; mesmo
  comportamento conservador do guarda de rota (§3.3 do desenho).
- `client-live.js` (fluxos de demonstração/leitura já existentes da tela
  principal) permanece desacoplado do ciclo login/sessão desta fatia —
  decisão explícita para não arriscar funcionalidade já testada; qualquer
  unificação futura dos dois é trabalho de outra fatia.
