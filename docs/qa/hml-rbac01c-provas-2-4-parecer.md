# Parecer — provas 2 a 4 do RBAC-01C em hml (API 31c009c → f1bfcc6)

Só leitura, sem deploy, sem tocar a VPS. Base: `origin/main` em
`0df434b87f711c10b454729aa14066b9867241a7` (confirmado por `git fetch`).
Evidência do Especialista CI/CD tratada em duas categorias, separadas ao
longo do texto:

- **observação direta** — a reprodução controlada que ele executou em hml
  (três POSTs no mesmo título, com as respostas registradas);
- **relato não verificado** — a reconstrução das `Idempotency-Key` do smoke
  anterior por gerador determinístico.

Não reexecutei testes nesta rodada. A classificação abaixo se apoia na
observação direta e na leitura do código de `origin/main`; o que é dedução de
código está marcado como tal.

> **Revisão 2 (05/12/2026).** A revisão 1 deixou o item 3 "condicionalmente
> aprovado", pendente de saber se o reenvio usou a mesma chave. A reprodução
> controlada respondeu: **mesma chave**. O item 3 passa a **REPROVADO** por
> divergência de AC-06. Registro também uma correção da revisão 1: ela citou
> `settlement_repository.go:260` (idempotência) como se fosse o primeiro passo
> do caminho, mas ignorou a checagem de aprovação em
> `approval_repository.go:657`, que roda **antes** de delegar à baixa. A
> leitura anterior estava incompleta.

> **Revisão 3 (05/12/2026).** O fix `f1bfcc6` foi revisado e aprovado com
> ressalva (`docs/qa/fin-approval-idempotency-parecer.md`) e a prova em hml com
> essa API cumpriu o critério de aceite. O item 3 está **FECHADO** — ver a
> seção 7, que substitui a classificação da seção 1. As ressalvas restantes
> viram fatia de QA (seção 7.3) e a posição sobre o RBAC-01C está na 7.4.

## 1. Classificação do item 3 na revisão 2: REPROVADO (histórico — superado pela seção 7)

**Observação direta (reprodução do CI/CD, mesmo título):**

| Chamada | Chave | Resultado |
| --- | --- | --- |
| 1ª baixa | K1 | `201`, pagamento `01a24922-ca5d-7b9f-b3df-ea89afec06f7`, saldo R$ 5.000,00 → R$ 0,00 |
| Reenvio idêntico | K1 (mesma chave) | `409 APPROVAL_ALREADY_USED`, **sem ID de pagamento** |
| Controle | K2 (chave diferente) | `409 APPROVAL_ALREADY_USED` idêntico |

**Esperado por AC-06** (`docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md:816-817`):
"repetir o mesmo corpo devolve o mesmo `payment_id` sem duplicar". O próprio
ADR resolve a convivência com AC-09 em `:311-317`: a baixa efetiva, depois da
aprovação, usa uma `Idempotency-Key` **própria**; repetir *esse pedido* com a
mesma chave é replay idempotente, enquanto usar o `approval_id` numa **nova**
requisição é reuso (AC-09, `:826-828`).

**Conclusão.** Com a mesma chave, o sistema deveria devolver o pagamento
`01a24922-...`; devolveu 409 sem ID. É divergência de contrato, não lacuna de
evidência. O controle com K2 dando o mesmo 409 confirma que a checagem de
aprovação precede a idempotência em qualquer caso.

**Impacto.** Não há duplicação de pagamento nem reuso de aprovação — a
proteção de segurança funciona. O que quebra é a recuperação de resultado:
um cliente que perde a resposta (timeout, queda de rede no relay) e repete a
baixa com a mesma chave recebe 409 e **não consegue obter o `payment_id`**;
repetir com chave nova também dá 409. O desfecho é atendimento manual e risco
de conciliação errada num caminho que move dinheiro. Por isso severidade
**alta**.

**Sobre a reconstrução das chaves antigas (fic37 / SHA-256
`47995fc6...004e0be`):** é relato do CI/CD, não verifiquei e não tenho como
verificar sem os logs do smoke. Ficou irrelevante para o veredito, porque a
reprodução controlada já decide sozinha.

## 2. Causa no código (`origin/main` 0df434b)

Ordem real do caminho `POST /v1/finance/payments` para título a pagar:

