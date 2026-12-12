# Reteste — expiração com ajuda contextual aberta (68VRzHUG)

12/12/2026 · `fix/finance-contextual-help` · `0fc722c` + `42505da` + `f4fdf1c` + `109f55e` · revisão focada de `f4fdf1c..109f55e`.

## Veredito de merge

**Bloqueado por P2 no fechamento da ajuda em carga fria.** O `109f55e` corrigiu a retomada da rota quando o 401 acontece com a sessão já estabelecida. Ainda há um caminho em que a ajuda permanece aberta sobre o login.

### P2 — refresh inválido depois de a ajuda abrir em carga fria

1. Começar com refresh token no armazenamento e sem access token em memória, em `/#/ajuda/erp-financeiro-aprovacoes`. Manter o refresh pendente até a ajuda estática aparecer. A entrada fica com `{helpOrigin: ""}`.
2. Devolver `401 REFRESH_INVALID` para `POST /v1/auth/refresh`.
3. O app exibiu o login em `#/`, com a nova entrada sem `helpOrigin`. O diálogo continuou montado com `open === true`. Foi necessário fechar a ajuda manualmente na sonda antes de entrar. O novo login foi para `#/home`, como esperado para um link profundo sem origem.
4. O fechamento automático depende de `if (authenticated)` em `src/help-panel.js:91`. Na abertura fria a sessão ainda está sendo restaurada, então o ouvinte de expiração não é registrado. O status e a navegação do cenário passam por `src/session-restore.js` e `src/app.js:71–79`.

**Impacto.** O modal de ajuda continua sobre o formulário de reautenticação. Em navegador, o diálogo modal torna o conteúdo atrás dele inerte até ser fechado. A sonda jsdom comprova a sobreposição e o estado aberto. O impacto de foco real fica para hml.

**Aceite.** Versionar teste de carga fria com refresh pendente e posterior `REFRESH_INVALID`. O painel deve desaparecer quando o app entra em `#/`; essa entrada deve ficar sem `helpOrigin`, e o novo login deve ir a `#/home`. Preservar a abertura estática normal sem sessão, a limpeza dos ouvintes e a volta ao detalhe quando a ajuda foi aberta na sessão autenticada.

## Cenários que passaram

- Com sessão estabelecida, simulei 401 no GET de ajuda em `#/m/financeiro/contas-a-pagar?id=payable` e em `#/m/financeiro/aprovacoes`. Em ambos o modal desapareceu automaticamente, a entrada de login ficou sem `helpOrigin` e o novo login restaurou a URL exata. O detalhe de Contas a pagar voltou a mostrar Parcelas.
- Fechamento normal zerou o estado. A navegação para Aprovações reutilizando a mesma entrada, seguida de expiração com ajuda fechada, restaurou Aprovações. Uma troca efetiva de hash com sessão válida manteve o painel aberto. Fechar nesse ponto manteve a nova rota e a próxima expiração também retomou a rota corrente.
- Em três ciclos instrumentados, cada abertura registrou um único ouvinte `closeOnExpiry` e o fechamento deixou zero. A expiração com sessão estabelecida também deixou zero. Um link profundo aberto em sessão autenticada gravou `{helpOrigin: ""}`, fechou automaticamente na expiração e voltou a `#/home` após login.
- As sondas da URL inicial e da carga fria normal passaram. Clique e F1 registraram o guia certo. Fechar um link profundo partindo da raiz deixou `pathname "/"` e hash vazio. Uma nova montagem nessa URL manteve o guia fechado. O teste versionado preservou a troca para tela relacionada e a volta ao detalhe.

## Mutações de `app-payables-help.test.jsx`

| Mutação temporária | Resultado |
|---|---|
| A. O loader deixa de gravar `helpOrigin` | Exit 1. O novo login voltou ao guia em vez do detalhe. |
| B. Os dois chamadores de `expiryNavigation` ignoram o estado | Exit 1. O novo login voltou ao guia em vez do detalhe. |
| C. Fechar mantém o estado antigo | Exit 1. Após expirar em Aprovações, o login voltou ao detalhe antigo de Contas a pagar. |
| D. Suprimir o registro de `closeOnExpiry` | Exit 1. A ajuda permaneceu no DOM sobre o login. |
| Restaurar `109f55e` | Exit 0. Teste integrado 1/1. `git diff --exit-code` confirmou a restauração. |

## Escopo e gates locais

Contra `f6f45a5`, o diff acumulado soma 4 arquivos, +121/−10: `src/app.js` (+4/−2), `src/help-panel.js` (+24/−4), `src/modules/financeiro/index.js` (+1/−1, acionador do módulo desde `0fc722c`) e `tests/app-payables-help.test.jsx` (+92/−3), todos sob `web/staging/app`. `git diff --check f6f45a5..109f55e` passou.

```text
npm run check-ui-imports → 7 arquivos, nenhum import proibido
npm run test:node → 70 passaram, 0 falharam
npm run test:ui -- --maxWorkers=2 --testTimeout=60000 → 327 passaram em 31 arquivos (126,24 s)
npm run help:check → HELP_OK, 34 páginas, índice de 4.369 B gzip
npm run build → Gate de bundle: OK
```

| Fluxo | Bytes gzip | Teto | Folga |
|---|---:|---:|---:|
| app | 29.967 | 30.000 | 33 |
| home-app | 40.927 | 41.000 | 73 |
| ativacao | 32.207 | 33.000 | 793 |
| ajuda | 4.159 | 6.000 | 1.841 |
| financeiro | 89.798 | 90.000 | 202 |
| CSS compartilhado | 9.035 | 11.000 | 1.965 |

O arredondamento do gate exibe `30,0/30,0 KB` na entrada. Um aumento líquido de 34 B gzip já reprova o gate. HTML gerado com `app-42SSYL7A.js` e `app-83a41ace6a7f.css`. Ajuda `help-panel-7FTEIVU4.js` e Financeiro `financeiro-CPALZYX7.js`. CSP do Select `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`, igual ao esperado e ao Caddyfile versionado.

## Publicação e homologação

O artefato `help-75b85ef9c4c4` ainda contém o guia v2 de Aprovações e índice v27. Após o aceite do frontend, publicar 68VRzHUG com c9iN0blU. O guia pt-BR v3 deve sair com índice v28 nessa base. Gerar API e web do mesmo topo para que a ajuda autenticada e a cópia estática sirvam a mesma versão. O corte dispensa migração e mudanças nas regras do Caddy.

Em hml, validar carga fria e recarga depois de fechar com o histórico real do navegador, teclado (Tab, F1 e Escape), foco, troca de aba, guia relacionado e modal de ajuda sobre diálogos do Financeiro. Repetir 401 no fluxo autenticado e refresh inválido com guia já aberto na carga fria, incluindo a volta ao detalhe, a home no link profundo e o formulário de login acessível. Registrar guia v3 e índice v28 pela API e pela cópia estática, entry publicado e ausência de violações CSP.

Revisão em cópia isolada, com respostas HTTP simuladas. Parecer salvo sem commit.
