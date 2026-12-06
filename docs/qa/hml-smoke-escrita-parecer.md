# Parecer — smoke de escrita em hml (edge republicado, main 697c1db)

Revisão somente leitura (sem alterar código, sem tocar a VPS). Evidência do
Especialista CI/CD e Deploy (DEMO-38a837ca): sondas `/healthz`/`/readyz` 200;
`/_dev/`, `//` e rota inexistente 404; parte, títulos (baixo/alto), ponto de
caixa, sessão e lote criados com sucesso (201/201/201/201), caixa
abrir/fechar 201/200, lote 201, sem 403/500. `GET
/v1/finance/titles/{id}/installments` para os dois títulos retornou **200
com lista vazia**, impedindo a baixa (que exige `installment_id`) e,
portanto, os testes de 409 `APPROVAL_REQUIRED` acima/abaixo do teto.

## 1. Parcela vazia é esperado ou defeito?

**Defeito.** Pelo código real (não pela leitura do smoke):

- `POST /v1/finance/titles` decodifica `titlePayload`
  (`internal/modules/finance/http.go:57-66`) — **não tem campo
  `installments`**.
- `Repository.CreateTitle` (`internal/modules/finance/repository.go:356-373`)
  só faz `INSERT INTO finance.title (...)`. Nenhuma linha é inserida em
  `finance.installment`, em nenhum caminho do `CreateTitle`/
  `CreateTitleIdempotent`.
- A única rota de produção que toca `finance.installment` é
  `GET /v1/finance/titles/{id}/installments`
  (`production_http.go:48`) — leitura. **Não existe, em
  `production_http.go`, nenhum `POST` de criação de parcela.** O único
  handler de escrita de parcela (`handleTitleInstallments`/
  `handleInstallments`, `http.go:275-372`) está sob o prefixo
  `/_dev/finance` (`http.go:21`), que é dev-only — e também é bloqueado na
  borda pública de hml pelo próprio Caddyfile (`/_dev/*` → 404, confirmado
  no parecer do PR #171).

Ou seja: hoje, em produção/hml, **não existe caminho algum para gerar
parcela de um título criado manualmente**. O título fica permanentemente
sem parcela, e a baixa (que exige `installment_id`) fica inalcançável.

Isso contradiz uma decisão já registrada e aprovada no ADR 0058
(`docs/adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md:356-358`):

> "A criação manual também passa a ser transacional com as parcelas: o
> corpo ganha `installments`; sem ele, o título nasce com **uma** parcela à
> vista na data de vencimento. Título sem parcela [...] é rejeitado."

O smoke do CI/CD não cometeu erro de uso — ele chamou a rota documentada
(`POST /v1/finance/titles`) e recebeu exatamente o que o código hoje produz:
título sem parcela. O defeito é a lacuna de implementação da FIN-03A/B
(criação manual transacional de parcelas), não o roteiro do smoke.

## 2. Fluxo para o CI/CD repetir só as baixas e o 409 (contorno, sem mudar código)

Não há contorno via API pública: a única escrita de parcela é a rota
`/_dev/finance` (bloqueada na borda) ou consumo do evento
`finance.title.requested` pela outbox (sem rota HTTP pública para publicar
esse evento). Recomendo que o CI/CD **não tente novo smoke de baixa agora** —
depende da correção do item 3. Se for aceitável abrir uma rota de depuração
temporária apenas em hml (fora do escopo desta revisão, decisão de quem opera
a VPS), isso não substitui a correção da lacuna.

## 3. Demanda ao Engenheiro Go

**Título:** `POST /v1/finance/titles` não cria parcela (contradiz ADR 0058 §"Fontes e criação")

**Descrição:** `titlePayload` (`internal/modules/finance/http.go:57-66`) não
aceita `installments`, e `Repository.CreateTitle`
(`internal/modules/finance/repository.go:356-373`) nunca insere em
`finance.installment`. Não existe nenhuma rota de produção para criar
parcela manualmente (a única existente, em `/_dev/finance`, é dev-only e
bloqueada na borda de hml). Resultado: título criado via
`POST /v1/finance/titles` nunca tem parcela, tornando a baixa
(`POST /v1/finance/payments`, que exige `installment_id`) inalcançável para
títulos manuais.

**Critério de aceite:**
1. `POST /v1/finance/titles` aceita campo opcional `installments` (lista de
   `{number, amount_cents, due_date}`); corpo e criação do título e das
   parcelas na mesma transação.
2. Sem `installments` no corpo: criar automaticamente **uma** parcela à
   vista, com `amount_cents` igual ao do título e `due_date` igual ao do
   título (replicando a regra "sem parcela = uma parcela à vista" do ADR).
3. `title.amount` deve ser exatamente a soma de `installment.amount`
   (rejeitar com 400/409 se a soma informada divergir, conforme ADR 0058
   linha 358).
4. Teste automatizado: `POST /v1/finance/titles` sem `installments` →
   `GET .../installments` retorna 1 parcela à vista; com `installments`
   válidas → retorna as parcelas informadas; com soma divergente → erro,
   sem criar título nem parcela.
5. Não alterar o contrato do evento `finance.title.requested` (que já cria
   parcelas corretamente, conforme `docs/adr/0058-...md:346`) — a lacuna é
   só no caminho manual HTTP.

## 4. Dívida de grants `finance:approve_*`

Confirmo que segue valendo como dívida não bloqueante, já registrada em
revisões anteriores (CAIXA-02/FIN-03C): nenhuma migration concede
`finance:approve_payment`, `finance:approve_cash` ou `approve_cash_batch` —
hoje essas permissões só existem via grupo RBAC customizado. Isso é
independente do defeito acima e não bloqueia a correção da criação de
parcela.

## Veredito

**REWORK** (bloqueante para fechar o ciclo completo de smoke de escrita —
não para o que já foi testado). O que já foi verificado nesta rodada segue
válido: abertura/fechamento de caixa, lote e sondas de borda estão OK, sem
403/500, dados sintéticos corretamente prefixados. O que falta é a demanda
do item 3 ao Engenheiro Go; só depois disso o CI/CD pode repetir a baixa
abaixo/acima do teto e o 409 `APPROVAL_REQUIRED`.

Não verifiquei: comportamento do consumidor do evento
`finance.title.requested` (não testado nesta rodada, só lido no ADR);
runtime real da VPS — toda a análise acima é leitura de código em
`origin/main`, sem executar nada no Postgres nem tocar a VPS.
