# Quinta re-revisão — #276 · Tolerância de caixa e aprovação segregada

**Devolvido ao Arquiteto. Dados/Go ainda bloqueado.** Base `b6a4a60`, conferida com os oito documentos da proposta no working tree. A quinta revisão alinhou a intenção do bloqueio offline, a volta do lote apenas após rejeição, a descoberta RBAC e a tabela do PATCH. Restam incompatibilidades concretas na guarda e no rollout, além de um ponto de contrato sobre replay. [Parecer anterior](financeiro-276-desenho-rerevisao4-2026-12-17.md) · [ADR 0068](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md)

## P1 — Guarda proposta consulta campos que não existem na relação

O D5.1 agora cobre todo `cash_close`, inclusive com `performed_by` preenchido, exige sessão aberta e vinculada e estende a guarda Go à rejeição. A proposta de `FOR UPDATE` na sessão é coerente com a necessidade de manter o vínculo estável até a decisão. Entretanto, o pseudocódigo seleciona `company_id` diretamente de `finance.cash_session` e consulta `NEW.subject_type`, `NEW.company_id`, `NEW.requested_by` e `NEW.performed_by`. A trigger executa em `finance.approval_decision` e esse registro não tem tais atributos. Confirmei o schema no catálogo do PostgreSQL migrado até 0083. O código atual obtém empresa via ponto e a trigger vigente carrega solicitante da linha de `finance.approval`. O deslocamento da guarda Go precisa ser explícito: hoje o INSERT da decisão acontece antes da chamada de `applyCashCloseDecision`, dentro da mesma transação. [D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L278) · [Trigger original](../../migrations/0060_finance_payment_threshold_approval.sql#L116) · [Fluxo Go](../../internal/modules/finance/approval_repository.go#L664) · [Empresa via ponto e lock](../../internal/modules/finance/approval_repository.go#L744)

**Aceite:** corrigir as fontes no pseudocódigo antes do despacho. Carregar pedido pelo tenant e `approval_id` da decisão, resolver a empresa pelo ponto da sessão do mesmo tenant, e comparar o pedido carregado com o vínculo vivo mantendo o lock de sessão. Especificar a guarda Go antes do INSERT para aprovação e rejeição, com a trigger como defesa final. Provar que pedido legítimo online passa e que sessão fechada, vínculo divergente, empresa divergente e rejeição indevida são bloqueados tanto no caminho HTTP quanto no banco. A checagem de snapshot na conclusão continua válida: o código devolve `409 APPROVAL_NOT_GRANTED` sem concluir a sessão ou criar novo pedido nessa chamada. Trocar “reabre” no ADR/AC por esse comportamento e explicitar a nova tentativa pelo chamador. [Conclusão](../../internal/modules/finance/cash_session.go#L628) · [Mapeamento 409](../../internal/modules/finance/production_http.go#L508)

## P1 — Rollout precisa separar schema disponível de tolerância granular ativa

As três fases resolvem a ordem entre suporte ao novo erro e ativação da trigger. A fase 1, porém, está descrita como criação **somente** de `performed_by`. O binário completo da fase 2 também precisa das colunas de granularidade e dos snapshots em pedido/sessão/lote. Além disso, enquanto houver réplica antiga, seu resolvedor vê qualquer regra vigente do tenant e escopo. Se a réplica nova puder publicar regras por ponto/empresa antes da convergência, a réplica antiga pode aplicar o limite errado a outro CNPJ do tenant. O ADR também descreve reversão da coluna como segura antes da fase 3, embora a fase 2 já escreva autoria e as migrações sejam forward-only. [Rollout D5.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L407) · [Resolvedor no binário atual](../../internal/modules/finance/cash_point.go#L214) · [Snapshots no DER](../data/DER.md#L578)

**Aceite:** inventariar o schema consumido pelo binário da fase 2 e disponibilizá-lo antes de subir o código que o consulta. Manter publicação de regras granulares inativa enquanto houver binário com resolvedor por tenant, ou usar uma etapa compatível equivalente. Ensaiar convivência com duas empresas e limites distintos, convergência, ativação, reversão pré-ativação com schema e dados preservados e correção forward-only pós-ativação. Demonstrar que a troca de versão não expõe regra de uma empresa a outra.

## P2 — Idempotência e semântica de erro

- A nova ordem confirma a intenção correta: checar a chave do pedido antes da busca por snapshot e da comparação de tolerância, preservando o replay de fechamento persistido como primeira barreira. O texto diz “corpo igual/divergente”, mas a assinatura atual compara campos diferentes em cada caminho. O replay do fechamento não compara a decomposição por meio de pagamento, e o helper de pedido compara sessão, empresa, tipo e os três totais. Fixar quais campos e presença/ausência fazem parte da equivalência em cada caminho, e qual resposta o close devolve quando a chave coincide com um pedido aprovado, pendente ou rejeitado, incluindo a conclusão explícita com chave própria. O lote está alinhado: close fora de `draft` é inválido, aprovação fecha e só rejeição reabre o rascunho. [D4.1](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L575) · [Replay do fechamento](../../internal/modules/finance/cash_session.go#L496) · [Chave do pedido](../../internal/modules/finance/cash_session.go#L759)
- O adendo de Aprovações confirma replay de pedido existente com `actionable=false` e o código em `blocked_reason`. D5.1 ainda formula que o mesmo código “se aplica” na criação, decisão e replay, junto ao mapeamento de erro HTTP. Fixar em uma frase normativa: criação/decisão bloqueadas em 403 quando indeterminadas e replay pendente devolve a representação do pedido existente com o motivo de estado. No ramo offline/indeterminado, o pseudocódigo pode devolver autoaprovação para UUID igual, enquanto o texto atribui `actionable=true` a esse erro. Separar possibilidade global de decidir da recusa individual, para que lista/detalhe/replay permaneçam `actionable=false` no offline independentemente do decisor. [D5.1, códigos e replay](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L379) · [Criação/replay](../contracts/finance-approvals-v1.md#L69) · [Enum de estado](../contracts/finance-approvals-v1.md#L175)

## Conferências encerradas

- Descoberta RBAC exige a mesma linha tenant/grupo, igualdade entre empresas não nulas ou um lado global, exclusão de `own` e autorização final por empresa alvo. GET continua independente do grant de configuração. Os casos faltantes da revisão anterior constam do aceite. [D5.2](../adr/0068-tolerancia-caixa-por-ponto-empresa-tenant.md#L805)
- A tabela única do PATCH distingue campo omitido, nulo explícito, data igual, encurtamento e extensão com versão válida/obsoleta. `on_date` na coleção permite recuperar regra futura ou recém-encerrada sem rota de item. A exceção de no-op com versão obsoleta vale para valor explícito idêntico, inclusive nulo; o texto geral deve ser lido com a exceção indicada na própria tabela. [Contrato PATCH](../contracts/finance-cash-sessions-v2.md#L600)
- `CASH_CLOSE_PERFORMER_UNKNOWN` aparece nos documentos vigentes apenas como código retirado. O ADR 0058 agora explicita a suspensão temporária da aprovação offline, e o DER registra que a fatia não extrai autoria de `closed_by`. A prova do relay real continua fora desta fatia.

## Evidência local

PostgreSQL 16.16 descartável, migrations da base até 0083. A consulta ao catálogo foi somente leitura. Os testes confirmam regressões da base, inclusive a fixture que semeia estado offline para aprovação sob o comportamento anterior. O DDL e a implementação da #276, a convivência de binários, relay real e HML seguem pendentes.

```text
> goose -dir migrations postgres <DSN local admin> up
goose: successfully migrated database to version: 83
> SELECT table_name,string_agg(column_name,',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_schema='finance' AND table_name IN ('approval_decision','cash_session') GROUP BY table_name ORDER BY table_name;
approval_decision|id,tenant_id,approval_id,decision,decided_by,decided_at,note
cash_session|id,tenant_id,user_id,opened_at,closed_at,opening_amount,status,version,updated_at,idempotency_key,expected_amount,counted_amount,difference_amount,closed_by,close_idempotency_key,close_note,point_id,requires_approval,approval_id
> go test ./internal/modules/finance -count=1 -v -run '^(TestApproval_FIN03C|TestCashCloseOfflineApprovalHTTP_CAIXA02|TestCashBatch_CAIXA02|TestCashBatchDecisionRBACPostgres|TestResolveCashToleranceCentsUsesSaoPauloCivilDay)$'
--- PASS: TestResolveCashToleranceCentsUsesSaoPauloCivilDay (0.18s)
--- PASS: TestApproval_FIN03C (0.85s)
--- PASS: TestCashBatchDecisionRBACPostgres (0.60s)
--- PASS: TestCashBatch_CAIXA02 (2.38s)
--- PASS: TestCashCloseOfflineApprovalHTTP_CAIXA02 (0.90s)
PASS
ok      github.com/alltomatos/amparius/internal/modules/finance  5.158s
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

Somente este parecer foi acrescentado. Sem mudança de código, migration, commit, push ou deploy.
