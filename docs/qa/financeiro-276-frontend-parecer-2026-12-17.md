# Parecer do Frontend #276 — reteste, 17/12/2026

**APROVADO COM RESSALVAS para publicar em HML.** Revisão do working tree sobre `f23bf5d`, sem commit. Os três P2 do parecer anterior foram corrigidos e provados por teste. Sem P1. Resta uma lacuna declarada, classificada como follow-up P2, que não bloqueia a publicação porque o Go continua sendo o guardião da gravação. A sonda deste reteste mostrou que a lacuna é **mais ampla** do que a descrita na entrega (ver item L1).

## Os três P2 anteriores

| P2 | Situação | Evidência |
| --- | --- | --- |
| Alvo da gravação mudava após abrir o formulário | **Corrigido.** O alvo (`kind`, nível, empresa, ponto, rótulo) é fixado em `edit()` e revalidado em `commit()` por `targetStillAvailable`, com consulta nova sem cache. Se o nível sumiu ou não foi confirmado, nada é enviado e aparece mensagem local. A origem nunca é trocada em silêncio. | `CashTolerancePanel.jsx:119-144, 173-182`. Teste "não envia para a organização quando o nível da empresa fica indisponível após abrir o formulário" passou. |
| Regra da organização sem confirmação | **Corrigido.** `validate()` abre um bloco de confirmação para `level === "tenant"` com alcance, valor e vigência, e as opções "Voltar sem enviar" e "Confirmar e salvar". Sonda: abrir, cancelar com Esc, foco volta ao botão de origem, 0 `POST`. | `CashTolerancePanel.jsx:169-171, 261-271`. Teste de confirmação e cancelamento passou. |
| Acesso pela empresa ativa, não pela empresa-alvo | **Parcial, por limite do cliente (L1).** O painel agora aparece para leitor (`finance:read`) e para quem tem a ação. Leitor sem concessão na organização não vê botões de escrita (sonda: `novaRegra=false`). A empresa ativa A com concessão só em B grava em B (teste dedicado passou). | `CaixaPanel.jsx:121`, `CashTolerancePanel.jsx:36-42, 245-247`. |

Os P3 foram atendidos: vigência aberta como "Desde 17/12/2026 · sem data final" (chave `range.open`), catálogo pt-BR separado em `finance-cash-tolerance.pt-BR.json`, e `finance.es-419.json` ampliado (a suíte de catálogo passou).

## Lacuna declarada — classificação

**L1 — o cliente não tem fonte de concessão por empresa-alvo. Prioridade sugerida: follow-up P2; não bloqueia HML.**

- **Fato comprovado.** `effectivePermissions` descreve só a empresa ativa. Para outra empresa, `canWriteCompany` usa `finance:read || activeGrant` (`CashTolerancePanel.jsx:40-42`). Isso é uma presunção, não uma concessão.
- **Sonda deste reteste (jsdom, HTTP simulado).** Um usuário apenas com `finance:read` e `context:read`, sem a concessão `finance:configure_cash_tolerance` em nenhuma empresa, vê **"Nova regra"** ao selecionar outra empresa. Na organização o mesmo usuário não vê. Portanto o botão aparece para qualquer leitor financeiro, não só para quem tem a ação "só por empresa". O inverso também vale: quem tem a concessão apenas por empresa não vê botão na organização, pois ali vale só a concessão ativa. Não há caso de concessão só por empresa modelável no cliente.
- **Impacto.** Botão que leva a `403`. A mensagem local "Você não tem permissão para esta configuração." aparece sem corpo bruto. Não há risco de gravação indevida: o servidor decide. É problema de usabilidade e de clareza de permissão.
- **Hipótese não provada.** Que o Go já nega pela empresa-alvo em `POST` e `PATCH` com o `company_id` enviado. É o que o desenho prevê (AC-276-06). Este reteste não rodou o backend, então fica como item para a homologação.
- **Concordo com a proposta do Líder.** Criar demanda para o Go expor um indicador de capacidade de escrita por alvo em `GET /v1/finance/cash-tolerances`, por exemplo `can_write` no nível consultado, calculado com a concessão efetiva na empresa-alvo e na organização. O cliente passa a mostrar os botões só quando for verdadeiro e remove a presunção `finance:read`.
  - **Aceite do follow-up.** (a) Leitor sem concessão não vê "Nova regra" nem "Editar vigência" em nenhum nível. (b) A ativa com concessão só em B: botões aparecem em B e não aparecem na organização nem em A. (c) Concessão só por empresa: não há botão na organização. (d) Resposta sem o campo é tratada como somente leitura, nunca como escrita. (e) Teste de contrato Go cobre os três casos. Dependência: Go antes do Frontend.
