# Revisão backend da #264 (FIN-UI-05) — criação manual de contas a pagar

**11/12/2026 — `9bb1f49` sobre `f707e21`, branch `feat/264-payables-create-backend`, commit local (sem push, sem merge, sem deploy).** Parecer novo em `docs/qa`, sem commit. Só backend e contrato; a tela não entrou. CI do GitHub não foi usada como gate (decisão de 06/12).

**Veredito.**
**(a) Merge liberado para `9bb1f49`.** Os três comportamentos da fatia estão corretos no código e provados em PostgreSQL 16 real com `amparius_app` `NOSUPERUSER/NOBYPASSRLS`: a rota consultiva de duplicata respeita o escopo da #261 e não vaza PII; `duplicates` não colide com `{id}` e um id não-UUID mantém o 400 anterior; a criação valida a contraparte no tenant, responde 404 igual a inexistente e não grava. A migração 0075 é só índice, reversível e usada pela consulta. Achado P2 de cobertura: nenhum teste versionado cobre a validação de contraparte no caminho idempotente — que é o caminho real da rota (`Idempotency-Key` obrigatória). Não é defeito de código; é teste a fechar antes da fatia da tela.
**(b) Publicação continua bloqueada** pela fatia de tela e por três itens: a entrada `/v1/finance/titles/duplicates` na allowlist do Caddy (§7), a imagem da API conter `9bb1f49` e o smoke de borda (401, não 404). Nada mais.
**(c) Contrato:** cobre códigos, campos, limite, direção padrão e o caráter consultivo. Faltam duas frases (§6) e uma decisão de produto sobre `status` (§11).
**(d) Não provado:** caminho HTTP+DB combinado da rota de duplicata (handler com stub e repositório com banco foram provados separadamente), resolução real do escopo pelo middleware da #261, comportamento em hml e volume real de tenant (§12).

## Ambiente e gates locais

- PostgreSQL 16.16 (`postgres:16`, porta 60433), banco novo `amparius_264`, `goose` até 75, papel `amparius_app` com `rolsuper=f`, `rolbypassrls=f`, RLS ligada.
- `AMPA_TEST_POSTGRES_DSN` (app) e `AMPA_TEST_POSTGRES_ADMIN_DSN` (admin); `go1.24.5 windows/amd64`.
- Sondas e mutações em worktree descartável de `9bb1f49`, removido ao fim; o worktree de trabalho ficou limpo para mim (só arquivos não rastreados de outras sessões).

```text
go test ./internal/modules/finance/ -count=1                  ok  25.108s
go test ./internal/modules/identity/ -count=1                 ok  47.243s
go test ./internal/platform/... -count=1                      ok  (3 pacotes)
go test ./cmd/api/ -count=1                                   ok  4.001s
go test ./internal/modules/party/ -count=1                    FAIL (ambiente, igual na base f707e21; §9)
go build ./...                                                OK
go vet ./internal/modules/finance/ ./internal/modules/party/ ./cmd/api/   sem saída
node scripts/help/build.mjs --check                           HELP_OK: 33 páginas, índice 4194 bytes gzip
git diff --stat f707e21..9bb1f49                              12 arquivos, +866/-19
```

`gofmt`: com CRLF normalizado, todos os arquivos do delta saem limpos **exceto** `duplicates_http_test.go` (desalinhamento do mapa de casos do teste — introduzido aqui, P3). O espaço à direita em `repository.go:626` é pré-existente na base e não conta contra este commit.

## 1. Delta e leitura

Doze arquivos, coerentes com o relato: rota (`duplicates_http.go`), consulta (`duplicates.go`), validação de contraparte (`repository.go`, `party/repository.go`), fiação (`cmd/api/main.go`), migração 0075, contrato e testes. Nenhum arquivo de tela, nenhum relay, nenhum `web/`.

Ordem no repositório: `requireFinanceCompany` → `tenantFor` → `requireExistingParty` → validação de chave → transação. Ou seja, a validação de contraparte vem **depois** do escopo (não revela existência fora do escopo) e **antes** da comparação de idempotência (como o contrato diz).

## 2. Rota de duplicatas — escopo, limite e PII

Confirmei pelo teste versionado rodado aqui (`TestFinanceTitleDuplicatesPostgres`, `amparius_app`) e pela leitura da consulta:

