# Parecer — HELP-01A/02, fatia 2 (ajuda contextual), contra ADR 0057

**Veredito: APROVADO**, com duas pendências não bloqueantes a registrar como
dívida explícita (achados 6.1 e 6.2 abaixo). Revisão por inspeção direta do
repositório (sem commit), contra `docs/adr/0057-ajuda-contextual.md` §3/§4 e o
estado real de `web/control-plane`, `web/staging/app/src`, `client/src/ui` e
`internal/modules/*`.

## 1. Manifesto × inventário do ADR e × telas realmente implementadas

`docs/design/help-coverage.json` tem 38 entradas: 24 `published`, 6 `partial`,
8 `planned` — contagem batendo exatamente com a descrição do brief. Cada
entrada (`app`, `screenId`, `helpId`, `kind`, `status`, `specRef`/`deadline`)
reproduz linha a linha os três quadros do ADR (§4.1 control-plane, §4.2
`web/staging/app`, §4.3 `client/src/ui`): mesmos `screenId`, mesmos `helpId`,
mesmo `status`, mesmas notas de lacuna. Nenhuma divergência encontrada.

Verificação cruzada:
- As 8 entradas `planned` usam `deadline: "2027-01-31"`, igual ao default do
  ADR §4.
- Os registros em código (`web/control-plane/screens.js`,
  `web/staging/app/src/screens.js`, `client/src/ui/screens.rs`) **ainda não
  existem** — e não deveriam nesta entrega: o ADR §4.4 os marca "novo" como
  trabalho de código, fora do escopo de Documentação desta fatia. A cobertura
  foi conferida contra a UI real (control-plane `index.html`/`app.js`,
  `ModuleShell`/rotas do ERP web, constantes `SCREEN_ID` do Rust), não contra
  um registro que não existe — consistente com o estado "somente desenho" do
  próprio ADR 0057.
- `erp-financeiro-caixa-abrir/-movimento/-fechar`, `erp-acessos-*` e
  `control-plane-detalhe-licenca` batem com os módulos reais
  (`web/staging/app/src/modules/financeiro/CashDialogs.jsx`,
  `.../configuracoes/AccessAdmin.jsx`, `web/control-plane/app.js`).

## 2. Frontmatter, 8 seções e identidade de `help_id`

Script de verificação lido contra as 31 páginas novas/renomeadas (exclui
`README.md`): todas têm frontmatter completo (`help_id`, `title`, `locale`,
`version`, `app`, `module`, `screen_id`, `kind`, `status`, `updated_at`,
`keywords`, `related`), `help_id` idêntico ao nome do arquivo, e as 8 seções
fixas na ordem do ADR (Propósito, Quando usar, Campos, Ações, Estados, Erros,
Permissões, Telas relacionadas) — nenhuma ausente. `kind` de cada página bate
com o `kind` do manifesto correspondente.

`related` verificado: todos os `help_id`s citados existem no corpus e nenhuma
página se autorreferencia.

## 3. Conteúdo descreve o comportamento real (amostra de 8 páginas)

Verificadas linha a linha contra código/contrato:

