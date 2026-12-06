# Parecer (revisão final) — ADR 0058 (financeiro)

**Veredito final: APROVADO.** As 6 decisões de Ronaldo (05/12/2026 — L4, L5,
L7, L8, L10, L11) foram gravadas corretamente no texto e nenhum AC desta
fatia permanece condicional. Não encontrei contradição nova introduzida por
este último rework.

Revisão por inspeção do working tree de `D:\dev\amparius` (HEAD `170fceb`),
sem commit: ADR 0058 (1.109 linhas, delta sobre a versão de 1.079 linhas já
aprovada). Não implementei nada e não alterei o ADR.

## 0. As 6 decisões de 05/12/2026 — confirmadas uma a uma

| Lacuna | Decisão registrada | Status |
| --- | --- | --- |
| L4 | Três permissões — `finance:approve_payment`, `finance:approve_cash`, `finance:approve_cash_batch` (`record_scope = all` por empresa) — mais segregação por trigger (`decided_by <> requested_by`) | **Confirmado** (`0058:298-301`, `0058:544-545`, trigger em `approval_decision` `0058:128`). AC-08/17/24 firmes (`0058:822-825`, `851-855`, `882-886`) |
| L5 | `billing_day` fixo por contrato, imutável após cadastro; suspensão/cancelamento sempre manuais; cancelamento não estorna gerado | **Confirmado** (`0058:374-375`, `0058:391`, `CHECK (billing_day BETWEEN 1 AND 28)` em `plan_contract` `0058:129`). AC-15 firme (`0058:845-848`) |
| L7 | `title.company_id` nullable, vindo do principal (não por JOIN), FK composta por tenant, backfill por migration, balde "sem CNPJ" | **Confirmado** (`0058:106`, `0058:141`). `payment.company_id`/`settlement.company_id` herdam do título do título quando nulo, com trigger de divergência (`0058:188-189`). AC-19 firme |
| L8 | `bank_account.opening_balance` + `opening_balance_at`, somado ao saldo inicial do horizonte | **Confirmado** (`0058:112`, `0058:514-517`). AC-18 firme (`0058:861-864`) |
| L10 | Estorno fora desta fatia; sem tabela/endpoint; `payment.amount > 0` sem excepcionar | **Confirmado** (`0058:1012`) — decisão de escopo, sem AC afetado nesta fatia |
| L11 | Limite do lote reaproveita `finance.cash_tolerance` com `scope = 'batch'`, mesma tabela, cadastro separado do `scope = 'session'` | **Confirmado** (`0058:120`, `0058:335`, `0058:473-476`). AC-24 firme (`0058:882-886`) |

Nenhuma das seis aparece mais como condicional em §15 (`0058:1006-1013`): a
tabela de lacunas lista as seis como "Decidida", com a seção do corpo e o AC
que passou a firme. §14/§18 (`0058:1027`, `0058:1097-1099`) repetem o mesmo
fechamento sem reabrir nenhuma.

## 0.1 Ponto verificado com atenção — `approval.company_id`

`approval` não marca `company_id` como nullable (diferente de `charge_rule`/
`payment_threshold`), o que à primeira vista pareceria quebrar para um
`payment_release` sobre um título do balde "sem CNPJ" (`company_id IS NULL`).
Não é contradição: `0058:190-191` define `approval.company_id` como "a
empresa do **principal que pediu**" (sempre resolvível, como `title.company_id`
também é resolvido via contexto da requisição), e não a empresa do título —
só exige coincidência com o sujeito **quando o sujeito tem empresa**. Sem
problema encontrado aqui.

## 1. Os 5 resíduos — confirmados um a um

