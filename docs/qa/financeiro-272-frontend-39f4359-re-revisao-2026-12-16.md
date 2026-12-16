# Re-revisão do frontend da #272 (0840119 + 1b781e9 + 39f4359)

Data: 16/12/2026 · Revisor: Analista de Sistemas · Parecer anterior: `financeiro-272-frontend-0840119-parecer-2026-12-16.md`.
Método: leitura do código dos três commits (main local, não enviados ao origin) contra o desenho §§4–5, ADR 0067, ADR 0065 e `auth-login-v1.md`; gates locais reexecutados por mim. Navegador real/HML não foram usados.

## Veredito: LIBERADO PARA PUBLICAÇÃO EM HML (com ressalvas P3 não bloqueantes)

Os 3 bloqueios do parecer anterior estão fechados com teste que reproduz o critério. Não encontrei novo P1/P2.

## Fechamento dos bloqueios

| Bloqueio | Situação | Evidência verificável |
| --- | --- | --- |
| **P1 reenvio idempotente** | **Fechado** | `PayableCreate.jsx:85-90` guarda `{body, key}` na 1ª tentativa; `:110-112` só 400/403/404/409 descartam a tentativa, o resto (transporte, 5xx, 503, indefinido) trava o formulário (`locked`) e mantém corpo+chave; `:84` e `:206` bloqueiam submit e Salvar offline. Teste `payable-create.test.jsx:263` ("perda de resposta… ida e volta offline"): 1º POST perdido, offline não gera POST, online reenvia o **mesmo corpo com `category_id` original e a mesma `Idempotency-Key`**, `created.size === 1`. |
| **P2 escopo global** | **Fechado** | `CategoriesPanel.jsx:24` usa `user.financeScope === "global"`, sem consulta a `/finance-scope` nem `identity.user:read`. O client repassa o `user` do login sem filtrar (`auth-session.js:236`), então o campo chega. Testes `categories-panel.test.jsx:114/149` (global sem `identity.user:read` cria, renomeia, desativa, reativa), `:163` (restrito com os mesmos IDs sem ações globais), `:175` (campo ausente → fail-closed). |
| **P2 seletor/reclassificação** | **Fechado** | `CategoryFields.jsx:25` filtra globais + empresa do título (legado: só globais) sem filtrar por `direction_hint`; rótulo com legenda (`:39`). `TitleCategory.jsx:75` mantém Salvar desabilitado enquanto a categoria escolhida for igual à atual (só motivo não habilita); remoção exige escolher "Sem categoria"; `:83` mostra "De → Para". Testes `categories-panel.test.jsx:190/205/223/249` e `payable-create.test.jsx:315` (AP e AR). |

P3 do parecer anterior: **fechados** — 409 `CATEGORY_INACTIVE` com mensagem própria, limpeza da seleção e invalidação das opções (`PayableCreate.jsx:116-120`, teste `:332`); retorno de foco seguro quando a linha some (teste `categories-panel.test.jsx:175`); bloqueio de título cancelado com `aria-describedby` + `sr-only` (`TitleCategory.jsx:51-53,96-99`). **Não feitos, aceitos como follow-up** (declarados pelo Líder): persistência da visibilidade da coluna Categoria e histórico de categoria (ADR §10.3).

## Mudança de identidade (1b781e9)

- `sessionResponse` (`login_http.go`) é o ponto único de montagem; login, refresh e bootstrap/recovery passam por ele. `financeScope` assume só `global` ou `restricted` (qualquer outro valor vira `restricted`, fail-closed).
- Campo aditivo e informativo: não altera `permissions`, token, RBAC administrativo nem o enforcement do backend (que continua lendo o escopo do banco). Um cliente que forje `financeScope` só vê botões; o backend responde 403. ADR 0065 e `auth-login-v1.md` foram atualizados.
- Sessão já aberta antes do deploy não tem o campo até o próximo refresh/login → UI restrita (fail-closed), sem erro. Informar o Testador.

## Gates locais (executados por mim neste checkout)

```text
check-ui-imports: 7 arquivo(s), nenhum import proibido.
vitest (web/staging/app): Test Files 38 passed (38) · Tests 450 passed (450)
node --test web/staging/client-api.test.mjs: tests 70 / pass 70 / fail 0
build: financeiro 77.8/90.0 KB · entry app-L5DR3KPO.js / app-7592d58e95d5.css · Gate de bundle: OK
help:check: HELP_OK: 38 páginas, índice 4914 bytes gzip
git diff --check d825dbc..39f4359: sem saída
go test ./internal/modules/identity -run TestFinanceScopeHTTPSessionContract: SKIP (AMPA_TEST_POSTGRES_DSN não definido)
```

Observação: o entry reportado pelo Engenheiro Frontend foi `app-YWYDZK6Y.js`; o meu build gerou `app-L5DR3KPO.js` (mesmo CSS). A diferença de hash do JS precisa ser reconciliada pelo CI/CD: publicar e conferir o hash do artefato realmente servido.

## Ressalvas (P3, não bloqueiam)

1. **Cancelar após resultado incerto descarta a tentativa.** `PayableCreate.jsx:205` deixa "Cancelar" habilitado com o formulário travado; reabrir gera nova chave e, se o 1º POST tiver sido gravado, pode duplicar. Mitigação existente: aviso de duplicidade. Sugestão: ao cancelar com tentativa pendente, avisar ou manter a tentativa por escopo. Responsável: Engenheiro Frontend.
2. **Teste Go de contrato `financeScope` não executado aqui** (sem banco de teste). Rodar com `AMPA_TEST_POSTGRES_DSN` antes ou durante a publicação do backend. Responsável: Líder/CI-CD.
3. **Commits locais não enviados ao origin.** O 1b781e9 também incluiu o parecer anterior em `docs/qa/` (era para ficar sem commit); inofensivo, só registrar.
4. Follow-ups já aceitos: coluna Categoria sem persistência; histórico de categoria.

## Para o Testador de Homologação (NEEDS EVIDENCE, não provado por mim)

- Teclado/Esc/foco inicial e retorno de foco nos diálogos; leitura por tecnologia assistiva do bloqueio de título cancelado.
- CSP no navegador servido (0 violações), jornadas com a API publicada com a ADR 0067/backend: criar título com categoria AP e AR; reclassificar e remover categoria; operador global sem `identity.user:read` criando categoria global; restrito sem ações globais; sessão antiga (sem `financeScope`) vira restrita até refresh.
- Perda de resposta real no POST de título (derrubar rede) com um único título criado.

## Não provado
Nenhuma execução em navegador real nem em HML; backend 0079 e API publicada não testados por este parecer; integração Go de identidade não executada (SKIP).
