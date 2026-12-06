# Desenho — Detalhe e baixa de título financeiro (AR e AP)

- **Status:** implementado e publicado em hml (PR #197, main `3b87ee7`, client web `3b87ee7`)
- **Data:** 06/12/2026 (revisão de status: 06/12/2026)
- **Card Trello:** w6F2fWxp
- **Autor:** Designer de Produto ERP (Amparius)
- **Escopo:** client web (`web/staging`), tela de detalhe de um título financeiro
  (conta a receber ou a pagar) com parcelas, histórico de baixas e a ação
  "Baixar parcela". Hoje a baixa de AR só é alcançável por API; esta fatia
  leva a baixa para a UI.
- **Não escopo:** tela de aprovação (já existe fluxo de aprovação server-side,
  ver §7), tela de listagem de títulos (fatia anterior), regra de negócio nova,
  cálculo de encargo (o backend já resolve via `finance.approval`/`settlement`,
  ADR 0058).
- **Fontes:** [AGENTS.md](../../AGENTS.md), [docs/AI-AGENT-GOVERNANCE.md](../AI-AGENT-GOVERNANCE.md),
  [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md),
  [docs/contracts/finance-titles-payments-v1.md](../contracts/finance-titles-payments-v1.md),
  [docs/contracts/finance-cash-sessions-v2.md](../contracts/finance-cash-sessions-v2.md),
  [frontend-spec.md](frontend-spec.md), código em
  `internal/modules/finance/production_http.go` e
  `internal/modules/finance/settlement_http.go` (verificado nesta fatia para
  confirmar contrato real de `GET /v1/finance/titles/{id}/settlements` e do
  409 `APPROVAL_REQUIRED`).

## 1. Permissões

| Ação | Permissão | Efeito na UI quando ausente |
| --- | --- | --- |
| Ver título, parcelas, histórico de baixas | `finance:read` | Sem a permissão, a tela não é alcançável pela navegação; acesso direto à rota mostra o estado "403 sem permissão" (§6.6). |
| Abrir o formulário "Baixar parcela" e submeter `POST /v1/finance/payments` | `finance:write` | Com `finance:read` mas sem `finance:write`: parcelas e histórico aparecem normalmente; o botão "Baixar parcela" fica desabilitado com tooltip "Você não tem permissão para baixar parcelas" (não escondido — o usuário precisa entender por que não pode agir). |
| Decidir uma aprovação pendente (`APPROVAL_REQUIRED`) | `finance:approve_payment` (fora desta tela, ver §7) | Não se aplica aqui: esta tela só cria o pedido, nunca decide. |

Regra de leitura: `finance:read` e `finance:write` controlam a tela inteira,
tanto para AR quanto para AP. Não há diferença de permissão por `direction`
nesta fatia (o teto de aprovação e a segregação de aprovação ficam a cargo do
backend, que já decide por `kind=payment_release`).

## 2. Rota e dados de entrada

`GET /financeiro/titulos/:id` no client web (rota nova; o id é o `id` do
título). Chega a partir da listagem de títulos (fatia anterior) ou de link
direto. A tela busca, em paralelo:

1. `GET /v1/finance/titles/{id}` — dados do título, `paid_cents`,
   `balance_cents`.
2. `GET /v1/finance/titles/{id}/installments` — parcelas com `paid_cents` e
   `balance_cents` por parcela.
3. `GET /v1/finance/titles/{id}/settlements` — histórico de baixas
   (paginado por `limit`/`offset`, ordenado por `paid_at, id`).

As três chamadas usam o mesmo `id`; qualquer uma pode falhar
independentemente (ver §6).

## 3. Layout — visão geral

```
┌──────────────────────────────────────────────────────────────┐
│ ← Voltar            Título #<id curto>           [direction]  │
│ Status: [badge]           Vencimento: dd/mm/aaaa               │
│                                                                  │
│ Valor total   R$ 1.000,00     Pago   R$ 400,00   Saldo R$ 600,00│
├──────────────────────────────────────────────────────────────┤
│ Parcelas                                                        │
│ ┌───┬──────────┬────────────┬────────┬────────┬─────────────┐ │
│ │ # │Vencimento│ Valor      │ Pago   │ Saldo  │ Status/Ação  │ │
│ ├───┼──────────┼────────────┼────────┼────────┼─────────────┤ │
│ │ 1 │01/12/2026│ R$ 500,00  │R$400,00│R$100,00│[Baixar] ⚬open │ │
│ │ 2 │01/01/2027│ R$ 500,00  │  R$0,00│R$500,00│[Baixar] ⚬open │ │
│ └───┴──────────┴────────────┴────────┴────────┴─────────────┘ │
├──────────────────────────────────────────────────────────────┤
│ Histórico de baixas                                              │
│ dd/mm/aaaa hh:mm  Parcela 1  R$ 400,00  Pix  ref: ...  Caixa: —  │
│ [carregar mais]                                                  │
└──────────────────────────────────────────────────────────────┘
```

Campos do cabeçalho:

- `direction`: badge "A receber" (receivable) ou "A pagar" (payable). Nunca
  mostrar o valor em inglês.
- `status` do título: badge com cor + texto + formato distinto (nunca só
  cor): `Aberto` (open), `Parcialmente pago` (partially_paid), `Pago` (paid),
  `Cancelado` (cancelled, cinza, sem ações).
- `party_name` (já no contrato de GET /titles/{id}): exibido abaixo do
  cabeçalho como "Cliente: <nome>" (AR) ou "Fornecedor: <nome>" (AP); `null`
  mostra "Sem parte vinculada" em cinza — nunca um campo vazio sem rótulo.
- `cost_center_id`: fora do escopo de edição aqui (reclassificação é FIN-01D,
  sem tela ainda); mostrar o nome do centro de custo como texto informativo
  se disponível, ou omitir a linha quando `null`.
- Todos os valores em centavos convertidos para `R$ 0.000,00` (pt-BR,
  vírgula decimal, ponto de milhar). Nunca exibir centavos crus.

## 4. Parcelas (`installments`)

Tabela com uma linha por parcela, campos: número, vencimento (dd/mm/aaaa),
valor, pago, saldo, status. Status da parcela usa o mesmo vocabulário do
título (`open`, `partially_paid`, `paid`); `cancelled` não existe em parcela
nesta fatia do contrato — se a API devolver um valor fora do vocabulário
conhecido, mostrar o texto cru em um badge neutro (fail-open visual, nunca
quebrar a tela) e registrar no log do client (não é erro de negócio, é
contrato desalinhado).

Botão "Baixar" por linha:

- Habilitado quando `finance:write` e `balance_cents > 0` e `status` do
  título não é `cancelled`.
- Desabilitado com tooltip "Parcela sem saldo" quando `balance_cents == 0`.
- Abre o formulário de baixa (§5) com a parcela pré-selecionada.

## 5. Ação "Baixar parcela"

### 5.1 Formulário

Modal ou painel lateral (consistente com o padrão de ação do client web já
em uso — confirmar com o Engenheiro Frontend Web Amparius qual componente
shadcn é o padrão do projeto para esse tipo de ação, ver §8 Q1).

| Campo | Regra |
| --- | --- |
| Valor a baixar | Obrigatório, positivo, em R$. **Valor padrão = saldo da parcela** (`balance_cents` convertido). Pode ser reduzido para baixa parcial; aceitar temporariamente valor acima do saldo no campo (não bloquear digitação), mas a submissão usa o valor exatamente como digitado e deixa o servidor decidir (ver 409 FINANCE_CONFLICT em §6.3) — a tela não replica a regra de sobrepagamento no cliente, só exibe o retorno do servidor. |
| Forma de pagamento (`method`) | Obrigatório, select fechado: Dinheiro, Pix, Transferência bancária, Cartão, Boleto (mapeamento 1:1 para `cash`/`pix`/`bank_transfer`/`card`/`boleto`). Sem opção "Outro" — o contrato não aceita valor livre. |
| Referência (`reference`) | Opcional, texto livre curto (ex.: número do comprovante). Sem PII de terceiros — nunca pedir CPF/dado do pagador neste campo; é só identificador operacional. |
| Conta bancária (`bank_account_id`) | Opcional nesta fatia **(ver Q2, §8: não há endpoint de listagem de contas bancárias localizado nos contratos atuais)**. Enquanto não houver endpoint, o campo fica oculto e `bank_account_id` não é enviado. Quando o endpoint existir, vira um select com busca. |
| Data do pagamento (`paid_at`) | Opcional; padrão = agora, no fuso America/Sao_Paulo, editável para registrar baixa retroativa. Enviado ao servidor em UTC (conversão na borda de apresentação, AGENTS.md §3). |
| Vínculo com sessão de caixa (`cash_session_id`) | Opcional. Só aparece quando `method = Dinheiro` **e** existe uma sessão de caixa aberta do usuário atual. `GET /v1/finance/cash-sessions` não filtra por usuário no servidor (aceita só `limit`, `status`, `cursor`; qualquer outra chave de query é rejeitada com 400) — a tela chama `GET /v1/finance/cash-sessions?status=open` (todas as sessões abertas da empresa) e filtra **no cliente**, comparando o `user_id` de cada sessão com o usuário autenticado. O contrato de sessões de caixa garante uma única sessão aberta por usuário por tenant (trocar de ponto encerra a sessão anterior antes de abrir a nova), então o filtro no cliente encontra no máximo uma sessão do usuário; essa sessão vem pré-selecionada com opção de desmarcar ("Não vincular ao caixa"). Sem sessão aberta do usuário, o campo não aparece e nenhuma mensagem de erro é mostrada (não é um erro, é ausência de contexto). |

Botão primário: "Confirmar baixa". Botão secundário: "Cancelar" (fecha sem
enviar).

### 5.2 Idempotência e duplo clique

- A tela gera um `Idempotency-Key` (UUID) no momento em que o formulário
  abre, não no clique de confirmar — assim um usuário que reabre o formulário
  para a mesma parcela (sem recarregar a página) reaproveita a mesma chave
  **somente dentro da mesma sessão de formulário aberto**; fechar e reabrir o
  formulário gera chave nova.
- No clique em "Confirmar baixa", o botão entra em estado de carregamento e é
  desabilitado imediatamente (evita duplo clique disparando duas requisições
  com a mesma chave antes da primeira resposta — o servidor trata isso por
  idempotência, mas a UI não deve depender só disso: duas requisições
  simultâneas com a mesma chave têm comportamento de corrida que a tela não
  controla).
- Resposta `201 Created`: fecha o formulário, mostra toast "Baixa registrada"
  e recarrega parcelas, histórico e totais do título.
- Reenvio com a mesma chave e mesmo corpo (replay real, ex.: o usuário clicou,
  a rede caiu antes da resposta, e a tela reenvia automaticamente uma vez)
  também deve ser tratado como sucesso (o servidor devolve o mesmo
  pagamento) — a tela não distingue "criado agora" de "já existia com essa
  chave": ambos fecham o formulário com o toast de sucesso.

## 6. Estados da tela

### 6.1 Carregando (loading)

Esqueleto de cabeçalho + tabela de parcelas + lista de histórico, cada bloco
independente (a tabela de parcelas pode terminar de carregar antes do
histórico). Sem spinner de página cheia depois da primeira pintura.

### 6.2 Vazio

- **Parcelas:** não deveria ocorrer para um título válido (todo título tem ao
  menos uma parcela pelo modelo atual); se a API devolver lista vazia, mostrar
  "Nenhuma parcela encontrada para este título" e registrar como anomalia (a
  tela não assume que isso é normal).
- **Histórico de baixas:** estado normal para título sem baixa. Mensagem
  "Nenhuma baixa registrada ainda".

### 6.3 Erro de negócio — 409 `FINANCE_CONFLICT` (sobrepagamento / parcela sem saldo)

Ao submeter a baixa, se o servidor devolver `409 FINANCE_CONFLICT`:

- O formulário **não fecha**. Mensagem inline acima do botão "Confirmar
  baixa", em pt-BR, sem jargão de API: "Esse valor é maior do que o saldo
  da parcela. Saldo atual: R$ X,XX." Buscar o saldo atualizado
  (`GET /installments` de novo) antes de mostrar o valor, porque outra baixa
  pode ter mudado o saldo entre o carregamento da tela e a tentativa.
- Se a mensagem genérica do servidor não permitir diferenciar "sobrepagamento"
  de "parcela sem saldo" (ambos retornam o mesmo código), tratar as duas
  igual na UI: mesma mensagem de saldo insuficiente, porque do ponto de vista
  do usuário a ação é a mesma (ajustar o valor para o saldo atual).

### 6.4 `409 APPROVAL_REQUIRED` (AP acima do teto)

Só ocorre em `direction = payable`. Resposta traz `approval_id`.

- O formulário fecha e dá lugar a um aviso, não a uma tela nova (a brief
  pede explicitamente para não inventar tela): "Esta baixa está acima do
  teto de aprovação e precisa ser aprovada por outro usuário antes de
  continuar. Pedido de aprovação criado." com o `approval_id` visível (texto
  pequeno, copiável) e um botão "Ver fila de aprovações" (linka para a
  listagem de aprovações — hoje só por API, `GET /v1/finance/approvals`; se
  não existir tela de fila ainda, o botão leva a uma página "em construção"
  explícita, nunca a um link morto — ver Q4, §8).
