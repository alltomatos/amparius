# Reteste pK2PIlMh em hml — itens 3, 5 e 6

**Data:** 12/12/2026, 17:03–17:28 (America/Fortaleza)  
**Ambiente:** `https://hml.amparius.com` — API `803b805` (18097), Caddy `44c4bf1a`, goose 75, web entry `app-56CIMJDP.js`  
**Parecer anterior:** `docs/qa/hml-pk2pilmh-56CIMJDP-2026-12-12.md`

## Veredito

| Item | Resultado |
| --- | --- |
| 3 — fluxo real com dois usuários | **APROVADO** |
| 5 — C1 (caixa mudou depois da aprovação) | **APROVADO** |
| 6 — P2-3 (detalhe mostra pedido antigo até recarregar) | **REPRODUZIDO** — limitação conhecida, não bloqueia |
| **Global** | **APROVADO COM RESSALVAS** |

O bloqueador anterior caiu: o `/client-api.js` servido agora é o da fatia.
Confirmado pela borda e dentro do navegador: `200`, **32.506 B**, SHA-256
`b160154a878a3b38bd822624b049aa3215d49345cf995d63260f2c49a046b406`,
`Last-Modified 12/12/2026 19:59:21Z`, com `requires_approval=1`,
`getApproval=2` e `approvalId=5`. A tela de Caixa passou a ler o pedido,
bloquear movimento, mostrar pendente/aprovado/desatualizado e concluir o
fechamento.

A ressalva nova é média: numa aba já aberta, a confirmação do fechamento pode
exibir uma **diferença diferente da que o servidor persiste** quando o caixa
mudou em outra aba (detalhe no achado 1).

## Item 3 — fluxo real com dois usuários: APROVADO

Sessão `01a26bdd-e06c-7b86-9954-980c2a6ed894`, ponto "Caixa legado",
abertura R$ 100,00 às 17:07.

