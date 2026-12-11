# Reteste focado da #263 — P2 do `company_id` em `1557573`

**11/12/2026 — `1557573` sobre `da4318f`, branch `feat/263-titles-idempotency`, commit local (sem push, sem merge, sem deploy).** Parecer novo, sem commit. Só os 3 arquivos do delta e as evidências locais abaixo. CI do GitHub não foi usada como gate (decisão de 06/12).

**Veredito.**
**(a) Merge liberado para `1557573`.** O P2 do parecer de `da4318f` está fechado: `201`, detalhe e listagem devolvem o mesmo `company_id`, o legado sem CNPJ continua `null` nas duas leituras e a reclassificação de centro de custo não regrediu. As sete mutações que quebram o comportamento essencial derrubam a suíte, inclusive as duas que antes sobreviviam (limite do handler e vencimento de parcela).
**(b) Além da publicação:** o que resta é dependência de publicação da fatia com tela (§7) e três P3 de cobertura (§8) — nenhum bloqueia merge nem publicação futura.
**(c) Não provado:** resolução real do escopo pelo middleware da #261 (injetado no teste), comportamento em hml (nada publicado) e concorrência com carga real/`serializable` (§7).

## Ambiente e gates locais

- PostgreSQL 16.16 (`postgres:16`, porta 60433), banco novo `amparius_263r`, `goose` na versão 74, papel `amparius_app` com `rolsuper=f`, `rolbypassrls=f`, RLS ligada. Nada no repositório foi alterado; senhas do contêiner descartável foram repostas para conectar.
- `AMPA_TEST_POSTGRES_DSN` (app) e `AMPA_TEST_POSTGRES_ADMIN_DSN` (admin) nesse banco; `go1.24.5 windows/amd64`.
- Sondas próprias e mutações rodaram em worktree descartável de `1557573`, removido ao fim; o worktree de trabalho ficou limpo (só arquivos não rastreados de outras sessões).

```text
go test ./internal/modules/finance/ -count=1                                      ok   24.739s
go test ./cmd/api/ -count=1                                                       ok    0.402s
go test -race ./internal/modules/finance/ \
  -run "TestFinanceProductionHTTPPostgres/criação_de_título_idempotente"          ok    4.778s
go build ./...                                                                    GO_BUILD_ALL_OK
go vet ./internal/modules/finance/ ./cmd/api/                                     sem saída
node scripts/help/build.mjs --check                                               HELP_OK: 33 páginas, índice 4194 bytes gzip
git diff --stat da4318f..1557573                                                  3 arquivos, +231/-16
```

`gofmt`: a árvore de trabalho está em CRLF (`core.autocrlf=true`) e o `gofmt -l` marca os arquivos do diretório; normalizados para LF, `repository.go`, `production_http.go` e `production_http_integration_test.go` saem limpos do `gofmt` (confirma o relato do Engenheiro Go).

## 1. Delta de `1557573` e P2 fechado

`git diff --name-status da4318f..1557573` mostra exatamente os 3 arquivos do relato — nenhum handler, nenhuma migração (schema continua 74):

```text
M docs/contracts/finance-titles-payments-v1.md
M internal/modules/finance/production_http_integration_test.go
M internal/modules/finance/repository.go
```

Leitura do código confirma a correção nos três pontos: `GetTitleByID` (`repository.go:550`), `listTitles` (`:721-724`) e `titleColumns`/`scanTitle` da reclassificação (`:601`, `:670`). `scanTitle` só tem dois chamadores, ambos em `ReclassifyTitleCostCenter` sobre `titleColumns`, então não sobra caminho que escaneie a linha com uma coluna a menos.

Sonda própria por rota (título com principal da empresa A, duas parcelas): `201`, `GET /v1/finance/titles/{id}` e o item da `GET /v1/finance/titles` devolveram **o mesmo UUID** da empresa A; o corpo do `201` não traz `installments`. Título legado inserido com `company_id NULL` responde `company_id: null` no detalhe **e** na listagem. `PATCH /v1/finance/titles/{id}/cost-center` (reclassificação real, `expected_version` da linha) respondeu `200` com `company_id` da empresa A e `cost_center_id` novo — a reclassificação não regrediu.

## 2. Divergências repetidas (409 sem escrita)

Sonda própria com a mesma chave `K` e um título já criado; contagem por `(tenant_id, idempotency_key)` e de parcelas do título conferida depois de cada caso:

