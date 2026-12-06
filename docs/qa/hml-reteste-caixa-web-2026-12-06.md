# Reteste em hml — abertura de caixa pelo web (PR #192)

**Data:** 06/12/2026, 11:37–11:50 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Código publicado:** web da main `1bb8e55` (PR #192, `fix(finance): envia ponto na abertura de caixa via web`); API permanece `staging-9d36186`, sem migration.
**Empresa ativa:** Amparius Funerária Homologação
**Usuário:** `ronaldo@amparius.com` (operador com `finance:write`)
**Método:** navegador real, sem script de teste; requisições observadas pela própria página (`PerformanceResourceTiming.responseStatus`) e pelo `client-api.js` servido em hml. Nenhum segredo reproduzido.

---

## 1. Veredito do reteste

**APROVADO — o achado crítico “Abrir caixa” está corrigido no web de `1bb8e55`.**

Os sete passos pedidos foram executados. A tela agora exige e envia o ponto de caixa, a API responde **201**, a sessão fica vinculada ao ponto escolhido, zero é aceito, valor negativo é recusado, o duplo clique gera **uma** requisição e a opção do ponto já ocupado fica desabilitada com texto em português.

Ressalvas não bloqueantes estão na seção 5. O parecer do **módulo** continua **REPROVADO** pelos achados 2–4 da auditoria de 06/12 (sem settlement/status na baixa, sem tela de baixa/histórico e sem tela de aprovação em quatro olhos), que este reteste não reverte.

---

## 2. Evidência por passo

### Passo 1 — o modal lista os pontos da empresa: **PASSOU**

- Finanças → Caixa/sessões → **Abrir caixa**.
- O modal abriu com o campo **Ponto de caixa** e as opções:
  - `DEMO-38a837ca Caixa (demo-38a837ca)`
  - `Caixa legado (legacy)`
- Requisições do modal: `GET /v1/finance/cash-points` (152 ms, 790 B) e `GET /v1/finance/cash-sessions?limit=50&status=open` (291 ms, 313 B), ambas 200.
- **Não provado:** que pontos de outra empresa sejam excluídos — a conta de teste só tem uma empresa ativa.

### Passo 2 — abrir com valor > 0: **PASSOU (201)**

- Ponto `DEMO-38a837ca Caixa`, valor `250,75`.
- `POST /v1/finance/cash-sessions` → **201** (343 ms), **uma única** requisição.
- Toast “Sessão de caixa aberta.”; modal fechou; linha nova na lista: `06/12/2026, 11:40 | Aberta | R$ 250,75`.
- O `client-api.js` servido em hml contém:
  ```js
  async function openCashSession({ pointId, openingAmountCents, idempotencyKey } = {}) {
    const id = String(pointId || "").trim();
    requireId(id, "Ponto de caixa");
    const payload = await privateWrite(
      "/v1/finance/cash-sessions",
      { point_id: id, opening_amount_cents: wireCents(openingAmountCents, "opening_amount_cents") },
      idempotencyHeaders(idempotencyKey),
    );
  ```
- Prova de que o `point_id` chegou ao servidor: na abertura seguinte, o próprio modal marcou `DEMO-38a837ca Caixa — caixa já aberto` e liberou o outro ponto. Se o `point_id` não tivesse sido enviado, a sessão não ocuparia o ponto.

### Passo 3 — zero aceito e negativo recusado: **PASSOU com ressalva de mensagem**

- `0` → `POST /v1/finance/cash-sessions` **201** (291 ms); linha `Aberta | R$ 0,00`; fechamento com contado `0` → `R$ 0,00 (Sem diferença)`.
- `-100` → **nenhuma requisição**; mensagem `Valor inválido: utilize apenas números, vírgula e ponto.` e `aria-invalid="true"` no campo.
- **Ressalva:** a mensagem do negativo não diz que o problema é o sinal; parece erro de digitação. O guia promete “valores negativos são rejeitados”, mas a tela não explica o motivo.

### Passo 4 — ponto sem empresa (`CASH_POINT_COMPANY_REQUIRED`): **NÃO PROVADO PELA UI**

- O cliente filtra os pontos por `point.company_id === user.companyId && point.status === "active"` (`CashDialogs.jsx`); o ponto `legacy` do tenant (`company_id NULL`) nunca é oferecido. Logo, a mensagem é **estruturalmente inalcançável pela tela**.
- O comportamento do servidor (409 `CASH_POINT_COMPANY_REQUIRED`) foi provado na auditoria de 06/12 por chamada direta na mesma sessão; **não foi reproduzido neste reteste**.

### Passo 5 — abrir de novo no mesmo ponto: **PASSOU (opção desabilitada)**

- Com a sessão de `250,75` aberta no ponto DEMO, o modal exibiu `DEMO-38a837ca Caixa (demo-38a837ca) — caixa já aberto` com a opção **desabilitada** e “Abrir sessão” desabilitado até escolher outro ponto.
- O 409 `CASH_SESSION_ALREADY_OPEN` **não é alcançável pela UI** nesse caminho; a guarda visual substitui a mensagem.
- Escolher outro ponto (legacy) abriu **201** e **encerrou automaticamente** a sessão anterior: `11:40` fechada às `11:41`, contado = esperado = `R$ 250,75`, diferença zero, com a observação de fecho “Sessão encerrada automaticamente na troca de ponto”. O comportamento está no contrato v2; a ressalva é de UX (seção 5).

### Passo 6 — duplo clique não duplica: **PASSOU**

- Dois cliques síncronos no botão “Abrir sessão” (mesmo tick): contador de POSTs foi de 3 para **4**; **um único** `POST` com **201**. A guarda `submitting.current` funciona.

### Passo 7 — estados do modal: **PARCIAL**

| Estado | Resultado |
| --- | --- |
| Carregando | `role="status"` “Consultando pontos de caixa…”, opções e envio desabilitados até resolver (~150–290 ms) — **provado** |
| Vazio (empresa sem ponto ativo) | Código renderiza “Nenhum ponto de caixa ativo nesta empresa.”, mas a empresa de teste tem 2 pontos ativos — **não provado** |
| Erro de consulta | Código renderiza `role="alert"` “Não foi possível consultar os pontos e as sessões. Reabra o formulário para tentar novamente.”; não foi possível derrubar a rede com segurança — **não provado** |
| Vazio da lista | Filtro “Abertas” sem sessão: “Nenhuma sessão de caixa para os filtros escolhidos.” — **provado** |
| Validação vazio | “Introduza um valor.” + `aria-invalid` — **provado** |
| Validação texto | “abc” → “Valor inválido: utilize apenas números, vírgula e ponto.” — **provado** |
| Sucesso | Toast + lista + detalhe — **provado** |
| Teclado | `Esc` fecha o modal e devolve o foco a “Abrir caixa” — **provado** |

---

## 3. Dados criados no teste (mantidos em hml)

Sessões de caixa em 06/12/2026, usuário Ronaldo Davi, empresa Amparius Funerária Homologação: `11:40` R$ 250,75 (fechada), `11:41` R$ 10,00 (fechada na troca de ponto), `11:42` R$ 0,00 (fechada), `11:44` R$ 50,00 (fechada). Nenhum dado apagado.

---

## 4. Números observados

| Ação | Requisições | Tempo | Payload |
| --- | --- | --- | --- |
| Abrir modal | 2 (pontos + sessões abertas) | 152 ms / 291 ms | 790 B / 313 B |
| Abrir sessão (> 0 e 0) | 1 POST | 343 ms / 291 ms | ~740 B de resposta |
| Lista “Todas” (10 linhas) | 1 GET | 173 ms | 5.639 B |
| Login | 4 GET/POST | 448 ms (login) + 130–280 ms | — |

Nenhum 429, nenhum erro 5xx e nenhuma mensagem de console durante o reteste. O único 401 foi uma chamada minha sem cabeçalho de autorização, para inspecionar a API.

---

## 5. Ressalvas e achados novos (não bloqueiam o achado crítico)

1. **MÉDIO — troca de ponto encerra a sessão anterior sem aviso prévio.** O modal só diz “Só pode existir uma caixa aberta por utilizador”; não avisa que escolher outro ponto fecha a sessão atual com contado = esperado (diferença zero). Um operador pode fechar o caixa sem conferir a gaveta. Contrato v2 manda fechar assim; falta o aviso/confirmação na UI.
2. **MÉDIO — pt-PT permanece no web.** Bundles `/dist/pt-PT-*.js`; rótulos “Prestações”, “A abrir…”, “Introduza”, “Registar movimento”, “Terminar sessão” (pt-BR: “Parcelas”, “Abrindo…”, “Informe”, “Registrar”, “Sair”).
3. **BAIXO/MÉDIO — lista “Todas” ordenada do mais antigo para o mais novo.** Com 11 sessões, a página 1 mostrou de 29/11 a 11:42 (10 linhas) e a sessão atual (11:44) só apareceu na página 2. Para o caixa, o esperado é a mais recente primeiro.
4. **BAIXO — o detalhe da sessão não mostra o ponto de caixa.** Mostra operador, abertura, movimentos e totais; não mostra “DEMO-38a837ca Caixa”. O operador não consegue conferir em que ponto a sessão foi aberta.
5. **BAIXO — guia do usuário divergente da tela.** `docs/userguide/erp-financeiro-caixa-abrir.md` promete o botão “Ver sessões abertas” quando a API responde `CASH_SESSION_ALREADY_OPEN` e o texto “Abrindo…”. Na tela, o ponto ocupado é desabilitado (o 409 não chega) e o texto é “A abrir…”.
6. **BAIXO — recarregar a página derruba a sessão para o login.** Observado ao recarregar durante o teste; o refresh token fica em `sessionStorage` e o access token em memória.

---

## 6. Não testado ou não provado

- Ponto sem empresa pela UI (inalcançável por construção; servidor provado só na auditoria anterior).
- Estado vazio do modal (empresa sem ponto ativo) e estado de erro da consulta de pontos.
- Isolamento de pontos entre empresas (uma única empresa ativa na conta).
- 429 e recuperação após `Retry-After` pela UI (não exercitado neste reteste).
- Aprovação acima do teto, baixa, settlement e histórico (fora do escopo deste reteste; seguem abertos na auditoria de 06/12).
