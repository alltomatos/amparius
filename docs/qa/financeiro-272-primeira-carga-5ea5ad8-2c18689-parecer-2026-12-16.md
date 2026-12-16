# Parecer — filtro Empresa na primeira carga (5ea5ad8) e HEAD final 2c18689

Data: 16/12/2026 · Revisor: Analista de Sistemas · Base: `5ea5ad8` sobre `8b8e71a`, mais o commit de docs `2c18689` já presente no HEAD local. Pedido do Líder: revisar o achado 2 (médio) de `docs/qa/hml-272-categorias-636e1db-2026-12-16.md` e confirmar publicação web-only em HML. Método: leitura do diff e dos testes, gates locais no HEAD final; sem HML autenticado.

## Veredito

**`5ea5ad8` APROVADO e HEAD final `2c18689` LIBERADO para publicação web-only em HML, mantendo API `staging-8b8e71a` e migrations `0079`/`0080`.** Não encontrei bloqueante. O achado 2 está fechado com teste que reproduz o estado de carga, e a atualização do guia de Parcelas (`2c18689`) fecha o P2 de documentação do Testador. O entry final do build é `app-4AOTLROC.js` / `app-7592d58e95d5.css` — diferente de `app-3EBUUWQH.js` (build de `5ea5ad8`) por causa da mudança do catálogo de ajuda, como já previsto.

## 1. Aderência ao achado 2

- `company-labels.js:27-34`: `pending = active && canResolve && query.isPending`; `label()` devolve o id só quando pendente (as opções nem são renderizadas nesse estado); `canResolve` exige `context:read`, escopo autenticado e `api.listCompanies`. Cache existente em refetch tem `isPending=false`, então os rótulos permanecem (sem flash de UUID). Troca de empresa/tenant muda o `queryKey` (tenant, usuário, empresa) e o cache frio nasce pendente.
- `ParcelasPanel.jsx:26-36,81-86`: `FilterSelect` com `loading` renderiza só `<option value="">Carregando empresas…</option>`, `disabled={loading}` e `aria-busy="true"`; após carga, `options` voltam com `value` UUID e texto `Nome · CNPJ mascarado`; fallback para UUID só depois de erro/403/sem permissão/empresa ausente. Em `apply` (`:63-72`) o `FormData` ignora o select desabilitado, então clicar em Aplicar durante a carga não envia empresa antiga.
- `PaymentsPanel.jsx:48-66`: mesma lógica no `select`, usando a chave nova `finance.payments.companyLoading` ("Carregando empresas…") em `finance.pt-BR.json:208`; método/direção seguem com `loading=false`. O `PaymentExport` usa `filters`, não o select.
- Fallbacks preservados: sem `context:read` (`canResolve=false`) não há `pending` nem consulta, mantém UUID; 403/rede/lista vazia/empresa ausente caem no UUID depois que a consulta termina. Os testes antigos de 403/rede/sem permissão foram ajustados para conferir o estado desabilitado antes do fallback.
- Escopo/segurança: nenhuma mudança de contrato, endpoint, permissão, backend ou migração; `GET /v1/companies` continua só com `context:read`, tenant do principal e CNPJ mascarado. A consulta continua a mesma do parecer de `636e1db`.

## 2. Acessibilidade, i18n e regressões

- A11y: `aria-busy` é estado global válido em `select`; `disabled` impede selecionar o placeholder e o texto visível "Carregando empresas…" fica no controle. P3 (não bloqueia): não há região `aria-live`/`role=status`; leitores de tela podem não anunciar a troca automaticamente (o select desabilitado sai da ordem de tabulação) — melhoria opcional, não regressão.
- i18n: `ParcelasPanel` já é PT-BR fixo no restante dos rótulos; o texto novo segue o padrão do painel. Em Pagamentos a chave entrou em `finance.pt-BR.json` e o teste de dívida congelada es-419 foi atualizado de 76 para 77 chaves — coerente com a decisão de manter es-419 congelado.
- Regressões: os testes de Pagamentos/Parcelas e os 450 testes anteriores da #272 continuam verdes; `TitleCategory`/`PaymentsPanel` não tiveram outras alterações de comportamento.

