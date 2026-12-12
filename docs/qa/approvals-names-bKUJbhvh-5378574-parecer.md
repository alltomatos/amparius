# Parecer — bKUJbhvh: nomes de solicitante e decisor nas aprovações

Data: 11/12/2026 · Branch `feat/approvals-requested-by-name` @ `5378574` (base `15ee239`) · sem push · parecer novo, sem commit.

## Veredito

**APROVADO COM RESSALVAS para o merge do backend. PUBLICAÇÃO EM hml NÃO neste corte.**

- Não encontrei defeito funcional: os campos aparecem e se ausentam conforme o contrato, a fila responde mesmo com o resolvedor falhando e a autorização continua por id.
- Duas lacunas **P2 de teste**, ambas comprovadas por mutação que sobrevive: nenhum teste fixa a emissão dos campos no JSON e a criação/replay não é exercitada. O comportamento funciona (provei à parte), mas uma regressão que apague os nomes passa com a suíte verde.
- Três **P3**: a deduplicação de ids não é provada (a fixture não tem id repetido), o contrato tem ajustes de redação/abrangência e a lista sem paginação amplia o lote de nomes.
- Publicação depende da tela consumir os campos e de fechar as P2; backend sozinho não justifica corte em hml.

## Ambiente e evidências

Postgres 16 descartável próprio (`pg-approvals-review`, porta 55498, removido ao fim; containers existentes não tocados), `goose up` até a versão 75, papel `amparius_app` confirmado `NOSUPERUSER NOBYPASSRLS`, `AMPA_TEST_POSTGRES_DSN`/`_ADMIN_DSN` e control plane (`amparius_control`) para o teste excluído. Base `15ee239` em worktree descartável, removido ao fim. Árvore rastreada limpa em `5378574`.

| Comando | Resultado |
| --- | --- |
| `git show --stat 5378574` | 4 arquivos, +411/−3 — confere com o relato |
| `gofmt -l` nos 3 arquivos Go alterados | sem saída (limpo) |
| `go build ./...` | OK |
| `go vet ./internal/modules/finance/` | OK |
| `goose -dir migrations validate` | OK (exit 0; na v3.24.3 o `validate` é o 1º argumento, sem driver/DSN) |
| `go test ./internal/modules/finance -count=1` | **ok, 32,945 s** (relato: 29,99 s) |
| `go test ./internal/modules/identity -count=1` | **ok, 55,967 s** (relato: 56,77 s) |
| `go test ./cmd/api/... -skip '^TestControlPlaneHTTPComIdentidadeDeTeste$'` | **ok, 4,954 s** (com DSNs de control plane) |
| `go test ./internal/modules/finance -run TestApprovalNames -v -count=1` | **PASS**, 0,68 s; log `WARN ... resolvendo sem nomes ... requested_ids=5` no caminho de falha |
| `TestControlPlaneHTTPComIdentidadeDeTeste` na branch | **FAIL** `estados iniciais inesperados: ...` |
| O mesmo teste em `15ee239`, mesmo banco | **FAIL idêntico**, mesma mensagem (`homolog_control_plane_ui_test.go:245`) — alegação confirmada; é falha pré-existente de fixture, não regressão |
| Reuso da porta `AppUserNameResolver` | Confirmado em `15ee239`: interface, campo, opção `WithAppUserNameResolver`, `identity.AppUserNames` e as duas injeções em `cmd/api/main.go` já existiam para `opened_by_name`. O commit **não duplicou** o resolvedor |

## Itens pedidos

### 1) Lista, criação/replay e decisão

