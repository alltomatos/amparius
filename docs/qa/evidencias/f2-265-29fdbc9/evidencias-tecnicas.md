# Evidências técnicas — F2 fatia 1 (#265) em hml (API 29fdbc9 / web app-V2QGQE3N.js)

Data: 14/12/2026 · Ambiente: https://hml.amparius.com · Ajuda índice 40.
Capturas de rede via PerformanceResourceTiming no navegador autenticado (status, duração, bytes) e chamadas fetch autenticadas para sondar o contrato. Nenhum token é reproduzido aqui.

## Versões e assets

- `scripts`: `./config.js`, `./client-api.js`, `./auth-catalog.js`, `./auth-session.js`, `./company-switch.js`, `./bfcache-reload.js`, `./dist/app-V2QGQE3N.js`.
- `GET /` 200; CSP presente: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- `/dist/app-V2QGQE3N.js` 200 `text/javascript; charset=utf-8` 16.033 B.
- `/dist/financeiro-YOKDIIJJ.js` 200 `text/javascript; charset=utf-8` 49.824 B.
- `/client-api.js` 200 `text/javascript; charset=utf-8` 33.424 B.
- `/v1/help/index?locale=pt-BR` 200, `X-Help-Index-Version: 40`, `indexVersion: 40`, 35 páginas.
- `/v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR` 200, `X-Help-Index-Version: 40`, `helpId=erp-financeiro-contas-a-pagar`, `version=6`, título "Contas a pagar: lista, detalhe, nova conta e retomada"; 8 seções (Propósito, Quando usar, Campos, Ações, Estados, Erros, Permissões, Telas relacionadas).

## Fluxo principal — retomada Pix (solicitante owner)

Título `01a24d63-15f8-7229-ae74-959319fb0c28` ("Reteste 197 AP acima teto"), parcela `01a24d63-15fa-7286-b318-064ef0e6e322`, aprovação `01a24d68-e4e5-7017-b76e-82d562374796`, valor fixado 80.000 centavos.

- Bloco antes: "Parcela 1 · Valor fixado na aprovação: R$ 800,00"; "Status: Aprovada · Aprovação ainda não consumida"; link "Ver pedido de aprovação"; botão "Retomar baixa".
- Diálogo "Retomar baixa": Pix, referência `QA-265 retomada AP 800`, data local 14/12/2026 17:45 (Fortaleza) → `paid_at=2026-12-14T20:45:00.000Z` na consulta.
- `GET .../settlement-preview?payment_amount_cents=80000&paid_at=2026-12-14T20%3A45%3A00.000Z` → **200** (225 ms, 838 B). Composição: Principal em aberto R$ 800,00; Multa R$ 0,00; Juros R$ 0,00; Desconto R$ 0,00; Total devido R$ 800,00; Dias de atraso 0. Confirmar habilitado.
- `POST /v1/finance/payments` → **201** (376 ms, 664 B).
- Pós-sucesso: "Baixa registrada"; título **Pago**, Pago R$ 800,00, Saldo R$ 0,00; parcela **Pago** (R$ 800,00 / R$ 0,00), botão "Baixar parcela" desabilitado com "Parcela sem saldo"; bloco "Status: Aprovada · Aprovação consumida" sem "Retomar baixa"; histórico 1 linha: 14/12/2026, 17:45, Parcela 1, R$ 800,00, juros/multa/desconto R$ 0,00, Pix, referência `QA-265 retomada AP 800`.
- Recarga (F5): `GET /v1/auth/refresh` 200 (319 ms); title 200 (198 ms); installments 200 (142 ms); settlements 200 (250 ms); approvals 200 (236 ms). Texto permaneceu "Pago / Aprovação consumida".
- Nova aba digitada para a mesma URL: sessão ativa, mesmo estado (sem login), "Aprovação consumida".
- Reuso via API com nova chave `QA-265-29fdbc9-reuse-1`: `POST /v1/finance/payments` com `approval_id=01a24d68-e4e5-7017-b76e-82d562374796` → **409** `APPROVAL_ALREADY_USED`, mensagem "aprovação já utilizada em outra baixa".

## Data alterada + prévia (título 01a24d8d)

Título `01a24d8d-f8b5-79fa-aa4a-c6bc468a9e62` ("Reteste 200 AP aprovacao persistente"), parcela `01a24d8d-f8ba-7db2-910f-fb1206370fa9`, aprovação `01a24d8e-55da-7bf1-aa16-4268ca40abfb`, valor 80.000 centavos.

- Data 16/12/2026 09:30 local → `GET preview?payment_amount_cents=80000&paid_at=2026-12-16T12%3A30%3A00.000Z` **200** (148 ms); composição R$ 800,00; Confirmar habilitado.
- Alterada para 17/12/2026 11:15 local:
  - aos 60 ms e 360 ms: composição anterior ausente, texto "Calculando a composição da baixa…", Confirmar `disabled=true`;
  - resposta `GET preview?payment_amount_cents=80000&paid_at=2026-12-17T14%3A15%3A00.000Z` **200** (142 ms); composição R$ 800,00; Confirmar `disabled=false`.
