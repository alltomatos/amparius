# Parecer — Caixa: fechar com o número confirmado (9e1ff0e)

- **Data:** 2026-12-12
- **Commit revisado:** `9e1ff0e` (`fix(financeiro): revalida fechamento de caixa e atualiza aprovação`), local, sem push
- **Base:** `d643949` (`origin/main`); main local = origin antes do commit
- **Escopo:** n9Hd1h2s (detalhe refaz sessão+pedido após 409), VbO694o8 (revalida a diferença antes de exibir/enviar e recibo de divergência), 1z8lMPab (texto do modal do aprovador para `cash_close`)
- **Arquivos:** 11 (2 guias + índice 33, 3 catálogos i18n, 3 componentes, 2 testes web)

## Veredito

**Merge (push de `9e1ff0e`) e publicação web LIBERADOS.** Sem API, sem migração, sem mudança de CSP, de carregamento por aba ou de orçamento além do esperado.

**A pré-condição no servidor NÃO é bloqueante.** O servidor sempre recalcula o esperado dentro da transação e persiste `contado − esperado fresco` (`internal/modules/finance/cash_session.go:400-404` e `:544-558`): nenhum valor persistido vem da aritmética do navegador. A janela residual é só entre a última leitura e o POST, e agora ela é **divulgada** ao operador com os dois valores. Vira cartão de backend (ver Cartões).

## Evidência local (gate de testes local, sem CI)

```
npx vitest run tests/cash-sessions.test.jsx tests/approval-queue.test.jsx
  Test Files 2 passed (2) · Tests 47 passed (47)

npm test
  node --test tests/*.test.mjs → 1..70, # pass 70, # fail 0
  vitest run → Test Files 33 passed (33) · Tests 343 passed (343)

npm run help:check
  HELP_OK: 34 páginas, índice 4369 bytes gzip, desktop validado pelo manifesto.

npm run build
  app 19.5 / home-app 40.9 (teto 41.0) / ativacao 32.2 / ajuda 4.2 / financeiro 84.8 (teto 90.0)
  CSS 9.0 / 11.0 · entry app-22RSFJ7Z.js
  CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=  (idêntico ao ADR 0052)
  Gate de bundle: OK
```

Árvore rastreada intacta antes e depois dos testes (`git status` só com os 12 untracked antigos de docs/qa).

## Item a item

**1) O confirmado é o enviado — procede.** `send()` refaz `getCashSession` antes de qualquer POST (`CashDialogs.jsx:419-420`) e compara com a diferença que o operador viu (`:421-430`). O confirm nunca chama o POST direto: o botão do passo `confirm` chama `send(review.cents, review.effectiveApprovalId, review.difference)` (`:673`). Reenvio usa a chave nova depois do 409 (`:475`) e a chave do 409 fica com o pedido (ADR 0058 §6.1). Duplo envio: flag `sending` (`:413`) + botões desabilitados + `finally` (`:492-495`); `Dialog onOpenChange` bloqueado durante o envio (`:514`). Verificado materialmente (abaixo).

**2) `submit()` — procede.** `if (step !== "form") return;` (`:500`); o botão do `confirm` é `type="button"` e chama `send` direto; o botão `type="submit"` só existe no `form` (`:677`). `review` nunca é `null` quando `step === "confirm"`: `setReview` e `setStep("confirm")` acontecem no mesmo handler (`:426-427`), e `review` só volta a `null` na reabertura, que também volta para `form` (`:385-387`). O caminho de concluir aprovado funciona (teste "pedido aprovado: 'Concluir fechamento' envia approval_id…", `cash-sessions.test.jsx:600-635`).

**3) 409 — procede.** `APPROVAL_NOT_GRANTED` mantém o tratamento anterior (`:481-490`, teste `:539-584`); tolerância mantém `cashCloseApproval` + estado `approval` (`:454-479`). `onApprovalCreated` é chamado só no ramo do pedido criado/reusado, depois de `setStep("approval")`; com o detalhe desmontado ele não é alcançável (o diálogo é filho do detalhe) e um erro no refetch cai no `catch` comum, sem crash. Pedido rejeitado reusado mostra "Pedido rejeitado" e libera nova contagem (teste `:637-656`).

