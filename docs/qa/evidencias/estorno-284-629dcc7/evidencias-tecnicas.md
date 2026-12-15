# Evidências técnicas — F2-3 (#284) Estorno auditado de baixa em hml (API 629dcc7 / web app-HKBHQM5O.js)

Data: 15/12/2026 (horários em America/Fortaleza; UTC em RFC 3339 quando indicado) · Ambiente: https://hml.amparius.com · Ajuda índice **45**, 37 páginas; guias `erp-financeiro-pagamentos` **v4** e `erp-financeiro-estorno-baixa` **v2**.
Medições por PerformanceResourceTiming e chamadas `fetch` autenticadas. Nenhum token/senha reproduzido.

## Versões, assets e CSP

- entry **`./dist/app-HKBHQM5O.js`**; `/dist/app-HKBHQM5O.js` 200 `text/javascript; charset=utf-8` 16.033 B; `/dist/PaymentReversalDialog-H3UKLDCK.js` 200 5.033 B; `/client-api.js` 200 34.872 B.
- CSP de `/`: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- `/v1/help/index` com token: 200, `X-Help-Index-Version: 45`, `indexVersion: 45`, 37 páginas.
- `/v1/help/erp-financeiro-pagamentos?locale=pt-BR`: 200, v4, "Consultar pagamentos", "Versão 4 · 2026-12-14".
- `/v1/help/erp-financeiro-estorno-baixa?locale=pt-BR`: 200 (240 ms), v2, "Estornar uma baixa", "Versão 2 · 2026-12-14", "Conteúdo de ajuda · versão 2"; aberto pelo botão "Ajuda sobre estorno" dentro do diálogo, hash `#/ajuda/erp-financeiro-estorno-baixa`; ao fechar voltou a `#/m/financeiro/pagamentos?id=01a277b6-04d8-76c0-88ec-c3677e179eef` com o diálogo aberto.

## Permissões

- Owner `ronaldo@amparius.com`: `effectivePermissions` contém `finance:reverse_payment` (além de read/write etc.). Detalhe do pagamento recente `01a277b5-f4f4-7d94-8865-7a352f4a5b21` mostra botão **Estornar baixa**.
- Operador `operador.qa265.1412@example.com`: `effectivePermissions = ["context:read","finance:approve_payment","finance:read","finance:write"]` — **sem** `finance:reverse_payment`.
  - UI: detalhe de `01a277bd-9cb1-7a53-aa94-005a9f943553` (não estornado, R$ 90,00) mostra Situação "Registrado" e vai direto para "Composição da baixa"; botões da tela: abas, "?" e "Aplicar filtros"; **sem** "Estornar baixa".
  - API: `POST /v1/finance/payments/01a277bd-9cb1-7a53-aa94-005a9f943553/reversal` com token do operador → **403 `PERMISSION_DENIED`** ("permissão insuficiente").

## Diálogo, validação, offline e foco (T1)

Pagamento `01a277b5-f4f4-7d94-8865-7a352f4a5b21` (título `01a277b5-f208-78c5-8874-06f9ad55ef4c`, parcela `01a277b5-f20c-74bd-8019-7b6fb980b592`, R$ 350,00, Pix, Entrada, 15/12/2026 00:19, composição settlement completa). Ao abrir "Estornar baixa":

