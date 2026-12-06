# Parecer — FIN-03C (#160), PR #166

**Veredito final: APROVADO.** Rework (commits `fc267d9`+`a008afe`) fechou o
único bloqueante do parecer anterior: `createPayment` (`production_http.go`)
agora resolve `direction` da parcela via `GetInstallmentDirection` e, para
`payable`, chama `SettlePayableInstallment` em vez de `CreatePaymentIdempotent`,
com `ErrApprovalRequired` mapeado para `409 APPROVAL_REQUIRED` (com
`approval_id` no corpo). Verifiquei por execução própria, não pelo relato.

## Atualização — rework fc267d9+a008afe (05/12/2026)

Reexecutei do zero em container Postgres 16 descartável novo (porta 55497,
papel `amparius_app LOGIN NOSUPERUSER NOBYPASSRLS`):

- `goose up` 1→60: limpo, `goose: successfully migrated database to version: 60`.
- `go build ./...` e `go vet ./internal/modules/finance/...`: sem erro.
- `go test ./internal/modules/finance/... -run "Approval|FIN03C|Payable" -v`:
  `TestApproval_FIN03C` PASS e `TestFinancePaymentsHTTP_PayableApprovalGate`
  PASS (novo teste do rework, 268 linhas).
- Suite completa do pacote: as mesmas 2 falhas pré-existentes em `identity`
  (`TestRepositoryFinanceTitlePartyNameTenantIsolation`,
  `TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation`,
  `permission denied for table tenant`, SQLSTATE 42501) — já confirmadas
  antes contra `origin/main` sem este PR; não bloqueiam.

`git diff 2074bed..a008afe --stat`: só 3 arquivos, 337 linhas, todas adição —
`production_http.go` (+46), `approval_repository.go` (+23, só a função nova
`GetInstallmentDirection`), e o novo teste (+268). Nenhuma linha de lógica
pré-existente foi alterada; confirmei a função nova por leitura completa
(`approval_repository.go:360-377`): lê `finance.title.direction` via JOIN com
`finance.installment`, escopado por `tenant_id` da transação (RLS), devolve
`ErrNotFound` em `pgx.ErrNoRows`. Sem risco de vazamento cross-tenant.

Li `production_http.go:210-285` (`createPayment`) por completo: decodifica
`approval_id` opcional do corpo; resolve `direction`; para `payable`, exige
principal autenticado e chama `SettlePayableInstallment` passando
`company_id`/`requestedBy` do principal e o `approval_id` do corpo; em
`ErrApprovalRequired` responde `409` com `code: APPROVAL_REQUIRED` e
`approval_id` da aprovação recém-criada no corpo; outros erros vão a
`writeApprovalServiceError` (mesmo mapeador já revisado, inclui
`ErrApprovalNotGranted`/`ErrApprovalAlreadyUsed`/`ErrSelfApprovalNotAllowed`).
Para `receivable`, segue intacto o caminho `CreatePaymentIdempotent`.

Li o novo teste `production_http_payable_approval_test.go` por completo: sobe
Postgres real como `amparius_app`, exercita via HTTP (não chamando Go
diretamente) exatamente os casos pedidos — AC-10 sem teto (409, zero
`payment` gravado), abaixo do teto (201 direto, sem `approval_id`), acima do
teto sem `approval_id` no corpo (409 com `approval_id` criado, zero
`payment`), segregação de funções (requisitante não decide a própria
aprovação; decisor diferente aprova), consumo único (replay do mesmo
`approval_id` numa segunda parcela/tentativa → `409 APPROVAL_ALREADY_USED`),
e o caminho `receivable` preservado sem gate (`201` direto via
`CreatePaymentIdempotent`). Todos os asserts batem com o comportamento que
rodei.

Confirmei também, por grep nas rotas registradas em
`production_http.go`/`approval_http.go`, que `POST /v1/finance/payments` é o
único endpoint HTTP que grava `finance.payment` — não há caminho alternativo
que contorne o teto.

**Achado não bloqueante mantido**: `finance:approve_payment`/`approve_cash`/
`approve_cash_batch` continuam sem grant a nenhum grupo RBAC via migration
(diferente do precedente `finance:post`, grants 0049/0052). Concordo que
isto é dívida não bloqueante — o controle funciona fim a fim via API; falta
apenas a concessão administrativa antes de abrir a UI desta fatia, que pode
ser feita manualmente (tela RBAC-02B já existente) ou via seed futuro.

Falhas em `identity`: confirmadas pré-existentes, reconfirmadas aqui de novo
no mesmo ambiente — não bloqueiam este parecer.

---

## Histórico — parecer original (REWORK)

**Veredito original: REWORK.** Um bloqueante confirmado por execução própria: o motor
de aprovação por teto (migration 0060, `SettlePayableInstallment`) existe e
está correto, mas **não está acoplado ao endpoint real do ADR**
(`POST /v1/finance/payments`). Esse endpoint continua chamando
`CreatePaymentIdempotent`, que não lê `finance.payment_threshold`, não exige
`approval_id` e não verifica `direction`. Ou seja: hoje, por HTTP, qualquer
baixa a pagar acima do teto é executada direto, sem aprovação — o contrário
exato do que a ADR 0058 §3/§8 e a AC-07/AC-10 exigem. A porta de aprovação só
é alcançável chamando `SettlePayableInstallment` diretamente em Go (como os
testes fazem), nunca pela API.

