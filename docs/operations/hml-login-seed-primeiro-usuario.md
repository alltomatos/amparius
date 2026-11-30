# Semear o primeiro usuário em hml (AUTH-01D.1-SEED)

Estado: **utilitário pronto, não executado na VPS**. Nenhum tenant, usuário
ou token foi criado em hml por este runbook; nenhum deploy foi feito.
Referências: `docs/operations/hml-login-publicacao.md` §4 (opção A), ADR 0048
§12.

## 1. Contexto

Em hml, com `ENABLE_DEV_ONBOARDING=false`, não existe caminho público para
criar o primeiro tenant/usuário: o onboarding de desenvolvimento está fechado
e `POST /v1/auth/bootstrap/complete` fica fechado no edge (`docs/operations/hml-login-publicacao.md`
§1 e §4). `cmd/seed-hml` é a opção A descrita ali: um utilitário que conecta
direto ao Postgres (nunca pelo edge), cria o tenant/empresa/estabelecimento/
usuário dono de forma idempotente e emite o token de bootstrap de uso único
que normalmente seria devolvido pelo onboarding.

## 2. Painel SaaS e client web: é o mesmo login

Não existe hoje um login de painel SaaS separado do client web para o
cliente do tenant. O painel de **plataforma** (`manager.amparius.com`,
`POST /admin/v1/auth/login`) é uma superfície diferente, de superadmin
cross-tenant, com emissor e tabelas próprios, e **continua desligada**
(responde `503`) porque exige TOTP obrigatório que ainda não foi
implementado (ADR 0048 §9). Isso não é afetado por este seed e não deve ser
contornado.

O "painel SaaS do cliente" citado no ADR 0048 (AUTH-01D.2) é a mesma rota
`/v1/auth/*` do client web (AUTH-01D.1); a tela de painel ainda não foi
construída nesta fatia, mas o backend que a sustenta já é o mesmo emissor de
tenant usado pelo login do client web. Logo, o token de bootstrap emitido
por este seed e a senha definida em `bootstrap/complete` servem para logar
em **ambos** quando a tela de painel existir — não há papel de plataforma
extra a conceder para isso. O papel de negócio do primeiro usuário é
`owner` (concedido automaticamente por `identity.create_onboarding`).

## 3. O utilitário: `cmd/seed-hml`

Build:

```powershell
go build -o seed-hml.exe ./cmd/seed-hml
```

Parâmetros (todos por flag ou variável de ambiente; **nenhum segredo por
argumento**):

| Variável/flag | Obrigatório | Observação |
| --- | --- | --- |
| `AMPA_SEED_POSTGRES_DSN` (só env) | sim | DSN do Postgres de hml. Use o papel `amparius_app` (NOSUPERUSER NOBYPASSRLS), o mesmo da API — `identity.create_onboarding`/`identity.complete_credential` são `SECURITY DEFINER`, então o papel de aplicação já é suficiente; não use o papel administrativo (`amparius`). |
| `SEED_OWNER_EMAIL` / `-owner-email` | sim | e-mail do primeiro dono. Nunca fixo no código. |
| `SEED_OWNER_NAME` / `-owner-name` | sim | nome do primeiro dono. |
| `SEED_TENANT_NAME`, `SEED_TENANT_DOCUMENT`, `SEED_COMPANY_*`, `SEED_ESTABLISHMENT_*`, `SEED_STREET`/`SEED_NUMBER`/`SEED_CITY`/`SEED_STATE`/`SEED_ZIP` | não | Têm default sintético de homologação; ajuste se hml precisar de um tenant com outro nome. |
| `-token-ttl` | não | Validade do token (default 24h, igual ao ADR 0048 §12). |
| `-reissue-token` / `SEED_REISSUE_TOKEN=true` | não | Só necessário se o token anterior expirou/foi perdido, ou para reemitir um token de `recovery` para um dono já ativo. Sem essa flag, reexecutar com o mesmo e-mail não duplica nada e não emite token novo se já existir um utilizável. |

