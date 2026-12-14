---
help_id: erp-financeiro-contas-a-receber
title: Contas a receber
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.receivables
kind: screen
status: published
updated_at: 2026-12-14
keywords: [contas a receber, cliente, vencimento, baixa, saldo]
related: [erp-financeiro, erp-financeiro-parcelas]
---

## Propósito

Acompanhar os valores a receber e registrar baixas.

## Quando usar

No Financeiro, abra **Contas a receber**. Filtre por situação e vencimento.
Use **Carregar mais** para acrescentar resultados. Abra um título para ver
saldo, parcelas e histórico de baixas, com juros, multa e desconto por linha.

## Campos

Use situação e intervalo de vencimento para filtrar a lista.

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

## Estados

A lista informa quando não há títulos para os filtros escolhidos.

## Erros

Se o título estiver indisponível, volte à lista e confira a empresa ativa.

## Permissões

A consulta exige acesso de leitura ao Financeiro e respeita o escopo de CNPJs.
Criar conta e baixar parcela exigem acesso de escrita no Financeiro.

## Telas relacionadas

Financeiro e Parcelas.
