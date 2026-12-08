# Parecer QA — detalhe do usuário reabre sempre revalidando

- **Repo:** worktree `D:\dev\amparius-web-detail-refresh`. Branch
  `feat/web-detail-refresh`, commit **`4bead2e`** (merge `2826d81`, que traz
  `origin/main` `550bd8e`). Base funcional `31889ff` (es-419 aprovado). Cartão
  Trello `pAUy6SPQ`. Branch publicada (`origin/feat/web-detail-refresh` =
  `4bead2e`). Só leitura, sem commit meu, sem merge, sem deploy.
- **Escopo real do commit** (`git show --stat 4bead2e`): 2 arquivos,
  +43/−1 — `web/staging/app/src/modules/configuracoes/AccessAdmin.jsx` (+10/−1)
  e `web/staging/app/tests/access-admin.test.jsx` (+34). Os documentos que
  aparecem em `31889ff..4bead2e` (`docs/operations/hml-detalhe-es-419-31889ff.md`,
  `docs/qa/hml-reteste-detalhe-es-419-2026-12-08.md`,
  `docs/qa/web-detail-es-419-31889ff-parecer.md`) vêm do merge de `main`
  (`550bd8e`), não foram escritos neste commit. `git diff --check` limpo.

## Veredito: APROVADO COM RESSALVAS

A entrega cumpre o cartão e está comprovada localmente; nada bloqueia
publicação em hml. As ressalvas são de comportamento em casos de borda
(reabertura muito rápida e falha de revalidação com cache na tela) e de
cobertura, descritas em §6.

## 1. O que o código faz e por que está correto

`UserDetail` (`AccessAdmin.jsx:334-345`) troca `useRead(...)` por
`useQuery({ ...readOptions(model, "/users/"+part(user.id)), staleTime: 0,
refetchOnMount: "always" })`:

- **Chave preservada:** `readOptions` continua devolvendo
  `queryKey: [...model.key, path]` (`:59-65`); `model.key` é
  `["identity.access", tenantId, userId, companyId]` (`:29`). Portanto a chave
  do detalhe continua com tenant + usuário da sessão + empresa **e** o id do
  usuário consultado. O isolamento exigido pelo ADR 0052 (decisão 5) está
  intacto — o diff não toca `queryKey`, `queryFn`, `enabled` nem
  `tenant/query.js`.
- **`staleTime: 0`** elimina o padrão de 30 s do client
  (`tenant/query.js:defaultOptions.queries.staleTime = 30_000`), que era a
  causa do defeito: reabrir dentro de 30 s mostrava o cache sem ir ao servidor.
- **`refetchOnMount: "always"`** força a busca a cada montagem, mesmo que
  houvesse outro observador deixando o dado "fresco" — cobre o caso de o dado
  ter sido considerado fresco por outra via.
- **Sem "Carregando…" com cache:** com dado em cache, `isPending` é `false`
  (só é `true` quando não há dado algum), então o modal já abre com o conteúdo
  antigo; `isFetching` não é usado na renderização. A resposta nova entra
  quando chega, substituindo o conteúdo.
- **`isPending`/`isError`/404/403 inalterados** (`:346-358`): a lógica de erro
  (404 com "Recarregar a lista", 403/erro com "Tentar novamente") não foi
  tocada.
- **Invalidação em mutação preservada:** `WriteForm` invalida
  `{ queryKey: model.key }` (`:114`, `:118`, `:136`), que é prefixo — alcança
  a chave do detalhe mesmo com o `path` no fim.

## 2. Teste novo — o que ele prova de fato

Teste "revalida ao reabrir, mantém o cache na tela e aplica a resposta nova"
(`tests/access-admin.test.jsx`, +34): abre o detalhe (1º GET 200 com
"Pessoa Exemplo"), fecha com Escape, reabre e — com o 2º GET ainda pendente —
afirma que "Pessoa Exemplo" está visível e que **não** aparece "Carregando
detalhes…"; espera `detailCalls === 2`; só então libera a resposta e exige
"Pessoa Atualizada" visível e "Pessoa Exemplo" ausente. Ou seja, prova os três
critérios do cartão numa única execução: 2º GET, cache visível durante a
revalidação e troca para o dado novo.

**Prova de que o teste pega a regressão (mutação, arquivos restaurados; árvore
limpa, `git status` vazio):**

- Voltando `UserDetail` para `useRead(...)` (sem `staleTime 0` e sem
  `refetchOnMount`) → o teste **falha** (nunca chega a `detailCalls === 2`).
- Removendo só `staleTime: 0`, mantendo `refetchOnMount: "always"` → **passa**.
- Removendo só `refetchOnMount: "always"`, mantendo `staleTime: 0` → **passa**.

Conclusão: as duas opções são redundantes entre si (cada uma basta); manter as
duas não é defeito — documenta a intenção — mas também não acrescenta garantia
além da primeira. Registro como observação, não como ressalva.

## 3. Reabertura muito rápida (item "não provado" do autor)

Medi em teste descartável (não commitado, removido depois): abrir, dar Escape
**antes** de a 1ª resposta chegar e reabrir dispara um **2º GET** — a 1ª
requisição é cancelada, não reaproveitada. A explicação está no
`@tanstack/query-core` instalado (5.108.4): ao sair o **último observador** da
query (`DialogContent` desmonta ao fechar), `removeObserver` **cancela a busca
em voo** quando o `signal` foi consumido; a nova montagem então começa outra
busca. Não são duas respostas concorrentes servidas ao mesmo tempo de forma
intencional — é a 1ª abortada + a 2ª nova.

