# Client web — navegação por módulos (nova interface, beta)

ID da ajuda: `client-web-navegacao-modulos`

Rota: `https://hml.amparius.com/app/` (beta). A home antiga continua em
`https://hml.amparius.com/`, com o link **Nova interface (beta)**.

Este guia explica a interface por módulos do cliente web: entrar, escolher
módulo, usar as abas, trocar de empresa, sair e ajustar a navegação. Vale para
qualquer empresa; o conteúdo que aparece depende da licença da empresa e do
papel do usuário, decididos no servidor.

## 1. Entrar

A tela de login é a mesma para todas as empresas.

1. Abra `/app/`. O campo de e-mail recebe o foco.
2. Informe e-mail e senha e acione **Entrar**.
3. Se o e-mail estiver vinculado a **mais de uma empresa**, abre a etapa
   **Escolha a empresa**: selecione a empresa e acione **Entrar na empresa**.
   **Voltar** retorna ao formulário sem perder o e-mail.

O emissor de login atual não pede código de verificação (MFA); a tela não
exibe esse campo.

### Lembrar-me

Na versão I18N-01C, em preparação para homologação, marque **Lembrar-me**
para preencher o e-mail na próxima visita pelo mesmo navegador. Após um
login bem-sucedido, a opção guarda somente o e-mail no armazenamento
local do navegador (`localStorage`). A sessão e o token seguem o fluxo
normal de autenticação. Desmarcar a opção ou limpar o campo de e-mail
remove a cópia salva. Em computador compartilhado, deixe a opção desmarcada.

Estados e mensagens:

| Situação | O que a tela faz |
| --- | --- |
| Enviando | Botão com indicador de carregamento; campos desabilitados |
| Credenciais inválidas | Mensagem genérica; a tela não revela se o e-mail existe |
| Sem internet | Faixa "Sem conexão. O login precisa de internet; o atendimento no balcão continua no aplicativo da loja." e botão desabilitado; ao reconectar, a faixa some |
| Empresa não permitida | A etapa de empresa mostra o erro e mantém a seleção anterior |

O login precisa de internet. O atendimento no balcão continua no aplicativo da
loja (cliente offline), que é outra superfície.

## 2. Home com grade de módulos

Depois de entrar, a URL vai para `/app/#/home` e a tela mostra uma grade de
cartões (ícone + nome).

- Aparecem **somente** os módulos que a empresa tem licença ativa **e** que o
  papel do usuário pode ler.
- Módulo sem licença ou sem permissão **não aparece** — não fica cinza, não
  fica desabilitado e não mostra o motivo.
- **Configurações** aparece sempre; não depende de licença.
- Clicar em um cartão abre o módulo e baixa somente o código daquele módulo.

Estados:

| Estado | O que aparece |
| --- | --- |
| Carregando | Seis cartões em esqueleto, no mesmo formato da grade |
| Erro ao consultar | "Não foi possível carregar os módulos." + **Tentar novamente** |
| Nenhum módulo de negócio liberado | A grade mostra apenas **Configurações** |
| Um ou mais módulos | Um cartão por módulo liberado |

"Sem permissão" é diferente de "sem licença": os dois resultam em ausência do
cartão. Para liberar um módulo, o administrador ajusta a licença da empresa ou
o papel do usuário; não existe botão na tela para isso.

## 3. Módulo com abas

Dentro de um módulo, a faixa de abas fica abaixo da barra superior. A URL
registra módulo e aba (por exemplo `/app/#/m/financeiro/caixa`), então
recarregar a página ou compartilhar o endereço abre a mesma aba.

- Abas com contrato pronto carregam o conteúdo.
- Abas sem contrato aparecem como **em breve**, continuam clicáveis e mostram
  "Esta função ainda não está disponível. Avisaremos quando estiver." Elas
  **não fazem nenhuma chamada de rede**.
- Trocar de aba e voltar preserva o que já estava carregado na aba anterior.
- Abrir um módulo mostra primeiro o esqueleto de carregamento; nunca tela em
  branco.
- Link direto para um módulo que o seu acesso não permite mostra "Este módulo
  não está disponível para seu acesso nesta empresa." e não baixa o código do
  módulo.

### Financeiro nesta versão

