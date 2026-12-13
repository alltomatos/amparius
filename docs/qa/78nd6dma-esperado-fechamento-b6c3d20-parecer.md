# Parecer — Pré-condição do esperado no fechamento de caixa (b6c3d20)

- **Data:** 2026-12-12
- **Commit revisado:** `b6c3d20` (`feat(financeiro): pre-condicao do esperado no fechamento de caixa`), local, sem push (main à frente de origin/main em 1)
- **Base:** `f6b3895` (`origin/main`)
- **Escopo:** 78nd6DmA — pré-condição opcional do esperado no close sem `approval_id`
- **Arquivos:** 7 (ADR 0058, contrato `finance-cash-sessions-v2`, `cash_session.go`, `cash_session_http.go`, `http.go`, 2 testes)
- **Sem migração, sem web, sem Caddy.** `git show --name-only` não toca `migrations/`, `web/` nem `deploy/`.

## Veredito

**Merge e push de `b6c3d20` LIBERADOS.** Sem ressalva bloqueante. A ordem (depois do lock da sessão, antes de qualquer escrita), a compatibilidade com o caminho legado/relay, o fluxo com `approval_id`, o fingerprint de replay e a concorrência conferem com o contrato e com o ADR.

**Este commit não fecha o buraco sozinho.** O web publicado hoje não envia `expected_amount_cents`; ele continua relendo o esperado no GET imediatamente antes do POST (`CashDialogs.jsx:419`) e fecha só com o contado. Publicar a API é seguro (o caminho sem o campo é byte a byte o anterior), mas o cartão médio "confirmação −R$40 x persistido −R$45" só fecha quando o Frontend enviar o esperado **congelado no preview que o operador confirmou**. A semântica está na seção "O que o Frontend envia".

## Evidência local (gate local, sem CI)

```
go version go1.24.5 windows/amd64
go build ./...                                              OK
go vet ./internal/modules/finance/ ./internal/platform/http/ ./cmd/api/   OK
gofmt -l (blobs do commit, via git show)                    vazio

go test ./internal/modules/finance/ -count=1                 ok  33.725s
go test ./internal/platform/http/ ./cmd/api/ -count=1        ok  2.649s / 4.629s
go test ./internal/modules/finance/ -run \
  "TestCashCloseExpectedPreconditionPostgres|TestCashCloseExpectedAmountHTTPParsing|TestCashCloseExpectedChangedHTTPEnvelope" \
  -race -count=1                                             ok  5.112s

npm run help:check (web/staging/app)                         HELP_OK: 34 páginas, índice 4371 bytes gzip
```

DSN do Postgres real: `amparius_app` (sem BYPASSRLS) para o DSN do teste e `amparius` para o admin; goose em 75. Árvore rastreada intacta antes e depois (12 untracked antigos de `docs/qa`).

**Mutação (o teste não é tautológico).** Removi o bloco `cash_session.go:449-456` e rodei o teste de integração: `(b)` falhou com `status=200` e a sessão fechada (justamente o que a pré-condição impede). Restaurei com `git checkout`; a suíte voltou verde.

**Testes temporários (criados, rodados e removidos — nenhum ficou no repo):**

| Prova | Resultado |
|---|---|
| Recusa não altera a linha | `version=1` e `updated_at` idênticos antes/depois; `approvals=0`, `counts=0` |
| Esperado 0 e diferença positiva | esperado real 0 fecha 200 com `expected=0`, `difference=+100` |
| Details com diferença positiva | enviado 9000, real 10000, contado 10500 → `expected=10000`, `counted=10500`, `difference=+500` |
| Concorrência divergente | uma requisição fecha, a outra é recusada sem escrita; `version=2` (um único fechamento) |
| Chave reusada após a recusa | fechou 200 com a mesma chave (nada foi persistido, não há fingerprint) |

## Item a item

