# Parecer QA — GET /v1/identity/users/{userId} (detalhe de usuário)

- **Repo:** `D:\dev\amparius`. Branch `feat/identity-user-detail`, commit
  `15986346a53a75a267b0d3e0a7bf5dd3193077a8`, sobre `main` (`ad0bf08`). Só
  leitura, sem commit meu, sem merge, sem deploy.
- **Escopo (confirmado por `git diff --stat`):** `docs/contracts/identity-rbac-admin-v1.md`,
  `internal/modules/identity/rbac_admin_http.go`,
  `internal/modules/identity/rbac04a_user_detail_test.go` (+202, só 3 arquivos).

## Veredito: APROVADO COM RESSALVAS

A API está correta e segura. A entrega **não pode ser fechada/publicada
ainda**, porque não há tela — ver seção 6.

## 1. Tenant no contexto / sem bypass de RLS

`getUser` (`rbac_admin_http.go:454-464`) chama `Repository.GetAccessUser`
(`user_admin.go:545-570`, pré-existente, não criada por este diff — só
reutilizada). A consulta:

```sql
SELECT id, email, name, status, permission_version, version
  FROM identity.app_user
 WHERE tenant_id = $1 AND id = $2
```

roda dentro de `r.database.WithTenantTx`, que faz `SELECT set_config
('app.tenant_id', $1, true)` na transação antes de qualquer query
(`db.go:115-127`) — define a sessão para a RLS da tabela, **e** o próprio
SQL já filtra por `tenant_id = $1` explicitamente. É defesa em duas camadas
(RLS + filtro explícito), igual ao padrão das demais rotas de identity já
revisadas nesta fatia. Não há uso de role com `BYPASSRLS` neste caminho —
reconfirmei também correndo a suíte com a role `amparius_app`
(`NOSUPERUSER NOBYPASSRLS`), igual ao padrão estabelecido em revisões
anteriores desta fatia (nenhuma criação de role foi feita pelo backend; é
infraestrutura de teste).

## 2. Não vazamento de existência entre tenants

`ErrAccessUserNotFound` (`user_admin.go:558-560`, de `pgx.ErrNoRows`) é
mapeado para `404 USER_NOT_FOUND` (`rbac_admin_http.go:88-89`), o **mesmo**
código tanto para `userId` inexistente quanto para `userId` de outro tenant
— porque o `WHERE tenant_id = $1 AND id = $2` faz os dois casos caírem no
mesmo "zero linhas", sem distinção possível no código acima. Confirmei isso
rodando o teste real com dois tenants distintos (`newLifecycleHarness`
duas vezes) pedindo o `owner` de um pelo contexto do outro — 404
`USER_NOT_FOUND`, idêntico ao caso de UUID aleatório. Não há vazamento de
timing relevante (mesma query, mesmo plano) nem de corpo.

## 3. Coerência contrato × código

