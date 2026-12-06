# Parecer — aprovação de baixa por segundo usuário em hml (API f1bfcc6)

Data: 06/12/2026. Escopo: revisão de evidência e do código da imagem publicada.
Não alterei código, não fiz deploy, não toquei a VPS e não reexecutei o roteiro
em hml. O que é relato do Especialista CI/CD está marcado como **relato**; o que
confirmei lendo a árvore de `fix/fin-approval-idempotency` (`f1bfcc6`) está
marcado como **código**.

Base de código verificada: worktree `D:\dev\amparius-fin-idem`, HEAD
`f1bfcc6`, com `31c009c` confirmado ancestral por `git merge-base --is-ancestor`.
O mesmo conteúdo está em `origin/main` como `02d94b8` (seção 6).
`migrations/` tem 65 arquivos, o último `0066`, coerente com Goose 66. A imagem
`sha256:af2db3ec…9775`, `healthz`/`readyz` 200 e os IDs citados são **relato**,
não verificação minha.

## 1. O que o relato mostra

| # | Passo relatado | HTTP | Leitura |
| --- | --- | --- | --- |
| 1 | Dois usuários DEMO criados e ativados na empresa `01a22c81…` | 201/200 | coerente com RBAC-01C já validado |
| 2 | Grupos: aprovador com `finance:approve_payment`; solicitante com `finance:read` e `finance:write` | 200 | coerente com L4 do ADR 0058 |
| 3 | Título e parcela criados; baixa sem `approval_id` | 201 / 200 / **409 APPROVAL_REQUIRED** | gate de teto atuou e devolveu `approval_id` |
| 4 | Decisão do pedido pelo segundo usuário | 200 | aprovação por terceiro funcionou |
| 5 | Baixa repetida com `approval_id` | 201 | aprovação consumida e baixa gravada |
| 6 | Decisão tentada pelo próprio solicitante | **403 PERMISSION_DENIED** | ver seção 3 |

## 2. O que fecha

- **Aprovação por segundo usuário, no nível HTTP:** um usuário distinto do
  solicitante, com `finance:approve_payment`, decidiu o pedido com 200; a baixa
  só foi aceita depois, com `approval_id`, e respondeu 201. O caminho
  `POST /v1/finance/payments` → `SettlePayableInstallment` está ligado ao gate
  (`production_http.go:291-313`), o 409 carrega `approval_id`
  (`production_http.go:300-308`) e a decisão resolve a permissão pelo `kind` do
  pedido (`approval_http.go:34,42-65`).
- **Segregação no desenho:** existe checagem em código
  (`approval_repository.go:334-336`) **e** gatilho no banco
  (`migrations/0060_finance_payment_threshold_approval.sql:113-147`), este
  último independente de quantas permissões o usuário acumule, como o ADR §3
  exige.
- **Consumo único da aprovação:** `finance.payment` tem
  `UNIQUE (tenant_id, approval_id)` (`0060:170`) e o fluxo recusa aprovação já
  usada (`approval_repository.go:697-703`). O relato do 201 é compatível com
  isso; a unicidade em si não foi contada nesta rodada.
- **Bloqueio de quem não tem a permissão:** o passo 6 mostra que a rota de
  decisão não é acessível ao solicitante enquanto ele não tiver
  `finance:approve_payment`. Isso é RBAC funcionando, mas **não** é a prova da
  segregação de funções (seção 3).

## 3. O que não fecha — e o 403 do passo 6

**O 403 `PERMISSION_DENIED` está correto para a identidade usada, mas não prova
`SELF_APPROVAL_NOT_ALLOWED`.** O grupo do solicitante, pelo próprio relato, tem
apenas `finance:read` e `finance:write`. A rota de decisão exige
`finance:approve_payment` (`approval_http.go:34,42-65`); sem essa permissão, o
gate de autorização responde 403 `PERMISSION_DENIED` antes de o handler chegar
ao serviço. A ordem é a correta: permissão primeiro, regra de negócio depois.

O comportamento do ADR 0058 §3 (`docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md:297-305`)
e do AC-08 (`:822-825`) pressupõe **um usuário que tem a permissão de aprovar**:
"o usuário com a permissão só pode decidir um pedido que não tenha solicitado";
quem solicitou recebe `403 SELF_APPROVAL_NOT_ALLOWED`, garantido também por
gatilho. Portanto:

| Identidade do solicitante | Resposta correta | O que prova |
| --- | --- | --- |
| sem `finance:approve_payment` | `403 PERMISSION_DENIED` | só o gate de permissão |
| **com** `finance:approve_payment` | `403 SELF_APPROVAL_NOT_ALLOWED` | a segregação de funções |

