# #273 — FIN-UI-14: Centro de custo — jornada web e trilha de reclassificação

Status: **desenho revisado (v4) para nova revisão do Analista**, 16/12/2026.
Revisão v1 recebeu 4 pontos de correção (§0); v2 recebeu mais 1 bloqueio P1
(2 pontos) + 1 P2 (§0b); v3 (função `SECURITY DEFINER` + relaxamento de
`normalizeEntry`) recebeu 3 novos P1 do Analista e foi **abandonada**: a v4
elimina a causa dos três simplificando a regra de negócio (decisão de
Ronaldo via Líder, 16/12/2026) — ver §0c. Depende de #272 (concluída e
homologada em hml). Base: #147/PR #150 (backend de reclassificação já
implementado e testado), ADR 0054 (centro de custo por CNPJ), ADR 0058,
migrations `0047` (`finance.cost_center` + trigger de empresa), `0054`
(reclassificação auditada), `0073`/`0074` (`finance_scope`,
`user_finance_company`, abandono da RLS por `app.company_id` no Caixa),
`0079` (`finance.category`), `internal/platform/auth/middleware.go`
(`principal.CompanyID` → `db.WithCompany` por requisição),
`internal/modules/finance/cash_session.go` (padrão `appUserNames` de
resolução de nome via Identity), docs/design/financeiro-272-categorias-gerenciais.md,
docs/contracts/finance-titles-payments-v1.md.

Nenhum código, migração ou guia é alterado nesta entrega — só desenho. A
redação da ADR fica para o Analista/Engenheiro Go.

## 0. O que mudou desde a v1 (resumo dos 4 pontos)

1. **Abandonada a migração de RLS de `finance.cost_center`.** A v1 propunha
   trocar a RLS de `finance.cost_center` para tenant-only (padrão `0074`/
   `0079`) para permitir listagem cross-empresa em uma só chamada. Investigando
   o código real (não só o desenho), a leitura por empresa sob a RLS **atual**
   (tenant **E** `app.company_id`) é viável e mais simples: como centro de
   custo nunca é "global" (sempre amarrado a um CNPJ, ADR 0054 §1) e a tela
   que precisa da lista (Nova conta) **já opera dentro de uma empresa
   escolhida**, não existe caso de uso real de listar centros de *várias*
   empresas numa única resposta. A v2 torna `company_id` **obrigatório** na
   listagem (não mais opcional) e reaproveita a RLS existente via
   `db.WithCompany`, exatamente como `getCashFlow` já faz
   (`production_http.go:369-385`). **Nenhuma migração de RLS, nenhum ADR
   sobre RLS.** Isso também elimina o problema de paginação instável de
   fan-out que o Analista apontou: uma chamada, uma empresa, uma RLS, uma
   paginação — sem *merge* em memória.
2. **A fronteira de empresa nas escritas não estava garantida — e a correção
   da v2 estava incompleta.** Correção do fato registrado na v1: `title.company_id`
   vem do **principal autenticado** na criação (`production_http.go:159-161`,
   `item.CompanyID = principal.CompanyID`; nunca do corpo — regra L7/AGENTS.md),
   é gravado uma única vez e nunca muda depois (nenhum endpoint altera a
   empresa de um título existente). O trigger
   `finance.assert_cost_center_company()` (`migrations/0047:93-110`) compara
   o centro contra `current_setting('app.company_id')` — a empresa **ativa da
   sessão atual**, fixada por requisição em `middleware.go:146-147` a partir
   de `principal.CompanyID` — em vez de `NEW.company_id`, a empresa **com que
   o título foi criado**. Isso é incoerente sempre que a sessão ativa (A) é
   diferente da empresa do próprio título (B): um usuário global ativo em A,
   ao reclassificar um título de B para um centro **da própria B** (o caso
   legítimo e corrigível), é barrado, porque o trigger só consegue enxergar
   centros de A sob a RLS. A v2 corrigiu a *comparação* (`NEW.company_id` em
   vez de `current_setting`) mas não corrigiu a *visibilidade*: a consulta do
   trigger continua rodando sob a RLS vigente de `finance.cost_center`
   (tenant **e** empresa da sessão), então mesmo comparando contra
   `NEW.company_id=B` a consulta nunca retorna a linha de B enquanto a sessão
   estiver em A — o `NOT EXISTS` do trigger sempre dispara, inclusive para o
   caso correto. §1 fecha isso com uma função auxiliar `SECURITY DEFINER`
   (bypassa a RLS deliberadamente, com filtro explícito de tenant no corpo —
   mesmo padrão de visibilidade elevada e auditável já usado para checagens de
   integridade cross-tenant/cross-empresa em outras partes do projeto),
   usada tanto pelo trigger quanto pela checagem redundante do `Repository`,
   e especifica separadamente como a auditoria registra a empresa do título
   (não a da sessão) sem conflitar com o ator autenticado.
3. **Contrato de listagem alinhado a `requireFinanceVisibility`.** A v1
   prometia `403` para `company_id` fora do escopo; o padrão real do projeto
   (`cash_scope.go:27-38`, documentado) é `404` — fora do escopo é tratado
   como inexistente (opaco), e `403` fica reservado para checagens de
   coerência entre referências (ex.: a nova checagem de empresa do título em
   §1). §2 agora segue essa distinção explicitamente.
