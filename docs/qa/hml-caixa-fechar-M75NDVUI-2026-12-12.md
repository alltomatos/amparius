# Parecer de homologação — Caixa: fechar com o número confirmado

- **Ambiente:** https://hml.amparius.com (somente hml)
- **Data:** 12/12/2026, 18:32–18:55 (America/Fortaleza)
- **Artefatos publicados (conferidos na borda):** web entry `app-M75NDVUI.js`, `app.previous = 56CIMJDP`; API `0f5d624` na 18098; Caddy `b3f292e8`; schema 75; help `indexVersion 34`.
- **Escopo:** itens 1–6 do briefing do Líder para a fatia “Caixa: fechar com o número confirmado” (não é reteste da pK2PIlMh).
- **Contas usadas:** operador `ronaldo@amparius.com` (finance:write) e aprovador `aprovador.homolog0612@example.com` (finance:approve_cash), ambos na empresa **Amparius Funerária Homologação**. Nenhuma credencial é reproduzida neste parecer.
- **Evidências:** `docs/qa/evidencias/caixa-fechar-M75NDVUI-2026-12-12/` (12 prints).

## Veredito

**APROVADO COM RESSALVAS.**

Os seis itens do briefing foram exercitados em navegador autenticado. O defeito que reprovou a rodada anterior (pedido novo não aparecia após o 409) **não se reproduz**: após o 409 e nova contagem fora da tolerância, o detalhe passa a mostrar o pedido **novo** como “Aguardando aprovação”, sem “desatualizada”, com movimento e fechamento bloqueados, **sem reload manual**. A revalidação antes de exibir/enviar também funciona: a tela reapresenta a diferença nova e exige nova confirmação; só depois envia.

Ressalvas (não bloqueantes): na corrida entre a confirmação e o envio, a diferença confirmada (−R$ 20,00) divergiu da registrada (−R$ 10,00) e a tela **não** mostrou o recibo com os dois valores — mostrou um novo pedido com −R$ 10,00 (item 4); o texto de `cash_batch` não pôde ser provado (não há pedido desse tipo); a fila mostrou **8** “Não decidível”, não 9 como no briefing.

## Itens do briefing

### 1) Rede/artefatos — PROCEDE

- `GET /` = 200; entry `./dist/app-M75NDVUI.js` presente no HTML.
- `GET /client-api.js` = 200, **32.506 bytes**, sha256 `b160154a878a3b38bd822624b049aa3215d49345cf995d63260f2c49a046b406` (prefixo `b160154a`), idêntico ao publicado.
- 32 arquivos `/dist/*.js` observados em `performance`; amostra de 12 baixada: **todos 200 e `content-type` JavaScript**, incluindo `app-M75NDVUI.js` (16.132 B), `financeiro-*`, `AuthenticatedApp-*` e `help-panel-*`.
- Sem erro de JS/CSP/5xx atribuído à aplicação nas ações executadas. As únicas requisições com falha foram as esperadas: `POST /v1/finance/cash-sessions/{id}/close` → **409** (tolerância e aprovação) e um `401` de um fetch meu de diagnóstico em `/v1/help/index` sem token (artefato do teste, não da aplicação).

### 2) Ajuda com sessão — PROCEDE

- `GET /v1/help/index` **com sessão** = 200, `indexVersion 34`, **34 páginas**.
- `Fechar caixa com valor contado` — **versão 5** (2026-12-12), abre pelo “?” do modal de fechamento **e por F1** com o modal aberto; o texto descreve o estado `receipt` (“recibo que mostra a diferença confirmada e a diferença registrada”).
- `Aprovações: fila, detalhe e decisão` — **versão 6** (2026-12-12), abre pelo “?” da aba Aprovações; contém “Para fechamento de caixa, a sessão permanece aberta e quem abriu conclui o fechamento no Caixa após a aprovação”.
- Prints: `12-ajuda-v5-modal-fechar.png`, `10-ajuda-v6-aprovacoes.png`.

### 3) Item que falhava (409 → pedido novo) — PROCEDE

Sequência executada na sessão `01a26c2f-053d-7fd5-84ab-e9a1d51cbce5` (abertura R$ 100,00; entradas R$ 300,00; saídas R$ 50,00):

