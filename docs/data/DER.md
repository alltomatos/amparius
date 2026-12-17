# DER — Amparius

Versão 0.10 · modelo lógico inicial + entidade legal, estabelecimento, onboarding, autenticação OIDC/MFA (ADR 0024), RBAC por grupos e permissão efetiva (ADR 0056), vínculo usuário/CNPJ, nome social (ADR 0013), entitlement (ADR 0007), provedores/modelos/cota de IA (ADR 0008), contrato funerário, ordem de serviço e jornada atômica (ADR 0021), estorno auditado de baixa (ADR 0066). Diagramas em Mermaid; nomes em `snake_case`; toda tabela de negócio carrega `tenant_id`.

> **Decisão de nomes (ADR 0007 §7):** `COMPANY` é a **entidade legal operadora** (CNPJ raiz — a funerária, o cemitério, a floricultura). O subtipo de cadastro de PJ cliente/fornecedor, antes chamado `COMPANY`, passa a se chamar **`PARTY_COMPANY`**. Não existem duas entidades com o mesmo nome. `ESTABLISHMENT` substitui `BRANCH`.

## 1. Núcleo: identidade, cadastro e catálogo

```mermaid
erDiagram
  TENANT ||--o{ COMPANY : operates
  COMPANY ||--o{ ESTABLISHMENT : has
  TENANT ||--o{ APP_USER : employs
  APP_USER }o--o{ ROLE : receives
  APP_USER }o--o{ COMPANY : scoped_to
  ROLE }o--o{ PERMISSION : grants
  APP_USER ||--o{ USER_GROUP : has
  ACCESS_GROUP ||--o{ USER_GROUP : granted_by
  ACCESS_GROUP ||--o{ GROUP_PERMISSION : contains
  COMPANY |o--o{ USER_GROUP : limits
  COMPANY |o--o{ GROUP_PERMISSION : limits
  TENANT ||--o{ PARTY : owns
  PARTY ||--o| PERSON : is
  PARTY ||--o| PARTY_COMPANY : is
  PARTY ||--o{ ADDRESS : has
  PARTY ||--o{ CONTACT : has
  PERSON ||--o| DECEASED : refers_to
  DECEASED ||--o{ FAMILY_LINK : linked
  FAMILY_LINK }o--|| PERSON : relative
  TENANT ||--o{ CATALOG_ITEM : sells
  CATALOG_ITEM ||--o{ PRICE : priced_in
  PRICE_LIST ||--o{ PRICE : contains
  CATALOG_ITEM }o--|| TAX_CLASSIFICATION : classified_as
  COMPANY ||--o{ FUNERAL_CONTRACT : operates
  PARTY ||--o{ FUNERAL_CONTRACT : customer
  DECEASED ||--o{ FUNERAL_CONTRACT : concerns
  FUNERAL_CONTRACT ||--o{ CONTRACT_ITEM : contains
  CATALOG_ITEM ||--o{ CONTRACT_ITEM : snapshot_of
  FAMILY_LINK ||--o{ CONTRACT_FAMILY_MEMBER : included
  FUNERAL_CONTRACT ||--o{ CONTRACT_FAMILY_MEMBER : includes
  FUNERAL_CONTRACT ||--o{ CONTRACT_STATUS_HISTORY : records
  FUNERAL_CONTRACT ||--o{ CONTRACT_INSTALLMENT : schedules
  FUNERAL_CONTRACT ||--o{ SERVICE_ORDER : opens
  SERVICE_ORDER ||--o{ SERVICE_ORDER_STATUS_HISTORY : records
  FUNERAL_CONTRACT ||--o{ FUNERAL_SCHEDULE : has
  SERVICE_ORDER |o--o{ FUNERAL_SCHEDULE : supports
  FUNERAL_LOCATION ||--o{ FUNERAL_RESOURCE : contains
  FUNERAL_LOCATION ||--o{ FUNERAL_SCHEDULE : hosts
  FUNERAL_RESOURCE |o--o{ FUNERAL_SCHEDULE : reserves
  FUNERAL_SCHEDULE ||--o{ SCHEDULE_STATUS_HISTORY : records
  FUNERAL_JOURNEY ||--|| FUNERAL_CONTRACT : integrates
  FUNERAL_JOURNEY ||--|| SERVICE_ORDER : creates
  FUNERAL_JOURNEY ||--|| FUNERAL_SCHEDULE : reserves

  TENANT { uuid id PK
           text name
           text document
           text regime
           text status }
  COMPANY { uuid id PK
            uuid tenant_id FK
            text document
            text name
            text kind
            text status
            timestamptz created_at
            timestamptz updated_at
            timestamptz deleted_at }
  ESTABLISHMENT { uuid id PK
                  uuid tenant_id FK
                  uuid company_id FK
                  text document
                  text name
                  text state_registration
                  text municipal_registration
                  text street
                  text number
                  text city
                  text state
                  text zip
                  bool is_headquarters
                  text status
                  timestamptz created_at
                  timestamptz updated_at
                  timestamptz deleted_at }
  APP_USER { uuid id PK
         uuid tenant_id FK
         text email
         text name
         text status
         bool mfa_enabled
         integer permission_version
         integer version }
  ROLE { uuid id PK
         uuid tenant_id FK
         text code
         text name }
  USER_COMPANY { uuid tenant_id FK
                 uuid user_id FK
                 uuid company_id FK
                 timestamptz created_at }
  USER_ROLE { uuid tenant_id FK
              uuid user_id FK
              uuid role_id FK }
  PERMISSION { uuid id PK
               text resource
               text action }
  ACCESS_GROUP { uuid id PK
                 uuid tenant_id FK
                 text code
                 text name
                 bool system_group
                 integer version
                 timestamptz archived_at
                 timestamptz created_at
                 timestamptz updated_at }
  GROUP_PERMISSION { uuid id PK
                     uuid tenant_id FK
                     uuid group_id FK
                     text module_code
                     text action
                     uuid company_id FK
                     text record_scope
                     timestamptz created_at }
  USER_GROUP { uuid tenant_id FK
               uuid user_id FK
               uuid group_id FK
               uuid company_id FK
               uuid assigned_by FK
               timestamptz assigned_at }
  PARTY { uuid id PK
          uuid tenant_id FK
          text kind
          text name
          text document
          text status }
  PERSON { uuid party_id PK
           date birth_date
           text gender
           text social_name }
  PARTY_COMPANY { uuid party_id PK
                  text trade_name
                  text state_registration
                  text municipal_registration }
  ADDRESS { uuid id PK
            uuid party_id FK
            text street
            text number
            text city
            text state
            text zip
            bool primary }
  CONTACT { uuid id PK
            uuid party_id FK
            text kind
            text value
            bool primary }
  DECEASED { uuid id PK
             uuid person_id FK
             timestamptz death_at
             text death_certificate
             text burial_site }
  FAMILY_LINK { uuid id PK
                uuid deceased_id FK
                uuid person_id FK
                text relation }
  CATALOG_ITEM { uuid id PK
                 uuid tenant_id FK
                 text kind
                 text name
                 text unit
                 bool active }
  PRICE_LIST { uuid id PK
               uuid tenant_id FK
               text name
               date valid_from }
  PRICE { uuid id PK
          uuid item_id FK
          uuid list_id FK
          numeric amount
          date valid_from
          date valid_to }
  TAX_CLASSIFICATION { uuid id PK
                       text ncm
                       text cest
                       text cst
                       text class_trib
                       text service_code
                       date valid_from }
  FUNERAL_CONTRACT { uuid id PK
                     uuid tenant_id FK
                     uuid company_id FK
                     uuid customer_party_id FK
                     uuid deceased_id FK
                     text status
                     numeric total_amount
                     text idempotency_key
                     text request_hash
                     timestamptz created_at
                     timestamptz updated_at }
  CONTRACT_ITEM { uuid id PK
                  uuid tenant_id FK
                  uuid contract_id FK
                  uuid catalog_item_id FK
                  text item_kind
                  text description
                  text unit
                  integer quantity
                  numeric unit_amount
                  numeric total_amount }
  CONTRACT_FAMILY_MEMBER { uuid id PK
                           uuid tenant_id FK
                           uuid contract_id FK
                           uuid family_link_id FK }
  CONTRACT_STATUS_HISTORY { uuid id PK
                            uuid tenant_id FK
                            uuid contract_id FK
                            text from_status
                            text to_status
                            text reason
                            timestamptz changed_at }
  CONTRACT_INSTALLMENT { uuid id PK
                         uuid tenant_id FK
                         uuid contract_id FK
                         int number
                         numeric amount
                         date due_date
                         text status }
  SERVICE_ORDER { uuid id PK
                  uuid tenant_id FK
                  uuid company_id FK
                  uuid contract_id FK
                  text kind
                  text description
                  text status
                  timestamptz scheduled_for
                  timestamptz completed_at
                  text idempotency_key
                  text request_hash
                  int version
                  timestamptz created_at
                  timestamptz updated_at }
  SERVICE_ORDER_STATUS_HISTORY { uuid id PK
                                 uuid tenant_id FK
                                 uuid service_order_id FK
                                 text from_status
                                 text to_status
                                 text reason
                                 timestamptz changed_at }
  SERVICE_ORDER_MUTATION { uuid id PK
                           uuid tenant_id FK
                           uuid service_order_id FK
                           text operation
                           text idempotency_key
                           text request_hash
                           timestamptz created_at }
  FUNERAL_LOCATION { uuid id PK
                     uuid tenant_id FK
                     uuid company_id FK
                     text name
                     text kind
                     text time_zone
                     text idempotency_key
                     text request_hash
                     timestamptz created_at
                     timestamptz updated_at }
  FUNERAL_RESOURCE { uuid id PK
                    uuid tenant_id FK
                    uuid company_id FK
                    uuid location_id FK
                    text name
                    text kind
                    bool active
                    text idempotency_key
                    text request_hash
                    timestamptz created_at
                    timestamptz updated_at }
  FUNERAL_SCHEDULE { uuid id PK
                    uuid tenant_id FK
                    uuid company_id FK
                    uuid contract_id FK
                    uuid service_order_id FK
                    text kind
                    uuid location_id FK
                    uuid resource_id FK
                    timestamptz starts_at
                    timestamptz ends_at
                    text time_zone
                    tstzrange slot
                    text status -- scheduled | confirmed | cancelled | completed
                    text idempotency_key
                    text request_hash
                    int version
                    timestamptz created_at
                    timestamptz updated_at }
  SCHEDULE_STATUS_HISTORY { uuid id PK
                            uuid tenant_id FK
                            uuid schedule_id FK
                            text from_status
                            text to_status
                            text reason
                            timestamptz changed_at }
  SCHEDULE_MUTATION { uuid id PK
                      uuid tenant_id FK
                      uuid schedule_id FK
                      text operation -- update | confirm | cancel | complete
                      text idempotency_key
                      text request_hash
                      timestamptz created_at }
  FUNERAL_JOURNEY { uuid id PK
                    uuid tenant_id FK
                    uuid contract_id FK
                    uuid service_order_id FK
                    uuid schedule_id FK
                    text idempotency_key
                    text request_hash
                    timestamptz created_at }
```

