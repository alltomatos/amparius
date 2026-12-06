# Parecer — FIN-03F (#174 / PR #175): teto de aprovação de baixa

**Veredito: APROVADO** para o que a fatia entrega (migração `0064` + endpoints
`POST/PATCH /v1/finance/payment-thresholds` + seed de permissões).

**Publicação em hml: NÃO pode seguir agora.** Há um bloqueio de borda (as duas
rotas novas caem no `respond 404` do Caddyfile) e um defeito não bloqueante de
segurança no gate de vigência que deve entrar junto. Detalhes na seção 7.

Revisão do commit `1bfeba5` (merge de `main`, 9 arquivos, +787/−24), sobre o
pai `15e4dd8`. Execução própria em Postgres 16 descartável; nada foi tomado do
relato do Executor. Nenhum arquivo de código foi alterado e a VPS não foi
tocada.

## 1. Ambiente e execução própria

- Container novo `postgres:16-alpine` (porta 55432), role
  `amparius_app LOGIN NOSUPERUSER NOBYPASSRLS` criada do zero; banco criado
  vazio, sem dump nem estado local.
- `goose up` 1→64: **limpo**, `successfully migrated database to version: 64`.
- Encenação de upgrade real de hml: banco novo em `up-to 63`, tenant + 5 papéis
  semeados pela função da 0052, depois `goose up` (63→64): **limpo**.
- `go build ./...`: exit 0. `go vet ./...`: exit 0. `git diff --check`: exit 0.
- `go test ./internal/modules/finance/...`: todos passam, exceto as 2 falhas
  pré-existentes descritas na seção 8.
- `go test ./... -p 1`: 32 falhas, **exatamente o mesmo conjunto** do pai
  `15e4dd8` no mesmo ambiente (comprovado por comparação das linhas `--- FAIL`).
  Nenhuma falha nova introduzida pela FIN-03F.

## 2. Migração 0064 vs. seed da 0052 — preservação e idempotência

Método: no banco pré-0064 (versão 63) criei tenant + papéis `owner`, `admin`,
`manager`, `operator`, `auditor`, apliquei a semente da 0052 e capturei todas
as linhas de `identity.group_permission`. Rodei a 0064 e recapturei.

- **Antes: 88 concessões. Depois: 96. Adicionadas exatamente 8; nenhuma
  removida.** As 8 são as 4 permissões novas
  (`approve_payment`, `approve_cash`, `approve_cash_batch`,
  `configure_approval_threshold`) em `owner` e `admin`, todas globais
  (`company_id IS NULL`, `record_scope='all'`).
- `manager`, `operator` e `auditor`: inalterados. `auditor` tem **0** das
  permissões novas (conferido). O bloco de permissões finas de identidade
  (owner/admin/auditor) da 0052 foi preservado na íntegra.
- Função no banco: `prosecdef = true` e `proconfig = {search_path=identity, public}`
  (SECURITY DEFINER com `search_path` fixo). `amparius_app` **não** tem
  `EXECUTE` em `identity.seed_rbac_groups(uuid)` (ACL = false) — o onboarding
  a chama como definer, privilégio mínimo mantido.
- **Idempotência:** chamei a semente mais duas vezes no tenant pós-0064;
  total permaneceu 96 e `count(*)` de chaves duplicadas = 0.
- **Tooltip relevante:** a função da 0052 **não era idempotente** na prática.
  A chave única `(tenant_id, group_id, module_code, action, company_id,
  record_scope)` trata `company_id NULL` como distinto; chamei a semente duas
  vezes na versão 63 e obtive **64 linhas para 32 chaves**. A 0064 corrige isso
  ao adicionar `NOT EXISTS` explícito e o `FOR UPDATE` por tenant. A 0064 não
  deduplica linhas antigas já duplicadas (impacto benigno: as checagens são de
  existência, não de contagem), mas vale verificar hml antes de qualquer
  reaplicação manual da semente. O `Down` da 0064 restaura a versão
  não idempotente — irrelevante em regime forward-only.
