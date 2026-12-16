# #272 — Plano de contas gerencial e categorias nos títulos

Status: **desenho para revisão** (Líder e Analista), 16/12/2026. Depende de
[#271](https://github.com/alltomatos/amparius/issues/271), homologada com
ressalvas e encerrada em 16/12/2026. Nenhum código, migração, configuração ou
guia é alterado nesta entrega (AGENTS.md §2.7 e §9).

Premissa aprovada por Ronaldo em 16/12/2026: o sistema traz categorias
gerenciais iniciais por segmento (funerária, cemitério, floricultura); o
tenant pode criar, renomear e desativar suas próprias categorias; o plano
contábil fica separado, sem integração contábil nesta fatia; permissões
seguem `finance:read`/`finance:write`.

Referências lidas: [mapa funcional](financeiro-mapa-funcional.md), [ADR
0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md) (modelo de
`title`/`installment`, FKs compostas, padrão de auditoria da reclassificação
de centro de custo), [ADR 0054](../adr/0054-centro-custo-por-cnpj.md) (centro
de custo por CNPJ — categoria segue o mesmo padrão de alcance e de
reclassificação auditada), migration `0047_finance_cost_center_company.sql`,
[decisões de 16/12](financeiro-decisoes-2026-12-16.md).

## 1. Taxonomia inicial

Categorias gerenciais, não contábeis: nome curto em pt-BR, sem jargão
contábil, sem CFOP/NCM/CST. "Uso" indica se a categoria normalmente se aplica
a título a pagar (AP), a receber (AR) ou ambos. `code` é slug estável
(`^[a-z][a-z0-9_]{1,63}$`, mesmo padrão de `reason_code` do ADR 0058) usado
como referência interna; `order` é só exibição.

### 1.1 Compartilhadas (todos os segmentos)

| code | Nome pt-BR | Uso | order |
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
| `outras_receitas` | Outras receitas | AR | 130 |
| `outras_despesas` | Outras despesas | AP | 140 |

### 1.2 Funerária

| code | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `servicos_funerarios` | Serviços funerários | AR | 200 |
| `planos_funerarios` | Planos funerários (assinatura) | AR | 210 |
| `urnas_caixoes` | Urnas e caixões | AP | 220 |
| `transporte_funebre` | Transporte fúnebre | AP | 230 |
| `preparacao_tanatopraxia` | Preparação e tanatopraxia | AP | 240 |
| `flores_coroas_funeral` | Flores e coroas (funeral) | AP | 250 |
| `taxas_cartorio_documentos` | Taxas de cartório e documentos | AP | 260 |

### 1.3 Cemitério

| code | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `venda_jazigos` | Venda de jazigos e gavetas | AR | 300 |
| `taxa_manutencao_perpetua` | Taxa de manutenção/conservação | AR | 310 |
| `servicos_exumacao_translado` | Exumação e translado | AR | 320 |
| `construcao_reforma_jazigo` | Construção e reforma de jazigo | AP | 330 |
| `jardinagem_limpeza` | Jardinagem e limpeza de área | AP | 340 |

### 1.4 Floricultura

| code | Nome pt-BR | Uso | order |
| --- | --- | --- | --- |
| `venda_flores_arranjos` | Venda de flores e arranjos | AR | 400 |
| `compra_flores_insumos` | Compra de flores e insumos | AP | 410 |
| `entrega_frete` | Entrega e frete | AP | 420 |
| `refrigeracao_conservacao` | Refrigeração e conservação | AP | 430 |

Todas vêm pré-cadastradas, ativas, com `origin = seed` (ver §2), e podem ser
renomeadas ou desativadas pelo tenant como qualquer categoria sua — "inicial"
não significa imutável. "Uso" é rótulo de orientação na UI (ex.: aparece
primeiro ao criar título a pagar); não bloqueia seleção na direção oposta,
porque o tenant pode ter uma realidade diferente (ex.: cemitério que registra
excepcionalmente uma venda de jazigo como permuta a pagar). Premissa para
revisão: se o Líder preferir bloquear por direção, é mudança de regra, não de
taxonomia, e cabe no desenho do servidor (§2).

## 2. Alcance e modelo

### 2.1 Entidade e alcance

Nova tabela `finance.category` (nome sugerido; o Engenheiro Go confirma),
mesmo padrão de `finance.cost_center` antes da ADR 0054, mas com alcance
**desde o início** por tenant-wide (global) ou por CNPJ — não precisa de
migração de alcance depois, porque a decisão já nasce assim:

- `company_id uuid NULL`: `NULL` = categoria do tenant (compartilhada entre
  todos os CNPJs); preenchida = específica daquele CNPJ.
- `tenant_id`, `code`, `name`, `direction_hint` (`payable`/`receivable`/`both`
  — o "uso" da §1, não restritivo), `status` (`active`/`inactive`), `origin`
  (`seed`/`tenant`), `display_order`, `version`.
- `UNIQUE (tenant_id, company_id, code)` quando `company_id` não é nulo;
  `UNIQUE (tenant_id, code) WHERE company_id IS NULL` para as globais do
  tenant — permite a mesma categoria existir como global **e**, separadamente,
  uma empresa ter uma categoria própria com código diferente.
- FK composta `(tenant_id, company_id) → identity.company` quando
  `company_id` não é nulo (padrão ADR 0054 §1); RLS por tenant, igual a
  `cost_center`.

### 2.2 Regra de seleção no título

Ao criar ou editar um título com `company_id` conhecido, as categorias
aplicáveis são: **globais do tenant (`company_id IS NULL`, `status='active'`)
+ específicas daquele CNPJ (`company_id = <empresa do título>`,
`status='active'`)**. Mesmo padrão de "global vê o tenant e filtra por
empresa" já decidido para o escopo de usuário (mapa funcional §2, #261).
Título legado sem `company_id` (balde "sem CNPJ" do ADR 0058 §1.1) só enxerga
as categorias globais — nunca categorias de um CNPJ específico, para não
vazar entre empresas.

### 2.3 Validação e rejeição

- Referência a `category_id` de outro tenant: `404` (RLS já nega a leitura).
- Referência a categoria de **outra empresa** (não global, `company_id`
  diferente do título): `422`/`400 VALIDATION_ERROR` — mesmo padrão de
  rejeição cross-company do centro de custo (ADR 0054 §3, trigger
  `assert_*_company`). Sugestão de trigger análogo
  `finance.assert_category_company()`.
- Referência a categoria `inactive`: aceita **apenas** quando é a categoria
  já vinculada ao título e não muda nesta operação (ver §2.5); em criação ou
  troca de categoria, inativa é `409 CATEGORY_INACTIVE`.
- Sem código inventado: cliente sempre referencia `category_id`, nunca texto
  livre.

### 2.4 Unicidade

`code` único por `(tenant, company_id)` como em §2.1. Ao tenant criar uma
categoria com o mesmo nome em CNPJs diferentes (ex. duas filiais com
"manutenção predial" próprias), cada uma tem seu próprio `code`/`id` — o
`code` não precisa ser idêntico entre CNPJs, só único dentro do seu escopo.

### 2.5 Desativar e renomear

- **Desativar**: `status='inactive'`. Títulos já vinculados preservam a
  referência e continuam exibindo a categoria (com indicação visual de
  "inativa" no detalhe — §4). Novos títulos e reclassificações não podem
  escolher a categoria inativa. Reativar é ação simétrica, sem efeito
  retroativo.
- **Renomear**: só `name` muda; `code`, `id` e histórico não mudam. Títulos já
  classificados passam a exibir o novo nome (não há "snapshot" de nome —
  diferente do `plan_contract`, que congela preço; aqui é rótulo, não valor).
- Nenhuma das duas operações apaga ou reclassifica título — são independentes
  da reclassificação (§2.6).

### 2.6 Reclassificação em título existente

Mesmo padrão auditado do centro de custo (ADR 0054 §§3–5, issue #147,
migration `0054_finance_title_cost_center_reclassify.sql`):

- `PATCH /v1/finance/titles/{id}/category` com `Idempotency-Key`,
  `expected_version` (concorrência otimista) e `category_id` novo (ou `null`
  para remover classificação).
- Grant de `UPDATE` restrito às colunas envolvidas
  (`category_id`, `category_reclass_idempotency_key`, `updated_at`,
  `version`) — nenhuma outra coluna de `finance.title` ganha `UPDATE`.
- Trigger valida empresa/alcance (§2.3) antes de gravar.
- Trilha em `audit.log`: `action =
  "finance.title.category_reclassified"`, `resource_type = "finance.title"`,
  `before`/`after` com `category_id` antigo e novo, autor e data — sem texto
  livre.
- **Restrição por estado do título**: título **cancelado** não aceita
  reclassificação (é terminal, consistente com a decisão de 16/12 sobre
  cancelamento — título cancelado não muda mais classificação). Título
  **pago** (todas as parcelas quitadas) aceita reclassificação — categoria é
  rótulo gerencial, não afeta saldo nem caixa; permitir correção de
  classificação após a baixa é útil para relatório por categoria e não altera
  nenhum valor financeiro. Premissa para revisão: se o Líder preferir travar
  reclassificação em título pago também, é mudança de regra de negócio, não
  de modelo — fácil de inverter no handler antes do código.

### 2.7 Campos de dados/contrato sugeridos (sem código)

Para o Engenheiro Go avaliar no desenho do contrato:

- `finance.title` ganha `category_id uuid NULL` (igual ao padrão de
  `cost_center_id`) + `category_reclass_idempotency_key` (igual ao padrão de
  `cost_center_reclass_idempotency_key`).
- `POST/GET /v1/finance/categories`: criar (tenant ou por CNPJ), listar com
  filtro `company_id` (retorna globais + as da empresa), `status`.
- `PATCH /v1/finance/categories/{id}`: renomear e/ou mudar `status`.
- `PATCH /v1/finance/titles/{id}/category`: reclassificar (ver §2.6).
- `GET /v1/finance/titles` e detalhe passam a incluir `category_id` e
  `category_name` (denormalizado só para exibição, resolvido no servidor —
  nunca `JOIN` entre schemas, AGENTS.md §4; `finance.category` é do mesmo
  schema `finance`, então é `JOIN` interno ao módulo, permitido).
- Nenhuma tabela de ledger/conta contábil é criada ou tocada nesta fatia.

**Mudança estrutural**: a criação de `finance.category` e a coluna nova em
`finance.title` é mudança de modelo de dados e **exige ADR antes do código**
(AGENTS.md §2.7), no mesmo espírito do ADR 0054 para centro de custo. Proponho
que o Engenheiro Go/Analista redija essa ADR reaproveitando a estrutura da
0054 (chave composta, RLS, grants mínimos, trigger de validação, trilha de
auditoria), já citando este documento de desenho como origem da taxonomia e
do alcance.

## 3. Permissões e isolamento

| Ação | Permissão | Observação |
| --- | --- | --- |
| Listar categorias aplicáveis | `finance:read` | Mesma leitura financeira comum |
| Criar / renomear / desativar categoria | `finance:write` | Sem permissão nova — reaproveita `finance:write`, igual ao centro de custo |
| Reclassificar categoria em título | `finance:write` | Mesma permissão da criação; não há distinção de "quem reclassifica" versus "quem cadastra categoria" nesta fatia — se o Líder quiser segregar (como fez com aprovação, ADR 0058 D2/L4), é decisão de produto a registrar antes do código |

- RLS por tenant em `finance.category`, igual a `cost_center`: sem
  `app.tenant_id`, zero linhas.
- Escopo de empresa: categoria específica de CNPJ só é visível/editável com
  `app.company_id` daquele CNPJ no contexto (mesma política combinada
  tenant+empresa da ADR 0054 §2, para as linhas com `company_id` não nulo).
  Categoria global (`company_id IS NULL`) é visível a qualquer empresa do
  mesmo tenant.
- **A testar explicitamente** (handoff para o Testador/Go):
  1. tenant externo não vê nem referencia categoria de outro tenant (404);
  2. usuário restrito a um CNPJ não vê categoria específica de outro CNPJ do
     mesmo tenant, mesmo que global apareça para ambos;
  3. usuário sem `finance:write` não cria, renomeia, desativa nem reclassifica
     (403), mas lista normalmente com `finance:read`;
  4. criar título com `category_id` de empresa diferente da do título é
     rejeitado mesmo com `finance:write` válido;
  5. nenhuma tabela de `ledger`/conta contábil recebe escrita ao criar,
     reclassificar ou desativar categoria (prova negativa).

## 4. UX/UI

### 4.1 Onde fica

Financeiro → aba **Plano de contas e categorias** (mapa funcional já lista
essa aba na sequência da fila, hoje "aba informativa" na lista de abas do
Financeiro). Dentro dela, duas seções visualmente separadas:

- **Categorias gerenciais** (ativa nesta fatia): lista, criar, renomear,
  desativar.
- **Plano contábil** (placeholder, cinza/esmaecido, com rótulo "Em
  desenvolvimento — sem integração contábil nesta versão" e sem nenhum
  controle clicável): evita o usuário confundir categoria gerencial com conta
  contábil. Chave i18n própria, nunca reaproveitando texto de categoria.

### 4.2 Lista de categorias

- Tabela com colunas: Nome, Uso (AP/AR/Ambos, badge), Empresa (badge
  "Global" ou nome do CNPJ), Status (Ativa/Inativa), ações (Renomear,
  Desativar/Reativar).
- Filtro por empresa (seletor já existente no shell do Financeiro) e por
  status (padrão: mostrar só ativas, com toggle "mostrar inativas").
- **Vazio**: tenant novo sempre tem as categorias seed — vazio só ocorre se o
  usuário filtrar e nada bater (“Nenhuma categoria encontrada com este
  filtro.”), nunca "nenhuma categoria cadastrada" cru.
- **Carregando**: skeleton de linhas, igual ao padrão de `TitlesTable`.
- **Erro**: mensagem de categoria de erro com retry, sem stack/código cru
  (consistente com a ressalva já registrada contra "erro cru
  errors.AUTH.NO_PERMISSION" noutra fatia — aqui não repetir o problema).
- **Offline**: leitura de categorias **não funciona offline** nesta fatia (a
  tela de título no relay usa cache local de categorias já sincronizadas, se
  houver; criar/editar categoria exige conexão). Aviso explícito: "Criar ou
  editar categorias exige conexão com a internet." — AGENTS.md §1 regra 4.

### 4.3 Formulário criar/renomear

- Modal ou painel lateral com: Nome (obrigatório, até 80 caracteres), Uso
  (seletor AP/AR/Ambos, default conforme segmento se detectável, senão
  "Ambos"), Empresa (seletor "Esta empresa" vs. "Todo o tenant (global)" —
  default "Esta empresa" quando o usuário tem `company_id` ativo; usuário
  global escolhe explicitamente).
- Renomear reaproveita o mesmo formulário com Nome editável e Uso/Empresa
  bloqueados (não migram categoria de escopo depois de criada nesta fatia —
  mudar de global para específica, ou vice-versa, é mudança de identidade e
  fica fora de escopo; se precisar, cria-se nova categoria e desativa a
  antiga).
- Desativar é confirmação simples (diálogo "Desativar categoria 'X'? Títulos
  já classificados continuam mostrando esta categoria."), sem exigir motivo
  (diferente da reclassificação de título, que é registrada no título, não na
  categoria).

### 4.4 Seleção no criar/editar título

- Campo "Categoria" no formulário de título (manual, AP ou AR): combobox
  com busca, mostrando só categorias aplicáveis à empresa do título (§2.2),
  ordenadas por `display_order`, com badge "Global" nas globais. Opcional —
  título sem categoria continua válido (mesma postura do centro de custo).
- Categoria inativa nunca aparece na lista de opções de criação/edição.
- Trocar a empresa do título (quando permitido pelo formulário) limpa a
  categoria selecionada se ela deixar de ser aplicável, com aviso inline.

### 4.5 Exibição no detalhe/lista e reclassificação

- Lista de títulos (Parcelas, Contas a pagar/receber): coluna opcional
  "Categoria" (nome), ocultável conforme preferência de colunas já existente.
- Detalhe do título: campo "Categoria" com o nome atual; se a categoria
  estiver inativa, badge "Inativa" ao lado, sem bloquear a visualização.
- Ação **Reclassificar categoria** no detalhe (botão próximo ao já existente
  padrão de ação do título), abre diálogo com combobox das categorias
  aplicáveis + campo opcional de observação local (não vai para o servidor
  como texto livre — only `reason_code` controlado, se o Go decidir exigi-lo,
  seguindo o padrão do estorno/ADR 0058 §3). Diálogo mostra "De: [categoria
  atual] → Para: [nova]" antes de confirmar.
- Histórico de reclassificações: nova seção "Histórico de categoria" no
  detalhe (análoga a um futuro histórico de centro de custo), lendo
  `audit.log` via endpoint de leitura já existente ou novo endpoint de
  leitura específico — a decidir pelo Go conforme o que a auditoria genérica
  já expõe.
- Título cancelado: ação "Reclassificar categoria" fica desabilitada com
  tooltip "Título cancelado não permite reclassificação."

### 4.6 Acessibilidade, erros e i18n

- Todos os controles novos navegáveis por teclado (Tab/Shift+Tab, Enter para
  confirmar, Esc para fechar diálogo), foco inicial no primeiro campo do
  formulário, foco devolvido ao elemento que abriu o diálogo ao fechar —
  mesmo padrão dos diálogos de estorno/baixa já auditados.
- Contraste e tamanho de alvo conforme WCAG 2.2 AA (já praticado nas outras
  telas do Financeiro).
- Mensagens de erro de API traduzidas para pt-BR, nunca código cru na tela
  (`CATEGORY_INACTIVE`, `VALIDATION_ERROR` etc. viram texto humano).
- Chaves i18n novas sugeridas (pt-BR; es-419 adiado, com fallback pt-BR
  explícito conforme política do mapa funcional §6):
  - `finance.categories.title`, `finance.categories.empty`,
    `finance.categories.loading`, `finance.categories.error_retry`
  - `finance.categories.create`, `finance.categories.rename`,
    `finance.categories.deactivate_confirm`, `finance.categories.reactivate`
  - `finance.categories.scope_company`, `finance.categories.scope_global`
  - `finance.categories.badge_inactive`, `finance.categories.badge_global`
  - `finance.categories.usage_payable`, `finance.categories.usage_receivable`,
    `finance.categories.usage_both`
  - `finance.title.category_field`, `finance.title.category_none`,
    `finance.title.reclassify_category`,
    `finance.title.reclassify_category_confirm`,
    `finance.title.reclassify_category_blocked_cancelled`
  - `finance.chart_of_accounts.placeholder` (placeholder do plano contábil)
  - `finance.categories.offline_write_blocked`

## 5. Critérios de aceite testáveis

1. **Criar categoria global**: usuário com `finance:write` cria categoria com
   `company_id = null`; aparece na lista para qualquer CNPJ do tenant.
2. **Criar categoria por CNPJ**: usuário cria categoria com `company_id = B`;
   aparece apenas para quem está no contexto da empresa B (e para visão
   global filtrada por B); some do contexto da empresa C.
3. **Selecionar no título**: ao criar/editar título da empresa B, a lista de
   categorias mostra as globais + as de B, e não mostra as de C.
4. **Rejeitar fora do escopo**: enviar `category_id` de C num título de B
   retorna erro de validação e não grava a referência.
5. **Rejeitar categoria inativa**: enviar `category_id` inativo na criação ou
   troca retorna `409`; título já classificado com ela antes de desativar
   continua exibindo normalmente.
6. **Isolamento entre tenants**: tenant externo não lista, não referencia e
   não reclassifica com `category_id` de outro tenant (404).
7. **Isolamento por empresa restrita**: usuário restrito a B não vê nem
   referencia categoria exclusiva de C, mesmo sabendo o ID (404 ou 403,
   conforme padrão de erro já adotado nas demais listas financeiras).
8. **Permissão**: usuário só com `finance:read` lista categorias e vê a
   categoria do título, mas não cria, renomeia, desativa nem reclassifica
   (403); recebe aviso compreensível na UI, não erro cru.
9. **Reclassificação auditada**: reclassificar grava `before`/`after`, autor
   e data em `audit.log`; replay com a mesma `Idempotency-Key` e mesmo
   destino não duplica auditoria; destino diferente é conflito.
10. **Bloqueio por estado**: tentar reclassificar título cancelado é rejeitado
    pelo servidor e a UI já desabilita a ação.
11. **Sem efeito em ledger/contábil**: criar, renomear, desativar ou
    reclassificar categoria não grava nem altera nenhuma linha de tabela de
    conta contábil/ledger (prova negativa de ausência de escrita cruzada).
12. **Guia e HML**: guia do Userguide descreve as duas seções (categorias e
    placeholder do plano contábil) e o Testador reproduz os 11 itens acima
    em homologação com mais de um CNPJ e dados preservados, sem marcação
    demo.

## 6. Premissas adotadas e pontos para revisão

**Premissas adotadas** (decidíveis com base no mapa/ADRs existentes, não
bloqueiam):

- Taxonomia da §1 é ponto de partida editável pelo tenant, não lista fechada.
- "Uso" (AP/AR/Ambos) é rótulo orientador, não trava a direção do título.
- Categoria global versus por CNPJ segue exatamente o padrão já aprovado para
  centro de custo (ADR 0054) e para escopo de usuário (#261), sem inventar
  terceiro modelo.
- Reclassificação segue o mesmo padrão auditado já implementado para centro de
  custo (issue #147), reaproveitando `audit.log` e grant restrito por coluna.
- Nenhuma categoria nova soma permissão nova: tudo em `finance:read`/
  `finance:write`.

**Pontos que realmente dependem do Líder/Ronaldo** (não bloqueiam o desenho,
mas mudam a regra se decididos diferente):

- NEEDS INPUT 1: reclassificar categoria em título **pago** deve ser
  permitido (proposta deste desenho, §2.6) ou bloqueado como o centro de
  custo trata título baixado? Default proposto: permitir, porque categoria é
  rótulo gerencial sem efeito em saldo/caixa.
- NEEDS INPUT 2: segregar permissão de "cadastrar categoria" da de
  "reclassificar categoria em título" (como existe segregação entre quem
  pede e quem aprova no ADR 0058), ou manter ambas em `finance:write` como
  proposto no §3? Default proposto: manter em `finance:write`, sem nova
  permissão, para não aumentar a superfície de RBAC nesta fatia.
- NEEDS INPUT 3: a mudança de alcance de uma categoria já criada (de global
  para específica de CNPJ, ou vice-versa) fica fora desta fatia (§4.3);
  confirmar que "criar nova e desativar a antiga" é aceitável como caminho
  único, ou se é preciso suportar migração de escopo.

Nenhum desses três bloqueia o início do desenho de ADR/contrato pelo
Engenheiro Go — cada um tem default proposto e pode ser decidido durante a
revisão sem redesenhar a taxonomia ou o modelo de alcance.
