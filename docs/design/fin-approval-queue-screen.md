# Desenho — Fila e decisão de aprovação financeira (web)

- **Status:** implementado na branch `feat/approvals-ui` (web `16a471d` +
  teste de foco `c2f0e98`, backend `cf363ee`); publicação em hml pendente
- **Data:** 06/12/2026 · **Revisão:** 11/12/2026 (ver §11)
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
  contrato [finance-approvals-v1.md](../contracts/finance-approvals-v1.md)
  (v1, implementado em 06/12/2026 e atualizado em `5378574`), código em
  `internal/modules/finance/approval_http.go`,
  `internal/modules/finance/approval_repository.go` e
  `internal/modules/finance/scope.go`, `internal/platform/auth/auth.go` (nomes
  de permissão), `internal/platform/http/ratelimit.go` (confirma que há
  limitação de taxa genérica na API, usada para o estado 429 do §6).

## 1. Fluxo ponta a ponta

1. **Solicitante** tenta baixar uma parcela a pagar acima do teto vigente
   (tela de detalhe de título, ação "Baixar parcela"). O servidor responde
   `409 APPROVAL_REQUIRED` e cria (ou repete, por idempotência) um
   `finance.approval` com `kind=payment_release`, `subject_type=installment`,
   `amount_cents` igual ao valor pedido. **Nenhum pagamento é gravado.** O
   corpo do erro inclui `approval_id` — emitido pelo código
   (`production_http.go`), embora o campo ainda não esteja documentado no
   contrato de pagamentos (Q6). Ver o desenho da tela de título,
   [fin-title-detail-settlement-screen.md §6](fin-title-detail-settlement-screen.md),
   que já leva o usuário a um link "Ver pedido de aprovação" para esta tela.
2. **Fila:** qualquer usuário com `finance:read` vê a fila
   (`GET /v1/finance/approvals`). Quem tem a permissão de decisão do `kind`
   (`finance:approve_payment` para `payment_release`) vê as ações Aprovar/
   Rejeitar habilitadas nas linhas que pode decidir.
3. **Aprovador** abre o detalhe de um pedido pendente, decide
   (`POST /v1/finance/approvals/{id}/decision` com `decision=approved` ou
   `rejected` e `note` opcional).
   - **Aprovado:** o pedido fica com `status=approved`. Nada é repetido
     automaticamente — a repetição da baixa é uma ação manual de quem tem
     `finance:write` (ver passo 4). Isto é intencional no desenho: a decisão
     grava só a decisão (`finance.approval_decision`), e a baixa é outra rota —
     o aprovador decide, mas não executa o pagamento.
   - **Rejeitado:** o pedido fica `status=rejected`, encerrado; para tentar
     de novo, o solicitante precisa de um novo pedido (nova tentativa de
     baixa, nova `Idempotency-Key`).
4. **Repetir a baixa:** o solicitante (ou qualquer usuário com
   `finance:write` para aquele título) volta à tela de detalhe do título e
   clica "Baixar parcela" novamente, agora informando o mesmo valor; o client
   web anexa o `approval_id` aprovado à chamada
   `POST /v1/finance/payments` — campo aceito pelo código e consumido por
   `SettlePayableInstallment`, mas **ainda não documentado** em
   `finance-titles-payments-v1.md` (Q6). Sucesso grava o pagamento e
   consome o `approval_id` (não pode ser reusado — `409 APPROVAL_ALREADY_USED`
   se tentar de novo com outro valor/parcela).
   - **Esta etapa é fora do escopo desta tela** — pertence ao desenho já
     existente de detalhe/baixa de título. Aqui só se garante que a tela de
     aprovação, ao marcar "Aprovado", oriente com um texto e um link de volta
     para a parcela, nunca tentando repetir o pagamento sozinha (evita
     inventar um fluxo de baixa duplicado).

Segregação de funções confirmada no código: quem solicitou não pode decidir
(`403 SELF_APPROVAL_NOT_ALLOWED`, checado em `DecideApproval` e reforçado por
gatilho de banco) — a tela mostra Aprovar/Rejeitar **desabilitados**, com o
motivo em texto, para o próprio solicitante, mesmo que ele tenha a permissão de
aprovar (ver §4).