**4) Recibo — procede.** Só no 200 quando `recorded !== freshDifference` (`:442-448`); texto afirma que o caixa foi fechado e mostra confirmada/registrada (`finance.pt-BR.json:180-182`), sem sugerir desfazer; o estado novo tem apenas "Fechar" (`:634-637`), sem "Confirmar". `onClosed` já atualizou o detalhe antes, e `handleChanged` mantém a sessão selecionada (`CaixaPanel.jsx:68-71`), então o diálogo sobrevive ao refresh e o recibo é visto.

**5) Testes novos — 3 itens cobertos com asserção real; mutações materiais confirmam.** Rodei cada mutação no arquivo, o teste falhou, e restaurei com `git checkout` (árvore limpa depois):

| Mutação | Resultado |
|---|---|
| remover `onApprovalCreated={() => detail.refetch()}` | falha no teste do 409/a-2 |
| usar `session` em vez de `getCashSession` no `send` | falha (mostra −35,00, não −40,00) |
| desligar a comparação (`if (false && …)`) | falha (envia sem "confirme novamente") |
| desligar o ramo do recibo (`if (false)`) | falha só no caso `changedDuringWrite` |
| voltar o texto de baixa no `ApprovalQueue` | falha no teste do texto do aprovador |

Teste temporário (criado, rodado, **removido**) provou o guarda de envio que nenhum teste do repo cobre: `fireEvent.submit(form)` duas vezes + clique → **1 POST**; sem `if (sending.current) return` → **2 POSTs**; falha 500 → `sending` resetado e o reenvio funciona; Esc durante o envio não fecha o diálogo e o envio conclui.

**6) Textos e guias.** v4/v6 e índice 33 conferem com o comportamento (`expected_changed` só no segundo passo; a orientação do aprovador por tipo). i18n: paridade de chaves e parâmetros passou (`i18n-catalog.test.mjs`), sem chave crua. Ressalvas de copy abaixo (A1, A2).

**7) Escopo.** Diff sem Go/API, sem migração, sem `CaixaPanel`/loaders, sem dependência nova; CSP do Select com o mesmo hash; crescimento de bundle dentro do teto (financeiro 84,8/90,0).

## Achados

- **A1 (baixa, docs).** Guia v4 não lista o estado `receipt` e o item `success` diz que "o modal fecha" — no caso de divergência ele fica aberto no recibo até "Fechar". Ajustar a lista de estados e condicionar o `success`.
- **A2 (baixa, i18n).** `finance.dialog.expected_changed` em es-419 usa "tú" ("Revisa … vuelve") num catálogo que fala "usted" ("Ingrese", "Revise"). Trocar por "Revise la nueva diferencia y vuelva a confirmar."
- **A3 (baixa, UX).** Se o esperado mudar e a diferença virar exatamente zero, o envio segue direto (regra de diferença zero) sem confirmar a mudança, e o recibo não aparece (confirmada = registrada = 0). A "diferença prevista" do formulário é a do `session` em memória, não a fresca — o operador pode ver −X no formulário e fechar com 0.
- **A4 (baixa, teste).** `canAct = isOpen && !blockReason && !detail.isError` (`CashSessionDetail.jsx:113`) é hardening coerente (evita agir com detalhe obsoleto se o refetch pós-409 falhar), mas não foi pedido no escopo nem tem teste; hoje só a leitura de código garante.
- **A5 (baixa, copy).** Quando o esperado não pode ser lido no envio, a mensagem é `finance.detail.error` ("Não foi possível carregar a sessão de caixa."), que descreve outra falha (`CashDialogs.jsx:431-433`).
- **A6 (observação, fora de escopo).** O modal do aprovador distingue só `cash_close`; `cash_batch` continua com "A baixa deverá ser repetida manualmente." Não sei se é o texto correto para lote — precisa de produto.

## Cartões propostos