- A parcela permanece com saldo aberto; a tela não marca nada como pago.
  Depois de decidida a aprovação (fora desta tela), o usuário precisa repetir
  a baixa manualmente com o mesmo `approval_id` — esta fatia não reenvia
  automaticamente (seria preciso saber quando a aprovação foi decidida, que é
  fora de escopo aqui, ver Q5).

### 6.5 Erro de referência — 404 `FINANCE_REFERENCE_NOT_FOUND`

Ao carregar a tela: página de erro dedicada "Título não encontrado" com
botão "Voltar para a lista de títulos" — nunca mostrar um título vazio como
se fosse um título real. Mesma mensagem serve para id de outro tenant (a API
não distingue, por desenho, para não vazar existência entre tenants).

### 6.6 `403` — sem permissão (`PERMISSION_DENIED`/`SCOPE_FORBIDDEN`)

Página de erro "Você não tem permissão para ver este título" quando a própria
chamada de detalhe falha com 403 (ex.: acesso direto por URL sem
`finance:read`). Nunca renderizar a tabela de parcelas parcialmente.

### 6.7 `401`

Mesma tela de sessão expirada do resto do produto (não é uma decisão nova
desta fatia); redireciona para login preservando a URL de retorno.

### 6.8 Offline / contingência

Esta tela depende de leitura e escrita online (`finance:write` via API HTTP
contra o SaaS); não há caminho offline documentado para baixa de título nos
contratos lidos nesta fatia (o offline do Amparius hoje cobre
atendimento/venda/caixa local, não baixa de AR/AP via client web). A tela
deve declarar isso explicitamente: se a detecção de rede do client web
identificar offline, mostrar banner "Sem conexão — baixa de título só funciona
online" e desabilitar "Baixar parcela" (não tentar enfileirar a baixa para
sincronizar depois, porque não há desenho de sync para isso — ver Q6, §8).

