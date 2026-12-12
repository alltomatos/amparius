# Parecer de homologação — Aprovações em hml (`fd8ebb6`)

Data: 11/12/2026 · Testador de Homologação (hml.amparius.com)
Ambiente: API `fd8ebb6` na porta 18092, web `app-DPAZSATB.js`, catálogo 25, goose 75
(conforme o brief da publicação; a tela foi conferida em hml, sem acesso à VPS).
Escopo: fatia de Aprovações publicada agora — fila, detalhe, nomes, botões, empresa,
foco, console/CSP e regressão de Contas a pagar/Caixa.
Tenants usados: Amparius Funerária Homologação (matriz) e Amparius Filial
Homologação, ambos do tenant `01a22c81-…`.
Prints: `docs/qa/evidencias/approvals-fd8ebb6/` (7 arquivos). Sem segredos.

## Veredito

**APROVADO COM RESSALVAS.**

Os 7 itens do brief passam na tela: nomes aparecem como rótulo (não UUID), os
botões estão desabilitados de verdade para solicitante e somente leitura, o
aprovador com permissão decide e a decisão é registrada com o nome do decisor,
o motivo de empresa aparece e desabilita o botão, o foco vai ao título da seção
ao decidir e volta ao botão ao cancelar, e a regressão de Contas a pagar/Caixa
continua abrindo. Nenhum 5xx e nenhuma exceção JS/violação CSP foram observadas
nas ações e no reload; o entry `app-DPAZSATB.js` e o hash de CSP da borda
conferem.

As ressalvas não são regressões desta fatia, mas afetam a fila em uso real:
(1) pedidos de fechamento de caixa antigos continuam “Pendentes”, com botão
habilitado, e a decisão falha com mensagem genérica (409 não mapeado);
(2) na linha de outra empresa, a coluna “Empresa” mostra o id abreviado
(`01a251b9`) em vez do nome; (3) não existe página do guia do usuário para a
tela de Aprovações; (4) o contrato de aprovações não documenta o 409 de sessão
de caixa que não está mais pendente.

## Achados de teste (por item do brief)

### 1) Fila e detalhe com NOME e data — PASSA

- Fila (Pendentes): coluna “Solicitação” mostra `Ronaldo Davi` e
  `10/12/2026, 07:27` — nome, não os 8 caracteres do UUID.
  Evidência: `01-fila-solicitado-por-nome.png`.
- Detalhe de pedido aprovado (fechamento de caixa R$ 50,00, smoke):
  “Solicitado por” = `Ronaldo Davi`, “Solicitado em” = `11/12/2026, 23:03`;
  “Decidido por” = `Aprovador Homolog 0612`, “Decidido em” = `11/12/2026, 23:03`.
  Evidência: `02-detalhe-aprovado-nomes.png`.
- O horário exibido bate com o fuso de Fortaleza/São Paulo (UTC−3) do teste.

### 2) Botões por papel — PASSA (3 subcasos)

**a. Solicitante (Ronaldo), dono do pedido.** “Aprovar”/“Rejeitar” com
`disabled` nativo e motivo visível “Você solicitou este pedido e não pode
decidi-lo.”. Clique no botão desabilitado não abriu diálogo e não alterou a
tela. Tab a partir do link “Ver detalhe” da 1ª linha pulou os dois botões e caiu
no “Ver detalhe” da 2ª linha (`document.activeElement` = link seguinte),
provando que estão fora da ordem de tabulação.
Evidência: `01-fila-solicitado-por-nome.png`.

**b. Aprovador com permissão e empresa certa (`aprovador.homolog0612`).**
Botões habilitados nas linhas da matriz (`03-fila-aprovador-botoes-habilitados.png`).
Diálogo “Aprovar pedido” abre com motivo opcional e “Confirmar aprovação”
(`07-dialogo-confirmacao-aprovar.png`). A decisão de um `payment_release`
(R$ 800,00, referência `01a24d63-15fa-7286-b318-064ef0e6e322`) retornou 200:
aviso “Pedido aprovado.”, status “Aprovado”, “Decidido por Aprovador Homolog
0612” e “Decidido em 11/12/2026, 23:14”
(`04-decisao-aprovada-nomes-e-foco.png`).

**c. Somente leitura (`teste.filial0712`, grupo DEMO Filial 0712 — só
`finance:read`), empresa Filial.** Pedido de fechamento de caixa da Filial
aparece com os dois botões `disabled` e o motivo correto “Você não pode decidir
este pedido.”. Clique não abriu diálogo.
Evidência: `05-somente-leitura-botoes-desabilitados.png`.
Não foi necessário criar usuário novo; o usuário já existia e está registrado em
`D:\dados_hml_amparius.txt`.

