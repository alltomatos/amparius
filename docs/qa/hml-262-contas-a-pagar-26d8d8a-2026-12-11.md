# #262 FIN-UI-03 em hml — aba Contas a pagar (`26d8d8a`)

**Veredito: APROVADO COM RESSALVAS.** A aba Contas a pagar e o guia v2 estão de
pé no build publicado: lista só com títulos a pagar, filtros e cursor corretos,
alerta de datas invertidas sem consulta inválida, detalhe com totais e parcelas,
título a receber recusado sem consultas extras, ajuda única com foco devolvido,
troca de CNPJ reiniciando a lista e escopo/tenant isolando títulos. A ressalva é
de cobertura de ajuda no módulo: a aba Parcelas não tem acionador e F1 não abre
guia nenhum nela — o guia de Parcelas existe no catálogo, mas não há botão.
Fora isso, 0 erro de JS, 0 CSP, 0 5xx.

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `26d8d8a` (contêiner na 18089) |
| Web | `app-H47SB7TR.js`, chunk `financeiro-HZLVKGJT.js`, `help-panel-TSJPQREV.js` |
| Tenant | Amparius Homologação, matriz A `01a22c81…` e filial B `01a251b9…` |
| Sessões | owner global (`ronaldo@amparius.com`), restrito a B (`qa.escopo261.b@example.com`), tenant externo T (`demo.semempresa1210t@example.com`) |

## Resultado por item

| Item | Resultado | Evidência |
| --- | --- | --- |
| 1. Lista, filtros, total, cursor | Passa | `GET /v1/finance/titles?direction=payable&limit=10`; 10 linhas; total R$ 24.722,14; “Próxima” com `cursor=` |
| 2. Detalhe por clique e `?id=`; voltar preserva | Passa | URL `#/m/financeiro/contas-a-pagar?id=…`; total/pago/saldo/parcelas; voltar manteve situação, datas e página 2 |
| 3. Título a receber na aba | Passa | “Este título não pertence a esta aba.”; sem saldo, parcelas, histórico ou ações; só `GET /titles/{id}` |
| 4. Ajuda única, `?` e F1, foco, guias | Passa com ressalva | Guia “Contas a pagar: lista e detalhe”, Versão 2 · 2026-12-11, 5.520 caracteres; foco volta; Parcelas sem botão (achado 1) |
| 5. Troca A↔B, restrito, tenant externo | Passa | Lista reinicia (página 1, sem filtros/cursor); B vê vazio; título de A = 404 igual ao inexistente; tenant T vazio e 404 |
| 6. Console, build e teclado | Passa | 0 JS, 0 CSP, 0 5xx; build acima; Tab alcança nav, empresa, abas, ajuda, filtros e links; Enter abre, Esc fecha |

### Detalhes do item 1

- A aba só consulta `direction=payable`; o título a receber criado para o teste
  nunca aparece na lista.
- Situação: `Em aberto` → `status=open`; `Parcial` → `status=partially_paid`;
  `Baixado` → `status=paid`; `Cancelado` → `status=cancelled`. Cada troca voltou à
  página 1 e consultou de novo.
- Vencimento: `due_from`/`due_to` chegam como data civil; a lista filtrada de
  01/11 a 31/12 trouxe os títulos criados.
- Total da página: conferido por soma na página 2 —
  800+800+100+800+800+800+890+450 = **R$ 5.440,00**, igual ao rodapé.
- Paginação: página 2 veio com `cursor=MjAyNi0xMi0…`, “Próxima” desabilitada e
  “Anterior” ativa; voltar reutilizou o cursor guardado.
- Datas invertidas (31/12 → 01/12): alerta “A data inicial deve ser anterior ou
  igual à final.” e **nenhuma** consulta com o par invertido — o log só tem
  `due_from=2026-12-31&due_to=2026-12-31` (valor válido anterior). O alerta
  aparece e a tabela fica vazia até a correção.

### Detalhes do item 2

- Clique na descrição e link direto com `?id=` abrem o mesmo detalhe.
- Cabeçalho: “Título #01a26631”, selo “A pagar”, situação, “Sem parte vinculada”,
  vencimento, **Valor total R$ 1.250,00 / Pago R$ 0,00 / Saldo R$ 1.250,00**.
- Parcelas: 1 parcela, vencimento, valor, pago, saldo, status e “Baixar parcela”.
- “Voltar para a lista de títulos” devolveu `situacao=open`, datas 01/11–31/12,
  página 2 e os mesmos 8 títulos, com o cursor preservado.

### Detalhes do item 3

