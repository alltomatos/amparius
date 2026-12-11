# #261-A2 — Reteste do `cc0c0e2`

**Merge e publicação em hml seguem bloqueados.** A baixa aprovada já revalida a sessão e a conta armazenadas no replay, mas ainda aceita a mesma chave com uma sessão diferente. A mudança de política para pagamentos históricos preserva a sua inclusão nos totais do Caixa. O inventário foi validado em dados sintéticos. A aceitação da política e o diagnóstico da base de hml seguem pendentes.

## Achados e critérios de aceite

| Item anterior | Resultado no `cc0c0e2` | Aceite pendente |
| --- | --- | --- |
| **P1 — replay de baixa aprovada** | Fechada no repositório a lacuna de autorização das referências armazenadas. O teste versionado passou com vínculo permitido, vínculo histórico negado, divergência entre empresas e revogação. O teste chama `SettlePayableInstallment` diretamente, apesar de mencionar `POST /payments` no comentário e no commit. **P2 funcional confirmado em teste independente:** duas sessões do mesmo CNPJ, ambas visíveis. A alteração da sessão na mesma chave devolveu o mesmo pagamento, com sessão original e `erro=<nil>`. A condição do replay em `approval_repository.go:779` compara parcela, valor e aprovação. | Cumprir o contrato de baixa vinculada de `finance-titles-payments-v1.md`. Retornar conflito ao mudar o vínculo, testar pela montagem de `POST /payments` e provar ausência de novos efeitos. |
| **P1 — agregados e dados históricos** | O ADR 0065 declara que os pagamentos históricos cruzados continuam nos totais da sessão. O teste versionado confirma o comportamento na conciliação global, somando 18.000 centavos de Pix com três pagamentos sintéticos. O teste não valida totais de lote, embora o ADR atribua a ele essa cobertura. Executei o inventário em transação somente leitura. Ele incluiu o pagamento cruzado sintético e excluiu o coerente. O SQL omite títulos sem empresa. | **NEEDS INPUT ao Líder:** decidir se o Caixa pode exibir valores historicamente vinculados a outro CNPJ do título, inclusive para usuários restritos à empresa da sessão. O ADR da entrega descreve a escolha do implementador. **NEEDS EVIDENCE:** inventário real de hml em somente leitura, tratamento explícito de legado e teste em conciliação e lote sob escopo restrito. Se a inclusão histórica for aprovada, registrar a exceção e o plano de conciliação. |
| **P2 — replay de importação/criação** | A importação revalida o destino gravado, aceita destino omitido/igual e rejeita divergência. O teste versionado passou e manteve a quantidade de movimentos. Corrijo a leitura anterior da criação: `cashBatchMatchesRequest` compara sessões, mas o chamador já compara o destino em `cash_batch.go:245`. Confirmei conflito por mudança de destino dentro do mesmo CNPJ. A criação ainda não revalida o destino persistido antes de retornar um replay compatível, e o helper que promete origem e destino lê só os itens ativos (`cash_scope.go:137`). | Validar o destino persistido na criação e nos fluxos que prometem reexaminá-lo. Cobrir destino histórico incompatível e replay válido sem efeitos. |
| **P2 — 404 em alvos opacos** | Provei equivalência de código HTTP, corpo normalizado e cabeçalhos para cinco alvos HTTP de Caixa. O contrato em `finance-cash-sessions-v2.md:212–214` ainda atribui 403 a esses alvos invisíveis. | Atualizar contrato e tabela de erros. Manter 403 para a empresa ativa fora do escopo e distinguir rejeições de autorização/coerência. Cobrir referências aninhadas restantes. |
| **P2 — transição/rollback da 0074** | ADR agora documenta o risco e a ordem. Goose `74 → 73 → 74` passou localmente. Isso valida reversibilidade do schema. | Bloqueio de publicação: ensaio operacional com evidência de que nenhuma instância anterior atende tráfego após a subida da 0074 e de que o rollback restaura a barreira antes de liberar tráfego. |
| **P3 — decisão `cash_batch`** | `TestCashBatchDecisionRBACPostgres` passou com concessões persistidas e autenticação simulada. Testa negativa sem permissão, item divergente e decisão válida, com verificações de versão, decisão, auditoria e outbox. A fixture negativa altera a empresa do ponto de um item. O destino não é configurado e o teste aceita qualquer status diferente de 200 nesse ramo. | Cobrir destino explícito, verificar código e corpo da negativa e realizar smoke com login real, escopo persistido e as duas empresas. |

## Evidência local

```text
PostgreSQL 16.16 | amparius_app | rolsuper=f | rolbypassrls=f
Goose up-to 74, down, up: exit 0
go build ./...: exit 0
go vet ./...: exit 0
goose -dir migrations validate: exit 0
git diff --check 07783d5 cc0c0e2: exit 0
node scripts/help/build.mjs --check: HELP_OK (32 páginas, índice 4052 bytes gzip)

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 17.991s | identity 43.868s | auth 1.890s | http 2.596s | cmd/api 4.748s

PASS TestCashScopeApprovedSettlementReplayPostgres (0.80s, versão do commit)
PASS TestCashBatchImportReplayDestinationPostgres (0.65s)
PASS TestCashBatchDecisionRBACPostgres (0.60s)
PASS TestCashScopeHTTPPostgres (0.77s)
PASS TestFinanceScopeWiringBothHandlerMounts (1.06s)
PASS TestCashAggregatesHistoricalCrossCompanyPostgres (0.62s)
PASS sondagem independente de inventário e equivalência 404: detalhe de sessão,
     movimentos, conciliação, detalhe de lote e atualização de ponto
PASS sondagem independente de replay de criação com destino divergente
FAIL asserção adicional de replay de baixa com outra sessão do mesmo CNPJ:
     mesmo_pagamento=true manteve_sessao_original=true erro=<nil>
```

As sondagens alteraram somente arquivos `_test.go` temporários no checkout descartável. **NEEDS EVIDENCE ao Líder:** o commit menciona M1–M5 sem descrever cada mutação ou anexar suas saídas. A suíte de cenários negativos passou, mas as mutações em código de produção seguem sem verificação independente. Solicitar ao Engenheiro os cinco enunciados, o teste atingido e as saídas antes/depois, para rastreabilidade.

## Separação dos gates

- **Merge:** corrigir o contrato de replay da baixa, fechar a validação do destino persistido e decidir a regra de visibilidade dos pagamentos históricos, com testes e contratos correspondentes.
- **Publicação:** além do merge, exigir inventário e decisão para os dados reais de hml, ensaio de transição/rollback da 0074 e smoke pela borda e navegador com login real, CNPJs A/B, outro tenant, escopo restrito/global, lote/decisão/importação e replays. Hml não foi acessada nesta rodada.

Parecer local. Sem commit, push, merge ou deploy.
