---
help_id: erp-financeiro-contas-a-pagar
title: Contas a pagar: lista e detalhe
locale: pt-BR
version: 2
app: erp-web
module: finance
screen_id: erp.finance.payables
kind: screen
status: published
updated_at: 2026-12-11
keywords: [contas a pagar, fornecedor, vencimento, situação, cursor, detalhe, escopo, CNPJ]
related: [erp-financeiro, erp-financeiro-parcelas]
---

## Propósito

Mostra os títulos **a pagar** do escopo financeiro de CNPJs do usuário: as
obrigações da empresa com fornecedores e demais credores. A aba lista somente
títulos com direção "A pagar" já autorizados pelo escopo do usuário, permite
filtrar por situação e por intervalo de vencimento e abre o detalhe do título
com valor total, valor pago, saldo e parcelas.

## Quando usar

Para conferir o que a empresa tem a pagar em aberto, parcial ou já baixado, e
para escolher um título e abrir o detalhe antes de decidir a baixa de uma
parcela. A consulta não altera nada: a lista e o detalhe são somente leitura,
exceto pela ação de baixar parcela, que pertence ao fluxo de títulos.

Pré-requisitos: licença `finance` ativa, permissão `finance:read` e empresa
ativa resolvida. O resultado respeita o escopo financeiro de CNPJs do usuário
(`global` = todo o tenant; `restrito` = só os CNPJs atribuídos). A lista já vem
filtrada pelo escopo; um título fora dele não abre.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Situação (filtro) | não | Todas as situações, Em aberto, Parcial, Baixado ou Cancelado | Em aberto |
| Vencimento de (filtro) | não | data civil no seletor do navegador | 01/12/2026 |
| Vencimento até (filtro) | não | data civil no seletor do navegador | 31/12/2026 |
| Vencimento (coluna) | não (exibição) | data | 10/12/2026 |
| Descrição (coluna) | não (exibição) | texto; é o link para o detalhe | Serviço de velório |
| Contraparte (coluna) | não (exibição) | nome opcional; sem nome, "Contraparte não resolvida" | Funerária Exemplo |
| Situação (coluna) | não (exibição) | Em aberto, Parcial, Baixado ou Cancelado | Em aberto |
| Valor (coluna) | não (exibição) | reais, alinhado à direita | R$ 1.250,00 |
| Total da página | não (exibição) | soma dos valores da página, em reais | R$ 3.750,00 |
| Valor total, pago e saldo (detalhe) | não (exibição) | reais | R$ 1.200,00 / R$ 300,00 / R$ 900,00 |
| Parcelas (detalhe) | não (exibição) | número, vencimento, valor, pago, saldo, situação e ações | Parcela 2 · 10/12/2026 |

O nome da contraparte é um campo opcional: quando a parte é resolvida no
tenant, a API devolve `party_name` e a lista mostra esse nome na coluna; quando
o nome não vem, a coluna mostra "Contraparte não resolvida". A resolução é do
servidor, não da tela. As datas de filtro são civis: a data informada chega ao
servidor sem deslocar um dia por causa de fuso horário.

## Ações

- **Filtrar por situação** — escolha uma situação; a lista volta à primeira
  página e consulta de novo. "Todas as situações" remove o filtro.
- **Filtrar por vencimento** — informe "Vencimento de", "Vencimento até" ou os
  dois. Se a data inicial for posterior à final, a tela mostra "A data inicial
  deve ser anterior ou igual à final." e não faz a consulta.
- **Anterior** e **Próxima** — paginação por cursor do servidor. "Próxima" fica
  desabilitada quando não há mais páginas; "Anterior" usa o cursor guardado da
  página anterior.
- **Abrir detalhe** — clique na descrição do título. O endereço passa a levar o
  identificador do título.
- **Voltar para a lista de títulos** — o link do topo do detalhe devolve à aba
  Contas a pagar com a situação, as duas datas, a página e o cursor
  preservados.
- **Baixar parcela** — no detalhe de um título a pagar, cada parcela com saldo
  oferece a baixa para quem tem `finance:write`; o formulário e as mensagens
  são os mesmos descritos em [erp-financeiro-parcelas](erp-financeiro-parcelas.md).

## Estados

- `carregando`: a tabela fica com `aria-busy` e linhas de esqueleto enquanto a
  primeira consulta acontece. No detalhe, o cabeçalho carrega primeiro; as
  parcelas e o histórico só consultam depois de o título carregar e confirmar
  a direção "A pagar".
- `sucesso`: linhas da página preenchidas e total da página calculado.
- `vazio`: "Nenhum título para os filtros escolhidos." com `role=status`.
- `erro`: "Não foi possível carregar os títulos." com o botão "Tentar
  novamente"; no detalhe, "Não foi possível carregar os dados." com nova
  tentativa.
- `atualizando`: a linha de paginação mostra "· atualizando…" sem apagar as
  linhas já exibidas.
- `datas invertidas`: alerta "A data inicial deve ser anterior ou igual à
  final." e nenhuma consulta nova.
- `título de outra direção`: ao abrir por link direto um título a receber, o
  detalhe mostra "Este título não pertence a esta aba." e não exibe saldo,
  parcelas, histórico nem ações; o link de volta continua disponível.
- `sem permissão`: "Você não tem permissão para consultar contas a pagar."
- `troca de CNPJ`: a lista recomeça na primeira página, sem cursor, situação
  nem datas do CNPJ anterior.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | volta ao login |
| `PERMISSION_DENIED` | falta `finance:read` | "Você não tem permissão para consultar contas a pagar." |
| `FINANCE_REFERENCE_NOT_FOUND` | título inexistente **ou** fora do escopo de CNPJs do usuário | "Título não encontrado" com o link "Voltar para a lista de títulos" |
| `FINANCE_SCOPE_DENIED` | empresa ativa fora do escopo financeiro do usuário (403) | no detalhe, "Você não tem permissão para ver este título"; na lista, a mensagem de erro com nova tentativa |
| `UNAVAILABLE` | financeiro indisponível | "Não foi possível carregar os títulos." com nova tentativa |

## Permissões

Exige `finance:read` para listar e abrir o detalhe; `finance:write` para baixar
parcela. A lista e o detalhe respeitam o escopo financeiro de CNPJs do usuário:
no escopo `restrito`, só aparecem títulos dos CNPJs atribuídos; no `global`,
todo o tenant. Um título fora do escopo responde como inexistente ("Título não
encontrado"), para não revelar que ele existe. A tela não amplia o escopo por
conta própria.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
