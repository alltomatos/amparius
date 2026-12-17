# Contrato HTTP financeiro v1 — contas bancárias (#274)

Status: **contrato v4 aprovado e implementado no backend (Go A + Go B),
16/12/2026.** A fatia Go A (`721c456`) entregou `POST/GET /v1/finance/bank-accounts`,
migration `0082` e preflight; a fatia Go B entregou projeção autorizada/
filtrada/limitada, migration `0083`, baixa/AP com `bank_account_id`, replay
cross-route e lock canônico `payment-release`. A UI/client web segue em fatia
própria. Revisão v4 aplica os 2 P2 de AP do parecer do Analista e as
decisões do Analista/Líder de 16/12/2026: ordem AP pagamento existente →
pedido de aprovação existente → guardas de pedido novo → teto/escrita, fronteira
transacional única com lock canônico `payment-release`, adendo à ADR 0058
"Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP" (referenciando
§§1, 3, 7, 8 e 10), migration `0083` com FK composta provada via API e em
insert direto, e remediação manual de saldos legados como follow-up (preflight
read-only antes da HML). Desenho em
[financeiro-274-contas-bancarias.md](../design/financeiro-274-contas-bancarias.md).
Base `/v1`. Todas as rotas exigem `Authorization: Bearer <token>`; tenant e
empresa vêm do principal autenticado, nunca de cabeçalho. O tenant é aplicado
pela RLS de `finance.bank_account` (`0003`, somente por tenant); a empresa é
resolvida em código e filtrada explicitamente nas consultas. Nenhuma função
`SECURITY DEFINER`, nenhum `JOIN` com `identity`, nenhuma mudança em
`audit.normalizeEntry`.

