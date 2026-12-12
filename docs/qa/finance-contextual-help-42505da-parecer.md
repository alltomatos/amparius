# Parecer técnico — ajuda contextual do Financeiro (68VRzHUG)

12/12/2026 · `fix/finance-contextual-help` · base `f6f45a5` · revisão de `0fc722c` + `42505da`.

## Merge

**Bloqueado por P2 na URL da abertura inicial.** Em 28 aberturas do app montado em jsdom, clique e F1 abriram o guia correto, mas mantiveram o hash da tela. Por exemplo, em `#/m/financeiro/aprovacoes` o painel exibiu `erp-financeiro-aprovacoes` e a barra de endereço conservou `#/m/financeiro/aprovacoes`. Copiar ou recarregar esse endereço enquanto a ajuda está aberta leva à tela de origem.

Em `web/staging/app/src/help-panel.js:69`, `previous` guarda a URL da tela. A condição de `load` na linha 75 só atualiza o hash em link profundo, depois de mudar para outro guia ou após um hash de ajuda já ter sido definido. Na primeira abertura contextual, os três termos são falsos. O teste versionado cobre o hash após seguir uma tela relacionada e o fechamento do link profundo. A sonda adicional verifica o hash desde o primeiro clique e desde F1.

**Aceite para a correção.** Registrar `#/ajuda/<helpId>` já na abertura contextual por clique e F1. O fechamento deve restaurar a URL exata de origem e o foco no acionador. Manter a troca de hash ao seguir uma tela relacionada, a aba montada com seu estado e a volta para `/` ao fechar um link profundo. Versionar as asserções da primeira abertura e do fechamento imediato.

## Comportamento verificado

- Um único botão de tela visível nas quatro abas e nos detalhes por `?id=`. A rota do módulo sem aba seleciona Caixa e abre `caixa-sessoes-e-conciliacao`. Aprovações, Parcelas e Contas a pagar abrem `erp-financeiro-aprovacoes`, `erp-financeiro-parcelas` e `erp-financeiro-contas-a-pagar`, respectivamente.
- A troca de aba passa por `TabBar.onSelect → onTabChange → changeTab`, que grava `location.hash`. `AuthenticatedApp` interpreta o hash no evento `hashchange`; o clique real em Aprovações gravou a rota e abriu o guia correspondente. A seleção interna de sessão no painel Caixa pode permanecer local e mantém a mesma aba e o mesmo guia. A navegação entre guias usa `history.replaceState`, mantendo a tela de origem montada enquanto a ajuda está aberta.
- Clique e F1 em Nova conta, Abrir caixa, Registrar movimento e Fechar caixa abriram a ajuda dentro do próprio diálogo e fecharam com foco de volta no seu botão. O diálogo de criação usa o mesmo guia de Contas a pagar. Os três diálogos de Caixa têm guias próprios. A sonda usou `app.js`, o roteador e os painéis reais, com respostas HTTP simuladas e a adaptação de geometria exigida pelo jsdom. Nenhum acionador foi injetado.
- O teste versionado comprovou o hash ao seguir uma tela relacionada e a restauração da rota de detalhe ao fechar. Uma montagem separada iniciou de `/#/help/erp-financeiro-aprovacoes` e abriu pelo catálogo estático simulado. Fechar deixou `pathname === "/"` e hash vazio. A remontagem do entry nessa URL exibiu o login e manteve a ajuda fechada. O navegador real permanece pendente.

## Testes locais e build

```text
npm run check-ui-imports → 7 arquivos, nenhum import proibido
npm run test:node → 70 passaram, 0 falharam
npm run test:ui -- --maxWorkers=2 --testTimeout=60000 → 327 passaram em 31 arquivos (202,07 s)
npm run help:check → HELP_OK, 34 páginas, índice de 4.369 B gzip
npm run build → Gate de bundle: OK
```

