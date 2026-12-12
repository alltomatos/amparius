# Reteste backend da #264 (FIN-UI-05) — a5faae9

**11/12/2026 — `a5faae9` (branch `feat/264-payables-create-backend`, filho de `9bb1f49`), commit local, sem push e sem merge.** Parecer anterior: `docs/qa/issue264-payables-create-backend-9bb1f49-parecer.md`. Parecer novo em `docs/qa`, sem commit. Só backend e contrato; a tela não entrou. CI do GitHub não foi usada como gate (decisão de 06/12).

## Veredito

**(a) Merge liberado para `a5faae9`.** O P2 do parecer anterior está fechado com teste versionado que quebra exatamente na mutação M6; o contrato cobre as três pendências; a regressão local está verde. `a5faae9` não muda comportamento de produção: o delta é teste, contrato e um comentário. O parecer de `9bb1f49` continua valendo integralmente, agora sem o P2.

**(b) Publicação continua bloqueada** por cinco itens (§7): tela de criação ainda inexistente, allowlist do Caddy para `titles/duplicates`, imagem da API com `a5faae9`, migração 0075 na janela e smoke de borda/API. O `POST /titles` já está liberado na borda (`@finance_create`).

**(c) Frontend** pode contar com o contrato da §8: aviso não bloqueante, `count`/`title_ids`/`truncated`, aviso incluindo títulos pagos (só `cancelled` fora), `Idempotency-Key` obrigatória e reutilizada em retry, 404 de contraparte inválida sem gravação e 503 fail-closed.

**(d) Não provado:** o caminho HTTP+DB combinado do caso "chave nova + contraparte inválida" (a composição está provada em partes, §3), a resolução real do escopo pelo middleware, o comportamento em hml, volume de produção e qualquer consumidor de tela.

## Ambiente e gates locais

- PostgreSQL 16.16 (`postgres:16`, porta 60433), banco novo `amparius_264r`, `goose` até **75** (75 aplicadas), índice `finance.title_tenant_party_due_direction_idx` presente, RLS ligada em `finance.title`.
- `amparius_app` com `rolsuper=f`, `rolbypassrls=f`; papel administrativo separado só para fixtures/limpeza. `go1.24.5 windows/amd64`.
- Grants de fixture exigidos pela suíte `party`: `GRANT INSERT, DELETE ON identity.tenant, identity.company, identity.establishment TO amparius_app` (os mesmos de `scripts/homolog-integration.ps1`).

```text
go test ./internal/modules/finance/ -count=1                  ok  26.007s
go test ./internal/modules/party/ -count=1                    ok  10.759s
go test ./cmd/api/ -count=1                                   ok   3.965s
node scripts/help/build.mjs --check                           HELP_OK: 33 páginas, índice 4194 bytes gzip
goose status                                                  versão 75 (75 aplicadas)
```

Sem os grants de fixture, `party` reproduz as cinco falhas `permission denied for table tenant (SQLSTATE 42501)` já registradas no parecer anterior — ambiente, não regressão. Tempos diferem dos do Engenheiro (33,4 s / 15,8 s / 4,7 s) por máquina; o resultado é o mesmo.

## 1. Delta

```text
docs/contracts/finance-titles-payments-v1.md                 +27 −8
internal/modules/finance/duplicates.go                        +2 −1   (só comentário)
internal/modules/finance/duplicates_integration_test.go      +161 −9
```

- Nenhum arquivo de produção com mudança de comportamento: a alteração em `duplicates.go` é o comentário que passa a dizer que `paid`/baixado entra no aviso.
- Nenhum `web/`, relay, cliente Rust, migração ou fiação. 0075 não foi tocada.
- Filho direto de `9bb1f49`; `origin/main..HEAD` contém `9bb1f49` e `a5faae9`, ambos locais.

## 2. M6 reproduzida

Worktree descartável em `a5faae9`; mutação = remover as três linhas `requireExistingParty` **somente** de `CreateTitleIdempotent`; revertida e worktree removido.

