# Reteste — revisão independente pK2PIlMh sobre `08ccaf0` (17/12/2026)

**Cartão:** pK2PIlMh — fechamento de caixa aprovado / reuso do pedido
**Commit do Líder avaliado:** `08ccaf0` (`fix(finance): prefere pedido aprovado no reuso do fechamento de caixa (pK2PIlMh)`)
**Base:** `git rev-parse HEAD` = `08ccaf01b0432363adb5b227f2a9384409f6c6ab`; pai `bf48b17`; `git log -1 --oneline` = `08ccaf0 fix(finance): prefere pedido aprovado no reuso do fechamento de caixa (pK2PIlMh)`
**Escopo:** confirmar o estado atual de `HEAD`, não o `486253c`. Foram considerados também os commits posteriores já na `main` (`7f0532e` Caddy, `9e1ff0e`/`803b805` web, `a008b0c`/`7977c42` Identity, `b6c3d20`/`78nd6DmA` esperado).
**Árvore:** há alterações não commitadas de outro trabalho (`docs/contracts/finance-cash-sessions-v2.md`, `docs/data/DER.md`, `docs/adr/0058-*`, `docs/adr/0068-*`, `docs/design/financeiro-276-*` e untracked antigos). Nada disso foi tocado, revertido ou incluído. Os números de linha abaixo referem-se a `HEAD` (`08ccaf0`); `web/`, `internal/` e `deploy/` não têm alteração local.

---

## Veredito

**APROVADO COM RESSALVAS** (nenhuma bloqueante).

O **Alto 1** (borda) e o **Alto 2** (reuso escolhendo rejeitado no lugar do aprovado) estão **fechados** no estado atual. O **Médio 1** (web) e o **Médio 2** (Identity dentro da transação) também estão fechados no HEAD, com testes que exercitam os caminhos. Restam apenas três achados **Baixos** (um descompasso de contrato introduzido pelo próprio `08ccaf0` e dois nits de guia/acessibilidade) e uma observação fora da fatia. Nenhum exige nova publicação nem bloqueia o fechamento do cartão.

---

## Verificação item a item

### 1) Alto 1 — Caddy allowlist (`7f0532e`) — RESOLVIDO

- `deploy/staging/Caddyfile:148` continua com `@finance_list` só para `/v1/finance/approvals` (caminho exato) e `:168` para o POST; `:194` (`@finance_action`) só casa `approvals/<uuid>/decision`.
- `deploy/staging/Caddyfile:158` (`@finance_detail`, GET) agora inclui a alternativa
  `approvals/[0-9a-fA-F]{8}-…-[0-9a-fA-F]{12}` dentro do grupo ancorado por `^…$`.
- O fallback `handle { respond 404 }` (`:302`) segue para o que não casa.
- Coberto em `web/control-plane/tests/caddy-finance-allowlist.test.mjs:48-61`: libera
  `GET /v1/finance/approvals/<uuid>`; mantém fechados `GET .../<uuid>/note`, `GET .../x` e
  `PUT .../<uuid>`. `POST .../<uuid>` também não é pego por nenhum matcher (o de criação é o caminho
  exato `/v1/finance/approvals`, o de ação exige `/decision`).
- **Evidência:** `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` → **82/82 passam**.

### 2) Alto 2 — reuso do pedido (`08ccaf0`) — RESOLVIDO

**SQL** (`internal/modules/finance/cash_session.go:795-825`):

- Filtros: `a.tenant_id=$1 AND a.kind='cash_close' AND a.subject_type='cash_session' AND a.subject_id=$2 AND a.company_id=$7` + igualdade exata de `expected/counted/difference` em `(a.*_amount*100)::bigint`.
- Ordem: `CASE WHEN d.decision='approved' THEN 0 WHEN d.id IS NULL THEN 1 ELSE 2 END` (aprovado → pendente → rejeitado) e, dentro do desfecho, `CASE WHEN a.id=$6 THEN 0 ELSE 1 END` (vínculo atual primeiro), depois `requested_at DESC, id DESC`.
- Casos percorridos:
  - aprovado vinculado: desfecho 0 + vínculo 0 → ele mesmo;
  - aprovado **não** vinculado, com vinculado rejeitado/pendente: aprovado (0) vence o vínculo (só desempata dentro do mesmo desfecho) → religa ao aprovado;
  - pendente × rejeitado: pendente (1) vence rejeitado (2);
  - só rejeitados: vínculo atual primeiro, senão o mais recente;
  - dois aprovados: vínculo atual primeiro, senão o mais recente.
