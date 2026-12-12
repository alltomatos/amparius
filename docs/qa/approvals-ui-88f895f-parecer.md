# Parecer final — doc de Aprovações após `88f895f` (condição 2)

Data: 11/12/2026 · Revisor: Analista de Sistemas Amparius
Escopo: `88f895f` sobre `f9fc061` (branch `feat/approvals-docs`, +92/−43,
só `docs/design/fin-approval-queue-screen.md`). Conjunto do corte:
`5378574` + `cf363ee` + `16a471d` + `c2f0e98` + `f9fc061` + `88f895f`. Sem push; HEAD `88f895f`.

## Veredito

**Condição 2 FECHADA. Publicação do conjunto LIBERADA.**
As cinco correções relatadas existem no documento e batem com código e contrato;
Q5 e Q6 são lacunas reais descritas como pendência, não como comportamento
existente. `help:check` verde (33 páginas, índice 25). O gate de runtime de
`f9fc061` continua válido: o delta é só de documentação.

Ficam registrados **3 P3 de precisão** (pré-existentes, cosméticos, não bloqueiam):
`subject_id` descrito como "navegável" embora o link dependa do parâmetro
`titulo`; estado de carregamento dito "skeleton" mas implementado como texto
pulsante "Carregando pedidos."; e "UUID truncado em cinza" sem estilo cinza no
código. Nenhum é afirmação de contrato, permissão ou fluxo.

## Verificação das cinco correções

| # | Correção relatada | Prova no documento/código | Veredito |
| --- | --- | --- | --- |
| 1 | §7/Fontes apontam `finance-approvals-v1.md` e o que ele cobre; "não é contrato" removido | Doc §7 lista o contrato e as três rotas com permissões, idempotência, escopo, nomes e códigos de erro — tudo confere com o contrato (linhas 15-38, 40-75, 77-119). Fontes citam "v1, implementado em 06/12/2026 e atualizado em `5378574`", coerente com o cabeçalho do contrato e com o `git log` do arquivo | **CORRETO** |
| 2 | §4 sem promessa de nota ao decisor; Q5 registrada | Doc §4: "a API não serializa a nota em nenhuma resposta"; `approvalResponse` não inclui `note` (`approval_http.go:215-252`), o detalhe não lê `row.note` (`ApprovalQueue.jsx:194-211`) e a nota é gravada em `finance.approval_decision.note` (`approval_repository.go:451-456`), fora do outbox e do `audit.log` (`:484-509`) | **CORRETO** |
| 3 | `financeScopeFilter` em `scope.go` (§3.1/§3.2) | Função em `internal/modules/finance/scope.go:42-56`; aplicada em `ListApprovals` (`approval_repository.go:678,690-691`). Doc corrigido nos dois parágrafos e no §7 | **CORRETO** |
| 4 | `approval_id` existe no código e não no contrato; Q6 | 409 `APPROVAL_REQUIRED` emite `approval_id` (`production_http.go:320-322`); `POST /payments` aceita e repassa (`:280,296,315`); reutilização vira `ErrApprovalAlreadyUsed`/409 (`approval_http.go:265`); o contrato de pagamentos não documenta o campo (busca por "approval" só acha `APPROVAL_REQUIRED` e o teto) | **CORRETO** |
| 5 | "toast" → "aviso"; Q3 e §11 | §5 6.7/6.8, §6, AC3 e §10 agora usam "aviso"; Q3 diz "toda a lista visível ao escopo financeiro"; §11 tem os três registros da 2ª revisão | **CORRETO** |

### §7 — o que a doc afirma e o que o código/contrato provam

- `POST /v1/finance/approvals`: `finance:write`, `Idempotency-Key`, exatamente um
  de `installment_id`/`cash_session_id`, visibilidade da parcela/sessão —
  contrato 15-38 e `approval_http.go:41,102-171`.
- `GET /v1/finance/approvals`: `finance:read`, visível pelo escopo (global/restrito/vazio),
  `status` opcional, sem `kind` e sem cursor, nomes opcionais, fail-open, uma consulta,
  autorização por id — contrato 40-75; `approval_http.go:43,201-213`;
  `approval_repository.go:671-726`; `scope.go:42`.
- `POST .../decision`: permissão dinâmica pelo `kind`, `decision`/`note`, nota fora de
  outbox/audit, `COMPANY_NOT_ALLOWED`, `SELF_APPROVAL_NOT_ALLOWED`,
  `APPROVAL_ALREADY_DECIDED`, ordem escopo → empresa → autoaprovação — contrato 77-119;
  `approval_http.go:42,52-82,173-199,271-272`; `approval_repository.go:415-448`.
