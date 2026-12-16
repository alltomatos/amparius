---
help_id: erp-financeiro-pagamentos
title: Consultar pagamentos
locale: pt-BR
version: 7
app: erp-web
module: finance
screen_id: erp.finance.payments
kind: screen
status: published
updated_at: 2026-12-15
keywords: [pagamentos, baixas, filtros, cursor, detalhe, composição, juros, multa, desconto, contraparte, exportar, csv]
related: [erp-financeiro-estorno-baixa, erp-financeiro, erp-financeiro-contas-a-pagar, erp-financeiro-contas-a-receber, erp-financeiro-parcelas]
---

## Propósito

Mostra as baixas (pagamentos) já registradas em Contas a pagar e Contas a
receber, com filtros por período, método, direção e empresa, lista paginada e
detalhe com a composição registrada da baixa. Usuários autorizados podem
registrar o estorno integral no detalhe e exportar a lista filtrada em CSV.

## Quando usar

Abra **Financeiro → Pagamentos** para conferir o valor registrado, a forma de
pagamento, a direção, a contraparte e a data de uma baixa, ou para abrir o
detalhe e conferir a composição de principal, multa, juros e desconto quando
ela foi registrada. A consulta exige conexão com o
servidor.

Pré-requisitos: licença `finance` ativa, permissão `finance:read` e empresa
ativa resolvida. O resultado respeita o escopo financeiro de CNPJs do usuário
(`global` = todo o tenant, inclusive baixas antigas sem CNPJ; `restrito` = só
os CNPJs atribuídos, sem as baixas antigas sem CNPJ).

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Data inicial (filtro) | não | data civil no seletor do navegador, inclusiva no fuso de São Paulo | 05/12/2026 |
| Data final (filtro) | não | data civil no seletor do navegador, inclusiva no fuso de São Paulo | 06/12/2026 |
| Método (filtro) | não | Todos, Dinheiro, Pix, Transferência bancária, Cartão ou Boleto | Pix |
| Direção (filtro) | não | Todos, Entrada ou Saída | Saída |
| Empresa (filtro) | não | Todos ou uma empresa do escopo financeiro, exibida como "Nome · CNPJ mascarado"; aparece quando o usuário tem empresas financeiras na sessão | Funerária Exemplo · **************0001 |
| Data da baixa (coluna e detalhe) | não (exibição) | data e hora no fuso de São Paulo | 05/12/2026 00:00 |
| Contraparte (coluna e detalhe) | não (exibição) | nome resolvido no tenant; sem nome, "Não informado" | Fornecedor Exemplo |
| Método (coluna e detalhe) | não (exibição) | Dinheiro, Pix, Transferência bancária, Cartão ou Boleto | Pix |
| Direção (coluna e detalhe) | não (exibição) | Saída (a pagar) ou Entrada (a receber) | Saída |
| Valor (coluna e detalhe) | não (exibição) | reais | R$ 250,00 |
| Situação (coluna e detalhe) | não (exibição) | Registrado ou Estornado | Registrado |
| Ação (coluna) | não | link Ver pagamento com os oito primeiros caracteres do identificador | Ver pagamento 00000000 |
| Pagamento, Título, Parcela e Empresa (detalhe) | não (exibição) | identificadores | Pagamento 00000000 |
| Composição da baixa (detalhe) | não (exibição) | Baixa, Valor da baixa, Principal anterior, Principal restante, Multa calculada, Juros calculados, Desconto calculado, Multa paga, Juros pagos, Principal pago, Principal abatido sem pagamento, Encargos pagos, Total devido, Dias em atraso, Dias de carência, Regra de encargo, Versão da regra, Início dos juros e Calculado em | Valor da baixa R$ 250,00 |

O período usa datas civis inclusivas no fuso de São Paulo e aceita só uma das
pontas. O seletor **Empresa** mostra cada empresa do escopo financeiro como
"Nome · CNPJ mascarado" (por exemplo, Funerária Exemplo · **************0001)
quando a empresa é resolvida pela lista de empresas, que exige a permissão
`context:read`. O valor enviado à API continua sendo o identificador (UUID) da
empresa. Sem a permissão, em caso de erro ou se a empresa não for encontrada, o
seletor mostra o identificador. Quando a lista de empresas da sessão está vazia, o filtro não
aparece.

O detalhe exibe apenas os campos listados acima e a composição. A referência, a
conta bancária, a sessão de caixa, o principal em `principal_amount_cents` e o
identificador da contraparte (`party_id`) vêm na resposta da API, mas não são
exibidos nesta versão da tela.

