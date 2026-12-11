# #261-A2 — Parecer de escopo de CNPJ no Caixa (`07783d5`)

**Merge e publicação em hml bloqueados.** A sessão e a conciliação de A deixaram de retornar dados ao usuário restrito a B nos testes locais. O replay da baixa aprovada ainda pode devolver vínculos sem revalidá-los, e os agregados de Caixa ainda podem incorporar pagamentos históricos de outro CNPJ. Base `7fa8e97`. Nenhum commit, push, merge ou deploy executado.

## Achados e critérios de aceite

| Prioridade | Evidência e impacto | Aceite |
| --- | --- | --- |
| **P1 — replay de baixa aprovada** | `SettlePayableInstallment` valida as referências recebidas em `approval_repository.go:697–714`. O ramo de replay em `:770–789` compara parcela, valor e aprovação e devolve o pagamento armazenado sem verificar a sessão e a conta armazenadas. Esse ramo retorna antes de `SettleInstallment`, que faz essa verificação em `settlement_repository.go:295–299`. A resposta pode incluir referências financeiras históricas fora do escopo. Achado por inspeção. | Autorizar as referências persistidas e validar a identidade dos vínculos no replay de todos os fluxos de baixa. Cobrir pagamento aprovado com vínculo válido, vínculo histórico fora do alcance, vínculos divergentes e revogação, pelo `POST /payments` montado. Negativas sem dados do pagamento e sem efeitos. |
| **P1 — pagamentos nos agregados de Caixa** | `cash_session.go:633–643` e `cash_batch.go:144–146` agregam pagamentos por tenant e sessão. As consultas não verificam o CNPJ da parcela/título nem a conta. A migration 0074 altera apenas políticas de RLS e não trata vínculos preexistentes incompatíveis. Assim, validar o ponto da sessão protege o cabeçalho, mas pode deixar valores históricos de outra empresa na conciliação e nos totais do lote. A consulta foi inspecionada. A presença desses dados em hml permanece indeterminada. | Definir tratamento e inventariar dados históricos antes de publicar. Demonstrar que os agregados, contagens e fechamentos rejeitam ou tratam vínculos incompatíveis de forma consistente, com valores reconciliados e sem alterar silenciosamente o histórico. Cobrir pagamento coerente e pagamento histórico cruzado nos dois agregados. |
| **P2 — replay de importação e criação de lote** | `requireCashBatchSessionsScope` valida itens ativos, embora o comentário inclua o destino. `ImportCashBatch` devolve o lote já importado antes de conferir o destino em `cash_batch.go:1085–1098`. `CreateCashBatch` revalida o lote e seus itens, mas `cashBatchMatchesRequest` compara só sessões, sem o destino. O contrato da A2 exige validação das referências inclusive no replay. Achados por inspeção. | Validar o destino persistido e, quando apresentado, o destino pedido antes de retornar o replay. Fixar o contrato para destino divergente e provar que o replay legítimo mantém exatamente um movimento e nenhuma nova escrita. |
| **P2 — status revela existência de referência de Caixa** | O teste confirma `403 FINANCE_SCOPE_DENIED` para sessão, conciliação e lote de A no restrito B. `requireCashSessionScope` e `requireCashBatchScope` propagam `ErrNotFound` para referência ausente, mapeada para 404. O contrato de Caixa atual passou a explicitar a distinção, em conflito com a equivalência requerida no despacho para alvos opacos. A decisão de aprovação conserva o 404 para pedido invisível. | Padronizar 404 com código, corpo e cabeçalhos equivalentes para referências opacas explícitas fora do alcance e ausentes, inclusive as aninhadas. Documentar as exceções de 403 para empresa ativa/solicitada e autorização da operação. |
| **P2 — implantação e reversão da 0074** | Em `7fa8e97`, `ListCashPoints` e `ListCashBatches` consultam pelo tenant e dependem da política anterior para o recorte de empresa. A 0074 faz a role da aplicação enxergar os dados das duas empresas do tenant. Um binário anterior ativo sobre o esquema 0074 perde a barreira nessas consultas. | Ensaiar a transição isolada e provar que nenhuma instância anterior atende tráfego com a 0074 aplicada, inclusive em rollback. O rollback da aplicação e o do esquema precisam de procedimento compatível e testado. |
| **P3 — cobertura da decisão e testes de mutação** | O teste HTTP de Caixa usa gate e resolvedor simulados. O teste de wiring verifica as três listas nas duas montagens. O caso de decisão no pacote cobre aprovação e rejeição no fluxo regular, mas falta prova versionada sob RBAC persistido do reexame de lote, itens e destino nos casos negativos. | Acrescentar testes com permissões e escopo persistidos, respostas exatas e verificação de estado transacional, inclusive versões, decisão, auditoria e outbox. |

## Matriz das 19 rotas

Prefixo comum `/v1/finance`. Guardas abaixo conferidos no código. A cobertura HTTP local direta inclui as três listas, detalhes de sessão e lote, conciliação, leitura e criação de movimentos, atualização de ponto, abertura e fechamento de sessão e criação de lote. Os demais guardas foram conferidos no repositório e no teste de integração do lote.