O passo 6 caiu na primeira linha. Para fechar a segregação nesta rodada seria
preciso conceder `finance:approve_payment` ao solicitante (concessão temporária
já usada e aceita no parecer anterior, §4), tentar decidir o próprio pedido,
observar `403 SELF_APPROVAL_NOT_ALLOWED` e **não** haver linha em
`finance.approval_decision`; depois revogar. O parecer anterior
(`docs/qa/hml-rbac01c-provas-2-4-parecer.md`, §4, item 2) registra que esse
teste já foi feito com sucesso em outra rodada, mas o relato atual não o
reproduz — e o próprio 403 `PERMISSION_DENIED` mostra que o solicitante desta
rodada não tinha a permissão no momento do teste. São evidências de rodadas
diferentes; não trato uma como prova da outra.

**Teto numérico não está demonstrado.** O relato não informa o valor do título,
o teto vigente nem se havia teto configurado. O 409 pode vir de duas regras
distintas, ambas corretas:

- valor **acima** de um teto vigente (`approval_repository.go:623`); ou
- **ausência** de teto, que falha fechado e exige aprovação para qualquer valor
  (`approval_repository.go:623`; ADR `:323-324`).

Sem um controle abaixo/igual ao teto e outro acima, e sem leitura do teto
aplicado, o cenário prova o gate, não a comparação numérica nem o fail-closed
como casos separados. A imagem `f1bfcc6` só registra `POST` e `PATCH` de
`payment-thresholds` (`production_http.go:97-98`); **não há `GET` do teto nessa
imagem**, então o valor vigente não pode ser lido pela API viva (o `GET` já
existe em `origin/main` desde `02d94b8`, mas não foi publicado em hml). O `401`
do `POST` sem token prova apenas que a rota chega à API, não que exista teto
cadastrado.

**Também não foram observados nesta rodada:**

- repetir a decisão → `409 APPROVAL_ALREADY_DECIDED` (AC-08);
- saldo/status da parcela depois do 201 (AC-09) — o relato traz o `payment_id`,
  não o saldo nem o `settlement`;
- replay da baixa aprovada com a mesma `Idempotency-Key` (AC-06/AC-32) e reuso
  com chave nova → `409 APPROVAL_ALREADY_USED`. Esse ponto **já foi fechado**
  pela prova anterior com a mesma API (`hml-rbac01c-provas-2-4-parecer.md` §7,
  casos a-e); esta rodada não o re-prova nem o contradiz;
- contagem de linhas (payment, settlement, auditoria, outbox) e concorrência.

## 4. Coerências e incoerências do relato

Coerente:

- 201/200 na criação/ativação dos usuários e 200 na decisão por terceiro;
- 409 `APPROVAL_REQUIRED` na baixa sem `approval_id`, com `approval_id` no
  corpo — é o contrato de `production_http.go:300-308`;
- 201 na baixa com `approval_id` — o fluxo valida parcela, valor, decisão
  `approved` e consumo (`approval_repository.go:677-703`);
- 403 no passo 6, pela ordem permissão → regra (seção 3).

Não comprovado / a esclarecer:

- o teto vigente e o valor do título (seção 3);
- se o `payment_id` de 201 é novo e se o saldo foi a zero (só o ID foi citado);
- se a decisão gerou exatamente uma linha em `approval_decision` e um evento de
  outbox/auditoria;
- os quatro usuários DEMO retidos: permitido pela política de dados sintéticos
  em hml, mas os IDs devem ficar registrados pelo CI/CD em `docs/operations`;
  não é bloqueio nem exige limpeza.

## 5. Resíduos como fatia de QA (sem requisito novo)

Cada item abaixo é verificação do que o ADR 0058 já exige; nenhum pede mudança
de contrato.

1. **Segregação com permissão.** Conceder `finance:approve_payment` ao
   solicitante, tentar decidir o próprio pedido e exigir
   `403 SELF_APPROVAL_NOT_ALLOWED`, com `finance.approval_decision` sem linha
   para aquele `approval_id`; revogar em seguida. Aceite: 403 com o código
   correto, pedido ainda `pending`, nenhuma decisão gravada.
2. **Teto numérico e fail-closed, separados.** Com teto T cadastrado: baixa
   T+1 centavo → 409 `APPROVAL_REQUIRED`; baixa exatamente T → 201 sem
   aprovação (o ADR define "acima" como estrito, `:322`); sem teto vigente,
   qualquer baixa → 409. Aceite: os três desfechos observados no mesmo CNPJ,
   com o valor de T registrado na evidência (ou lido por `GET`, disponível em
   `main` e após republicar hml; na imagem viva, só por consulta somente
   leitura).
3. **Decisão única.** Repetir `POST /approvals/{id}/decision` → 409
   `APPROVAL_ALREADY_DECIDED`; uma única linha em `approval_decision`.
4. **Saldo e baixa após o 201.** `GET /v1/finance/titles/{id}/installments`
   após a baixa: `balance_cents = 0`, parcela `paid`; e exatamente um
   `payment` para o `approval_id`. A rota de settlements prometida no AC-01
   existe em `main` (`02d94b8`) mas não na imagem viva; usar a rota de parcelas
   ou consulta somente leitura até republicar.