- chunk dinâmico `PaymentReversalDialog-H3UKLDCK.js` 200 (116 ms, 5.333 B); foco inicial no `<select>` Motivo.
- Diálogo: "Estornar baixa"; explicação "O estorno é integral. O principal restaurado volta ao saldo da parcela e do título. O servidor recalcula os saldos e as situações."; Valor R$ 350,00; Principal a restaurar R$ 350,00; Saldo estimado do título após o estorno R$ 350,00; Situação estimada do título após o estorno **Em aberto**; Saldo estimado da parcela após o estorno R$ 350,00; Situação estimada da parcela após o estorno **Em aberto**; Motivo (7 opções: Duplicidade, Valor incorreto, Forma de pagamento incorreta, Conta incorreta, Erro operacional, Solicitação do cliente, Outro); Nota opcional (até 500 caracteres); Cancelar; Confirmar estorno; Ajuda sobre estorno.
- Sem motivo: Confirmar desabilitado (`disabled=true`).
- Nota com 501 `x`: `aria-invalid="true"`, alerta "Revise o motivo e o limite de 500 caracteres da nota.", Confirmar desabilitado; nota válida de 61 caracteres: alerta some, `aria-invalid="false"`, Confirmar habilitado.
- Offline (`navigator.onLine=false` + evento `offline`): status "Conecte-se à internet para estornar a baixa." e "Estimativa de saldo e situação indisponível. Se confirmar, o servidor validará o estorno e calculará o resultado."; Confirmar desabilitado. Online de novo: "Consultando os saldos para estimar o efeito do estorno." e depois volta à estimativa; Confirmar habilitado.
- Esc: fecha sem POST (`/reversal` requests = 0); foco volta ao botão "Estornar baixa".
- Ajuda pelo diálogo: descrita acima; fechar restaura diálogo e URL.

## Execução feliz (T1)

- Motivo `Duplicidade`; nota `Cobranca em duplicidade confirmada com o comprovante - QA 284`; clique em "Confirmar estorno".
- `POST /v1/finance/payments/01a277b5-f4f4-7d94-8865-7a352f4a5b21/reversal` → **201** (364 ms, 890 B).
- Sem reload: diálogo fecha; foco vai para H2 "Detalhe do pagamento"; Situação passa a **"Estornado 15/12/2026, 00:20 · Duplicidade"**; botão "Estornar baixa" desaparece; composição original preservada (Baixa `01a277b5-f4fb-7c4c-b7d8-c7ab04f1c265`, Valor R$ 350,00, Principal anterior R$ 350,00, Principal restante R$ 0,00, Principal pago R$ 350,00, Total devido R$ 350,00). Refreshes: `GET /payments/{id}` 200 163 ms/1.454 B, `GET /titles/{id}` 200 265 ms, `GET /titles/{id}/installments` 200 270 ms.
- API após: pagamento `reversed:true`; `reversal = {principal_restored_cents:35000, reason_code:"duplicidade", reversal_id:"01a277b7-b448-7a77-bbbc-f08b79718cef", reversed_at:"2026-12-15T03:20:57.640478Z", reversed_cents:35000}`; sem `note` (busca por "comprovante" em `GET /payments/{id}` = false).
- Título/parcela: `status:"open"`, `paid_cents:0`, `balance_cents:35000` (antes Pago/saldo 0).
- Lista (filtro Data inicial 15/12/2026, 6 linhas): linha R$ 350,00 passou a **Estornado**; voltar restaurou foco no link de origem e filtro preservado.
- Histórico do título (`#/m/financeiro/contas-a-receber?id=01a277b5-f208-78c5-8874-06f9ad55ef4c`): "Título ... Em aberto; Pago R$ 0,00; Saldo R$ 350,00; parcela Em aberto"; Histórico mantém a linha "15/12/2026, 00:19 / **Estornado 15/12/2026, 00:20 · Duplicidade** / 1 / R$ 350,00 / Pix / QA284 integral".
- Repetição API com chave nova `QA-284-T1-reversal-repeat` motivo `erro_operacional` → **409 `REVERSAL_ALREADY_EXISTS`** ("pagamento já estornado").

## LIFO e múltiplas baixas (T2)

Título `01a277b5-f69a-72ef-910b-39a2bb6400dd` ("Plano funerario particular - QA 284 LIFO"), 2 parcelas R$ 500,00; parcela 1 `01a277b5-f69c-7edd-9929-17a90e2c904e`; pagamentos:
- payA `01a277b5-f937-7b2b-b379-b66798b8735f` R$ 200,00 (Pix, QA284 parcial 200) — anterior;
- payB `01a277b5-fb3a-7769-b37f-3b8eec86bee4` R$ 300,00 (Pix, QA284 complemento 300) — mais recente.