- **Lista e decisão (repositório):** cobertas por `TestApprovalNames` — nome no mesmo tenant, usuário de outro tenant e id inexistente sem nome, decisor na lista, decisão com os dois nomes, resolvedor ausente e resolvedor que falha (200/201 preservados). PASS.
- **Criação/replay:** o código chama `enrichApprovalNames` em `RequestPaymentApproval` e `RequestCashCloseApproval` (inclusive no replay por `approvalByKey`), mas **nenhum teste commitado exerce esse caminho**. Provei com teste temporário (não commitado, apagado depois) na rota HTTP real:
  - `POST /v1/finance/approvals` 201 com `requested_by_name`;
  - replay da mesma `Idempotency-Key` devolve o mesmo `approval_id` e mantém o nome;
  - decisão devolve `decided_by` e `decided_by_name`;
  - decisor com **o mesmo nome** do solicitante (id diferente) decide com 200;
  - autoaprovação segue 403 `SELF_APPROVAL_NOT_ALLOWED` mesmo após renomear o solicitante para nome divergente;
  - decisor de nome igual em **outra empresa** segue 403 `COMPANY_NOT_ALLOWED`.
- **Ausência:** campo ausente (não vazio) quando o usuário é de outro tenant, inexistente, sem resolvedor ou com falha do resolvedor; a resposta segue 200 e o erro vai para o log. Comprovado no teste e pela mutação que força o campo.

### 2) Uma consulta por resposta / sem N+1

`countingAppUserNames` envolve o serviço real: com 4 pedidos e 5 ids únicos, **1 chamada** ao resolvedor. O `AppUserNames` real faz **uma única query** (`SELECT id, COALESCE(name,'') ... WHERE tenant_id=$1 AND id=ANY($2)`) — conferido no código. Mutação de N+1 (uma chamada por id) gerou 5 chamadas e **FAIL** em `TestApprovalNames`.

### 3) Autorização e segregação por id

- O código de decisão compara apenas `approval.RequestedBy`, `approval.CompanyID` e `decidedByCompanyID`; nome só aparece na resposta/enriquecimento, nunca em checagem.
- Além da prova acima com rota montada, a suíte mantém os testes HTTP de autoaprovação e empresa (`production_http_payable_approval_test.go`, `approval_scope_http_test.go`), verdes na regressão do pacote.
- Nome divergente não altera permissão nem empresa; nome igual não autoriza.

### 4) Contrato versus código

`docs/contracts/finance-approvals-v1.md` bate com o código em: campos opcionais, ausência como "não resolvido", fail-open só de exibição, uma consulta por resposta e autorização por id. Ressalvas de texto/abrangência em P3.

### 5) Mutações

| # | Mutação | Esperado | Resultado |
| --- | --- | --- | --- |
| 1 | Trocar o tenant do lookup (`tenantID` → `uuid.New()`) | FAIL | **FAIL** `nome do solicitante no mesmo tenant: ""` (linha 188) |
| 2 | Quebrar o batch (uma chamada por id) | FAIL | **FAIL** `... fez 5 chamadas` (linha 170) |
| 3 | Emitir `requested_by_name` sempre (remover guarda de vazio) | FAIL | **FAIL** campo presente com valor vazio no caso sem resolvedor (linha 282) |
| 4 | Remover o enriquecimento das **duas** criações (`RequestPaymentApproval`/`RequestCashCloseApproval`) | FAIL | **PASS** — lacuna: criação/replay sem teste |
| 5 (minha) | Não preencher `RequestedByName` no enriquecimento | FAIL | **FAIL** `nome do solicitante no mesmo tenant: ""` (linha 188) |
| 6 | Remover a deduplicação por `seen` | FAIL | **PASS** — lacuna: a fixture não tem id repetido |
| 7 | Não emitir `requested_by_name` no JSON (manter o guarda) | FAIL | **PASS** — lacuna: nenhum teste exige o campo presente na resposta |

Todas as mutações foram revertidas; `git diff` vazio nos arquivos.

### 6) Regressão

Ver tabela de evidências. `finance`, `identity` e `cmd/api` (com o teste excluído) verdes. A falha de `TestControlPlaneHTTPComIdentidadeDeTeste` reproduz **igual** no base `15ee239` — não é regressão desta fatia.

