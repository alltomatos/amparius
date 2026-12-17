# Desenho — #275 (FIN-UI-16): Caixa — manutenção de pontos por CNPJ

17/12/2026, v3 — Go liberado pelo Analista condicionado a este ajuste de
ordem/literais. Desdobramento de #163; decisões de 10/12/2026
(`docs/design/financeiro-decisoes-2026-12-10.md`) e fila
(`docs/design/financeiro-mapa-funcional.md`). Base: `finance-cash-sessions-v2.md`
§"Pontos de caixa" (ADR 0058 §6.2, migration `0062`), em produção desde a
#162. Somente desenho/contrato — nada aqui foi implementado, migrado ou
commitado.

## 1. O que já existe (verificado no código)

- **Dado**: `finance.cash_point` (`migrations/0062`) — `company_id` nullable
  só no ponto `legacy` do tenant; `code` imutável com
  `CHECK (code ~ '^[a-z0-9][a-z0-9-]{0,63}$')`; `UNIQUE (tenant_id,
  company_id, code)`; FK composta para `identity.company`; RLS **por
  tenant** (migration `0074`) com exceção para `company_id IS NULL`.
- **API** (`cash_point_http.go`, `cash_point.go`, `production_http.go:117-119`):
  `POST`/`PATCH` exigem `finance:write`; `GET` exige `finance:read`.
- **Abertura de sessão** (`requireActiveCashPoint`) e consulta de ponto
  (`GET`) já passam por `requireCashPointScope` → `requireFinanceVisibility`
  → `requireFinanceCompany`, que aplica o **escopo financeiro de CNPJ**
  (ADR 0065: lista de empresas permitidas ao usuário — pode ser mais de uma).
- **Frontend**: `CashDialogs.jsx:79` **já filtra** o seletor de abertura por
  `point.company_id === user.companyId && point.status === "active"` — não é
  uma lacuna; v2 deste desenho propôs essa mudança por engano. Correção: só
  um teste de regressão (§9, AC-275-10), nenhuma mudança de código aqui.
- Literal confirmado no código: conflito de versão é `409 VERSION_CONFLICT`
  (`repository.go:34`, `production_http.go:522-523`, mesmo código usado em
  título) — **não** `FINANCE_VERSION_CONFLICT`, que não existe no código.
- Literal confirmado do erro compartilhado de empresa
  (`production_http.go:456-463`, `ErrFinanceCompanyMismatch`): resposta
  `409 FINANCE_COMPANY_MISMATCH` com **um único** campo,
  `details.company_id` — a empresa-alvo do recurso (não há par
  `active_company_id`/`resource_company_id`; a empresa ativa o cliente já
  sabe pela sessão). Mesmo formato a reaproveitar aqui, sem inventar campos
  novos.

## 2. P1 — escopo de escrita confundido com visibilidade (corrigido)

**Confirmado no código.** `requireFinanceCompany` (`scope.go`) só verifica se
a empresa do ponto está **na lista do escopo** (`scope.Allows(companyID)`;
`scope.Global` libera tudo) — nunca compara com a **empresa ativa**
(`principal.CompanyID`). Com escopo `{A,B}` e ativa `A`: abrir sessão ou dar
`PATCH` em ponto de B é aceito hoje (`201`/`200`, não deveria); com escopo
`global`, `PATCH` no ponto `legacy` também é aceito (não deveria).

### Ordem de validação exigida (ajuste deste v3)

O Analista apontou que a correção anterior comparava diretamente com erro
específico antes de resolver visibilidade — ordem errada: visibilidade
**sempre** vem primeiro, para que ponto inexistente, de outro tenant ou
invisível ao usuário produzam exatamente o mesmo `404`, sem distinção. Nova
função `requireCashPointWriteScope(ctx, tx, tenantID, pointID)`, chamada nos
dois fluxos de escrita (abertura de sessão e `PATCH` de status), nesta ordem
estrita:

