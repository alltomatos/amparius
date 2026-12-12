# Parecer de homologação — #264 (FIN-UI-05) criação de conta a pagar em hml

Data: 11/12/2026 · Ambiente: https://hml.amparius.com · Testador de Homologação
Sem commit (arquivo local e prints em `docs/qa/evidencias/264-payables-create-5183a6c/`).

## Veredito

**APROVADO COM RESSALVAS.**

A fatia funciona de ponta a ponta no navegador real: criação à vista e parcelada, aviso
de duplicata consultivo, lista/detalhe com saldo e parcelas, idempotência correta
(replay após falha e chave nova após sucesso), clique duplo protegido, teclado e foco,
console/CSP limpos e regressão de filtros/página da #262. As ressalvas são de
usabilidade e de ajuda/documentação, não de correção de dados: nenhum título foi criado
a mais por duplo clique ou retry, e nenhum erro mostrou "criado".

## Build e sessão conferidos

- Web: entry `app-EMPVCM52.js` (presente no DOM) e chunks `financeiro-ZNR3VD35.js`
  (carregado na aba) e `PayableCreate-4WRJHAIH.js` (carregado só ao abrir "Nova conta" —
  o carregamento sob demanda funciona).
- Sessão: `demo.semempresa1210t@example.com`, tenant DEMO FICTICIO Sem Empresa 1210 T,
  empresa ativa QA Matriz 1210 T (`01a2619e-075d-77ef-bbf1-bceee47ac300`).
- API 5183a6c (porta 18090) e goose 75: **não verificados por mim** — não tenho acesso a
  API, banco ou VPS. Comportamento observado é compatível com o contrato atualizado.
- Nenhum dado existente foi apagado. Todos os títulos e pedidos criados estão listados
  no fim deste parecer.

## Veredito por item do roteiro

1. **"Nova conta" / à vista / parcelado — PASSA.** O padrão é "À vista". À vista com
   R$ 0,30 e vencimento 28/12/2026 criou `01a26736-f60b…`, caiu no detalhe com 1 parcela
   de R$ 0,30 e saldo R$ 0,30 (print 02, 04). Parcelado 0,10 + 0,20 = 0,30 criou
   `01a2673a-ef59…` com 2 parcelas e vencimentos próprios (print 06). Parcelado 0,10 +
   0,19 com total 0,30 mostrou "A soma das parcelas deve ser igual ao valor da conta.",
   **zero POST** e nada criado (print 05). Ressalva de rótulo no achado 2.
2. **Aviso de duplicata — PASSA (com correção de premissa).** O título do smoke
   `01a26732-183e-73c7-84e5-6ef11f110213` (R$ 123,45, 22/12/2026) pertence à contraparte
   `01a26732-1753…`, não à `01a26731-74ff…` como dizia o briefing: a consulta para a 731
   devolveu `{"count":0,...}` e para a 732 devolveu `{"count":1,...}`. Com a 732 o aviso
   apareceu — "Títulos já lançados com esta contraparte, valor e vencimento (1)" +
   "Abrir título 1" (print 03) —, o link abriu o título existente (print 04) e **salvar
   continuou permitido**, criando `01a26739-7e35…`. "Pago entra / cancelado fora": não
   provado (ver seção final): nenhuma baixa foi concluída porque o tenant T não tem teto
   de aprovação vigente e não há segundo aprovador; e não há ação de cancelar título na
   UI desta fatia.
3. **Título criado aparece na lista e no detalhe; erro nunca mostra "criado" — PASSA
   (parcial).** Os 12 títulos criados aparecem na lista com saldo e no detalhe com
   parcelas (prints 07, 08, 11). Falha de rede forçada no envio mostrou "Não foi possível
   confirmar o lançamento. Salve novamente para consultar o resultado do mesmo envio."
   sem navegar nem dizer que criou; e o **409 de baixa** (aprovação exigida) mostrou
   mensagem clara e manteve a parcela em aberto, sem confirmar sucesso (print 09).
   `400 VALIDATION_ERROR` na criação e `404` de contraparte removida não foram
   reproduzidos pela UI; `503` não é forçável daqui.
