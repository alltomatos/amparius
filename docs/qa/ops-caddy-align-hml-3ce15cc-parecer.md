# Parecer QA — guardas do corte, ensaio de rollback e ADR 0061 (resposta às ressalvas)

- **Repo:** `D:\dev\amparius`. Branch `ops/caddy-align-hml`, commit `3ce15cc`
  (sobre `9f06964`, já revisado em
  `docs/qa/ops-caddy-align-hml-9f06964-parecer.md`). Worktree temporário
  `D:\dev\amparius-3ce15cc` (removido ao final). Só leitura, sem alterar a
  VPS, sem merge, sem commit meu.
- **Escopo (confirmado por `git diff --stat 9f06964 3ce15cc`):**
  `deploy/staging/scripts/caddy-cutover.sh` (novo, +34),
  `docs/adr/0061-rascunho-porta-estavel-upstream-api.md` (+2),
  `docs/operations/hml-caddy-cutover-plano-2026-12-08.md` (+10/-2),
  `web/control-plane/tests/caddy-cutover-guards.test.mjs` (novo, +49). 4
  arquivos, nada fora disso.

## Veredito: APROVADO COM RESSALVAS para o corte API→Caddy→web — ainda bloqueia o `apply`

Dois dos três pontos das minhas ressalvas anteriores foram resolvidos nesta
rodada (guardas do `cutover.sh` e numeração do ADR). O terceiro — ensaio real
do rollback — **ainda não foi provado na forma exigida pelo próprio plano** e
continua bloqueando o `apply` do corte.

## 1. Guardas do `caddy-cutover.sh` (item 3 do briefing anterior) — resolvido

Li o script por completo (34 linhas). Modos `check|apply|rollback`:

- **Guarda 1** (`ss -ltn`): aborta (`exit 2`, sem tocar Caddy/edge) se a porta
  vigente (`CUR_PORT`) não estiver escutando em `127.0.0.1`, ou se a porta
  nova (`NEW_PORT`) já estiver ocupada em qualquer interface.
- **Guarda 2**: aborta se o hash SHA-256 do arquivo ativo divergir de
  `EXPECTED_ACTIVE_SHA`.
- **Guarda 3**: renderiza `NEXT_SRC` trocando `CUR_PORT→NEW_PORT` via `sed` e
  aborta se o hash do resultado divergir de `EXPECTED_RENDERED_SHA` — mesma
  técnica que eu já tinha reproduzido manualmente na revisão anterior
  (`sed 's/18082/18083/g' | sha256sum`), agora automatizada dentro do próprio
  script de corte.
- Em `check`, só valida (não altera nada). Em `apply`, só segue às guardas
  acima: copia o ativo para `PREVIOUS`, grava o renderizado em `ACTIVE`,
  reinicia a borda. Em `rollback`, restaura `PREVIOUS` sobre `ACTIVE` e
  reinicia, abortando se `PREVIOUS` não existir.

Reexecutei `node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs
web/control-plane/tests/caddy-cutover-guards.test.mjs`: **30/30 PASS** (24
allowlist + 6 guardas), batendo com o declarado. Os 6 testes novos cobrem
exatamente os cenários que o briefing pede: guardas passam com 18082
ouvindo/18083 livre; aborta se 18083 ocupada **sem tocar no Caddy** (arquivo
ativo e log de restart inalterados); aborta se o hash do ativo diverge, sem
tocar; aborta se o hash renderizado diverge; aborta se a porta vigente não
escuta; e o caminho feliz (`apply`) de fato troca a porta no arquivo e chama
o restart. `caddy validate` do Caddyfile do commit, reexecutado com
`caddy:2-alpine`: `Valid configuration`.

**Lacuna observada, não bloqueante:** o modo `rollback` do script não tem
teste automatizado próprio (nem o caminho feliz, nem o `die` por
`PREVIOUS` ausente) — os 6 testes cobrem `check` e `apply`, nenhum cobre
`rollback` isoladamente. Baixo risco (a lógica do modo é 2 linhas simples),
mas registra como gap de cobertura.

## 2. Ensaio de rollback bloqueante no plano (item 1 do briefing anterior) — parcialmente resolvido, ainda não prova o cenário exigido

O plano agora tem uma seção "Ensaio do rollback (BLOQUEANTE antes do
`apply`)" com critério de aceite explícito (sondas 200, hash do ativo igual
ao original, tempo de queda registrado) e afirma, no próprio texto,
"**Ainda NÃO ensaiado**".

