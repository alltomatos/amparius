# Contrato HTTP de autenticação v1 (`auth-login-http-v1`)

Status: desenhado em 27/11/2026 (AUTH-01A, issue #103) · a implementar em
AUTH-01B · decisões em `docs/adr/0048-auth-emissor-proprio-login.md`.

Dois conjuntos de rotas, completamente separados (chave, tabela, emissor e
`iss`/`aud`):

- **Tenant** — base `/v1/auth`, servido em `app.amparius.com`.
- **Plataforma** — base `/admin/v1/auth`, servido em `manager.amparius.com`
  (ADR 0040). Exige TOTP em todo login.

Envelope de erro comum a ambos:

```json
{"code":"STRING","message":"texto curto","details":{},"traceId":"uuid-ou-vazio"}
```

Nenhuma resposta, inclusive de erro, contém e-mail, senha, token ou claim não
essencial. `Cache-Control: no-store` em toda resposta de `/v1/auth/*` e
`/admin/v1/auth/*`.

## Tenant — `/v1/auth`

### `POST /v1/auth/login`

Corpo:

```json
{"email":"dono@exemplo.com","password":"...","companyId":"uuid-opcional","tenantHint":"slug-opcional"}
```

`companyId` é **opcional** desde AUTH-01D.0 (Lacuna 1 de
`docs/design/auth-01d-telas-login.md` §8.1; decisão completa e justificativa
em `docs/adr/0048-auth-emissor-proprio-login.md` §16): não existe sessão "sem
empresa", mas a tela de login não conhece as empresas do usuário antes de
autenticar, então o servidor resolve pela senha. `tenantHint` é
**opcional** e usado só por fluxos que já sabem o tenant (ex.: link de
convite/onboarding) — a maioria das chamadas não envia. Sem `tenantHint`, o
servidor resolve o tenant pelo e-mail (ver "Resolução de tenant" abaixo antes
da tabela de erros).

Com `companyId` informado (ou resolvido sozinho, por haver apenas uma
empresa vinculada), resposta `200`:

```json
{
  "accessToken": "eyJ...",
  "accessTokenExpiresIn": 600,
  "refreshToken": "opaco-base64url",
  "refreshTokenExpiresIn": 2592000,
  "tokenType": "Bearer",
  "user": {"id": "uuid", "roles": ["owner"], "companyId": "uuid"}
}
```

`user.effectivePermissions` (extensão RBAC-01B):

- array de strings no formato `module:action` (ex.: `"finance:read"`), sem
  duplicatas; quando o mesmo `module:action` aparece com alcance `own` e `all`
  em grupos diferentes, aparece uma única vez;
- **nunca `null` nem omitido**: usuário sem nenhuma concessão recebe `[]`, e o
  cliente deve tratar `[]` como "sem acesso" (fail-closed);
- calculado para a **empresa ativa da sessão** (`user.companyId` e claim
  `company_id`), resolvida depois de qualquer troca de empresa — nunca vaza
  permissões da empresa anterior;
- contém apenas identificadores de permissão: sem PII, sem alcance de registro
  (`own`/`all`) e sem dados de grupo; a autorização real continua no servidor
  a cada requisição;
- é só informação para visibilidade de telas (ex.: Configurações >
  Administração de acessos); não faz parte dos claims do access token.

`user.financeCompanyIds` (#259, FIN-UI-01 — decisão 4 de
`docs/design/financeiro-decisoes-2026-12-10.md`):

- array de UUIDs de empresa (`identity.company.id`), **nunca `null`**: lista
  vazia é `[]`, nunca omitido;
- escopo `global` (default de usuário novo) devolve **todas** as empresas não
  excluídas do tenant — não só as vinculadas ao login do usuário
  (`identity.user_company`); escopo `restricted` devolve só a lista explícita
  configurada via `PUT /v1/identity/users/{userId}/finance-scope`
  (`docs/contracts/identity-rbac-admin-v1.md`);
- independente de `user.effectivePermissions` (RBAC, ADR 0056) e de
  `user.companyId`/`restricted` (vínculo de login, ADR 0048 §5): um usuário
  pode logar em uma empresa e ver dados financeiros de outra, se o escopo
  financeiro permitir;
- presente em toda resposta de sessão: login, refresh, bootstrap/complete e
  recovery/complete;
- **informativo para a UI**: o servidor do Financeiro revalida o escopo a cada
  requisição (#261, FIN-UI-02) e nega `403 FINANCE_SCOPE_DENIED` quando a
  empresa-alvo está fora do escopo; uma sessão velha não amplia acesso. Sem
  escopo resolvido no servidor a resposta é `503 FINANCE_SCOPE_UNAVAILABLE`
  (fail-closed). Esta fatia cobre títulos, aprovações, projeção e tetos; Caixa
  fica para a #261-A2.

`user.financeScope` (#272) é um campo aditivo e informativo com o escopo
financeiro vigente do próprio usuário, lido da mesma fonte de
`user.financeCompanyIds`. Está presente em login, refresh,
`bootstrap/complete` e `recovery/complete`, sempre como `"global"` ou
`"restricted"`. Um valor interno desconhecido é serializado como
`"restricted"`. A UI usa o campo para habilitar ações globais em conjunto
com as permissões efetivas e trata ausência ou valor desconhecido como
restrito. O servidor do Financeiro revalida o escopo em cada requisição.

### Sessão restrita sem empresa (#260-A2, ADR 0063)

Tenant sem matriz apta e usuário sem vínculo de empresa:

```json
{
  "accessToken": "...",
  "accessTokenExpiresIn": 600,
  "refreshToken": "opaco-base64url",
  "refreshTokenExpiresIn": 2592000,
  "tokenType": "Bearer",
  "user": {
    "id": "uuid",
    "roles": ["owner"],
    "companyId": null,
    "restricted": true,
    "effectivePermissions": ["identity.company:read", "identity.company:write"]
  }
}
```

- `companyId` é `null` (não a UUID zero) e `restricted` é `true`.
- `effectivePermissions` na sessão restrita traz só `identity.company:read` e
  `identity.company:write` — os módulos operacionais não aparecem para a UI.
- Rotas operacionais autenticadas respondem `409
  TENANT_COMPANY_NOT_REGISTERED`; só configuração de empresa, logout/revogação,
  preferência de UI e ajuda funcionam.
- Após `POST /v1/identity/companies`, o cliente chama `POST /v1/auth/refresh`
  com o refresh token: com exatamente um vínculo a sessão é promovida para
  escopo de empresa sem novo login; com mais de um, informe `companyId`.
- Usuário sem vínculo em tenant **que já tem empresa** continua recebendo
  `403 COMPANY_NOT_ALLOWED`; a sessão restrita não se aplica.

Com `companyId` ausente e senha correta, se o usuário tem **mais de uma**
empresa vinculada, o servidor nunca revela essa ambiguidade antes de validar
a senha (§16); validada a senha, resposta `200` com um discriminador
`status` próprio, distinto do envelope de sucesso (sem `accessToken`) e do
envelope de erro (sem `code`/`message`) — nenhum token é emitido:

```json
{
  "status": "company_selection_required",
  "companies": [
    {"id": "uuid", "legalName": "Empresa Um", "cnpj": "**.***.***/0001-**"},
    {"id": "uuid", "legalName": "Empresa Dois", "cnpj": "**.***.***/0002-**"}
  ]
}
```

O cliente reenvia o mesmo `POST /v1/auth/login` com `companyId` preenchido
com o `id` escolhido dessa lista.

### Resolução de tenant (sem `tenantHint`)

`app.amparius.com` é domínio único: o corpo não traz `tenantId`, então o
servidor precisa descobrir o tenant pelo e-mail antes de poder usar o
caminho normal protegido por RLS. Mecanismo (desenho completo em
`docs/adr/0048-auth-emissor-proprio-login.md` §5): uma função
`SECURITY DEFINER` mínima e auditada,
`identity.resolve_login_candidates(email)`, devolve só
`tenant_id, user_id, password_hash, password_algo, status, failed_attempts,
locked_until` para o e-mail informado — nunca `email`/`name`, e sem conceder
`BYPASSRLS` a `amparius_app`.

- 0 candidatos: verificação `argon2id` contra um hash de isca (nunca real)
  para igualar o custo de CPU, depois `401 INVALID_CREDENTIALS`.
- 1 candidato: fluxo normal — senha correta define o tenant da sessão.
- N candidatos (mesmo e-mail em tenants diferentes): senha verificada contra
  cada candidato até achar exatamente um que bata; nenhum detalhe sobre
  quantos tenants existem é exposto ao cliente em nenhum dos casos.

Rate-limit por `IP + e-mail` normalizado (Redis) cobre o caso de e-mail
inexistente, que não tem `failed_attempts` em banco.

Erros:

| HTTP | code | Quando |
|---|---|---|
| 401 | `INVALID_CREDENTIALS` | e-mail inexistente, senha incorreta ou resolução de tenant ambígua sem candidato único (mesma resposta em todos os casos — nunca revelar qual) |
| 403 | `ACCOUNT_LOCKED` | `locked_until` no futuro (só depois de um tenant já resolvido) |
| 403 | `ACCOUNT_PENDING_AUTH` | usuário existe mas não concluiu bootstrap (ADR 0048 §12) |
| 403 | `COMPANY_NOT_ALLOWED` | `companyId` informado não vinculado ao usuário (`identity.user_company`); ou `companyId` ausente e o usuário não tem empresa nenhuma vinculada |
| 400 | `VALIDATION_ERROR` | corpo malformado/campo ausente, ou `companyId` presente mas não é um UUID válido |
| 503 | `AUTHENTICATION_UNAVAILABLE` | emissor/cofre de chave indisponível |

`200 company_selection_required` (acima) não é um erro: não entra nesta
tabela, não emite token e é a única resposta de sucesso sem claims de sessão.

Toda tentativa com exatamente um tenant resolvido grava
`identity.login_audit` com `user_id` e `result` — incluindo
`company_selection_required` (migration 0043, AUTH-01D.0 §16) quando a senha
confere mas a resposta é a lista de seleção, nem sucesso nem falha de
credencial; tentativa com e-mail desconhecido ou resolução ambígua sem
candidato único não grava (não há um único tenant a escopar) e só alimenta o
rate-limit por IP+e-mail.

### `POST /v1/auth/refresh`

Corpo:

```json
{"refreshToken":"opaco-base64url","companyId":"uuid-opcional"}
```

Sem `companyId`, mantém a empresa do token anterior. Com `companyId`
diferente, valida contra `identity.user_company` antes de emitir. Resposta
`200` igual ao login (novo `accessToken` + novo `refreshToken` — rotação
sempre acontece, mesmo sem troca de empresa).

**Corrida entre abas do mesmo usuário (emenda do ADR 0048 de 13/12/2026):**
duas abas/dispositivos que copiam o mesmo refresh token podem rotacionar ao
mesmo tempo. Só uma vence (`200` com o par novo). A perdedora **não recebe
token** e **não revoga nada**: se o token foi rotacionado há no máximo 15 s e a
família não tem nenhuma revogação, a resposta é `409 REFRESH_RACE` e a sessão
continua viva. O cliente é quem coordena as abas — publica o par novo (ex.:
`BroadcastChannel`) e repete a chamada com o refresh token da vencedora; nunca
guarda o token perdedor nem faz logout por causa do `409`.

- A janela (`15 s`, constante `refreshRaceWindow` em
  `internal/modules/identity/refresh.go`) cobre a distância real entre as duas
  requisições e **nunca emite credencial ao perdedor**. Ela **adia em até 15 s
  a revogação** da família: um replay de token roubado nesse intervalo recebe
  `409` (sem token novo) em vez de disparar revogação. O trade-off é a perda
  temporária do sinal "possível token roubado"; a próxima rotação legítima ou
  qualquer replay depois de 15 s continua revogando a família.
- O modelo **não tem coluna de geração nem `replaced_by`**: a única idade
  verificável é `rotated_at`. "Token anterior" aqui significa "token já
  rotacionado, cujo `rotated_at` está há mais de 15 s". Um token duas gerações
  atrás rotacionado há menos de 15 s cai em corrida (`409`), não em reuso, e
  não ganha nada com isso porque não recebe credencial.
- Token rotacionado fora da janela continua sendo **reuso**: a família inteira
  é revogada e a resposta é `401 REFRESH_REUSE_DETECTED` (auditoria
  `refresh_reuse_detected`).
- Se **o próprio token** já tem `revoked_at` (logout, `revoke` ou família
  revogada por reuso anterior), a resposta é `401 REFRESH_INVALID`, sem
  auditoria de reuso. Se o token não está revogado mas a família tem alguma
  linha revogada, a resposta é `401 REFRESH_REUSE_DETECTED` com auditoria e
  revogação do resto da família — revogação explícita nunca perde para a
  janela.
- **Pendência:** não há métrica nem evento `refresh_race` dedicado (só o log
  genérico de requisição HTTP). Medir a frequência de `409` é follow-up, fora
  desta fatia.
- Nenhuma auditoria de reuso é gravada para a corrida benigna; a auditoria
  continua exclusiva do reuso real.

**Coordenação do cliente web.** As abas da mesma origem trocam o par de
tokens, a expiração absoluta e a empresa ativa pelo `BroadcastChannel`
`amparius.auth.session.v1`. O login e a saída também são propagados. A
renovação é aceita pela aba que ainda tem o token anterior. O access token
continua em memória e o refresh token em `sessionStorage` por aba. O canal
transporta credenciais em memória e é acessível a scripts da mesma origem.

Diante de `409 REFRESH_RACE`, a perdedora espera até 3 s pelo par da vencedora.
Se a empresa adotada difere do destino de uma troca explícita, tenta essa
troca uma vez com o novo token. Sem receber o par, encerra somente a sessão
da aba e exibe “Sessão expirada. Entre novamente.”. Sem `BroadcastChannel`,
um marcador sem credenciais em storage permite propagar a saída. Nesse
modo, uma colisão de refresh termina pelo mesmo timeout local.

**Uma origem, uma sessão (decisão de Ronaldo, 13/12/2026).** As abas do mesmo
navegador compartilham uma única sessão. Entrar em qualquer aba substitui a
sessão das outras; trocar de empresa vale para todas; e sair em qualquer aba
encerra a sessão de todas (pelo canal ou, sem ele, pelo marcador sem
credenciais). O `sessionStorage` por aba é só o transporte do refresh token
daquela aba, não uma sessão independente. Duas pessoas no mesmo navegador se
separam por perfil do navegador, não por abas; sessões independentes na mesma
origem, se algum cliente precisar, são decisão de produto separada.

Sessão restrita (#260-A2): se o token anterior não tem empresa (`companyId`
`null`), o refresh sem `companyId` promove automaticamente quando o usuário
passou a ter exatamente um vínculo em `identity.user_company` — é o caminho
"sem novo login" após cadastrar a primeira matriz. Com mais de um vínculo,
envie `companyId`. Sem nenhum vínculo, a sessão continua restrita e a resposta
traz `companyId: null`, `restricted: true` e **somente**
`identity.company:read/write` em `effectivePermissions` (mesmo filtro do
login/ativação; nunca anuncia módulo operacional).

A resposta traz `user.effectivePermissions` com a mesma semântica do login,
recalculado para a empresa **final** do refresh (a nova, se `companyId` mudou).

Erros:

| HTTP | code | Quando |
|---|---|---|
| 401 | `REFRESH_INVALID` | token inexistente, expirado ou com `revoked_at` preenchido no **próprio token** (logout, `revoke` ou família revogada por reuso anterior); sem auditoria de reuso |
| 401 | `REFRESH_REUSE_DETECTED` | token rotacionado há mais de 15 s, ou família com alguma linha revogada e o próprio token ainda não revogado — família toda revogada nesta resposta, com auditoria `refresh_reuse_detected` |
| 409 | `REFRESH_RACE` | rotação concorrente benigna: mesmo token rotacionado há ≤ 15 s e família sadia. Nada é revogado, nenhum token vai no corpo; repetir com o token da vencedora |
| 403 | `COMPANY_NOT_ALLOWED` | `companyId` informado não vinculado ao usuário |

`409 REFRESH_RACE` não contém `accessToken` nem `refreshToken`; a mensagem é
neutra e não revela usuário, token ou família. Detalhe em
`docs/adr/0048-auth-emissor-proprio-login.md`, emenda "Janela de corrida do
refresh".

Cliente pode enviar `Idempotency-Key` opcional (1–200 caracteres): uma
repetição com a mesma chave e o mesmo `refreshToken` dentro de uma janela
curta (proposto 10s) devolve o mesmo par emitido, sem rotacionar de novo —
protege um retry de rede de disparar falso `REFRESH_REUSE_DETECTED` contra o
próprio cliente.

### `POST /v1/auth/logout`

Requer `Authorization: Bearer <accessToken>` válido. Corpo:
`{"refreshToken":"opaco-base64url"}`. Revoga só essa sessão (família marcada
`revoked_at`, `revoked_reason='logout'`). Resposta `204`. Token já revogado
responde `204` também (logout é idempotente por natureza).

### `POST /v1/auth/revoke`

Requer `Authorization: Bearer <accessToken>` válido e senha atual no corpo
(`{"password":"..."}`) — reautenticação explícita antes de uma ação
destrutiva para a própria sessão. Revoga **todas** as famílias de refresh
token do usuário (todas as sessões, todos os dispositivos). Resposta `204`.
Uso administrativo equivalente (ex.: suspeita de conta comprometida) é
exposto só via `/admin/v1` por um operador com `platform:write`, nunca pelo
próprio tenant sem senha.

### `POST /v1/auth/bootstrap/complete`

Corpo: `{"token":"...","password":"...","companyId":"uuid-opcional"}`. `token`
é o valor cru devolvido uma única vez na resposta de onboarding ou de convite
(ADR 0048 §12) — o servidor só guarda o hash. Define `password_hash`, muda
`status` de `pending_auth` para `active`, consome o token (`consumed_at`) e
devolve o mesmo corpo de `/v1/auth/login` (login automático).

`companyId` é **opcional** desde a fatia 2 da fila RBAC/Acessos (decisão do
Ronaldo, 07/12/2026, `docs/design/rbac-03-ativacao-usuario-tela.md` §1.1/§6.2),
espelhando `/v1/auth/login` (AUTH-01D.0): o token ainda não é consumido
enquanto a empresa não estiver resolvida.

- **Convite com uma única empresa:** `companyId` omitido resolve sozinho; o
  servidor grava a senha, consome o token e devolve a sessão normalmente.
- **Convite com mais de uma empresa:** `companyId` omitido devolve `200
  company_selection_required` (mesmo formato de `/v1/auth/login`, ver acima) —
  **a senha não é gravada e o token não é consumido**; o cliente reenvia o
  mesmo `POST` com `{token, password, companyId}`, usando o `id` escolhido da
  lista. Só a segunda chamada (com `companyId`) grava a senha e consome o
  token.
- `companyId` presente mas não vinculado ao usuário (ou usuário sem nenhuma
  empresa vinculada) → `403 COMPANY_NOT_ALLOWED`, sem consumir o token nem
  gravar a senha — a pessoa pode tentar de novo com o mesmo link.

O corpo devolvido inclui `user.effectivePermissions` (mesma semântica do
login, para a `companyId` final). O mesmo vale para
`/v1/auth/recovery/complete`, que reutiliza o mesmo corpo de sessão e a mesma
semântica de `companyId` opcional/seleção.

**Política de senha D-PWD1 (decisão do Ronaldo, 07/12/2026 — substitui a
versão anterior desta seção, que não fixava comprimento mínimo):** toda senha
definida em `bootstrap/complete`, `recovery/complete` ou na redefinição por
administrador (`docs/contracts/identity-rbac-admin-v1.md`) precisa ter ao
menos 6 caracteres, com pelo menos uma letra e um número. Senha vazia cai na
mesma regra — `400 PASSWORD_POLICY` com a mensagem "Informe uma senha com
pelo menos 6 caracteres, contendo letras e números.", não mais
`VALIDATION_ERROR`/"corpo inválido". Não há exigência de caractere especial,
maiúscula nem lista de senhas proibidas. A tela de ativação
(`docs/design/rbac-03-ativacao-usuario-tela.md` §3) deve exibir esta regra
literalmente, não uma versão mais forte ou mais fraca.

Erros: `410 TOKEN_EXPIRED`, `409 TOKEN_ALREADY_USED`, `403
COMPANY_NOT_ALLOWED` (`companyId` informado não vinculado, ou ausente sem
nenhuma empresa vinculada), `400 PASSWORD_POLICY` (ver acima), `400
VALIDATION_ERROR` (demais casos de corpo malformado, incluindo `companyId`
presente mas que não é um UUID válido).

### `POST /v1/auth/invite` (removido na fatia 3)

Este endpoint existiu nas fatias AUTH-01B/RBAC-01B e foi removido na fatia 3
da fila RBAC/Acessos (decisão já registrada em
`docs/design/rbac-03-ativacao-usuario-tela.md`: "remover o convite legado é
fatia 3"). A criação de usuário com convite passou a ser
`POST /v1/identity/users` (`docs/contracts/identity-rbac-admin-v1.md`), que
já aplica a regra de subconjunto de permissões do ADR 0056 §2 — o endpoint
legado não aplicava essa regra. O client web ainda não foi migrado para o
novo endpoint nesta fatia (só API Go; a tela é responsabilidade do
Frontend) — o modal "Convidar usuário" existente deixa de funcionar até essa
migração.

### `POST /v1/auth/recovery/request`

Corpo: `{"email":"..."}`. Enquanto não houver canal de entrega configurado,
responde sempre `503 RECOVERY_UNAVAILABLE` (nunca `202` fingindo que algo foi
enviado). Quando um provedor de e-mail for integrado (fora desta fatia), a
resposta vira `202` incondicional (mesmo para e-mail inexistente, para não
permitir enumeração), com o token gerado e entregue de forma assíncrona.

### `POST /v1/auth/recovery/complete`

Mesma semântica de `bootstrap/complete`, mas com `purpose='recovery'` e sem
mudar `status` (o usuário já era `active`). Mesmos erros de token e mesma
semântica de `companyId` opcional/`company_selection_required`.

## Plataforma — `/admin/v1/auth`

### `POST /admin/v1/auth/login`

Corpo: `{"email":"...","password":"...","totpCode":"123456"}`. `totpCode` é
obrigatório em toda chamada — não existe "primeiro login sem MFA" para
plataforma (ADR 0048 §9, obrigação já existente desde o ADR 0040, não uma
decisão nova). **Esta rota não é publicada enquanto o TOTP não estiver
implementado**: até lá, continua respondendo `503
AUTHENTICATION_UNAVAILABLE`, como hoje — nunca um adaptador que force
`MFA == true` sem verificação real. Resposta `200`:

```json
{
  "accessToken": "eyJ...",
  "accessTokenExpiresIn": 600,
  "refreshToken": "opaco-base64url",
  "refreshTokenExpiresIn": 2592000,
  "tokenType": "Bearer",
  "user": {"id": "uuid", "roles": ["platform_admin"]}
}
```

Erros equivalentes ao tenant, mais `401 TOTP_INVALID` e
`403 TOTP_NOT_ENROLLED` (conta de plataforma criada sem TOTP configurado —
plataforma não tem "ativação pendente sem MFA").

### `POST /admin/v1/auth/refresh` e `POST /admin/v1/auth/logout`

Mesma semântica do tenant, sem `companyId` (plataforma não tem empresa) e
sobre `platform.admin_refresh_token`/`platform.admin_login_audit` no control
plane, nunca na célula.

Não há `/admin/v1/auth/bootstrap` nesta fatia: a primeira conta
`platform_admin` é provisionada fora de banda (operação administrativa
direta no control plane, como já ocorre hoje para qualquer configuração de
plataforma) — abrir um endpoint de auto-cadastro de `platform_admin` exigiria
outra decisão de produto, fora do escopo desta fatia.

## Claims do access token (referência)

**Tenant:**

```json
{"iss":"amparius-saas","sub":"uuid-user","tenant_id":"uuid","company_id":"uuid","roles":["owner"],"iat":0,"exp":0,"jti":"uuid"}
```

**Plataforma:**

```json
{"iss":"amparius-platform","aud":"manager","sub":"uuid-admin","roles":["platform_admin"],"iat":0,"exp":0,"jti":"uuid"}
```

Assinatura `EdDSA` (Ed25519); header carrega `kid`. Verificador aceita a
chave pública do `kid` ativo e do anterior durante a janela de rotação, nunca
uma chave fora dessa lista.

## Rate-limit e bloqueio

Contador autoritativo é `failed_attempts`/`locked_until` em
`identity.app_user`/`platform.admin_user` — nunca falha aberto. Rate-limit por
IP (Redis, sliding window) é defesa adicional e pode falhar aberto sem
bloquear login legítimo quando o Redis está fora do ar.

## Testes de contrato mínimos (AUTH-01B)

- Resolução de tenant (PostgreSQL descartável, ADR 0048 §5): mesmo e-mail em
  dois tenants, `identity.resolve_login_candidates` devolve exatamente 2
  linhas sem `email`/`name`; `amparius_app` sem `BYPASSRLS`; login com senha
  certa autentica no tenant certo sem expor quantos tenants existiam.
- Login válido/inválido, bloqueio após N tentativas, zeragem no sucesso.
- Refresh: rotação simples, troca de empresa válida/inválida, reuso detectado
  revogando a família, replay com `Idempotency-Key` idêntico não duplica
  efeito.
- Logout idempotente; revoke exige senha e invalida todas as sessões.
- Bootstrap/convite/recovery: token de uso único, expiração, reuso recusado.
- Plataforma: login sem TOTP recusado; token de tenant rejeitado no
  verificador de plataforma e vice-versa (chaves/`iss` disjuntos).
- Nenhuma linha de auditoria com e-mail, senha ou token em nenhum caminho,
  inclusive de erro — teste que varre colunas persistidas.

## Testes de contrato mínimos (fatia 2 RBAC/Acessos, `bootstrap/complete`
`companyId` opcional)

- Convite com uma única empresa, `companyId` omitido: `200` com sessão, igual
  a informar o único `companyId`.
- Convite com mais de uma empresa, `companyId` omitido: `200
  company_selection_required` com a lista real; token permanece não consumido
  (`consumed_at IS NULL`) e `password_hash` do usuário permanece inalterado.
- Reenvio do mesmo token com `companyId` escolhido da lista: `200` com sessão;
  token passa a `consumed_at` preenchido.
- `companyId` de empresa não vinculada (ou de outro tenant): `403
  COMPANY_NOT_ALLOWED`, token continua não consumido.
- Token já consumido/expirado: `409 TOKEN_ALREADY_USED`/`410 TOKEN_EXPIRED`
  independentemente de `companyId` ter sido informado.

## Testes de contrato mínimos (AUTH-01D.0, `companyId` opcional)

- `companyId` ausente, uma única empresa vinculada: autentica igual a
  informar o único `companyId` (sem mudança perceptível no caso comum).
- `companyId` ausente, mais de uma empresa vinculada, senha correta: `200
  company_selection_required` com a lista real, nenhum token, auditoria
  `company_selection_required` gravada.
- `companyId` ausente, senha errada ou e-mail inexistente: `401
  INVALID_CREDENTIALS` igual a sempre — nunca a lista de seleção.
- Dois tenants com o mesmo e-mail, cada um tornado ambíguo
  independentemente: a lista de seleção devolvida para a senha de um nunca
  contém empresa do outro tenant (PostgreSQL descartável).

## Testes de contrato mínimos (corrida de refresh entre abas, 13/12/2026)

- Duas rotações concorrentes do mesmo refresh token: exatamente uma `200` e
  uma `409 REFRESH_RACE`; nenhuma linha da família revogada, nenhuma auditoria
  `refresh_reuse_detected` e o refresh token da vencedora rotaciona de novo
  com `200` (PostgreSQL descartável).
- Replay do mesmo token antigo depois da janela de 15 s: `401
  REFRESH_REUSE_DETECTED`, família toda revogada e exatamente uma auditoria
  `refresh_reuse_detected`.
- Família revogada por logout/`revoke` (todas as linhas com `revoked_at`):
  `401 REFRESH_INVALID` para qualquer token dela, inclusive replay imediato;
  revogação explícita vence a janela e não grava auditoria de reuso.
- Família com revogação em outra linha e o token replayado ainda não revogado:
  `401 REFRESH_REUSE_DETECTED` com auditoria, nunca `409`
  (`TestRefreshFamilyRevokedIsNeverARace`).
- `Idempotency-Key` repetida com o mesmo token: mesma sessão devolvida, sem
  rotação nova.
- Corrida e reuso de um tenant não revogam família, token nem auditoria de
  outro tenant.
- Corpo do `409`: `code=REFRESH_RACE`, `details` objeto, sem `accessToken` e
  sem `refreshToken`, `Cache-Control: no-store`.