4. **Idempotency-Key — PASSA.** Corpo idêntico depois de um sucesso gerou **chave nova**
   e um segundo título (`01a2673d-0f21…`); o corpo serializado foi idêntico nas duas
   chamadas. Falha de rede forçada no POST: a repetição usou **a mesma chave e o mesmo
   corpo** e criou **um único** título (`01a2673e-9ade…`). Não houve 503 real; a falha foi
   injetada no `fetch` do próprio navegador (mesma classe de erro de transporte).
5. **Clique duplo no salvar — PASSA.** Dois cliques seguidos: o botão virou "Salvando…"
   no primeiro, o segundo não encontrou o botão, houve **1 POST** e **1 título**
   (`01a2673f-3d1f…`).
6. **Troca de CNPJ / restrito / tenant externo — PARCIAL.** Tenant externo: usuário
   `semperm-u@teste.amparius.invalid` (tenant U, sem empresa e sem `finance:write`) não
   tem o módulo Financeiro no menu, o link direto para contas a pagar cai em
   Configurações com "Você não tem permissão para ver os dados da empresa. Peça a um
   administrador." e **nenhum dado do tenant T aparece**. Usuário sem `finance:write`
   (`teste.multi0712`) não vê o botão "Nova conta". **A troca A↔B com rascunho aberto não
   foi provada**: o usuário do tenant T tem vínculo com um só CNPJ e não há, hoje, usuário
   com `finance:write` em dois CNPJs do mesmo tenant.
7. **Teclado e ajuda — PASSA.** Foco inicial no primeiro campo ("Buscar contraparte");
   Tab percorre busca → contraparte → valor → vencimento (4 paradas nativas) → situação →
   origem → descrição; Esc fecha o diálogo e devolve o foco ao botão "Nova conta"; existe
   **um único** acionador de ajuda na tela (o "?"), nenhum dentro do diálogo; F1 abre o
   mesmo guia.
8. **Console/CSP — PASSA.** Após recarregar, 0 erro de JS, 0 rejeição não tratada,
   0 violação de CSP e 0 resposta 5xx no fluxo (lista, detalhe, diálogo, aviso, salvar,
   aprovações). Os únicos 4xx foram **401 das duas consultas que eu mesmo fiz** ao
   endpoint de duplicata sem o token do app — não são erros da tela.
9. **Regressão #262 — PASSA.** Filtros (situação "Em aberto" e datas 01/12/2026 a
   30/06/2027) sobrevivem ao detalhe e à volta, tanto pelo link "Voltar para a lista de
   títulos" quanto pelo botão Voltar do navegador. Paginação por cursor: com 11 títulos a
   página 2 abriu, o detalhe abriu e a volta devolveu **a página 2 com o mesmo título**
   (print 11). Recarregar a página volta à página 1 (a página não está na URL) — achado 8.

## Achados de teste

1. **Médio — o aviso de duplicata e o Salvar ficam fora da área visível em tela de
   720p.** Modal com rolagem interna: ao preencher valor e vencimento o aviso
   "Títulos já lançados…" nasce abaixo da dobra; quem não rolar salva sem vê-lo.
   Reproduzir: abrir "Nova conta" em janela 1280×720, preencher contraparte/valor/
   vencimento de um título existente e sair do campo. Esperado: aviso junto ao valor ou
   rodapé fixo. Obtido: aviso no fim do formulário (prints 02 e 03 são o mesmo estado,
   antes e depois de rolar). Não bloqueia a criação, mas anula parte do aviso.
2. **Médio — rótulos repetidos no parcelamento.** No modo "Parcelado" o formulário
   mantém o par de topo "Valor (R$)" e "Vencimento" (total e 1º vencimento) e repete os
   mesmos rótulos em cada parcela, sem dizer que o topo é o total. Esperado: "Valor
   total" no topo e "Valor da parcela N". Obtido: três "Valor (R$)" e três "Vencimento"
   iguais (print 05). Favorece erro de soma.
