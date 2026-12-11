# Reteste da #262 — Contas a pagar no web

**11/12/2026 · `1278a99` sobre `ab9aaac` · FIN-UI-03**

**Merge liberado.** O P2 do [parecer anterior](issue262-contas-a-pagar-ab9aaac-parecer.md) foi fechado. **Publicação em hml pendente** do guia pt-BR, da ligação do botão de ajuda ao guia e do smoke da versão candidata em navegador.

## Evidências do P2

- A sonda independente montou o `app.js` real em jsdom, com o hash de detalhe já presente, token de renovação sintético em `sessionStorage` e transporte HTTP simulado. Cada caso começou com montagem nova e uma única chamada de renovação bem-sucedida. O hash continuou na rota de detalhe durante o boot.
- **Receivable autorizado.** A interface exibiu “Este título não pertence a esta aba” e o link de volta. O saldo, os dados da parte, as parcelas, o histórico e as ações ficaram fora da interface. O transporte registrou apenas `GET /v1/finance/titles/qa-title` no Financeiro. Esse GET inicial carrega o título já autorizado e permite conferir a direção.
- **Payable autorizado.** Com o GET inicial pendente, o transporte ainda não tinha consultas de parcelas ou histórico. Depois da resposta, abriu o título com saldo de R$ 100,00 e carregou as duas consultas dependentes.
- **Volta.** O teste versionado abriu o detalhe a partir da página 2 e voltou com o estado da lista preservado. A requisição da página 2 usou `status=open`, os dois vencimentos, `limit=10` e `cursor=page-2`. A lista conservou o vencimento e a página ao retornar. Uma sonda adicional forçou nova consulta após a volta e confirmou o reenvio da situação, das duas datas e de `cursor=page-2` (1 passed, exit 0). Os testes de lista e de troca de CNPJ continuaram passando.
- **Limite da prova.** A sonda cobre boot da aplicação a partir do hash e renovação simulada. F5, barra de endereços, histórico, foco, teclado e sessão real ficam para o smoke no navegador.

## Mutação e regressão

Em checkout descartável, a mutação substituiu `title.isSuccess && title.data?.direction === expectedDirection` por `title.isSuccess` em `TitleDetail.jsx`. O teste versionado de receivable depende da guarda e falhou quando removida. A mutação foi restaurada e o diff dos arquivos rastreados ficou vazio.

```text
node node_modules/vitest/vitest.mjs run --maxWorkers=2 tests/payable-panel.test.jsx tests/qa262-refresh.test.jsx
2 files passed · 4 tests passed · exit 0
node node_modules/vitest/vitest.mjs run --maxWorkers=2 tests/payable-panel.test.jsx
Mutação · 1 passed, 1 failed · exit 1 · Unable to find role="alert"
Guarda restaurada · 2 passed · exit 0

web/staging        node --test *.test.mjs                    137 passed · exit 0
web/staging/app    npm test                                  check-ui-imports OK · Node 70 passed
                   Vitest padrão                             302 passed · 4 failed · exit 1
                   npm test -- --maxWorkers=2                check-ui-imports OK · Node 70/70 · Vitest 306/306 · exit 0
                   npm run build                             Gate de bundle: OK
                   npm run help:check                        HELP_OK: 32 páginas, 4052 bytes gzip
```

Na execução padrão, os quatro timeouts de 30 s ocorreram nos mesmos arquivos de sessão já registrados em `ab9aaac`. Foram T5, T5b e os dois casos de 401. A execução completa com dois workers passou, incluindo os quatro casos. O padrão de falha coincide com os timeouts intermitentes do parecer anterior. A validação local do candidato usa o resultado de dois workers, e a execução padrão desta rodada permanece registrada como falha.

## Bundle e ajuda

| Fluxo | Medido | Teto gzip | Folga |
| --- | ---: | ---: | ---: |
| App | 29.952 B | 30.000 B | 48 B |
| Home-app | 40.781 B | 41.000 B | 219 B |
| Financeiro | 89.302 B | 90.000 B | 698 B |

A folga de 693 B informada pelo Frontend segue aceitável. A medição local encontrou 698 B e o Financeiro cresceu 68 B frente aos 89.234 B da rodada anterior. O build que incorporar o botão e o guia precisa passar novamente. O hash CSP do Select permaneceu `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`.

`helpScreen` resolveu a lista e o detalhe para `erp.finance.payables` na sonda, conforme ADR 0057 e `docs/design/help-coverage.json`. A entrada está como `planned` e ausente do `screens.js` efetivo. O módulo também ainda não renderiza o botão de ajuda. O roteamento para o ID já está correto.

## Pendências para publicar

- **Documentação e Frontend.** Entregar `erp-financeiro-contas-a-pagar` em pt-BR, publicar o mapeamento e oferecer acesso na lista e no detalhe. Aceite com o guia correto por botão e F1 e 100% dos gates locais relevantes.
- **NEEDS EVIDENCE · Testador de Homologação.** No bundle candidato, repetir link direto e F5 com payable e receivable autorizados, preservar filtros e cursor na volta, testar troca de CNPJ e tenant externo e verificar teclado, foco, botão de ajuda, F1 e CSP. Registrar a versão web/API e as evidências por cenário.
