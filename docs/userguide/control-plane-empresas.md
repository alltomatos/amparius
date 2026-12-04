---
help_id: control-plane-empresas
title: Empresas do tenant
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.companies
kind: screen
status: published
updated_at: 2026-12-04
keywords: [empresas, cnpj, filtro, paginação]
related: [control-plane-contexto-ativo, control-plane-licencas, control-plane-detalhe-licenca]
---

## Propósito

Lista as empresas do tenant autorizado e serve de ponto de partida para abrir as
licenças de uma empresa. Cada cartão mostra a razão social, a situação, o CNPJ
mascarado e o tipo da empresa.

## Quando usar

Antes de consultar ou alterar licenças: escolha a empresa que será analisada.
A lista é sempre do tenant do token; não existe seletor de tenant.

Pré-requisitos: sessão com `context:read`. Nesta versão a empresa não é criada
nem editada por esta tela.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar empresa | não | texto livre; filtra a página carregada por razão social | Funerária Exemplo |
| Cartão de empresa | não (exibição) | razão social, situação, CNPJ mascarado, tipo | Funerária Exemplo Ltda. · ativo |

## Ações

- **Buscar** — filtra, no navegador, apenas as empresas já carregadas na página.
  Não faz nova consulta e não busca no tenant inteiro.
- **Selecionar empresa** — carrega as licenças daquela empresa na seção
  seguinte. Não navega para outra página.
- **Anterior / Próxima** — paginação por cursor, doze empresas por página.
  Voltar usa o histórico de cursores já visitados.

Criar, editar, desativar ou trocar de empresa **não existe** nesta tela.

## Estados

- `loading`: "Carregando empresas...".
- `success`: `N empresa(s) no contexto autorizado.`
- `empty`: "Nenhuma empresa encontrada para este filtro." quando a busca ou a
  página não trazem resultado.
- `error`: `CÓDIGO: mensagem` e o rastreio no rodapé.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | `AUTHENTICATION_REQUIRED: …` |
| `PERMISSION_DENIED` | falta `context:read` | `PERMISSION_DENIED: …` |
| `UNAVAILABLE` | API indisponível | `UNAVAILABLE: …` |

## Permissões

Exige `context:read`. Sem ela, nenhuma empresa é listada. Selecionar uma empresa
não exige permissão adicional; abrir licenças exige `entitlement:read`.

## Telas relacionadas

- [control-plane-contexto-ativo](control-plane-contexto-ativo.md)
- [control-plane-licencas](control-plane-licencas.md)
- [control-plane-detalhe-licenca](control-plane-detalhe-licenca.md)