### 3) Empresa fora do escopo — PASSA, com ressalva de rótulo

Com o aprovador vinculado só à matriz e “Ver de todas as empresas” marcado, o
pedido pendente da **Filial** aparece na fila. Os botões ficam `disabled` e o
motivo é “Você só pode decidir pedidos da empresa ativa.”, enquanto as linhas da
matriz seguem habilitadas. Evidência: `06-empresa-fora-do-escopo-motivo.png`.

Ressalva (baixa): na linha da Filial, a coluna “Empresa” mostra `01a251b9`
(id abreviado) em vez de “Amparius Filial Homologação”. É o fallback previsto no
desenho quando o nome não resolve (`ApprovalQueue.jsx`, `companyName`), mas para
quem decide isso é um rótulo opaco. O caso “usuário com escopo financeiro
restrito” (`financeScope=restricted`) não foi exercitado neste reteste — não
havia usuário com `finance:read` + permissão de aprovar + empresa ativa
diferente do escopo; ver “Não testado”.

### 4) Foco — PASSA

- Cancelar com o botão de origem habilitado: após “Cancelar”,
  `document.activeElement` = `BUTTON` com texto “Aprovar”, diálogo fechado.
- Decidir e fechar a confirmação: após a aprovação com refetch em voo, o botão
  de origem deixa de existir (status mudou) e o foco foi para o `H2` “Pedido de
  aprovação” (`document.activeElement` = `H2`), não para o `body`.
- Observação: o foco no `H2` não gera contorno visual no print, mas o elemento
  focado é o título da seção, como especificado.

### 5) Nome é só rótulo; autoaprovação continua recusada — PASSA (UI)

O pedido do próprio Ronaldo exibe o nome dele na coluna “Solicitação” e, na
mesma linha, os botões desabilitados com “Você solicitou este pedido e não pode
decidi-lo.”. Nenhum caminho de clique permite decidir o próprio pedido; a tela
não usa o nome para liberar ação. A recusa 403 `SELF_APPROVAL_NOT_ALLOWED` pelo
servidor não foi reexecutada neste reteste (já coberta no gate de `cf363ee`);
aqui o alvo era a tela.

### 6) Console/CSP e entry — PASSA, com qualificação

- Entry confirmado: `https://hml.amparius.com/dist/app-DPAZSATB.js`.
- CSP da borda conferida na resposta do documento:
  `script-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; …`
  — mesmo hash do build.
- Reload do detalhe: 39 recursos, **nenhum** com `responseStatus >= 400`; 0 5xx.
- Listener instalado antes da decisão (`error`, `unhandledrejection`,
  `securitypolicyviolation`, `console.error`): **0 exceção JS, 0 violação CSP**
  durante a interação, inclusive na tentativa que retornou 409.
- A ferramenta não reportou erro de página no reload.
- A única resposta não-2xx observada foi um **409 de negócio** ao tentar decidir
  um fechamento de caixa antigo (ver achado A1). Não é defeito da fatia.
- O `POST /v1/finance/titles/duplicates` → 404 pela borda (allowlist só GET) não
  foi exercitado; permanece como comportamento esperado do brief.

### 7) Regressão rápida — PASSA

- Contas a pagar: lista abriu com títulos e filtros; detalhe de um título abriu
  com “Parcelas” e “Histórico de baixas”.
- Caixa/sessões: aba abriu com a lista de sessões e o detalhe.
- Decisão por outro aprovador registrou: o `payment_release` de R$ 800,00
  solicitado por Ronaldo foi aprovado por `Aprovador Homolog 0612` e passou a
  “Aprovado” com nome e data do decisor (item 2b).

## Correlação entre módulos

- **Aprovações ↔ Caixa:** o pedido de fechamento da Filial criado no teste
  manteve a sessão aberta (“A sessão continua aberta até a decisão”) e aparece
  na fila com valor/diferença corretos. A decisão de um `cash_close` **válido**
  não foi concluída (só houve 409 em pedido obsoleto); o efeito “aprovar →
  fechar sessão” não foi provado nesta rodada.
- **Aprovações ↔ Identity:** nomes de solicitante e decisor resolvem pelo
  serviço do Identity e aparecem nos dois sentidos (lista e detalhe), sem UUID.
- **Aprovações ↔ Financeiro (títulos/parcelas):** o detalhe de `payment_release`
  mostra “Ir para Parcelas” e o pedido referencia a parcela; a repetição da baixa
  com o `approval_id` aprovado não foi executada (fora do alvo).
- **Aprovações ↔ auditoria/outbox:** não observável pela UI; não provado.
- **Multi-tenant:** nenhum dado de outro tenant apareceu. A Filial é do mesmo
  tenant e ficou corretamente separada pela empresa ativa.

