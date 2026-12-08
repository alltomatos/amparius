# Alinhamento do Caddyfile versionado ao ativo em hml (08/12/2026)

Branch `ops/caddy-align-hml`, a partir de `origin/main` (054062c). Somente
repositório: **a VPS não foi alterada e nada foi publicado.**

## Estado lido na VPS (somente leitura)

- O contêiner `amparius-staging-https` monta como `/etc/caddy/Caddyfile` o
  arquivo `/opt/amparius-staging-releases/prep-9ecde70.tJ2o2I/src/deploy/staging/Caddyfile`
  (SHA-256 `f22367842e7d79da4d07a97cbe6f01b96e9085c2a515f5993cf4aba23b6a7ee4`).
  Não é o arquivo do checkout `/opt/amparius-staging` (`9c2b0a5`).
- O hash do arquivo ativo era `239b535a…1bdc` até a fatia 3; a mudança de
  `bootstrap/complete` foi aplicada à mão no arquivo ativo (registro em
  `hml-rbac-fatia3-3ba0d7e-5069e91.md`). Nenhuma revisão de `main` tem esses hashes.
- Identidade com o checkout da VPS: **não comprovada** (o SSH passou a resetar
  a conexão antes dessa leitura). Pendência registrada.

## Diferenças fechadas nesta branch

| Matcher | Antes (`main`) | Agora |
|---|---|---|
| `@auth_post` | `login\|refresh\|logout` | `+ bootstrap/complete` |
| `@finance_list` | sem `payment-thresholds` | `+ /v1/finance/payment-thresholds` |
| `@rbac_admin` (usuários) | até `revoke-sessions` | `+ reset-password` |

`recovery/*` **não** entra (fica em `ops/caddy-recovery-allowlist`, sem merge
até haver tela, canal de envio e validação do Testador).

## Decisão da porta do upstream: 18082 no repositório (corrigido em `9f06964`)

Leitura da VPS (`ss -ltn`, `docker ps -a`):

- `127.0.0.1:18082` -> `amparius-staging-api-live-b73b3ac` (API atual, Up).
- `127.0.0.1:18081` -> `amparius-staging-api-455811c` (Up, 2 dias).
- `127.0.0.1:18080` -> `staging-api-1` (compose, imagem `15e4dd8`, Up, 2 dias).
- Há dezenas de contêineres `amparius-staging-api-live-<sha>` parados: cada
  publicação sobe uma API nova com porta própria.

Conclusão: 18082 é a porta **atual**, não permanente; não há blue/green formal,
e sim troca por publicação. A versão anterior deste documento mantinha o upstream
em 18080; isso foi corrigido no commit `9f06964`, que passou o arquivo versionado
para `127.0.0.1:18082` (a porta vigente da `api-live-b73b3ac`). O repositório
**continua em 18082** depois do corte: a etapa 4b renderiza o Caddyfile ativo com
`sed` para `127.0.0.1:18083` (a API nova) sem alterar o arquivo versionado. A
divergência entre repositório (18082) e ativo (18083) após o 4b fica registrada
como débito para a decisão de porta estável via ADR 0061.

## Branch `fix/hml-bootstrap-complete` (4206237)

Decisão: **descartada** (nada apagado). Está 76 commits atrás de `main` e
reverteria `/settlements`; a única mudança útil (`bootstrap/complete`) está
incorporada acima.

## Validação

`caddy validate` com `caddy@sha256:003a9780…6836f0` (a imagem pinada da borda):
`Valid configuration`.

## Complemento (08/12/2026, retomada)

- `caddy validate` de 549e5c6 com `caddy:2-alpine` (Docker 28.3.3, `--adapter caddyfile`):
  `Valid configuration`.
- Nova leitura da VPS para comprovar a identidade do `prep-9ecde70` com o checkout
  e o papel da 18082: **não executada**. O alias SSH `omniroute` não resolve nesta
  máquina ("Could not resolve hostname"). Nada foi alterado na VPS.
- Referência local: o `deploy/staging/Caddyfile` de `9ecde70` tem SHA-256
  `e437be9b…ed15` e o de `9c2b0a5` tem `ab163f7b…6336`; nenhum coincide com o
  `f2236784…7ee4` ativo, o que confirma que o arquivo ativo foi editado à mão.
- **Decisão da porta (corrigida em `9f06964`):** o upstream versionado é
  `127.0.0.1:18082`, a porta vigente da API na leitura anterior; a versão antiga
  deste item (18080) estava desatualizada. Como a identidade do arquivo ativo não
  ficou provada, o corte reconfere a porta ao vivo com `ss -ltn` antes de tocar em
  tráfego e renderiza a porta da API nova (18083) só no arquivo ativo, mantendo o
  repositório em 18082. Risco residual (C8): repositório ≠ ativo após o 4b, até a
  decisão de porta estável do ADR 0061.

## Recuperação de senha por e-mail (decisão de 08/12/2026)

O Ronaldo adiou a recuperação de senha por e-mail: será configurada depois, no
portal de controle SaaS. `recovery/*` segue fechada na borda e a branch
`ops/caddy-recovery-allowlist` (parecer incluído) fica sem merge.