| Rota | Verificação encontrada |
| --- | --- |
| `POST /cash-sessions` | Escopo do ponto de abertura e da sessão anterior no fechamento automático. |
| `GET /cash-sessions` | Filtro por ponto antes de paginação. |
| `GET /cash-sessions/{id}` | Escopo via ponto, seguido da conciliação. |
| `POST /cash-sessions/{id}/close` | Escopo da sessão e da aprovação fornecida, com vínculo no fluxo de fechamento. |
| `GET /cash-sessions/{id}/movements` | Escopo da sessão antes da leitura. |
| `GET /cash-sessions/{id}/reconciliation` | Escopo da sessão. A composição dos pagamentos tem o P1 acima. |
| `POST /cash-movements` | Escopo da sessão pedida e da sessão do movimento armazenado no replay. |
| `POST /cash-points` | Empresa ativa passa pelo escopo no repositório. |
| `GET /cash-points` | Filtro por empresa. Legado visível no global. |
| `PATCH /cash-points/{id}` | Escopo do ponto antes da alteração. |
| `POST /cash-batches` | Empresa ativa, sessões e destino na criação. Replay com lacuna de destino. |
| `GET /cash-batches` | Filtro por empresa antes do limite. |
| `GET /cash-batches/{id}` | Escopo do cabeçalho. Itens e métodos seguem o lote. Agregados com ressalva do P1. |
| `POST /cash-batches/{id}/sessions` | Escopo do lote e coerência da sessão candidata. |
| `POST /cash-batches/{id}/sessions/{sessionId}/release` | Escopo do lote e coerência da sessão vinculada. |
| `POST /cash-batches/{id}/count` | Escopo do lote e coerência dos itens ativos. |
| `POST /cash-batches/{id}/close` | Escopo do lote e dos itens ativos antes do fechamento ou pedido de aprovação. |
| `POST /cash-batches/{id}/cancel` | Escopo do lote e dos itens ativos. |
| `POST /cash-batches/{id}/import` | Escopo do lote, itens ativos e destino no fluxo novo. Replay com lacuna de destino. |

`POST /approvals` valida a sessão em `cash_close`, inclusive antes do replay. `cash_batch` nasce no fechamento. Na decisão, o pedido passa pelo escopo antes da empresa ativa, a aprovação de `cash_close` revalida a sessão, e a decisão de `cash_batch` revalida lote e itens ativos na mesma transação. `POST /payments` valida sessão e conta novas. O replay de baixa aprovada é a exceção de P1. Permanecem 19 rotas de Caixa no recorte da [matriz anterior](issue261-finance-scope-8286596-parecer.md).

## Evidência local

- PostgreSQL 16.16 descartável, `amparius_app` com `rolsuper=f` e `rolbypassrls=f`. Goose `up-to 74 → down → up` concluído. O `down` repôs as regras por empresa nas quatro tabelas. O `up` repôs a regra por tenant em `USING` e `WITH CHECK`. Sob a role da aplicação, o teste independente encontrou três registros próprios e zero do outro tenant em cada uma das quatro tabelas. A tentativa de inserção de ponto para o outro tenant foi negada com SQLSTATE `42501`. Isso comprova a barreira de tenant e confirma que a proteção de empresa depende do código na 0074.
- O teste HTTP confirmou sessão e conciliação de A negadas para B (403), lista de B sem A, escopo A+B, legado no global e exclusão de outro tenant. Sem escopo resolvido, a sondagem independente obteve `ErrFinanceScopeUnavailable` para lote, conciliação, pontos e importação. Restrito vazio teve 403 no HTTP e listas vazias no repositório.
- Acrescentei temporariamente ao teste de negativas snapshots do estado completo de 16 tabelas, incluindo sessão, contagem, lote e filhos, movimento, lançamento, aprovação e decisão, pagamento, baixa, título, parcela, auditoria e outbox. Os snapshots ficaram idênticos no bloco de negativas já coberto. Isso não comprova os replays identificados na revisão de código.
- Quatro controles em testes, sem alteração do código de produção, falharam com saída 1 como esperado: lote permitido devolveu 200, detalhe legado sob o escopo restrito devolveu 403, o import autorizado criou um movimento e a decisão autorizada fechou o lote. `TestCashScopeMutationsPostgres` passou, mas executa cenários negativos e não aplica mutações ao código. As mutações M1–M5 foram relatadas pelo Engenheiro, sem definição individual no despacho e sem reexecução como mutações de produção nesta revisão.

```text
go build ./...                         exit=0
go vet ./...                           exit=0
goose -dir migrations validate        exit=0
git diff --check 7fa8e97 07783d5      exit=0
node scripts/help/build.mjs --check   HELP_OK: 32 páginas, índice 4052 bytes gzip

go test -p 1 -count=1 -v ./internal/modules/finance -run '^TestCashScope(HTTP|Mutations)Postgres$'
PASS TestCashScopeHTTPPostgres (0.75s)
PASS TestCashScopeMutationsPostgres (0.77s)

go test -p 1 -count=1 ./internal/modules/finance ./internal/modules/identity ./internal/platform/auth ./internal/platform/http ./cmd/api
ok finance 14.524s | identity 40.418s | auth 1.651s | http 2.068s | cmd/api 3.290s

Após restaurar o checkout, cinco testes focados passaram novamente:
PASS TestApprovalDecisionScopeHTTP (0.54s)
PASS TestCashBatch_CAIXA02 (1.95s)
PASS TestCashScopeHTTPPostgres (0.66s)
PASS TestCashScopeMutationsPostgres (0.71s)
PASS TestFinanceScopeWiringBothHandlerMounts (1.03s)
```

## Homologação após as correções

Com o SHA e a versão Goose confirmados, usar login e RBAC persistido para cobrir global, restrito B, A+B, vazio e outro tenant. Pela borda e pelo navegador, provar o fluxo válido do ponto até a importação, sessão e conciliação de A invisíveis para B, legado no global, equivalência 404 nos alvos opacos, decisões de `cash_close` e `cash_batch`, replays após revogação e coerência de conta, sessão e CNPJ na baixa. Registrar contagens e versões antes/depois das negativas e o ensaio de transição/rollback sem a API anterior sobre 0074. Homologação, dados históricos e operação de publicação permanecem sem comprovação nesta rodada.