A lista busca até 100 itens na primeira página (padrão do servidor; a tela não
tem seletor de quantidade) e o link **Ver pagamento** mostra os oito primeiros
caracteres do identificador. Em lotes com pagamentos no mesmo instante, dois
links podem exibir o mesmo prefixo; use data, valor e contraparte para
distinguir.

## Ações

- **Aplicar filtros** — envia os filtros preenchidos e recomeça a lista do
  início. Se a data inicial for posterior à final, a tela mostra "A data final
  deve ser igual ou posterior à inicial." e não aplica a consulta.
- **Exportar CSV** — com a conexão ativa, aplique os filtros desejados e
  selecione **Exportar CSV**. O arquivo inclui todas as baixas elegíveis no
  seu escopo financeiro. A exportação usa os filtros aplicados na lista e
  abrange todas as páginas. Confira o escopo exibido antes de exportar.
  A tela mostra apenas "Baixando CSV…" enquanto o arquivo é gerado, sem barra
  de progresso. Exportações grandes podem levar até **5 minutos**: o servidor
  renova o prazo de escrita a cada lote (até **15 segundos** por escrita) e
  encerra a exportação em **5 minutos** no total, contados após a validação dos
  filtros. Se a tentativa for interrompida (pelo prazo, pelo teto ou pela
  rede), nenhum arquivo é baixado e o aplicativo não oferece o CSV daquela
  tentativa; a mensagem pode dizer "Download interrompido. Se houver um
  arquivo, ele pode estar incompleto.", mas a tela não dispara download nesse
  caso. Use **Exportar CSV** novamente; para bases muito grandes, prefira
  filtrar por período. Depois de receber o CSV, confira o escopo solicitado e
  a data-base em São Paulo.
- **Carregar mais** — busca a página seguinte com o cursor opaco devolvido pelo
  servidor, mantendo os filtros, e acrescenta as linhas sem duplicar as já
  exibidas. O botão só aparece quando há próxima página e ignora cliques
  enquanto a busca está em andamento.
- **Ver pagamento** — abre o detalhe com o identificador do pagamento no
  endereço (`?id=`) e leva o foco para o título "Detalhe do pagamento".
- **Voltar para pagamentos** — devolve à lista e restaura o foco no link que
  abriu o detalhe. Os filtros aplicados são mantidos enquanto a tela
  permanece montada.
- **Trocar de empresa** — a lista é remontada: filtros, cursor e dados da
  empresa anterior são descartados; a consulta recomeça na empresa ativa.
- **Estornar baixa** — no detalhe, aparece só para quem tem
  `finance:reverse_payment` e para pagamento ainda não estornado. Abre o
  diálogo descrito em [erp-financeiro-estorno-baixa](erp-financeiro-estorno-baixa.md),
  com motivo obrigatório, nota opcional, estimativa de saldo/situação e
  confirmação. A consulta da lista e do detalhe continua somente leitura.
- **Ajuda** — o "?" do Financeiro e F1 abrem este guia na aba Pagamentos,
  inclusive no detalhe com `?id=`; abrir a ajuda troca o endereço para
  `#/ajuda/erp-financeiro-pagamentos` e fechar restaura a tela e o endereço de
  origem.

Para estornar uma baixa, consulte o [guia de estorno](erp-financeiro-estorno-baixa.md).
Listar pagamentos e abrir o detalhe são consultas. A exportação concluída
no servidor registra a ação de auditoria `finance.payments.exported` com
ator, filtros, escopo, quantidade de linhas e instante de geração.
Nomes, referências e notas ficam fora do registro de auditoria.

**Arquivo CSV**

O nome `pagamentos-AAAA-MM-DD.csv` usa a data civil da geração em São Paulo.
O arquivo usa UTF-8 com BOM, separador `;` e finais de linha CRLF.
Se o nome da contraparte ou a referência começar com `=`, `+`, `-`, `@`,
tabulação ou retorno de carro, o CSV recebe um apóstrofo antes desse valor
para neutralizar fórmulas de planilha. Sem resultados, o arquivo contém
apenas o cabeçalho. Valores opcionais ausentes ficam vazios.

As 39 colunas são agrupadas abaixo na ordem do arquivo.

