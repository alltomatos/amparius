# Parecer QA — hml web `53d5cfe` (PR #251: Financeiro em es-419)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** `53d5cfe` (PR #251, cartão **8X6wsx36**); entry servido
  **`app-35NS3Z2M.js`**; API informada `c92bf2d` (sem mudança).
- **Data:** 10/12/2026. Nada foi alterado no repositório; este parecer é o
  único artefato (não versionado).
- **Método:** navegador real, com a preferência salva em es-419 (owner e
  aprovador) e depois em pt-BR. Nenhum texto foi inferido do código: os rótulos
  abaixo foram lidos da tela. Dados de teste criados estão no item 8.

## Veredito: **APROVADO COM RESSALVAS**

Os três pontos do cartão estão **corrigidos e observados**: o diálogo Abrir
caja está em espanhol (incluindo o sufixo “caja ya abierta”), a fila de
Aprobaciones está traduzida (título, aba, filtros, status, ações, vazio e
detalhe) e não encontrei texto de UI em português nas telas testadas em es-419.
A autoaprovação está bloqueada com a mensagem correta, a confirmação aprova e
dá feedback, e a volta a pt-BR devolve os textos em português. As ressalvas são
de fluxo/UX **fora do escopo desta tradução** (item 4).

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | entry `dist/app-35NS3Z2M.js` |
| `/auth-session.js` | 15.377 B, sha256 `19e85e38…9ddedefdc` (inalterado) |
| Diff do commit | 5 arquivos, +416/−81: `ApprovalQueue.jsx`, `CashDialogs.jsx`, `finance.pt-BR.json`, `finance.es-419.json` e 1 teste. Sem contrato/API/CSP. |

## 2. Cenários

| # | Cenário | Resultado |
|---|---|---|
| 1 | Abrir caja em es-419 | **APROVADO** |
| 2 | Aprobaciones em es-419 (fila, filtros, vazio) | **APROVADO** |
| 3 | Autoaprovação bloqueada | **APROVADO** |
| 4 | Confirmação de aprovação | **APROVADO** |
| 5 | Detalhe | **APROVADO** (Diferencia observado em fechamento de caixa) |
| 6 | Volta a pt-BR | **APROVADO** |
| 7 | Saúde (CSP/console/5xx) | **APROVADO** na passagem instrumentada |
| Extra | `oVaoNoEO` (F5 restaura o aviso) | **RESOLVIDO** |

### 2.1 Cenário 1 — Abrir caja — APROVADO

Em es-419, Financeiro → Caja/sesiones → “Abrir caja”:

- Título **“Abrir caja”**; rótulo **“Punto de caja”**; placeholder
  **“Seleccione un punto”**.
- Opção ocupada: **“DEMO-38a837ca Caixa (demo-38a837ca) — caja ya abierta”**
  (a opção fica desabilitada).
- **“Importe de apertura (R$)”**, botões **“Cancelar”**, **“Abrir sesión”**,
  **“Cerrar”**; ajuda “El importe de apertura… Solo puede haber una caja
  abierta por usuario.”
- Nenhum texto de UI em português dentro do diálogo. (Nomes de ponto/empresa,
  como “Caixa legado”, são dados, não rótulos.)

### 2.2 Cenário 2 — Aprobaciones — APROVADO

Aba **“Aprobaciones”**; título **“Aprobaciones financieras”**.

- Filtros: **“Estado”** (Pendientes, Aprobados, Rechazados, Todos) e
  **“Tipo”** (Todos los tipos, Baja por pagar, Cierre de caja, Lote de caja),
  além de **“Ver de todas las empresas”**.
- Tabela: **Tipo, Valor, Empresa, Solicitud, Estado, Acciones**; linha com
  **“Pendiente”**, **“Ver detalle”**, **“Aprobar”**, **“Rechazar”**.
- Vazio: com a empresa Filial (sem pedidos) apareceu **“Ninguna solicitud
  pendiente.”**; com filtro sem resultado apareceu **“Ninguna solicitud
  coincide con los filtros actuales.”** + **“Limpiar filtros”**.
- Nenhum rótulo em português encontrado na tela em es-419 (checagem por termos
  como Aprovações/Pendente/Ver detalhe/Aprovar/Nenhum pedido/Solicitação).

### 2.3 Cenário 3 — Autoaprovação — APROVADO

Pedido do próprio owner na fila:

- Mensagem visível: **“Usted presentó esta solicitud y no puede decidirla.”**
- Os botões “Aprobar”/“Rechazar” têm `aria-disabled="true"`; o clique não abriu
  diálogo nem disparou decisão. Observação: usam `aria-disabled`, não o
  atributo nativo `disabled`; funcionalmente bloqueado.
- No detalhe do próprio pedido, a mesma mensagem e o “Aprobar” também
  `aria-disabled`.

### 2.4 Cenário 4 — Confirmação — APROVADO

Com o usuário aprovador (segundo usuário), pedido do owner:

