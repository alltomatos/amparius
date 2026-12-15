# ADR 0066 — Estorno auditado de baixa no Financeiro

Status: **aprovado** em 14/12/2026. Decisões P1–P6 (§9) aprovadas com os
defaults recomendados (sem estorno parcial na F2; motivo controlado + nota
opcional ≤ 500 runas; sem segunda aprovação; regra de caixa do §4.5; LIFO
estrito da baixa mais recente efetiva; sem data retroativa). Migration
implementada é a **0077** (a 0076 foi consumida pela fatia de Pagamentos
antes desta). Backend implementado e coberto por testes locais (gate de
testes: `go build`/`vet`/`test` + Postgres descartável); sem commit/deploy
desta mudança de documentação.

Referências obrigatórias: [ADR 0058](0058-financeiro-ap-ar-caixa-fluxo-plano.md)
(especialmente §1.4, §2, §3, §8, §9, §15 L10), [ADR 0047](0047-finance-cash-sessions.md)
(sessões de caixa), [ADR 0054](0054-centro-custo-por-cnpj.md), [ADR 0056](0056-rbac-grupos-permissoes-efetivas.md)
(RBAC), [ADR 0057](0057-ajuda-contextual.md) (ajuda contextual),
[ADR 0065](0065-escopo-financeiro-cnpj-por-usuario.md) (escopo por CNPJ),
[contrato de títulos e pagamentos](../contracts/finance-titles-payments-v1.md),
[contrato de eventos da outbox](../contracts/outbox-event-v1.md),
[DER v0.9](../data/DER.md), [fila do Financeiro](../plans/financeiro-fila-2026-12-14.md)
e [decisões de 10/12/2026](../design/financeiro-decisoes-2026-12-10.md).

## Contexto

O ADR 0058 deixou o estorno deliberadamente fora da fatia (L10): "correção é
lançamento compensatório em tabela própria, nunca `UPDATE`/`DELETE` e nunca
valor negativo em `payment`". Hoje:

- `finance.payment` e `finance.settlement` são append-only por gatilho
  (`payment_append_only`, `settlement_append_only`); `payment.amount > 0`,
  `payment.principal_amount >= 0` e `payment.principal_amount <= payment.amount`
  impedem valor negativo. Não existe tabela compensatória, rota nem permissão
  de estorno.
- Uma baixa (payment + settlement) tem composição determinística: `penalty_paid`,
  `interest_paid`, `principal_paid`, `principal_written_off` (desconto) e
  `payment_amount = penalty_paid + interest_paid + principal_paid`. O saldo de
  principal da parcela nasce do `settlement` (`principal_before = principal_paid
  + principal_written_off + principal_after`).
- Pagamentos legados (anteriores à migration 0059) **não têm linha em
  `finance.settlement`**; a 0059 só criou `principal_amount` e o preencheu com
  `amount`. O âncora do estorno, portanto, é o `payment`, com `settlement`
  opcional.
- `finance.payment` **não tem coluna `company_id`**; o CNPJ é derivado por
  `installment → title.company_id` (nullable no legado sem empresa).
  `finance.settlement.company_id` existe (nullable) e o `INSERT` atual de
  `SettleInstallment` não a preenche.
- As leituras de saldo (`GetTitleBalance`, `ListInstallmentBalances`) somam
  `payment.amount` (dinheiro, com encargos), enquanto o gatilho de saldo soma
  `principal_amount` e o status usa `principal_after`. Essa divergência é
  anterior a este ADR, mas o estorno precisa de uma definição única de saldo
  líquido (§4.2) para não produzir números diferentes entre título, parcela,
  caixa e relatório.
- O caixa soma `payment.amount` por método por sessão (`cashTotalsSQL`,
  `cash_batch.go`); sessão fechada guarda `expected/counted/difference` como
  fato histórico.

