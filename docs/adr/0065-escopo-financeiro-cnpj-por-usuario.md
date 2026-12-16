# ADR 0065 — Escopo financeiro de CNPJ por usuário (#259, FIN-UI-01)

**Status:** aceito (10/12/2026)

## Contexto

A decisão 4 de `docs/design/financeiro-decisoes-2026-12-10.md` pede que o
gestor, no cadastro de usuário, escolha entre acesso financeiro global ao
tenant ou uma lista explícita de CNPJs (ex.: empresas B e C, sem conceder A),
sem que isso dependa da sessão (que enxerga uma empresa por vez) nem do RBAC
por grupo (ADR 0056), onde um vínculo `identity.user_group` só carrega **um**
`company_id` por grupo.

Duas estruturas já existentes pareciam, à primeira vista, servir para isto,
mas nenhuma cobre o requisito sem efeito colateral:

- `identity.user_company` (migration 0032): governa quais empresas o usuário
  pode **escolher no login/bootstrap** (ADR 0048 §5). É escrita como efeito
  colateral de `identity.assign_user_group`/`identity.create_invite`
  (migrations 0041/0053/0065-login) — um `company_id` por vínculo de grupo.
  Reaproveitá-la para escopo financeiro faria uma mudança de escopo
  apagar/embaralhar vínculos de login de um usuário com múltiplos grupos, e
  misturaria duas perguntas diferentes ("em que empresa esse usuário pode
  entrar" vs. "quais CNPJs ele vê no Financeiro").
- O grupo RBAC "Todo o tenant" (permissão com `recordScope = all`, ADR 0056):
  é uma concessão de **ação** (ex. `finance:write` em qualquer registro do
  módulo), não uma lista de CNPJs. A decisão 4 exige explicitamente que esse
  grupo **não eleve** o escopo financeiro — as duas dimensões precisam poder
  variar independentemente (um usuário pode ter `finance:write` em todo
  registro e, ainda assim, só ver os CNPJs B e C).

## Decisão

1. **Dimensão nova e independente.** `identity.app_user.finance_scope`
   (`'global'` ou `'restricted'`, `CHECK`) mais a tabela
   `identity.user_finance_company (tenant_id, user_id, company_id,
   assigned_by, assigned_at)`, com RLS (mesma política de isolamento por
   tenant de `identity.user_company`) e `GRANT SELECT` apenas para
   `amparius_app` — toda escrita passa pela função `SECURITY DEFINER`
   `identity.set_user_finance_scope` (tenant guard de
   `identity.require_context_tenant`, mesmo padrão de `identity.create_invite`/
   `identity.assign_user_group`).
2. **Default `global`.** Antes desta fatia não existia escopo de CNPJ algum:
   todo usuário via o que a empresa ativa da sessão permitisse. Defaultar
   `restricted` deixaria todo usuário existente (inclusive owner/admin) sem
   nenhuma empresa financeira visível e sem conseguir conceder nada a ninguém,
   porque a regra de subconjunto (item 4) exige que o próprio administrador já
   tenha alcance. `global` preserva o comportamento atual; restringir a CNPJs
   específicos é opt-in, decidido pelo gestor por usuário.
3. **Fail-closed em `restricted` sem lista.** `finance_scope = 'restricted'`
   e nenhuma linha em `user_finance_company` não vê nenhuma empresa no
   Financeiro — a lista é o critério, nunca a ausência dela é tratada como
   "ainda não configurado = vê tudo".
4. **Regra de subconjunto (mesma do ADR 0056 §2, rework #146), aplicada à
   visibilidade de CNPJ em vez de à permissão de módulo/ação:** quem não é
   `global` só concede `restricted` com empresas que ele próprio alcança
   (`ErrFinanceScopeEscalation`, 403 `FINANCE_SCOPE_ESCALATION`); só quem é
   `global` concede `global` a outro usuário. Correção do parecer do Analista
   sobre `fcb2a0b` (P2): essa verificação roda sobre o escopo **atual** do
   alvo antes mesmo de considerar o que foi pedido — um administrador
   restrito não pode reduzir, remover nem substituir o escopo de um alvo que
   já é mais amplo que o seu próprio (inclusive um alvo recém-criado, que
   nasce `global` por padrão), mesmo que o novo valor pedido caiba dentro do
   alcance do administrador. CNPJ fora do tenant falha com o mesmo
   `ErrCompanyNotAllowed` do login e da atribuição de grupo (403
   `COMPANY_NOT_ALLOWED`), validado no Go (`ensureCompanyInTenant`) e, em
   defesa de profundidade, de novo dentro da função SQL.
5. **Independência de RBAC confirmada por teste de integração.** Um usuário
   com grupo "Todo o tenant" (`finance:write`, `recordScope = all`) nasce com
   `finance_scope = 'global'` (o default de todo usuário novo, não derivado do
   grupo) e pode, em seguida, ser restringido a CNPJs específicos sem que o
   RBAC do grupo seja alterado ou bloqueie a restrição — as duas dimensões
   variam livremente uma da outra (`TestRBAC01EFinanceScope`, subteste
   "grupo 'Todo o tenant' não eleva escopo financeiro").
6. **Sessão expõe o escopo, sem mudar a seleção de empresa.** Login, refresh e
   bootstrap/recovery (`LoginService.issueSession`/`Refresh`) passam a
   resolver `FinanceCompanyIDs` via `financeAccessibleCompanies`: `global`
   devolve **todas** as empresas do tenant (`identity.ListTenantCompanyIDs`,
   sobre `identity.company`), não apenas as que o usuário alcança no login
   (`identity.user_company`) — correção do parecer do Analista sobre
   `fcb2a0b`, que apontou que a decisão 4 define `global` como "todo o
   tenant", e a primeira versão confundia as duas dimensões já separadas pelo
   item 1 desta ADR; `restricted` devolve exatamente
   `identity.user_finance_company`, mesmo que esse conjunto não coincida com
   as empresas de login (decoupling intencional do item 1). O contrato HTTP
   (`sessionResponse`) ganha `user.financeCompanyIds` (lista explícita, nunca
   `null`), ao lado do já existente `user.companyId` (empresa ativa da sessão)
   — **sem alterar** `companyId`, `CompanySelectionRequiredError` ou qualquer
   lógica de troca/restrição de empresa (#260-A2) já existentes. **A lista é
   informativa para a UI:** o servidor do Financeiro revalida o escopo a cada
   requisição (#261, item 10), então uma sessão velha não amplia acesso.
   Decisão do Líder Amparius (10/12/2026): esse mínimo de exposição pertence ao
   critério de aceite da própria #259 ("ativar o usuário e conferir as empresas
   acessíveis na sessão"), não à #261.
7. **Idempotência igual às demais mutações administrativas.** `PUT
   /v1/identity/users/{userId}/finance-scope` grava o fingerprint do corpo em
   `identity.group_mutation_idempotency` (mesma tabela/padrão de
   `CreateAccessGroupIdempotent`/`CreateAccessUserIdempotent`, rework #146):
   replay com o mesmo corpo devolve o mesmo resultado sem repetir a escrita;
   replay da mesma `Idempotency-Key` com corpo diferente falha com 409
   `IDEMPOTENCY_CONFLICT`, em vez de aplicar o novo corpo em silêncio.
8. **Fora desta fatia, por desenho.** O enforcement do escopo financeiro nas
   consultas/telas do Financeiro (RLS ou filtro explícito por CNPJ em cada
   query) é a #261, que depende desta. Esta ADR não cria nenhuma permissão ou
   política nova nos módulos de Financeiro — só persiste e expõe o dado.
9. **POST atômico de criação (`POST /v1/identity/users`) e `financeScope`
   omitido (correção pós-reteste r4, política decidida pelo Líder Amparius,
   10/12/2026).** `CreateAccessUserIdempotent` grava `financeScope`/
   `financeCompanyIds` na MESMA transação de `identity.create_invite`, fechando
   a janela em que o usuário nasceria `global` (default do item 2) e ficaria
   assim até um `PUT .../finance-scope` separado; a regra de subconjunto do
   item 4 se aplica ao pedido comparado contra o alcance do próprio ator
   (o alvo ainda não existe, não há "escopo atual do alvo" a proteger).
   Quando o chamador **omite** `financeScope` (compatibilidade com código
   anterior a esta fatia), o default do item 2 só se aplica quando o próprio
   ator é `global`: um gestor **restrito** que cria sem informar o campo não
   produz mais um usuário `global` por omissão — fail-closed, nasce
   `restricted` com lista vazia, a mesma política do item 3. Isto fecha uma
   escalada de privilégio (o gestor restrito não podia pedir `global`
   explícito, mas conseguia obtê-lo só omitindo o campo). `GET
   /v1/identity/finance-scope/selectable-companies` devolve as empresas que o
   próprio ator pode atribuir (`global` → todo o tenant não excluído;
   `restricted` → só a própria lista, `deleted_at IS NULL` em ambos os casos),
   alimentando o seletor de CNPJs na tela de criação/edição.

10. **Aplicação por requisição no Financeiro (#261, FIN-UI-02).** O módulo
    Financeiro resolve `finance_scope`/`user_finance_company` a cada
    requisição, sem cache e sem confiar em `financeCompanyIds` da sessão, por
    um contrato público de identity (o módulo não lê tabelas de identity).
    A presença do escopo resolvido é explícita: `global` só vale com a marca
    `Global=true`; `restricted` vale exatamente pela lista, e lista nula ou
    vazia vale por nenhum CNPJ. Ausência de escopo no contexto (montagem
    incompleta ou chamador direto) nega leitura e escrita com `503
    FINANCE_SCOPE_UNAVAILABLE`, nunca libera; o wiring de produção sempre
    resolve via middleware em todas as rotas financeiras, nas duas montagens
    de `cmd/api`. Sessão apontando para empresa fora do escopo, ou empresa
    explicitamente pedida (ex.: corpo de `POST /payment-thresholds`) fora do
    escopo, é negada com `403 FINANCE_SCOPE_DENIED`. **Correção (reteste
    `8a570be`, parecer P2):** alvo opaco referenciado por ID — título,
    parcela ou aprovação, incluindo a parcela resolvida em `POST /payments`
    (`GetInstallmentDirection`) e a aprovação referenciada no fechamento de
    caixa — responde como inexistente (`404 FINANCE_REFERENCE_NOT_FOUND`)
    quando existe fora do escopo, nunca `403`: o 403 fica reservado à
    empresa ativa/pedida da própria sessão, nunca a uma referência cruzada
    opaca (`requireTitleScope`/`requireInstallmentScope`/
    `requireApprovalScope`, todos via `requireFinanceVisibility`); consultas
    sem alvo filtram o resultado. O pedido de aprovação de
    baixa resolve parcela → título → empresa antes do replay e do INSERT,
    exige coerência com a empresa declarada e mantém a regra de legado
    (título sem CNPJ só no escopo global). Na decisão de aprovação, a ordem é
    **visibilidade pelo escopo financeiro e depois empresa ativa**: o lookup de
    `kind` roda antes do middleware e usa o escopo efetivo resolvido para a
    requisição. Pedido invisível ao escopo — inclusive `restricted` vazio —
    responde exatamente como inexistente (`404 FINANCE_REFERENCE_NOT_FOUND`,
    mesmo corpo), sem revelar existência nem `kind`; pedido visível pelo escopo
    mas de empresa diferente da ativa mantém `403 COMPANY_NOT_ALLOWED`, já
    previsto no contrato. A permissão dinâmica por `kind` e a segregação de
    funções são preservadas.
    **Cobertura efetiva desta fatia:** títulos (lista/detalhe/parcelas/baixas/
    reclassificação), aprovações (lista/pedido/decisão), projeção de caixa,
    tetos de aprovação e, na #261-A2, o Caixa completo: as 19 rotas de sessão,
    movimento, ponto e lote, os caminhos de Caixa em `POST /approvals`, a
    decisão `cash_close`/`cash_batch` e o `POST /payments` por sessão/conta
    bancária. A A2 resolve a empresa do recurso no banco (sessão → ponto;
    movimento → sessão; lote → empresa do lote + sessões/itens/destino;
    pagamento → sessão e `bank_account.company_id`), valida antes de qualquer
    efeito e no replay, e mantém ponto legado sem CNPJ visível/operável só no
    escopo global. A migration `0074` deixa a RLS de ponto/lote apenas por
    tenant (a visibilidade por empresa é filtrada no código, como em títulos);
    sessões/movimentos já eram só por tenant. As rotas dev `/_dev/finance` não
    são montadas na entrada de produção e não fazem parte da cobertura. Título
    legado sem CNPJ continua visível apenas no escopo global. A #261 só fecha
    com o smoke em hml após o aceite desta fatia.

## Alternativas consideradas

- **Reaproveitar `identity.user_company` para o escopo financeiro.**
  Rejeitada: conflitaria com o papel já estabelecido dessa tabela (seleção de
  empresa no login, ADR 0048 §5) e quebraria usuários multi-grupo cujo
  `user_company` já reflete vínculos de RBAC não relacionados a Financeiro.
- **Derivar o escopo financeiro do `recordScope` do RBAC** (ex.: `all` em
  `finance:*` implica `global`). Rejeitada: viola explicitamente a decisão 4
  ("grupo 'Todo o tenant' não eleva escopo financeiro") e acopla duas
  dimensões que o produto quer poder variar de forma independente.
- **Guardar a lista de CNPJs só como JSON em `app_user`**, sem tabela e sem
  RLS própria. Rejeitada: perde isolamento por tenant garantido por política
  de RLS dedicada, auditoria de `assigned_by`/`assigned_at` por linha, e o
  padrão de FK/índice já usado por `user_company`.

## Consequências

- Nova superfície de dados sob RLS e sob o mesmo tenant guard das demais
  mutações `SECURITY DEFINER`; não introduz nenhum novo papel de banco.
- `SessionResult`/contrato HTTP de login ganham um campo aditivo
  (`financeCompanyIds`); clientes que ainda não o leem continuam funcionando
  sem mudança de comportamento.
- A #261 herda `finance_scope`/`user_finance_company` como a fonte de verdade
  já pronta; não precisa (e não deve) reinventar outra estrutura.
- Risco aceito e registrado: nenhuma migração de dados histórica é necessária
  porque o default `global` preserva o comportamento vigente para todo
  usuário já existente.
- Defesa em profundidade: o middleware resolve e nega a sessão fora do escopo,
  e o repositório repete a política. Sem escopo resolvido ele falha fechado
  (`FINANCE_SCOPE_UNAVAILABLE`), então esquecer o middleware não libera dado.
- A #261 cobre títulos, aprovações, projeção, tetos e, com a #261-A2, todo o
  Caixa e os caminhos de Caixa em aprovações/pagamentos. A RLS de
  ponto/lote passou a ser só por tenant (0074) e a visibilidade por empresa é
  aplicada no código com o escopo resolvido. Publicação em hml e fechamento da
  #261 dependem do smoke após esta fatia.
- Limite do teste versionado: a equivalência 404 de `TestApprovalDecisionScopeHTTP`
  usa gate de permissões simulado; a prova com RBAC persistido e login real é
  do reteste do Analista, não da suíte.

## P1-2 — política para pagamentos nos agregados de Caixa (reteste `07783d5`)

- Decisão: os agregados de Caixa (`cashTotalsSQL` em `cash_session.go`,
  `loadSessionCashAmounts` em `cash_batch.go`) continuam somando
  `finance.payment` por `session_id`. Isso é correto por construção: a
  sessão resolve uma única empresa via `cash_point.company_id`
  (`cashSessionCompanyID`), então o agregado de uma sessão é sempre
  mono-empresa do ponto de vista da sessão — reflete o dinheiro que entrou
  fisicamente naquele caixa, não a empresa do título liquidado.
- O risco real não é o agregado somar empresas misturadas (não soma), é um
  pagamento referenciar sessão/conta de uma empresa diferente da do
  título/parcela que ele liquida — produzindo uma baixa cujo caixa é da
  empresa X mas cujo título é da empresa Y. Isso é a falha de coerência que
  os fixes P1-1 desta rodada e os de #261 (`869aead`/`1eecea9`) passam a
  impedir na escrita e no replay (`requirePaymentReferencesScope`).
- Dados anteriores a essas correções podem já ter esse desalinhamento.
  Tratamento: não alterar silenciosamente o histórico. Entregue um script de
  inventário somente leitura, `scripts/finance/inventory_cash_payment_incoherence.sql`,
  que lista pagamentos cujo `session_id` ou `bank_account_id` resolvido para
  uma empresa diverge da empresa do título da parcela liquidada. Qualquer
  remediação desses registros é uma decisão de produto/operação separada,
  não parte deste fix.
- Os agregados devem continuar a incluir esses pagamentos históricos sem
  rejeitá-los (sessão/caixa é verdade física) e sem alterá-los — comportamento
  provado por `TestCashAggregatesHistoricalCrossCompanyPostgres`
  (`cash_scope_integration_test.go`), que cobre um pagamento coerente e um
  pagamento histórico cruzado na conciliação de sessão, em escopo global.
- **Decisão do Líder (relayed 11/12/2026, reteste `cc0c0e2`, NEEDS INPUT
  fechado):** o Caixa não esconde valor que passou fisicamente pela sessão,
  mesmo para quem está restrito à empresa da sessão. O usuário restrito vê o
  agregado em centavos (conciliação e totais de lote) incluindo pagamentos
  historicamente vinculados a outro CNPJ, mas nunca o detalhe da outra
  empresa — título, parcela, conta ou identificador do pagamento cruzado.
  Isso já era garantido pela forma das estruturas expostas
  (`CashReconciliation.PaymentByMethod`, `CashBatchMethod`), que só trazem
  somas por método, nunca a lista de pagamentos. **Correção (reteste
  `8a570be`, parecer P2 — o sinalizador deixou de ser follow-up e foi
  implementado nesta fatia):** `CashReconciliation` e `CashBatch` agora
  expõem `CrossCompanyHistoricalCount` (`cross_company_historical_count` no
  JSON), uma contagem — nunca ID de pagamento, título, parcela ou conta — de
  pagamentos daquela sessão/lote cujo título resolve para empresa diferente
  da própria sessão/lote (`crossCompanyHistoricalPaymentCount`,
  `cash_session.go`/`cash_batch.go`). Novos pagamentos cruzados continuam
  proibidos na escrita e no replay (`requirePaymentReferencesScope`,
  #261/#261-A2). Prova em escopo restrito — presença (contagem > 0) e
  ausência (contagem 0 quando não há histórico cruzado), tanto na
  conciliação quanto no detalhe e na listagem HTTP do lote:
  `TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres` e
  `TestCashAggregatesRestrictedScopeNoCrossCompanyHistoryPostgres`
  (`cash_scope_integration_test.go`).

## P2-3 — ordem de implantação e reversão da 0074 (reteste `07783d5`)

- Risco: a 0074 troca a RLS de `cash_point`/`cash_batch`/`cash_batch_item`/
  `cash_batch_method` de "tenant+empresa ativa" para "só tenant", porque a
  partir desta fatia a barreira por empresa passa a ser aplicada no código
  (`requireFinanceVisibility`/`cash_scope.go`), não mais só no banco. Um
  binário anterior a esta fatia (sem esse código) rodando sobre o esquema já
  migrado para a 0074 perde a barreira de empresa em `ListCashPoints` e
  `ListCashBatches`, porque ele confia na política antiga e ela não existe
  mais.
- Procedimento de implantação (obrigatório, nesta ordem): 1) implantar o
  binário da aplicação com este fix (código de escopo em `cash_scope.go`)
  antes de, ou no mesmo lançamento que, a migração 0074 subir — nunca depois.
  2) Confirmar que nenhuma instância antiga continua recebendo tráfego
  (readiness/health do deploy, sem instância antiga residual) antes de
  liberar tráfego de produção sobre o esquema novo. 3) Só então considerar a
  migração "aplicada" para efeitos de tráfego real.
- Procedimento de rollback (esquema + aplicação, testado nesta rodada):
  reverter primeiro o binário da aplicação para a versão anterior a esta
  fatia enquanto o esquema ainda está na 0074 só é seguro se nenhuma
  instância antiga atender tráfego de Caixa nesse intervalo (mesma lacuna do
  parágrafo acima, agora em sentido inverso) — por isso o rollback de
  aplicação e o de esquema são uma unidade: `goose -dir migrations down`
  (volta a RLS por tenant+empresa ativa) só deve rodar depois que o binário
  novo parar de atender tráfego, e o binário antigo só deve voltar a atender
  tráfego depois que o `down` terminar. Rehearsal local nesta rodada:
  `goose -dir migrations down` seguido de `goose -dir migrations up` a partir
  da versão 74, ambos `OK` (sem erro), confirmando que a transição de esquema
  em si é reversível. A prova de que nenhuma instância antiga atende tráfego
  durante a troca é operacional (orquestração de deploy), fora do alcance
  deste repositório, e continua não comprovada por este fix — fica como
  verificação de implantação, não de código.

## Complemento da sessão (#272)

Login, refresh, bootstrap e recuperação passam a expor `user.financeScope`
junto de `user.financeCompanyIds`. O campo usa o escopo persistido do próprio
usuário e permite à UI identificar ações globais sem permissão administrativa
de leitura de usuários. A autorização financeira continua revalidando escopo
e permissões por requisição. O contrato da sessão descreve o fallback
restritivo. [Contrato HTTP](../contracts/auth-login-v1.md)
