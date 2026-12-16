# Parecer — PR #252: pedido de aprovação ao fechar caixa com diferença (ab15cc9)

Data: 2026-12-10 · Cartão Trello k1vPQQ4I (MÉDIO) · branch `fix/cash-close-approval`, base `main` 53d5cfe · Revisor: Analista de Sistemas.
Escopo: somente leitura e reexecução local (sem merge, sem commit de código, sem deploy). Gate de testes: local (decisão de 06/12); CI do GitHub não considerada.

## Veredito: APROVADO COM RESSALVAS — merge liberado

Nenhum P1/P2. A única ressalva relevante é um teste que não cobre a guarda anti-duplo-envio (P3, guarda inalcançável hoje).

## Evidências de execução local (após `npm ci`, 378 pacotes)

| Item | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | 137/137 |
| `npm test` no app | 62 node + 260 Vitest (26 arquivos), 0 falhas (inclui `check-ui-imports`) |
| `npm run build` + gate de bundle | OK: financeiro 88,6/90,0 (folga 1,4); home-app 40,7/41,0; app 29,9/30,0; CSS 9,0/11,0 |
| `npm run help:check` | HELP_OK: 31 páginas |
| Árvore após testes/build | limpa (só os dois pareceres QA não rastreados, anteriores) |

## Mutações (aplicadas e revertidas com `git checkout`; árvore conferida limpa)

| # | Mutação | Resultado |
|---|---|---|
| M1 | `cashCloseApproval` aceita CASH_TOLERANCE_EXCEEDED sem `approval_id` | PEGA: 2 testes falham (cash-rules e cash-sessions "409 sem pedido continua erro") |
| M2 | client-api volta a preservar `approvalId` só em APPROVAL_REQUIRED | PEGA: 1 teste falha em `client-api.test.mjs` (59/60). Vitest não pega (esperado: usa o erro já montado) |
| M3 | Remove o ramo `cashCloseApproval` do catch do diálogo (volta a erro) | PEGA: teste "409 de tolerância: informa o pedido…" falha |
| M4 | Remove a guarda `if (step === "approval") return` em `submit` | NÃO PEGA (44/44, 60/60) — ver P3-1 |

## Verificações pedidas

1. **Contrato Go**: `cash_session_http.go:80-87` responde 409 com `code=CASH_TOLERANCE_EXCEEDED`, `approval_id` no topo e `details` = `cashSessionProductionResponse(item)`, que inclui `difference_amount_cents` (linha 268). O parser lê exatamente esses campos. Fato comprovado por leitura; o fluxo contra a API real não foi exercido (ver "Não provado").
2. **client-api.js**: `approvalId` é preservado sempre que `payload.approval_id` é string não vazia. Outros consumidores: `SettlementDialog.jsx:67` exige `code === "APPROVAL_REQUIRED" && approvalId`; `TitleDetail.jsx` só exibe o id recebido. Nenhum ramo passa a disparar por 409 diferente. Efeito colateral: nenhum encontrado.
3. **`cashCloseApproval`**: só aceita código CASH_TOLERANCE_EXCEEDED **e** id string não vazio (com `trim`); 409 sem id continua erro (testado, M1). Diferença: aceita número seguro ou string inteira em `details.difference_amount_cents`, converte para BigInt; sem valor, cai na diferença local (`previewDifference`) e, se ausente, no texto "plain" sem valor.
4. **i18n**: finance pt-BR 240 = es-419 240 chaves, sem chaves faltantes nem sobrando; as 5 novas (`finance.dialog.approval_*`) existem nos dois idiomas, sem placeholders divergentes. Texto es-419 coerente ("Solicitud de aprobación creada", "Ir a Aprobaciones").
5. **Link e duplo POST**: o link é `#/m/financeiro/aprovacoes?id=<encodeURIComponent(id)>`, idêntico ao `detailLink` da fila (`ApprovalQueue.jsx:37`), que lê `?id=` (linhas 45-47). Após o 409 o passo vira "approval": o formulário (inputs) e o botão de envio somem, o rodapé só tem "Fechar"; `saving` volta a falso mas não há botão que reenvie. O 409 não chama `onClosed` (sessão segue aberta, coerente com o texto). Teste cobre o fluxo e afirma um único POST (conforme relatado; conferido pela suíte verde e por M3).

## Lacunas

- **P3-1** Guarda `if (step === "approval") return` em `submit` sem teste e hoje inalcançável (no passo "approval" não há input focável nem botão submit). É defesa em profundidade; ou testar disparando `submit` no form, ou remover. Não bloqueia.
- **P3-2** Reabrir o diálogo na mesma sessão com pedido pendente cria nova tentativa de fechamento (nova idempotency key) e, portanto, possivelmente novo pedido de aprovação; a tela não consulta pedido pendente existente. Depende do comportamento do serviço (`ApprovalID` no payload existe no handler, mas o front não o envia). Pendência de requisito, não regressão: confirmar com o Engenheiro Go se o serviço reaproveita pedido aberto.
- **P3-3** Cenário sem `details.difference_amount_cents` e sem valor local usa texto genérico; coberto por design, não por teste dedicado (não verificado).

## Não provado

- Fluxo ponta a ponta em hml/API real (409 real, link abrindo a fila com o pedido). Sugestão de reteste pelo Testador de Homologação após publicação.
- Comportamento do serviço Go para repetição do fechamento com pedido já aberto (P3-2); testes Go não foram executados nesta revisão (mudança é só web).

NEEDS EVIDENCE (opcional): reteste em hml do fechamento de caixa com diferença acima da tolerância (pt-BR e es-419), confirmando um único pedido criado e o link `?id=`.
