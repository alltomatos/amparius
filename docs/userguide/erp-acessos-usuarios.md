---
help_id: erp-acessos-usuarios
title: Usuários e departamentos
locale: pt-BR
version: 8
app: erp-web
module: identity
screen_id: erp.access.users
kind: screen
status: published
updated_at: 2026-12-10
keywords: [usuários, departamentos, status, criar usuário, editar, redefinir senha, vínculos, busca]
related: [erp-acessos-usuario-convidar, erp-acessos-usuario-vinculos, erp-acessos-ativacao-conta, administracao-acessos-rbac]
---

## Propósito

Diretório de usuários da empresa ativa: nome, e-mail, situação da conta,
departamentos visíveis e acesso aos vínculos de cada pessoa. É o ponto de
entrada para criar um usuário, ver os detalhes, editar o nome, redefinir a
senha e ver a que grupos ele pertence.

## Quando usar

Para localizar um usuário, conferir a situação da conta, corrigir o nome,
redefinir a senha de quem esqueceu ou revisar os departamentos antes de
conceder ou retirar acesso. Abra **Cadastros → Usuários**
(`#/cadastros/usuarios`).

Pré-requisitos: `identity.user:read` para listar; `identity.user_group:read`
para ver vínculos e filtrar por departamento; `identity.user:write` para criar,
editar, redefinir senha e demais ações administrativas.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar usuários | não | texto; filtra nome e e-mail | Usuário Exemplo |
| Status | não | Todos, Ativo, Inativo, Suspenso, Aguardando ativação | Ativo |
| Departamento nesta página | não | lista de grupos; vale só para a página atual | Recepção |
| Usuário | não (exibição) | iniciais, nome, e-mail, etiquetas de grupo e status | UE |

O filtro por departamento consulta os vínculos dos até 12 usuários da página
atual, não do diretório inteiro. A tela avisa isso ao lado do filtro.

## Ações

- **Buscar** — filtra no navegador e volta à primeira página.
- **Filtrar por status** — usa os status presentes na lista carregada.
- **Filtrar por departamento** — mostra só quem tem aquele vínculo **nesta
  página**; se algum vínculo não puder ser verificado, a tela avisa e mostra
  apenas os confirmados.
- **Criar usuário** — abre o modal de criação (só com `identity.user:write`):
  nome, e-mail, **grupos iniciais obrigatórios (ao menos um)** e a empresa do
  vínculo de cada grupo (**Empresa ativa** ou **Todo o tenant**). Sem grupo, o
  envio é bloqueado com "Sem grupo, o usuário não conseguirá ativar o acesso.
  Selecione ao menos um grupo." e o foco vai para o primeiro grupo. Ao salvar,
  a tela mostra o **Código de ativação** uma única vez; copie e entregue por um
  canal seguro. O usuário fica como **Aguardando ativação** até concluir em
  `#/ativar-conta`. Ter ao menos um grupo **não garante** a ativação: o grupo
  precisa de empresa e de permissão efetiva; "Todo o tenant" sem empresa gera
  `403 COMPANY_NOT_ALLOWED` e grupo sem permissão gera `403 NO_PERMISSION`.
- **Editar usuário** — altera o **nome** e salva com a versão lida na lista.
  O status não muda por esta ação; para bloquear ou liberar acesso use
  **Desativar** ou **Reativar**. Se outra sessão já alterou o usuário, a tela
  responde "Os dados mudaram…" e oferece **Atualizar dados**.
- **Ver detalhes** — abre um modal somente leitura com **Nome**, **E-mail**,
  **Status**, **Versão** e **Grupos**, mostrando a empresa de cada vínculo:
  vínculo sem empresa aparece como **Todas as empresas**; usuário sem grupos
  mostra "Sem grupos vinculados." e, se estiver **Aguardando ativação**, também
  "Usuário aguardando ativação sem grupo. A ativação falhará até vincular ao
  menos um grupo.". O foco entra no modal e `Esc` fecha
  devolvendo o foco ao botão **Ver detalhes de …**. Cada abertura consulta o
  detalhe de novo e mostra o dado atual, mesmo que outra sessão tenha alterado
  o usuário. Em `404`, a tela
  mostra "Usuário não encontrado. A lista pode estar desatualizada;
  recarregue-a." com **Recarregar a lista**, **Tentar novamente** e **Fechar**.
