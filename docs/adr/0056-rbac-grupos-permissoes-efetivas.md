# ADR 0056 — RBAC por grupos, permissão efetiva e bloqueio por padrão

Status: aceito · 01/12/2026 · decisões de Ronaldo na rodada das 13 perguntas ·
estende o ADR 0024 (costura de autenticação) e o ADR 0048 (emissor próprio) ·
referencia ADRs 0003, 0007, 0024, 0030, 0040, 0048. Revisão do Analista de
Sistemas pendente antes da implementação. **OIDC/MFA externo e emissão real
de NFS-e continuam adiados por decisão do usuário; MFA de `platform_admin`
(ADR 0040) não é alterado.**

## Contexto

Hoje `identity.role`/`identity.user_role` (ADR 0009) e `auth.RolePolicy`
(ADR 0024) são uma allowlist fixa de cinco papéis — `owner`, `admin`,
`manager`, `operator`, `auditor` — com permissão por papel, sem escopo por
empresa e sem escopo por registro. Isso atende ao MVP, mas não atende à
operação real: uma gerente pode cuidar só da filial A, um operador vê só os
próprios atendimentos, e um gestor de acessos não deve ver financeiro.
Ronaldo decidiu em 01/12/2026:

1. papéis viram **grupos-semente**; autorização lê a permissão efetiva (soma
   dos grupos), sem migração destrutiva;
2. granularidade: **módulo + ação + loja + registro**;
3. owner/admin mais um grupo **gestor de acessos**, que administra usuários e
   grupos sem acesso ao financeiro;
4. mudança vale **imediatamente**, com sessão derrubada ao remover permissão;
5. usuário sem grupo/permissão **não loga**: a tela informa
   "Usuário sem permissão de acesso."

`identity.role`/`identity.user_role` não são aposentados nesta fatia: os
valores existentes viram semente para os grupos e continuam intocados até uma
fatia de limpeza com decisão própria. Nenhuma interface do ADR 0024 muda; o
emissor próprio do ADR 0048 continua emitindo o token.

## Decisão

### 1. Modelo de dados (schema `identity`)

Nova migration forward-only (próximo número livre em `migrations/`):

```sql
CREATE TABLE identity.access_group (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL REFERENCES identity.tenant(id),
    code text NOT NULL,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    system_group boolean NOT NULL DEFAULT false,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT access_group_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT access_group_tenant_code_uq UNIQUE (tenant_id, code)
);

-- Uma permissão pode valer para todo o tenant (company_id NULL) ou só uma
-- empresa. record_scope: all | own.
CREATE TABLE identity.group_permission (
    id uuid PRIMARY KEY DEFAULT public.uuidv7(),
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    module_code text NOT NULL,
    action text NOT NULL,
    company_id uuid,
    record_scope text NOT NULL DEFAULT 'all',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT group_permission_tenant_id_uq UNIQUE (tenant_id, id),
    CONSTRAINT group_permission_tenant_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES identity.access_group (tenant_id, id),
    CONSTRAINT group_permission_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id),
    CONSTRAINT group_permission_scope_ck CHECK (record_scope IN ('all', 'own')),
    CONSTRAINT group_permission_uq UNIQUE (tenant_id, group_id, module_code, action, company_id, record_scope)
);

CREATE TABLE identity.user_group (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    group_id uuid NOT NULL,
    company_id uuid,
    assigned_by uuid,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id, group_id),
    CONSTRAINT user_group_tenant_user_fk FOREIGN KEY (tenant_id, user_id)
        REFERENCES identity.app_user (tenant_id, id),
    CONSTRAINT user_group_tenant_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES identity.access_group (tenant_id, id),
    CONSTRAINT user_group_tenant_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES identity.company (tenant_id, id)
);
```

`company_id` em `user_group` restringe o grupo daquele vínculo à empresa;
`company_id` em `group_permission` restringe a permissão do grupo. A
permissão efetiva para `(user, module, action, company)` é a **união** das
permissões dos grupos do usuário cuja empresa é a do contexto (ou nenhuma,
quando a permissão é global). Não existe negação explícita: adicionar grupo
só acrescenta acesso. `record_scope = 'own'` filtra por dono do registro
(`app.user_id`) na query e no cache do relay.

### 2. Grupos-semente e migração sem destruição

Para cada linha de `identity.role`, criar `identity.access_group` com o mesmo
`code` e `system_group = true`, copiando a matriz de `auth.DefaultRolePolicy`
para `identity.group_permission` (módulo + ação, sem empresa, `record_scope =
'all'`). Para cada `identity.user_role`, inserir `identity.user_group` com o
mesmo usuário e o grupo de mesmo código. A migração é idempotente por
`UNIQUE (tenant_id, code)` e por `PRIMARY KEY (tenant_id, user_id, group_id)`.
`identity.role`, `identity.user_role` e `auth.RolePolicy` permanecem intactos
— a autorização passa a ler a permissão efetiva dos grupos; os papéis só
alimentam a semente e servem de compatibilidade até a fatia de limpeza.

