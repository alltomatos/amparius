# Parecer QA — corte do Caddy em hml (`0d6cdd7` + `552e1cb`): ensaio do rollback, guardas e veredito de `apply`

- **Repo:** `D:\dev\amparius`. Branch `ops/caddy-align-hml`, HEAD `552e1cb`
  (sobre `0264684`, sobre `0d6cdd7`, sobre `3ce15cc`). `origin/main` = `3525462`.
- **Escopo revisado:** `deploy/staging/Caddyfile`, `deploy/staging/scripts/caddy-cutover.sh`
  (novo, 35 linhas), `web/control-plane/tests/caddy-cutover-guards.test.mjs` (9 testes),
  `web/control-plane/tests/caddy-rbac-allowlist.test.mjs` (24 testes),
  `docs/operations/hml-caddy-cutover-plano-2026-12-08.md`,
  `docs/operations/hml-caddy-alinhamento-2026-12-08.md`,
  `docs/adr/0061-rascunho-porta-estavel-upstream-api.md`.
- **Limites cumpridos:** nada aplicado na VPS, sem merge, sem push, sem commit.
  Só leitura local e `docker run` descartável.

## Veredito: `apply` AUTORIZADO — com 3 condições bloqueantes na janela e 2 correções de texto obrigatórias antes de começar

O bloqueio que eu mesmo registrei no parecer do `3ce15cc` está **resolvido com
prova de resultado**, não com promessa:

1. **Ensaio real do rollback a partir de arquivo já trocado** — cumprido. O
   `apply` com `CUR_PORT=NEW_PORT=18082` gravou no ativo `dae2a93f…63c0`
   (conteúdo diferente do `f2236784…7ee4` que estava lá), a sonda
   `GET /v1/identity/users/{uuid}` foi de **404 → 405**, e o `rollback`
   devolveu o ativo a `f2236784…7ee4` com a sonda de volta a **404**. É
   exatamente o cenário "aplicar sobre arquivo trocado e restaurar", com o
   hash final igual ao inicial e as sondas de hml e manager em 200.
2. **`cutover.sh` na VPS** — comprovado de forma verificável: o SHA-256
   declarado do arquivo em
   `/opt/amparius-staging-releases/detalhe-usuario-3525462/cutover.sh`
   (`71749574…62057`) é **byte-idêntico** ao blob do commit `0d6cdd7`
   (conferi localmente, seção 3.1). Não é "está lá", é "é o revisado".

Não sobra bloqueio de código, de teste ou de desenho. As condições abaixo são
de execução (só se provam no momento do corte) e de correção de texto que hoje
**contradiz** o arquivo operativo — por isso precisam ser fechadas antes de
tocar na borda.

## 1. Testes locais (reexecutados por mim)

```
$ node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs \
             web/control-plane/tests/caddy-cutover-guards.test.mjs
# tests 33
# pass 33
# fail 0
# duration_ms 5546.4111
```

24 testes de allowlist + 9 de guardas do `cutover.sh`. Os 9 de guarda agora
cobrem `check`, `apply` e **`rollback`** (caminho feliz e aborto por `previous`
divergente) — o gap de cobertura que eu havia apontado no parecer do `3ce15cc`
foi fechado em `0d6cdd7`.

```
$ docker run --rm -v ".../Caddyfile-552e1cb.txt:/etc/caddy/Caddyfile:ro" \
    caddy:2-alpine caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
Valid configuration          (exit 0)
```

### 1.1 Achado de ambiente (não é regressão do pacote)

Rodando os mesmos testes **sem** preparar o PATH, o `bash` resolvido nesta
máquina é o **WSL2** (`C:\WINDOWS\system32\bash.exe`), e a suíte falha
**9/9** com `status 127`:

```
/bin/bash: /d/dev/amparius/deploy/staging/scripts/caddy-cutover.sh: No such file or directory
127 !== 0
```

Causa: o teste converte o caminho para o esquema MSYS (`/d/dev/...`), que só
existe no Git Bash; o WSL usa `/mnt/d/...`. A guarda `const have = bash -c
"command -v sha256sum sed"` **não detecta** isso (no WSL os utilitários
existem, então `have` fica `true` e o teste roda e falha, em vez de pular).
Com `C:\Program Files\Git\bin` à frente no PATH: **33/33 PASS**.

Impacto: só local/Windows. Na VPS (Linux) não acontece. Mas qualquer revisor
que rode `node --test` no Windows com WSL no PATH vê 9 vermelhos que **não**
são falha de código. Vale corrigir a guarda (ex.: `skip` quando
`bash -c "test -f <caminho posix>"` falhar) — ver D4.

