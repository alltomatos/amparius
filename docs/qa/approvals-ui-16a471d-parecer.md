# Parecer — tela de Aprovações, commit `16a471d` (feat/approvals-ui)

Data: 11/12/2026 · Revisor: Analista de Sistemas Amparius
Escopo: `16a471d` sobre `cf363ee` (base `5378574`), branch `feat/approvals-ui`, sem push.
Backend do conjunto (`5378574` + `cf363ee`) já liberado e fora de reanálise.

## Veredito

**MERGE LIBERADO para o conjunto (backend + tela).** O código faz o que foi pedido, o gate local está verde e as mutações caem — exceto uma: o *guard* de foco introduzido neste commit não tem teste permanente. Antes da publicação em hml, incluir esse teste e alinhar o documento de design (duas condições curtas, sem risco de código).

- **Condições de publicação:** corte conjunto API+web, sem migração; smoke com dois usuários reais (solicitante e aprovador) e um terceiro somente leitura.
- **O que só o navegador prova:** comportamento real de `disabled` (mouse/Tab), tooltip em botão desabilitado, foco visível, header CSP da borda e o chunk novo servido.

## Evidência de gate (local, árvore rastreada limpa em `16a471d`)

| Comando | Resultado |
| --- | --- |
| `node --test tests/*.test.mjs` | **70/70** |
| `npx vitest run` | **31 arquivos, 323 testes, 0 falhas** |
| `npm run help:check` | `HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado` |
| `npm run build` | `app 29.9/30.0`, `home-app 40.9/41.0`, `ativacao 32.2/33.0`, `ajuda 4.0/6.0`, **`financeiro 89.8/90.0`**, `CSS 9.0/11.0`; entry `app-DPAZSATB.js`; `CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`; **Gate de bundle: OK** |

Confirmado: o financeiro **não passou do teto** (folga 0,2 KB) e o hash de CSP do build é o mesmo declarado em `deploy/staging/Caddyfile` (linhas 247/262) — a publicação não exige mudança de borda por CSP. Sem migração: `git diff 5378574..16a471d` toca só 2 arquivos de teste Go e 3 do web app; última migração continua `0075`.

## Verificação item a item

| # | Item | Veredito |
| --- | --- | --- |
| 1 | Lista e detalhe: `disabled` real em autoaprovação, falta de permissão e empresa fora do escopo; motivo visível; habilitado quando permitido; clique não decide; Tab não para | **PASSA** |
| 2 | Falta de permissão: botões desabilitados + mesma mensagem (antes só a mensagem) | **PASSA com ressalva** (ruído por linha; doc de design desatualizado) |
| 3 | `requested_by_name`/`decided_by_name` com fallback para id abreviado; nenhuma lógica olha nome | **PASSA** |
| 4 | Foco ao fechar com botão de origem desabilitado | **PASSA no código (sonda); falha de cobertura** |
| 5 | Mutações e gate | **PASSA com a lacuna do item 4** |

### 1. `disabled` de verdade (lista e detalhe)

- `Button` repassa `disabled` nativo ao `<button>` (`button.jsx`), e o DOM renderizado mostra `disabled=""` nos dois botões — não é só `aria-disabled`.
- Razão resolvida em `DecisionButtons` (linha 53-56): permissão do `kind` → autoaprovação (`requested_by === user.id`) → empresa (`company_id !== user.companyId`). As três causas aparecem nas duas visões, com texto visível ao lado dos botões.
- Há **três** camadas contra decisão indevida: `disabled` nativo, `if (!disabled)` no `onClick` e a revalidação em `submit()` (permissão, empresa, id do solicitante, escopo e `status`). A mutação que retira o guard do `onClick` **cai** na suíte (2 falhas): o clique não abre a confirmação nem chama `decideApproval`.
- Tab: o teste percorre 10 tabs e nunca foca os botões desabilitados — coerente com `disabled` nativo (não focável).

### 2. Mudança aprovada (permissão ausente: antes só texto, agora botões desabilitados)

