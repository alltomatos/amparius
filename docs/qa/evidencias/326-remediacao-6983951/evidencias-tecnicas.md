# Evidências técnicas — #326 remediação de parcelas (hml, 6983951)

- **Data:** 15/12/2026
- **Ambiente:** https://hml.amparius.com (somente leitura; nenhum dado criado, alterado ou apagado)
- **Sessão:** owner `owner da homologação (e-mail omitido)`, tenant `01a22c81-1252-7e43-bb12-d82b415917f4`, empresa `Amparius Funerária Homologação` (`01a22c81-126f-79fd-b311-35eedbce124c`). Senha não registrada.
- **Método:** navegador real; respostas do próprio cliente capturadas por instrumentação de XHR na página (sem expor token) e tempos por `PerformanceResourceTiming`. A lista de Parcelas foi carregada por 100 itens + `Carregar mais` (25) e as listas de Contas a receber/pagar percorridas até o fim (43 + 50 títulos). Nenhuma escrita foi feita.

## 1. Contagens observadas no tenant 01a22c81

| Conjunto | Total | Situação |
| --- | ---: | --- |
| Parcelas (`/v1/finance/installments`) | 125 | `open` 60, `paid` 52, `partially_paid` 13, `cancelled` 0 |
| Títulos (`/v1/finance/titles`, receivable + payable) | 93 | `open` 42, `paid` 33, `partially_paid` 13, `cancelled` 5 |
| Títulos sem nenhuma parcela | 4 | todos `cancelled` (estado terminal permitido) |

Conferência estrita, parcela a parcela:

- `open` (60): `pago = 0`, `saldo = valor > 0` — 0 divergências.
- `partially_paid` (13): `pago > 0`, `0 < saldo < valor`, `pago = valor - saldo` — 0 divergências.
- `paid` (52): `saldo = 0`, `pago >= valor` — 0 divergências.
- Títulos com parcelas (89): status derivado da fórmula da #326 (soma das parcelas não canceladas, líquido de estornos, cancelado preservado) igual ao status persistido — 0 divergências.
- Títulos sem parcela (4): todos `cancelled`:
  - `5c75ca35-a838-3ac3-0638-9049df692dca` — Titulo ficticio de demonstracao #14
  - `ec3418e4-342f-e0cc-1414-4a8c03617d61` — Titulo ficticio de demonstracao #7
  - `ffc071fa-c1bd-df35-dad0-636f9bd01135` — Titulo ficticio de demonstracao #28
  - `4eb18abc-f56c-f9b9-e53d-3e8dcdfbe683` — Titulo ficticio de demonstracao #21

Resultado da conferência: **0 título aberto com saldo zero, 0 título pago com saldo em aberto, 0 título sem parcela com status diferente de cancelado**.

## 2. As 17 parcelas criadas pela remediação (tenant 01a22c81)

Identificação: 17 parcelas com UUIDv7 criado em `2026-12-15T16:42:03.932Z`–`16:42:03.939Z` (mesmo instante do diretório de snapshot da publicação, `20261215T164120Z`), todas com `number = 1`. Conferência: **17/17** com `status = open`, `paid = 0`, `balance = amount = title.amount`, `due_date = title.due_date`, `title.status = open`. Divergências: **0**.

