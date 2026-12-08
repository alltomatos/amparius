# Parecer do Analista — guarda de porta do corte aceita a API nova (commit `5de6241`)

- **Repo:** `D:\dev\amparius`. Branch `ops/caddy-align-hml`, HEAD = `origin/ops/caddy-align-hml`
  = `5de6241` (`5de6241b9ac80062a3226c60f4dabf1d92856861`). Árvore sem alteração de código;
  só arquivos não rastreados de pareceres meus (este incluído). Não commitei, não toquei
  na VPS.
- **Escopo real do commit** (`git diff --stat 5de6241^ 5de6241`): 3 arquivos, +62/−20 —
  `deploy/staging/scripts/caddy-cutover.sh` (o briefing cita `deploy/staging/cutover.sh`,
  caminho errado), `web/control-plane/tests/caddy-cutover-guards.test.mjs` e
  `docs/operations/hml-caddy-cutover-plano-2026-12-08.md` (o briefing não cita o plano).
- **Hashes dos artefatos revisados** (sha256, confirmando que é o mesmo arquivo da VPS):
  - `caddy-cutover.sh` = `354fc9c527b59deee03c95aa4c14ed4ad318923330e6ce9f6e7aead36c856cf5`
    — idêntico ao `cutover.sh.new` citado no briefing (`354fc9c5…cf5`).
  - `deploy/staging/Caddyfile` (blob) = `dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0`,
    igual ao `EXPECTED_ACTIVE_SHA` do 4a no plano.
  - renderizado `18082→18083` sobre o blob = `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`,
    igual ao `EXPECTED_RENDERED_SHA` do 4b no plano.

## Veredito: **AUTORIZADO** instalar o `cutover.sh` corrigido e retomar **C2 → 4b → web**, com 2 condições operacionais e 1 correção de redação (nenhuma de código)

A correção ataca a causa exata do C2 de 08/12: a guarda 1 herdada do passo 1 exigia a
porta nova **livre**, mas o passo 5 exige a API nova **no ar** na 18083 antes do `apply`
— o 4b era inexecutável por construção. O remédio (aceitar a porta ocupada só quando ela
responde o contrato `/healthz` + `/readyz` da API) é do tipo que falha fechado: qualquer
outro ocupante, hash divergente ou API não-pronta continua abortando com `exit 2` e sem
reiniciar a borda. Verifiquei no código, nas suítes e por execução manual fora da suíte.

## 1. As quatro recusas pedidas (item 1 do briefing) — todas comprovadas, nenhuma reinicia a borda

| Cenário | Evidência | Resultado |
| --- | --- | --- |
| Processo estranho na 18083 | teste `aborta se 18083 ocupada por processo que nao e a API nova, sem tocar no Caddy` | `exit 2`, mensagem `18083 ocupada … nao responde como a API nova`, ativo = `ativo\n`, sem restart |
| API que responde mas não está pronta | teste `aborta se a porta nova responde como API mas nao esta ready` | `exit 2`, `nao esta pronta`, ativo intacto, sem restart |
| Hash do ativo divergente | teste `aborta se hash do ativo diverge, sem tocar no Caddy` | `exit 2`, `hash do Caddyfile ativo`, sem restart |
| Hash renderizado divergente | teste `aborta se hash renderizado diverge` | `exit 2`, `renderizado diverge`, ativo intacto |

Provas adicionais que rodei **fora** da suíte, com `HEALTH_CMD`/`SS_CMD`/`RESTART_CMD`
instrumentados (Git Bash 5.2.37):

- **C2 refeito em laboratório:** 18082 + 18083 escutando, API saudável na 18083,
  `cutover.sh check` → `guardas OK`, `exit=0`. É exatamente o comando que saiu 2 em 08/12.
- **`readyz` 200 com `status":"not_ready"`** (não testado na suíte, que simula o 503 pelo
  código de saída do curl): `exit 2`, `readyz sem "status":"ready"`, `restart_log=vazio`,
  ativo `ativo`. Ou seja, mesmo um 200 com corpo de não-pronto não passa.
- **Porta ocupada pela API + hash do ativo errado:** aborta por hash (`exit 2`), sem restart
  — a ordem das guardas não deixa a sonda HTTP mascarar o erro de arquivo.

`bash -n` no script: sem erro de sintaxe (`shellcheck` não está instalado nesta máquina).

## 2. Suítes e `caddy validate` (item 2 do briefing)

Duas suítes, Git Bash à frente do PATH (o `bash` padrão da máquina é o stub do WSL e o
teste sai 127 sem isso):

```
$ node --test web/control-plane/tests/caddy-rbac-allowlist.test.mjs \
              web/control-plane/tests/caddy-cutover-guards.test.mjs
...
1..35
# tests 35
# suites 0
# pass 35
# fail 0
# cancelled 0
# skipped 0
# todo 0
```

`caddy validate` com a imagem pinada `caddy:2-alpine`, exit 0 nas duas versões:

```
$ docker run --rm -v .../deploy/staging/Caddyfile:/etc/caddy/Caddyfile:ro \
    caddy:2-alpine caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
exit=0
Valid configuration

$ (mesmo comando sobre o Caddyfile renderizado 127.0.0.1:18083)
exit=0
Valid configuration
```

Observação de cobertura: os testes de `rollback` que eu havia apontado como lacuna no
parecer do `3ce15cc` agora existem e passam (`rollback restaura o previous…`,
`rollback aborta se previous diverge…`). Lacuna pequena que resta: não há caso de
`check` com a 18083 ocupada pela API (o caso novo usa `apply`); provei esse caminho
manualmente acima, mas vale virar teste permanente — é o cenário do C2.

