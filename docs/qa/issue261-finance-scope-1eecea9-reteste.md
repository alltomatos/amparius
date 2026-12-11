# Reteste da #261 — escopo de CNPJ no Financeiro — 1eecea9

**Reprovado para merge neste commit. Publicação em hml bloqueada até a #261-A2.** A negação por padrão no repositório e a validação da empresa da parcela no pedido de aprovação passaram. A consulta `ApprovalKind` passou a ocultar pedidos de outra empresa, mas o fluxo HTTP de decisão ainda revela sua existência por meio de uma resposta diferente da usada para ID inexistente. Isso contraria a garantia descrita no ADR 0065.

Revisei `1eecea9` sobre `8286596` em checkout limpo, com PostgreSQL 16.16 descartável e migrations até 0073. Usei as suítes versionadas e sondagens temporárias sobre fixtures sintéticas. O teste de montagem usou token real emitido pelo Amparius. A sondagem adicional da decisão usou autorização simulada, a composição real de middleware e o repositório real. Parecer local, sem commit, merge ou publicação.

## Achados e critérios de aceite

- **P2 bloqueante para merge — a decisão HTTP revela a existência de pedido fora do escopo financeiro.** No mesmo tenant, com B ativa, escopo restrito a B e acesso à rota, `ApprovalKind` retornou `ErrNotFound` e kind vazio para um pedido de A e para um ID inexistente. O handler continuou com o fallback de autorização e `DecideApproval` consultou o pedido por tenant/ID, antes de checar a empresa ativa. Respostas verificadas: pedido existente de A recebeu `403 COMPANY_NOT_ALLOWED`; inexistente recebeu `404 FINANCE_REFERENCE_NOT_FOUND`. Ambas negaram a decisão. O contrato `finance-approvals-v1.md` ainda prevê 403 para divergência de empresa ativa. O ADR 0065 agora declara equivalência para pedido inacessível. **Aceite do Engenheiro Go, via Líder:** tornar a decisão indistinguível do inexistente para pedidos fora do escopo financeiro efetivo, preservar a segregação e a permissão dinâmica da empresa ativa, e alinhar ADR e contrato. Se for necessário manter o 403 existente, delimitá-lo ao pedido já visível pelo escopo financeiro e cuja empresa difere da ativa. Cobrir HTTP para todos os tipos de aprovação com permissões reais de pagamento e Caixa, comparar status/código/corpo e verificar zero decisão, auditoria de sucesso ou outbox após a negativa. A equivalência sob RBAC real e a ordem da resolução para empresa ativa fora do escopo permanecem sem prova.
- **P2 — regressão no modo de desenvolvimento.** A montagem de produção devolveu 404 no GET e POST de `/_dev/finance/titles`. Com onboarding dev habilitado, ambos responderam 500 para requisições válidas, pois o handler fornece contexto de tenant e os métodos agora exigem contexto de escopo. O teste da jornada dev injeta escopo fora do wiring real, ocultando a regressão. **Aceite:** ajustar a montagem estritamente dev ou formalizar a retirada dos caminhos afetados. Cobrir GET/POST de título e criação de parcela no handler efetivamente montado. Manter 404 em produção e a negação por padrão fora do fluxo autorizado.
- **P1 para publicação — Caixa continua pendente.** Os 19 padrões e sua implementação de produção continuam iguais aos de `8286596`. A evidência do parecer anterior demonstrou sessão e conciliação de A retornadas a usuário restrito a B. O reteste atual comparou as rotas e o diff, sem repetir a sondagem de Caixa. Publicação e fechamento da #261 dependem da A2 e do smoke em hml.

## O que passou

- **P1-A.** As consultas negaram escopo ausente em chamada direta. Criação de título com e sem idempotência, criação de parcela, pedido de aprovação e baixa negaram sem escopo. A contagem local de título, parcela, aprovação, pagamento, auditoria de sucesso e outbox permaneceu idêntica. Em escopo restrito com lista nula ou vazia, listas de títulos e aprovações retornaram zero; detalhe e escrita negaram. No PostgreSQL, o tipo `uuid[]` enviado pelo pgx com slice vazio não nulo chegou como `{}`. O controle com slice nulo chegou como SQL NULL. O código normaliza o restrito para slice não nulo antes dos filtros de listagem.
- **Wiring.** As duas chamadas em `cmd/api/main.go` convergem em `financeAuthenticatedRoutes`. O teste `TestFinanceScopeWiringBothHandlerMounts` passou em padrão e dev, com token real e títulos em 200, e sem token em 401. A busca do marcador de teste em código de produção não encontrou referências. `go list` excluiu `scope_fixture_test.go` dos arquivos de produção. O único ponto produtivo que injeta esse contexto é o middleware, sem configuração ou header para ativar o marcador de teste. As instanciações produtivas do repositório estão nas duas montagens do mesmo binário.
- **P1-B, pedido de baixa.** Parcela A declarada como B foi rejeitada, tanto sob restrito a B como sob global. Parcela inexistente e de outro tenant retornaram `ErrNotFound`. Legado foi negado no restrito. Replay autorizado devolveu o mesmo ID, mudança de escopo negou e mudança de empresa no replay de parcela legada deu conflito. As seis contagens permaneceram iguais nas negativas verificadas. O título de outro tenant permanece `ErrNotFound` no repositório.

