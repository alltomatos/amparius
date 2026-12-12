# Parecer — reteste das duas condições da tela de Aprovações (`c2f0e98` + `f9fc061`)

Data: 11/12/2026 · Revisor: Analista de Sistemas Amparius
Escopo: `c2f0e98` (branch `feat/approvals-ui`, sobre `16a471d`) e `f9fc061`
(branch `feat/approvals-docs`, sobre `c2f0e98`). Conjunto-alvo do corte:
`5378574` + `cf363ee` + `16a471d` + `c2f0e98` + `f9fc061`. Sem push; HEAD `f9fc061`.

## Veredito

**(a) Condição 1 (teste do guard de foco) — FECHADA. Condição 2 (doc alinhado) — NÃO FECHADA.**
**(b) Publicação do conjunto NÃO liberada neste estado.** O bloqueio é só de documentação
(4 correções curtas, sem código); o teste novo e o gate local do runtime estão verdes.

- `c2f0e98`: só teste, 4 casos novos (lista e detalhe). As duas mutações exigidas derrubam
  2 de 16 cada — o guard agora é morto por teste versionado.
- `f9fc061`: §2, §4 (habilitação), AC1, §3.1/§3.2, Q1, §3.3, §6 e 6.6C conferem com o
  código e com `docs/contracts/finance-approvals-v1.md`. Restam **duas afirmações falsas**
  (§7 "não existe contrato" e §4 "nota visível ao decisor") e dois desvios menores (§3.2
  arquivo da função; §1 "campo previsto no contrato de pagamentos").

## (a) Condição 1 — teste permanente do guard de foco

`git show --stat c2f0e98`: **1 arquivo, +40/−1**, só `web/staging/app/tests/approval-queue.test.jsx`.
O `−1` é a linha de import (`describe` acrescentado). Nenhum arquivo de produção.

Casos novos (17-41 do diff): `describe.each` lista/detalhe × {decisão com refetch em voo,
cancelamento}. O caso de decisão espera `api.listApprovals` 2×, diálogo fechado,
`expect(trigger).toBeDisabled()` e então `expect(heading).toHaveFocus()`
(`approval-queue.test.jsx:195`) — é exatamente a asserção que o guard protege.

### Mutações reproduzidas (arquivo de produção alterado só durante o teste, restaurado com `git checkout`)

| Mutação em `ApprovalQueue.jsx:248` | Resultado |
| --- | --- |
| M3a — remover `!trigger.current.disabled` do ternário | **CAI: 2 falhas / 16** (lista e detalhe), na asserção `toHaveFocus` do `h2` |
| M3b — manter o guard e trocar o fallback `document.querySelector('[aria-label=...] h2')` por `document.body` | **CAI: 2 falhas / 16** (lista e detalhe), mesma asserção |

Árvore limpa depois: `git status --porcelain -- web/staging/app` vazio. A lacuna do parecer
de `16a471d` (M3 sobrevivia) está fechada.

## (a) Condição 2 — documento de design vs. código e contrato

### Fecha (verificado)

| Afirmação | Prova |
| --- | --- |
| §2/§4: botões desabilitados de verdade, motivo em texto, precedência permissão → autoaprovação → empresa | `ApprovalQueue.jsx:50-66` (`disabled={disabled}`, `reason` nessa ordem, `title={reason}`, `span` visível) |
| §4: três camadas contra decisão indevida, revalidação em `submit()` com permissão/empresa/solicitante/escopo/status | `onClick` guard (`:62`) e `submit` (`:136-139`) |
| §3.1/§3.2/§7: listagem filtra pelo escopo financeiro efetivo, não pela empresa ativa | `financeScopeFilter` (`scope.go:42-56`) aplicado em `ListApprovals` (`approval_repository.go:678,690-691`); contrato `finance-approvals-v1.md:42-46` |
| Q1/§4/6.6C: decisão revalida escopo (invisível = 404) e empresa ativa (divergente = 403 `COMPANY_NOT_ALLOWED`), sem gravar decisão | `approval_repository.go:431-438` (ordem escopo → empresa → autoaprovação) e `approval_http.go:271-272`; contrato `:90-119` |
| §3.3: nomes vêm da API (`requested_by_name`/`decided_by_name`), ausentes quando não resolvem; nenhuma regra olha nome | `approval_http.go:228-241` (campos opcionais) e enriquecimento (`approval_repository.go:631-666`); decisão por id (`:440`) |
| §6/AC11: foco ao `h2` (`tabIndex=-1`) e devolução ao botão habilitado; `disabled` sai da tabulação | `ApprovalQueue.jsx:185,248`; teste novo |
| 6.6B/6.6C: textos e recarga após 403 | `errorKeys` (`ApprovalQueue.jsx:29-33`), `locales/finance.pt-BR.json:174-175`, `invalidateQueries` (`:157-160`) |
| §1: solicitante vê botões desabilitados | `ApprovalQueue.jsx:53-56`; AC1 do teste (`tests/approval-queue.test.jsx:66-68`) |

### Não fecha — correções exigidas

