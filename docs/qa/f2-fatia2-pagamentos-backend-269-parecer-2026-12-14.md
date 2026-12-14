# F2 fatia 2 (xxTlZHo6/#269) — Parecer do Analista: backend Pagamentos somente leitura (2026-12-14)

**Veredito: aprovado com ressalvas P3 não bloqueantes.** PAY-01, PAY-02, PAY-03 e PAY-06 estão atendidos no código entregue no working tree (sem commit/push; base `67496be`). Produção correta nas sondas independentes; a única ressalva de teste é que o teste entregue não cobre o desempate por `id` do cursor quando uma página corta um empate de `paid_at` (a sonda própria cobre e passa, e a mutação correspondente falha a sonda). Nenhum achado P1/P2. Sem commit feito por mim. A CI do GitHub não foi gate (decisão de 06/12).

Arquivos revisados (hash SHA-256 de 16 hex no momento da revisão; inalterados após as mutações):
`payment_read.go 784AF120D2D49313`, `payment_http.go A01C5886717E0A54`, `production_http.go 55B0DE8CEAB81B4F`,
`0076_finance_payment_paid_index.sql E7C343C9B811A45D`, `finance-titles-payments-v1.md C0E4BBC976F57FB9`,
testes novos `payment_read_test.go 33F334942873A1EE`, `payment_read_http_test.go B47785ABFF2F6142`, `payment_read_integration_test.go DCE2CC6254397385`.

## Critérios do mapa F2 (PAY-01/02/03/06)

