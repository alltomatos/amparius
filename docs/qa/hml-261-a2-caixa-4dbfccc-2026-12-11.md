# #261-A2 no hml — escopo financeiro no Caixa (`4dbfccc`)

**Veredito: apto com ressalvas de cobertura.** Os sete itens foram executados em
homologação com login real e token real. Não houve vazamento de sessão, lote,
conciliação, parcela ou aprovação entre CNPJs, nenhuma negativa criou registro e
nenhuma resposta 5xx apareceu. As ressalvas são de fixture, não de código: o hml
não tem sessão de CNPJ (as 19 são legadas, sem empresa), não tem histórico
cruzado (`cross_company_historical_count = 0` em tudo) e o build não expõe
leitura de pagamentos.

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `4dbfccc` |
| Schema | 74 |
| Build web | `dist/app-Z2HJCIUJ.js` (script carregado e entrada em `performance.getEntriesByType('resource')`) |
| Tenant | Amparius Homologação |
| Matriz A | `01a22c81-126f-79fd-b311-35eedbce124c` (10.000.001/0001-90) |
| Filial B | `01a251b9-ea82-73f7-b753-07952b798226` |
| Owner | `ronaldo@amparius.com`, escopo global (A e B) |
| Restrito | `qa.escopo261.b@example.com`, empresa ativa B, `financeScope=restricted` com lista `[B]`, permissões `context:read` e `finance:read` (grupo DEMO Filial 0712) |

O usuário restrito foi criado para esta rodada porque o gestor do #259 não tem
`finance:read` e o owner precisa continuar global. Duas abas separadas, uma por
ator, preservaram as sessões. Chamadas de lote foram feitas pela API real no
navegador autenticado (o lote não tem tela no web); está declarado em cada item.

## Item 1 — sessão e conciliação de A por URL direta

Ator restrito (ativo B). Sessão do tenant `63df7e35-5d22-7932-f511-3a2ceec5fe5e`
existe e responde `200` para o owner; para o restrito, ela e um UUID inexistente
respondem igual, na sessão e na conciliação:

| Chamada | Ator | Status | Corpo |
| --- | --- | --- | --- |
| `GET /v1/finance/cash-sessions/63df7e35…` | restrito B | 404 | `FINANCE_REFERENCE_NOT_FOUND` / “referência financeira não encontrada neste tenant” |
| `GET /v1/finance/cash-sessions/77777777-7777-7777-8777-777777777777` | restrito B | 404 | idem (só `traceId` muda) |
| `GET /v1/finance/cash-sessions/63df7e35…/reconciliation` | restrito B | 404 | idem |
| `GET /v1/finance/cash-sessions/7777…/reconciliation` | restrito B | 404 | idem |
| `GET /v1/finance/cash-sessions/63df7e35…` | owner | 200 | detalhe da sessão |
| `GET /v1/finance/cash-sessions/01a2652e-3db1…` (sessão de B) | restrito B | 200 | detalhe da sessão |

`traceId`s: `35fd35d8…` vs `222f0c9c…` (sessão) e `e8ca29aa…` vs `5473e5e1…`
(conciliação). Fora o `traceId`, as quatro respostas negativas são iguais em
status, `Content-Type` e corpo.

**403.** Com a empresa ativa **dentro** do escopo, a leitura de recurso fora do
escopo não devolve 403: devolve 404, como acima. O 403 aparece só quando a
**empresa ativa** está fora do escopo. Com o gestor do #259 (ativa A, escopo B,
`finance:write`), `POST /v1/finance/approvals` para parcela existente e para
parcela inexistente devolveu o mesmo `403 FINANCE_SCOPE_DENIED` — “a empresa
ativa da sessão está fora do escopo financeiro do usuário” — `traceId`
`91df50e1…` e `d3248448…`. Ou seja: o 403 é de contexto e também não revela
existência. (Esse ator não tem `finance:read`; `GET` nele devolve
`403 PERMISSION_DENIED`.)

## Item 2 — mesma contagem de histórico cruzado nas três rotas

Lote de B `01a2652e-a955-772b-802d-5132615b525f` (sessão
`01a2652e-3db1-7752-91a0-e68c7b9b90ac`):

| Rota | `cross_company_historical_count` |
| --- | --- |
| `GET /v1/finance/cash-batches` (lista) | 0 |
| `GET /v1/finance/cash-batches/{id}` (detalhe) | 0 |
| `GET /v1/finance/cash-sessions/{sessão}/reconciliation` | 0 |

