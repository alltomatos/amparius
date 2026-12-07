---
help_id: erp-acessos-usuario-convidar
title: Convidar usuário
locale: pt-BR
version: 5
app: erp-web
module: identity
screen_id: erp.access.user.invite
kind: modal
status: published
updated_at: 2026-12-07
keywords: [convite, convidar usuário, código de ativação, papel, e-mail]
related: [erp-acessos-usuarios, erp-acessos-usuario-vinculos, erp-acessos-ativacao-conta, administracao-acessos-rbac]
---

## Prop?sito

Cadastre uma pessoa no cat?logo de usu?rios e entregue o link de ativa??o por
um canal seguro. O cadastro usa `POST /v1/identity/users` e deixa a conta
aguardando ativa??o.

## Cadastro e ativa??o

1. No cat?logo, selecione **Novo usu?rio** e informe nome e e-mail.
2. Atribua os grupos e as empresas necess?rios. Pela API, use
   `groups: [{groupId, companyId}]`. Um grupo sem `companyId` vale no tenant.
3. Salve e copie o link de ativa??o exibido. Envie-o por um canal seguro.
4. A pessoa abre o link e define uma senha com pelo menos **6 caracteres**,
   incluindo letras e n?meros. Veja [Ativar conta](erp-acessos-ativacao-conta.md).

## Redefini??o de senha pelo administrador

No cat?logo, abra o usu?rio ativo, selecione **Redefinir senha** e defina uma
senha com pelo menos **6 caracteres**, incluindo letras e n?meros. A opera??o
revoga as sess?es anteriores. Pela API, use
`POST /v1/identity/users/{userId}/reset-password`.

Para uma conta aguardando ativa??o, use a a??o de reenvio da ativa??o no
cat?logo.

## Permiss?es

O cadastro e a redefini??o exigem `identity.user:write`. A API valida o tenant,
as permiss?es e os grupos que o administrador pode atribuir.

## Telas relacionadas

- [Cat?logo de usu?rios](erp-acessos-usuarios.md)
- [V?nculos do usu?rio](erp-acessos-usuario-vinculos.md)
- [Administra??o de acessos](administracao-acessos-rbac.md)
