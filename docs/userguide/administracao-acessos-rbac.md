---
help_id: administracao-acessos-rbac
title: Administração de acessos: grupos
locale: pt-BR
version: 10
app: erp-web
module: identity
screen_id: erp.access.groups
kind: screen
status: published
updated_at: 2026-12-14
keywords: [grupos, permissões, departamentos, acesso, rbac, vínculo]
related: [erp-acessos-grupo-criar, erp-acessos-grupo-editar, erp-acessos-usuarios, erp-acessos-usuario-vinculos, erp-acessos-ativacao-conta]
---

## Propósito

Lista os grupos de acesso (departamentos) do tenant e serve de entrada para a
matriz de permissões. O acesso de um usuário é a **soma dos grupos** a que ele
está vinculado, e cada permissão vale para um **módulo + ação**, opcionalmente
limitada a uma empresa. Não existe negação explícita.

## Quando usar

Para criar um departamento, revisar as permissões de um grupo existente ou
localizar onde um acesso é concedido antes de mexer em usuários. Abra
**Cadastros** (`#/cadastros`) no menu ou pelo atalho em Configurações.

Pré-requisitos: `identity.group:read` na empresa ativa. Sem essa concessão, o
link direto informa que o módulo está indisponível.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Buscar grupos | não | texto; filtra nome e código na lista carregada | Recepção |
| Nome do grupo | não (exibição) | texto | Recepção |
| Código | não (exibição) | minúsculas, letras/números/`_` | recepcao |
| Indicador de sistema | não (exibição) | "Grupo de sistema" quando aplicável | — |
| Usuários vinculados | não (exibição) | hoje "total indisponível" | — |

Termos usados nas telas:

- **Grupo-semente:** grupo criado pela instalação (`owner`, `admin`, `manager`,
  `operator`, `auditor`, `access_manager`). Não pode ser editado nem renomeado
  pela API; o código é reservado.
- **Permissão:** par `módulo:ação` (por exemplo, `party:read`), com empresa
  opcional. Sem empresa, vale para todas as empresas do tenant.
- **Permissão financeira dedicada:** `finance:reverse_payment` autoriza o
  estorno auditado de uma baixa no detalhe de Pagamentos. Ela não é implicada
  por `finance:write` e não é concedida a `access_manager`; os grupos-semente
  `owner` e `admin` já a recebem.
- **Vínculo:** ligação entre usuário e grupo, opcionalmente restrita a uma
  empresa.

## Ações

- **Criar usuário:** informe nome e e-mail. Selecione **ao menos um grupo inicial** com a empresa do vínculo; sem grupo o envio é bloqueado com "Sem grupo, o usuário não conseguirá ativar o acesso. Selecione ao menos um grupo.". Copie o código de ativação antes de fechar e entregue-o por um canal seguro. Ter grupo não garante a ativação: o grupo precisa de empresa e permissão efetiva (grupo só com "Todo o tenant" dá `403 COMPANY_NOT_ALLOWED`; grupo sem permissão dá `403 NO_PERMISSION` e consome o token). A pessoa ativa a conta na tela `#/ativar-conta`, define a senha e entra (ver [erp-acessos-ativacao-conta](erp-acessos-ativacao-conta.md)); o usuário permanece no catálogo como aguardando ativação até concluir.
- **Editar usuário e redefinir senha:** edite o nome com a versão lida na lista ou defina uma nova senha. A redefinição encerra as sessões do usuário e exige senha com no mínimo 6 caracteres, contendo letras e números; usuário aguardando ativação não aceita redefinição.
- **Desativar ou reativar usuário:** confirme a mudança. Desativar bloqueia novos acessos e revoga as sessões. Se a versão mudou, atualize os dados e confirme novamente.
- **Reenviar convite:** disponível enquanto o usuário aguarda ativação **e tem ao menos um grupo atribuído**. Sem grupo, o botão fica bloqueado e mostra o motivo: "Usuário sem grupo. Atribua um grupo antes de reenviar o convite." (em es-419: "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación."). Com vínculos apenas em "Todo o tenant", também fica bloqueado: "Vincule um grupo do usuário a uma empresa antes de reenviar o convite." (em es-419: "Vincule un grupo del usuario a una empresa antes de reenviar la invitación."). Ao atribuir um grupo (ou vincular a uma empresa) em **Gerenciar vínculos** e fechar, o botão volta a funcionar. Se a consulta dos vínculos falhar, o botão fica disponível. Copie o novo código antes de fechar. O convite anterior é invalidado.
- **Limite do bloqueio de reenvio:** o bloqueio cobre usuário sem nenhum grupo e usuário só com vínculos em "Todo o tenant". Grupo arquivado e grupo sem permissão efetiva ainda deixam o botão ativo, e o convite pode não ativar a conta (cartões de débito abertos). A situação de empresa vinculada direto ao usuário, combinada com vínculos só globais, não foi provada em homologação; vale a regra atual de bloqueio.
- **Revogar sessões:** confirme a ação. A renovação das sessões é bloqueada e os acessos de curta duração expiram normalmente.
- **Gerenciar vínculos:** consulte os grupos atuais, escolha o grupo e o escopo para adicionar um vínculo ou confirme a remoção de um vínculo listado. Você só pode administrar grupos dentro do próprio acesso. A tela oferece "Empresa ativa" ou "Todo o tenant"; a API aceita qualquer empresa do tenant, mas ainda não há seletor explícito.
- **Arquivar ou excluir grupo:** confirme a ação. Grupos arquivados mantêm o histórico e deixam de aceitar novos vínculos ou permissões. A exclusão exige um grupo sem vínculos nem permissões. Grupos de sistema são protegidos.
- **Pela API:** a edição administrativa do nome de um usuário continua disponível pelo contrato HTTP.

## Estados

- `loading`: "Carregando…".
- `success`: lista de grupos com nome, código e indicador de sistema.
- `empty`: "Nenhum grupo cadastrado." ou "Nenhum grupo corresponde à busca.".
- `erro`: mensagem do erro com botão **Atualizar**.
- `sem permissão`: "403 — Acesso negado." quando o escopo de acesso não é
  resolvido.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `401` | sessão inválida ou expirada | "401 — Sessão inválida ou expirada. Entre novamente." |
| `403` | falta permissão ou acesso acima do próprio | "403 — Acesso negado." |
| `409` | conflito ao salvar | "409 — Conflito. Consulte os dados atuais antes de tentar novamente." |
| outro | falha não mapeada | "Não foi possível concluir a operação." |

## Permissões

| Ação | Permissão exigida |
|---|---|
| Ver grupos | `identity.group:read` |
| Criar e renomear grupo | `identity.group:write` |
| Ver a matriz | `identity.group_permission:read` |
| Substituir a matriz | `identity.group_permission:write` |
| Estornar baixa em Pagamentos | `finance:reverse_payment` (dedicada; não vem de `finance:write`) |

`owner` e `admin` têm todas; `access_manager` tem as de administração de acesso,
sem nenhuma permissão de `finance.*`; `auditor` só lê. A permissão
`finance:reverse_payment` é semeada em `owner`/`admin` e pode ser concedida a
outros grupos pela matriz, respeitando o subconjunto de quem concede. Ninguém
concede acima do que possui (`403 PERMISSION_ESCALATION`).

## Telas relacionadas

- [erp-acessos-grupo-criar](erp-acessos-grupo-criar.md)
- [erp-acessos-grupo-editar](erp-acessos-grupo-editar.md)
- [erp-acessos-usuarios](erp-acessos-usuarios.md)
- [erp-acessos-usuario-vinculos](erp-acessos-usuario-vinculos.md)
