# Parecer técnico — ADR 0057 (ajuda contextual)

Revisão: branch `rbac-01c-user-group-lifecycle`, arquivo não commitado
`docs/adr/0057-ajuda-contextual.md` (1137 linhas, status proposto,
04/12/2026). **Re-revisão após rework do Arquiteto**, contra os achados 1-5
abaixo. Escopo: somente leitura/análise, nenhuma alteração no ADR.

## Veredito: **APROVADO**

Os 5 achados da primeira rodada foram corrigidos de forma verificável
(achados 1, 2, 3, 5 e 6). O achado 4 (auditoria §7.3/AC-18), único pendente
após a rodada anterior, foi corrigido na re-revisão final de 04/12/2026 — ver
"Achado 4 — re-revisão final" abaixo. Nenhuma regressão encontrada no
restante do documento.

## Achado 4 — re-revisão final (04/12/2026): CORRIGIDO

O Arquiteto removeu a promessa de join direto com `AI_RUN` para
`trace_id`/`screen_id`. Texto atual de §7.3 (linhas 652-699) e AC-18 (linhas
1017-1025), confrontado de novo contra `docs/data/DER.md`:

- `AI_RUN { id, agent_id, user_id, status, tokens_in, tokens_out, cost }` —
  confirmado, sem `tenant_id`, sem `trace_id`, sem `screen_id`. O ADR agora
  **declara isso explicitamente** no corpo do texto ("`AI_RUN` (DER) só tem
  `{...}` — não tem `tenant_id`, `trace_id` nem `screen_id`"), em vez de
  prometer um join que não existe.
- `screen_id` e `trace_id` passam a ser gravados dentro do `input` JSONB de
  `AI_TOOL_CALL` (exemplo de shape no ADR), nunca via join — compatível com
  o DER, que não tem coluna para nenhum dos dois em tabela de IA alguma
  (`trace_id` só existe em `AUDIT_LOG`, confirmado sem FK para `AI_RUN`).
- `user_id` (ator): `AI_TOOL_CALL → AI_RUN` por `run_id` — `AI_RUN.user_id`
  existe de fato, join de um salto, correto.
- `tenant_id`: agora descrito como `AI_TOOL_CALL → AI_RUN → AI_AGENT` (por
  `run_id` e depois `agent_id`) — confirmado contra o DER:
  `AI_AGENT { id, tenant_id, name, role, model, tool_allowlist }` tem
  `tenant_id`; a cadeia de dois saltos é exatamente a única forma de chegar
  lá a partir de `AI_TOOL_CALL`. Correto.
- `cost_brl`/`latency_ms`: seguem apenas como chaves do `output` JSONB, sem
  coluna nova — confirmado, `AI_TOOL_CALL` não tem coluna de custo/latência
  no DER.
- AC-18 foi reescrito para espelhar exatamente a mesma cadeia de joins e a
  mesma lista de campos JSONB-only, sem contradição com §7.3.
- Checado se "nenhuma migration" (linha 1091, Mudanças decorrentes) ainda é
  verdade com a correção: sim — nenhum campo exige coluna nova, todos cabem
  em `input`/`output` JSONB existentes.

**Sem achado novo.** Não há regressão: as correções 1, 2, 3, 5 e 6 da rodada
anterior permanecem intactas no texto atual (conferido de novo: linha 62
ainda fala de "defaults assumidos pelo líder"; §4 ainda mapeia as três apps
reais; §10 ainda cita o comando/job de CI reais; §5/AC-09 ainda usa
`shell.module.forbidden`; §4.4 ainda trata `assistant.helpId` como "será
adicionado").

## Achados da rodada anterior — status

## Achados

### 1. [CORRIGIDO] Alegação de aprovação inexistente — §Decisão, agora linha 62

Linha 62 agora diz: "As decisões abaixo são **defaults assumidos pelo líder em
04/12/2026**, depois de Ronaldo não responder às 6 perguntas abertas e
autorizar prosseguir ('vamos prosseguir'). Nenhuma foi fechada ponto a ponto
com ele; todas são **revisáveis por Ronaldo**". Reflete exatamente a origem
real. **Sem achado.**

### 2. [CORRIGIDO] Mecanismo de cobertura — §4 (linhas 286-457), §10, manifesto

O §4 foi reescrito a partir do código real, com tabela de mapeamento por
aplicação e inventário por tela (4.1 control-plane, 4.2 ERP, 4.3 desktop).
Verificado novamente:

- `web/control-plane/README.md` confirma "Shell inicial das telas `CP-02` e
  `CP-05`" — o ADR agora cita isso corretamente e marca `cp.login`,
  `cp.dashboard`, `cp.ai`, `cp.users` como `planned` (não implementadas).
- `client/src/ui/attendance.rs` e `day_panel.rs` têm de fato
  `SCREEN_ID = "CL-02"`, `SERVICE_ORDER_SCREEN_ID = "CL-03"` e
  `SCREEN_ID = "CL-01"` — os três valores que o ADR promete reutilizar em
  `screens.rs` (§4.4) batem com o código (confirmado por grep).
- Os três arquivos de registro (`web/control-plane/screens.js`,
  `web/staging/app/src/screens.js`, `client/src/ui/screens.rs`) e
  `docs/design/help-coverage.json` continuam **não existindo** — mas agora o
  ADR os trata explicitamente como "novo" (§4.4, tabela de Mudanças
  decorrentes), não como se já existissem. Isso é esperado: a fatia é
  "somente desenho, nenhum código" (linha 3) e os arquivos nascem em
  HELP-01A. **Sem achado.**

### 3. [CORRIGIDO] Comando de gate e CI — §10, linha 759-768

Confirmado: raiz não tem `package.json` (`ls package.json` falha); único
`package.json` é `web/staging/app/package.json`. O ADR agora diz
corretamente "`node scripts/help/build.mjs --check`, executado da raiz do
repositório (não existe `package.json` na raiz)" e aponta o job real do CI:
`.github/workflows/ci.yml` tem job `web` (nome "Client web (testes e
build)", linha 107) com `defaults.run.working-directory: web/staging/app`
(linha 112) — o ADR corretamente nota que o step do gate precisa de
`working-directory: ${{ github.workspace }}` para rodar da raiz, já que o
default do job é outro diretório. Também cita corretamente
`node --test web/control-plane/tests/*.test.mjs`: o diretório
`web/control-plane/tests/` existe com `contract.test.mjs` e
`staging-demo.test.mjs`. **Sem achado.**

### 4. [BLOQUEANTE, achado novo] Auditoria §7.3 cita `trace_id`/`screen_id` que não existem em `AI_RUN` nem em nenhuma tabela do domínio de IA

O ADR (linhas 652-699) agora é explícito sobre os campos irem como chaves
JSONB de `input`/`output` de `AI_TOOL_CALL` (corrigindo a imprecisão
anterior) — isso é um avanço real. Mas a frase central do achado permanece
factualmente errada contra `docs/data/DER.md`:

> "Ator (`tenant_id`, `user_id`), `trace_id` e o `screen_id` do envelope vêm
> do `AI_RUN` via `run_id` (join), não são copiados para `AI_TOOL_CALL`."
> (linha 686-687)

Esquema real de `AI_RUN` (DER.md, bloco `AI_RUN`):

```
AI_RUN { uuid id PK, uuid agent_id FK, uuid user_id FK, text status,
         int tokens_in, int tokens_out, numeric cost }
```

- `user_id` existe em `AI_RUN` — correto.
- `tenant_id` **não existe em `AI_RUN`**; só existe em `AI_AGENT`
  (`AI_AGENT { uuid id PK, uuid tenant_id FK, ... }`). Para obter
  `tenant_id` é preciso um segundo join (`AI_TOOL_CALL.run_id → AI_RUN.id →
  AI_RUN.agent_id → AI_AGENT.id → AI_AGENT.tenant_id`), não "via `AI_RUN`"
  como o texto afirma.
- `trace_id` **não existe em `AI_RUN`**. A única tabela do DER com
  `trace_id` é `AUDIT_LOG` (`text trace_id`, linha 847), uma entidade
  completamente diferente (log de auditoria geral, não ligada a `AI_RUN` por
  FK nenhuma no diagrama). Não há caminho de join de `AI_TOOL_CALL`/`AI_RUN`
  até um `trace_id` no modelo atual.
- `screen_id` **não existe em nenhuma tabela do DER** — nem em `AI_RUN`, nem
  em `AI_TOOL_CALL`, nem em `AI_AGENT`. `grep -n "screen_id"
  docs/data/DER.md` não retorna nenhuma ocorrência.

Ou seja: a frase promete dois campos (`trace_id`, `screen_id`) que a
auditoria simplesmente não pode produzir hoje por join, e descreve o caminho
de `tenant_id` incorretamente (falta o salto por `AI_AGENT`). Isso é
exatamente o ponto 4 do brief do Líder ("compatível com o DER") e não está
compatível. Como o AC-18 (linha 1001-1009) depende dessa mesma alegação
("ator... e `trace_id` saem do join com `AI_RUN` por `run_id`"), o critério
de aceite também está escrito contra um esquema inexistente.

**Correção exigida:** ou (a) remover a promessa de `trace_id`/`screen_id`
providos por join (eles não existem no modelo) e dizer explicitamente que a
correlação com a tela vem de dentro do próprio `input` JSONB (que já carrega
`help_id`/`screen_id` da chamada, então pode duplicar `screen_id` ali sem
migration) e que `trace_id` não é gravado nesta fatia; ou (b) declarar a
migration real necessária para adicionar as colunas que faltam — e nesse
caso ajustar a alegação de "nenhuma migration" (linha 1070, AC-24) e corrigir
a cadeia de join de `tenant_id` para passar por `AI_AGENT`.

**Como verificar:**
```
docs/data/DER.md — bloco AI_RUN (sem tenant_id, sem trace_id, sem screen_id)
docs/data/DER.md — bloco AUDIT_LOG (trace_id está aqui, não em AI_RUN)
grep -n "screen_id" docs/data/DER.md   # nenhuma ocorrência
docs/data/DER.md — bloco AI_AGENT (tenant_id está aqui, não em AI_RUN)
```

### 5. [CORRIGIDO] Entitlement T1/T2 e "módulo bloqueado" — §5, AC-09

O ADR agora descreve corretamente os dois casos reais: T1 (item some do menu,
sem tela, sem botão de ajuda) e T2 (`ModuleShell` mostra o estado
`shell.module.forbidden`; diálogo/toast ainda não existe no ERP). Confirmado
no código: `web/staging/app/src/ModuleShell.js` linha 48 usa
`t("shell.module.forbidden")`, e as chaves de i18n existem nos três locales
(`shell.pt-BR.json`, `pt-PT.json`, `es-419.json`, todas linha 18). O ADR não
inventa mais uma "tela bloqueada com cabeçalho" — usa o estado real do
`ModuleShell` como base para o link "Como obter acesso". Compatível com
`entitlement-ux.md` (QA-E-01/QA-E-05) e com o ADR 0007. **Sem achado.**

### 6. [SEM ACHADO] `assistant.helpId` em `AI-ASSISTANT.md`

O ADR (linha 441-443) mantém a redação correta: "`assistant.helpId`
**será adicionado** ao §4 do `AI-ASSISTANT.md`... Hoje o documento só tem
`screen`/`screenTitle`, sem `helpId`." Confirmado: `AI-ASSISTANT.md` hoje não
tem §4 "Registro de telas" com `helpId` — tem §4 "Registro de telas" (linha
50) mas sem o campo `helpId` no envelope (linha 15, só `screen`). Redação já
trata como futuro, não como existente. **Sem achado, nenhuma ação
necessária.**

### 7. Pontos verificados e **sem achado** (confirmam o ADR)

- **RF-114/ADR 0008 (IA offline desligada):** §9 linha 525-527 mantém IA
  offline desligada e ajuda local disponível; nenhuma promessa de IA offline
  encontrada no texto. Consistente.
- **i18n/ADR 0049:** locales `pt-BR`/`pt-PT`/`es-419`, fallback
  `pt-PT→pt-BR` e `es-419→pt-BR`, e regra "locale não deriva fiscal" batem
  com o ADR 0049 (linhas 33-44, 102). Sem contradição.
- **RLS/segurança §11:** não há tabela nova nem query de negócio; a leitura
  de `tenant_id NOT NULL` do DER (regra de modelagem #2) não se aplica porque
  não há tabela envolvida — a justificativa do ADR é coerente com o fato de
  não haver dado de tenant no caminho.
- **Rota com hash router:** `web/staging/app` já usa `location.hash` com
  padrão `#/<path>` (`AuthenticatedApp.jsx`, `login-redirect.js`); a rota
  proposta `/app/#/help/<help_id>` é compatível com o padrão existente desta
  aplicação específica — mas note o achado 2: as telas `CP-*` que o ADR quer
  cobrir primeiro não vivem nesta aplicação, então a compatibilidade de rota
  vale para a aplicação errada no raciocínio do ADR.
- **Nenhuma migration:** `migrations/` não é tocado pelo desenho descrito
  (exceto pelo que o achado 4 levanta sobre `AI_TOOL_CALL`); `KNOWLEDGE_DOC`
  segue distinto, sem overlap de tabela.

## Pendências

Nenhuma. Os 6 achados das duas rodadas foram corrigidos e verificados por
inspeção direta do repositório contra `docs/data/DER.md`, `.github/workflows/ci.yml`,
`web/control-plane/`, `client/src/ui/` e `web/staging/app/src/ModuleShell.js`.
O ADR 0057 pode avançar para HELP-01A.