1. Fechamento com contado R$ 100,00 e esperado R$ 350,00 → pedido `-R$ 250,00` criado.
2. Aprovador decide em outra aba (nota “Diferenca conferida com o comprovante - homolog”); detalhe do operador passa a “Aprovação concedida” com **Concluir fechamento**.
3. Esperado alterado por movimento em outra aba (R$ 400,00).
4. “Concluir fechamento” → a tela relê o esperado, reapresenta −R$ 300,00 e pede nova confirmação; ao confirmar, o `POST .../close` responde **409** (`APPROVAL_NOT_GRANTED`).
5. Nova contagem R$ 100,00 (fora da tolerância) → novo pedido `-R$ 300,00`.
6. Ao fechar o diálogo, **sem reload**, o detalhe mostra **“Aguardando aprovação”** com diferença −R$ 300,00, **sem** “desatualizada”; “Registrar movimento” fica desabilitado e o botão de fechamento some. A lista mostra “Aberta Com aprovação”.
7. Regressão do caminho feliz: aprovado o pedido −R$ 300,00, “Concluir fechamento” fechou a sessão (Fechada em 18:45; contado R$ 100,00; diferença −R$ 300,00; nota da decisão preservada).

Prints: `05-aprovacao-concedida-concluir.png`, `06-concluir-reapresenta-diff-300.png`, `07-detalhe-aguardando-aprovacao.png`, `08-sessao-fechada-diff-300.png`.

### 4) Confirmação e corrida — PROCEDE na revalidação; recibo não alcançado

- Sessão aberta com abertura R$ 100,00 e entrada R$ 200,00 (esperado R$ 300,00). Fechamento com contado R$ 100,00 → confirmação “Esperado R$ 300,00 · diferença −R$ 200,00”.
- Com o diálogo aberto, movimento de +R$ 50,00 em outra aba (esperado R$ 350,00).
- “Confirmar fechamento” **não envia**: relê, mostra “Esperado R$ 350,00 · diferença −R$ 250,00” e a mensagem “O valor esperado mudou. Confira a nova diferença e confirme novamente.”; só o segundo clique envia (aí veio o 409 de tolerância e o pedido −R$ 250,00).
- Corrida provocada de propósito na sessão `01a26c38-47a1-73f2-99c5-5959e00af221`: confirmação com **−R$ 20,00**; entre a conferência e o `POST .../close` foi registrada uma saída de R$ 10,00 pela própria API do app em outra aba (o botão “Registrar movimento” fica desabilitado com pedido em andamento; o `POST /v1/finance/cash-movements` respondeu **201**). O servidor calculou **−R$ 10,00** e a tela mostrou “Pedido de aprovação criado” com **−R$ 10,00** — **não** apareceu o recibo com “confirmada × registrada”, nem aviso explícito de que a diferença confirmada mudou. A sessão permaneceu aberta e o pedido novo (−R$ 10,00) foi aprovado e concluído depois para fechar a sessão.
- Print: `01`, `02`, `03`, `09-corrida-pedido-diff-10.png`.

### 5) Modal do aprovador — PROCEDE para `cash_close`; `cash_batch` não provado

- Pedido de fechamento de caixa: o diálogo “Aprovar pedido” mostra **“A sessão continua aberta. Após a aprovação, quem abriu a sessão conclui o fechamento no Caixa.”** Print `04-modal-aprovador-cash-close.png`.
- `cash_batch`: filtro Tipo = “Lote de caixa” com Status = “Todos” retornou **fila vazia**; não há pedido desse tipo em hml para abrir o modal. Mantém-se o A6 conhecido (texto genérico) — **não provado**.

### 6) Regressão — PROCEDE com uma divergência de contagem

- Fila de Aprovações (operador): **8** linhas “Não decidível” com os textos “A sessão de caixa não está mais aguardando aprovação.” / “O fechamento desta sessão já está vinculado a outro pedido.”; nenhum texto mudou. Prints `11-fila-nao-decidivel.png`.
- Caixa: abrir (3 sessões), registrar movimento (entrada e saída), fechar com diferença zero (envio direto), fechar com diferença (confirmação), fechar aprovado — todos OK.
- Permissões refletidas: o aprovador vê “Abrir caixa” desabilitado (sem `finance:write`); o solicitante vê Aprovar/Rejeitar desabilitados com “Você solicitou este pedido e não pode decidi-lo.”.
- Sem 5xx, sem erro de JS/CSP da aplicação nas telas percorridas.

## Achados