4. **Resolução de nomes sem cruzar fronteira de módulo e sem exigir
   `identity.user:read`.** A v1 sugeria `JOIN identity.company` direto em
   SQL do Finance e delegava a resolução de ator à UI via "endpoint de
   usuários" (que exige outra permissão). §2 e §4 agora usam o padrão já
   comprovado em `cash_session.go:333-360` (`appUserNames`/resolver público
   injetado, chamado fora da transação do Finance) — nome de empresa via novo
   `CompanyNameResolver` (mesmo molde de `AppUserNameResolver`), nome de ator
   via o resolver de usuário **já existente** reaproveitado (não via rota
   HTTP de Identity, então `finance:read` sozinho basta).

## 0b. O que muda nesta revisão (v3) — 2º parecer do Analista

1. **PATCH e auditoria discordavam da empresa do título.** A v2 comparava
   `NEW.company_id`, mas a consulta do trigger continua sob a RLS da sessão
   (tenant+empresa ativa) — nunca enxerga o centro da empresa certa quando a
   sessão ativa é outra. Fechado em §1.2 com uma função
   `finance.cost_center_company_of()` `SECURITY DEFINER` (visibilidade
   elevada e explícita, só para esta checagem de integridade, nunca para
   leitura de dados financeiros) usada pelo trigger **e** pela checagem
   redundante do `Repository`; a escrita em si roda sob `db.WithCompany`
   trocado para a empresa do título (não a da sessão); a auditoria passa a
   registrar `CompanyID` do título via um parâmetro explícito de
   `audit.Entry`, com `normalizeEntry` (`audit.go:192-199`) deixando de
   exigir que a empresa do registro bata com `principal.CompanyID` da sessão
   quando o chamador já provou a visibilidade da empresa-alvo por outra via
   (`requireTitleScope`) — o ator (`ActorUserID`) nunca muda, só a empresa do
   recurso auditado.
2. **A mesma fronteira valia só para a escrita, não para as leituras.** A
   projeção de `cost_center_name` no título e o lookup de nomes no histórico
   (§3, §4) herdavam a empresa ativa da sessão e não resolviam nomes de
   centro de uma empresa diferente — mesmo problema de visibilidade do item
   1, do lado da leitura. Fechado reaproveitando a mesma função `SECURITY
   DEFINER` do item 1 (ela já devolve nome/status, não só a empresa) para
   essas duas projeções; a existência da empresa dentro do tenant (não só
   "no escopo") passa a ser verificada via o módulo Identity antes da
   listagem, porque `requireFinanceCompany` com escopo global aceita
   qualquer UUID e sozinho não garante o `404` prometido para CNPJ
   inexistente. O PATCH passa a distinguir explicitamente, via a mesma
   função: `null` (centro não existe no tenant) → `404`; empresa divergente
   → `403`.
3. **Migration vs. runtime, e dados já incoerentes.** A função `SECURITY
   DEFINER` é criada pelo papel de migration (dono/`BYPASSRLS`), mas
   executada como `amparius_app` (via `GRANT EXECUTE`) — precisa de teste de
   aceite separado provando o comportamento como `amparius_app` sem
   `BYPASSRLS`, não só sob o papel de migration durante o `goose up`.
   Adicionado um preflight **somente leitura** (relatório, sem correção
   automática) que usa a mesma função para listar títulos cujo centro atual
   já diverge da empresa do título — dado herdado do bug antigo, nunca
   apagado ou corrigido silenciosamente; fica para revisão manual do
   Analista/Testador, fora do escopo de `0081`.

## 0c. O que muda nesta revisão (v4) — decisão de negócio elimina os 3 P1 da v3

O Analista bloqueou a v3 com 3 P1: (i) função `SECURITY DEFINER` é
visibilidade elevada nova, superfície de revisão de segurança própria; (ii)
a escrita cross-empresa não checava `finance:write` **na empresa-alvo**
especificamente, só a empresa do título via `requireTitleScope` (visibilidade,
não permissão de escrita); (iii) relaxar `audit.normalizeEntry` muda uma
invariante de segurança usada pelo projeto inteiro, não só por esta fatia.

Decisão de Ronaldo (via Líder, 16/12/2026): **não haverá reclassificação
cross-empresa com empresa ativa diferente da empresa do título.** Isso
elimina os 3 P1 pela raiz, não os mitiga:

1. **Sem função `SECURITY DEFINER`.** Como a escrita só é aceita quando
   `app.company_id` da sessão já é a empresa do título, a RLS natural de
   `finance.cost_center` (tenant+empresa, inalterada) já enxerga o centro
   certo sem qualquer bypass. `0081` fica só com a correção de comparação do
   trigger (`NEW.company_id` em vez de `current_setting`) como defesa
   redundante — nunca precisa ver uma linha de empresa diferente da sessão,
   porque essa situação agora é recusada antes de chegar ao banco.
