# Guia do usuário e ajuda contextual

Este diretório é a **fonte de verdade** da ajuda contextual do Amparius
(ADR 0057). Cada arquivo é uma página identificada por `help_id`, tem
frontmatter obrigatório e as oito seções fixas. O manifesto de cobertura fica em
[`docs/design/help-coverage.json`](../design/help-coverage.json).

Estado desta revisão (04/12/2026): páginas das telas **implementadas** nas três
superfícies. O gerador `scripts/help/build.mjs`, o lint e o gate de CI descritos
no ADR ainda não existem; a validação aqui é manual.

## Como ler e escrever

- O nome do arquivo é o `help_id` e precisa bater com o frontmatter.
- Seções, sempre nesta ordem: **Propósito**, **Quando usar**, **Campos**,
  **Ações**, **Estados**, **Erros**, **Permissões**, **Telas relacionadas**.
  Quando não se aplica, o corpo diz explicitamente "Não se aplica.".
- Não há valor fiscal (alíquota, CST, NCM, CFOP, código de serviço) como
  afirmação: a página pode nomear o campo e dizer que o valor vem do motor e da
  tabela datada.
- Exemplos usam "Funerária Exemplo" e CNPJ 00.000.000/0001-00. Nada de PII.
- `version` só cresce; `index-version.txt` cresce quando qualquer página muda.

## Índice por aplicação

### Control plane (`web/control-plane`)

| `help_id` | `screenId` | Estado | Spec |
|---|---|---|---|
| [control-plane-contexto-ativo](control-plane-contexto-ativo.md) | `cp.context` | partial | CP-02 |
| [control-plane-empresas](control-plane-empresas.md) | `cp.companies` | partial | CP-04 |
| [control-plane-licencas](control-plane-licencas.md) | `cp.entitlements` | published | CP-05 |
| [control-plane-detalhe-licenca](control-plane-detalhe-licenca.md) | `cp.entitlement-detail` | published | CP-06 |
| [control-plane-auditoria](control-plane-auditoria.md) | `cp.audit` | published | CP-09 |
| [control-plane-visao-geral](control-plane-visao-geral.md) | `cp.dashboard` | planned (rascunho) | CP-03 |

Telas planejadas sem página: `cp.login`, `cp.ai`, `cp.users`.

### ERP web (`web/staging/app`)

| `help_id` | `screenId` | Estado |
|---|---|---|
| [erp-login](erp-login.md) | `erp.login` | published |
| [client-web-navegacao-modulos](client-web-navegacao-modulos.md) | `erp.home` | published |
| [erp-financeiro](erp-financeiro.md) | `erp.finance` | published |
| [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md) | `erp.finance.cash` | partial |
| [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md) | `erp.finance.cash.open` | published |
| [erp-financeiro-caixa-movimento](erp-financeiro-caixa-movimento.md) | `erp.finance.cash.movement` | published |
| [erp-financeiro-caixa-fechar](erp-financeiro-caixa-fechar.md) | `erp.finance.cash.close` | published |
| [erp-financeiro-caixa-tolerancia](erp-financeiro-caixa-tolerancia.md) | `erp.finance.cash.tolerance` | published |
| [erp-financeiro-pontos-caixa](erp-financeiro-pontos-caixa.md) | `erp.finance.cash.points` | published |
| [erp-financeiro-parcelas](erp-financeiro-parcelas.md) | `erp.finance.titles` | published |
| [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md) | `erp.finance.payments` | published |
| [erp-financeiro-estorno-baixa](erp-financeiro-estorno-baixa.md) | `erp.finance.payments.reversal` | published |
| [erp-financeiro-contas-a-receber](erp-financeiro-contas-a-receber.md) | `erp.finance.receivables` | published |
| [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md) | `erp.finance.payables` | published |
| [erp-financeiro-contas-bancarias](erp-financeiro-contas-bancarias.md) | `erp.finance.bank-accounts` | published |
| [erp-financeiro-contas-bancarias-nova](erp-financeiro-contas-bancarias-nova.md) | `erp.finance.bank-accounts.create` | published |
| [erp-financeiro-aprovacoes](erp-financeiro-aprovacoes.md) | `erp.finance.approvals` | published |
| [erp-funerario](erp-funerario.md) | `erp.funeral` | partial |
| [erp-catalogo](erp-catalogo.md) | `erp.catalog` | partial |
| [erp-estoque](erp-estoque.md) | `erp.inventory` | partial |
| [erp-configuracoes](erp-configuracoes.md) | `erp.settings` | published |
| [administracao-acessos-rbac](administracao-acessos-rbac.md) | `erp.access.groups` | published |
| [erp-acessos-grupo-criar](erp-acessos-grupo-criar.md) | `erp.access.group.create` | published |
| [erp-acessos-grupo-editar](erp-acessos-grupo-editar.md) | `erp.access.group.edit` | published |
| [erp-acessos-usuarios](erp-acessos-usuarios.md) | `erp.access.users` | published |
| [erp-acessos-usuario-convidar](erp-acessos-usuario-convidar.md) | `erp.access.user.invite` | published |
| [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md) | `erp.access.user.links` | published |
| [erp-acessos-ativacao-conta](erp-acessos-ativacao-conta.md) | — (flow) | published |
| [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md) | `erp.entitlement.blocked` | published |
| [reclassificacao-centro-custo-titulo](reclassificacao-centro-custo-titulo.md) | — (flow) | published |


### Desktop (`client/src/ui`)

| `help_id` | `screenId` | Estado |
|---|---|---|
| [cliente-painel-dia](cliente-painel-dia.md) | `CL-01` | published |
| [cliente-atendimento-funeral](cliente-atendimento-funeral.md) | `CL-02` | published |
| [cliente-ordens-servico](cliente-ordens-servico.md) | `CL-03` | published |
| [cliente-sincronizacao](cliente-sincronizacao.md) | `CL-05` | published |
| [cliente-revisao-conflito](cliente-revisao-conflito.md) | `CL-05.review` | published |

Tela planejada sem página: `cliente-offline-contingencia` (`CL-04`).

## Lacunas declaradas

Estas páginas ainda estão fora do corpus de ajuda (sem frontmatter nem oito
seções) e **não** entram no manifesto nesta fatia. São runbooks operacionais ou
artigos de jornada e formam a dívida de "página órfã" que a HELP-01A precisa
resolver (classificar como `kind: flow`, mover para `docs/operations/` ou
aposentar):

- `authentication.md`
- `auditoria-lgpd.md`
- `fiscal-nfse.md`
- `funeral-atendimento.md` (overlaps CL-02/CL-03)
- `ia-control-plane.md` (describes CP-07, not implemented)
- `operacao-staging.md` (operational runbook)
- `relay-offline.md` (operational runbook)
