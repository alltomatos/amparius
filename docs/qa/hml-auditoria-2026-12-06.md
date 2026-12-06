# Auditoria de homologação — hml.amparius.com (06/12/2026)

**Versão consolidada.** Este documento reúne a auditoria de fluxo e Finanças executada em 06/12/2026, completa a seção “O que falta para o módulo ficar pronto” (que havia sido entregue cortada) e registra o resultado do reteste do achado crítico “Abrir caixa” após o PR #192.
**Ambiente:** https://hml.amparius.com — API `staging-9d36186` (main `8e24639`); web de `1bb8e55` (PR #192) para o reteste do caixa.
**Empresa:** Amparius Funerária Homologação. Perfis usados: operador (`ronaldo@amparius.com`, `finance:write`) e aprovador (`aprovador.homolog0612@example.com`, grupo `DEMO Aprovador 455811c`, `finance:approve_payment`).
**Método:** navegador real (login, abas, filtros, modais, teclado, back/forward, reload, duas abas, sessão expirada) e chamadas feitas na própria sessão do navegador apenas para o que não tem tela, sempre identificadas. Dados de teste criados em hml. Nenhum segredo reproduzido.

---

## 1. Veredito

**REPROVADO no fluxo ponta a ponta pelo web** — com uma correção posterior: o achado crítico 1 (abrir caixa) foi corrigido no PR #192 e **aprovado no reteste** de 06/12 (`docs/qa/hml-reteste-caixa-web-2026-12-06.md`).

O que ainda reprova a operação real da funerária:

- a baixa de contas a receber **não grava histórico de baixas nem atualiza o status** do título na tela;
- **não existe tela de baixa, detalhe do título nem histórico de baixas**;
- **não existe tela de aprovação** acima do teto, e o usuário aprovador não resolve a empresa;
- não existe tela para **cadastrar/gerir pontos de caixa** nem para **ativar usuário** criado pela UI.

O rate limit (API-RATELIMIT-2) funciona no nível de API, e o cliente não trata 429: a sessão cai no login sem explicação.

---

## 2. Achados de teste

Legenda: **C** crítico, **A** alto, **M** médio, **B** baixo. “Situação” indica o estado após o reteste de 06/12.

### 1. C — “Abrir caixa” falhava sempre (400) — **CORRIGIDO e RETESTADO**
- **Rota/tela:** `#/m/financeiro/caixa` → “Abrir caixa”.
- **Obtido na auditoria:** 400 `VALIDATION_ERROR` para 0, 250,00 e duplo clique; o `client-api.js` servido enviava só `{opening_amount_cents}`.
- **Causa:** contrato `docs/contracts/finance-cash-sessions-v2.md` exige `point_id`; o cliente não enviava.
- **Reteste em `1bb8e55`:** modal lista os pontos; `POST` com `point_id` e `opening_amount_cents` → **201**; zero aceito (201); negativo recusado no cliente; duplo clique gera **1** POST; ponto ocupado desabilitado com “— caixa já aberto”. **APROVADO** (detalhe e ressalvas no parecer do reteste).

### 2. A — Baixa de contas a receber não grava settlement e não muda o status — **ABERTO**
- **Rota/tela:** API de baixa + `#/m/financeiro/parcelas`.
- **Passos:** título a receber de R$ 4.850,00 em 2 parcelas; baixas de R$ 200,00 (dinheiro, com sessão de caixa), R$ 150,00 (Pix) e R$ 1.000,00 (Pix, referência de 500 caracteres).
- **Esperado (ADR 0058 §2.4/§2.2):** uma linha append-only em `finance.settlement` por baixa e status `partially_paid`.
- **Obtido:** as três baixas responderam **201**, mas `GET .../settlements` → **200 `items: []`**; o título manteve `status: "open"` e as parcelas `status: "open"`, apesar de `paid_cents`/`balance_cents` alterados; a lista continuou mostrando “Em aberto”.
- **Agravante:** na baixa aprovada em quatro olhos (achado 4) o mesmo fluxo gerou 201 com **2 settlements** e título `paid`. O comportamento é **inconsistente** entre baixa direta e baixa aprovada — investigar.
- **Impacto:** histórico do cliente vazio; título pode ser cobrado de novo. **Bloqueante.**