### 6.9 Erro de indisponibilidade — 503 `FINANCE_UNAVAILABLE`

Banner de erro com botão "Tentar novamente" sobre qualquer uma das três
chamadas de carregamento (título, parcelas, histórico) que falhar;
cada bloco mostra seu próprio erro, as outras duas seguem funcionando se
tiverem tido sucesso (falha parcial, não página inteira quebrada).

## 7. Histórico de baixas (`settlements`)

Lista paginada (`limit`/`offset`, botão "Carregar mais" ao final — sem
scroll infinito automático, para manter posição de leitura previsível).
Cada linha mostra, por baixa:

- Data/hora em America/Sao_Paulo (o campo vem em UTC/RFC3339; conversão na
  borda de apresentação).
- Parcela afetada (número).
- Valor pago (`payment_amount_cents`).
- Forma de pagamento (`method`, `null` mostra "—").
- Referência (`reference`, `null` mostra "—").
- Conta bancária (`bank_account_id`, mostrar id truncado até existir
  endpoint de nomes — ver Q2).
- Sessão de caixa (`cash_session_id`, `null` mostra "—"; quando presente,
  linka para o detalhe da sessão de caixa se o usuário tiver `finance:read`
  — a rota de sessão já existe em outra fatia).

Campos de encargo (`penalty_total_cents`, `interest_total_cents`,
`discount_total_cents`, `days_late`, etc.) **não aparecem nesta tela nesta
fatia** — são detalhe de composição do settlement, não do histórico
operacional; expandir a linha para ver o detalhamento completo é melhoria
futura, não bloqueia esta entrega (ver Q7, §8). A lista básica (data, parcela,
valor, forma, referência, conta, caixa) já cobre o pedido da brief.