**1) Ordem — procede.** `requireCashSessionScope` → `requireApprovalScope` (se houver) → advisory lock da chave → replay por `close_idempotency_key` → `SELECT ... FOR NO KEY UPDATE` da sessão → status/opener → `cashSessionExpectedCents` → pré-condição (`:449`) → só então tolerância, pedido, `closeCashSessionRow`, contagens e evento. A recusa retorna antes de qualquer `UPDATE`/`INSERT`: provei materialmente que `version` e `updated_at` não mudam e que não há contagem nem pedido novo/reusado (o retorno é anterior a `findCashCloseApprovalForSnapshot`). O advisory lock não persiste nada (é `pg_advisory_xact_lock`, liberado no rollback).

**2) Semântica — procede.** Ausente/`null` → `nil` (`optionalFinanceAmount`, `http.go:839`) e o caminho é o de antes; `0` é valor válido (pré-condição de caixa zerado), negativo/texto/fração → 400 `VALIDATION_ERROR`; `approval_id` ignora o campo e mantém o snapshot do pedido (`:546-550` → `APPROVAL_NOT_GRANTED`), sem o novo 409; o erro sai em 409 `CASH_EXPECTED_CHANGED` com `details{status, expected_amount_cents, counted_amount_cents, difference_amount_cents}` e `traceId`; `status` é sempre `open` porque o check de fechado vem antes. Diferença negativa e positiva e esperado 0 conferidos (unitário e Postgres). Nuance herdada, não do commit: com `approval_id` que não existe/não é do escopo, a resposta continua `404 FINANCE_REFERENCE_NOT_FOUND` (o `requireApprovalScope` roda antes) — o campo não muda isso, e o teste `(d1)` cobre.

**3) Idempotência — procede.** Mesma chave e mesmo corpo (com e sem o campo) repetem 200 com o mesmo `closed_at`; mesma chave com esperado diferente → 409 `IDEMPOTENCY_CONFLICT`; sem o campo o fingerprint é o anterior, então cliente antigo não quebra (caso `(c)` e a suíte inteira).

**4) Concorrência — procede.** Mesmo esperado e chaves diferentes: um fecha, o outro recebe `CASH_SESSION_ALREADY_CLOSED` (`(f)`). Divergente: um fecha e o outro recebe `CASH_EXPECTED_CHANGED` ou `ALREADY_CLOSED`, nunca escreve (prova temporária, `version=2`).

**5) Testes — cobrem (a)–(f) de verdade.** O teste de integração lê a sessão e o banco (contagens, `approval`, `outbox.event`) em vez de confiar no corpo; a mutação derruba `(b)`. Ressalva baixa: o teste não assere `version`/`updated_at` nem o caso "pedido existente não reusado" — eu provei com teste temporário; vale acrescentar o assert de `version` (2 linhas) se quiser a prova no repo.

**6) Contrato/ADR — dizem o que o código faz.** Conferem a projeção do `details`, o campo ignorado com `approval_id`, a recusa anterior a qualquer efeito, o `open` no `details` e a entrada na tabela de erros. Uma imprecisão baixa: "o mesmo par chave/sessão com esperado diferente responde `IDEMPOTENCY_CONFLICT`" só vale **depois** de um fechamento persistido; após uma recusa não há fingerprint, e reusar a chave é aceito (provei). O texto "confirma com uma chave nova" é recomendação, não exigência. Sugestão: uma frase no contrato deixando isso explícito, para o Frontend não tratar a rotação como obrigatória.

**7) Escopo — procede.** Sem migração, sem web, sem Caddy; docs e testes dentro do assunto.

## O que o Frontend envia (semântica para despachar)

**Sim: o esperado que o operador viu no preview confirmado, não o relido no envio.** Se o cliente reler o esperado imediatamente antes do POST, o servidor só se compara consigo mesmo e a pré-condição vira no-op.

Regra:

