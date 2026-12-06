# Parecer — FIN-03G (#176 / PR #181): vigência do teto pela data civil de America/Sao_Paulo

**Veredito: APROVADO para merge.**

O predicado novo está correto contra o ADR 0058 §2.2 e o contrato, os três
instantes do caso (e) se comportam como alegado, o mutante UTC falha onde deve,
o fail-closed (AC-10) permanece e não há regressão nos outros casos nem em
FIN-03B/FIN-03C. Nenhum dos três achados do item 4 do PR é bloqueante para este
merge. Ficam duas ressalvas **não bloqueantes**: uma lacuna de cobertura do lado
`valid_from` e um ajuste de coerência do ADR §3; e a #182, que cobre os três
achados, precisa de um item a mais e de critérios de aceite por ponto.

Revisão do head `802455a` (branch `fix/fin-03g-threshold-validity`, 2 commits
sobre `1de252f`), diff de 3 arquivos (+461/−1): `approval_repository.go`,
`docs/contracts/finance-titles-payments-v1.md` e o teste HTTP novo. `main` hoje
está em `81defce` (só documentação depois de `1de252f`); o merge simulado
`81defce + 802455a` é limpo (tree `dc17b13`). Nenhum arquivo do PR foi alterado;
a VPS e hml não foram tocados.

## 1. Evidência própria

Banco novo `pr181_test` no cluster PostgreSQL 16 do `docker-compose` local
(criado vazio, sem dump), `goose -dir migrations ... up` de 1 a 66
(`successfully migrated database to version: 66`). O papel de aplicação foi
conferido como `amparius_app | rolsuper=f | rolbypassrls=f`.

| Verificação | Resultado |
| --- | --- |
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `git diff --check 1de252f..802455a` | exit 0 |
| `go test ./internal/modules/finance/... -count=1` | `ok ... 19.008s` |
| `go test ./internal/modules/finance -count=1 -v` | **31 PASS, 0 FAIL, 0 SKIP** |
| Dirigidos: `FIN03G`, `PayableApprovalGate` (AC-10), `SettleInstallment_FIN03B`, `Approval_FIN03C` | todos PASS |

Nota de ambiente (não é do PR): no cluster local, conexões vindas do host caem
na regra `scram-sha-256` do `pg_hba` (o `trust` vale só para 127.0.0.1 dentro do
container). Para os testes rodarem pelo host, ajustei a senha do papel
`amparius_app` **nesse cluster local**; nenhum arquivo do repositório foi
alterado por isso.

## 2. (a) Predicado novo e inclusividade — confere

- **ADR 0058 §2.2** (linhas 210-218): a regra é resolvida pela "data do
  pagamento (fuso `America/Sao_Paulo`, convertida para UTC no armazenamento)".
  A convenção é explicitamente de **data civil local**, não do dia UTC.
- **Modelo**: a migration `0060` cria `valid_from date NOT NULL` e `valid_to
  date`, com `EXCLUDE USING gist (... daterange(valid_from, COALESCE(valid_to,
  'infinity'::date), '[]') WITH &&)` — `'[]'` é **inclusivo nas duas pontas**,
  o que casa com `valid_from <= d` e `valid_to >= d`.
- **Código** (`internal/modules/finance/approval_repository.go:104-106`):
  `valid_from <= (($2::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date` e
  `(valid_to IS NULL OR valid_to >= (($2::timestamptz) AT TIME ZONE
  'America/Sao_Paulo')::date)`. `AT TIME ZONE` sobre `timestamptz` devolve o
  relógio de parede local; `::date` trunca no dia civil. O `$2` é o `paidAt`
  cru, único chamador em `SettlePayableInstallment` (linha 626), sempre um
  instante — não há risco de um valor "date à meia-noite UTC" ser deslocado.
- **Contrato** (`docs/contracts/finance-titles-payments-v1.md:219-223`): diz
  exatamente "data civil do pagamento em America/Sao_Paulo (o `paid_at`
  convertido para o fuso do módulo antes de virar data ...), com `valid_from` e
  `valid_to` inclusivos". Consistente com o ADR e com o código.

Prova SQL independente, com uma linha real de teto em `2026-03-11..2026-03-12`:

| Instante do pagamento | Dia civil local | Teto vigente (predicado novo) | Teto vigente (UTC) |
| --- | --- | --- | --- |
| 10/03 23:30 BRT | 2026-03-10 | **não** | sim (errado) |
| 11/03 00:00 BRT | 2026-03-11 | sim | sim |
| 12/03 23:59 BRT | 2026-03-12 | sim | **não** (errado) |
| 13/03 00:00 BRT | 2026-03-13 | não | não |

