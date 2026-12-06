# Desenho — Fila e decisão de aprovação financeira (web)

- **Status:** desenho (sem implementação)
- **Data:** 06/12/2026
- **Autor:** Designer de Produto ERP (Amparius)
- **Escopo:** client web, tela de fila de aprovações pendentes e tela/painel de
  decisão (aprovar/rejeitar) para `kind=payment_release` (baixa de AP acima do
  teto). O desenho cobre a estrutura geral da fila (pendências de qualquer
  `kind`), mas o fluxo de decisão detalhado nesta fatia é o de
  `payment_release`; `cash_close`/`cash_batch` aparecem na lista mas a ação de
  decidir é a mesma tela/endpoint — sem tela nova por kind.
- **Não escopo:** regra de negócio nova, cálculo de teto, criação de pedido de
  aprovação pela UI (hoje só o backend cria, ao recusar a baixa com 409), tela
  de detalhe/baixa de título (já desenhada em
  [fin-title-detail-settlement-screen.md](fin-title-detail-settlement-screen.md)).
- **Fontes:** [AGENTS.md](../../AGENTS.md), [docs/AI-AGENT-GOVERNANCE.md](../AI-AGENT-GOVERNANCE.md),
  [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md) §3/§6/§8,
  código em `internal/modules/finance/approval_http.go` e
  `internal/modules/finance/approval_repository.go` (lidos nesta fatia — **não
  existe contrato versionado em `docs/contracts/` para estes endpoints**, ver
  §7 e dúvida Q1), `internal/platform/auth/auth.go` (nomes de permissão),
  `internal/platform/http/ratelimit.go` (confirma que há limitação de taxa
  genérica na API, usada para o estado 429 do §6).

## 1. Fluxo ponta a ponta

1. **Solicitante** tenta baixar uma parcela a pagar acima do teto vigente
   (tela de detalhe de título, ação "Baixar parcela"). O servidor responde
   `409 APPROVAL_REQUIRED` e cria (ou repete, por idempotência) um
   `finance.approval` com `kind=payment_release`, `subject_type=installment`,
   `amount_cents` igual ao valor pedido. **Nenhum pagamento é gravado.** O
   corpo do erro inclui `approval_id` (ver desenho da tela de título,
   [fin-title-detail-settlement-screen.md §6](fin-title-detail-settlement-screen.md),
   que já leva o usuário a um link "Ver pedido de aprovação" para esta tela).
2. **Fila:** qualquer usuário com `finance:read` vê a fila
   (`GET /v1/finance/approvals`). Quem tem a permissão de decisão do `kind`
   (`finance:approve_payment` para `payment_release`) vê as ações Aprovar/
   Rejeitar habilitadas nas linhas que pode decidir.
3. **Aprovador** abre o detalhe de um pedido pendente, decide
   (`POST /v1/finance/approvals/{id}/decision` com `decision=approved` ou
   `rejected` e `note` opcional).
   - **Aprovado:** o pedido fica com `status=approved`. Nada é repetido
     automaticamente — a repetição da baixa é uma ação manual de quem tem
     `finance:write` (ver passo 4). Isto é intencional no contrato atual: o
     aprovador decide, mas não executa o pagamento.
   - **Rejeitado:** o pedido fica `status=rejected`, encerrado; para tentar
     de novo, o solicitante precisa de um novo pedido (nova tentativa de
     baixa, nova `Idempotency-Key`).
4. **Repetir a baixa:** o solicitante (ou qualquer usuário com
   `finance:write` para aquele título) volta à tela de detalhe do título e
   clica "Baixar parcela" novamente, agora informando o mesmo valor; o client
   web anexa o `approval_id` aprovado à chamada
   `POST /v1/finance/payments` (campo já previsto no contrato de pagamentos,
   consumido por `SettlePayableInstallment`). Sucesso grava o pagamento e
   consome o `approval_id` (não pode ser reusado — `409 APPROVAL_ALREADY_USED`
   se tentar de novo com outro valor/parcela).
   - **Esta etapa é fora do escopo desta tela** — pertence ao desenho já
     existente de detalhe/baixa de título. Aqui só se garante que a tela de
     aprovação, ao marcar "Aprovado", oriente com um texto e um link de volta
     para a parcela, nunca tentando repetir o pagamento sozinha (evita
     inventar um fluxo de baixa duplicado).