| Divergência enviada | Resposta | Título/parcela após |
|---|---|---|
| `direction` payable→receivable | `409 IDEMPOTENCY_CONFLICT` | 1 / 2 |
| vencimento da parcela 2 (2027-01-20→21) | `409 IDEMPOTENCY_CONFLICT` | 1 / 2 |
| mesmo corpo pelo token de **outro CNPJ do mesmo tenant** | `409 IDEMPOTENCY_CONFLICT` | 1 / 2 |
| `amount` 10000→10001 (repositório, parcelas idênticas) | `ErrIdempotencyConflict` | inalterado |

Depois das recusas, o corpo original continuou replayando em `201` com o mesmo `id`. Também repeti o caso de corpo **inválido no domínio**: `status:"closed"` e `cost_center_id` de centro de **outra empresa** respondem `409 FINANCE_CONFLICT` ("operação financeira rejeitada"), nunca `IDEMPOTENCY_CONFLICT` — a validação vem antes, como o contrato agora diz.

**Cobertura de campos x contrato.** O payload de título aceita `direction`, `amount_cents`, `due_date`, `status`, `origin`, `party_id`, `cost_center_id`, `description` e `installments[{number, amount_cents, due_date}]` (`http.go:598-665`). A comparação em `repository.go:480-486` cobre todos eles: `company_id`, `direction`, `party_id`, `cost_center_id`, `due_date` (dia civil), `status`, `origin`, valor em centavos, `description` e o conjunto de parcelas por número/valor/vencimento (`sameInstallmentSet`, `:498-512`). A "parcela à vista" do corpo sem `installments` é materializada no handler (`installmentsFromTitlePayload`, `http.go:638-640`), então o replay de um corpo sem parcelas compara 1 contra 1 — sondado: `201` e replay `201` com o mesmo `id`, 1 título/1 parcela. Não achei campo do corpo fora da comparação.

## 3. Mutações decisivas (worktree descartável de `1557573`, cada uma revertida antes da seguinte)

| Mutação | Esperado | Obtido |
|---|---|---|
| M1 remover `company_id` do `SELECT`/`Scan` de `listTitles` | falhar | **FAIL** — `item da listagem deveria devolver company_id …, veio <nil>` |
| M2 remover `company_id` do `SELECT` de `GetTitleByID` | falhar | **FAIL** — `detalhe deveria devolver o mesmo company_id do 201 …: {"company_id":null,…}` |
| M3 remover `!sameInstallmentSet(...)` da comparação | falhar | **FAIL** em 2 subtestes — `parcelas divergentes deveriam ser 409 IDEMPOTENCY_CONFLICT: 201` e `parcela número divergente …: 201` |
| M4 remover `title.Direction` da comparação | falhar | **FAIL** — `direction divergente deveria ser 409 IDEMPOTENCY_CONFLICT: 201` |
| M5 remover `title.CompanyID` da comparação | falhar | **FAIL** — `company_id (outro CNPJ do mesmo tenant) divergente deveria ser 409 …: 201` |
| M6 remover o vencimento da parcela de `sameInstallmentSet` | falhar | **FAIL** — subteste `cada campo divergente …` |
| M7 limite do handler 200→300 (nas três checagens: criação, centro de custo, pagamento) | falhar | **FAIL** — `chave acima de 200 deveria ser recusada pelo handler com a mensagem própria: 400 … "message":"dados financeiros inválidos"` |

As mutações M4, M5 e M6 são exatamente as lacunas P3 do parecer anterior (que sobreviviam em `da4318f`) e agora **derrubam** a suíte. M7 comprova que a asserção da mensagem distingue a recusa do handler da recusa do repositório.

## 4. Contrato — as três redações

As três redações adicionadas estão corretas **e** provadas por rota:

1. "O corpo do `201` não traz parcelas; o conjunto se confere por `GET /v1/finance/titles/{id}/installments`" — o `201` da sonda não tem a chave `installments`; o `GET` devolve as 2 parcelas gravadas e o replay mantém as mesmas contagens.
2. "Corpo inválido no domínio é recusado **antes** da comparação: `409 FINANCE_CONFLICT` (ou `400`), nunca `IDEMPOTENCY_CONFLICT`" — provado com `status` fora do domínio e com centro de custo de outra empresa, ambos `409 FINANCE_CONFLICT` e nenhuma escrita.
3. "Chave única **por tenant**, não por CNPJ" — provado: o token de outro CNPJ do mesmo tenant, com o mesmo corpo e a mesma chave, cai no índice `(tenant_id, idempotency_key)` e responde `409 IDEMPOTENCY_CONFLICT` sem devolver dado do outro CNPJ.

