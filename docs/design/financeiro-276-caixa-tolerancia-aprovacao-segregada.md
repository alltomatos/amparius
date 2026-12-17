# #276 — FIN-UI-17: Caixa — tolerância configurável e aprovação segregada

Desenho/contrato (documental, sem código/migration/commit). Issue
[#276](https://github.com/alltomatos/amparius/issues/276), depende de #275
(concluída, `bf48b17`). Decisão de origem: `docs/design/financeiro-decisoes-2026-12-10.md`
(decisão 5). ADR novo: `docs/adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md`
— contém o modelo de dados, a precedência ponto→empresa→tenant, a permissão
nova e as pendências de confirmação. Este documento cobre API, frontend,
aceite e fatias; não repete o que já está no ADR.

## 1. O que já existe (conferido no código)

- `finance.cash_tolerance` (migration 0062): só `tenant_id` + `scope`
  (`session`/`batch`), sem empresa/ponto. `resolveCashToleranceCents`
  (`internal/modules/finance/cash_point.go:214`) resolve só por
  tenant+scope na data civil `America/Sao_Paulo`.
- Nenhuma rota HTTP de tolerância hoje — testes inserem direto no banco
  (`cash_close_offline_approval_http_test.go` e outros).
- `CloseCashSession` (`cash_session.go:457`) já: (a) calcula
  `differenceCents`; (b) chama `resolveCashToleranceCents(..., "session", ...)`
  só quando `closure.ApprovalID == uuid.Nil`; (c) acima do limite, cria/reusa
  um `finance.approval{kind:"cash_close"}` e marca a sessão
  `requires_approval=true`; (d) com `ApprovalID` presente, exige decisão
  `approved`, snapshot de `expected/counted/difference` idêntico, e que o
  pedido não tenha sido usado por outra sessão (`ErrApprovalAlreadyUsed`).
- `CloseCashBatch` (`cash_batch.go:987`) segue o mesmo padrão com
  `scope="batch"` (`cash_batch.go:1099`); o lote **tem uma única
  `company_id`** (coluna própria da tabela, `cash_batch.go:94`) — sessões de
  empresas diferentes não entram no mesmo lote (checado em
  `cash_batch.go:776`). Isso resolve a pergunta do Líder sobre "qual nível
  vale no lote": o lote nunca é multi-CNPJ, então o nível de ponto nunca se
  aplica a lote (ADR 0068, D1) e o nível de empresa é sempre resolvível sem
  ambiguidade.
- Segregação "quem fechou não aprova" — **corrigido pelo parecer P1**:
  `reject_self_approval()` (migration 0060) só recusa
  `decided_by = approval.requested_by`. No fechamento **online**, dentro da
  mesma transação, `requested_by = closure.UserID` (quem fecha), então a
  trigger basta. No **lote**, a decisão aprovada grava
  `closed_by = COALESCE(closed_by, decided_by)` e `requested_by` já é o
  operador que iniciou a conferência — também coberto. No caminho
  **offline/relay**: a sessão chega sincronizada já `closed +
  requires_approval=true + approval_id=NULL`, e o financeiro cria o pedido
  **depois**, via `POST /v1/finance/approvals` →
  `RequestCashCloseApproval` (`approval_repository.go`), que grava
  `requested_by = principal.UserID` de quem chamou o endpoint — a consulta
  **não lê** `cash_session.closed_by`. Logo, quem fechou fisicamente a
  sessão pode ser depois quem decide, sem violar a trigger (ela nunca viu a
  identidade de quem fechou). Confirmado por leitura de código
  (`approval_repository.go`, `approval_http.go`,
  `cash_close_offline_approval_http_test.go` — o teste existente grava e
  solicita com o mesmo usuário "owner", não prova atores distintos).
  Correção adotada (ADR 0068 D5.1, revisada 17/12/2026 — decisão do
  Líder): nova coluna `finance.approval.performed_by`; para sessão
  online/lote, igual a `requested_by` (comprovado); para o caminho
  offline, `cash_session.closed_by` **não** é aceito como fonte de
  `performed_by` — presente ou ausente, a coluna não tem procedência
  verificada hoje, então os dois casos recusam a criação do pedido com
  `403 CASH_CLOSE_AUTHOR_INDETERMINATE` (não mais `409
  CASH_CLOSE_PERFORMER_UNKNOWN`, retirado). Trigger estendida para
  recusar também `decided_by = performed_by` nos casos online/lote; a guarda
  vale para todo `cash_close` (com ou sem `performed_by`), roda para
  aprovação e rejeição antes do INSERT da decisão na camada Go (com a trigger
  como defesa final) e carrega o pedido de `finance.approval` pelo tenant e
  `approval_id` da decisão, resolve a sessão pelo sujeito do pedido travada
  com `FOR UPDATE`, e a empresa pelo ponto da sessão no mesmo tenant;
  qualquer `closed_by` sem procedência — ausente, igual ou diferente do
  decisor — em sessão fechada/desvinculada/empresa divergente é indeterminado
  (`CASH_CLOSE_AUTHOR_INDETERMINATE`), nunca autoaprovação (`actionable=true`
  só no caminho online, para recusa individual). Efeito: o caminho offline de
  aprovação fica bloqueado nesta fatia até a proteção de `closed_by`/prova do
  relay existir; o rollout tem três fases aditivas com publicação granular
  desligada enquanto houver binário antigo (ADR 0068 D5.1). Vira AC-276-09
  revisado (abaixo), não é mais tratado como "nenhuma lacuna".
- Modelo análogo mais próximo: `finance.payment_threshold` +
  `payment_threshold_http.go`/`payment_threshold.go` — teto por empresa (ou
  tenant quando `company_id IS NULL`), `EXCLUDE` de vigência com `COALESCE`,
  escopo de configuração `all` vs. empresa (`paymentThresholdScope`),
  encerramento por `PATCH .../valid_to` com `expected_version`, sem
  `Idempotency-Key` própria. A API de tolerância replica esse padrão,
  estendido para três níveis.

## 2. API (contrato novo — adendo em `finance-cash-sessions-v2.md`)

### `GET /v1/finance/cash-tolerances`

Permissão: `finance:read` (independente de `finance:configure_cash_tolerance`
— ver com quem configura é feito no `POST`/`PATCH`). **Envelope único,
corrigido após segunda re-revisão (ADR 0068 D5.3):**
`{items: [...linhas brutas filtradas...], effective: {amount_cents,
level} | null}` — `items` é sempre a listagem (mesmo com `scope`
informado; a versão anterior deste documento e o D5.3 do ADR sugeriam
formatos diferentes, o que contradizia a AC-276-11; agora é um único
envelope aditivo, documentado igual nos três lugares). Listagem simples
(sem filtros) sempre válida, igual ao escopo financeiro do usuário (ADR
0065): tenant-wide sempre visível; empresa/ponto só dentro do escopo.
Quando `scope` (`session`/`batch`) é informado explicitamente, `effective`
deixa de ser `null` e traz a **prévia de resolução efetiva** (ADR 0068
D1), inclusive no nível tenant quando empresa/ponto estão ausentes dos
filtros.
`point_id`/`company_id`/`on_date` informados **sem** `scope` → `400
VALIDATION_ERROR` (não dá para resolver sem saber qual tolerância —
sessão ou lote). `point_id` deriva a empresa automaticamente e valida
consistência com `company_id` se também informado (mesmo erro
`FINANCE_COMPANY_MISMATCH` do `POST`, §abaixo). Quando ponto **e** empresa
vêm juntos, **as duas referências são validadas** (existência +
visibilidade de cada uma, pela mesma ordem de erro do `POST`, **exceto os
passos 1 e 3 — ação/tenant e grant específico de configuração —, que não
se aplicam à leitura** (correção após segunda re-revisão: a versão
anterior só excluía o passo 1, deixando a leitura implicitamente presa ao
grant de configurar)) — não só a derivação automática a partir do ponto
(correção ADR 0068 D5.2). A checagem de visibilidade de empresa (passo 2,
único que permanece) usa `AllowsEffectiveForCompany`/
`AllowsEffectiveWithoutCompany`, nunca a empresa ativa da sessão como
proxy. `scope='batch'` com
`point_id` → `400` (lote nunca tem nível de ponto, ADR 0068 D1).
`on_date`, quando presente, filtra `items` (linhas vigentes naquela data)
**e** participa da resolução de `effective`; sem `on_date`, os dois usam a
data civil de São Paulo no instante da chamada. Quando a prévia cai para
um nível mais amplo que o pedido (ponto sem regra própria resolve por
empresa, por exemplo), `effective.level` reflete o nível que respondeu —
`items` continua restrito ao ponto/empresa pedidos; os dois campos podem
divergir em nível sem que isso seja erro. `effective` usa o mesmo
resolvedor Go de `resolveCashToleranceCents` (D4 do ADR), nunca uma cópia
da lógica no HTTP. `level=none` com valor `0` significa "nenhuma regra
vigente"; os demais níveis com `0` significam "zero configurado
deliberadamente" — só `level` distingue os dois casos. A tela de
fechamento não re-chama este `GET`: lê `tolerance_applied_cents`/
`tolerance_applied_level` da própria resposta de fechamento (ver "Impacto
em close" abaixo).

### `POST /v1/finance/cash-tolerances`

Permissão: `finance:configure_cash_tolerance` (sozinha, independente de
`finance:write`). **Correção (ADR 0068 D5.2):** a checagem **não** copia o
padrão de rota estática de `payment-thresholds`
(`production_http.go`), que resolve a permissão só contra a empresa ativa
da sessão — isso bloquearia um usuário com grant só na empresa B de
configurar tolerância para B com A ativa, cenário que esta tela precisa
suportar. Em vez disso, usa `AllowsEffectiveForCompany(ctx, principal,
finance:configure_cash_tolerance, targetCompanyID)` quando há empresa-alvo
(derivada do ponto ou do `company_id` do corpo) e
`AllowsEffectiveWithoutCompany(...)` para o nível tenant. Corpo:
`{scope, amount_cents, valid_from, valid_to?, company_id?, point_id?}`.

Validações, nesta ordem (ordem de erro do ADR 0068 D5.2 — ação/tenant
primeiro, depois visibilidade uniforme, depois grant específico; nunca
revela divergência de empresa antes de confirmar visibilidade):

1. Usuário sem a ação `finance:configure_cash_tolerance`, ou pedido de
   nível tenant (sem `company_id`/`point_id`) sem `record_scope=all` com
   empresa efetiva nula → `403 PERMISSION_DENIED` (checagem "de tipo de
   operação", antes de olhar as referências do corpo).
2. `amount_cents >= 0`, `valid_from` presente, `valid_to` ausente ou
   `>= valid_from` (mesma validação de `payment_threshold`, mas `amount`
   pode ser **zero** aqui — zero explícito é uma política válida, diferente
   de "sem linha" que também resulta em zero; a diferença importa para
   auditoria de quem decidiu zero deliberadamente).
3. `scope='batch'` com `point_id` informado → `400 VALIDATION_ERROR`
   (ADR 0068 D3).
4. `point_id` informado: resolve a empresa do ponto; se o ponto não existe
   no tenant ou está fora do escopo **visível** do usuário → `404
   FINANCE_REFERENCE_NOT_FOUND` (mesmo padrão uniforme de #275 — não
   distingue "não existe" de "existe mas você não vê"); se o ponto é o
   `legacy` (`company_id IS NULL`) → `409 CASH_POINT_COMPANY_REQUIRED`
   (reusa o erro de #275 — ponto sem empresa não entra em regra de
   tolerância); **depois** de confirmada a visibilidade, se `company_id` do
   corpo foi enviado e diverge do ponto → `409 FINANCE_COMPANY_MISMATCH`
   com `details.company_id` = empresa do ponto.
5. `company_id` informado (sem `point_id`): deve existir e estar no escopo
   **visível** do usuário, senão `404 FINANCE_REFERENCE_NOT_FOUND`.
6. Referência (ponto/empresa) visível mas sem grant de
   `finance:configure_cash_tolerance` cobrindo aquela empresa específica
   (nem `all`, nem grant direto nela, verificado via
   `AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany`) → `403
   PERMISSION_DENIED`.
7. `INSERT`; violação do `EXCLUDE` (`23P01`) → `409
   CASH_TOLERANCE_OVERLAP` (mesmo literal de `PAYMENT_THRESHOLD_OVERLAP`,
   `production_http.go:525`, só o nome muda).
8. Auditoria `finance.cash_tolerance.created` no mesmo `WithTenantTx`,
   `Detail: {tenant_id, actor_user_id, cash_tolerance_id, scope, company_id,
   point_id, amount_cents, valid_from, valid_to}` — não há nome/código
   livre a esconder aqui (campos já são todos estruturados), então não há
   lista de exclusão como em `bankAccountAuditDetail`.

Resposta `201`.

### `PATCH /v1/finance/cash-tolerances/{id}`

Permissão `finance:configure_cash_tolerance` igual ao nível da linha (mesma
ordem de erro do `POST`: ação/tenant → visibilidade uniforme (`404` se
id inexistente ou fora do escopo visível) → grant específico resolvido
pela linha existente, nunca pelo corpo). Corpo: `{valid_to,
expected_version}` — só **encurta** a vigência de uma linha existente,
nunca edita `amount`/`scope`/`company_id`/`point_id` (mesmo padrão de
`EndPaymentThreshold`; mudar valor é criar linha nova, com `valid_from` no
dia seguinte ao `valid_to` inclusivo da linha encerrada — senão colide no
`EXCLUDE`). Linha sem fim definido (`valid_to = NULL`) é representada como
`valid_to: null`; campo omitido no corpo do `PATCH` significa "não
alterar", nunca "limpar" (não suportado). **Ordem de validação (P2.5):**
`expected_version` é conferido depois da visibilidade/grant e **antes**
de validar `valid_to`, para que um conflito de versão nunca seja mascarado
por um erro de intervalo calculado sobre dado desatualizado no cliente.
`expected_version` divergente → `409 VERSION_CONFLICT`; `valid_to` fora de
`[valid_from, valid_to atual]` → `400 VALIDATION_ERROR`. Resposta `200`
com o item completo atualizado (mesmo formato do `GET`/`POST`), nunca
parcial. **Tabela única, fechada após quarta re-revisão** (substitui a
prosa de "três casos" anterior, que divergia do contrato): o
comportamento completo — campo omitido, `null` explícito sobre linha
aberta/encerrada, mesma data, data que encurta, data que estende,
cruzado com versão válida/obsoleta — está em
`finance-cash-sessions-v2.md` ("Tabela única de comportamento do
`PATCH`"); este desenho não repete a tabela, só a referencia. Ponto
central: `valid_to` igual ao já vigente (incluindo `null=null` numa
linha aberta) é no-op **mesmo com `expected_version` obsoleta** — sem
nova `version`, sem auditoria (mesma regra "sem evento para não-mudança"
de #275) — é a única exceção à ordem geral (`expected_version` antes de
`valid_to`); `null` explícito sobre linha **encerrada** (tentar reabrir)
nunca é no-op, é sempre rejeitado (`400` com versão válida, `409` com
versão obsoleta). **Recuperação após resposta incerta** (timeout): o
contrato não tem `GET .../{id}`, só a coleção — repetir
`GET /v1/finance/cash-tolerances` com `on_date` igual ao
`valid_from`/`valid_to` que a própria escrita conhece (não só "hoje")
localiza a linha futura ou recém-encerrada, confirmando por dado da
linha (`id`, valores, `version`); se a criação da linha de substituição
falhar depois do `PATCH` já ter encurtado a anterior, a recuperação é
repetir o `POST` — a linha antiga encurtada permanece válida e não
precisa ser desfeita. Na lacuna entre o fim de uma linha e um `POST`
posterior, a resolução cai para o
próximo nível (empresa/tenant/zero) — efeito esperado, documentado, não
erro.

### Impacto em `close` de sessão e de lote

Nenhuma rota nova; `CloseCashSession`/`CloseCashBatch` resolvem o limite com
a precedência do ADR 0068 em vez de só tenant+scope, derivando
`company_id`/`point_id` sempre da sessão/lote já autorizado no servidor,
nunca de parâmetro do chamador (ADR 0068 D4.3). A resposta de fechamento
(`cash_session_http.go`/`cash_batch_http.go`) ganha os campos
`tolerance_applied_cents` **e** `tolerance_applied_level`
(`point|company|tenant|none`) — tanto no `200` (fechamento direto) quanto
no `409 CASH_TOLERANCE_EXCEEDED` (foi para aprovação) — para a tela
mostrar "diferença de R$ X, limite de R$ Y (nível: ponto)" sem nova
chamada ao `GET`. **Matriz de reuso por jornada, corrigida após terceira
re-revisão (17/12/2026, ADR 0068 D4.1):**

- **Sessão — ordem é mudança de contrato proposta** (hoje o cálculo da
  tolerância ocorre antes da busca por snapshot; mover a busca para antes
  é proposta desta fatia, não comportamento atual). Busca pedido existente
  pelo **snapshot exato** (`expected`/`counted`/`difference`), entre
  **aprovado → pendente → rejeitado** nessa ordem — não só pendente.
  Encontrado qualquer um, reaproveita sem nova resolução, mesmo com
  tolerância vigente diferente. **Aprovado não fecha direto:** devolve
  `409 CASH_TOLERANCE_EXCEEDED` com o envelope (`approval_id`), exigindo
  conclusão explícita — `200` sempre representa o item, `409` sempre o
  envelope. Sem nenhum snapshot correspondente, resolve a tolerância
  vigente agora. **Dois caminhos de idempotência preservados no close, com
  equivalência fixada após quinta e sexta revisões, e um terceiro replay
  separado:** (1) replay por `close_idempotency_key` idêntica (nível da
  sessão) é tratado antes de tudo, devolvendo `200` com o já persistido sem
  tocar snapshot — compara sessão, `closed_by` (= usuário), `counted`,
  `close_note`, e `approval_id`/`expected_amount_cents` **só quando
  informados** na chamada; a decomposição por forma de pagamento (`counts`)
  **não** entra na equivalência (mesma chave com outra decomposição devolve o
  persistido sem gravar contagem nova); (2) a chave de pedido do **close
  online** (`requestCashCloseApproval`) é escopada ao tenant e, achado
  pedido existente, compara `kind='cash_close'`, sessão, empresa e os três
  totais; divergência → `409 IDEMPOTENCY_CONFLICT`, e essa chave **é
  conferida antes** do reuso por snapshot, do cálculo de tolerância e do
  fechamento abaixo do limite (close com chave coincidente nunca fecha
  direto: `409 CASH_TOLERANCE_EXCEEDED` com `approval_id`; pendente mantém
  vínculo; aprovado exige conclusão explícita em nova chamada com
  `approval_id` + chave própria de fechamento; rejeitado devolve o mesmo 409
  com o `approval_id` só para desfecho, não acionável → `409
  APPROVAL_NOT_GRANTED` se usado); (3) **replay de caixa por `POST
  /v1/finance/approvals`** (`RequestCashCloseApproval`): só a referência
  `cash_session_id`, sem totais no corpo; valida visibilidade/escopo e
  existência da sessão (`404`), compara `kind='cash_close'` + `subject_id`
  (referência divergente → `409 IDEMPOTENCY_CONFLICT`) e empresa/escopo
  (`403 FINANCE_SCOPE_DENIED` se divergir), devolvendo `200` com o pedido
  histórico existente **sem recomparar os totais atuais da sessão** nem
  exigir estado pendente atual; se pendente, devolve `200` com os campos de
  estado (`actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
  quando a autoria é indeterminada, inclusive em sessão legada com valores
  atuais diferentes); se decidido, a representação decidida sem esses campos.
- **Lote:** não busca por snapshot. Em `pending_approval`, qualquer novo
  close é recusado de imediato, antes de avaliar tolerância — exige
  decisão primeiro. Em `draft`, exige `expected_version` batendo com a
  versão atual; chave de idempotência escopada a `(id, version)` — não
  garante replay HTTP após uma transição. Mudança de regra enquanto
  pendente não reabre nada — a decisão avalia o snapshot do pedido, não a
  config atual. **Transição corrigida: aprovação fecha o lote
  (`status='closed'`); só rejeição volta a `draft` com versão nova** —
  só então uma nova tentativa resolve do zero.

Retomada com `approval_id` existente carrega a política vigente **no
momento do pedido original**, não a vigente agora (ADR 0068 D4.1).
`tolerance_applied_cents`/`tolerance_applied_level` são gravados no
pedido na criação e replicados no fechamento definitivo (direto ou
pós-decisão), exceto na **retomada de pedido legado sem esses campos**
(criado antes desta mudança): nesse caso as duas colunas do fechamento
são `NULL` explicitamente, mesmo que o fechamento ocorra depois da
migração — "sempre gravado" vale só para pedido já criado com esses
campos. Pedidos/fechamentos anteriores a esta mudança têm as duas colunas
`NULL` — ausência de dado legado, não um terceiro valor condicional — e a
UI cai num rótulo de fallback genérico nesse caso. Limitação declarada,
revisada após re-revisão (ADR 0068 D4.2): a aplicação
offline completa da política pelo relay (decidir localmente, sem
round-trip, quando há cache de tolerância) ainda não existe em
`relay/src/queue.rs`. A frase "sem regra confiável, encaminha para
revisão" é uma **intenção de contrato**, não um comportamento já garantido
— depende de dependências de relay hoje não satisfeitas (vínculo
verificado de `actor_subject_id`/`occurred_at`, validade do cache local,
codificação do snapshot/estado pendente no payload de `cash_close`, que
hoje só tem `counted_amount_cents`/`expected_amount_cents` sem nenhum
campo de identidade ou política). A prova ponta a ponta (dispositivo →
relay → servidor) fica pendente, fora desta fatia; esta fatia só prova o
servidor assumindo o estado pós-sync já correto no PostgreSQL (fixtures
SQL), nunca a sincronização real.

## 3. Frontend (não implementar nesta fatia — só desenho)

- Tela nova: **Financeiro → Caixa → Tolerâncias**, separada da tela de
  configurações financeiras mais ampla planejada na #323 (não duplicar —
  esta tela é específica de `cash_tolerance`, a #323 é o hub de navegação;
  o item "Tolerância de caixa" na #323, se existir, deve linkar para cá, não
  reimplementar).
- Lista agrupada por nível (Tenant / Empresa / Ponto), com filtro por
  empresa ativa; cada linha mostra `scope`, vigência, valor, e se está
  vigente hoje. Somente leitura quando o usuário não tem
  `finance:configure_cash_tolerance` para aquele nível (botões de
  criar/encerrar ocultos, não só desabilitados — mesmo padrão de outras
  telas financeiras).
- Criação: formulário com seletor de nível (Tenant exige confirmação extra —
  afeta todas as empresas sem regra própria); ponto só oferece pontos da
  empresa ativa, e nunca o ponto `legacy`.
- No fechamento (sessão e lote), ao estourar o limite, a mensagem mostra o
  nível que gerou o limite aplicado (ex.: "limite do ponto: R$ 50,00"), não
  só o valor — usa `tolerance_applied_cents` do §2; quando o limite é 0 por
  ausência de regra, a mensagem distingue isso de "limite 0 configurado
  deliberadamente" (consistente com a decisão de #276 §2 item 1, zero
  explícito vs. zero por ausência).
- Chaves i18n em pt-BR nesta fatia (es-419 adiado, decisão 1 de
  10/12/2026). Ajuda contextual (P3): novo `screenId` para a tela de
  tolerâncias, cobrindo permissão necessária, vigência inclusiva, zero
  explícito vs. ausente, e recuperação de resposta incerta no `POST`
  (recarregar lista, conferir linha existente); atualizar o guia do Caixa
  existente com a seção de tolerância por nível. Homologar navegação por
  teclado e abertura/fechamento da ajuda contextual com retorno de foco ao
  controle que a abriu (mesmo padrão de #275).

## 4. Caddy / CI-CD

`deploy/staging/Caddyfile` precisa de `cash-tolerances` nos blocos
`@finance_list` (GET), `@finance_create` (POST) e `@finance_patch`
(PATCH .../{id}), no mesmo padrão de `payment-thresholds`. Sem rota de ação
(`@finance_action`) — não há `decision`/`close` para tolerância. **Prova
exigida na fatia Go/CI (parecer P3):** request real a cada combinação
método×caminho (`GET`/`POST`/`PATCH` em `/v1/finance/cash-tolerances` e
`/v1/finance/cash-tolerances/{id}`) tanto permitida quanto recusada
(ex.: `DELETE` no mesmo caminho, `PATCH` em `/cash-tolerances` sem `{id}`),
confirmando o allowlist por método e caminho, não só a existência do
bloco — mesmo padrão de prova já usado para `payment-thresholds`.

## 5. DER

`docs/data/DER.md` ganha `company_id`/`point_id` opcionais na entidade
`CASH_TOLERANCE` (nova — hoje a tabela não aparece no DER, só
`CASH_POINT`/`CASH_SESSION` de #275) e as relações:

```
TENANT ||--o{ CASH_TOLERANCE : configures
COMPANY |o--o{ CASH_TOLERANCE : scopes
CASH_POINT |o--o{ CASH_TOLERANCE : scopes
```

Ver diff aplicado em `docs/data/DER.md` nesta mesma entrega.

## 6. Critérios de aceite (ADR + API + frontend)

- **AC-276-01**: ponto com tolerância própria vigente usa o valor do ponto,
  mesmo com empresa e tenant tendo valores diferentes vigentes ao mesmo
  tempo (precedência, não soma).
- **AC-276-02**: ponto sem linha vigente (nunca teve, ou a que tinha
  expirou) cai para a empresa; empresa sem linha vigente cai para o tenant;
  tenant sem linha vigente → 0.
- **AC-276-03**: duas linhas vigentes e sobrepostas no mesmo nível (dois
  tetos de ponto para o mesmo ponto no mesmo período) → `409
  CASH_TOLERANCE_OVERLAP`; linhas em níveis diferentes para o mesmo ponto
  no mesmo período são aceitas (D2 do ADR).
- **AC-276-04**: `scope='batch'` com `point_id` → `400 VALIDATION_ERROR`;
  lote de empresa única sempre resolve por empresa ou tenant, nunca por
  ponto, mesmo que as sessões do lote venham de pontos diferentes.
- **AC-276-05**: ponto `legacy` (sem empresa) não aceita tolerância de
  ponto (`409 CASH_POINT_COMPANY_REQUIRED`).
- **AC-276-06**: usuário com escopo restrito a uma empresa não consegue
  criar regra de tenant (`403`) nem de empresa fora do escopo (`404`); cria
  normalmente regra de ponto/empresa dentro do escopo concedido para
  `finance:configure_cash_tolerance`; usuário com grant só na empresa B
  consegue configurar/ler tolerância de B mesmo com empresa A ativa na
  sessão (`AllowsEffectiveForCompany`, ADR 0068 D5.2), em `GET`, `POST` e
  `PATCH`; ponto e empresa informados juntos, um visível e outro não (ou um
  autorizado e outro não) → recusado pela referência que falha, sem vazar
  a existência da outra.
- **AC-276-07**: `PATCH` com `expected_version` divergente → `409
  VERSION_CONFLICT`; `valid_to` fora da janela → `400`.
- **AC-276-08**: fechamento de sessão/lote acima do limite aplicado
  continua criando/reaproveitando o `finance.approval` existente
  (comportamento de #162/ADR 0058, sem mudança na criação) — a resposta de
  fechamento (200 e 409) passa a trazer `tolerance_applied_cents` e
  `tolerance_applied_level`; fechamento legado sem esses metadados declara
  `tolerance_applied_level: null`.
- **AC-276-09** (corrigido pela terceira, quarta e quinta re-revisões,
  17/12/2026 — decisão do Líder: só habilita decisão a autoria que o
  banco/serviço possa comprovar; UUID sem procedência verificada é sempre
  indeterminado, nunca habilita): no caminho offline/novo, `performed_by`
  **não** é lido de `cash_session.closed_by` (ADR 0068 D5.1) — a criação do
  pedido offline recusa com `403 CASH_CLOSE_AUTHOR_INDETERMINATE` (presente
  ou ausente), e esta fatia Go **não decide** pedidos offline: o caminho
  fica bloqueado até a proteção de `closed_by`/prova do relay existir.
  **Guarda unificada para todo `kind='cash_close'`** (com ou sem
  `performed_by` preenchido), com **fontes corretas** (quinta revisão): o
  pedido é carregado por `finance.approval` pelo tenant e `approval_id` da
  decisão (a relação `approval_decision` só tem `id, tenant_id, approval_id,
  decision, decided_by, decided_at, note` — não tem `subject_type`,
  `company_id`, `requested_by` nem `performed_by`); a sessão é resolvida pelo
  `subject_type`/`subject_id` do pedido, travada com `FOR UPDATE`; a empresa
  é resolvida pelo ponto da sessão no mesmo tenant (`cash_session` não tem
  `company_id`); e o pedido carregado (empresa, solicitante, `performed_by`)
  é comparado com o vínculo vivo sob o lock:
  - **camada Go antes do INSERT da decisão:** para `cash_close`, na mesma
    transação e **antes** de inserir em `approval_decision` — para
    **aprovação e rejeição** —, a precondição única carrega pedido + sessão
    (`FOR UPDATE`) + empresa do ponto e exige sessão `open`,
    `requires_approval=true`, `approval_id` vivo = pedido em decisão,
    `subject_type='cash_session'`/`subject_id` conferidos e empresa do ponto
    = empresa do pedido; falhando, nenhum INSERT é feito. A trigger do banco
    repete a guarda (com os mesmos `HINT`s) como defesa final, e roda para
    aprovação e rejeição. Depois do INSERT, `applyCashCloseDecision` só
    aplica a transição do caminho online aprovado (rejeição não muta; não há
    mais vinculação legada de sessão `closed`, pois esse estado é bloqueado);
  - **caminho online** (sessão `open`+`requires_approval` vinculada
    exatamente a este pedido, empresa do ponto = empresa do pedido): vale a
    checagem de identidade (`decided_by = requested_by` ou, quando
    preenchido, `= performed_by`) → `403 SELF_APPROVAL_NOT_ALLOWED`; é
    recusa **individual**, `actionable=true`, e um aprovador independente
    decide normalmente — tanto aprovação quanto rejeição;
  - **qualquer outro estado** — sessão fechada por qualquer via (mesmo com
    `performed_by` preenchido ou `closed_by` igual ao decisor), ausente,
    desvinculada, pedido histórico duplicado/substituído (`approval_id` vivo
    diferente ou nulo), `subject_type`/`subject_id` divergente ou empresa do
    ponto divergente — bloqueia **todos** com `403
    CASH_CLOSE_AUTHOR_INDETERMINATE` (`actionable=false`, nenhum aprovador
    resolve sozinho, exige tratamento auditado ou a fatia de
    proteção/relay); `closed_by` igual ao decisor **não** vira
    `SELF_APPROVAL_NOT_ALLOWED` fora do caminho online. **Resposta única na
    decisão:** estado/vínculo/empresa inválidos de pedido visível respondem
    sempre `403 CASH_CLOSE_AUTHOR_INDETERMINATE` (ou `403
    SELF_APPROVAL_NOT_ALLOWED` no online), nunca `409 APPROVAL_NOT_GRANTED`;
    preservados 404 de escopo/visibilidade, `403 COMPANY_NOT_ALLOWED` de
    empresa ativa e `409 APPROVAL_ALREADY_DECIDED`. O `409
    APPROVAL_NOT_GRANTED` fica só na **conclusão do close** (pedido aprovado
    com snapshot divergente ou uso recusado, sem concluir/criar pedido). No
    replay/lista/detalhe de pedido pendente nesse estado, `actionable=false`
    e `blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE` independentemente do
    decisor; a criação/decisão bloqueadas respondem 403; **replay de caixa
    por `POST /v1/finance/approvals`** (`RequestCashCloseApproval`) compara
    só referência/escopo (sessão e `kind`, empresa/escopo), preservando o
    pedido histórico sem recomparar totais atuais — inclusive sessão legada
    com valores atuais diferentes —, e pendente devolve `200` com o motivo
    de autoria;
  - **conclusão do fechamento:** a comparação esperado/contado/diferença é
    sempre contra o snapshot do **pedido aprovado**, nunca um total
    persistido na sessão aberta (ela não persiste total final enquanto
    pendente); divergência devolve `409 APPROVAL_NOT_GRANTED` **sem concluir
    a sessão nem criar novo pedido nessa chamada** — a nova tentativa é
    explícita do chamador (recontagem/novo pedido), nunca "reabre"
    silenciosamente;
  - replay de pedido legado ainda pendente aplica a mesma checagem (não a
    pula), devolvendo `200` com `actionable=false`/`blocked_reason` acima;
  - **rollout:** três fases aditivas com inventário completo do schema da
    fase 2 na fase 1 (`performed_by`, `tolerance_applied_cents`/`level` em
    pedido/sessão/lote, `cash_tolerance.company_id`/`point_id` + constraints/
    trigger/EXCLUDE, seed da permissão) — publicação de regras granulares
    (`CASH_TOLERANCE_GRANULAR_ENABLED=false`) e resolução granular ficam
    desligadas enquanto houver binário antigo (cujo resolvedor ignora
    `company_id`/`point_id`), ativam só após convergência (trigger nova e
    depois flag, sem réplica antiga) e a reversão pré-ativação devolve o
    binário anterior preservando schema/dados; pós-ativação só correção
    forward-only.
  Nenhuma reescrita de auditoria em nenhum dos casos. Distinguir estado
  sincronizado em PostgreSQL (provável nesta fatia) de sincronização real
  pelo relay (fora desta fatia). **Escopo Go explicitamente reduzido por
  esta decisão:** nenhum teste desta fatia prova "terceiro autorizado
  decide pedido offline novo" como caminho feliz — só o bloqueio. Testes
  obrigatórios: reaproveitamento online/lote com aprovador independente
  (aprovação e rejeição passam — não pode travar), autoaprovação online
  (`403 SELF_APPROVAL_NOT_ALLOWED`), pedido substituído/duplicado,
  vínculo divergente, empresa do ponto divergente, rejeição indevida,
  sessão fechada com `performed_by` preenchido, guarda provada também
  chamando a trigger diretamente no banco (HTTP + PostgreSQL), conclusão
  com snapshot divergente devolvendo 409 sem concluir/criar pedido, replay
  pendente `200`/`actionable=false`, isolamento entre CNPJs/tenants, e
  ensaio de coexistência do rollout com duas empresas e limites distintos.
- **AC-276-10**: auditoria grava `created`/`ended` de tolerância na mesma
  transação; falha forçada da auditoria reverte a escrita (POST e PATCH);
  nenhum evento é gravado para operação *no-op*.
- **AC-276-11** (fechado — Analista confirmou a decisão 2; envelope
  unificado pela segunda re-revisão, P2.5): `GET` devolve sempre
  `{items, effective}`; com `scope` informado, `effective` traz
  `amount_cents`/`level` (`point|company|tenant|none`) coerentes com a
  precedência, e `items` continua presente (nunca substituído); sem
  `scope`, `point_id`/`company_id`/`on_date` → `400`; cenários a cobrir:
  200 com nível resolvido e `items` presente, 409 no fechamento com o
  mesmo par de campos (`tolerance_applied_cents`/`tolerance_applied_level`),
  mudança de vigência entre chamadas, rejeição de decisão, nova contagem
  (nova sessão), replay preservando o snapshot anterior, e prévia caindo
  para nível mais amplo que o filtro de `items`.

## 7. Fatias (ordem)

1. **Dados** — migration nova (`company_id`/`point_id` em
   `finance.cash_tolerance`, `EXCLUDE` ampliado, trigger de coerência
   ponto×empresa, seed da permissão `finance:configure_cash_tolerance`).
2. **Go** — `resolveCashToleranceCents` com precedência,
   `CreateCashTolerance`/`ListCashTolerances`/`EndCashTolerance`,
   handlers HTTP, `tolerance_applied_cents` no fechamento, testes
   multi-CNPJ/multi-tenant com `amparius_app` sem `BYPASSRLS`.
3. **Contrato/Caddy** — adendo publicado (este ajuste já feito), allowlist
   atualizada.
4. **Frontend** — tela de manutenção, mensagens de fechamento com nível
   aplicado, ajuda contextual.
5. **Documentação/guia** — atualizar guia do Caixa.
6. **Homologação** — Testador, dois CNPJs, cenários de precedência e
   segregação.

## 8. Pendências — fechadas pelo parecer do Analista (17/12/2026)

As 4 pendências anteriores foram decididas (ver ADR 0068, seção "Pendências
fechadas"): (1) trigger de coerência ponto×empresa + validação Go; (2) GET
devolve o envelope `{items, effective}`, com `effective.amount_cents`/
`effective.level` — **corrigido nesta revisão: os nomes antigos da
prévia (`effective_amount_cents`/`effective_level` soltos no corpo) são
da versão pré-envelope e não valem mais**, ver §2 acima e AC-276-11; (3)
sem `Idempotency-Key` própria; (4) permissão
`finance:configure_cash_tolerance` com seed em migração separada. Nenhuma
pendência de desenho em aberto.

Pendências remanescentes, todas de **implementação** (fora do escopo
documental desta tarefa, autorização futura):

- Migration (coluna `performed_by` em `finance.approval`, colunas
  `company_id`/`point_id` em `cash_tolerance`, `EXCLUDE`, triggers,
  FKs/CHECKs, seed de permissão, proteção de imutabilidade de
  `cash_session.closed_by` — ADR 0068 D5.1, revisão 17/12/2026).
- Mudança de assinatura de `resolveCashToleranceCents`; **o caminho
  offline de `RequestCashCloseApproval` não lê mais `closed_by`** como
  fonte de `performed_by` nesta fatia (decisão do Líder, 17/12/2026) —
  fica bloqueado por `403 CASH_CLOSE_AUTHOR_INDETERMINATE` até a proteção
  acima existir.
- Rotas HTTP, allowlist do Caddy, tela de frontend, guia/ajuda contextual.
- Prova end-to-end do relay para a aplicação offline da política (D4.2 do
  ADR) — hoje `relay/src/queue.rs` não carrega esse estado; é um trabalho
  de relay próprio, a declarar como limitação até ser feito.
