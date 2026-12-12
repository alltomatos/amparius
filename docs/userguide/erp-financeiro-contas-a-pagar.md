---
help_id: erp-financeiro-contas-a-pagar
title: Contas a pagar: lista, detalhe e nova conta
locale: pt-BR
version: 5
app: erp-web
module: finance
screen_id: erp.finance.payables
kind: screen
status: published
updated_at: 2026-12-12
keywords: [contas a pagar, nova conta, contraparte, vencimento, parcelamento, duplicata, idempotência, escopo, CNPJ]
related: [erp-financeiro, erp-financeiro-parcelas]
---

## Propósito

Mostra os títulos **a pagar** do escopo financeiro de CNPJs do usuário: as
obrigações da empresa com fornecedores e demais credores. A aba lista somente
títulos com direção "A pagar" já autorizados pelo escopo do usuário, permite
filtrar por situação e por intervalo de vencimento, abre o detalhe do título
com valor total, valor pago, saldo e parcelas e cria uma conta a pagar pelo
diálogo **Nova conta**.

## Quando usar

Para conferir o que a empresa tem a pagar em aberto, parcial ou já baixado,
para abrir o detalhe antes de decidir a baixa de uma parcela e para lançar uma
obrigação nova sem sair da aba. A lista e o detalhe apenas consultam; a
gravação acontece no diálogo **Nova conta**, que exige `finance:write`.

O detalhe não edita nem cancela título. A única alteração de valor é a baixa de
parcela, descrita em [erp-financeiro-parcelas](erp-financeiro-parcelas.md).
Não existe, nesta tela, ação de cancelar ou substituir um título.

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
| Descrição | não | texto de até 500 caracteres | Serviço de velório |
| Parcelamento | sim | À vista (padrão) ou Parcelado | Parcelado |
| Valor da parcela N | sim no parcelado | reais, uma linha por parcela | 600,00 |
| Vencimento da parcela N | sim no parcelado | data civil, uma linha por parcela | 10/02/2027 |

No modo parcelado o topo do formulário passa a se chamar "Valor total (R$)" e
"1º vencimento", e cada linha recebe "Valor da parcela N" e "Vencimento da
parcela N", com o número da parcela no título do grupo. O campo de descrição
aparece no detalhe do título quando foi preenchido.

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
| `FINANCE_SCOPE_DENIED` | empresa ativa fora do escopo financeiro do usuário (403) | no detalhe, "Você não tem permissão para ver este título"; na lista, a mensagem de erro com nova tentativa |
| `FINANCE_UNAVAILABLE` | criação com serviço ou validação de contraparte indisponível (503) | "O serviço está indisponível. Tente salvar novamente."; nada é gravado |
| `UNAVAILABLE` | financeiro indisponível | "Não foi possível carregar os títulos." com nova tentativa |
| `—` | envio sem resposta do servidor (falha de rede) | "Não foi possível confirmar o lançamento. Salve novamente para consultar o resultado do mesmo envio." |

## Permissões

Exige `finance:read` para listar e abrir o detalhe; `finance:write` para baixar
parcela e para ver e usar "Nova conta". Sem `finance:write` o botão não aparece
e a criação responde 403. O título nasce na empresa ativa do contexto, que
precisa estar no escopo financeiro do usuário; fora do escopo a resposta é 403
`FINANCE_SCOPE_DENIED` e nada é gravado. A lista e o detalhe respeitam o mesmo
escopo: no `restrito`, só aparecem títulos dos CNPJs atribuídos; no `global`,
todo o tenant. Um título fora do escopo responde como inexistente ("Título não
encontrado"), para não revelar que ele existe. A tela não amplia o escopo por
conta própria.

## Telas relacionadas

- [erp-financeiro](erp-financeiro.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
