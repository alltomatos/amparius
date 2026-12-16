# Financeiro — decisão de 16/12/2026 sobre cancelamento de título

Ronaldo aprovou a regra: **“título cancelado cancela parcelas, mas não encerra débito automático”.** Ao cancelar um título, o sistema cancela suas parcelas. Um título cancelado não pode ficar com parcela em aberto. O débito automático, quando existente, permanece ativo.

A decisão resolve a dúvida registrada na [issue #349](https://github.com/alltomatos/amparius/issues/349) e no [cartão de decisão](https://trello.com/c/YdIsn2Ns). A implementação segue na fatia [Cancelar ou substituir título em Contas a pagar](https://trello.com/c/AcnbyNTq).

Na entrega da fatia, corrigir em homologação a parcela legada que ficou em aberto no título cancelado **Coroa de flores - QA 262 cancelado A**. Preservar os dados de teste e corrigir o estado da parcela sem excluir registros.

- Título: `01a26631-1540-7a3f-8c23-5dc21cb18f6e`
- Parcela: `01a26631-1542-72f5-88ce-804dcfac2592`
