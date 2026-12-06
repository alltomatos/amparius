# Reteste em hml — baixa de AR com settlement (PR #194)

**Data:** 06/12/2026, 13:53–14:20 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**API:** `staging-72bb207` (main `72bb207`, PR #194, `fix(finance): grava settlement e atualiza status na baixa direta de AR`)
**Web:** inalterado, `1bb8e55`
**Sem migration.**
**Empresa:** Amparius Funerária Homologação
**Perfis:** operador `ronaldo@amparius.com` (`finance:write`); aprovador `aprovador.homolog0612@example.com` (sem `finance:write`) para o 403.
**Método:** a jornada de AR não tem tela no web; as chamadas foram feitas na própria sessão autenticada do navegador, com o token obtido pelo refresh da sessão (sem expor senha ou token). A lista “Prestações” foi usada para a conferência visual. Dados de teste criados em hml e mantidos.

---

## 1. Veredito

**REPROVADO no critério de aceite do passo 4 — com o achado principal corrigido.**

O que o PR #194 se propôs a corrigir **funciona e está provado**: baixa parcial grava settlement, atualiza parcela e título (`partially_paid` → `paid`), calcula saldo, aceita `cash_session_id`, o replay não duplica e o caminho AP (abaixo e acima do teto) continua correto.

O que reprova é um critério explícito do reteste: **baixa maior que o saldo responde 503 `FINANCE_UNAVAILABLE` em vez de 409 `FINANCE_CONFLICT`**. A causa é direta: `ErrOverpayment` não está mapeado em `writeFinanceProductionServiceError` (só `ErrNoPrincipalBalance` foi mapeado). “Parcela já paga” responde 409 corretamente; “valor acima do saldo de uma parcela parcialmente paga” cai no fallback 503.

Correção mínima para reaprovar: mapear `ErrOverpayment` para `409 FINANCE_CONFLICT` (o contrato e o ADR 0058 §2.3 já dizem 409) e cobrir com teste. Não é necessário mexer no caminho de settlement.

---

## 2. Evidência por passo

### Passo 1 — título AR com parcela e baixa parcial: **PASSOU**

Título criado por API autenticada (não há tela de criação/baixa de AR):

```json
POST /v1/finance/titles  → 201
{"direction":"receivable","amount_cents":100000,"due_date":"2026-12-15",
 "status":"open","origin":"sale","description":"Reteste PR194 - servico funerario",
 "installments":[{"number":1,"amount_cents":60000,"due_date":"2026-12-15"},
                 {"number":2,"amount_cents":40000,"due_date":"2027-01-15"}]}
```

- Título: `01a24c48-4ae2-7a22-808a-95ac2b508a36` (R$ 1.000,00)
- Parcela 1: `01a24c48-4ae7-7d39-b3d2-aaf560b79667` (R$ 600,00)
- Parcela 2: `01a24c48-4aea-7670-956e-e900b209e684` (R$ 400,00)
- Estado inicial: parcelas `open`, `paid_cents 0`; título `open`.

Baixa parcial de **R$ 300,00** (metade da parcela 1), `method: pix`, `reference: reteste-194-p1`:

```json
POST /v1/finance/payments  → 201
Idempotency-Key: rt194-p1-...
{"installment_id":"01a24c48-4ae7-...","amount_cents":30000,"method":"pix","reference":"reteste-194-p1"}
```

- Pagamento: `01a24c48-68bd-7649-95e5-6d99481c3aff`
- `paid_at`: `2026-12-06T16:55:43Z` (13:55 em America/Fortaleza)
- Settlement: `01a24c48-68c0-754a-a275-effa226fe7ae`, `payment_amount_cents 30000`, `method pix`, `reference reteste-194-p1`, `cash_session_id null`.

### Passo 2 — settlements, status e saldo após cada baixa: **PASSOU**

Após a baixa parcial:

| Consulta | Resultado |
| --- | --- |
| `GET /titles/{id}/settlements` | 200, **1 item** (`payment_id` do pagamento, 30000, pix, ref) |
| `GET /titles/{id}/installments` | parcela 1 `partially_paid`, `paid 30000`, `balance 30000`; parcela 2 `open`, `paid 0`, `balance 40000` |
| `GET /titles/{id}` | `status partially_paid`, `paid_cents 30000`, `balance_cents 70000` |

Baixa do restante da parcela 1 (**R$ 300,00**, `pix`, `reteste-194-p2`):

- Pagamento `01a24c49-462a-7900-b725-62339de73b0c` → 201
- Settlements: **2 itens** (um por baixa)
- Parcela 1: `paid`, `paid 60000`, `balance 0`
- Título: `partially_paid`, `paid 60000`, `balance 40000`

Baixa da parcela 2 (**R$ 400,00**, `cash`) vinculada a uma sessão de caixa aberta:

- Sessão aberta por API: `01a24c49-6a83-7579-805b-ab276c98b752`, ponto `demo-38a837ca`, abertura 0 → 201
- Pagamento `01a24c49-6b89-7c93-bba9-e588018deb3a` → 201, `cash_session_id` devolvido igual ao da sessão
- Settlement 3: `payment_amount_cents 40000`, `method cash`, `cash_session_id 01a24c49-6a83-...`
- Parcela 2: `paid`, `paid 40000`, `balance 0`
- Título: **`paid`**, `paid_cents 100000`, `balance_cents 0`
- Fecho da sessão de caixa: 200, `expected 40000`, `counted 40000`, `difference 0` — a baixa em dinheiro compôs o esperado do caixa.

**Conferência visual:** em Finanças → Prestações (página 4), o título “Reteste PR194 - servico funerario” aparece como **“Pago”**, R$ 1.000,00. O sintoma do achado 2 (“continua Em aberto”) não ocorre mais.

### Passo 3 — replay com a mesma Idempotency-Key: **PASSOU**

- Repetição da primeira baixa com `rt194-p1-...` e mesmo corpo → **201**, mesmo `id` `01a24c48-68bd-7649-95e5-6d99481c3aff`.
- Settlements continuaram **3** (nenhum duplicado).

### Passo 4 — baixa maior que o saldo ou em parcela já paga: **FALHOU EM PARTE**

| Cenário | Esperado | Obtido |
| --- | --- | --- |
| Parcela 1 (R$ 600,00) com R$ 300,00 pagos; nova baixa de R$ 400,00 | 409 `FINANCE_CONFLICT` | **503 `FINANCE_UNAVAILABLE`** |
| Título isolado de R$ 50,00, parcela única; baixa de R$ 60,00 | 409 `FINANCE_CONFLICT` | **503 `FINANCE_UNAVAILABLE`** |
| Parcela 1 já quitada; nova baixa de R$ 10,00 | 409 `FINANCE_CONFLICT` | **409 `FINANCE_CONFLICT`** — “parcela sem saldo de principal para baixar” |

- Título isolado do segundo caso: `01a24c49-b521-76ea-9993-b01bd9028d17`.
- Causa (confirmada no código de `origin/main`): `ComputeSettlement` devolve `ErrOverpayment` quando o valor excede o total devido; `writeFinanceProductionServiceError` mapeia apenas `ErrNoPrincipalBalance`. `ErrOverpayment` cai no `default` → 503.
- Impacto: cliente e monitoração tratam rejeição de negócio como indisponibilidade; um cliente com retry pode repetir a tentativa e mascarar o erro. O contrato v1 e o ADR 0058 §2.3 exigem 409.

### Passo 5 — regressão de AP e do teto: **PASSOU**

- AP abaixo do teto: título `01a24c49-da07-7b66-8c7d-8795b19fcc3b` (R$ 100,00), baixa de R$ 100,00 → **201**; 1 settlement; título **`paid`**, `paid_cents 10000`.
- AP acima do teto: título `01a24c49-ddb8-7d74-b37c-674bb4cee91e` (R$ 800,00), baixa de R$ 800,00 → **409 `APPROVAL_REQUIRED`**, `approval_id 01a24c49-df66-773c-a639-e9bc47f1c54a`, mensagem “baixa acima do teto exige aprovação”.

### Passo 6 — 401 e 403: **PASSOU**

- `POST /v1/finance/payments` sem `Authorization` → **401 `AUTHENTICATION_REQUIRED`**.
- Mesma rota com o token do aprovador (sem `finance:write`) → **403 `PERMISSION_DENIED`**, “permissão insuficiente”.
- Observação já conhecida: o aprovador também recebe **403 `PERMISSION_DENIED`** em `GET /v1/companies` e não enxerga empresa/módulo — o defeito do achado 4 da auditoria continua aberto.

### Passo 7 — isolamento: **PARCIAL**

- `GET /v1/finance/titles/{uuid inexistente}` e `.../settlements` → **404 `FINANCE_REFERENCE_NOT_FOUND`**, sem revelar existência.
- **Não provado** com um segundo tenant real: não há credencial de outro tenant em hml. O 404 para id desconhecido foi provado; o caminho de outro tenant usa a mesma resposta, mas não foi exercitado com dado de outro tenant.

---

## 3. Performance observada

| Operação | Tempo | Resposta |
| --- | --- | --- |
| Criar título (2 parcelas) | 226–265 ms | 201, ~617 B |
| Baixa (payments) | 144–290 ms | 201, ~615 B |
| GET settlements (1–3 itens) | 138 ms | 200, ~1,0 KB |
| GET installments | 137–264 ms | 200, ~517 B |
| GET título | 128 ms | 200, ~620 B |
| Fecho de caixa | 321 ms | 200, ~799 B |
| Lista de títulos (10 linhas) | 130–149 ms | 200, 3,1–3,9 KB |

Nenhum 429, nenhum 5xx inesperado além do 503 do sobrepagamento. Sem erro de console.

---

## 4. O que falta para o módulo ficar pronto (relacionado a esta fatia)

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Mapear `ErrOverpayment` para 409 `FINANCE_CONFLICT` | Alto | Rejeição de negócio vira 503 e engana cliente/retry | Sim, para este aceite |
| 2 | Tela de baixa/detalhe com histórico de settlements | Alto | A correção só é alcançável por API; o operador não baixa nem vê o histórico | Sim, para o módulo |
| 3 | Contrato documentar `GET /titles/{id}/settlements` e a derivação de status | Médio | Cliente/integrador não tem contrato do endpoint que o fix usa | Não |
| 4 | Teste de concorrência do mesmo `Idempotency-Key` (duas requisições simultâneas) | Médio | Replay sequencial foi provado; corrida não | Não |
| 5 | Guia do usuário para baixa parcial, saldo e status | Médio | Sem guia, o suporte não explica “Parcial” × “Pago” | Não |
| 6 | Isolamento cross-tenant com evidência | Médio | Só 404 de id desconhecido foi provado | Não |

**Correlação entre módulos (o que este reteste acrescenta):**
- **Funciona:** baixa → settlement → saldo da parcela/título → status → lista “Prestações” (Pago) → caixa (baixa em dinheiro no esperado, fecho com diferença 0).
- **Quebrado:** sobrepagamento devolve 503 em vez de 409 (impacta o cliente e a leitura de monitoração).
- **Continua ausente:** tela de baixa/detalhe/histórico; tela de aprovação; empresa do aprovador.

---

## 5. Gaps e atualizações de documentação

| Tipo | Documento | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC AUSENTE | `docs/contracts/finance-titles-payments-v1.md` | O contrato descreve `POST /payments`, mas **não** descreve `GET /v1/finance/titles/{id}/settlements`, hoje público e usado pelo fix | Documentar o endpoint (campos, paginação, 404, método/referência/caixa) |
| DOC DESATUALIZADA | Mesmo contrato, seção de erros | Diz `FINANCE_CONFLICT` para sobrepagamento; hml devolve 503 | Corrigir o código (mapa de erro) e manter o contrato |
| GAP | `docs/qa/hml-auditoria-2026-12-06.md` achado 2 | A baixa agora grava settlement e muda status; o achado pode ser encerrado após o 409 | Atualizar o parecer/quadro quando o 409 entrar |
| DOC AUSENTE | `docs/userguide/` | Não há guia de baixa de AR, baixa parcial, saldo e status | Criar guia junto com a tela |
| DECISÃO | Contrato, replay | Replay devolve **201** com o mesmo `payment_id` e não duplica | Decidir se o contrato deve exigir 200 no replay ou documentar 201 |

---

## 6. Não testado ou não provado

- Isolamento real entre tenants (sem credencial de um segundo tenant); só 404 de id desconhecido.
- Duas requisições **simultâneas** com a mesma `Idempotency-Key` (corrida); apenas replay sequencial.
- Replay de baixa vinculada ao caixa **depois do fechamento** (o contrato diz que continua disponível; não exercitado).
- Sobrepagamento no caminho AP e no fechamento de caixa acima da tolerância.
- Tela de baixa/detalhe/histórico (não existe) e aprovação em quatro olhos pela UI (não existe).
- Carga/volume de settlements em um título com muitas baixas (paginação `limit/offset` não exercitada com >10).
- 429 na UI e recuperação após `Retry-After` (não exercitado neste reteste).
