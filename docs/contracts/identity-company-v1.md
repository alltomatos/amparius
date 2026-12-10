# Contrato identity-company-v1 (issue #260, FIN-UI-00 — sub-fatia A)

Cadastro da matriz (primeira empresa do tenant) e de filiais. Modelo de dados
reaproveitado do ADR 0007: `identity.company` é a empresa/entidade legal
(CNPJ raiz); `identity.establishment` é o estabelecimento (matriz quando
`is_headquarters = true`, filial quando `false`), sempre vinculado a uma
`company`.

## Rotas

| Rota | Permissão | Descrição |
| --- | --- | --- |
| `GET /v1/identity/company` | `identity:read` | `{ "hasCompany": bool }` — usada pela tela/pelo cliente para decidir se roteia para Configurações > Empresa. |
| `POST /v1/identity/companies` | `identity:write` | Cadastra a matriz (empresa + estabelecimento matriz). Só funciona enquanto o tenant não tiver nenhuma empresa. |
| `POST /v1/identity/companies/{companyId}/establishments` | `identity:write` | Cadastra uma filial (estabelecimento `is_headquarters=false`) sob uma empresa já existente **no mesmo tenant**. |

Todas exigem `Idempotency-Key` (replay seguro via
`identity.group_mutation_idempotency`, a mesma tabela de mutação RBAC —
reaproveitada porque o formato `(tenant_id, idempotency_key, operation,
request_hash, result)` já serve qualquer mutação administrativa).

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
alfanumérico 2026).

Respostas:
- `201` — `{ "companyId": "...", "establishmentId": "..." }`.
- `400 VALIDATION_ERROR` — CNPJ inválido ou campo obrigatório ausente.
- `409 COMPANY_ALREADY_REGISTERED` — o tenant já tem empresa; esta rota só
  cadastra a primeira.
- `409 IDEMPOTENCY_CONFLICT` — mesma chave, corpo diferente.

### `POST /v1/identity/companies/{companyId}/establishments`

Corpo: `{ "document": "...", "name": "...", "street"/"number"/"city"/"state"/"zip" opcionais }`.

Respostas:
- `201` — `{ "establishmentId": "..." }`.
- `400 VALIDATION_ERROR` — CNPJ inválido ou `name` ausente.
- `404 COMPANY_NOT_FOUND` — `companyId` não existe **no tenant da sessão**
  (RLS: não distingue "não existe" de "é de outro tenant" — não vaza
  existência cross-tenant).
- `409 IDEMPOTENCY_CONFLICT`.

## Bloqueio de módulos sem empresa (regra 1 do Ronaldo, 10/12/2026)

Enquanto `GET /v1/identity/company` responder `hasCompany: false`, as rotas
de Financeiro (`/v1/finance/*`) respondem **409 `TENANT_COMPANY_NOT_REGISTERED`**
em vez de executar a operação — enforcement em `identity.RequireTenantCompany`,
aplicado em `cmd/api/main.go` sobre `finance.AuthenticatedRoutes` /
`finance.ApprovalAuthenticatedRoutes`. A mensagem distingue:

- Quem tem `identity:write` (pode configurar): *"A empresa ainda não foi
  cadastrada; cadastre em Configurações > Empresa antes de usar este
  módulo."*
- Quem não tem: *"A empresa ainda não foi cadastrada. Peça a um
  administrador para concluir o cadastro."*

As próprias rotas `identity.CompanyRoutes` nunca passam por esse bloqueio —
é o único caminho para o tenant sair do estado sem empresa.

**Pendência explícita (fora desta sub-fatia):** o bloqueio hoje cobre
Financeiro; estender a outros módulos operacionais (`funeral`, `cemetery`,
`cremation`, `inventory`, conforme a lista "núcleo vs. opcional" do ADR 0007)
é repetir o mesmo `strings.Contains` de padrão de rota em `main.go` — trabalho
mecânico, mas não feito aqui para manter o diff revisável.

## Concorrência

Duas chamadas simultâneas de `POST /v1/identity/companies` no mesmo tenant
são serializadas por `pg_advisory_xact_lock(hashtext(tenant_id))` dentro da
transação: só uma cria a empresa, a(s) outra(s) recebe(m)
`COMPANY_ALREADY_REGISTERED`. Cobertura: `TestCompany01BConcurrentMatrizRegistration`
(5 goroutines concorrentes, exatamente 1 sucesso).

## Fora de escopo nesta sub-fatia (planejadas como #260-B/C/D)

- Cofre de certificado digital (upload, validade, cadeia, titular).
- Logomarca e ADR formal empresa/estabelecimento (ADR 0007 já cobre o
  suficiente para este contrato; uma atualização formal fica para #260-C).
- Saneamento de hml (tenants com CNPJ placeholder).
