# Auditoria documental — planejamento RBAC, financeiro e telas vs. código real (05/12/2026)

Revisão só de leitura (sem editar código, sem deploy, sem segredos), a pedido
de Ronaldo davi via Líder Amparius. Cobertura parcial por volume de material
(ver "Cobertura e limitação" ao final) — cada achado abaixo está marcado como
**verificado** (li o arquivo/linha e confirmei) ou **suposto** (inferência,
sem confirmação direta).

## Achado 0 — CORRIGIDO (05/12/2026, pós-fetch): a referência "main em 0df434b" do pedido original estava certa

**Correção:** o achado original abaixo (texto riscado por transparência) usava
só o `main` *local* deste checkout, que estava atrasado. Depois de
`git fetch origin main`, `git rev-parse origin/main` = **`0df434b87f711c10
b454729aa14066b9867241a7`** — exatamente o commit que o pedido original
citava. Ou seja, `0df434b` **é** a ponta real de `origin/main`; o erro era
meu (local desatualizado), não do pedido.
**Evidência:** `git fetch origin main` + `git rev-parse origin/main` =
`0df434b87f711c10b454729aa14066b9867241a7`.
**Fatia sugerida:** nenhuma — era erro de leitura local, corrigido. Recomendo
só que pareceres futuros façam `git fetch origin` antes de citar "main" para
não repetir o engano.
**Dono:** Analista de Sistemas Amparius (eu mesmo, correção própria).

<details><summary>Texto original do achado 0 (incorreto — mantido só para rastro)</summary>

O pedido do Líder cita "main em `0df434b`". **Isso é o commit de ponta da
branch `fix/finance-identity-test-tenant-insert`** (worktree
`D:\dev\amparius-finance-fix`, já com parecer APROVADO em
`docs/qa/finance-identity-test-tenant-insert-parecer.md`), **não** o `main`
real. `git log --oneline -1 main` neste checkout (`D:\dev\amparius`) mostra
`0f863b8 Merge RBAC-02 user and group lifecycle`; `git branch --contains
0df434b` só lista a própria branch de fix, que ainda não foi mesclada.
`git worktree list` mostra **~80 worktrees** ativos (`D:\dev\amparius-*` e
pastas temp), muitos em HEAD destacado — sinal de que o inventário de
branches/worktrees do repositório está maior do que o necessário para
rastrear com segurança qual fatia está onde.
**Evidência (desatualizada):** `git log --oneline -1 main` (local) =
`0f863b8`; `git branch -a --contains 0df434b` = só
`fix/finance-identity-test-tenant-insert`.

</details>

## Achado 1 — gap-matrix de mockups está obsoleto frente a 3 fatias já fechadas (verificado, severidade média)

`docs/design/mvp-mockup-gap-matrix.md:4-6` registra levantamento de
**26/11/2026 sobre a base `0d22237`** — anterior a:
(a) RBAC-02B / #146 (backfill `user_company` + PUT groups, APROVADO em
`docs/qa/rbac01c-user-company-link-parecer.md`);
(b) FIN-03F (teto de pagamento/aprovação, APROVADO em
`docs/qa/fin-03f-parecer.md`);
(c) ADR 0057 (ajuda contextual) e a crate `help/` + `client/src/ui/help.rs`.
A tabela de Administração SaaS ainda descreve o estado pré-#146, sem refletir
o fechamento do backfill/PUT nem a ajuda contextual.
**Reverificado em `origin/main` (05/12, pós-fetch):** `git show origin/main:
docs/design/mvp-mockup-gap-matrix.md` mostra o mesmo cabeçalho "26/11/2026...
main 0d22237" — achado se mantém de pé, não era efeito do main local
desatualizado.
**Fatia sugerida:** atualizar o gap-matrix pós-#146/FIN-03F/ajuda-contextual.
**Dono:** Documentação e Userguide.