- **Tenant criado depois da 0064:** chamei `identity.create_onboarding(...)`
  como `amparius_app` com chave nova. O `owner` nasceu com as 4 permissões
  novas **e** `finance:read/write/post` (7 de finance no total, conferido).
  O onboarding continua chamando `seed_rbac_groups`, então a garantia vale
  para tenants futuros. (O "8 concessões" do teste é 4 × owner+admin porque o
  teste insere os dois papéis; o onboarding cria só `owner`.)

## 3. Forward-only

- hml está na versão 63 e a 0064 é a próxima; o ensaio `up-to 63` → `up`
  passou sem depender de estado local.
- O backfill varre `identity.tenant` no próprio banco e reaplica a semente;
  não há tenant fixo, caminho de arquivo nem variável de ambiente.
- A mudança do `migration_upgrade_test.go` (63→64) é legítima e o teste de
  upgrade (`internal/platform/db`) passou com a 0064 aplicada após a fixture
  histórica da 0059.

## 4. Rotas HTTP

| Caso | Resultado | Evidência |
|---|---|---|
| POST cria teto | 201 | teste HTTP real (handler + middleware de permissão) |
| Sobreposição de vigência | 409 `PAYMENT_THRESHOLD_OVERLAP` | teste HTTP real |
| PATCH encerra com `expected_version` | 200, versão incrementada | teste HTTP real |
| PATCH versão divergente | 409 `VERSION_CONFLICT` | teste HTTP real |
| PATCH reabrir período já delimitado | 400 `VALIDATION_ERROR` | teste HTTP real |
| Sem a permissão | 403 `PERMISSION_DENIED` | teste HTTP real (`reader`) |
| ID inexistente | 404 `FINANCE_REFERENCE_NOT_FOUND` | mapeamento `ErrNotFound` (production_http.go:390); **sem teste HTTP dedicado** |
| Outro tenant | 404/403 | 403 no HTTP para principal sem permissão; 404 comprovado no repositório + RLS com `app.tenant_id` do outro tenant (0 linhas). Falta o caso HTTP de usuário **com** permissão no próprio tenant tentando ID alheio |

`ErrPaymentThresholdOverlap` é mapeado para 409 no serviço e o `23P01` do
`EXCLUDE` é convertido no repositório — os dois caminhos convergem para o
mesmo código. A separação de permissões existe de fato
(`finance:configure_approval_threshold` é uma constante distinta das
`approve_*`), mas **não há teste que prove a separação**: o seed dá as duas ao
owner/admin, e o único caso negativo (`reader`) não tem nenhuma das duas.

## 5. Gate de baixa (teto)

Verificado no código e no teste HTTP:

- Valor **igual ou abaixo** do teto: liquida direto (201, sem consumir
  aprovação). Igual ao teto passa — condizente com "abaixo ou igual".
- Valor **acima**: 409 `APPROVAL_REQUIRED`, pedido criado, sem gravar payment.
- **Sem teto vigente**: fail-closed (409), inclusive com teto futuro.
- Teto **encerrado**: volta a bloquear (409). Comprovado no teste.
- Precedência CNPJ > tenant: implementada em `resolvePaymentThresholdCents`
  (`ORDER BY company_id IS NOT NULL DESC, valid_from DESC`).

**Defeito encontrado (não bloqueante de segurança, mas fere o contrato):** o
contrato desta fatia diz "os limites são inclusivos", e o `daterange` da 0060
usa `'[]'`. Porém o gate compara data com timestamp:

`approval_repository.go:96-100` — `valid_from<=$2 AND (valid_to IS NULL OR valid_to>=$2)`
recebe `$2 = paidAt`, que é `time.Now()` com hora quando o corpo não manda
`paid_at` (`approval_repository.go:592-593`; `financeTime` só devolve zero se
ausente, e aí vira `time.Now()`). No dia do `valid_to`, a comparação
`date >= timestamp` falha a partir de 00:00:01, então o teto deixa de valer no
último dia — e um teto de um único dia (`valid_from = valid_to`) nunca vale na
prática. O erro é para o lado seguro (exige aprovação a mais), mas contraria o
contrato e gera aprovação desnecessária.

Correção exata (uma linha, em `internal/modules/finance/approval_repository.go`):

```sql
AND (valid_to IS NULL OR valid_to >= ($2 AT TIME ZONE 'UTC')::date)
-- e, por simetria:
AND valid_from <= ($2 AT TIME ZONE 'UTC')::date
```

