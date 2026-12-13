# Parecer de homologação — sessão entre abas (S3hQIh2c) em hml

- **Data:** 2026-12-13
- **Ambiente:** https://hml.amparius.com (único ambiente acessado)
- **No ar, conforme briefing e conferido na página:** web entry `app-6DLAOP4R.js` (`app.previous` = `E4AP6IAN`); clássico `/auth-session.js` **18.896 B**, SHA-256 `de40774f…3af5`; API `61d3e96` (18100); Caddy `fcb3bbde`; catálogo de ajuda índice **36**, **34 páginas**.
- **Usuário:** `ronaldo@amparius.com` (owner do tenant Amparius Funerária Homologação), duas empresas: Matriz `01a22c81…124c` e Filial `01a251b9…8226`.
- **Método:** navegador real (Chrome do agente), duas abas reais abertas a partir da primeira (herdam `sessionStorage`), mais uma terceira aba aberta do zero para os cenários de login/saída; rede e console instrumentados na página (`fetch`/`XHR` e `console.*`).
- **Evidências:** 15 prints em `docs/qa/evidencias/s3hqih2c-6DLAOP4R/`.
- **Dados de teste criados (não apagar):** sessão de caixa `01a27074-58d7-7a70-99c4-3630f5ecac5c` (ponto "Caixa legado"), abertura R$ 100,00, movimento de entrada R$ 45,00 ("QA S3hQIh2c venda de flores"), fechamento pedido com contado R$ 140,00 (diferença −R$ 5,00) e pedido de aprovação `01a27076-5f44-76ea-808a-aa690589a62f`, pendente.

## Veredito

**APROVADO COM RESSALVAS.** Os sete itens do briefing foram exercitados em hml e o comportamento central da fatia — duas abas, uma renovação, nenhuma cai — está **provado**. Nenhuma ressalva é bloqueante para o fechamento de S3hQIh2c; duas merecem cartão (aba nova digitada continua pedindo login; ausência de aviso nas outras abas quando o Sair de uma encerra a sessão) e uma é de performance a investigar (picos de 11–16 s no detalhe da sessão de caixa, com a lista entrando em estado de erro no mesmo intervalo).

## Achados de teste

### 1) Duas abas reais: renovação coordenada, sem queda — **provado**

- Aba B aberta com `window.open` a partir da aba A: herdou a sessão, entrou direto na home, sem senha (print 01). As duas com o mesmo `refreshToken` em `sessionStorage`.
- Token do login: `iat` 14:26:06, `exp` 14:36:06 (TTL 600 s); renovação preventiva programada para `exp − 120 s`.
- **Às 14:34:06 a aba B fez `POST /v1/auth/refresh` → 200 em 283 ms** e recebeu token novo (`exp` 14:44:07). A **aba A não fez POST algum** e passou a usar o token novo (mesmo `iat`/`exp`) — adotou pelo canal (print 02).
- **Segunda renovação às 14:47:54, também na aba B: `POST /v1/auth/refresh` → 200 em 890 ms**, token novo (`exp` 14:57:55). De novo, **0 POST na aba A**. Duas voltas completas de TTL sem colisão e sem queda.
- Nenhuma das duas exibiu "Sessão expirada" nem `REFRESH_REUSE_DETECTED`; as duas seguiram operando (a aba B navegou por Financeiro, Caixa e Aprovações depois disso).
- **`409 REFRESH_RACE` na rede:** não ocorreu colisão nas duas abas durante o teste — a coordenação evitou a corrida, que é o desfecho desejado. O 409 foi visto uma única vez, **antes do login**, ao reabrir o navegador com um refresh token de sessão anterior: `POST /v1/auth/refresh → 409`, a tela mostrou **"Sessão expirada. Entre novamente."** (aba única, sem par em 3 s) e o login seguiu normalmente. É o comportamento descrito no contrato para colisão sem par; não foi possível provocar a colisão de propósito com as duas abas coordenadas.

### 2) Aba em background além da validade do access token — **provado**

- Aba A deixada em background às 14:39:07 com token válido até **14:49:04**, enquanto a aba B permaneceu ativa.
- Voltou-se à aba A às **14:51:07** (~12 min depois, com o token dela já expirado havia ~2 min): **continua na home, autenticada, sem tela de login e sem pedir senha** (print 14).
- O token que ela exibia ao voltar era o **renovado pela aba B às 14:47:55** (`iat` 14:47:55, `exp` 14:57:55): a aba adotou a renovação **pelo canal, em background**, e o log dela **não registra nenhum `POST /v1/auth/refresh`** — apenas os dois logins. Não houve throttling que quebrasse a adoção.

