# Parecer — corrida de refresh como 409 (S3hQIh2c, `3e9f284`)

- **Data:** 2026-12-13
- **Commit revisado:** `3e9f284` (`fix(identity): trata corrida de refresh como 409 em vez de reuso`), local em `main` sobre `e1e5317`, sem push.
- **Escopo do commit:** 9 arquivos — `refresh.go`, `login_service.go`, `login_http.go`, 3 testes de identity, ADR 0048 (emenda) e `auth-login-v1.md`. **Sem migration**, sem OIDC/MFA, sem PII.
- **Ambiente de prova:** Postgres descartável `amparius-slice-pg` (`127.0.0.1:55433`, `amparius_app` NOSUPERUSER/NOBYPASSRLS, goose 75), Go 1.24.5. Árvore rastreada limpa (12 untracked antigos + este parecer).

## Veredito

**MERGE LIBERADO**, com ressalvas **não bloqueantes** de documentação e de ordem de publicação.

**Publicação em hml:** a API **não deve ir sozinha**. Publicar junto com a fatia web (BroadcastChannel + tratamento do 409) ou, se houver separação, **web primeiro** e API logo depois (§5).

O código faz o que o briefing descreve: os dois ramos aplicam a mesma regra, a perdedora recebe `409 REFRESH_RACE` sem token e sem revogar, a família revogada nunca vira corrida, e fora da janela o comportamento continua reuso (401 + revogação + 1 auditoria). As cinco mutações pedidas derrubam testes.

## 1) Gate local (executado por mim, sem CI do GitHub)

```text
go test ./internal/modules/identity/... -count=1   -> ok 59.908s (Postgres 55433)
go test ./cmd/api ./internal/platform/http -count=1 -> ok 4.543s / ok 2.549s
go build ./...                                     -> BUILD_OK
go vet ./...                                       -> VET_OK
git diff --check 3e9f284~1 3e9f284                 -> 1 aviso (ver A8)
```

Estabilidade das provas de concorrência: `TestRefreshRaceWindowTwoTabsKeepFamilyAlive -count=5` → ok (3,3 s); `TestCompany02ABootstrapWithoutCompany -count=3` → ok (7,2 s).

## 2) Regra da janela — verificado por leitura e por teste

**Ramo A (`record.Reused()`, linha 454):** resolve o token com `rotated_at` já gravado → `refreshRaceAllowed` → 409; senão revoga + audita + 401.
**Ramo B (`ErrRefreshTokenAlreadyRotated`, linha 507):** relê a linha (necessário: `record` vinha `nil` de `rotated_at`), distingue `raced.Revoked()` → 401 `REFRESH_INVALID`, aplica a mesma janela → 409, e só então reuso.

`isRefreshRace` exige **todas** as condições: `rotated_at` não nulo, ≤ 15 s no passado, próprio token não revogado, família sem nenhuma revogação. `RefreshFamilyRevoked` erra → `false` (fail-closed). `RotatedWithin` rejeita rotação no futuro. A janela é checada antes da query de família (caminho normal não paga a query).

Provado por teste:
- perdedora **não** recebe token (`AccessToken`/`RefreshToken` vazios) e o vencedor rotaciona de novo com 200 — `TestRefreshRaceWindowTwoTabsKeepFamilyAlive`;
- 0 linhas revogadas e 0 auditorias na corrida — mesmo teste + `TestRefreshRaceHTTPContract`;
- família com revogação recente cai em reuso, não em corrida — `TestRefreshFamilyRevokedIsNeverARace`;
- logout + replay → 401 `REFRESH_INVALID`, sem auditoria de reuso — `TestRefreshFamilyRevokedByLogoutRejectsReplay`;
- fora da janela → 401 `REFRESH_REUSE_DETECTED`, família toda revogada, **1** auditoria — `TestRefreshReplayOutsideWindowRevokesFamily`;
- `Idempotency-Key` repetida devolve a mesma sessão sem nova linha; corrida/reuso de um tenant não toca outro — testes correspondentes;
- envelope 409: `code=REFRESH_RACE`, `details` objeto, sem `accessToken`/`refreshToken`, `Cache-Control: no-store` — `TestRefreshRaceHTTPContract` (handler usa `writeAuthProductionError`, que só emite code/message/details/traceId).

