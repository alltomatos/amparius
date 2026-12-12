# Parecer — pK2PIlMh: fechamento de caixa aprovado (`486253c`)

**Data:** 12/12/2026 · **Revisor:** Analista de Sistemas Amparius
**Cartão:** pK2PIlMh (prioridade alta) · **Commit:** `486253c` em `main` local (`origin + 2`, com `ec39be5`)
**Base do parecer:** árvore em `486253c`, sem alteração de arquivo rastreado; parecer não commitado.
**Gate:** testes locais, conforme decisão de 06/12 (CI do GitHub não é gate).

## Veredito

- **(a) Merge: LIBERADO.** O backend, os contratos e os guias estão coerentes com o comportamento; não há migração, não há caminho sem `tenant_id` e não há risco de aplicar transição ou mover dinheiro sem revalidação.
- **(b) Publicação: API LIBERADA (sem migração). Web LIBERADA COM UMA CONDIÇÃO (C1, abaixo)** — o defeito é de fluxo de tela num estado que o próprio guia v2 promete recuperável, não de dados. `ec39be5` é só teste de ajuda e pode ir junto.
- **(c)** O que só o hml prova está na seção final.

## Evidência reproduzida por mim (não copiada do brief)

| Comando (local) | Saída |
|---|---|
| `go test ./internal/modules/finance -count=1` | `ok ... 35.042s` |
| `go test ./cmd/api ./internal/modules/help ./internal/platform/http -count=1` | `ok 4.363s / 2.243s / 2.032s` |
| `npm test` (web/staging/app) | node 70/70; vitest **33 arquivos, 338 testes, 0 falhas** |
| `npm run build` | `Gate de bundle: OK` — app 19,4/30,0; home 40,9/41,0; ativação 32,2/33,0; ajuda 4,2/6,0; **financeiro 84,1/90,0**; CSS 9,0/11,0; entry `app-2GIXAKSV.js` |
| `npm run help:check` | `HELP_OK: 34 páginas, índice 4369 bytes gzip`; `index-version.txt` = **31** |
| `go build ./...` | sem saída (OK) |

Ambiente: Postgres 16-alpine descartável **próprio** (`pg-pk2pilmh`, porta 55521, removido ao fim; o `amparius-slice-pg` de outra fatia **não** foi tocado), `goose up` até a **75**, papel `amparius_app` `NOSUPERUSER NOBYPASSRLS`, `AMPA_TEST_POSTGRES_DSN`/`_ADMIN_DSN`. Sonda adicional: arquivo de teste **temporário** em `internal/modules/finance` (executado e apagado, não commitado) e teste temporário em `cash-sessions.test.jsx` (executado e revertido por `git checkout`).

## Verificação item a item

**1) RLS/tenant do `GET /v1/finance/approvals/{id}` — OK.**
`GetApproval` deriva o tenant de `db.TenantFromContext`, roda em `WithTenantTx` e filtra `a.tenant_id=$1` + `($3::uuid[] IS NULL OR a.company_id = ANY($3))`. `financeScopeFilter` devolve `nil` só para global e **slice vazio não nulo** para restrito sem empresas (`scope.go:35-57`), então `ANY('{}')` não casa nada — não há o risco clássico de lista vazia virar `NULL` e desligar o filtro. Provei na sonda: restrito vazio → **404**, restrito com outra empresa → **404**, restrito com a empresa do pedido → **200**, id inexistente → **404**, outro tenant → **404**; nenhuma diferença observável entre inexistente e fora do escopo. `writeApprovalServiceError` mapeia `ErrNotFound` em `404 FINANCE_REFERENCE_NOT_FOUND` sem detalhes.

**2) Reuso do pedido — OK, inclusive sob concorrência.**
Mesma contagem + chave nova reusa (pendente, aprovado e rejeitado); contagem diferente cria novo; rejeitado reusado devolve o mesmo `approval_id` e o operador pode corrigir. A comparação usa `(a.expected_amount*100)::bigint` sobre `numeric(18,2)` — sem fração, sem arredondamento e sem falso positivo. **Duas requisições simultâneas** (2 goroutines, chaves diferentes, mesmo snapshot) responderam 409 com o **mesmo** `approval_id` e a tabela ficou com **1** pedido: a serialização vem do `SELECT ... FOR NO KEY UPDATE` da sessão, feito **antes** da busca do snapshot; não há índice único por snapshot, a garantia é o lock da linha (ver P3-1). O 409 de tolerância devolve `details` com a sessão real (`status=open`, `requires_approval=true`, `approval_id`), conferido.

