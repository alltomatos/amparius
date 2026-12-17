# Parecer independente — pK2PIlMh: fechamento de caixa aprovado (`486253c`)

**Cartão:** pK2PIlMh (ALTA) — "Fechamento de caixa aprovado não conclui a sessão; repetir cria novo pedido"
**Commit avaliado:** `486253c` (`feat(finance): conclui fechamento de caixa aprovado e evita pedido duplicado`), com pai `ec39be5` (teste de ajuda, fora do escopo)
**Evidência-base:** `docs/qa/hml-approvals-obsolete-8e4a65f-2026-12-12.md`, achado 1
**Data da revisão:** 17/12/2026 (comandos executados sobre a árvore em `486253c` antes de a `main` avançar; números de linha referem-se a `486253c`)
**Gate:** testes locais + parecer do Analista (CI do GitHub não é gate)

> **Nota de coexistência:** o caminho `docs/qa/pk2pilmh-486253c-parecer.md` já contém um parecer
> commitado em 12/12 (`d643949`) por outro revisor. Não sobrescrevi esse documento; este arquivo é a
> minha revisão independente da mesma fatia.

---

## Veredito

**REPROVADO para publicar em hml** (o merge fica a critério do Líder; os defeitos são localizados e
corrigíveis sem migração).

O núcleo do backend está correto no que foi pedido: o 409 de tolerância mantém a sessão aberta com
`requires_approval=true`/`approval_id`; repetir com o mesmo snapshot reusa o pedido (sem duplicar);
o close com `approval_id` revalida decisão, empresa e snapshot; o `GET /v1/finance/approvals/{id}`
aplica o mesmo escopo da fila (restrito vazio não vê nada). Todos os gates locais passam.

Dois defeitos **Altos** impedem fechar o cartão como está:

1. **A rota nova não está na allowlist da borda de staging** (`deploy/staging/Caddyfile`): o edge
   responde `404` a `GET /v1/finance/approvals/<uuid>` e, na tela, o Caixa entra no estado
   "Pedido indisponível" que bloqueia movimento e fechamento. Publicar `486253c` em hml quebra o
   fluxo que a fatia veio consertar.
2. **O reuso escolhe o pedido mais recente ignorando decisão e vínculo** (`findCashCloseApprovalForSnapshot`):
   em sessão que já tenha pedidos duplicados do mesmo snapshot — exatamente o estado deixado pelo
   bug em hml — um pedido **rejeitado** mais novo é escolhido no lugar do já **aprovado** e a sessão é
   vinculada a ele. A sessão citada na evidência do cartão continua sem conseguir concluir pela tela.

Há ainda um defeito **Médio** de tela (estado não é atualizado após 409/`APPROVAL_NOT_GRANTED`, com
beco sem saída no modo "concluir") e um **Médio** de arquitetura (chamada ao Identity dentro da
transação no novo caminho do 409, contra a regra do AGENTS.md §4 decidida em 14/12).

---

## Achados

### Alto 1 — Rota nova fora da allowlist da borda de staging (`404` em hml)

- **Arquivos (em `486253c`):** `deploy/staging/Caddyfile:146-164` (`@finance_list` casa só o caminho
  exato `/v1/finance/approvals`; `@finance_detail` só `titles/...` e `cash-batches/...`);
  `deploy/staging/Caddyfile:192-196` (`@finance_action` só `/decision`);
  `deploy/staging/Caddyfile:301-302` (`handle { respond 404 }`).
- **O que falta:** nenhuma regra encaminha `GET /v1/finance/approvals/<uuid>` ao `127.0.0.1:18082`; a
  rota cai no `respond 404`. O teste `web/control-plane/tests/caddy-finance-allowlist.test.mjs`
  (em `486253c`) nem menciona `approvals`, então o gate local não detecta.
- **Cenário reproduzível:** deploy de `486253c` em hml → abrir sessão aberta com pedido de fechamento
  aprovado → a tela chama `api.getApproval(id)` → o edge devolve 404 → `CashSessionDetail` marca
  `approvalUnknown` (`CashSessionDetail.jsx:97`) → mostra "Pedido indisponível" (`:202-212`, `:234-241`),
  desabilita "Registrar movimento" (`:262`) e **esconde** o botão de fechar/concluir (`:268`). O
  operador não conclui o aprovado nem pede outro. `GET /v1/finance/approvals/<uuid>` com token via
  `https://hml.amparius.com` responde 404 do Caddy, não da API (verificação estática do Caddyfile;
  não houve sonda em hml nesta revisão).
