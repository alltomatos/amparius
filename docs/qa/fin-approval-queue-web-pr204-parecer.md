# Parecer — PR #204 (feat/web-approval-queue, e6a308b)

## Veredito: APROVADO COM RESSALVAS

Revisão técnica do QA de Contrato/E2E, executada em worktree isolada
(`D:\dev\amparius-web-approval`, branch `feat/web-approval-queue` @ `e6a308b`),
**sem merge, sem deploy e sem editar código do PR**. Gate local apenas —
o Amparius não usa CI do GitHub como gate (decisão do Ronaldo, 06/12/2026).

> **Ressalva de escopo do parecer:** esta é a validação técnica do QA sobre o
> código, os testes e o contrato do PR #204. **Não substitui o parecer de
> sistema do Analista de Sistemas Amparius**, que está no limite do modelo
> (retorno previsto ~23:20) e segue pendente.

## Escopo revisado

- Base `c0a21c2` (origin/main, merge do PR #203) → head `e6a308b`.
- `git diff --stat c0a21c2..e6a308b`: **11 arquivos, +433/−10**, todos em
  `web/staging` (tela, aba, i18n, link no detalhe do título, client-api e testes).
- Desenho: `docs/design/fin-approval-queue-screen.md` (main em `3e11d1e`),
  §9 com os 10 critérios de aceite.
- Backend consumido: `internal/modules/finance/approval_http.go` /
  `approval_repository.go` (#203 já na main) e
  `docs/contracts/finance-approvals-v1.md`.

## Comandos e saída colada (execução local, não relato)

Ambiente: Windows, Node v22.22.3, npm 10.9.8, `web/staging/app`.

### 1. Suíte completa do client web (`npm test`)

```
> amparius-client-web-app@0.1.0 test
> npm run check-ui-imports && node --test tests/*.test.mjs && vitest run

check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
...
1..51
# tests 51
# suites 0
# pass 51
# fail 0

 RUN  v5.1.2 D:/dev/amparius-web-approval/web/staging/app

 Test Files  17 passed (17)
      Tests  182 passed (182)
   Start at  21:52:22
   Duration  33.45s
```

### 2. Testes do novo componente isolados

```
> npx vitest run tests/approval-queue.test.jsx

 Test Files  1 passed (1)
      Tests  10 passed (10)
   Start at  21:57:17
   Duration  13.50s
```

### 3. client-api (`web/staging`)

```
> node --test client-api.test.mjs
1..56
# tests 56
# pass 56
# fail 0
```

### 4. Demais contratos de `web/staging` (node:test)

```
> node --test *.test.mjs
1..111
# tests 111
# pass 111
# fail 0
```

### 5. Build + gate de bundle/CSP

```
> node build.mjs
...
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              29.2     30.0      0.8
home-app         39.6     40.0      0.4
ajuda             3.8      6.0      2.2
financeiro       87.0     90.0      3.0
CSS compartilhado: 8.9 KB / teto 11.0 KB (folga 2.1 KB)
entry: app-7WM2E5XN.js / app-5901e262ad46.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)

Gate de bundle: OK
```

Financeiro **87,0 KB** gzip contra teto de 90,0 KB (folga 3,0 KB). Para
comparação, o parecer do PR #200 registrou 83,6 KB — a tela nova custou
**+3,4 KB** e ainda cabe no teto, mas a folga caiu de 6,4 KB para 3,0 KB.

### 6. Gate de ajuda

```
> npm run help:check
HELP_OK: 30 páginas, índice 3770 bytes gzip, desktop validado pelo manifesto.
```

## Os 10 critérios do desenho (§9), um a um

| # | Critério | Status | Evidência |
| --- | --- | --- | --- |
| 1 | Com `finance:read` e sem `finance:approve_payment`, a fila é visível e Aprovar/Rejeitar não aparecem em `payment_release` | **Cumprido** | `ApprovalQueue.jsx:44-47` (sem a permissão do `kind`, devolve texto, não botão); teste `1: exibe a fila em modo de leitura` passa |
| 2 | Pedido com `requested_by` = usuário logado nunca tem botões habilitados, mesmo com permissão; tooltip de autoaprovação | **Cumprido** | `ApprovalQueue.jsx:48-58` (`aria-disabled` + `title` + texto visível); teste `2` verifica `aria-disabled="true"`, `title` e que o clique não abre o diálogo nem chama a API |
| 3 | Decidir pedido já decidido mostra "já decidido" e recarrega o estado real, sem erro não tratado | **Cumprido** | `ApprovalQueue.jsx:140-148` (409/403/404 fecham o diálogo e invalidam a query); teste `3` simula 409 e vê "Rejeitado" após o refetch |
| 4 | Clique duplo em Aprovar dispara uma única requisição | **Cumprido** | guarda síncrona `sending` (`:75`, `:128`, `:132`); teste `4` submete o form duas vezes e exige `toHaveBeenCalledExactlyOnceWith` |
| 5 | Filtro "Pendentes" (default) nunca mostra `status != pending` | **Cumprido** | default `:65`, `status=pending` na query `:79-81`, filtro defensivo no cliente `:157-158`; teste `5` recebe uma linha `approved` e não a exibe |
| 6 | Filtro de empresa ativa ligado por padrão nunca mostra outra empresa | **Cumprido** | `activeOnly` default `true` `:67`; filtro `:158`; checkbox "Ver de todas as empresas" `:209`; teste `5/6` (3 linhas → 2 com empresa ativa, 3 com o filtro desligado) |
| 7 | 403 ao abrir a rota sem `finance:read` substitui a página inteira, sem dado antes do bloqueio | **Cumprido; teste parcial** | bloqueio local antes de qualquer query `:34`, e 403 do servidor tratado em `:155`; o teste `7` cobre só a negação local (API não é chamada). O caminho `list.error.status === 403` vindo do servidor **não tem teste** |
| 8 | 429 com `Retry-After` desabilita a decisão pelo tempo informado | **Cumprido; teste parcial** | `client-api.js:50-54` normaliza `Retry-After`; `throttle` `:111-113`; `blocked` inclui `retryAt` `:124`; teste `8` (429 na decisão, botão reabilitado após 1 s). O 429 **no GET** não tem teste |
| 9 | Offline: decisão bloqueada e nada enfileirado para enviar depois | **Cumprido** | `online` + listeners `:69`, `:93-101`; guarda no submit `:128`; teste `9` (offline → botão desabilitado, submit não chama a API, reconectar não reenvia) |
| 10 | Valores em R$ pt-BR, incluindo diferença com sinal | **Cumprido** | `format.js:13-24` (BigInt, sinal preservado); `ApprovalQueue.jsx:185`, `:216`; teste `5/10` valida `R$ 1.234,56` e `-R$ 12,50`. Conferi também `formatCents(-50n)` → `-R$ 0,50` (sinal não se perde abaixo de R$ 1) |

## Achados por severidade

Nenhum achado **alto** ou bloqueante. Nenhuma correção é exigida antes do
merge; os itens abaixo viram ressalva/demanda.

| # | Sev. | Achado | Evidência |
| --- | --- | --- | --- |
| A1 | **Média** | **Aprovação sem contexto do título.** A fila/detalhe mostram `subject_id` (UUID da parcela) como "Referência" e não há `title_id` nem resumo do título/fornecedor no payload. Pela fila, o link leva para a aba Parcelas (lista), não para o título, ao contrário do desenho §4, que prometia navegar para a tela do título quando `subject_type=installment`. Na prática o aprovador decide um pagamento sem ver de que título/parcela se trata. | `ApprovalQueue.jsx:186` (`["Referência", row.subject_id]`), `:193-197` (`TITLE_LIST` sem id quando não veio `titulo`); `approval_http.go:198-227` (sem `title_id`); desenho §4 linhas 148-150 |
| A2 | **Média** | **Contrato não cobre o que a tela consome.** `finance-approvals-v1.md` descreve rotas, permissões por `kind`, erros e a checagem `COMPANY_NOT_ALLOWED`, mas não enumera os campos do item do `GET` (a tela usa 13: `approval_id`, `company_id`, `kind`, `subject_type`, `subject_id`, `amount_cents`, `requested_by`, `requested_at`, `status`, `decided_by`, `decided_at`, `expected/counted/difference_amount_cents`), não documenta `reason_code`, não tem `GET /{id}` (limitação Q4 do desenho) e não diz que `note` não volta na resposta. Com paginação server-side futura, o link direto "não encontrado" fica ambíguo. | `docs/contracts/finance-approvals-v1.md:23-31` e `:65-71`; `approval_http.go:198-227`; desenho §7 (Q4) |
| B1 | Baixa | **Nota da decisão nunca é exibida** — o desenho §4 prevê mostrar a nota ao próprio decisor, mas `approvalResponse` não devolve `note`, só `decided_by`/`decided_at`. Não é vazamento (a nota continua fora do outbox/audit e do solicitante), mas o desenho fica parcialmente não cumprido. | desenho §4 linhas 168-171; `approval_http.go:211-215`; `ApprovalQueue.jsx:188` |
| B2 | Baixa | **Rótulo da aba em es-419 está em português.** `"finance.tabs.aprovacoes": "Aprovações"` no catálogo espanhol (o correto seria "Aprobaciones"). O teste de catálogo só compara chaves/parâmetros, então passa. A tela nova também é toda pt-BR hardcoded (consistente com o `TitleDetail` atual, não é regressão), mas usuário es-419 lê português. | `finance.es-419.json:111`; `tests/i18n-catalog.test.mjs:7-19` |
| B3 | Baixa | **Nome da empresa pode cair para UUID em silêncio.** `listCompanies()` busca só a primeira página (`limit=50`) e erro 403/outro é ignorado; acima de 50 empresas, ou sem permissão em `/v1/companies`, a coluna mostra o UUID truncado. Fallback é aceitável pelo desenho, mas passa despercebido. | `ApprovalQueue.jsx:85-91`; `client-api.js:410-414` |
| B4 | Baixa | **Nomes acessíveis duplicados:** cada linha repete botões "Aprovar"/"Rejeitar" sem valor/empresa no nome acessível; um leitor de tela ouve dezenas de botões idênticos. A explicação visível de bloqueio existe, mas o nome do botão não distingue a linha. | `ApprovalQueue.jsx:52-56`, `:214-220` |
| B5 | Baixa | **Botões desabilitam durante qualquer refetch de fundo** (`blocked` inclui `list.isFetching`, `:124`), sem indicar o motivo; numa fila grande o usuário pode ver o botão "piscar" desabilitado. | `ApprovalQueue.jsx:124` |
| B6 | Baixa | **Cobertura de testes com lacunas:** não há teste para (a) 403 do servidor no GET, (b) 429 no GET, (c) visibilidade da aba Aprovações por permissão, (d) link "Ver pedido de aprovação" do `TitleDetail`, (e) fluxo Rejeitar (payload/texto). A suíte `client-api-tenant-scope.test.mjs` (que varre todas as chamadas bearer por `tenant/company` no header/corpo) **não inclui** `listApprovals`/`decideApproval`. | `tests/approval-queue.test.jsx`; `client-api-tenant-scope.test.mjs:44+` |
| B7 | Baixa | **Desenho desatualizado:** `fin-approval-queue-screen.md` segue com `Status: desenho (sem implementação)`; a fatia já está implementada no PR. | `docs/design/fin-approval-queue-screen.md:3` |

## Contrato vs. uso da tela (item 8 do brief)

**Coberto e correto:**

- `GET /v1/finance/approvals` exige `finance:read` e devolve `{items:[...]}`;
  `status` opcional; sem filtro por `company_id`/`kind`; ordem `requested_at DESC`.
- `POST /v1/finance/approvals/{id}/decision` resolve a permissão pelo `kind`
  (`approve_payment`/`approve_cash`/`approve_cash_batch`), que é exatamente o
  mapa local `kinds` da tela.
- `403 COMPANY_NOT_ALLOWED`, `403 SELF_APPROVAL_NOT_ALLOWED`,
  `409 APPROVAL_ALREADY_DECIDED`, `404`, `400 VALIDATION_ERROR` documentados
  com a mesma ordem de checagem do handler; a tela trata os quatro primeiros
  e o 429 genérico.
- `note` opcional e fora do outbox/audit — compatível com o formulário.
- Todos os campos que a tela lê **existem** em `approvalResponse`; nenhum
  campo inventado no cliente.

**Não coberto (demanda de contrato, não bloqueia a fatia):**

1. Schema explícito do item do `GET` (enum de `subject_type`, presença
   condicional de `expected/counted/difference`, `reason_code`).
2. `GET /v1/finance/approvals/{id}` (Q4): hoje o link direto depende de
   listar tudo e procurar no cliente; com paginação futura o "não encontrado"
   deixa de ser confiável.
3. `note` na resposta (B1) e `title_id`/resumo do título (A1) para o desenho
   §4 ser cumprido.
4. `429`/`Retry-After` na API de aprovações (hoje coberto só pelo limitador
   genérico).

**Conclusão do item 8:** a falta de **título pai** e de **nota da decisão**
é **aceitável para esta fatia** (a fila e a decisão funcionam e o risco de
segurança não aumenta), mas **vira demanda** — sem elas o desenho §4 fica
parcialmente não cumprido e o aprovador decide com pouca identificação do
objeto.

## Regressão verificada

- `TitleDetail.jsx`: única mudança é o texto "Ver pedido de aprovação" virar
  link para `#/m/financeiro/aprovacoes?id=...&titulo=...`; a suíte
  `title-detail.test.jsx` (incluída nos 182) passa.
- `ModuleShell.js`: só acrescenta a mensagem específica de aprovações para
  usuário sem `finance:read`; sem mudança de fluxo de entitlement.
- `index.js`/`tabs.js`: aba Aprovações entra entre Pagamentos e Parcelas;
  a aba some sem `finance:read` e só monta quando ativa (o resto continua
  preservando estado via `visited`, como antes).
- i18n: chaves novas nos dois catálogos; paridade de chaves mantida; sem
  pt-PT reintroduzido (teste guarda passa).
- Build/CSP/aliases: build OK, CSP do `react-select` emitido pelo próprio
  build (`sha256-441z...`), `check-ui-imports` OK.
- `Parcelas`/`Caixa`/`baixa`/`sessão`: sem arquivos tocados fora dos listados;
  suíte completa verde.

## Não provado (fora do alcance desta revisão)

- **hml**: o PR não foi publicado; o web em hml segue `a175eba`. Nada desta
  tela foi exercitado contra API real ou banco real.
- **Concorrência real** de dois aprovadores decidindo o mesmo pedido: o 409
  foi simulado no teste de componente, não reproduzido em servidor.
- **Isolamento entre tenants pela UI**: não exercitado; depende de RLS e de
  teste de backend com dois tenants.
- **429 real** com `Retry-After` do limitador: simulado.
- **Fila grande/paginação server-side** e qualquer p95: não há meta de
  performance específica desta tela; o único número medido é o bundle
  (87,0/90,0 KB gzip).
- **Usuário real sem `finance:read` navegando por URL direta** em hml.

## Observação sobre o tipo de teste

Os testes do componente usam `clientAPI` mockado: eles provam a lógica de
UI (filtro, bloqueio, confirmação, 409/429/offline) e **não** provam o
backend. O comportamento de `403 COMPANY_NOT_ALLOWED`, `409` e RLS foi
validado por leitura do handler/contrato do #203, não por execução — é
exatamente o que o parecer de sistema do Analista e o reteste em hml devem
fechar.

## Conclusão

Os **10 critérios de aceite estão cumpridos**; testes (182 Vitest, 51 node
em `app`, 111 node em `web/staging` — dos quais 56 são o `client-api`) e gates
(bundle 87,0 KB gzip, CSS 8,9/11 KB, CSP, HELP_OK 30 páginas) passam localmente. As ressalvas
são de contrato/UX (A1, A2) e de baixa severidade (B1-B7), nenhuma
bloqueante. **Veredito: APROVADO COM RESSALVAS**, sem merge e sem deploy;
pendente o parecer de sistema do Analista de Sistemas e o reteste em hml
após a publicação.
