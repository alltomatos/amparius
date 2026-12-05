---
help_id: erp-acessos-grupo-editar
title: Editar grupo e matriz de permissões
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.access.group.edit
kind: modal
status: published
updated_at: 2026-12-04
keywords: [editar grupo, renomear, matriz, permissões, módulo, ação, empresa]
related: [administracao-acessos-rbac, erp-acessos-grupo-criar, erp-acessos-usuario-vinculos]
---

## Propósito

Mostra o detalhe de um grupo e permite renomeá-lo e substituir a matriz de
permissões. A matriz define o que o grupo concede: cada linha é um par
módulo + ação, opcionalmente limitado a uma empresa.

## Quando usar

Para corrigir o nome de um grupo personalizado ou revisar o que ele concede.
Grupos-semente abrem em modo detalhe, sem edição. Abra o grupo pela lista de
**Cadastros → Grupos**.

Pré-requisitos: `identity.group:read` para ver; `identity.group:write` para
renomear; `identity.group_permission:read` para ver a matriz;
`identity.group_permission:write` para editá-la.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Código | não (exibição) | texto | recepcao |
| Versão | não (exibição) | inteiro | 3 |
| Nome do grupo | sim, ao renomear | texto até 120 caracteres | Recepção |
| Módulo (por linha) | sim | código do módulo | finance |
| Ação (por linha) | sim | código da ação | read |
| Empresa (por linha) | não | Todo o tenant ou Empresa ativa | Empresa ativa |
| Alcance | não (exibição) | "Todos os registros" | — |

O filtro por dono (`own`) não é oferecido: o editor salva apenas alcance `all`.
Permissão herdada com alcance diferente bloqueia a edição em vez de ser
reescrita em silêncio.

## Ações

- **Salvar nome** — envia o nome novo e a versão lida do grupo. Não altera
  permissões nem derruba sessões.
- **Adicionar permissão** — acrescenta uma linha em branco.
- **Remover** — remove a linha escolhida (só antes de salvar).
- **Salvar permissões** — envia a matriz **inteira** com a versão da matriz.
  Não é edição incremental: o que não estiver na lista deixa de valer.
- **Atualizar dados** — relê o grupo e a matriz depois de um conflito.

Salvar a matriz incrementa a versão do grupo e a versão de permissão de todos os
usuários do grupo na mesma transação.

## Estados

- `loading`: "Carregando…" no detalhe e na matriz.
- `success`: "Alteração salva." e a lista é atualizada.
- `empty`: "Nenhuma permissão cadastrada." — o grupo não concede nada.
- `somente leitura`: grupo-semente ou perfil sem escrita; sem formulário de
  edição.
- `alcance incompatível`: "A edição está indisponível enquanto houver permissões
  com alcance incompatível."
- `empresa fora do escopo`: "A edição exige acesso ao cadastro das empresas
  vinculadas."
- `conflito`: mensagem com **Atualizar dados**.

## Erros

| Código | Quando aparece | O que o modal diz |
|---|---|---|
| `400` | módulo/ação fora do padrão, `own` ou empresa malformada | mensagem de validação; nada é gravado |
| `403 PERMISSION_ESCALATION` | linha acima do acesso do administrador | mensagem de acesso negado |
| `403 GROUP_PROTECTED` | tentativa de editar grupo-semente | grupo definido pela instalação |
| `409 VERSION_CONFLICT` | outra sessão salvou antes | "409 — Conflito…"; reler e revisar |
| `400` com limite excedido | mais de 200 linhas | reduza a matriz |

## Permissões

`identity.group:read` e `identity.group_permission:read` para consultar;
`identity.group:write` para renomear; `identity.group_permission:write` para
salvar a matriz. Ninguém concede o que não possui na mesma empresa; a API
responde `403 PERMISSION_ESCALATION` e não grava nada.

## Telas relacionadas

- [administracao-acessos-rbac](administracao-acessos-rbac.md)
- [erp-acessos-grupo-criar](erp-acessos-grupo-criar.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