## 2. O ensaio cumpre o critério de aceite do plano? **Sim**

Critério do plano (§"Ensaio do rollback", linha 63): *"após o restart, hml
`/healthz` e `/readyz` 200, manager 200, `sha256sum` do ativo = `f2236784…7ee4`
e tempo de queda registrado."*

| Exigência | Evidência declarada | Situação |
|---|---|---|
| `apply` grava conteúdo **diferente** do ativo | `f2236784…7ee4` → `dae2a93f…63c0` | cumprido |
| a borda **serve** a config nova (não só reinicia) | `GET users/{id}` 404 → **405** | cumprido |
| `rollback` restaura o hash original | volta a `f2236784…7ee4` | cumprido |
| borda volta a servir o estado original | `GET users/{id}` **404** | cumprido |
| hml `/healthz`, `/readyz`, manager 200 nas 3 etapas | 200/200/200 em antes, apply e rollback | cumprido |
| tempo de queda registrado | apply 1,73 s; rollback 1,75 s até `/healthz` 200 | cumprido |

Isso é mais forte do que o critério escrito exigia (`"conteúdo idêntico"`, na
descrição da linha 61): houve troca real de conteúdo, com delta observável na
borda e retorno exato ao hash de origem. Considero a **condição 3 das 4
condições** do parecer `ops-caddy-align-hml-549e5c6` provada como resultado.

O que o ensaio **não** cobre, e por isso virou condição de janela:

- `CUR_PORT ≠ NEW_PORT` (o `sed` de 18082→18083) não foi exercitado na VPS;
  o ensaio usou a mesma porta, então a guarda 3 nunca renderizou uma porta
  diferente lá. Localmente o hash é estável e a guarda aborta em divergência,
  mas a execução do `sed` na VPS é o que falta (C2).
- Não houve troca de upstream: o 405 prova que a rota abriu na API antiga, não
  que o tráfego migra para a 18083 (C1/C5).
- Não houve cadeia de dois níveis (4a → 4b → original), que é o rollback real
  do corte com troca de porta (C3).

## 3. Correções do `552e1cb` e do `0d6cdd7` — conferidas

### 3.1 Hashes (todos sobre o **blob LF**, não o checkout CRLF)

```
$ git show 552e1cb:deploy/staging/Caddyfile | sha256sum
dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0
$ git show 552e1cb:deploy/staging/Caddyfile | sed 's/127\.0\.0\.1:18082/127.0.0.1:18083/g' | sha256sum
15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59
$ git show 552e1cb:deploy/staging/Caddyfile | grep -c '127\.0\.0\.1:18082'
16
$ git show 0d6cdd7:deploy/staging/scripts/caddy-cutover.sh | sha256sum
71749574a0cb3c0e11458a499eb395e834e94851ea1122feabb70e9c54662057
$ git show 0d6cdd7:deploy/staging/Caddyfile | sha256sum
dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0
```

- Hash do blob = `dae2a93f…63c0` e 16 ocorrências de `18082`: **confere**.
- Renderizado com 18083 = `15488042…df59`: **confere**.
- `cutover.sh` do `0d6cdd7` = `71749574…62057`: **idêntico ao declarado na VPS**.
- `552e1cb` é **só** a correção do escape do `sed` no bloco de prova do plano
  (`s/127.0.0.1:18082/` → `s/127\.0\.0\.1:18082/`), 1 linha. Não mexe em
  Caddyfile, script nem testes — o escape correto é o mesmo que o script já
  usava na linha 28.

### 3.2 405 no 4a e 401 no 4b

- **405 no 4a:** plausível e agora **medido** no ensaio. A rota
  `/v1/identity/users/{id}` já existe na API antiga para `PATCH` (e para
  `PUT`/`DELETE` de grupos), então o roteador devolve `405` para `GET`, não
  `404`; um `404` só aconteceria se o caminho não existisse. O ensaio registrou
  404 antes, 405 depois do `apply` e 404 após o `rollback` — consistente.
- **401 no 4b:** **não provado**, e o plano diz isso corretamente (linha 75).
  Só existe com a API nova: sem sessão, `GET users/{id}` responde `401` porque a
  borda abriu e a rota existe. É sonda de janela (C5).
- `GET /users/{id}/groups` **não** é novidade do corte: o matcher antigo já
  abria `users(/uuid/groups)?`. Ele deve dar `401` em **todas** as etapas; a
  sonda não está na lista do plano e vale incluir como regressão do restart (C5).