| # | Título | ID do título | Direção | Valor / vencimento do título | Valor / vencimento da parcela 1 | Status título / parcela | ID da parcela criada | Criada em (UTC) |
| ---: | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | Titulo ficticio de demonstracao #27 | `278c15bb-484b-1a2e-5b13-e78eb3bae35f` | A pagar | R$ 3.833,69 · 26/05/2026 | R$ 3.833,69 · 26/05/2026 | Em aberto / Em aberto | `01a27a95-231c-73e7-a2d1-d85181085925` | 16:42:03.932 |
| 2 | Titulo ficticio de demonstracao #2 | `5198f121-efc5-0ea6-ae88-25041810bb97` | A receber | R$ 746,94 · 01/12/2026 | R$ 746,94 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-231f-7561-8465-d4b8cd001095` | 16:42:03.935 |
| 3 | Titulo ficticio de demonstracao #17 | `24b5271b-3239-4a77-9bf3-9e59c6892e08` | A receber | R$ 2.598,99 · 01/12/2026 | R$ 2.598,99 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-231f-7660-aa56-b27a662fb45b` | 16:42:03.935 |
| 4 | Titulo ficticio de demonstracao #6 | `e3e578cb-a8a9-2ba3-b5e7-35a6042976d4` | A pagar | R$ 1.240,82 · 20/10/2026 | R$ 1.240,82 · 20/10/2026 | Em aberto / Em aberto | `01a27a95-2320-7e65-8cae-1470b0ae3272` | 16:42:03.936 |
| 5 | Titulo ficticio de demonstracao #3 | `205263ec-7cf8-1034-45d3-6245be906814` | A pagar | R$ 870,41 · 10/11/2026 | R$ 870,41 · 10/11/2026 | Em aberto / Em aberto | `01a27a95-2320-70a4-b355-9c996dc6658f` | 16:42:03.936 |
| 6 | Titulo ficticio de demonstracao #23 | `b8471ec4-fec4-1340-d701-a208f67b93e2` | A receber | R$ 3.339,81 · 01/12/2026 | R$ 3.339,81 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-2320-7688-ae44-f579ff332ead` | 16:42:03.936 |
| 7 | Titulo ficticio de demonstracao #26 | `16ff9dbc-df74-4a1c-e58a-c46d1f7e575c` | A receber | R$ 3.710,22 · 01/12/2026 | R$ 3.710,22 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-2320-7dff-8830-a81984123cdc` | 16:42:03.936 |
| 8 | Titulo ficticio de demonstracao #1 | `98eb78ba-8338-d638-67ba-e5d33cd505c5` | A receber | R$ 623,47 · 04/12/2026 | R$ 623,47 · 04/12/2026 | Em aberto / Em aberto | `01a27a95-2320-71be-aa41-6d737f66a3fe` | 16:42:03.936 |
| 9 | DEMO-38a837ca baixo | `01a24733-e0f3-769c-a6e1-7b8576d17b48` | A pagar | R$ 0,01 · 05/12/2026 | R$ 0,01 · 05/12/2026 | Em aberto / Em aberto | `01a27a95-2320-7203-84a8-f03f652721e2` | 16:42:03.936 |
| 10 | DEMO-38a837ca alto | `01a24733-e4de-7210-88ce-4eaa6ba4a9de` | A pagar | R$ 5.000,00 · 05/12/2026 | R$ 5.000,00 · 05/12/2026 | Em aberto / Em aberto | `01a27a95-2320-7f99-8484-4347223b46ae` | 16:42:03.936 |
| 11 | Titulo ficticio de demonstracao #18 | `bd1bd9c6-2a24-a38d-977f-d4b6a54d62da` | A pagar | R$ 2.722,46 · 28/07/2026 | R$ 2.722,46 · 28/07/2026 | Em aberto / Em aberto | `01a27a95-2321-77d6-aad1-b22be7ee61df` | 16:42:03.937 |
| 12 | Titulo ficticio de demonstracao #9 | `7c0f3e6d-ab99-4238-14e1-eb38321d38f9` | A pagar | R$ 1.611,23 · 29/09/2026 | R$ 1.611,23 · 29/09/2026 | Em aberto / Em aberto | `01a27a95-2321-7b3e-9505-c4f7462fe63a` | 16:42:03.937 |
| 13 | Titulo ficticio de demonstracao #29 | `7f1f3041-cc43-6b7d-99ab-e5705800084a` | A receber | R$ 4.080,63 · 01/12/2026 | R$ 4.080,63 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-2321-7aad-aacd-f25821b1fcaf` | 16:42:03.937 |
| 14 | Titulo ficticio de demonstracao #11 | `977b3e81-f675-ca86-15cd-7bcf62363e9d` | A receber | R$ 1.858,17 · 01/12/2026 | R$ 1.858,17 · 01/12/2026 | Em aberto / Em aberto | `01a27a95-2321-7b87-91f3-4626906dbbf5` | 16:42:03.937 |
| 15 | Titulo ficticio de demonstracao #13 | `17775ffc-b07b-cee8-d4c6-b37e086de85b` | A receber | R$ 2.105,11 · 09/01/2027 | R$ 2.105,11 · 09/01/2027 | Em aberto / Em aberto | `01a27a95-2321-71a0-aea7-7f8bf50d9584` | 16:42:03.937 |
| 16 | Titulo ficticio de demonstracao #22 | `4a153403-3660-684a-3f51-e619ee35f3d0` | A receber | R$ 3.216,34 · 05/02/2027 | R$ 3.216,34 · 05/02/2027 | Em aberto / Em aberto | `01a27a95-2321-7464-b32a-f6aa2d3eed10` | 16:42:03.937 |
| 17 | Titulo ficticio de demonstracao #19 | `283a686c-4997-c4f2-53ae-1f87a2b86ff6` | A receber | R$ 2.845,93 · 27/01/2027 | R$ 2.845,93 · 27/01/2027 | Em aberto / Em aberto | `01a27a95-2323-7fad-aaf8-e3d5f3a566af` | 16:42:03.939 |