1. Abrir payA e tentar estornar: prévia estima título saldo R$ 700,00 situação **Parcial**, parcela saldo R$ 200,00 situação **Parcial**; motivo `Valor incorreto`; `POST .../f937.../reversal` → **409** (253 ms); alerta "Estorne primeiro a baixa mais recente da parcela."; diálogo permanece aberto.
2. Estornar payB pela UI (motivo `Valor incorreto`, nota `Complemento lancado em duplicidade - QA 284`) → **201** (285 ms); selo "Estornado 15/12/2026, 00:23 · Valor incorreto". API: título `partially_paid`, paid 20000, balance 80000; parcela 1 `partially_paid`, paid 20000, balance 30000; parcela 2 `open` 0/50000.
3. Estornar payA pela UI (motivo `Erro operacional`) → **201**; prévia mostrava título saldo R$ 1.000,00 **Em aberto**; API final: título `open`, paid 0, balance 100000; parcela 1 `open`, paid 0, balance 50000; parcela 2 `open` 0/50000.

## Retry após falha 503 (T3 — Contas a pagar)

Título `01a277b5-fd8d-7c4b-b315-0b8f5871ce1e` ("Compra de urnas - QA 284 AP", R$ 600,00), parcela `01a277b5-fd8f-7123-bf9c-3b7009278bde`; pagamento `01a277b6-257e-788f-80b3-80dbcf384156` (Pix, Saída, R$ 600,00; baixa exigiu aprovação `01a277b6-0013-79e5-8cc6-f5a6b90a1aec`).

- Método de estorno do cliente substituído na página: 1ª chamada rejeitada com `status=503` antes da rede; motivo `Erro operacional`, nota `Teste de retry 503 QA 284`.
- UI: alerta "O Financeiro está temporariamente indisponível. Tente novamente."; diálogo aberto, Confirmar habilitado.
- 2ª chamada (retry) → corpo idêntico `{"reason_code":"erro_operacional","note":"Teste de retry 503 QA 284"}` e mesma chave `dad4f16d-2635-4e77-af71-7a79ce103b94`; `POST /reversal` **201** (511 ms); selo "Estornado 15/12/2026, 00:25 · Erro operacional".
- API/UI do título a pagar: título `open`, paid 0, balance 60000; parcela `open`, paid 0, balance 60000; histórico do título mantém a baixa com selo "Estornado 15/12/2026, 00:25 · Erro operacional"; aprovação continua consumida.

## Caixa aberto (T4) e Caixa fechado (T5)

Sessão aberta `01a2759c-4953-747a-9537-a77fd875f6c4` (ponto DEMO-38a837ca, operadora Ronaldo Davi).
- Antes: após pagamento em dinheiro T4 (`01a277b6-04d8-76c0-88ec-c3677e179eef`, título `01a277b6-0208-78fc-887e-16e3a7fb4cac`, R$ 120,00, ref. QA284 caixa): `expected_amount_cents:117000`, `payments_by_method_cents:{cash:107000}`, `movements:0`. UI Caixa → Abertas → Detalhe: "Baixas em dinheiro R$ 1.070,00 / Esperado R$ 1.170,00".
- Estorno T4 pela UI (motivo Erro operacional, nota `Estorno de recebimento em especie QA 284`) → **201** (266 ms); selo "Estornado 15/12/2026, 00:25 · Erro operacional".
- Sem recarregar a página, ao ir à aba Caixa/sessões → Abertas → Detalhe: "Baixas em dinheiro **R$ 950,00** / Esperado **R$ 1.050,00**"; GETs da sessão 180/263/323 ms; movimentos continuam "Nenhum movimento registrado nesta sessão." (0 cash_movement).
- Sessão fechada: criado T5 (`01a277bc-9839-73d4-b3ae-78e27cb72626`, título `01a277bc-949b-7aa7-bbe8-deaa63eac562`, R$ 80,00 em dinheiro em 15/12/2026 00:26); sessão fechada via `POST /close` com contado 113000 e esperado 113000 → 200, `closed_at:2026-12-15T03:26:19.160122Z`, snapshot `expected 113000 / counted 113000 / difference 0`, cash 103000. Após estorno T5 pela UI → **201**: sessão permanece `closed`, `expected 113000`, `counted 113000`, `difference 0`, mesmo `closed_at`; `payments_by_method_cents.cash` passou a 95000; `cash-movements` 0. Selo "Estornado 15/12/2026, 00:26 · Erro operacional".