Grupo adicional `access_manager` (gestor de acessos): permissões de
`identity.group:read/write`, `identity.user:read/write`,
`identity.user_group:read/write` e `identity.group_permission:read/write`,
**sem nenhuma permissão de `finance.*`**. Owner/admin continuam com acesso
amplos e podem administrar grupos, usuários e vínculos. Auditor lê, sem
escrita.

### 3. Autorização efetiva e aplicação imediata

`identity.app_user` ganha `permission_version integer NOT NULL DEFAULT 1`,
incrementado na mesma transação de qualquer alteração em `user_group` ou
`group_permission`. O emissor próprio (ADR 0048) acrescenta a claim
`pver` ao access token. Toda requisição autenticada compara `pver` do token
com o valor persistido:

- diferente → `403 PERMISSION_VERSION_MISMATCH`, refresh token da família
  revogado e sessão encerrada; o cliente precisa logar de novo;
- sem grupo ou sem permissão efetiva naquele módulo/ação/empresa → `403`;
- escopo `own` → filtro por `app.user_id` na query (RLS) e no cache offline.

Cache curto em memória é permitido, mas a chave inclui
`(tenant_id, user_id, company_id, permission_version)` e qualquer mudança
incrementa a versão — não existe "esperar o cache expirar" para perda de
permissão. A revogação vale no próximo clique.

### 4. Login sem permissão

Após validar credencial e resolvers de tenant/empresa, o login calcula a
permissão efetiva. Se o usuário não tiver grupo ou não tiver nenhuma permissão
efetiva, o login **não emite token** e responde com erro de autenticação:
**"Usuário sem permissão de acesso."** A mensagem é a mesma para usuário sem
grupo, grupo sem permissão e grupo só de outra empresa — não revela qual
caso ocorreu. Registro em `identity.login_audit` com `result =
'no_permission'`, ampliando o `CHECK` da migration `0043` em nova migration.
Nenhum e-mail, IP, senha ou token entra no log (ADR 0030).

### 5. Fronteiras preservadas

- ADR 0024: `OIDCVerifier`, `MFAVerifier`, `auth.Require`, `ResolveSubject`
  e `user_company` continuam como estão; a nova camada substitui apenas a
  fonte da decisão de permissão (de `RolePolicy` fixa para permissão efetiva).
  Falha de leitura do grupo bloqueia (fail-closed), distinta de permissão
  ausente.
- ADR 0048: emissor próprio segue emitindo JWT EdDSA; `pver` é claim nova e
  opcional em token antigo — token sem `pver` é tratado como versão `1`,
  portanto ainda precisa do valor atual do banco.
- ADR 0040: MFA de `platform_admin` permanece obrigatório; este ADR não
  mexe no emissor de plataforma nem em `/admin/v1`.
- OIDC/MFA externo e NFS-e real seguem **adiados** até a revisão final pré-
  produção, por decisão de Ronaldo; nada aqui os antecipa.

## Consequências

- mais de um grupo por usuário, com escopo por módulo/ação/loja/registro;
  nenhuma escrita em dinheiro ou fiscal sem empresa e permissão no contexto.
- acesso ao financeiro passa a ser explicitamente concedido; grupo de gestão
  de acessos não é backdoor financeiro.
- mudança de grupo derruba a sessão na hora, sem depender de expiração de
  token; isso exige coordenação com o cliente web/desktop (tela de login e
  renovação) na fatia de clientes.
- usuário sem permissão não entra: falha no login, não depois de navegar.
- nenhuma tabela antiga é apagada; `role`/`user_role` ficam como semente e
  legado até decisão futura de limpeza.

## Verificação (a anexar na entrega)

```text
go test ./internal/platform/auth ./internal/modules/identity -count=1 -v
go test -p 1 ./... -count=1
```

Evidência mínima com PostgreSQL real (`amparius_app` sem
`SUPERUSER/BYPASSRLS`): (1) dois grupos somam permissões; (2) permissão só da
filial A é negada na filial B; (3) `record_scope = 'own'` filtra registro de
outro usuário; (4) remover grupo incrementa `permission_version`, o próximo
clique tem `403` e o refresh é revogado; (5) login sem grupo e login com grupo
sem permissão retornam a mesma mensagem e gravam `no_permission` sem PII;
(6) gestor de acessos cria grupo/usuário e não lê financeiro; (7) falha de
leitura do grupo bloqueia com erro distinto de "sem permissão".

## Emenda — rework RBAC-01B (02/12/2026)

Revisão independente apontou cinco correções, aplicadas nesta data sem alterar
as decisões originais:

1. **Anti-escalada (regra de subconjunto).** A administração de acesso só
   concede, edita, atribui ou remove o que o próprio administrador possui.
   Conceder permissão e atribuir vínculo exigem cobertura na empresa
   correspondente (a do vínculo, na atribuição); conceder para todas as
   empresas exige concessão global do administrador. A remoção de vínculo é
   conservadora: o `DELETE` não recebe empresa, então o vínculo é avaliado
   como global, e uma permissão global exige cobertura global quando
   aplicável (alinhado a `docs/contracts/identity-rbac-admin-v1.md`, regra 4). Grupos-semente são imutáveis pela API e seus códigos são
   reservados. Um `access_manager` não vincula ninguém ao grupo `owner`.