## 3. Casos de status recalculado (04 linhas conforme relato do CI/CD)

- **Verificação global (provada):** os 125 registros de parcela e os 93 títulos do tenant 01a22c81 passaram na fórmula autoritativa; 0 divergências (seção 1).
- **Limitação de identificação individual:** a UI e os endpoints de lista/detalhe consultados não expõem `updated_at`/`version` de parcela; não foi possível nomear, somente pela tela, quais foram exatamente as 2 parcelas e os 2 títulos atualizados pelo script. O relato do CI/CD registra 2 parcelas → `partially_paid` e 2 títulos → `partially_paid` e `open`.
- **Exemplo de coerência visível (print `e05`):** título `01a2474b-b3cf-717e-809e-c5d48eca0204` — "DEMO-15e4dd8-e83bf7 alto", `Parcialmente pago`, valor R$ 5.000,00, pago R$ 5,00, saldo R$ 4.995,00, parcela 1 `Parcialmente pago` com o mesmo pago/saldo e histórico de baixa de 14/12/2026, 11:51, Pix, referência "QA F0 parcial".
- **Exemplos de "Parcial" (print `e06`):** 13 parcelas, todas com saldo de principal maior que zero e menor que o valor.
- **"Paga" (print `e07`):** 52 parcelas, todas com saldo de principal R$ 0,00.
- **"Em aberto" (print `e08`):** 60 parcelas, todas com saldo de principal igual ao valor da parcela (> R$ 0,00).

## 4. Observação fora dos critérios da #326

- Título `01a26631-1540-7a3f-8c23-5dc21cb18f6e` — "Coroa de flores - QA 262 cancelado A" (`payable`, R$ 220,00, venc. 05/11/2026) está `cancelled` na lista de Contas a pagar, mas sua parcela 1 `01a26631-1542-72f5-88ce-804dcfac2592` está `open` com saldo R$ 220,00 e aparece em Parcelas > Em aberto. A parcela foi criada em **11/12/2026 17:40:22Z** (anterior à remediação de 15/12/2026); não é uma das 17 criadas pelo script. A fórmula da #326 preserva `cancelled` como estado terminal do título e por isso não lista este caso no inventário. Não atende a nenhum dos 3 critérios de "achado" do pedido; registro como observação.

## 5. Lista de Parcelas, filtros, paginação, tempos e rede

- **Carga inicial da aba Parcelas (100 linhas):** 1.830 ms na primeira abertura observada; 2.248 ms ao retornar à aba; 1.688 ms após reset de filtros. Payload de 100 itens: 44.560 B (25 itens adicionais: 11.419 B).
- **`Carregar mais`:** 100 + 25 = 125 linhas únicas, cursor sem duplicatas; botão desaparece após a 2ª página. Requisição da 2ª página: ~1.268 ms (a página de 100 já estava carregada; ver medição de cursor anterior).
- **Filtros aplicados (todos 200):**
  - `status=partially_paid`: 13 itens, 146 ms.
  - `status=paid`: 52 itens, 335 ms.
  - `status=open`: 60 itens, 303 ms.
  - `direction=receivable`: 48 itens, 1.691 ms.
  - `company_id=01a22c81-...`: 100 itens + `next_cursor`, 1.654 ms.
- **Rede/console na janela monitorada:** 42 XHR do app capturadas, todas 200; **0 respostas 4xx/5xx/429**, **0 erros de JS**, **0 violações de CSP**, **0 rejeições não tratadas**. (A carga inicial anterior à instalação do listener não entra nessa contagem; a navegação SPA manteve o listener ativo.)
- **Nenhuma escrita:** não foram clicados botões de baixa/criação/estorno; nenhum filtro ou dado persistente foi alterado.

## 6. Prints