Revisão no worktree `D:\dev\amparius-fin03c` (branch `feat/fin-03c-ap-approval`,
commits `bb9a795`+`f7200c3`+`2074bed`, base `main` `7797aed` — já inclui
FIN-03B aprovada). Container Postgres 16 descartável (`fin03c-pg`, porta
55497, papel `amparius_app LOGIN NOSUPERUSER NOBYPASSRLS`). Não alterei código
nem migration.

## 0. Escopo do PR — confirmado

`git diff 7797aed..HEAD --stat`: 8 arquivos — `approval_http.go`,
`approval_repository.go`, `approval_integration_test.go` (novos),
`migrations/0060_finance_payment_threshold_approval.sql` (nova),
`settlement_repository.go` (+append do `approval_id` ao `SettleInstallment`,
7 linhas), `repository.go` (campo `ApprovalID` em `Payment` e opção
`WithOutboxEvents`), `auth.go` (3 permissões novas), `cmd/api/main.go`
(injeção do outbox no repositório financeiro e registro das novas rotas).
Nenhum arquivo fora do financeiro.

## 1. Migration 0060 — lida e testada

Executei eu mesmo (não aceitei o relato): `goose up` 1→60 limpo (60
migrations), `down`×2/`up`×2 isolado na 0060, limpo, `goose status` final =
60.

- `finance.payment_threshold`: `EXCLUDE USING gist` com a mesma forma do
  `charge_rule` (0059) — mesmo padrão já aprovado, não repeti o teste de
  colisão porque é idêntico ao já verificado na FIN-03B.
- `finance.approval`: `approval_kind_subject_ck` cobre os três `kind`
  possíveis (só `payment_release` é emitido nesta fatia); `UNIQUE
  (tenant_id, idempotency_key)` separado do domínio de idempotência de
  `payment`. Append-only confirmado por grant (`SELECT, INSERT` só) e por
  gatilho `approval_append_only`.
- `finance.approval_decision`: `UNIQUE (tenant_id, approval_id)` garante uma
  decisão por pedido; gatilho `reject_self_approval` é o backstop no banco
  da segregação de funções (aplicação já recusa em código antes de inserir).
  Append-only confirmado (grant + gatilho `approval_decision_append_only`).
- `finance.payment.approval_id` + `UNIQUE (tenant_id, approval_id)`: uma
  aprovação só pode ser consumida por um pagamento; violação mapeada em
  código para `ErrApprovalAlreadyUsed` (`settlement_repository.go:390-393`).

## 2. Execução própria — `go build`/`go vet`/`go test`

```
go build ./...                                    → sem erro
go vet ./internal/modules/finance/... ./internal/platform/auth/...  → sem erro
go test ./internal/modules/finance/... -run Approval -v
--- PASS: TestApproval_FIN03C
```

`TestApproval_FIN03C` (406 linhas) é abrangente e eu o rodei contra o
Postgres descartável real como `amparius_app`: reproduz e PASSA em AC-03
(baixa aceita com sessão aberta; recusada com sessão fechada e com sessão
inexistente), AC-07 (acima do teto não grava `payment` nem consome a
`Idempotency-Key` original — confirmei por `count(*) = 0` em
`finance.payment`), AC-08 (autoaprovação recusada em código e, inserindo
direto via SQL administrativo, também pelo gatilho; segunda decisão
recusada), AC-09 (approval_id consome exatamente a parcela/valor pedidos;
reutilização e mismatch recusados), AC-10 (sem teto vigente = falha fechada,
exige aprovação até para R$ 50,00; abaixo do teto liquida direto sem
aprovação nem `approval_id`), AC-32 (replay idempotente do pedido devolve o
mesmo `approval_id` sem duplicar; corpo diferente é `ErrIdempotencyConflict`),
guarda `direction=payable` (parcela a receber é recusada com
`ErrInvalidApprovalDecision`), RLS cross-tenant (zero linhas vazadas nas 3
tabelas nas 3 tabelas, decisão cross-tenant é `ErrNotFound`), append-only via
conexão administrativa, e ausência de `DELETE` no grant de `amparius_app`
(`has_table_privilege` falso nas duas tabelas).

Evento `finance.approval.decided` v1: confirmei no outbox, 1 linha por
decisão, payload sem PII e sem a nota de decisão (só
`approval_id/kind/subject_id/decision/amount_cents/decided_at`) — bate com o
código (`approval_repository.go:252-253`) e com o teste
(linhas 270-280).

Suite completa do pacote `finance`: **2 falhas**, as mesmas
`TestRepositoryFinanceTitlePartyNameTenantIsolation` e
`TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation`
(`permission denied for table tenant`, SQLSTATE 42501) já confirmadas
pré-existentes no parecer FIN-03B. Reconfirmei agora especificamente contra
`origin/main` **sem este PR** (commit `0f863b8`, antes de qualquer migration
FIN-03): migrei uma base nova até a versão 56 e rodei os dois testes
isoladamente — falham com o mesmo erro e SQLSTATE. Não são introduzidas nem
agravadas pela FIN-03C.