### 3.3 `Caddyfile.original` antes do 4b

Existe no plano (linha 43), mas está escrito de forma ambígua e é o ponto mais
provável de erro humano na janela:

> "O `apply` guarda o ativo anterior em `Caddyfile.previous`, então copie antes
> o original `f2236784…` para `Caddyfile.original`"

Na hora do 4b o **ativo é `dae2a93f…63c0`** (estado do 4a) e o original está em
`Caddyfile.previous`. "Copie o original" só funciona se a fonte for
`Caddyfile.previous`; copiar do ativo gera `dae2a93f` e o rollback final não
volta ao estado pré-corte. Além disso, o `rollback` **sobrescreve o ativo**
sem guardar o que havia nele, então a cópia tem de existir antes. Vira
sub-passo explícito com verificação de hash (C3).

### 3.4 Ordem dos passos

`1` (pré-checagens) → `2` (sondas antes) → `3` (API 18083) → `4a` (Caddy, upstream
ainda 18082) → `5`/4b (upstream 18083) → `6` (web). **Confere** com a ordem
pedida. Dois desvios cosméticos que confundem quem executa:

- o 4b é o "passo 5" do documento, embora se chame 4b;
- o passo 6 manda trocar `preview/app` "como no `web-b49c176`", mas o web que
  vai para produção é o `3525462` (`origin/main`). O rótulo antigo induz a pegar
  o tar errado (D3).

### 3.5 Allowlist — nenhum alargamento indevido

`git diff origin/main HEAD -- deploy/staging/Caddyfile` mostra, no ramo `GET` do
`@rbac_admin`, só:

```
- users(/uuid/groups)?
+ users(/uuid(/groups)?)?
```

ou seja, abre `GET /v1/identity/users/{id}` e mantém `GET /v1/identity/users` e
`/groups`. `PATCH users/{id}` **não mudou** (continua aberto — rota de edição da
fatia 3, não é regressão), `PUT`/`DELETE` de `users/{id}` seguem fechados,
`recovery/*` e `/_dev/` seguem fechados. Os testes confirmam item a item
(20 a 31). Sem objeção.

## 4. Condições da janela (bloqueantes na execução, não agora)

- **C1 — Porta ao vivo.** `ss -ltn` confirmando `127.0.0.1:18082` escutando e
  `18083` livre. Se divergir: **parar**, sem tocar no Caddy, e recalcular
  **os dois** hashes. O `check` já aborta nisso (guarda 1), mas a leitura tem de
  ser registrada no manifesto.
- **C2 — Ensaio do ramo de troca de porta.** Antes de 4b, rodar `cutover.sh
  check` com `CUR_PORT=18082 NEW_PORT=18083 EXPECTED_ACTIVE_SHA=dae2a93f…63c0
  EXPECTED_RENDERED_SHA=15488042…df59` e exigir `guardas OK`. É o único caminho
  do script (sed + guarda 3 com portas diferentes) que o ensaio da VPS não
  percorreu. Não reinicia nada.
- **C3 — `Caddyfile.original` com hash.** Logo após o 4a e **antes** do apply
  do 4b: `cp -p Caddyfile.previous Caddyfile.original` e
  `sha256sum Caddyfile.original` = `f22367842e7d79da4d07a97cbe6f01b96e9085c2a515f5993cf4aba23b6a7ee4`.
  Sem esse hash batendo, o 4b não roda.
- **C4 — Artefatos.** Registrar no manifesto o SHA-256 de `api.tar` e
  `web.tar` e o **image id** do contêiner que sobe em 18083. O nome
  `amparius-staging-api-live-3525462` usa o sha do **web**; a API é `c92bf2d`.
  Ajustar o rótulo do contêiner para o sha da API (ou registrar os dois) evita
  subir o tar errado.
- **C5 — Sondas do plano + 2 inclusões.** Manter a tabela do plano e acrescentar
  (i) `GET /v1/identity/users/{id}/groups` → `401` nas três etapas, e (ii)
  `GET /v1/identity/users/{id}` no 4b → `401` (a que ainda não tem prova).
  Nenhuma sonda de `POST reset-password` — é destrutiva.
- **C6 — Banco.** Goose = **68**: confere. O HEAD do repositório tem migração
  até `0068_identity_update_user_admin_optional_status.sql`; esta branch não
  adiciona migração. Nada a desfazer no banco neste corte.