| Colunas | Conteúdo |
|---|---|
| 1–5 | `id`, `installment_id`, `title_id`, `company_id`, `direction`: identificação e direção da baixa. |
| 6–14 | `party_id`, `party_name`, `amount_cents`, `principal_amount_cents`, `paid_at`, `method`, `reference`, `bank_account_id`, `cash_session_id`: contraparte, valores, data, método, referência e vínculos com banco e caixa. |
| 15–27 | `settlement_id`, `payment_amount_cents`, `principal_before_cents`, `principal_after_cents`, `penalty_total_cents`, `interest_total_cents`, `discount_total_cents`, `penalty_paid_cents`, `interest_paid_cents`, `principal_paid_cents`, `principal_written_off_cents`, `charges_paid_cents`, `total_due_cents`: composição da baixa, valores calculados e valores efetivamente pagos ou abatidos. |
| 28–33 | `days_late`, `grace_days`, `rule_id`, `rule_version`, `interest_from`, `computed_at`: atraso, carência, regra e datas do cálculo. |
| 34–39 | `reversed`, `reversal_id`, `reversal_reason_code`, `reversed_cents`, `principal_restored_cents`, `reversed_at`: situação, identificação, motivo, valores e instante do estorno. |

A tela apresenta valores em reais. As colunas `*_cents` usam centavos inteiros.
`paid_at`, `computed_at` e `reversed_at` são instantes UTC em RFC 3339.
`interest_from` é uma data civil `AAAA-MM-DD`.

## Estados

- `carregando`: a lista mostra "Carregando pagamentos…" com `role=status` e
  `aria-busy=true`; o detalhe mostra o mesmo estado enquanto busca o pagamento.
- `sucesso`: lista preenchida ou detalhe com os campos e a composição da baixa.
- `vazio`: "Nenhum pagamento encontrado." com `role=status`.
- `carregando mais`: o botão "Carregar mais" fica com `aria-busy` e não dispara
  segunda busca enquanto a primeira está em andamento.
- `offline`: "Sem conexão."; a consulta fica pausada e não há erro de rede
  exibido por cima do aviso.
- `filtro inválido`: alerta "A data final deve ser igual ou posterior à
  inicial." e a consulta anterior não é substituída pela inválida.
- `baixa legada sem settlement`: o detalhe mostra "Baixa legada sem composição
  registrada."; a baixa continua consultável e pode ser estornada, mas não
  aparece no histórico de baixas do título.
- `baixa estornada`: a situação mostra "Estornado" e o estorno vinculado; a ação
  de estorno deixa de aparecer.
- `detalhe focado`: ao abrir, o foco vai para o título da seção; ao voltar,
  volta para o link de origem.
- `sem permissão de leitura`: "Sem permissão para consultar pagamentos." sem
  consultar a API.
- `identificador inválido no endereço`: um `?id=` que não é UUID (por exemplo
  `?id=nao-e-uuid`) recebe 404 vazio da borda e a tela mostra "Pagamento não
  encontrado.".
- `idioma es-419`: os textos de Pagamentos usam fallback em pt-BR nesta
  versão; o débito de tradução está congelado.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `UNAUTHENTICATED` (401) | sessão expirada | "Sessão expirada."; sem botão de nova tentativa |
| `PERMISSION_DENIED` (403) | falta `finance:read` | "Sem permissão para consultar pagamentos."; sem botão de nova tentativa |
| `FINANCE_REFERENCE_NOT_FOUND` (404) | pagamento inexistente, de outro tenant, fora do escopo restrito ou identificador malformado no endereço (a borda devolve 404 vazio em vez de 400 `VALIDATION_ERROR`) | "Pagamento não encontrado."; sem botão de nova tentativa |
| `FINANCE_SCOPE_UNAVAILABLE` (503) | escopo financeiro não resolvido | "Consulta temporariamente indisponível." com "Tentar novamente" |
| `VALIDATION_ERROR` (400) | filtro, cursor ou identificador inválido | "Não foi possível consultar pagamentos." com "Tentar novamente" |
| `UNAVAILABLE` / falha do servidor | serviço indisponível | "Consulta temporariamente indisponível." com "Tentar novamente" |
| `—` | falha de rede sem resposta | "Não foi possível consultar pagamentos." com "Tentar novamente" |
| `—` | sem conexão | "Sem conexão." |
| `—` | período invertido no formulário | "A data final deve ser igual ou posterior à inicial."; nenhuma consulta é feita |

## Permissões

Exige `finance:read` para listar e abrir o detalhe. A ação **Estornar baixa**
exige a permissão própria `finance:reverse_payment`, que não é implicada por
`finance:write`; sem ela a tela permanece somente leitura. O servidor aplica o
escopo financeiro em toda consulta: no escopo global,
aparecem todos os pagamentos do tenant, inclusive legados sem CNPJ, e o filtro
**Empresa** restringe à empresa escolhida; no escopo restrito, a lista e o
detalhe ficam limitados aos CNPJs atribuídos e um pagamento fora do escopo
responde como inexistente (`404`), sem revelar que existe. A tela não amplia o
escopo por conta própria.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [erp-financeiro-contas-a-receber](erp-financeiro-contas-a-receber.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