3. **Médio — "Aprovar" parece ativo na lista de aprovações para quem solicitou.**
   Na aba Aprovações a linha mostra "Você solicitou este pedido e não pode decidi-lo.",
   mas os botões Aprovar/Rejeitar não estão desabilitados; clicar em Aprovar **não faz
   nada** (nenhuma requisição, nenhuma mensagem). No detalhe do mesmo pedido os botões
   aparecem desabilitados (prints 09 e 10). Esperado: desabilitado com o motivo, como no
   detalhe. Bônus positivo: o pedido não pode ser autoaprovado.
4. **Médio — "Solicitado por 01a2619b".** O aprovador vê um id opaco em vez de nome ou
   e-mail de quem pediu a baixa (print 10). Para decisão de quatro olhos, isso obriga a
   sair da tela para descobrir quem pediu.
5. **Baixo — "Contraparte não resolvida" para título sem contraparte.** Título criado sem
   contraparte aparece na lista como "Contraparte não resolvida" e no detalhe como "Sem
   parte vinculada" (print 11). O guia documenta a primeira forma, mas ela sugere falha de
   dados em vez de "sem contraparte".
6. **Baixo — o detalhe não mostra a descrição do título.** O cabeçalho traz só
   "Título #01a26744" e a contraparte; a descrição ("QA 264 pago dup", por exemplo) não
   aparece em lugar nenhum do detalhe (prints 04, 06). Dificulta achar a conta certa.
7. **Baixo — "Em aberto" na lista x "Aberto" no detalhe/parcela.** Mesma situação com
   dois rótulos (prints 07 e 06).
8. **Baixo — paginação não está na URL.** Recarregar a página 2 volta à página 1 e o
   endereço não pode ser compartilhado com a página. "Voltar" preserva (requisito
   atendido).
9. **Baixo (configuração de teste) — toda baixa no tenant T exige aprovação.** R$ 0,11 e
   R$ 77,77 foram barrados com "Esta baixa está acima do teto de aprovação…". É o
   contrato ("sem teto vigente… exige aprovação de outro usuário"), mas o tenant T não
   tem segundo aprovador, então **não é possível concluir nenhuma baixa lá** — isso
   bloqueia testes de "pago entra" no aviso de duplicata e qualquer correlação com caixa.
10. **Observação (não é defeito provado) — o aviso depende de blur.** Preenchendo valor
    e vencimento sem sair do campo (valores definidos por script) e clicando Salvar, dois
    títulos iguais foram criados sem aviso. Não reproduzi o caminho humano completo com
    Tab; fica como hipótese de que o aviso não é revalidado no envio.

## Correlação entre módulos

- **Criação → lista/detalhe/parcelas:** funciona; saldo, pago e status batem; total do
  rodapé confere (R$ 614,24 na página 1 com 10 títulos).
- **Criação → duplicata (leitura):** funciona; a contagem reflete o título recém-criado e
  não bloqueia o POST, como o contrato descreve.
- **Baixa → aprovação → título:** funciona no que foi possível ver — 409 vira pedido
  pendente com id, a parcela **não** é dada como baixada, o solicitante não aprova o
  próprio pedido e a aba Aprovações lista os dois pedidos (prints 09, 10).
- **Baixa → caixa / título baixado → duplicata:** **não provados** — dependem de um
  aprovador no tenant T (achado 9). Sem aprovação, não existe título pago para conferir
  se entra no aviso (o contrato diz que entra).
- **Permissões:** Financeiro escondido e redirecionamento com mensagem para quem não tem
  acesso; "Nova conta" escondido para quem não tem `finance:write`. Correlação coerente.
- **Auditoria:** não verifiquei tela ou trilha de auditoria da criação.

## Performance e otimizações

- Carga da lista após recarregar: **38 requisições, 68 KB, DCL 641 ms**; `GET /v1/finance/titles`
  em **131 ms / 4 KB**. Percepção boa.
- `GET …/duplicates` entre **181 ms e 454 ms** (4 chamadas); aceitável, mas é a chamada que
  mais oscilou. Sugestão: conferir índice usado na consulta por (tenant, contraparte,
  valor, vencimento, direção) — a migração 0075 já cria um índice parcial; vale medir com
  volume.
- POST de criação entre 234 ms e 957 ms (o maior foi o retry). Listas de 10 linhas por
  página; sem sinal de payload grande.
