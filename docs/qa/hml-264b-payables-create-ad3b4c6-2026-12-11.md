# Parecer de homologação — #264b (FIN-UI-05, reteste das correções) em hml

Data: 11/12/2026 · Ambiente: https://hml.amparius.com · Testador de Homologação
Build informado: API `ad3b4c6` (porta 18091), web `app-4O74I3OG.js`, catálogo de ajuda
indexVersion 25, goose 75.
Sem commit. Prints em `docs/qa/evidencias/264b-payables-create-ad3b4c6/`.

## Veredito

**APROVADO COM RESSALVAS.**

Os sete itens do roteiro passam no navegador real. Ficam para a fila um **P2 de UX**
(clicar fora do diálogo Nova conta fecha e descarta o rascunho sem confirmação) e um
**P3 de rótulo** ("1º vencimento" sugere que manda na parcela 1; o comportamento do
formulário foi confirmado como correto pelo Líder), além de duas ressalvas de acabamento
na ajuda. Os defeitos do parecer anterior que esta rodada cobria estão fechados: aviso de
duplicata visível sem rolar, aviso sem depender de blur, uma consulta por estado, rótulos
do parcelamento, descrição no detalhe, "Sem contraparte" e "Em aberto" unificados, e o
`?` dentro do diálogo abrindo o guia v3. Nenhum título foi criado a mais por clique duplo
ou retry.

Confirmações do Líder aplicadas a este parecer: (a) o seletor de data é controle nativo
do navegador, não operável pela automação — limitação do teste, **não** defeito, e não
precisa de teste humano; (b) o "1º vencimento" é o `due_date` do título e cada parcela tem
data própria — comportamento correto, rótulo vai para a próxima fatia; (c) segundo
aprovador/teto não serão criados agora, então "pago entra / cancelado fora" segue não
provado.

## Build e sessão conferidos

- Viewport real da sessão: **1280×720** (`innerWidth/innerHeight`), escala 1.
- Entry presente no DOM e carregado: **`app-4O74I3OG.js`**.
- Chunk da criação carregado só ao abrir "Nova conta": **`PayableCreate-WZCYWS27.js`**
  (também `financeiro-QL62RENE.js` e `help-panel-GIVFOJKM.js`).
- Sessão: `demo.semempresa1210t@example.com`, tenant DEMO FICTICIO Sem Empresa 1210 T,
  empresa ativa QA Matriz 1210 T (`01a2619e-075d-77ef-bbf1-bceee47ac300`).
- Guia servido pela tela: **"Contas a pagar: lista, detalhe e nova conta", Versão 3 ·
  2026-12-11**, com a seção "Nova conta: campos do formulário" (print 10). O endpoint
  `/v1/help/erp-financeiro-contas-a-pagar?locale=pt-BR` respondeu 200 (20 KB) e depois
  304 do cache do navegador.
- **indexVersion 25 não é legível por mim** (o índice de ajuda exige bearer token que a
  tela guarda em memória): o que provei é o conteúdo v3 servido, não o número do catálogo.
- API `ad3b4c6`, porta 18091 e goose 75: **não verificáveis daqui** (sem acesso a API,
  banco ou VPS).

## Veredito por item do roteiro

1. **Aviso de duplicata visível sem rolar em 1280×720 — PASSA.** Com contraparte
   `01a26732-1753…`, valor 123,45 e vencimento 22/12/2026, o aviso
   "Títulos já lançados com esta contraparte, valor e vencimento (2)" fica no **topo do
   formulário**, medido em `top=157 / bottom=229`, e a área rolável do diálogo começa em
   `top=241` — ou seja, **fora** da área rolável. O botão Salvar fica em `top=623 /
   bottom=659`, dentro dos 720 px. Aviso e Salvar aparecem juntos no mesmo estado, sem
   nenhuma rolagem (print 01).
   - Correção de premissa: o briefing manda usar valor **12345**; na tela o campo é em
     reais, então "12345" virou **R$ 12.345,00** e consultou `amount_cents=1234500`,
     devolvendo 0. Para casar com o título do smoke (R$ 123,45) usei **123,45**. O valor
     do briefing, digitado como está, não reproduz a duplicata.
2. **Aviso sem depender de blur e uma consulta por estado — PASSA.** Digitando valor e
   vencimento e **sem sair do campo** (o elemento ativo continuou `INPUT:date`), o aviso
   apareceu sozinho em ~1,4 s. Rede: **1 chamada** `GET …/titles/duplicates` por estado;
   ao repetir uma combinação já consultada (12345 depois de 12340) **não houve nova
   chamada** — há cache por combinação. Medições: 211 ms e 144 ms.
