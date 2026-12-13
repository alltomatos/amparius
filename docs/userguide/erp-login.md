---
help_id: erp-login
title: Entrar no ERP web
locale: pt-BR
version: 3
app: erp-web
module: platform
screen_id: erp.login
kind: screen
status: published
updated_at: 2026-12-13
keywords: [login, entrar, senha, empresa, lembrar-me, mfa, offline]
related: [client-web-navegacao-modulos, entitlement-modulo-bloqueado]
---

## Propósito

Autentica o usuário no client web do ERP. Depois do login, o sistema resolve a
empresa ativa, carrega os módulos liberados para o usuário e abre a home. A tela
aparece antes de qualquer dado do tenant.

## Quando usar

Ao abrir o ERP sem sessão válida, ao trocar de usuário ou quando a sessão
expira. Não existe login pelo control plane: ele recebe a sessão pronta.

Pré-requisitos: usuário cadastrado, com senha ativa e ao menos um grupo com
permissão na empresa que será resolvida. O endereço da API precisa estar
configurado no pacote da aplicação.

O navegador tem uma sessão só: entrar, trocar de empresa ou sair em uma aba vale
para todas as abas do mesmo navegador. Para trabalhar com duas contas ao mesmo
tempo, use um perfil do navegador (ou outro navegador), não duas abas.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| E-mail | sim | e-mail; foco inicial | e-mail do usuário |
| Senha | sim | texto oculto | — |
| Lembrar-me | não | caixa de seleção; guarda apenas o e-mail | marcado |
| Empresa | só quando o login pede seleção | lista das empresas do usuário | Funerária Exemplo |
| Código de verificação | não | seis dígitos; campo desabilitado nesta versão | 000000 |

O campo de código aparece quando a API responde `MFA_REQUIRED`, mas o contrato
de login v1 atual não envia o código: a tela avisa que o recurso ainda não está
habilitado em vez de inventar o envio.

## Ações

- **Entrar** — valida e-mail e senha e chama o login. Enquanto envia, o botão
  mostra o indicador de carregamento e fica desabilitado.
- **Selecionar empresa e continuar** — aparece só quando o mesmo usuário tem
  mais de uma empresa elegível; a senha já foi validada e é reaproveitada no
  reenvio com a empresa escolhida.
- **Voltar** — retorna ao formulário de credenciais sem perder o e-mail.
- **Lembrar-me** — guarda o e-mail no navegador; desmarcar apaga o valor.
- **Ajuda** — o "?" no cabeçalho do cartão, ao lado do título, abre o guia desta
  tela. O guia aparece sobre o login; fechá-lo devolve ao formulário com o que
  já estava digitado.

Repetir o clique durante o envio não dispara uma segunda autenticação.

## Estados

- `idle`: formulário pronto, foco no e-mail.
- `loading`: botão desabilitado com indicador; campos de credencial travados.
- `mfa`: campo de código visível e desabilitado, com aviso de indisponibilidade;
  e-mail e senha permanecem preenchidos.
- `seleção de empresa`: lista de empresas; o botão só habilita com uma empresa
  escolhida.
- `offline`: faixa âmbar "sem conexão" e botão desabilitado; ao reconectar, a
  faixa some e o botão volta sem recarregar a página.
- `erro`: mensagem de credencial inválida (sempre a mesma) ou a mensagem do
  código devolvido pela API.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `INVALID_CREDENTIALS` / `USER_NOT_FOUND` / `INVALID_PASSWORD` / `AMBIGUOUS_TENANT_RESOLUTION` | credencial, usuário ou tenant não resolvidos | uma única mensagem genérica de credencial inválida, sem revelar qual caso |
| `MFA_REQUIRED` | a conta exige segundo fator | campo de código com aviso de recurso indisponível |
| `MFA_INVALID` / `TOTP_INVALID` | código recusado | mensagem do catálogo de erros |
| `NO_PERMISSION` | usuário sem acesso efetivo na empresa | recusa de acesso, sem token emitido |
| falha de rede | API inacessível | mensagem de erro; tentar novamente |

Depois de três tentativas com erro, a tela mostra uma dica adicional. A
mensagem nunca enumera usuários nem revela se o e-mail existe.

## Permissões

Não se aplica: o login acontece antes de qualquer permissão. A autorização é
avaliada na resolução da empresa (`NO_PERMISSION`) e, depois, em cada módulo.

## Telas relacionadas

- [client-web-navegacao-modulos](client-web-navegacao-modulos.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
