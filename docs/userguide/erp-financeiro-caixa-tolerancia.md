---
help_id: erp-financeiro-caixa-tolerancia
title: Tolerância de caixa
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.cash.tolerance
kind: screen
status: published
updated_at: 2026-12-17
keywords: [tolerância, diferença, fechamento, aprovação, vigência, caixa, lote]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-fechar, erp-financeiro-aprovacoes]
---

## Propósito

Abra **Financeiro → Caixa → Tolerância**. A seção aparece para quem tem permissão para configurar a tolerância. Selecione **Fechamento de sessão** ou **Fechamento de lote** e a data da consulta. A tolerância efetiva mostra o valor usado na data e a origem da regra.

## Quando usar

Use a consulta para conferir o valor e a origem da regra para uma data.

## Campos

Quando a configuração por empresa ou ponto está disponível, escolha a origem. Para uma sessão, a regra do ponto tem prioridade sobre a da empresa, que tem prioridade sobre a da organização. Para um lote, a consulta começa pela empresa. Se nenhuma regra estiver vigente, o limite efetivo é zero e a origem indica **Sem regra vigente**.

## Ações

Em **Nova regra**, informe o limite em reais e a data inicial. A data final é opcional e, quando preenchida, inclui o último dia indicado. As datas seguem o calendário de São Paulo. A gravação depende da permissão sobre a empresa alvo ou sobre a organização, conforme a origem.

Para encurtar uma vigência, use **Editar vigência**. Para substituir o limite, encerre a vigência anterior e cadastre outra regra com início a partir do dia seguinte. Uma regra igual na mesma data não pode sobrepor a vigência anterior. Se a versão mudou ou a gravação ficou incerta, confira a lista antes de tentar novamente.

## Estados

A tolerância que foi aplicada ao fechamento fica registrada com sua origem. Um valor zero com **Sem regra vigente** representa uma política avaliada. **Sem registro** indica um fechamento ou pedido legado sem esse dado.

## Erros

Se a aplicação não confirmar uma gravação, consulte a regra na data informada antes de repetir.

## Permissões

Em **Aprovações**, a decisão requer outro operador autorizado. O fechamento com pedido aprovado é concluído pelo fluxo **Concluir fechamento**. Pedidos cuja autoria de fechamento não pôde ser confirmada ficam bloqueados. A aprovação de fechamento offline está suspensa.

## Telas relacionadas

- [Fechar caixa com valor contado](erp-financeiro-caixa-fechar.md)
- [Aprovações financeiras](erp-financeiro-aprovacoes.md)
