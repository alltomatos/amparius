# Parecer #261 — escopo de CNPJ no Financeiro — 8286596

**Reprovado para merge e publicação em hml.** A fatia pode voltar à revisão após corrigir a negação por padrão e validar o alvo real das aprovações de pagamento. Mesmo com a primeira fatia aprovada, a publicação deve esperar a **#261-A2**. Em PostgreSQL 16, uma sessão com B ativa e escopo restrito a B recebeu a listagem com uma sessão de A e recebeu a conciliação de A, ambas em HTTP 200. A #261 continua aberta até o aceite do Caixa.

Revisão local de `8286596` sobre `f1d92e8`, branch `feat/finance-scope-261`. PostgreSQL 16.16 descartável, migrations até 0073, papel de aplicação `amparius_app` com `NOSUPERUSER NOBYPASSRLS`. Os testes adicionais foram injetados por overlay temporário, com dados sintéticos. O teste HTTP adicional usa o middleware da entrega, handlers reais e PostgreSQL real, com autenticação e resolvedor simulados. Nenhum commit, push ou deploy foi feito.

## Bloqueios e critérios de aceite

1. **P1 — Escopo ausente ou restrito com lista nula vira acesso amplo no repositório.** Em `finance/scope.go`, `financeScopeCompanyIDs` retorna `nil` tanto para global/ausente como para a lista nula de um restrito. O `IS NULL OR ... ANY(...)` desliga o filtro. A sondagem com o resolvedor real de Identity devolveu lista nula para um restrito vazio. Seu uso direto retornou quatro títulos e três aprovações. O contexto sem escopo retornou quatro títulos. `requireFinanceCompany` também aceita contexto ausente. Na entrada HTTP atual, resolvedor ausente/erro dá 503, e empresa ativa fora do escopo, inclusive restrito vazio, dá 403. A falha está na defesa do repositório e reaparece se um chamador chegar sem passar por essa entrada.
   - **Engenheiro Go.** Autorizar global somente com marcação explícita de escopo global. Ausência deve negar leitura e escrita nos pontos de entrada de Financeiro que consomem a política. Um restrito com slice nulo ou vazio deve devolver listas vazias e negar alvos. Ajustar as fixtures que montam handlers ou chamam repositórios diretamente para injetar escopo explícito ou usar o marcador de wiring de teste, nunca alimentado por configuração de produção ou pela requisição. Inventariar consumidores legítimos fora do HTTP e conceder a eles o escopo necessário explicitamente. Testar ambas as montagens de `cmd/api`, erro/ausência do resolvedor, ausência no repositório e dados sem alterações após negativa.
2. **P1 — A solicitação de aprovação por parcela não valida a empresa da parcela.** `RequestPaymentApproval` verifica a empresa declarada/autorizada, mas usa `installmentID` diretamente como `subject_id`. O replay confere assunto e valor sem validar a empresa do registro retornado. A inspeção comprova a falta dessas verificações. O efeito sobre criação e replay fica a confirmar em teste de integração.
   - **Engenheiro Go.** Resolver parcela → título → empresa antes do replay ou INSERT, conferir coerência com a empresa da aprovação, preservar a regra de legado e os erros de tenant. Cobrir parcela de A com empresa declarada B e usuário restrito a B, replay com escopo alterado, parcela inexistente e parcela externa. Aceite com negativa, sem aprovação, evento, auditoria de sucesso ou efeito financeiro novo. Na decisão, alinhar o lookup de `kind` (executado por `PermissionFunc` antes do middleware) ao escopo ou provar que não devolve sinal observável sobre pedidos inacessíveis, preservando a permissão dinâmica e a segregação de funções. A atualização de estado já verifica a empresa da aprovação.
3. **P1 para publicação — Caixa por recurso incompleto.** A sondagem de Caixa confirmou exposição com a empresa ativa válida. A RLS da 0062 ainda protege pontos de outras empresas e lotes pela empresa ativa, mas a RLS das sessões e movimentos é por tenant. Pontos legados com CNPJ nulo são visíveis sob a política atual dos pontos. A RLS existente de ponto/lote também pode restringir o conjunto que a política global/lista permite. Resolver isso na A2 com contrato explícito para legado e para visibilidade multicompanhia, preservando as exigências atuais de empresa ativa para operações que já as têm. Corrigir ADR 0065 e contratos para descrever a cobertura efetiva até o fechamento.

