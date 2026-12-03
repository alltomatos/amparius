# Contrato identity-rbac-admin-v1

Status: vigente desde 02/12/2026 (RBAC-01B / #146, ADR 0056) ·
Implementação: `internal/modules/identity/rbac_admin.go` e
`rbac_admin_http.go` · Rotas montadas em `cmd/api` via
`identity.RBACAdminRoutes` · Guia do usuário:
[administracao-acessos-rbac](../userguide/administracao-acessos-rbac.md).

Administração de grupos de acesso, matriz de permissões e vínculos
usuário→grupo. Substitui, para esta finalidade, a leitura de
`identity.role`/`user_role`; essas tabelas continuam existindo como semente e
legado (ADR 0056 §2).

## Escopo e isolamento

- Todas as rotas são autenticadas (`Authorization: Bearer`) e passam por
  `auth.Require` com permissão fina.
- O tenant vem sempre do token verificado, nunca de header ou corpo: o corpo
  que traga `tenantId` é recusado (campo desconhecido → `400`), e o RLS
  (`app.tenant_id`) é a primeira barreira.
- `companyId` em uma permissão ou em um vínculo é um **recurso** dentro do
  tenant; empresa de outro tenant viola a FK e responde `400`.
- O alcance efetivo é a **interseção vínculo×permissão**: permissão global em
  vínculo restrito à empresa A vale só em A; permissão da empresa A em vínculo
  global vale só em A; os dois globais valem em todo o tenant; empresas
  diferentes não concedem nada. Vínculo global não amplia permissão de empresa.
- Não existe negação explícita de permissão: grupos somente somam acesso, e
  `record_scope = "all"` vence `"own"`.

## Regra de subconjunto (anti-escalada)

Revisão de 02/12/2026 (rework #146). Um administrador só concede, edita,
atribui **e remove** aquilo que ele próprio possui:

1. `PUT .../permissions` exige que cada permissão pedida exista no conjunto
   efetivo do chamador, na mesma empresa — conceder em todas as empresas
   (`companyId: null`) exige concessão global do próprio chamador. Violação →
   `403 PERMISSION_ESCALATION`; nada é gravado.
2. Só concessões de alcance `all` contam para administrar: quem tem apenas
   `own` não pode conceder `all`.
3. Grupos-semente (`owner`, `admin`, `manager`, `operator`, `auditor`,
   `access_manager`) **não são editáveis nem renomeáveis** pela API
   (`403 GROUP_PROTECTED`) e seus códigos são reservados na criação
   (`403 RESERVED_GROUP`). A matriz deles vem só da semente da migration.
4. Atribuir um vínculo usuário→grupo exige cobrir todas as permissões do
   grupo na empresa do vínculo. Remover é mais conservador: o `DELETE` não
   recebe empresa, então o vínculo é avaliado como se valesse para todas as
   empresas — cada permissão é cobrada na empresa em que foi concedida e uma
   permissão global exige cobertura global. Qualquer falha →
   `403 PERMISSION_ESCALATION`.
   Assim, um `access_manager` não vincula ninguém ao grupo `owner`, e um
   `owner` ainda pode vincular outro `owner` (não se excede).
5. Toda função `SECURITY DEFINER` que recebe tenant por parâmetro
   (`create_invite`, `link_user_groups_from_roles`) exige que o tenant seja o
   `app.tenant_id` da sessão; caso contrário falha com `42501` sem efeito
   (migration 0053).

## Permissões por rota

| Rota | Permissão |
| --- | --- |
| `GET /v1/identity/groups` | `identity.group:read` |
| `POST /v1/identity/groups` | `identity.group:write` |
| `GET /v1/identity/groups/{groupId}` | `identity.group:read` |
| `PATCH /v1/identity/groups/{groupId}` | `identity.group:write` |
| `GET /v1/identity/groups/{groupId}/permissions` | `identity.group_permission:read` |
| `PUT /v1/identity/groups/{groupId}/permissions` | `identity.group_permission:write` |
| `GET /v1/identity/users` | `identity.user:read` |
| `GET /v1/identity/users/{userId}/groups` | `identity.user_group:read` |
| `PUT /v1/identity/users/{userId}/groups/{groupId}` | `identity.user_group:write` |
| `DELETE /v1/identity/users/{userId}/groups/{groupId}` | `identity.user_group:write` |

Quem recebe essas permissões (migrations 0049 e 0051/0052): grupo
`access_manager` (as oito, **sem nenhuma `finance.*`**), `owner` e `admin`
(as oito), `auditor` (somente as quatro de leitura).

## Idempotency-Key

Toda mutação (`POST`, `PATCH`, `PUT`, `DELETE`) exige o cabeçalho
`Idempotency-Key` (1 a 200 caracteres); ausente ou inválido → `400`
`VALIDATION_ERROR`. As demais mutações
(`PATCH`, `PUT`, `DELETE`) são idempotentes por construção — upsert do vínculo,
substituição da matriz com versão — e repetir o mesmo pedido converge para o
mesmo estado.

`POST /v1/identity/groups` persiste a chave (tabela
`identity.group_mutation_idempotency`, migration 0055) com `operation` e
`request_hash` do corpo:

- **Replay idêntico** (mesma chave, mesmo corpo): `201` com o mesmo `id` do
  grupo já criado; nenhum grupo novo.
- **Mesma chave com corpo diferente:** `409 IDEMPOTENCY_CONFLICT`.
- **Mesmo `code` usado por outra chave:** `409 GROUP_CODE_TAKEN`; não cria
  duplicata.

## Recursos

Grupo (`accessGroupResponse`):

```json
{
  "id": "uuid", "code": "recepcao", "name": "Recepção",
  "systemGroup": false, "version": 3,
  "createdAt": "2026-12-02T12:00:00Z", "updatedAt": "2026-12-02T12:10:00Z"
}
```

Permissão:

```json
{ "id": "uuid", "moduleCode": "party", "action": "read",
  "companyId": null, "recordScope": "all" }
```

Vínculo usuário→grupo:

```json
{ "groupId": "uuid", "groupCode": "recepcao", "groupName": "Recepção",
  "companyId": null }
```

Usuário (`GET /v1/identity/users`, sem hash de senha nem token):

```json
{ "id": "uuid", "email": "a@b", "name": "A", "status": "active",
  "permissionVersion": 7, "groups": [ /* vínculos */ ] }
```

## Controle de versão (concorrência otimista)

`PATCH` e `PUT .../permissions` exigem `version` igual à versão vigente do
grupo. Divergência → `409` `VERSION_CONFLICT`; nada é sobrescrito em silêncio.
Um `PUT` bem-sucedido incrementa `access_group.version` e faz o gatilho de
`group_permission` incrementar `identity.app_user.permission_version` de todos
os usuários do grupo **na mesma transação**.

## Efeito imediato

Alterar a matriz ou o vínculo incrementa `permission_version`. O access token
anterior carrega `pver` antigo; a próxima requisição autenticada responde
`403 PERMISSION_VERSION_MISMATCH` e a família de refresh token é revogada (ADR
0056 §3). Não há espera de cache.

## Login, refresh e empresa

Revisão de 02/12/2026 (rework #146):

- `POST /v1/auth/login`, `POST /v1/auth/refresh` e
  `POST /v1/auth/bootstrap/complete` verificam a permissão efetiva **na empresa
  que irá para o token**, não só no tenant. Um usuário com permissão apenas na
  empresa B é recusado na empresa A.
- Sem permissão efetiva (sem grupo, grupo sem permissão ou permissão só em
  outra empresa) a resposta é `403` com `code: "NO_PERMISSION"` e
  `message: "Usuário sem permissão de acesso."` — a mesma nos três casos,
  sem `accessToken` e sem `refreshToken`.
- No refresh, a checagem acontece antes da rotação: a família é revogada com
  `revoked_reason = 'no_permission'` e nenhum token novo é emitido.

## `record_scope`

`record_scope: "own"` **não é concedível** nesta fatia (rework #146): ainda não
existe consumidor de negócio que filtre por dono do registro, e uma flag sem
efeito é pior que a recusa. `PUT .../permissions` responde `400
VALIDATION_ERROR` ao receber `own`; o valor `"all"` é o único aceito. Quando o
filtro por dono existir em um módulo de negócio (query + RLS), uma fatia
própria habilita `own` com teste de isolamento.

## Ciclo de vida de usuário

Criação de usuário **não** é feita por esta API. O fluxo oficial continua
`POST /v1/auth/invite` (papéis + empresas → token de bootstrap) seguido de
`POST /v1/auth/bootstrap/complete` (senha definida pelo próprio usuário, nunca
em claro na API). Desde a migration 0051 o convite já cria o vínculo de grupo
do papel convidado. Criar/desativar usuário diretamente por `/v1/identity/users`
fica como follow-up explícito ([#148](https://github.com/alltomatos/amparius/issues/148),
com desenho próprio de convite, status e auditoria).

## Erros

| Status | Código | Quando |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | corpo inválido, campo desconhecido, `code`/`name`/`moduleCode`/`action`/`recordScope` inválidos (inclui `recordScope: "own"`), `companyId` malformado, `Idempotency-Key` ausente |
| 401 | `UNAUTHENTICATED` | principal ausente no contexto (defesa em profundidade) |
| 403 | `PERMISSION_DENIED` | permissão efetiva ausente |
| 403 | `PERMISSION_ESCALATION` | administrador tentou conceder/atribuir acima do próprio acesso |
| 403 | `GROUP_PROTECTED` | tentativa de editar grupo-semente |
| 403 | `RESERVED_GROUP` | tentativa de criar grupo com código de grupo-semente |
| 403 | `RECORD_SCOPE_UNSUPPORTED` | permissão herdada com `record_scope: "own"` (sem filtro por dono nesta versão) |
| 403 | `PERMISSION_VERSION_MISMATCH` | `pver` divergente (sessão revogada) |
| 403 | `NO_PERMISSION` | login/refresh/bootstrap sem permissão efetiva na empresa (mensagem fixa) |
| 404 | `GROUP_NOT_FOUND` | grupo inexistente no tenant |
| 404 | `USER_NOT_FOUND` | usuário inexistente no tenant |
| 409 | `IDEMPOTENCY_CONFLICT` | `Idempotency-Key` reutilizada com corpo diferente (mensagem: "Idempotency-Key reutilizada com corpo diferente") |
| 409 | `GROUP_CODE_TAKEN` | `code` de grupo já em uso, sob outra chave (mensagem: "código de grupo já está em uso") |
| 409 | `VERSION_CONFLICT` | versão do grupo vencida |
| 503 | `PERMISSION_VERSION_CHECK_FAILED` | falha ao conferir a versão de permissão (fail-closed) |
| 503 | `PERMISSION_RESOLUTION_FAILED` | falha de leitura da permissão efetiva (fail-closed) |
| 503 | `IDENTITY_UNAVAILABLE` | falha de banco/identidade |

## Fora de escopo

Criação de usuário continua no onboarding/convite (`POST /v1/auth/invite`
seguido de `POST /v1/auth/bootstrap/complete`); desde a migration 0051 o
convite já cria o vínculo de grupo do papel convidado. OIDC/MFA externo e
NFS-e real seguem adiados (ADR 0056 §5).
