# Terceira re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Devolvido ao Arquiteto. Implementação ainda bloqueada.** Base `b6a4a60` e oito documentos da proposta no working tree. A classificação corrige o bloqueio indevido do pendente online normal, mas o offline ainda pode prosseguir com autoria sem procedência. A matriz de replay e o contrato de manutenção também precisam de ajustes antes do Go. [Parecer anterior](financeiro-276-desenho-rerevisao2-2026-12-17.md) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md)

## P1 — A decisão offline ainda aceita autoria indeterminada

- **Online legado, corrigido no caso normal.** A sessão online espera aprovação em `open`; o teste novo deve provar que um terceiro elegível pode decidir com `closed_by=NULL`. O pseudocódigo admite qualquer estado diferente de `closed` e usa só o estado atual para determinar a jornada. Exigir evidência de pedido online válido para a sessão aberta, com vínculo e snapshot consistentes, e especificar tratamento de pedidos históricos duplicados ou desvinculados. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L230) · [Transição da sessão](../../internal/modules/finance/cash_session.go#L586) · [Conferência do pedido](../../internal/modules/finance/approval_repository.go#L744)
- **Offline legado e novo, aberto.** No ramo `closed`, o pseudocódigo bloqueia UUID ausente e igualdade com o decisor, mas deixa passar um UUID diferente mesmo sem procedência. A mesma insuficiência permanece na criação e no replay pendente, que só verificam ausência de `closed_by`. O ADR reconhece que a coluna pode ser reescrita e que o relay ainda não comprova o vínculo do ator. A consulta em PostgreSQL 16.16 confirmou `has_column_privilege('amparius_app','finance.cash_session','closed_by','UPDATE') = true` na base migrada até 0083. **A terceira revisão não exige REVOKE, restrição de transição ou evidência de autoria imutável para `closed_by`.** O REVOKE descrito no D4.3 é de outra tabela, `cash_tolerance`. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L220) · [Grant 0040](../../migrations/0040_finance_cash_session_close.sql#L41) · [Limitação do relay](../contracts/relay-sync-v1.md#L100)
- **Aceite da transição.** UUID preenchido sem procedência verificada deve ser tratado como indeterminado e não habilitar decisão. Definir fonte verificável e proteção contra reatribuição após o fechamento, preservando a gravação legítima na transição online. Isso pode ser feito com autoria verificada registrada em estrutura imutável ou com restrição de escrita e transição que preserve a origem. Aplicar o mesmo critério na criação, no replay pendente e na decisão. Manter `403 CASH_CLOSE_AUTHOR_INDETERMINATE` distinto de autoaprovação e especificar o código de replay no contrato de criação. A coluna anulável e a troca atômica de função preservam dados e tornam a proposta de rollout plausível. Falta prever a resposta de binário antigo que desconhece o novo erro ou fixar a ordem de ativação compatível. Provar migração sem reescrever pedidos, autoria verificada versus UUID sem procedência, tentativa de reatribuição após fechamento, autor/solicitante recusados, terceiro autorizado aceito, e coexistência dos binários abrangida pelo rollout. A prova real do relay pode ficar para a fatia própria se o Go ficar explicitamente limitado a autoria que já possa ser comprovada. [Rollout e aceite](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L280) · [Criação e replay](../contracts/finance-approvals-v1.md#L60) · [Códigos de decisão](../contracts/finance-approvals-v1.md#L260)

## P2 — Conferência da matriz e dos contratos

1. **P2.2, replay ainda divergente.** Correta a prioridade de sessão **aprovado → pendente → rejeitado** do seletor atual, e é adequado mover o reuso do snapshot para antes da política vigente. Essa inversão é uma mudança proposta, pois hoje o cálculo ocorre primeiro. D4.1 diz que encontrar pedido aprovado fecha direto, mas o contrato vigente e o código devolvem 409 com o pedido e exigem uma conclusão explícita com `approval_id`. Preservar essa retomada ou registrar a mudança de contrato. Cobrir reutilização da chave de um pedido anterior com corpo divergente: o lookup inicial da sessão procura só `close_idempotency_key` de fechamento persistido, e a verificação da chave do pedido hoje está no criador/reutilizador do pedido. A nova ordem precisa preservar as duas checagens. No lote, o bloqueio de close em `pending_approval` e a exigência de versão em rascunho estão corretos. Corrigir a transição: **aprovação fecha o lote; apenas rejeição volta a `draft`**. A chave interna `(id, version)` de criação de pedido não é garantia de replay HTTP do lote após transição. A persistência do par `tolerance_applied_*` ganhou destino, mas “sempre preenchido” conflita com a retomada de um pedido legado sem snapshot. Nesse caso, definir explicitamente ambos os valores como nulos, inclusive no fechamento concluído após a migração, e representar o 200 pelo item e o 409 pelo envelope com `approval_id`. [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L371) · [Close de sessão](../../internal/modules/finance/cash_session.go#L496) · [Busca e chave do pedido](../../internal/modules/finance/cash_session.go#L757) · [Decisão do lote](../../internal/modules/finance/cash_batch.go#L1397) · [Adendo](../contracts/finance-cash-sessions-v2.md#L601)
2. **P2.3, mecanismo concreto com um ajuste de escopo.** O padrão `hasAnyEffectivePermission` existe e um filtro por ação resolve a descoberta antes do alvo. O GET omite corretamente as duas verificações de configuração. A consulta de descoberta com empresa nula deixa de aplicar os filtros de empresa; se usada só com o filtro módulo/ação, considera também vínculo em A e concessão em B incompatíveis entre si, ou `own` que o autorizador não admite. Exigir na descoberta a interseção válida entre vínculo e grant, no escopo de registro suportado. A checagem por alvo continua sendo a autorização efetiva. Provar ausência real de ação, vínculo e grant em empresas diferentes, grant em B com A ativa e GET sem permissão de configuração. [D5.2](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L508) · [Consulta existente](../../internal/modules/identity/permissions.go#L146) · [Autorizador por empresa](../../internal/platform/auth/effective_permission.go#L138)
3. **P2.5, envelope e escritas quase fechados.** `{items,effective}`, filtros e fallback, POST 201/PATCH 200 com item completo, ordem de autorização → versão → validação e no-op com versão intacta estão definidos. Falta decidir o efeito de `valid_to:null` explícito sobre uma linha com fim, distinguindo-o de campo omitido e de tentativa de estender vigência. A recuperação de resposta incerta sugere GET por ID, mas só está contratada a listagem e o filtro de data default só mostra regras vigentes hoje. Definir recuperação verificável de regra futura e de regra recém-encerrada, pela coleção com os filtros documentados ou por rota explicitamente contratada. Cobrir no-op com versão vencida, resposta perdida e substituição futura em testes de contrato. [D5.3](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L614) · [GET e PATCH](../contracts/finance-cash-sessions-v2.md#L488)
4. **P2.1 e P2.4 mantidos.** A limitação do relay está explícita. RLS por tenant, filtro por empresa no Go, FKs compostas, exclusão por nível e REVOKE do UPDATE amplo de tolerância antes de GRANT por coluna estão definidos. A futura migration e o fluxo real do relay permanecem pendentes.

## P3 — Consistência e escopo

- ADR 0058 mantém a referência aditiva. A nota do relay está depois da tabela. O DER registra os destinos dos snapshots, e AC-276-11 usa o envelope novo. Corrigir o resumo das quatro decisões do desenho, que ainda usa os nomes antigos da prévia, junto com AC-276-09 e a tabela de erros de Aprovações ao fechar o P1.
- O diff rastreado contém seis documentos. ADR 0068 e o desenho seguem novos no working tree. A inspeção não encontrou alteração de Go ou web nesta rodada. O parecer é a única adição produzida nesta revisão.

## Evidência local

PostgreSQL 16.16 descartável, migrações da base até 0083. A consulta de catálogo comprova o privilégio efetivo sem alterar a coluna. Os testes exercitam a base; o DAO/trigger novos e a sincronização real da #276 ainda não foram implementados ou homologados.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT rolname,rolsuper,rolbypassrls,has_column_privilege(rolname,'finance.cash_session','closed_by','UPDATE') FROM pg_roles WHERE rolname='amparius_app';
amparius_app|f|f|t
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.17s)
--- PASS: TestApproval_FIN03C (0.81s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.62s)
--- PASS: TestCashBatch_CAIXA02 (2.22s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.88s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  4.945s
> go build ./...
go build ./... OK
> node --test --test-reporter=dot web/control-plane/tests/caddy-finance-allowlist.test.mjs
....................
....................
....................
....................
..
> node scripts/help/build.mjs --check
HELP_OK: 41 páginas, índice 5321 bytes gzip, desktop validado pelo manifesto.
> git -c core.safecrlf=false diff --check
```

**Próximo despacho.** Fechar a origem e a proteção da autoria offline e alinhar as transições e os contratos acima antes de Dados/Go. Sem código, migration, commit, push ou deploy.
