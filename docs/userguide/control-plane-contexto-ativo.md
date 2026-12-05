---
help_id: control-plane-contexto-ativo
title: Contexto ativo do control plane
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.context
kind: screen
status: published
updated_at: 2026-12-04
keywords: [control plane, contexto, tenant, empresa, cnpj]
related: [control-plane-empresas, control-plane-licencas]
---

## Propósito

Mostra o tenant e a empresa que vieram no token autenticado, para que o
operador saiba sobre qual cliente está agindo antes de ver empresas e licenças.
A tela não escolhe tenant nem empresa: as duas informações são fixadas pelo
login.

## Quando usar

Sempre que o control plane for aberto. É o primeiro bloco da página e deve ser
conferido antes de conceder, revogar ou ajustar qualquer licença.

Pré-requisitos: sessão autenticada com a permissão `context:read` e uma empresa
já vinculada ao usuário.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Nome do tenant | não (exibição) | texto | Funerária Exemplo |
| Razão social da empresa | não (exibição) | texto | Funerária Exemplo Ltda. |
| CNPJ | não (exibição) | mascarado na tela | CNPJ 00.000.000/0001-00 |
| Situação da empresa | não (exibição) | etiqueta de status | ativo |
| Indicador de conexão | não (exibição) | texto com estado | SaaS online |

## Ações

Não se aplica. Não há troca de contexto, edição de empresa nem botão de ação
neste bloco. A escolha de empresa acontece na lista de empresas.

## Estados

- `loading`: o bloco mostra "Carregando contexto…".
- `success`: nome do tenant, razão social, CNPJ mascarado e situação aparecem;
  o indicador de conexão muda para "SaaS online" ou, na prévia sintética,
  "Demonstração · dados sintéticos".
- `error`: o indicador mostra "Contexto indisponivel", a lista de empresas exibe
  `CÓDIGO: mensagem` e o rodapé mostra o identificador de rastreio.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | token ausente ou expirado | `AUTHENTICATION_REQUIRED: …` na lista de empresas |
| `PERMISSION_DENIED` | sessão sem `context:read` | `PERMISSION_DENIED: …` |
| `UNAVAILABLE` | API indisponível | `UNAVAILABLE: …` |

O código e a mensagem vêm da API; a tela não estima nem inventa o contexto.

## Permissões

Exige `context:read`. Sem ela, o contexto não é exibido e nenhuma lista é
carregada. `owner` e `admin` operam licenças; `auditor` consulta; `manager` não
tem `entitlement:read` nesta versão.

## Telas relacionadas

- [control-plane-empresas](control-plane-empresas.md)
- [control-plane-licencas](control-plane-licencas.md)