O saldo inicial é **informado manualmente** no cadastro da conta; não há
extrato, OFX/CNAB, conciliação bancária, remessa/retorno, transferência nem
iniciação de pagamento nesta fatia (#99 permanece adiado).

## Escopo financeiro e permissões (comum às rotas)

- Rotas registradas com `ResolveFinanceScopeForTarget` (`cmd/api/main.go`):
  `GET/POST /v1/finance/bank-accounts` e `GET /v1/finance/cash-flow`. A
  empresa-alvo vem da query/corpo e pode diferir da empresa ativa; a
  autorização do alvo é feita no repositório, como em
  `GET /v1/finance/cost-centers` (#273).
- Ordem de resolução da empresa-alvo (lista, criação e projeção):
  1. escopo financeiro resolvido; ausente → `503
     FINANCE_SCOPE_UNAVAILABLE`;
  2. empresa fora do escopo financeiro restrito → `404
     FINANCE_REFERENCE_NOT_FOUND`, opaco e indistinguível de inexistente;
  3. empresa inexistente no tenant ou de outro tenant (inclusive com escopo
     global, que aceita qualquer UUID) → o mesmo `404
     FINANCE_REFERENCE_NOT_FOUND`, confirmado pelo resolvedor público do
     Identity (`CompanyBelongsToTenant`);
  4. empresa existente no tenant e no escopo, mas sem a permissão efetiva
     pedida na **empresa-alvo** (`ListEffectivePermissions`,
     `RecordScopeAll`) → `403 FINANCE_SCOPE_DENIED`;
  5. autorizado → leitura/escrita.
- Sem a permissão da rota na empresa ativa → `403 PERMISSION_DENIED`
  (middleware padrão).
- Escrita cross-company com empresa ativa diferente **não existe**: a conta é
  criada sempre na empresa ativa (`principal.CompanyID = app.company_id`);
  divergência → `409 FINANCE_COMPANY_MISMATCH` (§POST).

## Limite monetário (novo, comum)

Constante de contrato: **`MAX_FINANCE_AMOUNT_CENTS = 999999999999999`**
(15 dígitos; R$ 9.999.999.999.999,99 ≈ R$ 10 trilhões). É menor que
`Number.MAX_SAFE_INTEGER` (9.007.199.254.740.991), garantindo round-trip
exato em JSON/JavaScript, e menor que o máximo de `numeric(18,2)`.

- `opening_balance_cents` aceita `0 <= valor <= 999999999999999`; valor acima,
  negativo ou não inteiro → `400 VALIDATION_ERROR` (validação de entrada da
  criação).
- **Saldo legado acima do limite na leitura:** o teto vale na criação, mas
  linhas legadas `numeric(18,2)` podem exceder o limite seguro. Antes de
  devolver dados, `GET /v1/finance/bank-accounts` e `GET /v1/finance/cash-flow`
  verificam em `numeric` se existe conta da empresa-alvo com
  `opening_balance * 100 > 999999999999999` (qualquer status/kind/data); se
  existir, respondem **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem corpo
  parcial (sem `items`, `bank_opening_balance_excluded`, `entries` ou saldos)
  e sem arredondar/truncar. O navegador recebe valor exato (BigInt) dentro do
  limite ou o erro documentado, nunca valor parcial.
- A projeção de caixa calcula toda a aritmética agregada (saldo inicial,
  caixa aberto, lançamentos, saldo diário e saldo final) em inteiro verificado
  (sem `float` e sem wrap de `int64`). Qualquer intermediário ou saída fora de
  `[-999999999999999, +999999999999999]` falha com **`409
  FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem arredondar e sem devolver corpo
  parcial. `422` não é usado neste contrato.

## `POST /v1/finance/bank-accounts`

Exige `finance:write` e o cabeçalho `Idempotency-Key` (1 a 200 runas; ausente,
vazia ou acima de 200 → `400 VALIDATION_ERROR` antes de ler o corpo). Cria uma
conta bancária na empresa ativa da sessão.

Corpo JSON estrito (campos desconhecidos → `400 VALIDATION_ERROR`):

```json
{
  "company_id": "<uuid>",
  "name": "Conta corrente matriz",
  "kind": "checking",
  "bank_code": "001",
  "branch": "1234",
  "account_number": "56789-0",
  "opening_balance_cents": 250000,
  "opening_balance_at": "2026-12-16"
}
```

| Campo | Obrigatório | Regra |
| --- | --- | --- |
| `company_id` | sim | UUID não nulo. Deve existir no tenant, estar no escopo financeiro, ter `finance:write` efetivo na empresa-alvo e ser **igual à empresa ativa** da sessão. |
| `name` | sim | Texto após trim, 1..120 runas, sem NUL. |
| `kind` | sim | `checking` (conta corrente) ou `savings` (poupança). `cash` é valor legado do domínio e é recusado com `400 VALIDATION_ERROR` nesta criação. |
| `bank_code` | não | Texto 1..10, sem NUL; trim, vazio/nulo vira `null`; preserva zeros à esquerda; sem validação contra lista de bancos. |
| `branch` | não | Texto 1..20, sem NUL; trim, vazio/nulo vira `null`. |
| `account_number` | não | Texto 1..30, sem NUL; trim, vazio/nulo vira `null`; letras/dígito fazem parte do texto; sem validação de dígito verificador. |
| `opening_balance_cents` | sim | Inteiro em centavos, `0 <= valor <= 999999999999999` (ver Limite monetário). `0` é válido; negativo/não inteiro/acima → `400`. |
| `opening_balance_at` | sim | Data civil `AAAA-MM-DD` válida. Pode ser passada, hoje ou futura. |

O servidor grava `status='active'`, `version=1`, `tenant_id` do principal,
`company_id` da empresa ativa e `idempotency_key` do cabeçalho; `status`,
`version`, `tenant_id` e `idempotency_key` nunca vêm do corpo.
`bank_code`, `branch` e `account_number` são gravados com `trim` (vazio →
`NULL`). Negativo é proibido pelo `CHECK (opening_balance >= 0)` vigente.

**Ordem de verificação (antes de qualquer escrita):**

1. cabeçalho e corpo válidos (`400 VALIDATION_ERROR`);
2. escopo financeiro resolvido (`503` se ausente);
3. `company_id` fora do escopo restrito → `404 FINANCE_REFERENCE_NOT_FOUND`;
4. `CompanyBelongsToTenant` falso (inexistente/outro tenant) → `404
   FINANCE_REFERENCE_NOT_FOUND`;
5. empresa no escopo sem `finance:write` efetivo na empresa-alvo → `403
   FINANCE_SCOPE_DENIED`;
6. `company_id` diferente da empresa ativa → `409 FINANCE_COMPANY_MISMATCH`
   com `details.company_id = <company_id do corpo>` (a UI orienta trocar a
   empresa ativa); nada é gravado;
7. idempotência (transação com lock por `tenant_id + Idempotency-Key`, mesmo
   padrão de `POST /finance/titles`): chave existente no tenant com o mesmo
   corpo → `200 OK` com a conta existente, sem nova gravação nem nova
   auditoria; mesma chave com corpo divergente (qualquer campo, inclusive
   `company_id`) → `409 IDEMPOTENCY_CONFLICT`;
8. chave nova → **duplicidade**: se `bank_code`, `branch` e `account_number`
   estiverem todos presentes (não nulos/vazios após trim), adquire lock pela
   tupla normalizada `(tenant_id, company_id, bank_code, branch,
   account_number)`, consulta `finance.bank_account` (inclusive linhas legadas
   com `idempotency_key NULL`) com **a mesma semântica de trim e vazio→null**
   usada no lock e nas expressões do índice
   (`NULLIF(btrim(campo), '')`, comparação textual, zeros à esquerda
   preservados) e, se existir conta com a mesma tupla normalizada na empresa,
   responde `409 BANK_ACCOUNT_DUPLICATE` sem inserir nem auditar. Identificador
   bancário completo = `(bank_code, branch, account_number)`; banco diferente
   com mesma agência/número não é duplicata; tupla com campo ausente/vazio não
   é bloqueada (limitação documentada). O índice único parcial
   `bank_account_creation_identifier_uq` (só linhas com `idempotency_key`
   preenchida; expressões `NULLIF(btrim(...),'')`) é defesa de concorrência.
   Duas requisições concorrentes com chaves diferentes e o mesmo identificador
   criam exatamente uma conta e exatamente uma linha de auditoria.
9. chave nova e sem duplicidade → `INSERT` (`status='active'`, `version=1`) +
   auditoria na mesma transação → `201 Created`.

Requisições concorrentes com a mesma chave e o mesmo corpo resultam em uma
única conta; com corpos divergentes, uma vence e a outra recebe `409
IDEMPOTENCY_CONFLICT`. A chave é única **por tenant** (índice parcial
`bank_account_tenant_idempotency_uq`, migration `0082`); a mesma chave em
outro tenant é independente. Duas requisições concorrentes com chaves
diferentes e o mesmo identificador completo resultam em uma conta e um `409
BANK_ACCOUNT_DUPLICATE`.

**Resposta `201 Created` (ou `200 OK` no replay):**

```json
{
  "id": "<uuid>",
  "company_id": "<uuid>",
  "name": "Conta corrente matriz",
  "kind": "checking",
  "bank_code": "001",
  "branch": "1234",
  "account_number": "56789-0",
  "status": "active",
  "opening_balance_cents": 250000,
  "opening_balance_at": "2026-12-16",
  "version": 1,
  "idempotency_key": "<chave>"
}
```

`bank_code`, `branch`, `account_number` e `opening_balance_at` podem ser
`null` (os três primeiros quando omitidos; `opening_balance_at` só em legado,
nunca em conta criada por esta rota).

**Auditoria (payload explícito, sem `name`/dados bancários):** exatamente uma
linha por criação efetiva em `audit.log`: `action='finance.bank_account.created'`,
`resource_type='finance.bank_account'`, `resource_id` = id da conta,
`outcome='success'`, `actor_user_id` = principal, `company_id` = empresa ativa
(= empresa da conta; invariante de `normalizeEntry` inalterada), `detail`:

```json
{
  "tenant_id": "<uuid>",
  "bank_account_id": "<uuid>",
  "company_id": "<uuid>",
  "kind": "checking",
  "status": "active",
  "opening_balance_cents": 250000,
  "opening_balance_at": "2026-12-16",
  "bank_identifier_complete": true
}
```

**Somente** chaves permitidas por `audit.ValidateDetail`: IDs, códigos
controlados, valor monetário e data; **não** contém `name`, `bank_code`,
`branch`, `account_number`, `before`/`after` com texto livre. A auditoria é
gravada na mesma transação da conta: falha forçada de auditoria faz rollback e
não deixa conta. Replays, conflitos e recusas não gravam linha. Retenção de 5
anos (`financeAuditRetention`).

**Observabilidade:** contador de mutações
`amparius_finance_bank_account_mutations_total{action="created"}` apenas na
criação efetiva; log estruturado somente com IDs (tenant/empresa/conta) e
resultado, nunca nome, número de conta/agência ou saldo.

## `GET /v1/finance/bank-accounts`

Exige `finance:read`. Lista as contas bancárias de uma empresa do escopo
financeiro.

Query:

| Parâmetro | Regra |
| --- | --- |
| `company_id` | **Obrigatório**, UUID não nulo. Ausente/inválido → `400 VALIDATION_ERROR`. |
| `status` | Opcional: `active` ou `inactive`. Ausente devolve ambos. Outro valor → `400 VALIDATION_ERROR`. |
| `limit` | Opcional, padrão 50, entre 1 e 100. Inválido → `400 VALIDATION_ERROR`. |
| `offset` | Opcional, padrão 0, `>= 0`. Inválido → `400 VALIDATION_ERROR`. |

**Resolução de escopo/permissão (mesma ordem comum):**

1. `company_id` fora do escopo financeiro restrito → `404
   FINANCE_REFERENCE_NOT_FOUND`;
2. `CompanyBelongsToTenant` falso (inexistente/outro tenant) → `404
   FINANCE_REFERENCE_NOT_FOUND` (mesmo código e formato do caso anterior);
3. empresa existente no tenant e no escopo, sem `finance:read` efetivo na
   empresa-alvo (`RecordScopeAll`) → `403 FINANCE_SCOPE_DENIED`;
4. antes de devolver a página, verifica em `numeric` se existe conta da
   empresa-alvo (`tenant_id`, `company_id`, qualquer status/kind/data) com
   `opening_balance * 100 > 999999999999999` → `409
   FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem `items`/`next_offset` (fail-closed,
   nunca trunca/arredonda saldo legado);
5. autorizado → leitura somente leitura (`WithTenantReadTx`) com
   `WHERE tenant_id=$1 AND company_id=$2` (+ status), sob a RLS de tenant
   existente. Contas legadas com `company_id NULL` não aparecem em nenhuma
   listagem por empresa. Empresa confirmada sem contas → `200` com `items: []`
   e `next_offset: null`.

Ordenação estável: `name, id`. Paginação `limit`/`offset`; `next_offset` é o
próximo deslocamento quando há mais itens, `null` ao fim.

**Resposta `200 OK`:**

```json
{
  "items": [
    {
      "id": "<uuid>",
      "company_id": "<uuid>",
      "name": "Conta corrente matriz",
      "kind": "checking",
      "bank_code": "001",
      "branch": "1234",
      "account_number": "56789-0",
      "status": "active",
      "opening_balance_cents": 250000,
      "opening_balance_at": "2026-12-16",
      "version": 1
    }
  ],
  "next_offset": null
}
```

Sem `company_name`. Contas legadas sem data retornam `opening_balance_at:
null` e continuam listadas (a UI as marca "Sem data — fora da projeção").
Contas legadas com `kind='cash'` são devolvidas com `kind: "cash"` e a UI as
marca como "Caixa (legado)"; não somam na projeção (§ cash-flow).

## Adendo ao `GET /v1/finance/cash-flow` (endpoint existente)

O contrato de projeção da ADR 0058 §7 permanece o mesmo; o saldo bancário é o
**saldo inicial informado manualmente** em `finance.bank_account` (não é
extrato nem saldo conciliado).

### Acesso (novo — mesma fronteira da listagem)

Antes de ler ou retornar qualquer dado da projeção (inclusive IDs, saldos e
datas), a rota resolve a empresa-alvo com a ordem comum:

- empresa fora do escopo restrito, desconhecida no tenant ou de outro tenant →
  `404 FINANCE_REFERENCE_NOT_FOUND` (mesmo envelope opaco);
- empresa existente no tenant e no escopo sem `finance:read` efetivo
  (`RecordScopeAll`) na empresa-alvo → `403 FINANCE_SCOPE_DENIED` (corpo só
  com o erro, sem dados da empresa);
- com permissão efetiva → projeção `200`;
- escopo não resolvido → `503 FINANCE_SCOPE_UNAVAILABLE`.

A rota entra em `ResolveFinanceScopeForTarget`. Um usuário global ativo em A
com `finance:read` efetivo apenas em A não recebe a projeção nem metadados de
B.

### Composição e mudanças aditivas

- A soma do saldo inicial de contas bancárias considera apenas contas da
  empresa com `status='active'` **e `kind IN ('checking','savings')`** e
  `opening_balance_at IS NOT NULL AND opening_balance_at <= start_date`, onde
  `start_date` é o dia civil em `America/Sao_Paulo` (inalterado).
- Conta inativa não soma nem gera aviso. Conta ativa `kind='cash'` legada
  **não soma** na projeção automática (decisão do Líder), mesmo com data
  elegível; continua listável/marcada e não entra em
  `bank_opening_balance_excluded` (follow-up de reconciliação do legado).
- Data futura (`opening_balance_at > start_date`) ou sem data
  (`opening_balance_at IS NULL`, legado) fica fora da soma e entra com 0; como
  a projeção é calculada sob demanda, a conta com data futura passa a somar
  automaticamente quando `start_date` alcançar a data.
- Novo campo aditivo `bank_opening_balance_excluded` (array ordenado por
  `bank_account_id`), listando as contas ativas `checking`/`savings` da
  empresa com `opening_balance_cents > 0` que ficaram fora da soma por data:

```json
"bank_opening_balance_excluded": [
  {
    "bank_account_id": "<uuid>",
    "reason": "future_date",
    "opening_balance_cents": 150000,
    "opening_balance_at": "2027-01-15"
  },
  {
    "bank_account_id": "<uuid>",
    "reason": "missing_date",
    "opening_balance_cents": 50000,
    "opening_balance_at": null
  }
]
```

`reason` é `future_date` ou `missing_date`. Contas com saldo zero, inativas,
`kind='cash'`, de outra empresa ou com `company_id NULL` não aparecem.
`opening_balance_cents` (total incluído: caixa aberto + contas elegíveis) e
`bank_balance_available` (`true`) permanecem inalterados; nenhum campo
existente é removido/renomeado e nada é persistido (a projeção continua
somente leitura, AC-20 da ADR 0058).

**Limite monetário/overflow e legado:** antes de montar a resposta, a projeção
verifica em `numeric` se qualquer conta da empresa-alvo (`tenant_id`,
`company_id`, qualquer status/kind/data) tem `opening_balance * 100 >
999999999999999` → **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem corpo parcial
(nem `bank_opening_balance_excluded`, nem saldos/diários). Depois, cada
`amount_cents` de lançamento, o saldo inicial, cada saldo diário e o saldo
final devem caber em `[-999999999999999, +999999999999999]`. A aritmética é
verificada em toda a cadeia; qualquer estouro (inclusive `MAX + MAX` ou
`numeric` do banco acima do limite) devolve o mesmo **`409
FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem wraparound, arredondamento ou JSON
parcial. O corpo do erro não contém IDs/saldos/datas da empresa.

A tela de Fluxo projetado (F4) e o aviso visual ficam para a fatia de UI do
fluxo; o backend entrega e testa o campo nesta fatia.

## Adendo ao `POST /v1/finance/payments` (endpoint existente)

O campo `bank_account_id` continua opcional; o contrato-base de validação de
tenant/escopo/coerência permanece (ver
[finance-titles-payments-v1.md](finance-titles-payments-v1.md)). Mudanças
desta fatia, restritas à **escrita nova**:

- **Conta inativa (decisão do Líder):** escrita nova (`Idempotency-Key` sem
  pagamento existente) com `bank_account_id` de conta `inactive` → **`409
  BANK_ACCOUNT_INACTIVE`**, sem `payment`/`settlement`/auditoria. Aplica-se a
  AR (`SettleInstallment`) e AP (`SettlePayableInstallment`, inclusive
  retomada de aprovação). **Replay idempotente válido** de pagamento já
  gravado cuja conta foi depois desativada continua `201` com o mesmo
  pagamento; corpo divergente → `409 IDEMPOTENCY_CONFLICT`.
- **Título legado sem empresa (decisão do Líder):** escrita nova com
  `bank_account_id` em título `company_id NULL` → **`409
  BANK_ACCOUNT_COMPANY_REQUIRED`**, sem gravação. Conta legada sem empresa
  (`company_id NULL`) em título com empresa continua `403
  FINANCE_SCOPE_DENIED` (contrato existente de `cash_scope.go`). Título legado
  sem `bank_account_id` segue baixando como hoje; replay de pagamento antigo
  de título legado com conta permanece válido.
- Ordem: `requirePaymentReferencesScope` existente (`404` invisível, `403`
  coerência) antes das guardas novas; `BANK_ACCOUNT_INACTIVE`/`BANK_ACCOUNT_COMPANY_REQUIRED`
  antes de saldo/inserção; ausência de `bank_account_id` não ativa as guardas.
  Na primeira tentativa AP acima do teto, a conta inativa é recusada antes de
  criar o pedido de aprovação (`409 BANK_ACCOUNT_INACTIVE`, sem `approval`);
  a pré-validação verifica se já existe pagamento para a `Idempotency-Key`
  para não rejeitar replay de conta depois desativada.
- **AP — ordem obrigatória v4:** dentro de **uma única transação**
  `WithTenantTx` e de **um único lock canônico** por tenant+`Idempotency-Key`
  (`payment-release`), `SettlePayableInstallment` (com/sem `approval_id`):
  1. procura **pagamento existente** pela `Idempotency-Key`
     (`paymentByKey`): se existe, revalida referências
     (`requirePaymentReferencesScope`, conta inativa/legada permitida no
     replay) e compara o corpo completo; idêntico devolve o
     pagamento/settlement original (`201`) **sem** consultar teto, **sem**
     criar aprovação e sem `APPROVAL_REQUIRED` (mesmo com teto reduzido ou
     conta desativada depois); divergente → `409 IDEMPOTENCY_CONFLICT`;
  2. se não há pagamento, procura **pedido de aprovação existente** pela mesma
     chave (`approvalByKey`, `kind='payment_release'`): se existe, compara
     `installment_id`, `amount_cents`, `company_id` e `bank_account_id`
     normalizado; idêntico devolve **`409 APPROVAL_REQUIRED` com o
     `approval_id` original** (mesmo `details.bank_account_id`, status atual),
     **sem** nova linha em `finance.approval`/`finance.payment`/`audit.log`,
     **sem** revalidar conta ativa e **sem** consultar teto atual (pendente,
     aprovado ou rejeitado — para pagar um aprovado é preciso retomar com
     `approval_id`); divergente → `409 IDEMPOTENCY_CONFLICT`;
  3. **somente quando não há pagamento nem pedido para a chave** (pedido
     novo): aplica `requirePaymentReferencesScope` e as guardas de escrita
     nova (conta ativa → `409 BANK_ACCOUNT_INACTIVE`; título com empresa →
     `409 BANK_ACCOUNT_COMPANY_REQUIRED`; conta legada sem empresa com título
     com empresa → `403 FINANCE_SCOPE_DENIED`), decide o teto vigente na mesma
     transação (`resolvePaymentThresholdCents`) e, ainda na mesma transação,
     grava a aprovação (`requestPaymentApprovalTx`, com `bank_account_id` e
     auditoria) → `409 APPROVAL_REQUIRED`, ou grava pagamento/settlement
     (`settleInstallmentTx` + auditoria) → `201`.
  - **Fronteira/lock:** lookup de pagamento/aprovação, decisão de teto, guardas
    e escrita rodam na mesma transação com helpers transaction-aware
    (`settleInstallmentTx`, `requestPaymentApprovalTx`), sem `WithTenantTx`
    aninhado. `POST /payments` e `POST /approvals` (`installment_id`) usam o
    mesmo lock canônico `payment-release` por tenant+chave. Retries
    concorrentes com mesma chave, inclusive com mudança de teto entre
    tentativas, produzem um único desfecho (`payment` único ou `approval`
    único, nunca ambos); existindo pagamento, o retry devolve-o sem criar
    aprovação. Falha de auditoria em qualquer ramo faz rollback completo.
  - **Retomada com `approval_id`:** mesma transação e lock; pagamento
    existente é resolvido primeiro (replay/compare); sem pagamento, valida o
    pedido (requester, aprovado, não consumido) e aplica as guardas de escrita
    nova à conta escolhida no corpo (conta ativa substituta ou ausência
    explícita de conta); conta inativa no corpo → `409 BANK_ACCOUNT_INACTIVE`;
    `bank_account_id` persistido no pedido não é aplicado automaticamente.
- **Client web:** corrigir `web/staging/client-api.js` (`settleInstallment`
  passa a ler e enviar `bank_account_id`; hoje o campo é descartado), incluí-lo
  no corpo de retry, no `approval.body` e na retomada; usar
  `approval.bank_account_id` persistido como pré-seleção apenas se a conta
  estiver ativa/disponível na lista. Se não estiver (ou a lista falhar), a UI
  mostra aviso, **não descarta a conta silenciosamente** e exige seleção
  explícita (conta ativa ou "Baixar sem conta" explícito) antes de habilitar
  o envio; o retry final preserva a escolha confirmada. Detalhes no desenho
  §5.2.

## Adendo ao `POST/GET /v1/finance/approvals` e ao `409 APPROVAL_REQUIRED` (decisões v3/v4)

Mudança estrutural mínima (migration `0083`, aceita pelo Analista/Líder):

- `finance.approval` ganha `bank_account_id uuid` nullable com FK composta
  `(tenant_id, bank_account_id) → finance.bank_account (tenant_id, id)`;
  append-only preservado, sem `UPDATE` e sem grant novo.
- Rejeição de referência inválida provada via API: conta de outro tenant →
  `404 FINANCE_REFERENCE_NOT_FOUND` (opaco, antes da FK); conta do mesmo
  tenant em empresa errada → `403 FINANCE_SCOPE_DENIED`; nada gravado nem
  auditado; em teste de banco, `INSERT` direto cross-tenant em
  `finance.approval` é rejeitado pela FK composta (`23503`).
- O adendo datado #274 em `finance-approvals-v1.md` é suficiente; o adendo à
  ADR 0058 tem o título exato "Adendo de 16/12/2026 — #274: contas bancárias e
  aprovação AP", referenciando §§1, 3, 7, 8 e 10.
- `POST /v1/finance/payments` acima do teto persiste no pedido criado o
  `bank_account_id` recebido no corpo da baixa (quando presente); o
  `409 APPROVAL_REQUIRED` devolve `details.bank_account_id` (além dos campos
  atuais) e `GET /v1/finance/approvals` / `GET /{id}` / decisão devolvem
  `bank_account_id` (UUID ou `null`; pedidos de caixa e antigos: `null`).
- `POST /v1/finance/approvals` aceita `bank_account_id` opcional junto de
  `installment_id` (recusado com `400 VALIDATION_ERROR` junto de
  `cash_session_id`, que não tem conta). Pedido novo valida a conta como na
  escrita nova de baixa: visibilidade no escopo (`404`), coerência de
  empresa (`403 FINANCE_SCOPE_DENIED`), conta ativa (`409
  BANK_ACCOUNT_INACTIVE`) e título com empresa (`409
  BANK_ACCOUNT_COMPANY_REQUIRED`).
- Replay da mesma `Idempotency-Key` compara também `bank_account_id`:
  mesmo corpo devolve o mesmo pedido sem revalidar o status atual da conta;
  divergente (inclusive conta diferente) → `409 IDEMPOTENCY_CONFLICT`.
- Pela rota de baixa `POST /payments` (sem `approval_id`), o replay do pedido
  de aprovação pendente pela mesma chave também devolve `409
  APPROVAL_REQUIRED` com o `approval_id` original mesmo com a conta
  desativada, sem linha nova e sem consultar o teto (ver adendo de payments
  acima); chave nova com conta inativa → `409 BANK_ACCOUNT_INACTIVE`.
- O campo persistido é preferência para a retomada; o corpo da baixa na
  retomada continua sendo a fonte da verdade (pode escolher outra conta ou,
  após seleção explícita, nenhuma) e passa pelas guardas de escrita nova.

## Erros

Envelope `{code, message, details, traceId}`.

| Código | HTTP | Quando |
| --- | --- | --- |
| `AUTHENTICATION_REQUIRED` | 401 | credencial ausente/inválida |
| `SCOPE_FORBIDDEN` | 403 | empresa/tenant fora do escopo do principal |
| `PERMISSION_DENIED` | 403 | papel sem `finance:read`/`finance:write` na empresa ativa |
| `FINANCE_SCOPE_DENIED` | 403 | (a) empresa existente no escopo financeiro sem a permissão efetiva pedida na empresa-alvo (lista, criação, **projeção**); (b) `POST /payments` com conta de empresa diferente da do título ou conta legada sem empresa quando o título tem empresa (contrato existente) |
| `FINANCE_COMPANY_MISMATCH` | 409 | `POST /bank-accounts` com `company_id` diferente da empresa ativa (trocar a empresa ativa); `details.company_id` traz a empresa do corpo |
| `BANK_ACCOUNT_DUPLICATE` | 409 | `POST /bank-accounts` com identificador completo `(bank_code, branch, account_number)` já usado por outra conta da mesma empresa (inclusive legada) |
| `BANK_ACCOUNT_INACTIVE` | 409 | `POST /payments` em escrita nova com `bank_account_id` de conta `inactive` (replay válido não é afetado) |
| `BANK_ACCOUNT_COMPANY_REQUIRED` | 409 | `POST /payments` em escrita nova com `bank_account_id` em título legado sem empresa (`company_id NULL`) |
| `FINANCE_SCOPE_UNAVAILABLE` | 503 | escopo financeiro não resolvido (fail-closed) |
| `VALIDATION_ERROR` | 400 | cabeçalho/corpo/query inválidos: `Idempotency-Key` ausente/vazia/>200, JSON com campo desconhecido, `company_id` ausente/nulo/inválido, `name`/`kind`/`bank_code`/`branch`/`account_number`/`opening_balance_cents` (inclui > `999999999999999`)/`opening_balance_at` fora das regras, `limit`/`offset`/`status` inválidos |
| `FINANCE_REFERENCE_NOT_FOUND` | 404 | empresa-alvo fora do escopo restrito, inexistente no tenant ou de outro tenant (lista, criação, projeção); conta bancária inexistente/fora do escopo no vínculo da baixa — todos opacos e indistinguíveis |
| `IDEMPOTENCY_CONFLICT` | 409 | mesma `Idempotency-Key` reutilizada com corpo divergente na criação de conta (inclusive `company_id` diferente) ou na baixa |
| `FINANCE_AMOUNT_LIMIT_EXCEEDED` | 409 | resposta de leitura com saldo legado acima de `999999999999999` centavos na empresa-alvo (`GET /bank-accounts` ou projeção `GET /cash-flow`, verificado em `numeric` antes de responder) ou projeção cujo saldo inicial, lançamento, saldo diário ou final excede `±999999999999999` centavos; falha fechada, sem corpo parcial. Criação com `opening_balance_cents = MAX+1` continua `400 VALIDATION_ERROR` |
| `FINANCE_CONFLICT` | 409 | conflito de domínio não esperado nesta fatia (fallback) |
| `FINANCE_UNAVAILABLE` | 503 | financeiro/resolução indisponível |

Nenhuma mensagem de erro inclui PII, número de conta ou saldo.

## Limite da fatia

- Incluído: criar e listar contas bancárias por CNPJ; idempotência, unicidade
  do identificador completo (trim/vazio→null; zeros à esquerda preservados) e
  auditoria atômica na criação; checagem de `finance:read` efetivo e aviso
  aditivo de contas excluídas na projeção; limite monetário/overflow e `409
  FINANCE_AMOUNT_LIMIT_EXCEEDED` para saldo legado acima do limite seguro na
  leitura; conta inativa só em replay e título sem empresa sem vínculo de
  conta na baixa; AP resolve replay antes do teto; conta persistida na
  aprovação (migration `0083`); correção do `client-api.js` e seleção/retomada
  explícita de conta na UI; Caddy, i18n pt-BR e ajuda contextual; atualização
  do DER.
- Fora: PATCH/desativar/reativar conta e editar saldo/data (follow-up);
  saldo inicial negativo (`CHECK` da `0057` mantido); contas legadas sem CNPJ
  na listagem (só preflight); reconciliação do legado `kind='cash'` (não soma
  na projeção, segue listável/marcado); cadastro com identificador incompleto
  sem regra de duplicidade; extrato/OFX/CNAB/conciliação/transferência/
  iniciação de pagamento (#99); tela de Fluxo projetado (F4); tradução es-419
  (débito congelado).

## Adendo de 17/12/2026 — homologação f9f4a4f / correção d05c4ec

- **Duplicidade:** normalização estritamente `trim` + vazio→nulo, comparação
  textual. Pontuação, espaços internos e zeros à esquerda são significativos:
  `27401-1` e `274011` são identificadores distintos (sem `409
  BANK_ACCOUNT_DUPLICATE`). Nenhuma mudança de API, índice ou migration.
- **Cliente web (informativo, sem mudança de contrato):** a baixa exige escolha
  explícita (conta ativa ou "Baixar sem conta") para baixa nova, retomada e
  dinheiro; o envio sem `bank_account_id` continua aceito pela API. O detalhe
  do pedido de aprovação exibe o nome da conta de `approval.bank_account_id`
  ou "Conta indisponível", sem UUID.
- **Follow-ups (P3):** dedupe sem pontuação (exige análise de dados/migração);
  `400 VALIDATION_ERROR` indicar o campo inválido.
