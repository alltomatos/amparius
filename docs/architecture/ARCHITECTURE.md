# Arquitetura — Amparius

Versão 0.1 · 21/11/2026

## 1. Forma da solução

```
┌────────────── cliente (Rust/PWA) ──────────────┐
│ desktop de operação · app de campo · portal    │
└───────────────┬────────────────────────────────┘
                │ HTTPS (API + SSE)
        ┌───────▼────────┐        ┌──────────────────┐
        │ Relay local    │◀──────▶│ SaaS Amparius    │
        │ (Rust)         │  sync  │ (Go)             │
        │ Postgres local │        │ Postgres · Redis │
        │ fila de saída  │        │ RabbitMQ         │
        └───────┬────────┘        └───────┬──────────┘
                │                         │
        ┌───────▼────────┐        ┌───────▼──────────┐
        │ SEFAZ/prefeitura│        │ Provedores IA    │
        │ (via SaaS)      │        │ MCP servers      │
        └────────────────┘        └──────────────────┘
```

**Decisão central:** **monólito modular** no SaaS (um binário `api`, um `worker`) + **relay de borda** separado. Extrair serviço só quando houver evidência de gargalo ou isolamento regulatório.

## 2. Contexto (C4 nível 1)

| Ator/Sistema | Relação |
|---|---|
| Operador da funerária/cemitério/floricultura | usa cliente e relay no dia a dia |
| Gestor/financeiro | painel SaaS, relatórios, fechamento |
| Contador | exportações fiscais/contábeis |
| SEFAZ / prefeituras | emissão e consulta de documentos fiscais |
| Bancos | conciliação (OFX/CNAB) e cobrança (boleto/PIX) |
| Provedores de IA | inferência para copilotos |
| Serviços MCP | ferramentas externas autorizadas por tenant |
| Receita Federal | tabelas e regras (RTC, NCM, CFOP) |

## 3. Contêineres

| Contêiner | Tecnologia | Responsabilidade |
|---|---|---|
| `amparius-api` | Go (HTTP) | API multi-tenant, autenticação, casos de uso síncronos |
| `amparius-worker` | Go | eventos, jobs, emissão fiscal assíncrona, relatórios |
| `amparius-relay` | Rust | operação local, fila idempotente, sync, cache de auth |
| `amparius-web` | (a definir) | painel SaaS e portal do cliente |
| `amparius-client` | Rust | desktop de operação (fase posterior) |
| PostgreSQL | 16+ | dados transacionais, RLS, outbox |
| Redis | 7+ | cache, locks, rate limit, idempotência curta |
| RabbitMQ | 3.13+ | eventos de domínio e jobs |
| Object storage | S3-compatible | XML, PDF, anexos, backups lógicos |

> **Control plane (ADR 0005/0007 §9):** além dos contêineres acima, existe o **control plane** separado, fonte da verdade para billing + entitlement: guarda cota por módulo e por acessos/usuários, licenças atribuídas por CNPJ (com vigência), e a auditoria de ativação/desativação. Não guarda dado de negócio. Célula e relay mantêm apenas o snapshot assinado de enforcement (versão + TTL).

## 4. Módulos (bounded contexts)

| Módulo | Responsabilidade | Eventos públicos (exemplos) |
|---|---|---|
| `identity` | tenant, filial, usuário, grupos de acesso, permissão efetiva, sessão, MFA | `tenant.created`, `user.invited` |
| `party` | PF/PJ, endereço, contato, falecido, familiar | `party.created`, `party.merged` |
| `catalog` | produto, serviço, plano, preço, NCM/LC116 | `catalog.item.updated` |
| `finance` | plano de contas, título, parcela, baixa, caixa, ledger | `finance.title.created`, `finance.payment.settled` |
| `fiscal` | configuração, motor de tributos, documento, transmissão, DANFE | `fiscal.document.authorized`, `fiscal.document.rejected` |
| `funeral` | contrato, OS, agenda de velório/sepultamento, locais e recursos, traslado (sem cremação) | `funeral.contract.created`, `funeral.journey.created`, `funeral.schedule.created`, `funeral.schedule.cancelled` |
| `cemetery` | cemitério, quadra, jazigo, concessão, sepultamento | `cemetery.burial.registered` |
| `cremation` | crematório, cremação, urna, autorização (módulo próprio — ADR 0007, independente de funeral/cemetery) | `cremation.service.registered` |
| `floriculture` | arranjo, pedido, entrega, rota, lote | `floriculture.order.dispatched` |
| `inventory` | depósito, item, lote, movimento | `inventory.moved` |
| `documents` | arquivo, template, assinatura, retenção | `document.stored` |
| `ai` | agente, execução, ferramenta, conhecimento | `ai.run.finished` |
| `sync` | nó, cursor, operação, conflito | `sync.batch.applied` |
| `reporting` | views materializadas e consultas analíticas | — |
| `entitlement` | concern transversal de enforcement (licença por empresa/CNPJ, cota por módulo, bloqueio em 3 camadas UI/backend/relay) | `entitlement.revoked`, `entitlement.assigned` |