## 8. Dúvidas de negócio

Reclassificadas conforme o parecer do Analista de Sistemas Amparius
(`docs/qa/fin-title-detail-settlement-screen-parecer.md`, commit `63dc442`):
nenhuma bloqueia o início da implementação desta fatia com o escopo atual.

### 8.1 Decisões já fechadas (confirmadas pelo contrato, não são mais dúvida)

- **Sessão de caixa aberta por usuário:** `docs/contracts/finance-cash-sessions-v2.md`
  garante uma única sessão aberta por usuário por tenant — trocar de ponto
  encerra a sessão anterior antes de abrir a nova. Não existe o cenário "mais
  de uma sessão aberta do mesmo usuário"; o desenho (§5.1) não trata mais
  esse ramo como possível. `GET /v1/finance/cash-sessions` não filtra por
  usuário no servidor (só aceita `limit`, `status`, `cursor`); o filtro por
  `user_id` é feito no cliente, como descrito em §5.1.

### 8.2 Confirmar em paralelo (default seguro já aplicado no desenho; não bloqueiam o início da implementação)

1. **Componente de ação padrão:** modal ou painel lateral para "Baixar
   parcela"? Depende do padrão shadcn já adotado no client web — perguntar ao
   Engenheiro Frontend Web Amparius antes de prototipar visualmente; não
   impede aprovar este desenho nem começar a implementação funcional.
