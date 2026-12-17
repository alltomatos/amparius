---
help_id: erp-financeiro-contas-a-pagar
title: Contas a pagar: lista, detalhe, nova conta e retomada
locale: pt-BR
version: 9
app: erp-web
module: finance
screen_id: erp.finance.payables
kind: screen
status: published
updated_at: 2026-12-16
keywords: [contas a pagar, nova conta, contraparte, vencimento, parcelamento, duplicata, idempotência, escopo, CNPJ, aprovação, retomada, centro de custo]
related: [erp-financeiro, reclassificacao-centro-custo-titulo, erp-financeiro-parcelas, erp-financeiro-aprovacoes, erp-financeiro-pagamentos, erp-financeiro-estorno-baixa]
---

## Propósito

Mostra os títulos **a pagar** do escopo financeiro de CNPJs do usuário: as
obrigações da empresa com fornecedores e demais credores. A aba lista somente
títulos com direção "A pagar" já autorizados pelo escopo do usuário, permite
filtrar por situação e por intervalo de vencimento, abre o detalhe do título
com valor total, valor pago, saldo e parcelas, mostra os pedidos de aprovação de baixa vinculados às
parcelas e cria uma conta a pagar pelo diálogo **Nova conta**. O histórico de
baixas do detalhe mostra o selo de estorno; saldos e situações são líquidos de
estornos.

## Quando usar

Para conferir o que a empresa tem a pagar em aberto, parcial ou já baixado,
para abrir o detalhe antes de decidir a baixa de uma parcela, para retomar uma
baixa aprovada acima do teto e para lançar uma obrigação nova sem sair da aba.
A lista e o detalhe apenas consultam; a gravação acontece nos diálogos **Nova
conta** e de **baixa de parcela** (ou **Retomar baixa**), que exigem
`finance:write`.

O detalhe não edita nem cancela título. A única alteração de valor é a baixa de
parcela — inclusive a retomada de uma baixa aprovada —, descrita nesta página
e em [erp-financeiro-parcelas](erp-financeiro-parcelas.md). Não existe, nesta
tela, ação de cancelar ou substituir um título.

Pré-requisitos: licença `finance` ativa, permissão `finance:read` e empresa
ativa resolvida; criar conta exige `finance:write`. O resultado respeita o
escopo financeiro de CNPJs do usuário (`global` = todo o tenant; `restrito` =
só os CNPJs atribuídos). A lista já vem filtrada pelo escopo; um título fora
dele não abre.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Situação (filtro) | não | Todas as situações, Em aberto, Parcial, Baixado ou Cancelado | Em aberto |
| Vencimento de (filtro) | não | data civil no seletor do navegador | 01/12/2026 |
| Vencimento até (filtro) | não | data civil no seletor do navegador | 31/12/2026 |
| Vencimento (coluna) | não (exibição) | data | 10/12/2026 |
| Descrição (coluna) | não (exibição) | texto; é o link para o detalhe | Serviço de velório |
| Contraparte (coluna) | não (exibição) | nome opcional; sem nome, "Sem contraparte" | Funerária Exemplo |
| Situação (coluna) | não (exibição) | Em aberto, Parcial, Baixado ou Cancelado | Em aberto |
| Valor (coluna) | não (exibição) | reais, alinhado à direita | R$ 1.250,00 |
| Total da página | não (exibição) | soma dos valores da página, em reais | R$ 3.750,00 |
| Valor total, pago e saldo (detalhe) | não (exibição) | reais | R$ 1.200,00 / R$ 300,00 / R$ 900,00 |
| Parcelas (detalhe) | não (exibição) | número, vencimento, valor, pago, saldo, situação e ações | Parcela 2 · 10/12/2026 |
| Aprovações da parcela (detalhe) | não (exibição) | um bloco por pedido de baixa a pagar encontrado no servidor: identificador, parcela, valor fixado, status e se já foi consumida | Pedido de aprovação · Parcela 2 · Aprovada · Aprovação ainda não consumida |
| Selo de estorno no histórico (detalhe) | não (exibição) | "Estornado" com motivo e data na baixa desfeita | Estornado · Duplicidade |
| Valor fixado na aprovação (retomada) | não (exibição) | reais; definido no pedido aprovado e não editável | R$ 450,00 |
| Forma de pagamento (retomada) | sim | Dinheiro, Pix, Transferência bancária, Cartão ou Boleto | Pix |
| Referência (retomada) | não | texto livre de até 200 caracteres | COMP-1234 |
| Data do pagamento (retomada) | não | data e hora no seletor do navegador, exibida como horário de Brasília; em branco, o servidor usa o momento do registro | 14/12/2026 10:00 |
| Composição oficial (retomada) | não (exibição) | calculada pelo servidor quando há data: principal em aberto, multa, juros, desconto e total devido | Principal R$ 450,00 · Total devido R$ 450,00 |