- **Mitigação opcional enquanto isso.** Para outra empresa, exigir ao menos a concessão ativa reduziria o botão enganoso para leitor puro, mas esconderia o caso legítimo "A ativa, concessão só em B". Não recomendo trocar uma imprecisão por outra; sugiro manter e registrar a limitação no guia.

## P3 novos (não bloqueiam)

- O rótulo do botão que abre o painel em `CaixaPanel.jsx` ("Tolerância") está fixo em JSX, embora a chave `finance.tolerance.open` exista no catálogo. Usar a chave.
- As mensagens novas de `CASH_CLOSE_AUTHOR_INDETERMINATE` e `SELF_APPROVAL_NOT_ALLOWED` em `cash.js` estão fixas em português fora do catálogo. O desenho adia a tradução; manter registrado.

## Comportamento conferido

- **UUID e dados pessoais.** Os detalhes de aprovação de caixa e lote não exibem mais a referência nem o autor bruto: o fallback da empresa é "—" em vez do UUID abreviado e a linha de solicitante/referência foi substituída pela tolerância aplicada. O painel de tolerância mostra rótulo da empresa por nome e CNPJ mascarado (decisão de 16/12/2026) e nome do ponto. Ids ficam só em chaves, valores internos e requisições.
- **Teclado.** Sonda em jsdom: Esc fecha o formulário sem enviar, o foco volta ao botão que o abriu, o foco inicial vai ao primeiro campo e o formulário trava os controles de consulta enquanto aberto.
- **Ajuda.** `HELP_OK` com 42 páginas, incluindo a nova `erp-financeiro-caixa-tolerancia`.

## Saídas locais

```text
> npm test   (web/staging/app)
check-ui-imports: nenhum import proibido.
# tests 70   # pass 70   # fail 0
Test Files  41 passed (41)
Tests  527 passed (527)
> node --test web/staging/client-api.test.mjs web/staging/client-api-tenant-scope.test.mjs
# tests 78   # pass 78   # fail 0
> npm run build
financeiro       88.9     90.0      1.1
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
Gate de bundle: OK
> npm run help:check
HELP_OK: 42 páginas, índice 5433 bytes gzip, desktop validado pelo manifesto.
> sonda temporária qa-276-reteste (5 testes, removida)
QA_LEITOR_OUTRA_EMPRESA novaRegra= true
QA_LEITOR_ORG novaRegra= false
QA_GRANT_ATIVA_ORG novaRegra= true
QA_FOCO_VOLTA= true
QA_POSTS= 0
```

## Não provado

- **320/375 px e teclado completo em navegador real.** O reteste foi estático e em jsdom: classes `min-w-0`, `grid`, `flex-wrap` e `sm:grid-cols-3` presentes, sem captura nova. A prévia sintética anterior vinha da entrega. Fica para a homologação autenticada.
- **CSP no navegador.** O build desta rodada não imprimiu a linha `CSP_OK (estático)` que apareceu na revisão anterior (só `CSP Select`). Não reproduzi a comparação de hash dos cabeçalhos do Caddyfile; o item segue sem prova nesta rodada.
- **Concessão efetiva pelo servidor** (403 por empresa-alvo) e a mensagem do fechamento inicial do lote: sem superfície web nesta entrega e sem backend rodando aqui.
- A CI do GitHub não foi usada como gate.

Os arquivos temporários da sonda foram removidos. Nenhuma alteração na implementação, commit, push ou deploy.

---

# Revisão das correções pós-HML do c51e946 (18/12/2026)

Escopo: working tree sem commit, 12 arquivos em `web/staging/app` (`git diff --stat`: 128 inserções, 31 remoções). Parecer do Testador de origem: `docs/qa/hml-276-tolerancia-c51e946-2026-12-18.md`.

## Veredito

