# Parecer QA — criação de usuário exige grupo (convite que não ativa)

- **Repo:** worktree `D:\dev\amparius-web-invite-groups`. Branch
  `feat/web-invite-requires-group`, commit **`e8bddf6`**, base `origin/main`
  `e67152a`. Cartão Trello `2GGWORDc`. Branch publicada
  (`origin/feat/web-invite-requires-group` = `e8bddf6`). Só leitura, sem
  commit meu, sem merge, sem deploy.
- **Escopo (`git diff --stat e67152a..e8bddf6`):** 5 arquivos, +51/−4 —
  `AccessAdmin.jsx` (+13/−2), `access-lifecycle.pt-BR.json`/`es-419.json`
  (+2 cada), `tests/access-admin.test.jsx` (+31), `tests/access-lifecycle.test.jsx`
  (+1). `git diff --check` limpo; nenhuma migração, contrato de API, dependência
  ou build alterado.

## Veredito: APROVADO COM RESSALVAS

A implementação é correta e testada para o que se propôs: **bloquear** a
criação sem grupo no client web, avisar e focar o primeiro grupo, e sinalizar
no detalhe o usuário pendente sem grupo. Porém a regra adotada — "ao menos um
grupo" — **não é a condição real de ativação**, e isso precisa ser fechado no
backend ou explicitado no texto (§3). Nada bloqueia a publicação em hml.

## 1. O que o diff faz (conferido no código)

- `CreateUser` (`AccessAdmin.jsx:552-586`) ganha `validate`: sem checkbox
  `name="group"` marcado, devolve
  `{ message: t("access.groups_required"), focus }`. O `WriteForm` foi
  ajustado (`:87-92`) para honrar `invalid.focus()` quando existir, mantendo o
  caminho antigo (`field`) do reset de senha — compatível: a validação de senha
  (`:616-620`) continua devolvendo `{field, message}` e não regride.
- O foco vai para o primeiro `input[name=group]` via ref no `<fieldset>`; o
  fieldset recebe `tabIndex={-1}` como fallback (caso não haja nenhum grupo
  renderizado). O `onInput` do formulário já limpava a validação, então marcar
  um grupo faz o alerta sumir (testado).
- Validação roda **antes** do fingerprint da idempotência (`:87` antes de
  `:95`), então tentativa bloqueada não reserva `Idempotency-Key`.
- Detalhe (`:373-375`): `detail.status === "pending_auth" && !links.length`
  mostra `role="alert"` com o aviso. Usuário ativo sem grupos continua apenas
  com "Sem grupos vinculados." (`:376-382`), como pedido.
- Catálogos: `access.groups` passou de "(opcional)" para "(ao menos um)" e
  entraram `access.groups_required` e `access.detail.pending_no_groups`.
  Paridade 69/69 chaves nos dois catálogos, coberta pelo teste de catálogo do
  `npm test`. `access.groups` só é usado no legend da criação — a troca não
  afeta outra tela.

## 2. Testes reexecutados e mutações

- `npx vitest run tests/access-admin.test.jsx tests/access-lifecycle.test.jsx`
  → **55/55** (39 + 16).
