# Decisão AUTH-01D §10.3 — contrato de "módulos visíveis para o usuário"

Contexto: `docs/design/ux-navegacao-modulos-client-web.md` §10.3 pede para
confirmar se `GET /v1/companies/{companyId}/entitlements` combinado com o
papel do token já basta para o client web decidir quais módulos mostrar na
navegação (CW-01..CW-06), ou se é necessário um endpoint agregado novo
"módulos visíveis para mim".

## Decisão

**Não basta.** Falta um endpoint agregado novo. Hoje o cliente não tem como
calcular "módulos visíveis por papel" a partir de nada que já é exposto pela
API.

## Evidência (leitura de código, sem alterações)

1. `internal/modules/entitlement/read.go` (`ListForCompany`/`GetForCompany`)
   calcula só o status de licença por módulo (`active`/`inactive`/`expired`)
   por tenant+empresa. Não tem nenhuma noção de papel ou permissão.
2. O mapeamento papel → permissão → módulo existe só no servidor, em
   `internal/platform/auth/auth.go` (`DefaultRolePolicy()`), como tabela Go
   privada. Nunca é serializado em resposta de API.
3. `Principal.Roles []string` (mesmo arquivo) é populado a partir do token
   autenticado, mas não aparece em `/v1/context`
   (`internal/modules/controlplane/http.go`, `Handler.Context`) nem em
   `companyResponse()`/`entitlementResponse()`.

Logo, hoje o client não tem como combinar "licença do módulo" (que a API
expõe apenas a quem tem `entitlement:read` — `owner`, `admin`, `auditor`;
`manager` e `operator` recebem 403) com "permissão do papel para o módulo"
(que a API nunca expõe) sem um endpoint novo que já faça esse cruzamento no
servidor.

## Alternativas descartadas

- **Expor `Roles`/permissões em `/v1/context` e replicar o mapeamento
  papel→permissão→módulo no frontend.** Descartada: duplica lógica de
  autorização no cliente, viola fail-closed (o servidor deixa de ser a
  única fonte de verdade sobre o que o usuário pode ver) e cria mais uma
  superfície para divergir quando o mapeamento de papéis mudar.

## Implementação (30/11/2026)

O endpoint agregado `GET /v1/users/me/visible-modules` foi implementado como
autosserviço (`RequireAuthenticated`, sem `entitlement:read`), com tenant e
empresa vindos só do principal autenticado. Ele intersecta a licença ativa da
empresa com o mapa módulo→permissão de leitura da política viva e devolve
apenas `{ "modules": [...] }`; módulo ausente continua sendo o ocultamento.
Contrato em `docs/contracts/control-plane-visible-modules-v1.md`. O endpoint de
licença (`GET /v1/companies/{companyId}/entitlements`) não mudou e continua
exigindo `entitlement:read`.

Atualização desta data: a licença **não** é exposta a todos os papéis — só a
`owner`, `admin` e `auditor`. Era essa a premissa falsa que fazia a UI chamar
`/v1/companies/{id}/entitlements` e receber 403 para `manager`/`operator`.

## Recomendação original (histórico)

Criar um endpoint agregado, por exemplo `GET /v1/users/me/visible-modules`,
que combine no servidor: licença do módulo (tenant+empresa) + permissão do
papel do token (`DefaultRolePolicy()`), devolvendo só a lista de módulos que
devem aparecer — nunca um módulo com motivo de ausência, para não vazar a
existência de módulos sem licença/permissão (§4/§6/§7 do desenho: módulo sem
licença ou sem permissão fica ausente da UI, nunca desabilitado/cinza).

Esta entrega (AUTH-01D backend) resolve apenas a decisão e documenta a
lacuna; a implementação do endpoint agregado é dependência futura, a ser
tratada por quem for designado para a parte de UI/contrato (Engenheiro Go,
conforme divisão de escopo combinada com @Líder Amparius).