- Nulos: o `LEFT JOIN` com `approval_decision` é único por `(tenant_id, approval_id)` (migração 0060); `d.decision` é só `approved`/`rejected` (constraint de domínio), então `ELSE 2` é rejeitado; `d.id IS NULL` é pendente; `a.id = $6` com `$6 = uuid.Nil` (sem vínculo) vira constante 1 para todas as linhas. A ordem das colunas no `scanApprovalWithDecision` não mudou.
- **Filtro de empresa/`subject_type` não quebra offline/relay:** todo `cash_close` é gravado com `subject_type='cash_session'` e `company_id` = empresa do ponto (`cash_session.go:775` no fechamento online; `RequestCashCloseApproval` no fluxo offline exige a mesma empresa de `requireCashSessionScope`); o fechamento com `approval_id` já rejeitava empresa divergente (`cash_session.go:648-652`). O `CHECK` da 0060 admite `kind='cash_close'` com `subject_type='cash_batch'`, mas a aplicação nunca grava essa combinação — o filtro extra é defesa, não regressão. Ponto que mude de empresa deixa os pedidos antigos fora do filtro e gera pedido novo na empresa atual, coerente com a validação do close.
- **`UPDATE`** (`cash_session.go:596-598`): `SET requires_approval=true, approval_id=$3, version=version+1 … WHERE tenant_id=$1 AND id=$2 AND (approval_id IS NULL OR approval_id<>$3)`. Quando o pedido escolhido já é o vinculado, não há bump de versão nem reescrita desnecessária.
- **Contagem no reuso** (`cash_session.go:588-595`): `recordCashSessionCounts` agora roda uma vez no ramo de tolerância (tanto no pedido novo quanto no reuso); o ramo retorna em seguida com `needsApproval` e não alcança a chamada posterior (`:662`), logo não há gravação dupla. O replay por mesma chave sai antes (`:531-545`), sem nova versão de contagem.
- **Teste discriminante** (`internal/modules/finance/cash_close_offline_approval_http_test.go:422-494`): cria um aprovado do mesmo snapshot, insere dois rejeitados via `admin` (com `requested_at` posterior) e vincula a sessão ao rejeitado mais novo; o novo close com mesma contagem deve responder 409 com o `approval_id` **aprovado**, o banco deve mostrar a sessão religada ao aprovado e o close com esse `approval_id` deve responder 200/`closed`. No código anterior a `08ccaf0` (ordem só por `requested_at DESC, id DESC`, sem prioridade de decisão), o rejeitado mais novo venceria e tanto a asserção do corpo (`:471-473`) quanto a do vínculo (`:481-483`) falhariam — o teste realmente cobre o defeito.
- **Evidência:** `go test ./internal/modules/finance -run '^TestCashCloseOfflineApprovalHTTP_CAIXA02$' -count=1 -v` → `--- PASS: … (1.24s)`; suíte completa `ok … 171.368s`.

### 3) Médio 1 — web: 409 de tolerância e `APPROVAL_NOT_GRANTED` — RESOLVIDO

- **409 de tolerância:** `CashDialogs.jsx:466-487` monta `approvalState`, lê `GET /approvals/{id}`, gera chave nova e chama `await onApprovalCreated()`; `CashSessionDetail.jsx:374` faz `detail.refetch()`. Com a sessão recarregada (`requiresApproval=true`/`approvalId`), o painel aparece sem reload.
- **`APPROVAL_NOT_GRANTED` no modo concluir:** `CashDialogs.jsx:502-508` chama `onApprovalStale(effectiveApprovalId)`, repõe `counted` em texto editável, limpa `approvalState`, usa a mensagem de "contagem novamente", gera chave nova e volta a `step="form"`. `CashSessionDetail.jsx:104-112` faz `approvalStale` incluir `staleApprovalId === session.approvalId`, então `approvalEffective` vira `false` e a prop `approval` do diálogo fica `null` → `concluding=false`; o reenvio não leva `approval_id` (`submit` em `CashDialogs.jsx:520-530`). `onApprovalStale` reconsulta aprovação/detalhe (`CashSessionDetail.jsx:375-379`).
- **Testes atuais:** `cash-sessions.test.jsx:637-682` (aprovação antiga → nova contagem sem `approval_id`, chave nova, link muda para `a-2`, painel pendente, movimento desabilitado), `:756-776` (aprovado com esperado alterado libera novo fechamento) e `:778-812` (409 de pedido já aprovado conclui com `approval_id`); o de 409 de tolerância (`:584-611`) confere o desfecho no diálogo.
- **Nota de cobertura (não é defeito):** o teste de 409 de tolerância não afirma explicitamente o segundo `GET` da sessão/painel; o mecanismo (`onApprovalCreated → detail.refetch`) é exercitado no teste `:637-682` e no código. Guia `erp-financeiro-caixa-fechar.md` foi atualizado para o `CASH_EXPECTED_CHANGED`/recibo.

