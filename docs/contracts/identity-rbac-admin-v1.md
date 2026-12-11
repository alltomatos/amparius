# Contrato identity-rbac-admin-v1

Status: vigente desde 02/12/2026 (RBAC-01B / #146); revisão de 04/12/2026
(RBAC-01C / #148, ADR 0056 §6) acrescenta ciclo de vida administrativo de
usuário e arquivamento de grupo · Revisão de 07/12/2026 (fatia 1 da fila
RBAC/Financeiro, commit `e50bc68`): empresa do vínculo como recurso do tenant,
exemplo de `COMPANY_NOT_ALLOWED`, ordem de checagem (D-FE2) e lacuna D-FE1 ·
Implementação:
`internal/modules/identity/rbac_admin.go`, `rbac_admin_http.go`,
`user_admin.go` e `user_admin_http.go` · Rotas montadas em `cmd/api` via
`identity.RBACAdminRoutes` e `identity.UserAdminRoutes` · Guia do usuário:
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
  tenant: qualquer empresa do tenant do contexto é aceita (não só a empresa
  ativa da sessão) em `POST /v1/identity/users` (`groups[].companyId`) e em
  `PUT /v1/identity/users/{userId}/groups/{groupId}` (`companyId`). Empresa de
  outro tenant (ou inexistente) responde `403 COMPANY_NOT_ALLOWED` — validado
  antes de qualquer escrita, sem vínculo parcial (fatia 1 da fila
  RBAC/Financeiro, decisão do Ronaldo, 07/12/2026).
- O alcance efetivo é a **interseção vínculo×permissão**: permissão global em
  vínculo restrito à empresa A vale só em A; permissão da empresa A em vínculo
  global vale só em A; os dois globais valem em todo o tenant; empresas
  diferentes não concedem nada. Vínculo global não amplia permissão de empresa.
- Não existe negação explícita de permissão: grupos somente somam acesso, e
  `record_scope = "all"` vence `"own"`.

### Lacunas conhecidas para o frontend

- **D-FE1 — não há endpoint dedicado para listar todas as empresas do tenant.**
  Para popular um seletor de `companyId` no vínculo, este contrato não expõe
  `GET /v1/identity/companies` nem equivalente. `GET /v1/companies`
  (`control-plane-context-v1`) devolve as empresas **vinculadas ao usuário
  autenticado** (`identity.user_company`), não todas as empresas do tenant:
  não serve para escolher a empresa de *outro* usuário. Até a rota existir, o
  ID da empresa precisa vir de outra fonte autorizada.
- **D-FE2 — ordem de checagem do `403`.** O `PUT` de vínculo e o `POST` de
  usuário validam a regra de subconjunto **antes** de validar a empresa. Quem
  não cobre as permissões do grupo recebe `403 PERMISSION_ESCALATION` mesmo que
  o `companyId` também seja inválido. Os dois códigos têm o mesmo status e o
  mesmo efeito (nada é gravado); a ordem não é contrato estável — o cliente
  exibe a mensagem do `code` recebido e não infere qual checagem falhou.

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
| `GET /v1/identity/users/{userId}` | `identity.user:read` |
| `GET /v1/identity/users/{userId}/groups` | `identity.user_group:read` |
| `PUT /v1/identity/users/{userId}/groups/{groupId}` | `identity.user_group:write` |
| `DELETE /v1/identity/users/{userId}/groups/{groupId}` | `identity.user_group:write` |
| `POST /v1/identity/groups/{groupId}/archive` | `identity.group:write` |
| `DELETE /v1/identity/groups/{groupId}` | `identity.group:write` |
| `POST /v1/identity/users` | `identity.user:write` |
| `PATCH /v1/identity/users/{userId}` | `identity.user:write` |
| `POST /v1/identity/users/{userId}/deactivate` | `identity.user:write` |
| `POST /v1/identity/users/{userId}/reactivate` | `identity.user:write` |
| `POST /v1/identity/users/{userId}/resend-invite` | `identity.user:write` |
| `POST /v1/identity/users/{userId}/revoke-sessions` | `identity.user:write` |
| `POST /v1/identity/users/{userId}/reset-password` | `identity.user:write` |
| `GET /v1/identity/users/{userId}/finance-scope` | `identity.user:read` |
| `PUT /v1/identity/users/{userId}/finance-scope` | `identity.user:write` |
| `GET /v1/identity/finance-scope/selectable-companies` | `identity.user:write` |

`reset-password` é da fatia 3 da fila RBAC/Acessos (decisão do Ronaldo,
07/12/2026). Mesma permissão das demais rotas de ciclo de vida — não há
permissão própria para redefinir senha.

Quem recebe essas permissões (migrations 0049 e 0051/0052): grupo
`access_manager` (as oito, **sem nenhuma `finance.*`**), `owner` e `admin`
(as oito), `auditor` (somente as quatro de leitura).
`identity.user:write` acompanha `identity.user:read` na mesma semente: quem já
administra vínculo (`owner`, `admin`, `access_manager`) também administra o
ciclo de vida do usuário.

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
  "createdAt": "2026-12-02T12:00:00Z", "updatedAt": "2026-12-02T12:10:00Z",
  "archivedAt": null
}
```

`archivedAt` é `null` para grupo ativo e a data/hora do arquivamento para
grupo arquivado (RBAC-01C, #148); campo novo e opcional por valor — clientes
antigos que ignoram campo desconhecido não quebram.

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
  "version": 2, "permissionVersion": 7, "groups": [ /* vínculos */ ] }
```

`version` (concorrência otimista do PATCH administrativo) passou a vir em
toda resposta de usuário desde RBAC-01C/#148 — antes só existia no
armazenamento; sem o campo o cliente não tinha como montar o próximo PATCH.
`POST /v1/identity/users` e `.../resend-invite` devolvem o mesmo formato mais
`bootstrapToken` (token de bootstrap em claro, só nesta chamada e no replay
idempotente dela — nunca em `GET`).

### `GET /v1/identity/users/{userId}` (detalhe)

Rota nova (cartões Trello H9LmIIHA e KicFpqpU): devolve o mesmo formato acima
para um único usuário — mesmos campos (`id`, `email`, `name`, `status`,
`version`, `permissionVersion`, `groups`), sem hash de senha nem token.
`groups[].companyId` é a única informação de empresa vinculada nesta fatia
(não há lista de "empresas" separada do vínculo de grupo); `null` é vínculo em
todo o tenant.

- Requer `identity.user:read`, igual à listagem.
- `userId` inexistente **ou de outro tenant** (RLS: a consulta já filtra por
  `tenant_id` da sessão) → `404 USER_NOT_FOUND`, sem distinguir os dois casos
  (não vaza existência de usuário de outro tenant).
- Sem sessão → `401 UNAUTHENTICATED`; sem a permissão → `403` padrão do
  middleware de autorização.

## Escopo financeiro de CNPJ (#259, FIN-UI-01)

Independente do RBAC (seção "Regra de subconjunto" acima) e do vínculo de
login (`groups[].companyId`): controla quais CNPJs o usuário vê nas telas do
Financeiro (`identity.user_finance_company`, migration 0073). Decisão 4 de
`docs/design/financeiro-decisoes-2026-12-10.md`.

**Aplicação no servidor (#261, FIN-UI-02):** o Financeiro resolve o escopo do
ator **a cada requisição** (sem confiar em `financeCompanyIds` da sessão e sem
cache). `global` vale para todas as empresas não excluídas do tenant;
`restricted` vale exatamente pela lista (`restricted` vazio = nenhum CNPJ).
Empresa-alvo explícita fora do escopo responde `403 FINANCE_SCOPE_DENIED`,
inclusive a empresa ativa da sessão; consultas sem alvo já vêm filtradas. Sem
escopo resolvido (montagem incompleta ou chamador direto) o Financeiro falha
fechado com `503 FINANCE_SCOPE_UNAVAILABLE`; nunca trata ausência como
`global`. As duas montagens de `cmd/api` usam o mesmo ponto de wiring. A fonte
da resposta é o mesmo `finance_scope`/`user_finance_company` acima.

Cobertura desta fatia: títulos, aprovações, projeção de caixa e tetos de
aprovação. As rotas de Caixa (sessões, movimentos, pontos e lotes), os
caminhos de Caixa em `POST /approvals`, a decisão `cash_close`/`cash_batch` e
`POST /payments` por sessão/conta dependem da #261-A2. Título legado sem CNPJ
(`company_id` nulo) só é visível no escopo `global`. As rotas dev
`/_dev/finance` não são montadas na entrada de produção.

### `GET /v1/identity/users/{userId}/finance-scope`

```json
{ "userId": "uuid", "scope": "restricted", "companyIds": ["uuid", "uuid"],
  "permissionVersion": 7 }
```

`scope` é `"global"` (todo o tenant, default de usuário novo) ou
`"restricted"`. `companyIds` é sempre lista (nunca `null`); vazia quando
`scope` é `"global"` ou quando `restricted` ainda não tem nenhuma empresa
configurada (fail-closed: nenhuma visível até o gestor configurar).

### `PUT /v1/identity/users/{userId}/finance-scope`

Corpo: `{"scope":"restricted","companyIds":["uuid","uuid"]}`. Exige
`Idempotency-Key`; mesma regra de subconjunto da seção acima, aplicada à
visibilidade de CNPJ em vez de permissão de módulo/ação: administrador sem
escopo `global` só concede `restricted` com empresas que ele próprio alcança,
e não pode reduzir, remover nem substituir o escopo de um alvo que já é mais
amplo que o seu próprio. Resposta `200` no mesmo formato do `GET`.

### `GET /v1/identity/finance-scope/selectable-companies`

Lista as empresas que o gestor autenticado pode atribuir a outro usuário —
já filtrada pelo próprio alcance financeiro, para a tela não precisar
descobrir o limite tentando e recebendo `403 FINANCE_SCOPE_ESCALATION`:

```json
{ "items": [
  { "id": "uuid", "name": "Empresa Um", "document": "00.000.000/0001-00",
    "kind": "matriz", "status": "active" }
] }
```

Gestor com escopo `global` recebe todas as empresas não excluídas do tenant;
gestor `restricted` recebe só a própria lista; `restricted` sem nenhuma
empresa configurada recebe `items: []`.

### Criação atômica (`POST /v1/identity/users`)

Corpo aceita, opcionalmente: `{"financeScope":"restricted",
"financeCompanyIds":["uuid"]}`, gravado na **mesma transação** da criação do
usuário — fecha a janela em que o usuário fica `"global"` entre a criação e
um `PUT .../finance-scope` separado. Mesma regra de subconjunto do `PUT`
acima, avaliada contra o administrador autenticado antes de criar o usuário.

`financeScope` ausente ou vazio (política fail-closed decidida pelo Líder
Amparius, 10/12/2026, corrigindo o furo apontado no reteste r4): um
administrador com escopo `global` continua criando o usuário `"global"`
(default de `identity.create_invite`, compatibilidade com chamadores
anteriores a esta fatia); um administrador `restricted` cria o usuário
`"restricted"` com lista **vazia**, nunca `"global"` — omitir o campo não é
mais um caminho para contornar a regra de subconjunto acima (um
administrador restrito não podia pedir `global` explícito e não pode mais
obtê-lo só omitindo `financeScope`).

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

## Ciclo de vida de usuário (RBAC-01C, #148)

Desde 04/12/2026 existe um segundo fluxo de criação, **distinto** do legado
`POST /v1/auth/invite` (que continua existindo e sem a regra de subconjunto —
decisão pendente de aplicar ou não anti-escalada ao endpoint legado, não
tomada nesta fatia):

- `POST /v1/identity/users` cria usuário `pending_auth` e emite o token de
  bootstrap (mesmo mecanismo de `create_invite`), aceitando uma lista opcional
  de `groups: [{ groupId, companyId? }]` já na criação. Cada grupo passa pela
  regra de subconjunto do ADR 0056 §2: o administrador só atribui o que ele
  próprio cobre, na empresa do vínculo; grupo arquivado é recusado
  (`409 GROUP_ARCHIVED`). Idempotente pela mesma via de `POST /v1/identity/groups`
  (`identity.group_mutation_idempotency`): replay devolve o mesmo usuário e o
  **mesmo** `bootstrapToken` já emitido; corpo diferente sob a mesma chave →
  `409 IDEMPOTENCY_CONFLICT`; e-mail já cadastrado sob outra chave →
  `409 EMAIL_TAKEN`.
  **Decisão do Ronaldo (10/12/2026): a API aceita `groups` vazio.** Grupo sem
  usuários é normal e grupo não tem convite; o gestor/administrador edita o
  grupo e adiciona usuários, ou atribui um ou mais grupos na criação do usuário.
  A API não rejeita `groups` vazio (nenhum código de erro próprio). Decisão
  documentada; não há implementação nova associada.
- `PATCH /v1/identity/users/{userId}` altera `name` e/ou `status`
  (`active`/`disabled`; nunca `pending_auth`, que só é alcançado pelo convite).
  Pelo menos um dos dois é obrigatório (`400 VALIDATION_ERROR` se nenhum vier);
  o campo ausente não é alterado (correção pós-reteste de 07/12/2026 —
  migration 0068 substitui `identity.update_user_admin` para não exigir
  `status` só para renomear). Exige `version` vigente (concorrência otimista,
  `identity.app_user.version`, migration 0056); divergência →
  `409 VERSION_CONFLICT`. `GET /v1/identity/users` e o detalhe do usuário
  devolvem a `version` real da linha (nunca `0`) — era um defeito do reteste
  de 07/12/2026, corrigido na mesma correção.
- `POST /v1/identity/users/{userId}/deactivate` e `.../reactivate` são atalhos
  do mesmo PATCH para `disabled`/`active`, também exigindo `version`.
  Desativar **revoga imediatamente todas as sessões** do usuário
  (`RevokeAllRefreshTokens`, razão `user_disabled`) na mesma chamada — não
  espera o próximo clique com `pver` divergente.
- `POST /v1/identity/users/{userId}/resend-invite` só vale para usuário ainda
  `pending_auth` (`409 INVITE_NOT_PENDING` caso contrário); invalida qualquer
  token de bootstrap anterior não consumido antes de emitir o novo
  (`identity.invalidate_credential_tokens`, migration 0056) — nunca mais de um
  link de convite válido ao mesmo tempo.
  **Pré-condição de UI (API inalterada):** a tela bloqueia "Reenviar convite" para usuário pendente sem nenhum grupo ("Usuário sem grupo. Atribua um grupo antes de reenviar o convite." / es-419 "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación."); a API continua aceitando o reenvio sem grupo e emitindo token, que não ativa a conta até haver vínculo com permissão. Também bloqueia o usuário pendente com vínculos apenas em "Todo o tenant" (PR #257): "Vincule um grupo do usuário a uma empresa antes de reenviar o convite." (es-419: "Vincule un grupo del usuario a una empresa antes de reenviar la invitación."). Se a consulta de vínculos falhar, o botão fica disponível. O bloqueio não cobre grupo arquivado nem grupo sem permissão efetiva. A combinação "empresa vinculada direto ao usuário + vínculos só globais" não foi provada em hml; vale o bloqueio atual (decisão do Líder, 10/12/2026).
- `POST /v1/identity/users/{userId}/revoke-sessions` revoga todas as famílias
  de refresh sem alterar `status`/`version`: ação independente de desativar,
  para o caso de suspeita de token comprometido mantendo o usuário ativo. O
  access token de curta duração em uso permanece válido até expirar — só o
  refresh é invalidado.
- `POST /v1/identity/users/{userId}/reset-password` (fatia 3 da fila
  RBAC/Acessos, decisão do Ronaldo, 07/12/2026) redefine a senha de um
  usuário sem o token de bootstrap/recuperação. Corpo:
  `{"password":"...","version":1}`. Exige `version` vigente (mesma
  concorrência otimista do PATCH; divergência → `409 VERSION_CONFLICT`).
  `password` passa pela política D-PWD1 (mínimo 6 caracteres, letra e
  número; vazia inclusa) antes de qualquer hash — violação →
  `400 PASSWORD_POLICY`. Usuário ainda `pending_auth` (sem bootstrap
  concluído) não tem senha a redefinir — `409 USER_PENDING_ACTIVATION`; o
  caminho correto continua sendo `resend-invite`. Sucesso **revoga
  imediatamente todas as sessões** do usuário (`RevokeAllRefreshTokens`,
  razão `admin_password_reset`), mesmo padrão de `deactivate`. Resposta: o
  mesmo formato de usuário das demais rotas de ciclo de vida, sem o
  `password_hash`.
- Todas as mutações desta seção exigem `Idempotency-Key` como as demais.

### Correção de segurança preservada: usuário `disabled` não autentica

`POST /v1/auth/login` recusa um usuário `status = disabled` mesmo com a senha
correta, respondendo `403 ACCOUNT_DISABLED` e auditando o resultado
`'disabled'` em `identity.login_audit` — sem distinguir, na resposta, de
outras causas de recusa (nenhuma enumeração de contas desativadas por tentativa
de login).

## Arquivamento e exclusão de grupo (RBAC-01C, #148)

- `POST /v1/identity/groups/{groupId}/archive` marca `archived_at` em um grupo
  **customizado** (grupo-semente → `403 GROUP_PROTECTED`). Exige `version`
  vigente; divergência → `409 VERSION_CONFLICT`. Idempotente: arquivar um
  grupo já arquivado com a mesma versão devolve o estado atual sem erro.
  Grupo arquivado para de aceitar `PUT .../permissions` e novo vínculo
  (`409 GROUP_ARCHIVED` em ambos), mas o histórico de vínculo já gravado
  continua legível (`GET /v1/identity/users/{userId}/groups`) para auditoria.
  **Desarquivamento não existe nesta fatia** — fora de critério de aceite.
- `DELETE /v1/identity/groups/{groupId}` exclui definitivamente um grupo
  customizado **sem** nenhuma permissão nem vínculo de usuário
  (`409 GROUP_IN_USE` caso contrário, sugerindo arquivar em vez de excluir);
  grupo-semente → `403 GROUP_PROTECTED`. Exige `version` no corpo. Idempotente:
  grupo já inexistente no tenant devolve `204` (nada a fazer), coerente com
  `DELETE` REST.

## Erros

| Status | Código | Quando |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | corpo inválido, campo desconhecido, `code`/`name`/`moduleCode`/`action`/`recordScope` inválidos (inclui `recordScope: "own"`), `companyId` malformado, `Idempotency-Key` ausente |
| 401 | `UNAUTHENTICATED` | principal ausente no contexto (defesa em profundidade) |
| 403 | `PERMISSION_DENIED` | permissão efetiva ausente |
| 403 | `PERMISSION_ESCALATION` | administrador tentou conceder/atribuir acima do próprio acesso |
| 403 | `FINANCE_SCOPE_ESCALATION` | administrador tentou conceder escopo financeiro (CNPJ) maior que o próprio, ou alterar alvo já mais amplo — `PUT .../finance-scope` e criação atômica com `financeScope` |
| 403 | `GROUP_PROTECTED` | tentativa de editar grupo-semente |
| 403 | `RESERVED_GROUP` | tentativa de criar grupo com código de grupo-semente |
| 403 | `COMPANY_NOT_ALLOWED` | `companyId` do vínculo/grupo pertence a outro tenant (ou não existe) |
| 403 | `RECORD_SCOPE_UNSUPPORTED` | permissão herdada com `record_scope: "own"` (sem filtro por dono nesta versão) |
| 403 | `PERMISSION_VERSION_MISMATCH` | `pver` divergente (sessão revogada) |
| 403 | `NO_PERMISSION` | login/refresh/bootstrap sem permissão efetiva na empresa (mensagem fixa) |
| 404 | `GROUP_NOT_FOUND` | grupo inexistente no tenant |
| 404 | `USER_NOT_FOUND` | usuário inexistente no tenant |
| 409 | `IDEMPOTENCY_CONFLICT` | `Idempotency-Key` reutilizada com corpo diferente (mensagem: "Idempotency-Key reutilizada com corpo diferente") |
| 409 | `GROUP_CODE_TAKEN` | `code` de grupo já em uso, sob outra chave (mensagem: "código de grupo já está em uso") |
| 409 | `VERSION_CONFLICT` | versão do grupo ou do usuário vencida |
| 409 | `GROUP_IN_USE` | `DELETE` de grupo com permissão ou vínculo ainda ativo; arquive em vez de excluir |
| 409 | `GROUP_ARCHIVED` | nova matriz ou novo vínculo em grupo arquivado |
| 409 | `EMAIL_TAKEN` | `POST /v1/identity/users` com e-mail já cadastrado no tenant, sob outra chave |
| 409 | `INVITE_NOT_PENDING` | `resend-invite` para usuário que não está `pending_auth` |
| 400 | `PASSWORD_POLICY` | senha fora de D-PWD1 (bootstrap/complete, recovery/complete ou `reset-password`): menos de 6 caracteres, sem letra, sem número, ou vazia |
| 409 | `USER_PENDING_ACTIVATION` | `reset-password` para usuário ainda `pending_auth` (sem senha a redefinir) |
| 403 | `ACCOUNT_DISABLED` | `POST /v1/auth/login` com usuário `status = disabled`, mesmo com senha correta |
| 503 | `PERMISSION_VERSION_CHECK_FAILED` | falha ao conferir a versão de permissão (fail-closed) |
| 503 | `PERMISSION_RESOLUTION_FAILED` | falha de leitura da permissão efetiva (fail-closed) |
| 503 | `IDENTITY_UNAVAILABLE` | falha de banco/identidade |

### Exemplo — 403 `COMPANY_NOT_ALLOWED`

`PUT /v1/identity/users/{userId}/groups/{groupId}` com `companyId` de outro
tenant (ou inexistente). Nenhum vínculo é gravado.

```http
HTTP/1.1 403 Forbidden
Content-Type: application/json

{"code":"COMPANY_NOT_ALLOWED","message":"empresa não pertence ao tenant"}
```

A mensagem é a mesma para empresa de outro tenant e empresa inexistente: a
resposta não revela qual dos dois casos ocorreu. A mensagem do login
(`empresa não vinculada ao usuário`) é outra e pertence a outro contexto.

## Fora de escopo

- Desarquivamento de grupo: sem critério de aceite fechado nesta fatia.
- Aplicar a regra de subconjunto (anti-escalada) ao endpoint legado
  `POST /v1/auth/invite`: decisão pendente de Ronaldo — o invite legado segue
  sem essa checagem até decisão explícita.
- Frontend (telas de administração de usuário/grupo): não alterado nesta
  fatia.
- OIDC/MFA externo e NFS-e real seguem adiados (ADR 0056 §5).
