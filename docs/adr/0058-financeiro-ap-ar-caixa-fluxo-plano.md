# ADR 0058 — Financeiro v1: contas a pagar e a receber, baixa parcial, aprovação, caixa em pontos, lote de conferência e fluxo projetado

Status: **aprovado** em 05/12/2026 (parecer final em `docs/qa/adr-0058-parecer.md`
e decisão de Ronaldo sobre as lacunas L1–L11). As decisões de produto D1–D9 e as
lacunas L4, L5, L7, L8, L10 e L11 foram fechadas por Ronaldo e não são reabertas
aqui; não há mais critério condicional nesta entrega (§15 registra as decisões,
não pendências). Nenhuma migration, código, contrato HTTP ou PRD é alterado
nesta entrega: o ADR desenha a fatia seguinte e fixa os critérios antes da
implementação (AGENTS.md §2.7 e §9).

Referências obrigatórias: [ADR 0047](0047-finance-cash-sessions.md) (sessões de
caixa), [ADR 0053](0053-catalogo-pacote-fechado.md) (pacote fechado do plano),
[ADR 0054](0054-centro-custo-por-cnpj.md) (centro de custo por CNPJ),
[ADR 0056](0056-rbac-grupos-permissoes-efetivas.md) (RBAC e permissão efetiva),
[ADR 0057](0057-ajuda-contextual.md) (ajuda contextual e `screenId`/`helpId`),
[ADR 0023](0023-relay-fila-offline-contrato-caixa.md) (caixa offline no relay),
[DER v0.9](../data/DER.md), [contrato de títulos e pagamentos](../contracts/finance-titles-payments-v1.md),
[contrato de sessões de caixa](../contracts/finance-cash-sessions-v2.md),
[contrato de eventos da outbox](../contracts/outbox-event-v1.md) e
[PRD](../prd/PRD.md).

## Contexto

O financeiro atual já tem o essencial: `finance.title`, `finance.installment`,
`finance.payment`, `finance.cash_session`, `finance.cash_movement`,
`finance.cost_center` e `finance.bank_account`, com RLS por tenant, baixa
parcial protegida por gatilho de saldo, idempotência da baixa, sessão aberta por
usuário e fechamento com contagem, esperado, diferença e nota. O que falta é a
camada de produto que transforma isso em contas a pagar e a receber de verdade:

- não há aprovação de pagamento acima de teto, nem segregação entre quem pede e
  quem aprova;
- a tolerância de caixa foi deliberadamente deixada fora do ADR 0047;
- o caixa é por usuário, não por ponto, e não existe segunda conferência em
  lote pela tesouraria;
- não existe plano funerário como contrato de cobrança (venda única ou
  assinatura mensal) que origine títulos;
- não existe fluxo de caixa projetado;
- juros, multa e desconto não existem como regra datada por tenant;
- títulos a receber só nascem por lançamento manual e pelo evento do funeral.

Esta fatia cobre AP/AR completo, caixa em pontos, lote de conferência e fluxo
projetado, no SaaS online e no client web. Ficam fora, por decisão: OFX/CNAB,
ledger/contabilização, cobrança em lote por convênio, NFS-e real, OIDC/MFA,
estorno/`chargeback`, geração de boleto ou cobrança PIX por PSP e conciliação
bancária.

## Decisões registradas

| # | Decisão (Ronaldo) | Onde este ADR materializa |
| --- | --- | --- |
| D1 | Baixa e pagamento parciais em AP e AR, com saldo por parcela e histórico de baixas; cada pagamento reflete no caixa. | §1, §2, §8 e AC-01..AC-06 |
| D2 | AP com aprovação de um nível acima de um teto configurável; abaixo, o operador paga; acima, exige quem tem permissão de aprovar. | §3, §10 e AC-07..AC-10 |
| D3 | AR nasce de evento do funeral (`finance.title.requested` v1), do cadastro de plano funerário (pacote fechado do ADR 0053) e de lançamento manual. | §4 e AC-11..AC-12 |
| D4 | Plano funerário é, normalmente, venda única com parcelas (à vista ou N parcelas); também aceita assinatura mensal enquanto o contrato estiver vigente. O cadastro tem modalidade `venda única` ou `assinatura`. | §5 e AC-13..AC-16 |
| D5 | Juros, multa e desconto com cálculo automático por regra: taxa diária, carência e multa por tenant, com vigência; recálculo na baixa. | §2 e AC-04, AC-05, AC-29, AC-35 |
| D6 | Tolerância de caixa configurável por tenant; acima do limite, o fechamento exige justificativa e aprovação. | §6.1, emenda ao ADR 0047, e AC-17 |
| D7 | Fluxo de caixa projetado com horizonte configurável por CNPJ, padrão de 90 dias. | §7 e AC-18..AC-20 |
| D8 | O fluxo projetado inclui títulos em aberto (AP e AR), assinaturas previstas e o saldo atual de caixa/contas no início do horizonte. | §7 e AC-18..AC-20 (saldo bancário via `bank_account.opening_balance`, L7/L8 decididos) |
| D9 | Vários caixas por CNPJ, por ponto; o financeiro recebe caixas fechados e faz a segunda conferência em lote, por forma de pagamento; o lote é documento de conferência/custódia, não receita; o dinheiro entra no financeiro na importação. | §6.2 e AC-21..AC-26 |

Interpretação registrada de D2: o repositório não tem hierarquia de papéis; a
"aprovação de um nível acima" é aplicada como **permissão de aprovar + segregação
de funções**, nunca como promoção automática de papel. Quem solicita não pode
aprovar a própria solicitação (garantido no banco por trigger, não só na tela).

## 1. Modelo de dados

Todas as tabelas novas ficam no schema `finance`, carregam `tenant_id NOT NULL`
com FK para `identity.tenant`, RLS
`USING (tenant_id = current_setting('app.tenant_id')::uuid)` e
`WITH CHECK` equivalente. **Unidade monetária:** colunas são `numeric(18,2)` em
**reais** (não em centavos); payload de evento e campo `*_cents` de contrato são
**inteiros em centavos**, convertidos na borda. Tempo é `timestamptz` em UTC;
data civil é `date`; concorrência é `version int`; enum é tabela de domínio em
`identity.domain_value`, nunca `enum` do Postgres.

```mermaid
erDiagram
  TENANT ||--o{ TITLE : has
  TITLE ||--o{ INSTALLMENT : splits
  INSTALLMENT ||--o{ PAYMENT : settled_by
  PAYMENT ||--o| SETTLEMENT : has
  TITLE }o--o| COST_CENTER : classified_by
  TENANT ||--o{ CHARGE_RULE : configures
  TENANT ||--o{ PAYMENT_THRESHOLD : configures
  TENANT ||--o{ CASH_TOLERANCE : configures
  COMPANY ||--o{ CASH_POINT : owns
  CASH_POINT ||--o{ CASH_SESSION : hosts
  CASH_SESSION ||--o{ CASH_SESSION_COUNT : counts
  CASH_SESSION ||--o{ CASH_BATCH_ITEM : consolidated_in
  CASH_BATCH ||--o{ CASH_BATCH_ITEM : contains
  CASH_BATCH ||--o{ CASH_BATCH_METHOD : totals_by
  TENANT ||--o{ APPROVAL : requests
  APPROVAL ||--o| APPROVAL_DECISION : decided_by
  COMPANY ||--o{ PLAN_CONTRACT : sells
  PLAN_CONTRACT ||--o{ PLAN_CYCLE : bills
  PLAN_CYCLE |o--o| TITLE : generates
  COMPANY ||--o| CASH_FLOW_SETTING : configures
```

### 1.1 Tabelas existentes e o que muda

| Tabela | Estado atual | Mudança nesta fatia |
| --- | --- | --- |
| `finance.title` | `direction`, `party_id`, `amount`, `due_date`, `status`, `origin`, `description`, `cost_center_id`, `version` | Acrescentar `company_id` **nullable**, vindo do principal (resolvido via `identity`/contexto da requisição, não por `JOIN`; **decidido**, Ronaldo, 05/12/2026 — L7), com FK composta `(tenant_id, company_id) → identity.company` e backfill por migration (nulo quando o principal histórico não tem empresa — vira o balde "sem CNPJ" do §7); ampliar o domínio `finance_title_origin` com `funeral_event` e `plan`, e garantir que `amount` = soma exata de `installment.amount`. |
| `finance.installment` | `title_id`, `number`, `amount`, `due_date`, `status`, `version` | Sem coluna nova. `status` passa a ser derivado e persistido na mesma transação da baixa (`open` → `partially_paid` → `paid`), com grant de `UPDATE` só em `status`, `version`, `updated_at` (migration forward-only). |
| `finance.payment` | `installment_id`, `bank_account_id`, `amount`, `paid_at`, `method`, `reference`, `session_id`, `idempotency_key` | Acrescentar `principal_amount numeric(18,2) NOT NULL` (parte do pagamento que abate principal; backfill = `amount` para linhas antigas), `approval_id` nullable com `UNIQUE (tenant_id, approval_id)` e `company_id` nullable (L7). Continua append-only; `principal_amount` é imutável após o INSERT. |
| `finance.cash_session` | sessão por usuário, `opening_amount`, fechamento com `expected/counted/difference`, `close_note`, chaves de idempotência | Acrescentar `point_id` (backfill e depois `NOT NULL`; sessão legada recebe o ponto `legacy` do §6.2), `requires_approval` e `approval_id` nullable. `counted_amount` passa a ser a soma das contagens ativas do método `cash` (o esperado da sessão é só dinheiro, ADR 0047); as demais formas vivem em `cash_session_count` e alimentam a conferência do lote. |
| `finance.cash_movement` | `session_id`, `kind`, `amount`, `reason`, `idempotency_key` | Sem coluna nova. A importação de lote cria no máximo um movimento `in` e nunca cria receita. |
| `finance.cost_center` | por empresa (ADR 0054) | Sem mudança. Continua opcional no título. |
| `finance.bank_account` | nome, tipo, banco, agência, conta | **Decidido (Ronaldo, 05/12/2026 — L8):** acrescentar `opening_balance numeric(18,2) NOT NULL DEFAULT 0` e `opening_balance_at date` nullable (data a que o saldo informado se refere); valores informados manualmente no cadastro da conta (sem OFX/ledger, fora do escopo desta fatia). O fluxo projetado soma `opening_balance` de todas as contas da empresa ao saldo inicial do horizonte quando `opening_balance_at <= data inicial do horizonte`; conta sem `opening_balance_at` entra com saldo 0 e aviso na UI. |

### 1.2 Tabelas novas (14)

