# Parecer — Desenho da fila/detalhe de aprovação financeira (PR #202)

- **Objeto:** `docs/design/fin-approval-queue-screen.md`, branch
  `docs/design-finance-approval-queue-screen`, commit `0ce2777` (docs-only,
  sem implementação).
- **Base:** `origin/main` em `e140bb1`.
- **Método:** leitura do desenho, do ADR 0058 (§3 item 4, tabela de FKs, §7.1
  linha 576) e do ADR 0056 (modelo `identity.group_permission`), e leitura
  direta do código Go: `internal/modules/finance/approval_http.go`,
  `internal/modules/finance/approval_repository.go` (`DecideApproval`),
  `internal/platform/auth/auth.go`, `internal/platform/auth/effective_permission.go`,
  `internal/platform/auth/middleware.go`. Sem execução de testes (fatia é
  docs-only; não há código novo para rodar).

## Veredito: **APROVADO**, com uma lacuna de segurança multi-empresa a abrir como fatia de backend (Q1 — reprovaria a implementação se fosse feita sem essa correção).

O desenho em si está correto e consistente com o código e com o contrato
observado (sem contrato versionado — isso é uma lacuna real do projeto, não
deste desenho, já registrada em §7). Pode seguir para implementação da UI
**desde que** a fatia de backend do Q1 (abaixo) seja aberta e priorizada
junto, porque sem ela a mitigação de UI (§3.2) é só cosmética, como o
próprio Designer já registrou.

## Q1 — confirmado como lacuna real de segurança, não apenas achado teórico

Verifiquei o código, não apenas o relato do Designer:

1. `internal/platform/auth/effective_permission.go:115` — a permissão
   `finance:approve_payment` é resolvida como
   `ResolveEffectivePermission(tenantID, userID, principal.CompanyID, moduleCode, action)`.
   O ADR 0056 (linhas 55-97) confirma o modelo: `identity.group_permission`
   tem `company_id` opcional e a permissão efetiva do usuário é calculada
   **para a empresa do contexto da requisição** (`principal.CompanyID`, vindo
   do middleware em `middleware.go:127/224`). Ou seja: o próprio desenho de
   RBAC do Amparius é por empresa — um aprovador pode ter
   `finance:approve_payment` só na empresa X e não na Y.
2. `approval_repository.go:318-347` (`DecideApproval`) carrega o pedido só
   com `WHERE tenant_id=$1 AND id=$2` e checa exclusivamente
   `approval.RequestedBy == decidedBy` (autoaprovação). **Não há comparação
   entre `approval.CompanyID` e `principal.CompanyID`** em nenhum ponto do
   método, nem em `approval_http.go` (`decideApproval`, linha 156-180) antes
   de chamar o serviço.
3. Resultado prático: um usuário com `finance:approve_payment` concedido
   **apenas para a empresa A** (via `group_permission.company_id = A`) pode
   decidir um pedido cujo `company_id` é da empresa B, desde que esteja
   logado com a empresa A como ativa no momento da chamada — porque a
   checagem de permissão authoriza "tem `approve_payment` na empresa ativa",
   e `DecideApproval` nunca verifica se o **pedido** pertence a essa mesma
   empresa. Isso quebra a premissa do próprio RBAC por empresa (ADR 0056),
   não é um comportamento "por tenant" documentado — não encontrei nenhuma
   decisão do Ronaldo ou linha do ADR 0058 que diga "aprovação é por tenant,
   não por empresa" (diferente da listagem de títulos, que o ADR 0058 linha
   576 diz explicitamente "não filtra `company_id`, decisão mantida nesta
   fatia" — para aprovação não há essa frase equivalente).

**Classificação: lacuna de segurança multi-tenant/multi-empresa, severidade
alta.** Risco real é confinado ao mesmo tenant (RLS por tenant_id segue
correta — não há vazamento entre tenants), mas dentro do tenant um aprovador
de uma empresa decide pedidos de outra empresa onde não tem permissão
concedida, o que é exatamente o controle que o RBAC por empresa deveria
impedir. Isso não é "modelo intencionalmente por tenant" — é a permissão
dizendo uma coisa (por empresa) e o código fazendo outra (por tenant).

### Correção de backend proposta (fatia separada, antes ou junto da tela)

- Em `DecideApproval`, após carregar `approval`, comparar
  `approval.CompanyID` com a empresa do contexto (`db.CompanyFromContext(ctx)`
  ou equivalente já usado em `middleware.go:127`); se divergir, retornar um
  novo erro de domínio (ex. `ErrApprovalCompanyMismatch`) mapeado para
  `403 COMPANY_NOT_ALLOWED` (reusar o código já usado em outras rotas de
  identity, conforme memória do time) — nunca `404`, para não confundir com
  pedido inexistente.