1. **Backend: condição de corrida do fechamento (médio-baixo, backend).** O cliente envia `expected_amount_cents` que viu; se o esperado mudou, o servidor responde 409 `CASH_EXPECTED_CHANGED` com o esperado fresco e mantém a sessão aberta. Fecha a janela leitura→POST no caminho sem aprovação — que hoje é o único sem proteção no servidor (o caminho aprovado já valida o snapshot, `cash_session.go:494-498`). Critério de aceite: teste HTTP com baixa concorrente devolvendo 409 e nenhum fechamento; UI reusa o passo `confirm` com a diferença nova.
2. **Guia v4: estado `receipt` e `success` condicional** (baixo, docs) — A1.
3. **es-419 em usted no `expected_changed`** (baixo, copy) — A2.
4. **Confirmar quando a diferença prevista zera no envio** (baixo, frontend) — A3: se a diferença exibida era ≠ 0 e a fresca é 0, abrir o passo `confirm` mesmo assim.
5. **Teste do bloqueio com `detail.isError`** (baixo, frontend) — A4.

## O que só o hml prova

- Que o detalhe **refaz sessão + pedido depois do 409 de tolerância sem reload** e passa a mostrar "Aguardando aprovação" com o pedido novo (`a-2`) e "Registrar movimento" desabilitado — foi exatamente o que falhou no reteste anterior; o teste unitário prova a chamada, não a tela.
- O recibo numa corrida real (difícil de provocar de propósito; hoje só unitário).
- O texto novo no modal do aprovador, em pt-BR, na tela de Aprovações.
- Que o GET extra antes do POST não atrapalha o fechamento normal (diferença zero, 1 clique) nem o fluxo aprovado.
- O "?" com os guias v4/v6 e índice 33 servido.

## Não provado / NEEDS

- **NEEDS EVIDENCE:** o texto correto do modal do aprovador para `cash_batch` (A6) — confirmar com produto antes de replicar a distinção.
- **NEEDS INPUT:** confirmar se os cartões 2–5 entram na Fila agora ou junto do cartão de backend.

Parecer sem commit; nenhum arquivo do repositório foi alterado por esta revisão.

## Adendo 2026-12-12 18:20 — follow-up `0f5d624` e escopo de publicação da API

- **Commit revisado:** `0f5d624` (`fix(financeiro): documenta recibo e testa bloqueio do caixa`), sobre `9e1ff0e`, em `main` local, sem push.
- **Arquivos:** 5, todos doc/texto/teste — guia `erp-financeiro-caixa-fechar` v5, `index-version.txt` 34, `finance.es-419.json`, `finance.pt-BR.json`, `cash-sessions.test.jsx`. Sem Go, sem API, sem migração.

### Veredito

**Push de `0f5d624` LIBERADO. Publicação API + web LIBERADA**, com **imagem nova da API antes (ou junto) do web** e **sem migração**. A correção de escopo do despacho ao CI/CD está **confirmada** (abaixo).

### Gate local (novamente executado agora)

```
npm test → node --test: 1..70, pass 70 · vitest: 33 arquivos, 344 testes, todos passando
npm run help:check → HELP_OK: 34 páginas, índice 4371 bytes gzip, desktop validado pelo manifesto
npm run build → app 19.4 / home-app 40.9 (teto 41.0) / ativacao 32.2 / ajuda 4.2 / financeiro 84.8 (teto 90.0)
                CSS 9.0 / 11.0 · entry app-M75NDVUI.js
                CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (idêntico) · Gate de bundle: OK
```

Árvore rastreada limpa antes e depois (13 untracked = 12 antigos + este parecer).

### Item a item

**1) Guia v5 × comportamento do `9e1ff0e` — procede.** Os quatro pontos novos batem com o código: `receipt` só no 200 quando `recorded != freshDifference` (`CashDialogs.jsx:442-448`), com o botão único "Fechar" (`:634-637`); `success` deixa de afirmar que o modal sempre fecha (`:446-448`); a revalidação antes do POST aparece em "Fechar caixa — … após a consulta do esperado" (`CashDialogs.jsx:419-430`); e "confirme novamente quando a tela pedir confirmação" cobre o `expected_changed` do segundo passo (`:428`). `version: 5` e índice 34 passam no `help:check` (HELP_OK). Nenhuma promessa de botão ou estado inexistente.

**2) i18n — procede.** es-419 usa "usted" ("Revise la nueva diferencia y vuelva a confirmar."); varredura do catálogo inteiro não achou forma de "tú" nem possessivo "tu/tus". pt-BR: "Confira a nova diferença e confirme novamente." e "é a prevista para este fechamento" fecham a frase com o `DifferenceCell` (ex.: "A diferença de −R$ 40,00 · faltou é a prevista…"). Paridade de chaves/parâmetros coberta pelo `i18n-catalog.test.mjs` dentro do vitest (344/344).

