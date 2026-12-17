# Contrato HTTP financeiro v1 — fila de aprovação

Status: implementado, 06/12/2026 (fatia SEC-APPROVAL-COMPANY, ADR 0058 §3/§8,
ADR 0056 §1). Primeira versão deste contrato: os endpoints já existiam em
código desde a fatia FIN-03C/CAIXA-02, mas sem versionamento em
`docs/contracts/` (ver `docs/design/fin-approval-queue-screen.md` §7). Este
documento formaliza o comportamento atual, incluindo a checagem de empresa
introduzida nesta fatia.

Revisão de 11/12/2026: documenta o `409 CASH_SESSION_APPROVAL_NOT_PENDING` na
criação por sessão de caixa e os `409` de estado na decisão de `cash_close` e
`cash_batch` (ressalva A4 do parecer de hml `fd8ebb6`), com o efeito de rollback
descrito na seção de decisão.

Revisão de 12/12/2026 (fatia DDJDZPdO): acrescenta os campos opcionais
`actionable`/`blocked_reason` para pedidos de caixa pendentes, que descrevem se
a decisão ainda pode ser aplicada. São só de exibição: a autorização e o
resultado continuam por id, com a decisão revalidando o estado e respondendo
`409` quando obsoleto. O replay da criação devolve o mesmo pedido com o
`status`/decisão atuais e não emite os campos quando já decidido.

Revisão de 12/12/2026 (fatia pK2PIlMh): acrescenta
`GET /v1/finance/approvals/{id}` — o Caixa lê o desfecho do pedido vinculado a
uma sessão aberta (pendente/aprovado/rejeitado) — e o campo opcional `note`
(nota da decisão) na resposta. O fechamento de caixa repetido com o mesmo
snapshot reusa o pedido existente; a decisão continua não aplicando a
transição online, como o ADR 0058 §6.1 define.

Base `/v1`. Todas as rotas exigem `Authorization: Bearer <token>`; tenant e
empresa (empresa ativa do principal, nunca do corpo) vêm da sessão
autenticada. `finance.approval` e `finance.approval_decision` são
append-only.

## `POST /v1/finance/approvals`

Exige `finance:write`. Cria (ou repete, por idempotência via
`Idempotency-Key`) um pedido de aprovação para `installment_id` (AP acima do
teto) ou `cash_session_id` (fechamento de caixa fora da tolerância) —
exatamente um dos dois. Ver `finance-titles-payments-v1.md` e
`finance-cash-sessions-v2.md` para os fluxos que criam estes pedidos.

