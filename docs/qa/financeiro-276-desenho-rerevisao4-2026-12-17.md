# Quarta re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Devolvido ao Arquiteto. Dados/Go ainda bloqueado.** Base `b6a4a60` com oito documentos da proposta no working tree. O escopo online/lote e a decisão de adiar a aprovação offline são coerentes. A guarda de banco e a ativação ainda não garantem esse escopo em todos os caminhos. [Parecer anterior](financeiro-276-desenho-rerevisao3-2026-12-17.md) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md)

## P1 — Aplicar o bloqueio offline a todo pedido de sessão

O D5.1 rejeita criação offline na API e bloqueia no pseudocódigo os três casos de `closed_by` de um pedido legado. Isso corrige a liberação anterior pelo UUID diferente do decisor. **A inspeção de estado e vínculo, porém, está condicionada a `performed_by IS NULL`.** Para um `cash_close` já preenchido, a regra geral só compara os atores e não exige que a sessão ainda esteja aberta, com o pedido pendente e vinculado. A declaração “offline legado e novo sempre bloqueado” precisa valer também para essa linha. O preenchimento na criação prova a origem da tentativa; o contrato de decisão também depende do estado no momento da decisão. Hoje, `applyCashCloseDecision` aceita vincular uma sessão fechada sob condições próprias e retorna antes das checagens da sessão quando a decisão é rejeição. Portanto, essa função não substitui a guarda que o ADR promete para toda decisão. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L235) · [Decisão atual](../../internal/modules/finance/approval_repository.go#L654) · [Aplicação atual da decisão](../../internal/modules/finance/approval_repository.go#L744)

**Aceite antes de Dados/Go.** Aplicar a todos os `cash_close` a mesma condição de decisão online: sessão exatamente `open`, `requires_approval`, pedido atual confirmado por tenant, empresa, tipo de sujeito e ID, e autoria online compatível com o fechamento. Proteger essa checagem e a decisão da alteração concorrente do vínculo. Validar a integridade do snapshot pelo pedido vinculado e declarar a política se os valores mudarem entre pedido, decisão e conclusão. Na conclusão, preservar a comparação de esperado/contado/diferença com o pedido aprovado, pois os totais finais não são persistidos na sessão aberta. Para estado fechado ou indeterminado, bloquear mesmo com `performed_by` preenchido. Incluir testes de aprovação e rejeição, pedido substituído, vínculo/snapshot divergente, sessão fechada com `performed_by` preenchido, sucessos online/lote e isolamento entre CNPJs/tenants. [Fechamento online](../../internal/modules/finance/cash_session.go#L586) · [Validação do snapshot na conclusão](../../internal/modules/finance/cash_session.go#L638)

**Contratos e rollout.** A busca por `CASH_CLOSE_PERFORMER_UNKNOWN` encontrou somente notas de retirada nos documentos vigentes. Precisam de alinhamento o código para `closed_by` igual ao decisor (D5.1 usa `SELF_APPROVAL_NOT_ALLOWED`, com `actionable=true`, enquanto o escopo da fatia prevê bloqueio offline para todos) e a forma do replay pendente. O contrato de Aprovações descreve replay com o pedido e `actionable=false`; o D5.1 diz que aplica o mesmo código HTTP da criação/decisão. Fixar status HTTP, enum, precedência e comportamento de GET/lista/replay. Para ativação, o D5.1 põe o binário novo em todas as réplicas antes da migration, mas também afirma que são unidade sem estágio intermediário. O binário que lê/escreve colunas novas precisa de schema disponível ou de compatibilidade explícita. Especificar uma expansão aditiva, implantação de binário compatível e ativação do bloqueio após convergência, ou uma janela controlada, com caminho de reversão definido e sem reduzir a proteção já ativada. [Rollout](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L354) · [Replay e códigos](../contracts/finance-approvals-v1.md#L84) · [Enum do estado](../contracts/finance-approvals-v1.md#L175) · [AC-276-09](../design/financeiro-276-caixa-tolerancia-aprovacao-segregada.md#L367)

## P2 — Matriz, RBAC e manutenção

1. **P2.2, reuso parcialmente fechado.** Correções confirmadas: sessão com pedido aprovado devolve 409 e exige conclusão explícita com `approval_id`; reuso por snapshot antes da política é mudança proposta; aprovação do lote fecha e só rejeição o devolve a rascunho; retomada de pedido legado pode carregar o par de política nulo. Restam dois pontos. O D4.1 ainda chama novo close de lote já fechado de “replay do fechamento”; hoje `CloseCashBatch` recusa estado diferente de `draft`, inclusive `closed`, então o cliente deve reconsultar após resposta incerta. Na sessão, o D4.1 preserva nominalmente duas chaves, mas coloca a segunda no criador/reutilizador e identifica apenas `POST /approvals`. O close também usa a chave do pedido no helper, que hoje é chamado no caminho de criação. Fixar validação da chave de pedido **antes de retornar por reuso de snapshot ou fechar abaixo do limite**, para não mascarar conflito com corpo divergente após a reordenação. Preservar o `approval_id` de pedido rejeitado para consulta de desfecho. Provar mesma chave/corpo divergente com snapshot já existente e novo close de lote após aprovação. [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L471) · [Chave do pedido de sessão](../../internal/modules/finance/cash_session.go#L759) · [Estados do close de lote](../../internal/modules/finance/cash_batch.go#L1018) · [Contrato vigente](../contracts/finance-cash-sessions-v2.md#L132)
2. **P2.3, escopo de descoberta ainda incompleto.** A junção por tenant e grupo, exclusão de `own`, e checagem por empresa alvo avançaram. `COALESCE(gp.company_id,ug.company_id)` só projeta a empresa; não prova que as duas empresas não nulas da **mesma linha** são compatíveis. O caso faltante é vínculo em A no mesmo grupo que concede esta ação só em B. A consulta sem alvo precisa exigir empresa igual ou pelo menos um lado global. Isso evita um falso “tem a ação” antes da etapa de visibilidade; a etapa final continua sem conceder a escrita se não houver grant efetivo. Provar o mesmo grupo com A×B, um lado global, ambos globais e `own` isolado. [D5.2](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L669) · [Resolver de empresa](../../internal/modules/identity/permissions.go#L33) · [Descoberta atual](../../internal/modules/identity/permissions.go#L146)
3. **P2.5, contrato ainda divergente.** O adendo admite 200 sem alteração para `valid_to` idêntico com versão vencida, mas antes ordena `VERSION_CONFLICT` para versão divergente, e ADR/desenho não trazem a exceção. Também há divergência entre `null` como representação no corpo do PATCH no ADR e proibição de usá-lo para reabrir no adendo. Fixar uma tabela única de campo omitido, nulo explícito com linha aberta/encerrada, data igual, data que encurta e data que estende, com versão válida/obsoleta. A recuperação pela coleção é uma boa escolha, mas o alegado filtro de intervalo carece de nomes e semântica; o GET só especifica `on_date` pontual. Ou documentar o intervalo e sua combinação com `effective`, ou usar a data `valid_from` conhecida da linha na consulta `on_date` e conferir por ID ou dados da regra. Testar criação futura, encerramento retroativo, resposta incerta e no-op concorrente. [D5.3](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L810) · [GET](../contracts/finance-cash-sessions-v2.md#L488) · [PATCH e recuperação](../contracts/finance-cash-sessions-v2.md#L582)
4. **P2.1 e P2.4 mantidos.** Relay real, verificação de autoria e proteção de `closed_by` são dependências declaradas de fatias futuras. A nova regra de tolerâncias mantém RLS por tenant, escopo de empresa no Go, constraints compostas, EXCLUDE e REVOKE do UPDATE amplo antes do GRANT por coluna. A proteção futura de `closed_by` precisa comprovar a origem da primeira gravação além de impedir reatribuição.

## P3 — Consistência documental

O ADR 0058 mantém a emenda aditiva. O desenho usa `{items,effective}` e o DER registra os snapshots. Acrescentar a ressalva de suspensão temporária da aprovação offline junto à jornada histórica do ADR 0058 e fechar a matriz de códigos do AC-276-09 conforme o P1. A inspeção do working tree não registrou diff Go ou web. [ADR 0058, Caixa](../adr/0058-financeiro-ap-ar-caixa-fluxo-plano.md#L398) · [DER](../data/DER.md#L578)

## Evidência local

PostgreSQL 16.16 descartável, migração até 0083. O papel de teste não era superusuário nem tinha bypass de RLS. A consulta de catálogo confirma que `closed_by` ainda admite UPDATE na base, coerente com a limitação documentada. A suíte existente passa e ainda cobre a aprovação do estado offline semeado, comportamento que a restrição proposta deve substituir com provas negativas. Implementação da #276, relay real e HML seguem pendentes.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT rolname,rolsuper,rolbypassrls,has_column_privilege(rolname,'finance.cash_session','closed_by','UPDATE') FROM pg_roles WHERE rolname='amparius_app';
amparius_app|f|f|t
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.18s)
--- PASS: TestApproval_FIN03C (0.87s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.60s)
--- PASS: TestCashBatch_CAIXA02 (2.15s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.88s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  4.900s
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

**Próximo despacho.** Fixar a guarda de decisão e o rollout, depois alinhar replay, interseção RBAC e contrato de recuperação. Somente este parecer foi acrescentado, sem código, migration, commit, push ou deploy.
