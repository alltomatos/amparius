# Parecer da #262 — Contas a pagar no web

**11/12/2026 · commit `ab9aaac` · base `fffc36d` · FIN-UI-03**

**Merge bloqueado.** O detalhe de Contas a pagar aceita um título a receber por link direto. A listagem, os filtros e a paginação passaram no recorte local. **Publicação em hml bloqueada** pela correção do detalhe e pela entrega do guia pt-BR. A validação de publicação exige smoke por versão após a instalação da versão candidata.

Critérios consultados no GitHub em 11/12/2026. [Issue #262](https://github.com/alltomatos/amparius/issues/262)

## Critérios de aceite

| Critério da #262 | Evidência local | Resultado |
| --- | --- | --- |
| Lista de títulos payable autorizados | O componente chamou o cliente real com `GET /v1/finance/titles?direction=payable&limit=10`. Com dados sintéticos mistos, a lista só mostrou o fornecedor. O repositório aplica direção, tenant e os CNPJs autorizados na SQL. A aplicação da política com sessões reais segue para hml. | Lista aprovada localmente |
| Situação e vencimento | `status=open` serializado e `all` omitido. Em `America/Fortaleza`, `2026-12-01` a `2026-12-31` chegaram intactos ao transporte. O navegador fornece a data civil em `input[type=date]`, o Go interpreta `YYYY-MM-DD` e a SQL usa limites inclusivos por data. Intervalo invertido mostrou alerta e ficou sem nova chamada. | Aprovado localmente |
| Cursor, total e volta | `limit=10` e `cursor=page-2` chegaram ao GET. A suíte do commit confirmou o total da página de R$ 120,00. O retorno conservou situação, as duas datas e página 2 na sonda. | Aprovado localmente |
| Detalhe | A sonda abriu um payable com saldo de R$ 100,00 e seção Parcelas. O módulo monta o mesmo `TitleDetail` para qualquer ID vindo do hash. A expectativa de ausência de “A receber” falhou no commit intacto com um `receivable` retornado pelo cliente real com transporte simulado. | **P2 bloqueante** |
| Carregamento, vazio e erro | Sonda confirmou `aria-busy=true` na requisição pendente, alerta no HTTP 500 simulado, botão de nova tentativa e estado vazio após resposta válida. | Aprovado localmente |
| Troca de CNPJ | Ao trocar A → B na sonda, sumiu a linha da A, a página voltou a 1 e a primeira chamada de B chegou sem cursor, situação e datas da A. A lista usa chave por tenant, empresa e usuário. Troca pelo seletor, resposta atrasada e comportamento partindo de um detalhe precisam do smoke. | Aprovado no componente |
| i18n e guia | Os novos rótulos e mensagens usam o catálogo pt-BR. A sonda em es-419 aguardou o rótulo traduzido “Estado” e confirmou que “Vencimento de” permaneceu em pt-BR. O guia segue planejado no catálogo e a aba ainda precisa ser ligada à ajuda. O identificador reservado é `erp.finance.payables`, conforme ADR 0057 e `help-coverage.json`. | Fallback exercitado em jsdom. Guia pendente |
| Contrato | Reuso de GET /titles e detalhe. `TitlesTable.jsx` → `client-api.js` → parser `title_list.go` → `repository.go`. Nenhuma alteração de contrato Go neste commit. | Compatível por inspeção e sonda de transporte |

A sonda montou `FinanceiroModule` em jsdom, usou `AmpariusClientAPIFactory` com `fetch` simulado e verificou URL, parâmetros e interface. Nenhuma chamada foi enviada a servidor. Os títulos, cursores e usuários da sonda são sintéticos.

## Acessibilidade

Seleção de situação e datas usam controles nativos com rótulos associados. Paginação e nova tentativa usam botões nativos. Detalhe e volta usam links. O carregamento usa `aria-busy`, o erro usa `role=alert` e o vazio usa `role=status`. A linha tem `tabIndex=0` além do link, o que cria uma parada redundante, e o código conserva a lista oculta sem gerir o foco entre lista e detalhe. Registrar o foco inicial, o retorno ao link ou à lista e a operação por teclado no navegador. O jsdom não verificou foco visível, leitor de tela, seletor de data nativo, navegação por hash/histórico real nem CSP servido.

## Mutações executadas

Todas em árvore descartável. Cada variante foi restaurada antes da próxima. A sonda de referência com datas, cursores, retorno e troca de CNPJ passou no commit original. Comando por variante no diretório `web/staging/app`:

```powershell
$env:TZ = 'America/Fortaleza'
node node_modules/vitest/vitest.mjs run tests/qa262-local.test.jsx --maxWorkers=2 -t serializa
```

```text
Referência intacta (sondas serializa + estados/fallback)  exit 0, 2 passed
M1  exit 1, 1 failed  expected <a …> to be null; Recebível
M2  exit 1, 1 failed  expected {...} to not have property "cursor"; received "page-2"
M3  exit 1, 1 failed  expect(element).toHaveValue(open); received all
M4  exit 1, 1 failed  due_from esperado 2026-12-01, recebido 2026-12-31
                      due_to esperado 2026-12-31, recebido 2026-12-01
```

M1 omitiu `direction` da chamada e a resposta simulada devolveu as duas direções. M2 manteve a instância da tabela ao trocar CNPJ e desativou o cálculo do pager novo, exercitando as duas proteções contra cursor antigo. M3 fez a tabela remontar ao entrar e sair do detalhe e perdeu os filtros. M4 inverteu os valores do início e do fim, que é a inversão relevante para o parser. Reordenar somente os pares da URL mantém a semântica.

## Build e testes locais

| Fluxo | Base gzip | Candidato gzip | Teto | Folga do candidato |
| --- | ---: | ---: | ---: | ---: |
| app | 29.953 B | 29.953 B | 30.000 B | 47 B |
| home-app | 40.781 B | 40.782 B | 41.000 B | 218 B |
| Financeiro | 88.534 B | 89.234 B | 90.000 B | 766 B |

A folga do Financeiro é aceitável para este diff. O teto segue válido e o ajuste do detalhe e da ajuda precisa passar de novo pelo build. O candidato acrescentou 700 B gzip ao Financeiro. CSP do Radix no build e no Caddyfile do repositório coincide em `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`.

```text
web/staging      node --test *.test.mjs                         137 passed, exit 0
web/staging/app  npm run build                                 Gate de bundle: OK
web/staging/app  npm run help:check                            HELP_OK: 32 páginas, índice 4052 bytes gzip
web/staging/app  npm test                                      check-ui-imports e 70 Node passaram
                 Vitest padrão                                 300 passed, 5 failed, exit 1
                 npm run test:ui -- --maxWorkers=2              306 passed, 2 failed, exit 1
```

A sonda final isolada registrou 2 testes aprovados e 1 falha funcional. A asserção esperava ausência da direção receivable no detalhe, mas encontrou o badge “A receber”.

A execução com dois workers incluiu três sondas descartáveis além dos 305 testes do commit. As duas falhas foram exclusivas das sondas (detalhe receivable em link direto e seletor de saldo ambíguo na sonda, corrigido e reexecutado com êxito). Os 305 testes versionados passaram. No padrão, os cinco timeouts de 30 s ocorreram em `app-boot-restore.test.jsx` (T5, T5b, T5c) e `app-session-401.test.jsx` (dois testes).

Na mesma árvore descartável, `node node_modules/vitest/vitest.mjs run` passou com 304/304 na base `fffc36d` (47,78 s) e 305/305 na repetição do candidato `ab9aaac` (49,08 s), ambos com workers padrão. Os seis testes dos dois arquivos de sessão também passaram na base com dois workers. Nenhum desses arquivos, a configuração do Vitest ou o código de sessão mudou na #262. Os timeouts foram intermitentes no candidato e são compatíveis com pressão de recursos na primeira execução. O reteste não demonstrou que o problema já ocorria na base nem encontrou uma regressão de sessão reproduzível.

## Pendências e critérios de aceite

- **P2 · Frontend · antes do merge.** Validar a direção no detalhe da aba, inclusive em link direto. Com um título receivable autorizado e um payable autorizado, o receivable não deve mostrar saldo, parcelas, histórico nem ações na aba de Contas a pagar. O payable deve abrir normalmente e a volta deve manter os filtros e cursor. Acrescentar o cenário à suíte versionada e repetir build e gate de ajuda junto da correção.
- **P2 · Documentação e Frontend · antes da publicação.** Entregar o guia de consulta pt-BR, registrar os filtros, o total da página e a navegação e ligar a ajuda usando `erp.finance.payables`. Aceite em hml com guia por botão e F1 conforme o padrão da aplicação e `HELP_OK` no checkout que reúne a entrega.
- **NEEDS EVIDENCE · Testador de Homologação · smoke da versão publicada.** Com usuário restrito no CNPJ A, outro CNPJ B e tenant externo, comprovar lista e detalhe com títulos de teste payable e receivable, isolamento, primeira chamada de B sem cursor anterior, resposta atrasada da A, navegação por hash/Voltar, foco visível e teclado, êxito e erro das consultas e ausência de violações CSP. Registrar versão da API, bundle web, perfis utilizados e resultado por cenário.
