# Parecer QA — criação de usuário exige grupo com empresa (rHzseC4U, f4ec04f → fba9171)

- **Repo:** worktree `D:\dev\amparius-web-invite-company`. Branch
  `feat/web-invite-company`, commit **`f4ec04f`**, **revalidado no `fba9171`**
  (correções deste parecer), base `main` `391652d`. Cartão `rHzseC4U`. Branch
  publicada (`origin` = `fba9171`). Só leitura, sem merge, sem deploy, nada em
  hml.
- **Escopo (`git diff --stat`):** 7 arquivos, +103/−12 —
  `AccessAdmin.jsx`, `Activation.jsx`, catálogos `access-lifecycle`
  pt-BR/es-419, `activation.pt-BR.json`, `tests/access-admin.test.jsx`,
  `tests/activation.test.jsx`. `git diff --check` limpo; sem migração,
  dependência ou contrato de API.

## Veredito: **APROVADO** (final, revalidado em `fba9171`)

As quatro correções pedidas em §5 estão fechadas e provadas por mutação
(§9). Merge e publicação em hml liberados via CI/CD. As ressalvas de §2–§4
ficam registradas como histórico do `f4ec04f`; o estado atual está em §9.
Permanecem apenas itens não bloqueantes de escopo/débito (§9.3).

## 1. O que está correto

- **Formulário:** além de exigir grupo, a validação agora exige empresa no
  vínculo e leva o foco ao `select` do primeiro grupo sem empresa
  (`AccessAdmin.jsx:583-591`). O caso "só Todo o tenant" é bloqueado com 0 POST
  — provado pelo teste novo e pela mutação (§4).
- **Detalhe do pendente:** `pending_auth` com vínculos mas **todos** globais
  mostra `access.detail.pending_no_company` (`:387-389`); com empresa não
  mostra. Pendente sem nenhum vínculo continua com o aviso anterior.
- **Ativação:** `NO_PERMISSION` ganhou tela própria (`Activation.jsx:67`),
  separada do genérico "Ativação indisponível", com título "Sem permissão de
  acesso" e orientação. O teste garante que não cai no texto de "tente em
  alguns minutos".
- **Erros administrativos:** `COMPANY_NOT_ALLOWED` e `NO_PERMISSION` entraram
  no `lifecycleError` com chaves nos dois catálogos (`:553`).
- **Catálogos:** 141/141 chaves em pt-BR e es-419, sem exclusivas. As novas
  frases em es-419 usam **usted** ("Seleccione", "Asigne", "reenvíe"), coerente
  com o restante do módulo; a menção "'Toda la organización'" usa o mesmo
  rótulo da opção da tela. A única exceção de tratamento é pré-existente
  (`access.error.USER_PENDING_ACTIVATION` = "Reenvía", linha 21), fora deste
  diff.
- **ADR 0052 / tenant:** mudança é só de interface; nenhuma `queryKey`, cache
  ou fetch novo. O escopo tenant/usuário do `model.key` não foi tocado.
- **ADR 0049:** paridade e locale preservados; a tela de ativação continua
  **sem catálogo es-419** (só `activation.pt-BR.json`), então as novas frases
  nascem pt-BR — ver §6.

## 2. Ressalva A — a validação exige **todos** os grupos com empresa, mas o texto diz "ao menos um"

