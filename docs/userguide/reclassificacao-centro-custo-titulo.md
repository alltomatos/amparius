---
help_id: reclassificacao-centro-custo-titulo
title: Reclassificar o centro de custo de um título
locale: pt-BR
version: 4
app: erp-web
module: finance
screen_id: null
kind: flow
status: published
updated_at: 2026-12-16
keywords: [centro de custo, reclassificação, título, auditoria, histórico, troca de empresa, sem centro, centro indisponível]
related: [erp-financeiro-contas-a-pagar, erp-financeiro-contas-a-receber, erp-financeiro-parcelas, caixa-sessoes-e-conciliacao]
---

## Propósito

Mostra e troca o centro de custo de um título financeiro que já existe, no
detalhe do título (Contas a pagar ou Contas a receber). A mudança nunca é
silenciosa: fica registrada na trilha de auditoria com o centro anterior, o
novo centro, o motivo, quem fez e quando. Valor, saldo e histórico de baixas do
título não mudam.

## Quando usar

Quando a classificação de um título ficou errada ou a empresa passou a usar
outro centro. A operação vale para a **empresa do título**: a empresa ativa na
tela precisa ser a mesma do título.

Pré-requisitos: `finance:read` para ver o centro, escolher o destino e abrir o
histórico; `finance:write` para ver o botão **Alterar centro de custo**.

## Campos

**No detalhe do título**

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Centro de custo (exibição) | não | nome do centro; "Sem centro" quando não há; "Nome (inativo)" quando o centro foi desativado; "Centro indisponível" quando o nome não pode ser exibido | Administrativo |

**Diálogo "Alterar centro de custo"**

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Centro de custo | sim (escolha) | lista dos centros **ativos** da empresa do título; a primeira opção é "Sem centro de custo", que remove o centro; a lista carrega 100 por vez, com "Carregar mais" | Administrativo |
| Motivo | sim | Correção de cadastro, Mudança de classificação, Centro de custo desativado ou Outro; o motivo gravado é um código, sem texto livre | Mudança de classificação |
| De → Para | não (exibição) | resumo ao vivo: centro atual → centro escolhido | Sem centro → Administrativo |

Não há campo de texto livre: não escreva dado pessoal em nenhum lugar deste
fluxo.

**Histórico de centro de custo**

| Coluna | Formato | Exemplo fictício |
|---|---|---|
| Data e hora | horário de São Paulo, formato curto `dd/mm/aaaa, hh:mm` | 16/12/2026, 10:30 |
| Ator | nome de quem alterou; "Usuário indisponível" se não puder ser exibido | Usuária Exemplo |
| Antes → Depois | centro anterior → centro novo; "Sem centro" quando vazio, "Centro indisponível" quando o nome não pode ser exibido | Sem centro → Administrativo |
| Motivo | rótulo do motivo; "Motivo indisponível" se o código for desconhecido | Mudança de classificação |

## Ações

- **Alterar centro de custo** — abre o diálogo. O botão **Salvar** só habilita
  com um destino diferente do centro atual e um motivo escolhido. Ao salvar, o
  detalhe se atualiza e o histórico é recarregado.
- **Remover o centro** — escolha "Sem centro de custo" como destino.
- **Histórico de centro de custo** — abre ou fecha a lista de alterações, mais
  recentes primeiro, 50 por vez, com "Carregar mais".
- **Tentar novamente / Carregar mais** — aparecem na lista de centros e no
  histórico quando a carga falha ou há mais páginas.
- **Repetir após falha de rede** — a tela reusa a mesma chave de idempotência
  na nova tentativa; não duplica a alteração nem cria nova auditoria.

Na criação de uma conta, o mesmo campo opcional **Centro de custo** existe em
**Nova conta** de Contas a pagar e de Contas a receber (veja os guias dessas
telas).

## Estados

- `carregando`: "Carregando centros de custo…" e "Carregando histórico…".
- `sem centro`: o título mostra "Sem centro".
- `centro inativo`: o centro atual aparece como "Nome (inativo)"; ele continua
  exibido, mas não pode ser escolhido como destino.
- `centro indisponível`: o nome não pôde ser resolvido; a tela mostra "Centro
  indisponível".
- `título cancelado`: o botão fica indisponível com a mensagem "Título cancelado
  não permite reclassificação."
- `sem conexão`: o botão fica indisponível com "Alterar o centro de custo exige
  conexão com a internet."
- `sem empresa`: título sem empresa vinculada mostra "Este título está sem
  empresa vinculada."
- `histórico vazio`: "Nenhuma alteração de centro de custo registrada."
- `sucesso`: o título mostra o novo centro e a alteração entra no histórico.

## Erros

| Situação | Resposta | O que a tela diz | O que fazer |
|---|---|---|---|
| Empresa ativa diferente da empresa do título | `409 FINANCE_COMPANY_MISMATCH` | "Troque para a empresa do título no seletor de empresa e tente novamente." O diálogo permanece aberto com a mensagem, sem alterar nada. | Troque a empresa ativa pelo seletor e repita. O diálogo não fecha sozinho. Nada foi gravado. |
| Título sem empresa vinculada | `409 FINANCE_COMPANY_MISMATCH` sem empresa informada | "Este título está sem empresa vinculada." | Procure o suporte. |
| Título cancelado | `409 TITLE_CANCELLED` | "Título cancelado não permite reclassificação." | Nada a fazer; título cancelado não é reclassificado. |
| Versão desatualizada | `409 VERSION_CONFLICT` | "O registro foi alterado. Feche e abra novamente para usar a versão atual." O detalhe é atualizado, mas o diálogo mantém os dados antigos e **Salvar** fica desabilitado. | Feche e reabra o diálogo para carregar a versão atual e repita a alteração. |
| Mesma chave com outro destino | `409 IDEMPOTENCY_CONFLICT` | "A tentativa conflitou com outra alteração. Feche e reabra o diálogo para atualizar os dados." | Feche e reabra o diálogo. |
| Centro oculto, de outra empresa ou inexistente | `404` | "Centro indisponível" | Escolha outro centro da lista. |
| Campo ausente ou motivo fora do padrão | `400 VALIDATION_ERROR` | "Confira o centro de custo e o motivo informados." | Corrija o campo. |
| Sem permissão ou fora do escopo | `403` (`FINANCE_SCOPE_DENIED` ou permissão) | "Você não tem permissão para consultar ou alterar o centro de custo." | Peça a permissão ao administrador. |
| Histórico indisponível | `404` | "Histórico indisponível para este título." | Confira se o título é visível para você. |
| Falha de carga | rede ou servidor | "Não foi possível carregar os dados do centro de custo." | Use "Tentar novamente". |

Contrato: `finance-titles-payments-v1`. Decisões: `ADR 0054 §5` e
`docs/design/financeiro-273-centro-de-custo.md`.

## Permissões

- Ver o centro, abrir o histórico e escolher o destino: `finance:read`, efetiva
  na empresa do título. Sem ela a tela mostra "Você não tem permissão para
  consultar ou alterar o centro de custo.".
- Alterar o centro: `finance:write` (o botão só aparece com ela) e empresa ativa
  igual à empresa do título.
- Um título oculto para o usuário responde como inexistente, para não revelar
  que ele existe.

## Telas relacionadas

- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [erp-financeiro-contas-a-receber](erp-financeiro-contas-a-receber.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