**3) Fechamento aprovado — OK.** Aprovado + `approval_id` + contagem do snapshot → **200** e sessão `closed` com contado/diferença persistidos. Valor divergente → **409 `APPROVAL_NOT_GRANTED`**. Repetir depois de fechado → **409** e **nenhum** pedido novo (total continuou 2); nesse caso o corpo é o envelope padrão `CASH_SESSION_ALREADY_CLOSED` **sem `details`** (observação O1).

**4) Lote intacto — OK.** `validate_cash_batch_item` aceita a sessão sincronizada pelo relay (`closed` + `requires_approval`, `approval_id` nulo) só depois da decisão, e a rejeitada continua fora do lote; o teste de integração da fatia cobre os dois estados e passa. `cash_batch` segue aplicando a transição na decisão (§6.2), sem alteração no diff.

**5) Web/docs — OK no que foi entregue.** Os testes novos exercitam o componente real com API falsa e cobrem pendente (sem novo fechamento, movimento desabilitado, link da fila), aprovado (valor travado + `approvalId` no close), rejeitado (motivo + fechar de novo), "aprovado com esperado alterado" e o 409→GET→concluir; não são asserção de mock vazio, afirmam texto e payload. i18n: todas as chaves novas existem em pt-BR **e** es-419 (conferi os 6 pares principais e a paridade por arquivo mesclado). A frase antiga de Aprovações que dizia que a aprovação aplica a transição **foi removida** (v5) e o guia Fechar caixa v2 descreve o fluxo real, inclusive `APPROVAL_NOT_GRANTED`. Contratos e emenda do ADR 0058 §6.1 batem com o código. `index-version` 31 coerente com o gate.

**6) Corridas nomeadas.** (i) Concluir com valor aprovado enquanto o aprovador decide é **impossível**: o servidor exige decisão `approved`, e a tela só oferece "Concluir" nesse estado. (ii) Decisão aprovando **depois** de o operador já ter fechado com contagem nova: o pedido antigo fica aprovado e inutilizável (a sessão aponta para o novo), sem efeito em dinheiro; não há cancelamento/invalidação de pedido no modelo, então "cancelado" não existe — o caso real é "obsoleto", tratado pela revalidação (409), mas **não** tratado na tela (P2-1).

## Achados

### P2-1 (web) — depois de `APPROVAL_NOT_GRANTED` o fechamento fica travado no valor aprovado
**Fato comprovado (código + teste de UI executado):** `CashSessionDetail` compara `approval.expected_amount_cents` com `session.expectedAmountCents` para decidir "aprovação desatualizada". Em sessão **aberta** o `expected_amount_cents` da sessão é `NULL` — o servidor só grava esperado/contado/diferença no close efetivo (confirmei no banco: as 2 sessões abertas com pedido tinham `expected_amount` nulo) e o mapper devolve o campo cru (`cash_session_http.go:267`). Logo `approvalStale` **nunca** dispara no fluxo real.
Consequência: se o esperado mudar entre a aprovação e a conclusão (baixa em dinheiro pela tela de Parcelas ou movimento vindo de outro cliente/relay — o bloqueio de movimento é só da tela, ver P2-2), "Concluir fechamento" responde `APPROVAL_NOT_GRANTED`, o diálogo **mantém o valor desabilitado** e, após cancelar, o detalhe continua oferecendo **somente** "Concluir fechamento". Não há como digitar uma contagem nova pela tela; o guia v2 manda "feche novamente para criar um novo pedido". Reproduzi com teste temporário em `cash-sessions.test.jsx` (`expectedAmountCents: null`, aprovação aprovada, close rejeitando `APPROVAL_NOT_GRANTED`): passou exatamente nesse estado travado.
**Impacto:** caixa não fecha pelo web até intervenção por API/suporte, no exato fluxo que a fatia veio desarmar. Sem risco de dinheiro errado (o servidor revalida).
**Correção sugerida (mínima, web):** ao receber `APPROVAL_NOT_GRANTED` em modo "concluir", sair do modo concluir e voltar ao formulário normal (valor editável), deixando o servidor criar o novo pedido no próximo envio; idempotente e sem novo endpoint. Alternativa mais durável: devolver o esperado calculado para sessão aberta no detalhe (ou um `GET .../reconciliation` já existente) para o `approvalStale` funcionar de verdade.
**Critério de aceite:** com sessão aberta, pedido aprovado e um movimento que altere o esperado, o operador conclui a correção **pela tela**: vê "desatualizada" (ou o erro) e consegue enviar uma nova contagem, criando um pedido novo; teste de componente cobrindo o caminho.
**Não bloqueia** o merge do backend; condiciona a publicação web.