| # | Onde | O que acontece |
| --- | --- | --- |
| 1 | `production_http.go:297` | handler chama `SettlePayableInstallment` direto, sem consultar idempotência antes |
| 2 | `approval_repository.go:587` | função recebe `idempotencyKeyValue` e `approvalID` |
| 3 | `approval_repository.go:643-655` | valida aprovação: parcela/valor batem (`:643`) e decisão é `approved` (`:653`) |
| 4 | **`approval_repository.go:657-661`** | `SELECT EXISTS (... finance.payment WHERE approval_id = $2)` → se já usado, **`ErrApprovalAlreadyUsed`** |
| 5 | `approval_repository.go:669` | só então delega a `SettleInstallment` |
| 6 | `settlement_repository.go:257-270` | lá sim: `lockFinanceKey` + `paymentByKey` → replay devolve o pagamento existente |
| 7 | `settlement_repository.go:387-393` | `INSERT` do pagamento; violação de `payment_tenant_approval_uq` também vira `ErrApprovalAlreadyUsed` |

**Confirmação.** A checagem de aprovação usada (passo 4) acontece **antes** da
busca por chave de idempotência (passo 6). Para qualquer requisição que carregue
um `approval_id` já consumido, o passo 4 dispara primeiro, independentemente da
`Idempotency-Key` — exatamente o que a reprodução mostrou com K1 e K2. O
`INSERT` do passo 7 nem chega a ser tentado no replay.

**Mapeamento HTTP:** `production_http.go:413` converte `ErrApprovalAlreadyUsed`
em `409 APPROVAL_ALREADY_USED`, corpo sem `payment_id` (só `code`, `message`,
`traceId`) — compatível com a resposta observada.

**Por que passou despercebido nos testes:** a idempotência de AC-06 só é
automatizada **abaixo do teto** (`settlement_integration_test.go:158-167`). Os
dois testes do caminho com aprovação reutilizam o `approval_id` de propósito com
uma **chave nova** — `approval_integration_test.go:303` (`settle-ac09-reuse`) e
`production_http_payable_approval_test.go:347` (`http-reuse`) — e por isso
esperam 409 corretamente. Nenhum teste cobre "mesma chave + mesmo corpo +
`approval_id` já usado", que é o caso quebrado.

## 3. Fatia de correção mínima proposta

**O que muda.** Um único arquivo de produção:
`internal/modules/finance/approval_repository.go`, função
`SettlePayableInstallment`, no ramo `approvalID != uuid.Nil`. Dentro da
transação que já valida a aprovação (antes do `SELECT EXISTS` da linha 657),
acrescentar o curto-circuito idempotente:

1. validar a chave com `idempotencyKey(idempotencyKeyValue)`;
2. `lockFinanceKey(ctx, tx, tenantID, "settlement", key)` — mesma operação e
   chave usadas por `SettleInstallment` (`settlement_repository.go:257`), para
   serializar replay concorrente;
3. `paymentByKey(ctx, tx, tenantID, key)`:
   - se existir: exigir `existing.InstallmentID == installmentID`,
     `existing.AmountCents == paymentAmountCents` e
     `existing.ApprovalID == approvalID`; senão `ErrIdempotencyConflict`;
     carregar o `settlement` por `payment_id` e devolver
     `(payment, settlement, approval, nil)` **sem inserir**;
   - se não existir (`pgx.ErrNoRows`): seguir para a checagem atual de
     aprovação usada (657-661) e, se livre, para `SettleInstallment` (669).

Sem mudança de migration, de grants ou de contrato HTTP. O `INSERT` e a unique
`payment_tenant_approval_uq` continuam como rede de segurança para corrida.

**Testes automatizados que precisam cobrir:**

- integração (`approval_integration_test.go`, junto do bloco AC-09): após a
  baixa aprovada, repetir **com a mesma chave** e mesmo corpo → mesmo
  `payment.ID` e mesmo `settlement.ID`, erro `nil`, e exatamente 1 pagamento
  para aquele `approval_id`; mesma chave com valor diferente →
  `ErrIdempotencyConflict`; **chave nova** com o mesmo `approval_id` (teste
  atual, linha 303) continua `ErrApprovalAlreadyUsed`;
- HTTP (`production_http_payable_approval_test.go`, junto de 337-350): mesmo
  corpo + mesma `Idempotency-Key` → `201` com o **mesmo** `payment.id` e o
  mesmo `approval_id`; chave nova → `409 APPROVAL_ALREADY_USED` (teste atual,
  linha 347, mantido).