| Aba | Estado | O que faz |
| --- | --- | --- |
| Caixa/sessões | habilitada | Lista as sessões de caixa |
| Parcelas | habilitada | Lista os títulos do grupo econômico |
| Pagamentos | em breve | Não chama a rede |
| Contas a pagar | em breve | Não chama a rede |
| Contas a receber | em breve | Não chama a rede |

Desde a rodada 2 de 30/11/2026, as abas **Caixa/sessões** e **Parcelas**
consultam a API: `GET /v1/finance/cash-sessions` e `GET /v1/finance/titles`
estão liberados na borda (sem token, respondem 401). **Abrir ou fechar caixa e
registrar pagamento ainda não fazem parte desta versão** — essas rotas
continuam fora do `/app`, então as telas são de consulta. Se a consulta
falhar, a aba mostra "Não foi possível carregar. Tentar novamente?".

Para a regra de operação e a mensagem de recusa da versão do Caixa em
revisão, consulte [Quem pode operar uma sessão](caixa-sessoes-e-conciliacao.md#quem-pode-operar-uma-sessão).

Os demais módulos (Funerário, Cadastros) abrem a mesma moldura e, nesta versão,
mostram **em breve** — a migração das telas deles para a interface nova é
incremental.

## 4. Barra superior: empresa, usuário e sair

Na barra do topo, da esquerda para a direita:

1. **Amparius** — volta para a home (`#/home`).
2. Ícones dos módulos liberados, com o nome abaixo; o módulo aberto fica
   destacado.
3. Seletor de **empresa**.
4. E-mail do usuário.
5. **Sair**.

Trocar de empresa **não encerra a sessão**: o seletor pede a nova empresa ao
servidor, a grade é recarregada e os módulos passam a ser os da nova empresa.
Durante a troca, a barra de módulos fica esmaecida e o seletor bloqueado. Se a
troca falhar (por exemplo, empresa não permitida para o usuário), a empresa
anterior continua ativa e o código do erro aparece ao lado do seletor; nunca
troca "no escuro".

**Sair** encerra a sessão e volta para a tela de login. O botão fica no canto
direito no modo padrão (ícones no topo); no modo sidebar, fica no topo da
coluna.

## 5. Configurações → Navegação

Abra o módulo **Configurações** (engrenagem) ou o endereço
`/app/#/settings/navigation`. Há duas opções:

| Opção | Efeito |
| --- | --- |
| **Ícones no topo (padrão)** | Barra horizontal fixa no topo, com os módulos |
| **Menu lateral** | Coluna fixa à esquerda com os mesmos módulos; empresa e sair vão para o topo da coluna |

- A escolha é aplicada ao clicar e **salva no servidor**, por usuário, dentro
  do grupo econômico (tenant). Recarregar a página, entrar em outro navegador
  ou em outro computador mantém a mesma preferência.
- Trocar de empresa dentro do mesmo grupo econômico mantém a preferência; ela
  é do usuário, não da empresa.
- Se o servidor recusar a gravação, a opção volta para a anterior e aparece
  "Não foi possível salvar." A troca visual nunca acontece antes da confirmação
  do servidor.
- Em uma instalação antiga, sem o endpoint de preferência, a escolha fica
  salva apenas no navegador e a tela avisa: "Preferência salva localmente
  (cache): este servidor ainda não publicou o endpoint de preferência." Esse
  aviso não aparece em hml.

### Configurações → Idioma

Na versão I18N-01C, abra **Configurações** e use o campo **Idioma**.
Escolha português do Brasil (`pt-BR`), português de Portugal (`pt-PT`)
ou espanhol da América Latina (`es-419`). A preferência é salva por
usuário no servidor. Após a confirmação, os textos mudam sem recarregar
a página. Se houver erro ao salvar, o idioma anterior permanece ativo.
Valores monetários e datas continuam no formato brasileiro em todos
os idiomas.

Veja o [registro da fatia I18N-01C](../operations/hml-i18n-01c.md).

## 6. Celular e tela estreita

No modo padrão (ícones no topo), em tela estreita:

- a faixa de módulos rola na horizontal, com encaixe por ícone;
- cada ícone mantém o **nome abaixo**, porque no toque não existe tooltip;
- a grade da home passa a duas colunas;
- o seletor de empresa, o e-mail e **Sair** continuam na mesma barra; só a
  faixa de módulos rola.

O conteúdo da aba rola na vertical, independente da rolagem horizontal da
barra.

## 7. Estado atual (beta)

- `/app` é **beta** e convive com a home antiga na raiz.
- **Estoque** não aparece: o módulo existe na interface, mas o servidor não
  devolve o código `inventory` porque não há permissão de leitura de estoque na
  política de papéis. Quando a política ganhar essa permissão, o cartão passa a
  aparecer sem mudança na tela.
- **Vendas** não aparece: não existe módulo de vendas nem código de licença
  nesta versão.
- **Pagamentos**, **Contas a pagar** e **Contas a receber** estão **em breve**.
- O login, a troca de empresa e a preferência de navegação são reais; as
  listas financeiras (Caixa/sessões e Parcelas) já leem da API. Escrita
  financeira (abrir/fechar caixa, pagar) ainda não está nesta versão (§3).

## 8. Erros e o que fazer

| Mensagem / situação | Significado | Ação |
| --- | --- | --- |
| "Credenciais inválidas." | E-mail ou senha não conferem | Conferir os dados; a mensagem é genérica de propósito |
| "Sem conexão. O login precisa de internet…" | Navegador offline | Reconectar; o botão volta sozinho |
| "Não foi possível carregar os módulos." | Falha ao consultar a lista de módulos | **Tentar novamente**; se persistir, acionar o suporte |
| "Este módulo não está disponível para seu acesso nesta empresa." | Link direto para módulo sem licença/permissão | Voltar à home; pedir ajuste de licença ou papel |
| "Não foi possível abrir este módulo." | Falha ao baixar o código do módulo | Recarregar a página; se persistir, acionar o suporte |
| "Não foi possível carregar. Tentar novamente?" | Falha na lista de uma aba | **Tentar novamente**; se persistir, acionar o suporte |
| Empresa não troca e mostra um código | Troca recusada pelo servidor | A empresa anterior segue ativa; informar o código ao suporte |

## 9. Acessibilidade e privacidade

- Toda a navegação funciona por teclado, com foco visível.
- Os cartões e ícones têm nome acessível; as abas anunciam o nome e o estado
  ("Pagamentos, em breve").
- O estado ativo é indicado por cor **e** por atributo de acessibilidade, não
  só por cor.
- A tela não exibe token, senha ou dado pessoal de terceiros. O e-mail do
  próprio usuário aparece na barra.

## 10. Regras que não mudam (para suporte e assistente de IA)

1. Quem decide o que aparece é o **servidor**: licença ativa da empresa
   interseção com permissão de leitura do papel. A interface não replica
   autorização e não tem lista própria de permissões.
2. Módulo ausente é módulo sem acesso — não existe "modo cinza" nem motivo
   exibido na tela.
3. A empresa e o tenant vêm do token; o cliente não envia `X-Tenant-Id` nem
   escolhe tenant por parâmetro.
4. Aba "em breve" nunca faz chamada de rede.
5. A preferência de navegação é gravada no servidor; o cache local é só
   reserva para instalação antiga.
6. O login é único para todas as empresas; a escolha de empresa acontece
   depois das credenciais, quando há mais de uma.

## Referências

- Contrato dos módulos visíveis:
  [control-plane-visible-modules-v1.md](../contracts/control-plane-visible-modules-v1.md)
- Desenho de UX (CW-01..CW-06):
  [ux-navegacao-modulos-client-web.md](../design/ux-navegacao-modulos-client-web.md)
- Decisão de stack: [ADR 0050](../adr/0050-frontend-client-web-stack.md)
- Publicação e operação de `/app`:
  [hml-app-publicacao.md](../operations/hml-app-publicacao.md)
- Login e primeiro usuário:
  [hml-login-publicacao.md](../operations/hml-login-publicacao.md) e
  [hml-login-seed-primeiro-usuario.md](../operations/hml-login-seed-primeiro-usuario.md)
- Implementação: `web/staging/app/src/` (`modules.js`, `Login.js`,
  `TenantSwitcher.js`, `NavPreferenceToggle.js`, `module*/**`)