2. **Sem checagem de permissão na empresa-alvo para a escrita.** Não existe
   mais "empresa-alvo diferente da sessão" no caminho de escrita — a
   empresa-alvo **é** a empresa ativa, então o `finance:write` já resolvido
   pelo middleware para a sessão é, por construção, o `finance:write` da
   empresa certa. Nenhuma chamada nova a `AllowsEffectiveForCompany` é
   necessária na escrita.
3. **Sem relaxar `audit.normalizeEntry`.** `db.WithCompany` nunca muda
   durante a escrita — continua sendo a empresa da sessão, que agora é
   sempre igual à empresa do título por construção. `principal.CompanyID`
   e a empresa gravada no `audit.log` coincidem sempre; a invariante atual
   de `normalizeEntry` (`audit.go:192-199`) permanece **intocada**, para
   esta fatia e para o resto do sistema.

A leitura (cost-center-name na projeção do título e no histórico) continua
podendo cruzar empresas — um usuário global lendo um título de outra
empresa é um caso de uso real e já suportado em outras telas — mas usa
`AllowsEffectiveForCompany` (já existe, `effective_permission.go:138`) para
confirmar `finance:read` **na empresa do título** antes de abrir uma
transação de leitura com `db.WithCompany(ctx, título.company_id)` só para
aquela resolução, sem qualquer privilégio elevado de banco.

### Escopo das rotas da fatia A

`GET /v1/finance/cost-centers` e `PATCH /v1/finance/titles/{id}/cost-center`
resolvem o escopo na entrada e verificam a visibilidade do alvo no Financeiro.
Assim, escopo vazio ou alvo invisível devolve o mesmo 404. As demais rotas
mantêm a checagem de empresa ativa no middleware. Um título legado com
`company_id = null` não recebe centro, retorna rótulos nulos e, quando
visível, responde `409 FINANCE_COMPANY_MISMATCH` ao PATCH.

## 1. Fronteira de empresa nas escritas (correção, não migração de RLS)

### 1.1 Regra de negócio (v4): reclassificar exige empresa ativa = empresa do título

Decisão de Ronaldo: o `PATCH` só é aceito quando `app.company_id` da sessão
(a empresa ativa agora) é igual a `title.company_id` (gravado na criação,
`production_http.go:159-161`, imutável depois). Divergência é recusada
**antes** de tocar o banco — nenhuma troca de `ctx`, nenhum bypass de RLS.

- `internal/modules/finance/repository.go:647-700`
  (`ReclassifyTitleCostCenter`): logo após `requireTitleScope`, nova
  checagem `if title.CompanyID != currentCompanyID(ctx) { return
  ErrFinanceCompanyMismatch }` — `currentCompanyID` lê o mesmo
  `db.CompanyFromContext` já usado pela RLS, sem consulta extra.
  `CreateTitle` não precisa dessa checagem: `title.CompanyID` já vem do
  `principal.CompanyID` da própria chamada (`production_http.go:159-161`),
  então criação e sessão ativa sempre coincidem por construção.
- `migrations/0047_finance_cost_center_company.sql:93-110`: o trigger
  `assert_cost_center_company()` passa a comparar `NEW.company_id` em vez
  de depender implicitamente de `current_setting`, como **defesa
  redundante** (migration `0081`, só isso) — mas nunca precisa enxergar uma
  linha de empresa diferente da sessão ativa, porque a checagem do item
  acima já bloqueia essa situação antes do `UPDATE`/`INSERT` ser emitido.
  Sem função `SECURITY DEFINER`, sem bypass de RLS.
- `internal/platform/audit/audit.go:192-199` (`normalizeEntry`): **sem
  nenhuma mudança.** Como a escrita só ocorre com `app.company_id` da sessão
  == empresa do título, `principal.CompanyID` e a empresa gravada no
  `audit.log` são sempre a mesma — a invariante atual já vale.

### 1.2 Erro de contrato e orientação de UI

Novo código: **`409 FINANCE_COMPANY_MISMATCH`** (não `403`) — é um conflito
de estado da sessão em relação ao recurso (precisa trocar a empresa ativa
para prosseguir, uma ação que o próprio usuário pode tomar), não uma
negação de permissão nem um alvo invisível; `409` já é o vocabulário usado
pelo contrato para "não pode prosseguir neste estado, mas o recurso existe e
é visível" (`VERSION_CONFLICT`, `IDEMPOTENCY_CONFLICT`, `TITLE_CANCELLED`
de categoria). Corpo do erro inclui `company_id` do título, para a UI já
montar a troca de empresa sem nova chamada.

UI (`TitleCostCenter.jsx`, §8.4): ao receber `409
FINANCE_COMPANY_MISMATCH`, o diálogo de reclassificação não mostra erro
genérico — mostra mensagem orientando trocar a empresa ativa para a empresa
do título (usando o seletor de empresa já existente na navegação) e fecha
o diálogo sem alterar nada; o botão "Reclassificar" fica habilitado sempre
que o usuário tem `finance:write`, e só o `submit` revela o mismatch (não é
viável nem necessário desabilitar o botão preventivamente, pois a UI não
mantém um cache confiável de "empresa de cada título" fora da tela de
detalhe, que já mostra a empresa do título ao lado do valor).

