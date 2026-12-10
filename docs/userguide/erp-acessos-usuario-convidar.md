---
help_id: erp-acessos-usuario-convidar
title: Criar usuário e entregar a ativação
locale: pt-BR
version: 8
app: erp-web
module: identity
screen_id: erp.access.user.invite
kind: modal
status: published
updated_at: 2026-12-10
keywords: [criar usuário, convite, código de ativação, grupos, empresa]
related: [erp-acessos-usuarios, erp-acessos-ativacao-conta, erp-acessos-usuario-vinculos, administracao-acessos-rbac]
---

## Propósito

Cria um usuário no diretório da empresa ativa, com grupos iniciais opcionais, e
mostra uma única vez o **Código de ativação** que a pessoa usa para definir a
senha. O convite legado (`POST /v1/auth/invite`) e o antigo modal "Convidar
usuário" foram removidos na fatia 3; este é o fluxo atual de criação.

## Quando usar

Quando uma pessoa precisa de acesso e ainda não tem usuário. O usuário nasce
como **Aguardando ativação** e permanece no catálogo até concluir a ativação em
`#/ativar-conta`; nesse estado o cartão dele não oferece **Redefinir senha**.

Entregue o código por um canal seguro. Se ele se perder, use **Reenviar
convite** no diretório: o código anterior é invalidado e um novo é mostrado uma
vez.

Pré-requisitos: `identity.user:write` para criar. Para escolher grupos, a tela
também precisa ler a lista de grupos.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Nome | sim | texto | Usuário Exemplo |
| E-mail | sim | e-mail | e-mail do usuário |
| Grupos iniciais | sim (ao menos um) | caixas de seleção com os grupos ativos | Recepção |
| Empresa do vínculo | não, por grupo | Empresa ativa ou Todo o tenant | Empresa ativa |
| Código de ativação | não (exibição após salvar) | código mostrado uma única vez | — |

O rótulo do campo indica "(ao menos um)". Sem grupo marcado, o envio é
bloqueado com "Sem grupo, o usuário não conseguirá ativar o acesso. Selecione
ao menos um grupo." e o foco vai para o primeiro grupo; nada é enviado. A
empresa do vínculo vale por grupo escolhido: **Empresa ativa** restringe à
empresa em uso; **Todo o tenant** vale para todas as empresas do tenant.

Ter ao menos um grupo **não garante** a ativação: o grupo precisa de empresa e
de permissão efetiva. Grupo só com "Todo o tenant" falha na ativação com `403
COMPANY_NOT_ALLOWED` (o token não é consumido); grupo sem permissão efetiva
falha com `403 NO_PERMISSION` e consome o token (a repetição dá `409
TOKEN_ALREADY_USED`), exigindo novo convite.

## Ações

- **Criar usuário** — cria o usuário e o vínculo com os grupos marcados. Repetir
  o mesmo envio com a mesma chave não cria duplicata.
- **Copiar o código** — o código aparece uma única vez, no lugar do formulário;
  copie antes de fechar. A tela não copia sozinha.
- **Fechar** — encerra o modal; o código não pode ser consultado de novo.
- **Reenviar convite** — no cartão de um usuário **Aguardando ativação**, emite
  um novo código e invalida o anterior. Só funciona se o usuário tiver ao menos
  um grupo vinculado a uma empresa. O botão fica bloqueado (focável, sem abrir
  diálogo) e o motivo aparece sob ele em dois casos: sem grupo ("Usuário sem
  grupo. Atribua um grupo antes de reenviar o convite."; em es-419: "Usuario sin
  grupo. Asigne un grupo antes de reenviar la invitación.") e com vínculos só em
  "Todo o tenant" ("Vincule um grupo do usuário a uma empresa antes de reenviar o convite."; em es-419: "Vincule un grupo del usuario a una empresa antes de reenviar la invitación."). Ao vincular um grupo a uma
  empresa em **Gerenciar vínculos**, o botão volta a funcionar, com ou sem
  recarregar a página. Se a consulta dos vínculos falhar, o botão fica
  disponível e a confirmação abre normalmente.
- **Ativar conta** — a pessoa abre `#/ativar-conta`, define a senha e entra;
  o passo a passo está em
  [erp-acessos-ativacao-conta](erp-acessos-ativacao-conta.md).

## Estados

- `idle`: formulário com nome, e-mail e grupos.
- `salvando`: campos desabilitados; "Salvando…".
- `sucesso`: "Código de ativação" e o aviso para copiar antes de fechar.
- `erro`: mensagem do erro; o formulário continua disponível para correção.
- `aguardando ativação`: o usuário aparece no diretório, mas ainda não entra.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `400 VALIDATION_ERROR` | nome, e-mail ou grupo inválido; chave ausente | mensagem de validação |
| `403 PERMISSION_ESCALATION` | grupo acima do próprio acesso do administrador | "403 — Acesso negado." |
| `409 EMAIL_TAKEN` | e-mail já cadastrado no tenant | "Já existe um usuário com esse e-mail." |
| `409 GROUP_ARCHIVED` | grupo arquivado escolhido | "O grupo está arquivado." |
| `409 IDEMPOTENCY_CONFLICT` | mesma chave com corpo diferente | mensagem de conflito |
| `401` | sessão expirada | entrar novamente |

## Permissões

`identity.user:write` para criar. Cada grupo atribuído passa pela regra de
subconjunto: o administrador só atribui o que ele próprio cobre, na empresa do
vínculo. Grupo arquivado é recusado.

## Telas relacionadas

- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [erp-acessos-ativacao-conta](erp-acessos-ativacao-conta.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
