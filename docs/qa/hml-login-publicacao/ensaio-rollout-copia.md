# Ensaio do rollout em copia restaurada nova (30/11/2026) - PARADO na etapa 3

Base: `main` e5fb5e6 (merge do PR #117). Nada de producao foi tocado alem de (a) `git merge --ff-only` do repo da VPS `/opt/amparius-staging` (c5af130 -> e5fb5e6, sem alteracoes locais) e (b) build da imagem nova `amparius-api:staging-e5fb5e6` (o container `staging-api-1` continua em `amparius-api:staging` = `staging-6947bf1`, id 7a84e2065b88). Saida bruta: `ensaio-rollout-copia-saida.txt`.

## Imagem (da main e5fb5e6)
- `docker build --check`: "Check complete, no warnings found". Dockerfile tem 2 estagios (build -> alpine final, `USER amparius`, `EXPOSE 8080`); nao tem alvos test/debug nem HEALTHCHECK (lacuna previa, fora deste escopo).
- `docker build --platform linux/amd64`: ok. `linux/amd64`, usuario `amparius`, 34,3 MB (anterior 32,7 MB).

## Backup novo (antes do ensaio)
`/opt/amparius-staging-backups/before-e5fb5e6-ensaio.JYvkjolh` (0700; arquivos 0600). `sha256sum -c`: `amparius.dump`, `amparius_control.dump`, `globals.sql` = OK. Restore na copia: contagens iguais (celula 65 tabelas/191 linhas; control 12/28).

## Na copia (container isolado, nenhuma porta publicada)
| Verificacao | Resultado |
| --- | --- |
| `control-app-role.sh apply` (1a execucao) | papel criado: `rolsuper=f rolbypassrls=f rolcreatedb=f rolcreaterole=f rolcanlogin=t rolreplication=f`, conn limit 20; 11 objetos com os GRANTs da 0002/0003; `auth.env` 0600 com a linha do DSN (valor nao exibido) |
| 2a execucao | rc=0; `auth.env` com o mesmo SHA-256 (senha nao rotacionada) |
| goose celula (arquivos e5fb5e6) | 35 -> 43, `0037..0043` OK, sem 0036 |
| goose control | 3 -> 4; a 0004 concedeu `reporting.*` ao papel (ele ja existia) |
| `apply` depois do goose | rc=0; `status`: 15 objetos (11 entitlement + 4 reporting) |
| `pg_roles` | `amparius_app` e `amparius_control_app`: rolsuper=f, rolbypassrls=f |
| API da imagem nova (ENABLE_DEV_ONBOARDING=true, como hml) | sobe; `/healthz` 200; `/readyz` 200 (object_storage, postgres, rabbitmq, redis ok) |
| `POST /v1/auth/login` inexistente (2 e-mails) | 401 `INVALID_CREDENTIALS` identico (so muda o traceId) |
| `POST /v1/auth/refresh` e `/logout` com token invalido | 401, 401 (sem 5xx); login com corpo vazio 400 |
| **`GET /v1/companies` sem token** | **404 `404 page not found` (esperado 401)** |
| `GET /v1/companies/{id}/entitlements` sem token | 404 |
| 5xx nos logs | 0 |

## Falha encontrada (causa)
Em `cmd/api/main.go`, com `ENABLE_DEV_ONBOARDING=true` (como hml roda hoje) a API usa o ramo de desenvolvimento: **nao registra `GET /v1/context`, `GET /v1/companies` nem as rotas de entitlement** (so no ramo else, linhas ~262-290), e trata falha do control plane so com warning ("control plane de entitlement indisponivel"). Logo, mesmo com o edge correto, o seletor de empresa do login web (`GET /v1/companies`) responderia 404 em hml.

## Variante na copia: `ENABLE_DEV_ONBOARDING=false` (APP_ENV=development mantido)
`/readyz` 200; login inexistente 401 `INVALID_CREDENTIALS`; **`GET /v1/companies` sem token 401; `GET /v1/context` sem token 401**; `/_dev/` 404. Este ramo exige o DSN do control plane (conecta ao subir): comprova papel e GRANTs. Efeito colateral: somem as rotas `/_dev/*` da API (inclusive no loopback 18080); quem usa `/_dev/*` na VPS (scripts de homologacao, bootstrap/onboarding de desenvolvimento) deixa de funcionar.

## Remocao da copia
Containers (`rt-api`, `rt-rabbit`, `rt-redis`, `rt-curl`, `amparius-staging-restoretest` com `-v`), rede e temporarios removidos. Confirmado: 0 containers, 0 redes, 0 `/tmp/amparius-*`. hml no ar inalterado: mesmos uptimes, goose 35/3, `/healthz` 200, `/readyz` 200, `login.html` 404, `staging-api-1` na imagem anterior.