1. Operador lançou entrada de R$ 20,00 ("Venda de flores - QA pK2PIlMh
   reteste"). O detalhe atualizou **sem recarregar**: Entradas R$ 20,00,
   Esperado R$ 120,00 e o movimento na lista.
2. "Fechar caixa" com contagem R$ 80,00: a confirmação mostrou diferença
   −R$ 40,00 (print 01). Ao confirmar, o servidor respondeu `409`
   (`CASH_TOLERANCE_EXCEEDED`) e o modal mostrou "Pedido de aprovação criado",
   com "A sessão continua aberta até a decisão".
3. Após recarregar, a lista passou a mostrar **"Aberta Com aprovação"** e o
   detalhe o painel **"Aguardando aprovação"**, com a diferença −R$ 40,00,
   **"Registrar movimento" desabilitado**, sem "Fechar caixa" e com "Ver
   pedido" (prints 02 e 03).
4. O aprovador entrou, abriu Aprovações (pedido às 17:08) e aprovou com nota
   "Diferenca conferida com o operador - QA pK2PIlMh reteste".
5. O operador voltou ao detalhe: **"Aprovação concedida"**, nota da decisão,
   **"Concluir fechamento"** habilitado e "Registrar movimento" ainda
   desabilitado (prints 05 e 06).
6. "Concluir fechamento" abriu o modal com o contado **fixo em R$ 80,00**,
   esperado R$ 120,00 e diferença prevista −R$ 40,00 (print 07). Confirmado,
   a sessão fechou às **17:11**, com contado R$ 80,00 e diferença −R$ 40,00
   (prints 14 e 15).

**Sem pedido novo:** consulta autenticada à API para a sessão fechada retornou
`status=closed`, `counted=8000`, `expected=12000`, `closed_at
2026-12-12T20:11:09Z` e **exatamente um** pedido `cash_close`, `approved`
(`8000/12000`). Nenhum segundo pedido foi criado.

## Item 5 — C1: APROVADO

Sessão `01a26be3-66e6-73f4-8497-7f8a78930fa6`, abertura R$ 100,00 às 17:13,
entrada de R$ 20,00.

1. Fechamento com R$ 80,00 → pedido `01a26be4-2587-7c41-a2a8-bf97071a7d78`
   (esperado R$ 120,00), aprovado às 17:15.
2. Com o pedido aprovado, o esperado foi alterado **por outra tela**
   (Parcelas): baixa em dinheiro de R$ 10,00 de um título a receber de R$ 30,00
   criado como dado de teste, vinculada à sessão aberta. O detalhe do Caixa
   passou a R$ 130,00 e exibiu **"Aprovação desatualizada"** com "O caixa mudou
   desde a aprovação. Informe a contagem novamente." (prints 09 e 10).
3. Para exercitar o clique no "Concluir" com dados velhos: nova contagem de
   R$ 85,00 criou o pedido `01a26be7-7e4f-7931-8c3b-7dec69b51113` (esperado
   R$ 130,00), aprovado às 17:19.
4. Abri "Concluir fechamento" (esperado R$ 130,00) e, **em outra aba**, registrei
   mais R$ 5,00 em dinheiro no mesmo título. O esperado subiu para R$ 135,00.
5. Voltando à aba com o modal aberto, confirmei. O formulário voltou ao modo
   **"Fechar caixa", editável**, com a mensagem **"O caixa mudou desde a
   aprovação. Informe a contagem novamente."** e a faixa **"Aprovação
   desatualizada"** no detalhe (print 12).
6. **Prova do 409:** chamada autenticada direta com o mesmo `approval_id`
   aprovado (`counted=8500`, esperado atual R$ 135,00) devolveu
   `409 {"code":"APPROVAL_NOT_GRANTED","message":"aprovação não concedida para
   esta operação"}`. No clique da UI, o relatório da página não exibiu o status
   no momento; a mensagem e o retorno ao formulário editável são os da tela.
7. Nova contagem de R$ 90,00 criou **outro pedido** (17:21, R$ 45,00 de
   diferença, −45) e a Fila passou a mostrá-lo (print 13). O formulário da aba
   velha ainda dizia "Esperado R$ 130,00", mas o pedido foi gravado com
   esperado R$ 135,00 — ver achado 1. Esse pedido foi aprovado e usado para
   concluir a sessão às **17:28** (contado R$ 90,00, esperado R$ 135,00,
   diferença −R$ 45,00); a API confirma **três** pedidos aprovados para a
   sessão e nenhum pedido novo no fechamento final.

## Item 6 — P2-3: REPRODUZIDO (limitação conhecida)

Depois de criar o pedido novo de 17:21, **sem recarregar**, o detalhe continuou
mostrando o pedido **anterior** aprovado: "Aprovação desatualizada", diferença
−R$ 40,00 e esperado R$ 130,00. Só depois de recarregar apareceu o pedido novo,
"Aguardando aprovação", diferença −R$ 45,00 e esperado R$ 135,00 (print 10
antes; print 11 depois).

É o comportamento já conhecido e não bloqueia esta homologação. O efeito
colateral novo está no achado 1.

## Achados

### 1. Médio — confirmação pode mostrar diferença diferente da persistida (estado velho na aba)

**Passos:** pedido aprovado com esperado R$ 130,00; em outra aba, baixa em
dinheiro de R$ 5,00 (esperado real R$ 135,00); na aba antiga, "Fechar caixa"
com R$ 90,00.

**Esperado:** a confirmação mostra o mesmo esperado e a mesma diferença que o
servidor vai gravar, ou recusa antes de confirmar.

**Obtido:** a confirmação mostrou "Esperado R$ 130,00" e "Diferença prevista
−R$ 40,00"; o pedido criado foi gravado com esperado R$ 135,00 e diferença
−R$ 45,00 (o aviso "Pedido de aprovação criado" mostrou −R$ 45,00). O operador
confirma um número e o sistema registra outro.

**Tela:** Financeiro > Caixa > detalhe > Fechar caixa.
**Evidências:** print 12 (formulário) e print 13 (Fila com −45). Causa provável:
o esperado é calculado no cliente ao abrir a aba e não é reconsultado antes da
confirmação. **Não bloqueia a fatia, mas deve virar cartão** (texto pronto na
seção "Cartões propostos"; revalidar o esperado ao abrir a confirmação ou no
servidor antes de exibir).

### 2. Baixo — modal do aprovador fala em "baixa" para fechamento de caixa

**Passos:** aprovador clica "Aprovar" em um pedido **Fechamento de caixa**.

**Esperado:** texto sobre concluir o fechamento.

**Obtido:** "A baixa deverá ser repetida manualmente." (duas vezes, nos pedidos
de 17:08 e 17:17). Print 04.

O guia de Aprovações documenta esse texto genérico (linha 92), então a tela
está fiel ao documento; o problema é de produto/copy por tipo de pedido. Baixo.

### 3. Baixo — detalhe e lista não se atualizam sozinhos ao criar o pedido

**Passos:** contagem fora da tolerância e "Confirmar fechamento".

**Esperado:** detalhe e lista passarem a "pendente"/"Com aprovação"
imediatamente.

**Obtido:** o detalhe continuou "Aberta" com botões livres até recarregar; a
lista só ganhou "Com aprovação" após reload. Prints 02/03 (depois do reload).
Mesma família do P2-3; não bloqueia.

### 4. Baixo (documentação) — faixa "Aprovação desatualizada" não tem nome no guia

O guia v3 diz "Se o caixa mudar depois da aprovação, informe a contagem
novamente", mas não cita o rótulo **"Aprovação desatualizada"** nem o estado em
que o detalhe troca "Concluir fechamento" por "Fechar caixa". Ver seção de
documentação.

### 5. Informativo — autoproteção de autoaprovação funciona

Na Fila, como operador, os pedidos solicitados por ele aparecem com Aprovar e
Rejeitar desabilitados e o texto "Você solicitou este pedido e não pode
decidi-lo." (print 08).

## Cartões suspeitos: reproduzem?

| Suspeita | Resultado |
| --- | --- |
| Detalhe não atualiza após um movimento (precisa recarregar?) | **Não reproduz.** Duas entradas (R$ 20,00 e R$ 20,00) atualizaram Entradas, Esperado e a lista de movimentos sem reload. |
| Modal do aprovador diz "A baixa deverá ser repetida manualmente" para fechamento de caixa | **Reproduz** (2 de 2). Baixo; guia documenta o texto genérico. |
| Lista de sessões fechadas ~2 s por página | **Não reproduz.** Requisição de 178–194 ms; render de 252–378 ms; payload de 5–6 KB; sem 429. O reload completo do app variou de 1,7 s a 8,2 s, mas a paginação da lista é rápida. |

## Cartões propostos (texto pronto; não movi cartão — Trello com a Documentação)

### Cartão A — Médio, não bloqueante: confirmação do fechamento pode divergir do valor persistido

**Título sugerido:** Caixa: confirmação mostra diferença diferente da persistida quando o caixa muda em outra aba

**Caso exato (12/12/2026, sessão `01a26be3-66e6-73f4-8497-7f8a78930fa6`):**
pedido aprovado com esperado R$ 130,00; em outra aba, baixa em dinheiro de R$ 5,00
elevou o esperado real para R$ 135,00. Na aba antiga, "Fechar caixa" com R$ 90,00:
o passo de confirmação mostrou **"Esperado R$ 130,00"** e **"Diferença prevista
−R$ 40,00"**. Ao confirmar, o pedido foi gravado com **esperado R$ 135,00** e
**diferença −R$ 45,00** (o aviso "Pedido de aprovação criado" mostrou −R$ 45,00).
Ou seja: **confirmado −R$ 40,00, persistido −R$ 45,00**.

**O que o guia diz:** `docs/userguide/erp-financeiro-caixa-fechar.md` v3,
linha 44, define "Diferença prevista" como "contado − esperado"; linhas 69–72
dizem que o estado `confirm` é o "bloco com a diferença que será registrada, o
contado e o esperado". A tela mostrou uma diferença, o servidor registrou outra.

**Evidências:** print 12 (formulário após o 409), print 13 (Fila com −R$ 45,00)
e o texto do modal "Pedido de aprovação criado".

**Correção sugerida:** reconsultar o esperado ao abrir o passo de confirmação e
ao enviar; exibir o valor devolvido pelo servidor antes de pedir a confirmação;
se mudou, avisar e pedir nova contagem em vez de manter o número velho.

**Critério de aceite:** com o caixa alterado em outra aba entre abrir e
confirmar, a confirmação mostra o novo esperado e a nova diferença, e o valor
persistido é exatamente o exibido; teste com duas abas.

**Reprodução nesta rodada:** 1 cenário (fechamento comum com o caixa mudado em
outra aba). Se reproduzir em um segundo cenário, reclassificar para **alta**,
conforme a condição do Líder.

### Cartão B — Baixo, não bloqueante: texto de aprovação de caixa fala em "baixa"

**Título sugerido:** Aprovações: modal de aprovar fechamento de caixa fala em "baixa"
**Caso:** aprovar um pedido `cash_close` mostra "A baixa deverá ser repetida
manualmente." (2 de 2 vezes). **Esperado:** texto sobre concluir o fechamento.
**Guia:** `docs/userguide/erp-financeiro-aprovacoes.md`, linha 92, documenta o
texto genérico; a tela está fiel ao documento. **Ação:** decidir o texto por
tipo de pedido e, se mudar, atualizar o guia. **Evidência:** print 04.

## Correlação entre módulos

- **Funciona (provado):** Caixa → pedido → Aprovações → decisão → Caixa
  (aprovado) → "Concluir fechamento" → sessão fechada. Parcelas → Caixa: baixa
  em dinheiro de R$ 10,00 e R$ 5,00 entrou em "Baixas em dinheiro", mudou o
  esperado para R$ 130,00/135,00 e apareceu no histórico da baixa com a sessão
  `01a26be3…`. Lista de Caixa reflete fechamento, contado e diferença.
- **Parcial:** Aprovações → Caixa funciona, mas o detalhe só se atualiza ao
  recarregar/navegar; a confirmação pode usar esperado velho (achados 1 e 3).
- **Não testado:** rejeição do pedido de caixa na tela; auditoria e relatórios
  do fechamento/decisão; baixa por outra forma de pagamento; outro tenant.

## Performance

Medido no navegador (`PerformanceResourceTiming`), sessão de 12/12:

- Lista **Fechadas**, página 1: requisição 191 ms, render 378 ms, 5,6 KB.
- Página 2: 194 ms / 252 ms, 5 KB. Página 3: 178 ms / 258 ms, 5 KB.
- Sem 429 e sem requisições repetidas na paginação.

Hipótese para o relato anterior de ~2 s: medição de primeira visita/reload do
app, não da paginação. O reload completo ainda é a maior espera percebida
(1,7–8,2 s conforme o momento), mas não é a lista.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Revalidar o esperado antes de exibir/confirmar o fechamento (achado 1) | Média | Operador pode aprovar uma diferença diferente da que viu | Não nesta fatia; deve virar cartão |
| Atualizar detalhe/lista sozinhos após criar pedido ou mudar o caixa em outra aba | Baixa/Média | Exige reload e facilita decisão com número velho | Não |
| Texto do modal de aprovação por tipo de pedido | Baixo | Confunde o aprovador de caixa | Não |
| Fluxo de rejeição na tela (explica e libera corrigir) | Média (produto) | Caminho alternativo ainda sem validação de tela | Não |
| Auditoria/relatórios do fechamento e da decisão | Média (produto) | Falta correlação com auditoria e relatórios | Não |
| Teclado/foco/leitor de tela do detalhe e dos modais | Baixa | Acessibilidade não comprovada | Não |

## Gaps e atualizações de documentação

- **Confere:** `docs/userguide/erp-financeiro-caixa-fechar.md` v3, linhas
  27–30, 53–55 e 74–78 descrevem exatamente o que a tela fez: "Concluir
  fechamento" após aprovação, contado fixo, novo pedido se o caixa mudar e
  `APPROVAL_NOT_GRANTED` → "informe a contagem novamente". Sem GAP.
- **Confere:** o runbook `docs/operations/hml-caixa-publicacao.md` §7.13 já
  registra a republicação de `c5a9d8e`, o hash `b160154a…b406`, 32.506 B e os
  tokens `requires_approval/getApproval/approvalId` (linhas 1163–1228). Bate
  com a borda.
- **DOC AUSENTE (baixo):** o guia v3 não nomeia a faixa **"Aprovação
  desatualizada"** nem o estado C1 em que o detalhe oferece "Fechar caixa" em
  vez de "Concluir fechamento". Ação: Documentação/Userguide acrescentar o
  rótulo e o passo "informe a contagem novamente".
- **DOC/PROCESSO (baixo):** o guia de Aprovações repete "a baixa deverá ser
  repetida manualmente" para todo tipo (linha 92). A tela está fiel ao
  documento; se o produto diferenciar o texto por tipo (achado 2), o guia
  precisa acompanhar. Ação: decidir produto e atualizar os dois.
- **Observação de limitação:** vale o guia de Caixa registrar que, até
  recarregar, o detalhe pode mostrar o pedido anterior (P2-3), para o operador
  não achar que a segunda contagem "não entrou".

## Dados de teste criados (permanecem em hml)

- Sessão `01a26bdd-e06c-7b86-9954-980c2a6ed894` (17:07–17:11), abertura
  R$ 100,00, entrada R$ 20,00, contado R$ 80,00, diferença −R$ 40,00, fechada
  com o pedido `01a26bde-a9cf-7d9a-954a-f93267a63238` (aprovado e usado).
- Sessão `01a26be3-66e6-73f4-8497-7f8a78930fa6` (17:13), abertura R$ 100,00,
  entrada R$ 20,00, baixas em dinheiro R$ 15,00, esperado R$ 135,00,
  **fechada às 17:28** com contado R$ 90,00 e diferença −R$ 45,00. Pedidos:
  `01a26be4-2587-7c41-a2a8-bf97071a7d78` (120/80, aprovado, ficou
  desatualizado); `01a26be7-7e4f-7931-8c3b-7dec69b51113` (130/85, aprovado);
  e o de 17:21 (135/90, −45), aprovado e usado no fechamento. A API confirma
  exatamente **três** pedidos para a sessão, todos aprovados, sem pedido novo
  no fechamento final.
- Título a receber `01a26be5-49e0-7a73-992c-58a43a378113`, R$ 30,00, vencimento
  20/12/2026, criado como fixture pela API de títulos (direção `receivable`),
  com duas baixas em dinheiro feitas pela tela de Parcelas (R$ 10,00 e R$ 5,00,
  ambas vinculadas à sessão 17:13) e saldo R$ 15,00.
- Nenhum usuário novo foi criado; nenhum dado existente foi alterado ou
  apagado.

## Não testado ou não provado

- Rejeição do pedido de caixa na tela e o retorno do formulário após rejeição.
- Duplo clique/duplo envio no "Concluir fechamento" (o caminho de aba velha foi
  testado, mas não o duplo submit).
- Queda de rede, sessão expirada e recarregamento no meio do "Concluir".
- Teclado/foco, leitor de tela e responsividade em largura estreita.
- Outro tenant/Filial e vazamento entre tenants nesta rodada.
- Auditoria, relatórios, eventos publicados, `lote de caixa` e
  `payment_release`.
- Status HTTP do clique de 409 do item 5 não apareceu no relatório da página;
  o 409 `APPROVAL_NOT_GRANTED` foi provado por chamada autenticada direta com o
  mesmo `approval_id`.

## Prints

Em `docs/qa/evidencias/pk2pilmh-reteste-56CIMJDP/`:

1. `01-diferenca-40-confirmar.png` — confirmação da diferença −R$ 40,00.
2. `02-lista-com-aprovacao.png` — lista com "Aberta / Com aprovação".
3. `03-detalhe-pendente-bloqueio.png` — detalhe pendente e movimento bloqueado.
4. `04-aprovador-texto-baixa.png` — modal do aprovador com o texto de "baixa".
5. `05-lista-aprovada.png` — lista após a aprovação.
6. `06-detalhe-aprovado-concluir.png` — detalhe "Aprovação concedida" + Concluir.
7. `07-modal-concluir-aprovado.png` — modal de conclusão com contado fixo.
8. `08-fila-sem-novo-pedido.png` — Fila sem pedido novo do fechamento de 17:07.
9. `09-c1-esperado-130.png` — detalhe com esperado R$ 130,00 após a baixa.
10. `10-c1-faixa-desatualizada.png` — faixa "Aprovação desatualizada" e mensagem.
11. `11-item6-apos-reload-pedido-novo.png` — após reload, pedido novo −R$ 45,00.
12. `12-409-form-editavel-mensagem.png` — 409 devolve o formulário editável.
13. `13-fila-novo-pedido-17-21.png` — Fila com o pedido novo de 17:21.
14. `14-lista-fechadas-17-07.png` — lista com a sessão de 17:07 fechada.
15. `15-detalhe-fechado-17-07.png` — detalhe fechado, contado R$ 80,00.

Sem commit, push ou deploy.
