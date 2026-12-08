# Parecer QA — pacote de corte único do Caddy em hml (detalhe de usuário)

- **Repo:** `D:\dev\amparius`. Branch `ops/caddy-align-hml`, commit `9f06964`
  (merge de `main` `3525462` em `12563b9`). Pacote de corte único — **nada
  foi aplicado na VPS**. Só leitura, sem alterar a VPS, sem merge, sem commit
  meu.
- **Escopo:** `deploy/staging/Caddyfile` (upstream `18080→18082`, ramo GET de
  `@rbac_admin` passa a liberar `users/{uuid}` nu, mantendo
  `users/{uuid}/groups`); teste
  `web/control-plane/tests/caddy-rbac-allowlist.test.mjs`; plano
  `docs/operations/hml-caddy-cutover-plano-2026-12-08.md`; rascunho
  `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`. Parecer anterior de
  referência: `docs/qa/ops-caddy-align-hml-549e5c6-parecer.md` (aprovado com
  ressalvas, 4 condições listadas na seção 4 daquele parecer).

## Veredito: APROVADO COM RESSALVAS — correções exigidas antes do corte (ver seção final)

## 1. Diff do Caddyfile — só o alegado

Toda ocorrência de `reverse_proxy 127.0.0.1:18080` passou a `127.0.0.1:18082`
(confirmado por grep: só `18082` sobra no arquivo final). `@rbac_admin`, ramo
GET, mudou de `users(/[uuid]/groups)?)` para `users(/[uuid](/groups)?)?)` —
soma o `GET /v1/identity/users/{id}` nu, preservando `users/{id}/groups`;
nenhuma mudança no POST (`reset-password` já estava desde `549e5c6`) nem em
PUT/PATCH/DELETE. Confirmei por `git show 9f06964:deploy/staging/Caddyfile`
que não há `recovery`, `invite` nem `_dev` em lugar nenhum do arquivo final, e
`@dslash` (bloqueio de `//`) está intocado.

## 2. Nenhuma rota aberta além do detalhe GET — confirmado

Reexecutei `node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs`:
**24/24 PASS**, reproduzindo exatamente o relatado no plano. O teste cobre,
uma a uma, as combinações que o briefing pede: `PUT`/`DELETE` em
`users/{id}` **fechados**, `PATCH users/{id}/groups` fechado, UUID inválido
(`not-a-uuid`) fechado, `GET users/{id}/reset-password` fechado, `recovery/*`
fechado (duas rotas + teste dedicado "`recovery/* nao esta liberada`"),
`auth/invite` fechado, `/_dev/` fechado. Upstream único `127.0.0.1:18082`
confirmado por teste próprio (`upstream unico e porta vigente 18082`). Somado
à leitura manual do item 1, está provado: nenhuma rota nova abriu além do
`GET /v1/identity/users/{id}`.

## 3. Reprodução independente dos dois hashes do plano — confirmado

Computei eu mesmo, sem confiar no texto do plano:

```
$ sha256sum deploy/staging/Caddyfile
02c7b3e1b6e1b82afbabe921c9dd6ab0628dfed5f634510cf700e2dbfe67625c  deploy/staging/Caddyfile
```
— bate exatamente com o hash do repositório citado no plano (`02c7b3e1…7625c`).

```
$ sed 's/18082/18083/g' deploy/staging/Caddyfile | sha256sum
15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59  -
```
— bate exatamente com o "hash renderizado com 18083" que o plano promete
verificar no passo 4 do corte (`15488042…df59`).

```
$ git show 9f06964:deploy/staging/Caddyfile | sha256sum
dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0  -
```
— difere do hash do working tree; é só CRLF (working tree) vs. LF (blob do
Git), o mesmo padrão já documentado no parecer anterior desta branch — não é
sinal de problema, é esperado em checkout Windows com `core.autocrlf`. O
plano e o teste do CI usam o hash do arquivo tal como seria lido no disco da
VPS (não o blob Git), então o hash relevante para o corte é o do working
tree, que bateu.

**Conclusão:** o método de verificação de hash do plano (comparar o arquivo
renderizado por `sed` com um hash pré-calculado) é reproduzível e correto —
confere exatamente como descrito.

## 4. Revisão do plano de corte (`docs/operations/hml-caddy-cutover-plano-2026-12-08.md`)

- **Ordem API → Caddy → web:** confere com o documento (passos 3, 4, 5). A
  API antiga continua de pé até a sonda pós-Caddy confirmar — não há corte
  "big bang" sem fallback imediato.