| Critério | Veredito | Evidência |
| --- | --- | --- |
| **PAY-01** — `GET /v1/finance/payments` com `finance:read`, cursor estável `(paid_at,id)` crescente, filtros civis inclusivos em `America/Sao_Paulo` (`paid_from`/`paid_to`), `method`, `direction`, `company_id`, combináveis; `limit`/cursor inválidos → `400 VALIDATION_ERROR`; vazia → `200 {"items":[]}` | **Atende** | Rotas em `production_http.go` com `PermissionFinanceRead`. Sonda independente: 9 pagamentos no global em ordem `(paid_at,id)` (soma 52.100 cents); empate triplo de `paid_at` percorrido com `limit=1` em 3 páginas e `limit=2` em 2 páginas sem pular/duplicar; fronteiras civis: dia 05/12 = 2 itens (29.600 cents), `paid_to=2026-12-04` pega o instante `2026-12-05T02:59:59.999999Z` (23:59:59.999999 BRT de 04/12), `paid_from=2026-12-06` pega `2026-12-06T03:00:00Z` (00:00 BRT de 06/12) e exclui o último microssegundo de 05/12; 13 casos inválidos → 400; página vazia literal `{"items":[]}`. Teste entregue e pacote finance passam. |
| **PAY-02** — escopo/isolamento: global vê tenant e legado sem CNPJ e filtra empresa; restrito vê só CNPJs permitidos e nunca legado (`company_id` de fora → vazio/negação coerente); sem escopo → `503 FINANCE_SCOPE_UNAVAILABLE`; detalhe de outro tenant/fora do escopo → `404 FINANCE_REFERENCE_NOT_FOUND` | **Atende** | Sonda: restrito A lista 6 itens (inclui legado **com** CNPJ A, exclui legado sem CNPJ); restrito B lista 2; restrito vazio no repositório lista 0 e detalhe `ErrNotFound`; `company_id` B/D/aleatório para restrito A → lista vazia; `company_id` de outro tenant no global → vazia; detalhe legado sem CNPJ para restrito A → 404; detalhe de outro tenant/inexistente → 404; lista e detalhe sem escopo → 503; RLS direta sem filtro de tenant: `tenantT->other=0`, `tenantOther->tie1=0`; 4 tabelas com RLS habilitada, papel `amparius_app` `superuser=false bypassrls=false`. Observação coerente: principal restrito com lista vazia **e** empresa ativa fora do escopo recebe `403 FINANCE_SCOPE_DENIED` do middleware existente (o repositório puro devolve lista vazia/404). |
| **PAY-03** — pagamento + composição do settlement (legado sem settlement com zeros/principal legado), IDs de título/parcela/empresa, `party_name` via serviço Party, `reversed:false`/`reversal:null` aditivos, centavos inteiros, `paid_at` UTC; contagem/soma batem; sem `JOIN` entre schemas | **Atende** | Item da lista tem exatamente os 35 campos do contrato; `startBoundary` (payable 25.000 + multa/juros) confere campo a campo com o settlement devolvido (`payment_amount`, `principal_before/after`, `penalty/interest/discount`, `penalty_paid/interest_paid`, `principal_paid/written_off`, `charges_paid`, `total_due`, `days_late`, `grace_days`, `rule_id`, `rule_version`, `interest_from`, `computed_at`); legado global/sem CNPJ e legado com CNPJ A: `settlement_id/rule_id/rule_version/interest_from/computed_at/company_id` nulos, `payment_amount_cents=total_due_cents=principal_paid_cents=principal_amount_cents=amount_cents`, demais composições zero, `reversed:false`, `reversal:null`; `paid_at` termina em `Z`; `party_name` resolvido pelo `party.Repository.Names` (`"Anl269 Contraparte Sigilosa"`) e `null` para `party_id` nulo **e** para `party_id` que não resolve no tenant; filtros payable=3/receivable=6 (particionam os 9), boleto=2 soma 12.000, company A=6, combinado dez/04 receivable card company A = 1 item soma 3.000. Query usa apenas `finance.*` (payment/installment/title/settlement); nenhum JOIN em `party`. GET não alterou `audit.log` (7→7) nem `outbox.event` (0→0); log de requisições sem nome da contraparte nem referências livres (`log_has_pii=false`). |
| **PAY-06** — `POST /v1/finance/payments` e `GET /titles/{id}/settlements` mantêm resposta/comportamento; logs/auditoria sem PII | **Atende** | Sonda própria: POST novo → 201; replay da mesma `Idempotency-Key` → mesmo `id`; 1 payment e 1 settlement gravados; campos atuais preservados (`installment_id`, `bank_account_id:null`, `amount_cents:10000`, `paid_at`, `method:"pix"`, `reference:"ANL269-REG"`, `idempotency_key`, `cash_session_id:null`); `GET /titles/{id}/settlements` devolve 1 item com `payment_id`, `method`, `reference`, vínculos nulos e `principal_paid/total_due/payment_amount=10000`; detalhe do pagamento recém-criado casa `settlement_id` e `party_name`. Suíte `internal/modules/finance` completa passou. |

## Saídas literais (reexecutadas por mim)

Postgres 16.16 descartável próprio (`pg-analista-f2-269`, porta 55533, `postgres:16-alpine`, sem volume; removido ao fim; o container existente de outra fatia não foi tocado).

```text
goose -dir migrations validate
goose validate exit=0

... 0075_finance_title_duplicate_lookup.sql (13.39ms)
2026/12/14 18:26:24 OK   0076_finance_payment_paid_index.sql (12.5ms)
2026/12/14 18:26:24 goose: successfully migrated database to version: 76
goose up exit=0

 rolname      | rolsuper | rolbypassrls
--------------+----------+--------------
 amparius     | t        | t
 amparius_app | f        | f
(2 rows)

 version_id | is_applied
------------+------------
         76 | t

 schemaname | tablename | indexname              | indexdef
------------+-----------+------------------------+------------------------------------------------------------
 finance    | payment   | payment_tenant_paid_idx| CREATE INDEX payment_tenant_paid_idx ON finance.payment USING btree (tenant_id, paid_at, id)

 relname     | relrowsecurity | relforcerowsecurity
-------------+----------------+---------------------
 installment | t              | f
 payment     | t              | f
 settlement  | t              | f
 title       | t              | f
```

