# Parecer — rotas de leitura financeira (tetos vigentes e histórico de baixas)

Branch `feat/finance-read-routes`, commit
`0a7a74e9c06aa3efda158b852bf6c5c67854ce2b` sobre `origin/main` `835631e`
(ADR 0058 já em main). Worktree `D:\dev\amparius-fin-read`. Diff: 7 arquivos,
+713/−0; sem migration, sem grant, sem Caddy. Somente leitura; sem deploy, sem
tocar a VPS.

## Veredito: APROVADO COM RESSALVA

As duas rotas estão corretas no que entregam e não movem dinheiro. **Podem ir
para hml depois de duas linhas no Caddy** (hoje os dois GETs dão 404 na borda).
As ressalvas são de contrato e de um defeito **pré-existente** de fuso que o GET
de tetos torna visível; nenhuma exige rework desta fatia. As decisões que
precisam de registro estão na seção 5, para o Líder decidir.

## 1. O que reexecutei (não é só relato)

Postgres 16-alpine descartável, role `amparius_app` com `NOSUPERUSER` e
`NOBYPASSRLS`, migrations até a 66. Container removido ao final.

| Verificação | Resultado |
| --- | --- |
| `go build ./...` / `go vet ./...` | OK (exit 0) |
| `go test -run 'TestFinanceReadRoutesHTTP\|TestFinanceReadRoutes_FINReads'` | PASS / PASS |
| `go test ./internal/modules/finance/` (pacote inteiro) | ok, 18.836s |
| Sonda pgx: `SELECT ($1::date)::text` com o mesmo instante em offsets diferentes | `22:00-03` → **2026-12-05**; `01:00Z` → **2026-12-06** |

A sonda é a prova do achado A1: o mesmo instante vira datas diferentes conforme
o offset com que o cliente serializa `paid_at`. Não testei em hml nem com
relógio do container; a sonda usou o driver e o Postgres reais.

## 2. Respostas objetivas

### 1) Permissão `finance:read` cobre as duas rotas?

**Existe e está semeada.** `finance:read` é constante
(`internal/platform/auth/auth.go:46`) e aparece na matriz de papéis
(`auth.go:226-228`: admin, manager, operator, auditor). A rota de tetos usa
`finance:read` (`production_http.go:101`) e a de baixas também (`:77`), igual
ao resto da leitura financeira (`:74-76`). A configuração usa
`finance:configure_approval_threshold` (`:100`/`:102`), semeada em
`migrations/0064_finance_approval_permissions_seed.sql:35-50`.

