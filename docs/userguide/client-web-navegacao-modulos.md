# Client web — navegação por módulos

ID da ajuda: `client-web-navegacao-modulos`

Rota: `https://hml.amparius.com/` (homologação). O caminho antigo `/app` e
`/app/*` redireciona para a raiz. A interface é a mesma para todas as empresas;
o conteúdo depende da licença da empresa e da permissão efetiva do usuário,
decididas no servidor.

Este guia explica a interface por módulos do cliente web: entrar, escolher
módulo, usar as abas, trocar de empresa, sair e ajustar a navegação. Vale para
qualquer empresa; o conteúdo que aparece depende da licença da empresa e da
permissão efetiva do usuário — a soma dos grupos de acesso (ADR 0056) —,
decididas no servidor.

## 1. Entrar

A tela tem duas áreas: à esquerda, a marca e a mensagem do produto; à direita,
o cartão de acesso. Em tela estreita, a marca fica acima do cartão.

1. Abra `https://hml.amparius.com/`. O campo de e-mail recebe o foco.
2. Informe e-mail e senha e acione **Entrar**.
3. Se o e-mail estiver vinculado a **mais de uma empresa**, abre a etapa
   **Escolha a empresa**: selecione a empresa e acione **Entrar na empresa**.
   **Voltar** retorna ao formulário sem perder o e-mail.

### Lembrar-me

Em homologação, marque **Lembrar-me**
para preencher o e-mail na próxima visita pelo mesmo navegador. Após um
login bem-sucedido, a opção guarda somente o e-mail no armazenamento
local do navegador (`localStorage`). A sessão e o token seguem o fluxo
normal de autenticação. Desmarcar a opção ou limpar o campo de e-mail
remove a cópia salva. Em computador compartilhado, deixe a opção desmarcada.

Estados e mensagens:

| Situação | O que a tela faz |
| --- | --- |
| Enviando | Botão com indicador e **Entrando…**; campos desabilitados |
| E-mail ou senha inválidos | **E-mail ou senha incorretos.** — a mesma mensagem sempre, sem revelar se o e-mail existe |
| Três tentativas ou mais | Acrescenta a dica "Se a senha não confere, fale com o administrador da sua empresa." |
| Campos vazios | "Informe o e-mail." ou "Informe a senha." |
| Sem internet | Faixa "Sem conexão. O login precisa de internet; o atendimento no balcão continua no aplicativo da loja." e botão desabilitado; ao reconectar, a faixa some |
| Verificação em duas etapas | Se o servidor pedir código, a tela avisa "Verificação em duas etapas ainda não habilitada. Fale com o administrador da sua empresa." O código não é enviado nesta versão |
| Empresa não permitida | A etapa de empresa mostra o erro e mantém a seleção anterior |

O login precisa de internet. O atendimento no balcão continua no aplicativo da
loja (cliente offline), que é outra superfície.

## 2. Home com grade de módulos

Depois de entrar, a URL vai para `#/home` e a tela mostra **Módulos
disponíveis**, com uma frase de contexto (quantos módulos você pode acessar
nesta empresa) e uma grade de cartões (ícone + nome).

- Aparecem **somente** os módulos que a empresa tem licença ativa **e** para os
  quais o usuário tem permissão efetiva de leitura.
- Módulo sem licença ou sem permissão **não aparece** — não fica cinza, não
  fica desabilitado e não mostra o motivo.
- **Configurações** aparece sempre; não depende de licença.
- Clicar em um cartão abre o módulo e baixa somente o código daquele módulo.

Estados:

| Estado | O que aparece |
| --- | --- |
| Carregando | Seis cartões em esqueleto, no mesmo formato da grade |
| Erro ao consultar | "Não foi possível carregar os módulos." + "Verifique a conexão e tente novamente." + **Tentar novamente** |
| Nenhum módulo de negócio liberado | A grade mostra apenas **Configurações** |
| Um ou mais módulos | Um cartão por módulo liberado |

"Sem permissão" é diferente de "sem licença": os dois resultam em ausência do
cartão. Para liberar um módulo, o administrador ajusta a licença da empresa ou
os grupos de acesso do usuário; não existe botão na tela para isso.

## 3. Módulo com abas

Dentro de um módulo, a faixa de abas fica abaixo da barra superior. A URL
registra módulo e aba (por exemplo `#/m/financeiro/parcelas`), então recarregar
a página ou compartilhar o endereço abre a mesma aba.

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
| Caixa/sessões | habilitada | Lista as sessões de caixa e reúne as ações de operação |
| Parcelas | habilitada | Tabela de títulos do grupo econômico, somente leitura |
| Pagamentos | em breve | Não chama a rede |
| Contas a pagar | em breve | Não chama a rede |
| Contas a receber | em breve | Não chama a rede |

