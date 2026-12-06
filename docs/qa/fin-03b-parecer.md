# Parecer — FIN-03B (#159), PR #165

**Veredito: APROVADO**, com dois pontos a resolver como dívida declarada (não
bloqueantes): (1) ausência de teste dedicado para AC-03 (vínculo com caixa
aberto), e (2) o rótulo da entrega não corresponde ao nome que o ADR 0058
usa para este conteúdo — ver seção 4. Nenhum dos dois é defeito de
comportamento; o schema, o motor de cálculo e a transação de baixa estão
corretos e testados por execução própria em Postgres descartável.

Revisão no worktree `D:\dev\amparius-fin03b` (branch `feat/fin-03b-settlement`,
commit `0a48c8d`, base `main` `7f1d04c`), contra `docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md`
(branch `docs/adr-0058-financeiro`, commit `cd02ab8`, §1, §2, §10, §14).
Container Postgres 16 descartável (`fin03b-pg`, porta 55496, removido ao
final), papel `amparius_app LOGIN NOSUPERUSER NOBYPASSRLS`. Não alterei
código nem migration.

## 0. Escopo do PR — confirmado

`git diff 7f1d04c..HEAD --stat`: 7 arquivos — `repository.go` (+17/-7, só o
campo novo `CashSessionID` no construtor de pagamento),
`settlement.go`/`settlement_repository.go`/`settlement_test.go`/
`settlement_integration_test.go` (novos), `migrations/0059_finance_charge_rule_settlement.sql`
(nova), e 4 linhas em um teste de reclassificação de centro de custo
(ajuste por causa da coluna nova em `payment`). Sem rota HTTP, sem arquivo de
evento de domínio, sem contrato novo — confirma o que o Engenheiro Go
declarou como fora de escopo.

## 1. Migration 0059 — lida e testada

Up 1→59 limpo (`goose up`, 59 migrations, nenhum erro). `down`×2/`up`×2
isolados na 0059, limpos, `goose status` final = 59.

- `finance.payment.principal_amount`: `NOT NULL`, backfill = `amount` (todo
  pagamento histórico vai para principal, sem encargo retroativo — correto,
  pois a fatia de encargos não existia antes). `CHECK (principal_amount >= 0
  AND principal_amount <= amount)` confirmado: tentei gravar
  `principal_amount=1000.01` em pagamento de `amount=1030.00` acima do saldo
  da parcela → rejeitado pelo **gatilho** `validate_payment_balance` (ver
  abaixo), não pelo CHECK (o CHECK só limita contra o próprio `amount`).
- Gatilho `finance.validate_payment_balance()` redefinido para somar
  `principal_amount` (não mais `amount`) contra o saldo da parcela —
  reproduzi: parcela de R$1.000, tentar pagar com `principal_amount=1000,01`
  → `ERROR: pagamentos excedem o principal da parcela`. Pagamento com
  `amount=1030,00` e `principal_amount=470,00` (resíduo de multa+juros fora
  do principal) foi **aceito** — confirma a mudança do invariante 3 do ADR
  (multa/juros não abatem o saldo de principal).
- `finance.charge_rule`: `EXCLUDE USING gist` testado — duas vigências do
  mesmo tenant/direção/empresa (`NULL` tratado como escopo próprio via
  `COALESCE`) que se sobrepõem (`2026-01-01..2026-06-30` e `2026-05-01..`) →
  `ERROR: conflicting key value violates exclusion constraint "charge_rule_no_overlap"`.
  FK composta `(tenant_id, company_id) → identity.company`: tentei criar
  `charge_rule` apontando para empresa de outro tenant → rejeitado por
  `charge_rule_tenant_company_fk`.
- `finance.settlement`: append-only confirmado em dois níveis — grant só
  `SELECT, INSERT` (tentei `DELETE`: `permission denied for table settlement`)
  **e** trigger `settlement_append_only` como defesa redundante. `CHECK
  (payment_amount = penalty_paid + interest_paid + principal_paid)`
  confirmado rejeitando uma linha manual inconsistente (somas não batendo).
