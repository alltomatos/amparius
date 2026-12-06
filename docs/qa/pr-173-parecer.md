# Parecer — PR #173 (fix/finance-title-installments)

Revisão independente, sem alterar código, sem tocar a VPS. Base real do PR:
`origin/main` em `697c1db` (confirmado por `git merge-base`), não a árvore que
eu tinha localmente desatualizada — o diff correto toca só 6 arquivos.

## Escopo (confirmado por `git diff origin/main origin/fix/finance-title-installments`)

- `internal/modules/finance/http.go` — `titlePayload.Installments` (opcional);
  `installmentsFromTitlePayload` aplica "sem parcela = uma à vista" e rejeita
  soma divergente com `VALIDATION_ERROR`.
- `internal/modules/finance/repository.go` — `CreateTitle` agora insere as
  parcelas (`insertTitleInstallments`) na mesma transação do `INSERT INTO
  finance.title`.
- `internal/modules/finance/production_http_integration_test.go`,
  `http_integration_test.go`, `cash_flow_http_test.go`,
  `cost_center_reclassify_http_integration_test.go` — testes.

**Sem migration, sem rota nova, sem tocar `/_dev/finance`.** Confirmo: os
campos `PrincipalAmountCents`, `ApprovalID`, `PointID`, `RequiresApproval`
que apareceram no meu primeiro diff vieram do meu `main` local desatualizado
(já mesclado via CAIXA-02/FIN-03C) — não fazem parte deste PR. Refeito o
diff contra `origin/main` atualizado, confirmado 6 arquivos/211+/47−.

## Execução própria (Postgres 16 descartável, role `amparius_app`
NOSUPERUSER NOBYPASSRLS, worktree isolado em `origin/fix/finance-title-installments`, commit `57260b1`)

- `goose -dir migrations postgres ... up` → OK até versão 63 (igual ao main;
  nenhuma migration nova).
- `go build ./...` → OK.
- `go vet ./...` → OK.
- `go test ./internal/modules/finance/... -count=1 -p 1` → **PASS** (27
  testes, incluindo `TestFinanceProductionHTTPPostgres` com o subteste novo
  "criação manual de título gera parcela (ADR 0058)" e seus 4 casos: sem
  installments → 1 parcela à vista com valor/vencimento do título; com
  installments → cria as informadas; soma divergente → 400 `VALIDATION_ERROR`
  sem criar título nem parcela (confirmado por contagem antes/depois);
  isolamento cross-tenant → 404 `FINANCE_REFERENCE_NOT_FOUND` para owner-b).
- `go test ./cmd/api/... ./internal/platform/...` → PASS.
- `go test ./internal/modules/identity/... -count=1 -p 1` → **PASS, 0
  falhas.** Não reproduzi as "5 falhas pré-existentes" relatadas pelo
  Engenheiro Go — em ambiente limpo (role recém-criada, grants de CI
  aplicados exatamente como em `.github/workflows/ci.yml`), identity passa
  por completo.
- `go test ./... -count=1 -p 1` (suíte inteira) → **PASS, 0 falhas.**
- `git diff --check` → limpo (só aviso de CRLF em `go.mod`, não é erro).

Nota de ambiente: usei os grants de fixture documentados em
`.github/workflows/ci.yml` ("Privilégios de fixture (somente CI)" — `GRANT
INSERT ON identity.tenant, identity.company, identity.establishment TO
amparius_app`), que não existem em produção/hml; sem eles, dois testes de
`finance` falham com `42501` por design (teste cria tenant diretamente). Isso
é esperado e não é defeito do PR.

## Checagem dos critérios 1-4 da demanda (docs/qa/hml-smoke-escrita-parecer.md §3)

1. `installments` opcional, lista de `{number, amount_cents, due_date}`,
   mesma transação — confirmado no código e no teste de integração HTTP.
2. Sem `installments`: cria 1 parcela à vista com `amount_cents` e `due_date`
   do título — confirmado (`installmentsFromTitlePayload`, zero `raw`) e
   testado.
3. Soma diverge de `amount_cents` → rejeita; verifiquei que a verificação é
   exata (`sum != titleAmountCents`), e o teste comprova que nada é criado
   (nem título, nem parcela) via contagem antes/depois no banco.
4. Testes cobrem os 3 casos (sem installments / com installments / soma
   divergente) mais isolamento por tenant — confirmado, 4 subtestes novos
   dedicados em `production_http_integration_test.go`.
5. Evento `finance.title.requested` — não alterado neste diff (nenhuma linha
   toca o módulo de outbox nem o consumidor); caminho de evento permanece
   intocado, como alegado.

Único ponto de atenção menor (não bloqueante): a numeração dos itens no
`titleInstallmentPayload` exige `Number > 0` e rejeita duplicado, mas não
exige sequência contígua a partir de 1 (ex.: `{1, 3}` é aceito). O ADR 0058
não especifica contiguidade explicitamente; registro como observação, não
como defeito, pois não há AC que a exija.

## Veredito

**APROVADO.** O defeito identificado no parecer anterior
(`docs/qa/hml-smoke-escrita-parecer.md`) está corrigido: título criado
manualmente agora sempre tem parcela, e a baixa (que exige `installment_id`)
volta a ser alcançável. Escopo do PR é exatamente o necessário — sem
migration, sem rota nova, sem tocar `/_dev/finance`. Suíte completa (finance,
cmd/api, platform, identity) PASS em Postgres real, em ambiente limpo
construído do zero.

O CI/CD pode agora repetir o smoke de escrita em hml (baixa abaixo/acima do
teto e o 409 `APPROVAL_REQUIRED`), assim que esta correção for publicada lá —
isso depende do deploy, que não me cabe decidir ou verificar aqui.

A dívida de grants `finance:approve_payment`/`approve_cash`/
`approve_cash_batch` **não é tocada por este PR** e segue aberta,
independente, como já registrado.

Não verifiquei: comportamento em runtime real da VPS/hml (análise feita
inteiramente em Postgres descartável local); se a correção já foi ou será
publicada em hml.
