---
help_id: erp-financeiro-pontos-caixa
title: Pontos de caixa
locale: pt-BR
version: 1
app: erp-web
module: finance
screen_id: erp.finance.cash.points
kind: screen
status: published
updated_at: 2026-12-17
keywords: [ponto de caixa, CNPJ, código do ponto, inativar ponto, ativar ponto, abertura de sessão, empresa ativa]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-caixa-abrir, erp-financeiro, erp-financeiro-contas-bancarias]
---

## Propósito

A seção **Pontos de caixa**, dentro de **Financeiro → Caixa/sessões**, permite consultar, cadastrar, ativar e inativar os pontos de caixa de uma empresa (CNPJ). Cada sessão de caixa é aberta em um ponto; o ponto pertence a uma empresa e o seu código é imutável depois do cadastro.

O botão **Pontos de caixa** na aba Caixa/sessões abre e fecha a seção. A lista mostra apenas os pontos da **empresa ativa** e, quando o seu escopo financeiro é global, o ponto **Legado sem CNPJ**, que só pode ser consultado.

## Quando usar

- Antes de abrir uma sessão de caixa, para cadastrar o ponto de caixa correspondente ao caixa físico da empresa ativa.
- Para conferir o código, o nome e o status dos pontos antes de abrir o caixa.
- Para **inativar** um ponto que não deve receber novas sessões ou **reativar** um ponto já cadastrado.
- Quando a abertura de caixa informar que o ponto está inativo ou pertence a outra empresa.

Pré-requisitos: licença do módulo `finance`, permissão `finance:read` e empresa ativa resolvida. Criar ponto ou alterar status exige `finance:write`.

## Campos

Lista de pontos:

| Coluna | Significado |
| --- | --- |
| Código | Identificador curto do ponto (ex.: `loja-01`). Não muda depois do cadastro. |
| Nome | Nome exibido do ponto (ex.: `Loja 01`). Não muda depois do cadastro. |
| Status | **Ativo** ou **Inativo**. |
| Versão | Número da versão do registro; aumenta a cada mudança real de status. |
| Ações | **Ativar** ou **Inativar**; aparece só com `finance:write` e só para pontos da empresa ativa. |

Formulário **Novo ponto de caixa**, aberto na própria seção:

| Campo | Obrigatório | Regra |
| --- | --- | --- |
| Código | Sim | Até 64 caracteres. Comece com letra minúscula ou número e use apenas letras minúsculas, números e hífens (`^[a-z0-9][a-z0-9-]{0,63}$`). Único na empresa ativa. |
| Nome | Sim | Texto não vazio; espaços nas pontas são removidos. Use um nome curto e reconhecível. |

O ponto novo é criado com status **Ativo** na empresa da sessão ativa. Código e nome não são editáveis depois do cadastro; as únicas alterações posteriores são **Ativar** e **Inativar**, pelo status.

O formulário de status (**Ativar** ou **Inativar**) não tem campos: mostra o nome do ponto e explica o efeito. A confirmação envia a versão exibida na lista (`expected_version`).

## Ações

- **Pontos de caixa** — abre ou fecha a seção na aba Caixa/sessões.
- **Novo ponto de caixa** — abre o formulário de cadastro na empresa ativa. Disponível só com `finance:write`.
- **Salvar** — cria o ponto ativo e recarrega a lista; mostra "Ponto de caixa criado.". Envia `code` e `name`; o servidor define o status ativo e a empresa ativa do contexto.
- **Cancelar** ou **Esc** — fecha o formulário sem salvar (Esc não fecha durante o envio).
- **Ativar** — aparece para ponto inativo da empresa ativa. Reabilita novas aberturas de sessão nesse ponto.
- **Inativar** — aparece para ponto ativo da empresa ativa. Bloqueia **novas** aberturas de sessão; sessões já abertas continuam aceitando movimento, fechamento e consulta.
- **Tentar novamente** — repete a consulta após erro de carregamento.

Abertura de sessão de caixa:

- O seletor do modal **Abrir caixa** lista somente pontos **ativos** da **empresa ativa**; pontos de outra empresa, inativos ou sem CNPJ (legado) não aparecem. Pontos em que você já tem sessão aberta aparecem desabilitados com o sufixo "— caixa já aberto".
- Se não houver ponto ativo na empresa, o modal mostra "Nenhum ponto de caixa ativo nesta empresa. Ative ou cadastre um ponto para abrir a sessão." e o seletor fica desabilitado.
- Ao receber `409 CASH_POINT_INACTIVE` em uma **abertura nova**, o modal exibe o motivo, recarrega a lista de pontos e sessões, limpa a seleção do ponto e mantém o valor de abertura digitado. O botão **Abrir sessão** só é reabilitado depois que um ponto ativo é escolhido; se não houver nenhum, o seletor fica desabilitado. A chave de idempotência é renovada.
- O mesmo recarregamento e limpeza de seleção acontece em `409 CASH_POINT_COMPANY_REQUIRED`, `409 FINANCE_COMPANY_MISMATCH` e `404 FINANCE_REFERENCE_NOT_FOUND`, sempre preservando o saldo digitado.
- Inativar um ponto não interrompe sessões existentes: elas continuam aceitando movimento, fechamento e consulta até o fechamento normal. Reativar o ponto libera novas aberturas. `409 CASH_POINT_INACTIVE` vale só para abertura nova.
- Reenvio idempotente (replay) de uma abertura já autorizada com a mesma chave: o servidor revalida a visibilidade do ponto no escopo financeiro atual. Se o ponto continua visível, devolve a sessão original mesmo depois de o ponto ser inativado ou de a empresa ativa mudar; se o ponto saiu do escopo, responde `404 FINANCE_REFERENCE_NOT_FOUND`, sem revelar a sessão. Nesse replay o servidor não reaplica as guardas de empresa ativa, status ou teto de uma abertura nova.

## Estados

- Carregando: "Carregando pontos de caixa.".
- Lista vazia: "Nenhum ponto de caixa cadastrado para esta empresa.".
- Somente leitura (só `finance:read`): a lista aparece sem os botões **Novo ponto de caixa** e **Ativar/Inativar**, e sem a coluna **Ações**.
- Ponto legado visível (escopo financeiro global): aparece com a etiqueta **Legado sem CNPJ**; não mostra ação de ativar ou inativar e não aceita escrita.
- Enviando: campos e botões do formulário ficam desabilitados; o botão mostra "Salvando.".
- Sucesso: o formulário fecha, a lista é recarregada e a seção mostra "Ponto de caixa criado." ou "Status do ponto de caixa atualizado.".
- Resultado incerto (sem resposta, erro de rede, timeout ou erro do servidor): o formulário fecha, a lista é recarregada e a tela orienta conferir a lista antes de repetir; o cadastro não tem chave de idempotência própria.
- Conflito de versão: o formulário fecha, a lista é recarregada e é preciso confirmar a alteração novamente com o status e a versão atuais.
- Troca de empresa ativa: a seção é remontada e a lista recarrega com os pontos da nova empresa; resposta atrasada da empresa anterior é descartada.

## Erros

