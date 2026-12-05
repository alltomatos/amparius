# Parecer — RBAC-02B (frontend do ciclo de vida de usuário/grupo)

**Veredito: APROVADO.** Revisão por inspeção e execução direta no worktree
`D:\dev\amparius-rbac-02b` (base `0f863b8` + HELP-01C reaplicada), sem commit,
contra `docs/contracts/identity-rbac-admin-v1.md` §"Ciclo de vida de usuário"
(linha 193), §"Arquivamento e exclusão de grupo" (linha 239), §"Erros" (linha
256) e §"Controle de versão" (linha 154), `docs/adr/0056-rbac-grupos-permissoes-efetivas.md`
§6 e `AGENTS.md`.

A fatia RBAC está confinada a 7 arquivos; o restante do diff no worktree é a
HELP-01C já aprovada (`docs/qa/help-01c-parecer.md`) e foi ignorado:
`AccessAdmin.jsx`, `access-api.js`, os 3 `access-lifecycle.*.json`, o teste
novo e o guia. Observação: as chaves novas de i18n **não** estão em
`src/locales/*.json` (as mudanças ali são `help.*`, da ajuda) e sim nos três
`web/staging/app/src/modules/configuracoes/access-lifecycle.{pt-BR,pt-PT,es-419}.json`,
ambos novos.

## Comandos que eu executei (evidência)

| Comando | Resultado |
|---|---|
| `npm test` em `web/staging/app` | **49 node:test + 152 vitest = 201 PASS, 0 fail** (15 arquivos) |
| `npx vitest run tests/access-lifecycle.test.jsx` | **16 PASS** (os 16 casos novos) |
| `node build.mjs` | `Gate de bundle: OK` — app 29.8/30.0, home-app 40.0/40.0, ajuda 4.6/6.0, financeiro 76.4/90.0, CSS 8.8/11.0 |
| `node ../../../scripts/help/build.mjs --check` | `HELP_OK: 30 páginas, índice 3734 bytes gzip` |
| `git diff --check` | exit 0 (só avisos de CRLF→LF) |

Bate exatamente com a evidência do Engenheiro Frontend. Os 16 testes novos
somam-se aos 136 vitest anteriores (49+136 = 185 da HELP-01C); não houve
redução de cobertura.

## 1. Endpoints chamados vs. contrato

`accessRequest` prefixa `/v1/identity` em tudo que não é `invitePath`
(`access-api.js:19-31`). Confronto rota a rota:

| Ação na tela | Chamada real | Contrato | Corpo |
|---|---|---|---|
| Criar usuário (`CreateUser`, `AccessAdmin.jsx:491-517`) | `POST /v1/identity/users` | §193 | `{name, email, groups:[{groupId, companyId?}]}` |
| Desativar (`UserActions:543-546`) | `POST /v1/identity/users/{id}/deactivate` | §193 | `{version}` |
| Reativar | `POST /v1/identity/users/{id}/reactivate` | §193 | `{version}` |
| Reenviar convite (`:547-548`) | `POST /v1/identity/users/{id}/resend-invite` | §193 | sem corpo |
| Revogar sessões (`:549`) | `POST /v1/identity/users/{id}/revoke-sessions` | §193 | sem corpo |
| Arquivar grupo (`GroupActions:557-558`) | `POST /v1/identity/groups/{id}/archive` | §239 | `{version}` |
| Excluir grupo (`:559`) | `DELETE /v1/identity/groups/{id}` | §239 | `{version}` |
| Adicionar vínculo (`UserLinks:457-469`) | `PUT /v1/identity/users/{id}/groups/{gid}` | §193 | `{companyId}` |
| Remover vínculo (`:447-448`) | `DELETE /v1/identity/users/{id}/groups/{gid}` | §193 | sem corpo |

Conferi no backend: `UserAdminRoutes` (`internal/modules/identity/user_admin_http.go:28-37`)
monta exatamente esses padrões; `resend-invite` e `revoke-sessions` não leem
corpo/`version` (`:174-210`), e `DELETE` de grupo responde `204`
(`rbac_admin_http.go:602-619`) — o `access-api.js` agora trata `204` sem tentar
`json()` (`:29`), corrigindo o que quebraria a exclusão.