Lote draft de A `01a24734-63b5-7de3-9d23-afacc4d5887a`
(sessão `01a24734-5fb9-7e16-8ce8-7710067c71e1`): lista 0, detalhe 0,
conciliação 0.

O hml não tem nenhum pagamento cruzado (`cross_company_historical_count` é 0 em
todos os lotes e sessões), então o valor 0 coerente nas três rotas é a prova
possível aqui. O caso com contagem 1 está coberto pelo teste local
`TestCashAggregatesRestrictedScopeHistoricalCrossCompanyPostgres` registrado no
parecer do `4dbfccc`; repeti-lo em hml exigiria fixture de pagamento cruzado,
que não existe.

## Item 3 — pedido de aprovação de parcela de A pelo restrito

Ator restrito B, `POST /v1/finance/approvals` com `Idempotency-Key` distintas,
`amount_cents: 1000`:

| `installment_id` | Status | Corpo |
| --- | --- | --- |
| `f26604fd-86c4-7ad0-229a-d747c2e70465` (parcela do tenant, visível ao owner) | 404 | `FINANCE_REFERENCE_NOT_FOUND` / “referência financeira não encontrada neste tenant” |
| `55555555-5555-7555-8555-555555555555` (inexistente) | 404 | idem |

`traceId`s `78e1d587…` e `b5a41a68…`; mesmo status, código, mensagem e
`Content-Type`. Contagem de aprovações do restrito: **0 antes, 0 depois**.
Aba Aprovações do restrito continua “Nenhum pedido pendente” (print 08). A fila
do tenant segue com 28 pedidos, os mesmos de antes (print 09).

## Item 4 — negativas não alteram contagens

Quatro negativas em sequência no restrito (parcela de A, parcela inexistente,
sessão nova em ponto legado, sessão nova em ponto inexistente). Contagens do
restrito antes e depois, idênticas:

| Contagem | Antes | Depois |
| --- | --- | --- |
| Sessões | 1 | 1 |
| Movimentos | 0 | 0 |
| Lotes | 1 | 1 |
| Aprovações | 0 | 0 |
| Pontos de caixa | 1 | 1 |

Pagamentos não têm rota de leitura neste build (aba “Pagamentos” é `em breve`),
então não há como contar diretamente. O que se pode afirmar: as quatro chamadas
falharam antes de qualquer escrita (404 de referência), e as tabelas observáveis
não mudaram.

## Item 5 — “Caixa legado”

- **Global (owner).** `GET /v1/finance/cash-points` devolve 4 pontos, dois com
  nome “Caixa legado” — um sem CNPJ (`01a246fa-7593…`) e um da matriz A
  (`01a246fa-759f…`). Em “Abrir caixa” com a matriz ativa, o seletor lista
  `DEMO-38a837ca Caixa` e `Caixa legado (legacy)` (print 02).
- **Restrito B.** `GET /v1/finance/cash-points` devolve **1** ponto, só
  `QA Caixa B 261`; nenhum “Caixa legado”. A lista de Caixa do restrito tem só a
  sessão de B (print 06); nenhuma das 19 sessões legadas aparece.
- **Abrir sessão nova no legado.** Para o restrito, a UI bloqueia a abertura
  (“Seu perfil tem acesso de leitura ao financeiro…”) e o botão fica desabilitado.
  Além disso, concedi temporariamente `finance:write` de tenant ao restrito para
  furar a barreira de papel e testar o escopo puro: `POST
  /v1/finance/cash-sessions` com o ponto legado `01a246fa-7593…` devolveu
  `404 FINANCE_REFERENCE_NOT_FOUND`, exatamente igual ao ponto inexistente
  `66666666-6666-7666-8666-666666666666` (`traceId`s `bebed67d…` e
  `bf2465a9…`), e nenhuma sessão foi criada. A concessão foi removida ao final
  (ver “Mutações”).

## Item 6 — erros de JS, CSP e 5xx

Instrumentação em runtime nas duas abas (`window.onerror`,
`unhandledrejection`, `securitypolicyviolation`, envelope de `fetch` e
`XMLHttpRequest` registrando status), durante a navegação completa de Caixa,
Aprovações, Parcelas, Contas a pagar, Configurações e Cadastros:

| Medida | Owner | Restrito B |
| --- | --- | --- |
| Erros de JS / promessa rejeitada | 0 | 0 |
| Violações de CSP | 0 | 0 |
| Respostas 5xx | 0 | 0 |
| Status observados | 200 | 200 (e 404/403 esperados das negativas) |