- **Não cria ação possível.** Não há caminho para a confirmação nem para o POST (três camadas acima); `decideApproval` não é chamado.
- **O motivo é o correto e tem precedência certa:** quem não tem permissão vê "Você não pode decidir este pedido." (não a mensagem de autoaprovação nem a de empresa), inclusive quando é o solicitante.
- **Ressalvas (não bloqueiam, P3):**
  - Para usuário somente leitura, a mesma frase e dois botões desabilitados se repetem em **toda** linha da fila. O documento de design justificava justamente o contrário (ocultar) por causa desse ruído. É decisão de produto já aprovada pelo Líder; fica registrado que o doc precisa refletir a nova decisão.
  - `title` em botão desabilitado não abre tooltip (`disabled:pointer-events-none` no `Button`). O motivo continua visível em texto; sem perda funcional, mas o texto não está ligado ao botão por `aria-describedby`. Leitor de tela lê a frase na célula.

### 3. Nomes na lista e no detalhe

- Lista (coluna de solicitação): `requested_by_name || abbreviated(requested_by)`. Detalhe: idem para solicitante e, após decisão, para decisor (`decided_by_name || abbreviated(decided_by)`).
- Fallback para id abreviado (8 caracteres) quando o campo vem ausente (`—` quando não há id), como acordado; contrato prevê omissão do campo quando o nome não resolve.
- **Nenhuma lógica olha nome:** na tela, só permissão (`effectivePermissions`), `requested_by === user.id` e `company_id`; no servidor, `DecideApproval` compara UUIDs (`approval_repository.go`, linha 440) e o enriquecimento de nomes é só de exibição (`enrichApprovalNames`, `approval_http.go` 228-240). O teste do commit fixa isso: linha com `requested_by_name` preenchido e `requested_by` de outra pessoa continua habilitada.

### 4. Foco ao fechar a confirmação

O guard `trigger.current?.isConnected && !trigger.current.disabled` evita devolver foco a um botão desabilitado — situação real quando a decisão é concluída e o refetch da lista deixa `blocked = true`. Sem o guard, o foco cai no `body` e o usuário de teclado perde a posição.

Provei o caminho com sonda temporária (jsdom, não commitada) em duas variantes — lista e detalhe — e o caso de cancelamento:

- Decisão concluída com refetch em voo (botão de origem desabilitado): foco vai para o `h2` da seção, e `document.activeElement` não é o `body`. **PASSA**.
- Cancelar com botão habilitado: foco volta ao botão de origem. **PASSA**.

**Lacuna:** o commit **não** tem teste para esse guard. Removendo `!trigger.current.disabled`, os 12 testes de `approval-queue` seguem verdes; só a sonda falha. É a única mutação que sobrevive.

### 5. Mutações

| # | Mutação | Resultado |
| --- | --- | --- |
| M1 (Frontend) | `disabled={disabled}` → `aria-disabled={disabled}` | **CAI** — 6 falhas (5 em `approval-queue`, 1 em `finance-i18n-es419`) |
| M2a (Frontend) | Lista: nome → id abreviado | **CAI** — 1 falha (teste de nomes, linha "Nome do solicitante") |
| M2b (Frontend) | Detalhe: `decided_by_name` → id abreviado | **CAI** — 1 falha (mesmo teste, decisor) |
| M3 (minha) | Remover guard `!trigger.current.disabled` do `onCloseAutoFocus` | **SOBREVIVE** — 12/12 do commit verdes; sonda A falha |
| M4 (minha) | Remover guard `if (!disabled)` do `onClick` | **CAI** — 2 falhas |

## Demandas antes da publicação

| Prio | Demanda | Critério de aceite |
| --- | --- | --- |
| P2 | Teste permanente do guard de foco (item 4) em `approval-queue.test.jsx` | Teste novo: decisão concluída com refetch em voo → foco no `h2` da seção e nunca no `body`; cancelar → foco no botão de origem. Mutação M3 fica vermelha. Modelo no Anexo A. |
| P2 | Atualizar `docs/design/fin-approval-queue-screen.md` §2 (linha 73-75), §4 (regras de habilitação, 161-164) e AC1 (256-257) | Documento descreve botões desabilitados com motivo visível também na falta de permissão, e a justificativa "ocultos, não desabilitados" é substituída pela decisão aprovada. Sem mudança de help (não existe página de aprovações; `HELP_OK` continua 33). |
| P3 | Ruído da fila para usuário somente leitura | Registrar no doc o efeito aceito (frase + 2 botões desabilitados por linha) ou decidir reduzir (motivo uma vez por estado). Decisão do Líder; não bloqueia. |
| P3 | Padrão divergente entre telas do mesmo módulo | Aprovações usa `disabled` nativo; título usa `aria-disabled` focável com motivo. Registrar qual é o padrão do módulo ou por que a exceção. |
| P3 | Margem de bundle | `financeiro` em 89,8/90,0 (0,2 KB) e `app` em 29,9/30,0 (0,1 KB). Próxima mudança no módulo financeiro precisa caber ou vir com decisão de teto. |