2. **Login por empresa.** A permissão efetiva é avaliada na empresa que irá
   para o token, em login, refresh e conclusão de bootstrap — não apenas no
   tenant. Sem permissão, a resposta é `403 NO_PERMISSION` com a mensagem
   "Usuário sem permissão de acesso.", sem token e sem refresh.
3. **`record_scope = 'own'` fail-closed.** Enquanto não existir consumidor de
   negócio que filtre por dono do registro, `own` não é concedível pela API
   (`400`); o critério (3) da verificação acima fica adiado para a fatia que
   implementar o filtro, junto com seu teste de isolamento.
4. **`SECURITY DEFINER` com tenant por parâmetro.** `create_invite` e
   `link_user_groups_from_roles` passam a exigir que o tenant recebido seja o
   `app.tenant_id` da sessão (migration 0053), fechando a brecha cross-tenant.
5. **Ciclo de vida de usuário.** Criação continua no convite/onboarding
   (`/v1/auth/invite` + `/v1/auth/bootstrap/complete`), que agora cria o
   vínculo de grupo; endpoints administrativos de criação/desativação de
   usuário ficam como follow-up explícito
   ([#148](https://github.com/alltomatos/amparius/issues/148)).

O critério (6) da verificação passa a incluir "gestor de acessos administra
grupos e vínculos sem conseguir escalar privilégio".

## Emenda §6 — RBAC-01C, ciclo de vida administrativo (04/12/2026, #148)

Fecha o follow-up da emenda anterior, item 5. Migration 0056 adiciona
`version` em `identity.app_user` (concorrência otimista do PATCH
administrativo, distinta de `permission_version`) e `archived_at` em
`identity.access_group`, mais duas funções `SECURITY DEFINER` com a mesma
guarda de tenant da migration 0053 (`update_user_admin`,
`invalidate_credential_tokens`) e o resultado `'disabled'` em
`login_audit_result_check`.

1. **Criação administrativa de usuário** (`POST /v1/identity/users`) é um
   segundo fluxo, **distinto** do legado `/v1/auth/invite`: aceita grupos já
   na criação, sob a mesma regra de subconjunto do §2. Idempotente pela
   tabela compartilhada `identity.group_mutation_idempotency` (migration
   0055). O legado continua existindo sem a regra de subconjunto; decisão
   sobre uniformizar os dois fica pendente de Ronaldo — **não tomada aqui**.
2. **Edição, desativação e reativação** (`PATCH`, `.../deactivate`,
   `.../reactivate`) usam a mesma concorrência otimista do grupo (`version`),
   agora em `app_user`. Desativar revoga toda sessão na mesma chamada
   (`RevokeAllRefreshTokens`), sem esperar o próximo clique com `pver`
   divergente.
3. **Reenvio de convite** (`.../resend-invite`) invalida qualquer token de
   bootstrap anterior antes de emitir o novo — nunca mais de um link válido.
4. **Revogação de sessão isolada** (`.../revoke-sessions`) existe como ação
   independente de desativar: revoga refresh sem tocar `status`/`version`.
5. **Arquivamento de grupo** (`.../archive`) é a via correta para um grupo
   customizado em uso deixar de aceitar novo vínculo ou nova matriz,
   preservando histórico para auditoria; `DELETE` exige grupo sem nenhum uso.
   Grupo-semente permanece protegido em ambas as rotas (§2, item 1).
   **Desarquivamento está fora desta fatia** — sem critério de aceite fechado.
6. **Correção de segurança preservada.** Usuário `status = disabled` não
   autentica mesmo com senha correta (`403 ACCOUNT_DISABLED`), auditado como
   `'disabled'`; esta checagem já existia antes dos handlers HTTP desta
   emenda e não foi alterada por ela.
7. **Achado da revisão:** a resposta de usuário (`accessUserResponse`) não
   incluía `version`, inviabilizando o cliente montar o próximo `PATCH` sem
   outra consulta. Corrigido nesta emenda — `version` agora acompanha
   `permissionVersion` em toda resposta de usuário.

Evidência: suíte `internal/modules/identity/rbac01c_user_lifecycle_test.go`
contra PostgreSQL real (papel `amparius_app` `NOSUPERUSER`/`NOBYPASSRLS`),
cobrindo criação com idempotência e replay, `EMAIL_TAKEN`, `VERSION_CONFLICT`,
arquivamento com histórico preservado, bloqueio de vínculo em grupo
arquivado, `GROUP_IN_USE` na exclusão, grupo/usuário de sistema protegidos,
reenvio de convite, desativar/reativar/revogar sessão e login de usuário
`disabled`. Suíte completa de `internal/modules/identity` (RBAC-01A/B/C)
seguiu verde após a mudança.
