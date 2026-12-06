# Parecer — PR #177 (`fix/fin-03f-caddy`): rotas de teto de pagamento na borda de hml

**Veredito: APROVADO para merge.**
**Republicação da borda após o merge: PODE SEGUIR**, condicionada a três
verificações operacionais do CI/CD (API no mesmo commit e conferência do
conjunto de rotas vivo antes da troca do container). Nenhum bloqueio no diff.

Revisão do commit `fed0804` (head do PR), sobre `1bfeba5` (`origin/main`).
Estado do PR conferido no GitHub: **OPEN**, **MERGEABLE**, `mergeStateStatus`
**CLEAN**, 1 arquivo, +2/−2. Não alterei código, não commitei e não toquei a
VPS. Toda a validação abaixo foi executada por mim, sem reaproveitar o relato
do CI/CD.

## 1. Diff: exatamente duas linhas, sem alargamento

`git diff origin/main...origin/fix/fin-03f-caddy` → `deploy/staging/Caddyfile`,
**+2/−2**, somente:

- `@finance_create`: entra `/v1/finance/payment-thresholds` na lista literal de
  `path` (as 6 rotas antigas continuam lá).
- `@finance_patch`: o regexp passa de
  `(titles/<uuid>/cost-center|cash-points/<uuid>)` para
  `(titles/<uuid>/cost-center|(cash-points|payment-thresholds)/<uuid>)`,
  mantendo `^...$`.

Não há `.*`, não há curinga, não há `handle` novo, não há mudança de
`reverse_proxy`, de `request_body` nem de `header_down`. O `git diff --check`
saiu limpo (exit 0).

**Prova de equivalência estrutural (independente):** adaptei os dois
Caddyfiles (`1bfeba5` e `fed0804`) com `caddy adapt` e comparei as árvores JSON
nó a nó. Resultado: **exatamente 2 diferenças** em todo o arquivo adaptado:

1. lista de `path` do `@finance_create`: 6 → 7 itens;
2. string do `path_regexp` do `@finance_patch`.

Nenhuma outra rota, handler, header ou ordem de `handle` mudou.

**Prova de equivalência do regexp:** comparei o regexp antigo e o novo sobre um
corpus de 20 caminhos (UUID minúsculo/maiúsculo, barra final, UUID inválido,
segmento extra, `//`, query string, `..`, `%2e%2e`, prefixo fora de `/v1`):

- rotas antigas: **0 perdidas**;
- alargamento: apenas `payment-thresholds/<uuid>` (maiúsculo e minúsculo);
- `payment-thresholds` sem UUID, com `/`, com UUID inválido, com `/extra` e com
  `//` continuam **não casando**.

## 2. `caddy validate` no arquivo exato do commit

Arquivo extraído de `git show fed0804:deploy/staging/Caddyfile` e validado na
imagem pinada do staging (`caddy:2.11-alpine`, v2.11.9) com
`caddy validate --config ... --adapter caddyfile`:

```
Valid configuration
```

`git diff --check` do PR: exit 0 (sem whitespace/erro de diff).

## 3. Rotas contra o código Go real de `origin/main` (`1bfeba5`)

Em `internal/modules/finance/production_http.go` (linhas 97–98) as rotas são:

```go
{Pattern: "POST /v1/finance/payment-thresholds",          Handler: h.createPaymentThreshold}
{Pattern: "PATCH /v1/finance/payment-thresholds/{id}",    Handler: h.endPaymentThreshold}
```

Método e caminho batem com o que a borda passa a encaminhar. `{id}` do Go
corresponde ao UUID canônico do regexp; `uuid.Parse` aceita maiúsculas, como no
regexp.

Teste HTTP real (Caddy 2.11 com o Caddyfile do commit, sem TLS, upstream falso
que registra método e caminho recebidos), host `hml.amparius.com`:

