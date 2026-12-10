# Parecer #260-A — cadastro de empresa e guard do Financeiro

**REPROVADO para merge e publicação.** A sub-fatia falha no primeiro cadastro em PostgreSQL com o papel normal da aplicação. O primeiro login sem empresa ainda não chega às rotas de Configurações > Empresa. O contrato do Financeiro tem cobertura isolada do wrapper, enquanto o requisito de produto exige bloqueio operacional no servidor até existir uma matriz válida.

**Revisão em 10/12/2026.** Base `bda3f845ebd4d7a51c0572f284332cdf414f3e1b`, candidato local `9f22a54`, branch `feat/fin-ui-00-company-registration`. O diff contém os cinco arquivos indicados. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [Decisões](../design/financeiro-decisoes-2026-12-10.md) · [Regras do projeto](../../AGENTS.md)

## Pontos abertos do Engenheiro Go

1. **Permissões — P2 antes de expor o cadastro.** `GET` usa `identity:read`; as duas escritas usam `identity:write`. Essas permissões existem e owner/admin recebem a genérica na semente. A rota de filial recebe `companyId` no caminho e o repositório verifica apenas a pertença ao tenant. A permissão da rota é resolvida no CNPJ da sessão, sem prova de autorização sobre a empresa-alvo. A mensagem do guard chama `Gate.Allows`, que no serviço usa a política de papéis, enquanto a rota usa a permissão efetiva. Recomendo `identity.company:read/write` ou escopo funcional equivalente formalizado, com capacidade específica do cadastro inicial. O mesmo critério de autorização deve decidir mensagem e acesso. **Aceite:** gestor global autorizado, gestor restrito a A autorizado em A e negado em B, papel sem manutenção negado e revogação respeitada. [Rotas](../../internal/modules/identity/company_http.go#L22) · [RBAC efetivo](../../internal/platform/auth/effective_permission.go#L104) · [PRD RF-002](../prd/PRD.md#L114) · [ADR 0056](../adr/0056-rbac-grupos-permissoes-efetivas.md)
2. **Bloqueio de módulos — P1 de aceite da #260.** A #260-A pode concentrar o cadastro e o guard reutilizável do Financeiro, após corrigir o P1 de escrita. O bloqueio de todos os módulos pode vir na sub-fatia seguinte, **antes de disponibilizar sessão sem empresa e antes do aceite/publicação da jornada**. Hoje `main.go` envolve apenas as rotas cujo padrão tem `/v1/finance`. Recomendo regra central com lista explícita de operações de configuração permitidas no estado inicial. **Aceite:** teste no roteador real para leitura e escrita do Financeiro e de cada grupo operacional publicado, com exceção explícita de configuração. Após cadastrar a matriz, revalidar sessão e manter permissionamento e escopo por CNPJ. [Composição da API](../../cmd/api/main.go#L378) · [Decisões 10 e 11](../design/financeiro-decisoes-2026-12-10.md)
3. **Provisionamento, login e vínculo — P1 de aceite da #260.** O `Onboard` cria empresa, estabelecimento e proprietário juntos. Sem empresa vinculada, login e conclusão da ativação retornam `ErrCompanyNotAllowed`, e o middleware normal exige `CompanyID`. A fixture dos testes insere o tenant diretamente com papel administrativo, sem usuário. O `RegisterCompany` grava empresa e estabelecimento, sem vínculo do gestor em `identity.user_company`. Fechar isso em uma sub-fatia de bootstrap/autenticação da #260, acoplada ao bloqueio central. **Aceite:** provisionar tenant e gestor pela entrada de produção do painel, testar login/ativação com autorização restrita à configuração, aviso para usuário sem permissão, primeira matriz sob concorrência, vínculo inicial e reemissão/revalidação de sessão. Tenant com empresa e usuário sem vínculo deve continuar sem acesso aos CNPJs. Cobrir também tenant preexistente sem empresa. [Onboarding](../../internal/modules/identity/onboarding.go#L101) · [Login/ativação](../../internal/modules/identity/login_service.go#L226) · [Middleware](../../internal/platform/auth/middleware.go#L113) · [ADR 0012](../adr/0012-onboarding-inicial.md)

## Achados e critérios de correção

| Prioridade | Evidência e impacto | Critério de aceite |
| --- | --- | --- |
| **P1 — escrita indisponível** | `RegisterCompany` e `RegisterBranch` escrevem diretamente em tabelas para as quais a migration 0009 concede leitura ao papel da aplicação. Até a 0068, o ensaio confirmou ausência de INSERT nas duas. Matriz falha com `SQLSTATE 42501`, replay falha e a corrida resulta em zero sucessos. O HTTP mapeia o erro para 500. | Definir a fronteira de escrita autorizada, de preferência encapsulada e com grants mínimos em migration forward-only. Em banco limpo com `amparius_app` sem `SUPERUSER/BYPASSRLS`, reproduzir POST real, criação atômica, cinco CNPJs válidos **distintos** em concorrência com uma criação e quatro conflitos específicos, replay e isolamento em duas empresas e dois tenants. [Migration 0009](../../migrations/0009_identity_onboarding.sql#L89) · [INSERT da matriz](../../internal/modules/identity/company_registration.go#L145) |
| **P1 — guard libera cadastro incompleto** | `TenantHasCompany` verifica existência de linha não excluída; não distingue matriz válida de documento legado textual, empresa suspensa ou ausência de estabelecimento matriz. O ensaio confirmou `hasCompany=true` com uma linha suspensa e documento placeholder. A mesma checagem de existência impede o POST de primeira empresa quando há linha equivalente. | Definir explicitamente o estado de matriz apta no ADR. Cobrir sem linha, placeholder, suspensa, sem estabelecimento matriz e matriz apta. Entregar caminho de saneamento que preserve registros e vínculos e mantenha bloqueados os módulos enquanto faltar a matriz apta. [Consulta](../../internal/modules/identity/company_registration.go#L60) · [DER](../data/DER.md#L5) |
| **P2 — idempotência não considera endereço** | O hash de matriz e filial omite `street`, `number`, `city`, `state` e `zip`. O ensaio repetiu a chave mudando cidade e recebeu os mesmos IDs, com a cidade original persistida. O contrato promete 409 para corpo diferente. | Incluir todo campo persistido no hash normalizado. Testar replay integral, variação de máscara e conflito ao mudar endereço na matriz e na filial. [Hash da matriz](../../internal/modules/identity/company_registration.go#L106) · [Contrato](../contracts/identity-company-v1.md) |
| **P2 — CNPJ e fronteira empresa/filial** | O helper valida os dois dígitos e aceita formatos numérico e alfanumérico. O ensaio confirmou que sequência toda zero passa na checagem atual e que uma filial de raiz diferente foi aceita. `establishmentDocument` opcional também é validado isoladamente. O ADR 0007 distingue filial da mesma raiz de entidade legal distinta. | Validar documentos não atribuíveis e a raiz entre matriz, entidade legal e filial conforme ADR. Formalizar o identificador consumido por Financeiro, usuário, centro de custo e certificado, com teste de duas entidades legais distintas. Testar CNPJ com DV inválido nas duas rotas e exemplo alfanumérico. DV válido não comprova não colisão em HML. [CNPJ](../../internal/modules/party/cnpj.go#L26) · [ADR 0007 §7](../adr/0007-entitlement-licenca.md#7-tensão-de-modelo-empresacnpj-vs-branch-ponto-central) · [ADR 0054](../adr/0054-centro-custo-por-cnpj.md) |
| **P3 — evidência e contrato HTTP** | O GET não exige chave, embora o contrato diga “Todas exigem”. `TestCompany01C` monta handler simulado e injeta só tenant, sem principal, deixando o ramo do gestor sem teste. Os testes de segunda matriz e cross-tenant aceitam qualquer erro; no ensaio sem grants passaram por causas diferentes do cenário pretendido. A borda versionada não inclui as rotas novas. | Corrigir a documentação da chave, exigir códigos de erro específicos e validar ambas as mensagens com autenticação real. Cobrir wiring e borda no teste de publicação. Incluir resposta e trilha auditável sem PII para as escritas administrativas. [Teste](../../internal/modules/identity/company01a_registration_test.go#L201) · [Borda](../../deploy/staging/Caddyfile) |

O ADR estrutural deve preceder a mudança de bootstrap e hierarquia. Logomarca, certificado de teste em cofre com validade/cadeia e saneamento de HML podem ter entregas próprias, mantendo a #260 aberta até o aceite do conjunto. Validação fiscal real segue adiada.

## Evidência local reexecutada

PostgreSQL 16 descartável, migrations do candidato até Goose 68, conexão administrativa para fixtures e papel normal para o código. Nenhum banco compartilhado foi usado.

```text
goose -dir migrations validate                         exit 0
goose -dir migrations postgres <DSN descartável> up    version 68, exit 0
current_user | rolsuper | rolbypassrls | company_insert | establishment_insert
amparius_app | f        | f            | f              | f

go test ./internal/modules/identity -run TestCompany01 -count=1 -v
FAIL TestCompany01A, TestCompany01B, TestCompany01C
cadastrar empresa: ERROR: permission denied for table company (SQLSTATE 42501)
exatamente 1 das 5 tentativas concorrentes deveria criar a matriz, 0 criaram

go test ./internal/modules/identity -count=1           FAIL, mesmos três testes
go test ./internal/modules/party ./cmd/api -count=1    cmd/api OK, party FAIL
party em bda3f84, 5 testes focados                     mesmas 5 falhas de fixture
                                                      permission denied for table tenant (42501)
go test ./internal/modules/party -run '^TestNormalizeCNPJ' -count=1   OK
go build ./...                                        exit 0
go vet ./...                                          exit 0
gofmt                                                 4/4, normalizando CRLF do checkout
git diff --check bda3f84 9f22a54                       exit 0
npm run help:check                                    HELP_OK: 31 páginas, índice 3927 bytes gzip
```

**Diagnóstico isolado.** Com INSERT concedido temporariamente nas duas tabelas só no banco descartável, os três testes focados passaram, incluindo 409 → 200 no wrapper. A mutação manteve o bloqueio mesmo após cadastro: `TestCompany01C` falhou com `status = 409, esperava 200`; a versão restaurada passou. Quatro verificações temporárias confirmaram os comportamentos descritos acima: sequência zero aceita, placeholder suspenso satisfaz o guard, mudança de cidade repete IDs e filial de raiz distinta é aceita. Os grants foram revogados, as alterações de ensaio removidas e o banco ficou com zero tenants de teste.

**Segue sem evidência:** primeiro login/ativação e cadastro pela API real com perfil gestor, sessão restrita, bloqueio universal, permissão na empresa-alvo, acesso pela borda e inventário/saneamento HML. O teste com grant temporário isolou a causa da falha e não comprova a entrega. Sem alteração do código entregue, commit, push, merge ou deploy.