- **Impacto:** bloqueia a publicação da API+web em staging e cria um estado de bloqueio pior que o
  original (movimento e fechamento indisponíveis). **Correção:** abrir `approvals/<uuid>` em
  `@finance_detail` (ou regra equivalente) e cobrir o caso no teste de allowlist.

### Alto 2 — `findCashCloseApprovalForSnapshot` reusa o pedido mais recente, inclusive rejeitado, ignorando o aprovado e o vínculo atual

- **Arquivos (em `486253c`):** `internal/modules/finance/cash_session.go:632-660` (consulta com
  `ORDER BY a.requested_at DESC, a.id DESC LIMIT 1` sem olhar decisão nem `cash_session.approval_id`);
  `cash_session.go:424-430` (reuso) e `:441-446` (`UPDATE finance.cash_session SET ... approval_id=$3`,
  sobrescrevendo o vínculo atual); `CashSessionDetail.jsx:84-95` (a tela lê só `session.approvalId`).
- **Cenário reproduzível (dados reais de hml citados na própria evidência do cartão):**
  `docs/qa/hml-approvals-obsolete-8e4a65f-2026-12-12.md:153-155` registra a sessão
  `01a26a65-0821-7cbb-aaee-ed808241e90b` com o pedido `01a26a79…` **aprovado** e, na repetição com a
  mesma diferença, `01a26a7d…` e `01a26a80…` **rejeitados** (nota "Limpeza do teste DDJDZPdO"); a
  sessão segue aberta. Os três têm o mesmo snapshot (mesmo esperado/contado/diferença).
  1. Novo fechamento com a mesma contagem → 409 → `find...` casa os três e escolhe `01a26a80…`
     (mais recente, rejeitado) → `approval_id` da sessão aponta para o rejeitado.
  2. A tela mostra "Pedido rejeitado" e libera "Fechar caixa"; repetir com a mesma contagem devolve o
     mesmo rejeitado (não cria novo pedido); mudar a contagem cria pedido de um snapshot que não é o
     conferido. O pedido **aprovado** `01a26a79…` fica inalcançável pelo Caixa (a fila só o exibe; não
     há ação "concluir com este pedido").
  3. O `close` com `approval_id=01a26a79…` funciona por API, mas a UI não conhece esse id e o próximo
     〜fechamento relinka a sessão ao rejeitado.
- **Impacto:** para dados novos o ciclo de duplicação está fechado; para o estado que motivou o cartão
  (sessões com pedidos duplicados já existentes em hml) a fatia não recupera a sessão e descarta um
  pedido já deferido. **Correção mínima:** priorizar no `find...` o pedido atualmente vinculado à
  sessão (se o snapshot confere), depois um `approved`, depois `pending`, e só então o rejeitado mais
  recente; e prever limpeza/realocação dos duplicados de hml. **Cobertura:** o teste de integração novo
  só exercita um pedido (sem cenário "aprovado + rejeitado para o mesmo snapshot").

### Médio 1 — Web: depois de 409 de tolerância ou de `APPROVAL_NOT_GRANTED`, a tela não revalida e o modo "concluir" vira beco sem saída

- **Arquivos (em `486253c`):** `CashDialogs.jsx:425-449` (409 de tolerância só troca `step` e
  `approvalState`; não chama `onClosed`/`onChanged`), `CashDialogs.jsx:451-455` (erro genérico volta a
  `step="form"`), `CashDialogs.jsx:467-470` (em `concluding` o submit continua enviando
  `parseAmountToCents` + `approval.id`), `CashDialogs.jsx:513-516` (campo contado fica `disabled`),
  `CashSessionDetail.jsx:114-116` e `:360-374` (só `onClosed` dispara refresh — e o pai invalida as
  chaves de sessão em `CaixaPanel.jsx:54-60`); `CashSessionDetail.jsx:101-104` (`approvalStale`).
- **Cenário A (409 de tolerância):** fechar com diferença > tolerância → 409 → diálogo mostra o pedido.
  Fechar o diálogo → o detalhe não foi reconsultado: `session.requiresApproval` ainda é `false`, o
  painel "Fechamento com aprovação" não aparece, "Registrar movimento" continua habilitado e o botão
  segue "Fechar caixa" (exatamente o sintoma do cartão) até recarregar/remontar.
