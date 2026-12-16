---
help_id: erp-financeiro-parcelas
title: Parcelas e títulos
locale: pt-BR
version: 10
app: erp-web
module: finance
screen_id: erp.finance.titles
kind: screen
status: published
updated_at: 2026-12-16
keywords: [parcelas, títulos, vencimento, filtros, direção, empresa, categoria, reclassificar, saldo de principal, situação persistida, baixa, estorno]
related: [erp-financeiro, caixa-sessoes-e-conciliacao, erp-financeiro-contas-a-pagar, erp-financeiro-contas-a-receber, erp-financeiro-pagamentos, erp-financeiro-estorno-baixa]
---

## Propósito

Lista as **parcelas** do financeiro dentro do **escopo financeiro de CNPJs do
usuário** (global = todo o tenant; restrito = só os CNPJs atribuídos; legado
sem CNPJ só no global), não apenas da empresa ativa da sessão, em ordem de
vencimento da parcela. Cada linha leva ao detalhe do título. No detalhe
aparecem as parcelas, o histórico de baixas — com o selo de estorno quando
houver — e a ação para baixar uma parcela, com valores em reais e centavos.
Saldos de principal são líquidos de estornos: uma baixa estornada continua no
histórico, mas deixa de contar como paga para o saldo.

## Quando usar

Para achar parcelas por vencimento, situação, direção ou empresa, conferir o
que está em aberto, parcial, paga ou cancelada e registrar a baixa de uma
parcela. Os filtros são aplicados ao clicar em **Aplicar filtros**. O detalhe
é aberto pelo link da coluna Título.

**Filtros**

| Filtro | O que faz |
|---|---|
| Vencimento da parcela de / até | datas inclusivas, comparadas com o vencimento da **parcela**; se a data inicial for maior que a final, a tela avisa "O vencimento inicial deve ser anterior ou igual ao final." e não consulta |
| Situação da parcela | Em aberto, Parcial, Paga ou Cancelada (padrão: Todas) |
| Direção | A pagar ou A receber, conforme o título da parcela (padrão: Todas) |
| Empresa | aparece quando há CNPJs no escopo; padrão "Todas do escopo". A lista mostra "Nome · CNPJ mascarado" (ex.: Funerária Exemplo · **************0001) quando a empresa é resolvida com a permissão `context:read`; o valor enviado à API continua sendo o identificador, que também aparece como alternativa sem permissão, em erro ou se a empresa não for encontrada. Enquanto as empresas carregam, o seletor fica desabilitado com "Carregando empresas…" |

Não há filtro por Categoria nesta lista: a categoria aparece como coluna e é alterada no detalhe do título.

**Situação persistida x saldo de principal**

A coluna **Situação da parcela** e o filtro de situação usam o estado
**persistido** da parcela, gravado pelo servidor nas baixas e estornos. A
coluna **Saldo de principal** é calculada na hora (valor da parcela menos
baixas não estornadas) e **não inclui** multa, juros ou desconto. Por isso os
dois podem divergir de forma transitória ou em dados antigos (por exemplo,
parcela "Em aberto" com saldo zero); a tela mostra os dois valores como o
servidor os devolve e não corrige o estado. O filtro de situação não olha o
saldo.

Pré-requisitos: licença `finance`, `finance:read` e empresa ativa resolvida.
A lista e o detalhe respeitam o escopo financeiro de CNPJs do usuário
(`global` ou `restricted`); alvo fora do escopo responde
`403 FINANCE_SCOPE_DENIED`. A ação de baixar exige `finance:write`.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Vencimento da parcela | não (exibição) | data | 10/12/2026 |
| Situação da parcela | não (exibição) | Em aberto, Parcial, Paga ou Cancelada (persistida) | Em aberto |
| Direção | não (exibição) | A pagar ou A receber | A receber |
| Pessoa | não (exibição) | nome; sem nome, "—" | Funerária Exemplo |
| Valor da parcela | não (exibição) | reais | R$ 1.250,00 |
| Saldo de principal | não (exibição) | reais, sem multa/juros/desconto | R$ 900,00 |
| Título | não (exibição) | descrição e número da parcela; é o link para o detalhe | Serviço de velório · Parcela 1 |
| Categoria (coluna) | não (exibição) | nome da categoria gerencial do título; sem categoria, "—"; última coluna da tabela | Serviços |
| Categoria (caixa de seleção acima da tabela) | não | marcada por padrão; desmarcar oculta a coluna Categoria, marcar a mostra de novo; vale só nesta tela e não filtra linhas | marcada |
| Categoria (detalhe do título) | não (exibição) | "Categoria: nome" ou "Sem categoria"; selo "Inativa" quando a categoria foi desativada | Categoria: Serviços |
| Tipo do título | não (exibição, detalhe) | "A receber" ou "A pagar" | A receber |
| Total, pago e saldo | não (exibição, detalhe) | reais | R$ 1.200,00 / R$ 300,00 / R$ 900,00 |
| Histórico de baixas | não (exibição, detalhe) | data, parcela, valor, forma, referência, conta e sessão de caixa; selo de estorno com motivo e data quando houver | 06/12/2026 · Pix · COMP-1234 · Estornado |
| Baixa legada sem settlement | não (exibição) | não aparece no histórico do título; consulte-a em Pagamentos | Pagamento 00000000 |

