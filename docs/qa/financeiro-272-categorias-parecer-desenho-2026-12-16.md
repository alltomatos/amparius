# Parecer de desenho — #272 FIN-UI-13: categorias gerenciais nos títulos

Data: 16/12/2026 · Revisor: Analista de Sistemas · Documento revisado:
`docs/design/financeiro-272-categorias-gerenciais.md` @ `3fc887c` · Base:
`main`. Revisão de desenho; nenhum código, migração ou ADR foi alterado.

## Veredito

**APROVADO COM CORREÇÕES.** Taxonomia, UX e critérios de aceite estão bons e a
premissa de Ronaldo está respeitada (iniciais por segmento, tenant
cria/renomeia/desativa, plano contábil separado, `finance:read/write`). Mas o
modelo de RLS/escopo copia o padrão do centro de custo (ADR 0054) que **já foi
abandonado** no Financeiro pela #261, e há três lacunas de segurança/dados que
precisam de decisão antes do código (P1).

**Liberar ADR/backend?** **ADR: sim, pode liberar a redação agora** (o ADR é o
lugar certo para fechar os P1). **Engenheiro Go (migração/código): não ainda** —
só depois de (a) Designer corrigir os P1/P2 do documento e (b) o ADR novo ser
aceito. Próximo número livre: **ADR 0067** (último existente 0066; 0059 vago;
0061 é rascunho de outro tema) e **migration 0079** (última 0078).

## Evidências lidas (estado real do repositório)

- `migrations/0047`: `cost_center` com RLS `tenant AND company_id =
  app.company_id` (empresa única no contexto) e trigger
  `assert_cost_center_company` que compara com `app.company_id` do contexto,
  **não** com a empresa do título.
- `migrations/0074`: a #261-A2 **removeu** a RLS por `app.company_id` das
  tabelas de Caixa porque "impedia global e restrito A+B de enxergar o
  conjunto permitido"; o escopo passou ao código (`scope.go`:
  `requireTitleScope`, `requireFinanceVisibility`, título sem empresa →
  `requireFinanceVisibility(uuid.Nil)`). `0073`: `finance_scope` global/
  restricted + `user_finance_company`.
- `repository.go:ReclassifyTitleCostCenter`: exige `reason_code`
  (`^[a-z][a-z0-9_]{1,63}$`), `expected_version`, `Idempotency-Key`, grava
  `audit.AppendTx` (retenção 5 anos). **Não há guarda de status**: o código
  atual não bloqueia reclassificar título pago nem cancelado.
- `0003`: já existe `finance.account` + `ledger_entry` (plano contábil real,
  append-only). Não existe atributo de **segmento** do tenant em migrations nem
  em `internal/modules` (busca por segment/business_type/vertical: vazia).
- Grant de título (`0054`): UPDATE só em 4 colunas; `title.company_id` não tem
  UPDATE (empresa do título é imutável).

## Achados

### P1 — corrigir antes da ADR/código

**P1-1. RLS/escopo por empresa contradiz #261/ADR 0065 (Designer + ADR).**
Doc §3 diz que categoria de CNPJ só é visível "com `app.company_id` daquele
CNPJ no contexto", igual 0047. Esse modelo foi desfeito em 0074 porque quebra o
usuário restrito a A+B e o global. Além disso a política `tenant AND
company_id = ctx` esconderia as globais (`company_id IS NULL`) de todos.
Correção exigida: especificar RLS **só por tenant** + filtro de escopo no
código (união: globais + CNPJs do escopo resolvido do usuário, fail-closed para
restrito sem CNPJ). Trigger/validação deve comparar `category.company_id` com
`NEW.company_id` **do título** (global sempre aceito; título legado
`company_id NULL` → só global), nunca com `app.company_id` do contexto. Critério
7 do doc precisa cobrir usuário restrito a A+B.

**P1-2. Quem pode criar/renomear/desativar categoria global (Designer).**
Global afeta todos os CNPJs. O doc só diz "usuário global escolhe
explicitamente" na UI. Com `finance:write` e `finance_scope = restricted` o
servidor precisa **negar** criar/renomear/desativar/reativar categoria global
(403) — regra de servidor, não só de UI. Sem isso um usuário restrito a B
altera o rótulo e a disponibilidade vistos por C. Adicionar critério de
aceite e teste.