- **Cenário B (`APPROVAL_NOT_GRANTED` no modo concluir):** sessão aberta com pedido aprovado e
  esperado alterado no intervalo (ex.: baixa em dinheiro pela tela de Parcelas, que não é bloqueada) →
  "Concluir fechamento" responde 409 `APPROVAL_NOT_GRANTED`. O `catch` volta a `form`, mas `concluding`
  é derivado da prop `approval` e continua `true`: o valor permanece desabilitado e o botão continua
  "Concluir fechamento" (`CashDialogs.jsx:635`), reenviando o mesmo `approval_id`. A mensagem manda
  "Feche novamente para criar um novo pedido" (`cash.js:173-174`), que o diálogo não oferece. No
  detalhe, `approvalStale` só dispararia após nova consulta — que não acontece. Só recarregando a
  página a tela vira "Aprovação desatualizada" e libera "Fechar caixa".
- **Nota de mecanismo:** o `GET /v1/finance/cash-sessions/{id}` é servido por `getCashReconciliation`
  (`cash_session_http.go:162-179`), que devolve `expected_amount_cents` **calculado** para sessão
  aberta; então `approvalStale` funciona depois de nova leitura. O defeito é a ausência de refresh e
  a ausência de saída do modo `concluding` no erro.
- **Correção sugerida:** ao receber `APPROVAL_NOT_GRANTED` em `concluding`, limpar a aprovação/efeito
  do modo concluir e reconsultar sessão e pedido (campo editável, chave nova); ao receber 409 de
  tolerância, invalidar a consulta da sessão (e do pedido) antes de mostrar o desfecho.

### Médio 2 — Nova chamada ao módulo Identity dentro da transação no caminho do 409

- **Arquivos (em `486253c`):** `internal/modules/finance/cash_session.go:455`
  (`result.OpenedByName, err = r.appUserName(ctx, tenantID, result.UserID)` dentro do
  `WithTenantTx`, depois do `FOR NO KEY UPDATE` da sessão); preexistentes no mesmo arquivo em `:375`
  e `:519`. `AppUserNames` abre a própria transação (`internal/modules/identity/app_user_name.go:29`).
- **Regra do projeto:** AGENTS.md §4 (decisão do Líder de 14/12/2026, posterior ao commit):
  "Chamada a outro módulo não pode acontecer dentro de uma transação quando o serviço chamado abre
  transação própria: libere a transação antes (caso dos nomes do Identity no Caixa)".
- **Impacto:** o fechamento/409 segura uma conexão do pool e o lock da linha da sessão enquanto
  `AppUserNames` abre uma segunda transação/conexão; sob concorrência no caixa isso dobra o consumo de
  conexões e pode travar; além disso, erro do Identity faz rollback do vínculo do pedido e transforma o
  409 em 500. O commit **acrescenta** uma dessas chamadas (a do caminho de reuso).
- **Correção:** resolver o nome do operador fora da transação depois do commit (como
  `enrichApprovalNames` em `approval_repository.go:801-836`, fail-open para exibição) ou removê-lo da
  resposta do 409.

### Baixo 1 — Concordância de gênero nas mensagens novas de i18n

- `web/staging/app/src/locales/finance.pt-BR.json:90` e `:93`: `"foi aprovada"` / `"foi rejeitada"`,
  usados após `"O fechamento com diferença de"` (`:194`): "O fechamento … foi aprovada". Deveria ser
  "aprovado"/"rejeitado".
- `web/staging/app/src/locales/finance.es-419.json:90` e `:93`: `"fue aprobada"` / `"fue rechazada"`,
  após `"El cierre con una diferencia de"` (`:279`): deveria ser "aprobado"/"rechazado".
- Os testes novos só conferem o título ("Aprovação concedida"/"Pedido rejeitado"), não a frase.

### Baixo 2 — Selo "Com aprovação" estático e ambíguo

- `web/staging/app/src/modules/financeiro/CashSessionsTable.jsx:67-69`: o selo olha apenas
  `requiresApproval`. Um pedido pendente ou rejeitado aparece como "Com aprovação" (lê-se "aprovada");
  uma sessão fechada com `requires_approval` (inclusive as que já concluíram o fluxo) mantém o selo.
- O painel de aprovação também fica visível em sessão fechada com o texto "Conclua o fechamento…"
  (`CashSessionDetail.jsx:197-252`, `:224`), instrução sem ação possível quando `status=closed`.

### Baixo 3 — Reuso descarta `counts` novo e filtro não checa `subject_type`/empresa

- `cash_session.go:429-440`: no reuso, `recordCashSessionCounts` não roda (`:437` só no caminho de
  criação). Repetir o fechamento com decomposição por forma de pagamento diferente e **mesmo total**
  mantém em silêncio a decomposição anterior.
