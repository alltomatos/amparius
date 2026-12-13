# Parecer — fatia web do esperado confirmado no fechamento de caixa (b30c585)

- **Data:** 2026-12-12
- **Commit revisado:** `b30c585` (`fix(financeiro): confirma o valor esperado no fechamento do caixa`), local, sobre `b6c3d20`, `main` à frente de `origin/main` em 1
- **Escopo:** parte web do cartão 78nd6DmA — enviar o esperado que o operador viu, tratar `409 CASH_EXPECTED_CHANGED` e não reenviar o esperado relido no clique
- **Arquivos:** 8 (`CashDialogs.jsx`, `client-api.js`, 2 catálogos, 2 suítes, guia v6, `index-version.txt` 35). **Sem Go, sem migração, sem Caddy, sem dependência nova.** `git diff b6c3d20 b30c585` não toca `migrations/` nem `*.go`.

## Veredito

**Merge de `b30c585` LIBERADO; publicação API+web LIBERADA** com **ressalvas baixas** (nenhuma bloqueante) e com **uma ordem obrigatória de corte**: API primeiro, web e clássicos depois.

A semântica exigida pelo parecer do Go (`docs/qa/78nd6dma-esperado-fechamento-b6c3d20-parecer.md`, W1) está cumprida de verdade: o corpo leva o esperado da **foto que o operador confirmou**, a releitura pré-envio deixou de alimentar o `POST` no caminho sem aprovação, ausência continua ausência (não `0`), `approval_id` continua sem o campo e o 409 do servidor vira nova confirmação explícita com o esperado novo.

**Risco operacional que não é do código e sim do corte:** o web novo manda um campo que a API publicada hoje (`0f5d624`) **recusa com 400** (`decodeFinanceBody` usa `DisallowUnknownFields`, `http.go:804`, e o struct antigo não tem o campo). Cortar o web antes da API quebra **todo** fechamento de caixa. A imagem da API tem de sair de `b30c585` (que já traz o Go de `b6c3d20` e o catálogo de ajuda v35 — `Dockerfile:33`).

## Evidência local (gate local, sem CI do GitHub)

```
npm run test:node            -> node 70/70 (0 fail, 612 ms)
node --test client-api.test.mjs -> 65/65 (testes 52–55 são os 4 do campo opcional)
npx vitest run              -> 33 arquivos, 345/345 (44,7 s)
npm run help:check          -> HELP_OK: 34 páginas, índice 4369 bytes gzip
npm run build               -> Gate de bundle: OK
  app 19.451/30.000 | home 40.857/41.000 | ativação 32.201/33.000
  ajuda 4.157/6.000 | financeiro 84.901/90.000 | CSS 9.035/11.000
  entry app-E4AP6IAN.js; CSS app-83a41ace6a7f.css (inalterado)
  CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (igual ao publicado)
go build ./...              -> exit 0
go test ./internal/modules/finance/ -run "TestCashCloseExpected" -count=1
  -> 3 PASS (parsing HTTP, envelope do 409, pré-condição no Postgres real)
git diff --check b6c3d20 b30c585 -> vazio
```

`go test` contra o Postgres local do ambiente de testes (`docker port` 55433, papel `amparius_app`, goose 75 — o DSN do `:5432` não responde). O chunk da rota mudou como esperado (`financeiro-LDRAER6C.js` 49.362 B → `financeiro-5CSGLJKZ.js` 49.767 B) e o bundle contém o handler do código novo (`CASH_EXPECTED_CHANGED`).

### Mutações (o teste não é tautológico)

| Mutação aplicada | Resultado |
| --- | --- |
| **(M1)** reintroduzir a releitura pré-envio e enviar o esperado relido | **FAIL** nos 2 casos do `it.each` (80000 e null) — o `GET` seguinte devolve 85000 de propósito |
| **(M2)** enviar `expected_amount_cents` também quando `null`/`undefined` | **FAIL** 3 testes (54 null, 55 undefined, 58) |
| **(M3)** mandar o campo mesmo com `approval_id` | **FAIL** 56 (`approval_id` envia o pedido aprovado) |
| **(M4)** ignorar o 409 `CASH_EXPECTED_CHANGED` (`false &&`) | **FAIL** nos 2 casos do reteste (não mostra o novo esperado/45,00) |
| **(M5)** remover a troca da `Idempotency-Key` no 409 | **PASSA** — lacuna de cobertura (ver W1) |

