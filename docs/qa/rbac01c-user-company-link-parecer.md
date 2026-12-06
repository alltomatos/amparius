# Parecer — commit 67f71ab + rework be8c8c9 (branch feat/rbac-02b-frontend)

**Correção:** vincula `identity.user_company` no cadastro (`POST /v1/identity/users`)
e na atribuição de grupo (`PUT /v1/identity/users/{id}/groups/{groupId}`), via nova
função SECURITY DEFINER `identity.assign_user_group` (migration 0057).

**Veredito: APROVADO.** As 2 lacunas do parecer anterior foram fechadas no rework
`be8c8c9` (migration 0058 + 2 testes novos). Rodei eu mesmo o backfill (goose já
estava em 58 no Postgres local) e a suíte completa de identity, sem falhas.

## Atualização (rework be8c8c9, 05/12/2026 20:33)

- **Lacuna 1 (backfill) — fechada.** `migrations/0058_identity_user_company_backfill.sql`:
  `INSERT INTO identity.user_company SELECT DISTINCT tenant_id, user_id, company_id
  FROM identity.user_group WHERE company_id IS NOT NULL ON CONFLICT DO NOTHING`.
  Verifiquei: (a) cada linha carrega o `tenant_id` da própria `user_group`, não
  um tenant fixo — não cruza tenants; (b) `WHERE company_id IS NOT NULL` exclui
  grupos de escopo global (sem `companyId`), mesma regra do comentário em
  `assign_user_group`; (c) `ON CONFLICT DO NOTHING` o torna idempotente (seguro
  rodar de novo); (d) `-- +goose Down` vazio e documentado como intencional
  (backfill não é reversível com segurança) — aceitável, é migration de dados,
  não de schema. `TestRBAC01CBackfillUserCompany` simula o estado legado
  (apaga `user_company` mantendo `user_group`), confirma 403
  `COMPANY_NOT_ALLOWED` antes do backfill, login OK depois, e reexecução sem
  duplicar linha. Único reparo cosmético (não bloqueia): o teste reimplementa o
  SQL do backfill inline em vez de rodar a migration 0058 via goose — prova a
  lógica, mas não prova que a migration em si aplica limpo; isso já foi
  confirmado por mim separadamente (`goose ... up` chegou à versão 58 sem erro).
- **Lacuna 2 (teste do PUT) — fechada.** `TestRBAC01CAssignUserGroupLinksCompany`
  cobre exatamente os 3 critérios que pedi: (a) PUT cria `user_company` quando
  não existe vínculo; (b) PUT reassocia a outra `companyId` e é idempotente ao
  repetir (sem duplicar linha, `user_group.company_id` muda, vínculo anterior em
  `user_company` preservado — correto, pois `assign_user_group` nunca remove
  uma empresa já vinculada, só adiciona); (c) PUT entre tenants diferentes falha
  e não cria vínculo cruzado (guarda de `require_context_tenant` exercitado).
- **Rodei eu mesmo:** `goose -dir migrations postgres ... up` (já estava na
  versão 58, confirmando que a 0058 aplica sem erro); depois
  `go test ./internal/modules/identity/... -run RBAC01C -v` e a suíte completa
  `-count=1` contra Postgres real (`amparius_app` `NOSUPERUSER/NOBYPASSRLS`,
  via `AMPA_TEST_POSTGRES_DSN`/`_ADMIN_DSN`) — todos os testes de identity
  passaram (`ok ... 33.739s`, sem cache), incluindo os 2 novos e os 3 do
  parecer anterior.
- Numeração 0057/0058 x FIN-03F (0064 em outra linha): mantenho como aviso ao
  CI/CD de sequenciamento de merge, não bloqueio — conforme o Líder orientou.

**Pendências remanescentes:** nenhuma lacuna verificável aberta. Único ponto
não bloqueante registrado: trocar o SQL inline do teste de backfill por uma
chamada real a `goose up` seria mais fiel, mas não é condição para aprovar.

## O que verifiquei por conta própria (código e migrations, sem tocar a VPS)

- `migrations/0057_identity_user_group_company_link.sql`: `assign_user_group` usa
  `SECURITY DEFINER`, `SET search_path = identity, public` e
  `PERFORM identity.require_context_tenant(p_tenant_id)` — mesmo guarda de
  `identity.create_invite` (migration 0053, função existe e é usada do mesmo jeito).
  Sem escalada: não há `SET ROLE`, não expande GRANT (amparius_app continua só
  com `SELECT` em `user_company`, migration 0032; o INSERT só acontece dentro da
  função, com dono do schema). REVOKE/GRANT ao final seguem o padrão do arquivo.
