# Re-revisão de desenho — #272 categorias gerenciais

Data: 16/12/2026 · Revisor: Analista de Sistemas · Documento:
`docs/design/financeiro-272-categorias-gerenciais.md` @ `bb01752` (corrige
`3fc887c`). Parecer anterior: `financeiro-272-categorias-parecer-desenho-2026-12-16.md`
(`f3b5528`, `fc8fb20`). Revisão estática; nenhum código, migração ou desenho
alterado.

## Veredito final

**APROVADO COM CORREÇÕES MENORES.** Todos os P1/P2 do parecer anterior foram
fechados no desenho. A re-revisão achou **1 defeito novo de modelo (P1)**
introduzido na correção, mais 3 inconsistências de documento (P2/P3). Nenhum
exige redesenho de produto.

**Recomendação explícita:**
- **Pode despachar já a redação da ADR 0067**, desde que ela fixe o P1-N1
  abaixo (a ADR é o lugar do SQL).
- **Engenheiro Go (migration 0079/backend): só depois da ADR 0067 aceita** e
  de o Designer aplicar as correções de texto P2-N1/P2-N2/P3-N1 (rápidas,
  não bloqueiam a escrita da ADR).

## (a) P1/P2 anteriores — situação

| Item | Situação | Onde |
| --- | --- | --- |
| P1-1 RLS só tenant + escopo em código; trigger por empresa do título | Fechado | §2.2, §2.3 |
| P1-2 restrito não muta global (403) | Fechado, com matriz | §2.5, §3, critério 3 |
| P1-3 semeadura global | Fechado em decisão; **ver P1-N1 (idempotência não funciona como escrita)** | §2.8 |
| P2-1 cancelado 409 / pago permitido / texto sobre centro de custo | Fechado | §2.4, §2.9 |
| P2-2 reason_code obrigatório controlado | Fechado | §2.9 |
| P2-3 company_id imutável, fingerprint com category_id | Fechado | §2.10, critério 16 |
| P2-4/5 grants, auditoria, FOR SHARE | Remetidos à ADR 0067, com lista explícita | §7 |
| P2-6 code do servidor, nome único | Fechado no texto; **mesma falha de NULL do P1-N1** | §2.6 |
| P2-7 offline sem categoria | Fechado | §4.2, §4.4 |
| P2-8 títulos automáticos sem categoria | Fechado | §4.4, critério 20 |
| P2-9 critérios | Quase fechado; ver P2-N2 | §5 |
| P3 | Incorporados; ver P3-N1 | — |

## Achados novos