- Diálogo: **“Aprobar solicitud”**, **“La baja deberá repetirse manualmente.”**,
  **“Motivo (opcional)”**, **“Cancelar”**, **“Confirmar aprobación”**.
- **Cancelar:** diálogo fecha, pedido continua pendente (8 → 8) e sem feedback.
- **Confirmar aprovação:** “Enviando…” → **“Solicitud aprobada.”**; a fila caiu
  de 8 para 7 pendentes. Decisão real registrada (200).
- Nenhum texto de português no diálogo em es-419.

### 2.5 Cenário 5 — Detalhe — APROVADO

**Baixa a pagar:** “Solicitud de aprobación”, “Pendiente”, Tipo/Valor/Empresa/
Referencia, **“Solicitado por”**, **“Solicitado el”**, **“Volver a la cola”**,
**“Ir a Cuotas”**, “Aprobar/Rechazar” e a nota de autoaprovação.

**Fechamento de caixa** (pedido criado no teste, ver item 4): além dos campos
acima, **“Esperado” R$ 100,00**, **“Contado” R$ 90,00**, **“Diferencia”
−R$ 10,00**. Nesse tipo não há “Ir a Cuotas” (ação específica); o botão
“Volver a la cola” está presente. A lista também mostra
**“Diferencia: -R$ 10,00”** na linha.

### 2.6 Cenário 6 — Volta a pt-BR — APROVADO

Com a preferência em pt-BR:

- Aba **“Aprovações”**, título **“Aprovações financeiras”**, filtros
  **“Status/Tipo”** (Pendentes, Aprovados, Rejeitados, Todos), tabela
  **Tipo/Valor/Empresa/Solicitação/Status/Ações**, **“Ver detalhe”**,
  **“Aprovar”**, **“Rejeitar”**.
- Autoaprovação: **“Você solicitou este pedido e não pode decidi-lo.”**
- Abrir caixa: **“Ponto de caixa”**, **“Selecione um ponto”**,
  **“— caixa já aberto”**, “Valor de abertura (R$)”, “Cancelar”, “Abrir sessão”,
  “Fechar”.
- Detalhe: **“Pedido de aprovação”**, “Solicitado por/em”, “Esperado/Contado/
  **Diferença**”, “Voltar para a fila” e, na baixa a pagar, **“Ir para
  Parcelas”**.
- Modal: **“Aprovar pedido”**, “A baixa deverá ser repetida manualmente.”,
  “Motivo (opcional)”, “Cancelar”, **“Confirmar aprovação”** (verificado com o
  aprovador em pt-BR; cancelado sem decidir).

### 2.7 Cenário 7 — Saúde — APROVADO (com limite de medição)

- **CSP:** header inalterado (`script-src 'self'`, sem inline) e **0 scripts
  inline** no `index.html`; na passagem instrumentada (Financeiro/Aprovações)
  **0 violações** de `securitypolicyviolation`.
- **Console/JS:** 0 erros e 0 rejeições nessa passagem; nenhuma página reportou
  erro JS.
- **HTTP:** nenhum 5xx. Falhas observadas: **409** no fechamento de caixa com
  diferença (ver item 4) e **401** de sessão na abertura do navegador; decisão
  de aprovação **200**; listas/cash **200/201**.

**P3 de formatação:** datas no padrão **dd/mm/aaaa, hh:mm** (ex.:
“10/12/2026, 06:34”) e moeda **R$ 10,00 / −R$ 10,00** também no es-419 —
como esperado para esta fatia (não é defeito do PR).

## 3. `oVaoNoEO` — F5 restaura o aviso — RESOLVIDO

Com `refreshToken` inválido no `sessionStorage` e F5 na rota do módulo
(`#/m/financeiro/aprovacoes?id=…`):

- boot fez **1 refresh → 401** e mostrou o login com **“Sessão expirada. Entre
  novamente.”**, e-mail pré-preenchido, URL `#/` e token removido;
- **sem** código cru (REFRESH_INVALID/REUSE/SESSION_CLOSED/UNAUTHENTICATED).

Ou seja, o reload **não deslogou em silêncio antes de restaurar o aviso**; o
comportamento do #249 está ativo neste build.

## 4. Achados e ressalvas (fora do escopo da tradução)

1. **MÉDIO — fechamento de caixa com diferença mostra erro genérico e cria
   pedido.** Com contado R$ 90,00 e esperado R$ 100,00, o `POST .../close`
   respondeu **409**, o pedido **“Cierre de caja … Diferencia −R$ 10,00”**
   apareceu pendente na fila, mas o diálogo mostrou **“No se pudo completar la
   operación. Vuelva a intentarlo.”** (texto em espanhol correto). O usuário
   pode retentar achando que nada aconteceu. O desenho de aprovação
   (`docs/design/fin-title-detail-settlement-screen.md`, § sobre
   `APPROVAL_REQUIRED`) prevê “Pedido de aprovação criado” com link para a
   fila; o caixa não segue esse padrão. Ação: decidir/ajustar o tratamento do
   409 no fechamento de caixa.
