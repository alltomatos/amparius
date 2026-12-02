# Reclassificar o centro de custo de um título

ID da ajuda: `reclassificacao-centro-custo-titulo`

Status: apenas API (issue #147 / FIN-01D). Ainda não existe tela nem cliente
web para esta ação; este guia descreve o comportamento que a tela futura e o
assistente de IA devem seguir.

## O que faz

Troca o centro de custo de um título financeiro que já existe. A alteração
nunca é silenciosa: fica registrada na trilha de auditoria com o centro
anterior, o novo centro e o motivo.

## O que informar

- **Título:** o identificador do título (na rota).
- **Centro de custo:** o novo centro, que precisa ser da empresa do contexto.
  Deixar vazio remove o centro do título.
- **Versão esperada:** a versão do título que você viu na tela ou na consulta.
- **Motivo:** um código da lista controlada (letras minúsculas, números e
  `_`, por exemplo `correcao_classificacao`). Não digite texto livre nem dados
  pessoais.
- **Chave de idempotência:** gerada pelo cliente, uma por tentativa de ação.
  Repetir o envio com a mesma chave não duplica a alteração.

Exige a permissão `finance:write`.

## Resultados e erros

| Situação | Resposta | O que fazer |
| --- | --- | --- |
| Reclassificado | `200` com o título e a nova `version` | Nada. |
| Repetição com a mesma chave e o mesmo destino | `200`, mesmo resultado, sem nova auditoria | Nada. |
| Versão desatualizada (alguém alterou antes) | `409 VERSION_CONFLICT` | Recarregue o título e tente de novo. |
| Mesma chave com outro título ou destino | `409 IDEMPOTENCY_CONFLICT` | Gere uma chave nova. |
| Centro de outra empresa ou título de outro tenant | `404` ou erro de validação | Escolha um centro da empresa atual. |
| Campo ausente ou motivo fora do padrão | `400 VALIDATION_ERROR` | Corrija o campo. |

Contrato: [finance-titles-payments-v1](../contracts/finance-titles-payments-v1.md).
Decisão: [ADR 0054 §5](../adr/0054-centro-custo-por-cnpj.md).