| Prio | Onde | O que está errado | Correção |
| --- | --- | --- | --- |
| **P2** | §7, primeira frase | "Nenhum contrato para estes endpoints está versionado em `docs/contracts/` (só existem finance-titles-payments-v1.md, finance-cash-sessions-v2.md e outbox-event-v1.md)". **Falso:** `docs/contracts/finance-approvals-v1.md` existe desde `de646c4` (06/12, já na main), foi atualizado no próprio conjunto (`5378574`) e cita este desenho (§7) na linha 6. O diretório tem **31** contratos. | Trocar a frase por referência ao contrato existente (listar o que ele cobre e o que continua fora dele: `GET /{id}` inexistente, sem filtro `kind`, sem cursor). |
| **P2** | §4, bullet "Ausentes (não renderizados)" | "Mostrar ... a nota se o próprio decisor a estiver vendo (a tela não esconde a nota do decisor para ele mesmo...)". **Não implementado:** `approvalResponse` não serializa `note` (`approval_http.go:215-252`), o detalhe não lê `row.note` (`ApprovalQueue.jsx:194-211`) e o contrato diz que a nota não sai no payload (`finance-approvals-v1.md:87-88`). A mesma §4 afirma "nunca mostrado para o solicitante original no histórico/payload", o que sugere que outros veem — hoje ninguém vê. | Descrever o comportamento real: nota só no formulário, persistida em `finance.approval_decision` e não devolvida pela API; ou abrir demanda de produto para exibi-la (com critério de quem vê). |
| P3 | §3.2 | Atribui `financeScopeFilter` a `approval_repository.go`. A função está em `internal/modules/finance/scope.go:42`. | Corrigir o arquivo citado. |
| P3 | §1, passo 4 | "campo já previsto no contrato de pagamentos". O contrato `finance-titles-payments-v1.md` **não** documenta `approval_id` (só `APPROVAL_REQUIRED` e o teto), embora a API aceite (`production_http.go:280`) e o web envie (`SettlementDialog.jsx:50`). | Documentar `approval_id` no contrato de pagamentos ou suavizar a frase; registrar a lacuna de contrato. |
| P3 | §5 (6.7/6.8) e §6 | Fala em "toast"; a tela usa `<p role="status">` inline (`ApprovalQueue.jsx:188`). | Alinhar o rótulo ao padrão real da tela. |
| P3 | Cabeçalho | Status cita `cf363ee` como backend, mas omite `5378574`, que é a base dos nomes e do próprio contrato. | Citar o conjunto completo. |

Nada acima exige mudança de código, de contrato existente ou de build; são edições de texto
no desenho (≈10 linhas). Não há contradição com a tela aprovada em `16a471d`.

## Gate local (HEAD `f9fc061`)

| Comando | Resultado |
| --- | --- |
| `node --test tests/*.test.mjs` | **70/70**, 0 falhas |
| `npx vitest run` | **31 arquivos, 327 testes, 0 falhas** (323 + 4 novos) |
| `npm run help:check` | `HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado`; `docs/userguide/index-version.txt` = **25** |
| `npm run build` | `app 29.9/30.0`, `home-app 40.9/41.0`, `ativacao 32.2/33.0`, `ajuda 4.0/6.0`, **`financeiro 89.8/90.0`**, `CSS 9.0/11.0`; entry `app-DPAZSATB.js`; `CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`; **Gate de bundle: OK** |

Migração: nenhuma. Última continua `0075_finance_title_duplicate_lookup.sql`; `git diff
5378574..f9fc061` não toca `migrations/` nem `deploy/`. O hash de CSP do build é o mesmo
de `deploy/staging/Caddyfile:247,262`.

## (b) Publicação

**Não liberada neste estado**: a condição 2 era condição de publicação e as duas afirmações
P2 acima continuam falsas no documento que vai para a main. Como o bloqueio é textual:

1. Corrigir §7 e §4 (P2) e, de preferência, os P3 — commit só de doc (sem código, sem build).
2. Reexecutar apenas `help:check` (a doc não entra no bundle nem no catálogo; resultado
   esperado: 33 páginas, índice 25).
3. Publicar o conjunto `5378574` + `cf363ee` + `16a471d` + `c2f0e98` + o commit de doc.

Condições do corte (inalteradas e confirmadas):

- **API + web no mesmo apply**: backend de nomes (`cf363ee`) e web (`16a471d` + `c2f0e98`).
  A tela degrada sem o backend (id abreviado), mas a fatia só entrega valor com os dois.
- **Sem Caddy e sem migração**: CSP `sha256-441z…` já é o da borda; nenhum arquivo em
  `deploy/` ou `migrations/` no diff.
- **Rollback do web**: voltar só o diretório web para `app-EMPVCM52`. A API nova com a tela
  antiga continua correta (a tela antiga usa `aria-disabled` e id abreviado).
- **Smoke em hml** com dois usuários reais + um somente leitura (itens abaixo).

## (c) O que só o hml prova

- `disabled` nativo barrando mouse e Tab reais (jsdom aproxima).
- Tooltip de botão desabilitado **não** abrir (`pointer-events`) e o motivo em texto bastar.
- Foco visível (`outline`) no `h2` ao fechar o diálogo.
- API e web publicados juntos de fato: nomes resolvidos no tenant real nos dois sentidos,
  `403 COMPANY_NOT_ALLOWED` e `404` de pedido fora do escopo com sessão/empresa reais.
- Header CSP da borda servindo o chunk novo e convivência com cache/bundle anterior.
- Leitor de tela: anúncio do motivo visível ao lado do botão desabilitado.

## NEEDS EVIDENCE

- **Smoke em hml** (dois usuários + somente leitura) só é possível depois do corte. Nada
  aqui substitui essa prova; este parecer cobre jsdom, código, contrato e gate local.
- **Decisão de produto sobre a nota de decisão** (§4): exibir ao decisor ou registrar que a
  API não a devolve. Sem essa decisão, a correção mínima é documentar o comportamento atual.

## Evidência de estado

- HEAD `f9fc061` (`feat/approvals-docs`); `feat/approvals-ui` e `feat/approvals-docs` sem
  upstream (`origin` não as contém).
- `git diff 16a471d..HEAD --stat`: 2 arquivos — o documento (+136/−73) e o teste (+40/−1).
- Árvore de `web/staging/app` limpa após a reprodução das mutações; este parecer fica sem
  commit, ao lado dos demais pareceres de `docs/qa/`.