### 4) Médio 2 — Identity fora da transação — RESOLVIDO

- Em `internal/modules/finance/cash_session.go` não há mais chamada a `appUserName`/`appUserNames` dentro de `WithTenantTx`:
  - abertura: `:233` depois do commit;
  - fechamento: `:677` (`appUserNameOrEmpty`, depois do `WithTenantTx`; falha do Identity registra métrica/log sem PII e não muda o resultado nem mascara o 409);
  - lista: `:283` em lote, depois do commit;
  - conciliação: `:933` depois do commit.
- `appUserName` (`:342-350`) documenta que deve ser chamado fora de transação; `AppUserNames` do Identity segue abrindo `WithTenantTx` própria, mas não mais aninhada ao Financeiro.

### 5) Baixos — conferência

Corrigidos no HEAD:
- **Gênero i18n:** `finance.pt-BR.json:209,212` ("foi aprovado"/"foi rejeitado") e `finance.es-419.json:93,96` ("fue aprobado"/"fue rechazado"); `approval_before` correspondente em pt `:320` / es `:290` (com "El cierre con una diferencia de").
- **Selo da lista:** `finance.sessions.approval` = "Com pedido de aprovação" (pt `:225`) / "Con solicitud de aprobación" (es `:109`); teste `:145-156` atualizado. O texto agora é neutro e não sugere "aprovada".
- **Painel em sessão fechada:** o hint e o CTA só aparecem quando `isOpen` (`CashSessionDetail.jsx:221-229` / `:278`), coberto por `:684-696`.
- **`note` no contrato da lista:** `docs/contracts/finance-approvals-v1.md:88-89` ("vale para a lista, a criação/replay, a decisão e o detalhe").
- **Rota na tabela do ADR:** `docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md:605` (HEAD) inclui `GET /v1/finance/approvals/{id}`.
- **`counts` no reuso** e **filtro `subject_type`/empresa:** já verificados no item 2.

Ainda resta (Baixos, não bloqueiam — ver abaixo): descompasso do contrato de caixa sobre `counts` no reuso, linha "Nota da decisão" no guia do modal e acessibilidade do aviso de bloqueio de movimento.

---

## Achados remanescentes

### Baixo 1 — Contrato de caixa contradiz o novo comportamento de `counts` no reuso

- `docs/contracts/finance-cash-sessions-v2.md:134-135` (versão em `HEAD`): "O reuso com o mesmo total mantém a decomposição da contagem (`counts`) do pedido original."
- O `08ccaf0` mudou exatamente isso: `internal/modules/finance/cash_session.go:588-595` chama `recordCashSessionCounts` também no reuso (comentário no código: "repetir com o mesmo total e outra decomposição não pode manter em silêncio a contagem antiga"). Agora cada envio versiona uma nova linha e marca a anterior como `superseded_at`.
- **Impacto:** documental; quem integrar pelo contrato espera que a decomposição antiga seja mantida. **Correção:** trocar a frase por algo como "o reuso grava nova versão da contagem enviada; a anterior vira `superseded_at`". Obs.: esse arquivo tem adendo não commitado de outro trabalho — a correção deve ser feita por quem cuida dele, sem misturar.

### Baixo 2 — Guia do modal cita "Nota da decisão" como campo exibido e `conclude` como estado

- `docs/userguide/erp-financeiro-caixa-fechar.md:45` lista "Nota da decisão | não (exibição) | motivo gravado pelo aprovador…". O modal aberto por "Concluir fechamento" recebe `{id, countedAmountCents, differenceAmountCents}` (`CashSessionDetail.jsx:367-373`) e não renderiza a nota; ela aparece no diálogo do 409 (`CashDialogs.jsx:636`) e no painel do detalhe (`CashSessionDetail.jsx:233`). Ainda é verdade para o fluxo do 409, não para o modal de concluir.
- `docs/userguide/erp-financeiro-caixa-fechar.md:79` lista `conclude` em "Estados", mas `conclude` não é um valor de `step` (é derivado de `concluding`; os estados reais são `form`, `confirm`, `receipt`, `approval`, `success`, `erro`).
- **Impacto:** cosmético. **Correção:** qualificar a nota como visível no painel do detalhe/diálogo de pendência, ou passar `note` ao modal; renomear o item para "modo concluir".

### Baixo 3 — Acessibilidade: botão de movimento desabilitado na pendência sem descrição

- `web/staging/app/src/modules/financeiro/CashSessionDetail.jsx:264` usa `aria-describedby={blockReason ? "cash-action-block" : undefined}`; quando o bloqueio é `awaitingDecision`, `blockReason` é `null` e o aviso `approval_blocks_movement` (`:288`) não tem `id` nem é referenciado. Leitor de tela anuncia botão desabilitado sem o motivo.
- **Impacto:** acessibilidade (Baixo). **Correção:** id no parágrafo do aviso e `aria-describedby` combinando `blockReason` e o aviso de pendência.