- **Sondas antes/depois:** o plano define sondas específicas e
  **assimétricas de propósito** — antes, `GET /v1/identity/users/{uuid}`
  deve dar **404** (rota ainda fechada); depois, deve dar **401** (rota
  abriu, mas exige sessão). Isso é uma boa prova negativa de que o corte de
  fato mudou o comportamento da borda, não só confiança por inspeção de
  arquivo.
- **Rollback:** o plano cobre exatamente os três itens exigidos —
  `Caddyfile.previous` + restart, API antiga mantida (nunca para antes de
  confirmar a nova), `app.previous` para o web. Script `cutover.sh rollback`
  citado, não lido por mim (fica na VPS, fora do repositório versionado).
  **Ressalva:** o próprio plano registra que "o ensaio do rollback... fica
  para a janela" — ou seja, o restart-rollback **ainda não foi ensaiado**,
  só desenhado. Isso deveria ser tratado como item bloqueante de verificação
  antes da janela de corte, não como aviso de risco aceito.
- **Colisão de porta 18083:** o plano reconhece a dependência de ler
  `ss -ltn`/`docker ps` no momento do corte para confirmar que 18083 está
  realmente livre, recalculando o hash se não estiver — correto como
  processo, mas depende de disciplina manual na execução; não tenho acesso
  ao `cutover.sh` para confirmar se há guard automático contra porta
  ocupada ou hash divergente (ver NEEDS EVIDENCE).
- **`sed` de substituição de porta e reprodutibilidade do hash:** confirmado
  na seção 3 — reproduzi os dois hashes de forma independente e bateram.

## 5. As 4 condições do parecer anterior (`549e5c6`) — confirmo item por item

1. **Porta vigente:** o plano agora **lê** a porta no passo 1 (`docker ps`,
   `ss -ltn`) antes de qualquer corte, em vez de assumir um valor fixo —
   condição atendida *como processo*. Não está (nem poderia estar, antes da
   execução) comprovada *como resultado*, porque o corte ainda não rodou.
2. **Hash pós-corte:** o plano compara o hash do arquivo montado após o
   corte contra o hash esperado e registra no manifesto (passo 4) —
   condição atendida como processo; resultado pendente da execução real.
3. **Rollback:** `Caddyfile.previous` + restart + manter API antiga +
   `app.previous` — todos presentes no plano. Condição atendida no desenho;
   ensaio real ainda não feito (ressalva da seção 4).
4. **ADR de porta estável:** rascunho existe
   (`docs/adr/0061-rascunho-porta-estavel-upstream-api.md`) — condição
   atendida como entrega, decisão ainda pendente de aprovação (ver seção 6).

Nas quatro, o desenho do plano responde à condição; nenhuma delas tem
**resultado de execução real** comprovado ainda, porque nada foi aplicado —
isso é esperado e consistente com "pacote preparado, não executado".

## 6. Verificação do upstream 18082 — só via relatório de CI/CD, sem acessar a VPS