## Performance e otimizações

Medições no navegador (rede local até hml):

- Carregamento da rota: TTFB 149 ms, `DOMContentLoaded` 420 ms; 52 recursos
  (33 scripts, 17 fetch, 1 CSS, 1 imagem).
- API: `GET /v1/finance/approvals?status=pending` 144 ms / 6,7 KB;
  `?status=approved` 147 ms / 8,5 KB; `GET /v1/finance/approvals` (detalhe) 267 ms
  / 16,1 KB; `GET /v1/companies` ~250–316 ms / 0,8 KB.
- Nenhum spinner longo, nenhuma resposta 429, nenhuma lista travando.

Sugestões (sem implementar):

- O endpoint de aprovações não tem cursor/paginação: a tela pagina 20 no cliente,
  mas baixa todos os pedidos do escopo. Com histórico grande, cresce linearmente.
  Um cursor (como nas outras listas) e filtro `kind` no servidor reduziriam
  payload e tempo.
- O detalhe baixa a lista inteira (`GET /v1/finance/approvals`) para exibir um
  pedido; um `GET /{id}` evitaria 16 KB por abertura (lacuna já registrada no
  contrato).
- 33 requisições de script no primeiro load: há espaço para consolidar chunks ou
  usar `modulepreload`, mas não é bloqueante.

## O que falta para o módulo ficar pronto

| # | Item | Severidade | Impacto na operação | Bloqueante? |
|---|---|---|---|---|
| A1 | Pedidos de `cash_close` antigos continuam “Pendentes”, com botão habilitado, mas a decisão retorna 409 e a tela mostra “Não foi possível registrar a decisão. Tente de novo.” (genérica). A sessão já não está pendente. | Alto (operacional) | Aprovador não consegue limpar a fila, não entende por que falhou e pode achar que o sistema está quebrado; a fila acumula ruído. | Não para esta fatia; **sim** para “módulo pronto”. Exige expiração/cancelamento automático, filtro ou mensagem específica (“sessão já encerrada”). |
| A2 | Linha de empresa fora da empresa ativa mostra id abreviado (`01a251b9`) na coluna “Empresa”. | Baixo | Decisor não identifica a empresa; precisa abrir o detalhe. | Não. |
| A3 | Sem página de guia do usuário para Aprovações (só a casca do Financeiro cita a aba). | Médio (documentação) | Atendente/aprovador não sabe quem decide, por que o botão está desabilitado, o que é “Ver de todas as empresas”, o que acontece ao aprovar. | Não para o código; sim para a entrega documentada. |
| A4 | Contrato `finance-approvals-v1.md` não lista o 409 de sessão de caixa não pendente nem mensagem de UI para ele. | Médio (contrato) | Cliente não mapeia o código; suporte não sabe distinguir falha de negócio de erro genérico. | Não; corrigir contrato + mapa de erro. |
| A5 | Sem `GET /v1/finance/approvals/{id}`; detalhe depende da lista completa. | Baixo (desempenho) | Abertura de detalhe mais pesada com histórico grande. | Não. |
| A6 | Filtro por tipo é só no cliente; a API não aceita `kind`. | Baixo (escalabilidade) | Com muitos tipos, a lista cresce e o filtro não reduz a consulta. | Não. |
| A7 | Nota da decisão não é exibida em lugar nenhum (Q5 do desenho). | Baixo (produto) | Quem aprova não vê a justificativa registrada. | Não; decisão de produto já registrada como pendência. |

## Gaps e atualizações de documentação

Conferência só de leitura em `docs/` e `AGENTS.md`.

1. **DOC AUSENTE — guia do usuário de Aprovações.** `docs/userguide/` tem
   `erp-financeiro.md` (casca, cita a aba e que ela desmonta ao sair) e páginas
   de caixa/parcelas/contas a pagar, mas **não** há página da tela de
   Aprovações. O que a tela faz (fila, filtros, nomes, motivos de bloqueio,
   confirmação, foco, empresa ativa) só está em `docs/design/fin-approval-queue-screen.md`,
   que é desenho, não guia. Ação sugerida: criar `erp-financeiro-aprovacoes.md`
   (Documentação e Userguide), com print dos botões desabilitados e do diálogo.

