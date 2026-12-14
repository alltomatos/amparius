# Financeiro em hml — levantamento de estado (14/12/2026)

**Veredito: módulo PARCIAL.** A espinha dorsal funciona de ponta a ponta —
caixa (abrir, movimento, fechar, aprovação e conclusão), títulos a pagar,
parcelas com baixa e alçada, fila de aprovações e ajuda contextual. O que falta
para um ERP financeiro de funerária/cemitério/floricultura é grande: contas a
receber, pagamentos, conciliação bancária, relatórios/DRE, cobrança e
boletos/PIX, plano de contas e centros de custo na tela, exportação e
configurações financeiras.

Ambiente: `https://hml.amparius.com`, web `app-5CXHQG2B.js`, ajuda índice **37**
(34 páginas), sessão owner global e usuário restrito à filial (B).

## Matriz tela × estado × evidência

| Tela | Abre | Fluxo principal | Estados / filtros | Permissão | Empresa ativa × todas | Mobile | Evidência |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Caixa/sessões | SIM | **FUNCIONA**: lista, detalhe, abrir, movimento, fechar; 409 com pedido de aprovação e **Concluir fechamento** após aprovar | Filtros Todas/Abertas/Fechadas; carregando rápido; vazio não observado | Restrito read-only: botão desabilitado + aviso | Global vê todas; B vê só as suas | Tabela rola na horizontal | 01, 12, 13 |
| Pagamentos | SIM | **NÃO EXISTE**: "Esta função ainda não está disponível" | Sem requisições de rede | n/d | n/d | ok | 02 |
| Aprovações | SIM | **FUNCIONA**: fila, filtros de status/tipo, detalhe, decidir, autoaprovação bloqueada; selo "Não decidível" | Pendentes 15 com 11 selos; Aprovados 20 (2 páginas); Rejeitados 4; vazio com "Limpar filtros" | Restrito vê só o seu escopo | "Ver de todas as empresas" mostra as duas | ok | 03, 07, 16 |
| Parcelas | SIM | **FUNCIONA**: lista, detalhe, baixar parcela (valor, forma, referência, data), alçada e repetição após aprovação; botão desabilitado "Parcela sem saldo" | Sem filtros, ordenação ou busca | Exige `finance:write` para baixar | Lista tenant-wide (owner) | ok | 04, 09, 10, 11 |
| Contas a pagar | SIM | **FUNCIONA**: lista, situação e vencimento, cursor, total, detalhe, **Nova conta** | Vazio "Nenhum título para os filtros escolhidos."; total R$ 0,00 | Nova conta só com `finance:write` | Escopo por CNPJ (B vê vazio) | ok | 05, 08, 13 |
| Contas a receber | SIM | **NÃO EXISTE**: "em breve" | Sem requisições | n/d | n/d | ok | 06 |
| Conciliação | PARCIAL | Só dentro do detalhe do Caixa (esperado, contado, diferença, movimentos) | Sem importação de extrato/OFX | n/d | n/d | rola | 01 |
| Relatórios (fluxo de caixa, DRE, margem, inadimplência) | NÃO | **NÃO EXISTE** no menu, na ajuda nem em botão | — | — | — | — | menu/ajuda |
| Configurações financeiras | NÃO | Configurações só tem Navegação, Empresa e Administração de acessos | — | — | — | — | 14 |
| Cadastros financeiros | NÃO | Cadastros só tem Grupos e Usuários | — | — | — | — | 15 |
| Ajuda contextual | SIM | "?" único por tela, abre o guia da aba; índice 37 | — | — | — | ok | guias |

### Tempos medidos (5 amostras, aba ativa, `fetch` autenticado)

| Consulta | p50 | máx | erros |
| --- | --- | --- | --- |
| Lista de sessões de caixa | 177,7 ms | 203,0 ms | 0 |
| Detalhe de sessão | 155,2 ms | 163,0 ms | 0 |
| Lista Contas a pagar | 169,4 ms | 200,8 ms | 0 |
| Lista Parcelas | 150,3 ms | 188,7 ms | 0 |
| Detalhe de título | 147,3 ms | 159,5 ms | 0 |
| Lista Aprovações (pendentes) | 165,5 ms | 305,6 ms | 0 |

## O que funciona de ponta a ponta (provado)

- **Caixa**: abrir (R$ 40), fechar sem diferença (contado R$ 40, operador
  "Ronaldo Davi"), fechar com diferença → 409 + pedido, aprovar como segundo
  usuário, **Concluir fechamento** com o valor aprovado → sessão fechada sem
  novo pedido. Operador vazio cai no fallback "Nome não informado". Sessões
  antigas mostram esperado/contado/diferença e movimentos.
- **Títulos a pagar**: filtros de situação e vencimento, cursor, total da
  página, detalhe com total/pago/saldo/parcelas/histórico, criação pelo diálogo
  "Nova conta" (título R$ 123,45 criado e depois pago).
- **Parcelas**: baixa com forma (Pix), referência e data; acima do teto exige
  aprovação; após aprovar, "Repetir baixa" aplica o valor aprovado; histórico
  registra data, forma, referência e "—" para conta/sessão quando não há.
- **Aprovações**: fila com ordem (decidíveis antes), selo e motivo para pedidos
  obsoletos, decisão de baixa e de fechamento, autoaprovação bloqueada,
  filtros e paginação.
- **Permissões**: usuário restrito read-only vê as abas, mas "Abrir caixa" está
  desabilitado com explicação, "Nova conta" não aparece e as listas respeitam o
  CNPJ (Contas a pagar vazio na filial).
- **Teclado**: Tab percorre nav → empresa → abas → filtros → linhas; Esc fecha
  diálogos; foco visível por anel.