**P1-3. Semeadura "por segmento" não tem fonte de dado nem mecanismo
(Designer + ADR).** *Atualização 16/12: o Líder decidiu a opção (a) — os 4
blocos entram como globais, ativos e editáveis/desativáveis em todo tenant;
segmento deixa de ser necessário. Permanecem exigidos: backfill idempotente em
tenants existentes, semeadura em tenants novos, `code` de seed reservado e
prova com ≥2 tenants. Severidade cai para P2; Designer deve ajustar o texto de
§1/§6 ("por segmento" vira rótulo de agrupamento).* Não existe segmento do tenant no sistema; §1 lista 4
blocos e §1.4 diz "todas vêm pré-cadastradas", o que contradiz "por
segmento". Decidir: (a) semear os 4 blocos globais em todo tenant (simples;
tenant desativa o que não usa — recomendado) ou (b) criar atributo de
segmento (nova decisão/ADR de cadastro). Especificar também: como entram nos
tenants **existentes** (backfill idempotente na migration, `ON CONFLICT DO
NOTHING`, executado como owner por causa da RLS) e nos **novos** (hook de
onboarding ou semeadura preguiçosa idempotente), e que `code` de seed é
reservado (tenant não pode criar o mesmo `code`). Isso muda dado de todos os
tenants: exige prova em banco descartável com ≥2 tenants.

### P2 — corrigir no documento/ADR antes de despachar o Go

**P2-1. "Mesmo padrão do centro de custo" é impreciso (Designer).** O código do
centro **não** bloqueia título pago nem cancelado; NEEDS INPUT 1 parte da
premissa de que o centro "trata título baixado". Corrigir o texto: bloqueio de
cancelado é regra **nova** desta fatia (consistente com a decisão de
16/12: título cancelado cancela parcelas). Definir o código de erro
(sugestão `409 TITLE_CANCELLED`), e que título pago aceita (decisão (a) do
Líder) sem tocar saldo/caixa.

**P2-2. `reason_code` indefinido (Designer).** §2.6/§4.5 deixam "se o Go
decidir". Decidir agora: obrigatório com lista controlada (como estorno/centro
de custo) ou ausente; a UI do diálogo e os critérios dependem disso.

**P2-3. Edição de título inexistente (Designer).** §4.4 fala em "criar/editar
título" e "trocar a empresa do título", mas `title.company_id` é imutável e só
há criação + reclassificação. Categoria entra no `POST /titles` e depois só por
`PATCH .../category`. Remover o parágrafo de troca de empresa. O fingerprint
de idempotência do `POST /titles` deve incluir `category_id` (mesma chave com
categoria diferente = conflito).

**P2-4. Grants, mutações e auditoria de `finance.category` não especificados
(ADR).** Só os grants de `title` estão no doc. Exigir: `SELECT/INSERT` +
`UPDATE (name, status, version, updated_at)`; **sem DELETE**; FK sem cascade;
`code`/`company_id`/`origin` imutáveis. Criar/renomear/desativar também devem
gerar `audit.log` (rename é retroativo e sem snapshot — muda o rótulo de todos
os títulos antigos e de relatórios; a trilha é a única memória). `POST
/categories` com `Idempotency-Key`; `PATCH` com `expected_version`.

**P2-5. Concorrência desativar × classificar (ADR).** Trigger que só checa
`status='active'` sem trava permite classificar título numa categoria desativada
na mesma janela. Exigir `SELECT … FOR SHARE` da linha da categoria dentro da
transação do título (ou equivalente) e teste concorrente. Registrar também que
a chave de idempotência de reclassificação fica em **uma coluna por título**
(padrão 0054): reaplicar uma chave antiga após nova reclassificação não é
detectável por idempotência e cai em `409` de versão; e que reclassificar
centro de custo também incrementa `version` (409 espúrio entre as duas ações).
Aceitável, mas deve estar documentado na ADR.

**P2-6. Geração e unicidade de `code`/nome (Designer).** O formulário só pede
Nome; não diz quem gera `code` (servidor, slug do nome + sufixo?), nem trata
nomes duplicados no mesmo escopo ("Aluguel" duas vezes). Definir slug gerado
pelo servidor e unicidade de nome case-insensitive por escopo (global e CNPJ
entre si, para não confundir o combobox).

**P2-7. Offline/relay (Designer + ADR).** O doc diz que o relay usaria "cache
local de categorias, se houver" — vago. Título criado offline com
`category_id` desativada depois falha na sincronização (`CATEGORY_INACTIVE`) e
cairia na reconciliação (ADR 0028) sem regra. Decisão recomendada: nesta fatia
título offline nasce **sem categoria** e a UI avisa; categoria é só online.
(Hipótese: não verifiquei se o cliente web cria título offline hoje.)

**P2-8. Títulos gerados automaticamente (Designer).** Títulos de
plano/contrato/cobrança recorrente (ADR 0058) nascem sem categoria. Declarar
isso explicitamente (relatório por categoria terá "Sem categoria") e se
`plan_contract` ganhará categoria padrão numa fatia futura.

