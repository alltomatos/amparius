# F2 do Financeiro — mapa API × tela, ordem de fatias e critérios de aceite

Data: 14/12/2026. Base: [fila do Financeiro](financeiro-fila-2026-12-14.md),
[ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md),
[ADR 0066 — estorno auditado](../adr/0066-estorno-auditado-baixa-financeiro.md),
[contrato de títulos e pagamentos](../contracts/finance-titles-payments-v1.md),
[mapa funcional](../design/financeiro-mapa-funcional.md) e o estado do código em
`main` (`f938392`). Sem código, sem commit.

Cartões da F2 (IDs atribuídos na ordem do plano; confirmar descrição no Trello
se divergir): **QHQ6ucNT** — Contas a pagar: baixa parcial/total e retomada da
aprovação (#265); **xxTlZHo6** — Pagamentos: lista e detalhe somente leitura
(#269); **996WOQIJ** — Estorno auditado de baixa (#284); **eqeroRDX** —
Pagamentos: exportação CSV com escopo (#270).

## 1. API × tela por cartão

| Cartão / fatia | Existe hoje (backend e contrato) | Existe hoje (web) | Falta (backend/contrato) | Falta (web) |
| --- | --- | --- | --- | --- |
| **QHQ6ucNT** — AP baixa parcial/total e retomada da aprovação (#265) | `POST /titles` (payable, parcelas), `GET /titles` (direction/status/vencimento/cursor), `GET /titles/{id}`, `GET /titles/{id}/installments`, `GET /titles/{id}/settlements`, `GET /settlement-preview` (genérica, já resolve direção payable), `POST /payments` com teto + `409 APPROVAL_REQUIRED`, `POST /approvals`, `POST /approvals/{id}/decision`, `GET /approvals` e `/{id}`. `SettlePayableInstallment` reaproveita `SettleInstallment` e consome `approval_id` uma vez (`payment_tenant_approval_uq`). F0 provou 409 + aprovar + repetir em AP. | `PayablePanel`/`PayableCreate`/`TitleDetail`/`SettlementDialog`; baixa AP por valor digitado; `APPROVAL_REQUIRED` guarda `{approval_id, body}` em `sessionStorage` e mostra "Repetir baixa"; fila em Aprovações; link de volta cai em Parcelas (`?id=`), não em Contas a pagar. | 1) `GET /approvals` só filtra `status`; falta filtro aditivo por `kind`/`subject_id` (ou outra leitura por parcela) e sinal de aprovação já consumida (`consumed`/`used`, derivado de `EXISTS payment approval_id`) para a tela saber se pode retomar; 2) `GET /settlement-preview` já serve AP, falta só expor no contrato/teste que vale para payable; 3) conferir que o detalhe do título devolve saldo líquido coerente após 409 (achado 2 do F1 é de refrescamento no cliente). Nenhuma migration provável. | Expor no diálogo AP o mesmo seletor Quitação total/Baixa parcial + composição oficial (prévia) já usado em AR; após 409 por saldo alterado, atualizar também o cabeçalho do título (Pago/Saldo); retomada persistente em Contas a pagar: buscar aprovação da parcela no servidor (não depender só do `sessionStorage`), mostrar estado aprovada/rejeitada/consumida e "Retomar baixa" com valor aprovado; link de Aprovações leva à aba/detalhe de origem (AP) e não só a Parcelas; testar recarga/outra aba. |
| **xxTlZHo6** — Pagamentos: lista e detalhe (#269) | `finance.payment` + `finance.settlement` (append-only, RLS, composição em 0003/0059); `POST /payments`; `GET /titles/{id}/settlements` (histórico por título, tenant-wide, `limit`/`offset`); `audit.log` da baixa; `party_name` via serviço Party. **Não existe** `GET /finance/payments` nem detalhe do pagamento; contrato não define lista. | Aba `pagamentos` é `coming_soon` em `tabs.js`; `ComingSoonPanel`, sem rede; `help-coverage.json` tem `erp.finance.payments`/`erp-financeiro-pagamentos` como `planned`; `screens.js`/`help-panel.js` ainda não têm a tela; não há guia `erp-financeiro-pagamentos.md`. | Nova rota `GET /v1/finance/payments` (cursor `paid_at,id`, filtros `paid_from`/`paid_to` civis em `America/Sao_Paulo`, `method`, `direction`, `company_id` opcional só para global; retorna payment + composição do settlement + título/parcela + empresa + party_name + resumo de estorno anulável) e `GET /v1/finance/payments/{id}` (detalhe; 404 para outro tenant/fora do escopo; 503 sem escopo). Índice `finance.payment (tenant_id, paid_at, id)` em migration forward-only (sem ele a lista ordenada por data degrada). Contrato: nova seção no `finance-titles-payments-v1.md`. | `PaymentsPanel.jsx` + `PaymentDetail.jsx`, loader em `panel-loaders.js`, `tabs.js` `pagamentos: ready`, métodos no `client-api.js`, estados 401/403/404/503/vazio/carregando, filtros e cursor/"Carregar mais", i18n pt-BR (es-419 débito congelado), guia novo `erp-financeiro-pagamentos.md`, `help-coverage.json` published, `screens.js` `erp.finance.payments`, `help-panel.js`, `README` dos guias e `index-version.txt`; botão/ações de escrita só na fatia do estorno. |
| **996WOQIJ** — Estorno auditado (#284) | `payment`/`settlement` append-only e `payment.amount > 0`; padrão de auditoria (`audit.AppendTx`), outbox, RBAC (ADR 0056), escopo por CNPJ (#261/ADR 0065); nenhuma tabela/rota/permissão de estorno. | Nada; histórico do título só lista baixas; sem selo "Estornado". | ADR 0066 decidido (P1–P6 de §9); migration `finance.payment_reversal` + domínio `finance_reversal_reason` + RLS/grants/trigger append-only + gatilho de teto/consistência + ajuste de `validate_payment_balance` + índices + permissão `finance:reverse_payment` (semente owner/admin); `POST /v1/finance/payments/{payment_id}/reversal` com `Idempotency-Key`; netting do saldo líquido em leituras (`GetTitleBalance`, `ListInstallmentBalances`, status, settlements) e no caixa/lote; `audit.log finance.payment.reversed`; outbox `finance.payment.reversed` v1; campos `reversal` aditivos em settlements/payments; contrato e Caddy. | Ação "Estornar" no detalhe do pagamento (só com `finance:reverse_payment`, ou desabilitada com explicação), diálogo com motivo obrigatório (código + nota opcional conforme P2), confirmação com valor/efeito, estados offline/401/403/404/409/503, selo "Estornado" com data/motivo no detalhe e no histórico do título, atualização sem reload total; guias e ajuda atualizados. |
| **eqeroRDX** — Pagamentos: exportação CSV com escopo (#270) | Nada de CSV no módulo/backend; filtros e escopo existirão só com a fatia #269. | Nenhum botão de exportação nas listas. | `GET /v1/finance/payments/export.csv` (ou rota equivalente congelada no contrato) com **os mesmos filtros e o mesmo escopo** da lista, `finance:read`; `Content-Type: text/csv; charset=utf-8`, `Content-Disposition` com nome datado; streaming; `audit.log` da exportação (`finance.payments.exported`, ator, filtros, contagem, sem PII); `X-Export-Generated-At` e data-base; formato do CSV (decisão CSV-1 abaixo). | Botão "Exportar CSV" na aba Pagamentos usando os filtros ativos, download via `authorizedFetch` (blob), estados de carregando/erro/401/403/429/offline, aviso de data-base/escopo, teclado/foco; guia de Pagamentos cobre exportação. |

## 2. Ordem das fatias verticais (sequencial; sem paralelismo)

Cada fatia é uma entrega completa (Go/Codex → Frontend Web → Analista → hml →
Testador → docs/Trello/commit). A ordem começa pela menor fatia vertical e
respeita dependências de contrato; não misturar refactor com feature.

### F2-1 — QHQ6ucNT: Contas a pagar, baixa parcial/total e retomada da aprovação

- **Dono:** Go/Codex (pequeno: filtros/consumo em Aprovações e eventual ajuste de leitura) + Engenheiro Frontend Web.
- **Por que primeiro:** menor fatia, sem mudança estrutural de dados; fecha a jornada de AP já existente e destrava a retomada de aprovação na tela própria.
- **Critérios de aceite:**
  - **AP-01** — AP com parcela de R$ 1.000,00: baixa parcial de R$ 400,00 mostra composição oficial do servidor (principal, multa, juros, desconto, valor da baixa e saldo após) e grava um único `payment` (`201`); parcela `partially_paid`, Pago R$ 400,00, Saldo R$ 600,00, cabeçalho do título coerente; baixa dos R$ 600,00 restantes quita (`paid`).
  - **AP-02** — Acima do teto vigente: `409 APPROVAL_REQUIRED` cria um único `approval` pendente e nenhum `payment`; repetir com a mesma `Idempotency-Key` devolve o mesmo `approval_id` sem segundo pedido; valor igual ou abaixo do teto paga direto; sem teto vigente exige aprovação (fail-closed).
  - **AP-03** — Outro usuário com `finance:approve_payment` decide; quem solicitou não decide (`403 SELF_APPROVAL_NOT_ALLOWED`); o solicitante, ao abrir o detalhe do título em Contas a pagar (inclusive após recarga/outra aba/sem `sessionStorage`), vê a aprovação concedida e "Retomar baixa" com o valor aprovado; conclui uma única vez (`201`); reutilizar a aprovação → `409 APPROVAL_ALREADY_USED`; valor divergente → `409 APPROVAL_NOT_GRANTED`; rejeitada não retoma e permite novo pedido; a tela mostra "já utilizada" sem depender de erro.
  - **AP-04** — Após `409 FINANCE_CONFLICT` por saldo alterado, o diálogo e o cabeçalho do título refazem o saldo correto; replay da mesma chave não duplica; read-only não vê ação habilitada; offline não envia; consulta de aprovação respeita escopo por CNPJ; `GET /approvals` com filtro novo é aditivo e mantém resposta atual sem filtro.
  - **AP-05** — Contrato (`finance-approvals-v1.md`/`finance-titles-payments-v1.md`) e guias `erp-financeiro-contas-a-pagar`, `erp-financeiro-parcelas`, `erp-financeiro-aprovacoes` atualizados; testes Go de integração (PostgreSQL, RLS, escopo) e testes web de render/estado/teclado; sem PII em log/evento.

### F2-2 — xxTlZHo6: Pagamentos, lista e detalhe somente leitura

- **Dono:** Go/Codex (API, migration do índice, contrato, testes) + Engenheiro Frontend Web (aba, telas, ajuda).
- **Por que depois da F2-1:** a superfície de detalhe de pagamento será o lugar do estorno (F2-3); a fatia é independente de dados novos e remove o "em breve" com menor risco.
- **Critérios de aceite:**
  - **PAY-01** — `GET /v1/finance/payments` exige `finance:read`; pagina por cursor estável em `paid_at,id`; filtros de período civil inclusivo (`paid_from`/`paid_to` em `America/Sao_Paulo`), `method`, `direction` e `company_id` (só global) combináveis; `limit`/cursor inválidos → `400 VALIDATION_ERROR`; página vazia → `200 {"items":[]}`.
  - **PAY-02** — Escopo e isolamento: global vê o tenant inclusive legado sem CNPJ e pode filtrar por empresa; restrito vê exatamente os CNPJs permitidos e nunca o legado (`company_id` de fora → sem linhas/negação coerente); sem escopo → `503 FINANCE_SCOPE_UNAVAILABLE`; pagamento de outro tenant/fora do escopo no detalhe → `404 FINANCE_REFERENCE_NOT_FOUND`.
  - **PAY-03** — Lista e detalhe devolvem pagamento + composição do settlement (quando existir; legado sem settlement aparece com zeros/principal legado), IDs de título/parcela/empresa, `party_name` pelo serviço Party, `reversed`/`reversal: null` (aditivo), em centavos inteiros e `paid_at` UTC; soma e contagem da fixture conferem com o filtro combinado; nenhum `JOIN` entre schemas.
  - **PAY-04** — Web: aba Pagamentos deixa de ser `coming_soon` e não mostra "Esta função ainda não está disponível"; lista com filtros, cursor/"Carregar mais", detalhe; estados carregando/esqueleto `aria-busy`, vazio, 401, 403, 404, 503/offline distintos; read-only sem ação de escrita; troca de empresa limpa cache/queryKey com tenant e user; teclado/foco; i18n pt-BR (es-419 como débito congelado); bundle do fluxo financeiro ≤ 90 KB gzip JS e CSS ≤ 11 KB gzip; `check-ui-imports` verde.
  - **PAY-05** — Ajuda: `erp.finance.payments` em `screens.js` e `help-panel.js`, `help-coverage.json` `published`, nova página `erp-financeiro-pagamentos.md` (frontmatter/8 seções), `erp-financeiro.md` sem dizer que Pagamentos/Contas a receber são "em breve", `docs/userguide/README.md` sem "planejadas sem página" para pagamentos, `index-version.txt` incrementado; Caddy de staging libera `GET /v1/finance/payments` e `GET /v1/finance/payments/{uuid}` (401 sem token).
  - **PAY-06** — `POST /v1/finance/payments` e `GET /titles/{id}/settlements` mantêm resposta e comportamento atuais (teste de regressão); auditoria/logs sem PII.

### F2-3 — 996WOQIJ: Estorno auditado de baixa

- **Dono:** Go/Codex (implementação) + Engenheiro de Segurança Go (revisão de RBAC/escopo/RLS, conforme cartão) + Engenheiro Frontend Web (ação no detalhe de Pagamentos e selo no histórico).
- **Depende de:** ADR 0066 aprovado (decisões P1–P6 de §9 registradas como aprovadas); F2-2 (detalhe do pagamento) para a UI.
- **Status backend (14/12/2026):** migration 0077 e código implementados;
  reprovações do Analista (`docs/qa/f2-estorno-284-backend-parecer-2026-12-14.md`,
  `docs/qa/f2-estorno-284-backend-parecer-r2-2026-12-14.md` e
  `docs/qa/f2-estorno-284-backend-parecer-r3-2026-12-14.md`) corrigidas:
  encargos após estorno, integridade/autoria sob lock, LIFO com baixa legada em
  trânsito, idempotência com chaves concorrentes sob lock, ordem de locks
  baixa×estorno na mesma sessão de caixa, serialização do status do título em
  estornos concorrentes, lock de caixa/lote antes do cálculo, trilha/resposta
  completas, rota no Caddy e backfill. Testes locais reproduzem cada sonda;
  `go build`/`vet` limpos e suíte de `internal/modules/finance` verde. Falta:
  UI (EST-UI-01/02), revisão de segurança Go e evidência de HML depois dos
  bloqueantes; sem commit/deploy desta rodada.
- **Decisões do estorno (P1–P6):** **aprovadas** em 14/12/2026 e registradas
  no [ADR 0066 §9](../adr/0066-estorno-auditado-baixa-financeiro.md#9-decisões-pendentes-ronaldo--bloco-separado)
  com os defaults recomendados (sem parcial na F2; motivo controlado + nota
  opcional ≤ 500 runas; permissão própria sem segundo aprovador; sessão
  fechada preservada e bloqueio em lote ativo; LIFO; `reversed_at` do
  servidor). Não são mais decisões pendentes.
- **Critérios de aceite:** os **REV-01 a REV-12** do ADR 0066 §10, mais:
  - **EST-UI-01** — Detalhe do pagamento mostra ação "Estornar" só para quem tem `finance:reverse_payment` (ou desabilitada com explicação, conforme padrão aceito); diálogo exige motivo do domínio, mostra valor e efeito (saldo/status resultantes), confirma uma vez, trata offline/401/403/404/409/503 por código, não recarrega a página inteira no sucesso; depois mostra selo "Estornado" com data/motivo e o histórico do título indica o estorno sem esconder a baixa original.
  - **EST-UI-02** — `POST /v1/finance/payments/{uuid}/reversal` liberado no Caddy (`@finance_action`), 401 sem token, 403 sem permissão; contrato (`finance-titles-payments-v1.md`, `outbox-event-v1.md`, `finance-cash-sessions-v2.md` para netting) e guias atualizados (`erp-financeiro-pagamentos`, `erp-financeiro-parcelas`, `erp-financeiro-contas-a-receber`/`contas-a-pagar`, `administracao-acessos-rbac` com a nova permissão); DER com a tabela nova; ajuda/helpId do diálogo registrados.

### F2-4 — eqeroRDX: Exportação CSV de pagamentos com escopo

- **Dono:** Go/Codex (rota CSV, streaming, auditoria da exportação) + Engenheiro Frontend Web (botão, estados, guia).
- **Depende de:** F2-2 (filtros/escopo) e F2-3 (colunas de estorno no CSV); vem por último para o CSV já nascer completo.
- **Status backend (15/12/2026):** `GET /v1/finance/payments/export.csv`
  implementado com os mesmos filtros/escopo da lista, CSV-1/CSV-2 (BOM, `;`,
  CRLF, centavos, datas/instantes, `reference`/`party_name`, neutralização de
  fórmulas, colunas de estorno), streaming em chunks, headers, auditoria
  `finance.payments.exported` sem PII, allowlist do Caddy e contrato
  atualizado; testes locais em PostgreSQL descartável. Falta: UI (botão,
  estados, guia) e evidência em HML; sem commit/deploy desta rodada.
- **Critérios de aceite:**
  - **CSV-01** — `GET /v1/finance/payments/export.csv` usa exatamente os mesmos filtros/escopo da lista (`finance:read`), incluindo global com `company_id`, restrito a CNPJs permitidos e legado sem CNPJ só para global; contagem de linhas e somas dos montantes conferem com a lista/fixture para filtros combinados; escopo não resolvido → `503`; `403` sem permissão; `400` em filtro inválido; nenhum dado de outro tenant.
  - **CSV-02** — Resposta `text/csv; charset=utf-8`, `Content-Disposition: attachment; filename="pagamentos-AAAA-MM-DD.csv"` (data-base em `America/Sao_Paulo`), `X-Export-Generated-At` UTC; formato do arquivo conforme CSV-1 abaixo; streaming sem carregar tudo em memória; sem PII em logs; `audit.log` registra uma entrada `finance.payments.exported` com ator, filtros e contagem (sem nomes/documentos).
  - **CSV-03** — Web: botão "Exportar CSV" na aba Pagamentos com os filtros ativos, trata 401 (encerra sessão), 403/429/503/offline com mensagem por código e botão de tentar de novo; não dispara download vazio; mostra data-base/escopo; teclado e foco; guia de Pagamentos descreve colunas e escopo; ajuda/índice atualizados; bundle dentro do teto.

## 3. Decisões pendentes (fora do ADR 0066)

| # | Decisão | Dono | Default recomendado |
| --- | --- | --- | --- |
| **CSV-1** | **Decidida/aprovada (15/12/2026, Ronaldo "Vai com padrões").** Formato do CSV de pagamentos (encoding, separador, moeda, datas, colunas). | Ronaldo / Líder | **Aprovado:** UTF-8 **com BOM**, separador `;`, datas civis `AAAA-MM-DD` em `America/Sao_Paulo`, instantes `paid_at`/`reversed_at` em RFC 3339 UTC, montantes em **centavos inteiros** (`*_cents`); data-base no nome do arquivo e em `X-Export-Generated-At`. |
| **CSV-2** | **Decidida/aprovada (15/12/2026, Ronaldo "Vai com padrões").** Exportar também `party_name` e/ou `reference`? | Ronaldo / Líder | **Aprovado:** sim, incluir `reference` e `party_name` (dados do próprio tenant); nunca em log/evento. |
| **AP-1** | Retomada da aprovação em outro navegador/dispositivo: o `approval` guarda só valor/parcela/solicitante, não a forma/referência/data escolhidas. | Ronaldo / Líder | Retomar com `installment_id` e `amount_cents` aprovados e pedir forma/referência/data de novo (pré-preencher se o corpo original estiver no armazenamento local da sessão). Persistir o corpo no servidor exige mudança estrutural em `finance.approval`/nova tabela — não entra na F2 sem decisão. |
| **AP-2** | Expor `consumed`/`used` em `approval` de `payment_release`? | Arquiteto/Líder | Sim, campo booleano aditivo derivado de `EXISTS payment approval_id` (sem migration), para a tela de AP mostrar "já utilizada" sem provocar `409`. |

As decisões **P1–P6** do estorno (parcial, motivo/nota, permissão/segregação,
caixa fechado/lote, ordem LIFO, data retroativa) já estão **aprovadas** no
[ADR 0066 §9](../adr/0066-estorno-auditado-baixa-financeiro.md#9-decisões-pendentes-ronaldo--bloco-separado)
(registro histórico da aprovação; a seção 3 lista apenas decisões ainda
pendentes fora do ADR 0066).

## 4. Pontos de contrato, borda e ajuda afetados

### Contratos e documentos técnicos

- `docs/contracts/finance-titles-payments-v1.md`: seções novas de Pagamentos
  (lista/detalhe, CSV) e Estorno (rota/payload/resposta/erros,
  `finance:reverse_payment`), campos `reversal` aditivos em settlements,
  semântica líquida de `paid_cents`/`balance_cents`/`total_paid_cents`/
  `charges_paid_cents`, exemplos em centavos e UTC/data civil; corrigir a
  afirmação de duplicata "contas a pagar" para "contas a pagar e a receber"
  (achado do F1) e a divergência `cash` sem `cash_session_id` (decisão do
  Líder, achado 6 do F1) quando resolvida.
- `docs/contracts/finance-approvals-v1.md`: filtros aditivos `kind`/`subject_id`
  em `GET /approvals` e campo `consumed` (AP-2), sem quebrar a resposta atual.
- `docs/contracts/finance-cash-sessions-v2.md`: esperado/reconciliação/lote
  líquidos de estorno; sessão fechada imutável; `409
  REVERSAL_CASH_SESSION_IN_BATCH`; nenhum `cash_movement` automático.
- `docs/contracts/outbox-event-v1.md`: `finance.payment.reversed` v1
  (payload sem PII/nota; chave `finance.payment.reversed:<reversal_id>`);
  registrar que `finance.payment.settled` v1 do ADR 0058 §9 ainda não é
  publicado pelo código.
- `docs/data/DER.md`: próxima versão com `finance.payment_reversal` e domínio
  `finance_reversal_reason`.
- `docs/userguide/index-version.txt`: incrementar a cada nova versão de guia
  publicada.

### Borda (hml/staging)

- `deploy/staging/Caddyfile`: liberar `GET /v1/finance/payments` e
  `GET /v1/finance/payments/{uuid}` em `@finance_list`/`@finance_detail`;
  liberar `GET /v1/finance/payments/export.csv` (path exato na regra de GET);
  liberar `POST /v1/finance/payments/{uuid}/reversal` em `@finance_action`;
  manter 401 sem token e não expor `/_dev`. Validar com o Especialista CI/CD
  e Deploy na publicação (sem isso a tela/web recebe 404 de borda, como já
  aconteceu com `/approvals/{id}`).

### Ajuda, guias e i18n (ADR 0057)

- **Novo guia:** `docs/userguide/erp-financeiro-pagamentos.md` com
  `help_id: erp-financeiro-pagamentos`, `screen_id: erp.finance.payments`,
  `status: published`; cobrir lista, filtros/data-base, detalhe, CSV/escopo e
  estorno (permissão, motivo, efeito, offline). Remover a página da lista de
  "planejadas sem página" em `docs/userguide/README.md` e incluir na tabela.
- **Atualizar:** `erp-financeiro.md` (v5: Pagamentos e Contas a receber não são
  mais "em breve"; remover o indicador de placeholder da tabela de campos/estados),
  `erp-financeiro-contas-a-pagar.md` (v6: baixa parcial/total com prévia,
  retomada da aprovação na própria aba), `erp-financeiro-parcelas.md` (selo e
  histórico de estorno, link para o detalhe do pagamento),
  `erp-financeiro-contas-a-receber.md` (mesma menção ao estorno, se aplicável),
  `erp-financeiro-aprovacoes.md` (retomada em AP, estado "já utilizada", link
  de volta à origem), `administracao-acessos-rbac.md` (nova permissão
  `finance:reverse_payment` e que não vem de `finance:write`).
- **Metadados:** `docs/design/help-coverage.json` (`erp.finance.payments`
  `planned → published`, remover `deadline`; atualizar nota de `erp.finance`;
  registrar modal do estorno com `screenId`/`helpId` próprios);
  `web/staging/app/src/screens.js` (incluir `erp.finance.payments` e o modal);
  `web/staging/app/src/help-panel.js` (rota `pagamentos` →
  `erp.finance.payments`); `help-panel.js`/`screens.js` de ajuda estática se o
  guia for servido por outro índice.
- **i18n:** novas chaves semânticas em `web/staging/app/src/locales/finance.pt-BR.json`
  (e no catálogo do canvas de tela que for usado); es-419 permanece débito
  congelado da decisão de 10/12/2026, com fallback pt-BR explícito e teste de
  paridade; erros exibidos por código traduzido, nunca mensagem crua; sem PII
  em console/telemetria.
- **Cartões Trello/documentação:** ao fechar cada fatia, Documentação/Userguide
  versiona o guia, atualiza `index-version.txt` e o Líder espelha no Trello
  apenas com evidência do Testador.

## 5. Riscos e dependências

- **Saldo divergente hoje:** leituras somam `payment.amount` e o gatilho/status
  usam principal/`principal_written_off`; a F2-3 precisa unificar a fórmula
  líquida (ADR 0066 §4.2/§4.3) com teste de regressão ou o estorno mostrará
  números diferentes entre título, parcela, caixa e histórico.
- **Pagamento legado sem settlement:** caminho próprio de estorno (tudo
  principal), testado com fixture anterior à 0059.
- **Sessão de caixa fechada/lote:** P4 aprovado no ADR 0066 §9 (sessão aberta
  ajusta o líquido; fechada fora de lote preserva o snapshot; lote ativo
  bloqueia com `409 REVERSAL_CASH_SESSION_IN_BATCH`); nunca reescrever snapshot
  de sessão fechada nem lote importado (ADR 0058 §6).
- **Fila e papel:** executar uma fatia por vez; sem subagentes/paralelismo sem
  autorização explícita do Ronaldo (SOUL + decisão 10/12 item 9). Revisão de
  segurança Go no estorno é revisão de fatia, não execução paralela.
- **Sem prova de hml nesta entrega:** só leitura de documentos/código; o
  estado observado é o dos pareceres F0/F1 de 14/12/2026. Não há teste,
  migration ou bundle executados aqui.