4. **Fila de aprovações sem tela própria:** o botão "Ver fila de aprovações"
   no aviso de `APPROVAL_REQUIRED` usa o default seguro de linkar para uma
   página "em construção" explícita (nunca link morto) enquanto não existir
   tela própria. Criar ou não uma fatia dedicada de fila de aprovação é
   decisão de roadmap do Ronaldo, mas não impede implementar esta tela agora.
5. **Retomada automática após aprovação decidida:** default seguro já
   aplicado é o usuário repetir a baixa manualmente com o mesmo
   `approval_id` (evita inventar notificação em tempo real sem pedido
   explícito). Confirmar com o Ronaldo se o produto quer notificação futura;
   não bloqueia esta entrega.
6. **Baixa offline:** confirmado por leitura dos contratos que não há
   caminho de sync para baixa de AR/AP no client web hoje. Default seguro já
   aplicado é desabilitar totalmente a ação sem conexão (§6.8). Confirmar com
   o Ronaldo apenas se isso deve mudar no roadmap — não para esta fatia.

### 8.3 Lacuna de fatia futura (sem decisão pendente)

2. **Não há endpoint de listagem de contas bancárias** nos contratos lidos
   (`finance-titles-payments-v1.md`, `finance-cash-sessions-v2.md`) nem rota
   registrada em `production_http.go`. Sem ele, `bank_account_id` não pode
   ter um seletor usável (nome/apelido da conta); o desenho (§5.1) oculta o
   campo até o endpoint existir. Não é uma decisão a tomar agora, é trabalho
   de outra fatia (criar o endpoint) antes de o campo poder aparecer.

### 8.4 Única decisão de negócio pendente do Ronaldo

7. **Detalhamento de encargos no histórico:** se o histórico resumido (sem
   penalidade/juros/desconto por linha, §7) atende a primeira entrega ou se o
   detalhamento completo por baixa é obrigatório já nesta fatia. Os critérios
   de aceite da seção 9 já cobrem a tela sem esse detalhamento, então a
   implementação pode seguir com o escopo atual enquanto a decisão não chega;
   esta é a única pergunta desta seção que é genuinamente de produto, não
   técnica, e não foi respondida por nenhum contrato ou código lido.

## 9. Critérios de aceite testáveis

1. Usuário com `finance:read` e `finance:write` abre o detalhe de um título
   `open` com saldo positivo: vê valor total, pago, saldo e ao menos uma
   parcela com botão "Baixar" habilitado.
2. Usuário com `finance:read` sem `finance:write`: vê a mesma tela, botão
   "Baixar" desabilitado com tooltip explicando a falta de permissão.
3. Usuário sem `finance:read`: não alcança a tela pela navegação; acesso
   direto por URL mostra a tela de 403 (§6.6), nunca a tabela de parcelas.
4. Parcela com `balance_cents == 0`: botão "Baixar" desabilitado com tooltip
   "Parcela sem saldo".
5. Submeter baixa com valor = saldo exato, forma de pagamento válida: `201`,
   formulário fecha, toast de sucesso, parcela e totais do título atualizam
   sem recarregar a página inteira.