**Critério de aceite verificável em hml** (mesmo título FICTICIO, acima do
teto, aprovação concedida por terceiro):

1. `POST /v1/finance/payments` com chave K → `201`, pagamento P, saldo cai para
   R$ 0,00;
2. repetir o **mesmo corpo com a mesma chave K** → `201`, **mesmo** `payment.id`
   P e mesmo `approval_id` no corpo; `GET /v1/finance/titles/{id}/settlements`
   continua com **uma** baixa e o valor pago não muda;
3. repetir com **chave nova** e o mesmo `approval_id` → `409
   APPROVAL_ALREADY_USED`;
4. nada além disso muda: baixa abaixo do teto e caminho a receber continuam
   como estão.

**Dono sugerido:** Engenheiro Go (correção + testes); QA de Contrato e E2E
para o roteiro HTTP; CI/CD apenas para publicar em hml e colher a evidência.
Sequencial, depois do merge.

## 4. Veredito por item (revisado)

- **Item 2 (baixa R$ 5.000 → 409 APPROVAL_REQUIRED; autoaprovação → 403
  SELF_APPROVAL_NOT_ALLOWED; saldo inalterado): APROVADO.** Bate com AC-07/AC-08
  e com o trigger de banco. A concessão/remoção temporária de
  `finance:approve_payment` para o teste é método aceitável, mas depende do
  relato de que foi removida — não verifiquei o estado atual da permissão.
- **Item 3: FECHADO (revisão 3 — ver seção 7).** Esteve REPROVADO por violar
  AC-06; o fix `f1bfcc6` foi revisado (APROVADO COM RESSALVA, parecer
  `docs/qa/fin-approval-idempotency-parecer.md`) e a prova em hml com a API
  `f1bfcc6` cumpriu o critério de aceite. As ressalvas que sobram estão
  registradas na seção 7.3 como fatia de QA, sem bloquear o item.
- **Item 4 (approval_id inexistente → 404 FINANCE_REFERENCE_NOT_FOUND; saldo
  inalterado): APROVADO.** Consistente com o mapeamento de violação de FK
  (`23503` → `FINANCE_REFERENCE_NOT_FOUND`), mesmo padrão das demais rotas.

## 5. Atomicidade — o que a evidência prova e não prova

**Prova:**
- saldo e `paid`/`balance` estáveis no 404 de `approval_id` inexistente (item 4)
  e no 409 de replay (item 3) — nenhum resíduo de escrita parcial;
- saldo só cai depois da aprovação por terceiro, consistente com o gate dentro
  da transação da baixa;
- `403 SELF_APPROVAL_NOT_ALLOWED` reforçado por trigger em
  `finance.approval_decision` (ADR 0058:128), não só pela aplicação.

**Não prova:**
- **nenhuma contagem de linhas** (pagamentos, `settlement`, caixa, auditoria,
  outbox): a rota de leitura de baixas prometida pelo ADR 0058
  (`GET /v1/finance/titles/{id}/settlements`) não está registrada no HTTP
  (`production_http.go:71-98`; `ListSettlementsByInstallment` existe só no
  repositório, `settlement_repository.go:494-497`), então a unicidade é
  inferida do saldo/valor pago e dos IDs devolvidos, não contada;
- nenhuma injeção real de falha em hml (queda de conexão no meio da transação,
  duas aprovações concorrentes pelo mesmo `approval_id`) — atomicidade sob falha
  segue coberta só pela suíte local;
- teto vigente sem `GET` de leitura — não há como confirmar pela API qual era o
  teto no momento (pendência repetida de `docs/qa/fin-03f-parecer.md` e
  `docs/qa/hml-smoke-5000-aprovacao-parecer.md`);
- o estado atual da permissão `finance:approve_payment` do usuário de teste
  (concessão temporária) é relato, não verificação.

## 6. Pendências

- ~~Correção da seção 3 e nova prova em hml~~ — **concluído**: fix `f1bfcc6`
  publicado em hml e critério de aceite cumprido (seção 7).
- **Fatia de QA** com as ressalvas da seção 7.3 (concorrência, identidade de
  replay, contagem/auditoria, rota de leitura de baixas).
- Contagens de pagamentos/caixa/auditoria seguem sem verificação direta até a
  rota de leitura existir ou haver consulta somente-leitura no banco de hml.