| # | Status | Evidência |
| --- | --- | --- |
| R1 — rejeição do lote volta a `draft` e libera as sessões | **Fechado** | `0058:484-486`: estados `draft → pending_approval → closed → imported`; `pending_approval → draft` em rejeição. AC-34 (`0058:908-912`): "decisão `rejected` devolve `pending_approval` a `draft`... libera os itens... um novo pedido pode ser criado". `cancelled` a partir de `pending_approval` também aceito (`0058:877`, `0058:485-486`) |
| R2 — correção de contagem bloqueada com `409 CASH_SESSION_IN_BATCH` | **Fechado** | `0058:419-421`: enquanto a sessão estiver em lote (`draft`/`pending_approval`/`closed`), a correção responde `409 CASH_SESSION_IN_BATCH`; para corrigir, o lote precisa ser cancelado ou rejeitado+cancelado. AC-31 (`0058:893-897`) cobre: contagem em lote ativo → 409; depois de cancelar, a correção é aceita |
| R3 — passo 5 do §6.2 reescrito sem contradição | **Fechado** | `0058:456-460`: "**tenta fechar** o lote: calcula os totais; se houver `cash_tolerance`... o lote vai para `pending_approval`... senão, fecha (`closed`)". Sequência única, sem a frase conflitante da versão anterior |
| R4 — `UNIQUE (tenant_id, id)` em `approval`/`charge_rule` + FK para `identity.company` | **Fechado** | `0058:118`: `charge_rule` ganhou `UNIQUE (tenant_id, id)` ("pai de FK composta"). `0058:127`: `approval` ganhou `UNIQUE (tenant_id, id)` e FK composta para `identity.company`. `0058:150-151`: `charge_rule` e `payment_threshold` agora listadas com `(tenant_id, company_id) → identity.company` na tabela de FKs |
| R5 — `approval` guarda `expected/counted/difference` com sinal | **Fechado** | `0058:127`: colunas `expected_amount`, `counted_amount`, `difference_amount` nullable, com CHECK exigindo as três em `cash_close`/`cash_batch`; texto explícito "guardam o **snapshot com sinal** do momento do pedido". `0058:328-330` repete a regra para o close/import comparar os três valores |

## 2. Não bloqueantes da rodada anterior — amostra conferida

Não encontrei regressão nos itens que já havia marcado como fechados
(mapa D3/D4, códigos de AC-08/09, UNIQUEs, CHECKs, grants, contagem cega,
caixa zero, totais do lote, fixture do evento). Conferi também, nesta
rodada, dois que tinham ficado como resíduo não bloqueante:

- **Carência x multa:** `0058:226` agora condiciona a multa ao "primeiro
  pagamento com atraso **após a carência** (`d > c`)", e AC-35 (`0058:914-916`)
  testa carência de 5 dias isolada da multa. Fechado.
- **`cash_batch` `cancelled` a partir de `pending_approval`:** AC-26
  (`0058:876-878`) agora diz "`cancelled` é aceito a partir de `draft`,
  `pending_approval` ou `closed`, nunca de `imported`". Fechado, junto com R1.

## 3. Contradição nova — nenhuma encontrada

Verifiquei especificamente os pontos com maior risco de regressão ao somar
R1–R5: máquina de estados do lote (`0058:484-488`), invariante de totais
(`0058:181-187`, ainda "apenas itens ativos"), DDL das FKs compostas
(`0058:133-157`, consistente com as tabelas), e o fluxo de aprovação de caixa
(`0058:391-414`). Não achei nova ambiguidade nesses trechos.

## 4. O que não verifiquei

- Build, migration, teste de banco, bundle/latência — não há implementação
  nesta entrega.
- L1, L2, L3, L6, L9 (fora do escopo deste delta) — não verifiquei se seguem
  pendentes ou se foram decididas em outro lugar; o Líder só reportou L4,
  L5, L7, L8, L10, L11 nesta rodada.
- Consumo real do evento em produção (confirmei apenas o produtor no código
  e a ausência de consumidor no financeiro, como nas rodadas anteriores).
- Releitura linha a linha das ~900 linhas não citadas diretamente nos 5
  resíduos; a verificação foi dirigida aos pontos do pedido e aos trechos de
  maior risco de regressão, não ao ADR inteiro de novo.
- `git diff --check` não cobre o ADR 0058 por estar untracked; não há sinal
  de whitespace problemático na leitura.