Segregação de funções confirmada no código: quem solicitou não pode decidir
(`403 SELF_APPROVAL_NOT_ALLOWED`, checado em `DecideApproval` e reforçado por
gatilho de banco) — a tela nunca mostra Aprovar/Rejeitar para o próprio
solicitante, mesmo que ele tenha a permissão de aprovar (ver §4).

## 2. Permissões

| Ação | Permissão | Efeito na UI quando ausente |
| --- | --- | --- |
| Ver a fila e o detalhe de um pedido | `finance:read` | Sem a permissão, rota inacessível pela navegação; acesso direto mostra "403 sem permissão" (§6.6, igual ao padrão já adotado na tela de título). |
| Decidir `payment_release` | `finance:approve_payment` | Sem a permissão: pedido aparece na fila (somente leitura), botões Aprovar/Rejeitar ficam ocultos (não desabilitados — ver nota abaixo) com uma linha de texto "Você não pode decidir este pedido". |
| Decidir `cash_close` | `finance:approve_cash` | Mesma UI do item acima, trocando o texto para o tipo. |
| Decidir `cash_batch` | `finance:approve_cash_batch` | Mesma UI do item acima. |

**Por que oculto e não desabilitado aqui (diferente da tela de título):** a
permissão de decisão depende do `kind` do pedido, não é uma regra única de
tela — mostrar um botão desabilitado por pedido linha a linha, cada um com um
motivo potencialmente diferente (sem permissão vs. autoaprovação vs. já
decidido), piora a leitura da fila. A tela usa texto de status em vez de
botão fantasma quando a causa é ausência de permissão; mantém o botão
visível-mas-desabilitado com tooltip apenas para a causa "autoaprovação" e
"já decidido" (§4), porque nesses casos o usuário tem a permissão e precisa
entender por que não pode agir *neste* pedido especificamente.

Regra de leitura: a permissão de decisão é **resolvida pelo servidor a partir
do `kind`** (`decisionPermission` em `approval_http.go`) — a tela não decide
isso localmente; ela consulta o próprio `finance:approve_*` do usuário logado
(já disponível no token/sessão) para decidir o que mostrar, e trata qualquer
divergência (ex.: token desatualizado) como um 403 vindo do servidor no
clique (§6.6), nunca assume permissão só pela aparência da UI.

## 3. Fila de pendências (`GET /v1/finance/approvals`)

### 3.1 Filtros

- **Status** (`status` na query): `Pendentes` (default, `status=pending`),
  `Aprovadas` (`status=approved`), `Rejeitadas` (`status=rejected`), `Todas`
  (sem `status`). A API não documenta um valor "todas" — o client web omite o
  parâmetro `status` para obter esse efeito (confirmado em `ListApprovals`:
  string vazia não filtra).
- **Tipo** (`kind`): Baixa de AP, Fechamento de caixa, Lote de caixa — **filtro
  só no cliente**; a API não aceita filtro por `kind` (não há parâmetro na
  rota). Nesta fatia a tela pode default para mostrar só `payment_release`
  (filtro de cliente pré-aplicado) com a opção de trocar para "Todos os
  tipos", já que o fluxo detalhado aqui é o de pagamento.
- **Empresa ativa do usuário** — **ver Q1 (§8): a API não filtra por empresa**;
  o desenho aplica filtro no cliente como medida provisória (ver §3.2).

Sem paginação por cursor nesta fatia de API (`ListApprovals` devolve a lista
inteira do tenant, ordenada por `requested_at DESC`); a tela usa paginação
**só no cliente** (ex.: 20 por página) enquanto a lista for pequena. Listas
grandes são um risco de performance não resolvido por este desenho — ver §8
Q3.

### 3.2 Filtro de empresa no cliente (mitigação, não solução)

O endpoint devolve pedidos de **todas as empresas do tenant**, sem filtro de
`company_id` no servidor (confirmado em `approval_repository.go`,
`ListApprovals`: a query só tem `WHERE a.tenant_id = $1`). Para não expor ao
aprovador pedidos de empresas fora da sua atuação, a tela filtra a lista no
cliente por `company_id == empresa ativa do usuário` **por padrão**, com uma
opção explícita "Ver de todas as empresas" (texto deixando claro que é uma
visão ampliada, não o padrão). Isso é um filtro de **exibição**, não de
segurança: ver Q1 — a decisão (`POST .../decision`) não é bloqueada pelo
servidor quando o pedido é de outra empresa que não a ativa do usuário, então
o filtro de cliente não impede uma decisão indevida se o usuário trocar a
URL/`approval_id` manualmente. Isto está listado como achado de segurança em
Q1, não decidido aqui.

