# Re-revisão da ADR 0067 — categorias gerenciais nos títulos (#272)

Data: 16/12/2026 · Revisor: Analista de Sistemas · Alvo: `docs/adr/0067-categorias-gerenciais-titulos.md` (revisão 2, `357f654`) · Parecer anterior: `5f2398c`.
Método: leitura integral da revisão 2 contra o desenho `e3fbf48`, migrations (`0003`, `0049`, `0052`, `0070`, `0071`) e código do módulo `finance` (somente leitura). Nenhum banco, teste ou build foi executado.

## Veredito final: APROVADO COM CORREÇÕES MENORES

Todos os P1 e a maioria dos P2/P3 foram fechados sem regressão de desenho. Restam 1 defeito novo que **quebraria a migration** (papel inexistente) e 3 inconsistências documentais/contratuais. São correções de 1–2 linhas, que o Engenheiro Go pode fazer **dentro da própria 0079/backend**, sem nova rodada de ADR.

## Recomendação explícita

**Pode ACEITAR a ADR 0067 e despachar o Engenheiro Go para a migration 0079 + backend**, condicionado a que o despacho inclua obrigatoriamente os itens N-1 a N-4 abaixo como requisitos de implementação (e a ADR receba um erratum de uma linha por item, no mesmo commit da 0079). Não é necessária nova re-revisão da ADR; a revisão do código/migration seguirá o fluxo normal.

## Fechamento item a item

| Item | Situação | Evidência |
| --- | --- | --- |
| P1-1 hook de onboarding | **Fechado** | §7.3: exige `pg_get_functiondef` do banco migrado, diff de uma linha após `seed_rbac_groups`, teste de regressão (RBAC + vínculo + 31 categorias) nas duas funções; reforçado em §7.4 |
| P1-2 HTTP categoria×empresa | **Fechado** (ver N-3) | 422 removido; §6.3/§8: validação em código → 403 `ErrFinanceScopeDenied`; trigger `P0001` → 409 `FINANCE_CONFLICT` sem novo ramo (confere com `production_http.go`) |
| P2-1 `seed_categories` | **Fechado com defeito novo (N-1)** | `SECURITY DEFINER`, `SET search_path`, `REVOKE` de PUBLIC/`amparius_app`; porém `GRANT EXECUTE ... TO amparius_migrator` |
| P2-2 domínios | **Fechado (N-4)** | INSERTs em `identity.domain_value` e ramo `ELSIF category`; falta o `CREATE TRIGGER` |
| P2-3 idempotência POST /categories | **Fechado com inconsistência (N-2)** | Unicidade como idempotência; 200 no replay; nome desativado 409 |
| P2-4 409 `FINANCE_CONFLICT` | **Fechado** | §6.3, §2.1; `VALIDATION_ERROR` só 400 |
| P2-5 seed acentuada | **Fechado** | nomes UTF-8 pt-BR; fonte = desenho §1 (31 linhas confirmadas no desenho) |
| P2-6 fonte única/reserva de codes | **Fechado com texto contraditório (N-5, P3)** | mesma função para backfill/hook/testes |
| P3-1 `CHECK ... OR true` | **Fechado** | removido (§1.1) |
| P3-2 chave única por título | **Fechado** | limitação documentada + teste (§1.2, §7.4) |
| P3-3 follow-up histórico | **Fechado** | critério do cartão futuro em §10.3 |
| P3-4 legado × categoria de empresa | **Fechado** | linha na matriz §8 (403) |
| Critérios de teste P1-1/P2-1/P2-3 | **Fechado** | §7.4; 21 critérios do desenho preservados por referência (§12) |

## Achados novos (todos corrigíveis na implementação)