| Mutação | Esperado | Obtido |
|---|---|---|
| M6 remover validação só do caminho idempotente | teste novo falha; antigo passa | **FAIL** em `duplicates_integration_test.go:392`: "chave nova com contraparte de outro tenant deveria ser ErrNotFound, obteve `<nil>`"; suíte financeira inteira falha **só** nesse teste (25,4 s) |
| mesmo M6, teste antigo `TestFinanceTitleCreateValidatesPartyPostgres` | passar | **PASS** (0,25 s) |

O teste novo cobre: chave nova + contraparte de outro tenant (ErrNotFound, 0 título/parcela, nenhuma linha com a chave); chave nova + contraparte inexistente (idem); criação válida; replay da mesma chave com contraparte inválida nas duas variantes (ErrNotFound, contagens inalteradas, 1 título na chave); replay legítimo devolve o mesmo `id`; contraparte apagada por fora depois da criação → replay 404 com título único e contagens inalteradas.

## 3. Cobertura: o teste de repositório basta?

O teste chama `CreateTitle` com `IdempotencyKey` preenchida — exatamente o que a rota faz — e não o handler HTTP. Avaliação:

- O handler `createTitle` só faz: lê e valida a `Idempotency-Key` (400 se ausente/&gt;200), decodifica o corpo, `titleFromPayload` (mapeia `party_id`), sobrescreve `company_id` com a empresa do principal e chama `CreateTitle` (que sempre delega para `CreateTitleIdempotent` quando há chave).
- `TestFinanceTitleCreatePartyNotFoundHTTP` já monta o mux de produção em `POST /v1/finance/titles` e prova `ErrNotFound` → `404 FINANCE_REFERENCE_NOT_FOUND` com `party_id` aceito no corpo.
- Os testes HTTP da #263 provam o caminho da chave (criação, replay, 409) e que `party_id` do corpo chega à comparação (caso divergente `party_id` → 409, com banco real).
- O teste novo prova a regra (validação antes da idempotência), o "nada gravado" e o replay.

**Conclusão: suficiente para merge.** A composição HTTP+DB exata ("chave nova + contraparte inválida" atravessando mux, auth, escopo e RLS) segue sem teste único; por isso entra como **P3 de endurecimento** (§9), não como bloqueio: cada elo está provado e o handler não tem lógica própria de contraparte.

Observação menor: o teste garante que o título `paid` entra na **contagem** (17/14/15) e que os ids devolvidos pertencem ao conjunto elegível; como o pago é mais antigo que as 11 duplicatas seguintes, ele não aparece entre os 10 ids e a frase "entra nos ids" não é afirmada explicitamente. A elegibilidade é a mesma linha do mesmo `SELECT`, então é P3 opcional.

## 4. Contrato conferido contra o código

| Nota nova no contrato | Código/teste | Situação |
|---|---|---|
| Replay com contraparte removida = `404` fail-closed, sem duplicar título/parcela | `requireExistingParty` roda antes de `idempotencyKey`/comparação (`repository.go`); teste novo apaga a party e refaz o replay: ErrNotFound, 1 título, contagens iguais | Confere. `party` não tem rota de exclusão em produção (só `POST /v1/parties`, `GET /v1/parties` e PATCH de nome social no dev); `party.party.deleted_at` existe, mas nenhum código o escreve — o caso só ocorre por fora da aplicação, como o contrato diz |
| Causa do `503 FINANCE_UNAVAILABLE`: validação de contraparte não configurada | `ErrPartyValidationUnavailable` → 503 `FINANCE_UNAVAILABLE` (`production_http.go:446`); só ocorre sem resolvedor, e `cmd/api/main.go` injeta `WithPartyExistenceResolver` nos dois caminhos de montagem | Confere; em produção o 503 é configuração errada, não fluxo normal |
| `503 FINANCE_SCOPE_UNAVAILABLE` quando o escopo não foi resolvido | `resolvedFinanceScope` devolve `ErrFinanceScopeUnavailable` sem escopo no contexto; mapa em `production_http.go:409` | Confere |
| Só `cancelled` fica fora do aviso; `open`, `partially_paid` e `paid` entram | `WHERE … status <> 'cancelled'`; teste: 17 global / 14 em A / 15 em A+B, com um título `paid` no CNPJ A | Confere. A enumeração bate com a tabela de `status` do próprio contrato (linha 123); como `status` no banco é texto livre, "só `cancelled` sai" é a formulação exata |
| `POST /titles` com `party_id` inexistente/de outro tenant → 404 e nada gravado; sem resolvedor → 503 e nada gravado | teste novo + `TestFinanceTitleCreatePartyNotFoundHTTP` + `TestFinanceTitleCreateValidatesPartyPostgres`/`unwired` | Confere |

