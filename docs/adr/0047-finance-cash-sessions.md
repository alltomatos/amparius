# ADR 0047 — Sessões de caixa e conciliação

Decisão da #99 (FIN-02A, parte 1), aprovada em 27/11/2026.

A sessão pertence ao tenant e ao usuário que a abriu. Um índice parcial
garante uma sessão aberta por usuário. A baixa pode referenciar uma sessão
do mesmo tenant. Os movimentos e as baixas são registros append-only.

Fechamento, movimentos e baixas vinculadas coordenam o acesso à mesma linha
da sessão em PostgreSQL. O fechamento registra a contagem informada, o
esperado, a diferença e o usuário responsável. O esperado inclui somente
baixas em dinheiro, além do fundo de abertura e dos movimentos. A diferença
pode ser positiva ou negativa e não gera ajuste financeiro.

Após a confirmação no PostgreSQL, cada novo fechamento com diferença gera um log estruturado e incrementa um contador Prometheus sem rótulos.

As chaves de idempotência são separadas por tenant e operação. A abertura
e o fechamento registram chaves distintas na sessão. O fechamento guarda
também a nota informada para auditoria e comparação em replays. O papel da
aplicação recebe UPDATE apenas sobre as colunas usadas no fechamento.

O contrato online está em [finance-cash-sessions-v1.md](../contracts/finance-cash-sessions-v1.md).
OFX/CNAB e papéis específicos pertencem a outras fatias; operação offline
(exceto o caixa do ADR 0058 §11) e interface da Loja 04 também. A tolerância de
caixa está definida no [ADR 0058](0058-financeiro-ap-ar-caixa-fluxo-plano.md) §6.1.

## Emenda — tolerância de caixa (ADR 0058, 04/12/2026)

A política de tolerância deixou de estar fora desta fatia. O
[ADR 0058](0058-financeiro-ap-ar-caixa-fluxo-plano.md) §6.1 define
`finance.cash_tolerance` por tenant: diferença dentro do limite fecha como
hoje; acima do limite, o fechamento exige justificativa e aprovação, a sessão
continua aberta até a decisão (online; no relay, fecha localmente e sobe
pendente de aprovação) e a diferença não vira ajuste financeiro. O
contrato de sessões passará a **v2** (close com `approval_id` e 409 de
tolerância), entregável de FIN-03A; o v1 permanece o vigente até a revisão
explícita do contrato.