```text
go build ./cmd/... ./internal/...
go build exit=0
go vet ./cmd/... ./internal/...
go vet exit=0

go test ./internal/modules/finance -run 'TestFinancePaymentReadPostgres$' -count=1 -v
=== RUN   TestFinancePaymentReadPostgres
--- PASS: TestFinancePaymentReadPostgres (1.75s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.003s

go test ./internal/modules/finance -run 'TestPayment...|TestParsePaymentListFilter|TestFinancePaymentReadHTTPValidation' -count=1 -v
--- PASS: TestPaymentListCursorRoundTrip / TestPaymentListCursorInvalid / TestParsePaymentListFilter /
    TestPaymentCivilDayBounds / TestPaymentListItemResponse / TestFinancePaymentReadHTTPValidation
ok  	github.com/alltomatos/amparius/internal/modules/finance	0.350s

go test ./internal/modules/finance -count=1
ok  	github.com/alltomatos/amparius/internal/modules/finance	47.380s
```

Sonda independente (`TestAnalista269ProbePostgres`, arquivo temporário `zz_analista_269_probe_test.go`, removido após a execução; fixtures próprias, prefixo `Anl269`/`ANL269`, com nomes/referências fictícios):

```text
=== RUN   TestAnalista269ProbePostgres
    ANL269 RLS role=amparius_app superuser=false bypassrls=false installment=true,payment=true,settlement=true,title=true
    ANL269 fixture legado principal=amount=7000/7000 payouts=0
    ANL269 RLS direta sem filtro tenant: tenantT->other=0 tenantOther->tie1=0
    ANL269 repo escopo restritoA=6 restritoB=2 restritoVazio=0 legado_sem_cnpj_no_restrito=false
    ANL269 lista global count=9 soma_cents=52100 empate=[01a2767a-39d3-7b43-b75b-21de8ac432dd 01a2767a-3a1b-7b4c-88bc-b918645e29ec 01a2767a-3a51-74c9-a20f-bf30a378d9c4] party_name_ok="Anl269 Contraparte Sigilosa" legado_zeros=true
    ANL269 fuso dia05=2 soma=29600 from06=6 inclui_afterEnd=true
    ANL269 filtros payable=3 receivable=6 boleto_n=2 boleto_soma=12000 companyA=6 combinado_n=1 combinado_soma=3000 empty={"items":[]}
    ANL269 cursor empate triplo limit1_pages=3 limit2_total=3 ordem_por_id=true
    ANL269 validação 13 casos 400 VALIDATION_ERROR
    ANL269 escopo restritoA_n=6 restritoA_legado_sem_cnpj=404 restritoA_company_fora=empty restricted_empty_http=403 no_scope_list_detail=503 other_tenant_list=1
    ANL269 GET audit=7->7 outbox=0->0 log_has_pii=false log_bytes=18131
    ANL269 regressão POST=201 replay_same_id=true payments=1 settlements=1 GET_settlements_n=1 detail_settlement_match=true
--- PASS: TestAnalista269ProbePostgres (2.01s)
PASS
ok  	github.com/alltomatos/amparius/internal/modules/finance	2.268s
```

## Mutações (produção alterada e restaurada; hash conferido após cada restauração)

| Mutação | Teste entregue | Sonda independente |
| --- | --- | --- |
| **M1** cursor ignora o desempate por `id` (`(p.paid_at,p.id) > ($8,$9)` → `p.paid_at > $8 AND $9::uuid IS NOT NULL`) | **PASSA** (`ok ... 1.944s`, exit 0) — lacuna de teste | **FALHA** no empate triplo com `limit=1` (exit 1) — pega |
| **M2** `paid_to` usa `<= $3` no fim exclusivo | **FALHA** (`payment_read_integration_test.go:426: dia civil 2026-12-04 ... 2 itens ... esperado 1`) | **FALHA** (`civil 2026-12-05: 3 itens ..., esperado 2`) |

