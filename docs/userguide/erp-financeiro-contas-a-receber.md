---
help_id: erp-financeiro-contas-a-receber
title: Contas a receber
locale: pt-BR
version: 4
app: erp-web
module: finance
screen_id: erp.finance.receivables
kind: screen
status: published
updated_at: 2026-12-16
keywords: [contas a receber, cliente, vencimento, baixa, saldo, estorno, centro de custo]
related: [erp-financeiro, reclassificacao-centro-custo-titulo, erp-financeiro-parcelas, erp-financeiro-pagamentos, erp-financeiro-estorno-baixa]
---

## Propósito

Acompanhar os valores a receber e registrar baixas. Saldos e situações de
título e parcela são líquidos de estornos: uma baixa estornada permanece no
histórico, mas deixa de contar como recebida.

## Quando usar

No Financeiro, abra **Contas a receber**. Filtre por situação e vencimento.
Use **Carregar mais** para acrescentar resultados. Abra um título para ver
saldo, parcelas e histórico de baixas, com juros, multa e desconto por linha.

## Campos

Use situação e intervalo de vencimento para filtrar a lista. Em **Nova conta a
receber** há o campo opcional **Centro de custo**: lista os centros ativos da
empresa e vem em "Sem centro de custo". No detalhe, a linha "Centro de custo"
mostra o nome, "Sem centro", "Nome (inativo)" ou "Centro indisponível".

## Ações

Em **Nova conta a receber**, informe o valor e o vencimento. Para uma conta
parcelada, informe valor e vencimento de cada parcela. A soma deve coincidir
com o valor do título. Se houver aviso de duplicata, confira os títulos
relacionados antes de salvar.

**Registrar uma baixa**

No detalhe, escolha **Baixar parcela**, a forma de pagamento e a data.
Em **Quitação total**, o sistema usa o total devido calculado para a data,
incluindo o desconto quando aplicável. Em **Baixa parcial**, informe o valor.
Antes de confirmar, confira a composição oficial calculada pelo servidor:
principal em aberto, multa, juros, desconto e total devido. Se o total for
zero, a confirmação fica indisponível.

Após confirmar, confira o saldo e o
histórico atualizados. Se o saldo tiver mudado, confira o valor atualizado
antes de tentar novamente.

**Estornar uma baixa**

No detalhe do título, o histórico mostra o selo **Estornado** na baixa que foi
desfeita. Para estornar uma baixa a receber, abra
[erp-financeiro-pagamentos](erp-financeiro-pagamentos.md), localize o
pagamento e siga o [guia de estorno](erp-financeiro-estorno-baixa.md). A ação
exige `finance:reverse_payment` e só vale para a baixa não estornada mais
recente da parcela. Baixas legadas sem settlement aparecem em Pagamentos, mas
não no histórico do título.

## Estados

No detalhe, título cancelado não permite alterar o centro de custo ("Título
cancelado não permite reclassificação.").

A lista informa quando não há títulos para os filtros escolhidos.

## Erros

Ao alterar o centro de custo com a empresa ativa diferente da empresa do título
(`409 FINANCE_COMPANY_MISMATCH`), a tela orienta: "Troque para a empresa do
título no seletor de empresa e tente novamente."; nada é gravado.

Se o título estiver indisponível, volte à lista e confira a empresa ativa. O
estorno integral segue os erros do guia próprio; em especial, o pagamento já
estornado não oferece nova ação e o caixa em lote ativo bloqueia o estorno.

## Permissões

A consulta exige acesso de leitura ao Financeiro e respeita o escopo de CNPJs.
Criar conta e baixar parcela exigem acesso de escrita no Financeiro. O estorno
exige a permissão própria `finance:reverse_payment`, não implicada por
`finance:write`. O centro de custo do título exige acesso de leitura efetivo na
empresa do título para ser consultado; alterá-lo exige acesso de escrita. O fluxo
completo, com histórico, está em
[reclassificacao-centro-custo-titulo](reclassificacao-centro-custo-titulo.md).

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [reclassificacao-centro-custo-titulo](reclassificacao-centro-custo-titulo.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md)
- [erp-financeiro-estorno-baixa](erp-financeiro-estorno-baixa.md)