## 3. Achado bloqueante — gate de aprovação não chega ao endpoint real

A ADR 0058 é explícita, duas vezes:

- §3, passo 2: "Ao baixar, o servidor lê `finance.payment_threshold`
  vigente... Se `payment.amount > teto`, a baixa **não** é executada:
  responde `409 APPROVAL_REQUIRED`..."
- §8, tabela de endpoints: `POST /v1/finance/payments` — "Baixa total/parcial;
  calcula encargos; **exige `approval_id` acima do teto**."

Ou seja: o próprio `POST /v1/finance/payments` (já existente desde a FIN-03B)
é quem deveria aplicar o gate. Inspecionei
`internal/modules/finance/production_http.go:207-239`
(`createPayment`) e confirmei que ele chama `h.service.CreatePaymentIdempotent`
(`repository.go:840`), **não** `SettlePayableInstallment`. Li
`CreatePaymentIdempotent` por completo: não lê `payment_threshold`, não exige
`approval_id`, não verifica `direction`. `ApprovalAuthenticatedRoutes`
(`approval_http.go:29-36`) só registra `POST /v1/finance/approvals`,
`POST /v1/finance/approvals/{id}/decision` e `GET /v1/finance/approvals` —
nenhuma rota chama `SettlePayableInstallment`.

Consequência prática, reproduzível: um cliente HTTP autenticado com
`finance:write` pode hoje baixar uma conta a pagar de qualquer valor via
`POST /v1/finance/payments` sem jamais passar pelo teto, pela aprovação ou
pela segregação de funções — o controle inteiro desta fatia (#160) fica
inacessível pela única porta que o ADR nomeia. `ErrApprovalRequired` também
não está mapeado em `writeApprovalServiceError`
(`approval_http.go:165-182`): cai no `default` e devolveria 503
`FINANCE_UNAVAILABLE`, nunca `409 APPROVAL_REQUIRED` — mas isso é secundário
ao fato de que o caminho nem é alcançado.

Isto não é "fora de escopo declarado" (como foi, de forma aceitável, a
ausência de endpoint na FIN-03B): aqui o endpoint **já existe** e a própria
ADR diz que é ele que deve aplicar o controle. O trabalho de banco e de
caso de uso está certo; falta a última ligação.

**Correção exata**: em `createPayment` (`production_http.go`), para
`direction = payable`, chamar `SettlePayableInstallment` no lugar de
`CreatePaymentIdempotent` — passando `company_id`/`requestedBy` do principal
e, quando o corpo trouxer `approval_id`, repassá-lo; mapear
`ErrApprovalRequired` para `409 APPROVAL_REQUIRED` (com o `approval_id`
criado no corpo da resposta, como a ADR exige) em
`writeApprovalServiceError` (ou unificar os dois mapeadores de erro). Para
`direction = receivable`, o caminho atual (`CreatePaymentIdempotent`) segue
válido — a aprovação é exclusiva de AP.

## 4. Achado não bloqueante — permissão sem grant em nenhum grupo

`finance:approve_payment`/`finance:approve_cash`/`finance:approve_cash_batch`
(auth.go) não aparecem em nenhuma migration de seed de grupo RBAC (busquei em
`migrations/`: zero ocorrências). Diferente de `finance:post`, que foi
concedido a um grupo nas migrations 0049/0052. Hoje, mesmo depois de corrigir
o achado 1, nenhum usuário consegue decidir uma aprovação até um
administrador conceder a permissão manualmente pela tela de grupos (já
existente, RBAC-02B). Não é bloqueante — é operável via admin — mas recomendo
decidir, antes de abrir a UI desta fatia, se `finance:approve_payment` entra
no grupo padrão de gestores financeiros ou fica deliberadamente fora do seed.

## 5. Não verificado

- Qualquer comportamento de UI/frontend (fora de escopo desta fatia,
  consistente com o padrão já aprovado na FIN-03A/B).
- Contrato HTTP publicado em `docs/contracts/` para os novos endpoints de
  aprovação — não existe ainda (mesmo padrão "schema/caso de uso antes do
  contrato" já aceito nas fatias anteriores); vale registrar quando o
  achado 1 for corrigido, já que o contrato precisa descrever o novo
  comportamento de `POST /v1/finance/payments`.
- Teste de concorrência real (duas decisões simultâneas sobre o mesmo
  `approval_id`, ou duas baixas simultâneas com o mesmo `approval_id`) — o
  código usa `lockFinanceKey`/`UNIQUE` como defesa, mas não executei um teste
  de corrida.
- Ambiente onde a migration 0060 já tenha sido aplicada de fato — não
  encontrei evidência de `up` real fora deste container descartável.

## Decisão sobre falhas em `identity`

Pré-existentes, confirmadas também em `origin/main` sem este PR (seção 2).
Não bloqueiam este parecer.
