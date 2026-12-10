# Parecer de reteste #260-A — `cc25fc8`

**REPROVADO para merge.** O P1 anterior de recriar vínculos revogados foi fechado no cenário de atualização. A 0070 ainda deixa uma função administrativa acessível ao papel de aplicação sem validação de tenant e concede permissões a grupo não-semente que tenha um código coincidente. No ensaio, essas concessões ficaram no banco depois do down.

Revisão de 10/12/2026 no head local `cc25fc8`, base original `bda3f84`. Conferi o remoto: `main` em `f9435e7` (merge documental do #258), migrations da célula até 0068, sem a branch da entrega no remoto. A integração simulada com a main atual passou. O histórico de execução em HML não foi consultado diretamente. [Issue #260](https://github.com/alltomatos/amparius/issues/260) · [Parecer anterior](issue260a-company-registration-5810527-reteste-parecer.md)

## Posição sobre reescrever a 0070

**A reescrita se sustenta se todas as execuções anteriores foram descartáveis.** A regra do projeto protege migrations já aplicadas em bases persistentes ou compartilhadas. A consulta ao GitHub confirma ausência da 0070 na main e ausência da branch no remoto. O Líder informou que a 0070 não foi aplicada em HML. Dada essa premissa, corrigir a 0070 antes da primeira publicação preserva a sequência. Uma correção em 0072 deixaria a versão defeituosa da 0070 no caminho de instalação. Se aparecer evidência de aplicação anterior em base persistente, preservar o arquivo usado nessa base e emitir correção forward-only. [AGENTS.md](../../AGENTS.md) · [Migration 0070](../../migrations/0070_identity_company_permission_seed.sql)

## Banco populado e correções exigidas

Migrei um banco separado do zero até 69. No primeiro tenant sintético, preparei owner global, admin revogado com papel legado preservado, admin restrito à empresa A, operador e grupo-semente auditor. Comparei as linhas completas de `identity.user_group` e as concessões prévias a cada etapa. No segundo tenant sintético, incluí um grupo com código `admin` e `system_group=false` para verificar a exigência de atuar apenas nos grupos-semente.

- **Regressão do parecer anterior — fechada.** Vínculos e permissões preexistentes ficaram iguais no up, down e novo up. A revogação permaneceu ausente. A restrição à empresa A permaneceu. As cinco novas permissões chegaram aos grupos-semente esperados e saíram no down. A definição da semente voltou ao mesmo MD5 de 69.
- **P1 — função de upgrade acessível pela aplicação.** Confirmei no catálogo `SECURITY DEFINER = t` e `amparius_app EXECUTE = t`. O código recebe um tenant explícito e não verifica o tenant do contexto nem autorização de administração. A única chamada necessária no fluxo entregue ocorre dentro da própria migration. A evidência é a ACL e a leitura do código da função. **Aceite:** manter o backfill exclusivo do papel de migração, retirar EXECUTE do papel da aplicação e de PUBLIC e comprovar a ausência de autorização no catálogo. [Função e ACL](../../migrations/0070_identity_company_permission_seed.sql#L187)
- **P2 bloqueante — escopo e rollback do backfill.** O up seleciona por código sem filtrar `system_group`. O down filtra grupos-semente, mas apaga qualquer ação de `identity.company` desses grupos, com qualquer escopo, em vez das cinco combinações globais introduzidas. No ensaio, o homônimo não-semente ganhou duas permissões e ficou com ambas depois de voltar à versão 69. **Aceite:** aplicar o mesmo conjunto de grupos, ações e escopo no up/down e excluir do backfill grupos não-semente. Reexecutar up/down/up, incluindo grupo homônimo e verificando que todas as concessões do cenário voltam ao estado inicial.
- **Versão de sessão — comportamento esperado a documentar.** O `permission_version` mudou no up e no down por causa dos gatilhos de alteração de permissões. Deve permanecer monotônico para evitar validar sessões antigas. O down restaura a definição da semente e, nos grupos-semente do ensaio, as concessões. O estado completo do banco difere da versão 69 pelos contadores e pelas duas concessões indevidas.

## Regressões funcionais

| Área | Evidência reexecutada |
| --- | --- |
| Escrita e escopo | Matriz e filial persistiram com `amparius_app` sem SUPERUSER/BYPASSRLS, usando as funções da 0069. INSERT direto nas duas tabelas devolveu 42501. Concorrência, segundo cadastro e outro tenant passaram. |
| Matriz apta | Guard 409 → 200 no teste de wrapper. Rejeitados tenant vazio, placeholder `-HML`, empresa suspensa e ausência de estabelecimento matriz. A matriz ativa e válida liberou o wrapper. |
| Idempotência | Matriz e filial preservam IDs no replay integral e com mudança de máscara. Alterar endereço na mesma chave retorna conflito. |
| CNPJ | Rejeitados sequência toda zero e divergência de raiz de matriz ou filial. Normalizador de CNPJ passou. Documento inválido na empresa legada retorna erro tipado e o teste comprova ausência de filial criada. O mapeamento estático da rota é 409 `COMPANY_DOCUMENT_NOT_SANITIZED`. |
| Permissão de Empresa | Resolvedor testado com A permitido, B negado, usuário sem concessão negado e revogação respeitada. Código e contrato do GET exigem `identity.company:read`. O teste com principal HTTP real continua no follow-up acordado. |

## Comandos e saídas locais

Dois bancos PostgreSQL 16 descartáveis. Conexão administrativa para migrations e preparação de fixtures. Sem concessões temporárias ao papel da aplicação.

```text
goose -dir migrations validate                  exit 0
goose -dir migrations postgres <limpo> up        versão 70
goose -dir migrations postgres <limpo> down-to 68
goose: no migrations to run. current version: 68
goose -dir migrations postgres <limpo> up        versão 70
current_user | rolsuper | rolbypassrls | company_insert | establishment_insert
amparius_app | f        | f            | f              | f
ERROR: 42501: permission denied for table company
ERROR: 42501: permission denied for table establishment

go test ./internal/modules/identity -run TestCompany01 -count=1 -v
PASS, incluindo TestCompany01A/A2/A3/B/C/D/E/F
ok github.com/alltomatos/amparius/internal/modules/identity 2.928s

go test ./internal/modules/identity/... -count=1 -json
IDENTITY_EXIT=0, 194 casos executados, 194 PASS, nenhum SKIP
go test ./internal/modules/party -run '^TestNormalizeCNPJ' -count=1
ok github.com/alltomatos/amparius/internal/modules/party 0.243s
go test ./internal/platform/auth/... ./cmd/api -count=1
ok github.com/alltomatos/amparius/internal/platform/auth 1.943s
ok github.com/alltomatos/amparius/cmd/api 1.184s
go build ./...                             BUILD_EXIT=0
go vet ./...                               VET_EXIT=0
gofmt, normalização de CRLF                7/7
git diff --check bda3f84 cc25fc8            exit 0
npm run help:check
HELP_OK: 31 páginas, índice 3927 bytes gzip, desktop validado pelo manifesto.
```

```text
goose -dir migrations postgres <populado> up-to 69
goose: successfully migrated database to version: 69
[preparação das duas fixtures descritas acima]
goose -dir migrations postgres <populado> up
goose -dir migrations postgres <populado> down-to 69
goose -dir migrations postgres <populado> up
Etapa        Vínculos iguais  Perms antigas iguais  Novas seed  Novas não-seed
BEFORE_69    true             true                  0           0
UP_70        true             true                  5           2
DOWN_69      true             true                  0           2
UP_70_AGAIN  true             true                  5           2
seed MD5 BEFORE/DOWN: f50c6084f3bd91961ad6fe4d946dac1b
prosecdef | app_execute
t         | t
pver owner/restrito: BEFORE 10/11, UP 12/13, DOWN 14/15

go test ./internal/modules/identity -run TestCompany01 -count=1
ok github.com/alltomatos/amparius/internal/modules/identity 2.869s
```

Após as suítes havia zero tenants no banco limpo e apenas os dois tenants planejados no banco de upgrade. Os bancos foram removidos com o contêiner. Primeiro login e bloqueio central seguem na #260-A2. Auditoria e autenticação HTTP real seguem no follow-up que bloqueia a publicação. Sem mudanças em HML, commit, push ou merge.
