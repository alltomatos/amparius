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
relação ao snapshot, o close responde `409 APPROVAL_NOT_GRANTED`.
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
o fechamento e criar pedidos em série (pK2PIlMh).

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
| 409 | `CASH_BATCH_SESSION_INELIGIBLE` | Sessão aberta, de outra empresa/tenant, já em lote ativo ou com aprovação de fechamento pendente |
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