- `cash_session.go:638-655`: o filtro usa só `tenant_id`, `kind='cash_close'`, `subject_id` e o
  snapshot. Hoje `subject_id` é a própria sessão (a empresa é a do ponto), então não há desvio; falta
  `subject_type='cash_session'` e, se desejado, a checagem da empresa do ponto por defesa em
  profundidade (o caminho com `approval_id` já checa empresa em `:481-483`).

### Baixo 4 — Bloqueio de movimento é só da tela

- `RecordCashMovement`/baixa em dinheiro não olham `requires_approval`; o bloqueio existe só em
  `CashSessionDetail.jsx:262`. Não há risco de dinheiro errado (o close revalida o snapshot e responde
  `APPROVAL_NOT_GRANTED`), mas outra aba/tela invalida o snapshot durante a pendência e alimenta o
  cenário do Médio 1. Sem recomendação de bloqueio no servidor sem desenho (o relay sincroniza
  movimento offline); documentar que o bloqueio é de interface numa frase do guia/contrato.

### Baixo 5 — Documentação/contrato

- `approvalResponse` (`internal/modules/finance/approval_http.go:261-263`) passou a emitir `note` em
  **todas** as respostas que devolvem pedido (lista, criação/replay e decisão), mas
  `docs/contracts/finance-approvals-v1.md:22-27` e `:89-98` documentam `note` apenas em
  `GET /v1/finance/approvals/{id}`. É aditivo e do mesmo escopo de leitura, porém o campo novo na
  fila não está descrito na seção da lista.
- `docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md:578-580` (tabela de rotas do §8) não inclui
  `GET /v1/finance/approvals/{id}` (a rota só aparece no texto da emenda, `:454`);
  `docs/design/financeiro-mapa-funcional.md:18` também não a lista.
- `docs/userguide/erp-financeiro-caixa-fechar.md:43` lista "Nota da decisão" como campo do modal, mas o
  modal de "Concluir fechamento" não exibe a nota (ela aparece no diálogo do 409 e no painel do
  detalhe). A seção "Estados" (`:69-80`) lista `conclude` como estado, embora não seja um valor de
  `step` (é derivado de `concluding`).
- `docs/userguide/index-version.txt` está sem newline final (`31`); o gate lê com `trim` e passa.
- `docs/design/financeiro-mapa-funcional.md:38` ainda registra "Validar o caminho do fechamento após
  aprovação" como pendência — coerente com o estado real, não é defeito.

---

## O que está correto (verificado no código de `486253c`)

- **Dedupe por snapshot e concorrência:** a comparação `(a.*_amount*100)::bigint` é exata para
  `numeric(18,2)`; a busca acontece depois do `FOR NO KEY UPDATE` da sessão (`cash_session.go:384-386`),
  então duas requisições simultâneas com chaves diferentes serializam e ambas recebem o mesmo
  `approval_id`; a chave de idempotência do close segue validada no início
  (`close_idempotency_key`, `:365-380`).
- **Close com `approval_id`:** valida `kind='cash_close'`, `subject_id == sessão`, empresa do pedido
  contra a empresa do ponto (`:478-483`), decisão `approved` (`:491-493`), igualdade exata de
  esperado/contado/diferença (`:494-498`) e uso em outra sessão (`:499-506`). Não há caminho para
  fechar com valor diferente do aprovado; repetição após fechado devolve `CASH_SESSION_ALREADY_CLOSED`.
- **`GET /v1/finance/approvals/{id}`:** rota protegida por `finance:read` (`approval_http.go:45`),
  `GetApproval` usa `financeScopeFilter` (`approval_repository.go:900-913`), que devolve `nil` só para
  escopo global e slice vazio não nulo para restrito sem empresas; `ANY('{}')` não casa linhas. Pedido
  fora do escopo/inexistente vira `ErrNotFound` → `404 FINANCE_REFERENCE_NOT_FOUND`. O `LEFT JOIN` usa
  `COALESCE(d.note,'')` e as colunas de decisão são `NOT NULL` no schema (migração 0060), sem risco de
  nil deref no scanner compartilhado. `ListApprovals` manteve o comportamento (o scanner extraído é
  equivalente).
- **Decisão não aplica transição online:** `applyCashCloseDecision` (`approval_repository.go:700-760`)
  só vincula sessão `closed` vinda do relay; para `open` com `approval_id` do próprio pedido retorna
  sem alterar a sessão; ação `actionable` para `open` vinculado é `NULL` (decidível). O lote
  (`cash_batch`) segue aplicando a transição no mesmo commit.