| Requisição | Borda | Upstream recebeu |
| --- | --- | --- |
| `POST /v1/finance/payment-thresholds` | 200 | `POST /v1/finance/payment-thresholds` |
| `PATCH /v1/finance/payment-thresholds/<uuid>` | 200 | `PATCH /v1/finance/payment-thresholds/<uuid>` |
| `POST /v1/finance/titles` | 200 | idem |
| `POST /v1/finance/payments` | 200 | idem |
| `POST /v1/finance/approvals` | 200 | idem |
| `POST /v1/finance/cash-points` | 200 | idem |
| `POST /v1/finance/cash-batches` | 200 | idem |
| `POST /v1/parties` | 200 | idem |
| `PATCH /v1/finance/titles/<uuid>/cost-center` | 200 | idem |
| `PATCH /v1/finance/cash-points/<uuid>` | 200 | idem |
| `GET /v1/finance/titles` | 200 | idem |

As 8 rotas antigas que compartilham os matchers continuam encaminhadas com
método e caminho preservados — nenhuma saiu dos matchers. A resposta das rotas
novas carrega `Cache-Control: no-store` (herdado do `header_down`).

## 4. Fechamento por 404 (leitura do arquivo + execução)

Por leitura: o site `hml.amparius.com` termina em `handle { respond 404 }`; o
`@dslash` (`orig_uri.path` contendo `//` → `respond 404`) fica no início do
snippet `(tenant_auth_api)`, importado **somente** em `hml`. `manager.amparius.com`
importa apenas `(staging_api)` — que não tem nenhuma rota de finance — e tem o
próprio catch-all.

Executado no Caddy com o arquivo do commit:

| Caso | Resultado |
| --- | --- |
| `GET /_dev` e `GET /_dev/seed` (hml) | 404 |
| `POST //v1/auth/login` e `POST /v1//auth/login` | 404 |
| `GET /v1/finance/nao-existe` e `GET /rota-inexistente` | 404 |
| `PATCH /v1/finance/payment-thresholds` (sem id) | 404 |
| `PATCH .../payment-thresholds/<uuid>/extra` | 404 |
| `PATCH .../payment-thresholds/not-a-uuid` | 404 |
| `POST .../payment-thresholds/<uuid>` | 404 |
| `POST .../payment-thresholds/` (barra final) | 404 |
| `PUT` / `DELETE` / `GET` em `payment-thresholds[/<uuid>]` | 404 |
| `POST`/`PATCH .../payment-thresholds...` em `manager.amparius.com` | 404 |
| `GET /healthz` em `manager.amparius.com` (controle) | 200 |

O 404 do catch-all sai sem corpo (`Server: Caddy`), distinto de um 404 da API.

## 5. Limite de corpo: 4 KB é suficiente

`request_body max_size 4KB` no Caddy conta **4000 bytes** (`KB` = 1000), não
4096. Medi na borda real do commit: corpo de **4000 bytes → 200**; **4001
bytes → 413**.

Payloads legítimos, medidos pelo struct Go (`payment_threshold_http.go`):

- criar: `company_id` (UUID), `amount_cents` (`int64` máximo), `valid_from`,
  `valid_to` → **~146 bytes** no pior caso;
- encerrar: `valid_to` + `expected_version` (`int`) → **~62 bytes**.

Folga de ~27×. O limite **não estrangula** nenhum corpo legítimo; segue o mesmo
padrão das demais escritas financeiras.

## 6. Merge

**Pode mergear.** O diff é mínimo e verificado, não amplia superfície além das
duas rotas aprovadas na FIN-03F, não remove rota antiga, valida na versão de
Caddy do staging e mantém os 404 obrigatórios. Sem conflito com `main`.

Observação de coordenação (não bloqueia): a branch `feat/rbac-02b-frontend`
também altera o mesmo `Caddyfile` (consolidação de RBAC), mas em bloco distinto
do financeiro; é uma branch ainda não mergeada e não deve ser publicada por
este PR.

## 7. Republicação da borda depois do merge

Pode seguir, com estas condições — todas verificáveis pelo CI/CD antes de
trocar o container:

1. **Publicar a API no mesmo trem.** O último smoke registrado em hml foi o do
   commit `37aa5a7` (13:09), **anterior** a `1bfeba5` (15:06); hoje a rota
   `payment-thresholds` não existe nessa imagem. Republicar só a borda
   encaminharia para uma API que responde 404, mascarando o resultado.
   Critério de aceite após a publicação: `POST /v1/finance/payment-thresholds`
   **sem token** deve responder **401** (rota montada na API e encaminhada pela
   borda). Se responder **404 com `Server: Caddy`**, falta borda; **404 sem
   `Server: Caddy`**, falta imagem da API.
