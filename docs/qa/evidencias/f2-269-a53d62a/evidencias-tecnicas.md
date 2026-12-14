# Evidências técnicas — F2 fatia 2 (#269) Pagamentos somente leitura (API a53d62a / web app-KJ7N25CQ.js)

Data: 14/12/2026 · Ambiente: https://hml.amparius.com · Ajuda índice **43** (36 páginas), guia `erp-financeiro-pagamentos` **v2**.
Medições via PerformanceResourceTiming no navegador autenticado e sondas `fetch` com token. Nenhum token ou senha reproduzido.

## Versões, assets e borda

- entry **`./dist/app-KJ7N25CQ.js`**; `/dist/app-KJ7N25CQ.js` 200 `text/javascript; charset=utf-8` 16.033 B; `/client-api.js` 200 34.431 B.
- CSP de `/`: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- Sem token: `GET /v1/finance/payments` **401**; `GET /v1/finance/payments/01a24783-da7a-74db-a24a-733ff467cf05` **401**; `POST /v1/finance/payments` **401** `AUTHENTICATION_REQUIRED` (rota de escrita existente preservada).
- `/v1/help/erp-financeiro-pagamentos?locale=pt-BR` 200, `X-Help-Index-Version: 43`, `helpId=erp-financeiro-pagamentos`, `version=2`, 8 seções; `/v1/help/index` 200, header/indexVersion 43, 36 páginas.

## Lista, filtros e paginação

- Aba Pagamentos: sem texto "em breve"/ComingSoon; cabeçalho de colunas Data da baixa, Contraparte, Método, Direção, Valor, Situação, Detalhe do pagamento; link "Ver pagamento <8 primeiros>" e filtros Data inicial/Data final/Método/Direção/Empresa.
- Carga inicial (88 pagamentos existentes): `GET /v1/finance/payments` **200** (281 ms, 86.741 B).
- Filtro civil 05/12/2026–05/12/2026: `GET /v1/finance/payments?paid_from=2026-12-05&paid_to=2026-12-05` **200** (149 ms, 6.132 B), **6 linhas**, incluindo pagamentos com `paid_at` UTC de 2026-12-06T00:38Z–02:59Z exibidos como **05/12/2026 21:38–23:40** (fim do dia civil em São Paulo).
- Período invertido 10/12→05/12: alerta "A data final deve ser igual ou posterior à inicial."; `aria-invalid=true` nos dois campos; nenhuma nova consulta (GETs 2→2); 6 linhas anteriores preservadas.
- Vazio 04/12/2026–04/12/2026: `GET ...?paid_from=2026-12-04&paid_to=2026-12-04` **200** (146 ms, 313 B); 0 linhas; `role=status` "Nenhum pagamento encontrado.".
- Combinado `paid_from=2026-12-05&paid_to=2026-12-06&method=pix&direction=payable&company_id=01a22c81-126f-79fd-b311-35eedbce124c`: `GET` **200** (251 ms, 14.919 B); UI **15 linhas**, soma **3.701.100 centavos**; API mesma consulta 15 itens / 3.701.100 centavos.
- Contagens de borda API: `paid_to=2026-12-05` 17 itens (nov/2026 + 05/12); `paid_from=2026-12-06` 71 itens; 17+71=88 (sem sobreposição).
- Massa/cursor: criados 13 pagamentos em título novo da Matriz; total passou a 101 (e depois 102 com 1 da Filial). Lista recarregada: primeira página **100 linhas** (`GET /v1/finance/payments` 200, 284 ms, **98.360 B**); botão "Carregar mais" presente; clique → `GET /v1/finance/payments?cursor=MjAyNi0xMi0xNFQyMjozMzoyOC4yNDU1NThaLzAxYTI3NmIwLTdmYzQtNzRmZC1iYjI3LWMyMjFhNWZjYzAzNQ` **200** (198 ms, 1.267 B); total **101 linhas, 101 IDs únicos**, botão some. Depois do pagamento da Filial: 100 → **102 linhas, 102 IDs únicos**, sem duplicar/pular; primeira página 98.360 B.
- Filtro Empresa = Filial `01a251b9-ea82-73f7-b753-07952b798226`: 1 linha (pagamento `01a276b1…`, 14/12/2026 19:34, Pix, Saída, R$ 1,00), `GET ...?company_id=...` 200 (128 ms, 1.275 B). O select exibe o UUID cru (`Todos`, `01a22c81-...`, `01a251b9-...`), como o guia v2 documenta.
- Validação API (owner, token): `limit=0`, `cursor=abc`, `paid_from > paid_to`, `method=x`, parâmetro repetido `method=pix&method=cash`, `foo=1` → **400 `VALIDATION_ERROR`**; UUID inexistente `00000000-0000-7000-8000-000000000000` → **404 `FINANCE_REFERENCE_NOT_FOUND`**; `nao-e-uuid` → **404 sem envelope** (contrato promete 400 para id inválido — achado baixo de borda).
- Troca de empresa (owner, Matriz→Filial): com filtro Método=Pix aplicado (90 linhas) e após "Carregar mais", a troca remontou a lista: `methodInput` voltou a "" (filtros limpos), 100 linhas / "Carregar mais" de volta, `GET /v1/finance/payments` 200 (463 ms, 98.360 B) com empresa ativa Filial.

