# Parecer final da #262 — ajuda em Contas a pagar

**11/12/2026 · `0cc7365` sobre `cdeca94` e `99e0dea`**

**Merge liberado para `0cc7365`.** Os bloqueios do parecer anterior foram fechados. **Aceite em hml pendente do smoke** na versão publicada. Parecer local, sem commit.

## Ajuda e guias

- **Acionador único.** Executei o teste versionado de `cdeca94` e uma sonda temporária com a página v2 gerada pelo build. Ambos montaram o app Preact e usaram o botão renderizado pelo `PayablePanel`. Na lista e no detalhe com `?id=`, a sonda contou um único `[data-help]`. Clique e F1 solicitaram `erp-financeiro-contas-a-pagar?locale=pt-BR` nas duas rotas, exibiram o guia e devolveram o foco ao botão ao fechar. O app e o resolvedor são os de produção, com transporte, medição de layout e métodos do diálogo adaptados ao jsdom. O teste versionado usa página simulada v1. A sonda leu os dados distribuídos v2 e verificou também o título e a seção “Propósito”.
- **Contraparte.** A API resolve o nome pelo tenant e pode retornar `party_name` nulo. A tabela mostra o nome disponível ou “Contraparte não resolvida”. O guia v2 corresponde ao comportamento de `ListTitlePage`, `titleResponse` e `TitlesTable`. Há um comentário antigo em `TitlesTable.jsx` que contradiz o contrato atual. A implementação usa o campo corretamente.
- **Escopo.** `GetTitleByID` usa `requireTitleScope`, que devolve a mesma referência ausente para título inexistente e título invisível. O handler responde 404 `FINANCE_REFERENCE_NOT_FOUND` e o detalhe mostra “Título não encontrado”. O 403 `FINANCE_SCOPE_DENIED` se aplica quando o middleware recusa a empresa ativa fora do escopo e segue a mensagem de permissão no detalhe ou o erro de carregamento na lista.
- **Ordem do carregamento e Aprovações.** `TitleDetail` só habilita parcelas e histórico depois de o título confirmar a direção `payable`. O guia geral v3 descreve corretamente a exceção de Aprovações. O painel desmonta ao sair, perde o motivo digitado e monta novamente no retorno.
- **Compatibilidade.** `helpScreen` e `screens.js` continuam ligando a lista e o detalhe a `erp.finance.payables`. Comparei os catálogos gerados para `99e0dea` e `0cc7365`. O índice subiu de 23 para 24, manteve as 33 páginas e os 31 mapeamentos, inclusive o ID independente de Parcelas. Apenas Contas a pagar e Financeiro geral mudaram de conteúdo, além da versão global do índice. As 33 páginas empacotadas coincidem com a geração e os 33 hashes conferem. O diff de produção de frontend adiciona apenas o acionador ao painel.

## Evidência local

```text
npm test                                             check-ui-imports OK
                                                     Node 70/70, Vitest 307/307, 30/30 arquivos
npx --no-install vitest run <teste e sonda> --maxWorkers=2
                                                     2/2, incluindo catálogo distribuído v2
npm run help:check                                    HELP_OK, 33 páginas, índice 4194 B gzip
HELP_BASE_REF=99e0dea + node scripts/help/build.mjs --check
                                                     HELP_OK, 33 páginas
npm run build                                        Gate de bundle OK, app-H47SB7TR.js
Financeiro                                           89.330 / 90.000 B gzip, folga 670 B
App                                                  29.947 / 30.000 B gzip, folga 53 B
Home                                                 40.780 / 41.000 B gzip, folga 220 B
CSP Select                                           hash esperado confirmado no build
git diff --check 99e0dea..0cc7365                      exit 0
```

A folga de 670 B gzip no Financeiro é suficiente para este commit. O acréscimo foi de 28 B em relação ao build local do parecer anterior.

## NEEDS EVIDENCE · smoke em hml

O Líder pode encaminhar ao Testador a comprovação no navegador com web/API identificados. Na lista e no detalhe, conferir botão único, abertura por clique e F1, guia pt-BR v2 com índice v24 e abertura do guia independente de Parcelas. Testar Tab, ativação pelo teclado, Escape, foco de retorno e console sem violações de CSP. Usar contas de teste para confirmar que a troca CNPJ A/B reinicia a lista, que apenas títulos do escopo aparecem e que registros fora do escopo por CNPJ ou tenant externo recebem o mesmo tratamento de título ausente. A inspeção de código e o jsdom cobrem a montagem e o roteamento locais. O comportamento no navegador e o ambiente publicado seguem por comprovar.
