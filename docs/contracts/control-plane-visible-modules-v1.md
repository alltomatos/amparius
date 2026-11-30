# Contrato HTTP de módulos visíveis v1

Status: implementado em 30/11/2026 (correção dos bloqueantes de navegação
CW-01..CW-06).

Base: `/v1`. A rota exige `Authorization: Bearer <token>` e é montada por
`http.AuthenticatedRoute` na lista de autosserviço (`RequireAuthenticated`),
**sem** `Permission` de negócio: qualquer papel autenticado consulta a própria
navegação.

Tenant e empresa vêm exclusivamente do principal autenticado (token validado
pelo middleware, com `identity.user_company` e RLS). `X-Tenant-Id`,
`X-Company-Id` e query string não mudam o escopo.

## `GET /v1/users/me/visible-modules`

Devolve os módulos do control plane que devem aparecer para o usuário na
empresa ativa: a interseção entre

1. licença **ativa** da empresa (`entitlement.license_assignment`, avaliada na
   data corrente, com módulos `core` sempre ativos), e
2. permissão de leitura do papel na política viva
   (`internal/platform/auth/auth.go`, `DefaultRolePolicy()`).

Mapa módulo → permissão de leitura (único no servidor,
`internal/modules/controlplane/visible_modules.go`):

| módulo (`module`) | permissão exigida |
| --- | --- |
| `identity` | `identity:read` |
| `party` | `party:read` |
| `catalog` | `catalog:read` |
| `finance` | `finance:read` |
| `funeral` | `funeral:read` |

Módulos sem permissão de leitura na política — `inventory` (estoque),
`fiscal`, `sync`, `reporting`, `cemetery`, `cremation`, `floriculture`,
`documents`, `ai` — **nunca** aparecem, mesmo com licença ativa. Não existe
permissão inventada para eles nesta fatia; quando a política ganhar uma
permissão de leitura, a entrada é adicionada aqui e o módulo passa a sair.

A ausência na lista é o próprio ocultamento: a resposta nunca traz módulo
"desabilitado", motivo de ausência ou licença vencida. A ordem é a do catálogo
do control plane (`sort_order`).

```json
{
  "modules": ["finance", "funeral", "catalog"]
}
```

Resposta vazia é uma lista vazia (`modules: []`), nunca `null`.

### Papéis (política padrão desta data)

| papel | módulos devolvidos com as licenças do exemplo acima |
| --- | --- |
| `owner` / `admin` | `identity`, `party`, `catalog`, `finance`, `funeral` |
| `manager` / `operator` | `party`, `catalog`, `finance`, `funeral` |
| `auditor` | `identity`, `party`, `catalog`, `finance`, `funeral` |

`manager` e `operator` não têm `identity:read`; por isso não recebem
`identity`. Nenhum deles tem `entitlement:read` — é exatamente por isso que a
UI não pode usar `GET /v1/companies/{companyId}/entitlements` (403).

## Relação com `GET /v1/companies/{companyId}/entitlements`

O contrato de licenças (`docs/contracts/control-plane-context-v1.md`)
**permanece inalterado** e continua exigindo `entitlement:read`: só
`owner`, `admin` e `auditor` o acessam. Ele é a fonte administrativa de
licença/quota; a navegação do cliente usa apenas o endpoint acima, que já
entrega tudo filtrado pelo servidor.

## Erros

Envelope versionado padrão:

```json
{
  "code": "UNAUTHENTICATED",
  "message": "autenticação necessária",
  "details": {},
  "traceId": "0123456789abcdef0123456789abcdef"
}
```

| status | código | quando |
| --- | --- | --- |
| 401 | `AUTHENTICATION_REQUIRED` / `UNAUTHENTICATED` | sem token válido |
| 403 | `SCOPE_FORBIDDEN` | principal sem tenant/empresa ou MFA |
| 405 | `METHOD_NOT_ALLOWED` | método diferente de GET |
| 404 | — (mux) | control plane não configurado: a rota não é montada |
| 503 | `AUTHENTICATION_UNAVAILABLE` | control plane configurado, mas emissor de tenant não montado (falha fechada) |
| 503 | `ENTITLEMENT_UNAVAILABLE` | consulta de licença falhou em runtime (falha fechada) |

A rota só é registrada quando `CONTROL_PLANE_DSN` está configurado; sem ele o
mux responde **404** (a rota não existe), não 503. Com control plane
configurado mas sem o emissor de tenant (chave de assinatura ausente), a rota
existe e o `RequireAuthenticated` responde **503 `AUTHENTICATION_UNAVAILABLE`**.
A falha de leitura do entitlement em runtime também é 503. Em nenhum caso a
rota devolve lista vazia silenciosa.

## Cliente web

O client web (`web/staging/app`) mapeia os códigos acima para os módulos da
UI: `finance → financeiro`, `funeral → funerario`, `catalog → cadastros`,
`inventory → estoque`. `configuracoes` é sempre visível e não depende de
licença nem deste endpoint. Códigos sem módulo de UI são ignorados.
