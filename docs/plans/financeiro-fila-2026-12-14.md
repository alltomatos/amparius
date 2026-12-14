# Fila do módulo Financeiro (2026-12-14)

Fila sequencial para terminar o módulo Financeiro. Origem: levantamento
`docs/qa/hml-financeiro-levantamento-2026-12-14.md` e quadro Trello Amparius ERP.
Fontes de verdade: issues do GitHub, gates e documentos; o Trello é espelho.

## Regras da fila

- Uma fatia por vez. Ciclo de cada fatia: implementação → Analista →
  publicação em hml → Testador → Trello + commit/push (docs).
- Mudança estrutural vira ADR antes do código.
- Testes são locais (sem CI do GitHub como gate).
- Fiscal não se estima: sem alíquota/CST/NCM/CFOP em ajuda ou fila.
- Cada fatia atualiza o guia de ajuda das telas tocadas (id estável) e o DER/UML se houver mudança.
- Dados de teste (sessões, pedidos) não são apagados.
- Cartão em "Em homologação" só muda por evidência do Testador.

## Etapas

| Etapa | Escopo | Cartões (ID curto) | Dono | Aceite | Depende de |
| --- | --- | --- | --- | --- | --- |
| F0 | Conferir em hml os 11 cartões de "Em homologação" (FIN-03*, CAIXA-02 etc.) e dizer quais já estão provados | rCM1RODT, EU7yi8VR, Hdbs4eyk, FgSfL5z0, h3gbHeOu, je2xJILe, vQwLv9Zj, 24IoB1sk, Bfz5WRiE, b7foACu7, w6F2fWxp | Testador de Homologação | Parecer por cartão: provado / não provado / falta, com prints | — |
| F1 | Contas a receber na tela: lista/detalhe, criação manual, baixa parcial/total e histórico | o5ppkBDr, RPCMfg80, 0hjGqaPj | Engenheiro Frontend Web (com Engenheiro Go se faltar API) | Aba deixa de ser "em breve"; guia novo; Testador aprova em hml | F0 |
| F2 | Pagamentos (lista/detalhe, CSV com escopo, estorno auditado) + baixa parcial/total e retomada da aprovação em Contas a pagar | xxTlZHo6, eqeroRDX, 996WOQIJ, QHQ6ucNT | Engenheiro Go + Frontend | Pagamentos deixa de ser "em breve"; estorno com trilha; ADR do estorno antes do código | F1 |
| F3 | Plano de contas gerencial, centro de custo na web, contas bancárias | H9OqtDj6, uoH3segM, M6iPHRw8 | Engenheiro Go + Frontend | Campo no Nova conta/detalhe e cadastros; trilha de reclassificação | F2; ra0cjppn (FIN-01D) |
| F4 | Fluxo de caixa projetado no web | 0pYAA1Ly | Engenheiro Frontend | Tela com 90 dias por CNPJ conforme 24IoB1sk | F3 |
| F5 | Configurações financeiras (teto/alçada/tolerância) e pontos de caixa | d8SavK54, SBPmhNwy + cartão de tela de configurações | Engenheiro Go + Frontend | Tela em Configurações; segregação de aprovação provada | F3 |
| F6 | Lote de tesouraria e estados de erro/vazio | zztIRqzS | Engenheiro Go + Frontend | Lote ponta a ponta provado; erro/vazio das listas provados | F5 |
| F7 | Relatórios CSV, lançamentos retroativos, guia do Caixa v2 | EAAmtKN9, pQY29biJ, z6DYbsG9 | Frontend + Documentação | CSV com data-base; guia do Caixa v2 cobre "Concluir fechamento" | F6 |
| Depois | Conciliação OFX/CNAB, boleto/PIX, DRE/margem/inadimplência | cartões com rótulo "Depende de decisão do Ronaldo" | — | Só começam com decisão do Ronaldo | Decisão |

## Lacunas com cartão novo (sem dono, na Fila)

Configurações financeiras (teto/alçadas), editar título, fornecedores/contrapartes,
exportação CSV nas listas (contas a pagar, parcelas, caixa), busca/filtro de
Aprovações por solicitante/valor, responsivo 374 px + acessibilidade, contrato
do Caixa com "Concluir fechamento". Entram nas etapas conforme a afinidade
(configurações → F5; exportação → F7; demais ao fim de F7 ou quando o Líder priorizar).

## Higiene do Trello (14/12/2026)

- `Sizo6zwW` duplicado de `AcnbyNTq` (mantido).
- `SsmHuwnN` duplicado de `Z2hdoYG0` (mantido).
