# Parecer #260-A2 — sessão restrita e bootstrap em `7bed51d`

**REPROVADO para merge.** A migration 0071 perde o registro de idempotência de tenants provisionados quando faz down. Depois de voltar à 71, repetir o mesmo pedido falha com `23505`. Há também regressão de contrato no refresh restrito: a sessão continua sem empresa e a resposta passa a anunciar permissões operacionais que o login filtrava.

Revisão local em 10/12/2026, branch `feat/fin-ui-00-company-bootstrap`, head `7bed51d`, pai `279c56e`. PostgreSQL 16 descartável até 71, com `amparius_app` sem SUPERUSER/BYPASSRLS e papel separado para fixture. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [ADR 0063](../adr/0063-sessao-restrita-sem-empresa.md)

## Achados por área

| Área | Evidência e avaliação |
| --- | --- |
| **AllowWithoutCompany** | O teste com sessão autenticada passou em dez rotas operacionais de leitura/escrita. As exceções de produção revisadas cobrem Empresa, logout/revogação, preferências próprias e ajuda global. `visible-modules` não tem a exceção e o middleware bloqueia o token sem empresa. **P2:** foi montada como autosserviço depois do laço de `RequireTenantCompany`. Um tenant legado com token vinculado a CNPJ e sem matriz apta pode alcançar a consulta de módulos/licenças por leitura estática. Cobrir esse caso no roteador montado pelo binário e aplicar a regra de matriz apta quando essa leitura deve ficar bloqueada. O teste da fatia monta um mux de teste com repositórios operacionais nulos, inclusive Financeiro, que devolveu 503 após promoção. A prova confirma remoção do 409 e deixa a operação de negócio após a promoção sem evidência. [Montagem da API](../../cmd/api/main.go#L425) · [Roteador do teste](../../internal/modules/identity/company02a_bootstrap_test.go#L303) |
| **Sessão restrita** | Login e ativação da fixture retornaram sessão sem empresa, e o HTTP passou com `companyId:null` e `restricted:true`. O JWT assinado usa UUID zero no campo `company_id`, e `restricted` pertence à resposta HTTP. O servidor identifica a restrição pela ausência lógica da empresa. Sem permissão de escrita, o POST de Empresa deu 403. Logout 204 e refresh posterior com chave nova devolvendo `ErrRefreshInvalid` passaram. A leitura das rotas mostrou revalidação de `pver` nas exceções. A revogação imediata de bearer já emitido e o epoch do client web não foram provados. [JWT](../../internal/platform/auth/jwt.go#L146) · [Middleware](../../internal/platform/auth/middleware.go#L123) |
| **Refresh e promoção** | **P2 — confirmado em três rodadas:** o refresh sem matriz preservou empresa zero, mas devolveu `finance:read`. `issueSession` usa o filtro de permissões restritas e `Refresh` não. Esse resultado quebra o contrato de navegação. Nenhum acesso financeiro foi demonstrado com o token restrito. Após o cadastro, o refresh promoveu o gestor vinculado, e o auditor original seguiu como ele mesmo, sem empresa. Duas tentativas concorrentes com chaves distintas produziram uma promoção e um `ErrRefreshReuseDetected`, seguido de rejeição do refresh vencedor conforme a revogação da família. **Limite herdado da base:** o cache de idempotência é lido antes de consultar revogação e vínculo. O cenário de replay com a mesma chave após logout/reuso não foi validado no ensaio e requer teste defensivo próprio. [Filtro e refresh](../../internal/modules/identity/login_service.go#L362) · [Rotação transacional](../../internal/modules/identity/refresh.go#L114) |
| **Migration 0071** | **P1 — confirmado.** O down remove as duas funções e restaura os três `NOT NULL`. Com dois tenants e gestores sem empresa, porém, o down apagou as duas linhas de `onboarding_request` e um refresh restrito, preservando os dois tenants e seus gestores. O up seguinte não recompôs a idempotência. O mesmo provisionamento falhou em `tenant_document_uq` com 23505. Propor rollback com trilha preservada ou interrupção explícita quando a reversão não puder preservar o provisionamento. Provar base populada, retry com a mesma chave e plano de restauração. [Down](../../migrations/0071_identity_company_bootstrap.sql#L175) |
| **RLS e provisionamento** | A e B foram criados com `amparius_app`, sem vínculos de empresa, e o replay anterior ao down devolveu o registro esperado. Em cada contexto RLS, o papel de aplicação viu um tenant, um gestor e um registro próprio, sem ver o tenant oposto. **P1 adicional por inspeção:** o replay de `create_onboarding_without_company` chama `seed_rbac_groups`; no head atual, a semente insere `user_group` a partir de `user_role`. Isso reintroduz a mesma classe de restauração de vínculo revogado que bloqueou o upgrade de #260-A. O ensaio de replay normal não testa uma revogação intermediária. Exigir que replay preserve a revogação e testar com papel e vínculo distintos. `link_user_company` exige tenant do contexto e valida que ambos os IDs pertencem a ele. [Replay da 0071](../../migrations/0071_identity_company_bootstrap.sql#L76) · [Semente da 0070](../../migrations/0070_identity_company_permission_seed.sql#L113) |
| **Provisionamento HTTP no painel** | O repositório implementa `OnboardWithoutCompany`. A busca encontrou chamada dele só no teste. Falta entrada HTTP de produção e prova do fluxo pelo painel, inclusive a entrega de ativação ao gestor. O teste chama `IssueCredentialToken` na fixture. Esse item segue para aceite da jornada do painel/HML. [Repositório](../../internal/modules/identity/onboarding.go#L190) · [Teste de ativação](../../internal/modules/identity/company02a_bootstrap_test.go#L118) |

## Critérios para liberar novo parecer

1. Preservar a idempotência de provisionamento após 71 → 70 → 71 ou recusar a reversão antes de mudar dados quando ela depender de restauração. Testar tenant sem matriz, cadastro já concluído e retry com a mesma chave.
2. Fazer replay de provisionamento convergir sem reconstruir grupos ou reativar vínculo revogado. Acrescentar cenário de dois tenants e revogação antes da repetição.
3. Manter somente `identity.company:read/write` na resposta de refresh que segue restrita. Testar ausência de módulos operacionais no token de resposta, promoção com concorrência, outro usuário e replay/revogação com a mesma chave. Provar o guard no roteador de produção, inclusive metadados de módulos para tenant vinculado sem matriz apta.

## Comandos e saídas locais

```text
goose -dir migrations validate                              exit 0
goose -dir migrations postgres <limpo> up                   versão 71
goose -dir migrations postgres <limpo> down-to 70           versão 70
goose -dir migrations postgres <limpo> up                   versão 71
rolname      | rolsuper | rolbypassrls
amparius_app  | f        | f

go test ./internal/modules/identity -run TestCompany02 -count=1 -v
PASS TestCompany02ABootstrapWithoutCompany
ok github.com/alltomatos/amparius/internal/modules/identity 2.067s
10 rotas operacionais: 409 TENANT_COMPANY_NOT_REGISTERED
GET status Empresa 200, preferência 200, cadastro sem permissão 403, logout 204

go test -p 1 ./internal/modules/identity/... ./internal/platform/auth/... ./internal/platform/http/... ./internal/modules/help/... ./internal/modules/controlplane/... ./cmd/api -count=1 -json
SUITES_EXIT=0; 322 casos aprovados, 12 SKIPs, 6 pacotes aprovados

goose -dir migrations/control postgres <controle> up       versão 4
node scripts/help/build.mjs                                HELP_OK
go test -p 1 ./internal/modules/help/... ./internal/modules/controlplane/... ./cmd/api -count=1 -json
77 casos aprovados, 2 SKIPs, 3 pacotes aprovados
SKIP TestHomologControlPlaneUIServe (servidor HML da UI)
SKIP TestStoreDashboardHTTPPostgres (bancos dedicados da #79)
TestReadyzP95 continua sem medição operacional

go build ./...                                             BUILD_EXIT=0
go vet ./...                                               VET_EXIT=0
gofmt (finais de linha normalizados)                       16/16
git diff --check 279c56e 7bed51d                            exit 0
npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```

O reteste suplementar ampliou temporariamente o teste de bootstrap no checkout isolado, repetiu três vezes e restaurou o arquivo.

```text
go test ./internal/modules/identity -run '^TestCompany02ABootstrapWithoutCompany$' -count=3 -v
QA restricted refresh: finance:read=true, company:write=true
QA other user remains restricted after matrix: true
QA promotion race: winners=1 reuses=1 promoted=true winner refresh revoked=true
[mesmos resultados nas três rodadas]
ok github.com/alltomatos/amparius/internal/modules/identity 5.742s
```

```text
Provisão via amparius_app: created_a=1, created_b=1, replay_a=1
Leitura RLS no tenant A: tenant=1, tenant B=0, gestor=1, registro=1
Leitura RLS no tenant B: tenant=1, tenant A=0, gestor=1, registro=1

goose -dir migrations postgres <populado> down-to 70
goose -dir migrations postgres <populado> up
Estado         tenants  owners  requests  refreshes  provision_function  link_function
BEFORE_DOWN    2        2       2         1          t                   t
AFTER_DOWN     2        2       0         0          f                   f
AFTER_UP_AGAIN 2        2       0         0          t                   t
AFTER_DOWN: onboarding_request.company_id/establishment_id e refresh_token.company_id, is_nullable=NO
Repetir a chave de provisionamento de A:
ERROR: 23505: duplicate key value violates unique constraint "tenant_document_uq"
```

API real em HML, ativação pelo painel, sessão no navegador e publicação seguem sem evidência. Os ensaios usaram dados sintéticos. Nenhuma mudança no código candidato, commit, push, merge ou deploy.