| Página | Evidência conferida |
|---|---|
| `erp-financeiro-caixa-fechar` | Códigos `CASH_SESSION_NOT_OPENER`, `FINANCE_REFERENCE_NOT_FOUND`, `CASH_SESSION_ALREADY_CLOSED` confirmados em `docs/contracts/finance-cash-sessions-v2.md:198-201` (o v1 permanece como registro histórico da #99) e `internal/modules/finance/production_http.go` |
| `erp-financeiro-caixa-movimento` | mesmo contrato de caixa |
| `erp-acessos-usuario-convidar` | endpoint legado `POST /v1/auth/invite` confirmado em `web/staging/app/src/modules/configuracoes/access-api.js:3,22`; menção ao fluxo novo sem tela (`POST /v1/identity/users`) é nota de lacuna, não afirmação de UI inexistente |
| `erp-acessos-grupo-editar` | matriz de permissões descrita como conteúdo do modal (não tela separada), conforme `AccessAdmin.jsx` |
| `control-plane-detalhe-licenca` | mensagens `"Modulo core nao pode ser alterado."`, `"Concessao concluida."`, `"Revogacao concluida."` confirmadas literalmente em `web/control-plane/app.js:221,237,249`; códigos `STALE_VERSION`, `LICENSE_POOL_EXHAUSTED`, `ENTITLEMENT_UNAVAILABLE` confirmados em `internal/modules/controlplane/http.go:526-536` e no teste de integração `admin_integration_test.go:135,144` |
| `entitlement-modulo-bloqueado` | estado `shell.module.forbidden` e mensagem conferidos em `ModuleShell.js` e `locales/shell.pt-BR.json`; marca corretamente que o diálogo/toast T2 "ainda não existe nesta versão" |
| `cliente-atendimento-funeral` | campos de referência opaca, fuso IANA e chave de idempotência por contrato/ordem consistentes com `client/src/ui/attendance.rs` |
| `cliente-ordens-servico` | mesma tela/arquivo Rust, cartões na mesma janela do atendimento |

Nenhum conteúdo inventado encontrado nas 8 páginas amostradas.

## 4. Fiscal/PII

`grep` nas 31 páginas do corpus por padrão de CNPJ real, CST, NCM, CFOP e
`cClassTrib`: nenhuma ocorrência fora do exemplo fictício
`00.000.000/0001-00` e das menções a "CNPJ mascarado" como nome de campo
(`control-plane-contexto-ativo`, `control-plane-empresas`), que não expõem
valor. Sem PII real, sem segredo, sem URL interna.

## 5. Renomeações sem link quebrado

`cliente-sincronizacao-revisao.md → cliente-sincronizacao.md` +
`cliente-revisao-conflito.md`, `control-plane-entitlement.md →
control-plane-detalhe-licenca.md`, `painel-saas-licencas.md →
control-plane-visao-geral.md`: busca por link relativo `](<nome>.md)` nas 31
páginas e nos dois arquivos editados fora de `docs/userguide/`
(`docs/contracts/client-sync-review-v1.md`, `docs/qa/frontend-acceptance.md`)
não encontrou nenhuma referência pendente ao nome antigo — os dois arquivos
foram corretamente atualizados para citar as duas páginas resultantes da
divisão de CL-05. As únicas ocorrências remanescentes dos nomes antigos são
em `docs/adr/0057-ajuda-contextual.md`, como registro histórico da mudança, e
em `control-plane-entitlement-cp06-v1` (nome de contrato distinto, não a
página renomeada) — nenhuma é link quebrado.

## 6. Lacunas declaradas — bloqueiam ou são dívida?

**6.1 — Tela `SetupApp` (configuração obrigatória, `client/src/ui/app.rs:727`)
sem `helpId`.** Confirmado: é tela real e implementada (bootstrap do cliente
desktop quando falta identidade de tenant/dispositivo), mostrada no lugar da
UI normal. Não está no manifesto nem no §4.3 do ADR. **Não bloqueia** esta
fatia: é uma tela de pré-requisito de arranque, análoga em natureza a um
estado de erro de inicialização, e os registros de código (`screens.rs`)
ainda não existem para que o gate automático a capture. Mas é lacuna real, não
só editorial — deve entrar explicitamente no inventário §4.3 do ADR (ou em um
adendo) e ganhar `helpId` na próxima fatia (HELP-01B), sob pena de a tela
nunca ser coberta.

**6.2 — 7 páginas legadas fora do corpus** (`authentication.md`,
`auditoria-lgpd.md`, `fiscal-nfse.md`, `funeral-atendimento.md`,
`ia-control-plane.md`, `operacao-staging.md`, `relay-offline.md`). Confirmado:
nenhuma tem frontmatter nem as 8 seções (verificado por script), e o
`README.md` novo já as lista nominalmente em "Lacunas declaradas" como dívida
explícita da HELP-01A, com destino sugerido (virar `flow`, mover para
`docs/operations/` ou aposentar). **Não bloqueia**: a declaração existe, é
honesta sobre o que falta e não finge cobertura. Fica registrado como dívida
a cobrar na próxima revisão, com prazo — o ADR não fixa um para este item
específico, o que deveria ser corrigido (sugiro vincular ao mesmo
`2027-01-31` das entradas `planned`, ou um prazo próprio).

## Como verificar

```
# contagem do manifesto
python3 -c "import json; c=json.load(open('docs/design/help-coverage.json')); \
from collections import Counter; print(Counter(e['status'] for e in c['entries']))"

# frontmatter + 8 seções em todas as páginas (reexecutar o script usado nesta revisão)
# comparar docs/userguide/*.md contra docs/design/help-coverage.json e os §4.1-4.3 do ADR

# amostra de conteúdo
grep -n "CASH_SESSION\|STALE_VERSION\|LICENSE_POOL_EXHAUSTED" \
  internal/modules/finance/production_http.go internal/modules/controlplane/http.go

grep -n "shell.module.forbidden" web/staging/app/src/ModuleShell.js \
  web/staging/app/src/locales/shell.pt-BR.json

grep -n "SetupApp" client/src/ui/app.rs

# links quebrados
grep -rn "cliente-sincronizacao-revisao\|control-plane-entitlement\.md\|painel-saas-licencas" docs/ web/ client/ internal/
```

## Pendências

Nenhuma bloqueante. Registrar como dívida explícita para HELP-01B: `helpId`
para a tela `SetupApp` (desktop) e prazo para resolver as 7 páginas legadas
fora do corpus — ambas já reconhecidas no próprio material revisado, não
"achado novo" escondido.