### P1-N1 — Unicidade e `ON CONFLICT` não funcionam com `company_id NULL` (Designer corrige o texto; ADR fixa o SQL)
§2.1 propõe `UNIQUE (tenant_id, company_id, code)` e §2.8 usa
`INSERT … ON CONFLICT (tenant_id, company_id, code) DO NOTHING`. No PostgreSQL,
`NULL` é distinto de `NULL` em UNIQUE: para as globais (`company_id IS NULL`)
**a constraint nunca conflita**. Consequências: o seed rodado duas vezes
**duplica** as 31 linhas; o critério 18 (idempotência) falharia; o índice
`(tenant_id, company_id, lower(name))` de §2.6 também não impede nome global
duplicado. A frase de §2.1 ("o code é gerado único por escopo no servidor, não
por constraint") reconhece a lacuna mas a deixa sem garantia no banco.
Correção exigida: dois índices únicos parciais — `(tenant_id, code) WHERE
company_id IS NULL` e `(tenant_id, company_id, code) WHERE company_id IS NOT
NULL` (idem para `lower(name)`) — e o `ON CONFLICT` do seed usando o predicado
do índice parcial (ou `NULLS NOT DISTINCT` se a versão do PostgreSQL em uso
permitir; não verifiquei a versão). A ADR 0067 deve trazer o SQL e o teste que
roda o seed duas vezes.

### P2-N1 — Contagem "27 categorias" está errada (Designer)
A §1 tem **31** linhas de `code` (14 compartilhadas + 7 + 5 + 4 funerária/
cemitério/floricultura + 1 nova `juros_multas_recebidos`); o texto, §2.8 e os
critérios 18 citam 27. Teste que afirme 27 reprova. Corrigir para 31 (ou
referenciar "todas as da §1") em §1, §2.8, §4.2 e critério 18.

### P2-N2 — Critérios ainda ambíguos/incompletos (Designer)
- §2.5 diz "403 **ou** 404" para mutação/reclassificação fora do escopo (C),
  e nenhum critério a cobre. Fixar um código (alinhar a
  `requireTitleScope`/`requireFinanceVisibility`) e criar critério para
  restrito A+B tentando mutar categoria de C e reclassificar título de C.
- A trava `FOR SHARE` (§2.9) só cita a reclassificação; o **`POST /titles` com
  `category_id`** também precisa dela (mesma corrida com desativar). Estender
  §2.9/§7 e o critério 14.
- Critério 1 está com redação truncada ("`category_id` com `company_id = null`").
- Critério 21 exige o Testador com global, restrito A+B e só-leitura em ≥2
  CNPJs: confirmar que existem esses usuários e o CNPJ extra em HML antes de
  despachar o Testador (hipótese; não verifiquei HML).

### P2-N3 — Semeadura em tenant novo (ADR 0067)
§2.8 deixa a escolha "hook de onboarding ou semeadura preguiçosa na primeira
leitura". A preguiçosa faz um `GET` (permissão `finance:read`) escrever e
exigiria INSERT e concorrência na rota de leitura. Recomendação à ADR: hook
de onboarding/criação de tenant (`identity.tenant`) na mesma transação, com a
lista de seed em **uma única fonte** (migration e hook não podem divergir),
mais teste de que tenant criado após a migration recebe as 31.

### P3-N1 — Contradição sobre "Uso" editável (Designer)
§2.1 diz `direction_hint` editável; §4.3 bloqueia Uso na edição e §7 lista
`UPDATE` só em `name, status, version, updated_at`. Decidir: não editável nesta
fatia (coerente com grants) e corrigir §2.1.

### P3-N2 — Histórico de categoria sem contrato (Go/ADR)
§4.5 deixa o endpoint de leitura do `audit.log` indefinido; aceitável, mas a ADR
deve dizer se a seção entra nesta fatia ou fica placeholder, para o Frontend
não esperar contrato inexistente.

## (b) RLS/escopo e matriz — coerência
Coerente com 0073/0074/`scope.go`: RLS só tenant, união
`NULL OR company_id ∈ escopo`, fail-closed para restrito sem CNPJ, trigger
pela empresa do título, título legado só global, `company_id` imutável. A
matriz §2.5/§3 é testável, salvo o "403 ou 404" (P2-N2). Observação ao Go:
mutar categoria global exige ler `finance_scope` do usuário, não só a
permissão.

## (c) Critérios em HML
21 critérios executáveis em ≥2 CNPJs, tenant externo e três papéis, com as
correções P1-N1/P2-N1/P2-N2. Prova negativa por contagem (19) e concorrência
(14) são reproduzíveis.

## (d) Pronto para redigir a ADR 0067?
Sim. Contém modelo, escopo, trigger, erros, seed, reclassificação, contrato e
lista do que a ADR deve fechar (§7). A ADR deve acrescentar: índices parciais
(P1-N1), mecanismo de seed em tenant novo (P2-N3), `FOR SHARE` também no
`POST /titles`, e confirmar o código de erro cross-company contra o handler do
centro de custo (hipótese ainda não verificada).

## (e) Bloqueios para o Engenheiro Go
Somente: ADR 0067 aceita (com P1-N1 resolvido) e texto do desenho corrigido
(P2-N1, P2-N2, P3-N1). Sem CI do GitHub como critério.

## Responsáveis
1. **Designer (agora, texto):** P2-N1, P2-N2, P3-N1; corrigir a frase de §2.1/§2.6
   sobre unicidade com NULL (P1-N1).
2. **ADR 0067 (Analista/Engenheiro Go, pode iniciar):** P1-N1, P2-N3, P3-N2 e
   itens de §7.
3. **Engenheiro Go (depois da ADR aceita):** migration 0079 e backend.

## Não provado
Revisão estática de documento; não rodei banco (comportamento de UNIQUE com
NULL é regra conhecida do PostgreSQL, não testada aqui), não verifiquei versão
do PostgreSQL, handler real do erro cross-company nem usuários/CNPJs de HML.
