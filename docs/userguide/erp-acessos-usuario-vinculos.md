---
help_id: erp-acessos-usuario-vinculos
title: Gerenciar vínculos do usuário
locale: pt-BR
version: 3
app: erp-web
module: identity
screen_id: erp.access.user.links
kind: modal
status: published
updated_at: 2026-12-07
keywords: [vínculo, grupo, departamento, empresa, remover vínculo]
related: [erp-acessos-usuarios, administracao-acessos-rbac, erp-acessos-grupo-editar]
---

## Propósito

Mostra a que grupos o usuário pertence e permite adicionar ou remover um
vínculo, opcionalmente restrito a uma empresa. O vínculo é o que dá ao usuário a
soma das permissões do grupo.

## Quando usar

Para dar acesso a um departamento, restringir o acesso a uma empresa ou retirar
um acesso que não deve mais existir. O vínculo é único por usuário + grupo; a
empresa é um atributo do vínculo, não um segundo vínculo.

Pré-requisitos: `identity.user_group:read` para ver; `identity.user_group:write`
para salvar ou remover. Abra pelo botão **Gerenciar vínculos** no diretório de
usuários.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Departamento do vínculo | sim, para salvar | lista de grupos | Recepção |
| Empresa do vínculo | sim, para salvar | Empresa ativa, Empresa do vínculo existente ou Todo o tenant | Empresa ativa |
| Vínculos atuais | não (exibição) | nome do grupo e alcance | Recepção · Empresa ativa |

**Empresa ativa** restringe o vínculo à empresa em uso. **Todo o tenant** vale
para todas as empresas do tenant, sujeito às permissões do grupo.

A tela ainda oferece apenas **Empresa ativa** e **Todo o tenant**. Pela API, o
`companyId` do vínculo aceita **qualquer empresa do tenant** — não só a empresa
ativa da sessão —, mas essa escolha não tem seletor na tela: para vincular a
outra empresa é preciso ativar essa empresa antes, ou usar a API. Empresa que
não pertence ao tenant é recusada com `403 COMPANY_NOT_ALLOWED`, sem gravar
vínculo parcial.

## Ações

- **Salvar vínculo** — cria ou atualiza o vínculo do departamento escolhido com
  a empresa escolhida, usando `Idempotency-Key`. Pela API, equivale a
  `PUT /v1/identity/users/{id}/groups/{groupId}`, que grava o vínculo do grupo
  **e** o vínculo do usuário com a empresa.
- **Remover vínculo** — aparece quando o departamento já está vinculado; remove
  o vínculo inteiro (não existe remoção parcial por empresa).
- **Atualizar dados** — relê o usuário e a lista após conflito.

A remoção incrementa a versão de permissão do usuário: a sessão aberta dele
deixa de valer no próximo clique e ele precisará entrar de novo. Avise antes de
confirmar.

Mover o **último vínculo global** de um `owner` (o único vínculo que o deixa
operar em todas as empresas) para uma empresa específica faz o vínculo global
ser **movido**, não copiado: o usuário fica sem empresa para entrar e recebe
`403 NO_PERMISSION` no próximo acesso. A tela não bloqueia nem avisa hoje; a
recuperação exige administração de banco. Por isso, antes de restringir o
vínculo de um `owner`, acrescente outro vínculo global a ele em vez de editar o
existente.

## Estados

- `loading`: "Carregando…".
- `success`: lista de vínculos com grupo e empresa.
- `empty`: "Nenhum vínculo cadastrado."
- `salvando`: "Salvando…"; depois "Alteração salva.".
- `somente leitura`: sem `identity.user_group:write`, a lista aparece sem
  formulário.
- `conflito`: "409 — Conflito…" com **Atualizar dados**.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `400` | identificador malformado ou chave ausente | mensagem de validação |
| `403 COMPANY_NOT_ALLOWED` | empresa do vínculo é de outro tenant ou não existe | "Empresa não pertence ao tenant." (mensagem da API; a tela ainda não tem texto próprio) |
| `403` | falta permissão ou vínculo acima do próprio acesso | "403 — Acesso negado." |
| `404` | usuário ou grupo inexistente / de outro tenant | "Não foi possível concluir a operação." |
| `409` | conflito de versão | "409 — Conflito…" |

## Permissões

`identity.user_group:read` para consultar; `identity.user_group:write` para
salvar e remover. A API exige que o administrador cubra as permissões do grupo;
para remover, a checagem é conservadora e avalia o grupo como se valesse para
todas as empresas (`403 PERMISSION_ESCALATION`). A checagem de cobertura roda
antes da checagem de empresa: quem não cobre o grupo recebe
`PERMISSION_ESCALATION` mesmo que a empresa também seja inválida.

## Telas relacionadas

- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
- [erp-acessos-grupo-editar](erp-acessos-grupo-editar.md)