Não encontrei promessa de código sem implementação. Duas frases do parágrafo de idempotência seguem **sem teste versionado** (comportamento provado por sonda, §8): a concorrência com corpos divergentes ("uma vence e as demais respondem conflito") e a chave "vazia" além de ausente (o teste versionado cobre `""` e 201 caracteres).

## 5. Regressão e ambiente

- Suíte financeira completa `ok 24.739s` (inclui reclassificação de centro de custo, escopo por CNPJ, caixa e aprovações); `cmd/api` `ok`; teste idempotente sob `-race` `ok`; `go build ./...` e `go vet` limpos; `HELP_OK` 33 páginas.
- Concorrência na sonda: 3 envios simultâneos com corpos **divergentes** → 1×`201`, 2×`409 IDEMPOTENCY_CONFLICT`, 1 título/2 parcelas; 4 envios simultâneos com o **mesmo** corpo → 4×`201`, um único `id`, 1 título/2 parcelas.
- `outbox` passa (`ok 0.276s`). `party` falha por ambiente, não por regressão: `TestSocialNameMigrationPreservesCivilNameAndTenantIsolation` dá `permission denied for table tenant (SQLSTATE 42501)` em `1557573` **e no base `a6ac43e`** com o mesmo banco (o fixture lê `identity.tenant` com o papel de aplicação). Os testes de `party` que montam papel temporário a partir da DSN também falham se a DSN vier em formato chave/valor — é limitação do fixture, sem relação com o diff.

## 6. O que não ficou provado

- Resolução real do escopo financeiro pelo middleware da #261 no caminho de criação — o teste injeta `WithFinanceScope`; a política do repositório e o hml da #261 já foram provados antes.
- Comportamento em hml: a rota não está publicada; não houve smoke de replay/conflito no ambiente.
- Concorrência com carga real e nível `serializable`; sonda e teste usam `read committed` (padrão de produção).
- Nenhum consumidor E2E: web, relay e cliente Rust não criam título por esta rota.
- Auditoria de `audit.log` para as recusas de `IDEMPOTENCY_CONFLICT` não foi inspecionada nesta rodada.

## 7. Publicação — concordo em mergear agora e publicar com a fatia de tela

Concordo com a decisão do Líder, por quatro motivos:

1. A #263 é backend puro: sem tela, sem guia de ajuda e sem caller — `web/staging/client-api.js` só lê títulos (`getTitle`, `listTitles`), relay e cliente Rust não criam título, e `/_dev/finance/titles` responde 404 em produção.
2. A regra do Ronaldo de 07/12 (entrega sem tela não é publicada nem fechada como pronta) se aplica exatamente aqui.
3. Não há migração nova (schema 74 já aplicado em hml pela #262), então publicar depois custa o mesmo esforço de janela e não há dívida acumulando.
4. Publicar uma rota sem consumidor só adiciona superfície sem E2E. O contrato correto já está versionado no repositório, então nada "apodrece" até a fatia de tela.

Duas condições para quando a fatia de tela publicar:

- A imagem da API publicada nessa fatia **precisa conter `1557573`**; senão hml continua devolvendo `company_id: null` na lista/detalhe (hoje está em `26d8d8a`) e a tela consumidora herda o campo nulo.
- O smoke dessa publicação deve incluir `POST /v1/finance/titles` com e sem `Idempotency-Key`, replay e um conflito de corpo, além do smoke normal (healthz/readyz, ajuda).

## 8. Demandas (P3, não bloqueiam merge nem a publicação futura)

1. **Teste versionado da concorrência com corpos divergentes.** Critério: 3 envios simultâneos, mesma chave, corpos distintos → 1 `201` e 2 `409 IDEMPOTENCY_CONFLICT`, 1 título e o conjunto de parcelas do vencedor. Hoje só a sonda cobre a frase do contrato.
2. **Cobrir chave composta só de espaços no teste versionado** (hoje o contrato diz "ausente, vazia ou acima de 200" e o teste cobre `""`, não `"   "`).
3. **Fechar o caminho interno sem chave.** `CreateTitle` (`repository.go:395-398`) continua aceitando chave vazia e gravando sem idempotência; nenhum caller usa hoje, mas é a porta de entrada da rota dev-only e de um futuro consumidor de sync. Critério: guarda explícita ou remoção do ramo sem chave quando não houver mais chamador.
