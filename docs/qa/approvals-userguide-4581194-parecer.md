# Parecer final — documentação de Aprovações (`243a5a8` + `4581194`)

Data: 11/12/2026 · Analista de Sistemas
Topo revisado: `4581194` (branch `feat/approvals-userguide`, pai `243a5a8`,
base `fd8ebb6`; sem push)
Delta: `docs/userguide/erp-financeiro-aprovacoes.md` v2 e
`docs/userguide/index-version.txt` 26→27. Nada de código, migração ou Caddy.

## Veredito

**MERGE LIBERADO para `243a5a8` + `4581194`.**
**PUBLICAÇÃO LIBERADA**, na ordem API (catálogo 27) → web do mesmo topo, com o
roteiro de smoke e o rollback abaixo.

O bloqueio P2 do parecer anterior está fechado: o guia não promete mais "?"/F1
na aba Aprovações e descreve o acesso que existe. Os dois P3 de código e de
frase foram corrigidos. Restam apenas três ajustes de redação não bloqueantes.

## (a) Texto de ajuda — fechado

Novo texto da seção Ações:

> esta página está no catálogo de ajuda e abre por link profundo
> (`#/ajuda/erp-financeiro-aprovacoes`) e pelos links da página do Financeiro.
> A aba Aprovações ainda não tem botão de ajuda nem F1; nas abas do Financeiro,
> só Contas a pagar tem acionador hoje.

Provado em jsdom contra o código atual:

- **link profundo com sessão aberta:** `#/ajuda/erp-financeiro-aprovacoes` abre
  o diálogo e busca `/v1/help/erp-financeiro-aprovacoes?locale=pt-BR` (200 no
  mock), com o título da página;
- **links da página do Financeiro:** abrir `#/ajuda/erp-financeiro` e clicar no
  link "erp-financeiro-aprovacoes" da seção Telas relacionadas abre a página de
  Aprovações na mesma janela; chamadas observadas:
  `[.../erp-financeiro-aprovacoes, .../erp-financeiro, .../erp-financeiro-aprovacoes]`;
- **carga fria (link colado na barra, sem sessão):** o diálogo abre e busca o
  catálogo estático `/dist/help-testhash/erp-financeiro-aprovacoes.pt-BR.json`
  (o hash real no build é `75b85ef9c4c4`);
- **ausência do acionador:** permanece verdadeira — a aba não renderiza
  `[data-help]`, F1 não abre nada e o cartão `68VRzHUG` segue registrando a
  pendência.

## (b) Códigos — conferem por kind

- `APPROVAL_NOT_GRANTED` (409): `applyCashCloseDecision` devolve
  `ErrApprovalNotGranted` quando a sessão não está mais no estado que originou o
  pedido; mapeado em `writeApprovalServiceError`. O guia agora o atribui só ao
  Fechamento de caixa.
- `CASH_BATCH_INVALID_STATE` (409): `applyCashBatchDecision` devolve
  `ErrCashBatchInvalidState` quando o lote não está `pending_approval`; o
  handler cai em `writeFinanceProductionServiceError`, que mapeia para 409
  `CASH_BATCH_INVALID_STATE`. O guia agora tem linha própria para o Lote.
- Mensagem exibida: os dois caem no genérico "Não foi possível registrar a
  decisão. Tente de novo." (qualquer 409 fora de `APPROVAL_ALREADY_DECIDED`).
- Rollback: decisão, transição, auditoria e outbox na mesma `WithTenantTx`;
  falha reverte tudo, o pedido continua `pending`. O guia diz "nada é alterado"
  em ambas as linhas — correto.

## (c) Índice e gate

- `npm run help:check` → `HELP_OK: 34 páginas, índice 4369 bytes gzip, desktop
  validado pelo manifesto.`
- Índice gerado: `indexVersion 27`, **34 páginas** (34 `helpId` únicos), 32
  telas, `screens["erp.finance.approvals"] = ["erp-financeiro-aprovacoes"]`.
- Página `erp-financeiro-aprovacoes` **v2**, `indexVersion 27`, 8 seções.
- Nenhuma página perdida: o delta só altera dois arquivos, não remove página e
  o conjunto publicado segue com 34 (33 antes de `243a5a8` + a nova).
- `index-version.txt` = 27; o incremento é o exigido pelo gate para alteração
  de página.

## (d) Web no delta

