# Contrato identity-rbac-admin-v1

Status: vigente desde 02/12/2026 (RBAC-01B / #146, ADR 0056) ·
Implementação: `internal/modules/identity/rbac_admin.go` e
`rbac_admin_http.go` · Rotas montadas em `cmd/api` via
`identity.RBACAdminRoutes`.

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
- Não existe negação explícita de permissão: grupos somente somam acesso, e
  `record_scope = "all"` vence `"own"`.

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

Quem recebe essas permissões (migrations 0048 e 0050/0051): grupo
`access_manager` (as oito, **sem nenhuma `finance.*`**), `owner` e `admin`
(as oito), `auditor` (somente as quatro de leitura).

## Idempotency-Key

Toda mutação (`POST`, `PATCH`, `PUT`, `DELETE`) exige o cabeçalho
`Idempotency-Key` (1 a 200 caracteres); ausente ou inválido → `400`
`VALIDATION_ERROR`. As operações são idempotentes por construção — código único
do grupo, upsert do vínculo, substituição da matriz com versão —, então repetir
o mesmo pedido converge para o mesmo estado, sem efeito duplicado.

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

## Erros

| Status | Código | Quando |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | corpo inválido, campo desconhecido, `code`/`name`/`moduleCode`/`action`/`recordScope` inválidos, `companyId` malformado, `Idempotency-Key` ausente |
| 401 | `UNAUTHENTICATED` | principal ausente no contexto (defesa em profundidade) |
| 403 | `PERMISSION_DENIED` | permissão efetiva ausente |
| 403 | `PERMISSION_VERSION_MISMATCH` | `pver` divergente (sessão revogada) |
| 404 | `GROUP_NOT_FOUND` | grupo inexistente no tenant |
| 404 | `USER_NOT_FOUND` | usuário inexistente no tenant |
| 409 | `VERSION_CONFLICT` | versão do grupo vencida |
| 503 | `PERMISSION_RESOLUTION_FAILED` | falha de leitura da permissão efetiva (fail-closed) |
| 503 | `IDENTITY_UNAVAILABLE` | falha de banco/identidade |

## Fora de escopo

Criação de usuário continua no onboarding/convite (`POST /v1/auth/invite`
seguido de `POST /v1/auth/bootstrap/complete`); desde a migration 0051 o
convite já cria o vínculo de grupo do papel convidado. OIDC/MFA externo e
NFS-e real seguem adiados (ADR 0056 §5).