## 2. Permissões

| Ação | Permissão | Efeito na UI quando ausente |
| --- | --- | --- |
| Ver a fila e o detalhe de um pedido | `finance:read` | Sem a permissão, rota inacessível pela navegação; acesso direto mostra "403 sem permissão" (§6.6, igual ao padrão já adotado na tela de título). |
| Decidir `payment_release` | `finance:approve_payment` | Sem a permissão: pedido aparece na fila (somente leitura), botões Aprovar/Rejeitar **desabilitados de verdade** (atributo `disabled` nativo), com o motivo visível em texto "Você não pode decidir este pedido." |
| Decidir `cash_close` | `finance:approve_cash` | Mesma UI do item acima, trocando a permissão exigida; o texto de motivo é o mesmo. |
| Decidir `cash_batch` | `finance:approve_cash_batch` | Mesma UI do item acima. |

**Por que desabilitado e não oculto:** a permissão de decisão depende do `kind`
do pedido, não é uma regra única de tela, e um botão desabilitado com o motivo
em texto informa *por que* aquela linha não pode ser decidida — ocultar deixava
o usuário sem saber se a ação não existia ou se ele não podia usá-la. A decisão
de produto aprovada (11/12/2026) é: os dois botões aparecem sempre que o pedido
está `pending`, desabilitados quando há qualquer impedimento, e o motivo
correspondente aparece ao lado deles. Precedência do motivo (a primeira causa
que bater vence): falta da permissão do `kind` → autoaprovação → empresa fora
do escopo. O efeito aceito é que um usuário somente leitura vê, por linha, os
dois botões desabilitados com a mesma frase; isso é ruído conhecido e não
bloqueia a fatia.

O `title` do botão repete o motivo, mas não é a fonte da informação: o
componente de botão desabilitado não abre tooltip (pointer-events), por isso o
motivo fica sempre em texto visível na própria célula/bloco.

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
- **Empresa ativa do usuário** — a API filtra pelo **escopo financeiro
  efetivo** do usuário (`financeScopeFilter` em `scope.go`, aplicado em
  `ListApprovals`), não pela
  empresa ativa: escopo global vê todas; escopo restrito vê só as empresas da
  lista. O client mantém o recorte por empresa ativa como padrão de exibição
  (ver §3.2).

Sem paginação por cursor nesta fatia de API (`ListApprovals` devolve, de uma
vez, os pedidos visíveis ao escopo financeiro do usuário, ordenados por
`requested_at DESC`); a tela usa paginação
**só no cliente** (ex.: 20 por página) enquanto a lista for pequena. Listas
grandes são um risco de performance não resolvido por este desenho — ver §8
Q3.

### 3.2 Filtro de empresa no cliente (exibição) e escopo no servidor (segurança)

O endpoint devolve os pedidos das empresas cobertas pelo **escopo financeiro
efetivo** do usuário (`financeScopeFilter` em
`internal/modules/finance/scope.go`, aplicado em `ListApprovals`:
escopo global → sem recorte; escopo restrito → `company_id = ANY(empresas)`),
não a lista inteira do tenant. Para manter a leitura focada, a tela ainda
filtra no cliente por `company_id == empresa ativa do usuário` **por padrão**,
com a opção explícita "Ver de todas as empresas" (texto deixando claro que é
uma visão ampliada, não o padrão). Isso é um filtro de **exibição**: quem
decide de verdade é o servidor, que revalida o escopo e a empresa ativa no
`POST .../decision` (Q1, §8).

### 3.3 Colunas da fila