A decisão de produto de 11/12/2026 ("pagos entram; só `cancelled` sai") está registrada no contrato; não há ADR nem ata no repositório para ela — o que se pode afirmar é que o contrato a registra e o código a implementa.

## 5. gofmt

- `gofmt -l internal/modules/finance/` lista 13 arquivos na worktree, mas todos são **artefato de CRLF** (`core.autocrlf=true`); nos blobs do Git eles saem limpos. Nenhum byte relevante mudou.
- Os blobs de `a5faae9` (`duplicates_integration_test.go`, `duplicates.go`, contrato) saem limpos em `gofmt -l`.
- **Retiro o P3 do parecer anterior sobre `duplicates_http_test.go`**: o blob em `9bb1f49` é gofmt-limpo e o arquivo não mudou em `a5faae9`. O achado anterior não era reproduzível; era falso positivo meu, como o Engenheiro apontou.

## 6. Regressão

Financeira completa verde (26,0 s) no banco novo, incluindo `TestFinanceTitleDuplicatesPostgres`, `TestFinanceTitleCreateValidatesPartyPostgres` e o novo. `party` verde (10,8 s) após os grants de fixture; `cmd/api` verde (4,0 s). `HELP_OK` verde mesmo sem tocar ajuda — o delta não inclui `web/` nem `docs/userguide`.

## 7. O que bloqueia publicação

1. **Tela de criação de contas a pagar (FIN-UI-05)**: não existe nesta branch; sem ela a fatia não é utilizável.
2. **Allowlist do Caddy**: `@finance_list` é lista de caminhos exatos e não tem `/v1/finance/titles/duplicates`; `@finance_detail` só casa UUID. Sem acrescentar o caminho à lista e aplicar o render na VPS (janela curta, hashes do `caddy-cutover.sh`), a rota responde **404 na borda** mesmo com a API publicada. `POST /v1/finance/titles` já está em `@finance_create` (corpo 4 KB).
3. **Imagem da API com `a5faae9`**: hml está em `26d8d8a`, schema 74.
4. **Migração 0075 na janela**, antes de servir a rota: só `CREATE INDEX` (não `CONCURRENTLY`), `down` é `DROP INDEX`, sem dado. Em hml é trivial; em base grande, planejar.
5. **Smoke**: healthz/readyz 200; `GET /titles/duplicates` **sem token → 401** (404 prova allowlist não aplicada) e com token/parâmetros válidos → 200; `POST /titles` com contraparte válida → 201; com UUID inexistente → 404 sem linha nova; sem `Idempotency-Key` → 400; replay com a mesma chave → mesmo `id`; Caixa segue 401; ajuda segue 200.

## 8. Demandas para o Frontend