## Achado 2 — trabalho de telas (ajuda contextual) substancial e não commitado, sem parecer de QA (verificado, severidade média)

`git status --porcelain` mostra: `client/src/ui/app.rs` e
`client/src/ui/mod.rs` modificados; `client/src/ui/help.rs` (665 linhas),
`client/src/ui/screens.rs`, `client/tests/`, `help/` (crate nova) e
`relay/src/help.rs` (375 linhas) **untracked**. Implementam o padrão
`help_id` descrito em `docs/contracts/help-v1.md:55-113` (validação de
regex, 404/400 tipados) — mas ~2150 linhas de código sem commit e sem
parecer próprio no `docs/qa/`. Risco: se a máquina/worktree for perdido,
o trabalho da ajuda contextual (ADR 0057) desaparece sem rastro.
**Reverificado em `origin/main` (05/12, pós-fetch):** `git ls-tree -r
origin/main` confirma que `help/`, `client/src/ui/help.rs` (665 linhas) e
`relay/src/help.rs` (375 linhas) não estão em `origin/main` — achado se
mantém de pé, independente do main local.
**Fatia sugerida:** commit da fatia de ajuda contextual + parecer de QA
dedicado (contrato `help-v1` × implementação Rust/Go).
**Dono:** Engenheiro Rust (autoria) + QA de Contrato e E2E Amparius (parecer).

## Achado 3 — CORRIGIDO (05/12/2026): a colisão de numeração já está mesclada em origin/main, não é mais pendência

**Correção:** o achado original (abaixo, riscado) presumia que a renumeração
0065/0066 só existia no worktree não mesclado. Após `git fetch origin main`:
`git ls-tree origin/main migrations/` **já lista**
`migrations/0065_identity_user_group_company_link.sql` e
`migrations/0066_identity_user_company_backfill.sql`; e
`migrations/0057_finance_title_company_bank_opening_balance.sql` /
`migrations/0058_finance_plan_contract_cycle.sql` em `origin/main` são os
arquivos de **finance** (FIN-03), não os antigos de identity. Não há colisão
em `origin/main` — a renumeração já foi mesclada. O erro era de novo o
`main` local atrasado deste checkout, não um problema real do código.
**Evidência:** `git ls-tree origin/main migrations/` lista 0057/0058
(finance) e 0065/0066 (identity) coexistindo sem choque de número.
**Fatia sugerida:** nenhuma — fechado. Só reforça a recomendação do Achado 0:
confirmar com `origin/main`, não com o checkout local, antes de novos
pareceres.
**Dono:** Analista de Sistemas Amparius (correção própria).

<details><summary>Texto original do achado 3 (incorreto — mantido só para rastro)</summary>

Os pareceres anteriores desta sessão (RBAC-02B, re-revisão da reworked
be8c8c9) registraram a colisão 0057/0058 (identity) × FIN-03F (0064) como
"aviso ao CI/CD, não bloqueio". No worktree `D:\dev\amparius-finance-fix`
(commit `0df434b`), a renumeração já está feita — mas este checkout
(`main` local em `0f863b8`) ainda não refletia isso, levando à conclusão
errada de que a lacuna era só de merge/sequenciamento ainda pendente.

</details>

## Achado 4 — CORRIGIDO (05/12/2026): o reaproveitamento do número 57 também já está resolvido em origin/main

**Correção:** como o Achado 3 mostra, em `origin/main` a migration 0057 é
definitivamente de **finance** (`0057_finance_title_company_bank_opening_
balance.sql`), não mais de identity — a identity que antes usava 0057/0058
foi renumerada para 0065/0066 e mesclada. Não há mais ambiguidade real entre
ADR 0057 (ajuda contextual, documento) e migration 0057 (finance, SQL): são
domínios diferentes e a numeração de migration já estabilizou. O achado
original (abaixo) ainda é válido como observação de processo (reuso de
números entre ADR e migration pode confundir no futuro), mas não é mais um
risco concreto nesta base.
**Evidência:** `git ls-tree origin/main migrations/0057_finance_title_
company_bank_opening_balance.sql` existe; não há `migrations/0057_identity_*`
em `origin/main`.
**Fatia sugerida:** mantida como sugestão de processo, severidade baixa:
confirmar com o Líder se deveria haver reserva sequencial única para ADRs,
separada da de migrations — não bloqueia nada hoje.
**Dono:** Arquiteto de Plataforma.