- **Passo `confirm`:** enviar `review.expected` (o esperado da tela que o operador confirmou), congelado junto com o contado. Hoje `send()` refaz `GET` e envia só o contado — é essa releitura que precisa deixar de alimentar o corpo.
- **Envio direto do formulário (diferença zero):** enviar o esperado que gerou a diferença exibida — `session.expectedAmountCents` da mesma foto que o `previewDifference` usou (`CashDialogs.jsx:395`). Não é o valor de um `GET` feito no clique.
- **Nunca** enviar `0` quando o esperado é desconhecido: ausente/`null` = sem pré-condição; `0` = "o caixa tem zero". O wrapper (`client-api.js:633-641`) precisa incluir a chave só quando houver valor (o `wireCents` rejeita `undefined`).
- **`409 CASH_EXPECTED_CHANGED`:** usar `details.expected_amount_cents` como novo esperado, recalcular `contado − esperado` (é o mesmo que `details.difference_amount_cents`), mostrar "a conferência mudou" com o valor novo e exigir confirmação explícita; o modal precisa de mensagem própria para o código (hoje cai no genérico). Nada foi gravado, então a sessão segue fechável.
- **`approval_id` ("Concluir fechamento"):** o campo é ignorado pelo servidor; enviar ou omitir não muda nada. A releitura antes do POST deixa de ser necessária — o `APPROVAL_NOT_GRANTED` já cobre o snapshot velho e o modal já trata.
- **`receipt`:** com o campo enviado, o servidor só aceita quando `esperado == esperado real`, então a diferença registrada é por construção a confirmada; o recibo de divergência deixa de ser alcançável no caminho sem aprovação. Manter como defesa, sem esperar que apareça.
- **Testes exigidos:** (i) `client-api` monta o corpo com `expected_amount_cents` quando presente e omite quando ausente; (ii) no diálogo, `GET` devolvendo esperado novo entre confirmação e envio ainda envia o confirmado e recebe o 409 (não fecha em silêncio); (iii) o 409 atualiza o preview e exige nova confirmação; (iv) concluir com `approval_id` continua inalterado.
- **Documentação da fatia web:** `docs/userguide/erp-financeiro-caixa-fechar.md` (v5) e a tabela de erros de `docs/userguide/caixa-sessoes-e-conciliacao.md` precisam da linha `CASH_EXPECTED_CHANGED` e do fluxo "esperado mudou → confira e confirme de novo". Hoje a página fala em "confirme novamente quando a tela pedir", mas não nomeia o código nem o novo desfecho.

## O que só o hml prova

- O 409 `CASH_EXPECTED_CHANGED` atravessando Caddy e o mesmo origin do web, com `details` e `traceId` intactos (CSP/CORS não mudam, mas é o caminho real).
- Que a API nova convive com o web atual (sem o campo): fechamento continua 200 e nada regride no que já foi homologado.
- Ausência de drift de schema: goose segue em 75, sem migração.
- **Não** prova o buraco fechado ponta a ponta: isso exige a fatia web e o Testador de Homologação (cenário: abrir outra aba, mudar o caixa, confirmar −R$40 na primeira, receber 409 com o esperado novo e reconfirmar). Enquanto o web não enviar o campo, o comportamento em hml é o de hoje.

## Ressalvas e cartões

| # | Severidade | Item | Ação |
|---|---|---|---|
| B1 | baixa (doc, neste commit) | "chave nova" após a recusa parece obrigatória, mas reusar é aceito (nada persistido) | uma frase no contrato; opcional agora |
| B2 | baixa (teste) | teste não assere `version`/`updated_at` nem "pedido existente não reusado" | 2–3 asserções, opcional |
| W1 | média (fatia web) | web relê o esperado no envio e não manda o campo; −40/−45 continua | Frontend: congelar o preview e tratar o 409 |
| W2 | baixa (fatia web) | guia/ajuda sem `CASH_EXPECTED_CHANGED`; `receipt` deixa de ocorrer | Documentação junto da fatia web |

## Estado

- Parecer gravado em `docs/qa/78nd6dma-esperado-fechamento-b6c3d20-parecer.md`, **sem commit**.
- Árvore rastreada limpa; só os 12 untracked antigos de `docs/qa`.
- Nada ficou por provar neste commit. O que depende de outro bot (Frontend) está na seção "O que o Frontend envia".
