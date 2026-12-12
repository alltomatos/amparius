# Reteste documental — ajuda do Financeiro (062d680)

12/12/2026 · `feat/finance-help-userguide` · delta `c080240..062d680`.

## Veredito

**Merge de `062d680` e publicação do corte completo liberados.** As duas divergências do guia de Contas a pagar foram corrigidas. O corte inclui `0fc722c`, `42505da`, `f4fdf1c`, `109f55e`, `1951815`, `c080240` e `062d680`.

## Evidência do reteste

- O DOM do app montado confirmou um único “?” de tela. A barra de abas precede o conteúdo do módulo e o “?” é o primeiro botão desse conteúdo. A descrição em `erp-financeiro-contas-a-pagar.md:109–114` agora bate com a lista e o detalhe.
- O clique no “?” e o F1 abriram a mesma página v5 tanto no topo do Financeiro quanto dentro de Nova conta. No diálogo, a ajuda abriu no início, em “Propósito”, com a rolagem em zero. O trecho em destaque “Nova conta” está em “Ações”. As asserções usaram o JSON pt-BR do build e o guia renderizado.
- Esc fechou a ajuda, restaurou a URL de origem, devolveu o foco ao “?” do diálogo e manteve Nova conta aberto com valor e vencimento preenchidos. Nas telas, fechar também preservou endereço e foco. O reteste incluiu a transição para uma tela relacionada e a carga fria anônima, além de refresh inválido com volta à Home depois do login.
- A permissão `finance:write`, a carga do formulário sob demanda e a mensagem de falha correspondem ao código existente. O diff acrescenta apenas as correções verificadas, a versão v5 e o índice v29. Os dois arquivos alterados estão em `docs/userguide` (+16/−14). `git diff --check` passou.

## Catálogo e gates locais

Comparei o catálogo de `c080240` com o de `062d680` usando os insumos de cada commit. O índice avançou de 28 para 29 e preservou as 34 páginas e os 32 mapeamentos. Excluído o campo global `indexVersion`, só Contas a pagar pt-BR mudou, de v4 para v5. Aprovações pt-BR segue v3 com o mesmo conteúdo.

```text
npm run test:node → 70/70
Vitest focado (2 arquivos versionados e 3 sondas) → 9/9 em 5 arquivos
npm run help:check → HELP_OK, 34 páginas, índice 4.358 B gzip
npm run build → Gate de bundle: OK
```

Entrada `app-JOPHWISG.js` e CSS `app-83a41ace6a7f.css`. A entrada carrega `help-panel-BS5QTS6N.js`, que aponta para `help-f17fc66e75af`. O JSON estático de Contas a pagar coincide com o gerado para a API. O fluxo app ficou em **29.966/30.000 B gzip**, com **34 B de folga**. Home 40.926/41.000, ativação 32.206/33.000, ajuda 4.156/6.000, Financeiro 89.798/90.000 e CSS 9.035/11.000 B gzip. Hash CSP do Select `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`.

## Roteiro de homologação

1. Publicar API e web gerados de `062d680`, ou do merge que preserve o conjunto revisado. O corte dispensa migração e mudança nas regras do Caddy.
2. Na API de hml, confirmar índice **29/34** e respostas dos guias **Aprovações v3** e **Contas a pagar v5**. Confirmar as mesmas versões e o mesmo índice no catálogo estático. Se o artefato for construído de outro topo de merge, registrar o entry e o hash efetivamente produzidos.
3. Na página publicada, conferir `app-JOPHWISG.js` e `help-f17fc66e75af` quando construídos diretamente de `062d680`. Em navegador real, verificar localização visual do botão abaixo das abas, clique, F1, Esc, retorno de foco, campos preservados, tela relacionada e URL após fechar.
4. Repetir abertura por link profundo, recarga e expiração com sessão estabelecida e durante a carga fria. Registrar console sem violações CSP e versões servidas nas duas origens.

A homologação em navegador real permanece pendente. Parecer salvo sem commit.
