# ADR 0068 — Tolerância de caixa por ponto, empresa ou tenant

Data: 17/12/2026
Status: revisado após a segunda re-revisão do Analista
(`docs/qa/financeiro-276-desenho-rerevisao2-2026-12-17.md`) — P1 (autoria
legada por estado da sessão), P2.2 (matriz de reuso sessão/lote e
persistência incondicional de tolerância aplicada), P2.3 (mecanismo de
"ausência da ação" e exceção completa do `GET`), P2.5 (envelope único de
listagem/prévia e forma de `POST`/`PATCH`) e P3 (tabela do relay e esta
linha de status) fechados neste documento; Go condicionado a nova
re-revisão confirmando estas correções.

## Contexto

O ADR 0058 §6.1 (D6) define `finance.cash_tolerance` como um limite de
diferença de caixa **por tenant** (migration 0062), com um valor para
`scope='session'` (fechamento de sessão) e outro para `scope='batch'`
(fechamento de lote), cada um com vigência própria e sem sobreposição
(`EXCLUDE` por `(tenant_id, scope)`). Sem linha vigente, a tolerância é 0
(falha fechada).

Issue #276 (FIN-UI-17), decisão de Ronaldo repassada em 10/12/2026
(`docs/design/financeiro-decisoes-2026-12-10.md`, decisão 5): a tolerância
deve ser configurável também por **empresa (CNPJ)** e por **ponto de caixa**,
não só por tenant. Dentro do limite aplicável, o fechamento conclui
diretamente; acima, segue para aprovação por quem tem permissão de aprovar
caixa; quem fechou não pode aprovar a própria operação (já garantido no banco
por `approval_decision_reject_self`, migration 0060).

Mudança de modelo de dados e de regra de resolução — exige ADR (regra do
projeto).

## Decisão

**D1 — granularidade e precedência: ponto → empresa → tenant.**
`finance.cash_tolerance` ganha duas colunas novas, `company_id uuid NULL` e
`point_id uuid NULL`. Uma linha é exatamente um dos três níveis:

- **ponto**: `point_id` preenchido; `company_id` preenchido com a empresa do
  próprio ponto (redundante por design, só para permitir o `EXCLUDE`/índice
  sem `JOIN` — **não** para a RLS: RLS em `finance.cash_tolerance` filtra
  só por `tenant_id`, nunca por `app.company_id`; ver D4.3, correção da
  re-revisão de 17/12: a versão anterior deste texto dizia erradamente que
  a redundância servia à RLS); só é permitido para `scope='session'` — o
  fechamento de **lote** nunca tem um único ponto
  (um lote reúne sessões de vários pontos da mesma empresa, ADR 0058 §6.2),
  então `point_id` é sempre `NULL` quando `scope='batch'`.
- **empresa**: `company_id` preenchido, `point_id` nulo. Vale para
  `scope='session'` e `scope='batch'`.
- **tenant**: `company_id` e `point_id` nulos (comportamento atual,
  preservado sem migração de dados).

A resolução no fechamento busca, para o `scope` e a data civil
(`America/Sao_Paulo`) do fechamento, a linha vigente mais específica
disponível **nessa ordem**, sem somar ou misturar valores de níveis
diferentes:

1. linha com `point_id = <ponto da sessão>` (só `scope='session'`);
2. senão, linha com `point_id IS NULL AND company_id = <empresa do ponto/lote>`;
3. senão, linha com `company_id IS NULL AND point_id IS NULL` (tenant);
4. senão, **0** (falha fechada — regra inalterada do §6.1).

Não há *fallback* parcial dentro do mesmo nível: se existe uma linha de ponto
mas ela não está vigente na data (por exemplo, `valid_to` passado e nenhuma
substituta cadastrada), a resolução desce para o próximo nível como se a
linha de ponto não existisse — nunca trata "ponto sem vigência atual" como
"tolerância zero no nível do ponto"; o nível simplesmente não compete nessa
data.

**D2 — não sobreposição por nível, não entre níveis.** O `EXCLUDE` de
vigência continua por igualdade de escopo, mas agora inclui as duas colunas
novas via `COALESCE` (mesmo padrão de `payment_threshold_no_overlap`,
migration 0060):

```
EXCLUDE USING gist (
    tenant_id WITH =,
    scope WITH =,
    COALESCE(company_id, '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
    COALESCE(point_id,   '00000000-0000-0000-0000-000000000000'::uuid) WITH =,
    daterange(valid_from, COALESCE(valid_to, 'infinity'::date), '[]') WITH &&
)
```

Isso impede duas linhas vigentes e sobrepostas **no mesmo nível** (dois
tetos de ponto para o mesmo ponto no mesmo período), mas permite
legitimamente um ponto, sua empresa e o tenant terem, ao mesmo tempo, linhas
vigentes com valores diferentes — é exatamente o que a precedência resolve
em tempo de fechamento, não em tempo de cadastro.

