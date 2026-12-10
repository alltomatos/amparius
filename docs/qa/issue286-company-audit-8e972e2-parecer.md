# Parecer da #286 — Trilha de cadastro de empresa — 8e972e2

**REPROVADO para merge.** A trilha persiste dados de requisição que o cliente controla. Confirmei que o valor de um CNPJ sintético enviado como `X-Request-Id` foi gravado integralmente na coluna `request_id`, contrariando a garantia de trilha sem dados pessoais. Usei o commit `8e972e252d5fecb928465faf28f13c8ac35ef794` sobre `67ed402`, PostgreSQL 16 descartável e `amparius_app` sem SUPERUSER, BYPASSRLS ou concessões temporárias. Os testes HTTP subiram o roteador do binário e usaram autenticação real e dados sintéticos.

## P1 — Dado controlado pelo cliente na trilha

O [middleware](../../internal/platform/http/middleware.go#L32) mantém IDs recebidos que passam na validação sintática. O [handler](../../internal/modules/identity/company_http.go#L113) repassa essa correlação à trilha. A [migration](../../migrations/0072_identity_company_registration_audit.sql#L95) só apara espaços e limita o tamanho. A trilha não tem colunas de nome, CNPJ, endereço, e-mail ou corpo bruto. O teste original confirma a ausência dos dados da ficha no JSON da trilha, mas o campo livre de correlação contradiz a garantia declarada no [ADR 0064](../../docs/adr/0064-trilha-auditavel-cadastro-empresa.md).

- Sem cabeçalho, confirmei que o servidor gera e grava a correlação. Um cabeçalho de origem não alterou `origin=api`. A função SQL e a entrada do repositório ainda recebem origem textual.
- O replay manteve um evento. Negativa e erro de escrita mantiveram o estado anterior. O erro HTTP interno da escrita usa mensagem genérica. A revisão é da trilha de cadastro e não certifica outros logs da requisição.
- **Aceite:** persistir apenas correlação de origem confiável e limitar `origin` a valores definidos pelo sistema. Cobrir cabeçalho ausente, fornecido pelo cliente com valor válido sintaticamente, replay e falha. Nenhum valor de entrada deve reaparecer na trilha. O teste de replay deve preservar a identidade do evento original.

## Atomicidade

Forcei falha no INSERT da trilha com SQLSTATE `23514`, depois da escrita de matriz. Em outra transação, forcei erro ao fechar o registro de idempotência, depois do INSERT do evento. Em ambos os casos a contagem final foi **zero** para empresa, estabelecimento, vínculo, evento e chave. Uma tentativa válida após as falhas conseguiu cadastrar. A suíte original também confirmou que a segunda matriz rejeitada não cria evento.

## Função, ACL e autorização

- **ACL e RLS.** Catálogo confirmou `SECURITY DEFINER`, `search_path=identity, public`, `EXECUTE` para aplicação e dono e ausência de `EXECUTE` para `PUBLIC`. A aplicação não tem `SELECT` nem `INSERT` direto na trilha e não pode criar objetos em `identity` ou `public` nesta base. A tabela tem RLS. O INSERT direto e as três tentativas de usar ator, empresa ou estabelecimento do segundo tenant no contexto do primeiro deram `42501`.
- **P2 — Integridade do evento chamada pela aplicação.** A função valida a existência do ator e dos alvos no tenant, mas, por leitura, não verifica se o estabelecimento pertence à empresa indicada nem vincula o evento a uma escrita de cadastro específica. Também aceita origem textual. Revisar a vinculação do estabelecimento à empresa e a procedência da chamada. O teste HTTP confirmou que o caminho normal usa o ator autenticado. A validação de pares incorretos no mesmo tenant ficou na revisão estática.
- **Escopo e mensagens.** Mesmo vinculado a A e B, o gestor com escrita concedida somente em A obteve 201 em A e 403 em B, sem novo evento. Auditor e gestor revogado foram rejeitados com os tokens existentes. Sem empresa, confirmei 409 com orientação de cadastrar para o owner e de procurar administrador para o auditor. O owner cadastrou e promoveu a sessão no teste original. O cenário com autenticador sem método de autorização por empresa falha fechado por inspeção.
- **Revogação durante a requisição.** O teste executado revoga antes da nova chamada. A autorização por alvo acontece no [handler](../../internal/modules/identity/company_http.go#L141), antes da leitura do corpo e da transação da escrita. O código não apresenta revalidação transacional após esse ponto. Confirmação dinâmica nesse intervalo permanece pendente. Se a regra exige revogação imediata de requisição já admitida, explicitar o ponto de autorização e cobri-lo em teste sincronizado.

## Migration 0072 e rollback

- `goose validate` e `up` limpo até 72 passaram. Em outra base, `72 → 71 → 70 → 72` passou. Em 71, a tabela e a função de auditoria já estavam ausentes.
- Com tenant pendente, o down de 0072 concluiu, o de 0071 abortou com `P0001` e preservou o tenant. A versão ficou em 71, pois as migrations são confirmadas separadamente. A trilha não impediu a passagem para 71.
- O down de 0072 remove a tabela e seus eventos pelo DDL. Tratar a preservação de evidência antes de rollback em ambiente com histórico. A rodada de rollback usou trilha vazia.

## Comandos e saídas

Saídas abreviadas. Os DSNs da execução apontaram para o contêiner local descartável. As sondagens foram temporárias, e os arquivos do candidato foram restaurados.

```text
goose -dir migrations validate
[exit 0]
goose -dir migrations up
OK   0071_identity_company_bootstrap.sql
OK   0072_identity_company_registration_audit.sql
goose: successfully migrated database to version: 72
amparius_app | rolsuper=f | rolbypassrls=f

go test -p 1 ./internal/modules/identity ./cmd/api -run '^TestCompany286' -count=1 -v
--- PASS: TestCompany286AuditTrail (0.28s)
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.49s)

# Mesmo comando com as sondagens temporárias
INSERT da trilha rejeitado 23514; empresa, estabelecimento, vínculo, evento e chave = 0
UPDATE de idempotência após trilha rejeitado; empresa, estabelecimento, vínculo, evento e chave = 0
amparius_app: INSERT direto e três referências cruzadas rejeitados com 42501
--- PASS: TestCompany286QAAtomicAndACL (0.29s)
X-Request-Id com CNPJ sintético persistiu; X-Origin não alterou origin=api
gestor vinculado a A e B; permissão de escrita concedida só em A
sem X-Request-Id na filial: correlação gerada no servidor, persistida
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.44s)
409 com token sem empresa: owner orientado a cadastrar; auditor orientado a procurar administrador
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.63s)

goose -dir migrations down-to 71
goose: no migrations to run. current version: 71
no_audit_table=t | no_audit_function=t
goose -dir migrations down-to 70
goose: no migrations to run. current version: 70
goose -dir migrations up-to 72
goose: successfully migrated database to version: 72
# down-to 70 com tenant sem empresa
ERROR: reversao da 0071 insegura com provisionamentos pendentes: tenant sem empresa (SQLSTATE P0001)
goose: version 71
tenants_preserved=1

go test -p 1 ./internal/modules/identity/... ./internal/platform/auth/... ./internal/platform/http/... ./internal/modules/help/... ./cmd/api -count=1
ok  github.com/alltomatos/amparius/internal/modules/identity  36.126s
ok  github.com/alltomatos/amparius/internal/platform/auth     1.831s
ok  github.com/alltomatos/amparius/internal/platform/http     2.131s
ok  github.com/alltomatos/amparius/internal/modules/help      1.852s
ok  github.com/alltomatos/amparius/cmd/api                    2.313s

go build -o <temporário> ./cmd/api
go vet ./internal/modules/identity/... ./cmd/api
git diff --check 67ed402..8e972e2
[exit 0, sem saída]
gofmt <arquivo> comparado ao original com finais de linha normalizados
[6 arquivos idênticos]

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```

Gate local. A homologação do saneamento, a revogação no intervalo entre autorização e escrita e o smoke em hml permanecem pendentes.
