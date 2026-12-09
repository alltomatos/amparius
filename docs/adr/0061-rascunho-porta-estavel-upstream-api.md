# ADR 0061 (rascunho) — Porta estável do upstream da API atrás do Caddy

Status: Aceito · 08/12/2026 (reconciliação 18083 × 18082 aceita pelo Líder; opção 1 segue como destino futuro)

Numeração: o último ADR é o 0060 e o 0059 está vago; o 0061 está livre. Não existe reserva do 0061 para outro tema no repositório (qualquer menção a reserva veio só de conversa e não vale).

## Contexto

Cada publicação em hml sobe um contêiner `amparius-staging-api-live-<sha>` com porta própria (18080, 18081, 18082…), e o Caddyfile precisa apontar para a vigente. O arquivo ativo foi editado à mão várias vezes e divergiu do repositório. Trocar a porta exige reiniciar a borda (admin off), que também serve o manager.

## Opções

1. **Porta fixa por papel** (recomendada): a API vigente sempre escuta em `127.0.0.1:18082`. Na troca, sobe-se a nova em porta temporária, valida-se o `readyz`, para-se a antiga e religa-se a nova em 18082, sem tocar o Caddy. Cobre rollback com a mesma porta.
2. **Duas portas blue/green** (18082 azul, 18083 verde): o Caddyfile alterna entre as duas; exige reinício da borda a cada troca.
3. **Placeholder `{$AMPA_API_UPSTREAM}`**: Caddyfile estável, porta no ambiente do contêiner; exige recriar o contêiner da borda a cada troca.

## Decisão proposta

Opção 1, com o Caddyfile do repositório em `127.0.0.1:18082` e hash único para o arquivo ativo. A troca de API deixa de exigir mexer na borda. Até a adoção, o corte renderiza a porta por `sed` e registra os dois hashes.

## Consequências

- O Caddyfile ativo passa a ser idêntico ao do repositório (hash verificável).
- Janela curta em que a antiga e a nova disputam a porta: parar a antiga antes de iniciar a nova ou usar `--restart` controlado.
- Exige ajuste nos scripts de corte e nota em `docs/userguide/operacao-staging.md`.

## Reconciliação 18083 × 18082 (pós-corte de 08/12/2026, cartão yCfgao18, C8)

Estado real em hml após o corte: a API vigente é `amparius-staging-api-live-c92bf2d` em `127.0.0.1:18083` e o Caddyfile **ativo** na VPS tem hash `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59`. O Caddyfile **versionado** (`deploy/staging/Caddyfile`, SHA-256 do conteúdo `dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0` (o blob git é `9cbf0bbb056bd7325f7c6f694477fbbd4bde75f7`)) aponta o upstream para `127.0.0.1:18082`. A diferença é só a porta, e é determinística: o ativo é o versionado renderizado por `sed s/127.0.0.1:18082/127.0.0.1:18083/g`. A API antiga (`api-live-b73b3ac`, 18082) segue de pé como ponto de rollback.

Decisão registrada (aceita pelo Líder):

1. O repositório continua com **18082** como valor canônico do template; o arquivo ativo é sempre `render(repositório, porta vigente)`. A prova de conformidade são os dois hashes acima (`caddy-cutover.sh` os exige: `EXPECTED_ACTIVE_SHA` e `EXPECTED_RENDERED_SHA`).
2. **Não** se aplica Caddyfile na VPS para "alinhar" nada: a divergência é só de porta e já está explicada; reiniciar a borda (admin off, derruba também o manager por ~2 s) sem ganho não se justifica.
3. A opção 1 (porta fixa por papel) segue como destino, mas muda a topologia (porta temporária, parada da antiga, religar em 18082) e exige janela e parecer próprios. Até lá, cada troca de API repete o corte por renderização, com `caddy-cutover.sh`.
4. Quando a opção 1 for adotada, o Caddyfile do repositório e o ativo passam a ter o mesmo hash, sem render.

Prova de que o ativo é o render do versionado: `git show HEAD:deploy/staging/Caddyfile | sed s/127.0.0.1:18082/127.0.0.1:18083/g | sha256sum` = `15488042…df59`. Leitura do ativo na VPS (somente leitura): `sha256sum /opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`.

Consequência de auditoria: comparar o Caddyfile ativo sempre contra o **render** do versionado com a porta vigente (`15488042…df59` hoje), nunca contra o versionado cru; divergência do render é desvio real. Um placeholder `__API_PORT__` no template fica como ideia futura.

Ação na VPS: nenhuma neste item.