### 3) Login e saída propagam; sem erro técnico — **provado, com ressalva de UX**

- **Login em uma aba → as outras adotam sem senha.** Aba C aberta do zero (print 10 — tela de login, com A e B autenticadas), login feito nela e empresa Matriz escolhida: a aba B, que estava na **Filial**, passou sozinha para a **Matriz**, autenticada (print 11). Nenhuma senha pedida.
- **Repetido com uma 4ª aba** (aberta do zero, print 11a: a aba B então na Filial): login na aba nova com a Matriz → a aba B passou a "Amparius Funerária Homologação" (print 11), sem senha e sem reload manual. O cenário não é efeito de estado antigo.
- **Logout em uma aba → as outras voltam ao login.** "Sair" na aba B: B (print 12), C (print 13) e A voltaram à tela de login, com o e-mail preenchido e foco no e-mail; `sessionStorage` vazio nas três; **sem mensagem de erro técnico** e sem "Sessão expirada.".
- **Ressalva (baixa/média):** as abas encerradas pelo Sair de outra **não avisam** que a sessão foi encerrada em outra aba — apenas caem no login, como se fosse expiração. O guia diz "a saída vale para todas as abas"; uma linha neutra ("Sessão encerrada em outra aba") evitaria a impressão de queda inesperada.

### 4) Troca de empresa reflete nas outras abas — **provado**

- Troca para a Filial na aba B: seletor mudou, a aba recarregou o contexto e a fila de aprovações passou a mostrar pedidos da Filial (print 08).
- A aba A refletiu a mesma empresa (seletor "Amparius Filial Homologação") e recebeu o token novo da troca (`iat` 14:35:00), **sem POST próprio** (print 09).
- Sem indício de dados cruzados entre Matriz e Filial na tela após a troca.

### 5) Ajuda e guias — **provado**

- `GET /v1/help/index` (autenticado): **34 páginas**, `indexVersion` **36**.
- Página `erp-login` **versão 3**, e o "?" da tela de login abre `/#/ajuda/erp-login` com o cabeçalho "Entrar no ERP web — Versão 3 · 2026-12-13" e o texto "O navegador tem uma sessão só: entrar, trocar de empresa ou sair em uma aba vale para todas as abas do mesmo navegador…" (print 03).
- Página `client-web-navegacao-modulos` **versão 6**, com "A saída vale para todas as abas do mesmo navegador: as outras abas também voltam ao login. Do mesmo jeito, entrar ou trocar de empresa em uma aba vale para as demais."

### 6) Regressão do Caixa e fila — **provado, com achados de performance/UI**

- Caixa: "Abrir caixa" no ponto "Caixa legado", abertura R$ 100,00; movimento de entrada R$ 45,00 com motivo; detalhe recalculou **Esperado R$ 145,00**; "Fechar caixa" com contado R$ 140,00 mostrou a confirmação **"−R$ 5,00 (Faltou) … Contado: R$ 140,00 · Esperado: R$ 145,00"** (print 05) e criou **pedido de aprovação**, mantendo a sessão aberta até a decisão (print 06).
- Fila de Aprovações: o pedido aparece **Pendente**, com "Aprovar"/"Rejeitar" desabilitados e o texto "Você solicitou este pedido e não pode decidi-lo."; na Filial, a linha traz o selo **"Não decidível"** (print 07). Fluxo de quatro olhos intacto; nenhum erro 5xx.
- **Achado de performance (médio):** dois `GET /v1/finance/cash-sessions/{id}` mediram **15.781 ms** e **10.884 ms** no navegador; em seguida, a mesma rota respondeu em **172–285 ms** e a lista em 163–226 ms. Não reproduziu de forma estável: hipótese de contenção momentânea do servidor/consulta do detalhe, não do cliente. Vale olhar o log de latência da API.
- **Achado de UI (médio):** no mesmo intervalo, a lista de sessões entrou em **"Não foi possível carregar as sessões de caixa."** com "Tentar novamente", enquanto o detalhe carregou (print 04). A mensagem é compreensível e não vaza código técnico, mas o estado de erro surgiu no meio de um fluxo normal — precisa de causa (timeout do cliente? falha transitória da API?).
- **UI (baixo):** moeda com dois formatos na mesma tela — detalhe "R$ 45,00" e tabela "R$45,00"; textos truncados na coluna Ações ("Você solicitou este pedido e não p…", "…vinculado a outr…") e barra de rolagem horizontal na tabela de Aprovações em 1280 px.

