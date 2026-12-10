---
help_id: erp-configuracoes-empresa
title: Configurações > Empresa (matriz e filiais)
locale: pt-BR
version: 1
app: erp-web
module: identity
screen_id: erp.settings.company
kind: screen
status: published
updated_at: 2026-12-10
keywords: [empresa, matriz, filial, cnpj, primeira empresa, cadastro, bloqueio de módulos]
related: [erp-configuracoes, client-web-navegacao-modulos, administracao-acessos-rbac, entitlement-modulo-bloqueado]
---

## Propósito

Cadastra a **empresa matriz** da conta e, depois dela, as **filiais**. Enquanto a
matriz não existe, a conta fica em **sessão restrita**: só esta tela e a saída
da conta estão disponíveis, e os demais módulos (Financeiro, Catálogo, Funerário
e os outros) ficam bloqueados, inclusive pela URL e pela API. Ao concluir o
cadastro, a sessão é atualizada na hora e os módulos são liberados, sem novo
login.

## Quando usar

- No **primeiro acesso** de uma conta nova ou de uma conta antiga que ainda não
  tem empresa: o sistema leva direto a esta tela, com o aviso "Cadastre a empresa
  matriz para liberar os módulos".
- Depois, para **cadastrar filiais** da matriz.

Pré-requisito: usuário com permissão de configuração da empresa. Quem não tem
essa permissão vê apenas uma mensagem pedindo ajuda a um administrador (veja
Permissões).

## Campos

Cadastro da matriz (obrigatórios marcados):

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| CNPJ da empresa | sim | 14 caracteres com dígito verificador válido; a máscara é aplicada ao digitar | 00.000.000/0001-00 |
| Nome da empresa | sim | texto | Funerária Exemplo |
| Tipo | sim | Funerária, Cemitério ou Floricultura | Funerária |
| CNPJ do estabelecimento matriz | não | mesma raiz do CNPJ da empresa; em branco, usa o CNPJ da empresa | — |
| Nome do estabelecimento matriz | não | texto; em branco, usa o nome da empresa | — |
| Endereço: logradouro, número, cidade, UF, CEP | não | CEP com 8 dígitos quando informado | — |

Cadastro de filial (aparece depois que a matriz existe):

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| CNPJ da filial | sim | mesma raiz de CNPJ da matriz, com dígito verificador válido | mesma raiz de 00.000.000/0001-00 |
| Nome da filial | sim | texto | Filial Exemplo |

O CNPJ da matriz exibido no cartão aparece **mascarado** (somente os últimos
dígitos), por privacidade.

## Ações

- **Cadastrar matriz** — valida o CNPJ no próprio formulário (sem enviar nada se
  estiver inválido), envia uma única vez (o duplo clique não duplica) e, quando o
  servidor confirma, atualiza a sessão e libera os módulos.
- **Cadastrar filial** — cria a filial sob a matriz; ao concluir, mostra "Filial
  cadastrada." e limpa o formulário.
- **Tentar novamente** — repete a consulta da situação da empresa.
- **Tentar atualizar a sessão** — repete a atualização da sessão quando a matriz
  foi salva, mas a liberação dos módulos falhou.
- **Ir para o início** — abre o início com os módulos liberados.

## Estados

- `carregando`: "Consultando a situação da empresa…".
- `sem empresa (com permissão)`: aviso "Cadastre a empresa matriz para liberar os
  módulos" e o formulário "Cadastro da matriz".
- `sem empresa (sem permissão)`: "A empresa ainda não foi cadastrada. Peça a um
  administrador com permissão de configuração para concluir o cadastro."
- `enviando`: botão "Cadastrando…" e formulário bloqueado contra novo envio.
- `atualizando sessão`: "Atualizando sua sessão…"; depois, "Sessão atualizada: os
  módulos foram liberados.".
- `empresa cadastrada`: cartão **Matriz** com nome, CNPJ mascarado e **Situação**
  (Ativa, Suspensa ou Indisponível), e o bloco **Filiais**.
- `lista de filiais`: ainda **indisponível** nesta versão. A tela avisa "A
  listagem de filiais ainda não está disponível nesta versão. O cadastro abaixo já
  cria a filial.". Depois de cadastrar, não há onde conferir a filial na tela.
- `troca de empresa`: a resposta atrasada da empresa anterior é descartada.
- Recarregar a página (F5) mantém a sessão e a empresa.

## Erros

| Situação | O que a tela diz |
|---|---|
| CNPJ inválido ou dígito verificador errado | "CNPJ inválido. Confira os 14 caracteres e o dígito verificador." (foco no campo; nada é enviado) |
| CNPJ do estabelecimento inválido | "CNPJ do estabelecimento inválido. Confira os 14 caracteres e o dígito verificador." |
| Raiz do estabelecimento diferente da empresa | "A raiz do CNPJ do estabelecimento deve ser igual à raiz do CNPJ da empresa." |
| Raiz da filial diferente da matriz | "A raiz do CNPJ da filial deve ser igual à raiz da matriz." Após recarregar a página, a tela mostra a mensagem genérica do servidor ("O servidor recusou os dados. Confira o CNPJ (inclusive a raiz do estabelecimento), o nome e o endereço."); a filial não é criada de qualquer forma |
| Nome ou tipo ausente | "Informe o nome da empresa." / "Escolha o tipo da empresa." |
| CEP inválido | "CEP inválido. Informe os 8 dígitos." |
| `PERMISSION_DENIED` | "Seu usuário não tem permissão para cadastrar empresa nesta conta. Peça a um administrador." |
| `TENANT_COMPANY_NOT_REGISTERED` (módulo aberto sem empresa) | "A empresa ainda não foi cadastrada. Cadastre a matriz em Configurações > Empresa antes de usar este módulo." |
| Matriz já cadastrada | "A matriz desta conta já foi cadastrada. Atualize a página para ver o cadastro." |
| Matriz com CNPJ legado não validável | "O CNPJ da matriz é um dado legado que não pôde ser validado. Regularize o cadastro da matriz antes de incluir filiais." |
| Reenvio com dados diferentes | "Esta tentativa já foi enviada com dados diferentes. Revise os dados e envie novamente." |
| Servidor recusou os dados | "O servidor recusou os dados. Confira o CNPJ (inclusive a raiz do estabelecimento), o nome e o endereço." |
| Matriz salva, sessão não atualizada | "A empresa foi cadastrada, mas não foi possível liberar os módulos agora. Recarregue a página; o cadastro já está salvo. Se continuar, saia e entre novamente." |
| Falha na consulta | "Não foi possível consultar a situação da empresa (código)." |
| Falha genérica | "Não foi possível concluir a operação. Tente novamente." |

## Permissões

- A tela exige as permissões de configuração da empresa (`identity.company:read`
  para consultar e `identity.company:write` para cadastrar).
- Sem permissão de leitura: "Você não tem permissão para ver os dados da empresa.
  Peça a um administrador.".
- Sem empresa cadastrada e sem permissão de escrita: a mensagem "A empresa ainda
  não foi cadastrada. Peça a um administrador…" aparece no lugar do formulário.
- Cada conta (tenant) enxerga apenas as próprias empresas; uma conta nunca vê a
  empresa de outra.

## Telas relacionadas

- [erp-configuracoes](erp-configuracoes.md)
- [client-web-navegacao-modulos](client-web-navegacao-modulos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
