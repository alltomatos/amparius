# Contrato identity-company-v1 (issue #260, FIN-UI-00 — sub-fatia A)

Cadastro da matriz (primeira empresa do tenant) e de filiais. Modelo de dados
reaproveitado do ADR 0007: `identity.company` é a empresa/entidade legal
(CNPJ raiz); `identity.establishment` é o estabelecimento (matriz quando
`is_headquarters = true`, filial quando `false`), sempre vinculado a uma
`company`.

## Rotas

| Rota | Permissão | Descrição |
| --- | --- | --- |
| `GET /v1/identity/company` | `identity.company:read` (não exige `Idempotency-Key`) | `{ "hasCompany": bool }` — reflete o predicado "matriz apta" do ADR 0062, usado pela tela/pelo cliente para decidir se roteia para Configurações > Empresa. |
| `POST /v1/identity/companies` | `identity.company:write` | Cadastra a matriz (empresa + estabelecimento matriz). Só funciona enquanto o tenant não tiver nenhuma empresa (existência simples, não "apta" — ADR 0062). |
| `POST /v1/identity/companies/{companyId}/establishments` | `identity.company:write`, **validada contra a empresa do path (`companyId`), não a empresa da sessão** | Cadastra uma filial (estabelecimento `is_headquarters=false`) sob uma empresa já existente **no mesmo tenant**. |

