---
help_id: erp-financeiro-contas-bancarias
title: Contas bancárias
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.bank-accounts
kind: screen
status: published
updated_at: 2026-12-17
keywords: [conta bancária, saldo inicial, data do saldo, projeção de caixa, conta na baixa, CNPJ, agência, banco]
related: [erp-financeiro, erp-financeiro-contas-bancarias-nova, erp-financeiro-contas-a-pagar, erp-financeiro-aprovacoes, caixa-sessoes-e-conciliacao]
---

## Propósito

Lista as contas bancárias de uma empresa (CNPJ) e permite cadastrar novas. Cada conta guarda um **saldo inicial informado manualmente** e a data desse saldo. Esse saldo é a base da projeção de fluxo de caixa, e a conta pode ser escolhida ao dar baixa em uma parcela.

O saldo **não vem de extrato**. Não existe importação OFX/CNAB, conciliação bancária, transferência nem integração com o banco nesta tela.

## Quando usar

- Ao começar a usar o Financeiro de uma empresa, para informar onde está o dinheiro.
- Para conferir quais contas existem antes de dar baixa em uma parcela.
- Para ver se alguma conta ficou fora da projeção por falta de data do saldo.

Esta versão **não edita nem desativa** contas: não há ação de edição na tela. Cadastrou algo errado? Peça orientação ao responsável pelo sistema.

## Campos

Colunas da lista:

| Coluna | Significado |
| --- | --- |
| Nome | Nome dado à conta. |
| Tipo | Conta corrente ou Poupança. Contas antigas "Caixa (legado)" continuam listadas, mas não entram na projeção. |
| Banco / agência / número | Formato "Banco X · Ag. Y · Conta Z", só com o que foi informado. |
| Saldo inicial (R$) | Valor informado manualmente. |
| Data do saldo inicial | Dia a partir do qual o saldo vale. Sem data aparece "Sem data — fora da projeção". |
| Status | Ativa ou Inativa. |

Filtro **Empresa**: lista apenas empresas do seu escopo financeiro. As contas são vinculadas à empresa ativa da sessão.

Como o saldo entra na projeção:

- Só conta **ativa**, corrente ou poupança, **com data** entra no saldo da projeção.
- Data passada ou de hoje: o saldo entra no início da projeção.
- Data futura ou ausente: o saldo não entra no início; a projeção informa o quanto ficou de fora.
- "Caixa (legado)" nunca soma automaticamente.

## Ações

- **Nova conta bancária**: abre o formulário, descrito em [Nova conta bancária](erp-financeiro-contas-bancarias-nova.md).
- **Carregar mais**: traz a próxima página da lista.
- **Tentar novamente**: repete a consulta após um erro.
- **Conta na baixa de parcela**: a baixa exige uma **escolha explícita** antes de confirmar: selecione uma conta ativa da mesma empresa do título ou marque **Baixar sem conta**. Nada vem marcado por padrão e o botão de confirmar fica desabilitado até a escolha; sem ela aparece "Selecione uma conta bancária ou escolha baixar sem conta." Vale para baixa nova e para retomada, e também para pagamento em dinheiro (nesse caso não há lista de contas: marque **Baixar sem conta**). Se a lista de contas não carregar, a escolha continua obrigatória: só **Baixar sem conta** libera a confirmação.
- **Baixa acima do teto**: precisa de aprovação e a **conta escolhida fica guardada na solicitação**. Ao retomar a baixa aprovada, mesmo após recarregar a tela, a conta volta pré-selecionada se ainda estiver ativa. Se não estiver (ou se a lista não carregar), aparece "A conta escolhida na solicitação não está mais disponível; selecione novamente" e você precisa fazer uma nova escolha explícita; a conta nunca é trocada em silêncio. Se o envio falhar por indisponibilidade do serviço, tente novamente: o reenvio usa os mesmos dados e a mesma escolha.
- **Detalhe do pedido de aprovação**: em [Aprovações](erp-financeiro-aprovacoes.md), o pedido de baixa mostra o campo **Conta bancária** com o nome da conta escolhida, ou "Conta indisponível" quando ela não está acessível a você. O identificador interno nunca é exibido.
- **Histórico do título**: o pagamento mostra o nome da conta usada, ou "Conta indisponível" quando você não tem acesso a ela.

## Estados

- Carregando contas bancárias…
- Lista vazia: "Nenhuma conta bancária cadastrada para a empresa ativa."
- Somente consulta: "Você tem acesso somente para consulta." e o botão de cadastro não aparece.
- Empresa filtrada diferente da ativa: "Troque a empresa ativa para cadastrar contas nesta empresa."
- Sem conexão: "Sem conexão — contas bancárias exigem internet." Nada é simulado offline.

## Erros

| Mensagem | O que fazer |
| --- | --- |
| Sua sessão expirou. | Entre novamente. |
| Você não tem permissão para consultar contas bancárias desta empresa. | Peça `finance:read` nessa empresa. |
| Seu escopo financeiro não permite consultar as contas desta empresa. | Peça acesso financeiro a essa empresa. |
| Empresa não encontrada no escopo financeiro. | Escolha outra empresa no filtro. |
| Não foi possível listar as contas: há saldo legado acima do limite monetário suportado. | Nenhuma lista parcial é exibida. Peça o saneamento do dado antigo; a tela não corrige. |
| O serviço financeiro está temporariamente indisponível. | Tente novamente em instantes. |
| Não foi possível carregar as contas bancárias. / Não foi possível carregar mais contas bancárias. | Use "Tentar novamente". |
| Conta bancária inativa; escolha uma conta ativa ou baixe sem conta. | Na baixa: escolha outra conta ou baixe sem conta. |
| Título sem empresa vinculada não aceita conta bancária. | Na baixa: dê baixa sem conta. |
| Não foi possível carregar as contas bancárias; a baixa será registrada sem conta. | Na baixa: a lista falhou e a baixa seguirá sem conta. |

## Permissões

| Situação | O que acontece |
| --- | --- |
| Sem `finance:read` na empresa | A lista não é exibida. |
| Só `finance:read` | Vê a lista, sem botão de cadastro. |
| Com `finance:write` | Pode usar Nova conta bancária, na empresa ativa. |

## Telas relacionadas

- [Nova conta bancária](erp-financeiro-contas-bancarias-nova.md)
- [Contas a pagar](erp-financeiro-contas-a-pagar.md)
- [Aprovações](erp-financeiro-aprovacoes.md)
- [Financeiro](erp-financeiro.md)