Regras: schema por módulo, sem `JOIN` cruzado em código de módulo, integração por serviço público ou evento versionado.

### FUN-01B — fronteira do parcelamento

O módulo `funeral` mantém somente o snapshot em
`funeral.contract_installment`. A criação publica
`finance.title.requested` v1 e `fiscal.document.requested` v1 pela outbox;
nenhum módulo faz JOIN ou escrita direta no schema vizinho. As chaves de
idempotência são derivadas do `contract_id`, evitando duas solicitações para a
mesma cobrança ou documento. Os consumidores financeiros e fiscais ainda são
uma fatia posterior; o worker atual não deve marcar esses eventos como efeito
de negócio concluído.

### FUN-01C — fronteira da ordem de serviço

`funeral.service_order` é um agregado operacional do contrato. A criação exige
contrato ativo e grava OS, histórico inicial e evento em uma única transação.
Update e conclusão usam `service_order_mutation` para replay idempotente; o
histórico permanece append-only. A consulta filtra tenant pela RLS e empresa
pelo contexto confiável.

Os eventos `funeral.service_order.created`,
`funeral.service_order.updated`, `funeral.service_order.status_changed` e
`funeral.service_order.completed` v1 não
carregam descrição, nomes ou qualquer dado de party. Não existe JOIN com
`party`, `finance` ou `fiscal` no módulo funeral. Consumidores de negócio e
sincronização do relay continuam sendo fatias posteriores.

### FUN-02A — agenda e recursos funerários

`funeral.schedule` reserva uma janela semiaberta `[starts_at, ends_at)` em UTC,
com o nome IANA `time_zone` explícito. Cada agenda referencia o contrato e o
local por UUID opaco, podendo também referenciar uma OS e um recurso do local.
As constraints de exclusão do PostgreSQL impedem sobreposição de local ou
recurso em estado `scheduled` ou `confirmed`, inclusive em duas inserções concorrentes; `[14:00,15:00)` é adjacente
e não conflita com `[12:00,14:00)`.

`schedule_status_history` e `schedule_mutation` são append-only, e a criação,
alteração/confirmação/cancelamento e evento v1 são transacionais. O módulo não faz JOIN
com `party`, `cemetery`, `finance` ou `fiscal`; a integração futura ocorre por
referência opaca e eventos versionados.

### FUN-02C — jornada atômica contrato, OS e agenda

Quando o atendimento precisa abrir a OS e reservar a agenda como uma decisão
única, `funeral.Repository.CreateFuneralJourney` mantém contrato ativo, OS,
agenda, históricos e `journey_mutation` na mesma transação. A chave da jornada
tem hash do corpo e o replay retorna os mesmos IDs opacos; conflito de janela ou
falha de outbox desfaz tudo.

Além dos eventos v1 de OS e agenda, a operação publica
`funeral.journey.created` com `journey_id`, `contract_id`, `service_order_id`,
`schedule_id` e `company_id`. Nenhum evento contém descrição, nome ou outro
texto de atendimento. A rota HTTP é dev-only e não representa emissão fiscal:
o evento fiscal do contrato continua sendo a preparação assíncrona dessa etapa.

## 5. Dados

