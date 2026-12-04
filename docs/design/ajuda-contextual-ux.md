# UX — Ajuda contextual (HELP-01, fatia 3)

Só design, sem código. Baseado no ADR 0057 (aprovado como default do líder,
revisável por Ronaldo), `docs/userguide/README.md` e
`docs/design/MOCKUPS.md`. Mockups: `docs/design/mockups/11-*.svg` a `17-*.svg`,
na galeria em `docs/design/mockups/index.html`.

## 1. Botão de ajuda — tela e modal, nas três apps

| App | Onde fica o botão | Como abre |
|---|---|---|
| ERP web (`web/staging/app`) | Cabeçalho do `AppShell` (tela) e cabeçalho de todo modal (nunca no rodapé/zona de ação) | Painel lateral 400 px em ≥ 960 px; tela cheia em < 960 px; rota profunda `/app/#/help/<help_id>` |
| Painel SaaS (`web/control-plane`) | `?` no cabeçalho de cada seção registrada (sem router, página única) | Painel local sobreposto, sem rota |
| Cliente desktop (Rust/egui) | Ação "Ajuda" no topo de cada janela/tela e em todo diálogo de confirmação | Painel próprio da janela; atalho `F1` abre a ajuda da tela/diálogo atual |

Mockups: `11-ajuda-botao-tela.svg` (tela), `12-ajuda-botao-modal.svg` (modal),
`17-ajuda-desktop-rust.svg` (desktop).