A evidência declarada pelo CI/CD é: **restart único da borda com o Caddyfile
ativo inalterado** — hash `f2236784…7ee4` idêntico antes/`Previous`/depois,
restart em 0,73 s, `/healthz` 200 em 1,84 s, sondas hml/manager iguais antes
e depois.

**Isso prova que o mecanismo de restart é rápido e não corrompe o arquivo**,
mas **não é o ensaio que o próprio plano exige como critério de aceite**: o
plano pede restaurar `previous` *depois de o ativo já ter sido trocado* (o
cenário real de uma falha de sonda pós-corte), não reiniciar com o arquivo
já correto parado no lugar. Reiniciar sem trocar nada antes não exercita
nenhuma das três guardas do script nem o branch `rollback` do
`caddy-cutover.sh` (que ainda nem foi copiado para a VPS, conforme o próprio
relato). O CI/CD já reconhece isso explicitamente em "Não provado:
restauração a partir de Caddyfile já trocado e o modo rollback do
`cutover.sh` na VPS" — concordo com essa autoavaliação.

**Continua bloqueando o `apply`,** pelo próprio critério de aceite que o
plano definiu: sem o rollback real (trocar o ativo para um conteúdo
diferente, rodar `cutover.sh rollback`, confirmar que volta ao hash original
e que as sondas voltam a 200) ensaiado e registrado, a condição 3 ("Rollback")
das 4 condições do parecer original não está provada como resultado, só como
desenho — o mesmo status que eu já tinha reportado no parecer de `9f06964`.

## 3. Reconfirmação de porta na hora do corte (item 2 do briefing anterior) — endereçado como processo

O passo 1 do plano agora é explicitamente "(BLOQUEANTE)": reconfirmar com
`ss -ltn` a porta vigente e a nova antes de qualquer coisa, parando sem
tocar no Caddy se divergir — exatamente a correção que eu tinha pedido
("este passo não pode ser pulado nem tratado como formalidade"). Isso é uma
mudança de texto do plano, correta e suficiente como processo; a prova de
resultado só existe no momento real do corte (ainda não ocorrido).

## 4. ADR 0061 — numeração (item 4 do briefing anterior / minha NEEDS EVIDENCE 2) — resolvido

O ADR agora registra: "o último ADR é o 0060 e o 0059 está vago; o 0061 está
livre. Não existe reserva do 0061 para outro tema no repositório (qualquer
menção a reserva veio só de conversa e não vale)." Isso bate exatamente com o
que eu mesmo tinha apurado na revisão anterior (varri `docs/adr/` por
completo e não achei nenhum ADR de recuperação de e-mail, nem reserva
registrada) — minha NEEDS EVIDENCE 2 está respondida e confirmo que não há
colisão. Sem objeção à numeração 0061 para este ADR.

## 5. Evidência reexecutada por mim nesta rodada

```
node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs \
             web/control-plane/tests/caddy-cutover-guards.test.mjs
 -> tests 30, pass 30, fail 0

docker run --rm -v ".../deploy/staging/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2-alpine \
  caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
 -> Valid configuration
```

Bate com os "30/30 testes locais... caddy validate OK" declarados pelo
CI/CD — reproduzido de forma independente, não só aceito por relato.

## O que ainda bloqueia o `apply`

1. **Ensaio real do rollback** (restaurar `previous` depois de o ativo já
   estar trocado, via `cutover.sh rollback`, com o critério de aceite do
   próprio plano) — não feito; o ensaio já realizado (restart com arquivo
   inalterado) não substitui esse teste.
2. **`cutover.sh` ainda não copiado para a VPS** — pré-requisito óbvio para
   o item 1 e para o próprio `apply`.
3. Reconfirmação bloqueante de `ss -ltn` (18082 escutando / 18083 livre) —
   não é um bloqueio de código, é o próprio passo 1 do plano que só se prova
   no momento do corte; registro aqui só para deixar explícito que, sem essa
   leitura ao vivo, o `apply` não deve rodar (consistente com o texto atual
   do plano).

Não há mais bloqueio de código, teste ou numeração de ADR — os itens
restantes são de execução na VPS, não de revisão do pacote versionado.

## Não verificado por mim

- Execução real de qualquer modo do `caddy-cutover.sh` fora do ambiente de
  teste simulado (`node --test`) — não tenho acesso à VPS.
- O ensaio de rollback a partir de um Caddyfile efetivamente trocado.
- Cobertura automatizada do modo `rollback` do script (gap registrado na
  seção 1, não bloqueante).