| Coluna | Campo/origem | Observação |
| --- | --- | --- |
| Tipo | `kind` | Badge: "Baixa a pagar" (`payment_release`), "Fechamento de caixa" (`cash_close`), "Lote de caixa" (`cash_batch`). |
| Valor | `amount_cents` → R$ | Em `cash_close`/`cash_batch` mostrar também `difference_amount_cents` com sinal (ex.: "Diferença: -R$ 12,50") quando não nulo. |
| Empresa | `company_id` | Mostrar nome da empresa (resolvido por lookup já existente no client, mesmo usado no cabeçalho); se não resolver, mostrar o UUID truncado em cinza — nunca esconder a empresa. |
| Solicitado por / em | `requested_by_name` (fallback `requested_by`), `requested_at` | O servidor envia `requested_by_name` quando o nome resolve no tenant; quando não resolve, o campo é omitido e a tela mostra o UUID truncado (8 caracteres, ou `—` sem id). O **nome é só rótulo**: nenhuma regra de decisão olha nome. Data em fuso America/Sao_Paulo. |
| Status | calculado (`pending`/`approved`/`rejected`) | Badge com cor + texto, nunca só cor (WCAG 2.2 AA). |
| Ação | — | "Ver detalhe" sempre; "Aprovar"/"Rejeitar" inline sempre que pendente (habilitados ou desabilitados com motivo — ver §2, §4). |

## 4. Detalhe do pedido e decisão

Painel lateral ou tela própria (mesma decisão de componente que a tela de
título — ver Q2, §8) com:

- Tipo, valor, empresa, parcela/sessão/lote referenciado (`subject_id`,
  navegável: linka para a tela de detalhe do título quando
  `subject_type=installment`), solicitante (`requested_by_name` com fallback
  para o id abreviado), data do pedido. Depois de decidido, também decisor
  (`decided_by_name` com o mesmo fallback) e data da decisão.
- Para `cash_close`/`cash_batch`: `expected_amount_cents`,
  `counted_amount_cents`, `difference_amount_cents` lado a lado (com sinal).
- Campo "Motivo" (`note`), opcional, texto livre, enviado no corpo da decisão
  e visível só no formulário — nunca pré-populado. O código grava a nota em
  `finance.approval_decision.note` e garante que ela não entra no outbox nem no
  `audit.log`; **a API não serializa a nota em nenhuma resposta** (a fila, o
  detalhe e a resposta da decisão não a devolvem), então nada de "decisor vê a
  nota depois": não existe essa exibição nesta fatia (pendência Q5).
- Botões "Aprovar" e "Rejeitar", cada um pedindo confirmação explícita (a
  rejeição não é reversível — pedido rejeitado não pode ser reaberto, só
  recriado pela baixa de novo) antes de enviar.
- Regras de habilitação dos botões (lista e detalhe, comportamento idêntico):
  - **Sempre renderizados enquanto `status=pending`**, em ambas as visões.
  - **Desabilitados de verdade** (`disabled` nativo no `<button>`, não
    `aria-disabled`) quando houver qualquer impedimento, com o motivo em texto
    visível ao lado dos botões, na ordem: falta da permissão de decisão do
    `kind` (§2) → `requested_by == usuário logado` → `company_id != empresa
    ativa do usuário`.
  - **Botão desabilitado não recebe foco e não dispara decisão.** O clique é
    barrado em três camadas: `disabled` nativo, guard `if (!disabled)` no
    `onClick` e revalidação em `submit()` (permissão, empresa, id do
    solicitante, escopo e `status`).
  - **Autoaprovação é checada por id**, nunca por nome: `requested_by ==
    user.id`. O `requested_by_name` é apenas rótulo; o servidor reforça com
    `403 SELF_APPROVAL_NOT_ALLOWED` (e gatilho de banco), tratado no §6.6B.
  - **Empresa é checada por id**: `company_id != user.companyId` desabilita os
    botões com "Você só pode decidir pedidos da empresa ativa."; o servidor
    revalida e responde `403 COMPANY_NOT_ALLOWED` (§6.6C) mesmo que a checagem
    de cliente seja burlada.
  - **Ausentes (não renderizados)** quando o pedido já foi decidido
    (`status != pending`), substituídos pelo badge de status — não há ação
    possível, então não há botão a desabilitar. Mostrar quem decidiu e quando
    (`decided_by_name`/`decided_at`); a nota da decisão **não é exibida** por
    nenhuma visão nesta fatia (Q5).
- **Foco ao fechar a confirmação:** o diálogo devolve o foco ao botão de
  origem quando ele continua habilitado (ex.: cancelar); quando o botão de
  origem está desabilitado (ex.: decisão concluída e refetch em voo deixa a
  fila bloqueada), o foco vai para o `h2` da seção (alvo válido,
  `tabIndex=-1`), nunca para o `body`.