| Código ou situação | Mensagem exibida | O que fazer |
| --- | --- | --- |
| Lista — 400 | "Confira o código, o nome e os dados do ponto de caixa." | Corrija a consulta ou os dados. |
| Lista — 401 | "Sua sessão expirou." | Entre novamente. |
| Lista — 403 | "Você não tem permissão para esta operação no caixa." | Peça `finance:read` na empresa ativa. |
| Lista — 404 | "Ponto de caixa indisponível ou fora do seu escopo." | Confira a empresa ativa e o escopo. |
| Falha de carregamento | "Não foi possível carregar os pontos de caixa." | Use **Tentar novamente**. |
| `CASH_POINT_CODE_CONFLICT` | "Esse código já está em uso. Confira a lista da empresa ativa antes de tentar novamente." | Use outro código. A lista é recarregada e o formulário fecha. |
| `CASH_POINT_COMPANY_REQUIRED` | "O ponto legado sem CNPJ não pode ser alterado." | O ponto legado é apenas consulta; escolha um ponto da empresa ativa. |
| `FINANCE_COMPANY_MISMATCH` | "Troque para a empresa do ponto antes de alterar o status." | Troque a empresa ativa ou opere um ponto da empresa atual. |
| `VERSION_CONFLICT` | "O ponto mudou desde a consulta. Confira o status atual na lista e confirme a alteração novamente." | Confira a lista e confirme de novo com a versão atual. |
| `CASH_POINT_INACTIVE` | "O ponto está inativo. Confira o status atual na lista." | Recarregue e confira o status; ative o ponto se precisar abrir sessão. |
| `FINANCE_REFERENCE_NOT_FOUND` | "Ponto de caixa indisponível ou fora do seu escopo." | A lista recarrega; confira a empresa ativa e o escopo. |
| `VALIDATION_ERROR` ou 400 | "Confira o código, o nome e os dados do ponto de caixa." | Corrija o código ou o nome. |
| `PERMISSION_DENIED` ou 403 | "Você não tem permissão para esta operação no caixa." | Peça `finance:write` na empresa ativa. |
| `AUTHENTICATION_REQUIRED` ou 401 | "Sua sessão expirou." | Entre novamente. |
| Sem conexão | "Conecte-se à internet para salvar o ponto de caixa." | Reconecte e tente de novo; nada é gravado offline. |
| Falha sem confirmação no cadastro | "Não foi possível confirmar o cadastro. Confira se o ponto já existe na lista da empresa ativa antes de tentar novamente." | Confira a lista antes de repetir; não há chave de idempotência no cadastro de ponto. |
| Falha sem confirmação na alteração | "Não foi possível confirmar a alteração. Confira o status atual na lista antes de tentar novamente." | Confira a lista e repita se necessário. |
| Outro erro ao salvar | "Não foi possível salvar o ponto de caixa." | Corrija os dados e tente novamente. |
| Abertura — `CASH_POINT_INACTIVE` | "O ponto selecionado está inativo. Se houver outro ponto ativo, selecione-o para abrir a sessão." | Escolha um ponto ativo; o valor de abertura é mantido. |
| Abertura — `FINANCE_COMPANY_MISMATCH` | "O ponto pertence a outra empresa. Selecione um ponto da empresa ativa ou troque de empresa." | Selecione um ponto da empresa ativa; o valor é mantido. |

Na abertura, `409 CASH_POINT_INACTIVE` bloqueia somente a sessão nova. Sessões já abertas continuam aceitando movimento, fechamento e consulta.

## Permissões

| Situação | O que acontece |
| --- | --- |
| Sem `finance:read` na empresa | A seção Pontos de caixa não é exibida na aba Caixa/sessões. |
| Só `finance:read` | Consulta a lista e o legado visível; não vê **Novo ponto de caixa** nem **Ativar/Inativar**. |
| Com `finance:write` | Pode cadastrar ponto ativo na empresa ativa e ativar ou inativar pontos da própria empresa ativa. |
| Ponto de outra empresa ou legado sem CNPJ | Leitura apenas; a escrita é recusada pelo servidor (`FINANCE_COMPANY_MISMATCH` ou `CASH_POINT_COMPANY_REQUIRED`). |

O servidor é a autoridade: a tela esconde controles sem `finance:write`, mas toda escrita é validada de novo no servidor, incluindo visibilidade no escopo financeiro, empresa ativa, versão e unicidade do código.

## Telas relacionadas

- [Caixa, sessões e conferência](caixa-sessoes-e-conciliacao.md)
- [Abrir sessão de caixa](erp-financeiro-caixa-abrir.md)
- [Financeiro](erp-financeiro.md)
- [Contas bancárias](erp-financeiro-contas-bancarias.md)
