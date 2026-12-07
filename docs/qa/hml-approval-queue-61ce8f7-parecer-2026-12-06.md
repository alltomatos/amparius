# Homologação em hml — fila de aprovações (web 61ce8f7, PR #204)

**Data:** 06/12/2026, 23:35–00:05 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `61ce8f7` (PR #204), bundles `app-7WM2E5XN.js` e `financeiro-A2GXGJHC.js`
**API:** `staging-78cf07d` — o `403 COMPANY_NOT_ALLOWED` do PR #203 **não está publicado** (conforme o briefing), então esse item é declarado não provado/esperado.
**Contas:** `ronaldo@amparius.com` (solicitante, `finance:read`+`finance:write`+`finance:approve_payment`, empresa Amparius Funerária Homologação) e `aprovador.homolog0612@example.com` (grupo `DEMO Aprovador 455811c`, `finance:approve_payment`).
**Método:** navegador real; pedidos de teste criados em hml. Nenhum segredo reproduzido.

---

## 1. Veredito

**REPROVADO.** A fila existe e funciona para um usuário com `finance:read` e empresa ativa (ronaldo), mas **o aprovador designado não consegue abrir o Financeiro/Aprovações**: a conta não tem empresa e o módulo responde “Este módulo não está disponível para seu acesso nesta empresa.” Com isso, os itens 1 e 2 (abrir a fila como aprovador e decidir pela UI) não são operáveis em hml, e o item 4 e o modal do item 6 não puderam ser provados.

O backend de decisão funciona: as aprovações A e B foram decididas por API com o token do aprovador (200), e o solicitante repetiu a baixa aprovada pela UI com sucesso.

| # | Item | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Aba Aprovações abre para o aprovador, lista pendências da empresa ativa (filtro ligado) e gera pedido 409 + `approval_id` | **REPROVADO** | Pedidos gerados: AP `01a24e5c-fd96…` → `approval_id 01a24e5d-6280-7ed9-b711-2630d88dd6f6`; AP `01a24e5c-ff17…` → `01a24e5d-dd23-7148-bb47-7441c849cf5f`. A fila abre para **ronaldo** e lista pendências da empresa ativa (filtro “Ver de todas as empresas” desmarcado). O **aprovador** vê só “Configurações”; em `#/m/financeiro/aprovacoes` recebe “Este módulo não está disponível para seu acesso nesta empresa.” |
| 2 | Aprovar com confirmação, sem envio duplo; solicitante repete e passa. Rejeitar com motivo em outro pedido | **REPROVADO / NÃO PROVADO na UI** | Aprovação/rejeição pela UI não foram alcançáveis (conta sem empresa). Via API com o token do aprovador: A **200 approved** (nota “Aprovado no reteste 204”) e B **200 rejected** (nota de rejeição). O solicitante repetiu A pela UI: modal “Pedido de aprovação … / Valor R$ 800,00 / Pix”, confirmou → **201**, título “Pago” R$ 800,00 e histórico. B repetido → mensagem “A aprovação ainda não foi concedida para esta baixa.” Sem envio duplo na UI: **não provado** |
| 3 | Autoaprovação bloqueada | **APROVADO** | Na fila, cada pedido do próprio ronaldo mostra “Você solicitou este pedido e não pode decidi-lo.”, botões Aprovar/Rejeitar `aria-disabled=true` e clique **não** abre modal (0 diálogos) |
| 4 | Usuário sem `finance:approve_payment`: ação ausente/desabilitada ou mensagem | **NÃO PROVADO** | Não há usuário ativo com `finance:read` e **sem** `finance:approve_payment` e empresa ativa. O fluxo “Criar usuário” só oferece “Empresa ativa”/“Todo o tenant” no vínculo (sem empresa específica); a conta aprovador criada assim ficou sem empresa |
| 5 | Link direto para pedido já decidido não vira “não encontrado” | **APROVADO** | `#/m/financeiro/aprovacoes?id=A&titulo=…` → **Aprovado**, decidido por `01a24b92`, em 06/12/2026 23:47, “Repita a baixa manualmente…”. `?id=B` → **Rejeitado**, decidido em 23:47, “Uma nova tentativa exige um novo pedido”. Nenhum “não encontrado” |
| 6 | Estados vazio/erro, Escape e retorno de foco no modal; pt-BR sem pt-PT | **PARCIAL** | Vazio por filtro (Tipo “Fechamento de caixa”) → “Nenhum pedido encontrado com os filtros atuais.” + “Limpar filtros”; pt-BR em fila/detalhe/estados. **Escape/foco do modal não provados** (nenhum pedido pendente que o ronaldo possa decidir) e erro de rede/429 não provocados |
| 7 | O que o aprovador vê sem contexto do título; consegue identificar o título? | **APROVADO (com ressalva)** | Fila: Tipo, Valor, Empresa, Solicitação (UUID do usuário em 8 caracteres + data), Status, Ações. Detalhe: **Referência = UUID da parcela** (`01a24e5c-fd9e-7d74-…`), Solicitado por = `01a22c81`, data; **sem título, descrição, contraparte ou número da parcela**. Com `&titulo=` aparece “Voltar ao título”; sem ele, “Ir para Parcelas” (lista). **Não é possível identificar o título pelo nome** |

---

## 2. Achados

### 1. CRÍTICO/ALTO — aprovador sem empresa não abre o Financeiro nem a fila
- **Tela/rota:** login do `aprovador.homolog0612@example.com`; `#/m/financeiro/aprovacoes`.
- **Obtido:** home só com “Configurações” e seletor de empresa vazio; rota direta → “Este módulo não está disponível para seu acesso nesta empresa.” + “Como obter acesso”.
- **Contexto:** o grupo `DEMO Aprovador 455811c` tinha só `finance:approve_payment` (sem `finance:read`); adicionei `finance:read` para testar (e removi depois), mas o módulo continuou indisponível — o bloqueio é a **ausência de empresa** na conta.
- **Origem provável (observada na UI):** “Criar usuário” só oferece, no vínculo, “Empresa ativa” ou “Todo o tenant” (sem escolher a empresa). A conta aprovador foi criada assim e ficou sem empresa; o usuário “Aprovador 204” criado no teste também ficou pendente nesse fluxo.
- **Impacto:** o aprovador não vê a fila nem decide pela UI; o controle em quatro olhos fica inoperável no web. **Bloqueante.**

### 2. ALTO — decisão pela UI não pôde ser provada
- **Esperado:** abrir o pedido, Aprovar/Rejeitar com confirmação explícita, sem duplo envio.
- **Obtido:** a UI não é alcançável pelo aprovador (achado 1). As decisões A/B foram feitas por API (200); o solicitante repetiu a baixa aprovada pela UI com sucesso e a rejeitada mostrou “A aprovação ainda não foi concedida”.
- **Impacto:** o fluxo principal da fatia (decidir pela tela) não está homologado. **Bloqueante para o aceite do item 2.**

### 3. MÉDIO — aprovador decide sem identificar o título
- **Tela:** fila/detalhe do pedido.
- **Obtido:** “Referência” é o UUID da **parcela**; “Solicitado por” é o UUID do usuário truncado; não há título, descrição, contraparte nem número da parcela. Com `&titulo=` só aparece um link “Voltar ao título”; o nome do título continua ausente.
- **Impacto:** o aprovador autoriza um valor sem saber de que serviço/título se trata. Já era a ressalva A1 do parecer técnico do PR #204.

### 4. BAIXO — nota da decisão não aparece
- **Obtido:** a nota enviada na decisão (“Aprovado no reteste 204” / motivo da rejeição) não é exibida no detalhe decidido; só “Decidido por/em”.
- **Impacto:** o decisor não relê o próprio motivo; o desenho §4 previa mostrar a nota a ele.

### 5. BAIXO — grupo do aprovador sem `finance:read`
- **Obtido:** `DEMO Aprovador 455811c` tinha apenas `finance:approve_payment`, embora a fila exija `finance:read`. Adicionar a permissão não resolveu por causa da empresa; o grupo foi restaurado (versão 4).
- **Impacto:** setup/documentação do papel de aprovador precisa incluir leitura do Financeiro.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- Baixa de AP acima do teto → `409 APPROVAL_REQUIRED` + `approval_id` → fila (para usuário com empresa) → decisão (API) → repetição da baixa pela UI → pagamento 201 e título “Pago”.
- Pedido rejeitado → repetição bloqueada com “A aprovação ainda não foi concedida”.
- Fila filtra pela empresa ativa no cliente (checkbox “Ver de todas as empresas” desmarcado); a API devolve o tenant inteiro.
- Link do detalhe do título (“Ver pedido de aprovação”) leva à fila com `id` e `titulo` e permite voltar ao título.

**Quebrado/ausente:**
- Aprovação ↔ empresa: a conta aprovador não resolve empresa, então o módulo e a fila não abrem.
- Aprovação ↔ título: não há `title_id`/resumo no pedido; o aprovador não identifica o título.
- Nota da decisão não retorna na leitura.
- `COMPANY_NOT_ALLOWED` do PR #203 não publicado: a decisão por API aceitou pedido da empresa sem a checagem nova (esperado).

---

## 4. Performance observada

- Fila com 8–10 pendências: uma chamada `GET /v1/finance/approvals?status=pending` (200; payload pequeno, uma linha por pedido), render imediato; sem paginação server-side (a tela pagina 20 no cliente).
- Decisão por API: 200 em uma chamada; repetição da baixa: 201.
- Sem 429 real provocado (declarado não provado); sem 5xx inesperado.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Vincular o aprovador a uma empresa (corrigir “Criar usuário”/vínculo) | Crítico | Sem isso, o aprovador não vê a fila nem decide | Sim |
| 2 | Incluir `finance:read` no papel de aprovador | Alto | A fila exige leitura; o grupo só tinha approve | Sim para o papel |
| 3 | Mostrar título/contraparte/parcela no pedido | Médio | Decisão sem contexto do que se paga | Não (mas recomendado) |
| 4 | Exibir a nota da decisão ao decisor | Baixo | Falta de memória do motivo | Não |
| 5 | Contrato/guia da fila de aprovações | Baixo | Suporte não documenta o fluxo | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/design/fin-approval-queue-screen.md` | Status “desenho (sem implementação)” | Marcar como implementado |
| DOC AUSENTE | `docs/userguide/` | Nenhum guia da fila/decisão de aprovação | Criar guia (papel, empresa, decidir, rejeitar, nota, 403) |
| GAP | `docs/contracts/finance-approvals-v1.md` | Contrato não descreve todos os campos que a tela consome (title/parcela resumida) e não há `GET /{id}` | Completar o contrato e decidir sobre o detalhe |
| GAP | Setup do papel de aprovador | Grupo `DEMO Aprovador` sem `finance:read` | Corrigir o grupo/seed do aprovador |

---

## 7. Não testado ou não provado

- Aprovar/rejeitar pela UI com confirmação e sem duplo envio (conta aprovador sem empresa).
- Usuário com `finance:read` e sem `finance:approve_payment` (não existe conta ativa com empresa).
- Escape e retorno de foco no modal de decisão (não alcançável) e estado de erro de rede/429.
- Concorrência (dois aprovadores decidindo o mesmo pedido).
- Isolamento entre empresas/tenants na UI (fila é tenant-wide; filtro de empresa é do cliente; PR #203 não publicado).
- Visão do aprovador de um link direto já decidido (módulo bloqueado para ele).
- Nota da decisão na tela (não retorna).

**Artefatos de teste:** usuário “Aprovador 204” (`aprovador.204@example.com`) criado pela UI e deixado **pendente** (código de ativação não utilizado); grupo `DEMO Aprovador 455811c` teve `finance:read` adicionado e removido (voltou a só `approve_payment`, versão 4).

---

## 8. Capturas

- Fila de aprovações com autoaprovação bloqueada (ronaldo): `C:\Users\ronaldo\.agent-browser\tmp\screenshots\screenshot-1796612122335.png` (exibida inline nesta conversa).
- Demais evidências (detalhe aprovado/rejeitado, aprovador sem módulo, retry da baixa) foram registradas como respostas e transcrição nesta conversa; a conexão do navegador caiu antes das capturas adicionais.