## 3. Julgamento dos dois riscos residuais (item 3 do briefing)

**Risco A — o teste prova "uma API do Amparius", não "a build `c92bf2d`". Procede, e é o
único risco que exige um controle fora da guarda; não bloqueia a janela.**
A sonda valida contrato HTTP (`/healthz` 200 com `"status":"ok"`; `/readyz` 200 ready com
`postgres`, `redis`, `rabbitmq`, `object_storage`), e esse contrato é estável entre builds.
Se a 18083 estiver com uma API Amparius pronta de outro build (sobra de tentativa anterior,
imagem trocada), a guarda passa e o corte manda tráfego para a build errada. Três razões
para aceitar agora: (a) o passo 3 sobe a API a partir do `api.tar` no diretório do release,
então o ocupante esperado é a build certa; (b) qualquer ocupante que não seja API Amparius
pronta aborta; (c) o controle complementar é barato e não muda código. **Condição 1:** no
pré-check do 4b, provar a identidade da imagem fora da guarda, por exemplo
`docker inspect -f '{{.Config.Image}} {{.Image}}' amparius-staging-api-live-3525462`
contra o digest `sha256:9a1fb64f…` registrado para `amparius-api:staging-c92bf2d`, e
`docker port` = `8080/tcp -> 127.0.0.1:18083`. **Não existe hoje endpoint de build**
(conferi `internal/platform/http/server.go`: só `GET /healthz` e `GET /readyz`), então
elevar a guarda a "prova a build X" exigiria código novo na API e build novo — fora desta
janela. Fica como demanda P2 (ver §5).

**Risco B — a checagem casa o JSON compacto exato. Procede tecnicamente, mas o modo de
falha é abortar, nunca liberar errado; não bloqueia.**
O corpo é compacto por construção: `writeJSON` usa `json.NewEncoder` sem indentação
(`internal/platform/http/response.go:16`) e `readiness.Report`/`Result` marshalam
`{"status": "...", "checks": {...}}` com as quatro chaves (`internal/platform/readiness/readiness.go:32-42,73-92`);
mapas saem ordenados. Então `grep -qF '"status":"ready"'` e os nomes das dependências casam
hoje. Se alguém trocar o encoder por indentado, a guarda **aborta** (`readyz sem "status":"ready"`),
o que custa janela, não correção. Um serviço que imite o contrato ainda passaria — mas esse
não é o risco desta guarda (é o Risco A). **Condição 2 (opcional, P3):** se quiserem
robustez, trocar os `grep -qF` por regex com espaço opcional (`"status"[[:space:]]*:[[:space:]]*"ready"`)
ou `jq -e`; não precisa entrar antes da janela.

## 4. Condições para a janela

1. **Pré-check do 4b:** além do `ss -ltn`, provar a imagem do contêiner da 18083
   (`docker inspect`/`docker port`) contra o digest do `api.tar`. A guarda não substitui isso.
2. **Pré-check do hash do arquivo a renderizar:** `sha256sum Caddyfile.next` na VPS deve ser
   `dae2a93f…63c0` (bytes do blob, LF). Se o arquivo foi copiado com CRLF, a guarda 3 aborta
   corretamente, mas queima a janela.
3. **Correção de redação (não bloqueia):** o passo 5 do plano afirma que "o próprio `apply`
   confirma, pelo `healthz`/`readyz` na porta, que quem escuta é a API nova". Ele confirma
   que quem escuta é **uma API Amparius pronta** — não a build. Ajustar a frase ao que a
   guarda prova, para ninguém dispensar a checagem de imagem do item 1. O mesmo excesso está
   na mensagem de commit ("`/healthz` igual a `{"status":"ok"}`"): o código faz substring, e
   é melhor que seja assim (tolera campo novo); só a redação está mais estrita que o código.

## 5. Demandas acionáveis (não bloqueiam esta janela)

- **P2 — identidade de build verificável:** expor `GET /version` (ou campo `commit` em
  `/healthz`) com o SHA do build via `-ldflags`, sem segredo/PII, e a guarda comparar. Fecha
  o Risco A por contrato. Depende de build nova da API.
- **P3 — teste do cenário do C2:** caso `check` com 18083 ocupada pela API saudável,
  esperando `0`; e caso `apply` com 18083 ocupada **e** hash do ativo divergente, esperando
  `2` por hash.
- **P3 — tolerância de formato no `probe_new_api`** (Risco B), se houver apetite.

## 6. O que não foi provado

- O comportamento do `curl` real na VPS contra a API `c92bf2d` (só simulei com `HEALTH_CMD`);
  a doc do C2 já traz `/healthz` 200 e `/readyz` ready com os quatro componentes, mas não
  reexecutei lá.
- A queda e as sondas do restart real no 4b (depende da janela).
- Que o `Caddyfile.next` na VPS está em LF (por isso a condição 2).
- Isolamento de nada além do script: o commit não toca Caddyfile, Go ou web.

## NEEDS INPUT (para o Líder decidir)

- **Aceitar as 2 condições operacionais acima** (identidade de imagem no 4b e hash do
  `Caddyfile.next` antes da janela) como parte do roteiro, mesmo não estando no plano.
  `Default:` sim — são checagens de leitura, sem risco.
- **Autorizar (ou não) a correção de redação do passo 5 do plano** antes da janela, para
  não deixar no documento uma afirmação mais forte do que a guarda prova. `Default:` corrigir
  depois da janela, junto com a P2, para não atrasar o corte.