- **N-1 (P1 de implementação) — papel `amparius_migrator` não existe.** Busca em `migrations/`, `docker-compose.yml` e `deploy/` só encontra `amparius_app`, `amparius_control(_app)` e `amparius_admin`; `seed_rbac_groups` (0049) só faz `REVOKE ... FROM PUBLIC, amparius_app` e **não** concede a nenhum papel. Um `GRANT EXECUTE ... TO amparius_migrator` falharia com "role does not exist" e abortaria a 0079. Correção: seguir o padrão real de `seed_rbac_groups` (apenas `REVOKE ... FROM PUBLIC, amparius_app`, sem GRANT; o owner da função e as funções `SECURITY DEFINER` de onboarding a chamam). O teste P2-1 (`42501` para `amparius_app`) continua válido. Responsável: Engenheiro Go. A própria ADR §13.4 já admitia não ter confirmado o nome.
- **N-2 (P2) — idempotência de `POST /categories` contraditória.** §2.1 diz que o `Idempotency-Key` é guardado "em memória/cache de curto prazo pela camada HTTP comum do módulo"; no código real a idempotência é persistida em banco/repositório (`production_http.go:73`, `IDEMPOTENCY_CONFLICT` na linha 425 e em `reversal_http.go:122`) e não achei cache em memória. §10.1 ainda promete "corpo diferente → 409 IDEMPOTENCY_CONFLICT", o que não existe sem armazenamento. Correção: ou remover a frase do cache e o 409 IDEMPOTENCY_CONFLICT do POST de categoria (aceitar só o cabeçalho como obrigatório e a unicidade como garantia), ou persistir. Recomendo a primeira (menor). Atenção adicional: "200 com o recurso existente" precisa respeitar o escopo/visibilidade do usuário (não devolver categoria de CNPJ fora do escopo; nesse caso 404/403 conforme §8) e comparar `direction_hint`; senão divergência → 409. Responsável: Engenheiro Go.
- **N-3 (P2) — SQLSTATE→HTTP da tabela §6.3 não confere com o mapeador real.** `P0002` **não** é mapeado em `writeFinanceProductionServiceError`/`writeFinanceServiceError`: cai no default → `503 FINANCE_UNAVAILABLE`, não 404 ("padrão já usado" é falso; `P0002` só é tratado no módulo `identity`). Idem `42501` → 503, não 500. Correção: tratar categoria inexistente em código (404 `FINANCE_REFERENCE_NOT_FOUND`) antes do trigger, deixando o `P0002` do trigger só como rede de segurança, ou mapear explicitamente `P0002` → 404 na implementação (alteração pequena e testável). Responsável: Engenheiro Go; adicionar teste.
- **N-4 (P2) — falta `CREATE TRIGGER category_validate_domains`** (`BEFORE INSERT OR UPDATE OF direction_hint, status, origin ON finance.category`) e o `ELSIF` deve entrar numa redefinição de `finance.validate_domains()` partindo do corpo **vigente** (só `0003` a define hoje; aplicar o mesmo cuidado do P1-1). Também: `reason_code` não é coluna de `finance.title`, então o ramo `ELSIF 'title'` com `NEW.reason_code` do §6.1 não funciona; validar `reason_code` em código com `assert_domain_value` (a própria ADR já admite essa alternativa) e não prometer trigger.
- **N-5 (P3) — texto contraditório em §7.1/P2-6:** diz `409 FINANCE_CONFLICT` para criação manual com `code` de seed, mas a mesma frase e §6.3 dizem que colisão de `code` gera retry com sufixo e nunca propaga 409. Valer a regra de §6.3 (sufixo numérico; 409 só por `name` duplicado de categoria desativada/diferente). Observação: o `ON CONFLICT (tenant_id, code)` do seed não absorve colisão por **nome** (`category_tenant_global_name_uq`); se existir categoria manual com o mesmo `name` mas outro `code`, uma reexecução do seed lançaria `23505`. Irrelevante no backfill inicial e em tenant novo (sem categorias), mas o teste de reexecução deve cobrir ou o `ON CONFLICT DO NOTHING` deve ficar sem alvo.

## Coerência com o desenho e o código

- Desenho `e3fbf48`: 31 categorias confirmadas (31 linhas de seed no desenho §1); RLS só tenant, trigger por empresa do título, imutabilidades, reclassificação, TITLE_CANCELLED, pago permitido: coerentes. Decisão de 16/12 (título cancelado cancela parcelas; não encerra débito automático) não conflita com esta ADR (só bloqueia reclassificar título cancelado).
- Código: 403 `ErrFinanceScopeDenied`, 409 `FINANCE_CONFLICT` para `P0001`/`23505`, 400 `VALIDATION_ERROR` para `23514` confirmados. P0002/42501 divergem (N-3).

## Não provado
- Nenhum SQL foi executado (nem em banco descartável): índices parciais, `ON CONFLICT ... WHERE`, trigger, `FOR SHARE` × `UPDATE`, grants por coluna, `SECURITY DEFINER`.
- Definição vigente de `identity.create_onboarding`/`create_onboarding_without_company` não extraída do banco (só leitura das migrations).
- Papel dono das funções de onboarding e papel que executa as migrations em hml/produção não confirmados.
- Ausência de cache de idempotência em memória foi inferida por busca no código, não por execução.
- Endpoint genérico de leitura de `audit.log` (P3-3) segue não verificado.

## Pedido ao Líder (NEEDS INPUT, não bloqueante)
Confirmar com o Engenheiro Go/CI-CD o nome do papel que executa as migrations (para N-1); se não houver resposta, a decisão padrão é o padrão `seed_rbac_groups` (REVOKE sem GRANT).