O cartão **996WOQIJ** ([#284](https://github.com/alltomatos/amparius/issues/284),
"Estorno auditado de baixa") e as decisões de 10/12/2026 (itens 3 e 6) pedem:
somente perfil autorizado estorna, com motivo obrigatório e autoria auditável,
sem alterar a baixa original; saldo, caixa e relatórios refletem o efeito
compensatório conforme contrato; o MVP opera sem fechamento de período e
corrige baixa antiga por estorno com motivo e autoria.

## Decisão (resumo)

1. O estorno é um **lançamento compensatório append-only** em tabela nova
   `finance.payment_reversal`, vinculado ao `payment` original (e ao
   `settlement` quando existir). `finance.payment` e `finance.settlement`
   permanecem intactos e imutáveis.
2. O estorno **não cria pagamento negativo**, não apaga a baixa original, não
   reabre aprovação consumida e não reutiliza a chave idempotente original.
3. Saldo de parcela, status de parcela/título, esperado de caixa e leituras de
   pagamentos passam a ser **líquidos de estornos** (§4), com fórmula única.
4. Quem estorna precisa da permissão própria **`finance:reverse_payment`**
   (não implicada por `finance:write`), de **`reason_code` obrigatório** de
   vocabulário controlado e de autoria vinda do principal autenticado.
   Requisição exige `Idempotency-Key`; estorno é **online-only**.
5. Trilha: linha em `finance.payment_reversal` + entrada
   `audit.log` (`finance.payment.reversed`) + evento de outbox
   `finance.payment.reversed` v1, tudo na mesma transação.
6. Contrato novo: `POST /v1/finance/payments/{payment_id}/reversal` (§7), com
   efeito compensatório integral por padrão (estorno parcial depende da decisão
   P1 em §9).

### Escopo e não escopo

- **Dentro:** estorno de uma baixa (`payment`) em AP ou AR, de qualquer forma
  de pagamento (`cash`, `pix`, `bank_transfer`, `card`, `boleto`), com efeito
  em saldo/parcela/título, caixa, listas/detalhe de pagamentos e histórico de
  baixas do título; trilha de auditoria; permissão; idempotência; evento.
- **Fora:** estorno de movimento de caixa (sangria/suprimento), estorno de lote
  de conferência, cancelamento ou edição de título, estorno de várias baixas
  em uma chamada, emissão fiscal/nota de crédito, devolução via PSP/banco,
  conciliação OFX/CNAB, reabertura de período contábil, lançamentos retroativos
  com data informada (F7, cartão pQY29biJ) e qualquer cálculo de encargo novo.

## 1. Modelo de dados

Nova tabela no schema `finance`, com `tenant_id NOT NULL`, FK composta para os
pais e RLS por tenant (`USING`/`WITH CHECK` com
`current_setting('app.tenant_id')::uuid`). Como no ADR 0058 §1, colunas
monetárias são `numeric(18,2)` em reais; a borda HTTP e o evento usam inteiros
em **centavos**; tempo é `timestamptz` em UTC; data civil, quando houver, é
`date`; enum é domínio em `identity.domain_value`, nunca `enum` do Postgres.

### 1.1 `finance.payment_reversal`

| Coluna | Tipo | Regra |
| --- | --- | --- |
| `id` | `uuid` | PK `DEFAULT public.uuidv7()`; `UNIQUE (tenant_id, id)` para FKs compostas |
| `tenant_id` | `uuid` | `NOT NULL`, FK `identity.tenant(id)` |
| `company_id` | `uuid` | nullable; resolvido do `title` na gravação (nunca do corpo); FK composta `(tenant_id, company_id) → identity.company`; `NULL` no legado sem CNPJ |
| `payment_id` | `uuid` | `NOT NULL`, FK composta `(tenant_id, payment_id) → finance.payment (tenant_id, id)`; âncora do estorno |
| `settlement_id` | `uuid` | nullable, FK composta `(tenant_id, settlement_id) → finance.settlement (tenant_id, id)`; nulo em pagamento legado sem settlement |
| `installment_id` | `uuid` | `NOT NULL`, FK composta `(tenant_id, installment_id) → finance.installment (tenant_id, id)`; denormalizado para saldo/índice; trigger garante que é a parcela do `payment` |
| `reason_code` | `text` | `NOT NULL`, domínio `finance_reversal_reason` (§1.2), validado por gatilho como os demais domínios |
| `note` | `text` | nullable, `CHECK (note IS NULL OR length(note) <= 500)`; texto livre opcional (P2 em §9). Nunca vai para log, evento nem `audit.log` |
| `penalty_reversed` | `numeric(18,2)` | `NOT NULL DEFAULT 0 CHECK >= 0` |
| `interest_reversed` | `numeric(18,2)` | `NOT NULL DEFAULT 0 CHECK >= 0` |
| `principal_reversed` | `numeric(18,2)` | `NOT NULL DEFAULT 0 CHECK >= 0` |
| `written_off_reversed` | `numeric(18,2)` | `NOT NULL DEFAULT 0 CHECK >= 0`; devolve à parcela o desconto (`principal_written_off`) cancelado |
| `payment_amount_reversed` | `numeric(18,2)` | `NOT NULL CHECK > 0`; valor em dinheiro desfeito = `penalty_reversed + interest_reversed + principal_reversed` |
| `principal_restored` | `numeric(18,2)` | `NOT NULL CHECK >= 0`; principal devolvido ao saldo = `principal_reversed + written_off_reversed` |
| `principal_before` | `numeric(18,2)` | `NOT NULL CHECK >= 0`; saldo de principal da parcela antes do estorno (snapshot auditável) |
| `principal_after` | `numeric(18,2)` | `NOT NULL CHECK >= 0`; saldo de principal depois do estorno |
| `reversed_by` | `uuid` | `NOT NULL`; usuário do principal autenticado; UUID opaco, nome resolvido pelo serviço público do Identity na leitura, nunca persistido |
| `reversed_at` | `timestamptz` | `NOT NULL DEFAULT now()`; instante do servidor em UTC (P6 em §9) |
| `idempotency_key` | `text` | `NOT NULL`; `UNIQUE (tenant_id, idempotency_key)` |
| `created_at` | `timestamptz` | `NOT NULL DEFAULT now()` |

Restrições de composição:

- `CHECK (payment_amount_reversed = penalty_reversed + interest_reversed + principal_reversed)`
- `CHECK (principal_restored = principal_reversed + written_off_reversed)`
- `CHECK (principal_after = principal_before + principal_restored)` (o estorno
  devolve principal ao saldo; `principal_after` é o saldo maior depois do
  estorno)

Índices: `(tenant_id, payment_id, reversed_at, id)` e
`(tenant_id, installment_id, reversed_at, id)`; opcionalmente
`(tenant_id, company_id, reversed_at, id)` para listagem/CSV por CNPJ.

Proteção: `GRANT SELECT, INSERT ON finance.payment_reversal TO amparius_app;`
e gatilho `BEFORE UPDATE OR DELETE` chamando `finance.reject_mutation()`
(append-only), no mesmo padrão de `finance.settlement`.

### 1.2 Domínio de motivo (`finance_reversal_reason`)

Valores propostos como default (P2 em §9): `duplicidade`,
`valor_incorreto`, `forma_incorreta`, `conta_incorreta`, `erro_operacional`,
`solicitacao_cliente`, `outro`. Inserir em `identity.domain_value` por
migration e validar com `finance.assert_domain_value`, como
`finance_approval_reason_code`. Vocabulário controlado evita texto livre em
auditoria e evento.

### 1.3 Gatilhos de consistência e teto do estorno

Novo gatilho `BEFORE INSERT` em `finance.payment_reversal` (função
`finance.validate_payment_reversal()`), sob lock da parcela (`SELECT ... FOR
UPDATE` em `finance.installment`, na mesma ordem de lock de `SettleInstallment`):

1. `installment_id` precisa ser a parcela do `payment_id`.
2. `settlement_id` precisa corresponder (null-safe) ao settlement do mesmo
   `payment`: obrigatório quando a baixa tem settlement; nulo quando o payment
   não tem settlement (legado), cenário em que `written_off_reversed = 0` e a
   composição é toda principal.
3. `company_id` precisa ser igual (null-safe, `IS DISTINCT FROM`) ao
   `title.company_id` da parcela — ambos nulos no legado; empresa indevida não
   passa.
4. Em F2 (somente integral), os componentes do estorno precisam ser exatamente
   a composição original sob o lock: `penalty_reversed = penalty_paid`,
   `interest_reversed = interest_paid`, `principal_reversed = principal_paid`,
   `written_off_reversed = principal_written_off`,
   `payment_amount_reversed = settlement.payment_amount = payment.amount`,
   `principal_restored = principal_reversed + written_off_reversed`; na baixa
   legada, `principal_reversed = payment.principal_amount`, demais componentes
   zero. Excedente, parcial, componente omitido ou inventado é rejeitado.
5. `principal_before`/`principal_after` precisam fechar exatamente com o saldo
   líquido calculado sob o lock (§4.2); saldo inventado é rejeitado.

O `payment` e o `settlement` originais continuam sem qualquer `UPDATE`,
`DELETE` ou novo grant.

### 1.4 Invariantes de modelo

1. `finance.payment_reversal` é append-only; não há `UPDATE`/`DELETE`.
2. O estorno referencia exatamente um `payment`; o `settlement` é o vínculo de
   composição quando existe. Nenhum estorno "soltou" parcela ou título.
3. `payment_amount_reversed > 0`; `principal_restored` pode ser zero (baixa que
   só pagou encargos) mas o estorno ainda é registrado com os encargos.
4. A soma líquida de principal por parcela nunca excede `installment.amount`
   nem fica negativa; a soma de estornos por payment nunca excede o original.
5. `company_id` vem do título da parcela, nunca do corpo da requisição
   (AGENTS.md §2.2 e ADR 0058 invariante 9).
6. `reversed_by` vem do principal; `reversed_at` vem do servidor.

## 2. O que exatamente é estornado

O estorno é sempre de **uma baixa** (`payment_id`), identificada pelo pagamento.
No estorno integral (default da F2):

| Componente | Estorno integral (payment com settlement) | Payment legado (sem settlement) |
| --- | --- | --- |
| multa | `penalty_reversed = settlement.penalty_paid` | 0 |
| juros | `interest_reversed = settlement.interest_paid` | 0 |
| principal pago | `principal_reversed = settlement.principal_paid` | `payment.principal_amount` |
| desconto aplicado | `written_off_reversed = settlement.principal_written_off` | 0 |
| valor em dinheiro desfeito | `payment_amount_reversed = settlement.payment_amount` | `payment.amount` |
| principal devolvido ao saldo | `principal_restored = principal_reversed + written_off_reversed` | `principal_reversed` |

Os encargos não são recalculados no estorno: o recibo do estorno copia a
composição da baixa original. Uma baixa que concedeu desconto por quitação até
o vencimento devolve o principal cheio (`principal_paid +
principal_written_off`) ao saldo; o desconto deixa de valer porque a quitação
foi desfeita. Não se permite `payment_amount_reversed = 0`; todo estorno integral
de um payment existente tem valor positivo.

Estorno **não** altera nem invalida:

- a chave `payment.idempotency_key` (repetir o POST original com a mesma chave
  continua devolvendo o mesmo pagamento, sem duplicar nem "ressuscitar" a baixa);
- a aprovação consumida (`payment.approval_id` continua com
  `UNIQUE (tenant_id, approval_id)`; nova baixa acima do teto exige novo
  pedido);

Logo, o estorno é um fato novo e imutável, não uma reversão de estado da linha
original. Estorno parcial, se aprovado em P1, usaria a mesma tabela com soma de
componentes limitada ao original e regra de alocação própria em §9; não é
exposto na F2 sem essa decisão.

## 3. Quem pode estornar

- **Permissão própria:** `finance:reverse_payment` (módulo `finance`, ação
  `reverse_payment`), adicionada à matriz do ADR 0056 e semeada em `owner`/
  `admin` como as permissões da migration 0064; cada tenant pode concedê-la a
  grupos personalizados. `finance:write` continua sendo escrita comum de
  baixa/título e **não** implica estorno.
- **Segregação de funções:** o default recomendado (P3 em §9) é permitir que
  quem tem a permissão estorne, com autor e instante registrados, sem exigir
  segundo aprovador nesta fatia. Não existe `payment.created_by` persistido hoje
  (o autor original só aparece em `audit.log`); bloquear autoestorno ou exigir
  aprovação acima de teto é uma decisão de negócio que amplia o escopo (P3).
- **Escopo por CNPJ e tenant:** resolve-se `payment → installment → title`.
  Usuário global vê o tenant inteiro; usuário restrito só os CNPJs permitidos;
  legado sem CNPJ (`title.company_id IS NULL`) só no global. Pagamento de outro
  tenant ou fora do escopo responde `404 FINANCE_REFERENCE_NOT_FOUND`, igual a
  inexistente; escopo não resolvido falha fechado em `503
  FINANCE_SCOPE_UNAVAILABLE`. Toda consulta/gravação roda com RLS ativa e
  `tenant_id` do principal.
- **Leitura:** listagem, detalhe e histórico de estorno usam `finance:read`,
  como as demais leituras financeiras.

## 4. Efeitos

### 4.1 Composição

Cada payment tem, no máximo, a composição integral estornada (default F2). O
recibo do estorno guarda os componentes, o vínculo `payment_id`/`settlement_id`
e os saldos antes/depois. O evento e a resposta HTTP usam centavos; o banco
permanece em `numeric(18,2)`.

### 4.2 Saldo, parcela e título

Define-se o **principal quitado líquido** da parcela como:

```text
principal_quitado_bruto =
    Σ (settlement.principal_paid + settlement.principal_written_off)   -- baixas com settlement
  + Σ (payment.principal_amount)                                      -- baixas legadas sem settlement

principal_restored_total = Σ payment_reversal.principal_restored

principal_quitado_liquido = principal_quitado_bruto - principal_restored_total
saldo_principal_cents     = installment.amount - principal_quitado_liquido   (nunca negativo)
```

O status da parcela é derivado na mesma transação do estorno, pela mesma regra
do ADR 0058 §2.1:

- saldo igual ao valor da parcela (nada quitado) → `open`;
- saldo maior que zero e menor que o valor → `partially_paid`;
- saldo zero → `paid`.

O status do título é o agregado das parcelas, igual ao da baixa: todas `paid` →
`paid`; alguma baixa quitação/parcial → `partially_paid`; nenhuma → `open`. A
reversão não altera `cancelamento` (não há rota de cancelamento nesta fatia).
As leituras de lista/detalhe/histórico, o fluxo projetado e o CSV precisam
usar a mesma fórmula líquida; as consultas atuais que somam `payment.amount`
(`GetTitleBalance`, `ListInstallmentBalances`) ficam obrigadas a alinhar ao
saldo de principal líquido nesta fatia, com teste de regressão, sob pena de
`paid_cents`/`balance_cents` divergirem do status. O contrato deve expor os
campos de forma não ambígua: `principal_paid_cents`/`principal_restored_cents`
líquidos, `charges_paid_cents` líquidos de estorno e `total_paid_cents` líquido
de dinheiro.

### 4.3 Gatilho de saldo

`finance.validate_payment_balance()` precisa considerar os estornos; caso
contrário, pagar de novo uma parcela estornada será rejeitado como
sobrepagamento porque o gatilho ainda "vê" o principal da baixa estornada. A
regra passa a ser a líquida de §4.2: o headroom de uma nova baixa aumenta em
`principal_restored` de cada estorno; e o gatilho deve considerar
`principal_written_off` das baixas com desconto, que hoje não entra no cálculo.
A implementação pode ser uma função nova ou `CREATE OR REPLACE` da existente em
migration forward-only, sem reabrir `payment`/`settlement`.

### 4.4 Encargos e baixas posteriores

O cálculo de encargos de `SettleInstallment` lê o último `settlement` da
parcela (`ORDER BY paid_at DESC, id DESC`) para carregar `penalty_total`,
`penalty_paid` e `interest_from`. Um settlement estornado não pode mais
alimentar essa cadeia. Default recomendado (P5 em §9): o estorno só é permitido
na **baixa efetiva mais recente** da parcela (ordem reversa, LIFO); se houver
baixa não estornada posterior, responder `409 REVERSAL_NOT_LATEST`. Assim o
próximo cálculo simplesmente ignora o settlement estornado e parte do estado
anterior restaurado, sem precisar recalcular multa/juros de operações
posteriores. Permitir estorno de baixa antiga no meio da cadeia exige
especificar recálculo de encargos (fora da F2 até decisão).

### 4.5 Caixa

- Payment com `method = 'cash'` vinculado a `cash_session` (`payment.session_id`):
  o esperado da sessão (`cashTotalsSQL` e conciliação de lote) passa a somar
  baixas **líquidas** de estornos daquela sessão; o mesmo vale para o total por
  método (`payments_by_method` e contagem cega do lote) quando o payment estornado
  é de qualquer método eletrônico vinculado à sessão.
- Sessão **aberta**: o esperado deixa de contar o valor estornado; a
  reconciliação mostra o estorno como ajuste compensatório. Nenhum novo
  `cash_movement` é criado automaticamente pelo estorno.
- Sessão **fechada**: os campos persistidos `expected_amount`,
  `counted_amount` e `difference_amount`, e os totais de lote já fechados, são
  foto histórica e **não** são reescritos. O estorno continua registrado no
  título/pagamento e aparece nas leituras/relatórios; se houve saída física de
  dinheiro, o operador registra movimento `out` na sessão aberta aplicável
  (fluxo de caixa fora do estorno).
- Sessão em **lote ativo** (`cash_batch_item.released_at IS NULL`, em `draft`,
  `pending_approval`, `closed` ou `imported`): default (P4 em §9) bloquear o
  estorno com `409 REVERSAL_CASH_SESSION_IN_BATCH` até cancelar o lote, na
  mesma lógica da correção de contagem do ADR 0058 §6.1, para não alterar totais
  de conferência já capturados. P4 precisa ser confirmada por Ronaldo.

### 4.6 Leituras, evento e relatórios

- `GET /v1/finance/titles/{id}/settlements`: cada item ganha,
  aditivamente, o resumo do estorno (`reversal_id`, `reversed_at`,
  `reason_code`, `payment_amount_reversed_cents`, `principal_restored_cents`)
  quando existir; sem estorno, `reversal: null`. `payment_amount_cents` continua
  sendo o valor original da baixa (não é sobrescrito).
- Lista/detalhe de pagamentos (F2, cartão xxTlZHo6) mostram o pagamento
  original e o estado "Estornado"/resumo do estorno, sem esconder a baixa
  original; o filtro de período usa `paid_at` da baixa (e o estorno é exibido
  com `reversed_at`).
- Fluxo projetado e relatórios futuros (F4/F7) consomem o saldo líquido e o
  evento; não existe tabela de projeção a migrar.
- O evento `finance.payment.reversed` v1 é definido em §6; ele nunca recria
  baixa nem substitui a transação.

## 5. Idempotência, concorrência e isolamento

- **Chave:** `Idempotency-Key` obrigatória (1 a 200 caracteres), persistida em
  `finance.payment_reversal.idempotency_key`, única por tenant. Repetir a mesma
  chave com o mesmo `payment_id`, `reason_code` e `note` devolve o mesmo recibo
  (mesmo `id`) sem nova linha, nova auditoria ou novo evento; mesma chave com
  pagamento/motivo diferente → `409 IDEMPOTENCY_CONFLICT`.
- **Lock:** `lockFinanceKey(ctx, tx, tenantID, "reversal", key)` e, em seguida,
  quando há sessão de caixa vinculada, `SELECT ... FOR UPDATE` na sessão antes
  da parcela (mesma ordem da baixa, `SettleInstallment`: sessão `FOR SHARE` →
  parcela), depois `SELECT ... FOR UPDATE` na parcela, depois leitura do
  payment, do settlement e dos estornos acumulados; antes de atualizar a
  parcela e reler o agregado, `SELECT ... FOR UPDATE` na linha do título para
  serializar estornos concorrentes de parcelas distintas (ver §15). A checagem
  do teto é sob lock, nunca por `SELECT` prévio solto. Duas requisições com
  chaves diferentes no mesmo pagamento: exatamente uma grava; a outra recebe
  `409 REVERSAL_ALREADY_EXISTS` (integral) ou `REVERSAL_EXCEEDS_ORIGINAL`.
- **Replay do pagamento original:** a chave original continua em `payment`; o
  estorno não a consome, apaga ou altera.
- **Offline:** estorno exige conexão; não entra no log do relay nem em fila de
  sincronização. A UI mostra "indisponível offline" no ponto de estorno, sem
  simular sucesso. Um pagamento feito no relay só pode ser estornado depois de
  sincronizado no servidor.
- **Isolamento:** toda query usa `tenant_id` do contexto com RLS; FKs
  compostas impedem vínculo entre tenants; referência a empresa segue o padrão
  `(tenant_id, company_id) → identity.company`; nenhum `JOIN` entre schemas
  (Party/Identity por serviço público; finance lê apenas tabelas `finance`).

## 6. Auditoria, eventos e observabilidade

- **Linha imutável:** `finance.payment_reversal` é a trilha de domínio (quem,
  quando, motivo, vínculo com pagamento/settlement, componentes e saldos).
- **`audit.log`:** na mesma transação, `audit.AppendTx` com
  `action = "finance.payment.reversed"`, `resource_type = "finance.payment"`,
  `resource_id = payment_id`, `outcome = success`, retenção
  `financeAuditRetention`, e `detail` contendo apenas IDs, centavos, códigos e
  data: `reversal_id`, `payment_id`, `settlement_id`, `installment_id`,
  `title_id`, `company_id`, `payment_amount_reversed_cents`,
  `principal_restored_cents`, `penalty_reversed_cents`,
  `interest_reversed_cents`, `principal_reversed_cents`,
  `written_off_reversed_cents`, `reason_code`, `reversed_at`. Sem `note`, sem
  nome de contraparte e sem PII.
- **Evento versionado:** `finance.payment.reversed` **v1**, produtor finance,
  chave de idempotência `finance.payment.reversed:<reversal_id>`, publicado na
  outbox na mesma transação do agregado. Payload mínimo, sem PII e sem `note`:
  `reversal_id`, `payment_id`, `settlement_id`, `installment_id`, `title_id`,
  `company_id`, `direction`, `payment_amount_reversed_cents`,
  `principal_restored_cents`, `penalty_reversed_cents`,
  `interest_reversed_cents`, `principal_reversed_cents`,
  `written_off_reversed_cents`, `reason_code`, `reversed_at`, `reversed_by`.
  Consumidores: relatórios/observabilidade; nunca recria baixa. Campo novo é
  opcional na mesma versão; remoção ou mudança de semântica exige v2.
  Observação: `finance.payment.settled` v1 consta do ADR 0058 §9, mas o código
  atual de baixa publica apenas `audit.log`, não a outbox; a publicação de
  `settled` é dívida à parte e não bloqueia este ADR.
- **Log/métrica:** log estruturado sem PII (IDs, centavos, reason_code);
  contador Prometheus de estornos sem rótulos de alta cardinalidade (padrão do
  ADR 0047/0058); `trace_id`/`correlation_id` capturados pelo `audit.AppendTx`.
  `note` nunca é logada nem vai para evento.

## 7. Contrato HTTP (v1 a congelar após §9)

### 7.1 `POST /v1/finance/payments/{payment_id}/reversal`

- Exige `Authorization: Bearer`, permissão **`finance:reverse_payment`**, escopo
  financeiro resolvido e cabeçalho `Idempotency-Key` (1 a 200 caracteres).
- `tenant_id`/`company_id` vêm do principal/contexto e do título, nunca do
  corpo. Pagamento de outro tenant ou fora do escopo responde como inexistente.
- Corpo (default integral):

```json
{"reason_code":"duplicidade","note":"registro em duplicidade confirmado pelo financeiro"}
```

  `reason_code` obrigatório e no domínio `finance_reversal_reason`; `note`
  opcional até 500 caracteres (P2). Enquanto P1 não decidir parcial, campo de
  valor parcial não é aceito (`400 VALIDATION_ERROR`); se Ronaldo aprovar
  parcial, o contrato ganha a regra de alocação antes do código.

- Resposta `201 Created` (também no replay idempotente, com o mesmo
  `reversal_id`), alinhada ao contrato congelado em
  [finance-titles-payments-v1.md](../contracts/finance-titles-payments-v1.md):

```json
{
  "reversal_id": "<uuid do estorno>",
  "payment_id": "<uuid>",
  "settlement_id": "<uuid ou null>",
  "installment_id": "<uuid>",
  "reason_code": "duplicidade",
  "payment_amount_reversed_cents": 103000,
  "penalty_reversed_cents": 2000,
  "interest_reversed_cents": 1000,
  "principal_reversed_cents": 100000,
  "written_off_reversed_cents": 0,
  "principal_restored_cents": 100000,
  "principal_before_cents": 0,
  "principal_after_cents": 100000,
  "reversed_by": "<uuid>",
  "reversed_at": "2026-12-14T18:00:00Z"
}
```

  Valores monetários são inteiros em centavos; `reversed_at` é UTC RFC 3339;
  `settlement_id` é `null` em pagamento legado sem settlement; `note` nunca é
  devolvida em resposta, listagem, auditoria ou evento. Nenhum campo de PII.

- Erros no envelope `{code, message, details, traceId}`:

| Código | HTTP | Quando |
| --- | --- | --- |
| `AUTHENTICATION_REQUIRED` | 401 | token ausente/inválido |
| `PERMISSION_DENIED` | 403 | sem `finance:reverse_payment` (mesmo com `finance:write`) |
| `FINANCE_SCOPE_DENIED` | 403 | coerência de empresa/contexto quando aplicável (segue padrão das rotas existentes) |
| `FINANCE_REFERENCE_NOT_FOUND` | 404 | payment inexistente, de outro tenant ou fora do escopo restrito do usuário |
| `VALIDATION_ERROR` | 400 | `payment_id` inválido, `Idempotency-Key` ausente/inválida, `reason_code` ausente/fora do domínio, `note` > 500, valor parcial quando não habilitado |
| `IDEMPOTENCY_CONFLICT` | 409 | mesma chave com outro pagamento/motivo/conteúdo |
| `REVERSAL_ALREADY_EXISTS` | 409 | pagamento já estornado integralmente |
| `REVERSAL_EXCEEDS_ORIGINAL` | 409 | soma dos estornos excede a composição original (parcial/corrida) |
| `REVERSAL_NOT_LATEST` | 409 | existe baixa não estornada posterior na mesma parcela (se P5 = LIFO) |
| `REVERSAL_CASH_SESSION_IN_BATCH` | 409 | pagamento em dinheiro de sessão em lote ativo (se P4 confirmar) |
| `FINANCE_SCOPE_UNAVAILABLE` | 503 | escopo financeiro não resolvido (fail-closed) |
| `FINANCE_UNAVAILABLE` | 503 | repositório/serviço indisponível |

### 7.2 Leituras afetadas (aditivas)

- `GET /v1/finance/titles/{id}/settlements`: item ganha `reversal` (objeto
  anulável com `reversal_id`, `reversed_at`, `reason_code`,
  `payment_amount_reversed_cents`, `principal_restored_cents`). Campos
  existentes preservam nome e significado original da baixa.
- `GET /v1/finance/payments/{id}` (e lista da F2): inclui estado/resumo do
  estorno, `reversed_cents`, `reversed_at`, `reason_code`, `reversal_id`;
  pagamento não estornado tem `reversal: null`. `paid_cents`, `balance_cents`,
  `total_paid_cents` e `charges_paid_cents` do título/parcela passam a ser
  líquidos de estornos conforme §4.2, com teste que prove que título, parcela,
  histórico e pagamento concordam.
- `POST /v1/finance/payments` original continua com o mesmo comportamento e
  resposta; não muda por causa do estorno.

## 8. Migração forward-only e implantação

Quando §9 for decidido e o código for autorizado:

1. Migration `0077_finance_payment_reversal.sql` (0076 foi consumido pela
   fatia de Pagamentos antes desta — nunca editar 0003, 0059, 0060, 0064,
   0075, 0076 etc.).
   Conteúdo:
   - `INSERT` dos valores do domínio `finance_reversal_reason` em
     `identity.domain_value` (idempotente);
   - `CREATE TABLE finance.payment_reversal` com FKs compostas e CHECKs de §1.1;
   - `ENABLE ROW LEVEL SECURITY` + policy de tenant;
   - `GRANT SELECT, INSERT` para `amparius_app` e gatilho append-only
     `finance.reject_mutation()`;
   - `CREATE TRIGGER payment_reversal_validate` chamando
     `finance.validate_payment_reversal()` (consistência/teto/saldos sob lock);
   - `CREATE OR REPLACE FUNCTION finance.validate_payment_balance()` com o
     saldo líquido de §4.3;
   - índices de §1.1 e, se a listagem de pagamentos ainda não os tiver, índice
     `finance.payment (tenant_id, paid_at, id)`;
   - concessão da permissão `finance:reverse_payment` a `owner`/`admin`
     (`CREATE OR REPLACE identity.seed_rbac_groups` no padrão da 0064 e
     backfill idempotente dos tenants), além de `auth.PermissionFinanceReversePayment`
     na matriz de papéis do código;
   - bloco `-- +goose Down` reverter na ordem inversa (gatilho/função, tabela,
     domínio, permissão), sem tocar dados de `payment`/`settlement`.
2. Nenhum backfill é necessário: não existe histórico de estorno anterior,
   todos os pagamentos existentes começam não estornados.
3. Sequência de publicação: migration → API → web. A aba antiga "Pagamentos"
   não chama rede enquanto `coming_soon`; campos novos em settlements são
   aditivos. A rota de estorno só é liberada com permissão semeada e guia
   atualizado (definição de pronto AGENTS.md §9).
4. Rollback: correção futura de schema é nova migration forward-only. O `Down`
   existe para desenvolvimento; em produção, não derrubar a tabela com estornos
   gravados (perda de trilha). A rota pode ser desabilitada por flag de
   implantação sem perder dados.

## 9. Decisões pendentes (Ronaldo) — bloco separado

Nenhuma das regras abaixo é inventada por este ADR. Cada uma tem default
recomendado para destravar a F2 se Ronaldo não decidir em contrário; a escolha
diferente muda contrato/código antes do início da fatia.

| # | Decisão | Por que precisa ser de Ronaldo | Default recomendado | Impacto se decidir diferente |
| --- | --- | --- | --- | --- |
| **P1** | Estorno **parcial** é permitido na F2? | Política financeira de produto; parcial exige definir como o valor se divide entre principal, multa, juros e desconto e como reabre saldo/encargos. | **Não na F2:** somente estorno integral de um pagamento por chamada. O modelo já aceita múltiplas linhas com teto (soma ≤ original) para o futuro; contrato/UI só expõem o integral. | Se permitir parcial: definir alocação (ex.: proporcional ou encargos primeiro), ativar `amount_cents`/componentes no corpo, testes de teto e UI de valor; a migration pode ficar igual. |
| **P2** | Formato do motivo: código controlado + nota opcional ou texto livre? | Auditoria sem PII e relatórios por motivo; texto livre pode virar PII e não é filtrável. | `reason_code` obrigatório do domínio controlado (`duplicidade`, `valor_incorreto`, `forma_incorreta`, `conta_incorreta`, `erro_operacional`, `solicitacao_cliente`, `outro`) + `note` opcional ≤ 500 caracteres, nunca em log/evento/auditoria. | Texto livre obrigatório amplia risco LGPD e exige política de retenção/redação; código único reduz informação ao operador; lista de códigos pode ser ampliada por nova migration. |
| **P3** | Quem pode estornar e há segregação/segunda aprovação? | "Somente perfil autorizado" do cartão #284 precisa de nome; segregação/autoestorno mexe em permissionamento e pode exigir guardar autor original da baixa (hoje `payment` não tem `created_by`). | Permissão própria `finance:reverse_payment` (semeada em owner/admin, concedível a grupo), sem segundo aprovador e sem bloquear o autor da baixa; autor e instante sempre gravados. | Se exigir que quem baixou não estorne: adicionar `payment.created_by` (nullable, backfill impossível para legado sem auditoria) e gatilho; se exigir aprovação acima de alçada: novo `kind` em `finance.approval` + estado de pedido + UI. |
| **P4** | Efeito do estorno em baixa **em dinheiro** vinculada a sessão de caixa fechada ou em lote? | Envolve custódia/dinheiro que já foi contado; a sessão fechada é foto histórica e lote importado é imutável (ADR 0058 §6). | Sessão aberta: esperado líquido do estorno (baixa sai da soma por método). Sessão fechada (sem lote ativo): estorno permitido, snapshot congelado, sem `cash_movement` automático; saída física do dinheiro vira movimento `out` manual em sessão aberta. Sessão em lote ativo (`released_at IS NULL`): bloquear com `409 REVERSAL_CASH_SESSION_IN_BATCH` até cancelar o lote. | Bloquear sempre sessão fechada impede corrigir baixa antiga; permitir alterar lote importado fere imutabilidade do lote; gerar movimento automático exige definir sessão de destino e operador. |
| **P5** | Ordem dos estornos e recálculo de encargos: só a baixa mais recente ou qualquer baixa? | O cálculo de multa/juros depende do encadeamento `paid_at` dos settlements (`interest_from`, multa paga uma vez); estornar baixa antiga com posterior não estornada reabre recálculo. | **Só a última baixa efetiva não estornada da parcela** (ordem reversa/LIFO); com baixa posterior não estornada, responder `409 REVERSAL_NOT_LATEST`; próximo cálculo ignora o settlement estornado. | Permitir qualquer ordem exige especificar a recomputação de multa/juros/desconto e provavelmente recriar encargos das baixas posteriores; escopo maior que a F2. |
| **P6** | Estorno pode ter **data retroativa** informada pelo operador? | Data operacional retroativa é política de competência/lançamentos retroativos (decisão 10/12 item 6; cartão pQY29biJ, F7). | `reversed_at` = instante do servidor (UTC), registrado uma vez; sem data manual na F2. A borda converte para data civil de `America/Sao_Paulo` só na apresentação/filtro. | Se aceitar data informada: campo opcional no corpo, validação de futuro/ordem, regra de competência e relatório de retroativos na F7; não bloqueia a F2 com default. |

## 10. Critérios de aceite (backend, dados e UI)

- **REV-01 (integral com encargos):** parcela de R$ 1.000,00 quitada com
  `payment_amount = R$ 1.030,00` (`penalty_paid 20,00`, `interest_paid 10,00`,
  `principal_paid 1000,00`) → estorno devolve `payment_amount_reversed_cents =
  103000`, componentes 2000/1000/100000, `principal_restored_cents = 100000`,
  status `open`, saldo R$ 1.000,00; `finance.payment` e `finance.settlement`
  originais continuam com os mesmos valores e `UPDATE`/`DELETE` seguem
  bloqueados.
- **REV-02 (parcial e desconto):** título com parcelas pagas parcialmente
  (R$ 400,00 + R$ 600,00): estornar a última devolve saldo R$ 600,00 e status
  `partially_paid`; estornar a primeira na sequência devolve saldo R$ 1.000,00 e
  `open`. Parcela quitada com desconto no vencimento (R$ 950,00 pagos +
  R$ 50,00 `principal_written_off`) → estorno restaura saldo R$ 1.000,00 com
  `written_off_reversed_cents = 5000`, `principal_restored_cents = 100000`,
  `payment_amount_reversed_cents = 95000`.
- **REV-03 (nova baixa após estorno):** após REV-01, nova baixa de R$ 1.000,00
  é aceita (gatilho de saldo líquido), grava novo `payment`/`settlement`,
  parcela e título voltam a `paid`; a chave idempotente do pagamento original
  repetida ainda devolve o pagamento original sem duplicar.
- **REV-04 (idempotência/concorrência):** repetir o estorno com a mesma
  `Idempotency-Key` e mesmo corpo devolve `201` com o mesmo `id`, sem nova
  linha, novo `audit.log` ou novo evento; mesma chave com outro `payment_id`/
  `reason_code` → `409 IDEMPOTENCY_CONFLICT`; duas requisições concorrentes com
  chaves diferentes no mesmo pagamento → exatamente uma `201`, a outra `409
  REVERSAL_ALREADY_EXISTS`/`REVERSAL_EXCEEDS_ORIGINAL`, uma única linha.
- **REV-05 (permissão e escopo):** usuário com `finance:write` sem
  `finance:reverse_payment` → `403 PERMISSION_DENIED` sem efeito; com a
  permissão e motivo válido → `201`; usuário restrito tentando pagamento de
  outro CNPJ ou legado sem CNPJ → `404 FINANCE_REFERENCE_NOT_FOUND`; global
  acessa legado; escopo não resolvido → `503 FINANCE_SCOPE_UNAVAILABLE`;
  pagamento de outro tenant → `404` sem vazar existência.
- **REV-06 (validação):** `Idempotency-Key` ausente/vazia/>200,
  `reason_code` ausente/fora do domínio, `note` > 500 e campo parcial enquanto
  P1 não habilitar → `400 VALIDATION_ERROR` sem gravar estorno, auditoria ou
  evento.
- **REV-07 (trilha):** linha em `finance.payment_reversal` com
  `reversed_by` = usuário do principal, `reversed_at` UTC, vínculo ao
  `payment` e `settlement` corretos, saldos antes/depois coerentes; exatamente
  uma entrada `audit.log` com `action = finance.payment.reversed` e detalhe sem
  PII/`note`; exatamente um evento `finance.payment.reversed` v1 na outbox com
  chave `finance.payment.reversed:<reversal_id>` e payload sem PII/`note`;
  `UPDATE`/`DELETE` em `payment_reversal` falham; logs não contêm `note`.
- **REV-08 (caixa):** payment `cash` vinculado a sessão aberta: após estorno,
  `GET /cash-sessions/{id}`/reconciliação reduzem `expected_amount_cents` e
  `payments_by_method_cents.cash` em `payment_amount_reversed_cents`, sem criar
  `cash_movement`; sessão fechada mantém `expected/counted/difference`
  persistidos inalterados; pagamento em sessão com lote ativo → `409
  REVERSAL_CASH_SESSION_IN_BATCH` (se P4 default); sessão fechada fora de lote
  estorna e não altera snapshot.
- **REV-09 (encargos/ordem):** com regra vigente, após estorno da última baixa
  e nova baixa, o cálculo parte do saldo restaurado e ignora o settlement
  estornado; com baixa posterior não estornada na mesma parcela → `409
  REVERSAL_NOT_LATEST` (se P5 default). Sem regra vigente, encargos continuam
  zero e `rule_id = null`.
- **REV-10 (leituras e contrato):** `GET /titles/{id}/settlements` traz
  `reversal` anulável e não altera os valores originais; `GET
  /titles/{id}`/`/installments` e `GET /payments/{id}` mostram saldo/status/
  totais líquidos coerentes com o recibo; pagamento não estornado tem
  `reversal: null`; título/parcela/histórico/pagamento concordam no mesmo
  fixture.
- **REV-11 (RLS/FK):** tenant B não lê nem estorna payment do tenant A; inserir
  `payment_reversal` com `payment_id`/`installment_id`/`settlement_id` de outro
  tenant falha na FK composta; RLS isola `payment_reversal`; nenhum `JOIN`
  entre schemas no código da fatia.
- **REV-12 (offline/UI):** tela de estorno indisponível offline (aviso, sem
  fila de relay); botão/ação só para quem tem `finance:reverse_payment` (ou
  desabilitado com explicação, conforme padrão aceito no F1); diálogo exige
  motivo, mostra valor e efeito antes de confirmar; sucesso atualiza detalhe/
  histórico/saldo sem recarregar a página inteira; 401/403/404/409/503
  traduzidos por código; teclado/foco; chaves pt-BR (es-419 como débito
  congelado da decisão 10/12); `screenId`/`helpId` registrados e bundle dentro
  do teto.

## 11. Consequências

**Positivas**

- Corrige baixa errada sem quebrar append-only de `payment`/`settlement`: a
  baixa original continua auditável e o estorno tem trilha própria completa
  (autor, motivo, vínculo, componentes, saldos).
- Uma definição única de saldo líquido alinha título, parcela, histórico,
  caixa, fluxo projetado e CSV.
- Permissão separada e motivo controlado atendem ao cartão #284 e à decisão de
  10/12/2026 sem criar texto livre em auditoria.

**Negativas e custos**

- Nova tabela, gatilhos, migration forward-only e mudança em consultas de
  saldo/caixa; a fatia de dados precisa revisar grants, índices, RLS e
  concorrência sob lock.
- O modelo atual tem divergência de saldo (`payment.amount` em leituras versus
  `principal_amount` no gatilho/status); a fatia do estorno precisa corrigir ou
  a conta líquida fica inconsistente. Tratar como pré-requisito testado, não
  como refactor paralelo.
- Pagamento legado sem settlement precisa de caminho próprio (tudo principal).
- Estorno parcial e estorno de baixa antiga com encargos ficam bloqueados até
  decisão (P1/P5); se Ronaldo quiser ambos na F2, a fatia cresce e exige regra
  de alocação/recomposição.

**Emendas e impactos em documentos**

- **ADR 0058:** a dívida L10 ("estorno fora desta fatia") passa a ser
  endereçada por este ADR; invariantes de append-only e `payment.amount > 0`
  permanecem. Não é necessário editar o 0058 além de registrar a referência na
  próxima revisão.
- **ADR 0056:** nova permissão `finance:reverse_payment` entra na matriz e na
  semente de RBAC.
- **DER v0.9 → próxima versão:** incluir `finance.payment_reversal` e o
  domínio `finance_reversal_reason`; nenhuma mudança de coluna em
  `payment`/`settlement`.
- **Contratos:** `finance-titles-payments-v1.md` ganha a rota de estorno, os
  campos aditivos de `reversal` e a semântica líquida de saldo/totais;
  `outbox-event-v1.md` ganha `finance.payment.reversed` v1.
- **Ajuda (ADR 0057):** nova página/atualização `erp-financeiro-pagamentos`
  (hoje planejada sem página), menção ao estorno em `erp-financeiro-parcelas` e
  `erp-financeiro-contas-a-receber`/`contas-a-pagar`, `help-coverage.json`,
  `screens.js`, `help-panel.js`, `docs/userguide/README.md` e
  `index-version.txt`; detalhe na fatia de UI.

## 12. Verificação desta entrega

- Lidos: ADR 0058 (íntegro, inclusive §15 L10 e ACs), contrato
  `finance-titles-payments-v1.md`, ADR 0054 (padrão de auditoria/idempotência),
  `docs/plans/financeiro-fila-2026-12-14.md`, `docs/design/financeiro-mapa-funcional.md`,
  `docs/design/financeiro-decisoes-2026-12-10.md`, pareceres de hml F0/F1,
  código `internal/modules/finance/{settlement.go,settlement_repository.go,settlement_http.go,production_http.go,repository.go,approval_repository.go,approval_http.go,scope.go,cash_session.go,cash_batch.go}`,
  migrations `0003`, `0059`, `0060`, `0062`, `0064`, `0075`, e o client web
  `web/staging/app/src/modules/financeiro/{tabs.js,index.js,TitleDetail.jsx,SettlementDialog.jsx,PayablePanel.js,TitlesTable.jsx,ApprovalQueue.jsx,title-settlement.js}`.
- Nenhum código, migração, contrato ou teste alterado; sem commit.
- Não verificado: não rodei testes/migration (não há implementação); não medi
  bundle; não há prova em hml desta fatia. O estado atual de hml citado é o dos
  pareceres de 14/12/2026 já registrados no repositório.

## 13. Rework pós-reprovação do backend (14/12/2026)

O Analista de Sistemas reprovou o backend em
`docs/qa/f2-estorno-284-backend-parecer-2026-12-14.md`. Lacunas corrigidas,
todas com teste que reproduz a sonda do parecer (`reversal_qa284_test.go`):

- **P1 encargos após estorno:** bug real de correlação SQL em
  `settlement_repository.go` (subquery `NOT EXISTS` contra
  `finance.payment_reversal` sem alias/qualificação da tabela externa, sempre
  avaliando `true`); corrigido com alias `s` e qualificação completa em
  `PreviewInstallmentSettlement` e `SettleInstallment`.
- **P1 integridade no banco:** gatilho/CHECKs de `finance.payment_reversal`
  mantidos sob o lock da parcela; autoria (`reversed_by`) obrigatória
  confirmada por teste.
- **P2 LIFO:** gap real de completude em `reversal.go` — pagamento legado sem
  `finance.settlement` retornava `ErrNotFound`; corrigido com composição
  sintética (`PaymentAmountCents`/`PrincipalPaidCents` do `payment`, demais
  campos zero) quando a busca do settlement é `pgx.ErrNoRows`.
- **P2 idempotência:** confirmado correto (limite de 500 runas, não bytes;
  replay com nota alterada → `409 IDEMPOTENCY_CONFLICT`).
- **P2 caixa/lote e P2 gatilho da nova baixa:** confirmados corretos por
  teste de corrida sob o lock de `finance.cash_session` (ver nota de
  metodologia abaixo).
- **P2 borda/evento:** rota de estorno no allowlist do Caddy confirmada
  (`deploy/staging/Caddyfile` + `caddy-finance-allowlist.test.mjs`, 42/42
  testes passando, incluindo o bloco de reversal).
- **P3 backfill:** sem alteração adicional nesta rodada (fora das lacunas que
  exigiram correção de código; backfill idempotente já revisado em rework
  anterior).

Nota de metodologia: dois dos testes de corrida inicialmente "falharam" por
modelagem incorreta da invariante esperada, não por bug de produto — a
corrida LIFO pode legitimamente ter sucesso no estorno da baixa mais antiga
se o estorno da mais nova comitar primeiro (cascata), e a inclusão de sessão
em lote pode suceder após um estorno legítimo da mesma sessão. As asserções
dos testes foram corrigidas para provar a invariante real (serialização pelo
lock, ordem de `reversed_at` vs. `created_at` do item de lote), não a
suposição inicial de exclusão mútua.

Evidência: `go build ./...` e `go vet ./...` limpos; suíte completa de
`internal/modules/finance` (`go test -count=1 -p 1`) verde; allowlist do
Caddy (`node --test`) 42/42. Sem commit/push/deploy.

## 14. Rework pós-reteste r2 (14/12/2026)

O reteste do Analista
(`docs/qa/f2-estorno-284-backend-parecer-r2-2026-12-14.md`) reprovou o backend
em itens ainda abertos. Correções, cada uma com sonda em
`internal/modules/finance/reversal_r2_test.go` (e ajustes em
`reversal_qa284_test.go`/`reversal_http_test.go`):

- **P1 integridade/autoria no banco:** gatilho
  `finance.validate_payment_reversal_integrity` agora valida (sob o lock da
  parcela) os componentes contra a composição original, `settlement_id`
  obrigatório/null-safe conforme existência de settlement, `company_id`
  null-safe (`IS DISTINCT FROM`, incluindo título legado sem CNPJ) e
  `principal_before`/`principal_after` contra o saldo líquido da fórmula única;
  excesso, parcial, autor nulo, componente omitido e saldo/settlement/empresa
  inventados foram testados com a role `amparius_app` sem superuser/bypass RLS.
  Teste de autoria do repositório passou a exigir `ErrInvalidReasonCode` e
  zero linhas persistidas.
- **P2 LIFO:** `TestReversePayment_QA284_RaceLIFO` passou a exigir sucesso da
  baixa mais nova e resultado restrito da antiga, com contagem persistida;
  `TestReversePayment_R2_LIFOComBaixaEmTransito` cobre os dois vencedores com
  barreira na transação da nova baixa (lock da parcela) e valores persistidos.
- **P2 idempotência:** checagem de já estornado movida para depois do lock da
  parcela em `reversal.go`; teste com duas chaves distintas concorrentes sob
  lock controlado prova exatamente um estorno/auditoria/evento e
  `REVERSAL_ALREADY_EXISTS` no perdedor.
- **P2 caixa/lote:** `CreateCashBatch` trava as sessões em ordem estável de
  UUID antes de qualquer cálculo, `insertCashBatchItem` e `recalcCashBatchTx`
  (e os caminhos de contagem/fechamento) adquirem o lock antes de carregar
  totais; teste com barreira cobre lote vencedor e estorno vencedor com valores
  persistidos de item, total e linha Pix.
- **P2 trilha/resposta/docs:** auditoria ganhou `reversal_id` e `settlement_id`;
  evento ganhou `settlement_id`, `direction` e `reversed_by`; resposta HTTP
  passou a incluir `settlement_id` (null no legado); contrato, ADR, contrato de
  outbox e mapa F2 foram alinhados (testes de chaves e ausência da nota em
  audit/outbox/resposta; ausência em logs de ponta a ponta segue pendente de
  evidência em ambiente publicado).
- **Docs:** mapa F2 consolidado como P1–P6 aprovadas no ADR 0066; evidência de
  HML fica para depois dos bloqueantes.

Evidência r2: PostgreSQL 16.16 descartável (porta 55441, goose up desde a 0001
até a 0077, `amparius_app` NOSUPERUSER/NOBYPASSRLS); `go build ./...`,
`go vet ./...`, suíte `internal/modules/finance`, testes novos, P3 da 0077 e
allowlist do Caddy verdes. Sem commit/push/deploy.

## 15. Rework pós-reteste r3 (14/12/2026)

O terceiro parecer (`docs/qa/f2-estorno-284-backend-parecer-r3-2026-12-14.md`)
apontou dois bloqueantes de concorrência, corrigidos com testes de corrida no
caminho real em `internal/modules/finance/reversal_r2_test.go`:

- **P2 ordem de locks baixa×estorno no mesmo caixa:** `ReversePayment` passou a
  adquirir `FOR UPDATE` na sessão de caixa antes do lock da parcela, mesma
  ordem da baixa (`SettleInstallment`: sessão `FOR SHARE` → parcela), mantendo a
  sonda de lote ativo sob o lock. `TestReversePayment_R3_OrdemLocksBaixaEEstornoMesmoCaixa`
  prova os dois vencedores em parcela e sessão aberta com baixa real, sem
  `40P01`, LIFO (`ErrReversalNotLatest`) e saldos/status coerentes.
- **P2 status do título em estornos concorrentes:** `ReversePayment` trava a
  linha do título (`FOR UPDATE`) antes de atualizar a parcela e reler o
  agregado, serializando o cálculo e o `UPDATE` do título. O teste
  `TestReversePayment_R3_StatusTituloEstornosConcorrentes` segura a linha do
  título, libera dois estornos em parcelas distintas e exige 2 estornos,
  2 parcelas `open`, saldo integral R$ 1.000,00, pago zero e título `open`.
- **P3 testes:** barreira atrelada ao PID do bloqueador (fecho transitivo via
  `pg_blocking_pids`), timeout de 5 s, rollback do bloqueador em cleanup,
  espera de goroutines em cleanup e sentinela do cenário LIFO com `select`
  (sem `<-inserted` indefinido).

Evidência r3: PostgreSQL 16.16 descartável (porta 55441, goose up desde a 0001
até a 0077, `amparius_app` NOSUPERUSER/NOBYPASSRLS); `go build ./...`,
`go vet ./...`, suíte `internal/modules/finance`, P3 da 0077, allowlist do
Caddy e `HELP_OK` verdes. Sem commit/push/deploy.