**D3 — coerência ponto × empresa.** `point_id`, quando preenchido, deve
pertencer à `company_id` da mesma linha. Um `CHECK` sozinho não alcança (exige
consulta a `finance.cash_point`); a trilha segue o padrão já usado pelo
módulo (trigger `BEFORE INSERT OR UPDATE` que confere
`finance.cash_point.company_id = NEW.company_id` quando `NEW.point_id IS NOT
NULL`, e rejeita ponto `legacy` — `cash_point.company_id IS NULL` nunca pode
ser alvo de tolerância por ponto, análogo ao bloqueio de escrita do ponto
`legacy` em #275). Além disso, `scope='batch' AND point_id IS NOT NULL` é
rejeitado por `CHECK`.

**D4 — leitura no fechamento de sessão e de lote.**
`resolveCashToleranceCents` (hoje só `tenant_id, scope, onDate`,
`internal/modules/finance/cash_point.go:214`) ganha os parâmetros opcionais
`companyID` e `pointID` e aplica a ordem do D1 numa única consulta com
`ORDER BY` de prioridade (ponto=0, empresa=1, tenant=2) e `valid_from DESC,
id DESC` como desempate dentro do mesmo nível — sem alterar a assinatura
pública que já existe para outros chamadores que não têm ponto (ex.: lote
sempre passa `pointID = uuid.Nil`).

`CloseCashSession` (`cash_session.go:555`) já conhece `pointID` no escopo em
que chama essa função — passa a resolver `companyID` do próprio ponto (que
já busca logo depois, em `cash_session.go:561-563`, para o `ErrCashPointCompanyRequired`;
essa consulta sobe para antes da chamada de tolerância) e `pointID = id` do
ponto. `CloseCashBatch` (`cash_batch.go:1099`) passa a `companyID` do lote
(`company_id` da própria linha de `cash_batch`, já lido em `cash_batch.go:1007`)
e `pointID = uuid.Nil` sempre (D1, nível de ponto não existe para lote).

A comparação `|difference| > tolerância` continua dentro da mesma transação
que já segura a linha da sessão/lote (`FOR NO KEY UPDATE`/`FOR UPDATE`
existentes) — nenhuma mudança de concorrência introduzida por este ADR.

**D5 — permissão de configuração: nova, segregada de aprovar.**
Nova permissão `finance:configure_cash_tolerance`, com `record_scope`
(`all` ou por empresa, mesmo modelo RBAC de `finance:configure_approval_threshold`,
ADR 0056). Decisão: **não** reaproveitar `finance:configure_approval_threshold`
— são regras de negócio diferentes (teto de baixa a pagar vs. tolerância de
caixa) cadastradas por times que podem ser distintos, e misturar permissões
dificultaria revogar uma sem a outra. Também **não** é a mesma permissão de
`finance:approve_cash`/`finance:approve_cash_batch` — quem aprova fechamento
acima do limite não precisa poder mudar o limite, e vice-versa (princípio de
menor privilégio, mesmo espírito do D6 de #276/decisão 5: quem fecha não
aprova).

Escopo de escrita: usuário com `record_scope=all` configura tenant, qualquer
empresa e qualquer ponto. Usuário com grant por empresa(s) específica(s)
configura apenas `company_id`/`point_id` dentro das empresas concedidas;
tentar configurar o nível **tenant** (`company_id IS NULL`) exige
`record_scope=all` — devolve `403 PERMISSION_DENIED` sem `all`. Leitura
(`GET`) seguinte ao escopo financeiro do usuário (ADR 0065), não ao escopo de
configuração — um usuário pode **ver** a regra que não pode editar.

**D6 — sem migração de dados.** As linhas hoje existentes (tenant-wide) ficam
com `company_id`/`point_id` `NULL`, continuam vigentes como estão e
continuam sendo o nível 3 da precedência. Nenhum backfill, nenhuma
substituição de linha, forward-only.

**D5.1 — correção, revisada após re-revisão (17/12/2026): segregação
offline, origem de `performed_by` por jornada, e pedidos legados.**

A trigger `approval_decision_reject_self` (migration 0060) só recusa
`decided_by = requested_by`. Nos três caminhos, `requested_by` é:

- **sessão online**: `closure.UserID` (quem está fechando), gravado dentro
  da mesma transação de `CloseCashSession` (`cash_session.go:555` em
  diante) — a sessão **ainda está `open`** no instante em que o pedido é
  criado (ela só fecha se a decisão aprovar depois), então não existe
  `closed_by` para ler ainda; o único valor correto de autoria aqui é o
  próprio `closure.UserID` que está executando o fechamento;
- **lote**: `userID` que chama `CloseCashBatch` (`cash_batch.go:1118`,
  parâmetro `$8`) — quem **solicitou** a tentativa de fechamento do lote;
  `cash_batch.closed_by`, ao contrário, só é gravado na **decisão**
  aprovada (`applyCashBatchDecision`, `cash_batch.go:1403`:
  `closed_by = COALESCE(closed_by, decided_by)`) e pode terminar sendo o
  **aprovador**, nunca quem pediu — usar `closed_by` aqui seria errado
  (correção do texto anterior, que atribuía `cash_session.closed_by`
  genericamente a toda jornada, inclusive esta);
- **sessão offline sincronizada**: a sessão chega do relay já `closed`,
  com `cash_session.closed_by` preenchido por quem fechou fisicamente no
  dispositivo. O financeiro cria o pedido **depois** do sync via
  `POST /v1/finance/approvals` (`RequestCashCloseApproval`,
  `approval_repository.go`), que hoje grava `requested_by =
  principal.UserID` (quem chamou o endpoint) e nunca lê `closed_by`. É
  **só aqui** que existe a lacuna: quem fechou fisicamente pode ser depois
  quem decide, sem violar a trigger, porque ela nunca viu a identidade de
  quem fechou.

Correção adotada — `performed_by` **não** é "sempre `closed_by`"; a origem
depende da jornada:

- Nova coluna `finance.approval.performed_by uuid NULL`.
- **Sessão online**: `performed_by = requested_by = closure.UserID` —
  gravado explicitamente (redundante com `requested_by`, mas necessário
  para a trigger única abaixo tratar os três casos de forma uniforme).
- **Lote**: `performed_by = requested_by = userID` (quem solicitou a
  tentativa) — nunca `closed_by`.
- **Sessão offline sincronizada — revisado 17/12/2026 (decisão do
  Líder):** `closed_by` **nunca** é lido como fonte de `performed_by`
  nesta fatia — presente ou ausente, a coluna não tem procedência
  verificada (sem a proteção de imutabilidade descrita abaixo, qualquer
  `UPDATE` pode tê-la reescrito). Os dois casos recusam a criação do
  pedido com `403 CASH_CLOSE_AUTHOR_INDETERMINATE` — o código anterior,
  `409 CASH_CLOSE_PERFORMER_UNKNOWN`, fica **retirado**: cobria só o caso
  ausente e deixava passar o caso presente sem procedência, que é a mesma
  lacuna que a terceira re-revisão apontou na decisão (abaixo). Efeito:
  nesta fatia, a criação de pedido offline fica bloqueada até a proteção
  de `closed_by`/prova do relay existir; o Go de #276 fica limitado a
  criar/decidir pedidos de sessão online e lote, onde `performed_by =
  requested_by` já é comprovado.
- `reject_self_approval()` passa a recusar `decided_by = requested_by`
  **ou** `decided_by = performed_by` (quando preenchido) — cobre os três
  casos; no caminho online e no lote a segunda checagem é redundante com a
  primeira (mesmo valor), sem mudar comportamento.
- No Go, tanto a rejeição por `requested_by` quanto por `performed_by`
  (na guarda pré-INSERT do caminho online e no erro do banco ao inserir
  `approval_decision`, que a trigger emite como defesa final) são
  convertidas, uniformemente, em `403 SELF_APPROVAL_NOT_ALLOWED` — o
  chamador HTTP não distingue qual das duas checagens disparou.

**Pedidos pendentes legados (sem `performed_by`) — corrigido após segunda
re-revisão (17/12/2026).** A versão anterior deste texto consultava
`cash_session.closed_by` para **todo** `cash_close` legado sem
`performed_by`, sem distinguir jornada — isso é incorreto por dois
motivos apontados pela segunda re-revisão:

1. **Quebra a jornada online legítima.** Na sessão online, enquanto o
   pedido está pendente de decisão a sessão permanece `status='open'`
   (`cash_session.go:555` em diante) — ela só recebe `closed_by` no
   fechamento **definitivo**, que só acontece **depois** da decisão
   aprovada (`cash_session.go:704`, `closeCashSessionRow`). Ou seja, no
   momento em que a trigger dispara (decisão), `closed_by` ainda é `NULL`
   para esse caminho — consultá-lo incondicionalmente bloquearia a
   decisão de um aprovador legítimo e independente só porque a sessão
   ainda não fechou.
2. **`closed_by` não prova autoria por si só.** Mesmo no caminho
   verdadeiramente offline, a coluna é um UUID gravado por quem concluiu
   o fechamento no dispositivo, sem vínculo verificado com o usuário
   interno do tenant (o contrato do relay — `relay-sync-v1.md` —
   reconhece essa ausência de verificação) e sem imutabilidade: a
   migration 0040 concede `UPDATE` normal sobre `closed_by` ao papel da
   aplicação (mesma linha que concede `UPDATE` em `status`/`counted_amount`
   etc.), então nada impede hoje que a coluna seja reescrita depois de
   setada. Tratá-la como prova suficiente de autoria, sem mais nada, é
   otimista demais para bloquear ou liberar uma decisão de aprovação.

**Correção adotada após terceira re-revisão — decisão do Líder (17/12/2026):
só habilita decisão a autoria que o próprio banco/serviço possa comprovar.**
Um UUID presente em `closed_by` **sem procedência verificada** é tratado
como indeterminado e **nunca habilita** a decisão — mesmo quando distinto
do decisor. Enquanto o relay não comprovar o vínculo do ator (fonte
verificável e estável, com vínculo tenant/empresa/sessão/pedido), o
caminho offline (legado **e novo**) fica bloqueado por
`403 CASH_CLOSE_AUTHOR_INDETERMINATE` sempre que a autoria dependeria de
`closed_by`/`performed_by` lido dessa coluna sem proteção — a prova ponta
a ponta do relay fica para a fatia própria, e o Go desta fatia (#276) fica
explicitamente limitado a autoria que já possa ser comprovada hoje.

**Proteção obrigatória de `closed_by` (pré-requisito de dados, ainda
fora desta fatia documental, mas exigida antes de qualquer Go que decida
pelo valor):** a migration 0040 concede `UPDATE` irrestrito sobre
`closed_by` a `amparius_app`
(`has_column_privilege('amparius_app','finance.cash_session','closed_by','UPDATE')
= true`, confirmado pelo Analista na base até 0083) — hoje nada impede
reatribuição depois do fechamento. A migração futura deve: `REVOKE UPDATE
(closed_by) ON finance.cash_session FROM amparius_app;` e substituir a
escrita por uma função `SECURITY DEFINER` (ou trigger equivalente) que (i)
preserva a gravação legítima do fechamento online (`closeCashSessionRow`,
único ponto que grava `closed_by` hoje) e (ii) recusa qualquer segunda
escrita sobre uma linha que já tem `closed_by` preenchido (primeira
escrita vence, congela depois) — isso é o que torna `closed_by` uma
**fonte verificável e estável** a partir de então. Só depois dessa
proteção existir, uma comparação de `closed_by`/`performed_by` pode
**habilitar** uma decisão (nunca antes). Até lá, ela só pode **bloquear**
(uso conservador: igualdade ao decisor é motivo de bloqueio mesmo sem
prova formal, porque negar é o lado seguro; divergência não é motivo de
liberação, porque afirmar identidade exige prova que ainda não existe).

**Corrigido após quarta re-revisão (17/12/2026): a guarda deixa de ser
condicionada a `performed_by IS NULL`.** A versão anterior só inspecionava
estado/vínculo quando o pedido não tinha `performed_by` (caminho legado) —
para um `cash_close` **com** `performed_by` preenchido (sessão online/lote
nesta fatia), a trigger só comparava identidades
(`decided_by = requested_by`/`performed_by`), sem exigir que a sessão
ainda estivesse `open`, com `requires_approval` e vinculada a **este**
pedido no momento da decisão. Isso deixava uma linha fora da regra geral
"offline sempre bloqueado": se a sessão de um pedido com `performed_by`
preenchido fosse fechada por outra via entre a criação do pedido e a
decisão (dado inconsistente, replay fora de ordem, ou qualquer caminho que
desvincule), a decisão ainda seria aceita só pela identidade, sem checar
que o vínculo/estado ainda são os do momento da criação. A guarda de
estado/vínculo agora roda para **todo** `kind = 'cash_close'`, preenchido
ou não, trava a linha da sessão (`FOR UPDATE`) na mesma transação da
decisão para impedir que o vínculo mude entre a leitura da guarda e a
gravação da decisão, e confere tenant, empresa, tipo de sujeito
(`subject_type = 'cash_session'`) e `id` do pedido contra a sessão viva —
não só `approval_id`:

**Fontes corrigidas após quinta revisão (17/12/2026): a trigger executa em
`finance.approval_decision`.** Essa linha só tem `id`, `tenant_id`,
`approval_id`, `decision`, `decided_by`, `decided_at`, `note` — não tem
`subject_type`, `company_id`, `requested_by` nem `performed_by`; e
`finance.cash_session` não tem `company_id` (a empresa vem do ponto da sessão).
O pedido é carregado de `finance.approval` pelo tenant e `approval_id` da
decisão; a sessão é resolvida pelo `subject_type`/`subject_id` desse pedido,
travada com `FOR UPDATE`; a empresa é resolvida pelo ponto da sessão no mesmo
tenant; e o pedido carregado (empresa, solicitante, `performed_by`) é
comparado com o vínculo vivo da sessão ainda sob esse lock. Nenhuma expressão
`NEW.*` é usada para campos que a decisão não possui:

```
-- dentro de reject_self_approval() BEFORE INSERT ON finance.approval_decision.
-- NEW só possui: id, tenant_id, approval_id, decision, decided_by, decided_at, note.
-- Carrega o PEDIDO pelo tenant e approval_id da decisão:
SELECT kind, subject_type, subject_id, company_id, requested_by, performed_by
  INTO req_kind, req_subject_type, req_subject_id, req_company_id,
       req_requested_by, req_performed_by
  FROM finance.approval
  WHERE tenant_id = NEW.tenant_id AND id = NEW.approval_id;

-- Só cash_close tem guarda de autoria de caixa; demais kinds seguem a regra
-- vigente (self por requested_by). A FK garante que o pedido exista.
IF req_kind IS DISTINCT FROM 'cash_close' THEN
  -- manter a checagem original de requested_by para os demais kinds e RETURN NEW
  ...
END IF;

IF req_subject_type IS DISTINCT FROM 'cash_session' OR req_subject_id IS NULL THEN
  RAISE EXCEPTION 'autoria indeterminada (sujeito do pedido divergente); decisão bloqueada'
    USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
END IF;

-- Trava a linha da SESSÃO (não existe company_id em cash_session):
SELECT status, requires_approval, closed_by, approval_id, point_id
  INTO live_status, live_requires_approval, live_closed_by, live_approval_id,
       live_point_id
  FROM finance.cash_session
  WHERE tenant_id = NEW.tenant_id AND id = req_subject_id
  FOR UPDATE; -- nenhuma mudança concorrente de vínculo/estado entre esta
              -- leitura e a gravação da decisão, na mesma transação

-- Empresa pelo PONTO da sessão, no mesmo tenant:
SELECT p.company_id INTO live_point_company_id
  FROM finance.cash_point p
  WHERE p.tenant_id = NEW.tenant_id AND p.id = live_point_id;

-- A guarda roda para aprovação E rejeição (NEW.decision não abre atalho).
IF NOT FOUND OR live_status IS NULL THEN
  -- sessão ausente (o ponto pode não existir, mas a sessão é o sujeito):
  RAISE EXCEPTION 'autoria indeterminada (sessão ausente); decisão bloqueada'
    USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
ELSIF live_status = 'open' AND live_requires_approval
      AND live_approval_id IS NOT NULL AND live_approval_id = NEW.approval_id
      AND live_point_company_id IS NOT NULL
      AND live_point_company_id = req_company_id THEN
  -- CAMINHO ONLINE (sessão/lote nesta fatia): sessão aberta, aguardando
  -- decisão, vinculada exatamente a ESTE pedido (tenant + subject_type +
  -- id + empresa do ponto conferidos; approval_id vivo = NEW.approval_id);
  -- identidade vem do pedido carregado, nunca de NEW:
  IF NEW.decided_by = req_requested_by
     OR (req_performed_by IS NOT NULL AND NEW.decided_by = req_performed_by) THEN
    RAISE EXCEPTION 'quem solicitou/realizou o fechamento não pode decidir a própria aprovação'
      USING ERRCODE = 'P0001', HINT = 'cash_close_self_approval';
  END IF;
  -- vínculo e identidade confirmados: terceiro elegível decide normalmente,
  -- tanto aprovação quanto rejeição.
  NULL;
ELSE
  -- QUALQUER OUTRO ESTADO — sessão não está `open`+`requires_approval`
  -- vinculada a este pedido (fechada por qualquer via, pedido
  -- desvinculado/duplicado, empresa divergente), com ou sem `performed_by`
  -- preenchido e independentemente de quem decide (inclusive closed_by igual
  -- ao decisor): o estado bloqueia TODOS -> sempre indeterminado, nunca
  -- autoaprovação com `actionable=true`. A regra "offline sempre bloqueado"
  -- vale por igual aqui e na rejeição.
  RAISE EXCEPTION 'autoria indeterminada (sessão não aberta/vinculada a este pedido, empresa divergente ou closed_by sem procedência); decisão bloqueada'
    USING ERRCODE = 'P0001', HINT = 'cash_close_author_indeterminate';
END IF;
```

**Separação entre recusa individual e impossibilidade de estado (corrigida
após quinta revisão):** `SELF_APPROVAL_NOT_ALLOWED` (`403`, `actionable=true`)
existe **só** no caminho online aberto e vinculado, onde o decisor igual ao
solicitante/executor é recusado individualmente mas **outro** aprovador decide.
No ramo offline/indeterminado (sessão fechada, ausente, desvinculada ou
empresa divergente), o estado bloqueia **todos** — a resposta da decisão é
sempre `403 CASH_CLOSE_AUTHOR_INDETERMINATE` e lista/detalhe/replay do pedido
pendente mantêm `actionable=false` qualquer que seja o decisor, mesmo que um
`closed_by` presente coincida com ele. Não há conversão de igualdade em
`SELF_APPROVAL_NOT_ALLOWED` fora do caminho online.

**Camada Go — guarda antes do INSERT da decisão, para aprovação e rejeição
(corrigida após quinta revisão).** Hoje `DecideApproval`
(`approval_repository.go`) insere em `finance.approval_decision` **antes** de
chamar `applyCashCloseDecision`, dentro da mesma transação; e
`applyCashCloseDecision` aceita vincular uma sessão já `closed` sob condições
próprias (**retorna antes** das checagens de sessão na rejeição). A correção:
para `kind = 'cash_close'`, na mesma transação e **antes do INSERT** de
`approval_decision` — cobrindo **aprovado e rejeitado** —, o Go executa a
precondição única: carrega o pedido pelo tenant e `approval_id` já validado
(`subject_type = 'cash_session'`, `subject_id`, `company_id`, `requested_by`,
`performed_by`), lê a sessão `WHERE tenant_id=$1 AND id=$2 FOR UPDATE OF s`
com estado/`requires_approval`/`closed_by`/`approval_id`/`point_id`, resolve a
empresa pelo `finance.cash_point` da sessão no mesmo tenant, e exige sessão
`open` + `requires_approval` + `approval_id` vivo igual ao pedido + empresa do
ponto igual à do pedido. Só então: identidade igual a `requested_by`/
`performed_by` → `403 SELF_APPROVAL_NOT_ALLOWED` (autoaprovação individual,
só no caminho online); qualquer outro estado (sessão fechada mesmo com
`closed_by` igual ao decisor, ausente, desvinculada, empresa do ponto
divergente, pedido duplicado/substituído) → **resposta única `403
CASH_CLOSE_AUTHOR_INDETERMINATE`**, sem atalho para rejeição e sem
`409 APPROVAL_NOT_GRANTED` na decisão (corrigido após sexta revisão: o 403
é a única resposta para estado/vínculo inválido de pedido visível; os erros
anteriores — escopo/visibilidade `404`, empresa ativa `403 COMPANY_NOT_ALLOWED`
e decisão já registrada `409 APPROVAL_ALREADY_DECIDED` — são preservados na
ordem). Nenhum INSERT acontece se a guarda falhar. O `409
APPROVAL_NOT_GRANTED` fica reservado à **conclusão do close** de pedido
aprovado cujo snapshot não confere ou cujo uso é recusado — o código atual
devolve o erro sem fechar a sessão nem criar novo pedido, e nova tentativa é
explícita do chamador. Passada a guarda e inserida a decisão, `applyCashCloseDecision`
apenas aplica a mutação do caminho aprovado online (sessão `open` já vinculada
permanece intacta; rejeição não muta; a vinculação legada de sessão `closed`
deixa de existir, pois o estado é bloqueado). A trigger do banco permanece
como barreira de última instância (não pode ser contornada por bug no Go) e
também roda para aprovação e rejeição, com os mesmos dois `HINT`s.

**Integridade do snapshot na conclusão.** Entre a criação do pedido, a
decisão e a conclusão do fechamento, os valores de esperado/contado/diferença
podem mudar (ex.: nova contagem). A sessão aberta **não persiste** o total
final enquanto pendente — só o pedido aprovado carrega o snapshot do instante
em que foi criado. Na conclusão do fechamento (`closeCashSessionRow`), a
comparação esperado/contado/diferença da sessão no instante da conclusão
contra o snapshot do pedido aprovado **é preservada como condição de
fechamento definitivo** (já existente, `cash_session.go` — "Validação do
snapshot na conclusão"): divergência entre o snapshot aprovado e os valores
no instante da conclusão **recusa a conclusão com `409 APPROVAL_NOT_GRANTED`,
sem concluir a sessão e sem criar novo pedido nessa chamada** — não é
"reabertura" automática nem recálculo; a aprovação vale para o snapshot que
ela decidiu, nunca para um total recalculado depois. A nova tentativa é
**explícita do chamador**: recontar e abrir novo fechamento/pedido (nova
chave) ou retomar pelo fluxo próprio. Isso fecha a política declarada:
"valores mudam entre pedido, decisão e conclusão" devolve sempre
`APPROVAL_NOT_GRANTED` naquela chamada, nunca conclui silenciosamente com o
novo total.

**Efeito prático desta decisão:** enquanto a proteção de `closed_by` não
existir, **nenhuma** decisão sobre `cash_close` offline (legado ou novo)
é aceita por esta trigger além do bloqueio — o caminho offline fica
funcionalmente bloqueado para aprovação até a fatia de proteção/relay
estar pronta. Isso é deliberado (decisão do Líder): aceitar que a fatia
#276 não libera o fluxo de aprovação offline, em vez de liberar com
autoria não comprovada.

O `HINT` (ou um campo de detalhe equivalente do erro Postgres) é o que o Go
usa para **não confundir os dois motivos**: `cash_close_self_approval`
converte para `403 SELF_APPROVAL_NOT_ALLOWED` — recusa **individual** do
decisor igual a `requested_by`/`performed_by`, só no caminho online aberto e
vinculado, onde `actionable=true` porque outro aprovador resolve; qualquer
`cash_close_author_indeterminate` converte para um código **próprio**,
`403 CASH_CLOSE_AUTHOR_INDETERMINATE` (`actionable=false` — o estado bloqueia
todos, nenhum aprovador resolve sozinho, exige tratamento auditado fora da
aprovação ou aguarda a fatia de proteção/relay). Frase normativa única, após
quinta revisão: **a criação e a decisão (`POST .../approvals` e
`POST .../approvals/{id}/decision`) de `cash_close` com autoria indeterminada
— offline (legado ou novo) ou vínculo/empresa divergente — são bloqueadas com
`403 CASH_CLOSE_AUTHOR_INDETERMINATE`; o replay de pedido pendente não
retorna erro HTTP por isso: devolve `200` com a representação do pedido
existente e o motivo de estado (`actionable=false`,
`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`), e o mesmo vale para
`GET` lista e `GET .../{id}`.** (Para pedido já decidido, o replay devolve a
representação com `status`/`decided_by`/`decided_at` e sem
`actionable`/`blocked_reason`.) No ramo offline/indeterminado,
lista/detalhe/replay são `actionable=false` **independentemente do decisor**
— inclusive quando `closed_by` coincide com ele; `SELF_APPROVAL_NOT_ALLOWED`
nunca aparece nesses campos e só existe como recusa da decisão individual no
caminho online.

**Novos pedidos offline e replay de pedido legado pendente — revisado
17/12/2026 (decisão do Líder):** a mesma exigência vale na **criação**
(coberta por `403 CASH_CLOSE_AUTHOR_INDETERMINATE`, presente ou ausente —
o código anterior, `409 CASH_CLOSE_PERFORMER_UNKNOWN`, fica retirado; ver
acima) e no **replay** de `POST /v1/finance/approvals` sobre um pedido
legado ainda pendente — replay não pula a checagem de autoria; se o
pedido legado está pendente e a decisão dependeria de `closed_by`/
`performed_by` sem procedência (sessão ausente; sessão `open` desvinculada
do pedido; ou sessão `closed` com `closed_by` ausente **ou presente sem
prova**), o replay reflete o mesmo bloqueio nos campos de estado
(`actionable=false`, `blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`),
não só devolve o pedido existente calado. (O replay de `status` decidido
segue a regra geral: sem `actionable`/`blocked_reason`.)

**Convivência entre binários e disponibilidade de schema durante o rollout
(corrigido após quinta revisão: a sequência anterior criava só
`performed_by` na fase 1, mas o binário completo da fase 2 também consome as
colunas de granularidade e os snapshots — e, enquanto houver réplica antiga,
seu resolvedor lê qualquer regra vigente do tenant/escopo, de modo que
publicar regra granular por ponto/empresa antes da convergência poderia
aplicar o limite de outro CNPJ ao CNPJ errado; além disso, migrations são
forward-only e a fase 2 já escreve autoria, então não há "reverter coluna"
seguro).** O rollout passa a separar **schema disponível** de **tolerância
granular ativa** e **bloqueio ativo**, em três fases aditivas:

**Inventário do schema consumido pelo binário da fase 2** (tudo precisa
existir antes de subir esse código, na fase 1):
- `finance.approval.performed_by uuid NULL`;
- snapshot de política: `tolerance_applied_cents` (inteiro em centavos) e
  `tolerance_applied_level text` (`point|company|tenant|none`) em
  `finance.approval`, `finance.cash_session` e `finance.cash_batch` (todos
  `NULL`able para legado);
- granularidade em `finance.cash_tolerance`: `company_id uuid NULL`,
  `point_id uuid NULL`, FKs/CHECKs, trigger de coerência ponto×empresa e
  `EXCLUDE` ampliado (D3);
- seed da permissão `finance:configure_cash_tolerance` (aditivo; a rota é
  nova e só o binário novo a conhece);
- **não** entra na fase 1 a troca de `reject_self_approval()` (fica para a
  fase 3).

1. **Fase 1 — migration aditiva com o schema completo da fase 2.** Aplica o
   inventário acima, sem tocar em `reject_self_approval()`. Um binário antigo
   convive sem erro: não lê nem escreve as colunas novas e a trigger vigente
   continua rodando sem conhecê-las. O binário antigo também não tem a rota
   `/cash-tolerances`, então não há publicação granular possível por ele.
2. **Fase 2 — binário novo em todas as réplicas com a tolerância granular
   DESLIGADA (flag de configuração `CASH_TOLERANCE_GRANULAR_ENABLED=false`,
   default) e trigger ainda antiga.** O binário novo escreve `performed_by`
   (online/lote) e os snapshots, já reconhece os `HINT`s
   `cash_close_self_approval`/`cash_close_author_indeterminate` na conversão
   HTTP (a trigger antiga não os emite). A publicação de regras por
   ponto/empresa (`POST`/`PATCH /v1/finance/cash-tolerances` com
   `company_id`/`point_id` não nulos) e a resolução granular ficam ativas só
   depois da convergência; durante a convivência, toda regra vigente continua
   sendo tenant-wide (`company_id IS NULL AND point_id IS NULL`), então o
   resolvedor antigo e o novo concordam em qualquer empresa/CNPJ. Com a flag
   desligada o binário não registra/serve a criação ou resolução granular
   (rota granular indisponível; apenas config tenant-wide), de modo que
   nenhuma linha com `company_id`/`point_id` é inserida nessa janela por
   nenhuma réplica. Convergência: todas as réplicas no binário novo.
3. **Fase 3 — ativação após convergência, sem réplica antiga.** Dois passos
   na ordem, ambos atrás do mesmo marco "zero réplicas antigas":
   (a) `CREATE OR REPLACE FUNCTION reject_self_approval()` ativa a guarda
   nova atomicamente — só agora as réplicas reconhecem os `HINT`s emitidos;
   antes, um binário antigo cairia no erro genérico (`500`); (b) habilita
   `CASH_TOLERANCE_GRANULAR_ENABLED=true` e libera a publicação por
   ponto/empresa. Só depois de (b) existe regra granular no banco; como já
   não há resolvedor antigo (que ignoraria `company_id`/`point_id` e aplicaria
   a regra a outro CNPJ do tenant), a troca de versão nunca expõe o limite de
   uma empresa a outra. A partir daqui o caminho offline fica bloqueado e a
   tolerância granular passa a valer conforme D2-D4.

**Ensaio obrigatório de convivência (duas empresas, limites distintos):**
com réplica antiga + réplica nova na fase 2, a tentativa de publicar regra
granular é recusada (flag desligada) e a réplica antiga resolve o limite
tenant-wide correto para cada CNPJ; regra granular só aparece após a
convergência; ativação da trigger seguida da flag; reversão pré-ativação
(voltar o binário ao anterior com schema e dados preservados — colunas
aditivas e nullable, escritas da fase 2 continuam legíveis, publicação
granular continua desligada); e correção pós-ativação por nova
`CREATE OR REPLACE FUNCTION` (forward-only), nunca rollback da trigger.

**Caminho de reversão (forward-only).** Antes da fase 3, reverter o binário
(fase 2 → binário anterior) é seguro e não perde proteção: a trigger vigente
antes da fatia continua intacta e o schema aditivo permanece no banco —
**as colunas não são removidas** (migrations são forward-only; a fase 2 já
pode ter gravado autoria/snapshots), ficando apenas sem uso pelo binário
antigo; dados preservados. Desligar a flag granular é permitido a qualquer
momento antes da ativação e não apaga linhas existentes (não há nenhuma nessa
janela). **Depois que a fase 3 ativa, não há reversão para trás:** desfazer a
trigger nova (`CREATE OR REPLACE FUNCTION` de volta à versão anterior)
reduziria a proteção já ativa (reabriria o caminho offline sem autoria
comprovada), e voltar a um resolvedor por tenant com regras granulares
existentes exporia o limite de uma empresa a outra — ambos proibidos pela
decisão do Líder. Qualquer problema pós-ativação se corrige **para frente**
(nova `CREATE OR REPLACE FUNCTION` e/ou nova migration aditiva), nunca por
rollback da trigger ou de schema. Sem backfill, sem travar deploy azul-verde
dentro de cada fase.

Pedidos de `payment_release`/`cash_batch` legados não entram nesse fluxo
(o primeiro nunca teve `performed_by` relevante — autoria é só
`requested_by`; o segundo sempre teve `performed_by = requested_by`, nunca
dependeu de `closed_by`).

**Aceite (Dados/Go, fora desta fatia documental) — revisado 17/12/2026
(quinta revisão):**
migração roda sobre pedidos já decididos e pendentes sem alterar linha
nenhuma (só cria as colunas aditivas), prova de "sem reescrita"; **guarda
com fontes corretas:** pedido legítimo online (`cash_session` `open`,
`requires_approval`, `approval_id` = pedido em decisão, empresa do ponto =
empresa do pedido) é aprovado por aprovador independente (regressão: não pode
travar) e também pode ser rejeitado por ele; decisão com `decided_by =
requested_by`/`performed_by` no online é recusada por
`SELF_APPROVAL_NOT_ALLOWED`; **bloqueios provados no HTTP e no banco:** sessão
fechada (mesmo com `performed_by` preenchido ou `closed_by` igual ao decisor),
pedido duplicado/desvinculado (`approval_id` vivo nulo ou diferente), vínculo
com `subject_type`/`subject_id` divergente, empresa do ponto divergente da
empresa do pedido, e rejeição indevida (rejeitar em estado não online
vinculado, ou rejeição com self) — todos recusados com `403
CASH_CLOSE_AUTHOR_INDETERMINATE`/`SELF_APPROVAL_NOT_ALLOWED` conforme a
tabela, sem INSERT em `approval_decision`, e a trigger reproduz o bloqueio
como defesa final mesmo quando chamada direto em SQL; **conclusão:** snapshot
divergente do pedido aprovado devolve `409 APPROVAL_NOT_GRANTED` sem concluir
a sessão nem criar novo pedido naquela chamada, e nova tentativa explícita do
chamador com snapshot/novo pedido conclui ou volta ao fluxo de aprovação;
caso de pedido histórico duplicado ou desvinculado bloqueado como
indeterminado; **offline (legado e novo):** todo `cash_close` offline/sem
sessão aberta vinculada — com `closed_by` ausente, presente, igual ou
diferente do decisor — é bloqueado como `CASH_CLOSE_AUTHOR_INDETERMINATE`
(não há "terceiro elegível aceito" nem conversão em `SELF_APPROVAL_NOT_ALLOWED`
hoje; esse teste fica para quando a proteção `REVOKE`/escrita única existir e
puder alimentar autoria verificada); tentativa de reatribuição de `closed_by`
após o fechamento — hoje possível via `UPDATE` sem restrição
(`has_column_privilege` confirma o grant) — registrada como gap que a
migração futura de proteção fecha, não esta; replay de pedido legado pendente
devolve `200` com `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
independentemente do decisor, e `GET` lista/detalhe idem; **replay por
`POST /v1/finance/approvals`:** sessão legada com valores atuais diferentes
do snapshot do pedido reusa o pedido histórico sem recomparar totais (não vira
`IDEMPOTENCY_CONFLICT`), replay pendente devolve `200` com
`actionable=false`/motivo de autoria e referência divergente (outra sessão ou
kind não `cash_close`) devolve `409 IDEMPOTENCY_CONFLICT`; **decisão:** toda
sessão desvinculada/empresa divergente/estado inválido de pedido visível
devolve **única** resposta `403 CASH_CLOSE_AUTHOR_INDETERMINATE` (nunca 409
`APPROVAL_NOT_GRANTED`), preservados 404 de escopo, `403 COMPANY_NOT_ALLOWED`
de empresa ativa e `409 APPROVAL_ALREADY_DECIDED`; **rollout:** ensaio
com duas empresas e limites distintos provando que a publicação granular fica
inativa enquanto houver binário antigo, que a réplica antiga nunca resolve
regra de outro CNPJ, que a convergência precede a ativação (trigger e depois
flag), que a reversão pré-ativação devolve o binário anterior preservando
schema e dados, e que a correção pós-ativação é forward-only; isolamento entre
CNPJs/tenants; prova em HTTP e PostgreSQL com `amparius_app` sem `BYPASSRLS`.
Distinguir estado sincronizado em PostgreSQL (provável nesta fatia) de
sincronização real pelo relay (fora do escopo do relay hoje, D4.2) — o uso de
`closed_by` como sinal, nunca como prova com procedência comprovada, fica
registrado como limitação explícita: **o Go desta fatia (#276) só decide
autoria que já pode comprovar (sessão online/lote); o caminho offline fica
bloqueado por desenho até o relay entregar vínculo verificado de ator (D4.2),
prova ponta a ponta fora desta fatia.**

## Pendências fechadas (decisão do Analista, 17/12/2026)

As quatro pendências abaixo (correção editorial, P3 — a versão anterior
deste texto dizia "três", mas a lista sempre teve quatro itens), deixadas
em aberto na versão anterior deste ADR,
foram respondidas pelo Analista de Sistemas e adotadas como decisão:

1. **Coerência ponto × empresa (D3):** adotar a trigger `BEFORE INSERT OR
   UPDATE` em `finance.cash_tolerance`, com direitos de invocadora,
   consultando `finance.cash_point` **pelo tenant** (nunca cross-tenant) e
   recusando vínculo ausente ou divergente; complementar com validação de
   negócio na camada Go (mensagens de erro de domínio); formalizar também
   via FKs compostas `(tenant_id, company_id)`/`(tenant_id, point_id)` e
   `CHECK` (`point_id IS NOT NULL → company_id IS NOT NULL AND scope =
   'session'`); a empresa de um ponto é **imutável** enquanto existir
   qualquer linha de tolerância vinculada a ele (mesmo espírito do bloqueio
   de reatribuição de ponto em #275); o grant de `UPDATE` sobre
   `cash_point` já é restrito a `nome/status/versão/timestamp` — não precisa
   de ajuste adicional.
2. **GET com resolução efetiva (D1/D4):** confirmado — listagem simples
   continua válida sem filtros; quando `scope` é informado explicitamente, a
   resposta inclui também a prévia da tolerância efetiva (inclusive no nível
   tenant, quando empresa/ponto estão ausentes); `point_id`/`company_id`/
   `on_date` informados **sem** `scope` retornam `400`; informar `point_id`
   deriva a empresa automaticamente e valida consistência com `company_id`
   se também informado; `scope='batch'` recusa `point_id`; data default é a
   civil de São Paulo no instante da chamada; a resposta expõe
   `effective_amount_cents` **e** `effective_level`
   (`point|company|tenant|none`) — `none` com `0` significa "nenhuma regra
   vigente"; os demais níveis com valor `0` significam "zero configurado
   explicitamente" (são distinguíveis só pelo `effective_level`). Usa o
   mesmo resolvedor Go do fechamento (D4), nunca uma cópia da lógica no
   HTTP. A tela de fechamento deve ler o limite aplicado dos próprios dados
   do fechamento (ver D4.1 abaixo), não re-chamar o GET.
3. **Sem chave de idempotência própria no POST:** confirmado — o `EXCLUDE`
   (D2) já impede sobreposição; em caso de `409 CASH_TOLERANCE_OVERLAP`
   (inclusive após falha incerta de rede), a tela recarrega a lista,
   preserva os dados digitados pelo usuário e pede conferência da linha
   existente antes de nova tentativa; a fatia Go deve provar concorrência
   (duas criações simultâneas) resultando em exatamente um registro e um
   evento de auditoria.
4. **Permissão `finance:configure_cash_tolerance` com seed separado:**
   confirmado o nome da permissão (D5); migração de seed separada (mesmo
   padrão de `0064`/`0070`) cobrindo catálogo, autorização, grupos já
   existentes e provisionamento em novas empresas/tenants conforme a matriz
   RBAC vigente; a concessão é explícita e revisável — **não** herda
   automaticamente de quem já tem `finance:write` ou permissão de aprovar
   caixa; a fatia de Dados testa atualização de catálogo e provisionamento
   (concessão por empresa e concessão global) separadamente.

**D4.1 — limite aplicado no fechamento, corrigido após segunda re-revisão
(17/12/2026) (parecer P2.2).** A versão anterior deste texto generalizava
indevidamente uma única regra ("busca pedido pendente, senão resolve") para
sessão e lote. Confirmado por leitura direta do código
(`cash_session.go`, `findCashCloseApprovalForSnapshot`;
`cash_batch.go`, máquina de estado do lote), **sessão e lote têm contratos
de reuso distintos**, ambos já corretos — a correção é documentá-los com
precisão, não unificá-los:

- **Sessão — reuso pelo snapshot, três estados; ordem é mudança proposta,
  revisado após terceira re-revisão (17/12/2026).** Hoje o cálculo da
  tolerância vigente ocorre **antes** da busca por snapshot; mover a
  busca para antes do cálculo — descrita abaixo — é uma **mudança de
  contrato proposta por esta fatia**, não o comportamento atual do
  código, e precisa ser registrada como tal nos testes de aceite (prova
  de "antes" e "depois"). Proposta: a sessão busca um pedido existente
  cujo snapshot (`expected_amount_cents`, `counted_amount_cents`,
  `difference_amount_cents`) bata exatamente com o fechamento atual,
  procurando nessa ordem entre os desfechos **aprovado → pendente →
  rejeitado** — não só pendente. Encontrando qualquer um dos três, ele é
  reaproveitado como está, **sem nova resolução de tolerância**, mesmo
  que a configuração vigente tenha mudado desde então — isso impede
  exatamente a brecha que a regra antiga (só "procurar pendente") deixava
  aberta: uma duplicata não pode ignorar um pedido já aprovado ou já
  rejeitado só porque o limite mudou. **Desfecho aprovado — corrigido
  nesta revisão:** encontrar um pedido aprovado **não fecha a sessão
  direto**; o contrato vigente e o código devolvem `409
  CASH_TOLERANCE_EXCEEDED` com o envelope (`approval_id` do pedido já
  aprovado) e exigem uma conclusão explícita do chamador informando esse
  `approval_id` — essa retomada-via-409 é preservada por esta mudança, só
  o *quando* ela é alcançada (reuso do snapshot antes do cálculo) muda;
  pendente mantém a pendência (mesmo 409); rejeitado continua bloqueando
  (mesmo 409, sem `approval_id` acionável). Em todo caso de retomada:
  **200 representa o item** (fechamento concluído, resposta plana do
  recurso) e **409 representa o envelope** (com `approval_id` e os campos
  de estado). Só na ausência de qualquer snapshot correspondente a
  tolerância é resolvida **vigente agora**, e, se excedida, um novo
  pedido é criado com o snapshot do instante da comparação.
  **Duas checagens de idempotência distintas, preservadas através da
  reordenação:** (1) no nível da sessão, o lookup inicial procura só
  `close_idempotency_key` de **fechamento persistido** — uma repetição
  exata da mesma chamada de fechamento (mesma chave e mesmos parâmetros)
  é tratada **antes de tudo**, como replay puro de uma sessão já fechada,
  devolvendo o resultado já persistido, sem tocar snapshot ou tolerância;
  chave reaproveitada com corpo divergente é conflito, recusado antes de
  qualquer busca por snapshot; (2) no nível do pedido, a verificação da
  chave de idempotência do **pedido criado/reusado pelo próprio close
  online** (a mesma que `requestCashCloseApproval` grava em
  `finance.approval.idempotency_key`) é uma checagem separada, não pela
  sessão — a nova ordem (busca de snapshot antes do cálculo) não elimina
  nem substitui essa segunda checagem; as duas convivem, em camadas
  diferentes, antes e depois do ponto em que a reordenação se aplica. O
  **replay de caixa por `POST /v1/finance/approvals`** (`RequestCashCloseApproval`)
  é um terceiro caminho, só de referência/escopo (sem totais no corpo),
  documentado em separado abaixo — não participa da reordenação do close
  nem da equivalência dos três totais. **Ordem corrigida após quarta
  re-revisão:** a checagem (2) hoje roda **dentro de**
  `requestCashCloseApproval` — que só é chamada quando a busca por
  snapshot (1ª checagem do reuso, não a de idempotência) não encontra
  nada; ou seja, a validação da chave do pedido acontece **depois** do
  reuso por snapshot e **depois** do fechamento abaixo do limite (que nem
  chama `requestCashCloseApproval`). Isso deixa passar sem erro uma chave
  reaproveitada com corpo divergente sempre que o reuso por snapshot
  encontra algo primeiro — mascarando o conflito. Corrigido: validar a
  chave do pedido **antes** de resolver por reuso de snapshot e antes de
  fechar abaixo do limite, não só dentro do branch que cria pedido novo;
  qualquer caminho de fechamento que receba uma `Idempotency-Key` de
  pedido primeiro confere se já existe um pedido com essa chave e, se
  existir, decide o desfecho por ela (corpo igual → devolve o existente;
  corpo divergente → `409` de conflito de idempotência) antes de
  considerar snapshot ou limite. Preservar o `approval_id` do pedido
  **rejeitado** para consulta de desfecho continua valendo — a correção
  de ordem não elimina a possibilidade de reuso por snapshot encontrar um
  rejeitado, só move a checagem de chave para antes dele.
  **Equivalência de corpo por caminho (fixada após quinta e sexta revisões —
  "corpo igual/divergente" não é o mesmo conjunto em cada caminho; são três
  caminhos distintos, não dois):**
  - **Replay do fechamento persistido (barreira 1 — chave em
    `cash_session.close_idempotency_key`):** só existe quando a sessão já foi
    fechada com essa chave; compara `existing.ID == id` (sessão),
    `closed_by == closure.UserID`, `counted_amount_cents ==
    closure.CountedCents` (presente e igual), `close_note == closure.Note`
    (ausente = `NULL`), `approval_id` quando a chamada traz `approval_id`
    (igual ao persistido; ausente não restringe) e `expected_amount_cents`
    quando a chamada traz `expected_amount_cents` (persistido presente e
    igual; ausente não restringe). **A decomposição por forma de pagamento
    (`counts`) não faz parte da equivalência do replay do fechamento** —
    mudar só a decomposição com a mesma chave não é conflito e não grava
    nova contagem: devolve o fechamento já persistido `200` sem escrita; a
    chave nunca reaproveita um fechamento de outra sessão. Parâmetro
    divergente nos campos comparados → `409 IDEMPOTENCY_CONFLICT` antes de
    qualquer snapshot/limite.
  - **Chave de pedido usada pelo close online (`requestCashCloseApproval`,
    chamado por `CloseCashSession`):** a chave é escopada ao tenant; ao
    encontrar pedido existente, compara `kind == 'cash_close'`,
    `subject_id == sessionID` (sessão), `company_id == companyID` (empresa do
    ponto) e os três totais `expected_amount_cents`/`counted_amount_cents`/
    `difference_amount_cents` presentes e iguais aos calculados; não compara
    `counts` nem `requested_by`. Divergência em qualquer desses campos →
    `409 IDEMPOTENCY_CONFLICT`, mesmo quando o reuso por snapshot encontraria
    um pedido equivalente — a validação da chave vale antes do reuso, do
    cálculo de tolerância e do fechamento abaixo do limite. Igualdade →
    desfecho pela chave, antes de qualquer busca por snapshot.
  - **Replay de caixa por `POST /v1/finance/approvals`
    (`RequestCashCloseApproval`, corrigido após sexta revisão — não usa a
    equivalência dos três totais):** recebe só a referência `cash_session_id`
    (sem corpo de valores), valida visibilidade/escopo financeiro e existência
    da sessão (`requireCashSessionScope`, `404`); com a chave do tenant já
    existente no pedido, compara apenas `kind == 'cash_close'` e
    `subject_id == sessionID` (**referência divergente → `409
    IDEMPOTENCY_CONFLICT`**), e empresa/escopo do pedido (`company_id` =
    empresa da sessão conforme o escopo autorizado; divergência de escopo →
    `403 FINANCE_SCOPE_DENIED`), devolvendo `200` com o pedido histórico
    existente **sem recomparar os totais atuais da sessão** e sem exigir que
    a sessão continue `closed`/`requires_approval`/não vinculada (qualquer
    estado atual da sessão autorizada). Se o pedido já tem decisão, devolve a
    representação decidida sem `actionable`/`blocked_reason`; se está
    pendente, calcula os campos de estado e devolve `200` com
    `actionable=false`/`blocked_reason=CASH_CLOSE_AUTHOR_INDETERMINATE`
    quando a autoria é indeterminada (inclusive sessão legada cujos valores
    atuais mudaram — o replay não vira conflito de corpo nem esconde o
    bloqueio). O replay não reabre, redecide nem altera o pedido.
  - **O que o close online devolve quando a `Idempotency-Key` de pedido
    coincide com um pedido existente (corpo equivalente, pelos três totais):**
    o close nunca fecha direto por
    essa coincidência; responde `409 CASH_TOLERANCE_EXCEEDED` com o envelope
    (`approval_id` do pedido existente) e **não cria outro pedido** — se o
    pedido está **pendente**, mantém a sessão `open`/`requires_approval=true`
    vinculada e o envelope traz o pendente (`tolerance_applied_*` do pedido);
    se está **aprovado**, o envelope indica o pedido aprovado e a conclusão é
    **explícita em nova chamada com `approval_id` e uma chave de fechamento
    própria** (nova `Idempotency-Key`, persistida em
    `close_idempotency_key`; a chave do pedido não é a chave da conclusão),
    que então devolve `200` com o item ou `409 APPROVAL_NOT_GRANTED` se o
    snapshot divergiu; se está **rejeitado**, devolve o mesmo
    `409 CASH_TOLERANCE_EXCEEDED` com o `approval_id` do rejeitado apenas para
    leitura de desfecho (não acionável: usá-lo como `approval_id` numa
    conclusão explícita responde `409 APPROVAL_NOT_GRANTED`, pois
    `decision != 'approved'`), sem criar pedido novo. **A conclusão explícita
    com chave própria** (`POST .../close` com `approval_id` + nova
    `Idempotency-Key`) segue o fluxo já existente: valida pedido
    `cash_close` da mesma sessão/empresa, decisão `approved`, snapshot da
    sessão igual ao do pedido (`409 APPROVAL_NOT_GRANTED` se divergir, sem
    concluir nem criar pedido) e grava o fechamento `200` com
    `close_idempotency_key` própria; repetir essa conclusão com a mesma chave
    é replay do fechamento persistido (`200`, barreira 1).
- **Lote — bloqueio direto durante aprovação, sem busca/reuso; transição
  corrigida nesta revisão.** O lote **não** procura pedido existente por
  snapshot. Enquanto `status='pending_approval'`, qualquer nova tentativa
  de fechar é recusada de imediato (**antes** de avaliar tolerância) — o
  chamador deve passar pelo endpoint de decisão primeiro. Em
  `status='draft'`, o fechamento exige `expected_version` batendo com a
  versão atual (concorrência otimista); a chave de idempotência é
  escopada à dupla `(id, version)`, protegendo só a repetição exata da
  mesma tentativa — **essa chave interna não garante replay HTTP do lote
  depois de uma transição de estado** (a versão muda na transição, então
  uma repetição HTTP após decisão não bate mais com `(id, version)`
  antigo e cai como tentativa nova, não como replay; isso é aceitável
  porque o cliente deve reconsultar o estado do lote após decisão, nunca
  repetir cegamente o POST original). Se a regra de tolerância mudar
  **enquanto o lote está pendente de decisão**, não há reabertura: o
  pedido pendente já carrega o snapshot do instante em que foi criado, e
  é esse snapshot — não a config atual — que a decisão avalia. **Transição
  — corrigida (a versão anterior deste texto estava ambígua/errada):
  aprovação fecha o lote (`status='closed'`); apenas rejeição volta o lote
  a `draft` com versão nova.** Só após rejeição, e só então, uma nova
  tentativa de fechamento resolve a tolerância vigente outra vez (do
  zero, sem buscar o pedido anterior); após aprovação, o lote já está
  fechado e uma nova tentativa de "fechar" encontra `status='closed'` —
  **corrigido após quarta re-revisão: isso não é "replay do fechamento".**
  `CloseCashBatch` recusa qualquer estado diferente de `draft`, inclusive
  `closed` (`ErrCashBatchInvalidState`, verificado em
  `cash_batch.go`, "Estados do close de lote") — não há envelope de
  replay nem devolução do resultado já persistido como no caso da sessão;
  uma segunda chamada de fechamento sobre lote já `closed` é um erro de
  estado inválido, igual a qualquer outra tentativa fora de `draft`. O
  cliente deve reconsultar o estado do lote (`GET`) após uma resposta
  incerta (timeout, conexão perdida) em vez de repetir o `POST` de
  fechamento esperando um replay — o lote não oferece essa garantia.
- **Persistência e exposição (comum aos dois) — exceção de nulidade
  adicionada nesta revisão.** `tolerance_applied_cents` e
  `tolerance_applied_level` (`point|company|tenant|none`) são gravados no
  pedido (`finance.approval`) no instante em que ele é criado, e
  replicados nas colunas do fechamento (`cash_session`/`cash_batch`) no
  momento do fechamento definitivo, seja ele direto (abaixo do limite) ou
  posterior a uma decisão aprovada. **Exceção explícita — retomada de
  pedido legado sem snapshot:** quando o fechamento definitivo é alcançado
  pela retomada (via `approval_id`, 409 acima) de um pedido **anterior a
  esta mudança**, que não carrega `tolerance_applied_*` porque foi criado
  antes de esses campos existirem, as duas colunas do fechamento são
  gravadas explicitamente como **`NULL`**, mesmo que o fechamento em si
  ocorra depois da migração — "sempre preenchido" vale só quando o
  próprio pedido (criado depois da migração) já os carrega; nunca é
  sintetizado um valor para preencher a lacuna de um pedido legado.
  Fora dessa exceção, não existe fechamento definitivo pós-migração sem
  os dois valores preenchidos. Aparecem no `200` (fechamento direto, ou
  conclusão de retomada — representa o item) e no `409
  CASH_TOLERANCE_EXCEEDED` (foi para aprovação ou aguarda conclusão —
  representa o envelope com `approval_id`), na mesma posição do corpo da
  resposta, logo após `approval_id`. Pedidos e fechamentos anteriores a
  esta mudança (sem esses metadados) têm as duas colunas `NULL` —
  simplesmente ausência de dado legado, nunca um terceiro valor condicional
  — e a UI trata `NULL` com um rótulo genérico de fallback ("limite não
  registrado"). Retomada de um fechamento com `approval_id` existente
  sempre carrega a política histórica associada àquele pedido (o valor
  vigente **no momento do pedido**, nunca o vigente agora).

**D4.2 — aplicação offline da política, corrigida após re-revisão
(17/12/2026) (parecer P2.1).** O relay **deveria** aplicar a resolução
localmente quando tiver estado suficiente (cache de tolerância
sincronizado); sem regra confiável disponível localmente, a intenção é que
qualquer diferença não-zero seja encaminhada para revisão. **Correção da
reivindicação anterior:** essa frase não pode ser lida como "o relay
sempre encaminha" — isso ainda depende de uma implementação que não existe
(ver abaixo); o texto correto é uma **intenção de contrato**, condicionada
ao trabalho de relay desta lista de dependências, não um comportamento já
garantido hoje. Dependências registradas, hoje não satisfeitas, que esta
fatia documental (PostgreSQL via Go, com fixtures SQL simulando o estado
pós-sync) **não prova** e que ficam explicitamente como trabalho de relay:

- **vínculo verificado** entre `actor_subject_id`/`occurred_at` do
  `SyncEnvelope` (`relay-sync-v1.md`) e o usuário interno, a sessão/tenant e
  o snapshot de política aplicado no dispositivo — hoje o envelope carrega
  esses campos, mas sem verificação de que o `actor_subject_id` corresponde
  de fato a um usuário válido daquele tenant no instante do fechamento;
- **validade/versão do cache local** de tolerância no dispositivo (há quanto
  tempo foi sincronizado, se ainda é a versão vigente) — não modelada hoje;
- **codificação do snapshot/estado pendente** quando o dispositivo decide
  "sem regra confiável, encaminhar para revisão" — que campo do payload de
  `cash_close` (`relay-operations-v1.md`) carrega essa decisão; hoje o
  payload só tem `counted_amount_cents` (e opcionalmente
  `expected_amount_cents`), **sem nenhum campo de identidade ou de política
  aplicada** — estender esse payload é trabalho de relay/contrato ainda não
  feito, não algo que esta fatia possa assumir como pronto;
- **replay sem reavaliação** e **isolamento até decisão válida** — o
  princípio ("o relay não re-avalia; prevalece o decidido localmente no
  fechamento") é o comportamento desejado, mas só pode ser verificado ponta
  a ponta (dispositivo → relay → servidor) quando as rotas de ingestão
  REST existirem (`relay-saas-sync-http-v1.md` já documenta `POST
  /v1/sync/operations`, `GET /v1/sync/cursor`, `GET /v1/sync/snapshot` como
  lacunas — "nenhuma destas rotas existe hoje").

O instante usado para a data civil de São Paulo é o do fechamento original
registrado pelo dispositivo, não o do sync (mantido). O sync registra qual
regra foi aplicada localmente (nível e valor, quando havia) para permitir
reconciliação — depende da codificação de snapshot acima, ainda não
definida. Hoje o `relay/src/queue.rs` (validação de `CashClose`) não
carrega estado de política — **limitação declarada**: a aplicação offline
completa da tolerância é trabalho de relay ainda não feito; o contrato e o
guia devem declarar essa limitação explicitamente, e a prova ponta a ponta
fica pendente, fora desta fatia documental. Esta fatia só prova o
comportamento do servidor assumindo que o estado pós-sync já chegou
correto ao PostgreSQL (fixtures SQL simulando esse estado), nunca a
sincronização real.

**D5.2 — RBAC detalhado, corrigido após re-revisão (17/12/2026) (parecer
P2.3).** `POST`/`PATCH /v1/finance/cash-tolerances` exigem
`finance:configure_cash_tolerance` diretamente (não combinado com
`finance:write`); `GET` exige apenas `finance:read`. **Correção:** o padrão
estático de `payment-thresholds` (`production_http.go`, `Permission: ...`
fixo na rota) **não serve aqui** — ele resolve a permissão só contra
`principal.CompanyID` (empresa ativa da sessão), confirmado em
`internal/platform/auth/middleware.go` (`EffectiveGate`); copiado
literalmente, bloquearia um usuário com grant só na empresa B de configurar
tolerância para B enquanto A está ativa na sessão — cenário que o próprio
desenho exige suportar. A checagem usa, em vez da rota estática, o
mecanismo já existente de alvo explícito: `AllowsEffectiveForCompany(ctx,
principal, auth.PermissionFinanceConfigureCashTolerance, targetCompanyID)`
(`internal/platform/auth/effective_permission.go`) quando a operação tem
uma empresa-alvo (ponto ou `company_id` do corpo/filtro), e
`AllowsEffectiveWithoutCompany(...)` para o nível tenant
(`company_id IS NULL`) — mesmo mecanismo citado em D5.1-RBAC original,
já usado por outras rotas com empresa no caminho (ex.: cadastro de filial,
issue #260-A), em vez de inventar uma primitiva nova. Configurar o nível
tenant exige `record_scope=all` **com empresa efetiva nula** — não basta
ter a flag `all` em algum grant: pela resolução de
`ListEffectivePermissions` (`COALESCE(gp.company_id, ug.company_id)`), um
grant `all` concedido através de um grupo ao qual o usuário está vinculado
apenas numa empresa específica fica **restrito a essa empresa**, não é
tenant-global. **Mecanismo do passo 1 — "ausência da ação", corrigido após segunda
re-revisão (parecer P2.3).** Nem `AllowsEffectiveWithoutCompany` (só
concessões genuinamente globais, `company_id IS NULL`) nem
`ListEffectivePermissions` (filtra pela empresa recebida como parâmetro,
`internal/modules/identity/permissions.go#L191`) respondem "o usuário tem
`finance:configure_cash_tolerance` em **alguma** empresa do tenant" sem
cair de volta em "só a empresa ativa" — o que a primeira re-revisão já
havia rejeitado como errado. O repositório já tem o padrão certo para
responder isso, só que para outro fim: `hasAnyEffectivePermission`
(`internal/modules/identity/permissions.go#L146`), usado hoje por
`HasAnyEffectivePermission`/`HasAnyEffectivePermissionInCompany` no login,
passa `companyID *uuid.UUID` para a consulta SQL, e quando é `nil` a
cláusula `($3::uuid IS NULL OR ug.company_id IS NULL OR ug.company_id = $3)`
vira verdadeira incondicionalmente — ou seja, com `companyID = nil` a
consulta já responde "tem a permissão em qualquer vínculo, global ou de
empresa específica", sem se restringir à empresa ativa nem só às
concessões globais. A diferença: `hasAnyEffectivePermission` hoje ignora
`module_code`/`action` (responde "tem alguma permissão", usado só para a
mensagem genérica do login); o passo 1 precisa da mesma forma de consulta,
mas filtrada por `module_code`/`action` específicos
(`finance`/`configure_cash_tolerance`) — uma nova função no mesmo padrão
(`hasEffectivePermissionAnywhere(ctx, tenantID, userID, moduleCode,
action)`, reaproveitando a forma de `ResolveEffectivePermission` com o
parâmetro de empresa passado como `NULL` em vez de `$3`), nunca reabrindo
`ListEffectivePermissions` para aceitar `companyID` nulo (isso mudaria a
semântica de uma função já usada em outro lugar com outro contrato). Esse
resultado é só a resposta de "existe em algum lugar" — nunca autoriza a
operação por si; a autorização efetiva para o alvo específico (ponto ou
empresa do corpo/filtro) continua exclusivamente via
`AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany` no passo 3.

**Ajuste de escopo na consulta de descoberta, fechado após terceira
re-revisão (17/12/2026).** Passar `companyID = nil` para a cláusula de
`hasAnyEffectivePermission` como está (`($3::uuid IS NULL OR ug.company_id
IS NULL OR ug.company_id = $3)`) neutraliza **só** o filtro do lado do
vínculo (`ug.company_id`) — se a consulta nova filtrar apenas por
`module_code`/`action` sem repetir a mesma restrição do lado da concessão
(`gp.company_id`) e **sem preservar a junção entre as duas linhas**, ela
passaria a contar como "existe em algum lugar" uma combinação que não é
um grant válido em empresa nenhuma: vínculo do usuário num grupo ativo em
A **e**, separadamente, uma concessão da ação em B para um grupo
diferente — nenhuma linha única cobre as duas condições ao mesmo tempo,
mas a consulta sem a junção certa contaria ambas como "achou". A consulta
de `hasEffectivePermissionAnywhere` precisa manter a mesma junção que
`ListEffectivePermissions` usa (`COALESCE(gp.company_id, ug.company_id)`
como a empresa efetiva **da mesma linha** vínculo×concessão), só
removendo o filtro externo por uma empresa específica — nunca separando
vínculo e concessão em subconsultas independentes. **`record_scope`:**
a consulta de descoberta não pode contar como "existe" uma linha cujo
`record_scope` o autorizador por alvo não admite — hoje
`AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany` falham
fechado (`ErrRecordScopeUnsupported`) para `RecordScopeOwn`; a descoberta
deve aplicar o mesmo filtro (excluir `own` do universo "existe em algum
lugar"), senão o passo 1 responderia "existe" para um grant que o passo 3
rejeitaria sempre — inconsistência entre os dois passos, não só
imprecisão.

**Igualdade dentro da mesma linha, fechada após quarta re-revisão
(17/12/2026).** Manter a junção e calcular
`COALESCE(gp.company_id, ug.company_id)` **projeta** uma empresa efetiva,
mas não **prova** que os dois lados não nulos da mesma linha são
compatíveis entre si. Caso que a projeção sozinha deixa passar: o usuário
tem vínculo (`ug.company_id = A`) com um grupo **G**, e esse mesmo grupo
**G** concede a ação só em `gp.company_id = B` (A ≠ B, ambos não nulos).
A linha existe (o `JOIN` casa), e `COALESCE(gp.company_id, ug.company_id)`
projeta `B` — mas essa combinação não é um grant válido em empresa
nenhuma: o vínculo só vale em A, a concessão só vale em B, e nenhuma
empresa satisfaz as duas restrições ao mesmo tempo. Com `companyID = nil`
(descoberta sem alvo), a cláusula atual
`($3::uuid IS NULL OR ug.company_id IS NULL OR ug.company_id = $3)` e sua
irmã do lado de `gp.company_id` ficam **ambas** incondicionalmente
verdadeiras — nenhuma delas compara `ug.company_id` com `gp.company_id`
entre si, então essa linha A×B seria contada como "existe" indevidamente.
**Correção:** a consulta de `hasEffectivePermissionAnywhere` exige, além
da junção por `group_id`, que os dois lados da mesma linha sejam
compatíveis: `(gp.company_id IS NULL OR ug.company_id IS NULL OR
gp.company_id = ug.company_id)` — concede quando pelo menos um lado é
global, ou quando os dois lados específicos são a mesma empresa; nunca
quando os dois são específicos e divergem. Esse é o filtro que falta,
somado aos já descritos (junção preservada, `record_scope<>own`). Casos
a provar: mesmo grupo com vínculo em A e concessão em B (não deve
contar); um lado global, o outro específico (deve contar, na empresa
específica); os dois globais (deve contar, nível tenant); vínculo em A
**sem** concessão da ação em empresa nenhuma, e concessão da ação em B
**sem** vínculo do usuário em B (nenhum dos dois conta como "existe");
grant em B com A ativa na sessão (conta, autoriza operar em B, passo 3
decide); `own` isolado (não conta, já coberto acima); `GET` sem permissão
de configuração (nenhum dos dois passos é avaliado, já coberto acima).

Ordem de verificação de erro (sempre nesta ordem):

1. ausência da ação em qualquer empresa/vínculo do tenant (checagem acima),
   ou operação de nível tenant sem `all` com empresa efetiva nula → `403
   PERMISSION_DENIED`;
2. referência (ponto/empresa) inexistente **ou** fora do escopo visível do
   usuário → `404 FINANCE_REFERENCE_NOT_FOUND` uniforme (não distingue
   "não existe" de "existe mas você não vê", para não vazar existência);
3. referência visível mas sem grant de configuração para aquela empresa
   específica (via `AllowsEffectiveForCompany`/`AllowsEffectiveWithoutCompany`)
   → `403 PERMISSION_DENIED`;
4. só então qualquer divergência de negócio (ex.: ponto pertence a empresa
   diferente da informada) → `409`.

Visibilidade (passo 2) é sempre validada **antes** de qualquer erro de
divergência de empresa ou de grant específico. **Quando ponto e empresa são
informados juntos, as duas referências são validadas** (existência +
visibilidade de cada uma, depois consistência ponto×empresa) — isso vale
também para o `GET` (prévia de resolução efetiva), não só para
`POST`/`PATCH`: hoje o desenho só descrevia a derivação automática da
empresa a partir do ponto; com os dois informados, ambos devem ser
checados. **Exceção do `GET`, corrigida (parecer P2.3): omite tanto o
passo 1 quanto o passo 3** — basta `finance:read`; nenhuma checagem de
`finance:configure_cash_tolerance` ocorre em nenhum momento da leitura
(nem "existe em algum lugar", nem "existe para esta empresa específica").
A versão anterior deste texto só excluía o passo 1 para o `GET`, deixando
o passo 3 implicitamente exigindo o grant de configuração para ler — o que
contradizia o próprio adendo do desenho ("`GET` funciona independente de
ter a permissão de configurar"). Casos a provar na fatia Go: usuário
global; usuário restrito a empresas A+B; usuário com grant só em B operando
(inclusive `GET`) com empresa A ativa na sessão; `all` restrito por vínculo
de grupo (grant `all` mas vínculo só na empresa B); leitura sem permissão
de configurar, em qualquer empresa (prova de que o passo 3 não é avaliado
no `GET`); escrita genérica (`finance:write`) sem
`finance:configure_cash_tolerance`; tenant externo (outro `tenant_id`);
ponto e empresa informados juntos, um visível e outro não; existência da
ação só em empresa diferente da do corpo (passo 1 passa, passo 3 bloqueia).

**D4.3 — RLS e constraints (parecer P2.4).** RLS em `finance.cash_tolerance`
filtra **apenas por tenant** (como todo o módulo) — nunca por
`app.company_id`, porque isso quebraria leituras legítimas de escopo
multi-empresa (usuário com grant em duas empresas, "A+B"). O filtro pelo
escopo financeiro do usuário (quais empresas ele pode ver) é feito
explicitamente na camada Go antes de listar/resolver, incluindo o fallback
ao nível tenant quando aplicável — nunca delegado à RLS. No fechamento,
`company_id`/`point_id` usados na resolução vêm sempre da sessão/lote já
autorizado (derivados no servidor), nunca de parâmetro enviado pelo
chamador. Demais constraints formalizadas: FKs compostas
`(tenant_id, company_id)` → `company(tenant_id, id)` e
`(tenant_id, point_id)` → `cash_point(tenant_id, id)`; `CHECK` de
valor monetário válido (`amount >= 0`); UUID zero
(`00000000-0000-0000-0000-000000000000`) reservado como sentinela do
`COALESCE` do `EXCLUDE` (D2) e nunca um `company_id`/`point_id` real; grant
de `UPDATE` em `cash_tolerance` restrito às colunas de encerramento
(`valid_to`), `version` e timestamp — nunca `amount`/`scope`/`company_id`/
`point_id` (mudança de valor é sempre linha nova, nunca edição).
**Correção (parecer P2.4):** a migração 0062 já concede hoje
`GRANT SELECT, INSERT, UPDATE ON finance.cash_tolerance TO amparius_app`
sem nenhuma restrição de coluna (confirmado lendo a migração); grants são
aditivos — uma futura migração que só faça
`GRANT UPDATE (valid_to, version, updated_at) ON finance.cash_tolerance
TO amparius_app` **não restringe nada**, porque o grant amplo de 0062
continua valendo. A migração que introduz a restrição precisa primeiro
`REVOKE UPDATE ON finance.cash_tolerance FROM amparius_app;` e só então
conceder o `GRANT UPDATE (valid_to, version, updated_at) ...` — essa
sequência (`REVOKE` amplo → `GRANT` por coluna) é obrigatória e deve
constar explicitamente no texto da migração, não só na intenção. O
`EXCLUDE` (D2) usa limites inclusivos (`'[]'`) e normaliza ausência de
`valid_to` como `'infinity'`; violação mapeia `23P01` para
`409 CASH_TOLERANCE_OVERLAP` pelo nome da constraint. DER (`docs/data/DER.md`)
registra as mesmas FKs e invariantes. ACs de banco com `amparius_app` e RLS
ativa: empresa/ponto de outro tenant recusado; ponto `legacy` (sem
empresa) recusado; cruzamento ponto × empresa inválido recusado (D3); duas
criações simultâneas na mesma janela resultam em exatamente uma vencedora
(`23P01` na segunda); níveis distintos (ponto, empresa, tenant) coexistindo
são aceitos; último dia de vigência de uma linha e primeiro dia da linha
seguinte não têm interseção (bordas inclusivas corretas).

**D5.3 — contrato executável de manutenção (parecer P2.5).** Formaliza o
`POST`/`PATCH /v1/finance/cash-tolerances`: representação de lista e de
item individual com `id`, `scope`, `company_id`/`point_id` (quando
aplicável), `amount_cents`, `valid_from`, `valid_to` (nulo = sem fim),
`version`; `POST` responde `201` com `id` e `version`; `PATCH` responde
`200`; validação de data civil (sem hora) e de centavos (inteiro
não-negativo); ausência de `valid_to` é representação válida de "sem fim
definido"; operação que não muda nada é *no-op* — não grava nova linha nem
evento de auditoria; resultados de listagem ordenados por `scope,
company_id, point_id, valid_from DESC`. **Envelope único, corrigido após segunda re-revisão (parecer P2.5)** — a
versão anterior deste texto contradizia o adendo (`finance-cash-sessions-
v2.md`) e a AC-276-11, que já tratavam `scope` como um **acréscimo** à
listagem, não como troca de formato. Fica assim, definitivamente:

```json
{
  "items": [ { "id", "scope", "company_id", "point_id", "amount_cents",
               "valid_from", "valid_to", "version" } ],
  "effective": { "amount_cents", "level" } | null
}
```

`items` é **sempre** a listagem de linhas brutas filtradas (presente
mesmo quando `scope` é informado — nunca omitida em favor da prévia).
`effective` só existe (não-nulo) quando `scope` é informado; é `null` na
listagem simples. Filtros (`point_id`/`company_id`/`scope`) se aplicam a
`items`; `on_date`, quando presente, filtra **também** `items` (restringe
a quais linhas aparecem — as vigentes naquela data; cada linha retornada
continua sendo o registro bruto, não alterado) **e** participa da
resolução de `effective` (ponto→empresa→tenant na data informada). Sem
`on_date`, a resolução de `effective` e o filtro de `items` usam a data
civil de São Paulo no instante da chamada (mesmo default do fechamento,
D4). Quando a prévia cai para um nível mais amplo (ex.: ponto informado
sem regra própria, resolve por empresa), `effective.level` reflete o
nível que realmente respondeu (`point|company|tenant|none`) — os filtros
de `point_id`/`company_id` continuam restringindo `items` ao ponto/empresa
pedidos, mesmo que `effective` tenha resolvido num nível acima; os dois
campos não precisam concordar em nível, e isso não é erro.

`POST` responde `201` com o item criado completo (`id`, `scope`,
`company_id`, `point_id`, `amount_cents`, `valid_from`, `valid_to`,
`version`) — o mesmo formato de item usado em `items` acima, nunca um
subconjunto. `PATCH` responde `200` com o mesmo item completo, já com
`valid_to` atualizado e `version` incrementada — nunca um corpo vazio ou
só com os campos alterados. `PATCH` só **encurta** a vigência de uma linha
existente (define `valid_to`) — nunca edita `amount`/`scope`/`company_id`/
`point_id` de uma linha já criada; linha sem fim definido
(`valid_to = NULL`) é representada como `valid_to: null` tanto na leitura
quanto no corpo de `PATCH` enviado (campo omitido no corpo do `PATCH`
significa "não alterar", nunca "limpar para null" — limpar não é uma
operação suportada, só definir um fim mais próximo). **Ordem de validação
do `PATCH` (P2.5):** `expected_version` é conferido **depois** da
visibilidade/grant (mesma ordem de erro de D5.2: ação/tenant → visibilidade
uniforme → grant específico) e **antes** de qualquer validação de
`valid_to` — assim, um conflito de versão nunca é mascarado por um erro de
intervalo gerado a partir de dado desatualizado no cliente.
`expected_version` divergente → `409 VERSION_CONFLICT`; `valid_to` fora de
`[valid_from, valid_to atual]` → `400 VALIDATION_ERROR`. **Tabela única,
fechada após quarta re-revisão:** o comportamento completo do `PATCH` —
campo omitido, `null` explícito sobre linha aberta/encerrada, mesma data,
data que encurta, data que estende, cruzado com versão válida/obsoleta —
está consolidado numa única tabela em
`finance-cash-sessions-v2.md` ("Tabela única de comportamento do
`PATCH`"), que este ADR referencia em vez de repetir prosa divergente;
a regra central: `expected_version` é checado **antes** de qualquer
validação de `valid_to`, exceto a exceção explícita de no-op quando o
`valid_to` enviado já é idêntico ao vigente (incluindo `null = null`),
caso em que `200` no-op vale **mesmo com versão obsoleta** — o resultado
desejado já foi alcançado por outra escrita concorrente, não há conflito
real. Fora dessa exceção, versão obsoleta sempre vence com `409
VERSION_CONFLICT`, mesmo quando o corpo também violaria uma regra de
intervalo (reabrir, estender). Uma linha de
substituição (`POST` novo) deve começar no dia seguinte ao `valid_to`
(inclusivo) da linha anterior para não colidir no `EXCLUDE`. No intervalo
entre o fim de uma linha e um `POST` posterior (se houver lacuna), a
resolução cai para o próximo nível (empresa/tenant/zero, D1) — documentado
como efeito esperado, não erro. **Recuperação após resposta incerta
(timeout, conexão perdida) em qualquer escrita, corrigida após quarta
re-revisão:** o contrato não tem filtro de intervalo nem `GET .../{id}` —
repetir a listagem (`GET /v1/finance/cash-tolerances`) com `on_date`
igual ao `valid_from`/`valid_to` que a própria escrita conhece (não
limitado a "hoje") localiza a linha futura ou recém-encerrada; a
confirmação final é por dado da linha (`id`, `amount_cents`, datas,
`version`), não só por ela aparecer na listagem padrão sem `on_date`; se
a criação da linha de substituição falhar após um `PATCH` que já encurtou
a anterior, a recuperação é tentar o `POST` novamente — a linha antiga
encurtada permanece válida, sem necessidade de desfazer o `PATCH`. **No-op
do `PATCH` (P2.5):** quando o `valid_to` enviado é igual ao já vigente
(incluindo `null = null` numa linha aberta), não há mudança — nenhuma
nova `version`, nenhum evento de auditoria, resposta `200` com o item
inalterado (idêntico ao estado antes da chamada), **mesmo com
`expected_version` obsoleta** (única exceção à ordem geral acima).
`valid_to: null` explícito sobre linha **encerrada** (tentando reabrir)
nunca é no-op: é rejeitado com `400 VALIDATION_ERROR` quando a versão
bate, e com `409 VERSION_CONFLICT` quando não bate — a exceção de no-op
não se aplica aqui porque o estado pedido (reabrir) nunca é "já
alcançado". Mutação
e auditoria (`audit.AppendTx`, D7) ocorrem na mesma transação
(`WithTenantTx`) com ator, recurso, escopo, valor antigo/novo e datas
antigo/novo, e retenção padrão do módulo; ACs: rollback da mutação quando
a gravação de auditoria falha, tanto no `POST` quanto no `PATCH`;
concorrência de `PATCH` resolvida por `version` (mesmo padrão de
`VERSION_CONFLICT` do restante do módulo); nenhum evento de auditoria é
gravado para uma operação *no-op*.

**D7 — sem novo evento de domínio.** A criação/encerramento de tolerância
grava auditoria (`audit.AppendTx`, mesmo padrão de `#275`/`bank_account`),
não evento versionado de outbox — é configuração interna, não fato de
negócio replicável a outros sistemas (mesmo tratamento que
`payment_threshold`, que também não publica evento).

## Consequências

- `finance.cash_tolerance` ganha duas colunas e um `EXCLUDE` mais largo;
  linhas existentes continuam válidas sem tocar dado (D6).
- `resolveCashToleranceCents` muda de assinatura (dois parâmetros novos);
  todos os chamadores (`CloseCashSession`, `CloseCashBatch`) são ajustados na
  fatia Go.
- Nova permissão `finance:configure_cash_tolerance` precisa de seed (migração
  separada, mesmo padrão de `migrations/0064`/`0070`), e checagem de `all`
  vs. por empresa no handler, igual a `paymentThresholdScope`.
- Contrato `docs/contracts/finance-cash-sessions-v2.md` ganha rotas de
  tolerância (`GET/POST/PATCH /v1/finance/cash-tolerances`) e os erros
  `409 CASH_TOLERANCE_OVERLAP`, `409 VERSION_CONFLICT`, `403
  PERMISSION_DENIED`, `404 FINANCE_REFERENCE_NOT_FOUND`.
- `deploy/staging/Caddyfile` precisa das novas rotas na allowlist
  (`@finance_list`/`@finance_create`/`@finance_patch`), igual ao padrão de
  `payment-thresholds`.
- O frontend ganha uma tela de manutenção (ainda sem tela hoje — só testes
  inserem direto no banco) e os fechamentos de sessão/lote passam a exibir o
  limite aplicado (qual nível venceu), para o operador entender por que foi
  ou não para aprovação.
- Não migra ADR 0058 §6.1 propriamente — **estende** a regra de resolução ali
  descrita; o ADR 0058 continua a referência de D6/L11 (lote reaproveita a
  mesma tabela), e este ADR 0068 formaliza a granularidade nova sem revisar
  o texto do 0058 (edição de ADR aprovado é tratada como novo documento,
  mesmo padrão de #273/#275).

## Pendências

Nenhuma pendência de desenho em aberto nesta rodada — as 4 anteriores foram
fechadas acima ("Pendências fechadas"). Pendências de **implementação**
(fora do escopo documental): migração de banco (coluna `performed_by`,
colunas `company_id`/`point_id`, `EXCLUDE` novo, triggers, FKs/CHECKs, seed
de permissão), mudança de assinatura Go, rotas HTTP, allowlist do Caddy,
tela de frontend, e a prova end-to-end do relay para D4.2 — todas aguardam
autorização de implementação (fora do "sem código/commit" desta tarefa).