2. **DOC INCOMPLETA — contrato de aprovações.** `docs/contracts/finance-approvals-v1.md`
   §`POST /decision` lista em “Erros” apenas `VALIDATION_ERROR`,
   `COMPANY_NOT_ALLOWED`, `SELF_APPROVAL_NOT_ALLOWED`,
   `FINANCE_REFERENCE_NOT_FOUND` e `APPROVAL_ALREADY_DECIDED`. O texto diz que
   a decisão revalida o recurso de Caixa (linhas 102-104), mas o 409
   `CASH_SESSION_APPROVAL_NOT_PENDING` (código existente em
   `approval_http.go`) não está na tabela. Foi exatamente o comportamento
   observado no achado A1. Ação: documentar o código e mapeá-lo na tela com
   mensagem específica (ou registrar que é genérico por decisão).

3. **DOC PRECISÃO — “UUID truncado em cinza”.** O desenho (§3.1, tabela de
   colunas) diz que o fallback do nome da empresa é “UUID truncado em cinza”.
   Na tela o id aparece sem estilo cinza (`01a251b9`). Já era P3 em pareceres
   anteriores; segue valendo. Ação: corrigir o texto ou o estilo.

4. **DOC ALINHADA — nomes e foco.** O contrato (`requested_by_name` /
   `decided_by_name` opcionais) e o desenho (§3.3, §6/AC11) batem com o que a
   tela mostrou. Nada a corrigir.

5. **AGENTS.md.** Nada violado nesta fatia: dados de teste ficaram no tenant
   correto, sem PII real, sem segredo em tela/log, e a UI não cruza empresas
   fora do escopo.

## Não testado ou não provado

- 403 `SELF_APPROVAL_NOT_ALLOWED` e 403 `COMPANY_NOT_ALLOWED` **forçados por
  API** em hml neste reteste (a tela bloqueia; o servidor já foi provado no gate
  de `cf363ee`).
- 404 de pedido fora do escopo financeiro e 409 `APPROVAL_ALREADY_DECIDED` por
  corrida entre dois aprovadores (não houve dois aprovadores simultâneos).
- Aprovar um `cash_close` **válido** e ver a sessão fechar de fato; só foi
  possível aprovar um `payment_release`. Não há, hoje, aprovador vinculado à
  Filial para decidir o pedido criado lá.
- Estado 429, offline, duplo clique/envio duplicado, duas abas, sessão expirada,
  Esc/Enter no diálogo e “clicar fora” para fechar.
- Leitor de tela anunciando o motivo (só foi conferido o texto no DOM).
- Responsividade em largura estreita e listas com mais de 20 pedidos.
- Histórico de console anterior ao listener instalado; violações CSP do
  carregamento inicial não foram capturadas por evento (o reload não reportou
  erro e o entry/CSP conferem).
- `POST /v1/finance/titles/duplicates` → 404 pela borda (esperado; não exercitado).

## NEEDS EVIDENCE / NEEDS INPUT (para o Líder)

- **NEEDS EVIDENCE:** corpo do 409 do achado A1 para confirmar o código
  (`CASH_SESSION_APPROVAL_NOT_PENDING` é a hipótese; a mensagem genérica impede
  provar pela UI). Pedido: rodar a decisão em um desses pedidos antigos e
  devolver status + código do corpo.
- **NEEDS EVIDENCE:** decisão de um `cash_close` de sessão realmente pendente,
  por um aprovador da mesma empresa, para provar “aprovar → sessão fecha”
  (a Filial não tem aprovador vinculado hoje).
- **NEEDS INPUT:** decidir se a coluna “Empresa” de linha fora da empresa ativa
  deve resolver o nome (mesmo sem acesso) ou usar um rótulo amigável
  (“Outra empresa”), em vez do id abreviado.
- **NEEDS INPUT:** decidir se a página de guia de Aprovações entra como
  condição de fechamento da fatia (recomendo que sim).

## Dados de teste criados (permanecem, não apagar)

- Sessão de caixa da Filial `01a26809-afbc-7390-803e-3ea7b3e2362a`, ponto
  `01a2652e-3cac-708c-a2fe-d308ba5328ec` (“QA Caixa B 261”), abertura R$ 100,00,
  contado R$ 50,00; pedido `cash_close` **pendente** gerado às 23:17.
- Pedido `payment_release` referência `01a24d63-15fa-7286-b318-064ef0e6e322`
  aprovado por `aprovador.homolog0612` às 23:14 (decisão de teste).
- Nenhum dado existente foi alterado ou apagado. Registro também em
  `D:\dados_hml_amparius.txt` (bloco “validacao Aprovações fd8ebb6”).

## Estado dos artefatos

- Parecer novo em `docs/qa/hml-approvals-fd8ebb6-2026-12-11.md`, **sem commit**.
- Prints em `docs/qa/evidencias/approvals-fd8ebb6/` (7 PNGs).
- Sessão deixada logada como `ronaldo@amparius.com`, empresa matriz, na rota
  `#/m/financeiro/aprovacoes`.