- **PostgreSQL** com schema por módulo e `tenant_id` em toda tabela de negócio; **RLS** obrigatória.
- Chaves `uuidv7`; dinheiro `NUMERIC(18,2)` (ou `int64` centavos na aplicação, com conversão única).
- `audit_log` append-only; `outbox` transacional para eventos.
- Partições por mês/tenant em tabelas de alto volume (`ledger_entry`, `fiscal_document`, `sync_operation`, `ai_run`).
- Redis nunca é fonte de verdade: cache com TTL, locks com expiração e chave por tenant.
- Object storage para XML/PDF com hash SHA-256 e retenção legal (5 anos para fiscal).

## 6. Relay e offline

### 6.1 Responsabilidades

1. Autenticar operador com credencial em cache (token de dispositivo).
2. Executar operações locais permitidas offline (venda, contrato, caixa, OS, sepultamento).
3. Enfileirar efeitos que exigem servidor (emissão fiscal, eventos, integrações).
4. Sincronizar em lotes ordenados, com idempotência e reconciliação.

### 6.2 Modelo de sincronização

- Cada dispositivo tem `node_id` e um log `sync_operation(seq, entity, op, payload, hash, created_at)`.
- Servidor aplica operações por `idempotency_key`; resposta traz novo `cursor`.
- Entidades mestras (catálogo, preço, usuário): **servidor autoritativo**; relay aplica snapshot com versão.
- Entidades operacionais (contrato, título, OS): **origem autoritativa** com carimbo `origin_node`; conflito em campo crítico (valor, documento fiscal) vira **tarefa de revisão**, nunca sobrescrita silenciosa.
- Relógio: servidor mantém offset por nó; sequência manda, não timestamp.

### 6.3 Limites explícitos do offline

| Funciona offline | Não funciona offline |
|---|---|
| abrir contrato/OS, receber pagamento, caixa, agendar velório/sepultamento | consultar SEFAZ/prefeitura em tempo real |
| emitir documento em contingência (quando a regra permitir) | contratar novo tenant, alterar plano do SaaS |
| consultar catálogo e preço em cache | relatórios consolidados multiempresa |
| ler histórico local | ações que exigem aprovação central |

A UI mostra o estado: **online**, **offline com fila** e **contingência fiscal**, com contagem e idade da fila.

### 6.4 Modos de instalação e acesso

Um **único instalador** (Windows e Linux primeiro; macOS depois) com dois papéis escolhidos na configuração:

| Papel | O que faz |
|---|---|
| **Estação** | cliente desktop do operador; fala com o SaaS ou com o servidor da loja |
| **Servidor da loja (relay)** | banco local, servidor web na LAN, fila de sincronização e base temporária |

No papel de servidor da loja:

- PostgreSQL local + servidor web HTTPS para os terminais do balcão;
- **base temporária**: cadastros, catálogo e preços, tabelas fiscais vigentes, contratos/OS abertos, caixa, agenda e últimos 90 dias de histórico (janela configurável, busca sob demanda);
- credencial de operador emitida pelo SaaS e validada localmente (cache com validade);
- fila idempotente e sincronização ao reconectar.

A fatia RELAY-01A implementa o store temporário por `tenant_id`, o cache de credencial sem
token bruto e o snapshot de enforcement assinado/versão monotônica. O contrato está em
`docs/contracts/relay-cache-v1.md` e a decisão em
`docs/adr/0022-relay-store-snapshot-auth-cache.md`.

A fatia RELAY-01B acrescenta a fila offline de contrato e caixa: log append-only por
dispositivo com `seq` monotônica em `(tenant_id, node_id)`, idempotência local por
`(tenant_id, node_id, idempotency_key)`, hash de conteúdo e status agregado (`pending`,
`synced`, `failed`, `conflict`) com contagem, sequência final e idade do pendente mais
antigo. O schema local passa a `2` com migração do `1`; o contrato HTTP está em
`docs/contracts/relay-operations-v1.md` e a decisão em
`docs/adr/0023-relay-fila-offline-contrato-caixa.md`. Transmissão, sincronização,
reconciliação e contingência fiscal continuam nas fatias seguintes.

Acesso em três caminhos com a **mesma interface**: portal web do SaaS (online), web local servida pelo servidor da loja (offline ou LAN) e desktop.

Segurança: matrícula do dispositivo no control plane, chave por instalação, TLS local emitido no provisionamento, escuta apenas na LAN por padrão; túnel de saída para acesso remoto é opcional e desligado.

Detalhes e consequências: ADR 0006.

## 7. Fiscal