## 5. Estados

| # | Estado | Gatilho | Comportamento |
| --- | --- | --- | --- |
| 6.1 | Carregando | Fila ou detalhe buscando dados | Skeleton de linhas/campos; nenhuma ação disponível. |
| 6.2 | Vazio — fila | `items: []` com filtro "Pendentes" | "Nenhum pedido pendente." sem ilustração de erro; texto neutro, não celebra nem alarma. |
| 6.3 | Vazio — filtro sem resultado | `items: []` com outro filtro aplicado | "Nenhum pedido encontrado com os filtros atuais." + ação "Limpar filtros". |
| 6.4 | Erro de rede/servidor | Falha de `GET`/`POST` sem resposta JSON de erro reconhecida | Mensagem genérica "Não foi possível carregar os pedidos de aprovação. Tente novamente." + botão "Tentar de novo"; preserva filtros aplicados. |
| 6.5 | 429 (limite de requisições) | Resposta 429 (há limitador de taxa genérico na API, `ratelimit.go`) | Mensagem "Muitas tentativas. Aguarde um momento e tente de novo."; se o cabeçalho `Retry-After` vier na resposta, desabilitar o botão de novo pedido/decisão até esse tempo passar (mesmo padrão já adotado na tela de título, PR #201). |
| 6.6 | 403 sem permissão | Acesso à rota sem `finance:read` | Página inteira substituída por "Você não tem permissão para ver aprovações financeiras." sem vazar dados parciais. |
| 6.6B | 403 na decisão — autoaprovação | `SELF_APPROVAL_NOT_ALLOWED` ao tentar decidir (ex.: permissão mudou, ou a checagem de cliente falhou por dado desatualizado) | Aviso textual "Você não pode decidir um pedido que você mesmo solicitou."; recarrega o detalhe para refletir o estado real. |
| 6.6C | 403 na decisão — empresa | `COMPANY_NOT_ALLOWED` ao decidir pedido de empresa fora do escopo/da empresa ativa | Aviso textual "Você só pode decidir pedidos da empresa ativa."; recarrega a lista/detalhe; nenhuma decisão é gravada. |
| 6.7 | 409 — já decidido | `APPROVAL_ALREADY_DECIDED` (ex.: outro aprovador decidiu entre a tela abrir e o clique) | Aviso textual "Este pedido já foi decidido por outra pessoa." + recarrega o detalhe mostrando a decisão real; não deixa o formulário reenviar. |
| 6.8 | Duplo clique / idempotência | Clique duplo em Aprovar/Rejeitar | Botão desabilitado imediatamente ao primeiro clique (estado de carregamento), igual ao padrão da tela de título — a API de decisão não tem `Idempotency-Key` própria (não é necessária: a segunda chamada do mesmo usuário vira `409 APPROVAL_ALREADY_DECIDED`, tratado no estado 6.7, que é seguro mas gera um aviso de erro evitável; o botão desabilitado no cliente evita isso na prática). |
| 6.9 | Pedido inexistente/outro tenant | `404` ao abrir detalhe por link direto | "Pedido de aprovação não encontrado." com botão "Voltar para a fila". |
| 6.10 | Offline | Sem conectividade | A fila e a decisão **não funcionam offline** — ação de rede obrigatória, sem fila local de decisões (decisão financeira não deve ser enfileirada sem confirmação do servidor, dado o risco de duplicidade/ordem). A tela mostra o aviso padrão de offline do client web e bloqueia os botões de decisão; a leitura da última lista carregada em cache pode continuar visível, mas marcada como "Pode estar desatualizada". |

## 6. Acessibilidade

- Badges de status/tipo com texto, não só cor (WCAG 2.2 AA, 1.4.1).
- Confirmação de Aprovar/Rejeitar é um diálogo modal com foco preso e
  `Escape` fecha sem decidir.
- Ao fechar a confirmação, o foco volta ao botão de origem **se ele estiver
  habilitado**; se o botão estiver desabilitado (decisão concluída com refetch
  em voo), o foco vai para o `h2` da seção, que é focável programaticamente
  (`tabIndex=-1`). O foco nunca fica no `body`.
- Botões desabilitados não entram na ordem de tabulação (efeito do `disabled`
  nativo); a navegação por teclado percorre apenas alvos válidos.
- Toda ação de decisão tem feedback textual (aviso na tela) além de qualquer mudança
  visual, para leitores de tela.
- Navegação por teclado completa na tabela da fila e no painel de detalhe
  (tab order lógico: filtros → linhas → ação da linha focada).

## 7. Contrato de API — versionado em `docs/contracts/`

**Contrato:** [`docs/contracts/finance-approvals-v1.md`](../contracts/finance-approvals-v1.md)
(v1, status implementado desde 06/12/2026; atualizado em `5378574` para incluir
`requested_by_name`/`decided_by_name`). Ele é a fonte formal e cobre:

- `POST /v1/finance/approvals` — `finance:write`, idempotência por
  `Idempotency-Key`, criação por `installment_id` **ou** `cash_session_id`
  (exatamente um), visibilidade/escopo da parcela ou da sessão;
- `GET /v1/finance/approvals` — `finance:read`, lista visível pelo escopo
  financeiro (global = todo o tenant; restrito = a lista; restrito vazio =
  nenhum), `status` opcional, sem paginação por cursor, com os campos opcionais
  de exibição `requested_by_name`/`decided_by_name` (fail-open de exibição, uma
  consulta por resposta, autorização por id);
- `POST /v1/finance/approvals/{id}/decision` — permissão dinâmica pelo `kind`,
  corpo `{"decision","note"}`, `note` fora do outbox e do `audit.log`,
  checagem de empresa (`COMPANY_NOT_ALLOWED`), autoaprovação
  (`SELF_APPROVAL_NOT_ALLOWED`), `APPROVAL_ALREADY_DECIDED`, ordem de checagem
  e códigos de erro.

**Lacunas fora do contrato v1:** não existe `GET /v1/finance/approvals/{id}`
(detalhe isolado); não há filtro por `kind` nem paginação server-side; a
resposta não serializa a `note` da decisão (Q5); e o campo `approval_id`
(aceito por `POST /v1/finance/payments` e emitido no 409 `APPROVAL_REQUIRED`)
não está documentado em `finance-titles-payments-v1.md` (Q6).

| Endpoint | Existe? | Observação |
| --- | --- | --- |
| `GET /v1/finance/approvals?status=` | Sim | Filtra pelo escopo financeiro efetivo (`financeScopeFilter` em `scope.go`), sem filtro por `kind` nem paginação por cursor (§3.1, §3.2). Contrato: seção `GET /v1/finance/approvals`. |
| `POST /v1/finance/approvals/{id}/decision` | Sim | Permissão resolvida dinamicamente pelo `kind`; empresa, autoaprovação e concorrência cobertas pelo contrato. |
| `GET /v1/finance/approvals/{id}` (detalhe isolado) | **Não existe** | A tela de detalhe precisa reaproveitar a lista já carregada (buscar o item pelo id na resposta de `GET /v1/finance/approvals`) ou chamar a lista filtrando no cliente — **não há como buscar um pedido isolado por id sem listar tudo**. Isso é uma limitação real para o link direto (estado 6.9: um 404 "de verdade" não é distinguível de "não está na primeira página", se algum dia houver paginação server-side). |
| `POST /v1/finance/approvals` (criação manual pela UI) | Existe no código **e no contrato** (`finance:write`), mas fora do escopo desta tela | Hoje só o backend cria pedidos (ao recusar a baixa); nenhuma tela desta fatia expõe criação manual. |

## 8. Dúvidas de negócio e lacunas técnicas (Q1 decidida; Q2–Q6 em aberto)

### Q1 — Aprovador decide pedido de empresa que não é a sua ativa (decidido em 06/12/2026)

**Decidido pelo Ronaldo em 06/12/2026, implementado no backend:** o modelo
continua por tenant (um aprovador com a permissão do `kind` pode aprovar para
as empresas do seu escopo financeiro), mas a decisão **passa a validar a
empresa**: `DecideApproval` revalida o escopo financeiro efetivo (pedido fora
do escopo responde `404`, sem revelar existência) e recusa pedido de empresa
diferente da empresa ativa do decisor com `403 COMPANY_NOT_ALLOWED`
(`ErrCompanyNotAllowed`). A tela reflete isso desabilitando os botões e o
estado 6.6C cobre a resposta do servidor. O filtro de §3.2 é conveniência de
exibição; a garantia é do servidor.

### Q2 — Componente de UI (modal vs. painel vs. tela própria)

Mesma dúvida já registrada na tela de título
(`fin-title-detail-settlement-screen.md`, antigo Q1): qual o padrão shadcn do
projeto para este tipo de ação. **Confirmar em paralelo** com o Engenheiro
Frontend Web Amparius; default seguro já aplicado no desenho (painel
lateral), não bloqueia o início da implementação.

### Q3 — Paginação server-side da fila

`ListApprovals` devolve, sem cursor, toda a lista visível ao escopo financeiro
do usuário. Enquanto o
volume for baixo (fila de aprovação tende a ser pequena por natureza), a
paginação só no cliente (§3.1) é um default seguro. **Lacuna de fatia
futura**, não bloqueia: se o volume crescer, precisa de paginação
server-side (mudança de contrato, fora do escopo deste desenho).

### Q4 — Falta de `GET /v1/finance/approvals/{id}`

Lacuna técnica (§7); não é uma decisão de negócio, é uma lacuna de contrato.
**Confirmar em paralelo** com o Analista de Sistemas Amparius se vale a pena
abrir já ou se o reaproveitamento da lista (§7) é aceitável para esta fatia.

### Q5 — Exibição da nota de decisão (não implementada nesta fatia)

A `note` é aceita e gravada em `finance.approval_decision.note`, mas **não é
serializada** por `approvalResponse` (`approval_http.go`) — nem na lista, nem
no detalhe, nem na resposta da decisão — e o client não a renderiza. Portanto a
tela não pode prometer "nota visível ao decisor" hoje: o motivo digitado fica
só no banco e fora do outbox/`audit.log`. **Pendência de fatia futura:** expor
a nota (a quem? solicitante não deve vê-la, pelo desenho original) exige mudar
o contrato v1 e o payload; não foi feito aqui.

### Q6 — `approval_id` fora do contrato de pagamentos

O 409 `APPROVAL_REQUIRED` emite `approval_id` no corpo
(`production_http.go`) e `POST /v1/finance/payments` aceita `approval_id` no
payload (consumido por `SettlePayableInstallment`, com
`409 APPROVAL_ALREADY_USED` na reutilização), mas
`finance-titles-payments-v1.md` não documenta esse campo nem no corpo do erro
nem no schema do pagamento. **Lacuna de contrato**, não de código: a
documentação formal do pagamento precisa ser atualizada numa fatia própria.

## 9. Critérios de aceite testáveis

1. Com `finance:read` e sem `finance:approve_payment`, a fila é visível, os
   botões Aprovar/Rejeitar **aparecem desabilitados** (`disabled` nativo) em
   todas as linhas de `payment_release`, com o motivo "Você não pode decidir
   este pedido." visível em texto; clicar neles e percorrer a tela com Tab não
   abre confirmação nem chama a decisão.
2. Um pedido com `requested_by` igual ao usuário logado mostra os botões
   desabilitados com o motivo de autoaprovação, mesmo com a permissão; a
   checagem é por id — `requested_by_name` preenchido com outro nome não muda o
   estado do botão.
3. Decidir um pedido já decidido por outra sessão simultânea mostra o aviso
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
11. Foco ao fechar a confirmação: depois de uma decisão concluída com refetch
    em voo (botão de origem desabilitado), o foco vai para o `h2` da seção e
    nunca para o `body`; ao cancelar com o botão habilitado, o foco volta ao
    botão de origem.
12. Pedido visível de empresa diferente da ativa: os botões ficam desabilitados
    com "Você só pode decidir pedidos da empresa ativa."; forçar a decisão
    (ex.: URL/`approval_id` manual) recebe `403 COMPANY_NOT_ALLOWED`, sem
    gravar decisão, e a tela mostra o mesmo motivo.
13. Solicitante e decisor aparecem por `requested_by_name`/`decided_by_name`
    quando o servidor os envia; na ausência do campo, a tela cai para o id
    abreviado (8 caracteres) sem falhar — e nenhuma lógica de permissão,
    autoaprovação ou empresa usa o nome.

## 10. O que não é provável só pela UI

- Que `DecideApproval` de fato rejeita servidor-side a autoaprovação e a
  empresa fora do escopo mesmo se a checagem de cliente falhar (depende do
  teste de integração do backend, não de inspeção visual da tela).
- Que o filtro de empresa no cliente (§3.2) é suficiente como controle de
  segurança — não é: a garantia é do servidor (Q1); só testes de API/pentest
  confirmam o alcance real.
- Isolamento entre tenants na listagem (RLS) — requer teste de backend com
  dois tenants, não é observável só pela tela.
- Comportamento sob concorrência real (dois aprovadores decidindo o mesmo
  pedido ao mesmo tempo) além do que o aviso de erro cobre — precisa de teste
  de carga/concorrência no backend.

## 11. Revisões

| Data | O que estava desatualizado | Correção |
| --- | --- | --- |
| 11/12/2026 | §2 dizia que, sem a permissão do `kind`, Aprovar/Rejeitar ficavam "ocultos (não desabilitados)" e justificava ocultar para reduzir ruído; a decisão aprovada e a implementação (`16a471d`) mostram botões desabilitados com o motivo em texto. | §2 reescrita: botões desabilitados de verdade, motivo visível, precedência (permissão → autoaprovação → empresa) e ruído aceito para usuário somente leitura. |
| 11/12/2026 | §1 dizia que a tela "nunca mostra Aprovar/Rejeitar para o próprio solicitante"; agora mostra desabilitados. | Frase corrigida. |
| 11/12/2026 | §4 falava em botões "ocultos"/"desabilitados com tooltip" e não descrevia o foco ao fechar; §3.3 e §4 diziam que o nome do solicitante dependia de cache do client. | §4 reescrita (disabled nativo, três camadas, checagem por id, ausência quando já decidido, foco para o `h2` quando a origem está desabilitada); nomes por `requested_by_name`/`decided_by_name` com fallback. |
| 11/12/2026 | §3.1, §3.2, §7 e Q1 diziam que a API não filtrava por empresa e que a decisão de outra empresa não era bloqueada no servidor. | Atualizados para o escopo financeiro efetivo na listagem e o `403 COMPANY_NOT_ALLOWED` na decisão (decisão de 06/12/2026, implementada). |
| 11/12/2026 | AC1 pedia que os botões "não aparecessem"; não havia AC de foco, empresa ou nomes. | AC1 reescrito (botões desabilitados, motivo visível, clique/Tab sem decisão); AC2 ajustado para id; AC11–AC13 adicionados. |
| 11/12/2026 (2ª revisão) | §7 e as Fontes diziam que não existia contrato versionado para as aprovações, embora `docs/contracts/finance-approvals-v1.md` exista desde 06/12/2026 (atualizado em `5378574`). | §7 e Fontes apontam o contrato e o que ele cobre; lacunas fora dele listadas (detalhe por id, `kind`, paginação, nota, `approval_id`). |
| 11/12/2026 (2ª revisão) | §4 prometia mostrar a nota da decisão ao decisor; a API não serializa `note` e a tela não a renderiza. | §4 descreve o comportamento real (nota só no formulário, gravada e não serializada) e a lacuna vira Q5. |
| 11/12/2026 (2ª revisão) | §3.2 atribuía `financeScopeFilter` a `approval_repository.go`; a função está em `scope.go`. §1 dizia que `approval_id` estava "previsto no contrato de pagamentos"; não está. | Caminho corrigido (§3.1 e §3.2) e referência a `approval_id` corrigida: existe no código, não no contrato (Q6). |

**Verificação:** `node scripts/help/build.mjs --check` → `HELP_OK: 33 páginas`,
índice 25. O guia não muda: não existe página de Aprovações e nenhuma página
de `docs/userguide/` descreve os botões de decisão.
