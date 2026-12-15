---
help_id: erp-financeiro-estorno-baixa
title: Estornar uma baixa
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.payments.reversal
kind: modal
status: published
updated_at: 2026-12-14
keywords: [estorno, baixa, pagamento, motivo, nota, auditoria, saldo, situação, permissão, legado]
related: [erp-financeiro-pagamentos, erp-financeiro-parcelas, erp-financeiro-contas-a-pagar, erp-financeiro-contas-a-receber, caixa-sessoes-e-conciliacao]
---

## Propósito

Registra o estorno **integral e auditável** de uma baixa já registrada. A baixa
original e o settlement continuam preservados; o pagamento passa a mostrar o
selo **Estornado**, e o saldo e a situação da parcela e do título são
recalculados pelo servidor como líquidos do estorno. O estorno não cria
movimento de caixa automático.

## Quando usar

Abra **Financeiro → Pagamentos**, localize a baixa e use **Estornar baixa** no
detalhe. É preciso estar online, ter a permissão `finance:reverse_payment` e o
pagamento não pode ter sido estornado antes. Só a baixa efetiva mais recente
ainda não estornada da parcela pode ser estornada; se houver baixa posterior,
estorne-a primeiro.

Baixas legadas sem settlement aparecem em **Pagamentos** e podem ser estornadas
por esse caminho, mas não aparecem no histórico de baixas do título.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Motivo do estorno | sim | Duplicidade, Valor incorreto, Forma de pagamento incorreta, Conta incorreta, Erro operacional, Solicitação do cliente ou Outro | Duplicidade |
| Nota opcional | não | texto livre de até 500 caracteres; não aparece em log, auditoria ou evento | Confirmado com o comprovante |
| Valor da baixa | não (exibição) | reais | R$ 250,00 |
| Principal a restaurar | não (exibição) | reais | R$ 250,00 |
| Saldo estimado do título após o estorno | não (exibição) | reais, calculado a partir dos saldos atuais | R$ 1.000,00 |
| Situação estimada do título após o estorno | não (exibição) | Em aberto, Parcialmente pago ou Pago | Em aberto |
| Saldo estimado da parcela após o estorno | não (exibição) | reais | R$ 500,00 |
| Situação estimada da parcela após o estorno | não (exibição) | Em aberto, Parcialmente pago ou Pago | Em aberto |

A estimativa usa os dados atuais do título e das parcelas só para orientar a
confirmação. Ela não é o resultado garantido: se não puder ser calculada, a
tela avisa que o servidor validará e calculará o resultado ao confirmar.

## Ações

1. No detalhe do pagamento, selecione **Estornar baixa**. A ação não aparece sem
   `finance:reverse_payment` nem para pagamento já estornado.
2. Escolha o **Motivo do estorno** e preencha a **Nota opcional** se precisar.
3. Confira o valor da baixa, o principal a restaurar e, quando disponível, a
   estimativa de saldo e situação do título e da parcela após o estorno.
4. Selecione **Confirmar estorno**. Use **Cancelar** ou Escape para fechar sem
   enviar; o foco volta ao detalhe do pagamento.
5. **Ajuda** — o botão de ajuda do diálogo abre este guia em
   `#/ajuda/erp-financeiro-estorno-baixa`; fechar restaura o diálogo e o
   endereço de origem.

O envio usa `Idempotency-Key`. Se a resposta for inconclusiva, repetir no mesmo
diálogo mantém corpo e chave; se o servidor responder um erro conclusivo, a
tentativa seguinte usa chave nova. Não há estorno parcial nesta versão.

## Estados

- `estimando`: "Consultando os saldos para estimar o efeito do estorno."
  enquanto a projeção é carregada.
- `estimativa indisponível`: "Estimativa de saldo e situação indisponível. Se
  confirmar, o servidor validará o estorno e calculará o resultado.".
- `enviando`: o formulário fica ocupado, o botão de confirmação é desabilitado e
  o diálogo não fecha.
- `offline`: "Conecte-se à internet para estornar a baixa."; não envia.
- `nota longa`: "Revise o motivo e o limite de 500 caracteres da nota."; não
  envia.
- `sucesso`: o diálogo fecha, o pagamento mostra o selo **Estornado** com motivo
  e data, e as consultas de título, parcelas, contas a pagar/receber e caixa
  aplicáveis são atualizadas sem recarregar a página inteira.
- `baixa já estornada`: o detalhe não oferece **Estornar baixa** e mostra o
  estorno vinculado.
- `caixa em lote ativo`: o estorno fica bloqueado até o lote ser cancelado; os
  totais do lote não são alterados.
- `caixa fechado`: o snapshot esperado/contado/diferença permanece imutável; o
  estorno é registrado no pagamento e no título, sem `cash_movement` automático.
- `caixa aberto`: o esperado e o total por método passam a ser líquidos do
  estorno; a reconciliação mostra o efeito compensatório.
- `idioma es-419`: os textos do estorno usam fallback em pt-BR nesta versão; o
  débito de tradução está congelado.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `VALIDATION_ERROR` (400) | motivo ausente/inválido ou nota acima de 500 caracteres | "Revise o motivo e o limite de 500 caracteres da nota." |
| `401` | sessão expirada | "Sua sessão expirou. Entre novamente." |
| `403` | falta `finance:reverse_payment` ou acesso ao pagamento no escopo | "Você não tem permissão para estornar esta baixa." |
| `FINANCE_REFERENCE_NOT_FOUND` (404) | pagamento inexistente, de outro tenant ou fora do escopo restrito | "Pagamento indisponível para estorno." |
| `REVERSAL_NOT_LATEST` (409) | existe baixa não estornada posterior na mesma parcela | "Estorne primeiro a baixa mais recente da parcela." |
| `REVERSAL_ALREADY_EXISTS` (409) | pagamento já estornado | "Esta baixa já foi estornada." |
| `REVERSAL_CASH_SESSION_IN_BATCH` (409) | sessão de caixa do pagamento está em lote de conferência ativo | "O caixa desta baixa está em um lote de conferência ativo." |
| `IDEMPOTENCY_CONFLICT` (409) | chave reutilizada com corpo diferente | "A tentativa anterior conflita com este estorno. Tente novamente." |
| `FINANCE_CONFLICT` (409) | o estado da baixa mudou desde a abertura | "A situação da baixa mudou. Confira o pagamento e tente novamente." |
| `FINANCE_UNAVAILABLE` / `FINANCE_SCOPE_UNAVAILABLE` (503) | serviço ou escopo financeiro indisponível | "O Financeiro está temporariamente indisponível. Tente novamente." ou "O escopo financeiro está temporariamente indisponível. Tente novamente." |
| `—` | falha de rede sem resposta | "Não foi possível confirmar o resultado. Tente novamente." |

## Permissões

Exige `finance:reverse_payment`, permissão própria **não implicada por
`finance:write`**, e acesso ao pagamento dentro do escopo financeiro de CNPJs do
usuário. A permissão é semeada nos grupos `owner` e `admin`; concedê-la a outros
grupos é uma decisão explícita na matriz de acessos. Consultar a baixa e abrir o
detalhe continua exigindo `finance:read`.

## Telas relacionadas

- [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [erp-financeiro-contas-a-receber](erp-financeiro-contas-a-receber.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
