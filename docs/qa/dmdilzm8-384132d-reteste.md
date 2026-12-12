# Reteste dmDILzM8 — `384132d`

12/12/2026 · delta sobre `65cdb6a`.

**P2 fechado. Merge e publicação web em hml liberados.** O isolamento da falha e a retomada da rota com `id` passaram com HTTP 503 transitório no Chrome 158. O comportamento em navegadores que ainda guardam falhas de import fica como ressalva de compatibilidade.

## Reteste da falha e da recuperação

Executei o bundle compilado `app-UDZTXSTB.js` em navegador, por HTTP local, com dados sintéticos. Cada um dos três chunks devolveu 503 no primeiro GET e ficou disponível para requisições seguintes. Entrei separadamente nas rotas de Aprovações, Parcelas e Contas a pagar, todas com `?id=target`.

| Verificação | Aprovações | Parcelas | Contas a pagar |
| --- | --- | --- | --- |
| Alerta localizado após o 503 | Sim | Sim | Sim |
| Requisições ao chunk após estabilizar o retry | 1 → 2 | 1 → 2 | 1 → 2 |
| Detalhe correto no mesmo documento e com o mesmo hash | Sim | Sim | Sim |
| Caixa e diálogo “Abrir caixa” operáveis após a falha | Sim | Sim | Sim |
| Erro de JS global ou `NotFoundError` capturado | 0 | 0 | 0 |

Em `src/modules/financeiro/index.js`, o clique recria o `lazy` e seu limite de erro. Os três carregadores de `panel-loaders.js` executam `import()` com a mesma URL final. A primeira coleta leu o contador enquanto a nova tentativa ainda estava em curso. Ao aguardar o resultado, observei o segundo GET e o detalhe renderizado. A mudança no padrão HTML permite repetir a mesma URL após falha HTTP. Versões que ainda implementam o comportamento anterior podem exigir recarga da página. A busca no repositório encontrou Chrome 158 como referência de teste no ADR 0052 e não localizou uma matriz de versões mínimas. [Mudança aprovada no padrão HTML](https://github.com/whatwg/html/pull/10327)

O teste versionado usa uma função espiada que rejeita uma vez e resolve com um componente sintético. Verifica duas chamadas, o `detailId`, o hash e o diálogo de Caixa. A sonda do bundle servido por HTTP complementa a prova para o carregamento nativo do navegador.

Duas mutações independentes, revertidas na cópia de teste

- Remover a prop `titleId` impediu a abertura dos detalhes frios de Parcelas e Contas a pagar. As duas sondas com componentes reais falharam. O trio versionado de retry continuou verde porque a tela sintética usa `detailId` nas três abas.
- Remover `finance.tabs.load_error` de es-419 fez o teste de catálogo falhar e apontar a chave.

**Ressalva de escopo.** O ensaio HTTP usou `Cache-Control: no-store` e falha transitória do chunk inicial de cada aba. A edição de código de um módulo já avaliado e indisponibilidade definitiva de um asset em troca de release são casos distintos. Para um navegador afetado ou uma URL retirada na publicação, o runbook pode orientar recarregar a página na rota atual.

**Observabilidade, P3.** A sonda de erro de render após um import resolvido mostrou o alerta genérico e o botão. O clique permitiu renderizar o detalhe quando a segunda montagem foi válida. A mensagem descreve a indisponibilidade da aba sem atribuí-la à rede. A exceção fica contida e o limite de erro não registra sua causa. Isso reduz o diagnóstico de erros de código em produção. O encaminhamento é registrar a categoria da falha e o identificador da aba, preservando dados sensíveis.

## Traduções, bundle e gates locais

- As 85 chaves movidas preservam exatamente o pt-BR anterior e têm correspondência em es-419. Verifiquei as 31 chaves literais distintas da fila e comparei o restante do catálogo pt-BR com o pai. O novo catálogo entra no teste de paridade.
- As quatro sondas independentes passaram em jsdom. Três confirmaram detalhe frio, ajuda por botão e F1 e retorno do foco. A quarta injetou o erro de render após resolver o import.
- Os nove preloads do HTML de produção não incluem os três painéis. O metafile confirma import dinâmico por aba e Caixa com seus diálogos no grafo estático. Gzip por arquivo em Node 24.16.0 · entry 5.846 B, Financeiro 11.156 B, Aprovações 5.121 B, Parcelas 513 B e Contas a pagar 1.217 B. Dependências compartilhadas podem baixar junto no primeiro acesso.
- Catálogo `help-7d66dd871838`, CSS `app-83a41ace6a7f.css` e hash do Select `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` conferidos.

| Fluxo | Bytes gzip | Folga |
| --- | ---: | ---: |
| App | 19.450 | 10.550 |
| Home | 40.855 | 145 |
| Ativação | 32.200 | 800 |
| Ajuda | 4.157 | 1.843 |
| Financeiro | 82.076 | 7.924 |
| CSS | 9.035 | 1.965 |

~~~text
npm test -- --maxWorkers=4
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
Node: 70 passaram
Test Files  33 passed (33)
     Tests  332 passed (332)
finance-tab-retry.test.jsx (3 tests)

npm run help:check
HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.

npm run build
entry: app-UDZTXSTB.js / app-83a41ace6a7f.css
Gate de bundle: OK
~~~

## Publicação e homologação

Publicar somente o web do mesmo topo aprovado, com o `dist` completo e sem migração. Registrar no runbook o retry da aba e a recarga da página como contingência. O catálogo de ajuda mantém seu identificador.

**NEEDS EVIDENCE em hml.** O navegador local comprovou o caso de HTTP 503 transitório com dados sintéticos. Em hml, falta verificar a recuperação com a política de cache e o roteamento do ambiente, a disponibilidade durante troca de release, a latência na primeira visita e a transferência dos chunks compartilhados. A compatibilidade do retry em navegadores com o comportamento anterior permanece sem prova no projeto.
