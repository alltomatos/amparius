# Contrato HTTP financeiro v1 — títulos e pagamentos

Status: implementado, 26/11/2026 (issue #76 / E2E-01B5, fatia de financeiro
online autenticado). Atualizado em 11/12/2026 (#263): `Idempotency-Key`
obrigatória na criação de título, com replay do título e das parcelas.
Atualizado em 11/12/2026 (#264): validação da contraparte na criação e
consulta consultiva de duplicata para as telas de contas a pagar e a receber.
Revisão pós-parecer (11/12/2026): replay com contraparte removida, causa do
`503 FINANCE_UNAVAILABLE` e escopo do aviso (pagos entram; só `cancelled` sai).
Atualizado em 14/12/2026 (#269, F2-2): seção de Pagamentos somente leitura
(`GET /v1/finance/payments` e `GET /v1/finance/payments/{id}`), com cursor
`paid_at,id`, filtros civis em `America/Sao_Paulo`, escopo por CNPJ e
composição do settlement. Atualizado em 15/12/2026 (#271, FIN-UI-12): listagem
transversal de parcelas (`GET /v1/finance/installments`) com filtros de
vencimento/status da parcela, direção e empresa sob escopo, paginação por
cursor e leitura explícita do estado legado.

Base `/v1`. Todas as rotas exigem `Authorization: Bearer <token>`; tenant e
empresa vêm do principal autenticado e nunca do corpo ou de cabeçalhos. Os
valores de domínio (`direction`, `status`, `origin`, `method`) são validados
pelo gatilho `finance.validate_domains` contra `identity.domain_value`
(fail-closed). `finance.payment`, `finance.title` e `finance.installment` são
append-only: a trilha não é sobrescrita nem removida.

## `POST /v1/finance/titles`

Exige `finance:write` e o cabeçalho `Idempotency-Key` (1 a 200 caracteres).
Cria um título no tenant do principal. O `company_id` vem sempre do principal
autenticado, nunca do corpo, e é persistido no título.

```json
{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}
```

`direction`, `amount_cents`, `due_date`, `status` e `origin` são obrigatórios;
`party_id`, `cost_center_id` e `description` são opcionais. `origin` aceita `sale`, `purchase` ou
`manual`; `direction` aceita `receivable` ou `payable`.

Resposta `201 Created` com o título (`id`, `direction`, `party_id`,
`cost_center_id`, `company_id`, `amount_cents`, `due_date`, `status`, `origin`,
`description`, `version`) e `idempotency_key`. `cost_center_id` é `null` quando
o título não tem centro de custo; o centro precisa pertencer à empresa do
contexto ([ADR 0054](../adr/0054-centro-custo-por-cnpj.md)). A listagem e o
detalhe também devolvem `cost_center_id`, `company_id` e `version`.

**Idempotência (11/12/2026, #263):** o título e o conjunto de parcelas são
gravados na mesma transação. A chave é persistida em
`finance.title.idempotency_key` e é única **por tenant** pelo índice parcial
`title_tenant_idempotency_uq` (migration `0027`; nenhuma migração nova nesta
fatia) — não por CNPJ. Reutilizar a mesma chave em outro CNPJ do **mesmo tenant**
cai no mesmo índice e responde conflito, como qualquer conteúdo divergente.
Repetir a mesma `Idempotency-Key` com o mesmo corpo — título e parcelas
(número, valor e vencimento) — devolve `201` com o mesmo `id`, sem nova
gravação. O corpo do `201` não traz parcelas: o conjunto gravado e devolvido no
replay se confere por `GET /v1/finance/titles/{id}/installments`. A mesma chave
com conteúdo divergente responde `409 IDEMPOTENCY_CONFLICT` sem gravar título
nem parcela. Corpo inválido no domínio (por exemplo `status` fora de
`identity.domain_value` ou `cost_center_id` de outra empresa) é recusado
**antes** da comparação de idempotência: `409 FINANCE_CONFLICT` pelo gatilho de
validação (ou `400 VALIDATION_ERROR` quando o corpo nem é aceito pelo handler),
nunca `IDEMPOTENCY_CONFLICT`. Requisições concorrentes com a mesma chave e o
mesmo corpo persistem um único título e um único conjunto de parcelas; com
corpos divergentes, uma vence e as demais respondem conflito. `Idempotency-Key`
ausente, vazia ou acima de 200 caracteres responde `400 VALIDATION_ERROR` antes
de ler o corpo.

**Escopo por CNPJ (#261):** o `company_id` do principal precisa estar no escopo
financeiro efetivo do usuário. Empresa fora do escopo responde
`403 FINANCE_SCOPE_DENIED` antes de qualquer gravação; sem escopo resolvido,
`503 FINANCE_SCOPE_UNAVAILABLE`.

**Contraparte (#264):** `party_id`, quando informado, é validado no **tenant do
contexto** pelo serviço público do módulo Party antes de qualquer gravação.
Contraparte inexistente ou de outro tenant responde
`404 FINANCE_REFERENCE_NOT_FOUND`, igual a uma referência inexistente, e nada é
gravado. O modelo atual de `party` é tenant-wide (não tem CNPJ): a validação
de escopo continua sendo a da empresa do título, e a contraparte pode ser
usada por qualquer CNPJ do mesmo tenant. Sem `party_id`, o título continua
permitido (legado/sem fornecedor). A validação antecede a comparação de
idempotência: a mesma chave com uma contraparte inválida responde `404`, não
`IDEMPOTENCY_CONFLICT`. Sem o resolvedor do módulo Party configurado, a criação
com `party_id` falha fechado em `503 FINANCE_UNAVAILABLE` e nada é gravado;
título sem `party_id` continua aceito. Não há campo de nota fiscal nesta fatia.

**Replay de título cuja contraparte foi removida (decisão de 11/12/2026):**
repetir a mesma `Idempotency-Key` e o mesmo corpo de um título já gravado cuja
contraparte deixou de existir também responde
`404 FINANCE_REFERENCE_NOT_FOUND`, e o título gravado continua único (sem
duplicar título nem parcela). É decisão, não bug: a validação antecede a
idempotência para nunca devolver referência não verificada, e hoje `party` não
tem rota de exclusão — o caso só aparece se a linha for removida por fora da
aplicação. A ordem não muda nesta fatia; se um dia houver exclusão de
contraparte, a resposta do replay passa a precisar de decisão própria.

**Criação à vista ou parcelada:** sem `installments`, nasce uma parcela à vista
com o valor e o vencimento do título. Com `installments`, cada item exige
`number` positivo e único, `amount_cents` inteiro em centavos e `due_date`
`AAAA-MM-DD`; a soma precisa ser exatamente igual a `amount_cents`, senão
`400 VALIDATION_ERROR`. A resposta `201` traz o título criado (`id`,
`company_id`, `direction`, `party_id`, `party_name`, `cost_center_id`,
`amount_cents`, `due_date`, `status`, `origin`, `description`, `version`) e
`idempotency_key`; as parcelas gravadas são conferidas por
`GET /v1/finance/titles/{id}/installments`.

## `GET /v1/finance/titles` e `GET /v1/finance/titles/{id}`

Desde 01/12/2026 (P1 do parecer da Fatia 4 do client web), cada título da
lista e do detalhe também traz `party_name`: o nome resolvido via o serviço
público do módulo Party (`party.Repository.Names`, AGENTS.md §4) a partir de
`party_id` **no mesmo tenant** — Financeiro não lê `party.party` diretamente.
É `null` quando `party_id` é nulo ou quando a parte não existe (ou pertence a
outro tenant — nunca ocorre com RLS ativa, mas o contrato não depende disso).
Campo aditivo, nullable: clientes que já ignoram campos desconhecidos
continuam funcionando sem mudança.

Exigem `finance:read`. O middleware autentica e valida o vínculo do usuário
à empresa do principal. Desde a migration `0057` o título carrega `company_id`
(nulo no legado sem CNPJ) e a leitura aplica o escopo financeiro por CNPJ da
[#261](https://github.com/alltomatos/amparius/issues/261): escopo global vê o
tenant inteiro; escopo restrito vê apenas os CNPJs permitidos, e o legado sem
CNPJ fica visível somente ao global. Um id de outro tenant **ou fora do escopo
restrito** responde `404 FINANCE_REFERENCE_NOT_FOUND`, igual ao inexistente.

A lista ordena por `due_date ASC, id ASC` e aceita os parâmetros opcionais
abaixo, uma vez cada:

| Parâmetro | Valores |
| --- | --- |
| `limit` | Inteiro positivo. Sem valor, ou acima de 1.000, usa 100 como no contrato anterior. |
| `status` | `open`, `partially_paid`, `paid`, `cancelled`. Usa o estado persistido no título. |
| `direction` | `receivable`, `payable`. |
| `due_from`, `due_to` | Datas civis `AAAA-MM-DD` inclusivas, independentes. |
| `cursor` | Valor opaco de `next_cursor` da resposta anterior. Repita os mesmos filtros. |

Exemplo: `GET /v1/finance/titles?direction=receivable&status=open&due_to=2026-11-30&limit=50`.
A resposta continua usando `{"items":[...]}` e inclui `next_cursor` somente
quando há outra página. Uma página vazia retorna `200 {"items":[]}`. A
próxima página começa estritamente depois do último par de vencimento e ID.
Cada requisição consulta o estado atual, inclusive quando há alterações entre
páginas. Vencimento é a data do título. Saldo e situação das parcelas exigem
consulta própria.

O detalhe `GET /v1/finance/titles/{id}` acrescenta `paid_cents` (soma do
dinheiro pago/recebido em `finance.payment`, semântica legada que não desconta
multa/juros nem reconhece desconto) e `balance_cents` (saldo de principal
residual, ADR 0058 §1.1: nunca negativo, mesmo com sobrepagamento; quitação
com desconto zera o saldo mesmo com dinheiro pago menor que o valor do
título). Por baixa: com linha em `finance.settlement`, usa o principal líquido
de desconto (`principal_paid + principal_written_off`); baixa legada sem
settlement cai para `finance.payment.principal_amount`. A soma não depende da
ordem de `paid_at` ou de gravação. A lista não carrega esses campos.

## Categorias gerenciais de títulos

`POST /v1/finance/titles` aceita `category_id` opcional e nulo. A criação,
lista, detalhe e respostas de PATCH de categoria e de centro de custo
expõem `category_id`, `category_name` e `category_status` (`active` ou
`inactive`). Sem categoria, os três campos são nulos. Uma categoria
desativada continua aparecendo nos títulos vinculados. Renomear altera o
rótulo lido também nas parcelas já existentes.

A comparação de replay de criação usa o estado persistido. Repetir a
criação com a categoria anterior após reclassificar dá
`409 IDEMPOTENCY_CONFLICT`.

### `PATCH /v1/finance/titles/{id}/category`

Exige `finance:write`, `Idempotency-Key` e os campos `category_id`,
`reason_code` e `expected_version`. Envie `category_id: null` para remover
a classificação. Os motivos permitidos são `correcao_cadastro`,
`mudanca_classificacao`, `categoria_desativada` e `outro`. Responde `200`
com o título atualizado. Repetir a última chave com o mesmo destino
retorna `200` sem duplicar auditoria. Repetir chave anterior com a versão
original retorna `409 VERSION_CONFLICT`.

Na criação e reclassificação, categoria ausente ou invisível retorna
`404 FINANCE_REFERENCE_NOT_FOUND`, visível e incompatível com a empresa
retorna `403 FINANCE_SCOPE_DENIED` e inativa retorna `409 CATEGORY_INACTIVE`.
Reclassificar título cancelado retorna `409 TITLE_CANCELLED`. Motivo
inválido ou ausente retorna `400 VALIDATION_ERROR`.

### `GET/POST /v1/finance/categories` e `PATCH /v1/finance/categories/{id}`

- GET exige `finance:read`, aceita `company_id`, `status`, `limit` (padrão
  50, máximo 100) e `offset` (padrão 0). Retorna `items` e `next_offset`
  (nulo na última página). O filtro mantém as categorias globais e limita
  as de empresa ao CNPJ selecionado no escopo autorizado.
- POST exige `finance:write` e `Idempotency-Key`. Corpo com `name`,
  `direction_hint` e `company_id` opcional ou nulo para categoria global.
  Responde `201` na criação. Unicidade persistida devolve `200` para nome
  exato ativo com a mesma direção e escopo visível. Conflito de nome,
  inclusive variação de caixa, categoria inativa ou direção divergente,
  retorna `409 FINANCE_CONFLICT`.
- PATCH exige `finance:write`, `expected_version` e `name` e/ou `status`.
  Responde `200`, `409 VERSION_CONFLICT` para versão antiga ou
  `409 FINANCE_CONFLICT` para conflito de nome.
- Nas mutações, alvo invisível retorna `404 FINANCE_REFERENCE_NOT_FOUND` e
  escopo restrito tentando alterar ou criar categoria global retorna
  `403 FINANCE_SCOPE_DENIED`. Após trim, rótulo vazio, NUL, `@`, mais de
  256 runas retornam `400 VALIDATION_ERROR`. A mesma resposta se aplica
  a 10 a 14 dígitos ASCII `[0-9]` sem letra ASCII `[A-Za-z]` ou a 10 a 14
  dígitos Unicode sem letra Unicode.
- Itens retornam `id`, `company_id`, `code`, `name`, `direction_hint`,
  `status`, `display_order` e `version`.

## `GET /v1/finance/titles/duplicates`

Status: implementado em 11/12/2026 (#264, FIN-UI-05). Aviso **consultivo e não
bloqueante** de possível duplicata para a criação manual de contas a pagar e a
receber. A rota apenas lê; `POST /v1/finance/titles` nunca é bloqueado por ela.
Exige `finance:read`.

Parâmetros obrigatórios, uma vez cada:

| Parâmetro | Regra |
| --- | --- |
| `party_id` | UUID da contraparte. |
| `amount_cents` | Inteiro não negativo em centavos. |
| `due_date` | Data civil `AAAA-MM-DD` do vencimento do título. |
| `direction` | Opcional; `payable` (padrão, tela de contas a pagar) ou `receivable`. |

Exemplo:
`GET /v1/finance/titles/duplicates?party_id=<uuid>&amount_cents=10000&due_date=2026-12-20`

Resposta `200` mínima, sem PII:

```json
{"count":2,"title_ids":["<uuid>","<uuid>"],"truncated":false}
```

- `count` é o total de títulos elegíveis no escopo autorizado.
- `title_ids` traz até **10** ids opacos, dos mais recentes para os mais
  antigos; `truncated` indica que há mais títulos que os ids devolvidos.
- A comparação é por contraparte, valor exato em centavos e vencimento, além da
  direção. **Só títulos `cancelled` ficam fora do aviso** (decisão de
  11/12/2026): títulos `open`, `partially_paid` e `paid` entram na contagem e
  nos ids, porque o aviso é consultivo e inclui obrigação já baixada/paga com o
  mesmo valor e vencimento. A contraparte não é comparada no cliente: a
  consulta é sempre no servidor.
- O escopo segue a #261: global consulta o tenant inteiro (inclusive legado sem
  CNPJ); restrito consulta exatamente os CNPJs permitidos e nunca o legado sem
  CNPJ; restrito vazio devolve `count: 0`; sem escopo resolvido,
  `503 FINANCE_SCOPE_UNAVAILABLE`. Esse 503 acontece quando o escopo financeiro
  do usuário não foi resolvido no contexto (pedido sem o middleware da #261 ou
  principal sem escopo): a rota falha fechada e nunca cai para "tenant inteiro".
  RLS isola o tenant: título de outro tenant não altera `count` nem `title_ids`,
  e a resposta não revela se algo existe fora do escopo.
- Consulta sem `party_id`, `amount_cents` ou `due_date`, valor inválido,
  direção inválida, parâmetro repetido ou desconhecido responde
  `400 VALIDATION_ERROR`. Nenhuma mensagem inclui nome, documento ou outro dado
  da contraparte.

## `GET /v1/finance/titles/{id}/installments`

Exige `finance:read`. Retorna `{"items":[...]}` com as parcelas do título
ordenadas por `number`, cada uma com os campos da parcela (`id`, `title_id`,
`number`, `amount_cents`, `due_date`, `status`) mais `paid_cents` (soma do
dinheiro pago/recebido em `finance.payment`, `0` sem baixa; semântica legada)
e `balance_cents` (saldo de principal residual por parcela, mesma regra do
detalhe do título: settlement usa principal líquido de desconto, baixa legada
sem settlement cai para `principal_amount`, soma sem depender de ordem; nunca
negativo). Título inexistente ou de outro tenant responde
`404 FINANCE_REFERENCE_NOT_FOUND`; `id` inválido responde
`400 VALIDATION_ERROR`. Usa `finance.installment`, `finance.payment` e
`finance.settlement` (RLS).
O saldo é derivado das baixas; o `status` persistido da parcela não é
recalculado por esta leitura.

## `GET /v1/finance/installments`

Cada item inclui `category_id` e `category_name` da categoria atual do
título. Os dois campos são nulos em título legado sem categoria ou quando
a categoria não estiver disponível.


Status: implementado em 15/12/2026 (#271, FIN-UI-12). Exige `finance:read`.
Listagem **transversal de parcelas** de todos os títulos do tenant, para a aba
Parcelas: filtra pelo vencimento e pelo status da **parcela** (e não do título),
pela direção do título e por empresa autorizada, com paginação por cursor.
Complementa, sem substituir, `GET /v1/finance/titles` (filtros de vencimento e
status do título) e `GET /v1/finance/titles/{id}/installments` (parcelas de um
título). É somente leitura: não grava pagamento, settlement, estorno, auditoria
nem evento de outbox, e não recalcula o status persistido de título ou parcela.

Devolve `{"items":[...]}` paginado em ordem estável `due_date ASC, id ASC`
(vencimento da parcela e id da parcela). Quando há outra página, inclui
`next_cursor` (valor opaco); a próxima página começa estritamente depois do
último par `(due_date, id)` devolvido e exige os mesmos filtros e o mesmo
escopo. Uma página vazia responde `200 {"items":[]}` sem `next_cursor`;
`items` nunca é `null`. Cada requisição consulta o estado atual, inclusive
quando há alterações entre páginas.

Parâmetros opcionais, combináveis e informados no máximo uma vez cada:

| Parâmetro | Regra |
| --- | --- |
| `limit` | Inteiro positivo. Ausente ou acima de 1.000 usa 100. Não inteiro ou `<= 0` responde `400 VALIDATION_ERROR`. |
| `due_from`, `due_to` | Datas civis `AAAA-MM-DD` inclusivas, independentes, comparadas com o **vencimento da parcela** (`finance.installment.due_date`). `due_from > due_to` responde `400 VALIDATION_ERROR`. Exemplo: `due_from=2026-12-01&due_to=2026-12-01` inclui as parcelas que vencem nesse dia. |
| `status` | Estado **persistido da parcela**: `open`, `partially_paid`, `paid` ou `cancelled`. |
| `direction` | Direção do **título** da parcela: `receivable` ou `payable`. |
| `company_id` | UUID da empresa do título. Para escopo global, filtra a empresa indicada (títulos legados sem CNPJ ficam fora quando este filtro é informado). Para escopo restrito, continua limitado aos CNPJs permitidos: `company_id` fora do escopo devolve `200 {"items":[]}` sem revelar existência. Sem o filtro, o legado sem CNPJ (`company_id: null`) é visível somente ao escopo global. |
| `cursor` | Valor opaco de `next_cursor` da página anterior. Inválido ou manipulado responde `400 VALIDATION_ERROR`. |

O `cursor` carrega apenas a posição `(due_date, id)` da última linha
devolvida: o servidor valida somente o formato do valor opaco e não confia
nele para autorização. A cada página o servidor reaplica do zero o escopo de
CNPJ/tenant do contexto da requisição corrente (ADR 0065) às linhas
seguintes ao cursor; um cursor emitido sob um escopo não concede acesso a
linhas fora do escopo vigente na requisição que o usa, inclusive se o escopo
do usuário mudar entre páginas (ex.: CNPJs permitidos alterados).

Parâmetro desconhecido ou repetido responde `400 VALIDATION_ERROR`. Escopo
por CNPJ (#261/ADR 0065): global consulta o tenant inteiro, inclusive o legado
sem CNPJ; restrito consulta exatamente os CNPJs permitidos e nunca o legado
sem CNPJ ou CNPJ de outro tenant; restrito vazio devolve página vazia; sem
escopo financeiro resolvido no contexto, a rota falha fechado com
`503 FINANCE_SCOPE_UNAVAILABLE`. Título/parcela de outro tenant nunca aparece.

Cada item traz os campos da parcela, os saldos derivados e o contexto do
título (valores monetários em centavos inteiros; datas civis `AAAA-MM-DD`):

```json
{
  "items": [
    {
      "id": "<installment uuid>",
      "title_id": "<title uuid>",
      "number": 1,
      "amount_cents": 6000,
      "due_date": "2026-12-01",
      "status": "partially_paid",
      "paid_cents": 2500,
      "balance_cents": 3500,
      "direction": "receivable",
      "company_id": "<company uuid ou null>",
      "party_id": "<party uuid ou null>",
      "party_name": "Cliente Fictício",
      "title_status": "partially_paid",
      "title_due_date": "2026-12-10",
      "title_description": "Título A1 parcelado"
    }
  ],
  "next_cursor": "<opaco, omitido na última página>"
}
```

- `id`, `title_id`, `number`, `amount_cents`, `due_date` e `status` são os
  campos da parcela; `status` é o estado persistido em
  `finance.installment.status` (não é derivado nem recalculado na leitura).
- `paid_cents` é o dinheiro pago/recebido líquido de estornos (soma de
  `finance.payment.amount` menos `finance.payment_reversal.payment_amount_reversed`;
  mesma semântica legada de `GET /v1/finance/titles/{id}/installments`, `0` sem
  baixa).
- `balance_cents` é o saldo de principal residual da parcela, nunca negativo:
  mesma fórmula única de `GET /v1/finance/titles/{id}` e
  `GET /v1/finance/titles/{id}/installments` (settlement usa
  `principal_paid + principal_written_off`; baixa legada sem settlement usa
  `payment.principal_amount`; líquido de
  `payment_reversal.principal_restored`; soma independente de ordem).
  Para títulos com parcelas, a soma de `balance_cents` das parcelas é igual ao
  `balance_cents` do detalhe do título.
- `direction`, `company_id`, `party_id`, `party_name`, `title_status`,
  `title_due_date` e `title_description` vêm do título da parcela no mesmo
  tenant. `company_id`, `party_id` e `party_name` são `null` quando ausentes;
  `party_name` é resolvido pelo serviço público do módulo Party
  (`party.Repository.Names`, sem `JOIN` entre schemas). `title_status` é o
  estado persistido do título e não é recalculado por esta leitura.

**Baixa parcial (conferência de saldo):** um título de `10000` com parcelas
`6000` (vencimento `2026-12-01`) e `4000` (vencimento `2027-01-01`), após baixa
parcial de `2500` na parcela 1, aparece nesta rota com a parcela 1
`status=partially_paid`, `paid_cents=2500`, `balance_cents=3500` e
`title_status=partially_paid`, e a parcela 2 `status=open`, `paid_cents=0`,
`balance_cents=4000`; o detalhe do título devolve `paid_cents=2500` e
`balance_cents=7500` (`3500 + 4000`).

**Coerência de estados legados:** baixas modernas (`POST /v1/finance/payments`,
incluindo a retomada de aprovação, e o estorno auditado) recalculam e gravam
na mesma transação o status da parcela e do título a partir do saldo de
principal (`open` → `partially_paid` → `paid`). Linhas legadas — anteriores à
migration `0059` ou gravadas pelo caminho legado de pagamento sem settlement —
podem ter status persistido divergente do saldo derivado; por exemplo, uma
parcela com pagamento legado integral pode continuar `status: "open"` com
`balance_cents: 0`. Esta listagem **não** reescreve nem reclassifica esses
estados: o filtro `status` usa o estado persistido e `paid_cents`/
`balance_cents` mostram o saldo derivado na leitura (mesma decisão de
`GET /v1/finance/titles/{id}/installments`). O script somente leitura
`scripts/finance/inventory_installment_status_incoherence.sql` enumera parcelas
e títulos com status divergente e títulos sem parcela, para decisão manual;
não há correção automática de dados nesta fatia. Títulos sem parcela não
aparecem nesta listagem (não há linha de parcela) e o saldo do título soma as
parcelas existentes; o script de inventário destaca esses casos.

Erros: `400 VALIDATION_ERROR` (parâmetro/filtro inválido ou repetido, cursor
inválido), `401 AUTHENTICATION_REQUIRED`, `403 PERMISSION_DENIED` (sem
`finance:read`), `503 FINANCE_SCOPE_UNAVAILABLE` (escopo não resolvido) e
`503 FINANCE_UNAVAILABLE` (financeiro indisponível).

## `GET /v1/finance/titles/{id}/settlements`

Exige `finance:read`. Retorna `{"items":[...]}` com o histórico de baixas e a
composição de cada settlement, em ordem estável de `paid_at, id` e paginado por
`limit`/`offset`. `limit` ausente usa 100; valor acima de 1000 normaliza para o
default; `limit`/`offset` inválidos respondem `400 VALIDATION_ERROR`. Título
inexistente ou de outro tenant responde `404 FINANCE_REFERENCE_NOT_FOUND`;
título sem baixas responde `200 {"items":[]}`. Assim como a listagem de títulos,
a leitura é tenant-wide e não filtra `company_id`.

Valores monetários são inteiros em centavos; `paid_at` e `computed_at` são UTC;
`interest_from` é data. Cada item traz:

`id`, `payment_id`, `installment_id`, `method`, `reference`,
`bank_account_id`, `cash_session_id`, `payment_amount_cents`,
`principal_before_cents`, `principal_after_cents`, `penalty_total_cents`,
`interest_total_cents`, `discount_total_cents`, `penalty_paid_cents`,
`interest_paid_cents`, `principal_paid_cents`, `principal_written_off_cents`,
`charges_paid_cents`, `total_due_cents`, `days_late`, `grace_days`, `rule_id`,
`rule_version`, `interest_from`, `paid_at` e `computed_at`.

`method`, `reference`, `bank_account_id` e `cash_session_id` vêm do payment e
são `null` quando ausentes. `rule_id`, `rule_version` e `interest_from` são
`null` quando a baixa não usou regra de encargo.

**Campo aditivo `reversal` (ADR 0066 §7.2, implementado nesta fatia):** cada
item traz também `reversal`, `null` quando a baixa nunca foi estornada e, caso
contrário, um objeto com `reversal_id`, `reversed_at` (UTC), `reason_code`,
`payment_amount_reversed_cents` e `principal_restored_cents`. O campo `note`
do estorno nunca aparece aqui (ADR 0066 §1.2). Nota de nomenclatura: em
`GET /v1/finance/payments` e `GET /v1/finance/payments/{id}`, o mesmo valor
estornado é exposto como `reversal.reversed_cents`; nestas leituras de
settlements e na resposta do `POST .../reversal` ele aparece como
`payment_amount_reversed_cents`. O significado é o mesmo.

## `GET /v1/finance/titles/{id}/installments/{installmentId}/settlement-preview`

Requer `finance:read`. Calcula a mesma composição da baixa para o saldo atual
da parcela, sem registrar pagamento ou settlement e sem alterar o saldo.

- `payment_amount_cents` é opcional. Quando informado, deve ser um inteiro
  positivo em centavos e a prévia simula esse valor.
- Quando omitido, a prévia calcula a quitação total na data de `paid_at`,
  incluindo os encargos vigentes e o desconto quando aplicável. A resposta
  traz `payment_amount_cents` igual a `total_due_cents`. Use esse total
  como `amount_cents` no POST de pagamento com a mesma parcela e o mesmo
  `paid_at`. Se o desconto integral resultar em total zero, a prévia mostra
  esse total. O POST de pagamento exige valor positivo.
- `paid_at` é opcional em RFC 3339 e assume o instante atual quando omitido.
  O cálculo usa a data civil em `America/Sao_Paulo` conforme o ADR 0058.
  `days_late` compara essa data com a data de vencimento e vale zero no vencimento.

**Serve títulos a pagar e a receber (F2 fatia QHQ6ucNT/#265, 14/12/2026):** a
prévia reusa `resolveChargeRule`/`ComputeSettlement` por `installment_id`, sem
olhar a direção do título — cobre a baixa a pagar (inclusive com encargos e
desconto) da mesma forma que a a receber, e sem nenhuma mudança de código ou
contrato para isso.

**Saldo de principal usado pela prévia e pela baixa (rework #5, 14/12/2026):**
`settlement-preview` e as baixas (AR, AP e retomada por `approval_id`) usam a
mesma definição do saldo de principal residual de `GET /titles/{id}` e
`GET /titles/{id}/installments`: por pagamento, linha em `finance.settlement`
reduz `principal_paid + principal_written_off` (principal líquido de desconto);
pagamento legado sem settlement reduz `payment.principal_amount`; soma
independente da ordem de `paid_at`/gravação. Parcela com saldo de principal
zero (por exemplo, já quitada com desconto) responde `409 FINANCE_CONFLICT`
(`ErrNoPrincipalBalance`, "parcela sem saldo de principal para baixar") na
prévia e em qualquer nova baixa, **mesmo com aprovação concedida**, sem gravar
payment/settlement. O pedido de aprovação por si só nunca grava payment nem
settlement; quando a retomada aprovada chega à baixa numa parcela sem saldo, a
resposta é `409 FINANCE_CONFLICT` e nenhum pagamento é gravado.

A resposta `200` inclui `installment_id`, `payment_amount_cents`,
`principal_before_cents`, `principal_after_cents`, `penalty_total_cents`,
`interest_total_cents`, `discount_total_cents`, `penalty_paid_cents`,
`interest_paid_cents`, `principal_paid_cents`, `principal_written_off_cents`,
`charges_paid_cents`, `total_due_cents`, `days_late`, `grace_days`,
`rule_id`, `rule_version`, `interest_from`, `paid_at` e `computed_at`.
Os campos `id`, `payment_id`, `method`, `reference`, `bank_account_id`
e `cash_session_id` são omitidos. Sem regra vigente, a resposta continua
`200` com encargos zerados e `rule_id` e `rule_version` nulos.

- `400 VALIDATION_ERROR` para UUID ou parâmetro inválido.
- `403 PERMISSION_DENIED` quando falta `finance:read`.
- `404 FINANCE_REFERENCE_NOT_FOUND` para parcela inexistente, vinculada a outro
  título, de outro tenant ou fora do escopo por CNPJ.
- `409 FINANCE_CONFLICT` quando a parcela não tem saldo de principal ou o
  valor informado excede o total devido.
- `503 FINANCE_SCOPE_UNAVAILABLE` quando o escopo financeiro está indisponível.

## `POST /v1/finance/payments`

Exige `finance:write` e o cabeçalho `Idempotency-Key` (1 a 200 caracteres).
Registra uma baixa (pagamento) sobre uma parcela existente.

```json
{"installment_id":"<uuid>","amount_cents":5000,"method":"pix","reference":"replay","cash_session_id":"<uuid>","approval_id":"<uuid>"}
```

`installment_id`, `amount_cents` (positivo) e `method` são obrigatórios;
`paid_at`, `reference`, `cash_session_id` e `approval_id` são opcionais.
`method` aceita `cash`, `pix`, `bank_transfer`, `card` ou `boleto`.

**Retomada de aprovação em parcela a pagar acima do teto (F2 fatia
QHQ6ucNT/#265, decisão do Líder/Ronaldo 14/12/2026, AP-1/AP-2):** quando a
parcela está acima do teto de aprovação vigente (ou sem teto vigente — fail
closed) e `approval_id` é omitido, a baixa não é gravada e responde
`409 APPROVAL_REQUIRED` com o `approval_id` do pedido criado/replay (ver
`finance-approvals-v1.md`). Depois que o pedido é decidido `approved`, o mesmo
solicitante **retoma** a baixa enviando o mesmo `installment_id` e
`amount_cents` já fixados pelo pedido, mais `method`/`reference`/`paid_at`
informados nesta chamada — o corpo da baixa nunca é persistido no pedido, só
parcela e valor. O servidor então:

1. revalida que `approval_id` referencia um pedido `payment_release` deste
   tenant com `subject_id`/`amount_cents` iguais aos desta baixa — divergência
   responde `409 APPROVAL_NOT_GRANTED`;
2. **AP-1:** verifica que quem está retomando é o mesmo usuário que solicitou o
   pedido (`approval.requested_by`); um usuário diferente, mesmo com
   `finance:write` e mesma empresa, que conheça o `approval_id`, responde
   `403 APPROVAL_REQUESTER_MISMATCH` sem gravar pagamento — o `approval_id`
   fixa parcela e valor, mas não autoriza qualquer portador a concluir a baixa;
3. verifica que o pedido foi decidido `approved` (`409 APPROVAL_NOT_GRANTED`
   para `pending`/`rejected`) e que ainda não foi usado por outro pagamento
   (`409 APPROVAL_ALREADY_USED`) — checagem de uso único, independente de
   quem tenta reusar;
4. a partir daqui segue o fluxo normal de baixa: refaz a prévia (mesma
   composição do `settlement-preview`), valida escopo por CNPJ, saldo da
   parcela e vínculo ao caixa, descritos abaixo.

Erros da retomada (`approval_id` informado):

| Status | Código | Quando ocorre |
| --- | --- | --- |
| `409` | `APPROVAL_NOT_GRANTED` | `approval_id` não referencia um pedido `payment_release` deste tenant, ou `subject_id`/`amount_cents` do pedido divergem de `installment_id`/`amount_cents` desta chamada, ou o pedido ainda está `pending`/foi `rejected`. |
| `403` | `APPROVAL_REQUESTER_MISMATCH` | O pedido existe, está `approved` e os dados batem, mas quem está chamando não é `approval.requested_by` — outro usuário autorizado (mesmo `finance:write`/empresa) tentando concluir a baixa com o `approval_id` de outra pessoa. Nenhum pagamento é gravado. |
| `409` | `APPROVAL_ALREADY_USED` | O pedido já foi consumido por outro pagamento (`finance.payment.approval_id` já existe), inclusive quando é o próprio solicitante tentando reusar o mesmo `approval_id` com uma `Idempotency-Key` nova. |

O replay da mesma `Idempotency-Key` com o mesmo corpo (incluindo o mesmo
`approval_id`) devolve o mesmo pagamento sem gravar outro nem exigir nova
decisão. A validação de corpo idêntico cobre `installment_id`, `amount_cents`,
`approval_id`, `cash_session_id`, `bank_account_id`, `method`, `reference` e,
quando `paid_at` é enviado explicitamente, também `paid_at` (comparado ao
instante gravado, truncado a microssegundos); omitir `paid_at` no replay não
compara (o servidor usa o instante atual em cada chamada sem `approval_id`, e
o instante gravado quando há). A retomada preserva a informação de que o
cliente omitiu `paid_at`: no replay concorrente que roda dentro da transação
de gravação, dois instantes resolvidos internamente por chamadas diferentes
não são tratados como data explícita divergente — duas chamadas concorrentes
com a mesma chave e o mesmo corpo sem `paid_at` devolvem `201` + `201` com o
mesmo `id`. Qualquer divergência responde
`409 IDEMPOTENCY_CONFLICT`, sem gravar nem alterar o pagamento original.
**Replay concorrente (rework #5, 14/12/2026):** a baixa e a retomada
serializam por `tenant_id + Idempotency-Key` (`pg_advisory_xact_lock` via
`lockFinanceKey`, operação `settlement`) antes de procurar o pagamento já
gravado; a segunda requisição sempre vê o pagamento commitado pela primeira e
aplica exatamente a mesma comparação de corpo completo (parcela, valor,
`approval_id`, caixa, conta, método, referência e `paid_at` explícito) tanto na
pré-validação da retomada quanto dentro da transação que grava. Assim, duas
requisições simultâneas com a mesma chave e corpos divergentes resultam em
`201` + `409 IDEMPOTENCY_CONFLICT` (um único pagamento); com corpos idênticos,
`201` + `201` devolvendo o mesmo `id` (um único pagamento). O caso de duas
chaves distintas disputando o mesmo `approval_id` continua serializando pelo
`SELECT ... FOR UPDATE` da parcela e resulta em `201` + `409
APPROVAL_ALREADY_USED`.
Reusar a mesma `Idempotency-Key` com o corpo idêntico, mas de outro usuário que
não seja `approval.requested_by`, responde `403 APPROVAL_REQUESTER_MISMATCH`
(a chave não dá acesso ao resultado de outra pessoa) — vale tanto na baixa
nova quanto no replay. `GET /v1/finance/approvals` e
`GET /v1/finance/approvals/{id}` expõem o campo aditivo `consumed` (AP-2, ver
`finance-approvals-v1.md`) para a tela de Contas a pagar saber, sem tentar a
baixa, se um pedido já concedido já foi usado — inclusive sob retomada
concorrente, quando apenas uma das duas tentativas simultâneas de baixa com o
mesmo `approval_id` consegue gravar o pagamento e a outra responde
`409 APPROVAL_ALREADY_USED` (a checagem de consumo roda na mesma seção
travada por `SELECT ... FOR UPDATE` na parcela que serializa os escritores).

**Escopo da parcela (#261-A2, parecer `8a570be` P2):** antes de resolver a
direção do título (a pagar/a receber) e processar a baixa, a rota verifica o
escopo da parcela pelo título (`GetInstallmentDirection` →
`requireInstallmentScope`). Parcela existente fora do escopo do usuário
responde `404 FINANCE_REFERENCE_NOT_FOUND`, igual a parcela inexistente —
nunca `403`, que fica reservado à sessão/conta de empresa divergente da do
título (coerência, não visibilidade), descrito abaixo.

Quando informado, `cash_session_id` vincula a baixa a uma sessão de caixa
aberta do mesmo tenant. Uma baixa vinculada em dinheiro compõe o esperado
no caixa. Os demais métodos aparecem no detalhamento da conciliação.
O replay de uma baixa vinculada já registrada continua disponível após
o fechamento. Alterar o vínculo em uma chave já usada gera conflito.
[Contrato de sessões de caixa](finance-cash-sessions-v2.md).

**Escopo financeiro (#261-A2):** a empresa da sessão vem do ponto e a da conta
de `bank_account.company_id`; ambas precisam estar no escopo efetivo e ser
coerentes com a empresa do título (título legado sem CNPJ só no global; conta
sem empresa é legado e só no global). Sessão/conta fora do escopo restrito do
usuário respondem `404 FINANCE_REFERENCE_NOT_FOUND` — equivalência de
inexistência, sem revelar que a referência existe fora do alcance. Sessão/conta
visível, mas de empresa diferente da do título, responde
`403 FINANCE_SCOPE_DENIED` (rejeição de coerência, não de visibilidade), antes
de qualquer gravação; o replay revalida as referências do pagamento já
gravado, mesmo após revogação de escopo — inclusive trocando a chave para
sessão/conta divergente da gravada, que é `409 IDEMPOTENCY_CONFLICT`. Sem
escopo resolvido, `503 FINANCE_SCOPE_UNAVAILABLE`.

O gatilho `finance.validate_payment_balance` rejeita quando a soma dos
pagamentos da parcela excede o valor dela (`409 FINANCE_CONFLICT`), com o lock
`SELECT ... FOR UPDATE` serializando escritores concorrentes. Repetir a mesma
`Idempotency-Key` com o mesmo corpo devolve `201` com o mesmo `payment_id` sem
duplicar o lançamento; a chave de idempotência é persistida em
`finance.payment.idempotency_key`.

Em título **a receber**, a baixa grava `finance.settlement` e atualiza parcela
e título, com o mesmo comportamento da baixa a pagar. Sobrepagamento acima do
saldo da parcela e baixa em parcela sem saldo de principal respondem
`409 FINANCE_CONFLICT`; acima do teto de aprovação, `409 APPROVAL_REQUIRED` tem
precedência sobre a validação de saldo.

Resposta `201 Created` com o pagamento (`id`, `installment_id`,
`bank_account_id`, `amount_cents`, `paid_at`, `method`, `reference`,
`idempotency_key`, `cash_session_id`). O vínculo é `null` quando ausente.

## `GET /v1/finance/payments` e `GET /v1/finance/payments/{id}`

Status: implementado em 14/12/2026 (#269, F2-2 — Pagamentos somente leitura).
Exige `finance:read`. As duas rotas apenas leem: não gravam pagamento,
settlement, auditoria ou evento de outbox e não registram PII em log.

### Lista

`GET /v1/finance/payments` devolve `{"items":[...]}` paginado por cursor
estável em `paid_at, id`, em ordem **crescente** (`paid_at ASC, id ASC`). Quando
há outra página, inclui `next_cursor` (valor opaco) e a próxima página começa
estritamente depois do último par `(paid_at, id)` devolvido; repita os mesmos
filtros e o mesmo escopo. Uma página vazia responde `200 {"items":[]}` sem
`next_cursor`. `items` nunca é `null`.

Parâmetros opcionais, combináveis e informados no máximo uma vez cada:

| Parâmetro | Regra |
| --- | --- |
| `limit` | Inteiro positivo. Ausente ou acima de 1.000 usa 100. Não inteiro ou `<= 0` responde `400 VALIDATION_ERROR`. |
| `paid_from`, `paid_to` | Datas civis `AAAA-MM-DD` inclusivas em `America/Sao_Paulo`, comparadas ao instante `paid_at`. As duas pontas são inclusivas e independentes; `paid_from > paid_to` responde `400 VALIDATION_ERROR`. Exemplo: `paid_from=2026-12-05` pega de `2026-12-05T03:00:00Z` (00:00 BRT) até o fim do dia civil, não o instante UTC de mesmo dia anterior. |
| `method` | `cash`, `pix`, `bank_transfer`, `card` ou `boleto`. |
| `direction` | `receivable` ou `payable` (direção do título da parcela). |
| `company_id` | UUID da empresa. Para escopo global, filtra a empresa indicada (inclusive quando não há pagamentos, resultando em lista vazia). Para escopo restrito, continua limitado aos CNPJs permitidos: `company_id` fora do escopo devolve `200 {"items":[]}` sem revelar existência. Título legado sem CNPJ (`company_id: null`) nunca aparece para escopo restrito, mesmo sem filtro. |
| `cursor` | Valor opaco de `next_cursor` da página anterior. Inválido ou manipulado responde `400 VALIDATION_ERROR`. |

Parâmetro desconhecido ou repetido responde `400 VALIDATION_ERROR`. Sem escopo
financeiro resolvido no contexto, a rota falha fechada com
`503 FINANCE_SCOPE_UNAVAILABLE`.

### Detalhe

`GET /v1/finance/payments/{id}` devolve um item no mesmo formato da lista.
`id` inválido responde `400 VALIDATION_ERROR`. Pagamento inexistente, de outro
tenant ou fora do escopo restrito do usuário responde
`404 FINANCE_REFERENCE_NOT_FOUND`, igual ao inexistente; sem escopo resolvido,
`503 FINANCE_SCOPE_UNAVAILABLE`. Pagamento legado sem CNPJ é visível somente ao
escopo global.

### Payload do item

Valores monetários são inteiros em centavos; `paid_at` e `computed_at` são UTC
(RFC 3339); `interest_from` é data `AAAA-MM-DD` quando houver regra de encargo.
`party_name` é resolvido pelo serviço público do módulo Party no tenant do
contexto (`party.Repository.Names`, sem `JOIN` entre schemas) e é `null` quando
`party_id` é nulo ou não resolve. `company_id`, `party_id`, `reference`,
`bank_account_id`, `cash_session_id`, `rule_id`, `rule_version`, `interest_from`
e `computed_at` são `null` quando ausentes.

```json
{
  "id": "<payment uuid>",
  "installment_id": "<installment uuid>",
  "title_id": "<title uuid>",
  "company_id": "<company uuid>",
  "direction": "payable",
  "party_id": "<party uuid>",
  "party_name": "Fornecedor Fictício",
  "amount_cents": 25600,
  "principal_amount_cents": 25000,
  "paid_at": "2026-12-05T03:00:00Z",
  "method": "cash",
  "reference": null,
  "bank_account_id": null,
  "cash_session_id": null,
  "settlement_id": "<settlement uuid>",
  "payment_amount_cents": 25600,
  "principal_before_cents": 25000,
  "principal_after_cents": 0,
  "penalty_total_cents": 500,
  "interest_total_cents": 100,
  "discount_total_cents": 0,
  "penalty_paid_cents": 500,
  "interest_paid_cents": 100,
  "principal_paid_cents": 25000,
  "principal_written_off_cents": 0,
  "charges_paid_cents": 600,
  "total_due_cents": 25600,
  "days_late": 4,
  "grace_days": 0,
  "rule_id": "<charge_rule uuid>",
  "rule_version": 1,
  "interest_from": "2026-12-01",
  "computed_at": "2026-12-05T03:00:00Z",
  "reversed": false,
  "reversal": null
}
```

Campos do pagamento: `id`, `installment_id`, `title_id`, `company_id`,
`direction`, `party_id`, `party_name`, `amount_cents` (dinheiro da baixa),
`principal_amount_cents` (parte que abate principal), `paid_at`, `method`,
`reference`, `bank_account_id`, `cash_session_id`. Composição do settlement:
`settlement_id`, `payment_amount_cents`, `principal_before_cents`,
`principal_after_cents`, `penalty_total_cents`, `interest_total_cents`,
`discount_total_cents`, `penalty_paid_cents`, `interest_paid_cents`,
`principal_paid_cents`, `principal_written_off_cents`, `charges_paid_cents`,
`total_due_cents`, `days_late`, `grace_days`, `rule_id`, `rule_version`,
`interest_from`, `computed_at`.

**Campos aditivos `reversed`/`reversal` (ADR 0066 §7.2, implementado em
14/12/2026 junto com o estorno auditado da #284):** `reversed` é `true` quando
o pagamento tem um estorno gravado; `reversal` é `null` quando nunca foi
estornado e, caso contrário, traz `reversal_id`, `reason_code`,
`reversed_cents`, `principal_restored_cents` e `reversed_at` (UTC). O campo
`note` do estorno nunca aparece aqui, só na tabela de estorno (ADR 0066 §1.2).
Nota de nomenclatura: o mesmo valor estornado aparece como
`payment_amount_reversed_cents` em `GET /v1/finance/titles/{id}/settlements` e
na resposta do `POST .../reversal`; o conteúdo é o mesmo.
`paid_cents`/`balance_cents` por parcela e por título (`GET /titles/{id}`,
`GET /titles/{id}/installments`) passam a ser líquidos de estornos
(ADR 0066 §4.2): um pagamento estornado deixa de contar como recebido/pago
para o saldo, mesmo continuando visível (e marcado `reversed: true`) na
listagem e no detalhe de pagamentos.

**Baixa legada sem settlement:** quando não existe linha em
`finance.settlement`, `settlement_id`, `rule_id`, `rule_version`,
`interest_from` e `computed_at` são `null`; `payment_amount_cents` e
`total_due_cents` repetem `amount_cents`; `principal_paid_cents` usa o
principal legado (`payment.principal_amount`, que no legado é igual a
`amount`); `principal_before_cents`, `principal_after_cents` e os campos de
multa, juros, desconto, encargos pagos e principal baixado por desconto ficam
zerados. A semântica das composições existentes em
`GET /v1/finance/titles/{id}/settlements` não muda.

## `GET /v1/finance/payments/export.csv`

Status: implementado em 15/12/2026 (#270, F2-4 — exportação CSV de Pagamentos
com escopo; decisões CSV-1/CSV-2 aprovadas). Exige `finance:read` e usa
exatamente os mesmos filtros e o mesmo escopo da listagem `GET
/v1/finance/payments`, em streaming e sem paginação.

### Parâmetros

Aceita os mesmos parâmetros de filtro da lista, combináveis e no máximo uma vez
cada: `paid_from`, `paid_to` (datas civis `AAAA-MM-DD` inclusivas em
`America/Sao_Paulo`), `method` (`cash`, `pix`, `bank_transfer`, `card`,
`boleto`), `direction` (`receivable`, `payable`) e `company_id` (UUID da
empresa; no escopo global filtra a empresa, no restrito só dentro dos CNPJs
permitidos e fora do escopo devolve CSV vazio). **Não** aceita `limit` nem
`cursor` (a exportação devolve todas as linhas elegíveis); a mera presença da
chave `limit` ou `cursor` na query string, mesmo vazia (`?limit=`, `?cursor=`),
já responde `400 VALIDATION_ERROR`, sem exigir valor. Qualquer parâmetro
desconhecido, repetido, inválido, `paid_from > paid_to`, `limit` ou `cursor`
responde `400 VALIDATION_ERROR` antes de qualquer escrita. Título legado sem
CNPJ (`company_id` vazio) só aparece para escopo global; sem escopo financeiro
resolvido a rota falha fechada com `503 FINANCE_SCOPE_UNAVAILABLE` (envelope
JSON, sem iniciar o CSV).

### Resposta e formato (CSV-1/CSV-2)

Sucesso responde `200 OK` com:

- `Content-Type: text/csv; charset=utf-8`
- `Content-Disposition: attachment; filename="pagamentos-AAAA-MM-DD.csv"`, onde
  `AAAA-MM-DD` é a data civil de geração em `America/Sao_Paulo`;
- `X-Export-Generated-At` em UTC no formato RFC 3339 (pode incluir fração de
  segundo);
- `Cache-Control: no-store` e `X-Content-Type-Options: nosniff`.

O arquivo é UTF-8 **com BOM** (`EF BB BF`), separador `;`, linhas terminadas
em CRLF (RFC 4180) e a primeira linha é o cabeçalho abaixo. Valores textuais
com `;`, aspas, CR ou LF são citados conforme RFC 4180; campos opcionais
ausentes ficam vazios (nunca a palavra `null`). Os únicos textos livres,
`party_name` e `reference`, quando iniciados por `=`, `+`, `-`, `@`, TAB ou CR,
recebem um apóstrofo `'` como prefixo de neutralização de fórmulas; UUIDs,
enums, datas, booleanos (`true`/`false`) e inteiros em centavos não são
alterados. Instantes `paid_at`, `computed_at` e `reversed_at` são UTC em
RFC 3339 (com fração quando existir); `interest_from` é data civil
`AAAA-MM-DD`. Montantes são inteiros em centavos (`*_cents`). As linhas são
ordenadas por `paid_at ASC, id ASC`, como a lista.

Colunas, nesta ordem (39):

```text
id;installment_id;title_id;company_id;direction;party_id;party_name;amount_cents;principal_amount_cents;paid_at;method;reference;bank_account_id;cash_session_id;settlement_id;payment_amount_cents;principal_before_cents;principal_after_cents;penalty_total_cents;interest_total_cents;discount_total_cents;penalty_paid_cents;interest_paid_cents;principal_paid_cents;principal_written_off_cents;charges_paid_cents;total_due_cents;days_late;grace_days;rule_id;rule_version;interest_from;computed_at;reversed;reversal_id;reversal_reason_code;reversed_cents;principal_restored_cents;reversed_at
```

A semântica de cada coluna é a mesma de `GET /v1/finance/payments` (#269):
`party_name` vem do serviço Party (vazio quando `party_id` é vazio/ausente),
legado sem settlement mantém a composição zerada e `payment_amount_cents`/
`total_due_cents` iguais a `amount_cents`, `principal_paid_cents` igual a
`principal_amount_cents`. Campos de estorno são achatados do objeto `reversal`:
`reversed=true` traz `reversal_id`, `reversal_reason_code` (espelha
`reversal.reason_code`), `reversed_cents` (mesmo valor de
`reversal.reversed_cents`/`payment_amount_reversed_cents`), `principal_restored_cents`
e `reversed_at`; sem estorno, `reversed=false`, `reversal_id`/
`reversal_reason_code`/`reversed_at` vazios e os dois `*_cents` de estorno
valem `0`. A `note` do estorno nunca é exportada. Exportação vazia responde
BOM + cabeçalho, sem linhas de dados.

### Streaming, auditoria e efeitos

A exportação lê em chunks limitados por cursor `(paid_at, id)` e descarrega
cada chunk no cliente sem carregar todas as linhas em memória. Ao final grava
uma única entrada append-only em `audit.log` com `action =
finance.payments.exported`, `resource_type = finance.payment`, `resource_id`
nulo, `outcome = success`, ator do principal autenticado e `detail` contendo
apenas `paid_from`, `paid_to`, `method`, `direction`, `company_id` (filtros
aplicados; `null` quando ausentes), `scope` (`global` ou `restricted`),
`row_count` e `generated_at` (UTC). `party_name`, `reference`, `note` e dados
pessoais nunca entram no log; a rota não publica evento de outbox e não altera
pagamentos, settlements ou estornos. Requisições recusadas (400/401/403/503)
ou interrompidas por falha de escrita não gravam auditoria.

Erros antes do início do CSV usam o envelope JSON `{code, message, details,
traceId}`: `400 VALIDATION_ERROR`, `401 AUTHENTICATION_REQUIRED`, `403
PERMISSION_DENIED` (sem `finance:read`), `403 FINANCE_SCOPE_DENIED` (empresa
ativa fora do escopo), `503 FINANCE_SCOPE_UNAVAILABLE` e `503
FINANCE_UNAVAILABLE`. Essas falhas acontecem sempre antes da primeira escrita
(BOM/cabeçalho): a primeira página de pagamentos é consultada e enriquecida
(nomes de Party) antes de qualquer byte sair, então nenhuma delas chega a
devolver `200` com um CSV apenas com cabeçalho.

Falha depois de iniciado o streaming (BOM/cabeçalho ou alguma linha já
escritos) **não** termina a resposta de forma aparentemente íntegra: a conexão
é interrompida abruptamente (sem *trailer* de encerramento), de forma
detectável pelo cliente como erro de leitura, nunca como um CSV completo. Não
há envelope JSON nesse caso (o `200` e os headers já foram enviados) e nenhuma
auditoria de sucesso é gravada.

### Prazo de escrita e teto total (#335, follow-up da #270)

O `WriteTimeout` global do servidor (15 s, contado desde o início da
requisição) corta exportações grandes mesmo com um leitor lento mas
progressivo — provado em hml com ~100 mil linhas (~33 MB), cortado em ~15 s
(~93,8 mil linhas) com `http_export_aborted stage=flush`. Só nesta rota, o
prazo de escrita da conexão é renovado a cada lote/flush do CSV (a cada
`Write`, via `http.ResponseController.SetWriteDeadline`), em vez de fixo desde
o início da requisição.

A renovação por lote tem **dois limites simultâneos**, e o socket é sempre
armado para o **menor dos dois** (clamp): `agora + 15 s` (a janela por lote,
igual ao `WriteTimeout` global) **e** o prazo do contexto da exportação
(teto total, ver abaixo). Perto do fim do teto total, o prazo armado no
socket fica mais curto que 15 s — sem esse clamp, uma escrita já bloqueada
poderia ultrapassar o teto total em até 15 s, porque o socket nunca saberia
do prazo do contexto (achado P2, parecer r1 da #335). Entre lotes, o handler
também verifica o contexto diretamente (`ctx.Err()`) antes de tentar a
próxima escrita, para não depender só do socket.

Um leitor parado continua sendo cortado: sem progresso, a escrita (ou o
*flush* subsequente) do lote corrente estoura o prazo armado e a conexão é
interrompida como descrito acima. A etapa registrada em log/métrica
(`http_export_aborted`) é definida pelo ponto exato da falha, não por quando
ela é observada:
- falha na escrita/flush de qualquer lote do corpo, incluindo o BOM inicial
  e o cabeçalho CSV → `stage=flush`;
- falha ao consultar o próximo lote no banco → `stage=query`;
- falha ao resolver nomes de partes (fornecedor/cliente) do lote →
  `stage=party`;
- falha ao gravar a auditoria de sucesso ao final → `stage=audit`.

Propagar corretamente o erro do `Flush` exige que o `ResponseController`
chegue à conexão HTTP real por trás do `statusRecorder` do log de acesso: o
`statusRecorder` implementa `FlushError() error` (não só `http.Flusher`, que
não devolve erro) especificamente para isso — sem o `FlushError`, o
`ResponseController.Flush()` resolve para o `http.Flusher` sem erro do
recorder antes de chegar à conexão real, e uma falha de flush (ex.: timeout
de escrita) é silenciosamente tratada como sucesso, chegando mais tarde como
uma falha de auditoria (`stage=audit`) em vez da etapa real (`stage=flush`)
— achado P2 do parecer r2 da #335. O `WriteTimeout` global das demais rotas
não muda.

Além da renovação por lote, a exportação tem um teto total documentado de
**5 minutos**, contados após a validação dos filtros — o prazo do contexto da
exportação começa no handler, depois dos filtros e antes da primeira consulta
(via contexto), não no início da requisição HTTP. Cada escrita tem até
**15 segundos** dentro desse prazo: o socket é armado para o menor valor entre
`agora + 15 s` e o tempo restante até o teto total (o clamp descrito acima).
O teto encerra o export mesmo com um leitor sempre progressivo — generoso para
~100 mil linhas, com folga para volumes maiores. Estourar esse teto durante a
consulta ao banco aparece como `stage=query`; durante a escrita/flush de um
lote, como `stage=flush` (pelo clamp acima); durante a auditoria final, como
`stage=audit` — sempre pela mesma via de aborto já existente.

## `POST /v1/finance/payments/{payment_id}/reversal`

Status: implementado em 14/12/2026 (issue #284, Trello 996WOQIJ, [ADR
0066](../adr/0066-estorno-auditado-baixa-financeiro.md)). Estorno auditado de
uma baixa (pagamento) existente.

Exige a permissão própria **`finance:reverse_payment`** (ADR 0066 P3) —
deliberadamente separada de `finance:write`; ter `finance:write` não basta, e
quem fez a baixa original pode estorná-la (não há segundo aprovador nesta
fatia). Exige o cabeçalho `Idempotency-Key` (1 a 200 caracteres); ausente ou
fora do tamanho responde `400 VALIDATION_ERROR`.

```json
{"reason_code":"erro_operacional","note":"observação interna opcional"}
```

| Campo | Regra |
| --- | --- |
| `reason_code` | Obrigatório, vocabulário controlado. Ausente ou inválido responde `400 VALIDATION_ERROR`. |
| `note` | Opcional, até 500 caracteres. Acima disso responde `400 VALIDATION_ERROR`. **Nunca é logada, auditada, enviada ao outbox nem devolvida em nenhuma resposta** — é dado livre, pode conter PII, e fica só na tabela de estorno (ADR 0066 §1.2). |

Comportamento (ADR 0066 P1–P6):

- **Somente a baixa íntegra e mais recente:** só a última baixa não estornada
  da parcela (LIFO) pode ser estornada; tentar estornar uma baixa anterior
  responde `409 REVERSAL_NOT_LATEST`. Não há estorno parcial.
- **Escopo por CNPJ:** pagamento inexistente, de outro tenant ou fora do
  escopo restrito do usuário responde `404 FINANCE_REFERENCE_NOT_FOUND`, sem
  revelar existência; sem escopo resolvido, `503 FINANCE_SCOPE_UNAVAILABLE`.
- **Sessão de caixa (P4):** se o pagamento foi baixado numa sessão de caixa
  ainda aberta, o estorno ajusta o total líquido esperado da sessão por
  compensação (sem gravar `cash_movement` automático). Se a sessão já está
  fechada mas fora de um lote de conferência ativo, o estorno é permitido e o
  snapshot congelado da sessão (`expected_amount`/`counted_amount`/
  `difference_amount`) não muda. Se a sessão está vinculada a um lote de
  conferência ainda ativo (`cash_batch_item.released_at IS NULL`), o estorno é
  bloqueado com `409 REVERSAL_CASH_SESSION_IN_BATCH`.
- **Recálculo de saldo/status:** o principal restaurado volta ao saldo da
  parcela e do título; `paid_cents`/`balance_cents` e o `status` da parcela e
  do título são recalculados líquidos do estorno (ADR 0066 §4.2).
- **`reversed_at`:** sempre o instante do servidor no momento do estorno,
  nunca informado pelo chamador (P6).
- **Idempotência:** repetir a mesma `Idempotency-Key` com o mesmo corpo
  devolve o mesmo resultado; reutilizá-la com corpo diferente responde
  `409 IDEMPOTENCY_CONFLICT`. Pagamento já estornado responde
  `409 REVERSAL_ALREADY_EXISTS`.

Resposta `201 Created`:

```json
{
  "reversal_id": "<uuid>",
  "payment_id": "<uuid>",
  "settlement_id": "<uuid ou null>",
  "installment_id": "<uuid>",
  "reason_code": "erro_operacional",
  "payment_amount_reversed_cents": 25600,
  "penalty_reversed_cents": 500,
  "interest_reversed_cents": 100,
  "principal_reversed_cents": 25000,
  "written_off_reversed_cents": 0,
  "principal_restored_cents": 25000,
  "principal_before_cents": 0,
  "principal_after_cents": 25000,
  "reversed_by": "<user uuid>",
  "reversed_at": "2026-12-14T18:00:00Z"
}
```

A resposta nunca inclui `note`. `settlement_id` é o settlement da baixa
estornada ou `null` em pagamento legado sem settlement (mesmo vínculo gravado em
`finance.payment_reversal` e enviado em auditoria/evento).

## `PATCH /v1/finance/titles/{id}/cost-center`

Status: implementado, 02/12/2026 (issue #147 / FIN-01D, commit `b1941e5`;
decisão de Ronaldo: opção B do [ADR 0054 §5](../adr/0054-centro-custo-por-cnpj.md)).

Exige `finance:write` (nenhuma permissão nova) e o cabeçalho `Idempotency-Key`
(1 a 200 caracteres). Reclassifica o centro de custo de um título **existente**;
é a única alteração de título permitida nesta fatia.

```json
{"cost_center_id":"<uuid>","expected_version":1,"reason_code":"correcao_classificacao"}
```

| Campo | Regra |
| --- | --- |
| `cost_center_id` | UUID de centro da empresa do contexto. Ausente, `null` ou vazio remove o centro (título sem centro continua válido). |
| `expected_version` | Obrigatório, inteiro positivo: a `version` lida do título (concorrência otimista). |
| `reason_code` | Obrigatório, vocabulário controlado `^[a-z][a-z0-9_]{1,63}$`. Nunca texto livre nem PII. |

Resposta `200 OK` com o título atualizado (`version` incrementada em 1).

Comportamento:

- **Concorrência otimista:** a gravação só ocorre se `version` do título for
  igual a `expected_version`; caso contrário `409 VERSION_CONFLICT`. Em
  disputa real entre duas requisições na mesma versão, exatamente uma vence.
- **Replay idempotente:** repetir a mesma `Idempotency-Key` com o mesmo título e
  o mesmo destino devolve o mesmo resultado, sem nova versão e sem nova linha
  de auditoria. Mesma chave com outro título ou outro destino responde
  `409 IDEMPOTENCY_CONFLICT`. A chave é única por tenant.
- **Auditoria:** na mesma transação grava-se uma entrada append-only em
  `audit.log` com `action = finance.title.cost_center_reclassified`,
  `resource_type = finance.title`, `resource_id` do título e detalhe com
  `before_cost_center_id`, `after_cost_center_id`, `reason_code` e
  `expected_version`. Só identificadores e código controlado: sem PII.
- **Grant restrito:** `amparius_app` recebe `UPDATE` somente nas colunas
  `cost_center_id`, `cost_center_reclass_idempotency_key`, `updated_at` e
  `version` de `finance.title` (migration `0054`). Nenhuma outra coluna do
  título é gravável.
- **Isolamento:** tenant vem do principal e a RLS vale na leitura e na
  gravação; título de outro tenant responde `404 FINANCE_REFERENCE_NOT_FOUND`.
  O gatilho de `0047` rejeita centro de outra empresa ou de outro tenant.

Erros específicos: `400 VALIDATION_ERROR` (`Idempotency-Key`, `id`,
`cost_center_id`, `expected_version` ou `reason_code` ausente/inválido),
`404 FINANCE_REFERENCE_NOT_FOUND`, `409 VERSION_CONFLICT`,
`409 IDEMPOTENCY_CONFLICT`, `409 FINANCE_COMPANY_MISMATCH` (ver adendo).

Limite: sem tela nem cliente web nesta fatia; a UI de reclassificação é
trabalho posterior.

### Adendo — #273 v4, fatia A

- **Regra de negócio (decisão de Ronaldo, 16/12/2026): reclassificação
  cross-empresa não existe.** `PATCH` só é aceito quando a empresa ativa da
  sessão (`app.company_id`) é a própria empresa do título
  (`title.company_id`, gravada na criação e imutável). Divergente →
  **`409 FINANCE_COMPANY_MISMATCH`**, checado no `Repository` antes de
  qualquer escrita; título e `audit.log` permanecem intactos. A UI orienta
  o usuário a trocar a empresa ativa (seletor já existente na navegação) em
  vez de mostrar um erro genérico. Essa regra elimina pela raiz os três
  problemas que a v3 tentava mitigar com uma função `SECURITY DEFINER`:
  como a escrita só roda quando empresa ativa = empresa do título, (a) não
  é preciso nenhuma visibilidade elevada para checar o centro de destino —
  a RLS normal da empresa ativa já enxerga tudo que a operação precisa; (b)
  não é preciso checar `finance:write` numa empresa-alvo diferente, porque
  não existe empresa-alvo diferente; (c) `audit.normalizeEntry`
  (`audit.go:192-199`) **não muda** — `principal.CompanyID` e a empresa do
  recurso sempre coincidem por construção.
- **Fronteira de empresa (defesa redundante, migration `0081`):** o gatilho
  de `0047` passa a comparar contra `NEW.company_id` (em vez de depender
  implicitamente de `current_setting`) só como segunda camada — nunca
  precisa enxergar linha de empresa diferente da sessão, porque a regra
  acima já bloqueia essa situação antes do `UPDATE`/`INSERT`. **Sem função
  `SECURITY DEFINER`, sem bypass de RLS, sem `GRANT` novo.** Um preflight
  somente leitura (sem correção automática, consulta comum) lista títulos
  cujo centro atual já diverge da empresa do título, herdados de antes
  desta correção.
- **Leitura cross-empresa continua possível** (`cost_center_name` na
  projeção do título e no histórico, ver seções abaixo) — usa
  `AllowsEffectiveForCompany` (já existente, `effective_permission.go:138`)
  para confirmar `finance:read` na empresa do título antes de abrir uma
  transação só de leitura escopada (`db.WithCompany` + `SET TRANSACTION
  READ ONLY`), sem privilégio elevado de banco.
- **Janela de idempotência:** como só a última `Idempotency-Key` fica
  gravada por título, o replay de uma chave deixa de funcionar assim que
  outra reclassificação do mesmo título ocorrer depois dela. Limitação
  aceita e documentada, sem mudança de código.
- **Título cancelado:** a API bloqueia a reclassificação de centro
  em título `cancelled`, com `409 TITLE_CANCELLED` (mesmo código já usado
  para categoria em #272), espelhado na UI.

O PATCH resolve o escopo e verifica a visibilidade do título antes da
fronteira da empresa ativa. Um centro de destino inexistente ou invisível
retorna o mesmo 404. Título visível sem empresa retorna 409
`FINANCE_COMPANY_MISMATCH` com `details.company_id: null`. Em outros
mismatches o campo traz o UUID da empresa do título.

## `GET /v1/finance/cost-centers` (#273 v4)

Desenho em
[financeiro-273-centro-de-custo.md](../design/financeiro-273-centro-de-custo.md).
Não depende de migração de RLS — `finance.cost_center` mantém a RLS atual
(tenant + `app.company_id`, migration `0047`). Exige `finance:read`. Depende
só da migration `0081` (correção de trigger, defesa redundante — ver adendo
acima), sem função nova.

Query: `company_id` (**obrigatório**, UUID — ausente/inválido:
`400 VALIDATION_ERROR`), `status` (`active`/`inactive`, opcional),
`limit`/`offset` (mesmo padrão de `/v1/finance/categories`).

- Empresa fora do escopo financeiro, inexistente ou pertencente a outro
  tenant retorna o mesmo `404 FINANCE_REFERENCE_NOT_FOUND`. O resolvedor
  público do Identity confirma a existência no tenant.
- Empresa existente no escopo retorna `403 FINANCE_SCOPE_DENIED` quando
  falta `finance:read` efetivo nessa empresa. Com autorização e sem centros
  cadastrados, a resposta é `200` com lista vazia.
- Empresa confirmada: aplica `db.WithCompany` e lista sob a RLS existente de
  `finance.cost_center`, filtrada só por aquele CNPJ. Sem fan-out
  cross-empresa — uma chamada sempre cobre uma única empresa.
- Ordenação: `code, name, id` (estável).

Resposta com `items` e `next_offset` (nulo ao fim). Cada item contém
`id`, `company_id`, `code`, `name`, `status` e `version`.
Sem `company_name` — quando necessário, a UI resolve o nome da empresa
separadamente (contrato interno `CompanyNameResolver`, não exposto aqui).

## `GET /v1/finance/titles/{id}/cost-center-history` (#273 v4)

Exige `finance:read` e resolve a visibilidade do título. Antes de ler a
auditoria, confirma `finance:read` efetivo na empresa do título. Título
ausente, invisível, legado sem empresa ou cuja empresa não conceda essa
permissão retorna o mesmo `404 FINANCE_REFERENCE_NOT_FOUND`, sem linhas de
histórico. A rota mantém as verificações de sessão e empresa ativa do
middleware financeiro.

Lê somente eventos `finance.title.cost_center_reclassified` com
`outcome = success`, do título e tenant solicitados, em ordem
`occurred_at DESC, id DESC`. Aceita `limit` (padrão 50, máximo 100) e
`offset` (padrão 0). Responde com `items` e `next_offset` (nulo ao fim).

Cada item contém `occurred_at`, `actor_user_id`, `actor_name`,
`before_cost_center_id`, `before_cost_center_name`, `after_cost_center_id`,
`after_cost_center_name`, `after_cost_center_status` e `reason_code`.
IDs de centro vazios ou ausentes tornam-se nulos. O servidor resolve nomes
de ator em lote e nomes/status de centro sob a RLS da empresa do título,
incluindo centros inativos. Nome de ator indisponível é a string vazia.
Nome/status de centro indisponível é nulo. A UI usa um rótulo de reserva
para nomes indisponíveis. O cliente não precisa de permissão de Identity
nem recebe o detalhe bruto da auditoria.

## `cost_center_name`/`cost_center_status` em título (#273 v4)

`GET /v1/finance/titles` e `GET /v1/finance/titles/{id}` passam a incluir
`cost_center_name` e `cost_center_status` ao lado do `cost_center_id` já
existente, mesmo padrão de `category_name`/`category_status`. Para título
da empresa ativa, `LEFT JOIN` direto (mesma RLS da sessão, sem gap). Para
título de empresa diferente (leitor global), checa `finance:read` efetivo
na empresa do título via `AllowsEffectiveForCompany`
(`effective_permission.go:138`) e, só então, resolve nome/status numa
transação só de leitura escopada por `db.WithCompany(ctx,
título.company_id)`; sem essa permissão, os campos vêm `null` (nunca o
UUID cru, nunca erro). Sem função `SECURITY DEFINER`, sem `GRANT`
privilegiado, sem migração nova além da `0081` (defesa redundante do
trigger, item independente desta leitura).

## Erros

Envelope `{code, message, details, traceId}`.

| Código | HTTP | Quando |
| --- | --- | --- |
| `AUTHENTICATION_REQUIRED` | 401 | credencial ausente ou inválida |
| `SCOPE_FORBIDDEN` | 403 | empresa/tenant fora do escopo do principal |
| `PERMISSION_DENIED` | 403 | papel sem `finance:read`/`finance:write`/`finance:reverse_payment` |
| `FINANCE_SCOPE_DENIED` | 403 | empresa ativa da sessão fora do escopo financeiro do usuário, empresa do principal fora do escopo na criação de título, ou sessão de caixa/conta visível com empresa divergente da do título (coerência) |
| `FINANCE_SCOPE_UNAVAILABLE` | 503 | escopo financeiro não resolvido (fail-closed) |
| `VALIDATION_ERROR` | 400 | corpo, campo, pagamento ou filtro inválido (`limit`, `cursor`, `paid_from`/`paid_to`, `method`, `direction`, `company_id`), `Idempotency-Key` ausente/inválida, consulta de duplicata sem os campos mínimos, `reason_code` ausente/inválido ou `note` acima de 500 caracteres no estorno |
| `FINANCE_REFERENCE_NOT_FOUND` | 404 | título, parcela, pagamento, **contraparte** ou referência inexistente, de outro tenant, **ou alvo (título, parcela, pagamento, sessão, conta) fora do escopo restrito do usuário** — mesma equivalência de inexistente |
| `FINANCE_CONFLICT` | 409 | domínio rejeitado, sobrepagamento ou duplicidade |
| `CASH_SESSION_ALREADY_CLOSED` | 409 | nova baixa vinculada a caixa fechado |
| `REVERSAL_NOT_LATEST` | 409 | tentativa de estornar uma baixa que não é a última não estornada da parcela (ADR 0066 P5) |
| `REVERSAL_ALREADY_EXISTS` | 409 | pagamento já estornado |
| `REVERSAL_CASH_SESSION_IN_BATCH` | 409 | sessão de caixa do pagamento vinculada a lote de conferência ainda ativo (ADR 0066 P4) |
| `IDEMPOTENCY_CONFLICT` | 409 | chave de baixa reutilizada com outro vínculo ou corpo incompatível com uma baixa vinculada; chave de reclassificação reutilizada com outro título ou destino; chave de criação de título reutilizada com título ou parcelas divergentes; chave de estorno reutilizada com corpo diferente |
| `VERSION_CONFLICT` | 409 | `expected_version` diferente da versão atual do título na reclassificação de centro de custo |
| `FINANCE_UNAVAILABLE` | 503 | repositório indisponível; na criação de título com `party_id`, também a validação de contraparte não configurada (`ErrPartyValidationUnavailable`) — nada é gravado |

Nenhuma mensagem de erro inclui PII.

## Limite da fatia

A jornada contrato → ordem de serviço → agenda (funeral) e a consulta de
título com parcelas continuam em fatias próprias da #76. O financeiro
compartilha o mesmo repositório do modo desenvolvimento (`/_dev/finance/*`),
que permanece fora do edge público.

A integração financeira da Loja 04 deve exibir a abrangência de grupo
econômico enquanto o modelo for tenant-wide. Veja o [recorte e a verificação
da #79](../design/mvp-store-dashboard-read-evidence.md).

## Configuração do teto de aprovação (FIN-03F)

- `POST /v1/finance/payment-thresholds` recebe `amount_cents` positivo,
  `valid_from` obrigatório e `valid_to` opcional. As datas usam
  `YYYY-MM-DD` e os limites são inclusivos. `company_id` omitido ou nulo
  configura o teto do tenant e exige uma concessão global. A criação
  retorna 201 com `id`, `company_id`, `amount_cents`, `valid_from`,
  `valid_to` e `version`.
- `PATCH /v1/finance/payment-thresholds/{id}` recebe `valid_to` e
  `expected_version` e retorna 200 com a nova versão. A data deve ser
  igual ou posterior ao início e pode apenas manter ou reduzir um
  período já delimitado.
- As duas rotas exigem `finance:configure_approval_threshold`. Uma
  concessão restrita à empresa vale para o teto da empresa ativa.
  Edições com versão desatualizada retornam 409 `VERSION_CONFLICT`.
  Vigências sobrepostas no mesmo escopo retornam 409
  `PAYMENT_THRESHOLD_OVERLAP`. Um ID fora do escopo retorna 404
  para quem passou pela verificação de permissão da rota.
- Na baixa a pagar, o teto vigente da empresa tem precedência sobre o
  do tenant. Valores iguais ou abaixo do teto passam direto. Sem teto
  vigente ou acima do teto, a baixa exige aprovação de outro usuário.
- A vigência do teto é comparada com a **data civil do pagamento em
  America/Sao_Paulo** (o `paid_at` convertido para o fuso do módulo antes
  de virar data, a mesma convenção do ADR 0058 §2.2 para
  `finance.charge_rule`), com `valid_from` e `valid_to` inclusivos: o
  teto vale o dia inteiro de `valid_to` e deixa de valer no dia
  seguinte.

## Adendo #274 — conta bancária na baixa (proposta, 16/12/2026)

O campo `bank_account_id` continua opcional e comparado no replay da mesma
`Idempotency-Key`. A v2 (decisão do Líder, 16/12/2026) acrescenta regras
restritas à **escrita nova**:

- **Conta inativa:** escrita nova com `bank_account_id` de conta `inactive`
  → `409 BANK_ACCOUNT_INACTIVE`, sem pagamento/settlement/auditoria (vale para
  AR e AP, inclusive retomada de aprovação). Replay idempotente válido de
  pagamento já gravado cuja conta foi depois desativada continua `201`; corpo
  divergente → `409 IDEMPOTENCY_CONFLICT`.
- **Título legado sem empresa:** escrita nova com `bank_account_id` em título
  `company_id NULL` → `409 BANK_ACCOUNT_COMPANY_REQUIRED`, sem gravação.
  Conta legada sem empresa em título com empresa continua `403
  FINANCE_SCOPE_DENIED` (contrato existente de `cash_scope.go`). Título legado
  sem conta segue baixando como hoje; replay antigo permanece válido.
- `requirePaymentReferencesScope` (`404` invisível/fora do escopo, `403`
  coerência) continua rodando antes das guardas novas.

**v3/v4 (decisões do Líder/Analista, 16/12/2026):**

- **AP — ordem obrigatória e fronteira transacional única:** em
  `SettlePayableInstallment` (com/sem `approval_id`), dentro de **uma única
  transação** `WithTenantTx` e de **um único lock canônico** por
  tenant+`Idempotency-Key` (`payment-release`), na ordem:
  1. pagamento existente pela chave (`paymentByKey`): replay idêntico devolve
     o pagamento original (`201`) sem consultar teto, sem criar aprovação e
     sem `APPROVAL_REQUIRED`; divergente → `409 IDEMPOTENCY_CONFLICT`;
  2. pedido de aprovação existente pela mesma chave (`approvalByKey`):
     idêntico devolve `409 APPROVAL_REQUIRED` com o **`approval_id` original**,
     sem linha nova, **sem revalidar conta ativa e sem consultar teto**
     (mesmo com a conta desativada depois); divergente → `409
     IDEMPOTENCY_CONFLICT`;
  3. só quando não há pagamento nem pedido aplicam-se as guardas de pedido
     novo (conta ativa → `409 BANK_ACCOUNT_INACTIVE`; título com empresa →
     `409 BANK_ACCOUNT_COMPANY_REQUIRED`), a decisão de teto
     (`resolvePaymentThresholdCents` no mesmo `tx`) e a escrita (aprovação via
     `requestPaymentApprovalTx` **ou** pagamento/settlement via
     `settleInstallmentTx`, com auditoria atômica) na mesma transação.
  `POST /payments` e `POST /approvals` (`installment_id`) usam o mesmo lock
  canônico; retries concorrentes com a mesma chave, mesmo com mudança de teto
  entre tentativas, produzem um único desfecho (um `payment` ou um `approval`,
  nunca ambos); existindo pagamento, o retry devolve-o sem criar aprovação.
- **Conta persistida na aprovação:** o pedido de aprovação AP guarda
  `bank_account_id` quando disponível (migration `0083`, campo nullable em
  `finance.approval`, FK composta, append-only preservado); o `409
  APPROVAL_REQUIRED` devolve `details.bank_account_id` e
  `GET /v1/finance/approvals` devolve o campo. Via API, conta de outro tenant
  → `404 FINANCE_REFERENCE_NOT_FOUND`; conta do mesmo tenant em empresa errada
  → `403 FINANCE_SCOPE_DENIED`. Na retomada, o client pré-seleciona a conta
  persistida se estiver disponível; se não estiver (ou a lista falhar), exige
  seleção explícita (conta ativa substituta ou "Baixar sem conta" explícito) e
  nunca descarta a conta silenciosamente; retomar com conta inativa no corpo →
  `409 BANK_ACCOUNT_INACTIVE`. Detalhes no adendo de
  [finance-approvals-v1.md](finance-approvals-v1.md) e em
  [finance-bank-accounts-v1.md](finance-bank-accounts-v1.md). Adendo à ADR
  0058: "Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP"
  (referenciando §§1, 3, 7, 8 e 10).

No client web, `web/staging/client-api.js` (`settleInstallment`) deve passar a
ler e enviar `bank_account_id` (hoje o campo é descartado), e o diálogo de
baixa oferece select de contas ativas `checking`/`savings` da empresa do
título para métodos eletrônicos (`pix`, `bank_transfer`, `card`, `boleto` —
`cash` não exibe; sem conta persistida, "Sem conta" mantém o comportamento
atual), com o vínculo sobrevivendo a retry e retomada (conta indisponível
exige nova seleção explícita). Códigos novos desta fatia, todos `409`:
`BANK_ACCOUNT_DUPLICATE`, `BANK_ACCOUNT_INACTIVE`,
`BANK_ACCOUNT_COMPANY_REQUIRED`, `FINANCE_AMOUNT_LIMIT_EXCEEDED` (este último
também em leitura legada/overflow; `422` não é usado). Contrato completo em
[finance-bank-accounts-v1.md](finance-bank-accounts-v1.md).