6. Submeter baixa com valor acima do saldo: servidor devolve `409
   FINANCE_CONFLICT`; formulário permanece aberto com mensagem de saldo
   insuficiente e o saldo exibido é o atualizado (nova consulta), não o
   saldo que estava na tela antes de abrir o formulário.
7. Duplo clique no botão "Confirmar baixa" (mesma sessão de formulário, antes
   da primeira resposta): no máximo uma baixa é criada (verificável pelo
   histórico de baixas após a ação).
8. Reenvio da mesma `Idempotency-Key` com o mesmo corpo (simulado por retry
   de rede): a tela trata como sucesso e não duplica a linha no histórico.
9. Baixa de AP acima do teto: servidor devolve `409 APPROVAL_REQUIRED`;
   formulário fecha, aviso mostra o `approval_id`, parcela continua com saldo
   aberto (nenhum `paid_cents` novo).
10. `method = Dinheiro` com uma sessão de caixa aberta do usuário: campo de
    vínculo aparece pré-selecionado e pode ser desmarcado antes de enviar.
11. `method` diferente de Dinheiro, ou usuário sem sessão de caixa aberta: o
    campo de vínculo de caixa não aparece.
12. Id de título inexistente ou de outro tenant: tela de "Título não
    encontrado", nunca uma tela vazia sem explicação.
13. Falha de rede/503 ao carregar só o histórico de baixas: cabeçalho e
    parcelas continuam exibidos normalmente; só o bloco de histórico mostra
    erro com "Tentar novamente".
14. Cliente sem conexão (offline detectado pelo client web): banner "Sem
    conexão — baixa de título só funciona online" e botão "Baixar" desabilitado
    em todas as parcelas.
15. Valores exibidos em R$ sempre com vírgula decimal e duas casas, nunca
    centavos crus nem ponto como separador decimal.

## 10. O que não é provável pela UI (fica para o QA validar por outra via)

- Que o servidor realmente rejeita sobrepagamento com `SELECT ... FOR UPDATE`
  sob concorrência real (dois clientes baixando a mesma parcela ao mesmo
  tempo) — a UI só mostra o que a API já devolveu; teste de corrida é de
  integração/contrato, não de tela.
- Que `Idempotency-Key` igual com corpo diferente responde
  `IDEMPOTENCY_CONFLICT` — a tela sempre gera chave nova por abertura de
  formulário com corpo coerente; esse caminho de erro exige teste de API
  direto.
- Isolamento real entre tenants para o mesmo `id` de título (a tela só vê o
  404 que a API decide devolver; não há como a UI provar isolamento).
- Que o teto de aprovação vigente da empresa tem precedência sobre o do
  tenant (regra do backend, ADR 0058 / FIN-03F) — a UI só reage ao `409
  APPROVAL_REQUIRED` ou à ausência dele.
- Comportamento exato de replay de uma baixa vinculada a caixa já fechado —
  listado no contrato como "continua disponível após o fechamento", mas a
  tela não tem um cenário de UI que force esse caminho isoladamente; é teste
  de API.
- Acessibilidade WCAG 2.2 AA completa (contraste, foco, leitor de tela) não
  foi auditada nesta fatia de desenho — fica para a prototipagem navegável e
  checagem dedicada antes da implementação final.

## 11. Diferenças na implementação (hml `3b87ee7`)

O que foi implementado diverge do desenho nestes três pontos, todos registrados
na homologação:

1. **403:** o acesso sem `finance:read` mostra a mensagem genérica do módulo
   ("Este módulo não está disponível para seu acesso nesta empresa") em vez da
   página específica "sem permissão para ver este título" do §6.6. O 403 da
   API continua sendo tratado; muda só o texto.
2. **Aviso de aprovação:** acima do teto, o formulário fecha e a tela mostra o
   aviso com o `approval_id` e o botão "Repetir baixa", mas o `approval_id` não
   persiste ao navegar ou recarregar; ao voltar, a parcela reaparece como
   aberta e o pedido pendente não é exibido.
3. **Tooltip do botão desabilitado:** o botão "Baixar parcela" com saldo zero
   fica desabilitado e expõe `aria-description="Parcela sem saldo"`, mas não
   mostra tooltip visível ao passar o mouse.

O restante do desenho (permissões, rota, layout, baixa parcial/total,
`FINANCE_CONFLICT` com saldo atual, vínculo com caixa, paginação do histórico,
foco/Escape e título inexistente) foi implementado como especificado.