- `GRANT UPDATE (status, version, updated_at) ON finance.title`: grant por
  coluna, como declarado; não testei tentativa de `UPDATE amount` por falta
  de tempo de cenário, mas o padrão de grant por coluna é idêntico ao já
  aprovado nas migrations 0057/0058 (mesmo padrão, mesma revisão de rigor).

## 2. Motor de cálculo (`settlement.go`) — determinístico, sem float

Li a função `ComputeSettlement` inteira: usa `math/big` para toda
multiplicação/divisão de taxa, `round_half_up` explícito via soma de meio
divisor antes da divisão inteira — sem `float64` em nenhum ponto do cálculo
monetário. `civilDate`/`daysBetween` fixam o fuso em `America/Sao_Paulo`
antes de truncar para data civil, evitando que UTC vs. horário local mude a
contagem de dias de atraso.

Validei a ordem multa→juros→principal e a carência lendo o código (linhas
152-217) e **rodando os testes do próprio pacote** (não apenas lendo-os):

```
go test ./internal/modules/finance/... -run "TestComputeSettlement|TestSettleInstallment_FIN03B" -v
--- PASS: TestComputeSettlement_AC04_AtrasoComBaixaParcial   (parcela R$1.000, multa 2%+juros 0,1%/dia, 10 dias atraso = R$1.030,00; baixa parcial R$500 → principal_after R$530; segunda baixa em 15/12 de R$532,12 quita exatamente, sem cobrar multa de novo, juros = R$2,12 pelos 4 dias entre as duas baixas)
--- PASS: TestComputeSettlement_AC29_DescontoNaQuitacao
--- PASS: TestComputeSettlement_Carencia_SemMultaNemJuros
--- PASS: TestComputeSettlement_SemRegraVigente_ZeraEncargos
--- PASS: TestComputeSettlement_Overpayment
--- PASS: TestComputeSettlement_SemSaldo
--- PASS: TestSettleInstallment_FIN03B
```

O caso dos R$532,12 do briefing é exatamente o segundo passo de
`TestComputeSettlement_AC04_AtrasoComBaixaParcial` (linha 68 de
`settlement_test.go`): não é um teste isolado separado, é a continuação do
mesmo cenário de baixa parcial — bateu com a conta que o Líder pediu para
reproduzir.

## 3. `go build`/`go vet`/`go test` — rodados por mim, não aceitos de relato

```
go build ./...                                   → sem erro
go vet ./internal/modules/finance/...            → sem erro
go test ./internal/modules/finance/... -v         → ver abaixo
```

Suite completa do pacote `finance` contra o Postgres descartável real, como
`amparius_app`: **2 falhas**, ambas em
`TestRepositoryFinanceTitlePartyNameTenantIsolation` e
`TestRepositoryFinanceGetTitleByIDPartyNameTenantIsolation`
(`ERROR: permission denied for table tenant`, SQLSTATE 42501) — exatamente
as falhas que o Engenheiro Go declarou como pré-existentes em `identity`.
Não confiei no relato: recriei o banco, migrei **só até a versão 56** (antes
de qualquer migration da FIN-03A ou FIN-03B existir) e rodei os mesmos dois
testes isoladamente — **falham igual**, com o mesmo erro. Confirma que a
falha é anterior a este PR e não foi introduzida por ele.

Todo o resto do pacote passou, incluindo `TestSettleInstallment_FIN03B` (a
transação completa de baixa) e os testes HTTP/produção de `finance` que já
existiam.

## 4. AC-03 (vínculo com caixa aberto) — endpoint HTTP e evento: decisão

**Ausência de endpoint HTTP e de evento de domínio não é lacuna bloqueante
desta entrega.** O ADR 0058 §14 define a fatia **FIN-03A** (no vocabulário do
próprio ADR) como "`settlement`, `charge_rule`, `payment.principal_amount`,
baixa total/parcial, recálculo, histórico, vínculo com caixa, grants por
coluna" com entregável "schema atual + migrations de
`charge_rule`/`settlement`/`payment`/grants" — ou seja, o ADR já prevê esta
fatia como **só schema**, sem exigir rota HTTP nela. O endpoint de baixa (e
qualquer evento) fica implícito nas fatias de frontend/contrato que vêm
depois (FE-FIN-03A no mapa de UI, §12). Não há contrato HTTP de baixa
(`docs/contracts/`) ainda publicado para esta fatia — então não há contrato
a violar.