## Achados

**P2 — Nenhum teste fixa a emissão dos campos no JSON.** O teste HTTP só verifica ausência quando não há nomes; remover a linha que emite `requested_by_name` deixa tudo verde (mutação 7). O contrato promete os campos em toda resposta que devolve pedido; hoje a promessa não tem prova permanente. Critério de aceite: GET com resolvedor presente afirma o valor exato de `requested_by_name`/`decided_by_name` no corpo.

**P2 — Criação/replay sem teste.** Remover o enriquecimento das duas criações deixa os testes relevantes verdes (mutação 4). O replay por idempotência e o `cash_close` criado pelo relay não têm asserção de nome. Critério: POST 201 com nome, replay com o mesmo `approval_id`/nome e decisão com os dois nomes.

**P3 — Deduplicação não provada.** A fixture de `TestApprovalNames` não repete id (solicitante e decisor são pessoas diferentes), então a asserção de "sem id repetido" é vazia; remover o `seen` continua verde (mutação 6). Critério: um pedido cujo `requested_by` também seja `decided_by` de outro item, ou o mesmo usuário em dois pedidos.

**P3 — Contrato.** (a) "tenant do pedido/o do contexto" é ambíguo/typo; o efetivo é o tenant do ator (igual ao do pedido por RLS). (b) Usuário existente com `name` vazio/NULL resolve como string vazia e o campo é omitido, embora o texto diga que o campo aparece quando o usuário resolve; a UI deve tratar ausência também para nome em branco. (c) A resposta 409 `APPROVAL_REQUIRED` (baixa acima do teto) também devolve o pedido em `details` e passa a incluir os nomes; o contrato não cita essa resposta.

**P3 — Lista sem paginação amplifica o lote de nomes.** `GET /v1/finance/approvals` já devolvia todos os pedidos do tenant; agora a consulta de nomes recebe até 2N ids de uma vez. Sem paginação, um tenant grande cresce o array e a latência em uma resposta só. Não é regressão desta fatia, mas a tela nova deve paginar/filtrar antes de a fila crescer.

## Publicação (separado do merge)

O backend sozinho **não vai a hml**. Condições para o corte:

1. Merge de `5378574` na main (sem migração; schema continua 75).
2. Tela consumindo `requested_by_name`/`decided_by_name` com fallback explícito ("Não resolvido"/"—") e **sem** usar nome em permissão, empresa ou autoaprovação.
3. Fechar as duas P2 de teste neste PR ou na fatia da tela, antes da publicação.
4. API pode ir antes do web (campos aditivos; web antigo ignora), mas o corte de hml deve ter API e web na mesma janela; runbook/registro de versões como nos cortes anteriores.
5. Teste em hml com dois usuários reais (solicitante e decisor), um pedido decidido e outro pendente; conferir nome na lista e na decisão, e ausência para usuário sem nome/estrangeiro. Não há nova variável nem grant a aplicar: `amparius_app` já tem `SELECT` em `identity.app_user` (conferido no banco).

## O que fica sem prova até a tela e o hml

- Nomes reais com dados de produção (inclusive usuários sem `name` preenchido) e o tratamento de ausência pela UI.
- `cash_close` criado pelo relay e a resposta 409 `APPROVAL_REQUIRED` exibindo nomes — código presente, sem teste.
- Falha real do resolvedor em hml (log e resposta sem nomes); só simulei em teste.
- Fila grande (>milhares de pedidos): custo do lote de nomes sem paginação.
- Renomeação de usuário entre pedido e decisão: nomes são lidos na hora da resposta (comportamento observado no teste temporário), mas não há teste permanente.

## NEEDS INPUT

Decidir se as duas P2 de teste entram **antes do merge** ou como demanda obrigatória da fatia da tela.
**Default:** merge liberado agora (sem defeito funcional e com as evidências acima) e P2 exigidas antes da publicação em hml.