O cartão pede "exigir ao menos um grupo com empresa escolhida, ou avisar".
O código faz `selected.find((id) => !data.get("company:" + id))` (`:586`): se
**qualquer** grupo marcado estiver como "Todo o tenant", bloqueia. O rótulo
("Grupos iniciais (ao menos um com empresa)") e a mensagem ("Ao menos um grupo
precisa ter empresa definida") dizem o contrário do que o código faz.

**Provei com teste descartável** (não commitado; worktree restaurado): dois
grupos, o primeiro com "Empresa ativa" e o segundo "Todo o tenant" → o
formulário **bloqueia** e não faz POST. Isso é uma restrição nova, não pedida:

- Um vínculo global é legítimo (permissão de todo o tenant, ex. auditoria) e o
  usuário **pode** ativá-lo se outro vínculo trouxer empresa; a API aceita
  `groups[].companyId` nulo e grava `user_company` a partir do vínculo com
  empresa (o problema real é **todos** globais, que é o caso que o cartão
  queria cobrir).
- Efeito prático: não se cria mais usuário com grupo global pelo formulário;
  é preciso criar sem ele e adicionar depois em "Gerenciar vínculos" — passo
  extra e fácil de esquecer.

**Demanda (P1):** escolher uma das duas e alinhar código + textos:

1. (Preferida, é o que o cartão pede) bloquear só quando **nenhum** grupo
   marcado tem empresa — `selected.some((id) => data.get("company:" + id))`
   para aprovar; manter a mensagem "ao menos um"; e, para os grupos globais
   marcados, um aviso não bloqueante ("este vínculo não cria empresa; ele só
   funciona se outro vínculo trouxer empresa").
2. Se o produto quiser proibir vínculo global na criação, mudar rótulo e
   mensagem para "Todos os grupos precisam ter empresa" e **esconder/desabilitar**
   a opção "Todo o tenant" no formulário de criação (não mostrar uma opção que
   sempre dá erro).

Critério de aceite: teste com mistura (um com empresa + um global) — passa no
caso 1, bloqueia com texto de "todos" no caso 2; nenhuma opção visível que
termine sempre em erro.

## 3. Ressalva B — no NO_PERMISSION a orientação manda reenviar o convite, e isso é impossível

A tela nova diz "…vincular um grupo com empresa e permissão e **reenviar o
convite**". No fluxo real, `NO_PERMISSION` acontece **depois** de
`identity.complete_credential` (`login_service.go:549`), que:

- consome o token (`consumed_at = now()`),
- grava a senha,
- muda o status para **`active`** quando o propósito é bootstrap
  (`migrations/0041_identity_auth_credentials.sql`, `complete_credential`).

Depois disso, `ResendInvite` exige `status = 'pending_auth'`
(`user_admin.go:431-433`) e devolve `409 INVITE_NOT_PENDING`; a UI nem mostra
"Reenviar convite" para quem não está pendente. Ou seja, o convite **não pode**
ser reenviado, e o usuário já tem senha.

**Orientação correta:** "peça para vincular um grupo com empresa e permissão;
depois entre com a senha que você acabou de definir" (se esqueceu, o
administrador usa "Redefinir senha"). Vale para:

- `activation.pt-BR.json` → `noPermission` (mensagem do convidado);
- `access.error.NO_PERMISSION` (mensagem administrativa) — que hoje repete
  "reenvie o convite".

A mensagem do `companyDenied` está aceitável: nesse caso o token **não** é
consumido (a checagem de empresa vem antes, `login_service.go:519-527`), então
o mesmo link volta a valer quando o vínculo é criado; reenviar é opcional.

Critério de aceite: texto novo sem "reenviar o convite" no NO_PERMISSION; teste
da ativação afirmando a instrução de entrar com a senha; nenhuma menção a
reenvio quando o status é `active`.

## 4. Ressalva C — o teste de criação com NO_PERMISSION cobre uma resposta que a API não devolve

O teste novo simula `POST /v1/identity/users` respondendo `403 NO_PERMISSION`.
`writeRBACAdminError` **não** tem `ErrNoPermission` no switch
(`rbac_admin_http.go:70+`); a criação nunca devolve esse código. O teste passa,
mas prova um caminho inexistente e dá falsa segurança sobre a lacuna real: a
criação **aceita** um grupo com empresa e sem permissão (201) e o token só falha
na ativação.

**Demanda (P2):** trocar o teste por um que documente o comportamento real —
criação 201 com grupo sem permissão, e a falha aparecendo na ativação (já
coberta) — ou remover o caso; e manter o mapeamento defensivo só se houver
rota administrativa que devolva NO_PERMISSION (não há hoje). A lacuna de fundo
continua a mesma do parecer `e8bddf6`: **o client não lê permissão efetiva**;
a correção definitiva é no backend (validar no convite) — dependência, não
deste PR.

## 5. Testes e gates reexecutados (local)

- `npx vitest run tests/access-admin.test.jsx tests/activation.test.jsx` →
  **58/58**.
- `npm test` → **217 vitest (19 arquivos) + 52 node**, exit 0.
- `node --test *.test.mjs` em `web/staging` (com Git Bash no PATH) →
  **113/113**.
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app **39.8/40.0** (folga 0,2)`, `ativacao 31.6/33.0`, `ajuda 3.8/6.0`,
  `financeiro 86.9/90.0`, CSS 8.9/11.0. CSP
  `sha256-441zG27r…` inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3936 bytes gzip**.
- **Mutações (arquivos restaurados; `git status` limpo):**
  - remover o bloco de validação de empresa → teste "exige grupo com empresa"
    **falha**;
  - remover `NO_PERMISSION` do mapa de terminais da ativação → teste da
    ativação **falha**;
  - remover o aviso `pending_no_company` → teste do detalhe **falha**.
- **Teste descartável da mistura** (§2) → bloqueia hoje; removido depois.

Bate com o relato do engenheiro (58 / 217+52 / 113 / gate / HELP_OK 31).

## 6. Lacunas verificáveis

| # | Lacuna | Critério de aceite | Prioridade |
|---|---|---|---|
| 1 | Validação exige todos os grupos com empresa; texto diz "ao menos um" | §2, caso 1 ou 2 implementado e testado (mistura) | P1 antes de publicar |
| 2 | Orientação do NO_PERMISSION manda reenviar convite impossível (status `active`) | §3: texto de entrar com a senha; teste da ativação ajustado | P1 antes de publicar |
| 3 | Teste de criação com NO_PERMISSION é inalcançável | §4: teste do comportamento real (201 + falha na ativação) ou remoção | P2 |
| 4 | Aviso de pendente **sem grupo** ainda diz "até vincular ao menos um grupo" — omite empresa/permissão | texto alinhado ao de `pending_no_company` | P3 |
| 5 | Client não valida permissão efetiva; grupo com empresa e sem permissão consome o token | backend validar no convite (422/código próprio) — dependência de outra fatia | P2 (fora deste PR) |
| 6 | Tela de ativação sem es-419; textos novos só em pt-BR | catálogo es-419 da ativação (ou declarar explicitamente que a tela é pt-BR-only) | P2 (débito declarado) |
| 7 | Nada provado em hml | reteste do Testador (abaixo) | P2 |

## 7. Não provado (fica para o Testador em hml)

- Fluxo real: criar com grupo + empresa (201), ativar (200), logar.
- Mistura de vínculos (um com empresa + um global) na UI real — se o item 1
  não for corrigido, confirmar que a mensagem é a que o admin lê.
- Grupo com empresa e **sem permissão**: ativação mostra "Sem permissão de
  acesso"; e que o reenvio de convite não existe para esse usuário (status
  ativo) — evidência do §3.
- es-419 visual do formulário e do detalhe (usted), e a ativação (pt-BR).
- Foco no `select` correto quando há mais de um grupo sem empresa.

## 8. Publicação

Merge: **liberado** (nada quebra build/teste; sem migração nem contrato).
Publicação em hml: **depois dos itens 1 e 2** (ambos são ajustes de lógica/texto
e testes, sem risco de dados). A CI do GitHub não é gate deste repositório
(decisão do Ronaldo, 06/12/2026); registro apenas que a branch está no remoto.

## 9. Revalidação — `fba9171` (final)

Commit `fba9171`, sobre `f4ec04f`, 6 arquivos, +34/−21. Branch publicada
(`origin` = `fba9171`); worktree limpo. Cada item foi conferido no código, nos
testes e por mutação (arquivos restaurados depois).

| Item do parecer | Estado | Evidência |
|---|---|---|
| §2 A — validação "todos" × texto "ao menos um" | **Fechado** | `AccessAdmin.jsx` usa `selected.some(...)`; teste novo "permite grupo com empresa junto de um vínculo global" envia POST com `[{groupId:"group",companyId:"company"},{groupId:"group-global"}]`; só-globais continua bloqueando. Mutação `some`→`every` faz o teste da mistura **falhar**. Rótulo e mensagem ("ao menos um com empresa") agora batem com o código. |
| §3 B — NO_PERMISSION mandava reenviar convite | **Fechado** | `activation.pt-BR.json` `noPermission`: "Sua senha foi definida… vincular um grupo com empresa e permissão; depois entre com a senha que você definiu ou use a recuperação de senha." `access.error.NO_PERMISSION` (pt/es) idem, com usted. Nenhuma menção a reenvio no NO_PERMISSION; os "reenviar convite" restantes são só onde o token **não** é consumido (companyDenied, pendente sem empresa, expirado/inválido). Mutação reinserindo "reenviar o convite" faz o teste da ativação **falhar**. |
| §4 C — teste de criação com NO_PERMISSION inalcançável | **Fechado** | O teste irreal foi removido e substituído pelo teste real de 201 com grupo global + grupo com empresa (payload conferido). O mapeamento `NO_PERMISSION` no `lifecycleError` permanece, mas é inofensivo (a criação não devolve esse código; documentado). |
| §6 item 4 — aviso de pendente sem grupo omitia empresa/permissão | **Fechado** | `access.detail.pending_no_groups` (pt/es) agora "…até vincular um grupo com empresa e permissão". Mutação revertendo o texto faz o teste do detalhe **falhar**. |

**Testes e gates reexecutados em `fba9171`:**

- `npx vitest run tests/access-admin.test.jsx tests/activation.test.jsx` →
  **58/58**.
- `npm test` → **217 vitest (19 arquivos) + 52 node**, exit 0.
- `node --test *.test.mjs` em `web/staging` (Git Bash no PATH) → **113/113**.
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app 39.8/40.0` (folga 0,2), `ativacao 31.6/33.0`, `financeiro 86.9/90.0`,
  CSS 8.9/11.0; CSP `sha256-441zG27r…` inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3936 bytes gzip**.
- Catálogos `access-lifecycle`: **141/141** chaves nos dois locales.
- Mutações: A, B e C **pegas**; worktree restaurado e limpo.

**9.3 Itens não bloqueantes que permanecem** (não impedem merge/publicação):

- Tela de ativação continua **sem catálogo es-419** (só pt-BR) — os textos
  novos herdam isso (débito declarado).
- O client **não lê permissão efetiva** do grupo; grupo com empresa e sem
  permissão ainda consome o token na ativação. Correção de fundo é no backend
  (validar no convite) — dependência de outra fatia.
- `home-app` com folga de 0,2 KB no teto; qualquer texto novo no shell pode
  estourar — vale acompanhar no próximo PR de i18n.
- Nada provado em hml (fluxo criar→ativar→logar, mistura de vínculos,
  NO_PERMISSION real, es-419 visual) — fica para o Testador.

**Conclusão:** pode seguir para o CI/CD e publicar em hml; o parecer final é
**APROVADO**.

