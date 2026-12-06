# Parecer QA — PR #192 (fix/fin-caixa-web-1)

**Veredito: COM RESSALVAS — não mergear até corrigir o gate de ajuda contextual que está falhando no CI.**

## O que foi revisado

PR #192, branch `fix/fin-caixa-web-1`, head `be16f07` (fast-forward do `main`
em `8e24639`). Corrige o 400 em hml: o modal "Abrir caixa" do client web não
enviava `point_id`, exigido pelo contrato v2
(`docs/contracts/finance-cash-sessions-v2.md`, ADR 0058 §6/§8).

Arquivos no diff: `web/staging/client-api.js`, `client-api.test.mjs`,
`web/staging/app/src/modules/financeiro/{CashDialogs.jsx,CaixaPanel.jsx,
cash.js,cash-session-reads.js}`, `web/staging/app/tests/{cash-rules,
cash-sessions}.test.jsx`, `docs/userguide/erp-financeiro-caixa-abrir.md`.

## Evidência (comandos rodados por mim, nesta revisão)

```
cd web/staging && node --test client-api.test.mjs
# tests 53, pass 53, fail 0

cd web/staging/app && npm test -- --run
# node --test tests/*.test.mjs: tests 49, pass 49
# vitest run: Test Files 15 passed, Tests 153 passed

cd web/staging/app && npm run build
# Gate de bundle: OK (financeiro 77.1KB/90.0KB; CSS 8.8/11.0KB)
# CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=
```

Números batem com o relato do Engenheiro Frontend (53 testes HTTP + 202 do
app — a soma 49+153 do runner local é a mesma massa de teste, só contada por
ferramentas diferentes — e build com checagem de CSP).

### CI real do PR (`gh pr view 192`)

```
Go (testes com PostgreSQL): SUCCESS
Client web (testes e build): FAILURE
```

A falha é no step "Validar catálogo de ajuda":
`HELP_INDEX_STALE: docs/userguide/index-version.txt`. Reproduzi localmente
(`HELP_BASE_SHA=8e246394... node scripts/help/build.mjs --check` com o índice
atual passa, mas comparado à base do PR falha) e confirmei a causa: o PR edita
`docs/userguide/erp-financeiro-caixa-abrir.md` e sobe o `version` do
front-matter da página (1→2), mas **não incrementa**
`docs/userguide/index-version.txt` (ADR 0057, gate `checkIncrement` em
`scripts/help/build.mjs:270`). O relato do Engenheiro Frontend de "CI estava
na fila" está superado: o job já rodou e falhou. **Isto não foi provado** como
verde — pelo contrário, está provado vermelho.

## Checklist do Líder Amparius

1. **POST com `point_id` e `opening_amount_cents` corretos** — provado.
   `client-api.js` exige `point_id` (`requireId`) e envia
   `{point_id, opening_amount_cents}`; testes de contrato em
   `client-api.test.mjs` (linhas do diff) cobrem o corpo exato, inclusive 409
   `CASH_SESSION_ALREADY_OPEN` e falta de sessão bearer.
2. **Zero aceito, negativo rejeitado com mensagem clara** — provado.
   `wireCents` sem `positive: true` para abertura aceita `0`; `cents < 0` lança
   `invalidAmountError`. Teste de UI cobre abertura com valor `"0"` (zero)
   enviando `openingAmountCents: 0n`. Não achei teste de UI explícito para
   valor negativo digitado no campo de abertura — a validação de formato do
   campo (`parseAmountToCents`) não foi inspecionada neste parecer; **não
   provado** que o input de UI bloqueia um negativo antes do envio, só que a
   camada HTTP rejeitaria.
3. **Ponto sem empresa e sessão já aberta tratados** — provado.
   `CASH_SESSION_ALREADY_OPEN` e `CASH_POINT_COMPANY_REQUIRED` têm mensagem
   pt-BR em `cash.js` e teste em `cash-rules.test.jsx`. O select desabilita
   pontos já ocupados pelo próprio usuário e filtra o ponto `legacy`
   (`company_id` nulo) da lista, coberto pelo teste
   `"bloqueia ponto já aberto e duplo envio para outro ponto"`.
   Ressalva: `CASH_POINT_COMPANY_REQUIRED` existe no backend
   (`internal/modules/finance/production_http.go:407`) e no userguide, mas
   **não está na tabela de erros do contrato v2**
   (`docs/contracts/finance-cash-sessions-v2.md`, seção "Idempotência e
   erros") — lacuna de documentação do contrato, não deste PR, mas o PR se
   apoia nela sem atualizar o contrato.
4. **Sem regressão no caixa** — provado pelos 53+49+153 testes verdes citados
   acima, que incluem os fluxos de fechamento, movimento e conciliação já
   existentes. Não roda testcontainers/Go neste parecer (não houve mudança em
   `internal/modules/finance`); o job "Go (testes com PostgreSQL)" do CI real
   passou.
5. **Estados vazio/erro/carregando do modal** — provado por código e teste:
   `availability.isFetching` → "Consultando pontos de caixa…"; `isError` →
   mensagem de alerta pedindo reabrir o formulário; sucesso sem pontos ativos →
   "Nenhum ponto de caixa ativo nesta empresa." Não há teste automatizado para
   o estado de erro da consulta (`availability.isError`) nem para "nenhum
   ponto ativo"; **não provado** além da leitura do código — só inspeção
   visual do JSX, não executei esses dois estados manualmente nem achei teste
   que force o `queryFn` a rejeitar.
6. **CI verde** — **reprovado**. Ver seção acima: `HELP_INDEX_STALE` no job
   "Client web (testes e build)".

## Outras observações (não bloqueantes, mas a registrar)

- `cash.js`: as mensagens de `CASH_SESSION_ALREADY_OPEN` e
  `CASH_POINT_COMPANY_REQUIRED` foram escritas como string literal em
  português, em vez de usar `t("finance.cash....")` como o resto do arquivo.
  A chave `finance.cash.already_open` em `finance.pt-BR.json` fica órfã.
  Inconsistente com a convenção de i18n do módulo; sugiro mover para o
  catálogo de mensagens antes do merge, mas não é um bug funcional.
- O texto novo do userguide ("Houve relato de recusa de zero em homologação.
  Se ocorrer, informe o erro ao suporte.") é uma frase de contorno sobre um
  problema não resolvido, em vez de documentar o comportamento esperado;
  revisar com Documentação/Userguide antes de publicar.

## Não foi provado (resumo)

- CI verde do PR real (está falhando por `HELP_INDEX_STALE`).
- Bloqueio de valor negativo no campo de UI (só na camada HTTP).
- Estados de erro/vazio do select testados automaticamente (só leitura de
  código).
- Atualização do contrato v2 para incluir `CASH_POINT_COMPANY_REQUIRED` na
  tabela de erros.

## Ação recomendada

Devolver ao Engenheiro Frontend: incrementar
`docs/userguide/index-version.txt` (e revisar a frase de contorno do
userguide) para destravar o CI; depois disso, novo check do pipeline antes de
mergear. Nenhum merge, deploy ou alteração de código foi feito nesta revisão.
