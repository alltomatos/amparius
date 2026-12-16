# Parecer do frontend da #272

**Publicação em HML bloqueada para o commit `0840119`.** Revisei a interface contra o desenho §§4–5, a ADR 0067 e o contrato HTTP. Os gates locais passaram. As sondas em jsdom reproduziram troca de chave no reenvio de título, bloqueio indevido de ações globais e erros na seleção de categoria.

## Bloqueios e critérios de aceite

1. **P1 — risco de duplicar título e parcelas no reenvio.** Após erro de transporte no primeiro POST com categoria, simulei o evento offline e cliquei em Salvar conforme a mensagem da tela. O segundo POST saiu sem `category_id` e com outra `Idempotency-Key`. As duas requisições foram observadas no mock. Se a API tiver confirmado a primeira antes de perder a resposta e receber a segunda, a nova chave permite outro lançamento. O defeito afeta o formulário comum a Contas a pagar e a receber. **Aceite:** se o resultado do primeiro envio for incerto, preservar corpo e chave no reenvio, inclusive após mudança de conectividade. Enquanto offline, impedir novo envio e preservar a tentativa. Cobrir perda da resposta após registro do primeiro pedido, transição offline e retomada online, com uma única criação de título e parcelas. [Formulário e geração da chave](../../web/staging/app/src/modules/financeiro/PayableCreate.jsx#L81) · [Ação de salvar](../../web/staging/app/src/modules/financeiro/PayableCreate.jsx#L192) · [Persistência e comparação da chave](../../internal/modules/finance/repository.go#L499)
2. **P2 — escopo global depende de permissão administrativa alheia ao Financeiro.** A UI só reconhece escopo global via consulta que exige `identity.user:read`. Com o perfil de sessão de um operador com escrita financeira e sem essa permissão, a sonda mostrou a categoria global sem ações e o formulário sem opção de criação global. O backend autoriza essas operações por `finance:write` e escopo global, e o desenho os exige no critério 1. `financeCompanyIds` descreve a lista acessível e pode coincidir para um usuário global e um restrito. **Aceite:** usar uma informação autoritativa do próprio escopo financeiro, acessível a esse perfil sem ampliar RBAC administrativo, por exemplo na sessão ou em leitura própria. Cobrir global sem `identity.user:read` criando, renomeando, desativando e reativando categoria global e restrito com os mesmos IDs sem ações globais. Em escopo desconhecido, manter a proteção atual até obter confirmação. [Consulta e gates da UI](../../web/staging/app/src/modules/financeiro/CategoriesPanel.jsx#L23) · [Permissão da rota](../../internal/modules/identity/rbac_admin_http.go#L63) · [Semântica de financeCompanyIds](../../internal/modules/identity/login_service.go#L104) · [Critério 1](../design/financeiro-272-categorias-gerenciais.md#L578)
3. **P2 — seletor contraria as regras de aplicabilidade.** A sonda mostrou categoria de empresa em título legado porque o diálogo usa a empresa da sessão quando `title.company_id` é nulo. O backend rejeita essa escolha. A sonda também mostrou que uma categoria ativa marcada AR desaparece na seleção AP, embora `direction_hint` seja orientativo. Além disso, em título já classificado, selecionar apenas o motivo habilita Salvar e envia remoção da categoria por padrão. **Aceite:** título legado oferece somente globais. Título de empresa oferece globais e categorias ativas dessa empresa independentemente do sentido indicado. Remoção exige escolha explícita, e selecionar apenas o motivo mantém o botão desabilitado. Cobrir criação AP e AR, legenda de uso, legado e reclassificação para e a partir de “Sem categoria”. [Seletor](../../web/staging/app/src/modules/financeiro/CategoryFields.jsx#L24) · [Diálogo](../../web/staging/app/src/modules/financeiro/TitleCategory.jsx#L13) · [Checagem no backend](../../internal/modules/finance/title_category.go#L32) · [Uso orientativo no desenho](../design/financeiro-272-categorias-gerenciais.md#L102)

## Aderência e pendências de homologação

- A aba possui filtro por CNPJ e situação, paginação por `next_offset`, loading, vazio, retry, aviso offline e placeholder contábil sem controles. As colunas de títulos/Parcelas usam `category_name`; o detalhe exibe o selo inativo. O client usa PATCH, versão esperada e chave onde exigido. Motivos de reclassificação seguem os códigos do contrato. O i18n usa pt-BR como fallback dos textos específicos. O guia e o registro de ajuda da tela passaram em `HELP_OK`. [Aba](../../web/staging/app/src/modules/financeiro/CategoriesPanel.jsx#L47) · [Client HTTP](../../web/staging/client-api.js#L495) · [Guia](../userguide/erp-financeiro-categorias.md)
- **P3**. A criação de títulos agrupa todo 409 na mensagem de conflito com lançamento anterior, inclusive `CATEGORY_INACTIVE`. Exibir a mensagem de categoria inativa e atualizar as opções nesse caso. A coluna Categoria usa estado local de visibilidade, e falta comprovar persistência conforme a preferência do usuário. A ajuda de desativação permanece no diálogo e a tela oferece leitura contextual. O histórico de categoria continua como evolução documentada no §10.3 da ADR. [Tratamento de erro](../../web/staging/app/src/modules/financeiro/PayableCreate.jsx#L110) · [Preferência no desenho](../design/financeiro-272-categorias-gerenciais.md#L516) · [Histórico na ADR](../adr/0067-categorias-gerenciais-titulos.md#L610)
- **NEEDS EVIDENCE para o Líder na homologação**. Teclado, Esc, foco inicial e retorno de foco, inclusive quando a desativação remove a linha e o botão de origem sai do DOM. O motivo do bloqueio de título cancelado usa `title`; provar que é perceptível por teclado e tecnologia assistiva. Verificar CSP no navegador servido por HML, com as jornadas realizadas pela API publicada. Nesta rodada foram verificadas DOM simulada, leitura de código e regras do build. [Foco do diálogo](../../web/staging/app/src/modules/financeiro/CategoryDialog.jsx#L35) · [Botão do título cancelado](../../web/staging/app/src/modules/financeiro/TitleCategory.jsx#L48)

## Gates locais e sondas

```text
npm --prefix web/staging/app run check-ui-imports
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.

npm --prefix web/staging/app test -- --maxWorkers=2 --hookTimeout=90000 --testTimeout=90000
# tests 70
# pass 70
Test Files  38 passed (38)
     Tests  437 passed (437)
  Duration  144.57s

node --test web/staging/client-api.test.mjs
# tests 70
# pass 70

npm --prefix web/staging/app run build
financeiro       77.6     90.0     12.4
entry: app-AENOSQE3.js / app-7592d58e95d5.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK

npm --prefix web/staging/app run help:check
HELP_OK: 38 páginas, índice 4914 bytes gzip, desktop validado pelo manifesto.
npm --prefix web/staging/app ls react react-dom
└── (empty)
git diff --check d825dbc..0840119             [sem saída, exit 0]

Sondas temporárias em Vitest/jsdom com API simulada, 4 reproduções confirmadas
✓ finance:write global exige permissão extra para oferecer categoria global
✓ direção indicativa é usada para esconder opção válida
✓ título legado usa empresa ativa e permite remoção selecionando só o motivo
✓ retry após perda de resposta e mudança offline troca corpo e chave
```

O parecer segue sem commit. HML e navegador real ficaram fora desta rodada.