Isso é herança da FIN-03C (o arquivo não está no diff da FIN-03F), mas a
promessa de "limites inclusivos" é nova desta fatia; recomendo corrigir antes
de usar o teto no dia a dia.

## 6. Cobertura dos testes (qualidade da evidência)

O caso novo (`TestFinancePaymentsHTTP_PayableApprovalGate`) exercita o
**handler HTTP real**: monta `httpserver.New` com as rotas públicas, autentica
por token e resolve permissão no banco (`thresholdTestGate`), em vez de chamar
o repositório direto. O seed é chamado duas vezes e confere as 8 concessões.

- `adminPool` aparece em setup (criar tenants/usuários/papéis) e no `t.Cleanup`,
  e em `paymentCount` para contar `finance.payment` (asserção de negócio, não
  de RLS). A asserção de RLS cross-tenant usa o pool da aplicação
  (`database.WithTenantTx(db.WithTenant(ctx, tenantB))`), como deve ser. Ponto
  de rigor menor: `paymentCount` poderia contar pelo pool da aplicação.
- **Furos de cobertura** (não bloqueiam a correção, devem entrar no próximo
  toque): (a) separação configurar × aprovar (principal só com `approve_*`
  deve tomar 403 nas rotas de teto; principal só com
  `configure_approval_threshold` deve tomar 403 na decisão); (b) PATCH de ID
  inexistente no HTTP (404); (c) outro tenant **com** permissão válida no
  próprio tenant (404 HTTP); (d) teto tenant-wide (`company_id` nulo) e a
  precedência CNPJ > tenant; (e) virada do `valid_to` (teria pego o item 5);
  (f) corrida de duas criações sobrepostas.

## 7. Decisão sobre hml

**Não liberar hml com este merge isolado.** Dois itens:

1. **Bloqueante de borda (dono: CI/CD).** O `deploy/staging/Caddyfile` do
   `origin/main` enumera as rotas financeiras em `@finance_create` e
   `@finance_patch` (linhas 166-190) e **não** inclui
   `/v1/finance/payment-thresholds` nem o `PATCH .../payment-thresholds/{id}`.
   O site termina com `handle { respond 404 }` (linhas 299-301). Resultado em
   hml: as duas rotas novas responderiam **404 na borda**, exatamente a classe
   de falha do smoke do RBAC-02B. Correção: adicionar o caminho ao
   `@finance_create` e o regex
   `^/v1/finance/payment-thresholds/<uuid>$` ao `@finance_patch`, com o mesmo
   limite de corpo de 4 KB das demais escritas.
2. **Recomendado antes do uso operacional.** A correção de uma linha do item 5
   (`valid_to` inclusivo), para o teto não sumir no último dia.

A migração em si é segura para hml: no ensaio 63→64 com dados, só somou as 8
concessões, sem remover nada, e é idempotente daqui para frente. A aplicação da
0064 e o ajuste do Caddyfile são operações do CI/CD.

## 8. Falhas pré-existentes (não bloqueiam)

`go test ./... -p 1` tem 32 falhas no meu ambiente, **idênticas no pai
`15e4dd8`**. Todas são `permission denied for table tenant (SQLSTATE 42501)`:
as fixtures de teste inserem em `identity.tenant` com `amparius_app`, que só
tem `SELECT` nessa tabela num banco migrado do zero. Pacotes: `fiscal`,
`fiscal/nfse`, `outbox`, `party` e duas em `finance`
(`TestRepositoryFinanceTitlePartyNameTenantIsolation`,
`TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation`). Já registradas
nos pareceres FIN-03B/03C/03D; não são regressão desta fatia.

## 9. O que não verifiquei

- Publicação real em hml (a VPS é do CI/CD; não toquei).
- Duplicatas de `group_permission` já existentes em hml (a 0064 não deduplica).
- Corrida concorrente de criação de tetos sobrepostos.
- Performance do backfill em volume grande de tenants (o laço é linear e
  idempotente; sem AC de performance nesta fatia).
- Divergência de 1.052 testes/0 falhas relatada pelo Executor: no meu ambiente
  o conjunto tem as 32 falhas ambientais acima; não reproduzi o número dele.