## O que falta — priorizado

### Alta (bloqueia "módulo pronto")

1. **Contas a receber** — a aba é "em breve"; a API aceita título
   `direction=receivable` (criei um em teste anterior), mas não há tela de
   faturamento, parcelamento nem baixa de recebíveis. Impacto: a funerária não
   fecha o ciclo de venda/plano no sistema.
2. **Pagamentos** — sem lista/histórico de pagamentos; só existe POST e o
   histórico dentro do título. Impacto: impossível auditar/conferir pagamentos
   do dia.
3. **Conciliação bancária** — sem importação de extrato (OFX/CNAB), conciliação
   ou saldo de conta; o Caixa só compara esperado × contado. Impacto: caixa e
   banco não fecham.
4. **Relatórios e DRE** — sem fluxo de caixa, DRE, margem por serviço,
   inadimplência ou comissões; nenhum botão de exportação nas listas. Impacto:
   gestão no escuro.
5. **Cobrança e boletos/PIX** — "Pix" e "Boleto" existem só como forma de baixa;
   não há emissão de cobrança, remessa ou baixa automática. Impacto: cobrança
   manual e inadimplência sem controle.
6. **Plano de contas e centros de custo na tela** — o título aceita
   `cost_center_id` na API, mas não há campo no detalhe/Nova conta nem cadastro
   de centro de custo. Impacto: sem classificação gerencial por serviço/unidade.

### Média

7. **Configurações financeiras** — sem tela para teto de aprovação/alçadas
   (owner tem `finance:configure_approval_threshold`), contas bancárias ou
   formas de pagamento.
8. **Cadastros financeiros** — sem fornecedores/contrapartes, contas bancárias
   ou centros de custo; contraparte só entra por id quando existe.
9. **Editar/cancelar título e estornar baixa** — o detalhe não oferece edição,
   cancelamento nem estorno; só baixa.
10. **Exportação (CSV/PDF)** — nenhuma lista exporta; relatórios não existem.
11. **Busca/filtros em Parcelas e Aprovações por solicitante/valor** — Parcelas
    não tem filtro; Aprovações não filtra por solicitante/valor.
12. **Guia do Caixa v1** — `caixa-sessoes-e-conciliacao` está em v1 e não
    descreve o painel "Fechamento com aprovação"/"Concluir fechamento".

### Baixa

13. **Responsivo** — em 374 px as abas e as tabelas rolam na horizontal; sem
    layout em cartões. Funciona, mas exige rolagem.
14. **Acessibilidade** — foco e teclado ok no que testei; faltam marcos/skip
    link e revisão com leitor de tela (não provado).
15. **Ações em massa e envelhecimento (SLA)** na fila de aprovações.

## O que existe incompleto (não é ausência)

- **Caixa**: reconciliação só no detalhe; sem depósito/exportação; sessões
  legadas aparecem com nome vazio e o fallback cobre.
- **Títulos**: sem edição/cancelamento; contraparte opcional; sem anexo.
- **Aprovações**: decisão por tipo funciona; sem ação em lote nem filtro por
  solicitante.
- **Ajuda**: cobre o que existe (8 páginas de finanças), mas o guia do Caixa
  está em v1 e não acompanha o fluxo novo de aprovação.
- **Guias x tela**: `erp-financeiro` v4, `contas-a-pagar` v5, `parcelas` v5 e
  `aprovacoes` v6 batem com o observado; o v4 do módulo declara Pagamentos e
  Contas a receber como placeholders — confere.

## Divergências documentação × tela

- `docs/userguide/caixa-sessoes-e-conciliacao.md` v1 (2026-12-04) não menciona o
  painel de fechamento com aprovação nem o botão "Concluir fechamento"; a tela
  tem os dois. Ação: atualizar o guia.
- Não há guia para Contas a receber, Pagamentos, conciliação bancária,
  relatórios ou centros de custo — coerente com a ausência, mas o usuário não
  encontra nem uma nota de "em breve" na ajuda além da própria aba.
- `finance-approvals-v1` descreve a decisão; a tela agora tem "Concluir
  fechamento" no Caixa — não há menção no contrato de Caixa (verificar).

## Correlação entre módulos

- **Provado:** título → parcela → baixa (com aprovação) → histórico; caixa →
  fechamento → aprovação → conclusão; aprovações puxam empresa/valores do
  título/sessão; escopo por CNPJ isola a filial.
- **Quebrado/ausente:** baixa não gera lançamento bancário nem conciliação;
  nada aparece em relatórios (não existem); sem integração fiscal (adiada).
- **Não provado:** lote de caixa ponta a ponta com aprovação; contas a receber
  (não existe tela).

## Não testado ou não provado

- Estados de **erro** (5xx/timeout) nas listas e no detalhe: não induzi falha.
- **Vazio** do Caixa com filtro sem resultados (havia sempre sessão).
- Leitor de tela, contraste medido e zoom 200%.
- Lote de caixa, contas a receber, pagamentos e relatórios (não existem na UI).
- Backend/expediente fiscal (NFS-e) — fora de escopo por decisão.

## Prints

Em `docs/qa/evidencias/financeiro-levantamento-2026-12-14/`: 01 Caixa,
02 Pagamentos "em breve", 03 Aprovações, 04 Parcelas, 05 Contas a pagar,
06 Contas a receber "em breve", 07 Aprovações vazio, 08 Contas a pagar vazio,
09 diálogo de baixa, 10 baixa acima do teto, 11 baixa concluída, 12 mobile 374 px,
13 restrito read-only, 14 Configurações, 15 Cadastros, 16 Aprovações com todas as
empresas.

Sem commit, push ou deploy.