A janela efetiva passa a ser exatamente `[11/03 00:00 BRT, 12/03 23:59:59 BRT]`,
provando a inclusividade dos dois limites. Efeito colateral positivo: `GET
/v1/finance/payment-thresholds` já usava `civilDate(time.Now())`
(`payment_threshold_http.go:104-106`); antes o GET mostrava o teto vigente no
dia local e o gate negava a baixa — o PR alinha os dois.

**Ressalva não bloqueante (documentação):** o ADR §3 (teto, linhas 285-330) não
fixa a régua de data; o contrato cita o §2.2, que é a seção de
`finance.charge_rule`. A extensão por analogia é correta e é o que o contrato
passa a normatizar, mas vale uma linha no §3 dizendo que o teto também usa a
data civil de America/Sao_Paulo, para o ADR não ficar dependente de inferência.

## 3. (b) Caso (e) nos três instantes — reproduzido

Teste `TestFinancePaymentThresholdsHTTP_FIN03G`, linhas 370-384; teto de um
único dia, `valid_from = valid_to = 2026-03-10`:

| Instante enviado | Dia civil local | Resultado observado |
| --- | --- | --- |
| `2026-03-10T23:59:59-03:00` | 10/03 | **201** (baixa sem aprovação) |
| `2026-03-11T02:00:00Z` (23:00 BRT do dia 10) | 10/03 | **201** |
| `2026-03-11T00:00:00-03:00` | 11/03 | **409 `APPROVAL_REQUIRED`** |

Mutante descartável (worktree separado em `802455a`, trocando apenas
`'America/Sao_Paulo'` por `'UTC'` nos dois lados do predicado, nunca no PR):

```text
--- FAIL: TestFinancePaymentThresholdsHTTP_FIN03G
    payment_threshold_http_test.go:377: status=409, esperado=201,
    corpo={"code":"APPROVAL_REQUIRED",...}
```

A linha 377 é exatamente a asserção do primeiro instante: com a régua UTC,
`23:59:59-03:00` já é 11/03 em UTC e o teto de 10/03 deixa de valer — o teste
discrimina as duas réguas como alegado. Restaurado e rodado de novo limpo:
`ok ... 2.144s`.

## 4. (c) Fail-closed preservado (AC-10)

- `TestFinancePaymentsHTTP_PayableApprovalGate` cobre **sem nenhum teto**
  (baixa de R$ 50,00 → `409 APPROVAL_REQUIRED`, `payment` count = 0) e **teto
  futuro** (`valid_from` 2099 → 409), além do caminho acima do teto. Passou.
- No código, `resolvePaymentThresholdCents` devolve `nil` quando não há linha
  vigente e `SettlePayableInstallment` trata `nil` como "sempre exige
  aprovação". O novo predicado só reduz a janela aos limites do contrato; não
  cria caminho de baixa sem teto.
- O terceiro instante do caso (e) é a prova de "teto expirado" no caminho HTTP:
  409 e nenhum pagamento gravado.

## 5. (d) Sem regressão

Os 31 testes do pacote `finance` passaram, sem skip: inclui os casos (a) a (d) e
(f) do teste novo (RBAC configurar×aprovar, 404 de PATCH inexistente,
isolamento entre tenants, precedência empresa>tenant, corrida de sobreposição
201+409) e as suítes que tocam baixa e teto: `FIN03B` (settlement) e `FIN03C`
(approval). O caso (f) é concorrente e passou estável nas duas execuções.

## 6. (e) Os três achados do item 4 — fora do escopo, nenhum bloqueante

| # | Local | Efeito | Pré-existente? | Bloqueia #181? |
| --- | --- | --- | --- | --- |
| 1 | `resolveChargeRule` (`settlement_repository.go:169-180`), recebe `paidAt` cru | regra de encargos escolhida com corte às 21:00 BRT: no último dia de `valid_to` a regra "some" às 21:00 | sim (arquivo não tocado) | não |
| 2 | `resolveCashToleranceCents` chamado com `time.Now().UTC()` (`cash_session.go:359`, `cash_batch.go:874`) | tolerância de caixa vira às 21:00 BRT, não à meia-noite local: diferença entre 21:00 e 00:00 pode exigir aprovação indevida | sim | não |
| 3 | `cash_flow.go:70` (`today := time.Now().UTC()`) | horizonte projetado começa às 21:00 BRT do dia anterior | sim | não |

Os três estão em arquivos que o PR não toca, em tabelas e caminhos distintos, e
não há migration. O PR não os agrava: ele **reduz** a divergência dentro da
baixa (o gate passa a seguir o contrato; o teto deixa de ter régua própria).
Nada aqui impede o merge nem exige nova rodada deste PR.