- Simulação de 503 no cliente (método de baixa do app substituído temporariamente na página; primeira chamada rejeitada com `status=503` antes de ir à rede):
  - mensagem: "Não foi possível confirmar se a baixa foi registrada. Tente novamente neste formulário para repetir a mesma solicitação."; campos bloqueados; botão Confirmar disponível.
  - 1ª chamada (simulada): `{installment_id: 01a24d8d-f8ba-7db2-910f-fb1206370fa9, amount_cents: "80000", method: "pix", paid_at: "2026-12-17T14:15:00.000Z", approval_id: 01a24d8e-55da-7bf1-aa16-4268ca40abfb}`, chave `d7fbfbf5-00a0-4d55-8590-32ae1f3267bb`.
  - repetição: mesmo corpo (inclusive `paid_at` e `approval_id`) e mesma chave; `POST /v1/finance/payments` real **201** (299 ms).
  - Página: "Baixa registrada", título **Pago**, histórico 17/12/2026, 11:15, Pix, R$ 800,00; aprovação **consumida**.

## Prévia 409 e bloqueio de POST (título 01a2474b)

Título `01a2474b-b3cf-717e-809e-c5d48eca0204` ("DEMO-15e4dd8-e83bf7 alto", saldo R$ 4.995,00), parcela `01a2474b-b3d2-753b-b7ef-225b43cd4a1a`, aprovação `01a250d3-e481-7de2-ae79-978c1c5ba95b` (R$ 5.000,00, aprovada, não consumida).

- Diálogo Retomar baixa + Pix + data 15/12/2026 10:00 local → `GET preview?payment_amount_cents=500000&paid_at=2026-12-15T13%3A00%3A00.000Z` **409** (157 ms).
- Tela: "A parcela está sem saldo ou o saldo disponível não comporta o valor aprovado nesta data. Tentar novamente"; Confirmar `disabled=true`.
- Com foco no campo e Enter: contagem de requisições a `/v1/finance/payments` ficou 6→6 (nenhum POST); diálogo permaneceu aberto.
- API: `GET preview?payment_amount_cents=500000...` → 409 `FINANCE_CONFLICT` "valor pago excede o saldo devido da parcela"; `POST /v1/finance/payments` com a aprovação acima → 409 `FINANCE_CONFLICT`; lista de baixas continuou com 1 pagamento (o parcial de R$ 5,00); aprovação continuou `approved` / `consumed:false`.

## Outro operador (não solicitante)

Usuário criado pela UI `operador.qa265.1412@example.com` (id `01a2764f-db3e-7a41-b338-2173cbee8207`), grupos `DEMO Operador Financeiro 31c009c` (finance:write) + `DEMO Aprovador Fila 0712` (finance:read, finance:approve_payment, context:read), na Matriz. Criado via Cadastros > Usuários, ativado em `#/ativar-conta`.

- Abriu o título `01a24d8d-f8b5-79fa-aa4a-c6bc468a9e62`: vê o bloco "Pedido de aprovação 01a24d8e… / Aprovada · Aprovação ainda não consumida / Ver pedido de aprovação", **sem** botão "Retomar baixa".
- `POST /v1/finance/payments` com `approval_id=01a24d8e-55da-7bf1-aa16-4268ca40abfb` e chave nova → **403** `APPROVAL_REQUESTER_MISMATCH`, mensagem "somente quem solicitou a aprovação pode retomar a baixa com ela"; `GET settlements` 200 com 0 baixas.

## Parcela quitada / saldo zero

Título criado para teste `01a2764d-84f9-7e35-8cfe-3976f8f79359` ("QA 265 zero saldo - urna funeraria"), parcela `01a2764d-8503-7ecf-bf4e-51052dbd4b5a`, R$ 800,00.

- Duas solicitações com chaves distintas geraram dois pedidos pendentes: A `01a2764d-86f3-734a-bff6-eefa809e24db` e B `01a2764d-87b9-7c3a-a204-b55ad8198e86`; ambos aprovados pelo aprovador (200, `consumed:false`).
- Pagamento com A → **201** (`01a2764d-ecea-709f-bfa6-726e21c5a7b1`), parcela `paid`, `balance_cents:0`.
- `GET preview` com `payment_amount_cents=80000` e data → **409** `FINANCE_CONFLICT` "parcela sem saldo de principal para baixar".
- `POST /v1/finance/payments` com aprovação B e chave nova → **409** `FINANCE_CONFLICT` "parcela sem saldo de principal para baixar"; baixas do título = 1; aprovação B continuou `approved`, `consumed:false`.

## Dinheiro + Caixa / Contas a receber