- Lacunas: `GET /{id}` inexistente (rotas em `approval_http.go:40-44`); sem filtro `kind`
  nem cursor; nota não serializada; `approval_id` fora do contrato de pagamentos — as
  quatro conferem.

### Q5 e Q6 são lacunas, não comportamento

- Q5 descreve a nota como gravada e **não serializada**, e a exposição como pendência que
  exige mudar contrato/payload. Coerente com o contrato (87-88) e com o código.
- Q6 descreve `approval_id` como aceito pelo código e ausente da documentação formal do
  pagamento, com `409 APPROVAL_ALREADY_USED` na reutilização. Confere.
- Nenhuma das duas promete tela, exibição ou campo documentado.

### ACs (reconferidos contra tela/testes)

AC1-2 (disabled real, motivo, clique/Tab inertes, checagem por id) — `ApprovalQueue.jsx:50-66`
e teste `approval-queue.test.jsx:33-72`; AC3-4 — `errorKeys`/invalidação e testes 3 e 4;
AC5-6 — filtros `status`/empresa e teste 5-6-10; AC7 — `:42,167`; AC8-9 — `retryAt`/offline
e testes 8-9; AC10 — `formatCents` com sinal (`format.js:13-24`) e teste; AC11 — foco
(`:185,248`, testes novos); AC12 — `:53-56` + 403 do servidor; AC13 — nomes com fallback de
8 caracteres. Todos os ACs descrevem comportamento presente.

## Gate

| Comando | Resultado |
| --- | --- |
| `npm run help:check` (em `88f895f`) | `HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado`; `index-version.txt` = **25** |
| `git diff --stat f9fc061..88f895f` | 1 arquivo, `docs/design/fin-approval-queue-screen.md` (+92/−43) |

Gate de runtime (herdado de `f9fc061`, sem código alterado depois): Node **70/70**;
Vitest **327/327** (31 arquivos); build **OK** com `financeiro 89,8/90,0`, entry
`app-DPAZSATB.js` e CSP `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`. Sem migração:
última `0075`; o delta não toca `migrations/` nem `deploy/`.

## Publicação — LIBERADA

Condições do corte (inalteradas):

1. **API + web no mesmo apply**: `5378574` + `cf363ee` (backend) e `16a471d` + `c2f0e98`
   (web). A tela degrada sem o backend; a fatia só entrega valor com os dois.
2. **Sem Caddy e sem migração**: hash de CSP já é o da borda; nenhum arquivo em `deploy/`
   ou `migrations/` no conjunto.
3. **Rollback do web** para `app-EMPVCM52`; a API nova com a tela antiga continua correta
   (a tela antiga mostra id abreviado e usa `aria-disabled`).

### Roteiro mínimo do smoke (hml)

1. A (com `finance:write` e permissão de aprovar) tenta baixar parcela acima do teto →
   409 `APPROVAL_REQUIRED` com `approval_id`.
2. Fila e detalhe de B mostram **o nome de A** (`requested_by_name`); sem nome, id de 8.
3. A vê o próprio pedido com botões desabilitados e "Você solicitou este pedido e não pode
   decidi-lo.".
4. C (somente leitura) vê botões desabilitados com "Você não pode decidir este pedido.";
   clique e Tab não abrem confirmação.
5. B aprova → "Decidido por <nome de B>" e data; a fila de A reflete Aprovado.
6. D restrito à empresa 2, pedido da empresa 1 com "Ver de todas as empresas" → motivo de
   empresa; decisão forçada → 403 `COMPANY_NOT_ALLOWED`, sem gravar.
7. Foco: decisão com refetch em voo → foco no `h2`; cancelar → foco no botão de origem.
8. Sem 5xx e sem erro de console; CSS/chunk novos sob a CSP da borda.

## O que só o hml prova

- `disabled` nativo com mouse e Tab reais e ausência de tooltip no botão desabilitado.
- Foco visível no `h2` e retorno ao botão de origem no navegador.
- API e web publicados juntos: nomes resolvidos no tenant real, 403/404 com sessão e
  empresa reais, header CSP da borda servindo o chunk novo.
- Leitura por leitor de tela do motivo em texto ao lado do botão.

## NEEDS EVIDENCE

- Resultado do smoke acima (só existe depois do corte). Nada neste parecer substitui essa
  prova; ele cobre jsdom, código, contrato e gates locais.

## Evidência de estado

- HEAD `88f895f` (`feat/approvals-docs`), sem upstream; `feat/approvals-ui` também local.
- Árvore rastreada de `web/staging/app` limpa; nenhum arquivo de produção/teste alterado
  desde `f9fc061`.
- Este parecer fica sem commit, em `docs/qa/`, ao lado dos anteriores.
