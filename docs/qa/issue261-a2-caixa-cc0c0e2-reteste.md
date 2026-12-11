# #261-A2 — Reteste do Caixa (`cc0c0e2`, sobre `07783d5`)

**Veredito: aprovado com ressalvas. Merge liberado. Publicação em hml bloqueada até a prova de deploy da 0074 (item abaixo) e até fechar o P2 de cobertura.** Commit local `cc0c0e2` (branch `feat/261-a2-caixa`), sem push, merge ou hml. Árvore de código limpa após as mutações. A CI do GitHub não foi usada como gate.

## Situação dos achados do parecer anterior

| Item | Situação | Evidência |
| --- | --- | --- |
| P1 replay de baixa aprovada | **Fechado** | `approval_repository.go`: o replay agora revalida sessão e conta persistidas via `requirePaymentReferencesScope` antes do conflito/retorno. `TestCashScopeApprovedSettlementReplayPostgres` passa. Mutação (remoção do bloco) faz o teste falhar. |
| P1 agregados com pagamento histórico de outra empresa | **Fechado como política, com ressalva** | ADR 0065 define: o agregado é dinheiro físico da sessão (mono-empresa pelo ponto), sem rejeitar nem alterar histórico. Há inventário somente leitura (`scripts/finance/inventory_cash_payment_incoherence.sql`) e `TestCashAggregatesHistoricalCrossCompanyPostgres` passa. Ressalva: o inventário não foi executado em dados reais de hml e a remediação ficou sem dono (decisão de produto). |
| P2 replay de importação | **Parcialmente provado** | Destino divergente pedido → `ErrIdempotencyConflict`, sem movimento novo (mutação pega). **Mutação que remove a revalidação do destino persistido (`requireCashSessionInCompany` no replay) sobrevive**: o teste só roda com escopo global e não prova a negativa com chamador restrito. |
| P2 404 equivalente para referência fora do alcance | **Fechado** | Novo `requireFinanceVisibility` (fora do escopo → `ErrNotFound`). Mutação que o devolve a 403 faz `TestCashScopeHTTPPostgres` falhar. Coerência entre referências segue 403, documentada como exceção. |
| P2 implantação/reversão da 0074 | **Aberto (só operacional)** | ADR 0065 documenta ordem e rollback; ensaio `down→up` local OK. Prova de que nenhuma instância antiga atende tráfego com a 0074 não existe. |
| P3 RBAC persistido na decisão de lote | **Fechado** | `TestCashBatchDecisionRBACPostgres` passa (negação por grant, reexame negativo, controle positivo). |

## Evidência local (reexecutada por mim)

PostgreSQL 16.16 descartável (container novo, porta própria), `amparius_app` com `rolsuper=f`, `rolbypassrls=f`, goose até 74.

```text
go build ./cmd/... ./internal/...   exit=0
go vet   ./cmd/... ./internal/...   exit=0
gofmt (arquivos do diff, sem CRLF)  limpo
git diff --check 07783d5 cc0c0e2    ok
HELP_OK: 32 páginas, índice 4052 bytes gzip

go test -p 1 -count=1 finance identity platform/auth platform/http cmd/api
ok finance 18.2s | identity 44.7s | auth 1.9s | http 2.3s | cmd/api 3.7s

PASS TestCashScopeApprovedSettlementReplayPostgres
PASS TestCashBatchImportReplayDestinationPostgres
PASS TestCashAggregatesHistoricalCrossCompanyPostgres
PASS TestCashBatchDecisionRBACPostgres
PASS TestCashScopeHTTPPostgres / TestCashScopeMutationsPostgres
PASS TestApprovalDecisionScopeHTTP / TestCashBatch_CAIXA02
```

Nota: `go build ./...` falha neste checkout porque há `tmp\rbac-final-…\toolchain` untracked dentro do módulo; não é do commit. `gofmt -l` direto lista tudo por CRLF do Windows (ruído).

## Mutações reexecutadas (código de produção alterado, depois restaurado)

| Mutação | Teste alvo | Resultado |
| --- | --- | --- |
| Remove revalidação no replay de `SettlePayableInstallment` | `TestCashScopeApprovedSettlementReplayPostgres` | FALHA (pegou) |
| Remove comparação de destino pedido no replay de `ImportCashBatch` | `TestCashBatchImportReplayDestinationPostgres` | FALHA (pegou) |
| Remove `requireCashSessionInCompany` do replay de `ImportCashBatch` | `TestCashBatchImportReplayDestinationPostgres` | **PASSA (sobreviveu)** |
| `requireFinanceVisibility` volta a devolver 403 | `TestCashScopeHTTPPostgres` | FALHA (pegou) |

As mutações M1–M5 do Engenheiro não foram reexecutadas uma a uma (sem definição individual); cobri as quatro de maior risco acima. Evidência de gate: `git status` sem alteração de código ao final.

## Lacunas e demandas

1. **P2 — cobertura do replay de importação com chamador restrito.** Demanda: teste em que, após importar, o escopo do chamador deixa de incluir a empresa/destino persistido (ou o destino é movido) e o replay retorna a negativa de visibilidade sem escrita. Aceite: a mutação "remove `requireCashSessionInCompany` do replay" faz o teste falhar. Bloqueia a publicação, não o merge.
2. **P2 — deploy/rollback da 0074 (posição abaixo).**
3. **P3 — inventário de pagamentos incoerentes.** Rodar o script em hml (e produção, quando houver) e registrar contagem. Se > 0, abrir decisão de produto sobre remediação. Não bloqueia merge.
4. **P3 — higiene.** `tmp\rbac-final-*` untracked quebra `go build ./...`; mutações M1–M5 sem definição versionada (sugestão: registrar no ADR ou num script).
5. **Não provado:** homologação com login/RBAC persistido em hml, 404 equivalente pela borda, e o ensaio com binário anterior sobre a 0074.

## Posição sobre o item de deploy/rollback da 0074

**Não bloqueia o merge; bloqueia a publicação em hml e produção.** O risco é de orquestração (binário antigo sobre esquema 0074 perde a barreira de empresa em `ListCashPoints`/`ListCashBatches`), não de código do repositório, e o ADR agora documenta o procedimento. Mas "documentado" não é "provado". Antes de qualquer deploy com a 0074, o Especialista CI/CD deve comprovar (com saída colada):

1. Estratégia de troca que nunca deixa binário antigo servindo tráfego de Caixa com a 0074 aplicada: ordem real do pipeline (binário novo antes ou junto da migração), sem blue/green que mantenha a versão antiga viva ou rolling update com réplicas antigas durante a migração; ou, se houver sobreposição, janela sem tráfego de `/v1/finance/cash-*`.
2. Após o deploy: SHA/versão do binário em todas as instâncias/containers, `goose version = 74`, nenhuma instância antiga (lista de containers/réplicas, readiness).
3. Rollback ensaiado em hml: parar o binário novo, `goose down` e só então subir o antigo; confirmar ordem e que a API antiga não atende entre os passos.
4. Backup/snapshot antes da migração, e confirmação de que `goose down` da 0074 é seguro com dados criados após a 0073.

NEEDS EVIDENCE (para o Líder encaminhar ao Especialista CI/CD): os itens 1–4 acima. Fica como não provado até lá.
