# Financeiro F0 — conferência em hml dos 11 cartões "Em homologação" (14/12/2026)

**Resumo: 6 PROVADOS, 5 PARCIAIS, nenhum "NÃO EXISTE" de backend.** O que está
parcial é a **tela** de AR, fluxo projetado e pontos/lote, e a **leitura de
teto/vigência**. Nada foi alterado no Trello nem no código.

**Método e limite.** Auditoria por navegador em `https://hml.amparius.com`
(web `app-5CXHQG2B.js`, ajuda 37), com o owner global e dois usuários de teste
(aprovador e restrito à filial), mais as rotas HTTP autenticadas da própria
sessão. **Não tenho acesso ao Trello**: o escopo de cada cartão foi tomado do
plano `docs/plans/financeiro-fila-2026-12-14.md`, do mapa
`docs/design/financeiro-mapa-funcional.md` e do ADR 0058, e conferido contra a
tela/API. Onde o cartão pedir algo além disso, fica "não provado".

## Tabela dos 11 cartões

| Cartão | O que cobre (inferido do plano/mapa/ADR) | Status | Prova (rota/tela) | Lacuna |
| --- | --- | --- | --- | --- |
| **rCM1RODT** | Campos do `payment` no histórico de baixas (FIN-SETTLE-FIELDS) | **PROVADO** | `GET /titles/{id}/settlements` devolve `method`, `reference`, `bank_account_id`, `cash_session_id`; baixa Pix com `reference` preenchida e os dois últimos `null`; UI mostra as colunas | Nunca observei `cash_session_id`/`bank_account_id` **preenchidos** (não houve baixa em dinheiro com sessão nem conta bancária cadastrada) |
| **EU7yi8VR** | Fuso e vigência de datas | **PARCIAL** | `paid_at` `2026-12-14T14:51:43Z` aparece como **14/12/2026, 11:51** ("horário de Brasília") e o rótulo do diálogo confirma o fuso; `POST /payment-thresholds` aceita `valid_from`/`valid_to` e devolve as datas | A **vigência efetiva** não pôde ser provada: ver achado 1 (lista de tetos vazia). Regra do dia inclusivo de `valid_to` não testada |
| **Hdbs4eyk** | Rotas de leitura financeira | **PROVADO** | 13 GETs autenticados 200: títulos, detalhe, parcelas, histórico, sessões, sessão, movimentos, conciliação, aprovações, pontos, lotes, tetos e `cash-flow` | `GET /v1/finance/payments` responde 404 — listagem de pagamentos é fatia futura (F2), não este cartão |
| **FgSfL5z0** | RBAC — permissões efetivas e segregação | **PROVADO** | Aprovador (read+approve, sem write): `POST /cash-sessions`, `/titles` e `/payments` → **403 PERMISSION_DENIED**; `GET /approvals` 200; decisão 200. Owner decidindo o próprio pedido → **403 SELF_APPROVAL_NOT_ALLOWED**. Restrito read-only: "Abrir caixa" desabilitado e sem "Nova conta" | Não testei um papel sem `finance:read` (nenhum usuário disponível com esse estado) |
| **h3gbHeOu** | FIN-03G — teto de aprovação com `valid_to` | **PARCIAL** | `POST /payment-thresholds` com `valid_from=2026-12-15`, `valid_to=2027-01-15` → **201** com as datas; período sobreposto → **409 PAYMENT_THRESHOLD_OVERLAP** | `GET /payment-thresholds` devolve **`items: []`** mesmo existindo teto que bloqueia criação por sobreposição (achado 1); sem tela de teto (F5) |
| **je2xJILe** | FIN-03B — contas a receber | **PARCIAL** | Backend: `GET /titles?direction=receivable` → 200 com 5 títulos (`open`, `partially_paid`) e `company_id`; API cria/lê AR | **Tela não existe**: aba "em breve", sem lista/detalhe/criação/baixa (etapa F1) |
| **vQwLv9Zj** | FIN-03C — contas a pagar | **PROVADO** | Aba com lista, filtros de situação e vencimento, cursor, total da página, detalhe e **Nova conta**; vazio "Nenhum título…"; escopo por CNPJ | Sem edição/cancelamento/exportação (fora do cartão) |
| **24IoB1sk** | FIN-03D — fluxo de caixa projetado | **PARCIAL** | `GET /cash-flow?company_id=…&horizon_days=7` → 200 com `daily_balance`, `entries`, `opening/closing_balance_cents`, `start_date`, `bank_balance_available` | **Sem tela** no web (etapa F4); nenhum menu/rota de UI |
| **Bfz5WRiE** | CAIXA-02 — pontos de caixa e lote de conferência | **PARCIAL** | `GET /cash-points` → 4 pontos; `GET /cash-batches` → 2 lotes; abertura por ponto funciona na tela | **Sem tela** de manutenção de pontos nem de lote/conferência (F5/F6); só a seleção de ponto na abertura |
| **b7foACu7** | FIN-03F — teto de baixa (aprovação) | **PROVADO** | Baixa de R$ 5,00 (≤ saldo) sem teto vigente → **409 APPROVAL_REQUIRED** com `approval_id`; aprovador aprova; **repetir** a baixa aplica e quita/baixa; baixa acima do teto gera pedido e a tela mostra "Repetir baixa" | Teto configurável pela UI (F5) |
| **w6F2fWxp** | Detalhe e baixa do título | **PROVADO** | Detalhe com total/pago/saldo/parcelas/histórico; baixa **total** (R$ 123,45 → Pago) e **parcial** (R$ 5,00 de R$ 5.000,00 → **Parcialmente pago**, saldo R$ 4.995,00); histórico com data/forma/referência; botão desabilitado "Parcela sem saldo" | Sem estorno/edição (fatia futura) |

