# Publicação em hml do main `9d36186` — API-RATELIMIT-2 (PR #190)

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-9d36186`
(`sha256:6071dd7409945b6a827ef1290f7202901d595059b12bf880926846e820ca1ed9`).
Produção (`app.amparius.com`) não foi tocada. Imagem anterior `61ab1b7` foi
parada e preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `9d36186` (merge do PR #190). Fecha as lacunas da
fatia anterior: varredura de fundo e teto de chaves do limitador, cota própria
para `/admin/v1/*` e correção da leitura de `X-Forwarded-For`. Bancos: Goose
66 na célula e 4 no control plane, sem migration. Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`.

Referências: [ADR 0060](../adr/0060-rate-limit-geral-api.md),
[parecer da fatia](../qa/api-ratelimit-2-parecer.md) (APROVADO) e
[registro da fatia anterior](hml-deploy-61ab1b7.md).

## 1. Configuração

| Item | Valor |
| --- | --- |
| `RATE_LIMIT_MAX_KEYS` | `50000` (teto de chaves por `Limiter`; `<=0` desativa) |
| `RATE_LIMIT_SWEEP_INTERVAL` | `5m` (varredura de fundo; `<=0` desativa, poda por revisita continua valendo) |
| `/admin/v1/*` | passou a ter cota própria de rate limit |
| Proxy confiável | `AUTH_TRUSTED_PROXY_CIDRS=172.20.0.1/32` |

## 2. Provado nesta publicação

| Item | Resultado observado |
| --- | --- |
| `healthz` / `readyz` | 200 |
| `/_dev/` | 404 |
| `/admin/v1` em contêiner isolado na VPS, cota de 2 leituras | as duas primeiras 503; a 3ª chamada 429 `RATE_LIMITED` com `Retry-After: 60` |
| Após esgotar a cota | `/healthz` 200 e login com corpo vazio 400 |
| Endpoint público de tetos sem token | 401 |
| Logs da varredura | zero erros |
| Testes locais | `clientip`, `http` e `ratelimit` PASS |
| Proxy confiável | confia em `172.20.0.1/32` |

## 3. Não provado em hml

1. `X-Forwarded-For` observado no upstream e IP efetivo em hml. A conclusão de
   que o Caddy descarta o XFF de peers não confiáveis vem da configuração e da
   documentação do Caddy, **não de observação**.
2. Login válido e leitura autenticada reais.
3. Fluxo administrativo autenticado pela borda pública.
4. Demais rotas `/v1/auth/*`.
5. Comportamento com várias réplicas.
6. Carga real e esgotamento do teto de 50.000 chaves.

## 4. Rollback preservado (não executado)

```
docker stop amparius-staging-api-live-9d36186
docker start amparius-staging-api-live-61ab1b7
```

Depois, conferir `/healthz` e `/readyz`.