1. **MÉDIO — divergência confirmada × registrada sem recibo no caminho de tolerância.** Passos: sessão com esperado R$ 200,00; contado R$ 180,00; confirmação −R$ 20,00; saída de R$ 10,00 registrada entre a conferência e o envio; servidor registrou **−R$ 10,00**. Esperado (briefing): “se o servidor registrar diferença diferente da confirmada, aparece o recibo com os dois valores”. Obtido: “Pedido de aprovação criado” com −R$ 10,00, sem recibo e sem dizer que a diferença confirmada mudou. Impacto: o operador pode não perceber que confirmou um número e o sistema registrou outro; nada é fechado sem aprovação e o valor real é exibido. **Não bloqueante.** Ação: decidir se o aviso de divergência vale também no 409 de tolerância (código) ou registrar que o recibo é só no 200 (documento).
2. **BAIXO — fila de Aprovações corta o motivo em 1280 px.** A coluna Ações empurra o texto “Não decidível …” para fora da tela; é preciso rolagem horizontal para ler o motivo. Impacto: o aprovador pode não entender por que não pode decidir. Print `11`.
3. **BAIXO — coluna Empresa mostra o ID por instantes.** Após recarregar a fila, a coluna exibe `01a22c81` por ~1–2 s até resolver para “Amparius Funerária Homologação”; não há erro, mas o ID vaza para a tela.
4. **OBSERVAÇÃO — contagem da fila.** O briefing fala em 9 “Não decidível”; observei **8** (as mesmas 8 antigas, 12/12 10:16 e 10/12 06:34–07:27). Nenhuma delas mudou de estado. **NEEDS EVIDENCE:** qual seria a 9ª (outra empresa/tenant?) ou se o número do briefing estava desatualizado.

## Correlação entre módulos

- **Aprovações → Caixa:** funciona. A decisão do segundo usuário aparece no detalhe do caixa (“Aprovação concedida”, decisor, data e nota) e habilita “Concluir fechamento”; a conclusão fechou a sessão com o contado do pedido e a diferença registrada.
- **Caixa → Aprovações:** funciona. Pedido criado no fechamento aparece na fila do aprovador (com recarga) e o pedido do próprio solicitante aparece com as ações desabilitadas; o detalhe do pedido mostra referência da sessão, esperado, contado, diferença, solicitante/decisor.
- **RBAC:** funciona no que foi visto (aprovador sem `finance:write` não abre caixa; solicitante não decide o próprio pedido). Não testei outros papéis nem escopo financeiro restrito nesta rodada.
- **O que não existe/ não foi exercitado:** baixa em dinheiro de parcela alimentando o esperado do caixa (não achei título “A receber” com parcela em aberto na aba Parcelas — só “A pagar”); fiscal, funerário, cemitério e floricultura ficaram fora do escopo desta fatia.

## Performance percebida

Medições no navegador (uma amostra, rede local do hml):

- Navegação: TTFB **124 ms**, `DOMContentLoaded` **700 ms**, `load` **700 ms**.
- APIs do fluxo: `GET cash-sessions` 169–316 ms; `GET cash-sessions/{id}` 194–239 ms; `GET movements` 345–375 ms; `POST movements` 250 ms; `POST close` 267 ms; `GET approvals/{id}` 194–216 ms.
- Payloads pequenos (313–990 B por resposta). Listas de 10–14 linhas, sem 429 e sem spinner longo.
- Sugestões (sem implementar): paginação já existe no Caixa; a fila de Aprovações carrega todos os pendentes de uma vez (13–14 linhas hoje) — monitorar quando crescer; o detalhe do caixa repete `GET session` + `GET movements` a cada ação, o que é aceitável hoje mas pode ser agrupado se a sessão tiver muitos movimentos.

## O que falta para o módulo ficar pronto

1. **Aviso de divergência no 409 de tolerância (médio, não bloqueante):** mostrar confirmada × registrada também quando o servidor cria pedido novo com diferença diferente, ou documentar que o recibo é exclusivo do fechamento concluído.
2. **`cash_batch` (baixo, bloqueante só para a promessa do texto):** criar um pedido de lote em hml e conferir o texto genérico do modal; hoje não há como provar.
3. **Responsividade da fila de Aprovações (baixo):** o motivo “Não decidível” fica cortado em 1280 px; quebrar a linha ou reduzir a coluna de ações.
4. **Configuração da tolerância (hipótese, não observada):** o guia fala em “tolerância configurada”, mas não vi tela de configuração; se ela não existe, a tolerância é fixa no servidor e isso precisa estar dito ao usuário.
5. **Nome do operador em sessões antigas:** a lista ainda mostra “Nome não informado” em sessões de 29/11 (pendência já registrada no runbook); não é desta fatia.
6. **Receipt em corrida real:** o único teste do recibo segue unitário; a corrida em hml não o alcançou porque qualquer diferença não zero vai para aprovação. Se o recibo for requisito de produto, falta um cenário com tolerância > 0 ou um teste de integração dedicado.

