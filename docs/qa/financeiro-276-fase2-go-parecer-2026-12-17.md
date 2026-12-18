# Parecer Go — #276 · Fase 2

**DEVOLVIDA. Caddy e Frontend ainda bloqueados.** Base `fc03d2e`, com o Go da #276 no working tree. A resolução granular, o PATCH, a auditoria da manutenção e parte da guarda de decisão estão presentes. O servidor ainda recusa toda escrita de tolerância antes do handler, os fechamentos não persistem a política aplicada e o contrato de replay e suspensão offline permanece incompleto. [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md) · [Desenho](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md) · [Aprovação de Dados](financeiro-276-fase1-dados-rerevisao-2026-12-17.md)

## Achados priorizados

1. **P1 — POST/PATCH de tolerância são inacessíveis no servidor real.** As duas rotas usam `AuthenticatedRoutes` com `Permission` vazia e sem `PermissionFunc`. A montagem do servidor passa essa configuração a `auth.Require`, que retorna 403 antes de autenticar ou chamar o handler. O teste de manutenção monta outro mux e usa `RequireAuthenticated` para permissão vazia, por isso fica verde. O GET também tem uma verificação estática de `finance:read` na empresa ativa antes da autorização da empresa alvo. Na coleção sem alvo, a consulta filtra só o escopo financeiro e não aplica a mesma verificação de leitura por empresa que usa no GET filtrado. **Aceite:** passar as rotas pelo servidor real, preservar autenticação/MFA/pver e autorizar a ação pelo alvo. Provar GET/POST/PATCH com permissão somente em B e A ativa, e equivalência de visibilidade entre listagem e consulta filtrada. Preservar a precedência 403 sem ação, 404 para referência invisível ou inexistente, 403 sem concessão no alvo e 409 para incompatibilidade de referências já visíveis. [Rotas](../../internal/modules/finance/production_http.go#L88) · [Montagem](../../internal/platform/http/server.go#L161) · [Recusa de permissão vazia](../../internal/platform/auth/middleware.go#L104) · [Mux do teste](../../internal/modules/finance/cash_tolerance_maintenance_integration_test.go#L31) · [Filtro da coleção](../../internal/modules/finance/cash_tolerance.go#L323)
2. **P1 — O close online recalcula a tolerância antes de consultar pedidos existentes.** No `CloseCashSession`, a busca pelo snapshot está dentro do ramo “diferença acima do limite vigente”. A chave de um pedido existente só é validada no helper de criação, depois da busca por snapshot. Logo, uma mudança de limite pode descartar o estado de aprovação do mesmo snapshot, e caminhos de retorno antecipado podem ocultar um conflito de chave. O D4.1 exige replay persistido → validação da chave do pedido → reuso do snapshot → política vigente para tentativa nova. **Aceite:** provar os desfechos pendente, aprovado e rejeitado após mudança de regra, conflito com chave já ligada a outro conteúdo e conclusão explícita com `approval_id` e chave própria, sem criar pedido extra. [Ordem atual](../../internal/modules/finance/cash_session.go#L555) · [Chave no helper](../../internal/modules/finance/cash_session.go#L761) · [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L690)
3. **P2 — Suspensão offline e status da decisão estão incompletos.** O Go bloqueia aprovação e rejeição da sessão `closed` antes do INSERT de decisão. Porém `RequestCashCloseApproval` ainda cria e audita pedido novo offline, o handler retorna 201 também para replay, e a projeção compartilhada de lista/detalhe/replay ainda pode marcar sessão offline pendente como `actionable=true`. O teste HTTP exige 201 nesses cenários. A guarda de decisão roda antes de `APPROVAL_ALREADY_DECIDED` e omite `subject_type`, embora a constraint atual aceite ambos os tipos de sujeito para os dois kinds de Caixa. **Aceite:** criação offline 403 e sem mutação/auditoria de sucesso, replay legado 200 com `actionable=false`/`CASH_CLOSE_AUTHOR_INDETERMINATE`, mesma representação no GET, e decisão com 404 → empresa ativa → 409 já decidida → guarda de tipo/vínculo/estado/autor. `APPROVAL_NOT_GRANTED` fica na conclusão quando o pedido/snapshot não pode ser usado. [Criação](../../internal/modules/finance/approval_repository.go#L482) · [Representação HTTP](../../internal/modules/finance/approval_http.go#L149) · [Projeção de estado](../../internal/modules/finance/approval_repository.go#L236) · [Ordem e guarda](../../internal/modules/finance/approval_repository.go#L669) · [Constraint de sujeito](../../migrations/0060_finance_payment_threshold_approval.sql#L67)
4. **P2 — Snapshots de tolerância ausentes em leitura, escrita e resposta.** O fechamento de sessão descarta `toleranceLevel`, e o lote descarta o nível ao chamar o resolvedor. Nenhum INSERT/UPDATE de Go persiste `tolerance_applied_cents`/`level` em pedido, sessão ou lote, e os serializers de 200/409 não os expõem. Gravar `performed_by` não preenche a política aplicada. **Aceite:** persistir o par na primeira decisão de tolerância, transportar o mesmo dado na retomada/replay e expor ambos os campos no 200/409. Provar fechamento direto, aprovação de sessão e de lote, mudança de configuração entre pedido e conclusão, legado com dois nulos e distinção de zero explícito/ausência. [Sessão](../../internal/modules/finance/cash_session.go#L567) · [Lote](../../internal/modules/finance/cash_batch.go#L1099) · [Resposta 409 de sessão](../../internal/modules/finance/cash_session_http.go#L82) · [Contrato](../contracts/finance-cash-sessions-v2.md#L773)
5. **P3 — Formatação pendente.** A comparação de `gofmt` após normalizar CRLF mostrou diferença real de alinhamento em `internal/platform/auth/auth.go`. As outras três diferenças de `gofmt -l` eram finais de linha. O build, vet e diff check passaram. O registro dos três erros de ferramenta do executor não estava no material do despacho, então este parecer registra o que foi observado nesta execução.

## Conferências que passaram

O resolvedor usa data civil de São Paulo e precedência ponto → empresa → tenant, com lote sem nível de ponto. Com a flag desligada, o resolvedor consulta apenas tenant-wide e a manutenção recusa alvos granulares. A descoberta de configuração cruza vínculo/grant no mesmo tenant/grupo, exige empresas compatíveis e exclui `own`; a verificação de escrita no repositório usa a empresa alvo. No mux de teste, passaram vigência, sobreposição, no-op com versão vencida, recuperação por `on_date` e a contagem de eventos de auditoria. Os bloqueantes acima incluem a montagem real do servidor e os contratos ainda ausentes, que o mux de teste não cobre. [Resolvedor](../../internal/modules/finance/cash_point.go#L225) · [Descoberta RBAC](../../internal/modules/identity/permissions.go#L184) · [Manutenção testada](../../internal/modules/finance/cash_tolerance_maintenance_integration_test.go#L18)

## Evidências locais

PostgreSQL 16.16 descartável, migrações até 0085, com `amparius_app` sem superusuário e sem bypass de RLS. A 0086 continuou pendente. Web, Caddy e HML estão fora deste parecer.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 85
> papel de aplicação
amparius_app|f|f
> go test ./internal/modules/finance -count=1 -v -timeout 55s -run 'Test(CashToleranceMaintenance|CashClose.*Guard|CashCloseOfflineApprovalHTTP|ApprovalReplayCarriesDecision|CashBatch_CAIXA02|CashSessionHTTPPostgres|ResolveCashToleranceCentsUsesSaoPauloCivilDay)'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.18s)
--- PASS: TestApprovalReplayCarriesDecisionPostgres (0.84s)
--- PASS: TestCashBatch_CAIXA02 (2.84s)
--- PASS: TestCashCloseDecisionGuardPostgres (0.65s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.96s)
--- PASS: TestCashSessionHTTPPostgres (1.02s)
--- PASS: TestCashToleranceMaintenancePostgres (1.45s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  8.225s
> go test ./internal/modules/finance/... -count=1 -timeout 175s -json
pass github.com/alltomatos/amparius/internal/modules/finance 121,646s
> go test ./internal/platform/auth ./internal/modules/identity -count=1 -timeout 95s
ok      github.com/alltomatos/amparius/internal/platform/auth  2.089s
ok      github.com/alltomatos/amparius/internal/modules/identity  56.165s
> go test ./internal/platform/http -count=1 -v -run '^TestAuthenticatedRouteRequiresGateAndComposesScope$'
--- PASS: TestAuthenticatedRouteRequiresGateAndComposesScope (0.07s)
ok      github.com/alltomatos/amparius/internal/platform/http  1.940s
> gofmt (comparação com finais de linha normalizados)
internal/platform/auth/auth.go
> git -c core.safecrlf=false diff --check
> go build ./...
go build ./... OK
> go vet ./...
go vet ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
```

**Veredito final: DEVOLVIDA.** Somente o parecer foi acrescentado. Sem alteração de código, commit ou push.

## Reteste da fase 2 — 17/12/2026

**DEVOLVIDA. Caddy/Frontend aguardam a correção dos dois P2 abaixo.** Revisei o working tree sobre `fc03d2e` contra o ADR 0068, o desenho e os contratos de sessões e aprovações. Os dois P1 e o P3 do parecer inicial estão fechados.

### Achados remanescentes

1. **P2.1 — Lista, detalhe e replay usam uma condição de elegibilidade mais permissiva que a decisão.** Em `approval_repository.go:232–254`, sessão `open` com `approval_id` correspondente produz `actionable=true` sem verificar `requires_approval` ou a empresa do ponto. Em `approval_repository.go:705–728`, a guarda exige ambos e devolve `403 CASH_CLOSE_AUTHOR_INDETERMINATE` ao falhar. As FKs de sessão para ponto e pedido verificam tenant, sem amarrar suas empresas (`0062_finance_cash_points_batch.sql:186–189`). Um pedido pendente nessa condição aparece como decidível na consulta e é recusado na ação. Sessão ausente, sujeito divergente e vínculo inválido também recebem motivos genéricos na projeção, enquanto o ADR 0068 D5.1 e o contrato exigem `CASH_CLOSE_AUTHOR_INDETERMINATE` para autoria indeterminada. **Aceite** — lista, detalhe e replay de pedido pendente aplicam a mesma condição de estado da guarda e devolvem `actionable=false` com o motivo contratado quando ela falha. Online elegível permanece acionável para outro aprovador, com `SELF_APPROVAL_NOT_ALLOWED` restrito à decisão individual.
2. **P2.2 — O encerramento automático por troca de ponto perde a política aplicada.** `OpenCashSession` conclui a sessão anterior com diferença zero e publica o evento, mas o `UPDATE` deixa `tolerance_applied_cents` e `tolerance_applied_level` vazios (`cash_session.go:170–207`). O ADR 0068 D4.1, na regra de persistência do fechamento definitivo, reserva `NULL/NULL` para a retomada de pedido anterior à mudança. O histórico da troca de ponto fica indistinguível da lacuna legada nesses campos. **Aceite** — preservar o encerramento automático e registrar seu snapshot no mesmo `UPDATE`, conforme a política do ponto antigo, ou explicitar no ADR e no contrato uma exceção própria com sua representação. Amarrar o teste existente de troca de ponto aos valores desse fechamento.

### Correções verificadas

- **P1.1.** O teste de manutenção passou com a montagem real do servidor. A autorização de GET/POST/PATCH usa a empresa-alvo. Com A ativa e direitos apenas em B, POST/PATCH operam em B e GET sem filtro e filtrado mostram a mesma regra autorizada de B. Conferi a sequência de ausência da ação, visibilidade da referência, concessão específica e conflito de negócio. Com a flag desligada, a API recusou escrita granular e a resolução retornou a regra tenant-wide.
- **P1.2.** Conferi em `CloseCashSession` a ordem replay persistido → chave do pedido → snapshot → regra vigente. A integração cobre pedido pendente, aprovado e rejeitado após mudança de tolerância, chave divergente e conclusão por `approval_id` com chave própria, preservando o pedido anterior.
- **P2.1.** A integração confirmou criação offline `403` sem pedido nem auditoria de sucesso, replay offline legado `200` com `actionable=false` e motivo de autoria, e bloqueio de aprovação e rejeição. A decisão checa visibilidade (`404`), empresa ativa, decisão existente (`409`) e guarda pré-INSERT, nessa ordem. O desvio restante está na projeção de elegibilidade descrita acima.
- **P2.2.** Os fechamentos explícitos de sessão e lote passaram com snapshots persistidos. As respostas conferidas distinguem `0/none`, um limite configurado com nível efetivo e `null/null` de pedido legado. A conclusão explícita preserva o snapshot já aprovado.
- **P3.** `gofmt -l` sem arquivos na saída.

### Saídas locais

PostgreSQL 16.16 descartável, migrações até 85 e usuário dos testes `amparius_app|f|f` (`rolsuper`, `rolbypassrls`).

```text
> go test ./internal/modules/finance -count=1 -v -timeout 55s -run 'Test(CashToleranceMaintenance|CashClose.*Guard|CashCloseOfflineApprovalHTTP|ApprovalReplayCarriesDecision|CashBatch_CAIXA02|CashSessionHTTPPostgres|ResolveCashToleranceCentsUsesSaoPauloCivilDay)'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.21s)
--- PASS: TestApprovalReplayCarriesDecisionPostgres (0.94s)
--- PASS: TestCashBatch_CAIXA02 (2.79s)
--- PASS: TestCashCloseDecisionGuardPostgres (0.69s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.03s)
--- PASS: TestCashSessionHTTPPostgres (1.08s)
--- PASS: TestCashToleranceMaintenancePostgres (1.70s)
ok  github.com/alltomatos/amparius/internal/modules/finance  8.733s
> go test ./internal/modules/finance/... ./internal/platform/auth ./internal/platform/http ./internal/modules/identity -count=1 -timeout 175s
ok  github.com/alltomatos/amparius/internal/modules/finance  124.376s
ok  github.com/alltomatos/amparius/internal/platform/auth  2.199s
ok  github.com/alltomatos/amparius/internal/platform/http  3.306s
--- FAIL: TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration (1.12s)
--- FAIL: TestAUTH01BLoginAuditNeverPersistsPII (0.49s)
--- FAIL: TestAUTH01BLoginPendingAuthIsReachableViaLogin (0.34s)
FAIL  github.com/alltomatos/amparius/internal/modules/identity  59.799s
> go test ./internal/modules/identity -count=1 -timeout 95s
ok  github.com/alltomatos/amparius/internal/modules/identity  51.992s
> git -c core.safecrlf=false diff --check
> gofmt -l (arquivos Go alterados e novos)
gofmt -l OK
> go build ./...
go build ./... OK
> go vet ./...
go vet ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
```

Identity passou na repetição isolada com a mesma base de teste e o mesmo papel do aplicativo. As três falhas de login ocorreram na execução conjunta dos pacotes que compartilhavam a base. A causa das falhas ficou em aberto. Os dois P2 são discrepâncias confirmadas por leitura do código e do contrato, fora das asserções dos testes executados. HML e a ativação da fase 3 ficaram fora deste reteste.

**Veredito do reteste: DEVOLVIDA para ajuste dos dois P2.** Somente este parecer foi atualizado. Sem alteração de código, commit, push ou deploy.

## Segundo reteste da fase 2 — 17/12/2026

Base `fc03d2e`, com as correções Go no working tree. Revisão do código e dos testes em PostgreSQL descartável, conforme o ADR 0068 D4.1/D5.1.

- **P2.1 fechado.** Lista, detalhe e replay usam `cashCloseApprovalEligible`, a mesma expressão usada pela guarda antes do INSERT de aprovação ou rejeição. Ela exige sessão aberta, `requires_approval`, vínculo com o pedido e empresa do ponto correspondente. A decisão bloqueia a linha da sessão com `FOR UPDATE` e só compara o decisor com solicitante e autor depois de verificar o estado. O teste cobre lista por HTTP e replay no repositório, incluindo vínculo sem `requires_approval` e empresa divergente. A paridade do detalhe foi conferida no caminho de leitura do código. [Regra compartilhada](../../internal/modules/finance/approval_repository.go#L232) · [Guarda](../../internal/modules/finance/approval_repository.go#L707) · [Teste de elegibilidade](../../internal/modules/finance/approval_actionability_integration_test.go#L93)
- **P2.2 fechado.** Na troca de ponto, `OpenCashSession` resolve a política da sessão anterior com o ponto e a empresa antigos. Grava os centavos e o nível no mesmo `UPDATE` que fecha a sessão. O teste usa zero explícito no ponto antigo e R$ 2,00 no destino, e relê a sessão fechada com diferença zero e snapshot `0/point`. [Fechamento automático](../../internal/modules/finance/cash_session.go#L184) · [Teste de troca de ponto](../../internal/modules/finance/cash_batch_integration_test.go#L186)
- **P3 documental, sem bloqueio.** A lista de `blocked_reason` do contrato ainda descreve quatro motivos antigos de sessão como vigentes, com exemplos que agora retornam `CASH_CLOSE_AUTHOR_INDETERMINATE`. Identificar os motivos antigos como legado ajuda o Frontend a usar o motivo único na fase 2. [Contrato de aprovações](../contracts/finance-approvals-v1.md#campos-de-estado-da-decisão-actionable-e-blocked_reason)

### Saídas locais do segundo reteste

```text
> goose -dir migrations postgres <DSN admin local> up-to 85
goose: successfully migrated database to version: 85
PostgreSQL 16.16 (Debian 16.16-1.pgdg13+1)
amparius_app|f|f
> go test -p 1 ./internal/modules/finance/... ./internal/platform/auth ./internal/platform/http ./internal/modules/identity -count=1 -timeout 175s
ok  github.com/alltomatos/amparius/internal/modules/finance  123.601s
ok  github.com/alltomatos/amparius/internal/platform/auth  1.898s
ok  github.com/alltomatos/amparius/internal/platform/http  2.734s
ok  github.com/alltomatos/amparius/internal/modules/identity  51.869s
> go test -p 1 ./internal/modules/finance -count=1 -timeout 55s -v -run '^Test(ApprovalCashActionabilityPostgres|CashCloseDecisionGuardPostgres|CashCloseOfflineApprovalHTTP_CAIXA02|CashBatch_CAIXA02)$'
--- PASS: TestApprovalCashActionabilityPostgres (0.85s)
--- PASS: TestCashBatch_CAIXA02 (2.76s)
--- PASS: TestCashCloseDecisionGuardPostgres (0.62s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.06s)
ok  github.com/alltomatos/amparius/internal/modules/finance  5.470s
> git -c core.safecrlf=false diff --check
> gofmt -l (25 arquivos Go alterados e novos)
gofmt -l OK
> go build ./...
go build ./... OK
> go vet ./...
go vet ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
```

As três falhas de login do primeiro reteste não se reproduziram com `-p 1`. A migração 0086 e a homologação permanecem pendentes de verificação na etapa correspondente.

**Veredito do segundo reteste: APROVADA para Caddy/Frontend.** Os dois P2 foram fechados. Somente este parecer foi atualizado, sem alteração de código, commit, push ou deploy.

## Reteste da exposição do snapshot em aprovações — 17/12/2026

Base `59b318f`, com 59 linhas adicionadas no working tree em `approval_http.go` e `approval_replay_decision_integration_test.go`. A função `approvalResponse` usa os dois campos carregados do pedido. Ela não consulta a tolerância vigente nem converte ponteiros nulos em zero. A mesma representação atende lista, detalhe e replay, além de criação e decisão nas rotas que já a usam. Os campos novos contêm centavos e nível. A revisão do diff confirmou que autorização, escopo, resolução de nomes e os identificadores existentes seguem pelo mesmo caminho. Nenhum campo de identidade foi adicionado. [Resposta](../../internal/modules/finance/approval_http.go#L256) · [Regra do ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L855)

As três superfícies retornaram `null/null` para legado e preservaram `0/"none"` e `125/"tenant"` dos pedidos sem sintetizar valores. Pelo ADR 0068, `0/"none"` representa ausência de regra vigente. Uma regra configurada com zero mantém o nível que a forneceu (`point`, `company` ou `tenant`). [Casos HTTP](../../internal/modules/finance/approval_replay_decision_integration_test.go#L134) · [Semântica dos níveis](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L654)

**P3 documental, sem bloqueio.** O contrato `finance-approvals-v1` ainda não descreve os dois campos nas representações de aprovação. Documentar presença, nulidade e a distinção entre `0/"none"` e zero configurado evita interpretação divergente no Frontend. A cobertura HTTP nova verifica `0/"none"`, mas não traz um caso de zero configurado com nível específico.

### Saídas locais

```text
goose: successfully migrated database to version: 85
PostgreSQL 16.16 (Debian 16.16-1.pgdg13+1)
amparius_app|f|f
> git -c core.safecrlf=false diff --check
> gofmt -l (dois arquivos Go em revisão)
gofmt -l OK
> go build ./...
go build ./... OK
> go vet ./...
go vet ./... OK
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> go test -p 1 ./internal/modules/finance -count=1 -timeout 65s -v -run 'Test(ApprovalReplayCarriesDecisionPostgres|ApprovalCashActionabilityPostgres|Approval.*Names|CashCloseOfflineApprovalHTTP_CAIXA02)'
--- PASS: TestApprovalCashActionabilityPostgres (0.90s)
--- PASS: TestApprovalNamesHTTP (0.76s)
--- PASS: TestApprovalNames (0.44s)
--- PASS: TestApprovalReplayCarriesDecisionPostgres (0.93s)
    --- PASS: TestApprovalReplayCarriesDecisionPostgres/legacy (0.03s)
    --- PASS: TestApprovalReplayCarriesDecisionPostgres/zero (0.04s)
    --- PASS: TestApprovalReplayCarriesDecisionPostgres/tenant (0.04s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (1.09s)
ok  github.com/alltomatos/amparius/internal/modules/finance  4.328s
> go test -p 1 ./internal/modules/finance/... ./internal/modules/identity -count=1 -timeout 175s
ok  github.com/alltomatos/amparius/internal/modules/finance  125.298s
ok  github.com/alltomatos/amparius/internal/modules/identity  52.211s
```

**Veredito: APROVADA para integração com o Frontend.** Nenhum P1 ou P2 na correção. Somente este parecer foi atualizado. HML e a ativação da 0086 estão fora deste reteste. Sem alteração de código, commit, push ou deploy.
