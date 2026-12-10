
### 7.1 Correção do limitador publicada (ede85fe) — 10/12/2026

- Commit `ede85fe5d19f86cfdbb6b822e8194b96136ace15` (PR #291; só `internal/platform/http/ratelimit.go` e teste mudam; migrations e web inalterados, Goose 72). Imagem `amparius-api:staging-ede85fe` (linux/amd64, 9,7 MB, usuário `amparius`, `docker build --check` sem avisos), `BUILD_COMMIT=ede85fe`.
- API `amparius-staging-api-live-ede85fe` na porta 18085 (`/version` interno `{"commit":"ede85fe"}`); `cutover.sh` com guardas OK (ativo `a771e280…`, renderizado `1a5fced1…`). Contêiner anterior `…019420d` (18084) mantido no ar.
- Pós-corte: `/healthz` 200, `/readyz` 200 (postgres, redis, rabbitmq, object_storage ok), manager 200, `/_dev/`, `/v1/context`, `/painel/` 404.
- Smoke com limitador ligado (`X-Ratelimit-Limit: 600`), tenant `DEMO FICTICIO Sem Empresa 1210`: login restrito; `GET /v1/identity/company` 200 `{"hasCompany":false}`; módulos visíveis 200 `[]`; `GET /v1/finance/titles` 409 `TENANT_COMPANY_NOT_REGISTERED`; `POST /v1/identity/companies` (CNPJ fictício 99.888.777/0001-00, Idempotency-Key) 201; replay 201 com mesmo `companyId`; `POST /v1/auth/refresh` com `companyId` → `restricted:false`, `companyId` preenchido; título 200 após promoção.
- Isolamento: tenant A (Amparius) × tenant B (DEMO): `POST …/companies/{id do outro}/establishments` → 404 `COMPANY_NOT_FOUND` nos dois sentidos.
- Rollback: `cutover.sh rollback` (PREVIOUS = `pub-260-ede85fe/Caddyfile.previous`, hash `a771e280…`) volta à 019420d (18084).
- Não verificado: navegador/UI (item 17) → Testador.
