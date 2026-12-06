# Parecer — FIN-03D (#161), PR #167 (fluxo de caixa projetado por CNPJ)

**Veredito: APROVADO.**

Branch `feat/fin-03d-cashflow`, worktree `D:\dev\amparius-fin03d`, commit
`6cff431`. Revisão contra o ADR 0058 §7/§8 e ACs 18/19/20 (observação de
rótulo abaixo). Execução própria, nada tomado de relato.

## Execução própria (Postgres 16 descartável, `amparius_app` NOSUPERUSER/NOBYPASSRLS)

- Container novo (porta 55498), role `amparius_app` criada sem superuser/bypass RLS.
- `goose up` 1→61: limpo, `successfully migrated database to version: 61`.
- `down`/`up` isolado da 0061: limpo nos dois sentidos.
- `go build ./...` e `go vet ./...`: sem saída (limpos).
- `go test ./internal/modules/finance/... -v`: **PASS** em todos, incluindo o
  novo `TestCashFlowProjectionHTTP` (5 subtestes) e todos os pré-existentes do
  módulo (`TestApproval_FIN03C`, `TestFinancePaymentsHTTP_PayableApprovalGate`,
  `TestFinanceProductionHTTPPostgres`, `TestCashSessionHTTPPostgres`,
  `TestSettleInstallment_FIN03B`, `TestTitleCostCenterReclassifyHTTP`, etc.).
  As mesmas 2 falhas conhecidas do pacote persistem:
  `TestRepositoryFinanceTitlePartyNameTenantIsolation` e
  `TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation` (`permission
  denied for table tenant`, SQLSTATE 42501) — **pré-existentes**, já
  confirmadas em reviews anteriores (FIN-03B/FIN-03C) contra `origin/main` sem
  o PR em questão; não bloqueiam esta fatia.
- Chamei `GET /v1/finance/cash-flow` de verdade via o teste HTTP (handler real,
  não chamada direta de Go), não só por inspeção de código.
- Fiz uma verificação adicional de RLS cross-tenant própria (não coberta pelo
  teste do PR, que só cobre isolamento entre CNPJs do mesmo tenant): criei
  tenant1/companyA e tenant2/companyB com linhas em
  `finance.cash_flow_setting`; como `amparius_app` com
  `app.tenant_id=tenant1` e tentando forçar `app.company_id=companyB`
  (empresa do tenant2), a política devolveu **0 linhas** — a política combina
  tenant E empresa na mesma cláusula permissiva, então não há como "vazar"
  para outro tenant trocando só o `company_id`. RLS cross-tenant confirmada.

## Verificação item por item