Em **Financeiro → Caixa/sessões**, use **Abrir caixa** e informe o valor de
abertura. Em uma sessão aberta, **Registrar movimento** solicita tipo, valor e
motivo. Em **Fechar caixa**, informe o valor contado e, se necessário, uma
observação. Se houver diferença, confira e confirme o fechamento. As ações de
escrita exigem permissão financeira.

Para a regra de operação e a mensagem de recusa do Caixa, consulte [Quem pode operar uma sessão](caixa-sessoes-e-conciliacao.md#quem-pode-operar-uma-sessão).

**Parcelas** mostra as colunas **Vencimento**, **Descrição**, **Contraparte**,
**Situação** e **Valor**:

- a situação aparece como **Em aberto**, **Parcial**, **Baixado** ou
  **Cancelado**;
- o valor é formatado em real (BRL) e o vencimento em data brasileira;
- **Contraparte** mostra o nome da parte ligada ao título; quando a API não
  consegue resolver o nome, aparece **"Contraparte não resolvida"**;
- a tabela pagina de 10 em 10, com **Anterior** e **Próxima**; a próxima só
  habilita quando o servidor indica que há outra página;
- não há ação por linha: abrir, editar ou baixar título não faz parte desta
  versão.

Estados da tabela: esqueleto durante a carga; "Não foi possível carregar os
títulos." com **Tentar novamente** em caso de falha; "Nenhum título para os
filtros escolhidos." quando a página vem vazia.

## 4. Barra superior: módulos, empresa, usuário e sair

Na barra do topo:

1. **Amparius** (logo) — volta para a home.
2. Ícones dos módulos liberados. O módulo aberto fica destacado.
3. Seletor de **empresa**.
4. E-mail do usuário (aparece em telas maiores).
5. **Sair** (ícone; o texto aparece em telas maiores).

Trocar de empresa **não encerra a sessão**: o seletor pede a nova empresa ao
servidor, cancela e limpa o cache da empresa anterior, recarrega a grade e a
preferência. Durante a troca, a barra de módulos fica esmaecida e o seletor
bloqueado. Se a troca falhar (por exemplo, empresa não permitida), a empresa
anterior continua ativa e o código do erro aparece ao lado do seletor; nunca
troca "no escuro".

**Sair** encerra a sessão, limpa o cache do grupo econômico e volta para o
login. No modo **Menu lateral**, empresa e **Sair** ficam na coluna; em tela
estreita, a coluna vira um cabeçalho compacto.

## 5. Configurações → Navegação

Abra o módulo **Configurações** (engrenagem) ou `#/settings/navigation`. Há duas
opções:

| Opção | Efeito |
| --- | --- |
| **Ícones no topo** (padrão) | Barra horizontal fixa no topo, com os módulos |
| **Menu lateral** | Coluna fixa à esquerda em telas largas; abaixo disso, cabeçalho compacto + faixa rolável |

- A escolha é aplicada ao clicar e **gravada no servidor**, por usuário, no
  grupo econômico (tenant). Recarregar a página, entrar em outro navegador ou
  em outro computador mantém a preferência.
- A tela diz "nesta empresa", mas a preferência é do usuário no grupo
  econômico: trocar de empresa dentro do mesmo grupo mantém a escolha.
- Enquanto lê a preferência, aparece "Carregando sua preferência…". Ao salvar,
  aparece "Salvando…".
- Se a leitura falhar: "Não foi possível ler sua preferência (CÓDIGO)." com
  **Tentar novamente**.
- Se a gravação falhar: "Não foi possível salvar a preferência (CÓDIGO)."; a
  opção anterior continua marcada e nada é aplicado antes da confirmação do
  servidor.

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

- **Ícones no topo:** abaixo de 600 px a faixa de módulos cai para uma linha
  própria, rola na horizontal e mantém o **nome abaixo do ícone**.
- Entre 600 e 959 px, o nome do módulo fica só como dica visual e nome
  acessível; o ícone continua com `aria-label`.
- **Menu lateral:** abaixo de 1024 px a coluna desaparece e vira um cabeçalho
  compacto com a faixa de ícones, para não comer a tela.
- A grade da home usa 2 colunas no celular, 3 em tablet e 4 em telas largas.
- O conteúdo da aba rola na vertical, independente da rolagem horizontal da
  barra.

## 7. Estado atual em homologação

- O client web está na **raiz** de `hml.amparius.com`; `/app` redireciona para
  lá. Produção (`app.amparius.com`) só entra quando Ronaldo promover.
- **Estoque** aparece quando a empresa tem licença ativa e o usuário tem
  permissão efetiva de leitura de estoque.
- **Vendas** não aparece: não existe módulo de vendas nem código de licença.
- **Pagamentos**, **Contas a pagar** e **Contas a receber** estão **em breve**.
- **Parcelas** é somente leitura. A interface de **Caixa/sessões** inclui
  abertura, movimentos e fechamento. Veja o
  [guia de caixa](caixa-sessoes-e-conciliacao.md).

## 8. Erros e o que fazer

| Mensagem / situação | Significado | Ação |
| --- | --- | --- |
| "E-mail ou senha incorretos." | Credenciais não conferem | Conferir os dados; a mensagem é genérica de propósito |
| "Sem conexão. O login precisa de internet…" | Navegador offline | Reconectar; o botão volta sozinho |
| "Verificação em duas etapas ainda não habilitada…" | O servidor pediu código, mas o contrato atual não envia OTP | Falar com o administrador da empresa |
| "Não foi possível carregar os módulos." | Falha ao consultar a lista de módulos | **Tentar novamente**; se persistir, acionar o suporte |
| "Este módulo não está disponível para seu acesso nesta empresa." | Link direto para módulo sem licença/permissão | Voltar à home; pedir ajuste de licença ou de grupo de acesso |
| "Não foi possível abrir este módulo." | Falha ao baixar o código do módulo | Recarregar a página; se persistir, acionar o suporte |
| "Não foi possível carregar os títulos." | Falha na consulta da tabela | **Tentar novamente** |
| "Nenhum título para os filtros escolhidos." | Página vazia, não é erro | Ajustar filtros ou conferir a empresa ativa |
| "Não foi possível carregar. Tentar novamente?" | Falha na lista de Caixa/sessões | **Tentar novamente** |
| "Não foi possível ler/salvar a preferência (CÓDIGO)." | Falha ao ler ou gravar a navegação | **Tentar novamente**; informar o código ao suporte |
| Empresa não troca e mostra um código | Troca recusada pelo servidor | A empresa anterior segue ativa; informar o código ao suporte |

## 9. Acessibilidade e privacidade

- Toda a navegação funciona por teclado, com foco visível.
- Cartões e ícones têm nome acessível (`aria-label`); a tabela de títulos tem
  rótulo "Títulos do Financeiro"; as abas anunciam o nome e o estado
  ("Pagamentos, em breve").
- O estado ativo é indicado por cor **e** por atributo de acessibilidade
  (`aria-current`/`aria-selected`), não só por cor.
- A tela não exibe token, senha ou dado pessoal de terceiros. O e-mail do
  próprio usuário aparece na barra em telas maiores.

## 10. Regras que não mudam (para suporte e assistente de IA)

1. Quem decide o que aparece é o **servidor**: licença ativa da empresa em
   interseção com a permissão efetiva de leitura (soma dos grupos). A interface
   não replica autorização e não tem lista própria de permissões.
2. Módulo ausente é módulo sem acesso — não existe "modo cinza" nem motivo
   exibido na tela.
3. A empresa e o tenant vêm do token; o cliente não escolhe tenant por
   parâmetro.
4. Aba "em breve" nunca faz chamada de rede.
5. A preferência de navegação é gravada no servidor; o cache local não é fonte
   de verdade.
6. O login é único para todas as empresas; a escolha de empresa acontece
   depois das credenciais, quando há mais de uma.
7. A troca de empresa limpa o cache da empresa anterior antes de mostrar a
   nova; nenhum dado financeiro atravessa a troca.

## Referências

- Contrato dos módulos visíveis:
  [control-plane-visible-modules-v1.md](../contracts/control-plane-visible-modules-v1.md)
- Contrato de títulos e `party_name`:
  [finance-titles-payments-v1.md](../contracts/finance-titles-payments-v1.md)
- Desenho de UX (CW-01..CW-06):
  [ux-navegacao-modulos-client-web.md](../design/ux-navegacao-modulos-client-web.md)
- Decisão de stack: [ADR 0050](../adr/0050-frontend-client-web-stack.md) e
  ADR 0052 (shadcn/Tailwind/preact-compat, no commit de deploy `01ce119`)
- Publicação do rebuild:
  [hml-shadcn-publicacao.md](../operations/hml-shadcn-publicacao.md)
- Publicação anterior e migração 44→45:
  [hml-app-publicacao.md](../operations/hml-app-publicacao.md)
- Login e primeiro usuário:
  [hml-login-publicacao.md](../operations/hml-login-publicacao.md) e
  [hml-login-seed-primeiro-usuario.md](../operations/hml-login-seed-primeiro-usuario.md)