### 3. A — Não existe tela de baixa, detalhe do título nem histórico de baixas — **ABERTO**
- **Rota/tela:** `#/m/financeiro/parcelas`.
- **Passos:** clique na linha e Enter; inspeção do DOM.
- **Esperado:** detalhe com parcelas, saldo, histórico e os quatro campos (método, referência, conta, sessão de caixa).
- **Obtido:** a linha é `tabindex=0`, mas não tem link, botão nem handler; nenhum bundle chama `/settlements`; não há rota de detalhe. A aba é somente leitura — coerente com o guia, **incoerente com o briefing e com o ADR 0058 §12.1**.
- **Impacto:** os quatro campos entregues não aparecem em lugar nenhum da tela. **Bloqueante.**

### 4. A — Aprovação acima do teto não tem tela e o aprovador não resolve a empresa — **ABERTO**
- **Rota/tela:** `#/cadastros/usuarios` (criação), login do aprovador, `#/m/financeiro`.
- **Passos:** usuário criado pela UI (“Criar utilizador”, grupo com `finance:approve_payment`), sem tela de ativação; ativação feita por `POST /v1/auth/bootstrap/complete`; login do aprovador.
- **Esperado:** aprovar/recusar pela tela e ver a empresa.
- **Obtido:** o app mostra só “Configurações”, seletor de empresa vazio e `GET /v1/companies` → **403**; `#/m/financeiro` → “Este módulo não está disponível para seu acesso nesta empresa.”
- **O que funciona (API):** baixa de R$ 800,00 acima do teto de R$ 500,00 → **409 APPROVAL_REQUIRED** com `approval_id`; o mesmo usuário tentando decidir → **403 SELF_APPROVAL_NOT_ALLOWED**; o segundo usuário decide → **200 approved**; a baixa com `approval_id` → **201**.
- **Impacto:** o controle em quatro olhos existe no servidor, mas um humano não aprova pela tela. **Bloqueante.**

### 5. M — 429 na inicialização derruba a sessão sem mensagem — **ABERTO**
- **Passos:** 130 leituras rápidas de `/v1/finance/titles`; 120×200 e a **121ª 429** (`RATE_LIMITED`, `Retry-After: 43`, `X-RateLimit-Limit: 120`); recarreguei a página.
- **Esperado:** aviso de limite e recuperação sem perder o trabalho.
- **Obtido:** caiu na **tela de login**, sem explicar o 429. O cliente não trata `RATE_LIMITED`/429 em lugar nenhum. Após a janela, o login voltou ao normal.
- **Impacto:** perda de contexto e de trabalho sem explicação. O limite em si está correto.

### 6. M — O web está em português de Portugal — **ABERTO**
- **Evidência:** carrega `/dist/pt-PT-*.js` e `/dist/finance.pt-PT-*.js` (confirmado de novo no reteste). Rótulos: “Prestações” (não “Parcelas”), “Pago” (não “Baixado”), “utilizador”, “Registar movimento”, “A abrir…”, “Introduza um valor.”, “Terminar sessão”.
- **Impacto:** choque direto com o guia em pt-BR e terminologia estranha para a funerária brasileira.

### 7. M — Zero era aceito no cliente e recusado no servidor — **CORRIGIDO**
- No reteste, zero → **201** e linha `R$ 0,00`. O guia (“Zero é aceito”) passou a bater com a tela.
- A mensagem do negativo continua genérica (“Valor inválido: utilize apenas números, vírgula e ponto.”): não explica que o sinal é o problema.

### 8. M — Mensagens genéricas para erros financeiros e sem limite de referência — **ABERTO**
- Método inválido (`cheque`) → **409 “operação financeira rejeitada”**; sobrepagamento (R$ 9.999,99 em parcela de R$ 2.425,00) → **409 “operação financeira rejeitada”**. Sem dizer campo/regra.
- `reference` com **500 caracteres** → **201**, sem limite.
- `bank_account_id` inexistente → **404 FINANCE_REFERENCE_NOT_FOUND** (claro, mas 404 para erro de corpo é discutível).

