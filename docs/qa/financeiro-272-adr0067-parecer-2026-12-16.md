# Parecer da ADR 0067 — categorias gerenciais nos títulos (#272)

Data: 16/12/2026 · Revisor: Analista de Sistemas · Alvo: `docs/adr/0067-categorias-gerenciais-titulos.md` (3ba702e)
Método: leitura da ADR contra o desenho `bb01752`, migrations 0003/0047/0049/0052/0054/0070/0071/0073/0074 e o código de `internal/modules/finance` (somente leitura). Nenhum teste foi executado (nada implementado ainda).

## Veredito: APROVADO COM CORREÇÕES

A ADR está estruturalmente sólida (índices parciais, RLS só por tenant, FOR SHARE, regras de título pago/cancelado). Há porém 2 itens P1 e vários P2 que devem ser corrigidos na ADR **antes** do despacho do Go.

## Recomendação sobre o Engenheiro Go

**Não despachar ainda.** Despachar para a migration 0079 + backend somente depois de os P1 e P2 abaixo serem ajustados na ADR (correção pequena, só documental) e o Líder aceitar a ADR. P3 podem ir como critério de aceite da implementação.

## Achados

### P1
- **P1-1 — Hook de seed em onboarding pode regredir funções.** A ADR manda inserir `PERFORM finance.seed_categories(...)` em `identity.create_onboarding` e `create_onboarding_without_company`. `create_onboarding` foi redefinida em 0009, 0042, 0052 (várias vezes, até a linha ~407) e possivelmente 0053/0069/0070; reescrever com `CREATE OR REPLACE` a partir de corpo defasado apaga comportamento posterior (vínculo owner-empresa, seed RBAC). A ADR deve exigir: partir do corpo vigente (`pg_get_functiondef` do banco migrado), diff mínimo (uma linha), teste de regressão do onboarding (grupos RBAC + vínculo + categorias). Responsável: Engenheiro Go (texto da ADR e migration).
- **P1-2 — Status HTTP de categoria×empresa divergente é contraditório e 422 não existe no padrão do módulo.** ADR §6.3 diz 422; §8 diz 403 `ErrFinanceScopeDenied`. No handler real (`production_http.go`): `ErrFinanceScopeDenied` → 403 (linha ~418); `P0001` → **409 `FINANCE_CONFLICT`** genérico; `23503` → 404; `23514` → 400; não há 422 em lugar nenhum do mapeamento. Decidir e escrever uma única regra: (recomendado) validação em código antes do SQL → 403 `ErrFinanceScopeDenied` quando a empresa é fora do escopo do usuário; trigger como rede de segurança → P0001 → 409 `FINANCE_CONFLICT` (ou novo código `CATEGORY_COMPANY_MISMATCH` mapeado por marcador textual como em `cash_batch.go:406`). Remover 422. Responsável: Engenheiro Go + decisão do Líder se preferir 422 (exigiria novo ramo no mapeador).

### P2
- **P2-1 — `seed_categories` sem endurecimento.** Fazer como `identity.seed_rbac_groups` (0049/0070): `SECURITY DEFINER`, `SET search_path`, `REVOKE ALL ... FROM PUBLIC, amparius_app`, conceder só ao papel de onboarding/migrator. Sem isso o app pode semear em tenant alheio.
- **P2-2 — Domínios não declarados.** `direction_hint`, `status`, `origin` de `finance.category` precisam de linhas em `identity.domain_value` e de ramo `ELSIF` para a tabela em `finance.validate_domains` (padrão 0003), além do `reason_code` da reclassificação.
- **P2-3 — Idempotência de `POST /categories` sem armazenamento.** A ADR exige Idempotency-Key mas não diz onde persistir (tabela/coluna/índice, TTL, fingerprint). Definir (ex.: coluna `create_idempotency_key` única por tenant + fingerprint) ou declarar explicitamente que a unicidade (code/name) é a idempotência e o retorno de repetição é 200 com o mesmo recurso.
- **P2-4 — Código de erro para nome/code duplicado.** A ADR usa `409 VALIDATION_ERROR`; o módulo usa `VALIDATION_ERROR` para 400 e `FINANCE_CONFLICT` para 23505 → 409. Padronizar `409 FINANCE_CONFLICT` (23505) e documentar.
- **P2-5 — Nomes da seed sem acento** ("Servicos", etc.) enquanto a UI é pt-BR. Definir se a seed usa acentuação (UTF-8) e alinhar com o desenho (31 categorias) e com o teste de contagem.
- **P2-6 — Fonte única do seed e reserva de codes.** Confirmar na ADR que backfill, hook e testes usam a mesma função e que codes da seed ficam reservados (criação manual com code da seed → 409), para o backfill não colidir com categorias criadas à mão.

### P3
- **P3-1 — `CHECK (... OR true)` é no-op**; remover ou substituir pela regra real.
- **P3-2 — Limitação de idempotência de reclassificação por coluna única no título** (uma chave por título): manter como limitação documentada e cobrir em teste (segunda reclassificação com chave nova, repetição com chave antiga).
- **P3-3 — Histórico fora da fatia (§10.3):** aceitável, mas registrar follow-up com cartão e critério (listar reclassificações via auditoria).
- **P3-4 — Matriz 403/404:** acrescentar linha explícita para título legado sem `company_id` × categoria de empresa (hoje só no trigger).

## Checklist (a)–(h)
- (a) Índices parciais / `ON CONFLICT ... WHERE`: **OK** (PG16 correto; P2-6 pendente).
- (b) Seed de tenant novo: **com correções** (P1-1, P2-1, P2-5, P2-6).
- (c) RLS só tenant, trigger por empresa do título, grants por coluna: **OK**; P2-2 em domínios.
- (d) Matriz 403/404/SQLSTATE→HTTP: **com correção** (P1-2, P2-4, P3-4).
- (e) FOR SHARE, TITLE_CANCELLED 409, pago permitido, reason_code, fingerprint, auditoria: **OK**, coerente com a decisão do Líder e com `ReclassifyTitleCostCenter` (sem guarda de status hoje: a guarda de cancelado é nova e deve ter teste).
- (f) Contrato HTTP e histórico: **OK** com P2-3/P3-3.
- (g) HTTP real para categoria×empresa: **comprovado** que não há 422 (ver P1-2).
- (h) Completude para o Go e 21 critérios: **suficiente após as correções**; acrescentar critérios de teste para P1-1 (regressão de onboarding), P2-1 (privilégios da função) e P2-3.

## Não provado
- Nada foi executado (sem testes/builds; não há implementação).
- Definição vigente de `create_onboarding` no banco migrado não foi extraída (só leitura estática das migrations; a última definição identificada está em 0052 e deve ser confirmada contra 0053/0069/0070).
- Comportamento real do PG16 com os índices parciais e do FOR SHARE vs. UPDATE não foi exercitado.
