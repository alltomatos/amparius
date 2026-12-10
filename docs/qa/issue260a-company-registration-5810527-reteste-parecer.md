# Parecer de reteste #260-A — `5810527`

**REPROVADO para merge.** Os bloqueios de escrita e de matriz inapta do parecer anterior foram corrigidos nos cenários retestados. A migration 0070 introduz um **P1 de atualização**: em base com dados de versão 69, recriou um vínculo administrativo global previamente removido. O rollback deixou o vínculo recriado e a versão nova da função de semente. A publicação em HML segue bloqueada.

Revisão local em 10/12/2026 de `5810527`, branch `feat/fin-ui-00-company-registration`, base `bda3f84`, com `9f22a54` e `4cce4ab` no caminho. A primeira prova rodou com PostgreSQL 16 descartável, sem grants temporários. A atualização com dados preexistentes foi repetida em outro banco descartável. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [parecer anterior](issue260a-company-registration-9f22a54-parecer.md)

## Resultado por achado

| Achado anterior | Reteste e conclusão |
| --- | --- |
| **P1 — escrita em matriz/filial** | **Fechado no repositório.** DDL 0069 executa as escritas com duas funções `SECURITY DEFINER`, valida o tenant do contexto e restringe o EXECUTE. O cadastro persistiu matriz e filial com o papel normal. Os INSERTs diretos continuam negados nas duas tabelas com 42501. A corrida com cinco documentos distintos provou um sucesso e quatro `ErrCompanyAlreadyRegistered`. O teste de segunda matriz também passou com asserção temporária do erro exato. Outro tenant retornou `ErrEstablishmentCompanyNotFound` no teste existente. [Migration 0069](../../migrations/0069_identity_company_registration_functions.sql) · [Testes](../../internal/modules/identity/company01a_registration_test.go) |
| **P1 — guard de matriz apta** | **Fechado para os estados da #260-A.** `TestCompany01D` rejeitou tenant vazio, placeholder `-HML`, empresa suspensa e empresa ativa sem estabelecimento matriz. Aceitou empresa ativa com CNPJ válido e matriz ativa. `TestCompany01C` passou com 409 → 200 no wrapper de teste. A empresa mais antiga é a candidata conforme o ADR. Um legado ocupado continua exigindo saneamento antes de liberar o Financeiro. [ADR 0062](../adr/0062-matriz-apta.md) |
| **P2 — idempotência** | **Fechado no repositório.** Matriz e filial devolvem os mesmos IDs em replay integral e com máscara diferente. Mudança de endereço devolve `ErrGroupIdempotencyConflict` nas duas. [Testes de replay](../../internal/modules/identity/company01a_registration_test.go#L111) |
| **P2 — CNPJ e raiz** | Os testes rejeitam dígito incorreto, sequência toda zero e raiz divergente de matriz ou filial com empresa válida. A suíte do normalizador, com CNPJ alfanumérico, passou. **Ressalva:** se o documento da empresa legada não normaliza, a condição de raiz do cadastro de filial é pulada. Definir comportamento com o saneamento e cobrir empresa legada com CNPJ inválido. Validação de dígito não comprova a origem ou não colisão do CNPJ de HML. [Normalizador](../../internal/modules/party/cnpj.go#L26) · [Cadastro de filial](../../internal/modules/identity/company_registration.go#L263) |
| **P2 — permissão por empresa-alvo** | **Comprovada no resolvedor**, com serviço e banco reais: A permitido, B negado, usuário sem concessão negado e revogação em runtime respeitada. A API de produção instala o resolvedor de permissões. A prova HTTP assinada ainda falta. O handler aceita um autenticador sem a interface de checagem do alvo e a mensagem do guard continua consultando papéis estáticos, inclusive a permissão genérica. No follow-up, exigir decisão efetiva e falha fechada para a empresa-alvo, confirmar precedência com vínculo a CNPJ e cobrir revogação pela rota real. [Handler](../../internal/modules/identity/company_http.go#L164) · [Permissão efetiva](../../internal/platform/auth/effective_permission.go#L130) |
| **P3 — evidência e contrato HTTP** | A borda passa na adaptação local. A chave é exigida só nas escritas. Ainda há divergência documental: a tabela do contrato diz que o GET requer só autenticação, enquanto a rota exige `identity.company:read`. Falta teste HTTP do principal real, mensagem para os dois perfis, mapeamento de erros e trilha. [Contrato](../contracts/identity-company-v1.md#L11) · [Rotas](../../internal/modules/identity/company_http.go#L38) |

## P1 novo — atualização 0070 restaura acesso revogado

A 0070 reaplica `identity.seed_rbac_groups` a todos os tenants existentes. No processo, a função reconstrói vínculos globais de `identity.user_group` a partir de `identity.user_role`. O fluxo normal de remoção de grupo apaga o vínculo efetivo e preserva o papel legado. O ensaio com fixture sintética em 69 reproduziu o problema de compatibilidade: depois da remoção, havia zero vínculos administrativos; após o upgrade para 70, havia um vínculo administrativo global. O down da 0070 conservou o vínculo criado e deixou a função com as permissões de Empresa. [Backfill](../../migrations/0070_identity_company_permission_seed.sql#L101) · [Execução por tenant](../../migrations/0070_identity_company_permission_seed.sql#L177) · [Remoção efetiva](../../internal/modules/identity/rbac_admin.go#L856)

**Aceite para liberar merge.** Limitar o backfill às concessões novas nos grupos-semente esperados e preservar a lista de membros existente. Separar semente de tenants novos do upgrade. Com base 69 populada, provar que revogação de grupo se mantém, vínculo restrito continua restrito, owner/admin aprovados ganham a permissão prevista e usuários comuns permanecem sem acesso. Testar down/up com dados e comparar vínculos e definição da semente. Manter migrations já publicadas forward-only.

## Follow-up e publicação

**Aprovo abrir um follow-up vinculado à #260 para auditoria e teste HTTP real, bloqueando a publicação.** Deve cobrir criação de matriz e filial, autorização no CNPJ-alvo, revogação com o mesmo token, ambas as mensagens de matriz ausente e efeitos em banco. A trilha deve conter IDs opacos de ator, tenant e alvo, operação, resultado e correlação, sem CNPJ, endereço ou corpo bruto. Testar que replay não duplica o evento de escrita e que a negativa não altera dados. Alinhar contrato e autenticação na mesma entrega.

A **#260-A2** mantém primeiro login, provisionamento/sessão restrita e bloqueio central dos módulos. O saneamento inventariado e o smoke HML continuam necessários antes da publicação do Financeiro para tenants com documentos legados. O P1 da migration é correção da #260-A e bloqueia o merge deste head.

## Comandos e saídas

Trechos da execução local, com DSNs do ambiente descartável omitidos.

```text
goose -dir migrations validate
exit 0
goose -dir migrations postgres <admin> up
OK 0069_identity_company_registration_functions.sql
OK 0070_identity_company_permission_seed.sql
goose: successfully migrated database to version: 70
goose -dir migrations postgres <admin> down-to 68
OK 0070_identity_company_permission_seed.sql
OK 0069_identity_company_registration_functions.sql
goose: no migrations to run. current version: 68
goose -dir migrations postgres <admin> up
goose: successfully migrated database to version: 70
goose -dir migrations postgres <admin> version
goose: version 70

current_user | rolsuper | rolbypassrls | company_insert | establishment_insert
amparius_app | f        | f           | f              | f
INSERT INTO identity.company DEFAULT VALUES
ERROR: 42501: permission denied for table company
INSERT INTO identity.establishment DEFAULT VALUES
ERROR: 42501: permission denied for table establishment

go test ./internal/modules/identity -run TestCompany01 -count=1 -v
PASS
ok   github.com/alltomatos/amparius/internal/modules/identity   2.800s
go test ./internal/modules/identity/... -count=1
ok   github.com/alltomatos/amparius/internal/modules/identity   45.804s
go test ./internal/modules/party -run '^TestNormalizeCNPJ' -count=1
ok   github.com/alltomatos/amparius/internal/modules/party      0.230s
go test ./internal/platform/auth/... ./cmd/api -count=1
ok   github.com/alltomatos/amparius/internal/platform/auth      2.108s
ok   github.com/alltomatos/amparius/cmd/api                     1.255s
go test ./internal/modules/identity -run TestCompany01ARegisterMatrizAndBranch -count=1
ok   github.com/alltomatos/amparius/internal/modules/identity   0.673s
go build ./...                            exit 0
go vet ./...                              exit 0
gofmt, com normalização do CRLF           7/7
git diff --check bda3f84 5810527           exit 0
caddy adapt --adapter caddyfile --config deploy/staging/Caddyfile
CADDY_ADAPT_EXIT=0
npm run help:check
HELP_OK: 31 páginas, índice 3927 bytes gzip, desktop validado pelo manifesto.
```

```text
goose -dir migrations postgres <admin-upgrade> up-to 69
goose: successfully migrated database to version: 69
fixture legada: DELETE 1 vínculo de admin, papel histórico preservado
BEFORE_0070        admin_links=0   global_admin_links=0
goose -dir migrations postgres <admin-upgrade> up
goose: successfully migrated database to version: 70
AFTER_0070         admin_links=1   global_admin_links=1
goose -dir migrations postgres <admin-upgrade> down-to 69
goose: no migrations to run. current version: 69
AFTER_DOWN_0070    admin_links=1   global_admin_links=1
seed_still_contains_company = t
```

A fixture da suíte deixou zero tenants no banco de testes. A asserção temporária foi restaurada. A atualização isolada usou outro banco, removido com o contêiner. Sem escrita em HML, alteração de código no checkout compartilhado, commit, push ou merge.