| Tabela | Colunas principais | Restrições e papel |
| --- | --- | --- |
| `finance.charge_rule` | `id`, `tenant_id`, `company_id` nullable, `direction` (`receivable`/`payable`), `daily_interest_rate numeric(18,6)`, `grace_days int`, `penalty_rate numeric(18,6)`, `discount_rate numeric(18,6)`, `valid_from date`, `valid_to date` nullable, `version`, `created_at`, `updated_at` | Regra datada por tenant, opcionalmente por CNPJ e direção; taxas em fração decimal (0,02 = 2%). `UNIQUE (tenant_id, id)` (pai de FK composta); `CHECK (valid_to IS NULL OR valid_to >= valid_from)`. Não sobreposição por `EXCLUDE USING gist (tenant_id WITH =, COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =, direction WITH =, daterange(valid_from, valid_to, '[]') WITH &&)`; precedência CNPJ > tenant, depois `valid_from` mais recente. Editável só enquanto não usada em baixa. |
| `finance.payment_threshold` | `id`, `tenant_id`, `company_id` nullable, `amount numeric(18,2)`, `valid_from`, `valid_to` nullable, `version` | Teto de AP, com o mesmo `EXCLUDE` de vigência de `charge_rule` e precedência CNPJ > tenant. Sem linha, toda AP exige aprovação (fail-closed). |
| `finance.cash_tolerance` | `id`, `tenant_id`, `scope` (`session`/`batch`), `amount numeric(18,2)`, `valid_from`, `valid_to` nullable, `version` | Tolerância de diferença de caixa por tenant (D6), com `EXCLUDE` de vigência por `(tenant_id, scope)`. `session` é a tolerância do fechamento; `batch` é a do lote. **Decidido (Ronaldo, 05/12/2026 — L11):** o limite do lote **reaproveita** `cash_tolerance` com `scope = 'batch'` — mesma tabela, mesma UI de configuração, cadastrado separadamente do `scope = 'session'`. Sem linha vigente do escopo, o limite é 0 (fail-closed: qualquer diferença de lote exige aprovação). |
| `finance.cash_point` | `id`, `tenant_id`, `company_id`, `code`, `name`, `status`, `version` | Ponto de caixa por CNPJ. `UNIQUE (tenant_id, company_id, code)`, `UNIQUE (tenant_id, id)`, FK composta para `identity.company`. RLS exige tenant e empresa. |
| `finance.cash_session_count` | `id`, `tenant_id`, `session_id`, `method`, `counted_amount numeric(18,2)`, `version`, `superseded_at`, `superseded_by` | Contagem por forma de pagamento, **versionada**: cada correção insere nova linha e marca a anterior com `superseded_at`; `counted_amount` nunca muda. `UNIQUE (tenant_id, session_id, method) WHERE superseded_at IS NULL`. Grant de `UPDATE` só em `superseded_at`/`superseded_by`. |
| `finance.cash_batch` | `id`, `tenant_id`, `company_id`, `destination_session_id`, `status` (`draft`/`pending_approval`/`closed`/`imported`/`cancelled`), `counted_amount`, `expected_amount`, `difference_amount`, `close_note`, `closed_by`, `closed_at`, `imported_at`, `requires_approval`, `approval_id` nullable, `idempotency_key`, `version` | Documento de conferência da tesouraria. `UNIQUE (tenant_id, idempotency_key)`, `UNIQUE (tenant_id, id)`; destino é sessão **aberta**, do mesmo tenant e da mesma empresa do lote (validado por trigger no import). `CHECK (NOT requires_approval OR approval_id IS NOT NULL)`; `CHECK (status <> 'pending_approval' OR requires_approval)`. Estados: `draft → pending_approval → closed → imported`; `pending_approval → draft` em rejeição; `draft`/`pending_approval`/`closed → cancelled`; `imported` final (§6.2). |
| `finance.cash_batch_item` | `id`, `tenant_id`, `batch_id`, `session_id`, `expected_amount`, `counted_amount`, `difference_amount`, `justification`, `released_at` nullable | Uma sessão em no máximo um lote **ativo**: `UNIQUE (tenant_id, session_id) WHERE released_at IS NULL`. Só sessão fechada, do mesmo tenant e da mesma empresa do lote — a empresa é a do `cash_point` da sessão, validada por trigger. `counted_amount` é a soma de todas as contagens ativas da sessão (todas as formas); `expected_amount` é a soma do esperado por forma. Cancelar/rejeitar o lote marca `released_at` e libera a sessão. |
| `finance.cash_batch_method` | `id`, `tenant_id`, `batch_id`, `method`, `expected_amount`, `counted_amount`, `difference_amount`, `justification` | Totais por forma de pagamento; `UNIQUE (tenant_id, batch_id, method)`. Contagem cega e justificativa por método. |
| `finance.settlement` | `id`, `tenant_id`, `company_id` nullable, `payment_id`, `installment_id`, `payment_amount`, `principal_before`, `principal_after`, `penalty_total`, `interest_total`, `discount_total`, `penalty_paid`, `interest_paid`, `principal_paid`, `principal_written_off`, `charges_paid`, `total_due`, `rule_id` nullable, `rule_version` nullable, `days_late`, `grace_days`, `interest_from date`, `paid_at`, `computed_at`, `created_at` | Composição append-only da baixa. `UNIQUE (tenant_id, payment_id)` (uma baixa, uma composição); `charges_paid` (encargos pagos) `= penalty_paid + interest_paid`; `payment_amount = penalty_paid + interest_paid + principal_paid` (dinheiro); `principal_before = principal_paid + principal_written_off + principal_after`. FKs compostas para `payment` e `installment`; RLS por tenant; grants só `SELECT, INSERT`; trigger de imutabilidade; índice `(tenant_id, installment_id, paid_at, id)`. |
| `finance.approval` | `id`, `tenant_id`, `company_id`, `kind` (`payment_release`/`cash_close`/`cash_batch`), `subject_type` (`installment`/`cash_session`/`cash_batch`), `subject_id`, `amount`, `expected_amount` nullable, `counted_amount` nullable, `difference_amount` nullable, `requested_by`, `requested_at`, `reason_code`, `idempotency_key` | Pedido imutável. `requested_by` vem do principal. `amount` é o valor da baixa (`payment_release`) ou `abs(difference_amount)` nos casos de caixa/lote; `expected/counted/difference` guardam o **snapshot com sinal** do momento do pedido (obrigatórios em `cash_close`/`cash_batch`). `UNIQUE (tenant_id, id)`, `UNIQUE (tenant_id, idempotency_key)`, FK composta para `identity.company`. `CHECK (kind = 'payment_release' OR (expected_amount IS NOT NULL AND counted_amount IS NOT NULL AND difference_amount IS NOT NULL))`; `CHECK (kind = 'payment_release' OR amount = abs(difference_amount))`; `reason_code` em domínio controlado (`above_threshold`, `cash_difference`, `batch_difference`). |
| `finance.approval_decision` | `id`, `tenant_id`, `approval_id`, `decision` (`approved`/`rejected`), `decided_by`, `decided_at`, `note` | Uma decisão por pedido (`UNIQUE (tenant_id, approval_id)`), append-only; trigger (não CHECK) garante `decided_by <> requested_by` lendo `approval`. |
| `finance.plan_contract` | `id`, `tenant_id`, `company_id`, `party_id`, `package_id`, `package_name`, `price_list_id`, `mode` (`single`/`subscription`), `amount`, `installments_count` nullable, `billing_day` nullable, `start_date`, `end_date` nullable, `status` (`active`/`suspended`/`cancelled`/`ended`), `idempotency_key`, `version` | Contrato de cobrança do plano; `package_id` é referência opaca ao `catalog.package` (ADR 0053), com snapshot de nome e preço. `UNIQUE (tenant_id, idempotency_key)`, `UNIQUE (tenant_id, id)`. `CHECK (mode = 'subscription' OR installments_count > 0)`; `CHECK (mode <> 'subscription' OR billing_day BETWEEN 1 AND 28)`. `billing_day` é fixo por contrato, definido no cadastro e imutável depois (L5, decidido — ver §5). |
| `finance.plan_cycle` | `id`, `tenant_id`, `plan_contract_id`, `competence date`, `due_date`, `amount`, `title_id` nullable, `status` (`pending`/`billed`/`cancelled`) | Ciclo mensal. `UNIQUE (tenant_id, plan_contract_id, competence)`; `CHECK (status <> 'billed' OR title_id IS NOT NULL)`; FKs compostas para `plan_contract` e `title`. |
| `finance.cash_flow_setting` | `id`, `tenant_id`, `company_id`, `horizon_days int` default 90, `version`, `updated_at` | Horizonte por CNPJ (D7). `UNIQUE (tenant_id, company_id)`, `CHECK (horizon_days BETWEEN 1 AND 365)`. Sem linha, 90 dias. |

### 1.3 FKs compostas obrigatórias

O FK do Postgres não passa por RLS; por isso toda relação nova usa
`(tenant_id, parent_id)` e toda referência a CNPJ usa
`(tenant_id, company_id) → identity.company (tenant_id, id)`:

| Filha | FK composta |
| --- | --- |
| `title` | `(tenant_id, company_id) → identity.company` (company_id nullable, L7 decidido) |
| `payment` | `(tenant_id, approval_id) → approval`; `(tenant_id, company_id) → identity.company` |
| `settlement` | `(tenant_id, payment_id) → payment`; `(tenant_id, installment_id) → installment`; `(tenant_id, rule_id) → charge_rule`; `(tenant_id, company_id) → identity.company` |
| `cash_point` | `(tenant_id, company_id) → identity.company` |
| `cash_session` | `(tenant_id, point_id) → cash_point` |
| `cash_session_count` | `(tenant_id, session_id) → cash_session` |
| `cash_batch` | `(tenant_id, company_id) → identity.company`; `(tenant_id, destination_session_id) → cash_session`; `(tenant_id, approval_id) → approval` |
| `cash_batch_item` | `(tenant_id, batch_id) → cash_batch`; `(tenant_id, session_id) → cash_session` |
| `cash_batch_method` | `(tenant_id, batch_id) → cash_batch` |
| `charge_rule` | `(tenant_id, company_id) → identity.company` (company_id nullable) |
| `payment_threshold` | `(tenant_id, company_id) → identity.company` (company_id nullable) |
| `approval` | `(tenant_id, company_id) → identity.company` |
| `approval_decision` | `(tenant_id, approval_id) → approval` |
| `plan_contract` | `(tenant_id, company_id) → identity.company`; `party_id`/`package_id` são referências opacas, sem FK entre schemas |
| `plan_cycle` | `(tenant_id, plan_contract_id) → plan_contract`; `(tenant_id, title_id) → title` |
| `cash_flow_setting` | `(tenant_id, company_id) → identity.company` |

`approval.subject_id` é polimórfico e não tem FK; o `kind`/`subject_type`
coerente é validado por trigger antes de criar o pedido.

### 1.4 Invariantes de modelo

1. `title.amount` é sempre a soma exata de `installment.amount`; a distribuição
   de centavos segue a regra do contrato (primeiras parcelas absorvem o resto),
   nunca `float`.
2. Todo título tem `direction`; o sinal no fluxo projetado vem da direção, não
   de valor negativo armazenado.
3. `payment.amount > 0` e `0 <= payment.principal_amount <= payment.amount`; a
   soma de `principal_amount` das baixas nunca excede `installment.amount`. O
   gatilho de saldo passa a somar `principal_amount`, não `amount`.
4. `payment` e `settlement` são append-only; correção é lançamento
   compensatório em tabela própria (L10), nunca `UPDATE`/`DELETE` e nunca valor
   negativo em `payment`.
5. `cash_movement` é append-only; a importação de lote cria no máximo um
   movimento `in` por lote, e **nenhum** quando o total de dinheiro é zero.
6. `approval_decision` é única e imutável; aprovar duas vezes é conflito, não
   replay silencioso.
7. `plan_cycle` não pode gerar dois títulos para a mesma competência.
8. Um `cash_batch_item` só aceita sessão fechada, do mesmo tenant e da mesma
   empresa do lote; a sessão não pode estar em outro lote **ativo**
   (`released_at IS NULL`).
9. `company_id` de qualquer tabela nova vem do principal/contexto confiável,
   nunca do corpo da requisição.
10. Totais do lote consideram apenas itens ativos: `cash_batch.counted_amount =
    sum(cash_batch_method.counted_amount) = sum(cash_batch_item.counted_amount
    WHERE released_at IS NULL)`; o mesmo vale para `expected_amount` e
    `difference_amount`. Divergência é rejeitada no fechamento.
11. `payment.company_id` e `settlement.company_id` são iguais ao `company_id` do
    título da parcela (herdam quando nulo; divergência é rejeitada por trigger);
    `approval.company_id` é a empresa do principal que pediu e, quando o sujeito
    tem empresa, precisa ser a mesma (validado por trigger).

## 2. Liquidação: baixa parcial, juros, multa e desconto

### 2.1 Estado e saldo

O saldo de principal de uma parcela é
`installment.amount - sum(payment.principal_amount)`.
O status da parcela é derivado na mesma transação da baixa:

- sem baixa de principal → `open`;
- com baixa parcial → `partially_paid`;
- principal zerado → `paid`.

O status do título é agregado das parcelas: todas `paid` → `paid`; alguma baixa
→ `partially_paid`; nenhuma → `open`. "Vencido" **não** é status persistido: é
derivado de `due_date < hoje` e saldo > 0, para não precisar de job noturno e
para a projeção e a UI usarem a mesma regra.

### 2.2 Regra vigente

Na baixa, o servidor resolve `finance.charge_rule` pela **data do pagamento**
(fuso `America/Sao_Paulo`, convertida para UTC no armazenamento), pelo tenant,
pela direção do título e, se houver, pelo CNPJ. Precedência: regra do CNPJ
vence a do tenant; dentro do mesmo escopo, vence a de `valid_from` mais recente
≤ data. Não existe regra "aproximada": se nenhuma regra vigente existir, multa,
juros e desconto são **zero** e a resposta registra `rule_id = null`. Taxa nunca
é inferida, copiada de outro tenant ou digitada pelo operador.

### 2.3 Fórmula determinística

Com `P` = saldo de principal, `m` = taxa de multa, `j` = taxa diária de juros,
`c` = carência em dias e `des` = taxa de desconto:

- **Multa** é **uma vez por parcela**, calculada sobre o `principal_before` do
  primeiro pagamento com atraso **após a carência** (`d > c`). `penalty_total` é
  o acumulado da parcela e se repete em cada `settlement`; `penalty_paid` é o
  quanto dessa multa foi pago **naquela** baixa. O saldo de multa em aberto é
  `penalty_total - sum(penalty_paid)`.
- **Juros** são por período. No primeiro pagamento em atraso,
  `interest_from = due_date`, `d = max(0, data_pagamento - due_date)` e
  `dias_com_juros = max(0, d - c)`; nos pagamentos seguintes,
  `interest_from = último paid_at`, `d = data_pagamento - interest_from` e
  `dias_com_juros = d` (carência já consumida).