Todas restauradas com `git checkout --`; `git diff` final vazio.

## Item a item

**1) O campo enviado é o que o operador viu — procede.** No `confirm`, o botão envia `review.expected` (`CashDialogs.jsx:692`); no envio direto, `send(parsed.cents, undefined, difference, expected)` (`:528`) leva o `expected` da mesma renderização que calculou `previewDifference` (`:398-399`). O bloco de releitura sobrou **só** no caminho com `approval_id` (`:423-436`), onde o corpo não leva o campo — logo não há releitura alimentando o `expected_amount_cents`. O teste `it.each` arma justamente a armadilha: o segundo `GET` devolve 85000 e o corpo tem de continuar 80000.

**2) Ausência — procede.** `session.expectedAmountCents` nulo → `previewDifference` `null` → envio direto sem o campo (`previewExpected != null`, `:442`); `client-api.js:641` (`else if (expectedAmountCents != null)`) omite. `0n` passa nos dois pontos (`0n != null`) e vira `0` no corpo; provado em `client-api` (teste 53) e no parsing do servidor (`zero-e-valido-como-pre-condicao`). Nenhum `||`/falsy no caminho. Observação: o detalhe real sempre traz `expected_amount_cents` (`client-api.js:601` exige não nulo; servidor em `cash_session_http.go:190`), então o ramo "desconhecido" é defensivo e não abre fechamento silencioso com o servidor de hoje.

**3) `approval_id` — procede.** `client-api.js:638-643` põe `approval_id` **ou** `expected_amount_cents`, nunca os dois; o handler do servidor ignora o campo quando há `approval_id`. "Concluir fechamento" (`:687`) continua enviando só `approvalId` e o teste 561-606 (APPROVAL_NOT_GRANTED → nova contagem → novo pedido) segue verde.

**4) 409 `CASH_EXPECTED_CHANGED` — procede.** `:484-494` lê `details.expected_amount_cents` (envelope cru do servidor, `client-api.js:61`), atualiza `updatedExpected` (o formulário e o `confirm` passam a mostrar o esperado novo), recalcula a diferença, volta ao `confirm`, **rotaciona a chave** e mostra mensagem própria (não cai no genérico). O reteste prova a cadeia 100,00 → −40,00 → 409 → 105,00/−45,00 → segundo envio com 10500 e a contagem digitada intacta (6000n). O segundo envio é novo `POST`: nada foi gravado na recusa (parecer do Go, itens 1 e 3).

**5) Interações — procede.** `cashCloseApproval` (tolerância) é avaliado antes do bloco novo e continua levando ao estado `approval` (teste 508-535); `APPROVAL_NOT_GRANTED` fica no ramo com `approval_id`; o recibo pós-200 continua sendo defesa e o teste de "diferença persistida diferente" passa (`changedDuringWrite`). O `sending`/`finally` continuam liberando o botão.

**6) Testes reais — procede.** M1–M4 falham de verdade (tabela acima). Faltou cobrir a rotação da chave (M5 passa) — W1.

**7) Guia v6 e índice 35 — procede, com dois ajustes de texto.** O guia diz "com diferença prevista de zero, envia direto; se houver diferença, abre o passo de confirmação", o `confirm` fala em "reapresenta o novo esperado e a nova diferença" e a tabela de erros ganhou `CASH_EXPECTED_CHANGED` com a instrução certa; `dist/help-33421452d641` traz `indexVersion 35`, `version 6`, `updatedAt 2026-12-12`. i18n: só os dois textos de `finance.dialog.expected_changed` mudaram, presentes em pt-BR e es-419, sem chave nova e sem chave crua (o par `finance.pt-BR`/`finance.es-419` tem assimetria estrutural antiga: pt-BR é fatiado por módulo).

**8) Escopo — procede.** 8 arquivos, todos web/docs; `package.json` intocado; orçamentos com folga (financeiro 5.099 B, CSS 1.965 B); CSP do Select idêntico ao publicado, então **Caddy não muda**; goose 75, sem migração.

