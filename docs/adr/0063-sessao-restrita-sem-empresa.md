# ADR 0063 — Sessão restrita e provisionamento sem empresa (#260-A2)

**Status:** aceito (10/12/2026)

## Contexto

A #260-A entregou o cadastro da matriz/filial e o predicado "matriz apta"
(ADR 0062), mas o tenant só nascia com empresa (`identity.create_onboarding`)
e o login/ativação exigia ao menos um vínculo em `identity.user_company`.
Um tenant provisionado sem empresa não tinha como entrar em Configurações >
Empresa: o login devolvia `COMPANY_NOT_ALLOWED` antes de qualquer tela.

O parecer de reteste de `5810527` (§ Follow-up) pediu explicitamente:
provisionar tenant e gestor sem empresa, autenticar com sessão restrita de
configuração, bloquear todos os módulos operacionais no servidor, vincular o
gestor à primeira matriz e reemitir a sessão sem novo login.

## Decisão

1. **Provisionamento sem empresa.** `identity.create_onboarding_without_company`
   cria tenant, owner `pending_auth`, papel owner, semente RBAC e o registro de
   idempotência; não cria `identity.company`/`establishment` nem vínculo de
   empresa. `identity.onboarding_request.company_id/establishment_id` passam a
   aceitar NULL.
2. **Sessão restrita.** Quando o tenant não tem matriz apta e o usuário não tem
   vínculo de empresa, login/ativação emitem token e refresh token **sem
   `company_id`** (NULL em `identity.refresh_token`). O token declara apenas
   `identity.company:read/write` e `user.restricted = true`.
3. **Bloqueio central.** Toda rota autenticada de módulo operacional exige
   empresa no token. Sem empresa, o middleware responde
   `409 TENANT_COMPANY_NOT_REGISTERED` com mensagem própria para quem pode
   configurar e para quem não pode. A lista explícita de exceções
   (`AllowWithoutCompany`) é: `GET/POST /v1/identity/company*`, logout,
   revogação, preferência de UI e ajuda. Nenhuma rota operacional entra nessa
   lista.
4. **Matriz apta.** O wrapper `identity.RequireTenantCompany` passou a cobrir
   todas as rotas operacionais autenticadas (antes só `/v1/finance/*`), então
   tenant com empresa suspensa/placeholder continua bloqueado.
5. **Vínculo e reemissão.** O cadastro da primeira matriz vincula o gestor
   autenticado em `identity.user_company` na mesma transação. O refresh
   seguinte, sem novo login, promove a sessão para escopo de empresa quando há
   exatamente um vínculo; com mais de um, exige `companyId` explícito.
6. **Usuário sem vínculo em tenant com empresa** continua recebendo
   `COMPANY_NOT_ALLOWED` — não há sessão restrita nesse caso.
7. **Replay e rollback.** O replay do provisionamento devolve apenas o
   registro de idempotência: não roda a semente, não recria grupo e não
   ressuscita vínculo revogado. O down da 0071 é abortivo quando há
   provisionamento pendente (registro sem empresa, refresh restrito ou tenant
   sem empresa): recusa a reversão antes de tocar em qualquer dado, para não
   perder idempotência. Em base sem pendências, restaura os `NOT NULL` e
   remove as funções.
8. **Módulos visíveis.** `GET /v1/users/me/visible-modules` permanece
   permitido na sessão restrita, mas responde lista vazia enquanto não houver
   matriz apta; com matriz apta, consulta somente as licenças da empresa da
   sessão.

## Consequências

- A aplicação não ganha permissão nova: usa `identity.company:read/write` e as
  permissões de configuração existentes.
- `identity.refresh_token.company_id` fica nullable; o código Go trata Nil como
  "sem empresa".
- Quem opera a API precisa tratar `companyId: null` e `restricted: true` no
  login/ativação e chamar `POST /v1/auth/refresh` após cadastrar a matriz.
- Auditoria e teste HTTP com principal real ficam no follow-up #286.

## Alternativas descartadas

- **Empresa "placeholder" no provisionamento**: violaria o ADR 0062 (matriz
  apta) e reintroduziria o documento inválido que o guard precisa bloquear.
- **Token com empresa sintética**: abriria escopo de dados sem vínculo real.
- **Bloqueio só na UI**: o parecer exige bloqueio no servidor, em todas as
  rotas publicadas.