- `GET` do teto vigente segue sem rota de leitura.
- **Achado documental:** o ADR 0058, que governa esta fatia, **não está em
  `main`** — existe só no branch `docs/adr-0058-financeiro` (commits
  `cd02ab8`/`c8858da`, não ancestrais de `origin/main`). Os pareceres citam um
  documento não versionado em `main`; sugiro merge do branch (dono:
  Documentação/CI-CD) para o contrato ficar rastreável junto do código.
- A reconstrução das chaves do smoke anterior permanece relato não verificado e
  sem efeito sobre o veredito.

## 7. Fechamento do item 3 — prova em hml (API `f1bfcc6`)

Evidência do Especialista CI/CD em hml, commit/imagem `f1bfcc6`, com
`healthz`/`readyz` 200 na publicação. Duas contas FICTICIO na mesma empresa,
`finance:write` em ambas, `finance:approve_payment` só no aprovador, nenhuma
owner. Título FICTICIO de R$ 5.000,00; aprovação
`01a24939-a7f3-7ec3-952c-b8cbc2b88183` decidida por terceiro (200 approved).
É **relato de execução** (não observei a chamada), mas é observação direta do
CI/CD, com IDs e saldos — não uma reconstrução.

| Caso | Pedido | Resultado observado | O que comprova |
| --- | --- | --- | --- |
| (a) | K1 + aprovação, 500.000 centavos | `201`, P1 `01a24939-aaaf-…`, saldo 5.000 → 0, pago 0 → 5.000 | caminho feliz AC-09 |
| (b) | mesma K1, mesmo corpo | `201`, **mesmo P1**, saldo 0 → 0, pago 5.000 → 5.000 | replay AC-06 |
| (c) | K2 nova, mesma aprovação | `409 APPROVAL_ALREADY_USED`, saldo/pago estáveis | consumo único AC-09 |
| (d) | K1, mesmo approval, 499.999 centavos | `409 IDEMPOTENCY_CONFLICT`, saldo/pago estáveis | identidade do replay |
| (e) | abaixo do teto, 100 centavos, sem aprovação | `201` P2, reenvio → `201` mesmo P2, saldo 1 → 0 | regressão AC-06 comum |

### 7.1 Por que (b) comprova o AC-06 e não outro caminho

O `payment.id` devolvido em (b) só pode vir de
`approval_repository.go:653-671`: é o único ponto que devolve um pagamento
existente no ramo aprovado — não há `GET` por chave nem cache, e o corpo da
requisição não carrega ID de pagamento. Três controles fecham a inferência:

- (c) mostra que a **chave é o discriminante**: mesmo corpo com K2 dá 409; se
  houvesse qualquer caminho "tolerante a duplicata" independente da chave,
  K2 também devolveria P1;
- (d) mostra que o replay **compara o corpo**: K1 com valor diferente dá
  `IDEMPOTENCY_CONFLICT`, erro que só existe na comparação de
  `approval_repository.go:655-657`;
- (d) também prova a **ordem nova**: com valor diferente do aprovado, o fluxo
  antigo responderia `APPROVAL_NOT_GRANTED` (validação da aprovação antes do
  replay); o `IDEMPOTENCY_CONFLICT` observado só ocorre porque a busca por
  chave roda antes, como no fix.

O saldo e o valor pago estáveis em (b) excluem gravação de segundo pagamento
(um `INSERT` extra elevaria `paid` e devolveria outro ID). **Não pediria prova
complementar para fechar o AC-06**: a evidência é específica do caminho
corrigido.

### 7.2 O que a evidência não cobre

- **Contagem de linhas** de `finance.payment`, `finance.settlement`, auditoria
  e outbox. O CI/CD tentou `GET /v1/finance/payments` e `/v1/finance/settlements`
  e recebeu 404 — o primeiro não existe por desenho; o caminho correto seria
  `GET /v1/finance/titles/{id}/settlements`, que **o ADR 0058 promete mas o
  router não registra** (`production_http.go:71-98`). Portanto o limite não é
  só de borda: a rota de leitura não está implementada nesta build. A
  unicidade segue garantida por `payment_tenant_idempotency_uq`
  (0018:8) e `payment_tenant_approval_uq` (0060:170), e o replay retorna antes
  de qualquer `INSERT`; mas isso é argumento de código, não contagem em hml.
  **Caixa não entra neste cenário**: o pagamento não referencia sessão de
  caixa, então não há movimento de caixa a contar; a lacuna é de
  `payment`/`settlement`/auditoria/outbox.
