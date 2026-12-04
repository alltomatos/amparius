# Administração de acessos: grupos, permissões e vínculos

ID da ajuda: `administracao-acessos-rbac`

No cliente web, abra **Cadastros** (`/app/#/cadastros`) no menu principal ou pelo
atalho em **Configurações**. Escolha **Grupos** ou **Usuários**. Cadastros exige
`identity.group:read` na empresa ativa. Sem essa concessão, o link direto informa
que o módulo está indisponível.

Em **Grupos**, selecione **Criar grupo**, preencha código e nome e clique em
**Salvar grupo**. Com permissão de escrita, selecione **Editar grupo** para
renomear um grupo personalizado. A edição da matriz exige leitura e escrita de
permissões. Revise todas as linhas antes de salvar, pois a gravação substitui a
matriz inteira. A API atual não oferece exclusão de grupos.

Os endereços antigos `/app/#/settings/access` e `/app/#/cadastros/menus` abrem
**Grupos** (`/app/#/cadastros/grupos`).
**Catálogo** é o módulo comercial, cuja visibilidade depende de licença e acesso próprios.

Em **Cadastros → Usuários**, use **Novo usuário** para convidar alguém para
a empresa ativa. Informe nome, e-mail e código do papel. Copie o código de
ativação antes de fechar e entregue-o ao convidado por um canal seguro. A API atual permite gerenciar vínculos,
mas não oferece edição cadastral nem exclusão do usuário.

Em **Cadastros → Usuários**, abra **Gerenciar vínculos** no usuário desejado.
O filtro por departamento se aplica apenas à página atual, de até 12 usuários.
Salvar ou remover um vínculo exige
leitura e escrita de vínculos. Confira o alcance antes de salvar. **Empresa
ativa** restringe o vínculo à empresa em uso. **Todo o tenant** abrange todas
as empresas do tenant, sujeito às permissões do grupo.

Se a sessão estiver inválida ou expirada (401), entre novamente. Em caso de
acesso negado (403), confira a empresa ativa e suas permissões. Se houver um
conflito ao salvar (409), clique em **Atualizar dados** e revise o estado atual
antes de reenviar. Se o código de grupo já estiver em uso, escolha outro.

Contrato:
[identity-rbac-admin-v1](../contracts/identity-rbac-admin-v1.md).

## O modelo em uma frase

O acesso de um usuário é a **soma dos grupos** a que ele está vinculado, e cada
permissão vale para um **módulo + ação**, opcionalmente limitada a **uma
empresa**. Não existe negação explícita: tirar acesso é remover o vínculo ou a
permissão, nunca criar uma regra de "não pode".

Termos usados nas telas:

- **Grupo de acesso:** conjunto nomeado de permissões (por exemplo, "Recepção").
- **Grupo-semente:** grupo criado pela instalação (`owner`, `admin`, `manager`,
  `operator`, `auditor`, `access_manager`). Não pode ser editado nem renomeado
  pela API, e seu código é reservado.
- **Permissão:** par `módulo:ação` (por exemplo, `party:read`), com empresa
  opcional. Sem empresa, vale para todas as empresas do tenant.
- **Vínculo:** ligação entre um usuário e um grupo, opcionalmente restrita a
  uma empresa.
- **Versão de permissão (`pver`):** número que muda quando o acesso do usuário
  muda; é o que derruba a sessão antiga.

### Como o vínculo e a permissão se combinam

O acesso efetivo é a **interseção** entre o alcance do vínculo e o alcance da
permissão:

| Vínculo | Permissão | Vale em |
| --- | --- | --- |
| Todas as empresas | Todas as empresas | Todas as empresas do tenant |
| Empresa A | Todas as empresas | Somente A |
| Todas as empresas | Empresa A | Somente A |
| Empresa A | Empresa B (A ≠ B) | Nada — a permissão fica inócua |

Um vínculo global não transforma uma permissão de empresa em acesso global, e
vice-versa. Dois grupos nunca se restringem: se um concede `all` e outro `own`
para o mesmo módulo/ação/empresa, vence `all`.

