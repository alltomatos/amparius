# Parecer Caddy da #276 — 17/12/2026

**DEVOLVIDA por dois P2 no plano de publicação.** A configuração do commit `0111500` passou na revisão e nos testes locais. O plano precisa garantir que o Caddyfile publicado inclua as novas rotas e restringir o rollback à janela anterior à fase 3.

## Verificação

- `GET` e `POST` aceitam `/v1/finance/cash-tolerances` exato. `PATCH` exige um único UUID hexadecimal em formato canônico. A suíte rejeitou PUT/DELETE na coleção e no recurso, GET/POST no recurso, UUID malformado e sufixos vizinhos. `no-store` vale para as três rotas. O limite de 4 KB vale para POST/PATCH. [Caddyfile](../../deploy/staging/Caddyfile#L145) · [Testes](../../web/control-plane/tests/caddy-finance-allowlist.test.mjs#L233)
- A publicação inicial prevista faz backup, aplica 0084/0085 e mantém `CASH_TOLERANCE_GRANULAR_ENABLED=false`. Em `0111500`, a 0086 está somente em `migrations/pending/`, fora do diretório que o Goose usa para as migrações ativas. Seu cabeçalho mantém a pendência de autoria como bloqueio da fase 3. A ordem escrita é convergência do binário, validação da 0086, aplicação da 0086 e só então flag granular. [Plano](../operations/hml-276-caixa-tolerancia-publicacao-plano.md#2-banco-goose-como-amparius-nunca-superusuário-sem-registro) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L505)

## P2 a corrigir

1. **A instrução de cutover pode deixar as rotas novas fora da borda.** A seção 1 manda trocar só a porta no `Caddyfile` ativo com diff zero no restante. Se a borda ativa anteceder `0111500`, esse procedimento preserva a ausência das três rotas. O script renderiza a partir de `NEXT_SRC` do repositório. **Aceite** — usar como fonte o Caddyfile revisado, validar e registrar seu hash após a troca da porta. Contra o arquivo ativo, conferir somente as mudanças esperadas de porta e allowlist, preservando outras rotas já publicadas. [Plano](../operations/hml-276-caixa-tolerancia-publicacao-plano.md#L14) · [Script](../../deploy/staging/scripts/caddy-cutover.sh#L55)
2. **O rollback da API e da flag está escrito sem limite de fase.** A seção 4 instrui restaurar a API anterior e desligar a flag, inclusive descrevendo o efeito após a existência de regras granulares. O ADR restringe a volta do binário anterior ao período pré-0086. Após a ativação, exige correção para frente, preservando a guarda e a resolução por empresa/ponto. A ressalva do plano sobre o banco sozinho não restringe os passos de API e flag. **Aceite** — limitar explicitamente o rollback integral e a reversão a tenant-wide à janela pré-0086. Após ativar a fase 3, manter o binário compatível, a proteção nova e a resolução granular, com correção para frente. [Plano](../operations/hml-276-caixa-tolerancia-publicacao-plano.md#L42) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L548)

## Saídas locais

Checkout isolado de `0111500`. A primeira execução com Node do Windows falhou no harness Bash de cutover (`NEXT_SRC: parameter null or not set`). Reexecutei a suíte completa com Node v24.16.0 e Bash no WSL.

```text
> node --test --test-reporter=tap web/control-plane/tests/caddy-*.test.mjs
1..132
# tests 132
# pass 132
# fail 0
# skipped 0
# duration_ms 1294.175655

> caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
Valid configuration
```

A validação usou `caddy:2` isolado da rede. HML, versão do banco em HML, smoke autenticado e rollback operacional ficaram sem verificação. Somente este parecer foi escrito. Sem alteração de código, commit, push ou deploy.

## Reteste do plano — 17/12/2026

**APROVADA para Frontend.** O commit `59b318f`, filho de `0111500`, corrige os dois P2 no plano de publicação.

- **Cutover.** A fonte é o Caddyfile revisado do repositório, com a porta da nova API aplicada sobre ele. O plano preserva o ativo como `Caddyfile.previous`, manda interromper diante de diferenças além da porta e dos três matchers esperados, exige validação antes da troca e confere três ocorrências de `cash-tolerances` no ativo após aplicar. O arquivo do commit tem as três ocorrências.
- **Rollback.** O retorno à API anterior e ao modo tenant-wide está limitado ao período anterior à 0086 e à ativação da flag. Após a fase 3, o plano exige correção para frente, em linha com o ADR 0068.

`git diff --check 0111500 59b318f` saiu com código 0. O único arquivo alterado é o plano. Caddyfile, testes e migrações têm diff zero entre os commits. Os 132 testes e a validação do Caddy da revisão anterior se referem à mesma configuração. Este reteste verificou o diff e a consistência do plano. HML, cutover e rollback operacionais seguem sem execução. Somente o parecer foi atualizado, sem código, commit ou deploy.
