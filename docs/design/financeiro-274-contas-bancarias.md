# #274 — FIN-UI-15: Contas bancárias — cadastro e saldo inicial por CNPJ

Status: **desenho e proposta de contrato v4 para parecer final do Analista**,
16/12/2026. A v1 recebeu 3 P1 e 1 P2; a v2 aplicou as correções; a v3 fechou
os 3 P2 seguintes e o Analista liberou parcialmente (Go A, Go B —
projeção + migration `0083` — e telas de contas bancárias), segurando a
integração de aprovação/baixa AP. A v4 fecha os 2 P2 de AP restantes e registra
as decisões do Analista/Líder. **Nenhuma fatia é despachada por este
Arquiteto; após o retorno desta v4, o Líder despacha Go A.** Depende de
[#273](https://github.com/alltomatos/amparius/issues/273) (centro de custo,
homologada e fechada em hml) e reaproveita a base de
[FIN-03D #161](https://github.com/alltomatos/amparius/issues/161). Nenhum
código, migration, configuração ou guia é alterado nesta entrega; a redação do
adendo de ADR fica para o Analista/Engenheiro Go. O contrato proposto está em
[docs/contracts/finance-bank-accounts-v1.md](../contracts/finance-bank-accounts-v1.md).

Referências lidas: corpo e critérios de aceite da
[#274](https://github.com/alltomatos/amparius/issues/274),
[mapa funcional](financeiro-mapa-funcional.md) (§3 "Contas bancárias e
fluxo"), [decisões de 10/12/2026](financeiro-decisoes-2026-12-10.md) e [de
16/12/2026](financeiro-decisoes-2026-12-16.md), [ADR
0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md) (§1.1, §7, §8, AC-18
a AC-20), [ADR 0054](../adr/0054-centro-custo-por-cnpj.md), [ADR
0047](../adr/0047-finance-cash-sessions.md), [ADR
0038](../adr/0038-control-plane-cp06.md), [ADR
0065](../adr/0065-escopo-financeiro-cnpj-por-usuario.md), [ADR
0057](../adr/0057-ajuda-contextual.md), migrations `0003` (tabela e RLS),
`0015`/`0016` (grants), `0057` (`opening_balance`/`opening_balance_at`),
`0061` (`company_id` e projeção), `0073`/`0074` (escopo financeiro), `0079`
(categorias), `0081` (fronteira de empresa do centro de custo), e o código de
`cash_flow.go`, `cash_scope.go`, `cost_center_title.go`, `category.go`,
`production_http.go`, `settlement_repository.go`, `approval_repository.go`,
`SettlementDialog.jsx`, `TitleDetail.jsx`, `web/staging/client-api.js` e
`internal/platform/audit/audit.go`.

## 0. O que mudou nesta revisão (v2) — resposta ao parecer do Analista

| Ponto | Correção v2 (ver seção) |
| --- | --- |
| **P1.1 — Auditoria com `name`/dados bancários derruba a criação** | §4.1 e §4.4: payload de auditoria explícito só com IDs, códigos controlados (`kind`, `status`, booleano de identificador completo), valores monetários e data — **sem `name`, `bank_code`, `branch`, `account_number` nem objeto `after`**. `audit.ValidateDetail` rejeita chave contendo `name`; a auditoria roda na mesma transação e falha forçada causa rollback (teste de atomicidade). |
| **P1.2 — Projeção cross-company sem `finance:read` efetivo** | §6.1 e contrato: `GET /v1/finance/cash-flow` passa a resolver a empresa-alvo com a mesma ordem da listagem — fora do escopo/inexistente/outro tenant → `404` opaco; existente no escopo sem `finance:read` efetivo → `403 FINANCE_SCOPE_DENIED`; checagem antes de ler/retornar qualquer dado (inclusive IDs/saldos/datas). Rota entra em `ResolveFinanceScopeForTarget`. |
| **P1.3 — Overflow e limite monetário fora do inteiro seguro de JS** | §3.3 e §6.3: limite de entrada `MAX_FINANCE_AMOUNT_CENTS = 999999999999999` (15 dígitos, ~R$ 10 trilhões, abaixo de `Number.MAX_SAFE_INTEGER`, com round-trip exato); projeção usa aritmética verificada (`math/big`/checada) em toda a cadeia (saldo inicial, caixa aberto, lançamentos, saldo diário e final) e, se algum total/intermediário exceder `±MAX_FINANCE_AMOUNT_CENTS`, falha fechada com **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem arredondar nem devolver projeção parcial. |
| **P2.1 — `bank_account_id` descartado no client web** | §5.2: corrigir `web/staging/client-api.js` (`settleInstallment` passa a ler e enviar `bank_account_id`), propagar no corpo/fingerprint/retry e em todos os fluxos de aprovação/retomada; testes web e de contrato. |
| **P2.2 — Conta inativa em baixa nova** | §5.3 (decisão do Líder): escrita nova com conta `inactive` → `409 BANK_ACCOUNT_INACTIVE`; somente replay idempotente válido é aceito. Título legado sem empresa não vincula conta → `409 BANK_ACCOUNT_COMPANY_REQUIRED`, seguindo `cash_scope.go` no restante. |
| **P2.3 — DER sem a relação opcional de `bank_account` com `company`** | `docs/data/DER.md`: relação `COMPANY |o--o{ BANK_ACCOUNT` e bloco da entidade com `company_id FK nullable`, `opening_balance`, `opening_balance_at` e `idempotency_key`. |
| **P2.4 — Migration e Caddy sem provas suficientes** | §3.4 e §4.3: testes de instalação limpa e upgrade `0081→0082` como papel de migration, runtime como `amparius_app` sem `BYPASSRLS`, replay concorrente cross-company/tenant; Caddy com GET/POST exatos, limite 4 KB do POST, métodos errados e paths malformados. |
| **P2.5 — Duplicidade, legado `cash`, PATCH** | §2 e §3.2: identificador bancário completo `(bank_code, branch, account_number)` único por CNPJ (`409 BANK_ACCOUNT_DUPLICATE`, índice parcial apenas para linhas novas + checagem no repositório sob lock); `kind='cash'` legado não soma na projeção, continua listável/marcado; PATCH/desativar/editar saldo/data segue follow-up. |

## 0b. O que mudou nesta revisão (v3) — 3 P2 do Analista + decisões do Líder

| Ponto | Correção v3 (ver seção) |
| --- | --- |
| **P2.1 — Saldo legado acima do inteiro seguro de JS na lista/projeção** | §3.3, §4.2, §6.3 e §6.4: o teto continua valendo só na criação; **qualquer resposta** (lista, projeção ou `bank_opening_balance_excluded`) que contenha/considere saldo legado acima de `MAX_FINANCE_AMOUNT_CENTS`/limite seguro falha fechada com **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem corpo parcial nem arredondamento. O preflight read-only detecta e relata esses legados. Teste com saldo legado acima de `Number.MAX_SAFE_INTEGER` com data ausente e futura: navegador recebe o erro documentado ou o valor exato, nunca parcial/arredondado. |
| **P2.2 — AP replay antes do teto de aprovação** | §5.4: em `SettlePayableInstallment` sem `approval_id`, resolver primeiro o pagamento existente pela `Idempotency-Key` e comparar o corpo completo. Replay idêntico devolve o pagamento original (`201`) sem olhar teto atual, sem criar pedido e sem `APPROVAL_REQUIRED`; corpo divergente → `409 IDEMPOTENCY_CONFLICT`. Teste: pagar → desativar conta → baixar teto → retry idêntico devolve o original; corpo divergente conflita. |
| **P2.3 — Escolha da conta na aprovação AP e após reload** | §3.4, §5.2 e contrato de aprovações: nova migration **`0083`** adiciona `bank_account_id` nullable em `finance.approval` (FK composta, append-only preservado); `POST /payments` acima do teto e `POST /approvals` persistem a escolha quando disponível e todas as respostas a devolvem. Na retomada, se a conta persistida não estiver mais disponível, a UI exige **seleção explícita** (nunca descarta silenciosamente); o retry final preserva a escolha confirmada. Teste requisição → reload → aprovar → retomar. |
| **Decisão 4 — status do erro de limite** | Trocado `422` por **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`** em desenho, contrato e critérios (limite atingido por dado financeiro armazenado). Os três `409` de conta bancária (`BANK_ACCOUNT_DUPLICATE`, `BANK_ACCOUNT_INACTIVE`, `BANK_ACCOUNT_COMPANY_REQUIRED`) permanecem. |
| **Decisão 5 — semântica idêntica de duplicidade** | §3.1/§3.2: trim + vazio→nulo idênticos na busca de legado, no lock e nas expressões do índice; zeros à esquerda preservados (comparação textual); teste de dois identificadores completos concorrentes criando exatamente uma conta e uma linha de auditoria. Identificador incompleto segue fora da checagem. |
| **Decisão 6 — liberação de execução** | Nenhuma fatia é despachada até o parecer final da v3; Go A (migration `0082` + create) pode iniciar assim que o Analista liberar; Go B pode iniciar a checagem de autorização da projeção, sem avançar no restante do contrato segurado. |

## 0c. O que mudou nesta revisão (v4) — 2 P2 de AP + decisões do Analista/Líder

| Ponto | Correção v4 (ver seção) |
| --- | --- |
| **P2.1 — Replay de aprovação pendente aplicava a guarda de conta ativa** | §5.4: ordem obrigatória dentro da transação — (1) pagamento existente pela `Idempotency-Key` (replay/compare, sem teto nem guardas); (2) pedido de aprovação existente pela mesma chave (compara `installment_id`, `amount_cents`, `company_id`, `bank_account_id`; idêntico → `409 APPROVAL_REQUIRED` com o `approval_id` original, sem linha nova, **sem revalidar conta ativa nem teto**; divergente → `409 IDEMPOTENCY_CONFLICT`); (3) só quando não existe nem pagamento nem pedido aplicam-se as guardas de pedido novo (conta ativa, empresa do título, referências) e então teto/aprovação/baixa. AC-34 cobre pedir → desativar → reenviar mesmo corpo/chave → mesmo `approval_id`; chave nova com inativa → `409 BANK_ACCOUNT_INACTIVE`; retomada aprovada exige conta ativa substituta ou escolha explícita sem conta. |
| **P2.2 — Decisão AP e escrita fora da mesma fronteira transacional** | §5.4/§5.5 e contrato: `SettlePayableInstallment` (e a criação de aprovação de `installment_id`) rodam em **uma única transação** `WithTenantTx` com **um único advisory lock canônico** por tenant+`Idempotency-Key` (`payment-release`), cobrindo lookup de pagamento, lookup/criação de aprovação, decisão de teto (`resolvePaymentThresholdCents`), guardas de escrita nova, `INSERT` de pagamento/settlement/aprovação e auditoria. Helpers extraídos transaction-aware (`settleInstallmentTx`, `requestPaymentApprovalTx`) — sem `WithTenantTx` aninhado, sem chamar `SettleInstallment`/`RequestPaymentApproval` públicos dentro da transação. AC-35 cobre retries concorrentes com a mesma chave e mudança de teto entre tentativas: um único desfecho; existindo pagamento, retry devolve-o sem criar aprovação. |
| **Decisão do Analista/Líder — ADR 0058** | §8: adendo datado com o título exato **"Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP"**, referenciando §§1, 3, 7, 8 e 10 da ADR 0058; o adendo datado #274 em `finance-approvals-v1.md` é suficiente (sem ADR próprio). |
| **Decisão do Analista/Líder — migration 0083** | §3.4: aceita; `bank_account_id` nullable, append-only preservado; provar rejeição de FK cross-tenant e same-tenant/wrong-company via API (além da FK composta no banco). |
| **Decisão do Analista/Líder — saldos legados** | §11/§12: remediação manual aceita como follow-up de dados; rodar o preflight somente-leitura **antes da HML**; para empresas afetadas verificar `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo parcial e **não alterar valores armazenados sem autorização**. |
| **Decisão do Analista/Líder — despacho** | §9: Go A, Go B (projeção + migration `0083`) e telas de contas bancárias liberados; integração de aprovação/baixa AP segue segurada até o parecer final desta v4. Este Arquiteto não despacha fatias; após o retorno, o Líder despacha Go A. |

## 1. O que já existe (confirmado no código) e o que falta

| Peça | Estado atual | Conclusão para #274 |
| --- | --- | --- |
| `finance.bank_account` | Tabela da `0003` com `id`, `tenant_id`, `name`, `kind` (`checking`/`savings`/`cash`), `bank_code`, `branch`, `account_number`, `status` (`active`/`inactive`), `version`, timestamps; `opening_balance numeric(18,2) NOT NULL DEFAULT 0 CHECK (>= 0)` e `opening_balance_at date` (`0057`); `company_id uuid` **nullable** com FK composta `(tenant_id, company_id) → identity.company` (`0061`). RLS **somente por tenant** (`bank_account_tenant_isolation`, `0003`), sem política por `app.company_id`. Grants: `SELECT, INSERT` para `amparius_app` (`0015`); `UPDATE/DELETE` revogados (`0016`). | Reaproveitar a tabela. Não há migration de RLS. A criação exige `company_id`; contas legadas com `company_id NULL` permanecem intactas (balde "sem CNPJ"). |
| Projeção de caixa (`GET /v1/finance/cash-flow`) | `cash_flow.go:99-106` soma `opening_balance` das contas da empresa com `opening_balance_at IS NOT NULL AND opening_balance_at <= startDate`; não filtra `status` nem `kind`; conta sem data/futura entra com 0 e não há aviso nem checagem de permissão efetiva na empresa-alvo (só escopo). `startDate` é o dia civil em `America/Sao_Paulo`. | Checar `finance:read` efetivo na empresa-alvo antes de ler; somar apenas contas `active` de `kind` `checking`/`savings`; excluir `kind='cash'` legado; expor `bank_opening_balance_excluded`; saldo legado > `MAX` ou aritmética estourada → `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo parcial. Saldo é manual. |
| Baixa (`POST /v1/finance/payments`) | Aceita `bank_account_id` opcional; valida em `requireBankAccountInCompany` (`cash_scope.go:182-204`): tenant, visibilidade no escopo (`404`), mesma empresa do título (`403 FINANCE_SCOPE_DENIED`; conta legada sem empresa também `403` quando o título tem empresa); `titleCompany == nil` não exige coerência hoje. Replay compara `bank_account_id` no corpo (`IDEMPOTENCY_CONFLICT`). Em AP sem `approval_id`, o teto é checado antes de olhar replay: um retry após mudança de teto pode devolver `APPROVAL_REQUIRED` em vez do pagamento original. **Client web:** `web/staging/client-api.js` (`settleInstallment`, linha ~475) desestrutura o corpo **sem `bank_account_id`** e o descarta; `SettlementDialog.jsx` não tem campo de conta. | Backend: guarda só em escrita nova (conta inativa → `409 BANK_ACCOUNT_INACTIVE`; título sem empresa com conta → `409 BANK_ACCOUNT_COMPANY_REQUIRED`), mantendo replay válido inclusive com conta inativa; AP resolve replay idêntico/diferente **antes** do teto. Frontend: corrigir `client-api.js`, adicionar seletor e persistência da escolha em aprovação/retomada. |
| Aprovação (`finance.approval`) | `0060`: tabela append-only (`GRANT SELECT, INSERT`), sem campo de corpo/forma de pagamento; `RequestPaymentApproval` grava só `installment_id`, `amount_cents`, empresa, solicitante e chave; `POST /v1/finance/approvals` aceita `installment_id`/`cash_session_id`/`company_id`/`amount_cents`. `approvalResponse` devolve só esses dados + decisão/consumo. | Migration `0083` adiciona `bank_account_id uuid` nullable com FK composta `(tenant_id, bank_account_id) → finance.bank_account(tenant_id, id)`; `POST /payments` (acima do teto) e `POST /approvals` persistem a escolha; respostas a incluem; replay compara o campo. UI usa o valor persistido na retomada e exige nova seleção explícita se indisponível. |
| API de contas bancárias | **Não existe** rota autenticada de cadastro/listagem; `/v1/finance/account` do modo dev é plano de contas contábil, não conta bancária. | Criar `POST` e `GET /v1/finance/bank-accounts`. |
| Auditoria | `audit.ValidateDetail` (`audit.go:259-312`) rejeita chave contendo `name`, `cpf`, `cnpj`, `email`, `phone`, `address`, `birth`, `note`, `message`, `password`, `secret`, `token` (exceto sufixos `_id`/`_ref`) e strings com 10–14 dígitos sem letra. `normalizeEntry` exige que a empresa do registro seja a do contexto/principal. | Payload explícito sem nomes/dados bancários (§4.4). Auditoria na mesma transação da conta; erro de auditoria faz rollback. |
| Escopo financeiro | `RequireFinanceScope` exige empresa ativa no escopo; `ResolveFinanceScopeForTarget` autoriza alvo explícito; `requireFinanceVisibility` → 404 opaco; `EffectivePermissionLister` + `CompanyBelongsToTenant` já injetados (`WithCostCenterCompanyAccess`) para listagem de centro de custo (#273). | Reaproveitar exatamente o padrão em listagem, criação e agora na projeção. Sem `SECURITY DEFINER`, sem `JOIN identity`. |
| UI | Não há aba de Contas bancárias; existe filtro Empresa reutilizável (`ParcelasPanel.jsx`/`company-labels.js`). | Nova aba "Contas bancárias" e seletor de conta na baixa. |
| Ajuda | `screens.js`, `help-panel.js`, `help-coverage.json` e `docs/userguide/` têm o padrão das outras abas. | Nova tela `erp.finance.bank-accounts`, guia `erp-financeiro-contas-bancarias.md` e índice. |

## 2. Decisões de negócio (inclui decisões do Líder em 16/12/2026)

1. **Saldo manual.** `opening_balance` é o saldo **informado manualmente** na
   data `opening_balance_at`; não há extrato, OFX/CNAB, conciliação bancária,
   remessa/retorno, transferência, iniciação de pagamento nem integração
   bancária (#99 segue adiado). `bank_balance_available` continua `true`.
2. **Conta sempre de um CNPJ na criação.** Toda conta criada pela API pertence
   à empresa ativa da sessão (`principal.CompanyID = app.company_id`); o
   `company_id` do corpo precisa ser igual a ela, senão `409
   FINANCE_COMPANY_MISMATCH` (mesma regra da #273 v4). `audit.normalizeEntry`
   não muda.
3. **Leitura cross-company com permissão efetiva.** Em escopo global, ler
   contas de outra empresa exige `finance:read` efetivo na empresa-alvo
   (`ListEffectivePermissions`, `RecordScopeAll`). Em lista, criação e
   **projeção**, a ordem é: fora do escopo restrito/inexistente/outro tenant →
   `404 FINANCE_REFERENCE_NOT_FOUND`; existente no escopo sem permissão
   efetiva → `403 FINANCE_SCOPE_DENIED`; autorizado → lê. A projeção só lê
   depois da checagem (nenhum ID/saldo/data de B é devolvido a quem só lê A).
4. **Tipo aceito na criação:** `checking` e `savings`. `cash` é valor legado do
   domínio (`0003`), recusado no `POST` (`400 VALIDATION_ERROR`), continua
   listável e **marcado como legado** na UI.
5. **Saldo inicial e data obrigatórios na criação:** `opening_balance_cents`
   inteiro, `0 <= valor <= 999999999999999` (15 dígitos, ~R$ 10 trilhões,
   abaixo de `Number.MAX_SAFE_INTEGER`; round-trip exato em JS via BigInt do
   client-api); `opening_balance_at` data civil `AAAA-MM-DD` (passada, hoje ou
   futura). Negativo permanece proibido pelo `CHECK (opening_balance >= 0)` da
   `0057` (decisão do Líder: manter). Limite de centavos detalhado no §3.3.
6. **Conta inativa (decisão do Líder):** criação/uso novo com conta inativa é
   rejeitado; na baixa, **somente replay idempotente válido** com conta
   inativa é aceito (`409 BANK_ACCOUNT_INACTIVE` para escrita nova, §5.3).
7. **Duplicidade (decisão do Líder, detalhada na v3):** impede identificador
   bancário completo duplicado dentro do mesmo CNPJ. Identificador definido
   como a tupla textual normalizada `(bank_code, branch, account_number)` com
   **a mesma semântica de trim e vazio→`null`** na busca de legado, no lock e
   nas expressões do índice; zeros à esquerda são preservados (comparação
   textual, sem cast numérico). Comparada apenas quando os três estão
   presentes; dois bancos diferentes com mesma agência/número não colidem;
   contas sem identificador completo não são bloqueadas (limitação
   documentada). Duplicidade → `409 BANK_ACCOUNT_DUPLICATE` (§3.2).
8. **Legado `kind='cash'` (decisão do Líder):** **não soma** na projeção
   automática de saldo enquanto não houver confirmação de que representa fundos
   fora de sessões de caixa abertas; continua listável e marcada como legado.
   Follow-up para reconciliação do legado (§11).
9. **Título legado sem empresa:** seguir o contrato de `cash_scope.go`
   (visibilidade `404`, coerência `403` quando o título tem empresa); **para
   vincular conta em escrita nova**, título sem `company_id` é recusado com
   erro claro `409 BANK_ACCOUNT_COMPANY_REQUIRED` (§5.3). Baixa sem conta
   continua com o comportamento atual.
10. **PATCH/desativar/editar saldo/data (decisão do Líder):** continua
    follow-up, fora desta fatia (exige grant de `UPDATE`, auditoria
    antes/depois e `expected_version`).
11. **i18n pt-BR; es-419 congelado** (decisão 10/12 nº 1). **Sem PII:** nome,
    banco, agência e número não vão para logs estruturados nem para o detalhe
    de auditoria.
12. **Saldo legado acima do limite seguro (decisão do Líder, v3):** o teto
    `MAX_FINANCE_AMOUNT_CENTS = 999999999999999` vale na criação, mas linhas
    legadas `numeric(18,2)` podem exceder o inteiro exato de JS. O contrato
    continua inteiro em centavos: **qualquer resposta que contenha/considere
    valor acima do limite** (lista, projeção ou `bank_opening_balance_excluded`)
    falha fechada com `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial,
    arredondamento ou truncamento. O preflight read-only detecta e relata
    esses legados; nenhum valor é corrigido automaticamente. O código `422`
    antes proposto deixa de existir — o erro é **`409`**
    `FINANCE_AMOUNT_LIMIT_EXCEEDED` (limite atingido por dado financeiro
    armazenado).
13. **AP: replay antes do teto (decisão do Líder, v3):** em
    `SettlePayableInstallment` sem `approval_id`, primeiramente resolver o
    pagamento existente pela `Idempotency-Key` e comparar o corpo completo:
    replay idêntico devolve o pagamento original (`201`) sem nova aprovação e
    sem consultar o teto atual; corpo divergente → `409
    IDEMPOTENCY_CONFLICT`. Só quando não existe pagamento para a chave o fluxo
    segue para teto/aprovação/baixa (§5.4).
14. **Escolha da conta sobrevive à aprovação e ao reload (decisão do Líder,
    default do Analista):** persistir `bank_account_id` no pedido de
    aprovação (`finance.approval`) quando disponível. Na retomada, o UI
    pré-seleciona a conta persistida; se ela não estiver mais disponível
    (inativa, ausente, fora do escopo ou lista incompleta), o UI exige uma
    **nova seleção explícita** e nunca descarta silenciosamente uma conta
    previamente selecionada. O retry final preserva a escolha confirmada
    (§3.4 e §5.2).
15. **Semântica de duplicidade idêntica em todos os pontos (decisão do
    Líder, v3):** busca de legado, lock e índice usam exatamente o mesmo
    `trim`/vazio→`null`, preservando zeros à esquerda; dois identificadores
    completos concorrentes criam exatamente uma conta e uma linha de
    auditoria.
16. **Replay de aprovação pendente antes das guardas de pedido novo
    (decisão do Analista/Líder, v4):** na baixa AP, se já existe pedido de
    aprovação para a mesma `Idempotency-Key` (sem pagamento), o mesmo corpo
    devolve `409 APPROVAL_REQUIRED` com o `approval_id` original, sem
    revalidar conta ativa/teto e sem linha nova; só quando não existe
    pagamento nem pedido aplicam-se as guardas de pedido novo (§5.4).
17. **Fronteira transacional única da baixa/aprovação AP (decisão do
    Analista/Líder, v4):** lookup de pagamento, lookup/criação de aprovação,
    decisão de teto, guardas e escrita ocorrem na mesma transação
    `WithTenantTx`, serializados por um único advisory lock canônico por
    tenant+`Idempotency-Key` (`payment-release`), com helpers
    transaction-aware (§5.5). Retries concorrentes, mesmo com mudança de teto
    entre tentativas, produzem um único desfecho.
18. **Adendo de ADR e migration 0083 (decisão do Analista/Líder, v4):**
    adendo datado à ADR 0058 com o título exato "Adendo de 16/12/2026 — #274:
    contas bancárias e aprovação AP", referenciando §§1, 3, 7, 8 e 10; o
    adendo datado #274 em `finance-approvals-v1.md` é suficiente.
    `bank_account_id` permanece nullable/append-only; rejeição de FK
    cross-tenant e same-tenant/wrong-company provada via API além da FK.
    Remediação de saldos legados é follow-up de dados: preflight read-only
    antes da HML, verificação de `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo
    parcial e nenhuma alteração de valor armazenado sem autorização.

## 3. Modelo de dados, limite monetário e migration

Nenhuma tabela nova e nenhuma mudança de RLS. A migration `0082` cria a
idempotência, o índice de identificador para linhas novas e o `CHECK`
condicional; a regra de duplicidade também é validada no repositório com a
mesma semântica. A migration `0083` adiciona `bank_account_id` ao pedido de
aprovação (§3.4).

### 3.1 Migration `0082_finance_bank_account_creation.sql` (forward-only)

```sql
-- +goose Up
ALTER TABLE finance.bank_account ADD COLUMN idempotency_key text;

CREATE UNIQUE INDEX bank_account_tenant_idempotency_uq
    ON finance.bank_account (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- Defesa de concorrência para o identificador bancário completo em linhas
-- criadas pela API (idempotency_key preenchida). Linhas legadas (sem chave)
-- ficam fora do índice para não falhar em duplicidades históricas; o
-- repositório as considera na checagem sob lock com o mesmo trim/nulo.
-- Expressões explícitas: texto, sem cast numérico (zeros à esquerda preservados).
CREATE UNIQUE INDEX bank_account_creation_identifier_uq
    ON finance.bank_account (
        tenant_id,
        company_id,
        (NULLIF(btrim(bank_code), '')),
        (NULLIF(btrim(branch), '')),
        (NULLIF(btrim(account_number), ''))
    )
    WHERE idempotency_key IS NOT NULL
      AND company_id IS NOT NULL
      AND NULLIF(btrim(bank_code), '') IS NOT NULL
      AND NULLIF(btrim(branch), '') IS NOT NULL
      AND NULLIF(btrim(account_number), '') IS NOT NULL;

-- Rede de segurança: toda conta criada pela API (que sempre grava
-- idempotency_key) tem empresa; legado/fixtures sem chave e sem company_id
-- continuam válidos.
ALTER TABLE finance.bank_account
    ADD CONSTRAINT bank_account_company_required_on_key_ck
    CHECK (idempotency_key IS NULL OR company_id IS NOT NULL);

-- +goose Down
ALTER TABLE finance.bank_account DROP CONSTRAINT bank_account_company_required_on_key_ck;
DROP INDEX bank_account_creation_identifier_uq;
DROP INDEX bank_account_tenant_idempotency_uq;
ALTER TABLE finance.bank_account DROP COLUMN idempotency_key;
```

- `idempotency_key` nullable; chave única **por tenant** (índice parcial), como
  `title_tenant_idempotency_uq` (`0027`). Reutilizar a mesma chave em outra
  empresa do mesmo tenant ou com corpo divergente → `409 IDEMPOTENCY_CONFLICT`;
  em outro tenant a chave é independente (mesma chave pode criar conta em cada
  tenant).
- `bank_code`/`branch`/`account_number` são gravados normalizados: `trim`;
  string vazia vira `NULL`; zeros à esquerda preservados; sem validação de
  dígito verificador. O índice `bank_account_creation_identifier_uq` cobre
  somente linhas novas com os três campos presentes e usa as mesmas expressões
  `NULLIF(btrim(...), '')` da busca de legado e do lock.
- `CHECK (idempotency_key IS NULL OR company_id IS NOT NULL)` bloqueia conta
  nova da API sem empresa (a API sempre grava a chave) sem invalidar legado nem
  fixtures/scripts que inserem direto sem chave. `amparius_app` já tem
  `SELECT, INSERT` de tabela (`0015`), que cobre as colunas novas; **sem grant
  novo e sem `UPDATE`**.
- RLS permanece a da `0003` (tenant). O filtro por empresa é explícito no
  `WHERE` (`tenant_id=$1 AND company_id=$2`).
- Rollback é o `Down` padrão; forward-only para correções futuras.

### 3.2 Duplicidade no repositório (além do índice)

Na **criação nova** (chave ainda inexistente), depois de validar escopo,
permissão, empresa ativa e antes do `INSERT`, se `(bank_code, branch,
account_number)` estiver completo (os três valores normalizados não nulos):

1. adquire `lockFinanceKey(ctx, tx, tenantID, "bank-account-identifier",
   companyID + "|" + bankCodeNormalizado + "|" + branchNormalizada + "|" +
   accountNumberNormalizado)` — após o lock de idempotência, na mesma
   transação; a chave do lock usa o texto normalizado (zeros à esquerda
   preservados, sem cast numérico);
2. consulta `finance.bank_account` com **a mesma semântica de trim/nulo**
   usada no lock e no índice, incluindo linhas legadas (`idempotency_key
   NULL`):

```sql
SELECT 1 FROM finance.bank_account
WHERE tenant_id = $1
  AND company_id = $2
  AND NULLIF(btrim(bank_code), '') = $3
  AND NULLIF(btrim(branch), '') = $4
  AND NULLIF(btrim(account_number), '') = $5
LIMIT 1
```

3. existindo uma linha com identificador igual → `409 BANK_ACCOUNT_DUPLICATE`
   ("já existe conta bancária com o mesmo banco, agência e número nesta
   empresa"), sem inserir nem auditar. Duas requisições concorrentes com
   chaves diferentes e o mesmo identificador serializam pelo lock: **uma cria
   exatamente uma conta e exatamente uma linha de auditoria**, a outra recebe
   `409 BANK_ACCOUNT_DUPLICATE` sem auditoria (o índice parcial é a defesa de
   banco).
   - O lock de idempotência é adquirido antes do lock de identificador; não há
     ciclo de espera (um mesmo identificador é sempre o segundo lock).
   - Replay da mesma `Idempotency-Key` é resolvido antes da checagem de
     duplicidade; não cria linha nem conflita consigo mesmo.
   - Zeros à esquerda: `"001"` é comparado como `"001"` (distinto de `"1"`),
     em lock, busca e índice; a comparação é textual após trim/vazio→null, sem
     case-fold.
   - Se algum dos três campos estiver ausente (ou vazio após trim), a conta é
     aceita sem checagem de duplicidade (identificador incompleto); o preflight
     relata os casos existentes para acompanhamento.

### 3.3 Limite monetário, overflow e saldos legados acima do limite

- **Constante de contrato** `MAX_FINANCE_AMOUNT_CENTS = 999_999_999_999_999`
  (15 dígitos; R$ 9.999.999.999.999,99 ≈ R$ 10 trilhões). É menor que
  `Number.MAX_SAFE_INTEGER = 9_007_199_254_740_991` e bem menor que o máximo
  de `numeric(18,2)` (999.999.999.999.999.999 centavos). `opening_balance_cents`
  aceita `0..MAX_FINANCE_AMOUNT_CENTS`; acima disso (ou não inteiro/negativo)
  → `400 VALIDATION_ERROR`. Os clientes web trafegam `_cents` como BigInt na
  leitura (`readCentsJSON`) e validam o limite no envio (`wireCents`, que deve
  também rejeitar número não seguro — `Number.isSafeInteger`).
- **Criação:** valor convertido para `numeric(18,2)` sem float
  (`centsToNumeric`); round-trip exato em `0`, `1`, valores intermediários e
  `MAX_FINANCE_AMOUNT_CENTS`; `MAX+1` → `400`.
- **Legado acima do limite na leitura (decisão do Líder, v3):** o teto novo só
  vale na criação; linhas legadas `numeric(18,2)` podem exceder o limite
  seguro. Antes de devolver dados, a **listagem** e a **projeção** detectam se
  há saldo acima do limite na empresa-alvo, comparando em SQL `numeric` (nunca
  convertendo para `int64`/float primeiro):
  `opening_balance * 100 > 999999999999999` (para `opening_balance` em reais)
  ou equivalente. Se existir **qualquer** conta da empresa-alvo
  (`tenant_id`, `company_id`) com saldo acima de `MAX_FINANCE_AMOUNT_CENTS` —
  ativa ou inativa, com ou sem data, `kind='cash'` ou não —, a resposta é
  **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`** ("valor excede o limite monetário
  suportado"), sem corpo parcial, sem `items`, sem `daily_balance` e sem
  arredondar/truncar. A regra é fail-closed para nunca entregar valor
  impreciso ao navegador; o preflight lista os legados a sanear manualmente.
  Corpos de erro não incluem o valor nem dados da conta.
- **Projeção (`ProjectCashFlow`) — aritmética verificada:** toda a aritmética
  agregada — saldo das contas + caixa aberto, cada lançamento, saldo acumulado
  diário e saldo final — roda com inteiros verificados (int64 com `Add/Sub`
  checados ou `math/big` antes de converter; nunca `float`, nunca wrap
  silencioso do `int64`). Qualquer valor intermediário ou de saída fora de
  `[-MAX_FINANCE_AMOUNT_CENTS, +MAX_FINANCE_AMOUNT_CENTS]` aborta a projeção
  inteira com **`409 FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem arredondar e sem
  devolver JSON parcial. A conversão de cada `numeric` do banco
  (`numericToCents`) que falhar/estourar também vira esse erro documentado
  (não `500` genérico). O erro é `409` em todo o contrato (`422` não é usado).
- **Aceite:** valores de fronteira (0, 1, `MAX`, `MAX+1`, saldo diário
  negativo em `-MAX`, tentativa de `MAX + MAX`) e legado acima de
  `Number.MAX_SAFE_INTEGER` com data ausente e futura: o navegador recebe o
  valor exato ou `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, nunca parcial,
  arredondado ou com wraparound.

### 3.4 Migration `0083_finance_approval_bank_account.sql` (decisão do Líder, v3)

```sql
-- +goose Up
ALTER TABLE finance.approval ADD COLUMN bank_account_id uuid;
ALTER TABLE finance.approval
    ADD CONSTRAINT approval_tenant_bank_account_fk
        FOREIGN KEY (tenant_id, bank_account_id)
        REFERENCES finance.bank_account (tenant_id, id);

-- +goose Down
ALTER TABLE finance.approval DROP CONSTRAINT approval_tenant_bank_account_fk;
ALTER TABLE finance.approval DROP COLUMN bank_account_id;
```

- **Aceita pelo Analista/Líder (v4).** Coluna nullable; pedidos antigos e
  pedidos de caixa continuam com `NULL`. FK composta por tenant (o banco não
  valida coerência de empresa; a validação de tenant/escopo/empresa e da
  conta é feita em código, no mesmo padrão das referências de pagamento;
  a FK composta rejeita `bank_account_id` de outro tenant mesmo em escrita
  direta). `finance.approval` continua append-only (`approval_append_only`),
  sem `UPDATE`; `GRANT SELECT, INSERT` de tabela já cobre a coluna nova.
  Rollback é o `Down` padrão.
- **Provas exigidas de FK/empresa:** via API, `POST /payments` e `POST
  /approvals` com `bank_account_id` de conta de **outro tenant** →
  `404 FINANCE_REFERENCE_NOT_FOUND` (opaco, antes da FK); conta do **mesmo
  tenant em empresa errada** → `403 FINANCE_SCOPE_DENIED` (coerência, antes da
  FK); pedido de aprovação/baixa não é gravado nem auditado. Em teste de
  banco, `INSERT` direto em `finance.approval` com conta de outro tenant é
  rejeitado pela FK composta (`23503`).
- `RequestPaymentApproval` ganha `bankAccountID uuid` (nil quando ausente);
  `POST /v1/finance/approvals` aceita `bank_account_id` opcional para
  `installment_id` (recusado com `400 VALIDATION_ERROR` junto de
  `cash_session_id`, que não tem conta). Validação da conta em pedido novo:
  visibilidade no escopo (`404`), coerência com a empresa/título (contrato
  existente), conta ativa (`409 BANK_ACCOUNT_INACTIVE`) e título com empresa
  (`409 BANK_ACCOUNT_COMPANY_REQUIRED`) — mesmas guardas da escrita nova de
  baixa. Replay pela mesma `Idempotency-Key` compara também `bank_account_id`:
  mesmo corpo devolve o mesmo pedido sem revalidar status da conta; divergente
  → `409 IDEMPOTENCY_CONFLICT`.
- `approvalResponse` (lista, `GET /{id}`, criação, decisão e `details` do
  `409 APPROVAL_REQUIRED`) passa a incluir `bank_account_id` (UUID ou `null`)
  para `payment_release`; pedidos de caixa omitem ou devolvem `null`.
- O pedido automático criado por `POST /payments` acima do teto grava o
  `bank_account_id` recebido no corpo da baixa no mesmo ato (`RequestPaymentApproval`
  chamado com o campo); a resposta `409 APPROVAL_REQUIRED` já o devolve em
  `details.bank_account_id` e o `GET /approvals` após reload também.
- **Sem grant novo, sem RLS nova.** A migration entra na fatia Go B
  (aprovação/baixa) e exige os mesmos testes de instalação limpa e upgrade
  `0082→0083` como papel de migration, runtime como `amparius_app` sem
  `BYPASSRLS`.

## 4. Contrato HTTP — novas rotas

Detalhamento completo em
[docs/contracts/finance-bank-accounts-v1.md](../contracts/finance-bank-accounts-v1.md).

### 4.1 `POST /v1/finance/bank-accounts`

- **Permissão:** `finance:write` (rota) + verificação de empresa-alvo.
- **Cabeçalho obrigatório:** `Idempotency-Key` (1 a 200 runas; ausente, vazia
  ou longa demais → `400 VALIDATION_ERROR` antes de ler o corpo).
- **Corpo (JSON estrito, sem campos desconhecidos):**

```json
{
  "company_id": "<uuid>",
  "name": "Conta corrente matriz",
  "kind": "checking",
  "bank_code": "001",
  "branch": "1234",
  "account_number": "56789-0",
  "opening_balance_cents": 250000,
  "opening_balance_at": "2026-12-16"
}
```

| Campo | Regra |
| --- | --- |
| `company_id` | uuid não nulo, obrigatório; nunca ausente/ignorado. |
| `name` | string após trim, 1..120 runas, sem NUL. |
| `kind` | `checking` ou `savings` (`cash` recusado). |
| `bank_code` | opcional; texto 1..10, sem NUL; trim, vazio→`null`; preserva zeros à esquerda. |
| `branch` | opcional; texto 1..20, sem NUL; trim, vazio→`null`. |
| `account_number` | opcional; texto 1..30, sem NUL; trim, vazio→`null`; sem validação de dígito verificador. |
| `opening_balance_cents` | inteiro em centavos, `0 <= valor <= 999999999999999` (§3.3). |
| `opening_balance_at` | data civil `AAAA-MM-DD` válida, obrigatória; passada, hoje ou futura. |

- **Ordem de verificação (antes de qualquer escrita):**
  1. validar cabeçalho e corpo → `400 VALIDATION_ERROR`;
  2. escopo financeiro resolvido (middleware `ResolveFinanceScopeForTarget`);
     ausente → `503 FINANCE_SCOPE_UNAVAILABLE`;
  3. `requireFinanceVisibility(ctx, company_id)`: fora do escopo restrito →
     `404 FINANCE_REFERENCE_NOT_FOUND`;
  4. `CompanyBelongsToTenant`: inexistente/outro tenant → o mesmo `404`;
  5. `finance:write` efetivo (`RecordScopeAll`) na empresa-alvo
     (`ListEffectivePermissions`): ausente → `403 FINANCE_SCOPE_DENIED`;
  6. `company_id` diferente da empresa ativa → `409 FINANCE_COMPANY_MISMATCH`
     com `details.company_id` = empresa do corpo; nada gravado;
  7. transação com `lockFinanceKey(..., "bank-account-create", key)`: chave
     existente no tenant e mesmo corpo → `200 OK` com a conta, sem gravar nem
     auditar de novo; corpo divergente → `409 IDEMPOTENCY_CONFLICT`; chave
     nova → checagem de duplicidade (§3.2) → `INSERT` (`status='active'`,
     `version=1`, `idempotency_key`, `company_id` da sessão) + auditoria na
     mesma transação → `201 Created`.
- **Resposta (`201`/`200`):** `id`, `company_id`, `name`, `kind`, `bank_code`,
  `branch`, `account_number`, `status`, `opening_balance_cents`,
  `opening_balance_at`, `version`, `idempotency_key`.
- **Auditoria (payload explícito, compatível com `ValidateDetail`):**
  `action='finance.bank_account.created'`,
  `resource_type='finance.bank_account'`, `resource_id` = id da conta,
  `outcome='success'`, ator = `principal.UserID`, `company_id =
  principal.CompanyID` (contexto; `normalizeEntry` inalterado), `detail`:

```json
{
  "tenant_id": "<uuid>",
  "bank_account_id": "<uuid>",
  "company_id": "<uuid>",
  "kind": "checking",
  "status": "active",
  "opening_balance_cents": 250000,
  "opening_balance_at": "2026-12-16",
  "bank_identifier_complete": true
}
```

  **Não há `name`, `bank_code`, `branch`, `account_number`, `before`/`after`
  com texto livre nem qualquer chave proibida por `audit.ValidateDetail`**
  (`name` derruba o detalhe). A linha de auditoria é inserida na mesma
  transação da conta: falha forçada de auditoria faz rollback e não deixa
  conta; replay/409/400/404/403 não gravam linha. Retenção
  `financeAuditRetention` (5 anos).
- **Observabilidade:** contador
  `amparius_finance_bank_account_mutations_total{action="created"}` só na
  criação efetiva; log estruturado apenas com IDs e resultado, nunca nome,
  banco/agência/número ou saldo.
- **Erro de limite:** a criação valida o teto do corpo (`> MAX` → `400
  VALIDATION_ERROR`); o `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` é reservado às
  respostas de leitura (lista/projeção) com dado legado ou agregado acima do
  limite seguro (§3.3/§6.3).

### 4.2 `GET /v1/finance/bank-accounts`

- **Permissão:** `finance:read` (rota) + permissão efetiva na empresa-alvo.
- **Query:** `company_id` obrigatório (UUID; ausente/inválido → `400
  VALIDATION_ERROR`); `status` opcional (`active`/`inactive`; outro valor ou
  vazio? ausente devolve ambos; valor desconhecido → `400`); `limit` padrão 50
  (1..100); `offset` padrão 0 (`>= 0`), parser de `categoryPage`; inválidos →
  `400`.
- **Resolução de escopo/permissão (mesma ordem da criação):**
  1. `requireFinanceVisibility(ctx, company_id)` → fora do escopo restrito:
     `404 FINANCE_REFERENCE_NOT_FOUND`;
  2. `CompanyBelongsToTenant` → inexistente/outro tenant: o mesmo `404`;
  3. `finance:read` efetivo (`RecordScopeAll`) na empresa-alvo → ausente:
     `403 FINANCE_SCOPE_DENIED`;
  4. antes de devolver a página, checar em `numeric` se existe conta da
     empresa-alvo (`tenant_id`, `company_id`, qualquer status/kind/data) com
     `opening_balance * 100 > 999999999999999` → **`409
     FINANCE_AMOUNT_LIMIT_EXCEEDED`**, sem `items` nem `next_offset`
     (fail-closed; §3.3);
  5. leitura somente leitura (`WithTenantReadTx`) com `WHERE tenant_id=$1 AND
     company_id=$2` (+ status), sob a RLS de tenant existente.
- **Ordenação estável:** `name, id`. Paginação `limit`/`offset`; `next_offset`
  inteiro ou `null`. Empresa visível sem contas → `200` com `items: []` e
  `next_offset: null`. Conta legada com `company_id NULL` não aparece em
  nenhuma listagem por empresa. Saldo legado acima do limite nunca é devolvido
  truncado/arredondado; a resposta é o `409` do passo 4.
- **Resposta por item:** `id`, `company_id`, `name`, `kind`, `bank_code`,
  `branch`, `account_number`, `status`, `opening_balance_cents`,
  `opening_balance_at`, `version`. Contas legadas `kind='cash'` são devolvidas
  com `kind: "cash"` e a UI as rotula "Caixa (legado)"; `opening_balance_at:
  null` é exibido como "Sem data — fora da projeção". Sem `company_name`.

### 4.3 Middleware, rotas e Caddy

- `production_http.go`: `GET /v1/finance/bank-accounts`
  (`auth.PermissionFinanceRead`) e `POST /v1/finance/bank-accounts`
  (`auth.PermissionFinanceWrite`). `GET /v1/finance/cash-flow` permanece com
  `auth.PermissionFinanceRead`.
- `cmd/api/main.go` (`withFinanceScope`): incluir **as duas rotas novas e
  `GET /v1/finance/cash-flow`** em `ResolveFinanceScopeForTarget` — o alvo vem
  da query/corpo e a autorização do alvo é feita no repositório (para o
  cash-flow, §6.1).
- `deploy/staging/Caddyfile`:
  - `@finance_list` ganha `/v1/finance/bank-accounts` (GET);
  - `@finance_create` ganha `/v1/finance/bank-accounts` (POST, corpo máximo
    4 KB já aplicado);
  - nenhuma rota de detalhe/PATCH nesta fatia;
  - **provas exigidas:** GET/POST exatos chegam ao backend (resposta de erro
    de validação/autenticação da API, não 404 do Caddy); POST acima de 4 KB é
    rejeitado pela borda (413/400 do Caddy, sem backend); `PUT/DELETE/PATCH
    /v1/finance/bank-accounts` e paths malformados (ex.: UUID solto,
    `/bank-accounts/x`, caixa divergente) não casam as allowlists e ficam na
    borda; testes de Caddy anexados no padrão das rotas anteriores.

### 4.4 Atomicidade e validador de auditoria

- O payload de auditoria do §4.1 contém somente chaves permitidas
  (`tenant_id`, `bank_account_id`, `company_id`, `kind`, `status`,
  `opening_balance_cents`, `opening_balance_at`, `bank_identifier_complete`);
  strings de UUID têm letras, a data tem 8 dígitos, `kind`/`status` são
  códigos controlados — passa em `ValidateDetail`. Um teste unitário chama
  `audit.ValidateDetail` com o JSON canônico e garante que ele é aceito; outro
  garante que variantes com `name` ou número de conta seriam rejeitadas e não
  são usadas.
- Teste de integração força erro na escrita de `audit.log` dentro da
  transação (ex.: gatilho temporário de teste que rejeita o `INSERT` com
  `action='finance.bank_account.created'`, removido no cleanup) e confirma
  que o `POST` falha e **nenhuma linha** fica em `finance.bank_account`.

## 5. Baixa com conta bancária (endpoint existente e client web)

### 5.1 Contrato do backend (`POST /v1/finance/payments`)

O campo `bank_account_id` já existe e continua opcional. A fatia muda o
comportamento **apenas para escrita nova** (guardas de conta/empresa e replay
AP antes do teto), persiste a escolha no pedido de aprovação (§3.4) e corrige o
client web.

### 5.2 Client web: propagar `bank_account_id` e preservar a escolha através da aprovação/reload

- **Bug atual confirmado:** `web/staging/client-api.js` (`settleInstallment`,
  ~linha 475) desestrutura `{ installment_id, amount_cents, method, reference,
  cash_session_id, paid_at, approval_id }` — `bank_account_id` é descartado
  antes do `POST`. Corrigir para ler `bank_account_id` e incluí-lo no corpo
  JSON quando presente (string UUID; validação de formato/limite no
  `client-api` no padrão dos outros campos opcionais; `undefined` quando não
  selecionado), preservando a serialização de `amount_cents` via `wireCents`.
- `SettlementDialog.jsx`: para métodos eletrônicos (`pix`, `bank_transfer`,
  `card`, `boleto`; não `cash`), select "Conta bancária" com as contas
  **ativas e de tipo `checking`/`savings`** da empresa do título, carregadas
  via `GET /v1/finance/bank-accounts?company_id=<empresa do título>&status=active`
  (a UI filtra `kind='cash'` legado). A prop com a empresa do título vem de
  `TitleDetail.jsx` (`GET /titles/{id}` já devolve `company_id`). Sem
  `approval.bank_account_id` (baixa sem aprovação), a opção inicial é "Sem
  conta" (campo ausente), como hoje.
- **Persistência da escolha na aprovação (decisão do Líder, v3):** o pedido
  de aprovação carrega `bank_account_id` quando disponível (§3.4):
  - `POST /payments` acima do teto passa o `bank_account_id` do corpo para
    `RequestPaymentApproval`; a resposta `409 APPROVAL_REQUIRED` devolve
    `details.bank_account_id` e o `GET /v1/finance/approvals?kind=payment_release&subject_id=<parcela>`
    (usado por `TitleDetail` após reload) também devolve o campo;
  - na abertura/retomada com `approval.bank_account_id` presente, o diálogo
    pré-seleciona essa conta **somente se** ela aparecer na lista de contas
    ativas carregada. Se a conta persistida não estiver mais disponível
    (inativa, removida, fora do escopo ou lista indisponível/erro), o UI:
    (i) mostra aviso explícito "A conta escolhida na solicitação não está mais
    disponível; selecione novamente"; (ii) inicia o select em um estado vazio
    inválido ("Selecione uma conta") — **nunca** em "Sem conta" nem omitindo o
    campo; (iii) mantém o botão de confirmar desabilitado até o solicitante
    escolher explicitamente uma conta ativa ou a opção explícita "Baixar sem
    conta" (ação deliberada, não default). Se a lista de contas falhar
    (`403`/`404`/`503`/rede), o mesmo bloqueio explícito se aplica quando
    havia `approval.bank_account_id` (sem conta listada, só "Baixar sem
    conta" explícito libera); sem conta persistida, a falha oculta o select
    com aviso discreto e a baixa sem conta continua possível;
  - o `bank_account_id` confirmado (ou a ausência dele após confirmação
    explícita) entra em **todos** os caminhos que montam o corpo: envio novo,
    `retryBody` (resultado incerto reenvia o mesmo corpo com a mesma escolha
    confirmada), `approval.body` quando o `APPROVAL_REQUIRED` é levantado no
    próprio diálogo e a retomada pelo solicitante. O `fingerprint` já é
    `JSON.stringify(request)`, então trocar a conta gera novo fingerprint/
    nova chave; mesmos corpo+chave preservam o vínculo no replay;
  - `TitleDetail`/`SettlementDialog` não guardam a escolha só em
    `sessionStorage`: a fonte de verdade após reload é o pedido no servidor
    (`bank_account_id` persistido em `finance.approval`, migration `0083`).
- Falha ao listar contas (`403`/`404`/`503`/rede): ver regra acima (sem
  `approval.bank_account_id`, select oculto com aviso discreto e baixa sem
  conta possível). Erros do POST: `409 BANK_ACCOUNT_INACTIVE` → "Conta
  bancária inativa; escolha uma conta ativa ou baixe sem conta"; `409
  BANK_ACCOUNT_COMPANY_REQUIRED` → "Título sem empresa vinculada não aceita
  conta bancária"; `403 FINANCE_SCOPE_DENIED` → conta de outra empresa/não
  permitida; `404 FINANCE_REFERENCE_NOT_FOUND` → conta não encontrada/fora do
  escopo (recarregar lista). Todos distintos das mensagens atuais.
- Testes web: `settleInstallment` envia `bank_account_id` exato ao
  `client-api` (teste unitário do `client-api` com `fetch` capturado); ID
  chega no POST, persiste no pagamento, sobrevive a `retryBody` (mesma chave e
  mesmo corpo) e à retomada de aprovação; **teste requisição → reload →
  aprovar → retomar**: pedido acima do teto com conta A → 409
  `APPROVAL_REQUIRED` com `bank_account_id=A` → recarregar (`GET /approvals`
  devolve A) → aprovar com outro usuário → solicitante retoma com A
  pré-selecionada e o POST final persiste A; variante com A desativada antes
  da retomada: UI não descarta A silenciosamente, exige seleção explícita e
  só envia depois da escolha (conta ativa B ou "Baixar sem conta" explícito);
  troca de conta gera novo fingerprint.

### 5.3 Regras novas de validação no backend (escrita nova × replay)

Decisão do Líder: **conta inativa só é aceita em replay idempotente válido;
escrita nova com conta inativa é rejeitada.** E título legado sem empresa não
vincula conta.

Na transação de `SettleInstallment` e `SettlePayableInstallment` (inclui a
retomada com `approval_id`):

1. **Replay** (já existe `payment` para a `Idempotency-Key` no tenant):
   - continua aplicando `requirePaymentReferencesScope` como hoje (visibilidade
     `404`; coerência `403` quando o título tem empresa);
   - **não** exige conta ativa nem empresa para título/legado antigo: replay de
     pagamento cujo `bank_account_id` foi depois desativado continua `201`
     com o mesmo pagamento;
   - comparação do corpo inclui `bank_account_id` (já inclui); divergência →
     `409 IDEMPOTENCY_CONFLICT`.
2. **Escrita nova** (chave nova):
   - `requirePaymentReferencesScope` como hoje (`404` invisível/inexistente;
     `403 FINANCE_SCOPE_DENIED` para conta de empresa diferente da do título e
     para conta legada sem empresa quando o título tem empresa — contrato
     existente de `cash_scope.go`);
   - **guarda nova de conta:** com `bank_account_id` informado, lê
     `status`/`company_id` da conta na mesma transação; se `status <> 'active'`
     → **`409 BANK_ACCOUNT_INACTIVE`**; se `titleCompany == nil` (título legado
     sem empresa) → **`409 BANK_ACCOUNT_COMPANY_REQUIRED`**. Sem pagamento,
     settlement ou auditoria;
   - conta legada sem empresa (`company_id NULL`) com título sem empresa também
     cai em `409 BANK_ACCOUNT_COMPANY_REQUIRED`; com título de empresa cai na
     `403 FINANCE_SCOPE_DENIED` existente;
   - `cash_session_id` e demais regras (caixa aberto, saldo, aprovação) não
     mudam. Sem `bank_account_id` nada disso se aplica (título legado continua
     baixando sem conta como hoje).
- O código novo `BANK_ACCOUNT_INACTIVE`/`BANK_ACCOUNT_COMPANY_REQUIRED` é
  mapeado no handler de `POST /payments` (`writeFinanceProductionServiceError`)
  e documentado na tabela de erros; a checagem de conta nova fica junto às
  validações de referência, antes de checar saldo/inserir; o
  `APPROVAL_REQUIRED` mantém a precedência sobre saldo. Para retomada com
  `approval_id`, a checagem de conta nova roda antes de consumir/gravar o
  pagamento; replay não é afetado. Na pré-validação de AP
  (`SettlePayableInstallment`, antes de criar o pedido de aprovação quando
  `approval_id` é omitido), a guarda só vale quando **não existe pagamento
  para a chave** (consulta por `Idempotency-Key`): conta inativa em escrita
  nova é `409 BANK_ACCOUNT_INACTIVE` já na primeira tentativa, sem criar
  pedido de aprovação; se a chave já tem pagamento, a pré-validação não a
  rejeita e o replay segue válido. Conta que venha a ser desativada entre o
  pedido e a retomada é pega pela guarda nova na retomada (`approval_id`
  informado e chave ainda sem pagamento).
- **Pedido de aprovação com conta:** `RequestPaymentApproval` recebe o
  `bankAccountID` opcional (do corpo da baixa ou de `POST /approvals`;
  §3.4); em pedido novo valida conta visível/no escopo (`404`), coerência de
  empresa (`403`), ativa (`409 BANK_ACCOUNT_INACTIVE`) e empresa no título
  (`409 BANK_ACCOUNT_COMPANY_REQUIRED`); replay da mesma chave compara
  `bank_account_id` (divergente → `409 IDEMPOTENCY_CONFLICT`) e não revalida
  status da conta. A escolha persistida é preferência para a retomada; o
  corpo da baixa na retomada continua sendo a fonte da verdade e pode trazer
  outra conta (ou nenhuma, após seleção explícita), sujeita às guardas de
  escrita nova.

### 5.4 AP: ordem obrigatória — pagamento, pedido de aprovação, depois guardas de pedido novo (decisões v3/v4)

Problemas atuais confirmados em `SettlePayableInstallment`
(`approval_repository.go:1016-1061`): com `approval_id` ausente, a rota
consulta o teto e pode chamar `RequestPaymentApproval`/responder
`409 APPROVAL_REQUIRED` antes de olhar pagamento existente; e a guarda de
conta ativa da v3, se aplicada a qualquer "sem pagamento", rejeitaria o
**replay de uma aprovação pendente** cuja conta foi desativada depois. A
ordem obrigatória, **dentro da única transação do §5.5**, é:

1. validar cabeçalho/corpo/chave (`400`) e resolver escopo/visibilidade/
   coerência básica da parcela (`404`/`403` como hoje);
2. **pagamento existente pela `Idempotency-Key`** (`paymentByKey`):
   - se existe: revalidar referências com `requirePaymentReferencesScope`
     (replay admite conta inativa/legada; visibilidade `404`, coerência
     `403`), comparar o corpo completo (`installment_id`, `amount_cents`,
     `approval_id` — inclusive nil, `cash_session_id`, `bank_account_id`,
     `method`, `reference`, `paid_at` explícito):
     - idêntico → devolver o pagamento/settlement original (`201`) **sem**
       consultar teto, **sem** criar aprovação, **sem** `APPROVAL_REQUIRED`,
       mesmo com teto reduzido ou conta desativada depois;
     - divergente → `409 IDEMPOTENCY_CONFLICT`, sem gravar nem consultar
       teto;
3. **pedido de aprovação existente pela mesma `Idempotency-Key`**
   (`approvalByKey`, somente `kind='payment_release'`):
   - se existe: comparar o pedido com a requisição atual (`subject_type=
     'installment'`, `installment_id`, `amount_cents`, `company_id`,
     `bank_account_id` normalizado/nulo):
     - idêntico → devolver **`409 APPROVAL_REQUIRED`** com o **`approval_id`
       original** (mesmo `details`/`bank_account_id`, status atual do
       pedido), **sem** nova linha em `finance.approval`/`audit.log`/`payment`,
       **sem** revalidar conta ativa e **sem** consultar o teto atual — vale
       para pedido pendente, aprovado ou rejeitado; para efetivar a baixa
       aprovada é preciso retomar enviando `approval_id`;
     - divergente (inclusive conta diferente) → `409 IDEMPOTENCY_CONFLICT`,
       sem gravar;
4. **somente quando não há pagamento nem pedido para a chave** (pedido
   novo): aplicar `requirePaymentReferencesScope` e as guardas de escrita
   nova — conta ativa (`409 BANK_ACCOUNT_INACTIVE`), título com empresa
   (`409 BANK_ACCOUNT_COMPANY_REQUIRED`), conta legada sem empresa (`403`
   existente quando o título tem empresa) — e então, na mesma transação,
   decidir o teto vigente (`resolvePaymentThresholdCents`) para a data do
   pagamento:
   - acima/sem teto → inserir o pedido (`requestPaymentApprovalTx`, com
     `bank_account_id`) + auditoria na mesma transação; no commit,
     `409 APPROVAL_REQUIRED` com o novo `approval_id`;
   - abaixo/igual → gravar pagamento + settlement + auditoria na mesma
     transação (`settleInstallmentTx`); `201`;
5. **caminho com `approval_id` informado:** dentro da mesma transação, após o
   lock canônico, resolver primeiro pagamento existente (replay compara corpo
   e devolve o original; divergente → `409 IDEMPOTENCY_CONFLICT`); se não há
   pagamento, carregar/validar o pedido (existência/requester/aprovação ainda
   não consumida/`approval_id` consistente), aplicar as guardas de escrita
   nova **para a conta escolhida na retomada** (deve estar ativa; se o
   solicitante escolheu explicitamente prosseguir sem conta, `bank_account_id`
   ausente não ativa as guardas; título sem empresa + conta → `409
   BANK_ACCOUNT_COMPANY_REQUIRED`) e gravar pagamento/settlement na mesma
   transação. A conta persistida no pedido não é aplicada automaticamente: a
   retomada usa a conta ativa substituta escolhida ou a escolha explícita
   "Baixar sem conta" (§5.2/§5.3).

**Critério de aceite (§10, AC-34):** pedir aprovação AP com conta ativa →
desativar a conta → reenviar mesmo corpo e mesma chave → `409
APPROVAL_REQUIRED` com o `approval_id` original e nenhuma linha nova; chave
nova com a mesma conta inativa → `409 BANK_ACCOUNT_INACTIVE`; mesmo corpo
divergente na chave existente → `409 IDEMPOTENCY_CONFLICT`; retomar pagamento
aprovado ainda exige conta ativa substituta ou escolha explícita de
prosseguir sem conta (conta inativa no corpo → `409 BANK_ACCOUNT_INACTIVE`;
sem conta escolhida explicitamente → pagamento grava sem `bank_account_id`).

### 5.5 Fronteira transacional única e lock canônico (decisão do Analista/Líder, v4)

Problema atual: `SettlePayableInstallment` abre transações separadas para
pré-validação (`approval_repository.go:1008`), teto (`1045`), criação de
aprovação (`RequestPaymentApproval`, linha 331, lock `"payment-approval"`) e
baixa (`SettleInstallment`, linha 454, lock `"settlement"`). O lookup de
pagamento proposto na v3 usava só o lock de settlement, permitindo
intercalação com a criação de aprovação e decisão de teto tomada fora da
transação de escrita.

**Desenho v4 — uma única fronteira:**

- `SettlePayableInstallment` (para `approval_id == nil` e `!= nil`) abre **uma
  única** `r.database.WithTenantTx(ctx, func(ctx, tx) { ... })` e, logo após
  validar `tenantID`/chave/parcela, adquire **um único advisory lock
  canônico** por tenant+chave: `lockFinanceKey(ctx, tx, tenantID,
  financePaymentReleaseLock, key)` com a constante
  `financePaymentReleaseLock = "payment-release"` (substitui o uso de
  `"settlement"` em `SettleInstallment`/`SettlePayableInstallment` e de
  `"payment-approval"` na criação de aprovação `installment_id`; aprovações de
  caixa continuam com seus locks próprios). `POST /v1/finance/approvals` para
  `installment_id` adquire o **mesmo** lock canônico, de modo que
  `POST /payments` e `POST /approvals` com a mesma chave serializam entre si.
- **Helpers transaction-aware** (extraídos sem mudança de comportamento para
  chamadores atuais):
  - `settleInstallmentTx(ctx, tx, tenantID, key, params...) (Payment,
    Settlement, error)` — todo o corpo transacional de `SettleInstallment`
    (lookup `paymentByKey`, replay/compare, guardas de escrita nova,
    `INSERT payment/settlement`, auditoria, atualização de parcela/título),
    sem abrir transação e sem adquirir o lock. `SettleInstallment` público
    abre `WithTenantTx`, adquire o lock canônico e chama
    `settleInstallmentTx`; `SettlePayableInstallment` chama o mesmo helper na
    própria transação **nunca** chamando o método público de dentro de outra
    transação.
  - `requestPaymentApprovalTx(ctx, tx, tenantID, key, params...)` — validação
    de escopo/coerência da parcela/empresa/conta, lookup `approvalByKey`,
    replay/compare (incluindo `bank_account_id`), guardas de pedido novo,
    `INSERT finance.approval` e auditoria, sem abrir transação e sem adquirir
    lock. `RequestPaymentApproval` público abre `WithTenantTx`, adquire o
    lock canônico e chama `requestPaymentApprovalTx`; `SettlePayableInstallment`
    chama o helper na própria transação **nunca** chamando o método público
    de dentro de outra transação.
  - `resolvePaymentThresholdCents` já recebe `tx` e passa a ser chamado na
    mesma transação (elimina a `WithTenantTx` separada de 1045).
  - `paymentByKey`, `approvalByKey`, `requireInstallmentScope`,
    `installmentCompanyID`, `requirePaymentReferencesScope` e
    `audit.AppendTx` já são transaction-aware e rodam no mesmo `tx`.
- **Ordem dentro da transação única** (`approval_id == nil`): lock canônico →
  validação de parcela/escopo → lookup pagamento → lookup aprovação → (se
  nenhum) guardas de pedido novo → decisão de teto com `tx` → inserir
  aprovação (`requestPaymentApprovalTx` sem abrir nova tx/lock) **ou** chamar
  `settleInstallmentTx` → commit. O retorno `409 APPROVAL_REQUIRED` é montado
  após o commit da aprovação; falha de qualquer passo (inclusive auditoria)
  faz rollback de tudo. Não há `WithTenantTx` aninhado nem duas transações
  para a mesma requisição.
- **Ordem com `approval_id`:** mesma transação e lock canônico → lookup
  pagamento/replay → carregar/validar pedido (requester, estado
  aprovado/não consumido) → guardas de escrita nova para a conta escolhida →
  `settleInstallmentTx` (usa o mesmo `tx`; o helper transaction-aware não
  adquire lock, o wrapper público é quem adquire o lock canônico uma única
  vez) → commit.
- **Concorrência:** com o lock canônico, retries simultâneos da mesma chave
  serializam no banco; o segundo, após adquirir o lock, vê o pagamento
  commitado (devolve-o no replay) ou o pedido de aprovação commitado
  (devolve o mesmo `approval_id` em `409 APPROVAL_REQUIRED`) mesmo que o teto
  tenha mudado entre as tentativas — a decisão de teto só é consultada quando
  não existe pagamento nem pedido. Corpos divergentes na mesma chave →
  `409 IDEMPOTENCY_CONFLICT`; nunca coexistem pagamento e pedido novos para a
  mesma chave. A criação de aprovação e a baixa nunca ficam em transações
  separadas da decisão de teto.

**Critério de aceite (§10, AC-35):** retries concorrentes com a mesma chave
(mesmo corpo) e mudança de teto entre tentativas produzem um único desfecho
(um `payment` único ou um `approval` único, nunca ambos; uma única linha de
auditoria correspondente); existindo pagamento, o retry devolve-o sem criar
nova aprovação; falha forçada de auditoria em qualquer ramo faz rollback
completo; testes de integração cobrem `POST /payments` e `POST /approvals`
concorrentes com a mesma chave.

> Nota de nomenclatura: `SettleInstallment` continua aceitando o parâmetro
> opcional `approvalID` para o caminho AR/legado; o lock canônico é único
> para todo o fluxo de pagamento/aprovação de `installment_id`, e o lock de
> decisão (`approval-decision`) dos pedidos de caixa permanece inalterado.

## 6. Projeção de caixa — acesso, saldo manual e limites

### 6.1 Acesso à projeção (mesma fronteira da listagem)

`GET /v1/finance/cash-flow?company_id=<uuid>[&horizon_days=N]` já existe (ADR
0058 §7, FIN-03D #161), é somente leitura e calculado sob demanda. **Antes de
ler/retornar qualquer dado da projeção** (inclusive IDs de contas/lançamentos,
saldos e datas), resolver a empresa-alvo **antes do `ProjectCashFlow`**:

1. escopo financeiro resolvido (`ResolveFinanceScopeForTarget`); ausente →
   `503 FINANCE_SCOPE_UNAVAILABLE`;
2. `requireFinanceVisibility(ctx, company_id)` → empresa fora do escopo
   restrito: `404 FINANCE_REFERENCE_NOT_FOUND` (opaco);
3. `CompanyBelongsToTenant` → empresa desconhecida no tenant ou de outro
   tenant: o mesmo `404 FINANCE_REFERENCE_NOT_FOUND`;
4. `finance:read` efetivo na empresa-alvo (`ListEffectivePermissions`,
   `RecordScopeAll`) → empresa existente no escopo sem permissão efetiva:
   `403 FINANCE_SCOPE_DENIED`;
5. somente então abre a transação de leitura e calcula a projeção.

Essa resolução vai no repositório (reaproveita o contrato de acesso já
injetado para a listagem de centro de custo) e cobre também o caso de a
projeção não ter contas (os lançamentos de título/ciclo também são dados da
empresa). `GET /v1/finance/cash-flow` entra em `ResolveFinanceScopeForTarget`.
O usuário global ativo em A com `finance:read` só em A (sem efetivo em B)
recebe `403 FINANCE_SCOPE_DENIED` sem corpo com dados de B; empresa
desconhecida/externa/fora do escopo recebe `404` opaco.

### 6.2 Regras de composição (saldo manual)

- **Saldo inicial do horizonte** = saldo das sessões de caixa abertas da
  empresa + soma de `opening_balance` das **contas bancárias da empresa**
  com `status='active'` **e `kind IN ('checking','savings')`** cuja
  `opening_balance_at` seja **anterior ou igual** à data inicial do horizonte
  (`start_date`, dia civil em `America/Sao_Paulo`, inalterado). O saldo é o
  informado manualmente; não há extrato nem movimento bancário automático.
- **Data futura:** conta ativa aparece na listagem; fica **fora** da soma
  enquanto `opening_balance_at > start_date`; como a projeção é recalculada a
  cada consulta, entra automaticamente quando `start_date` alcançar a data.
- **Sem data (`opening_balance_at IS NULL`, legado):** fora da soma (entra com
  0), como na ADR 0058 L8/§7.
- **Conta inativa (`status='inactive'`):** não soma e não gera aviso.
- **Legado `kind='cash'` (decisão do Líder):** **não soma** na projeção
  automática, mesmo ativo e com data elegível; continua listável e marcado
  como legado. Não entra em `bank_opening_balance_excluded` (que só trata
  data) — a reconciliação do legado é follow-up (§11).
- Contas com `company_id NULL` (legado sem CNPJ) nunca entram na projeção por
  CNPJ. `bank_balance_available` permanece `true`; `opening_balance_cents`
  continua sendo o total incluído (caixa aberto + contas elegíveis); nada é
  persistido (AC-20 da ADR 0058).

### 6.3 Mudança aditiva no contrato de `GET /v1/finance/cash-flow`

Adicionar apenas `bank_opening_balance_excluded` (lista ordenada por
`bank_account_id`), com as contas ativas de `kind` `checking`/`savings` da
empresa que têm `opening_balance_cents > 0` e ficaram fora da soma por data:

```json
"bank_opening_balance_excluded": [
  {
    "bank_account_id": "<uuid>",
    "reason": "future_date",
    "opening_balance_cents": 150000,
    "opening_balance_at": "2027-01-15"
  },
  {
    "bank_account_id": "<uuid>",
    "reason": "missing_date",
    "opening_balance_cents": 50000,
    "opening_balance_at": null
  }
]
```

- `reason`: `future_date` ou `missing_date`. Contas com saldo zero, inativas,
  `kind='cash'`, de outra empresa ou com `company_id NULL` não aparecem.
- **Limite monetário e legado (§3.3):** antes de montar a resposta, a
  projeção verifica em `numeric` se qualquer conta da empresa-alvo
  (`tenant_id`, `company_id`) tem `opening_balance * 100 > 999999999999999`
  (ativa/inativa, com/sem data, `kind='cash'` ou não) → `409
  FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial. Depois, toda a projeção
  (cada `amount_cents`, saldo inicial, saldo diário de cada dia, saldo final)
  deve estar em `[-MAX_FINANCE_AMOUNT_CENTS, +MAX_FINANCE_AMOUNT_CENTS]`;
  estouro em qualquer ponto → o mesmo `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`,
  sem corpo parcial, antes de escrever a resposta `200`. O corpo de erro não
  contém IDs/saldos/datas da empresa.
- Campo aditivo: nenhum campo existente removido/renomeado. A tela de Fluxo
  projetado (F4, fatia futura) consome o aviso; nesta #274 o backend entrega e
  testa.

### 6.4 Testes obrigatórios da projeção

Integração real com Postgres, papel `amparius_app` sem `BYPASSRLS`:

1. conta ativa `checking`/`savings` com data `<` ou `= start_date` soma em
   `opening_balance_cents` e não aparece em `bank_opening_balance_excluded`;
2. conta ativa com data futura não soma, aparece com `reason='future_date'` e
   valor informado; com horizonte cuja data inicial alcança a data, passa a
   somar e sai da lista;
3. conta ativa legada sem data não soma, aparece com `reason='missing_date'` e
   `opening_balance_at: null`;
4. conta `inactive` com saldo não soma nem aparece;
5. conta ativa `kind='cash'` legada com saldo/data elegível **não soma** e não
   aparece na lista (segue listável com rótulo legado);
6. conta de outra empresa/tenant ou `company_id NULL` não influencia;
7. acesso: global ativo em A com `finance:read` efetivo só em A pedindo B →
   `403 FINANCE_SCOPE_DENIED` e resposta sem IDs/saldos/datas de B; empresa
   desconhecida/outro tenant/fora do escopo restrito → `404` opaco mesmo
   formato; sem `finance:read` efetivo em B → `403`; com permissão em B →
   `200`; faltando escopo → `503`;
8. aritmética: fronteiras 0, 1, `MAX`, saldo diário negativo em `-MAX`,
   `MAX + MAX`/estouro em saldo inicial, lançamento ou diário → **`409
   FINANCE_AMOUNT_LIMIT_EXCEEDED`** sem wraparound e sem JSON parcial;
9. **legado acima do limite seguro:** conta legada com
   `opening_balance > Number.MAX_SAFE_INTEGER` (em centavos) e data ausente →
   projeção `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial (nem
   `bank_opening_balance_excluded`, nem saldos/diários); mesma conta com data
   futura → o mesmo `409`; a listagem da mesma empresa também responde `409
   FINANCE_AMOUNT_LIMIT_EXCEEDED` sem `items`; o preflight read-only lista a
   conta. Com saldo dentro de `MAX` e data futura/ausente, os testes 2/3
   continuam valendo;
10. `bank_balance_available` continua `true`; repetir a consulta devolve o
    mesmo resultado e nenhuma tabela de projeção é gravada. O navegador
    recebe valor exato (BigInt) dentro do limite ou o `409` documentado,
    nunca valor parcial/arredondado.

## 7. UI (client web) e ajuda contextual

### 7.1 Aba "Contas bancárias"

- Nova aba `bank-accounts` em `FINANCEIRO_TABS` (`tabs.js`), label
  `finance.tabs.contas_bancarias` = "Contas bancárias", `status: "ready"`,
  ao final das abas prontas (depois de Categorias); loader em
  `panel-loaders.js` (`bank-accounts: () => import("./BankAccountsPanel.jsx")`).
- `BankAccountsPanel.jsx`:
  - seletor de empresa (`FilterSelect`/`company-labels.js`, padrão de
    `ParcelasPanel`) com empresas do escopo financeiro do usuário, ativa por
    padrão; listagem sempre por `company_id` selecionado (nunca fan-out);
  - tabela: **Nome**, **Tipo**, **Banco / Agência / Conta**, **Saldo
    inicial**, **Data do saldo**, **Status**; `kind='cash'` exibe "Caixa
    (legado)"; sem data exibe "Sem data — fora da projeção"; saldo em BRL a
    partir de `opening_balance_cents` (BigInt preservado pelo `readCentsJSON`);
    paginação "Carregar mais"/`next_offset`;
  - estados: carregando, vazio ("Nenhuma conta cadastrada para esta empresa."),
    401 (expira sessão), 403 sem `finance:read` ("Você não tem permissão para
    consultar contas bancárias."), 403 `FINANCE_SCOPE_DENIED` (empresa sem
    permissão efetiva), 404 (empresa fora do escopo), 409
    `FINANCE_AMOUNT_LIMIT_EXCEEDED` ("Há conta com saldo acima do limite
    suportado; peça o saneamento do dado legado." — sem lista parcial), 503
    (`FINANCE_SCOPE_UNAVAILABLE`), erro com "Tentar novamente"; offline avisa
    que o cadastro/consulta exige conexão (sem simular sucesso);
  - "Nova conta bancária" só com `finance:write`; se a empresa selecionada
    for diferente da ativa, botão bloqueado com "Para cadastrar, troque a
    empresa ativa no seletor de empresa" (defesa também no `409
    FINANCE_COMPANY_MISMATCH`); só-leitura vê lista e explicação da permissão.
- `BankAccountDialog.jsx` (novo): Nome, Tipo (`Conta corrente`/`Poupança`),
  Código do banco (opcional), Agência (opcional), Número da conta (opcional),
  Saldo inicial (reais→centavos sem float, até `MAX_FINANCE_AMOUNT_CENTS`),
  Data do saldo (`type="date"`, obrigatória; texto explica saldo manual, sem
  extrato/OFX, e efeito de data futura). Envia `Idempotency-Key` gerada uma
  vez por tentativa e preservada em resultado incerto; `company_id` = empresa
  ativa. Erros mapeados:
  `400 VALIDATION_ERROR` (campos/limite/identificador),
  `403 PERMISSION_DENIED`/`FINANCE_SCOPE_DENIED`,
  `404 FINANCE_REFERENCE_NOT_FOUND`,
  `409 FINANCE_COMPANY_MISMATCH` (trocar empresa ativa),
  `409 BANK_ACCOUNT_DUPLICATE` ("Já existe uma conta com este banco,
  agência e número nesta empresa."),
  `409 IDEMPOTENCY_CONFLICT` (fechar/reabrir e revisar),
  `503`/rede (incerteza e reenvio com a mesma chave). Sucesso fecha e
  recarrega a lista.
- Novas mensagens em `finance.bankAccounts.*` em
  `web/staging/app/src/locales/finance.pt-BR.json`; `finance.es-419.json` sem
  paridade (débito congelado).

### 7.2 Ajuda contextual e guia

- `screens.js`: `{"screenId":"erp.finance.bank-accounts","helpId":"erp-financeiro-contas-bancarias","kind":"screen"}`;
  `help-panel.js`: rota `bank-accounts` → `erp.finance.bank-accounts`;
  diálogo usa `HelpButton screen="erp.finance.bank-accounts"` (ou entrada
  `kind: "modal"` registrada em `help-coverage.json`).
- Novo guia `docs/userguide/erp-financeiro-contas-bancarias.md` com: saldo
  inicial manual (não é extrato/OFX/CNAB), cadastro por CNPJ, data
  passada/hoje/futura/sem data, efeito e avisos na projeção, `kind='cash'`
  legado fora da projeção, duplicidade (banco+agência+número por CNPJ), empresa
  ativa × filtrada, permissões `finance:read`/`finance:write`, seleção da
  conta na baixa (e recusa de inativa em baixa nova), conta persistida na
  aprovação AP/retomada após reload (seleção explícita se indisponível), erro
  `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` para legado acima do limite, erros e
  offline.
  Atualizar `erp-financeiro.md`, `erp-financeiro-parcelas.md` (conta na
  baixa), `docs/userguide/README.md`, `index-version.txt`, e
  `help-coverage.json` para `published`; rodar `npm run help:check` (HELP_OK).

## 8. Resumo de migration e ADR

| Mudança | Migration? | ADR? |
| --- | --- | --- |
| `bank_account.idempotency_key` + índice único parcial por tenant + índice único parcial do identificador para linhas novas (expressões `NULLIF(btrim(...),'')`) + `CHECK (idempotency_key IS NULL OR company_id IS NOT NULL)` | **Sim** (`0082`) | **Sim — adendo datado à ADR 0058** (modelo de dados, §1.1/§7/§8: cadastro/listagem por CNPJ, idempotência, unicidade do identificador completo com trim/vazio→null, escrita só na empresa ativa, leitura cross-company via permissão efetiva, `finance:read` efetivo na projeção, conta inativa só em replay, `kind='cash'` fora da projeção, limite monetário e `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` para legado/overflow, persistência da conta na aprovação e replay AP antes do teto). Sem RLS nova, sem `SECURITY DEFINER`, sem mudar `audit.normalizeEntry`. |
| `finance.approval.bank_account_id uuid` nullable + FK composta `(tenant_id, bank_account_id)`; respostas de aprovação e `APPROVAL_REQUIRED` incluem o campo | **Sim** (`0083`) | Adendo 0058 §3/§8 e adendo no contrato `finance-approvals-v1.md` |
| Rotas `POST/GET /v1/finance/bank-accounts`, `cash-flow` em `ResolveFinanceScopeForTarget` | Não (código Go) | Coberto pelo adendo 0058 |
| Checagem de permissão efetiva e 404/403 na projeção; `bank_opening_balance_excluded`; aritmética verificada; 409 para legado/overflow | Não (coluna já existe) | Adendo 0058 §7 |
| `BANK_ACCOUNT_INACTIVE`, `BANK_ACCOUNT_COMPANY_REQUIRED` na baixa (escrita nova; replay preservado) | Não (código Go + client web) | Adendo 0058 §8 e nota em `finance-titles-payments-v1.md` |
| AP replay idempotente antes do teto (pagamento existente devolve o original) | Não (código Go) | Adendo 0058 §3/§8 e nota em `finance-titles-payments-v1.md` |
| `bank_account_id` no `client-api.js` + seletor no `SettlementDialog` + persistência/retomada explícita | Não no frontend | Nota nos contratos existentes |
| Duplicidade no repositório sob lock com trim/nulo idênticos + índice parcial | Índice na `0082` | Adendo 0058 |
| Caddy: GET/POST em `bank-accounts` | Não (config) | Não |
| Preflight `scripts/finance/bank_account_legacy_preflight.sql` (inclui saldos > `MAX` legados) | Não (read-only) | Não |

**Adendo à ADR 0058 — título exato decidido pelo Analista/Líder (v4):**
**"Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP"**,
referenciando os §§1, 3, 7, 8 e 10 da ADR 0058. O adendo datado #274 em
`finance-approvals-v1.md` é suficiente (sem ADR próprio). Conteúdo proposto:

"Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP (§§1, 3, 7, 8 e
10 da ADR 0058). `finance.bank_account` ganha `idempotency_key` (única por
tenant), índice único parcial do identificador completo `(bank_code, branch,
account_number)` com a mesma semântica `trim`/vazio→null na busca de legado,
no lock e no índice (zeros à esquerda preservados), e `CHECK` condicional de
empresa em linhas com chave; o legado sem CNPJ permanece. `finance.approval`
ganha `bank_account_id` nullable (FK composta por tenant, append-only
preservado) para persistir a escolha da conta na aprovação AP. A conta é
criada somente na empresa ativa; leitura por outra empresa exige
`finance:read` efetivo na empresa-alvo (também na projeção `GET /cash-flow`,
que passa a devolver 404/403 antes de ler). O saldo inicial é manual, não
negativo, limitado a `MAX_FINANCE_AMOUNT_CENTS = 999999999999999` centavos;
qualquer resposta (lista, projeção ou `bank_opening_balance_excluded`) que
contenha/considere saldo legado acima do limite seguro ou agregado acima dele
falha com `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial. A projeção
soma apenas contas ativas `checking`/`savings` com `opening_balance_at <=
start_date`, ignorando `kind='cash'` legado. `POST /v1/finance/payments`
mantém `bank_account_id` opcional; resolve, em uma única transação e um único
lock canônico por tenant+chave, o replay idempotente (pagamento existente,
depois pedido de aprovação existente) antes do teto e das guardas de pedido
novo; rejeita escrita nova com conta inativa (`409 BANK_ACCOUNT_INACTIVE`) e
título sem empresa (`409 BANK_ACCOUNT_COMPANY_REQUIRED`), preservando replay
de pagamento e de aprovação pendente; a retomada usa a conta persistida no
pedido e exige seleção explícita se indisponível."

## 9. Plano de fatias verticais

Execução sequencial (decisão 10/12 nº 9). **Estado de liberação (v4):** o
Analista liberou parcialmente Go A, Go B (projeção + migration `0083`) e as
telas de contas bancárias; a **integração de aprovação/baixa AP segue
segurada** até o parecer final desta v4. Nenhuma fatia é despachada por este
Arquiteto; após o retorno da v4, o Líder despacha Go A, e as demais conforme o
parecer.

### 9.1 Executor Go (Codex) — fatia A: schema + API de contas bancárias

Arquivos-alvo:
- `migrations/0082_finance_bank_account_creation.sql`;
- `internal/modules/finance/bank_account.go` (novo: tipos, validação,
  `ListBankAccounts`, `CreateBankAccount`, idempotência com lock, duplicidade
  com lock + índice e trim/nulo idênticos, auditoria com payload do §4.1,
  reutilização do contrato de acesso já injetado — `EffectivePermissionLister`
  + `CompanyBelongsToTenant`; checagem de legado > `MAX` na listagem → `409
  FINANCE_AMOUNT_LIMIT_EXCEEDED`);
- `internal/modules/finance/bank_account_http.go` (novo: handlers `POST`/`GET`,
  validação estrita, mapeamento de erros `400/403/404/409/503`);
- `internal/modules/finance/production_http.go` (interface + rotas novas);
- `cmd/api/main.go` (duas rotas novas + `GET /v1/finance/cash-flow` em
  `ResolveFinanceScopeForTarget`);
- `scripts/finance/bank_account_legacy_preflight.sql` (relatório read-only:
  contas sem CNPJ, contas `kind='cash'` com saldo, sem data/data futura,
  duplicidades de identificador legado, contas inativas com saldo e **saldos
  legados acima de `MAX_FINANCE_AMOUNT_CENTS`** — inclusive com data ausente/
  futura, inativas ou `kind='cash'`, comparando em `numeric` sem converter
  para int64/float);
- testes: `bank_account_http_test.go` (unidade/validação/limite de centavos/
  payload canônico aceito por `audit.ValidateDetail`) e
  `bank_account_integration_test.go` (Postgres real como `amparius_app` sem
  `BYPASSRLS`; multi-CNPJ e tenant externo; permissões efetivas; replay
  concorrente same-key/different-body, cross-company no mesmo tenant e
  cross-tenant; duplicidade concorrente; auditoria e rollback forçado de
  auditoria; instalação limpa e upgrade `0081→0082` como papel de migration).

Critérios de aceite: §10 (AC-01 a AC-14, AC-29, AC-32, AC-33 e AC-36).

### 9.2 Executor Go (Codex) — fatia B: projeção, baixa e aprovação com conta

Arquivos-alvo:
- `migrations/0083_finance_approval_bank_account.sql`;
- `internal/modules/finance/cash_flow.go`: resolução de acesso antes de ler
  (requireFinanceVisibility → CompanyBelongsToTenant → permissão efetiva →
  `WithTenantReadTx`), filtro de contas `status='active' AND kind IN
  ('checking','savings')`, checagem de legado > `MAX` em `numeric` antes de
  montar a resposta, coleta de `BankOpeningBalanceExcluded`; aritmética
  verificada e erro `ErrFinanceAmountLimitExceeded`;
- `internal/modules/finance/production_http.go`: `cashFlowResponse` adiciona
  `bank_opening_balance_excluded`; mapear `ErrFinanceAmountLimitExceeded` →
  `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`; mapear novos erros de baixa;
- `internal/modules/finance/cash_scope.go`, `settlement_repository.go`,
  `approval_repository.go`, `approval_http.go`: guardas de escrita nova (conta
  ativa e empresa do título presentes quando há `bank_account_id`),
  preservando replay; **AP resolve, na ordem, pagamento existente → pedido de
  aprovação existente → guardas de pedido novo → teto/escrita** (§5.4);
  **uma única transação `WithTenantTx` e um único lock canônico por
  tenant+chave** (`payment-release`) para `SettlePayableInstallment`,
  `SettleInstallment` e criação de aprovação de `installment_id`, com helpers
  transaction-aware `settleInstallmentTx`/`requestPaymentApprovalTx` e sem
  `WithTenantTx` aninhado (§5.5); `RequestPaymentApproval`/`approvalResponse`
  persistem e expõem `bank_account_id` (§3.4/§5.2);
- testes em `cash_flow_http_test.go`/integração (os 10 casos do §6.4, incluindo
  legado acima de `Number.MAX_SAFE_INTEGER` com data ausente e futura → `409`)
  e de baixa/aprovação (conta ativa nova, inativa nova → 409, inativa em replay
  → 201, título legado sem empresa com conta → 409, replay AP idêntico antes
  do teto devolve o original, divergente → `409 IDEMPOTENCY_CONFLICT`,
  replay de pedido de aprovação pendente com conta desativada devolve o mesmo
  `approval_id` sem linha nova, retomada exige conta ativa substituta ou
  escolha explícita sem conta, concorrência com mesma chave e mudança de teto
  produz um único desfecho, falha de auditoria faz rollback, persistência da
  conta no pedido e no `409 APPROVAL_REQUIRED`/`GET /approvals`, rejeição via
  API de conta cross-tenant `404` e same-tenant/empresa errada `403`,
  instalação limpa e upgrade `0081→0082` e `0082→0083`, FK composta rejeita
  insert direto cross-tenant).

Critérios de aceite: §10 (AC-15 a AC-22, AC-29 a AC-31, AC-33 a AC-36).

### 9.3 Especialista CI/CD e Deploy — Caddy

`deploy/staging/Caddyfile`: `@finance_list` e `@finance_create` ganham
`/v1/finance/bank-accounts`. Critérios no §4.3 e AC-23: GET/POST exatos,
limite 4 KB do POST, métodos errados e paths malformados bloqueados na borda,
testes anexados.

### 9.4 Frontend Web Amparius — fatia C

Arquivos-alvo:
- `web/staging/client-api.js`: `settleInstallment` lê e envia
  `bank_account_id`; `wireCents` rejeita número não seguro/limite e métodos
  `listBankAccounts`/`createBankAccount` com validação de
  `opening_balance_cents` e BigInt;
- `web/staging/app/src/modules/financeiro/tabs.js`,
  `panel-loaders.js`, `BankAccountsPanel.jsx`, `BankAccountDialog.jsx`;
- `SettlementDialog.jsx` e `TitleDetail.jsx`: select de conta para métodos
  eletrônicos, `bank_account_id` no corpo/retry/aprovação/retomada, uso de
  `approval.bank_account_id` persistido (pré-seleção se disponível; **seção
  explícita obrigatória** se a conta persistida não estiver na lista de ativas
  ou a lista falhar — nunca descarta silenciosamente), erros
  `BANK_ACCOUNT_INACTIVE`, `BANK_ACCOUNT_COMPANY_REQUIRED`,
  `FINANCE_SCOPE_DENIED`, `FINANCE_REFERENCE_NOT_FOUND`;
- `web/staging/app/src/locales/finance.pt-BR.json` (`finance.bankAccounts.*`),
  `screens.js`, `help-panel.js`, `docs/design/help-coverage.json`, guia
  `docs/userguide/erp-financeiro-contas-bancarias.md`, `README.md`,
  `index-version.txt`;
- testes web + `web/staging/client-api.test.mjs` (inclui `bank_account_id` no
  body serializado), `check-ui-imports`, teto de bundle, `npm run help:check`.

Critérios de aceite: §10 (AC-24 a AC-28, AC-31 parte UI, AC-33 e AC-34 parte
UI de retomada).

### 9.5 Documentação/Userguide

Guia novo e atualizações do §7.2, manifesto de ajuda e índice; HELP_OK.

## 10. Critérios de aceite consolidados (testáveis)

**Contas bancárias — criação e listagem (fatia A)**

- **AC-01** — `POST /v1/finance/bank-accounts` com `finance:write`, corpo
  válido e `company_id` = empresa ativa: `201` com todos os campos do §4.1;
  linha em `finance.bank_account` com `tenant_id` do principal, `company_id`
  da empresa ativa, `status='active'`, `version=1`, `opening_balance` exato em
  centavos, `opening_balance_at` exata, `idempotency_key`; **exatamente uma**
  linha em `audit.log` com `action='finance.bank_account.created'`,
  `resource_type='finance.bank_account'`, `company_id` da empresa, ator do
  principal e `detail` exatamente no formato do §4.1 (sem `name`/dados
  bancários; aceito por `audit.ValidateDetail`); nenhuma linha extra.
- **AC-02** — Idempotência: `Idempotency-Key` ausente/vazia/>200 → `400
  VALIDATION_ERROR` antes de ler o corpo; mesma chave + mesmo corpo → `200`
  com o mesmo `id`, sem nova linha na tabela nem na auditoria; mesma chave +
  corpo divergente (qualquer campo, inclusive `company_id`) → `409
  IDEMPOTENCY_CONFLICT`, sem gravação. Concorrência: mesma chave/corpo em duas
  goroutines → um `201`, o outro `200` com o mesmo `id`, uma única linha;
  mesma chave/corpos divergentes → um `201`, o outro `409
  IDEMPOTENCY_CONFLICT`, uma única conta. Cross-company no mesmo tenant: a
  chave é única por tenant (mesma chave em outra empresa do tenant conflita
  se o corpo divergir). Cross-tenant: a mesma chave em outro tenant cria conta
  independente (sem colisão).
- **AC-03** — `company_id` fora do escopo financeiro restrito → `404
  FINANCE_REFERENCE_NOT_FOUND` opaco; inexistente no tenant ou de outro
  tenant, mesmo com escopo global → o mesmo `404`; nada gravado nem auditado.
- **AC-04** — Empresa existente no escopo financeiro sem `finance:write`
  efetivo (`RecordScopeAll`) na empresa-alvo → `403 FINANCE_SCOPE_DENIED`;
  nada gravado.
- **AC-05** — Usuário global ativo em A enviando `company_id` = B (existente,
  no escopo, com `finance:write` efetivo em B) → `409
  FINANCE_COMPANY_MISMATCH` com `details.company_id = B`; nenhuma conta em B,
  nenhuma linha de auditoria; `audit.normalizeEntry` intacto.
- **AC-06** — Validação de corpo: campo desconhecido, `company_id`
  ausente/nulo, `name` vazio/após trim/>120 runas/NUL, `kind` fora de
  `checking`/`savings` (incluindo `cash`), `bank_code`/`branch`/
  `account_number` fora dos limites ou com NUL, `opening_balance_cents`
  negativo/não inteiro/>`999999999999999` → `400 VALIDATION_ERROR`;
  `opening_balance_cents` em `0`, `1` e `999999999999999` faz round-trip
  exato (JSON number e BigInt no client); `opening_balance_at` ausente/
  inválida → `400`; data futura aceita.
- **AC-07** — Duplicidade: criar conta com `(bank_code, branch,
  account_number)` completos e depois outra na mesma empresa com a mesma tupla
  (chave nova) → `409 BANK_ACCOUNT_DUPLICATE`, sem linha/auditoria; mesma
  agência+número com `bank_code` diferente → permitido; tupla incompleta
  (falta banco, agência ou número, ou vazio após trim) não é bloqueada; conta
  legada sem chave com a mesma tupla, inclusive com espaços nas pontas/valores
  vazios tratados como nulo, também bloqueia nova conta (semântica de
  trim/vazio→null idêntica em lock, busca e índice); zeros à esquerda
  preservados (`"001"` distinto de `"1"`, armazenado/retornado/comparado como
  texto); duas criações concorrentes com chaves diferentes e mesma tupla
  criam **exatamente uma conta e exatamente uma linha de auditoria** (uma
  `201`, outra `409 BANK_ACCOUNT_DUPLICATE` sem auditoria); replay da mesma
  chave devolve `200` sem conflitar consigo mesmo; upgrade com duplicidade
  legada não falha a migration (índice parcial só cobre linhas com chave).
- **AC-08** — Auditoria atômica: forçar falha na inserção de `audit.log`
  durante o `POST` (ex.: gatilho temporário no teste) → request falha e
  nenhuma linha fica em `finance.bank_account`; o mesmo teste com sucesso
  confirma exatamente uma linha de auditoria; replay não adiciona linha.
- **AC-09** — `GET /v1/finance/bank-accounts`: `company_id` ausente/inválido →
  `400`; `status`/`limit`/`offset` inválidos → `400`; fora do escopo,
  inexistente no tenant ou de outro tenant → `404 FINANCE_REFERENCE_NOT_FOUND`
  (mesmo corpo/formato); existente no escopo sem `finance:read` efetivo →
  `403 FINANCE_SCOPE_DENIED`; visível sem contas → `200` com `items: []` e
  `next_offset: null`.
- **AC-10** — `GET` retorna apenas contas da empresa pedida e do tenant do
  principal, ordenadas por `name, id`, com filtro `status`, valores em
  centavos/datas corretos e paginação `next_offset` estável; conta
  `company_id NULL` legada não aparece em nenhuma listagem por empresa;
  tenant externo não vê nada; RLS de tenant existente
  (`bank_account_tenant_isolation`), sem policy nova.
- **AC-11** — Leitura cross-company: usuário global ativo em A com
  `finance:read` efetivo em B lista contas ativas e inativas históricas de B
  (`200`); sem `finance:read` efetivo em B → `403 FINANCE_SCOPE_DENIED`;
  conta `kind='cash'` legada aparece listada; conta sem data aparece com
  `opening_balance_at: null`.
- **AC-12** — Instalação limpa e upgrade `0081→0082`: migration aplicada com
  o papel de migration; runtime dos testes com `amparius_app` sem `BYPASSRLS`;
  colunas/índices/CHECK presentes; `amparius_app` consegue `INSERT` com
  `idempotency_key` e não tem `UPDATE` na tabela; rollback `Down` em banco
  descartável.
- **AC-13** — Preflight read-only lista os grupos do §9.1 sem alterar dados
  (contas sem CNPJ, `kind='cash'` ativas, sem data/futura, duplicidades
  legadas, inativas com saldo e **saldos legados acima de
  `MAX_FINANCE_AMOUNT_CENTS`**, inclusive com data ausente/futura); usa
  `numeric` na comparação (sem int64/float); executável fora da aplicação pelo
  papel de leitura/remediação.
- **AC-14** — Observabilidade: métrica incrementada só em criação efetiva;
  log estruturado somente com IDs e resultado, sem nome, banco/agência/número
  ou saldo; nenhuma PII/segredo em resposta, log, auditoria ou teste.

**Projeção e baixa (fatia B)**

- **AC-15** — Projeção soma conta ativa `checking`/`savings` com data `<=
  start_date` (incluindo igualdade) e não a lista em
  `bank_opening_balance_excluded`; conta ativa com data futura não soma,
  aparece com `reason='future_date'` e valor/data, e passa a somar quando
  `start_date` alcança a data; conta ativa legada sem data não soma e aparece
  com `reason='missing_date'`/`opening_balance_at: null`.
- **AC-16** — Projeção não soma conta `inactive` nem conta ativa `kind='cash'`
  legada (e não as lista em `bank_opening_balance_excluded`); conta de outra
  empresa/tenant ou `company_id NULL` não influencia; `bank_balance_available`
  continua `true`; projeção somente leitura (repetição devolve o mesmo
  resultado; AC-20 da ADR 0058).
- **AC-17** — Acesso à projeção: usuário global ativo em A com `finance:read`
  efetivo só em A pedindo `cash-flow?company_id=B` → `403
  FINANCE_SCOPE_DENIED` sem IDs/saldos/datas/metadados de B no corpo; empresa
  desconhecida, de outro tenant ou fora do escopo restrito → `404
  FINANCE_REFERENCE_NOT_FOUND` opaco (mesmo formato); empresa existente no
  escopo sem `finance:read` efetivo → `403`; com permissão em B → `200`;
  escopo ausente → `503 FINANCE_SCOPE_UNAVAILABLE`.
- **AC-18** — Limite/overflow da projeção: cálculo com valores de fronteira
  (0, 1, `MAX`, saldo diário negativo em `-MAX`) devolve os inteiros exatos;
  qualquer total/intermediário acima de `MAX_FINANCE_AMOUNT_CENTS` (ex.:
  `MAX + MAX` em saldo inicial, `MAX` + entrada `MAX`, saldo diário
  estourando) → `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem wraparound e sem
  JSON parcial; `opening_balance_cents = MAX+1` no cadastro → `400
  VALIDATION_ERROR`.
- **AC-19** — `POST /v1/finance/payments` com conta ativa da empresa do
  título: `201`, `bank_account_id` persistido em `payment` e devolvido em
  `settlement`/pagamento; replay da mesma chave/corpo devolve o mesmo
  pagamento (`201`) sem duplicar; corpo divergente → `409
  IDEMPOTENCY_CONFLICT`; conta de B em título de A → `403
  FINANCE_SCOPE_DENIED`; conta de outro tenant/fora do escopo → `404
  FINANCE_REFERENCE_NOT_FOUND`.
- **AC-20** — Conta inativa na baixa (decisão do Líder): escrita nova com
  `bank_account_id` de conta `inactive` → `409 BANK_ACCOUNT_INACTIVE`, sem
  `payment`/`settlement`/auditoria (inclui retomada de aprovação com chave
  nova e a primeira tentativa AP acima do teto, que não chega a criar pedido
  de aprovação); replay idempotente válido de pagamento já gravado cuja conta
  foi depois desativada → `201` com o mesmo pagamento (e `409` se corpo
  divergente); mesma regra em AP (`SettlePayableInstallment`) e AR.
- **AC-21** — Título legado sem empresa: escrita nova com `bank_account_id`
  em título `company_id NULL` → `409 BANK_ACCOUNT_COMPANY_REQUIRED`, sem
  gravação; conta legada sem empresa em título com empresa continua `403
  FINANCE_SCOPE_DENIED` (contrato existente de `cash_scope.go`); título legado
  sem conta segue baixando como hoje (global; restrito continua negado pelo
  contrato existente). Replay de pagamento antigo de título legado com conta
  permanece válido.
- **AC-22** — Ordem de erros da baixa e cobertura de regressão: `404` de
  conta invisível antes de status/empresa; `403` de coerência antes dos
  códigos novos; `BANK_ACCOUNT_INACTIVE`/`BANK_ACCOUNT_COMPANY_REQUIRED`
  antes de saldo/inserção; testes existentes de `POST /payments` passam sem
  alteração de contrato.

**Borda, frontend e documentação (fatias C/D)**

- **AC-23** — Caddy: `GET` e `POST /v1/finance/bank-accounts` exatos chegam
  ao backend; `POST` acima de 4 KB rejeitado na borda; `PUT/DELETE/PATCH` e
  paths malformados bloqueados (não chegam ao backend); provas anexadas.
- **AC-24** — `web/staging/client-api.js`: `settleInstallment` envia
  `bank_account_id` exato no JSON quando presente (e omite quando ausente),
  mantendo `Idempotency-Key` e serialização de `amount_cents`; teste unitário
  do `client-api` comprova o corpo enviado.
- **AC-25** — `SettlementDialog`: métodos eletrônicos exibem select de
  contas ativas `checking`/`savings` da empresa do título; `cash` não exibe;
  sem aprovação, "Sem conta" mantém o comportamento atual; ID selecionado
  entra no corpo e sobrevive a `retryBody` (mesma chave/corpo) e à retomada de
  aprovação; fingerprint muda ao trocar de conta; erros
  `BANK_ACCOUNT_INACTIVE`, `BANK_ACCOUNT_COMPANY_REQUIRED`,
  `FINANCE_SCOPE_DENIED` e `FINANCE_REFERENCE_NOT_FOUND` têm mensagens
  próprias; falha ao listar contas não bloqueia a baixa sem conta quando não
  há conta persistida em aprovação (§5.2).
- **AC-26** — Nova aba "Contas bancárias": acessível com `finance:read`,
  filtro por empresa, ordenação/paginação, saldo em BRL, `kind='cash'`
  rotulado legado, item sem data marcado "Sem data — fora da projeção",
  estados carregando/vazio/401/403/403 escopo/404/**409
  `FINANCE_AMOUNT_LIMIT_EXCEEDED`** sem lista parcial/503/erro/offline e
  textos via i18n pt-BR.
- **AC-27** — Cadastro na UI: botão só com `finance:write`, bloqueio com
  orientação quando a empresa selecionada difere da ativa, `409
  FINANCE_COMPANY_MISMATCH` com a mesma orientação e diálogo aberto; usuário
  só-leitura recebe explicação; diálogo valida campos e limite
  (`999999999999999`), envia centavos sem float, preserva `Idempotency-Key`
  em incerteza, mapeia `409 BANK_ACCOUNT_DUPLICATE`/`IDEMPOTENCY_CONFLICT`/
  validação/403/404/503 com mensagens distintas, sem falso sucesso offline;
  sucesso recarrega a lista.
- **AC-28** — `screens.js`, `help-panel.js`, `help-coverage.json` e guia
  `erp-financeiro-contas-bancarias.md` publicados; HELP_OK verde; guias
  existentes (módulo financeiro, Parcelas) atualizados com o vínculo de conta
  e o índice incrementado; `docs/data/DER.md` mostra `COMPANY |o--o{ BANK_ACCOUNT`
  e a entidade com `company_id FK nullable`/`opening_balance`/
  `opening_balance_at`/`idempotency_key`.

**Correções v3 (3 P2 + decisões)**

- **AC-29** — Saldo legado acima do limite seguro: inserir via papel de
  migration/legado (sem `idempotency_key`) conta da empresa com
  `opening_balance` acima de `Number.MAX_SAFE_INTEGER` em centavos, com data
  ausente e depois com data futura; `GET /v1/finance/cash-flow` da empresa →
  `409 FINANCE_AMOUNT_LIMIT_EXCEEDED`, sem corpo parcial (nenhum
  `bank_opening_balance_excluded`, `entries`, `daily_balance` ou saldo);
  `GET /v1/finance/bank-accounts` da mesma empresa → o mesmo `409`, sem
  `items`/`next_offset`; o preflight lista a conta; nenhum valor é
  arredondado/truncado; dentro do limite, o valor volta exato (BigInt) e os
  testes de data futura/ausente passam.
- **AC-30** — AP replay antes do teto: título AP com parcela; baixar com
  conta A (`201`, `payment_id` P); desativar conta A; reduzir o teto vigente
  para abaixo do valor; repetir exatamente a mesma requisição (mesmo corpo,
  mesma `Idempotency-Key`) → `201` com o mesmo `payment_id` P, sem novo pedido
  de aprovação, sem `APPROVAL_REQUIRED` e sem auditoria extra; repetir com
  corpo divergente (valor, método, referência, conta, caixa ou `paid_at`
  explícito diferente) → `409 IDEMPOTENCY_CONFLICT`, sem pagamento novo. O
  mesmo retry idêntico funciona quando o pagamento tinha `approval_id` e a
  conta foi desativada depois.
- **AC-31** — Conta na aprovação e após reload: `0083` cria
  `finance.approval.bank_account_id` nullable com FK composta, sem `UPDATE` e
  preservando append-only; `POST /payments` acima do teto persiste o
  `bank_account_id` recebido (quando há), o `409 APPROVAL_REQUIRED` devolve
  `details.bank_account_id`, e `GET /approvals` (lista/filtro) + `GET
  /{id}` + decisão devolvem o campo; `POST /approvals` aceita
  `bank_account_id` opcional só para `installment_id`, valida escopo/
  coerência/ativa/empresa no pedido novo e compara no replay (divergente →
  `409 IDEMPOTENCY_CONFLICT`); pedidos antigos/caixa ficam com `null`; fluxo
  requisição → reload → aprovar → retomar devolve a conta persistida,
  pré-seleciona a conta e o POST final a persiste no pagamento; se a conta
  persistida não estiver disponível na retomada, a UI mostra aviso, não
  omite o campo silenciosamente e exige seleção explícita (conta ativa nova
  ou "Baixar sem conta" explícito) antes de habilitar o envio; o retry final
  preserva a escolha confirmada (mesma chave/corpo); falha ao listar contas
  com conta persistida também exige ação explícita, nunca descarte silencioso.
- **AC-32** — Concorrência de identificador completo: duas requisições
  simultâneas com chaves distintas e o mesmo `(bank_code, branch,
  account_number)` normalizado (trim/vazio→null; zeros à esquerda
  preservados) → exatamente uma conta (`201`) e exatamente uma linha em
  `audit.log`; a outra `409 BANK_ACCOUNT_DUPLICATE` sem linha/auditoria; a
  mesma prova com conta legada de espaços nas pontas (`" 001 "`, `" 1234 "`)
  e valores vazios (`"   "` → nulo) usando a mesma semântica em lock, busca e
  índice.
- **AC-33** — Código de limite: `FINANCE_AMOUNT_LIMIT_EXCEEDED` é `409` em
  todos os contratos, testes e mapeamentos (nenhuma ocorrência de `422`); os
  três `409` de conta bancária (`BANK_ACCOUNT_DUPLICATE`,
  `BANK_ACCOUNT_INACTIVE`, `BANK_ACCOUNT_COMPANY_REQUIRED`) permanecem
  inalterados; criação com `opening_balance_cents = MAX+1` continua `400
  VALIDATION_ERROR`; leitura com legado/overflow é `409` sem corpo parcial.

**Correções v4 (AP: ordem e fronteira transacional)**

- **AC-34** — Replay de aprovação pendente e ordem AP: título/parcela AP
  acima do teto; pedir aprovação com conta ativa A (mesmo corpo/chave) →
  `409 APPROVAL_REQUIRED` com `approval_id` X; **desativar a conta A**;
  reenviar exatamente o mesmo corpo e a mesma `Idempotency-Key` (sem
  `approval_id`) → `409 APPROVAL_REQUIRED` com o **mesmo `approval_id` X**,
  `details.bank_account_id=A`, sem nova linha em `finance.approval`,
  `finance.payment` ou `audit.log`, mesmo que o teto tenha mudado; reenviar
  com corpo divergente na mesma chave → `409 IDEMPOTENCY_CONFLICT` sem linha;
  com **chave nova** e a conta ainda inativa → `409 BANK_ACCOUNT_INACTIVE`
  (sem pedido/pagamento/auditoria); retomar o pedido X aprovado com
  `approval_id` e conta ativa substituta B → `201` com `bank_account_id=B`;
  retomar com conta A inativa ainda no corpo → `409 BANK_ACCOUNT_INACTIVE`;
  retomar escolhendo explicitamente "Baixar sem conta" (`bank_account_id`
  ausente) → `201` sem vínculo de conta (saldo/aprovação válidos); replay de
  pagamento existente continua devolvendo o pagamento original sem consultar
  teto/aprovação.
- **AC-35** — Fronteira transacional única e concorrência: `SettlePayableInstallment`
  (com/sem `approval_id`), `SettleInstallment` e criação de aprovação de
  `installment_id` usam um único `WithTenantTx` e o lock canônico
  `payment-release` por tenant+chave, com helpers transaction-aware
  (`settleInstallmentTx`, `requestPaymentApprovalTx`), sem `WithTenantTx`
  aninhado e sem chamar métodos públicos dentro da transação; falha forçada de
  auditoria em qualquer ramo (pagamento ou aprovação) faz rollback de tudo
  (nenhuma linha de pagamento/aprovação/auditoria). Retries concorrentes com a
  mesma chave e mesmo corpo, com mudança de teto entre tentativas (ex.:
  goroutines simultâneas enquanto o teto é alterado), produzem **um único
  desfecho** — um único `payment` (se abaixo do teto) ou um único `approval`
  (se acima), nunca ambos, com uma única linha de auditoria correspondente; o
  perdedor devolve o mesmo pagamento (`201`) ou o mesmo `approval_id`
  (`409 APPROVAL_REQUIRED`). Existindo pagamento, o retry devolve-o sem criar
  nova aprovação; corpos divergentes com a mesma chave → um vence, o outro
  `409 IDEMPOTENCY_CONFLICT`. `POST /payments` e `POST /approvals`
  concorrentes com a mesma chave serializam no mesmo lock.
- **AC-36** — ADR, FK e preflight/HML: adendo à ADR 0058 com o título exato
  "Adendo de 16/12/2026 — #274: contas bancárias e aprovação AP",
  referenciando §§1, 3, 7, 8 e 10; adendo #274 em `finance-approvals-v1.md`
  aprovado como suficiente; migration `0083` mantém `bank_account_id`
  nullable e append-only preservado; via API, `POST /payments` e
  `POST /approvals` com conta de outro tenant → `404
  FINANCE_REFERENCE_NOT_FOUND`; conta do mesmo tenant em empresa errada →
  `403 FINANCE_SCOPE_DENIED`; nada gravado/auditado; insert direto
  cross-tenant em `finance.approval` é rejeitado pela FK composta (`23503`);
  preflight read-only executado antes da HML; empresas com saldo legado
  acima do limite devolvem `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo
  parcial na lista/projeção; valores armazenados não são alterados sem
  autorização expressa.

## 11. Lacunas, decisões e pontos em aberto para o Analista

1. **PATCH/desativar/editar saldo/data (follow-up confirmado pelo Líder).**
   Fora desta fatia; exige grant de `UPDATE` por coluna, auditoria
   antes/depois (sem `name`), `expected_version`, regra de empresa e testes.
2. **Saldo inicial negativo.** `CHECK (opening_balance >= 0)` da `0057`
   mantido por decisão do Líder; conta negativa não é cadastrável. Mudança
   futura exige decisão de produto/modelo.
3. **Reconciliação do legado `kind='cash'` (follow-up).** Contas ativas
   `kind='cash'` não somam na projeção automática (decisão do Líder) e ficam
   listadas/marcadas como legado; o preflight as relaciona para decisão
   humana (confirmar se representam fundos fora de sessões de caixa abertas,
   migrar tipo ou desativar). Nada é apagado/corrigido automaticamente.
4. **Contas legadas sem CNPJ (`company_id NULL`).** Permanecem no tenant,
   fora da listagem por empresa e de toda projeção por CNPJ; preflight as
   relaciona; não há correção automática.
5. **Identificador incompleto.** Contas sem `bank_code`, `branch` ou
   `account_number` (algum ausente) não participam da checagem de
   duplicidade; decidir em fatia futura se o cadastro deve exigir os três
   campos ou aceitar identificador parcial com outra regra.
6. **Duplicidade x empresas diferentes.** A unicidade é por CNPJ
   (`tenant_id, company_id`); a mesma conta em duas empresas do tenant é
   permitida (é outro cadastro).
7. **Dívida de es-419** congelada (decisão de 10/12).
8. **Tela de Fluxo projetado (F4)** e aviso visual de
   `bank_opening_balance_excluded`/`409 FINANCE_AMOUNT_LIMIT_EXCEEDED` ficam
   para a fatia de UI do fluxo; o backend entrega e testa nesta #274.
9. **Saldos legados acima de `MAX_FINANCE_AMOUNT_CENTS` (decisão do
   Analista/Líder, v4).** Remediação manual aceita como follow-up de dados:
   rodar o preflight somente-leitura **antes da HML**; para empresas afetadas,
   verificar `409 FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo parcial e **não
   alterar valores armazenados sem autorização expressa**. Não são
   arredondados/truncados; bloqueiam lista/projeção da empresa com `409` até
   saneamento manual. Nenhuma remedição automática nesta fatia.
10. **Códigos novos do contrato financeiro:** fechados por decisão do
    Analista/Líder como `409`: `FINANCE_AMOUNT_LIMIT_EXCEEDED`,
    `BANK_ACCOUNT_DUPLICATE`, `BANK_ACCOUNT_INACTIVE` e
    `BANK_ACCOUNT_COMPANY_REQUIRED`; `422` não é usado.
11. **Aprovação AP — ADR e `bank_account_id` (decisão do Analista/Líder,
    v4):** o adendo à ADR 0058 tem o título exato "Adendo de 16/12/2026 —
    #274: contas bancárias e aprovação AP" (referenciando §§1, 3, 7, 8 e 10);
    o adendo datado #274 em `finance-approvals-v1.md` é suficiente, sem ADR
    próprio. `bank_account_id` é preferência persistida nullable em
    `finance.approval` (append-only preservado); na retomada o corpo da baixa
    continua sendo a fonte da verdade e passa pelas guardas de escrita nova,
    com seleção explícita se a conta persistida não estiver disponível.
12. **Nenhum ponto bloqueante em aberto nesta v4.** As decisões de contrato,
    ADR, migration e remediação de legado estão fechadas; resta o parecer
    final do Analista sobre a redação/implementação das fatias
    (especialmente a integração de aprovação/baixa AP, ainda segurada).

## 12. Verificação esperada (para as fatias de implementação)

- Testes Go locais: `go test ./internal/modules/finance/...` (unitários e
  integração com Postgres real, papel `amparius_app` sem `BYPASSRLS`;
  instalação limpa e upgrades `0081→0082` e `0082→0083` como papel de
  migration), saída colada no PR; cenários multi-CNPJ, tenant externo,
  concorrência (idempotência/identificador/replay AP/retries concorrentes com
  mudança de teto e lock canônico único), atomicidade de auditoria (inclusive
  rollback em cada ramo), saldo legado > `MAX` (data ausente/futura → 409),
  persistência da conta na aprovação/reload/retomada, replay de aprovação
  pendente com conta desativada, rejeição via API de FK cross-tenant/empresa
  errada e FK composta em insert direto.
- Build/testes do client web (`npm test`, `npm run build`, bundle/limites,
  `npm run help:check` → HELP_OK), saída anexada; incluir `client-api.test.mjs`
  com `bank_account_id` no corpo e teste de requisição → reload → aprovar →
  retomar (conta disponível, conta indisponível com seleção explícita e
  escolha explícita "Baixar sem conta").
- Antes da HML: rodar o preflight somente-leitura e registrar os legados
  encontrados (sem alterar dados); para empresas afetadas, provar `409
  FINANCE_AMOUNT_LIMIT_EXCEEDED` sem corpo parcial.
- Homologação hml: cadastrar contas em dois CNPJs/filiais, provar 404/403/409
  de escopo/empresa/duplicidade/inativa e 409 de saldo legado acima do limite,
  listar ativas/inativas/cash legado, projetar fluxo com data
  passada/futura/sem data (avisos) e negar B a leitor só de A, baixar parcela
  escolhendo conta e conferir vínculo no pagamento e no histórico (incluindo
  retry, aprovação AP com reload e retomada explícita, replay de aprovação
  pendente com conta desativada); manter dados de teste no ambiente (decisão
  10/12 nº 8).
- Nenhum commit nesta entrega de desenho.

## 13. Adendo v5 — homologação hml (f9f4a4f) e correção d05c4ec (17/12/2026)

Registro do que a homologação encontrou e do comportamento **implementado** em
`d05c4ec` (Frontend Web, aprovado pelo Analista). Este adendo prevalece sobre
trechos anteriores do §5.2 que descrevam "Sem conta" como estado inicial.

1. **Baixa com escolha explícita (achado ALTO).** O diálogo de baixa
   (`SettlementDialog.jsx`) não tem padrão silencioso: antes de confirmar, o
   usuário seleciona uma conta ativa (corrente/poupança) da empresa do título
   **ou** marca "Baixar sem conta". Sem escolha, o botão de confirmar fica
   desabilitado e a mensagem é "Selecione uma conta bancária ou escolha baixar
   sem conta.". Vale para baixa nova e retomada, e para dinheiro (sem seletor
   de conta: apenas "Baixar sem conta"). Retomada pré-seleciona a conta
   persistida só se ela estiver ativa na lista; se indisponível ou se a lista
   falhar, exige nova escolha explícita com o aviso "A conta escolhida na
   solicitação não está mais disponível; selecione novamente". Falha 5xx/rede
   reenvia o mesmo corpo e a mesma `Idempotency-Key`. O backend continua
   aceitando ausência de `bank_account_id` (contrato inalterado).
2. **Conta no detalhe do pedido de aprovação (achado MÉDIO).** O detalhe do
   pedido de baixa (`ApprovalQueue.jsx`) mostra "Conta bancária" com o nome da
   conta (carregada da empresa do pedido, incluindo inativas) ou "Conta
   indisponível" se não houver acesso/lista; nunca o UUID. Durante o
   carregamento exibe "Carregando…".
3. **Duplicidade sem remover pontuação (decisão do Líder, 17/12/2026).** A
   normalização continua sendo **somente** `trim` e vazio→nulo, comparação
   textual. Pontuação, espaços internos e zeros à esquerda são significativos:
   "27401-1" e "274011" são identificadores distintos e ambos são aceitos. Não
   há reescrita de dados existentes.
4. **Achados baixos.** (a) Orientação do botão desabilitado associada ao botão:
   corrigida em `d05c4ec`. (b) UUID no filtro Empresa para quem não tem
   `context:read`: já existia, tratado no cartão 0vjyQwd8. (c) `400` sem
   apontar o campo: follow-up P3.
5. **Follow-ups (Trello, lista Fila).** Avaliar dedupe sem pontuação com dados
   reais/análise de migração (P3); `400` de conta bancária indicar o campo
   com erro (P3).
