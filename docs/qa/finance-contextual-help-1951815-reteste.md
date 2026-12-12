# Parecer de reteste — fechamento da ajuda na carga fria (68VRzHUG)

12/12/2026 · `fix/finance-contextual-help` · revisão de `109f55e..1951815`.

## Merge

**Liberado para `0fc722c` + `42505da` + `f4fdf1c` + `109f55e` + `1951815`. P2 de carga fria fechado.** O conjunto de aceite passou em jsdom com a entrada e as rotas reais do app.

- **Carga fria com refresh inválido.** Iniciei em `/#/ajuda/erp-financeiro-aprovacoes`, com refresh token guardado, access token ausente e renovação pendente. O guia estático apareceu com `{helpOrigin: ""}`. Após `401 REFRESH_INVALID`, o login apareceu em `#/`, o diálogo saiu do DOM sem intervenção e a entrada de login ficou sem `helpOrigin`. O login seguinte abriu `#/home`.
- **Sessão estabelecida.** Um 401 na consulta de ajuda fechou o diálogo e o login devolveu a URL exata de `#/m/financeiro/contas-a-pagar?id=payable` e de `#/m/financeiro/aprovacoes`. Fechar normalmente limpou a origem. Após mudar para Aprovações reutilizando a entrada e expirar com a ajuda fechada, o login retomou Aprovações.
- **Ouvintes e navegação.** Três ciclos instrumentados registraram um ouvinte por abertura e ficaram com zero após fechar. A troca efetiva de hash com sessão válida manteve a ajuda aberta. O teste versionado comprovou a alteração de hash por tela relacionada e a restauração do detalhe ao fechar.
- **URL e acesso anônimo.** Em 28 aberturas por clique e F1, incluindo abas com `?id=` e os diálogos do Financeiro, o hash apontou para o guia solicitado desde a primeira carga. Fechar restaurou a URL exata e o foco. A ajuda estática abriu em carga fria anônima. Fechar o link profundo deixou `pathname === "/"` e hash vazio. Uma nova montagem nesse endereço manteve a ajuda fechada.

## Mutações e sensibilidade

| Alteração temporária | Resultado |
|---|---|
| A. Voltar a registrar o ouvinte só com sessão autenticada | Exit 1. O cenário de carga fria voltou a deixar o diálogo no DOM após 401, linha 179 de `app-boot-restore.test.jsx`. |
| B. Deixar de remover o ouvinte no fechamento | Exit 1. Ausente a chamada de remoção do mesmo ouvinte de hash, linha 138 de `app-payables-help.test.jsx`. |
| C. Fechar mesmo com sessão válida | Exit 1. O painel sumiu depois do hashchange em sessão válida, linha 133 de `app-payables-help.test.jsx`. |
| D. Restaurar `/` também ao fechar ajuda contextual | Exit 1. O fechamento anterior perdeu a rota do Financeiro e a abertura seguinte perdeu o guia de Contas a pagar, linha 126 de `app-payables-help.test.jsx`. |
| Restaurar `1951815` | Exit 0. Os 6 testes dos dois arquivos versionados passaram em 23,53 s. O diff na cópia isolada voltou a ficar limpo nos arquivos versionados. |

As quatro sondas independentes passaram em 31,55 s.

## Evidência dos gates

```text
npm run check-ui-imports → 7 arquivos, nenhum import proibido
npm run test:node → 70 passaram, 0 falharam
npm run test:ui -- --maxWorkers=2 --testTimeout=60000 → 328 passaram em 31 arquivos (127,76 s)
npm run help:check → HELP_OK, 34 páginas, índice de 4.369 B gzip
npm run build → Gate de bundle: OK
```

| Fluxo | Bytes gzip | Teto | Folga |
|---|---:|---:|---:|
| app | 29.966 | 30.000 | 34 |
| home-app | 40.926 | 41.000 | 74 |
| ativação | 32.206 | 33.000 | 794 |
| ajuda | 4.157 | 6.000 | 1.843 |
| financeiro | 89.798 | 90.000 | 202 |
| CSS compartilhado | 9.035 | 11.000 | 1.965 |

A apresentação exibe 30,0/30,0 KB no app. A folga real de 34 B gzip é suficiente para este commit e um aumento líquido de 35 B ultrapassa o teto. Entrada `app-DDAMPW7J.js` com CSS `app-83a41ace6a7f.css`. Chunk de ajuda `help-panel-CNCDB5LE.js` e Financeiro `financeiro-CPALZYX7.js`. CSP do Select `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`, igual ao esperado no build e ao Caddyfile versionado.

## Escopo do diff

A base é `f6f45a5`. O diff acumulado tem cinco arquivos, +189/−11, todos em `web/staging/app`. São `src/app.js`, `src/help-panel.js`, `src/modules/financeiro/index.js`, `tests/app-boot-restore.test.jsx` e `tests/app-payables-help.test.jsx`. No último delta, a alteração de produção é o registro do ouvinte também na abertura durante a carga fria. `git diff --check f6f45a5..1951815` passou.

## Publicação e homologação

Publicar 68VRzHUG e c9iN0blU no mesmo corte, com o guia pt-BR de Aprovações v3 e o índice v28. O artefato revisado traz índice v27 e guia v2. Gerar API e web do mesmo topo para alinhar a resposta autenticada à cópia estática. A entrega dispensa migração e mudanças nas regras do Caddy.

Em hml, verificar o bundle efetivamente servido, o guia v3 com índice v28 na API e no catálogo estático, CSP no console e teclado real, incluindo Tab, F1, Esc e retorno de foco. Repetir a abertura e recarga por link profundo, a navegação entre guias e os cenários de expiração ativa e durante a carga fria no navegador real.

Parecer salvo sem commit. Testes e mutações executados em cópia isolada, com dados e respostas HTTP de teste.