Procurei um relatório de CI/CD (pipeline de deploy, não o `ci.yml` de
testes) que ateste qual porta está ativa agora na VPS. **Não encontrei**:
`.github/workflows/ci.yml` é só o gate de testes/build (não toca a VPS,
conforme a decisão do Ronaldo de 06/12 — CI não é gate aqui e também não é
pipeline de deploy); `gh run list` mostra só execuções desse mesmo workflow
de CI, nenhuma de deploy. A única evidência de que `18082` é a porta vigente
é a leitura manual por SSH registrada em
`docs/operations/hml-caddy-alinhamento-2026-12-08.md`, **feita numa sessão
anterior e explicitamente marcada ali como "risco aberto"/não reconfirmada**
("A 18082 só está comprovada como a porta da API vigente na leitura
anterior. Como a identidade não ficou provada, fica como risco aberto").

**Não consegui cumprir o item do briefing de confirmar 18082 só pelo
relatório do CI/CD, porque esse relatório não existe no pipeline atual** —
não há CI/CD de deploy que registre a porta ativa. Ver NEEDS EVIDENCE.

## 7. Numeração do ADR 0061

Verifiquei `docs/adr/` por completo (lista de 0001 a 0061). **Não encontrei
nenhum ADR de recuperação de senha por e-mail** — nem com o número 0061, nem
com outro número, nem em rascunho em outro arquivo. As únicas ocorrências de
"0059"/"0061" fora do ADR em questão são migrations de banco do módulo
financeiro (`migrations/0059_finance_charge_rule_settlement.sql`,
`migrations/0061_finance_cash_flow_setting_bank_company.sql`), sem relação
com e-mail de recuperação nem com ADR.

- Hoje `docs/adr/0061-rascunho-porta-estavel-upstream-api.md` é o **único**
  uso do número 0061 em `docs/adr/` — não há colisão real no estado atual do
  repositório.
- Observação: a sequência de ADRs salta de `0058` para `0060` (não existe
  `0059-*.md` em `docs/adr/`) — um número ficou livre, sem explicação
  registrada em `docs/adr/` ou em qualquer doc que eu tenha encontrado.
- **Não encontrei evidência de que "0061 já foi reservado para o ADR de
  e-mail de recuperação"**, como o briefing presume — isso pode ter sido
  reservado verbalmente ou em outro canal (Trello, conversa) que eu não
  tenho como ler. Fica como pergunta ao Líder, não como fato que eu possa
  confirmar ou negar pela árvore de arquivos.

## Correções exigidas antes do corte

1. **Ensaiar o rollback de fato** (restart com `Caddyfile.previous`) antes
   da janela de produção, não só durante ela — reduz o risco de descobrir um
   problema no mecanismo de rollback no momento em que ele é mais
   necessário.
2. Confirmar manualmente, com acesso direto à VPS no momento do corte
   (porque não há relatório de CI/CD de deploy), que a porta realmente
   vigente é `18082` antes de aplicar o Caddyfile — o plano já prevê isso no
   passo 1; esta é uma confirmação de que esse passo **não pode ser pulado
   nem tratado como formalidade**, dado que a última leitura conhecida está
   marcada como não reconfirmada.
3. Resolver a numeração do ADR 0061 com o Líder antes de aprová-lo como
   decisão definitiva (hoje não há colisão documentada, mas o briefing
   presume uma reserva que não encontrei).

## NEEDS EVIDENCE (para @Líder Amparius)

- Não existe, no pipeline de CI/CD atual deste repositório, nenhum
  relatório de deploy que ateste qual porta está ativa na VPS — só a
  leitura manual por SSH de uma sessão anterior, já marcada como não
  reconfirmada. Preciso saber se existe algum outro relatório de CI/CD (de
  outro sistema, não versionado aqui) que eu deveria consultar, ou se a
  confirmação da porta vigente depende necessariamente de acesso direto à
  VPS no momento do corte — nesse caso, recomendo tratar o passo 1 do plano
  (`docker ps`/`ss -ltn`) como bloqueante, não informativo.
- Não encontrei, em `docs/adr/` nem em outro documento do repositório,
  nenhum ADR de recuperação de senha por e-mail reservando o número 0061.
  Preciso de confirmação do Líder se essa reserva existe em outro lugar
  (ex.: Trello, conversa com o Ronaldo) — se existir, recomendo renumerar o
  rascunho atual para o número livre mais baixo não reservado (hoje seria
  `0059`, que está livre em `docs/adr/` sem explicação registrada — só
  recomendo esse valor se o Líder confirmar que `0059` também não está
  reservado para outra coisa).
- Não tive acesso ao script `cutover.sh` (fica na VPS, não neste
  repositório) — não posso confirmar se ele tem guard automático contra
  porta 18083 ocupada ou hash renderizado divergente, ou se isso depende só
  de disciplina manual no momento do corte.

## Evidência reexecutada nesta rodada

```
node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs
 -> tests 24, pass 24, fail 0

docker run --rm -v ".../deploy/staging/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2-alpine \
  caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
 -> Valid configuration

sha256sum deploy/staging/Caddyfile
 -> 02c7b3e1...7625c (bate com o hash do repo citado no plano)

sed 's/18082/18083/g' deploy/staging/Caddyfile | sha256sum
 -> 15488042...df59 (bate com o hash renderizado esperado no plano)
```

## Não verificado por mim

- Conteúdo do script `cutover.sh` (vive na VPS, fora deste repositório).
- Ensaio real do rollback (restart com `previous`) — o plano o deixa para a
  janela de execução.
- Porta efetivamente vigente na VPS neste momento (nenhum relatório de
  CI/CD a confirma; última leitura por SSH está marcada como não
  reconfirmada).
- Renderização real em navegador/hml dos três componentes (API, Caddy, web)
  após o corte — fica para o Testador, conforme já estabelecido nas
  revisões anteriores desta fatia.