## Detalhe (settlement e legado)

- Settlement: `01a24783-da7a-74db-a24a-733ff467cf05`, aberto por link; `GET /v1/finance/payments/{id}` **200** (153 ms, 1.280 B); URL `#/m/financeiro/pagamentos?id=01a24783-da7a-74db-a24a-733ff467cf05`; foco no H2 "Detalhe do pagamento" (`tabIndex=-1`).
  - Campos: Pagamento, Título `01a24783-d2dc-757d-95e0-8f4191e8f6c7`, Parcela `01a24783-d2e4-7311-ae9a-525de5d5900d`, Empresa Matriz, Data 05/12/2026, 15:42, Contraparte "Não informado", Valor R$ 100,00, Método Pix, Direção Saída, Situação Registrado.
  - Composição: Baixa `01a24783-da94-7242-a6c0-e9cbf6644f91`; Valor da baixa R$ 100,00; Principal anterior R$ 100,00; Principal restante R$ 0,00; Multa/Juros/Desconto calculados R$ 0,00; Multa/Juros pagos R$ 0,00; Principal pago R$ 100,00; Principal abatido sem pagamento R$ 0,00; Encargos pagos R$ 0,00; Total devido R$ 100,00; Dias em atraso 1; Dias de carência 0; Regra de encargo/Versão "Não informado"; Início dos juros 05/12/2026; Calculado em 05/12/2026, 15:42.
- Legado sem settlement: `85aad5fe-0d1c-0a44-2e65-4bed1e78cef2`, `GET .../{id}` **200** (178 ms, 1.287 B); campos Pagamento/Título/Parcela/Empresa (Matriz)/Data 01/11/2026, 11:50/Contraparte "Familia Ficticia Sobrenome Demo"/R$ 4.204,10/Pix/Saída/Situação Registrado; composição mostra "Baixa legada sem composição registrada.".
- Voltar: link "Voltar para pagamentos" clicado devolve `#/m/financeiro/pagamentos`, preserva os filtros aplicados (15 linhas; datas/método/direção/empresa) e devolve o foco ao link "Ver pagamento 01a24783".
- Teclado: foco no link da linha → Enter abriu o detalhe e o foco foi para o H2; Tab levou a "Voltar para pagamentos"; Enter voltou à lista e devolveu o foco ao link de origem; filtro de 1 linha (Filial) preservado.

## Permissões e escopo

- Leitura com usuário restrito `qa.escopo261.b@example.com` (financeScope restricted = [Filial `01a251b9…`]):
  - API `GET /v1/finance/payments` **200**, 1 item: `01a276b1-aa6f-7531-aa22-59211b8d951b`, `company_id` Filial; nenhum pagamento da Matriz.
  - API detalhe Matriz `01a24783…` → **404 `FINANCE_REFERENCE_NOT_FOUND`**; detalhe Filial `01a276b1…` → **200** (145 ms) com `company_id` Filial.
  - API filtro `company_id=Matriz` → **200 com 0 itens** (não revela existência).
  - UI: lista só com a linha da Filial (14/12/2026 19:34, R$ 1,00); select Empresa só com `Todos` e UUID da Filial; abrir URL do pagamento da Matriz → tela "Pagamento não encontrado." (GET 404 145 ms).