- **Carência vale para multa e juros**: se `d <= c`, não há multa nem juros; o
  pagamento abate só principal. A carência não concede desconto: o desconto
  continua exigindo pagamento até `due_date`.
- **Desconto** só existe para **quitação total e pagamento até o vencimento**
  (`data_pagamento <= due_date`); baixa parcial não ganha desconto e a parcela
  não ganha desconto depois. Nesse caso não há multa nem juros.

```
penalty_outstanding = penalty_total - sum(penalty_paid anteriores)
interest_total      = round_half_up(P * j * dias_com_juros)
bruto               = P + penalty_outstanding + interest_total
desconto            = min(P, round_half_up(P * des))        se quitação até o vencimento
total_devido        = max(0, bruto - desconto)              nesta baixa
```

- Arredondamento half-up para centavos; sobra de centavo vai para principal.
- **Ordem de aplicação:** multa → juros → principal. O desconto só reduz
  principal (nunca há encargos quando ele se aplica) e é registrado como
  `principal_written_off`.
- **Quitação sem circularidade:** calcula-se `total_devido` com desconto; se
  `payment.amount >= total_devido`, o desconto é concedido e a parcela quita; se
  for menor, o desconto **não** é concedido, recalcula-se `total_devido = bruto`
  e a baixa é parcial.
- `payment.amount` pode ser menor que `total_devido` (baixa parcial), mas nunca
  maior (sobrepagamento é `409`).
- O total pago em dinheiro nunca inclui o desconto: `payment_amount =
  penalty_paid + interest_paid + principal_paid`; o desconto aparece em
  `principal_written_off` e `principal_before = principal_paid +
  principal_written_off + principal_after`.

### 2.4 Registro auditável

Cada baixa grava uma linha append-only em `finance.settlement` com os campos do
§1.2. O histórico de baixas da parcela é a leitura de `payment` + `settlement`
em ordem de `paid_at, id`; nenhum valor é sobrescrito.

Exemplo de atraso (AC-04): parcela de R$ 1.000,00 vencida em 01/12, paga em
11/12, regra com multa 2%, juros 0,1%/dia e carência 0 → multa R$ 20,00, juros
R$ 10,00, total R$ 1.030,00. Pagando R$ 500,00: R$ 20,00 de multa, R$ 10,00 de
juros e R$ 470,00 de principal; `principal_after = 530,00`. Nova baixa em 15/12:
`interest_from = 11/12`, 4 dias, juros = `530,00 * 0,001 * 4 = 2,12`; multa = 0
(já cobrada); total R$ 532,12. Pagando R$ 532,12: juros R$ 2,12, principal
R$ 530,00, `principal_after = 0`, status `paid`.

Exemplo de desconto (AC-29): parcela de R$ 1.000,00 vencendo em 10/12, paga em
05/12 com regra de desconto 5% → total R$ 950,00; pagando R$ 950,00,
`principal_paid = 950,00`, `principal_written_off = 50,00`, status `paid`.
Pagando R$ 900,00, não há desconto (não quitou), `principal_paid = 900,00`,
`principal_after = 100,00`, status `partially_paid`.

## 3. Aprovação de contas a pagar e segregação

Fluxo:

1. O operador cria o título a pagar normalmente.
2. Ao baixar, o servidor lê `finance.payment_threshold` vigente para o CNPJ
   (ou tenant). Se `payment.amount > teto`, a baixa **não** é executada:
   responde `409 APPROVAL_REQUIRED` com o `approval_id` recém-criado.
3. O pedido nasce em `finance.approval` com `kind = payment_release`,
   `subject_type = installment`, `subject_id`, `amount` exato da baixa,
   `requested_by` do principal, `company_id` do contexto e `reason_code =
   above_threshold`.
4. Quem tem a permissão de aprovar decide uma única vez. **Decidido (Ronaldo,
   05/12/2026 — L4):** uma permissão por tipo de aprovação —
   `finance:approve_payment` (AP acima do teto), `finance:approve_cash`
   (fechamento de caixa acima da tolerância) e `finance:approve_cash_batch`
   (lote), todas `record_scope = all` por empresa (ADR 0056) — mais segregação
   de funções: o usuário com a permissão só pode decidir um pedido que **não**
   tenha solicitado (gatilho no banco bloqueia `requested_by = decided_by`,
   independente de quantas permissões o usuário acumule). A decisão é
   append-only.
5. A baixa é repetida com `approval_id`; o servidor valida que o pedido está
   aprovado, que o valor é idêntico, que a parcela é a mesma e que o pedido
   ainda não foi consumido. `UNIQUE (tenant_id, approval_id)` em `payment`
   impede reaproveitamento; um pedido vale uma baixa.

**Idempotência do 409.** O primeiro `POST /payments` acima do teto **não grava
payment e não consome a chave da baixa**: a `Idempotency-Key` enviada é gravada
em `approval.idempotency_key`. Repetir o mesmo pedido com a mesma chave devolve
o mesmo `409` com o mesmo `approval_id`, sem criar outro pedido. A baixa
efetiva, depois da aprovação, usa uma **nova** `Idempotency-Key` (a chave da
baixa é própria) e o `approval_id`; por isso não há
`IDEMPOTENCY_CONFLICT` entre o pedido e a baixa.

Invariantes:

- Aprovação não move dinheiro nem altera título; só autoriza a baixa.
- Abaixo ou igual ao teto, o operador paga direto (D2: "acima" é estrito).
- Sem teto vigente, toda baixa a pagar exige aprovação (fail-closed), e a tela
  de configuração mostra o valor em vigor.
- O teto é lido no momento do pedido e congelado no `approval`; mudar o teto
  depois não reabre pedidos já decididos.
- Rejeição é terminal para aquele pedido; o operador pode criar **novo** pedido
  com nova chave, e o anterior permanece `rejected` no histórico.
- A trilha é `approval` + `approval_decision` + `audit.log`
  (`action = finance.payment.approval_decided`), sem texto livre no evento.

A mesma máquina serve ao fechamento de caixa acima da tolerância
(`kind = cash_close`, `subject_type = cash_session`) e ao lote acima do limite
(`kind = cash_batch`, `subject_type = cash_batch`; limite = `cash_tolerance`
com `scope = 'batch'`, L11). Nesses dois casos o pedido guarda o **snapshot com sinal** do momento: `expected_amount`,
`counted_amount` e `difference_amount` (o `amount` continua sendo
`abs(difference_amount)` para exibição). O close/import compara os três valores
exatos com o estado atual; trocar +R$ 10 por −R$ 10, ou qualquer outro número,
invalida o pedido com `APPROVAL_NOT_GRANTED`, mesmo que o valor absoluto seja
igual.

## 4. Contas a receber: origens

| Origem | Como nasce | Idempotência | Observação |
| --- | --- | --- | --- |
| Evento do funeral | Consumo de `finance.title.requested` v1 na outbox | Chave do evento (`finance.title.requested:<contract_id>`) + `(title_id, number)` | Cria título e parcelas na mesma transação, com `origin = funeral_event`; nunca lê tabela do funeral. O payload real do produtor tem `contract_id`, `company_id`, `customer_party_id`, `total_amount_cents` e `installments` (sem `service_order_id`). |
| Plano funerário | Cadastro de `finance.plan_contract` (venda única ou assinatura) | `idempotency_key` do cadastro; ciclos por `(plan_contract_id, competence)` | Preço e composição vêm do `catalog.package` via serviço público/`ResolvePackageOffer` (ADR 0053); o contrato guarda snapshot. |
| Manual | `POST /v1/finance/titles` | Cabeçalho `Idempotency-Key` (passa a ser exigido; mudança de contrato) | `origin = manual`; valor, vencimento e parcelas validados no servidor. |

O consumidor do evento do funeral passa a ser obrigatório nesta fatia: hoje o
evento é publicado, mas a criação automática do título ainda não é um caminho
completo. O consumo deve ser idempotente por evento, criar as parcelas com a
mesma distribuição de centavos do contrato e falhar fechado se a soma não bater
com `total_amount_cents`.

A criação manual também passa a ser transacional com as parcelas: o corpo ganha
`installments`; sem ele, o título nasce com **uma** parcela à vista na data de
vencimento. Título sem parcela, parcela com número repetido ou soma diferente de
`amount` é `400 VALIDATION_ERROR`.

## 5. Plano funerário

`finance.plan_contract` é o contrato de cobrança, não o contrato funerário de
atendimento (que continua em `funeral.contract`). Essa separação evita misturar
um plano de longo prazo, sem falecido, com a jornada operacional do funeral.

- **Modalidade `single`:** preço fechado do pacote (ADR 0053) gera **um** título
  com `installments_count` parcelas; à vista = 1 parcela. `amount` é o preço
  resolvido e congelado no cadastro; mudança posterior de preço no catálogo não
  altera contrato vigente. Datas das parcelas: a primeira em `start_date` (ou
  data informada) e as seguintes mensais, no mesmo dia.
- **Modalidade `subscription`:** gera um ciclo por competência mensal enquanto
  `status = active` e `end_date` não tiver passado. A mensalidade é o snapshot de
  `amount`. **Decidido (Ronaldo, 05/12/2026 — L5):** `billing_day` é fixo por
  contrato (definido no cadastro, imutável depois; `CHECK (billing_day BETWEEN 1
  AND 28)` já no modelo); reajuste de preço só por novo contrato (sem reajuste
  automático nesta fatia); suspensão é sempre manual (`POST
  /v1/finance/plan-contracts/{id}/suspend`), nunca automática por inadimplência;
  cancelamento (`POST /v1/finance/plan-contracts/{id}/cancel`) **não estorna**
  os títulos/ciclos já gerados — eles permanecem em aberto ou pagos como
  lançados, só impede gerar ciclo futuro.
- **Geração de ciclo:** `POST /v1/finance/plan-contracts/{id}/cycles` gera a
  competência corrente (ou a próxima pendente) de forma idempotente, criando
  `plan_cycle` e título na mesma transação. Um job/outbox pode chamar o mesmo
  caminho quando L6 for decidido; a fatia não presume agendador automático.
- **Ciclo de vida:** `active → suspended` e `active → cancelled` por ação
  manual; `suspended → active` (reativação) e `suspended → cancelled` também
  manuais; `active/suspended → ended` quando `end_date` passa. `suspended` e
  `cancelled` bloqueiam `POST .../cycles` (`409 PLAN_CONTRACT_NOT_ACTIVE`);
  `cancelled` é terminal. Nenhuma dessas transições reabre ou estorna ciclo já
  gerado (consistente com L10: estorno fica fora desta fatia).

O cadastro é uma operação de escrita com `Idempotency-Key`; repetir com o mesmo
corpo devolve o mesmo contrato, com corpo diferente responde
`409 IDEMPOTENCY_CONFLICT`. A resolução do pacote é feita pelo serviço público
do catálogo, sem `JOIN` entre schemas (AGENTS.md §4).

## 6. Caixa: tolerância, pontos e lote de conferência

### 6.1 Tolerância (emenda ao ADR 0047)

O ADR 0047 deixou "política de tolerância" para outra fatia. Esta é a fatia.

- `finance.cash_tolerance` com `scope = 'session'` define o limite vigente por
  tenant; sem linha vigente, tolerância = 0.
