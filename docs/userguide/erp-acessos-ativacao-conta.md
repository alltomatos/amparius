---
help_id: erp-acessos-ativacao-conta
title: Ativar a conta e definir a senha
locale: pt-BR
version: 3
app: erp-web
module: identity
screen_id: null
kind: flow
status: published
updated_at: 2026-12-07
keywords: [ativação, definir senha, link de ativação, convite, empresa]
related: [erp-acessos-usuario-convidar, erp-acessos-usuarios, administracao-acessos-rbac, erp-login]
---

## Propósito

É a tela pública de ativação (`#/ativar-conta?token=…`): a pessoa convidada
define a senha inicial, conclui a ativação e entra no Amparius já autenticada.
O token vem no próprio link, é removido da barra de endereço assim que a tela
carrega e nunca aparece na tela.

## Quando usar

Quando uma pessoa recebe um link de ativação porque alguém criou o usuário
dela no diretório. O link vale **uma vez** e não exige digitar e-mail nem
token: a identidade vem do link.

Abra o link em uma **aba nova**. Colar o link em uma aba que já está com o
Amparius aberto pode não montar a tela nesta versão; a carga nova funciona.

Se o convite cobre mais de uma empresa, a tela mostra um card por empresa
depois que a senha é enviada, e a pessoa escolhe onde entrar. A escolha não
consome o link.

## Campos

Na tela de ativação:

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Nova senha | sim | senha mascarada, com botão mostrar ou ocultar | — |
| Confirmar senha | sim | deve ser igual à nova senha | — |

Não há campo de e-mail, nome ou empresa digitável: esses dados vêm do link e
da resposta do servidor. A regra de senha **mínimo de 6 caracteres, com
letras e números** (pelo menos uma letra e um número) está definida desde
07/12/2026, mas entra na próxima entrega (editar usuário e redefinir senha).
Nesta versão a tela **ainda não impõe política**: o servidor só recusa senha
vazia e a mensagem de erro vem do servidor.

## Ações

- **Ativar conta** — envia a senha e o token para a API. Com sucesso, a pessoa
  entra automaticamente na empresa ativa, sem uma tela intermediária de
  "conta ativada".
- **Mostrar ou ocultar** — revela ou esconde o conteúdo de cada campo de senha,
  sem tirar o foco do campo.
- **Escolher empresa** — aparece só no convite multiempresa: mostra um card por
  empresa, com nome e CNPJ mascarado. Escolher reenvia a ativação com a empresa
  escolhida; a senha não é pedida de novo e o link continua válido até a
  conclusão.
- **Ir para o login** — aparece quando o link já foi usado; leva à tela de
  entrada para quem já definiu a senha.

## Estados

- `carregando`: a tela lê o token do endereço e o remove da barra.
- `idle`: formulário de nova senha e confirmação.
- `enviando`: campos e botão desabilitados, com aviso de que a ativação está em
  andamento.
- `sucesso`: login automático e redirecionamento para a tela principal.
- `seleção de empresa`: lista de cards com as empresas do convite; o link
  ainda não foi consumido.
- `link incompleto`: a página foi aberta sem token; a tela orienta pedir um
  novo convite e não chama a API.
- `link já usado`: a conta já foi ativada; a tela oferece **Ir para o login**.
- `link expirado`: a tela informa que o link não vale mais e orienta pedir o
  reenvio a quem administra. Estado previsto; não foi exercitado em
  homologação.
- `senha divergente`: a confirmação não bate com a nova senha; o erro aparece
  no campo antes de qualquer chamada à API.
- `erro de validação`: o servidor recusou os dados; a mensagem aparece junto ao
  campo de senha. Hoje, com os campos vazios, a mensagem é a técnica "corpo
  inválido" (correção em D-PWD1).
- `indisponível`: falha temporária do serviço; a pessoa pode tentar de novo em
  alguns minutos. Estado previsto; não exercitado em homologação.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `400 VALIDATION_ERROR` | senha ausente ou dados inválidos | mensagem junto ao campo; hoje "corpo inválido" quando a senha está vazia |
| `403 COMPANY_NOT_ALLOWED` | empresa escolhida não pertence ao usuário ou ao tenant | "Empresa não pertence ao tenant."; o link não é consumido |
| `409 TOKEN_ALREADY_USED` | o link já foi usado | "Esta conta já foi ativada" e **Ir para o login** |
| `410 TOKEN_EXPIRED` | o link passou do prazo | "Este link expirou"; pedir reenvio a quem administra (previsto, não exercitado em homologação) |
| `429` | tentativas acima do limite | "Muitas tentativas"; aguardar antes de tentar de novo (reserva, ainda não implementado) |
| `503` | serviço indisponível | "Não foi possível ativar agora. Tente novamente em alguns minutos." (previsto, não exercitado em homologação) |

Quando a regra de senha entrar, a senha abaixo do mínimo deve ser recusada
com código de erro próprio no contrato e a mensagem "Informe uma senha com
pelo menos 6 caracteres, contendo letras e números", no lugar de "corpo
inválido". Hoje isso ainda não acontece.

## Permissões

A tela é pública e não exige login nem permissão de administração: o token do
link é a autorização, e a conta nasce ou está em `pending_auth`. O link é de
uso único e só ativa a pessoa a quem foi emitido. Administrar usuários, criar o
convite e reenviar o link continuam exigindo as permissões do diretório de
usuários.

## Telas relacionadas

- [erp-acessos-usuario-convidar](erp-acessos-usuario-convidar.md)
- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
- [erp-login](erp-login.md)