## Achados

1. **Médio — `GET /payment-thresholds` vazio com teto existente.** Passo:
   `POST /v1/finance/payment-thresholds` com `amount_cents=1000`,
   `valid_from=2026-12-01`, `valid_to=2026-12-31`, empresa A → **409
   PAYMENT_THRESHOLD_OVERLAP** ("já existe teto vigente nesse período para esta
   empresa"); em seguida `GET /v1/finance/payment-thresholds` (com e sem
   `company_id=A`) → **200 `items: []`**. Ou seja, a criação reconhece um teto
   vigente que a leitura não devolve. Consequência: não é possível conferir o
   teto efetivo nem a vigência (cartão h3gbHeOu/EU7yi8VR). Precisa de
   investigação no backend (RLS/escopo/filtro de data).
2. **Baixo — campos de payment nunca vistos preenchidos.** `cash_session_id` e
   `bank_account_id` vêm nulos em todas as baixas observadas; não há conta
   bancária cadastrada e não fiz baixa em dinheiro com sessão aberta. O contrato
   prevê nulo nesses casos, mas o caminho "preenchido" não foi provado.
3. **Baixo — dia inclusivo de `valid_to`** não foi testado (exigiria baixas em
   datas civis de fronteira).
4. **Coerência com o plano:** AR, fluxo projetado e pontos/lote têm backend e
   não têm tela; isso está previsto nas etapas F1–F6 e **não é regressão**.

## O que um cartão "provado" ainda não cobre

- rCM1RODT: falta o caso com sessão de caixa/conta bancária preenchida.
- FgSfL5z0: falta papel sem `finance:read` e teste de grupo com permissão
  restrita a um CNPJ (B foi testado antes, em 14/12).
- Hdbs4eyk: rotas 200, mas contratos de paginação/erro não foram exercitados.

## O que falta para o Financeiro (para a fila)

- **F1** Contas a receber na tela (backend existe; UI "em breve").
- **F2** Pagamentos (listagem/CSV/estorno).
- **F4** Fluxo projetado na tela (backend `cash-flow` já responde).
- **F5/F6** Configuração de teto/tolerância e pontos/lote na tela.
- Corrigir a leitura de tetos (achado 1) antes de F5.

## Dados de teste criados (permanecem em hml)

- Teto `01a27507-7462-7828-8c21-a813d34f6dda` (empresa A, R$ 20,00,
  15/12/2026 a 15/01/2027).
- Pedido `01a27508-d50a-7f2f-bf2e-dde364d7af44` (baixa parcial de R$ 5,00),
  aprovado pelo aprovador.
- Pagamento parcial `01a27509-c0cd-7410-aed0-5a0ba55b7210` no título
  `01a2474b-b3cf-717e-809e-c5d48eca0204` (R$ 5,00 de R$ 5.000,00; saldo
  R$ 4.995,00).
- Título `01a26b31-4e7d-7d61-992d-15045d780331` pago integralmente (R$ 123,45).

## Não testado ou não provado

- Descrições reais dos cartões no Trello (sem acesso).
- `valid_to` inclusivo, `cash_session_id`/`bank_account_id` preenchidos, papel
  sem `finance:read`.
- Lote de conferência ponta a ponta na UI (não existe) e projeção na UI.

## Prints

Em `docs/qa/evidencias/financeiro-f0-2026-12-14/`: 01 baixa parcial com
histórico e fuso, 02 baixa acima do teto com pedido, 03 Contas a pagar,
04 Contas a receber "em breve", 05 Pagamentos "em breve", 06 Aprovações com
selo, 07 abas em 374 px. As demais evidências (rotas e JSON) estão descritas
acima com rota e valores.

Sem commit, push ou deploy.