1. **Visibilidade primeiro.** Resolve o ponto no tenant
   (`cashPointCompanyID`) e aplica `requireFinanceVisibility` exatamente como
   hoje. Ponto inexistente no tenant, de outro tenant (RLS já barra o
   `SELECT`), ou existente mas **fora do escopo** do usuário (inclusive o
   ponto `legacy` quando o escopo é **restrito**, não global) →
   **sempre o mesmo** `404 FINANCE_REFERENCE_NOT_FOUND`, sem revelar qual dos
   três casos ocorreu. Só passa daqui quem é visível.
2. **Legado visível ao escopo global.** Visível e `company_id IS NULL` →
   `409 CASH_POINT_COMPANY_REQUIRED` — o legado nunca aceita escrita nova,
   mesmo visível.
3. **Visível, com empresa, divergente da ativa.** Visível, `company_id`
   presente, mas diferente da empresa ativa do principal (ex.: ponto de B
   visível, ativa A) → `409 FINANCE_COMPANY_MISMATCH` com
   `details.company_id` = empresa do ponto (B), reaproveitando
   `ErrFinanceCompanyMismatch` (#273) sem campo novo.
4. **Empresa do ponto == empresa ativa** → prossegue.

`GET /v1/finance/cash-points` **não muda**: continua listando pelo escopo
financeiro completo (leitura, pode abranger mais de um CNPJ), com `legacy`
visível só no escopo global. `POST /v1/finance/cash-points` **não muda**: já
cria sempre na empresa ativa do principal, nunca do corpo.

### Posição na abertura de sessão (ajuste deste v3)

Na abertura (`POST /v1/finance/cash-sessions`), `requireCashPointWriteScope`
entra **depois** do reconhecimento de replay idêntico já autorizado (chave de
idempotência batendo com requisição anterior idêntica, que deve retornar o
mesmo resultado sem reexecutar guardas) e **antes** de qualquer criação de
sessão nova. Ou seja: replay idêntico de uma abertura já bem-sucedida
continua devolvendo a sessão original mesmo que, entre a criação original e o
replay, o ponto tenha mudado de estado (inativado) — replay não é abertura
nova. Só uma requisição que **não** é replay de sucesso passa pela guarda
nova e pode ser rejeitada.

### Concorrência

A comparação de `status` (passo 2 acima) e a leitura de `version` para o
`expected_version` do `PATCH` acontecem dentro da mesma `WithTenantTx` que
faz o `UPDATE`/lock de linha — nunca em uma leitura solta antes da transação
— para que uma corrida entre duas chamadas (duas inativações concorrentes, ou
abertura concorrente com inativação) seja resolvida pelo controle de versão
otimista do banco, não por uma leitura desatualizada no código Go.

## 3. P1 — Auditoria ausente (fechado)

`CreateCashPoint`/`UpdateCashPointStatus` não chamam `audit.AppendTx` hoje.
Correção, no mesmo `WithTenantTx`:

- **Criação**: `audit.Entry{Action: "finance.cash_point.created",
  ResourceType: "finance.cash_point", ResourceID: <id>, Outcome:
  OutcomeSuccess}`, `Detail` aceito por `audit.ValidateDetail`:
  `{"tenant_id","actor_user_id","cash_point_id","company_id","status"}` — sem
  `code`/`name`. `actor_user_id` de `auth.PrincipalFromContext`.
- **Alteração de status real**: `audit.Entry{Action:
  "finance.cash_point.status_changed", ...}`, `Detail`:
  `{"tenant_id","actor_user_id","cash_point_id","company_id","from_status",
  "to_status"}` — só quando o `UPDATE` efetivamente muda o status.
- **Nenhum evento** quando: `expected_version` divergente
  (`409 VERSION_CONFLICT`); ou `status` pedido igual ao atual com versão
  correta (`200` sem incrementar `version`, sem gravar nada — decisão do
  Analista, não é mudança real).
- Falha forçada de auditoria (teste de integração, padrão AC-08 de conta
  bancária) reverte a transação inteira, tanto no `POST` quanto no `PATCH` —
  nem a criação nem a troca de status ficam gravadas.

## 4. P2 — Tela de manutenção (fechado)

- Não existe tela de manutenção hoje (`client-api.js` não tem
  `createCashPoint`/`updateCashPointStatus`). Fatia de frontend: tela na
  empresa ativa; `finance:read` só habilita consulta (sem botões de
  criar/alterar); `finance:write` habilita os dois.
- Troca de empresa ativa limpa e recarrega a lista antes de mostrar dado da
  nova empresa (nunca mostra pontos da empresa anterior durante o
  carregamento).
- O seletor de abertura de sessão **já está correto** (`CashDialogs.jsx:79`,
  §1) — preservar com teste de regressão, não há mudança a fazer nele.
- Conflito de versão (`409 VERSION_CONFLICT`) no `PATCH` recarrega o ponto e
  mostra o estado atual antes de permitir nova tentativa.

## 5. Inativação — aprovado, sem mudança (documentar explicitamente)

Confirmado por sonda: `409 CASH_POINT_INACTIVE` em abertura nova; movimento,
fechamento e consulta da sessão **já aberta** continuam funcionando; nova
abertura após reativação volta a funcionar. Tratamento de sessão fechada em
aprovação/lote não depende do status do ponto — preservado sem mudança.
Acrescenta-se (§9) teste de **replay após inativação** (AC-275-09b) e teste
de **corrida entre abertura e inativação concorrentes** (AC-275-09c), exigidos
pelo Analista além do teste de inativação simples (AC-275-09a).

## 6. P3 — Idempotência de criação adiada (aceito, fechado)

Unicidade `(tenant_id, company_id, code)` já impede duplicação real. Após
resposta incerta (timeout/erro de rede) ou `409 CASH_POINT_CODE_CONFLICT`, a
tela recarrega a lista da empresa ativa e orienta conferir se o ponto já
existe antes de tentar de novo — sem `Idempotency-Key` própria nesta fatia.
(Nota: isto é sobre `POST /cash-points`; a abertura de sessão **já** usa
`Idempotency-Key` hoje, daí o requisito de reconhecer replay no §2.)

## 7. DER

Acrescentar a `docs/data/DER.md`: bloco `CASH_POINT` (`id`, `tenant_id`,
`company_id` nullable, `code`, `name`, `status`, `version`), relação
`TENANT ||--o{ CASH_POINT : registers`, `COMPANY |o--o{ CASH_POINT : has`
(opcional pelo lado de `COMPANY`, pois o ponto `legacy` não tem empresa) e
`CASH_POINT ||--o{ CASH_SESSION : opens` (toda sessão tem exatamente um
ponto, `point_id NOT NULL` desde a `0062`). Já aplicado no arquivo nesta
revisão; coerente com o esquema real.

## 8. Sem nova migration, sem novo ADR

Confirmado: reaproveita integralmente ADR 0058 §6.2 e a tabela/RLS da `0062`.
A correção de ordem de validação (§2) e a auditoria (§3) são código de
aplicação, não mudança de esquema. Nenhuma migration nova.

## 9. Critérios de aceite testáveis

Todos os testes de escopo exigem `amparius_app` **sem** `BYPASSRLS`,
multi-CNPJ e multi-tenant.

- **AC-275-01**: escopo `{A,B}`, ativa `A`. `POST /cash-sessions` (chave
  nova) com `point_id` de B → `409 FINANCE_COMPANY_MISMATCH`
  (`details.company_id=B`); troca para ativa `B`, repete com chave nova →
  `201`.
- **AC-275-02**: mesmo cenário, `PATCH /cash-points/{id de B}` → `409
  FINANCE_COMPANY_MISMATCH` (`details.company_id=B`); com ativa `B` → `200`.
- **AC-275-03**: escopo `global`, qualquer ativa. `PATCH` no ponto `legacy`
  → `409 CASH_POINT_COMPANY_REQUIRED` (nunca `200`); mesma checagem na
  abertura (`POST /cash-sessions` com `point_id` do `legacy`).
- **AC-275-04**: ponto de empresa **fora do escopo** do usuário (nem A nem
  B) → `404 FINANCE_REFERENCE_NOT_FOUND`, idêntico a ponto inexistente, na
  abertura e no `PATCH`; inclui o caso do ponto `legacy` com escopo
  **restrito** (não global) → mesmo `404`, nunca `409`.
- **AC-275-05**: ponto de outro **tenant** → `404` (RLS por tenant bloqueia o
  `SELECT`; dois tenants reais, sem `BYPASSRLS`).
- **AC-275-06**: criação de ponto com auditoria forçada a falhar → nenhum
  ponto gravado (rollback). `PATCH` de status com auditoria forçada a falhar
  → status não muda (rollback).
- **AC-275-07**: `PATCH` com `expected_version` divergente → `409
  VERSION_CONFLICT`, sem evento de auditoria. `PATCH` pedindo o mesmo
  `status` já vigente com versão correta → `200`, `version` inalterada, sem
  evento novo.
- **AC-275-08**: código duplicado na mesma empresa → `409
  CASH_POINT_CODE_CONFLICT`; código igual em empresa diferente do mesmo
  tenant → `201`.
- **AC-275-09a**: sessão aberta no ponto P; inativar P no meio da sessão →
  movimento, fechamento e consulta da sessão continuam `200`; nova abertura
  em P → `409 CASH_POINT_INACTIVE`; reativar P → nova abertura volta a
  `201`.
- **AC-275-09b (replay após inativação)**: abrir sessão com sucesso
  (`Idempotency-Key` K) no ponto P ativo; inativar P; repetir `POST
  /cash-sessions` com a mesma chave K e o mesmo corpo → devolve a sessão
  original (replay reconhecido antes da guarda de ativo/empresa), não
  `409 CASH_POINT_INACTIVE`.
- **AC-275-09c (corrida abertura×inativação)**: duas transações concorrentes,
  uma abrindo sessão nova em P (chave nova, não replay) e outra inativando P,
  committando em ordens alternadas — o resultado é determinístico pelo lock
  de linha/versão: se a inativação commita primeiro, a abertura concorrente
  vê `status='inactive'` e falha com `409`; se a abertura commita primeiro,
  a inativação sucede e a sessão já aberta não é afetada (§5). Nunca os dois
  sucedem de forma inconsistente (sessão aberta num ponto que a transação
  de inativação já havia marcado inativo antes do commit da abertura).
- **AC-275-10 (frontend, regressão)**: seletor de abertura continua
  mostrando só pontos `active` da empresa ativa (`CashDialogs.jsx:79`); tela
  de manutenção nova lista pontos só da empresa ativa; usuário só com
  `finance:read` não vê controles de criar/alterar; trocar empresa ativa
  limpa a lista antes de recarregar.

## 10. Fatias sugeridas (sequência)

1. **Go**: `requireCashPointWriteScope` (§2, ordem: replay → visibilidade →
   legado → mismatch → prossegue) aplicada em abertura e `PATCH`; auditoria
   de criação/status (§3); testes AC-275-01 a 09c. Sem migration. **Liberado
   pelo Analista para iniciar.**
2. **Frontend**: tela de manutenção (criar, listar, ativar/inativar) na
   empresa ativa; `createCashPoint`/`updateCashPointStatus` em
   `client-api.js`; teste de regressão do seletor existente; AC-275-10.
3. **Documentação**: guia de cadastro/manutenção de ponto por CNPJ e ajuda
   contextual, padrão #274; DER já atualizado (§7).
4. **CI/CD**: nenhuma migration — regressão normal, sem fatia própria.
5. **Testador**: AC-275-01 a 10 em hml multi-CNPJ/multi-tenant.

## 11. Pendências

Nenhuma pendência aberta de literal ou ordem de validação após este ajuste.
Nome das actions de auditoria (`finance.cash_point.created`/
`.status_changed`) segue a convenção dos demais recursos do módulo e está
fechado neste desenho; cabe só confirmação final no code review do Go.