### 9. M — Dados de demonstração inconsistentes — **ABERTO**
- Títulos “Em aberto” sem nenhuma parcela (`#27`, `#18`, `#9`, `#6`, `#3`): não há `installment_id` para baixar.
- Títulos “Pago”/“Parcial” antigos com `GET settlements` vazio. Contamina demonstração e testes.

### 10. B — “Abrir caixa” continuava habilitado com sessão aberta — **CORRIGIDO**
- No reteste, o ponto ocupado aparece desabilitado com “— caixa já aberto”; a mensagem 409 `CASH_SESSION_ALREADY_OPEN` não é alcançável pela UI.

### 11. B — Duplo envio não era bloqueado — **CORRIGIDO**
- No reteste, dois cliques síncronos em “Abrir sessão” geraram **1** POST (201).

### 12. B — Nova aba exige novo login; recarregar também — **ABERTO**
- Abrir `#/m/financeiro/caixa` em outra aba cai no login; **recarregar a página também caiu no login** durante o reteste. O refresh token fica em `sessionStorage` e o access token em memória. “Lembrar-me” grava apenas o e-mail.

### 13. B — Linhas focáveis sem ação — **ABERTO**
- As linhas das tabelas têm `tabindex=0` e recebem foco, mas Enter/clique não fazem nada; o foco não leva a detalhe algum. Duplica o problema do achado 3 e prejudica teclado/leitor de tela.

### 14. M — Troca de ponto encerra a sessão anterior sem aviso prévio — **NOVO (reteste)**
- **Tela:** modal “Abrir caixa”.
- **Passos:** com uma sessão aberta no ponto A, escolher o ponto B e abrir.
- **Esperado:** aviso/confirmação de que a sessão do ponto A será encerrada.
- **Obtido:** a sessão A é fechada automaticamente com contado = esperado (diferença zero) e nota “Sessão encerrada automaticamente na troca de ponto” visível só no detalhe depois. O modal apenas diz “Só pode existir uma caixa aberta por utilizador”.
- **Impacto:** o operador pode fechar o caixa sem conferir a gaveta; uma falta real vira “sem diferença”. O comportamento é o do contrato v2; falta o aviso na UI.

### 15. B/M — Lista “Todas” ordenada do mais antigo para o mais novo — **NOVO (reteste)**
- Com 11 sessões, a página 1 mostrou de 29/11 a 11:42 e a sessão atual (11:44) ficou na página 2. O filtro “Abertas” mostra a sessão corrente. Para o caixa, o padrão esperado é a mais recente primeiro.

### 16. B — O detalhe da sessão não mostra o ponto de caixa — **NOVO (reteste)**
- O detalhe mostra operador, abertura, entradas/saídas, pagamentos em numerário, esperado/contado/diferença e movimentos; **não mostra o ponto**. O operador não confere em que ponto abriu.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- Caixa ↔ pontos de caixa: o ponto escolhido é enviado, persiste na sessão e ocupa o ponto (o modal passa a marcá-lo como “caixa já aberto”).
- Caixa ↔ sessão/movimentos: abertura, fecho, movimentos e totais fecham no detalhe; o fecho grava contado/diferença e observação.
- Financeiro (API) ↔ aprovação: teto gera `APPROVAL_REQUIRED`; autoaprovação é bloqueada (403); segundo usuário aprova (200); a baixa com `approval_id` conclui.
- Permissões: `finance:write` abre o caixa; `finance:approve_payment` habilita a decisão na API.

**Quebrado (provado):**
- Baixa ↔ settlement: baixas 201 não deixam histórico e não mudam o status do título/parcelas.
- Título ↔ lista: o título com baixa parcial continua “Em aberto” na tela.
- Aprovação ↔ identidade/empresa: o aprovador autentica, mas não resolve empresa (`/v1/companies` 403) nem vê o módulo.

**Deveria existir e não existe (inferido do contrato/ADR):**
- Caixa → tesouraria/conciliação (lote de conferência) sem tela.
- Caixa → relatórios/auditoria: não há tela de auditoria do caixa; o rastro existe no servidor, mas não é consultável pelo operador.
- Título → caixa: não há vínculo visível entre a baixa e a sessão de caixa na tela.
- Cadastros → caixa: sem tela de pontos de caixa, o cadastro depende de migration/API.

