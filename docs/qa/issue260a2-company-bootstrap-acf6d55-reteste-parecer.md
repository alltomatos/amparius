# Parecer de reteste #260-A2 — `acf6d55`

**APROVADO COM RESSALVAS. Merge liberado.** Os bloqueios de `7bed51d` foram fechados por rollback abortivo, replay sem reconstrução de grupos e filtro do refresh restrito. A ressalva é operacional: **o down continua indisponível após o primeiro provisionamento sem empresa, mesmo depois do cadastro da matriz e da remoção dos refreshes restritos**. O registro histórico mantém os campos de empresa nulos. A recusa preserva os dados e a idempotência. Para publicação, documentar a reversão por restauração testada ou correção forward-only. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [Parecer anterior](issue260a2-company-bootstrap-7bed51d-parecer.md) · [ADR 0063](../adr/0063-sessao-restrita-sem-empresa.md)

Revisão local em 10/12/2026, head `acf6d55` sobre `7bed51d`, base `279c56e`. PostgreSQL 16 novo e descartável, célula em 71 e controle em 4. `amparius_app` sem SUPERUSER/BYPASSRLS e sem permissões temporárias. A prova com um executor não proprietário usou outro papel auxiliar em base descartável.

## Resultados das quatro verificações

1. **Instalação e regressões.** A base limpa fez 71 → 70 → 71. Os testes do candidato confirmaram replay sem restaurar o vínculo revogado, refresh sem empresa com permissões de Empresa apenas, auditor ainda restrito após o cadastro, concorrência da promoção com uma vitória e um reuso detectado, revogação da família e replay da mesma chave com resposta idêntica. Esse último caso é repetição válida; cache com chave igual após logout/revogação continua fora da evidência deste reteste. [Serviço de login](../../internal/modules/identity/login_service.go#L473) · [Teste principal](../../internal/modules/identity/company02a_bootstrap_test.go)
2. **Resistência do down.** Com três tenants, dois CNPJs já cadastrados e um refresh restrito, o proprietário recebeu `P0001` e o executor não proprietário recebeu `42704` sob RLS por ausência do contexto de tenant. O ledger ficou em 71 e o snapshot de dados, funções e nulabilidade permaneceu igual. Em outro clone, concluí a última matriz e retirei o refresh sintético para isolar a causa: zero tenants sem empresa, zero refreshes restritos e dois registros de origem nulos. O down recusou apenas pelos registros nulos. Simulei separadamente histórico Goose marcando a 71 como revertida apesar de o schema ainda estar em 71: `down-to 70` foi no-op porque consultou a versão registrada. A operação preservou a divergência introduzida, sem alterar o schema. Conferir versão e catálogo como parte do procedimento de reversão. [Down 0071](../../migrations/0071_identity_company_bootstrap.sql#L174)
3. **Resistência do replay.** Duas chaves diferentes com o mesmo documento foram limitadas pela unicidade de tenant. A segunda recebeu `23505` e as contagens se mantiveram. Cinco chamadas simultâneas com a mesma chave, em três rodadas, devolveram os mesmos IDs e criaram um tenant, um gestor e um registro por rodada. Depois de cadastrar a matriz e vincular o gestor, a chamada repetida devolveu o tenant/gestor originais e a matriz permaneceu única. O registro ainda representa a operação de origem, com `company_id` e `establishment_id` nulos. A resposta do provisionamento só contém IDs do tenant/gestor. Ao montar o painel, definir resposta tipada para documento já usado com chave diferente e consultar situação atual de Empresa separadamente. [Função de provisionamento](../../migrations/0071_identity_company_bootstrap.sql#L32) · [Registro original](../../migrations/0071_identity_company_bootstrap.sql#L104)
4. **Visibilidade e metadados.** No roteador de produção com principal de teste e bancos reais, um token vinculado sem matriz apta recebeu lista vazia. Restaurada a matriz, o tenant A viu apenas seus módulos e a licença opcional de B não apareceu. No ensaio adicional, a licença própria ativa apareceu e deixou de aparecer quando desativada ou vencida. O modelo de licença usa estado `inactive` para desativação. A sessão sem empresa recebeu `modules:[]`; quatro GETs de metadados (empresas, lista/detalhe de licenças de outra empresa e usuários) devolveram 409. A leitura das exceções identificou apenas configuração do próprio tenant, dados do próprio usuário, ajuda global e módulos vazios. A autorização completa no navegador e na borda HML segue para homologação. [Módulos visíveis](../../internal/modules/controlplane/visible_modules.go#L115) · [Vigência da licença](../../internal/modules/entitlement/read.go#L77)

## Comandos e saídas

```text
goose -dir migrations validate                           exit 0
goose -dir migrations postgres <célula> up               versão 71
goose -dir migrations postgres <célula> down-to 70       versão 70
goose -dir migrations postgres <célula> up               versão 71
goose -dir migrations/control postgres <controle> up     versão 4
amparius_app | rolsuper=f | rolbypassrls=f

go test -p 1 ./internal/modules/identity ./cmd/api -run '^TestCompany02' -count=1
ok github.com/alltomatos/amparius/internal/modules/identity 2.441s
cmd/api: filtro acima não seleciona casos

go test -p 1 ./internal/modules/identity/... ./internal/platform/auth/... ./internal/platform/http/... ./internal/modules/help/... ./internal/modules/controlplane/... ./cmd/api -count=1 -json
353 casos passaram, 6 pacotes passaram, 3 SKIPs, 0 falhas
SKIPs: TestReadyzP95, TestHomologControlPlaneUIServe, TestStoreDashboardHTTPPostgres
go build ./...                      BUILD_OK
go vet ./...                        VET_OK
gofmt com CRLF normalizado          18/18
git diff --check 279c56e acf6d55     exit 0
npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```

```text
goose -dir migrations postgres <misto-dono> down-to 70
ERROR: reversao da 0071 insegura ... (SQLSTATE P0001)
MIXED_DOWN_EXIT=1
goose -dir migrations postgres <misto-nao-dono> down-to 70
ERROR: unrecognized configuration parameter "app.tenant_id" (SQLSTATE 42704)
NONOWNER_DOWN_EXIT=1
goose: version 71
antes e depois: tenants=3, companies=2, refresh=1, functions=2, nullable=3
md5 dos registros antes e depois: 8ad3194537434ee26633a2c2d80465e6

goose -dir migrations postgres <clone-com-historico-inconsistente> down-to 70
goose: no migrations to run. current version: 70
schema registrado no snapshot: funções=2, colunas nullable=3, dados inalterados

goose -dir migrations postgres <clone-matrizes-concluidas> down-to 70
tenants sem empresa=0; refreshes restritos=0; registros nulos=2
ERROR: reversao da 0071 insegura ... (SQLSTATE P0001)
COMPLETED_DOWN_EXIT=1; goose: version 71

chave diferente, mesmo documento:
ERROR: 23505: duplicate key value violates unique constraint "tenant_document_uq"
replay após a matriz:
same_tenant_owner=1; record_still_null=t; matrices=1

go test ./internal/modules/identity -run '^TestQAProvisionConcurrentReplay$' -count=3 -v
QA cinco chamadas simultâneas: mesmos IDs, tenants=1 requests=1 owners=1
[mesmo resultado nas três rodadas]
ok github.com/alltomatos/amparius/internal/modules/identity 1.282s

go test ./cmd/api -run '^TestVisibleModulesLegacyTenantWithoutAptaMatrix$' -count=1 -v
QA licença Funeral: ativa visível, desativada e expirada ocultas
QA sessão restrita: módulos vazios, 4 leituras de metadados retornaram 409
ok github.com/alltomatos/amparius/cmd/api 1.143s
```

As verificações adicionais de concorrência e licenças foram executadas com testes temporários no checkout isolado e removidas. A base de testes Go terminou com zero tenants. Nenhum merge, deploy nem publicação foi executado.

**Publicação em HML segue separada:** jornada HTTP de provisionamento pelo painel, tela, auditoria/HTTP real, saneamento e smoke ainda precisam da evidência própria. Antes da publicação, o Líder confirma a identidade proprietária usada pelo Goose e o procedimento de recuperação quando a 0071 recusar rollback.