O nome da contraparte é um campo opcional: quando a parte é resolvida no
tenant, a API devolve o nome e a lista e o detalhe mostram esse nome; quando o
título não tem contraparte vinculada, a coluna mostra "Sem contraparte" e o
detalhe mostra "Sem contraparte". Isso significa título lançado sem parte
vinculada, não falha de dados. A resolução é do servidor, não da tela. As datas
de filtro são civis: a data informada chega ao servidor sem deslocar um dia por
causa de fuso horário.

**Nova conta: campos do formulário**

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar contraparte | não | texto livre; Enter ou "Buscar" consulta as contrapartes do tenant | Funerária Exemplo |
| Contraparte | não | lista com até 25 resultados, com nome e documento; a primeira opção é "Sem contraparte" | Funerária Exemplo · CNPJ 00.000.000/0001-00 |
| Valor (R$) | sim no modo à vista | reais com vírgula; a tela converte para centavos | 1.250,00 |
| Vencimento | sim no modo à vista | data civil no seletor do navegador | 10/12/2026 |
| Valor total (R$) | sim no modo parcelado | reais; precisa fechar com a soma das parcelas | 1.200,00 |
| 1º vencimento | sim no modo parcelado | data civil; também é o vencimento gravado no título | 10/01/2027 |
| Situação | não (fixa) | sempre "Em aberto" na criação; não é editável | Em aberto |
| Origem | sim | Compra (padrão) ou Manual | Compra |
| Centro de custo | não | lista dos centros ativos da empresa; a primeira opção é "Sem centro de custo" | Administrativo |
| Descrição | não | texto de até 500 caracteres | Serviço de velório |
| Parcelamento | sim | À vista (padrão) ou Parcelado | Parcelado |
| Valor da parcela N | sim no parcelado | reais, uma linha por parcela | 600,00 |
| Vencimento da parcela N | sim no parcelado | data civil, uma linha por parcela | 10/02/2027 |

No modo parcelado o topo do formulário passa a se chamar "Valor total (R$)" e
"1º vencimento", e cada linha recebe "Valor da parcela N" e "Vencimento da
parcela N", com o número da parcela no título do grupo. O campo de descrição
aparece no detalhe do título quando foi preenchido.

**Centro de custo (opcional).** Em **Nova conta**, o campo "Centro de custo"
lista os centros ativos da empresa e vem em "Sem centro de custo". Se nenhum
centro for escolhido, o título nasce sem centro. Sem `finance:read` na empresa, o
campo fica desabilitado com "Você não tem permissão para consultar ou alterar o
centro de custo.". No detalhe do título, a linha "Centro de custo" mostra o
nome, "Sem centro", "Nome (inativo)" ou "Centro indisponível", e permite
alterar o centro (diálogo com motivo e De → Para), abrir o histórico e, em
título cancelado, informa que a reclassificação não é permitida. O fluxo
completo está em [reclassificacao-centro-custo-titulo](reclassificacao-centro-custo-titulo.md).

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
  oferece a baixa para quem tem `finance:write`. O diálogo abre com **Tipo de
  baixa**: **Quitação total** (padrão), que usa o total devido calculado pelo
  servidor para a data, ou **Baixa parcial**, que pede o valor. Também pede
  forma de pagamento, referência opcional e data do pagamento (horário de
  Brasília); em Dinheiro, se houver sessão de caixa aberta do usuário, oferece
  vinculá-la. Antes de confirmar, confira a **Composição oficial calculada pelo
  servidor** — principal em aberto, multa, juros, desconto, total devido, dias
  de atraso, carência e regra aplicada. Mudar o tipo, o valor ou a data
  descarta a prévia anterior e bloqueia a confirmação até chegar a nova
  composição válida. Se o total devido for zero, a confirmação fica
  indisponível com a mensagem sobre o valor positivo.