### P2-2 (produto/server) — "pendente bloqueia movimento" é só da tela
`RecordCashMovement` e a baixa em dinheiro não olham `requires_approval`; o bloqueio está em `CashSessionDetail` (botão desabilitado). É o que produz o snapshot obsoleto de P2-1. **Não recomendo** bloqueio no servidor sem desenho: o relay sincroniza movimento offline em sessão que já pode estar com `requires_approval=true`, e recusar quebraria a operação offline (regra 4 do AGENTS.md). Caminho recomendado: manter o servidor permissivo, documentar que o bloqueio é de interface e resolver P2-1 (a revalidação já protege). Critério de aceite: guia/contrato dizem isso em uma frase.

### P3-1 — reuso descarta um `counts` novo com o mesmo total
No caminho de criação o pedido grava `cash_session_count`; no reuso o `recordCashSessionCounts` não roda. Quem envia decomposição por meio de pagamento com o **mesmo** total tem a decomposição anterior mantida em silêncio. O web não envia `counts` hoje (só o total), então o impacto é de clientes que enviam. Sem efeito no snapshot nem na decisão.

### P3-2 — não há índice único que sustente o reuso
A deduplicação depende do lock da linha da sessão antes da busca. Hoje está correto; um caminho futuro que chame `requestCashCloseApproval` sem esse lock volta a duplicar. Se quiserem blindar, um índice único parcial por `(tenant_id, subject_id, expected, counted, difference)` com `kind='cash_close'` é compatível com o reuso (inclusive do rejeitado) — exige migração nova.

### P3-3 — painel de aprovação continua na sessão fechada
`hasApproval` só olha `requires_approval && approval_id`, que permanecem `true` após o close; a sessão fechada mostra "Aprovação concedida" com o texto "Conclua o fechamento…" (instrução impossível) e o selo "Com aprovação" na lista. Inofensivo; vale esconder o CTA quando `status=closed`.

### O1 — 409 de sessão já fechada não traz a sessão real
Só o 409 de tolerância devolve `details`. Repetir o close depois de fechado devolve `CASH_SESSION_ALREADY_CLOSED` sem `details` (aba antiga mostra só o erro). Não cria pedido e não há ciclo; a tela atualiza pelo GET da sessão.

### Nits
`docs/userguide/index-version.txt` perdeu o newline final (31 lido com `trim`, gate OK). `es-419` tem lacunas antigas (`finance.payable.*`, `finance.titles.refreshing`) que caem no pt-BR — fora desta fatia.

## O que só o hml prova

1. O `GET /v1/finance/approvals/{id}` publicado (versão da API no ar) e o 409 de tolerância atravessando Caddy, com os códigos e o `details` iguais ao local.
2. O fluxo de dois navegadores: operador com painel aberto e aprovador decidindo em outra sessão — se o painel muda por foco/remontagem (não há polling; `staleTime: 0` só vale em nova leitura) e se "Concluir fechamento" fecha de fato a sessão no ambiente publicado.
3. O cenário de P2-1 com dados reais (contagem → aprovação → baixa em dinheiro em outra tela → concluir) para calibrar a frequência e confirmar que a recuperação hoje só existe por API.
4. Bundle/chunks reais e ausência de violação de CSP com os componentes novos; nomes reais em `requested_by_name`/`decided_by_name` e a nota da decisão renderizada.
5. Comportamento mobile/teclado da nova faixa de aprovação no detalhe.

## Limites deste parecer
- Não rodei navegador nem relay real: a concorrência provada é HTTP concorrente na mesma instância (mesmo lock de linha que o relay usa).
- O teste temporário de concorrência/escopo foi executado e **removido**; a fatia não ganhou teste de concorrência versionado (sugestão: promover este cenário para `cash_close_offline_approval_http_test.go`).
- Nenhum arquivo rastreado foi alterado; os untracked antigos de `docs/qa` continuam intactos.

## NEEDS INPUT
1. **C1 vale como condição de publicação web ou é aceita como ressalva conhecida com acompanhamento?** Por quê: P2-1 é dead-end de tela no fluxo desta fatia, com o guia prometendo a recuperação; a correção mínima é pequena e é web pura. O que já fiz: reproduzi o estado travado com teste de componente e identifiquei o ponto exato (`approvalStale` sobre campo nulo; modo "concluir" sem saída após 409). Fica não provado: a frequência real do evento (depende de baixa/movimento concorrente em hml).
   **Default:** condicionar só a publicação web e liberar o merge já.
2. **P3-1 (counts no reuso): registrar a decomposição nova ou documentar que o reuso mantém a original?** **Default:** documentar, sem código.