- **C7 — Rollback em dois níveis, escrito por comando.** O plano diz "restaure
  este [original]" sem comando. Usar o próprio script:
  1. `EXPECTED_ACTIVE_SHA=dae2a93f…63c0 PREVIOUS=<dir>/Caddyfile.previous
     cutover.sh rollback` → volta ao estado do 4a (rota aberta, API antiga);
  2. `EXPECTED_ACTIVE_SHA=f2236784…7ee4 PREVIOUS=<dir>/Caddyfile.original
     cutover.sh rollback` → volta ao estado pré-corte.
  **Atenção:** em `rollback`, `EXPECTED_ACTIVE_SHA` significa o hash do
  **previous**, não do ativo. Preencher com o hash do ativo (`15488042…df59`)
  faz o rollback abortar com exit 2 — falha segura, mas na hora errada.
- **C8 — Depois da janela.** Após o 4b o ativo é `15488042…df59` (upstream
  18083) e o Caddyfile do repositório continua em **18082**. O CI (`ci.yml`)
  só valida o Caddyfile e prepara o preview — não publica —, mas qualquer
  passo manual que recopie o arquivo do repo **reverte o upstream para 18082**
  e derruba a API nova. Fechar antes do próximo publish: ou commitar o
  renderizado em 18083, ou implementar a opção 1 do ADR 0061 (porta estável).
  Registrar a decisão; o ADR 0061 segue **rascunho**, com decisão pendente.

## 5. Correções de texto obrigatórias antes de começar

- **D1 (contradição real no pacote).** `docs/operations/hml-caddy-alinhamento-2026-12-08.md`
  §"Decisão da porta do upstream: mantida em 18080 (divergência = risco)"
  (linhas 29–43) e o complemento (linhas 66–69) dizem que o arquivo versionado
  **não** foi alterado para 18082. Isso era verdade em `549e5c6`; desde `9f06964`
  o Caddyfile está em **18082**. Quem seguir esse documento deixa o upstream em
  18080 e manda o tráfego para a API antiga — exatamente o risco que ele descreve.
  Marcar a seção como **substituída pelo plano** e apontar o hash `dae2a93f…63c0`.
- **D2 (promessa falsa de automação).** Plano, linha 57: "Falha em qualquer
  sonda dispara automático". Nada no pacote faz isso: o `cutover.sh` reinicia e
  sai; se o `docker restart` falhar com `set -e`, o script termina deixando o
  **arquivo novo no lugar** e a borda fora. Reescrever para "rollback manual
  imediato" e registrar que a verificação pós-restart é do operador.
- **D3.** Passo 6: trocar `web-b49c176` pelo release atual (`3525462`) e citar
  o manifesto de hashes do web.
- **D4 (baixa prioridade).** `caddy-cutover-guards.test.mjs`: a guarda `have`
  deve pular quando o `bash` do PATH for WSL (esquema `/mnt/d`), para o teste não
  mentir 9 vermelhos em Windows.

## 6. Não verificado por mim

- Nada foi executado na VPS. Todo o ensaio (hashes, 405/404, tempos) é
  **evidência declarada pelo CI/CD**, coerente entre si e compatível com o
  código, mas não reproduzida por mim.
- O conteúdo real de `f2236784…7ee4` (o ativo editado à mão) não está no
  repositório; sei o hash, não o texto. A conclusão de que o 4a muda **só** a
  rota `GET users/{id}` depende de o ativo já conter `bootstrap/complete`,
  `payment-thresholds` e `reset-password` — plausível pelas fatias já aprovadas
  em `b73b3ac`, não provado.
- `401` do 4b, troca para 18083 na VPS e comportamento sob carga real.
- Se algum passo de publish (manual, fora do repo) reescreve o Caddyfile ativo.

## NEEDS EVIDENCE (para o Líder decidir a quem pedir)

1. **Diff do ativo contra o next, antes do 4a** — `diff Caddyfile.previous
   Caddyfile.next` no diretório do release, com a contagem de linhas/matchers
   alterados. Por quê: dimensiona o que o 4a liga na API antiga; hoje só a rota
   `GET users/{id}` está provada. O que já tentei: comparei `origin/main` com o
   HEAD e confirmei as 3 diferenças de allowlist conhecidas; falta o arquivo
   real da VPS. Não provado sem isso: que o 4a não abre outra rota na API antiga.
2. **Saída do `check` do C2** (com 18083 renderizado) antes do 4b.
3. **Confirmação de que nenhum passo de publicação copia o Caddyfile** do
   repositório para o ativo (C8).