`git diff 243a5a8..4581194 -- web` está **vazio**: `screens.js`, `help-panel.js`
e todo o client web não mudaram. Ainda assim, o bundle do topo final é diferente
do de `243a5a8`, porque `HELP_CATALOG_HASH` é calculado do manifesto de ajuda e
fica embutido no entry:

```
build agora:  entry app-GPMKVVOD.js · financeiro 89,8/90,0 KB · ajuda 4,0/6,0
              catálogo estático dist/help-75b85ef9c4c4/
CSP Select:   sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=
```

Ou seja: **não reutilizar `app-7JYIN7YK.js` nem `app-DPAZSATB.js`**; a web da
publicação tem de ser construída deste topo (`GPMKVVOD` + diretório
`help-75b85ef9c4c4`). O gate de bundle passou.

Web suite no topo atual: 70 testes Node + 31 arquivos/327 testes vitest, todos
verdes (inclui `approval-queue`, `help-ui`, `app-payables-help`).

## Publicação — ordem, smoke e rollback

1. **API primeiro**, imagem de `4581194` com o catálogo 27 embutido (sem
   migração; goose continua 75). A web antiga (`app-DPAZSATB.js`) continua
   servindo: a página nova só é buscada por quem pedir o id.
2. **Web do mesmo topo** (`app-GPMKVVOD.js` + `help-75b85ef9c4c4`); sem Caddy,
   sem mudança de rota.
3. **Smoke de ajuda** (com token de homologação):
   - `GET /v1/help/index` → `indexVersion: 27`, `pages.length: 34`,
     `screens["erp.finance.approvals"]` presente e ETag novo;
   - `GET /v1/help/erp-financeiro-aprovacoes?locale=pt-BR` → 200, `version: 2`,
     título "Aprovações: fila, detalhe e decisão";
   - `GET /v1/help?screen_id=erp.finance.approvals` → 200 com a mesma página;
   - `GET /v1/help/erp-financeiro` → 200 e a seção Telas relacionadas contém o
     link para `erp-financeiro-aprovacoes`;
   - web: documento carrega `app-GPMKVVOD.js`; os 34 arquivos estáticos
     respondem 200 em `/dist/help-75b85ef9c4c4/` (amostra:
     `erp-financeiro-aprovacoes.pt-BR.json`);
   - UI: abrir `#/ajuda/erp-financeiro-aprovacoes` com sessão e em carga fria;
     abrir a página do Financeiro e navegar pelo link; confirmar na aba
     Aprovações que **não** há "?"/"F1" (comportamento documentado).
4. **Rollback:** web para `app-DPAZSATB.js` e API para a imagem anterior
   (catálogo 25) no ar; sem migração para desfazer e sem Caddy a reverter. Rolar
   os dois juntos evita web nova contra catálogo antigo na ajuda autenticada.

## Ajustes de redação (P3, não bloqueiam)

1. O guia cita o cartão interno `68VRzHUG` numa página de usuário final. Sugiro
   trocar por "recurso ainda não disponível nesta versão" e manter o cartão no
   parecer/changelog.
2. "pelos links da página do Financeiro" só vale com essa página já aberta — ela
   também não tem acionador, e a Home não linka para ela. A prática é o link
   profundo; vale escrever "(com a página do Financeiro aberta)".
3. "nas abas do Financeiro, só Contas a pagar tem acionador": a aba Caixa tem
   ajuda dentro dos diálogos (abrir/movimento/fechar), não na aba. "Na própria
   aba, só Contas a pagar" remove a ambiguidade.
4. Permanece a frase "Enquanto o detalhe está aberto, a fila não consulta de
   novo": abrir o detalhe dispara um `GET /v1/finance/approvals` sem `status`
   (é assim que ele carrega). O que não existe é atualização automática por
   trás.

## O que só o hml prova (inalterado)

- aprovar um `cash_close` válido e ver a sessão fechar de fato;
- corpo/código do 409 do A1 (mensagem genérica na tela);
- 403/404 forçados por API e 409 `APPROVAL_ALREADY_DECIDED` por corrida;
- escopo financeiro restrito; 429/offline/duplo envio/Esc/leitor de tela em
  navegador real;
- a página renderizada no hml depois desta publicação (catálogo 27).

## Não verificado

- Testes Go não reexecutados (o delta não altera Go); handler e repositório
  lidos no topo atual.
- Não acessei o hml nesta rodada: o parecer de `fd8ebb6` e os prints valem como
  estado publicado anterior; o comportamento da ajuda foi provado em jsdom
  contra o código do topo final.

Parecer novo em `docs/qa/approvals-userguide-4581194-parecer.md`, sem commit.