O trecho novo do contrato (`identity-rbac-admin-v1.md`, seção "GET
.../{userId} (detalhe)") diz: mesmos campos da listagem, sem hash de senha
nem token, 404 unificado, 401 sem sessão, 403 sem permissão.
`accessUserResponse` (`rbac_admin_http.go:214-227`, reaproveitada da
listagem) expõe exatamente `id, email, name, status, version,
permissionVersion, groups` — sem campo de senha/token. Permissão
(`identity.user:read`, igual à listagem) está correta no registro da rota
(`rbac_admin_http.go:51`) e bate com o contrato. Nenhuma divergência entre
o que o contrato promete e o que o handler faz.

## 4. Cobertura de teste

`rbac04a_user_detail_test.go` tem 5 casos (reexecutados por mim, ver seção
5): sucesso (200, valida `id`, `version >= 1`, `groups` é lista), id
inexistente (404), **id de outro tenant real** (404, usando dois
`newLifecycleHarness` distintos — é isolamento de verdade, não simulado) e,
num segundo teste com middleware real de auth, sem sessão (401) e sem
permissão `identity.user:read` (403 `PERMISSION_DENIED`, com um usuário real
com grupo limitado só a `party:read`).

**Lacuna de cobertura:** não há caso explícito de usuário **sem vínculo de
grupo/empresa** (`groups: []` vazio). O código já trata isso de forma
genérica (`ListUserGroups` devolve slice vazio se não há linhas,
`accessUserResponse` sempre inicializa `groups` como `make([]...)`, nunca
`nil`), então o risco é baixo, mas não está provado por teste — recomendo
pedir ao Engenheiro Go um caso adicional antes de considerar a fatia
totalmente coberta.

## 5. Testes reexecutados localmente (evidência própria)

Subi um Postgres 16 descartável (Docker, porta dinâmica), criei o banco e as
roles `amparius_app`/`amparius_control_app` (`NOSUPERUSER NOBYPASSRLS`),
aplicei as 68 migrations via `goose up` (chegou limpo à versão 68, incluindo
0067/0068) e rodei com `AMPA_TEST_POSTGRES_DSN`/`AMPA_TEST_POSTGRES_ADMIN_DSN`:

```
go test ./internal/modules/identity/... -run TestRBAC04A -v -count=1
 -> TestRBAC04AGetUserDetail: PASS (3/3 subtestes)
 -> TestRBAC04AGetUserDetailAuthorization: PASS (2/2 subtestes)

go test ./internal/modules/identity/... -count=1
 -> ok, 39.443s (suíte inteira do pacote, 0 FAIL, 0 skip)

go vet ./internal/... ./cmd/...
 -> limpo, sem saída

go build ./internal/... ./cmd/...
 -> limpo, sem saída
```

`go build ./...` sem escopo falha por um diretório `tmp/.../toolchain/pkg/mod/...`
fora do módulo — já visto e documentado em pareceres anteriores desta fatia,
não relacionado a este diff. Container descartável removido ao final
(`docker rm -f`), sem resíduo no ambiente.

## 6. Tela — bloqueia publicação/fechamento

O brief já assume que não há tela ainda. A tela mínima proposta (detalhe a
partir da listagem: nome, e-mail, status, grupos) é **adequada como ponto de
partida**, porque reflete exatamente o que a API devolve hoje — mas tem
lacunas que preciso registrar antes de aprovar o fechamento da fatia:

- **`version` não aparece na proposta**, mas é obrigatório no corpo de
  `PATCH`/`reset-password` (concorrência otimista); se a tela de detalhe vai
  oferecer essas ações a partir daqui, precisa guardar e reenviar o
  `version` recebido no `GET`, senão toda ação a partir da tela de detalhe
  cairá em `409 VERSION_CONFLICT` por enviar `version` desatualizado/ausente.
- **`groups[].companyId`** (empresa do vínculo, `null` = tenant todo) não
  está mencionado na proposta — se a tela não mostrar isso, um
  administrador não distingue um usuário com vínculo global de um vinculado
  só a uma filial, que é justamente a informação que a fatia 1 (vínculo
  usuário-empresa) tornou relevante.
- **Nenhuma ação a partir da tela** (editar, redefinir senha, revogar
  sessão) está no escopo citado — se a intenção for só leitura por agora,
  está adequado; se for substituir os botões já existentes na listagem,
  falta especificar.

**Recomendo:** aprovar a API como está, mas não fechar/publicar a fatia até
o Designer de Produto ERP ou o Líder confirmarem se a tela de detalhe vai
(a) só exibir, ou (b) também guardar `version` para ações subsequentes — e
até o Frontend confirmar que vai exibir `groups[].companyId` de alguma
forma.

## Não verificado por mim

- Renderização real em navegador/hml (não há tela ainda — nem aplicável
  nesta revisão).
- Se existe algum outro consumidor planejado da rota fora da tela de
  detalhe (ex.: um relatório ou export) que dependa de campo adicional.

## NEEDS INPUT (para @Líder Amparius)

A tela mínima proposta é suficiente para fechar a fatia, ou a fatia deve
incluir desde já o fluxo de ações (editar/reset/revogar) a partir do
detalhe, exigindo que a tela guarde `version`? Default meu: aprovar a API
agora, mas tratar a tela como pendência separada antes de marcar a fatia
como concluída.
