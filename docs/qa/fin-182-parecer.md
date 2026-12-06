# Parecer — PR #183 (fix/182-civil-date-rule, issue #182)

Revisão independente, sem alterar código, sem tocar a VPS. Base real:
`origin/main` em `8656647` (confirmado por `git merge-base`); PR toca 19
arquivos, 549+/35− (`git diff --stat`), **sem migration nova**.

## Execução própria (Postgres 16 descartável, worktree isolado em
`origin/fix/182-civil-date-rule`, commit `118ff1e`)

- `goose up` (célula + control plane): confirma versão **66** (control plane
  **4**) — igual ao `origin/main`, nenhuma migration adicionada pelo PR.
- `go build ./...`, `go vet ./...`, `git diff --check` → OK.
- `go test ./internal/modules/finance/...` → PASS.
- `go test ./internal/modules/entitlement/... ./internal/modules/controlplane/... ./internal/modules/funeral/...` → PASS.
- `go test ./...` (suíte inteira) → **1 falha**, `TestMigration0059BackfillsAppendOnlyPaymentTable`
  ("versao final = 66, quer 64"). Reproduzida também em `origin/main` sem o
  PR (mesmo worktree, mesma mensagem) — é assertiva hardcoded de contagem de
  migrations, defasada desde que migrations avançaram além da 64; **não
  relacionada ao PR #183** (o arquivo do teste não está no diff do PR).

## 1-7: verificação item a item

**1. build/vet/diff-check/testes (finance, entitlement, controlplane, funeral)**
Confirmado PASS em todos, como listado acima.

**2. Discriminância dos 4 pontos**
Reverti manualmente, no worktree, cada um dos 4 pontos para a régua antiga
(UTC) e confirmei que os testes específicos falham; depois desfiz a reversão
(`git checkout --`) e confirmei PASS de novo:
- `civilDate`/`civilDateSp` → `t.UTC()` em vez de `t.In(saoPauloLocation)`:
  `TestCashFlowStartDateUsesSaoPauloCivilDay` falha em 3 dos 4 casos (21:00:00,
  21:00:01, 23:59:59 BRT); `TestResolveChargeRuleUsesSaoPauloCivilDay` falha
  (usa a regra do dia 11 em vez da do dia 10).
- `resolveCashToleranceCents` (predicado `AT TIME ZONE` revertido para
  `$3::date` puro) → `TestResolveCashToleranceCentsUsesSaoPauloCivilDay` falha
  nos mesmos 3 casos (tolerância cai a 0 quando devia ser 5000).
- `licenseDate`/`civilDateSp` (entitlement) revertido → `TestLicenseDateUsesSaoPauloCivilDay`
  falha nos casos 23:59:59 e 21:00:00 BRT (licença expiraria 3h antes do fim
  do dia local).
Os 4 pontos são discriminantes de fato — não passam por acidente.

**3. Fronteiras por ponto e rule_id/rule_version**
`civil_date_test.go` (finance) e `civil_date_test.go` (entitlement) cobrem,
com instantes reais em UTC comentados em BRT: 21:00:00/21:00:01 BRT (ainda
dia local) e 23:59:59/00:00:00 BRT (virada) — 4 casos por tabela de teste,
exatamente a fronteira pedida. `TestResolveChargeRuleUsesSaoPauloCivilDay`
confirma que `rule_id`/`rule_version` da baixa às 22:00 BRT (01:00Z do dia
seguinte) batem com a regra vigente no dia local (10/03), não com a regra que
começa no dia seguinte (11/03) — testei e os ids realmente diferem na
fixture (`ruleNextDay.ID != ruleLastDay.ID`, checado no próprio teste).

**4. ModuleQuota não deslocada**
`licenseDay` tem o guard `isCivilDate` (`civil_date.go` entitlement, linhas
36-40): se o `time.Time` recebido já é meia-noite UTC, mantém como está;
só converte via `civilDateSp` quando é um instante real (ex.: `time.Now()`).
`TestLicenseDayKeepsCivilDateInput` prova isso: `licenseDate(2026-11-01T00:00:00Z)`
continua `"2026-11-01"`, não desloca para 31/10. Confirmei que os únicos
chamadores de `ModuleQuota` no código de produção não passam `time.Now()`
diretamente sem já ser uma data civil — risco teórico zero hoje, protegido
pelo guard mesmo se um chamador futuro passar um instante.