3. **Rótulos do parcelamento — PASSA.** No modo Parcelado o topo passa a
   **"Valor total (R$)"** e **"1º vencimento"** (print 03) e cada linha recebe
   **"Valor da parcela N"** / **"Vencimento da parcela N"** (print 04). Voltando para
   À vista, os rótulos são "Valor (R$)" e "Vencimento". Bate com o guia v3.
4. **Descrição, "Sem contraparte" e "Em aberto" — PASSA.** Título com descrição
   (`01a26790…`, "QA 264b detalhe descrição & Cia 100%") mostra a descrição no cabeçalho
   do detalhe (print 06). Título sem descrição (`01a26786…`) **não** mostra rótulo vazio
   (print 07). Lista e detalhe dizem **"Sem contraparte"** e **"Em aberto"** de forma
   idêntica (prints 07 e 08); a parcela também usa "Em aberto".
5. **Ajuda v3 — PASSA, com ressalva de acabamento.** O `?` da lista, o `?` do detalhe e o
   `?` dentro do diálogo Nova conta abrem o mesmo guia v3 com a seção "Nova conta:
   campos do formulário" (prints 09, 10 e 11). Esc na ajuda fecha **só** a ajuda: o
   diálogo continua aberto com o rascunho (valor 123,45 e 22/12/2026 preservados) e o
   foco volta ao botão "Abrir ajuda desta tela"; o segundo Esc fecha o diálogo e devolve
   o foco ao botão "Nova conta". Ressalva no achado 3.
6. **Regressão — PASSA.**
   - À vista: `01a26790…` R$ 64,11, venc. 30/12/2026, 1 parcela, 201.
   - Parcelado: `01a26791…` R$ 50,00 em 2× R$ 25,00, venc. 15/02 e 15/03/2027, 201.
   - Soma divergente: total 30,00 com parcelas 15,00 + 14,00 mostrou "A soma das parcelas
     deve ser igual ao valor da conta." e **0 POST** (print 05).
   - Link do aviso: "Abrir título 1/2" aponta para os títulos certos
     (`…?id=01a26739…` e `…?id=01a26732-183e…`) e o clique abriu o detalhe.
   - Idempotência no retry: falha de rede injetada no envio, mensagem "Não foi possível
     confirmar o lançamento. Salve novamente para consultar o resultado do mesmo envio.";
     o reenvio usou a **mesma chave** `c41f1936-720f-4a1e-90f9-5417e568dffb` e criou
     **1 título** (`01a26793…`).
   - Clique duplo: dois cliques no mesmo instante geraram **1 POST / 1 chave / 1 título**
     (`01a26794…`); a lista mostra uma única linha.
   - Console/CSP: **0 erro de JS, 0 rejeição não tratada, 0 violação de CSP** e **0 5xx**
     em toda a sessão (lista, diálogo, aviso, criação, detalhe, ajuda).
7. **Build — PASSA pelo que é observável.** `app-4O74I3OG.js` e
   `PayableCreate-WZCYWS27.js` conferidos na sessão; o guia aberto é a v3, não a v2.

## Achados de teste

1. **P2 (UX) — clicar fora do diálogo Nova conta fecha e descarta o rascunho sem
   confirmação.** Reproduzir: abrir "Nova conta", preencher valor 77,77 e descrição
   "QA 264b rascunho backdrop" e clicar na área escura fora do diálogo. Esperado: pedir
   confirmação ("Descartar o rascunho?") ou manter o formulário. Obtido: o diálogo fecha
   na hora e o conteúdo some; a lista não muda e nada é criado. É o mesmo caminho que
   fechou o formulário quando um clique caiu na página atrás do popup nativo de data.
   Prints 12 (antes, com o rascunho) e 13 (depois, diálogo fechado). O guia v3 documenta
   "o clique fora do diálogo fecha o formulário", então a perda é intencional hoje — para
   a fila, com a sugestão de confirmar quando houver conteúdo digitado. Severidade P2
   conforme o Líder; não bloqueia esta fatia.
2. **P3 (não é falha) — o rótulo "1º vencimento" sugere que manda na parcela 1.** O
   comportamento correto, confirmado pelo Líder e por teste, é: o topo é o `due_date` do
   **título**; ao mudar para Parcelado as parcelas são **semeadas** com a data do topo e
   depois ficam independentes. Provei: topo 10/01/2027 e troca para Parcelado semeou as
   duas parcelas com 10/01/2027; mudando o topo para 20/01/2027 as parcelas continuaram
   em 10/01/2027. O título criado nesta rodada (`01a26791…`) gravou `duedate` 15/01/2027
   com parcelas em 15/02 e 15/03 — ou seja, o corpo levou a data do topo e a de cada
   parcela, como o Líder descreveu. O problema é só o nome do campo. Correção (propagar
   para a parcela 1 enquanto ela ainda estiver na data semeada) fica para a próxima fatia.
