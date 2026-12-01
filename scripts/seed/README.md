# Seed de demonstração (dados fictícios)

Carga idempotente de dados **fictícios** para validar as telas reais do Amparius
(Financeiro, Party e Caixa) sem mockup. Nada aqui é dado pessoal real: nomes e
documentos são obviamente inválidos (`FICTICIO-...`, `*.invalid`).

## Modos

| Modo | Como | Uso |
| --- | --- | --- |
| **Alvo** | `-v target_owner_email='<email>'` | Carrega no tenant que o login já usa (hml). Não cria tenant/empresa/usuário, não toca no status do dono e **não cria sessão de caixa aberta**. |
| **Tenants demo A/B** | `-v include_demo_tenants=1` | Cria `Demo Amparius` e `Isolamento Amparius` só para a prova de isolamento. Mantêm as duas sessões de caixa (o usuário deles nunca tem sessão). |

Padrão da flag: **0 quando `target_owner_email` é informado**; sem alvo, é
obrigatório passar `0` ou `1` explicitamente (o script aborta se ficar omisso),
para o CI/CD não criar dois tenants demo por esquecimento.

O e-mail nunca entra em arquivo nem no código: vem por variável na execução.

## Preflight do CI/CD (somente leitura)

Antes de rodar o seed, confirme que o e-mail resolve exatamente um tenant:

```bash
psql "$AMPA_SEED_POSTGRES_DSN" -Atc \
  "SELECT count(*) FROM identity.resolve_login_candidates('$AMPA_SEED_TARGET_EMAIL')"
```

O resultado deve ser `1`. `0` ou `>1` aborta o seed (0 = sem usuário; >1 =
ambíguo, com a lista de tenants na mensagem).

## Arquivos

| Arquivo | Papel |
| --- | --- |
| `demo-seed.sql` | Modo alvo + tenants demo: parties, 30+ títulos, parcelas, pagamentos e caixa. |
| `demo-cleanup.sql` | Remove os dois tenants demo (`DEMO-FICTICIO-TENANT-A/B`) por inteiro. |
| `demo-cleanup-target.sql` | **Rollback do modo alvo**: remove só as linhas demo do tenant alvo, preservando tenant, empresa, estabelecimento, usuário e dados pré-existentes. |

## Por que SQL e não Go

O seed roda como `amparius_app` (o mesmo papel de produção) e usa a mesma
superfície que o CI/CD já usa para fixtures (`psql` + `identity.create_onboarding`).
Não há build nem dependência nova, e cada `INSERT` passa pela RLS com
`app.tenant_id` definido — o caminho é idêntico ao da aplicação.

## Resolução do tenant alvo

`target_owner_email` é resolvido por `identity.resolve_login_candidates(email)`
(SECURITY DEFINER, `GRANT EXECUTE` para `amparius_app` — migration 0041), sem
consulta direta a `identity.app_user` e sem papel dono.

- 0 linhas → aborta: e-mail sem usuário correspondente;
- mais de 1 linha → aborta como ambíguo, listando os tenants;
- 1 linha → define `app.tenant_id` e usa o `user_id` da sessão.

O usuário alvo não é alterado: status, senha e tentativas ficam como estavam.

## IDs determinísticos por tenant

Todo id é `md5('demo-seed/v1:' || tenant_id || ':party|title|installment|payment|cash-session|cash-movement:...')::uuid`.
O prefixo com o tenant impede colisão de PK ao rodar em mais de um tenant e
permite que o cleanup alvo mire exatamente as linhas daquele tenant.

## O que é criado

| Perfil | Conteúdo |
| --- | --- |
| `full` no modo alvo | 8 parties (pessoas e empresas), 30 títulos, 11 parcelas, 11 pagamentos e 1 sessão de caixa **fechada** com 1 movimento |
| `full` nos tenants demo A | o mesmo, mais 1 sessão **aberta** com 2 movimentos |
| `iso` (demo B) | 1 empresa, 2 títulos (um sem contraparte) |

Casos cobertos: paginação de 10/página por cursor (`due_date, id`); status
`open`, `partially_paid`, `paid` e `cancelled`; vencimentos no passado, hoje e
no futuro; 2 títulos com `party_id` nulo ("Contraparte não resolvida"); 28
títulos demo com contraparte (29 no modo alvo, contando o pré-existente).