## Matriz de rotas

Prefixo para as 33 rotas abaixo: `/v1/finance`. Todas recebem `RequireFinanceScope` tanto na montagem com onboarding dev como na montagem padrão, em `cmd/api/main.go:210–211,339–340,598–602`. A classificação indica a proteção do **recurso**, além da empresa ativa.

| Rota | Proteção do recurso em 8286596 |
|---|---|
| POST /titles | Empresa ativa, gravada no servidor. |
| GET /titles | Filtro SQL da lista; restrito nulo e contexto ausente com falha conforme P1. |
| GET /titles/{id} | Empresa do título; legado apenas global quando o escopo está presente. |
| GET /titles/{id}/installments | Empresa do título; ID inexistente preserva lista vazia. |
| GET /titles/{id}/settlements | Empresa do título; ID inexistente preserva lista vazia. |
| PATCH /titles/{id}/cost-center | Empresa do título antes do replay. |
| POST /payments | Empresa da parcela → título. Falta verificar também sessão de Caixa/conta bancária referenciada, incluindo replay. |
| POST /approvals | Parcial. Verifica empresa declarada do pedido de pagamento, sem validar a parcela. Pedido por sessão tem join com ponto protegido pela empresa ativa na RLS; replay antecede o join e precisa ser coberto. |
| GET /approvals | Filtro SQL de empresa da aprovação; mesma falha do restrito nulo e da ausência. |
| POST /approvals/{id}/decision | Empresa da aprovação na mutação, limitada também à empresa ativa; `ApprovalKind` só tem tenant na autorização dinâmica que antecede o middleware. |
| GET /cash-flow | Valida empresa-alvo; queries filtram por empresa. Verificar reflexo de vínculos de pagamento e Caixa na A2. |
| POST /payment-thresholds | Empresa-alvo; criação de teto sem empresa exige global quando escopo está presente. |
| GET /payment-thresholds | Empresa-alvo; inclui teto global como fallback vigente. Preservar essa regra ao fechar a ausência de escopo. |
| PATCH /payment-thresholds/{id} | Empresa do teto por ID; encerramento de teto global exige global quando escopo está presente. |

### #261-A2 — 19 rotas de Caixa

| Rota | Proteção atual e critério específico da A2 |
|---|---|
| POST /cash-sessions | Ponto sujeito à RLS da ativa; validar a empresa do ponto e da sessão no replay antes de gravar/retornar. |
| GET /cash-sessions | Apenas tenant; juntar sessão e ponto por tenant/ID e filtrar antes de limite, cursor e nomes. |
| GET /cash-sessions/{id} | Apenas tenant; validar empresa via ponto antes de responder com a conciliação. |
| POST /cash-sessions/{id}/close | Sem guard financeiro de alvo; validar sessão, aprovação vinculada, valores e replay antes de fechar/emitir. |
| POST /cash-movements | Sem guard financeiro de alvo; validar sessão/empresa antes de gravar ou devolver replay, preservando a regra de operador. |
| GET /cash-sessions/{id}/movements | Apenas tenant/sessão; validar empresa da sessão antes de listar movimentos. |
| GET /cash-sessions/{id}/reconciliation | Apenas tenant; validar sessão/ponto antes de agregar movimentos e pagamentos. |
| POST /cash-points | Empresa ativa, com RLS; garantir vínculo explícito e impedir criação de ponto legado por chamada operacional. |
| GET /cash-points | RLS da ativa + legado; aplicar política à empresa do ponto e definir o acesso ao legado. |
| PATCH /cash-points/{id} | RLS da ativa + legado; validar empresa do ponto antes da alteração e da consulta de versão. |
| POST /cash-batches | Cabeçalho na empresa ativa via RLS; validar empresa do lote, todas as sessões e destino opcional antes de criar/devolver replay. |
| GET /cash-batches | RLS da ativa; aplicar escopo e filtrar antes do limite, com regra multicompanhia explicitada. |
| GET /cash-batches/{id} | RLS da ativa para lote/filhos; validar empresa do lote e resguardar itens, métodos e agregados de sessões fora do escopo. |
| POST /cash-batches/{id}/sessions | RLS do lote; validar lote e empresa da sessão candidata antes de vincular/recalcular. |
| POST /cash-batches/{id}/sessions/{sessionId}/release | RLS do lote; validar lote e sessão vinculada antes de liberar/recalcular. |
| POST /cash-batches/{id}/count | RLS do lote; validar lote e sessões referenciadas pelas contagens antes de gravar totais. |
| POST /cash-batches/{id}/close | RLS do lote; validar lote e sessões impactadas antes de calcular/fechar ou gerar aprovação. |
| POST /cash-batches/{id}/cancel | RLS do lote; validar lote e sessões afetadas antes de cancelar/liberar. |
| POST /cash-batches/{id}/import | RLS do lote com join de destino; validar lote, origem e empresa da sessão de destino antes de movimentar saldo, inclusive no replay. |