## Ressalvas (nenhuma bloqueante)

| # | Severidade | Item | Ação |
| --- | --- | --- | --- |
| W1 | baixa (teste) | A rotação da `Idempotency-Key` no 409 não é assertada; remover `setIdempotencyKey` (`:490`) deixa a suíte verde | 1 asserção `not.toBe(k1)` no teste do 409. Não é defeito: a recusa não grava chave e reusar é aceito (provado no parecer do Go) — é proteção para o futuro |
| W2 | baixa (doc) | `docs/userguide/caixa-sessoes-e-conciliacao.md` (v1) tem a tabela de erros do caixa e **não** lista `CASH_EXPECTED_CHANGED`, como o parecer do Go (W2) pediu | uma linha na tabela do módulo |
| W3 | baixa (doc) | Guia v6, linha 64: "Repetir o envio reusa a mesma chave" — no caminho do 409 a chave é **nova** | qualificar: "repetir sem mudar os valores" |
| W4 | baixa (robustez) | `toCents(details.expected_amount_cents)` (`:485`) lança com fração/texto e roda dentro do `catch`; a rejeição não é tratada e o modal fica no `confirm` sem mensagem | ler com `try/catch` (ou helper que devolve `null`). Servidor manda inteiro hoje |

## Publicação — ordem e checklist

1. **Merge + push** de `b6c3d20` e `b30c585` (fast-forward; `main` = `origin`). O Go de `b6c3d20` já foi liberado pelo parecer anterior.
2. **Imagem da API a partir de `b30c585`** (Go novo + catálogo v35). Conferir **dentro da imagem**: `indexVersion=35`, 34 páginas, `erp-financeiro-caixa-fechar` v6.
3. **Raiz clássica: republicar.** `client-api.js` mudou (32.506 B `b160154a…` → **32.675 B sha256 `219334ec2baf8b8f6713c6e866522ec5098de70db1ebf5ab191db82e5dca1306`**). `web-classicos.sh pack b30c585 …`, `publish`, `verify`. **Sem isso o app continua chamando o `closeCashSession` antigo, que descarta `expectedAmountCents` em silêncio — a fatia morre no hml exatamente como em pK2PIlMh.** O app carrega `/client-api.js` como script clássico (`index.html.template:19`).
4. **Web:** `web-cutover.sh publish` com o `dist` novo (`app-E4AP6IAN.js`); `app.previous` = `M75NDVUI`.
5. **Ordem:** API → clássicos/web. Web antes da API = **400 `VALIDATION_ERROR` em todo fechamento** (`DisallowUnknownFields` + struct antigo). Caddy não muda; nenhuma migração.
6. **Verificar na borda:** `/client-api.js` 200 com 32.675 B e hash acima; `/version` do 18098; entry nova; help com sessão em 35; 0 resposta 5xx.

## O que só o hml prova — NEEDS EVIDENCE

- **NEEDS EVIDENCE (Testador de Homologação):** cenário de duas abas — confirmar −R$40, mudar o caixa na outra aba, receber o 409, ver o esperado novo e −R$45 e reconfirmar; a sessão fecha uma única vez, com o valor confirmado. É o único jeito de provar a fatia ponta a ponta.
- **NEEDS EVIDENCE (publicação):** `/client-api.js` servido é o de `b30c585` (32.675 B / `219334ec…`); 409 atravessando Caddy com `details` e `traceId` intactos; catálogo v35/v6 servido com sessão; goose 75; relay/legado fechando sem o campo (200, caminho anterior).
- **NEEDS EVIDENCE (Líder):** confirmar que a imagem publicada sai de `b30c585` e não de `b6c3d20`, senão o hml fica com o guia v5 e índice 34 enquanto o web espera v6/35.

## Estado

- Parecer em `docs/qa/78nd6dma-web-b30c585-parecer.md`, **sem commit**.
- Árvore rastreada intacta; 13 untracked em `docs/qa` (12 antigos — 4 PNGs e 8 pareceres, incluindo o do Go de hoje) mais este parecer.
- Nada alterado no código; as mutações foram revertidas com `git checkout --`.