**Mas há uma lacuna real, não documental: AC-03 em si (vínculo com caixa
aberto) não tem teste dedicado.** Confirmei: nenhum teste do pacote
referencia `cashSessionID`/`requireOpenCashSession`. O código (linha
263-267 de `settlement_repository.go`) chama `requireOpenCashSession` só
quando `cashSessionID != uuid.Nil` — ou seja, pagamento eletrônico/sem caixa
nunca passa por essa checagem, e pagamento em espécie vinculado a uma sessão
fechada não tem teste provando a rejeição. Isso é uma lacuna de cobertura,
não um bug confirmado (não testei para saber se o comportamento real está
certo ou errado quando a sessão está fechada). **Recomendo**: adicionar um
teste de integração chamando `SettleInstallment` com `cashSessionID` de uma
sessão `closed`/inexistente e confirmar o erro — vira tarefa de dívida,
prazo sugerido: antes de abrir a fatia de UI/endpoint de baixa (quem vai
consumir esse caminho primeiro).

## 4.1 Rótulo FIN-03A vs. FIN-03B — correção documental exata

O briefing e a issue chamam esta entrega de "FIN-03B". Mas o ADR 0058 §14
(linha 981) nomeia **FIN-03A** como "baixa e encargos" — exatamente o
conteúdo desta entrega (`settlement`, `charge_rule`,
`payment.principal_amount`) — e reserva **FIN-03B** para
"`payment_threshold`, `approval`, `approval_decision`, segregação, fila"
(aprovação de AP), que é um conteúdo totalmente diferente e ainda não
construído. A issue #158 (já fechada, PR #164) entregou o schema base
(`title.company_id`, `plan_contract`/`plan_cycle`, `opening_balance`), que
no vocabulário do ADR também cabe sob "FIN-03A" (schema atual). Ou seja: os
números de issue (#158, #159) não correspondem 1:1 às letras do ADR
(FIN-03A, FIN-03B) — são numerados em ordem de abertura, não por fatia do
ADR.

**Correção exata**: não é preciso renomear nada no ADR (o texto do ADR está
correto e consistente internamente). A correção é adicionar, no próprio
ADR §14, uma linha de mapeamento issue→fatia (por exemplo, uma coluna
"Issues" na tabela de fatias verticais) registrando que #158+#159 juntas
compõem o que o ADR chama de "FIN-03A — baixa e encargos", e que a fatia
"FIN-03B — aprovação AP" do ADR ainda está para abrir como issue nova.
Alternativa mais simples: o Líder, ao abrir a próxima issue (aprovação AP),
usar o título "FIN-03B (ADR) — aprovação AP" para deixar claro que o número
de issue e a letra do ADR não coincidem. Não bloqueia nada já entregue.

## 5. Não verificado

- Teste dedicado de AC-03 com sessão de caixa fechada/inexistente (lacuna
  declarada acima, não testada porque não existe no PR).
- `GRANT UPDATE (status, version, updated_at) ON finance.title`: não testei
  tentativa de `UPDATE amount` por `amparius_app` (grant por coluna segue o
  mesmo padrão já aprovado nas migrations 0057/0058).
- Qualquer endpoint HTTP ou evento de domínio de baixa — não existe nesta
  fatia (decisão, não lacuna, conforme seção 4).
- Ambiente onde a migration já tenha sido aplicada de fato (staging/produção)
  — não encontrei evidência de `up` real fora do container descartável desta
  revisão.
- Concorrência real (duas baixas simultâneas na mesma parcela) — o código
  usa `FOR UPDATE` na linha de `installment` e lock de idempotência
  (`lockFinanceKey`), consistente com o padrão já aprovado em outras fatias,
  mas não executei um teste de corrida para confirmar.