O tenant vem sempre do login; nenhuma tela o envia. Criar convite ou derivar
vínculos a partir de papéis só opera no tenant da sessão — um tenant diferente
falha sem gravar nada (guarda das funções privilegiadas, migration 0053).

## Permissões de quem administra

| Ação | Permissão exigida |
| --- | --- |
| Ver grupos e a matriz de um grupo | `identity.group:read`, `identity.group_permission:read` |
| Criar e renomear grupo | `identity.group:write` |
| Substituir a matriz do grupo | `identity.group_permission:write` |
| Listar usuários e ver vínculos | `identity.user:read`, `identity.user_group:read` |
| Adicionar e remover vínculo | `identity.user_group:write` |

Quem recebe essas permissões: `owner` e `admin` (todas), `access_manager` (as
de administração de acesso, **sem nenhuma permissão de `finance.*`**) e
`auditor` (somente leitura). O gestor de acessos não é atalho para o
financeiro.

### Regra de subconjunto (anti-escalada)

Ninguém concede, edita, atribui ou remove acima do que já possui:

- conceder uma permissão exige que o administrador a tenha na mesma empresa;
- conceder para todas as empresas exige que o administrador tenha a concessão
  global correspondente;
- atribuir um vínculo exige cobrir todas as permissões do grupo na empresa do
  vínculo; remover exige cobrir as permissões do grupo como se ele valesse para
  todas as empresas — por isso um `access_manager` não vincula ninguém ao grupo
  `owner`;
- tentativa de excesso responde `403 PERMISSION_ESCALATION` e nada é gravado.

Um `owner` pode vincular outro `owner` porque não se excede. Só concessões de
alcance `all` contam para administrar; `own` não é concedível nesta versão.

## `admin-acessos-lista-grupos` — Departamentos de acesso

**Propósito:** listar os grupos do tenant e servir de ponto de entrada para a
matriz de permissões.

**Campos exibidos:** nome, código, indicador de grupo-semente, versão e data da
última alteração.

**Ações:** criar grupo, abrir a matriz, renomear grupo personalizado.

**Estados:** carregando; vazio (sem grupos além dos grupos-semente, com ação de
criar); erro de leitura (tentar de novo); sem permissão de leitura (não exibir
a lista).

**Regras:** grupos-semente aparecem marcados e sem ação de renomear; a lista é
sempre do tenant do token, nunca de um tenant informado na tela.

## `admin-acessos-modal-novo-grupo` — Criar grupo

**Propósito:** criar um grupo personalizado vazio; as permissões são definidas
depois, na matriz.

**Campos:**

- **Código:** obrigatório, minúsculas, começa com letra, aceita letras, números
  e `_`, até 64 caracteres (por exemplo, `recepcao`). Não pode repetir um código
  existente nem um código de grupo-semente.
- **Nome:** obrigatório, até 120 caracteres (por exemplo, "Recepção").

**Ações:** criar (com chave de idempotência) e cancelar.

