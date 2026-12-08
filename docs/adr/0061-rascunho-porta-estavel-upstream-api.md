# ADR 0061 (rascunho) — Porta estável do upstream da API atrás do Caddy

Status: rascunho · 08/12/2026 · decisão pendente do Líder e do Analista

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