Quando o título não tem pessoa vinculada, a coluna Pessoa mostra "—": é título
lançado sem parte vinculada, não erro de tela.

## Ações

- **Aplicar filtros** — recarrega a lista do início com os filtros escolhidos;
  sem filtros, mostra todas as parcelas do escopo.
- **Carregar mais (lista)** — busca a próxima página de parcelas (100 por vez),
  sem duplicar linhas; some quando não há mais páginas.
- **Mostrar ou ocultar a coluna Categoria** — caixa de seleção "Categoria"
  acima da tabela; não refaz a consulta nem filtra parcelas.
- **Reclassificar categoria** — no detalhe do título, o botão aparece com
  `finance:write` e exige conexão; fica indisponível em título cancelado
  ("Título cancelado não permite reclassificação.") ou offline. No diálogo,
  escolha a nova categoria (ou nenhuma), selecione o **Motivo** (Correção de
  cadastro, Mudança de classificação, Categoria foi desativada ou Outro) e
  salve; a tela mostra "De → Para". Salvar só habilita com motivo e categoria
  diferente da atual. Se o título mudou desde a abertura, a tela pede para
  fechar e abrir de novo. A lista de parcelas e de títulos é atualizada.
- **Abrir detalhe** — clique no link da coluna Título. O detalhe carrega título,
  parcelas e histórico; se um bloco falhar, os outros continuam visíveis.
- **Voltar** — retorna à lista de parcelas, preservando o foco no link aberto.
- **Carregar mais (histórico)** — o histórico pagina de 20 em 20 sem duplicar linhas.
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
- **Estorno de baixa** — o histórico do título mostra o selo **Estornado** com
  motivo e data na linha da baixa original; esta tela não oferece a ação de
  estornar. Para abrir o pagamento e estorná-lo, use
  [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md) e siga o
  [guia de estorno](erp-financeiro-estorno-baixa.md). Baixas legadas sem
  settlement aparecem em Pagamentos, mas não neste histórico; use aquela aba
  para consultá-las.
- **Muitas solicitações (429)** — a tela mostra "Muitas solicitações. Tente
  novamente em N s." com o prazo do `Retry-After`, mantém a sessão e libera a
  nova tentativa depois do prazo.

## Estados

- `loading`: esqueleto na lista e carregamento por bloco no detalhe.
- `success`: lista, detalhe, parcelas e histórico preenchidos.
- `empty`: "Nenhuma parcela encontrada." ou histórico vazio.
- `error`: "Não foi possível carregar as parcelas." com **Tentar novamente**.
- `atualizando`: rodapé "· atualizando…" sem apagar as linhas atuais.
- `muitas solicitações`: aviso com o prazo de `Retry-After`; a sessão continua
  ativa e a tela permite tentar de novo depois do prazo.
- `offline`: a ação de baixa fica desabilitada e um aviso explica que é
  preciso reconectar.
- `sem permissão`: mensagem do módulo ou da tela quando o acesso não cobre a
  empresa.
- `fora do escopo financeiro`: `403 FINANCE_SCOPE_DENIED` quando o CNPJ do
  título/consulta não está no escopo do usuário; a lista já vem filtrada.
- `baixa estornada`: a linha permanece no histórico com o selo, e o saldo e a
  situação exibidos já são os recalculados pelo servidor.
- `baixa legada ausente do histórico`: o pagamento antigo sem settlement é
  consultável em Pagamentos; o histórico do título pode não listá-lo.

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
| `FINANCE_SCOPE_UNAVAILABLE` (503) | escopo financeiro não resolvido (falha fechada) | "Escopo financeiro temporariamente indisponível." |
| `VALIDATION_ERROR` (400) | filtro ou cursor inválido | a tela não envia datas invertidas; cursor inválido exige recarregar a lista |
| `UNAVAILABLE` / `FINANCE_UNAVAILABLE` | financeiro indisponível | tentar novamente |

## Permissões

Exige `finance:read` para listar e abrir o detalhe; `finance:write` para
baixar parcela e reclassificar a categoria do título. As permissões de aprovação por teto são decididas no backend
e não mudam o acesso à tela. O estorno não é feito nesta tela: exige
`finance:reverse_payment` (não implicada por `finance:write`) no detalhe de
Pagamentos.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [erp-financeiro-contas-a-receber](erp-financeiro-contas-a-receber.md)
- [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md)
- [erp-financeiro-estorno-baixa](erp-financeiro-estorno-baixa.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
