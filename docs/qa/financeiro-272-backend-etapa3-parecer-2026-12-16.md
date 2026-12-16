# Parecer do backend da etapa 3 da #272

**Bloqueado para liberar frontend e HML.** Revisão de `f184e49`, com os cinco commits após `e210033`, contra o desenho da #272, a ADR 0067 e o parecer da revisão 2. Os gates locais passaram. Duas sondas HTTP encontraram problemas de contrato e auditoria, e a reversão local da 0079 retirou grants anteriores à entrega. A 0080 e a decisão de replay do §10.2 são aceitáveis.

## Correções para liberar

| Prioridade | Achado e impacto | Critério de aceite |
| --- | --- | --- |
| P2 | **Auditoria de categoria incompleta e criação sujeita a 503.** O rename registra o mesmo `code` antes/depois, sem os rótulos exigidos pela ADR §9 e pelo desenho §2.7. O `code` deriva de texto livre e pode carregar informação do rótulo para o log. Um rótulo numérico sintético de 12 dígitos produziu `503 FINANCE_UNAVAILABLE` e zero registros após o rollback, pois a auditoria rejeitou o valor do slug. [Criação e slug](../../internal/modules/finance/category.go#L139) · [Detalhe de auditoria](../../internal/modules/finance/category.go#L238) · [Validador](../../internal/platform/audit/audit.go#L282) | Engenheiro Go e Líder devem definir a representação segura da trilha. Preservar o histórico aprovado em mecanismo adequado a texto livre, ou aprovar e documentar expressamente uma trilha sem os rótulos. Manter a guarda genérica de PII. Rótulo válido cria/reexecuta com 201/200 e uma única auditoria. Rótulo proibido pela política recebe 400 documentado, sem gravação. Testar rename, replay e rótulo rejeitado. |
| P2 | **PATCH de centro de custo devolve categoria nula para título classificado.** A resposta e seu replay retornaram 200 com `category_id/category_name: null`; o GET do mesmo título manteve a categoria. Um cliente que aplique a resposta pode apagar a classificação exibida. [Projeção do centro de custo](../../internal/modules/finance/repository.go#L660) · [Serialização comum](../../internal/modules/finance/http.go#L946) | Retornar a categoria persistida na resposta e no replay do PATCH de centro de custo, com teste HTTP de título inicialmente classificado e conferência com o GET. |
| P2 | **Contrato insuficiente para duas superfícies do desenho.** O GET de título expõe ID e nome, mas omite a situação da categoria. A aba Parcelas usa `GET /v1/finance/installments`, que não traz categoria. O desenho §§2.7 e 4.5 pede badge de inativa em detalhe e coluna na aba Parcelas. [Projeção de título](../../internal/modules/finance/title_category.go#L21) · [Contrato de Parcelas](../contracts/finance-titles-payments-v1.md#L216) | Definir e testar como o detalhe recebe o status da categoria e como a lista de Parcelas recebe o nome. Pode-se enriquecer as respostas, com nulos para dados legados, ou aprovar um recorte explícito antes do despacho do frontend. Conferir categoria inativa vinculada, rename retroativo e título sem categoria. |
| P2 antes de HML | **Down da 0079 revoga grants compartilhados de `finance.title`.** A 0054 já concede `UPDATE` em `updated_at` e `version`. Após `down-to 78`, ambas as permissões ficaram falsas, quebrando operações da versão anterior que atualizam essas colunas. [Down 0079](../../migrations/0079_finance_category.sql#L649) · [Grant 0054](../../migrations/0054_finance_title_cost_center_reclassify.sql#L22) | Preservar o grant da 0054 no Down enquanto a 0079 ainda estiver inédita no ambiente alvo. Provar que o conjunto de colunas de UPDATE na 78 é idêntico antes/depois de 79/80. Para HML, publicar procedimento de rollback de binário com schema aditivo e registrar o procedimento de restauração para eventual reversão de dados. |

## ADR 0067, desenho e contratos

- **N-1 atendido.** `seed_categories` é `SECURITY DEFINER`, com `search_path` definido e `REVOKE` para PUBLIC e `amparius_app`, sem dependência de `amparius_migrator`. O teste de onboarding passou, incluindo `42501` para a chamada direta como `amparius_app`. O bootstrap de HML usa o usuário administrativo configurado em `POSTGRES_ADMIN_USER`. A identidade efetiva e a propriedade das funções no ambiente publicado precisam de evidência antes da aplicação. [Migration](../../migrations/0079_finance_category.sql#L181) · [Bootstrap](../../deploy/staging/bootstrap.sh#L29)
- **N-2 atendido pelo código.** O POST de categoria exige o cabeçalho e usa unicidade persistida. Nome exato ativo, mesma direção e escopo visível retornam 200. Nome inativo, variação de caixa ou direção divergente retornam 409. A mesma chave com nome novo pode criar outro recurso. Corrigir a descrição de cache na ADR §2.1 e o critério 15 do desenho. [Handler](../../internal/modules/finance/category_http.go#L53) · [Repositório](../../internal/modules/finance/category.go#L140)
- **N-3 atendido.** Checagem Go retorna 404 para categoria ausente/invisível e 403 para categoria visível incompatível com a empresa do título. Inativa e título cancelado têm 409 próprios. A rede de segurança SQL preserva a FK composta. Corrigir o quadro §6.3 da ADR e o 422 residual do desenho. [Validação](../../internal/modules/finance/title_category.go#L30) · [Trigger](../../migrations/0079_finance_category.sql#L102)
- **N-4 atendido pelo código.** O trigger de categoria chama o validador de domínios e a reclassificação valida `reason_code` em código, dentro da transação. Atualizar §6.1 da ADR para refletir onde o motivo é validado. [Domínios e trigger](../../migrations/0079_finance_category.sql#L136) · [Motivo no PATCH](../../internal/modules/finance/title_category.go#L68)
- **N-5 atendido no CRUD, P3 residual no reseed.** O POST tenta sufixo em colisão de `code`; a suíte confirmou colisão de slug. A sonda de reparo com seed ausente e o nome canônico já ocupado por categoria customizada retornou `23505 category_tenant_global_name_uq`. Esse estado sintético exige ausência prévia do seed. Se o reseed for ferramenta de reparo, definir tratamento explícito que preserve o cadastro customizado e permita diagnosticar a colisão. Corrigir a frase conflitante da ADR §7.1. [Seed](../../migrations/0079_finance_category.sql#L221) · [CRUD](../../internal/modules/finance/category.go#L135)
- **N-6 e 0080 aceitos.** O cascade acompanha a remoção administrativa do pai, preserva as globais ao excluir uma empresa e remove as categorias do tenant quando seu cadastro pode ser excluído. Um título vinculado protege a categoria com `23503 title_tenant_category_fk`, e o papel da aplicação segue sem DELETE em categoria. Manter a 0080 em vez de replicar limpeza em cada teste. Ajustar o comentário da 0080 para incluir categorias customizadas removidas junto com o pai. [Migration](../../migrations/0080_finance_category_fk_cascade.sql#L12)
- **§10.2 aceito e reproduzido.** Repetir o POST de título com a categoria anterior após reclassificar dá 409 `IDEMPOTENCY_CONFLICT`. Um PATCH com a última chave e o mesmo destino devolve o título atual sem duplicar auditoria. Chave anterior com versão original deu 409 `VERSION_CONFLICT`. Documentar esses replays em `finance-titles-payments-v1.md`, junto com os campos de categoria. [Criação](../../internal/modules/finance/repository.go#L498) · [Reclassificação](../../internal/modules/finance/title_category.go#L79)
- **RBAC/RLS e auditoria do título.** A lista declara `finance:read` e as mutações declaram `finance:write`. A prova cobriu respostas por escopo de empresa, referência de outro tenant, RLS de categoria no papel da aplicação e grants por coluna. O PATCH grava IDs anteriores/novos, motivo, autor e versão na mesma transação. Os testes novos montam handlers diretamente e conferem a permissão declarada. Os cenários de middleware real para as rotas novas seguem como prova a acrescentar. [Rotas](../../internal/modules/finance/production_http.go#L83) · [RLS e grants](../../migrations/0079_finance_category.sql#L62) · [Asserções de auditoria](../../internal/modules/finance/title_category_integration_test.go#L153)

## Cobertura adicional para HML

- Consolidar regressões para a desativação concorrente, reclassificação de título pago e legado, classificação preservada após inativação, e ausência de efeito em saldo, Caixa, settlement, `finance.account` e `finance.ledger_entry`. A sonda local demonstrou a desativação primeiro, com o POST e o PATCH esperando no lock e devolvendo 409. Falta provar a ordem inversa e o conflito de versões com centro de custo. Nos fluxos automáticos de funeral/plano, conferir `category_id = null`.
- Cobrir leitura sem `finance:read`, escrita sem `finance:write`, escopo restrito A+B e paginação com a composição real do middleware. A observabilidade específica de mutações e o custo do JOIN na lista de títulos continuam sem evidência própria. Antes de fechar, medir a lista com volume representativo e validar os contadores ou registrar a alteração do critério da ADR §11.
- **NEEDS EVIDENCE ao Líder, para publicar.** Confirmar dono das duas funções de onboarding e papel aplicador em HML, com busca restrita a nomes de papéis. A revisão do bootstrap confirma a configuração usada pelo script, e o banco descartável confirma o comportamento sob seu próprio dono. O ambiente de HML ficou fora desta rodada.

## Gate local reexecutado

Checkout `f184e49`. PostgreSQL 16 em contêiner descartável, porta de loopback dinâmica, `amparius_app` e `amparius_control_app` com `rolsuper=f` e `rolbypassrls=f`. DSNs de teste apontaram somente para esse banco. Aplicadas migrations até 78, depois 79/80. Provas adicionais rodadas via overlay temporário de testes e transações revertidas no mesmo banco.

```text
gofmt -l <arquivos Go do diff>                     [sem saída, exit 0]
git diff --check e210033..f184e49                 [sem saída, exit 0]
go build ./... exit 0
go vet ./... exit 0
npm --prefix web/staging/app run help:check
HELP_OK: 37 páginas, índice 4827 bytes gzip, desktop validado pelo manifesto.

go test -v ./internal/modules/finance -run 'Test(CategoryCRUDPostgres|TitleCategoryPostgres|OnboardingSeedCategoriesPostgres|TitleCostCenterReclassify)' -count=1
--- PASS: TestCategoryCRUDPostgres (0.75s)
--- PASS: TestOnboardingSeedCategoriesPostgres (0.66s)
--- PASS: TestTitleCategoryPostgres (0.84s)
--- PASS: TestTitleCostCenterReclassifyHTTP (1.07s)
--- PASS: TestTitleCostCenterReclassify (0.54s)
ok      github.com/alltomatos/amparius/internal/modules/finance   4.165s

go test ./internal/modules/finance ./internal/modules/identity -p 1 -count=1
ok      github.com/alltomatos/amparius/internal/modules/finance   124.200s
ok      github.com/alltomatos/amparius/internal/modules/identity  66.556s

goose: successfully migrated database to version: 80
0080 down/up: exit 0
goose: no migrations to run. current version: 78
 updated_at | version
 f          | f
goose: successfully migrated database to version: 80
 backfill
       31
 updated_at | version
 t          | t

synthetic numeric category: POST 503 FINANCE_UNAVAILABLE, zero rows after rollback
rename audit: previous/current labels absent; same name-derived code in both states
POST replay after category change: 409 IDEMPOTENCY_CONFLICT
previous PATCH key with original version: 409 VERSION_CONFLICT
cost-center PATCH and replay: 200, category_id/category_name null
GET same title: original category preserved
deactivation race: both POST and PATCH waited on category row; 409/409 after commit
NOTICE: reseed: SQLSTATE 23505, constraint category_tenant_global_name_uq
NOTICE: category held by referenced title: SQLSTATE 23503, constraint title_tenant_category_fk
NOTICE: company cascade: company category removed, 31 global categories preserved
NOTICE: tenant cascade: 0 remaining categories
ROLLBACK
```

O contêiner de testes foi removido ao final. O parecer é a única alteração desta revisão no checkout e segue sem commit. HML ficou fora desta rodada.