## (b) Condições de publicação

1. **Corte conjunto API + web** no mesmo apply: backend `cf363ee` (nomes) + web `16a471d`. A tela degrada sem o backend (cai no id abreviado), mas a fatia só entrega valor com os dois.
2. **Sem migração:** schema `0075` inalterado; nenhum arquivo em `migrations/` no diff.
3. **Sem mudança de Caddy/CSP:** hash `sha256-441z…` já é o da borda; o build confere. Publicar só o diretório web (novo `app-*.js` com hash de conteúdo) e a API.
4. **Smoke com dois usuários reais** (mais um somente leitura):
   - A (solicitante, com permissão de aprovar) cria o pedido; a fila e o detalhe de B mostram **o nome de A**.
   - A vê o próprio pedido com botões desabilitados e "Você solicitou este pedido e não pode decidi-lo.".
   - B aprova; o detalhe passa a mostrar "Decidido por <nome de B>" e a data; a fila de A mostra Aprovado sem botões.
   - C (somente leitura) vê botões desabilitados com "Você não pode decidir este pedido."; clique e Tab não fazem nada.
   - Usuário restrito à empresa 2, pedido da empresa 1 (com "Ver de todas as empresas"): motivo "Você só pode decidir pedidos da empresa ativa.".
   - Nenhum 5xx, nenhum erro de console e o CSS carrega sob a CSP estrita.
5. **Rollback:** reverter só o diretório web para `app-EMPVCM52` (release atual) — a API nova com tela antiga continua correta (a tela antiga mostra id abreviado e usa `aria-disabled`).

## (c) O que só o navegador prova

- `disabled` nativo barrando clique de mouse real e Tab real (jsdom aproxima; o teste do commit já é forte).
- Tooltip de botão desabilitado **não** aparece (pointer-events) — confirmar que o motivo em texto basta na leitura real.
- Foco visível (outline) no `h2` após fechar o diálogo no navegador.
- Header CSP real da borda servindo o chunk financeiro novo e o comportamento com cache/bundle antigo de outra sessão.
- Leitor de tela: como o motivo visível e o botão desabilitado são anunciados na célula.

## NEEDS EVIDENCE

- **Smoke com dois usuários reais** só é possível após o corte em hml (condição 4). Nada aqui substitui essa prova; o parecer cobre jsdom, código e gate local.

## Anexo A — sonda que cobre o guard de foco (adotar como teste permanente)

```jsx
it("decisão concluída com refetch em voo devolve foco ao título", async () => {
  const api = {
    listApprovals: vi.fn().mockResolvedValueOnce([pending])            // 1ª carga resolve
      .mockImplementation(() => new Promise(() => {})),                 // refetch fica em voo
    decideApproval: vi.fn().mockResolvedValue({}),
  };
  mount(api);                                                          // lista; repetir com detailId="a1"
  fireEvent.click(await screen.findByRole("button", { name: "Aprovar", exact: true }));
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar aprovação" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  const heading = screen.getByRole("heading", { name: "Aprovações financeiras", level: 2 });
  await waitFor(() => expect(heading).toHaveFocus());
  expect(document.activeElement).not.toBe(document.body);
});

it("cancelar devolve foco ao botão de origem habilitado", async () => {
  const api = { listApprovals: vi.fn().mockResolvedValue([pending]), decideApproval: vi.fn() };
  mount(api);
  const trigger = await screen.findByRole("button", { name: "Aprovar", exact: true });
  fireEvent.click(trigger);
  await screen.findByRole("button", { name: "Confirmar aprovação" });
  fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() => expect(trigger).toHaveFocus());
});
```

Resultado da sonda em `16a471d`: 5/5 verdes (lista, detalhe, cancelamento, guard do clique e controle de sucesso). Com M3 aplicada: sonda falha, suíte do commit verde.