## 3) Mutações (o teste não é tautológico)

| Mutação | Resultado | Teste que morreu |
|---|---|---|
| Remover a janela do ramo A (`Reused`) | morta | `login_integration_test.go:333` (veio reuso) e `TestRefreshRaceHTTPContract:314` (401 em vez de 409) |
| Remover a janela do ramo B (`AlreadyRotated`) | morta (3/3) | `TestRefreshRaceWindowTwoTabsKeepFamilyAlive:104` e `TestCompany02ABootstrapWithoutCompany:386` |
| Revogar a família mesmo na corrida | morta | `login_integration_test.go:337` (vencedor virou inválido) e `TestRefreshRaceHTTPContract:341` |
| Auditar reuso na corrida | morta | `TestRefreshRaceHTTPContract:354` (2 auditorias) |
| Emitir token à perdedora (tratar como válida + relaxar o `UPDATE`) | morta | `winners=2 races=0`; HTTP 200 com `accessToken` no corpo; `login_integration_test.go:333` |

Restauração conferida: hashes de `login_service.go` (`D499AF9C…`) e `refresh.go` (`A8D437C4…`) iguais aos do commit; `git status` só com os untracked antigos.

Os dois arquivos ajustados mudaram por mudança de comportamento legítima e **não afrouxaram**: `company02a` passou a exigir que o vencedor **continue utilizável** (antes exigia que estivesse revogado); `login_integration_test` agora separa corrida (409, família viva) de reuso (401, família revogada) e usa `ageRotatedTokens` para sair da janela sem `sleep`.

## 4) Nota de clock skew

`refreshRaceAllowed` compara `time.Now()` do processo Go com `rotated_at` gravado por `now()` do Postgres. **Qualquer desvio > 15 s entre nó da API e banco não "degrada" no sentido fraco: reintroduz exatamente o defeito corrigido** — toda rotação recente passa a parecer antiga (API adiantada) ou futura (API atrasada) e cai em reuso, revogando a família. É fail-closed, seguro, mas o sintoma de hml volta.

Peso real hoje: **baixo** — em hml a API e o Postgres estão no mesmo host (Docker na VPS), skew ~0. Em topologia com banco fora do nó da API, NTP com deriva > 15 s (anormal, mas possível) reabre o bug em silêncio.

**Recomendação: não corrigir agora; registrar em cartão de follow-up.** A correção limpa é calcular a idade no banco (`now() - rotated_at`) na mesma query que já checa a família, ou aceitar um pequeno futuro (ex.: 5 s) em `RotatedWithin`. Como sinal de operação, vale um log/métrica quando um replay com menos de 60 s cai em reuso — é o proxy de skew (e de janela mal calibrada). Observação: `expires_at` já é escrito com o relógio do processo, então o par `expires_at`/`rotated_at` hoje usa duas fontes de tempo diferentes.

## 5) Ordem de publicação — risco concreto

O cliente web **no ar** (`app-E4AP6IAN.js`, `/client-api.js` 32.675 B) não conhece `REFRESH_RACE` nem `BroadcastChannel` (0 ocorrências nos dois artefatos). Comportamento atual em `web/staging/auth-session.js`:

- `preventiveRefresh` só encerra a sessão em `REFRESH_INVALID`/`REFRESH_REUSE_DETECTED`; **409 cai no ramo genérico** e reagenda por `scheduleRefresh()`.
- O atraso reagendado é `max(0, (expiresAt - now) - 120 s)`. Sonda descartável com o módulo real, relógio virtual e `refresh` devolvendo 409: `{"loginDelay":480000,"after409":0,"refreshCalls":1}` → **retry com 0 ms**.
- Não há rate limit em `/v1/auth/refresh` (o limitador por IP+e-mail só é aplicado no login), então a aba perdedora martela o endpoint até a janela fechar; depois o próximo retry recebe 401 reuso e **a família cai** — o sintoma de hml volta 15 s depois, com rajada de requisições.
- Reload dentro da janela: `session-restore.js:35` devolve `"offline"` (não limpa token, não insiste) — aba fica em estado offline com sessão válida.

Conclusão: **API sozinha não corrige nada e adiciona rajada** (sem piorar o desfecho: hoje o logout é imediato). Ordem recomendada: **web + API na mesma janela**; se separar, **web primeiro** (o código novo fica inerte com a API antiga e a coordenação entre abas já evita a maioria das corridas) e **API logo depois**. Não deixar API à frente do web por dias.

A ADR diz que a coordenação é do cliente, mas **não enuncia a falha residual** (§A6).

## 6) Contrato e ADR — aderência

Conferido: 409 na tabela de erros, "não é REFRESH_INVALID / não limpar sessão", sem auditoria de reuso, janela 15 s com o nome da constante, trade-offs (replay dentro de 15 s não revoga, não emitir token ao perdedor, coordenação do cliente), alternativas descartadas, critérios de aceite ligados aos testes por nome, "sem migration", "sem ampliar credencial". A ADR referencia a homologação correta (`docs/qa/hml-78nd6dma-b30c585-2026-12-13.md`).

## 7) Achados (não bloqueiam o merge)

**A1 — média — ordem de publicação.** §5. Fecha com a fatia web; publicar junto, ou web antes.

**A2 — média/baixa — clock skew.** §4. Não corrigir agora; cartão de follow-up + sinal de skew.

**A3 — baixa — ADR item 5 não bate com o código.** A emenda diz "se o token (ou a família) foi revogado no intervalo … a resposta é 401 `REFRESH_INVALID`". Quando a **família** tem revogação mas o próprio token não, o código e `TestRefreshFamilyRevokedIsNeverARace` entregam **401 `REFRESH_REUSE_DETECTED` + auditoria**. Comportamento defensável; a redação não.

**A4 — baixa — contrato superestima.** "A janela … não amplia a superfície de replay de token roubado": ela não emite credencial (correto), mas **adia em até 15 s a revogação** — é perda de sinal, e a ADR diz isso certo no trade-off. Alinhar as duas frases.

**A5 — baixa — "geração anterior" não é detectável.** Não há coluna de geração/`replaced_by`; a única informação é `rotated_at`. Um token duas gerações atrás, rotacionado há < 15 s, é tratado como corrida. Sem ganho para o atacante (recebe 409), mas o texto de ADR/contrato sugere uma detecção que não existe.

**A6 — baixa — falha residual não enunciada.** Nem ADR nem contrato dizem em letra: "a janela não fecha o caso; aba parada/em background > 15 s (timer throttling do Chrome) ainda cai em reuso e derruba a família; o fechamento depende da fatia web". Dizer isso evita homologar 6.1 de 78nd6DmA com esta fatia só.

**A7 — baixa — observabilidade da corrida.** O 409 só aparece no `http_request` genérico; não há evento/métrica `refresh_race`. Sem isso não se mede se a janela está disparando nem se o web corrigiu (409 deveria cair a ~0). DoD item 4 do AGENTS.md pede observabilidade mínima — hoje é limítrofe.

**A8 — cosmético — `git diff --check`** acusa `new blank line at EOF` em `docs/adr/0048-auth-emissor-proprio-login.md:1029`, e esse comando está no gate do `docs/ENGINEERING.md`.