### Contrato funerário (ADR 0016)

`funeral.contract` não duplica cadastro de cliente, falecido ou familiar. O
cliente é uma `party`, o falecido é um `deceased` e os familiares são
`family_link` existentes do mesmo falecido. `contract_item` congela os dados do
item e o valor em centavos para preservar o contrato mesmo que o catálogo mude.
`contract_status_history` é append-only; o agregado e as referências têm RLS
por tenant e também filtram a empresa do contexto na aplicação.

### Ordem de serviço (ADR 0018)

`funeral.service_order` é a unidade operacional aberta a partir de um contrato
ativo. A descrição e o tipo são dados da OS, não uma cópia de party; a outbox
publica somente IDs opacos, estados e datas. `service_order_status_history` e
`service_order_mutation` são append-only e têm RLS por tenant. A empresa do
contexto limita leitura e escrita na aplicação.

### Agenda funerária (ADR 0019)

`funeral.schedule` liga contrato, local e, opcionalmente, OS/recurso por UUIDs
opacos. `starts_at`/`ends_at` são UTC com timezone IANA explícito e formam o
intervalo semiaberto `[starts_at, ends_at)`. O PostgreSQL aplica duas
constraints de exclusão: não há sobreposição do mesmo local nem do mesmo
recurso em estado `scheduled` ou `confirmed`, inclusive sob concorrência. Histórico e
mutação são append-only; todas as cinco tabelas têm RLS por `tenant_id` e a
aplicação filtra `company_id` pelo contexto confiável.

### Jornada contrato → OS → agenda (ADR 0021)

`funeral.journey_mutation` é o registro append-only da idempotência da jornada
FUN-02C. Ele liga por UUID opaco um contrato ativo, uma OS e uma agenda criadas
na mesma transação. A tabela tem RLS por tenant, grants mínimos para
`amparius_app` e impede replay com payload diferente; falha de conflito ou
outbox desfaz os três agregados.

### Nome social e nome de exibição

`party.party.name` permanece o nome civil obrigatório. `party.person.social_name`
é opcional e anulável; ausência ou valor vazio é persistido como `NULL`, sem
backfill dos cadastros existentes. A leitura operacional resolve
`display_name`: usa `social_name` quando não vazio e, caso contrário, usa
`party.party.name`. Pessoa jurídica usa sempre `party.party.name`.

`display_name` é semântica de apresentação, não uma coluna persistida nem
identificador fiscal, chave de deduplicação ou autorização. Contextos formal,
fiscal e de auditoria selecionam explicitamente o nome civil. `DECEASED` e
`FAMILY_LINK` continuam referenciando `PERSON` e não duplicam qualquer nome;
suas leituras resolvem `display_name` na origem.

### Onboarding inicial

### Escopo de autenticação (ADR 0024)

`identity.user_company` é a associação tenant-scoped que limita os CNPJs de um
`app_user` autenticado por OIDC. O subject OIDC é resolvido apenas para usuário
ativo; MFA habilitado e o vínculo usuário/CNPJ são pré-requisitos para compor o
contexto seguro. A autorização lê a permissão efetiva dos grupos
(`identity.user_group` + `identity.group_permission`); `identity.user_role` e
`identity.role` permanecem como semente dos grupos-semente e legado, até uma
fatia de limpeza com decisão própria (ADR 0056).

### RBAC por grupos e permissão efetiva (ADR 0056)

`identity.access_group` é o grupo de acesso do tenant, com `code` único por
tenant e `system_group` para os grupos-semente (`owner`, `admin`, `manager`,
`operator`, `auditor`, `access_manager`). `identity.group_permission` guarda a
matriz: `module_code` + `action`, opcionalmente limitada a uma `company_id`, com
`record_scope` `all` ou `own`. `identity.user_group` liga usuário e grupo,
opcionalmente restrito a uma empresa, e registra quem atribuiu e quando.