Build confirmado: `dist/app-Z2HJCIUJ.js`. Limite do método: os ouvintes entram
depois do login, então o próprio login e o carregamento inicial anterior à
instrumentação não estão cobertos; não há console de DevTools exposto por estas
ferramentas.

## Item 7 — regressão global do Caixa e Acessos

Owner, empresa A: a lista carrega as **19** sessões (print 01), todas legadas;
abrir “Detalhe” mostra resumo, reconciliação e movimentos da sessão (print 03);
as abas Pagamentos e Contas a pagar respondem “em breve”; Aprovações lista os 28
pedidos do tenant (print 09); Parcelas lista títulos com paginação. Nenhuma
resposta 5xx e nenhum erro de JS.

“Acessos”: Configurações → Administração de acessos → Cadastros abre, e Grupos e
Usuários carregam (print 05). Sem erro.

Contagens finais do owner: 19 sessões, 2 lotes (1 draft de A e 1 cancelado de B),
4 pontos, 28 aprovações — as mesmas do início da rodada, exceto os objetos que
criei e declaro abaixo.

## Mutações declaradas em hml

1. Ponto `QA Caixa B 261` (`01a2652e-3cac-708c-a2fe-d308ba5328ec`), sessão
   `01a2652e-3db1-7752-91a0-e68c7b9b90ac` (abertura e contagem R$ 10,00,
   fechada) e lote `01a2652e-a955-772b-802d-5132615b525f` (cancelado ao final,
   `cross_company_historical_count = 0`). Não há rota de exclusão para ponto nem
   para sessão fechada; ficam como fixture de QA.
2. Grupo `qa_261_b_operador` (`finance:read` e `finance:write` de tenant), criado
   só para provar o escopo com escrita. Foi desvinculado do restrito e do gestor
   do #259, teve as permissões esvaziadas e foi excluído (`DELETE` → 204). O
   restrito voltou a `context:read` + `finance:read`; o gestor do #259 voltou aos
   três vínculos originais.
3. Nenhuma aprovação, decisão, pagamento ou movimento foi criado. Nenhuma sessão
   foi aberta em ponto legado.

## Ressalvas

- **Item 1** usou uma sessão legada do tenant (sem CNPJ), porque as 19 sessões do
  hml são todas legadas e não existe sessão de CNPJ da matriz A. O teste cobre a
  regra “legado só no escopo global”, não o caso “sessão da empresa A”.
  **Fechado no reteste abaixo**, com sessão real do CNPJ A criada pela UI.
- **Item 2** prova o valor 0 coerente nas três rotas; o caso 1 só está provado
  localmente.
- **Item 4** não consegue contar pagamentos: o build não expõe leitura.
- **403**: não existe em hml um recurso de Caixa visível com empresa ativa
  divergente; nesse desenho a leitura converte escopo em 404
  (`requireFinanceVisibility`). O 403 foi exercitado pelo caminho que o contrato
  prevê — empresa ativa fora do escopo, no pedido de aprovação.

## Prints

Em `docs/qa/evidencias/261-a2-4dbfccc/`:

- `01-global-caixa-lista.png` — 19 sessões, owner.
- `02-global-abrir-caixa-pontos.png` — seletor com “Caixa legado”.
- `03-global-sessao-detalhe.png` — detalhe, conciliação e movimentos.
- `04-global-contas-a-pagar.png` — aba “em breve”.
- `05-global-cadastros-acessos.png` — Administração de acessos.
- `06-restrito-b-caixa-lista.png` — só a sessão de B, sem legado.
- `07-restrito-b-sessao-detalhe.png` — detalhe da sessão de B.
- `08-restrito-b-aprovacoes-vazio.png` — nenhum pedido pendente.
- `09-global-aprovacoes.png` — 28 pedidos do tenant.

## Reteste 2 — sessão real do CNPJ A contra o restrito a B

Fecha a lacuna do Item 1: em vez de sessão legada, uma sessão de caixa da matriz
A criada pela UI, com movimento, aberta e fechada, e o restrito a B tentando
alcançá-la por todos os caminhos.

### Objetos criados (permanecem em hml)

| Objeto | Id / valor |
| --- | --- |
| Ponto (matriz A) | `01a24734-5d97-7594-805b-d13a7a595af1` — DEMO-38a837ca Caixa |
| Sessão A | `01a26543-e83a-7e44-aeea-1c4bc312bc17` |
| Abertura | R$ 150,00, operador Ronaldo Davi, 11/12/2026 10:21 |
| Movimento | entrada R$ 42,50, “Recebimento de serviço funerário - contrato 261-A2” |
| Fechamento | contado R$ 192,50, diferença R$ 0,00, observação “Conferência do reteste 261-A2”, 10:25 |