## Gaps e atualizações de documentação

- **GAP (briefing × comportamento):** o briefing promete recibo “com os dois valores” sempre que a diferença registrada divergir da confirmada; na prática, com tolerância zero, a divergência vira **novo pedido** e não há recibo. **Ação sugerida:** corrigir código (avisar a divergência também no 409) ou corrigir o texto para “recibo apenas quando o fechamento conclui”.
- **DOC DESATUALIZADA (baixa):** `docs/userguide/erp-financeiro-caixa-fechar.md` (v5), seção Ações, diz que “Concluir fechamento … envia o close com o `approval_id`, sem pedir uma nova contagem”. Observado: se o esperado mudou, ele **relê e pede uma nova confirmação** antes de enviar (não pede nova contagem, mas pede novo clique). O estado `confirm` cobre isso genericamente; vale uma linha no item “Concluir fechamento”.
- **DOC CONFORME:** `erp-financeiro-aprovacoes.md` v6 contém o texto novo do modal; `erp-financeiro-caixa-fechar.md` v5 descreve `receipt`, `conclude` e o bloqueio; o runbook `docs/operations/hml-caixa-publicacao.md` §7.15 registra `0f5d624`/`M75NDVUI`, help 34, guias v5/v6 e os “Não provado” que esta rodada cobriu (índice 34 com sessão, páginas v5/v6, confirmação com o número visto, aviso de mudança, 409 e “Concluir fechamento”).
- **DOC AUSENTE (baixa):** não há menção ao corte horizontal da justificativa “Não decidível” na fila; se for corrigido, dispensável documentar.
- **AGENTS.md:** sem conflito observado. A fatia é só web + catálogo de ajuda; nenhuma migração e nenhum código Go novo, coerente com “migração forward-only” e com o gate local (CI do GitHub não é gate).

## Não testado ou não provado

- **Recibo (confirmada × registrada) em corrida real:** não apareceu; a corrida produziu pedido novo. **NEEDS EVIDENCE** se o recibo é requisito também no caminho de tolerância.
- **`cash_batch`:** sem pedido de lote em hml; texto genérico não aberto.
- **Tolerância > 0:** não sei o valor configurado; todas as diferenças não zero testadas foram para aprovação (sugere tolerância 0 nesta empresa).
- **Outros tenants/empresas:** não testei vazamento multi-tenant nesta rodada; usei só a Funerária Homologação.
- **Permissões além de aprovador/solicitante:** escopo financeiro restrito, auditor, operador sem finance:write e troca de empresa não foram exercitados.
- **F1 em todas as telas:** testei F1 no modal de fechamento (v5); não percorri F1 nas demais telas.
- **Navegadores/dispositivos:** só Chromium do agente, 1280×720; não testei mobile nem teclado além de Tab/Enter/Esc/F1.
- **Fiscal, funerário, cemitério, floricultura:** fora do escopo.

## Dados de teste criados (hml, não apagar)

- Sessão `01a26c2f-053d-7fd5-84ab-e9a1d51cbce5` (aberta 18:35, fechada 18:45; abertura R$ 100,00; entradas R$ 350,00; saídas R$ 50,00; contado R$ 100,00; diferença −R$ 300,00). Movimentos: venda de flores +R$ 200,00; ajuste +R$ 50,00; ajuste pós-aprovação +R$ 50,00; devolução −R$ 50,00; movimento em outra aba +R$ 50,00 (id `01a26c35-1100-70c2-bfa9-8cf406ec97f7`).
- Sessão `01a26c38-47a1-73f2-99c5-5959e00af221` (aberta 18:45; abertura R$ 100,00; entrada R$ 100,00; saída R$ 10,00; contado R$ 180,00; diferença −R$ 10,00; fechada após aprovação).
- Sessão de 18:51 (abertura R$ 0,00, fechada com diferença zero).
- Pedidos de aprovação de fechamento: `-R$ 250,00` (aprovado), `-R$ 300,00` (aprovado), `-R$ 10,00` (aprovado). Nenhum dado preexistente foi alterado ou apagado; a única leitura em outro módulo foi abrir o título #24 (sem baixa).
