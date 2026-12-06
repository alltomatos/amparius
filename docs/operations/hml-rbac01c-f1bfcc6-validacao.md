# RBAC-01C em hml — item 3 fechado na API `f1bfcc6`

Estado: **validado em `hml.amparius.com`** na publicação da API `f1bfcc6`
(imagem `amparius-api:staging-f1bfcc6`), com `healthz`/`readyz` 200. Produção
(`app.amparius.com`) não foi tocada. Este registro cobre a prova do item 3
(idempotência da baixa aprovada); não substitui os pareceres.

Base do documento: `origin/main` em `0df434b87f711c10b454729aa14066b9867241a7`.
Fix: branch `fix/fin-approval-idempotency`, commit
`f1bfcc6a37f4478fdc418369b0f24f8d1f93fd21`; sem migration e sem grant.

Referências: [parecer das provas 2–4](../qa/hml-rbac01c-provas-2-4-parecer.md)
(revisão 3, §7) e [parecer do fix](../qa/fin-approval-idempotency-parecer.md)
(APROVADO COM RESSALVA, não bloqueia hml).

## 1. Situação dos itens do RBAC-01C

| Item | Situação | Evidência |
| --- | --- | --- |
| 2 — autoaprovação não permitida | aprovado | parecer das provas 2–4 |
| 3 — idempotência da baixa aprovada | **fechado em hml** | API `f1bfcc6`, tabela abaixo e §7 do parecer |
| 4 — atomicidade em falha | aprovado | parecer das provas 2–4 |

## 2. Prova do item 3 em hml (API `f1bfcc6`)

Duas contas FICTICIO na mesma empresa, `finance:write` em ambas,
`finance:approve_payment` só no aprovador, nenhuma owner. Título FICTICIO de
R$ 5.000,00; aprovação `01a24939-a7f3-7ec3-952c-b8cbc2b88183` decidida por
terceiro (200 approved).

| Caso | Pedido | Resultado observado | O que comprova |
| --- | --- | --- | --- |
| (a) | chave K1 + aprovação, 500.000 centavos | `201`, P1 `01a24939-aaaf-7f2d-aa82-d0744349efbd`, parcela `01a24939-a6c4-7346-aad8-d93e41b08650`, saldo 5.000 → 0 | caminho feliz AC-09 |
| (b) | mesma K1, mesmo corpo | `201`, **mesmo P1**, saldo 0 → 0, pago 5.000 → 5.000 | replay AC-06 |
| (c) | K2 nova, mesma aprovação | `409 APPROVAL_ALREADY_USED`, saldo/pago estáveis | consumo único AC-09 |
| (d) | K1, mesma aprovação, 499.999 centavos | `409 IDEMPOTENCY_CONFLICT`, saldo/pago estáveis | identidade do replay |
| (e) | abaixo do teto, 100 centavos, sem aprovação | `201` P2 `01a24939-b6a7-73f4-a69a-56d425755c2e`, reenvio `201` mesmo P2, saldo 1 → 0 | regressão AC-06 comum |

O parecer classifica (b) como prova específica do caminho corrigido: o
`payment.id` só pode vir do ramo de replay em `approval_repository.go`, e os
casos (c) e (d) isolam a chave e a comparação de corpo como discriminantes.

## 3. Pendências abertas

1. **`GET` do teto de pagamento** — a rota não existe; o valor configurado não
   pode ser lido pela API. Dono: Engenheiro Go + CI/CD (contrato FIN-03F/0058).
2. **`GET /v1/finance/titles/{id}/settlements`** — prometida no ADR 0058, não
   registrada no router (`production_http.go`); bloqueia a contagem de
   `payment`/`settlement`/auditoria/outbox em hml. Dono: Engenheiro Go.
3. **Evidência de rollback completo do deploy** — só a borda foi exercitada.
   Dono: Especialista CI/CD e Deploy.
4. **Fatia de QA de concorrência** — duas requisições simultâneas com a mesma
   chave e duas com chaves diferentes e o mesmo `approval_id`; inclui a aresta
   mesma-chave + aprovação diferente e a identidade de idempotência incompleta
   (`method`, `reference`, `bank_account_id`, `paid_at`). Dono: QA de Contrato
   e E2E.
5. **`docs/design/mvp-mockup-gap-matrix.md` obsoleto (26/11/2026)** — não
   reescrito nesta entrega; revisão pendente. Dono: Analista de Sistemas
   Amparius (conteúdo), com apoio do Designer para o gap de UX; Documentação
   mantém o cartão e o link.

## 4. O que este registro não cobre

- Contagem de linhas em hml: depende do item 2 das pendências.
- Concorrência real: depende do item 4.
- Rollback completo: depende do item 3.
- Conclusão formal do RBAC-01C: o parecer §7.5 condiciona ao `GET` do teto e à
  evidência de rollback, ambos fora do item 3.