A2 inclui os caminhos de Caixa em `POST /approvals`, decisão `cash_close`/`cash_batch`, `POST /payments` (sessão e conta, esta por `bank_account.company_id`) e sua leitura nos agregados. Preservar atomicidade, regras de fechamento e idempotência. Negativas devem ocorrer antes de efeitos ou exposição de estado/versionamento. Cobrir A/B no mesmo tenant, tenant externo, escopo global, lista A+B, restrito vazio, ponto legado, referência cruzada e revogação com replay. Usar papel de aplicação para validar as políticas RLS atuais e quaisquer alterações necessárias. Nenhum lote, sessão, lançamento ou auditoria de sucesso deve surgir de operação negada.

**Rotas dev legadas.** `/_dev/finance`: accounts e accounts/{id}, titles e titles/{id}, titles/{id}/installments, installments e installments/{id}, payments, cash-sessions e cash-sessions/{id}, cash-movements e ledger-entries. São 12 padrões separados, instalados somente com `DevelopmentMode && DevelopmentFinance != nil`, e o modo requer `APP_ENV=development` e `ENABLE_DEV_ONBOARDING=true`. Não são instalados na montagem de produção. Validação por inspeção de `cmd/api/main.go:146,209,481,488` e `internal/platform/http/server.go:233–249`.

## Provas locais

Busca no código de produção do Financeiro sem import direto de `internal/modules/identity` ou SQL `FROM/JOIN/UPDATE/INTO identity.*`. O middleware recebe o resolvedor de Identity, que chama `GetUserFinanceScope`; acessos cruzados em fixtures e FKs entre schemas não são consultas do módulo.

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
goose -dir migrations postgres <DSN-admin-descartável> up
goose: successfully migrated database to version: 73
go test -p 1 -count=1 -v ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
--- PASS: TestFinanceScopeRepositoryPostgres (0.52s)
ok github.com/alltomatos/amparius/internal/modules/finance 14.160s
ok github.com/alltomatos/amparius/internal/modules/identity 46.849s
ok github.com/alltomatos/amparius/internal/platform/auth 1.872s
ok github.com/alltomatos/amparius/internal/platform/http 2.065s
ok github.com/alltomatos/amparius/cmd/api 2.508s

go build ./...  (checkout limpo do 8286596)  exit=0
go vet ./...    (checkout limpo do 8286596)  exit=0
goose -dir migrations validate              exit=0
gofmt -l <arquivos Go alterados>             exit=0, sem saída
git diff --check f1d92e8 8286596              exit=0
node scripts/help/build.mjs --check          exit=0
HELP_OK: 32 páginas, índice 4052 bytes gzip, desktop validado pelo manifesto.
```

A execução de build/vet na pasta compartilhada bateu em um módulo Go sob `tmp/rbac-final-*`. Reexecutei ambos em checkout limpo do mesmo SHA. Houve seis skips explícitos: `TestReadyzP95`, `TestVisibleModulesLegacyTenantWithoutAptaMatrix`, `TestControlPlaneHTTPComIdentidadeDeTeste`, `TestControlPlaneConfiguradoSemAutenticadorFalhaFechado503`, `TestHomologControlPlaneUIServe` e `TestStoreDashboardHTTPPostgres`. Esses cenários pedem configuração operacional, UI ou bases adicionais. O teste de escopo de Financeiro rodou com banco real.

```text
go test -overlay=<overlay> -count=1 -v ./internal/modules/finance -run '^TestFinanceScopeRepositoryPostgres$'
restricted explicit empty: titles=0 approvals=0
global can read legacy detail; restricted denied
HTTP=404; SQL sem filtro de tenant: proprio=1 externo=0
resolved restricted: nil=true len=0 allowsB=false; repository titles=4 approvals=3;
absent scope titles=4
PASS