| Caso | Esperado | Obtido |
|---|---|---|
| global | tenant inteiro, inclusive legado sem CNPJ | 16 títulos; 10 ids; `truncated=true` |
| restrito a A | só o CNPJ A | 13; 10 ids; truncado |
| restrito a B | só o CNPJ B | 1, o título de B |
| restrito A+B | soma | 14 |
| restrito vazio | nada | 0, sem ids, sem truncar |
| sem escopo resolvido | `ErrFinanceScopeUnavailable` | confirmado |
| outro tenant (mesmo `party_id`) | fora | não conta |
| CNPJ B no mesmo tenant, visto por A | fora | fora |
| legado `company_id NULL` | só no global | confirmado |
| `cancelled` | fora | fora |
| valor/vencimento/direção divergentes | não casam | confirmado |

Limite: o `count` é o total no escopo (`count(*) OVER ()`) e `title_ids` corta em 10 com `truncated` verdadeiro — o teste força 13 elegíveis e recebe 10 ids. Ordenação `created_at DESC, id DESC`, como o contrato promete.

Validação do handler: sem parâmetros, sem valor, sem vencimento, valor negativo, valor decimal, `party_id` inválida, data fora de `AAAA-MM-DD`, direção inválida, parâmetro desconhecido e parâmetro repetido → `400 VALIDATION_ERROR`. Rota é `finance:read` (`scopedAuthenticatedRoutes` no teste; o principal "reader" passa e o anônimo recebe 401). Resposta tem exatamente três chaves (`count`, `title_ids`, `truncated`); nenhum nome, documento ou dado da contraparte. Consulta é só `SELECT` — "não grava" é estrutural, não uma promessa.

## 3. Colisão de rota — provada pelo mux real

Sonda própria em worktree descartável, montando `httpserver.New` com `AuthenticatedRoutes` e um serviço que conta chamadas:

```text
GET /v1/finance/titles/duplicates?party_id=…&amount_cents=10000&due_date=2026-12-20
  → 200 {"count":3,"title_ids":[…],"truncated":true}; detalhe não foi chamado
GET /v1/finance/titles/duplicates
  → 400 {"code":"VALIDATION_ERROR","message":"party_id é obrigatório"}; detalhe não foi chamado
GET /v1/finance/titles/nao-e-uuid
  → 400 {"code":"VALIDATION_ERROR","message":"id de título inválido"}
GET /v1/finance/titles/<uuid>
  → 404 FINANCE_REFERENCE_NOT_FOUND; handler de detalhe recebeu o UUID
GET /v1/finance/titles/duplicates/installments
  → 400 "id de título inválido" (comportamento anterior preservado)
```

O literal vence `{id}` na precedência do `ServeMux` do Go 1.22; não há conflito de registro. A mensagem de erro distingue os dois handlers, então a prova não depende de status sozinho.

## 4. Criação: validação da contraparte

- Contraparte do tenant: `201`; `party_id` e `company_id` gravados.
- Contraparte de outro tenant e contraparte inexistente: `ErrNotFound` → `404 FINANCE_REFERENCE_NOT_FOUND`, com contagem de títulos inalterada antes/depois.
- Título sem `party_id`: continua aceito.
- Sem resolvedor configurado: `ErrPartyValidationUnavailable` → `503 FINANCE_UNAVAILABLE`; título com `party_id` não grava, título sem `party_id` segue aceito.
- Replay com chave existente e `party_id` inválido → `404`, não `IDEMPOTENCY_CONFLICT` (contrato confere).
- **Replay legítimo de um título já criado cuja contraparte foi apagada → `404` e o título continua único (1 linha).** Comportamento confirmado por sonda e coerente com a ordem documentada, mas o contrato não trata esse caso explicitamente (§6).

Não há FK de `party_id` em `finance.title` (conferido em `pg_constraint`), então a checagem é aplicacional; `party.Exists` filtra `tenant_id` e ainda tem RLS por cima. A validação roda fora da transação de gravação (TOCTOU teórico), sem consequência prática: o app não expõe exclusão de contraparte.

## 5. Migração 0075

`down-to 74` → versão 74, índice ausente, 30.001 títulos preservados; `up` → versão 75, índice recriado, mesma contagem. Só `CREATE INDEX` / `DROP INDEX`, sem coluna, dado ou trigger. `0074` não aparece no delta.