- **Acima do teto de aprovação** — a tentativa de baixa não grava pagamento e
  cria (ou reaproveita, pela mesma chave) um pedido de aprovação. Na aba
  Contas a pagar o pedido aparece no bloco de aprovações da parcela, com
  status **Pendente** e o link **Ver pedido de aprovação**. Outro usuário com
  a permissão de decisão precisa aprovar em Aprovações; quem solicitou não pode
  decidir o próprio pedido.
- **Retomar baixa** — depois de o pedido ser aprovado por outro usuário, o
  solicitante vê o bloco da aprovação com status **Aprovada** e o botão
  **Retomar baixa**. O botão só aparece quando o usuário tem `finance:write`,
  está online, o título não está cancelado, a parcela tem saldo, a aprovação
  está aprovada, ainda não foi consumida e foi solicitada pelo próprio usuário
  logado. O diálogo **Retomar baixa** mostra o identificador do pedido e o
  **Valor fixado na aprovação**, que não pode ser alterado, e não tem campo de
  valor nem seletor de tipo de baixa. Você informa a forma de pagamento
  (obrigatória), a referência (opcional) e a data do pagamento (opcional,
  horário de Brasília). Com a data em branco, o envio não leva data e o
  servidor usa o momento do registro. Ao informar ou mudar a data, a tela
  consulta a prévia com o valor fixado e a data escolhida, descarta a
  composição anterior e desabilita a confirmação até receber uma composição
  válida; se a prévia falhar com conflito ou o valor calculado divergir do
  aprovado, mostra que a parcela está sem saldo ou que o saldo disponível não
  comporta o valor aprovado naquela data e não envia.
- **Envio incerto na retomada** — se o envio falhar sem resposta, a tela pede
  para tentar de novo no mesmo formulário para repetir a mesma solicitação;
  repetir mantém o mesmo corpo e a mesma chave, inclusive o `approval_id`, sem
  nova prévia. Depois de um sucesso, a tela mostra **Baixa registrada**, fecha
  o diálogo e atualiza saldo, parcelas, histórico e o bloco de aprovações; o
  pedido passa a mostrar **Aprovação consumida** e o botão de retomada deixa de
  aparecer.
- **Pedido já não disponível** — se outro envio consumir a aprovação antes ou
  se a parcela ficar sem saldo, o servidor recusa a retomada e a tela mostra a
  mensagem correspondente, sem gravar um segundo pagamento.
- **Voltar de Aprovações** — o link **Ver pedido de aprovação** abre o pedido
  na aba Aprovações com o título de origem; o link de volta do detalhe leva ao
  título na aba Contas a pagar. A decisão em Aprovações não executa o
  pagamento: quem retoma é o solicitante, nesta aba.
- **Estorno da baixa** — esta aba exibe o selo **Estornado** no histórico do
  título, mas não oferece a ação. Para estornar, abra
  [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md) e siga o
  [guia de estorno](erp-financeiro-estorno-baixa.md); a ação exige
  `finance:reverse_payment` e só vale para a baixa não estornada mais recente.
  Baixas legadas sem settlement aparecem em Pagamentos, mas não neste
  histórico.

**Nova conta**

- **Abrir** — o botão "Nova conta" fica no topo da aba e só aparece para quem
  tem `finance:write`. O "?" da ajuda não fica ao lado dele: é um só, no topo
  do conteúdo do Financeiro, logo abaixo das abas, e abre o guia da aba ativa
  (aqui, esta página, tanto na lista quanto no detalhe). O formulário é
  carregado na hora em que o diálogo abre; se esse carregamento falhar, a tela
  mostra "Não foi possível abrir o formulário. Tente novamente.".
- **Fechar sem gravar** — "Cancelar", Esc ou o clique fora do diálogo fecham o
  formulário e devolvem o foco ao botão "Nova conta". Enquanto um envio está em
  andamento o diálogo não fecha.
