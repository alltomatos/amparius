---
help_id: control-plane-licencas
title: Licenças da empresa
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.entitlements
kind: screen
status: published
updated_at: 2026-12-04
keywords: [licença, entitlement, módulo, quota, validade, uso]
related: [control-plane-empresas, control-plane-detalhe-licenca, control-plane-auditoria]
---

## Propósito

Mostra as licenças (entitlements) da empresa selecionada, uma por módulo, com
situação, tipo, validade e uso da quota. É a porta de entrada do detalhe da
licença e da auditoria.

## Quando usar

Depois de selecionar uma empresa, para saber quais módulos estão liberados,
quais estão revogados ou vencidos e quanto da quota já foi usado. Nesta tela a
licença é apenas consultada; as alterações ficam no detalhe.

Pré-requisitos: empresa selecionada e sessão com `entitlement:read`.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Nome do módulo | não (exibição) | texto; o código canônico aparece no detalhe | Financeiro |
| Situação | não (exibição) | etiqueta de status | ativo |
| Tipo | não (exibição) | texto | modulo |
| Válido até | não (exibição) | data ou "sem validade final" | 31/12/2026 |
| Uso / quota | não (exibição) | números e medidor; "sem quota configurada" quando não há teto | Uso: 3 / 10 |

## Ações

- **Selecionar módulo** — carrega o detalhe da licença e os eventos de auditoria
  daquele módulo. Não altera nada.
- **Anterior / Próxima** — paginação por cursor, até 24 módulos por página.

Conceder, revogar, ajustar quota e ajustar validade são ações do detalhe, não
desta lista.

## Estados

- `loading`: "Carregando entitlements...".
- `success`: `N modulo(s) encontrado(s).`
- `empty`: "Nenhum modulo disponivel para esta empresa."
- `error`: `CÓDIGO: mensagem` com rastreio no rodapé.

O medidor de uso é apenas indicação visual; o número que vale é o par uso/quota
exibido em texto ao lado dele.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | `AUTHENTICATION_REQUIRED: …` |
| `PERMISSION_DENIED` | falta `entitlement:read` | `PERMISSION_DENIED: …` |
| `ENTITLEMENT_UNAVAILABLE` | leitura de licenças indisponível | `ENTITLEMENT_UNAVAILABLE: …` |

## Permissões

Exige `entitlement:read`. `owner`, `admin` e `auditor` têm essa leitura;
`manager` não tem nesta versão. A escrita (`entitlement:write`) é exigida apenas
no detalhe, por `owner` e `admin`.

## Telas relacionadas

- [control-plane-empresas](control-plane-empresas.md)
- [control-plane-detalhe-licenca](control-plane-detalhe-licenca.md)
- [control-plane-auditoria](control-plane-auditoria.md)