## Matriz atualizada

Prefixo `/v1/finance`. Os **33 padrões são idênticos** ao SHA anterior, e todos têm middleware para a empresa ativa nas duas montagens. A tabela descreve o controle do recurso.

| Rota | Controle do recurso em 1eecea9 |
|---|---|
| POST /titles | Empresa ativa usada no título; repositório exige escopo também nas duas formas de criação. |
| GET /titles | Filtro da lista, restrito vazio ou nulo sem resultados; ausência nega. |
| GET /titles/{id} | Empresa do título; legado só no global. |
| GET /titles/{id}/installments | Empresa do título; ausência de escopo nega; título inexistente preserva lista vazia. |
| GET /titles/{id}/settlements | Empresa do título; ausência de escopo nega; título inexistente preserva lista vazia. |
| PATCH /titles/{id}/cost-center | Empresa do título verificada antes do replay. |
| POST /payments | Empresa da parcela/título; sessão e conta bancária do pagamento seguem na A2. |
| POST /approvals | Pedido de baixa valida parcela/título, empresa e replay. Pedido por sessão e seu replay seguem na A2. |
| GET /approvals | Filtro por empresa da aprovação; ausência nega e restrito vazio ou nulo não lista. |
| POST /approvals/{id}/decision | Lookup de tipo limitado à empresa ativa; a decisão ainda distingue existência fora do escopo. Decisões de Caixa também integram a A2. |
| GET /cash-flow | Valida empresa da projeção. Vínculos de Caixa e pagamento seguem na A2. |
| POST /payment-thresholds | Valida empresa; teto global exige escopo global. |
| GET /payment-thresholds | Valida empresa consultada; preserva teto global vigente como fallback. |
| PATCH /payment-thresholds/{id} | Valida empresa do teto; encerrar teto global exige global. |

### #261-A2 — mesmas 19 rotas de Caixa

| Rota | Controle atual e aceite pendente |
|---|---|
| POST /cash-sessions | Ponto sujeito à RLS da ativa; validar empresa do ponto e sessão no replay. |
| GET /cash-sessions | Apenas tenant; filtrar por empresa via ponto antes de paginação e dados derivados. |
| GET /cash-sessions/{id} | Apenas tenant; validar empresa via ponto antes da conciliação. |
| POST /cash-sessions/{id}/close | Validar sessão, aprovação vinculada e replay antes de encerrar. |
| POST /cash-movements | Validar empresa da sessão e do replay antes de registrar ou retornar movimento. |
| GET /cash-sessions/{id}/movements | Apenas tenant/sessão; validar empresa da sessão antes de listar. |
| GET /cash-sessions/{id}/reconciliation | Apenas tenant; validar sessão/ponto antes de agregar movimentos e pagamentos. |
| POST /cash-points | Usa empresa ativa e RLS; validar criação operacional e preservar tratamento do legado. |
| GET /cash-points | RLS da ativa e legado; aplicar escopo e contrato para ponto sem CNPJ. |
| PATCH /cash-points/{id} | RLS da ativa e legado; validar empresa antes de alterar ou consultar versão. |
| POST /cash-batches | RLS do lote; validar lote, sessões e destino também no replay. |
| GET /cash-batches | RLS da ativa; aplicar escopo antes do limite conforme regra multicompanhia. |
| GET /cash-batches/{id} | RLS do lote; validar empresa, itens, métodos e agregados associados. |
| POST /cash-batches/{id}/sessions | RLS do lote; validar lote e sessão candidata antes de vincular. |
| POST /cash-batches/{id}/sessions/{sessionId}/release | RLS do lote; validar lote e sessão antes de liberar. |
| POST /cash-batches/{id}/count | RLS do lote; validar lote e sessões afetadas pela contagem. |
| POST /cash-batches/{id}/close | RLS do lote; validar lote e sessões antes de fechar ou gerar aprovação. |
| POST /cash-batches/{id}/cancel | RLS do lote; validar lote e sessões antes de cancelar ou liberar. |
| POST /cash-batches/{id}/import | RLS do lote e join de destino; validar lote, origem e destino antes de mover saldo ou devolver replay. |