go test -overlay=<overlay> -count=1 -v ./internal/modules/finance -run '^TestFinanceScopeRepositoryPostgres$/^cash_scope_diagnostic$'
B active/restricted: sessions HTTP=200 contains-A=true; reconciliation A HTTP=200;
points HTTP=200 contains-A=false contains-B=true
PASS (sondagem observacional, 0.843s)
```

O 404 externo foi obtido por HTTP. Em uma segunda verificação, o papel da aplicação executou consulta sem predicado de tenant e a RLS devolveu uma linha própria e zero externas. O primeiro ensaio de Caixa registrou a mesma resposta HTTP e falhou somente na limpeza da fixture, devido ao gatilho de preservação do ponto. O segundo passou com limpeza administrativa corrigida apenas no banco descartável.

### Mutações independentes

As três primeiras reproduzem os controles principais por escolha desta revisão, pois o relato recebido não especifica as edições exatas. As duas últimas são adicionais. Cada execução recebeu somente uma mutação via `go test -overlay=<overlay> -count=1 -v <pacote> -run <teste>`. O candidato limpo passou. Todas as mutações falharam por asserção, com saída 1.

| Controle alterado | Teste e saída relevante |
|---|---|
| M1. Retirar o filtro de CNPJ da listagem de títulos | `TestFinanceScopeRepositoryPostgres`: “restrito a B deveria ver só o título B”, retornou quatro. |
| M2. Retirar a verificação da empresa no detalhe do título | Mesmo teste: “detalhe do título A no escopo B deveria ser negado, obteve <nil>”. |
| M3. Retirar a negativa da empresa ativa no middleware | `TestRequireFinanceScopeMiddleware`: empresa ativa fora do escopo e lista vazia, ambos “esperava 403, veio 200”. |
| M4. Converter lista restrita vazia para SQL NULL | Subteste adicional `restricted_empty`: “restricted empty titles: count=4 err=<nil>”. O caso limpo com slice explícito retornou zero. |
| M5. Liberar detalhe do título de empresa nula | Subteste adicional `legacy_detail`: “restricted legacy detail should be denied: <nil>”. O caso limpo negou restrito e permitiu global. |

## Pendências de evidência e homologação

- **NEEDS EVIDENCE — Engenheiro Go via Líder.** Reteste com candidata corrigida, sem permissividade implícita nos testes diretos. Cobrir matriz de recursos, os casos de aprovação por parcela, escopo efetivo de Identity após alteração no mesmo token e os dois boots de `cmd/api`. As duas montagens foram rastreadas por inspeção; a suíte do candidato e o harness HTTP não demonstram cada rota com token real nos dois boots.
- **Testador de Homologação, após A2.** Confirmar SHA e versão do Goose. Preparar dois CNPJs A/B no mesmo tenant e um tenant separado, com títulos, parcelas, aprovações, sessões, movimentos, pontos e lotes sintéticos. Percorrer lista, detalhe, ações e paginação no navegador com usuários global, restrito a B, A+B e restrito vazio. Usar o mesmo token antes/depois da redução do escopo e testar IDs externos (404 no detalhe de título), alvos fora do escopo (negação sem dado/efeito), título sem CNPJ só no global, pagamentos e lotes coerentes e replays idempotentes. Confirmar as rotas dev ausentes pela entrada de hml e anexar status, código, contagens e versão, com dados mascarados.
- Homologação, desempenho de resolução/joins e as demais combinações de alvos do Caixa não foram executados nesta revisão. Publicar depois de fechar A2, com smoke autorizado e evidência acima. GitHub CI não faz parte do gate.