## 3. Gates locais no HEAD final (2c18689)

```text
npm --prefix web/staging/app run check-ui-imports
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.

npm --prefix web/staging/app run test:node
# tests 70 / pass 70 / fail 0

npm --prefix web/staging/app test -- --maxWorkers=2 --hookTimeout=90000 --testTimeout=90000
 Test Files  38 passed (38)
      Tests  464 passed (464)

npm --prefix web/staging/app run build
financeiro       78.0     90.0     12.0
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-4AOTLROC.js / app-7592d58e95d5.css
Gate de bundle: OK

npm --prefix web/staging/app run help:check
HELP_OK: 38 páginas, índice 4900 bytes gzip, desktop validado pelo manifesto.

git diff --check 8b8e71a..HEAD   -> sem saída
git diff --name-only 8b8e71a..HEAD -- migrations internal cmd deploy -> vazio
```

Diff desde `8b8e71a`: apenas `5ea5ad8` (web) e `2c18689` (docs); nenhum arquivo de backend, Caddy ou migração. Portanto a API `staging-8b8e71a` e as migrations `0079`/`0080` seguem compatíveis; o deploy pode ser só do web.

## 4. Commit 2c18689 (docs) e hash do entry

- `2c18689` atualiza `docs/userguide/erp-financeiro-parcelas.md` (v9→v10) e `index-version.txt` (51→52): cita a coluna Categoria, a caixa de seleção que mostra/oculta a coluna, a ausência de filtro por Categoria, o detalhe (Categoria/Sem categoria/Inativa), a reclassificação com motivos, bloqueio de título cancelado/offline e o estado "Carregando empresas…" no filtro Empresa. Conferi contra `TitleCategory.jsx:9,30,38,46-57` e `categories.pt-BR.json`; o conteúdo é aderente. Fecha o P2 de guia do Testador.
- Hash: o build em `5ea5ad8` gerou `app-3EBUUWQH.js` (antes do guia v10); `2c18689` muda `HELP_CATALOG_HASH` (index 51→52 e conteúdo do guia), então o build do HEAD final gera `app-4AOTLROC.js` com o mesmo CSS `app-7592d58e95d5.css`. Publicar o build de `2c18689` e conferir que o `index.html` servido aponta `app-4AOTLROC.js`; se outro commit de docs entrar antes do build, o hash muda de novo.

## Ressalvas (P3, não bloqueiam)

1. **Guia de Pagamentos v7** (`docs/userguide/erp-financeiro-pagamentos.md:56-60`) ainda não cita o estado desabilitado "Carregando empresas…" que `5ea5ad8` também aplicou em Pagamentos; sugestão de uma frase na próxima passagem da Documentação.
2. **A11y:** opcional `role=status`/`aria-live` para anunciar o carregamento; hoje o texto fica visível e o `aria-busy` está no select.
3. **Teste de troca de escopo:** usa `user.companyId` mutado e token dinâmico no fixture; cobre a troca de `queryKey` e o cache frio. Em HML, a troca real também limpa o cache (`clearTenantCache`) e remonta o painel; o roteiro abaixo confirma.

## NEEDS EVIDENCE (Testador de Homologação, após o deploy web)

- Re-testar o achado 2: primeira carga de Financeiro → Parcelas após login, com usuário de 2 empresas — o seletor Empresa deve exibir "Carregando empresas…" desabilitado e depois "Nome · CNPJ mascarado", sem nenhum UUID; confirmar que a requisição de parcelas não envia `company_id` enquanto o filtro está carregando; repetir em Pagamentos; trocar de empresa com cache frio.
- Confirmar o `index.html` servido com `app-4AOTLROC.js` e `app-7592d58e95d5.css`, 0 erros CSP/5xx, e que o guia Parcelas v10 abre pelo "?" citando a coluna Categoria e "Carregando empresas…".
- Fallback UUID sem `context:read` (usuário de teste sem permissão) e em erro/403, e regressão rápida de #272 (categorias/reclassificação) e #269/#271.

Não executei navegador real nem HML autenticado; o parecer cobre código e gates locais.
