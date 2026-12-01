# Seed de demonstração (dados fictícios)

Carga idempotente de dados **fictícios** para validar as telas reais do Amparius
(Financeiro, Party e Caixa) sem mockup. Nada aqui é dado pessoal real: nomes e
documentos são obviamente inválidos (`FICTICIO-...`, `*.invalid`).

## Arquivos

| Arquivo | Papel |
| --- | --- |
| `demo-seed.sql` | Cria 2 tenants demo, parties, 30+ títulos, parcelas, pagamentos, 2 sessões de caixa e movimentos. |
| `demo-cleanup.sql` | Remove somente os tenants demo (`DEMO-FICTICIO-TENANT-A/B`), incluindo histórico. |

## Por que SQL e não Go

O seed roda como `amparius_app` (o mesmo papel de produção) e usa a mesma
superfície que o CI/CD já usa para fixtures (`psql` + `identity.create_onboarding`).
Não há build nem dependência nova, e cada `INSERT` passa pela RLS com
`app.tenant_id` definido — o caminho é idêntico ao da aplicação.

## O que é criado

| Tenant | Documento | Conteúdo |
| --- | --- | --- |
| Demo Amparius - Dados Ficticios | `DEMO-FICTICIO-TENANT-A` | 8 parties (pessoas e empresas), 30 títulos (recebíveis e pagáveis), 11 parcelas, 11 pagamentos, 2 sessões de caixa (1 aberta, 1 fechada) e 3 movimentos |
| Isolamento Amparius - Dados Ficticios | `DEMO-FICTICIO-TENANT-B` | 1 empresa, 2 títulos (um sem contraparte) |

Cobertura de casos de tela:

- mais de 25 títulos → paginação de 10/página por cursor (`due_date, id`);
- status `open`, `partially_paid`, `paid` e `cancelled`;
- vencimentos no passado, hoje e no futuro;
- 2 títulos com `party_id` nulo → "Contraparte não resolvida";
- 28 títulos com `party_id` válido → `party_name` resolvido pelo `LEFT JOIN`;
- caixa: uma sessão aberta por usuário e uma fechada com quebra (`-19,50`).

Não são criados: `party.party_company`, `party.address` e `party.contact`
(o papel `amparius_app` não tem `INSERT` nessas tabelas e não abrimos migration
nova para isso), nem itens de catálogo — o seed atual não precisa deles.

## Idempotência

- `identity.create_onboarding` com `onboarding_key` fixa
  (`demo-seed/v1:tenant-a`, `demo-seed/v1:tenant-b`): replay devolve as mesmas
  linhas de tenant/empresa/estabelecimento/usuário.
- Demais linhas: id determinístico (`md5('demo-seed/v1:...')::uuid`) e
  `ON CONFLICT DO NOTHING`.
- Pagamento, movimento e sessão de caixa carregam `idempotency_key`
  determinística; o replay não dispara o trigger de saldo (migration 0037).
- Rodar duas vezes seguidas deixa as contagens iguais (evidência abaixo).

## Aplicar localmente

Com o Postgres do `docker-compose` no ar:

```powershell
Get-Content -Raw scripts\seed\demo-seed.sql |
  docker compose exec -T postgres psql -U amparius_app -d amparius -v ON_ERROR_STOP=1
```

O script imprime o resumo por tenant. Os ids dos tenants demo aparecem no
retorno de `set_config` (contexto RLS) de cada bloco.

## Aplicar em hml (CI/CD)

A DSN vem só de variável de ambiente; nunca commitada nem impressa:

```bash
psql "$AMPA_SEED_POSTGRES_DSN" -v ON_ERROR_STOP=1 -f scripts/seed/demo-seed.sql
```

Requisitos do papel da DSN: `amparius_app` (`NOSUPERUSER`, `NOBYPASSRLS`), com
`EXECUTE` em `identity.create_onboarding` — o mesmo papel que a aplicação usa.
Não é preciso superusuário nem alteração de schema.

## Limpar

```powershell
Get-Content -Raw scripts\seed\demo-cleanup.sql |
  docker compose exec -T postgres psql -U amparius -d amparius -v ON_ERROR_STOP=1
```

O cleanup:

- apaga somente os tenants cujo documento é `DEMO-FICTICIO-TENANT-A` ou
  `DEMO-FICTICIO-TENANT-B`;
- **exige o papel dono** das tabelas (ex.: `amparius`), porque o financeiro é
  append-only: os triggers `BEFORE DELETE` são desabilitados dentro da
  transação e reabilitados antes do `COMMIT` (se algo falhar, tudo reverte);
- aborta sem apagar nada se esses tenants tiverem documento fiscal ou contrato
  funerário, que exigiriam decisão própria;
- em hml, executar em janela com backup verificável (AGENTS.md §2/§9).

## Login no tenant demo

O seed **não cria senha nem token**: o dono do tenant demo fica `pending_auth`,
como manda a regra de não gerar credencial em seed. O login normal continua
funcionando para os usuários existentes; o tenant demo é um tenant separado e,
no modelo atual de autenticação, a sessão não troca de tenant. Para abrir as
telas do demo em hml, o dono do tenant demo precisa concluir um token de
bootstrap emitido pelo operador (fluxo `identity.complete_credential`), fora
deste seed.
