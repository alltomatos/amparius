# Publicação em hml do main `61ab1b7` — rate limit geral em `/v1` (PR #188, ADR 0060)

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-61ab1b7`
(`sha256:0be1f054ff869edb72506cdb23528aa4200236a672c66038855457b1a2031086`).
Produção (`app.amparius.com`) não foi tocada. Imagem anterior `e617f3f` foi
parada e preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `61ab1b7` (merge do PR #188). Bancos: Goose 66 na
célula e 4 no control plane, sem migration. Borda: Caddy com o mesmo SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`.

Referências: [ADR 0060](../adr/0060-rate-limit-geral-api.md),
[parecer do código](../qa/api-ratelimit-parecer.md) (APROVADO) e
[parecer da evidência de hml](../qa/hml-ratelimit-61ab1b7-parecer.md)
(APROVADO com ressalvas).

## 1. Configuração publicada

| Item | Valor |
| --- | --- |
| Padrões de limite | ADR 0060 |
| Janela | 1 minuto |
| Pré-autenticação, por IP | 120 leituras / 30 escritas |
| Pós-autenticação, por tenant + usuário | 600 leituras / 120 escritas |
| `AUTH_TRUSTED_PROXY_CIDRS` | `172.20.0.1/32` (IP do Caddy visto pela API, conforme `deploy/staging/.env.example`) |

## 2. Smoke em hml

Contas sintéticas do DEMO Smoke 186. A conta DEMO em hml foi criada por um bot
de testes, não por Ronaldo. Nenhuma credencial neste documento.

| Item | Resultado observado |
| --- | --- |
| `healthz` / `readyz` | 200 |
| `/_dev/` | 404 |
| `GET /v1/finance/payment-thresholds` | 200 |
| Rajada na borda | 429 `RATE_LIMITED`, `Retry-After: 32`, envelope padrão sem dado parcial |
| `/healthz` com a cota esgotada | 200 (fora do middleware) |
| Isolamento entre contas | provado em contêiner isolado com limite reduzido de 3 leituras; uma conta esgota e recebe 429, a outra segue 200 — **não na API pública** |
| Login válido / inválido na borda | 200 / 401 |
| Replay com a mesma `Idempotency-Key` | 201 com o mesmo `payment_id` `01a24b59-d667-71ce-8848-b53aee5095c8` |
| `settlements` e `payment-thresholds` | 200 |

## 3. Não provado em hml

1. Limites publicados (600/120 por tenant+usuário e 120/30 por IP) sob
   esgotamento real na API pública.
2. Qual camada disparou o 429 da borda — IP ou tenant+usuário.
3. Cabeçalhos `X-RateLimit-*` do ADR 0060 §5.
4. Ambiguidade do caso "20 logins válidos e o 21º recebe 401": se foi senha
   errada deliberada ou lockout; o CI/CD foi chamado a esclarecer.
5. Comportamento com várias réplicas.
6. Ordem de avaliação entre IP e usuário na borda.
7. Se o Caddy sobrescreve corretamente o `X-Forwarded-For`.
8. Restore integral dos dumps.
9. Rollback: descrito, não ensaiado.

## 4. Rollback preservado (não executado)

```
docker stop amparius-staging-api-live-61ab1b7
docker start amparius-staging-api-live-e617f3f
```

Depois, conferir `/healthz` e `/readyz`. A imagem `1cdb7dc` também está
preservada.

## 5. Pontos abertos para o Líder

1. **Varredura/limpeza de chaves ociosas do contador** — tratada na fatia
   seguinte com `RATE_LIMIT_MAX_KEYS=50000` e `RATE_LIMIT_SWEEP_INTERVAL=5m`
   (ADR 0060); ver [hml-deploy-9d36186.md](hml-deploy-9d36186.md).
2. **`/admin/v1/*` fora do rate limit** — resolvido: ganhou cota própria na
   fatia API-RATELIMIT-2; ver [hml-deploy-9d36186.md](hml-deploy-9d36186.md).