### 7) Segredos e armazenamento — **provado**

- `refreshToken` **somente em `sessionStorage`** (`amparius.auth.refreshToken`), por aba. `localStorage` contém apenas `amparius.login.remembered-email`, `amparius.locale` e o marcador `amparius.auth.session.v1.signal` no formato `logout:…` (39 caracteres, **sem credencial**). Nenhuma chave com "token" no `localStorage`.
- Console: **0 mensagens** e **0 menções a token/Bearer/JWT** durante ~25 min de uso, incluindo a renovação e a troca de empresa.
- Clássico servido: `/auth-session.js` **18.896 bytes**, SHA-256 `de40774f…3af5`, com `BroadcastChannel` e `REFRESH_RACE` no código — igual ao declarado. `/app/auth-session.js` responde 200 (1.527 B, carregador).
- CSP presente e restritiva (`default-src 'none'; script-src 'self'; connect-src 'self'; form-action 'none'`), `cache-control: no-store`; **nenhuma violação de CSP** no console.

## Confirmação final (itens 1 e 2)

- **Duas voltas de renovação** (14:34:06 e 14:47:54), sempre 200 na aba ativa e **0 POST / 0 queda na aba parada**. Nenhum `409 REFRESH_RACE` entre as duas abas — a coordenação evitou a corrida.
- **Aba parada por ~12 min**, com o token expirado, voltou autenticada e já com o token renovado pela outra aba; sem re-login, sem requisição própria de refresh (print 14).
- Agregado da sessão de teste nas abas: **0 respostas 5xx**, **0 erros de console**, **0 violações de CSP**; o único 4xx relevante foi o 409 de abertura com token antigo (comportamento previsto) e os 401 causados pelos meus próprios testes de rota de ajuda sem cabeçalho.

## Correlação entre módulos

- **Caixa → Aprovações:** fechar com diferença criou o pedido `cash_close` na fila de aprovações, com empresa, solicitante, data/hora e valor corretos; a sessão permaneceu **aberta** até a decisão, como o guia promete. O pedido apareceu na fila da Matriz e a sessão de caixa ficou "Aguardando aprovação". **Provado.**
- **Caixa → Empresa ativa (Matriz/Filial):** a troca de empresa na aba B mudou o contexto e a fila passou a mostrar somente pedidos da Filial; a aba A refletiu a mesma empresa. **Provado.** Não vi dado da Matriz na visão da Filial.
- **Aprovações → Sessão entre abas:** a fila foi usada como tela de trabalho durante a renovação e a troca de empresa, sem perder estado nem cair para o login. **Provado.**
- **Aprovações → RBAC (quatro olhos):** o solicitante vê Aprovar/Rejeitar desabilitados com o motivo, e na Filial o selo "Não decidível". Não decidi o pedido com um segundo usuário nesta rodada (fora do escopo). **Parcialmente provado.**
- **Sessão → Ajuda:** o catálogo autenticado respondeu com as versões publicadas (índice 36) e a ajuda abriu pela rota pública do login. **Provado.**

## O que falta para o módulo ficar pronto

| # | Item | Severidade | Impacto | Bloqueante? |
|---|---|---|---|---|
| 1 | Aba aberta do zero (digitando a URL/por favorito) mostra a tela de login enquanto as outras abas seguem autenticadas, sem explicação; o guia afirma "O navegador tem uma sessão só" | média | O usuário acha que perdeu a sessão e pode iniciar outra sem entender; contraria a expectativa criada pelo guia | não |
| 2 | Sair em uma aba não informa as demais ("sessão encerrada em outra aba"); elas apenas caem no login | média/baixa | Sensação de queda inesperada; suporte desnecessário | não |
| 3 | Picos de 11–16 s no detalhe da sessão de caixa e lista em estado de erro no mesmo intervalo | média | Conferência de caixa trava; o operador pode repetir ação | não (mas investigar antes de escalar volume) |
| 4 | Falta evento/métrica `refresh_race` (já apontado no parecer da API) | baixa | Não se mede se a coordenação está funcionando em produção | não |
| 5 | Moeda em dois formatos e textos truncados na fila de aprovações | baixa | Legibilidade/consistência | não |
| 6 | HOME a 15 B do teto de bundle (já em cartão) | baixa | Próxima fatia do shell não cabe sem rever teto | não |
| 7 | `expire()` não propaga a saída às outras abas (já em cartão) | baixa | Aba expirada só descobre no próximo uso | não |