**Aprovado para nova publicação em HML (commit das correções), sem P1 e sem P2.** Os testes locais passaram. Três P3 e as pendências de navegador real ficam para o reteste do Testador.

## Conferência das correções

| Item | Evidência | Estado |
| --- | --- | --- |
| "Ir para Aprovações" fecha o modal Fechar caixa | `CashDialogs.jsx`: `onClick={() => onOpenChange(false)}` no link. Teste novo: segue o link, `dialog` some, `closeCashSession` chamado 1 vez, foco no botão de origem. | Corrigido |
| Foco após Esc no modal | Teste novo "devolve o foco ao botão de origem ao fechar o modal com Esc". | Corrigido |
| Foco após "Voltar sem enviar" | `CashTolerancePanel.jsx`: `saveRef` e efeito sobre `review` devolvem o foco a Salvar. Asserção nova no teste da revisão. | Corrigido |
| Textos fixos movidos ao catálogo | `ToleranceSnapshot.jsx` sem literais (`levels` virou `Set`; `useToleranceText`). `CaixaPanel` usa `finance.tolerance.open`. `cash.js` usa `finance.cash.author_indeterminate` e `finance.cash.self_approval`. Chaves existem em pt-BR e es-419. | Corrigido |
| Motivo quebra linha na fila de Aprovações | `ApprovalQueue.jsx`: `min-w-0 max-w-full whitespace-normal break-words`. | Corrigido por classes; sem captura |

## Saídas dos testes locais (rodadas por mim, 18/12/2026 00:17)

```text
> npm test   (web/staging/app)
check-ui-imports: nenhum import proibido.
# tests 70   # pass 70   # fail 0
Test Files  41 passed (41)
Tests  530 passed (530)
> node --test web/staging/client-api.test.mjs web/staging/client-api-tenant-scope.test.mjs
# tests 78   # pass 78   # fail 0
> npm run build
financeiro       89.2     90.0      0.8
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
Gate de bundle: OK
> npm run help:check
HELP_OK: 42 páginas, índice 5433 bytes gzip, desktop validado pelo manifesto.
> git diff --check
sem erros de espaço em branco (apenas avisos LF/CRLF do Git)
```

## Ajuda

`git diff --name-only` lista só `web/staging/app/src` (locales e módulos) e `web/staging/app/tests`. Nenhum arquivo de ajuda, guia ou manifesto foi alterado, e `HELP_OK` confirma. A mudança é de rótulos de interface; os textos de tolerância no catálogo mantêm o mesmo conteúdo em pt-BR. Não há texto de ajuda alterado sem guia/manifesto.

## P3 (não bloqueiam)

1. **Folga do bundle do Financeiro caiu para 0,8 KB** (89,2/90,0). Próxima fatia do Financeiro provavelmente estoura o teto; planejar divisão ou ajuste do teto antes.
2. **Teste de paridade es-419 verifica só a existência das chaves.** Não renderiza `ToleranceSnapshot`/fila em es-419. Sugestão: um teste de render com `Language.Provider` es-419 como em `finance-i18n-es419.test.jsx`. A revisão do texto es-419 segue com o Testador, como o Líder registrou.
3. **Quebra de linha do motivo só tem prova por classe CSS.** Sem teste nem captura em 320/375 px.

## Não provado

- **320/375 px, teclado completo e foco em navegador real.** Os testes de foco são jsdom. No uso real, o link muda o hash e a tela de Aprovações monta; o foco no botão de origem do teste não é garantia nesse caminho. Reteste do Testador em HML.
- **CSP no navegador.** O build imprimiu só `CSP Select`; a comparação de hash do Caddyfile não foi refeita.
- **Backend:** 403 por empresa-alvo e `CASH_CLOSE_AUTHOR_INDETERMINATE` reais; sem backend rodando aqui.
- A CI do GitHub não foi usada como gate.

## Follow-ups já registrados (concordo, não bloqueiam)

Leitor da Filial vê "Abrir caixa" (decisão por empresa é do servidor); 404 do GET com `company_id` (Go); indicador de capacidade de escrita por empresa (L1, `can_write`); revisão es-419; 320/375 px e teclado (Testador).

Nenhuma alteração na implementação, commit, push ou deploy. Só este arquivo foi atualizado.
