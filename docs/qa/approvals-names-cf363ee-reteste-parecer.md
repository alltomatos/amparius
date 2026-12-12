# Parecer — bKUJbhvh: reteste do delta `cf363ee` (nomes nas aprovações)

Data: 11/12/2026 · Branch `feat/approvals-requested-by-name` @ `cf363ee` (sobre `5378574`, base `15ee239`) · sem push · parecer novo, sem commit.

## Veredito

**MERGE LIBERADO para `5378574` + `cf363ee`.** As duas P2 e a P3 de teste do parecer `approvals-names-bKUJbhvh-5378574-parecer.md` estão fechadas: as quatro mutações agora derrubam teste, e o delta é só de teste (+314/−2, dois arquivos), sem tocar produção, contrato ou migração.

**PUBLICAÇÃO EM hml segue não neste corte**: continua dependendo de a tela consumir os campos e de um corte conjunto API+web (condições abaixo, iguais às do parecer anterior).

## Delta conferido

| Verificação | Resultado |
| --- | --- |
| `git diff --stat 5378574 cf363ee` | 2 arquivos, **+314/−2**: `approval_names_http_integration_test.go` (nova, 300 linhas) e `approval_names_integration_test.go` (+14/−2) |
| Arquivos não-teste no delta | **nenhum** |
| `docs/contracts/` no delta | 0 linhas — contrato idêntico ao `5378574` |
| `migrations/` no delta | 0 linhas — sem migração (schema segue 75) |
| Árvore rastreada em `cf363ee` | limpa (`git status --short internal/` vazio); branch sem upstream |

## Ambiente

Postgres 16 descartável próprio (`pg-approvals-retest`, `postgres:16-alpine`, porta 55503, removido ao fim; nenhum contêiner existente tocado), `goose up` da célula até a **versão 75** e `migrations/control` até a **4**, `amparius_app` e `amparius_control_app` com `rolsuper=f, rolbypassrls=f` (conferido em `pg_roles`), `AMPA_TEST_POSTGRES_DSN`/`_ADMIN_DSN`/`AMPA_CONTROL_POSTGRES_DSN`. Sem CI como gate, conforme decisão de 06/12.

## Mutações (aplicadas por mim, revertidas ao fim; `git diff` vazio)

| # | Mutação | Teste esperado | Resultado real |
| --- | --- | --- | --- |
| 1 | Não emitir `requested_by_name` **e** `decided_by_name` no JSON (`approvalResponse`) | `TestApprovalNamesHTTP` FAIL | **FAIL** — `criação por parcela: requested_by_name=<nil>, esperado "Solicitante HTTP"` (linha 182) |
| 1b | Com a mutação 1 ainda aplicada, rodar o teste antigo | `TestApprovalNames` continuar PASS | **PASS** — confirma o buraco que a P2-1 apontava |
| 2a | Remover `enrichApprovalNames` de `RequestPaymentApproval` | FAIL na rota por parcela | **FAIL** — `criação por parcela: requested_by_name=<nil>` |
| 2b | Remover `enrichApprovalNames` de `RequestCashCloseApproval` | FAIL na rota por sessão | **FAIL** — `criação por sessão: requested_by_name=<nil>` (kind `cash_close`, valores 2000/1800/−200 no corpo) |
| 3 | Remover a deduplicação por `seen` em `approvalNameIDs` | FAIL em `TestApprovalNames` (ids repetidos/contagem) | **FAIL** — `ids do lote deveriam ser 5, obteve [6 ids, com o id do requesterA repetido duas vezes]` (linha 175) |
| 4 (extra) | Não emitir só `decided_by_name` | FAIL na decisão | **FAIL** — `decisão: decided_by_name=<nil>, esperado "Decisor HTTP"` (linha 227) |

Cada mutação de criação falha **na própria rota**: em 2b a criação por parcela passou e só a por sessão caiu; em 2a o inverso. Não há teste "pegando carona" no outro caminho.

## Qualidade do teste novo (item 4)