---

## 4. Performance e otimizações

**Números medidos no navegador (06/12):**

| Operação | Requisições | Tempo | Observação |
| --- | --- | --- | --- |
| Login | 4 | 448 ms no login + 130–280 ms | ok |
| Abrir modal de caixa | 2 | 152 ms + 291 ms | pontos (790 B) e sessões abertas (313 B) |
| Abrir sessão | 1 POST | 261–343 ms | ok |
| Lista de caixa (10 linhas) | 1 GET | 169–173 ms | 3.887–5.639 B |
| Lista de títulos | 1 GET | ~180 ms | payload cresce com o volume |
| Rajada de leitura | 130 | 120×200 e 121ª 429 | `Retry-After: 43`, limite 120 |

**Percepção:** nenhuma tela travou; spinners curtos. O problema perceptível é o 429 derrubar a sessão e a lista “Todas” esconder a sessão atual na página 2.

**Sugestões (não implementadas):**
- Ordenar listas operacionais (caixa, títulos) do mais recente para o mais antigo.
- Tratar 429 no cliente: mensagem “Muitas requisições, tente em X s” e retry com backoff, sem deslogar.
- Debounce em filtros/busca; cache por tenant e invalidação só após escrita.
- Paginação por cursor com carregamento ao rolar (já prevista) e indicador de total.
- Revisar índices por `tenant_id, status, opened_at` em `cash_session` e por `tenant_id, status, due_date` em títulos/parcelas.
- Evitar refetch duplicado ao abrir modal (pontos + sessões) quando os dados acabaram de ser carregados.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto para a funerária/cemitério/floricultura | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Tela de baixa com método, referência, conta e sessão de caixa | A | Sem baixar título pela tela, o financeiro não opera | Sim |
| 2 | Detalhe do título com parcelas, saldo e histórico de baixas | A | Cliente e operador não veem o que foi pago | Sim |
| 3 | Persistir settlement e atualizar status na baixa direta | C/A | Título parece em aberto e pode ser cobrado de novo | Sim |
| 4 | Tela de aprovação em quatro olhos (aprovar/recusar) | A | Gerente não libera valores acima do teto | Sim |
| 5 | Corrigir empresa/módulo do usuário aprovador | A | Aprovador não enxerga a empresa nem o financeiro | Sim |
| 6 | Tela de cadastro/gestão de pontos de caixa (criar, ativar, inativar) | M/A | Cada loja/cemetério depende de migration/API para ter ponto | Sim para operação multiempresa |
| 7 | Tela de ativação de usuário criado pela UI (bootstrap) | M | Novo funcionário não ativa a conta sozinho | Sim para onboarding |
| 8 | Tratamento de 429 no cliente (aviso + retry) | M | Sessão cai e o operador perde o trabalho | Não |
| 9 | pt-BR no web (bundles e textos) | M | Terminologia estranha; guia não bate com a tela | Não |
| 10 | Aviso de auto-fecho ao trocar de ponto | M | Caixa fecha sem conferência da gaveta | Não |
| 11 | Ordenação “mais recente primeiro” nas listas | B/M | Sessão/título atual escondido na página 2 | Não |
| 12 | Mostrar o ponto de caixa no detalhe da sessão | B | Operador não confere onde abriu | Não |
| 13 | Estados vazios/erro comprovados em todas as telas | B | Usuário fica sem explicação quando não há dado/falha | Não |
| 14 | Acessibilidade: linhas focáveis com ação real, foco visível, leitor de tela | B | Teclado e acessibilidade prejudicados | Não |
| 15 | Correlação caixa ↔ tesouraria/conciliação e relatórios | M | Fechamento do dia depende de planilha | Não (fatia futura) |
| 16 | Trilha de auditoria consultável na tela | M | Gestor não investiga divergência sozinho | Não |
| 17 | Limite e validação de `reference` e mensagens específicas por regra | M | Erro genérico dificulta corrigir a baixa | Não |
| 18 | Dados de demonstração coerentes (títulos sem parcelas) | B | Testes e demonstração enganam | Não |
| 19 | Nova aba/recarregar sem perder sessão | B | Operador troca de aba e precisa logar de novo | Não |