Título a receber `01a26631-15e7…` aberto na aba a pagar: mensagem única “Este
título não pertence a esta aba.”, sem blocos de saldo, parcelas, histórico ou
ações. Na rede, só `GET /v1/finance/titles/{id}` (200); **zero** chamadas de
`/installments` e `/settlements` nessa abertura.

### Detalhes do item 4

- Lista e detalhe têm **um** acionador (`[data-help]` = `erp.finance.payables`).
- Clique e F1 abrem o guia “Contas a pagar: lista e detalhe”, **Versão 2 ·
  2026-12-11**, pt-BR, 5.520 caracteres, com a coluna “Contraparte … nome
  opcional; sem nome, ‘Contraparte não resolvida’” e a linha
  `FINANCE_REFERENCE_NOT_FOUND | título inexistente ou fora do escopo de CNPJs`.
- Fechar e Esc devolvem o foco ao botão `?` (confirmado por `document.activeElement`).
- Guia geral do Financeiro responde por link de ajuda: “Módulo Financeiro e
  abas”, Versão 3 · 2026-12-11, 2.167 caracteres.
- **Parcelas**: nenhum acionador visível e F1 inerte (achado 1).

### Detalhes do item 5

- Owner em A com filtros e página 2: ao trocar para B, a lista voltou a página 1,
  situação “Todas”, datas vazias e cursor zerado.
- Restrito a B: lista vazia (“Nenhum título para os filtros escolhidos.”, total
  R$ 0,00), nenhum título de A. Título de A por link direto e UUID inexistente:
  `404 FINANCE_REFERENCE_NOT_FOUND`, corpo idêntico (só `traceId`:
  `55a12997…` / `cc11f7ba…`), mesma tela “Título não encontrado”.
- Tenant externo T: lista vazia e o mesmo 404 no título de A
  (`traceId 3a81de39…`), sem 5xx.

### Detalhes do item 6

- Build: `app-H47SB7TR.js`, `financeiro-HZLVKGJT.js`, `help-panel-TSJPQREV.js`.
- Owner: 37×200, 6×201 (títulos criados), 5×304; **0** erro de JS, **0** CSP,
  **0** 5xx. Restrito B e tenant T: 0/0/0 (só os 404 esperados).
- Teclado: Tab percorre Início, módulos, troca de empresa, Sair, abas, botão `?`,
  filtros e datas; Enter abre o guia e o detalhe; Esc fecha o guia e devolve o
  foco.

## Achados

1. **Médio — aba Parcelas sem acionador de ajuda e F1 inerte.**
   Passo: abrir `#/m/financeiro/parcelas` e procurar o botão `?`; pressionar F1.
   Esperado (roteiro e catálogo): o guia de Parcelas abrir pelo próprio botão.
   Obtido: nenhum `[data-help]` visível e F1 não abre nada. O guia
   `erp-financeiro-parcelas` existe no catálogo, e `helpScreen` mapeia
   `parcelas → erp.finance.titles`, mas o `HelpButton` só foi renderizado no
   `PayablePanel` (`web/staging/app/src/modules/financeiro/index.js`). Não é
   regressão do #262 (o diff só adiciona o botão à aba nova), mas quebra a
   expectativa de ajuda por aba. Print 09.
2. **Baixo — lista desaparece enquanto as datas estão invertidas.** Passo:
   preencher 31/12 em “de” e 01/12 em “até”. Esperado pelo guia: alerta e
   nenhuma consulta. Obtido: alerta correto, nenhuma consulta, porém as linhas
   anteriores somem (`tbody` vazio) em vez de permanecerem com o último
   resultado. Print 03.
3. **Baixo — requisição duplicada da lista em transições.** Em retorno à lista
   apareceram dois `GET /v1/finance/titles?direction=payable&limit=10`
   consecutivos (≈135 ms cada, 3,8 KB). Hipótese: remontagem da aba somada a
   refetch do cache; não afeta correção, só custo.
4. **Observação — a tecla `?` isolada não abre ajuda.** Só o botão `?` e F1
   abrem. Nenhum guia promete o atalho de teclado; registrado para não confundir
   com o botão.
5. **Observação — tabela oculta permanece no DOM** quando o detalhe ou o aviso
   de outra direção está aberto (`hidden`), sem efeito visual.

## Correlação entre módulos

- **Provado:** títulos criados na aba Contas a pagar aparecem também na aba
  Parcelas (mesma origem `GET /v1/finance/titles`), com situação e valores
  iguais — ex.: “Coroa de flores - QA 262 cancelado A” listada nas duas.
- **Provado:** o detalhe a pagar oferece “Baixar parcela”, que é o fluxo de
  títulos/parcelas, e o guia aponta para `erp-financeiro-parcelas`.