**Aviso de duplicata (`GET /v1/finance/titles/duplicates`, exige `finance:read`)**
- Enviar apenas `party_id` (UUID), `amount_cents` (inteiro em centavos, sem ponto/expoente) e `due_date` (`AAAA-MM-DD`), uma vez cada; `direction` só quando for recebível (`payable` é o padrão). Parâmetro vazio, repetido ou desconhecido é `400 VALIDATION_ERROR` — tratar como erro de programação, não mostrar ao usuário.
- Resposta: `count` (total no escopo, pode ser maior que a lista), `title_ids` (até 10, mais recentes primeiro) e `truncated`. Sem nome, documento ou outro dado da contraparte.
- **Não bloqueia** o `POST /titles`. `503` (escopo ou validação indisponível) → aviso neutro, formulário continua. `400` não é aviso.
- O aviso cobre mesma contraparte + valor exato + mesmo vencimento + mesma direção, e **inclui títulos pagos/parcialmente pagos** (só `cancelled` fica fora). O texto deve dizer "títulos já lançados com este fornecedor, valor e vencimento", não "em aberto".
- Para listar os títulos do aviso, buscar `GET /v1/finance/titles/{id}` por id; a lista de títulos não filtra por contraparte.
- Fornecedor no formulário vem de `GET /v1/parties?q=…&limit=…` (não há detalhe de party em produção); `party_id` é opcional (título sem contraparte continua aceito).

**Criação (`POST /v1/finance/titles`, exige `finance:write`)**
- `Idempotency-Key` obrigatória, 1–200 caracteres: gerar **uma por envio** e reutilizar no retry; não gerar chave nova em duplo clique ou reenvio. Sem chave → 400.
- Corpo: `direction`, `amount_cents`, `due_date`, `status` (`open`), `origin` (`purchase`) e `party_id` opcionais apenas `party_id`/`cost_center_id`/`description`/`installments`; `company_id` vem da sessão e é ignorado no corpo. Com `installments`, cada item exige `number` positivo e único, `amount_cents` e `due_date`, e a soma tem de ser exatamente `amount_cents` (senão 400).
- `201` devolve o título (com `id`, `party_name`, `version`, `idempotency_key`). Replay com a mesma chave e o mesmo corpo → `201` com o **mesmo `id`**; corpo divergente → `409 IDEMPOTENCY_CONFLICT`.
- Contraparte inexistente ou de outro tenant → `404 FINANCE_REFERENCE_NOT_FOUND`, nada é gravado: não exibir "criado". Validação indisponível no servidor → `503 FINANCE_UNAVAILABLE`, também sem gravação.
- Replay de um título já criado cuja contraparte foi removida por fora → `404` fail-closed (decisão). Não recriar com chave nova; localizar o título na lista pelo descritivo e avisar o suporte — hoje não há exclusão de contraparte pela aplicação.

## 9. Demandas

**Engenheiro Go (não bloqueiam o merge)**
1. **P3** — subteste HTTP+DB em `production_http_integration_test.go` (fixture já montada, ~15 linhas): `POST /v1/finance/titles` com chave nova e `party_id` inexistente → 404 `FINANCE_REFERENCE_NOT_FOUND`, contagem de títulos/parcelas inalterada. Fecha o único elo não provado de ponta a ponta.
2. **P3 opcional** — afirmar explicitamente que o título `paid` aparece em `title_ids` (consulta com conjunto menor) ou ajustar o comentário do teste para "entra na contagem".

**CI/CD e Deploy** — itens 2–5 da §7 (allowlist, imagem, migração, smoke).

**Documentação** — nada bloqueante: o contrato foi atualizado e reflete o código.

## 10. O que não ficou provado

- Caminho HTTP+DB combinado do caso "chave nova + contraparte inválida" (provado em partes: handler/erro com stub, criação com chave, regra no repositório).
- Resolução real do escopo financeiro pelo middleware da #261: os testes injetam `WithFinanceScope`; o caminho requisição → middleware → contexto não foi exercitado neste reteste.
- Comportamento em hml: rota ainda não publicada e imagem anterior a `a5faae9`.
- Volume/distribuição reais (o índice foi medido antes com 30 mil linhas sintéticas).
- Nenhum consumidor de tela, relay ou cliente Rust chama as rotas (nenhum arquivo desses foi tocado).
- A decisão de produto de 11/12/2026 não tem ADR/ata no repositório; só o contrato a registra.
