---
help_id: reclassificacao-centro-custo-titulo
title: Reclassificar o centro de custo de um título
locale: pt-BR
version: 1
app: erp-web
module: finance
screen_id: null
kind: flow
status: published
updated_at: 2026-12-04
keywords: [centro de custo, reclassificação, título, auditoria]
related: [erp-financeiro-parcelas, caixa-sessoes-e-conciliacao]
---

## Propósito

Troca o centro de custo de um título financeiro que já existe. A mudança nunca é
silenciosa: fica registrada na trilha de auditoria com o centro anterior, o novo
centro e o motivo.

## Quando usar

Quando a classificação de um título ficou errada ou a empresa passou a usar
outro centro. A operação é da empresa ativa e exige um título já existente.

Pré-requisitos: `finance:write`, título conhecido e a versão atual lida por
consulta ou tela. **Ainda não existe tela para esta ação** (issue #147 /
FIN-01D): o fluxo é feito pela API e este artigo orienta a tela futura e o
assistente de IA.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Título | sim | identificador do título na rota | 01996a1e-… |
| Centro de custo | não | centro da empresa do contexto; vazio remove o centro | centro-administrativo |
| Versão esperada | sim | inteiro lido antes da alteração | 7 |
| Motivo | sim | código controlado: minúsculas, números e `_` | correcao_classificacao |
| Chave de idempotência | sim | gerada pelo cliente, uma por tentativa | — |

Não use texto livre no motivo nem inclua dado pessoal.

## Ações

- **Reclassificar** — envia a nova classificação com a versão esperada e a
  chave de idempotência.
- **Limpar o centro** — enviar o campo de centro vazio remove o centro do
  título.
- **Repetir após timeout** — reusa a mesma chave; não duplica a alteração nem
  cria nova auditoria.

## Estados

- `sucesso`: `200` com o título e a nova `version`.
- `repetição idempotente`: `200` com o mesmo resultado, sem novo evento de
  auditoria.
- `versão vencida`: `409` e o título precisa ser relido.
- `conflito de chave`: `409` quando a mesma chave é usada com outro título ou
  destino.

## Erros

| Situação | Resposta | O que fazer |
|---|---|---|
| Título reclassificado | `200` com o título e a nova `version` | Nada. |
| Repetição com a mesma chave e o mesmo destino | `200`, mesmo resultado, sem nova auditoria | Nada. |
| Versão desatualizada | `409 VERSION_CONFLICT` | Recarregue o título e tente de novo. |
| Mesma chave com outro título ou destino | `409 IDEMPOTENCY_CONFLICT` | Gere uma chave nova. |
| Centro de outra empresa ou título de outro tenant | `404` ou erro de validação | Escolha um centro da empresa atual. |
| Campo ausente ou motivo fora do padrão | `400 VALIDATION_ERROR` | Corrija o campo. |

Contrato: [finance-titles-payments-v1](../contracts/finance-titles-payments-v1.md).
Decisão: [ADR 0054 §5](../adr/0054-centro-custo-por-cnpj.md).

## Permissões

Exige `finance:write`. A alteração é registrada com ator, motivo e os dois
centros; sem a permissão, a API recusa e nada é gravado.

## Telas relacionadas

- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
