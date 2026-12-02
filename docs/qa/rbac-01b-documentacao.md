# Documentação de RBAC-01B (#146) — auditoria e evidências

Data: 02/12/2026 · Issue: #146 / RBAC-01B · Decisão: [ADR
0056](../adr/0056-rbac-grupos-permissoes-efetivas.md) · Contrato:
[identity-rbac-admin-v1](../contracts/identity-rbac-admin-v1.md).

Base documentada: `de82d0b` (rework que fecha escalada e brecha cross-tenant)
mais `ecdea2c` (interseção vínculo×permissão na permissão efetiva), no worktree
`D:\dev\amparius-rbac-146`, branch `feat/rbac-01b-permissao-efetiva`. Nenhum
arquivo de código, migration, teste ou configuração foi alterado neste commit —
somente documentação.

## O que estava desatualizado e onde foi corrigido

| Onde | O que estava errado | Correção |
| --- | --- | --- |
| `docs/userguide/authentication.md` | Dizia que os papéis são atribuídos em `identity.user_role` e que a autorização é por papel. | Passa a declarar que a autorização lê a permissão efetiva de `identity.user_group`/`identity.group_permission`; papéis são semente/legado; inclui `NO_PERMISSION` e o link do novo guia. |
| `docs/data/DER.md` §1 | Diagrama sem `ACCESS_GROUP`, `GROUP_PERMISSION`, `USER_GROUP` e sem `permission_version`; texto dizia que os papéis eram avaliados pela allowlist RBAC. | Entidades e relações adicionadas; nova seção "RBAC por grupos e permissão efetiva" com interseção vínculo×permissão, `pver`, grupos protegidos e guard cross-tenant. Onboarding passa a citar o vínculo de grupo da migration 0051. |
| `docs/architecture/ARCHITECTURE.md` §4 e §9 | Módulo `identity` e segurança descritos como "papel"; texto dizia "RBAC (papel) + ABAC". | `identity` lista grupos e permissão efetiva; §9 descreve grupos, interseção, `pver`, revogação, anti-escalada e guard `SECURITY DEFINER`. §8 passa a dizer que o gateway de IA aplica permissão efetiva. |
| `docs/prd/PRD.md` RF-002 e RNF Segurança | RF-002 fixava cinco papéis com permissão por módulo, sem grupos. | RF-002 passa a grupos com escopo por empresa; novo RF-005 cobre a administração de acesso; RNF cita permissão efetiva com revogação imediata e fail-closed. |
| `docs/design/frontend-spec.md` §3, CP-08 | CP-08 prometia "convidar, atribuir papéis e vínculo empresa", o que a fatia não entrega; erros citavam `STALE_VERSION`. | CP-08 descreve grupos, matriz e vínculos, lista os IDs de ajuda, os erros reais (`PERMISSION_ESCALATION`, `GROUP_PROTECTED`, `RESERVED_GROUP`, `VERSION_CONFLICT`, `NO_PERMISSION`, `PERMISSION_VERSION_MISMATCH`) e registra que convite/CRUD de usuário é follow-up #148. |
| `docs/design/mvp-mockup-gap-matrix.md` | Dizia apenas "middleware RBAC / ADR 0024" para CP-08. | Registra a entrega de API da #146, o contrato e que a tela continua ausente. |
| `docs/design/ux-navegacao-modulos-client-web.md` | Usava "papel" para a regra de visibilidade, agora ambíguo. | Nota de terminologia: "papel" ali significa permissão efetiva; a regra de visibilidade não foi reaberta. |
| `docs/userguide/client-web-navegacao-modulos.md` | Dizia "papel do usuário" e "política de papéis" na visibilidade de módulos. | Passa a "permissão efetiva (soma dos grupos)" e "grupos de acesso"; a afirmação de que Estoque dependia de ausência de permissão na política foi substituída pela configuração real de módulos visíveis. |
| `docs/contracts/auth-http-v1.md` | Passo 5 dizia que papéis vinham de `identity.user_role` e eram avaliados por allowlist; não citava `pver`. | Passos 5–6 passam a exigir `pver` = `permission_version` e permissão efetiva por grupos; tabela de bloqueio ganha `PERMISSION_VERSION_MISMATCH` e falhas 503 de resolução/versão. |
| `docs/contracts/identity-rbac-admin-v1.md` | Follow-up sem número, tabela de erros sem `PERMISSION_VERSION_CHECK_FAILED`, sem a interseção vínculo×permissão e sem link para o guia. | Aponta #148, adiciona o erro 503, registra a interseção e o link do guia; status cita o guia. |
| `docs/adr/0056-...md` §5 | Follow-up de ciclo de vida sem issue. | Aponta #148. |
| `docs/ENGINEERING.md` HARDEN-01A | Dizia "papel persistido" e "permissão RBAC". | Passa a `pver`, permissão efetiva e link do ADR 0056. |
| `docs/uml/UML.md` §4 | Sequência do agente carregava "escopo do tenant + papel". | Passa a "permissão efetiva (pver)". |
| `docs/operations/hml-app-publicacao.md` | Dizia que empresa e papel vinham do token. | Passa a empresa e permissão efetiva. |

