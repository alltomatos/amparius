# Parecer — filtro Empresa com nome e CNPJ em Parcelas e Pagamentos (636e1db)

Data: 16/12/2026 · Revisor: Analista de Sistemas · Base: `39f4359` + `636e1db` (main local, 5 arquivos, sem backend). Pedido de Ronaldo em 16/12/2026 (print de `hml.amparius.com/#/m/financeiro/parcelas` com UUID no seletor Empresa). Método: leitura do commit e dos contratos, gates locais reexecutados; sem navegador real e sem HML.

## Veredito: LIBERADO PARA PUBLICAÇÃO EM HML JUNTO COM 39f4359, com ressalvas P2 não bloqueantes

Não há bloqueante de código, segurança ou regressão no commit. O hotfix é estritamente melhor que o estado anterior e não muda o valor enviado à API (`company_id` continua o UUID). Restam duas lacunas que impedem considerar o pedido de Ronaldo **totalmente** fechado: o rótulo só resolve para empresas vinculadas ao login (`identity.user_company`) e perfis padrão `operator`/`auditor` (que têm `finance:read` e não têm `context:read`) continuam vendo UUID; e os dois guias do usuário ficam desatualizados.

## O que o commit faz (verificado no código)

- `web/staging/app/src/modules/financeiro/company-labels.js:7-29`: `useCompanyLabel` pagina `api.listCompanies` (`GET /v1/companies`, `limit` padrão 50, cursor até `nextCursor` nulo), busca `{legalName, cnpj}` e devolve `legalName · cnpj`; sem item correspondente, devolve o `id`.
- `ParcelasPanel.jsx:40,81-82,122-126` e `PaymentsPanel.jsx:19,63,103-108`: só o texto da opção muda; `value` segue o UUID e o filtro envia `company_id` UUID. O hook só habilita a consulta quando a aba está ativa e sem detalhe aberto (`active && !titleId` / `active && !detailId`).
- `web/staging/client-api.js:427-431`: `listCompanies` devolve `{id, legalName, cnpj}` com `cnpj` já mascarado pelo servidor.
- Fora do escopo do commit: Categorias já usava o mesmo rótulo (`CategoriesPanel.jsx:25-43`); os demais filtros do Financeiro não exibem seletor de Empresa com UUID.

## Aderência ao pedido de Ronaldo

1. **CNPJ mascarado atende ao contrato vigente, não ao CNPJ integral.** `GET /v1/companies` devolve `cnpj: identity.MaskDocument(company.Document)` (`internal/modules/controlplane/http.go:577-583`, `internal/modules/identity/context.go:227-238`): 10 asteriscos + 4 últimos dígitos para CNPJ de 14 posições. O contrato `docs/contracts/control-plane-context-v1.md:30-35` e a ADR 0038 (`docs/adr/0038-control-plane-cp06.md:33`) mantêm o CNPJ mascarado na listagem; login, cartões de empresa e Configurações > Empresa já usam o mesmo formato. Logo, `Nome · **************0001` é consistente com o restante do produto e resolve o "UUID cru" do print. **CNPJ integral não é possível sem mudar contrato/backend** (demanda própria, se Ronaldo quiser; envolve decisão de exposição de PII/LGPD).
2. **Cobertura parcial (P2, fato comprovado no código):**
   - `GET /v1/companies` lista apenas vínculos de login (`identity.user_company`): `internal/modules/identity/context.go:133-170` e `docs/operations/hml-company-fixture.md:44-46`.
   - O escopo financeiro é independente do vínculo de login: `global` = todas as empresas do tenant (`internal/modules/identity/login_service.go:323-340`, `ListTenantCompanyIDs`) e `restricted` = `identity.user_finance_company`, que "não precisa coincidir com as empresas de login" (comentário em `login_service.go:328-330`). Um usuário global sem vínculo de login com uma filial, ou um restrito autorizado a CNPJ que não é empresa de login, vê essa opção como UUID (`company-labels.js:26-28`).
   - **Perfis padrão sem `context:read`:** `operator` e `auditor` têm `finance:read` e não têm `context:read` (`internal/platform/auth/auth.go:250-251`; matriz em `rbac01a_seed_matrix_test.go:47-55`). Para eles o hook fica desabilitado (`company-labels.js:10,13`) e o filtro inteiro continua com UUID. Isso preserva o RBAC (fail-closed) e não é falha de segurança, mas é a mesma reclamação de Ronaldo para esses usuários.
3. **Fallback sem `context:read`/403/rede/empresa ausente:** aceitável como degradação segura (mostra UUID, não autoriza nada, não quebra a tela). Não é aceitável como estado final do pedido; a correção definitiva depende de backend/contrato (ver Demandas).

## Segurança, RLS e escopo

- `GET /v1/companies` tem rota autenticada com `PermissionContextRead` (`cmd/api/main.go:295`), tenant do principal e RLS; retorna só empresas vinculadas ao usuário, com CNPJ mascarado. O hook só chama a rota quando `effectivePermissions` inclui `context:read`, não inventa endpoint e não usa o rótulo para autorizar nada — o backend continua validando `company_id` no escopo financeiro (`finance-titles-payments-v1.md:67-70,644`). Sem risco novo de RLS/exposição.
- `scope = accessScope(ctx)` exige token coerente com o `user` da sessão (`access-api.js:3-15`); sem escopo a consulta não inicia.
- Cache: `queryKey: ["finance","company-labels", tenantId, userId, companyId]` inclui tenant, usuário e empresa ativa, como exige a ADR 0052; a troca de empresa/logout já limpa o cache (`tenant/query.js:94-105`). Não há vazamento entre tenants/usuários. `staleTime` global de 30 s: renomear empresa pode levar até 30 s (ou reload) para refletir (P3). O `listCompanies` não aceita `AbortSignal` e o hook não passa signal; na troca de escopo a query é cancelada pelo cache, então o impacto é nulo (P3).
- O `ctx` novo em `InstallmentList` não altera `scopeKey` nem a remontagem; hook chamado no topo dos dois componentes, sem violação de regras de hooks.