```text
CREATE INDEX title_tenant_party_due_direction_idx ON finance.title
  USING btree (tenant_id, party_id, due_date, direction) WHERE (party_id IS NOT NULL)
```

Com 30 mil títulos no tenant e `EXPLAIN (ANALYZE, BUFFERS)` na consulta real: `Index Scan using title_tenant_party_due_direction_idx`, `Index Cond` nas quatro colunas, filtro de `status`/valor em cima, 22 buffers, 0,387 ms. O índice é usado de fato; o custo de ordenação é irrelevante (≈20 linhas candidatas).

## 6. Contrato — o que está certo e o que falta

Certo e provado: parâmetros obrigatórios e uma vez cada; `direction` opcional com `payable` padrão; `count` total, até 10 ids, `truncated`; exclusão de `cancelled`; escopo da #261 com as cinco variantes; `400` e `503 FINANCE_SCOPE_UNAVAILABLE`; ausência de PII; 404 de contraparte igual a inexistente; "validação antes da idempotência"; criação à vista/parcelada (herdada da #263, continua valendo).

Falta:
1. **Replay de título cuja contraparte deixou de existir.** O texto cobre "contraparte inválida" na criação, não o replay de um título já criado. Decidir e escrever: manter 404 (fail-closed) ou resolver a chave antes de validar a contraparte. Recomendo escrever o comportamento atual e registrar que contraparte não tem rota de exclusão hoje.
2. **Causa do 503 `FINANCE_UNAVAILABLE`.** A tabela genérica ("repositório indisponível") não diz que a validação de contraparte não configurada também cai ali. Uma frase resolve.

O resto do que a tela precisa está no contrato, com uma ressalva de produto em §11.

## 7. Allowlist do Caddy — achado do Líder confirmado

`deploy/staging/Caddyfile`: `@finance_list` é lista de caminhos **exatos** (`method GET`, `path … /v1/finance/titles …`), e `@finance_detail` só casa `titles/<UUID>` (com `/installments` e `/settlements`). Adaptei o arquivo com `caddy adapt` (`caddy:2`, só leitura): a rota de hml tem esses dois matchers e, no fim, `static_response 404`. Portanto `GET /v1/finance/titles/duplicates` **não casa nenhum dos dois e responde 404 na borda**, sem chegar à API. O Líder registrou o mesmo tipo de bloqueio na #259; aqui a prova está no JSON adaptado e na leitura do próprio arquivo.

Publicar exige:
- acrescentar `/v1/finance/titles/duplicates` a `@finance_list` no arquivo versionado (não alargar `@finance_detail`, que deve continuar UUID-only);
- aplicar o render na VPS (o ativo é `render(repositório, porta vigente)`, ADR 0061), com janela curta da borda e os dois hashes do `caddy-cutover.sh`;
- smoke de borda: `GET /v1/finance/titles/duplicates?party_id=…&amount_cents=1&due_date=2026-12-20` sem token → **401** (prova que chegou à API; 404 prova que a allowlist não foi aplicada), com token e parâmetros válidos → 200.

## 8. Mutações

Cada uma revertida antes da seguinte; worktree descartável.

| Mutação | Esperado | Obtido |
|---|---|---|
| M1 remover `status <> 'cancelled'` | falhar | **FAIL** — "global deveria contar 16…, obteve 17" |
| M2 `LIMIT $7` → `LIMIT 100` | falhar | **FAIL** |
| M3 remover o predicado de escopo `company_id = ANY($6)` | falhar | **FAIL** |
| M4 `(amount*100)::bigint = $4` → `>=` | falhar | **FAIL** — contagem 17 |
| M5 desligar `requireExistingParty` no helper | falhar | **FAIL** — "contraparte de outro tenant deveria ser ErrNotFound, obteve <nil>" |
| M6 remover a validação **só** do caminho idempotente | falhar | **PASSOU** — só a minha sonda pegou (P2, §9) |

M3 e M4 repetem as do engenheiro (escopo; valor/vencimento); M1, M2, M5 e M6 são minhas.

## 9. Cobertura — P2

