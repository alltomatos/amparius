# Parecer — guias de ajuda do Financeiro no c080240

12/12/2026 · `feat/finance-help-userguide` · base `1951815`.

## Veredito

**Merge de `c080240` e publicação conjunta pendentes de duas correções no guia de Contas a pagar.** O guia v3 de Aprovações está coerente com o comportamento verificado. A liberação técnica anterior de `1951815` permanece válida. O commit documental altera somente três arquivos em `docs/userguide`, +25/−16, e o `git diff --check 1951815..c080240` passou.

## Divergências e aceite

| Evidência | Correção documental |
|---|---|
| `docs/userguide/erp-financeiro-contas-a-pagar.md:109–114` diz que o botão de ajuda fica acima das abas. No DOM montado, a barra de abas vem primeiro. O botão é o primeiro controle de `.cw-module-content`, abaixo das abas e antes do conteúdo, conforme `web/staging/app/src/modules/financeiro/index.js:172–177`. | Descrever um único “?” no topo do conteúdo do Financeiro, logo abaixo das abas. Manter “Nova conta” no topo da lista e a indicação de permissão `finance:write`. |
| `docs/userguide/erp-financeiro-contas-a-pagar.md:152–155` diz que o diálogo abre a página “na seção Nova conta”. Clique e F1 carregam a mesma página pt-BR v4 desde o início. `openHelp` zera `scrollTop` e renderiza as seções na ordem do catálogo. O primeiro título exibido é “Propósito”. “Nova conta” é um trecho de “Ações”. | Informar que os dois acionadores abrem o mesmo guia e que as instruções do formulário estão em “Ações”, no trecho “Nova conta”. |

## Evidência funcional

- Em 28 aberturas de ajuda no app montado em jsdom, clique e F1 resolveram a aba ativa e gravaram o endereço canônico. A amostra incluiu lista e detalhe de Aprovações e Contas a pagar, além do diálogo Nova conta. A sonda usou como respostas os JSONs pt-BR gerados no build e verificou os títulos renderizados.
- O link de Parcelas em “Telas relacionadas” no guia de Aprovações trocou o hash para `#/ajuda/erp-financeiro-parcelas`. Fechar restaurou a URL exata do detalhe de Aprovações e o foco no botão. Abrir a ajuda pelo link profundo em carga fria funcionou, e após refresh inválido o novo login foi para a Home, com a ajuda fechada. A frase sobre consulta sem filtro de situação confere com `queryStatus = detailId ? "" : status` em `ApprovalQueue.jsx:86–91`. A referência ao cartão interno foi removida dos guias alterados.
- O teste integrado do diálogo verificou que Esc fecha primeiro a ajuda, mantém os campos preenchidos e devolve o foco ao acionador do diálogo.

## Gates e artefatos

```text
npm run test:node → 70/70
Vitest focado (2 arquivos versionados e 3 sondas) → 9/9 em 5 arquivos
npm run help:check → HELP_OK, 34 páginas, índice 4.366 B gzip
npm run build → Gate de bundle: OK
```

Gerei os catálogos da base e do candidato com os insumos de cada revisão. O índice avançou de 27 para 28. Os caminhos das 34 páginas/idiomas e os mapeamentos de telas são idênticos. Excluído o campo global `indexVersion`, as únicas páginas que mudaram foram Aprovações pt-BR v2→v3 e Contas a pagar pt-BR v3→v4.

A entrada gerada `app-NTH4LSIC.js` referencia `help-panel-I3MDLJWQ.js`, que aponta para `help-7ea9788e1647`. Os JSONs estáticos dos dois guias são idênticos aos gerados para o catálogo da API. O fluxo app mediu **29.967/30.000 B gzip**, com **33 B de folga**. O valor aferido ficou 1 B acima do relato e dentro do teto. Home 40.927/41.000, ativação 32.207/33.000, ajuda 4.157/6.000, Financeiro 89.798/90.000 e CSS 9.035/11.000 B gzip. O hash CSP do Select permaneceu `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`.

## Publicação e smoke

Após corrigir os dois trechos, repetir `help:check` e o build. Publicar API e web do mesmo topo com o código revisado em `1951815` e os guias acertados. O corte dispensa migração e mudanças nas regras do Caddy.

Em hml, confirmar o entry efetivamente publicado e seu catálogo, índice **28/34**, Aprovações **v3** e Contas a pagar **v4** pela API autenticada e pela cópia estática. No navegador, verificar localização visual do botão, clique, F1, Esc e foco nas duas abas e no diálogo Nova conta, tela relacionada, recarga do link profundo e retomada após expiração. Registrar ausência de violações CSP. O entry e o hash do catálogo devem ser medidos novamente após a correção textual.

Parecer salvo sem commit. A homologação em navegador real fica pendente.