- **Vigência futura (#276, aditivo, ainda sem Go):** `docs/adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md`
  estende esta regra com granularidade por empresa e por ponto de caixa
  (precedência ponto → empresa → tenant → zero), sem alterar o §6.1 aqui
  descrito — o limite "por tenant" continua a base/fallback quando não há
  linha mais específica. Ver também `docs/adr/0068-...md` D5.1 para a
  segregação de quem decide uma aprovação de `cash_close` sincronizada pelo
  relay (identidade de quem fechou, distinta de quem solicita o pedido
  depois do sync). **Ressalva acrescentada nesta revisão: enquanto essa
  identidade (`closed_by`) não tiver procedência comprovada (sem a
  proteção de imutabilidade e sem a prova do relay descritas no ADR
  0068 D5.1), a aprovação de `cash_close` sincronizada offline fica
  suspensa por decisão do Líder — bloqueada por autoria indeterminada,
  nunca liberada por um UUID sem prova.** A fatia #276 decide apenas
  pedidos de sessão/lote online, onde quem solicita e quem realiza o
  fechamento já são o mesmo ator autenticado da chamada, sem depender de
  `closed_by`. Essa suspensão é temporária: o caminho offline volta a
  decidir normalmente quando a fatia de proteção/relay (fora de #276)
  existir.
- `|difference_amount| <= tolerância`: o fechamento conclui como hoje, registra
  a diferença e **não** gera ajuste financeiro.
- `|difference_amount| > tolerância`, **online**: `POST .../close` responde
  `409 CASH_TOLERANCE_EXCEEDED` com `approval_id`; a sessão permanece `open` com
  `requires_approval = true`, guarda as contagens e a justificativa. Aprovado o
  pedido, o cliente repete o close com `approval_id` e recebe `200` com a sessão
  fechada. Rejeitado, a sessão continua `open` e o operador corrige a contagem.
  Se a contagem mudar depois do pedido, o close revalida
  `expected`/`counted`/`difference` (todos com sinal) contra o snapshot do
  `approval` e responde `409 APPROVAL_NOT_GRANTED`; é preciso novo pedido, nunca
  fechar com número diferente do aprovado. Como na baixa, a chave do close que
  retorna 409 é usada para o pedido de aprovação e o close definitivo usa uma
  chave nova com `approval_id`.
- **Contrato:** esse fluxo muda o contrato v1 de sessões (que hoje responde 200
  e fecha direto). Passa a ser **v2** do contrato de caixa, com `approval_id` no
  corpo do close e o novo 409; não é extensão aditiva.
- **Offline:** o relay fecha localmente e sincroniza a sessão `closed` com
  `requires_approval = true`; o servidor aceita esse estado de origem relay e a
  sessão fica **fora do lote** até a aprovação. O pedido `cash_close` pode ser
  criado pelo financeiro depois do sync. Online e offline divergem de propósito:
  online preserva a sessão aberta; offline preserva a operação da loja.
- **Correção de contagem:** `finance.cash_session_count` é versionada; corrigir
  é inserir nova linha e marcar a anterior como `superseded_at` (grant de UPDATE
  só nessa coluna). `cash_session.counted_amount` é a soma das linhas ativas de
  `method = 'cash'` (o esperado da sessão é só dinheiro); as linhas dos demais
  métodos alimentam a conferência do lote. O CHECK `difference = counted -
  expected` vale no fechamento. **Correção só é permitida enquanto a sessão não
  está em nenhum lote ativo** (`cash_batch_item.released_at IS NULL`), seja
  `draft`, `pending_approval`, `closed` ou `imported`. Enquanto estiver, o
  pedido responde `409 CASH_SESSION_IN_BATCH`; para corrigir, o lote precisa ser
  cancelado (o que libera os itens) ou rejeitado e depois cancelado. Sessão de
  lote importado é imutável.
- A diferença nunca vira receita, despesa, título ou ajuste de banco; é
  divergência de custódia, com log estruturado e contador Prometheus sem
  rótulos (padrão do ADR 0047).

#### Emenda de 12/12/2026 — fechamento de caixa aprovado (pK2PIlMh)

A decisão de §6.1 fica confirmada: a aprovação de um `cash_close` **não**
aplica a transição de uma sessão online aberta. Quem abriu conclui o
fechamento no Caixa com o pedido aprovado; o servidor revalida o snapshot e
fecha em 200. O lote (`cash_batch`) continua sendo a exceção já prevista em
§6.2: a decisão aplica a transição do lote no mesmo commit.

A tela do Caixa passa a ser parte do contrato de operação:

- a sessão aberta com `requires_approval=true` e `approval_id` mostra o pedido
  vinculado e o desfecho (`pending`/`approved`/`rejected`), lido em
  `GET /v1/finance/approvals/{id}`;
- aprovado, o Caixa oferece **Concluir fechamento** com o valor contado do
  pedido, sem pedir uma nova contagem; o close usa `approval_id` e chave nova;
- pendente, o Caixa não oferece novo fechamento nem movimento, porque qualquer
  mudança invalida o snapshot;
- rejeitado, o Caixa explica o motivo e libera a correção da contagem;
- repetir o close com a mesma contagem e chave nova reusa o pedido existente
  (não cria outro); só uma contagem diferente gera pedido novo.

O guia de Aprovações v4 afirmava que a aprovação de fechamento de caixa aplica
a transição; a frase foi corrigida (v5). A regra do lote em §6.2 não muda.

#### Emenda de 12/12/2026 — pré-condição do esperado no fechamento (78nd6DmA)

O fechamento **sem** `approval_id` recalculava o esperado na transação e fechava
com o contado informado: se o caixa mudasse entre a conferência na tela e o
POST, o operador confirmava uma diferença e o servidor gravava outra (o recibo
só aparece depois). O caminho com aprovação já revalidava o snapshot; o caminho
direto não tinha proteção.

Decisão: o corpo do close aceita `expected_amount_cents` **opcional**. Quando
vem e diverge do esperado calculado na transação, o servidor responde
`409 CASH_EXPECTED_CHANGED` com `status`, `expected_amount_cents`,
`counted_amount_cents` e `difference_amount_cents` do estado real, **sem**
qualquer efeito colateral: sessão continua `open`, sem contagem gravada, sem
pedido criado ou reusado e sem evento publicado. A comparação acontece antes da
tolerância e da criação do pedido.

Por que opcional: o relay fecha offline com o esperado da própria réplica e
sincroniza a sessão já `closed` (§11). Exigir o campo quebraria o caminho
offline e o cliente antigo; sem o campo o comportamento é exatamente o anterior.
Com `approval_id` a semântica não muda — o snapshot aprovado é que governa
(`APPROVAL_NOT_GRANTED`). O campo, quando informado, entra no fingerprint da
`Idempotency-Key`; a repetição com o mesmo corpo continua devolvendo o mesmo
fechamento. O web passa a enviar o campo depois (fatia do Frontend); nenhuma
migração é necessária. Contrato: `docs/contracts/finance-cash-sessions-v2.md`.

### 6.2 Pontos de caixa e lote (CAIXA-02)

Regra baseada na pesquisa de conferência de caixa (Vixen/PWI, "Conferência de
caixa"; Alterdata/Bimer, "Conferência Cega de Caixa"), usada como referência de
processo — não como fonte normativa nem fiscal.

- **Ponto de caixa** (`finance.cash_point`) pertence a um CNPJ e tem código
  único por empresa. Exemplos: `financeiro`, `recepcao`, `loja-01`.
- Cada operador mantém **uma** sessão aberta por tenant (regra do ADR 0047
  preservada), vinculada a um ponto. Um operador que troca de ponto fecha a
  sessão anterior; não há duas sessões abertas simultâneas para a mesma pessoa.
  "Cada ponto tem seus operadores" não é regra de acesso nesta fatia: o vínculo
  é só a sessão aberta pelo operador no ponto; restrição de operador por ponto
  fica para decisão futura, fora do RBAC de aprovação fixado em L4.
- **Migração de `point_id`:** criar um ponto `legacy` por CNPJ (ou por tenant,
  quando a empresa não for determinável), backfill das sessões existentes pela
  empresa do usuário quando houver uma única, e só então tornar `point_id`
  obrigatório para sessões novas. Sessão legada sem empresa fica no ponto
  `legacy` do tenant; o ADR não inventa CNPJ.
- **Segunda conferência (tesouraria), em lote:**
  1. o financeiro cria um `cash_batch` em `draft` para o CNPJ;
  2. seleciona um conjunto de sessões **fechadas** do mesmo CNPJ; cada sessão
     entra em no máximo um lote;
  3. confere por forma de pagamento (`cash_batch_method`), com contagem cega:
     o esperado não é devolvido antes de o conferente lançar a contagem; para
     `cash`, o esperado é o da sessão (fundo + movimentos + baixas em dinheiro);
     para os demais métodos, é a soma das baixas por método;
  4. justifica cada diferença por sessão (`cash_batch_item.justification`) e por
     método quando a diferença do método não for explicada pelos itens
     (`cash_batch_method.justification`);
  5. **tenta fechar** o lote: calcula os totais; se houver `cash_tolerance`
     vigente com `scope = 'batch'` e a diferença o exceder, o lote vai para
     `pending_approval` com o snapshot `expected/counted/difference` (com sinal)
     no pedido; senão, fecha (`closed`). O limite é `cash_tolerance` com
     `scope = 'batch'` (L11, decidido — reaproveita a tabela de tolerância);
  6. com aprovação favorável, o lote passa a `closed`; com rejeição, volta a
     `draft`, limpa `approval_id`/`requires_approval` e libera os itens
     (`released_at`), mantendo o histórico para auditoria. Um novo pedido pode
     ser criado depois de ajustar a conferência. Em `draft` e `cancelled`, os
     totais do cabeçalho e de `cash_batch_method` são recalculados (ou nulos) a
     partir dos itens ativos;
  7. importa (`imported`) para o financeiro. A sessão de destino precisa estar
     aberta, ser do mesmo tenant e da mesma empresa do lote, e não pode ser uma
     das sessões conferidas; a validação é por trigger no import.
- **O lote é documento de conferência e custódia, não receita.** Ele não cria
  título, não cria pagamento, não emite documento fiscal e não altera a baixa
  original. Na importação, cria **um** `cash_movement` `in` na sessão de destino
  (tesouraria) com o total de **dinheiro físico** conferido; se esse total for
  zero (lote só com PIX/cartão/transferência/boleto), **não cria movimento** —
  o CHECK `cash_movement.amount > 0` é preservado. As formas eletrônicas são
  apenas conferidas, porque a baixa já está no título e a entrada bancária é
  conciliação (fora do escopo).
- Importação é idempotente pela chave do lote e pelo status: repetir devolve o
  mesmo movimento, nunca duplica. Lote importado não aceita novo item.
- **Contagens:** o `counted_amount` da sessão é só dinheiro (`method = 'cash'`);
  o item do lote soma todas as formas. É esperado, não divergência. A
  justificativa é por item e, quando a diferença do método não for explicada
  pelos itens, também por método.
- **Estados:** `draft → pending_approval → closed → imported`;
  `pending_approval → draft` em rejeição; `draft`, `pending_approval` e
  `closed` podem ir para `cancelled`; `imported` é final. Cancelar ou rejeitar
  marca `released_at` nos itens ativos e libera as sessões para outro lote. Cada
  transição valida `version` e status.

## 7. Fluxo de caixa projetado

- **Horizonte:** `finance.cash_flow_setting.horizon_days` por CNPJ, padrão 90,
  entre 1 e 365. O endpoint aceita `horizon_days` explícito dentro do limite;
  sem configuração e sem parâmetro, 90. Sem linha do CNPJ, usa o padrão (não
  herda de outro CNPJ).
- **Composição (D8):**
  1. saldo inicial de **caixa**: sessões abertas (fundo + movimentos + baixas em
     dinheiro); **mais** saldo de contas bancárias (L8, decidido): soma de
     `bank_account.opening_balance` de todas as contas da empresa com
     `opening_balance_at` na data inicial do horizonte ou antes; conta sem
     `opening_balance_at` entra com 0. `bank_balance_available` passa a ser
     sempre `true` nesta fatia (sem OFX/ledger, o saldo não se move por
     conciliação — fora do escopo).
  2. títulos em aberto a receber (entrada) e a pagar (saída), pela data de
     vencimento e saldo de principal; vencidos entram no primeiro dia do
     horizonte, sem "esticar" para o futuro;
  3. ciclos de assinatura **`pending`** com vencimento dentro do horizonte.
     Ciclo `billed` **não** entra: ele já tem `title_id` e é representado pelo
     título do item 2, evitando dupla contagem;
  4. nada de valor estimado por média histórica: só o que está registrado.
- **Saída:** projeção calculada sob demanda, nunca persistida (evita número
  velho): saldo inicial, `bank_balance_available`, lista de lançamentos
  (`date`, `direction`, `amount`, `source`, `reference_id`), saldo acumulado por
  dia e saldo final. Valores em centavos no contrato, datas civis, tenant e CNPJ
  do principal.
- **Desempenho:** consultas por `(tenant_id, company_id, due_date, status)` com
  índice parcial em `installment`/`title` para `status IN ('open',
  'partially_paid')`; a fatia entrega benchmark de 90 dias com orçamento de
  latência no PR (AGENTS.md §5).
- **Limite explícito:** sem ledger e sem OFX, a projeção não é extrato bancário
  nem fluxo contábil; é caixa projetado de títulos e assinaturas. A UI diz isso.

## 8. Endpoints

Todos exigem `Authorization: Bearer`, tenant/empresa do principal, RLS e
permissão efetiva. Escrita que move dinheiro exige `Idempotency-Key`; edição de
agregado exige `expected_version`. Permissões de aprovação e lote são as
decididas em L4: `finance:approve_payment`, `finance:approve_cash` e
`finance:approve_cash_batch`.

| Método e caminho | Permissão | Idempotência / concorrência | Papel |
| --- | --- | --- | --- |
| `POST /v1/finance/titles` | `finance:write` | `Idempotency-Key` (novo requisito) | Manual; parcelas transacionais; `company_id` do contexto |
| `GET /v1/finance/titles`, `GET /{id}` | `finance:read` | — | Lista/detalhe com saldo de principal |
| `GET /v1/finance/titles/{id}/settlements` | `finance:read` | — | Histórico de baixas + composição (novo); tenant-wide como a listagem de títulos; shape sem campos do payment |
| `POST /v1/finance/payments` | `finance:write` | `Idempotency-Key`; lock da parcela | Baixa total/parcial; calcula encargos; exige `approval_id` acima do teto |
| `POST /v1/finance/approvals` | `finance:write` | `Idempotency-Key` | Cria pedido (`payment_release`/`cash_close`/`cash_batch`) |
| `POST /v1/finance/approvals/{id}/decision` | `finance:approve_payment` / `finance:approve_cash` / `finance:approve_cash_batch` (pelo `kind` do pedido) | decisão única; sem replay | Aprova/rejeita, com segregação |
| `GET /v1/finance/approvals` | `finance:read` | — | Fila por status/kind; expõe `requested_by` |
| `GET /v1/finance/approvals/{id}` | `finance:read` | — | Um pedido pelo id, mesma visibilidade da fila; o Caixa lê o desfecho do fechamento vinculado |
| `GET /v1/finance/payment-thresholds` | `finance:read` | — | Tetos vigentes na data civil; empresa antes de tenant (a primeira é a efetiva) |
| `POST /v1/finance/plan-contracts` | `finance:write` | `Idempotency-Key` | Cadastro do plano (single/subscription) |
| `POST /v1/finance/plan-contracts/{id}/cycles` | `finance:write` | `Idempotency-Key` + unique competência | Gera ciclo/título idempotente (manual ou job) |
| `GET /v1/finance/plan-contracts`, `GET /{id}` | `finance:read` | — | Lista/detalhe com ciclos e títulos |
| `POST /v1/finance/cash-points`, `GET` | `finance:write` / `finance:read` | `version` na edição | Pontos por CNPJ |
| `POST /v1/finance/cash-sessions` | `finance:write` | `Idempotency-Key` | Abre sessão no ponto; uma aberta por usuário |
| `POST /v1/finance/cash-sessions/{id}/close` | `finance:write` | chave de fechamento; `approval_id` quando acima da tolerância | **v2**: 200 fecha; 409 `CASH_TOLERANCE_EXCEEDED` mantém aberta |
| `POST /v1/finance/cash-batches` | `finance:write` | `Idempotency-Key` | Cria lote `draft` com sessões fechadas |
| `POST /v1/finance/cash-batches/{id}/count` | idem | `expected_version` | Contagem cega por método |
| `POST /v1/finance/cash-batches/{id}/close` | idem | `expected_version` | Fecha ou vai para `pending_approval` (limite `cash_tolerance scope=batch`, L4/L11 decididos) |
| `POST /v1/finance/cash-batches/{id}/import` | idem | chave do lote + status | Importa; movimento só se dinheiro > 0 |
| `GET /v1/finance/cash-batches`, `GET /{id}` | `finance:read` | — | Lote, itens e totais; sem `expected` antes da contagem |
| `GET /v1/finance/cash-flow` | `finance:read` | — | Projeção; `company_id` e `horizon_days` |

**Leitura de tetos e de baixas (06/12/2026):** as duas rotas GET usam
`finance:read`, como o resto da leitura financeira; a configuração continua
exigindo `finance:configure_approval_threshold`. A listagem de tetos devolve os
tetos vigentes da empresa na data civil, incluindo o teto do tenant
(`company_id` nulo) como fallback, e ordena a linha da empresa antes da linha do
tenant — a primeira é a efetiva. A leitura de baixas é **tenant-wide**, como a
listagem de títulos: não filtra `company_id`, decisão mantida nesta fatia. A
paginação é por `limit`/`offset`, sem `next`/`total`/`has_more`, e `limit`
acima de 1000 normaliza para o default 100: o contrato de página fica
**pendente**, registrado e não implementado aqui.

**Campos do payment no histórico de baixas (FIN-SETTLE-FIELDS, 06/12/2026):**
cada item de `GET /v1/finance/titles/{id}/settlements` ganhou `method`,
`reference`, `bank_account_id` e `cash_session_id`, lidos do `payment` da
baixa (coluna `session_id` da tabela; o campo JSON mantém o nome
`cash_session_id` do contrato). São nulos quando o payment não os tiver
(`reference` vazio, ou `bank_account_id`/`cash_session_id` ausentes porque a
baixa foi em dinheiro sem sessão, ou eletrônica sem conta). Mudança aditiva:
nenhum campo existente foi removido ou renomeado; sem migration nova e sem
mudança de permissão (`finance:read` continua cobrindo a rota).

**Contagem cega:** enquanto não houver contagem registrada para a sessão/método,
as respostas de sessão e de lote **omitem** `expected_amount_cents`,
`difference_amount_cents` e o mapa de esperado; devolvem apenas o identificador
e o status `counting`. Depois do lançamento, o esperado aparece e a diferença é
calculada no servidor.

Erros novos, no envelope existente `{code, message, details, traceId}`:
`APPROVAL_REQUIRED` (409), `APPROVAL_NOT_GRANTED` (409),
`APPROVAL_ALREADY_USED` (409), `APPROVAL_ALREADY_DECIDED` (409),
`SELF_APPROVAL_NOT_ALLOWED` (403), `CASH_TOLERANCE_EXCEEDED` (409),
`CASH_BATCH_INVALID_STATE` (409), `CASH_BATCH_SESSION_INELIGIBLE` (409),
`CASH_SESSION_IN_BATCH` (409),
`PLAN_CYCLE_ALREADY_BILLED` (409), `CASH_FLOW_UNAVAILABLE` (503). Nenhuma mensagem inclui PII; justificativa e nota
nunca vão para log de aplicação nem para evento.

**Mudanças de contrato a registrar antes da implementação:** `POST /titles`
passa a exigir `Idempotency-Key`; `paid_cents`/`balance_cents` passam a
significar principal, com `balance_cents = amount_cents - principal_paid_cents -
principal_written_off_cents`, e ganham `principal_paid_cents`,
`principal_written_off_cents`, `charges_paid_cents` e `total_paid_cents`; o
close de caixa vira v2 com `approval_id` e o 409 de tolerância; a listagem de
sessão/lote ganha o modo cego. Todas entram na revisão dos contratos na primeira
fatia, não neste ADR.

## 9. Eventos versionados

Todos usam a outbox na mesma transação do agregado, payload sem PII (UUIDs,
enums, inteiros em centavos e datas) e chave de idempotência estável. O contrato
`docs/contracts/outbox-event-v1.md` é estendido na fatia de implementação.

| Evento | Versão | Produtor | Chave | Payload mínimo | Consumo |
| --- | --- | --- | --- | --- | --- |
| `finance.title.requested` | v1 | funeral (já existe) | `finance.title.requested:<contract_id>` | `contract_id`, `company_id`, `customer_party_id`, `total_amount_cents`, `installments` | Financeiro cria título/parcelas com `origin = funeral_event` |
| `finance.payment.settled` | v1 | finance | `finance.payment.settled:<payment_id>` | `payment_id`, `installment_id`, `title_id`, `direction`, `amount_cents`, `principal_cents`, `penalty_cents`, `interest_cents`, `discount_cents`, `method`, `paid_at`, `cash_session_id`, `approval_id` | Relatórios/observabilidade; nunca recria a baixa |
| `finance.approval.decided` | v1 | finance | `finance.approval.decided:<approval_id>` | `approval_id`, `kind`, `subject_id`, `decision`, `amount_cents`, `decided_at` | Notificações e trilha; sem justificativa |
| `finance.cash_session.closed` | v1 | finance | `finance.cash_session.closed:<session_id>` | `session_id`, `point_id`, `expected_cents`, `counted_cents`, `difference_cents`, `requires_approval` | Tesouraria/monitoramento |
| `finance.cash_batch.imported` | v1 | finance | `finance.cash_batch.imported:<batch_id>` | `batch_id`, `company_id`, `sessions`, `cash_cents`, `imported_at` | Tesouraria; não cria receita |
| `finance.plan_cycle.billed` | v1 | finance | `finance.plan_cycle.billed:<cycle_id>` | `plan_contract_id`, `cycle_id`, `title_id`, `competence`, `amount_cents` | Cobrança/relatórios |

Regras: campo novo é opcional na mesma versão; remoção ou mudança de semântica
exige v2. O evento nunca substitui a transação que gravou o estado.

## 10. Idempotência, concorrência e isolamento

- **Chaves únicas:** baixa (`payment.idempotency_key`), abertura/fechamento de
  caixa (já existentes), aprovação (`approval.idempotency_key`), contrato de
  plano, ciclo por competência, importação de lote e criação manual de título.
  Repetir a mesma chave com o mesmo corpo devolve o mesmo resultado; corpo
  diferente → `409 IDEMPOTENCY_CONFLICT`.
- **409 de aprovação:** a chave do pedido fica em `approval`, não em `payment`;
  repetir o pedido devolve o mesmo `approval_id`, e a baixa posterior usa chave
  nova (§3).
- **Uma decisão por aprovação** e **uma baixa por aprovação** são garantidas por
  índice único, não por `SELECT` prévio.
- **Baixa:** `SELECT ... FOR UPDATE` na parcela antes de calcular saldo e
  encargos; INSERT de `payment` com `principal_amount` e `settlement` na mesma
  transação; atualização de `installment.status` e `title.status`; `version`
  incrementada. O gatilho de saldo soma `principal_amount`.
- **Fechamento de caixa:** lock da sessão; contagem e diferença calculadas no
  servidor; fechamento repetido devolve o mesmo resultado.
- **Lote:** transições protegidas por `version` e status; duas importações
  concorrentes → exatamente uma vence, a outra recebe
  `CASH_BATCH_INVALID_STATE`.
- **Isolamento:** toda query filtra `tenant_id`; as tabelas operacionais com
  CNPJ (ponto e lote) exigem `app.company_id`, e configuração com `company_id`
  nulo vale para o tenant. Título/parcela de outro tenant → `404
  FINANCE_REFERENCE_NOT_FOUND`. Nenhum `JOIN` entre schemas: Party e Catalog
  são acessados por serviço público; Identity idem.
- **Auditoria:** reclassificação de centro de custo continua como no ADR 0054;
  aprovação, decisão, fechamento com diferença e importação gravam
  `audit.log` append-only com IDs e códigos, sem PII.
- **Grants:** a fatia de dados inclui migration forward-only (padrão da 0040)
  para `UPDATE` de `installment.status/version/updated_at`,
  `title.status/version/updated_at`, `cash_session.requires_approval/
  approval_id/counted_amount/expected_amount/difference_amount/closed_at/
  closed_by/close_note/status/version/updated_at`,
  `cash_batch.status/approval_id/requires_approval/counted_amount/
  expected_amount/difference_amount/close_note/closed_by/closed_at/imported_at/
  version/updated_at`, `cash_batch_item.released_at`,
  `cash_batch_method.counted_amount/difference_amount/justification/version/
  updated_at` (só em `draft`) e `cash_session_count.superseded_at/
  superseded_by`; sem isso a implementação para no primeiro UPDATE. As demais
  tabelas são `SELECT, INSERT` apenas.

## 11. Offline e relay

A operação da loja não para (AGENTS.md §2.4):

- **Funciona offline no relay:** abrir/fechar sessão de caixa, registrar baixa
  em dinheiro vinculada à sessão e sangria/suprimento. Cada operação carrega a
  chave `relay:<node_id>:<seq>` (sequência monotônica do log do ADR 0023), usada
  como `idempotency_key` do `payment`/`cash_movement` ao subir; repetir o sync
  não duplica. O ID local da sessão é mapeado para o ID do servidor no log de
  sync antes de a baixa ser aceita.
- **Fechamento offline acima da tolerância:** a sessão fecha localmente e sobe
  `closed` com `requires_approval = true`; o servidor aceita esse estado de
  origem relay e mantém a sessão fora do lote até a aprovação. O pedido
  `cash_close` pode ser aberto pelo financeiro depois do sync.
- **Exige conexão:** aprovação de pagamento, segunda conferência em lote,
  importação de lote, cadastro de plano e projeção de fluxo. A UI mostra
  "indisponível offline" nesses pontos, sem simular sucesso.
- **Conflito:** dados mestres são autoritativos no servidor; baixa de caixa
  reaplicada por idempotência. Divergência de saldo/contagem gera conflito
  registrado para revisão (ADR 0028), nunca "last write wins" em dinheiro.
- **Sem PII:** o log de sync carrega IDs, valores, datas e métodos; nunca nome,
  documento ou contato.

## 12. Client web

O frontend faz parte desta fatia. A referência é o client web
`web/staging/app` (Preact + shadcn local + Tailwind v4, ADR 0050/0052), não o
cliente Rust/offline e não o control plane. Cada superfície nova entra em
`web/staging/app/src/screens.js` com `screenId` e `helpId` (ADR 0057) e no
manifesto `docs/design/help-coverage.json`; sem isso o gate de ajuda cobra na
fatia HELP seguinte.

### 12.1 Superfícies

| Superfície | Onde entra | Conteúdo mínimo |
| --- | --- | --- |
| Contas a receber | aba `contas-a-receber` do módulo Financeiro (hoje `coming_soon`) | Lista com filtros (status, vencimento, cliente, origem), detalhe com parcelas, saldo, histórico de baixas e composição de encargos; criar/editar título; parcelar; baixar total/parcial. |
| Contas a pagar | aba `contas-a-pagar` (hoje `coming_soon`) | Mesma estrutura, com fila de aprovação, indicador "aguardando aprovação" e ação de aprovar/rejeitar para quem tem permissão. |
| Caixa | aba `caixa` existente | Pontos de caixa, sessão por ponto, contagem por forma de pagamento, fechamento com tolerância, lote de conferência (rascunho, contagem cega, diferenças, fechar, importar). |
| Fluxo projetado | nova aba `fluxo-projetado` | Saldo inicial (caixa + contas bancárias, L8), lançamentos por dia, saldo acumulado, filtro de horizonte (padrão 90), aviso de que é projeção de títulos registrados, sem OFX/ledger. |
| Plano funerário | nova aba `planos` (ou subseção de Catálogo/Financeiro, a definir pelo Designer) | Cadastro com modalidade `venda única`/`assinatura`, seleção de pacote do catálogo, prévia das parcelas/ciclos, lista de contratos e status. |

`screenId` propostos, a **congelar antes de FE-FIN** (não bloqueiam este ADR):
`erp.finance.receivables`, `erp.finance.payables`, `erp.finance.payment`,
`erp.finance.approvals`, `erp.finance.cash.points`, `erp.finance.cash.batch`,
`erp.finance.cashflow`, `erp.finance.plans`, `erp.finance.plan.create`.

### 12.2 Estados obrigatórios por tela

Toda superfície implementa, de forma explícita e testável:

1. **Carregando:** esqueleto com `aria-busy="true"`; nunca tabela vazia fingindo
   carregamento; nenhuma query sem `tenant_id` + `user_id` na `queryKey`.
2. **Vazio:** distingue "não há títulos" de "filtro sem resultado", com ação
   primária quando fizer sentido.
3. **Erro 401:** sessão expirada → fluxo de reautenticação existente; não
   mantém dado do tenant anterior.
4. **Erro 403:** estado "sem permissão" sem renderizar dado parcial; explica
   qual permissão falta em linguagem de negócio; cobre também
   `SELF_APPROVAL_NOT_ALLOWED`.
5. **Erro 409 de versão:** preserva o formulário, mostra que o registro mudou,
   oferece recarregar e reaplicar; nunca sobrescreve em silêncio.
6. **Erros 409 específicos:** `APPROVAL_REQUIRED` (abre o pedido pendente),
   `APPROVAL_NOT_GRANTED`, `APPROVAL_ALREADY_USED`,
   `CASH_TOLERANCE_EXCEEDED` (mostra justificativa e aprovação pendente),
   `CASH_BATCH_INVALID_STATE`, `CASH_BATCH_SESSION_INELIGIBLE`,
   `PLAN_CYCLE_ALREADY_BILLED` e conflito de chave. Cada um com próximo passo
   próprio; nunca um "409 genérico".
7. **Erro 503/offline:** banner "indisponível offline" nas ações que exigem
   conexão; mantém leitura em cache quando houver.
8. **Sucesso:** confirmação não bloqueante (`aria-live="polite"`), linha/estado
   atualizado sem recarregar a página inteira.

Matriz de estados é entregável do Designer antes da implementação; a UI não
"inventa" estado de erro genérico.

### 12.3 Ações

Criar/editar título; parcelar; baixar total/parcial; visualizar juros, multa e
desconto calculados (somente leitura, sem edição manual — L9); solicitar
aprovação; aprovar/rejeitar; abrir/fechar caixa; contar por forma; enviar,
conferir e importar lote; cadastrar plano e acompanhar ciclos. Cada ação
destrutiva ou financeira pede confirmação com o valor e o efeito antes de
executar; nenhum botão fica habilitado sem a permissão efetiva.

### 12.4 Acessibilidade, foco e i18n

- Teclado completo, foco visível, ordem lógica; modal com `role="dialog"`,
  `aria-modal`, foco inicial no primeiro campo e retorno ao gatilho ao fechar.
- Tabelas com `<caption>`, cabeçalhos `scope`, `aria-sort` e status com texto +
  ícone (nunca só cor).
- Formulários com `label`, `aria-invalid`, `aria-describedby` para erro;
  valores monetários com máscara e `inputmode="numeric"`; leitor de tela recebe
  o valor por extenso no resumo.
- Sem `Tooltip` (ADR 0052); controle só-ícone tem `aria-label`; ícones são
  decorativos quando há texto.
- `prefers-reduced-motion` respeitado; contraste conforme tokens da marca.
- **i18n nos 3 locales** (`pt-BR`, `pt-PT`, `es-419`): nenhuma string hardcoded,
  chaves em `finance.<locale>.json` carregadas por locale, fallback `pt-BR`,
  moeda/data via `Intl` no locale ativo, erros de backend traduzidos por código
  (nunca mensagem crua), teste que falha com chave ausente.
- Ajuda contextual: `screenId`/`helpId` novos registrados; links de ajuda não
  quebram quando a tela abre em modal.

### 12.5 Bundle e build

- O gate atual de `web/staging/app/budgets.json` vale para esta fatia: fluxo
  `financeiro` ≤ **90 KB gzip de JS** e CSS compartilhado ≤ **11 KB gzip**. O
  build falha acima do teto; não é relatório.
- As cinco superfícies entram no fluxo existente; se o teto estourar, a saída é
  chunk `import()` medido com `includeDynamic`, não aumento silencioso de
  orçamento. Qualquer revisão de teto exige medição publicada e revisão do ADR
  0052, com evidência.
- `check-ui-imports` verde (`react`/`react-dom` reais, `cn` npm, `radix-ui`
  barrel e Base UI proibidos); sem violação de CSP (`style-src 'self'`, hash do
  `Select` já previsto); `queryKey` com tenant+user e `cancelQueries()` +
  `clear()` na troca de empresa.

### 12.6 Fatias de frontend e papéis

As fatias de UI são separadas das de backend e só entram em `main` com o
contrato HTTP congelado (mock apenas para desenvolvimento local):

| Fatia FE | Escopo | Depende de | Critério de UI |
| --- | --- | --- | --- |
| FE-FIN-03A | Abas AR/AP, lista, detalhe, formulário, parcelamento, baixa total/parcial com composição | FIN-03A (baixa/encargos) | UI-01..UI-06, UI-08..UI-12 |
| FE-FIN-03B | Fila de aprovação e estados de segregação | FIN-03B (aprovação); permissões `finance:approve_*` (L4, decidido) | UI-03, UI-05, UI-11 |
| FE-FIN-03C | Caixa por ponto, fechamento com tolerância | FIN-03C/CAIXA-01 | UI-01..UI-04, UI-06, UI-08..UI-12 |
| FE-FIN-03D | Lote de conferência (contagem cega, diferenças, importar) | CAIXA-02; permissão `finance:approve_cash_batch` (L4, decidido) | UI-01..UI-04, UI-07..UI-12 |
| FE-FIN-03E | Fluxo projetado | FIN-03E | UI-01..UI-04, UI-08..UI-12 |
| FE-FIN-03F | Plano funerário (modalidade, ciclos) | FIN-03D (plano) | UI-01..UI-06, UI-08..UI-12 |

Papéis: **Designer de Produto** entrega fluxo, wireframes, matriz de estados,
especificação de acessibilidade e textos nos 3 locales; **Engenheiro Frontend
Web** implementa, cobre testes de render/teclado/foco/ref, mede bundle e anexa
evidência; **Arquiteto** congela contrato, `screenId`/`helpId` e limites;
**QA** valida a matriz de estados e a jornada somente teclado.

## 13. Critérios de aceite

### 13.1 Backend e dados

- **AC-01** — Baixa parcial em AR: parcela de R$ 1.000,00 recebe R$ 400,00 →
  `payment.principal_amount = 400,00`, `installment.status =
  partially_paid`, saldo R$ 600,00, título `partially_paid`,
  `finance.settlement` registra `principal_paid = 400,00` e
  `principal_after = 600,00`; `GET /titles/{id}/settlements` devolve o histórico.
- **AC-02** — Segunda baixa de R$ 600,00 zera o saldo e o status vira `paid`;
  a soma de `principal_amount` nunca excede o valor da parcela (409 em
  tentativa de sobrepagamento).
- **AC-03** — Cada `payment` com método `cash` exige `cash_session_id` de
  sessão aberta do mesmo tenant; com método eletrônico, `bank_account_id`
  quando informado é do mesmo tenant; a baixa aparece na conciliação e no
  esperado do caixa conforme ADR 0047.
- **AC-04** — Exemplo do §2.4: multa 2%, juros 0,1%/dia, carência 0: parcela de
  R$ 1.000,00 paga em 11/12 gera multa R$ 20,00, juros R$ 10,00 e total
  R$ 1.030,00; baixa de R$ 500,00 aplica R$ 20,00 + R$ 10,00 + R$ 470,00 de
  principal. Nova baixa em 15/12 gera juros R$ 2,12 sobre R$ 530,00 e total
  R$ 532,12; pagando esse valor, a parcela fica `paid` com
  `principal_after = 0`.
- **AC-05** — Sem regra vigente, encargos são zero e `rule_id = null`; regra com
  `valid_to` vencido não é aplicada; trocar a regra não altera baixa já gravada;
  regra de CNPJ vence a do tenant.
- **AC-06** — Baixa usa `Idempotency-Key`: repetir o mesmo corpo devolve o mesmo
  `payment_id` sem duplicar; corpo diferente → `409 IDEMPOTENCY_CONFLICT`.
- **AC-07** — AP de R$ 5.000,00 com teto R$ 1.000,00: `POST /payments` responde
  `409 APPROVAL_REQUIRED` e cria `approval` `pending`; nenhum `payment` é
  gravado; repetir a mesma chave devolve o mesmo `approval_id`, sem segundo
  pedido.
- **AC-08** — Com `finance:approve_payment`, um usuário diferente do
  solicitante aprova e cria `approval_decision` única;
  repetir a decisão → `409 APPROVAL_ALREADY_DECIDED`; o solicitante recebe `403
  SELF_APPROVAL_NOT_ALLOWED` (garantido também por trigger).
- **AC-09** — Baixa com `approval_id` aprovado e valor idêntico é aceita; reusar
  o mesmo `approval_id` → `409 APPROVAL_ALREADY_USED`; valor diferente →
  `409 APPROVAL_NOT_GRANTED`.
- **AC-10** — AP de valor igual ou abaixo do teto paga sem aprovação; sem teto
  vigente, toda AP exige aprovação (fail-closed).
- **AC-11** — Consumir `finance.title.requested` v1 cria um título com
  `origin = funeral_event` e parcelas cuja soma é exatamente
  `total_amount_cents`; replay do mesmo evento não duplica. Fixture com 3
  parcelas de 3334 + 3333 + 3333 = 10.000 centavos.
- **AC-12** — Cadastro manual com `origin = manual` exige `Idempotency-Key`,
  cria as parcelas na mesma transação (sem `installments`, uma parcela à vista)
  e rejeita soma diferente de `amount`; título de outro tenant responde 404.
- **AC-13** — Plano `single` com 3 parcelas gera um título e três parcelas com
  preço congelado; a primeira vence em `start_date` e as seguintes mensais;
  mudar o preço no catálogo depois não altera o contrato.
- **AC-14** — `POST /plan-contracts/{id}/cycles` gera um `plan_cycle` e um
  título por competência, com vencimento em `billing_day`; repetir a mesma
  competência devolve o mesmo título (unique), sem duplicar. O job automático
  (L6) usa o mesmo caminho.
- **AC-15** — Contrato `suspended` não gera novo ciclo (`409
  PLAN_CONTRACT_NOT_ACTIVE`); `cancelled` não gera e **não estorna** títulos ou
  ciclos já gerados (ficam como lançados); reativar (`active`) permite gerar o
  próximo ciclo pendente; suspensão e cancelamento são sempre manuais.
- **AC-16** — Preço/composição do plano são resolvidos pelo serviço do catálogo;
  nenhum `JOIN` entre `finance` e `catalog` no código do módulo.
- **AC-17** — Fechamento com
  diferença ≤ tolerância conclui com 200; acima, online responde `409
  CASH_TOLERANCE_EXCEEDED` com `approval_id` e a sessão continua `open` com
  `requires_approval`; o `approval` guarda `expected/counted/difference` com
  sinal. Decisão exige `finance:approve_cash` e segregação (quem fechou não
  aprova). Após aprovação, o close com `approval_id` responde 200 e fecha; se a
  contagem mudar de +R$ 10 para −R$ 10 (ou qualquer outro valor), o close
  responde `409 APPROVAL_NOT_GRANTED` e exige novo pedido. Offline sobe
  `closed` com `requires_approval` e fica fora do lote até a aprovação. Em
  nenhum caso a diferença vira lançamento financeiro ou receita.
- **AC-18** — Fluxo projetado de 90 dias: saldo inicial de caixa + títulos AP/AR
  em aberto + ciclos `pending`; ciclos `billed` não são somados (já têm título);
  vencidos entram no primeiro dia; saldo acumulado por dia fecha com o saldo
  final, incluindo o saldo de `bank_account.opening_balance` das contas da
  empresa (`bank_balance_available = true`); horizonte fora de 1..365 → 400.
- **AC-19** — Horizonte por CNPJ: sem configuração usa 90; configuração de 30
  vale para o CNPJ e não para outro; projeção de um CNPJ não soma título de
  outro; títulos com `company_id` nulo (principal histórico sem empresa)
  aparecem no balde "sem CNPJ", nunca somados à projeção de um CNPJ específico.
- **AC-20** — Projeção é somente leitura: nenhuma tabela de projeção é gravada;
  repetir a consulta com os mesmos dados devolve o mesmo resultado.
- **AC-21** — Ponto de caixa por CNPJ com código único; sessão nova exige ponto;
  continua valendo uma sessão aberta por usuário; trocar de ponto fecha a
  anterior.
- **AC-22** — Lote só aceita sessão fechada, do mesmo tenant e da empresa do
  ponto; sessão já em outro lote **ativo** (`released_at IS NULL`) →
  `CASH_BATCH_SESSION_INELIGIBLE`; sessão aberta idem; a validação de empresa é
  trigger/FK, não só aplicação.
- **AC-23** — Conferência cega: antes da contagem, a resposta de sessão/lote não
  traz `expected_amount_cents` nem `difference_amount_cents`; depois, os totais
  por método e a diferença são calculados no servidor.
- **AC-24** — Diferença de lote sempre exige justificativa por item e, quando a
  diferença do método não for explicada pelos itens, por método; se existir
  `cash_tolerance` com `scope = 'batch'` vigente e a diferença o exceder, o
  lote vai para `pending_approval` com `expected/counted/difference`
  assinados; decisão exige `finance:approve_cash_batch` e segregação. Aprovação
  favorável fecha; rejeição volta a `draft` e libera os itens (AC-34). Trocar o
  sinal da diferença (+10 → −10) invalida o pedido com `APPROVAL_NOT_GRANTED`.
  Sem linha de tolerância vigente do escopo `batch`, o limite é 0 e qualquer
  diferença exige aprovação (fail-closed).
- **AC-25** — Importar lote cujo total de dinheiro conferido (`cash_batch_method`
  com `method = 'cash'`) é > 0 cria exatamente um `cash_movement` `in` na sessão
  de destino com esse total; lote só com PIX/cartão/transferência/boleto
  (dinheiro = 0) **não** cria movimento e não viola `amount > 0`; a sessão de
  destino precisa estar aberta, ser do mesmo tenant/empresa e não ser uma das
  sessões conferidas, senão `CASH_BATCH_INVALID_STATE`; nenhum caso cria título,
  pagamento, receita ou documento fiscal; repetir a importação não duplica.
- **AC-26** — Lote importado é imutável; novo item ou nova contagem →
  `CASH_BATCH_INVALID_STATE`; `cancelled` é aceito a partir de `draft`,
  `pending_approval` ou `closed`, nunca de `imported`, e libera as sessões.
- **AC-27** — RLS e FKs compostas: usuário do tenant A não lê nem escreve dado
  do tenant B em nenhuma tabela nova; inserir filha apontando para pai de outro
  tenant falha na FK composta; ponto e lote exigem empresa no contexto.
- **AC-28** — `git diff --check` limpo e nenhum `JOIN` entre schemas no código
  da fatia (revisão estática).
- **AC-29** — Desconto: parcela de R$ 1.000,00 paga até o vencimento com regra
  de 5% quita por R$ 950,00, com `principal_paid = 950,00`,
  `principal_written_off = 50,00` e `balance_cents = 0`; pagando R$ 900,00 não
  há desconto, a parcela fica parcial com `principal_after = 100,00`, e
  pagamento posterior não recupera o desconto.
- **AC-30** — Gatilho de saldo e contrato: baixa de R$ 1.030,00 em parcela de
  R$ 1.000,00 (R$ 1.000,00 de principal + R$ 30,00 de encargos) é aceita;
  `paid_cents = 100000`, `balance_cents = 0`, `total_paid_cents = 103000` e
  `charges_paid_cents = 3000`.
- **AC-31** — Correção de contagem: nova linha em `cash_session_count` marca a
  anterior como `superseded_at`; só uma linha ativa por método; o contado da
  sessão é a soma das ativas de `method = 'cash'`; uma contagem antiga não é
  apagada. Com a sessão em lote ativo (`released_at IS NULL`), a correção →
  `409 CASH_SESSION_IN_BATCH`; depois de cancelar o lote, a correção é aceita e
  os itens antigos ficam liberados.
- **AC-32** — Idempotência do 409: repetir o pedido acima do teto com a mesma
  chave devolve o mesmo `approval_id`; a baixa aprovada com chave nova e
  `approval_id` não gera `IDEMPOTENCY_CONFLICT`; repetir a baixa com a mesma
  chave devolve o mesmo pagamento.
- **AC-33** — Totais do lote: cabeçalho, métodos e itens ativos
  (`released_at IS NULL`) fecham iguais em `expected`, `counted` e `difference`;
  o item soma todas as formas e o `counted_amount` da sessão é só `cash` (não é
  divergência); justificativa por item e por método quando aplicável; forçar
  divergência no fechamento → `409 CASH_BATCH_INVALID_STATE`.
- **AC-34** — Rejeição do lote: decisão `rejected` devolve `pending_approval` a
  `draft`, limpa `approval_id`/`requires_approval`, marca `released_at` nos
  itens, libera as sessões para outro lote, recalcula/limpa os totais de
  cabeçalho e métodos, nenhum item é apagado e um novo pedido com nova chave
  pode ser criado. `cancelled` a partir de `pending_approval` faz o mesmo e é
  aceito.
- **AC-35** — Carência: com carência de 5 dias, pagamento 3 dias após o
  vencimento não gera multa nem juros; pagamento 7 dias após gera multa de 2%
  e juros de 2 dias. A carência não concede desconto.

### 13.2 Client web (UI)

- **UI-01** — Toda superfície mostra esqueleto `aria-busy` antes da resposta e
  nunca dispara query sem `tenant_id`/`user_id`.
- **UI-02** — Estados vazio, 401, 403, 409 de versão, cada erro de negócio
  (`403 SELF_APPROVAL_NOT_ALLOWED`; `409 APPROVAL_REQUIRED`,
  `APPROVAL_NOT_GRANTED`, `APPROVAL_ALREADY_USED`,
  `APPROVAL_ALREADY_DECIDED`, `CASH_TOLERANCE_EXCEEDED`,
  `CASH_BATCH_INVALID_STATE`, `CASH_BATCH_SESSION_INELIGIBLE`,
  `CASH_SESSION_IN_BATCH`, `PLAN_CYCLE_ALREADY_BILLED`) e 503 são distintos,
  com próximo passo e sem dado parcial.
- **UI-03** — Conflito de versão preserva o formulário, mostra o valor atual e
  exige recarregar antes de reaplicar.
- **UI-04** — Diálogo de baixa exibe principal, multa, juros, desconto e total
  calculados; bloqueia valor ≤ 0 ou acima do total devido; baixa parcial é
  aceita e o recibo mostra a nova composição.
- **UI-05** — Fila de aprovação só aparece para quem tem permissão; o payload de
  `approval` expõe `requested_by` e o botão de aprovar fica desabilitado para o
  solicitante, com explicação de segregação.
- **UI-06** — Fechamento acima da tolerância: online mostra "aguardando
  aprovação" e a sessão aberta; offline mostra "fechado no relay, aguardando
  aprovação" — os dois estados são distintos e nunca simulam fechamento
  definitivo.
- **UI-07** — Lote: contagem cega por método, diferença por sessão/método,
  fechar e importar só habilitados na ordem e com permissão; antes da contagem,
  nenhum valor esperado é exibido.
- **UI-08** — Jornada completa somente teclado em AR, AP, caixa e lote; foco
  visível; modal devolve foco ao gatilho; sem armadilha de foco.
- **UI-09** — Nenhuma string hardcoded: os 3 locales cobrem as chaves; teste
  falha com chave ausente; moeda/data no locale ativo.
- **UI-10** — `npm run build && npm test` verde, `check-ui-imports` verde,
  bundle do fluxo financeiro dentro do teto (90 KB JS gzip) e CSS ≤ 11 KB.
- **UI-11** — Cada tela/modal novo tem `screenId`/`helpId` em `screens.js` e no
  manifesto `help-coverage.json`; gate de ajuda verde.
- **UI-12** — Nenhum PII em telemetria/console; erros exibidos por código
  traduzido, não por mensagem crua do backend.

## 14. Fatias verticais sugeridas

| Fatia | Conteúdo | Depende de | AC |
| --- | --- | --- | --- |
| **FIN-03A** — baixa e encargos | `settlement`, `charge_rule`, `payment.principal_amount`, baixa total/parcial, recálculo, histórico, vínculo com caixa, grants por coluna | schema atual + migrations de `charge_rule`/`settlement`/`payment`/grants | AC-01..AC-06, AC-29, AC-30, AC-35 |
| **FIN-03B** — aprovação AP | `payment_threshold`, `approval`, `approval_decision`, segregação, fila | FIN-03A; permissões `finance:approve_*` (L4) | AC-07..AC-10, AC-32 |
| **FIN-03C** — origens AR | consumidor `finance.title.requested`, `origin` novo, manual com parcela e `company_id` | FIN-03A | AC-11, AC-12 |
| **FIN-03D** — plano funerário | `plan_contract`, `plan_cycle`, geração single/subscription, suspensão/cancelamento (L5) | FIN-03C + catálogo (ADR 0053) | AC-13..AC-16 |
| **CAIXA-01** — tolerância | `cash_tolerance`, fechamento com justificativa/aprovação (contrato v2), contagem versionada, offline | FIN-03B (aprovação) | AC-17, AC-31 |
| **CAIXA-02** — pontos e lote | `cash_point`, `cash_session.point_id`, `cash_batch*`, conferência cega, importação, rejeição/liberação de itens | CAIXA-01; permissão `finance:approve_cash_batch` (L4); limite `cash_tolerance scope=batch` (L11) | AC-21..AC-26, AC-33, AC-34 |
| **FIN-03E** — fluxo projetado | `cash_flow_setting`, endpoint de projeção, índices e benchmark; `bank_account.opening_balance`/`opening_balance_at` (L8) | FIN-03C/D, CAIXA-01 | AC-18..AC-20 |
| **FE-FIN-03A..F** | superfícies e estados do §12 | contrato congelado de cada fatia | UI-01..UI-12 |

Ordem recomendada: FIN-03A → FIN-03B → FIN-03C → CAIXA-01 → CAIXA-02 →
FIN-03D → FIN-03E, com FE em paralelo somente quando o contrato da fatia
estiver congelado. Nenhuma fatia mistura refactor com feature (AGENTS.md §10).

## 15. Lacunas — decididas por Ronaldo em 05/12/2026

Todas as lacunas que bloqueavam critério de aceite (L4, L5, L7, L8, L11) e a
de estorno (L10) foram decididas; nenhum AC desta fatia permanece condicional.
As lacunas que eram dívida deliberada e não bloqueiam nenhum AC (L1, L2, L3,
L6, L9) continuam registradas como tal, sem decisão nesta rodada.

| # | Lacuna | Decisão (Ronaldo, 05/12/2026) | Onde o ADR materializa |
| --- | --- | --- | --- |
| L1 | PIX/boleto: registrar ou emitir? | Dívida (sem decisão nesta rodada) — só registrar a baixa; emissão por PSP em fatia própria. | AC-03 cobre registrar; UI não promete emissão. |
| L2 | Centro de custo obrigatório? | Dívida (sem decisão nesta rodada) — opcional na criação (ADR 0054). | Nenhum AC desta fatia exige centro. |
| L3 | Formas de pagamento | Dívida (sem decisão nesta rodada) — as 5 do domínio atual. | AC-03/AC-23 usam as 5. |
| L4 | Permissões de aprovação e lote | **Decidida.** Uma permissão por tipo — `finance:approve_payment`, `finance:approve_cash`, `finance:approve_cash_batch`, `record_scope = all` por empresa — mais segregação (quem pede não aprova), garantida por trigger. | §3, §8, AC-08, AC-17, AC-24 (agora firmes) |
| L5 | Assinatura: vencimento, reajuste, suspensão, cancelamento | **Decidida.** `billing_day` fixo por contrato (imutável após o cadastro); sem reajuste automático nesta fatia (só novo contrato); suspensão e cancelamento sempre manuais; cancelamento não estorna títulos/ciclos já gerados. | §5, AC-15 (agora firme) |
| L6 | Geração da recorrência | Pendente — não bloqueia o desenho | Job diário/outbox chamando o endpoint de ciclos, chave por competência; gerar D-10. | AC-14 testa o endpoint; o agendador fica para L6. |
| L7 | Título → CNPJ | **Decidida.** `finance.title.company_id` nullable, vindo do principal, FK composta por tenant, backfill por migration; sem empresa histórica, balde "sem CNPJ". | §1.1, §1.3, AC-19 (agora firme) |
| L8 | Saldo inicial do fluxo | **Decidida.** `bank_account.opening_balance` + `opening_balance_at`, informados no cadastro da conta; o fluxo projetado soma esse saldo ao saldo de caixa. | §1.1, §7, AC-18 (agora firme) |
| L9 | Desconto/isenção manual | Dívida (sem decisão nesta rodada) — encargo só calculado; isenção futura com permissão, motivo e auditoria. | UI-04 só exibe; sem override. |
| L10 | Estorno de baixa | **Decidida: fora desta fatia.** Fica como item futuro (dívida registrada); nenhuma tabela ou endpoint de estorno nesta entrega; `payment.amount > 0` continua sem excepcionar. | Fora dos ACs desta fatia; sem contradição a corrigir porque não há caminho de estorno aqui. |
| L11 | Aprovação do lote | **Decidida.** O limite reaproveita `finance.cash_tolerance` com `scope = 'batch'`, mesma tabela e UI da tolerância de sessão, cadastro separado. | §1.2, §6.2, §8, AC-24 (agora firme) |

## 16. Consequências

**Positivas**

- AP/AR deixa de ser "título solto": tem baixa parcial, histórico, encargos
  datados, aprovação e segregação.
- O caixa cobre a operação real (vários pontos, tesouraria, conferência cega)
  sem transformar lote em receita.
- O plano funerário passa a ser um contrato de cobrança com venda única e
  assinatura, reutilizando o pacote fechado do ADR 0053.
- A projeção usa somente dados registrados; sem estimativa inventada.
- O desenho é testável antes do código: 35 ACs de backend e 12 de UI, todos
  firmes (sem condicional), com L4/L5/L7/L8/L10/L11 decididas.

**Negativas e custos**

- Novas tabelas e migrations (forward-only) aumentam o schema `finance`;
  a fatia de dados precisa de revisão, grants por coluna e benchmark.
- Aprovação e lote adicionam estados e telas; as três permissões de L4
  (`finance:approve_payment`, `finance:approve_cash`,
  `finance:approve_cash_batch`) entram na matriz do ADR 0056 antes do código.
- A projeção por CNPJ usa `company_id` nullable em `title` (L7, com balde "sem
  CNPJ" para histórico sem empresa) e `bank_account.opening_balance` (L8).
- O fechamento offline com aprovação pendente exige reconciliação cuidadosa no
  relay para não duplicar movimento; a chave `relay:<node>:<seq>` é a defesa.
- A UI nova consome orçamento de bundle; estourar o teto exige chunk e medição,
  não aumento silencioso.
- O contrato de caixa vira v2 (close com `approval_id` e 409 de tolerância), e
  `POST /titles` passa a exigir chave; ambos precisam de revisão antes do código.

**Emendas a ADRs existentes**

- **ADR 0047:** a política de tolerância deixa de estar fora; este ADR a define
  (§6.1). O contrato de caixa passa a v2, não é extensão aditiva.
- **ADR 0053:** o plano usa `catalog.package` e `package_price` como fonte de
  preço/composição, com snapshot em `finance.plan_contract`; não se cria um
  segundo catálogo.
- **ADR 0054:** centro de custo continua opcional no título; a reclassificação
  auditada permanece a única alteração de título existente.
- **ADR 0056:** novas ações de permissão (L4) entram na matriz existente, sem
  hierarquia de papéis.
- **ADR 0057:** cada tela/modal novo registra `screenId`/`helpId` e entra no
  manifesto de ajuda.
- **DER:** a versão seguinte incorpora as 14 tabelas novas (incluindo
  `settlement`), `company_id` de título/pagamento, `principal_amount`, os campos
  de caixa e os estados do lote; nenhuma alteração de DER nesta entrega.

## 17. Pendências de documentação (PRD e contratos)

O PRD e os contratos de títulos/caixa não são editados nesta entrega; ficam
registrados como entregáveis de FIN-03A (AGENTS.md §9.6). O único ajuste de
contrato feito agora é o fixture do evento (abaixo), que não muda o contrato.

- **RF-021:** trocar "Caixa por usuário com abertura, sangria, suprimento e
  fechamento" por "Caixa por ponto e por usuário, com abertura, sangria,
  suprimento, fechamento, tolerância com aprovação e segunda conferência em
  lote pela tesouraria".
- **Novos RFs:** RF-024 "Aprovação de contas a pagar acima de teto, com
  segregação"; RF-025 "Fluxo de caixa projetado por CNPJ com horizonte
  configurável"; RF-026 "Lote de conferência de caixa por forma de pagamento,
  como documento de custódia, sem receita"; RF-027 "Cobrança de plano funerário
  em venda única parcelada ou assinatura mensal".
- **Contratos:** revisar `finance-titles-payments-v1.md` (chave no `POST
  /titles`, `paid_cents` como principal, campos `principal_paid_cents`,
  `charges_paid_cents`, `total_paid_cents`) e `finance-cash-sessions-v2.md`
  (close v2, 409 de tolerância, contagem cega). O fixture de
  `outbox-event-v1.md` já foi corrigido nesta entrega: 3 parcelas somando
  10.000 centavos e sem `service_order_id`, que o produtor não envia.

## 18. Verificação desta entrega

- Lidos: `docs/qa/adr-0058-parecer.md` (re-revisão), `docs/data/DER.md` (v0.9),
  ADRs 0023, 0047, 0053, 0054, 0056 e 0057, contratos de títulos/pagamentos,
  sessões de caixa e outbox, migrations `0003`, `0015`, `0016`, `0018`, `0037`,
  `0040`, `0047`, `0054`, `internal/modules/funeral/repository.go` (produtor
  real do evento), `docs/prd/PRD.md`, `budgets.json`, `i18n.js` e as abas atuais
  do Financeiro no client web.
- R1–R5 fechados: rejeição/cancelamento do lote com liberação de itens,
  correção de contagem bloqueada em lote ativo, passo 5 sem contradição, DDL das
  FKs com `UNIQUE` dos pais e FK de empresa, e aprovação com
  `expected/counted/difference` assinados. ACs novos: AC-34 (rejeição) e AC-35
  (carência); total 35 ACs de backend + 12 de UI.
- **L4, L5, L7, L8, L10 e L11 decididas por Ronaldo em 05/12/2026** (§15) e
  registradas no corpo do ADR (§1, §3, §5, §7, §8); AC-08, AC-15, AC-17, AC-18,
  AC-19 e AC-24 deixaram de ser condicionais e passaram a firmes. Nenhum AC
  desta fatia permanece condicional; L1, L2, L3, L6 e L9 continuam dívida sem
  decisão, por não bloquearem critério nenhum.
- Nenhum código, migration ou `docs/qa/*` alterado; PRD continua pendência
  explícita de FIN-03A (§17), não editado nesta entrega; o fixture de
  `docs/contracts/outbox-event-v1.md` segue corrigido de rodada anterior.
- `git diff --check` limpo; sem commit.
- Não verificado: não rodei testes nem migration (não há implementação); não
  medi bundle nem latência (só os tetos atuais); não confirmei o consumo real
  do evento em produção, apenas o produtor no código; não editei o PRD nem os
  contratos de títulos/caixa, por escopo (ficam como pendência em §17).

## Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP

Referência: §§1, 3, 7, 8 e 10 desta ADR 0058. Contrato em
[docs/contracts/finance-bank-accounts-v1.md](../contracts/finance-bank-accounts-v1.md)
e desenho em
[docs/design/financeiro-274-contas-bancarias.md](../design/financeiro-274-contas-bancarias.md)
(v4 aprovada pelo Analista em 16/12/2026).

- **§1 — Modelo de dados.** `finance.bank_account` ganha `idempotency_key`
  (nullable, única por tenant por índice parcial), índice único parcial do
  identificador completo `(bank_code, branch, account_number)` para linhas
  criadas pela API com a mesma semântica `trim`/vazio→null na busca de legado,
  no lock e no índice (zeros à esquerda preservados), e `CHECK` condicional de
  empresa em linhas com chave; o legado sem CNPJ permanece intacto. Nenhuma
  RLS nova, nenhum `SECURITY DEFINER`, nenhuma mudança em `audit.normalizeEntry`.
  `finance.approval` ganha `bank_account_id` nullable (FK composta por tenant,
  append-only preservado) para persistir a escolha da conta na aprovação AP
  (migration `0083`, fatia Go B).
- **§3 — Aprovação de contas a pagar e segregação.** Em AP, a mesma
  transação e o lock canônico por tenant+chave resolvem, na ordem, pagamento
  existente pela `Idempotency-Key` (replay idempotente devolve o original sem
  consultar o teto), pedido de aprovação existente pela mesma chave (idêntico
  devolve `409 APPROVAL_REQUIRED` com o `approval_id` original, sem revalidar
  conta ativa nem teto) e só então as guardas de pedido novo, o teto e a
  escrita. Escrita nova com conta inativa é rejeitada com
  `409 BANK_ACCOUNT_INACTIVE`; título legado sem empresa com conta é rejeitado
  com `409 BANK_ACCOUNT_COMPANY_REQUIRED`; replay válido preserva pagamento e
  pedido pendente mesmo após desativação da conta.
- **§7 — Fluxo de caixa projetado.** O saldo inicial bancário é manual; a
  projeção soma apenas contas ativas `checking`/`savings` com
  `opening_balance_at <= start_date`, ignorando `kind='cash'` legado, e expõe
  `bank_opening_balance_excluded` para contas ativas com saldo > 0 fora da
  soma por data futura/ausente. Acesso à projeção passa pela mesma fronteira
  da listagem (empresa fora do escopo/inexistente/outro tenant → `404` opaco;
  sem `finance:read` efetivo na empresa-alvo → `403 FINANCE_SCOPE_DENIED`).
- **§8 — Endpoints.** `POST/GET /v1/finance/bank-accounts` criam/listam contas
  por CNPJ: escrita somente na empresa ativa (`409 FINANCE_COMPANY_MISMATCH` na
  divergência), `Idempotency-Key` obrigatório com replay `200` e conflito
  `409 IDEMPOTENCY_CONFLICT`, identificador completo duplicado no mesmo CNPJ
  (`409 BANK_ACCOUNT_DUPLICATE`, inclusive legado) e auditoria atômica
  `finance.bank_account.created` sem nome/dados bancários no detalhe. O saldo
  inicial é manual, não negativo, limitado a
  `MAX_FINANCE_AMOUNT_CENTS = 999999999999999` centavos; qualquer resposta
  (lista, projeção ou `bank_opening_balance_excluded`) que contenha/considere
  saldo legado acima do limite seguro ou agregado acima dele falha fechada com
  `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial nem arredondamento.
  `POST /v1/finance/payments` mantém `bank_account_id` opcional e aplica as
  guardas de escrita nova/replay acima; a retomada usa a conta persistida no
  pedido e exige seleção explícita se indisponível.
- **§10 — Idempotência, concorrência e isolamento.** A chave de criação de
  conta é única por tenant (a mesma chave cria conta independente em outro
  tenant; no mesmo tenant com corpo divergente ou outra empresa →
  `409 IDEMPOTENCY_CONFLICT`). Lock de idempotência antes do lock do
  identificador; duas criações concorrentes com o mesmo identificador produzem
  exatamente uma conta e uma linha de auditoria. A criação, a duplicidade
  legada e a listagem respeitam o tenant via RLS existente e filtram empresa
  explicitamente. O legado acima do limite é remediado manualmente após
  preflight somente-leitura; nenhum valor armazenado é alterado sem
  autorização expressa.
