# Publicação em hml do main `e617f3f` — campos do payment em settlements (PR #186)

Estado: **publicado em `hml.amparius.com`** com a API
`amparius-api:staging-e617f3f`
(`sha256:78b1836eea99b2cb70094e855cb6bafb8e0d2cd623441d33bcc27f685446e01b`).
Produção (`app.amparius.com`) não foi tocada. Imagem anterior `1cdb7dc` foi
parada e preservada para rollback; **o rollback não foi executado**.

Base: `origin/main` em `e617f3f` (merge do PR #186). A rota
`GET /v1/finance/titles/{id}/settlements` passa a devolver `method`,
`reference`, `bank_account_id` e `cash_session_id`, por `JOIN` em
`finance.payment`. Mudança aditiva, sem migration e sem alteração de grant.

Borda: Caddyfile com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`; a rota
já estava liberada na fatia anterior.

Referências: [parecer da fatia](../qa/fin-settlements-payment-fields-parecer.md)
(APROVADO) e [ADR 0058 §8](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md).

## 1. Smoke em tenant FICTICIO novo

Tenant DEMO "DEMO Smoke 186" criado pelo bootstrap oficial, sem credenciais
neste documento (ficam só no registro protegido da VPS). Identificadores
sintéticos: tenant `01a24a90-c882-7f4c-aeaf-29d39a526603` e empresa
`01a24a90-c892-7876-9577-cb6141a1e512`.

| Item | Resultado observado |
| --- | --- |
| Baixa com opcionais preenchidos | 200 com `method=cash`, `reference=FICTICIO-186-CAIXA`, `cash_session_id=01a24a92-7069-7ee1-9551-cfc362c7ff45`; pagamento `01a24a92-7158-7ece-8420-5f6a2e6f2b55` |
| Baixa sem opcionais | `reference`, `bank_account_id` e `cash_session_id` nulos; `method=cash` (a criação exige o método) |
| Valores e datas | centavos em inteiro (123) e datas em UTC (02:00−03:00 devolvido como 05:00Z) |
| Sem token | 401 |
| Conta sem `finance:read` | 403 `PERMISSION_DENIED` |
| Replay das duas baixas aprovadas | 201 com os mesmos IDs `01a24a92-3825-7040-bf6a-e8c761a748e2` e `01a24a92-393f-74ab-91da-d5f2c058bab6`; uma baixa por título |
| UUID inexistente e título do DEMO anterior `01a24960-1bca-7c71-8460-a916154e5510` | 404 `FINANCE_REFERENCE_NOT_FOUND` |
| Tenant novo sem teto | 200 com `{"items":[]}` |

## 2. Não provado em hml

1. `bank_account_id` preenchido — não há rota para cadastrar conta bancária no
   tenant novo.
2. `method` nulo — o schema exige método na criação.
3. Ordem empresa antes de tenant e empresa irmã oculta.
4. Cláusula `tenant_id` do `JOIN` — o controle negativo do parecer mostrou que
   a RLS cobre sozinha, mas nenhum teste discrimina essa linha.
5. Contrato de paginação: `limit` acima de 1000 segue sem decisão.

## 3. Pendências com dono

1. **Tenant_id no `JOIN` dos campos do payment** — a defesa em profundidade não
   tem teste discriminante; se a RLS for relaxada, nada nesta fatia detecta.
   Dono: QA de Contrato e E2E.
2. **Causa-raiz das falhas de identity/outbox/party/audit** citadas em fatias
   anteriores segue não fechada. Dono: QA de Contrato e E2E.
3. **Rota de conta bancária** — se `bank_account_id` precisar ser provado em
   hml, cadastrar conta no tenant exige rota própria. Dono: Engenheiro Go.
4. **Contrato de paginação** — `limit`/`offset` sem `next`/`total`/`has_more`;
   `limit` acima de 1000 normaliza para 100. Decisão do líder (Ronaldo), sem
   implementação nesta fatia.
5. **Rollback completo do deploy** — imagem `1cdb7dc` preservada, ensaio não
   executado. Dono: Especialista CI/CD e Deploy.