- Teste de integração: usuário com `finance:approve_payment` só na empresa A
  tenta decidir pedido `company_id = B` do mesmo tenant → 403; o mesmo
  usuário decidindo um pedido `company_id = A` → sucesso.
- Critério de aceite verificável: "Aprovador sem `finance:approve_payment`
  concedido para a empresa do pedido recebe 403 ao decidir, mesmo tendo a
  permissão em outra empresa do mesmo tenant."
- Isso também fecha, de brinde, a premissa do critério de aceite #6 do
  próprio desenho ("filtro de empresa ativa... nunca mostra pedidos de
  `company_id` diferente") — hoje esse critério só vale para a **exibição**;
  com a correção, vale também para a **decisão**, eliminando a divergência
  entre o que a tela mostra e o que a API permite.

## Q2 — componente (painel lateral vs. modal vs. tela própria)

Decisão de UI, não de negócio/segurança. O desenho já assume um default
seguro (painel lateral) e marca como "a confirmar em paralelo" com o
Engenheiro Frontend — correto, não bloqueia. Sem objeção.

## Q4 — falta `GET /v1/finance/approvals/{id}`

Confirmei no código (`approval_http.go` só registra `POST .../decision` e
`GET /v1/finance/approvals` — não há rota de detalhe por id). O desenho já
documenta corretamente a lacuna (§7) e propõe o contorno (reaproveitar a
lista carregada). Minha avaliação: **aceitável para esta fatia**, com uma
ressalva — o contorno quebra o link direto por id quando a lista pendente
não contém mais o item (ex.: alguém abre um link antigo de um pedido já
decidido e que não está mais em `status=pending` nem seria buscado se o
filtro padrão do cliente for "Pendentes"). O desenho já prevê isso
implicitamente no estado 6.9, mas o texto do estado 6.9 fala de
"404 ao abrir detalhe" — como não há endpoint de detalhe, esse "404" é na
verdade "não achei na lista que busquei", o que é uma falsa negativa possível
(pedido existe, decidido, mas a tela buscou só a lista filtrada por
"Pendentes"). **Peço ajuste no desenho**: ao abrir por link direto, o cliente
deve buscar a lista **sem filtro de status** (`GET /v1/finance/approvals`
sem `status`, já suportado) antes de concluir "não encontrado" — caso
contrário o estado 6.9 vai disparar para pedidos que existem, mas já foram
decididos, confundindo o usuário. Isso é um ajuste de UI, implementável nesta
mesma fatia (não precisa do `GET .../{id}`), e não depende do Ronaldo.

## Critérios de aceite (§9) e demais pontos

Os 10 critérios são testáveis e cobrem a autoaprovação, duplo clique,
filtros, 403/429/offline e formatação pt-BR. Nenhum dos 10 cobre o Q1 (decisão
cross-empresa) porque a tela, por desenho, só pode testar a **exibição** —
reforça que Q1 precisa de teste de API/backend, não de teste de tela, como o
próprio desenho já reconhece em §10.

Sugiro acrescentar um 11º critério, condicionado à correção do Q1: "Após a
correção de backend, decidir um pedido de empresa fora da permissão do
aprovador retorna 403 e a tela mostra o toast de erro padrão (reuso do estado
6.6B), não um erro genérico."

## O que fica como pergunta para o Ronaldo

- **Confirmar o modelo pretendido**: aprovação deveria mesmo ser restrita à
  empresa onde o aprovador tem `finance:approve_payment` concedida (leitura
  mais provável, dado o ADR 0056), ou é intencional que um aprovador do
  tenant decida para qualquer empresa do grupo (nesse caso, a permissão
  deveria ser documentada como exceção explícita no ADR 0058, e a mitigação
  de UI do §3.2 deixaria de ser necessária)? Sem essa decisão registrada, a
  fatia de correção do Q1 fica sem critério de aceite definitivo.

## O que não foi verificado (fora do escopo desta revisão, docs-only)

- Comportamento sob concorrência real de duas decisões simultâneas (já
  listado em §10 do próprio desenho).
- Qualquer teste automatizado da correção proposta no Q1 — ainda não existe
  código; esta revisão é de desenho, não de implementação.
- Isolamento de tenant em `ListApprovals`/`DecideApproval` via RLS real
  (não reexecutei testes de banco nesta fatia; a leitura do código mostra
  `WHERE tenant_id=$1` consistente com o padrão já verificado em revisões
  anteriores do módulo finance).
