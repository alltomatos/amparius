# Contrato HTTP v2 de caixa: sessões, pontos e lote de conferência

A fatia CAIXA-02 (#162, ADR 0058 §6/§8) opera no SaaS online sobre a base de
sessões da FIN-02A (#99). Todas as operações usam o tenant
autenticado e a empresa do principal (nunca `company_id` do corpo). Leitura usa
`finance:read`; escrita usa `finance:write`; a decisão de aprovação usa a
permissão do `kind` (L4): `finance:approve_payment`, `finance:approve_cash` ou
`finance:approve_cash_batch`.

**Escopo financeiro de CNPJ (#261-A2, ADR 0065).** A empresa do recurso vem do
banco, nunca da sessão do usuário: sessão → `cash_point.company_id`; movimento
→ sessão → ponto; lote → `cash_batch.company_id`, e todas as sessões/itens e o
destino precisam estar no alcance; importação → lote, origem e destino.
Listagens filtram pelo escopo (`global` = todo o tenant; `restricted` = a lista;
`restricted` vazio = nenhuma empresa). Ponto legado sem CNPJ e sessão nele só
são visíveis/operáveis no escopo global. Alvo específico (sessão, ponto,
lote, movimento, destino) fora do escopo restrito responde `404
FINANCE_REFERENCE_NOT_FOUND` — equivalência total com a referência
inexistente, sem revelar que ela existe fora do alcance do usuário. `403
FINANCE_SCOPE_DENIED` fica só para a empresa ativa da sessão estar fora do
escopo (checagem de sessão, não de alvo) e para rejeições de coerência entre
referências já visíveis (empresas divergentes de sessão/conta/destino e
título/lote). Sem escopo resolvido, `503
FINANCE_SCOPE_UNAVAILABLE` (fail-closed). A validação ocorre antes de qualquer
sessão, lote, movimento, lançamento, fechamento, recálculo, versão, auditoria de
sucesso ou evento de outbox, inclusive no replay. A migration `0074` deixa a RLS
de ponto/lote apenas por tenant; a visibilidade por empresa é filtrada no
código.

> **Versão.** Este é o contrato v2 do caixa (ADR 0058 §6/§8). Ele substitui
> `finance-cash-sessions-v1.md`: a abertura de sessão passa a exigir `point_id`;
> o fechamento aceita contagem por forma de pagamento, `approval_id`,
> `expected_amount_cents` opcional (pré-condição do esperado) e pode
> responder `409 CASH_TOLERANCE_EXCEEDED` ou `409 CASH_EXPECTED_CHANGED`; entram
> os endpoints de ponto de caixa e de lote de conferência. Um corpo v1 de
> abertura sem ponto é recusado com `400 VALIDATION_ERROR`.

## Sessões de caixa

| Método e caminho | Corpo ou filtros | Resposta |
| --- | --- | --- |
| `POST /v1/finance/cash-sessions` | `{"opening_amount_cents":10000,"point_id":"<uuid>"}` | 201 e sessão aberta |
| `GET /v1/finance/cash-sessions` | `status=open\|closed`, `limit`, `cursor` opcionais | 200 com `items` e `next_cursor` quando houver outra página |
| `GET /v1/finance/cash-sessions/{id}` | UUID no caminho | 200 com sessão e totais |
| `POST /v1/finance/cash-sessions/{id}/close` | `{"counted_amount_cents":14470,"expected_amount_cents":14500,"note":"...","counts":[{"method":"pix","counted_amount_cents":4000}],"approval_id":"<uuid>"}` | 200 e sessão fechada; 409 `CASH_EXPECTED_CHANGED` quando o esperado enviado diverge do calculado; 409 `CASH_TOLERANCE_EXCEEDED` com `approval_id` quando a diferença excede a tolerância |
| `POST /v1/finance/cash-movements` | `{"session_id":"<uuid>","kind":"out","amount_cents":500,"reason":"Sangria"}` | 201 e movimento (`in` = suprimento, `out` = sangria) |
| `GET /v1/finance/cash-sessions/{id}/movements` | `limit` opcional | 200 com `items` em ordem de `occurred_at,id` |
| `GET /v1/finance/cash-sessions/{id}/reconciliation` | UUID no caminho | 200 com sessão e totais |
| `POST /v1/finance/payments` | `cash_session_id` opcional no corpo da baixa | 201 com o vínculo da baixa. [Contrato de pagamentos](finance-titles-payments-v1.md) |

Cada usuário mantém **uma** sessão aberta por tenant. `point_id` deve
referenciar um ponto ativo de um CNPJ; trocar de ponto encerra a sessão anterior
no ponto antigo (com o esperado como contado, diferença zero e nota
"encerrada automaticamente na troca de ponto") antes de abrir a nova. Ponto
`legacy` do tenant (sem CNPJ) existe só para sessões históricas e não abre
sessão nova.

A sessão expõe `id`, `user_id`, `opened_by_name`, `status`, `opened_at`,
`closed_at`, `opening_amount_cents`, `expected_amount_cents`,
`counted_amount_cents`, `difference_amount_cents`, `closed_by`, `note`,
`point_id`, `requires_approval` e `approval_id`. `opened_by_name` é
**complemento de exibição**: vem do serviço público do módulo Identity e pode
vir vazio quando esse serviço estiver indisponível, sem alterar status, IDs,
`approval_id`, decisão ou replay — a operação financeira já gravada nunca falha
por causa do nome, e a falha é registrada em log estruturado (sem PII) e no
contador `amparius_identity_name_lookup_failed_total`. Os campos do fechamento são nulos enquanto
a sessão está aberta. No detalhe e na conciliação o esperado de sessão aberta é
calculado na leitura (o operador que abriu vê o próprio caixa); essas respostas
incluem `movement_in_cents`, `movement_out_cents` e
`payments_by_method_cents`. A conferência cega do ADR §8 é aplicada ao lote,
por forma de pagamento (abaixo).

`counts` é opcional e registra a contagem por forma de pagamento (v2). `cash`
é obrigatório e igual a `counted_amount_cents`; as demais formas alimentam a
conferência do lote. Cada envio grava uma linha versionada
(`finance.cash_session_count`): a anterior vira `superseded_at`, nunca é
alterada nem apagada.

Apenas o usuário que abriu a sessão pode registrar movimento ou fechá-la
enquanto estiver aberta; outro usuário do mesmo tenant recebe
`403 CASH_SESSION_NOT_OPENER`.

### Pré-condição do esperado (opcional)

O corpo do close aceita `expected_amount_cents` (inteiro, centavos) opcional;
ausente ou `null` equivale a não enviar. É o esperado que a tela mostrou ao
operador na conferência. Quando informado, o
servidor compara com o esperado calculado na transação (abertura + movimentos +
baixas em dinheiro da sessão) e, se divergir, responde
`409 CASH_EXPECTED_CHANGED` com `details` lidos do estado real:

| Campo | Significado |
| --- | --- |
| `status` | status atual da sessão (`open`; nada foi gravado) |
| `expected_amount_cents` | esperado calculado pelo servidor na transação |
| `counted_amount_cents` | contado enviado no corpo recusado (projeção; não é persistido) |
| `difference_amount_cents` | contado enviado − esperado real |

A recusa é anterior a qualquer efeito colateral: a sessão continua `open`, sem
`counted_amount_cents`/`difference_amount_cents` persistidos, sem linhas novas
em `finance.cash_session_count`, sem criar nem reusar pedido `cash_close` e sem
publicar `finance.cash_session.closed`. O operador recarrega a conferência e
confirma a diferença correta com uma chave nova; a sessão recusada continua
fechável.

Sem o campo, o comportamento é o anterior — é o caso do relay e de clientes
legados, cujo esperado pode vir de outra réplica (ADR 0058 §6.1). Com
`approval_id`, a semântica também é a anterior: o snapshot do pedido aprovado é
quem governa (`409 APPROVAL_NOT_GRANTED` quando contagem, esperado ou diferença
não são os aprovados) e o campo novo não é comparado.

Quando informado, `expected_amount_cents` faz parte do fingerprint da
`Idempotency-Key`: repetir a chave com o mesmo corpo devolve o mesmo fechamento
(200) e o mesmo `closed_at`; o mesmo par chave/sessão com esperado diferente
responde `409 IDEMPOTENCY_CONFLICT`. Omitir o campo mantém o fingerprint
anterior.

### Tolerância de fechamento

`finance.cash_tolerance` com `scope='session'` define o limite vigente por
tenant; sem linha vigente o limite é **0** (falha fechada). Com
`|diferença| <= tolerância` o fechamento conclui em 200 e registra a diferença,
sem ajuste financeiro.

Acima da tolerância, `POST .../close` responde `409 CASH_TOLERANCE_EXCEEDED`
com `approval_id`; a sessão continua `open` com `requires_approval=true`,
guardando contagens e justificativa. O pedido `cash_close` carrega
`expected/counted/difference` com sinal e exige `finance:approve_cash` na
decisão, com segregação (quem fechou não aprova). Aprovado, o cliente repete o
close com `approval_id` e chave nova e recebe 200; se a contagem mudar em
relação ao snapshot, o close responde `409 APPROVAL_NOT_GRANTED` **sem
concluir a sessão nem criar novo pedido nessa chamada** — a nova tentativa
é explícita do chamador (recontagem/novo pedido).
Enquanto o pedido está pendente, a interface bloqueia movimentos. O servidor
permite movimentos para preservar a sincronização offline do relay e revalida
o snapshot no fechamento. O reuso com o mesmo total grava uma nova versão da
contagem (`counts`) enviada e marca a anterior como `superseded_at`; a
decomposição usada no lote passa a ser a do envio mais recente.

Repetir o close com a **mesma** contagem e uma chave nova não cria outro
pedido: o servidor reusa o `cash_close` de mesmo snapshot (pendente, aprovado
ou rejeitado) e responde `409 CASH_TOLERANCE_EXCEEDED` com o mesmo
`approval_id`. O `details` traz a sessão real (aberta, `requires_approval=true`
e `approval_id`), e o desfecho é lido em `GET /v1/finance/approvals/{id}`. Só
uma contagem diferente gera pedido novo. É a proteção contra o ciclo de repetir
o fechamento e criar pedidos em série (pK2PIlMh). **Ordem corrigida nesta
revisão:** quando o close online acima do limite vai criar/reusar o pedido,
a `Idempotency-Key` do close (a mesma gravada em
`finance.approval.idempotency_key` por `requestCashCloseApproval`) é
conferida **antes** de o servidor decidir por reuso de snapshot ou por
fechar abaixo do limite — uma chave reaproveitada com corpo divergente
responde `409 IDEMPOTENCY_CONFLICT` mesmo quando o reuso por snapshot
encontraria um pedido equivalente; o reuso por snapshot nunca mascara esse
conflito.

**Equivalência e respostas de chave (fixadas após quinta e sexta revisões —
três caminhos distintos, não dois):**
- **Replay do fechamento persistido** (`close_idempotency_key`, primeira
  barreira): compara sessão (`id`), `closed_by` (`= UserID`),
  `counted_amount_cents` (`= counted`), `close_note` (ausente = `NULL`),
  `approval_id` **só quando a chamada informa** e `expected_amount_cents`
  **só quando a chamada informa**. A decomposição por forma de pagamento
  (`counts`) **não** entra na equivalência: mudar só `counts` com a mesma
  chave devolve `200` com o fechamento já persistido e não grava nova
  contagem; divergência nos campos comparados → `409 IDEMPOTENCY_CONFLICT`.
- **Chave de pedido usada pelo close online** (`requestCashCloseApproval`,
  chamado por `CloseCashSession`): escopada ao tenant; compara
  `kind='cash_close'`, sessão (`subject_id`), empresa (`company_id`) e os
  três totais `expected/counted/difference` presentes e iguais; não compara
  `counts` nem `requested_by`. Divergência → `409 IDEMPOTENCY_CONFLICT`
  antes de snapshot/limite/branch de pedido novo.
- **Replay de caixa por `POST /v1/finance/approvals`**
  (`RequestCashCloseApproval`, só referência — corrigido após sexta
  revisão): recebe `cash_session_id` sem totais no corpo; valida
  visibilidade/escopo e existência da sessão (`404`); com a chave do tenant
  já existente, compara apenas `kind='cash_close'` e `subject_id` (referência
  divergente → `409 IDEMPOTENCY_CONFLICT`) e a empresa/escopo do pedido
  (`403 FINANCE_SCOPE_DENIED` se divergir do escopo autorizado), devolvendo
  `200` com o pedido histórico existente **sem recomparar os totais atuais
  da sessão** nem exigir sessão `closed`/pendente no estado atual. Pedido
  decidido volta com a representação decidida (sem `actionable`/
  `blocked_reason`); pedido pendente volta `200` com os campos de estado —
  `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE` quando
  a autoria é indeterminada, inclusive em sessão legada cujos valores atuais
  mudaram. Esse replay não participa da equivalência dos três totais.
- **Close online com `Idempotency-Key` de pedido que coincide com pedido
  existente (corpo equivalente, pelos três totais):** nunca fecha direto;
  responde `409 CASH_TOLERANCE_EXCEEDED` com o envelope (`approval_id`
  existente) e não cria outro pedido. Pedido **pendente** → mantém a sessão
  `open` + `requires_approval=true` vinculada, envelope com o pendente;
  pedido **aprovado** → envelope indica o aprovado e a conclusão é chamada
  explícita seguinte com `approval_id` e **chave própria de fechamento**
  (nova `Idempotency-Key`, gravada em `close_idempotency_key`), que devolve
  `200` com o item (ou `409 APPROVAL_NOT_GRANTED` se o snapshot divergir ou
  o uso for recusado); pedido **rejeitado** → mesmo `409
  CASH_TOLERANCE_EXCEEDED` com o `approval_id` do rejeitado só para leitura
  de desfecho, não acionável (usá-lo numa conclusão explícita responde `409
  APPROVAL_NOT_GRANTED`), sem pedido novo. A conclusão explícita com chave
  própria grava o fechamento `200` e repeti-la com a mesma chave é replay do
  fechamento persistido (`200`, sem escrita).

O relay pode sincronizar a sessão já `closed` com `requires_approval=true` e
`approval_id` nulo (ADR §6.1). Esse estado é aceito, o evento
`finance.cash_session.closed` v1 é publicado e a sessão fica **fora do lote**
até o pedido `cash_close` da própria sessão ser decidido como `approved` e
vinculado em `approval_id`. O pedido é criado pelo financeiro em
`POST /v1/finance/approvals` informando `cash_session_id` (com
`Idempotency-Key`, `finance:write`): `expected/counted/difference` e a empresa
saem do estado persistido da sessão/ponto, nunca do corpo, e a decisão usa
`finance:approve_cash`. A sessão só precisa estar `closed` com
`requires_approval=true` e sem `approval_id`; qualquer outro estado responde
`409 CASH_SESSION_APPROVAL_NOT_PENDING`.

## Pontos de caixa

| Método e caminho | Corpo | Resposta |
| --- | --- | --- |
| `POST /v1/finance/cash-points` | `{"code":"loja-01","name":"Loja 01","status":"active"}` | 201 e ponto |
| `GET /v1/finance/cash-points` | — | 200 com `items` (inclui o `legacy` do tenant) |
| `PATCH /v1/finance/cash-points/{id}` | `{"status":"inactive","expected_version":1}` | 200 e ponto |

`code` e `name` são imutáveis após o cadastro: o `PATCH` só altera `status`
(`active`/`inactive`) com `expected_version`; campos fora de `status` e
`expected_version` — como `name` ou `code` — são desconhecidos para o corpo do
`PATCH` e retornam `400 VALIDATION_ERROR`. `code` é único por empresa
(`UNIQUE (tenant_id, company_id, code)`), minúsculo
(`^[a-z0-9][a-z0-9-]{0,63}$`).

## Lote de conferência (tesouraria)

O lote é documento de conferência e custódia, **não receita**: não cria
título, pagamento nem documento fiscal. Estados:
`draft → pending_approval → closed → imported`; rejeição volta a `draft`;
`draft`/`pending_approval`/`closed → cancelled`; `imported` é final.

| Método e caminho | Corpo | Resposta |
| --- | --- | --- |
| `POST /v1/finance/cash-batches` | `{"session_ids":["<uuid>"],"destination_session_id":"<uuid>"?}` | 201 e lote `draft`; exige `Idempotency-Key` |
| `GET /v1/finance/cash-batches` | `status`, `limit` | 200 com `items` |
| `GET /v1/finance/cash-batches/{id}` | — | 200 com itens e formas (contagem cega por método) |
| `POST /v1/finance/cash-batches/{id}/sessions` | `{"session_id":"<uuid>","expected_version":1}` | 200 e lote recalculado |
| `POST /v1/finance/cash-batches/{id}/sessions/{sessionId}/release` | `{"expected_version":1}` | 200 e item liberado |
| `POST /v1/finance/cash-batches/{id}/count` | `{"expected_version":1,"methods":[{"method":"cash","counted_amount_cents":15000,"justification":"..."}],"items":[{"session_id":"<uuid>","justification":"..."}]}` | 200 e lote |
| `POST /v1/finance/cash-batches/{id}/close` | `{"expected_version":1}` | 200 fechado; 409 `CASH_TOLERANCE_EXCEEDED` com `approval_id` quando a diferença excede a tolerância `batch` |
| `POST /v1/finance/cash-batches/{id}/cancel` | `{"expected_version":1}` | 200 cancelado, itens liberados |
| `POST /v1/finance/cash-batches/{id}/import` | `{"destination_session_id":"<uuid>"?}` | 200 importado (idempotente pelo id/status do lote) |

Regras:

- O lote aceita somente sessão **fechada**, do mesmo tenant e da empresa do
  ponto; a mesma sessão só pode estar em um lote ativo (`released_at IS NULL`).
  Sessão com aprovação de fechamento pendente (origem relay) fica fora do lote
  até o `cash_close` ser aprovado. Violação → `409 CASH_BATCH_SESSION_INELIGIBLE`;
  empresa/tenant validados por gatilho e FK composta, não só na aplicação.
- O conjunto de formas do lote é a união do esperado e do contado das sessões
  ativas: uma forma contada na sessão sem baixa entra com
  `expected_amount_cents = 0`, para a tesouraria poder contar e o valor não
  desaparecer dos totais (invariante 10 do ADR 0058).
- Contagem cega **por método**: enquanto não houver contagem registrada para
  aquela forma, a resposta omite `expected_amount_cents`, `counted_amount_cents`
  e `difference_amount_cents` dela e devolve `status:"counting"`. Os totais do
  cabeçalho (e dos itens) só são devolvidos quando **todas** as formas ativas
  estiverem contadas; até lá a resposta traz `counting=true`. O esperado de
  dinheiro é o da sessão; o das demais formas é a soma das baixas por método.
  Totais e diferenças são sempre calculados no servidor, em centavos inteiros.
- Diferença por item exige `justification` do item; quando a contagem da
  tesouraria por forma não é explicada pela soma das contagens das sessões,
  exige também `justification` da forma. Sem isso, o fechamento →
  `409 CASH_BATCH_INVALID_STATE`.
- `POST .../count` é **incremental, nunca reenvio completo** (#277 P2b):
  `methods`/`items` trazem só as linhas que o cliente quer gravar ou
  atualizar nesta chamada. Forma ou item **omitido** no corpo preserva a
  contagem/justificativa já gravada (nunca é apagado, zerado nem recalculado
  por omissão); forma enviada atualiza `counted_amount`/`difference_amount`
  e, só se `justification` vier não vazia (trim), substitui a justificativa —
  `justification` ausente, vazia ou só espaços preserva a anterior da forma.
  Item enviado só grava se `justification` vier não vazia (trim); item sem
  texto é ignorado nesta chamada (não limpa, não falha), permitindo enviar
  apenas as formas alteradas em cada chamada sem reenviar o conjunto inteiro.
  Forma que deixou de ser ativa (todas as sessões que a usavam foram
  liberadas/trocadas) é recalculada e zerada (`expected_amount=0`,
  `counted_amount`/`justification=NULL`) na próxima composição do lote — a
  contagem velha nunca ressuscita se a forma voltar a ficar ativa depois.
- Fechamento exige `cabeçalho = soma dos itens ativos = soma dos métodos` em
  `expected`, `counted` e `difference`; qualquer divergência →
  `409 CASH_BATCH_INVALID_STATE` (AC-33).
- Tolerância do lote usa `finance.cash_tolerance` com `scope='batch'` (mesma
  tabela, cadastro separado). Sem linha vigente, limite 0 e qualquer diferença
  exige aprovação. Acima do limite, o lote vai a `pending_approval` com
  `expected/counted/difference` com sinal em `finance.approval` (`kind=cash_batch`);
  a decisão exige `finance:approve_cash_batch` e segregação. **A decisão
  reexamina as sessões e o destino persistidos do lote no momento de decidir,
  não só no momento do pedido** (`requireCashBatchSessionsScope`,
  parecer `8a570be` P2): se a empresa de qualquer sessão ativa ou do destino
  explícito do lote divergir da empresa do lote entre o pedido e a decisão —
  por exemplo o ponto do destino mudar de empresa —, a decisão responde
  `409 CASH_BATCH_SESSION_INELIGIBLE`, sem versionar o lote, sem gravar
  decisão, auditoria de sucesso ou outbox (prova:
  `TestCashBatchDecisionRBACPostgres`, sub-teste de reexame de destino).
  Aprovação fecha
  (gravando `closed_by` com quem decidiu); rejeição volta a `draft`, limpa
  `approval_id`/`requires_approval`, marca `released_at` nos itens, anula os
  totais de cabeçalho/métodos e preserva o histórico.
- Importação: destino precisa estar aberto, ser do mesmo tenant/empresa e não
  ser uma das sessões conferidas, senão `409 CASH_BATCH_INVALID_STATE`. Cria no
  máximo **um** `cash_movement` `in` com o total de dinheiro conferido
  (`method='cash'`); dinheiro zero não cria movimento. Repetir devolve o mesmo
  resultado. Lote importado é imutável.
- Eventos v1 na outbox, na mesma transação, sem PII:
  `finance.cash_batch.imported` (`batch_id`, `company_id`, `sessions`,
  `cash_cents`, `imported_at`) e `finance.cash_session.closed`
  (`session_id`, `point_id`, `expected_cents`, `counted_cents`,
  `difference_cents`, `requires_approval`).

## Conciliação

`expected_amount_cents = opening_amount_cents + movement_in_cents -
movement_out_cents + payments_by_method_cents.cash`.
`difference_amount_cents = counted_amount_cents - expected_amount_cents`.
Pix, transferência, cartão e boleto entram no detalhamento por método. Valores
monetários são inteiros em centavos. Abertura e contagem aceitam zero;
movimentos e baixas exigem valores positivos.

A diferença nunca vira receita, despesa, título ou ajuste de banco; é
divergência de custódia, com log estruturado e o contador
`amparius_finance_cash_session_close_difference_total`.

### Efeito líquido do estorno de baixa (ADR 0066 / #284)

O estorno auditado de uma baixa (`POST /v1/finance/payments/{payment_id}/reversal`)
afeta o caixa somente pelas leituras líquidas; **nunca cria `cash_movement`
automático**.

- **Sessão aberta:** `expected_amount_cents` e `payments_by_method_cents`
  passam a somar as baixas **líquidas** dos estornos daquela sessão (o valor
  estornado sai do total do método). A fórmula de conciliação acima continua a
  mesma usando os valores líquidos; a diferença é recalculada. Se o fechamento
  enviar um `expected_amount_cents` desatualizado, responde
  `409 CASH_EXPECTED_CHANGED`.
- **Sessão fechada fora de lote ativo:** `expected_amount_cents`,
  `counted_amount_cents` e `difference_amount_cents` persistidos, e os totais de
  lote já capturados, são **snapshot histórico imutável** e não são reescritos.
  O estorno continua registrado no pagamento/título e aparece nas leituras e
  relatórios; se houve saída física de dinheiro, o operador registra um
  movimento `out` manual na sessão aberta aplicável.
- **Sessão em lote ativo** (`cash_batch_item.released_at IS NULL`): o estorno é
  bloqueado com `409 REVERSAL_CASH_SESSION_IN_BATCH` até o lote ser cancelado,
  para não alterar uma contagem já capturada. Os totais do lote não mudam.
- O `note` do estorno não entra em log, auditoria nem evento; a trilha de
  domínio fica em `finance.payment_reversal` (ADR 0066 §1.2), fora desta
  conciliação.

## Idempotência e erros

- `POST /v1/finance/cash-sessions`, `POST /v1/finance/cash-movements`,
  `POST /v1/finance/payments`, `POST /v1/finance/approvals` e
  `POST /v1/finance/cash-batches` exigem
  `Idempotency-Key` (1 a 200 caracteres), única por tenant e tipo de operação;
  repetir com o mesmo corpo devolve o mesmo registro, corpo diferente →
  `409 IDEMPOTENCY_CONFLICT`. A criação do lote compara o conjunto de sessões e
  o destino.
- Contagem, fechamento, cancelamento e inclusão/remoção de sessão usam
  `expected_version`; não exigem `Idempotency-Key`. O fechamento repetido com a
  versão antiga responde `409 VERSION_CONFLICT`.
- A importação é idempotente pelo id e status do lote (não exige chave de
  cliente): repetir devolve o mesmo lote importado e o mesmo movimento.

Erros usam o envelope `{code, message, details, traceId}`.

| HTTP | Código | Condição |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | Corpo, parâmetro, UUID, chave ou contagem inválida |
| 401 | `AUTHENTICATION_REQUIRED` / `UNAUTHENTICATED` | Credencial inválida ou usuário ausente |
| 403 | `PERMISSION_DENIED` / `SCOPE_FORBIDDEN` | Permissão, papel ou escopo rejeitado |
| 403 | `FINANCE_SCOPE_DENIED` | A empresa ativa da sessão está fora do escopo financeiro do usuário (checagem de sessão, não de alvo específico), ou a operação rejeita a coerência entre referências já visíveis (sessão/conta/destino de empresa diferente do título ou do lote) |
| 403 | `CASH_SESSION_NOT_OPENER` | Movimento/fechamento por quem não abriu a sessão |
| 404 | `FINANCE_REFERENCE_NOT_FOUND` | Referência inexistente no tenant **ou alvo específico (sessão, ponto, lote, conta, parcela, aprovação) fora do escopo restrito do usuário** — equivalência total (código, corpo, cabeçalhos) com a referência inexistente, inclusive legado no restrito — provada por teste, sem reivindicar equivalência de tempo de resposta (não medida). Nunca `403` para esse caso: um alvo opaco a quem não pode vê-lo não revela nem a sua existência |
| 503 | `FINANCE_SCOPE_UNAVAILABLE` | Escopo financeiro não resolvido (fail-closed) |
| 409 | `CASH_SESSION_ALREADY_OPEN` | Nova abertura no mesmo ponto para quem já tem sessão aberta |
| 409 | `CASH_SESSION_ALREADY_CLOSED` | Operação em sessão fechada |
| 409 | `CASH_SESSION_APPROVAL_NOT_PENDING` | Pedido `cash_close` para sessão que não está `closed` com `requires_approval=true` e sem `approval_id` |
| 409 | `CASH_EXPECTED_CHANGED` | `expected_amount_cents` enviado no close sem `approval_id` diverge do esperado calculado na transação; a sessão não muda e `details` traz `status`, `expected_amount_cents`, `counted_amount_cents` e `difference_amount_cents` |
| 409 | `CASH_TOLERANCE_EXCEEDED` | Diferença de sessão/lote acima da tolerância; corpo traz `approval_id` |
| 409 | `CASH_BATCH_INVALID_STATE` | Transição inválida, lote importado, totais/justificativa divergentes, destino inválido |
| 409 | `CASH_BATCH_SESSION_INELIGIBLE` | Sessão aberta, de outra empresa/tenant, já em lote ativo ou com aprovação de fechamento pendente. Na **criação** do lote (`POST /v1/finance/cash-batches`), onde várias sessões são avaliadas na mesma chamada, `details.session_id` identifica a sessão específica recusada (#277 P2c); nos demais pontos (adicionar/liberar sessão, reexame de decisão) a sessão já é inequívoca a partir do pedido e `details` fica vazio |
| 409 | `REVERSAL_CASH_SESSION_IN_BATCH` | Estorno de baixa cuja sessão de caixa está em lote de conferência ativo (`cash_batch_item.released_at IS NULL`); o lote não é alterado |
| 409 | `CASH_POINT_INACTIVE` / `CASH_POINT_CODE_CONFLICT` | Ponto inativo/inválido ou código já usado na empresa |
| 409 | `CASH_POINT_COMPANY_REQUIRED` | Ponto de caixa sem empresa vinculada não abre sessão |
| 409 | `APPROVAL_NOT_GRANTED` / `APPROVAL_ALREADY_USED` / `APPROVAL_ALREADY_DECIDED` / `IDEMPOTENCY_CONFLICT` | Aprovação ou chave reutilizada com conteúdo diferente |
| 503 | `FINANCE_UNAVAILABLE` | Repositório/outbox indisponível |
| 503 | `PERMISSION_RESOLUTION_FAILED` | Falha ao resolver a permissão do `kind` da aprovação (falha fechada) |

## Implantação

Aplique as migrações `0062` e `0063` antes do código. A `0062` cria os pontos
`legacy` por tenant/CNPJ e faz o backfill de `cash_session.point_id` pela
empresa do usuário quando há exatamente uma; sessões históricas sem empresa
ficam no ponto `legacy` do tenant. Sessões fechadas legadas recebem uma contagem
`cash` com o `counted_amount` histórico. A `0063` remove o CHECK de
`requires_approval`/`approval_id` da **sessão** (o estado offline do relay é
válido; o CHECK equivalente de `cash_batch` permanece) e impede que sessão com
aprovação de fechamento pendente entre no lote.

## Pendências conhecidas

- AC-31 (CAIXA-01 parcial): a correção versionada de contagem e o 409
  `CASH_SESSION_IN_BATCH` dependem do endpoint de correção, que não existe
  nesta fatia; o símbolo foi removido do contrato até o endpoint existir.
- AC-23 na sessão: o detalhe da sessão aberta devolve o esperado calculado na
  leitura; a ocultação na sessão (além do lote) está registrada como decisão
  pendente no PR #168.
- AC-24 no lote: `pending_approval` é imutável; mudar a diferença exige
  rejeitar/cancelar e novo pedido. A emenda do ADR §6.2 para refletir isso está
  no PR #157, dependente de decisão.

OFX/CNAB, papéis específicos de caixa, restrição de operador por ponto e
ledger ficam em fatias próprias.

## Adendo de 17/12/2026 — #275 v3: manutenção de pontos por CNPJ
(substitui os adendos de #275 v1/v2 do mesmo dia — Go liberado pelo Analista
condicionado a este ajuste de ordem de validação e literais)

Desenho completo em `docs/design/financeiro-275-pontos-caixa-cnpj.md`. Modelo
de dados, endpoints e tabela de erros do ponto de caixa já existiam desde a
#162/ADR 0058 §6.2; este adendo corrige a ordem de validação de escopo em
escrita, fecha a lacuna de auditoria e documenta o efeito de inativação.

**P1 — escopo de escrita confundido com visibilidade (corrigido, ordem
ajustada).** `requireCashPointScope` só checa se a empresa do ponto está
**visível** no escopo do usuário (pode abranger mais de um CNPJ), nunca se é
a **empresa ativa**. Confirmado: com escopo `{A,B}` e ativa `A`, abrir sessão
ou dar `PATCH` em ponto de B era aceito (`201`/`200`); com escopo `global`,
`PATCH` no ponto `legacy` (sem CNPJ) também era aceito.

`POST /v1/finance/cash-sessions` e `PATCH /v1/finance/cash-points/{id}`
passam a validar nesta ordem estrita:

1. **Replay reconhecido primeiro (só na abertura).** `Idempotency-Key`
   batendo com requisição idêntica já bem-sucedida → revalida a visibilidade
   do ponto no escopo financeiro atual. Ponto invisível retorna o mesmo
   `404 FINANCE_REFERENCE_NOT_FOUND` da referência ausente. Ponto visível
   devolve a sessão original sem reaplicar as guardas de empresa ativa,
   status ou teto da abertura nova.
2. **Visibilidade.** Ponto inexistente no tenant, de outro tenant, ou
   existente mas fora do escopo do usuário — **inclusive o ponto `legacy`
   quando o escopo é restrito** — devolvem **o mesmo** `404
   FINANCE_REFERENCE_NOT_FOUND`, sem distinguir os três casos.
3. **Legado visível ao escopo global.** Visível e `company_id IS NULL` →
   `409 CASH_POINT_COMPANY_REQUIRED`.
4. **Visível, de empresa divergente da ativa.** → `409
   FINANCE_COMPANY_MISMATCH` com **um único campo**,
   `details.company_id` = empresa do ponto (reusa `ErrFinanceCompanyMismatch`
   de #273, mesmo formato — sem `active_company_id`/`resource_company_id`).
5. **Empresa do ponto == empresa ativa** → prossegue (`201`/`200`).

A comparação de `status` (passo 3) e a leitura de `version` para
`expected_version` (`PATCH`) ocorrem dentro da mesma `WithTenantTx` que faz o
`UPDATE`/lock de linha, nunca em leitura solta antes da transação —
resolve corrida entre duas escritas concorrentes pelo controle de versão
otimista do banco.

`GET /v1/finance/cash-points` **não muda** (escopo completo, leitura).
`POST /v1/finance/cash-points` **não muda** (sempre na empresa ativa, nunca
do corpo). O seletor de abertura de sessão (`CashDialogs.jsx:79`) **já**
filtra por `company_id === empresa ativa && status === 'active'` — não há
mudança de frontend aqui, só teste de regressão.

**P1 — auditoria ausente (fechado).**

- `POST /v1/finance/cash-points` grava, no mesmo `WithTenantTx` do insert,
  `audit.Entry{Action: "finance.cash_point.created", ResourceType:
  "finance.cash_point", ResourceID: <id>}` com `Detail`:
  `{"tenant_id","actor_user_id","cash_point_id","company_id","status"}` —
  sem `code` nem `name`. Falha da auditoria reverte a criação.
- `PATCH /v1/finance/cash-points/{id}` grava
  `audit.Entry{Action: "finance.cash_point.status_changed", ...}` com
  `Detail`: `{"tenant_id","actor_user_id","cash_point_id","company_id",
  "from_status","to_status"}`, só quando o `UPDATE` muda o status de fato.
  Falha da auditoria reverte a troca de status.
- **`expected_version` divergente → `409 VERSION_CONFLICT`** (literal
  confirmado no código — `repository.go`/`production_http.go` — não
  `FINANCE_VERSION_CONFLICT`), sem evento de auditoria.
- `status` pedido igual ao atual com versão correta → `200` sem incrementar
  `version` e sem evento novo (decisão do Analista — não é mudança real).

**Efeito de inativação (sem mudança de comportamento, aprovado por sonda).**
`PATCH status=inactive` bloqueia somente abertura de sessão **nova e que não
é replay** nesse ponto (`409 CASH_POINT_INACTIVE`). Sessão já aberta
continua operável (movimento, fechamento, consulta, lote) até ser fechada
pelo fluxo normal. Replay devolve a sessão original após inativação
quando o ponto continua visível (passo 1 acima). Reativar (`status=active`)
libera abertura nova novamente.

**P3 — idempotência de criação adiada (aceito).** A unicidade `(tenant_id,
company_id, code)` já impede duplicação de `POST /cash-points`; após
resposta incerta ou `409 CASH_POINT_CODE_CONFLICT`, a tela recarrega a lista
e orienta conferir antes de tentar de novo. Sem `Idempotency-Key` própria
nesta fatia (a abertura de sessão já tem a sua própria, usada no passo 1).

Nenhuma migration nova: tabela, índices, `CHECK` de código e RLS de
`finance.cash_point` já existem (`migrations/0062`). Nenhum ADR novo — reusa
integralmente ADR 0058 §6.2.

## Adendo de 17/12/2026 — #276: tolerância de caixa por ponto, empresa ou
tenant

Desenho completo em
`docs/design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md`;
modelo de dados e regra de precedência em
`docs/adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md`. Este adendo só
documenta a API nova; já revisado após o parecer do Analista
(`docs/qa/financeiro-276-desenho-parecer-2026-12-17.md`) — pendências de
desenho fechadas, resta só autorização e implementação (migration, código,
Caddy, frontend).

**Segregação por jornada (identidade que impede autoaprovação).** No
fechamento **online** de sessão (mesma transação), `requested_by` do
`finance.approval` é `closure.UserID`, quem fecha — a trigger
`approval_decision_reject_self` (recusa `decided_by = requested_by`) basta.
No **lote**, a decisão aprovada grava `closed_by = COALESCE(closed_by,
decided_by)` e `requested_by` já é o operador que iniciou a conferência —
mesma trigger, mesma garantia. No caminho **offline/relay**: a sessão
sincroniza já fechada (`closed_by` preenchido pelo dispositivo), e o
financeiro cria o pedido depois via `POST /v1/finance/approvals`, cujo
`requested_by` é quem chamou esse endpoint, não necessariamente quem
fechou. Por isso `finance.approval` ganha `performed_by` (identidade de
quem realizou a ação sob aprovação). A origem **depende da jornada**
(correção após re-revisão, ADR 0068 D5.1): sessão online e lote gravam
`performed_by = requested_by` (mesmo valor, `closure.UserID`/`userID`,
nunca `closed_by` do lote — que no lote só é preenchido na decisão e pode
ser o aprovador); o caminho offline **não lê `closed_by` como fonte de
`performed_by`** (revisado 17/12/2026, decisão do Líder: `closed_by` sem
procedência verificada nunca habilita autoria, esteja presente ou
ausente) — os dois casos respondem `403
CASH_CLOSE_AUTHOR_INDETERMINATE` na criação, e **`409
CASH_CLOSE_PERFORMER_UNKNOWN` fica retirado** (cobria só o caso ausente).
Efeito: a criação de pedido offline fica bloqueada até a proteção de
`closed_by`/relay existir (fora desta fatia); o Go da #276 cria e decide
apenas pedidos de sessão online/lote, onde `performed_by = requested_by`
já é comprovado sem depender dessa coluna.

**Guarda unificada de `cash_close` — com ou sem `performed_by`, aprovação e
rejeição (corrigida após quarta e quinta revisões, ADR 0068 D5.1).** A tabela
`finance.approval_decision` só tem `id, tenant_id, approval_id, decision,
decided_by, decided_at, note`; a guarda (Go, **antes do INSERT** da decisão
para aprovar ou rejeitar, e a trigger do banco como defesa final) carrega o
pedido de `finance.approval` pelo tenant e `approval_id`, resolve a sessão
pelo `subject_type`/`subject_id` do pedido travando-a (`FOR UPDATE`) e resolve
a empresa pelo ponto da sessão no mesmo tenant (`cash_session` não tem
`company_id`). Sessão `open` + `requires_approval=true` + `approval_id` vivo
igual a este pedido + empresa do ponto = empresa do pedido: vale a checagem
de identidade (`decided_by = requested_by`/`performed_by` →
`403 SELF_APPROVAL_NOT_ALLOWED`, recusa individual, outro aprovador decide).
Qualquer outro estado — sessão fechada (offline legado ou novo, com
`closed_by` ausente, presente, igual ou diferente do decisor),
desvinculada/pedido duplicado, sujeito ou empresa divergente — bloqueia
**todos** com `403 CASH_CLOSE_AUTHOR_INDETERMINATE`; no replay de pedido
pendente, `200` com `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
independentemente do decisor; nunca converte `closed_by` igual em
`SELF_APPROVAL_NOT_ALLOWED`. Sem migração de dado. **Efeito prático:**
enquanto a proteção de `closed_by` (`REVOKE UPDATE` + escrita única, ADR 0068
D5.1) não existir, nenhuma decisão de `cash_close` offline é aceita além do
bloqueio — deliberado, não é lacuna; a conclusão com snapshot divergente do
pedido aprovado devolve `409 APPROVAL_NOT_GRANTED` sem concluir a sessão nem
criar novo pedido nessa chamada.

A tolerância aplicada no fechamento de sessão (`scope='session'`) e de lote
(`scope='batch'`) deixa de ser só por tenant: passa a existir, nesta ordem
de precedência (a mais específica vigente na data civil
`America/Sao_Paulo` vence, sem somar níveis), **ponto → empresa → tenant**;
sem nenhuma linha vigente em nenhum nível, o limite é 0. O nível de ponto
só existe para `scope='session'` — um lote nunca é de um único ponto (tem
`company_id` próprio, sempre de uma única empresa), então lote resolve só
por empresa ou tenant.

### `GET /v1/finance/cash-tolerances`

`finance:read` (independente da permissão de configurar). **Envelope
único (corrigido após segunda re-revisão, ADR 0068 D5.3):**
`{items: [...linhas brutas filtradas...], effective: {amount_cents,
level} | null}`. `items` é sempre a listagem, presente mesmo com `scope`
informado — nunca substituída pela prévia. `effective` só é não-nulo
quando `scope` (`session`/`batch`) é informado; a prévia participa também
no nível tenant quando empresa/ponto estão ausentes. `point_id`/
`company_id`/`on_date` informados **sem** `scope` → `400
VALIDATION_ERROR`. `point_id` deriva a empresa e valida contra
`company_id` se também informado (`409 FINANCE_COMPANY_MISMATCH` se
divergir); quando os dois vêm juntos, **ambas as referências são
validadas** (existência + visibilidade de cada uma), inclusive no `GET`
(correção ADR 0068 D5.2 — não só derivação a partir do ponto).
`scope='batch'` com `point_id` → `400`. `on_date`, quando presente, filtra
`items` (linhas vigentes naquela data) **e** participa da resolução de
`effective`; sem `on_date`, os dois usam a data civil de São Paulo no
instante da chamada. Quando a prévia cai para um nível mais amplo que o
pedido (ex.: ponto sem regra própria, resolve por empresa),
`effective.level` reflete o nível que respondeu — `items` continua
restrito ao ponto/empresa pedidos, os dois campos podem divergir em
nível sem que isso seja erro. `effective.amount_cents` com `level=none` é
"nenhuma regra vigente"; os demais níveis com valor `0` são "zero
configurado deliberadamente" — só `level` distingue os dois casos.

### `POST /v1/finance/cash-tolerances`

`finance:configure_cash_tolerance` sozinha (independente de
`finance:write`). **Não** usa a checagem estática de rota de
`payment-thresholds` (resolve só contra a empresa ativa da sessão); usa
`AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany` contra a
empresa-alvo (derivada do ponto ou do `company_id` do corpo), para não
bloquear um usuário com grant só na empresa B operando com A ativa
(correção ADR 0068 D5.2). Permissão nova,
segregada de `finance:configure_approval_threshold` e de
`finance:approve_cash`/`finance:approve_cash_batch` — configurar o limite
não é aprovar, nem é o mesmo limite do teto de baixa a pagar). Corpo:
`{scope, amount_cents, valid_from, valid_to?, company_id?, point_id?}`.

Ordem de validação (ação/tenant → visibilidade uniforme → grant específico
→ demais validações de negócio; visibilidade sempre antes de divergência
de empresa):

- Sem a ação `finance:configure_cash_tolerance`, ou nível tenant sem
  `record_scope=all` com empresa efetiva nula (atenção: um grant `all`
  concedido por grupo vinculado só a uma empresa **não** é tenant-global —
  `ListEffectivePermissions` resolve a empresa efetiva por
  `COALESCE(grupo, vínculo)`) → `403 PERMISSION_DENIED`.
- `amount_cents >= 0` (zero é válido e distinto de "sem linha", que também
  resolve para 0 mas sem registro de quem decidiu).
- `scope='batch'` com `point_id` informado → `400 VALIDATION_ERROR`.
- `point_id` fora do tenant ou fora do escopo **visível** → `404
  FINANCE_REFERENCE_NOT_FOUND` (uniforme, não distingue inexistente de
  invisível); ponto `legacy` (sem empresa) → `409
  CASH_POINT_COMPANY_REQUIRED`; só depois de confirmada a visibilidade,
  `company_id` do corpo divergente da empresa do ponto → `409
  FINANCE_COMPANY_MISMATCH` com `details.company_id` = empresa do ponto
  (mesmo formato de campo único de #275/#273).
- `company_id` sem `point_id`, fora do tenant ou do escopo visível → `404
  FINANCE_REFERENCE_NOT_FOUND`.
- Referência visível mas sem grant de `finance:configure_cash_tolerance`
  cobrindo aquela empresa (nem `all`, nem grant direto nela, via
  `AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany`) → `403
  PERMISSION_DENIED`.
- Sobreposição de vigência no mesmo nível (ponto, ou empresa, ou tenant) →
  `409 CASH_TOLERANCE_OVERLAP` (mesmo padrão de `PAYMENT_THRESHOLD_OVERLAP`,
  só o nome muda). Linhas vigentes e sobrepostas em **níveis diferentes**
  para o mesmo ponto não conflitam — a precedência resolve em tempo de
  fechamento.
- Auditoria `finance.cash_tolerance.created` na mesma transação, `Detail:
  {tenant_id, actor_user_id, cash_tolerance_id, scope, company_id,
  point_id, amount_cents, valid_from, valid_to}`. Sem `Idempotency-Key`
  própria (mesmo padrão de `payment_threshold`: o `EXCLUDE` já impede
  duplicação; após `409 CASH_TOLERANCE_OVERLAP` a tela recarrega).

Resposta `201` com o item completo criado (`id`, `scope`, `company_id`,
`point_id`, `amount_cents`, `valid_from`, `valid_to`, `version`) — o
mesmo formato de item usado em `items` do `GET`, nunca um subconjunto.

### `PATCH /v1/finance/cash-tolerances/{id}`

Mesma permissão de nível do `POST` (mesma ordem de erro: ação/tenant →
visibilidade uniforme → grant específico), resolvida pela linha existente
(não pelo corpo). Corpo: `{valid_to, expected_version}` — só **encurta** a
vigência, nunca edita `amount`/`scope`/`company_id`/`point_id` (mudar
valor é criar linha nova com `valid_from` no dia seguinte ao `valid_to`
inclusivo da linha encerrada, igual a `payment_threshold`). Linha sem fim
definido (`valid_to = NULL`) é representada como `valid_to: null` tanto na
leitura quanto no corpo enviado; campo omitido no corpo do `PATCH`
significa "não alterar", nunca "limpar para null" (limpar não é suportado).
**Ordem de validação (P2.5):** `expected_version` é conferido **depois**
da visibilidade/grant e **antes** de validar `valid_to` — um conflito de
versão nunca é mascarado por um erro de intervalo calculado sobre dado
desatualizado no cliente. `expected_version` divergente → `409
VERSION_CONFLICT`; id inexistente ou fora do escopo visível → `404
FINANCE_REFERENCE_NOT_FOUND`; `valid_to` fora de `[valid_from, valid_to
atual]` → `400 VALIDATION_ERROR`. Resposta `200` com o item completo
atualizado (mesmo formato de item do `GET`/`POST`), nunca um corpo vazio
ou parcial. **Tabela única de comportamento do `PATCH`, fechada após quarta re-revisão
(consolida o que estava espalhado e divergente entre contrato/ADR/desenho
em um só lugar; é esta tabela que os três documentos passam a referenciar
daqui em diante, sem repetir prosa divergente):**

| Corpo enviado | Estado atual da linha | `expected_version` válida | `expected_version` obsoleta |
| --- | --- | --- | --- |
| campo `valid_to` **omitido** | aberta ou encerrada | `200`, no-op (nenhum campo de data foi pedido) | `409 VERSION_CONFLICT` |
| `valid_to: null` explícito | **aberta** (já `null`) | `200`, no-op (estado pedido já é o atual) | `200`, no-op (mesma exceção: resultado já alcançado, independe da versão no corpo) |
| `valid_to: null` explícito | **encerrada** (`valid_to` não nulo) | `400 VALIDATION_ERROR` (reabrir não é encurtamento, sem contrato) | `409 VERSION_CONFLICT` (a versão é checada antes da validação de intervalo, regra geral de ordem — só quando a versão bate é que a tentativa de reabrir chega a ser avaliada e rejeitada) |
| `valid_to` **igual** ao já vigente (não nulo) | encerrada | `200`, no-op | `200`, no-op (exceção desta revisão: resultado desejado já alcançado, não é `VERSION_CONFLICT`) |
| `valid_to` **anterior** ao vigente (encurta) | aberta ou encerrada | `200`, aplica (nova `version`, auditoria) | `409 VERSION_CONFLICT` |
| `valid_to` **posterior** ao vigente (estende) | encerrada | `400 VALIDATION_ERROR` (PATCH só encurta) | `409 VERSION_CONFLICT` (mesma regra de ordem: versão checada antes do intervalo) |

A exceção "no-op mesmo com versão obsoleta" vale **só** quando o
`valid_to` enviado é idêntico ao que a linha já tem agora (incluindo
`null`=`null`) — é a única situação em que o estado desejado já foi
alcançado por outra escrita concorrente, então não há conflito real a
reportar. Fora dela, a ordem geral do PATCH prevalece sempre:
`expected_version` é conferido **antes** de qualquer validação de
`valid_to` (reabrir, estender ou qualquer outra), nunca depois — um
conflito de versão nunca é mascarado por um erro de intervalo calculado
sobre dado desatualizado no cliente, e a recíproca também vale: um erro
de intervalo só aparece quando a versão informada já bate com a atual.
Linha de substituição (`POST` novo) deve começar no dia seguinte ao
`valid_to` (inclusivo) da linha anterior para não colidir no `EXCLUDE`;
na lacuna entre o fim de uma linha e um `POST` posterior, a resolução cai
para o próximo nível — efeito esperado, não erro.

**Recuperação após resposta incerta — fechado nesta revisão (a versão
anterior citava um `GET .../{id}` que não existe no contrato; só a
coleção é contratada).** Após timeout/conexão perdida em `POST` ou
`PATCH`, repetir **a listagem do mesmo nível** (`GET
/v1/finance/cash-tolerances`) antes de repetir a escrita, nunca reenviar
às cegas — e o filtro de data por padrão (só regras vigentes **hoje**)
não é suficiente para recuperar uma linha **futura** (`valid_from` >
hoje) nem uma linha **recém-encerrada** (`valid_to` < hoje): o contrato
não define um filtro de intervalo (não existe `valid_from`/`valid_to` como
parâmetro de busca, só `on_date` pontual — ver `GET` acima); **corrigido
nesta revisão (fecha a divergência entre ADR/desenho/contrato sobre um
"filtro de intervalo" que nunca foi especificado com nome e semântica):
em vez de inventar um filtro novo, a recuperação usa o `on_date` já
contratado com o valor que a própria escrita conhece** — para uma linha
**futura** (`valid_from` > hoje), repetir a listagem com `on_date =
valid_from` da linha que acabou de ser enviada no `POST` original
(conhecido pelo chamador, pois foi ele quem o informou) resolve `effective`
e filtra `items` para aquela data, que inclui a linha recém-criada; para
uma linha **recém-encerrada** (`valid_to` < hoje), repetir a listagem com
`on_date` igual ao próprio `valid_to` novo (antes de ele virar passado,
ou qualquer data dentro de `[valid_from, valid_to]` da linha) encontra a
linha ainda vigente naquele dia. Em ambos os casos, a confirmação final é
por **dado da linha** (`id`, `amount_cents`, `valid_from`/`valid_to`,
`version`) comparado ao que a escrita pretendia, não por presença na
listagem padrão (sem `on_date`, que só mostra vigentes hoje). `on_date`
não tem limite de passado/futuro — qualquer data é aceita, a listagem
nunca restringe silenciosamente a "hoje" quando `on_date` é informado.
Testes de contrato cobrem: no-op com versão vencida (acima), resposta
perdida seguida de recuperação via `GET` com `on_date` igual ao
`valid_from`/`valid_to` conhecido pelo chamador, e tentativa de
substituição futura (`POST` com `valid_from` no futuro, recuperável pela
mesma listagem com `on_date` futuro). Se a criação da linha de
substituição falhar depois de um `PATCH` que já encurtou a anterior, a
recuperação é tentar o `POST` novamente — a linha antiga encurtada
permanece válida, sem necessidade de desfazer o `PATCH`.

### Fechamento de sessão e de lote

Sem rota nova. `POST .../cash-sessions/{id}/close` e
`POST .../cash-batches/{id}/close` passam a resolver o limite pela
precedência acima (hoje só tenant+scope), derivando `company_id`/
`point_id` sempre da sessão/lote já autorizado no servidor. **Matriz de
reuso por jornada, corrigida após terceira re-revisão (17/12/2026, ADR
0068 D4.1):**

- **Sessão — a ordem abaixo é mudança de contrato proposta por esta
  fatia, não comportamento atual** (hoje o cálculo da tolerância ocorre
  antes da busca por snapshot). Busca um pedido existente pelo snapshot
  exato (`expected`/`counted`/`difference`), entre os desfechos
  **aprovado → pendente → rejeitado**, não só pendente — encontrando
  qualquer um, reaproveita sem nova resolução, mesmo que a tolerância
  vigente tenha mudado desde então (protege contra bypass por mudança de
  config enquanto há pedido aprovado ou rejeitado para o mesmo
  fechamento). **Desfecho aprovado não fecha direto:** devolve `409
  CASH_TOLERANCE_EXCEEDED` com o envelope (`approval_id`), exigindo
  conclusão explícita do chamador — o `200` representa sempre o item
  (fechamento concluído), o `409` sempre o envelope com `approval_id`.
  Só sem nenhum snapshot correspondente resolve a tolerância vigente
  agora. **Duas checagens de idempotência preservadas através da
  reordenação:** replay por `close_idempotency_key` idêntica (nível da
  sessão, fechamento persistido) é tratado antes de tudo, como devolução
  do resultado já persistido, sem tocar snapshot; chave reaproveitada com
  parâmetros divergentes é conflito, recusado antes da busca por
  snapshot; **separadamente**, a verificação da chave de idempotência da
  criação/reuso do próprio pedido (`POST /v1/finance/approvals`) continua
  no criador/reutilizador do pedido — a reordenação não elimina essa
  segunda checagem.
- **Lote:** não busca pedido por snapshot. Com `status='pending_approval'`
  qualquer novo close é recusado de imediato, antes de avaliar tolerância
  — exige decisão primeiro. Com `status='draft'`, exige `expected_version`
  batendo com a versão atual; chave de idempotência escopada a `(id,
  version)`, protegendo só a repetição exata da mesma tentativa — essa
  chave **não garante replay HTTP do lote depois de uma transição**
  (a versão muda na transição; o cliente deve reconsultar o estado, não
  repetir o POST original às cegas). Mudança de regra de tolerância
  enquanto o lote está `pending_approval` não reabre nada — a decisão
  avalia o snapshot gravado no pedido, não a config atual. **Transição
  corrigida:** aprovação fecha o lote (`status='closed'`); **só
  rejeição** volta o lote a `draft` com versão nova, e só então uma nova
  tentativa resolve a tolerância vigente do zero.

A resposta ganha `tolerance_applied_cents` **e** `tolerance_applied_level`
(`point|company|tenant|none`), gravados no pedido no instante da criação
e replicados no fechamento definitivo, direto ou pós-decisão — aparecem
no `200` (item) e no `409 CASH_TOLERANCE_EXCEEDED` (envelope), logo após
`approval_id` no corpo. Retomada com `approval_id` existente carrega a
política vigente no momento do pedido original. **Exceção de nulidade
(fechada nesta revisão):** quando a retomada é de um pedido **legado**,
criado antes de `tolerance_applied_*` existir, as duas colunas do
fechamento são gravadas `NULL` explicitamente mesmo que o fechamento em
si ocorra depois da migração — "sempre preenchido" vale só para pedidos
criados depois da migração; nunca se sintetiza um valor para cobrir a
lacuna de um pedido legado. Fechamentos anteriores a esta mudança, sem
esses metadados, têm as duas colunas `NULL` — ausência de dado legado,
não um terceiro valor condicional. **Limitação
declarada**: a aplicação offline completa da política pelo relay (decisão
local sem round-trip, quando há cache de tolerância sincronizado) ainda
não existe. "Encaminha para revisão sem regra confiável" é **intenção de
contrato**, não comportamento garantido hoje — depende de dependências de
relay não satisfeitas (vínculo verificado de `actor_subject_id`/
`occurred_at`, payload de `cash_close` sem campo de política/identidade;
ver `relay-operations-v1.md`/`relay-sync-v1.md`); a prova ponta a ponta
fica pendente, fora desta fatia. O restante do fluxo de aprovação
(`approval_id`, reuso do pedido pelo mesmo snapshot) não muda. A garantia
de segregação usa, em cada jornada, a identidade descrita no início deste
adendo (`requested_by` no caminho online/lote; `requested_by` +
`performed_by` no caminho offline).

Nenhuma migração aplicada é editada: `finance.cash_tolerance`
(`migrations/0062`) recebe `company_id`/`point_id` nullable e `EXCLUDE`
ampliado em migration nova, forward-only. Linhas tenant-wide existentes
continuam válidas sem alteração de dado.
