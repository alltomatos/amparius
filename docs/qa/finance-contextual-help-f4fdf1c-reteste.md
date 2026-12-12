# Reteste — URL da ajuda contextual do Financeiro (68VRzHUG)

12/12/2026 · `fix/finance-contextual-help` · `0fc722c` + `42505da` + `f4fdf1c` · revisão focada de `42505da..f4fdf1c`.

## Veredito de merge

**Bloqueado por nova regressão P2 na retomada após expiração de sessão.** A falha anterior na URL da primeira abertura está fechada. O delta altera `src/help-panel.js` e o teste integrado. Grava `#/ajuda/<helpId>` no primeiro carregamento e em cada troca de página.

### P2 fechado — fluxo de ajuda

- Em 28 aberturas no app montado em jsdom, o hash já era `#/ajuda/<helpId>` ao solicitar a página e correspondia ao guia mostrado. Cobertura por clique e F1 em Caixa, Aprovações, Parcelas e Contas a pagar, com e sem `?id=`, no módulo sem aba e nos quatro diálogos do Financeiro. Fechar imediatamente restaurou `location.href` exata e o foco no acionador.
- O teste integrado versionado verificou a transição de Contas a pagar para o guia de Parcelas por uma tela relacionada, a volta ao hash do detalhe e o fechamento de um link profundo em `/` com hash vazio.
- Em uma montagem fria na URL canônica `/#/ajuda/erp-financeiro-aprovacoes`, o app abriu a página por meio de resposta simulada com o JSON pt-BR gerado no build. Fechar deixou `/` com hash vazio. Uma nova montagem nessa URL exibiu o login e manteve a ajuda fechada, sem nova consulta do guia. Os testes exercitaram a inicialização do app, com o comportamento físico de recarga reservado ao navegador.

### Novo P2 — perda da rota de trabalho após expiração

1. Em sessão autenticada, abra o guia de `#/m/financeiro/contas-a-pagar` e devolva `401 UNAUTHENTICATED` ao GET de ajuda. A rota é autenticada e documenta esse status em `docs/contracts/help-v1.md`.
2. O app encerra a sessão, vai a `#/` e apresenta o login. Feche a ajuda e autentique-se novamente.
3. No commit revisado, a URL após o login foi `#/ajuda/erp-financeiro-contas-a-pagar`. A asserção da rota de origem falhou. Com a condição anterior restaurada temporariamente, o mesmo cenário voltou a `#/m/financeiro/contas-a-pagar` e selecionou a aba.

`app.js:141` guarda `expiryNavigation(location.hash)`; `login-redirect.js` aceita qualquer hash interno como destino. Durante a ajuda, o hash contém o guia. Assim, o login perde o endereço do trabalho em andamento, inclusive o identificador do detalhe quando presente. O teste de navegação existente cobre a expiração no módulo com o hash da tela, sem a sobreposição da ajuda.

**Aceite da correção.** Ao expirar com a ajuda aberta a partir de uma tela, guardar a rota de trabalho antes de levar ao login. O login deve restaurar a aba ou o detalhe, incluindo `?id=`. Versionar um teste integrado com 401 pela consulta do guia e novo login. Manter a URL compartilhável enquanto a ajuda está aberta, o foco e o fechamento de uma entrada fria em `/`.

## Mutações e teste versionado

- Restaurar a condição de `42505da` → exit 1. O teste integrado registrou seis divergências distintas em lista e detalhe de Contas a pagar, Caixa, Aprovações e Parcelas com e sem ID, incluindo as verificações nas linhas 121 e 155. As asserções `expect.soft` permitiram continuar o teste e reprovaram a execução ao final.
- Desabilitar somente a restauração no fechamento → exit 1. O teste versionado falhou na abertura seguinte, pois a URL residual da ajuda mudou a resolução do guia. A sonda de fechamento imediato acusou diretamente `/#/ajuda/caixa-sessoes-e-conciliacao` em vez de `/#/m/financeiro/caixa`.
- Restaurar `f4fdf1c` → o teste integrado passou 1/1. O `git diff --exit-code` confirmou a restauração dos arquivos versionados da cópia de teste.

## Gates locais

```text
npm run check-ui-imports → 7 arquivos, nenhum import proibido
npm run test:node → 70 passaram, 0 falharam
npm run test:ui -- --maxWorkers=2 --testTimeout=60000 → 327 passaram em 31 arquivos (127,85 s)
npm run help:check → HELP_OK, 34 páginas, índice de 4.369 B gzip
npm run build → Gate de bundle: OK
```

| Fluxo | Bytes gzip | Teto | Folga |
|---|---:|---:|---:|
| app | 29.946 | 30.000 | 54 |
| home-app | 40.906 | 41.000 | 94 |
| ativacao | 32.186 | 33.000 | 814 |
| ajuda | 4.103 | 6.000 | 1.897 |
| financeiro | 89.798 | 90.000 | 202 |
| CSS compartilhado | 9.035 | 11.000 | 1.965 |

O HTML produzido referencia `app-XIRHTTJB.js` e `app-83a41ace6a7f.css`. O chunk de ajuda é `help-panel-CWIRGT5Q.js`; o do Financeiro é `financeiro-CPALZYX7.js`. O hash CSP do Select `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` coincide com o do build anterior e do Caddyfile versionado. Folga do Financeiro dentro do teto.

## Publicação

Publicar, no mesmo corte, a ajuda contextual (68VRzHUG) e o guia pt-BR v3 de Aprovações (c9iN0blU). O artefato atual `help-75b85ef9c4c4` contém o guia v2 e o índice v27. O guia novo deve usar índice v28, se permanecer sobre essa base. Gerar a API e o web do mesmo topo, pois a abertura com sessão usa a página da API e a carga fria pode usar a cópia estática. O diff cumulativo altera apenas arquivos do web. A entrega dispensa migração e mudança das regras do Caddy.

## Evidência pendente em hml

O Testador deve exercitar clique, F1, Tab e Escape em navegador, inclusive com modal do Financeiro aberto, e confirmar foco de volta e URL exata. Validar recarga com o guia aberto, recarga após fechar, telas relacionadas, e retorno à aba após expirar e iniciar sessão novamente. Registrar guia v3, índice v28 nas duas origens, carregamento dos chunks e ausência de violações CSP na borda ativa.

Parecer registrado sem commit. Testes e mutações em cópia isolada.