Impacto: baixo. É `GET` idempotente, escopado por RLS/tenant, e o cenário exige
fechar e reabrir antes de a resposta chegar. Não há risco de dado errado nem
de cache cruzado. Se o Líder quiser eliminar até esse request extra, a saída é
manter o conteúdo do diálogo montado (Radix `forceMount`/`hidden`) em vez de
desmontar — mudança maior, fora do escopo deste cartão.

## 4. Contrato, PRD e ADRs

- **Contrato `docs/contracts/identity-rbac-admin-v1.md` §`GET /v1/identity/users/{userId}`**:
  a rota, os campos e os erros (404 `USER_NOT_FOUND` unificado,
  401/403, `identity.user:read`) não mudam — a alteração é 100% de client.
  O trecho "Não há espera de cache" do contrato é sobre `permission_version`
  (efeito imediato de permissão), não sobre o cache do client; não conflita.
- **ADR 0052 (cache por tenant):** exige `tenant_id` + `user_id` na `queryKey`
  e limpeza na troca/logout; ambos preservados. Nenhuma decisão do ADR é
  contrariada por `staleTime` por consulta.
- **PRD:** não há requisito de frescor do detalhe no client; o cartão `pAUy6SPQ`
  é a fonte do requisito e está refletido no código e no comentário (`:337-340`).
- **Mudança estrutural?** Não. Sem ADR novo, sem migração, sem contrato novo,
  sem dependência nova.

## 5. Testes e gates reexecutados (local, sem CI)

- `npx vitest run tests/access-admin.test.jsx` → **37/37** (15,9 s).
- `npm test` (check-ui-imports + node --test + vitest) → node **52/52**,
  vitest **18 arquivos / 204/204**, exit 0.
- `npm run build` → **Gate de bundle: OK** — `app 29.4/30.0`,
  `home-app 39.7/40.0`, `ativacao 31.5/33.0`, `ajuda 3.8/6.0`,
  `financeiro 87.0/90.0`, CSS 8.9/11.0 KB.
- `AccessAdmin-KG4UX4E6.js` 29,6 KB — igual ao relatado pelo Frontend.
- CSP: `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`
  (`@radix-ui/react-select@2.4.1`) — mesmo hash dos builds anteriores; diff sem
  dependência/estilo novo.
- `npm run help:check` → **HELP_OK: 31 páginas, índice 3920 bytes gzip,
  desktop validado pelo manifesto**.

Bate com o relato do autor (37 / 204+52 / gate OK / 29,6 KB / HELP_OK 31).

## 6. Lacunas e ressalvas (nenhuma bloqueia publicar)

1. **Falha de revalidação com cache na tela mostra erro, não o dado antigo.**
   Como `retry: 0` é o padrão do client, se o 2º GET falhar (rede, 403 por
   `PERMISSION_VERSION_MISMATCH`, 5xx) o modal troca o conteúdo em cache pelo
   bloco de erro. Antes, dentro dos 30 s não havia requisição e o usuário
   continuava vendo o dado. É comportamento defensável (mostra que o dado não
   pôde ser confirmado), mas é uma mudança de UX que o cartão não pediu e não
   está testada. Sugestão: mostrar o dado com um aviso "não foi possível
   atualizar" ou confirmar com o produto que o erro seco é o desejado.
2. **Reabertura rápida gera 1 request extra** (abortado + novo) — medido em
   §3; baixo impacto, sem risco de dado.
3. **Cobertura:** não há teste para 404/403 **com cache presente** (a
   revalidação falhando depois de uma abertura bem-sucedida), nem para "outro
   administrador mudou o nome/status/grupos enquanto o modal estava fechado" no
   nível de teste (o teste novo cobre a troca de nome no 2º GET, que é o mesmo
   mecanismo). Também não há teste de que abrir A, fechar e abrir B não
   reaproveita dado (a chave por id garante, mas não está automatizado).
4. **Escopo de frescor:** a revalidação acontece **ao reabrir**; com o modal
   aberto, uma mudança externa não aparece (não há polling/refresh). É o
   comportamento pedido; registro para não virar expectativa errada.
5. **Redundância** `staleTime: 0` + `refetchOnMount: "always"` (§2) — sem ação.

## 7. Não provado (Testador em hml)

- Em navegador real: reabrir o detalhe gera **um GET por abertura**, 200,
  sem reload e sem "Carregando…" com cache (medir a rede).
- Que o dado atualizado de outro administrador aparece ao reabrir (editar o
  nome em outra sessão/usuário e reabrir).
- Regressão do es-419 aprovado em `31889ff`: lista/filtro/detalhe e o botão
  "Cerrar" continuam iguais após esta mudança.
- Comportamento em falha de revalidação (item 6.1) — se o produto decidir que
  deve mostrar erro, provar a mensagem; se decidir mostrar dado + aviso, nova
  fatia.
- Custo percebido: tempo de abertura com cache e com rede lenta.

## 8. Publicação

Pode ser publicado em hml via CI/CD. Gate local verde, branch publicada, sem
migração, sem contrato de API novo, sem dependência nova e sem mudança de
build além do bundle normal. A CI do GitHub não é gate deste repositório
(decisão do Ronaldo, 06/12/2026) — cito apenas que o commit está no remoto.
Pendência antes de fechar o cartão: reteste do Testador em hml (item 7).