### 3.3 Colunas da fila

| Coluna | Campo/origem | Observação |
| --- | --- | --- |
| Tipo | `kind` | Badge: "Baixa a pagar" (`payment_release`), "Fechamento de caixa" (`cash_close`), "Lote de caixa" (`cash_batch`). |
| Valor | `amount_cents` → R$ | Em `cash_close`/`cash_batch` mostrar também `difference_amount_cents` com sinal (ex.: "Diferença: -R$ 12,50") quando não nulo. |
| Empresa | `company_id` | Mostrar nome da empresa (resolvido por lookup já existente no client, mesmo usado no cabeçalho); se não resolver, mostrar o UUID truncado em cinza — nunca esconder a empresa. |
| Solicitado por / em | `requested_by`, `requested_at` | `requested_by` é um UUID de usuário — mostrar nome se o client já tiver um cache de usuários (reuso do mesmo padrão de outras telas); senão, UUID truncado. Data em fuso America/Sao_Paulo. |
| Status | calculado (`pending`/`approved`/`rejected`) | Badge com cor + texto, nunca só cor (WCAG 2.2 AA). |
| Ação | — | "Ver detalhe" sempre; "Aprovar"/"Rejeitar" inline só quando pendente e o usuário pode decidir (ver §2, §4). |

## 4. Detalhe do pedido e decisão

Painel lateral ou tela própria (mesma decisão de componente que a tela de
título — ver Q2, §8) com:

- Tipo, valor, empresa, parcela/sessão/lote referenciado (`subject_id`,
  navegável: linka para a tela de detalhe do título quando
  `subject_type=installment`), solicitante, data do pedido.
- Para `cash_close`/`cash_batch`: `expected_amount_cents`,
  `counted_amount_cents`, `difference_amount_cents` lado a lado (com sinal).
- Campo "Motivo" (`note`), opcional, texto livre, visível só no formulário de
  decisão — **nunca pré-populado e nunca mostrado para o solicitante
  original** no histórico/payload de evento (confirmado no código: a nota
  nunca entra no outbox nem no audit log, mantendo-se interna à decisão).
- Botões "Aprovar" e "Rejeitar", cada um pedindo confirmação explícita (a
  rejeição não é reversível — pedido rejeitado não pode ser reaberto, só
  recriado pela baixa de novo) antes de enviar.
- Regras de habilitação dos botões:
  - **Ocultos** se o usuário não tem a permissão de decisão do `kind` (§2).
  - **Desabilitados com tooltip "Você solicitou este pedido e não pode
    decidi-lo"** quando `requested_by == usuário logado` (mesmo com a
    permissão) — a tela sabe o `requested_by` do próprio pedido e compara
    localmente, mas trata qualquer `403 SELF_APPROVAL_NOT_ALLOWED` do
    servidor como a fonte de verdade (§6.6B), nunca confiando só na checagem
    de cliente.
  - **Ocultos, substituídos por um badge de status** quando o pedido já foi
    decidido (`status != pending`) — mostrar quem decidiu, quando, e a nota
    se o próprio decisor a estiver vendo (a tela não esconde a nota do
    decisor para ele mesmo, só do solicitante).

## 5. Estados