- **Concorrência real**: (a)-(e) são sequenciais. Duas requisições simultâneas
  com a mesma chave e duas com chaves diferentes e o mesmo `approval_id` não
  foram exercitadas em hml.
- **Teto vigente**: continua sem `GET`; o comportamento acima do teto foi
  observado, mas o valor configurado não foi lido pela API.

### 7.3 Ressalvas registradas como fatia de QA (não bloqueiam o item 3)

1. **Teste de concorrência** no pacote `finance`: duas goroutines com a mesma
   chave (esperado: um `INSERT`, duas respostas com o mesmo `payment.id`) e duas
   com chaves diferentes e o mesmo `approval_id` (esperado: um 201 e um 409
   `APPROVAL_ALREADY_USED`). Cobre a janela entre a transação de validação e a
   de baixa.
2. **Aresta mesma-chave + aprovação diferente em paralelo**: o replay de
   `SettleInstallment` compara só parcela e valor
   (`settlement_repository.go:260-272`); sob corrida, o perdedor pode receber o
   pagamento do vencedor em vez de `IDEMPOTENCY_CONFLICT`. Sem efeito
   monetário; endurecer repetindo a comparação de `ApprovalID` ou unificando as
   transações.
3. **Identidade de idempotência incompleta**: o replay compara parcela, valor e
   `ApprovalID`, mas não `method`, `reference`, `bank_account_id` nem `paid_at`
   (`approval_repository.go:655-657`); repetir a chave trocando a forma de
   pagamento devolve o pagamento original. É o mesmo critério pré-existente de
   `SettleInstallment` (`settlement_repository.go:269-271`); decidir entre
   endurecer (`matchesLinkedPayment`) ou documentar no ADR.
4. **Contagem/auditoria em hml**: implementar/expor
   `GET /v1/finance/titles/{id}/settlements` (ADR 0058) ou autorizar uma
   consulta somente-leitura para contar `payment`, `settlement`, auditoria e
   outbox antes/depois do replay. É também um gap de produto/documentação
   (rota prometida e ausente), independente do item 3.
5. **Teste HTTP de `409 IDEMPOTENCY_CONFLICT`** no caminho aprovado (hoje só no
   repositório) e caso mesma chave + `approval_id` diferente (o campo
   `ApprovalID` da comparação não é exercitado por nenhum teste).

### 7.4 Pedido de prova complementar (opcional — o Líder decide)

Não é necessário para fechar o AC-06; só se o aceite do RBAC-01C exigir
contagem, não só saldo/IDs. Duas formas, em ordem de preferência:

- **Somente leitura no banco de hml**, no cenário já criado (título e P1
  existentes): `SELECT count(*) FROM finance.payment WHERE tenant_id = <tenant>
  AND approval_id = '<aprovação>';` deve dar **1**;
  `SELECT count(*) FROM finance.settlement WHERE tenant_id = <tenant> AND
  payment_id = '<P1>';` deve dar **1**; e a contagem de eventos/registros de
  auditoria ligados a P1 não deve aumentar entre (a) e (b). Não inventei os
  nomes de evento de auditoria; a consulta deve usar as tabelas reais do
  schema.
- **Rota de leitura**: implementar `GET /v1/finance/titles/{id}/settlements`
  (prometida no ADR 0058) e repetir o passo (b), conferindo uma única baixa.
  Isso resolve a lacuna de contagem e a de produto ao mesmo tempo.

### 7.5 Posição sobre concluir o RBAC-01C em hml

Do ponto de vista funcional que eu revisei, **sim**: os quatro itens das provas
2-4 estão validados em hml (2 e 4 já aprovados; 3 agora fechado), e as
ressalvas restantes são de robustez/evidência suplementar, não de correção
pendente. A conclusão formal do RBAC-01C, porém, deve considerar o que está
fora deste parecer e já constava como pendência da fatia: **`GET` do teto**
(contrato FIN-03F/0058) e **evidência de rollback completo** do deploy — itens
do CI/CD, não do item 3. Se o DoD do RBAC-01C exigir esses dois, o RBAC-01C
ainda não está concluído; se o aceite for o vínculo `user_company` + RBAC
funcional, está.

