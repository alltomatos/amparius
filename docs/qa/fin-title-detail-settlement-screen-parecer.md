# Parecer — Desenho da tela de detalhe e baixa de título (AR/AP)

- **Revisor:** Analista de Sistemas Amparius
- **Data:** 06/12/2026
- **Alvo revisado:** `docs/design/fin-title-detail-settlement-screen.md`, branch
  `docs/design-ar-ap-title-detail-screen`, commit `fdf2863`.
- **Base de comparação:** API em hml (origin/main `09ce841`, PR #196 mergeado);
  código real em `internal/modules/finance/production_http.go`,
  `internal/modules/finance/settlement_http.go`,
  `internal/modules/finance/cash_session_http.go`; contratos
  `docs/contracts/finance-titles-payments-v1.md` e
  `docs/contracts/finance-cash-sessions-v2.md`.
- **Veredito: COM RESSALVAS.** O desenho é sólido, consistente com AGENTS.md
  (centavos, UTC na borda, pt-BR) e com o contrato real na quase totalidade
  dos pontos verificados. Há um achado que deve ser corrigido antes de
  prototipar (não é "dúvida de negócio", é leitura incompleta do próprio
  contrato citado) e duas classificações das 7 dúvidas da seção 8 que
  precisam de ajuste.

## 1. Verificação de campos, centavos e UTC

Confirmado no código e no contrato (não apenas no relato do desenho):

- `GET /v1/finance/titles/{id}` existe (`production_http.go:75`) e o contrato
  (`finance-titles-payments-v1.md:32-68`) confirma `party_name` resolvido,
  `cost_center_id` nulável e `paid_cents`/`balance_cents` no detalhe — exatamente
  os campos usados no §3 do desenho.
- `GET /v1/finance/titles/{id}/installments` (`production_http.go:76`) e
  `GET /v1/finance/titles/{id}/settlements` (`production_http.go:77`,
  `settlement_http.go:12`) existem como descrito no §2 e §7.
- `method` aceita exatamente `cash`, `pix`, `bank_transfer`, `card`, `boleto`
  (`finance-titles-payments-v1.md:121-122`) — o mapeamento do §5.1 (Dinheiro/
  Pix/Transferência bancária/Cartão/Boleto) está correto e completo, sem opção
  inventada.
- Valores em centavos e conversão de fuso na borda (§3, §5.1, §7) seguem
  AGENTS.md §3; não há cálculo de encargo no cliente, coerente com o não
  escopo declarado.

## 2. Mapeamento de erros HTTP (§6)

Verificado linha a linha em `production_http.go`:

- `409 FINANCE_CONFLICT` (§6.3): tanto `ErrNoPrincipalBalance` quanto
  `ErrOverpayment` mapeiam para o mesmo código `FINANCE_CONFLICT`
  (`production_http.go:399` e `:401`). O desenho antecipou corretamente essa
  ambiguidade ("se a mensagem genérica não permitir diferenciar... tratar as
  duas igual") — é o comportamento real, não uma suposição.
- `409 APPROVAL_REQUIRED` (§6.4): confirmado em `production_http.go:303-310`,
  resposta inclui `approval_id` e `details`; status é `http.StatusConflict`
  (409), como o desenho assume. O botão "Ver fila de aprovações" apontando
  para `GET /v1/finance/approvals` é válido — a rota existe
  (`approval_http.go:35`, permissão `finance:read`), só não tem tela própria,
  o que confirma a dúvida Q4 como genuína (ver §4 abaixo).
- `404 FINANCE_REFERENCE_NOT_FOUND` (§6.5) e `401`/`403` genéricos: os códigos
  usados pelo módulo existem (`production_http.go:395`); o módulo também usa
  `PERMISSION_DENIED` em outros handlers do pacote (ex.:
  `payment_threshold_http.go:54`), coerente com o §6.6.
- `503 FINANCE_UNAVAILABLE` (§6.9): confirmado como fallback genérico
  (`production_http.go:110`, `:451`).

Nenhuma discrepância encontrada entre o desenho e o comportamento real de
erro.

## 3. Achado que precisa de correção (não é dúvida de negócio)

**Q3 (§8.3) está desclassificada: o contrato já resolve a pergunta, o
desenho não leu até o fim a própria fonte citada.**

O desenho pergunta: "o contrato de sessões de caixa não garante unicidade por
usuário entre pontos de caixa diferentes. Confirmar a regra de negócio real
antes de decidir se a UI deve impedir ou só listar todas." Isso é factualmente
incorreto. `docs/contracts/finance-cash-sessions-v2.md` (linha logo após a
tabela de endpoints) diz textualmente:

> "Cada usuário mantém **uma** sessão aberta por tenant. `point_id` deve
> referenciar um ponto ativo... trocar de ponto encerra a sessão anterior no
> ponto antigo... antes de abrir a nova."

Ou seja, a invariante é de **um usuário, uma sessão aberta por tenant**,
independente do ponto — o próprio sistema fecha a sessão anterior ao trocar
de ponto. Não existe o cenário "mais de uma sessão aberta do mesmo usuário"
que o §5.1 e o §8.3 tratam como possível ("se houver mais de uma... mostrar
seletor sem pré-seleção"). Esse ramo do desenho é código morto e deve ser
removido, não implementado como fallback defensivo sem necessidade.

**Ressalva adicional sobre o mesmo trecho do §5.1:** `GET
/v1/finance/cash-sessions` não tem parâmetro de filtro por usuário —
confirmado em `cash_session_http.go:119-157` (`parseCashSessionFilter` só
aceita `limit`, `status`, `cursor`; qualquer outra chave de query é rejeitada
com `400`). A frase "filtrado ao usuário logado" do §5.1 sugere erradamente
que a API faz esse filtro. Na prática a tela precisa: chamar `GET
/v1/finance/cash-sessions?status=open` (que lista sessões abertas de todos os
usuários da empresa) e filtrar no cliente pelo `user_id` da sessão contra o
usuário autenticado (o campo `user_id` está documentado no contrato). O
desenho deve dizer isso explicitamente, para o Engenheiro Frontend não
assumir um filtro de servidor que não existe.

**Demanda verificável:** corrigir §5.1 e §8.3 removendo o ramo "mais de uma
sessão aberta" (ou documentá-lo apenas como defesa teórica contra bug de
backend, nunca como fluxo esperado), e explicitar que o filtro por usuário é
feito no cliente comparando `user_id`.

## 4. Classificação das 7 dúvidas da seção 8

| # | Dúvida | Bloqueia o desenvolvimento? | Observação |
| --- | --- | --- | --- |
| Q1 | Componente modal/painel lateral | Não bloqueia o desenho, bloqueia a prototipação visual | Decisão de padrão de UI, não de negócio; resolver com o Engenheiro Frontend antes do protótipo navegável, não antes de aprovar este desenho. |
| Q2 | Sem endpoint de listagem de contas bancárias | Não bloqueia | Confirmado: não há `GET /v1/finance/bank-accounts` nos contratos lidos nem rota registrada em `production_http.go`. Default seguro do desenho (campo oculto até existir endpoint) está correto e é a opção certa — não precisa de decisão do Ronaldo para seguir, só registrar como lacuna de fatia futura. |
| Q3 | Múltiplas sessões de caixa por usuário | **Resolvida pelo contrato — não é dúvida aberta** | Ver achado #3 acima: o contrato garante uma sessão por usuário por tenant. Corrigir o desenho, não escalar para decisão do Ronaldo. |
| Q4 | Fila de aprovações sem tela | Não bloqueia esta fatia, é decisão de roadmap | Default seguro do desenho (link para página "em construção" explícita) é aceitável para não publicar link morto. Decisão de criar fatia de fila de aprovação é do Ronaldo, mas não impede implementar esta tela agora. |
| Q5 | Retomada automática após aprovação decidida | Não bloqueia | Default seguro (usuário repete a baixa manualmente) é razoável e evita inventar mecanismo de notificação sem pedido explícito, como o próprio desenho reconhece. Decisão do Ronaldo é sobre UX futura, não sobre esta entrega. |
| Q6 | Baixa offline | Não bloqueia | Confirmado por leitura dos contratos: não há caminho de sync para baixa de AR/AP no client web hoje. Default seguro (desabilitar totalmente offline) está correto; só precisa confirmação do Ronaldo se quiser mudar isso no roadmap, não para esta fatia. |
| Q7 | Detalhamento de encargos no histórico | Não bloqueia | Decisão de produto genuína (o quanto de detalhe o usuário final precisa ver na primeira entrega); é decisão do Ronaldo, não técnica. O desenho já cobre os critérios de aceite (seção 9) sem esse detalhamento, então pode seguir sem bloquear. |

Resumo: das 7 dúvidas, **nenhuma bloqueia o início do desenvolvimento** desta
fatia. Q3 deixa de ser dúvida (é correção). Q1, Q4, Q5, Q6 têm default seguro
já aplicado no desenho e só precisam de confirmação em paralelo, não antes.
Q2 é lacuna de fatia futura, sem decisão pendente. Q7 é a única decisão de
negócio genuína do Ronaldo, e mesmo essa não impede a implementação com o
escopo atual.

## 5. Demais pontos verificados sem achado

- Idempotência e duplo clique (§5.2): coerente com o comportamento real do
  servidor (replay com a mesma chave devolve o mesmo pagamento), confirmado
  nos pareceres anteriores de PR #194/#195 (`docs/qa/api-receivable-settlement-pr194-parecer.md`,
  `docs/qa/api-overpayment-409-pr195-parecer.md`).
- Permissões (§1): `finance:read`/`finance:write` controlando toda a tela,
  sem diferença por `direction`, é coerente com as rotas registradas
  (`production_http.go:74-77`, todas com `Permission: auth.PermissionFinanceRead`
  ou equivalente de escrita) e com o contrato de pagamentos.
- Critérios de aceite (seção 9): os 15 itens são testáveis e cobrem os
  estados principais; nenhum depende de comportamento não verificado no
  código real.

## 6. O que não foi provado nesta revisão

- Não houve prototipação nem validação visual (fora de escopo: revisão é só
  de desenho/documento, sem código, sem client web rodando).
- Não verifiquei o client web atual (`web/staging`) para confirmar qual
  componente shadcn já é padrão para ações modais (Q1) — isso depende do
  Engenheiro Frontend Web Amparius, não é algo que a leitura de contratos
  resolve.
- Não testei em hml; a revisão é só de documento contra contrato e código,
  sem chamada HTTP real.