3. **Baixo — tabela do guia cortada no painel de ajuda a 1280.** Em "Nova conta: campos
   do formulário" a tabela tem 384 px dentro de um contêiner de 353 px: precisa de
   rolagem horizontal de 31 px e os cabeçalhos quebram no meio da palavra
   ("Obrig/atório", "Exemp/fictíci"), com a última coluna saindo do campo de visão.
   Reproduzir: abrir "?" -> rolar até a seção. Esperado: tabela legível sem rolagem
   horizontal ou colunas reorganizadas. Obtido: corte (print 10). Não bloqueia nada.
4. **Informativo — "Nova conta: campos do formulário" não é título de seção.** No painel
   de ajuda a seção aparece como parágrafo em negrito, enquanto as demais são H3
   ("Propósito", "Campos", "Estados"...). Para leitor de tela e navegação por cabeçalhos a
   seção some da estrutura. O markdown usa `**...**`; é decisão de documento/formatação,
   não de código.
5. **Fechados do parecer anterior** (verificados nesta rodada): aviso fora da área
   rolável (era achado 1), rótulos do parcelamento (2), descrição no detalhe (6),
   "Contraparte não resolvida" virou "Sem contraparte" (5) e "Aberto"/"Em aberto" ficou
   unificado (7). O aviso dependente de blur (observação 10) também não se repete.

## Correlação entre módulos

- **Criação -> lista/detalhe/parcelas:** funciona; valor, vencimento, parcelas e saldo
  batem nos quatro títulos criados.
- **Criação -> duplicata (leitura):** funciona; a contagem subiu para 2 quando o segundo
  título igual passou a existir, e o aviso continuou consultivo (não bloqueia o POST).
- **Criação -> ajuda:** funciona; o guia v3 descreve os mesmos rótulos, mensagens e regras
  que a tela pratica.
- **Baixa -> aprovação -> caixa/duplicata "pago entra":** **não provados** por decisão do
  Líder nesta fatia (sem segundo aprovador no tenant T); ficam cobertos pelos testes locais
  do backend e voltam na fatia de Aprovações/cancelamento.
- **Escopo por CNPJ na criação:** **não testado** nesta rodada (a #261 provou a leitura e
  o caixa); não repeti para não duplicar cobertura.
- **Auditoria:** não há tela de trilha desta fatia que eu tenha percorrido.

## Performance e otimizações

- Carga limpa da lista (reload): **38 requisições, 68 KB, DCL 620 ms**;
  `GET /v1/finance/titles?direction=payable&limit=10` em **187 ms / 4 KB**.
- `/v1/finance/titles/duplicates`: **211 ms** e **144 ms** (1 por estado).
- POST de criação: **244 / 264 / 239 / 235 ms** (inclui o retry).
- Ajuda: `/v1/help/erp-financeiro-contas-a-pagar` **20 KB**, primeira carga 270 ms e
  depois 304.
- Sem 429, sem spinner longo, sem payload grande. A única sugestão nova é a tabela do
  guia (achado 3); as demais otimizações do parecer anterior seguem em aberto.

## O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto para funerária/cemitério/floricultura | Bloqueante? |
|---|---|---|---|---|
| 1 | Confirmar o descarte do rascunho ao clicar fora do diálogo Nova conta | P2 (UX) | Atendente perde o lançamento em digitação por um clique acidental | Não |
| 2 | Rótulo "1º vencimento" -> "Vencimento do título" ou propagar para a parcela 1 enquanto ela estiver na data semeada | P3 | Operador acha que editou a parcela 1 e não editou | Não |
| 3 | Tratamento da tabela do guia em telas de 1280 (colunas legíveis ou rolagem clara) | baixo | Atendente não consegue ler o formato dos campos na ajuda | Não |
| 4 | Ação de cancelar título (não existe na UI) | alto (para o fluxo) | Conta lançada por engano não tem saída | Sim, para "cancelado fora do aviso" |
| 5 | Teto de aprovação e segundo aprovador no tenant T (adiado pelo Líder para a fatia de Aprovações) | alto (ambiente) | Nenhuma baixa conclui em hml | Sim, para testar baixa |
| 6 | Título de seção real para "Nova conta: campos do formulário" na ajuda | baixo | Navegação por cabeçalhos e leitor de tela | Não |
| 7 | Escopo por CNPJ no caminho de criação (hipótese antiga, segue sem prova) | médio (hipótese) | Título pode nascer em CNPJ fora do escopo do restrito | A confirmar com evidência |

Observados na tela: 1, 2, 3 e 6. Observado por ausência de botão: 4. Observado por
mensagem de teto: 5. Hipótese sem evidência: 7.