### Observação fora da fatia (não bloqueia)

- No modo concluir, se o esperado mudou entre a abertura e o clique, `CashDialogs.jsx:432-442` leva ao passo `confirm` com `review.effectiveApprovalId` ainda preenchido; "Confirmar fechamento" reenvia o mesmo `approval_id` e só então recebe `APPROVAL_NOT_GRANTED`, que dispara o caminho de "desatualizada". O servidor recusa (sem dinheiro errado), mas o operador vê uma rejeição evitável; poderia sair direto para o modo editável. Veio do fluxo de pré-condição do esperado, não do `08ccaf0`.

---

## Evidência dos comandos (árvore atual, `HEAD = 08ccaf0`)

Ambiente: PostgreSQL descartável `amparius-pk2-fix-pg` em `127.0.0.1:55433` (goose 83), `AMPA_TEST_POSTGRES_DSN`/`AMPA_TEST_POSTGRES_ADMIN_DSN` definidos; Node/vitest locais.

| Comando | Saída |
|---|---|
| `git rev-parse HEAD` / `git log -1 --oneline` | `08ccaf01b0432363adb5b227f2a9384409f6c6ab` / `08ccaf0 fix(finance): prefere pedido aprovado no reuso do fechamento de caixa (pK2PIlMh)` |
| `go test ./internal/modules/finance -count=1` | `ok  github.com/alltomatos/amparius/internal/modules/finance  171.368s` |
| `go test ./internal/modules/finance -run '^TestCashCloseOfflineApprovalHTTP_CAIXA02$' -count=1 -v` | `--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.24s)` · `ok … 1.466s` |
| `npm test` (workdir `web/staging/app`) — 1ª rodada (40 workers) | **1 suíte falhou**: `tests/payments-panel.test.jsx` `HookTimeoutError: Hook timed out in 10000ms` no `beforeAll` (arquivo fora desta fatia, timeout de jsdom sob carga); 39 passed / 469 passed / 45 skipped |
| `npm test` — repetição (instrução do ambiente) | **40/40 arquivos, 514/514 testes passam** |
| `npm run build` (workdir `web/staging/app`) | `Gate de bundle: OK` — app 19.4/30.0; home-app 41.0/41.0 (folga 0.0); ativacao 32.2/33.0; ajuda 4.3/6.0; **financeiro 84.1/90.0**; CSS 9.1/11.0; entry `app-NE6SFK6S.js` |
| `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` | **82/82** pass (inclui `GET /approvals/<uuid>` liberado e `/note`, `/x`, `PUT` bloqueados) |
| `node scripts/help/build.mjs --check` | `HELP_OK: 41 páginas, índice 5334 bytes gzip, desktop validado pelo manifesto.` |
| `node --test scripts/help/build.test.mjs` | **17/17** pass |
| `gofmt -l` (2 arquivos Go do delta), `go vet ./internal/modules/finance`, `go build ./...` | sem saída (OK) |

Observação de ambiente: `npm run build`/`help:check` rodaram sobre a árvore de trabalho, que tem alterações não commitadas de outro trabalho apenas em `docs/` (e `web/`, `internal/`, `deploy/` limpos); nada foi alterado por esta revisão além deste arquivo.

---

## Conclusão sobre o Alto 2 e o que resta

- **Alto 1 (Caddy):** fechado (`7f0532e`, confirmado no teste de allowlist).
- **Alto 2 (`08ccaf0`):** **fechado**. A ordem por desfecho (aprovado → pendente → rejeitado) com o vínculo atual como desempate, mais os filtros de `subject_type`/empresa, escolhe o pedido correto em todos os casos analisados, não quebra o fluxo offline/relay, o `UPDATE` só religa quando muda e o `counts` passou a ser versionado também no reuso. O teste de integração cobre o estado legado (1 aprovado + 2 rejeitados, sessão vinculada ao rejeitado mais novo) e falharia no código anterior.
- **Médio 1 (web) e Médio 2 (Identity):** fechados no HEAD (commits posteriores); testes e inspeção confirmam.
- **Restam apenas Baixos:** (1) frase do contrato `finance-cash-sessions-v2.md:134-135` desatualizada em relação ao `08ccaf0`; (2) guia do modal ("Nota da decisão" / estado `conclude`); (3) `aria-describedby` do botão de movimento na pendência. Nenhum bloqueia o fechamento do cartão nem exige nova publicação; o item 1 vale corrigir antes de versionar a documentação do caixa.