**Dependências de outros módulos:** Identity (bootstrap/empresa do usuário, `opened_by_name`), Entitlement (módulo visível por empresa), Outbox (eventos `finance.cash_session.*`), Tesouraria/conciliação (lote), Relatórios e Auditoria.

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento e trecho | O que a tela mostra | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-financeiro-caixa-abrir.md`: “Enquanto envia, o botão … mostra ‘Abrindo…’” | “A abrir…” (pt-PT) | Corrigir o guia **ou** traduzir o web para pt-BR (preferível) |
| DOC DESATUALIZADA | Mesmo guia: “**Ver sessões abertas** aparece somente quando a API responde que já existe caixa aberto” | O ponto ocupado é desabilitado; o 409 não chega e o atalho não aparece | Ajustar o guia ao comportamento real ou implementar o atalho |
| DOC DESATUALIZADA | Mesmo guia, tabela de erros: `CASH_POINT_COMPANY_REQUIRED` “o modal diz: escolha um ponto ativo…” | O modal filtra o ponto sem empresa; a mensagem nunca aparece | Explicar que o caso é bloqueado no cliente, ou remover a promessa |
| GAP | ADR 0058 §12.1 e briefing: detalhe do título com parcelas, saldo e histórico de baixas | A aba “Prestações” é somente leitura, sem detalhe nem histórico | Corrigir código (tela) |
| GAP | Contrato v2 de caixa define `POST/GET/PATCH /v1/finance/cash-points` | Não há tela de pontos de caixa em Cadastros (só Grupos e Usuários) | Corrigir código + criar guia do usuário |
| DOC AUSENTE | Nenhum guia de “pontos de caixa” em `docs/userguide` | O guia de abrir caixa exige “ponto ativo da empresa” sem dizer como criar | Criar guia (Documentação/Userguide) |
| DOC AUSENTE | Nenhum guia de aprovação em quatro olhos (teto, papéis, decisão) | A tela não existe | Criar guia junto com a tela |
| DOC DESATUALIZADA | `docs/userguide/erp-financeiro-caixa-abrir.md`: “Só pode existir uma sessão aberta por usuário” | Escolher outro ponto fecha a sessão anterior sem aviso | Acrescentar o aviso explícito no guia e na UI |
| PROCESSO | `docs/qa/fin-caixa-web-1-pr192-parecer.md` existe no branch `fix/fin-caixa-web-1` (`7f7bc95`), mas **não** está na main `1bb8e55` | — | Versionar o parecer na main ou referenciá-lo no PR |
| DOC DESATUALIZADA | `docs/contracts/finance-cash-sessions-v2.md` §sessões: ponto `legacy` do tenant “não abre sessão nova” | O web lista um ponto “Caixa legado (legacy)” selecionável e a API aceita 201 | Esclarecer no contrato se é o legacy do tenant ou o legacy por empresa; se for o do tenant, bloquear no servidor |

---

## 7. Não testado ou não provado

- Emissão fiscal real (NFS-e), OIDC e MFA: adiados por decisão; não testados.
- Ponto de caixa sem empresa pela UI: inalcançável (o cliente filtra); servidor provado apenas por chamada direta na auditoria.
- Estado vazio do modal de caixa (empresa sem ponto ativo) e estado de erro da consulta de pontos: existem no código, não foram reproduzidos ao vivo.
- Isolamento de pontos/dados entre tenants: a conta de teste tem uma única empresa ativa; não foi possível provar exclusão de dados de outro tenant.
- Permissões negativas de caixa (usuário só leitura): não executado; o botão deveria ficar desabilitado com explicação.
- Aprovação de fechamento de caixa acima da tolerância (`CASH_TOLERANCE_EXCEEDED` / `cash_close`): não executado.
- Lote de conferência/tesouraria: sem tela; não executado.
- Concorrência real em duas abas com o mesmo usuário e o mesmo ponto: não executado (apenas duplo clique e troca de ponto).
- Carga real de 50 mil chaves e réplicas do rate limit: não executado (pertencente à API-RATELIMIT-2).
- Responsividade em largura estreita e leitor de tela: inspeção parcial; não foi feita varredura completa.