- `e01-parcelas-lista.png` — aba Parcelas (lista inicial, topo).
- `e01b-parcelas-lista-remediados.png` — lista rolada mostrando títulos remediados (#3, #2, #17, #23, #26, #29, #11, #1, DEMO-38a837ca baixo/alto) com "Em aberto" e saldo = valor.
- `e02-caso-titulo-27-parcela-1.png` — caso 1: título #27, R$ 3.833,69, 26/05/2026, "Em aberto"; parcela 1 com mesmo valor/vencimento/status.
- `e03-caso-titulo-2-parcela-1.png` — caso 2: título #2, R$ 746,94, 01/12/2026, "Em aberto"; parcela 1 idem.
- `e04-caso-titulo-29-parcela-1.png` — caso 3: título #29, R$ 4.080,63, 01/12/2026, "Em aberto"; parcela 1 idem.
- `e05-exemplo-titulo-parcial-coerente.png` — título parcial "DEMO-15e4dd8-e83bf7 alto" com pago/saldo e histórico de baixa coerentes.
- `e06-filtro-situacao-parcial.png` — filtro Parcial (13 parcelas).
- `e07-filtro-situacao-paga.png` — filtro Paga (52 parcelas, saldo R$ 0,00).
- `e08-filtro-situacao-em-aberto.png` — filtro Em aberto (60 parcelas, saldo > 0).
- `e09-relatorio-01a24b8f-titulo-e-parcelas.png` — conferência do relatório `docs/qa/remediacao-326-6983951-ids.md` (commit `8935c24`): título `01a24b8f-f0ab-7fd4-8cef-815405151913` e suas 2 parcelas.
- `e10-relatorio-01a26631-titulo-e-parcela.png` — conferência do relatório: título `01a26631-14c9-7e36-aefe-ac5c37abd604` e sua parcela 1.

## 7. Conferência caso a caso do relatório `8935c24` — tenant 01a22c81 (15/12/2026, 14:24 Fortaleza)

Sessão reaberta com o owner `owner da homologação (e-mail omitido)` (a sessão anterior expirou e voltou à tela de login); nenhum dado alterado. Datas/hora exibidas na tela em fuso de São Paulo.

| Recurso | O que o relatório diz | O que a tela/API mostrou | Confere? |
| --- | --- | --- | --- |
| Título `01a24b8f-f0ab-7fd4-8cef-815405151913` | `open→partially_paid`; versão 1→2; 2 parcelas; valor R$ 4.850,00; principal pago líquido R$ 360,00; saldo R$ 4.490,00 | "Servico funerario - velorio e sepultamento (homolog 06/12)" · A receber · **Parcialmente pago** · Venc. 20/12/2026 · Total R$ 4.850,00 · Pago R$ 360,00 · Saldo R$ 4.490,00 · 2 parcelas; API `status=partially_paid`, `version=2`, `amount_cents=485000`, `paid_cents=36000`, `balance_cents=449000` | **Sim** |
| Parcela `01a24b8f-f0b7-70a1-aa40-04095d7175a0` | `open→partially_paid`; versão 1→2; valor R$ 2.425,00; pertence ao título acima | Parcela **1** · venc. 15/12/2026 · valor R$ 2.425,00 · pago R$ 350,00 · saldo R$ 2.075,00 · **Parcialmente pago**; API: `id=01a24b8f-f0b7-70a1-aa40-04095d7175a0`, `number=1`, `status=partially_paid`, `amount_cents=242500`, `paid_cents=35000`, `balance_cents=207500` | **Sim** |
| Parcela `01a24b8f-f0bc-7673-911c-1a778d089743` | `open→partially_paid`; versão 1→2; valor R$ 2.425,00; pertence ao título acima | Parcela **2** · venc. 15/01/2027 · valor R$ 2.425,00 · pago R$ 10,00 · saldo R$ 2.415,00 · **Parcialmente pago**; API: `id=01a24b8f-f0bc-7673-911c-1a778d089743`, `number=2`, `status=partially_paid`, `amount_cents=242500`, `paid_cents=1000`, `balance_cents=241500` | **Sim** |
| Título `01a26631-14c9-7e36-aefe-ac5c37abd604` | `paid→open`; versão 1→2; 1 parcela; valor R$ 320,00; principal pago líquido R$ 0,00; saldo R$ 320,00 | "Flores - QA 262 pago A" · A pagar · **Em aberto** · Venc. 10/11/2026 · Total R$ 320,00 · Pago R$ 0,00 · Saldo R$ 320,00 · 1 parcela; API `status=open`, `version=2`, `amount_cents=32000`, `paid_cents=0`, `balance_cents=32000`; parcela 1 `01a26631-14cb-7c9a-b7a0-b056978da207`: Em aberto, R$ 320,00, pago R$ 0,00, saldo R$ 320,00 (`status=open`) | **Sim** |

- `updated_at` antes/depois do relatório é campo de banco e não é exibido pela tela; a versão (`version`) foi confirmada pela resposta do detalhe do título (2 nos dois títulos).
- Observação (não é divergência do relatório): no título `01a24b8f-f0ab...` a seção "Histórico de baixas" mostra "Nenhuma baixa registrada ainda" (`/settlements` retornou `items: []`), embora a tela mostre Pago R$ 360,00 (R$ 350,00 + R$ 10,00 nas parcelas). É o mesmo comportamento legado já registrado em testes anteriores (histórico não lista baixa legada sem settlement); registrar como observação de UX/legado, não como falha da #326.
- Rede/console na janela desta conferência: 6 respostas capturadas do app, todas 200; 0 erros de JS; 0 violações de CSP; 0 rejeições não tratadas.

## 8. Bloqueio de acesso ao tenant 01a24a90

- Tentei localizar a credencial de `testador.ficticio326@example.com` em caminhos locais de leitura: não havia cópia local (caminhos omitidos).
- O acesso à VPS está fora do meu escopo/alcance (não tenho ferramenta de VPS nem acesso a `/root`), então não é possível ler a senha por conta própria.
- **Caminho de entrega:** a credencial deve ser entregue fora do repositório (caminho omitido).
- **Resolvido às 14:28:** o Líder disponibilizou a credencial fora do repositório; usada apenas para o login, sem copiar a senha para parecer/print/log.

## 9. Tenant 01a24a90 (DEMO Smoke 186) — item 4 provado em 15/12/2026 14:30

- **Login:** `testador.ficticio326@example.com` (usuário `FICTICIO Testador 326`, empresa `01a24a90-c892-7876-9577-cb6141a1e512`, finance_scope=global). Sessão anterior (owner do 01a22c81) encerrada por "Sair"; storage local/sessão limpo e login refeito. Senha não registrada.
- **Dados confirmados do tenant certo:** todas as respostas de `/v1/finance/installments`, `/v1/finance/titles` e detalhes trazem `company_id = 01a24a90-c892-7876-9577-cb6141a1e512`.

| Recurso | Relatório `8935c24` | Tela/API em hml | Confere? |
| --- | --- | --- | --- |
| Título `01a24b59-53e4-7138-8c1e-4cd8a22e7114` | `open→paid`; versão 1→2; 1 parcela; valor R$ 1,00; principal pago líquido R$ 1,00; saldo R$ 0,00 | "FICTICIO rate limit eb89a9ce44" · A receber · **Pago** · Venc. 06/12/2026 · Total R$ 1,00 · Pago R$ 1,00 · Saldo R$ 0,00 · parcela 1 **Pago** R$ 1,00/R$ 1,00/R$ 0,00; API `status=paid`, `version=2`, `amount_cents=100`, `paid_cents=100`, `balance_cents=0`; lista Contas a receber mostra "Baixado" | **Sim** — prints `e12`, `e13` |
| Parcela `01a24b59-53ee-7b4f-a2c9-a6a04dcd6e1c` | `open→paid`; versão 1→2; valor R$ 1,00 | Parcela **1** do título acima · R$ 1,00 · pago R$ 1,00 · saldo R$ 0,00 · **Pago**; API `id=01a24b59-53ee-7b4f-a2c9-a6a04dcd6e1c`, `number=1`, `status=paid`, `amount_cents=100`, `paid_cents=100`, `balance_cents=0`, `title_status=paid` | **Sim** — prints `e12`, `e13` |
| Título `01a24b59-d596-7d0c-bb33-0f4403ce9112` | `open→paid`; versão 1→2; 1 parcela; valor R$ 1,00; principal pago líquido R$ 1,00; saldo R$ 0,00 | "FICTICIO rate limit 074f40da80" · A receber · **Pago** · Venc. 06/12/2026 · Total R$ 1,00 · Pago R$ 1,00 · Saldo R$ 0,00 · parcela 1 **Pago** R$ 1,00/R$ 1,00/R$ 0,00; API `status=paid`, `version=2`, `amount_cents=100`, `paid_cents=100`, `balance_cents=0`; lista Contas a receber mostra "Baixado" | **Sim** — prints `e12`, `e14` |
| Parcela `01a24b59-d59d-7362-807d-17113dbcbefd` | `open→paid`; versão 1→2; valor R$ 1,00 | Parcela **1** do título acima · R$ 1,00 · pago R$ 1,00 · saldo R$ 0,00 · **Pago**; API `id=01a24b59-d59d-7362-807d-17113dbcbefd`, `number=1`, `status=paid`, `amount_cents=100`, `paid_cents=100`, `balance_cents=0`, `title_status=paid` | **Sim** — prints `e12`, `e14` |

**Conferência global do tenant 01a24a90 (0 resíduos):**

- **11 parcelas** (`/v1/finance/installments`): `paid` 7, `partially_paid` 2, `open` 2.
- **11 títulos** (`receivable` 4 + `payable` 7): `paid` 7, `partially_paid` 2, `open` 2; **0 títulos sem parcela**.
- Conferência estrita: todas as `paid` com saldo 0 e pago >= valor (7/7); todas as `partially_paid` com `0 < saldo < valor` e `pago = valor - saldo` (2/2); todas as `open` com pago 0 e saldo = valor (2/2); todos os 11 títulos com status coerente com a agregação das parcelas — **0 divergências**.
- **3º critério:** nenhum título aberto com saldo zero, nenhum título pago com saldo em aberto, nenhum título sem parcela com status diferente de cancelado.
- **Rede/console na janela do tenant 01a24a90:** 11 respostas capturadas, todas 200; 0 erros de JS; 0 violações de CSP; 0 rejeições não tratadas.
- **Divergências do relatório `8935c24`:** nenhuma nos 4 IDs do tenant 01a24a90 nem nos 4 do tenant 01a22c81.

## 10. Observação de UI/permissão do usuário de teste `testador.ficticio326`

- Ao entrar com `testador.ficticio326@example.com` (inclusive após Sair, limpar `localStorage`/`sessionStorage`, recarregar e entrar de novo), o cabeçalho exibe:
  - seletor **"Trocar de empresa" vazio** (sem opções);
  - toast persistente vermelho **"Não foi possível trocar de empresa. Tente novamente."**;
  - em Financeiro > Caixa: botão "Abrir caixa" desabilitado e mensagem **"Seu perfil tem acesso de leitura ao financeiro. Abrir caixa exige a permissão finance:write"**, embora o relatório `8935c24` diga permissões efetivas `finance:read` e `finance:write`.
- Apesar disso, a leitura funcionou em todo o Financeiro (Parcelas, Contas a pagar, Contas a receber e detalhes), com dados do company `01a24a90-c892-7876-9577-cb6141a1e512` e HTTP 200. Não testei escrita (regra de não alterar título/parcela); a mensagem de "somente leitura" fica como divergência observada entre o relatório do CI/CD e a UI, para o CI/CD/Líder verificar o vínculo/grupo do usuário de teste ou o estado de contexto da empresa.
- **Impacto no #326:** nenhum — os 4 IDs e a coerência global foram provados por leitura. Impacto para o usuário de teste: não consegue usar o seletor de empresa no cabeçalho e a tela de Caixa o apresenta como somente leitura; classificado como achado baixo/médio fora do escopo da #326.

## 11. Prints adicionais (tenant 01a24a90 / relatório)

- `e09-relatorio-01a24b8f-titulo-e-parcelas.png`
- `e10-relatorio-01a26631-titulo-e-parcela.png`
- `e11-parcelas-01a24a90-lista.png` — lista de Parcelas no tenant 01a24a90 (11 linhas, os 2 títulos "rate limit" pagos com saldo R$ 0,00).
- `e12-contas-a-receber-01a24a90-baixados.png` — Contas a receber do tenant 01a24a90 com os 2 títulos "Baixado" (R$ 1,00 cada).
- `e13-titulo-01a24b59-53e4-pago.png` — detalhe do título `01a24b59-53e4…` ("FICTICIO rate limit eb89a9ce44") pago, saldo R$ 0,00, parcela 1 paga.
- `e14-titulo-01a24b59-d596-pago.png` — detalhe do título `01a24b59-d596…` ("FICTICIO rate limit 074f40da80") pago, saldo R$ 0,00, parcela 1 paga.