2. **Conferir o conjunto de rotas vivo antes da troca.** O `Caddyfile` da
   `main` carrega o bloco financeiro do #171 (14:12), que provavelmente ainda
   não está na borda viva (o smoke de `37aa5a7` mostrou `POST` de finance em
   404). A publicação, portanto, **não adiciona só as 2 rotas**: passa a
   encaminhar todo o bloco financeiro aprovado na `main` (títulos, pagamentos,
   aprovações, caixa, lotes, contrapartes, detalhes e ações). Isso é o esperado,
   mas o smoke deve cobrir uma amostra dessas rotas, não apenas as duas novas.
   Se a borda viva já tiver rotas que não existem no commit publicado (por
   exemplo, uma consolidação RBAC publicada de branch), a troca as removeria;
   comparar o `caddy adapt` da borda viva com o do commit antes do switch.
3. **Troca atômica e rollback** conforme `docs/operations/hml-app-publicacao.md`:
   manter o container anterior parado como `...-pre-<sha>` e o `Caddyfile`
   anterior ao lado do novo.

Smoke mínimo pós-publicação (com login real, dados sintéticos `FICTICIO/DEMO`
autorizados em hml):

- `POST /v1/finance/payment-thresholds` com `configure_approval_threshold` →
  201; corpo acima do teto na baixa → 409 `APPROVAL_REQUIRED`;
- `PATCH .../payment-thresholds/<id>` com `valid_to` + `expected_version` →
  200; versão errada → 409; id inexistente → 404;
- amostra das rotas antigas (títulos, pagamentos, caixa, lotes, partes);
- `/_dev`, `//`, rota inexistente e as duas rotas em `manager.amparius.com` →
  404; corpo de 4001 bytes → 413.

## 8. Riscos residuais e pendências (fora do escopo deste PR)

- **Defeito de uma linha ainda presente na `main`:** em
  `internal/modules/finance/approval_repository.go` o gate compara
  `valid_to >= $2` com `$2 = paidAt` (timestamp). No último dia de vigência o
  teto deixa de valer a partir de 00:00:01, e um teto de um único dia nunca
  vale. É fail-closed (pede aprovação a mais), mas contraria o contrato de
  "limites inclusivos" e fará um smoke de "teto no dia final" falhar. Não é
  causado pela borda e não bloqueia este PR; deve ser corrigido com teste antes
  do uso operacional do teto, ou o smoke deve evitar esse caso até lá.
- **Cobertura de testes HTTP da FIN-03F** continua com os furos já listados no
  parecer `docs/qa/fin-03f-parecer.md` §6 (403 cruzado configurar/aprovar,
  escopo por empresa, teto tenant-wide, virada do `valid_to`, corrida de
  sobreposição). Não bloqueiam a borda.
- **RBAC-02B não é corrigido por esta publicação.** A consolidação de rotas
  RBAC (`cacc4e2`, branch `feat/rbac-02b-frontend`) não está na `main`; se as
  rotas de RBAC continuarem 404 em hml, é outra frente, com outro PR.

## 9. O que não verifiquei

- A VPS de hml (arquivo vivo da borda, container atual, imagem da API em
  execução): não toquei, por instrução. As condições do §7 existem exatamente
  para o CI/CD fechar essa lacuna antes da troca.
- `caddy validate` na versão exata do binário rodando na VPS; usei a imagem
  pinada `caddy:2.11-alpine` (v2.11.9) do repositório.
- O comportamento de TLS/ACME real em hml (testei HTTP puro com o mesmo
  arquivo; TLS é ortogonal ao diff).
- Publicação e smoke reais após o merge.

## 10. Evidência reproduzível

Comandos e materiais usados (temporários, fora do repositório versionado):
`git show fed0804:deploy/staging/Caddyfile` →
`caddy validate`/`caddy adapt` em `caddy:2.11-alpine`; adaptação comparada nó a
nó com `1bfeba5`; corpus de regexp em Python; Caddy real em container com
upstream falso registrando método/caminho; `curl.exe --path-as-is` para a
matriz de rotas, hosts, métodos e limites de corpo. Containers e processo de
teste removidos ao final.