**Escopo (#261-A2):** o pedido por `cash_session_id` resolve a empresa pelo
ponto da sessão e exige que ela esteja no escopo financeiro efetivo antes de
criar ou repetir; sessão de outro tenant ou sessão/ponto fora do escopo
restrito (inclusive legado) é `404 FINANCE_REFERENCE_NOT_FOUND` — mesma
equivalência de inexistência da seção de decisão abaixo —, e o replay
revalida a empresa. `403 FINANCE_SCOPE_DENIED` fica só para a empresa ativa da
sessão estar fora do escopo ou para a coerência entre sessão e empresa já
resolvidas. O pedido `cash_batch` criado no fechamento do lote segue a
empresa do lote e as sessões/itens já validados pelo Caixa.

Para `installment_id`, a visibilidade da parcela precede a checagem da
empresa solicitada. Parcela invisível ou inexistente retorna
`404 FINANCE_REFERENCE_NOT_FOUND` com corpo e cabeçalhos equivalentes.
Parcela visível de título com empresa definida e divergente retorna
`403 FINANCE_SCOPE_DENIED`. Parcela de título legado sem empresa exige
escopo global.

Para `cash_session_id`, o **pedido novo** exige a sessão `closed`, com
`requires_approval` verdadeiro, sem `approval_id` vinculado e com esperado,
contado e diferença persistidos. Sessão fora desse estado responde
`409 CASH_SESSION_APPROVAL_NOT_PENDING` ("sessão de caixa não está pendente de
aprovação") e nenhum pedido é criado; inexistência e escopo mantêm as respostas
descritas acima.

**Segregação na criação (#276, ADR 0068 D5.1, revisado 17/12/2026 pela decisão
do Líder):** o pedido grava `performed_by` — para sessão online/lote, igual a
`requested_by` (comprovado: é o próprio ator autenticado da chamada). Para
sessão sincronizada pelo relay (fechada por `cash_session.closed_by` antes da
criação do pedido), `closed_by` **nunca** é aceito como fonte de `performed_by`
hoje, esteja presente ou ausente — a coluna não tem procedência verificada
(sem a proteção descrita no ADR 0068 D5.1, qualquer UPDATE futuro pode
reescrevê-la). Os dois casos (ausente ou presente sem procedência) respondem
`403 CASH_CLOSE_AUTHOR_INDETERMINATE` ("autoria do fechamento offline não
pode ser comprovada") e nenhum pedido é criado; **`409
CASH_CLOSE_PERFORMER_UNKNOWN` fica retirado** por esta revisão — era usado só
para o caso ausente e deixava passar o caso presente, que é a mesma lacuna
indevida. Efeito prático: a criação do pedido offline fica bloqueada até a
fatia de proteção de `closed_by`/relay existir; o Go da #276 cria e decide
apenas pedidos de sessão online/lote, onde `performed_by = requested_by` já é
comprovado.

O **replay** da mesma `Idempotency-Key` com o mesmo corpo
devolve `200` com o pedido existente (mesmo `approval_id`) após revalidar
tenant/empresa/escopo, qualquer que seja o estado atual da sessão — inclusive
sessão já vinculada, reaberta ou com valores diferentes. A resposta mostra o
status real do pedido e, se ainda pendente, os campos de estado (`actionable` e,
quando aplicável, `blocked_reason`) descrevem se a decisão ainda pode ser
aplicada e o motivo quando não pode — para pedido cuja decisão está bloqueada
por autoria indeterminada, `actionable=false` e `blocked_reason` usa o mesmo
código `CASH_CLOSE_AUTHOR_INDETERMINATE` da tabela de erros da decisão (abaixo),
nunca um código próprio do replay. No caminho offline/indeterminado, esses
campos são `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
**independentemente de quem seria o decisor** (inclusive se `closed_by`
coincide com ele): não há `blocked_reason=SELF_APPROVAL_NOT_ALLOWED` nem
`actionable=true` em replay/lista/detalhe para estado indeterminado. Se o
pedido já tem decisão, o replay devolve a representação com
`status`/`decided_by`/`decided_at` e sem `actionable`/`blocked_reason`. O
replay não reabre, redecide nem altera o pedido.

**Equivalência do replay de caixa por `POST /v1/finance/approvals` (fixada
após sexta revisão — separado do close online):** o corpo é só a referência
`cash_session_id`; o replay compara `kind='cash_close'` e `subject_id` =
sessão (**referência divergente → `409 IDEMPOTENCY_CONFLICT`**) e
empresa/escopo (`403 FINANCE_SCOPE_DENIED` se a empresa do pedido diverge do
escopo autorizado da sessão). **Não recompara os três totais nem exige que a
sessão continue `closed`/`requires_approval`/não vinculada no estado atual**
— devolve o pedido histórico tal como está, preservando seu snapshot (inclusive
sessão legada cujos valores atuais mudaram), com `200`; pendente calcula os
campos de estado (`actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
quando a autoria é indeterminada). A equivalência pelos três totais pertence
apenas ao caminho do close online (ADR 0068 D4.1).

**Frase normativa (fixada após quinta revisão) — separação criação/decisão ×
replay:** a criação (`POST /v1/finance/approvals` com `cash_session_id`) e a
decisão (`POST /v1/finance/approvals/{id}/decision`) de `cash_close` com
autoria indeterminada (offline legado ou novo, ou vínculo/empresa/sujeito
divergente) são **bloqueadas com `403 CASH_CLOSE_AUTHOR_INDETERMINATE`**; o
**replay** de pedido pendente não retorna erro por isso — devolve `200` com a
representação do pedido existente e o motivo de estado (`actionable=false`,
`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`). `SELF_APPROVAL_NOT_ALLOWED`
(`403`, `actionable=true`) é recusa individual do decisor igual a
`requested_by`/`performed_by` **somente no caminho online** (sessão `open`,
`requires_approval`, vinculada ao pedido, empresa do ponto igual à do pedido),
onde outro aprovador decide.

**Replay idempotente:** vale para os dois caminhos (`installment_id` e
`cash_session_id`). Repetir a mesma `Idempotency-Key` com o mesmo corpo devolve
o mesmo `approval_id`, sem criar outro pedido. A resposta reflete o estado atual
do pedido: ainda pendente → `status="pending"` e os campos de estado conforme o
subject; já decidido → `status` igual a `approved`/`rejected`, com
`decided_by`/`decided_at`, e **sem** `actionable`/`blocked_reason`. O replay de
um pedido decidido não reabre, redecide nem altera o pedido original.

## `GET /v1/finance/approvals`

Exige `finance:read`. Lista os pedidos **visíveis pelo escopo financeiro** do
ator (global = todo o tenant; restrito = a lista; restrito vazio = nenhum),
mais recentes primeiro, com `status` opcional (`pending`/`approved`/`rejected`;
omitido lista todos). Não usa a empresa ativa como filtro de segurança; a
coluna `company_id` continua em cada item para a UI. Nos pedidos já decididos,
`note` é opcional e só aparece quando a decisão registrou uma nota — vale para
a lista, a criação/replay, a decisão e o detalhe (`GET .../{id}`).

**Filtros aditivos `kind`/`subject_id` (F2 fatia QHQ6ucNT/#265, decisão do
Líder/Ronaldo 14/12/2026, AP-2):** ambos opcionais e combináveis com `status`;
ausentes preservam a resposta de hoje sem filtro. `kind` restringe a
`payment_release`/`cash_close`/`cash_batch`; `subject_id` restringe ao
`installment_id`/`cash_session_id`/`cash_batch_id` do pedido. Servem à tela de
Contas a pagar para achar o pedido de uma parcela específica diretamente no
servidor, sem depender de `sessionStorage` do navegador que criou o pedido
(quebra entre abas/dispositivos). `subject_id` inválido (não-UUID) responde
`400 VALIDATION_ERROR`.

## `GET /v1/finance/approvals/{id}`

Exige `finance:read`. Devolve **um** pedido pelo id, com a mesma visibilidade
da fila: global vê todo o tenant; restrito vê somente as empresas da lista;
restrito vazio não vê nenhum. Pedido inexistente e pedido fora do escopo
respondem de forma equivalente (`404 FINANCE_REFERENCE_NOT_FOUND`), sem revelar
existência. A resposta tem o mesmo formato de um item da lista, incluindo
`status` e, quando já decidido, `decided_by`/`decided_at`; `note` é opcional e
só aparece quando a decisão registrou uma nota. É a leitura usada pelo Caixa
para mostrar o desfecho de um fechamento vinculado (`approval_id` na sessão).

### Campos de exibição: `requested_by_name` e `decided_by_name`

Toda resposta que devolve um pedido (a lista, a criação/replay por
`POST /v1/finance/approvals` e a decisão) acrescenta dois campos **opcionais**
de exibição:

| Campo | Quando aparece | Semântica |
| --- | --- | --- |
| `requested_by_name` | O usuário de `requested_by` resolve no tenant do ator. | `identity.app_user.name` resolvido pelo serviço público do módulo Identity (`AppUserNames`), nunca por JOIN/SELECT de `identity.*` a partir do Financeiro (AGENTS.md §4). |
| `decided_by_name` | Há decisão e o usuário de `decided_by` resolve no tenant do ator. | Mesmo serviço público. `decided_by` já é opcional por só existir após decisão. |

Regras:

- **Tenant do ator.** O nome só é devolvido se o usuário pertence ao tenant do
  pedido/o do contexto; usuário de outro tenant e id inexistente são omitidos
  pelo próprio serviço público, e o campo sai ausente — nunca um nome de fora
  do tenant.
- **Fail-open só de exibição.** Se o resolvedor não estiver configurado ou a
  resolução falhar, a resposta sai **sem** `requested_by_name`/`decided_by_name`
  e continua `200` (a fila não cai). A falha é registrada no log estruturado.
  Como o campo é ausente e não vazio, o cliente trata ausência como "não
  resolvido".
- **Uma consulta por resposta.** Solicitante e decisor de todos os itens são
  resolvidos numa única consulta (ids deduplicados); não há N+1 na lista.
- **Autorização continua por id.** `requested_by`/`decided_by` permanecem no
  payload e são a única fonte para autoaprovação/segregação de funções
  (`SELF_APPROVAL_NOT_ALLOWED`) e para a checagem de empresa. Nome é rótulo:
  ausente, repetido ou divergente não altera permissão nem decisão.

### Campos de estado da decisão: `actionable` e `blocked_reason`

Toda resposta que devolve um pedido **ainda sem decisão** de `kind`
`cash_close` ou `cash_batch` — a lista (`GET /v1/finance/approvals`) e a
criação/replay (`POST /v1/finance/approvals`) — acrescenta dois campos
**opcionais** que descrevem se a decisão ainda pode ser aplicada:

| Campo | Quando aparece | Semântica |
| --- | --- | --- |
| `actionable` | Pedido sem decisão e `kind` `cash_close` ou `cash_batch`. | `true` quando a decisão ainda pode ser aplicada; `false` quando o estado atual do subject já não permite. |
| `blocked_reason` | Somente quando `actionable=false`. | Motivo do bloqueio (valores abaixo). Nunca aparece com `actionable=true`. |

Valores de `blocked_reason` para `cash_close` (subject `finance.cash_session`):

- `cash_session_missing`: a sessão do `subject_id` não existe no tenant;
- `cash_session_not_pending`: a sessão existe, mas não está no estado que
  originou o pedido (ex.: aberta sem vínculo com este pedido, `cancelled`, ou
  `closed` sem `requires_approval`);
- `cash_session_already_linked`: a sessão já tem `approval_id` vinculado;
- `amount_snapshot_changed`: a sessão está `closed` com `requires_approval`,
  mas esperado/contado/diferença persistidos divergem do snapshot do pedido;
- `CASH_CLOSE_AUTHOR_INDETERMINATE` (adicionado nesta revisão; revisado
  após quinta revisão): a decisão dependeria de `closed_by`/`performed_by`
  sem procedência comprovada — sessão ausente, aberta mas desvinculada
  deste pedido (ou `approval_id`/sujeito/empresa divergentes), ou fechada
  (com `closed_by` ausente, presente, igual ou diferente do decisor) —
  mesmo valor usado na tabela de erros da decisão (abaixo), nunca um enum
  próprio do replay/lista. No offline/indeterminado `actionable=false` vale
  **para todo decisor**.

`SELF_APPROVAL_NOT_ALLOWED` nunca aparece em `blocked_reason`: no caminho
**online** (sessão `open`, `requires_approval=true`, vinculada a este pedido
e empresa do ponto = empresa do pedido), quando `requested_by`/`performed_by`
é idêntico ao decisor em potencial, a decisão **ainda é `actionable=true`**
para qualquer outro decisor elegível — o bloqueio é por pessoa, não por
estado do subject, e só se manifesta no momento em que *aquele* decisor
específico tenta decidir (resposta `403` da decisão, não da listagem/replay).
Fora desse caminho (offline/indeterminado), `closed_by` igual ao decisor
**não** vira `SELF_APPROVAL_NOT_ALLOWED` nem `actionable=true`: permanece
`CASH_CLOSE_AUTHOR_INDETERMINATE`/`actionable=false`.

Para `cash_batch` (subject `finance.cash_batch`):

- `cash_batch_missing`: o lote do `subject_id` não existe no tenant;
- `cash_batch_not_pending`: o lote existe, mas não está em `pending_approval`
  (ex.: já `closed`, `imported`, `cancelled` ou devolvido a `draft`).

Regras:

- **Ausência = sem opinião.** Pedido já decidido e `kind` fora de
  `cash_close`/`cash_batch` não emitem `actionable` nem `blocked_reason`; a tela
  segue como hoje. A regra vale em todas as rotas, inclusive no replay da
  criação.
- **Uma consulta, sem N+1.** A listagem calcula os dois campos na mesma
  consulta que lê `finance.approval`/`finance.approval_decision`, com `LEFT
  JOIN` em `finance.cash_session` e `finance.cash_batch` (mesmo schema).
- **Só estado, nunca bloqueio novo.** Os campos não autorizam nem recusam
  nada: a decisão continua revalidando escopo, empresa, autoaprovação e o
  estado do subject. Para `cash_close`, estado/vínculo/empresa inválidos
  respondem **sempre `403 CASH_CLOSE_AUTHOR_INDETERMINATE`** (ou `403
  SELF_APPROVAL_NOT_ALLOWED` na autoaprovação online), nunca `409
  APPROVAL_NOT_GRANTED`; para `cash_batch`, lote fora de `pending_approval`
  responde `409 CASH_BATCH_INVALID_STATE`. O servidor não passa a recusar com
  base em `actionable`, e `actionable=false` é indicação de exibição, não
  garantia de que a decisão retornará `403`/`409` (pode ter sido decidida ou
  mudado de estado até a chamada).

### Campo aditivo `consumed`

Toda resposta que devolve um pedido de `kind` `payment_release` — a lista
(`GET /v1/finance/approvals`), a leitura por id
(`GET /v1/finance/approvals/{id}`) e a decisão — acrescenta o campo booleano
`consumed` (F2 fatia QHQ6ucNT/#265, decisão do Líder/Ronaldo 14/12/2026, AP-2):

| Campo | Semântica |
| --- | --- |
| `consumed` | `true` quando já existe `finance.payment` com este `approval_id` (`EXISTS(SELECT 1 FROM finance.payment WHERE approval_id = a.id)`); `false` caso contrário. |

Regras:

- **Derivado, nunca autoritativo.** `consumed` nunca altera
  `approval_decision.decision`/`status`: um pedido `approved` com `consumed=true`
  continua `status="approved"`. A única fonte de verdade para recusar reuso é a
  mesma checagem de uso único já aplicada em
  `POST /v1/finance/payments` (`409 APPROVAL_ALREADY_USED`, ver
  `finance-titles-payments-v1.md`); o campo é só de exibição, para a tela de
  Contas a pagar mostrar "já utilizada" sem tentar a baixa e sem provocar `409`.
- **Mesma predicado, duas consultas.** A listagem/leitura calculam `consumed`
  com o mesmo predicado SQL usado na checagem de uso único da baixa, então os
  dois nunca divergem — mas são consultas independentes (sem transação
  compartilhada), então um `consumed=false` lido um instante antes de outra
  requisição consumir o pedido é apenas uma foto do passado, não uma garantia
  de que a baixa seguinte terá sucesso (retomada concorrente).
- **Fora de `payment_release`.** Pedidos `cash_close`/`cash_batch` não emitem
  `consumed` (não se aplica ao modelo de caixa).

## `POST /v1/finance/approvals/{id}/decision`

Permissão resolvida dinamicamente pelo `kind` do pedido (ADR 0058 §8, L4):
`finance:approve_payment` (`payment_release`), `finance:approve_cash`
(`cash_close`) ou `finance:approve_cash_batch` (`cash_batch`).

```json
{"decision":"approved","note":"opcional"}
```

`decision` é `approved` ou `rejected`; `note` é opcional e nunca entra no
payload do outbox nem no `audit.log`.

**Checagem de empresa (SEC-APPROVAL-COMPANY, decisão do Ronaldo 06/12/2026) e
escopo financeiro (#261):** o servidor verifica primeiro a **visibilidade pelo
escopo financeiro efetivo** do ator (ADR 0065). Pedido cuja `company_id` está
fora do escopo — inclusive `restricted` vazio — responde exatamente como
inexistente: `404 FINANCE_REFERENCE_NOT_FOUND`, mesmo corpo, sem revelar
existência. Somente para pedido **visível** pelo escopo a `company_id` precisa
ser igual à empresa ativa do decisor (`principal.company_id`, ADR 0056 §1) — o
mesmo princípio que já resolve `finance:approve_*` por empresa. Divergência
nesse caso devolve `403 COMPANY_NOT_ALLOWED`, sem gravar `approval_decision`,
antes das demais checagens de negócio. Isto é independente de tenant: dois
tenants diferentes já davam `404 NOT_FOUND` por RLS (inalterado).

Para `cash_close` e `cash_batch`, a decisão revalida o recurso de Caixa
(sessão → ponto, lote → empresa e sessões/itens) no escopo antes de aplicar a
transição; a negativa não grava decisão, auditoria de sucesso nem outbox. A
gravação da decisão e a transição do recurso acontecem na mesma transação: se a
revalidação falhar, o commit é revertido por inteiro e o pedido continua
`pending` — não fica `approval_decision`, nem evento `finance.approval.decided`.

Erros:

| Status | Código | Causa |
| --- | --- | --- |
| `400` | `VALIDATION_ERROR` | `decision` ausente ou fora do domínio. |
| `403` | `COMPANY_NOT_ALLOWED` | Pedido visível pelo escopo financeiro cuja `company_id` diverge da empresa ativa do decisor. |
| `403` | `SELF_APPROVAL_NOT_ALLOWED` | `requested_by` **ou** `performed_by` do pedido é o próprio decisor (ADR 0068 D5.1), **comprovado no caminho online**: sessão `open`, `requires_approval=true`, vinculada exatamente a este pedido (`cash_session.approval_id` = pedido em decisão; tenant, empresa do ponto = empresa do pedido, `subject_type`/id conferidos) — a guarda roda antes do INSERT da decisão, para aprovação e rejeição, e vale igual para pedido online/lote com ou sem `performed_by`. Recusa individual: outro aprovador elegível decide normalmente. Fora desse estado (offline/fechado/desvinculado/empresa divergente), `closed_by` igual ao decisor **não** gera este código: é `CASH_CLOSE_AUTHOR_INDETERMINATE`. |
| `403` | `CASH_CLOSE_AUTHOR_INDETERMINATE` | Revisado 17/12/2026 (decisão do Líder; quinta revisão): `cash_close` cuja autoria não dá para provar nem afastar porque depende de `closed_by`/`performed_by` sem procedência verificada — sessão inexistente; sessão `open` cujo pedido não é o vinculado atual (`cash_session.approval_id` diferente ou nulo: pedido histórico duplicado ou desvinculado); empresa do ponto divergente da empresa do pedido; sujeito divergente; sessão `closed` com `closed_by` ausente **ou presente (igual ou diferente do decisor) sem procedência comprovada**. A guarda roda antes do INSERT da decisão para aprovação e rejeição; decisão alguma é gravada e nada muda. Vale na criação e na decisão (403); no replay de pedido pendente a representação vem em `200` com `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE` independentemente do decisor. Distinto de `SELF_APPROVAL_NOT_ALLOWED` — não significa que o decisor é quem fechou, só que isso não pode ser verificado; `actionable=false`, nenhum outro aprovador resolve sozinho — fica bloqueado até a fatia de proteção de `closed_by`/relay (ADR 0068 D5.1). |
| `404` | `FINANCE_REFERENCE_NOT_FOUND` | Pedido inexistente, de outro tenant (RLS) ou fora do escopo financeiro do ator (inclusive escopo restrito vazio). |
| `409` | `APPROVAL_ALREADY_DECIDED` | Já existe uma decisão para este pedido. |
| `409` | `APPROVAL_NOT_GRANTED` | **Somente na conclusão do close** (`POST .../cash-sessions/{id}/close` com `approval_id`): pedido aprovado cujo snapshot esperado/contado/diferença diverge do da sessão no instante da conclusão, ou cujo uso é recusado (pedido não é o `cash_close` aprovado da mesma sessão/empresa, está pendente/rejeitado; já usado por outro fechamento tem o mapeamento próprio). O close devolve este 409 **sem concluir a sessão nem criar novo pedido nessa chamada**; nova tentativa é explícita do chamador. Não é resposta da **decisão** de `cash_close`: estado/vínculo/empresa inválidos na decisão são `403 CASH_CLOSE_AUTHOR_INDETERMINATE`. |
| `409` | `CASH_BATCH_INVALID_STATE` | `cash_batch` cujo lote não está em `pending_approval` (por exemplo, já fechado ou devolvido a rascunho). A decisão não é gravada e nada muda. |

O `409 APPROVAL_NOT_GRANTED` é o erro de negócio devolvido pela **conclusão
do close** de `cash_close` aprovado obsoleto (snapshot divergente ou uso
recusado), não pela decisão — a decisão de `cash_close` com estado/vínculo
inválido responde `403 CASH_CLOSE_AUTHOR_INDETERMINATE` antes do INSERT.
`CASH_SESSION_APPROVAL_NOT_PENDING` pertence ao **pedido novo** da rota de
criação (`POST /v1/finance/approvals`), não à decisão nem ao replay. Hoje o
client web não distingue os dois: qualquer 409 fora de
`APPROVAL_ALREADY_DECIDED` mostra a mensagem genérica "Não foi possível
registrar a decisão. Tente de novo."


A ordem de checagem no servidor é: existência/visibilidade pelo escopo (404) →
empresa ativa (`COMPANY_NOT_ALLOWED`, só para pedido visível) →
decisão já registrada (`APPROVAL_ALREADY_DECIDED`) → **para `cash_close`, a
precondição única de estado/vínculo/empresa (sessão `open`+`requires_approval`
vinculada a este pedido, empresa do ponto = empresa do pedido) avaliada antes
do INSERT de `approval_decision`, para aprovação e rejeição**, resultando em
`SELF_APPROVAL_NOT_ALLOWED` (identidade igual no online) ou
`CASH_CLOSE_AUTHOR_INDETERMINATE` (qualquer outro estado/vínculo); só passada
a guarda o INSERT acontece e a transição é aplicada na mesma transação. A
trigger do banco repete a guarda como defesa final. A autoaprovação de
`payment_release`/`cash_batch` segue a checagem de identidade existente.

Resposta `200 OK` com o pedido e a decisão (mesmo formato de
`GET /v1/finance/approvals`, acrescido de `decided_by`, `decided_at` e
`status`).

## Adendo #274 — conta bancária no pedido de aprovação (v4, 16/12/2026)

Mudança estrutural da fatia [#274](https://github.com/alltomatos/amparius/issues/274),
proposta de desenho em
[financeiro-274-contas-bancarias.md](../design/financeiro-274-contas-bancarias.md)
§3.4/§5.2/§5.4/§5.5. Adendo datado suficiente (sem ADR próprio); a ADR 0058
recebe o adendo com o título exato "Adendo de 16/12/2026 — #274: contas
bancárias e aprovação AP" (referenciando §§1, 3, 7, 8 e 10).

- **Modelo (migration `0083`, aceita pelo Analista/Líder):**
  `finance.approval` ganha `bank_account_id uuid` nullable com FK composta
  `(tenant_id, bank_account_id) → finance.bank_account (tenant_id, id)`.
  A tabela continua append-only, sem `UPDATE` e sem grant novo; pedidos
  antigos e de caixa ficam com `NULL`. Via API, conta de outro tenant →
  `404 FINANCE_REFERENCE_NOT_FOUND` e conta do mesmo tenant em empresa errada
  → `403 FINANCE_SCOPE_DENIED` (nada gravado/auditado); insert direto
  cross-tenant em `finance.approval` é rejeitado pela FK composta (`23503`).
- **`POST /v1/finance/approvals` (pedido `installment_id`):** aceita
  `bank_account_id` opcional (UUID, `null`/ausente permitido). Com
  `cash_session_id`, o campo é recusado com `400 VALIDATION_ERROR`.
  - Pedido **novo** (`Idempotency-Key` sem pedido existente): valida a conta
    pelas mesmas regras da escrita nova de baixa — visibilidade no escopo
    (`404 FINANCE_REFERENCE_NOT_FOUND`), coerência de empresa com o título
    (`403 FINANCE_SCOPE_DENIED`), conta ativa (`409 BANK_ACCOUNT_INACTIVE`) e
    título com empresa (`409 BANK_ACCOUNT_COMPANY_REQUIRED`). Nada é criado
    em recusa.
  - **Replay** da mesma `Idempotency-Key`: compara também `bank_account_id`
    com o pedido gravado; mesmo corpo devolve o mesmo `approval_id` sem
    revalidar o status atual da conta (replay válido preservado, mesmo que a
    conta tenha sido desativada depois); corpo divergente (inclusive conta
    diferente) → `409 IDEMPOTENCY_CONFLICT`.
- **Pedido automático da baixa AP:** `POST /v1/finance/payments` acima do
  teto passa o `bank_account_id` recebido no corpo para a criação do pedido,
  que o persiste no mesmo ato. O `409 APPROVAL_REQUIRED` passa a devolver
  `details.bank_account_id` (UUID ou `null`) e `GET
  /v1/finance/approvals`, `GET /v1/finance/approvals/{id}` e a decisão
  devolvem o campo `bank_account_id` (UUID ou `null`; omitido ou `null` em
  pedidos de caixa/antigos).
- **Ordem de replay da baixa AP (v4):** em `SettlePayableInstallment` sem
  `approval_id`, dentro de uma única transação e do lock canônico
  `payment-release` por tenant+chave, resolve-se primeiro pagamento existente
  (replay comparando corpo; idêntico devolve o pagamento original), depois
  pedido de aprovação existente pela mesma `Idempotency-Key` (compara
  `installment_id`, `amount_cents`, `company_id`, `bank_account_id`; idêntico
  devolve `409 APPROVAL_REQUIRED` com o `approval_id` original, sem nova linha
  e sem revalidar conta ativa/teto; divergente → `409 IDEMPOTENCY_CONFLICT`)
  e só então, sem pagamento nem pedido, aplicam-se as guardas de pedido novo
  (conta ativa → `409 BANK_ACCOUNT_INACTIVE`; título com empresa → `409
  BANK_ACCOUNT_COMPANY_REQUIRED`), a decisão de teto e a escrita
  (pagamento/settlement ou novo pedido) na mesma transação, com auditoria
  atômica. `POST /payments` e `POST /approvals` (`installment_id`) usam o
  mesmo lock canônico; retries concorrentes com mudança de teto entre
  tentativas produzem um único desfecho (um `payment` ou um `approval`, nunca
  ambos). Se a conta persistida no pedido estiver desativada, a retomada
  aprovada exige conta ativa substituta ou escolha explícita de prosseguir
  sem conta (conta inativa no corpo → `409 BANK_ACCOUNT_INACTIVE`).
- **Respostas:** todas as respostas que devolvem um pedido (lista, criação/
  replay, `GET /{id}`, decisão) incluem `bank_account_id` quando o pedido é
  `payment_release` (pode ser `null`); campos existentes não mudam.
- **Retomada (client web):** `TitleDetail`/`SettlementDialog` usam
  `approval.bank_account_id` como preferência persistida após reload. Se a
  conta estiver ativa e presente na lista de contas da empresa do título, é
  pré-selecionada; se não estiver disponível (inativa, ausente, fora do
  escopo) ou a lista falhar, a UI mostra aviso e exige **seleção explícita**
  (conta ativa nova ou "Baixar sem conta" explícito), nunca descartando a
  conta silenciosamente. O corpo da baixa na retomada continua sendo a fonte
  da verdade (pode escolher outra conta ou, após seleção explícita, nenhuma)
  e passa pelas guardas de escrita nova; o retry final preserva a escolha
  confirmada. Em AP, a ordem completa de replay/teto/escrita está no adendo
  #274 em
  [finance-titles-payments-v1.md](finance-titles-payments-v1.md) e em
  [finance-bank-accounts-v1.md](finance-bank-accounts-v1.md).