Restauração e revalidação: `payment_read.go` de volta a `784AF120D2D49313...` (`784AF120D2D493131785FE7E3FA46CE08DA23E1F49E1722948D9419E85E3348E`); `go test ./internal/modules/finance -run 'TestFinancePaymentReadPostgres$|TestAnalista269ProbePostgres$' -count=1` → `ok ... 3.805s` (exit 0). Arquivo temporário da sonda removido; hashes dos arquivos entregues inalterados.

## Achados

**P1 / P2:** nenhum.

**P3 (não bloqueiam merge):**
1. **Cobertura do cursor empatado (teste).** O teste entregue só exercita empate de `paid_at` dentro da mesma página (`limit=2`); a mutação M1 (ignorar o `id` no cursor) sobrevive. A produção está correta — a sonda com empate triplo e `limit=1` passa e mata M1. Demanda: incluir no teste entregue um caso de página cortando empate (ex.: 3 pagamentos no mesmo `paid_at`, `limit=1`, percorrer todas as páginas) para que M1 falhe o teste do repositório.
2. **Cobertura adicional desejável (teste).** O teste entregue não cobre `company_id` de outro tenant/aleatório no global (vazio), `party_id` que não resolve no tenant (`party_name:null`), legado **com** CNPJ visível no restrito, nem RLS direta sem filtro de tenant. Tudo isso passou na sonda independente; sugestão de incorporar à suíte para regressão contínua.
3. **Plano genérico e predicados `($n IS NULL OR ...)` (observação de desempenho, P3).** Em base sintética de 20.000 pagamentos, com `plan_cache_mode=force_generic_plan`, o `EXPLAIN (ANALYZE, BUFFERS)` da query com os dez parâmetros fez Seq Scan em `finance.title` + Sort (94,06 ms; 120.308 buffers); com `force_custom_plan` usou `payment_tenant_paid_idx` (Index Scan por `(tenant_id, paid_at)`; 0,83 ms; 506 buffers). No padrão `auto` o custo do plano genérico é muito maior que o custom, então o PostgreSQL tende a manter o custom (o índice novo está adequado), mas vale confirmar em hml com volume real; se quiser blindar, separar os ramos de filtro no SQL em vez de `OR IS NULL`.
4. **Nuance de contrato (P3).** `limit=` vazio é tratado como ausente (usa 100) e devolve 200, igual a `GET /titles`; o contrato diz "Não inteiro ou `<= 0` responde 400". Decidir e explicitar no contrato ou rejeitar o parâmetro vazio.

## O que fica para frontend e hml (não é escopo deste backend)

- **PAY-04/PAY-05 (frontend/ajuda):** `PaymentsPanel`/`PaymentDetail`, saída do `coming_soon` em `tabs.js`, loader, métodos no `client-api.js`, filtros/cursor/"Carregar mais", estados 401/403/404/503/vazio/carregando, i18n pt-BR, guia `erp-financeiro-pagamentos.md`, `help-coverage.json` publicado, `screens.js`/`help-panel.js`, `erp-financeiro.md`, `docs/userguide/README.md`, `index-version.txt`, teto de bundle e `check-ui-imports`.
- **Caddy de staging/hml:** hoje `deploy/staging/Caddyfile` **não** libera `GET /v1/finance/payments` nem `GET /v1/finance/payments/{uuid}` (não estão em `@finance_list`/`@finance_detail`; `/v1/finance/payments` aparece só em `@finance_create`). Sem essa alteração, a tela em hml recebe 404 de borda; validar 401 sem token e 200/403/404/503 com token.
- **Homologação:** provar em hml com dados reais/fixture o legado sem CNPJ (visível só ao global), o restrito por CNPJ e a paginação; o estorno (F2-3, #284) entra depois, reaproveitando `reversed`/`reversal` aditivos.
- **NEEDS INPUT/NEEDS EVIDENCE:** nenhum bloqueio para esta fatia. Sem prova de hml nesta revisão, por desenho.