- Read-only `teste.filial0712@example.com` (grupo DEMO Filial 0712, sem write): `GET /v1/finance/payments` **200**; `POST /v1/finance/payments` **403 `PERMISSION_DENIED`**; na tela, únicos botões são abas, "?" e "Aplicar filtros"; únicos links são "Ver pagamento …" (nenhuma ação de escrita).
- Estados de UI (401/403/503/offline simulados interceptando o método de leitura do cliente na página; 404 real):
  - 401 → "Sessão expirada.", sem "Tentar novamente", 0 linhas;
  - 403 → "Sem permissão para consultar pagamentos.", sem "Tentar novamente", 0 linhas;
  - 503 → "Consulta temporariamente indisponível." com "Tentar novamente" (restaurado o método, o botão recarregou a lista);
  - offline (`navigator.onLine=false` + evento): "Sem conexão.", sem retry/erro de rede; ao voltar online recarregou a lista (37 linhas no filtro então ativo);
  - 400 de validação não exercitado na UI (só API).
  - Nenhum pagamento legado com `company_id` nulo existe nos 102 itens de hml (todos Matriz/Filial); o "legado" observado é sem settlement e com CNPJ Matriz. Logo, “restrito nunca vê legado sem CNPJ” não pôde ser provado em hml por ausência de fixture; coberto apenas em teste local do backend.

## Ajuda, console e rede

- Em Pagamentos: "?" → `GET /v1/help/erp-financeiro-pagamentos?locale=pt-BR` 200 (233 ms); painel "Consultar pagamentos", "Versão 2 · 2026-12-14", rodapé "Conteúdo de ajuda · versão 2"; hash mudou para `#/ajuda/erp-financeiro-pagamentos`; fechar restaurou `#/m/financeiro/pagamentos?id=85aad5fe-...`; guia lista as 8 seções.
- Recarga final em Pagamentos (janela final): `errors: []` (sem error, unhandledrejection, CSP ou console.error); 102 linhas após "Carregar mais"; detalhe abriu (1º link `85aad5fe…`) e voltou; 7 chamadas `/v1/`, **todas 200**, 0 4xx/5xx/429; mais lentas: lista `/v1/finance/payments` **816 ms** (98.360 B), visible-modules 249 ms, companies 237 ms, ui-preference 229 ms, detalhe 178 ms, refresh 167 ms.
- Observação de setup: durante criação rápida de 14 pagamentos por script (chamadas API em sequência) uma chamada `POST /v1/finance/payments` recebeu **429 `RATE_LIMITED`** (“limite de requisições excedido”); repetida com espaçamento, completou. Não ocorreu em fluxo de UI normal nem na janela final. Registrado para o Líder/backend.

## Dados de teste criados (permanecem em hml)

- Título Matriz `01a276af-28c3-7a4e-9928-73786e39aa03` — "QA 269 Pagamentos - paginacao 14 parcelas", R$ 14,00, 14 parcelas de R$ 1,00; 13 pagos por Pix (referências `QA269 pag 01..13`, chaves `QA-269-pag-*`/`QA-269-pag2-*`) e 1 parcela em aberto (nº 14).
- Título Filial `01a276ae-4749-7c7d-b340-8c9fb65f08ce` — "QA 269 Pagamentos - flores e capela", R$ 15,00, 15 parcelas de R$ 1,00; parcela 1 paga por Pix (`01a276b1-aa6f-7531-aa22-59211b8d951b`, ref. `QA269 filial 01`); 14 em aberto. Há pedido de aprovação pendente `01a276ae-49d6-7251-aa75-e855aa53f997` na parcela 1 (criado antes do teto; ficou órfão após a baixa direta).
- Teto criado no contexto Filial: `01a276b1-7fb0-70b9-aa9b-8372ace83d93` — R$ 10.000,00, 14/12/2026 a 31/12/2026, `company_id:null` (resposta; passou a permitir baixas diretas até esse valor no tenant).
- Total de pagamentos em hml passou de 88 para 102 (13 Matriz + 1 Filial criados no teste).