2. **BAIXO — “Solicitado por” mostra UUID.** Na fila e no detalhe aparece
   `01a22c81` (prefixo de id), não o nome de quem solicitou; a coluna
   “Solicitud” também exibe o mesmo prefixo. Dificulta identificar o
   solicitante. Ação: resolver nome/e-mail ou rotular o id.
3. **INFO — autoaprovação via `aria-disabled`, não `disabled`.** O bloqueio
   funciona (clique ignorado + mensagem), mas o botão continua focável; se a
   acessibilidade exigir, usar também `disabled`.
4. **INFO — dados em português.** Nomes de empresa/ponto (“Amparius Funerária
   Homologação”, “Caixa legado”) permanecem como dados; não são rótulos de UI.

## 5. O que falta para o módulo ficar pronto

1. **Tratamento do 409 de aprovação no caixa** — **MÉDIO** para o fluxo de
   caixa: informar que o pedido foi criado e levar à fila, em vez de erro
   genérico. Impacto: operador pode repetir o fechamento e gerar confusão.
2. **Identificação do solicitante** — **BAIXO**: mostrar nome/e-mail em vez do
   UUID na fila/detalhe.
3. **Cobertura de estados de erro** — ainda não testados em hml: 403 sem
   permissão na rota, offline, 429, 404 de pedido, erro de carga com “Tentar de
   novo”. O código tem textos para todos; falta prova de tela.
4. **Decisão de fechamento de caixa por outro usuário** — o aprovador de teste
   tem `finance:approve_payment`, mas não decide `cash_close` (“Você não pode
   decidir este pedido.”). Se o fluxo de caixa exigir segundo usuário com essa
   permissão, falta um perfil/grupo de teste com `finance:approve_cash`.

## 6. Gaps e atualizações de documentação

1. **DOC OK — i18n do Financeiro:** o desenho
   `docs/design/fin-approval-queue-screen.md` descreve a fila e os estados;
   os rótulos observados correspondem. Nada a corrigir nesta fatia.
2. **DOC x COMPORTAMENTO — 409 do caixa:** o desenho de baixa
   (`fin-title-detail-settlement-screen.md`) prevê mensagem de “pedido criado”
   com link para a fila; no caixa o 409 cai no genérico. Ação: corrigir o
   código do caixa ou registrar que o caixa tem tratamento próprio — decisão do
   produto/engenharia.
3. **DOC AUSENTE (baixa):** o guia do usuário é pt-BR; não há versão em es-419
   documentada, embora a UI agora ofereça o fluxo traduzido. Ação:
   Documentação/Userguide avaliar versão/nota em espanhol.

## 7. Não testado ou não provado

- **Rejeitar** com confirmação (modal de rejeição, feedback “Solicitud
  rechazada.”) — não executado; só o botão “Rechazar” foi observado.
- **Decisão de `cash_close` por outro usuário** — o aprovador de teste não tem
  permissão; só a mensagem “Você não pode decidir este pedido.” foi vista.
- **Estados de erro** offline/403/429/404 e “Tentar de novo”.
- **Paginação** da fila e ordenação; **filtros Aprovados/Rejeitados** com dados.
- **CSP/console durante o boot** e nas telas de caixa em es (listener contínuo
  só na passagem final em pt). No restante, ausência de report da página.
- **Comparação pixel a pixel** de layout/responsividade.

## 8. Dados de teste criados (sem apagar)

- Sessão de caixa **aberta** no ponto “Caixa legado (legacy)”, abertura
  R$ 100,00 (não fechada; o fechamento com R$ 90,00 gerou pedido).
- Pedido de aprovação **“Cierre de caixa”** pendente, do owner, diferença
  −R$ 10,00.
- Um pedido de **“Baixa a pagar”** do owner foi **aprovado** pelo usuário
  aprovador (decisão real).
- Preferências devolvidas: owner em **pt-BR** e empresa Matriz; aprovador em
  **pt-BR** (era es-419 antes do teste).

## 9. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** o 409 de fechamento de caixa deve seguir o padrão da
  baixa (“pedido criado” + link) ou o caixa tem tratamento próprio?
  `Default:` tratar como achado médio de UX e abrir item para o time do
  Financeiro; não bloqueia o PR #251.
- **NEEDS EVIDENCE (Líder):** se for necessário provar decisão de `cash_close`
  por segundo usuário, indicar/criar um grupo de teste com
  `finance:approve_cash`; hoje o aprovador existente não decide esse tipo.
- **NEEDS INPUT (Líder):** manter “Solicitado por” como UUID? `Default:`
  registrar como baixo e resolver nome/e-mail em fatia própria.

**Conclusão:** o PR #251 cumpre a tradução pedida em es-419 (Abrir caja e
Aprobaciones), mantém o pt-BR e resolve `oVaoNoEO` no caminho testado. As
ressalvas são de fluxo/identificação fora da tradução. Nada foi mesclado,
publicado ou alterado no repositório.