- Duas chamadas de duplicata para o mesmo estado foram observadas na primeira criação
  (30 centavos) — possível duplicidade de gatilho (blur + mudança de valor). Sugestão:
  debounce único.
- Nenhum 429 observado.

## O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto para funerária/cemitério/floricultura | Bloqueante? |
|---|---|---|---|---|
| 1 | Aviso de duplicata visível sem rolar (ou rodapé fixo com o aviso) | médio | Duplicata de obrigação passa batida e vira pagamento em dobro | Não |
| 2 | Rótulo "Valor total" x "Valor da parcela"; agrupamento visual do parcelamento | médio | Soma divergente e retrabalho no caixa | Não |
| 3 | Botões de aprovação desabilitados (lista) e nome de quem solicitou | médio | Aprovador clica e nada acontece; decide sem saber quem pediu | Não |
| 4 | Descrição do título no detalhe | baixo | Dificulta achar a conta em lista longa | Não |
| 5 | Ação de cancelar título (não existe na UI) | alto (para o fluxo) | Conta lançada por engano não tem saída; hoje só resta baixar | Sim, para "cancelado fora do aviso" e para a operação |
| 6 | Estado vazio e de erro do diálogo de criação documentados e testáveis | baixo | — | Não |
| 7 | Teto de aprovação configurado no tenant T e um segundo aprovador | alto (ambiente) | Sem isso nenhuma baixa conclui em hml | Sim, para testar baixa/pago |
| 8 | Escopo financeiro por CNPJ no caminho de criação (a #261 é da leitura) — verificar se o POST herda o escopo | médio (hipótese) | Título pode nascer em CNPJ fora do escopo do usuário restrito | A confirmar |
| 9 | Guia do usuário da criação (ver seção de documentação) | médio | Atendente não tem onde aprender o formulário novo | Não |

Separando: 1–4 e 9 são **observados** na tela. 5 é observado (não há botão nem rota de
cancelamento na tela). 7 é observado (mensagem de teto). 8 é **hipótese** — não testei
criação por usuário restrito a CNPJ; não trate como defeito até haver evidência.

## Gaps e atualizações de documentação

1. **DOC AUSENTE — guia da criação.** `docs/userguide/erp-financeiro-contas-a-pagar.md`
   (versão 2, 11/12/2026, o mesmo que o "?" abre em hml, título "Contas a pagar: lista e
   detalhe") **não menciona "Nova conta"**: não há campos do formulário, aviso de
   duplicata, parcelamento, idempotência/replay nem os erros 400/409 da criação. Em hml o
   guia aberto pela tela também não tem essa seção. Ação: Documentação/Userguide criar a
   seção (ou uma página própria `erp-financeiro-nova-conta`) e publicar o catálogo.
2. **DOC DESATUALIZADA — "somente leitura".** O mesmo arquivo, seção "Quando usar", diz
   "A consulta não altera nada: a lista e o detalhe são somente leitura, exceto pela ação
   de baixar parcela". Em hml a tela cria título. Ação: corrigir o documento.
3. **DOC OK — contrato.** `docs/contracts/finance-titles-payments-v1.md` documenta POST
   `/v1/finance/titles`, `GET …/duplicates` (aviso não bloqueante; só `cancelled` fora;
   `paid` entra), 409/400/503 e o teto de aprovação — e o comportamento observado bate.
4. **GAP menor — rótulo da contraparte.** O guia documenta "Contraparte não resolvida",
   o que explica a tela, mas a redação continua ruim para o usuário; decisão de produto
   (documento ou tela).
5. **Não encontrei** documentação de usuário para o aviso "Esta baixa está acima do teto
   de aprovação…" e o fluxo de pedido de aprovação em `docs/userguide/` (o guia de
   parcelas não foi lido nesta rodada) — conferir antes de fechar a fatia de aprovação.

## Não testado ou não provado

- **Pago entra / cancelado fora no aviso:** não provado — nenhuma baixa concluída (sem
  teto e sem segundo aprovador no tenant T) e sem ação de cancelar título.
- **Troca de CNPJ A↔B descartando rascunho:** não provado — usuário do tenant T tem um
  CNPJ só; criar um usuário com `finance:write` em dois CNPJs ficaria para uma rodada
  própria (dá para fazer pela UI, mas muda o desenho de acesso do tenant de teste).
- **Restrito a CNPJ não vê o título do outro CNPJ na criação/lista:** não provado nesta
  rodada (a #261-A2 provou o equivalente na leitura/caixa; aqui não repeti).
- **400 `VALIDATION_ERROR` e 404 de contraparte removida na criação:** não reproduzidos.
- **503 (`FINANCE_UNAVAILABLE` / `FINANCE_SCOPE_UNAVAILABLE`):** não forçável daqui.
- **API 5183a6c, porta 18090, goose 75 e migração 0075:** não verificados (sem acesso).
- **Cancelamento/substituição, emissão fiscal e caixa a partir deste título:** fora do
  escopo desta fatia e dependentes de aprovação.
- **Leitor de tela real:** não testado; verifiquei árvore de acessibilidade, foco,
  aria-live (`role=status` no aviso) e ordem de Tab.

## Dados criados em hml (não apagar)

Títulos a pagar (tenant T, empresa QA Matriz 1210 T):

| Título | Valor | Vencimento | Descrição |
|---|---|---|---|
| `01a26736-f60b-72ff-99e4-6610bf2b20b5` | 0,30 | 28/12/2026 | QA 264 teste a vista |
| `01a26739-7e35-79a6-aa62-4887982d839d` | 123,45 | 22/12/2026 | (duplicata permitida) |
| `01a2673a-ef59-73ed-bbdd-e59e7aca26b0` | 0,30 (2×) | 05/01 e 05/02/2027 | QA 264 parcelado exato |
| `01a2673c-82d5-784a-9138-5fd7e54f7ebe` | 77,77 | 10/03/2027 | QA 264 idem A |
| `01a2673d-0f21-78dc-842b-aa7367c20869` | 77,77 | 10/03/2027 | QA 264 idem A (chave nova) |
| `01a2673d-dfc4-793a-888c-5bb235a73038` | 55,55 | 10/04/2027 | QA 264 retry 503 |
| `01a2673e-9ade-7d8d-ae48-6edb262fa49f` | 66,66 | 10/05/2027 | QA 264 retry B (mesma chave) |
| `01a2673f-3d1f-79a2-b74e-4a5fbcfa811e` | 88,88 | 10/06/2027 | QA 264 duplo clique |
| `01a26744-1ef4-7acf-99bc-3b14188716fa` | 0,11 | 10/07/2027 | QA 264 pago dup |
| `01a26745-b234-756d-916c-7b6b320b377d` | 0,12 | 10/08/2027 | Ação & Cia `<script>alert(1)</script>` "aspas" — 100% |
| `01a26749-799c-7d54-b385-7735ffa090c2` | 9,99 | 10/10/2027 | QA 264 sem blur |
| `01a26749-d84e-768b-a660-1c98c5c1b3ee` | 9,99 | 10/10/2027 | QA 264 sem blur (duplicado) |

Pedidos de aprovação pendentes (criados pelas tentativas de baixa):
`01a26743-b681-7c7a-9dbe-b63e1b634c92` (R$ 77,77) e
`01a26744-82c1-752e-a2c1-44c9d453e112` (R$ 0,11).

Nenhum dado de smoke (título `01a26732-183e…`, contrapartes `01a26731…`/`01a26732…`) foi
alterado ou apagado.

## NEEDS INPUT / NEEDS EVIDENCE (para o Líder)

- **NEEDS INPUT:** o briefing inverteu as contrapartes do teste de duplicata (o título
  existente é da `01a26732…`). Confirmar para a próxima rodada.
- **NEEDS INPUT:** criar no tenant T um segundo usuário com `finance:approve_payment`
  (ou configurar teto de aprovação) para provar baixa → pago → aviso e caixa. Isso
  desbloqueia "pago entra" e a correlação com caixa.
- **NEEDS INPUT:** decidir se a descrição do título deve aparecer no detalhe e se
  "Contraparte não resolvida" muda de texto (documento ou tela).
- **NEEDS EVIDENCE:** SHA/digest da imagem da API, resultado do goose 75/0075 e smoke do
  edge — não verificáveis daqui.
