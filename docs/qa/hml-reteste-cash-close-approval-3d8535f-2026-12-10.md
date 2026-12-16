# Reteste em hml — pedido de aprovação ao fechar caixa com diferença

- **Data:** 10/12/2026
- **Ambiente:** https://hml.amparius.com (somente hml)
- **Web:** 3d8535f (PR #252, cartão k1vPQQ4I) — entry servido `app-7KPCM3RC.js` (HTTP 200, conferido no HTML)
- **API:** c92bf2d (conforme o briefing; commit de teste, sem endpoint de versão em hml — ver "Não provado")
- **Conta usada:** ronaldo@amparius.com (Funerária Homologação) + aprovador.homolog0612@example.com (segundo usuário)
- **Browser:** sessão do navegador do bot, instrumentação de `fetch`/`window` via página (sem alterar código)
- **Documento:** parecer local, sem commit

## Veredito

**APROVADO COM RESSALVAS** para a fatia entregue (mostrar o pedido de aprovação no fechamento com diferença). Os textos, a diferença, o link com `?id=` e o POST único de 409 funcionam em pt-BR e es-419, sem alerta de erro nem erro de página.

O módulo de caixa, porém, **não está pronto**: o fluxo não fecha depois da aprovação (o web nunca reenvia o `approval_id`), repetir o fechamento cria um segundo pedido para a mesma sessão, e o link "Ir para Aprovações" abre a fila atrás do modal aberto. Detalhes em "O que falta para o módulo ficar pronto".

**Classificação para o #252:** aprovado com ressalvas. A duplicidade por repetição é defeito P3 já aberto (cartão cWXELng0, deduplicação no servidor com o Engenheiro Go) e **não** reprova este PR; a conclusão do fechamento após a aprovação é lacuna do web/módulo (item 1), também não atribuída a este diff.

### Veredito por cenário

| # | Cenário | Resultado |
| --- | --- | --- |
| 1 | Esperado R$ 100,00 / contado R$ 90,00 → passo, −R$ 10,00 (Faltou), link `?id=`, um POST 409, sem alerta | **Passou** (ressalva: o link deixa o modal aberto, item 3) |
| 2 | Fechar e reabrir o diálogo → formulário limpo | **Passou** |
| 3 | Mesmo fluxo em es-419 ("Solicitud de aprobación creada", "Faltante", "Ir a Aprobaciones") | **Passou** |
| 4 | Diferença dentro da tolerância segue 200 sem o novo passo | **Não provado** — tolerância = 0 em hml (R$ 0,01 já pede aprovação); não há rota de API nem tela para configurar (só SQL/seed, e não acessei o banco). O Líder confirmou que não bloqueia |
| 5 | 403 e 409 de idempotência seguem erro com campos preservados | **Não provado** pela UI (ações bloqueadas); equivalente provado com 413, campos preservados |
| 6 | Fila de Aprovações com um só pedido | **Passou** no fechamento único; **falhou** ao repetir o fechamento (dois pedidos) — P3 já aberto (cWXELng0), não reprova o #252 |
| 7 | CSP 0, sem 5xx/erro JS; regressão pt-BR/es-419 do Financeiro | Sem 5xx e sem erro de página; CSP não medido; regressão de textos **passou** nas telas exercitadas |

## Achados de teste

### 1. [ALTO] Fechamento não se conclui depois da aprovação; repetir cria novo pedido
- **Passos:** sessão de caixa com abertura R$ 100,00; fechar com R$ 90,00 → passo "Pedido de aprovação criado" (sessão 01a25f70-7221-7763-a2a4-c0b3f5fdbc74, pedido 07:12). Entrar como segundo usuário com `finance:approve_cash`, aprovar o pedido 07:14 (o vinculado) → "Pedido aprovado.".
- **Esperado (ADR 0058 §6.1 e contrato v2):** aprovado o pedido, o cliente repete o close com `approval_id` e recebe 200 com a sessão fechada.
- **Obtido:** a sessão continuou **Aberta**, sem contado nem diferença na tela. O web **não envia `approval_id`** no close (`web/staging/client-api.js`, `closeCashSession` envia só `counted_amount_cents` e `note`); ao repetir o fechamento com R$ 90,00, o servidor criou **outro** pedido (07:20) e a sessão seguiu aberta.
- **Evidência:** fila com 07:12 (pendente), 07:14 (aprovado), 07:20 (pendente) para a mesma sessão; detalhe da sessão sem qualquer indicação de aprovação. Só fechou quando informei R$ 100,00 (diferença zero, 200).
- **Impacto:** operador e aprovador não têm como concluir o fechamento com a diferença aprovada; o caixa fica aberto e a fila acumula pedidos inúteis.
- **Bloqueante para o módulo:** sim.

### 2. [ALTO] Repetir o fechamento duplica o pedido e deixa um pedido inutilizável
- **Passos:** na mesma sessão, fechar de novo com R$ 90,00 (novo diálogo, nova chave) → 409 cria o pedido 07:14; o pedido 07:12 continuou pendente. Aprovar o 07:12 (não vinculado) → "Não foi possível registrar a decisão. Tente de novo." (erro genérico, sem explicar que o pedido ficou obsoleto).
- **Obtido:** dois pedidos pendentes idênticos para a mesma sessão; o primeiro não pode ser decidido; o segundo fecha/consome o vínculo.
- **Observação:** o guia do usuário já admite "pode aparecer um segundo pedido na fila" — o comportamento está documentado, mas é operacionalmente ruim (aprovador vê dois pedidos iguais e um deles falha).
- **Classificação:** defeito **P3 já aberto** (cartão cWXELng0 — deduplicação no servidor com o Engenheiro Go). **Não reprova o #252**; reproduzido e documentado aqui (dois pedidos na fila para a mesma sessão).
- **Sugestão:** bloquear novo fechamento quando já existe pedido pendente para a sessão (UI) e/ou deduplicar por sessão no servidor; mensagem específica para pedido obsoleto.

### 3. [MÉDIO] "Ir para Aprovações" navega, mas o modal fica por cima
- **Passos:** no passo "Pedido de aprovação criado", clicar em "Ir para Aprovações".
- **Esperado (guia):** "abre a fila de aprovações já no pedido deste caixa".
- **Obtido:** a URL muda para `#/m/financeiro/aprovacoes?id=01a25f7e-...` e o detalhe do pedido carrega atrás, mas o modal **Fechar caixa** continua aberto em cima (print capturado), exigindo um "Fechar" manual.
- **Sugestão:** fechar o diálogo antes de navegar (ou navegar programaticamente com `onOpenChange(false)`).

### 4. [MÉDIO] Sessão com aprovação pendente não mostra o estado
- **Obtido:** lista e detalhe seguem "Aberta", "Esperado —", "Contado —", sem aviso de "aprovação pendente", sem link para o pedido e sem diferenciar de uma sessão recém-aberta. O botão "Fechar caixa" continua disponível, o que induz ao retry que duplica (item 2).
- **Sugestão:** expor `requires_approval`/`approval_id` no detalhe (a API os devolve) com link para a fila e bloquear o retry enquanto pendente.

### 5. [MÉDIO] Texto de confirmação da aprovação errado para fechamento de caixa
- **Obtido:** ao aprovar um `cash_close`, o diálogo diz "Aprovar pedido / **A baixa deverá ser repetida manualmente.**" (es-419: "La baja deberá repetirse manualmente."). Não há baixa nesse fluxo; é fechamento de caixa.
- **Fonte:** `finance.approvals.confirm_desc_approved` (pt-BR e es-419).
- **Sugestão:** texto por `kind` (fechamento de caixa: "O fechamento deverá ser concluído pelo operador" ou equivalente).

### 6. [MÉDIO] "Solicitado por" mostra UUID, não o nome
- **Obtido:** no detalhe do pedido, "Solicitado por 01a22c81"; na lista, a coluna "Solicitação" mostra "01a22c81" + data. O aprovador não identifica quem pediu (controle de quatro olhos).
- **Sugestão:** resolver o nome (Identity) como já se faz com `opened_by_name` no caixa.

### 7. [MÉDIO] Observação sem limite e 413 com mensagem genérica
- **Passos:** observação com 4.800 caracteres e contado R$ 90,00 → confirmar.
- **Obtido:** POST 413 (corpo vazio); a tela mostra "Não foi possível concluir a operação. Tente novamente."; campos preservados. Com 1.000 caracteres funcionou e gerou o pedido.
- **Sugestão:** `maxlength` compatível com o limite do servidor e mensagem específica ("observação muito longa").

### 8. [BAIXO] Passo de aprovação mantém o texto do formulário
- **Obtido:** acima de "Pedido de aprovação criado" continua "Informe o valor contado na gaveta…" e "Esperado nesta sessão: R$ 100,00", num estado sem campos e sem envio. Confunde (parece que falta preencher algo).
- **Sugestão:** trocar a descrição do cabeçalho conforme o passo.

### 9. [BAIXO] `details` do 409 vem com sessão zerada
- **Obtido:** corpo do 409 `CASH_TOLERANCE_EXCEEDED` trouxe `details` com `id: "00000000-…"` e `expected/counted/difference` nulos, embora o comentário e o teste do web digam que `details` traz a sessão pendente com a diferença. A tela acerta porque cai no cálculo local (`cashCloseApproval`), mas outro cliente que confie em `details` não tem dado.
- **Sugestão:** preencher `details` com a sessão pendente ou corrigir o contrato/comentário/teste.

## O que foi testado e passou

**Cenário 1 (pt-BR):** abertura R$ 100,00, contado R$ 90,00 → passo "Pedido de aprovação criado", "O fechamento com diferença de −R$ 10,00 (Faltou) ficou pendente de aprovação. A sessão continua aberta até a decisão.", link `#/m/financeiro/aprovacoes?id=01a25f70-f660-7aa2-84f3-84164192ceba`, **um** POST 409, sem `role=alert`, sem erro de JS. Sessão continuou aberta. (Os fechamentos seguintes mediram 110–283 ms no POST; ver Performance.)

**Cenário 2:** fechar o diálogo no passo de aprovação e reabrir → formulário limpo (contado e observação vazios, passo `form`).

**Cenário 3 (es-419):** mesmos passos → "Solicitud de aprobación creada", "−R$ 10,00 (Faltante)", "Ir a Aprobaciones", link com `?id=`, sem alerta/erro. Fechamento sem diferença (R$ 100,00) também em es-419: 200 e sessão fechada.

**Cenário 6 (pedido único):** um único fechamento gerou exatamente um pedido e ele apareceu na fila (pendente). O problema aparece só ao repetir o fechamento (item 2).

**Permissões (parcial):**
- Quem pediu vê "Aprovar/Rejeitar" desabilitados com "Você solicitou este pedido e não pode decidi-lo." (autoaprovação bloqueada).
- Segundo usuário sem `finance:write` vê "Abrir caixa" desabilitado e consegue decidir pedidos com `finance:approve_cash` (grupo criado pela UI "DEMO Aprovador Caixa 1012", com `finance:read` + `finance:approve_cash` na Empresa ativa; vínculo adicionado a aprovador.homolog0612).
- Fila em outra empresa (Filial) não mostra pedidos da Funerária ("Nenhum pedido pendente.").

**Entradas ruins (diálogo de fechamento):** vazio → "Informe um valor."; "-10,00" e "abc" → "Valor inválido: use apenas números, vírgula e ponto."; valor acima do limite → "Valor inválido: valor acima do limite."; nada foi enviado nesses casos.

**Duplo clique em "Confirmar fechamento":** um único POST (a segunda ativação é bloqueada pelo estado de salvamento).

**Foco/teclado:** foco vai para "Confirmar fechamento" no segundo passo e volta para o campo do valor ao "Voltar"; Esc fecha o modal sem enviar.

**Deep link:** `?id=` abre o pedido correto depois de fechar o modal.

**Correlação entre módulos:**
- Funciona: pedido criado no caixa aparece na fila de Aprovações; decisão registra "Pedido aprovado."; fila por empresa; autoaprovação e permissões.
- Quebrada: aprovação **não** fecha a sessão nem atualiza contado/diferença/relatório; sessão fechada com diferença zero deixa os pedidos pendentes órfãos; aprovar pedido já substituído dá erro genérico.
- Deveria existir e não existe: elo "pedido aprovado → fechar sessão com `approval_id`"; visualização do pedido a partir da sessão; histórico da decisão na sessão.

## Performance (medido no browser)

- Reload da tela de aprovações: TTFB 111 ms, DOMContentLoaded 938 ms, load 939 ms.
- 42 recursos, 12 chamadas `/v1/`, 93,8 KB transferidos; APIs entre 140 e 316 ms.
- POST de fechamento: 110–283 ms (409 e 200); nenhuma resposta 5xx observada; nenhum 429.
- Perceptível: a lista de caixa carrega 12 itens por página sem problema; a fila de aprovações exibiu 9 pedidos e não avaliei volume maior — sem lentidão percebida.

## O que falta para o módulo ficar pronto

Separado entre o que **observei na tela** e o que **infiro** (código/contrato); inferência sem evidência é hipótese.

| # | Falta | Severidade | Impacto na funerária/cemitério/floricultura | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Concluir o fechamento depois da aprovação (reenviar o `approval_id` no close) — **observado** que hoje não existe caminho | Crítico | Caixa com diferença aprovada **não fecha**; o operador fica com sessão aberta e o movimento não é conciliado | **Sim** |
| 2 | Impedir/deduplicar pedido repetido para a mesma sessão — **observado** (dois pedidos; um falha ao decidir) | Alto (P3 aberto, cWXELng0) | Aprovador vê pedidos iguais, aprova o errado e recebe erro; retrabalho e risco de fechar com número errado | Sim para o módulo; **não** para o #252 |
| 3 | Mostrar na sessão que existe aprovação pendente, com link para o pedido — **observado** que não há nada | Alto | Operador não sabe se o pedido foi criado/decidido e repete o fechamento, gerando a duplicidade | Não técnico, mas indispensável para operar |
| 4 | Fechar o modal ao clicar em "Ir para Aprovações" — **observado** | Médio | O link parece não funcionar; o pedido fica escondido atrás do modal | Não |
| 5 | Texto de confirmação da aprovação por tipo (hoje fala em "baixa") — **observado** | Médio | Aprovador lê instrução errada sobre o que acontece ao aprovar | Não |
| 6 | Mostrar o nome de quem pediu (hoje UUID) — **observado** | Médio | Controle de quatro olhos sem identificar o solicitante | Não |
| 7 | Limite e mensagem própria para observação longa (hoje 413 genérico) — **observado** | Médio | Usuário não entende por que falhou e repete; observação longa pode ser necessária em ocorrência | Não |
| 8 | Tolerância configurável (tela) ou valor explícito no guia — **observado** tolerância 0 (R$ 0,01 pede aprovação) | Médio (decisão de produto) | Toda diferença de centavos vira fila de aprovação; pode inviabilizar o balcão | Não (se a política for 0) |
| 9 | Rejeição: mostrar ao operador que foi rejeitado, o motivo e o que corrigir — **inferido** (não testei rejeição; o detalhe hoje não mostra decisão) | Médio | Operador não sabe por que a sessão continua aberta | Não |
| 10 | Foco/acessibilidade ao trocar para o passo de aprovação: o botão focado é removido — **inferido/hipótese**, não medi o foco depois da troca | Baixo | Leitor de tela/teclado pode ficar sem referência | Não |
| 11 | Guia do usuário descrever o pós-aprovação, a pendência na sessão e a tolerância — **observado** (guia para no pedido criado) | Baixo | Suporte e treinamento ficam sem o passo final | Não |
| 12 | Ajuda contextual em es-419 — **observado** que abre em pt-BR; contrato de i18n permite fallback hoje | Baixo | Usuário hispânico recebe ajuda em português | Não |

Dependências de outros módulos: Identity (nome do solicitante), tabela `finance.cash_tolerance` (sem cadastro/tela), relay/offline (fora desta rodada) e a permissão `finance:approve_cash` (já existe e foi exercitada).

## Gaps e atualizações de documentação

1. **GAP (código):** ADR 0058 §6.1 (linha 411) e `docs/contracts/finance-cash-sessions-v2.md` (linhas 69–71) dizem "aprovado, o cliente repete o close com `approval_id` e recebe 200". O web não implementa o reenvio. Ação: implementar no web (ou registrar a limitação e tirar a promessa do guia).
2. **DOC DESATUALIZADA/MÍDIA:** `docs/userguide/erp-financeiro-caixa-fechar.md` diz que "Ir para Aprovações" "abre a fila de aprovações já no pedido deste caixa"; na tela o modal fica por cima (item 3). Ação: corrigir a tela ou o texto.
3. **DOC AUSENTE:** o guia não diz o que fazer **depois** da aprovação (quem conclui, como) nem como o operador vê que existe pedido pendente; não cita `finance:approve_cash` nem o valor/configuração da tolerância. O ADR cobre; o guia do usuário não.
4. **DOC x CÓDIGO:** o comentário em `web/staging/app/src/modules/financeiro/cash.js` (e o teste em `client-api.test.mjs`) afirma que `details` traz a sessão pendente com a diferença; o corpo real traz sessão zerada (item 9). Ação: corrigir código ou comentário/teste.
5. **DOC (decisão de produto):** o guia documenta que repetir o fechamento pode criar um segundo pedido; a deduplicação está no P3 cWXELng0 (servidor, com o Engenheiro Go). Enquanto não for corrigido, o guia está correto ao avisar.
6. **i18n:** a ajuda contextual abre em pt-BR com a interface em es-419; o contrato `docs/contracts/i18n-v1.md` permite fallback pt-BR para ajuda — sem ação, apenas registro.

## Não testado ou não provado

- **Cenário 4 (diferença dentro da tolerância):** não testável em hml. Não há linha vigente em `finance.cash_tolerance` (tolerância = 0): uma diferença de **R$ 0,01** já gerou pedido de aprovação. Não há rota de API nem tela para configurar a tolerância (só SQL/seed); não acessei o banco por regra de escopo. O Líder confirmou que fica como "não provado" e não bloqueia.
- **403 `CASH_SESSION_NOT_OPENER` e 409 `IDEMPOTENCY_CONFLICT` pela UI:** não reproduzidos. A tela desabilita as ações de escrita para o segundo usuário sem `finance:write` ("Abrir caixa" desabilitado, observado) e, pelo código, desabilita "Fechar caixa" para quem não abriu — não forcei o caso. O 409 de idempotência exige chave repetida com conteúdo diferente, que o diálogo não permite (chave nova a cada abertura e troca em conflito). O caminho de erro com campos preservados foi provado com 413 (item 7).
- **Fluxo de rejeição:** não exercitado (apenas aprovação). Pelo código, rejeitar não fecha a sessão e o operador corrige a contagem — não verificado na tela, inclusive se a nota da decisão aparece para o operador.
- **CSP:** não há ferramenta de log de console/CSP nesta sessão; nenhum erro de página foi reportado em nenhuma ação e não houve 5xx, mas "CSP 0" não foi medido no carregamento.
- **Commit da API c92bf2d:** não verificável de fora (não há endpoint de versão; `/healthz` responde `{"status":"ok"}`). O comportamento observado bate com `cash_session_http.go` lido no repositório (somente leitura), mas o commit exato em execução não foi provado.
- **Duas abas:** ao abrir segunda aba e recarregar a primeira, a primeira caiu na tela de login enquanto a segunda seguiu autenticada. Pode ser rotação de refresh token (comportamento de segurança) ou regressão de restauração de sessão; não investiguei a fundo nem concluo causa. Fica como observação para o Líder decidir.
- **Relay/offline:** fora do escopo desta fatia; não testado.
- **Sessão expirada/refresh durante o fechamento:** não exercitado nesta rodada.

## Dados de teste deixados em hml

- Sessões de caixa de 10/12/2026 fechadas com diferença zero (07:22, 07:31) e a sessão 01a25f70-7221 fechada às 07:22; não apaguei nada.
- Pedidos `cash_close` pendentes na fila (todos de teste, mesma conta): 06:34 (pré-existente), 07:12, 07:20, 07:23 (R$ 10,00), 07:23 (R$ 0,01), 07:26 e 07:27; vários ficaram órfãos porque a sessão foi fechada depois. O 07:14 está aprovado.
- Grupo "DEMO Aprovador Caixa 1012" (`finance:read` + `finance:approve_cash`, Empresa ativa) criado pela UI e vinculado a aprovador.homolog0612; registrado em `D:\dados_hml_amparius.txt` sem segredos.
