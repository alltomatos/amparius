# Parecer — PR #171 (Caddyfile de hml, FIN-03A..D e CAIXA-02)

Revisão somente leitura (sem alterar código, sem tocar a VPS). PR
`https://github.com/alltomatos/amparius/pull/171`, commit `0dfb4cb`, branch
`fix/171-caddy-finance-routes` (deploy/staging). Único arquivo alterado:
`deploy/staging/Caddyfile` (+55/−7).

## O que fiz por conta própria

1. `git diff --check e1ca48b..0dfb4cb -- deploy/staging/Caddyfile` → limpo.
2. `caddy validate --config Caddyfile --adapter caddyfile` com a imagem
   `caddy:2` (Docker), sobre o Caddyfile exato do commit `0dfb4cb` — **"Valid
   configuration"**.
3. Comparei, rota a rota, cada `@matcher`/`handle` novo do PR contra as rotas
   registradas de verdade no código Go em `origin/main` (`cmd/api/main.go`,
   `internal/modules/finance/production_http.go`,
   `internal/modules/finance/approval_http.go`,
   `internal/modules/party/production_http.go`,
   `internal/modules/party/production_legal_entity_http.go`), não contra o
   relato do CI/CD.

## Correspondência Caddyfile × rotas Go reais

| Matcher do PR | Método | Rotas Go cobertas | Resultado |
|---|---|---|---|
| `@finance_list` | GET | `titles`, `approvals`, `cash-flow`, `cash-points`, `cash-batches`, `/v1/parties` | Todas existem como `GET` em `production_http.go`/`approval_http.go`/`party/production_http.go` |
| `@finance_detail` | GET (regex) | `titles/{id}`, `titles/{id}/installments`, `cash-batches/{id}` | Coincide com `getTitle`, `listInstallments`, `getCashBatch` |
| `@finance_create` | POST | `titles`, `payments`, `approvals`, `cash-points`, `cash-batches`, `/v1/parties` | Coincide com `createTitle`, `createPayment`, `requestApproval`, `createCashPoint`, `createCashBatch`, `party.Create` |
| `@finance_patch` | PATCH (regex) | `titles/{id}/cost-center`, `cash-points/{id}` | Coincide com `reclassifyTitleCostCenter`, `updateCashPointStatus` |
| `@finance_action` | POST (regex) | `approvals/{id}/decision`, `cash-batches/{id}/(sessions(/{id}/release)?\|count\|close\|cancel\|import)` | Coincide exatamente com `decideApproval`, `addCashBatchSession`, `releaseCashBatchSession`, `countCashBatch`, `closeCashBatch`, `cancelCashBatch`, `importCashBatch` |
| `@finance_cash_sessions`/`@cash_open_move`/`@cash_close`/`@cash_read` (pré-existentes, não tocados por este PR) | — | `cash-sessions`, `cash-movements`, `cash-sessions/{id}/close`, `cash-sessions/{id}(/movements\|/reconciliation)?` | Já cobertos antes do PR; confirmei que continuam intactos no diff |

Nenhum método errado, nenhum wildcard amplo (`/v1/finance/*` genérico): todos
os matchers são por caminho exato ou regex com UUID validado, igual ao padrão
já usado nos blocos anteriores (RBAC, auth). Corpo limitado a 4 KB em todos os
`handle` de escrita.

## Achado não bloqueante: `/v1/parties/{partyId}/contacts` e `/addresses` seguem fora da borda

`internal/modules/party/production_legal_entity_http.go:75-78` registra, de
verdade, `POST`/`GET /v1/parties/{partyId}/contacts` e
`POST`/`GET /v1/parties/{partyId}/addresses`. O Caddyfile deste PR só
encaminha o caminho exato `/v1/parties` (busca e criação de pessoa física);
essas duas sub-rotas de pessoa jurídica continuam 404 na borda, como já
estavam antes do PR (`/v1/parties` inteiro era 404 antes). **Não é regressão
nem faz parte do escopo de FIN-03/CAIXA-02** — é cadastro de contrapartes
pessoa jurídica (ADR 0024/0041), fatia separada sem consumo no client web
hoje. Registro para acompanhamento, não bloqueia este PR.

## Itens pedidos pelo Líder Amparius

1. **Lista de rotas do Caddyfile × rotas registradas**: conferida acima.
   Nenhuma rota de FIN-03/CAIXA-02 falta; nenhum wildcard amplo. Única
   lacuna é a de pessoa jurídica acima, fora do escopo deste PR.
2. **Método por rota coerente com o handler**: confirmado, tabela acima.
3. **`/_dev`, `//` e rota inexistente continuam 404**: confirmado por leitura
   do Caddyfile completo — `@dslash` (import `tenant_auth_api`) responde 404
   para qualquer `//` antes de qualquer outro handler; `/_dev/*` não casa com
   nenhum matcher e cai no `handle { respond 404 }` final do site
   `hml.amparius.com`; o mesmo vale para qualquer rota inexistente. O site
   `manager.amparius.com` só importa `staging_api` (health/help) e seu próprio
   painel — nenhuma rota de finance/parties é alcançável por ali, confirmando
   o relato do CI/CD.
4. **Nada de `/v1/finance/*` aberto sem passar pela API autenticada**: todos
   os `handle` novos fazem `reverse_proxy 127.0.0.1:18080` (a API Go, que
   aplica `AuthenticatedRoute`/permissão); o Caddy não autentica nem autoriza
   sozinho, só restringe método/caminho/tamanho de corpo — a autenticação e o
   escopo de tenant continuam 100% no middleware da API, como já era no
   restante do arquivo.
5. **`caddy validate` e teste do PR**: validei eu mesmo com `caddy:2` —
   "Valid configuration". Não reexecutei o script local de 38 casos do
   CI/CD (não foi commitado neste PR, é ad-hoc); minha conferência rota a
   rota contra o código Go cobre o mesmo escopo por outro caminho
   independente.

## Veredito

**APROVADO.** `git diff --check` limpo, `caddy validate` válido (execução
própria), e cada matcher novo bate exatamente com uma rota real do backend
(método e caminho, UUID validado, sem wildcard amplo), sem abrir nada sem
autenticação. O catch-all 404 e o isolamento do `manager.amparius.com`
seguem corretos. O PR pode mergear e liberar o smoke de escrita em hml.

**Lacuna registrada, não bloqueante:** `/v1/parties/{partyId}/contacts` e
`/addresses` permanecem 404 na borda — pré-existente, fora do escopo de
FIN-03/CAIXA-02, sem cliente web consumindo ainda.

Não verifiquei: o script de 38 casos do próprio CI/CD (não comitado) e
qualquer comportamento em runtime real na VPS — minha validação é de
configuração (`caddy validate`) e de correspondência estática com o código
Go, não uma reexecução do smoke dele.
