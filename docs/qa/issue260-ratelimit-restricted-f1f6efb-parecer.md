# Parecer — Rate limit da sessão restrita da #260 — f1f6efb

**APROVADO para merge e novo deploy em hml.** O candidato elimina o 503 na configuração de uma sessão sem empresa. A rota operacional continua bloqueada. A validação da publicação deve incluir o smoke da mesma jornada com o limitador ligado em hml.

Revisei `f1f6efb9eb71158f1aadc23e0916050ef85be8d4` sobre `019420d` em worktree isolado. O diff contém somente `ratelimit.go` e `ratelimit_test.go`. Reexecutei testes com dublê de autenticação para as cotas e com o roteador real, JWT e PostgreSQL 16 descartável para a jornada. A célula estava na migration 72 e o control plane na 4. Ambos os papéis de aplicação estavam sem SUPERUSER e BYPASSRLS.

## Resultados

| Caso | Evidência |
| --- | --- |
| Rota operacional na sessão restrita | `GET /v1/finance/titles` retornou 409 `TENANT_COMPANY_NOT_REGISTERED`. No teste com dublê, o handler de Financeiro recebeu zero chamadas mesmo após esgotar a cota por usuário. A cota por IP foi mantida abaixo do limite. |
| Isolamento da cota | Sessão restrita e normal do mesmo `tenant:user` dividiram a cota mesmo com empresa diferente ou nula. Outro usuário no mesmo tenant e o mesmo UUID de usuário em outro tenant mantiveram a própria cota. Leitura e escrita tiveram contadores distintos. |
| Login, refresh e logout | Login 200 e refresh restrito 200. Logout da sessão restrita 204. O refresh revogado pelo logout retornou 401 `REFRESH_INVALID`. |
| Jornada de Empresa | GET company 200 com `hasCompany:false`; visible-modules 200 com `modules:[]`; cadastro da matriz com `Idempotency-Key` 201, replay sem duplicar evento, refresh de promoção 200 confirmando a empresa criada e GET company autenticado depois da promoção 200. |
| Mutação | Reverti apenas a chamada do limitador para `PrincipalFromContext` no checkout de teste. Os dois testes de sessão restrita falharam com 503, incluindo `AUTHENTICATION_UNAVAILABLE` no GET. O teste de sessão normal permaneceu verde. Restaurei o código e os três passaram. |

No [roteador](../../internal/platform/http/server.go#L155), o limitador por IP envolve a autenticação, enquanto o limitador pós-auth lê o principal já validado. Em rotas operacionais, a proteção da empresa atua antes do limitador por tenant e usuário. O [limitador](../../internal/platform/http/ratelimit.go#L173) mantém a mesma chave `tenant:user`; a mudança apenas permite ler o principal sem empresa. Login e refresh são rotas públicas de autenticação com fluxo próprio. Logout usa autosserviço autenticado e admite sessão sem empresa.

## Novo deploy

Usar o SHA efetivamente integrado, verificar que o limitador está ativo e retestar com tenant de teste sem matriz. Registrar 409 no Financeiro antes do cadastro, GET company e visible-modules em 200, POST de matriz com replay em 201, promoção em 200, e login, refresh e logout. Confirmar a entrada em Configurações > Empresa no navegador e registrar versão da API e evidência do smoke. A revisão não executou merge, commit ou deploy e não conferiu o tráfego pela borda de hml.

## Comandos e saídas

```text
goose -dir migrations validate
[exit 0]
goose -dir migrations up
goose: successfully migrated database to version: 72
goose -dir migrations/control up
goose: successfully migrated database to version: 4

go test -p 1 ./internal/platform/http/... ./internal/platform/auth/... ./cmd/api -count=1
ok  	github.com/alltomatos/amparius/internal/platform/http	1.542s
ok  	github.com/alltomatos/amparius/internal/platform/auth	1.786s
ok  	github.com/alltomatos/amparius/cmd/api	2.790s

go test -p 1 ./internal/platform/http ./cmd/api -run 'Test(QARateLimit|RateLimitSessao|Company286HTTP)' -count=1 -v
--- PASS: TestQARateLimitRestrictedTenantIsolation (0.00s)
mesmo tenant:user restrito/normal compartilha cota; outro tenant ou usuário independente; leitura e escrita separadas; rota operacional 409, handler 0
GET /v1/finance/titles -> 409 TENANT_COMPANY_NOT_REGISTERED
GET /v1/identity/company -> 200 "hasCompany":false
GET /v1/users/me/visible-modules -> 200 "modules":[]
POST /v1/auth/login -> 200 "restricted":true
POST /v1/auth/refresh -> 200 "restricted":true
POST /v1/auth/logout -> 204
POST /v1/auth/refresh -> 401 REFRESH_INVALID
POST /v1/identity/companies com Idempotency-Key -> 201
POST /v1/auth/refresh de promoção -> 200
--- PASS: TestCompany286HTTPAuditAndAuthorization (1.87s)

go test ./internal/platform/http -run '^TestRateLimitSessao' -count=1 -v
[mutação: principal exige empresa]
sessão restrita em rota de configuração com limitador ligado = 503, quer 200
code=AUTHENTICATION_UNAVAILABLE
--- FAIL: TestRateLimitSessaoRestritaAcessaRotaDeConfiguracaoComLimitadorLigado
--- PASS: TestRateLimitSessaoNormalContinuaAcessandoRotaDeConfiguracao
--- FAIL: TestRateLimitSessaoRestritaAindaRespeitaCotaDeTenantUsuario
negative_exit=1
[restaurado]
--- PASS: TestRateLimitSessaoRestritaAcessaRotaDeConfiguracaoComLimitadorLigado
--- PASS: TestRateLimitSessaoNormalContinuaAcessandoRotaDeConfiguracao
--- PASS: TestRateLimitSessaoRestritaAindaRespeitaCotaDeTenantUsuario

go build -o <temporário> ./cmd/api
go vet ./internal/platform/http/... ./internal/platform/auth/... ./cmd/api
git diff --check 019420d..f1f6efb
[exit 0, sem saída]
[gofmt normalizado: os dois arquivos conferem]

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.
```

As sondagens e a mutação foram temporárias. Os arquivos do candidato foram restaurados e o checkout de teste ficou limpo.
