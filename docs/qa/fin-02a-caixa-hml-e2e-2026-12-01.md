# FIN-02A — validação autenticada ponta a ponta do caixa em hml

Data: 01/12/2026 · ambiente: `https://hml.amparius.com` (somente homologação)
Executor: QA de Contratos e Performance
Método: apenas API pública da borda (sem `/_dev`, sem SQL). Credencial do dono lida de arquivo local; senha e token não foram registrados em nenhuma saída.

> Redação para versionamento: nome do operador, e-mail, `user_id` e `company_id`
> foram substituídos por rótulos. O restante do relatório é o original; os ids
> de sessão e de movimento foram mantidos porque são registros operacionais
> necessários à conferência.

## Build sob teste

- hml responde com `opened_by_name` e a regra "quem abriu opera" — comportamento do commit `b726467` (`feat/fin-caixa-opener-only`, 01/12 14:10), que **não** é ancestral do HEAD do checkout (`b6644df`). O contrato em `docs/contracts/finance-cash-sessions-v1.md` na main ainda não descreve `opened_by_name` nem `CASH_SESSION_NOT_OPENER`.
- Usuário autenticado: owner do tenant de hml · papel `owner` · `user_id` e `company_id` omitidos (dado pessoal).

## Resultado passo a passo

| # | Passo | Esperado | Obtido | Veredito |
|---|---|---|---|---|
| 1 | `POST /v1/auth/login` | 200 + accessToken | 200, ~556 ms, token não exposto | PASS |
| 2 | `POST /v1/finance/cash-sessions` (`opening_amount_cents=10000`, chave nova) | 201, `open`, `opened_by_name` preenchido | 201, `open`, `opened_by_name="Operador de homologação"`, `user_id` preenchido, 148 ms | PASS |
| 3a | `POST /v1/finance/cash-movements` `in` 2500 | 201 | 201, id `01a2332e-1e34-7eae-bf0b-b137a92dfbc4`, 149 ms | PASS |
| 3b | `POST /v1/finance/cash-movements` `out` 500 | 201 | 201, id `01a2332e-1f74-796b-aaf2-11c6c438859d`, 125 ms | PASS |
| 3c | `GET .../movements` | 2 itens (in/out) | 200, 2 itens, ordem in→out | PASS |
| 3d | `GET .../reconciliation` antes de fechar | expected 12000 | 200, opening 10000 + in 2500 − out 500 = **12000** | PASS |
| 4 | `POST .../{id}/close` counted 11500 | contrato: 200 · brief dizia 201 · expected=12000, counted=11500, difference=−500 | **200**, expected 12000, counted 11500, difference **−500**, `closed_by` preenchido, 136 ms | PASS (contrato) |
| 5a | Replay da abertura: mesma chave + mesmo corpo | mesmo id, sem nova sessão | 201, **mesmo id**, total da lista 2 → 2 | PASS |
| 5b | Replay da abertura: mesma chave + corpo diferente | 409 `IDEMPOTENCY_CONFLICT` | 409 `IDEMPOTENCY_CONFLICT` | PASS |
| 5c | Replay de movimento `in` com a mesma chave | mesmo id, sem duplicar | 201, **mesmo id**, lista com 2 movimentos | PASS |
| 5d | Replay do fechamento com a mesma chave/corpo | 200, mesmo registro | 200, mesmo id, difference −500 | PASS |
| 5e | Replay do fechamento com a mesma chave e outro valor | 409 `IDEMPOTENCY_CONFLICT` | 409 `IDEMPOTENCY_CONFLICT` | PASS |
| 6 | Reabrir o fechamento com chave nova | 409 `CASH_SESSION_ALREADY_CLOSED` | 409 `CASH_SESSION_ALREADY_CLOSED` | PASS |
| 6b | Movimentar sessão fechada | 409 `CASH_SESSION_ALREADY_CLOSED` | 409 `CASH_SESSION_ALREADY_CLOSED` | PASS |
| 6c | Nova abertura com outra chave havendo caixa aberto | 409 `CASH_SESSION_ALREADY_OPEN` | 409 `CASH_SESSION_ALREADY_OPEN` | PASS |
| 7 | Operar sessão aberta por outro usuário | 403 `CASH_SESSION_NOT_OPENER` | **não testável** — exige login de segundo usuário do tenant; não havia credenciais e criar usuário é proibido | NÃO VERIFICADO |
| 8a | `GET /v1/finance/cash-sessions` após o teste | nome do operador na lista | 200, sessão QA `closed` com `opened_by_name="Operador de homologação"` | PASS |
| 8b | `GET /v1/finance/cash-sessions/{id}` | nome e totais no detalhe | 200, `opened_by_name="Operador de homologação"`, counted 11500, difference −500 | PASS |
| 9 | `GET` de UUID inexistente | 404 `FINANCE_REFERENCE_NOT_FOUND` | 404 `FINANCE_REFERENCE_NOT_FOUND` | PASS |

## Ids criados

- Sessão 1 (com quebra): `01a2332e-1ba4-754e-bb2e-5ade247a97a4` — 10000, 2 movimentos, counted 11500, difference −500, **fechada**.
- Sessão 2 (sem quebra): `01a2332f-18b8-71ee-910c-4bca6caa2c5c` — 7000, counted 7000, difference 0, **fechada**.
- Movimento in: `01a2332e-1e34-7eae-bf0b-b137a92dfbc4` (2500).
- Movimento out: `01a2332e-1f74-796b-aaf2-11c6c438859d` (500).
- Estado final da lista: 3 sessões (1 do seed + 2 do QA), **0 abertas**.

## Códigos de erro observados

`409 IDEMPOTENCY_CONFLICT` · `409 CASH_SESSION_ALREADY_CLOSED` · `409 CASH_SESSION_ALREADY_OPEN` · `404 FINANCE_REFERENCE_NOT_FOUND`.
Envelope `{code, message, details, traceId}` em todos.

## Latência (cliente → borda, inclui rede; não é medição no servidor)

| Operação | n | p50 | p95 | min | max | Meta PRD (leitura p95 < 200 ms) |
|---|---:|---:|---:|---:|---:|---|
| GET lista `limit=100` | 20 | 154 ms | 168 ms | 120 | 170 | dentro, com pouca margem |
| GET detalhe | 20 | 142 ms | 170 ms | 120 | 187 | dentro, com pouca margem |

## Observações

1. `opened_by_name: null` na sessão do seed é consequência de `user_id` nulo no registro fictício — a API preenche o nome nas sessões abertas por usuário real. Não é falha da tela.
2. O brief pedia 201 no fechamento; o contrato v1 documenta 200 e a API devolveu 200. Sem divergência de implementação — apenas expectativa do brief.
3. O 403 `CASH_SESSION_NOT_OPENER` existe no build de hml (mapeamento `ErrCashSessionNotOpener` → 403) mas segue sem prova de runtime neste ambiente.
4. `opened_by_name` existe em hml e não no HEAD do checkout: documentação e código da main estão atrás do que roda em homologação.