A A2 preserva o recorte transversal do parecer anterior: aprovação de Caixa e sua decisão, sessão/conta referenciadas no pagamento e os agregados associados. O Testador em hml deve validar A/B no mesmo tenant, tenant externo, global, restrito B, A+B e restrito vazio. Incluir legado, referências cruzadas, revogação seguida de replay e ausência de efeito após ações negadas. Executar após correções e publicação autorizada da A2, com SHA e versão do Goose registrados.

## Comandos e saídas locais

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
goose -dir migrations postgres <DSN-admin-descartável> up
OK 0073_identity_user_finance_scope.sql
goose: successfully migrated database to version: 73

go test -p 1 -count=1 -v ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
--- PASS: TestFinanceScopeRepositoryPostgres (0.69s)
ok github.com/alltomatos/amparius/internal/modules/finance 14.594s
ok github.com/alltomatos/amparius/internal/modules/identity 44.393s
ok github.com/alltomatos/amparius/internal/platform/auth 1.947s
ok github.com/alltomatos/amparius/internal/platform/http 2.529s
--- PASS: TestFinanceScopeWiringBothHandlerMounts (0.44s)
ok github.com/alltomatos/amparius/cmd/api 3.168s
test exit=0

go build ./...                     exit=0
go vet ./...                       exit=0
goose -dir migrations validate     exit=0
git diff --check 8286596 1eecea9     exit=0
gofmt: 28 arquivos, 0 divergências após normalizar CRLF
node scripts/help/build.mjs --check exit=0
HELP_OK: 32 páginas, índice 4052 bytes gzip, desktop validado pelo manifesto.
```

O checkout Windows trouxe CRLF, então o `gofmt -l` inicial listou os 28 arquivos. Validei o conteúdo comparando a saída de `gofmt` com o conteúdo normalizado para LF, sem alterar arquivos. Skips explícitos na suíte: `TestReadyzP95`, `TestVisibleModulesLegacyTenantWithoutAptaMatrix`, `TestControlPlaneHTTPComIdentidadeDeTeste`, `TestControlPlaneConfiguradoSemAutenticadorFalhaFechado503`, `TestHomologControlPlaneUIServe` e `TestStoreDashboardHTTPPostgres`. Dependem de configuração, UI ou bancos complementares.

```text
go test -overlay=<overlay> -count=1 -v ./internal/modules/finance -run '^TestFinanceScopeRepositoryPostgres$'
ApprovalKind: B=payment_release; A/inexistente ambos kind vazio e ErrNotFound
HTTP decisao escopo B: pedido de A=403 COMPANY_NOT_ALLOWED; inexistente=404 FINANCE_REFERENCE_NOT_FOUND
escritas diretas sem escopo; title/installment/approval/payment/audit/outbox: [4 4 5 0 2 0] -> [4 4 5 0 2 0]
pgx uuid[]: slice nil=false SQL IS NULL=false
pgx uuid[]: slice nil=true SQL IS NULL=true
PASS (sondagem observacional, 1.099s)

go test -overlay=<overlay> -count=1 -v ./cmd/api -run '^TestFinanceScopeWiringBothHandlerMounts$'
dev legacy production GET: HTTP=404
dev legacy production POST: HTTP=404
dev legacy dev GET: HTTP=500
dev legacy dev POST: HTTP=500
PASS (sondagem observacional, 0.818s)
```

## Mutações

Cada mutação foi aplicada isoladamente, usando `go test -overlay=<overlay> -count=1 -v <pacote> -run <teste-focado>`. Controle limpo passou. As oito mutações falharam por asserção, todas com saída 1. M4 cobre tanto o pedido de recodificar vazio como NULL quanto a repetição da mutação anterior.

| Mutação | Assertiva que falhou |
|---|---|
| M1 — retirar filtro de CNPJ da listagem | Restrito B recebeu quatro títulos em vez de um. |
| M2 — retirar guard da empresa do título no detalhe | Detalhe de A sob B retornou erro nulo. |
| M3 — retirar negativa da empresa ativa no middleware | Empresa ativa fora do escopo e lista vazia retornaram 200 em vez de 403. |
| M4 — voltar a codificar restrito vazio como NULL | Listagem restrita vazia devolveu quatro títulos. |
| M5 — liberar detalhe de título legado no restrito | Consulta a legado retornou erro nulo. |
| M6 — restaurar global por ausência de escopo | Listagem sem escopo retornou erro nulo em vez de `ErrFinanceScopeUnavailable`. |
| M7 — retirar empresa da comparação do replay de aprovação | Replay do legado com outra empresa retornou sucesso em vez de conflito. |
| M8 — retirar empresa ativa do lookup de tipo | Lookup de pedido fora do escopo devolveu `payment_release` sem erro. |

**NEEDS EVIDENCE — Líder Amparius.** Candidata com a resposta de decisão corrigida e teste HTTP com RBAC persistido. A sondagem verificou o código da resposta sob permissão simulada, enquanto a montagem do binário com token real foi validada em títulos. Hml e o recorte da A2 ainda aguardam execução.