**3) Teste novo — real, não tautológico.** Mutação material: revertendo `canAct` para `isOpen && !blockReason` (`CashSessionDetail.jsx:113`), o teste "bloqueia movimento e fechamento quando falha a atualização do detalhe em cache" falha na asserção da linha 423 ("Fechar caixa" continua habilitado); arquivo restaurado com `git checkout` e árvore conferida. O teste cobre o caso certo: refetch ativo do detalhe falhando (503) → alerta visível, os dois botões desabilitados.

**4) Escopo — procede.** Diff sem Go/API/migração, sem componente alterado, sem dependência nova; CSP e tetos intactos. Fecha A1 (guia), A2 (es-419) e A4 (teste do bloqueio) do parecer anterior.

### Correção de escopo da publicação — CONFIRMADA

O guia **não** chega ao usuário autenticado por publicação só de web:

- `Dockerfile` monta `dist/help` no estágio `help`, copia para `/app/dist/help` e fixa `HELP_CATALOG_DIR=/app/dist/help`.
- `deploy/staging/docker-compose.yml` (serviço `api`) **não** tem volume para `dist/help` nem override de `HELP_CATALOG_DIR`: o catálogo vem da imagem.
- O catálogo é lido no boot (`internal/modules/help/catalog.go:75` — "novo boot do processo, sem hot-reload nesta fatia"); `HELP_CATALOG_DIR` ausente ⇒ `/v1/help` responde `HELP_UNAVAILABLE`.
- Caddy manda `/v1/help/*` para a API.
- No client web, o HelpButton tenta **primeiro** `/v1/help/<id>` (`web/control-plane/help.mjs:12-29`); o `dist/help-<hash>` embutido no build só é usado como fallback offline/anônimo (`:34-40`). Ou seja, web novo com API velho mostra v4 online.

**Caminhos sem rebuild:** nenhum legítimo no deploy atual. `docker cp` do `dist/help` + restart do container tecnicamente funciona (o loader relê no boot), mas é imperativo, não versionado e perdido no próximo deploy. A alternativa estável seria montar `dist/help` como volume de leitura no compose — o que muda a topologia de deploy e exige decisão; não recomendo nesta fatia. Conclusão: **imagem nova da API, sem migração; depois o web.**

### Achados novos

- **B1 (baixa, docs).** O bloqueio das ações quando o detalhe está em erro agora tem teste, mas o guia não diz que, com o detalhe sem carregar, "Fechar caixa" e "Registrar movimento" ficam desabilitados até "Tentar novamente". `caixa-sessoes-e-conciliacao.md:68` só fala de mensagem + nova tentativa. Uma linha no estado de erro resolve; não bloqueia.
- **B2 (baixa, ops).** `/v1/help` responde com `Cache-Control: private, max-age=300` (`internal/modules/help/http.go:203`): depois de subir a imagem da API, o "?" pode mostrar v4 por até 5 minutos. Se o reteste for imediato, recarregar com cache limpo ou esperar a janela.

### O que só o hml prova (após a imagem nova da API)

- O "?" servindo os guias **v5 e v6 com índice 34** (`GET /v1/help/index`).
- O recibo na tela numa corrida real de fechamento (hoje só unitário).
- Que o fechamento normal (diferença zero, 1 clique) e o fluxo aprovado seguem intactos com o GET extra antes do POST.

### Não provado / NEEDS

- **Decidido pelo líder (2026-12-12 18:15):** API nova + web na **mesma janela**, sem migração; critério de aceite da publicação: `GET /v1/help/index` = **34** e as páginas `erp-financeiro-caixa-fechar` **v5** e `erp-financeiro-aprovacoes` **v6** servidas pela borda.
- **A5** (`finance.detail.error` como falha genérica no envio) e **A6** (`cash_batch` no modal do aprovador) ficam como cartões baixos, **fora desta janela**; não bloqueiam o push nem a publicação.
- **B1** e **B2** também como cartões baixos de docs/ops.

Adendo sem commit; nenhum arquivo rastreado foi alterado nesta revisão.
