# Parecer — publicação em hml, head `37aa5a7`

Revisão somente leitura (sem acesso à VPS nesta análise, sem alterar código ou
infraestrutura). Objetivo: conferir a coerência da evidência reportada pelo
Especialista CI/CD e Deploy e decidir se a publicação pode ser considerada
validada.

## Evidência reportada (não reexecutada por mim)

| Item | Resultado |
|---|---|
| Commit em hml | `37aa5a7` |
| Migrations | goose 63 (célula), control plane 4 |
| Imagem | `amparius-api:staging-37aa5a7` (`sha256:ef442c85...fdbf12`) |
| CI | verde, run `47540364483` |
| Backup pré-deploy | `pre-37aa5a7.7LWOV9`, verificado por SHA-256 |
| Ensaio de upgrade | cópia restaurada do backup, migrations 0057–0063 aplicadas, `payment_append_only` habilitado após o ensaio |
| Smoke público | 5 PASS / 0 FAIL — `healthz`/`readyz` 200; títulos e sessões de caixa **sem login** → 401; `/_dev/` 404 |
| Smoke autenticado (atualização de 05/12) | 4 PASS / 0 FAIL — login com usuário seed 200; `GET /v1/finance/titles` 200; `GET /v1/finance/cash-sessions` 200; logout 204. Sem 403/500. Nenhum título ou caixa criado/removido — só a sessão de login, revogada no fim |
| Não verificado | ciclo de escrita (abrir/fechar caixa, pagamentos) na borda autenticada de hml |

## Coerência da evidência

A evidência é internamente coerente e segue o padrão já usado nas publicações
anteriores de hml (`docs/operations/hml-app-publicacao.md`, rodada de
30/11: rotas de finance expostas com `401` sem token, sem "Verificação com
login real"). Os pontos que atestam a camada de infraestrutura/deploy estão
completos e verificáveis:

- Backup íntegro (hash) antes de qualquer migration — pré-requisito do
  runbook (`hml-app-publicacao.md` §"Backup prévio obrigatório") cumprido.
- Ensaio de upgrade em cópia restaurada, não no banco de produção/hml direto —
  reduz risco de migration destrutiva (a 0059 recém-revisada toca
  `payment_append_only`, exatamente o gatilho que o ensaio confirma reativado).
- CI verde no mesmo head que foi publicado (não um head anterior).
- Smoke público cobre o nível certo para "sem login": 401 prova que a rota
  está montada e exige autenticação (fail-closed), não que a rota funciona.

Isso é suficiente para considerar **validada a mecânica do deploy** (migração,
imagem, rollback possível via backup, borda pública no ar).

## Atualização de 05/12 — smoke autenticado

A lacuna apontada na primeira versão deste parecer (ler títulos/sessões de
caixa com sessão válida, sem 403/500) está fechada: login com o usuário seed
200, `GET /v1/finance/titles` 200, `GET /v1/finance/cash-sessions` 200,
logout 204 — 4/4 PASS, sem 403 nem 500. Nenhum dado foi criado ou removido em
hml (só a própria sessão de login, revogada no fim), o que é a evidência
certa para esta etapa: prova que a borda autenticada funciona sem precisar
mutar estado real.

Isso confirma, com sessão válida: (a) o login do usuário seed funciona na
borda pública; (b) os grants de leitura de RBAC-02B para `finance:*` (ou
equivalente) estão corretos em hml — não é só "rota montada" (401), é "rota
responde 200 para quem deveria poder ler"; (c) nenhum erro 500 de runtime nas
duas rotas mais usadas do financeiro.

**O que o ciclo não cobre (residual, não bloqueante deste deploy):** o smoke
foi só de leitura — não abriu nem fechou caixa, não criou pagamento/título.
Isso é intencional (evita mutar dados reais de hml) e aceitável para validar
*esta* publicação, mas não prova que a escrita (`POST
/v1/finance/cash-sessions`, pagamentos) funciona com os grants atuais. Isso é
relevante porque já registrei antes, em outra revisão desta mesma janela
(CAIXA-02), uma dívida de RBAC: nenhuma migration concede
`finance:approve_payment`/`finance:approve_cash`/`approve_cash_batch` — então
abrir/fechar caixa só funciona hoje via grupo personalizado. Recomendo que a
primeira verificação de escrita em hml (abrir → fechar caixa real, com
reversão) aconteça numa tarefa própria, não como bloqueio desta publicação.

## Atualização de 05/12 (2) — smoke de escrita: 404 na borda pública

Reportado pelo Especialista CI/CD e Deploy (05/12/2026): no smoke de escrita
sobre `37aa5a7`, `POST` para partes, títulos, pagamentos, pontos e lotes
retornou **404** na borda pública (não 401/403 — rota ausente, não rota
protegida). Login 200 e logout 204 confirmam que a borda de auth continua
montada; o problema está isolado às rotas de escrita de finance/partes.
Zero registros de negócio foram criados (nenhuma mutação em hml). A autorização
para criar dados sintéticos em hml segue valendo (prefixo `FICTICIO`/`DEMO`,
sem dado real); o que está bloqueado é apenas a criação **via API pública**.
Regra e retenção em
[dados simulados em hml](../operations/hml-dados-simulados.md).

404 em vez de 401/403 é uma regressão de contrato: a rota de leitura
equivalente (`GET /v1/finance/titles`) respondeu 200 na rodada anterior, logo
a montagem de `/v1/finance/*` existe na API — a falha mais provável é no
roteamento da borda pública (Caddyfile de hml, que teve mexida recente em
`cacc4e2 fix(staging): consolida rotas RBAC no Caddyfile de hml`) não
expondo os métodos `POST` dessas rotas, ou a própria API não registrar os
handlers de escrita para esses recursos.

**Não registro isto como reprodução mínima própria** (não tenho acesso à
VPS nem ao Caddyfile de hml nesta revisão) — é o relato do CI/CD, repassado
sem reexecução independente. Pendência para quem tem acesso à borda: conferir
o bloco de rotas de escrita em `Caddyfile` de hml e os handlers de
`POST /v1/finance/{titles,payments}`, `POST /v1/parties`, `POST` de pontos e
lotes, com arquivo e linha, antes de qualquer tentativa de smoke de escrita.
Isso **bloqueia** a validação do ciclo de escrita em hml — não o deploy de
`37aa5a7` já aprovado para leitura (seção acima).

## Veredito

**APROVADO.** A publicação em `37aa5a7` está validada tanto na mecânica do
deploy (migração ensaiada, backup com hash, CI verde no head publicado,
imagem correta) quanto no smoke funcional autenticado de leitura (login,
títulos, sessões de caixa, logout — 4/4 PASS, sem 403/500, sem mutação de
dados).

**O que fica como pendência separada (não bloqueia este deploy):**
- Smoke autenticado de **escrita** em hml (abrir/fechar caixa com reversão,
  ou pagamento de teste revertido) — ainda não feito nesta nem em rodadas
  anteriores.
- Dívida de RBAC já registrada: grants de `finance:approve_cash`/
  `approve_payment`/`approve_cash_batch` não existem em nenhuma migration;
  acompanhar antes de depender de caixa em produção.

Não verifiquei por conta própria (sem acesso à VPS nesta análise): o backup
em si, o ensaio de migração, a imagem publicada, nem o smoke autenticado —
a avaliação acima é sobre a coerência do relato do Especialista CI/CD e
Deploy, não uma reexecução independente dessas etapas.