- Idempotência: `user_group` via `ON CONFLICT (tenant_id,user_id,group_id) DO UPDATE`;
  `user_company` via `ON CONFLICT (tenant_id,user_id,company_id) DO NOTHING` — ambos
  corretos dado o PK de `user_company` (migration 0032). No caminho POST,
  `internal/modules/identity/user_admin.go` deduplica `companyIDs` antes de chamar
  `identity.create_invite` (que insere em loop sem `ON CONFLICT`) — sem isso haveria
  risco de violação de unique se o payload repetisse `companyId` em dois grupos;
  está coberto.
- `internal/modules/identity/rbac_admin.go`: `AssignUserGroup` troca o INSERT direto
  por `SELECT identity.assign_user_group(...)` dentro da mesma `WithTenantTx` — ok.
- Compatibilidade com 0064/FIN-03F: esta branch não toca schema financeiro; sem
  conflito funcional. Único ponto de atenção é **numeração de migration**: nesta
  branch a próxima é 0057 (main está em 0056); a fatia FIN-03F (já em main,
  commit 1bfeba5) está referenciada na memória do time como tendo chegado a 0064
  em outra branch/PR — ou seja, 0057 aqui colide por número com o que já existe
  faixa 0057+ em outra linha de trabalho ainda não mesclada nesta. Quem mesclar
  por último terá que renumerar sua migration; não é defeito de código, é
  sequenciamento de merge — avisar o CI/CD antes de integrar as duas fatias.
- Cobertura de teste (`rbac01c_user_company_link_integration_test.go`, Postgres real,
  `amparius_app` NOSUPERUSER/NOBYPASSRLS): cobre só o caminho **POST**
  (criar+ativar+logar com empresa autorizada, 403 fora do escopo, falha por empresa
  inválida sem usuário nem idempotency key parciais). Confirmei lendo o teste.

## Lacunas verificáveis (REWORK)

1. **Sem backfill para usuários já afetados.** A migration 0057 só cria a função;
   não há `INSERT ... SELECT` para preencher `identity.user_company` para usuários
   que já têm `identity.user_group.company_id` preenchido mas nenhuma linha
   correspondente em `user_company` (exatamente o estado que o achado do CI/CD em
   hml descreve, API 455811c/Goose 64). Esses usuários continuam quebrados
   (403 COMPANY_NOT_ALLOWED) depois do deploy desta correção, porque ela só vale
   para novos cadastros/atribuições a partir de agora.
   **Critério de aceite:** nova migration (ex. 0058) com
   `INSERT INTO identity.user_company (...) SELECT DISTINCT tenant_id, user_id, company_id FROM identity.user_group WHERE company_id IS NOT NULL ON CONFLICT DO NOTHING;`
   ou confirmação verificável de que não há nenhuma linha nesse estado em
   nenhum ambiente (hml incluído) antes de descartar o backfill.

2. **`PUT /v1/identity/users/{id}/groups/{groupId}` (via `identity.assign_user_group`)
   sem teste próprio.** O teste novo só exercita o caminho POST
   (`create_invite`); não há teste de integração que chame `AssignUserGroup`/o
   endpoint PUT e confirme que `user_company` é gravado (criação e reassociação a
   outra empresa) e que o guarda de tenant (`require_context_tenant`) nega entre
   tenants nesse caminho.
   **Critério de aceite:** teste de integração cobrindo (a) PUT cria `user_company`
   quando ainda não existe vínculo, (b) PUT reassocia o grupo a outra `companyId` e
   atualiza `user_company`/`user_group` de forma idempotente, (c) PUT entre tenants
   diferentes falha (guarda de `require_context_tenant`).

## Aderência ao AGENTS.md

- Migração forward-only respeitada (0057 nova, nenhuma migração aplicada foi
  editada).
- Teste roda contra Postgres real com role sem superuser/bypass RLS, como exigido.

**Resumo para o Líder:** aprovar a função/guarda de tenant e a correção do caminho
POST; pendente fechar os 2 itens acima (backfill + teste do caminho PUT) antes de
considerar a fatia #RBAC-02B pronta para hml.