O `POST /v1/finance/titles` exige `Idempotency-Key`; o handler grava a chave no título e chama `CreateTitle`, que **sempre** delega para `CreateTitleIdempotent`. É exatamente a chamada de `requireExistingParty` que M6 removeu sem nenhum teste quebrar (suíte financeira inteira verde). O teste de repositório só exercita contraparte inválida pelo caminho sem chave; o 404 HTTP é provado com serviço stubado. Critério de aceite para fechar: subteste novo que crie com chave válida e replique a mesma chave com `party_id` de outro tenant/inexistente → `ErrNotFound`, contagem de títulos e parcelas inalterada.

`party` falha `permission denied for table tenant (SQLSTATE 42501)` em cinco testes (`TestDevelopmentPartiesHTTPIntegration`, `TestRepositoryTenantIsolationAndCreateGet`, dois de `social_name` e o patch) — **idêntico no worktree de `f707e21` com o mesmo banco**, então é fixture/ambiente, não regressão do diff.

## 10. Publicação — o que falta

1. Tela de criação de contas a pagar consumindo a rota (fatia seguinte, ainda não existe).
2. Allowlist do Caddy + aplicação do render na VPS (§7).
3. Imagem da API com `9bb1f49` (hoje hml está em `26d8d8a`).
4. Migração 0075 na janela de publicação (é só índice; `up` no banco de hml antes de servir a rota). O `CREATE INDEX` não é `CONCURRENTLY`: em hml é irrelevante; se a tabela de produção já estiver grande, planejar janela ou a variante concorrente (que exige `NO TRANSACTION` no goose).
5. Smoke: healthz/readyz, ajuda, `GET /titles/duplicates` 401 sem token e 200 com token, `POST /titles` com contraparte válida e com UUID inexistente (404, sem linha nova).

## 11. Demandas

**Engenheiro Go (antes da fatia da tela):**
1. **P2** — teste versionado da validação de contraparte no caminho idempotente (critério em §9).
2. **P3** — corrigir o `gofmt` de `duplicates_http_test.go`.
3. **P2 (contrato)** — escrever o comportamento do replay quando a contraparte não existe mais e a causa do 503 `FINANCE_UNAVAILABLE` (§6). Default sugerido: documentar o 404 atual; não mudar a ordem nesta fatia.
4. **P3 (decisão de produto, com o Líder/Designer)** — o aviso considera título `closed`/pago com mesmo valor e vencimento. Se a intenção é avisar só sobre obrigação em aberto, o filtro precisa de `status` explícito; hoje só `cancelled` sai. Não muda o contrato sem decisão.

**Frontend (o que a tela pode assumir):**
- Chamar `GET /v1/finance/titles/duplicates` com **somente** `party_id`, `amount_cents` (inteiro em centavos, sem ponto) e `due_date` (`AAAA-MM-DD`); `direction` só quando for recebível. Parâmetro repetido, vazio ou desconhecido é `400`.
- Resposta: `count` (total no escopo), `title_ids` (até 10, mais recentes primeiro) e `truncated`. Nada de nome/documento — se a tela quiser listar os títulos, precisa de um `GET /titles/{id}` por id (a lista não filtra por contraparte).
- O aviso é **não bloqueante**: nunca condicionar o `POST`. `503` significa escopo/validação indisponível — mostrar aviso neutro, não erro de formulário.
- `400` nessa rota é erro de programação do cliente; não exibir mensagem genérica ao usuário.
- O aviso só cobre a mesma contraparte + valor exato + mesmo vencimento + mesma direção; não comparar no cliente.

**Publicação (CI/CD + Deploy):** item 2 de §10 com o smoke de 401→200.

## 12. O que não ficou provado

- Caminho HTTP+DB **combinado** da rota de duplicata: o handler foi provado com serviço stub e o escopo com repositório+banco; não houve requisição HTTP atravessando RLS e middleware de escopo.
- Resolução real do escopo financeiro pelo middleware da #261 (o teste injeta `WithFinanceScope`).
- Comportamento em hml (rota não publicada; borda derruba com 404).
- Desempenho em tenant real: o índice foi medido com 30 mil linhas sintéticas, não com a distribuição de produção.
- Nenhum consumidor E2E: `web/staging/client-api.js`, relay e cliente Rust não chamam a rota.
- Auditoria/observabilidade da consulta (não há evento nem métrica própria; é leitura).