**P2-9. Critérios de aceite (Designer).** (i) Critério 7 aceita "404 ou 403":
fixar um único código, alinhado ao handler do centro de custo (verificar no Go).
(ii) Critério 11 (prova negativa) sem método: contar linhas de
`finance.account`/`ledger_entry` antes/depois. (iii) Acrescentar: restrito não
cria/edita global (P1-2); usuário A+B vê globais+A+B; título legado sem
`company_id` só enxerga globais; reclassificar título pago ok e cancelado
bloqueado (já cobertos 10, falta pago); semeadura idempotente em 2º tenant;
reclassificação concorrente (duas versões) e desativar×classificar; replay de
`POST /categories`. (iv) Critério 12 exige HML com ≥2 CNPJ **e** tenant externo
**e** usuários global, restrito A+B e só-leitura.

### P3 — melhorias, não bloqueiam

- **P3-1 Taxonomia:** `taxa_manutencao_perpetua` tem nome sem "perpétua" (code
  e nome divergem); nenhuma categoria usa `both`; faltam AR para
  juros/multas/encargos e para entrega cobrada (`entrega_frete` só AP); o
  tenant edita, então é ajuste de copy. Não vi inconsistência AP/AR crítica.
- **P3-2 Nome "plano de contas":** `finance.account`/`ledger_entry` (0003) já
  são o plano contábil. A aba deve chamar a parte ativa de "Categorias" e o
  placeholder de "Plano contábil", sem tratar categoria como "plano de contas"
  (risco de confusão de produto/doc). Separação do placeholder (sem controle
  clicável, chave i18n própria) está adequada.
- **P3-3 Ajuda/i18n:** só há menção no critério 12. Incluir item de ajuda
  contextual (ADR 0057), versão do guia, gate de ajuda local (HELP_OK) e chaves
  es-419 com fallback explícito no plano de entrega.
- **P3-4 Uso do dado:** o objetivo (relatório/margem por categoria) pede filtro
  e coluna de categoria na lista de títulos e (futuro) em CSV; registrar como
  follow-up para não perder o valor da fatia.
- **P3-5 Mapeamento de erro:** trigger com `RAISE EXCEPTION` genérico vira
  500/422 ambíguo; usar SQLSTATE dedicado e mapear para `VALIDATION_ERROR`/
  `CATEGORY_INACTIVE` como no centro de custo.

## Avaliação por eixo

| Eixo | Situação |
| --- | --- |
| RLS | **Insuficiente** (P1-1): copiar 0047 quebra global/A+B e esconde globais |
| Grants | Título correto (4 colunas); categoria **ausente** (P2-4) |
| Triggers | Comparar com empresa do título, não contexto (P1-1); trava de concorrência (P2-5) |
| Auditoria | Reclassificação ok; mutações de categoria sem trilha (P2-4) |
| Idempotência | Reclassificação ok (limitação conhecida P2-5); `POST category` e `POST title` faltam (P2-3/4) |
| Segurança | Global por usuário restrito (P1-2) |
| Impacto em legados | Sem migração de título, correto; legado sem empresa só globais, correto; seed em tenants existentes não especificado (P1-3) |
| Plano contábil | Separação clara no desenho; cuidado com o nome (P3-2) |
| UX/erros/offline/i18n | Boa base; offline vago (P2-7), ajuda incompleta (P3-3) |
| Testabilidade | Boa, com lacunas listadas em P2-9 |

## Demandas acionáveis

1. **Designer (agora):** corrigir P1-2, P1-3 (decisão a/b), P2-1, P2-2, P2-3,
   P2-6, P2-7, P2-8, P2-9 no documento; P3 a critério. Aceite: documento sem
   referência a `app.company_id` como RLS de categoria, com tabela de quem
   pode o quê (global × restrito × só-leitura) e critérios de aceite
   atualizados.
2. **ADR 0067 (Analista/Go, pode iniciar já):** fechar P1-1, P1-3, P2-4, P2-5:
   RLS só tenant + escopo em código, trigger por empresa do título, seed
   idempotente, grants sem DELETE, auditoria de mutações, trava FOR SHARE.
3. **Engenheiro Go (depois):** migration 0079 + código + testes de integração
   em banco real (≥2 tenants, ≥3 empresas, global/restrito A+B/só-leitura),
   com saída colada. Só após ADR aceita.
4. **Testador (depois do Go):** reproduzir critérios em HML sem marcação demo.

## Não provado

Não executei testes nem banco: revisão estática de doc, migrations e código. Não
verifiquei o handler HTTP do centro de custo para o código exato de erro
(404/422) nem se o cliente web cria título offline. CI do GitHub não foi
usada como critério.
