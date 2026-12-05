---
help_id: erp-acessos-usuarios
title: Usuários e departamentos
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.access.users
kind: screen
status: published
updated_at: 2026-12-04
keywords: [usuários, departamentos, status, convite, vínculos, busca]
related: [erp-acessos-usuario-convidar, erp-acessos-usuario-vinculos, administracao-acessos-rbac]
---

## Propósito

Diretório de usuários da empresa ativa: nome, e-mail, situação da conta,
departamentos visíveis e acesso aos vínculos de cada pessoa. É o ponto de
entrada para convidar um usuário e para ver a que grupos ele pertence.

## Quando usar

Para localizar um usuário, conferir a situação da conta ou revisar os
departamentos antes de conceder ou retirar acesso. Abra **Cadastros → Usuários**
(`#/cadastros/usuarios`).

Pré-requisitos: `identity.user:read` para listar; `identity.user_group:read`
para ver vínculos e filtrar por departamento; `identity:write` para convidar.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar usuários | não | texto; filtra nome e e-mail | Usuário Exemplo |
| Status | não | Todos, Ativo, Inativo, Suspenso, Aguardando ativação | Ativo |
| Departamento nesta página | não | lista de grupos; vale só para a página atual | Recepção |
| Usuário | não (exibição) | iniciais, nome, e-mail, etiquetas de grupo e status | UE |

O filtro por departamento consulta os vínculos dos até 12 usuários da página
atual, não do diretório inteiro. A tela avisa isso ao lado do filtro.

## Ações

- **Buscar** — filtra no navegador e volta à primeira página.
- **Filtrar por status** — usa os status presentes na lista carregada.
- **Filtrar por departamento** — mostra só quem tem aquele vínculo **nesta
  página**; se algum vínculo não puder ser verificado, a tela avisa e mostra
  apenas os confirmados.
- **Novo usuário** — abre o convite (só com `identity:write`).
- **Gerenciar vínculos** — abre o modal do usuário (só com
  `identity.user_group:read`).
- **Anterior / Próxima** — paginação local de 12 em 12.

## Estados

- `loading`: "Carregando…".
- `success`: lista com nome, e-mail, grupos e status.
- `empty`: "Nenhum usuário cadastrado." ou "Nenhum usuário corresponde aos
  filtros.".
- `sem leitura de usuários`: "A listagem de usuários exige permissão de leitura
  de usuários."
- `sem vínculos`: "Sem departamentos" no cartão do usuário.
- `verificando vínculos`: "Verificando vínculos nesta página…".
- `vínculos parciais`: aviso de que alguns vínculos não puderam ser verificados.

Quando a lista atinge 200 usuários (limite da consulta), a tela avisa que a
busca abrange esses 200, não o diretório inteiro.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `401` | sessão expirada | "401 — Sessão inválida ou expirada. Entre novamente." |
| `403` | falta permissão de leitura | "403 — Acesso negado." |
| `409` | conflito em escrita | "409 — Conflito…" |
| outro | falha não mapeada | "Não foi possível concluir a operação." |

## Permissões

`identity.user:read` para listar; `identity.user_group:read` para vínculos;
`identity:write` para convidar. `auditor` lê; `owner`, `admin` e
`access_manager` administram conforme o subconjunto de permissões.

## Telas relacionadas

- [erp-acessos-usuario-convidar](erp-acessos-usuario-convidar.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
