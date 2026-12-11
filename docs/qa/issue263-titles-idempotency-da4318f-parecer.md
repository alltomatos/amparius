# Parecer da #263 — `POST /v1/finance/titles` idempotente em produção

**11/12/2026 — `da4318f` sobre `a6ac43e`, branch `feat/263-titles-idempotency`, commit local (sem push, sem merge, sem deploy).** Parecer novo, sem commit.

**Veredito.**
**(a) Merge liberado para `da4318f`.** O comportamento foi conferido em PostgreSQL 16 real com `amparius_app` `NOSUPERUSER/NOBYPASSRLS`, migrações até 0074: os 6 subtestes novos e a suíte financeira inteira passam, o teste de concorrência passa sob `-race`, e as mutações que quebram o comportamento essencial fazem o teste falhar.
**(b) Publicação em hml continua bloqueada por um P2 de contrato**, não de código: o contrato publicado nesta fatia afirma que listagem e detalhe devolvem `company_id`, e as duas rotas devolvem `null` (evidência no §7).
**(c) Demandas:** corrigir a afirmação de `company_id` (código ou contrato, decisão no fim), fechar a lacuna de teste de divergência campo a campo e ajustar três pontos de redação do contrato (§9).
**(d) Não provado:** resolução real do escopo pelo middleware da #261 (injetado no teste), replay com chave de outro CNPJ do mesmo tenant por HTTP, e divergência de `party_id`/`cost_center_id`/`company_id` exercitada por rota (o código compara; só `company_id` foi provado por mutação).

## Ambiente

- PostgreSQL 16.16 em contêiner descartável (`postgres:16`, porta 60433), banco `amparius_test`, `goose` na versão 74, papel `amparius_app` com `rolsuper=f`, `rolbypassrls=f` e RLS ligada. Repus a senha do papel de teste no contêiner para conectar; nada no repositório foi alterado.
- `AMPA_TEST_POSTGRES_DSN` (app) e `AMPA_TEST_POSTGRES_ADMIN_DSN` (postgres) apontando para esse banco.
- `go1.24.5 windows/amd64`.
- Mutações e sondas rodaram em worktree descartável de `da4318f`, removido ao fim; o worktree de trabalho ficou limpo.

```text
go test ./internal/modules/finance/ -count=1                              ok 24.580s
go test ./internal/modules/finance/ -run TestFinanceProductionHTTPPostgres -v
                                                                           PASS 1.893s (6/6 novos + 5 blocos antigos)
go test -race ./internal/modules/finance/ -run TestFinanceProductionHTTPPostgres
                                                                           ok 5.474s
go build ./...                                                             GO_BUILD_ALL_OK
go vet ./internal/modules/finance/ ./cmd/api/                              sem saída
git diff --check a6ac43e..da4318f                                          DIFF_CHECK_OK
```

A CI do GitHub não foi usada como gate (decisão de 06/12).

## 1. A chave é exigida antes de ler o corpo e o 400 não grava

Fato comprovado, no handler (`production_http.go:117-121`) e por sonda própria que chama `createTitle` com corpo JSON inválido:

- Sem `Idempotency-Key` e corpo `{"direction":` → `400 VALIDATION_ERROR` com mensagem **"Idempotency-Key inválida"**, e a contagem de títulos do tenant não muda. Se o corpo fosse lido primeiro, a mensagem seria a do corpo.
- Com chave e o mesmo corpo inválido → `400 VALIDATION_ERROR` com **"título inválido"**. O par prova a ordem: cabeçalho antes do corpo.
- Sem chave e corpo válido → `400`; sem chave a criação não acontece por nenhum caminho.
- Chave com 200 runes (`ç` repetido) → `201`; 201 runes → `400` sem gravar. O limite conta runes no handler, runes no repositório (`idempotencyKey`, `repository.go:321`) e caracteres no `CHECK` da 0027 (`length(btrim(...)) <= 200`), então os três concordam inclusive com multibyte.
- Espaços nas pontas são aparados nos dois lados; chave só de espaços cai no 400.

Ressalva de cobertura: o teste versionado do limite usa chave de 201 caracteres de um byte. Mutação que troca o limite do handler de 200 para 300 **não** derruba a suíte, porque o repositório responde 400 antes da gravação e a asserção só olha o código HTTP. O comportamento final está correto (400, nada gravado); o que fica sem guarda é a checagem específica do handler.

## 2. Replay devolve o mesmo título e o mesmo conjunto de parcelas

Comprovado no teste da entrega e na sonda própria:

- Mesmo corpo e mesma chave: `201` com o **mesmo `id`**, `idempotency_key` ecoada, contagem por `(tenant_id, idempotency_key)` = 1 e contagem de parcelas do título = 2. Na sonda, as parcelas vieram com os mesmos `id`, `number`, `amount_cents` e `due_date` nas duas respostas (o teste da entrega compara a lista de parcelas por igualdade estrutural).
- O replay não grava: os `SELECT` do caminho de colisão só leem título e parcelas na mesma transação (`repository.go:465-472`, `517-537`).
- Campos comparados no replay (`repository.go:480-489`): `company_id`, `direction`, `party_id`, `cost_center_id`, `due_date` do título (dia civil), `status`, `origin`, valor em centavos, `description` e o conjunto de parcelas (número, valor e vencimento, sem ordem imposta — `sameInstallmentSet`, `:498-515`).
- Paridade do conjunto comparado: o payload de criação de título não aceita `status` de parcela (`titleInstallmentPayload`, `http.go:73-77`); toda parcela nasce `open`. Não há campo do corpo de parcelas fora da comparação.
- `company_id` é de fato persistido no caminho idempotente e comparado no replay: remover a gravação (mutação M2) faz o primeiro `201` virar `409` e derruba 6 subtestes.

## 3. Conflito: mesma chave, corpo divergente

Fato comprovado. Na sonda, com um título já criado sob a chave K, cada divergência devolveu `409` com código `IDEMPOTENCY_CONFLICT` e **nenhuma** linha nova (título e parcelas inalterados), e o corpo original continuou replayando em `201`:

| Divergência enviada | Resposta |
|---|---|
| `direction` payable→receivable | 409 IDEMPOTENCY_CONFLICT |
| `due_date` do título 2026-12-20→21 | 409 IDEMPOTENCY_CONFLICT |
| `status` open→cancelled | 409 IDEMPOTENCY_CONFLICT |
| `origin` purchase→manual | 409 IDEMPOTENCY_CONFLICT |
| `description` energia→agua | 409 IDEMPOTENCY_CONFLICT |
| vencimento da parcela 2 | 409 IDEMPOTENCY_CONFLICT |
| número da parcela 2→3 (soma igual) | 409 IDEMPOTENCY_CONFLICT |
| corpo sem `installments` (1 parcela) | 409 IDEMPOTENCY_CONFLICT |

Código e mensagem conferem com o contrato (`IDEMPOTENCY_CONFLICT`, 409, sem gravação). Um detalhe de precedência: corpo divergente **e inválido** no domínio (por exemplo `status: "closed"`) é barrado antes, pelo gatilho `title_validate_domains`, e responde `409 FINANCE_CONFLICT` (`P0001`), não `IDEMPOTENCY_CONFLICT`. É defensável (validação antes da idempotência), mas o contrato hoje diz apenas "conteúdo divergente → 409 IDEMPOTENCY_CONFLICT".

## 4. Concorrência

Fato comprovado, com limite claro:

- Teste da entrega: 8 envios simultâneos, mesmo corpo e mesma chave → **todos `201`**, **um único `id`** devolvido, **1 título** e **2 parcelas** para o título. Passou também sob `-race` (`ok 5.474s`).
- Sonda própria com **corpos divergentes** em paralelo (3 envios, mesma chave): 1 criado, 2 conflitos `IDEMPOTENCY_CONFLICT`, 1 título com a chave. Bate com o contrato ("uma vence e as demais respondem conflito").
- O que o teste **não** afirma: na corrida ele confere a **quantidade** de parcelas (2), não os `id` das parcelas; a identidade do conjunto de parcelas no replay é provada no teste de replay, não no de concorrência. Não vi caminho para parcela duplicada: só a transação que vence o índice insere o título e, na mesma transação, as parcelas.
- A comparação de conflito ocorre depois do commit, fora da transação; como o caminho de replay não escreve, não há janela de escrita parcial.

## 5. Escopo por CNPJ na criação

- Teste da entrega: escopo restrito sem o CNPJ do principal → `403 FINANCE_SCOPE_DENIED` e **0 títulos** com a chave; escopo com o CNPJ → `201` e `company_id` gravado igual ao do principal. A sonda confirma o mesmo na camada real: replay sob escopo restrito vazio → `403 FINANCE_SCOPE_DENIED`; sem escopo resolvido → `503 FINANCE_SCOPE_UNAVAILABLE`. Ou seja, o **replay passa pela mesma checagem**, porque `requireFinanceCompany` roda no início de `CreateTitleIdempotent` (`repository.go:430`), antes da transação e da busca por chave.
- Coerência com a #261: o repositório aplica a política já publicada (`scope.go:63-75`: global vê tudo, restrito vê a lista, sem escopo falha fechado), e o handler não decide escopo — `company_id` vem do principal (`production_http.go:140-142`), nunca do corpo. O caminho idempotente não pula a checagem.
- **Limite da prova:** o teste injeta `WithFinanceScope` envolvendo as rotas; ele não exercita o middleware `RequireFinanceScope` da #261 nem a resolução real do escopo para o usuário. Essa parte já foi provada no reteste da #261 em hml e não muda aqui.
- Reuso da mesma chave por **outro CNPJ do mesmo tenant**: o índice é `(tenant_id, idempotency_key)` (0027), então o segundo CNPJ colide no índice e cai na comparação; como `company_id` difere, responde `409 IDEMPOTENCY_CONFLICT`, sem devolver dado do outro CNPJ. Deduco pelo código (`:480`), não executei esse caso por HTTP.