| # | Estado | Gatilho | Comportamento |
| --- | --- | --- | --- |
| 6.1 | Carregando | Fila ou detalhe buscando dados | Skeleton de linhas/campos; nenhuma ação disponível. |
| 6.2 | Vazio — fila | `items: []` com filtro "Pendentes" | "Nenhum pedido pendente." sem ilustração de erro; texto neutro, não celebra nem alarma. |
| 6.3 | Vazio — filtro sem resultado | `items: []` com outro filtro aplicado | "Nenhum pedido encontrado com os filtros atuais." + ação "Limpar filtros". |
| 6.4 | Erro de rede/servidor | Falha de `GET`/`POST` sem resposta JSON de erro reconhecida | Mensagem genérica "Não foi possível carregar os pedidos de aprovação. Tente novamente." + botão "Tentar de novo"; preserva filtros aplicados. |
| 6.5 | 429 (limite de requisições) | Resposta 429 (há limitador de taxa genérico na API, `ratelimit.go`) | Mensagem "Muitas tentativas. Aguarde um momento e tente de novo."; se o cabeçalho `Retry-After` vier na resposta, desabilitar o botão de novo pedido/decisão até esse tempo passar (mesmo padrão já adotado na tela de título, PR #201). |
| 6.6 | 403 sem permissão | Acesso à rota sem `finance:read` | Página inteira substituída por "Você não tem permissão para ver aprovações financeiras." sem vazar dados parciais. |
| 6.6B | 403 na decisão | `SELF_APPROVAL_NOT_ALLOWED` ao tentar decidir (ex.: permissão mudou, ou a checagem de cliente falhou por dado desatualizado) | Toast de erro "Você não pode decidir um pedido que você mesmo solicitou."; recarrega o detalhe para refletir o estado real. |
| 6.7 | 409 — já decidido | `APPROVAL_ALREADY_DECIDED` (ex.: outro aprovador decidiu entre a tela abrir e o clique) | Toast "Este pedido já foi decidido por outra pessoa." + recarrega o detalhe mostrando a decisão real; não deixa o formulário reenviar. |
| 6.8 | Duplo clique / idempotência | Clique duplo em Aprovar/Rejeitar | Botão desabilitado imediatamente ao primeiro clique (estado de carregamento), igual ao padrão da tela de título — a API de decisão não tem `Idempotency-Key` própria (não é necessária: a segunda chamada do mesmo usuário vira `409 APPROVAL_ALREADY_DECIDED`, tratado no estado 6.7, que é seguro mas gera um toast de erro evitável; o botão desabilitado no cliente evita isso na prática). |
| 6.9 | Pedido inexistente/outro tenant | `404` ao abrir detalhe por link direto | "Pedido de aprovação não encontrado." com botão "Voltar para a fila". |
| 6.10 | Offline | Sem conectividade | A fila e a decisão **não funcionam offline** — ação de rede obrigatória, sem fila local de decisões (decisão financeira não deve ser enfileirada sem confirmação do servidor, dado o risco de duplicidade/ordem). A tela mostra o aviso padrão de offline do client web e bloqueia os botões de decisão; a leitura da última lista carregada em cache pode continuar visível, mas marcada como "Pode estar desatualizada". |

## 6. Acessibilidade

- Badges de status/tipo com texto, não só cor (WCAG 2.2 AA, 1.4.1).
- Confirmação de Aprovar/Rejeitar é um diálogo modal com foco preso e
  `Escape` fecha sem decidir.
- Toda ação de decisão tem feedback textual (toast) além de qualquer mudança
  visual, para leitores de tela.
- Navegação por teclado completa na tabela da fila e no painel de detalhe
  (tab order lógico: filtros → linhas → ação da linha focada).

## 7. Contrato de API — existente vs. faltante

**Nenhum contrato para estes endpoints está versionado em
`docs/contracts/`** (só existem `finance-titles-payments-v1.md`,
`finance-cash-sessions-v2.md` e `outbox-event-v1.md`). O que segue foi lido
diretamente do código (`approval_http.go`, `approval_repository.go`) e não
deve ser tratado como contrato formal — é uma leitura de implementação atual,
sujeita a mudar sem aviso de versão.

| Endpoint | Existe? | Observação |
| --- | --- | --- |
| `GET /v1/finance/approvals?status=` | Sim | Sem filtro por `company_id` nem por `kind` no servidor (§3.1, §3.2). Sem paginação por cursor. |
| `POST /v1/finance/approvals/{id}/decision` | Sim | Permissão resolvida dinamicamente pelo `kind` do pedido. |
| `GET /v1/finance/approvals/{id}` (detalhe isolado) | **Não existe** | A tela de detalhe precisa reaproveitar a lista já carregada (buscar o item pelo id na resposta de `GET /v1/finance/approvals`) ou chamar a lista filtrando no cliente — **não há como buscar um pedido isolado por id sem listar tudo**. Isso é uma limitação real para o link direto (estado 6.9: um 404 "de verdade" não é distinguível de "não está na primeira página", se algum dia houver paginação server-side). |
| `POST /v1/finance/approvals` (criação manual pela UI) | Existe no código, mas fora do escopo desta tela | Hoje só o backend cria pedidos (ao recusar a baixa); nenhuma tela desta fatia expõe criação manual. |

## 8. Dúvidas de negócio e lacunas técnicas (não decididas aqui)

### Q1 — Aprovador decide pedido de empresa que não é a sua ativa (achado de segurança/produto)

O servidor não impede, em `DecideApproval`, que um usuário com
`finance:approve_payment` no tenant decida um pedido cuja `company_id` é
diferente da empresa ativa do usuário — a checagem de segregação cobre só
"não pode ser quem pediu" (`SELF_APPROVAL_NOT_ALLOWED`), não "deve ser da
mesma empresa". O filtro de empresa nesta tela (§3.2) é só de exibição.
**Isto precisa de uma decisão do Ronaldo:** o modelo de permissão é
intencionalmente por tenant (um aprovador aprova para qualquer empresa do
grupo) ou é uma lacuna a fechar no backend (checagem de empresa em
`DecideApproval`, antes de liberar esta tela)? Não decido isso aqui — a tela
foi desenhada para não piorar o problema (filtro visível por padrão), mas não
o resolve.

### Q2 — Componente de UI (modal vs. painel vs. tela própria)

Mesma dúvida já registrada na tela de título
(`fin-title-detail-settlement-screen.md`, antigo Q1): qual o padrão shadcn do
projeto para este tipo de ação. **Confirmar em paralelo** com o Engenheiro
Frontend Web Amparius; default seguro já aplicado no desenho (painel
lateral), não bloqueia o início da implementação.

### Q3 — Paginação server-side da fila

`ListApprovals` devolve a lista inteira do tenant sem cursor. Enquanto o
volume for baixo (fila de aprovação tende a ser pequena por natureza), a
paginação só no cliente (§3.1) é um default seguro. **Lacuna de fatia
futura**, não bloqueia: se o volume crescer, precisa de paginação
server-side (mudança de contrato, fora do escopo deste desenho).

### Q4 — Falta de `GET /v1/finance/approvals/{id}`

Lacuna técnica (§7); não é uma decisão de negócio, é uma lacuna de contrato.
**Confirmar em paralelo** com o Analista de Sistemas Amparius se vale a pena
abrir já ou se o reaproveitamento da lista (§7) é aceitável para esta fatia.

## 9. Critérios de aceite testáveis

1. Com `finance:read` e sem `finance:approve_payment`, a fila é visível e os
   botões Aprovar/Rejeitar não aparecem em nenhuma linha de `payment_release`.
2. Um pedido com `requested_by` igual ao usuário logado nunca mostra os
   botões de decisão habilitados, mesmo com a permissão — aparece o tooltip
   de autoaprovação.
3. Decidir um pedido já decidido por outra sessão simultânea mostra o toast
   de "já decidido" (6.7) e recarrega o estado real, sem erro não tratado.
4. Clique duplo em "Aprovar" dispara **uma única** requisição de decisão
   (botão desabilitado após o primeiro clique).
5. Filtro "Pendentes" (default) nunca mostra pedidos com `status != pending`.
6. Filtro de empresa ativa, quando ligado por padrão, nunca mostra pedidos de
   `company_id` diferente da empresa ativa do usuário.
7. 403 ao abrir a rota sem `finance:read` substitui a página inteira — nenhum
   dado de pedido aparece antes do bloqueio.
8. 429 com `Retry-After` desabilita a ação de decisão pelo tempo informado.
9. Offline: botões de decisão ficam bloqueados; nenhuma decisão é enfileirada
   para enviar depois.
10. Valores em R$ seguem pt-BR (vírgula decimal, ponto de milhar) em todas as
    colunas monetárias, incluindo `difference_amount_cents` com sinal.

## 10. O que não é provável só pela UI

- Que `DecideApproval` de fato rejeita servidor-side a autoaprovação mesmo se
  a checagem de cliente falhar (depende do teste de integração do backend,
  não de inspeção visual da tela).
- Que o filtro de empresa no cliente (§3.2) é suficiente como controle de
  segurança — não é (Q1); só testes de API/pentest confirmam o alcance real
  do problema.
- Isolamento entre tenants na listagem (RLS) — requer teste de backend com
  dois tenants, não é observável só pela tela.
- Comportamento sob concorrência real (dois aprovadores decidindo o mesmo
  pedido ao mesmo tempo) além do que o toast de erro cobre — precisa de teste
  de carga/concorrência no backend.
