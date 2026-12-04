---
help_id: erp-acessos-grupo-criar
title: Criar grupo de acesso
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.access.group.create
kind: modal
status: published
updated_at: 2026-12-04
keywords: [criar grupo, código, nome, grupo de acesso]
related: [administracao-acessos-rbac, erp-acessos-grupo-editar]
---

## Propósito

Cria um grupo de acesso personalizado e vazio. As permissões são definidas
depois, na matriz do grupo; criar o grupo não concede nada por si só.

## Quando usar

Quando faltar um departamento que não é um dos grupos-semente da instalação.
Antes de criar, confira se o código desejado já existe.

Pré-requisitos: `identity.group:write` na empresa ativa.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Código | sim | minúsculas, começa com letra, aceita letras, números e `_`, até 64 caracteres, único | recepcao |
| Nome | sim | texto até 120 caracteres | Recepção |

Código de grupo-semente é reservado e não pode ser reutilizado. O código não
muda depois de criado; para corrigir, crie outro grupo.

## Ações

- **Salvar grupo** — cria com `Idempotency-Key` e atualiza a lista.
- **Cancelar / fechar** — fecha o modal sem criar.

Repetir o mesmo envio com a mesma chave e o mesmo conteúdo devolve o grupo já
criado, sem duplicar. Mudar o conteúdo exige fechar e reabrir o modal para gerar
nova chave.

## Estados

- `idle`: campos vazios; código em minúsculas.
- `salvando`: campos e botões desabilitados; "Salvando…".
- `salvo`: "Alteração salva." e a lista é atualizada.
- `erro de validação`: mensagem e campo em foco.
- `conflito`: mensagem com **Atualizar dados** para reler a lista.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `400` | campo inválido ou ausente | mensagem do erro de validação |
| `403` | falta `identity.group:write` ou código reservado | "403 — Acesso negado." |
| `409` | código já em uso ou conflito de versão | "409 — Conflito…"; escolha outro código |
| `401` | sessão expirada | entrar novamente |

## Permissões

Exige `identity.group:write`. Sem ela, o botão **Criar grupo** nem aparece na
lista. A API revalida a permissão e a regra de subconjunto.

## Telas relacionadas

- [administracao-acessos-rbac](administracao-acessos-rbac.md)
- [erp-acessos-grupo-editar](erp-acessos-grupo-editar.md)
