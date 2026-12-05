# Engenharia — Amparius

Documento interno da equipe. O README da raiz é comercial e não deve conter detalhes técnicos.

## Stack

| Camada | Tecnologia |
|---|---|
| SaaS | Go (binários `api` e `worker`) |
| Borda | Rust (relay local e cliente desktop) |
| Dados | PostgreSQL 16+, Redis 7+, RabbitMQ 3.13+ |
| Arquivos | Object storage S3-compatible (XML, PDF, anexos) |
| IA | Gateway MCP interno + provedores de modelo |

## Forma

Monólito modular: um repositório, dois deploys no SaaS (`api`, `worker`) e um binário de relay. Módulos com schema e contrato próprios; integração por serviço público ou evento versionado. Microsserviço só com ADR e evidência de gargalo.

Implantação por **células** em VPS (ver `docs/architecture/SCALING.md`): cada célula atende um conjunto de tenants; o control plane decide a colocação.

## Estrutura prevista

```
cmd/api/            HTTP do SaaS
cmd/worker/         filas, jobs, emissão fiscal
internal/modules/   identity, party, catalog, finance, fiscal, funeral, cemetery, floriculture, inventory, documents, ai, sync
internal/platform/  banco, fila, cache, auth, observabilidade
migrations/         SQL forward-only
relay/              workspace Rust do relay (papel servidor da loja)
client/             workspace Rust do cliente desktop (papel estação)
docs/               PRD, arquitetura, DER, UML, ADRs, pesquisa
```

## Documentos

- `docs/prd/PRD.md` — produto e escopo
- `docs/architecture/ARCHITECTURE.md` — arquitetura, relay, fiscal, IA
- `docs/architecture/SCALING.md` — células em VPS, capacidade e migração de tenant
- `docs/design/MOCKUPS.md` — telas, decisões visuais e como regenerar
- `docs/design/AI-ASSISTANT.md` — contrato do assistente contextual
- `docs/data/DER.md` — modelo de dados
- `docs/uml/UML.md` — componentes, sequências, estados
- `docs/adr/` — decisões registradas
- `docs/research/receita-federal.md` — RTC e DANFSe
- `docs/roadmap/ROADMAP.md` — fases e critérios de saída
- `AGENTS.md` — regras obrigatórias para agentes e pessoas

## Ambiente

```bash
.\scripts\dev.ps1 up                        # docker compose up -d (Postgres, Redis, RabbitMQ; object storage externo)
go run ./cmd/api                            # SaaS
go run ./cmd/worker                         # worker
cargo run --manifest-path relay/Cargo.toml  # relay (servidor da loja)
cargo run --manifest-path client/Cargo.toml # client (estação)
```

### Bootstrap E2E com um comando único (issue #58 / E2E-01A)

```powershell
.\scripts\bootstrap-e2e.ps1          # sobe o que faltar e (re)aplica migrations + fixtures
.\scripts\bootstrap-e2e.ps1 -Reset   # docker compose down -v antes: ambiente 100% novo (containers e volumes)
```