- `npm test` → **206 vitest (18 arquivos) + 52 node**, exit 0.
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app 39.7/40.0`, `ativacao 31.5/33.0`, `ajuda 3.8/6.0`,
  `financeiro 87.0/90.0`, CSS 8.9/11.0 KB. `AccessAdmin-XTSIYRGE.js` 30,5 KB
  (era 29,6 KB; +0,9 KB no chunk sob demanda, sem afetar o teto do fluxo `app`).
- CSP: `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=` — inalterado.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3919 bytes gzip**
  (1 byte abaixo do build anterior; dentro do gate).

Bate com o relato do Frontend (39 / 206+52 / gate OK / HELP_OK 31).

**Mutações (arquivos restaurados; árvore limpa):**

| Mutação | Resultado |
|---|---|
| Remover o `validate` (criação sempre prossegue) | teste de bloqueio **falha** (POST ocorre / sem alerta) |
| Manter o alerta e remover só o `focus` | teste de bloqueio **falha** (foco não vai ao grupo) |
| Remover o aviso do detalhe | teste do detalhe **falha** |
| Remover só `!links.length` do aviso do detalhe | **39/39 passam** — guarda **não coberta** (ver §6) |

## 3. A decisão "bloquear" está certa? Sim, mas a regra é mais fraca que a ativação

**Bloquear em vez de confirmar é o default correto** para este produto:

- O único caminho de criação no client emite convite imediatamente
  (`POST /v1/identity/users` devolve `bootstrapToken`; `AccessAdmin.jsx:557`);
  não existe "criar usuário sem convite". Criar sem grupo produz um código que
  a pessoa não consegue usar (§3.1), e o erro aparece para **quem foi
  convidado**, não para quem criou.
- ADR 0056, decisão 5/§4: usuário sem grupo/permissão não loga — é estado de
  erro, não um estado normal de operação.
- Custo do bloqueio: perde-se o fluxo "criar agora, vincular depois". Se a
  operação precisar disso, a fatia certa é um "criar como pendente, sem emitir
  convite" (cartão novo), não afrouxar este bloqueio.

**O problema é que "ao menos um grupo" não garante a ativação.** Verifiquei três
caminhos no código da API (inalterada):

1. **Sem grupo algum** → o bloqueio cobre. Sem grupo, o `create_invite` grava
   zero `user_company` e o bootstrap falha com 403 `COMPANY_NOT_ALLOWED` antes
   de consumir o token (`login_service.go:519-527`).
2. **Grupo(s) só com "Todo o tenant"** (empresa do vínculo vazia) → **passa no
   bloqueio e não ativa**: `CreateAccessUserIdempotent` monta `companyIDs` só
   com `groups[].companyId` preenchido (`user_admin.go:209-220`) e
   `identity.create_invite` só grava `user_company` para essas empresas
   (`migrations/0053:92-95`). Sem `user_company`, o bootstrap falha com o
   mesmo 403 `COMPANY_NOT_ALLOWED`. O select "Todo o tenant" da tela
   (`AccessAdmin.jsx:579-582`, value vazio → `companyId` omitido) é exatamente
   esse caminho.
3. **Grupo com empresa, mas sem permissão efetiva** (grupo vazio, ou permissões
   só de outra empresa) → **passa no bloqueio e falha pior**: o token é
   consumido e a senha é gravada (`login_service.go:549`) **antes** da checagem
   `HasAnyEffectivePermissionInCompany` (`:565-571`); a pessoa recebe
   "Usuário sem permissão de acesso" com o convite já gasto e a conta `active`.
   A consulta exige uma linha em `group_permission` compatível com a empresa
   (`permissions.go:159-168`), e o teste de backend já prova que "grupo sem
   nenhuma permissão" dá o mesmo erro de "sem grupo"
   (`rbac01b_login_gate_test.go:70-89`). O client **não tem como saber**: o
   `GET /v1/identity/groups` não devolve permissões (struct `AccessGroup` sem
   matriz).

Consequência prática: a mensagem "Sem grupo, o usuário não conseguirá ativar o
acesso" está correta para o caso bloqueado, mas a regra dá uma garantia que não
existe nos casos 2 e 3. O texto do aviso do detalhe ("até vincular ao menos um
grupo") também promete demais.

**Recomendação (não bloqueante para este cartão):**

- Client, barato e possível já: exigir **ao menos um grupo com empresa
  escolhida** (o select já está no formulário) e ajustar o aviso do detalhe
  para cobrir "todos os vínculos sem empresa" (`groups.every(g => !g.companyId)`),
  além de no-grupo.
- Backend (dono: Engenheiro Go/Plataforma): validar no `POST
  /v1/identity/users` que o convite resultante tem empresa vinculada e ao menos
  uma permissão efetiva nessa empresa — devolver 422 com código próprio (ex.
  `USER_WITHOUT_ACCESS`) — ou, no mínimo, documentar no contrato que a garantia
  é do client. Hoje a API aceita `groups: []` e emite token; qualquer outro
  client (script, integração, versão antiga do web) cria o mesmo beco sem saída.

## 4. Lacuna de backend (apenas apontada, como pedido)

`POST /v1/identity/users` continua aceitando `groups` vazio e sempre emite
`bootstrapToken` (handler `createUser` percorre a lista sem exigir ≥1;
`user_admin.go:92-114` não valida tamanho mínimo). Não há previsão no contrato
`identity-rbac-admin-v1` de que o grupo seja obrigatório — a regra nasceu só no
client. Isso é aceitável como primeira barreira, mas deixa a invariante do ADR
0056 §4 fora do domínio. Decisão pendente: (a) API rejeita, (b) API aceita mas
devolve aviso/campo indicando que a ativação ficará bloqueada, ou (c) API
permanece permissiva e o contrato declara que a garantia é só do client.

## 5. Outros pontos verificados

- **Reenviar convite** (`:646-647`) continua disponível para **qualquer**
  `pending_auth`, inclusive sem grupo: o admin reemite um código que vai falhar
  do mesmo jeito. O detalhe agora avisa, mas a ação na linha não. Sugiro
  bloquear/avisar o reenvio quando o usuário não tem vínculo com empresa (a
  listagem devolve `groups` por usuário, então o dado está na mão).
- O aviso do detalhe usa `role="alert"` (assertivo) para um texto informativo
  persistente; `role="status"` seria menos intrusivo para leitor de tela. O
  teste depende de `alert` hoje — troca exige ajustar o teste. Cosmético.
- O aviso do detalhe aparece **acima** de "Sem grupos vinculados." (os dois
  juntos quando pendente sem grupos): informação duplicada, mas não incorreta.
- A suíte `access-lifecycle` foi ajustada corretamente: o caso de conflito 409
  agora marca um grupo antes de enviar (o objetivo do teste — mostrar a causa do
  conflito — não mudou).

## 6. Lacunas de teste (verificáveis)

1. **`!links.length` não é coberto**: removendo a guarda, os 39 testes passam.
   Falta um caso "pendente **com** grupos não mostra o aviso" (§2, mutação 4).
2. Nenhum teste para "pendente sem empresa no vínculo" (caso 3.2), que é o
   caminho em que a mensagem atual engana.
3. Nenhum teste de que o bloqueio considera a empresa do vínculo; e nenhum
   teste para o reenvio de convite sem grupo (§5).
4. O foco é testado com **um** grupo; com vários, a ordem do DOM é a da lista.

## 7. Documentação

`docs/userguide/administracao-acessos-rbac.md:54` descreve a criação como
"Selecione os grupos iniciais e a empresa do vínculo **quando necessário**" —
ficou desatualizado: agora é obrigatório ao menos um grupo e a mensagem de erro
existe. Precisa de atualização pelo bot de Documentação/Userguide, junto com o
aviso do detalhe. O contrato não muda (é client-only), mas vale registrar a
regra de UI para não se perder (§4).

## 8. Não provado (Testador em hml)

- Texto e foco reais em navegador: bloqueio sem grupo, foco no primeiro
  checkbox, mensagem em pt-BR e es-419 (o visual es-419 não foi provado).
- O alerta do detalhe em usuário pendente sem grupo no dado real.
- Que criar com grupo + "Empresa ativa" realmente ativa em hml (fluxo ponta a
  ponta) — e que "Todo o tenant" reproduz o 403 `COMPANY_NOT_ALLOWED` (é a
  lacuna do §3.2; vale confirmar em hml antes de decidir o backend).

## 9. Publicação

Pode ir para hml via CI/CD: gate local verde, branch publicada, sem migração,
sem mudança de contrato de API, sem dependência nova. A CI do GitHub não é gate
deste repositório (decisão do Ronaldo, 06/12/2026) — apenas registro que o
commit está no remoto.