- **Web (caminho feliz):** pendente → painel, sem novo fechamento e movimento desabilitado; aprovado e
  snapshot atual confere → "Concluir fechamento" com valor fixo, envia `approval_id` e chave nova;
  rejeitado e "aprovado com esperado alterado" → "Fechar caixa" habilitado; selo na lista; `getApproval`
  normaliza centavos para BigInt; todas as chaves novas existem em pt-BR e es-419. O bloqueio
  `approvalUnknown` é coerente (não deixa repetir às cegas).
- **Documentação:** ADR 0058 §6.1 emendado (12/12/2026) confirmando que a aprovação online não aplica
  a transição e descrevendo a tela; contrato `finance-cash-sessions-v2.md` descreve o reuso; guia de
  Aprovações v5 removeu a frase falsa "aprovar fechamento de caixa aplica a transição"; guia de
  Fechar caixa v2 descreve o fluxo e os códigos; `index-version.txt` = 31, coerente com o gate.
- **Sem segredo/PII, sem código copiado, sem migração** no diff. `gofmt`/`go vet` limpos.

---

## Evidência dos comandos (árvore em `486253c`)

Ambiente: PostgreSQL descartável `amparius-slice-pg` em `127.0.0.1:55433`, bancos migrados (goose 75),
`AMPA_TEST_POSTGRES_DSN`/`AMPA_TEST_POSTGRES_ADMIN_DSN` definidos.

| Comando | Saída |
|---|---|
| `go test ./internal/modules/finance -count=1` | `ok  github.com/alltomatos/amparius/internal/modules/finance  60.574s` |
| `npm test` (workdir `web/staging/app`) | node **70/70**; vitest **33 arquivos, 338 testes, 0 falhas** |
| `npm run build` (workdir `web/staging/app`) | `Gate de bundle: OK` — app 19.4/30.0; home-app 40.9/41.0; ativacao 32.2/33.0; ajuda 4.2/6.0; **financeiro 84.1/90.0**; CSS 9.0/11.0; entry `app-2GIXAKSV.js` |
| `node scripts/help/build.mjs --check` | `HELP_OK: 34 páginas, índice 4369 bytes gzip, desktop validado pelo manifesto.` |
| `node --test scripts/help/build.test.mjs` | `17/17` pass |
| `go build ./...` | sem saída (OK) |
| `gofmt -l` nos 4 `.go` alterados; `go vet ./internal/modules/finance` | sem saída |
| Paridade dos catálogos (`finance.pt-BR.json` × `finance.es-419.json`) | todas as chaves novas presentes nos dois |

Os achados Alto 1 (Caddy) e Alto 2 (ordenação/reuso) são verificações estáticas do diff e do
Caddyfile em `486253c`; não houve sonda em hml nem alteração de banco nesta revisão.

---

## O que falta para fechar

| # | Item | Severidade | Bloqueia |
|---|---|---|---|
| 1 | Incluir `GET /v1/finance/approvals/<uuid>` na allowlist da borda (`deploy/staging/Caddyfile`) e no teste `caddy-finance-allowlist.test.mjs` | Alto | Publicação em hml |
| 2 | `findCashCloseApprovalForSnapshot`: preferir o vínculo atual e um pedido `approved` antes de `pending`/rejeitado; tratar os duplicados já existentes em hml; teste de integração com "aprovado + rejeitado, mesmo snapshot" | Alto | Fechamento do cartão (a sessão citada na evidência continua presa) |
| 3 | Web: no 409 de tolerância, revalidar sessão/pedido (painel aparece sem reload); no `APPROVAL_NOT_GRANTED`, sair do modo concluir e reconsultar (campo editável, chave nova); teste de componente para os dois caminhos | Médio | Não bloqueia merge; bloqueia o critério de aceite da tela |
| 4 | Mover `appUserName` para fora da transação no caminho do 409 (e nos demais pontos do arquivo), fail-open | Médio | Não; regra do AGENTS.md §4 |
| 5 | Textos i18n (`aprovado`/`rejeitado`), selo da lista por desfecho, `note` no contrato da lista, rota na tabela do ADR, linha da tabela do guia de fechamento, newline do `index-version.txt` | Baixo | Não |
| 6 | Documentar em uma frase que o bloqueio de movimento na pendência é de interface (servidor revalida) | Baixo | Não |

**Testes que passaram não cobrem:** os dois cenários Altos (borda e duplicados aprovado+rejeitado) nem
o beco do `APPROVAL_NOT_GRANTED` na UI. Fora deste parecer: validação em navegador real/hml do fluxo
de dois usuários (operador + aprovador) e do bundle/CSP publicado.