**Decisão, não defeito:** ler o teto é leitura operacional (o operador precisa
saber se a baixa vai exigir aprovação — ADR 0058:323-324, "a tela de
configuração mostra o valor em vigor"), então `finance:read` é defensável e
inclui auditor. Mas o contrato não registra isso: a tabela de rotas do ADR §8
(`docs/adr/0058-...:547-567`) **não tem nenhuma linha de
`payment-thresholds`** — nem POST/PATCH (que já existiam desde a FIN-03F) nem o
GET novo. Ver D1/D2 na seção 5.

### 2) Vigência: inclusiva? Data civil de São Paulo? Risco de excluir teto que vence hoje?

**O GET está correto e inclusivo.** `valid_from <= $2::date AND (valid_to IS
NULL OR valid_to >= $2::date)` (`payment_threshold.go:86-88`) usa `>=`, então
um teto com `valid_to = hoje` **aparece**. A data vem de
`civilDate(time.Now())` (`payment_threshold_http.go:105`), que converte para
America/Sao_Paulo e devolve meia-noite UTC (`settlement.go:77-84`), e é
formatada como `AAAA-MM-DD` antes de ir ao banco — sem ambiguidade de fuso. O
schema é `date` (`migrations/0060_...sql:18-19`), então `::date` é a comparação
certa.

**O risco está no outro lado, no caminho de baixa.** `SettlePayableInstallment`
passa `paidAt` cru para `resolvePaymentThresholdCents`
(`approval_repository.go:617`) e `resolveChargeRule` recebe o mesmo
(`settlement_repository.go:345`), que comparam `date` com `$2` sem normalizar
(`approval_repository.go:97`; `settlement_repository.go:173`). O pgx grava o
`time.Time` na data **do fuso do próprio timestamp**, não no de São Paulo — a
sonda acima comprova (`22:00-03` → dia 05; o mesmo instante em `01:00Z` → dia
06). E, quando `paid_at` é omitido, `SettlePayableInstallment` usa
`time.Now()` do servidor (UTC no container), que tem o mesmo desvio entre 21h e
23h59 BRT. Consequência: para o mesmo pagamento, o teto/regra escolhido pode
variar conforme o cliente mande o offset; e o GET (São Paulo) pode mostrar um
teto que a baixa não usou. É um defeito **pré-existente** (já apontado como
"1 linha em approval_repository.go" no parecer da FIN-03F), não introduzido
aqui, mas agora exposto na tela. Ver A1 e D5.

### 3) Precedência empresa x tenant é do ADR ou inventada?

**É do ADR.** `finance.payment_threshold` com "precedência CNPJ > tenant"
(ADR 0058:119) e, dentro do mesmo escopo, `valid_from` mais recente
(`:214-216`, regra análoga do `charge_rule`). A query ordena
`(company_id IS NOT NULL) DESC, valid_from DESC, id`
(`payment_threshold.go:92`), igual ao resolvedor da baixa
(`approval_repository.go:99`), com `id` só como desempate determinístico. Não é
regra inventada. O que o ADR não define é **o contrato da listagem**: devolver
as duas linhas (empresa e tenant) e deixar "a primeira é a efetiva" implícito.
Ver D2.

### 4) 200 com lista vazia vs 404 quando não há teto vigente

**Alinhado.** Falha fechada é regra da **baixa** ("sem teto vigente, toda AP
exige aprovação", ADR 0058:323), não da leitura. Um GET de configuração sem
linha vigente é `200 {"items":[]}` e é o que a tela precisa para dizer "sem
teto, toda baixa exige aprovação". Testado no tenant B
(`finance_read_routes_http_test.go:218-221`) e no repositório
(`finance_read_routes_integration_test.go:178-184`). Para baixas, título
inexistente/outro tenant → `404 FINANCE_REFERENCE_NOT_FOUND`
(`settlement_http.go:45-47`) e título sem baixas → `200 []`
(`:49-58`); correto e sem revelar existência.

### 5) Shape de settlements: composição do ADR §1.2 está completa?

**A composição do settlement está completa; o histórico não.** O response
(`settlement_http.go:64-97`) traz todos os campos de composição do §1.2 em
centavos — payment_amount, principal_before/after, penalty/interest/discount
total e paid, principal_paid, written_off, charges_paid, total_due, days_late,
grace_days, paid_at/computed_at UTC, rule_id/rule_version/interest_from nulos
sem regra. Ficam de fora `company_id` e `created_at` (colunas da tabela, não da
composição) e, principalmente, os campos do **payment**: `method`, `reference`,
`bank_account_id`, `cash_session_id`. O ADR §2.4 diz que o histórico é a leitura
de **payment + settlement** (`:265-269`); hoje só o settlement é exposto. Não
quebra cliente existente (rota nova) e é aditivo, mas uma tela de histórico sem
a forma de pagamento fica incompleta. Ver D4.

### 6) Escopo por empresa: settlements vaza entre empresas do mesmo tenant?

**Vaza hoje, por desenho, e é consistente com títulos.** `ListTitles` filtra só
`tenant_id` (`repository.go:645`), sem `company_id`; `GetTitleBalance` e o novo
`ListTitleSettlements` (`settlement_repository.go:499-520`) também. Logo, um
usuário da empresa A vê baixas de um título da empresa B do mesmo tenant, como
já vê o título na lista. Não é regressão desta fatia, mas settlements expõem
**mais detalhe** (multa/juros/descontos) do que a lista de títulos. O ADR diz
"tenant/empresa do principal" de forma genérica (`:541`) e a RLS é só por
tenant. Se o produto exige isolamento por CNPJ, a correção é em **todas** as
leituras financeiras (títulos inclusive), com escopo `allCompanies` como o do
teto (`payment_threshold_http.go:141-164`) — não só em settlements. Ver D3.

### 7) Paginação: 1000 e ordem estável bastam? offset profundo?

**Ordem estável, sim.** `ORDER BY paid_at, id` (`settlement_repository.go:507`)
segue o ADR §2.4 e o `id` desempata `paid_at` igual; o índice
`(tenant_id, installment_id, paid_at, id)` atende. `limit` ausente → 100, teto
1000 via `listLimit`; `limit<=0`/offset inválidos → 400
(`settlement_http.go:24-41`). Offset profundo é O(offset) mas o histórico de um
título é curto; não é problema prático. O que falta é contrato de página: a
resposta é só `{"items":[...]}`, sem `next`/`total`/`has_more` — diferente da
lista de títulos, que devolve `next_cursor` (`production_http.go:157-160`). Ver
D6.

### 8) Cobertura: falta caso obrigatório antes de hml?

Os testes cobrem o essencial (teto vencido excluído, vigente incluído,
empresa antes do tenant, empresa irmã oculta, tenant B vazio; baixas ordenadas
e paginadas, offset além do fim vazio, título sem baixas vazio, tenant B 404;
HTTP 200 nas duas rotas e 404 com código). **Faltam** (não bloqueiam, viram
teste na fatia de QA): `valid_from` futuro excluído; `valid_to = hoje`
incluído; empresa e tenant vigentes no mesmo dia (ordem); `paid_at` empatado
(ordem por `id`); settlement com regra (rule_id/rule_version/interest_from
preenchidos); shape completo dos campos e nulos; `limit=1001`/`offset` inválido;
usuário sem `finance:read` → 403; título de outro tenant **com** baixas por
HTTP (o teste usa owner-b no título de A, já com baixa — ok) e empresa irmã do
mesmo tenant (decisão D3); e o "hoje" do handler com relógio injetável, hoje
não determinístico em teste.

## 3. Achados verificados (arquivo:linha)

| # | Severidade | Achado |
| --- | --- | --- |
| A1 | **Média** | `resolvePaymentThresholdCents` e `resolveChargeRule` recebem `paidAt` cru e comparam `date` com o timestamp; a sonda pgx mostra o mesmo instante virando dia 05 ou 06 conforme o offset. GET usa São Paulo e pode divergir da baixa (`approval_repository.go:617`, `settlement_repository.go:173/345`). **Pré-existente**, exposto agora. |
| A2 | Baixa | `civilDate` cai em UTC silenciosamente se `America/Sao_Paulo` não carregar (`settlement.go:77-81`). Na imagem atual funciona **por acidente**: o binário só tem tzdata porque `internal/modules/funeral/agenda.go:10` importa `time/tzdata` e o `cmd/api` linka o funeral (`cmd/api/main.go:20`); o `Dockerfile:39-51` não instala tzdata nem define `TZ`. Robustez: embutir tzdata num pacote comum (platform/finance), não depender do funeral. |
| A3 | Baixa | A rota de tetos não está no ADR §8 (`docs/adr/0058-...:547-567`); a de settlements está (`:551`). Contrato de permissão/shape fica só no código. |
| A4 | Baixa | GET de tetos devolve empresa + tenant e a "efetiva" é a primeira, regra implícita (`payment_threshold.go:71-105`); sem `effective`/documentação. |
| A5 | Baixa | Shape de settlements sem `method`/`reference`/`bank_account_id`/`cash_session_id` (payment) e sem `company_id`/`created_at` (`settlement_http.go:64-97`). |
| A6 | Baixa | Paginação sem `next`/`total`, offset-based, `limit>1000` truncado em silêncio (`settlement_http.go:24-41`, `listLimit`). |
| A7 | Baixa | GET de tetos não aceita `company_id`; um admin `allCompanies` que cadastra o teto de outra empresa do tenant não o relê sem trocar de empresa (cadastro aceita `company_id` no corpo, `payment_threshold_http.go:26/53-57`). |

Não é achado: o GET de tetos exigir empresa no principal (403 sem empresa,
`payment_threshold_http.go:99-103`) é coerente com o POST/PATCH, que usam o
mesmo `paymentThresholdScope` (`:141-147`).

## 4. O que não verifiquei

- Execução em hml (não houve deploy); os 404 na borda são o estado do Caddy em
  main (`deploy/staging/Caddyfile:146-160`).
- Relógio/fuso do container em hml: a sonda foi local, com pgx e Postgres
  reais; o desvio de 21h–23h59 BRT decorre do código e da serialização, não de
  um teste em hml.
- Carga/plano de execução da query de settlements com títulos grandes.

## 5. Decisões que precisam de registro (para o Líder decidir)

| # | Decisão | Evidência | Dono sugerido |
| --- | --- | --- | --- |
| D1 | Manter `finance:read` no GET de tetos (leitura operacional, inclui auditor) e **adicionar as três rotas de threshold ao §8 do ADR**, com permissão de cada uma | `production_http.go:100-102`; `auth.go:46`; `0064:35-50`; ADR `:547-567` | Arquiteto + Documentação |
| D2 | Fixar o contrato do GET: lista empresa+tenant, primeiro = efetivo, data = hoje em São Paulo, sem `company_id`; ou acrescentar `effective`/`company_id` | `payment_threshold.go:71-105`; ADR `:119/:214/:324` | Arquiteto |
| D3 | Visibilidade de settlements por tenant (sem CNPJ), igual a títulos; se o produto exigir isolamento por CNPJ, aplicar a todas as leituras com escopo `allCompanies` | `settlement_repository.go:499-520`; `repository.go:645`; ADR `:541` | Produto/Arquiteto |
| D4 | Incluir `method`/`reference`/`bank_account_id`/`cash_session_id` do payment no histórico (ADR §2.4 fala em payment+settlement) ou documentar que v1 expõe só a composição | `settlement_http.go:64-97`; ADR `:126/:265-269` | Produto/Arquiteto |
| D5 | Normalizar a data civil de São Paulo na seleção de teto e de regra de encargo (`civilDate(paidAt)` nos dois pontos) e cobrir o limite com teste; separar da fatia de leitura | `approval_repository.go:617`; `settlement_repository.go:173/345`; `settlement.go:77-84` | Engenheiro Go (fatia própria) |
| D6 | Contrato de paginação de settlements: offset/limite (100/1000) e ausência de `next`/`total`; padronizar com `next_cursor` dos títulos ou documentar | `settlement_http.go:24-41`; `production_http.go:157-160` | Arquiteto |

## 6. Roteiro de aceite em hml (CI/CD)

**Pré-requisito de borda (duas linhas, sem elas os dois GETs dão 404):**
incluir `/v1/finance/payment-thresholds` na lista de `@finance_list`
(`deploy/staging/Caddyfile:146-150`) e acrescentar `/settlements` ao regex de
`@finance_detail` (`:156-160`, ex.:
`titles/<uuid>(/installments|/settlements)?`). Validar e recarregar o Caddy.

1. Sem token, `GET /v1/finance/payment-thresholds` e
   `GET /v1/finance/titles/{id}/settlements` → **401**, não 404 (prova o
   roteamento sem afrouxar auth).
2. Criar (FICTICIO) um teto da empresa vigente hoje e um teto do tenant
   (fallback). Com usuário `finance:read` da empresa: GET tetos → **200**,
   teto da empresa primeiro, do tenant depois, `amount_cents` e datas corretos;
   empresa irmã do mesmo tenant não aparece.
3. Usuário com `finance:read` mas sem `configure_approval_threshold` → **200**
   (decisão D1); usuário de grupo sem `finance:read` → **403**; tenant sem
   teto → **200 `{"items":[]}`**.
4. Criar título e baixar uma parcela (ou usar cenário já existente); GET
   settlements → **200** com uma baixa, composição em centavos, `paid_at` UTC;
   título sem baixas → **200 []**; UUID inexistente → **404
   FINANCE_REFERENCE_NOT_FOUND**; título de outro tenant → **404**;
   `limit=1&offset=1` pagina; `limit=0`/`offset=-1` → **400**.
5. Confirmar `Cache-Control: no-store` nas duas respostas.
6. Borda: `POST`/`PATCH` nos caminhos GET e sufixos estranhos → **404**;
   nenhuma rota nova fora do contrato.
7. **Não** usar o passo de limite de vigência (teto vencendo hoje às 22h BRT)
   como aceite desta fatia até D5: hoje o resultado pode variar com o offset do
   `paid_at` e isso é o defeito A1, não o GET.

## 7. Posição sobre publicar

**Sim, publicar em hml** assim que as duas linhas de Caddy entrarem — as rotas
são somente leitura, não movem dinheiro e seguem `finance:read`. Antes de a
tela de tetos ser usada para decidir baixa no limite do dia, D5 precisa ser
resolvido; e o contrato só fica "pronto" com D1–D4/D6 registrados no ADR ou no
contrato. Nada disso exige rework do commit `0a7a74e`.
