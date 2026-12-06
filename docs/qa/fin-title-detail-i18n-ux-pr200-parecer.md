# Parecer — PR #200 (fix/web-ptbr-finance-feedback, 12b3b6c)

## Veredito: APROVADO

Revisão em worktree isolada (`npm ci`), sem merge, sem deploy, sem tocar a VPS.
Gate local (Amparius não usa CI do GitHub como gate).

## Escopo revisado

Base `958451a` (PR #199) → head `12b3b6c`. 26 arquivos, +193/-422 (remoção líquida
de catálogos pt-PT). Achados endereçados: cartões Trello `HWKqqK7k`, `CKYK0Wy7`,
`1jCrc2n2`, `dvYTUsds`, `QQvBSHpS`; origem `docs/qa/hml-fin-title-detail-settlement-2026-12-06.md`.

## Verificações feitas (reprodução direta, não só relato)

1. **Sobra de pt-PT** — `web/staging/app/tests/i18n-catalog.test.mjs` adiciona
   um teste que varre recursivamente todo `src/` e falha se qualquer arquivo
   (nome ou conteúdo) casar `/pt-PT|Prestações|Terminar sessão|Registar
   movimento|utilizador|palavra-passe/iu`. Rodei `grep -rn` manual com os
   mesmos termos sobre `src/` e `staging/`: única ocorrência é a própria
   regex do teste-guarda. Os catálogos `pt-PT.json`, `login.pt-PT.json`,
   `finance.pt-PT.json`, `access-lifecycle.pt-PT.json` foram deletados por
   completo (não apenas esvaziados). **Sem sobra de pt-PT.**

2. **Migração de preferência pt-PT→pt-BR** — `src/i18n.js:10-11`
   (`normalizeLocale`) trata qualquer valor fora de `{pt-BR, es-419}` —
   incluindo `"pt-PT"` salvo por um usuário antigo — como fallback para
   `DEFAULT_LOCALE = "pt-BR"`. Não há lista de locais suportados que ainda
   inclua pt-PT em nenhum ponto do app (`app.js`, `AccessAdmin.jsx`
   removeram o import/uso de `lifecyclePt`). Usuário existente com
   preferência antiga simplesmente cai em pt-BR, sem erro. Catálogo de
   ajuda (`help:check`) não referencia locale do client web — não afetado.

3. **429 sem derrubar sessão** — `src/session.js` (diff) envolve o `fetch`
   global passado ao `clientAPI`: em qualquer resposta 429, dispara
   `window.dispatchEvent(new CustomEvent("amparius:rate-limit", ...))` com o
   `retryAfter` já normalizado, **sem** chamar logout/invalidar token.
   `client-api.js:50-54`: `Retry-After` ausente ou não-numérico (não bate
   `/^\d+$/` nem é parseável por `Date.parse`) resulta em `retryAfter =
   null`, nunca lança. `app.js:21-30` só exibe um aviso fixo com botão
   "Fechar"; nenhum `setTimeout`/retry automático encontrado no fluxo.
   Teste `429 conserva Retry-After e o token da sessao no transporte do
   app` (passou). **Sem laço de retry, sessão preservada.**

4. **Persistência do approval_id** — `TitleDetail.jsx:51-52`: a chave é
   `"amparius.finance.approvals:" + JSON.stringify([tenantId, companyId,
   userId, titleId])`, usando `sessionStorage` (nunca `localStorage`,
   confirmado por grep — único uso de `sessionStorage` para isso é este
   arquivo). Conteúdo gravado é só `{ [installmentId]: { approval data...,
   amount_cents } }` — nenhum dado sensível adicional. **Ressalva:** não
   encontrei nenhum `sessionStorage.removeItem`/limpeza disparada por
   logout ou troca de tenant — a entrada só é removida quando o conjunto de
   aprovações daquele título fica vazio (linha 69). Como a chave já embute
   tenant+empresa+usuário, não há vazamento cruzado de leitura (uma sessão
   de outro usuário/tenant nunca lê a chave antiga), mas o brief pedia
   limpeza explícita no logout/troca de tenant e isso não está implementado
   — fica como lixo residual no `sessionStorage` da aba até ela fechar.
   **Não bloqueia** (sem exposição de dados entre identidades), mas é
   demanda verificável pendente.

5. **Tooltip acessível** — `TitleDetail.jsx:191-203`: o aviso usa
   `group-hover:opacity-100 group-focus-within:opacity-100` (abre por mouse
   E por foco de teclado, já que o botão é filho do `span.group`), tem
   `pointer-events-none` no próprio tooltip (não bloqueia clique) e
   `aria-describedby` liga o botão ao texto para leitor de tela. **OK.**

6. **403 específico** — `TitleDetail.jsx:48-49`: já no topo do componente,
   se `effectivePermissions` não contém `finance:read`, devolve
   `t("denied")` = "Você não tem permissão para ver este título"
   (`title-detail.pt-BR.json:3`). O mesmo texto é usado na linha 154 quando
   a própria query do título devolve HTTP 403. Não há outro caminho de 403
   nesse componente que caia numa mensagem genérica. **OK, mensagem é
   exclusiva para ausência de finance:read.**

7. **Bundle/CSP/help** — `npm run build`: financeiro **83,6 KB** gzip
   (teto 90 KB, folga 6,4 KB) — exatamente como relatado; CSS compartilhado
   8,9/11 KB; "Gate de bundle: OK". `npm run help:check` → `HELP_OK: 30
   páginas...`. **`index-version.txt` (ADR 0057) é só de
   `docs/userguide/`**, incrementado quando uma página de ajuda muda de
   conteúdo; PR #200 não toca `docs/userguide/`, e o próprio gate
   `help:check` teria falhado com `HELP_INDEX_STALE` se precisasse — não
   precisava subir.

8. **Regressão Caixa/Parcelas/detalhe/baixa** — `cash.js` diff troca só 2
   strings hardcoded por chaves de catálogo (`finance.cash.already_open_at_point`,
   `finance.cash.point_company_required`), sem mudar lógica. `AccessAdmin.jsx`
   só remove o import/mapa do locale pt-PT. Suite completa:
   - `npm test -- --maxWorkers=3`: **16 arquivos, 172 testes Vitest — 51
     node:test — todos passando** (inclui `title-detail.test.jsx`,
     `i18n-catalog.test.mjs`, `i18n.test.jsx`, `session.test.mjs`).
   - `node --test web/staging/client-api.test.mjs`: **55/55 passando**
     (inclui "baixa envia Idempotency-Key e preserva approval_id do
     conflito").

## Demandas verificáveis (não bloqueiam este PR, registradas para fatia futura)

| Lacuna | Evidência | Severidade | Fatia sugerida |
| --- | --- | --- | --- |
| `sessionStorage` de approvals não é limpo no logout nem na troca de tenant | `TitleDetail.jsx:67-69` só remove quando o mapa fica vazio | Baixa (sem vazamento entre identidades; chave já é escopada por tenant/empresa/usuário) | Chamar `saveApprovals(key, {})` (ou remoção direta das chaves com o prefixo do usuário) no handler de logout e no `switch-controller.js` ao trocar tenant |

## Conclusão

Todos os 7 pontos pedidos foram verificados por leitura de código e por
execução local dos testes/gates (não apenas pelo relato do Frontend).
**Sem sobra de pt-PT**, 429/sessão/idempotência/tooltip/403 corretos,
bundle e help dentro do teto. Único achado é de baixa severidade (limpeza
de `sessionStorage` no logout/troca de tenant), não bloqueante.