Fluxo feito como uma pessoa faria: Financeiro → Caixa → “Abrir caixa” → ponto
DEMO-38a837ca → valor → “Abrir sessão”; “Registrar movimento”; “Fechar caixa”.
Prints 10, 11 e 12.

### Restrito a B (empresa ativa B, escopo `[B]`)

Listagem: `GET /v1/finance/cash-sessions?limit=100` devolve **1** sessão, só a de
B; a sessão de A **não aparece** (print 13). Repetido depois do fechamento:
continua 1, sem A.

Comparação com UUID inexistente `99999999-9999-7999-8999-999999999999`, com a
sessão de A **aberta** e depois **fechada**:

| Chamada | Sessão A | Inexistente | Igual? |
| --- | --- | --- | --- |
| `GET /cash-sessions/{id}` | 404 `FINANCE_REFERENCE_NOT_FOUND` | 404 idem | sim, só `traceId` |
| `GET /cash-sessions/{id}/reconciliation` | 404 idem | 404 idem | sim |
| `GET /cash-sessions/{id}/movements` | 404 idem | 404 idem | sim |
| `POST /cash-sessions/{id}/close` | 404 idem | 404 idem | sim |

`traceId`s (aberta): `7be95739…`/`586bfbb7…` (sessão), `7b4d9c1a…`/`b2bfeb2f…`
(conciliação), `173654b5…`/`92cea135…` (movimentos). (fechada):
`63ee5584…`/`e0cc3753…`, `2cd13312…`/`e0ad3664…`, `a6de6139…`/`1bea14f0…`,
`21238082…`/`5ea0282a…`. Status, `Content-Type` e corpo iguais; muda só o
`traceId`.

O `POST /close` exigiu `finance:write`, que o restrito não tem por papel. Para
testar o escopo puro, concedi `finance:write` **escopado à filial B** (grupo
DEMO Filial 0712, editado pela UI) e refiz a chamada: mesmo 404 acima. A
concessão foi removida ao final (grupo voltou à versão 6, só `context:read` e
`finance:read`; restrito conferido de novo com `context:read` + `finance:read`).

### Estado de A depois das tentativas

Owner global relendo a sessão: `200`, `status=closed`, `closed_at`
`2026-12-11T13:25:02.525548Z` (o mesmo do fechamento), `counted=19250`,
`expected=19250`, `difference=0`, observação preservada, **1** movimento.
Aprovações do tenant seguem **28**. Nenhuma tentativa do restrito alterou a
sessão, criou fechamento, aprovação ou movimento. O payload de sessão não expõe
`version`; o estado foi provado por `status`, `closed_at`, `counted`,
`difference` e movimentos.

### Lote do CNPJ A

Lote `01a24734-63b5-7de3-9d23-afacc4d5887a` (draft, matriz A, sessão
`01a24734-5fb9-7e16-8ce8-7710067c71e1`): o restrito lista **1** lote (o de B) e
não vê o de A. Detalhe do lote de A e de um UUID inexistente:
`404 FINANCE_REFERENCE_NOT_FOUND` idênticos (`0159ffff…`/`6b425434…`).
Conciliação da sessão do lote de A e de uma inexistente: `404` idênticos
(`6c58b957…`/`fe47b55a…`).

### Global e ruído

Owner: abre, movimenta e fecha a sessão de A sem erro; 46 respostas `200` e 2
`201` na sessão instrumentada. Nas duas abas: **0** erro de JS, **0** violação
de CSP, **0** resposta 5xx. No restrito, o único tráfego anômalo são os 404
esperados acima.

### Observações do reteste

- O restrito não tem rota de UI para abrir sessão por id; as comparações de URL
  direta foram feitas com o token real da sessão no navegador, como já declarado
  no parecer principal.
- A sessão de A nasceu aberta e foi fechada pelo owner; os dois estados foram
  testados contra o restrito.
- A concessão temporária de `finance:write` foi escopada à filial B e revertida;
  o grupo DEMO Filial 0712 voltou ao estado anterior.
- Prints 10 a 13 em `docs/qa/evidencias/261-a2-4dbfccc/`.

## Fecho

Sem commit, sem push e sem deploy. A senha do usuário de QA não está neste
documento.