### 7.1 Camadas

```
documento (intenção) → cálculo (motor) → XML (gerador) → validação (XSD)
   → transmissão (adaptador) → retorno (persistido) → PDF (DANFE/DANFSe)
```

- **Motor de tributos**: regras por data de competência, tabelas versionadas (NCM, CST, cClassTrib, alíquotas, LC 116, ISS municipal).
- **RTC**: IBS/CBS/IS com tabelas oficiais; o motor aceita regime geral e Simples Nacional. Ver `docs/research/receita-federal.md`.
- **Adaptadores**: NFS-e por município/provedor; NF-e/NFC-e por SEFAZ (autorizador por UF); contingência conforme regra.
- **Certificado**: A1 no servidor (por empresa/CNPJ, não por tenant) e no relay quando a emissão é local; alerta de expiração em 30 dias. Configuração/certificado fiscal são por CNPJ (ADR 0007 §10).
- **Idempotência**: `idempotency_key` = tenant + tipo + série + número + hash do conteúdo.
- **Auditoria**: XML enviado, XML retornado, protocolo, hash, usuário, horário, modo (normal/contingência).

### 7.2 Fluxo online

1. Caso de uso grava `fiscal_document` como `draft` na mesma transação do fato gerador.
2. Worker calcula tributos e gera XML; valida XSD.
3. Transmite; persiste retorno cru; publica `fiscal.document.authorized|rejected`.
4. Gera PDF; anexa ao contrato/pedido; reflete no financeiro.

### 7.3 Fluxo com relay

1. Relay grava documento local como `pending_contingency` e devolve comprovante local.
2. Sync envia ao SaaS; worker transmite quando houver conectividade e dentro do prazo.
3. Sucesso → `authorized`; falha → tarefa com motivo e prazo; UI mostra pendência.
4. Documento emitido localmente em contingência é reconciliado e, se necessário, substituído.

## 8. IA embutida

- **Gateway MCP** interno: cada módulo expõe ferramentas tipadas; o gateway aplica tenant, permissão efetiva, allowlist e limites.
- **Agentes por papel**: atendimento, cobrança, fiscal, cemitério, análise. Padrão somente leitura.
- **Execução com permissão**: escrita exige confirmação explícita e gera `ai_tool_call` auditado.
- **Conhecimento**: documentos do tenant indexados com permissão por módulo; prompts versionados.
- **PII**: mascaramento antes do provedor; retenção de prompt/resposta configurável por tenant.
- **Custo**: orçamento por tenant/mês, com corte e alerta.

## 9. Segurança e LGPD

- OIDC (Keycloak ou provedor gerenciado) + MFA; sessão curta no relay com refresh.
- RBAC por grupos: a permissão efetiva é a união dos grupos do usuário,
  restrita à interseção entre o alcance do vínculo e o alcance da permissão
  (módulo + ação + empresa + registro). Papéis fixos ficam só como semente
  (ADR 0056). `record_scope = 'own'` é fail-closed enquanto não houver consulta
  de negócio que filtre por dono.
- A API Go compõe o contexto por `internal/platform/auth`: bearer OIDC
  validado por adaptador injetado, subject ativo, MFA elevado, permissão
  efetiva resolvida sob RLS e vínculo explícito em `identity.user_company`.
  Cada requisição compara a claim `pver` com `identity.app_user.permission_version`;
  divergência revoga a família de refresh e responde `403 PERMISSION_VERSION_MISMATCH`.