- **Redefinir senha** — disponível para usuário ativo ou inativo, nunca para
  quem está **Aguardando ativação**. A tela avisa que as sessões do usuário
  serão encerradas. Preencha **Nova senha** e **Confirmar nova senha** com a
  mesma senha; a regra é ter no mínimo 6 caracteres, com letras e números.
  Se as duas não coincidirem, a tela bloqueia o envio e mostra "As senhas não
  conferem. Digite a mesma senha nos dois campos."; se a senha não atender à
  regra, mostra "Informe uma senha com pelo menos 6 caracteres, contendo letras
  e números". Depois de salvar, aparece "Alteração salva." e o modal continua
  aberto para você fechar por **Fechar** ou `Esc`.
- **Gerenciar vínculos** — abre o modal do usuário (só com
  `identity.user_group:read`).
- **Anterior / Próxima** — paginação local de 12 em 12.

## Estados

- `loading`: "Carregando…".
- `success`: lista com nome, e-mail, grupos e status.
- `empty`: "Nenhum usuário cadastrado." ou "Nenhum usuário corresponde aos
  filtros.".
- `sem leitura de usuários`: "A listagem de usuários exige permissão de leitura
  de usuários."
- `sem vínculos`: "Sem departamentos" no cartão do usuário.
- `verificando vínculos`: "Verificando vínculos nesta página…".
- `vínculos parciais`: aviso de que alguns vínculos não puderam ser verificados.
- `carregando detalhes`: "Carregando detalhes…" ao abrir o modal.
- `detalhe sem grupos`: "Sem grupos vinculados.".
- `detalhe de pendente sem grupo`: além do vazio, "Usuário aguardando ativação
  sem grupo. A ativação falhará até vincular ao menos um grupo."; ativo sem
  grupo mostra só o vazio, e pendente com grupo não mostra o aviso.
- `detalhe com vínculo global`: a empresa do grupo aparece como "Todas as empresas".
- `detalhe não encontrado`: "Usuário não encontrado. A lista pode estar
  desatualizada; recarregue-a." com **Recarregar a lista**, **Tentar novamente**
  e **Fechar**.
- `aguardando ativação`: o cartão não oferece **Redefinir senha**; use
  **Reenviar convite** para emitir um novo código. Se o usuário não tem grupo ou só tem vínculos em "Todo o tenant", o
  botão fica bloqueado (focável, sem abrir diálogo) e mostra o motivo: "Usuário sem grupo. Atribua um grupo antes de reenviar o convite." ou "Vincule um grupo do usuário a uma empresa antes de reenviar o convite." (em es-419: "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación." ou "Vincule un grupo del usuario a una empresa antes de reenviar la invitación.").
- `salvando`: "Salvando…"; depois "Alteração salva.".
- `conflito`: "Os dados mudaram. Confira a versão atual e confirme novamente."
  com **Atualizar dados**.

Quando a lista atinge 200 usuários (limite da consulta), a tela avisa que a
busca abrange esses 200, não o diretório inteiro.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `401` | sessão expirada | "401 — Sessão inválida ou expirada. Entre novamente." |
| `403` | falta permissão | "403 — Acesso negado." |
| `400 PASSWORD_POLICY` | nova senha com menos de 6 caracteres ou sem letra/número | "Informe uma senha com pelo menos 6 caracteres, contendo letras e números" |
| `404 USER_NOT_FOUND` | usuário do detalhe não existe ou é de outro tenant | "Usuário não encontrado. A lista pode estar desatualizada; recarregue-a." com **Recarregar a lista** |
| `409 USER_PENDING_ACTIVATION` | tentativa de redefinir senha de usuário aguardando ativação | "O usuário ainda aguarda ativação. Reenvie o código de ativação." |
| `409 EMAIL_TAKEN` | e-mail já cadastrado ao criar usuário | "Já existe um usuário com esse e-mail." |
| `409 VERSION_CONFLICT` | usuário alterado por outra sessão | "Os dados mudaram…" com **Atualizar dados** |
| `409` | outro conflito em escrita | "409 — Conflito…" |
| outro | falha não mapeada | "Não foi possível concluir a operação." |

## Permissões

`identity.user:read` para listar; `identity.user_group:read` para vínculos;
`identity.user:write` para criar, editar nome, redefinir senha, desativar,
reativar, reenviar convite e revogar sessões. `auditor` lê; `owner`, `admin` e
`access_manager` administram conforme o subconjunto de permissões.

## Telas relacionadas

- [erp-acessos-usuario-convidar](erp-acessos-usuario-convidar.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