- **Buscar contraparte** — digite parte do nome e pressione Enter ou clique em
  "Buscar". A busca devolve até 25 contrapartes do tenant, com nome e documento.
  Sem resultado, "Nenhuma contraparte encontrada."; se a busca falhar, "Não foi
  possível buscar contrapartes.".
- **Escolher contraparte** — a contraparte é opcional: "Sem contraparte" cria o
  título sem parte vinculada. A busca é do servidor e do tenant; contraparte de
  outro tenant não aparece. Se a contraparte escolhida deixar de existir antes
  do envio, a resposta é 404 e nada é gravado.
- **À vista** — modo padrão: um valor e um vencimento; o título nasce com uma
  parcela do mesmo valor e vencimento.
- **Parcelado** — o topo vira "Valor total (R$)" e "1º vencimento"; cada linha
  tem "Valor da parcela N" e "Vencimento da parcela N". O formulário começa com
  duas linhas; "Adicionar parcela" acrescenta e "Remover parcela" apaga, ficando
  desabilitado com duas linhas. A soma das parcelas precisa ser exatamente igual
  ao valor total, em centavos: se não fechar, a tela mostra "A soma das parcelas
  deve ser igual ao valor da conta." e não envia nada.
- **Aviso de duplicata** — com contraparte, valor e vencimento preenchidos, a
  tela consulta o servidor e mostra "Títulos já lançados com esta contraparte,
  valor e vencimento", a contagem e links "Abrir título" para os títulos
  existentes (até 10 links). O aviso é consultivo e não impede salvar. Entram
  títulos em aberto, parciais e pagos; títulos cancelados ficam fora. A consulta
  se refaz 300 ms depois de o valor, o vencimento ou a contraparte mudarem e
  também ao sair do campo. Sem contraparte escolhida não há aviso, porque a
  comparação é por contraparte.
- **Salvar** — valida valor e datas, converte para centavos e envia o título em
  nome da empresa ativa. O botão vira "Salvando…" e o clique repetido não envia
  duas vezes. Em caso de sucesso, o diálogo fecha, o detalhe do título abre com
  saldo e parcelas e a lista fica com o link "Conta criada · abrir detalhe".
- **Repetir o envio** — cada envio usa uma chave de idempotência amarrada ao
  conteúdo. Se o envio falhar sem resposta e você salvar de novo sem alterar
  nada, a mesma chave é reaproveitada e o título não duplica; a mensagem pede
  "Salve novamente para consultar o resultado do mesmo envio". Depois de um
  sucesso, um novo lançamento igual gera outro título, e isso é o comportamento
  esperado.
- **Ajuda** — o "?" no topo do conteúdo do Financeiro abre este guia na aba
  Contas a pagar (lista e detalhe), e F1 abre o mesmo guia. Dentro do diálogo
  Nova conta, o "?" ao lado do título e F1 abrem esse mesmo guia; ele começa no
  topo, em "Propósito", e as instruções do formulário estão em "Ações", no
  trecho "Nova conta". Abrir a ajuda troca o endereço para
  `#/ajuda/erp-financeiro-contas-a-pagar`; fechar restaura a tela e o endereço
  de origem, com o foco de volta no "?". Fechar a ajuda com Esc mantém o
  diálogo de criação aberto com o que já foi preenchido e devolve o foco ao
  acionador do diálogo.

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
- `formulário aberto`: o foco vai para "Buscar contraparte"; situação "Em
  aberto", origem "Compra" e "À vista" já preenchidos; nada foi gravado.
- `buscando contraparte`: o botão mostra "Buscando…" e a busca anterior é
  descartada quando o texto muda.
- `duplicata`: aviso com a contagem e os links dos títulos existentes; salvar
  continua liberado.
- `verificação indisponível`: "Não foi possível verificar lançamentos
  semelhantes." e o envio continua liberado.
- `soma divergente`: "A soma das parcelas deve ser igual ao valor da conta.";
  nenhum envio. Valor ou data inválidos mostram "Confira o valor e o vencimento
  da conta e de cada parcela.".
