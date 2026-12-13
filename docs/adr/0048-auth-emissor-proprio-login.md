# ADR 0048 — Emissor próprio de credencial: login, sessão, revogação e escopo tenant×empresa

Status: aceito · 27/11/2026 · AUTH-01A (issue #103) · referencia ADRs 0007,
0022, 0024, 0030, 0038, 0040, 0047

## Contexto

O ADR 0024 (HARDEN-01A) já entregou a fronteira de autorização de produção:
`auth.OIDCVerifier`, `auth.MFAVerifier`, `auth.RolePolicy`, `auth.Require`,
`identity.Repository.ResolveSubject`, `identity.user_company` e o pacote
`auth.PlatformService`/`RequirePlatform` (ADR 0040) para `/admin/v1`. O que
não existe é quem emite e valida a credencial: não há provedor OIDC
configurado, nenhum usuário tem senha, e o ADR 0038 registra o bloqueio atual
— `cmd/api` não injeta `Authenticator`, então toda rota de produção responde
`503 AUTHENTICATION_UNAVAILABLE` por falha fechada. O usuário criado pelo
onboarding (`migrations/0009_identity_onboarding.sql`) fica `pending_auth` e
não tem como se autenticar.

Pedido de Ronaldo em 27/11/2026: painel SaaS (control plane/manager), cliente
web e cliente desktop Rust exigem login, com RLS e permissões. OIDC externo e
MFA seguem **adiados por decisão do usuário, mas somente para o login comum
de tenant** (clientes web/desktop e painel SaaS do cliente) — não há
orçamento/prioridade para integrar um IdP agora nessa camada. MFA de
`platform_admin` **não está incluído nesse adiamento** (ver §9): já é
obrigatório por ADR 0040 e pelo código vigente, antes mesmo deste ADR existir.
A costura (`OIDCVerifier`, `MFAVerifier`, `PlatformVerifier`) permanece: ela
foi desenhada para ser agnóstica de provedor, então um emissor próprio pode
implementá-la sem reabrir o ADR 0024.

Revisão de 27/11/2026 (parecer do Analista de Sistemas sobre a branch
`docs/auth-01a-login`, commit `e4d8635`): acrescenta a seção 5 (resolução de
tenant no login, lacuna bloqueante identificada no parecer) e explicita em §9
que o MFA de plataforma é inegociável. Sem essas duas correções o desenho não
era implementável como estava — `app.amparius.com` é domínio único e o
handler de login não tinha como descobrir o tenant antes de ler
`identity.app_user` sob RLS.

Este ADR é **somente desenho**: nenhum código de produção é alterado aqui.
AUTH-01B implementa.

## Decisão

### 1. Emissor próprio, mesma costura

O Amparius passa a ser seu próprio "provedor OIDC" para efeito de contrato: um
serviço interno (`internal/platform/auth/issuer` ou adaptador em
`internal/modules/identity`) implementa `auth.OIDCVerifier` (tenant) e
`auth.PlatformVerifier` (plataforma) validando um JWT assinado pelo próprio
Amparius em vez de delegar a um IdP externo. **Nenhuma interface do ADR 0024
muda**: `auth.Service`, `auth.Require`, `auth.RolePolicy`,
`identity.ResolveSubject` e `identity.user_company` são reaproveitados como
estão. Isso confirma, na prática, que a costura do ADR 0024 era
provedor-agnóstica, como prometido.

Dois emissores completamente separados, sem chave ou tabela compartilhada:

- **Emissor de tenant** (`app.amparius.com`): `iss = "amparius-saas"`,
  credenciais em `identity.*` (banco da célula, sob RLS por tenant).
- **Emissor de plataforma** (`manager.amparius.com`, ADR 0040): `iss =
  "amparius-platform"`, `aud = "manager"`, credenciais em `platform.*` no
  **control plane** — nunca na célula, porque `platform_admin` não pertence a
  nenhum tenant (ADR 0040 decisão 1).

### 2. Modelo de credencial e armazenamento

**Tenant (banco da célula, schema `identity`):**

- `identity.app_user` ganha `password_hash text`, `password_algo text`
  (`'argon2id:v1'`, versionado para permitir reforço de parâmetros sem
  reescrever o contrato), `password_updated_at timestamptz`,
  `failed_attempts int NOT NULL DEFAULT 0`, `locked_until timestamptz`.
  Nenhuma coluna nova é lida sem RLS; todas pertencem à mesma tabela já
  isolada por tenant.
- `identity.refresh_token`: `id`, `tenant_id`, `user_id`, `family_id` (agrupa
  a cadeia de rotação), `token_hash` (SHA-256, não o token cru — mesmo padrão
  do cache de autenticação do relay, ADR 0022 §2), `issued_at`, `expires_at`,
  `rotated_at`, `revoked_at`, `revoked_reason`. RLS por `tenant_id`.
- `identity.login_audit`: `id`, `tenant_id`, `user_id`, `result`
  (`success|invalid_credentials|locked|password_expired_policy|mfa_required`),
  `at`. Sem e-mail, sem IP crú, sem token, sem senha — ver §11.
- `identity.credential_token`: tabela única para o token de uso único de
  **bootstrap** e de **recuperação de senha** (§12/§13): `id`, `tenant_id`,
  `user_id`, `token_hash`, `purpose` (`bootstrap|recovery`), `expires_at`,
  `consumed_at`.

**GRANT por coluna (AGENTS.md §4, mesmo padrão do FIN-02A/#99):**
`amparius_app` já tem `GRANT SELECT` em `identity.app_user` desde a migration
0009. A migration de AUTH-01B (próximo número livre em `migrations/`, hoje
`0041`) adiciona:

```sql
GRANT UPDATE (password_hash, password_algo, password_updated_at,
    failed_attempts, locked_until, status, auth_subject)
    ON identity.app_user TO amparius_app;
```

Nenhum `UPDATE` amplo na linha; a aplicação nunca ganha permissão de alterar
`email`, `tenant_id` ou `name` pelo caminho de autenticação.

**Plataforma (control plane, schema novo `platform`, mesma lógica do
`entitlement` do ADR 0038):** `platform.admin_user` (`id`, `email`,
`password_hash`, `password_algo`, `totp_enrolled boolean`, `status`,
`created_at`), `platform.admin_refresh_token` e `platform.admin_login_audit`
— réplicas estruturais das tabelas de tenant, mas vivendo no control plane
porque `platform_admin` não é RLS-isolável por tenant (não tem tenant).

### 3. Hash de senha

`argon2id` com parâmetros versionados em `password_algo` (permite subir custo
depois sem migrar dado: ao validar, se `password_algo` for uma versão antiga
mas a senha estiver correta, o backend re-hasheia com os parâmetros atuais no
mesmo UPDATE). Parâmetros iniciais propostos: memória 19 MiB, iterações 2,
paralelismo 1 (baseline OWASP atual) — ajustável sem ADR, pois é parâmetro
operacional, não arquitetural.

### 4. Tokens

- **Access token**: JWT `EdDSA` (Ed25519), `kid` no header identifica a chave
  ativa. Claims: `iss`, `sub` (= `identity.app_user.id`, nunca e-mail),
  `tenant_id`, `company_id`, `roles`, `iat`, `exp`, `jti`. TTL proposto:
  **10 minutos**. O emissor de plataforma usa claims equivalentes sem
  `tenant_id`/`company_id` (ADR 0040 decisão 1: plataforma não carrega
  escopo de tenant) e `aud = "manager"`.
- **Refresh token**: opaco, 256 bits aleatórios, nunca JWT. O cliente guarda o
  valor cru; o servidor guarda só `SHA-256(valor)` — o mesmo princípio do
  cache de autenticação do relay (ADR 0022 §2: "o token bruto nunca é
  serializado"). TTL proposto: 30 dias, renovado a cada rotação (janela
  deslizante) até logout/revogação explícita.
- **Chave de assinatura**: referência opaca ao cofre/KMS (`key_id`), nunca em
  banco ou log — mesma regra do ADR 0024 (nada de segredo em log) e do padrão
  de certificado do `docs/ENGINEERING.md` (§ "Certificados nunca armazenam
  senha..."). Rotação por `kid`: o verificador aceita a chave pública do `kid`
  corrente e da anterior durante a janela de sobreposição, nunca uma chave
  desconhecida.

### 5. Resolução de tenant no login

O login de tenant (`POST /v1/auth/login`) recebe `{email, password,
companyId}` sem `tenantId`: `app.amparius.com` é domínio único e o usuário
não sabe (nem deve saber) o identificador do próprio tenant. Isso colide com
a regra de `AGENTS.md` de que nenhum código roda sem `app.tenant_id` no
contexto — e com o schema atual, que só garante `UNIQUE (tenant_id, email)`
(`migrations/0009_identity_onboarding.sql:19-20`), nunca `UNIQUE(email)`
global. O handler precisa descobrir o tenant **antes** de poder usar o
caminho normal protegido por RLS.

**Mecanismo:** uma função `SECURITY DEFINER` dedicada e mínima,
`identity.resolve_login_candidates(p_email text)`, no mesmo padrão já usado
por `identity.create_onboarding` (mesma migration 0009): dono é o papel de
migração, que ignora RLS por ser dono das tabelas (RLS não é forçada sobre o
dono por padrão) — não é necessário `BYPASSRLS` na role da aplicação, e esta
**continua sem esse atributo**. A função devolve só o mínimo necessário para
autenticar, nunca `email`, `name` ou qualquer outra coluna:

```sql
CREATE FUNCTION identity.resolve_login_candidates(p_email text)
RETURNS TABLE (
    tenant_id uuid, user_id uuid, password_hash text, password_algo text,
    status text, failed_attempts int, locked_until timestamptz
)
LANGUAGE sql SECURITY DEFINER SET search_path = identity, public
AS $$
    SELECT tenant_id, id, password_hash, password_algo, status,
           failed_attempts, locked_until
      FROM identity.app_user
     WHERE email = lower(btrim(p_email));
$$;

REVOKE ALL ON FUNCTION identity.resolve_login_candidates(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.resolve_login_candidates(text) TO amparius_app;
```

`amparius_app` não ganha `GRANT SELECT` ampliado em `identity.app_user` por
e-mail — continua lendo a tabela só sob RLS, como hoje. Nenhum papel da
aplicação ganha `BYPASSRLS`.

**Fluxo:**

1. 0 linhas (e-mail não existe em nenhum tenant): o handler ainda executa uma
   verificação `argon2id` contra um hash fixo de "isca" (constante de
   configuração, nunca um hash real) para manter o custo de CPU parecido com
   o caso de senha errada, e responde `401 INVALID_CREDENTIALS`.
2. 1 linha: fluxo normal — verifica a senha contra esse hash; se correta,
   `SET app.tenant_id` para esse tenant e segue pelo caminho já existente
   (bloqueio, vínculo com `companyId` via `identity.user_company`, emissão de
   token). Caso comum (>99% dos logins).
3. N > 1 linhas (mesmo e-mail em tenants diferentes — permitido pelo schema,
   já que a unicidade é por tenant): o handler verifica a senha contra cada
   hash candidato, em ordem, até achar exatamente um que bata; autentica
   nesse tenant sem nunca responder ao cliente quais ou quantos tenants
   existem para aquele e-mail. Zero ou mais de um candidato batendo (senha
   igual reaproveitada em contas distintas) responde o mesmo
   `401 INVALID_CREDENTIALS` genérico.

**Anti-enumeração:** a resposta e o código HTTP são idênticos para e-mail
inexistente, senha errada e qualquer condição de resolução — `ACCOUNT_LOCKED`/
`ACCOUNT_PENDING_AUTH` só aparecem **depois** que exatamente um tenant foi
resolvido por senha correta, nunca antes. O tempo de resposta não é
matematicamente constante (o caso N>1 roda mais de uma verificação
`argon2id`), mas N>1 é raro e pequeno na prática, então não é um oráculo
confiável de enumeração — risco residual registrado, não eliminado por
desenho.

**Rate-limit:** além do `failed_attempts` por usuário (que só existe depois
que um tenant foi resolvido), um rate-limit por `IP + e-mail` normalizado
(Redis, sliding window, mesma defesa em profundidade do §10) cobre o caso de
e-mail inexistente, que não tem contador em banco.

**Impacto no contrato:** `POST /v1/auth/login` ganha `tenantHint` **opcional**
(slug/código curto do tenant), usado só quando o chamador já sabe o tenant
(ex.: link de convite/onboarding que fixa o tenant explicitamente, §12) para
pular a resolução por e-mail; ausente na maioria das chamadas. Convite
(`/v1/auth/invite`) e bootstrap já fixam `tenant_id` pelo contexto autenticado
de quem convida — só o login "frio" precisa de resolução por e-mail.

**Critério de aceite de teste (PostgreSQL descartável, AUTH-01B/C):** com
dois tenants e o mesmo e-mail em ambos, (a) `identity.resolve_login_candidates`
devolve exatamente 2 linhas; (b) o papel `amparius_app` não tem `BYPASSRLS`
(`SELECT rolbypassrls FROM pg_roles WHERE rolname = 'amparius_app'` é falso) e
um `SELECT` direto em `identity.app_user` sem `app.tenant_id` configurado
continua devolvendo 0 linhas; (c) a função nunca expõe `email` ou `name`; (d)
login com a senha certa autentica no tenant certo sem o cliente nunca ver
quantos tenants existiam para aquele e-mail.

### 6. Endpoints (tenant)

`POST /v1/auth/login`, `POST /v1/auth/refresh`, `POST /v1/auth/logout`,
`POST /v1/auth/revoke` (revoga todas as sessões do usuário — uso
administrativo/self-service em caso de suspeita de comprometimento). Contrato
completo em `docs/contracts/auth-login-v1.md`.

### 7. Sessão, rotação e revogação

Rotação de refresh token com **detecção de reuso** (igual ao padrão
recomendado pela OWASP para refresh rotativo, já citado no pedido de
Ronaldo): cada `refresh` consome o token atual e emite um novo na mesma
`family_id`; usar um token já rotacionado revoga **toda a família** e grava
`login_audit` com `result=refresh_reuse_detected` — tratado como possível
token roubado, não como erro de concorrência. **Exceção:** rotação perdida
dentro da janela de corrida entre abas do mesmo usuário não é reuso — ver
"Emenda de 13/12/2026 — janela de corrida do refresh", ao final.

`logout` revoga só o refresh token da sessão atual. `revoke` (autenticado,
exige a própria senha ou é disparado pelo admin SaaS) revoga todas as famílias
do usuário. Access tokens não entram em blocklist nesta fatia — a defesa é o
TTL curto (10 min); revogação "imediata" de access token (ex.: desligamento de
funcionário) depende de um blocklist com TTL ≤ TTL do access token e é
**decisão aberta** (§ Lacunas, item 4).

### 8. Escopo tenant×empresa

Login não exige mais `companyId` explícito no corpo desde AUTH-01D.0 (§16):
quando informado, continua validado contra `identity.user_company` antes de
emitir o primeiro token, igual ao que `auth.Service.Authenticate` já faz hoje
para token OIDC; quando ausente, o servidor resolve pela senha e pelo vínculo
persistido (§16) — nunca existe "sessão sem empresa". Troca de
empresa **não exige novo login**: `POST /v1/auth/refresh` aceita
`companyId` opcional; o servidor valida o novo `companyId` contra
`identity.user_company` e emite um access token para a nova empresa mantendo
o mesmo refresh token (mesma família). Isso cobre "escopo tenant×empresa"
sem introduzir um terceiro tipo de token.

### 9. Separação do painel de plataforma

`POST /admin/v1/auth/login` e `/admin/v1/auth/refresh` vivem só no domínio
`manager.amparius.com`/control plane, com chave de assinatura própria
(`kid` disjunto do emissor de tenant) e tabela própria (`platform.*`). Um
token de tenant jamais passa em `auth.PlatformService.Authenticate` e
vice-versa — eles nem compartilham o par de chaves, então um JWT de tenant é
rejeitado na verificação de assinatura antes de qualquer checagem de claim.

**MFA de plataforma (decisão, não adiamento):** diferente do tenant,
`platform_admin` **mantém MFA obrigatório desde o início**, via TOTP
(RFC 6238) **auto-hospedado** — não é "MFA externo" (não depende de IdP
terceiro), então não conflita com o pedido de adiar integração externa. A
justificativa é o raio de impacto: `platform_admin` lê e escreve
cross-tenant (ADR 0040); um emissor sem MFA nesse papel é um ponto único de
falha para todos os tenants. Semente TOTP fica envelope-encriptada com chave
do cofre/KMS (nunca em texto puro no banco), idealmente delegada ao engine
TOTP do Vault corporativo quando disponível — ver Lacuna 1 para confirmação.

**Não é divergência, é obrigação já existente:** o TOTP obrigatório para
`platform_admin` não é uma decisão nova deste ADR — já é exigido pelo ADR
0040 (decisão 1) e pelo código vigente (`internal/platform/auth/platform.go`:
`PlatformService.Authenticate` rejeita `identity.MFA == false` e
`RequirePlatform` falha fechado). O adiamento de MFA pedido por Ronaldo vale
só para o login comum de tenant, clientes web/desktop e o painel SaaS do
cliente — nunca para `platform_admin`. Consequência prática para AUTH-01B:
**se o TOTP (emissão, verificação, matrícula de semente) não entrar junto com
o emissor próprio, `/admin/v1/auth/login` não é publicado** — continua
respondendo `503`, exatamente como hoje. Não há adaptador que force
`MFA == true` sem TOTP real, nem relaxamento de `RequirePlatform` para
contornar a ausência de MFA nesta fatia — **exceto a válvula de ambiente da
emenda de 30/11/2026** (ver "Emenda de 30/11/2026" abaixo), fail-closed por
padrão e em produção, e removida como gatilho antes de qualquer cliente
real.

### 10. Bloqueio por tentativas e rate-limit

`failed_attempts`/`locked_until` em `identity.app_user` (e equivalente em
`platform.admin_user`) são a fonte de verdade e **nunca falham aberto**: se o
Redis de rate-limit estiver indisponível, o login continua funcionando
(bloqueio por IP é defesa em profundidade, não obrigatória), mas o contador em
Postgres por usuário é sempre consultado e nunca contornado. Proposta de
parâmetros: 5 tentativas inválidas em 15 minutos bloqueiam a conta por 15
minutos; sucesso zera o contador. Rate-limit complementar por IP/e-mail em
Redis (sliding window) é defesa adicional contra força bruta distribuída, não
substitui o contador em banco.

### 11. Auditoria sem PII

`login_audit`/`admin_login_audit` gravam `user_id` (UUID opaco), nunca e-mail,
senha, token ou IP crú — consistente com o ADR 0024 (nada de subject/e-mail
em log) e o ADR 0030/contrato `docs/contracts/audit-lgpd-v1.md`. Tentativa com
e-mail **desconhecido** não gera linha em `login_audit` (tabela é RLS por
tenant e tenant é desconhecido nesse caso); ela só alimenta o rate-limit por
IP no Redis, para não abrir um caminho de enumeração de contas via auditoria.

### 12. Bootstrap do primeiro usuário (pending_auth → active)

Sem provedor de e-mail integrado ainda, o convite **não depende de envio de
e-mail nesta fatia**: `identity.create_onboarding` (ou um wrapper síncrono)
passa a devolver, na própria resposta HTTP de criação, um token de uso único
(`identity.credential_token`, `purpose='bootstrap'`, TTL curto — proposto 24h)
atrelado ao `owner_user_id`. Quem chamou o onboarding (o próprio formulário de
cadastro, no mesmo fluxo síncrono) usa esse token imediatamente para levar o
usuário à tela "defina sua senha" — `POST /v1/auth/bootstrap/complete` com
`{token, password}` define `password_hash`, muda `status` para `active` e já
devolve o primeiro par access/refresh (login automático). Convidar um colega
depois do onboarding (owner já autenticado) é o mesmo mecanismo via
`POST /v1/auth/invite`, mas a entrega do link ao convidado é manual
(copiar/colar) até existir envio de e-mail — ver Lacuna 2.

### 13. Recuperação de senha — desenho, entrega adiada

Mesma primitiva de token de uso único (`purpose='recovery'`).
`POST /v1/auth/recovery/request` com `{email}` sempre responde `202`
independente de o e-mail existir (evita enumeração) e gera o token quando o
usuário existe; `POST /v1/auth/recovery/complete` com `{token, password}` tem
semântica idêntica ao bootstrap. **O envio do token por e-mail está fora desta
fatia** — não há provedor de e-mail integrado — então `recovery/request`
nesta entrega inicial não tem canal de entrega: o contrato já existe para
quando um provedor for escolhido, mas o endpoint começa **desabilitado por
configuração** (responde `503 RECOVERY_UNAVAILABLE`) até AUTH-01B ligar um
canal de entrega. Isso evita publicar um fluxo de recuperação sem forma de o
usuário realmente receber o token.

### 14. Migração dos handlers `/_dev/*`

`internal/platform/http/server.go` já isola rotas dev-only por
`DevelopmentMode` (`cfg.Env == "development" && cfg.EnableDevOnboarding`, ver
`cmd/api/main.go:143`) — então nada hoje expõe `/_dev/*` em homologação/
produção por acidente; não é necessário um novo mecanismo de ocultação, só
migrar os handlers. Cada handler listado abaixo passa a ser registrado também
como `httpserver.AuthenticatedRoute` com a permissão já definida em
`auth.Permission` (ADR 0024), usando o principal/tenant/company que
`auth.Require` já injeta no contexto — os handlers de negócio não mudam de
assinatura, porque já esperam tenant/company via `context.Context`, não via
header dev:

`internal/modules/catalog/http.go`, `internal/modules/finance/http.go`,
`internal/modules/funeral/{contract,http,journey,schedule,service_order}_http.go`,
`internal/modules/party/{deceased,family_link,http,legal_entity}_http.go`.

`cmd/api/main.go` passa a construir `auth.Service`/`auth.PlatformService` com
o emissor próprio (via `OIDCVerifierFunc`/`PlatformVerifierFunc` chamando o
verificador JWT interno) em vez de deixar `Authenticator`/`PlatformAuthenticator`
como `nil`. As rotas `/_dev/*` continuam existindo só para o ciclo de
desenvolvimento local, sem tráfego de homologação/produção.

### 15. Cache offline de permissões no desktop

O cliente desktop Rust (AUTH-01D) reaproveita o **padrão** do ADR 0022 (envelope
assinado Ed25519, versão monotônica, TTL, fail-closed na expiração), mas com
um `key_id` próprio do principal de usuário — **não** a mesma chave do
snapshot de enforcement/entitlement do relay, que tem outro dono e outro ciclo
de rotação (ver Lacuna 6). O desktop faz login online (mesmos endpoints de
`/v1/auth`), recebe o access/refresh token normalmente e, adicionalmente, um
snapshot assinado de permissões efetivas (papéis + empresas permitidas) para
uso **enquanto offline**. Offline, o desktop decide autorização local pelo
snapshot em cache; expirado o TTL sem renovação, bloqueia (fail-closed) —
nunca continua liberado indefinidamente. Dinheiro/fiscal feito offline segue
as regras gerais de idempotência e conflito já fixadas em `AGENTS.md` §4/§8 e
não são reabertas aqui.

### 16. AUTH-01D.0 — `companyId` opcional no login (Lacuna 1 do desenho de telas)

`docs/design/auth-01d-telas-login.md` §8.1 (Lacuna 1) aponta uma contradição:
o contrato de `POST /v1/auth/login` (§5/§8 acima) exige `companyId` no
primeiro `POST`, mas a tela só conhece as empresas do usuário **depois** de
autenticar — não há como preencher esse campo antes do primeiro envio quando
o usuário tem mais de uma empresa vinculada.

**Decisão:** `companyId` passa a ser **opcional** em `POST /v1/auth/login`
(mesmo padrão já usado por `POST /v1/auth/refresh`, §8). Ausente, o servidor
só resolve a empresa **depois** de validar a senha: com exatamente uma
empresa vinculada, autentica direto nela (sem mudança perceptível para o
caso comum); com mais de uma, devolve `200` com a lista real de empresas
(`{"status":"company_selection_required","companies":[...]}`, nenhum token
emitido) para o cliente reenviar o mesmo login com o `companyId` escolhido.

**Por que esta opção, não um endpoint `GET /v1/auth/companies?email=`
pré-autenticado (justificativa em 5 linhas):**

1. Qualquer endpoint que devolva "empresas deste e-mail" antes da senha abre
   um oráculo de enumeração novo: o formato/tamanho de uma lista real varia
   por conta, e disfarçar isso de forma indistinguível de um e-mail
   inexistente (mesmo número, mesmo "formato" de nomes plausíveis) é mais
   difícil de manter correto no tempo do que simplesmente não revelar nada.
2. A opção escolhida não introduz rota nova nem reforça lockout/rate-limit
   em paralelo: reaproveita exatamente o mesmo `POST /v1/auth/login` e a
   mesma defesa já descrita em §5 (hash decoy, `failed_attempts`,
   `locked_until`, rate-limit por IP+e-mail).
3. A lista de empresas só é revelada a quem **já provou** a senha correta
   para exatamente um tenant — nunca antes, nunca para outro tenant com o
   mesmo e-mail (§5, item 3) — consistente com o princípio geral deste ADR de
   que "o backend resolve pela senha e nunca expõe ambiguidade" (§5).
4. É estritamente aditivo ao contrato existente: um cliente que já envia
   `companyId` (app atual, integrações) continua funcionando sem alteração;
   só quem omite o campo passa a poder receber a resposta de seleção.
5. Não precisa de nenhuma infraestrutura nova (sem Redis adicional, sem
   tabela nova) — é lógica inteira dentro de `LoginService.afterPasswordMatch`
   mais uma função de leitura (`ListUserCompanies`) que já existe desde o
   AUTH-01A/B para `GET /v1/companies` pós-login.

**Mecanismo:** em `afterPasswordMatch` (depois de `ResolveSubject`, antes da
validação de `companyAllowed`), `companyID == uuid.Nil` (não informado) é
tratado assim: zero empresas vinculadas → `ErrCompanyNotAllowed` (mesmo erro
de hoje); uma empresa → resolve sozinho; mais de uma → grava
`RecordLoginSuccess` (a senha foi provada) e `login_audit` com o resultado
dedicado `company_selection_required` (migration 0043, que estende o
`CHECK` de `identity.login_audit.result`), e devolve
`*CompanySelectionRequiredError{Companies}` — nunca um erro de credencial,
nunca um `SessionResult` com token.

**Anti-enumeração preservada:** o novo ramo só é alcançado depois do mesmo
laço de verificação de senha do §5 (incluindo o hash decoy para e-mail
inexistente); e-mail inexistente ou senha errada continuam devolvendo o
mesmo `ErrInvalidCredentials` de sempre, com ou sem `companyId` informado —
a ambiguidade de empresas nunca é revelada antes da senha correta.

**Impacto no contrato:** `docs/contracts/auth-login-v1.md` documenta
`companyId` como opcional em `POST /v1/auth/login` e a nova forma de
resposta `200 company_selection_required`, cross-referenciando esta seção.

**Critério de aceite de teste (PostgreSQL descartável, AUTH-01D.0):** (a)
usuário com uma única empresa autentica com sucesso sem informar
`companyId`; (b) usuário com duas empresas, senha correta, `companyId`
ausente recebe a lista real das duas empresas, nenhum token, e uma linha de
auditoria `company_selection_required`; (c) senha errada ou e-mail
inexistente, `companyId` ausente, continuam devolvendo o sentinel genérico,
nunca a lista de seleção; (d) dois tenants com o mesmo e-mail, cada um
tornado ambíguo independentemente, nunca cruzam empresas na lista devolvida
para a senha de cada um.

## Consequências e limites

- Nenhuma interface do ADR 0024/0040 muda; o custo de ter desenhado a costura
  provedor-agnóstica se paga aqui.
- `auth.Service`/`auth.PlatformService` precisam de um ajuste pontual em
  AUTH-01B: o gate hoje exige `MFAEnabled`/`identity.MFA == true`
  incondicionalmente. Como o tenant adia MFA, é necessário introduzir uma
  política explícita (`auth.MFAPolicy`: `Disabled|Optional|Required`) em vez
  de reescrever a regra; plataforma usa `Required`, tenant usa `Disabled`
  nesta fatia. Essa é uma mudança pequena e documentada, não uma
  reabertura do ADR 0024.
- Duas bases de credencial (`identity.*` na célula, `platform.*` no control
  plane) duplicam estrutura (hash, refresh, auditoria), mas preservam a
  separação do ADR 0040 — misturar as duas em uma tabela única com uma coluna
  "é plataforma?" reabriria a possibilidade de um bug vazar permissão de
  tenant para plataforma.
- Sem provedor de e-mail, bootstrap funciona (entrega síncrona na resposta do
  onboarding), mas convite pós-onboarding e recuperação de senha ficam com
  entrega manual ou desabilitada — ver Lacunas 2.
- Revogação "imediata" de access token não existe nesta fatia; o limite é o
  TTL de 10 minutos. Para alguns casos de uso (desligamento de funcionário com
  acesso a dinheiro) isso pode não ser aceitável — ver Lacuna 4.

## Alternativas descartadas

- **Adiar login inteiramente e manter `/_dev/*` em homologação**: descartado
  porque o pedido explícito de Ronaldo é ligar login real antes de expor o
  painel SaaS a terceiros; manter dev-only indefinidamente institucionaliza o
  bypass de autenticação.
- **Uma única tabela de credencial para tenant e plataforma**: descartado por
  violar a separação do ADR 0040 (plataforma não pode herdar nenhum mecanismo
  de tenant) e por multiplicar o raio de um bug de RLS.
- **JWT também para refresh token**: descartado porque um JWT de refresh de
  vida longa, se vazado, não pode ser revogado sem uma blocklist — o opaco
  com hash em banco permite revogação real (`revoked_at`) sem infraestrutura
  extra.
- **Adiar MFA também para `platform_admin`**: descartado por desenho (decisão
  3, §9) e por já ser obrigação do ADR 0040/código vigente, não uma escolha
  nova; o custo de implementar TOTP próprio é baixo comparado ao raio de
  impacto cross-tenant de uma conta de plataforma comprometida.
- **Sessão fixa em uma empresa (exigir novo login para trocar empresa)**:
  descartado porque o usuário com múltiplas empresas (ADR 0007 §6) trocaria de
  senha a cada troca de contexto; o refresh com `companyId` opcional resolve
  sem token adicional.
- **`GET /v1/auth/companies?email=` pré-autenticado para resolver a Lacuna 1
  (AUTH-01D.0)**: descartado em favor de `companyId` opcional no próprio
  `POST /v1/auth/login` (§16) — um endpoint que lista empresas a partir só do
  e-mail cria um oráculo de enumeração novo (a lista real varia em formato e
  tamanho por conta) que é mais difícil de disfarçar corretamente do que
  simplesmente nunca revelar nada antes da senha.

## Critérios de aceite

1. Login com e-mail/senha corretos emite access token (claims `sub`,
   `tenant_id`, `company_id`, `roles`, TTL 10 min, assinado Ed25519) e refresh
   token opaco; senha errada, conta bloqueada, conta `pending_auth` e empresa
   não vinculada ao usuário são recusados com código distinto e sem revelar
   qual condição falhou para e-mail inexistente vs. senha errada.
2. 5 tentativas inválidas em 15 minutos bloqueiam a conta; bloqueio é
   persistido em `identity.app_user` e sobrevive a reinício do processo;
   sucesso zera o contador.
3. `refresh` rotaciona o token (hash antigo marcado `rotated_at`, novo hash
   gravado); reusar um refresh já rotacionado revoga toda a família e é
   auditado como `refresh_reuse_detected` — salvo corrida benigna dentro da
   janela de 15 s, que responde `409 REFRESH_RACE` sem revogar
   (emenda de 13/12/2026).
4. `refresh` com `companyId` diferente, mas vinculado ao usuário, emite access
   token da nova empresa sem novo login; `companyId` não vinculado é recusado.
5. `logout` revoga só a sessão atual; `revoke` revoga todas as sessões do
   usuário; token revogado falha em `refresh` subsequente.
6. `/admin/v1/auth/login` exige TOTP válido além de senha; token de tenant
   nunca é aceito por `auth.PlatformService` e vice-versa (chaves/`iss`
   disjuntos), provado por teste de contrato. Se o TOTP não estiver
   implementado, a rota permanece `503` — nunca é publicada sem MFA real
   (§9), **exceto na válvula de MVP/homologação da emenda de 30/11/2026**,
   fail-closed por padrão e em produção.
7. `identity.login_audit`/`admin_login_audit` nunca contêm e-mail, senha ou
   token em nenhuma linha, inclusive em falha — provado por teste que varre
   as colunas persistidas.
8. Bootstrap do primeiro usuário funciona fim a fim sem depender de e-mail
   (token devolvido na própria resposta de onboarding); `recovery/request`
   responde `503 RECOVERY_UNAVAILABLE` enquanto não houver canal de entrega
   configurado, nunca finge sucesso sem meio de entrega.
9. Todos os handlers listados em §14 respondem pela rota de produção
   autenticada com a permissão correta (401/403 nos casos negativos) e os
   testes que hoje provam `503 AUTHENTICATION_UNAVAILABLE` por
   `Authenticator == nil` passam a provar autenticação real.
10. `identity.resolve_login_candidates` nunca devolve `email`/`name`; com o
    mesmo e-mail em dois tenants, o login autentica no tenant correto pela
    senha sem expor ao cliente quantos tenants existiam; `amparius_app`
    continua sem `BYPASSRLS` — provado em PostgreSQL descartável (§5).
11. `git diff --check` limpo nesta entrega e nenhuma migration aplicada é
    editada (forward-only, AGENTS.md §2.8).
12. `companyId` ausente em `POST /v1/auth/login` (§16): com uma empresa
    vinculada, autentica igual a informar o único `companyId`; com mais de
    uma, devolve a lista real só depois da senha correta, sem emitir token,
    com auditoria `company_selection_required`; senha errada ou e-mail
    inexistente, com ou sem `companyId`, continuam indistinguíveis; a lista
    nunca cruza tenants com o mesmo e-mail — provado em PostgreSQL
    descartável.

## Fatias (B/C/D)

### AUTH-01B — backend (emissor, credencial, sessão)

Entrega: migrations `identity.*`/`platform.*` (colunas e tabelas do §2),
função `identity.resolve_login_candidates` (§5), emissor JWT próprio
implementando `auth.OIDCVerifier`/`auth.PlatformVerifier`, `auth.MFAPolicy`
(§ Consequências), endpoints de `docs/contracts/auth-login-v1.md`, migração
dos handlers `/_dev/*` (§14), bootstrap sem e-mail (§12), `recovery/request`
como `503` controlado (§13). TOTP (emissão, verificação, matrícula de
semente) é entrega obrigatória desta fatia para `platform_admin` — sem ele,
`/admin/v1/auth/login` não é publicado (§9).

Critérios de aceite testáveis: itens 1–5, 8 (bootstrap), 9, 10 (resolução de
tenant) e 11 da lista acima; `go test ./internal/platform/auth
./internal/modules/identity ./cmd/api -count=1` cobrindo login válido/
inválido, bloqueio, rotação, reuso, troca de empresa e os 401/403/503 dos
handlers migrados.

### AUTH-01C — permissões (matriz papel×permissão + prova de RLS)

Entrega: matriz testada para `owner`, `admin`, `manager`, `operator`,
`auditor` e `platform_admin` contra cada `auth.Permission` existente;
prova de RLS em **PostgreSQL descartável** (testcontainers ou instância
efêmera local) confirmando que um usuário do tenant A nunca lê/escreve linha
do tenant B em `identity.app_user`, `identity.refresh_token`,
`identity.login_audit` e `identity.credential_token`, com o papel da
aplicação sem `SUPERUSER`/`BYPASSRLS` (mesmo padrão do teste de integração já
existente em `internal/modules/entitlement/integration_test.go`). A mesma
instância descartável prova o item 10 (§5): `identity.resolve_login_candidates`
não expõe PII e `amparius_app` não tem `BYPASSRLS`.

Critérios de aceite testáveis: itens 6 e 10; para cada papel × permissão, um
teste positivo e um negativo (ex.: `operator` nunca alcança
`entitlement:write`); para RLS, um teste de dois tenants simultâneos provando
0 linhas visíveis cruzadas, documentado com o comando reproduzível (DSN
descartável) no PR.

### AUTH-01D — clientes (telas web/painel; desktop em fatia futura)

Desenho de UX completo em `docs/design/auth-01d-telas-login.md`, dividido em
sub-fatias para implementação:

- **AUTH-01D.1 — web**: tela de login e estados (credencial inválida, conta
  bloqueada, sessão expirada, troca de empresa) no cliente web (`/v1`),
  ciclo de sessão (armazenamento de token, refresh silencioso, logout) e
  guarda de rota protegida. Não exige backend novo — consome
  `docs/contracts/auth-login-v1.md` já implementado em AUTH-01B/C.
- **AUTH-01D.2 — painel SaaS**: tela de login do painel (`/admin/v1`, com
  TOTP). A tela fica pronta nesta sub-fatia, mas a rota só "liga" quando
  `/admin/v1/auth/login` deixar de responder `503` — TOTP real implementado
  (§9) ou, em homologação, a válvula de MVP da emenda de 30/11/2026 ligada —
  nunca publicada sem MFA real em produção, como já determinado acima.
- **AUTH-01D.3 — permissões e visibilidade**: ocultar/exibir por papel a
  partir de `claims.roles` do access token; não exige backend novo.
- **AUTH-01D.4 — snapshot offline (desenho → desktop)**: o **cliente
  desktop Rust fica fora desta entrega**, numa fatia futura separada,
  **bloqueada por um contrato ainda não desenhado**: o endpoint/envelope
  do snapshot assinado de permissões (§15) não existe hoje — confirmado em
  `docs/qa/auth-01c-evidencias.md` ("Cache offline de permissões, §15, ADR
  0048"), que registra que AUTH-01C explicitamente não o implementou. A
  fatia D.4 documenta só o **comportamento esperado** na tela (fail-closed
  na expiração do TTL, ver §15); a implementação real de login online +
  cache offline no desktop depende de um ADR/contrato dedicado do
  snapshot antes de haver código.
- **AUTH-01D.5 — i18n aplicado**: chaves de catálogo das telas acima
  (`docs/adr/0049-i18n-localizacao.md`); textos `pt-BR` não dependem de
  nada além desta fatia, mas `pt-PT`/`es-419` reais dependem de I18N-01B/C
  estarem na fila e da tradução revisada por falante nativo.

Critérios de aceite testáveis: cada estado de erro do contrato
(`docs/contracts/auth-login-v1.md`) tem uma tela/mensagem correspondente,
verificável por teste de interface ou snapshot (D.1/D.2); visibilidade por
papel nunca é o único controle de acesso, sempre revalidada pelo backend
(D.3); o desktop (D.4, fatia futura) nega operação offline após o TTL do
snapshot expirar, com teste automatizado reproduzindo a expiração (relógio
controlado, sem depender de esperar o TTL real) — testável só depois que o
contrato do snapshot existir.

## Lacunas e decisões (resolvidas por Ronaldo em 27/11/2026)

> **Decisão de Ronaldo, 27/11/2026:** aprovou todos os defaults propostos abaixo
> (resposta "ok"). Onde o texto diz "aguarda aprovação do Ronaldo", leia-se
> "aprovado". Item 6 (cofre/KMS) continua pré-requisito de infraestrutura
> antes de a AUTH-01B gravar segredos reais.

1. **MFA de plataforma via Vault TOTP engine vs. biblioteca própria.** Este
   ADR assume TOTP auto-hospedado obrigatório para `platform_admin` (§9,
   decisão). Falta confirmar se o cofre/KMS corporativo já tem um secrets
   engine de TOTP disponível (ex.: Vault `totp`) para delegar geração/
   verificação sem o Amparius guardar a semente, ou se AUTH-01B precisa
   implementar e envelope-encriptar a semente com uma chave do próprio cofre.
   **Default proposto (Analista), aguarda aprovação do Ronaldo:** semente
   TOTP própria envelope-encriptada no mesmo cofre já usado para os segredos
   de certificado fiscal; delegar a um secrets engine de Vault fica para
   depois, se/quando existir.
2. **Canal de entrega de convite/recuperação.** Sem provedor de e-mail
   integrado, convite pós-onboarding é um link copiável entregue manualmente
   e `recovery/request` fica `503` nesta fatia (§12/§13). Confirmar se isso é
   aceitável até o primeiro piloto ou se e-mail transacional (e qual
   provedor) é pré-requisito antes de clientes reais. **Default proposto
   (Analista), aguarda aprovação do Ronaldo:** convite/recuperação manual
   (link copiável) aceito no piloto; `recovery/request` permanece `503` até
   existir canal de entrega real.
3. **TTLs e limites propostos.** Access token 10 min, refresh 30 dias,
   bloqueio em 5 tentativas/15 min (§4/§10) são defaults propostos, não
   testados com o uso real de operador de loja (ex.: caixa o dia todo sem
   reautenticar). Confirmar se esses valores servem ou precisam de ajuste
   antes de ir para produção. **Default proposto (Analista), aguarda
   aprovação do Ronaldo:** manter os valores como estão; revisar com
   telemetria real de operador depois do piloto, não antes.
4. **Revogação imediata de access token.** Hoje a defesa é o TTL curto; não
   há blocklist (§7). Confirmar se um caso como desligamento de funcionário
   com acesso a caixa/fiscal exige revogação efetiva em segundos (o que
   adiciona Redis como dependência obrigatória, não só de rate-limit) ou se
   10 minutos de tolerância é aceitável no MVP. **Default proposto
   (Analista), aguarda aprovação do Ronaldo:** não exigir Redis obrigatório
   agora; aceitar até 10 minutos de tolerância e registrar como risco
   conhecido e aceito no piloto.
5. **Guarda da chave de assinatura Ed25519.** Confirmar o mecanismo real de
   cofre/KMS disponível hoje (nome do serviço, como o processo `cmd/api`
   recupera o material de assinatura em runtime) — o ADR assume uma
   referência opaca (`key_id`), mas AUTH-01B precisa de um alvo concreto para
   implementar. **Default proposto (Analista), aguarda aprovação do
   Ronaldo:** mesmo cofre já usado para os segredos de certificado fiscal; se
   não existir um cofre central hoje, isso é pré-requisito de infraestrutura
   antes de AUTH-01B, não uma decisão deste ADR.
6. **Chave do snapshot offline do desktop.** Confirmar se o desktop reusa a
   infraestrutura de chave do relay (ADR 0022, hoje pensada para o pacote de
   enforcement/entitlement) ou se recebe um `key_id` próprio do principal de
   usuário (proposta deste ADR, §15) — afeta quem no control plane assina o
   quê e com qual rotação. **Default proposto (Analista), aguarda aprovação
   do Ronaldo:** `key_id` próprio do principal de usuário, nunca a chave do
   relay.
7. **Resolução de tenant no login (lacuna bloqueante do parecer do
   Analista).** O mecanismo concreto está desenhado em §5:
   `identity.resolve_login_candidates`, função `SECURITY DEFINER` mínima e
   auditada, sem `BYPASSRLS` em `amparius_app`. Falta confirmar se o campo
   opcional `tenantHint` no contrato é suficiente para os fluxos de
   convite/onboarding com tenant fixo, ou se o piloto precisa de um
   seletor de tenant explícito na UI desde já. **Default proposto
   (Analista), aguarda aprovação do Ronaldo:** seguir o mecanismo de §5 como
   está (função dedicada, nunca papel geral com `BYPASSRLS`); `tenantHint`
   só entra em uso quando um fluxo concreto (convite) precisar.

## Emenda de 30/11/2026 — válvula de MVP para login de plataforma sem TOTP

**Decisão de Ronaldo, 30/11/2026:** para destravar a validação do MVP em
homologação, o login simples usuário+senha (sem TOTP) passa a ser aceito
também para `platform_admin` (`manager.amparius.com`) — até aqui só o login
comum de tenant tinha esse adiamento (§9). Isto **não revoga** a decisão 3
do §9 nem a entrada correspondente em "Alternativas descartadas": o TOTP
obrigatório **volta como requisito explícito de produção**, com gatilho
reafirmado — antes de qualquer cliente real ou ambiente de produção,
`/admin/v1/auth/login` exige TOTP de novo, sem excepcionalidade. O que muda
é só a janela de homologação/MVP, e só enquanto uma flag de ambiente
explícita estiver ligada.

### Mecanismo: `AUTH_PLATFORM_PASSWORD_ONLY_MVP`

- Nova variável de ambiente booleana, **desligada por padrão**
  (`false`/ausente preserva o comportamento atual do §9: sem TOTP,
  `/admin/v1/auth/login` responde `503`).
- `cmd/api/main.go` valida a flag na partida, não em tempo de requisição:
  - `APP_ENV=production` e a flag ligada → a API **recusa subir**
    (`log.Fatal`/saída não-zero antes de abrir o listener), nunca um 503 em
    runtime — fail-closed na inicialização, mesmo padrão de "falha fechada"
    já usado pelo `Authenticator == nil` do §1/ADR 0038. Nenhum código de
    autenticação é alcançado com a combinação proibida.
  - `APP_ENV` de homologação (`staging`/`hml`, nome exato a confirmar com
    Especialista CI/CD e Deploy) e a flag ligada → `PlatformService` aceita
    `identity.MFA == false` para `platform_admin`, permitindo
    `/admin/v1/auth/login` ser publicado mesmo sem TOTP implementado.
  - Qualquer outro valor de `APP_ENV` (inclusive `development`) com a flag
    ligada é tratado como homologação para este efeito (mesma política de
    `cfg.Env == "development"` já usada por `DevelopmentMode`, §14) — nunca
    como produção por omissão.
- **Log/aviso de partida:** quando a flag está ligada e a API sobe, um log
  estruturado de nível `warn` é emitido uma vez na inicialização (ex.:
  `platform_mfa_bypass_active`, com `app_env`), igual em formato ao
  `http_request` existente (`internal/platform/http/middleware.go`), para
  que o estado fique visível em qualquer coletor de log já em uso — não é
  um alerta novo, é visibilidade mínima de que a válvula está aberta.
- **Teste que prova a recusa:** teste de unidade/integração em `cmd/api`
  (ou pacote de config) que constrói a configuração com
  `APP_ENV=production` e `AUTH_PLATFORM_PASSWORD_ONLY_MVP=true` e afirma que
  a inicialização retorna erro/encerra sem abrir o servidor HTTP — nunca que
  o servidor sobe e rejeita só a rota depois.

### O que muda em `/admin/v1/auth/login`

Com a flag ligada em homologação: `auth.PlatformService.Authenticate` para
`platform_admin` passa a aceitar a mesma política `auth.MFAPolicy` já
desenhada para tenant nas Consequências do corpo deste ADR
(`Disabled|Optional|Required`) — plataforma usa `Required` por padrão
(inalterado) e só comuta para o equivalente de `Disabled` quando a flag e o
ambiente de homologação coincidem. Login aceita e-mail/senha sem campo de
TOTP na requisição; a rota deixa de responder `503` **somente** nessa
combinação de ambiente.

### O que **não** muda

- **RLS**: inalterado — `platform.*` continua no control plane, sem RLS por
  tenant (não aplicável, ADR 0040 decisão 1); nenhuma tabela de tenant é
  tocada por esta emenda.
- **Bloqueio por tentativas**: `failed_attempts`/`locked_until` em
  `platform.admin_user` (§2/§10) continuam ativos e obrigatórios — 5
  tentativas inválidas em 15 minutos bloqueiam a conta igual a hoje, com ou
  sem a flag.
- **Anti-enumeração**: a resposta a e-mail inexistente/senha errada segue o
  mesmo sentinel genérico do §5/§9 — a flag não altera nenhuma mensagem de
  erro nem o tempo de resposta decoy.
- Fora da combinação ligada+homologação, o comportamento é **idêntico** ao
  já especificado no §9: sem TOTP, sem flag, a rota continua `503`.

### Critérios de aceite testáveis desta emenda

1. `APP_ENV=production` + `AUTH_PLATFORM_PASSWORD_ONLY_MVP=true` → a API não
   sobe (erro na inicialização, nenhum listener aberto) — provado por teste
   automatizado, não por inspeção manual.
2. `APP_ENV` de homologação + flag `true` → `POST /admin/v1/auth/login` com
   e-mail/senha corretos e sem TOTP autentica com sucesso; log
   `platform_mfa_bypass_active` emitido uma vez na partida.
3. Flag ausente/`false`, em qualquer `APP_ENV` → comportamento idêntico ao
   §9 hoje (`503` sem TOTP implementado) — teste de regressão garante que o
   default não muda nada do comportamento já aceito.
4. Com a flag ligada em homologação, um teste de bloqueio (5 tentativas
   inválidas) e um teste de anti-enumeração (e-mail inexistente vs. senha
   errada, mesma resposta) continuam passando sem alteração de asserção.
5. `git grep AUTH_PLATFORM_PASSWORD_ONLY_MVP` em qualquer manifesto de
   deploy de produção (`docs/ops`, pipelines) não aparece ligada — checagem
   textual simples que complementa o fail-closed em código, não o substitui.

### Por que isto não é "adiar MFA" (decisão 3, §9, reafirmada)

A entrada em "Alternativas descartadas" descartou adiar MFA de plataforma
como escolha permanente de arquitetura. Esta emenda não reabre essa escolha:
é uma válvula de ambiente, fail-closed por padrão e impossível de ligar em
produção por construção (recusa subir), destinada só a desbloquear a
validação do MVP antes de TOTP estar implementado. O gatilho de remoção é
explícito — **antes de qualquer cliente real/produção, a flag é removida do
código**, não apenas desligada; manter uma flag morta "desligada por
padrão" indefinidamente é o mesmo risco de bypass institucionalizado que a
alternativa descartada original.

## Lacunas rastreáveis adicionais (achadas em homologação, 30/11/2026)

> Itens de código abaixo são **achados**, não implementação: nenhuma mudança
> de produção é feita por este ADR; AUTH-01B.x corrige.

### Lacuna A — `IssueCredentialToken`/`CompleteCredential` não invalidam tokens anteriores nem checam status do usuário

**Achado:** `identity.Repository.IssueCredentialToken`
(`internal/modules/identity/credentials.go:172`) insere um novo
`identity.credential_token` sem revogar/consumir tokens anteriores ainda
válidos da mesma `(user_id, purpose)`. A função SQL
`identity.complete_credential` (`migrations/0041_identity_auth_credentials.sql:165`)
valida `consumed_at`/`expires_at`/`purpose`, mas não lê nem valida
`identity.app_user.status` antes de aceitar o token. Consequência: um token
de bootstrap vazado (ex.: logado por engano, copiado para o lugar errado)
continua redimível até expirar, mesmo que (a) um novo convite tenha gerado
outro token para o mesmo usuário, ou (b) o usuário tenha sido suspenso nesse
intervalo.

**Correção proposta (desenho, sem código nesta entrega):**

1. `IssueCredentialToken` passa a marcar `consumed_at = now()` em qualquer
   token existente não consumido da mesma `(tenant_id, user_id, purpose)`
   antes de inserir o novo — mesma transação, mesmo padrão de "só um token
   ativo por finalidade" já citado em `HasUsableCredentialToken`
   (`credentials.go:252`). Não precisa de migration nova: é mudança de
   `UPDATE` adicional dentro da transação já existente.
2. `identity.complete_credential` passa a receber/validar
   `identity.app_user.status`: `status NOT IN ('pending_auth', 'active')`
   (ex. `suspended`) faz a função levantar uma exceção dedicada
   (`'credential_token para usuario inativo'`), tratada no Go como um novo
   erro sentinel (`ErrCredentialTokenUserInactive`) — mesma técnica de
   `classifyCredentialTokenError` (`credentials.go:211`). Migration
   forward-only, próximo número livre em `migrations/`, hoje `0044`.

**Critérios de aceite testáveis (PostgreSQL descartável):**

- (a) Emitir um segundo token de bootstrap para o mesmo usuário invalida o
  primeiro: `complete_credential` com o token antigo devolve o erro de "já
  consumido", nunca ativa a senha.
- (b) Usuário com status alterado para `suspended` entre a emissão do token
  e a conclusão: `complete_credential` recusa com o novo erro dedicado,
  mesmo com token válido e não expirado.
- (c) Teste de regressão do fluxo feliz (bootstrap único, usuário
  `pending_auth`) continua passando sem alteração de contrato HTTP.

### Lacuna B — log `http_request` não registra o caminho da requisição

**Achado:** `internal/platform/http/middleware.go:65-72` loga `method`,
`status`, `bytes`, `duration_ms`, `request_id`, `trace_id` — nunca o path
(`r.URL.Path`). Sem o caminho, não é possível auditar por log quem chamou
`/v1/auth/bootstrap/complete` ou `/v1/auth/recovery/complete` (ou distinguir
essas chamadas de qualquer outra rota), o que é exatamente o tipo de
chamada que a Lacuna A torna sensível a auditar.

**Correção proposta:** adicionar `slog.String("path", r.URL.Path)` ao mesmo
`LogAttrs` existente. Não é necessário normalizar/mascarar o path — rotas
de auth não carregam PII na URL (token vai no corpo, não na query string,
conforme §6/§12/§13); confirmar essa premissa no PR como parte da revisão,
não como item separado.

**Critério de aceite testável:** teste de middleware que faz uma requisição
a uma rota conhecida e verifica, no log capturado, o atributo `path` com o
valor exato de `r.URL.Path` (incluindo query string ausente/descartada,
nunca incluída se contiver segredo — ver nota acima).

### Lacuna C — divergência ADR 0048 §5/§10 (limitador em memória, não Redis)

**Achado:** `internal/modules/identity/ratelimit.go:8-13` já documenta, em
comentário, que o rate-limit por IP+e-mail é **em memória** (`sync.Mutex` +
mapa), não Redis como §10 (e o contrato `auth-login-http-v1`) descrevem —
"não persiste entre reinícios e não é compartilhado entre réplicas do
processo". Isto é um desvio real de implementação vs. ADR, não um erro de
código: o comentário já assume a divergência como conhecida, mas o ADR
nunca foi corrigido para refletir isso.

**Correção proposta:** esta emenda corrige o texto do §10 (ver abaixo) para
descrever o estado real como decisão aceita no MVP/piloto single-instance,
não como pendência de implementação. Nenhuma mudança de código é proposta
aqui — introduzir Redis é decisão de infraestrutura fora do escopo desta
fatia (mesma lógica já usada pela Lacuna 4 original: não tornar Redis
obrigatório sem necessidade comprovada).

**Texto corrigido do §10 (substitui "Rate-limit complementar por IP/e-mail
em Redis (sliding window)..."):** "Rate-limit complementar por IP/e-mail é
implementado em memória do processo (`internal/modules/identity/ratelimit.go`),
não em Redis — desvio documentado e aceito enquanto a API roda em instância
única (MVP/piloto); o contador em Postgres por usuário (`failed_attempts`)
permanece a defesa autoritativa e não depende dessa escolha. Migrar para
Redis (ou outro armazenamento compartilhado) é pré-requisito antes de
qualquer topologia com múltiplas réplicas da API, não uma pendência deste
MVP."

**Critério de aceite testável:** teste existente de rate-limit (se houver)
continua verde sem alteração de comportamento; o PR desta emenda só altera
texto do ADR, confirmável por `git diff --stat` mostrando apenas
`docs/adr/0048-auth-emissor-proprio-login.md`.

## Verificação

```text
go test ./internal/platform/auth ./internal/modules/identity ./cmd/api -count=1
go test -p 1 ./... -count=1
```

Nenhum teste automatizado é entregue nesta fatia (ADR + contrato apenas); os
comandos acima são os que AUTH-01B deve manter verdes ao final, reproduzindo
o padrão já usado pelo ADR 0024/0038. A emenda de 30/11/2026 acrescenta os
critérios de aceite testáveis listados em cada item acima, a implementar em
AUTH-01B.x — nenhum código de produção é alterado por este ADR.

## Emenda de 13/12/2026 — janela de corrida do refresh (S3hQIh2c)

Status: aceita · 13/12/2026 · referência: cartão S3hQIh2c · complementa o §7
(sessão, rotação e revogação) e o contrato `auth-login-v1.md`.

### Fato que motivou a emenda

A homologação de 13/12/2026 (`docs/qa/hml-78nd6dma-b30c585-2026-12-13.md`)
reproduziu o defeito: duas abas do mesmo usuário, com o mesmo refresh token
(sessionStorage copiado ao abrir a segunda aba), disparam `POST /v1/auth/refresh`
concorrentes. A vencedora rotaciona; a perdedora recebe
`ErrRefreshTokenAlreadyRotated` e o código tratava isso como reuso:
`RevokeRefreshFamily("refresh_reuse_detected")`. Resultado: a família inteira
era revogada e **as duas abas** caíam para a tela de login no meio do trabalho.

### Decisão

1. **Janela explícita e curta.** Uma rotação perdida é tratada como **corrida
   benigna** — não como reuso — quando, e somente quando, todas as condições
   valem:
   - o token foi rotacionado há no máximo **`refreshRaceWindow = 15 s`**
     (constante em `internal/modules/identity/refresh.go`);
   - o próprio token não está revogado;
   - a família não tem nenhuma linha revogada
     (`Repository.RefreshFamilyRevoked`).
2. **O que a perdedora recebe.** `409 REFRESH_RACE` (código novo), mensagem
   neutra, `details` objeto, sem `accessToken`/`refreshToken`, com
   `Cache-Control: no-store`. Nada é revogado e **nenhuma auditoria de reuso é
   gravada** — corrida não é comprometimento.
3. **O vencedor não muda.** `200` com o par novo, como sempre.
4. **Fora da janela: reuso.** Token rotacionado há mais de 15 s mantém o
   comportamento do §7 — revoga a família inteira, grava
   `login_audit.result = refresh_reuse_detected` e responde
   `401 REFRESH_REUSE_DETECTED`. O modelo não tem coluna de geração nem
   `replaced_by`: a única idade verificável é `rotated_at`, então "token
   anterior" aqui significa exatamente "token já rotacionado, com `rotated_at`
   há mais de 15 s" — um token duas gerações atrás rotacionado há menos de
   15 s é tratado como corrida, não como reuso, e não ganha nada com isso
   porque não recebe credencial.
5. **Revogação explícita vence a janela**, e a resposta distingue dois casos,
   sem nenhum caminho que ressuscite sessão revogada:
   - **o próprio token tem `revoked_at`** (logout, `revoke` ou família revogada
     por reuso anterior, que revoga todas as linhas): `401 REFRESH_INVALID`,
     sem auditoria de reuso;
   - **o token não está revogado, mas a família já tem alguma linha revogada**
     (decisão explícita que não passou por este token): `401
     REFRESH_REUSE_DETECTED`, família inteira revogada e auditoria
     `refresh_reuse_detected`. É o fail-closed de `isRefreshRace`
     (`familyRevoked = true`), provado por
     `TestRefreshFamilyRevokedIsNeverARace`; não é reuso novo do atacante, é o
     registro de que a família foi revogada depois de uma decisão explícita.
6. **Fail-closed.** Erro ao consultar a família, relógio do banco à frente ou
   rotação no futuro caem no caminho de reuso (revoga), nunca no de corrida.
7. **Sem migration.** A decisão usa `rotated_at`/`revoked_at` já existentes em
   `identity.refresh_token`; nenhuma coluna, índice ou contrato de banco muda.

### Por que 15 s

Duas abas do mesmo navegador fazem o refresh a milissegundos de distância; a
distância real inclui latência, retry de rede e fila do pool — segundos, não
minutos. 15 s cobre com folga esse intervalo e é curto o bastante para não ser
uma janela útil a um atacante: o perdedor **não recebe token nenhum**, então o
único efeito da janela é postergar a revogação da família quando o replay
acontece imediatamente após a rotação legítima. A comparação usa o relógio do
processo contra `rotated_at` gravado por `now()` do Postgres; atraso do nó da
API acima de 15 s degrada para o comportamento anterior (reuso), nunca para
uma janela maior.

### Trade-off de segurança (aceito)

- **Replay de token roubado dentro de 15 s não revoga a família.** O atacante
  recebe `409` e nenhum token; a sessão legítima continua viva. Nesse intervalo
  o servidor perde o sinal "possível token roubado" — mas ganha a garantia de
  que uma corrida benigna não derruba o usuário. O risco é limitado: o
  atacante não obtém credencial (não há token no 409) e a próxima rotação
  legítima ou qualquer replay posterior a 15 s continua revogando tudo. A
  alternativa anterior (revogar sempre) provou-se pior na prática: derrubava
  sessões legítimas em uso normal (duas abas).
- **Não emitir token ao perdedor.** Emitir um segundo par para o mesmo token
  criaria duas famílias/dois tokens válidos a partir de uma única credencial —
  exatamente o que a rotação existe para evitar — e mascararia reuso real como
  sucesso. A perdedora só é liberada com o token que a vencedora já recebeu.
- **Coordenação entre abas é do cliente.** O servidor não tem canal para saber
  que duas requisições vêm do mesmo usuário na mesma máquina, e não deve
  serializar refresh por usuário (transformaria concorrência legítima em fila
  global). O `409 REFRESH_RACE` é o contrato para o cliente coordenar —
  `sessionStorage`, `BroadcastChannel`/`storage` event, repetir com o token
  vencedor — em fatia própria do Frontend. Nenhum retry automático no servidor.
- **Falha residual: a janela não fecha o caso sozinha.** Aba parada ou em
  background por mais de 15 s (timer throttling do navegador) que tente o token
  velho ainda cai em reuso e revoga a família. O fechamento depende da
  coordenação no cliente; publicar a API sem esse cliente coordenado gera
  rajada de `409` e a sessão ainda cai quando a janela fecha. A API sozinha
  não corrige o defeito de homologação — só deixa de revogar a família por uma
  corrida imediata.
- **Observabilidade da corrida é pendência.** Hoje o `409` aparece apenas no
  log genérico de requisição HTTP; não há evento nem métrica `refresh_race`.
  Medir a frequência de `409` (e usá-la como proxy de que o cliente passou a
  coordenar) fica como follow-up, fora desta fatia.

### Alternativas descartadas

- **Idempotência automática por hash de token** (devolver a resposta da
  vencedora ao perdedor): exigiria guardar o par emitido em claro no servidor
  ou um cache compartilhado entre réplicas, e transformaria replay de token
  roubado em entrega de credencial nova.
- **Lock distribuído por token/usuário**: resolve a corrida mas adiciona
  dependência de infraestrutura e serializa o refresh; não é necessária para o
  problema, que é de decisão (revogar ou não), não de exclusão mútua.
- **Grace period mais longo (minutos)**: amplia sem necessidade a janela em
  que replay não revoga; 15 s já cobre a distância real entre abas.

### Critérios de aceite testáveis

- Duas rotações concorrentes do mesmo token (PostgreSQL real): exatamente uma
  `200` e uma `409 REFRESH_RACE`; família sem nenhuma revogação; o token da
  vencedora rotaciona de novo com `200`
  (`TestRefreshRaceWindowTwoTabsKeepFamilyAlive`).
- Replay do token antigo depois da janela: `401 REFRESH_REUSE_DETECTED`,
  família toda revogada, exatamente uma auditoria `refresh_reuse_detected`
  (`TestRefreshReplayOutsideWindowRevokesFamily`).
- Família com qualquer revogação recente nunca vira corrida
  (`TestRefreshFamilyRevokedIsNeverARace`); logout seguido de replay é
  `401 REFRESH_INVALID` (`TestRefreshFamilyRevokedByLogoutRejectsReplay`).
- `Idempotency-Key` repetida devolve a mesma sessão sem rotação nova
  (`TestRefreshIdempotencyKeyReplayReturnsSameSession`).
- Reuso/corrida de um tenant não toca família, token nem auditoria de outro
  (`TestRefreshRaceDoesNotLeakAcrossTenants`).
- Contrato HTTP do `409` (código, corpo sem token, `Cache-Control: no-store`)
  e códigos posteriores (`TestRefreshRaceHTTPContract`).
- Regra pura da janela (limites, futuro, revogado, família revogada)
  (`TestRefreshRaceWindowBoundaries`).

### Verificação

```text
go test ./internal/modules/identity/... -count=1      # com DSN local
go test ./cmd/api ./internal/platform/http -count=1
go build ./...
go vet ./...
```
