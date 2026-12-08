# Parecer QA — correção pós-reprovação da fatia 3 (version 0 na listagem, PATCH exigindo status)

- **Repo:** `D:\dev\amparius`, branch `fix/rbac-fatia3-version-patch`,
  commit `b73b3ac4ba9422eba2ab58b07058d33cd9682ba7`, sobre `origin/main` em
  `5069e91` (web). Sem alteração de código, sem merge.
- **Escopo:** `internal/modules/identity/rbac_admin.go`,
  `internal/modules/identity/user_admin.go`,
  `migrations/0068_identity_update_user_admin_optional_status.sql`,
  `internal/modules/identity/rbac03c_user_patch_version_test.go`,
  `docs/contracts/identity-rbac-admin-v1.md`.
- Contexto: reteste em hml de 07/12/2026
  (`docs/qa/hml-reteste-fatia3-2026-12-07.md`) reprovou a administração de
  usuários: `GET /v1/identity/users` devolvia `version: 0` para todos, a UI
  reenviava esse `0` e `PATCH`/reset recusavam com "version obrigatória"; e
  `PATCH` exigia `status` mesmo só para renomear.

## Veredito: APROVADO COM RESSALVAS

## 1. Defeito 1 — `version: 0` na listagem

- Confirmado por leitura: `ListAccessUsers` (`rbac_admin.go:708`) não
  selecionava `u.version`; o `Scan` também não o lia. A correção adiciona
  `u.version` na projeção e no `Scan` (`rbac_admin.go:732`). O detalhe do
  usuário (`loadAccessUserTx`, `user_admin.go:281-284`) **já** selecionava
  `version` corretamente antes desta correção — só a listagem estava
  quebrada, não há outro ponto de leitura de usuário com o mesmo defeito
  (grep em todo `internal/modules/identity` por `SELECT.*version` não
  encontrou outra consulta de usuário faltando a coluna).
- Reproduzi `TestRBAC03CListUsersReturnsRealVersion`: cria usuário, lista,
  confirma `version >= 1` no item da lista, ativa o usuário e **usa a
  version vinda da listagem** para `reset-password` — 200, não só presença
  no JSON. PASS.

## 2. Defeito 2 — `PATCH` exigindo `status` para renomear

- `PatchAccessUser` (`user_admin.go:329-340`) trocou a exigência obrigatória
  de `status` por "pelo menos `name` ou `status`"; `status` vazio agora
  resulta em `statusPtr == nil`, passado como `NULL` para
  `identity.update_user_admin`.
- **Migration 0068** substitui a função por `CREATE OR REPLACE` (nenhuma
  migração aplicada foi editada — confirmei que `0056` permanece intacta no
  histórico de arquivos) trocando `status = p_status` por
  `status = COALESCE(p_status, au.status)`, e o incremento de
  `permission_version` passa a só ocorrer quando `p_status IS NOT NULL` e
  realmente mudou — evita incrementar `permission_version`/revogar sessões
  por engano num PATCH que só troca o nome.
- `require_context_tenant`, `SECURITY DEFINER` e `SET search_path = identity,
  public` são idênticos à função original (`0056`) — **sem regressão de
  isolamento de tenant**; o `Down` da migration restaura o comportamento
  anterior fielmente (inclusive o incremento incondicional de
  `permission_version`), então o rollback é seguro.
- Contrato (`identity-rbac-admin-v1.md:238-250`) atualizado corretamente:
  agora documenta "pelo menos um dos dois é obrigatório" e que a listagem
  nunca mais devolve `0`.

## 3. Por que o teste anterior não pegou os dois defeitos (lacuna de teste)

- Os testes anteriores da fatia 3 (`rbac03b_password_policy_test.go` e os
  testes de `PatchAccessUser` herdados da fatia 1/2) sempre construíam o
  `version` esperado a partir do **retorno da própria operação de escrita**
  (criação ou PATCH anterior), nunca a partir de uma chamada real a
  `GET /v1/identity/users` — por isso a falha de serialização na listagem
  nunca apareceu. E nenhum teste existente exercitava PATCH enviando **só**
  `name` sem `status`; todos os casos cobertos enviavam os dois ou só
  `status`. O novo `rbac03c_user_patch_version_test.go` fecha exatamente
  essas duas lacunas (consome a version da listagem real; testa `name`
  isolado, `status` isolado, ausência de ambos e conflito de versão).

## 4. Testes e build reexecutados localmente (evidência própria)

Postgres 16 descartável via Docker (`postgres:16-alpine`, porta 55441),
role `amparius_app` `NOSUPERUSER NOBYPASSRLS`, migrado com Goose até a
versão 68:

```
goose -dir migrations postgres '...@127.0.0.1:55441/amparius' up
 -> ... OK 0068_identity_update_user_admin_optional_status.sql (10.94ms)
 -> goose: successfully migrated database to version: 68

go test ./internal/modules/identity/... -count=1
 -> ok  github.com/alltomatos/amparius/internal/modules/identity  41.522s

go test ./internal/modules/identity/... -run 'RBAC03C' -v -count=1
 -> TestRBAC03CListUsersReturnsRealVersion PASS
 -> TestRBAC03CPatchAcceptsNameOrStatusIndependently PASS
    (só_name, só_status, sem_campos_é_400, versão_desatualizada_é_409_VERSION_CONFLICT)

go vet ./internal/... ./cmd/...
 -> limpo (sem saída)
```

(`go vet ./...` sozinho falha por um diretório `tmp\...\pkg\mod\...` fora do
módulo, não relacionado a este fix; escopar para `./internal/... ./cmd/...`
resolve e está limpo.)

Container descartável removido ao final (`docker rm -f`).

## 5. Se o web (5069e91) precisa de ajuste

- **Não precisa.** Web (`AccessAdmin.jsx:510-527`) já lê `user.version` do
  item devolvido por `GET /v1/identity/users` e usa
  `Number.isInteger(user.version)` para decidir se mostra os modais de
  editar/redefinir/ativar/desativar. Antes desta correção, `version` já era
  um inteiro (`0`), então `Number.isInteger(0)` era `true` — os botões já
  apareciam, mas o `0` enviado ao backend é exatamente o que causava o 400
  "version obrigatória" no reteste. Com o backend agora devolvendo a
  `version` real, o mesmo código web passa a funcionar sem qualquer
  alteração. O modal "Editar usuário" já envia só `{name, version}` (sem
  `status`), o que agora é aceito pelo backend corrigido.

## Evidência não verificada por mim

- Não testei em hml/navegador real — fica para o Testador confirmar que o
  reteste de 07/12 (`docs/qa/hml-reteste-fatia3-2026-12-07.md`) agora passa
  com este backend e o mesmo web `5069e91`.
- Não verifiquei concorrência real (duas transações simultâneas disputando o
  mesmo `version`) além do caso sequencial de `VERSION_CONFLICT` do teste.
- Não varri todo o restante do código em busca de outro ponto que também
  monte `AccessUser` sem ler `version`, além do grep já citado na seção 1.
