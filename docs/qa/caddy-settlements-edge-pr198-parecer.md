# Parecer — PR #198 (libera GET /v1/finance/titles/{id}/settlements na borda de hml)

- **PR:** https://github.com/alltomatos/amparius/pull/198, branch `fix/hml-settlements-edge`, commit `4fa676d`, base `main` `09ce841`.
- **Arquivo tocado:** `deploy/staging/Caddyfile`, 1 arquivo, +1/-1.
- **Worktree de teste:** `D:\dev\amparius-qa-pr198` (descartada ao final).
- **Gate:** local, sem CI do GitHub.

## Veredito: **APROVADO**

## 1. Diff — exatamente o anunciado

```diff
-		path_regexp ^/v1/finance/(titles/{uuid}(/installments)?|cash-batches/{uuid})$
+		path_regexp ^/v1/finance/(titles/{uuid}(/installments|/settlements)?|cash-batches/{uuid})$
```
Só essa linha muda, só no bloco `@finance_detail` (`method GET`). UUID continua estrito (regex de 36 caracteres com hifens no lugar certo). Nenhum subcaminho é aceito (`$` no fim da alternativa). Nenhuma outra rota, cabeçalho, método ou bloco do Caddyfile foi tocado — confirmei com `git diff 09ce841 4fa676d -- deploy/staging/Caddyfile`, um único hunk. `header_down Cache-Control "no-store"` do `handle @finance_detail` permanece, então `/settlements` também sai sem cache, igual a `/installments`.

## 2. `caddy validate` e reprodução real (Docker, `caddy:2-alpine`)

Rodei `caddy validate --adapter caddyfile` no `Caddyfile` do PR: **Valid configuration**.

Depois montei um site de teste equivalente (mesmo conteúdo, troquei só o endereço do site `hml.amparius.com` por `http://:8099` para rodar sem TLS/ACME local) com um backend fake respondendo 200 em `127.0.0.1:18080`, e reproduzi os casos pedidos:

| Caso | Esperado | Obtido |
|---|---|---|
| `GET /v1/finance/titles/{uuid}/settlements` | 200 | **200** |
| `POST /v1/finance/titles/{uuid}/settlements` | 404 (rota é só GET) | **404** |
| `GET /v1/finance/titles/{uuid}/settlements/x` | 404 (subcaminho não aceito) | **404** |
| `GET /v1/finance/titles/{uuid}/settlements/` (barra final) | 404 | **404** |
| `GET /v1/finance/titles/not-a-uuid/settlements` | 404 (UUID inválido) | **404** |
| `GET /v1/finance/titles/{uuid}` (controle, já existia) | 200 | **200** |
| `GET /v1/finance/titles/{uuid}/installments` (controle, já existia) | 200 | **200** |

Todos os sete casos bateram com o esperado; nenhuma regressão nas rotas que já existiam.

## 3. SHA-256 informado

`sha256sum` no arquivo do checkout local deu um valor diferente do informado (`ccc8976…`) por causa do CRLF do checkout no Windows (`core.autocrlf`). Usando `git show 4fa676d:deploy/staging/Caddyfile | sha256sum` (conteúdo do blob, como o Git de fato versiona e como um `git archive`/deploy em Linux o entregaria) o resultado é **`d5ec52efb23568d2ad8c38f101c53370cee2c7a36285ddf1f4cb870097cd7fef`** — bate exatamente com o informado. Confirmado, sem divergência real.

## 4. Divergência encontrada: a afirmação do CI/CD sobre 069f966 está errada

O CI/CD disse que "o Caddy ativo em hml já tinha a regra" na publicação do commit `069f966`. Conferi: `git show 069f966:deploy/staging/Caddyfile` mostra o `@finance_detail` **na forma antiga**, só com `(/installments)?`, sem `/settlements`. Ou seja, no commit que o CI/CD cita como já tendo a regra, **o Caddyfile versionado não a tinha**. Essa afirmação do CI/CD não é respaldada pelo próprio histórico do repositório — é a mesma divergência que registrei no parecer do PR #197 (`9e5240c`): se algum smoke anterior obteve 200 nessa rota pela borda, foi contra um Caddy diferente do que está versionado em `069f966`, ou contra a API direta (porta 18080), não contra a borda real na configuração daquele commit. Recomendo que o Especialista CI/CD e Deploy confirme qual Caddyfile estava de fato ativo no container de hml naquele momento, para não presumir que o #198 é redundante.

## 5. PR #197 — está liberado para merge após o #198?

Revi o meu parecer do #197 (`9e5240c`, COM RESSALVAS). A única ressalva que bloqueava uso em hml era exatamente esta: a rota de settlements fora da allowlist do Caddy. O #198 resolve isso, comprovado pelos testes acima. As demais observações do parecer do #197 (regressão só por teste automatizado, sem clique real em hml; ausência de ajuda contextual dedicada; concorrência/rede instável não exercitadas) são lacunas registradas, não bloqueios — já estavam listadas como "não provado", não como "reprovado".

**Conclusão: APROVADO para merge do #197 + #198.** Nenhuma ressalva do #197 permanece como impedimento após o #198; o que resta é observação para teste exploratório em hml (fora do escopo de código), não motivo para reter o merge.

Sem merge, sem deploy executados por mim.