Idempotência: a chave de onboarding é derivada do e-mail do dono
(`sha256("hml-seed/v1:" + email)`), então rodar o comando várias vezes para
o mesmo e-mail sempre resolve para o mesmo tenant/usuário — nunca cria um
segundo tenant. O token é de uso único; o valor cru só aparece nesta
execução, em stdout, e nunca é escrito em log, arquivo ou repositório.

## 4. Rodar na VPS via `docker run` na rede de staging

Sem abrir nenhuma rota nova no edge. Na VPS, dentro da rede do compose de
staging (`staging_default`), com a imagem da API já publicada (ou uma build
mínima do binário `seed-hml`):

```bash
# a partir do checkout em 719d6fa ou posterior, já com cmd/seed-hml
docker build -t amparius-seed-hml:local -f - . <<'EOF'
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /out/seed-hml ./cmd/seed-hml
FROM gcr.io/distroless/static-debian12
COPY --from=build /out/seed-hml /seed-hml
ENTRYPOINT ["/seed-hml"]
EOF

docker run --rm -it \
  --network staging_default \
  -e AMPA_SEED_POSTGRES_DSN='postgres://amparius_app:<senha-do-cofre>@postgres:5432/amparius?sslmode=disable' \
  -e SEED_OWNER_EMAIL='<email-do-dono>' \
  -e SEED_OWNER_NAME='<nome-do-dono>' \
  amparius-seed-hml:local
```

O token aparece só na tela do terminal interativo da VPS (`-it`, sem redirecionar
para arquivo). Copie-o imediatamente para o canal seguro combinado com o
dono da conta (nunca para chat, log ou ticket) e descarte a sessão de
terminal depois.

**Nunca** faça `docker run ... > arquivo.txt` nem rode isso em um pipeline de
CI/CD que grave stdout em log.

## 5. Concluir o bootstrap por túnel SSH (sem abrir rota no edge)

`POST /v1/auth/bootstrap/complete` continua fechado no edge (patch de
`hml-login-publicacao.md` §1). Para o dono definir a senha, abra um túnel
SSH até a porta da API já exposta só em loopback na VPS:

```bash
ssh -N -L 18080:127.0.0.1:18080 usuario@vps-staging
```

Com o túnel aberto, da própria máquina do dono (ou do operador acompanhando
por chamada), pelo navegador ou `curl` local:

```bash
curl -s -X POST http://127.0.0.1:18080/v1/auth/bootstrap/complete \
  -H 'Content-Type: application/json' \
  -d '{"token":"<token-impresso-pelo-seed>","password":"<senha-escolhida-pelo-dono>","companyId":"<company-id-impresso-pelo-seed>"}'
```

A resposta já devolve o primeiro par access/refresh (login automático), igual
ao contrato `docs/contracts/auth-login-v1.md`. A partir daí o dono loga
normalmente em `https://hml.amparius.com/login.html` (client web) com o
e-mail e a senha que definiu; o mesmo login serve o painel quando a tela
existir (§2).

Encerre o túnel (`Ctrl+C` no `ssh -N`) ao terminar. Nenhum segredo do token
deve permanecer em histórico de shell — prefira colar o comando sem
`history` habilitado, ou limpar o histórico da sessão depois.

## 6. Rollback

Este seed só insere linhas em `identity.tenant/company/establishment/
app_user/role/user_role/user_company/onboarding_request/credential_token` —
nenhuma migração, nenhuma mudança de schema. Para desfazer um seed de teste,
delete pelas FKs na mesma ordem usada em `cmd/seed-hml/seed_integration_test.go`
(`cleanup`), filtrando pelo `tenant_id` impresso pelo comando. Não é
necessário `goose down` nem rollback de imagem.

## 7. Evidência

```
go build ./...
go vet ./...
go test ./cmd/seed-hml/... -v -count=1
go test ./internal/modules/identity/... -count=1
```

Saída completa em `docs/qa/auth01d1-seed/evidencias.txt`, rodado contra um
Postgres 16 descartável local (migrado com `goose` até a versão 43, papel
`amparius_app` criado `NOSUPERUSER NOBYPASSRLS`) — nunca contra hml.
