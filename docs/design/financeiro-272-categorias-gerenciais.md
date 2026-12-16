# #272 — Categorias gerenciais nos títulos

Status: **desenho corrigido para revisão** (Líder e Analista), 16/12/2026.
Depende de [#271](https://github.com/alltomatos/amparius/issues/271),
homologada com ressalvas e encerrada em 16/12/2026. Revisões anteriores:
[parecer do Analista](../qa/financeiro-272-categorias-parecer-desenho-2026-12-16.md)
sobre a versão `3fc887c` — aprovado com correções — e [re-revisão do
Analista](../qa/financeiro-272-categorias-re-revisao-2026-12-16.md) sobre a
versão `bb01752` — **aprovado com correções menores**; este documento aplica
os P1/P2/P3 de ambos os pareceres. Nenhum código, migração, configuração ou
guia é alterado nesta entrega (AGENTS.md §2.7 e §9); a redação da ADR
(próximo número livre **0067**) fica para o Analista/Engenheiro Go a partir
deste desenho.

Premissa aprovada por Ronaldo em 16/12/2026: o sistema traz categorias
gerenciais iniciais (ver §1); o tenant pode criar, renomear e desativar suas
próprias categorias; o plano contábil fica separado, sem integração contábil
nesta fatia; permissões seguem `finance:read`/`finance:write`.

Referências lidas: [mapa funcional](financeiro-mapa-funcional.md), [ADR
0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md) (modelo de
`title`/`installment`, FKs compostas, padrão de auditoria), [ADR
0054](../adr/0054-centro-custo-por-cnpj.md) (ponto de partida histórico,
**parcialmente superado** — ver §2), migrations `0047` (centro de custo),
`0073`/`0074` (#261 — `finance_scope`, `user_finance_company`,
`requireTitleScope`/`requireFinanceVisibility`, remoção de RLS por
`app.company_id` no Caixa), [decisões de
16/12](financeiro-decisoes-2026-12-16.md) e o parecer do Analista citado
acima.

## 1. Taxonomia inicial

Categorias gerenciais, não contábeis: nome curto em pt-BR, sem jargão
contábil, sem CFOP/NCM/CST. "Uso" indica se a categoria normalmente se aplica
a título a pagar (AP), a receber (AR) ou ambos (`both`). `code` é gerado pelo
servidor (§2.6, P2-6) — a lista abaixo mostra o `code` de **seed reservado**,
que o tenant não pode reutilizar ao criar categoria própria. "Blocos"
(compartilhado, funerária, cemitério, floricultura) são **apenas
agrupamento/rótulo de apresentação** nesta lista de desenho — não é um
atributo persistido, porque o tenant não tem segmento cadastrado no sistema
(P1-3/decisão do Líder, opção a): todos os blocos entram como categorias
**globais** (`company_id NULL`) em **todo tenant**, ativas desde o início,
editáveis e desativáveis como qualquer categoria do tenant.

### 1.1 Compartilhadas

| code (seed) | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `salarios_encargos` | Salários e encargos | AP | 10 |
| `aluguel` | Aluguel | AP | 20 |
| `agua_luz_telefone` | Água, luz, telefone e internet | AP | 30 |
| `materiais_escritorio` | Materiais de escritório | AP | 40 |
| `manutencao_predial` | Manutenção predial | AP | 50 |
| `marketing_publicidade` | Marketing e publicidade | AP | 60 |
| `impostos_taxas` | Impostos e taxas | AP | 70 |
| `tarifas_bancarias` | Tarifas bancárias | AP | 80 |
| `combustivel_veiculos` | Combustível e veículos | AP | 90 |
| `seguros` | Seguros | AP | 100 |
| `servicos_terceiros` | Serviços de terceiros | AP | 110 |
| `vendas_avulsas` | Vendas avulsas | AR | 120 |
| `juros_multas_recebidos` | Juros e multas recebidos | AR | 125 |
| `outras_receitas` | Outras receitas | AR | 130 |
| `outras_despesas` | Outras despesas | AP | 140 |

### 1.2 Funerária

| code (seed) | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `servicos_funerarios` | Serviços funerários | AR | 200 |
| `planos_funerarios` | Planos funerários (assinatura) | AR | 210 |
| `urnas_caixoes` | Urnas e caixões | AP | 220 |
| `transporte_funebre` | Transporte fúnebre | AP | 230 |
| `preparacao_tanatopraxia` | Preparação e tanatopraxia | AP | 240 |
| `flores_coroas_funeral` | Flores e coroas (funeral) | AP | 250 |
| `taxas_cartorio_documentos` | Taxas de cartório e documentos | AP | 260 |

### 1.3 Cemitério

| code (seed) | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `venda_jazigos` | Venda de jazigos e gavetas | AR | 300 |
| `taxa_manutencao_perpetua` | Taxa de manutenção perpétua | AR | 310 |
| `servicos_exumacao_translado` | Exumação e translado | AR | 320 |
| `construcao_reforma_jazigo` | Construção e reforma de jazigo | AP | 330 |
| `jardinagem_limpeza` | Jardinagem e limpeza de área | AP | 340 |

### 1.4 Floricultura

| code (seed) | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `venda_flores_arranjos` | Venda de flores e arranjos | AR | 400 |
| `compra_flores_insumos` | Compra de flores e insumos | AP | 410 |
| `entrega_frete` | Entrega e frete | both | 420 |
| `refrigeracao_conservacao` | Refrigeração e conservação | AP | 430 |

P3-1 aplicado: `taxa_manutencao_perpetua` com nome alinhado ao `code`;
`entrega_frete` passa a `both` (floricultura cobra frete do cliente e também
paga transportadora); nova categoria AR `juros_multas_recebidos` para
encargos recebidos na baixa. Todas as **31 categorias** acima (15 + 7 + 5 + 4)
entram como **globais, ativas, `origin = seed`** em todo tenant (§2.8). Podem ser
renomeadas ou desativadas pelo tenant como qualquer categoria sua — "seed"
não significa imutável, só reserva o `code`. "Uso" é rótulo de orientação na
UI; não bloqueia seleção na direção oposta (ex.: cemitério registrando uma
permuta a pagar em categoria tipicamente AR).

## 2. Alcance e modelo

### 2.1 Entidade

Nova tabela `finance.category` (nome sugerido; o Engenheiro Go confirma):

- `id`, `tenant_id`, `company_id uuid NULL` (`NULL` = categoria do tenant,
  aplicável a todos os CNPJs; preenchida = específica daquele CNPJ —
  **imutável após criação**, P2-6),
- `code` (gerado pelo servidor, `^[a-z][a-z0-9_]{1,63}$`, **imutável**),
- `name` (editável), `direction_hint` (`payable`/`receivable`/`both` — o "uso"
  da §1; **não editável nesta fatia**, decisão do Líder — ver §4.3), `status`
  (`active`/`inactive`), `origin` (`seed`/`tenant`, **imutável**),
  `display_order`, `version`.
- **Unicidade por índice único parcial, não por `UNIQUE` com `NULL` (P1-N1):**
  no PostgreSQL, duas linhas com `company_id IS NULL` **não** colidem num
  `UNIQUE (tenant_id, company_id, code)`, porque `NULL` é sempre distinto de
  `NULL` — essa constraint **não impede** duas categorias globais com o mesmo
  `code` no mesmo tenant. A unicidade real exige dois índices únicos
  **parciais**:
  - `(tenant_id, code) WHERE company_id IS NULL` — um `code` por tenant entre
    as categorias globais;
  - `(tenant_id, company_id, code) WHERE company_id IS NOT NULL` — um `code`
    por CNPJ entre as categorias específicas daquele CNPJ.
  O SQL exato (nomes dos índices, sintaxe de criação) fica para a ADR 0067;
  aqui fica fixada a garantia que o Go deve implementar. Ver §2.6 para a
  geração do `code` e a unicidade de `name` (mesmo padrão de índice parcial).
- FK composta `(tenant_id, company_id) → identity.company` quando
  `company_id` não é nulo.

### 2.2 RLS — só por tenant (P1-1, corrige a cópia do padrão 0047)

**`finance.category` usa RLS só por tenant**, no modelo de
`USING (tenant_id = current_setting('app.tenant_id')::uuid)` — **sem**
comparar `company_id` com `app.company_id` do contexto. O padrão do ADR 0054
(RLS tenant **E** `app.company_id`) foi deliberadamente **abandonado** pela
#261/migration `0074` para as tabelas de Caixa, porque ele impede o usuário
global e o usuário restrito a mais de um CNPJ (A+B) de enxergar o conjunto
permitido — e, aqui, também esconderia todas as categorias globais
(`company_id IS NULL ≠ app.company_id`) de qualquer consulta. `finance.category`
segue o padrão vigente de `0073`/`0074`, não o de `0047`.

O **escopo de empresa é resolvido no código**, como `requireTitleScope`/
`requireFinanceVisibility` já fazem para título: a consulta de categorias
aplicáveis é a união de

```
company_id IS NULL                                   -- globais do tenant
OR company_id = ANY(<CNPJs do escopo resolvido do usuário>)
```

- **Usuário global** (`finance_scope = global`): vê globais + todas as
  específicas de todos os CNPJs do tenant (lista completa, filtrável por
  empresa na UI).
- **Usuário restrito** (`finance_scope = restricted`) com CNPJs A e B: vê
  globais + específicas de A + específicas de B; **nunca** específicas de C.
  **Fail-closed:** restrito sem nenhum CNPJ vinculado (`user_finance_company`
  vazio) vê **zero** categorias específicas de CNPJ (só globais, se
  aplicável ao contexto que ele pode operar — na prática esse usuário também
  não teria título para classificar).
- **Tenant externo**: RLS por tenant já nega qualquer linha.

### 2.3 Validação: categoria × empresa do TÍTULO, nunca do contexto

A validação de "categoria pertence ao escopo do título" compara
`category.company_id` com `NEW.company_id` **do título que está sendo escrito
ou reclassificado** — nunca com `app.company_id` da sessão (que pode nem
existir para um usuário global operando várias empresas na mesma requisição
de listagem, por exemplo):

- `category.company_id IS NULL` (global) → sempre aceita, qualquer título.
- `category.company_id = título.company_id` → aceita.
- `category.company_id` diferente de `título.company_id` (incluindo título
  com `company_id` preenchido contra categoria de outro CNPJ) → rejeitada.
- **Título legado** com `company_id IS NULL` (balde "sem CNPJ" do ADR 0058
  §1.1) → só aceita categoria **global**; categoria específica de qualquer
  CNPJ é rejeitada, para não vincular um título sem empresa definida a uma
  categoria de uma empresa específica.

Trigger sugerido `finance.assert_category_company()`, análogo a
`assert_cost_center_company()`, mas comparando com a coluna do título em vez
de `current_setting('app.company_id', true)`.

### 2.4 Rejeição e códigos de erro

- Referência a `category_id` de outro tenant: RLS já nega a leitura → **404**
  (mesmo padrão de "não encontrado" usado hoje para título de outro tenant).
- Referência a categoria de empresa diferente da do título (§2.3): **422
  VALIDATION_ERROR** — código único, fixado aqui para não deixar ambíguo
  (P2-9-i). Hipótese a confirmar pelo Go contra o handler real do centro de
  custo antes da implementação; se o handler atual usar outro código para o
  caso equivalente, a ADR 0067 registra o ajuste, não este documento.
- Referência a categoria `inactive` em criação de título ou em
  reclassificação: **409 CATEGORY_INACTIVE**. Categoria já vinculada que foi
  desativada depois continua exibida normalmente (não é erro de leitura).
- Título **cancelado** recebendo pedido de reclassificação: **409
  TITLE_CANCELLED** (P2-1).
- Sem código inventado: cliente sempre referencia `category_id`, nunca texto
  livre.

### 2.5 Quem pode o quê (P1-2 — matriz de permissão por escopo)

Categoria **global** afeta a visão e a disponibilidade em **todos os CNPJs**
do tenant; por isso mutação de categoria global exige mais que
`finance:write` — exige que o usuário **não** esteja restrito a um subconjunto
de CNPJs. Regra de **servidor**, não só de UI:

| Ação | Global (`finance_scope=global`) | Restrito a A+B | Só `finance:read` | Tenant externo |
| --- | --- | --- | --- | --- |
| Listar categorias aplicáveis | Sim (todas) | Sim (globais + A + B) | Sim | Não (RLS, 404) |
| Criar/renomear/desativar/reativar categoria **global** | Sim | **Não — 403** | Não — 403 | Não |
| Criar/renomear/desativar/reativar categoria **de A ou B** | Sim | Sim | Não — 403 | Não |
| Criar/renomear/desativar/reativar categoria **de C** (fora do escopo) | Sim | **Não — 404** | Não — 404 | Não — 404 |
| Reclassificar categoria em título de A ou B | Sim | Sim | Não — 403 | Não |
| Reclassificar categoria em título de C | Sim | **Não — 404** | Não — 404 | Não — 404 |

**Regra única de código de erro (P2-N2), alinhada ao padrão vigente
`requireTitleScope`/`requireFinanceVisibility` pós-#261:**

- **403** é reservado para duas situações, nunca para "fora de escopo": (a)
  usuário com `finance:write` mas `finance_scope = restricted` tentando
  mutar uma categoria **global** — regra de autorização explícita do P1-2, o
  alvo existe e está plenamente visível, só a ação é negada; (b) referência
  incoerente entre entidades (ex.: título e categoria exigem escopos que não
  se sobrepõem) — `ErrFinanceScopeDenied` no padrão de erro já usado hoje.
- **404** é a resposta para qualquer alvo (categoria ou título) **fora do
  escopo de visibilidade** do usuário — categoria de C para quem só tem A+B,
  título de C para quem só tem A+B, ou qualquer referência de outro tenant.
  O alvo é tratado como opaco: o usuário fora de escopo não distingue "não
  existe" de "existe mas não é seu", mesmo padrão já aplicado a título de
  CNPJ fora do escopo (`requireTitleScope`, `ErrNotFound`).
- `finance:read` ausente é sempre **403** por falta de permissão de leitura,
  nunca 404 (não há ambiguidade de escopo nesse caso — a permissão em si
  está ausente).

### 2.6 Geração de `code` e unicidade de `name` (P2-6)

- **`code` é sempre gerado pelo servidor**: slug normalizado do `name`
  (minúsculas, sem acento, espaços e símbolos viram `_`, até 63 caracteres);
  em colisão dentro do mesmo escopo (`tenant_id`, `company_id`), acrescenta
  sufixo numérico (`_2`, `_3`, ...). O formulário de criação **não pede
  `code`**.
- **`code` de seed é reservado**: o gerador de slug do tenant nunca produz um
  `code` que colida com os `code`s de seed da §1 (31 ao todo) **dentro do
  mesmo escopo** — se o slug gerado coincidir com um seed, aplica-se o mesmo
  sufixo numérico de colisão. Isso garante que o tenant pode ter um rótulo
  parecido sem sobrescrever a semântica do seed.
- **Unicidade de `name` é case-insensitive por escopo, também por índice
  parcial (mesmo motivo do §2.1/P1-N1):** duas categorias globais não podem
  ter o mesmo nome (ignorando caixa); duas categorias do mesmo CNPJ também
  não; uma global e uma específica de CNPJ **podem** coincidir em nome (o
  combobox do título mostra badge "Global"/CNPJ para distinguir, §4.4).
  Unicidade de nome é validação de aplicação (mensagem clara "já existe uma
  categoria com este nome neste escopo"), reforçada por dois índices únicos
  funcionais parciais: `(tenant_id, lower(name)) WHERE company_id IS NULL` e
  `(tenant_id, company_id, lower(name)) WHERE company_id IS NOT NULL` —
  nunca um único índice `UNIQUE` com `company_id` possivelmente `NULL`.

### 2.7 Desativar e renomear

- **Desativar**: `status='inactive'`. Títulos já vinculados preservam a
  referência e continuam exibindo a categoria (com indicação visual de
  "inativa" no detalhe — §4). Novos títulos e reclassificações não podem
  escolher a categoria inativa (§2.4). Reativar é ação simétrica, sem efeito
  retroativo. Concorrência entre desativar e classificar: §2.9 (P2-5).
- **Renomear**: só `name` muda; `code`, `id`, `company_id` e `origin` não
  mudam (todos imutáveis, §2.1). Rename é **retroativo**: títulos já
  classificados passam a exibir o novo nome imediatamente, sem snapshot —
  diferente do `plan_contract`, que congela preço (aqui é rótulo, não valor).
  Por isso toda mutação de categoria (criar/renomear/desativar/reativar) é
  auditada (§2.10, P2-4): a trilha é a única memória de "qual era o nome
  antes".
- Nenhuma das duas operações apaga ou reclassifica título — são independentes
  da reclassificação (§2.8).

### 2.8 Semeadura (seed) — tenants existentes e novos (P1-3)

Decisão do Líder confirmada: opção (a) — os 4 blocos da §1 entram como
categorias **globais** em **todo** tenant.

- **Tenants existentes (backfill na migration):** a migration que cria
  `finance.category` insere as 31 linhas de seed para cada `tenant_id` já
  existente em `identity.tenant`, com `company_id = NULL`, `origin = 'seed'`,
  `status = 'active'`. **Idempotência via o índice único parcial do §2.1
  (P1-N1), não via `UNIQUE (tenant_id, company_id, code)`:** o insert usa
  `ON CONFLICT (tenant_id, code) WHERE company_id IS NULL DO NOTHING` (o
  predicado do índice parcial precisa aparecer no `ON CONFLICT` para o
  Postgres aceitá-lo como alvo) — repetir a migration (ou uma correção
  futura que rode o mesmo insert) não duplica nem sobrescreve uma categoria
  que o tenant já renomeou/desativou depois do seed original. O SQL exato
  fica para a ADR 0067; aqui fixa-se que a garantia de idempotência depende
  do índice parcial, nunca de um `UNIQUE` simples com `company_id NULL`. A
  migration roda como **owner** (bypassa RLS por design de migration, não
  pela aplicação) para poder inserir em nome de todos os tenants de uma vez.
- **Tenants novos:** a decisão de *onde* a semeadura roda (hook de onboarding
  síncrono no cadastro do tenant, ou semeadura preguiçosa/idempotente na
  primeira leitura de categorias) fica para a ADR 0067/Engenheiro Go — ambas
  as opções preservam o mesmo `ON CONFLICT ... WHERE company_id IS NULL DO
  NOTHING`, então a escolha é de timing de infraestrutura, não de modelo de
  dados.
- **Prova exigida:** teste de integração com **pelo menos 2 tenants**
  distintos, confirmando que cada um recebe as 31 categorias globais, que
  rodar o seed duas vezes no mesmo tenant não duplica linhas (garantido pelo
  índice único parcial, não por suposição), e que uma categoria
  renomeada/desativada por um tenant não é "restaurada" por uma nova
  execução do seed (idempotência real, não só ausência de erro).

### 2.9 Reclassificação em título existente

Mesmo padrão auditado do centro de custo (ADR 0054 §§3–5, issue #147,
migration `0054_finance_title_cost_center_reclassify.sql`), com as correções
abaixo:

- `PATCH /v1/finance/titles/{id}/category` com `Idempotency-Key`,
  `expected_version` (concorrência otimista) e `category_id` novo (ou `null`
  para remover classificação) + `reason_code` **obrigatório** (ver lista
  controlada abaixo, P2-2).
- Grant de `UPDATE` restrito às colunas envolvidas (`category_id`,
  `category_reclass_idempotency_key`, `updated_at`, `version`) — nenhuma
  outra coluna de `finance.title` ganha `UPDATE` (detalhe de grant SQL fica
  na ADR 0067, P2-4; este documento não contradiz: sem `DELETE`, sem grant
  amplo).
- Trigger valida empresa do título (§2.3) antes de gravar.
- **Trava de concorrência (P2-5):** a transação da reclassificação faz
  `SELECT ... FOR SHARE` na linha de `finance.category` referenciada, para
  que uma desativação concorrente da mesma categoria não complete entre a
  checagem de `status='active'` e o `UPDATE` do título — equivalente ao
  travamento já usado em baixa de parcela. **A mesma trava se aplica ao
  `POST /v1/finance/titles` quando o corpo inclui `category_id` (P2-N2):**
  criar título com uma categoria que é desativada na mesma janela também
  precisa do `SELECT ... FOR SHARE` antes do `INSERT`, pelo mesmo motivo —
  não é só a reclassificação de título já existente que corre esse risco.
  Mesmo com a trava, **duas ações
  concorrentes e independentes sobre o mesmo título** (reclassificar
  categoria e reclassificar centro de custo) competem pela mesma coluna
  `version` do título: a segunda a chegar recebe `409` de versão divergente,
  não um erro de categoria — comportamento aceitável e já existente no
  padrão de `version` otimista, registrado aqui para não surpreender no
  teste. A chave de idempotência de reclassificação vive em **uma única
  coluna por título** (`category_reclass_idempotency_key`, mesmo padrão do
  centro de custo): reaplicar uma chave antiga depois de uma reclassificação
  mais recente não é detectável como replay e cai em conflito de versão
  (`409`), não em erro de idempotência — limitação conhecida e aceita, a
  documentar na ADR 0067.
- Trilha em `audit.log`: `action =
  "finance.title.category_reclassified"`, `resource_type = "finance.title"`,
  `before`/`after` com `category_id` antigo e novo, `reason_code`, autor e
  data — sem texto livre.
- **`reason_code` obrigatório e controlado (P2-2)**, mesmo padrão regex do
  centro de custo (`^[a-z][a-z0-9_]{1,63}$`), com lista curta pt-BR sugerida
  (o Go pode ajustar o vocabulário na ADR):
  - `correcao_cadastro` — categoria errada no cadastro original;
  - `mudanca_classificacao` — reclassificação de negócio (ex.: reorganização
    de relatório gerencial);
  - `categoria_desativada` — categoria anterior foi desativada e o título
    precisa de uma ativa;
  - `outro` — motivo não coberto pelos anteriores (sem texto livre associado
    nesta fatia).
- **Restrição por estado do título:**
  - **Cancelado**: **bloqueado**, `409 TITLE_CANCELLED` (P2-1). Esta é uma
    regra **nova** desta fatia — o código atual do centro de custo **não**
    bloqueia reclassificação por status (confirmado pelo Analista:
    `ReclassifyTitleCostCenter` não tem guarda de status hoje); o bloqueio de
    cancelado aqui é alinhado à decisão de 16/12 (título cancelado é
    terminal, cancela parcelas e não aceita mais mudança de classificação).
  - **Pago** (todas as parcelas quitadas): **aceita reclassificação**
    (decisão do Líder, opção a) — categoria é rótulo gerencial, não afeta
    saldo, caixa nem a baixa já registrada.

### 2.10 Campos de dados/contrato sugeridos (sem código)

Para o Engenheiro Go avaliar no desenho do contrato — grants, auditoria de
mutação de categoria, trava `FOR SHARE` e demais detalhes de implementação
ficam fechados na ADR 0067 (P2-4/P2-5); aqui só a forma do contrato:

- `finance.title` ganha `category_id uuid NULL` + `category_reclass_idempotency_key`
  (mesmo padrão de `cost_center_id`/`cost_center_reclass_idempotency_key`).
  `title.company_id` continua **imutável** após a criação (confirmado pelo
  Analista: grant de `UPDATE` de título não inclui `company_id`) — por isso
  não existe "trocar a empresa do título" em nenhum fluxo desta fatia.
- `POST /v1/finance/titles`: ganha campo opcional `category_id` no corpo. A
  **fingerprint da `Idempotency-Key` do `POST /titles` passa a incluir
  `category_id`** (P2-3): reenviar a mesma chave com `category_id` diferente
  é `409 IDEMPOTENCY_CONFLICT`, igual a qualquer outro campo que mude o
  resultado esperado.
- Categoria em título existente **só muda por**
  `PATCH /v1/finance/titles/{id}/category` (§2.9) — nunca por edição genérica
  do título.
- `POST /v1/finance/categories` (criar) com `Idempotency-Key` — replay com o
  mesmo corpo devolve a mesma categoria; corpo diferente é
  `409 IDEMPOTENCY_CONFLICT` (P2-4).
- `GET /v1/finance/categories`: lista com filtro `company_id`/`status`,
  aplicando a união de escopo do §2.2 (nunca RLS por `app.company_id`).
- `PATCH /v1/finance/categories/{id}`: renomear e/ou mudar `status`, com
  `expected_version`.
- `GET /v1/finance/titles` e detalhe passam a incluir `category_id` e
  `category_name` (resolvido no servidor, `JOIN` interno ao schema `finance`,
  permitido por AGENTS.md §4).
- Nenhuma tabela de `finance.account`/`finance.ledger_entry` (plano contábil
  real já existente desde a `0003`) é criada, lida ou tocada nesta fatia.

**Mudança estrutural**: a criação de `finance.category` e das colunas novas
em `finance.title` é mudança de modelo de dados e **exige ADR antes do
código** (AGENTS.md §2.7) — **ADR 0067**, a redigir pelo Analista/Engenheiro
Go a partir deste desenho corrigido, fechando RLS só-tenant + escopo em
código (§2.2), trigger por empresa do título (§2.3), seed idempotente (§2.8),
grants sem `DELETE` e imutabilidade de `code`/`company_id`/`origin`,
auditoria de toda mutação de categoria, e a trava `FOR SHARE` (§2.9).

## 3. Permissões e isolamento

| Ação | Permissão | Observação |
| --- | --- | --- |
| Listar categorias aplicáveis | `finance:read` | Mesma leitura financeira comum |
| Criar/renomear/desativar/reativar categoria de CNPJ do próprio escopo | `finance:write` | Sem permissão nova |
| Criar/renomear/desativar/reativar categoria **global** | `finance:write` **+** `finance_scope = global` | Servidor nega 403 para `finance_scope = restricted`, mesmo com `finance:write` (§2.5, P1-2) |
| Reclassificar categoria em título do próprio escopo | `finance:write` | Mesma permissão da criação; sem segregação "quem pede/quem decide" nesta fatia (ver NEEDS INPUT 2, §6) |

RLS, escopo de visibilidade e matriz de quem-pode-o-quê: §2.2–2.5. Nenhuma
política de `finance.category` compara com `app.company_id` do contexto.

**A testar explicitamente** (handoff para o Testador/Go) — ver lista completa
e sem ambiguidade em §5.

## 4. UX/UI

### 4.1 Onde fica

Financeiro → aba **Categorias** (P3-2: renomeada de "Plano de contas e
categorias" para **não** chamar categoria gerencial de "plano de contas" —
`finance.account`/`finance.ledger_entry`, já existentes desde a `0003`, são
o plano contábil real). Dentro da aba, duas seções visualmente separadas:

- **Categorias** (ativa nesta fatia): lista, criar, renomear, desativar,
  reativar.
- **Plano contábil** (placeholder, cinza/esmaecido, rótulo "Em
  desenvolvimento — sem integração contábil nesta versão", sem nenhum
  controle clicável, chave i18n própria). Evita confundir categoria
  gerencial com conta contábil.

Item de ajuda contextual (ADR 0057) ligado a esta tela, com `screenId`/
`helpId` próprios e gate local `HELP_OK` antes de publicar — a decidir o guia
pela Documentação/Userguide, registrado aqui como requisito (P3-3).

### 4.2 Lista de categorias

- Tabela com colunas: Nome, Uso (AP/AR/Ambos, badge), Empresa (badge
  "Global" ou nome do CNPJ), Status (Ativa/Inativa), ações (Renomear,
  Desativar/Reativar) — ação de mutação de categoria **global** só habilitada
  para usuário `finance_scope = global` (§2.5); para restrito, a ação fica
  oculta/desabilitada na UI **e** bloqueada no servidor.
- Filtro por empresa (seletor já existente no shell do Financeiro, respeitando
  o escopo do usuário) e por status (padrão: mostrar só ativas, com toggle
  "mostrar inativas").
- **Vazio**: todo tenant sempre tem as 31 categorias globais de seed (§2.8) —
  vazio só ocorre se o usuário filtrar e nada bater ("Nenhuma categoria
  encontrada com este filtro."), nunca "nenhuma categoria cadastrada" cru.
- **Carregando**: skeleton de linhas, igual ao padrão de `TitlesTable`.
- **Erro**: mensagem de erro com retry, sem stack/código cru.
- **Offline**: leitura e escrita de categorias **não funcionam offline**
  nesta fatia — nenhuma promessa de cache local de categorias no relay
  (P2-7; ver também §4.4 para o efeito em título criado offline). Aviso
  explícito: "Categorias exigem conexão com a internet." (AGENTS.md §1 regra
  4 — a UI diz o que não funciona offline).

### 4.3 Formulário criar/renomear

- Modal ou painel lateral com: **Nome** (obrigatório, até 80 caracteres;
  validação de unicidade case-insensitive por escopo, §2.6 — erro "já existe
  uma categoria com este nome neste escopo"), **Uso** (seletor AP/AR/Ambos,
  default "Ambos" — define `direction_hint` **só na criação**), **Empresa**
  (seletor "Esta empresa" vs. "Todo o tenant (global)" — só oferece "Todo o
  tenant" para usuário `finance_scope = global`; default "Esta empresa"
  quando há `company_id` ativo). **Sem campo de `code`** — gerado pelo
  servidor (§2.6).
- Renomear reaproveita o mesmo formulário com **só o Nome editável**; Uso e
  Empresa ficam bloqueados — `direction_hint` **não é editável nesta fatia**
  (decisão do Líder, P3-N1: é rótulo de orientação fixado na criação, sem
  tela/campo de edição e sem grant de `UPDATE` para essa coluna); alcance
  também não muda depois de criada — para mudar de escopo, cria-se nova
  categoria e desativa a antiga (ver NEEDS INPUT 3, §6).
- Desativar/reativar é confirmação simples ("Desativar categoria 'X'? Títulos
  já classificados continuam mostrando esta categoria."), sem exigir motivo
  (diferente da reclassificação de título, que exige `reason_code`, §2.9).

### 4.4 Seleção no criar título e reclassificação

- Campo "Categoria" no formulário de criação de título (manual, AP ou AR,
  `POST /titles`): combobox com busca, mostrando só categorias aplicáveis à
  empresa do título (§2.2–2.3), ordenadas por `display_order`, com badge
  "Global" nas globais. Opcional — título sem categoria continua válido.
- Categoria inativa nunca aparece na lista de opções.
- **Título criado offline** (relay) nasce **sem categoria** (P2-7): o
  formulário offline não oferece o campo de categoria, com texto explicando
  "Categoria só pode ser atribuída com conexão com a internet; classifique
  depois de sincronizar." Depois de sincronizado, a categoria é atribuída
  online por `PATCH .../category` como qualquer título já existente — não há
  caminho de categoria no payload de sincronização do relay nesta fatia.
- **Não existe** "editar título" que troque a empresa: `company_id` do
  título é imutável (§2.10/P2-3). A única forma de mudar a categoria de um
  título já criado é a reclassificação (§4.5), nunca um formulário de edição
  geral do título.
- **Títulos gerados automaticamente** (evento do funeral, plano/contrato,
  ciclo de assinatura — ADR 0058 §4/§5) **nascem sem categoria** (P2-8): o
  consumidor do evento e a geração de ciclo não preenchem `category_id`.
  Relatório por categoria mostra "Sem categoria" para esses títulos até
  reclassificação manual. Categoria padrão por `plan_contract` (ex.: toda
  mensalidade de um plano já nascer na categoria "Planos funerários (assinatura)")
  fica registrada aqui como possível fatia futura, fora deste desenho.

### 4.5 Exibição no detalhe/lista e reclassificação

- Lista de títulos (Parcelas, Contas a pagar/receber): coluna opcional
  "Categoria" (nome), ocultável conforme preferência de colunas já existente.
  Follow-up registrado (P3-4, fora desta fatia): filtro por categoria na
  lista e coluna/campo de categoria na exportação CSV de pagamentos — hoje
  fora do contrato de `GET /titles` e do CSV existente; não é critério de
  aceite desta entrega, só valor a não perder de vista.
- Detalhe do título: campo "Categoria" com o nome atual; se a categoria
  estiver inativa, badge "Inativa" ao lado, sem bloquear a visualização.
- Ação **Reclassificar categoria** no detalhe: abre diálogo com combobox das
  categorias aplicáveis (§2.3) + seletor **obrigatório** de motivo
  (`reason_code`, lista da §2.9, em pt-BR: "Correção de cadastro", "Mudança
  de classificação", "Categoria foi desativada", "Outro"). Diálogo mostra
  "De: [categoria atual] → Para: [nova]" antes de confirmar.
- Histórico de reclassificações: nova seção "Histórico de categoria" no
  detalhe, lendo `audit.log` via endpoint de leitura — a decidir pelo Go
  conforme o que a auditoria genérica já expõe (sem campo de contrato
  definido nesta fatia).
- Título **cancelado**: ação "Reclassificar categoria" desabilitada com
  tooltip "Título cancelado não permite reclassificação." Servidor responde
  `409 TITLE_CANCELLED` caso a ação chegue mesmo assim (§2.4/§2.9).
- Título **pago**: ação habilitada normalmente (§2.9).

### 4.6 Acessibilidade, erros e i18n

- Todos os controles novos navegáveis por teclado (Tab/Shift+Tab, Enter para
  confirmar, Esc para fechar diálogo), foco inicial no primeiro campo do
  formulário, foco devolvido ao elemento que abriu o diálogo ao fechar.
- Contraste e tamanho de alvo conforme WCAG 2.2 AA.
- Mensagens de erro de API traduzidas para pt-BR, nunca código cru na tela
  (`CATEGORY_INACTIVE`, `VALIDATION_ERROR`, `TITLE_CANCELLED` viram texto
  humano). Mapeamento de erro de banco (P3-5): trigger usa `RAISE EXCEPTION`
  com **SQLSTATE dedicado** por caso (empresa divergente, categoria inativa,
  título cancelado), mapeado no servidor para o código HTTP/contrato
  correspondente — evita cair em `500` genérico.
- Chaves i18n novas sugeridas (pt-BR; es-419 adiado, com fallback pt-BR
  explícito conforme política do mapa funcional §6):
  - `finance.categories.title`, `finance.categories.empty`,
    `finance.categories.loading`, `finance.categories.error_retry`,
    `finance.categories.offline_blocked`
  - `finance.categories.create`, `finance.categories.rename`,
    `finance.categories.deactivate_confirm`, `finance.categories.reactivate`
  - `finance.categories.scope_company`, `finance.categories.scope_global`
  - `finance.categories.scope_global_forbidden` (restrito tentando mutar
    global)
  - `finance.categories.duplicate_name`
  - `finance.categories.badge_inactive`, `finance.categories.badge_global`
  - `finance.categories.usage_payable`, `finance.categories.usage_receivable`,
    `finance.categories.usage_both`
  - `finance.title.category_field`, `finance.title.category_none`,
    `finance.title.category_offline_unavailable`
  - `finance.title.reclassify_category`,
    `finance.title.reclassify_category_reason`,
    `finance.title.reclassify_category_confirm`,
    `finance.title.reclassify_category_blocked_cancelled`
  - `finance.title.reclassify_reason_correcao_cadastro`,
    `finance.title.reclassify_reason_mudanca_classificacao`,
    `finance.title.reclassify_reason_categoria_desativada`,
    `finance.title.reclassify_reason_outro`
  - `finance.chart_of_accounts.placeholder` (placeholder do plano contábil)

## 5. Critérios de aceite testáveis

1. **Criar categoria global**: usuário `finance_scope = global` com
   `finance:write` cria categoria com `company_id = null`; a categoria criada
   aparece na lista de categorias aplicáveis para título de **qualquer** CNPJ
   do tenant, não só do CNPJ ativo no momento da criação.
2. **Criar categoria por CNPJ** (usuário com `finance:write` e escopo que
   inclui a empresa B): aparece para quem tem B no escopo (global e restrito
   com B); não aparece para quem só tem C.
3. **Restrito tenta criar/renomear/desativar categoria global**: `finance:write`
   presente, `finance_scope = restricted` → **403**, mesmo que o pedido seja
   bem formado (P1-2).
4. **Usuário restrito a A+B vê globais + A + B**: lista de categorias
   aplicáveis inclui todas as globais e as específicas de A e de B; nenhuma
   de C (P1-1/P2-9-iii).
5. **Título legado sem `company_id` só enxerga globais**: ao criar ou
   reclassificar título com `company_id IS NULL`, a lista de categorias
   aplicáveis não inclui nenhuma específica de CNPJ, mesmo para usuário
   global (§2.3).
6. **Selecionar no título**: ao criar título da empresa B, a lista de
   categorias mostra as globais + as de B, e não mostra as de C.
7. **Rejeitar fora do escopo**: enviar `category_id` de C num título de B
   retorna `422 VALIDATION_ERROR` (código fixado em §2.4) e não grava a
   referência.
8. **Rejeitar categoria inativa**: enviar `category_id` inativo na criação ou
   na reclassificação retorna `409 CATEGORY_INACTIVE`; título já classificado
   com ela antes de desativar continua exibindo normalmente.
9. **Isolamento entre tenants**: tenant externo não lista, não referencia e
   não reclassifica com `category_id` de outro tenant (**404**, único
   código, P2-9-i).
9-A. **Mutar/reclassificar fora do escopo (P2-N2)**: usuário restrito a A+B
   tentando criar, renomear, desativar ou reativar categoria de C, ou
   reclassificar categoria em título de C, recebe **404** (nunca 403) e
   nenhuma alteração é persistida — alvo fora de escopo é tratado como
   inexistente, mesmo padrão de `requireTitleScope`.
10. **Permissão só-leitura**: usuário só com `finance:read` lista categorias e
    vê a categoria do título, mas não cria, renomeia, desativa, reativa nem
    reclassifica (**403**); recebe aviso compreensível na UI, não erro cru.
11. **Reclassificação auditada com motivo**: reclassificar sem `reason_code`
    é `400 VALIDATION_ERROR`; com motivo, grava `before`/`after`,
    `reason_code`, autor e data em `audit.log`; replay com a mesma
    `Idempotency-Key` e mesmo destino não duplica auditoria; destino
    diferente é conflito de idempotência.
12. **Bloqueio por estado — cancelado**: reclassificar título cancelado é
    rejeitado com `409 TITLE_CANCELLED`; a UI já desabilita a ação.
13. **Permitido por estado — pago**: reclassificar título com todas as
    parcelas pagas é aceito e não altera saldo, caixa nem settlement.
14. **Concorrência desativar × classificar**: desativar uma categoria
    concorrentemente com uma reclassificação (`PATCH .../category`) **ou com
    uma criação de título que a referencia (`POST /titles` com
    `category_id`)** resulta em exatamente um dos dois vencer de forma
    consistente (nunca título classificado numa categoria que ficou inativa
    sem detecção) — prova com duas transações concorrentes em banco real,
    cobrindo os dois pontos de entrada.
15. **Replay de `POST /categories`**: repetir a criação com a mesma
    `Idempotency-Key` e mesmo corpo devolve a mesma categoria; corpo
    diferente é `409 IDEMPOTENCY_CONFLICT`.
16. **Fingerprint do `POST /titles` inclui categoria**: duas chamadas com a
    mesma `Idempotency-Key` e `category_id` diferente são
    `409 IDEMPOTENCY_CONFLICT` (P2-3).
17. **Geração de `code` e unicidade de nome**: criar categoria com nome que
    colide (case-insensitive) com outra do mesmo escopo é rejeitado com
    mensagem clara; `code` gerado nunca colide com `code` de seed no mesmo
    escopo (sufixo numérico aplicado).
18. **Semeadura idempotente em 2º tenant**: cadastrar um segundo tenant (ou
    rodar o backfill duas vezes) resulta nas mesmas 31 categorias globais por
    tenant, com a unicidade e a ausência de duplicata garantidas pelos
    índices únicos parciais do §2.1/§2.6 (P1-N1) — não por suposição de
    `UNIQUE` com `NULL` — e sem restaurar uma categoria que o tenant já
    renomeou/desativou.
19. **Sem efeito em ledger/contábil (prova negativa por contagem)**: contar
    linhas de `finance.account` e `finance.ledger_entry` antes e depois de
    criar, renomear, desativar e reclassificar categoria — a contagem não
    muda em nenhum dos quatro casos.
20. **Títulos automáticos nascem sem categoria**: título criado pelo
    consumidor do evento do funeral ou por geração de ciclo de plano tem
    `category_id = null`; aparece como "Sem categoria" no relatório/lista.
21. **Guia, ajuda e HML**: guia do Userguide descreve as duas seções
    (Categorias e placeholder do Plano contábil) com ajuda contextual própria
    e gate `HELP_OK`; o Testador reproduz os critérios 1 a 9-A e 10 a 20
    acima em homologação, com dados preservados e sem marcação demo.
    **Pré-requisito de homologação, não pendência de desenho**: antes de
    iniciar, o Testador confirma em HML a existência de **ao menos 2 CNPJs**
    e de usuários de teste **global**, **restrito a A+B** e **só-leitura**
    (criando-os se faltarem, sem apagar dados existentes) — sem isso, os
    critérios 1, 2, 4, 5, 6, 9-A, 10 e 18 não são comprováveis.

## 6. Premissas adotadas e pontos para revisão

**Premissas adotadas** (decidíveis com base no mapa/ADRs existentes, não
bloqueiam):

- Taxonomia da §1 é ponto de partida editável pelo tenant, não lista fechada;
  "blocos" por segmento são só rótulo de apresentação, todas globais (§1,
  §2.8, decisão do Líder).
- "Uso" (AP/AR/Ambos) é rótulo orientador, não trava a direção do título.
- RLS de `finance.category` segue o padrão vigente pós-#261 (só tenant +
  escopo em código), não o padrão pré-#261 do centro de custo (§2.2).
- Reclassificação segue o mesmo padrão auditado do centro de custo (idempotência,
  `expected_version`, `audit.log`), com as correções de estado (§2.9) e
  motivo obrigatório (§2.9) específicas desta fatia.
- Nenhuma categoria soma permissão nova: tudo em `finance:read`/
  `finance:write`, exceto a regra de escopo de §2.5 (que usa `finance_scope`,
  já existente desde a #261, não uma permissão nova).

**Pontos que realmente dependem do Líder/Ronaldo** (já decididos nesta
correção, registrados para rastreio — não há mais pendência aberta deste
desenho):

- ~~NEEDS INPUT 1 (reclassificar título pago)~~ — decidido: permitido (§2.9).
- ~~NEEDS INPUT sobre semeadura~~ — decidido: opção (a), todas globais (§2.8).
- **NEEDS INPUT 2 (mantido)**: segregar permissão de "cadastrar categoria" da
  de "reclassificar categoria em título" (como existe segregação entre quem
  pede e quem aprova no ADR 0058), ou manter ambas em `finance:write` como
  proposto no §3? Default proposto: manter em `finance:write`, sem nova
  permissão, para não aumentar a superfície de RBAC nesta fatia.
- **NEEDS INPUT 3 (mantido)**: migração de alcance de uma categoria já criada
  (de global para específica de CNPJ, ou vice-versa) fica fora desta fatia
  (§4.3); confirmar que "criar nova e desativar a antiga" é aceitável como
  caminho único, ou se é preciso suportar migração de escopo.

Nenhum dos dois pontos mantidos bloqueia a redação da ADR 0067 nem o início
do trabalho do Engenheiro Go — cada um tem default proposto e pode ser
decidido durante a revisão da ADR sem redesenhar a taxonomia ou o modelo de
alcance.

## 7. O que fica para a ADR 0067

Por decisão do Analista, os seguintes pontos têm desenho de produto fechado
aqui, mas o detalhe técnico de implementação (SQL, grants, triggers) é
redigido na ADR 0067, não neste documento:

- RLS só-tenant de `finance.category` e trigger `assert_category_company()`
  comparando com a empresa do título (§2.2–2.3).
- Seed idempotente: mecanismo exato de backfill em tenants existentes e de
  semeadura em tenants novos (§2.8).
- Grants de `finance.category` (`SELECT/INSERT` + `UPDATE` restrito a `name`,
  `status`, `version`, `updated_at`; sem `DELETE`; `code`/`company_id`/
  `origin` imutáveis) e de `finance.title` (`category_id`,
  `category_reclass_idempotency_key`, `updated_at`, `version`).
- Auditoria de toda mutação de categoria (criar/renomear/desativar/reativar),
  não só da reclassificação de título.
- Trava `SELECT ... FOR SHARE` na categoria, tanto na reclassificação quanto
  no `POST /titles` com `category_id` (§2.9), e o comportamento de conflito
  de `version` entre reclassificações concorrentes de categoria e de centro
  de custo no mesmo título.
- SQL exato dos índices únicos parciais do §2.1/§2.6 (P1-N1) e do `ON
  CONFLICT` do seed (§2.8).
- Mapeamento de SQLSTATE dedicado por tipo de violação de trigger (P3-5).