| Fluxo | Bytes gzip | Teto | Folga |
|---|---:|---:|---:|
| app | 29.946 | 30.000 | 54 |
| home-app | 40.906 | 41.000 | 94 |
| ativacao | 32.186 | 33.000 | 814 |
| ajuda | 4.104 | 6.000 | 1.896 |
| financeiro | 89.798 | 90.000 | 202 |
| CSS compartilhado | 9.035 | 11.000 | 1.965 |

Entry `app-WLE3G3DT.js` carrega `help-panel-QJIRLVZ4.js` sob demanda. Chunk publicado do Financeiro `financeiro-CPALZYX7.js`. CSS `app-83a41ace6a7f.css`. Hash do Select igual ao esperado no build e no Caddyfile versionado, `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`. Catálogo gerado `help-75b85ef9c4c4`, índice v27, guia de Aprovações ainda v2.

## Sensibilidade do teste versionado

O teste `app-payables-help.test.jsx` monta `app.js` e `AuthenticatedApp` com o roteamento e a ajuda reais. Alterei um ponto por execução em cópia isolada e executei `vitest run tests/app-payables-help.test.jsx`.

| Alteração temporária | Saída |
|---|---|
| Retirar o botão do cabeçalho em Aprovações | Exit 1. Botão “Abrir ajuda desta tela” ausente, linha 143. |
| Resolver Aprovações para o screenId de Caixa | Exit 1. Cabeçalho `erp-financeiro-aprovacoes` ausente, linha 148. |
| Restaurar a comparação estrita de Parcelas | Exit 1. Guia `erp-financeiro-parcelas` ausente em `parcelas?id=`, linha 148. |
| Restaurar `/app/` no fechamento do link profundo | Exit 1. Esperado `/`, recebido `/app/`, linha 157. |
| Atualizar o hash só para abertura profunda | Exit 1. Esperado `#/ajuda/erp-financeiro-parcelas` ao seguir o link, linha 136. |
| Restaurar o código de `42505da` | Exit 0. 1/1 teste passou. |

## Publicação conjunta

- Corrigir o P2 e subir a v3 de Aprovações (c9iN0blU) no mesmo corte. Em `docs/userguide/erp-financeiro-aprovacoes.md:97`, substituir a descrição antiga do acesso por botão e F1 na lista e no detalhe, manter o link profundo como caminho válido e ajustar a frase sobre a fila, pois o detalhe usa uma consulta sem filtro de status que pode carregar ou revalidar dados. Remover a referência à pendência já resolvida. Atualizar a versão da página e do índice.
- O guia geral `erp-financeiro.md` não repete a restrição antiga. Sua seção Ações pode documentar a ajuda que acompanha a aba ativa. `erp-financeiro-contas-a-pagar.md` descreve corretamente o acionador do diálogo; pode explicitar também a ajuda do cabeçalho na lista e no detalhe. A busca nos guias do Financeiro encontrou a afirmação de exclusividade apenas em Aprovações.
- Web e catálogo servido pela API precisam sair do mesmo topo. O loader prioriza a página recebida da API na sessão autenticada, portanto subir só o web ainda pode exibir a v2. O Dockerfile contém o catálogo da API em `/app/dist/help`, e o web empacota sua cópia estática em `/dist/help-<hash>/`. O diff revisado dispensa migração e mudança de regras do Caddy. Se a API trocar de porta no procedimento de publicação, atualizar o upstream conforme o runbook e preservar a rota pública `GET /v1/help/*`, a entrada `/` e o hash CSP. Validar também o índice na API interna quando aplicável.

## Evidência pendente em hml

O Testador precisa comprovar, no bundle final, o acionador único, clique/F1, teclado real (Tab, Escape e retorno de foco), prioridade da ajuda dentro dos diálogos, URL inicial e relacionada, restauração da rota e recarga após fechar. Registrar a versão 3 e o mesmo índice no JSON estático em carga fria e na resposta autenticada da API (200/304), as requisições dos chunks publicados e a ausência de violações CSP no console.

Revisão local em worktree isolada. Parecer registrado sem commit.