**A9 — baixa — narrativa da causa.** A ADR atribui o defeito só ao ramo `ErrRefreshTokenAlreadyRotated`; o hml também podia cair no ramo `Reused` (token resolvido depois do commit da vencedora). Os dois estão corrigidos; o texto cita um.

**Lacuna de teste — baixa.** Nada cobre 3+ abas (N concorrentes). O `UPDATE` condicional garante 1 vencedor e N−1 perdedoras, mas não há prova.

## 8) O que só o hml prova

1. Corrida real entre duas abas com `sessionStorage` copiado, em Chrome real, com timers e throttling de aba em background (o teste Go usa duas goroutines no mesmo processo).
2. Reação do **cliente real** ao 409: rajada de retries com delay 0 e queda em até 15 s; `"offline"` no reload dentro da janela.
3. Continuidade do roteiro de duas abas da 78nd6DmA (a ressalva de método de 13/12).
4. Que o 409 atravessa Caddy/TLS com o envelope, `no-store` e o CORS certos.
5. Sessão sobrevivendo a horas de uso com duas abas — os testes cobrem milissegundos.

## 9) Demanda acionável (com critério de aceite)

**D1 — Ajustar ADR 0048 (item 5) e contrato ao comportamento real.** Critério: texto distingue "token revogado → 401 `REFRESH_INVALID`" de "família com revogação → 401 `REFRESH_REUSE_DETECTED` + auditoria", citando `TestRefreshFamilyRevokedIsNeverARace`. (A3)

**D2 — Enunciar a falha residual e a ordem de publicação** no ADR/contrato, com uma frase: "a janela não fecha o caso sozinha; aba parada > 15 s ainda cai em reuso; publicar API sem o cliente coordenado gera rajada de 409 e a sessão cai em até 15 s". (A6, §5)

**D3 — Cartão de follow-up do clock skew.** Critério: idade calculada por `now()` do banco (ou tolerância de futuro ≤ 5 s), teste com `rotated_at` no futuro continua fail-closed, ADR emendado — ou decisão registrada de manter e monitorar. (A2)

**D4 — Observabilidade da corrida.** Critério: cada 409 emite um evento estruturado (ou métrica) com resultado `REFRESH_RACE`, sem PII e sem hash/token; consulta mostra corridas por período. (A7)

**D5 — Teste N=4 concorrentes.** Critério: exatamente 1×200 e 3×409, 0 linhas revogadas, 0 auditoria de reuso, token vencedor ainda rotaciona.

**D6 — `git diff --check` limpo** (linha em branco no EOF do ADR). (A8)

**D7 — Ajustar as frases "não amplia a superfície de replay" e "geração anterior".** (A4, A5)

## 10) NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** publicar API+web juntos ou web primeiro? **Default:** juntos; se separar, web primeiro e API em seguida, nunca API sozinha por dias.
- **NEEDS INPUT (Líder):** abrir D3 (clock skew) agora ou backlog? **Default:** backlog, com a nota já existente na ADR.
- **NEEDS EVIDENCE (Execução/Frontend):** a fatia web (BroadcastChannel + retry com o token vencedor) não existe nos artefatos no ar (`REFRESH_RACE` e `BroadcastChannel` ausentes do bundle). Sem ela, o achado 6.1 de 78nd6DmA **não pode ser homologado como fechado** — o máximo que esta fatia prova é que o servidor deixa de revogar por corrida. Falta o roteiro contínuo de duas abas em hml depois do web.

## 11) Fica não provado

- Comportamento real de duas abas após o 409 na UI (depende da fatia web).
- Deriva de relógio entre API e Postgres em produção (só hml/host único foi medido; skew ~0 por construção).
- N > 2 abas concorrentes e corrida entre **dispositivos** distintos (mesmo usuário, tokens de famílias diferentes → não é corrida; não testado explicitamente).
- Replay com token roubado dentro de 15 s: comportamento é o documentado (409, sem revogar); não há teste de ataque, por decisão de produto.