- **Roteador e rotas reais:** `httpserver.New(...).Handler()` com `AuthenticatedRoutes` — mesmo construtor e opções de `cmd/api/main.go:492`; rotas de `finance.ApprovalAuthenticatedRoutes(repository)`, a mesma função usada em `cmd/api/main.go:611` (POST lista/criação/decisão e GET lista).
- **Resolvedor real:** `finance.NewRepository(..., finance.WithAppUserNameResolver(identities))` com `identities = identity.NewRepository(database)` — o `AppUserNames` de produção, com SQL real sobre `identity.app_user`, não um fake.
- **Só o fixture é semeado:** usuários por INSERT administrativo; título, parcela, ponto e sessão de caixa pelos métodos reais do repositório; a sessão é levada ao estado que o relay sincroniza (`closed + requires_approval + approval_id NULL`) por UPDATE administrativo. Nenhum handler ou regra de negócio é substituído.
- **Asserções de presença e valor exatos:** `requested_by`/`decided_by` (ids exatos), `requested_by_name = "Solicitante HTTP"`, `decided_by_name = "Decisor HTTP"`, ausência de `decided_by_name` antes da decisão, `len(items) == 2` na lista e nome em **cada** item, replay devolvendo o mesmo `approval_id`, `status == "approved"` na decisão.
- **Ausência continua coberta:** `TestApprovalNames` mantém `RequestedByName == ""` para usuário de outro tenant (linha 202) e id inexistente (linha 205), além de resolvedor ausente e resolvedor que falha (200/201 preservados). Não regrediu.
- **Não passa por acaso:** as quatro mutações provam que cada trecho exercitado é exigido; e a contagem/dedup agora tem dente (mutação 3).
- **Limites honestos:** (a) sem `AMPA_TEST_POSTGRES_DSN`/`_ADMIN_DSN` o teste faz SKIP, como o resto do pacote — a prova existe quando o gate roda com os DSNs; (b) o `Authenticator` é stub (`permissionGate`) e o escopo financeiro é o marcador de teste `testFinanceScope` (padrão do pacote); o `RequireFinanceScope` de produção nas rotas de aprovação é coberto por `approval_scope_http_test.go` (403 `COMPANY_NOT_ALLOWED`) — o delta não altera escopo nem autorização; (c) a ausência para outro tenant/inexistente está no nível de repositório, não no HTTP.

## Gate local

| Comando | Resultado |
| --- | --- |
| `gofmt -l` nos 2 arquivos do delta | sem saída |
| `go build ./...` | OK |
| `go vet ./internal/modules/finance/` | OK |
| `goose -dir migrations validate` | exit 0 |
| `go test ./internal/modules/finance -count=1` | **ok, 32,333 s** |
| `go test ./internal/modules/identity -count=1` | **ok, 56,408 s** |
| `go test ./cmd/api/... -skip '^TestControlPlaneHTTPComIdentidadeDeTeste$' -count=1` | **ok, 5,141 s** |
| `TestApprovalNames` / `TestApprovalNamesHTTP` (foco) | **PASS**, 0,57 s / 0,91 s |
| `TestControlPlaneHTTPComIdentidadeDeTeste` | FAIL `estados iniciais inesperados: ...` (`homolog_control_plane_ui_test.go:245`) — **falha pré-existente de fixture**, idêntica à do parecer anterior no base `15ee239`; fora do gate por decisão |
| `git diff --check` | sem saída |

Sem migração: nada a aplicar em hml por este delta.

## O que resta sem prova

- `409 APPROVAL_REQUIRED` (baixa acima do teto) devolvendo nomes em `details` — código presente, sem teste.
- `cash_close` gerado ponta a ponta pelo relay (o teste semeia o estado sincronizado, não o fluxo do relay).
- Falha real do resolvedor em hml (log estruturado e resposta sem nomes); só fail-open simulado.
- Fila grande (milhares de pedidos): lote de nomes sem paginação.
- Renomeação de usuário entre pedido e decisão; e nomes reais com usuários sem `name` preenchido + tratamento pela UI.
- Ausência de nome para outro tenant/inexistente **no HTTP** (há prova no repositório).

## Publicação (continua separada do merge)

1. Merge de `5378574` + `cf363ee` na main (sem migração; schema 75).
2. Tela consumindo `requested_by_name`/`decided_by_name` com fallback explícito ("Não resolvido"/"—"), sem usar nome em permissão, empresa ou autoaprovação.
3. Corte de hml conjunto API+web na mesma janela, com registro de versões/runbook como nos cortes anteriores (API aditiva pode ir antes do web).
4. Teste em hml com dois usuários reais: pedido pendente e pedido decidido, nome na lista e na decisão, ausência para usuário sem nome/estrangeiro.

## NEEDS INPUT

Nenhum bloqueio. Fica para o Líder decidir **quando** a fatia da tela entra na fila, já que a publicação depende dela.
**Default:** merge agora; publicação só no corte com a tela.