**Estados:** salvando; criado (abrir a matriz ou voltar à lista); erro de
validação com o campo destacado; código reservado (`403 RESERVED_GROUP`);
repetição do mesmo envio (mesma chave e mesmo conteúdo): devolve o grupo já
criado, sem duplicar; chave reutilizada com conteúdo diferente
(`409 IDEMPOTENCY_CONFLICT`: reabra o modal para gerar um novo envio); código
já ocupado por outro grupo (`409 GROUP_CODE_TAKEN`: "código de grupo já está em
uso" — escolha outro código).

## `admin-acessos-modal-renomear-grupo` — Renomear grupo

**Propósito:** mudar apenas o nome exibido de um grupo personalizado.

**Campos:** nome (obrigatório, até 120 caracteres) e versão do grupo que a tela
carregou.

**Ações:** salvar (com chave de idempotência) e cancelar.

**Estados:** salvo; `409 VERSION_CONFLICT` quando outra sessão alterou o grupo
antes (recarregar e revisar); `403 GROUP_PROTECTED` para grupo-semente.

**Regras:** código não muda por esta ação; renomear não altera permissões nem
derruba sessões.

## `admin-acessos-matriz-permissoes` — Matriz de permissões do grupo

ID da ajuda: `admin-acessos-matriz-permissoes`

**Propósito:** ver e substituir o conjunto de permissões de um grupo.

**Campos por linha:** módulo, ação, empresa (todas ou uma empresa do tenant) e
alcance de registro. O editor exibe **Todos os registros** e salva apenas
`all`. O filtro por dono (`own`) está indisponível. A API rejeita tentativas
de concedê-lo com `400 VALIDATION_ERROR`.

**Ações:** adicionar linha, remover linha, salvar a matriz inteira, recarregar.

**Estados:** carregando; vazio (grupo sem permissões — o grupo não concede nada);
salvo (mostra a nova versão do grupo); `409 VERSION_CONFLICT` (outra sessão salvou
antes); `403 PERMISSION_ESCALATION` (há linha acima do acesso do administrador,
nada é gravado); `400 VALIDATION_ERROR` para módulo/ação fora do padrão,
`own` ou empresa malformada.

**Regras:**

- salvar **substitui** a matriz inteira; não é edição incremental;
- o limite é 200 linhas por grupo;
- o administrador só concede o que possui, na mesma empresa;
- a gravação incrementa a versão do grupo e a versão de permissão de todos os
  usuários do grupo na mesma transação.

## `admin-acessos-lista-usuarios` — Usuários e vínculos

**Propósito:** localizar um usuário e ver a quais grupos ele pertence.

**Campos exibidos:** nome, e-mail, situação da conta, versão de permissão e
vínculos (grupo + empresa, quando houver). Nunca exibir hash de senha, token ou
credencial.

**Filtros:** a tela pode filtrar por nome/e-mail; a API aceita `limit` de 1 a
500 (acima disso, limita a 500).

**Ações:** abrir vínculos do usuário.

**Estados:** carregando; vazio; erro; sem permissão de leitura.

**LGPD:** em lista compartilhada, mascarar o e-mail; o acesso integral depende
da permissão de administração de acesso. Não registrar e-mail em log de
depuração.

## `admin-acessos-modal-vincular-grupo` — Adicionar vínculo

ID da ajuda: `admin-acessos-modal-vincular-grupo`

**Propósito:** dar a um usuário o acesso de um grupo, opcionalmente só em uma
empresa.

**Campos:** usuário (já selecionado), grupo e empresa (vazio = todas as
empresas do tenant).

**Ações:** vincular (com chave de idempotência) e cancelar.

**Estados:** vinculado; vínculo já existente (idempotente, mesmo estado);
`403 PERMISSION_ESCALATION` quando o grupo tem permissão acima do acesso do
administrador na empresa escolhida; `404 USER_NOT_FOUND` ou `404 GROUP_NOT_FOUND`
para recurso de outro tenant ou inexistente.

**Regras:** empresa de outro tenant é recusada pela validação; o vínculo é único
por usuário + grupo + tenant (a empresa é um atributo do vínculo, não um segundo
vínculo).

## `admin-acessos-modal-remover-vinculo` — Remover vínculo

**Propósito:** retirar de um usuário o acesso concedido por um grupo.

**Campos:** usuário e grupo. A empresa do vínculo é exibida para dar contexto,
mas **não é enviada**: o vínculo é único por usuário + grupo, e a remoção o
atinge por inteiro.

**Ações:** remover (com chave de idempotência) e cancelar.

**Estados:** removido; vínculo já inexistente (idempotente); `403
PERMISSION_ESCALATION` quando o administrador não cobre as permissões do grupo
(a checagem é conservadora: o grupo é avaliado como se o vínculo valesse para
todas as empresas); `404 USER_NOT_FOUND` ou `404 GROUP_NOT_FOUND` para usuário
ou grupo inexistente ou de outro tenant; `400 VALIDATION_ERROR` para
identificador malformado ou `Idempotency-Key` ausente; erro de leitura.

**Efeito:** a remoção incrementa a versão de permissão do usuário. A sessão
aberta deixa de valer no próximo clique (ver `admin-acessos-sessao-revogada`).
Avisar na confirmação que o usuário precisará entrar de novo.

## `admin-acessos-login-sem-permissao` — Entrar sem permissão

ID da ajuda: `admin-acessos-login-sem-permissao`

**Propósito:** explicar a recusa de login quando o usuário não tem acesso
efetivo na empresa escolhida.

**Mensagem na tela:** "Usuário sem permissão de acesso." — a mesma para usuário
sem grupo, grupo sem permissão e permissão só em outra empresa. A tela não
revela qual caso ocorreu e não oferece "tentar de novo" como se fosse senha
errada.

**Ações:** voltar; falar com o administrador de acessos.

**Regras:** a recusa acontece no login, no refresh e na conclusão do cadastro,
sempre avaliando a empresa que iria para o token. Nenhum token ou refresh é
emitido. O evento fica em `identity.login_audit` com resultado
`no_permission`, sem e-mail, IP, senha ou token.

## `admin-acessos-sessao-revogada` — Sessão encerrada por mudança de acesso

ID da ajuda: `admin-acessos-sessao-revogada`

**Propósito:** explicar por que a sessão caiu no meio do uso.

**Mensagem na tela:** "Sessão encerrada: suas permissões foram alteradas.
Entre novamente."

**Quando aparece:** a requisição responde `403 PERMISSION_VERSION_MISMATCH`
porque a versão de permissão do usuário mudou depois que o token foi emitido.

**Ações:** entrar novamente. Antes de redirecionar, avisar sobre trabalho não
salvo; não repetir automaticamente a requisição que falhou.

**Regras:** a família de refresh token é revogada com motivo
`permission_version_mismatch`; não existe "esperar o cache expirar" — a mudança
vale no próximo clique.

## `admin-acessos-erros` — Erros comuns

ID da ajuda: `admin-acessos-erros`

| Situação | Resposta | O que a tela deve dizer |
| --- | --- | --- |
| Corpo com campo desconhecido, inclusive `tenantId` | `400 VALIDATION_ERROR` | O tenant vem do login; não envie tenant na tela. |
| `Idempotency-Key` ausente em mutação | `400 VALIDATION_ERROR` | Repita a ação; o cliente deve gerar a chave. |
| `own` na matriz | `400 VALIDATION_ERROR` | Filtro por dono ainda não disponível. |
| Permissão ausente | `403 PERMISSION_DENIED` | Você não tem permissão para administrar acessos. |
| Acima do próprio acesso | `403 PERMISSION_ESCALATION` | Peça a um administrador com o mesmo acesso ou maior. |
| Grupo-semente | `403 GROUP_PROTECTED` | Este grupo é definido pela instalação e não pode ser alterado. |
| Código de grupo-semente | `403 RESERVED_GROUP` | Escolha outro código. |
| Vínculo ou permissão herdada com `own` | `403 RECORD_SCOPE_UNSUPPORTED` | Peça revisão da matriz; sessão bloqueada por segurança. |
| Versão do grupo vencida | `409 VERSION_CONFLICT` | Recarregue e refaça a alteração. |
| Recurso de outro tenant/inexistente | `404 GROUP_NOT_FOUND` ou `404 USER_NOT_FOUND` | Confirme o item na lista atual. |
| Falha ao ler permissões | `503 PERMISSION_RESOLUTION_FAILED` | Indisponibilidade, não falta de permissão; tentar de novo. |
| Falha ao conferir a versão | `503 PERMISSION_VERSION_CHECK_FAILED` | Indisponibilidade; tentar de novo. |
| Identidade indisponível | `503 IDENTITY_UNAVAILABLE` | Tentar de novo mais tarde. |

## Ciclo de vida de usuário e arquivamento de grupo (RBAC-01C, #148)

Disponível apenas pela API; exige `identity.user:write` (usuário) ou
`identity.group:write` (grupo) e o cabeçalho `Idempotency-Key`. Detalhes e
códigos de erro em [identity-rbac-admin-v1](../contracts/identity-rbac-admin-v1.md).

| Ação | Rota | O que acontece |
| --- | --- | --- |
| Criar usuário | `POST /v1/identity/users` | Cria usuário pendente e devolve o token de convite uma única vez (e no replay idempotente). Aceita grupos já na criação, sob a regra de subconjunto. E-mail repetido → `409 EMAIL_TAKEN`. |
| Editar nome/situação | `PATCH /v1/identity/users/{userId}` | Exige a `version` atual do usuário; divergência → `409 VERSION_CONFLICT`. |
| Desativar / reativar | `POST .../deactivate` e `.../reactivate` | Desativar encerra todas as sessões do usuário na hora; usuário desativado não entra, mesmo com a senha certa (`403 ACCOUNT_DISABLED`). |
| Reenviar convite | `POST .../resend-invite` | Só para usuário ainda pendente; o link anterior deixa de valer. |
| Encerrar sessões | `POST .../revoke-sessions` | Revoga os refresh tokens sem desativar o usuário; o access token em uso vale até expirar. |
| Arquivar grupo | `POST /v1/identity/groups/{groupId}/archive` | Grupo customizado deixa de aceitar nova matriz e novo vínculo (`409 GROUP_ARCHIVED`); o histórico permanece. Grupo-semente → `403 GROUP_PROTECTED`. |
| Excluir grupo | `DELETE /v1/identity/groups/{groupId}` | Só grupo customizado sem permissão nem vínculo; em uso → `409 GROUP_IN_USE` (arquive em vez de excluir). |

Para o assistente: confirme usuário e grupo exatos antes de desativar ou
arquivar; recarregue o usuário/grupo para obter a `version` antes de cada
alteração.

## O que esta fatia não faz

- **A tela ainda não expõe edição cadastral, desativação, reativação,
  reenvio de convite, encerramento de sessões, arquivamento ou exclusão.**
  Essas operações estão disponíveis somente pela API nesta fatia.
- **Não desarquiva grupo.** O arquivamento (`POST .../archive`) existe; a volta
  de um grupo arquivado não tem critério de aceite fechado e fica fora desta
  fatia.
- **O convite legado não ganhou a regra anti-escalada.** O
  `POST /v1/auth/invite` continua existindo sem a regra de subconjunto; o fluxo
  administrativo novo (`POST /v1/identity/users`) a aplica. Uniformizar os dois
  é decisão pendente, não tomada.
- **Não concede `record_scope = "own"`.** Não há, nesta versão, consulta de
  negócio que filtre por dono do registro; conceder `own` sem filtro daria a
  impressão de restrição sem efeito.
- **Não funciona no relay.** A permissão efetiva é resolvida no SaaS; o cache
  offline por permissão e a revogação no relay ficam para a fatia de clientes e
  sincronização.
- **Não altera OIDC/MFA externo nem emite NFS-e.** As duas frentes continuam
  adiadas por decisão registrada no ADR 0056; o MFA de `platform_admin`
  (ADR 0040) não muda.
- **Não apaga `identity.role`/`identity.user_role`.** Elas continuam como
  semente e legado; a autorização lê os grupos.

## Para o assistente de IA

- Só execute uma ação de escrita depois de confirmar com o usuário o grupo, o
  usuário e a empresa exatos.
- Nunca proponha conceder `own` nem "dar acesso total" sem que o usuário tenha
  dito isso explicitamente.
- Ao receber `PERMISSION_ESCALATION`, não tente outra combinação para burlar:
  informe qual permissão falta e pare.
- Não leia nem reproduza e-mail, nome de familiar ou dado de falecido em
  respostas; use "Usuário Exemplo" e "Funerária Exemplo" em exemplos.
- Em caso de `VERSION_CONFLICT`, recarregue o estado antes de repetir.

Decisão: [ADR 0056](../adr/0056-rbac-grupos-permissoes-efetivas.md).
Contrato: [identity-rbac-admin-v1](../contracts/identity-rbac-admin-v1.md).