## Testes e gates locais (executados por mim neste checkout)

```text
npm --prefix web/staging/app test -- --maxWorkers=2 --hookTimeout=90000 --testTimeout=90000
> node --test tests/*.test.mjs
# tests 70 / pass 70 / fail 0
 Test Files  38 passed (38)
      Tests  458 passed (458)

node --test web/staging/client-api.test.mjs
# tests 70 / pass 70 / fail 0

npm --prefix web/staging/app run build
fluxo              JS     teto    folga
app              19.4     30.0     10.6
home-app         41.0     41.0      0.0
ativacao         32.2     33.0      0.8
ajuda             4.2      6.0      1.8
financeiro       77.8     90.0     12.2
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-L5DR3KPO.js / app-7592d58e95d5.css
Gate de bundle: OK

npm --prefix web/staging/app run help:check
HELP_OK: 38 páginas, índice 4914 bytes gzip, desktop validado pelo manifesto.

git diff --check 39f4359..636e1db  -> sem saída
```

Os 8 testes novos (4 em `installments-panel.test.jsx`, 4 em `payments-panel.test.jsx`) cobrem paginação, rótulo `nome · CNPJ`, UUID selecionado/enviado, 403, falha de rede e ausência de `context:read` (sem chamada). Os 450 testes anteriores, incluindo os das categorias/#272, continuam verdes; `39f4359` já estava liberado e não foi alterado por este commit. Folga de `home-app` em 0,0 KB é anterior a este commit (o commit só toca o chunk financeiro).

Lacunas de teste (P3): não há caso para empresa do escopo financeiro ausente de `listCompanies` (o UUID residual), nem verificação de que a aba inativa/detalhe aberto não dispara a consulta.

## Ressalvas e demandas

1. **P2 — Cobertura parcial do rótulo (dono: Líder → Executor Go/Arquiteto de Contrato + Engenheiro Frontend).** Não é bloqueante para publicar o hotfix; é o que falta para fechar o pedido de Ronaldo em todos os perfis. Opções: endpoint de leitura financeira (ex.: `GET /v1/finance/companies` ou campos `company_name`/`company_cnpj_masked` nas respostas de parcelas/pagamentos) com `finance:read` e recorte pelo escopo financeiro; ou incluir os rótulos das empresas do escopo financeiro na sessão. Critério de aceite: (a) usuário `operator`/`auditor` com `finance:read` e sem `context:read` vê `Nome · CNPJ mascarado` em Parcelas e Pagamentos; (b) empresa do `financeCompanyIds` fora de `identity.user_company` também resolve o rótulo; (c) `company_id` enviado continua UUID; (d) teste de contrato + unidade provando os dois cenários e nenhuma exposição de CNPJ integral.
2. **P2 — Guias desatualizados (dono: Documentação e Userguide).** `docs/userguide/erp-financeiro-pagamentos.md:44,56-59` e `docs/userguide/erp-financeiro-parcelas.md:41` afirmam que o seletor mostra o UUID/identificador. Após a publicação passam a estar errados. Critério de aceite: guias dizendo que o filtro mostra `Nome · CNPJ mascarado` quando disponível, com fallback para o identificador, e `HELP_OK` continua verde. Pode entrar no mesmo ciclo de publicação; não bloqueia o código do hotfix.
3. **P3 — Testes dos cenários residuais** (empresa ausente da lista; consulta não disparada com detalhe/aba inativa). Dono: Engenheiro Frontend.
4. **P3 — `staleTime` de 30 s** pode manter nome antigo após renomeação de empresa até o próximo reload; aceitável, só registrar.

## NEEDS INPUT

- **Líder → Ronaldo:** confirmar se o rótulo **mascarado** (`Nome · **************0001`) satisfaz o pedido, ou se ele espera o **CNPJ integral** no filtro. O contrato atual (`control-plane-context-v1.md`, ADR 0038) só expõe CNPJ mascarado em `GET /v1/companies`; integral exigiria nova decisão de produto/contrato e análise de LGPD. Default sugerido: aceitar o mascarado (consistente com login, Configurações > Empresa e Categorias) e abrir a demanda de cobertura para `operator`/`auditor` e escopo financeiro sem vínculo de login.

## NEEDS EVIDENCE

- **Testador de Homologação (após publicar 39f4359 + 636e1db em HML):** owner com `context:read` e as duas empresas vinculadas (vínculo restaurado em `docs/operations/hml-company-fixture.md:77`) — print de Parcelas e Pagamentos com `Nome · CNPJ mascarado`, seleção enviando `company_id` UUID (rede) e 0 violações CSP/5xx. Registrar também: (a) perfil `operator`/`auditor` ainda exibe UUID (lacuna conhecida); (b) empresa sem vínculo de login no escopo financeiro; (c) queda/403 simulada mantém UUID. Observação: o documento da filial de HML é sintético (`fixture-hml-filial-0712` em `hml-company-fixture.md:35`), então o rótulo mascarado pode não ter o formato de 10 asteriscos + 4 dígitos — conferir o formato da matriz também.
- Navegador real, a11y e HML não foram executados por mim; o parecer não prova o comportamento visual/CSP em produção.
