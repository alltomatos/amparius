# ADR 0062 — Matriz apta: quando um tenant pode operar módulos

## Status

Aceita (10/12/2026), issue #260 (FIN-UI-00), correção do parecer #260-A.

## Contexto

A issue #260 exige bloquear módulos operacionais (começando por Financeiro,
nesta sub-fatia) até o tenant ter uma empresa/matriz cadastrada. A primeira
versão de `TenantHasCompany` (`identity.company_registration.go`) checava só
"existe uma linha em `identity.company` não excluída para o tenant". O
parecer do Analista (`docs/qa/issue260a-company-registration-9f22a54-parecer.md`,
achado P1 "guard") encontrou essa checagem insuficiente: uma empresa
suspensa, ou com documento placeholder de hml (`cmd/seed-hml`, convenção
`...-HML`), ou sem nenhum estabelecimento matriz ainda vinculado, satisfazia
o guard e liberava os módulos mesmo sem cadastro real completo.

## Decisão

Um tenant tem **matriz apta** quando, e só quando, todas as condições a
seguir são verdadeiras:

1. Existe ao menos uma linha em `identity.company` com `tenant_id` do
   tenant, `deleted_at IS NULL`.
2. Essa empresa tem `status = 'active'` (uma empresa `suspended` não conta,
   mesmo existindo).
3. O `document` dessa empresa passa em `party.NormalizeCNPJ` — rejeita
   qualquer marcador legado/placeholder (ex.: `00.000.000/0000-HML` do
   seed de hml) e qualquer CNPJ com dígito verificador inválido.
4. Existe pelo menos um `identity.establishment` dessa empresa com
   `is_headquarters = true`, `deleted_at IS NULL` e `status = 'active'`
   (a matriz propriamente dita, distinta de uma filial).

Quando a empresa mais antiga do tenant (a candidata a matriz) não satisfaz
2-4, o tenant **não** tem matriz apta, mesmo tendo uma linha em
`identity.company`. `TenantHasCompany` passa a implementar exatamente esta
definição (não mais "existe uma linha"), e é o único predicado consultado
por `RequireTenantCompany` (bloqueio de módulos) e pela rota
`GET /v1/identity/company`.

### Estados cobertos (e testados em `company01a_registration_test.go`)

| Estado | `TenantHasCompany` |
| --- | --- |
| Sem nenhuma linha em `identity.company` | `false` |
| Empresa com documento placeholder (hml) | `false` |
| Empresa `status = 'suspended'` | `false` |
| Empresa ativa, documento válido, sem estabelecimento matriz ativo | `false` |
| Empresa ativa, documento válido, com estabelecimento matriz ativo | `true` |

### Tenants legados de hml

Os tenants semeados por `cmd/seed-hml` usam documentos placeholder
(`00.000.000/0000-HML`, `00.000.000/0001-HML`) deliberadamente não
atribuíveis — nunca devem aparecer como matriz apta. Com esta ADR, esses
tenants continuam bloqueados pelos módulos operacionais até alguém
substituir o cadastro por um CNPJ real pela rota de Configurações > Empresa
(ou por um saneamento futuro, fora desta sub-fatia — ver issue #260, item
"plano de saneamento de hml"). Nenhuma linha ou vínculo existente é
removida ou alterada só para calcular este predicado; `TenantHasCompany` é
uma consulta de leitura.

## Consequências

- `POST /v1/identity/companies` (cadastro da primeira empresa) continua
  usando a existência simples de qualquer linha não excluída (não o
  predicado "apta") para decidir se aceita um novo cadastro — isto é
  deliberado: mesmo uma empresa placeholder/suspensa ocupa a posição de
  matriz e não deve ser substituída silenciosamente por esta rota. Resolver
  um cadastro placeholder é saneamento (fora desta sub-fatia), não um novo
  `POST`.
- O bloqueio de módulos (`RequireTenantCompany`) e a tela (`GET
  /v1/identity/company`) sempre usam o predicado "apta" completo.
- Fora de escopo nesta ADR: a lista central de módulos bloqueados (hoje só
  Financeiro) e o bootstrap de tenant sem empresa (login/ativação) — ambos
  tratados como #260-A2, após o aceite desta sub-fatia.