A permissão efetiva de `(usuário, módulo, ação, empresa)` é a **união** dos
grupos do usuário, aplicada à **interseção** entre o alcance do vínculo e o
alcance da permissão: vínculo global com permissão da empresa A vale só em A;
vínculo da empresa A com permissão global vale só em A; os dois globais valem
em todo o tenant; empresas diferentes não concedem nada. Grupos só somam
acesso — não existe negação explícita, e `record_scope = 'all'` vence `'own'`.
Nesta versão `own` não é concedível pela API nem aceito pelo middleware: sem
consulta de negócio que filtre por dono, uma flag sem efeito seria pior que a
recusa (fail-closed).

`identity.app_user.permission_version` é incrementado na mesma transação de
qualquer mudança em `user_group` ou `group_permission`, por gatilho. O emissor
próprio (ADR 0048) leva a claim `pver`; toda requisição autenticada compara
`pver` com o valor persistido. Divergência revoga a família de refresh e
responde `403 PERMISSION_VERSION_MISMATCH` — a revogação vale no próximo
clique, sem espera de cache.

Os grupos-semente são imutáveis pela API (`system_group = true`) e seus códigos
são reservados. A administração de acesso obedece à regra de subconjunto: só
concede, edita, atribui ou remove o que o próprio administrador possui, na
mesma empresa. Funções `SECURITY DEFINER` que recebem tenant por parâmetro
(`create_invite`, `link_user_groups_from_roles`) exigem que o tenant seja o
`app.tenant_id` da sessão (migration 0053).