**5. time/tzdata garante o fuso; custo no binário**
Reproduzi em ambiente sem zoneinfo do sistema (esta máquina não tem
`/usr/share/zoneinfo`): um programa Go isolado com `_ "time/tzdata"` resolve
`America/Sao_Paulo` com sucesso; sem o import, falharia. Medi o custo real no
binário `cmd/api`: a diferença entre com/sem o import nos dois arquivos novos
é de **~2 KB**, porque `internal/modules/funeral/agenda.go` **já** importava
`time/tzdata` desde o commit `8b62c17` (#92, bem anterior a este PR) — o custo
de ~400 KB do `zoneinfo.zip` embutido já estava pago antes do #182. O PR não
adiciona custo relevante de binário.

**6. Sobras de `time.Now().UTC()`/`current_date` em regra de vigência**
Busquei em finance, entitlement, controlplane, funeral (Go) e relay (Rust,
único "worker" existente no repo — não há diretório `worker` Go separado
além de `cmd/worker`, que também passou PASS na suíte completa):
- `time.Now().UTC()` remanescente em finance (`approval_repository.go`,
  `cash_batch.go`, `repository.go`, `settlement_repository.go`) é só
  `RetentionUntil` de auditoria e um id de string — instantes absolutos, não
  comparação contra `valid_from`/`valid_to`; corretos em UTC.
- `funeral/repository.go:226` (`now := time.Now().UTC()` para
  `buildInstallments`) e `funeral/service_order.go:268` (`completedAt`) são
  geração de datas novas (parcelas de contrato, timestamp de conclusão), não
  resolução de regra de vigência contra uma tabela `valid_from/valid_to` —
  fora do escopo literal da #182/ADR 0058 §2.2, mas registro como observação
  não bloqueante: se o negócio espera que o vencimento da 1ª parcela caia no
  dia civil local (não no dia UTC) perto da virada das 21h, isso pode
  precisar da mesma régua no futuro. Não é regressão deste PR.
- Nenhum `CURRENT_DATE`/`current_date` sobrou em código Go dos módulos
  listados.
- Relay (Rust): nenhuma referência a `valid_from`/`valid_to` ou cálculo de
  "hoje" encontrada — não há lógica de vigência nesse código.

**7. Views do control plane (migration 0004)**
Confirmado: `migrations/control/0004_reporting_platform_views.sql` linhas
21-22 e 67-68 usam `current_date` diretamente contra `valid_from`/`valid_to`
de `entitlement.license_assignment`. Como `current_date` no Postgres segue o
fuso da sessão (tipicamente UTC em produção), essas views têm o mesmo defeito
de fundo que a #182 corrigiu no código Go. **Correção adequada é migration
própria** (a view precisaria de `(now() AT TIME ZONE 'America/Sao_Paulo')::date`
ou equivalente), que o Engenheiro Go corretamente não incluiu neste PR
(escopo é código Go, sem migration). Recomendo abrir issue separada —
não bloqueia #182/#183, mas é dívida real e explícita.

## Contradições novas / regressões

Nenhuma encontrada. O PR é coeso com a decisão de régua única
(America/Sao_Paulo, ADR 0058 §2.2) e não introduz ambiguidade nova nos pontos
tocados.

## Veredito

**APROVADO.** Os 4 pontos corrigidos (resolveChargeRule, resolveCashToleranceCents,
cashFlowStartDate, entitlement licenseDay/licenseDate/todaySaoPaulo) são
discriminantes de fato (reproduzi a falha com a régua antiga e o PASS com a
nova), cobrem as fronteiras corretas (21:00:00/21:00:01 e 23:59:59/00:00 BRT),
preservam o `rule_id`/`rule_version` corretos na virada de dia local, não
deslocam datas já civis (`ModuleQuota`), o `time/tzdata` embutido funciona sem
zoneinfo do sistema e tem custo adicional desprezível (o funeral já pagava o
custo desde #92), e não há sobra de `time.Now().UTC()`/`current_date` contra
regra de vigência nos módulos revisados além do já declarado pelo próprio
Engenheiro Go.

**Lacunas não bloqueantes (registradas como dívida, não como blocker deste PR):**
1. Views do control plane (migration 0004) usam `current_date` direto —
   mesmo defeito de fundo, precisa de migration própria; recomendo issue
   separada.
2. `buildInstallments` em `funeral/repository.go` usa `time.Now().UTC()` para
   datar a 1ª parcela do contrato — não é regra de vigência no sentido do ADR,
   mas pode merecer a mesma régua se o negócio exigir vencimento no dia civil
   local; não investiguei requisito de negócio para isso, fica como pergunta
   aberta, não como defeito confirmado.
3. `TestMigration0059BackfillsAppendOnlyPaymentTable` falha tanto no PR quanto
   em `origin/main` sem o PR — pré-existente, dívida de teste (assertiva de
   contagem de migrations desatualizada), não relacionada à #182.

Não verifiquei: comportamento em runtime real da VPS/hml (análise feita
inteiramente em Postgres descartável local e build local); se há requisito de
negócio explícito para a data de vencimento da 1ª parcela do funeral seguir o
dia civil local (item 2 acima).