Título `01a24c5c-0bcc-7fc2-aa5f-9149de86eb78` ("Reteste 195 AP acima teto exato b"), parcela `01a24c5c-0bd1-7e4a-808b-07b6ca7b265f`, aprovação `01a24c5c-20ac-7e69-8872-a6a84687816a` (R$ 800,00 aprovada não consumida, solicitante owner).

- Diálogo Retomar baixa: Dinheiro; data em branco (omitida); "Vincular à minha sessão de caixa aberta" marcado; sessão aberta `01a2759c-4953-747a-9537-a77fd875f6c4` (ponto DEMO-38a837ca, operador Ronaldo Davi). `GET /cash-sessions?status=open&limit=50` 200 (156 ms); `GET /cash-sessions/{id}` 200 (179 ms).
- `POST /v1/finance/payments` **201** (352 ms). Sucesso: "Baixa registrada"; título Pago; histórico 14/12/2026, 17:53, Dinheiro, Sessão de caixa `01a2759c`.
- Sessão antes: `expected_amount_cents=25000`, `payments_by_method_cents={cash:15000}`.
- Sessão depois: `expected_amount_cents=105000`, `payments_by_method_cents={cash:95000}`.
- Tela Caixa → Abertas → Detalhe: "Baixas em dinheiro R$ 950,00", "Esperado R$ 1.050,00" (antes 150/250 no parecer F1). Lista Abertas ainda mostra coluna Esperado `—` (achado já registrado na F1).
- `GET /v1/finance/cash-batches` → 200, 2 lotes (1 `cancelled` Filial, 1 `draft` Matriz); não há tela de lote para conferir inclusão/conferência.
- Contas a receber: aba abriu lista com `GET /v1/finance/titles?direction=receivable&limit=10` 200 (317 ms); detalhe de `0016e8c4-49d6-c647-27ad-f9da4766c323` ("Titulo ficticio de demonstracao #8") abriu com Valor total R$ 1.487,76, Pago R$ 595,10, Saldo R$ 892,66, parcela Parcialmente pago e "Baixar parcela"; sem bloco de aprovação de AP exibido.

## Navegação e ajuda

- Link "Ver pedido de aprovação" no detalhe AP de `01a24d63` → `#/m/financeiro/aprovacoes?id=01a24d68-e4e5-7017-b76e-82d562374796&titulo=01a24d63-15f8-7229-ae74-959319fb0c28&origem=contas-a-pagar`; detalhe mostra "Voltar ao título" que retorna a `#/m/financeiro/contas-a-pagar?id=01a24d63-15f8-7229-ae74-959319fb0c28` (título correto).
- Abrindo o mesmo pedido pela fila (sem `titulo`/`origem`): só há "Ir para Parcelas" e a frase "Repita a baixa manualmente na parcela com o mesmo valor." aparece mesmo com a aprovação já consumida.
- Ajuda "?" em Contas a pagar: `GET /v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR` 200 (233 ms), painel "Versão 6 · 2026-12-14", rodapé "Conteúdo de ajuda · versão 6".

## Janela final — console/CSP/erros

- Recarga no detalhe AP; navegação por Aprovações, Parcelas, Contas a receber, Caixa/sessões e Contas a pagar: `errors: []` (sem `error`, `unhandledrejection`, violação CSP ou `console.error` capturado).
- `perfCount=14` chamadas `/v1/`; nenhuma ≥400; mais lentas: `/v1/auth/refresh` 415 ms, approvals 302 ms, visible-modules 273 ms, settlements 268 ms, ui-preference 267 ms, companies 247 ms.
- Nas jornadas anteriores os únicos não-2xx foram esperados: 409 `APPROVAL_ALREADY_USED`, 409 `FINANCE_CONFLICT` (prévia e POST), 403 `APPROVAL_REQUESTER_MISMATCH`; e um 404 causado por id digitado errado em chamada manual de API (não é defeito do produto).

## Dados de teste criados/consumidos

- Consumidas as aprovações `01a24d68-e4e5-7017-b76e-82d562374796` (título `01a24d63`), `01a24d8e-55da-7bf1-aa16-4268ca40abfb` (título `01a24d8d`) e `01a24c5c-20ac-7e69-8872-a6a84687816a` (título `01a24c5c`).
- Título novo `01a2764d-84f9-7e35-8cfe-3976f8f79359`, parcela `01a2764d-8503-7ecf-bf4e-51052dbd4b5a`, aprovações A `01a2764d-86f3-734a-bff6-eefa809e24db` e B `01a2764d-87b9-7c3a-a204-b55ad8198e86`, pagamento `01a2764d-ecea-709f-bfa6-726e21c5a7b1` (título pago, aprovação B aprovada não consumida).
- Usuário novo `operador.qa265.1412@example.com` (id `01a2764f-db3e-7a41-b338-2173cbee8207`), registrado em `D:/dados_hml_amparius.txt`.
- Sessão de caixa `01a2759c-4953-747a-9537-a77fd875f6c4` permanece aberta com esperado R$ 1.050,00.