Risco residual que vale registrar (não é regressão): uma baixa às 22:00 BRT do
último dia de uma `charge_rule` usa o teto do dia local (correto) mas a regra de
encargos do dia seguinte (achado 1). É incoerência dentro da mesma requisição,
não erro novo — e é exatamente o que a #182 precisa fechar. Recomendação:
mergear a #181 e tratar a #182 como a **próxima fatia financeira**, não como
"dívida para depois".

## 7. (f) A #182 cobre os três achados? Quase

**Cobre bem:** nomeia os três pontos com o arquivo certo, explica o efeito, fixa
"sem migration", papel `amparius_app` sem SUPERUSER/BYPASSRLS e a regra de
"teste que falha na régua UTC e passa na de São Paulo". A lista de "sem defeito"
(PATCH de `valid_to`, filtros de listagem, GET de tetos) confere: o PATCH usa
`financeDate` (date puro), os filtros usam `$::date` e o GET usa `civilDate`.

**Falta para virar critério de aceite:**

1. **Ponto da mesma classe fora do finance, não nomeado.** A verificação
   "fora do módulo finance (relay, worker, conciliação)" é vaga. O padrão
   `time.Now().UTC()` → data também existe em **entitlement**: o checker faz
   `at.UTC().Format("2006-01-02")` (`entitlement/checker.go:147-150`), e
   `read.go:85,96` e `service.go:253,432` comparam `$::date`; os chamadores
   passam `time.Now().UTC()` (`controlplane/http.go:155,186`,
   `controlplane/visible_modules.go:105`, `funeral/http.go:123`). Efeito: uma
   licença com `valid_to` expira às 21:00 BRT do último dia (módulo some 3 h
   antes) e a ativação grava a data do dia seguinte local (`service.go:79-80`).
   Diferente do finance, o contrato de entitlement não declara a régua, então
   isso exige **decisão de produto** (data civil local ou UTC) antes de
   corrigir — não é o mesmo caso dos três, mas é o mesmo defeito de régua e a
   #182 deveria enumerá-lo em vez de deixar "verificar fora do finance".
2. **Onde corrigir.** A #182 diz "aplicar a mesma convenção", mas não onde.
   Para `cash_tolerance`, o certo é a conversão **dentro** de
   `resolveCashToleranceCents` (ou `civilDate` no call site com contrato
   explícito na função), senão o próximo chamador repete o erro.
3. **Resultado observável por ponto.** "Mesma convenção" não é aceite. Precisa
   dizer, por exemplo: tolerância troca exatamente às 00:00 BRT; `startDate` do
   fluxo = dia civil local; `rule_id` escolhido para pagamento às 22:00 BRT do
   último dia. Sem isso, o teste pode passar medindo só a conversão.
4. **Regressão do `charge_rule` deve assertar a regra escolhida** (`rule_id` /
   `rule_version`), não apenas a data.
5. **Fragilidade de teste (menor):** `cash_batch_integration_test.go:758` usa
   `CURRENT_DATE - 1`, dependente do fuso da sessão do Postgres. Não é
   produção, mas pode mascarar o próprio defeito ao testar a tolerância.
6. **Relay/worker:** não encontrei em `relay/*.rs` ocorrência de
   `America/Sao_Paulo`, `NaiveDate` ou `valid_from` — não há evidência de régua
   de vigência lá, mas isso **não é prova exaustiva**; mantenho como não
   verificado.

## 8. O que não verifiquei

- hml e VPS (dono: CI/CD); nenhum deploy, nenhuma rota de borda.
- `go test ./...` do repositório inteiro: rodei só o módulo `finance` (escopo da
  fatia) e `go build/vet ./...`.
- Comportamento de data no relay Rust e no worker de ponta a ponta.
- Dados reais de produção.
- Execução em Linux/CI: a evidência é local, Windows, PostgreSQL 16 em container.

## 9. Recomendações com critérios de aceite

**Para mergear:** nada pendente.

**Não bloqueantes, para entrar junto ou na sequência:**

1. Cobertura do lado `valid_from` no teste HTTP: teto com `valid_from = D`,
   baixa em `D-1T22:00:00-03:00` deve dar **409** (o predicado UTC daria 201).
   *Aceite:* o caso falha com o mutante UTC e passa com o código atual; já
   provado no SQL deste parecer, falta a asserção HTTP.
2. Uma linha no ADR 0058 §3 dizendo que a vigência do teto é a data civil de
   America/Sao_Paulo. *Aceite:* ADR e contrato descrevem a mesma régua sem
   depender de analogia ao §2.2.
3. Na #182: incluir entitlement como item explícito (com a decisão de produto
   sobre a régua), mover a conversão para dentro dos resolvedores, e escrever o
   resultado observável de cada ponto. *Aceite:* cada item da #182 tem um
   instante discriminante (21:00:00 vs 21:00:01 BRT) e um assert de efeito
   (tolerância/horizonte/`rule_id`), com o mutante UTC falhando.