1. **Horizonte configurável por CNPJ (`cash_flow_setting`)** — `migrations/0061_finance_cash_flow_setting_bank_company.sql`: tabela com `horizon_days` `CHECK (BETWEEN 1 AND 365)`, `UNIQUE(tenant_id, company_id)` (nunca duas configs para o mesmo CNPJ), RLS tenant+empresa na mesma política permissiva (evita o problema de "OR entre políticas" já documentado nas migrations anteriores). Sem linha → default 90 resolvido em Go (`cash_flow.go:75-91`), nunca herdado de outro CNPJ (confirmado no teste: empresa A com config=30, empresa B sem config usa 90). **Confere com D7/AC-19.**
2. **Composição do saldo/projeção (AC-18)** — `cash_flow.go:94-182`: saldo inicial = soma de `bank_account.opening_balance` das contas da empresa com `opening_balance_at <= início do horizonte`; títulos AP/AR em aberto (`status IN ('open','partially_paid')`, saldo = `amount - sum(principal_amount pago)`, filtro `> 0`); ciclos `plan_cycle` com `status='pending'` apenas (ciclos `billed` excluídos pelo filtro, e o teste prova que o título gerado pelo ciclo billed soma uma única vez, sem a entrada do ciclo). Vencidos antes do início entram no dia 1 via `cashFlowClampDate` (nunca empurrados para o futuro). `bank_balance_available = true` sempre nesta fatia, conforme ADR. **Confere com AC-18.**
3. **Balde "sem CNPJ" (`title.company_id` nulo)** — a query filtra `t.company_id=$2` (o CNPJ pedido); título com `company_id` nulo nunca iguala um UUID específico, logo nunca entra em projeção de CNPJ nenhum — exatamente o balde "sem CNPJ, nunca somado" do AC-19. Não testado explicitamente no PR (não há título com `company_id IS NULL` no teste), mas o comportamento decorre diretamente do filtro SQL e já foi coberto por desenho equivalente na FIN-03A (0057/title.company_id, mesmo padrão). **Aceitável sem teste dedicado — comportamento garantido pela própria cláusula WHERE, risco residual baixo.**
4. **`bank_account.company_id` com FK composta** — `0061`: `company_id uuid` nullable, backfill determinístico (empresa ativa mais antiga por `created_at, id`, mesmo critério do `title.company_id`/0057), `FOREIGN KEY (tenant_id, company_id) REFERENCES identity.company (tenant_id, id)`. **Confere com L7/L8.**
5. **RLS tenant+empresa** — verificada na migration (política combinada) e por execução própria (ver acima). `finance.title`/`finance.installment`/`finance.bank_account` têm RLS só por tenant (padrão pré-existente desde a FIN-03A); o filtro por CNPJ nessas tabelas é feito na query da projeção (`WHERE t.company_id=$2`), não por RLS de empresa — mesmo padrão já usado em `cost_center_company` e aceito em revisões anteriores.
6. **Isolamento cross-tenant e entre CNPJs** — confirmado por execução própria (RLS, acima) e pelo teste do PR (título de 999900 da empresa B nunca aparece na projeção da empresa A, e o horizonte de 30 dias de A não é herdado por B).
7. **Aritmética sem float** — toda a soma é feita em `numeric` no SQL (`sum()`, subtração) e convertida para centavos via `numericToCents` (parsing de string, sem `float64` em nenhum ponto), reutilizando a função já auditada em revisões anteriores (FIN-03A/B/C). Saldo final acumulado em `int64` (`cashFlowAccumulate`). **Sem risco de erro de arredondamento.**
8. **Permissão exigida no endpoint** — rota registrada com `auth.PermissionFinanceRead` (`production_http.go:64`), mesmo padrão de autenticação/RBAC das demais rotas GET do módulo.
9. **Contrato da resposta** — `cashFlowResponse` expõe `company_id`, `horizon_days`, `start_date`, `opening_balance_cents`, `bank_balance_available`, `entries[]` (`date`, `direction`, `amount_cents`, `source`, `reference_id`) e `closing_balance_cents` — bate com o que o ADR §8 descreve para este endpoint (projeção; `company_id` e `horizon_days` como parâmetros) e com os campos testados.
10. **`company_id` da query sem verificação adicional de vínculo** (observação, não bloqueante) — o endpoint aceita `company_id` livre na query (comentário no código: "confiável para a RLS vem da query... dentro do mesmo tenant"), e a checagem de `finance:read` é resolvida para a empresa de login do principal (`principal.CompanyID`), não para o `company_id` pedido. Isso permite que um usuário autenticado leia a projeção de qualquer CNPJ do mesmo tenant, desde que tenha `finance:read` em algum lugar — exatamente como o próprio ADR especifica no §8 (`GET /v1/finance/cash-flow` → permissão `finance:read`, parâmetros `company_id`/`horizon_days`, sem exigência adicional de escopo por empresa). **Não é desvio do ADR**; é uma limitação de design já decidida (a versão atual de RBAC só suporta `record_scope=all`, não escopo fino por CNPJ nesta leitura). Registro como ponto de atenção para quando granularidade por CNPJ for exigida no RBAC, não como bloqueante desta fatia.

## Débito declarado pelo engenheiro (saldo de sessão de caixa aberta)

O PR documenta que o saldo de `finance.cash_session` aberta não entra na
composição do saldo inicial, por falta de atribuição de empresa/ponto na
sessão (depende de CAIXA-02/`cash_point`, não implementado). **Concordo que é
aceitável como débito não bloqueante**: o próprio escopo da tarefa (#161) já
excluía esse componente, e o ADR não lista CAIXA-02 como pré-requisito desta
fatia. Fica registrado para quando CAIXA-02 for entregue.

## Observação de rótulo (não bloqueante)

O ADR 0058 nomeia esta entrega **"FIN-03E — fluxo projetado"** na tabela do
§17 (linha "FIN-03E ... AC-18..AC-20"), enquanto a issue #161/PR #167 e o
brief usam o rótulo **"FIN-03D"**. É a mesma discrepância de rótulo já
registrada no parecer da FIN-03B (`docs/qa/fin-03b-parecer.md`). Não afeta a
correção técnica desta entrega; recomendo o mesmo tratamento documental já
sugerido lá: padronizar o rótulo (FIN-03D ou FIN-03E) numa única fonte antes
da próxima fatia (plano funerário), para não acumular confusão de numeração.

## O que não verifiquei

- Benchmark/performance da query de projeção sob volume realista (não há AC
  explícito de performance nesta fatia e o PR não declara benchmark).
- Teste dedicado para o balde "sem CNPJ" (título com `company_id IS NULL`) —
  comportamento garantido pela cláusula WHERE, conforme item 3, mas sem teste
  automatizado específico.
- CI/GitHub Actions não foi executado por mim (apenas localmente).

## Falhas de identity

As 2 falhas em `TestRepositoryFinanceTitlePartyNameTenantIsolation` e
`TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation` continuam
**pré-existentes** — mesmo padrão de erro (`permission denied for table
tenant`) já confirmado em `origin/main` sem as fatias FIN-03x em revisões
anteriores (FIN-03B, FIN-03C). Não bloqueiam esta entrega.
