# Parecer — publicação em hml do commit 1cdb7dc (FIN-03G #176/PR #181 + #182/PR #183)

Revisão de coerência da evidência relatada pelo Especialista CI/CD (não executei nada
na VPS; não alterei código). Confronto feito contra ADR 0058 §2.2, `docs/qa/fin-03g-parecer.md`
(APROVADO para merge) e `docs/qa/fin-182-parecer.md` (APROVADO).

## 1. Coerência da publicação em si

- `git merge-base origin/main 1cdb7dc` = `1cdb7dc` — é de fato o merge commit do PR #183
  em `main`, e `git log 069f966..1cdb7dc` confirma a sequência: `7952782` (pareceres),
  `1de252f`/PR #180, `9591db8`→`802455a`→`81defce` (FIN-03G, PR #181, merge `8656647`),
  `118ff1e`→`1cdb7dc` (#182, PR #183). Nenhuma migration nova nos dois PRs — bate com
  "goose 66/control 4 antes e depois" relatado.
- Troca de upstream com Caddy intacto e API anterior mantida como rollback é o padrão já
  usado nas publicações anteriores (15e4dd8, 069f966); não há motivo para suspeitar de
  desvio aqui.
- **Não verificado por mim**: o hash da imagem publicada (`sha256:8c9a121b...`) corresponde
  ao binário realmente buildado a partir de `1cdb7dc` — isso só se confirma no pipeline de
  build do CI/CD, que não reproduzi.

## 2. Smoke relatado vs. ADR 0058 §2.2 e os pareceres fin-03g/fin-182

- `POST teto sem token → 401`, `GET teto → 200`, `GET settlements → 200`: coerente com
  `docs/qa/fin-read-routes-parecer.md` (rotas já validadas em hml na API `069f966`) e sem
  mudança de contrato entre `069f966` e `1cdb7dc`.
- `baixa R$10 às 23:59:59 de 06/12 SP = 201`: consistente com a regra do dia civil
  (ADR §2.2) — o teto ainda vigente no dia 06/12 local cobre o instante, mesmo a 1s da
  virada UTC (que ocorre às 21:00 BRT, não às 23:59:59). Bate com o parecer `fin-182`
  (boundary 23:59:59/00:00 BRT testada e discriminante).
- `R$5.000 = 409 APPROVAL_REQUIRED`: esperado — acima do teto, fail-closed por design
  (ADR linha 119), e já era o comportamento confirmado em `hml-15e4dd8-smoke-parecer.md`.
- `autoaprovação = 403 SELF_APPROVAL_NOT_ALLOWED`: código exato do ADR (linha 578/712/825)
  e da segregação exigida desde FIN-03C/CAIXA-02.
- `segundo aprovador DEMO criado 201/ativado 200, decisão 200, baixa com approval 201`:
  fluxo de aprovação por terceiro, igual ao já validado em `hml-aprovacao-segundo-usuario-parecer.md`.
- `R$10 à 00:00 de 07/12 SP = 409 (virada do valid_to)`: **este é o ponto novo e mais
  relevante do smoke** — prova em produção real (não só em Postgres descartável) que a
  regra do dia civil de São Paulo está em vigor: a mesma baixa que passou 1s antes da
  meia-noite local falha exatamente na virada do dia local, não da UTC. Isso é evidência
  direta, em hml, do que o parecer `fin-182` só tinha provado localmente (revert-and-retest
  em worktree descartável). Coerente e sem contradição.

Nenhuma discrepância entre o que foi relatado e o que o ADR/pareceres anteriores previam.

## 3. O que segue sem prova em hml

- **Concorrência**: nenhum teste de duas aprovações/baixas simultâneas no mesmo teto ou
  aprovação disputando a mesma `Idempotency-Key`/`approval_id` foi relatado. Lock e
  idempotência só foram provados em Postgres local (pareceres FIN-03C/FIN-03G).
- **Decisão repetida**: não há evidência de um segundo `DecideApproval` sobre o mesmo
  `approval_id` já decidido (esperado: recusado/imutável) nem de replay da mesma
  `Idempotency-Key` após decisão.
- **Saldo**: não há confirmação de que o saldo da sessão/ponto de caixa ou do título
  refletiu corretamente a baixa de R$10 aprovada (sem `GET` de saldo pós-baixa no smoke).
- **Entitlement**: nenhum cenário do smoke toca `licenseDay`/`ModuleQuota`/`todaySaoPaulo`
  (pontos corrigidos em #182 do lado entitlement) — o smoke cobriu só o lado finance
  (charge_rule/threshold), não entitlement.
- Também não verificado: comportamento do rollback (voltar para `069f966`) se precisasse
  ser executado de fato.

## 4. A publicação pode ser considerada validada?

**Sim, com ressalva.** O smoke relatado é coerente com o ADR e com os dois pareceres de
código já aprovados, e inclui uma prova de virada de dia civil em produção real que
reforça diretamente a #182. Falta cobertura de concorrência, decisão repetida, saldo
pós-baixa e entitlement — nenhuma delas é motivo para reverter a publicação (nenhuma
contradição foi encontrada, e são lacunas de alcance do smoke, não evidência de defeito),
mas devem ficar registradas como dívida de verificação, não como "fechado".

## 5. Pareceres precisam ser versionados em main?

Sim, parcialmente. `git show 7952782` (commit que já versionou 17 pareceres em `main`)
**não inclui** `fin-03g-parecer.md` nem `fin-182-parecer.md` — ambos continuam só no
disco local (`??` no `git status`). Recomendo que a Documentação/Userguide ou o próprio
Líder Amparius abra o commit de versionamento incluindo esses dois arquivos (mais este
`hml-deploy-1cdb7dc-parecer.md`), já que a prática do time (memória de equipe) é
documentar e dar commit/push após cada fatia concluída e validada.

## Não verifiquei

- Execução própria de nenhum comando na VPS/hml (relato do CI/CD, não reproduzido).
- Correspondência do SHA-256 da imagem com o binário de `1cdb7dc`.
- Concorrência, decisão repetida sobre approval já decidido, saldo pós-baixa, entitlement
  em hml (itens 3 acima).
