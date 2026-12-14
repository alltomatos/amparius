# Parecer F1 — Contas a receber

**Reprovado para publicação.** Revisão da árvore de trabalho sobre `a0e7d04`, em 14/12/2026, para `o5ppkBDr` (#266), `RPCMfg80` (#267) e `0hjGqaPj` (#268). Referências de aceite em [RF-020 do PRD](../prd/PRD.md#6-requisitos-funcionais-recorte), [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md#13-critérios-de-aceite) e [contrato de títulos e pagamentos](../contracts/finance-titles-payments-v1.md).

## Correções antes da publicação

1. **P2 · Listas exibem dados anteriores depois de recusa de acesso.** Em `TitlesTable.jsx:158`, `rows.length > 0` mantém visíveis as linhas de uma consulta anterior quando a API responde 403. A sonda jsdom fez uma leitura válida e a revalidação no mesmo escopo receber 403. Em Contas a receber e Contas a pagar, o alerta apareceu junto com o título sintético e seu link. A base ocultava as linhas em erro na aba a pagar. **Aceite** — ocultar linhas e paginação após recusa de autorização e testar as duas direções. Em Contas a receber, preservar a primeira página quando o cursor seguinte falhar transitoriamente, e repetir o mesmo cursor ao tentar de novo.
2. **P2 · Quitação sem composição antes de confirmar.** `SettlementDialog.jsx:11` preenche o saldo de principal e o formulário em `:112` só mostra o valor editável, método, referência e data. O ADR 0058, UI-04, exige principal, multa, juros, desconto e total calculados. A baixa sem encargos usa o saldo como esperado. Em `TestComputeSettlement_AC04_AtrasoComBaixaParcial`, R$ 1.000,00 de principal exigem R$ 1.030,00 para quitar. Em `TestComputeSettlement_AC29_DescontoNaQuitacao`, quitam por R$ 950,00. As colunas do histórico cumprem Q7 quanto ao mapeamento dos campos retornados após a baixa. **Aceite** — consultar o total e a composição oficiais para a data informada antes de confirmar, validar o máximo, provar a quitação com juros/multa e com desconto, e conferir saldo e histórico após baixa parcial. A leitura de parcelas fornece saldo e o POST calcula encargos. O contrato revisado não descreve uma prévia, então o Líder precisa confirmar com Go a interface para essa consulta.

## Ressalvas e cobertura

- **P3 · Traduções.** As chaves novas de criação, paginação, erro e histórico só foram encontradas nos catálogos em português. `i18n.js:17` recorre ao português quando a chave falta no catálogo ativo. Completar `es-419` para as novas chaves e ampliar a verificação do catálogo conforme UI-09 do ADR.
- **P3 · Guia da baixa.** A ajuda contextual resolve lista e detalhe e o formulário de criação aponta para o guia novo. O guia deve descrever o que fazer quando há encargo, desconto ou pedido de aprovação. O diálogo já trata `APPROVAL_REQUIRED`, e a API pode devolvê-lo na baixa a receber.
- A implementação separa cache de lista e detalhe por tenant, empresa e usuário. A tela exige `finance:read`, e os controles de escrita usam `finance:write`. A criação e a baixa passam chaves de idempotência. O contrato vincula criação à empresa do principal e valida o escopo da parcela antes da mutação. Essas verificações de código não substituem prova com API autenticada.
- Os testes novos de AR verificam cursor, mudança de situação, montagem do corpo à vista e parcelado e seleção do guia. Faltam provas da jornada completa de AR com a API, de troca de CNPJ, da confirmação de duplicata na interface e dos valores de juros, multa e desconto por linha. O filtro por cliente está fora da fatia (`wdZZhU5U`). O ADR também prevê filtro por origem e edição. Ambos ficaram fora do trabalho descrito no despacho.

## Evidência local

```text
npm test
70 Node passaram. Vitest: 339 passaram, 19 pulados; 34 de 35 arquivos.
HookTimeoutError: Hook timed out in 10000ms — tests/title-detail.test.jsx:37.

$env:VITEST_MAX_WORKERS='2'; npm test
70 Node passaram. Vitest: 358 de 358 passaram, 35 de 35 arquivos.

npm run build
Gate de bundle: OK. app-UATBMRCE.js / app-83a41ace6a7f.css.
Financeiro: 84,9 KB gzip de 90,0 KB. CSS: 9,0 KB de 11,0 KB.

npm run help:check
HELP_OK: 35 páginas, índice 4462 bytes gzip, desktop validado pelo manifesto.

go test -count=1 ./internal/modules/finance -run '^TestComputeSettlement_(AC04|AC29)' -v
PASS — atraso/baixa parcial e quitação com desconto.

Sonda local sintética — refetch com 403
2 de 2 casos acusaram link ainda visível: Contas a receber e Contas a pagar.
```

**NEEDS EVIDENCE ao Líder.** A listagem atual aponta Documentação e Userguide como alcançável, e a conversa de despacho o indica disponível. A listagem de conversas acessível ao Analista mostrou apenas uma conversa antiga despachada para ele, sem evidência de uma execução sua nesta F1. O guia v1 está na árvore de trabalho e passou no gate. Para concluir a avaliação da atividade do bot, conferir a fila dele e o último despacho com seu resultado. Para fechar a F1 depois do reteste local, registrar navegador em hml com escopo restrito e global, leitura sem escrita, criação/duplicata, baixa parcial/total e ajuda por clique e F1. Nenhuma publicação foi realizada nesta revisão.
