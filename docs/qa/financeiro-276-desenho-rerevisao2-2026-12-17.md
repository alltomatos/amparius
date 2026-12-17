# Segunda re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Devolvido ao Arquiteto. Implementação ainda bloqueada.** Base `b6a4a60` e oito documentos da proposta no working tree. A autoria dos pedidos novos está definida por jornada, mas a transição dos pedidos legados ainda pode travar decisões online legítimas e aceitar autoria offline não comprovada. A política de reuso também conserva comportamentos divergentes entre os documentos. [Parecer anterior](financeiro-276-desenho-rerevisao-2026-12-17.md) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md)

## P1 — Transição append-only e autoria legada

**Parcial.** `performed_by = requested_by` para sessão online e lote, e o uso de `closed_by` para sessão offline, estão coerentes quanto à origem pretendida. Os contratos já registram `409 CASH_CLOSE_PERFORMER_UNKNOWN` na criação e a extensão de `SELF_APPROVAL_NOT_ALLOWED` na decisão. Entretanto, o D5.1 manda consultar `closed_by` para **todo** `cash_close` legado sem `performed_by`. Na jornada online, a sessão permanece aberta enquanto se aguarda a decisão e só recebe `closed_by` no fechamento definitivo. A regra proposta bloquearia inclusive o aprovador independente nesse caso. Na jornada offline, o lookup de uma coluna com UUID confirma quem está registrado, mas o contrato do relay admite que não existe validação que ligue o ator à sessão e ao usuário interno do tenant. O D5.1 trata esse campo como confiável sem exigir procedência nem imutabilidade. A migration 0040 ainda concede UPDATE na coluna ao papel da aplicação. O AC-276-09 também conserva a afirmação anterior de que o legado fica coberto apenas pela regra do solicitante. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L141) · [Fechamento online](../../internal/modules/finance/cash_session.go#L586) · [Persistência do fechamento](../../internal/modules/finance/cash_session.go#L704) · [Grants](../../migrations/0040_finance_cash_session_close.sql#L41) · [Contrato relay](../contracts/relay-sync-v1.md#L100) · [AC-276-09](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L306)

**Aceite antes do Go.** Definir como o banco distingue pedido online legado autenticado e vinculado ao snapshot da sessão aberta, pedido offline legado com autoria verificada e caso indeterminado. Para online comprovado, preservar a segregação do solicitante e permitir o terceiro autorizado. Para offline, comparar também o autor a partir de fonte verificável e estável, com vínculo tenant/empresa/sessão/pedido; se a procedência for insuficiente, bloquear até tratamento auditado. Aplicar a mesma exigência na criação de novos pedidos offline e quando houver replay de pedido legado ainda pendente. A migração pode adicionar coluna anulável sem tocar linhas antigas, mas deve definir proteção obrigatória para novos INSERTs de caixa e convivência entre binários durante o rollout. Um CHECK `NOT VALID` preserva as linhas preexistentes e pode limitar escritas novas; a regra de decisão do legado precisa de proteção própria. Definir se a falta de autoria na decisão usa código próprio ou o 403 estabelecido, alinhando o motivo exposto e o estado `actionable`. Testar migração sobre dados decididos e pendentes, online e offline, autor distinto do solicitante, terceiros elegíveis, autoria ausente e autoria preenchida sem comprovação, preservando pedidos e auditoria. [Append-only](../../migrations/0060_finance_payment_threshold_approval.sql#L109) · [Decisão e atualização da sessão](../../internal/modules/finance/approval_repository.go#L654) · [Contrato de Aprovações](../contracts/finance-approvals-v1.md#L246)

## P2 — Revisão dos cinco achados

1. **Offline — fechado como delimitação documental.** ADR e contratos de relay explicitam a ausência de vínculo verificado, cache versionado, campos da política e ingestão HTTP. O encaminhamento sem cache ficou como intenção. A prova de estado persistido em Go pode seguir sem rede quando o P1 estiver fechado para autoria indeterminada. A prova ponta a ponta fica para a fatia de relay e continua como dependência de homologação do fluxo offline. [D4.2](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L318) · [Operações](../contracts/relay-operations-v1.md#L67) · [Ingestão](../contracts/relay-saas-sync-http-v1.md#L77)
2. **Replay — ainda bloqueante.** D4.1 e o adendo antecipam a busca apenas de pedido **pendente** e falam em mesma chave. O contrato de sessão vigente e o código selecionam o mesmo snapshot também para aprovado ou rejeitado, inclusive sob nova chave. O novo texto abre brecha para reavaliar esses dois estados e fechar direto após o limite subir. O lote rejeita novo close em `pending_approval` antes de avaliar tolerância, tem `expected_version` e decisão separada; pedir busca de pedido pendente para sessão/lote com a mesma regra altera esse contrato. Fixar a matriz por jornada: replay de close concluído, mesmo snapshot pendente/aprovado/rejeitado, novo snapshot, chave reaproveitada com conteúdo divergente e lote pendente após alteração da regra. Fechar no DER/contrato a persistência dos dois campos no pedido e no fechamento, inclusive lote concluído via decisão, o local dos campos no 409 e a representação dos dois valores sem snapshot legado. O DER ainda deixa os campos condicionados a “quando definido”. [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L289) · [Contrato vigente](../contracts/finance-cash-sessions-v2.md#L132) · [Busca por snapshot](../../internal/modules/finance/cash_session.go#L785) · [Máquina do lote](../../internal/modules/finance/cash_batch.go#L1004) · [DER](../data/DER.md#L578)
3. **RBAC — parcialmente fechado.** As primitivas por alvo e por tenant existem, e o desenho agora exige verificar visibilidade dos dois IDs antes de divergência. Ainda falta definir como a aplicação verifica “ausência da ação” antes de resolver o alvo: `AllowsEffectiveWithoutCompany` só encontra grants globais, e `ListEffectivePermissions` filtra a empresa recebida. Documentar o mecanismo de descoberta ou a ordem final, sem voltar a exigir grant na empresa ativa. A exceção do GET precisa omitir a checagem do grant **de configuração** no passo 3, pois o D5.2 hoje exclui apenas o passo 1 e o adendo promete GET independente de configurar. Provar leitura sem configuração, B autorizada com A ativa e opacidade de cada ID. [D5.2](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L366) · [Autorizadores](../../internal/platform/auth/effective_permission.go#L130) · [Listagem de grants](../../internal/modules/identity/permissions.go#L191)
4. **RLS e grants — fechado para tolerâncias no desenho.** D1 e D4.3 alinham RLS por tenant, filtros de empresa no Go, FKs compostas, coerência ponto×empresa, exclusão inclusiva e sequência de REVOKE/GRANT por coluna. Validar no PostgreSQL da implementação a reserva da sentinela e a preservação do vínculo do ponto; a migration da #276 segue pendente. [D1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L28) · [D4.3](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L419)
5. **Schema de manutenção — ainda divergente.** D5.3 diz que a prévia retorna formato diferente da listagem, mas GET no adendo e AC-276-11 dizem que `scope` acrescenta a prévia à resposta de listagem. Fixar um envelope, com quais filtros atingem a lista, qual data é usada quando a consulta não envia `on_date` e como apresentar filtros de ponto quando a prévia usa fallback. POST/PATCH ainda carecem da forma explícita de item, incluindo o 200 de PATCH. Definir no contrato o no-op sem bump de versão nem auditoria, em que ordem se valida `expected_version`, o tratamento de linha sem fim no PATCH e a recuperação após resposta incerta. Auditoria transacional e rollback já constam no AC-276-10. [D5.3](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L459) · [GET/POST/PATCH](../contracts/finance-cash-sessions-v2.md#L479) · [ACs de API](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L319)

## P3 — Consistência editorial

- A referência de vigência futura no ADR 0058 é aditiva. O contrato de Aprovações já inclui a recusa por autor e o desenho exige provas positivas e negativas da allowlist. Manter a ajuda e o i18n pt-BR planejados. Ajustar nota do `cash_close` em Relay Operations para depois da tabela, pois o bloco de citação interrompe as linhas dos demais tipos. Corrigir no ADR 0068 a contagem de quatro pendências e o status de revisão depois de alinhar os ACs. [ADR 0058](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md#L403) · [Caddy no desenho](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L246) · [Tabela do relay](../contracts/relay-operations-v1.md#L59)
- O diff versionado desta rodada contém apenas documentos. Os ADR/desenho novos seguem não rastreados. A mudança de reuso de pedido de Caixa da rodada anterior já integra a base, em commits próprios; ela preserva a prioridade de aprovado, pendente e rejeitado e não implementa a #276.

## Evidências locais

PostgreSQL 16.16 descartável, até migration 0083, usando `amparius_app` sem superusuário nem bypass de RLS. Os testes comprovam regressões da base, incluindo o estado offline semeado. As proteções propostas, ingestão relay e HML permanecem sem prova nesta rodada.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT rolname,rolsuper,rolbypassrls FROM pg_roles WHERE rolname='amparius_app';
amparius_app|f|f
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.17s)
--- PASS: TestApproval_FIN03C (0.87s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.58s)
--- PASS: TestCashBatch_CAIXA02 (2.32s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.91s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  5.109s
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

**Próximo despacho.** Resolver o P1 e fechar os itens P2.2, P2.3 e P2.5 nos documentos e ACs antes de iniciar Dados/Go. Esta rodada acrescentou somente o parecer, sem alterações de código, commit, push ou deploy.