## Bloqueio por lote ativo e retomada (T8 — API)

- Nova sessão `01a277c0-45e4-7afb-8808-d2231aa07afa` aberta (201), pagamento T8 `01a277c0-4a5d-7e65-9958-d8204c9acb20` R$ 50,00 em dinheiro (título `01a277c0-47e5-7869-9180-af671ae1b065`), sessão fechada (200, counted/expected 5000, diff 0).
- Lote draft criado `01a277c0-4e72-79ea-a6c2-35159e274aff` (201, item com a sessão, `released_at:null`).
- `POST /payments/01a277c0-4a5d.../reversal` → **409 `REVERSAL_CASH_SESSION_IN_BATCH`** ("sessão de caixa em lote de conferência ativo").
- Lote cancelado (`POST /cash-batches/{id}/cancel` expected_version 2) → 200 `cancelled`; repetido o estorno (outra chave) → **201** `reversal_id 01a277c0-5510-780e-8430-7ddc490393ae`; sessão final `closed`, expected 5000, counted 5000, diff 0, cash 0.

## Idempotência e nota (T7 — API)

Pagamento `01a277bd-a146-7a29-9587-a93651636e18` (R$ 70,00, título `01a277bd-9eef-77e5-b31e-ea069b7ea8aa`).
- `POST /reversal` chave `QA-284-T7-rev-1`, corpo `{"reason_code":"duplicidade","note":"QA284NOTA unica apenas na tabela"}` → **201**, `reversal_id:01a277bd-c32d-7115-a671-21a89ade9f15`; chaves da resposta: `installment_id, interest_reversed_cents, payment_amount_reversed_cents, payment_id, penalty_reversed_cents, principal_after_cents, principal_before_cents, principal_restored_cents, principal_reversed_cents, reason_code, reversal_id, reversed_at, reversed_by, settlement_id, written_off_reversed_cents`; nenhuma ocorrência de "QA284NOTA" no corpo.
- Mesma chave + mesmo corpo → **201** mesmo `reversal_id`; sem nota.
- Mesma chave + corpo diferente (`reason_code:"outro"`, nota diferente) → **409 `IDEMPOTENCY_CONFLICT`** ("Idempotency-Key já usada com corpo diferente").
- `GET /payments/{id}`: `reversed:true`, `reversal:{principal_restored_cents:7000, reason_code:"duplicidade", reversal_id:..., reversed_at:"2026-12-15T03:27:34.675252Z", reversed_cents:7000}`; sem nota.
- Limite da nota (runas): `note` com 500 `á` → **201** (T6, reversal `01a277bf-a8b6-7d37-a672-c02921984857`); 501 `á` → **400 `VALIDATION_ERROR`** ("reason_code inválido ou note excede 500 caracteres").

## Outras validações e erros de API

- Sem token `POST /v1/finance/payments/{id}/reversal` → **401 `AUTHENTICATION_REQUIRED`** ("credencial inválida").
- Sem `Idempotency-Key` → **400 `VALIDATION_ERROR`** ("Idempotency-Key inválida").
- `reason_code` vazio/inválido (`""`, `"invalido"`) ou nota > 500 → **400 `VALIDATION_ERROR`** ("reason_code inválido ou note excede 500 caracteres").
- UUID inexistente `00000000-0000-7000-8000-000000000000` → **404 `FINANCE_REFERENCE_NOT_FOUND`** ("pagamento não encontrado").

## Estados de UI (T6 — simulados interceptando `reversePayment` no cliente)

Pagamento T6 `01a277bd-9cb1-7a53-aa94-005a9f943553` (R$ 90,00), diálogo aberto, motivo selecionado:
- 401 → "Sua sessão expirou. Entre novamente."
- 403 → "Você não tem permissão para estornar esta baixa."
- 404 → "Pagamento indisponível para estorno."
- 409 `FINANCE_CONFLICT` → "A situação da baixa mudou. Confira o pagamento e tente novamente."
- 503 `FINANCE_UNAVAILABLE` → "O Financeiro está temporariamente indisponível. Tente novamente."
Após os cenários, cancelado e conferido no servidor: `reversed:false`, `reversal:null` (T6 só foi estornado depois no teste de limite de nota via API).

