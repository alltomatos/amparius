# Parecer F1 (reteste) — Contas a receber e prévia de baixa

**Aprovado para publicação em hml, com ressalvas P3 não bloqueantes.** Revisão da árvore de trabalho sobre `a0e7d04`, em 14/12/2026, sem commit/push, para `o5ppkBDr` (#266), `RPCMfg80` (#267) e `0hjGqaPj` (#268). Referências: [RF-020 do PRD](../prd/PRD.md#6-requisitos-funcionais-recorte), [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md#13-critérios-de-aceite) (UI-04, AC-01..AC-06, AC-29, AC-30, AC-35) e [contrato de títulos e pagamentos](../contracts/finance-titles-payments-v1.md).

Não há P1 nem P2 aberto. Os dois P2 do parecer anterior (`f1-contas-a-receber-parecer-2026-12-14.md`) estão fechados com código e prova. Sem migração nova; DER inalterado.

## Fechamento dos P2 anteriores

1. **P2 · Escopo por CNPJ e dados em cache após recusa — fechado.**
   - Listas: `TitlesTable.jsx:158-159` oculta linhas quando `status === 403` e nega `showRows` em erro; `:265` oculta a paginação. `receivables.test.jsx:41` cobre as duas direções (a receber e a pagar) com leitura válida seguida de 403 na revalidação: alerta visível, link e paginação ausentes.
   - Detalhe: `TitleDetail.jsx:78,104,175-177` passa a tratar 403 da prévia como recusa e esconde o detalhe; `title-detail.test.jsx:323` prova alerta, sem tabela e sem diálogo.
   - Paginação AR: a sonda local temporária (removida ao fim) confirmou que falha 500 na página seguinte preserva a primeira página e que "Tentar novamente" repete o cursor `page2` (`[null, "page2", "page2"]`); 403 na página seguinte oculta a primeira página e o botão "Carregar mais".

2. **P2 · Quitação sem composição antes de confirmar — fechado.**
   - Backend: rota `GET /v1/finance/titles/{id}/installments/{installmentId}/settlement-preview` com `finance:read` (`production_http.go:81`), handler (`settlement_http.go:66-149`), repositório (`settlement_repository.go:207`) reutilizando `resolveChargeRule` e a mesma fórmula de `SettleInstallment`. Leitura pura, escopo por CNPJ via `requireInstallmentScope`, 400/403/404/409/503 e quitação total sem `payment_amount_cents` (retorna `payment_amount_cents == total_due_cents`). Contrato atualizado em `docs/contracts/finance-titles-payments-v1.md:226-259`.
   - Invariante prévia == baixa real: `settlement_preview_integration_test.go:33` prova com regra vencida, multa+juros, um dia após o vencimento, desconto no vencimento e antes do vencimento; confere que nada é gravado (saldo, `payment` e `settlement` intactos), isolamento por tenant e escopo restrito (404). `:217` prova a borda HTTP (400, 403, 404, 409 de sobrepagamento, 200 sem `id`/`payment_id`, desconto 19000 e composição persistida igual à prévia).
   - Dia civil do vencimento: `settlement.go:130-133,162-164` normaliza `due_date` DATE em UTC e a data civil de pagamento em America/Sao_Paulo; `days_late = 0` no vencimento e um dia após o vencimento em UTC continua no dia civil correto. `settlement_test.go:197` cobre antes/vencimento/um dia depois; `:227` cobre a quitação total (desconto, multa+juros, sem regra, desconto integral 100%). Vale para baixa real, AP e prévia porque compartilham `ComputeSettlement`/`computeSettlement`.
   - UI: `SettlementDialog.jsx:21-67,84-96,152-205` consulta a prévia oficial antes de confirmar, mostra principal, multa, juros, desconto, total, dias de atraso/carência e regra; invalida prévia ao mudar tipo, valor ou data; bloqueia confirmação em erro, total zero e valor parcial inválido; envia `amount_cents` e `paid_at` idênticos aos da prévia. `title-detail.test.jsx:239,271,281,293` provam desconto/multa+juros, status 400/404/409/503/500/0, desconto de 100% e baixa parcial com prévia atual. O histórico em `TitleDetail.jsx:246-258` mostra juros pagos, multa paga e desconto aplicado por linha (Q7), e `settled` invalida detalhe e lista.

## Achados e ressalvas (P3, não bloqueiam a F1)

- **P3 · Testes de regressão incompletos.** O botão "Carregar mais" não tem teste versionado para a falha transitória da próxima página nem para repetição do mesmo cursor; a prova acima foi sonda local descartável. Também, ao trocar o título padrão de `title-detail.test.jsx` de `receivable` para `payable`, os fluxos de aprovação, repetição de POST incerto, caixa e offline passaram a exercitar só o caminho a pagar; adicionar casos com prévia AR (`title-detail.test.jsx:17-25,281-330`).
- **P3 · 404/409 da prévia.** `SettlementDialog.jsx:197-200` escolhe a mensagem só pelo HTTP status: um 409 por parcela já quitada concorrentemente exibe o texto de sobrepagamento ("valor pode exceder...") e não atualiza o saldo até fechar o diálogo; um 404 de escopo (o contrato usa 404 para parcela fora do CNPJ) mostra o erro no diálogo mas mantém o detalhe em cache visível, pois só 403 oculta o detalhe. Refinar o tratamento e refrescar as parcelas no 409.
- **P3 · Traduções (herdada do parecer anterior).** As chaves novas seguem só em `pt-BR`; `es-419` não tem chaves financeiras e `i18n.js:17` cai no português. UI-09 do ADR continua aberta.
- **P3 · Guia v2.** `docs/userguide/erp-financeiro-contas-a-receber.md` (v2) já explica composição, desconto, total zero e conferência pós-baixa, mas ainda não descreve o que fazer quando surge pedido de aprovação (resíduo do P3 anterior).
- **P3 · Prévia só na tela a receber.** `TitleDetail.jsx:267` liga a prévia apenas quando `direction === "receivable"`; a aba a pagar continua sem a composição da UI-04, embora o endpoint aceite as duas direções. Fora dos critérios desta F1 de AR; registrar cartão próprio se for incorporar AP.

Decisões do Líder não reabertas: filtro por cliente na lista de AR (`wdZZhU5U`), desconto de 100% como limite documentado (prévia mostra zero e POST exige valor positivo) e publicação somente após este parecer.

## Evidência local

```text
Árvore: sobre a0e7d04, 27 arquivos modificados + novos sem commit; docs/qa parecer anterior preservado.
Sem migração nova; nenhum arquivo em migrations/.

go build ./...                                   exit 0
go vet ./internal/modules/finance/...            exit 0

Postgres 16 descartável próprio (postgres:16-alpine, porta 55440, removido ao fim):
  goose up até migration 75; amparius_app com rolsuper=f, rolbypassrls=f (conferido em pg_roles).

AMPA_TEST_POSTGRES_DSN=... AMPA_TEST_POSTGRES_ADMIN_DSN=... go test ./internal/modules/finance/... -count=1 -p 1
ok  github.com/alltomatos/amparius/internal/modules/finance  48.634s

go test ./internal/modules/finance -count=1 -run 'TestPreviewInstallmentSettlement|TestSettleInstallment_FIN03B' -v
PASS TestSettleInstallment_FIN03B (0.79s)
PASS TestPreviewInstallmentSettlementPostgres (1.04s) — 5 casos
PASS TestPreviewInstallmentSettlementHTTP (0.88s)
ok  github.com/alltomatos/amparius/internal/modules/finance  3.035s

go test ./internal/modules/finance/... -count=1 -run '^TestCompute' -v
PASS — inclui TestComputeSettlement_DiaCivilDoVencimento (antes/vencimento/um dia depois)
      e TestComputeFullSettlement (desconto, multa+juros, sem regra, desconto integral).

npm test -- --maxWorkers=2  (web/staging/app)
70 Node passaram; Vitest 371 passaram, 371/371, 35/35 arquivos.
Nota: uma primeira execução concorrendo com build e Go estourou HookTimeoutError de 10 s no
import dinâmico em tests/title-detail.test.jsx:37; repetição isolada e suíte limpa passaram 371/371
(mesmo flake de ambiente já registrado no parecer anterior, não regressão da fatia).

node --test web/staging/client-api.test.mjs
66 passaram, 0 falharam.

npm run build
Gate de bundle: OK. entry app-FCHZX6GX.js / app-0d50386027cf.css.
Financeiro 84,9 KB gzip / teto 90,0 KB; CSS 9,0 KB / teto 11,0 KB.

npm run help:check
HELP_OK: 35 páginas, índice 4461 bytes gzip, desktop validado pelo manifesto.

Sonda local temporária (jsdom, removida ao fim):
next page 500 preserva primeira página e repete cursor page2; next page 403 oculta linhas e paginação.
```

## Pendências de hml (após publicação desta fatia)

- Publicar API + web juntos (arquivos ainda sem commit), agenda/help índice 39 e guia v2.
- Navegador autenticado, com escopo por CNPJ restrito e global: lista AR (filtros de situação e vencimento, "Carregar mais", 403 ocultando linhas/paginação e 403 ocultando detalhe), leitura sem `finance:write`, criação à vista/parcelada e aviso de duplicata com direção `receivable`.
- Detalhe AR: composição oficial com e sem regra (desconto, multa e juros), bloqueio de sobrepagamento e total zero, quitação total e baixa parcial confirmando `amount_cents`/`paid_at` da prévia, saldo e histórico (juros/multa/desconto por linha) após a baixa, erro 503 e repetição após falha incerta.
- Ajuda por clique nas telas/lista/detalhe e pelo F1; conferir também ausência de erros JS/CSP e navegação por teclado (UI-08).

Nesta revisão não houve commit, push nem publicação. O parecer novo está sem commit, como pedido.