<details><summary>Texto original do achado 4 (base desatualizada — mantido só para rastro)</summary>

Nesta ref de `main` (local, desatualizada), `docs/adr/0057-ajuda-contextual.md`
é a ADR de ajuda contextual (1191 linhas). Em pareceres anteriores desta
sessão, "migration 0057" se referia a uma função de identity
(`identity.assign_user_group`), ainda não confirmada como renumerada em
`origin/main` no momento da escrita original.

</details>

## Cobertura e limitação desta auditoria

**Lido e cruzado integralmente:** `docs/design/mvp-mockup-gap-matrix.md`
(cabeçalho e seção Loja), `docs/contracts/help-v1.md`, estrutura de
`help/`/`client/src/ui/help.rs`/`relay/src/help.rs`, `git log`/`git branch`/
`git worktree list`, `migrations/` (listagem), pareceres já existentes em
`docs/qa/` referenciados acima.

**Não lido linha a linha nesta rodada** (por volume — ADR 0056 tem 271
linhas, ADR 0058 tem 1109, DER.md tem 1103, frontend-spec.md 469,
ux-navegacao-modulos-client-web.md 265 — e o Caddyfile real de hml está em
worktrees de deploy não auditados aqui): ADR 0056 (RBAC), ADR 0058
(financeiro) e ADR 0024 linha a linha contra as rotas Go reais;
`docs/contracts/identity-rbac-admin-v1.md` contra os handlers HTTP;
`docs/data/DER.md` contra o schema das migrations; `docs/prd/PRD.md` e
`docs/roadmap/ROADMAP.md` contra issues abertas; `docs/design/frontend-
spec.md`, `ajuda-contextual-ux.md` linha a linha; se há `GET
/v1/finance/payment-thresholds` (leitura do teto) implementado e exposto no
Caddyfile de hml — citado em pareceres anteriores como pendência, não
reconfirmado aqui.

**Recomendação:** se o Líder/Ronaldo quiser cobertura completa desses itens,
uma segunda rodada dedicada a cada ADR (uma por vez, sequencial, como já é o
padrão do time) é mais confiável do que uma passada única sobre ~5500 linhas
de documentação.

## Correção (05/12/2026, mesmo dia, pedido do Líder)

Os achados 0 e 3 originais estavam errados por eu ter lido só o `main`
*local* deste checkout (`D:\dev\amparius`), que estava atrasado frente ao
remoto. Depois de `git fetch origin main`: `origin/main` = `0df434b` (o
pedido original estava certo) e já contém as migrations `0065`/`0066`
mescladas (sem colisão com `0057`/`0058` de finance). O achado 4 foi
atualizado na mesma linha (a numeração já estabilizou, não há mais
ambiguidade real). Os achados 1 e 2 foram reconferidos direto contra
`origin/main` e se mantêm — não eram efeito do main local desatualizado.
O worktree sprawl (~80 worktrees locais) citado no achado 0 original
continua um fato observado (`git worktree list`), só não é mais a causa da
divergência de referência — fica registrado como observação de higiene,
severidade baixa, sem fatia própria aberta aqui.

**Pendente para a próxima rodada (não feito agora, por pedido do Líder — fica
para rodadas sequenciais seguintes):** ADR 0056 (RBAC) e ADR 0058
(financeiro) linha a linha contra rotas Go reais e `docs/data/DER.md`. ADR
0024, PRD, ROADMAP e frontend-spec ficam para rodadas posteriores ainda.