O script sobe Postgres/Redis/RabbitMQ via `docker compose`, cria os papéis de
aplicação `amparius_app` e `amparius_control_app` (guardados por
`IF NOT EXISTS`, igual ao padrão já usado em `deploy/staging/bootstrap.sh`),
aplica `goose -dir migrations ... up` na célula e `goose -dir migrations/control
... up` no control plane, e carrega `scripts/fixtures/e2e-seed.sql`: um tenant,
uma empresa, um estabelecimento, um usuário owner e um item de catálogo com
preço, todos sintéticos (nome, e-mail `.invalid` e documentos com prefixo
`FIXTURE-`, nunca dado pessoal real — AGENTS.md #5). O script e a fixture são
idempotentes: rodar de novo não duplica papel, migration já aplicada nem
registro de fixture.

**Lacuna encontrada e corrigida por este bootstrap:** nenhuma migration cria o
papel `amparius_app`; `migrations/0007_outbox.sql` e outras fazem
`GRANT ... TO amparius_app` sem guarda, então `goose up` falhava em banco
vazio com `role "amparius_app" does not exist` (reproduzido antes da correção).
O script cria o papel antes de aplicar as migrations, do mesmo jeito que o
bootstrap de staging já fazia; nenhuma migration existente foi editada
(forward-only, AGENTS.md #8).

Credenciais de `POSTGRES_APP_USER`/`POSTGRES_APP_PASSWORD` e
`POSTGRES_CONTROL_APP_USER`/`POSTGRES_CONTROL_APP_PASSWORD` em `.env.example`
são valores fixos de DEV local, nunca segredo de produção (AGENTS.md #6); o
`.env` continua fora do controle de versão.

### Relay RELAY-01C

O `relay::sync::SyncEngine` lê operações pendentes em ordem de `seq` e recebe um
`SyncTransport` injetado. Queda ou timeout mantém a operação pendente, registra um
código técnico sem PII e permite replay com o mesmo `operation_id`. Uma rejeição
fiscal marca a operação como `failed` e cria uma `ReviewTask` tenant-scoped para
revisão explícita. O adaptador de rede autenticado, com timeout, retry limitado e
jitter concretos, ainda é uma fatia posterior; os testes atuais são determinísticos
e não são integração real com o SaaS.

Contrato: `docs/contracts/relay-sync-v1.md`. ADR:
`docs/adr/0026-relay-sync-reconexao-revisao-fiscal.md`.

### Relay RELAY-02A: protocolo de sincronização

`relay/src/protocol.rs` define `SyncEnvelope` com `protocol_version` e
`event_version` iguais a `1`, `event_id` opaco, `tenant_id`, `origin_node`, `seq`,
`idempotency_key`, `content_hash` e payload. O envelope é derivado de uma operação
da fila com `SyncEnvelope::from_operation`, que recalcula hash e identificador e
falha fechado se a operação foi adulterada. `SyncTransport` mantém `submit` para
os adaptadores da RELAY-01C e adiciona `submit_versioned`; o engine passa a montar
o envelope e chamar a variante versionada, cujo padrão delega ao método antigo.

O receptor de referência, `SyncReceiver`, é vinculado a um tenant e aplica eventos
em ordem estrita por `(tenant_id, origin_node)`. Duplicata exata devolve
`duplicate` com o cursor original; intervalo devolve `out_of_order` com
`expected_seq`; mesma posição ou `idempotency_key` com conteúdo diferente devolve
`conflict` sem sobrescrever; tenant divergente, versão desconhecida ou envelope
adulterado devolvem `rejected`. O cursor do receptor só avança em `applied`, e
reaplicar o lote inteiro após reconexão não duplica evento.

Testes: `protocol::tests::*` cobrem round-trip do envelope, versão desconhecida,
adulteração, tenant, ordem, duplicidade, conflito de sequência, conflito de
idempotência, origens independentes e replay do lote. `sync::tests::*` inclui
`versioned_transport_receives_protocol_envelope_without_resend_after_sync`, que
prova que o adaptador versionado recebe o envelope e que a segunda execução não
reenvia operação já sincronizada.

Limites: o receptor é uma referência em memória, sem persistência de cursor,
sem buffer de intervalo e sem armazenamento do SaaS. O adaptador HTTP autenticado,
TLS, retry com jitter concreto e a autoridade remota continuam fora deste slice;
a política local de reconciliação está documentada na RELAY-02B abaixo.

Contrato: `docs/contracts/relay-sync-v1.md`. ADR:
`docs/adr/0027-relay-protocolo-sincronizacao-versionado.md`.

## Estado

Fase 1 em andamento: `cmd/api` + `cmd/worker` (Go, health), `relay/` +
`client/` (Rust, health), migrações `identity` e `party/catalog` com RLS,
acesso Go a `party` e `catalog` com tenant obrigatório por transação e teste
real de isolamento PostgreSQL.

### Onboarding inicial de identidade

`migrations/0009_identity_onboarding.sql` adiciona `identity.app_user`,
`identity.role`, `identity.user_role` e `identity.onboarding_request`, todos
com `tenant_id` quando são tenant-scoped, índices iniciados por `tenant_id` e
RLS. O repositório Go fica em `internal/modules/identity`.

O método `identity.Repository.Onboard` não recebe `tenant_id`: chama a função
transacional `identity.create_onboarding`, que gera o UUID, cria o grupo
econômico, a empresa, o estabelecimento e o owner. A chave de onboarding é
idempotente e o mesmo valor com payload diferente falha. A função é um
bootstrap interno pré-autenticação; o usuário criado fica `pending_auth` e
não há senha, sessão, MFA ou vínculo OIDC neste slice. Os dados de
`DevelopmentRequest` (CNPJ e email `.invalid`) são sintéticos.

O `cmd/api` registra `POST /_dev/onboarding` somente quando
`APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`. Sem o opt-in, a API não
abre conexão PostgreSQL no boot por causa desta rota e mantém somente as rotas
base. Essa rota não tem autenticação de produção, exige `Idempotency-Key` e aceita
somente sobreposições conhecidas da carga sintética no corpo JSON; `tenant_id`,
`onboarding_key` e campos desconhecidos são rejeitados. Cidade, estado e CEP
continuam fixos em Fortaleza/CE. A rota não deve ser publicada nem habilitada
em ambiente de produção.

Com o mesmo opt-in, `cmd/api` também registra `POST /_dev/parties` e
`GET /_dev/parties/{id}`. O tenant vem exclusivamente do cabeçalho
`X-Amparius-Development-Tenant-ID`, validado como UUID e injetado no contexto
antes do repositório `party`; `tenant_id` no corpo e campos desconhecidos são
rejeitados. Esta fatia aceita somente `kind=person`, com `name` obrigatório,
`document` opcional e `status` restrito a `active`/`inactive` (padrão
`active`). Toda resposta carrega `X-Amparius-Development-Only: true`. Não há
autenticação de produção, então as rotas não devem ser publicadas.

O cadastro de pessoa aceita `social_name` opcional (ADR 0013). O repositório
persiste o valor em `party.person.social_name`; vazio ou só espaços é
normalizado para ausência (`NULL`) e nunca copia o nome civil. `name` continua
o nome civil e a resposta adiciona, sem remover campos, `civil_name`,
`social_name` (nulo quando ausente) e `display_name` (nome social não vazio
para pessoa; nome civil nos demais casos). Nenhum endpoint aceita
`tenant_id`; o nome social não é usado em identificação, documento ou regra
fiscal.

`PATCH /_dev/parties/{id}` altera somente `social_name` da pessoa: exige o
campo no corpo (texto ou `null`), rejeita `tenant_id` e campos desconhecidos,
recusa pessoa jurídica com `409` e preserva nome civil, documento e
identificadores. `null`, vazio ou só espaços limpam para `NULL`. A alteração
avança `version` e `updated_at` de `party.person` e de `party.party` na mesma
transação e continua restrita ao tenant do cabeçalho.

### HARDEN-01A: autenticação e autorização de produção

`internal/platform/auth` fornece a fronteira fail-closed para rotas de
produção. O bootstrap injeta um `OIDCVerifier`, um `MFAVerifier` e o resolver
de subject da identidade. O subject só é aceito para `app_user` ativo, com
MFA habilitado, `pver` igual a `identity.app_user.permission_version`,
permissão efetiva de grupo e vínculo `identity.user_company`; o `company_id`
não vem do corpo nem de cabeçalho.

Use `http.AuthenticatedRoute` para montar uma rota com a permissão fina. O
middleware fixa `tenant_id` e `company_id` no contexto antes do caso de uso e
retorna `401`, `403` ou `503` sem revelar PII, tokens ou detalhes do provedor.
O contrato completo está em `docs/contracts/auth-http-v1.md` e a decisão em
`docs/adr/0056-rbac-grupos-permissoes-efetivas.md`.

O adaptador externo OIDC/MFA e a migração individual dos handlers existentes
de `/_dev/*` para rotas autenticadas continuam pendentes; até essa integração,
essas rotas só podem permanecer no opt-in de desenvolvimento.

### Cadastro dev-only de falecido

Com o mesmo opt-in (`APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`), a API
registra `POST /_dev/deceased` e `GET /_dev/deceased/{id}`. O tenant é aceito
somente pelo cabeçalho `X-Amparius-Development-Tenant-ID`; `tenant_id` no corpo
e campos desconhecidos são rejeitados. O POST exige `person_id` de uma pessoa
física já existente no tenant e `death_at` em RFC3339. `death_certificate` e
`burial_site` são opcionais, normalizados para ausência quando vazios e
limitados a 200 runas por segurança de transporte; o limite não representa
regra legal. Pessoa inexistente ou de outro tenant responde `404` sem revelar
qual caso ocorreu; pessoa jurídica responde `409`. O endpoint não cria party ou
person implicitamente nem cria vínculo familiar: o vínculo é uma fatia separada,
descrita abaixo.

O POST devolve `201` com cabeçalho `Location: /_dev/deceased/{id}` e envelope
`{"status":"ok","deceased":{...}}`; o GET devolve `200` com o mesmo envelope.
Erros usam `{"status":"error","error":"..."}`: `400` para cabeçalho ou carga
inválidos, `404` para pessoa/falecido não encontrado, `409` para pessoa
jurídica, `405` para método não permitido, `500` para falha inesperada e `503`
quando o serviço não está ligado. `death_at` entra em RFC3339 e sai em
RFC3339Nano. A fatia não inventa dado sintético próprio: `person_id` precisa
apontar para uma pessoa criada pelo fluxo dev de cadastro, e
`death_certificate`/`burial_site` são textos livres fornecidos pelo chamador.

A resposta resolve os nomes na origem e expõe `civil_name`, `social_name` e
`display_name`; `party.deceased` guarda apenas a referência `person_id` e os
dados do óbito, sem duplicar nome. Todas as respostas, inclusive erros, têm
`X-Amparius-Development-Only: true` e `Cache-Control: no-store`. A tabela
existente já possui FK composta e RLS; `migrations/0011_party_deceased_grants.sql`
apenas acrescenta ao papel `amparius_app` os privilégios mínimos que faltavam
para as queries do módulo; `USAGE` em `party` e a leitura de `party.person`
continuam vindo de `0010_party_social_name.sql`. O teste de integração usa uma
role temporária `NOSUPERUSER/NOBYPASSRLS` com somente esse conjunto efetivo e
verifica que ela não pode inserir/atualizar party/person. O padrão dev existente
não usa `Idempotency-Key` nem possui unicidade por pessoa, portanto cada POST
válido cria um novo registro; não foi inventada idempotência sem
coluna/contrato no schema atual.

Os grants de escrita do cadastro base são independentes em
`migrations/0012_party_core_grants.sql`: `SELECT/INSERT/UPDATE` em
`party.party`, sem `DELETE`, porque os endpoints atuais não possuem caminho de
remoção. Essa separação não altera RLS nem concede escrita adicional ao fluxo
de falecido.

Esta fatia cobre apenas parte do RF-004: o cadastro/consulta do falecido e a
resolução de nomes. Familiares ficam na fatia de vínculo familiar descrita a
seguir; consentimento, base legal e retenção definida são tratados pela
plataforma de privacidade da HARDEN-01B; nenhuma política jurídica ou prazo é
inferido pelo cadastro.

### Vínculo familiar dev-only

Com o mesmo opt-in (`APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`), a API
registra `POST /_dev/family-links` e `GET /_dev/family-links/{id}` e grava em
`party.family_link`. Sem o opt-in as duas rotas não são registradas e respondem
`404`; nada abaixo vale em produção.

Tenant e cabeçalhos. O tenant vem somente do cabeçalho
`X-Amparius-Development-Tenant-ID`, validado como UUID não nulo e injetado no
contexto antes do repositório; ausente ou inválido responde `400`. Nenhum
endpoint aceita `tenant_id` no corpo. Todas as respostas, inclusive erros, têm
`X-Amparius-Development-Only: true` e `Cache-Control: no-store`, e não há
autenticação de produção.

Contrato do POST. O corpo é exatamente um objeto JSON e aceita apenas
`deceased_id`, `person_id` e `relation`; `tenant_id` e qualquer campo
desconhecido são rejeitados com `400`, assim como corpo vazio, JSON inválido ou
mais de um JSON. `deceased_id` e `person_id` são UUIDs obrigatórios e
`relation` é texto obrigatório, aparado nas pontas e limitado a 40 runas — limite
de transporte, não regra legal. Nem o falecido nem o familiar são criados
implicitamente: `deceased_id` precisa apontar para `party.deceased` existente e
`person_id` para `party.party` com `kind=person` e a linha companheira em
`party.person`, ambos no mesmo tenant.

Códigos. `deceased_id` inexistente ou de outro tenant responde `404`, assim como
`person_id` inexistente ou de outro tenant — a resposta não revela qual caso
ocorreu. `person_id` de pessoa jurídica responde `409`. `relation` é validada
contra o domínio ativo `party_family_relation` em `identity.domain_value`; valor
fora do domínio responde `400` antes de qualquer escrita. A validação fica no
repositório, na mesma transação tenant-scoped do INSERT, e o trigger
`party.validate_family_link_domains` continua como rede de segurança.

Respostas. O POST devolve `201` com `Location: /_dev/family-links/{id}` e
envelope `{"status":"ok","family_link":{...}}`; o GET devolve `200` com o mesmo
envelope, `404` quando o vínculo não existe no tenant do cabeçalho e `400`
quando o `id` da rota não é UUID válido. Erros usam
`{"status":"error","error":"..."}`: `400` para cabeçalho/carga/relação/id
inválidos, `404` para falecido, familiar ou vínculo não encontrado, `409` para
pessoa jurídica, `405` com `Allow` para método não permitido, `500` para falha
inesperada e `503` quando o serviço não está ligado. Apenas leitura e criação
existem: não há `PATCH` nem `DELETE` nesta fatia.

Nomes e persistência. A resposta resolve os nomes na origem e expõe, em cada
lado do vínculo, `id`, `civil_name`, `social_name` e `display_name`;
`party.family_link` guarda apenas `deceased_id`, `person_id` e `relation`, sem
coluna de nome, e o teste de integração verifica isso em `information_schema`.
O teste também confirma que o POST não cria `party` implícita.

Migration 0013. A tabela já existe desde `0002_party_catalog.sql`, com FK
composta por tenant, RLS e `UNIQUE (tenant_id, id)`;
`migrations/0013_party_family_link_grants.sql` só ajusta permissões do papel de
aplicação, sem alterar modelo, política ou dados. Concede ao papel `amparius_app`
`SELECT/INSERT` em `party.family_link` — sem `UPDATE`/`DELETE`, porque a fatia
não expõe alteração nem remoção — e `SELECT` em `identity.domain_value`, leitura
global e somente leitura exigida tanto pela validação quanto pelo trigger na
inserção. `USAGE` em `identity` vem de `0009`, por isso não é repetido nem
revogado no Down, que revoga exatamente os dois `GRANT SELECT/INSERT` acima.

Teste. O teste de integração usa uma role temporária
`NOSUPERUSER/NOBYPASSRLS` com os grants da 0013 mais o mínimo que as queries do
módulo exigem (`SELECT` em `party.party`, `party.person` e `party.deceased` e
`EXECUTE` em `public.uuidv7()`), valida os privilégios por
`has_table_privilege`/`has_function_privilege` e prova isolamento cruzado entre
tenants.

Sem idempotência. Não há `Idempotency-Key`, chave de idempotência persistida nem
unicidade por (falecido, familiar, relação) nesta fatia: a única unicidade da
tabela é `(tenant_id, id)`. Como no cadastro dev de falecido, cada POST válido
cria um novo vínculo e a repetição não é deduplicada. A decisão acompanha o
contrato dev existente e não inventa idempotência sem coluna, chave ou
unicidade definidas no schema; a deduplicação de vínculos fica para um slice
próprio, com regra de negócio e migração.

RF-004 parcial. Com este vínculo, o RF-004 continua **parcial**: cadastro e
consulta do falecido, vínculo com familiares existentes e resolução de nomes
estão cobertos. A HARDEN-01B agora fornece a trilha e o armazenamento de
consentimento/base legal/retenção, mas a aplicação de política por caso de uso,
expurgo, anonimização e atendimento ao titular continuam fora desta fatia.

### Catálogo dev-only

Com o mesmo opt-in (`APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`), a API
registra a fatia vertical mínima de catálogo:

- `POST /_dev/catalog/items`, `GET /_dev/catalog/items` e
  `GET /_dev/catalog/items/{id}`;
- `POST /_dev/catalog/price-lists`, `GET /_dev/catalog/price-lists` e
  `GET /_dev/catalog/price-lists/{id}`;
- `POST /_dev/catalog/prices`, `GET /_dev/catalog/prices` e
  `GET /_dev/catalog/prices/{id}`.

Sem o opt-in nenhuma dessas rotas é registrada e todas respondem `404`. A fatia
usa as tabelas já existentes em `0002_party_catalog.sql`; `0002` não foi
editada e `catalog.tax_classification` não é lida nem escrita.

Tenant e contrato. O tenant vem somente do cabeçalho
`X-Amparius-Development-Tenant-ID`, validado como UUID não nulo e injetado no
contexto antes do repositório; ausente ou inválido responde `400`. Esse
cabeçalho é checado antes do despacho por rota, então falta ou formato inválido
devolve `400` mesmo quando o método ou o recurso também estariam errados.
Nenhuma rota aceita `tenant_id` no corpo: o corpo é exatamente um objeto JSON,
limitado a 16 KiB, e campos desconhecidos são rejeitados com `400`, assim como
JSON inválido ou mais de um JSON. As respostas deste handler, inclusive erros,
têm `Content-Type: application/json`, `X-Content-Type-Options: nosniff`,
`X-Amparius-Development-Only: true` e `Cache-Control: no-store`; não há
autenticação de produção, e a requisição não precisa declarar
`Content-Type`.

Itens. O POST exige `kind`, `name` e `unit`; `active` é opcional e assume
`true`. `kind` e `unit` são validados contra os domínios ativos
`catalog_item_kind` e `catalog_unit` de `identity.domain_value` na mesma
transação tenant-scoped da escrita; valores fora do domínio respondem `400` e o
trigger `catalog_item_validate_domains` continua como rede de segurança. `name`
é aparado e limitado a 200 runas — limite de transporte, não regra legal. O POST
devolve `201` com `Location: /_dev/catalog/items/{id}` e envelope
`{"status":"ok","item":{...}}`.

Listas de preços. O POST exige `name` (até 200 runas) e `valid_from` em ISO
date (`AAAA-MM-DD`); devolve `201` com `Location:
/_dev/catalog/price-lists/{id}` e envelope `{"status":"ok","price_list":{...}}`.

Preços. O POST exige `item_id` e `list_id` (UUIDs) e `valid_from` em ISO date;
`valid_to` é opcional e, quando presente, também precisa estar em ISO date e não
pode ser anterior a `valid_from`; formato inválido responde `400`.
`item_id` e `list_id` precisam existir no mesmo tenant; referência de outro
tenant ou inexistente responde `404` sem revelar qual caso ocorreu, e a FK
composta por tenant permanece como rede de segurança. `amount_cents` é
obrigatório e aceita somente literal JSON inteiro: string, decimal, expoente,
`null` e valor negativo respondem `400`. O valor é gravado como
`NUMERIC(18,2)` a partir de centavos `int64`, sem `float`; a resposta devolve
`amount_cents` como inteiro e `valid_to` como `null` quando ausente. O POST
devolve `201` com `Location: /_dev/catalog/prices/{id}` e envelope
`{"status":"ok","price":{...}}`.

Listagens. As três listagens aceitam `?limit=` inteiro positivo, com padrão 50
e teto efetivo de 100 linhas no repositório; `limit` ausente usa o padrão e
valor não inteiro ou não positivo responde `400`. Listas vazias serializam como
`[]`, nunca `null`.

Códigos. `400` para cabeçalho, JSON, campo, domínio, data, valor ou `limit`
inválidos; `404` para registro inexistente ou de outro tenant; `405` com
`Allow` para método não permitido; `500` para falha inesperada; `503` quando o
handler recebe serviço nulo — defesa do handler, já que o binário da API sempre
injeta o repositório. Apenas criação e leitura existem: não há `PATCH` nem
`DELETE` nesta fatia.

Migration 0014. `migrations/0014_catalog_dev_grants.sql` concede ao papel
`amparius_app` `USAGE` no schema `catalog` e `SELECT/INSERT` nas três tabelas,
sem `UPDATE`/`DELETE`, porque a fatia não expõe alteração nem remoção. O
`SELECT` em `identity.domain_value`, exigido pela validação e pelo trigger na
inserção, já vem de `0013_party_family_link_grants.sql`; o `USAGE` em `party`,
exigido pela chamada `party.assert_domain_value` do trigger, já vem de
`0010_party_social_name.sql`. Nenhum dos dois é repetido em 0014 para que o
Down não revogue permissão de outra fatia. RLS e políticas de `0002` não foram
alteradas.

Teste. O teste de integração usa uma role temporária
`NOSUPERUSER/NOBYPASSRLS` com os grants da 0014 mais o mínimo que o trigger e as
queries exigem (`SELECT` em `identity.domain_value`, `EXECUTE` em
`public.uuidv7()` e `USAGE` em `party`), valida por
`has_schema_privilege`/`has_table_privilege`/`has_function_privilege` que não há
`UPDATE`/`DELETE` nem escrita em `identity.domain_value`, prova criação/consulta,
isolamento cruzado entre tenants, rejeição de `tenant_id` no corpo e de
`amount_cents` decimal, e confirma o cleanup administrativo com zero tenants
residuais.

Sem idempotência. Não há `Idempotency-Key`, chave persistida nem unicidade
natural além de `(tenant_id, id)`: cada POST válido cria um novo registro e a
repetição não é deduplicada. A fatia acompanha o contrato dev existente e não
inventa idempotência sem coluna ou contrato no schema.

RF-010 parcial. Esta entrega cobre apenas produto/serviço, unidade, lista de
preços e vigência. `NCM`, `CST`, `cClassTrib`, código `LC 116` e a tabela
`catalog.tax_classification` permanecem fora do escopo e o RF-010 continua
**parcial**; nenhum código ou alíquota fiscal foi inferido, criado ou copiado.

`GET /readyz` executa probes reais de PostgreSQL, Redis, RabbitMQ e object storage
S3-compatible por `HeadBucket` assinado e responde 503 enquanto qualquer dependência obrigatória falhar. O control plane
também é verificado quando `AMPA_CONTROL_POSTGRES_DSN` está configurado. O
endpoint não expõe DSN, credenciais nem erro bruto.

## Regras que valem para todo mundo

1. Fiscal não se estima.
2. Toda query passa por RLS com tenant no contexto.
3. Dinheiro em NUMERIC/int64; nunca float.
4. Migração forward-only.
5. Mudança estrutural exige ADR.
6. Nada de segredo no repositório.
7. Pronto exige teste ou evidência.

## Acesso PostgreSQL e RLS

### Control plane e enforcement de entitlement

O control plane usa um PostgreSQL separado, acessado pelo DSN
`AMPA_CONTROL_POSTGRES_DSN`; o DSN da célula (`AMPA_TEST_POSTGRES_DSN`) não
pode ser reutilizado. O pacote `internal/modules/entitlement` lê
`entitlement.module`, `entitlement.license_assignment`, `license_pool` e
`user_quota`, e grava `license_assignment`, `license_pool`, `user_quota` e
`entitlement_event` somente pelo `Service` (issue #21). O `Checker` continua
somente leitura.

O catálogo permite diretamente os módulos `core` ativos. Módulos `optional`
exigem `license_assignment.status = 'active'`, o mesmo `module_code` e
`company_id`, além de `valid_from <= data <= valid_to` (com `valid_to` nulo
permitido). Módulo inexistente/inativo, assignment ausente, vencido ou
revogado bloqueia; falha de banco também bloqueia com erro distinto
`ErrEntitlementUnavailable`.

O checker exige o tenant em `db.WithTenant(ctx, tenantID)` e abre uma transação
que executa `set_config('app.tenant_id', ..., true)` antes da consulta, para
que o RLS do control plane seja efetivo.

#### Contexto confiável de empresa

`db.WithCompany(ctx, companyID)` fixa a empresa/CNPJ autenticada na mesma
camada de escopo de requisição que o tenant; `db.CompanyFromContext` a lê. É
uma primitiva de plataforma, não um campo de payload: nenhum endpoint aceita
`company_id` do corpo, e a empresa só entra no contexto depois da autenticação
(ou, na fase dev, de um cabeçalho explícito, nunca do JSON).

`Checker.Check(ctx, module, at)` deriva **tenant e empresa do contexto**;
`Checker.CheckCompany(ctx, module, companyID, at)` existe apenas para
chamadores internos que já resolveram a empresa de forma confiável (por
exemplo, um worker processando o CNPJ de um documento fiscal). Nos dois
caminhos, módulo `core` não consulta assignment; módulo `optional` exige
assignment ativa e vigente para aquele `company_id`.

Sem tenant ou sem empresa no contexto, a chamada bloqueia com
`ErrEntitlementUnavailable` (falha ao decidir); parâmetro inválido, módulo
inexistente/inativo, assignment ausente/vencido/revogado e empresa de outro
tenant bloqueiam com `ErrModuleDisabled`. Ambos os sentinels continuam
distinguíveis por `errors.Is`.

Como defesa em profundidade contra uma empresa forjada no contexto, o checker
aceita `entitlement.WithCompanyResolver`. O módulo `identity` implementa o
contrato em `Repository.CompanyBelongsToTenant`, consultando
`identity.company` sob RLS: empresa inexistente, excluída ou de outro tenant
devolve `(false, nil)` e nega com `ErrModuleDisabled`; falha de leitura devolve
erro e bloqueia com `ErrEntitlementUnavailable`. O entitlement **não importa**
`identity`; a composição injeta o resolver na construção do checker, no
binário que já tem os dois DSNs (control plane e célula).

#### Composição HTTP dev-only (ENT-01B / issue #20)

Como ainda não existe autenticação de produção, a API compõe o escopo somente
quando a superfície dev-only está habilitada (`APP_ENV=development` e
`ENABLE_DEV_ONBOARDING=true`). `internal/platform/http` lê os headers
`X-Amparius-Development-Tenant-ID` e `X-Amparius-Development-Company-ID`,
coloca o tenant no contexto, valida `identity.company` pelo resolver sob RLS e
só então fixa `company_id` com `db.WithCompany`. Os headers não são autenticação
e não devem ser aceitos em uma rota de produção; nenhum corpo JSON pode definir
tenant ou empresa.

O control plane usa `AMPA_CONTROL_POSTGRES_DSN`, separado de `POSTGRES_DSN`. Se
o DSN estiver ausente ou indisponível, a API permanece viva, mas o endpoint
opcional responde fail-closed com `ENTITLEMENT_UNAVAILABLE` (HTTP 503). O
endpoint mínimo real do módulo opcional é `GET /_dev/funeral/access`: o
enforcement ocorre antes da resposta de domínio; licença ausente, vencida,
revogada, módulo inativo ou empresa fora do tenant resultam em
`ENTITLEMENT_MODULE_NOT_LICENSED` (HTTP 403), enquanto falha de
leitura/indisponibilidade resulta em HTTP 503. Rotas core não passam por esse
gate e continuam preservando suas leituras; nenhuma leitura histórica fiscal ou
de reporting é bloqueada por esta composição.

Esta superfície é uma costura de enforcement, não a implementação do fluxo
produtivo de contratos funerários. A autenticação de produção, o endpoint
administrativo de licenças e os casos de uso persistentes dos módulos opcionais
continuam pendentes e não foram simulados.

O teste de integração do control plane (`AMPA_CONTROL_POSTGRES_DSN`) deve usar
um papel de aplicação sem `SUPERUSER` e sem `BYPASSRLS` (por exemplo,
`amparius_control_app`). Sem esse DSN, o teste é marcado como `SKIP` e o
relatório deve registrar a ausência claramente. A verificação do resolver
(`TestCompanyBelongsToTenantScopesByTenantAndRLS`) usa
`AMPA_TEST_POSTGRES_DSN` para a célula e `AMPA_TEST_POSTGRES_ADMIN_DSN` para o
cleanup administrativo, com o papel de aplicação `amparius_app`.

#### Ciclo de vida, cotas e auditoria (#21)

`entitlement.Service` (`internal/modules/entitlement/service.go`) aplica
ativação, desativação, revogação e reativação, sempre com tenant no contexto e
autor/origem da chamada autenticada (nunca do corpo):

- `Activate` exige módulo `optional` ativo; módulo `core` falha com
  `ErrCoreModuleImmutable`. Sem linha em `license_pool`, falha fechado com
  `ErrQuotaNotConfigured`. A ocupação é `count(*)` de `license_assignment`
  ativa com período sobreposto de **outras** empresas; estourar a cota falha
  com `ErrQuotaExceeded`.
- `Deactivate` e `Revoke` mudam apenas `status`/`updated_at`. `Deactivate`
  sobre licença revogada falha com `ErrInvalidTransition`; repetir o mesmo
  status é no-op (sem evento duplicado). `ErrAssignmentNotFound` cobre a
  ausência de licença.
- `Activate` sobre licença existente **reativa a mesma linha** preservando
  `id`, `valid_from` e `valid_to`; datas só mudam quando informadas
  (`ValidFrom`/`ValidTo`, ou `ClearValidTo` para abrir a vigência). Nenhuma
  operação apaga dado de negócio.
- Toda transição grava `entitlement.entitlement_event` na mesma transação, com
  `actor_id`, `action` (`activated`/`deactivated`/`revoked`), `origin`
  (`self_service`/`admin`) e `at`. Autor nulo retorna `ErrActorRequired`;
  origem fora do catálogo retorna `ErrInvalidRequest`. Falha de banco não
  classificada vira `ErrEntitlementUnavailable` (fail-closed).
- `SetModuleQuota`, `ModuleQuota` (cota + uso na data), `SetUserSeats`,
  `UserQuota` e `ReportSeatUsage` cobrem a cota por módulo e a cota de acessos.
  `SetModuleQuota` recusa cota abaixo das licenças ativas e `SetUserSeats`
  recusa assentos abaixo do uso (`ErrQuotaExceeded`); `ReportSeatUsage` recusa
  `used > seats` (`ErrQuotaExceeded`) e exige cota provisionada
  (`ErrQuotaNotConfigured`). `ListEvents` lê a auditoria sob RLS.

A migration control forward-only `0002_entitlement_activation.sql` cria o
índice único parcial `license_assignment_one_active_per_company_uq`
(`tenant_id`, `module_code`, `company_id` `WHERE status = 'active'`) e concede
os privilégios mínimos ao papel `amparius_control_app`, se ele existir. Ela é
aplicada com `goose -dir migrations/control postgres "$AMPA_CONTROL_POSTGRES_DSN" up`
usando um papel owner; o app não cria índice nem concede grant.

Testes em `internal/modules/entitlement/service_integration_test.go` cobrem
ativação/desativação/revogação/reativação com preservação de linha e vigência,
cota por módulo, cota de assentos, defesa por `CompanyResolver`, idempotência,
versão obsoleta, RLS entre tenants e bloqueio de `UPDATE`/`DELETE` em
`entitlement_event`/`quota_event`. Rodam contra
`AMPA_CONTROL_POSTGRES_DSN` e são `SKIP` sem ele.

A migration forward-only `0003_entitlement_cp06.sql` adiciona `version` às
licenças e pools, a tabela RLS `mutation_idempotency` e a auditoria append-only
`quota_event`. As rotas CP-06 estão em
`docs/contracts/control-plane-entitlement-cp06-v1.md`: leitura exige
`entitlement:read`; escritas administrativas exigem `entitlement:write`,
`Idempotency-Key` e, no `PATCH`, `version`. A empresa do caminho é confirmada
por `identity.Repository.UserCanAccessCompany`; tenant, actor e origem não vêm
do corpo. Detalhe e auditoria são paginados e os erros de concorrência,
idempotência e quota são estruturados.

**Pendente:** autenticação OIDC/MFA de provedor real e bootstrap produtivo;
reporte real de assentos pela célula; snapshot assinado, invalidação e TTL no
relay. A integração PostgreSQL desta fatia permanece `SKIP` sem
`AMPA_CONTROL_POSTGRES_DSN`; a migration 0003 ainda precisa ser aplicada no
banco de integração antes de declarar o ciclo real verde.

#### Painel SaaS: tenants e licenças em `/admin/v1` (ADM-02A, #80)

A migration forward-only `migrations/control/0004_reporting_platform_views.sql`
cria o schema `reporting` com quatro views somente leitura
(`platform_license_pool`, `platform_license_assignment`,
`platform_entitlement_event`, `platform_tenant_summary`), com `GRANT SELECT` ao
`amparius_control_app` e sem `BYPASSRLS`. `controlplane.PlatformReader` lê só
essas views via `db.WithSystemTx`; `controlplane.AdminHandler` serve
`/admin/v1/*` e delega escritas ao `entitlement.Service` com
`db.WithTenant(tenantAlvo)`, `Idempotency-Key`, `version` e `origin=admin`.
As rotas usam `auth.RequirePlatform` (OIDC + MFA + `platform_admin`); em
`cmd/api` o `PlatformAuthenticator` ainda não é montado, então respondem `503`
até existir o adaptador OIDC/MFA de plataforma. Matriz 404 × 503 (provada por
`TestControlPlaneSemAutenticadorRespondeMatrizDeStatus` e
`TestControlPlaneConfiguradoSemAutenticadorFalhaFechado503`): `404` = rota **não
montada** (sem `AMPA_CONTROL_POSTGRES_DSN`, ou `APP_ENV=development` com onboarding
de desenvolvimento); `503 AUTHENTICATION_UNAVAILABLE` = rota montada, mas sem
autenticador (OIDC/MFA); `401` = autenticador presente e bearer inválido. Os dois
valores são intencionais e fail-closed; só a homologação injeta uma identidade de
teste, via `handlerOption` em arquivo `_test.go` (`cmd/api/homolog_control_plane_ui_test.go`),
nunca no binário. UI do control plane contra a API real:
`.\scripts\homolog-control-plane-ui.ps1 [-Serve]` (container descartável, porta 55435). Contrato em
`docs/contracts/platform-admin-licenses-v1.md`; decisões e pendências no ADR
0040. Para a integração, aplique `goose -dir migrations/control ... up` em um
banco **descartável** com o papel `amparius_control_app` criado antes e rode
`go test ./internal/modules/controlplane -run 'Admin|Platform'` com
`AMPA_CONTROL_POSTGRES_DSN`. **Pendente:** diretório de tenants/empresas (view
na célula), OIDC/MFA de plataforma, auditoria durável de leituras.

### FUN-01B: parcelamento e eventos do contrato funerário

`funeral.contract_installment` guarda o snapshot append-only do plano de
parcelas. `ContractPaymentPlan` gera até 120 parcelas com divisão inteira em
centavos, distribui o resto nas primeiras parcelas e calcula vencimentos com
`AddDate`; a soma nunca diverge do total congelado do contrato. Sem plano
explícito, o contrato recebe uma parcela única na data UTC da criação.

A criação grava contrato, parcelas e três eventos na mesma transação:
`funeral.contract.created` v1, `finance.title.requested` v1 e
`fiscal.document.requested` v1. As duas solicitações usam chaves estáveis por
contrato. O payload contém apenas UUIDs, estados, datas e valores em centavos;
o evento fiscal não contém alíquota, CST, cClassTrib ou regra estimada.

`migrations/0027_funeral_contract_installments.sql` habilita RLS e concede ao
`amparius_app` somente `SELECT, INSERT` em `funeral.contract_installment`.
Também adiciona chave de idempotência opcional a `finance.title` para o
consumidor financeiro deduplicar antes de criar cobrança. Os consumidores de
negócio ainda não estão ligados ao worker; esta fatia entrega o contrato de
evento e deixa explícito esse limite.

Evidência unitária e PostgreSQL real:

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
goose -dir migrations postgres 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable' up
go test ./internal/modules/funeral ./internal/modules/finance -count=1
go test ./internal/modules/funeral -run 'TestFuneralContract' -count=1 -v
```

### FUN-01C: ordem de serviço e jornada de atendimento

`funeral.service_order` abre a execução operacional de um contrato `active`.
Os estados são `open`, `in_progress`, `completed` e `cancelled`; a conclusão
é uma operação própria e estados terminais não reabrem. O histórico fica em
`funeral.service_order_status_history`, protegido por trigger append-only.

A criação usa `Idempotency-Key` e `request_hash`. Atualizações e conclusões
registram `funeral.service_order_mutation`, permitindo replay idêntico sem
duplicar alteração, histórico ou evento. A empresa não é recebida no corpo:
é resolvida do contexto e filtrada em toda leitura/escrita junto com RLS por
tenant.

As rotas dev-only são:

- `POST /_dev/funeral/contracts/{contract_id}/service-orders` para abrir;
- `GET /_dev/funeral/contracts/{contract_id}/service-orders` para listar;
- `GET/PATCH /_dev/funeral/service-orders/{id}` para consultar/atualizar;
- `PATCH /_dev/funeral/service-orders/{id}/status` para avançar o estado;
- `POST /_dev/funeral/service-orders/{id}/complete` para concluir.

A busca de cadastro (`GET /_dev/parties?q=...` ou `query=...`) e o POST de
party existentes completam a jornada de busca/cadastro até contrato, parcela e
OS. JSON é estrito, respostas têm `no-store` e erros não expõem PII.

Eventos v1 (`funeral.service_order.created`, `.updated`, `.status_changed` e
`.completed`) são
gravados na mesma transação e levam apenas referências opacas, status e datas.
Não há regra fiscal, cobrança, consumidor de negócio ou operação de agenda
implícita nesta fatia.

Evidência reproduzível, com o Postgres local e `amparius_app` sem
`SUPERUSER/BYPASSRLS`:

```powershell
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' validate
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' up
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
go test ./internal/modules/funeral -count=1
```

O teste real confirmou abertura, update, conclusão, replay sem duplicação,
isolamento por empresa e cleanup. Benchmark de carga de produção e
consumidores de negócio da outbox permanecem fora do aceite desta fatia.

### FUN-02A: agenda, locais e recursos funerários

`migrations/0029_funeral_schedule.sql` adiciona `funeral.location`,
`funeral.resource`, `funeral.schedule`, `funeral.schedule_status_history` e
`funeral.schedule_mutation`. Todas as tabelas têm `tenant_id`, RLS e grants
mínimos para `amparius_app`; a agenda também filtra `company_id` pelo contexto
confiável. Local e recurso são registros operacionais com UUID opaco e chave de
idempotência.

Uma agenda é `wake` ou `burial`, referencia um contrato e um local, e pode
referenciar uma OS e um recurso. `starts_at`/`ends_at` são `timestamptz` UTC e
`time_zone` exige nome IANA. O intervalo é semiaberto `[início,fim)`; duas
constraints `EXCLUDE USING gist` bloqueiam sobreposição do mesmo local ou
recurso enquanto `status IN (scheduled, confirmed)`, inclusive sob
concorrência.
SQLSTATE `23P01` vira `ErrScheduleConflict` sem vazar SQL para HTTP.

Criação, alteração, confirmação e cancelamento usam `Idempotency-Key`; replay
idêntico não duplica agregado, histórico ou outbox, inclusive quando dois
requests iguais chegam em paralelo. O histórico e a trilha de mutações são
append-only e a agenda não pode ser apagada. Os estados são `scheduled`,
`confirmed`, `cancelled` e `completed`; confirmação só parte de `scheduled`, e
cancelamento parte de `scheduled` ou `confirmed`. Eventos v1 são
`funeral.schedule.created`, `.updated`, `.confirmed` e `.cancelled`, somente
com referências opacas, estados, intervalo e timezone. O motivo opcional de
confirmação/cancelamento fica apenas no histórico e não vai para a outbox.

Rotas dev-only: `POST/GET /_dev/funeral/locations`,
`POST/GET /_dev/funeral/resources?location_id=...`,
`POST/GET /_dev/funeral/schedules`,
`GET /_dev/funeral/contracts/{id}/schedules`,
`GET/PATCH /_dev/funeral/schedules/{id}` e
`POST /_dev/funeral/schedules/{id}/confirm` ou `/cancel`. JSON é estrito, respostas têm
`no-store` e erros não expõem PII.

Evidência reproduzível com PostgreSQL real, role `amparius_app`
`NOSUPERUSER/NOBYPASSRLS` e cleanup administrativo:

```powershell
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' up
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
go test ./internal/modules/funeral -run 'TestDevelopmentSchedule|TestFuneralScheduleRealPostgres' -count=1 -v
```

O teste real prova replay, isolamento, cleanup, janela adjacente e corrida
concorrente com um vencedor e um conflito. Fora da fatia ficam recorrência,
feriados, disponibilidade automática, mapa/concessão de cemitério,
autenticação de produção e consumidores de negócio da outbox.

### FUN-02C: jornada atômica contrato, OS e agenda

`migrations/0031_funeral_journey.sql` cria `funeral.journey_mutation`, um
registro append-only de idempotência que liga contrato, OS e agenda por UUIDs
opacos. `POST /_dev/funeral/contracts/{id}/journey` exige contrato `active` e
grava OS, agenda, históricos, mutation e os três eventos v1 na mesma transação.
Replay com o mesmo corpo devolve os mesmos IDs; conteúdo divergente retorna
`409 IDEMPOTENCY_CONFLICT`. Falha de outbox ou conflito de local/recurso faz
rollback dos três agregados.

O payload da jornada é JSON estrito e não aceita `tenant_id` ou `company_id`;
os erros são `INVALID_JOURNEY`, `JOURNEY_REFERENCE_NOT_FOUND`,
`SCHEDULE_CONFLICT`, `IDEMPOTENCY_CONFLICT` ou `OUTBOX_UNAVAILABLE`, sem SQL,
PII ou texto livre. A agenda também valida previamente que a OS opcional
pertence ao mesmo contrato, empresa e tenant.

Evidência reproduzível:

```powershell
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' down
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' up
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
go test ./internal/modules/funeral -run 'TestDevelopmentFuneralJourney|TestFuneralJourneyRealPostgres' -count=1 -v
```

O E2E prova atomicidade, replay sem duplicação, IDs relacionados, eventos v1,
RLS com `NOSUPERUSER/NOBYPASSRLS` e cleanup. Emissão fiscal, consumidor de
negócio, autenticação de produção e relay offline continuam fora da fatia.

### Migration Finance

`migrations/0003_finance.sql` cria o schema `finance` para contas, centros de
custo, contas bancarias, titulos, parcelas, pagamentos, caixa e ledger. Os
codigos de dominio continuam em `identity.domain_value`; a migration nao cria
enums PG. Todas as tabelas carregam `tenant_id` e RLS. `finance.ledger_entry` e
particionado por competencia mensal e, assim como pagamentos e movimentos de
caixa, e append-only. O limite de pagamento e validado no banco em trigger,
bloqueando a parcela durante a soma dos pagamentos para evitar sobrepagamento
por corrida.

Como `0003` ja foi aplicada, `migrations/0015_finance_grants.sql` corrige os
privilegios sem editar a migration original: `amparius_app` recebe `USAGE` em
`finance` e `SELECT, INSERT` nas nove tabelas do modelo. A `0016` remove
`UPDATE, DELETE` que existiam fora do contrato; a `0017` concede somente
`UPDATE` em `finance.installment`, exigido pelo `SELECT ... FOR UPDATE` do
trigger de sobrepagamento. Nao ha `DELETE` para o modelo, e pagamentos,
movimentos, ledger e historico continuam protegidos tambem pelos triggers
append-only/historicos de `0003`. Centros de custo e contas bancarias ja
possuem grants para o modelo, embora o repositorio Go atual ainda nao exponha
casos de uso para eles.

Os repositórios Go de `party`, `catalog` e `finance` usam `internal/platform/db`.
O repositório Finance expõe valores monetários como centavos `int64` e converte
explicitamente para `NUMERIC(18,2)`, mantendo pagamentos, movimentos de caixa e
lançamentos em transações isoladas por tenant. O tenant
é colocado no `context.Context` com `db.WithTenant`; cada operação abre uma
transação e executa `SELECT set_config('app.tenant_id', $1, true)` antes de
qualquer query. Sem tenant no contexto, a operação falha com
`db.ErrTenantRequired`.

O teste de isolamento deve usar `AMPA_TEST_POSTGRES_DSN` apontando para um
papel de aplicação sem `SUPERUSER` e sem `BYPASSRLS`. O teste Finance também
exige `AMPA_TEST_POSTGRES_ADMIN_DSN`, uma segunda conexão administrativa usada
somente no `t.Cleanup` para remover os tenants de teste e seus registros
append-only; sem esse DSN, nenhum dado Finance é criado. O usuário
administrativo `amparius` do Compose é superusuário e não serve para provar RLS,
mas pode ser usado exclusivamente no cleanup. Em ambiente local, após as
migrações, o papel de aplicação pode ser preparado com:

As grants do Finance sao aplicadas por `0015`; a criacao da role e os grants de
`identity`, `party` e `catalog` continuam sendo responsabilidade das
migrations respectivas. O papel deve permanecer `NOSUPERUSER NOBYPASSRLS`.

O segredo não deve ser versionado; o DSN é somente variável de ambiente.

O teste de integração Finance agora comprova os grants efetivos, isolamento
cruzado em todas as tabelas do schema, ledger balanceado, rejeicao de mutacoes,
sobrepagamento concorrente e cleanup administrativo sem residuos. Sem os dois
DSNs, o teste faz `SKIP` antes de criar dados.

Esta subissue (#16 / FIN-01A) entrega o modelo, RLS, grants e invariantes de
banco. A #17 (FIN-01B) entrega a idempotencia persistida e os casos de uso
transacionais de pagamento e caixa. A #18 (FIN-01C) ainda precisa expor o
contrato HTTP dev-only, jornada, JSON estrito, headers/no-store e
observabilidade minima.

Na #17, `finance.payment` e `finance.cash_movement` passam a aceitar uma chave
de idempotencia por tenant, com indice unico e replay que devolve o registro
original sem exigir UPDATE em tabelas append-only. Os metodos
`CreatePaymentIdempotent` e `CreateCashMovementIdempotent` rejeitam chave vazia
ou acima de 200 runas; os metodos legados geram uma chave interna de
compatibilidade. A migration `0018_finance_idempotency.sql` e forward-only.
Autenticação de produção permanece fora desta superfície dev-only.

### API Finance dev-only (#18 / FIN-01C)

Com `APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`, `cmd/api` registra
somente a superfície HTTP dev-only do Finance. Sem os dois valores, as rotas não
existem e respondem `404`. O tenant é aceito exclusivamente em
`X-Amparius-Development-Tenant-ID` e imediatamente colocado no contexto com
`db.WithTenant`; `tenant_id` no JSON é campo desconhecido e é rejeitado.

As rotas mínimas são:

- `POST/GET /_dev/finance/accounts` e `GET /_dev/finance/accounts/{id}`;
- `POST/GET /_dev/finance/titles` e `GET /_dev/finance/titles/{id}`;
- `POST/GET /_dev/finance/installments`, `GET /_dev/finance/installments/{id}`
  e `POST/GET /_dev/finance/titles/{id}/installments`;
- `POST /_dev/finance/payments` para baixa;
- `POST /_dev/finance/cash-sessions` e `GET /_dev/finance/cash-sessions/{id}`;
- `POST/GET /_dev/finance/cash-movements` (a consulta exige `session_id`);
- `POST/GET /_dev/finance/ledger-entries` (a consulta aceita `account_id`).

Os corpos são objetos JSON estritos, limitados a 16 KiB, com datas em
`AAAA-MM-DD`, instantes em RFC3339 e valores somente como inteiros
`*_cents` (`int64`). Campos desconhecidos, JSON duplicado, referências inválidas
e valores monetários em decimal/string são rejeitados. Baixas e movimentos de
caixa exigem `Idempotency-Key`; a chave é encaminhada ao repositório persistente
e um replay devolve o registro original sem duplicação. As FKs compostas do
Finance e o RLS recusam referências de outro tenant.

Toda resposta dessas rotas traz `X-Amparius-Development-Only: true`,
`Cache-Control: no-store`, `Content-Type: application/json` e não expõe a
mensagem SQL ou dados pessoais em erros. O middleware HTTP mantém o
`X-Request-Id` e registra método, rota, status, bytes e duração; não registra
query string nem IP. Nenhuma regra fiscal é criada ou inferida nessa jornada.

Os testes unitários de contrato estão em
`internal/modules/finance/http_test.go`. A prova HTTP PostgreSQL real está em
`internal/modules/finance/http_integration_test.go`: exige
`AMPA_TEST_POSTGRES_DSN` com `amparius_app` (`NOSUPERUSER NOBYPASSRLS`) e
`AMPA_TEST_POSTGRES_ADMIN_DSN` somente para cleanup. Sem essas variáveis o teste
faz `SKIP` antes de criar dados. Com as variáveis, reproduza com:

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://...'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://...'
go test ./internal/modules/finance -run 'TestDevelopmentFinanceHTTPPostgresTenantIsolationAndCleanup' -v -count=1
```

### Migration Fiscal

`migrations/0004_fiscal.sql` cria o schema `fiscal` para a configuração fiscal
por empresa, certificados referenciados por cofre/KMS e regras tributárias
datadas. Os códigos são domínios em `identity.domain_value`, validados por
trigger; não há enums PostgreSQL, alíquotas embutidas nem tabelas de códigos
fiscais nesta etapa.

`migrations/0019_fiscal_config_scope.sql` mantém esse contrato sem editar a
migration aplicada: `fiscal.fiscal_config` passa a ter id próprio, configuração
padrão por empresa ou configuração específica por estabelecimento, inscrições
estadual/municipal e vigência half-open (`valid_from` inclusivo e `valid_to`
exclusivo). A exclusão GiST impede vigências sobrepostas no mesmo escopo. A
FK composta impede associar um estabelecimento a outro CNPJ. O papel
`amparius_app` recebe somente `SELECT/INSERT/UPDATE` nessa tabela; a
`migrations/0020_fiscal_config_company_rls.sql` faz a RLS limitar tenant e
empresa, e o repositório Go exige empresa no contexto.

`fiscal.tax_rule` aceita regras oficiais globais (`tenant_id IS NULL`) somente
para leitura e regras de exceção isoladas por tenant. A vigência usa intervalo
half-open e exclusão GiST para impedir sobreposição da mesma chave lógica.
Regras oficiais são append-only; novas publicações devem ser novas linhas com
fonte, versão, data e hash SHA-256. O motor fiscal (FIS-02A) ja implementa a consulta datada e falha fechado
com `ErrTaxRuleNotFound` quando não encontrar regra oficial datada.

O checker Go consulta somente linhas vigentes em `valid_from <= competência <
valid_to` (ou sem `valid_to`). Se houver regra do tenant, ela tem precedência
explícita sobre a global; uma única candidata é obrigatória e ausência ou
ambiguidade falha fechada. Erros de banco retornam `ErrTaxRuleUnavailable`,
distinto de `ErrTaxRuleNotFound`. O tenant é obrigatório no contexto via
`db.WithTenant`, e a transação configura `app.tenant_id` antes da consulta.
Company/establishment e município devem ser resolvidos pela sessão autenticada
e pelo caso de uso, nunca confiados diretamente ao corpo HTTP. Este slice não
importa nem insere dados tributários oficiais.

As combinações de `tax_type`, escopo e códigos fiscais são validadas no banco;
as formas de cálculo exigem os campos próprios de `basis_kind` (inclusive
faixa do Simples e valor por unidade). Hashes de certificado e regra são
hexadecimais minúsculos; `source_published_at` e `import_batch` identificam a
origem obrigatória de cada regra.

Certificados nunca armazenam senha, PIN, chave privada, PFX, token ou bytes
criptográficos: apenas metadados e uma referência opaca ao Vault/KMS.
`fiscal.certificate.storage_ref` é referência opaca; a migration 0019 registra
essa fronteira também no comentário da coluna. A configuração Go não possui
campo para segredo.

`0005_fiscal_documents.sql` acrescenta a trilha operacional fiscal: `fiscal_document`
e `fiscal_item` particionados por competência mensal, `tax_calc` com entrada e
hash da regra usada no snapshot, e `emission_attempt` com chave de idempotência
por tenant e resposta bruta/hash por tentativa. As migrations forward-only
`0034_fiscal_emission_persistence.sql` e `0035_fiscal_authorized_xml_guard.sql`
também preservam `xml_raw`, `request_xml` e `response_raw` byte a byte. As
tabelas têm RLS, chaves compostas tenant/documento/competência para impedir
referências cruzadas e histórico append-only onde aplicável; nenhum dado
tributário ou seed de alíquota é inserido. Object storage continua disponível
para retenção de arquivos maiores, mas a evidência bruta desta fatia fica
persistida para auditoria e replay.

### Consulta fiscal fail-closed (FIS-01B)

`internal/modules/fiscal/emission_gate.go` resolve, antes de qualquer emissao,
a configuracao vigente e o certificado do CNPJ do fato gerador. A consulta
roda em uma unica transacao com `app.tenant_id` e `app.company_id`; tenant e
empresa vem de `db.WithTenant`/`db.WithCompany`, nunca do corpo HTTP.

Regras do caso de uso:

- a configuracao e avaliada pela competencia (data UTC) em intervalo half-open
  `valid_from <= competencia < valid_to`; `valid_to` nulo significa sem fim;
- `establishment_id` preenchido so e aceito se o estabelecimento pertence ao
  tenant e a empresa do contexto; caso contrario retorna
  `ErrEstablishmentNotInScope`;
- configuracao especifica do estabelecimento tem precedencia sobre a
  configuracao-padrao da empresa quando ambas estao vigentes;
- ausencia, expiracao, status diferente de `active`, ambiguidade ou registro
  malformado bloqueiam a emissao; nunca ha fallback para outra empresa ou para
  o tenant;
- o certificado e avaliado no instante de emissao (`IssuedAt`, ou a competencia
  quando zero) e precisa estar `active`, dentro de `valid_from/valid_until`,
  com `storage_kind` e `storage_ref` preenchidos; senha, PIN, chave, PFX e
  token nao existem no contrato e nunca entram em erro ou log.

Os erros sao sentinelas tipadas e `EmissionErrorCode` traduz para o contrato
HTTP: `ErrFiscalConfigMissing` -> `FISCAL_CONFIG_MISSING` (422);
expiracao/inatividade/ambiguidade/malformacao/competencia invalida/
estabelecimento fora do escopo -> `FISCAL_CONFIG_INVALID` (422); qualquer falha
de certificado (ausente, expirado, inativo, ambiguo ou malformado) ->
`FISCAL_CERTIFICATE_INVALID` (422). Erro de banco nao classificado propaga sem
codigo de negocio e deve ser tratado como 503 pela borda; nunca vira sucesso.
As mensagens nao incluem nome, CNPJ, serial, fingerprint ou `storage_ref`.

A migration `migrations/0021_fiscal_certificate_company_rls.sql` concede apenas
`SELECT` em `fiscal.certificate` ao `amparius_app` e troca a RLS para exigir
tenant e empresa do contexto, igual a `fiscal_config`. Sem `app.company_id`
nenhum certificado e visivel.

Teste unitario: `go test ./internal/modules/fiscal -run TestEmissionGate -count=1`.
Teste de integracao real (Postgres, `amparius_app` `NOSUPERUSER/NOBYPASSRLS`,
cleanup administrativo) usa os mesmos `AMPA_TEST_POSTGRES_DSN` e
`AMPA_TEST_POSTGRES_ADMIN_DSN`:

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://...'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://...'
go test ./internal/modules/fiscal -run 'TestEmissionGatePostgres' -v -count=1
```

### Motor de tributos (FIS-02A) - status

**PASS - motor datado.** `internal/modules/fiscal/tax_engine.go` calcula por
competencia a partir de `fiscal.tax_rule`, com precedencia tenant > global,
RBT12 por faixa do Simples, falha fechada e snapshot com SHA-256. A migration
forward-only `migrations/0022_tax_calc_hash.sql` guarda `calculation_hash` em
`tax_calc`. Testes unitarios, goldens sinteticos e integracao PostgreSQL real
passam; detalhes em `docs/fiscal/2026-11-24-fis-02a-motor-tributos-dps.md`.

**PASS - DPS oficial no leiaute vigente.** Em 2026-11-25 o pacote oficial
`NFSe-ESQUEMAS_XSD-PRODREST-v1.01-20261020` (NT 009, producao a partir de
2026-12-01) foi adotado em `docs/fiscal/xsd-nfse-prodrest-20261020/`, com
SHA-256 conferido. O bloqueio anterior do `TSSerieDPS` existia apenas no pacote
20260209 (defasado) e foi corrigido pela propia Sefin. `nfse.BuildDPSOficial`
passou a emitir `finNFSe`, monta o `Id` pela regra do `TSIdDPS` (45 posicoes) e
aceita CNPJ alfanumerico do `TSCNPJ`. As 7 fixtures oficiais passam no lxml
(7/7) e no validador Go; `serie=99999` continua rejeitada.

**PARTIAL - cobertura de negocio da issue #25.** Nao existe `tax_rule` oficial
importada e os 5 goldens do motor sao SINTETICOS. A emissao real continua
dependendo de FIS-02B/02C e do gate por data de competencia (pacote 20260209
para competencias antigas, NT 009 a partir de 2026-12-01). Detalhes em
`docs/fiscal/2026-11-25-fis-02a-leiaute-nt009.md` e ADR 0031.

Reproducao:

```powershell
.\scripts\validate-nfse-dps-official.ps1   # 0/7 rejeitadas, exit 0
.\scripts\validate-nfse-xsd-parity.ps1      # serie=1 aceita; 99999 rejeitada
```

### Contrato Go de documentos fiscais

`internal/modules/fiscal/documents.go` concentra o acesso às tabelas da
migração 0005. Todas as operações recebem `context.Context` primeiro e usam
`db.WithTenantTx`; sem tenant no contexto a operação falha fechada. O contrato
expõe documentos, itens, snapshots `tax_calc` e tentativas de emissão. Valores
monetários chegam e saem como centavos `int64`, convertidos para `numeric` no
SQL; quantidade e alíquota permanecem textuais para não usar `float`.

Snapshots, itens e tentativas são somente inclusão. `RegisterEmissionAttempt`
usa `(tenant_id, idempotency_key)` como chave de replay e devolve a tentativa
original sem atualizar a resposta. Se os identificadores ou hashes da operação
divergirem, retorna `ErrIdempotencyConflict`. `RegisterEmissionAttemptWithDocument`
persiste tentativa, XML bruto, hash e status do documento na mesma transação;
documento autorizado sem XML/hash é rejeitado pelo banco. O histórico pode ser
consultado por documento/competência e os bytes não são expostos em logs.

A migration 0008 adiciona à tentativa os metadados de transporte necessários
à NFS-e (`http_status`, `ambiente`, `chave_acesso`, `dps_id` e
`request_hash`). Hashes são SHA-256 hexadecimais minúsculos; ambiente é domínio
versionado (`producao_restrita` ou `producao`) e nenhuma coluna guarda segredo.

### Adapter fake, status e DANFSe (FIS-02C)

`nfse.Service` fecha o ciclo sem transmissao real. A `Idempotency-Key` do
pedido identifica a intencao; cada transporte usa uma chave append-only propria
(`<chave>`, `<chave>:attempt-N` ou `<chave>:reconcile-N`). Antes de emitir, o
servico le o historico do documento: tentativa `authorized` ou `rejected` ja
persistida encerra o pedido sem novo transporte; depois consulta `GetDPSStatus`
e so reenvia quando nao ha NFS-e. Timeout continua `pending` e nunca autoriza
offline.

Rejeicao oficial (`400` + `*ErrDocumentRejected`) e persistida como tentativa
`rejected` com corpo cru, `http_status=400` e codigo/descricao; o documento vira
`rejected` e replay devolve o mesmo erro. `Service.Status` le documento e
tentativas append-only (status, resultado, chave, `dps_id`, ambiente,
rejeicao) sem transmitir. O contrato DANFSe/PDF usa `DANFSeRenderer`; o
`FakeDANFSeRenderer` gera PDF 1.4 deterministico, com hash e aviso explicito de
que nao tem validade fiscal. Nenhum renderer desta fatia assina ou transmite.

O builder estrutural da fatia 01 continua classificado como incompativel com o
XSD oficial (`ErrXSDIncompatible`); o leiaute NT 009 segue como caminho oficial.
Nenhuma migration nova e nenhuma `tax_rule` oficial foi importada. Contrato:
`docs/contracts/fiscal-nfse-status-danfse-v1.md`; ADR 0033; relatorio
`docs/fiscal/2026-11-25-fis-02c-adapter-status-danfse.md`.

Evidencia, com PostgreSQL real e `amparius_app` sem `SUPERUSER`/`BYPASSRLS`:

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
go test ./internal/modules/fiscal/... -count=1
go test ./internal/modules/fiscal/nfse -run 'TestServicoTimeoutReconcilia|TestServicoRejeicao|TestServicoDANFSe' -count=1 -v
```

### Outbox transacional e dispatch

`migrations/0007_outbox.sql` cria o schema `outbox` com `outbox.event` e a
trilha append-only `outbox.event_attempt`. O evento carrega `tenant_id`,
`aggregate_type`, `aggregate_id`, `event_type` (`<modulo>.<entidade>.<acao>`),
`event_version`, `payload jsonb` objeto, `idempotency_key`, `status`,
`attempts`, `max_attempts`, `next_attempt_at`, `last_error`, `created_at` e
`processed_at`. Os estados são domínios em `identity.domain_value`
(`outbox_event_status`, `outbox_attempt_outcome`), sem enum PostgreSQL. O `id`
é `uuidv7` e todo tempo é `timestamptz`.

A chave `(tenant_id, idempotency_key)` é única; reenviar a mesma chave com o
mesmo conteúdo devolve o evento original, e com conteúdo diferente falha com
`outbox.ErrIdempotencyConflict`. Um trigger rejeita `DELETE`, congela os campos
de identidade e só aceita `pending -> processing` e
`processing -> processing|processed|pending|failed`; `attempts` avança uma
unidade por claim. `outbox.event_attempt` registra `claimed`, `succeeded`,
`retry` e `failed` com unicidade por tentativa/resultado e também é append-only.

O claim é por tenant e roda sob RLS: um único `UPDATE ... FROM (SELECT ... FOR
UPDATE SKIP LOCKED)` incrementa `attempts`, marca `processing` e grava o lease
em `next_attempt_at`. A única leitura cross-tenant do projeto é
`outbox.pending_tenants(integer)`, função `SECURITY DEFINER` que devolve apenas
`tenant_id` de quem tem evento elegível; ela é executada por
`db.WithSystemTx`, a transação sem tenant reservada ao dispatcher. Nenhum
payload atravessa essa função.

`internal/modules/outbox` expõe `Append`, `GetByID`, `GetByIdempotencyKey`,
`Claim`, `Succeed`, `Fail`, `ReapExpired` e `PendingTenants`, todos com
`context.Context` primeiro e SQL explícito. `Fail` persiste `last_error`
(limitado a 1000 runes e redigido contra PII/segredo desde a OUT-01B), aplica
backoff exponencial de 2s a 1h e, ao atingir `max_attempts`, fecha o evento
como `failed`; `ReapExpired` cobre worker que morreu depois do último claim. O
`Dispatcher` recebe um `Handler`, drena cada tenant em sua própria transação e
nunca registra payload em log. Na OUT-01A ele não era ligado ao `cmd/worker`
por falta de efeito; a OUT-01B (#29) liga o binário ao registro de entrega
idempotente descrito abaixo, sem handler de negócio.

As permissões são explícitas: `amparius_app` recebe `SELECT/INSERT/UPDATE` em
`outbox.event`, `SELECT/INSERT` em `outbox.event_attempt` e `EXECUTE` apenas em
`outbox.pending_tenants`. O papel não tem `SUPERUSER` nem `BYPASSRLS`; o teste
de integração usa `AMPA_TEST_POSTGRES_DSN` com `amparius_app` e
`AMPA_TEST_POSTGRES_ADMIN_DSN` apenas no `t.Cleanup`. Retenção e expurgo de
eventos processados ficam para um slice próprio, com política de auditoria e
LGPD definida.

### Outbox transacional e guarda de payload (OUT-01A, #28)

Esta fatia fecha o contrato de escrita da outbox. O agregado e o evento são
gravados na mesma transação por `outbox.Repository.AppendTx`; nos módulos, isso
já acontece no contrato funerário (`funeral.contract.created` e
`funeral.contract.status_changed`, ambos v1).

A migration forward-only `0025_outbox_payload_guard.sql` adiciona
`outbox.assert_payload_safe(jsonb)` e reinstala `outbox.validate_event()` para
chamá-la no `INSERT`. A função rejeita payload que não seja objeto, acima de
64 KiB, com mais de 8 níveis, com chave de PII direta (`name`, `cpf`, `cnpj`,
`email`, `phone`, `address`, `birth_date`, `notes`, ...) ou com valor que seja
e-mail, sequência de 10 a 14 dígitos sem letras ou texto livre acima de 512
caracteres. Chaves terminadas em `id`/`ids`/`ref` são referências opacas e
passam. `outbox.ValidatePayloadPrivacy` aplica a mesma regra em Go antes do
`INSERT`, então o erro chega tipado (`outbox.ErrPayloadContainsPII`) e a
garantia não depende do caminho de escrita. A `0025` revoga `EXECUTE` de
`PUBLIC` na guarda e concede apenas a `amparius_app`, mantendo os grants
mínimos já definidos na `0007`.

O contrato v1 do evento — envelope, idempotência, payload permitido, RLS,
grants, entrega e catálogo de eventos — está em
`docs/contracts/outbox-event-v1.md`.

Evidência (PostgreSQL real, `amparius_app` `NOSUPERUSER/NOBYPASSRLS`, cleanup
administrativo conferido):

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:...@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:...@127.0.0.1:5432/amparius?sslmode=disable'
go test ./internal/modules/outbox/... ./internal/modules/funeral/... -count=1 -run 'Atomicity|PersonalData|FuneralContractEvent|AppendIsIdempotent' -v
```

Testes novos:

- `outbox.TestAppendTxRollsBackWithAggregate`: append + erro desfaz o evento;
  replay na mesma transação grava uma linha só.
- `outbox.TestDatabaseRejectsPersonalDataInPayload`: INSERT direto com nome,
  CPF, CNPJ, e-mail, telefone, PII aninhada, texto livre e payload acima do
  teto é recusado pelo banco.
- `funeral.TestFuneralContractEventAtomicityAndPayloadPrivacy`: contrato e
  evento juntos, replay sem duplicar, falha antes/depois do append desfaz os
  dois lados, payload do evento só tem chaves de referência e rollback de
  status também desfaz o evento.

Limites mantidos **nesta fatia OUT-01A**: retenção/expurgo de eventos
processados continua fora do escopo; a outbox não garante ordem entre
aggregates; o `Dispatcher` ainda não estava ligado a `cmd/worker` por falta de
efeito real (isso muda na OUT-01B, abaixo).

### Worker, lease, retry e idempotência (OUT-01B, #29)

Esta fatia liga o `cmd/worker` ao `Dispatcher` sem inventar efeito de negócio.
O ADR 0009 e o contrato v1 proibiam marcar `processed` sem efeito; a saída é um
**traço durável de entrega** de infraestrutura, não um consumidor de domínio.

A migration forward-only `0026_outbox_delivery.sql` cria `outbox.delivery` com
`UNIQUE (tenant_id, event_id)`, FK para `outbox.event`, RLS por
`app.tenant_id`, trigger `delivery_append_only` e grants mínimos
(`SELECT, INSERT` apenas para `amparius_app`; sem `UPDATE`/`DELETE`). A tabela
guarda somente `tenant_id`, `event_id`, `event_type`, `attempt` e
`delivered_at`: nenhum payload, PII, `last_error` ou segredo.

`outbox.Repository.Succeed` passa a gravar, na **mesma transação**, o
`status='processed'`, a linha de entrega (`ON CONFLICT (tenant_id, event_id) DO
NOTHING`) e a trilha `succeeded`. Não existe `processed` sem entrega: se o
INSERT falha, tudo sofre rollback e o evento continua `processing`, elegível a
novo claim. A chave por `event_id` (e não por `attempt`) deduplica também entre
tentativas de retry, que é a garantia pedida por "replay sem duplicar efeito".

O `cmd/worker` deixa de ser esqueleto: abre o pool com `db.New`, cria
`Repository` e `Dispatcher`, e roda até `SIGTERM`/`SIGINT` com encerramento
gracioso. A configuração em `cmd/worker/config.go` lê apenas variáveis não
sensíveis (`OUTBOX_BATCH`, `OUTBOX_MAX_TENANTS`, `OUTBOX_LEASE`,
`OUTBOX_INTERVAL`, `OUTBOX_DELIVERY_HANDLER`), valida limites e exige
`lease >= intervalo` (senão outro worker reivindicaria antes de o ciclo
terminar). `String()` e o log de bootstrap nunca incluem o DSN; `config.Load`
continua sendo o único lugar onde o DSN é lido. `OUTBOX_DELIVERY_HANDLER=refuse`
usa `outbox.RefusingHandler`, que recusa explicitamente — nunca um noop que
esvazia a outbox. `DeliveryHandler` valida o envelope v1 e a guarda de PII
antes de autorizar a conclusão; essa validação **não é o efeito**, o efeito é a
linha de entrega. `errorText` redige e-mail, CPF/CNPJ, telefone e tokens/senhas
antes de gravar `last_error`.

O sink é **single-consumer**: `(tenant_id, event_id)` pressupõe um destino por
evento. Com o primeiro consumidor real (broker, read-model, fiscal) a chave
deixa de bastar e exige novo desenho e novo contrato. Nenhum handler de negócio
está ligado nesta fatia.

Evidência (PostgreSQL real, `amparius_app` `NOSUPERUSER/NOBYPASSRLS`, cleanup
administrativo conferido — inclui `outbox.delivery` antes de `outbox.event` por
causa da FK):

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:amparius@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable'
go test ./... -count=1
go vet ./...
go build ./...
git diff --check
goose -dir migrations postgres 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable' up
```

Testes novos de integração: `TestConcurrentWorkersDoNotDoubleDeliver` (dois
dispatchers, 20 eventos, nenhuma duplicação), `TestCrashReobtainsLeaseWithoutDuplicatingEffect`
(worker morre após claim, lease expira, segundo worker conclui com `attempts=2`),
`TestReplayOfProcessedEventDoesNotReapplyEffect`, `TestTerminalFailureIsVisible`
(`failed` + `last_error` + trilha, sem PII),
`TestSucceedRecordsDeliveryOnceInSameTransaction`, `TestSucceedRollsBackWhenDeliveryInsertFails`
(sabota o INSERT da entrega e prova rollback do `processed`),
`TestDeliveryRespectsRLSIsolation`, `TestFailRedactsPIIFromLastError`,
além dos testes de `DeliveryHandler`, `workerConfig` e redação unitária.

Smoke do binário real (4s, `OUTBOX_DELIVERY_HANDLER=delivery`,
`OUTBOX_INTERVAL=1s`): log de bootstrap sem DSN, evento `processed` com
`attempts=1`, uma linha em `outbox.delivery`; dados de smoke removidos e
triggers reabilitados.

### Observabilidade do worker e da outbox (OUT-01C, #30)

Esta fatia nao muda schema nem o contrato de eventos: adiciona observacao sobre
o worker existente. O pacote `internal/platform/observability` concentra o
correlation id (contexto, UUIDv7) e um registry de metricas concorrente com
exposicao Prometheus, sem dependencia externa nova.

O `Dispatcher` passa a receber `observability.Metrics` na config e o `cmd/worker`
enriquece o logger base com `service`, `env` e `worker_id`.
Cada ciclo gera um `correlation_id` opaco e o propaga no contexto; cada evento
usa o proprio `event_id` como `trace_id`, o que liga log de entrega, linha de
`outbox.event` e linha de `outbox.delivery` sem tocar payload. O log de ciclo
traz tenant count, reaped, claimed, succeeded, retried, failed, backlog
amostrado e `duration_ms`; entregas bem-sucedidas ficam em Debug (para nao
gerar 10 mil linhas por ciclo), retry em Warn e falha terminal em Error. Todo
texto de erro passa por `outbox.RedactError`, a mesma redacao de e-mail, CPF,
CNPJ, telefone e token aplicada ao `last_error`.

O `Repository.Backlog(ctx)` roda sob RLS e devolve pendentes, em processamento,
falhos e a idade do evento mais antigo do tenant. O dispatcher troca a familia
de gauges a cada ciclo (`ReplaceGauges`), entao tenant sem evento nao deixa
serie obsoleta. Erro de amostragem nao interrompe entrega: vira Warn e
incrementa `amparius_outbox_backlog_sample_errors_total`.

Metricas expostas: `amparius_outbox_cycles_total`,
`amparius_outbox_cycle_errors_total`, `amparius_outbox_cycle_duration_seconds`,
`amparius_outbox_events_claimed_total`,
`amparius_outbox_events_succeeded_total`,
`amparius_outbox_events_retried_total`,
`amparius_outbox_events_failed_total`,
`amparius_outbox_events_reaped_total`, `amparius_outbox_backlog_events` por
tenant/status, `amparius_outbox_backlog_oldest_age_seconds` por tenant,
`amparius_outbox_backlog_sample_errors_total` e
`amparius_outbox_delivery_duration_seconds`.

O `cmd/worker` sobe `GET /metrics` e `GET /healthz` em
`OUTBOX_METRICS_ADDR` (padrao `127.0.0.1:9091`; `off`/`-` desabilita) e
identifica a instancia no log com `service`, `env` e `worker_id`. O endpoint
continua separado do trafego de negocio e nao deve ser exposto publicamente.

O `Store` do dispatcher e uma interface: o contrato de log/metrica e testado
com store roteirizado, sem PostgreSQL, e a persistencia continua coberta pela
integracao. Os testes provam tenant/correlation/trace nos logs, ausencia de
payload e de PII/segredo, contadores, `ReplaceGauges` e que erro de backlog nao
derruba entrega.

Evidencia local (PostgreSQL real, `amparius_app` `NOSUPERUSER/NOBYPASSRLS`):

```powershell
$env:AMPA_TEST_POSTGRES_DSN = 'postgres://amparius_app:amparius@127.0.0.1:5432/amparius?sslmode=disable'
$env:AMPA_TEST_POSTGRES_ADMIN_DSN = 'postgres://amparius:amparius@127.0.0.1:5432/amparius?sslmode=disable'
go test ./... -count=1
go vet ./...
go build ./...
git diff --check
```

Contrato de metricas, alertas Prometheus, limites do gauge de backlog e
comandos de scrape estao em `docs/observability/outbox-alerts.md`; o contrato
de evento ganhou a secao 11 em `docs/contracts/outbox-event-v1.md`.

Limites desta fatia: retencao/expurgo e broker continuam fora de escopo. O
gauge de backlog e uma fotografia dos tenants visitados no ultimo ciclo; com
mais tenants ativos que `OUTBOX_MAX_TENANTS`, a soma subestima o backlog. Nao
ha tracing distribuido (OpenTelemetry) nem exportador externo: a correlacao e
por log/metrica local, e a adocao de OTLP exige decisao propria.

## RELAY-01B: fila offline de contrato e caixa

A fila do relay e um log append-only por dispositivo em
`relay/src/queue.rs`, persistido no schema `2` do store local. Cada operacao
tem `seq` monotona em `(tenant_id, node_id)`, `idempotency_key` local,
`content_hash` SHA-256 de `(kind, entity_id, payload)` e status
`pending|synced|failed|conflict`. Replay com o mesmo conteudo devolve o
registro existente; a mesma chave com conteudo diferente e
`idempotency_conflict`, sem sobrescrita. O store migra arquivos do schema `1`
na abertura e recalcula a sequencia maxima para nunca reutilizar `seq`.

Tipos de operacao desta fatia: `contract_create`, `cash_open`, `cash_movement`
e `cash_close`. Dinheiro e inteiro em centavos, com minimo por tipo; PII
conhecida no payload e recusada. O schema `2` tambem valida hash, identificador,
unicidade de sequencia e unicidade de idempotencia na abertura; adulteracao
falha fechado.

Rotas HTTP autenticadas pela credencial em cache (tenant, sujeito, token e no
`POST` o no do dispositivo): `POST/GET /relay/v1/operations` e
`GET /relay/v1/status`. O status agrega pendentes, sincronizados, falhos,
conflitos, total, ultima sequencia, idade do pendente mais antigo e ultimo erro;
`mode` e `offline_queued` quando ha pendente.

Testes novos:

- `queue::tests::*`: validacao de contrato/caixa, dinheiro negativo ou float,
  moeda desconhecida, PII, hash estavel e identificador opaco.
- `store::tests::queue_persists_and_sequence_is_monotonic_per_device`: reinicio
  preserva fila e `seq` continua de onde parou, inclusive por dispositivo.
- `store::tests::replay_same_key_is_idempotent_and_different_content_is_rejected`:
  replay nao duplica e conflito de idempotencia preserva o original.
- `store::tests::status_reports_visible_backlog_after_24h_offline`: 24 h de
  operacoes pendentes, contagem e idade visiveis.
- `store::tests::tampered_operation_fails_closed_on_open`: payload alterado no
  JSON impede a abertura.
- `store::tests::legacy_schema_one_migrates_without_losing_records`: migracao
  `1 -> 2` sem perda.
- `tests/relay_queue.rs`: fluxo HTTP real com contrato + caixa, replay,
  isolamento por tenant e token incorreto, sem token cru no arquivo.

Evidencia local (Windows, Rust 1.97.1):

```powershell
cargo fmt --manifest-path relay/Cargo.toml -- --check
cargo clippy --manifest-path relay/Cargo.toml --all-targets -- -D warnings
cargo test --manifest-path relay/Cargo.toml
```

Saida: `26 passed` nos testes da biblioteca e `2 passed` na integracao HTTP;
`cargo fmt --check` e `cargo clippy -D warnings` sem achados. Smoke do binario
em Windows (debug, porta 18089, store temporario): `GET /healthz` respondeu
`200` em 786 ms desde o spawn ate a primeira consulta bem-sucedida (o numero
inclui a janela de poll de 100 ms).

Limites desta fatia: nao ha transmissao, sincronizacao, reconciliacao,
PostgreSQL local, criptografia de volume, retencao automatica nem emissao
fiscal em contingencia. O store JSON atende a janela minima de 24 h, mas nao
substitui WAL/atomicidade do PostgreSQL para operacao continua. O relay deve
escutar em loopback ou atras de TLS local; token em HTTP aberto na LAN e
proibido. Contratos em `docs/contracts/relay-operations-v1.md` e
`docs/contracts/relay-cache-v1.md`; decisoes em
`docs/adr/0023-relay-fila-offline-contrato-caixa.md` e
`docs/adr/0022-relay-store-snapshot-auth-cache.md`; guia do operador em
`docs/userguide/relay-offline.md`.
## HARDEN-01C — readiness, backup e rollback

### Readiness

`GET /healthz` é liveness e não consulta dependências. `GET /readyz` consulta
PostgreSQL, Redis, RabbitMQ e object storage S3-compatible por `HeadBucket`; o PostgreSQL do control plane também entra
quando `AMPA_CONTROL_POSTGRES_DSN` está presente. O status é 200 somente com
todos os probes em `ok`; qualquer falha retorna 503. A resposta não contém DSN,
credenciais ou texto de erro bruto.

```powershell
$env:READINESS_TIMEOUT = '2s'
$env:OBJECT_STORAGE_ENDPOINT = 'https://<account>.r2.cloudflarestorage.com'
$env:OBJECT_STORAGE_REGION = 'auto'
$env:OBJECT_STORAGE_BUCKET = 'amparius'
# As duas chaves devem vir do secret store; não as grave no repositório.
go run ./cmd/api
curl.exe -i http://127.0.0.1:8080/healthz
curl.exe -i http://127.0.0.1:8080/readyz
```

### p95 reproduzível

```powershell
.\scripts\benchmark.ps1 -Iterations 1000
```

O comando imprime `readiness_p95_us`, `readiness_p95_ms` e a quantidade de
amostras. A medição usa uma dependência sintética para isolar o caminho HTTP;
ela não é um p95 de produção nem substitui o smoke com Docker Compose e o
probe S3 sintético/R2 autorizado.

Probe S3 sintético, sem credenciais reais:

```powershell
go test ./internal/platform/readiness -run 'TestS3ChecksHeadBucketAgainstGenericEndpoint|TestS3UnconfiguredFailsClosed' -count=1 -v
```

### Backup e restore

Backup de um ambiente autorizado:

```powershell
$env:AMPA_BACKUP_DSN = 'postgres://<admin>:<secret>@host:5432/amparius?sslmode=disable'
$env:AMPA_BACKUP_FILE = 'D:\backups\amparius-2026-11-25.dump'
.\scripts\backup-restore.ps1 backup
```

Teste end-to-end sem dados reais:

```powershell
$env:AMPA_BACKUP_TEST_ADMIN_DSN = 'postgres://<admin>:<secret>@127.0.0.1:5432/amparius?sslmode=disable'
.\scripts\backup-restore.ps1 test
```

O teste cria uma base temporária, grava somente `synthetic-only`, faz dump,
remove/recria, restaura, verifica e remove a base. `restore` em base existente
exige `-AllowDestructiveRestore` e um arquivo já verificado.
O dump mantém as ACLs (sem `--no-acl`): o papel `amparius_app` precisa existir
no destino, senão o restore falha em vez de entregar um banco sem GRANTs.

Sem `psql/pg_dump` no host, `.\scripts\homolog-backup-restore.ps1` valida o ciclo
com o esquema real das migrations em container descartável (porta 55433).

### Rollback

```powershell
.\scripts\rollback-staging.ps1 plan -PreviousImage amparius-api:previous -BackupFile D:\backups\staging.dump
.\scripts\rollback-staging.ps1 apply -PreviousImage amparius-api:previous -BackupFile D:\backups\staging.dump -AllowRollback
```

O script troca somente a imagem da API e não apaga volume nem executa
`goose down`. Rollback de schema é forward-only: preparar uma nova migration
compatível ou executar restore deliberado com janela e evidência. O modo
`apply` não declara probes verdes; a verificação de `/healthz` e `/readyz` deve
ser feita após o serviço subir.

## RELAY-02B: reconciliação e conflitos explícitos

O relay classifica cada operação Sync v1 em `master`, `money` ou `fiscal`. O
servidor é autoritativo para `master_upsert`; o relay só confirma a operação
com `MasterApplied` e não aplica uma versão local concorrente. Divergências em
qualquer domínio marcam `conflict` e criam uma `ReviewTask` aberta, persistente,
tenant-scoped e deduplicada por operação. A tarefa contém somente referência
opaca e código sanitizado, sem payload, resposta remota ou PII.

Conflitos de dinheiro e fiscal não usam last-write-wins. Rejeição fiscal segue
como `failed` com `FiscalFailure`; conflito fiscal usa `FiscalConflict`. A
resolução humana, aplicação de estado autoritativo e o adaptador HTTP/SaaS
continuam fora da fatia.

Verificação reproduzível:

```powershell
cargo fmt --manifest-path relay/Cargo.toml --check
cargo test --manifest-path relay/Cargo.toml
cargo clippy --manifest-path relay/Cargo.toml --all-targets --all-features -- -D warnings
git diff --check
```

## RELAY-02C: status fiscal, retry limitado e métricas de sync

O `SyncEngine` conta as submissões por operação e usa limite padrão de três
tentativas. Timeout ou indisponibilidade antes do limite mantém a operação
pendente com `sync_retry:*`; a terceira falha marca `failed` com
`sync_retry_exhausted:*` e cria uma revisão. Emissão fiscal usa
`ReviewTaskKind::FiscalFailure`; outros domínios usam `SyncFailure`. O mesmo
registro já persistido pelo relay é reapresentado em todo replay, preservando sua
identidade para idempotência. Isso não significa que `seq`, `operation_id` ou
`content_hash` enviados pelo cliente foram preservados no append; o relay é a
autoridade local e recalcula esses identificadores. O `idempotency_key` do corpo
é validado para deduplicação, e `Idempotency-Key` é uma cópia consultiva.

`GET /relay/v1/status` expõe o backlog geral, `queue.retrying`, o agregado
`fiscal` e `review_tasks_open`. O modo `degraded` sinaliza falha ou conflito sem
pendência. `GET /relay/v1/review-tasks` é somente leitura e tenant-scoped, para o
suporte localizar a revisão sem receber payload, PII ou resposta fiscal crua.

O relatório de cada ciclo e `SyncEngine::metrics()` fornecem contadores de
tentativas, sucesso, retry, esgotamento, falha, conflito, revisão e cursor. São
métricas locais do relay; não representam transmissão real ao SaaS. O
`SyncTransport` futuro continua responsável por timeout, retry interno limitado,
jitter, TLS e autenticação.

ADR: `docs/adr/0029-relay-status-retry-observabilidade-fiscal.md`. Contrato:
`docs/contracts/relay-sync-v1.md`. Verificação:

```powershell
cargo fmt --manifest-path relay/Cargo.toml --check
cargo test --manifest-path relay/Cargo.toml
cargo clippy --manifest-path relay/Cargo.toml --all-targets --all-features -- -D warnings
git diff --check
```

## FIN-02A — Sessões de caixa online (#99)

[Guia do operador de caixa](userguide/caixa-sessoes-e-conciliacao.md).
A migração `0040` vincula baixas a sessões por tenant e grava a conciliação
do fechamento. O papel `amparius_app` atualiza apenas as colunas de
fechamento. Abertura, movimentos e fechamento exigem idempotência. O log
HTTP e o trace usam a instrumentação existente da API.

O [contrato de caixa](contracts/finance-cash-sessions-v2.md) descreve as
rotas, os erros e a medição de latência. Execute em PostgreSQL descartável
com as migrações e os DSNs de teste configurados.

```powershell
go test ./internal/modules/finance -run '^TestCashSessionHTTP' -v -count=1
```