- `salvando`: botão em "Salvando…", campos de dados desabilitados e diálogo que
  não fecha.
- `criado`: o diálogo fecha, o detalhe do título abre e a lista ganha o link
  "Conta criada · abrir detalhe".
- `envio incerto`: "Não foi possível confirmar o lançamento. Salve novamente
  para consultar o resultado do mesmo envio."; os campos de dados ficam
  bloqueados até o próximo envio e o botão Salvar continua disponível para
  repetir a mesma chave.
- `aprovações da parcela`: o bloco é consultado no servidor por parcela do
  título. Enquanto carrega, mostra o estado de carregamento; se a consulta
  falhar, mostra "Não foi possível carregar os dados." com nova tentativa.
  Pedido pendente, rejeitado, já consumido, de outro solicitante, de usuário
  sem `finance:write`, offline ou de parcela sem saldo aparece no bloco sem o
  botão **Retomar baixa**.
- `retomada aberta`: o diálogo **Retomar baixa** mostra pedido e valor
  fixado, sem campo de valor; a data começa em branco e a forma de pagamento
  em "Selecione". Nada foi gravado.
- `prévia da retomada`: com data preenchida, mostra "Calculando a composição
  da baixa…" e depois a composição oficial. Enquanto a prévia da data atual
  não chega ou é inválida, **Confirmar baixa** fica desabilitado; mudar a data
  apaga a composição anterior. Conflito na prévia mostra "A parcela está sem
  saldo ou o saldo disponível não comporta o valor aprovado nesta data." e
  mantém a confirmação bloqueada.
- `retomada em conflito de saldo`: a tela atualiza o saldo do título e da
  parcela, mostra "Esse valor é maior do que o saldo da parcela. Saldo atual:
  R$ ..." (ou que não foi possível consultar o saldo atual) e bloqueia a
  confirmação naquele diálogo; feche e reabra para conferir o estado
  atualizado.
- `retomada concluída`: "Baixa registrada", o diálogo fecha, saldo, histórico
  e parcelas são atualizados e o bloco da aprovação passa a mostrar "Aprovação
  consumida".
- `baixa estornada`: o histórico do detalhe mostra o selo **Estornado** e o
  saldo/situação exibidos já são líquidos do estorno; esta aba não oferece a
  ação de estornar.
- `baixa legada sem settlement`: aparece em Pagamentos, mas pode não aparecer
  no histórico do título.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | volta ao login |
| `PERMISSION_DENIED` | falta `finance:read` | "Você não tem permissão para consultar contas a pagar." |
| `PERMISSION_DENIED` | criação sem `finance:write` (403) | "Você não tem permissão para criar contas nesta empresa." |
| `FINANCE_REFERENCE_NOT_FOUND` | título inexistente **ou** fora do escopo de CNPJs do usuário | "Título não encontrado" com o link "Voltar para a lista de títulos" |
| `FINANCE_REFERENCE_NOT_FOUND` | criação com contraparte inexistente ou de outro tenant (404) | "Contraparte indisponível. Busque outra contraparte ou deixe o campo vazio." |
| `VALIDATION_ERROR` | criação com chave de idempotência ausente, vazia ou acima de 200 caracteres, ou corpo recusado (400) | "Confira os dados informados e tente novamente." |
| `IDEMPOTENCY_CONFLICT` | mesma chave de criação reutilizada com conteúdo divergente (409) | "O envio entrou em conflito com um lançamento anterior. Confira a lista antes de tentar novamente." |
| `IDEMPOTENCY_CONFLICT` | mesma chave de retomada reutilizada com dados diferentes (409) | "Esta tentativa já foi registrada com dados diferentes. Confira o histórico antes de continuar."; a confirmação fica bloqueada |
| `FINANCE_CONFLICT` | baixa ou retomada com valor acima do saldo, ou parcela sem saldo de principal (409) | na baixa, mensagem de saldo atual e formulário aberto; na retomada, "Esse valor é maior do que o saldo da parcela. Saldo atual: R$ ..." e confirmação bloqueada |
| `FINANCE_CONFLICT` | prévia da retomada com a data escolhida sem saldo que comporte o valor aprovado (409) | "A parcela está sem saldo ou o saldo disponível não comporta o valor aprovado nesta data."; sem envio |
| `APPROVAL_REQUESTER_MISMATCH` | outra pessoa, mesmo com `finance:write` e na mesma empresa, tenta retomar aprovação de outro solicitante (403) | "Somente quem solicitou a aprovação pode retomar esta baixa."; nenhum pagamento é gravado |
| `APPROVAL_ALREADY_USED` | aprovação já consumida por outro pagamento ou reutilizada com chave nova (409) | "Esta aprovação já foi usada em outra baixa."; nenhum pagamento é gravado |
| `APPROVAL_NOT_GRANTED` | pedido ainda pendente, rejeitado, de outro tenant ou com parcela/valor divergente da aprovação (409) | "A aprovação ainda não foi concedida para esta baixa." |