**Lacuna declarada, não bloqueante:** a tela não expõe `PATCH /v1/identity/users/{id}`
(renomear/editar status). O contrato prevê (§193) e o guia assume isso
explicitamente ("Pela API: a edição administrativa do nome de um usuário
continua disponível pelo contrato HTTP", `administracao-acessos-rbac.md:61`).
Se o critério de aceite da fatia exigir renomear pela tela, vira rework;
pela leitura do ADR §6 (item 2 fala dos endpoints, não de tela) e do guia,
trato como lacuna consciente e documentada.

## 2. `version` vigente e `409 VERSION_CONFLICT`

- `PATCH` de grupo envia `version: group.version` (`AccessAdmin.jsx:234-238`);
  desativar/reativar enviam `user.version` (`:543-546`); arquivar/excluir
  enviam `group.version` (`:557-559`). O `version` só habilita o botão quando é
  inteiro (`:543`, `:554`) — dado antigo não gera escrita inválida.
- No `409`, o `WriteForm` desabilita o `fieldset` e **não** permite reenviar
  (`:123`, `:89`); só libera após **Atualizar dados**, que invalida as queries e
  zera a chave de idempotência (`:130-134`). Em `VERSION_CONFLICT` a invalidação
  também é disparada no `catch` (`:114`). Não há sobrescrita silenciosa.
- Teste cobre: 409 desabilita Confirmar, Atualizar reabilita e não reenvia
  (`access-lifecycle.test.jsx:66-87`).

## 3. Idempotência

Toda escrita passa por `WriteForm`; a chave é gerada por `crypto.randomUUID()`
e reutilizada enquanto `[path, método, corpo]` não muda (`:92-94`), sendo zerada
após sucesso (`:107`) ou após o reload de conflito (`:132`). O `GET` não manda
o cabeçalho (`access-api.js:20`). O teste confirma cabeçalho presente em toda
escrita, corpo exato por ação (`:52-56`) e **mesma chave no retry** de 401/403
(`:82-86`). O backend já é idempotente por construção para PATCH/PUT/DELETE; a
criação usa a mesma tabela de `POST /groups` (contrato §90). Sem reparo.

## 4. `bootstrapToken` exibido uma vez

`CreateUser` e `resend` guardam o token só em estado local do componente
(`:493-496`, `:529-535`) e trocam a tela por `ActivationToken` (`:481-489`).
Não há `console.*`, `localStorage` nem gravação no cache de query (o resultado
do POST não é guardado; só há `invalidateQueries`). O teste confirma o valor na
criação e no reenvio e que ele **some do DOM ao fechar** (`:57-60`, `:97-104`),
e que `GET` não o recebe. O `Dial` de `DialogContent` tem botão fechar próprio.
Sem vazamento observado.

## 5. Subconjunto, `EMAIL_TAKEN`, `GROUP_ARCHIVED`, `INVITE_NOT_PENDING`

O frontend não tenta recalcular o subconjunto: ele oferece a ação e o servidor
é a barreira (`403 PERMISSION_ESCALATION`, contrato §32), mapeado para
"Você só pode conceder acessos que já possui" (`access-lifecycle.pt-BR.json`).
Os três 409 de domínio estão mapeados em `lifecycleError` (`:474-479`) e
cobertos por teste (`:126-149`). `GROUP_IN_USE`, `GROUP_PROTECTED` e
`VERSION_CONFLICT` também. A lista de grupos para vínculo/criação filtra
`archivedAt` (`:454`, `:508`), evitando oferecer grupo arquivado; se correr
uma corrida, o 409 do servidor aparece. OK.

## 6. 401/403/409 sem vazar dado

`accessError` devolve mensagem fixa por status (`access-api.js:33-39`) e o
parser de erro só guarda `status` e `code` (`:25-28`), nunca a mensagem crua.
O teste injeta `message: "texto interno"` no 409 e verifica que a tela mostra a
mensagem de domínio, não o texto do servidor (`:75-76`). Nenhum identificador
de outro tenant/empresa é exibido: `companyLabel` só distingue
"Empresa ativa"/"Todo o tenant"/"Outra empresa" (`:297-300`), sem expor UUID de
outra empresa.

## 7. Foco, teclado e Escape

`Modal` abre com foco no `[data-cancel]` (Cancelar) ou no primeiro campo
(`:152-160`); as ações destrutivas têm Cancelar explícito (`:536`). O teste
cobre, para as 6 ações, foco inicial em Cancelar, `Escape` fechando e foco
voltando ao gatilho (`:38-47`). O título do diálogo é `DialogTitle` e o
`aria-label` do gatilho é o texto da ação, então o diálogo tem nome acessível.

## 8. i18n nos 3 locales

As 42 chaves são idênticas em `access-lifecycle.pt-BR/pt-PT/es-419.json`
(conferi por script); pt-PT e es-419 são traduções reais, não cópias
("utilizador"/"usuario", "associação"/"asignación", "Endereço"/"correo"). O
`translator` cai no pt-BR quando o locale não tem arquivo (`:19-24`).
**Ressalva:** só o bloco novo está traduzido. Textos pré-existentes da mesma
tela (abas "Grupos"/"Usuários", "Buscar grupos", "Criar grupo", "Permissões do
grupo", "Novo usuário"/"Convidar usuário" legado, estados vazios) continuam em
pt-BR fixo. Não é regressão desta fatia, mas o critério "sem texto solto" vale
apenas para o conteúdo novo.

## 9. Testes

16 casos novos cobrem: as 6 ações (desativar, reativar, reenviar, revogar,
arquivar, excluir) com confirmação, rota, método, corpo e idempotência; criação
com grupo inicial; adicionar e remover vínculo; distinção 401/403/409; e os
conflitos `INVITE_NOT_PENDING`, `GROUP_ARCHIVED`, `GROUP_IN_USE`,
`EMAIL_TAKEN`. Não reduziu a suíte anterior. Lacuna pequena: o teste do
`VERSION_CONFLICT` prova que o botão reabilita, mas não prova que o **novo**
`version` é enviado no segundo envio (o mecanismo de re-render garante, mas não
está travado por teste).

## 10. Guia

`administracao-acessos-rbac.md` (v2, 2026-12-04) descreve o comportamento real:
criar/excluir/arquivar grupo, convidar, desativar/reativar, reenviar (token novo
invalida o anterior), revogar (sessões de curta duração expiram), vínculos
dentro do próprio acesso, grupo arquivado sem novo vínculo/permissão. Coerente
com a tela. **Ressalva:** a tabela de Erros do guia (linhas 74-79) só lista
401/403/409 genéricos, enquanto a tela mostra mensagens específicas para
`VERSION_CONFLICT`, `EMAIL_TAKEN`, `GROUP_ARCHIVED`, `INVITE_NOT_PENDING`,
`GROUP_IN_USE`, `PERMISSION_ESCALATION` e `GROUP_PROTECTED`.

## Achados

Nenhum bloqueante.

1. **MÉDIO — duas portas de criação de usuário.** Para `owner`/`admin` a tela
   mostra "Criar usuário" (`identity.user:write`, com subconjunto) **e** o
   convite legado "Novo usuário" (`canInvite` checa `identity:write`, que a
   semente de papéis inclui em `effectivePermissions`). O fluxo legado não
   aplica a regra de subconjunto — é a decisão pendente de Ronaldo registrada
   no contrato (§"Fora de escopo"). Não é regressão (o botão já existia), mas
   o guia agora expõe dois caminhos com garantias diferentes; convém decidir se
   o legado fica visível nesta tela.
2. **BAIXO — tabela de Erros do guia mais grossa que a tela** (item 10).
   Atualizar a tabela ou apontar as mensagens específicas.
3. **BAIXO — `RESERVED_GROUP`/`GROUP_CODE_TAKEN` sem tradução específica.**
   Caem em 403/409 genéricos; `RESERVED_GROUP` exibe "Acesso negado", que induz
   a erro (não é falta de permissão, é código reservado). Caso de borda.
4. **BAIXO — i18n parcial** (item 8): só o bloco novo está nos 3 idiomas.
5. **INFO — orçamento sem folga.** `home-app` em 40.0/40.0 (0 de folga) já
   vinha da HELP-01C aprovada; esta fatia **não** alterou `budgets.json` (a
   única mudança ali é a entrada `"ajuda"`, da ajuda). Nenhum teto foi elevado.
6. **INFO — teste de versão pós-conflito** (item 9).

Não corrigi código, conforme pedido.

## Como verificar

```powershell
cd D:\dev\amparius-rbac-02b\web\staging\app
npm test                                   # 49 node:test + 152 vitest
npx vitest run tests/access-lifecycle.test.jsx   # 16 PASS
node build.mjs                             # Gate de bundle: OK
node ../../../scripts/help/build.mjs --check     # HELP_OK
cd D:\dev\amparius-rbac-02b; git diff --check     # exit 0
```

Conferência manual: `AccessAdmin.jsx:474-561` (erros, token, criação,
confirmações) e `access-api.js:19-31` (erro/204); `UserAdminRoutes` e
`deleteGroup` no backend para os corpos.

## Não verificado

- Integração real com backend/banco: os testes usam `fetch` simulado; não subi
  Go + Postgres para exercitar as rotas de verdade.
- Navegador/E2E na homologação, leitor de tela e navegação só por teclado além
  do que o teste cobre (Escape/foco inicial).
- Envio do novo `version` após o reload de conflito (item 9).
- A execução real do pipeline de CI.