## Guia do usuário e ajuda contextual

Novo arquivo: [administracao-acessos-rbac.md](../userguide/administracao-acessos-rbac.md),
com ID estável `administracao-acessos-rbac` e IDs por tela/modal:

- `admin-acessos-lista-grupos`
- `admin-acessos-modal-novo-grupo`
- `admin-acessos-modal-renomear-grupo`
- `admin-acessos-matriz-permissoes`
- `admin-acessos-lista-usuarios`
- `admin-acessos-modal-vincular-grupo`
- `admin-acessos-modal-remover-vinculo`
- `admin-acessos-login-sem-permissao`
- `admin-acessos-sessao-revogada`
- `admin-acessos-erros`

O guia cobre propósito, campos, ações, estados e erros de cada tela/modal, a
regra de subconjunto, a interseção vínculo×permissão, os grupos protegidos,
`NO_PERMISSION`, `pver`/revogação, `own` fail-closed e os limites explícitos
(sem UI, sem relay, sem OIDC/MFA externo, sem NFS-e, sem CRUD de usuário).
Nenhum valor fiscal, alíquota, CST, NCM ou CFOP é citado; exemplos usam
"Recepção" e "Funerária Exemplo", sem PII real.

## Numeração de migrations

Nesta branch, a cadeia RBAC é:

| Assunto | Arquivo nesta branch |
| --- | --- |
| Schema de grupos, permissões, vínculos e `permission_version` | `0048_identity_rbac_groups.sql` |
| Resultado `no_permission` em `identity.login_audit` | `0049_identity_login_audit_no_permission.sql` |
| Funções de administração e vínculo no convite | `0050_identity_rbac_admin.sql` |
| Semente de grupos no onboarding/criação de tenant | `0051_identity_rbac_onboarding_seed.sql` |
| Guard de tenant nas funções `SECURITY DEFINER` | `0052_identity_definer_tenant_guard.sql` |

A `main` depois do commit de renumeração `3ba2ac8` (que resolveu a colisão com
a cadeia financeira) desloca as mesmas migrations em +1: 0049, 0050, 0051, 0052
e 0053. Ao integrar esta documentação com a `main`, os números citados no guia
e no contrato devem acompanhar a renumeração; os nomes de tabela, função e
comportamento não mudam.

## Verificação executada

```text
$ git status --short
(limpo antes do commit)

$ git diff --check
(sem saída — nenhum espaço em branco problemático)

$ git diff --name-only
docs/... (somente arquivos .md)
```

Conferência de links relativos dos arquivos alterados: todos os alvos existem
(`docs/contracts/identity-rbac-admin-v1.md`, `docs/adr/0056-...md`,
`docs/userguide/administracao-acessos-rbac.md`).

## O que continua não verificado

- Não houve nova execução de teste de código: a fatia de código já foi aprovada
  pelo Analista em `ecdea2c`, e este commit não toca código. A prova de
  comportamento continua nos testes `rbac01b_rework_test.go`,
  `rbac01b_scope_intersection_integration_test.go`,
  `rbac01b_definer_tenant_test.go` e `effective_gate_test.go`.
- Não existe tela; o guia descreve o contrato, não uma UI validada.
- Relay/offline, OIDC/MFA externo, NFS-e e CRUD administrativo de usuário
  (#148) seguem fora desta entrega.