A migration 0056 (RBAC-01C, #148) adiciona `identity.app_user.version`
(concorrência otimista do PATCH administrativo, distinta de
`permission_version`) e `identity.access_group.archived_at` (arquivamento
lógico; nulo = grupo ativo), além do resultado `'disabled'` em
`login_audit_result_check`.

`identity.app_user` é o armazenamento mínimo do usuário do tenant. O vínculo
do proprietário é `identity.user_role` com `role.code = 'owner'` e, desde a
migration 0052, o grupo-semente `owner` em `identity.user_group`. A migration
`0009_identity_onboarding.sql` também cria `identity.onboarding_request`, cuja
chave é global para garantir idempotência do bootstrap e cujo `tenant_id` é
protegido por RLS.

O caminho pré-autenticação chama `identity.create_onboarding` sem receber
`tenant_id`; o banco gera o UUID e cria tenant, empresa, estabelecimento,
usuário, papel e vínculo de grupo na mesma transação. O usuário inicial fica
`pending_auth` e aguarda o provisionamento OIDC/MFA e de `identity.user_company`
descrito no ADR 0024.

### Parcelamento e integração do contrato (ADR 0017)

`funeral.contract_installment` é o snapshot comercial append-only. A soma de
suas parcelas é exatamente `contract.total_amount`; o restante de centavos é
distribuído nas primeiras parcelas. O funeral não cria `finance.title` nem
`finance.installment`: publica `finance.title.requested` v1 e
`fiscal.document.requested` v1 na outbox, ambos com idempotência por contrato.
O consumidor financeiro deve deduplicar pelo evento antes de criar a cobrança;
o consumidor fiscal deve resolver tributos nas tabelas oficiais datadas. Não
existe JOIN entre schemas.

## 2. Espinha dorsal: financeiro e fiscal

```mermaid
erDiagram
  TENANT ||--o{ ACCOUNT : owns
  ACCOUNT ||--o{ ACCOUNT : parent_of
  COMPANY ||--o{ COST_CENTER : owns
  TENANT ||--o{ BANK_ACCOUNT : holds
  COMPANY |o--o{ BANK_ACCOUNT : owns
  TENANT ||--o{ TITLE : has
  COST_CENTER ||--o{ TITLE : classifies
  TITLE ||--o{ INSTALLMENT : split_into
  INSTALLMENT ||--o{ PAYMENT : settled_by
  BANK_ACCOUNT ||--o{ PAYMENT : receives
  TENANT ||--o{ CASH_POINT : registers
  COMPANY |o--o{ CASH_POINT : has
  CASH_POINT ||--o{ CASH_SESSION : opens
  CASH_SESSION ||--o{ CASH_MOVEMENT : records
  TENANT ||--o{ CASH_TOLERANCE : configures
  COMPANY |o--o{ CASH_TOLERANCE : scopes
  CASH_POINT |o--o{ CASH_TOLERANCE : scopes
  PAYMENT ||--o{ LEDGER_ENTRY : posts
  PAYMENT ||--o| PAYMENT_REVERSAL : reversed_by
  TITLE ||--o{ LEDGER_ENTRY : posts
  BANK_ACCOUNT ||--o{ RECONCILIATION : reconciles
  COMPANY ||--o{ FISCAL_CONFIG : configures
  ESTABLISHMENT ||--o{ FISCAL_CONFIG : narrows
  FISCAL_CONFIG ||--o{ CERTIFICATE : uses
  TENANT ||--o{ TAX_RULE : applies
  TENANT ||--o{ FISCAL_DOCUMENT : issues
  COMPANY ||--o{ FISCAL_DOCUMENT : bills_as
  ESTABLISHMENT ||--o{ FISCAL_DOCUMENT : issued_at
  FISCAL_DOCUMENT ||--o{ FISCAL_ITEM : contains
  FISCAL_ITEM ||--o{ TAX_CALC : calculated
  FISCAL_DOCUMENT ||--o{ EMISSION_ATTEMPT : attempted

  BANK_ACCOUNT { uuid id PK
                 uuid tenant_id FK
                 uuid company_id FK nullable
                 text name
                 text kind
                 text bank_code nullable
                 text branch nullable
                 text account_number nullable
                 text status
                 numeric opening_balance
                 date opening_balance_at nullable
                 text idempotency_key nullable }
  TITLE { uuid id PK
          uuid tenant_id FK
          text direction
          uuid party_id FK
          uuid cost_center_id FK nullable
          numeric amount
          date due_date
          text status
          text origin }
  COST_CENTER { uuid id PK
                uuid tenant_id FK
                uuid company_id FK
                text code
                text name
                text status }
  INSTALLMENT { uuid id PK
                uuid title_id FK
                int number
                numeric amount
                date due_date
                text status }
  PAYMENT { uuid id PK
            uuid installment_id FK
            uuid bank_account_id FK
            numeric amount
            timestamptz paid_at
            text method }
  PAYMENT_REVERSAL { uuid id PK
                     uuid tenant_id FK
                     uuid company_id FK nullable
                     uuid payment_id FK
                     uuid installment_id FK
                     uuid settlement_id FK nullable
                     text reason_code
                     text note nullable
                     text idempotency_key
                     numeric payment_amount_reversed
                     numeric penalty_reversed
                     numeric interest_reversed
                     numeric principal_reversed
                     numeric written_off_reversed
                     numeric principal_restored
                     numeric principal_before
                     numeric principal_after
                     uuid reversed_by FK
                     timestamptz reversed_at
                     timestamptz created_at }
  CASH_POINT { uuid id PK
               uuid tenant_id FK
               uuid company_id FK nullable
               text code
               text name
               text status
               int version }
  CASH_SESSION { uuid id PK
                 uuid tenant_id FK
                 uuid point_id FK
                 uuid user_id FK
                 timestamptz opened_at
                 timestamptz closed_at
                 numeric opening_amount }
  CASH_MOVEMENT { uuid id PK
                  uuid session_id FK
                  text kind
                  numeric amount
                  text reason }
  CASH_TOLERANCE { uuid id PK
                    uuid tenant_id FK
                    uuid company_id FK nullable
                    uuid point_id FK nullable
                    text scope
                    numeric amount
                    date valid_from
                    date valid_to nullable
                    int version }
  %% CASH_TOLERANCE invariantes (ADR 0068 D2-D4.3): FK composta
  %% (tenant_id, company_id) -> COMPANY(tenant_id, id); FK composta
  %% (tenant_id, point_id) -> CASH_POINT(tenant_id, id); CHECK point_id
  %% NOT NULL implica company_id NOT NULL AND scope = 'session'; CHECK
  %% amount >= 0; empresa do ponto imutável enquanto houver linha
  %% vinculada; UPDATE restrito a valid_to/version/timestamp; EXCLUDE por
  %% (tenant_id, scope, COALESCE(company_id, zero), COALESCE(point_id,
  %% zero), daterange(valid_from, COALESCE(valid_to, infinity), '[]'));
  %% RLS filtra só por tenant_id, nunca por company_id (escopo financeiro
  %% é filtrado em Go, não em RLS). Grant de UPDATE restrito exige REVOKE
  %% do grant amplo de 0062 antes do GRANT por coluna (ADR 0068 D4.3).
  %% finance.approval (não modelada neste DER) ganha performed_by uuid
  %% nullable para a segregação offline do #276 (origem por jornada: online/
  %% lote = requested_by, mesmo ator comprovado; offline/sincronizado pelo
  %% relay **nunca** lê cash_session.closed_by como fonte de performed_by,
  %% presente ou ausente — sem procedência comprovada, a criação e a
  %% decisão do pedido offline bloqueiam como autoria indeterminada,
  %% suspensão temporária por decisão do Líder — ver ADR 0068 D5.1 para a
  %% guarda unificada online-aberto/fechado-ou-indeterminado: carrega o
  %% pedido de finance.approval pelo tenant + approval_id da decisão, trava a
  %% sessão por FOR UPDATE e resolve a empresa pelo ponto; approval_decision
  %% só tem id, tenant_id, approval_id, decision, decided_by, decided_at,
  %% note) e, sempre
  %% gravados no instante da
  %% criação do pedido (nunca condicional; NULL só em pedido anterior a esta
  %% mudança), tolerance_applied_cents/tolerance_applied_level como
  %% snapshot da política aplicada (ADR 0068 D4.1) — replicados também em
  %% cash_session/cash_batch no fechamento definitivo, direto ou pós-
  %% decisão, igualmente NULL só para fechamento legado. CASH_TOLERANCE,
  %% approval, cash_session e cash_batch recebem todo o schema da fase 2 na
  %% fase 1 aditiva do rollout; a publicação/resolução de regras granulares
  %% fica ativa só depois que não há binário antigo, cujo resolvedor ignora
  %% company_id/point_id.
  LEDGER_ENTRY { uuid id PK
                 uuid tenant_id FK
                 uuid account_id FK
                 date competence
                 numeric debit
                 numeric credit
                 text source }
  FISCAL_CONFIG { uuid id PK
                  uuid tenant_id FK
                  uuid company_id FK
                  uuid establishment_id FK nullable
                  text regime
                  text environment
                  char uf nullable
                  char municipality_code nullable
                  text series_nfse
                  text series_nfe
                  text state_registration nullable
                  text municipal_registration nullable
                  text status
                  int config_version
                  date valid_from
                  date valid_to nullable }
  CERTIFICATE { uuid id PK
                uuid tenant_id FK
                uuid company_id FK
                text kind
                text subject_cn
                text issuer_cn nullable
                char fingerprint_sha256
                timestamptz valid_from
                timestamptz valid_until
                text storage_kind
                text storage_ref
                text status }
  TAX_RULE { uuid id PK
             uuid tenant_id FK nullable_global
             text tax_type
             text regime
             text scope_kind
             text ncm
             text cest
             text cst
             text class_trib
             text cfop
             text service_code
             text municipality_code
             text uf
             text operation_kind nullable
             text simples_annex
             numeric rbt12_from
             numeric rbt12_to
             text basis_kind
             numeric rate
             text rate_unit
             numeric deduction_amount
             numeric base_reduction_percent
             date valid_from
             date valid_to
             text source_kind
             text source_name
             text source_url
             text source_version
             date source_published_at
             char source_hash
             uuid import_batch
             int version }
  FISCAL_DOCUMENT { uuid id PK
                    uuid tenant_id FK
                    uuid company_id FK
                    uuid establishment_id FK
                    text kind
                    text series
                    int number
                    text status
                    text contingency_mode
                    uuid party_id FK
                    numeric total
                    timestamptz issued_at
                    bytea xml_raw
                    char xml_hash }
  FISCAL_ITEM { uuid id PK
                uuid document_id FK
                uuid item_id FK
                numeric quantity
                numeric unit_price
                numeric total }
  TAX_CALC { uuid id PK
             uuid item_id FK
             text tax_type
             numeric base
             numeric rate
             numeric amount
             uuid rule_id FK
             char rule_source_hash
             jsonb calculation_input
             char calculation_hash }
  EMISSION_ATTEMPT { uuid id PK
                     uuid document_id FK
                     int attempt
                     text idempotency_key
                     text mode
                     text result
                     text protocol
                     bytea request_xml
                     bytea response_raw
                     char request_hash
                     char response_hash }
```

### Centro de custo por CNPJ (ADR 0054)

`finance.cost_center` pertence a uma empresa: `company_id NOT NULL` com FK
composta `(tenant_id, company_id)` para `identity.company`. O código é único por
empresa (`UNIQUE (tenant_id, company_id, code)`), então dois CNPJs do mesmo
tenant podem ter `atendimento`. A RLS exige tenant e empresa (`app.company_id`);
sem empresa no contexto nenhum centro é visível. `finance.title.cost_center_id`
é opcional e validado pelo trigger `finance.assert_cost_center_company` contra a
empresa do contexto — título sem centro continua válido. Na migration `0047`
cada centro existente foi para a empresa ativa mais antiga do tenant; sem
empresa ativa a migration falha em vez de inventar CNPJ.

Reclassificação auditada (migration `0054`, FIN-01D / issue #147, decisão de
Ronaldo opção B): `cost_center_id` de um título existente só muda via `GRANT
UPDATE` restrito a `(cost_center_id, cost_center_reclass_idempotency_key,
updated_at, version)` — nenhuma outra coluna de `finance.title` é gravável
por `amparius_app`. Cada reclassificação grava uma entrada append-only em
`audit.log` (`action = finance.title.cost_center_reclassified`) com
`cost_center_id` antes/depois e um motivo de vocabulário controlado;
concorrência otimista por `version` e `Idempotency-Key` com índice único
parcial impedem reaplicação silenciosa ou corrida entre duas requisições.

### Estorno auditado de baixa (ADR 0066, migration 0077)

`finance.payment_reversal` registra o estorno integral de uma baixa sem
alterar `finance.payment`/`finance.settlement` originais. A tabela é
**append-only** (gatilho rejeita `UPDATE`/`DELETE`) e tem RLS por tenant
(`tenant_id = current_setting('app.tenant_id')::uuid`), FKs compostas para
`finance.payment`, `finance.installment`, `finance.settlement` e
`identity.company`, `UNIQUE (tenant_id, payment_id)` (no máximo um estorno por
pagamento) e `UNIQUE (tenant_id, idempotency_key)`.

Campos: `id`, `tenant_id`, `company_id` (nulo no legado sem CNPJ),
`payment_id`, `installment_id`, `settlement_id` (nulo na baixa legada sem
settlement), `reason_code`, `note` (opcional, até 500 caracteres e nunca
gravada em log/auditoria/outbox), `idempotency_key`,
`payment_amount_reversed`, `penalty_reversed`, `interest_reversed`,
`principal_reversed`, `written_off_reversed`, `principal_restored`,
`principal_before`, `principal_after`, `reversed_by` (usuário do principal),
`reversed_at` e `created_at`. Restrições garantem que o estorno é integral
(`payment_amount_reversed = penalty + interest + principal`), que
`principal_restored = principal_reversed + written_off_reversed` e que
`principal_after = principal_before + principal_restored`.

O motivo controlado vive no domínio `finance_reversal_reason` (tabela
`identity.domain_value`), com os códigos `duplicidade`, `valor_incorreto`,
`forma_incorreta`, `conta_incorreta`, `erro_operacional`,
`solicitacao_cliente` e `outro`. A permissão dedicada
`finance:reverse_payment` (módulo `finance`, ação `reverse_payment`) é semeada
nos grupos `owner`/`admin` e **não** é implicada por `finance:write`; a matriz
de grupos pode concedê-la. O contrato de leitura/estorno está em
`docs/contracts/finance-titles-payments-v1.md`; o efeito no caixa está em
`docs/contracts/finance-cash-sessions-v2.md`.

## 3. Setores: funerário, cemitério e floricultura

> `cremation` é módulo próprio (ADR 0007), **não** sub-funcionalidade de `funeral`; suas entidades (crematório, cremação, urna) são modeladas no módulo `cremation` e não neste bloco inicial.

```mermaid
erDiagram
  TENANT ||--o{ CONTRACT : sells
  CONTRACT ||--o{ SERVICE_ORDER : triggers
  CONTRACT }o--|| FUNERAL_PLAN : uses
  CONTRACT ||--o{ FISCAL_DOCUMENT_REF : bills
  SERVICE_ORDER ||--o| WAKE : schedules
  TENANT ||--o{ CEMETERY : operates
  CEMETERY ||--o{ BLOCK : divided_into
  BLOCK ||--o{ PLOT : contains
  PLOT ||--o{ CONCESSION : granted
  PLOT ||--o{ BURIAL : receives
  BURIAL ||--o| EXHUMATION : may_have
  TENANT ||--o{ ARRANGEMENT : composes
  ARRANGEMENT ||--o{ ARRANGEMENT_ITEM : uses
  TENANT ||--o{ ORDER : sells
  ORDER ||--o{ ORDER_ITEM : contains
  ORDER ||--o| DELIVERY : delivered_by
  TENANT ||--o{ LOT : tracks
  LOT ||--o{ INVENTORY_MOVEMENT : moves

  CONTRACT { uuid id PK
             uuid tenant_id FK
             uuid party_id FK
             uuid deceased_id FK
             numeric total
             text status
             date signed_at }
  FUNERAL_PLAN { uuid id PK
                 uuid tenant_id FK
                 text name
                 numeric monthly
                 text coverage }
  SERVICE_ORDER { uuid id PK
                  uuid tenant_id FK
                  uuid company_id FK
                  uuid contract_id FK
                  text kind
                  text description
                  text status
                  timestamptz scheduled_for }
  WAKE { uuid id PK
         uuid service_order_id FK
         text venue
         timestamptz starts_at
         timestamptz ends_at }
  CEMETERY { uuid id PK
             uuid tenant_id FK
             text name
             text city }
  BLOCK { uuid id PK
          uuid cemetery_id FK
          text code }
  PLOT { uuid id PK
         uuid block_id FK
         text code
         text status
         numeric area }
  CONCESSION { uuid id PK
               uuid plot_id FK
               uuid party_id FK
               date starts_on
               date ends_on
               text status }
  BURIAL { uuid id PK
           uuid plot_id FK
           uuid deceased_id FK
           timestamptz buried_at
           uuid service_order_id FK }
  EXHUMATION { uuid id PK
               uuid burial_id FK
               timestamptz done_at
               text destination }
  ARRANGEMENT { uuid id PK
                uuid tenant_id FK
                text name
                numeric price }
  ORDER { uuid id PK
          uuid tenant_id FK
          uuid party_id FK
          text status
          numeric total }
  DELIVERY { uuid id PK
             uuid order_id FK
             timestamptz window_start
             timestamptz window_end
             text address
             text status }
  LOT { uuid id PK
        uuid tenant_id FK
        uuid item_id FK
        text code
        date expires_on }
  INVENTORY_MOVEMENT { uuid id PK
                       uuid lot_id FK
                       numeric quantity
                       text kind
                       timestamptz moved_at }
  FISCAL_DOCUMENT_REF { uuid id PK
                        uuid contract_id FK
                        uuid fiscal_document_id FK }
```

## 4. Plataforma: sync, IA e auditoria

```mermaid
erDiagram
  TENANT ||--o{ RELAY_NODE : registers
  RELAY_NODE ||--o{ SYNC_OPERATION : produces
  SYNC_OPERATION ||--o| SYNC_CONFLICT : may_raise
  TENANT ||--o{ OUTBOX_EVENT : publishes
  OUTBOX_EVENT ||--o{ OUTBOX_EVENT_ATTEMPT : attempts
  TENANT ||--o{ AI_AGENT : configures
  AI_AGENT ||--o{ AI_RUN : executes
  AI_RUN ||--o{ AI_TOOL_CALL : calls
  AI_AGENT }o--o{ KNOWLEDGE_DOC : uses
  TENANT ||--o{ MCP_SERVER : allows
  TENANT ||--o{ AUDIT_LOG : records
  TENANT ||--o{ CONSENT_RECORD : records

  RELAY_NODE { uuid id PK
               uuid tenant_id FK
               text name
               text fingerprint
               timestamptz last_seen }
  SYNC_OPERATION { uuid id PK
                   uuid node_id FK
                   bigint seq
                   text entity
                   text operation
                   jsonb payload
                   text idempotency_key
                   timestamptz created_at }
  SYNC_CONFLICT { uuid id PK
                  uuid operation_id FK
                  text field
                  jsonb local_value
                  jsonb remote_value
                  text status }
  OUTBOX_EVENT { uuid id PK
                 uuid tenant_id FK
                 text aggregate_type
                 uuid aggregate_id
                 text event_type
                 integer event_version
                 jsonb payload
                 text idempotency_key
                 text status
                 integer attempts
                 integer max_attempts
                 timestamptz next_attempt_at
                 text last_error
                 timestamptz created_at
                 timestamptz processed_at }
  OUTBOX_EVENT_ATTEMPT { uuid id PK
                         uuid tenant_id FK
                         uuid event_id FK
                         integer attempt
                         text outcome
                         text error
                         timestamptz recorded_at }
  AI_AGENT { uuid id PK
             uuid tenant_id FK
             text name
             text role
             text model
             jsonb tool_allowlist }
  AI_RUN { uuid id PK
           uuid agent_id FK
           uuid user_id FK
           text status
           int tokens_in
           int tokens_out
           numeric cost }
  AI_TOOL_CALL { uuid id PK
                 uuid run_id FK
                 text tool
                 jsonb input
                 jsonb output
                 text status }
  KNOWLEDGE_DOC { uuid id PK
                  uuid tenant_id FK
                  text title
                  text source_ref
                  text status }
  MCP_SERVER { uuid id PK
               uuid tenant_id FK
               text name
               text url
               text status }
  AUDIT_LOG { uuid id PK
              uuid tenant_id FK
              uuid actor_user_id FK
              text actor_kind
              uuid company_id FK
              text action
              text resource_type
              uuid resource_id
              text outcome
              text correlation_id
              text trace_id
              jsonb detail
              timestamptz occurred_at
              timestamptz retention_until }
  CONSENT_RECORD { uuid id PK
                   uuid tenant_id FK
                   text subject_type
                   uuid subject_id
                   text purpose_code
                   text legal_basis_code
                   text status
                   text evidence_ref
                   uuid recorded_by_user_id FK
                   timestamptz recorded_at
                   timestamptz retention_until }
```

`audit.log` e `privacy.consent_record` são append-only, têm RLS por tenant e
não carregam PII; `detail` aceita apenas referências/códigos operacionais. A
data `retention_until` é obrigatória e vem da política aprovada, sem prazo
jurídico inventado pelo sistema. Ver ADR 0030 e o contrato
`docs/contracts/audit-lgpd-v1.md`.

> **`AI_AGENT.model` é código estável de modelo, não string livre.** A coluna `model` guarda o `code` do catálogo `ai.ai_model` (ex.: `gpt-4o`, `claude-sonnet-4`), nunca um nome de exibição nem um identificador de provedor. O valor é **referência por código**, resolvida no control plane e validada contra o snapshot de enforcement de IA (`AI_MODEL_ALLOWANCE`) a cada `AI_RUN` — **não há FK entre bancos**, porque `AI_MODEL` vive no control plane e `AI_AGENT` na célula (ADR 0008). Modelo fora da allowlist do snapshot faz o assistente falhar fechado (ver §5).

> **`OUTBOX_EVENT.payload` não carrega PII.** O evento referencia o agregado por UUIDs, enums, dinheiro em centavos e datas; nome, documento, contato e endereço ficam nas tabelas do módulo. A regra é validada no Go (`outbox.ValidatePayloadPrivacy`) e no banco (`outbox.assert_payload_safe`, migration `0025`); o contrato v1 está em `docs/contracts/outbox-event-v1.md`. `OUTBOX_EVENT` e `OUTBOX_EVENT_ATTEMPT` são append-only (DELETE bloqueado) e o evento nasce na mesma transação do agregado.

## 5. Entitlement, módulos e IA — vivem no **control plane**

> **Banco:** os schemas `entitlement` e `ai`, o catálogo `module` e o catálogo de provedor/modelo pertencem ao **Postgres do control plane** (ADR 0005), junto de billing, diretório de tenants e provisionamento. **Nenhuma dessas tabelas existe na célula.** A célula e o relay guardam apenas um **snapshot assinado** de enforcement (ver nota ao final da seção) — não é tabela de negócio.

```mermaid
erDiagram
  TENANT ||--o{ LICENSE_POOL : has_quota
  TENANT ||--|| USER_QUOTA : has_seats
  TENANT ||--o{ LICENSE_ASSIGNMENT : holds
  TENANT ||--o{ ENTITLEMENT_EVENT : audits
  MODULE ||--o{ LICENSE_POOL : pooled_as
  MODULE ||--o{ LICENSE_ASSIGNMENT : licenses
  MODULE ||--o{ ENTITLEMENT_EVENT : concerns
  COMPANY ||--o{ LICENSE_ASSIGNMENT : entitled_by
  COMPANY ||--o{ ENTITLEMENT_EVENT : concerns
  MODULE }o--|| MODULE_KIND : classified_as
  LICENSE_ASSIGNMENT }o--|| LICENSE_STATUS : has
  ENTITLEMENT_EVENT }o--|| ENTITLEMENT_ACTION : performs
  ENTITLEMENT_EVENT }o--|| ENTITLEMENT_ORIGIN : originates_from

  MODULE { text code PK
           text name
           text kind FK
           int sort_order
           bool active }
  MODULE_KIND { text code PK
                text name }
  LICENSE_POOL { uuid id PK
                 uuid tenant_id FK
                 text module_code FK
                 int quota
                 timestamptz updated_at }
  LICENSE_ASSIGNMENT { uuid id PK
                       uuid tenant_id FK
                       text module_code FK
                       uuid company_id FK
                       date valid_from
                       date valid_to
                       text status FK
                       timestamptz created_at
                       timestamptz updated_at }
  LICENSE_STATUS { text code PK
                   text name }
  USER_QUOTA { uuid tenant_id PK
               int seats
               int used
               timestamptz updated_at }
  ENTITLEMENT_EVENT { uuid id PK
                      uuid tenant_id FK
                      text module_code FK
                      uuid company_id FK
                      uuid actor_id
                      text action FK
                      text origin FK
                      timestamptz at }
  ENTITLEMENT_ACTION { text code PK
                       text name }
  ENTITLEMENT_ORIGIN { text code PK
                       text name }
```

**Catálogo `MODULE` — 14 módulos (7 núcleo, 7 opcionais):**

| `kind` | `code` | Observação |
| --- | --- | --- |
| `core` | `identity` | fora da cota |
| `core` | `party` | fora da cota |
| `core` | `catalog` | fora da cota |
| `core` | `finance` | fora da cota |
| `core` | `fiscal` | fora da cota; leitura congelada garantida |
| `core` | `sync` | fora da cota |
| `core` | `reporting` | fora da cota; leitura congelada garantida |
| `optional` | `funeral` | na cota |
| `optional` | `cemetery` | na cota |
| `optional` | `cremation` | na cota; **distinto de `funeral`** |
| `optional` | `floriculture` | na cota |
| `optional` | `inventory` | na cota |
| `optional` | `documents` | na cota |
| `optional` | `ai` | na cota |

**Regras do schema de entitlement:**

- A coluna de módulo é `module_code`, FK para `module.code`; o código é estável e nunca é reciclado. Todos os `text ... FK` de enum acima apontam para a tabela de domínio correspondente (regra 7), nunca para `enum` do Postgres.
- `LICENSE_POOL` é a **cota por módulo por tenant** concedida pelo admin SaaS. A ocupação não é coluna digitada: é contada a partir de `LICENSE_ASSIGNMENT` com licença ativa e período sobreposto à data consultada. Sem linha de pool, a ativação é negada (fail-closed).
- `LICENSE_ASSIGNMENT`: **1 licença = 1 módulo em 1 empresa (CNPJ)**. `company_id` aponta para `COMPANY`; filial **não** recebe licença — herda da empresa. `valid_from`/`valid_to` são `date` (vigência comercial) e são o gancho de cobrança. O índice único parcial `license_assignment_one_active_per_company_uq` (`tenant_id`, `module_code`, `company_id` `WHERE status = 'active'`, migration control `0002`) garante no máximo **uma licença ativa por empresa/módulo**.
- `LICENSE_ASSIGNMENT.version` e `LICENSE_POOL.version` são contadores monotônicos para concorrência otimista; a migration control `0003` adiciona ambos. `MUTATION_IDEMPOTENCY` guarda a chave, operação, hash do pedido e resultado sob RLS para replay sem duplicação.
- `USER_QUOTA`: cota de acessos/usuários do tenant (`seats`), com `used` alimentado pelo reporte de ocupação da célula, não por FK entre bancos. O reporte recusa `used > seats`.
- `ENTITLEMENT_EVENT` é **append-only**: toda ativação/desativação/revogação, por self-service ou admin SaaS, com `actor_id` (usuário do diretório global do control plane, sem FK para a célula) e `at`. Nunca é atualizado nem apagado; os triggers de `0001` bloqueiam mutação inclusive para o owner. O evento é gravado na mesma transação que muda o status da licença.
- `QUOTA_EVENT` é **append-only**, tenant-scoped e RLS: registra ator, módulo, quota anterior, quota nova e instante para cada ajuste administrativo de quota. A API o apresenta no histórico como `quota_adjusted`, sem CNPJ integral ou payload livre.
- **Reativação preserva a linha:** desativar/revogar alteram somente `status` e `updated_at`; reativar reaproveita `id`, `valid_from` e `valid_to` (salvo datas novas informadas explicitamente). Nenhuma operação apaga dado de negócio.
- **Nenhum** desses registros é aceito do corpo da requisição do cliente; `tenant_id` e `company_id` vêm da sessão autenticada.
- **Emissão fiscal** exige cumulativamente: `LICENSE_ASSIGNMENT` vigente para `module_code = 'fiscal'` no `company_id` do fato gerador + `FISCAL_CONFIG`/`CERTIFICATE` daquele `company_id`. Regras de alíquota/CST/NCM continuam vindo exclusivamente das tabelas oficiais datadas (ADR 0004).
- **Snapshot de enforcement (célula e relay):** pacote assinado contendo `version` monotônica e `valid_until` (TTL), derivado destas tabelas. Não vira tabela na célula; o relay aplica **fail-closed** ao expirar e trata `entitlement.revoked` como operação de sync prioritária.

### 5.1 IA — catálogo, allowlist e cota (schema `ai`, ADR 0008)

> **Banco:** schema `ai` no **Postgres do control plane**, ao lado de `entitlement`. Catálogo de provedor/modelo é **global** (registrado pelo admin SaaS); allowlist, cota e consumo são **por tenant e, opcionalmente, por CNPJ**. Nada disto existe na célula: ela recebe apenas o snapshot de enforcement (allowlist + teto + política, com `version` e `valid_until`, fail-closed ao expirar) — ver nota ao final da seção.

```mermaid
erDiagram
  AI_PROVIDER ||--o{ AI_MODEL : offers
  AI_MODEL ||--o{ AI_MODEL_ALLOWANCE : allowed_as
  TENANT ||--o{ AI_MODEL_ALLOWANCE : configures
  COMPANY |o--o{ AI_MODEL_ALLOWANCE : scopes
  TENANT ||--o{ AI_TOKEN_QUOTA : caps
  COMPANY |o--o{ AI_TOKEN_QUOTA : sub_caps
  TENANT ||--o{ AI_USAGE : consumes
  COMPANY |o--o{ AI_USAGE : consumes
  AI_PROVIDER }o--|| AI_PROVIDER_KIND : classified_as
  AI_PROVIDER }o--|| AI_PROVIDER_STATUS : has
  AI_MODEL }o--|| AI_MODEL_KIND : classified_as
  AI_MODEL }o--|| AI_MODEL_STATUS : has
  AI_TOKEN_QUOTA }o--|| AI_QUOTA_PERIOD : measured_in
  AI_TOKEN_QUOTA }o--|| AI_LIMIT_POLICY : applies
  AI_TOKEN_QUOTA }o--|| AI_QUOTA_STATUS : has

  AI_PROVIDER { uuid id PK
                 text code
                 text name
                 text kind FK
                 text api_key_ref
                 text status FK
                 timestamptz created_at
                 timestamptz updated_at }
  AI_MODEL { uuid id PK
             uuid provider_id FK
             text code
             text name
             text kind FK
             int context_window
             numeric input_price_mtok
             numeric output_price_mtok
             text status FK
             timestamptz created_at
             timestamptz updated_at }
  AI_MODEL_ALLOWANCE { uuid id PK
                       uuid tenant_id FK
                       uuid company_id FK
                       uuid model_id FK
                       int fallback_order
                       bool enabled
                       timestamptz created_at
                       timestamptz updated_at }
  AI_TOKEN_QUOTA { uuid id PK
                   uuid tenant_id FK
                   uuid company_id FK
                   numeric cap_amount
                   text period FK
                   text on_limit_policy FK
                   text status FK
                   timestamptz created_at
                   timestamptz updated_at }
  AI_USAGE { uuid id PK
             uuid tenant_id FK
             uuid company_id FK
             date period
             numeric consumed_amount
             bigint tokens_in
             bigint tokens_out
             timestamptz updated_at }
  AI_PROVIDER_KIND { text code PK
                     text name }
  AI_MODEL_KIND { text code PK
                  text name }
  AI_PROVIDER_STATUS { text code PK
                       text name }
  AI_MODEL_STATUS { text code PK
                    text name }
  AI_QUOTA_PERIOD { text code PK
                    text name }
  AI_LIMIT_POLICY { text code PK
                    text name }
  AI_QUOTA_STATUS { text code PK
                    text name }
```

**Tabelas do schema `ai`:**

| tabela | papel | escopo |
| --- | --- | --- |
| `AI_PROVIDER` | catálogo de provedores; `code` estável (`openai`, `anthropic`, `deepseek`) nunca reciclado; `api_key_ref` aponta para o **cofre**, nunca a chave | global (admin SaaS) |
| `AI_MODEL` | catálogo de modelos; `(provider_id, code)` é a chave alternativa estável; preços por 1M tokens são **estimativa de painel** | global |
| `AI_MODEL_ALLOWANCE` | modelo habilitado e sua `fallback_order` no escopo; `company_id` nulo = vale para o tenant todo | tenant/CNPJ |
| `AI_TOKEN_QUOTA` | teto em **R$** + período + política de estouro; `company_id` nulo = teto global do tenant | tenant/CNPJ |
| `AI_USAGE` | consumo acumulado no período, alimentado por reporte da célula; tokens só como referência | tenant/CNPJ |

**Domínios (`code` estável, não `enum` do Postgres):**

| tabela de domínio | códigos |
| --- | --- |
| `AI_PROVIDER_KIND` | `llm`, `embedding`, `rerank` |
| `AI_MODEL_KIND` | `chat`, `embedding`, `rerank` |
| `AI_PROVIDER_STATUS` | `active`, `disabled` |
| `AI_MODEL_STATUS` | `active`, `deprecated`, `disabled` |
| `AI_QUOTA_PERIOD` | `monthly` (único período nesta fatia) |
| `AI_LIMIT_POLICY` | `overage`, `hard_stop` |
| `AI_QUOTA_STATUS` | `active`, `disabled` |

**Regras do schema `ai`:**

- **Chaves de escopo.** `AI_MODEL_ALLOWANCE`, `AI_TOKEN_QUOTA` e `AI_USAGE` têm `tenant_id NOT NULL` + RLS; `company_id` é o nível empresa (CNPJ) e **nulo significa o tenant inteiro**. A unicidade usa dois índices parciais por escopo, porque `NULL` não participa de `UNIQUE` simples: allowlist `(tenant_id, model_id) WHERE company_id IS NULL` e `(tenant_id, company_id, model_id)`; cota `(tenant_id) WHERE company_id IS NULL` e `(tenant_id, company_id)`; consumo `(tenant_id, period) WHERE company_id IS NULL` e `(tenant_id, company_id, period)`.
- **Invariante de cota.** Sub-cota (`company_id` preenchido) só existe **dentro** de um teto global vigente do mesmo tenant e não pode excedê-lo: `sum(sub-cotas ativas) ≤ teto global ativo`. A soma é verificada na escrita da sub-cota e no cálculo do snapshot, nunca presumida.
- **Unidade.** Teto e consumo são **R$** em `NUMERIC(18,2)`; `input_price_mtok`/`output_price_mtok` são `NUMERIC(18,6)` por 1M tokens e servem **só** à estimativa do painel — nunca ao teto (decisão de produto nº 3 do ADR 0008).
- **Política de estouro.** `on_limit_policy` (`overage` ou `hard_stop`) é campo da cota, não código; o control plane compara `AI_USAGE.consumed_amount` contra `AI_TOKEN_QUOTA.cap_amount` e aplica a política do escopo mais específico (CNPJ antes de tenant).
- **Contabilidade por reporte.** `AI_USAGE` é append/upsert por período, alimentado pelo reporte de ocupação da célula (agregação de `AI_RUN.cost`), **sem FK entre bancos** — mesmo padrão de `USER_QUOTA.used`. A célula nunca escreve direto no control plane.
- **Segredo.** `api_key_ref` é referência ao cofre; a chave não entra no banco, em log nem no repositório (AGENTS.md §6).
- **Sem redundância na borda.** `AI_AGENT.model`, `AI_RUN` e `AI_TOOL_CALL` continuam na célula; o catálogo e a cota **não** são replicados como tabela. A enforcement na célula é o snapshot assinado (allowlist + teto + política) com `version` monotônica e `valid_until`; expirou sem renovar → **fail-closed**. Offline → assistente desabilitado, sem consumo de cota.

## 6. Regras de modelagem

1. **Chaves**: `uuidv7` em todas as tabelas; `bigint` sequencial só em log de sync por nó.
2. **Tenant**: `tenant_id NOT NULL` + política RLS `USING (tenant_id = current_setting('app.tenant_id')::uuid)`.
3. **Dinheiro**: `NUMERIC(18,2)`; nunca `float`. Totais recalculados no servidor, não confiados do cliente.
4. **Tempo**: `timestamptz` em UTC; competência fiscal é `date`.
5. **Exclusão**: `deleted_at` (soft delete) em cadastros; ledger, fiscal e auditoria nunca são apagados.
6. **Versionamento**: `version int` em entidades sincronizáveis; `updated_at` sempre.
7. **Enums**: códigos estáveis em tabela de domínio, não `enum` do banco, para permitir evolução.
8. **Partições**: `ledger_entry`, `fiscal_document`, `fiscal_item`, `sync_operation`, `ai_run`, `audit_log`, `entitlement_event` e `ai_usage` por mês (e tenant quando necessário).
9. **Índices**: sempre `(tenant_id, ...)`; busca textual só em `reporting`/índice dedicado.
10. **Fiscal**: `fiscal_document` guarda o XML em object storage com `xml_hash`; o banco guarda metadados e o retorno cru por tentativa.
11. **Empresa e estabelecimento**: `COMPANY` é a entidade legal (CNPJ raiz) e recebe entitlement, `fiscal_config` e `certificate`; `ESTABLISHMENT` (substitui `BRANCH`) é o estabelecimento/filial e herda o entitlement da empresa. Onde o ADR 0003 diz `branch_id`, lê-se `establishment_id`; `company_id` passa a ser escopo secundário adicional nas políticas de acesso.
12. **Fronteira control plane**: `module` e `entitlement` vivem no Postgres do control plane; célula e relay só mantêm o snapshot assinado de enforcement (versão + TTL). Nenhuma cópia de tabela de licença na célula. O mesmo vale para o schema `ai` (ADR 0008): `ai_provider`, `ai_model`, `ai_model_allowance`, `ai_token_quota` e `ai_usage` **não existem na célula nem no relay** — só o snapshot de IA assinado (allowlist + teto + política, `version` + `valid_until`, fail-closed).
13. **Migração fiscal forward-only**: a separação inicial de `fiscal_config`/`certificate` por CNPJ é preservada. A migration `0019_fiscal_config_scope.sql` adiciona id próprio, escopo opcional de `establishment_id`, inscrições e vigência sem editar migrations aplicadas; a configuração não fica somente no tenant.
14. **Fiscal não se estima**: nenhuma coluna deste modelo (nem `tax_rule`, nem `tax_calculation`) carrega alíquota, CST, cClassTrib, NCM ou CFOP fixos; valores vêm de tabela oficial datada, consultada pela data de competência.
15. **Cota de IA é dinheiro, preço de modelo não é.** `ai_token_quota.cap_amount` e `ai_usage.consumed_amount` são `NUMERIC(18,2)` em R$ e governam bloqueio; `ai_model.input_price_mtok`/`output_price_mtok` são `NUMERIC(18,6)` por 1M tokens e alimentam **apenas** a estimativa de tokens do painel. Trocar preço de tabela não muda o teto nem o consumo já registrado.
16. **Código de modelo é referência, não FK entre bancos.** `ai_agent.model` (célula) guarda o `code` de `ai.ai_model`, validado contra o snapshot de IA a cada `ai_run`; os enums de IA são tabelas de domínio (`ai_provider_kind`, `ai_model_kind`, `ai_provider_status`, `ai_model_status`, `ai_quota_period`, `ai_limit_policy`, `ai_quota_status`), nunca `enum` do Postgres. Modelo fora da allowlist vigente faz o run falhar fechado, sem fallback fora do snapshot.
17. **Escopo de IA em dois níveis com `NULL` explícito.** Em `ai_model_allowance`, `ai_token_quota` e `ai_usage`, `company_id IS NULL` é o escopo do tenant inteiro e `company_id` preenchido é o CNPJ; a unicidade usa índice parcial por escopo, nunca `UNIQUE` simples com `NULL`.
18. **Contabilidade de IA é por reporte, não por FK.** `ai_usage` é upsert por `(tenant_id, company_id, period)`, índice `(tenant_id, period)` (mais `company_id` quando filtrado), particionada por mês em `period`; consumo chega do reporte da célula (agregação de `ai_run.cost`), como `user_quota.used`, e nunca é digitado. Sub-cota não pode exceder o teto global do tenant.
19. **Ativação, cota e auditoria de entitlement são transacionais.** `entitlement.license_assignment`, `entitlement.license_pool`, `entitlement.user_quota` e `entitlement.entitlement_event` são lidos/escritos na mesma transação com `app.tenant_id`; a ocupação da cota é calculada por `count(*)` de licenças ativas sobrepostas, não por coluna. O índice único parcial impede duas licenças ativas da mesma empresa/módulo, e reativar atualiza a linha existente sem apagar histórico nem vigência. A migration control é forward-only (`0002_entitlement_activation.sql`).
20. **Calculo tributario guarda hash do snapshot.** `fiscal.tax_calc.calculation_hash` (migration forward-only 0022) registra o SHA-256 do snapshot canonico do motor de tributos. O `calculation_input` continua sendo `jsonb`; o hash fica em coluna propria porque o PostgreSQL nao preserva a forma textual exata do snapshot. Recalcular a mesma entrada com a mesma regra reproduz o mesmo hash; a coluna e nula apenas em linhas anteriores a 0022.
