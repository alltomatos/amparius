---
help_id: administracao-acessos-rbac
title: Administração de acessos: grupos
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.access.groups
kind: screen
status: published
updated_at: 2026-12-04
keywords: [grupos, permissões, departamentos, acesso, rbac, vínculo]
related: [erp-acessos-grupo-criar, erp-acessos-grupo-editar, erp-acessos-usuarios, erp-acessos-usuario-vinculos]
---

## Propósito

Lista os grupos de acesso (departamentos) do tenant e serve de entrada para a
matriz de permissões. O acesso de um usuário é a **soma dos grupos** a que ele
está vinculado, e cada permissão vale para um **módulo + ação**, opcionalmente
limitada a uma empresa. Não existe negação explícita.

## Quando usar

Para criar um departamento, revisar as permissões de um grupo existente ou
localizar onde um acesso é concedido antes de mexer em usuários. Abra
**Cadastros** (`#/cadastros`) no menu ou pelo atalho em Configurações.

Pré-requisitos: `identity.group:read` na empresa ativa. Sem essa concessão, o
link direto informa que o módulo está indisponível.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar grupos | não | texto; filtra nome e código na lista carregada | Recepção |
| Nome do grupo | não (exibição) | texto | Recepção |
| Código | não (exibição) | minúsculas, letras/números/`_` | recepcao |
| Indicador de sistema | não (exibição) | "Grupo de sistema" quando aplicável | — |
| Usuários vinculados | não (exibição) | hoje "total indisponível" | — |

Termos usados nas telas:

- **Grupo-semente:** grupo criado pela instalação (`owner`, `admin`, `manager`,
  `operator`, `auditor`, `access_manager`). Não pode ser editado nem renomeado
  pela API; o código é reservado.
- **Permissão:** par `módulo:ação` (por exemplo, `party:read`), com empresa
  opcional. Sem empresa, vale para todas as empresas do tenant.
- **Vínculo:** ligação entre usuário e grupo, opcionalmente restrita a uma
  empresa.

## Ações

- **Buscar grupos** — filtra a lista já carregada, sem nova consulta.
- **Criar grupo** — abre o modal de criação (só com `identity.group:write`).
- **Editar grupo / Detalhes** — abre o modal do grupo. Grupos de sistema abrem
  somente em modo detalhe; grupos personalizados permitem renomear e editar a
  matriz, conforme a permissão.
- **Atualizar** — repete a leitura quando ela falha.

A tela **não** exclui, arquiva nem desativa grupo. Essas operações existem
apenas pela API nesta versão.

## Estados

- `loading`: "Carregando…".
- `success`: lista de grupos com nome, código e indicador de sistema.
- `empty`: "Nenhum grupo cadastrado." ou "Nenhum grupo corresponde à busca.".
- `erro`: mensagem do erro com botão **Atualizar**.
- `sem permissão`: "403 — Acesso negado." quando o escopo de acesso não é
  resolvido.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `401` | sessão inválida ou expirada | "401 — Sessão inválida ou expirada. Entre novamente." |
| `403` | falta permissão ou acesso acima do próprio | "403 — Acesso negado." |
| `409` | conflito ao salvar | "409 — Conflito. Consulte os dados atuais antes de tentar novamente." |
| outro | falha não mapeada | "Não foi possível concluir a operação." |

## Permissões

| Ação | Permissão exigida |
|---|---|
| Ver grupos | `identity.group:read` |
| Criar e renomear grupo | `identity.group:write` |
| Ver a matriz | `identity.group_permission:read` |
| Substituir a matriz | `identity.group_permission:write` |

`owner` e `admin` têm todas; `access_manager` tem as de administração de acesso,
sem nenhuma permissão de `finance.*`; `auditor` só lê. Ninguém concede acima do
que possui (`403 PERMISSION_ESCALATION`).

## Telas relacionadas

- [erp-acessos-grupo-criar](erp-acessos-grupo-criar.md)
- [erp-acessos-grupo-editar](erp-acessos-grupo-editar.md)
- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
