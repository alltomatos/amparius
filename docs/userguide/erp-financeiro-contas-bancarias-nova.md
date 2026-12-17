---
help_id: erp-financeiro-contas-bancarias-nova
title: Nova conta bancária
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.bank-accounts.create
kind: modal
status: published
updated_at: 2026-12-17
keywords: [nova conta bancária, saldo inicial, data do saldo, cadastrar conta, duplicidade]
related: [erp-financeiro-contas-bancarias, erp-financeiro-contas-a-pagar]
---

## Propósito

Cadastra uma conta bancária na **empresa ativa**, com saldo inicial informado manualmente.

## Quando usar

Para registrar uma conta corrente ou poupança que será usada na projeção de caixa e na baixa de parcelas. O saldo é digitado por você; não há extrato nem OFX. Data futura mantém o saldo fora do início da projeção até a data chegar.

## Campos

| Campo | Obrigatório | Regra |
| --- | --- | --- |
| Nome da conta | Sim | Até 120 caracteres. |
| Tipo de conta | Sim | Conta corrente ou Poupança. |
| Código do banco (opcional) | Não | Até 10 caracteres. |
| Agência (opcional) | Não | Até 20 caracteres. |
| Número da conta (opcional) | Não | Até 30 caracteres. |
| Saldo inicial (R$) | Sim | Até 13 dígitos e no máximo 2 casas decimais, com vírgula ou ponto. Não aceita negativo. |
| Data do saldo inicial | Sim | Escolhida no seletor de data; pode ser passada, hoje ou futura. |

## Ações

- **Salvar**: cria a conta, fecha o formulário e recarrega a lista ("Conta bancária criada.").
- **Cancelar**: fecha sem salvar.
- Em resultado incerto, **reenvie com os mesmos dados**: o sistema reconhece a repetição e evita criar a conta duas vezes.

## Estados

- Salvando…
- Formulário travado nos dados enviados quando a tentativa anterior não teve confirmação: "A tentativa anterior não teve confirmação. Reenvie os mesmos dados para evitar duplicidade."

## Erros

| Mensagem | Causa e ação |
| --- | --- |
| Confira os dados informados e o limite do saldo inicial. | Campo inválido ou saldo fora do limite. Corrija. |
| O valor excede o limite monetário suportado. | Informe um valor menor. |
| Já existe conta bancária com o mesmo banco, agência e número nesta empresa. | Duplicidade; use a conta existente. A comparação ignora apenas espaços nas pontas: pontuação e zeros à esquerda contam, então "27401-1" e "274011" são considerados contas diferentes. Digite sempre no mesmo formato do banco. |
| A empresa ativa mudou. Feche o formulário e tente novamente na empresa correta. | Você trocou de empresa durante o cadastro. |
| Esta tentativa conflitou com outro cadastro. Feche e reabra o formulário para atualizar os dados. | Recomece o cadastro. |
| Não foi possível confirmar se a conta foi criada. Tente novamente neste formulário para repetir a mesma solicitação. | Resultado incerto: reenvie sem alterar os dados. |
| O serviço financeiro está temporariamente indisponível. Tente novamente com os mesmos dados. | Tente de novo sem editar. |
| Empresa não encontrada no escopo financeiro. | A empresa está fora do seu escopo. |

## Permissões

Exige `finance:write` e conexão com a internet. Sem a permissão aparece "Você não tem permissão para cadastrar contas bancárias."

## Telas relacionadas

- [Contas bancárias](erp-financeiro-contas-bancarias.md)
- [Contas a pagar](erp-financeiro-contas-a-pagar.md)