## 6. Mutações

Aplicadas em worktree descartável de `da4318f`, cada uma revertida antes da seguinte:

| Mutação | Resultado esperado | Obtido |
|---|---|---|
| Remover `!sameInstallmentSet(...)` da comparação | falhar | **FAIL** — parcelas divergentes voltaram `201` |
| Gravar `company_id` como `NULL` no insert idempotente | falhar | **FAIL** — 6 subtestes, `201` virou `409` |
| Remover a checagem de chave vazia no handler | falhar | **FAIL** — "sem chave: 201" com `idempotency_key:""` (caiu no caminho não idempotente) |
| Limite do handler 200 → 300 | falhar | **PASS** — o 400 de >200 vem do repositório |
| Remover a comparação de `due_date` da parcela | falhar | **PASS** — lacuna de teste |
| Remover a comparação de `direction` do título | falhar | **PASS** — lacuna de teste |

As três primeiras provam que o comportamento essencial está coberto. As três últimas provam que a suíte **não** guarda campo a campo a paridade do replay nem a checagem do handler.

## 7. Contrato x comportamento

Conferi `docs/contracts/finance-titles-payments-v1.md` contra as rotas em execução:

- **P2 — afirmação falsa sobre `company_id`.** O contrato diz "A listagem e o detalhe também devolvem `cost_center_id`, `company_id` e `version`." Sonda com título criado pelo principal: `201` devolve `company_id` igual ao CNPJ, mas `GET /v1/finance/titles/{id}` devolve `200` com `company_id: null`, e `GET /v1/finance/titles` devolve `null` no item. Causa: `GetTitleByID` (`repository.go:550`) e `listTitles` (`:718-719`) não selecionam `company_id`; o campo chega zerado ao `titleResponse` e sai como `null`. Impacto direto nas fatias seguintes (#264/#267), que vão ler títulos e podem interpretar `null` como "título legado sem CNPJ". Hoje o web não consome `company_id` de título, então não há quebra em produção — só contrato errado e risco para a próxima fatia.
- `201` ecoa `idempotency_key`: verdadeiro, verificado.
- O texto "devolve `201` com o mesmo `id` e o mesmo conjunto de parcelas" é ambíguo: o corpo do `201` **não** traz parcelas; elas são conferidas por `GET /v1/finance/titles/{id}/installments`. Vale dizer isso explicitamente.
- Códigos: `VALIDATION_ERROR` (400) para chave ausente/vazia/>200 e `IDEMPOTENCY_CONFLICT` (409) para divergência batem. Falta a ressalva de que corpo inválido é barrado antes (400/`FINANCE_CONFLICT`).
- Escopo: `FINANCE_SCOPE_DENIED` 403 e `FINANCE_SCOPE_UNAVAILABLE` 503 conferem com o comportamento.
- Coerência com o resto do financeiro: `POST /payments`, `POST /cash-sessions`, `POST /cash-movements`, `POST /cash-points`, `PATCH /titles/{id}/cost-center` e os lotes de caixa já exigem `Idempotency-Key` com o mesmo limite e a mesma mensagem. Tornar a criação de título obrigatória é consistente.
- Consumidores: nenhum caller no repositório cria título pela rota hoje. `web/staging/client-api.js` só lê títulos (`getTitle`, `listTitles`); relay e cliente Rust não criam título. A rota legada `/_dev/finance/titles` continua sem chave e sem idempotência, mas é dev-only e responde 404 em produção (`cmd/api/finance_scope_wiring_test.go`).

## 8. Falhas de outbox/party

Reproduzi nos dois commits, mesmo banco, mesmo `amparius_app`:

```text
a6ac43e (base)  go test ./internal/modules/outbox/ ./internal/modules/party/ -count=1
                FAIL — permission denied for table tenant (SQLSTATE 42501)
da4318f         idem, mesma mensagem em todos os testes
```

São **de ambiente, não regressão**: o fixture desses pacotes consulta `identity.tenant` com o papel de aplicação, que não tem `GRANT` nessa tabela. O `finance` passa porque monta o tenant pelo onboarding (`identity.create_onboarding`, SECURITY DEFINER). Nada no diff toca outbox/party.

## 9. Demandas ao Engenheiro Go

1. **P2 — `company_id` em lista e detalhe (bloqueia publicação).** Escolher uma saída e provar com teste de rota: (A) incluir `company_id` no `SELECT` de `GetTitleByID` e de `listTitles` (com `COALESCE`/nulo para o legado) e provar `201`/detalhe/lista com o mesmo UUID; ou (B) remover do contrato a afirmação de que lista e detalhe devolvem `company_id`. Critério de aceite: teste de integração que cria título com principal, lê detalhe e lista e compara o `company_id` ao do CNPJ, e o contrato descrevendo exatamente o que sai.
2. **P3 — fechar a lacuna de divergência campo a campo.** Teste de tabela no mesmo título/chave variando `direction`, `due_date`, `status`, `origin`, `party_id`, `cost_center_id` e `company_id`, cada um esperando `409 IDEMPOTENCY_CONFLICT` e contagem de título/parcelas inalterada. Critério: as mutações M4 e M5 (remover comparação de vencimento de parcela e de `direction`) passam a derrubar a suíte.
3. **P3 — cobrir a checagem do handler para >200.** Asserir também a mensagem ("Idempotency-Key inválida") no caso de 201 caracteres, para que o teste distinga a recusa do handler da recusa do repositório (hoje a mutação do limite sobrevive).
4. **P3 — redação do contrato.** (i) dizer que o conjunto de parcelas do replay se confere por `GET /titles/{id}/installments`, não no corpo do `201`; (ii) registrar que corpo inválido no domínio é recusado antes da comparação (`400`/`409 FINANCE_CONFLICT`); (iii) registrar que a chave é única **por tenant** e que reutilizá-la em outro CNPJ do mesmo tenant responde conflito, para o time do web não presumir unicidade por CNPJ.
5. **P3 — caminho não idempotente interno.** `CreateTitle` continua aceitando chave vazia e gravando sem idempotência (`repository.go:395-398`). Nenhum caller interno usa hoje, mas é a brecha por onde a rota dev-only e um futuro consumidor de sync entrariam. Critério: comentário/guarda explícita de que chamada interna precisa de chave, ou remoção do ramo sem chave quando não houver mais chamador.

## (b) O que ainda bloqueia a publicação em hml

1. A correção do P2 do §7 (contrato ou código) **no mesmo commit/imagem** — a API publicada é a referência das fatias #264/#267.
2. Depois disso, o caminho normal da #262: merge, build da imagem, deploy da API e smoke (healthz/readyz, `POST /v1/finance/titles` com e sem chave, replay, guia). Não há migração nova; a 0027 já está aplicada em hml desde a #262 (schema 74).
3. Nada mais no código bloqueia: sem UI nesta fatia, sem caller externo e sem mudança de migração.

## (d) O que não foi provado

- Resolução real do escopo financeiro pelo middleware da #261 no caminho de criação (o teste injeta o escopo; a política do repositório foi provada).
- Replay com chave de outro CNPJ do mesmo tenant por HTTP (deduzido do `company_id` na comparação; não executado).
- Divergência de `party_id`, `cost_center_id` e `company_id` exercitada por rota — `company_id` só foi provado pela mutação M2; `party_id`/`cost_center_id` são comparados no mesmo bloco, sem teste dedicado.
- O comportamento sob concorrência em banco com carga real e `serializable`; o teste usa `read committed` (padrão), como produção.
- A emissão fiscal e a sincronização do relay não foram tocadas nem revalidadas nesta fatia.

## NEEDS INPUT — decisão do Líder

**Pergunta:** o P2 do `company_id` fecha por código (incluir o campo em lista/detalhe) ou por contrato (retirar a afirmação)? **Por quê:** a frase foi adicionada nesta fatia, o campo já é filtro de escopo na lista, e a próxima fatia (#264) vai consumir títulos; deixar como está publica contrato falso. **O que já tentei:** sonda por rota nos dois `GET` e leitura dos `SELECT`; não há teste que cubra o campo. **O que fica não provado:** qual das duas saídas o web prefere.

**Default:** (A) implementar `company_id` em `GetTitleByID` e `listTitles` com teste de rota, mantendo o contrato como está — é aditivo, de baixo risco e evita que a fatia #264 herde um campo nulo. Se o Líder preferir não mexer no `SELECT`, o default passa a ser (B), com o contrato corrigido antes do deploy.