5. **Concorrência.** Duas decisões simultâneas (uma 200, uma 409); duas baixas
   simultâneas com a mesma chave (um `INSERT`, mesmo `payment_id`) e com chaves
   diferentes para o mesmo `approval_id` (um 201, um 409
   `APPROVAL_ALREADY_USED`). Já registrado como ressalva no parecer anterior
   (§7.3, itens 1-2).
6. **Replay por rodada (opcional).** Se o aceite exigir a prova no mesmo
   cenário: mesma chave e mesmo corpo → 201 com o mesmo `payment_id`; chave
   nova com o mesmo `approval_id` → 409 `APPROVAL_ALREADY_USED`; mesma chave
   com valor diferente → 409 `IDEMPOTENCY_CONFLICT`. Hoje isso está coberto
   pela prova anterior, não por esta.
7. **Aresta de vigência do teto.** `resolvePaymentThresholdCents`
   (`approval_repository.go:94-100`) compara `valid_from`/`valid_to` (date) com
   `paid_at` (timestamp). Perto da virada do dia o instante pode cair fora da
   vigência civil de São Paulo — achado pré-existente da FIN-03F, ainda
   presente em `f1bfcc6`. Teste de fronteira (23:59 e 00:01 America/Sao_Paulo)
   e decisão de corrigir para data civil.

## 6. Rastreabilidade da entrega

Fatos verificados por mim em 06/12/2026, depois de `git fetch origin main`:

- **`origin/main` está em `069f966`** ("merge(finance): integra rotas de leitura
  financeira e fix AC-06"), não em `0f863b8`; a referência local estava
  desatualizada quando escrevi a primeira versão deste parecer.
- `origin/main` **contém** `internal/modules/finance/approval_http.go`,
  `approval_repository.go`, `payment_threshold.go`, `payment_threshold_http.go`
  e `docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md`.
- **`f1bfcc6` não é hash de `main`, mas o conteúdo está lá como `02d94b8`**
  ("feat(finance): replay idempotente de baixa aprovada antes de checar
  aprovação usada"), ancestral de `origin/main`. Os três arquivos do fix têm
  blob idêntico nos dois commits:
  `approval_integration_test.go` = `80226fd1b1`,
  `approval_repository.go` = `4cb38e355c`,
  `production_http_payable_approval_test.go` = `10d1330ae4`.
- `git diff f1bfcc6 02d94b8` não remove arquivo nenhum; acrescenta as rotas de
  leitura (`GET /v1/finance/payment-thresholds`,
  `GET /v1/finance/titles/{id}/settlements`), testes e documentação
  (13 arquivos, 2.499 inserções, 2 linhas removidas). O handler de
  `POST /v1/finance/payments` é o mesmo.

**Conclusão.** Não falta conteúdo em `main`: o código exercitado em hml é o
mesmo, byte a byte, nos três arquivos do fix. O problema é de
**rastreabilidade**, não de conteúdo — hml roda um commit de branch
(`f1bfcc6`) que não é alcançável a partir de `main`, e a imagem viva é
**anterior** às rotas de leitura que `main` já tem. Dizer "hml = main" pelo hash
é falso; dizer pelo comportamento é sustentável.

**Isso é aceitável para fechar o cenário?** Sim, com ressalva: o que foi provado
é comportamento do código, e esse código está em `main` como `02d94b8`. A prova
não depende de o hash ser de `main`. **Exigível para rastreabilidade:**
republicar hml a partir de um commit de `main` (por exemplo `069f966`),
registrar no cartão de release o commit e o digest da imagem, e repetir um smoke
mínimo do caminho aprovado (409 com `approval_id` → decisão por terceiro 200 →
baixa com `approval_id` 201), agora podendo usar `GET` do teto e
`GET .../settlements`. Sem isso, o cartão de hml aponta para um commit fora do
tronco e a imagem não é reproduzível a partir de `main`.

## 7. Veredito

**APROVADO COM RESSALVA.**

O cenário de **aprovação de baixa por segundo usuário** fecha no nível HTTP: o
gate exige aprovação, um usuário distinto com a permissão decide, e a baixa com
`approval_id` é aceita. Não há sinal de divergência de contrato no que foi
relatado; o 403 do passo 6 é o esperado para uma identidade sem permissão de
aprovar.

Não fecham, nesta rodada: a **segregação `SELF_APPROVAL_NOT_ALLOWED`** (o teste
usou uma identidade que não chega à regra), o **teto numérico configurado x
fail-closed**, a **decisão repetida**, o **saldo após a baixa** e as
**contagens/concorrência**. O **RBAC-01C item 3** (idempotência do replay) não é
re-provado aqui; ele continua fechado pela evidência anterior da mesma API
(`hml-rbac01c-provas-2-4-parecer.md` §7). Os resíduos da seção 5 são fatia de
QA; o da seção 6 é de **rastreabilidade/republicação**, não de conteúdo faltando
em `main`. Nada exige REWORK de código neste parecer.
