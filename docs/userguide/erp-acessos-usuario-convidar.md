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

## Propósito

Cadastre uma pessoa no catálogo de usuários e entregue o link de ativação por
um canal seguro. O cadastro usa `POST /v1/identity/users` e deixa a conta
aguardando ativação.

## Quando usar

Quando uma pessoa precisa de acesso ao tenant pela primeira vez.

## Campos

Informe nome, e-mail e os grupos e empresas que a pessoa deve acessar.

## Ações

1. No catálogo, selecione **Novo usuário** e informe nome e e-mail.
2. Atribua os grupos e as empresas necessários. Pela API, use
   `groups: [{groupId, companyId}]`. Um grupo sem `companyId` vale no tenant.
3. Salve e copie o link de ativação exibido. Envie-o por um canal seguro.
4. A pessoa abre o link e define uma senha com pelo menos **6 caracteres**,
   incluindo letras e números. Veja [Ativar conta](erp-acessos-ativacao-conta.md).

**Redefinição de senha pelo administrador**

No catálogo, abra o usuário ativo, selecione **Redefinir senha** e defina uma
senha com pelo menos **6 caracteres**, incluindo letras e números. A operação
revoga as sessões anteriores. Pela API, use
`POST /v1/identity/users/{userId}/reset-password`.

Para uma conta aguardando ativação, use a ação de reenvio da ativação no
catálogo.

## Estados

O cadastro fica aguardando ativação até a pessoa definir a senha.

## Erros

Se a senha não cumprir a política, corrija o valor e tente novamente. Para uma conta pendente, reenvie a ativação.

## Permissões

O cadastro e a redefinição exigem `identity.user:write`. A API valida o tenant,
as permissões e os grupos que o administrador pode atribuir.

## Telas relacionadas

- [Catálogo de usuários](erp-acessos-usuarios.md)
- [Vínculos do usuário](erp-acessos-usuario-vinculos.md)
- [Administração de acessos](administracao-acessos-rbac.md)
