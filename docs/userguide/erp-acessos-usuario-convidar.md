---
help_id: erp-acessos-usuario-convidar
title: Convidar usuário
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.access.user.invite
kind: modal
status: published
updated_at: 2026-12-04
keywords: [convite, convidar usuário, código de ativação, papel, e-mail]
related: [erp-acessos-usuarios, erp-acessos-usuario-vinculos, administracao-acessos-rbac]
---

## Propósito

Cria um convite para uma pessoa entrar na **empresa ativa** e mostra, uma única
vez, o código de ativação que ela deve usar. O convite usa o fluxo legado
`POST /v1/auth/invite`; a entrega do código é manual.

## Quando usar

Quando uma pessoa precisa de acesso e ainda não tem usuário na empresa. Depois
de criado, o código deve ser entregue por um canal seguro; ele não é reenviado
pela tela.

Pré-requisitos: `identity:write` na empresa ativa. O convite fica restrito à
empresa ativa; não é possível convidar para outra empresa por este modal.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Nome | sim | texto | Usuário Exemplo |
| E-mail | sim | e-mail | e-mail do convidado |
| Código do papel | sim | código do papel-semente, sem espaços | operator |

O convite legado **não** aplica a regra de subconjunto do fluxo administrativo
novo. Para convites sujeitos à anti-escalada, use a API `POST /v1/identity/users`
(ainda sem tela nesta versão).

## Ações

- **Gerar convite** — cria o convite e troca o formulário pelo bloco do código
  de ativação.
- **Copiar o código** — o campo é somente leitura e recebe foco automático para
  facilitar a cópia; a tela não copia sozinha.
- **Fechar** — encerra o modal. O código não pode ser consultado de novo por
  esta tela.

Repetir o mesmo envio com a mesma chave devolve o mesmo convite; não cria dois.

## Estados

- `idle`: formulário com nome, e-mail e papel.
- `salvando`: campos desabilitados; "Salvando…".
- `sucesso`: "Convite criado. Copie o código antes de fechar e entregue-o ao
  convidado por um canal seguro." e o campo do código.
- `erro`: mensagem do erro; o formulário continua disponível para correção.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `400` | e-mail, nome ou papel inválidos | mensagem de validação |
| `403` | falta `identity:write` | "403 — Acesso negado." |
| `409` | e-mail já cadastrado ou conflito | "409 — Conflito…" |
| `401` | sessão expirada | entrar novamente |

## Permissões

Exige `identity:write`. Sem ela, o botão **Novo usuário** não aparece no
diretório. A API revalida a permissão e o tenant da sessão.

## Telas relacionadas

- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