`party_name` é resolvido por `LEFT JOIN party.party` na consulta (a API já
expõe o campo na imagem `staging-01ce119`, commit `7aa0e3e`, PR #133 — que
ainda **não está em `main`**; em `main` o campo `party_name` só passa a existir
depois do merge).

Datas relativas usam o dia de **America/Sao_Paulo**, não o dia UTC do servidor
(entre 00:00 e 03:00 UTC o "hoje" UTC já é amanhã no Brasil). `created_at` de
títulos/parcelas e `created_at` de pagamentos acompanham `paid_at`, então
`paid_at >= created_at` em todos os pagamentos.

Não são criados: `party.party_company`, `party.address` e `party.contact`
(sem `INSERT` para `amparius_app`; exigiria migration nova), nem catálogo.

## Idempotência

- `identity.create_onboarding` com `onboarding_key` fixa para A/B: replay
  devolve as mesmas linhas.
- Demais linhas: id determinístico + `ON CONFLICT DO NOTHING`.
- Pagamento/movimento/sessão levam `idempotency_key` determinística; o replay
  não dispara o trigger de saldo (migration 0037).
- O próprio seed imprime, por tenant, quantas linhas inseriu: a 2ª execução
  mostra `parties=0 ... cash_movements=0` e contagens iguais.

## Aplicar localmente

Postgres do `docker-compose` no ar:

```powershell
# modo alvo (tenant existente); include_demo_tenants assume 0
Get-Content -Raw scripts\seed\demo-seed.sql |
  docker compose exec -T postgres psql -U amparius_app -d amparius -v ON_ERROR_STOP=1 `
    -v target_owner_email='<email>'

# modo alvo + tenants demo A/B (prova de isolamento local)
Get-Content -Raw scripts\seed\demo-seed.sql |
  docker compose exec -T postgres psql -U amparius_app -d amparius -v ON_ERROR_STOP=1 `
    -v target_owner_email='<email>' -v include_demo_tenants=1
```

## Aplicar em hml (CI/CD)

DSN e e-mail apenas por variável de ambiente; nunca commitados nem impressos:

```bash
psql "$AMPA_SEED_POSTGRES_DSN" -v ON_ERROR_STOP=1 \
  -v target_owner_email="$AMPA_SEED_TARGET_EMAIL" \
  -f scripts/seed/demo-seed.sql
```

(O preflight da seção acima roda antes; `include_demo_tenants` fica 0.)

Requisitos do papel da DSN: `amparius_app` (`NOSUPERUSER`, `NOBYPASSRLS`), com
`EXECUTE` em `identity.resolve_login_candidates` e `identity.create_onboarding`.
Não é preciso superusuário nem alteração de schema.

## Rollback

Modo alvo (remove só as linhas demo do tenant alvo; mantém tenant/usuário e o
resto dos dados, inclusive uma sessão de caixa aberta do usuário):

```powershell
Get-Content -Raw scripts\seed\demo-cleanup-target.sql |
  docker compose exec -T postgres psql -U amparius -d amparius -v ON_ERROR_STOP=1 `
    -v target_owner_email='<email>'
```

Tenants demo A/B (remove os dois tenants fictícios por inteiro):

```powershell
Get-Content -Raw scripts\seed\demo-cleanup.sql |
  docker compose exec -T postgres psql -U amparius -d amparius -v ON_ERROR_STOP=1
```

Ambos exigem o papel **dono** das tabelas (ex.: `amparius`): o financeiro é
append-only, então os triggers `BEFORE DELETE` são desabilitados dentro da
transação e reabilitados antes do `COMMIT`. Em hml, rodar em **janela com
backup verificável**: quando há linhas demo, o cleanup alvo toma lock exclusivo
nas 5 tabelas do financeiro (`title`, `installment`, `payment`, `cash_session`,
`cash_movement`) e também em `ledger_entry`, `audit.log` e
`privacy.consent_record`. Sem linha demo a apagar, nenhum trigger é tocado e não
há lock.

O cleanup alvo **aborta sem apagar nada** se houver documento fiscal
(`fiscal.fiscal_document.party_id`) ou contrato funerário
(`funeral.contract.customer_party_id`) apontando para as partes demo. O cleanup
A/B aborta se os tenants demo tiverem documento fiscal ou contrato.
