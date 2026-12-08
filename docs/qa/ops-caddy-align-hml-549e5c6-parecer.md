# Parecer QA — alinhamento do Caddyfile versionado ao ativo em hml

- **Repo:** `D:\dev\amparius`. Branch `origin/ops/caddy-align-hml`, 4 commits
  sobre `main` (`054062c`): `549e5c6` (Caddyfile), `59e5b30` e `62fd7fe`
  (docs). Só leitura, sem alterar a VPS, sem merge.

## Veredito: APROVADO COM RESSALVAS

## 1. Diff contra `main` — confirmado restrito às 3 mudanças alegadas

`git diff main origin/ops/caddy-align-hml --stat`: só
`deploy/staging/Caddyfile` (3 linhas trocadas, nenhuma linha nova — 325 linhas
antes e depois), mais os dois `docs/operations/*`. Linha por linha:

1. `@auth_post`: `login|refresh|logout` → `+ bootstrap/complete`.
2. `@finance_list` (`path`, não `path_regexp`): ganha
   `/v1/finance/payment-thresholds` na lista de caminhos exatos.
3. `@rbac_admin` (expressão regex de usuários, alternativa POST): ganha
   `reset-password` junto de `deactivate|reactivate|resend-invite|revoke-sessions`.

Nenhuma menção a `recovery/*`, nenhum `/_dev`, nenhum curinga novo (`*`) em
método ou caminho. `@dslash` (bloqueio de `//`) e o `handle { respond 404 }`
final de `hml.amparius.com` continuam intocados e encapsulando as três rotas
novas do mesmo jeito que as demais.

- **CRLF:** não há divergência real. Extraí o blob da branch com `git show`
  e comparei byte a byte com o blob de `main`: **ambos são LF puro** (0
  ocorrências de `\r\n` nos dois). A impressão de CRLF só aparece no meu
  checkout local do Windows (`core.autocrlf`) — não é um sinal do diff. Não
  há normalização de fim de linha indevida entre as duas branches.

## 2. `reset-password` bate com o contrato já aprovado

`docs/contracts/identity-rbac-admin-v1.md:106,264,328-329` já documenta
`POST /v1/identity/users/{userId}/reset-password` como parte da fatia 3
(RBAC, `identity.user:write`, já revisada por mim em
`docs/qa/rbac03c-fatia3-fix-version-patch-b73b3ac-parecer.md`). A borda
estava bloqueando uma rota que o backend e o contrato já previam — este diff
só alinha o edge ao que já foi aprovado, sem rota nova no backend.

## 3. `bootstrap/complete` e `payment-thresholds`

- `bootstrap/complete`: idêntico ao diff já revisado e **aprovado** por mim
  em `docs/qa/pr-caddy-bootstrap-complete-parecer.md` (branch
  `fix/hml-bootstrap-complete`, `4206237`) — mesma análise de segurança já
  vale (token opaco 256 bits, consumo atômico, sem enumeração nova).
- `payment-thresholds`: só acrescenta um `GET` a uma lista de caminhos
  exatos já existente (`@finance_list`), mesmo padrão das demais rotas
  financeiras de leitura — não abre método novo nem path_regexp novo.

## 4. Risco da porta do upstream (18080 vs 18082) — achado procede, decisão aceitável

A branch documenta (`hml-caddy-alinhamento-2026-12-08.md`) que leu a VPS
antes do SSH cair e encontrou `127.0.0.1:18082` como a API **atualmente**
ativa (`amparius-staging-api-live-b73b3ac`), enquanto o repositório mantém
`18080` em todo `reverse_proxy` — confirmei que isso é mesmo o estado do
arquivo (todas as ocorrências de `reverse_proxy 127.0.0.1:18080` em
`deploy/staging/Caddyfile`, incluindo nos 3 blocos novos). Também documenta
que o arquivo hoje montado no contêiner de borda (hash
`f22367842e...7ee4`) não coincide com nenhum commit de `main` nem com o
checkout `/opt/amparius-staging` — ou seja, foi editado à mão, e a porta
18082 só está comprovada como vigente na leitura anterior, não reconfirmada
nesta sessão (SSH indisponível).

