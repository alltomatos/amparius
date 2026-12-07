# RBAC fatia 3 em homologação

Pré-publicação em 07/12/2026. API 3ba0d7e08ad790659218397bc98e74e8138c3cbc e web 5069e9105a14c234cc656408fae0ebf69c77fa5f chegaram a main por fast-forward de db747e7, preservando a ordem original.

## Evidência local

- go vet ./internal/... passou.
- Goose aplicou até 0067 em PostgreSQL 16 descartável. O papel amparius_app foi criado com NOSUPERUSER e NOBYPASSRLS.
- go test ./internal/modules/identity -count=1 retornou ok em 38.542s.
- npm test em web/staging/app passou com 51 testes Node e 193 Vitest. npm run build passou, incluindo os tetos gzip.
- A execução direta de node --test para os arquivos versionados em web/staging, a partir da raiz do repositório, retornou 159 testes, 153 aprovados e 6 falhas de resolução de caminhos e aliases. O parecer web registra as mesmas falhas no commit-base.
- docker build --check --platform linux/amd64 . passou sem avisos. A imagem local amparius-api:staging-3ba0d7e tem digest sha256:6142c14e112b93934ddf4ebf3213377325fa226eb4a3358af82002d3b60eca71, arquitetura linux/amd64 e 9.707.917 bytes.

## Artefatos candidatos e bloqueios

O build local gerou os arquivos abaixo. Os hashes se referem ao candidato local.

| Arquivo | Bytes | SHA-256 |
| --- | ---: | --- |
| app/index.html | 965 | 43fcfc22f8a22809e1795f03701d6eb2a953c8cfdaac5ec79152ce886ac14b8b |
| app/dist/app-XBNVO5Q7.js | 12289 | c9243d926a88c1bd97e98a3f2d8f070b843627d792a2e9897d32deb86e0c03fd |
| app/dist/app-b551cf870eda.css | 44258 | b551cf870edadb6a9bab5de7c86b025b6fcf690cfc53cee28ce74329b4d48314 |
| app/dist/Activation-F6YAM4ZW.js | 4553 | f24a251d63aafe683408fe292f4080b2dcf63b2659ced4cc5c0ab52be3cfa602 |
| app/dist/AccessAdmin-Y4GSCXUG.js | 24760 | 74542a3312b328378dde0de56aab9e207bbb1e6a1a963036f317ef68a8f8e860 |
| client-api.js | 30912 | 2a0f4f5ef7bb3feb89c228e9178e77754d598e29f88ebba4b52f6cd9add78768 |
| auth-session.js | 10644 | 3129338f4ef3ae141e9b845b69f56990c03e0098e45dc355987a67471d57feb3 |

A allowlist do Caddy ativo para POST em /v1/identity/users/<uuid>/… não contempla reset-password. A sonda sem autenticação retornou 404. O pacote também inclui um JSON de ajuda derivado de docs/userguide/erp-acessos-usuario-convidar.md que ainda referencia POST /v1/auth/invite. Os bundles JS estão livres dessa referência.

## Estado da VPS e rollback

A API anterior 95579c0 continuava ativa e o Goose estava em 66. /healthz e /readyz responderam HTTP 200 na pré-checagem. A publicação, o backup pré-migração e a validação pública dos hashes estão pendentes.

Antes do corte, guardar e verificar o dump, ensaiar 0067 numa restauração isolada e preservar o contêiner 95579c0, a pasta app do web eb5b3b8, os arquivos compartilhados da raiz e a configuração do Caddy. Em caso de falha, reverter API, web e borda na mesma janela de manutenção, manter a migração forward-only e repetir as sondas. O rollback é um plano para o próximo corte e ainda precisa de ensaio.