Inferências (sem prova nesta rodada, tratadas como hipótese): o pico de latência do detalhe da sessão pode ser consulta pesada de "baixas em dinheiro" ou contenção no host único de hml; não medi o servidor.

## Gaps e atualizações de documentação

- **GAP (documento x tela) — médio.** `docs/userguide/erp-login.md` (v3): "O navegador tem uma sessão só: entrar, trocar de empresa ou sair em uma aba vale para todas as abas do mesmo navegador." Na tela, uma **aba nova aberta do zero** pede login enquanto as abas existentes seguem logadas (print 10). O contrato (`auth-login-v1.md`, "Uma origem, uma sessão") diz que o `sessionStorage` por aba é só transporte; a ADR 0048 registra que ele é "copiado ao abrir a segunda aba". Ação sugerida: **corrigir o documento** com uma nota ("abas abertas a partir da aba logada herdam a sessão; uma aba nova digitada pede login") **ou corrigir o código** para a aba nova adotar a sessão vigente — decisão do Líder.
- **DOC AUSENTE (baixo).** O comportamento de "Sair encerra a sessão das outras abas sem aviso" não está descrito como estado de tela no guia de navegação, que só lista a ação Sair. Ação: acrescentar o estado "sessão encerrada em outra aba" ao guia, se o código passar a avisar.
- **DOC AUSENTE (baixo).** `docs/userguide/erp-financeiro-aprovacoes.md` descreve os botões desabilitados e o motivo em texto, mas não menciona o **selo "Não decidível"** que a fila mostra junto da linha (visto na Filial, print 07). Ação: acrescentar o selo à tabela de estados do guia.
- **DOC DESATUALIZADA:** nenhuma encontrada nos itens desta fatia. Contrato, ADR 0048, guias v3/v6, `index-version.txt` 36 e o runbook §7.17 conferem com o que está no ar (incluindo o hash e os bytes de `/auth-session.js`).
- **Observação de operação (baixa).** O runbook §7.17 registra a ordem web → API → Caddy; a API no ar (`61d3e96`) é de documentação — a regra do 409 veio em `3e9f284`. O texto explica, mas vale uma linha explícita "o binário em execução contém `3e9f284`" para quem for auditar depois.

## NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** o GAP "aba nova digitada pede login" deve ser tratado **no código** (aba nova adota a sessão vigente pelo canal) ou **no documento** (nota no `erp-login` explicando que só abas abertas a partir da aba logada herdam a sessão)? **Default:** corrigir o documento agora e abrir cartão baixo para avaliar adoção automática na próxima fatia de sessão.
- **NEEDS EVIDENCE (Frontend/Backend):** causa dos picos de **11–16 s** no `GET /v1/finance/cash-sessions/{id}` e do estado de erro da lista no mesmo intervalo (13/12/2026, ~14:30–14:31). Preciso dos traceIds/latências da API `61d3e96` naquele minuto; sem isso, a hipótese fica "contenção momentânea no host único", não comprovada.
- **NEEDS EVIDENCE (Frontend):** confirmar se o texto da coluna Ações da fila ("Você solicitou este pedido e não pode decidi-lo." / "Não decidível") deve quebrar linha em vez de truncar em 1280 px; hoje há rolagem horizontal.

## Não testado ou não provado

- **409 `REFRESH_RACE` entre duas abas coordenadas**: não houve colisão para observar (é o resultado desejado, mas não é prova do ramo 409 na UI). O 409 foi visto só na abertura com token antigo, sem par.
- **Fallback sem `BroadcastChannel`** (Safari < 15.4, marcador em storage): não exercitado; o Chrome tem o canal.
- **N > 2 abas concorrentes** e corrida entre dispositivos distintos: não testado.
- **Throttling severo de aba em background** (suspensão por horas) e retomada após suspensão do sistema: não provado; a espera do item 2 foi de ~12 min.
- **Deriva de relógio** entre API e Postgres: não medida.
- **Permissões** de um segundo usuário decidindo o pedido de caixa criado: fora do escopo desta fatia (já coberto em testes anteriores); o pedido ficou pendente, não foi aprovado nem rejeitado.