**Avaliação:** manter `18080` como estado *versionado* é aceitável — não há
blue/green formal na VPS (cada publicação sobe um contêiner com porta
própria, "dezenas... parados"), então fixar qualquer porta específica no
repositório hoje seria documentar um acidente de implantação, não uma
decisão de arquitetura. O risco real não está no valor "18080" em si, mas em
**aplicar este Caddyfile na VPS sem antes conferir/ajustar o upstream para a
porta vigente** — isso desviaria o tráfego para uma API desatualizada.

**Condição que o corte deve cumprir** (nenhuma delas foi verificada por mim
— exigem acesso à VPS que não tenho):
1. Antes de recarregar o Caddy com este arquivo, confirmar qual contêiner de
   API está vigente (`docker ps`) e, se a porta não for 18080, ajustar o
   `reverse_proxy` no arquivo que será efetivamente aplicado (não
   necessariamente commitado em `main` com valor fixo, mas o arquivo real da
   publicação).
2. Comparar o hash SHA-256 do arquivo que será montado após o corte com o
   hash do commit de `main` correspondente — só assim fica provado que o
   corte realmente alinhou a VPS ao repositório (hoje nenhum hash ativo
   conhecido bate com nenhum commit de `main`).
3. Manter/confirmar `Caddyfile.previous` (ou equivalente) disponível para
   rollback imediato por restart, dado que o arquivo ativo já foi editado à
   mão ao menos uma vez sem deixar rastro em `main`.
4. Abrir, como follow-up separado (fora do escopo deste corte), uma decisão
   de arquitetura sobre porta estável do upstream (ADR), já que o padrão
   atual de "uma porta por publicação" torna qualquer valor fixo no
   repositório uma fonte de deriva recorrente — este mesmo achado já se
   repetiu com `bootstrap/complete` antes de hoje.

## 5. Descarte de `fix/hml-bootstrap-complete` — bem registrado

Confirmado: a branch está 76 commits atrás de `main` e reverteria
`/settlements` se mesclada; a única mudança útil dela (liberar
`bootstrap/complete`) já está incorporada no commit `549e5c6`. A decisão de
descartá-la (sem apagar) está documentada com a razão correta.

## 6. Adiamento da recuperação de senha por e-mail

`docs/operations/hml-caddy-alinhamento-2026-12-08.md` registra a decisão do
Ronaldo de 08/12/2026: a recuperação de senha por e-mail será configurada no
portal de controle SaaS, em um segundo momento. `recovery/*` segue fechada na
borda e `ops/caddy-recovery-allowlist` (meu parecer anterior,
`docs/qa/ops-caddy-recovery-allowlist-0342e8c-parecer.md`, APROVADO COM
RESSALVAS) fica **sem merge** até existir tela, canal de e-mail e validação
do Testador — coerente com o que foi pedido agora.

## 7. Evidência reexecutada por mim

```
$ docker run --rm -v <Caddyfile da branch>:/etc/caddy/Caddyfile:ro caddy:2-alpine \
    caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
...
Valid configuration
```

Reproduzido com sucesso a partir do blob exato da branch (não do checkout
local), com `caddy:2-alpine`.

## Evidência não verificada por mim

- Identidade do arquivo ativo na VPS (`prep-9ecde70`) com qualquer commit
  deste repositório — a própria branch já registra isso como não comprovado
  (SSH indisponível); não tenho acesso à VPS para refazer a leitura.
- Qual porta está de fato vigente agora (18082 era a leitura de uma sessão
  anterior, não desta revisão).
- Efeito real de um restart do contêiner de borda e a existência/local exato
  de um `Caddyfile.previous` para rollback.