- A administração de acesso obedece à regra de subconjunto (ninguém concede
  acima do próprio acesso, na mesma empresa), grupos-semente são imutáveis e
  funções `SECURITY DEFINER` com tenant por parâmetro exigem o `app.tenant_id`
  da sessão (ADR 0056, migrations 0049–0053). O ciclo de vida administrativo de
  usuário (desativar encerra as sessões) e o arquivamento de grupo vêm da
  migration 0056 (RBAC-01C, #148); desarquivamento fica fora.
- Rotas de produção usam `http.AuthenticatedRoute`; sem adaptador ou escopo
  válido a decisão é fail-closed. As rotas `/_dev/*` continuam opt-in e não
  são autenticação de produção (ADR 0024).
- Segredos em Vault/KMS; certificados criptografados com chave por tenant.
- Criptografia em repouso e TLS 1.3 em trânsito; backups criptografados.
- LGPD: inventário de dados, base legal, retenção, anonimização e trilha de consentimento para dados de familiares/falecidos.
- Logs sem PII; acesso a dado sensível gera evento de auditoria próprio.

HARDEN-01B implementa `audit.log` e `privacy.consent_record` como tabelas
tenant-scoped, RLS e append-only. A aplicação exige `retention_until` explícito,
propaga `X-Trace-Id` e rejeita PII em detalhes e labels; prazo, base legal,
expurgo e anonimização continuam sob política aprovada do tenant (ADR 0030).

## 10. Observabilidade e operação

- Trace-id W3C opaco por requisição, log JSON estruturado e métricas Prometheus
  com labels de baixa cardinalidade (`tenant_id`, `module`, estado e resultado);
  exportação OTLP/OpenTelemetry fica para uma decisão de topologia posterior.
- SLOs: disponibilidade 99,9%, p95 de leitura 200 ms, fila de sync < 5 min, emissão pendente < 1% ao dia.
- Alertas: fila de relay crescendo, certificado expirando, rejeição fiscal acima do baseline, erro de sync por nó.
- Runbooks: queda de SEFAZ, certificado inválido, nó offline prolongado, divergência de saldo.

## 10.1 Readiness e operação HARDEN-01C

`/healthz` mede somente liveness. `/readyz` executa probes reais de PostgreSQL,
Redis, RabbitMQ e object storage S3-compatible e retorna 503 enquanto uma dependência obrigatória
estiver indisponível; o PostgreSQL do control plane entra quando
`AMPA_CONTROL_POSTGRES_DSN` está configurado. A resposta não expõe DSN,
credenciais nem erro bruto.

O p95 do caminho HTTP/readiness é medido por benchmark reproduzível com
dependência sintética. Esse número não é tratado como p95 de produção; o
smoke com Docker Compose valida a topologia local instalada; o Adapter S3 é
validado por endpoint sintético ou R2 autorizado.

O object storage é um Adapter S3-compatible configurado por
`OBJECT_STORAGE_ENDPOINT`, `OBJECT_STORAGE_REGION`, `OBJECT_STORAGE_BUCKET`,
`OBJECT_STORAGE_ACCESS_KEY`, `OBJECT_STORAGE_SECRET_KEY` e
`OBJECT_STORAGE_USE_PATH_STYLE`. R2 usa região `auto`; nenhuma credencial fica
no código ou no Compose.

## 11. Implantação

| Ambiente | Topologia |
|---|---|
| Dev | docker compose (Postgres, Redis, RabbitMQ) + object storage S3-compatible configurável + api/worker locais |
| Staging | 1 região, mesma topologia de produção, dados sintéticos |
| Produção | **células** em VPS com Docker (ver `SCALING.md` e ADR 0005): uma VPS por conjunto de tenants, control plane separado, Postgres com PITR e réplica por célula |
| Relay | instalado no cliente (Windows/Linux), Postgres local, serviço com auto-start |

Capacidade inicial: 1 célula M (~120 tenants), 20 mil documentos fiscais/mês, 500 usuários simultâneos. Crescimento por adição de células; revisar após 3 meses de operação.

## 11.1 Backup e rollback operacional

O backup PostgreSQL usa formato custom e é verificado com `pg_restore --list`.
O teste end-to-end cria uma base temporária com dados sintéticos, restaura e
remove a base; não usa dados reais. Rollback de aplicação preserva um backup,
troca somente a imagem anterior e não executa `goose down`. Migrações aplicadas
continuam forward-only; rollback de schema exige nova migration compatível ou
restore deliberado e auditado. Ver ADR 0025.

## 12. Falhas esperadas e resposta

| Falha | Comportamento |
|---|---|
| SEFAZ indisponível | contingência; fila com prazo; alerta |
| Internet do cliente cai | relay opera; UI mostra fila; sync ao voltar |
| Postgres do SaaS cai | api responde 503; relay continua local |
| RabbitMQ atrasa | outbox garante reentrega; worker idempotente |
| Certificado expirado | bloqueia emissão com mensagem clara; não corrompe documento |
| Divergência de sync | tarefa de revisão; nada é sobrescrito em dinheiro/fiscal |
