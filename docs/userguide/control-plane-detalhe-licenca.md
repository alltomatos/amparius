---
help_id: control-plane-detalhe-licenca
title: Detalhe e operação da licença
locale: pt-BR
version: 1
app: control-plane
module: control-plane
screen_id: cp.entitlement-detail
kind: screen
status: published
updated_at: 2026-12-04
keywords: [licença, conceder, revogar, quota, validade, versão, idempotência]
related: [control-plane-licencas, control-plane-auditoria, entitlement-modulo-bloqueado]
---

## Propósito

Exibe o detalhe de uma licença da empresa selecionada e permite conceder ou
reativar, revogar, ajustar a quota do módulo e ajustar a validade. Toda escrita é
registrada na auditoria do entitlement.

## Quando usar

Quando for preciso liberar um módulo para a empresa, retirar a licença, corrigir
o teto de uso ou ajustar o período de validade. O valor e o estado exibidos
devem ser conferidos antes de qualquer ação; a tela trabalha com a versão lida
do servidor.

Pré-requisitos: empresa e módulo selecionados; `entitlement:read` para consultar
e `entitlement:write` para alterar.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Módulo canônico | não (exibição) | código do módulo | finance |
| Status/licença | não (exibição) | texto | active |
| Tipo | não (exibição) | texto | modulo |
| Válido de | não (exibição) | data | 01/12/2026 |
| Válido até | não (exibição) | data ou "sem validade final" | 31/12/2026 |
| Quota/uso | não (exibição) | uso e teto, ou "sem quota configurada" | 3 / 10 |
| Versão | não (exibição) | inteiro | 4 |
| Atualizado em | não (exibição) | data | 04/12/2026 |

Nas ações, os valores são pedidos em **diálogos nativos do navegador**, não em
modal do produto:

- concessão/reativação: data inicial `AAAA-MM-DD` e data final opcional;
- quota: inteiro não negativo;
- validade: data inicial e data final, esta última pode ser limpa.

## Ações

- **Conceder/reativar (PUT)** — envia `validFrom`, `validTo` e a versão lida,
  com `Idempotency-Key`. Repetir o mesmo envio devolve o resultado já persistido.
- **Revogar (PATCH)** — pede confirmação e envia `status: revoked` com a versão.
  Não apaga dados operacionais.
- **Ajustar quota (PATCH)** — envia a quota e a versão da quota. Recusa valor
  negativo, fracionário ou não numérico antes de chamar a API.
- **Ajustar validade (PATCH)** — envia as datas e a versão; data final vazia
  limpa o fim da validade.

Depois de qualquer escrita bem-sucedida, a tela relê a lista, o detalhe e a
auditoria. Repetir uma requisição com a mesma chave e o mesmo corpo é seguro;
usar a mesma chave com outro corpo é `IDEMPOTENCY_CONFLICT` e exige nova chave.

## Estados

- `loading`: "Carregando detalhe..." / "Concedendo..." / "Revogando..." /
  "Ajustando quota..." / "Ajustando validade...".
- `success`: "Detalhe carregado.", "Concessao concluida.", "Revogacao
  concluida.", "Quota ajustada." ou "Validade ajustada.".
- `empty`: "Selecione uma licença para ver os detalhes.".
- `error`: a mensagem do erro substitui o resultado da ação.
- Módulo `identity` ou `core`: os quatro botões ficam desabilitados e a tela
  explica "Modulo core nao pode ser alterado." se a ação for forçada.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `STALE_VERSION` | outra sessão alterou a licença antes | recarregue o detalhe e repita |
| `IDEMPOTENCY_CONFLICT` | mesma chave com conteúdo diferente | gere uma nova tentativa |
| `LICENSE_POOL_EXHAUSTED` | não há licença disponível no pool | concessão recusada; o módulo continua bloqueado |
| `VALIDATION_ERROR` | data, quota ou módulo inválidos | corrija o valor informado |
| `PERMISSION_DENIED` | sessão sem `entitlement:write` | ação não permitida para o perfil |
| `ENTITLEMENT_UNAVAILABLE` | licença ou auditoria indisponível | tentar novamente; nada foi alterado |

O código e o identificador de rastreio aparecem na tela; nenhum valor é
estimado.

## Permissões

`entitlement:read` para ver; `entitlement:write` para conceder, revogar, ajustar
quota e validade. Nesta versão, `owner` e `admin` têm escrita; `auditor` só lê.
Sem a permissão, a API responde `PERMISSION_DENIED` e nada é gravado.

## Telas relacionadas

- [control-plane-licencas](control-plane-licencas.md)
- [control-plane-auditoria](control-plane-auditoria.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