### 1.3 Aceite

1. **Usuário global ativo em A não modifica título de B:** `PATCH` recusado
   com `409 FINANCE_COMPANY_MISMATCH`; título e `audit.log` permanecem
   inalterados (nenhuma linha nova).
2. **Ativo em B com `finance:write` em B modifica título de B:** `200`,
   exatamente uma linha nova em `audit.log` com `company_id = B` e
   `actor_user_id` do usuário autenticado — sem exceção em
   `normalizeEntry`, sem checagem adicional de permissão por empresa (a
   permissão da sessão já é a da empresa certa).
3. **Centro de destino invisível ou inexistente:** ambos retornam o mesmo
   `404 FINANCE_REFERENCE_NOT_FOUND`. O trigger confirma a associação à
   empresa do título como defesa de banco.
4. **Upgrade de `0080` e instalação limpa:** o papel de migração aplica
   `0081`. O teste de execução usa `amparius_app` sem `BYPASSRLS`, com os
   grants existentes.
5. **FK composta do inventory inalterada:** regressão confirma que a
   correção do trigger de título não afeta o fluxo de estoque.
6. **Preflight somente leitura:** script de relatório (fora da migration,
   `scripts/finance/`) usa uma consulta comum (sem `SECURITY DEFINER`) com
   o papel de migration/leitura ampla já usado em outras remediações (ex.
   #326) para listar títulos cujo centro atual diverge da empresa do
   título — dado herdado de antes desta correção. Sem correção automática,
   sem dado apagado.
7. **Rollback:** forward-only — qualquer ajuste é nova migration
   substituindo o corpo do trigger; sem `DROP` destrutivo.

## 2. `GET /v1/finance/cost-centers` (novo, `company_id` obrigatório)

**Rota:** `GET /v1/finance/cost-centers?company_id=<uuid>&status=active|inactive&limit=&offset=`
**Permissão:** `finance:read` (existente, nenhuma nova).

- `company_id` é **obrigatório**: ausente ou inválido → `400
  VALIDATION_ERROR`. Reflete a realidade de negócio (centro sempre de uma
  empresa) e evita qualquer fan-out/paginação cross-empresa.
- `requireFinanceVisibility(ctx, companyID)`: empresa fora do escopo do
  usuário (restrito sem aquele CNPJ, ou CNPJ de outro tenant) → **404
  FINANCE_REFERENCE_NOT_FOUND** — não 403, para seguir a convenção já
  documentada (`cash_scope.go:27-32`) de tratar alvo fora do escopo como
  opaco/inexistente. Escopo restrito sem nenhum CNPJ vinculado também
  resulta em 404 para qualquer `company_id` pedido (nenhum CNPJ é visível).
  Escopo ausente (middleware mal montado) é `503`/erro de servidor, nunca
  decisão silenciosa — mesma defesa de `ErrFinanceScopeUnavailable`.
- **Revisão (P1, item 2 do Líder): `company_id` inexistente no tenant, com
  escopo global.** `requireFinanceVisibility`/`scope.go:59`
  (`requireFinanceCompany`) com escopo **global** aceita qualquer UUID —
  não confirma que a empresa realmente existe no tenant, só que o usuário
  não está restrito. Sozinho isso não garante o `404` prometido para um
  `company_id` global mas inexistente (ex.: UUID aleatório, nunca cadastrado
  no Identity). Corrigido: antes de consultar `finance.cost_center`, o
  handler chama o resolvedor público de empresa do Identity (mesmo contrato
  de `CompanyNameResolver`, §4.3 — já precisa existir para o nome) para
  confirmar que `company_id` existe **dentro do tenant**; não encontrado →
  `404 FINANCE_REFERENCE_NOT_FOUND` (mesmo código, indistinguível de "fora
  do escopo"). Empresa existente e visível, porém sem nenhum centro
  cadastrado, devolve `200` com lista vazia (não `404`) — caso explícito
  pedido pelo Líder, para não confundir "empresa sem centros" com "empresa
  não encontrada".
- Com empresa confirmada no escopo: `ctx = db.WithCompany(ctx, companyID)`
  (mesmo padrão de `getCashFlow`) e a consulta roda sob a RLS existente de
  `finance.cost_center` (tenant+`app.company_id`), sem mudança de RLS.
- `status` filtra `active`/`inactive`; ausente devolve ambos.
- Ordenação: `code, name, id` (estável — garante paginação consistente com
  `limit`/`offset`, sem empate ambíguo).
- Paginação: `limit`/`offset`, mesmo contrato de `/finance/categories`
  (`limit+1` para `next_offset`). Como a consulta é de uma única empresa sob
  uma única RLS, a paginação é a mesma paginação simples de SQL — nenhum
  merge em memória.

**Resposta por item:**
```json
{"id":"...", "company_id":"...", "code":"...", "name":"...", "status":"active", "version":3}
```

Sem `company_name` na listagem — a UI de Nova conta já sabe o nome da
empresa escolhida (é ela quem informa `company_id` na query) e não precisa
repeti-lo por linha. Quando uma tela precisar do nome (ex.: cabeçalho da
lista), resolve uma vez com o `CompanyNameResolver` do §4.3, não por `JOIN`
dentro do módulo Finance (AGENTS.md §4 — sem SELECT cross-schema direto).

## 3. `cost_center_name` nas respostas de título

**Revisão (v4):** a v1/v2 propunham um `LEFT JOIN finance.cost_center`
direto na consulta de título — isso herda a RLS da sessão ativa e não
resolve o nome quando o título é de uma empresa (B) diferente da sessão
ativa (A). A v3 resolvia isso com a função `SECURITY DEFINER`
`cost_center_company_of`, abandonada em §0c. A v4 resolve **sem nenhum
bypass de RLS**, usando a permissão efetiva já existente:

- Para cada página de títulos, `title_category.go` separa as linhas cujo
  `company_id` é igual à empresa ativa da sessão das linhas de empresa
  diferente (só possível em escopo global, leitura — a escrita nunca gera
  essa divergência, §1).
- **Linhas da própria empresa ativa:** `LEFT JOIN finance.cost_center`
  continua válido (mesma RLS da sessão, sem gap).
- **Linhas de empresa diferente:** antes de resolver o nome, chama
  `authService.AllowsEffectiveForCompany(ctx, principal,
  PermissionFinanceRead, title.CompanyID)` (`effective_permission.go:138`).
  Sem `Allowed`, `cost_center_name`/`cost_center_status` voltam `nil` — a
  UI mostra "—" (sem rótulo), nunca o UUID cru nem erro. Com `Allowed`,
  abre uma transação **só de leitura**, escopada à empresa do título
  (`db.WithCompany(ctx, title.CompanyID)` seguido de `tx.Exec(ctx, "SET
  TRANSACTION READ ONLY")` explícito, fechada logo após o `SELECT` em lote
  dos `cost_center_id` daquele subconjunto — nunca a mesma transação da
  listagem principal), resolve `name`/`status` pela RLS normal da empresa do
  título (nenhum privilégio elevado, nenhuma função nova).
- `Repository.Title` ganha `CostCenterName *string`, `CostCenterStatus
  *string` (fail-open: `id` não encontrado ou sem permissão vira `nil`,
  nunca erro 5xx).
- `http.go` (resposta de título/lista/detalhe) ganha `"cost_center_name":
  item.CostCenterName, "cost_center_status": item.CostCenterStatus` ao lado
  de `cost_center_id` já existente (linha 947).
- Nenhuma migração nova para este item (§1 só traz `0081`, defesa do
  trigger).

Resolve a lacuna que `TitleDetail.jsx:218` já antecipava, agora correta
também para título de empresa diferente da sessão ativa, sem reintroduzir
visibilidade elevada no banco.

## 4. Trilha de reclassificação (antes/depois, usuário, data) — legível só com `finance:read`

**Rota:** `GET /v1/finance/titles/{id}/cost-center-history?limit=&offset=`
**Permissão:** `finance:read` apenas; aplica `requireTitleScope` antes de
ler (404 opaco para título fora do escopo ou inexistente, igual às demais
leituras de título).

### 4.1 Consulta

`audit.log` filtrado por `tenant_id`, `resource_type = 'finance.title'`,
`resource_id = <id>`, `action = 'finance.title.cost_center_reclassified'`,
**`outcome = 'success'`** (só reclassificações bem-sucedidas — tentativas
rejeitadas, se algum dia passarem a ser auditadas, não aparecem aqui),
ordenado por **`occurred_at DESC, id DESC`** (critério de desempate
explícito para timestamps colididos, evitando ordem instável entre páginas
quando duas reclassificações ocorrem no mesmo milissegundo). Paginado
(`limit`/`offset`).

`before_cost_center_id`/`after_cost_center_id` ausentes no `detail` (campo
`null`/vazio no JSON gravado pelo PATCH, caso de remoção de centro) são
normalizados para `null` na resposta, nunca string vazia — a UI trata `null`
como "sem centro" de forma consistente com o resto do contrato.

### 4.2 Resolução de nomes sem exigir `identity.user:read`

A v1 delegava a resolução do nome do ator à UI, via endpoint de usuários do
Identity — isso exige `identity.user:read`, uma permissão que o leitor desta
tela pode não ter (ele só precisa de `finance:read`). Corrigido para o
padrão `appUserNames` (`cash_session.go:333-360`, `AppUserNameResolver` do
`repository.go:143-146`, já implementado por `*identity.Repository` e já
injetado no Financeiro): o endpoint busca a página de `audit.log`, coleta os
`actor_user_id` distintos da página e chama
`r.appUserNamesOrEmpty(ctx, tenantID, actorIDs, "cost_center_history")`
**fora** da transação do Finance (mesma regra documentada em
`cash_session.go:329-332`, para não prender duas conexões do pool). Nome
ausente/resolução falha vira **string vazia** (fail-open, nunca erro —
mesmo padrão já usado para `OpenedByName`), e a UI mostra um rótulo de
reserva (`"Usuário removido"` ou similar) em vez de UUID cru.

Pelo mesmo motivo do §3 (o histórico pode listar reclassificações de um
título cuja empresa diverge da sessão ativa, e centros `before`/`after` de
reclassificações passadas podem ter sido de outra empresa ainda), os nomes
de centro (`before`/`after`) usam o mesmo mecanismo do §3: checa
`AllowsEffectiveForCompany(ctx, principal, PermissionFinanceRead,
title.CompanyID)` uma vez por chamada (o título é sempre o mesmo ao longo
da página do histórico); sem a permissão, `before_cost_center_name`/
`after_cost_center_name` voltam `null` (nunca o UUID, nunca erro); com a
permissão, abre uma transação só de leitura escopada via
`db.WithCompany(ctx, title.CompanyID)` + `SET TRANSACTION READ ONLY`,
fechada após o `SELECT` em lote dos `cost_center_id` de `before`/`after` da
página — **sem** aplicar filtro de `status` (centro desativado depois da
reclassificação ainda precisa aparecer com nome no histórico, não some),
devolvendo nome + `status` atual do centro para a UI poder marcar
"(inativo)" ao lado do nome antigo quando aplicável. Nenhuma função
`SECURITY DEFINER`, nenhum `GRANT` privilegiado.

**Resposta por item:**
```json
{
  "occurred_at": "2026-12-16T23:40:00Z",
  "actor_user_id": "...",
  "actor_name": "",
  "before_cost_center_id": null,
  "before_cost_center_name": null,
  "after_cost_center_id": "...",
  "after_cost_center_name": "Atendimento",
  "after_cost_center_status": "active",
  "reason_code": "correcao_cadastro"
}
```

Só os campos necessários para exibição — nenhum outro dado de `audit.log`
(ex.: `detail` cru, `retention_until`) é exposto.

### 4.3 Novo contrato cross-módulo: `CompanyNameResolver`

Para o cabeçalho opcional de UI que mostra o nome da empresa (§2), propõe-se
`CompanyNameResolver` no mesmo molde de `AppUserNameResolver`/
`PartyNameResolver` (`repository.go:143-152`):

```go
// CompanyNameResolver é o contrato que Financeiro usa para obter o nome do
// CNPJ pelo serviço público do módulo Identity, sem SELECT direto em
// identity.company (AGENTS.md §4). Implementado por *identity.Repository.
type CompanyNameResolver interface {
    CompanyNames(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error)
}
```

Mesmo padrão de injeção/fail-open que `AppUserNameResolver`. Fora do escopo
operacional desta fatia expor isso em todo endpoint de Finance — só onde a
UI realmente precisar do nome (não é usado na listagem do §2, que já
dispensa).

### 4.4 Aceite

1. Leitor só com `finance:read` (sem `identity.user:read`, sem
   `context:read`) recebe ator, data, antes/depois e motivo corretamente.
2. Remoção de centro (`after_cost_center_id: null`) aparece corretamente
   normalizada, nunca como string vazia nem ausente.
3. Centro inativo depois da reclassificação continua aparecendo com nome no
   histórico (não é filtrado pelo `status` atual).
4. Duas reclassificações com `occurred_at` idêntico (timestamps empatados)
   mantêm ordem estável entre páginas graças ao desempate por `id DESC`.
5. Título oculto (fora do escopo do usuário) e título inexistente **ambos**
   retornam `404 FINANCE_REFERENCE_NOT_FOUND`, indistinguíveis.
6. Falha do resolvedor de nomes (Identity indisponível) não derruba a
   listagem — aparece página com `actor_name` vazio, não erro 5xx.

**Migração:** nenhuma — `audit.log` já existe; é leitura nova mais a
interface `CompanyNameResolver` (código Go, sem SQL).

## 5. Comportamento do `PATCH /v1/finance/titles/{id}/cost-center` — especificação de borda

### 5.1 Janela de idempotência

Hoje `finance.title` guarda só **uma** `cost_center_reclass_idempotency_key`
por título (coluna simples, `repository.go:696`) — cada nova reclassificação
sobrescreve a chave anterior. Isso significa que o replay da **chave N-1**
deixa de ser idempotente depois que a chave N é gravada: uma segunda
reclassificação torna "esquecido" o replay da primeira. **Documentado como
limitação aceita, não bug**: a janela de replay seguro de uma chave vale
até a *próxima* reclassificação bem-sucedida do mesmo título, nunca além
disso. Cliente deve tratar a resposta `200` como confirmação definitiva e
não depender de replay tardio depois de outra mudança ter ocorrido. Isso é
consistente com o resto do contrato de idempotência do Financeiro
(mesma limitação de `cost_center_reclass_idempotency_key`/`category_reclass_idempotency_key`
já aceita no PR #150/#272) — nenhuma mudança de código é proposta para isso
aqui.

### 5.2 Guarda de título cancelado — recomendação explícita

O `PATCH` hoje **não** verifica `status = 'cancelled'`. Recomendação: **sim,
bloquear reclassificação de centro em título cancelado, em API e UI**, pelo
mesmo motivo já decidido para categoria em #272 (`409 TITLE_CANCELLED`,
P2-1 daquele desenho) e pela decisão de 16/12/2026 registrada em memória de
equipe ("título cancelado cancela parcelas e não encerra débito
automático") — um título cancelado não deveria receber nenhuma reclassificação
de atributo contábil/gerencial, só leitura. A API deve devolver `409
TITLE_CANCELLED` (mesmo código já usado para categoria); a UI replica o
bloqueio visual já existente em `TitleCategory.jsx:46-47`
(`blockReason = title.status === "cancelled" ? ... : ...`) para o
componente de centro de custo (§6.3), para consistência de UX entre os dois
campos.

### 5.2b Guarda de empresa ativa ≠ empresa do título (v4)

Ver §1.2: `409 FINANCE_COMPANY_MISMATCH` quando `app.company_id` da sessão
difere de `title.company_id`. UI (§8.4): mesmo padrão de `blockReason` de
`TitleCategory.jsx:46`, nova causa — `title.company_id !==
activeCompanyId ? t("switchCompany") : ...` — com texto orientando trocar a
empresa ativa (reaproveita o seletor de empresa já existente na navegação,
nenhum componente novo); como a UI não garante ter `activeCompanyId`
sincronizado em toda tela, o botão permanece habilitado e o `409` da
chamada real também aciona a mesma mensagem (defesa em duas camadas, nunca
silenciosa).

### 5.3 Aceite de concorrência e integridade

1. Duas requisições concorrentes com a mesma `expected_version` em um título:
   exatamente uma recebe `200`, a outra `409 VERSION_CONFLICT`, e só uma
   linha nova em `audit.log` é gravada (teste de concorrência real com duas
   goroutines, no padrão já existente em
   `title_cost_center_reclassify_integration_test.go`).
2. Após a reclassificação (vencedora), valor do título, saldo de parcelas,
   parcelas em si e histórico de baixas (`finance.settlement`) permanecem
   bit-a-bit idênticos a antes — a reclassificação toca só `cost_center_id`,
   `cost_center_reclass_idempotency_key`, `updated_at`, `version` (grant
   restrito de `0054`, inalterado).

## 6. Caddy — rotas novas

`deploy/staging/Caddyfile`:

- `@finance_list` (`:146-148`) ganha `/v1/finance/cost-centers` na lista de
  `path`.
- `@finance_detail` (`:156-158`, `path_regexp`) ganha a alternativa
  `titles/<uuid>/cost-center-history` no mesmo grupo de `titles/<uuid>(...)`
  já existente (ao lado de `/installments`, `/settlements`).

Nenhuma rota de escrita nova — `PATCH .../cost-center` já está liberado
(`@finance_patch:179-181`), sem mudança.

**Aceite:** teste de método errado (ex.: `POST
/v1/finance/cost-centers`, `DELETE .../cost-center-history`) devolve
`404`/bloqueio do Caddy, não chega ao backend; path malformado (UUID
inválido na posição de `{id}`) não casa o `path_regexp` e também não chega
ao backend — mesmo padrão de teste já usado para as demais rotas
`@finance_detail`.

## 7. Resumo de migração/ADR (revisado)

| Mudança | Precisa de migration? | Precisa de ADR? |
| --- | --- | --- |
| Trigger `assert_cost_center_company` corrigido (compara `NEW.company_id`, defesa redundante) | **Sim** (`0081`) | Pequena nota na ADR 0054 (correção de comparação, sem mudança de política/privilégio) |
| Regra de negócio: PATCH recusa com `409 FINANCE_COMPANY_MISMATCH` quando empresa ativa ≠ empresa do título | Não (código Go) | Não — é regra de produto, não mudança de topologia/segurança |
| `audit.normalizeEntry` | **Sem mudança** | Não |
| RLS de `finance.cost_center` | **Não** — mantida como está | Não |
| `GET /v1/finance/cost-centers` (`company_id` obrigatório, checagem de existência via Identity) | Não | Não |
| `cost_center_name`/`status` em título (própria empresa: `LEFT JOIN`; empresa diferente: `AllowsEffectiveForCompany` + transação read-only via `db.WithCompany`) | Não | Não |
| `GET /v1/finance/titles/{id}/cost-center-history` (nomes via `AllowsEffectiveForCompany` + `appUserNamesOrEmpty`) | Não (`audit.log` já existe) | Não |
| `CompanyNameResolver` (novo contrato Go) | Não (sem SQL) | Não |
| Guarda de título `cancelled` no PATCH | Não (checagem de código, sem schema) | Não |
| Preflight somente leitura de mismatches existentes (consulta comum, sem função privilegiada) | Não (script read-only, fora da migration) | Não |
| Caddy: 2 rotas GET novas | Não (config, não migration) | Não |

## 8. Plano de fatias verticais

Mesmo padrão da #272: desenho → parecer do Analista → código → teste →
homologação.

### 8.1 Executor Go (Codex) — fatia A: fronteira de empresa + listagem

Arquivos-alvo: `migrations/0081_finance_cost_center_company_boundary.sql`
(só a correção do trigger, sem função nova),
`internal/modules/finance/repository.go` (checagem
`title.CompanyID != currentCompanyID(ctx)` → `ErrFinanceCompanyMismatch`
em `ReclassifyTitleCostCenter`, guarda de `status='cancelled'`),
`internal/modules/finance/cost_center.go` (novo — `ListCostCenters`),
`internal/modules/finance/production_http.go` (rota + handler
`listCostCenters`, `company_id` obrigatório + checagem de existência via
Identity; mapeia `ErrFinanceCompanyMismatch` para `409
FINANCE_COMPANY_MISMATCH`), `internal/modules/finance/title_category.go`
(projeção `cost_center_name`/`status`: `LEFT JOIN` para a própria empresa,
`AllowsEffectiveForCompany` + transação read-only escopada para empresa
diferente), `internal/modules/finance/http.go` (resposta de título),
`internal/modules/identity/*.go` (`CompanyNames`, implementando
`CompanyNameResolver`), `scripts/finance/cost_center_company_mismatch_preflight.sql`
(novo — relatório read-only, consulta comum), wiring em
`production_http.go`.

**Critérios de aceite testáveis:** os 7 itens do §1.3, mais:
8. `GET /v1/finance/cost-centers` sem `company_id` → `400`; com
   `company_id` fora do escopo ou inexistente no tenant → `404`; empresa
   visível sem centros → `200` lista vazia; `status=active` filtra
   corretamente; paginação com `next_offset`.
9. `GET /v1/finance/titles/{id}` e listagem trazem `cost_center_name`
   preenchido/`null` corretamente, inclusive para título de empresa
   diferente da sessão ativa de um usuário global com `finance:read`
   nela; sem essa permissão efetiva, o campo vem `null` (nunca o UUID
   cru, nunca erro) — regressão: título sem centro continua funcionando.
10. Reclassificação em título `cancelled` → `409 TITLE_CANCELLED`; em
    título de empresa diferente da ativa → `409
    FINANCE_COMPANY_MISMATCH`; ambos cobertos por teste, título e
    `audit.log` inalterados em cada caso.

### 8.2 Executor Go (Codex) — fatia B: histórico

Arquivos-alvo: `internal/modules/finance/production_http.go` (rota),
`internal/modules/finance/cost_center.go` (ou novo `cost_center_history.go`
— `ListCostCenterHistory`, resolução de nome de centro via
`AllowsEffectiveForCompany` + transação read-only escopada quando a
empresa do título diverge da ativa), uso de `requireTitleScope` e
`appUserNamesOrEmpty` já existentes.

**Critérios de aceite testáveis:** os 6 itens do §4.4.

### 8.3 Especialista CI/CD — Caddy

Arquivo-alvo: `deploy/staging/Caddyfile`. Critérios: §6.

### 8.4 Frontend Web Amparius

Arquivos-alvo: novo `web/.../financeiro/CostCenterFields.jsx` e diálogo de
reclassificação (cópia do padrão de `TitleCategory.jsx:1-59`, incluindo o
bloqueio de título `cancelled` já existente nessa tela — §5.2), tela "Nova
conta" (AP/AR) ganha seletor de centro chamando `GET /cost-centers?company_id=<empresa
do título>&status=active`, novo componente de histórico consumindo
`cost-center-history` (mostrando `actor_name`/rótulo de reserva,
`before_cost_center_name`/`after_cost_center_name`, motivo traduzido).

**Critérios de aceite testáveis:**
1. Nova conta: seletor de centro só aparece depois da empresa escolhida
   (dependência de `company_id`); título criado sem centro continua
   possível.
2. Detalhe do título: centro atual (nome) + botão "Reclassificar" com
   `finance:write`, bloqueado offline e em título `cancelled`.
3. Diálogo de reclassificação: motivo obrigatório, `expected_version`,
   antes→depois, tratamento de `409 VERSION_CONFLICT`/`409
   IDEMPOTENCY_CONFLICT`/`409 TITLE_CANCELLED`/`409
   FINANCE_COMPANY_MISMATCH` (orienta trocar empresa ativa)/`403
   FINANCE_SCOPE_DENIED` (centro de empresa diferente da do título) com
   mensagens distintas.
4. Histórico: ator com nome resolvido (ou rótulo de reserva quando vazio),
   antes→depois com nome do centro (ou "sem centro"), centro inativo
   marcado, motivo traduzido, paginação funcionando.
5. Concorrência: duas abas reclassificando o mesmo título mostram conflito
   de versão sem corromper a tela.
6. Guia publicada e evidência vinculada à #147 ao final.

## 9. Lacunas e decisões já cobertas por este desenho

- Nenhum rateio nem plano contábil é tocado.
- Centro de custo continua sempre vinculado a uma empresa.
- A correção de trigger é estritamente de segurança (fecha brecha de
  reclassificação cross-empresa); não amplia permissão nem muda modelo de
  dados.
- `company_id` obrigatório na listagem é decisão deste desenho (não estava
  no #273 original) — elimina a necessidade de fan-out/RLS nova, mantendo o
  contrato simples; se uma tela futura precisar de visão cross-empresa de
  centros (ex.: um cadastro/gestão de centros, hoje inexistente no backend),
  isso é decisão nova, fora desta fatia.