Regras comuns:
- Alvo de toque ≥ 44×44 px.
- `aria-label` vem do catálogo i18n (`help.open_button`), nunca hardcoded;
  texto distinto para tela ("Abrir ajuda desta tela") e modal ("Abrir ajuda
  deste modal").
- Foco preso no painel enquanto aberto; `Esc` fecha e devolve o foco ao
  elemento que abriu; painel não é `aria-hidden` quando aberto.
- Abrir ajuda **nunca** descarta um formulário em edição por baixo (modal) nem
  navega para fora da tela atual.
- Modal tem `help_id` próprio, nunca herda o da tela que o abre.

### Critérios de aceite

- **Dado** o usuário em qualquer tela do ERP web, **quando** ele pressiona o
  botão `?` do cabeçalho ou `F1`, **então** o painel de ajuda abre em até
  300 ms com o conteúdo da tela atual e o foco move para dentro do painel.
- **Dado** um modal aberto com campos preenchidos, **quando** o usuário abre a
  ajuda do modal, **então** o painel abre sobreposto e o conteúdo do modal
  permanece intacto ao fechar o painel.
- **Dado** o painel de ajuda aberto, **quando** o usuário pressiona `Esc`,
  **então** só o painel fecha e o foco retorna ao controle que o abriu.
- **Dado** o cliente desktop com um diálogo de confirmação aberto, **quando**
  o usuário pressiona `F1`, **então** abre a ajuda do diálogo
  (`cliente-revisao-conflito`), não a da janela de fundo.

## 2. Página `/ajuda/:help_id`

Mostra, nesta ordem: título, versão, data de atualização, as 8 seções do ADR
0057 (Propósito, Quando usar, Campos, Ações, Estados, Erros, Permissões, Telas
relacionadas), links `related` por `help_id` e rodapé "Conteúdo de ajuda ·
versão N". Ver `11-ajuda-botao-tela.svg` (painel lateral completo) e
`14-ajuda-tela-cheia-360.svg` (tela cheia a 360 px).

### Critérios de aceite

- **Dado** um `help_id` válido e publicado, **quando** a página abre,
  **então** mostra as 8 seções na ordem fixa, versão e data, mesmo quando uma
  seção diz apenas "Não se aplica.".
- **Dado** a página aberta, **quando** o usuário clica em um item de "Telas
  relacionadas", **então** o painel troca de conteúdo para o `help_id`
  relacionado sem fechar e reabrir o painel.

## 3. Estados

Mockup: `13-ajuda-estados.svg` (quatro painéis lado a lado).

| Estado | Gatilho | Comportamento |
|---|---|---|
| Carregando | requisição em andamento | esqueleto de texto, nunca em branco, em até 150 ms |
| Não encontrado (`HELP_NOT_FOUND`) | `help_id`/`screen_id` sem página | ícone de alerta, texto "Ainda não há página para esta tela", até 1 tela relacionada e link "Falar com o suporte"; nunca afirma que a função não existe |
| Indisponível/offline | sem rede; relay/cliente usa catálogo embutido | aviso "Sem internet · mostrando ajuda do cliente"; conteúdo completo das 8 seções, servido do catálogo local; nunca bloqueia a abertura |
| Stale | `local.indexVersion < server.indexVersion` ou > 7 dias sem verificação | aviso discreto "Conteúdo local de \<data\>"; abre normalmente, nunca bloqueia |
| Locale ausente | tradução solicitada não publicada | aviso "`<locale>` indisponível · mostrando pt-BR"; conteúdo em pt-BR com `localeFallback` |

### Critérios de aceite

- **Dado** uma tela sem página de ajuda, **quando** o botão é aberto,
  **então** mostra o estado `HELP_NOT_FOUND` com ao menos uma ação (tela
  relacionada ou suporte), nunca uma tela em branco.
- **Dado** o cliente/relay sem conectividade, **quando** o usuário abre a
  ajuda, **então** o conteúdo abre do catálogo embutido, com o aviso de
  offline visível e sem exigir login/rede.
- **Dado** o catálogo local desatualizado, **quando** a ajuda abre,
  **então** mostra o aviso de conteúdo desatualizado mas nunca impede a
  leitura (fail-open, ao contrário de fiscal).
- **Dado** um locale sem página publicada, **quando** a ajuda abre,
  **então** mostra o aviso de fallback e o conteúdo em pt-BR, nunca 404.

## 4. Integração com o assistente de IA

Mockup: `15-ajuda-ia-citacao.svg`.

- Toda resposta de ajuda da IA termina com o link "Ver página de ajuda",
  citando `help_id` e versão ("Fonte: `erp-financeiro-caixa-fechar` v2"); o
  link abre o mesmo painel lateral da tela.
- Offline, o rail do assistente mostra o estado desabilitado atual ("IA
  desligada sem internet, sem LLM, sem consumo de cota"); o botão de ajuda da
  tela continua funcionando normalmente, pois não depende do assistente.

### Critérios de aceite

- **Dado** uma resposta da IA baseada em `get_help`, **quando** ela é
  renderizada, **então** mostra o link "Ver página de ajuda" com `help_id` e
  versão citados, e o link abre a página correspondente.
- **Dado** o cliente offline, **quando** o usuário abre o rail do assistente,
  **então** vê o aviso de IA desligada e, ainda assim, consegue abrir a ajuda
  local da tela pelo botão `?`.

## 5. T2 — módulo bloqueado por licença

Mockup: `16-ajuda-t2-modulo-bloqueado.svg`.

- **T1** (item fora do menu): sem tela para abrir; não há botão de ajuda ali.
  A página `entitlement-modulo-bloqueado` continua acessível por link direto.
- **T2** (operação ou deep link sem licença): o painel de estado
  `shell.module.forbidden` e o diálogo/toast "Módulo bloqueado por licença"
  ganham o link "Como obter acesso", que abre `entitlement-modulo-bloqueado`
  **sobre** o conteúdo atual (diálogo, toast ou painel), sem navegar para
  outra tela e sem descartar trabalho em andamento.

### Critérios de aceite

- **Dado** um deep link para um módulo sem licença, **quando** a tela
  carrega, **então** mostra o painel `shell.module.forbidden` com o link
  "Como obter acesso".
- **Dado** uma operação bloqueada por licença durante o uso de outra tela,
  **quando** o toast aparece, **então** o link "Como obter acesso" abre a
  página de ajuda sobreposta, sem navegar e sem perder o estado da tela atual.

## Restrições aplicadas em todos os mockups

- pt-BR; nenhum valor fiscal (alíquota, CST, NCM, CFOP) como afirmação;
  nenhuma PII real — exemplos usam "Funerária Exemplo" e CNPJ
  00.000.000/0001-00.
- Contraste de texto e alvo ≥ 44 px; `aria-label` nos botões de ajuda.
- Largura mínima testada: 360 px (`14-ajuda-tela-cheia-360.svg`).

## O que não foi validado nesta fatia

- `git diff --check` não foi executado nesta resposta (ambiente sem acesso a
  git neste momento); os arquivos novos/alterados são apenas texto UTF-8 sem
  edição de whitespace incomum, mas a verificação formal fica pendente antes
  do commit.
- Validação de XML dos 7 SVGs novos foi feita com `xml.dom.minidom` (parse
  bem-sucedido em todos); não houve verificação visual em navegador real nem
  revisão de contraste com ferramenta automatizada (ex. axe/Lighthouse) — as
  cores reaproveitam os tokens já usados e aprovados nos mockups 03–10.
- Nenhuma decisão nova foi fechada ponto a ponto com Ronaldo: este documento
  segue os defaults do ADR 0057 (líder, 04/12/2026), revisáveis a qualquer
  momento.
- Não há código, backend, frontend ou gerador alterado — fatia é só desenho.