## Gaps e atualizações de documentação

1. **DOC OK — guia v3.** `docs/userguide/erp-financeiro-contas-a-pagar.md` descreve "Valor
   total (R$)", "1º vencimento", "Valor da parcela N", a mensagem de soma divergente, o
   aviso de duplicata com debounce de 300 ms, a idempotência e os estados vazios — e a
   tela pratica exatamente isso. Bate com o que vi.
2. **DOC OK — contrato.** `docs/contracts/finance-titles-payments-v1.md` segue coerente
   com o comportamento observado (duplicata consultiva, 201/409, chave de idempotência).
3. **GAP menor — posição do aviso.** O guia não diz que o aviso de duplicata fica no topo
   do formulário, fora da área rolável. Não é erro; se a posição for requisito, vale uma
   frase.
4. **DOC AUSENTE — hierarquia da seção.** A seção "Nova conta: campos do formulário" não
   é título no documento (é negrito), o que se reflete na ajuda. Decisão do bot de
   Documentação/Userguide: promover a heading ou aceitar como rótulo.
5. **DOC DESATUALIZADA (residual) — "Salvando…".** O guia escreve 'O botão vira
   "Salvando."'; a tela mostra "Salvando…". Cosmético.
6. **DOC a acompanhar o P2.** O guia v3 documenta "clique fora do diálogo fecha o
   formulário" (seção Nova conta > Fechar sem gravar). Se a confirmação de descarte entrar,
   o texto precisa mudar junto; hoje o documento descreve fielmente o que a tela faz.

## Não testado ou não provado

- **Seletor de data nativo do Chrome pelo calendário:** a automação **não opera** o popup
  nativo (não está no DOM; o clique cai na página atrás). Por decisão do Líder, **não é
  defeito nem precisa de teste humano**: o valor entra digitando a data no campo, que é o
  caminho usado aqui. O efeito colateral que isso revelou (clique atrás fecha o diálogo e
  perde o rascunho) está no achado 1.
- **Pago entra / cancelado fora no aviso:** **não provado** por decisão do Líder — sem
  baixa concluída e sem ação de cancelar; fica coberto pelos testes locais do backend até
  a fatia de Aprovações/cancelamento.
- **Troca de CNPJ A↔B descartando rascunho:** não provado (usuário do tenant T tem um CNPJ).
- **400 `VALIDATION_ERROR`, 404 de contraparte removida e 503:** não reproduzidos.
- **indexVersion 25, digest da API `ad3b4c6`, goose 75 e smoke do edge:** não verificáveis
  daqui.
- **Escopo por CNPJ na criação e auditoria da criação:** não testados nesta rodada.
- **Leitor de tela real:** não testado; verifiquei foco, ordem de Tab, `role=status` do
  aviso e retorno de foco após Esc.

## Dados criados em hml (não apagar)

Tenant DEMO FICTICIO Sem Empresa 1210 T, empresa QA Matriz 1210 T:

| Título | Valor | Vencimento | Descrição |
|---|---|---|---|
| `01a26790-49d1-74f4-bbeb-800993bc0f15` | 64,11 | 30/12/2026 | QA 264b detalhe descrição & Cia 100% |
| `01a26791-6119-78e0-847d-1701b710ae1a` | 50,00 (2×25,00) | 15/01/2027 (parcelas 15/02 e 15/03/2027) | QA 264b parcelado 2x |
| `01a26793-d964-7201-bb16-550a236d7393` | 12,34 | 05/01/2027 | QA 264b retry idem (chave `c41f1936-…`) |
| `01a26794-481b-7c10-88af-16a00b7c748b` | 7,77 | 10/02/2027 | QA 264b duplo clique 2 |

Rascunhos descartados sem gravar: 99,99 + "rascunho que nao pode sumir", 77,77 +
"QA 264b rascunho backdrop" (teste do clique fora) e o cenário de soma divergente
(30,00 / 15,00 + 14,00). Nenhum dado de smoke foi alterado ou apagado.

## NEEDS INPUT / NEEDS EVIDENCE (para o Líder)

- **NEEDS INPUT:** decidir se o P2 do clique fora (descartar rascunho) entra na fila de UX
  da criação ou se o comportamento fica como está e vai só para o guia.
- **NEEDS INPUT:** confirmar o texto novo do rótulo do topo no parcelamento ("Vencimento do
  título"?) junto com a correção que já está prevista para a próxima fatia.
- **NEEDS EVIDENCE:** digest da imagem da API `ad3b4c6`, goose 75 e indexVersion 25 do
  catálogo — não verificáveis daqui.
- **Sem pendência nova** sobre data nativa e sobre "pago entra": respondidas pelo Líder em
  11/12/2026 21:18.