- **Não provado:** baixa de parcela concluída refletindo em caixa/movimento,
  aprovação acima do teto, auditoria e relatórios — exigiria criar pagamento e
  sessão de caixa; fica para a fatia de baixa.
- **Não existe ainda:** Contas a receber e Pagamentos são placeholders (“em
  breve”), então o ciclo a pagar ↔ a receber não fecha.

## Performance

- DCL 455 ms; lista 100–135 ms e 3,1–3,9 KB por página; detalhe 130 ms
  (689 B); parcelas 208 ms (519 B); histórico 206 ms (313 B).
- Sem 429, sem spinner longo; 10 linhas por página, sem seletor de tamanho.
- Sugestões: eliminar a requisição duplicada da lista (dedupe/`staleTime`),
  manter o último resultado durante erro de filtro e avaliar tamanho de página
  configurável para quem tem muitos títulos.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Acionador de ajuda nas abas Caixa, Aprovações e Parcelas (só Contas a pagar tem) | Médio | Usuário não acha o guia da tela em que está | Não para o #262; sim para “ajuda por aba” completa |
| Contas a receber funcional | Alto (produto) | Não fecha o ciclo de contas | Já previsto em fatia seguinte |
| Pagamentos funcional | Alto (produto) | Baixa/consulta de pagamentos fora do ar | Já previsto |
| Busca/ordenação/exportação na lista | Baixo | Listas longas exigem muitas páginas | Não |
| Baixa de parcela ponta a ponta (caixa/aprovação/auditoria) | Alto | Falta provar a correlação financeira completa | Não para esta aba; sim para o módulo |
| Estado de erro da lista (“Não foi possível carregar…”) | — | Não exercitado | Não provado |

## Gaps e atualizações de documentação

- **DOC vs UI (gap de usabilidade):** `docs/userguide/erp-financeiro-parcelas.md`
  existe e o catálogo mapeia a tela, mas a aba Parcelas não tem botão de ajuda.
  Ação: decidir entre adicionar `HelpButton` ao `ParcelasPanel` (código) ou
  documentar que só há ajuda nas abas com botão. Não é texto errado; é ajuda
  inalcançável.
- **Guia x tela (confere):** `docs/userguide/erp-financeiro-contas-a-pagar.md`
  v2 bate com rótulos, filtros, alerta, detalhe, 404 e volta preservada
  observados. Nenhuma divergência de texto encontrada.
- **Guia geral x tela (confere):** `erp-financeiro` v3 descreve Contas a pagar
  como funcional e Pagamentos/Contas a receber como placeholders — igual ao
  observado.
- **Não verificável nesta rodada:** estado de erro da lista com botão “Tentar
  novamente” e mensagem de falta de `finance:read`; não induzi 5xx e não havia
  usuário do tenant sem leitura.

## Dados de teste criados (permanecem em hml)

| Descrição | Id | Situação | Vencimento |
| --- | --- | --- | --- |
| Serviço de velório - QA 262 A | `01a26631-129a…` | Em aberto | 15/12/2026 |
| Urna funerária - QA 262 A | `01a26631-1384…` | Em aberto | 20/12/2026 |
| Taxa de sepultamento - QA 262 A | `01a26631-143f…` | Em aberto | 28/12/2026 |
| Flores - QA 262 pago A | `01a26631-14c9…` | Baixado | 10/11/2026 |
| Coroa de flores - QA 262 cancelado A | `01a26631-1540…` | Cancelado | 05/11/2026 |
| Plano funerário - QA 262 recebível A | `01a26631-15e7…` | Em aberto (a receber) | 18/12/2026 |

Os títulos “pago/cancelado” foram criados já nesse estado para exercitar os
filtros; não têm baixa real, então o detalhe do “pago” não serve para conferir
saldo zerado.

## Prints

Em `docs/qa/evidencias/262-contas-a-pagar-26d8d8a/`: 01 lista padrão, 02 filtros,
03 datas invertidas, 04 página 2, 05 detalhe, 06 volta preservada, 07 título a
receber recusado, 08 guia v2, 09 Parcelas sem ajuda, 10 restrito B vazio,
11 restrito B 404, 12 tenant externo 404.

## NEEDS INPUT

O acionador de ajuda fora de Contas a pagar é decisão de produto/fatia: o #262
entregou só a aba nova. Preciso que o Líder confirme se a correção do botão nas
demais abas entra como issue separada. Default: registrar como pendência de
ajuda do módulo, sem bloquear o #262.

Sem commit, push ou deploy.
