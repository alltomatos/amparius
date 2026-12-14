---
help_id: erp-financeiro-parcelas
title: Parcelas e títulos
locale: pt-BR
version: 6
app: erp-web
module: finance
screen_id: erp.finance.titles
kind: screen
status: published
updated_at: 2026-12-14
keywords: [parcelas, títulos, vencimento, contraparte, situação, paginação, detalhe, histórico de baixas, baixa, aprovação, retomada]
related: [erp-financeiro, caixa-sessoes-e-conciliacao, erp-financeiro-contas-a-pagar]
---

## Propósito

Lista os títulos do financeiro dentro do **escopo financeiro de CNPJs do
usuário** (global = todo o tenant; restrito = só os CNPJs atribuídos; legado
sem CNPJ só no global), não apenas da empresa ativa da sessão. Abre o detalhe
de cada título. No detalhe aparecem as parcelas, o histórico de baixas e a ação
para baixar uma parcela, com valores em reais e centavos.

## Quando usar

Para conferir o que está em aberto, baixado, parcial ou cancelado, e para
registrar a baixa de uma parcela. A lista não tem filtro de situação: todos os
títulos retornados pela API aparecem. O detalhe é aberto pelo link da
descrição do título.

Pré-requisitos: licença `finance`, `finance:read` e empresa ativa resolvida.
A lista e o detalhe respeitam o escopo financeiro de CNPJs do usuário
(`global` ou `restricted`); alvo fora do escopo responde
`403 FINANCE_SCOPE_DENIED`. A ação de baixar exige `finance:write`.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Vencimento | não (exibição) | data | 10/12/2026 |
| Descrição | não (exibição) | texto; é o link para o detalhe | Serviço de velório |
| Contraparte | não (exibição) | nome; sem nome, "Sem contraparte" | Funerária Exemplo |
| Situação | não (exibição) | Em aberto, Parcialmente pago, Baixado ou Cancelado | Em aberto |
| Valor | não (exibição) | reais, alinhado à direita | R$ 1.250,00 |
| Tipo do título | não (exibição, detalhe) | "A receber" ou "A pagar" | A receber |
| Total, pago e saldo | não (exibição, detalhe) | reais | R$ 1.200,00 / R$ 300,00 / R$ 900,00 |
| Histórico de baixas | não (exibição, detalhe) | data, parcela, valor, forma, referência, conta e sessão de caixa | 06/12/2026 · Pix · COMP-1234 |

A coluna mostra o nome da contraparte resolvida no tenant. Quando o título não
tem contraparte vinculada, a lista mostra "Sem contraparte": é título lançado
sem parte vinculada, não erro de tela.

## Ações

- **Abrir detalhe** — clique na descrição do título. O detalhe carrega título,
  parcelas e histórico; se um bloco falhar, os outros continuam visíveis.
- **Voltar** — retorna à lista de títulos.
- **Carregar mais** — o histórico pagina de 20 em 20 sem duplicar linhas.
- **Baixar parcela** — informe valor (ou escolha **Quitação total** ou
  **Baixa parcial** quando a tela oferece o tipo de baixa), forma de pagamento
  e, opcionalmente, referência e data. Em dinheiro, se houver sessão de caixa
  aberta do usuário, a tela oferece vinculá-la. Quando a tela oferece a
  composição oficial calculada pelo servidor (contas a receber e títulos a
  pagar abertos pela aba Contas a pagar), confira principal em aberto, multa,
  juros, desconto e total devido antes de confirmar; mudar valor ou data
  descarta a prévia anterior e bloqueia a confirmação até chegar a nova
  composição válida. Quando a parcela não tem saldo, o botão fica desabilitado
  e mostra o tooltip "Parcela sem saldo" ao passar o mouse ou focar pelo
  teclado.
- **Acima do teto de aprovação** — a tela avisa que outro usuário precisa
  aprovar e não grava o pagamento. No detalhe aberto pela aba Contas a pagar,
  o pedido aparece no bloco de aprovações da parcela, com status e indicação
  de consumida; depois da aprovação, o solicitante vê **Retomar baixa** e
  conclui a baixa com o valor fixado, forma de pagamento, referência opcional
  e data opcional (com prévia ao informar a data), inclusive após recarregar
  ou em outra aba. Veja [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md).
  No detalhe aberto por esta aba, a tela guarda o identificador do pedido na
  sessão do navegador e permite repetir a baixa depois da decisão; recarregar
  ainda desloga, e o aviso volta após entrar de novo.
- **Conflito de saldo** — a mensagem informa o saldo atual e mantém o
  formulário aberto para correção.
- **Muitas solicitações (429)** — a tela mostra "Muitas solicitações. Tente
  novamente em N s." com o prazo do `Retry-After`, mantém a sessão e libera a
  nova tentativa depois do prazo.

## Estados

- `loading`: esqueleto na lista e carregamento por bloco no detalhe.
- `success`: lista, detalhe, parcelas e histórico preenchidos.
- `empty`: "Nenhum título para os filtros escolhidos." ou histórico vazio.
- `error`: "Não foi possível carregar os títulos." com nova tentativa.
- `atualizando`: rodapé "· atualizando…" sem apagar as linhas atuais.
- `muitas solicitações`: aviso com o prazo de `Retry-After`; a sessão continua
  ativa e a tela permite tentar de novo depois do prazo.
- `offline`: a ação de baixa fica desabilitada e um aviso explica que é
  preciso reconectar.
- `sem permissão`: mensagem do módulo ou da tela quando o acesso não cobre a
  empresa.
- `fora do escopo financeiro`: `403 FINANCE_SCOPE_DENIED` quando o CNPJ do
  título/consulta não está no escopo do usuário; a lista já vem filtrada.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | volta ao login |
| `PERMISSION_DENIED` | falta `finance:read` ou `finance:write` | acesso negado; sem permissão de escrita, a baixa fica indisponível |
| `FINANCE_REFERENCE_NOT_FOUND` | título inexistente | "Título não encontrado" com voltar para a lista |
| `FINANCE_CONFLICT` | sobrepagamento ou parcela sem saldo | mensagem com o saldo atual, sem fechar o formulário |
| `APPROVAL_REQUIRED` | baixa acima do teto | aviso de aprovação com o identificador do pedido |
| `APPROVAL_REQUESTER_MISMATCH` | retomada de aprovação por usuário diferente do solicitante (403) | "Somente quem solicitou a aprovação pode retomar esta baixa."; nenhum pagamento é gravado |
| `APPROVAL_ALREADY_USED` | aprovação já consumida por outro pagamento (409) | "Esta aprovação já foi usada em outra baixa." |
| `APPROVAL_NOT_GRANTED` | pedido ainda não aprovado ou divergente da parcela/valor (409) | "A aprovação ainda não foi concedida para esta baixa." |
| `IDEMPOTENCY_CONFLICT` | mesma chave reutilizada com dados diferentes (409) | "Esta tentativa já foi registrada com dados diferentes. Confira o histórico antes de continuar." |
| `RATE_LIMITED` (429) | muitas solicitações em pouco tempo | "Muitas solicitações. Tente novamente em N s." com o prazo do `Retry-After` |
| `UNAVAILABLE` / `FINANCE_UNAVAILABLE` | financeiro indisponível | tentar novamente |

## Permissões

Exige `finance:read` para listar e abrir o detalhe; `finance:write` para
baixar parcela. As permissões de aprovação por teto são decididas no backend
e não mudam o acesso à tela.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