## Legado sem settlement (limitação conhecida)

Título `b511f1d9-ed62-e691-c47c-565f86928e7d` ("Titulo ficticio de demonstracao #30", baixa legada `85aad5fe-0d1c-0a44-2e65-4bed1e78cef2` de R$ 4.204,10): detalhe mostra "Pago R$ 4.204,10 / Saldo R$ 0,00 / parcela Pago" e, no Histórico de baixas, **"Nenhuma baixa registrada ainda"** — a baixa legada não aparece no histórico do título (limitação conhecida/documentada no guia de Pagamentos v4 e no guia de Estorno v2). Não estornei pagamento legado pré-existente para não alterar dados de demonstração.

## Janela final — console/CSP/erros

Recarga em Pagamentos (owner), filtro Data inicial 15/12/2026, abrir/voltar detalhe e alternar Caixa/sessões, Aprovações, Parcelas, Contas a pagar, Contas a receber e Pagamentos:
- `errors: []` (sem error, unhandledRejection, violação CSP ou console.error);
- 13 chamadas `/v1/`, todas **200**, 0 4xx/5xx/429; mais lentas: `/v1/finance/payments` 370 ms (98.360 B), auth refresh 329 ms, visible-modules 319 ms, companies 311 ms, ui-preference 310 ms, `/titles?limit=10` 189 ms;
- entry `./dist/app-HKBHQM5O.js`; CSP presente; assets 200 com `text/javascript`.

## Dados de teste criados/alterados (permanecem em hml)

- T1 AR `01a277b5-f208-78c5-8874-06f9ad55ef4c` (R$ 350,00) / pagamento `01a277b5-f4f4-7d94-8865-7a352f4a5b21` — estornado (Duplicidade).
- T2 AR `01a277b5-f69a-72ef-910b-39a2bb6400dd` (R$ 1.000,00 em 2× R$ 500,00) — pagamentos `01a277b5-f937-7b2b-b379-b66798b8735f` (R$ 200) e `01a277b5-fb3a-7769-b37f-3b8eec86bee4` (R$ 300) estornados; título/parcelas voltaram a Em aberto.
- T3 AP `01a277b5-fd8d-7c4b-b315-0b8f5871ce1e` (R$ 600,00) / pagamento `01a277b6-257e-788f-80b3-80dbcf384156` — estornado (Erro operacional), com aprovação `01a277b6-0013-79e5-8cc6-f5a6b90a1aec` consumida.
- T4 AR `01a277b6-0208-78fc-887e-16e3a7fb4cac` (R$ 120,00) / pagamento `01a277b6-04d8-76c0-88ec-c3677e179eef` (Dinheiro, sessão `01a2759c…`) — estornado.
- T5 AR `01a277bc-949b-7aa7-bbe8-deaa63eac562` (R$ 80,00) / pagamento `01a277bc-9839-73d4-b3ae-78e27cb72626` (Dinheiro) — estornado; **sessão `01a2759c-4953-747a-9537-a77fd875f6c4` fechada** em 15/12/2026 00:26 (esperado=contado R$ 1.130,00, diferença 0; após estornos `cash` líquido R$ 950,00).
- T6 AR `01a277bd-9954-75fb-954f-d8011dabb083` (R$ 90,00) / pagamento `01a277bd-9cb1-7a53-aa94-005a9f943553` — estornado (motivo Outro, nota 500 caracteres) no teste de limite.
- T7 AR `01a277bd-9eef-77e5-b31e-ea069b7ea8aa` (R$ 70,00) / pagamento `01a277bd-a146-7a29-9587-a93651636e18` — estornado (Duplicidade) no teste de idempotência.
- T8 AR `01a277c0-47e5-7869-9180-af671ae1b065` (R$ 50,00) / pagamento `01a277c0-4a5d-7e65-9958-d8204c9acb20` — estornado após cancelar o lote `01a277c0-4e72-79ea-a6c2-35159e274aff`; sessão `01a277c0-45e4-7afb-8808-d2231aa07afa` fechada (esperado=contado R$ 50,00).
- Nenhum pagamento/título pré-existente de demonstração foi alterado; nenhum dado foi apagado.
