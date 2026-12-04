---
help_id: control-plane-visao-geral
title: Visão geral da plataforma
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.dashboard
kind: screen
status: draft
updated_at: 2026-12-04
keywords: [visão geral, tenants, licenças, plataforma, dashboard]
related: [control-plane-licencas, control-plane-empresas]
---

## Propósito

Rascunho da visão agregada da plataforma: totais de tenants, licenças ativas,
assentos de usuário e data do último evento, além do histórico consolidado.
**Esta tela ainda não existe no control plane implementado**; a página antecipa
o conteúdo para quando CP-03 for construída.

## Quando usar

Não se aplica nesta versão. Enquanto CP-03 não existir, use a lista de empresas
e as licenças da empresa selecionada.

Pré-requisitos previstos: papel de administração da plataforma (`platform_admin`)
com MFA, conforme o ADR 0040. O control plane aberto hoje recebe a sessão por
`AMPARIUS_CONFIG` e opera apenas o tenant do token.

## Campos

Previstos, conforme o desenho antigo: total de módulos com cota, soma de cotas,
licenças ativas, assentos de usuário e data do último evento; licenças por
empresa; histórico de quem concedeu, revogou ou alterou.

Nenhum valor real é exibido por esta página, e nenhum é estimado.

## Ações

Não se aplica. As ações de conceder, revogar e ajustar quota pertencem ao
detalhe da licença, que já existe.

## Estados

Não se aplica enquanto a tela não existir. Quando existir, o relatório de
plataforma indisponível deve mostrar `PLATFORM_REPORT_UNAVAILABLE` em vez de
qualquer número estimado.

## Erros

| Código | Quando aparece | O que a tela deve dizer |
|---|---|---|
| `PLATFORM_REPORT_UNAVAILABLE` | agregado de plataforma indisponível | indisponível; nenhum número aproximado |
| `PERMISSION_DENIED` | sessão sem papel de plataforma | acesso negado |

## Permissões

Previsto: papel `platform_admin` com MFA. Usuários de tenant, mesmo `owner`,
devem receber `403`. Nada disso está ligado no control plane atual.

## Telas relacionadas

- [control-plane-licencas](control-plane-licencas.md)
- [control-plane-empresas](control-plane-empresas.md)