Quando o estado já é conhecido na carga da tela, o botão **Retomar baixa** não aparece para outro usuário, para aprovação consumida ou para pedido pendente ou rejeitado. As mensagens de tela de `APPROVAL_REQUESTER_MISMATCH`, `APPROVAL_ALREADY_USED` e `APPROVAL_NOT_GRANTED` aparecem quando esse estado muda entre a carga e o envio, por exemplo se outra aba consumir a aprovação ou se o vínculo do usuário mudar antes de confirmar; nesse caso o servidor recusa sem gravar pagamento.
| `FINANCE_SCOPE_DENIED` | empresa ativa fora do escopo financeiro do usuário (403) | no detalhe, "Você não tem permissão para ver este título"; na lista, a mensagem de erro com nova tentativa |
| `FINANCE_COMPANY_MISMATCH` | alteração de centro com a empresa ativa diferente da empresa do título (409) | "Troque para a empresa do título no seletor de empresa e tente novamente."; nada é gravado |
| `TITLE_CANCELLED` | alteração de centro em título cancelado (409) | "Título cancelado não permite reclassificação." |
| `FINANCE_UNAVAILABLE` | criação com serviço ou validação de contraparte indisponível (503) | "O serviço está indisponível. Tente salvar novamente."; nada é gravado |
| `UNAVAILABLE` | financeiro indisponível | "Não foi possível carregar os títulos." com nova tentativa |
| `—` | envio sem resposta do servidor (falha de rede) | "Não foi possível confirmar o lançamento. Salve novamente para consultar o resultado do mesmo envio." |

## Permissões

Exige `finance:read` para listar e abrir o detalhe; `finance:write` para baixar
parcela, retomar uma baixa aprovada e para ver e usar "Nova conta". Sem
`finance:write` o botão não aparece e a criação responde 403. A retomada exige
também que o usuário seja quem solicitou o pedido de aprovação: outro usuário
com `finance:write` vê o bloco da aprovação, mas não o botão, e o servidor
responde `403 APPROVAL_REQUESTER_MISMATCH` se a baixa for tentada com aquele
`approval_id`. Decidir o pedido em Aprovações exige a permissão de decisão do
tipo e não pode ser feito pelo próprio solicitante. O estorno exige a permissão
própria `finance:reverse_payment`, não implicada por `finance:write`, e é feito
no detalhe de Pagamentos. O título nasce na empresa ativa do contexto, que
precisa estar no escopo financeiro do usuário; fora do escopo a resposta é 403
`FINANCE_SCOPE_DENIED` e nada é gravado. A lista e o detalhe respeitam o mesmo
escopo: no `restrito`, só aparecem títulos dos CNPJs atribuídos; no `global`,
todo o tenant. Um título fora do escopo responde como inexistente ("Título não
encontrado"), para não revelar que ele existe. A tela não amplia o escopo por
conta própria. O centro de custo do título exige `finance:read` efetivo na empresa
do título para ser consultado e `finance:write` para ser alterado; o histórico
de centro de custo exige `finance:read`.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [reclassificacao-centro-custo-titulo](reclassificacao-centro-custo-titulo.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [erp-financeiro-aprovacoes](erp-financeiro-aprovacoes.md)
- [erp-financeiro-pagamentos](erp-financeiro-pagamentos.md)
- [erp-financeiro-estorno-baixa](erp-financeiro-estorno-baixa.md)