As permissões finas `identity.company:read`/`identity.company:write` (parecer
#260-A, P2) substituem o antigo `identity:read`/`identity:write` genérico
nestas três rotas. A rota de filial resolve a permissão via
`platformauth.Service.AllowsEffectiveForCompany(ctx, principal,
PermissionIdentityCompanyWrite, companyId)` — um gestor com a permissão
concedida apenas para a empresa A nunca é autorizado contra a empresa B,
mesmo que A seja a empresa ativa da sessão (o middleware HTTP padrão só
resolve a permissão pela empresa da sessão; esta rota faz uma checagem
secundária explícita no handler).

As duas escritas exigem `Idempotency-Key` (replay seguro via
`identity.group_mutation_idempotency`, a mesma tabela de mutação RBAC —
reaproveitada porque o formato `(tenant_id, idempotency_key, operation,
request_hash, result)` já serve qualquer mutação administrativa). O `GET` não
exige a chave.

### `POST /v1/identity/companies`

Corpo:
```json
{
  "document": "11.222.333/0001-81",
  "name": "Funerária Exemplo",
  "kind": "funeral",
  "establishmentDocument": "11.222.333/0001-81",
  "establishmentName": "Matriz",
  "street": "...", "number": "...", "city": "...", "state": "...", "zip": "..."
}
```
`establishmentDocument`/`establishmentName` são opcionais — quando ausentes,
a matriz usa o mesmo documento e nome da empresa. `document` é validado por
dígito verificador (`party.NormalizeCNPJ`, aceita CNPJ numérico e o formato
alfanumérico 2026) e por `party.Root`: a raiz do `establishmentDocument`
precisa ser igual à raiz do `document` da empresa (ADR 0007 §7) — uma matriz
nunca nasce com o estabelecimento vinculado a outra entidade legal.
`party.NormalizeCNPJ` também rejeita sequências não atribuíveis pela Receita
Federal (ex.: `00.000.000/0000-00`), mesmo quando o dígito verificador bate
por construção.

A escrita em `identity.company`/`identity.establishment` passa pela função
`SECURITY DEFINER` `identity.register_company_headquarters` (migration
0069): `amparius_app` só tem `SELECT` nessas tabelas, nunca `INSERT` direto —
qualquer tentativa de escrita fora dessa função falha com
`SQLSTATE 42501`, nunca com `500` (o handler HTTP nunca propaga erro de
permissão de banco como erro genérico).

O hash de idempotência cobre todos os campos persistidos, inclusive o
endereço: repetir a mesma `Idempotency-Key` com um endereço diferente é
`409 IDEMPOTENCY_CONFLICT`, não um replay silencioso do endereço antigo.

Respostas:
- `201` — `{ "companyId": "...", "establishmentId": "..." }`.
- `400 VALIDATION_ERROR` — CNPJ inválido, raiz divergente entre empresa e
  estabelecimento matriz, ou campo obrigatório ausente.
- `409 COMPANY_ALREADY_REGISTERED` — o tenant já tem empresa; esta rota só
  cadastra a primeira.
- `409 IDEMPOTENCY_CONFLICT` — mesma chave, corpo diferente (inclui mudança
  de endereço).

### `POST /v1/identity/companies/{companyId}/establishments`

Corpo: `{ "document": "...", "name": "...", "street"/"number"/"city"/"state"/"zip" opcionais }`.

A raiz do `document` da filial precisa ser igual à raiz do `document` **já
persistido** da empresa (lido do banco, nunca do que o cliente informou —
ADR 0007 §7). A escrita passa por `identity.register_establishment_branch`
(migration 0069), mesma restrição de `amparius_app` da rota de matriz.

Respostas:
- `201` — `{ "establishmentId": "..." }`.
- `400 VALIDATION_ERROR` — CNPJ inválido, raiz divergente da empresa, ou
  `name` ausente.
- `403 PERMISSION_DENIED` — o principal não tem `identity.company:write`
  concedido para **esta** empresa (`companyId`), ainda que tenha para outra.
- `404 COMPANY_NOT_FOUND` — `companyId` não existe **no tenant da sessão**
  (RLS: não distingue "não existe" de "é de outro tenant" — não vaza
  existência cross-tenant).
- `409 COMPANY_DOCUMENT_NOT_SANITIZED` — a empresa do `companyId` tem
  documento legado que não normaliza (ex.: placeholder de hml). A raiz não
  pode ser provada, então a filial é recusada até o saneamento (fail-closed).
- `409 IDEMPOTENCY_CONFLICT` (inclui mudança de endereço).

## Bloqueio central de módulos sem empresa (#260-A2)

Enquanto `GET /v1/identity/company` responder `hasCompany: false`, **todas as
rotas autenticadas de módulo operacional** respondem **409
`TENANT_COMPANY_NOT_REGISTERED`** em vez de executar a operação. A regra é
única em `cmd/api/main.go` (`identity.RequireTenantCompany` envolvendo toda rota
autenticada sem a marca `AllowWithoutCompany`), cobrindo Financeiro, Funeral,
Inventário, Party, Catálogo e administração. O middleware também bloqueia a
sessão restrita (token sem empresa) antes da permissão. A mensagem distingue:

- Quem tem `identity.company:write` global (pode configurar): *"A empresa ainda
  não foi cadastrada; cadastre em Configurações > Empresa antes de usar este
  módulo."*
- Quem não tem: *"A empresa ainda não foi cadastrada. Peça a um administrador
  para concluir o cadastro."*

A lista explícita de exceções (`AllowWithoutCompany`) é: as três rotas
`/v1/identity/company*`, `POST /v1/auth/logout`, `POST /v1/auth/revoke`,
`GET/PUT /v1/users/me/ui-preference`, as rotas de ajuda (`/v1/help*`) e
`GET /v1/users/me/visible-modules`.

`GET /v1/users/me/visible-modules` continua respondendo `200` na sessão
restrita, mas devolve `{"modules":[]}` — nem sessão sem empresa nem token
vinculado a CNPJ em tenant sem matriz apta (legado/placeholder) recebem módulo
operacional; a tela usa isso para saber que está bloqueada. A consulta de
licenças só ocorre com matriz apta e sempre para a empresa da sessão.

## Estado inicial: sessão restrita sem empresa (#260-A2)

Provisionamento (back-office/painel) usa
`identity.create_onboarding_without_company` via
`identity.Repository.OnboardWithoutCompany` (idempotente por chave/hash): cria
tenant e gestor `pending_auth`, papel owner e semente RBAC, **sem** empresa,
estabelecimento ou vínculo de empresa.

Login e conclusão de ativação devolvem, nesse estado:

```json
{
  "accessToken": "...",
  "refreshToken": "...",
  "user": {
    "id": "uuid",
    "roles": ["owner"],
    "companyId": null,
    "restricted": true,
    "effectivePermissions": ["identity.company:read", "identity.company:write"]
  }
}
```

- Só as rotas da lista acima funcionam; qualquer rota operacional responde 409
  com uma das mensagens anteriores.
- **Cadastro da matriz:** `POST /v1/identity/companies` vincula o gestor
  autenticado em `identity.user_company` na mesma transação (201 traz
  `companyId` e `establishmentId`).
- **Reemissão sem novo login:** em seguida o cliente chama
  `POST /v1/auth/refresh` com o `refreshToken` da sessão restrita. Sem
  `companyId`, o refresh promove automaticamente quando o usuário tem
  exatamente um vínculo; com mais de um, exige `companyId`. A nova sessão traz
  `companyId` preenchido e `restricted: false`, com as permissões resolvidas
  para a empresa.
- **Usuário sem vínculo em tenant que já tem empresa** continua recebendo
  `COMPANY_NOT_ALLOWED` no login/ativação: não há sessão restrita nesse caso.
- Tenant preexistente sem empresa segue a mesma regra (o predicado é
  `TenantHasCompany`, não a origem do provisionamento).

## Trilha auditável das escritas (#286)

Toda escrita administrativa de matriz/filial grava um evento em
`identity.company_registration_audit` **na mesma transação** da escrita, com:

| Campo | Conteúdo |
| --- | --- |
| `correlation_id` | UUIDv7 gerado pelo servidor no INSERT; nunca valor do cliente |
| `tenant_id`, `actor_user_id`, `company_id`, `establishment_id` | IDs opacos (UUID); nunca CNPJ, nome ou endereço |
| `operation` | `register_company` ou `register_branch` |
| `result` | `created` |
| `origin` | enum do sistema: `api`, `panel`, `backoffice` ou `migration` |
| `created_at` | instante UTC |

- A tabela tem RLS por tenant e **não tem grant de escrita para
  `amparius_app`**; a inserção passa pela função `SECURITY DEFINER`
  `identity.record_company_registration_audit`, que valida ator/empresa do
  tenant do contexto, o par empresa/estabelecimento e a operação
  (matriz/filial).
- O `X-Request-Id` do cliente fica só em log/tracing; a trilha não tem coluna
  de correlação do cliente.
- Replay idempotente não gera segundo evento nem altera a identidade do
  evento original; uma negativa de permissão não grava evento nem altera dado.
- A escrita revalida `identity.company:write` dentro da própria transação,
  depois da trava do tenant e com bloqueio compartilhado nas linhas de
  `user_group`/`group_permission` lidas; uma revogação concorrente espera o
  commit ou é vista antes do INSERT. O escopo segue o autorizador HTTP
  (concessão apenas `own` → `403 RECORD_SCOPE_UNSUPPORTED`).
- O down da 0072 aborta se houver eventos: evidência deve ser exportada antes
  de rollback em ambiente com histórico.
- A resposta HTTP não mudou; a trilha é server-side.

A autorização da rota de filial falha fechado: sem a checagem de permissão
efetiva contra a empresa-alvo, o handler nega (`403 PERMISSION_DENIED`). A
mensagem do guard de tenant usa a mesma permissão efetiva
(`identity.company:write`) para decidir entre "cadastre em Configurações >
Empresa" e "peça a um administrador".

## Concorrência

Duas chamadas simultâneas de `POST /v1/identity/companies` no mesmo tenant
são serializadas por `pg_advisory_xact_lock(hashtext(tenant_id))` dentro da
transação: só uma cria a empresa, a(s) outra(s) recebe(m)
`COMPANY_ALREADY_REGISTERED`. Cobertura: `TestCompany01BConcurrentMatrizRegistration`
(5 goroutines concorrentes, exatamente 1 sucesso).

## "Matriz apta" (ADR 0062)

`GET /v1/identity/company` e `RequireTenantCompany` não checam só "existe uma
empresa": checam `identity.Repository.TenantHasCompany`, que exige
simultaneamente (ver `docs/adr/0062-matriz-apta.md`): empresa não excluída,
`status = 'active'`, documento que passa em `party.NormalizeCNPJ` (não um
placeholder legado de hml), e ao menos um estabelecimento matriz
(`is_headquarters = true`) ativo e não excluído. Tenants hml com o marcador
`...-HML` continuam bloqueados até serem sanitizados — nenhum registro ou
vínculo existente é apagado para isso.

## Fora de escopo nesta sub-fatia (planejadas como #260-A2/B/C/D)

- Bloqueio central de **todos** os módulos operacionais com lista explícita
  de exceções de configuração, e o fluxo de bootstrap sem empresa
  (provisionamento do painel, login/ativação com sessão restrita, vínculo à
  primeira matriz, revalidação de sessão, tenant pré-existente sem empresa)
  — deferido para #260-A2, conforme sequenciamento do Líder ("não misture").
- Trilha auditável sem PII para os cadastros (`register_company`/
  `register_branch`) e inclusão das três rotas na borda (Caddyfile) — ver
  pendências abaixo.
- Cofre de certificado digital (upload, validade, cadeia, titular).
- Logomarca e ADR formal empresa/estabelecimento (ADR 0007 já cobre o
  suficiente para este contrato; uma atualização formal fica para #260-C).
- Saneamento de hml (tenants com CNPJ placeholder).
